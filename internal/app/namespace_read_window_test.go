package app

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"k8s.io/apimachinery/pkg/api/resource"
)

// Exercise the real review, apply and readback handlers. Change the fixture
// only after a persisted quota write. Dry runs never trigger this hook.
func TestNamespaceQuotaReadWindow(t *testing.T) {
	for _, mode := range []string{"stable", "before-list", "between-reads", "churn", "after-get", "spec-change", "replacement", "denied"} {
		t.Run(mode, func(t *testing.T) {
			lab := newSetupLab(t)
			lab.ns = setupOwnedNamespace()
			const list = "/api/v1/namespaces/lab/resourcequotas"
			const get = list + "/" + setupName
			fired := false
			inject := func() {
				fired = true
				q := lab.quota
				q.ResourceVersion += "1"
				switch mode {
				case "spec-change":
					q.Spec.Hard["requests.cpu"] = resource.MustParse("4")
				case "replacement":
					q.UID = "replacement"
				default:
					q.Status.Used["requests.cpu"] = resource.MustParse("750m")
				}
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Snapshot each response before allowing the next request to run.
				out := httptest.NewRecorder()
				lab.mu.Lock()
				active := (!fired || mode == "churn") && r.Method == "GET" && lab.quota != nil && lab.limits == nil
				if active && mode == "before-list" && r.URL.Path == list {
					inject()
				}
				if active && mode == "denied" && r.URL.Path == get {
					fired = true
					lab.mu.Unlock()
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(403)
					_, _ = w.Write([]byte(`{"apiVersion":"v1","kind":"Status","reason":"Forbidden","code":403}`))
					return
				}
				lab.mu.Unlock()
				lab.ServeHTTP(out, r)
				lab.mu.Lock()
				if active && ((r.URL.Path == list && (mode == "between-reads" || mode == "churn" || mode == "spec-change" || mode == "replacement")) || (r.URL.Path == get && mode == "after-get")) {
					inject()
				}
				lab.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(out.Code)
				_, _ = w.Write(out.Body.Bytes())
			}))
			defer upstream.Close()
			lab.server.Cluster.Base = upstream.URL
			mux := setupRoutes(lab.server)
			in := setupRequest()
			in.UID = "lab-1"
			review := setupRead(t, mux, "review", in, "review")
			in.Confirm = &client.NamespaceSetupConfirm{Name: "lab", Token: review.Token, Expires: *review.Expires}
			var result client.NamespaceSetupResult
			setupCall(t, mux, "namespace-setups/apply", in, 200, &result)
			if result.RequestId != review.RequestId || (mode != "stable" && !fired) {
				t.Fatal("missing receipt or injection")
			}
			in.Confirm = nil
			in.RequestId = review.RequestId
			advice := strings.Contains(result.Message, "get and list permissions")
			t.Logf("apply=%s quota=%s limits=%s permissionAdvice=%t", result.State, result.Steps[1].State, result.Steps[2].State, advice)
			if mode == "spec-change" || mode == "replacement" {
				if !slices.Equal(lab.writes, []string{"quota"}) {
					t.Fatal("unguarded write")
				}
				setupRead(t, mux, in.RequestId, nil, "drift")
				return
			}
			if mode == "churn" {
				if result.State != "incomplete" || advice || !slices.Equal(lab.writes, []string{"quota"}) {
					t.Fatal("unstable reads must stop before the next write without suggesting a permissions issue")
				}
				return
			}
			if result.State == "incomplete" {
				if !slices.Equal(lab.writes, []string{"quota"}) {
					t.Fatal("wrong partial state")
				}
				saved := setupRead(t, mux, in.RequestId, nil, "incomplete")
				if saved.Steps[1].State != "verified" || saved.Steps[2].State != "pending" {
					t.Fatal("bad recovery state")
				}
				setupChange(t, mux, in, "verified")
			}
			setupRead(t, mux, in.RequestId, nil, "verified")
			if !slices.Equal(lab.writes, []string{"quota", "defaults"}) {
				t.Fatal("wrong writes")
			}
			if mode == "denied" {
				if result.State != "incomplete" || !advice {
					t.Fatal("expected explicit read denial")
				}
			} else if result.State != "verified" {
				t.Errorf("a status-only update interrupted setup, permissionAdvice=%t, recovery succeeded without a second quota write", advice)
			}
		})
	}
}
