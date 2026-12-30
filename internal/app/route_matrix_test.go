package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/auth"
	"clusterdesk.local/clusterdesk/internal/modules"
)

// The fixture was captured with the e8a302b registrar before extracting policy.
// Columns: pattern, modules, audience, deadline, cache effect, grants, audit.
// Direct handlers remain on the outer guard chain. "=" expands to the pattern.
// Compare each role with optional writes disabled and enabled.
type routeTrace struct {
	t    *testing.T
	data map[string]string
}

func (m routeTrace) Handle(p string, h http.Handler) { m.data[p] = "direct" }

func (m routeTrace) HandleFunc(p string, h func(http.ResponseWriter, *http.Request)) {
	m.data[p] = "direct"
}

func (m routeTrace) bind(p routePolicy, h apiAction) {
	if !p.valid() || h == nil || m.data[p.pattern] != "" {
		m.t.Fatalf("invalid or duplicate registration %s", p.pattern)
	}
	audience := "session"
	if p.peer {
		audience = "peer"
	}
	if p.console {
		audience += "+console"
	}
	timeout := "30s"
	if p.lifetime == handlerDeadline {
		timeout = "handler"
	}
	cache := map[routeCache]string{noSharedRead: "-", namespaceRead: "namespaces", inventoryRead: "inventory"}[p.cache]
	grants, audit := "-", "-"
	if p.access != readAccess {
		cache = "invalidate"
		if p.upgrade {
			cache += "+upgrade"
		}
		grants = policyGrants(m.t, p)
		audit = sampleAudit(p)
	}
	m.data[p.pattern] = strings.Join([]string{strings.Join(p.required, ","), audience, timeout, cache, grants, audit}, "\t")
}

func policyGrants(t *testing.T, policy routePolicy) string {
	p := policy.pattern
	out := ""
	for _, flag := range []string{"false", "true"} {
		for _, name := range strings.Fields("FLUX_RECONCILE ALERT_SILENCES EVACUATIONS PROMOTIONS IMAGE_UPDATES APPLICATION_STACKS WORKLOAD_PROTECTION RESOURCE_ADVICE STORAGE_CLUSTER_ADMIN NODE_MAINTENANCE NAMESPACE_ADMIN") {
			t.Setenv("CLUSTERDESK_"+name, flag)
		}
		for _, scope := range []string{"read", "local", "caller", "viewer", "operator", "administrator", "outside", "all"} {
			s := &Server{Mode: "managed", Writes: scope != "read", Desk: &Desk{}, Installer: &Installer{}, Modules: &modules.Registry{}, Managed: &Managed{allAdmins: scope == "all", namespaces: []string{"lab"}}}
			role := scope
			if scope == "read" || scope == "local" {
				s.Mode = "local"
			}
			if scope == "caller" {
				s.Mode = "caller"
			}
			if scope == "outside" || scope == "all" {
				role = "administrator"
			}
			method, _, _ := strings.Cut(p, " ")
			r := httptest.NewRequest(method, "/", nil)
			if strings.Contains(p, "{ns}") {
				r.SetPathValue("ns", "lab")
				if scope == "outside" {
					r.SetPathValue("ns", "other")
				}
			}
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"actor", role}))
			if got := policy.permitsWrite(s, r); got != s.permitWrite(r, p) {
				t.Fatalf("in-process permission mismatch for %s %s", p, scope)
			} else if got {
				out += "Y"
			} else {
				out += "."
			}
		}
	}
	return out
}

func sampleAudit(policy routePolicy) string {
	p := policy.pattern
	s := &Server{Mode: "local", Activity: &Activity{}}
	r := httptest.NewRequest("POST", "/", nil)
	r.SetPathValue("ns", "lab")
	r.SetPathValue("name", "unit")
	r.SetPathValue("kind", "deployments")
	w := &activityWriter{ResponseWriter: httptest.NewRecorder(), scope: "reviewed", action: "review", operation: "create", storageOperation: "grow"}
	s.auditRoute(w, r, policy)
	a := s.Activity.items[0]
	return strings.Replace(a.Action, p, "=", 1) + "@" + a.Namespace
}

func TestRouteMatrix(t *testing.T) {
	m := routeTrace{t, map[string]string{}}
	s := Server{Mode: "local", Desk: &Desk{}, Sessions: &auth.Sessions{}, Files: fstest.MapFS{}}
	s.registerRoutes(m, newReviews())
	s = Server{Mode: "managed", Accounts: &accounts.Service{}}
	s.registerAccounts(m)
	expected, err := os.ReadFile("testdata/routes.tsv")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(expected), "\n"), "\n") {
		pattern, want, _ := strings.Cut(line, "\t")
		if got := m.data[pattern]; got != want {
			t.Errorf("%s: %q, want %q", pattern, got, want)
		}
		delete(m.data, pattern)
	}
	for p := range m.data {
		t.Errorf("unreviewed route %s", p)
	}
}

func TestUnknownRoutePolicyRejected(t *testing.T) {
	for _, change := range []func(*routePolicy){
		func(p *routePolicy) { p.access = 99 }, func(p *routePolicy) { p.cache = 0 },
		func(p *routePolicy) { p.lifetime = 99 }, func(p *routePolicy) { p.pattern = "ANY /api/v1/test" },
		func(p *routePolicy) { p.access = serviceWrite; p.cache = inventoryRead },
	} {
		p := routePolicy{pattern: "GET /api/v1/test", access: readAccess, lifetime: requestDeadline, cache: noSharedRead}
		change(&p)
		if p.valid() {
			t.Errorf("invalid policy accepted %+v", p)
		}
	}
}
