package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	inertia "github.com/romsar/gonertia"
)

const webhookTolerance = 5 * time.Minute

type stripeClient struct {
	secretKey, webhookSecret, priceID string
	baseURL                           string
	http                              *http.Client
}

// stripeFromEnv returns nil when billing is not configured, and an error when
// it is only partly configured.
func stripeFromEnv() (*stripeClient, error) {
	s := &stripeClient{
		secretKey:     os.Getenv("STRIPE_SECRET_KEY"),
		webhookSecret: os.Getenv("STRIPE_WEBHOOK_SECRET"),
		priceID:       os.Getenv("STRIPE_PRICE_ID"),
		baseURL:       "https://api.stripe.com",
		http:          &http.Client{Timeout: 20 * time.Second},
	}
	if s.secretKey == "" && s.webhookSecret == "" && s.priceID == "" {
		return nil, nil
	}
	if s.secretKey == "" || s.webhookSecret == "" || s.priceID == "" {
		return nil, errors.New("set all of STRIPE_SECRET_KEY, STRIPE_WEBHOOK_SECRET and STRIPE_PRICE_ID, or none")
	}
	return s, nil
}

func (s *stripeClient) call(ctx context.Context, method, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth(s.secretKey, "")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("stripe %s %s: status %d: %s", method, path, res.StatusCode, body)
	}
	return json.Unmarshal(body, out)
}

// verify checks a Stripe-Signature header against the raw request body.
func (s *stripeClient) verify(payload []byte, header string, now time.Time) bool {
	var timestamp string
	var signatures []string
	for _, part := range strings.Split(header, ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch key {
		case "t":
			timestamp = value
		case "v1":
			signatures = append(signatures, value)
		}
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || now.Sub(time.Unix(seconds, 0)).Abs() > webhookTolerance {
		return false
	}
	mac := hmac.New(sha256.New, []byte(s.webhookSecret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(payload)
	expected := mac.Sum(nil)
	for _, signature := range signatures {
		if given, err := hex.DecodeString(signature); err == nil && hmac.Equal(given, expected) {
			return true
		}
	}
	return false
}

func (a *app) showBilling(c *gin.Context) {
	w, ctx := currentWorkspace(c), c.Request.Context()
	tasks, err := a.store.countTasks(ctx, w.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	members, err := a.store.members(ctx, w.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.render(c, "Workspaces/Billing", inertia.Props{
		"billingEnabled": a.stripe != nil,
		"hasCustomer":    w.customerID != "",
		"processing":     c.Query("checkout") == "success" && w.Plan != planPro,
		"usage":          planLimits{Tasks: tasks, Members: len(members)},
		"limits":         limitsByPlan[w.Plan],
	})
}

// sendToStripe creates a Stripe-hosted session and sends the browser to it.
func (a *app) sendToStripe(c *gin.Context, path string, form url.Values) {
	var session struct {
		URL string `json:"url"`
	}
	err := a.stripe.call(c.Request.Context(), http.MethodPost, path, form, &session)
	if err != nil || session.URL == "" {
		log.Printf("create stripe session: %v", err)
		a.redirect(c, workspacePath(currentWorkspace(c).ID, "billing"),
			flash{Error: "Stripe could not be reached. Please try again."})
		return
	}
	a.inertia.Location(c.Writer, c.Request, session.URL)
}

func (a *app) startCheckout(c *gin.Context) {
	w := currentWorkspace(c)
	path := workspacePath(w.ID, "billing")
	if a.stripe == nil {
		a.redirect(c, path, flash{Error: "Billing is not configured."})
		return
	}
	if w.Plan == planPro {
		a.redirect(c, path, flash{Error: "This workspace is already on Pro."})
		return
	}
	id := strconv.FormatInt(w.ID, 10)
	form := url.Values{
		"mode":                    {"subscription"},
		"line_items[0][price]":    {a.stripe.priceID},
		"line_items[0][quantity]": {"1"},
		"success_url":             {a.cfg.appURL + path + "?checkout=success"},
		"cancel_url":              {a.cfg.appURL + path},
		"client_reference_id":     {id},
		"subscription_data[metadata][workspace_id]": {id},
	}
	if w.customerID != "" {
		form.Set("customer", w.customerID)
	} else {
		form.Set("customer_email", currentUser(c).Email)
	}
	a.sendToStripe(c, "/v1/checkout/sessions", form)
}

func (a *app) openPortal(c *gin.Context) {
	w := currentWorkspace(c)
	path := workspacePath(w.ID, "billing")
	if a.stripe == nil || w.customerID == "" {
		a.redirect(c, path, flash{Error: "There is no billing account to manage yet."})
		return
	}
	a.sendToStripe(c, "/v1/billing_portal/sessions", url.Values{
		"customer":   {w.customerID},
		"return_url": {a.cfg.appURL + path},
	})
}

// stripeWebhook uses events only as a hint that a subscription changed, then
// fetches its current state. That makes repeated and out-of-order events safe.
func (a *app) stripeWebhook(c *gin.Context) {
	if a.stripe == nil {
		c.Status(http.StatusNotFound)
		return
	}
	payload, err := io.ReadAll(c.Request.Body)
	if err != nil || !a.stripe.verify(payload, c.GetHeader("Stripe-Signature"), time.Now()) {
		c.String(http.StatusBadRequest, "invalid signature")
		return
	}
	var event struct {
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID           string `json:"id"`
				Subscription string `json:"subscription"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &event); err != nil {
		c.String(http.StatusBadRequest, "invalid payload")
		return
	}
	var subscriptionID string
	switch event.Type {
	case "checkout.session.completed":
		subscriptionID = event.Data.Object.Subscription
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		subscriptionID = event.Data.Object.ID
	}
	if subscriptionID != "" {
		if err := a.refreshSubscription(c.Request.Context(), subscriptionID); err != nil {
			log.Printf("sync subscription %s: %v", subscriptionID, err)
			c.String(http.StatusInternalServerError, "sync failed") // Stripe retries
			return
		}
	}
	c.String(http.StatusOK, "ok")
}

func (a *app) refreshSubscription(ctx context.Context, id string) error {
	var sub struct {
		Status   string            `json:"status"`
		Customer string            `json:"customer"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := a.stripe.call(ctx, http.MethodGet, "/v1/subscriptions/"+url.PathEscape(id), nil, &sub); err != nil {
		return err
	}
	workspaceID, err := strconv.ParseInt(sub.Metadata["workspace_id"], 10, 64)
	if err != nil {
		log.Printf("ignoring subscription %s: not created by this app", id)
		return nil
	}
	// past_due keeps access while Stripe retries the payment.
	active := sub.Status == "active" || sub.Status == "trialing" || sub.Status == "past_due"
	return a.store.syncSubscription(ctx, workspaceID, sub.Customer, id, active)
}
