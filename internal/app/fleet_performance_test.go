package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const fleetPerformanceDeployments = 500

type fleetPerformanceFixture struct {
	handler                 http.Handler
	namespaces, deployments atomic.Int64
}

func newFleetPerformanceFixture(t testing.TB) *fleetPerformanceFixture {
	t.Helper()
	t.Setenv("CLUSTERDESK_FLEET_FILE", "")

	f := &fleetPerformanceFixture{}
	pages := make(map[string][]byte)
	for start := 0; start < fleetPerformanceDeployments; start += fleetDeploymentPage {
		end := min(start+fleetDeploymentPage, fleetPerformanceDeployments)
		page := apps.DeploymentList{
			TypeMeta: meta.TypeMeta{APIVersion: "apps/v1", Kind: "DeploymentList"},
			ListMeta: meta.ListMeta{ResourceVersion: "1000"},
			Items:    make([]apps.Deployment, 0, end-start),
		}
		if end < fleetPerformanceDeployments {
			page.Continue = strconv.Itoa(end)
		}
		for i := start; i < end; i++ {
			name := fmt.Sprintf("workload-%03d", i)
			page.Items = append(page.Items, apps.Deployment{
				ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: name, UID: types.UID(name + "-uid"), ResourceVersion: "999", Generation: 1},
				Spec: apps.DeploymentSpec{Replicas: new(int32(1)), Template: core.PodTemplateSpec{Spec: core.PodSpec{
					Containers: []core.Container{{Name: "app", Image: "registry.example/workload:one"}},
				}}},
				Status: apps.DeploymentStatus{ObservedGeneration: 1, ReadyReplicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1},
			})
		}
		key := ""
		if start > 0 {
			key = strconv.Itoa(start)
		}
		body, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		pages[key] = body
	}
	cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			f.namespaces.Add(1)
			writeFleetNamespace(w, "lab", "namespace-uid")
		case "/apis/apps/v1/namespaces/lab/deployments":
			f.deployments.Add(1)
			query := r.URL.Query()
			body, found := pages[query.Get("continue")]
			if !found || query.Get("limit") != strconv.Itoa(fleetDeploymentPage) {
				http.Error(w, "invalid page request", http.StatusBadRequest)
				return
			}
			_, _ = w.Write(body)
		default:
			t.Errorf("unexpected Kubernetes read %s", r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	t.Cleanup(cluster.Close)
	s := &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Cluster: &kube.Connection{Base: cluster.URL}}
	f.handler = fleetFixture(s, cluster.Client())
	return f
}

type fleetPerformanceObservation struct {
	latencies      []time.Duration
	maxBody, bytes int
	err            error
}

func (f *fleetPerformanceFixture) traverse(ctx context.Context, session int) fleetPerformanceObservation {
	results := fleetPerformanceObservation{}
	actor := principal{fmt.Sprintf("reader-%d", session), "viewer"}
	ctx = context.WithValue(ctx, principalKey{}, actor)
	const first = "/api/v1/fleet/search?peers=local&namespace=lab"
	path := first
	seen := map[string]bool{}
	for range fleetPerformancePages() {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		start := time.Now()
		f.handler.ServeHTTP(w, req)
		results.latencies = append(results.latencies, time.Since(start))
		length := w.Body.Len()
		results.maxBody = max(results.maxBody, length)
		results.bytes += length
		var out fleetReport
		if w.Code != http.StatusOK || length > fleetResponseMaxBytes || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Sites) != 1 {
			results.err = fmt.Errorf("invalid fleet response, status %d, %d bytes: %s", w.Code, length, w.Body.String())
			return results
		}
		site := out.Sites[0]
		if site.State != "ready" || len(site.Applications) == 0 || len(site.Applications) > fleetDeploymentPage || out.Partial != (site.Cursor != "") {
			results.err = fmt.Errorf("invalid pagination state %q, %d applications, partial %t", site.State, len(site.Applications), out.Partial)
			return results
		}
		for _, app := range site.Applications {
			if seen[app.UID] || app.NamespaceUID != "namespace-uid" || !app.Healthy {
				results.err = fmt.Errorf("unexpected application %q or duplicate identity", app.UID)
				return results
			}
			seen[app.UID] = true
		}
		if site.Cursor == "" {
			if len(seen) != fleetPerformanceDeployments {
				results.err = fmt.Errorf("received %d of %d applications", len(seen), fleetPerformanceDeployments)
			}
			return results
		}
		path = first + "&cursor=" + url.QueryEscape(site.Cursor)
	}
	results.err = fmt.Errorf("application search did not terminate after %d pages", fleetPerformancePages())
	return results
}

func fleetPerformancePages() int {
	return (fleetPerformanceDeployments + fleetDeploymentPage - 1) / fleetDeploymentPage
}

func (f *fleetPerformanceFixture) run(ctx context.Context, sessions int) []fleetPerformanceObservation {
	start := make(chan struct{})
	out := make([]fleetPerformanceObservation, sessions)
	var runs sync.WaitGroup
	for i := range sessions {
		runs.Go(func() {
			<-start
			out[i] = f.traverse(ctx, i)
		})
	}
	close(start)
	runs.Wait()
	return out
}

func TestFleetSearch500(t *testing.T) {
	for _, sessions := range []int{1, 5} {
		t.Run(fmt.Sprintf("sessions_%d", sessions), func(t *testing.T) {
			fixture := newFleetPerformanceFixture(t)
			var latency []time.Duration
			maxBody, totalBytes := 0, 0
			for _, out := range fixture.run(t.Context(), sessions) {
				if out.err != nil {
					t.Fatal(out.err)
				}
				latency = append(latency, out.latencies...)
				maxBody = max(maxBody, out.maxBody)
				totalBytes += out.bytes
			}
			want := sessions * fleetPerformancePages()
			namespaces, deployments := fixture.namespaces.Load(), fixture.deployments.Load()
			if len(latency) != want || namespaces != int64(want) || deployments != int64(want) {
				t.Fatalf("got %d pages, %d namespace reads and %d deployment reads, want %d each", len(latency), namespaces, deployments, want)
			}
			slices.Sort(latency)
			p50, p95 := latency[(len(latency)*50+99)/100-1], latency[(len(latency)*95+99)/100-1]
			t.Logf("sessions=%d deployments/session=%d total_pages=%d namespace_reads=%d deployment_reads=%d max_response_bytes=%d total_response_bytes=%d p50=%s p95=%s",
				sessions, fleetPerformanceDeployments, want, namespaces, deployments, maxBody, totalBytes, p50, p95)
		})
	}
}

func BenchmarkFleetSearch500(b *testing.B) {
	for _, sessions := range []int{1, 5} {
		b.Run(fmt.Sprintf("sessions_%d", sessions), func(b *testing.B) {
			fixture := newFleetPerformanceFixture(b)
			b.ReportAllocs()
			for b.Loop() {
				for _, out := range fixture.run(b.Context(), sessions) {
					if out.err != nil {
						b.Fatal(out.err)
					}
				}
			}
			b.ReportMetric(float64(sessions*fleetPerformanceDeployments), "applications/op")
			b.ReportMetric(float64(sessions*fleetPerformancePages()*2), "kube_reads/op")
		})
	}
}
