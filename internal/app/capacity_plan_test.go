package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const capacityPath = "/api/v1/namespaces/lab/operations/capacity/preview"
const capacityAMD = `{"metadata":{"name":"worker-a","uid":"a","resourceVersion":"1","labels":{"kubernetes.io/arch":"amd64"}},"status":{"allocatable":{"cpu":"1500m","memory":"4Gi","pods":"10"},"conditions":[{"type":"Ready","status":"True"}]}}`
const capacityPod = `{"metadata":{"name":"api","uid":"api","namespace":"lab","resourceVersion":"2"},"spec":{"nodeName":"worker.arm","containers":[{"name":"app","resources":{"requests":{"cpu":"1","memory":"256Mi"}}}]}}`

func capacityPlanFixture(t *testing.T, extra func(http.ResponseWriter, *http.Request) bool) (*Server, *http.Client) {
	t.Helper()
	k := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			t.Errorf("unexpected write %s", r.Method)
		}
		if extra != nil && extra(w, r) {
			return
		}
		if r.URL.Query().Get("limit") != "100" {
			t.Errorf("unbounded list %s", r.URL)
		}
		switch r.URL.Path {
		case "/api/v1/nodes":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"NodeList","items":[%s,%s,%s]}`, diagnosticTestNode, capacityAMD, strings.NewReplacer("worker-a", "worker-b", "\"a\"", "\"b\"").Replace(capacityAMD))
		case "/api/v1/pods":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[]}`)
		case "/api/v1/namespaces/lab/resourcequotas":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"ResourceQuotaList","items":[]}`)
		case "/api/v1/namespaces/lab/limitranges":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"LimitRangeList","items":[]}`)
		default:
			t.Errorf("unexpected Kubernetes read %s", r.URL)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(k.Close)
	return &Server{Cluster: &kube.Connection{Base: k.URL}}, k.Client()
}

func capacityResponse(t *testing.T, s *Server, h *http.Client, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	s.registerCapacity(func(pattern string, write bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		if write {
			t.Fatalf("capacity registered mutation %s", pattern)
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(w, r, h); err != nil {
				fail(w, err)
			}
		})
	})
	method := "POST"
	if body == "" {
		method = "GET"
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "reader", role: "viewer"}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestCapacityPlanFragmentationAndSurge(t *testing.T) {
	s, h := capacityPlanFixture(t, nil)
	for _, tc := range []struct {
		cpu                     string
		replicas, surge, placed int
	}{{"2000m", 1, 0, 0}, {"1000m", 2, 0, 2}, {"1000m", 2, 1, 2}} {
		var report client.CapacityReport
		body := fmt.Sprintf(`{"architecture":"amd64","requests":{"cpu":%q,"memory":"64Mi"},"replicas":%d,"surge":%d}`, tc.cpu, tc.replicas, tc.surge)
		diagnosticDecode(t, capacityResponse(t, s, h, capacityPath, body), &report)
		if report.Placed != tc.placed || report.Additional != tc.replicas+tc.surge || len(report.Nodes) != 3 || report.Nodes[2].Placed != 0 || report.Nodes[0].Placed != tc.placed/2 || report.Nodes[1].Placed != tc.placed/2 {
			t.Fatalf("%+v: %+v", tc, report)
		}
		if tc.surge == 1 && report.Outcome != "blocked" {
			t.Errorf("surge not flagged: %+v", report)
		}
	}
}

func TestCapacityPlanIncompleteIndependentSources(t *testing.T) {
	var metrics atomic.Int32
	s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/api/v1/pods":
			if r.URL.Query().Get("continue") == "" {
				fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PodList","metadata":{"continue":"more"},"items":[%s]}`, capacityPod)
				return true
			}
			w.WriteHeader(403)
		case "/apis/metrics.k8s.io/v1beta1/nodes":
			metrics.Add(1)
			w.WriteHeader(404)
		case "/api/v1/namespaces/lab/persistentvolumeclaims/data":
			w.WriteHeader(403)
		default:
			return false
		}
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","message":"private-fixture-denial"}`)
		return true
	})
	for _, enabled := range []bool{false, true} {
		var result client.CapacityReport
		body := fmt.Sprintf(`{"replicas":1,"requests":{"cpu":"1","memory":"1Gi"},"claims":["data"],"metrics":%t}`, enabled)
		w := capacityResponse(t, s, h, capacityPath, body)
		diagnosticDecode(t, w, &result)
		if result.PodsState != "partial" || result.VolumeState != "denied" || result.Outcome != "unknown" || strings.Contains(w.Body.String(), "\"remaining\"") || result.Placed != 0 {
			t.Fatalf("incomplete read looked definitive: %+v", result)
		}
		if !enabled && (metrics.Load() != 0 || result.MetricsState != "disabled") || enabled && (metrics.Load() != 1 || result.MetricsState != "missing") {
			t.Errorf("metrics %d %s", metrics.Load(), result.MetricsState)
		}
	}
}

func TestCapacityPlanScaleUsesLiveTemplateOnce(t *testing.T) {
	s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/apis/apps/v1/namespaces/lab/deployments/api":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"api","namespace":"lab","uid":"current","resourceVersion":"7"},"spec":{"replicas":1,"template":{"spec":{"containers":[{"name":"api","resources":{"requests":{"cpu":"1","memory":"64Mi"}}}],"initContainers":[{"name":"init","resources":{"requests":{"cpu":"2"}}}],"overhead":{"cpu":"50m"},"affinity":{"nodeAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":{"nodeSelectorTerms":[{"matchExpressions":[{"key":"kubernetes.io/arch","operator":"In","values":["arm64"]}]}]}}}}}},"status":{"replicas":1}}`)
		case "/api/v1/pods":
			fmt.Fprintf(w, `{"kind":"PodList","apiVersion":"v1","items":[%s]}`, capacityPod)
		default:
			return false
		}
		return true
	})
	body := `{"target":{"kind":"Deployment","name":"api","uid":"current","resourceVersion":"7"},"replicas":2}`
	var result client.CapacityReport
	diagnosticDecode(t, capacityResponse(t, s, h, capacityPath, body), &result)
	if result.Current != 1 || result.Additional != 1 || result.Placed != 1 || result.Nodes[2].Remaining["cpu"] != "950m" || result.Nodes[2].Requested["cpu"] != "1" || result.Nodes[0].Findings[0].Code != "node-affinity" || result.Requests["cpu"] != "2050m" || result.Outcome != "estimated" {
		t.Fatalf("unexpected scale result %+v", result)
	}
	for _, stale := range []string{strings.Replace(body, "current", "replaced", 1), strings.Replace(body, `"7"`, `"6"`, 1)} {
		if w := capacityResponse(t, s, h, capacityPath, stale); w.Code != 409 {
			t.Errorf("stale target accepted: %d", w.Code)
		}
	}
}

func TestCapacityPlanPlacementConstraints(t *testing.T) {
	cases := []struct{ scenario, options, code string }{
		{"architecture", `"architecture":"arm64"`, "architecture"},
		{"selector", `"selectors":{"pool":"apps"}`, "node-selector"},
		{"cordon", `"architecture":"amd64"`, "cordoned"},
		{"taint", `"architecture":"amd64"`, "taint"},
		{"tolerated", `"architecture":"amd64","tolerations":[{"key":"pool","operator":"Equal","value":"apps","effect":"NoSchedule"}]`, ""},
		{"quota", `"architecture":"amd64"`, "quota"},
		{"topology", `"architecture":"amd64","claims":["data"]`, "volume-topology"},
	}
	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case "/api/v1/nodes":
					spec := "{}"
					switch tc.scenario {
					case "cordon":
						spec = `{"unschedulable":true}`
					case "taint", "tolerated":
						spec = `{"taints":[{"key":"pool","value":"apps","effect":"NoSchedule"}]}`
					}
					fmt.Fprintf(w, `{"kind":"NodeList","apiVersion":"v1","items":[{"spec":%s,%s]}`, spec, capacityAMD[1:])
				case "/api/v1/namespaces/lab/resourcequotas":
					if tc.scenario != "quota" {
						return false
					}
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"ResourceQuotaList","items":[{"metadata":{"namespace":"lab","name":"limit","uid":"quota","resourceVersion":"1"},"spec":{"hard":{"requests.cpu":"1"}},"status":{"hard":{"requests.cpu":"1"},"used":{"requests.cpu":"900m"}}}]}`)
				case "/api/v1/namespaces/lab/persistentvolumeclaims/data":
					fmt.Fprint(w, `{"kind":"PersistentVolumeClaim","apiVersion":"v1","metadata":{"name":"data","namespace":"lab","uid":"claim","resourceVersion":"1"},"spec":{"volumeName":"disk"},"status":{"phase":"Bound"}}`)
				case "/api/v1/persistentvolumes/disk":
					fmt.Fprint(w, `{"kind":"PersistentVolume","apiVersion":"v1","metadata":{"name":"disk","uid":"vol","resourceVersion":"2"},"spec":{"claimRef":{"name":"data","namespace":"lab","uid":"claim"},"nodeAffinity":{"required":{"nodeSelectorTerms":[{"matchExpressions":[{"key":"kubernetes.io/arch","operator":"In","values":["arm64"]}]}]}}},"status":{"phase":"Bound"}}`)
				default:
					return false
				}
				return true
			})
			var result client.CapacityReport
			diagnosticDecode(t, capacityResponse(t, s, h, capacityPath, `{"replicas":1,"requests":{"cpu":"1","memory":"64Mi"},`+tc.options+`}`), &result)
			if tc.code == "" {
				if result.Outcome != "estimated" || result.Placed != 1 {
					t.Fatalf("toleration did not allow placement %+v", result)
				}
				return
			}
			findings := append(result.Findings, result.Nodes[0].Findings...)
			if result.Outcome != "blocked" || result.Placed != 0 || len(findings) == 0 || findings[0].Code != tc.code {
				t.Fatalf("wrong blocker %+v", result)
			}
		})
	}
}

func TestCapacityPlanRestrictedNamespace(t *testing.T) {
	var calls atomic.Int32
	s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		calls.Add(1)
		if r.URL.Path == "/api/v1/pods" || strings.Contains(r.URL.Path, "metrics.k8s.io") {
			t.Error("broadened restricted scope")
		}
		if r.URL.Path == "/api/v1/namespaces/lab/pods" {
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PodList","items":[%s]}`, capacityPod)
			return true
		}
		return false
	})
	s.Mode = "managed"
	s.Managed = &Managed{namespaces: []string{"lab"}}
	body := `{"replicas":2,"metrics":true}`
	if w := capacityResponse(t, s, h, strings.Replace(capacityPath, "lab", "outside", 1), body); w.Code != 403 || calls.Load() != 0 {
		t.Errorf("read outside namespace: %d %d", w.Code, calls.Load())
	}
	w := capacityResponse(t, s, h, capacityPath, body)
	var result client.CapacityReport
	diagnosticDecode(t, w, &result)
	if result.Coverage != "managed-namespaces" || result.PodsState != "available" || result.Outcome != "unknown" || strings.Contains(w.Body.String(), "\"remaining\"") || result.Nodes[2].Requested["cpu"] != "1" {
		t.Fatalf("scoped subtotal %+v", result)
	}
	s.Mode = "proxy-viewer"
	if w := capacityResponse(t, s, h, capacityPath, body); w.Code != 403 {
		t.Errorf("proxy viewer accepted: %d", w.Code)
	}
}

func TestCapacityPlanSnapshotPages(t *testing.T) {
	s, h := capacityPlanFixture(t, nil)
	const path = "/api/v1/operations/capacity?limit=1"
	var first, second client.CapacityReport
	diagnosticDecode(t, capacityResponse(t, s, h, path, ""), &first)
	if first.Next == "" || len(first.Nodes) != 1 || first.Architectures[0].Remaining["cpu"] != "3" {
		t.Fatalf("unexpected first page %+v", first)
	}
	diagnosticDecode(t, capacityResponse(t, s, h, path+"&continue="+first.Next, ""), &second)
	if second.Next == "" || second.Nodes[0].UID == first.Nodes[0].UID {
		t.Fatalf("bad continuation %+v", second)
	}
	if w := capacityResponse(t, s, h, "/api/v1/operations/capacity?limit=2&continue="+first.Next, ""); w.Code != 409 {
		t.Errorf("accepted changed query %d", w.Code)
	}
}

func TestCapacityPlanRejectsInvalidDraftBeforeReads(t *testing.T) {
	s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool { t.Error("unexpected upstream request"); return true })
	for _, body := range []string{`{}`, `{"replicas":-1}`, `{"replicas":1001}`, `{"replicas":2,"requests":{"cpu":"-1"}}`, `{"replicas":1,"claims":["../other"]}`, `{"replicas":1,"apply":true}`, `{"target":{"kind":"Secret","name":"x","uid":"a"}}`} {
		if w := capacityResponse(t, s, h, capacityPath, body); w.Code != 400 {
			t.Errorf("invalid draft %s accepted %d", body, w.Code)
		}
	}
}

func TestCapacityPlanMetricsDoNotReduceRequests(t *testing.T) {
	s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/apis/metrics.k8s.io/v1beta1/nodes" {
			return false
		}
		fmt.Fprintf(w, `{"apiVersion":"metrics.k8s.io/v1beta1","kind":"NodeMetricsList","items":[{"metadata":{"name":"worker-a","uid":"a"},"timestamp":%q,"window":"30s","usage":{"cpu":"1400m","memory":"3Gi"}},{"metadata":{"name":"worker-b","uid":"replaced"},"timestamp":%q,"window":"30s","usage":{"cpu":"1","memory":"1Gi"}}]}`, diagnosticStamp(time.Now()), diagnosticStamp(time.Now()))
		return true
	})
	var report client.CapacityReport
	diagnosticDecode(t, capacityResponse(t, s, h, capacityPath, `{"replicas":1,"requests":{"cpu":"1","memory":"64Mi"},"architecture":"amd64","metrics":true}`), &report)
	if report.MetricsState != "partial" || report.Nodes[0].Usage == nil || report.Nodes[1].Usage != nil || report.Nodes[0].Remaining["cpu"] != "500m" || report.Outcome != "estimated" {
		t.Fatalf("usage mixed into demand or replacement: %+v", report)
	}
}

func TestCapacityPlanFiveHundredPods(t *testing.T) {
	var reads atomic.Int32
	s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/v1/pods" {
			return false
		}
		index := int(reads.Add(1)) - 1
		if index > 4 || r.URL.Query().Get("limit") != "100" {
			t.Error("inventory read was unbounded")
			w.WriteHeader(500)
			return true
		}
		next := ""
		if index < 4 {
			next = fmt.Sprint(index + 1)
		}
		items := make([]string, 100)
		for i := range items {
			name := fmt.Sprintf("api-%d", index*100+i)
			items[i] = strings.ReplaceAll(capacityPod, `"api"`, fmt.Sprintf("%q", name))
		}
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PodList","metadata":{"continue":%q},"items":[%s]}`, next, strings.Join(items, ","))
		return true
	})
	var report client.CapacityReport
	w := capacityResponse(t, s, h, "/api/v1/operations/capacity", "")
	diagnosticDecode(t, w, &report)
	if reads.Load() != 5 || report.Nodes[2].Requested["pods"] != "500" || len(report.Nodes[2].Contributors) != 3 || w.Body.Len() > 512<<10 {
		t.Fatalf("unexpected inventory %d reads, %d bytes, %+v", reads.Load(), w.Body.Len(), report)
	}
	t.Logf("5 pod pages, 1 node list, %d response bytes", w.Body.Len())
}

func TestCapacityPlanCancellation(t *testing.T) {
	s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		t.Error("upstream called after cancellation")
		return true
	})
	for _, expired := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		if expired {
			cancel()
			ctx, cancel = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		} else {
			cancel()
		}
		req := httptest.NewRequestWithContext(ctx, "GET", "/api/v1/operations/capacity", nil)
		w := httptest.NewRecorder()
		err := s.capacityPlan(w, req, h)
		if err != ctx.Err() || w.Body.Len() > 0 {
			t.Errorf("request ignored cancellation: %v", err)
		}
		cancel()
	}
}

func TestCapacityPlanRollingUpdate(t *testing.T) {
	for _, tc := range []struct {
		strategy, input string
		want            int
	}{
		{`{"type":"RollingUpdate","rollingUpdate":{"maxSurge":"25%"}}`, `"rollout":true`, 5},
		{`{"type":"Recreate"}`, `"rollout":true`, 0},
		{`{"type":"RollingUpdate","rollingUpdate":{"maxSurge":3}}`, `"surge":0`, 0},
	} {
		s, h := capacityPlanFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/apis/apps/v1/namespaces/lab/deployments/api" {
				return false
			}
			fmt.Fprintf(w, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"api","namespace":"lab","uid":"current","resourceVersion":"7"},"spec":{"replicas":19,"strategy":%s,"template":{"spec":{"containers":[{"name":"api"}]}}},"status":{"replicas":19}}`, tc.strategy)
			return true
		})
		var result client.CapacityReport
		diagnosticDecode(t, capacityResponse(t, s, h, capacityPath, `{"target":{"kind":"Deployment","name":"api","uid":"current"},`+tc.input+"}"), &result)
		if result.Additional != tc.want {
			t.Errorf("%s: expected %d additional pods, got %d", tc.strategy, tc.want, result.Additional)
		}
	}
}
