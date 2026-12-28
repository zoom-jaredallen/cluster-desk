package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func writeFederation(t *testing.T, s *Server, c federationConfig) {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(s.federation.file, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestFleetIdentity(t *testing.T) {
	s := &Server{ClusterName: "Harbour", Mode: "managed", PublicURL: "https://east.example.test"}
	s.federation.file = filepath.Join(t.TempDir(), "fleet.json")
	peer := federationPeer{ID: "west", Label: "Harbour", Origin: "https://west.example.test"}
	c := federationConfig{ID: "east", Peers: []federationPeer{peer}}
	writeFederation(t, s, c)
	r := httptest.NewRequest("GET", "https://east.example.test/api/v1/fleet/peers", nil)
	sites, err := s.fleetSites(r)
	if err != nil || len(sites) != 1 || sites[0].ID != "west" || sites[0].State != "signin" {
		t.Fatalf("sites=%v err=%v", sites, err)
	}
	for _, p := range []federationPeer{peer, {ID: "east", Origin: "https://third.example.test", Label: "Harbour"}, {ID: "third", Origin: peer.Origin, Label: "Other"}, {ID: "third", Origin: "https://user@other.example.test", Label: "Other"}, {ID: "third", Origin: "http://example.test", Label: "Other"}} {
		c.Peers = []federationPeer{peer, p}
		writeFederation(t, s, c)
		if _, err := s.fleetSites(r); err == nil {
			t.Error("accepted invalid peer")
		}
	}
	peer.Label = "Renamed"
	c.Peers = []federationPeer{peer}
	writeFederation(t, s, c)
	if sites, err := s.fleetSites(r); err != nil || sites[0].Label != "Renamed" {
		t.Fatal("display label changed trust")
	}
	c.Peers[0].Origin = "https://recycled.example.test"
	writeFederation(t, s, c)
	if _, err := s.fleetSites(r); err == nil {
		t.Fatal("changed origin trusted")
	}
}

func TestFleetRevocation(t *testing.T) {
	pair := newFederationPair(t)
	r := pair.request()
	var out map[string]any
	fetch := func() error { return pair.east.fleetRemote(r, "west", "/api/v1/federation/summary", &out) }
	if err := fetch(); err != nil || out["actor"] != "reader" {
		t.Fatalf("first read %v %v", err, out)
	}
	pair.west.Managed.roles["reader"] = "administrator"
	if fetch() == nil {
		t.Fatal("role change accepted")
	}
	pair.west.Managed.roles["reader"] = "viewer"
	if err := pair.east.fleetRemote(r, "west", "/api/v1/federation/export", &out); err == nil {
		t.Fatal("summary granted export")
	}
	pair.config.Peers = nil
	writeFederation(t, pair.west, pair.config)
	if fetch() == nil {
		t.Fatal("grant survived removal")
	}
}

type federationPair struct {
	east, west *Server
	config     federationConfig
}

func (p federationPair) request() *http.Request {
	r := httptest.NewRequest("GET", p.east.PublicURL+"/api/v1/fleet/summary", nil)
	r.Header.Set("Authorization", "Bearer must-not-transfer")
	r.Header.Set("Cookie", "private=must-not-transfer")
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"owner", "administrator"}))
}

func newFederationPair(t *testing.T) federationPair {
	t.Helper()
	makeSite := func(id string) (*Server, *httptest.Server, federationConfig, string) {
		pub, key, _ := ed25519.GenerateKey(rand.Reader)
		s := &Server{Mode: "managed", ClusterName: "Harbour", Managed: &Managed{roles: map[string]string{"reader": "viewer", "owner": "administrator"}, namespaces: []string{"lab"}}, Cluster: &kube.Connection{}}
		s.federation.file = filepath.Join(t.TempDir(), "fleet.json")
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Error("forwarded authentication")
			}
			s.serveFederation(w, r, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				output(w, 200, map[string]any{"actor": s.principal(r).actor, "audience": s.fleetAudience(r)})
			}))
		}))
		t.Cleanup(srv.Close)
		s.PublicURL = srv.URL
		return s, srv, federationConfig{ID: id, Seed: base64.StdEncoding.EncodeToString(key.Seed())}, base64.StdEncoding.EncodeToString(pub)
	}
	east, e, ec, ep := makeSite("east")
	west, w, wc, wp := makeSite("west")
	ec.Peers = []federationPeer{{ID: "west", Origin: w.URL, Label: "Harbour", PublicKey: wp, Allow: []string{"owner"}}}
	wc.Peers = []federationPeer{{ID: "east", Origin: e.URL, Label: "Harbour", PublicKey: ep, Grants: map[string]federationGrant{"owner": {Account: "reader", Role: "viewer"}}}}
	east.federation.transport = w.Client().Transport
	west.federation.transport = e.Client().Transport
	writeFederation(t, east, ec)
	writeFederation(t, west, wc)
	return federationPair{east, west, wc}
}

type federationTestTransport func(*http.Request) (*http.Response, error)

func (f federationTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFleetSignedRead(t *testing.T) {
	pair := newFederationPair(t)
	origin := pair.east.federation.transport
	var captured *http.Request
	pair.east.federation.transport = federationTestTransport(func(r *http.Request) (*http.Response, error) {
		captured = r.Clone(context.Background())
		return origin.RoundTrip(r)
	})
	var data map[string]any
	const path = "/api/v1/federation/search?q=notes"
	if err := pair.east.fleetRemote(pair.request(), "west", path, &data); err != nil || data["audience"] != "east" {
		t.Fatalf("federated read %v", err)
	}
	captured.Host = captured.URL.Host
	if _, _, err := pair.west.federationIdentity(captured); err == nil {
		t.Fatal("accepted replay")
	}
	// Check the claims independently of replay protection.
	pair.west.federation.used = nil
	altered := captured.Clone(context.Background())
	altered.URL.RawQuery = "q=other"
	if _, _, err := pair.west.federationIdentity(altered); err == nil {
		t.Fatal("accepted changed query")
	}
	altered = captured.Clone(context.Background())
	altered.Header.Set("Cookie", "unrelated=session")
	if _, _, err := pair.west.federationIdentity(altered); err == nil {
		t.Fatal("accepted mixed authentication")
	}
	if _, _, err := pair.east.federationIdentity(captured); err == nil {
		t.Fatal("accepted wrong audience")
	}
	if _, _, err := pair.west.federationIdentity(captured); err != nil {
		t.Fatal("unexpected denial")
	}
	pair.east.federation.transport = federationTestTransport(func(r *http.Request) (*http.Response, error) {
		resp, err := origin.RoundTrip(r)
		if err == nil {
			resp.Header.Del(federationHeader)
		}
		return resp, err
	})
	if pair.east.fleetRemote(pair.request(), "west", path, &data) == nil {
		t.Fatal("accepted unsigned response")
	}
	calls := 0
	pair.east.federation.transport = federationTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://other.example.test"}}, Body: http.NoBody}, nil
	})
	if pair.east.fleetRemote(pair.request(), "west", path, &data) == nil || calls != 1 {
		t.Fatal("followed a redirect")
	}
	for _, p := range []string{"/api/v1/fleet/search", "/api/v1/session", "/api/v1/namespaces/lab/promotions/apply", "/api/v1/federation/../session"} {
		if pair.east.fleetRemote(pair.request(), "west", p, &data) == nil {
			t.Error("unexpected route")
		}
	}
	other := pair.request().WithContext(context.WithValue(context.Background(), principalKey{}, principal{"other", "administrator"}))
	if pair.east.fleetRemote(other, "west", path, &data) == nil || calls != 1 {
		t.Fatal("cross-user grant reuse")
	}
}
func TestFleetLocalOnly(t *testing.T) {
	t.Setenv("CLUSTERDESK_FLEET_FILE", "")
	s := &Server{Mode: "local", ClusterName: "Harbour"}
	r := httptest.NewRequest("GET", "http://localhost/api/v1/fleet/summary", nil)
	local, err := s.fleetLocal()
	if err != nil || local.ID != "local" {
		t.Fatal("missing local default")
	}
	peers, err := s.fleetSites(r)
	if err != nil || len(peers) > 0 {
		t.Fatal("unexpected remote peer")
	}
	key := s.profileKey(r)
	s.federation.file = filepath.Join(t.TempDir(), "fleet.json")
	writeFederation(t, s, federationConfig{ID: "east"})
	if key != s.profileKey(r) {
		t.Fatal("enrolment changed the owner of existing operations")
	}
}

func TestFleetRevocationDuringRead(t *testing.T) {
	pair := newFederationPair(t)
	pair.east.federation.transport = federationTestTransport(func(r *http.Request) (*http.Response, error) {
		r.Host = r.URL.Host
		w := httptest.NewRecorder()
		pair.west.serveFederation(w, r, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pair.config.Peers = nil
			writeFederation(t, pair.west, pair.config)
			output(w, 200, map[string]string{"observation": "should be discarded"})
		}))
		return w.Result(), nil
	})
	var body map[string]string
	if err := pair.east.fleetRemote(pair.request(), "west", "/api/v1/federation/summary", &body); err == nil || body["observation"] != "" {
		t.Fatal("revoked response exposed data")
	}
}

func TestFleetEnrollmentPreservesLocalState(t *testing.T) {
	t.Setenv("CLUSTERDESK_FLEET_FILE", "")
	s := deskFixture(t)
	h := s.Handler()
	profile := blankProfile()
	deskOK(t, json.Unmarshal(deskCall(t, h, "PUT", "profile", json.RawMessage(`{"revision":"0","columns":[],"views":[],"favourites":[{"name":"Lab","url":"#/vms?namespace=lab"}]}`), 200), &profile))
	s.federation.file = filepath.Join(t.TempDir(), "fleet.json")
	writeFederation(t, s, federationConfig{ID: "east"})
	read := func(handler http.Handler, n int) {
		t.Helper()
		got := blankProfile()
		deskOK(t, json.Unmarshal(deskCall(t, handler, "GET", "profile", nil, 200), &got))
		if len(got.Favourites) != n {
			t.Fatalf("got %d favourites, want %d", len(got.Favourites), n)
		}
	}
	read(h, 1)
	other := deskFixture(t)
	other.federation.file = filepath.Join(t.TempDir(), "fleet.json")
	writeFederation(t, other, federationConfig{ID: "west"})
	read(other.Handler(), 0)
	profile.Favourites[0].Url = "#/clusters"
	deskCall(t, h, "PUT", "profile", profile, 200)
	s.federation.file = ""
	read(h, 1)
}
