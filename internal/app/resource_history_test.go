package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
)

const historyRoute = "/api/v1/operations/resource-history"
const historyPodScope = "?namespace=lab&pod=work&uid=pod-current"

func historyFixtureRequest(t *testing.T, s *Server, client *http.Client, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	s.registerResourceHistory(func(pattern string, write bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		if write {
			t.Fatalf("resource history registers a write: %s", pattern)
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(w, r, client); err != nil {
				fail(w, err)
			}
		})
	})
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if s.Mode == "managed" {
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "reader", role: "viewer"}))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func historyTestPod(w http.ResponseWriter, uid string, created time.Time) {
	fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"work","namespace":"lab","uid":%q,"resourceVersion":"1","creationTimestamp":%q},"spec":{"nodeName":"worker.arm","containers":[{"name":"work","resources":{"requests":{"cpu":"500m","memory":"64Mi"},"limits":{"cpu":"1","memory":"128Mi"}}}]},"status":{"phase":"Running"}}`, uid, created.UTC().Format(time.RFC3339))
}

func historyFixtureKubernetes(t *testing.T, pod func(http.ResponseWriter)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer test-caller" {
			t.Error("history dropped the caller credential")
		}
		switch r.URL.Path {
		case "/api/v1/namespaces/lab/pods/work":
			pod(w)
		case "/apis/metrics.k8s.io/v1beta1/namespaces/lab/pods/work":
			stamp := time.Now().UTC().Add(-15 * time.Second).Format(time.RFC3339)
			fmt.Fprintf(w, `{"apiVersion":"metrics.k8s.io/v1beta1","kind":"PodMetrics","metadata":{"name":"work","namespace":"lab"},"timestamp":%q,"window":"15s","containers":[{"name":"work","usage":{"cpu":"125m","memory":"48Mi"}}]}`, stamp)
		default:
			t.Errorf("unexpected Kubernetes request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestResourceHistoryWithoutProviderRetainsPodUsageAndCapacity(t *testing.T) {
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", "")
	k := historyFixtureKubernetes(t, func(w http.ResponseWriter) {
		historyTestPod(w, "pod-current", time.Now().Add(-time.Hour))
	})
	cluster := &kube.Connection{Base: k.URL, Transport: k.Client().Transport}
	w := historyFixtureRequest(t, &Server{Mode: "local", Cluster: cluster}, cluster.Client("test-caller"), historyRoute+historyPodScope)
	var report client.ResourceHistory
	diagnosticDecode(t, w, &report)
	if report.State != "disabled" || report.UID != "pod-current" || report.CurrentState != "available" ||
		report.Current == nil || report.Capacity == nil || !historyTestValue(report.Current.CPU, .125) ||
		!historyTestValue(report.Current.Memory, 48*(1<<20)) || !historyTestValue(report.Capacity.CPURequest, .5) ||
		!historyTestValue(report.Capacity.MemoryLimit, 128*(1<<20)) {
		t.Fatalf("unexpected current pod history: %+v", report)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("the reading is cacheable")
	}
}

func TestResourceHistoryRejectsUnsafeRequestsAndStalePods(t *testing.T) {
	var upstream atomic.Int32
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstream.Add(1)
		w.WriteHeader(500)
	}))
	defer prom.Close()
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", prom.URL)
	k := historyFixtureKubernetes(t, func(w http.ResponseWriter) {
		historyTestPod(w, "pod-new", time.Now().Add(-time.Hour))
	})
	cluster := &kube.Connection{Base: k.URL, Transport: k.Client().Transport}
	for _, tc := range []struct {
		mode, query string
		want        int
	}{
		{"local", historyPodScope + "&window=999d", 400},
		{"local", historyPodScope + "&query=up", 400},
		{"local", historyPodScope + "&uid=dup", 400},
		{"local", historyPodScope + "&node=worker.arm", 400},
		{"local", "?namespace=lab&pod=work", 400},
		{"local", "?namespace=lab&pod=bad%22%7D&uid=current", 400},
		{"local", historyPodScope, 409},
		{"proxy-viewer", historyPodScope, 403},
		{"managed", historyPodScope, 403},
	} {
		t.Run(tc.mode+tc.query, func(t *testing.T) {
			w := historyFixtureRequest(t, &Server{Mode: tc.mode, Cluster: cluster}, cluster.Client("test-caller"), historyRoute+tc.query)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", w.Code, tc.want, w.Body)
			}
		})
	}
	if upstream.Load() != 0 {
		t.Error("unsafe, denied, or stale requests reached Prometheus")
	}
}

func TestResourceHistoryPreservesGapsAndDropsUpstreamDetails(t *testing.T) {
	created := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Second)
	k := historyFixtureKubernetes(t, func(w http.ResponseWriter) {
		historyTestPod(w, "pod-current", created)
	})
	var queries atomic.Int32
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries.Add(1)
		if r.URL.Path != "/api/v1/query_range" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("invalid Prometheus request %s", r.URL)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		query := r.Form.Get("query")
		if !strings.Contains(query, `namespace="lab",pod="work"`) || !strings.Contains(query, "pod-current") || strings.Contains(query, "private-fixture") {
			t.Errorf("missing validated scope or UID in %q", query)
		}
		start, err := strconv.ParseFloat(r.Form.Get("start"), 64)
		if err != nil || start < float64(created.Unix()) || r.Form.Get("step") != "30" {
			t.Errorf("invalid range %v", r.Form)
		}
		if strings.Contains(query, "memory") {
			w.WriteHeader(502)
			fmt.Fprint(w, "private-fixture-upstream")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"label":"private-fixture-label"},"values":[[%f,"0"],[%f,"NaN"],[%f,"0.5"]]}]}}`, start, start+30, start+60)
	}))
	defer prom.Close()
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", prom.URL)
	cluster := &kube.Connection{Base: k.URL, Transport: k.Client().Transport}
	w := historyFixtureRequest(t, &Server{Mode: "local", Cluster: cluster}, cluster.Client("test-caller"), historyRoute+historyPodScope)
	var report struct {
		State  string
		Series []struct {
			Metric, State string
			Samples       []struct{ Value float64 }
		}
	}
	diagnosticDecode(t, w, &report)
	if queries.Load() != 2 || report.State != "partial" || len(report.Series) != 2 ||
		report.Series[0].Metric != "cpu" || len(report.Series[0].Samples) != 2 || report.Series[0].Samples[0].Value != 0 ||
		report.Series[1].State != "unavailable" {
		data, _ := json.Marshal(report)
		t.Fatalf("unexpected Prometheus projection: %s", data)
	}
}

func historyTestValue(got *float64, want float64) bool {
	return got != nil && *got == want
}

func TestResourceHistoryChecksCallerScopeForCurrentReadings(t *testing.T) {
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", "http://unused.invalid")
	created := time.Now().Add(-time.Hour).UTC()
	k := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":"lab-namespace","resourceVersion":"2","creationTimestamp":%q}}`, historyTime(created))
		case "/apis/metrics.k8s.io/v1beta1/namespaces/lab/pods":
			if r.URL.Query().Get("limit") != "200" {
				t.Error("unbounded metrics list")
			}
			http.Error(w, "private-fixture-rbac", http.StatusForbidden)
		default:
			t.Errorf("unexpected read %s", r.URL)
			w.WriteHeader(500)
		}
	}))
	defer k.Close()
	cluster := &kube.Connection{Base: k.URL, Transport: k.Client().Transport}
	s := &Server{Mode: "managed", Cluster: cluster, Managed: &Managed{namespaces: []string{"lab"}}}
	var report client.ResourceHistory
	w := historyFixtureRequest(t, s, cluster.Client("test-caller"), historyRoute+"?namespace=lab")
	diagnosticDecode(t, w, &report)
	if report.CurrentState != "denied" || report.State != "denied" || report.Current != nil {
		t.Fatalf("provider or Kubernetes data escaped caller scope: %+v", report)
	}
	for _, path := range []string{historyRoute, historyRoute + "?namespace=other"} {
		w := historyFixtureRequest(t, s, cluster.Client("test-caller"), path)
		if w.Code != http.StatusForbidden {
			t.Fatalf("unscoped history returned %d: %s", w.Code, w.Body)
		}
	}
}

func TestResourceHistoryRechecksIdentityBeforeReturning(t *testing.T) {
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", "")
	var lookups atomic.Int32
	created := time.Now().Add(-time.Hour)
	k := historyFixtureKubernetes(t, func(w http.ResponseWriter) {
		uid := "pod-current"
		if lookups.Add(1) > 1 {
			uid = "pod-replaced"
		}
		historyTestPod(w, uid, created)
	})
	cluster := &kube.Connection{Base: k.URL, Transport: k.Client().Transport}
	w := historyFixtureRequest(t, &Server{Mode: "local", Cluster: cluster}, cluster.Client("test-caller"), historyRoute+historyPodScope)
	if w.Code != http.StatusConflict || strings.Contains(w.Body.String(), "pod-replaced") || strings.Contains(w.Body.String(), "0.125") {
		t.Fatalf("the response included mismatched identity or readings: %d %s", w.Code, w.Body)
	}
}

func TestResourceHistoryProviderLimitsAndCancellation(t *testing.T) {
	t.Run("redirect", func(t *testing.T) {
		redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("Prometheus redirect was followed")
			w.WriteHeader(500)
		}))
		defer redirect.Close()
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, redirect.URL, http.StatusTemporaryRedirect)
		}))
		defer h.Close()
		testHistoryUnavailable(t, h.URL)
	})
	t.Run("oversized", func(t *testing.T) {
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[]},"ignored":"%s"}`, strings.Repeat("x", 270<<10))
		}))
		defer h.Close()
		testHistoryUnavailable(t, h.URL)
	})
	t.Run("cancellation", func(t *testing.T) {
		received := make(chan struct{}, 1)
		resolved := make(chan struct{})
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseForm(); err != nil {
				return
			}
			received <- struct{}{}
			select {
			case <-r.Context().Done():
				close(resolved)
			case <-time.After(5 * time.Second):
			}
		}))
		defer h.Close()
		provider := newHistoryProvider(h.URL)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		result := make(chan client.ResourceHistorySeries, 1)
		go func() {
			end := time.Now().UTC().Truncate(time.Minute)
			result <- provider.query(ctx, historyQueries(historySelection{scope: "cluster"}, "")[0],
				promv1.Range{Start: end.Add(-time.Hour), End: end, Step: time.Minute})
		}()
		select {
		case <-received:
			cancel()
		case <-time.After(3 * time.Second):
			t.Fatal("query did not reach the provider")
		}
		select {
		case <-resolved:
		case <-time.After(2 * time.Second):
			t.Fatal("provider request was not canceled")
		}
		if series := <-result; series.State != "unavailable" {
			t.Fatalf("canceled provider produced a result: %+v", series)
		}
	})
}

func testHistoryUnavailable(t *testing.T, address string) {
	t.Helper()
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", address)
	k := historyFixtureKubernetes(t, func(w http.ResponseWriter) {
		historyTestPod(w, "pod-current", time.Now().Add(-2*time.Hour).Truncate(time.Minute))
	})
	cluster := &kube.Connection{Base: k.URL, Transport: k.Client().Transport}
	w := historyFixtureRequest(t, &Server{Mode: "local", Cluster: cluster}, cluster.Client("test-caller"), historyRoute+historyPodScope)
	var report client.ResourceHistory
	diagnosticDecode(t, w, &report)
	if report.State != "unavailable" || report.CurrentState != "available" {
		t.Fatalf("provider failure discarded the current reading: %+v", report)
	}
}

func TestResourceHistoryKeepsClusterCapacityWhenMetricsAPIIsMissing(t *testing.T) {
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", "")
	k := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("limit") != "200" {
			t.Errorf("unbounded list %s", r.URL)
		}
		switch r.URL.Path {
		case "/api/v1/nodes":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"NodeList","items":[
{"metadata":{"name":"worker.arm","uid":"node-arm","resourceVersion":"1"},"status":{"allocatable":{"cpu":"4","memory":"4Gi","ephemeral-storage":"20Gi"}}},
{"metadata":{"name":"worker.amd","uid":"node-amd","resourceVersion":"2"},"status":{"allocatable":{"cpu":"8","memory":"8Gi"}}}]}`)
		case "/apis/metrics.k8s.io/v1beta1/nodes":
			http.Error(w, "private-fixture-missing", http.StatusNotFound)
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer k.Close()
	cluster := &kube.Connection{Base: k.URL, Transport: k.Client().Transport}
	w := historyFixtureRequest(t, &Server{Mode: "local", Cluster: cluster}, cluster.Client("test-caller"), historyRoute+"?window=7d")
	var report client.ResourceHistory
	diagnosticDecode(t, w, &report)
	if report.Scope != "cluster" || report.State != "disabled" || report.CurrentState != "missing" ||
		report.Current != nil || report.Capacity == nil || !historyTestValue(report.Capacity.CPU, 12) ||
		!historyTestValue(report.Capacity.Memory, 12*(1<<30)) || report.Capacity.EphemeralStorage != nil ||
		report.Window != "7d" || report.StepSeconds != 1800 {
		t.Fatalf("unexpected partial inventory: %+v", report)
	}
}
