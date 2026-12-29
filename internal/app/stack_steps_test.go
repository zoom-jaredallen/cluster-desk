package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type stackFixture struct {
	t                                                                    *testing.T
	mu                                                                   sync.Mutex
	s                                                                    *Server
	cluster                                                              *httptest.Server
	api                                                                  http.Handler
	db                                                                   string
	objects                                                              map[string]json.RawMessage
	writes                                                               []string
	namespaceUID                                                         string
	deny, unavailable, reject, lose, holdDelete, fluxOwner, defaultClass string
	pods                                                                 []core.Pod
	quotas                                                               []core.ResourceQuota
}

func newStackFixture(t *testing.T) *stackFixture {
	t.Helper()
	t.Setenv("CLUSTERDESK_APPLICATION_STACKS", "true")
	f := &stackFixture{t: t, db: filepath.Join(t.TempDir(), "stack.db"), namespaceUID: "namespace-uid", objects: map[string]json.RawMessage{}}
	f.cluster = httptest.NewServer(http.HandlerFunc(f.kubernetes))
	t.Cleanup(f.cluster.Close)
	f.restart()
	t.Cleanup(func() { f.s.Desk.db.Close() })
	return f
}

func (f *stackFixture) restart() {
	f.t.Helper()
	if f.s != nil {
		f.s.Desk.db.Close()
	}
	db, err := state.Open(f.db)
	if err != nil {
		f.t.Fatal(err)
	}
	f.s = &Server{Cluster: &kube.Connection{Base: f.cluster.URL}, Mode: "local", Writes: true, Desk: &Desk{db: db, path: f.db}}
	mux := http.NewServeMux()
	f.s.registerApplicationStacks(func(pattern string, _ bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, f.cluster.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	f.api = mux
}

func (f *stackFixture) kubernetes(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	send := func(x any) { json.NewEncoder(w).Encode(x) }
	status := func(code int, reason string) {
		w.WriteHeader(code)
		send(meta.Status{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "Status"}, Status: meta.StatusFailure, Code: int32(code), Reason: meta.StatusReason(reason), Message: "fixture provider detail"})
	}
	end := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if r.URL.Path == "/apis/kustomize.toolkit.fluxcd.io" {
		if f.fluxOwner == "" {
			status(404, "NotFound")
			return
		}
		send(meta.APIGroup{TypeMeta: meta.TypeMeta{Kind: "APIGroup", APIVersion: "v1"}, Name: "kustomize.toolkit.fluxcd.io",
			Versions: []meta.GroupVersionForDiscovery{{GroupVersion: "kustomize.toolkit.fluxcd.io/v1", Version: "v1"}}})
		return
	}
	if end == "kustomizations" {
		fmt.Fprintf(w, `{"kind":"KustomizationList","apiVersion":"kustomize.toolkit.fluxcd.io/v1","items":[{"kind":"Kustomization","apiVersion":"kustomize.toolkit.fluxcd.io/v1","metadata":{"name":"git","namespace":"flux","uid":"git1","resourceVersion":"1"},"status":{"inventory":{"entries":[{"id":%q}]}}}]}`, f.fluxOwner)
		return
	}
	switch end {
	case "selfsubjectaccessreviews":
		var req struct {
			Spec struct {
				ResourceAttributes struct{ Verb, Resource, Name string }
			}
		}
		json.NewDecoder(r.Body).Decode(&req)
		a := req.Spec.ResourceAttributes
		send(map[string]any{"status": map[string]any{"allowed": f.deny != a.Verb+"/"+a.Resource}})
		return
	case "garden":
		send(core.Namespace{ObjectMeta: meta.ObjectMeta{Name: "garden", UID: types.UID(f.namespaceUID), ResourceVersion: "1"}, Status: core.NamespaceStatus{Phase: core.NamespaceActive}})
		return
	case "pods":
		items := f.pods
		if items == nil {
			items = []core.Pod{}
		}
		send(core.PodList{Items: items})
		return
	case "resourcequotas":
		send(core.ResourceQuotaList{Items: f.quotas})
		return
	}
	if f.unavailable != "" && strings.Contains(r.URL.Path, f.unavailable) {
		status(404, "NotFound")
		return
	}
	if r.Method == "GET" && strings.Contains(r.URL.Path, "/storageclasses/") {
		send(map[string]any{"metadata": map[string]any{"name": end, "uid": end + "-uid", "resourceVersion": "1"}})
		return
	}
	if end == "endpointslices" {
		send(map[string]any{"items": []any{}})
		return
	}
	dry := r.URL.Query().Get("dryRun") == "All"
	switch r.Method {
	case "GET":
		if v := f.objects[r.URL.Path]; v != nil {
			w.Write(v)
			return
		}
		status(404, "NotFound")
	case "POST":
		var obj map[string]any
		json.NewDecoder(r.Body).Decode(&obj)
		m := obj["metadata"].(map[string]any)
		name := m["name"].(string)
		if name == f.reject && !dry {
			status(403, "Forbidden")
			return
		}
		url := r.URL.Path + "/" + name
		if f.objects[url] != nil {
			status(409, "AlreadyExists")
			return
		}
		m["generation"] = 1
		if !dry {
			m["uid"], m["resourceVersion"] = name+"-uid", "1"
		}
		if end == "persistentvolumeclaims" && f.defaultClass != "" {
			spec := obj["spec"].(map[string]any)
			if spec["storageClassName"] == nil {
				spec["storageClassName"] = f.defaultClass
			}
		}
		if end == "deployments" {
			obj["status"] = apps.DeploymentStatus{ObservedGeneration: 1, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
		}
		if !dry {
			f.objects[url], _ = json.Marshal(obj)
			f.writes = append(f.writes, "create/"+name)
			if f.lose == name {
				f.lose = ""
				status(504, "Timeout")
				return
			}
		}
		send(obj)
	case "PATCH":
		old := f.objects[r.URL.Path]
		var dep apps.Deployment
		if json.Unmarshal(old, &dep) != nil {
			status(404, "NotFound")
			return
		}
		var patch []struct {
			Op, Path string
			Value    string
		}
		json.NewDecoder(r.Body).Decode(&patch)
		for _, op := range patch {
			switch op.Path {
			case "/metadata/uid":
				if op.Value != string(dep.UID) {
					status(409, "Conflict")
					return
				}
			case "/metadata/resourceVersion":
				if op.Value != dep.ResourceVersion {
					status(409, "Conflict")
					return
				}
			case "/spec/template/spec/containers/0/name":
				if op.Value != dep.Spec.Template.Spec.Containers[0].Name {
					status(409, "Conflict")
					return
				}
			case "/spec/template/spec/containers/0/image":
				if op.Op == "replace" {
					dep.Spec.Template.Spec.Containers[0].Image = op.Value
				}
			}
		}
		dep.ResourceVersion = "2"
		if !dry {
			f.objects[r.URL.Path], _ = json.Marshal(dep)
			f.writes = append(f.writes, "patch/"+end)
		}
		send(dep)
	case "DELETE":
		var opt meta.DeleteOptions
		json.NewDecoder(r.Body).Decode(&opt)
		if opt.Preconditions == nil || opt.Preconditions.UID == nil || opt.Preconditions.ResourceVersion == nil {
			status(422, "Invalid")
			return
		}
		if !dry && len(opt.DryRun) == 0 {
			if end == f.holdDelete {
				var dep apps.Deployment
				json.Unmarshal(f.objects[r.URL.Path], &dep)
				stamp := meta.Now()
				dep.DeletionTimestamp = &stamp
				f.objects[r.URL.Path], _ = json.Marshal(dep)
			} else {
				delete(f.objects, r.URL.Path)
			}
			f.writes = append(f.writes, "delete/"+end)
		}
		send(meta.Status{Status: meta.StatusSuccess})
	}
}

func (f *stackFixture) call(method, endpoint string, in client.StackRequest, want int) client.StackReport {
	f.t.Helper()
	b, _ := json.Marshal(in)
	r := httptest.NewRequest(method, "/api/v1/namespaces/garden/stacks/"+endpoint, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	f.api.ServeHTTP(w, r)
	if w.Code != want {
		f.t.Fatalf("%s %s want %d: %d %s", method, endpoint, want, w.Code, w.Body.String())
	}
	var out client.StackReport
	if json.Unmarshal(w.Body.Bytes(), &out) != nil {
		f.t.Fatalf("invalid response: %s", w.Body.String())
	}
	return out
}

func (f *stackFixture) review(in client.StackRequest, id string) client.StackRequest {
	f.t.Helper()
	out := f.call("POST", "review", in, 200)
	if out.Phase != "reviewed" || out.Confirmation != "garden/fieldnotes" || out.ReviewId == "" {
		f.t.Fatalf("bad review: %+v", out)
	}
	in.ReviewId, in.Confirmation, in.RequestId = out.ReviewId, out.Confirmation, id
	return in
}

func stackTestDraft(t *testing.T) *client.StackDraft {
	t.Helper()
	raw := fmt.Sprintf("name: fieldnotes\nservices:\n  web: {image: web@sha256:%s, depends_on: [db]}\n  db: {image: db@sha256:%s}\n", strings.Repeat("a", 64), strings.Repeat("b", 64))
	d, _, err := parseStack([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	d.Namespace = "garden"
	return &d
}

func TestStackResume(t *testing.T) {
	t.Run("M7-F17-C/restart after uncertain create", func(t *testing.T) {
		f := newStackFixture(t)
		in := f.review(client.StackRequest{Draft: stackTestDraft(t)}, "create")
		if len(f.writes) != 0 {
			t.Fatal("review wrote live resources")
		}
		f.lose = "db"
		f.reject = "web"
		first := f.call("POST", "apply", in, 200)
		if first.Phase != "failed" || strings.Join(f.writes, ",") != "create/db" {
			t.Fatalf("acknowledged invalid partial: %+v %v", first, f.writes)
		}
		f.restart()
		f.call("POST", "apply", in, 200)
		f.reject = ""
		resume := f.review(client.StackRequest{Action: "resume", OperationId: "create"}, "resume")
		second := f.call("POST", "apply", resume, 200)
		if second.Phase != "complete" || strings.Join(f.writes, ",") != "create/db,create/web" {
			t.Fatalf("did not resume once: %+v %v", second, f.writes)
		}
	})
	t.Run("M7-F17-C/denied destination and changed namespace", func(t *testing.T) {
		f := newStackFixture(t)
		in := client.StackRequest{Draft: stackTestDraft(t)}
		f.deny = "create/deployments"
		f.call("POST", "review", in, 403)
		f.deny = ""
		confirm := f.review(in, "first")
		f.namespaceUID = "replacement"
		f.call("POST", "apply", confirm, 409)
		if len(f.writes) != 0 {
			t.Fatal("unreviewed namespace write")
		}
	})
}

func TestStackLifecycle(t *testing.T) {
	t.Run("M7-F17-D/image-only patch and reverse retirement", func(t *testing.T) {
		f := newStackFixture(t)
		d := stackTestDraft(t)
		initial := f.review(client.StackRequest{Draft: d}, "first")
		f.call("POST", "apply", initial, 200)
		d.Components[0].Deployment.Image = "web@sha256:" + strings.Repeat("c", 64)
		update := f.review(client.StackRequest{Action: "update", OperationId: "first", Draft: d}, "next")
		f.call("POST", "apply", update, 200)
		last := f.review(client.StackRequest{Action: "retire", OperationId: "next"}, "retire")
		if out := f.call("POST", "apply", last, 200); out.Phase != "retired" {
			t.Fatalf("did not retire: %+v", out)
		}
		if got := strings.Join(f.writes, ","); got != "create/db,create/web,patch/web,delete/web,delete/db" {
			t.Fatalf("unexpected writes %s", got)
		}
	})
}

const fixtureClaimURL = "/api/v1/namespaces/garden/persistentvolumeclaims/data"

func fixtureStackClaim(f *stackFixture, uid string, owners []meta.OwnerReference) {
	f.objects[fixtureClaimURL], _ = json.Marshal(core.PersistentVolumeClaim{
		ObjectMeta: meta.ObjectMeta{Name: "data", Namespace: "garden", UID: types.UID(uid), ResourceVersion: "1", OwnerReferences: owners},
		Spec:       core.PersistentVolumeClaimSpec{VolumeName: "volume", AccessModes: []core.PersistentVolumeAccessMode{core.ReadWriteOnce}},
		Status:     core.PersistentVolumeClaimStatus{Phase: core.ClaimBound},
	})
}

func fixtureStorageDraft(t *testing.T) *client.StackDraft {
	d := stackTestDraft(t)
	d.Components[1].Deployment.Mounts = []client.ImageClaimMount{{Claim: "database", MountPath: "/var/lib/db"}}
	d.Volumes = []client.StackVolume{{Slot: "database", Claim: "data"}}
	return d
}

func TestStackResumeRequiredAPIs(t *testing.T) {
	t.Run("M7-F17-C/missing discovery API blocks admission", func(t *testing.T) {
		f := newStackFixture(t)
		d := stackTestDraft(t)
		d.Components[0].Deployment.Ports = []int{8080}
		d.Components[0].Deployment.TargetPort = new(8080)
		d.Components[0].Deployment.ServicePort = new(8080)
		f.unavailable = "/endpointslices"
		f.call("POST", "review", client.StackRequest{Draft: d}, 404)
		if len(f.writes) != 0 {
			t.Fatal("wrote a stack without endpoint evidence")
		}
	})
	t.Run("M7-F17-C/replaced claim blocks resume", func(t *testing.T) {
		f := newStackFixture(t)
		fixtureStackClaim(f, "first-claim", nil)
		f.reject = "web"
		in := f.review(client.StackRequest{Draft: fixtureStorageDraft(t)}, "first")
		if out := f.call("POST", "apply", in, 200); out.Phase != "failed" {
			t.Fatalf("expected a partial deployment: %+v", out)
		}
		fixtureStackClaim(f, "unrelated-claim", nil)
		f.call("POST", "review", client.StackRequest{Action: "resume", OperationId: "first"}, 409)
		if len(f.writes) != 1 {
			t.Fatalf("unexpected writes: %v", f.writes)
		}
	})
}

func TestStackLifecycleStorage(t *testing.T) {
	t.Run("M7-F17-D/no recovery point blocks update", func(t *testing.T) {
		f := newStackFixture(t)
		fixtureStackClaim(f, "claim-one", nil)
		d := fixtureStorageDraft(t)
		in := f.review(client.StackRequest{Draft: d}, "first")
		f.call("POST", "apply", in, 200)
		d.Components[1].Deployment.Image = "db@sha256:" + strings.Repeat("d", 64)
		f.call("POST", "review", client.StackRequest{Action: "update", OperationId: "first", Draft: d}, 409)
		if len(f.writes) != 2 {
			t.Fatalf("unexpected writes: %v", f.writes)
		}
	})
	t.Run("M7-F17-D/retirement refuses a dependent claim", func(t *testing.T) {
		f := newStackFixture(t)
		fixtureStackClaim(f, "claim-one", nil)
		in := f.review(client.StackRequest{Draft: fixtureStorageDraft(t)}, "first")
		f.call("POST", "apply", in, 200)
		fixtureStackClaim(f, "claim-one", []meta.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: "db", UID: "db-uid"}})
		f.call("POST", "review", client.StackRequest{Action: "retire", OperationId: "first"}, 409)
		if len(f.writes) != 2 {
			t.Fatalf("unexpected writes: %v", f.writes)
		}
	})
}

func TestStackLifecycleRetirementProgress(t *testing.T) {
	t.Run("M7-F17-D/partial retirement resumes and leaves detached claims", func(t *testing.T) {
		f := newStackFixture(t)
		fixtureStackClaim(f, "external-data", nil)
		d := fixtureStorageDraft(t)
		in := f.review(client.StackRequest{Draft: d}, "first")
		f.call("POST", "apply", in, 200)
		f.holdDelete = "db"
		last := f.review(client.StackRequest{Action: "retire", OperationId: "first"}, "retire")
		if out := f.call("POST", "apply", last, 200); out.Phase != "pending" {
			t.Fatalf("reported success before finalizer cleared: %+v", out)
		}
		delete(f.objects, "/apis/apps/v1/namespaces/garden/deployments/db")
		if out := f.call("GET", "operations/retire", client.StackRequest{}, 200); out.Phase != "pending" {
			t.Fatalf("read-only GET finalized retirement: %+v", out)
		}
		f.restart()
		saved := f.review(client.StackRequest{Action: "resume", OperationId: "retire"}, "finalize")
		if out := f.call("POST", "apply", saved, 200); out.Phase != "retired" {
			t.Fatalf("could not finalize retirement: %+v", out)
		}
		if f.objects[fixtureClaimURL] == nil || strings.Join(f.writes, ",") != "create/db,create/web,delete/web,delete/db" {
			t.Fatalf("retained claim or deletion order changed: %v", f.writes)
		}
		f.call("POST", "apply", f.review(client.StackRequest{Draft: d}, "second"), 200)
	})
	t.Run("M7-F17-D/Flux inventory owner blocks image change and retirement", func(t *testing.T) {
		f := newStackFixture(t)
		d := stackTestDraft(t)
		f.call("POST", "apply", f.review(client.StackRequest{Draft: d}, "first"), 200)
		d.Components[0].Deployment.Image = "web@sha256:" + strings.Repeat("9", 64)
		f.fluxOwner = "garden_web_apps_Deployment"
		f.call("POST", "review", client.StackRequest{Action: "update", OperationId: "first", Draft: d}, 409)
		f.call("POST", "review", client.StackRequest{Action: "retire", OperationId: "first"}, 409)
		if len(f.writes) != 2 {
			t.Fatalf("modified an inventory-owned target: %v", f.writes)
		}
	})
}

func TestStackResumeConcurrentRequest(t *testing.T) {
	t.Run("M7-F17-C/parallel apply has one durable effect", func(t *testing.T) {
		f := newStackFixture(t)
		in := f.review(client.StackRequest{Draft: stackTestDraft(t)}, "parallel")
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		results := make(chan int, 2)
		var callers sync.WaitGroup
		for range 2 {
			callers.Go(func() {
				<-start
				r := httptest.NewRequest("POST", "/api/v1/namespaces/garden/stacks/apply", bytes.NewReader(raw))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("X-ClusterDesk-Request", "1")
				out := httptest.NewRecorder()
				f.api.ServeHTTP(out, r)
				results <- out.Code
			})
		}
		close(start)
		callers.Wait()
		close(results)
		success := 0
		for code := range results {
			if code == 200 {
				success++
			} else if code != 409 {
				t.Fatalf("unexpected concurrent result: %d", code)
			}
		}
		if success < 1 || strings.Join(f.writes, ",") != "create/db,create/web" {
			t.Fatalf("applies=%d writes=%v", success, f.writes)
		}
		repeated := f.call("POST", "apply", in, 200)
		if repeated.RequestId != "parallel" || len(f.writes) != 2 {
			t.Fatalf("replay changed receipt or resources: %+v", repeated)
		}
		in.Draft = stackTestDraft(t)
		in.Draft.Components[0].Deployment.Replicas = 2
		f.call("POST", "apply", in, 409)
	})
}

func TestStackLifecycleDefaultClass(t *testing.T) {
	t.Run("M7-F17-D/default storage class is held by review", func(t *testing.T) {
		f := newStackFixture(t)
		d := fixtureStorageDraft(t)
		d.Volumes[0].Create, d.Volumes[0].Size = true, "1Gi"
		f.defaultClass = "fast"
		in := f.review(client.StackRequest{Draft: d}, "first")
		f.defaultClass = "slow"
		f.call("POST", "apply", in, 409)
		if len(f.writes) != 0 {
			t.Fatalf("used a class that was never reviewed: %v", f.writes)
		}
	})
}

func TestStackLifecycleExclusiveStorage(t *testing.T) {
	t.Run("M7-F17-D/existing RWO consumer blocks deployment", func(t *testing.T) {
		f := newStackFixture(t)
		fixtureStackClaim(f, "in-use", nil)
		f.pods = []core.Pod{{ObjectMeta: meta.ObjectMeta{Name: "independent", Namespace: "garden", UID: "other-pod", ResourceVersion: "1"}, Spec: core.PodSpec{
			Volumes: []core.Volume{{Name: "pv", VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: "data"}}}},
		}}}
		f.call("POST", "review", client.StackRequest{Draft: fixtureStorageDraft(t)}, 409)
		if len(f.writes) != 0 {
			t.Fatalf("wrote while an unrelated Pod uses storage: %v", f.writes)
		}
	})
	t.Run("M7-F17-D/UID-proven stack consumer permits resume", func(t *testing.T) {
		f := newStackFixture(t)
		fixtureStackClaim(f, "stack-data", nil)
		in := f.review(client.StackRequest{Draft: fixtureStorageDraft(t)}, "first")
		f.reject = "web"
		f.call("POST", "apply", in, 200)
		f.pods = []core.Pod{{ObjectMeta: meta.ObjectMeta{Name: "database", Namespace: "garden", UID: "db-pod", ResourceVersion: "1",
			OwnerReferences: []meta.OwnerReference{{Kind: "ReplicaSet", APIVersion: "apps/v1", Name: "db-rs", UID: "rs-one", Controller: new(true)}}},
			Spec: core.PodSpec{Volumes: []core.Volume{{Name: "pv", VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: "data"}}}}},
		}}
		f.objects["/apis/apps/v1/namespaces/garden/replicasets/db-rs"], _ = json.Marshal(apps.ReplicaSet{ObjectMeta: meta.ObjectMeta{
			Name: "db-rs", Namespace: "garden", UID: "rs-one", ResourceVersion: "1",
			OwnerReferences: []meta.OwnerReference{{Kind: "Deployment", APIVersion: "apps/v1", Name: "db", UID: "db-uid", Controller: new(true)}},
		}})
		f.reject = ""
		confirmed := f.review(client.StackRequest{Action: "resume", OperationId: "first"}, "continue")
		if out := f.call("POST", "apply", confirmed, 200); out.Phase != "complete" {
			t.Fatalf("did not resume with an owned consumer: %+v", out)
		}
		if strings.Join(f.writes, ",") != "create/db,create/web" {
			t.Fatalf("did not reuse owned database: %v", f.writes)
		}
	})

	t.Run("M7-F17-D/denied Pod list blocks RWO evidence", func(t *testing.T) {
		f := newStackFixture(t)
		fixtureStackClaim(f, "in-use", nil)
		f.deny = "list/pods"
		f.call("POST", "review", client.StackRequest{Draft: fixtureStorageDraft(t)}, 403)
		if len(f.writes) != 0 {
			t.Fatalf("wrote without Pod evidence: %v", f.writes)
		}
	})
}

func TestStackResumeQuotaDemand(t *testing.T) {
	f := newStackFixture(t)
	draft := stackTestDraft(t)
	in := client.StackRequest{Draft: draft}
	out := f.call("POST", "review", in, 200)
	if !strings.Contains(out.Message, "2 Pods") || !strings.Contains(out.Message, "200m CPU") || !strings.Contains(out.Message, "256Mi memory") {
		t.Errorf("review omitted aggregate pending requests: %s", out.Message)
	}
	hard := core.ResourceList{core.ResourcePods: resource.MustParse("2")}
	f.quotas = []core.ResourceQuota{{
		ObjectMeta: meta.ObjectMeta{Name: "guard", Namespace: "garden", UID: "quota", ResourceVersion: "1"},
		Spec:       core.ResourceQuotaSpec{Hard: hard},
		Status:     core.ResourceQuotaStatus{Hard: hard, Used: core.ResourceList{core.ResourcePods: resource.MustParse("1")}},
	}}
	f.call("POST", "review", in, 409)
	if len(f.writes) != 0 {
		t.Fatal("quota failure wrote resources")
	}
}

// CD-BUG-0068. A retirement GET must not suggest that a still-live prerequisite
// is already deleting. The review and the next actual write must agree.
func TestStackResumeRetirementEvidence(t *testing.T) {
	f := newStackFixture(t)
	f.call("POST", "apply", f.review(client.StackRequest{Draft: stackTestDraft(t)}, "first"), 200)
	f.holdDelete = "web"
	f.call("POST", "apply", f.review(client.StackRequest{Action: "retire", OperationId: "first"}, "stop"), 200)
	f.restart()
	resume := client.StackRequest{Action: "resume", OperationId: "stop"}
	const deployments = "/apis/apps/v1/namespaces/garden/deployments/"
	check := func(web, db string) client.StackReport {
		t.Helper()
		read := f.call("GET", "operations/stop", client.StackRequest{}, 200)
		review := f.call("POST", "review", resume, 200)
		for _, report := range []client.StackReport{read, review} {
			if len(report.Steps) != 2 || report.Steps[0].State != db || report.Steps[1].State != web {
				t.Fatalf("want db %s and web %s, got %+v", db, web, report.Steps)
			}
		}
		if !strings.Contains(review.Message, "retirement") {
			t.Fatalf("no visible retirement warning: %s", review.Message)
		}
		return review
	}
	check("removing", "awaiting-removal")
	delete(f.objects, deployments+"web")
	review := check("removed", "awaiting-removal")
	if !strings.Contains(review.Message, "Deployment db") || strings.Contains(review.Message, "Deployment web") || strings.Join(f.writes, ",") != "create/db,create/web,delete/web" {
		t.Fatalf("review %q did not describe remaining work, writes %v", review.Message, f.writes)
	}
	f.holdDelete = "db"
	resume.ReviewId, resume.Confirmation, resume.RequestId = review.ReviewId, review.Confirmation, "second"
	f.call("POST", "apply", resume, 200)
	delete(f.objects, deployments+"db")
	resume = client.StackRequest{Action: "resume", OperationId: "second"}
	last := f.call("POST", "review", resume, 200)
	if !strings.Contains(last.Message, "finalize") || last.Steps[0].State != "removed" || last.Steps[1].State != "removed" {
		t.Fatalf("unexpected final review %+v", last)
	}
	resume.ReviewId, resume.Confirmation, resume.RequestId = last.ReviewId, last.Confirmation, "final"
	if out := f.call("POST", "apply", resume, 200); out.Phase != "retired" || strings.Join(f.writes, ",") != "create/db,create/web,delete/web,delete/db" {
		t.Fatalf("unexpected retirement %v with writes %v", out.Phase, f.writes)
	}
}
