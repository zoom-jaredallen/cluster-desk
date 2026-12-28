package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestFleetPartial(t *testing.T) {
	t.Run("bounded peer fanout", func(t *testing.T) {
		const peerCount = 10
		sites := []fleetSite{{ID: "local"}}
		for i := range peerCount {
			sites = append(sites, fleetSite{ID: fmt.Sprintf("peer-%d", i)})
		}
		var inFlight, maxFlight, calls atomic.Int32
		localReady := make(chan struct{})
		firstWave := make(chan struct{})
		remote := func(ctx context.Context, site fleetSite) (fleetObservation, error) {
			n := inFlight.Add(1)
			if n > maxFlight.Load() {
				for seen := maxFlight.Load(); n > seen && !maxFlight.CompareAndSwap(seen, n); seen = maxFlight.Load() {
				}
			}
			defer inFlight.Add(-1)
			if calls.Add(1) == 3 {
				close(firstWave)
			}
			select {
			case <-firstWave:
			case <-ctx.Done():
				return fleetObservation{}, ctx.Err()
			}
			select {
			case <-localReady:
			case <-ctx.Done():
				t.Error("remote work delayed the local read")
				return fleetObservation{}, ctx.Err()
			}
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > 3*time.Second {
				t.Error("missing per-peer deadline")
			}
			switch site.ID {
			case "peer-1":
				<-ctx.Done()
				return fleetObservation{}, ctx.Err()
			case "peer-2":
				return fleetObservation{}, kube.E(502, "upstream private details")
			case "peer-3":
				return fleetObservation{}, kube.E(401, "unauthenticated")
			case "peer-4":
				return fleetObservation{}, kube.E(409, "incompatible")
			}
			return fleetObservation{State: "ready"}, nil
		}
		local := func(context.Context) (fleetObservation, error) {
			close(localReady)
			return fleetObservation{State: "ready"}, nil
		}
		report, err := fleetFanout(t.Context(), sites, "local", make(chan struct{}, 3), local, remote)
		if err != nil || !report.Partial || len(report.Sites) != 11 || calls.Load() != peerCount || maxFlight.Load() != 3 {
			t.Fatalf("partial fanout %+v, error %v, calls %d, peak %d", report, err, calls.Load(), maxFlight.Load())
		}
		for i, want := range []string{"ready", "ready", "offline", "offline", "signin", "changed", "ready"} {
			if got := report.Sites[i]; got.State != want || got.ID != sites[i].ID || strings.Contains(got.Message, "private") {
				t.Fatalf("site %d = %+v, wanted %q", i, got, want)
			}
		}
	})

	t.Run("missing API and restricted scope", func(t *testing.T) {
		cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v1/namespaces/visible":
				writeFleetNamespace(w, "visible", "ns-1")
			case "/apis/apps/v1/namespaces/visible/deployments":
				http.Error(w, "private provider wording", http.StatusNotFound)
			default:
				t.Errorf("unexpected upstream read %q", r.URL.Path)
				http.Error(w, "denied", http.StatusForbidden)
			}
		}))
		defer cluster.Close()
		s := &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"visible"}}, Cluster: &kube.Connection{Base: cluster.URL}}
		h := fleetFixture(s, cluster.Client())
		p := principal{"limited", "viewer"}
		out := callFleetReport(t, h, p, "/fleet/summary", http.StatusOK)
		if !out.Partial || out.Sites[0].Nodes != nil || out.Sites[0].Version != "" {
			t.Fatalf("restricted summary exposed cluster evidence %+v", out)
		}
		out = callFleetReport(t, h, p, "/fleet/search?namespace=hidden", http.StatusOK)
		if !out.Partial || out.Sites[0].State != "denied" || len(out.Sites[0].Applications) != 0 {
			t.Fatalf("restricted search leaked unauthorized evidence %+v", out)
		}
		out = callFleetReport(t, h, p, "/fleet/search?namespace=visible", http.StatusOK)
		if !out.Partial || out.Sites[0].State != "unavailable" || strings.Contains(out.Sites[0].Message, "private") {
			t.Fatalf("missing API treated as negative evidence %+v", out)
		}
	})
}

func TestFleetSwitch(t *testing.T) {
	var replacement, forbidden atomic.Bool
	var reads atomic.Int32
	cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/visible":
			uid := "ns-1"
			if replacement.Load() {
				uid = "ns-2"
			}
			writeFleetNamespace(w, "visible", uid)
		case "/apis/apps/v1/namespaces/visible/deployments":
			reads.Add(1)
			if forbidden.Load() {
				http.Error(w, "denied", http.StatusForbidden)
				return
			}
			name, next := "web-a", "private-kubernetes-token"
			if r.URL.Query().Get("continue") == next {
				name, next = "web-b", ""
			}
			_, _ = fmt.Fprintf(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","metadata":{"continue":%q,"resourceVersion":"222"},"items":[{"metadata":{"namespace":"visible","name":%q,"uid":%q,"resourceVersion":"123","generation":1},"spec":{"replicas":1,"template":{"spec":{"containers":[{"name":"app","image":"repo.example/web:one","env":[{"name":"SECRET","value":"private-value"}]}]}}},"status":{"observedGeneration":1,"readyReplicas":1,"updatedReplicas":1,"availableReplicas":1}}]}`, next, name, name+"-id")
		default:
			t.Errorf("unexpected upstream read %q", r.URL.Path)
			http.Error(w, "denied", http.StatusForbidden)
		}
	}))
	defer cluster.Close()
	s := &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"visible"}}, Cluster: &kube.Connection{Base: cluster.URL}}
	h := fleetFixture(s, cluster.Client())
	p := principal{"limited", "viewer"}
	base := "/fleet/search?namespace=visible&q=web"
	first := callFleetReport(t, h, p, base, http.StatusOK)
	site := first.Sites[0]
	if !first.Partial || site.Cursor == "" || strings.Contains(site.Cursor, "private") || len(site.Applications) != 1 {
		t.Fatalf("missing paged search %+v", first)
	}
	if got := site.Applications[0]; got.NamespaceUID != "ns-1" || got.UID != "web-a-id" || got.Name != "web-a" || !got.Healthy || got.Image != "repo.example/web:one" {
		t.Fatalf("incorrect search identity %+v", got)
	}
	pagePath := base + "&peers=" + url.QueryEscape(first.LocalID) + "&cursor=" + url.QueryEscape(site.Cursor)
	second := callFleetReport(t, h, p, pagePath, http.StatusOK)
	if second.Partial || len(second.Sites[0].Applications) != 1 || second.Sites[0].Applications[0].Name != "web-b" || second.Sites[0].Cursor != "" {
		t.Fatalf("missing continuation %+v", second)
	}
	before := reads.Load()
	callFleetReport(t, h, principal{"other", "viewer"}, pagePath, http.StatusConflict)
	callFleetReport(t, h, principal{"limited", "administrator"}, pagePath, http.StatusConflict)
	callFleetReport(t, h, p, strings.Replace(pagePath, "q=web", "q=other", 1), http.StatusConflict)
	callFleetReport(t, h, p, pagePath+"x", http.StatusConflict)
	if reads.Load() != before {
		t.Fatal("invalid cursor reached Kubernetes")
	}
	forbidden.Store(true)
	denied := callFleetReport(t, h, p, pagePath, http.StatusOK)
	if denied.Sites[0].State != "denied" || len(denied.Sites[0].Applications) != 0 || denied.Sites[0].Cursor != "" {
		t.Fatalf("revoked list still usable %+v", denied)
	}
	forbidden.Store(false)
	replacement.Store(true)
	before = reads.Load()
	changed := callFleetReport(t, h, p, pagePath, http.StatusOK)
	if changed.Sites[0].State != "changed" || len(changed.Sites[0].Applications) != 0 || reads.Load() != before {
		t.Fatalf("cursor reached replacement namespace %+v", changed)
	}
}

func writeFleetNamespace(w http.ResponseWriter, name, uid string) {
	_, _ = fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":%q,"uid":%q,"resourceVersion":"123"},"status":{"phase":"Active"}}`, name, uid)
}

func fleetFixture(s *Server, h *http.Client) *http.ServeMux {
	mux := http.NewServeMux()
	s.registerFleet(func(pattern string, _ bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, h); err != nil {
				fail(w, err)
			}
		})
	})
	return mux
}

func callFleetReport(t *testing.T, h http.Handler, p principal, path string, status int) fleetReport {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1"+path, nil)
	r = r.WithContext(context.WithValue(t.Context(), principalKey{}, p))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status || strings.Contains(w.Body.String(), "private-value") || strings.Contains(w.Body.String(), "private-kubernetes-token") {
		t.Fatalf("%s returned %d, wanted %d. Body %s", path, w.Code, status, w.Body.String())
	}
	var out fleetReport
	if status == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestFleetCapacityEvidence(t *testing.T) {
	var metricsState atomic.Int32
	metricsState.Store(200)
	var kubernetesCalls atomic.Int32
	cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kubernetesCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/version":
			_, _ = fmt.Fprint(w, `{"gitVersion":"v1.36.2+k3s1"}`)
		case "/api/v1/nodes":
			_, _ = fmt.Fprint(w, `{"apiVersion":"v1","kind":"NodeList","items":[{"metadata":{"name":"node-a","uid":"uid-a","resourceVersion":"73"},"status":{"nodeInfo":{"architecture":"arm64"},"capacity":{"cpu":"4"},"allocatable":{"cpu":"3900m"},"conditions":[{"type":"Ready","status":"True"}]}},{"metadata":{"name":"node-b","uid":"uid-b","resourceVersion":"73"},"spec":{"unschedulable":true},"status":{"nodeInfo":{"architecture":"amd64"},"capacity":{"cpu":"4"},"allocatable":{"cpu":"2"},"conditions":[{"type":"Ready","status":"False"}]}}]}`)
		case "/api/v1/pods":
			if r.URL.Query().Get("fieldSelector") == "" {
				t.Error("pod read did not select assigned, non-terminal pods")
			}
			_, _ = fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[{"metadata":{"name":"work-a","namespace":"apps","uid":"pod-a","resourceVersion":"39"},"spec":{"nodeName":"node-a","containers":[{"name":"app","resources":{"requests":{"cpu":"250m"}}}]},"status":{"phase":"Running"}}]}`)
		case "/apis/metrics.k8s.io/v1beta1/nodes":
			if code := int(metricsState.Load()); code != 200 {
				http.Error(w, "missing metrics API", code)
				return
			}
			now := diagnosticStamp(time.Now())
			_, _ = fmt.Fprintf(w, `{"apiVersion":"metrics.k8s.io/v1beta1","kind":"NodeMetricsList","items":[{"metadata":{"name":"node-a","uid":"uid-a"},"window":"15s","timestamp":%q,"usage":{"cpu":"1","memory":"120Mi"}},{"metadata":{"name":"node-b","uid":"uid-b"},"window":"15s","timestamp":%q,"usage":{"cpu":"1","memory":"120Mi"}}]}`, now, now)
		default:
			t.Errorf("unexpected upstream read %q", r.URL.Path)
			http.Error(w, "invalid", http.StatusNotFound)
		}
	}))
	defer cluster.Close()
	s := &Server{Mode: "local", Cluster: &kube.Connection{Base: cluster.URL}}
	h := fleetFixture(s, cluster.Client())
	peers := callFleetReport(t, h, principal{}, "/fleet/peers", http.StatusOK)
	if len(peers.Sites) != 1 || peers.Sites[0].ID != peers.LocalID || kubernetesCalls.Load() != 0 {
		t.Fatalf("peer directory started evidence reads %+v", peers)
	}
	out := callFleetReport(t, h, principal{}, "/fleet/summary", http.StatusOK)
	site := out.Sites[0]
	if out.Partial || site.State != "degraded" || site.ObservedAt == "" || site.Version != "v1.36.2+k3s1" || strings.Join(site.Architectures, ",") != "amd64,arm64" ||
		site.ReadyNodes == nil || *site.ReadyNodes != 1 || site.Nodes == nil || *site.Nodes != 2 ||
		site.CPUPercent == nil || *site.CPUPercent != 25 || site.FreeMilliCPU == nil || *site.FreeMilliCPU != 3650 {
		t.Fatalf("summary has incorrect Kubernetes evidence %+v", out)
	}
	metricsState.Store(404)
	out = callFleetReport(t, h, principal{}, "/fleet/summary", http.StatusOK)
	site = out.Sites[0]
	if !out.Partial || site.State != "degraded" || site.CPUPercent != nil || site.FreeMilliCPU == nil || *site.FreeMilliCPU != 3650 {
		t.Fatalf("missing metrics impaired independent evidence %+v", out)
	}
	before := kubernetesCalls.Load()
	callFleetReport(t, h, principal{}, "/federation/summary", http.StatusUnauthorized)
	callFleetReport(t, h, principal{}, "/federation/search", http.StatusUnauthorized)
	if kubernetesCalls.Load() != before {
		t.Fatal("unverified federation request reached Kubernetes")
	}
}

func TestFleetProjectionValidation(t *testing.T) {
	q := fleetQuery{namespace: "apps", q: "web"}
	app := fleetApplication{Namespace: "apps", NamespaceUID: "ns-a", Name: "web", UID: "deploy-a", ResourceVersion: "39", Image: "registry.example/web:one", Container: "app", Ready: 1, Replicas: 1}
	for _, tc := range []struct {
		name string
		edit func(*fleetObservation)
	}{
		{"out of scope", func(o *fleetObservation) { o.Applications[0].Namespace = "hidden" }},
		{"duplicates", func(o *fleetObservation) { o.Applications = append(o.Applications, o.Applications[0]) }},
		{"credentials", func(o *fleetObservation) { o.Applications[0].Image = "user:password@registry.example/web" }},
		{"cursor without partial", func(o *fleetObservation) { o.Cursor = "continue" }},
		{"offline evidence", func(o *fleetObservation) { o.State, o.Partial = "offline", true }},
		{"changed evidence", func(o *fleetObservation) { o.State, o.Partial = "changed", true }},
		{"denied evidence", func(o *fleetObservation) { o.State, o.Partial = "denied", true }},
		{"sign-in evidence", func(o *fleetObservation) { o.State, o.Partial = "signin", true }},
		{"invalid nodes", func(o *fleetObservation) { o.Nodes, o.ReadyNodes = new(2), new(3) }},
		{"invalid freshness", func(o *fleetObservation) { o.ObservedAt = "last night" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := fleetObservation{State: "ready", Applications: []fleetApplication{app}}
			if !validFleetProjection(o, "search", q) {
				t.Fatal("valid peer projection rejected")
			}
			tc.edit(&o)
			if validFleetProjection(o, "search", q) {
				t.Fatal("invalid peer projection accepted")
			}
		})
	}
}

func TestFleetResponseBudget(t *testing.T) {
	report := fleetReport{}
	for i := range 5 {
		apps := make([]fleetApplication, fleetSearchLimit)
		for j := range apps {
			apps[j] = fleetApplication{Namespace: "apps", NamespaceUID: "ns-a", Name: fmt.Sprintf("web-%d", j), UID: "deploy-a", ResourceVersion: "39", Image: "registry.example/web:one", Container: "app", Ready: 1, Replicas: 1}
		}
		report.Sites = append(report.Sites, fleetObservation{ID: fmt.Sprintf("peer-%d", i), State: "ready", Applications: apps, Cursor: "continuation"})
	}
	limitFleetReport(&report)
	if !report.Partial {
		t.Fatal("shortened report appeared complete")
	}
	total := 0
	for _, site := range report.Sites {
		total += len(site.Applications)
		if len(site.Applications) != 20 || !site.Partial || site.Cursor != "" || !strings.Contains(site.Message, "namespace") {
			t.Fatalf("site missing fair partial page or recovery guidance: %+v", site)
		}
	}
	if total != 100 {
		t.Fatalf("got %d application rows, want 100", total)
	}
	w := httptest.NewRecorder()
	if err := fleetOutput(t.Context(), w, report); err != nil || w.Code != http.StatusOK || w.Body.Len() > 512<<10 {
		t.Fatalf("bounded report returned status %d, %d bytes and error %v", w.Code, w.Body.Len(), err)
	}
	w = httptest.NewRecorder()
	report.Sites[0].Origin = strings.Repeat("x", 512<<10)
	if err := fleetOutput(t.Context(), w, report); err == nil || w.Body.Len() != 0 {
		t.Fatalf("oversized report returned %d bytes and error %v", w.Body.Len(), err)
	}
}
