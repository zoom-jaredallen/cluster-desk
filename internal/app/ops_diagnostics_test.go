package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func diagnosticResponse(t *testing.T, s *Server, h *http.Client, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	s.registerDiagnostics(func(pattern string, write bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		if write {
			t.Fatalf("diagnostics registers a mutation: %s", pattern)
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(w, r, h); err != nil {
				fail(w, err)
			}
		})
	})
	r := httptest.NewRequest("GET", path, nil)
	if s.Mode == "managed" {
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "reader", role: "viewer"}))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func diagnosticDecode(t *testing.T, w *httptest.ResponseRecorder, out any) {
	t.Helper()
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "private-fixture") {
		t.Fatalf("unexpected diagnostics response %d: %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
		t.Fatal(err)
	}
}

const diagnosticTestNode = `{"metadata":{"name":"worker.arm","uid":"node-current","resourceVersion":"2","labels":{"kubernetes.io/arch":"arm64"}},"status":{"allocatable":{"cpu":"4","memory":"4Gi","pods":"110","ephemeral-storage":"20Gi"},"conditions":[{"type":"Ready","status":"True","message":"private-fixture-condition"}],"nodeInfo":{"architecture":"arm64"}}}`

func TestDiagnosticNodeUsesSchedulerRequestsAndBudgetSelectors(t *testing.T) {
	k := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/nodes/worker.arm":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Node",%s`, diagnosticTestNode[1:])
		case "/api/v1/pods":
			if r.URL.Query().Get("fieldSelector") != "spec.nodeName=worker.arm" || r.URL.Query().Get("limit") == "" {
				t.Error("unbounded or unscoped node pod list")
			}
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[
{"metadata":{"name":"app","namespace":"lab","uid":"app","resourceVersion":"1","labels":{"app":"test"},"annotations":{"note":"private-fixture-secret"}},
 "spec":{"nodeName":"worker.arm","containers":[{"name":"app","resources":{"requests":{"cpu":"1","memory":"256Mi"}}}],
 "initContainers":[{"name":"side","restartPolicy":"Always","resources":{"requests":{"cpu":"500m"}}},{"name":"init","resources":{"requests":{"cpu":"2"}}}],
 "overhead":{"cpu":"50m"},"volumes":[{"name":"cache","emptyDir":{}}]},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}]}},
{"metadata":{"name":"resizing","namespace":"lab","uid":"resizing","resourceVersion":"5","ownerReferences":[{"apiVersion":"apps/v1","kind":"DaemonSet","name":"helper","uid":"owner","controller":true}]},
 "spec":{"nodeName":"worker.arm","containers":[{"name":"app","resources":{"requests":{"cpu":"250m"}}}],"resources":{"requests":{"memory":"512Mi"}}},
 "status":{"phase":"Running","containerStatuses":[{"name":"app","allocatedResources":{"cpu":"750m"},"resources":{"requests":{"cpu":"500m"}}}]}},
{"metadata":{"name":"completed","namespace":"lab","uid":"completed","resourceVersion":"1"},"spec":{"nodeName":"worker.arm","containers":[{"name":"app","resources":{"requests":{"cpu":"999"}}}]},"status":{"phase":"Succeeded"}}]}`)
		case "/apis/policy/v1/namespaces/lab/poddisruptionbudgets":
			fmt.Fprint(w, `{"apiVersion":"policy/v1","kind":"PodDisruptionBudgetList","items":[
{"metadata":{"name":"zero","namespace":"lab","uid":"zero","resourceVersion":"1","generation":2},
"spec":{"selector":{"matchExpressions":[{"key":"app","operator":"In","values":["test"]}]}},
"status":{"observedGeneration":2,"disruptionsAllowed":0,"expectedPods":1,"desiredHealthy":1,"currentHealthy":1}},
{"metadata":{"name":"nil-selector","namespace":"lab","uid":"nil","resourceVersion":"1","generation":1},
"spec":{},"status":{"observedGeneration":1,"disruptionsAllowed":0}}]}`)
		default:
			t.Errorf("unexpected Kubernetes request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer k.Close()
	w := diagnosticResponse(t, &Server{Cluster: &kube.Connection{Base: k.URL}}, k.Client(), "/api/v1/operations/nodes/worker.arm?uid=node-current")
	var report struct {
		Capacity []struct{ Name, Requested string }
		Pods     []struct {
			Pod           struct{ Name string }
			EvictionState string
			Risks         []string
		}
	}
	diagnosticDecode(t, w, &report)
	for _, row := range report.Capacity {
		switch row.Name {
		case "cpu":
			if row.Requested != "3300m" {
				t.Errorf("requested CPU = %s, want 3300m (2550m init peak with overhead + 750m resize)", row.Requested)
			}
		case "memory":
			if row.Requested != "768Mi" {
				t.Errorf("requested memory = %s, want 768Mi", row.Requested)
			}
		}
	}
	if len(report.Capacity) < 4 || len(report.Pods) != 2 {
		t.Fatalf("unexpected node report: %+v", report)
	}
	if report.Pods[0].Pod.Name != "app" || report.Pods[0].EvictionState != "blocked" ||
		!strings.Contains(strings.Join(report.Pods[0].Risks, ","), "empty-dir") ||
		!strings.Contains(strings.Join(report.Pods[0].Risks, ","), "unmanaged") ||
		report.Pods[1].EvictionState != "daemon" {
		t.Fatalf("unexpected disruption evidence: %+v", report.Pods)
	}
}

func TestDiagnosticPendingPodSeparatesSchedulerEvidenceFromCurrentChecks(t *testing.T) {
	k := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab/pods/pending":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Pod","metadata":{"name":"pending","namespace":"lab","uid":"pod-current","resourceVersion":"2"},
"spec":{"nodeSelector":{"kubernetes.io/arch":"amd64","private-fixture-selector":"abc"},"containers":[{"name":"app","resources":{"requests":{"cpu":"8"}}}]},
"status":{"phase":"Pending","conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable","message":"private-fixture-conditions"}]}}`)
		case "/api/v1/nodes":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"NodeList","items":[%s]}`, diagnosticTestNode)
		case "/api/v1/pods":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[]}`)
		case "/api/v1/namespaces/lab/events":
			if r.URL.Query().Get("fieldSelector") != "involvedObject.uid=pod-current" {
				t.Error("pod event read is not scoped to its UID")
			}
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"EventList","items":[
{"metadata":{"name":"retained","namespace":"lab","uid":"event-old","resourceVersion":"1"},"involvedObject":{"apiVersion":"v1","kind":"Pod","name":"pending","namespace":"lab","uid":"pod-stale"},
"type":"Warning","reason":"FailedScheduling","source":{"component":"default-scheduler"},"message":"0/1 nodes are available: 1 Insufficient memory."},
{"metadata":{"name":"current","namespace":"lab","uid":"event-current","resourceVersion":"1"},"involvedObject":{"apiVersion":"v1","kind":"Pod","name":"pending","namespace":"lab","uid":"pod-current"},
"type":"Warning","reason":"FailedScheduling","source":{"component":"default-scheduler"},"message":"0/1 nodes are available: 1 Insufficient cpu, 1 node(s) didn't match Pod's node affinity/selector. private-fixture-event-text"},
{"metadata":{"name":"spoof","namespace":"lab","uid":"event-spoof","resourceVersion":"1"},"involvedObject":{"apiVersion":"v1","kind":"Pod","name":"pending","namespace":"lab","uid":"pod-current"},
"type":"Warning","reason":"FailedScheduling","source":{"component":"private-fixture-controller"},"message":"Insufficient memory"}]}`)
		default:
			t.Errorf("unexpected Kubernetes request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer k.Close()
	s := &Server{Cluster: &kube.Connection{Base: k.URL}}
	w := diagnosticResponse(t, s, k.Client(), "/api/v1/operations/pods/pending?namespace=lab&uid=pod-current")
	var report struct {
		Events []struct {
			Source string
			Codes  []string
		}
		Candidates []struct {
			Node     string
			Findings []struct{ Code, State string }
		}
	}
	diagnosticDecode(t, w, &report)
	if len(report.Events) != 2 || report.Events[0].Source != "Scheduler" ||
		strings.Join(report.Events[0].Codes, ",") != "insufficient-cpu,node-affinity" ||
		report.Events[1].Source == "Scheduler" || len(report.Events[1].Codes) != 0 {
		t.Fatalf("unexpected scheduler evidence: %+v", report.Events)
	}
	codes := map[string]string{}
	for _, candidate := range report.Candidates {
		for _, finding := range candidate.Findings {
			codes[finding.Code] = finding.State
		}
	}
	if codes["architecture"] != "blocker" || codes["insufficient-cpu"] != "blocker" || codes["node-selector"] != "blocker" {
		t.Fatalf("missing present-day scheduling constraints: %+v", report.Candidates)
	}
	w = diagnosticResponse(t, s, k.Client(), "/api/v1/operations/pods/pending?namespace=lab&uid=pod-old")
	if w.Code != http.StatusConflict {
		t.Fatalf("replacement pod accepted: %d %s", w.Code, w.Body)
	}
}

func TestDiagnosticManagedScopeAndDeniedPartialInventory(t *testing.T) {
	var upstream atomic.Int32
	k := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstream.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab/pods":
			if r.URL.Query().Get("fieldSelector") != "status.phase=Pending" {
				t.Error("pending inventory missing selector")
			}
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[
{"metadata":{"name":"visible","namespace":"lab","uid":"visible","resourceVersion":"2"},"status":{"phase":"Pending"}}]}`)
		case "/api/v1/namespaces/denied/pods":
			w.WriteHeader(403)
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","reason":"Forbidden","message":"private-fixture-denial","code":403}`)
		default:
			t.Errorf("broadened managed scope: %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer k.Close()
	s := &Server{Cluster: &kube.Connection{Base: k.URL}, Mode: "managed", Managed: &Managed{namespaces: []string{"lab", "denied"}}}
	w := diagnosticResponse(t, s, k.Client(), "/api/v1/operations/pods?namespace=outside")
	if w.Code != http.StatusForbidden || upstream.Load() != 0 {
		t.Fatalf("outside scope read: %d, calls=%d", w.Code, upstream.Load())
	}
	var result struct {
		State string
		Items []struct{ Name string }
	}
	diagnosticDecode(t, diagnosticResponse(t, s, k.Client(), "/api/v1/operations/pods"), &result)
	if result.State != "partial" || len(result.Items) != 1 || result.Items[0].Name != "visible" {
		t.Fatalf("denied namespace erased visible data: %+v", result)
	}
}

func TestDiagnosticReadKeepsCompletePagesWhenContinuationFails(t *testing.T) {
	k := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/nodes" {
			t.Errorf("unexpected Kubernetes request %s", r.URL.Path)
			w.WriteHeader(500)
			return
		}
		switch r.URL.Query().Get("continue") {
		case "":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"NodeList","metadata":{"continue":"node-page-two"},"items":[%s]}`, diagnosticTestNode)
		case "node-page-two":
			w.WriteHeader(410)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","message":"private-fixture-expired","code":410}`)
		default:
			t.Error("unexpected continuation token")
			w.WriteHeader(500)
		}
	}))
	defer k.Close()
	var result struct {
		State string
		Items []struct{ Name, UID string }
	}
	s := &Server{Cluster: &kube.Connection{Base: k.URL}}
	diagnosticDecode(t, diagnosticResponse(t, s, k.Client(), "/api/v1/operations/nodes"), &result)
	if result.State != "partial" || len(result.Items) != 1 || result.Items[0].UID != "node-current" {
		t.Fatalf("unexpected partial observation: %+v", result)
	}
}

func TestDiagnosticCanceledRequestStopsCallerTransport(t *testing.T) {
	started := make(chan struct{})
	upstreamCanceled := make(chan struct{})
	k := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(upstreamCanceled)
	}))
	defer k.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := httptest.NewRequest("GET", "/api/v1/operations/nodes", nil).WithContext(ctx)
	s := &Server{Cluster: &kube.Connection{Base: k.URL}}
	done := make(chan error, 1)
	go func() {
		done <- s.diagnosticNodes(httptest.NewRecorder(), r, k.Client())
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("no Kubernetes request")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation converted to observation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("diagnostics did not cancel")
	}
	select {
	case <-upstreamCanceled:
	case <-time.After(time.Second):
		t.Fatal("Kubernetes request did not cancel")
	}
}

func TestDiagnosticUsageRoundsIndividualPodByteRequests(t *testing.T) {
	p := core.Pod{Spec: core.PodSpec{NodeName: "worker", Containers: []core.Container{{
		Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceEphemeralStorage: resource.MustParse("500m")}},
	}}}}
	total := diagnosticUsage([]core.Pod{p, p})["worker"][core.ResourceEphemeralStorage]
	if total.String() != "2" {
		t.Fatalf("ephemeral-storage requests aggregated to %s; scheduler accounts for one byte per pod", total.String())
	}
}

func TestDiagnosticPagesReleasePodPayloads(t *testing.T) {
	// Two simultaneous pending-pod views, with a long valid name and unrelated
	// environment payload on every page. Only the display fields may survive.
	large := strings.Repeat("PRIVATE", 100000)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index := len(r.URL.Query().Get("continue"))
		next := strings.Repeat("x", index+1)
		if index == 3 {
			next = ""
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"kind":"PodList","apiVersion":"v1","metadata":{"continue":%q},"items":[{"metadata":{"name":"%s-%d","namespace":"lab","uid":"u%d","resourceVersion":"1"},"spec":{"containers":[{"name":"test","env":[{"name":"PRIVATE","value":%q}]}]},"status":{"phase":"Pending"}}]}`, next, strings.Repeat("p", 70), index, index, large)
	}))
	t.Cleanup(upstream.Close)
	for i := 0; i < 2; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			s := &Server{Cluster: &kube.Connection{Base: upstream.URL}}
			w := diagnosticResponse(t, s, upstream.Client(), "/api/v1/operations/pods?namespace=lab")
			if w.Code != 200 || !strings.Contains(w.Body.String(), strings.Repeat("p", 70)+"-3") || w.Body.Len() > 4096 || strings.Contains(w.Body.String(), "PRIVATE") {
				t.Fatalf("unexpected projection: status %d bytes %d", w.Code, w.Body.Len())
			}
		})
	}
}

func TestProjectedInventoryDistinguishesMissingAndEmptyPages(t *testing.T) {
	for _, resource := range []string{"pods", "events"} {
		for _, items := range []string{"", `,"items":null`, `,"items":[]`} {
			t.Run(resource+items, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `{"apiVersion":"v1"%s}`, items)
				}))
				defer server.Close()
				s := &Server{Cluster: &kube.Connection{Base: server.URL}}
				w := diagnosticResponse(t, s, server.Client(), "/api/v1/operations/"+resource+"?namespace=lab")
				var result struct{ State string }
				diagnosticDecode(t, w, &result)
				want := "unavailable"
				if items == `,"items":[]` {
					want = "available"
				}
				if result.State != want {
					t.Fatalf("got %s, want %s", result.State, want)
				}
			})
		}
	}
}
