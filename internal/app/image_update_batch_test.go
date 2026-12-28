package app

import (
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

const imageUpdateTestPath = "/api/v1/namespaces/lab/image-updates"

type updateFixture struct {
	deniedGetName string
	afterDryRun   func(string)
	engine        *imageUpdateEngine
	proposal      *proposalFixture
	dropPatch     bool

	t                                             *testing.T
	server                                        Server
	upstream                                      *httptest.Server
	mux                                           *http.ServeMux
	mu                                            sync.Mutex
	deps                                          map[string]*apps.Deployment
	registryHost, oldDoc, newDoc                  string
	registryCode, manifestReads, writes           int
	failName, deniedName, rewriteName, rejectName string
}

type updateResult struct {
	Phase, ReviewId, Confirmation, RequestId, Recovery, Message string
	Items                                                       []struct {
		State, Reason, CandidateTag, CandidateDigest, CandidateImage, RecoveryDigest, RetryAt, PreviousImage string
		Admitted                                                                                             bool
		Blockers                                                                                             []string
		RequiredPlatforms                                                                                    []string
	}
}

func newUpdateFixture(t *testing.T, names ...string) *updateFixture {
	t.Helper()
	t.Setenv("CLUSTERDESK_IMAGE_UPDATES", "true")
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	f := &updateFixture{t: t, deps: map[string]*apps.Deployment{}}
	manifest := func(child string, arches ...string) string {
		descriptors := []string{}
		for _, arch := range arches {
			descriptors = append(descriptors, fmt.Sprintf(`{"mediaType":%q,"size":1,"digest":%q,"platform":{"os":"linux","architecture":%q}}`, ociImage, registryHash(child+arch), arch))
		}
		return fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"manifests":[%s]}`, ociIndex, strings.Join(descriptors, ","))
	}
	f.oldDoc = manifest("old", "amd64", "arm64")
	f.newDoc = manifest("new", "amd64", "arm64")
	registry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-read-only" {
			t.Error("Unexpected registry credentials or method")
		}
		if f.registryCode != 0 {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(f.registryCode)
			return
		}
		switch r.URL.Path {
		case "/v2/team/notes/tags/list":
			fmt.Fprint(w, `{"name":"team/notes","tags":["1.7.10","1.7.9","1.7.99-rc.1","1.8.0","latest"]}`)
		case "/v2/team/notes/manifests/1.7.10", "/v2/team/notes/manifests/" + registryHash(f.newDoc):
			f.manifestReads++
			fmt.Fprint(w, f.newDoc)
		case "/v2/team/notes/manifests/1.7.9", "/v2/team/notes/manifests/" + registryHash(f.oldDoc):
			fmt.Fprint(w, f.oldDoc)
		default:
			t.Errorf("Unexpected registry request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(registry.Close)
	f.registryHost = strings.TrimPrefix(registry.URL, "https://")
	for _, name := range names {
		dep := &apps.Deployment{
			ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "lab", UID: types.UID("uid-" + name), ResourceVersion: "1", Generation: 1},
			Spec: apps.DeploymentSpec{Replicas: new(int32(1)), Selector: &meta.LabelSelector{MatchLabels: map[string]string{"app": name}},
				Template: core.PodTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: map[string]string{"app": name}}, Spec: core.PodSpec{
					Containers: []core.Container{{Name: "main", Image: f.registryHost + "/team/notes:1.7.9@" + registryHash(f.oldDoc)}, {Name: "sidecar", Image: "example.org/sidecar:1"}},
				}},
			},
		}
		f.deps[name] = dep
	}
	f.upstream = httptest.NewServer(http.HandlerFunc(f.kubernetes))
	t.Cleanup(f.upstream.Close)
	dir := t.TempDir()
	for file, content := range map[string][]byte{
		"profiles.json": fmt.Appendf(nil, `[{"id":"lab","host":%q,"namespaces":["lab"],"repositories":["team"],"caFile":"ca","tokenFile":"token"}]`, f.registryHost),
		"ca":            pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: registry.Certificate().Raw}), "token": []byte("test-read-only"),
	} {
		if err := os.WriteFile(filepath.Join(dir, file), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	f.server = Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: f.upstream.URL}, ImageRegistryDir: dir, Desk: &Desk{db: db, path: path}}
	f.register()
	return f
}

func (f *updateFixture) register() {
	f.mux = http.NewServeMux()
	f.engine = newImageUpdateEngine(&f.server)
	if f.proposal != nil {
		f.engine.gitConfig = func() (client.GitConnection, gitvm.Git) {
			return client.GitConnection{Configured: true}, f.proposal.q.git
		}
	}
	f.engine.registerRoutes(func(pattern string, _ bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		f.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, f.upstream.Client()); err != nil {
				fail(w, err)
			}
		})
	})
}

func (f *updateFixture) kubernetes(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if f.proposal != nil && r.URL.Path != "/api/v1/namespaces/lab" && r.URL.Path != "/api/v1/nodes" {
		reply, err := f.proposal.kubernetes(r)
		if err != nil {
			f.t.Error(err)
			w.WriteHeader(500)
			return
		}
		defer reply.Body.Close()
		w.WriteHeader(reply.StatusCode)
		_, _ = io.Copy(w, reply.Body)
		return
	}
	out := func(v any) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			f.t.Error(err)
		}
	}
	switch r.URL.Path {
	case "/api/v1/namespaces/lab":
		out(core.Namespace{ObjectMeta: meta.ObjectMeta{Name: "lab", UID: "ns-uid", ResourceVersion: "1"}, Status: core.NamespaceStatus{Phase: core.NamespaceActive}})
	case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		var req struct {
			Spec struct{ ResourceAttributes struct{ Name, Verb string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			f.t.Error(err)
		}
		attr := req.Spec.ResourceAttributes
		denied := f.deniedName != "" && attr.Name == f.deniedName && attr.Verb == "patch" ||
			f.deniedGetName != "" && attr.Name == f.deniedGetName && attr.Verb == "get"
		out(map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview", "status": map[string]any{"allowed": !denied}})
	case "/api/v1/nodes":
		nodes := []core.Node{}
		for _, arch := range []string{"amd64", "arm64"} {
			nodes = append(nodes, core.Node{ObjectMeta: meta.ObjectMeta{Name: arch, UID: types.UID(arch), ResourceVersion: "1", Labels: map[string]string{core.LabelOSStable: "linux", core.LabelArchStable: arch}}, Status: core.NodeStatus{NodeInfo: core.NodeSystemInfo{OperatingSystem: "linux", Architecture: arch}}})
		}
		out(core.NodeList{TypeMeta: meta.TypeMeta{Kind: "NodeList", APIVersion: "v1"}, ListMeta: meta.ListMeta{ResourceVersion: "1"}, Items: nodes})
	case "/apis/apps/v1/namespaces/lab/deployments":
		items := []apps.Deployment{}
		for _, dep := range f.deps {
			items = append(items, *dep)
		}
		out(apps.DeploymentList{TypeMeta: meta.TypeMeta{Kind: "DeploymentList", APIVersion: "apps/v1"}, ListMeta: meta.ListMeta{ResourceVersion: "1"}, Items: items})
	case "/apis/kustomize.toolkit.fluxcd.io", "/apis/helm.toolkit.fluxcd.io":
		w.WriteHeader(404)
		out(meta.Status{Status: "Failure", Code: 404, Reason: meta.StatusReasonNotFound})
	case "/apis/apps/v1/namespaces/lab/replicasets":
		items := []apps.ReplicaSet{}
		for _, dep := range f.deps {
			items = append(items, apps.ReplicaSet{ObjectMeta: meta.ObjectMeta{Name: dep.Name + "-rs", Namespace: "lab", UID: types.UID("rs-" + dep.Name), ResourceVersion: "1", OwnerReferences: []meta.OwnerReference{*meta.NewControllerRef(dep, apps.SchemeGroupVersion.WithKind("Deployment"))}}, Spec: apps.ReplicaSetSpec{Template: dep.Spec.Template}})
		}
		out(apps.ReplicaSetList{Items: items})
	case "/api/v1/namespaces/lab/pods":
		items := []core.Pod{}
		for _, dep := range f.deps {
			rs := &apps.ReplicaSet{ObjectMeta: meta.ObjectMeta{Name: dep.Name + "-rs", UID: types.UID("rs-" + dep.Name)}}
			items = append(items, core.Pod{ObjectMeta: meta.ObjectMeta{Name: dep.Name + "-pod", Namespace: "lab", UID: types.UID("pod-" + dep.Name), ResourceVersion: "1", Labels: dep.Spec.Template.Labels, OwnerReferences: []meta.OwnerReference{*meta.NewControllerRef(rs, apps.SchemeGroupVersion.WithKind("ReplicaSet"))}},
				Spec: dep.Spec.Template.Spec, Status: core.PodStatus{Phase: core.PodRunning, Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}, ContainerStatuses: []core.ContainerStatus{{Name: "main", Ready: true, ImageID: dep.Spec.Template.Spec.Containers[0].Image}}}})
		}
		if sel := r.URL.Query().Get("labelSelector"); sel != "" {
			items = filterUpdateFixturePods(items, sel)
		}
		out(core.PodList{Items: items})
	case "/api/v1/namespaces/lab/services":
		out(core.ServiceList{Items: []core.Service{}})
	default:
		name := strings.TrimPrefix(r.URL.Path, "/apis/apps/v1/namespaces/lab/deployments/")
		dep := f.deps[name]
		if dep == nil {
			f.t.Errorf("Unexpected upstream %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		if r.Method == "GET" {
			out(dep)
			return
		}
		if r.Method != "PATCH" {
			f.t.Errorf("Unexpected upstream method %s", r.Method)
			w.WriteHeader(500)
			return
		}
		var fields []struct{ Op, Path, Value string }
		if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
			f.t.Error(err)
			w.WriteHeader(400)
			return
		}
		next := dep.DeepCopy()
		for _, field := range fields {
			switch field.Op + " " + field.Path {
			case "test /metadata/uid":
				if field.Value != string(dep.UID) {
					f.t.Error("unguarded UID")
				}
			case "test /metadata/resourceVersion":
				if field.Value != dep.ResourceVersion {
					f.t.Error("unguarded revision")
				}
			case "test /spec/template/spec/containers/0/name":
				if field.Value != "main" {
					f.t.Error("wrong container")
				}
			case "test /spec/template/spec/containers/0/image":
				if field.Value != dep.Spec.Template.Spec.Containers[0].Image {
					f.t.Error("wrong previous image")
				}
			case "replace /spec/template/spec/containers/0/image":
				next.Spec.Template.Spec.Containers[0].Image = field.Value
			default:
				f.t.Errorf("Unexpected patch operation %+v", field)
			}
		}
		dry := r.URL.Query().Get("dryRun") != ""
		if !dry && f.rejectName == name {
			w.WriteHeader(403)
			out(meta.Status{Status: "Failure", Code: 403, Reason: meta.StatusReasonForbidden})
			return
		}
		if f.rewriteName == name {
			next.Spec.Template.Spec.Containers[0].Image = "example.org/mutated:bad"
		}
		if !dry {
			next.Generation++
			next.ResourceVersion = fmt.Sprint(next.Generation)
			next.Status = apps.DeploymentStatus{ObservedGeneration: next.Generation, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
			if name == f.failName {
				next.Status.ReadyReplicas = 0
				next.Status.Conditions = []apps.DeploymentCondition{{Type: apps.DeploymentProgressing, Status: core.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
			}
			fieldManager := r.URL.Query().Get("fieldManager")
			if fieldManager != "" {
				next.ManagedFields = []meta.ManagedFieldsEntry{{
					Manager: fieldManager, Operation: meta.ManagedFieldsOperationUpdate, APIVersion: "apps/v1", FieldsType: "FieldsV1",
					FieldsV1: meta.NewFieldsV1(`{"f:spec":{"f:template":{"f:spec":{"f:containers":{"k:{\"name\":\"main\"}":{"f:image":{}}}}}}}`),
				}}
			}
			f.deps[name] = next
			f.writes++
			if f.dropPatch {
				f.dropPatch = false
				connection, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					f.t.Error(err)
					return
				}
				connection.Close()
				return
			}
		}
		if dry && f.afterDryRun != nil {
			f.afterDryRun(name)
		}
		out(next)
	}
}

func filterUpdateFixturePods(in []core.Pod, selector string) []core.Pod {
	out := []core.Pod{}
	for _, pod := range in {
		if selector == "app="+pod.Labels["app"] {
			out = append(out, pod)
		}
	}
	return out
}

func (f *updateFixture) call(method, sub string, in any, code int) updateResult {
	f.t.Helper()
	var data []byte
	if in != nil {
		data, _ = json.Marshal(in)
	}
	r := httptest.NewRequest(method, imageUpdateTestPath+sub, strings.NewReader(string(data)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	if w.Code != code {
		f.t.Fatalf("%s %s = %d want %d, %s", method, sub, w.Code, code, w.Body.String())
	}
	var out updateResult
	if code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			f.t.Fatal(err)
		}
	}
	return out
}

func updateTargets(names ...string) []map[string]string {
	items := []map[string]string{}
	for _, name := range names {
		items = append(items, map[string]string{"name": name, "uid": "uid-" + name, "container": "main", "profile": "lab", "policy": "patch"})
	}
	return items
}

func (f *updateFixture) confirm(action, id string, names ...string) map[string]any {
	f.t.Helper()
	in := map[string]any{"action": action}
	if id != "" {
		in["operationId"] = id
	}
	if len(names) > 0 {
		in["targets"] = updateTargets(names...)
	}
	review := f.call("POST", "/review", in, 200)
	if review.Phase != "reviewed" || review.ReviewId == "" || review.Confirmation == "" {
		f.t.Fatalf("expected review, got %+v", review)
	}
	in["reviewId"] = review.ReviewId
	in["confirmation"] = review.Confirmation
	in["requestId"] = "request-" + action
	return in
}

func TestImageCandidateOrder(t *testing.T) {
	t.Run("M7-F15-A policy ordering", func(t *testing.T) {
		tags := []string{"opaque-99", "1.7.9", "1.7.10", "v1.8.2", "1.9.0-rc.1", "2.0.0"}
		for _, tc := range []struct {
			name  string
			input candidateInput
			want  string
		}{
			{"pinned", candidateInput{policy: "pinned", current: "1.7.9", tags: tags}, "1.7.9"},
			{"minor", candidateInput{policy: "minor", current: "1.7.9", tags: tags}, "v1.8.2"},
			{"prerelease", candidateInput{policy: "minor", current: "1.7.9", tags: tags, prerelease: true}, "1.9.0-rc.1"},
			{"opaque", candidateInput{policy: "minor", current: "opaque-1", tags: tags}, "opaque-1"},
			{"explicit", candidateInput{policy: "explicit", current: "1.7.9", tags: tags, explicit: "opaque-99"}, "opaque-99"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if got := selectCandidate(tc.input).reference; got != tc.want {
					t.Fatalf("selected %q, want %q", got, tc.want)
				}
			})
		}
	})

	t.Run("M7-F15-A", func(t *testing.T) {
		f := newUpdateFixture(t, "first")
		out := f.call("POST", "/check", map[string]any{"targets": updateTargets("first")}, 200)
		if len(out.Items) != 1 || out.Items[0].CandidateTag != "1.7.10" || out.Items[0].State != "available" {
			t.Fatalf("%+v", out)
		}
		in := f.confirm("update", "", "first")
		f.newDoc = strings.Replace(f.newDoc, registryHash("newamd64"), registryHash("otheramd64"), 1)
		f.call("POST", "/apply", in, 409)
		if f.writes != 0 {
			t.Fatal("stale tag wrote to Kubernetes")
		}
	})
}

func TestImageCandidatePlatform(t *testing.T) {
	t.Run("M7-F15-B", func(t *testing.T) {
		f := newUpdateFixture(t, "first", "second")
		f.newDoc = strings.ReplaceAll(f.newDoc, `"architecture":"arm64"`, `"architecture":"s390x"`)
		in := map[string]any{"targets": updateTargets("first", "second")}
		out := f.call("POST", "/check", in, 200)
		if len(out.Items) != 2 || out.Items[0].State != "blocked" || !strings.Contains(strings.Join(out.Items[0].Blockers, " "), "arm64") || f.manifestReads != 1 {
			t.Fatalf("%+v reads=%d", out, f.manifestReads)
		}
		f.registryCode = 429
		out = f.call("POST", "/check", in, 200)
		if len(out.Items) != 2 || out.Items[0].RetryAt == "" || out.Items[0].State == "current" {
			t.Fatalf("%+v", out)
		}
		f.registryCode = http.StatusForbidden
		out = f.call("POST", "/check", in, 200)
		if len(out.Items) != 2 || f.writes != 0 {
			t.Fatal("registry denial changed the selection or wrote a workload")
		}
		for _, item := range out.Items {
			if item.State == "current" || item.State == "available" || item.RetryAt != "" || item.Reason == "" {
				t.Fatalf("registry denial reused candidate or rate-limit evidence: %+v", item)
			}
		}
	})
}

func TestImageUpdateResume(t *testing.T) {
	t.Run("M7-F15-C", func(t *testing.T) {
		f := newUpdateFixture(t, "first", "second", "third")
		f.failName = "second"
		in := f.confirm("update", "", "first", "second", "third")
		out := f.call("POST", "/apply", in, 200)
		if len(out.Items) != 3 || out.Items[0].State != "verified" || out.Items[1].State != "blocked" || !out.Items[1].Admitted || out.Items[2].Admitted || out.Items[2].State != "pending" || f.writes != 2 {
			t.Fatalf("%+v writes=%d", out, f.writes)
		}
		f.register()
		f.call("POST", "/apply", in, 200)
		f.call("GET", "/operations/request-update", nil, 200)
		if f.writes != 2 {
			t.Fatal("replayed a write")
		}
	})
}

func TestImageUpdateReverse(t *testing.T) {
	t.Run("M7-F15-D skips an unadmitted second item", func(t *testing.T) {
		f := newUpdateFixture(t, "first", "second", "third")
		f.rejectName = "second"
		forward := f.call("POST", "/apply", f.confirm("update", "", "first", "second", "third"), 200)
		if forward.Phase != "blocked" || forward.Items[0].State != "verified" || forward.Items[1].Admitted || forward.Items[2].State != "pending" || f.writes != 1 {
			t.Fatalf("unexpected initial result: %+v writes=%d", forward, f.writes)
		}
		for _, result := range []updateResult{forward, f.call("GET", "/operations/request-update", nil, 200)} {
			if !strings.Contains(result.Items[1].Reason, "original image") {
				t.Fatalf("an unconfirmed patch must distinguish an unchanged image from drift: %s", result.Items[1].Reason)
			}
		}
		reversed := f.call("POST", "/apply", f.confirm("reverse", "request-update"), 200)
		if reversed.Phase != "completed" || len(reversed.Items) != 1 || reversed.Items[0].CandidateDigest != registryHash(f.oldDoc) || f.writes != 2 {
			t.Fatalf("unexpected reversal: %+v writes=%d", reversed, f.writes)
		}
	})

	t.Run("M7-F15-D", func(t *testing.T) {
		f := newUpdateFixture(t, "first")
		f.call("POST", "/apply", f.confirm("update", "", "first"), 200)
		f.deps["first"].Spec.Template.Spec.Containers[1].Image = "example.org/sidecar:2"
		f.deps["first"].ResourceVersion = "3"
		f.deps["first"].Generation = 3
		out := f.call("POST", "/apply", f.confirm("reverse", "request-update"), 200)
		dep := f.deps["first"]
		if out.Phase != "completed" || f.writes != 2 || dep.Spec.Template.Spec.Containers[0].Image != f.registryHost+"/team/notes@"+registryHash(f.oldDoc) ||
			dep.Spec.Template.Spec.Containers[1].Image != "example.org/sidecar:2" {
			t.Fatalf("%+v writes=%d", out, f.writes)
		}
	})
}

func TestImageUpdateGitDelivery(t *testing.T) {
	t.Setenv("CLUSTERDESK_GIT_WORKLOAD_DIRECTORY", "apps")
	f := newUpdateFixture(t)
	git := newProposalFixture(t)
	f.proposal = git
	git.old = f.registryHost + "/team/notes:1.7.9@" + registryHash(f.oldDoc)
	git.next = f.registryHost + "/team/notes:1.7.10@" + registryHash(f.newDoc)
	git.document, git.image = proposalYAML(git.old), git.old
	git.readyImage(git.old)
	f.register()
	targets := []map[string]string{{"name": "notes", "uid": git.uid, "container": "web", "profile": "lab", "policy": "patch"}}
	in := map[string]any{"targets": targets}
	review := f.call("POST", "/review", in, 200)
	if review.Phase != "reviewed" || git.pulls != 0 || git.commits != 0 {
		t.Fatalf("review wrote to Git: %+v", review)
	}
	in["reviewId"], in["confirmation"], in["requestId"] = review.ReviewId, review.Confirmation, "git-update"
	draft := f.call("POST", "/apply", in, 200)
	if len(draft.Items) != 1 || draft.Items[0].State != "waiting-for-git" || git.pulls != 1 || git.commits != 1 || git.patch != proposalYAML(git.next) {
		t.Fatalf("expected exact draft: %+v", draft)
	}
	git.pr, git.head = "MERGED", git.merge
	if merged := f.call("GET", "/operations/git-update", nil, 200); merged.Phase != "running" || merged.Items[0].State != "waiting-for-git" {
		t.Fatalf("merge was reported ready before Flux: %+v", merged)
	}
	git.applied, git.document, git.image = git.merge, git.patch, git.next
	git.readyImage(git.next)
	git.failed = true
	if failed := f.call("GET", "/operations/git-update", nil, 200); failed.Items[0].State != "blocked" {
		t.Fatalf("failed reconciliation reported as healthy: %+v", failed)
	}
	git.failed = false
	if observed := f.call("GET", "/operations/git-update", nil, 200); observed.Phase != "completed" || observed.Items[0].State != "verified" {
		t.Fatalf("verified reconciliation was not reflected: %+v", observed)
	}
	if git.pulls != 1 || f.writes != 0 {
		t.Fatal("opened a duplicate proposal or patched Kubernetes")
	}
	// Finalize the verified forward request, then model a new PR branch on
	// the merged main revision. The fixture stores one active ref at a time.
	f.call("POST", "/apply", in, 200)
	git.base, git.ref, git.branch, git.pr = git.merge, "", "", ""
	git.tip, git.merge = strings.Repeat("d", 40), strings.Repeat("e", 40)
	reverse := f.call("POST", "/apply", f.confirm("reverse", "git-update"), 200)
	pin := f.registryHost + "/team/notes@" + registryHash(f.oldDoc)
	if reverse.Items[0].State != "waiting-for-git" || git.pulls != 2 || git.patch != proposalYAML(pin) || f.writes != 0 {
		t.Fatalf("reverse did not create a separate digest-only proposal: %+v", reverse)
	}
	git.pr, git.head, git.applied, git.document, git.image = "MERGED", git.merge, git.merge, git.patch, pin
	git.readyImage(pin)
	if got := f.call("GET", "/operations/request-reverse", nil, 200); got.Phase != "completed" {
		t.Fatalf("reverse not reconciled: %+v", got)
	}
}

func (f *proposalFixture) readyImage(image string) {
	f.pods = []object{{
		"metadata": object{"name": "pod", "namespace": "lab", "uid": "pod", "resourceVersion": "1", "labels": object{"app": "notes"},
			"ownerReferences": []object{{"apiVersion": "apps/v1", "kind": "ReplicaSet", "name": "rs", "uid": "rs", "controller": true}}},
		"spec": object{"containers": []object{{"name": "web", "image": image}}},
		"status": object{"phase": "Running", "conditions": []object{{"type": "Ready", "status": "True"}},
			"containerStatuses": []object{{"name": "web", "imageID": image, "ready": true}}},
	}}
}

func TestImageUpdateBoundaries(t *testing.T) {
	t.Run("M7-F15-A review expires", func(t *testing.T) {
		f := newUpdateFixture(t, "first")
		in := f.confirm("update", "", "first")
		id := in["reviewId"].(string)
		review := f.engine.reviews[id]
		review.expires = time.Now().Add(-time.Second)
		f.engine.reviews[id] = review
		f.call("POST", "/apply", in, 409)
		if f.writes != 0 {
			t.Fatal("expired review wrote to Kubernetes")
		}
	})
	t.Run("M7-F15-C live UID replaced", func(t *testing.T) {
		f := newUpdateFixture(t, "first")
		in := f.confirm("update", "", "first")
		f.deps["first"].UID = "replacement"
		f.call("POST", "/apply", in, 409)
		if f.writes != 0 {
			t.Fatal("replacement Deployment was changed")
		}
	})
	t.Run("M7-F15-C forbidden inventory", func(t *testing.T) {
		f := newUpdateFixture(t, "first")
		f.server.Mode = "managed"
		f.server.Managed = &Managed{namespaces: []string{"other"}}
		f.call("GET", "", nil, 403)
		f.call("POST", "/check", map[string]any{"targets": updateTargets("first")}, 403)
		if f.manifestReads != 0 {
			t.Fatal("out of scope check reached the registry")
		}
	})
	t.Run("M7-F15-C lost patch reply", func(t *testing.T) {
		f := newUpdateFixture(t, "first")
		f.dropPatch = true
		in := f.confirm("update", "", "first")
		out := f.call("POST", "/apply", in, 200)
		if out.Phase != "completed" || f.writes != 1 {
			t.Fatalf("did not verify interrupted attempt: %+v", out)
		}
		f.register()
		f.call("POST", "/apply", in, 200)
		if f.writes != 1 {
			t.Fatal("duplicate image patch after re-registering server")
		}
	})
	t.Run("M7-F15-D admission rewrites image", func(t *testing.T) {
		f := newUpdateFixture(t, "first")
		f.rewriteName = "first"
		out := f.call("POST", "/review", map[string]any{"targets": updateTargets("first")}, 200)
		if out.Phase != "blocked" || out.ReviewId != "" || f.writes != 0 {
			t.Fatalf("mutated dry-run received review: %+v", out)
		}
	})
}

func TestImageUpdateInventory(t *testing.T) {
	f := newUpdateFixture(t, "first")
	got := f.call("GET", "", nil, 200)
	if got.Phase != "inventory" || len(got.Items) != 2 || f.manifestReads != 0 {
		t.Fatalf("unexpected inventory: %+v", got)
	}
	f.call("GET", "?continue="+url.QueryEscape("invalid.cursor"), nil, 400)
}

func TestImageUpdateTimeline(t *testing.T) {
	f := newUpdateFixture(t, "first")
	f.call("POST", "/apply", f.confirm("update", "", "first"), 200)
	request := httptest.NewRequest("GET", "/timeline", nil)
	clients := kube.NewClients(f.upstream.URL, f.upstream.Client())
	report := client.WorkloadTimeline{Target: client.TimelineReference{Namespace: "lab", Name: "first", UID: "uid-first", Kind: "Deployment"}}
	rows, coverage := f.server.timelineImageUpdateHistory(request, clients, report, time.Now().Add(-time.Hour))
	if len(rows) != 1 || rows[0].State != "healthy" || len(rows[0].Changes) != 1 || rows[0].Changes[0].Before != f.registryHost+"/team/notes:1.7.9@"+registryHash(f.oldDoc) {
		t.Fatalf("timeline = %+v (%+v)", rows, coverage)
	}
	report.Target.UID = "replacement"
	if rows, _ := f.server.timelineImageUpdateHistory(request, clients, report, time.Now().Add(-time.Hour)); len(rows) != 0 {
		t.Fatalf("timeline used receipts from deleted UID: %+v", rows)
	}
}

func TestImageUpdateReplayRecordsObservedCompletion(t *testing.T) {
	f := newUpdateFixture(t, "first")
	f.failName = "first"
	in := f.confirm("update", "", "first")
	if rec := f.call("POST", "/apply", in, 200); rec.Phase != "blocked" {
		t.Fatalf("expected admitted failed rollout: %+v", rec)
	}
	f.mu.Lock()
	dep := f.deps["first"]
	dep.Status.ReadyReplicas, dep.Status.Conditions = 1, nil
	f.mu.Unlock()
	get := f.call("GET", "/operations/request-update", nil, 200)
	if get.Phase != "completed" || f.writes != 1 {
		t.Fatalf("GET did not observe healthy rollout: %+v", get)
	}
	request := httptest.NewRequest("GET", "/timeline", nil)
	clients := kube.NewClients(f.upstream.URL, f.upstream.Client())
	report := client.WorkloadTimeline{Target: client.TimelineReference{Namespace: "lab", Name: "first", UID: "uid-first", Kind: "Deployment"}}
	history := func() string {
		rows, _ := f.server.timelineImageUpdateHistory(request, clients, report, time.Now().Add(-time.Hour))
		if len(rows) != 1 {
			t.Fatalf("timeline = %+v", rows)
		}
		return rows[0].State
	}
	if state := history(); state != "failed" {
		t.Fatalf("GET unexpectedly changed the stored receipt to %q", state)
	}
	f.register()
	if rec := f.call("POST", "/apply", in, 200); rec.Phase != "completed" || f.writes != 1 {
		t.Fatalf("exact replay duplicated the patch or omitted completion: %+v", rec)
	}
	if state := history(); state != "healthy" {
		t.Fatalf("replay did not persist completed status, got %q", state)
	}
}

func TestImageUpdateRetryRechecksVerifiedPredecessors(t *testing.T) {
	paused := func(t *testing.T) *updateFixture {
		t.Helper()
		f := newUpdateFixture(t, "first", "second", "third")
		f.rejectName = "second"
		receipt := f.call("POST", "/apply", f.confirm("update", "", "first", "second", "third"), 200)
		if f.writes != 1 || len(receipt.Items) != 3 || receipt.Items[0].State != "verified" ||
			receipt.Items[1].State != "blocked" || receipt.Items[2].State != "pending" {
			t.Fatalf("expected partial batch: %+v, writes=%d", receipt, f.writes)
		}
		f.rejectName = ""
		return f
	}
	failRollout := func(d *apps.Deployment) {
		d.Status.ReadyReplicas = 0
		d.Status.Conditions = []apps.DeploymentCondition{{Type: apps.DeploymentProgressing, Status: core.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
	}
	t.Run("review blocks on lost readiness without rewriting history", func(t *testing.T) {
		f := paused(t)
		first := f.deps["first"]
		status := *first.Status.DeepCopy()
		failRollout(first)
		review := f.call("POST", "/review", map[string]string{"action": "retry", "operationId": "request-update"}, 200)
		if review.ReviewId != "" || review.Phase != "blocked" || f.writes != 1 {
			t.Fatalf("retry offered while predecessor was unhealthy: %+v", review)
		}
		first.Status = status
		in := f.confirm("retry", "request-update")
		final := f.call("POST", "/apply", in, 200)
		if final.Phase != "completed" || f.writes != 3 {
			t.Fatalf("a healthy predecessor could not resume: %+v, writes=%d", final, f.writes)
		}
	})
	t.Run("blocked review still authorizes subsequent rows", func(t *testing.T) {
		f := paused(t)
		failRollout(f.deps["first"])
		f.deniedGetName = "third"
		f.call("POST", "/review", map[string]string{"action": "retry", "operationId": "request-update"}, 403)
		if f.writes != 1 {
			t.Fatalf("blocked review wrote an image, writes=%d", f.writes)
		}
	})
	t.Run("preflight rejects replaced predecessor after review", func(t *testing.T) {
		f := paused(t)
		in := f.confirm("retry", "request-update")
		first := f.deps["first"]
		first.UID = "replacement"
		f.call("POST", "/apply", in, 409)
		if f.writes != 1 {
			t.Fatalf("pending images were patched after replacement, writes=%d", f.writes)
		}
		f.call("GET", "/operations/request-retry", nil, 404)
	})
	t.Run("dispatch stops when predecessor fails during a later dry run", func(t *testing.T) {
		f := paused(t)
		in := f.confirm("retry", "request-update")
		f.afterDryRun = func(name string) {
			if name == "third" {
				failRollout(f.deps["first"])
			}
		}
		progress := f.call("POST", "/apply", in, 200)
		if progress.Phase != "blocked" || f.writes != 2 || progress.Items[0].State != "verified" ||
			progress.Items[1].State != "verified" || progress.Items[2].State != "blocked" {
			t.Fatalf("batch did not stop at fresh readiness gate: %+v, writes=%d", progress, f.writes)
		}
	})
}
