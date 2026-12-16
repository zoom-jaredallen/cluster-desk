package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type planningTransport struct {
	next  http.RoundTripper
	count atomic.Int32
}

func (p *planningTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.Contains(r.URL.Path, "/secrets") || r.Method != "GET" && r.URL.Path != "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
		return nil, kube.E(403, "unexpected operation")
	}
	p.count.Add(1)
	return p.next.RoundTrip(r)
}

// Opt-in qualification against a dedicated test namespace. The harness binds
// the fixture volumes separately. This test cannot create cluster resources.
func TestApplicationPlanLive(t *testing.T) {
	socket, ns := os.Getenv("DESK_PLAN_TEST_SOCKET"), os.Getenv("DESK_PLAN_TEST_NAMESPACE")
	if socket == "" || !strings.HasPrefix(ns, "cd-mkt-check-") || !kube.Label(ns) {
		t.Skip("isolated planning fixture required")
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	counter := &planningTransport{next: transport}
	c := &http.Client{Transport: counter, Timeout: 5 * time.Second}
	const base = "http://localhost"
	api, e := kube.NewClients(base, c).CoreV1()
	if e != nil {
		t.Fatal("client initialization")
	}
	domain, e := api.Namespaces().Get(t.Context(), ns, meta.GetOptions{})
	if e != nil {
		t.Fatal("verify test namespace")
	}
	f := applicationFixture(t)
	f.grant.Namespace = ns
	f.grant.NamespaceUID = string(domain.UID)
	for k, v := range f.in.Answers {
		claim, e := api.PersistentVolumeClaims(ns).Get(t.Context(), v.Name, meta.GetOptions{})
		if e != nil {
			t.Fatal("verify test claim")
		}
		v.UID = string(claim.UID)
		f.grant.ClaimUIDs[k] = v.UID
		f.in.Answers[k] = v
	}
	f.grant.IntentDigest = a.Digest(plannerIntent(f.in, f.grant, f.pkg.Template.Spec.Deployment.Profiles[0]))
	dir := t.TempDir()
	f.approve(t, dir)
	s := Server{Mode: "local", Writes: true, ClusterName: "fixture", Cluster: &kube.Connection{Base: base}, ApplicationPolicyDir: dir}
	body, _ := json.Marshal(f.in)
	handler := s.applicationPlan(f)
	var elapsed []time.Duration
	var digest string
	for i := 0; i <= 100; i++ {
		start := time.Now()
		counter.count.Store(0)
		r := httptest.NewRequest("POST", "/plan", bytes.NewReader(body))
		r.SetPathValue("ns", ns)
		w := httptest.NewRecorder()
		if err := handler(w, r, c); err != nil {
			t.Fatal("assessment failed")
		}
		var got client.ApplicationAssessment
		if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.State != "eligible" || got.PlanDigest == "" {
			for _, reason := range got.Blockers {
				t.Log(reason.Check, reason.State)
			}
			t.Fatal("incomplete fixture")
		}
		if i == 0 {
			digest = got.PlanDigest
			t.Logf("cold=%v calls=%d bytes=%d", time.Since(start), counter.count.Load(), w.Body.Len())
			continue
		}
		if digest != got.PlanDigest {
			t.Fatal("material evidence changed")
		}
		elapsed = append(elapsed, time.Since(start))
	}
	slices.Sort(elapsed)
	t.Logf("samples=100 p95=%v calls=%d", elapsed[94], counter.count.Load())
}
