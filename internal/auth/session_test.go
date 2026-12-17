package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/jfxdev/scout/internal/app"
	"github.com/jfxdev/scout/internal/config"
	"golang.org/x/crypto/bcrypt"
)

// A session is persisted, so it may be presented to a process that restarted in
// the other authentication mode.
func TestSessionFollowsAuthMode(t *testing.T) {
	ctx := context.Background()
	hash, err := bcrypt.GenerateFromPassword([]byte("senha-de-teste"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	public, _ := url.Parse("https://scout.example.org")
	password := config.Config{PublicURL: public, AuthMode: config.AuthPassword, PasswordHash: string(hash), SessionTTL: time.Hour}
	federated := config.Config{PublicURL: public, AuthMode: config.AuthOIDC, SessionTTL: time.Hour,
		OIDCAllowedSubject: []string{"abc"}, OIDCAllowedEmails: []string{"operador@example.org"}}

	signIn := func(a *Auth, subject string) *http.Request {
		w, r := httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil)
		var err error
		if subject == "" {
			_, err = a.Password(w, r, "cliente", "senha-de-teste")
		} else {
			// What FinishOIDC stores after validating the provider's answer.
			_, err = a.start(w, r, subject)
		}
		if err != nil {
			t.Fatal(err)
		}
		next := httptest.NewRequest("GET", "/", nil)
		for _, c := range w.Result().Cookies() {
			next.AddCookie(c)
		}
		return next
	}

	for name, tc := range map[string]struct {
		issued, reopened config.Config
		subject          string
		valid            bool
	}{
		"password kept":            {password, password, "", true},
		"oidc subject kept":        {federated, federated, "sub:abc", true},
		"oidc email kept":          {federated, federated, "email:operador@example.org", true},
		"oidc subject to password": {federated, password, "sub:abc", false},
		"oidc email to password":   {federated, password, "email:operador@example.org", false},
		"password to oidc":         {password, federated, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			db, err := app.Open(ctx, dir)
			if err != nil {
				t.Fatal(err)
			}
			request := signIn(New(tc.issued, db), tc.subject)
			db.Close()
			if db, err = app.Open(ctx, dir); err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			_, err = New(tc.reopened, db).Session(ctx, request)
			if tc.valid && err != nil || !tc.valid && !errors.Is(err, ErrNoSession) {
				t.Fatalf("valid %v: %v", tc.valid, err)
			}
		})
	}
}

// A provider that accepts connections and never answers must not hold a login,
// neither during discovery nor during the signing key fetch logins share.
func TestStalledProvider(t *testing.T) {
	ctx := context.Background()
	db, err := app.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	public, _ := url.Parse("https://scout.example.org")
	stalled := func(issuerURL string) *Auth {
		a := New(config.Config{PublicURL: public, AuthMode: config.AuthOIDC, SessionTTL: time.Hour, OIDCIssuer: issuerURL,
			OIDCClientID: "scout", OIDCClientSecret: "segredo", OIDCAllowedSubject: []string{"abc"}}, db)
		if a.client.Timeout != providerTimeout {
			t.Fatalf("provider client timeout %v", a.client.Timeout)
		}
		a.client.Timeout = 200 * time.Millisecond // the same client, a shorter bound
		return a
	}
	within := func(what string, work func() error) error {
		done := make(chan error, 1)
		go func() { done <- work() }()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			t.Fatalf("%s was not bounded", what)
			return nil
		}
	}

	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer silent.Close()
	a := stalled(silent.URL)
	if err := within("discovery", func() error {
		return a.StartOIDC(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/auth/oidc/start", nil))
	}); err == nil {
		t.Fatal("discovery succeeded")
	}

	provider := newIssuer(t)
	provider.stallKeys = true
	a = stalled(provider.url)
	start := httptest.NewRecorder()
	if err := a.StartOIDC(start, httptest.NewRequest("GET", "/api/auth/oidc/start", nil)); err != nil {
		t.Fatal(err)
	}
	target, _ := url.Parse(start.Header().Get("Location"))
	q := target.Query()
	provider.claims = map[string]any{"iss": provider.url, "aud": "scout", "sub": "abc", "nonce": q.Get("nonce"),
		"exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix()}
	callback := httptest.NewRequest("GET", "/api/auth/oidc/callback?code=c&state="+q.Get("state"), nil)
	for _, c := range start.Result().Cookies() {
		callback.AddCookie(c)
	}
	if err := within("key fetch", func() error { return a.FinishOIDC(httptest.NewRecorder(), callback) }); !errors.Is(err, ErrCredentials) {
		t.Fatal(err)
	}
}
