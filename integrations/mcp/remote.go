package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const readScope = "clusterdesk.read"

type binding struct {
	Namespace string `json:"namespace"`
	TokenFile string `json:"tokenFile"`
}
type remoteConfig struct {
	Listen           string             `json:"listen"`
	Resource         string             `json:"resource"`
	Issuer           string             `json:"issuer"`
	IntrospectionURL string             `json:"introspectionUrl"`
	ClientID         string             `json:"clientId"`
	ClientSecretFile string             `json:"clientSecretFile"`
	ClusterDeskURL   string             `json:"clusterDeskUrl"`
	ClusterID        string             `json:"clusterId"`
	CertificateFile  string             `json:"certificateFile"`
	KeyFile          string             `json:"keyFile"`
	Subjects         map[string]binding `json:"subjects"`
}

func httpsURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	return u, err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}

func secretFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("credential file unavailable")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 16385))
	value := strings.TrimSpace(string(raw))
	if err != nil || len(raw) > 16384 || value == "" || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("invalid credential file")
	}
	return value, nil
}

type remote struct {
	config remoteConfig
	http   *http.Client
}

// RFC 7662 permits either a single audience string or an array. A dedicated
// access token for this MCP resource must have exactly this audience.
func onlyAudience(raw json.RawMessage, resource string) bool {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return single == resource
	}
	var list []string
	return json.Unmarshal(raw, &list) == nil && len(list) == 1 && list[0] == resource
}

func (s *remote) verify(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	secret, err := secretFile(s.config.ClientSecretFile)
	if err != nil {
		return nil, err
	}
	form := url.Values{"token": {token}, "token_type_hint": {"access_token"}}
	req, err := http.NewRequestWithContext(ctx, "POST", s.config.IntrospectionURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errors.New("invalid introspection configuration")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(s.config.ClientID), url.QueryEscape(secret))
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, errors.New("authorization server unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("authorization server unavailable")
	}
	var claims struct {
		Active          bool
		Iss, Sub, Scope string
		TokenType       string `json:"token_type"`
		Aud             json.RawMessage
		Exp             int64
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (16<<10)+1))
	if err != nil || len(data) > 16<<10 || json.Unmarshal(data, &claims) != nil {
		return nil, errors.New("invalid authorization server response")
	}
	if !claims.Active || !strings.EqualFold(claims.TokenType, "Bearer") || claims.Iss != s.config.Issuer || !onlyAudience(claims.Aud, s.config.Resource) || claims.Sub == "" || claims.Exp <= time.Now().Unix() {
		return nil, auth.ErrInvalidToken
	}
	b, ok := s.config.Subjects[claims.Sub]
	if !ok {
		return nil, auth.ErrInvalidToken
	}
	downstream, err := secretFile(b.TokenFile)
	if err != nil {
		return nil, err
	}
	if token == downstream {
		return nil, auth.ErrInvalidToken
	}
	api, err := client.New(s.config.ClusterDeskURL, downstream, s.http.Transport)
	if err != nil {
		return nil, errors.New("invalid Cluster Desk origin")
	}
	return &auth.TokenInfo{
		UserID:     claims.Sub,
		Scopes:     strings.Fields(claims.Scope),
		Expiration: time.Unix(claims.Exp, 0),
		Extra:      map[string]any{"backend": &backend{namespace: b.Namespace, client: api, cluster: s.config.ClusterID, requireCluster: true}},
	}, nil
}

func remoteHandler(config remoteConfig, transport http.RoundTripper) (http.Handler, error) {
	resource, ok := httpsURL(config.Resource)
	if !ok || resource.EscapedPath() != "/mcp" {
		return nil, errors.New("resource must be a public HTTPS URL ending in /mcp")
	}
	_, issuerOK := httpsURL(config.Issuer)
	_, introOK := httpsURL(config.IntrospectionURL)
	_, deskOK := httpsURL(config.ClusterDeskURL)
	if !issuerOK || !introOK || !deskOK || config.ClientID == "" || !filepath.IsAbs(config.ClientSecretFile) || !validNamespace(config.ClusterID) || len(config.Subjects) == 0 {
		return nil, errors.New("invalid issuer, introspection, backend, cluster or subject configuration")
	}
	if _, err := client.New(config.ClusterDeskURL, "", transport); err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for subject, b := range config.Subjects {
		key := filepath.Clean(b.TokenFile)
		if strings.TrimSpace(subject) == "" || !validNamespace(b.Namespace) || !filepath.IsAbs(key) || used[key] {
			return nil, errors.New("each subject needs a namespace and a distinct absolute tokenFile")
		}
		used[key] = true
	}
	s := remote{config: config, http: &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	// Stateless requests may be handled concurrently; each request's server
	// closure captures only the authenticated subject's own Kubernetes client.
	stream := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		info := auth.TokenInfoFromContext(r.Context())
		return newServer(info.Extra["backend"].(*backend))
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 64 << 10, PropagateRequestCancellation: true})
	origin := resource.Scheme + "://" + resource.Host
	metaPath := "/.well-known/oauth-protected-resource/mcp"
	meta := auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{Resource: config.Resource, AuthorizationServers: []string{config.Issuer}, ScopesSupported: []string{readScope}, BearerMethodsSupported: []string{"header"}})
	mux := http.NewServeMux()
	mux.Handle(metaPath, meta)
	mux.Handle("/mcp", auth.RequireBearerToken(s.verify, &auth.RequireBearerTokenOptions{Scopes: []string{readScope}, ResourceMetadataURL: origin + metaPath})(stream))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !strings.EqualFold(r.Host, resource.Host) || (r.URL.Path == "/mcp" && r.Header.Get("Origin") != "" && r.Header.Get("Origin") != origin) {
			http.Error(w, "Origin denied", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}

func serveRemote(ctx context.Context, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var cfg remoteConfig
	dec := json.NewDecoder(io.LimitReader(f, 1<<20))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&cfg); err != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("invalid remote MCP configuration")
	}
	if cfg.Listen == "" || cfg.CertificateFile == "" || cfg.KeyFile == "" {
		return errors.New("remote MCP requires listen address, TLS certificate and private key")
	}
	h, err := remoteHandler(cfg, nil)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: cfg.Listen, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	go func() {
		<-ctx.Done()
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(stop)
	}()
	err = srv.ListenAndServeTLS(cfg.CertificateFile, cfg.KeyFile)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
