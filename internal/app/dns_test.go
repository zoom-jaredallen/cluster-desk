package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDNSBoundaries(t *testing.T) {
	b := DNSBinding{ID: "pods", Kind: "core", Audience: "pods", Zone: "pods.home.arpa", Mode: "direct", Types: []string{"A", "AAAA", "CNAME"}}
	for _, name := range []string{"x.other.", "bad\nfile", "*.apps", "@", "ns", "pods.home.arpa", "a..b", "a/b", "x;reload"} {
		in := client.DNSIntent{Action: "create", Name: name, Type: "A", Values: []string{"192.0.2.1"}, Ttl: 60}
		if normalizeDNS(b, &in) == nil {
			t.Errorf("accepted %q", name)
		}
	}
	in := client.DNSIntent{Action: "create", Name: "Web", Type: "A", Values: []string{"192.0.2.1"}, Ttl: 60}
	if err := normalizeDNS(b, &in); err != nil || in.Name != "web.pods.home.arpa" {
		t.Fatal(in, err)
	}
	for _, v := range []string{"192.0.2.1\n@", "::1", "name", "192.0.2.1000"} {
		in.Values = []string{v}
		if normalizeDNS(b, &in) == nil {
			t.Fatal(v)
		}
	}
	for _, raw := range []string{`[{"id":"x","kind":"core","zone":"cluster.local","mode":"direct","audience":"pods"}]`, `[{"id":"x","kind":"external","zone":"example.org","mode":"direct","audience":"public","controller":"dns/aws","gitURL":"javascript:alert(1)"}]`, `[{"unknown":1}]`} {
		if _, err := parseDNS(raw); err == nil {
			t.Fatal(raw)
		}
	}
}
func TestDNSNameAllowlist(t *testing.T) {
	b := DNSBinding{Zone: "example.org", Kind: "external", Types: []string{"A"}, Namespaces: []string{"lab"}, AllowedNames: []string{"ok.example.org"}}
	in := client.DNSIntent{Namespace: "lab", Action: "create", Type: "A", Values: []string{"192.0.2.1"}, Ttl: 300, Name: "other"}
	if normalizeDNS(b, &in) == nil {
		t.Fatal("unlisted publication")
	}
	in.Name = "ok"
	if err := normalizeDNS(b, &in); err != nil {
		t.Fatal(err)
	}
}

func TestDNSAccess(t *testing.T) {
	s := &Server{Mode: "local", Cluster: &kube.Connection{Base: "https://invalid.invalid"}}
	h := s.Handler()
	for _, tc := range []struct {
		method, path string
		code         int
	}{{"GET", "destinations", 200}, {"POST", "apply", 403}, {"POST", "review", 422}, {"POST", "lookup", 422}} {
		r := httptest.NewRequest(tc.method, "http://localhost/api/v1/dns/"+tc.path, strings.NewReader("{}"))
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Errorf("%s %d %s", tc.path, w.Code, w.Body.String())
		}
	}
	s.Mode = "managed"
	s.Managed = &Managed{}
	s.Writes = true
	for _, role := range []string{"viewer", "operator", "administrator"} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "user", role: role}))
		if s.dnsAdmin(r) {
			t.Fatal(role)
		}
	}
}
func TestDNSGrant(t *testing.T) {
	g := newDNSGrants()
	for _, tc := range []struct {
		actor string
		age   time.Duration
		ok    bool
	}{{"other", 0, false}, {"admin", 6 * time.Minute, false}, {"admin", 0, true}} {
		id, err := g.put(dnsGrant{actor: "admin", expires: time.Now().Add(5*time.Minute - tc.age)})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := g.take(id, tc.actor); ok != tc.ok {
			t.Fatal(tc)
		}
		if _, ok := g.take(id, "admin"); ok {
			t.Fatal("replay")
		}
	}
}
