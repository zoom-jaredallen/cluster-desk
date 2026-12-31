package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// The mounted directory is operator-owned. Never serialize this configuration
// into a session, a review, a diagnostic or an API response.
type federationConfig struct {
	ID    string           `json:"id"`
	Seed  string           `json:"seed,omitempty"`
	Peers []federationPeer `json:"peers"`
}
type federationPeer struct {
	ID        string                     `json:"id"`
	Label     string                     `json:"label"`
	Origin    string                     `json:"origin"`
	PublicKey string                     `json:"publicKey,omitempty"`
	Allow     []string                   `json:"allow,omitempty"`
	Grants    map[string]federationGrant `json:"grants,omitempty"`
}
type federationGrant struct {
	Account string `json:"account"`
	Role    string `json:"role"`
	Export  bool   `json:"export,omitempty"`
}
type fleetSite struct{ ID, Label, Origin, State string }
type federationRuntime struct {
	file      string
	transport http.RoundTripper
	mu        sync.Mutex
	pins      map[string]string
	used      map[string]int64
}
type federationContext struct{ issuer, fingerprint, subject string }
type federationKey struct{}

func (s *Server) fleetAudience(r *http.Request) string {
	auth, _ := r.Context().Value(federationKey{}).(federationContext)
	return auth.issuer
}
func (s *Server) fleetTrust(r *http.Request) string {
	auth, _ := r.Context().Value(federationKey{}).(federationContext)
	return auth.fingerprint
}
func (s *Server) fleetFile() string {
	if s.federation.file != "" {
		return s.federation.file
	}
	return os.Getenv("CLUSTERDESK_FLEET_FILE")
}
func validFleetOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return len(origin) <= 512 && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && "https://"+u.Host == origin && strings.ToLower(origin) == origin && !strings.HasSuffix(u.Hostname(), ".") && !strings.HasSuffix(origin, ":443") && !strings.ContainsAny(u.Host, "%\\")
}
func (c federationConfig) peer(id string) (federationPeer, bool) {
	for _, p := range c.Peers {
		if p.ID == id {
			return p, true
		}
	}
	return federationPeer{}, false
}
func (c federationConfig) privateKey() ed25519.PrivateKey {
	b, err := base64.StdEncoding.DecodeString(c.Seed)
	if err != nil || len(b) != ed25519.SeedSize {
		return nil
	}
	return ed25519.NewKeyFromSeed(b)
}
func (p federationPeer) key() ed25519.PublicKey {
	b, err := base64.StdEncoding.DecodeString(p.PublicKey)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil
	}
	return b
}
func (s *Server) fleetConfig() (federationConfig, error) {
	file := s.fleetFile()
	if file == "" {
		return federationConfig{ID: "local"}, nil
	}
	invalid := kube.E(409, "Installation directory is invalid or trust changed. Review the mounted configuration.")
	f, err := os.Open(file)
	if err != nil {
		return federationConfig{}, invalid
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(raw) > 65536 {
		return federationConfig{}, invalid
	}
	var c federationConfig
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || !kube.Label(c.ID) || len(c.Peers) > 100 {
		return federationConfig{}, invalid
	}
	origin := strings.TrimSuffix(s.PublicURL, "/")
	seenID := map[string]bool{c.ID: true}
	seenOrigin := map[string]bool{origin: true}
	seenKey := map[string]bool{}
	var pub string
	if c.Seed != "" {
		sk := c.privateKey()
		if sk == nil || s.Mode != "managed" || !validFleetOrigin(origin) {
			return federationConfig{}, invalid
		}
		pub = base64.StdEncoding.EncodeToString(sk.Public().(ed25519.PublicKey))
		seenKey[pub] = true
	}
	pins := map[string]string{"": c.ID + "|" + pub}
	for _, p := range c.Peers {
		if !kube.Label(p.ID) || seenID[p.ID] || !validFleetOrigin(p.Origin) || seenOrigin[p.Origin] || strings.TrimSpace(p.Label) == "" || len(p.Label) > 100 {
			return federationConfig{}, invalid
		}
		seenID[p.ID], seenOrigin[p.Origin] = true, true
		if p.PublicKey != "" {
			if p.key() == nil || seenKey[p.PublicKey] || base64.StdEncoding.EncodeToString(p.key()) != p.PublicKey {
				return federationConfig{}, invalid
			}
			seenKey[p.PublicKey] = true
		}
		if len(p.Allow)+len(p.Grants) > 0 && (p.PublicKey == "" || pub == "") {
			return federationConfig{}, invalid
		}
		for _, name := range p.Allow {
			if !kube.Label(name) {
				return federationConfig{}, invalid
			}
		}
		for name, g := range p.Grants {
			if !kube.Label(name) || !kube.Label(g.Account) || !slices.Contains([]string{"viewer", "operator", "administrator"}, g.Role) || g.Export && g.Role != "administrator" {
				return federationConfig{}, invalid
			}
		}
		pins["id:"+p.ID] = p.Origin + "|" + p.PublicKey
		pins["origin:"+p.Origin] = p.ID
	}
	// A mounted update can revoke, disconnect or rename immediately. Replacing
	// a pinned origin/key requires deliberate re-enrolment and restart.
	rt := &s.federation
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.pins == nil {
		rt.pins = pins
	} else {
		for k, v := range pins {
			if rt.pins[k] != v {
				return federationConfig{}, invalid
			}
		}
	}
	return c, nil
}
func (s *Server) fleetLocal() (fleetSite, error) {
	c, err := s.fleetConfig()
	label := s.ClusterName
	if label == "" {
		label = "Local cluster"
	}
	return fleetSite{ID: c.ID, Label: label, Origin: strings.TrimSuffix(s.PublicURL, "/")}, err
}
func (s *Server) fleetSites(r *http.Request) ([]fleetSite, error) {
	c, err := s.fleetConfig()
	if err != nil {
		return nil, err
	}
	sites := make([]fleetSite, 0, len(c.Peers))
	for _, p := range c.Peers {
		state := "signin"
		if slices.Contains(p.Allow, s.principal(r).actor) {
			state = "unknown"
		}
		sites = append(sites, fleetSite{ID: p.ID, Label: p.Label, Origin: p.Origin, State: state})
	}
	return sites, nil
}

const federationHeader = "X-ClusterDesk-Federation"
const federationMax = 512 << 10
const federationTTL = 30

type federationClaim struct {
	Version                                                    int
	Issuer, Origin, Audience, Destination, Subject, URI, Nonce string
	Issued                                                     int64
}

func federationPath(path string) bool {
	return path == "/api/v1/federation/summary" || path == "/api/v1/federation/search" || path == "/api/v1/federation/export"
}
func federationReply(token string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte("clusterdesk-reply-v1\n" + token + "\n" + hex.EncodeToString(sum[:]))
}
func (s *Server) fleetRemote(r *http.Request, id, path string, out any) error {
	c, err := s.fleetConfig()
	if err != nil {
		return err
	}
	p, ok := c.peer(id)
	subject := s.principal(r).actor
	if !ok {
		return kube.E(409, "Unknown installation.")
	}
	if !slices.Contains(p.Allow, subject) || s.Mode != "managed" || s.fleetAudience(r) != "" {
		return kube.E(401, "Sign in at the destination.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Origin+path, nil)
	if err != nil || !federationPath(req.URL.Path) || req.URL.RequestURI() != path || req.URL.RawPath != "" || len(path) > 8192 {
		return kube.E(400, "Invalid federation request.")
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	claim := federationClaim{1, c.ID, strings.TrimSuffix(s.PublicURL, "/"), id, p.Origin, subject, path, hex.EncodeToString(nonce[:]), time.Now().Unix()}
	raw, _ := json.Marshal(claim)
	enc := base64.RawURLEncoding
	token := enc.EncodeToString(raw) + "." + enc.EncodeToString(ed25519.Sign(c.privateKey(), append([]byte("GET\n"), raw...)))
	req.Header.Set(federationHeader, token)
	h := http.Client{Transport: s.federation.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := h.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return kube.E(504, "Installation timed out.")
		}
		if r.Context().Err() != nil {
			return r.Context().Err()
		}
		return kube.E(502, "Installation is offline.")
	}
	defer resp.Body.Close()
	invalid := kube.E(409, "Peer identity or protocol changed. Check trust before reconnecting.")
	switch resp.StatusCode {
	case 200:
	case 401, 403:
		return kube.E(resp.StatusCode, "Installation access is unavailable.")
	case 404, 409, 405:
		return invalid
	default:
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return invalid
		}
		return kube.E(502, "Installation unavailable.")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, federationMax+1))
	sig, parseErr := enc.DecodeString(resp.Header.Get(federationHeader))
	if err != nil || len(body) > federationMax || parseErr != nil || !ed25519.Verify(p.key(), federationReply(token, body), sig) {
		return invalid
	}
	// A disconnect while a request was in flight must discard its late result.
	current, err := s.fleetConfig()
	if err != nil {
		return err
	}
	peer, ok := current.peer(id)
	if !ok || peer.PublicKey != p.PublicKey || peer.Origin != p.Origin || !slices.Contains(peer.Allow, subject) {
		return kube.E(403, "Peer grant revoked.")
	}
	if json.Unmarshal(body, out) != nil {
		return invalid
	}
	return nil
}

func (s *Server) federationAllowed(p federationPeer, subject, path string) (principal, bool) {
	g, ok := p.Grants[subject]
	if !ok || path == "/api/v1/federation/export" && !g.Export {
		return principal{}, false
	}
	role := s.Managed.roles[g.Account]
	if s.Accounts != nil {
		role = s.Accounts.Role(g.Account)
	}
	if role != g.Role {
		return principal{}, false
	}
	return principal{g.Account, role}, true
}

// Inbound grants are single-use, have a fixed read audience and never enter
// the general login/session flow. Neither bearer tokens nor cookies are used.
func (s *Server) federationIdentity(r *http.Request) (*http.Request, ed25519.PrivateKey, error) {
	denied := kube.E(403, "Peer read access denied.")
	if s.Mode != "managed" || s.Managed == nil || r.Method != http.MethodGet || !federationPath(r.URL.Path) || r.URL.RawPath != "" || r.URL.EscapedPath() != r.URL.Path || "https://"+r.Host != strings.TrimSuffix(s.PublicURL, "/") || len(r.Header.Values(federationHeader)) != 1 || len(r.Header.Get(federationHeader)) > 16384 || len(r.Header.Values("Authorization")) > 0 || len(r.Header.Values("Cookie")) > 0 {
		return nil, nil, denied
	}
	c, err := s.fleetConfig()
	if err != nil {
		return nil, nil, err
	}
	enc := base64.RawURLEncoding
	payload, proof, ok := strings.Cut(r.Header.Get(federationHeader), ".")
	raw, e1 := enc.DecodeString(payload)
	sig, e2 := enc.DecodeString(proof)
	var cl federationClaim
	now := time.Now().Unix()
	if !ok || e1 != nil || e2 != nil || json.Unmarshal(raw, &cl) != nil || cl.Version != 1 || cl.Issued < now-federationTTL || cl.Issued > now+5 || len(cl.Nonce) != 32 || cl.Audience != c.ID || cl.Destination != "https://"+r.Host || cl.URI != r.URL.RequestURI() {
		return nil, nil, denied
	}
	p, ok := c.peer(cl.Issuer)
	if !ok || p.Origin != cl.Origin || p.key() == nil || !ed25519.Verify(p.key(), append([]byte("GET\n"), raw...), sig) {
		return nil, nil, denied
	}
	who, allowed := s.federationAllowed(p, cl.Subject, r.URL.Path)
	if !allowed {
		return nil, nil, denied
	}
	rt := &s.federation
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.used == nil {
		rt.used = make(map[string]int64)
	}
	for k, expires := range rt.used {
		if expires < now {
			delete(rt.used, k)
		}
	}
	key := p.ID + "/" + cl.Nonce
	if _, duplicate := rt.used[key]; duplicate || len(rt.used) >= 4096 {
		return nil, nil, denied
	}
	rt.used[key] = cl.Issued + federationTTL
	ctx := context.WithValue(r.Context(), principalKey{}, who)
	ctx = context.WithValue(ctx, federationKey{}, federationContext{p.ID, deskDigest([]byte(p.PublicKey + "\x00" + cl.Subject)), cl.Subject})
	return r.WithContext(ctx), c.privateKey(), nil
}

type federationResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *federationResponse) Header() http.Header { return w.header }
func (w *federationResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *federationResponse) Write(b []byte) (int, error) {
	if w.body.Len()+len(b) > federationMax {
		w.status = 502
		return 0, io.ErrShortWrite
	}
	w.WriteHeader(200)
	return w.body.Write(b)
}
func (s *Server) serveFederation(w http.ResponseWriter, r *http.Request, next http.Handler) {
	w.Header().Set("Cache-Control", "no-store")
	req, key, err := s.federationIdentity(r)
	if err != nil {
		fail(w, err)
		return
	}
	reply := &federationResponse{header: make(http.Header)}
	next.ServeHTTP(reply, req)
	// Recheck the mapped account and exact grant after potentially slow cluster reads.
	auth := req.Context().Value(federationKey{}).(federationContext)
	current, err := s.fleetConfig()
	peer, found := current.peer(auth.issuer)
	who, allowed := s.federationAllowed(peer, auth.subject, req.URL.Path)
	if err != nil || !found || !allowed || who != s.principal(req) {
		reply.status = http.StatusForbidden
	} else if reply.status == 0 {
		reply.status = http.StatusBadGateway
	}
	if s.Activity != nil && r.URL.Path == "/api/v1/federation/export" {
		_ = s.Activity.record(ActivityEntry{Time: time.Now().UTC(), Actor: s.principal(req).actor, Action: "Export release evidence", Resource: s.fleetAudience(req), Status: reply.status, RequestID: w.Header().Get("X-Request-ID")})
	}
	if reply.status != 200 {
		fail(w, kube.E(reply.status, "Federated read unavailable."))
		return
	}
	signature := ed25519.Sign(key, federationReply(r.Header.Get(federationHeader), reply.body.Bytes()))
	w.Header().Set(federationHeader, base64.RawURLEncoding.EncodeToString(signature))
	w.Header().Set("Content-Type", "application/json")
	jsonFailures.writeBody(w, reply.body.Bytes())
}
