package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	inertia "github.com/romsar/gonertia"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookie    = "session"
	maxLoginFailures = 10
	loginWindow      = 15 * time.Minute
)

// newToken returns a random secret. Only its hash is ever stored.
func newToken() string { return rand.Text() + rand.Text() }

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func passwordMatches(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// dummyHash is compared against when an email is unknown, so response time
// does not reveal which emails have accounts.
var dummyHash = sync.OnceValue(func() string {
	hash, _ := hashPassword("not a real password")
	return hash
})

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email && len(email) <= 254
}

func passwordError(password string) string {
	switch {
	case utf8.RuneCountInString(password) < 8:
		return "Use at least 8 characters."
	case len(password) > 72: // bcrypt's input limit
		return "Use at most 72 bytes."
	}
	return ""
}

// nameError validates a required short name.
func nameError(name string) string {
	switch {
	case name == "":
		return "This field is required."
	case utf8.RuneCountInString(name) > 80:
		return "Use at most 80 characters."
	}
	return ""
}

// throttle limits failed logins in memory, per process.
type throttle struct {
	mu      sync.Mutex
	entries map[string]*throttleEntry
}

type throttleEntry struct {
	failures int
	resetAt  time.Time
}

func newThrottle() *throttle { return &throttle{entries: map[string]*throttleEntry{}} }

func (t *throttle) blocked(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.entries[key]
	return e != nil && time.Now().Before(e.resetAt) && e.failures >= maxLoginFailures
}

func (t *throttle) fail(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	if len(t.entries) > 10_000 {
		for k, e := range t.entries {
			if now.After(e.resetAt) {
				delete(t.entries, k)
			}
		}
	}
	e := t.entries[key]
	if e == nil || now.After(e.resetAt) {
		e = &throttleEntry{resetAt: now.Add(loginWindow)}
		t.entries[key] = e
	}
	e.failures++
}

func (t *throttle) clear(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.entries, key)
}

type credentials struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	Workspace string `json:"workspace"`
	Invite    string `json:"invite"`
}

// withInvite keeps the invitation attached while moving between auth pages.
func withInvite(path, token string) string {
	if token == "" || strings.Trim(token, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
		return path
	}
	return path + "?invite=" + token
}

func (a *app) invitationProps(c *gin.Context) inertia.Props {
	token := c.Query("invite")
	inv, err := a.store.invitationByToken(c.Request.Context(), hashToken(token))
	if err != nil {
		return inertia.Props{"invite": nil}
	}
	return inertia.Props{"invite": gin.H{"token": token, "email": inv.Email, "workspace": inv.workspaceName}}
}

func (a *app) showLogin(c *gin.Context)    { a.render(c, "Auth/Login", a.invitationProps(c)) }
func (a *app) showRegister(c *gin.Context) { a.render(c, "Auth/Register", a.invitationProps(c)) }

func (a *app) login(c *gin.Context) {
	var in credentials
	if !bind(c, &in) {
		return
	}
	email := normalizeEmail(in.Email)
	back := withInvite("/login", in.Invite)
	key := c.ClientIP() + "|" + email
	if a.logins.blocked(key) {
		a.redirect(c, back, flash{Errors: map[string]string{"email": "Too many attempts. Try again in a few minutes."}})
		return
	}
	u, err := a.store.userByEmail(c.Request.Context(), email)
	if err != nil && !errors.Is(err, errNotFound) {
		a.fail(c, err)
		return
	}
	hash := u.passwordHash
	if err != nil {
		hash = dummyHash()
	}
	if !passwordMatches(hash, in.Password) || err != nil {
		a.logins.fail(key)
		a.redirect(c, back, flash{Errors: map[string]string{"email": "That email and password do not match."}})
		return
	}
	a.logins.clear(key)
	a.startSession(c, u.ID, in.Invite)
}

func (a *app) register(c *gin.Context) {
	var in credentials
	if !bind(c, &in) {
		return
	}
	ctx := c.Request.Context()
	name, email, workspaceName := strings.TrimSpace(in.Name), normalizeEmail(in.Email), strings.TrimSpace(in.Workspace)
	_, inviteErr := a.store.invitationByToken(ctx, hashToken(in.Invite))
	invited := inviteErr == nil

	problems := map[string]string{}
	add := func(field, message string) {
		if message != "" {
			problems[field] = message
		}
	}
	add("name", nameError(name))
	if !validEmail(email) {
		add("email", "Enter a valid email address.")
	}
	add("password", passwordError(in.Password))
	if invited {
		workspaceName = ""
	} else {
		add("workspace", nameError(workspaceName))
	}
	back := withInvite("/register", in.Invite)
	if len(problems) > 0 {
		a.redirect(c, back, flash{Errors: problems})
		return
	}

	hash, err := hashPassword(in.Password)
	if err != nil {
		a.fail(c, err)
		return
	}
	id, err := a.store.createUser(ctx, name, email, hash, workspaceName)
	if errors.Is(err, errEmailTaken) {
		a.redirect(c, back, flash{Errors: map[string]string{"email": "An account with this email already exists."}})
		return
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	a.startSession(c, id, in.Invite)
}

func (a *app) startSession(c *gin.Context, userID int64, invite string) {
	token := newToken()
	if err := a.store.createSession(c.Request.Context(), userID, hashToken(token)); err != nil {
		a.fail(c, err)
		return
	}
	a.setCookie(c, sessionCookie, token, int(sessionLifetime.Seconds()))
	next := "/"
	if withInvite("", invite) != "" {
		next = "/invite/" + invite
	}
	a.redirect(c, next, flash{})
}

func (a *app) logout(c *gin.Context) {
	token, _ := c.Cookie(sessionCookie)
	if err := a.store.deleteSession(c.Request.Context(), hashToken(token)); err != nil {
		a.fail(c, err)
		return
	}
	a.setCookie(c, sessionCookie, "", -1)
	a.redirect(c, "/login", flash{})
}

func (a *app) showAccount(c *gin.Context) { a.render(c, "Account", nil) }

func (a *app) updateAccount(c *gin.Context) {
	var in struct {
		Name string `json:"name"`
	}
	if !bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if message := nameError(name); message != "" {
		a.redirect(c, "/account", flash{Errors: map[string]string{"name": message}})
		return
	}
	if err := a.store.updateUserName(c.Request.Context(), currentUser(c).ID, name); err != nil {
		a.fail(c, err)
		return
	}
	a.redirect(c, "/account", flash{Message: "Profile updated."})
}

func (a *app) changePassword(c *gin.Context) {
	var in struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if !bind(c, &in) {
		return
	}
	u := currentUser(c)
	problems := map[string]string{}
	if !passwordMatches(u.passwordHash, in.Current) {
		problems["current"] = "That is not your current password."
	}
	if message := passwordError(in.Password); message != "" {
		problems["password"] = message
	}
	if len(problems) > 0 {
		a.redirect(c, "/account", flash{Errors: problems})
		return
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		a.fail(c, err)
		return
	}
	token, _ := c.Cookie(sessionCookie)
	if err := a.store.updatePassword(c.Request.Context(), u.ID, hash, hashToken(token)); err != nil {
		a.fail(c, err)
		return
	}
	a.redirect(c, "/account", flash{Message: "Password changed. Other devices were signed out."})
}
