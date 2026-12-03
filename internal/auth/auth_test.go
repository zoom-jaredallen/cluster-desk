package auth

import (
	"golang.org/x/oauth2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestLoginStateAndExpiry(t *testing.T) {
	s := &Sessions{pending: map[string]entry{}, users: map[string]entry{}, oauth: oauth2.Config{ClientID: "desk", Endpoint: oauth2.Endpoint{AuthURL: "https://id.example/auth"}, RedirectURL: "https://desk.example/auth/callback", Scopes: []string{"openid"}}}
	w := httptest.NewRecorder()
	s.Login(w, httptest.NewRequest("GET", "https://desk.example/auth/login", nil))
	res := w.Result()
	loc, _ := url.Parse(res.Header.Get("Location"))
	q := loc.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" {
		t.Fatal("missing OIDC request proof")
	}
	c := res.Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.Value != q.Get("state") {
		t.Fatal("invalid state cookie")
	}
	r := httptest.NewRequest("GET", "https://desk.example/auth/callback?state=bogus", nil)
	r.AddCookie(c)
	w = httptest.NewRecorder()
	s.Callback(w, r)
	if w.Code != 400 {
		t.Fatal("accepted wrong state")
	}
	s.users["temporary"] = entry{value: "viewer", expires: time.Now().Add(time.Minute)}
	r = httptest.NewRequest("GET", "https://desk.example/", nil)
	r.AddCookie(&http.Cookie{Name: "__Host-cd-session", Value: "temporary"})
	if s.Token(r) != "viewer" {
		t.Fatal("session unavailable")
	}
	s.Logout(httptest.NewRecorder(), r)
	if s.Token(r) != "" {
		t.Fatal("session survived logout")
	}
	s.users["temporary"] = entry{value: "expired", expires: time.Now().Add(-time.Minute)}
	if s.Token(r) != "" {
		t.Fatal("expired session accepted")
	}
}
