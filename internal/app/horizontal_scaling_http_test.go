package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	auto "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const hpaPath = "/apis/autoscaling/v2/namespaces/lab/horizontalpodautoscalers"
const hpaRoot = "/api/v1/namespaces/lab/autoscalers"

type horizontalLab struct {
	t                               *testing.T
	mu                              sync.Mutex
	server                          *Server
	handler                         http.Handler
	e                               horizontalScalingEvidence
	deny, failed                    string
	metricsAge                      time.Duration
	dry, writes                     int
	lost, mutate, compete, takeover bool
}

func newHorizontalLab(t *testing.T, existing bool) *horizontalLab {
	t.Helper()
	e, h, _ := horizontalFixture()
	one := int32(1)
	e.deployment.Spec.Replicas = &one
	e.deployment.Status.Replicas = one
	labels := map[string]string{"app": "web"}
	e.deployment.Spec.Selector = &meta.LabelSelector{MatchLabels: labels}
	e.deployment.Spec.Template.Labels = labels
	e.pods.items[0].Labels = labels
	e.pods.items[0].CreationTimestamp = meta.NewTime(time.Now().Add(-2 * time.Hour))
	e.deployment.TypeMeta = meta.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"}
	if existing {
		h.Annotations = map[string]string{"retain": "private-fixture"}
		h.Status.CurrentReplicas, h.Status.DesiredReplicas = 4, 8
		now := meta.Now()
		h.Status.LastScaleTime = &now
		h.Status.Conditions = []auto.HorizontalPodAutoscalerCondition{{Type: auto.ScalingLimited, Status: core.ConditionTrue, Reason: "TooManyReplicas", Message: "private-fixture", LastTransitionTime: now}}
		cpu := int32(160)
		h.Status.CurrentMetrics = []auto.MetricStatus{{Type: auto.ResourceMetricSourceType, Resource: &auto.ResourceMetricStatus{Name: core.ResourceCPU, Current: auto.MetricValueStatus{AverageUtilization: &cpu}}}}
		e.policies.items = append(e.policies.items, h)
	}
	f := &horizontalLab{e: e, t: t}
	upstream := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(upstream.Close)
	f.server = &Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	mux := http.NewServeMux()
	f.server.registerHorizontalScaling(func(pattern string, write bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		if write != strings.HasPrefix(pattern, "POST ") {
			t.Fatal("incorrect write registration", pattern)
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(w, r, upstream.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	f.handler = mux
	return f
}

func (f *horizontalLab) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	path := r.URL.Path
	if f.failed == path {
		w.WriteHeader(403)
		fmt.Fprint(w, `{"message":"private-fixture"}`)
		return
	}
	switch path {
	case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		var review auth.SelfSubjectAccessReview
		if err := json.NewDecoder(r.Body).Decode(&review); err != nil {
			f.t.Error(err)
			w.WriteHeader(400)
			return
		}
		a := review.Spec.ResourceAttributes
		if a == nil || a.Group != "autoscaling" || a.Resource != "horizontalpodautoscalers" || a.Version != "v2" || a.Namespace != "lab" ||
			!slices.Contains([]string{"create", "patch", "delete"}, a.Verb) || (a.Verb == "create") != (a.Name == "") {
			f.t.Errorf("unexpected access check %+v", a)
			w.WriteHeader(400)
			return
		}
		fmt.Fprintf(w, `{"status":{"allowed":%t}}`, f.deny != a.Verb)
		return
	case "/apis/autoscaling/v2":
		if f.deny == "discovery" {
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, `{"groupVersion":"autoscaling/v2","resources":[{"name":"horizontalpodautoscalers","kind":"HorizontalPodAutoscaler","namespaced":true,"verbs":["list","create","patch","delete"]}]}`)
		return
	case hpaPath, hpaPath + "/web-cpu":
		if r.Method != http.MethodGet {
			f.change(w, r)
			return
		}
		if r.URL.Query().Get("limit") != "100" {
			f.t.Error("unbounded policy read")
		}
		output(w, 200, auto.HorizontalPodAutoscalerList{TypeMeta: meta.TypeMeta{APIVersion: "autoscaling/v2", Kind: "HorizontalPodAutoscalerList"}, Items: f.e.policies.items})
		return
	}
	if r.Method != "GET" {
		f.t.Errorf("unexpected mutation %s %s", r.Method, path)
		w.WriteHeader(500)
		return
	}
	switch path {
	case "/apis/apps/v1/namespaces/lab/deployments/web":
		output(w, 200, f.e.deployment)
	case "/api/v1/namespaces/lab/pods":
		if r.URL.Query().Get("labelSelector") != "app=web" {
			f.t.Error("unscoped pods")
		}
		output(w, 200, core.PodList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: f.e.pods.items})
	case "/apis/metrics.k8s.io/v1beta1/namespaces/lab/pods":
		if f.takeover && f.dry == 2 {
			f.e.deployment.Labels = map[string]string{fluxLabel + "name": "source"}
			f.e.deployment.ResourceVersion = "2"
		}
		if r.URL.Query().Get("labelSelector") != "app=web" {
			f.t.Error("unscoped metrics")
		}
		fmt.Fprintf(w, `{"apiVersion":"metrics.k8s.io/v1beta1","kind":"PodMetricsList","items":[{"metadata":{"namespace":"lab","name":"web-1"},"window":"15s","timestamp":%q,"containers":[{"name":"app","usage":{"cpu":"65m"}}]}]}`, diagnosticStamp(time.Now().Add(-f.metricsAge)))
	case "/api/v1/namespaces/lab/events":
		if r.URL.Query().Get("fieldSelector") != "involvedObject.uid=policy" {
			f.t.Error("unexpected event selector")
		}
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"EventList","items":[{"metadata":{"name":"scale","namespace":"lab","uid":"event","resourceVersion":"1"},"involvedObject":{"name":"web-cpu","kind":"HorizontalPodAutoscaler","namespace":"lab","uid":"policy"},"reason":"SuccessfulRescale","message":"private-fixture","count":2},{"metadata":{"name":"wrong","namespace":"lab","uid":"foreign","resourceVersion":"2"},"involvedObject":{"name":"web-cpu","kind":"HorizontalPodAutoscaler","namespace":"lab","uid":"another"},"reason":"FailedRescale"}]}`)
	case "/apis/kustomize.toolkit.fluxcd.io/v1/namespaces/flux/kustomizations/settings":
		fmt.Fprint(w, `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"name":"settings","namespace":"flux","uid":"k","resourceVersion":"1","generation":1},"spec":{"path":"./settings","sourceRef":{"kind":"GitRepository","name":"repo"}},"status":{"inventory":{"entries":[{"id":"lab_web-cpu_autoscaling_HorizontalPodAutoscaler"},{"id":"lab_web_apps_Deployment"}]}}}`)
	case "/apis/source.toolkit.fluxcd.io/v1/namespaces/flux/gitrepositories/repo":
		fmt.Fprint(w, `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"GitRepository","metadata":{"name":"repo","namespace":"flux","uid":"r","resourceVersion":"1","generation":1},"spec":{"url":"https://github.com/example/lab.git","ref":{"branch":"main"}}}`)
	case "/api/v1/nodes":
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"NodeList","items":[%s]}`, strings.Replace(capacityAMD, "1500m", "500m", 1))
	case "/api/v1/pods":
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[]}`)
	case "/api/v1/namespaces/lab/resourcequotas":
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"ResourceQuotaList","items":[]}`)
	case "/api/v1/namespaces/lab/limitranges":
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"LimitRangeList","items":[]}`)
	default:
		f.t.Errorf("unexpected read %s", r.URL)
		w.WriteHeader(500)
	}
}

func (f *horizontalLab) change(w http.ResponseWriter, r *http.Request) {
	dry := r.URL.Query().Get("dryRun") == "All"
	var saved auto.HorizontalPodAutoscaler
	switch r.Method {
	case "POST":
		if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
			f.t.Error(err)
			w.WriteHeader(400)
			return
		}
		if saved.Name != "web" || saved.Spec.ScaleTargetRef.Name != "web" || saved.Annotations[horizontalMarker] == "" {
			f.t.Errorf("bad create %+v", saved)
		}
		saved.UID, saved.ResourceVersion = "created", "8"
	case "PATCH":
		var ops []struct {
			Op, Path string
			Value    any
		}
		if err := json.NewDecoder(r.Body).Decode(&ops); err != nil || len(ops) != 6 {
			f.t.Error("bad patch", err)
			w.WriteHeader(400)
			return
		}
		if ops[0].Op != "test" || ops[0].Path != "/metadata/uid" || ops[0].Value != "policy" || ops[1].Op != "test" || ops[1].Path != "/metadata/resourceVersion" || ops[1].Value != "7" ||
			ops[2].Path != "/spec/minReplicas" || ops[3].Path != "/spec/maxReplicas" || ops[4].Path != "/spec/metrics/0/resource/target/averageUtilization" || ops[5].Path != "/metadata/annotations/clusterdesk.local~1autoscaler-request" {
			f.t.Errorf("unsafe patch %+v", ops)
		}
		saved = *f.e.policies.items[0].DeepCopy()
		saved.Annotations[horizontalMarker] = ops[5].Value.(string)
		saved.Spec = *horizontalCPU("web", int32(ops[2].Value.(float64)), int32(ops[3].Value.(float64)), int32(ops[4].Value.(float64)))
		saved.ResourceVersion = "8"
	case "DELETE":
		var opts meta.DeleteOptions
		if err := json.NewDecoder(r.Body).Decode(&opts); err != nil || opts.Preconditions == nil || opts.Preconditions.UID == nil || *opts.Preconditions.UID != "policy" || opts.Preconditions.ResourceVersion == nil || *opts.Preconditions.ResourceVersion != "7" || opts.PropagationPolicy == nil || *opts.PropagationPolicy != meta.DeletePropagationOrphan {
			f.t.Error("missing deletion preconditions", err)
			w.WriteHeader(400)
			return
		}
		dry = slices.Contains(opts.DryRun, meta.DryRunAll)
	default:
		f.t.Error("unexpected autoscaler method")
		w.WriteHeader(500)
		return
	}
	saved.TypeMeta = meta.TypeMeta{APIVersion: "autoscaling/v2", Kind: "HorizontalPodAutoscaler"}
	if dry {
		f.dry++
		if f.deny == "admission" {
			w.WriteHeader(422)
			fmt.Fprint(w, `{"message":"private-fixture"}`)
			return
		}
		if f.mutate {
			saved.Spec.MaxReplicas++
		}
		if f.compete && f.dry == 2 {
			_, other, _ := horizontalFixture()
			other.Name, other.UID = "competing", "other"
			f.e.policies.items = append(f.e.policies.items, other)
		}
	} else {
		f.writes++
		f.e.policies.items = []auto.HorizontalPodAutoscaler{}
		if r.Method != "DELETE" {
			f.e.policies.items = append(f.e.policies.items, saved)
		}
		if f.lost {
			w.WriteHeader(504)
			fmt.Fprint(w, `{"message":"private-fixture"}`)
			return
		}
	}
	if r.Method == "DELETE" {
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
		return
	}
	output(w, 200, saved)
}

func (f *horizontalLab) call(actor, step string, in horizontalChange, code int) horizontalReport {
	f.t.Helper()
	method, path := "POST", hpaRoot+"/"+step
	if step == "read" {
		method, path = "GET", hpaRoot+"?deployment=web"
	}
	b, err := json.Marshal(in)
	if err != nil {
		f.t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req = req.WithContext(context.WithValue(req.Context(), principalKey{}, principal{actor: actor, role: "administrator"}))
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	if w.Code != code || strings.Contains(w.Body.String(), "private-fixture") {
		f.t.Fatalf("%s expected %d, got %d %s", step, code, w.Code, w.Body)
	}
	var out horizontalReport
	if code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			f.t.Fatal(err)
		}
		if out.Target.UID != "deployment" || out.Policies == nil || out.Warnings == nil || out.Actions == nil || out.ObservedAt == "" {
			f.t.Fatalf("incomplete report %+v", out)
		}
	}
	return out
}

func horizontalInput(action string) horizontalChange {
	e, h, id := horizontalFixture()
	in := horizontalChange{Target: e.target, Action: action}
	if action != "create" {
		in.Policy = &id
	}
	if action != "remove" {
		cpu := int32(70)
		if action == "edit" {
			cpu = 80
		}
		in.MinReplicas, in.MaxReplicas, in.TargetCPU = h.Spec.MinReplicas, &h.Spec.MaxReplicas, &cpu
	}
	return in
}

func TestHorizontalScalingHTTPStatus(t *testing.T) {
	f := newHorizontalLab(t, true)
	read := func() horizontalReport { return f.call("admin", "read", horizontalChange{}, 200) }
	out := read()
	p := out.Policies[0]
	if !slices.Contains(out.Actions, "edit") || !slices.Contains(out.Actions, "remove") || out.EstimatedReplicas == nil || *out.EstimatedReplicas != 6 || out.MetricsState != "available" ||
		p.MaxReplicas != 8 || p.MinReplicas != 2 || p.TargetCPU == nil || *p.TargetCPU != 70 || p.CurrentCPU == nil || *p.CurrentCPU != 160 || p.DesiredReplicas != 8 || p.CurrentReplicas != 4 ||
		len(p.Conditions) != 1 || !strings.Contains(p.Conditions[0], "ScalingLimited True · TooManyReplicas") || p.LastScaleTime == "" ||
		len(p.Events) != 1 || !strings.Contains(p.Events[0], "SuccessfulRescale") {
		t.Fatalf("missing controller evidence %+v", out)
	}
	f.failed = "/api/v1/nodes"
	if out := read(); out.EstimatedReplicas != nil || !strings.Contains(strings.Join(out.Warnings, " "), "incomplete") {
		t.Fatal(out)
	}
	f.failed = "/api/v1/namespaces/lab/events"
	f.metricsAge = time.Hour
	if out := read(); out.EventsState != "denied" || out.MetricsState != "stale" || out.Policies[0].CurrentCPU != nil || !slices.Equal(out.Actions, []string{"remove"}) {
		t.Fatal(out)
	}
	f.metricsAge = 0
	f.e.policies.items[0].Spec.Metrics = append(f.e.policies.items[0].Spec.Metrics, auto.MetricSpec{Type: auto.ExternalMetricSourceType})
	if out := read(); len(out.Actions) != 0 || len(out.Policies[0].Metrics) != 2 {
		t.Fatal(out)
	}
	_, second, _ := horizontalFixture()
	second.Name, second.UID = "second", "second"
	f.e.policies.items = append(f.e.policies.items, second)
	if out := read(); len(out.Actions) != 0 || len(out.Policies) != 2 {
		t.Fatal(out)
	}
}

func TestHorizontalScalingHTTPReviewAndRecover(t *testing.T) {
	for _, action := range []string{"create", "edit", "remove"} {
		t.Run(action, func(t *testing.T) {
			f := newHorizontalLab(t, action != "create")
			f.lost = true
			if action == "remove" {
				f.failed = "/apis/metrics.k8s.io/v1beta1/namespaces/lab/pods"
			}
			in := horizontalInput(action)
			review := f.call("admin", "review", in, 200)
			if f.writes != 0 || f.dry != 1 || review.ReviewToken == "" || action != "remove" && (review.EstimatedReplicas == nil || *review.EstimatedReplicas != 6) {
				t.Fatal("preview failed", review)
			}
			in.ReviewToken = review.ReviewToken
			f.call("other", "apply", in, 409)
			if action != "remove" {
				changed := in
				n := int32(7)
				changed.MaxReplicas = &n
				f.call("admin", "apply", changed, 409)
			}
			for range 2 {
				out := f.call("admin", "apply", in, 200)
				if f.writes != 1 || f.dry != 2 || out.ReviewToken != "" || out.Replicas != 1 {
					t.Fatalf("replayed or wrong count %+v", out)
				}
				if action != "create" && (out.Previous == nil || *out.Previous.TargetCPU != 70) {
					t.Fatalf("prior policy lost %+v", out)
				}
				switch action {
				case "create":
					if len(out.Policies) != 1 || out.Policies[0].MaxReplicas != 8 {
						t.Fatal(out)
					}
				case "edit":
					if *out.Policies[0].TargetCPU != 80 || f.e.policies.items[0].Annotations["retain"] != "private-fixture" {
						t.Fatal(out)
					}
				case "remove":
					if len(out.Policies) != 0 {
						t.Fatal(out)
					}
				}
			}
			if action == "create" {
				f.e.policies.items = []auto.HorizontalPodAutoscaler{}
				f.call("admin", "apply", in, 409)
				if f.writes != 1 {
					t.Fatal("recreated removed policy")
				}
			}
		})
	}
}

func TestHorizontalScalingHTTPPreconditions(t *testing.T) {
	for _, test := range []struct {
		name   string
		code   int
		change func(*horizontalLab)
	}{
		{"external Deployment", 409, func(f *horizontalLab) { f.e.deployment.Labels = map[string]string{fluxLabel + "name": "flux"} }},
		{"Deployment replaced", 409, func(f *horizontalLab) { f.e.deployment.UID = "new" }},
		{"new owner", 409, func(f *horizontalLab) {
			f.e.policies.items[0].OwnerReferences = []meta.OwnerReference{{Kind: "ScaleObject"}}
		}},
		{"policy replaced", 409, func(f *horizontalLab) { f.e.policies.items[0].UID = "new" }},
		{"concurrent patch", 409, func(f *horizontalLab) { f.e.policies.items[0].ResourceVersion = "9" }},
		{"competing after dry run", 409, func(f *horizontalLab) { f.compete = true }},
		{"takeover during metrics", 409, func(f *horizontalLab) { f.takeover = true }},
		{"mutating admission", 409, func(f *horizontalLab) { f.mutate = true }},
		{"reject admission", 422, func(f *horizontalLab) { f.deny = "admission" }},
		{"revoked permission", 403, func(f *horizontalLab) { f.deny = "patch" }},
		{"forbidden inventory", 403, func(f *horizontalLab) { f.failed = hpaPath }},
		{"missing api", 409, func(f *horizontalLab) { f.deny = "discovery" }},
		{"stale metrics", 409, func(f *horizontalLab) { f.metricsAge = time.Hour }},
		{"denied metrics", 403, func(f *horizontalLab) { f.failed = "/apis/metrics.k8s.io/v1beta1/namespaces/lab/pods" }},
		{"missing request", 409, func(f *horizontalLab) { f.e.pods.items[0].Spec.Containers[0].Resources.Requests = nil }},
		{"missing sidecar sample", 409, func(f *horizontalLab) {
			p := &f.e.pods.items[0]
			c := p.Spec.Containers[0]
			c.Name = "sidecar"
			p.Spec.Containers = append(p.Spec.Containers, c)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newHorizontalLab(t, true)
			in := horizontalInput("edit")
			in.ReviewToken = f.call("admin", "review", in, 200).ReviewToken
			test.change(f)
			f.call("admin", "apply", in, test.code)
			if f.writes != 0 {
				t.Fatal("unsafe mutation")
			}
		})
	}
}

func TestHorizontalScalingHTTPFluxPolicy(t *testing.T) {
	f := newHorizontalLab(t, true)
	policy := &f.e.policies.items[0]
	policy.Labels = map[string]string{fluxLabel + "namespace": "flux", fluxLabel + "name": "settings"}
	out := f.call("admin", "read", horizontalChange{}, 200)
	if len(out.Actions) > 0 || out.SourceURL != "https://github.com/example/lab/tree/main/settings" {
		t.Fatalf("expected a read-only link to the owning Flux source: %+v", out)
	}
	f.e.deployment.Labels = policy.Labels
	policy.Labels = map[string]string{fluxLabel + "namespace": "flux", fluxLabel + "name": "unavailable"}
	f.failed = "/apis/kustomize.toolkit.fluxcd.io/v1/namespaces/flux/kustomizations/unavailable"
	out = f.call("admin", "read", horizontalChange{}, 200)
	if out.SourceURL != "" {
		t.Fatal("linked to a different Deployment source when the autoscaler source could not be verified")
	}
	f.call("admin", "review", horizontalInput("remove"), 409)
	if f.writes+f.dry > 0 {
		t.Fatal("reached admission for a managed policy")
	}
}

func TestHorizontalScalingHTTPPermissions(t *testing.T) {
	for action, verb := range map[string]string{"create": "create", "edit": "patch", "remove": "delete"} {
		t.Run(action, func(t *testing.T) {
			f := newHorizontalLab(t, action != "create")
			f.deny = verb
			in := horizontalInput(action)
			report := f.call("admin", "read", horizontalChange{}, 200)
			if slices.Contains(report.Actions, action) {
				t.Fatalf("denied action exposed: %v", report.Actions)
			}
			f.call("admin", "review", in, 403)
			if f.writes+f.dry > 0 {
				t.Fatal("denied operation reached admission")
			}
			f.deny = ""
			in.ReviewToken = f.call("admin", "review", in, 200).ReviewToken
			f.call("admin", "apply", in, 200)
			if f.writes != 1 || f.dry != 2 {
				t.Fatalf("unexpected dispatch count, dry %d live %d", f.dry, f.writes)
			}
		})
	}
}

func TestHorizontalScalingTicketSingleDispatch(t *testing.T) {
	reviews := horizontalReviews{entries: map[string]horizontalTicket{
		"stale": {binding: "review", expires: time.Now().Add(-time.Minute)},
	}}
	if _, err := reviews.lookup("stale", "review", true); err == nil {
		t.Fatal("expired ticket accepted")
	}
	if err := reviews.issue("active", "review", nil); err != nil {
		t.Fatal(err)
	}
	accepted := make(chan bool, 2)
	for range 2 {
		go func() { _, err := reviews.lookup("active", "review", true); accepted <- err == nil }()
	}
	if <-accepted == <-accepted {
		t.Fatal("expected one live dispatch across concurrent submissions")
	}
}
