package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	auto "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
	"k8s.io/utils/ptr"
)

const adviceFixtureRoot = "/api/v1/namespaces/lab/operations/resource-advice"

type adviceLab struct {
	mu                                          sync.Mutex
	t                                           *testing.T
	handler                                     http.Handler
	d                                           *apps.Deployment
	rs                                          apps.ReplicaSet
	pod                                         core.Pod
	gap                                         bool
	queries                                     atomic.Int32
	patches, dry                                int
	hpa, quota, denied, partial, modified, lost bool
}

func newAdviceLab(t *testing.T) *adviceLab {
	selector := map[string]string{"app": "work"}
	metaFor := func(name, uid string) meta.ObjectMeta {
		return meta.ObjectMeta{Name: name, Namespace: "lab", UID: types.UID(uid), ResourceVersion: "1", CreationTimestamp: meta.NewTime(time.Now().Add(-35 * 24 * time.Hour)), Labels: selector}
	}
	tmpl := core.PodTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: selector}, Spec: core.PodSpec{Containers: []core.Container{
		{Name: "sidecar", Image: "log:1"},
		{Name: "api", Image: "app:1", Env: []core.EnvVar{{Name: "RETAIN", Value: "redaction-sentinel"}},
			Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("500m"), core.ResourceMemory: resource.MustParse("768Mi")}}},
	}}}
	d := &apps.Deployment{
		TypeMeta: meta.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"}, ObjectMeta: metaFor("work", "app-uid"),
		Spec: apps.DeploymentSpec{Replicas: ptr.To(int32(1)), Template: tmpl, Selector: &meta.LabelSelector{MatchLabels: selector},
			Strategy: apps.DeploymentStrategy{Type: apps.RollingUpdateDeploymentStrategyType, RollingUpdate: &apps.RollingUpdateDeployment{MaxSurge: ptr.To(intstr.FromInt(1))}}},
		Status: apps.DeploymentStatus{ObservedGeneration: 1, Replicas: 1, ReadyReplicas: 1, AvailableReplicas: 1, UpdatedReplicas: 1},
	}
	d.Generation = 1
	rs := apps.ReplicaSet{ObjectMeta: metaFor("work-abc", "rs-uid"), Spec: apps.ReplicaSetSpec{Template: tmpl}}
	rs.OwnerReferences = []meta.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: d.Name, UID: d.UID, Controller: ptr.To(true)}}
	pod := core.Pod{ObjectMeta: metaFor("work-abc-0", "pod-current"), Spec: *tmpl.Spec.DeepCopy()}
	pod.Spec.NodeName = "worker-a"
	pod.OwnerReferences = []meta.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: rs.Name, UID: rs.UID, Controller: ptr.To(true)}}
	pod.Status.Phase = core.PodRunning
	for _, c := range pod.Spec.Containers {
		pod.Status.ContainerStatuses = append(pod.Status.ContainerStatuses, core.ContainerStatus{
			Name: c.Name, ImageID: "image-id-" + c.Name, State: core.ContainerState{Running: &core.ContainerStateRunning{StartedAt: pod.CreationTimestamp}},
		})
	}
	f := &adviceLab{t: t, d: d, rs: rs, pod: pod}
	kubeAPI := httptest.NewServer(http.HandlerFunc(f.kube))
	prom := httptest.NewServer(http.HandlerFunc(f.prometheus))
	t.Cleanup(kubeAPI.Close)
	t.Cleanup(prom.Close)
	t.Setenv("CLUSTERDESK_PROMETHEUS_URL", prom.URL)
	t.Setenv("CLUSTERDESK_RESOURCE_ADVICE", "true")
	s := &Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: kubeAPI.URL, Transport: kubeAPI.Client().Transport}}
	mux := http.NewServeMux()
	s.registerResourceAdvice(func(pattern string, write bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		if write != strings.HasPrefix(pattern, "POST ") {
			t.Fatal("incorrect route authorization", pattern)
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, s.Cluster.Client("advice-fixture")); err != nil {
				fail(w, err)
			}
		})
	})
	f.handler = mux
	return f
}

func (f *adviceLab) prometheus(w http.ResponseWriter, r *http.Request) {
	f.queries.Add(1)
	if r.URL.Path != "/api/v1/query_range" || r.Header.Get("Authorization") != "" || r.ParseForm() != nil {
		f.t.Error("unexpected Prometheus request")
		w.WriteHeader(400)
		return
	}
	q := r.Form.Get("query")
	if !strings.Contains(q, `namespace="lab",pod="work-abc-0"`) || !strings.Contains(q, "pod-current") {
		f.t.Errorf("unbound history query %q", q)
	}
	start, _ := strconv.ParseFloat(r.Form.Get("start"), 64)
	end, _ := strconv.ParseFloat(r.Form.Get("end"), 64)
	step, _ := strconv.ParseFloat(r.Form.Get("step"), 64)
	if step != 1800 && step != 7200 || end <= start {
		f.t.Error("unexpected evaluation grid")
		w.WriteHeader(400)
		return
	}
	f.mu.Lock()
	gap := f.gap
	f.mu.Unlock()
	points := [][]any{}
	for at := start; at <= end; at += step {
		if gap && at > end-(end-start)/9 {
			continue
		}
		value := "0"
		switch {
		case strings.Contains(q, "container_cpu_usage_seconds_total"):
			value = "0.2"
		case strings.Contains(q, "container_memory_working_set_bytes"):
			value = "268435456"
			if strings.Contains(q, "max_over_time") && at == end {
				value = "419430400"
			}
		}
		points = append(points, []any{at, value})
	}
	output(w, 200, object{"status": "success", "data": object{"resultType": "matrix", "result": []object{
		{"metric": object{"pod": "work-abc-0", "container": "api", "private": "redaction-sentinel"}, "values": points},
	}}})
}

func (f *adviceLab) kube(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Authorization") != "Bearer advice-fixture" {
		f.t.Error("dropped caller identity")
	}
	switch r.URL.Path {
	case "/api/v1/namespaces/lab":
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":"ns-uid","resourceVersion":"1"},"status":{"phase":"Active"}}`)
	case "/apis/apps/v1/namespaces/lab/deployments":
		output(w, 200, apps.DeploymentList{TypeMeta: meta.TypeMeta{APIVersion: "apps/v1", Kind: "DeploymentList"}, Items: []apps.Deployment{*f.d}})
	case "/apis/apps/v1/namespaces/lab/deployments/work":
		if r.Method == "PATCH" {
			f.patch(w, r)
		} else {
			output(w, 200, f.d)
		}
	case "/apis/apps/v1/namespaces/lab/replicasets":
		output(w, 200, apps.ReplicaSetList{TypeMeta: meta.TypeMeta{APIVersion: "apps/v1", Kind: "ReplicaSetList"}, Items: []apps.ReplicaSet{f.rs}})
	case "/api/v1/namespaces/lab/pods", "/api/v1/pods":
		page := core.PodList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: []core.Pod{f.pod}}
		if f.partial && r.URL.Path == "/api/v1/namespaces/lab/pods" {
			page.Continue = "more"
		}
		output(w, 200, page)
	case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		var a auth.SelfSubjectAccessReview
		if json.NewDecoder(r.Body).Decode(&a) != nil || a.Spec.ResourceAttributes == nil ||
			*a.Spec.ResourceAttributes != (auth.ResourceAttributes{Namespace: "lab", Group: "apps", Version: "v1", Resource: "deployments", Name: "work", Verb: "patch"}) {
			f.t.Errorf("unexpected access review %+v", a.Spec.ResourceAttributes)
		}
		fmt.Fprintf(w, `{"status":{"allowed":%t}}`, !f.denied)
	case "/apis/autoscaling.k8s.io":
		w.WriteHeader(http.StatusNotFound)
	case "/apis/autoscaling/v2":
		fmt.Fprint(w, `{"groupVersion":"autoscaling/v2","resources":[{"name":"horizontalpodautoscalers","kind":"HorizontalPodAutoscaler","namespaced":true,"verbs":["list"]}]}`)
	case hpaPath:
		hpas := []auto.HorizontalPodAutoscaler{}
		if f.hpa {
			hpas = append(hpas, auto.HorizontalPodAutoscaler{
				ObjectMeta: meta.ObjectMeta{Name: "cpu", Namespace: "lab", UID: "hpa", ResourceVersion: "1"},
				Spec:       *horizontalCPU("work", 1, 2, 70),
			})
		}
		output(w, 200, auto.HorizontalPodAutoscalerList{TypeMeta: meta.TypeMeta{APIVersion: "autoscaling/v2", Kind: "HorizontalPodAutoscalerList"}, Items: hpas})
	case "/api/v1/nodes":
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"NodeList","items":[%s]}`, capacityAMD)
	case "/api/v1/namespaces/lab/resourcequotas":
		items := []core.ResourceQuota{}
		if f.quota {
			hard := core.ResourceList{core.ResourceRequestsCPU: resource.MustParse("700m")}
			items = append(items, core.ResourceQuota{
				ObjectMeta: meta.ObjectMeta{Name: "cpu", Namespace: "lab", UID: "quota", ResourceVersion: "1"},
				Spec:       core.ResourceQuotaSpec{Hard: hard},
				Status:     core.ResourceQuotaStatus{Hard: hard, Used: core.ResourceList{core.ResourceRequestsCPU: resource.MustParse("500m")}},
			})
		}
		output(w, 200, core.ResourceQuotaList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "ResourceQuotaList"}, Items: items})
	case "/api/v1/namespaces/lab/limitranges":
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"LimitRangeList","items":[]}`)
	default:
		f.t.Errorf("unexpected Kubernetes request %s %s", r.Method, r.URL)
		w.WriteHeader(500)
	}
}

func (f *adviceLab) patch(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil || !strings.Contains(string(raw), `"resourceVersion":"1"`) || !strings.Contains(string(raw), `"uid":"app-uid"`) ||
		strings.Contains(string(raw), "sidecar") || strings.Contains(string(raw), "redaction-sentinel") {
		f.t.Errorf("unexpected patch: %s", raw)
		w.WriteHeader(400)
		return
	}
	base, _ := json.Marshal(f.d)
	merged, err := strategicpatch.StrategicMergePatch(base, raw, &apps.Deployment{})
	if err != nil {
		f.t.Error(err)
		w.WriteHeader(400)
		return
	}
	var d apps.Deployment
	if err := json.Unmarshal(merged, &d); err != nil {
		f.t.Error(err)
		w.WriteHeader(400)
		return
	}
	d.Generation++
	if r.URL.Query().Get("dryRun") == "All" {
		f.dry++
		if f.modified {
			d.Spec.Template.Spec.Containers[0].Image = "changed-by-admission"
		}
	} else {
		f.patches++
		d.ResourceVersion = "2"
		f.d = &d
		if f.lost {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
	}
	output(w, 200, d)
}

func (f *adviceLab) request(method, url string, body any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(method, url, bytes.NewReader(raw))
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "redaction-sentinel") {
		f.t.Error("A private value reached the advice response.")
	}
	return w
}

func adviceFixtureChange() adviceChangeRequest {
	return adviceChangeRequest{
		Target:       client.CapacityTarget{Kind: "Deployment", Name: "work", UID: "app-uid", ResourceVersion: "1"},
		NamespaceUID: "ns-uid", Window: "7d", Changes: []adviceChange{{Container: "api", CPU: "250m"}}, RequestID: "fixture-request",
	}
}

func TestAdviceReview(t *testing.T) {
	for _, name := range []string{"apply and retry", "lost response", "quota", "HPA", "patch denied", "admission changes", "concurrent edit", "changed intent", "writes disabled"} {
		t.Run(name, func(t *testing.T) {
			f := newAdviceLab(t)
			f.mu.Lock()
			f.quota, f.hpa, f.denied, f.modified, f.lost = name == "quota", name == "HPA", name == "patch denied", name == "admission changes", name == "lost response"
			f.mu.Unlock()
			if name == "writes disabled" {
				t.Setenv("CLUSTERDESK_RESOURCE_ADVICE", "false")
			}
			in := adviceFixtureChange()
			w := f.request(http.MethodPost, adviceFixtureRoot+"/review", in)
			if f.denied || name == "writes disabled" {
				if w.Code != 403 || f.dry != 0 || f.patches != 0 {
					t.Fatalf("expected early denial, got %d %s", w.Code, w.Body)
				}
				return
			}
			if f.modified {
				if w.Code != 409 || f.dry != 1 || f.patches != 0 {
					t.Fatalf("expected rejection of admission change, got %d %s", w.Code, w.Body)
				}
				return
			}
			var report adviceChangeReport
			diagnosticDecode(t, w, &report)
			if f.quota || f.hpa {
				if report.State != "blocked" || report.ReviewID != "" || f.dry != 0 || len(report.Blockers) != 1 {
					t.Fatalf("expected one controller or quota blocker, got %+v", report)
				}
				return
			}
			if report.ReviewID == "" || len(report.Diff) != 1 || report.Diff[0].Admitted != "250m" || f.dry != 1 || f.patches != 0 {
				t.Fatalf("expected admitted requests and a review, got %+v", report)
			}
			switch name {
			case "concurrent edit":
				f.mu.Lock()
				f.d.ResourceVersion = "9"
				f.mu.Unlock()
			case "changed intent":
				// The review binding includes the exact intent; a changed request
				// cannot consume the valid review, even if the browser kept its ID.
				in.Changes[0].CPU = "260m"
			}
			in.ReviewID, in.Confirm = report.ReviewID, report.Confirm
			applied := f.request(http.MethodPost, adviceFixtureRoot+"/apply", in)
			if name == "concurrent edit" || name == "changed intent" {
				if applied.Code != 409 || f.patches != 0 {
					t.Fatalf("changed intent or revision accepted: %d %s", applied.Code, applied.Body)
				}
				return
			}
			var observed adviceChangeReport
			diagnosticDecode(t, applied, &observed)
			if observed.State != "pending" || observed.Target.ResourceVersion != "2" || f.patches != 1 ||
				adviceQuantity(f.d.Spec.Template.Spec.Containers[1].Resources.Requests, core.ResourceMemory) != "768Mi" ||
				f.d.Spec.Template.Spec.Containers[0].Name != "sidecar" || len(f.d.Spec.Template.Spec.Containers[1].Env) != 1 {
				t.Fatalf("unexpected rollout or patch %+v %+v", observed, f.d.Spec.Template.Spec.Containers)
			}
			diagnosticDecode(t, f.request(http.MethodPost, adviceFixtureRoot+"/apply", in), &observed)
			if f.patches != 1 {
				t.Fatal("retry dispatched another patch")
			}
		})
	}
}

func TestAdviceHistory(t *testing.T) {
	f := newAdviceLab(t)
	for _, scenario := range []struct {
		window       string
		gap, partial bool
		state        string
	}{
		{"7d", false, false, "partial"}, // sidecar has no samples
		{"30d", false, false, "partial"},
		{"7d", true, false, "partial"},
		{"7d", false, true, "partial"},
	} {
		f.mu.Lock()
		f.gap, f.partial = scenario.gap, scenario.partial
		f.mu.Unlock()
		var report resourceAdviceReport
		query := "?uid=app-uid&window=" + scenario.window
		if scenario.window == "7d" {
			query += "&name=work"
		}
		w := f.request(http.MethodGet, adviceFixtureRoot+query, nil)
		diagnosticDecode(t, w, &report)
		c := report.Containers[1]
		if report.State != scenario.state || report.CanReview == (scenario.gap || scenario.partial) ||
			c.CPU.Request != "500m" || (c.Memory.Proposed == "400Mi") == (scenario.gap || scenario.partial) {
			t.Fatalf("unexpected %s history %+v", scenario.window, report)
		}
	}
	if f.queries.Load() != 15 {
		t.Fatalf("expected bounded per-metric queries and no partial-inventory queries, got %d", f.queries.Load())
	}
	w := f.request(http.MethodGet, adviceFixtureRoot+"?name=work&uid=another", nil)
	if w.Code != 409 || f.queries.Load() != 15 {
		t.Fatalf("stale workload reached history: %d", w.Code)
	}
}

func TestAdviceReplicaSetQuota(t *testing.T) {
	d := newAdviceLab(t).d
	const key = "count/replicasets.apps"
	hard := core.ResourceList{key: resource.MustParse("3")}
	q := core.ResourceQuota{Spec: core.ResourceQuotaSpec{Hard: hard}, Status: core.ResourceQuotaStatus{Hard: hard, Used: hard.DeepCopy()}}
	for _, surge := range []int{0, 2} {
		if !strings.Contains(adviceQuota(q, d, d, surge), key) {
			t.Fatal("a saturated ReplicaSet quota must block a new revision")
		}
	}
	q.Status.Used[key] = resource.MustParse("2")
	if adviceQuota(q, d, d, 3) != "" {
		t.Fatal("multiple surge pods still need only one new ReplicaSet")
	}
}
