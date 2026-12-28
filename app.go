package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	inertia "github.com/romsar/gonertia"
)

const (
	flashCookie = "flash"
	maxBody     = 1 << 20
)

type app struct {
	cfg     config
	store   *store
	stripe  *stripeClient // nil when billing is not configured
	inertia *inertia.Inertia
	logins  *throttle
}

func newApp(cfg config, db *store, billing *stripeClient) (http.Handler, error) {
	i, err := inertia.NewFromFile("resources/views/root.html",
		inertia.WithVersionFromFile("public/build/.vite/manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("%w (run `npm run build` first)", err)
	}
	a := &app{cfg: cfg, store: db, stripe: billing, inertia: i, logins: newThrottle()}

	// gonertia parses the root template lazily and without locking, so render
	// once before serving concurrent requests.
	warmup, _ := http.NewRequest(http.MethodGet, "/", nil)
	if err := i.Render(discardResponse{}, warmup, "Landing"); err != nil {
		return nil, err
	}

	router := gin.New()
	// Trust no X-Forwarded-For by default; set this when running behind a proxy.
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, err
	}
	router.Use(gin.LoggerWithFormatter(logLine), gin.Recovery(), secure)
	router.NoRoute(a.loadUser, func(c *gin.Context) { a.fail(c, errNotFound) })

	router.GET("/healthz", func(c *gin.Context) {
		if err := db.db.PingContext(c.Request.Context()); err != nil {
			c.String(http.StatusServiceUnavailable, "database unavailable")
			return
		}
		c.String(http.StatusOK, "ok")
	})
	router.POST("/webhooks/stripe", a.stripeWebhook)
	// app.js and app.css have stable names, so browsers must revalidate them.
	router.Group("/build", func(c *gin.Context) { c.Header("Cache-Control", "no-cache") }).
		Static("/", "./public/build")

	web := router.Group("/", a.loadUser)
	web.GET("/", a.home)
	web.GET("/invite/:token", a.showInvitation)

	guest := web.Group("/", a.requireGuest)
	guest.GET("/login", a.showLogin)
	guest.POST("/login", a.login)
	guest.GET("/register", a.showRegister)
	guest.POST("/register", a.register)

	auth := web.Group("/", a.requireUser)
	auth.POST("/logout", a.logout)
	auth.POST("/invite/:token", a.acceptInvitation)
	auth.GET("/account", a.showAccount)
	auth.PUT("/account", a.updateAccount)
	auth.PUT("/account/password", a.changePassword)
	auth.GET("/workspaces/new", a.showNewWorkspace)
	auth.POST("/workspaces", a.createWorkspace)

	ws := auth.Group("/w/:workspace", a.loadWorkspace)
	ws.GET("/tasks", a.listTasks)
	ws.POST("/tasks", a.createTask)
	ws.GET("/tasks/:id/edit", a.editTask)
	ws.PUT("/tasks/:id", a.updateTask)
	ws.PATCH("/tasks/:id/status", a.moveTask)
	ws.DELETE("/tasks/:id", a.deleteTask)
	ws.GET("/members", a.listMembers)
	ws.DELETE("/members/:id", a.removeMember)
	ws.GET("/billing", a.showBilling)

	manage := ws.Group("/", requireRole(roleOwner, roleAdmin))
	manage.POST("/invitations", a.inviteMember)
	manage.DELETE("/invitations/:id", a.revokeInvitation)

	owner := ws.Group("/", requireRole(roleOwner))
	owner.PUT("/members/:id", a.changeRole)
	owner.GET("/settings", a.showSettings)
	owner.PUT("/settings", a.updateSettings)
	owner.POST("/billing/checkout", a.startCheckout)
	owner.POST("/billing/portal", a.openPortal)

	// CrossOriginProtection rejects cross-site browser writes (CSRF).
	return http.NewCrossOriginProtection().Handler(i.Middleware(router)), nil
}

type discardResponse struct{}

func (discardResponse) Header() http.Header         { return http.Header{} }
func (discardResponse) Write(p []byte) (int, error) { return len(p), nil }
func (discardResponse) WriteHeader(int)             {}

func logLine(p gin.LogFormatterParams) string {
	path, _, _ := strings.Cut(p.Path, "?")
	if strings.HasPrefix(path, "/invite/") {
		path = "/invite/[redacted]"
	}
	return fmt.Sprintf("%s %d %s %s %s %s\n", p.TimeStamp.Format("2006/01/02 15:04:05"),
		p.StatusCode, p.Latency, p.Method, path, p.ErrorMessage)
}

func secure(c *gin.Context) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Referrer-Policy", "same-origin")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)
}

// --- Request context ---

func currentUser(c *gin.Context) *user {
	u, _ := c.Get("user")
	found, _ := u.(*user)
	return found
}

func currentWorkspace(c *gin.Context) workspace {
	return c.MustGet("workspace").(workspace)
}

func (a *app) loadUser(c *gin.Context) {
	token, err := c.Cookie(sessionCookie)
	if err != nil || token == "" {
		return
	}
	u, err := a.store.userBySession(c.Request.Context(), hashToken(token))
	if errors.Is(err, errNotFound) {
		return
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	c.Set("user", &u)
}

func (a *app) requireGuest(c *gin.Context) {
	if currentUser(c) != nil {
		a.redirect(c, "/", flash{})
		c.Abort()
	}
}

func (a *app) requireUser(c *gin.Context) {
	if currentUser(c) == nil {
		a.redirect(c, "/login", flash{})
		c.Abort()
	}
}

// loadWorkspace is the tenant boundary: a workspace the user does not belong
// to is indistinguishable from one that does not exist.
func (a *app) loadWorkspace(c *gin.Context) {
	list, err := a.store.workspacesFor(c.Request.Context(), currentUser(c).ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	for _, w := range list {
		if strconv.FormatInt(w.ID, 10) == c.Param("workspace") {
			c.Set("workspace", w)
			return
		}
	}
	a.fail(c, errNotFound)
}

func requireRole(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		w := currentWorkspace(c)
		for _, role := range roles {
			if w.Role == role {
				return
			}
		}
		c.String(http.StatusForbidden, "You do not have permission to do that.")
		c.Abort()
	}
}

func paramID(c *gin.Context) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id // zero never matches a row
}

func workspacePath(id int64, page string) string {
	return fmt.Sprintf("/w/%d/%s", id, page)
}

// --- Responses ---

// flash carries one-time data across the redirect that follows every write.
type flash struct {
	Message string            `json:"message,omitempty"`
	Error   string            `json:"error,omitempty"`
	Link    string            `json:"link,omitempty"`
	Errors  map[string]string `json:"errors,omitempty"`
}

func (a *app) setCookie(c *gin.Context, name, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true,
		Secure: strings.HasPrefix(a.cfg.appURL, "https://"), SameSite: http.SameSiteLaxMode,
	})
}

func (a *app) redirect(c *gin.Context, path string, f flash) {
	if f.Message != "" || f.Error != "" || len(f.Errors) > 0 {
		data, _ := json.Marshal(f)
		a.setCookie(c, flashCookie, base64.RawURLEncoding.EncodeToString(data), 60)
	}
	c.Redirect(http.StatusSeeOther, path)
}

func (a *app) takeFlash(c *gin.Context) flash {
	var f flash
	raw, err := c.Cookie(flashCookie)
	if err != nil {
		return f
	}
	a.setCookie(c, flashCookie, "", -1)
	if data, err := base64.RawURLEncoding.DecodeString(raw); err == nil {
		_ = json.Unmarshal(data, &f)
	}
	return f
}

func (a *app) render(c *gin.Context, component string, props inertia.Props) {
	ctx := c.Request.Context()
	f := a.takeFlash(c)
	validation := inertia.ValidationErrors{}
	for field, message := range f.Errors {
		validation[field] = message
	}
	f.Errors = nil

	all := inertia.Props{"flash": f, "user": nil, "workspaces": []workspace{}, "workspace": nil}
	if u := currentUser(c); u != nil {
		list, err := a.store.workspacesFor(ctx, u.ID)
		if err != nil {
			log.Printf("load workspaces: %v", err)
			c.String(http.StatusInternalServerError, "Something went wrong.")
			return
		}
		all["user"], all["workspaces"] = u, list
	}
	if w, ok := c.Get("workspace"); ok {
		all["workspace"] = w
	}
	for key, value := range props {
		all[key] = value
	}

	c.Header("Cache-Control", "no-store")
	r := c.Request.WithContext(inertia.SetValidationErrors(ctx, validation))
	if err := a.inertia.Render(c.Writer, r, component, all); err != nil {
		log.Printf("render %s: %v", component, err)
	}
}

// fail ends the request with an error page, logging anything unexpected.
func (a *app) fail(c *gin.Context, err error) {
	c.Abort()
	if errors.Is(err, errNotFound) {
		c.Status(http.StatusNotFound)
		a.render(c, "NotFound", nil)
		return
	}
	log.Printf("%s %s: %v", c.Request.Method, c.FullPath(), err)
	c.String(http.StatusInternalServerError, "Something went wrong. Please try again.")
}

func bind(c *gin.Context, input any) bool {
	if err := c.ShouldBindJSON(input); err != nil {
		c.String(http.StatusBadRequest, "Invalid request body.")
		return false
	}
	return true
}
