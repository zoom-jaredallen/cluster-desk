package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

type workloadTransport func(*http.Request) (*http.Response, error)

func (f workloadTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func workloadPage(code int, ns, resource string) *http.Response {
	kind, version := map[string]string{
		"deployments": "DeploymentList", "statefulsets": "StatefulSetList", "daemonsets": "DaemonSetList",
		"pods": "PodList", "jobs": "JobList", "cronjobs": "CronJobList",
	}[resource], "apps/v1"
	switch resource {
	case "pods":
		version = "v1"
	case "jobs", "cronjobs":
		version = "batch/v1"
	}
	body := fmt.Sprintf(`{"apiVersion":%q,"kind":%q,"items":[{"metadata":{"namespace":%q,"name":"demo"}}]}`, version, kind, ns)
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func managedWorkloadServer(t testing.TB, namespaces []string, transport workloadTransport) *Server {
	t.Helper()
	reg, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	return &Server{Mode: "managed", PublicURL: "https://desk.example", Modules: reg,
		Managed: &Managed{namespaces: namespaces, roles: map[string]string{"reader": "viewer", "second": "viewer"}},
		Cluster: &kube.Connection{Base: "https://cluster.invalid", Transport: transport}}
}

func TestManagedWorkloadSharing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var lists, exits atomic.Int32
		s := managedWorkloadServer(t, []string{"one", "two", "three"}, func(r *http.Request) (*http.Response, error) {
			lists.Add(1)
			<-r.Context().Done()
			exits.Add(1)
			return nil, r.Context().Err()
		})
		cert := &x509.Certificate{Raw: []byte("test peer"), NotAfter: time.Now().Add(time.Hour)}
		s.Managed.peerFile = filepath.Join(t.TempDir(), "peer")
		if err := os.WriteFile(s.Managed.peerFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0600); err != nil {
			t.Fatal(err)
		}
		h := s.Handler()
		start := func(user, kind string) context.CancelFunc {
			ctx, cancel := context.WithCancel(t.Context())
			r := httptest.NewRequestWithContext(ctx, "GET", s.PublicURL+"/api/v1/modules/workloads?kind="+kind, nil)
			r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{cert}}
			r.Header.Set("X-ClusterDesk-User", user)
			go h.ServeHTTP(httptest.NewRecorder(), r)
			synctest.Wait()
			return cancel
		}
		check := func(started, finished int32) {
			t.Helper()
			synctest.Wait()
			if lists.Load() != started || exits.Load() != finished {
				t.Fatalf("got %d lists and %d exits, want %d and %d", lists.Load(), exits.Load(), started, finished)
			}
		}
		first := start("reader", "Pod")
		check(2, 0)
		same := start("reader", "Pod")
		first()
		check(2, 0)
		other := start("second", "Pod")
		check(2, 0)
		same()
		check(4, 2)
		different := start("second", "Job")
		other()
		check(6, 4)
		different()
		check(6, 6)
	})
}

func TestManagedWorkloadOrderAndDenials(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := managedWorkloadServer(t, []string{"slow", "denied", "fast"}, func(r *http.Request) (*http.Response, error) {
			_, tail, ok := strings.Cut(r.URL.Path, "/namespaces/")
			ns, resource, _ := strings.Cut(tail, "/")
			if !ok || !slices.Contains([]string{"slow", "denied", "fast"}, ns) {
				t.Errorf("out of scope list %s", r.URL.Path)
			}
			if ns == "slow" {
				time.Sleep(time.Millisecond)
			}
			if ns == "denied" || resource == "pods" {
				return workloadPage(403, ns, resource), nil
			}
			return workloadPage(200, ns, resource), nil
		})
		result, err := s.readManagedWorkloads(t.Context(), s.Cluster.Client(""), "", make(chan struct{}, 2))
		want := []string{"slow · Pod: access denied", "denied access denied", "fast · Pod: access denied"}
		if err != nil || len(result.Items) != 10 || !slices.Equal(result.Warnings, want) {
			t.Fatalf("got %d items, warnings %v, error %v", len(result.Items), result.Warnings, err)
		}
		for i, item := range result.Items {
			if item.Namespace != []string{"slow", "fast"}[i/5] {
				t.Fatalf("unexpected namespace %q at %d", item.Namespace, i)
			}
		}
	})
}

func TestManagedWorkloadDeadlineAndFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slots := make(chan struct{}, 2)
		s := managedWorkloadServer(t, []string{"slow", "bad", "queued"}, func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "/bad/") {
				return workloadPage(401, "bad", "pods"), nil
			}
			if !strings.Contains(r.URL.Path, "/slow/") {
				t.Errorf("unexpected request %s", r.URL.Path)
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		before := time.Now()
		_, err := s.readManagedWorkloads(t.Context(), s.Cluster.Client(""), "Pod", slots)
		var api *modules.APIError
		if !errors.As(err, &api) || api.StatusCode != 401 || len(slots) != 0 || time.Since(before) != 0 {
			t.Fatalf("fatal error did not cancel siblings: %v, %d held slots", err, len(slots))
		}
		slots <- struct{}{}
		slots <- struct{}{}
		_, err = s.readManagedWorkloads(t.Context(), s.Cluster.Client(""), "Pod", slots)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(before) != 20*time.Second {
			t.Fatalf("waiting for budget: %v after %s", err, time.Since(before))
		}
	})
}

func BenchmarkManagedWorkloads(b *testing.B) {
	namespaces := make([]string, 10)
	for i := range namespaces {
		namespaces[i] = fmt.Sprintf("lab-%d", i)
	}
	for _, tc := range []struct {
		n, lists int
		kind     string
	}{{1, 60, ""}, {2, 60, ""}, {2, 10, "Deployment"}} {
		label := fmt.Sprintf("parallelism=%d", tc.n)
		if tc.kind != "" {
			label += "/" + tc.kind
		}
		b.Run(label, func(b *testing.B) {
			var lists atomic.Int64
			s := managedWorkloadServer(b, namespaces, func(r *http.Request) (*http.Response, error) {
				lists.Add(1)
				time.Sleep(time.Millisecond)
				_, tail, _ := strings.Cut(r.URL.Path, "/namespaces/")
				ns, resource, _ := strings.Cut(tail, "/")
				return workloadPage(200, ns, resource), nil
			})
			client := s.Cluster.Client("")
			slots := make(chan struct{}, tc.n)
			b.ReportAllocs()
			for b.Loop() {
				result, err := s.readManagedWorkloads(b.Context(), client, tc.kind, slots)
				if err != nil || len(result.Items) != tc.lists {
					b.Fatalf("got %d items, error %v", len(result.Items), err)
				}
			}
			if lists.Load() != int64(b.N*tc.lists) {
				b.Fatalf("%d lists for %d reads", lists.Load(), b.N)
			}
			b.ReportMetric(float64(lists.Load())/float64(b.N), "lists/op")
		})
	}
}
