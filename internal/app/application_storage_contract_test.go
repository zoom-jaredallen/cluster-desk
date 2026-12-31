package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
)

func TestApplicationStorageReadContract(t *testing.T) {
	for _, tc := range []struct{ name, state string }{
		{"retained", "eligible"}, {"replacement", "blocked"}, {"quota denied", "unverified"}, {"class unavailable", "unverified"}, {"stale approval", "blocked"}, {"denied claim", "unverified"}, {"delayed", "eligible"},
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
			if out.State != tc.state {
				t.Errorf("got %s %v", out.State, out.Blockers)
			}
			t.Logf("case=%s response=%s digest=%s first=%v calls=%v", tc.name, a.Digest(out), out.PlanDigest, out.Blockers, calls)
		})
	}
}
