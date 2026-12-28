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
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

type stackFixture struct {
	t                               *testing.T
	mu                              sync.Mutex
	s                               *Server
	cluster                         *httptest.Server
	api                             http.Handler
	db                              string
	objects                         map[string]json.RawMessage
	writes                          []string
	namespaceUID                    string
	deny, unavailable, reject, lose string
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
	case "resourcequotas":
		send(core.ResourceQuotaList{Items: []core.ResourceQuota{}})
		return
	}
	if f.unavailable != "" && strings.Contains(r.URL.Path, f.unavailable) {
		status(404, "NotFound")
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
			delete(f.objects, r.URL.Path)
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
