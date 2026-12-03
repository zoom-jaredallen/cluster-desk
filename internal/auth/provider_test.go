package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// Exercise discovery, PKCE exchange, nonce binding and JWKS signature verification.
func TestOIDCProviderRoundTrip(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	var issuer, nonce, challenge string
	parts := func(v any) string { d, _ := json.Marshal(v); return enc(d) }
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/keys":
			json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "test", "n": enc(private.N.Bytes()), "e": enc(big.NewInt(int64(private.E)).Bytes())}}})
		case "/token":
			digest := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if enc(digest[:]) != challenge || r.FormValue("code") != "grant" {
				http.Error(w, "invalid grant", 400)
				return
			}
			claims := map[string]any{"iss": issuer, "aud": "desk", "sub": "alice", "iat": time.Now().Unix(), "exp": time.Now().Add(10 * time.Minute).Unix(), "nonce": nonce}
			msg := parts(map[string]string{"alg": "RS256", "kid": "test"}) + "." + parts(claims)
			sum := sha256.Sum256([]byte(msg))
			sig, err := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, sum[:])
			if err != nil {
				t.Error(err)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"token_type": "Bearer", "access_token": "access", "id_token": msg + "." + enc(sig)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	issuer = provider.URL
	t.Setenv("CLUSTERDESK_OIDC_ISSUER", issuer)
	t.Setenv("CLUSTERDESK_PUBLIC_URL", "https://desk.example")
	t.Setenv("CLUSTERDESK_OIDC_CLIENT_ID", "desk")
	t.Setenv("CLUSTERDESK_OIDC_CLIENT_SECRET", "test")
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, provider.Client())
	sessions, err := FromEnv(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	sessions.Login(w, httptest.NewRequest("GET", "https://desk.example/auth/login", nil))
	loc, _ := url.Parse(w.Header().Get("Location"))
	nonce = loc.Query().Get("nonce")
	challenge = loc.Query().Get("code_challenge")
	r := httptest.NewRequestWithContext(ctx, "GET", "https://desk.example/auth/callback?code=grant&state="+url.QueryEscape(loc.Query().Get("state")), nil)
	r.AddCookie(w.Result().Cookies()[0])
	w = httptest.NewRecorder()
	sessions.Callback(w, r)
	if w.Code != 303 {
		t.Fatalf("callback: %d %s", w.Code, w.Body.String())
	}
	browser := httptest.NewRequest("GET", "https://desk.example/api/v1/inventory", nil)
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-cd-session" {
			if strings.Contains(c.Value, ".") || !c.HttpOnly || !c.Secure {
				t.Fatal("unexpected session cookie")
			}
			browser.AddCookie(c)
		}
	}
	if token := sessions.Token(browser); strings.Count(token, ".") != 2 {
		t.Fatal("missing signed upstream ID token")
	}
	sessions.Logout(httptest.NewRecorder(), browser)
	if sessions.Token(browser) != "" {
		t.Fatal("logout retained identity")
	}
}
