package app

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
)

func TestApplicationStorageReadContract(t *testing.T) {
	const (
		pvc   = "GET /api/v1/namespaces/media/persistentvolumeclaims/"
		pv    = "GET /api/v1/persistentvolumes/"
		class = "GET /apis/storage.k8s.io/v1/storageclasses/local-path"
	)
	bound := []string{pvc + "settings", pv + "settings", pvc + "library", pv + "library"}
	claims := []string{pvc + "settings", pvc + "library"}
	for _, tc := range []struct {
		name, state, first string
		storage            []string
	}{
		{"retained", "eligible", "", bound},
		{"replacement", "blocked", "binding/config/settings", claims},
		{"quota denied", "unverified", "quota", bound},
		{"class unavailable", "unverified", "storage", []string{pvc + "settings", class}},
		{"stale approval", "blocked", "claim-identity", nil},
		{"denied claim", "unverified", "binding/config/settings", claims},
		{"delayed", "eligible", "", []string{pvc + "settings", class, pvc + "library", pv + "library"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := applicationFixture(t)
			f.grant.ValidUntil = "2099-01-01T00:00:00Z"
			flags := &plannerFlags{}
			flags.replaced.Store(tc.name == "replacement")
			flags.denied.Store(tc.name == "denied claim")
			if tc.name == "stale approval" {
				f.grant.ClaimUIDs["config"] = "other"
			}
			delayed := tc.name == "class unavailable" || tc.name == "delayed"
			if delayed {
				f.grant.Delayed = map[string]applicationDelayedClaim{"config": {Class: "local-path", ClassUID: "sc", Provisioner: "rancher.io/local-path"}}
			}
			server := plannerUpstream(t, flags, &atomic.Int32{}, nil)
			defer server.Close()
			var calls []string
			h := &http.Client{Transport: evidenceTransport(func(r *http.Request) (*http.Response, error) {
				path := r.URL.Path
				calls = append(calls, r.Method+" "+r.URL.RequestURI())
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "application/json")
				switch {
				case tc.name == "quota denied" && strings.HasSuffix(path, "/resourcequotas"), tc.name == "class unavailable" && strings.HasSuffix(path, "/storageclasses/local-path"):
					certTestError(w, 403, "denied")
				case delayed && strings.HasSuffix(path, "/persistentvolumeclaims/settings"):
					w.WriteString(`{"metadata":{"name":"settings","namespace":"media","uid":"settings","resourceVersion":"4"},"status":{"phase":"Pending"},"spec":{"storageClassName":"local-path","accessModes":["ReadWriteOnce"],"resources":{"requests":{"storage":"2Gi"}}}}`)
				case delayed && strings.HasSuffix(path, "/storageclasses/local-path"):
					w.WriteString(`{"apiVersion":"storage.k8s.io/v1","kind":"StorageClass","metadata":{"name":"local-path","uid":"sc","resourceVersion":"5"},"provisioner":"rancher.io/local-path","volumeBindingMode":"WaitForFirstConsumer"}`)
				default:
					return server.Client().Transport.RoundTrip(r)
				}
				return w.Result(), nil
			})}
			p, _ := f.pkg.Template.Profile(f.in.Profile)
			var prepared preparedApplication
			out := assessApplication(t.Context(), kube.NewClients(server.URL, h), f.in, f.pkg, p, f.grant, f.render, &prepared)
			for i, v := range out.Evidence {
				if strings.HasPrefix(v, "Caller-scoped Kubernetes discovery at ") {
					out.Evidence[i] = "time"
				}
			}
			var first string
			if len(out.Blockers) > 0 {
				first = out.Blockers[0].Check
			}
			if out.State != tc.state || first != tc.first || (out.PlanDigest != "") != (tc.state == "eligible") {
				t.Errorf("got %s first blocker %q digest present %t", out.State, first, out.PlanDigest != "")
			}
			var reads []string
			for _, call := range calls {
				if strings.HasPrefix(call, pv) || strings.HasPrefix(call, pvc) || call == class {
					reads = append(reads, call)
				}
			}
			if !slices.Equal(reads, tc.storage) {
				t.Errorf("storage reads %v, want %v", reads, tc.storage)
			}
			if (len(prepared.delayed) == 1) != (tc.name == "delayed") {
				t.Error("unexpected delayed binding")
			}
			t.Logf("case=%s response=%s digest=%s first=%v calls=%v", tc.name, a.Digest(out), out.PlanDigest, out.Blockers, calls)
		})
	}
}

func TestApplicationClaimTemplateContract(t *testing.T) {
	rule := applicationDelayedClaim{Class: "local-path", ClassUID: "sc", Provisioner: "rancher.io/local-path"}
	mount := a.Mount{Input: "disk", ClaimTemplate: "data", MinimumCapacity: "2Gi"}
	template := a.TemplateClaim{Template: "data", Class: rule.Class, Size: "2Gi"}
	templates := map[string]a.TemplateClaim{"data-demo-0": template}
	for _, tc := range []struct {
		name   string
		status int
		state  string
		reads  int
	}{
		{"new", 404, "", 2}, {"existing", 200, "blocked", 1}, {"denied", 403, "blocked", 1}, {"class missing", 404, "unverified", 2}, {"wrong size", 404, "blocked", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			h := &http.Client{Transport: evidenceTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "application/json")
				if r.Method != "GET" {
					t.Fatalf("unexpected %s", r.Method)
				}
				switch r.URL.Path {
				case "/api/v1/namespaces/test/persistentvolumeclaims/data-demo-0":
					if tc.status == 200 {
						w.WriteString(`{"metadata":{"name":"data-demo-0"}}`)
					} else {
						certTestError(w, tc.status, "unavailable")
					}
				case "/apis/storage.k8s.io/v1/storageclasses/local-path":
					if tc.name == "class missing" {
						certTestError(w, 404, "missing")
					} else {
						w.WriteString(`{"apiVersion":"storage.k8s.io/v1","kind":"StorageClass","metadata":{"name":"local-path","uid":"sc","resourceVersion":"5"},"provisioner":"rancher.io/local-path","volumeBindingMode":"Immediate"}`)
					}
				default:
					t.Fatalf("unexpected read %s", r.URL.Path)
				}
				return w.Result(), nil
			})}
			k := kube.NewClients("https://fixture.invalid", h)
			api, err := k.CoreV1()
			if err != nil {
				t.Fatal(err)
			}
			s := applicationStorage{grant: applicationApproval{Namespace: "test", Reconciler: "k3s", TemplateClasses: map[string]applicationDelayedClaim{"disk": rule}}, prepared: &preparedApplication{}, facts: map[string]a.Evidence{}}
			m := mount
			if tc.name == "wrong size" {
				m.MinimumCapacity = "1Gi"
			}
			stop := s.assess(t.Context(), k, api, client.ApplicationIntent{}, []a.Mount{m, m}, templates)
			if calls != tc.reads {
				t.Errorf("got %d reads", calls)
			}
			if tc.state != "" {
				if stop == nil || stop.State != tc.state || s.writableClaims != 0 || len(s.facts) != 0 || len(s.prepared.templates) != 0 {
					t.Fatalf("unexpected decision %v", stop)
				}
				return
			}
			if stop != nil || s.writableClaims != 1 || s.writable.String() != "2Gi" || s.facts["template/data-demo-0"].Identity != a.Digest([]any{"sc", "5", template}) {
				t.Fatalf("template decision %v facts %v", stop, s.facts)
			}
		})
	}
}
