package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/jfxdev/scout/internal/app"
	"github.com/jfxdev/scout/internal/config"
)

// issuer is a minimal identity provider signing whatever claims the test sets.
type issuer struct {
	url    string
	claims map[string]any
	// stallKeys makes the signing key endpoint accept and never answer.
	stallKeys bool
}

func newIssuer(t *testing.T) *issuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &issuer{}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"issuer": p.url, "authorization_endpoint": p.url + "/authorize",
			"token_endpoint": p.url + "/token", "jwks_uri": p.url + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		if p.stallKeys {
			<-r.Context().Done()
			return
		}
		reply(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code_verifier") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		payload, _ := json.Marshal(p.claims)
		signed, _ := signer.Sign(payload)
		token, _ := signed.CompactSerialize()
		reply(w, map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": token})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	p.url = server.URL
	return p
}

func TestOIDC(t *testing.T) {
	provider := newIssuer(t)
	db, err := app.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	public, _ := url.Parse("https://scout.example.org")
	a := New(config.Config{PublicURL: public, AuthMode: config.AuthOIDC, SessionTTL: time.Hour, OIDCIssuer: provider.url,
		OIDCClientID: "scout", OIDCClientSecret: "segredo", OIDCAllowedEmails: []string{"operador@example.org"}}, db)

	login := func(change func(map[string]any)) (*httptest.ResponseRecorder, error) {
		start := httptest.NewRecorder()
		if err := a.StartOIDC(start, httptest.NewRequest("GET", "/api/auth/oidc/start", nil)); err != nil {
			t.Fatal(err)
		}
		target, _ := url.Parse(start.Header().Get("Location"))
		q := target.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != "https://scout.example.org/api/auth/oidc/callback" {
			t.Fatal(target)
		}
		provider.claims = map[string]any{"iss": provider.url, "aud": "scout", "sub": "abc", "nonce": q.Get("nonce"),
			"exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(), "email": "Operador@example.org", "email_verified": true}
		change(provider.claims)
		callback := httptest.NewRequest("GET", "/api/auth/oidc/callback?code=c&state="+q.Get("state"), nil)
		for _, c := range start.Result().Cookies() {
			callback.AddCookie(c)
		}
		done := httptest.NewRecorder()
		return done, a.FinishOIDC(done, callback)
	}

	for name, c := range map[string]struct {
		change func(map[string]any)
		want   error
	}{
		"allowed":          {func(map[string]any) {}, nil},
		"other account":    {func(m map[string]any) { m["email"] = "outra@example.org" }, ErrForbidden},
		"unverified email": {func(m map[string]any) { m["email_verified"] = false }, ErrForbidden},
		"wrong nonce":      {func(m map[string]any) { m["nonce"] = "x" }, ErrCredentials},
		"wrong audience":   {func(m map[string]any) { m["aud"] = "outro" }, ErrCredentials},
		"expired":          {func(m map[string]any) { m["exp"] = time.Now().Add(-time.Hour).Unix() }, ErrCredentials},
	} {
		recorder, err := login(c.change)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		session := httptest.NewRequest("GET", "/", nil)
		for _, cookie := range recorder.Result().Cookies() {
			if cookie.Name == "__Host-scout_session" {
				if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
					t.Errorf("%s: weak cookie %+v", name, cookie)
				}
				session.AddCookie(cookie)
			}
		}
		if _, err := a.Session(context.Background(), session); (err == nil) != (c.want == nil) {
			t.Errorf("%s: session %v", name, err)
		}
	}

	// A callback without the browser's state cookie is refused.
	forged := httptest.NewRequest("GET", "/api/auth/oidc/callback?code=c&state=qualquer", nil)
	if err := a.FinishOIDC(httptest.NewRecorder(), forged); !errors.Is(err, ErrCredentials) {
		t.Fatal(err)
	}
}
