package app

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const (
	fleetCursorLifetime   = 5 * time.Minute
	fleetCursorLimit      = 8192
	fleetInnerCursorLimit = 5500
	fleetKubeCursorLimit  = 3000
)

type fleetCursorCodec struct {
	once sync.Once
	aead cipher.AEAD
	err  error
}

type fleetCursorEnvelope struct {
	Until int64           `json:"until"`
	Value json.RawMessage `json:"value"`
}

func (f *fleetCursorCodec) initialize() {
	f.once.Do(func() {
		var key [32]byte
		if _, f.err = rand.Read(key[:]); f.err == nil {
			var block cipher.Block
			if block, f.err = aes.NewCipher(key[:]); f.err == nil {
				f.aead, f.err = cipher.NewGCMWithRandomNonce(block)
			}
		}
	})
}

func (f *fleetCursorCodec) seal(value any, binding []byte) (string, error) {
	f.initialize()
	if f.err != nil {
		return "", f.err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(fleetCursorEnvelope{time.Now().Add(fleetCursorLifetime).Unix(), data})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(f.aead.Seal(nil, nil, body, binding)), nil
}

func (f *fleetCursorCodec) open(token string, binding []byte, out any) error {
	f.initialize()
	if f.err != nil {
		return f.err
	}
	invalid := kube.E(409, "This search cursor expired or the cluster, session or filters changed. Start a new search.")
	if len(token) > fleetCursorLimit {
		return invalid
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return invalid
	}
	body, err := f.aead.Open(nil, nil, data, binding)
	if err != nil {
		return invalid
	}
	var envelope fleetCursorEnvelope
	if json.Unmarshal(body, &envelope) != nil || time.Now().Unix() >= envelope.Until || json.Unmarshal(envelope.Value, out) != nil {
		return invalid
	}
	return nil
}

func (s *Server) fleetCursorBinding(r *http.Request, local, site fleetSite, query fleetQuery, layer string) []byte {
	trust, audience := s.fleetTrust(r), s.fleetAudience(r)
	credential := ""
	if audience == "" {
		credential = s.Sessions.Token(r)
		if s.accountsEnabled() {
			if session, err := r.Cookie(sessionCookie); err == nil {
				credential = session.Value
			}
		}
	}
	actor := s.principal(r)
	var scopes []string
	if s.Mode == "managed" && s.Managed != nil && !s.allNamespaceAdmin(r) {
		scopes = slices.Clone(s.Managed.namespaces)
		slices.Sort(scopes)
		scopes = slices.Compact(scopes)
	}
	hash := sha256.New()
	fmt.Fprintf(hash, "%q %q %q %q %q %q %q %q %q %q %q %q %q %q", layer, s.Mode, s.Cluster.Base, local.ID,
		site.ID, site.Origin, site.State, audience, trust, actor.actor, actor.role, query.namespace, query.q, scopes)
	_, _ = hash.Write([]byte(credential))
	return hash.Sum(nil)
}
