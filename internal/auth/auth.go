// Package auth keeps OIDC tokens server-side for short-lived browser sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type entry struct {
	value, nonce string
	expires      time.Time
}
type Sessions struct {
	mu             sync.Mutex
	pending, users map[string]entry
	oauth          oauth2.Config
	verify         *oidc.IDTokenVerifier
}

func FromEnv(ctx context.Context) (*Sessions, error) {
	issuer, id, secret, public := os.Getenv("CLUSTERDESK_OIDC_ISSUER"), os.Getenv("CLUSTERDESK_OIDC_CLIENT_ID"), os.Getenv("CLUSTERDESK_OIDC_CLIENT_SECRET"), os.Getenv("CLUSTERDESK_PUBLIC_URL")
	if issuer == "" && id == "" && secret == "" {
		return nil, nil
	}
	u, err := url.Parse(public)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || id == "" || !strings.HasPrefix(issuer, "https://") {
		return nil, errors.New("OIDC needs HTTPS issuer, client ID and HTTPS public origin")
	}
	p, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return nil, err
	}
	return &Sessions{pending: map[string]entry{}, users: map[string]entry{}, oauth: oauth2.Config{ClientID: id, ClientSecret: secret, Endpoint: p.Endpoint(), RedirectURL: strings.TrimRight(public, "/") + "/auth/callback", Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}, verify: p.Verifier(&oidc.Config{ClientID: id})}, nil
}
func key() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
func cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func prune(m map[string]entry) {
	now := time.Now()
	for k, v := range m {
		if !v.expires.After(now) {
			delete(m, k)
		}
	}
}
func (s *Sessions) Login(w http.ResponseWriter, r *http.Request) {
	state, nonce, pkce := key(), key(), oauth2.GenerateVerifier()
	s.mu.Lock()
	prune(s.pending)
	if len(s.pending) >= 256 {
		s.mu.Unlock()
		http.Error(w, "Too many pending logins", 429)
		return
	}
	s.pending[state] = entry{pkce, nonce, time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	cookie(w, "__Host-cd-flow", state, 300)
	http.Redirect(w, r, s.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(pkce), oidc.Nonce(nonce)), http.StatusFound)
}
func (s *Sessions) Callback(w http.ResponseWriter, r *http.Request) {
	flow, err := r.Cookie("__Host-cd-flow")
	if err != nil || subtle.ConstantTimeCompare([]byte(flow.Value), []byte(r.URL.Query().Get("state"))) != 1 {
		http.Error(w, "Invalid login state", 400)
		return
	}
	s.mu.Lock()
	e, ok := s.pending[flow.Value]
	delete(s.pending, flow.Value)
	s.mu.Unlock()
	cookie(w, "__Host-cd-flow", "", -1)
	if !ok || !e.expires.After(time.Now()) {
		http.Error(w, "Login expired", 401)
		return
	}
	tok, err := s.oauth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(e.value))
	if err != nil {
		http.Error(w, "Login exchange failed", 401)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := s.verify.Verify(r.Context(), raw)
	if err != nil || id.Nonce != e.nonce {
		http.Error(w, "Invalid identity token", 401)
		return
	}
	handle := key()
	expiry := time.Now().Add(time.Hour)
	if id.Expiry.Before(expiry) {
		expiry = id.Expiry
	}
	s.mu.Lock()
	prune(s.users)
	if len(s.users) >= 512 {
		s.mu.Unlock()
		http.Error(w, "Too many active sessions", 429)
		return
	}
	s.users[handle] = entry{value: raw, expires: expiry}
	s.mu.Unlock()
	cookie(w, "__Host-cd-session", handle, int(time.Until(expiry).Seconds()))
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
func (s *Sessions) Token(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	if s == nil {
		return ""
	}
	c, err := r.Cookie("__Host-cd-session")
	if err != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.users[c.Value]
	if !e.expires.After(time.Now()) {
		delete(s.users, c.Value)
		return ""
	}
	return e.value
}
func (s *Sessions) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("__Host-cd-session"); err == nil {
		s.mu.Lock()
		delete(s.users, c.Value)
		s.mu.Unlock()
	}
	cookie(w, "__Host-cd-session", "", -1)
	w.WriteHeader(204)
}
