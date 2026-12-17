// Package auth authenticates the operator and keeps server side sessions.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jfxdev/scout/internal/config"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

var (
	ErrNoSession   = errors.New("sessão ausente ou expirada")
	ErrCredentials = errors.New("credenciais inválidas")
	ErrThrottled   = errors.New("muitas tentativas; aguarde um minuto")
	ErrForbidden   = errors.New("esta conta não é a do operador")
)

const (
	CSRFHeader   = "X-CSRF-Token"
	sessionName  = "scout_session"
	flowName     = "scout_oidc"
	flowLifetime = 10 * time.Minute
	// providerTimeout bounds every request to the identity provider, including
	// the signing key fetches that logins share.
	providerTimeout = 15 * time.Second
	// passwordSubject identifies sessions opened with the operator password;
	// federated ones start with "sub:" or "email:".
	passwordSubject = "operador"
)

type Session struct {
	Subject string
	CSRF    string
}

// flow is a login in progress. It travels in a signed cookie, so starting
// logins holds no server state that others could exhaust.
type flow struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Expires  int64  `json:"expires"`
}

type Auth struct {
	cfg    config.Config
	db     *sql.DB
	client *http.Client
	// key signs login flows; a restart drops those in progress.
	key []byte

	mu       sync.Mutex
	tries    map[string][]time.Time
	provider *oidc.Provider
}

func New(cfg config.Config, db *sql.DB) *Auth {
	return &Auth{cfg: cfg, db: db, client: &http.Client{Timeout: providerTimeout}, key: []byte(random()), tries: map[string][]time.Time{}}
}

func (a *Auth) sign(payload string) string {
	mac := hmac.New(sha256.New, a.key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *Auth) seal(f flow) (string, error) {
	raw, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + a.sign(payload), nil
}

func (a *Auth) unseal(value string) (flow, bool) {
	var f flow
	payload, signature, ok := strings.Cut(value, ".")
	if !ok || !hmac.Equal([]byte(signature), []byte(a.sign(payload))) {
		return f, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(raw, &f) != nil {
		return f, false
	}
	return f, time.Now().Unix() < f.Expires
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (a *Auth) secure() bool { return a.cfg.PublicURL.Scheme == "https" }

// cookieName uses the __Host- prefix whenever the cookie is secure.
func (a *Auth) cookieName(name string) string {
	if a.secure() {
		return "__Host-" + name
	}
	return name
}

func (a *Auth) cookie(name, value string, ttl time.Duration) *http.Cookie {
	c := &http.Cookie{Name: a.cookieName(name), Value: value, Path: "/", HttpOnly: true, Secure: a.secure(), SameSite: http.SameSiteLaxMode}
	if ttl > 0 {
		c.MaxAge = int(ttl.Seconds())
	} else {
		c.MaxAge = -1
	}
	return c
}

func (a *Auth) start(w http.ResponseWriter, r *http.Request, subject string) (Session, error) {
	token := random()
	s := Session{Subject: subject, CSRF: random()}
	now := time.Now()
	// A new login replaces the session of this browser and drops expired ones.
	old := ""
	if c, err := r.Cookie(a.cookieName(sessionName)); err == nil {
		old = digest(c.Value)
	}
	if _, err := a.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE expires_at <= ? OR token_hash = ?", now.Unix(), old); err != nil {
		return s, err
	}
	if _, err := a.db.ExecContext(r.Context(), "INSERT INTO sessions(token_hash, subject, csrf, expires_at) VALUES (?, ?, ?, ?)",
		digest(token), s.Subject, s.CSRF, now.Add(a.cfg.SessionTTL).Unix()); err != nil {
		return s, err
	}
	http.SetCookie(w, a.cookie(sessionName, token, a.cfg.SessionTTL))
	return s, nil
}

// Session returns the session of the request.
func (a *Auth) Session(ctx context.Context, r *http.Request) (Session, error) {
	var s Session
	c, err := r.Cookie(a.cookieName(sessionName))
	if err != nil {
		return s, ErrNoSession
	}
	err = a.db.QueryRowContext(ctx, "SELECT subject, csrf FROM sessions WHERE token_hash = ? AND expires_at > ?",
		digest(c.Value), time.Now().Unix()).Scan(&s.Subject, &s.CSRF)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNoSession
	}
	if err != nil {
		return s, err
	}
	// Sessions survive restarts, so each must still fit the mode in force: after
	// leaving OIDC its sessions end, and so do those of accounts removed from
	// the allow list.
	allowed := false
	switch a.cfg.AuthMode {
	case config.AuthPassword:
		allowed = s.Subject == passwordSubject
	case config.AuthOIDC:
		allowed = a.allowedSubject(s.Subject)
	}
	if !allowed {
		return Session{}, ErrNoSession
	}
	return s, nil
}

// SameOrigin rejects requests a browser marks as coming from another site.
func (a *Auth) SameOrigin(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		return origin == a.cfg.PublicURL.Scheme+"://"+a.cfg.PublicURL.Host
	}
	site := r.Header.Get("Sec-Fetch-Site")
	return site == "" || site == "same-origin" || site == "none"
}

// ValidCSRF checks the token a write request must carry.
func ValidCSRF(r *http.Request, s Session) bool {
	got := r.Header.Get(CSRFHeader)
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.CSRF)) == 1
}

func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) error {
	http.SetCookie(w, a.cookie(sessionName, "", 0))
	c, err := r.Cookie(a.cookieName(sessionName))
	if err != nil {
		return nil
	}
	_, err = a.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token_hash = ?", digest(c.Value))
	return err
}

// attempt records a login try and reports whether it may proceed: five per
// minute for each client and thirty overall.
func (a *Auth) attempt(client string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	limit := time.Now().Add(-time.Minute)
	for key, times := range a.tries {
		times = slices.DeleteFunc(times, func(t time.Time) bool { return t.Before(limit) })
		if len(times) == 0 {
			delete(a.tries, key)
		} else {
			a.tries[key] = times
		}
	}
	if len(a.tries[client]) >= 5 || len(a.tries["*"]) >= 30 {
		return false
	}
	a.tries[client] = append(a.tries[client], time.Now())
	a.tries["*"] = append(a.tries["*"], time.Now())
	return true
}

// Password signs the operator in with the configured password.
func (a *Auth) Password(w http.ResponseWriter, r *http.Request, client, password string) (Session, error) {
	if a.cfg.AuthMode != config.AuthPassword {
		return Session{}, ErrCredentials
	}
	if !a.attempt(client) {
		return Session{}, ErrThrottled
	}
	if bcrypt.CompareHashAndPassword([]byte(a.cfg.PasswordHash), []byte(password)) != nil {
		return Session{}, ErrCredentials
	}
	return a.start(w, r, passwordSubject)
}

func (a *Auth) oauth(ctx context.Context) (*oauth2.Config, *oidc.Provider, error) {
	a.mu.Lock()
	provider := a.provider
	a.mu.Unlock()
	if provider == nil {
		var err error
		// Discovery is deferred so that Scout starts while the issuer is down.
		provider, err = oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), a.client), a.cfg.OIDCIssuer)
		if err != nil {
			return nil, nil, err
		}
		a.mu.Lock()
		a.provider = provider
		a.mu.Unlock()
	}
	return &oauth2.Config{
		ClientID:     a.cfg.OIDCClientID,
		ClientSecret: a.cfg.OIDCClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  strings.TrimRight(a.cfg.PublicURL.String(), "/") + "/api/auth/oidc/callback",
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}, provider, nil
}

// StartOIDC sends the browser to the identity provider.
func (a *Auth) StartOIDC(w http.ResponseWriter, r *http.Request) error {
	conf, _, err := a.oauth(r.Context())
	if err != nil {
		return err
	}
	f := flow{State: random(), Nonce: random(), Verifier: oauth2.GenerateVerifier(), Expires: time.Now().Add(flowLifetime).Unix()}
	sealed, err := a.seal(f)
	if err != nil {
		return err
	}
	http.SetCookie(w, a.cookie(flowName, sealed, flowLifetime))
	http.Redirect(w, r, conf.AuthCodeURL(f.State, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier)), http.StatusFound)
	return nil
}

// FinishOIDC validates the answer of the provider and opens a session.
func (a *Auth) FinishOIDC(w http.ResponseWriter, r *http.Request) error {
	state := r.URL.Query().Get("state")
	c, err := r.Cookie(a.cookieName(flowName))
	http.SetCookie(w, a.cookie(flowName, "", 0))
	if err != nil || state == "" {
		return ErrCredentials
	}
	f, ok := a.unseal(c.Value)
	if !ok || f.State != state {
		return ErrCredentials
	}
	conf, provider, err := a.oauth(r.Context())
	if err != nil {
		return err
	}
	ctx := oidc.ClientContext(r.Context(), a.client)
	token, err := conf.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return ErrCredentials
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := provider.Verifier(&oidc.Config{ClientID: a.cfg.OIDCClientID}).Verify(ctx, raw)
	if err != nil || id.Nonce != f.Nonce {
		return ErrCredentials
	}
	var claims struct {
		Email    string `json:"email"`
		Verified any    `json:"email_verified"`
	}
	if err := id.Claims(&claims); err != nil {
		return ErrCredentials
	}
	subject := "sub:" + id.Subject
	if !a.allowedSubject(subject) {
		// An address counts only when the provider says it was verified.
		if claims.Verified != true && claims.Verified != "true" {
			return ErrForbidden
		}
		subject = "email:" + strings.ToLower(claims.Email)
		if !a.allowedSubject(subject) {
			return ErrForbidden
		}
	}
	_, err = a.start(w, r, subject)
	return err
}

func (a *Auth) allowedSubject(subject string) bool {
	if sub, ok := strings.CutPrefix(subject, "sub:"); ok {
		return slices.Contains(a.cfg.OIDCAllowedSubject, sub)
	}
	email, ok := strings.CutPrefix(subject, "email:")
	return ok && email != "" && slices.ContainsFunc(a.cfg.OIDCAllowedEmails, func(v string) bool { return strings.EqualFold(v, email) })
}
