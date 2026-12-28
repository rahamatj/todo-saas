package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testServer struct {
	*httptest.Server
	store *store
}

func newTestServer(t *testing.T, billing *stripeClient) testServer {
	t.Helper()
	if _, err := os.Stat("public/build/.vite/manifest.json"); err != nil {
		t.Skip("run `npm run build` first")
	}
	db, err := openStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.db.Close() })
	handler, err := newApp(config{appURL: "http://app.test"}, db, billing)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return testServer{server, db}
}

// browser is a client with its own cookies that speaks the Inertia protocol.
type browser struct {
	t       *testing.T
	base    string
	version string
	client  *http.Client
}

type page struct {
	Status    int
	Location  string
	Component string `json:"component"`
	URL       string `json:"url"`
	Version   string `json:"version"`
	Props     struct {
		Errors map[string]string `json:"errors"`
		Flash  flash             `json:"flash"`
		Tasks  []task            `json:"tasks"`
	} `json:"props"`
}

func (s testServer) browser(t *testing.T) *browser {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	b := &browser{t: t, base: s.URL, client: &http.Client{Jar: jar}}
	res, err := b.client.Get(s.URL + "/login")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	html, _ := io.ReadAll(res.Body)
	_, rest, _ := strings.Cut(string(html), `version&#34;:&#34;`)
	b.version, _, _ = strings.Cut(rest, "&#34;")
	return b
}

func (b *browser) do(method, path string, body any) page {
	b.t.Helper()
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, b.base+path, strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Inertia", "true")
	req.Header.Set("X-Inertia-Version", b.version)
	res, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	p := page{Status: res.StatusCode, Location: res.Header.Get("X-Inertia-Location")}
	_ = json.NewDecoder(res.Body).Decode(&p)
	return p
}

func (b *browser) register(name string) page {
	b.t.Helper()
	p := b.do("POST", "/register", map[string]string{
		"name": name, "email": name + "@example.com", "password": "correct horse", "workspace": name + " Inc",
	})
	if p.Component != "Tasks/Index" {
		b.t.Fatalf("register %s: landed on %q, errors %v", name, p.Component, p.Props.Errors)
	}
	return p
}

func validTask(title string) map[string]any {
	return map[string]any{"title": title, "status": "todo", "priority": "medium"}
}

func TestTaskLifecycle(t *testing.T) {
	b := newTestServer(t, nil).browser(t)
	b.register("ann")

	p := b.do("POST", "/w/1/tasks", validTask("  "))
	if p.Props.Errors["title"] == "" || p.URL != "/w/1/tasks" {
		t.Fatalf("blank title: url %q, errors %v", p.URL, p.Props.Errors)
	}
	p = b.do("POST", "/w/1/tasks", validTask("First"))
	if len(p.Props.Tasks) != 1 || p.Props.Flash.Message == "" {
		t.Fatalf("create: %+v", p.Props)
	}
	if p = b.do("PATCH", "/w/1/tasks/1/status", map[string]string{"status": "done"}); p.Props.Tasks[0].Status != "done" {
		t.Fatalf("move: %+v", p.Props.Tasks)
	}
	edited := validTask("Renamed")
	edited["dueDate"], edited["assigneeId"] = "2030-01-31", 1
	if p = b.do("PUT", "/w/1/tasks/1", edited); p.Props.Tasks[0].Title != "Renamed" || p.Props.Tasks[0].AssigneeName != "ann" {
		t.Fatalf("update: %+v", p.Props.Tasks)
	}
	if p = b.do("DELETE", "/w/1/tasks/1", nil); len(p.Props.Tasks) != 0 {
		t.Fatalf("delete: %+v", p.Props.Tasks)
	}
}

func TestWorkspacesAreIsolated(t *testing.T) {
	s := newTestServer(t, nil)
	ann, bob := s.browser(t), s.browser(t)
	ann.register("ann") // workspace 1
	bob.register("bob") // workspace 2
	ann.do("POST", "/w/1/tasks", validTask("Secret"))

	attempts := []struct{ method, path string }{
		{"GET", "/w/1/tasks"}, {"GET", "/w/1/tasks/1/edit"}, {"PUT", "/w/1/tasks/1"}, {"DELETE", "/w/1/tasks/1"},
		{"GET", "/w/1/members"}, {"GET", "/w/1/billing"},
		// Ann's task addressed through Bob's own workspace.
		{"GET", "/w/2/tasks/1/edit"}, {"PUT", "/w/2/tasks/1"}, {"PATCH", "/w/2/tasks/1/status"}, {"DELETE", "/w/2/tasks/1"},
	}
	for _, a := range attempts {
		if p := bob.do(a.method, a.path, validTask("Hacked")); p.Component != "NotFound" {
			t.Errorf("%s %s: got %q, want NotFound", a.method, a.path, p.Component)
		}
	}
	foreign := validTask("Mine")
	foreign["assigneeId"] = 1
	if p := bob.do("POST", "/w/2/tasks", foreign); p.Props.Errors["assigneeId"] == "" {
		t.Error("assigned a task to someone outside the workspace")
	}
	if p := ann.do("GET", "/w/1/tasks", nil); len(p.Props.Tasks) != 1 || p.Props.Tasks[0].Title != "Secret" {
		t.Errorf("Ann's task changed: %+v", p.Props.Tasks)
	}
	if p := s.browser(t).do("GET", "/w/1/tasks", nil); p.Component != "Auth/Login" {
		t.Errorf("guest got %q", p.Component)
	}
}

func TestInvitationsRolesAndSeats(t *testing.T) {
	s := newTestServer(t, nil)
	ann, bob, eve := s.browser(t), s.browser(t), s.browser(t)
	ann.register("ann")
	eve.register("eve")

	p := ann.do("POST", "/w/1/invitations", map[string]string{"email": "Bob@example.com", "role": "member"})
	token := p.Props.Flash.Link[strings.LastIndex(p.Props.Flash.Link, "/")+1:]
	if token == "" {
		t.Fatalf("no invitation link: %+v", p.Props)
	}
	if p = eve.do("POST", "/invite/"+token, nil); p.Component != "Invitation" || p.Props.Flash.Error == "" {
		t.Fatalf("someone else accepted the invitation: %+v", p)
	}

	p = bob.do("POST", "/register", map[string]string{
		"name": "Bob", "email": "bob@example.com", "password": "correct horse", "invite": token})
	if p.Component != "Invitation" {
		t.Fatalf("after registering: %q %v", p.Component, p.Props.Errors)
	}
	if p = bob.do("POST", "/invite/"+token, nil); p.URL != "/w/1/tasks" {
		t.Fatalf("accept: %q", p.URL)
	}
	if p = eve.do("GET", "/invite/"+token, nil); p.Component != "Invitation" {
		t.Fatalf("used invitation: %+v", p)
	}
	if _, err := s.store.invitationByToken(t.Context(), hashToken(token)); err != errNotFound {
		t.Fatalf("invitation is reusable: %v", err)
	}

	// Members cannot use privileged routes.
	for _, a := range []struct{ method, path string }{
		{"POST", "/w/1/invitations"}, {"PUT", "/w/1/members/3"}, {"PUT", "/w/1/settings"}, {"POST", "/w/1/billing/checkout"},
	} {
		if p = bob.do(a.method, a.path, map[string]string{"role": "admin"}); p.Status != http.StatusForbidden {
			t.Errorf("member %s %s: status %d", a.method, a.path, p.Status)
		}
	}
	if p = bob.do("DELETE", "/w/1/members/1", nil); p.Props.Flash.Error == "" {
		t.Error("member removed the owner")
	}

	// Two members plus one pending invitation fill the free plan.
	ann.do("POST", "/w/1/invitations", map[string]string{"email": "c@example.com", "role": "member"})
	if p = ann.do("POST", "/w/1/invitations", map[string]string{"email": "d@example.com", "role": "member"}); p.Props.Errors["email"] == "" {
		t.Error("invited past the seat limit")
	}
	if p = ann.do("POST", "/w/1/invitations", map[string]string{"email": "c@example.com", "role": "member"}); p.Props.Flash.Link == "" {
		t.Error("could not re-issue an existing invitation")
	}

	ann.do("DELETE", "/w/1/members/3", nil)
	if p = bob.do("GET", "/w/1/tasks", nil); p.Component != "NotFound" {
		t.Errorf("removed member still sees %q", p.Component)
	}
}

func TestFreeTaskLimit(t *testing.T) {
	s := newTestServer(t, nil)
	b := s.browser(t)
	b.register("ann")
	for i := range limitsByPlan[planFree].Tasks {
		in := taskInput{Title: fmt.Sprint(i), Status: "todo", Priority: "low"}
		if err := s.store.createTask(t.Context(), 1, 1, in); err != nil {
			t.Fatal(err)
		}
	}
	if p := b.do("POST", "/w/1/tasks", validTask("One more")); p.Props.Errors["title"] == "" {
		t.Error("created a task past the limit")
	}
}

func TestSessionsAndPasswords(t *testing.T) {
	s := newTestServer(t, nil)
	laptop, phone := s.browser(t), s.browser(t)
	laptop.register("ann")
	login := map[string]string{"email": "ANN@example.com ", "password": "correct horse"}
	if p := phone.do("POST", "/login", login); p.Component != "Tasks/Index" {
		t.Fatalf("login: %q", p.Component)
	}
	if p := laptop.do("PUT", "/account/password", map[string]string{"current": "wrong", "password": "new password"}); p.Props.Errors["current"] == "" {
		t.Error("changed password without the current one")
	}
	laptop.do("PUT", "/account/password", map[string]string{"current": "correct horse", "password": "new password"})
	if p := phone.do("GET", "/account", nil); p.Component != "Auth/Login" {
		t.Error("password change left another session signed in")
	}
	if p := laptop.do("GET", "/account", nil); p.Component != "Account" {
		t.Error("password change signed out the current session")
	}
	for range maxLoginFailures {
		phone.do("POST", "/login", login)
	}
	login["password"] = "new password"
	if p := phone.do("POST", "/login", login); !strings.Contains(p.Props.Errors["email"], "Too many") {
		t.Errorf("login was not throttled: %v", p.Props.Errors)
	}
}

func TestCrossSiteWritesAreRejected(t *testing.T) {
	s := newTestServer(t, nil)
	req, _ := http.NewRequest("POST", s.URL+"/login", strings.NewReader("{}"))
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("status %d", res.StatusCode)
	}
}

func TestStripeBilling(t *testing.T) {
	subscriptions := map[string]string{} // ID to status
	var checkout url.Values
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/checkout/sessions" {
			_ = r.ParseForm()
			checkout = r.PostForm
			fmt.Fprint(w, `{"url":"https://checkout.stripe.test/pay"}`)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/v1/subscriptions/")
		fmt.Fprintf(w, `{"status":%q,"customer":"cus_1","metadata":{"workspace_id":"1"}}`, subscriptions[id])
	}))
	defer fake.Close()
	s := newTestServer(t, &stripeClient{
		secretKey: "sk", webhookSecret: "whsec", priceID: "price_1", baseURL: fake.URL, http: fake.Client()})
	b := s.browser(t)
	b.register("ann")

	send := func(secret, body string) int {
		stamp := fmt.Sprint(time.Now().Unix())
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(stamp + "." + body))
		req, _ := http.NewRequest("POST", s.URL+"/webhooks/stripe", strings.NewReader(body))
		req.Header.Set("Stripe-Signature", "t="+stamp+",v1="+hex.EncodeToString(mac.Sum(nil)))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	expectPlan := func(step, want string) {
		t.Helper()
		list, err := s.store.workspacesFor(t.Context(), 1)
		if err != nil || list[0].Plan != want {
			t.Fatalf("%s: plan %q, want %q (%v)", step, list[0].Plan, want, err)
		}
	}

	if p := b.do("POST", "/w/1/billing/checkout", nil); p.Status != http.StatusConflict || p.Location != "https://checkout.stripe.test/pay" {
		t.Fatalf("checkout: %+v", p)
	}
	if checkout.Get("subscription_data[metadata][workspace_id]") != "1" || checkout.Get("line_items[0][price]") != "price_1" {
		t.Fatalf("checkout form: %v", checkout)
	}

	completed := `{"type":"checkout.session.completed","data":{"object":{"id":"cs_1","subscription":"sub_1"}}}`
	subscriptions["sub_1"] = "active"
	if status := send("wrong secret", completed); status != http.StatusBadRequest {
		t.Fatalf("forged webhook: status %d", status)
	}
	expectPlan("after forged webhook", planFree)
	if status := send("whsec", completed); status != http.StatusOK {
		t.Fatalf("webhook: status %d", status)
	}
	expectPlan("after checkout", planPro)

	subscriptions["sub_old"] = "canceled"
	send("whsec", `{"type":"customer.subscription.deleted","data":{"object":{"id":"sub_old"}}}`)
	expectPlan("after an unrelated subscription ended", planPro)

	subscriptions["sub_1"] = "canceled"
	send("whsec", `{"type":"customer.subscription.deleted","data":{"object":{"id":"sub_1"}}}`)
	expectPlan("after cancellation", planFree)
	send("whsec", completed) // late duplicate
	expectPlan("after a late duplicate event", planFree)
}
