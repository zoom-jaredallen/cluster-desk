package app

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

type promotionFixture struct {
	engine    *promotionEngine
	t         *testing.T
	server    *Server
	git       *proposalFixture
	upstream  *httptest.Server
	mux       *http.ServeMux
	dbPath    string
	images    map[string]map[string]string
	mu        sync.Mutex
	deps      map[string]*apps.Deployment
	nodes     map[string]core.Node
	drop      bool
	failNext  bool
	writes    int
	deny      string
	configRV  string
	wrongArch bool
}

func newPromotionFixture(t *testing.T) *promotionFixture {
	t.Helper()
	t.Setenv("CLUSTERDESK_PROMOTIONS", "true")
	t.Setenv("CLUSTERDESK_FLEET_FILE", "")
	f := &promotionFixture{t: t, images: map[string]map[string]string{}, deps: map[string]*apps.Deployment{},
		nodes: map[string]core.Node{}, configRV: "1", dbPath: filepath.Join(t.TempDir(), "promotion.db")}
	payloads := map[string]string{}
	var pins []string
	for _, version := range []string{"new", "previous"} {
		var descriptors []string
		children := map[string]string{}
		for _, arch := range []string{"amd64", "arm64"} {
			config := fmt.Sprintf(`{"architecture":%q,"os":"linux","version":%q}`, arch, version)
			configID := registryHash(config)
			payloads["blobs/"+configID] = config
			manifest := fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q,"size":%d}}`, ociImage, configID, len(config))
			child := registryHash(manifest)
			children[arch] = child
			payloads["manifests/"+child] = manifest
			descriptors = append(descriptors, fmt.Sprintf(`{"mediaType":%q,"size":%d,"digest":%q,"platform":{"os":"linux","architecture":%q}}`, ociImage, len(manifest), child, arch))
		}
		index := fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"manifests":[%s]}`, ociIndex, strings.Join(descriptors, ","))
		pin := registryHash(index)
		pins = append(pins, pin)
		payloads["manifests/"+pin] = index
		f.images[pin] = children
	}
	registry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		doc := payloads[strings.TrimPrefix(r.URL.Path, "/v2/team/notes/")]
		if doc == "" || r.Method != http.MethodGet {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = fmt.Fprint(w, doc)
	}))
	t.Cleanup(registry.Close)
	host := strings.TrimPrefix(registry.URL, "https://")
	for i, ns := range []string{"staging", "production"} {
		arch := []string{"amd64", "arm64"}[i]
		name := "notes"
		f.deps[ns] = &apps.Deployment{
			ObjectMeta: meta.ObjectMeta{Name: name, Namespace: ns, UID: types.UID("uid-" + ns), ResourceVersion: "1", Generation: 1},
			Spec: apps.DeploymentSpec{Replicas: new(int32(1)),
				Selector: &meta.LabelSelector{MatchLabels: map[string]string{"app": name}},
				Strategy: apps.DeploymentStrategy{Type: apps.RollingUpdateDeploymentStrategyType,
					RollingUpdate: &apps.RollingUpdateDeployment{MaxSurge: new(intstr.FromInt32(1)), MaxUnavailable: new(intstr.FromInt32(0))}},
				Template: core.PodTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: map[string]string{"app": name}},
					Spec: core.PodSpec{NodeSelector: map[string]string{core.LabelOSStable: "linux", core.LabelArchStable: arch},
						Containers: []core.Container{
							{Name: "main", Image: host + "/team/notes@" + pins[i], Env: []core.EnvVar{
								{Name: "LOCAL", ValueFrom: &core.EnvVarSource{ConfigMapKeyRef: &core.ConfigMapKeySelector{
									LocalObjectReference: core.LocalObjectReference{Name: "environment"}, Key: "local"}}},
							}},
							{Name: "sidecar", Image: "example.org/sidecar:1"},
						},
					},
				},
			},
		}
		setPromotionReady(f.deps[ns])
		f.nodes[arch] = core.Node{ObjectMeta: meta.ObjectMeta{Name: arch, UID: types.UID("node-" + arch), ResourceVersion: "1",
			Labels: map[string]string{core.LabelArchStable: arch, core.LabelOSStable: "linux"}},
			Status: core.NodeStatus{NodeInfo: core.NodeSystemInfo{OperatingSystem: "linux", Architecture: arch},
				Conditions:  []core.NodeCondition{{Type: core.NodeReady, Status: core.ConditionTrue}},
				Allocatable: core.ResourceList{core.ResourceCPU: resource.MustParse("4"), core.ResourceMemory: resource.MustParse("8Gi"), core.ResourcePods: resource.MustParse("50")}}}
	}
	f.upstream = httptest.NewServer(http.HandlerFunc(f.kubernetes))
	t.Cleanup(f.upstream.Close)
	dir := t.TempDir()
	profile := fmt.Sprintf(`[{"id":"lab","host":%q,"repositories":["team"],"namespaces":["staging","production"],"caFile":"ca"}]`, host)
	for name, value := range map[string][]byte{"profiles.json": []byte(profile), "ca": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: registry.Certificate().Raw})} {
		if err := os.WriteFile(filepath.Join(dir, name), value, 0600); err != nil {
			t.Fatal(err)
		}
	}
	f.server = &Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: f.upstream.URL}, ImageRegistryDir: dir}
	f.restart()
	t.Cleanup(func() {
		if err := f.server.Desk.Close(); err != nil {
			t.Error(err)
		}
	})
	return f
}

func (f *promotionFixture) restart() {
	f.t.Helper()
	if f.server.Desk != nil {
		if err := f.server.Desk.Close(); err != nil {
			f.t.Fatal(err)
		}
	}
	db, err := state.Open(f.dbPath)
	if err != nil {
		f.t.Fatal(err)
	}
	f.server.Desk = &Desk{db: db, path: f.dbPath}
	f.mux = http.NewServeMux()
	e := newPromotionEngine(f.server)
	f.engine = e
	if f.git != nil {
		e.updates.gitConfig = func() (client.GitConnection, gitvm.Git) {
			return client.GitConnection{Configured: true}, f.git.q.git
		}
	}
	e.registerRoutes(func(pattern string, _ bool, action func(http.ResponseWriter, *http.Request, *http.Client) error) {
		f.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := action(w, r, f.upstream.Client()); err != nil {
				fail(w, err)
			}
		})
	})
}

func (f *promotionFixture) run(method, path string, in promotionInput, role string, code int) *httptest.ResponseRecorder {
	f.t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		f.t.Fatal(err)
	}
	r := httptest.NewRequest(method, "/api/v1/namespaces/"+path, bytes.NewReader(body))
	if role != "" {
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"test-operator", role}))
	}
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	w.Header().Set("X-Request-ID", "fixture-audit-id")
	f.mux.ServeHTTP(w, r)
	if w.Code != code {
		f.t.Fatalf("%s %s status %d, want %d: %s", method, path, w.Code, code, w.Body)
	}
	return w
}

func (f *promotionFixture) report(method, path string, in promotionInput, code int) promotionReport {
	f.t.Helper()
	var out promotionReport
	w := f.run(method, path, in, "", code)
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *promotionFixture) selection() promotionInput {
	return promotionInput{SourceID: "local", SourceNamespace: "staging", SourceName: "notes", SourceUID: "uid-staging",
		SourceContainer: "main", DestinationID: "local", Name: "notes", UID: "uid-production", Container: "main"}
}

func setPromotionReady(d *apps.Deployment) {
	d.Status = apps.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
}

func (f *promotionFixture) kubernetes(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	out := func(v any) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			f.t.Error(err)
		}
	}
	fail := func(code int, reason meta.StatusReason) {
		w.WriteHeader(code)
		out(meta.Status{Status: "Failure", Code: int32(code), Reason: reason})
	}
	if f.git != nil && (strings.HasPrefix(r.URL.Path, "/apis/autoscaling/") ||
		strings.HasPrefix(r.URL.Path, "/apis/kustomize.toolkit.fluxcd.io/v1/") ||
		strings.HasPrefix(r.URL.Path, "/apis/source.toolkit.fluxcd.io/")) {
		copy := r.Clone(r.Context())
		copy.URL.Path = strings.ReplaceAll(copy.URL.Path, "/namespaces/production/", "/namespaces/lab/")
		res, err := f.git.kubernetes(copy)
		if err != nil {
			f.t.Error(err)
			fail(500, meta.StatusReasonInternalError)
			return
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			f.t.Error(err)
			fail(500, meta.StatusReasonInternalError)
			return
		}
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write(bytes.ReplaceAll(body, []byte("lab_notes_apps_Deployment"), []byte("production_notes_apps_Deployment")))
		return
	}
	path := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch r.URL.Path {
	case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		var ask struct {
			Spec struct {
				ResourceAttributes struct{ Resource, Verb string }
			}
		}
		_ = json.NewDecoder(r.Body).Decode(&ask)
		a := ask.Spec.ResourceAttributes
		out(map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview",
			"status": map[string]any{"allowed": f.deny != a.Verb+"/"+a.Resource}})
		return
	case "/apis/kustomize.toolkit.fluxcd.io":
		fail(404, meta.StatusReasonNotFound)
		return
	case "/api/v1/pods":
		out(core.PodList{Items: []core.Pod{f.pod("staging"), f.pod("production")}})
		return
	case "/api/v1/nodes":
		out(core.NodeList{TypeMeta: meta.TypeMeta{Kind: "NodeList", APIVersion: "v1"}, ListMeta: meta.ListMeta{ResourceVersion: "42"},
			Items: []core.Node{f.nodes["amd64"], f.nodes["arm64"]}})
		return
	}
	if len(path) == 4 && path[2] == "nodes" {
		out(f.nodes[path[3]])
		return
	}
	if len(path) == 4 && path[2] == "namespaces" {
		ns := path[3]
		out(core.Namespace{ObjectMeta: meta.ObjectMeta{Name: ns, UID: types.UID("ns-" + ns), ResourceVersion: "1"},
			Status: core.NamespaceStatus{Phase: core.NamespaceActive}})
		return
	}
	if len(path) >= 5 && path[2] == "namespaces" && f.deps[path[3]] != nil {
		ns := path[3]
		m := meta.ObjectMeta{Namespace: ns, ResourceVersion: "1", UID: types.UID("aux-" + ns)}
		switch path[4] {
		case "serviceaccounts":
			m.Name = "default"
			out(core.ServiceAccount{ObjectMeta: m})
			return
		case "configmaps":
			m.Name, m.ResourceVersion = "environment", f.configRV
			out(core.ConfigMap{ObjectMeta: m, Data: map[string]string{"local": "fixture-sentinel-secret-value"}})
			return
		case "secrets":
			if ns == "staging" {
				f.t.Error("source export read a Secret instead of projecting its slot")
				fail(403, meta.StatusReasonForbidden)
				return
			}
			m.Name = path[5]
			out(core.Secret{ObjectMeta: m, Type: core.SecretTypeOpaque, Data: map[string][]byte{"destination-key": []byte("destination-sentinel-secret-value")}})
			return
		case "resourcequotas":
			out(core.ResourceQuotaList{Items: []core.ResourceQuota{}})
			return
		case "limitranges":
			out(core.LimitRangeList{Items: []core.LimitRange{}})
			return
		case "services":
			out(core.ServiceList{Items: []core.Service{}})
			return
		case "pods":
			out(core.PodList{Items: []core.Pod{f.pod(ns)}})
			return
		}
	}
	if len(path) >= 6 && path[3] == "namespaces" && f.deps[path[4]] != nil {
		dep := f.deps[path[4]]
		switch path[5] {
		case "replicasets":
			out(apps.ReplicaSetList{Items: []apps.ReplicaSet{f.rs(dep)}})
			return
		case "deployments":
			if r.Method == http.MethodGet {
				out(dep)
				return
			}
			if r.Method == http.MethodPatch {
				var patch []imagePatchField
				if json.NewDecoder(r.Body).Decode(&patch) != nil || len(patch) != 5 ||
					patch[0].Path != "/metadata/uid" || patch[0].Value != string(dep.UID) ||
					patch[1].Path != "/metadata/resourceVersion" || patch[1].Value != dep.ResourceVersion ||
					patch[2].Path != "/spec/template/spec/containers/0/name" || patch[2].Value != dep.Spec.Template.Spec.Containers[0].Name ||
					patch[3].Path != "/spec/template/spec/containers/0/image" || patch[3].Value != dep.Spec.Template.Spec.Containers[0].Image ||
					patch[4].Path != "/spec/template/spec/containers/0/image" || patch[4].Op != "replace" {
					fail(409, meta.StatusReasonConflict)
					return
				}
				next := dep.DeepCopy()
				next.Spec.Template.Spec.Containers[0].Image = patch[4].Value
				next.Generation++
				next.ResourceVersion = strconv.FormatInt(next.Generation, 10)
				setPromotionReady(next)
				if r.URL.Query().Get("dryRun") == "" {
					if f.failNext {
						f.failNext = false
						next.Status.Conditions = []apps.DeploymentCondition{{Type: apps.DeploymentProgressing, Status: core.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
					}
					next.ManagedFields = []meta.ManagedFieldsEntry{{Manager: r.URL.Query().Get("fieldManager"), Operation: meta.ManagedFieldsOperationUpdate,
						APIVersion: "apps/v1", FieldsType: "FieldsV1", FieldsV1: meta.NewFieldsV1(`{"f:spec":{"f:template":{"f:spec":{"f:containers":{"k:{\"name\":\"main\"}":{"f:image":{}}}}}}}`)}}
					f.deps[dep.Namespace], f.writes = next, f.writes+1
					if f.drop {
						fail(503, meta.StatusReasonServiceUnavailable)
						return
					}
				}
				out(next)
				return
			}
		}
	}
	f.t.Errorf("unexpected Kubernetes request %s %s", r.Method, r.URL)
	fail(404, meta.StatusReasonNotFound)
}

func (f *promotionFixture) rs(d *apps.Deployment) apps.ReplicaSet {
	return apps.ReplicaSet{ObjectMeta: meta.ObjectMeta{Name: "notes-rs", Namespace: d.Namespace, UID: types.UID("rs-" + d.Namespace), ResourceVersion: "1",
		Labels: d.Spec.Template.Labels, OwnerReferences: []meta.OwnerReference{*meta.NewControllerRef(d, apps.SchemeGroupVersion.WithKind("Deployment"))}},
		Spec: apps.ReplicaSetSpec{Template: d.Spec.Template}}
}

func (f *promotionFixture) pod(ns string) core.Pod {
	dep := f.deps[ns]
	rs := f.rs(dep)
	p := dep.Spec.Template.Spec.DeepCopy()
	arch := p.NodeSelector[core.LabelArchStable]
	p.NodeName = arch
	ref, _ := parseUpdateImage(p.Containers[0].Image)
	runtimeArch := arch
	if f.wrongArch && ns == "production" {
		runtimeArch = "amd64"
	}
	imageID := f.images[ref.digest][runtimeArch]
	return core.Pod{ObjectMeta: meta.ObjectMeta{Name: "notes-pod", Namespace: ns, UID: types.UID("pod-" + ns), ResourceVersion: "1",
		Labels: dep.Spec.Template.Labels, OwnerReferences: []meta.OwnerReference{*meta.NewControllerRef(&rs, apps.SchemeGroupVersion.WithKind("ReplicaSet"))}},
		Spec: *p, Status: core.PodStatus{Phase: core.PodRunning, Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}},
			ContainerStatuses: []core.ContainerStatus{{Name: "main", Ready: true, ImageID: p.Containers[0].Image + "@" + imageID}}}}
}

func TestPromotionRecovery(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.selection()
	old := f.deps["production"].DeepCopy()
	source := f.deps["staging"].DeepCopy()
	review := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "reviewed" || review.Source == nil || !slices.Contains(review.Source.Platforms, "amd64") ||
		review.PlatformDigest != f.images[review.Source.IndexDigest]["arm64"] {
		t.Fatalf("missing cross-platform review: %+v", review)
	}
	in.RequestID, in.ReviewID, in.Confirmation = "receipt-one", review.ReviewID, review.Confirmation
	f.drop, f.failNext = true, true
	applied := f.report(http.MethodPost, "production/promotions/apply", in, 200)
	if applied.RequestID != in.RequestID || applied.Phase != "failed" || !applied.CanReverse || f.writes != 1 {
		t.Fatalf("lost acknowledgement was not reconciled: %+v (writes %d)", applied, f.writes)
	}
	f.restart()
	f.deps["staging"].UID = "source-replaced"
	receipt := f.report(http.MethodGet, "production/promotions/operations/receipt-one", promotionInput{}, 200)
	if receipt.Phase != "failed" || !receipt.CanReverse || f.writes != 1 {
		t.Fatalf("failed rollout was not recoverable after restart and source loss: %+v", receipt)
	}
	again := f.report(http.MethodPost, "production/promotions/apply", in, 200)
	if again.RequestID != in.RequestID || f.writes != 1 {
		t.Fatalf("duplicate submission: %+v (writes %d)", again, f.writes)
	}
	reverse := promotionInput{DestinationID: in.DestinationID, Name: in.Name, UID: in.UID, Container: in.Container, ReverseOf: in.RequestID}
	review = f.report(http.MethodPost, "production/promotions/review", reverse, 200)
	if review.Phase != "reviewed" || review.ProposedImage != old.Spec.Template.Spec.Containers[0].Image {
		t.Fatalf("previous destination image not separately reviewable: %+v", review)
	}
	f.drop = false
	reverse.RequestID, reverse.ReviewID, reverse.Confirmation = "receipt-reverse", review.ReviewID, review.Confirmation
	out := f.report(http.MethodPost, "production/promotions/apply", reverse, 200)
	if out.Phase != "verified" || f.writes != 2 || sgDigest(old.Spec) != sgDigest(f.deps["production"].Spec) ||
		sgDigest(source.Spec) != sgDigest(f.deps["staging"].Spec) {
		t.Fatalf("reverse did not preserve exact source and destination specs: %+v", out)
	}
	f.restart()
	historic := f.report(http.MethodGet, "production/promotions/operations/receipt-one", promotionInput{}, 200)
	if historic.Phase != "failed" || historic.CanReverse ||
		!slices.Contains(historic.Checks, "A separate recovery receipt verified reversal: receipt-reverse.") {
		t.Fatalf("recovered receipt lost its original outcome or reversal reference: %+v", historic)
	}
}

func TestPromotionStaleScopeAndDeniedBindings(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.selection()
	review := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "reviewed" {
		t.Fatalf("review unavailable: %+v", review)
	}
	send := in
	send.RequestID, send.ReviewID, send.Confirmation = "stale", review.ReviewID, review.Confirmation
	for _, changed := range []struct {
		name    string
		change  func()
		restore func()
	}{
		{"namespace binding revision", func() { f.configRV = "2" }, func() { f.configRV = "1" }},
		{"source revision", func() { f.deps["staging"].ResourceVersion = "2" }, func() { f.deps["staging"].ResourceVersion = "1" }},
		{"target revision", func() { f.deps["production"].ResourceVersion = "2" }, func() { f.deps["production"].ResourceVersion = "1" }},
		{"target replacement", func() { f.deps["production"].UID = "another" }, func() { f.deps["production"].UID = "uid-production" }},
	} {
		t.Run(changed.name, func(t *testing.T) {
			changed.change()
			defer changed.restore()
			f.report(http.MethodPost, "production/promotions/apply", send, 409)
			if f.writes != 0 {
				t.Fatalf("stale evidence allowed %d writes", f.writes)
			}
		})
	}
	f.deny = "get/configmaps"
	review = f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "blocked" || !slices.ContainsFunc(review.Blockers, func(s string) bool { return strings.Contains(s, "denied") }) {
		t.Fatalf("denied namespace dependency was not a blocker: %+v", review)
	}
	f.deny = "patch/deployments"
	review = f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "blocked" || !slices.ContainsFunc(review.Blockers, func(s string) bool { return strings.Contains(s, "denied") }) {
		t.Fatalf("denied Deployment writer was not a blocker: %+v", review)
	}
	f.server.Mode = "managed"
	f.server.Managed = &Managed{namespaces: []string{"production"}}
	f.run(http.MethodPost, "production/promotions/apply", send, "viewer", 403)
	f.run(http.MethodPost, "production/promotions/review", in, "viewer", 403)
	f.run(http.MethodPost, "staging/promotions/review", in, "administrator", 403)
}

func TestPromotionDescriptorExportAndRunningPlatform(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.selection()
	out := f.run(http.MethodPost, "staging/promotions/export", promotionInput{
		SourceID: in.SourceID, SourceNamespace: in.SourceNamespace, SourceName: in.SourceName, SourceUID: in.SourceUID,
		SourceContainer: in.SourceContainer, DestinationID: in.DestinationID,
	}, "", 200)
	if strings.Contains(out.Body.String(), "fixture-sentinel-secret-value") || strings.Contains(out.Body.String(), "environment") {
		t.Fatalf("destination bindings leaked into descriptor: %s", out.Body)
	}
	var d promotionDescriptor
	if err := json.Unmarshal(out.Body.Bytes(), &d); err != nil || d.IndexDigest == "" || d.Proof == "" || len(d.Platforms) != 2 {
		t.Fatalf("invalid portable descriptor: %v %+v", err, d)
	}
	f.wrongArch = true
	review := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "reviewed" || slices.ContainsFunc(review.Checks, func(s string) bool { return strings.Contains(s, "previous destination image was verified") }) {
		t.Fatalf("wrong-platform destination digest was marked known good: %+v", review)
	}
	in.RequestID, in.ReviewID, in.Confirmation = "wrong-platform", review.ReviewID, review.Confirmation
	applied := f.report(http.MethodPost, "production/promotions/apply", in, 200)
	if applied.Phase != "failed" || applied.CanReverse || !strings.Contains(applied.Message, "node platform") {
		t.Fatalf("wrong running platform incorrectly verified: %+v", applied)
	}
}

func TestPromotionSingleWriterForGeneration(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.selection()
	first := f.report(http.MethodPost, "production/promotions/review", in, 200)
	second := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if first.Phase != "reviewed" || second.Phase != "reviewed" || first.ReviewID == second.ReviewID {
		t.Fatal("expected two independent reviews for the same target generation")
	}
	in.RequestID, in.ReviewID, in.Confirmation = "first", first.ReviewID, first.Confirmation
	applied := f.report(http.MethodPost, "production/promotions/apply", in, 200)
	if applied.Phase != "verified" || f.writes != 1 {
		t.Fatalf("initial write not verified: %+v", applied)
	}
	in.RequestID, in.ReviewID, in.Confirmation = "second", second.ReviewID, second.Confirmation
	f.run(http.MethodPost, "production/promotions/apply", in, "", 409)
	if f.writes != 1 {
		t.Fatalf("multiple writes (%d) escaped the target revision guard", f.writes)
	}
	reverse := promotionInput{DestinationID: in.DestinationID, Name: in.Name, UID: in.UID, Container: in.Container, ReverseOf: "first"}
	review := f.report(http.MethodPost, "production/promotions/review", reverse, 200)
	if review.Phase != "reviewed" {
		t.Fatalf("verified operation cannot be reversed: %+v", review)
	}
	reverse.RequestID, reverse.ReviewID, reverse.Confirmation = "first-reversed", review.ReviewID, review.Confirmation
	restored := f.report(http.MethodPost, "production/promotions/apply", reverse, 200)
	f.restart()
	historic := f.report(http.MethodGet, "production/promotions/operations/first", promotionInput{}, 200)
	if restored.Phase != "verified" || historic.Phase != "verified" || historic.CanReverse ||
		!slices.Contains(historic.Checks, "A separate recovery receipt verified reversal: first-reversed.") {
		t.Fatalf("historical verification was lost after reversal: %+v", historic)
	}
}

func TestPromotionFluxDeliveryAndRecovery(t *testing.T) {
	f := newPromotionFixture(t)
	t.Setenv("CLUSTERDESK_GIT_WORKLOAD_DIRECTORY", "apps")
	f.git = newProposalFixture(t)
	f.git.old = f.deps["production"].Spec.Template.Spec.Containers[0].Image
	f.git.next = f.deps["staging"].Spec.Template.Spec.Containers[0].Image
	f.git.document = strings.NewReplacer("namespace: lab", "namespace: production", "name: web", "name: main").Replace(proposalYAML(f.git.old))
	f.deps["production"].Labels = map[string]string{"kustomize.toolkit.fluxcd.io/name": "apps", "kustomize.toolkit.fluxcd.io/namespace": "flux"}
	f.restart()
	in := f.selection()
	review := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "reviewed" || review.Owner != "flux" {
		t.Fatalf("expected Flux review: %+v", review)
	}
	in.RequestID, in.ReviewID, in.Confirmation = "git-receipt", review.ReviewID, review.Confirmation
	f.git.losePR = true
	f.git.reviewDecision = "REVIEW_REQUIRED"
	out := f.report(http.MethodPost, "production/promotions/apply", in, 200)
	if out.Phase != "waiting-for-git" || out.ProposalURL == "" || f.git.pulls != 1 || f.writes != 0 || out.CanReverse ||
		!slices.Contains(out.Checks, "GitHub approval: review required.") {
		t.Fatalf("an unmerged draft must remain pending after lost acknowledgement: %+v", out)
	}
	f.restart()
	f.deps["staging"].UID = "source-inactive"
	out = f.report(http.MethodPost, "production/promotions/apply", in, 200)
	if out.Phase != "waiting-for-git" || out.ProposalURL == "" || f.git.pulls != 1 || f.writes != 0 {
		t.Fatalf("receipt replay duplicated the pull request or wrote to Kubernetes: %+v", out)
	}
	for _, decision := range []struct{ observed, expected string }{
		{"CHANGES_REQUESTED", "changes requested"},
		{"APPROVED", "approved"},
		{"UNRECOGNIZED_ENUM", "unavailable"},
	} {
		f.git.reviewDecision = decision.observed
		out = f.report(http.MethodGet, "production/promotions/operations/git-receipt", promotionInput{}, 200)
		if out.Phase != "waiting-for-git" || !slices.Contains(out.Checks, "GitHub approval: "+decision.expected+".") {
			t.Fatalf("approval and delivery were conflated for %s: %+v", decision.observed, out)
		}
	}
	f.git.pr, f.git.reviewDecision = "MERGED", nil
	out = f.report(http.MethodGet, "production/promotions/operations/git-receipt", promotionInput{}, 200)
	if out.Phase != "waiting-for-git" || !slices.Contains(out.Checks, "GitHub pull request: merged.") ||
		!slices.Contains(out.Checks, "GitHub approval: unavailable.") {
		t.Fatalf("merge was reported as reconciliation: %+v", out)
	}
	f.git.head, f.git.applied, f.git.document = f.git.merge, f.git.merge, f.git.patch
	target := f.deps["production"]
	target.Spec.Template.Spec.Containers[0].Image = f.git.next
	target.Generation, target.ResourceVersion = 2, "2"
	setPromotionReady(target)
	out = f.report(http.MethodGet, "production/promotions/operations/git-receipt", promotionInput{}, 200)
	if out.Phase != "verified" || !out.CanReverse || f.writes != 0 || !slices.Contains(out.Checks, "Flux reconciliation: applied.") {
		t.Fatalf("merge and live Flux revision were not verified independently: %+v", out)
	}
	reverse := promotionInput{DestinationID: in.DestinationID, Name: in.Name, UID: in.UID, Container: in.Container, ReverseOf: in.RequestID}
	out = f.report(http.MethodPost, "production/promotions/review", reverse, 200)
	if out.Phase != "reviewed" || out.Owner != "flux" || out.ProposedImage != f.git.old || f.git.pulls != 1 {
		t.Fatalf("a separate owner-reviewed Git reversal was unavailable: %+v", out)
	}
}

func TestPromotionRequiredBindingsStayDestinationLocal(t *testing.T) {
	f := newPromotionFixture(t)
	in := f.selection()
	setBindings := func(dep *apps.Deployment, reference, key string) {
		pod := &dep.Spec.Template.Spec
		pod.Containers[0].Env = append(pod.Containers[0].Env, core.EnvVar{Name: "PRIVATE_ENV_SLOT", ValueFrom: &core.EnvVarSource{
			SecretKeyRef: &core.SecretKeySelector{LocalObjectReference: core.LocalObjectReference{Name: reference}, Key: key},
		}})
		pod.Containers[0].VolumeMounts = []core.VolumeMount{{Name: "private-volume-slot", MountPath: "/app/connection"}}
		pod.Volumes = []core.Volume{{Name: "private-volume-slot", VolumeSource: core.VolumeSource{
			Secret: &core.SecretVolumeSource{SecretName: reference, Items: []core.KeyToPath{{Key: key, Path: "credentials"}}},
		}}}
	}
	setBindings(f.deps["staging"], "source-do-not-disclose", "source-key")
	exported := f.run(http.MethodPost, "staging/promotions/export", promotionInput{SourceID: in.SourceID, SourceNamespace: in.SourceNamespace,
		SourceName: in.SourceName, SourceUID: in.SourceUID, SourceContainer: in.SourceContainer, DestinationID: in.DestinationID}, "", 200)
	var d promotionDescriptor
	if err := json.Unmarshal(exported.Body.Bytes(), &d); err != nil || len(d.RequiredBindings) != 3 {
		t.Fatalf("expected logical config and Secret slots: %v %+v", err, d)
	}
	for _, text := range []string{"source-do-not-disclose", "source-key", "PRIVATE_ENV_SLOT", "/app/connection", "sentinel", "environment"} {
		if strings.Contains(exported.Body.String(), text) {
			t.Fatalf("descriptor leaked a binding value or reference: %q", text)
		}
	}
	review := f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "blocked" || len(review.Blockers) != 2 ||
		!slices.ContainsFunc(review.Blockers, func(s string) bool { return strings.Contains(s, "Secret environment variable") }) ||
		!slices.ContainsFunc(review.Blockers, func(s string) bool { return strings.Contains(s, "Secret mount") }) {
		t.Fatalf("missing destination slots did not block review: %+v", review)
	}
	setBindings(f.deps["production"], "destination-credential", "destination-key")
	original := f.deps["production"].Spec.DeepCopy()
	review = f.report(http.MethodPost, "production/promotions/review", in, 200)
	if review.Phase != "reviewed" {
		t.Fatalf("different local binding at the same logical slots was rejected: %+v", review)
	}
	in.RequestID, in.ReviewID, in.Confirmation = "local-bindings", review.ReviewID, review.Confirmation
	applied := f.run(http.MethodPost, "production/promotions/apply", in, "", 200)
	var receipt promotionReport
	_ = json.Unmarshal(applied.Body.Bytes(), &receipt)
	original.Template.Spec.Containers[0].Image = f.deps["staging"].Spec.Template.Spec.Containers[0].Image
	if receipt.Phase != "verified" || sgDigest(original) != sgDigest(f.deps["production"].Spec.DeepCopy()) ||
		strings.Contains(applied.Body.String(), "destination-sentinel-secret-value") || strings.Contains(applied.Body.String(), "destination-credential") {
		t.Fatalf("promotion displaced or revealed destination bindings: %+v", receipt)
	}
}
