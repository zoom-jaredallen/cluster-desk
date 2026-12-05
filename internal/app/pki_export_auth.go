package app

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

type exportCredential struct {
	ID             []byte `json:"id"`
	PublicKey      []byte `json:"publicKey"`
	BackupEligible bool   `json:"backupEligible"`
	SignCount      uint32 `json:"signCount"`
}
type exportGrant struct {
	Actor       string            `json:"actor"`
	Namespace   string            `json:"namespace"`
	Certificate string            `json:"certificate,omitempty"`
	Public      bool              `json:"public,omitempty"`
	Exporter    string            `json:"exporter,omitempty"`
	Credential  *exportCredential `json:"credential,omitempty"`
}

func (g exportGrant) WebAuthnID() []byte {
	h := sha256.Sum256([]byte(g.Actor + "\x00" + g.Exporter))
	return h[:]
}
func (g exportGrant) WebAuthnName() string        { return g.Exporter }
func (g exportGrant) WebAuthnDisplayName() string { return g.Exporter }
func (g exportGrant) WebAuthnCredentials() []webauthn.Credential {
	c := g.Credential
	if c == nil {
		return nil
	}
	return []webauthn.Credential{{ID: c.ID, PublicKey: c.PublicKey, Flags: webauthn.CredentialFlags{UserVerified: true, BackupEligible: c.BackupEligible}, Authenticator: webauthn.Authenticator{SignCount: c.SignCount}}}
}

type exportAccess struct {
	public         bool
	users          []exportGrant
	policy, notice string
}

func exportDenied() error {
	return kube.E(403, "Certificate export is unavailable for this identity, scope or format. Check the export policy.")
}
func (s *Server) exportAccess(r *http.Request) (exportAccess, error) {
	var result exportAccess
	actor, ns, name := s.principal(r).actor, r.PathValue("ns"), r.PathValue("name")
	if !s.writable(r) || s.Mode == "managed" && (s.principal(r).role != "administrator" || !s.managesNamespace(r, ns)) {
		return result, exportDenied()
	}
	origin := strings.TrimSuffix(s.PublicURL, "/")
	if r.TLS == nil || origin != "https://"+r.Host || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin || r.Header.Get("X-ClusterDesk-Request") != "1" {
		return result, kube.E(403, "Use the configured HTTPS origin to export.")
	}
	file, err := os.Open(os.Getenv("CLUSTERDESK_PKI_EXPORT_POLICY"))
	if err != nil {
		return result, exportDenied()
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, (256<<10)+1))
	if err != nil || len(raw) > 256<<10 {
		return result, exportDenied()
	}
	var policy struct {
		Grants []exportGrant `json:"grants"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&policy) != nil || decoder.Decode(new(any)) != io.EOF {
		return result, exportDenied()
	}
	result.policy = exportDigest(raw)
	result.notice = "No named private exporter is approved for this scope."
	enabled := os.Getenv("CLUSTERDESK_PKI_PRIVATE_EXPORT") == "true"
	if !enabled {
		result.notice = "Private export is disabled on this installation."
	} else if s.Activity == nil || s.Activity.path == "" {
		enabled = false
		result.notice = "Private export requires persistent Activity storage."
	}
	names := map[string]bool{}
	owners := map[string]string{}
	for _, g := range policy.Grants {
		if !kube.Label(g.Actor) || !kube.Label(g.Namespace) || g.Certificate != "" && !kube.Name(g.Certificate) || g.Exporter != "" && !kube.Label(g.Exporter) {
			return result, exportDenied()
		}
		if c := g.Credential; c != nil {
			if g.Exporter == "" || len(c.ID) == 0 || len(c.ID) > 1023 || len(c.PublicKey) == 0 || len(c.PublicKey) > 8192 {
				return result, exportDenied()
			}
			for _, key := range []string{"id:" + string(c.ID), "key:" + string(c.PublicKey)} {
				if previous := owners[key]; previous != "" && previous != g.Exporter {
					return result, exportDenied()
				}
				owners[key] = g.Exporter
			}
		}
		if actor != g.Actor || ns != g.Namespace || g.Certificate != "" && name != g.Certificate {
			continue
		}
		result.public = result.public || g.Public
		if enabled && g.Exporter != "" {
			if names[g.Exporter] {
				return result, exportDenied()
			}
			names[g.Exporter] = true
			result.users = append(result.users, g)
		}
	}
	if !result.public && len(result.users) == 0 {
		return result, exportDenied()
	}
	return result, nil
}

func (a exportAccess) authorize(intent client.PKIExportIntent, source client.PKIExportSource) (exportGrant, error) {
	switch intent.Format {
	case "pem", "der", "chain", "ca":
		if a.public && intent.Exporter == "" && (intent.Format != "ca" || len(source.Ca) > 0) {
			return exportGrant{}, nil
		}
	case "enroll", "pkcs8", "pfx":
		if source.PrivateNotice == "" {
			for _, g := range a.users {
				if g.Exporter == intent.Exporter && (intent.Format == "enroll" || g.Credential != nil) {
					return g, nil
				}
			}
		}
	}
	return exportGrant{}, exportDenied()
}

func exportWebAuthn(origin string) (*webauthn.WebAuthn, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return nil, exportDenied()
	}
	return webauthn.New(&webauthn.Config{RPID: u.Hostname(), RPDisplayName: "Cluster Desk certificate export", RPOrigins: []string{origin}, AuthenticatorSelection: protocol.AuthenticatorSelection{UserVerification: protocol.VerificationRequired}})
}

type exportTicket struct {
	expires           time.Time
	intent            client.PKIExportIntent
	binding, identity string
	session           *webauthn.SessionData
}
type exportWindow struct {
	until time.Time
	count int
}
type exportState struct {
	mu       sync.Mutex
	pending  map[string]exportTicket
	attempts map[string]exportWindow
	counters map[string]uint32
	slots    chan struct{}
}

func newExportState() *exportState {
	return &exportState{pending: map[string]exportTicket{}, attempts: map[string]exportWindow{}, counters: map[string]uint32{}, slots: make(chan struct{}, 2)}
}
func exportNonce() string { b := make([]byte, 32); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func (st *exportState) allow(actor string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(st.attempts, func(_ string, v exportWindow) bool { return !now.Before(v.until) })
	window, ok := st.attempts[actor]
	if !ok {
		if len(st.attempts) >= 512 {
			return false
		}
		window.until = now.Add(time.Minute)
	}
	if window.count >= 60 {
		return false
	}
	window.count++
	st.attempts[actor] = window
	return true
}
func (st *exportState) issue(ticket exportTicket) (string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now()
	maps.DeleteFunc(st.pending, func(_ string, v exportTicket) bool { return !now.Before(v.expires) })
	if len(st.pending) >= 256 {
		return "", kube.E(429, "Too many pending exports. Try again shortly.")
	}
	id := exportNonce()
	st.pending[id] = ticket
	return id, nil
}
func (st *exportState) take(id string) (exportTicket, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	v, ok := st.pending[id]
	delete(st.pending, id)
	return v, ok && time.Now().Before(v.expires)
}

func (s *Server) exportBinding(w http.ResponseWriter, r *http.Request, access exportAccess, begin bool) string {
	const key = "__Host-cd-export"
	cookie, err := r.Cookie(key)
	if err != nil || len(cookie.Value) != 64 {
		if !begin {
			return ""
		}
		cookie = &http.Cookie{Name: key, Value: exportNonce(), Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}
		http.SetCookie(w, cookie)
	}
	return exportDigest([]byte(strings.Join([]string{s.principal(r).actor, cookie.Value, s.Cluster.Base, s.PublicURL, r.PathValue("ns"), r.PathValue("name"), access.policy}, "\x00")))
}
func exportVerifyError() error {
	return kube.E(403, "Passkey verification failed. Start a new review and verify with your approved passkey.")
}
func (st *exportState) verify(wa *webauthn.WebAuthn, user exportGrant, t exportTicket, response string) error {
	parsed, err := protocol.ParseCredentialRequestResponseBytes([]byte(response))
	if err != nil || t.session == nil || user.Credential == nil {
		return exportVerifyError()
	}
	credential, err := wa.ValidateLogin(user, *t.session, parsed)
	if err != nil || credential.Authenticator.CloneWarning || !parsed.Response.AuthenticatorData.Flags.HasUserVerified() {
		return exportVerifyError()
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	id := exportDigest(credential.ID)
	next := credential.Authenticator.SignCount
	if prev := st.counters[id]; prev > 0 && next <= prev {
		return exportVerifyError()
	}
	if next > 0 {
		st.counters[id] = next
	}
	return nil
}
func exportApproval(wa *webauthn.WebAuthn, user exportGrant, t exportTicket, response string) (client.PKIExportApproval, error) {
	var result client.PKIExportApproval
	parsed, err := protocol.ParseCredentialCreationResponseBytes([]byte(response))
	if err != nil || t.session == nil {
		return result, exportVerifyError()
	}
	c, err := wa.CreateCredential(user, *t.session, parsed)
	if err != nil || !c.Flags.UserVerified {
		return result, exportVerifyError()
	}
	// Only the public credential enters the independent trust review. In
	// particular, attestation client data contains the registration challenge.
	raw, err := json.Marshal(exportCredential{c.ID, c.PublicKey, c.Flags.BackupEligible, c.Authenticator.SignCount})
	if err != nil {
		return result, exportVerifyError()
	}
	return client.PKIExportApproval{Credential: string(raw), Fingerprint: exportDigest(raw)}, nil
}
