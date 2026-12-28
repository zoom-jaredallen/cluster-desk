package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Exercise the real router, including the feature and write guards. Import must
// work with neither a durable journal nor a reachable Kubernetes/registry API.
func TestComposeBoundaryRoutes(t *testing.T) {
	t.Setenv("CLUSTERDESK_IMAGE_UPDATES", "false")
	t.Setenv("CLUSTERDESK_APPLICATION_STACKS", "false")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("offline conversion or denied request reached Kubernetes")
		w.WriteHeader(503)
	}))
	defer upstream.Close()
	s := &Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: upstream.URL}}
	h := s.Handler()
	for path, code := range map[string]int{"stacks/import": 200, "stacks/review": 403, "stacks/apply": 403, "image-updates/review": 403, "image-updates/apply": 403} {
		r := httptest.NewRequest("POST", "http://localhost/api/v1/namespaces/lab/"+path, strings.NewReader(`{"compose":"name: demo\nservices: {web: {image: demo:1.7.9}}"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Errorf("%s: got %d, want %d: %s", path, w.Code, code, w.Body)
		}
		if code == 200 {
			var report client.StackReport
			if json.Unmarshal(w.Body.Bytes(), &report) != nil || report.Draft == nil || report.Writable {
				t.Error("missing offline draft or unexpected writes")
			}
		}
	}
}

func TestImageUpdateReaderCost(t *testing.T) {
	f := newUpdateFixture(t)
	f.server.ImageRegistryDir = ""
	pages := map[string][]byte{}
	for offset := 0; offset < 500; offset += 50 {
		page := apps.DeploymentList{TypeMeta: meta.TypeMeta{Kind: "DeploymentList", APIVersion: "apps/v1"}, ListMeta: meta.ListMeta{ResourceVersion: "42"}}
		if offset < 450 {
			page.Continue = strconv.Itoa(offset + 50)
		}
		for i := offset; i < offset+50; i++ {
			name := fmt.Sprintf("notes-%03d", i)
			d := apps.Deployment{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: name, UID: types.UID(name), ResourceVersion: "4"}}
			d.Spec.Template.Spec.Containers = []core.Container{{Name: "web", Image: "registry.example/notes:1.7.9"}}
			page.Items = append(page.Items, d)
		}
		key := ""
		if offset > 0 {
			key = strconv.Itoa(offset)
		}
		b, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		pages[key] = b
	}
	var calls atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" {
			t.Error("unexpected write")
			w.WriteHeader(405)
			return
		}
		if r.URL.Path == "/apis/apps/v1/namespaces/lab/deployments" {
			if r.URL.Query().Get("limit") != "50" {
				t.Error("unbounded list")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(pages[r.URL.Query().Get("continue")])
			return
		}
		f.kubernetes(w, r)
	}))
	defer up.Close()
	f.server.Cluster.Base = up.URL
	h := f.server.Handler()
	size := func() int64 {
		info, err := os.Stat(f.server.Desk.path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	before := size()
	type result struct {
		elapsed time.Duration
		bytes   int
		valid   bool
	}
	for _, readers := range []int{1, 5} {
		calls.Store(0)
		results := make(chan result, readers)
		for range readers {
			go func() {
				path := imageUpdateTestPath
				for index := range 10 {
					start := time.Now()
					w := httptest.NewRecorder()
					h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+path, nil))
					elapsed := time.Since(start)
					var page client.ImageUpdateReport
					ok := w.Code == 200 && json.Unmarshal(w.Body.Bytes(), &page) == nil && len(page.Items) == 50 &&
						page.Items[0].Component.Name == fmt.Sprintf("notes-%03d", index*50) && (page.Continuation == "") == (index == 9)
					results <- result{elapsed, w.Body.Len(), ok}
					path = imageUpdateTestPath + "?continue=" + url.QueryEscape(page.Continuation)
				}
			}()
		}
		var times []time.Duration
		total := 0
		for range readers * 10 {
			r := <-results
			if !r.valid {
				t.Error("inventory page lost identity or continuation")
			}
			times = append(times, r.elapsed)
			total += r.bytes
		}
		slices.Sort(times)
		if calls.Load() != int64(2*len(times)) {
			t.Errorf("unexpected inventory requests: %d", calls.Load())
		}
		t.Logf("500 deployments · %d readers · %d calls · %d bytes per page · median %v · p95 %v", readers, calls.Load()/int64(len(times)), total/len(times), times[len(times)/2], times[(95*len(times)-1)/100])
	}
	if size() != before {
		t.Error("journal grew on read")
	}
}

// An image operation must leave the owning stack usable without accepting
// a replacement deployment or an arbitrary edit to its template.
func TestImageUpdateStackReceipt(t *testing.T) {
	f := newUpdateFixture(t, "web")
	dep := f.deps["web"]
	dep.Labels = map[string]string{stackNameKey: "notes", stackComponentKey: "web"}
	dep.Annotations = map[string]string{stackOwnerKey: "stack-owner", stackOperationKey: "create-web"}
	current := strings.Replace(dep.Spec.Template.Spec.Containers[0].Image, ":1.7.9@", "@", 1)
	dep.Spec.Template.Spec.Containers[0].Image = current
	cluster := sgDigest([]string{f.server.Cluster.Base, "", "local", "lab", "ns-uid"})
	key := stackJournal + cluster + "/" + sgDigest([]string{"local", ""}) + "/create"
	head := stackHeads + cluster + "/notes"
	draft := stackDraft{Version: 1, Name: "notes", Namespace: "lab", Components: []client.ComponentSpec{{Id: "web", Name: "web", Image: current, Container: "main", Deployment: &client.ImageDeploymentDraftV1{Image: current, Selection: &client.ImageSelection{Profile: "lab", Repository: "team/notes", Reference: "1.7.9", ExpectedDigest: registryHash(f.oldDoc)}}}}}
	run := stackRun{ID: "create", Owner: "stack-owner", NamespaceUID: "ns-uid", Draft: draft, Action: "create", Phase: "complete", Steps: []stackStep{{StackStep: client.StackStep{Kind: "Deployment", Name: "web", ComponentId: "web", UID: string(dep.UID)}, Marker: "create-web", Submitted: true}}}
	db := f.server.Desk.db
	err := db.Update(func(tx state.Tx) error {
		if err := putRecord(tx, state.Meta, key, run); err != nil {
			return err
		}
		return tx.Put(state.Meta, head, []byte(key))
	})
	if err != nil {
		t.Fatal(err)
	}
	in := f.confirm("update", "", "web")
	f.call("POST", "/apply", in, 200)
	dep = f.deps["web"]
	var saved stackRun
	if err := db.View(func(tx state.Tx) error { return json.Unmarshal(tx.Get(state.Meta, key), &saved) }); err != nil {
		t.Fatal(err)
	}
	want := f.registryHost + "/team/notes@" + registryHash(f.newDoc)
	if saved.Draft.Components[0].Deployment.Image != want || saved.Draft.Components[0].Image != want || dep.Spec.Template.Spec.Containers[0].Image != want {
		t.Fatal("stack and admitted deployment must agree on the updated digest")
	}
	dep.Annotations[stackOperationKey] = "other-creator"
	out := f.call("POST", "/review", map[string]any{"action": "reverse", "operationId": "request-update"}, 200)
	if out.Phase != "blocked" {
		t.Error("replacement stack marker allowed reverse review")
	}
}

func TestImageUpdateUnorderedDigest(t *testing.T) {
	f := newUpdateFixture(t, "web")
	dep := f.deps["web"]
	dep.Spec.Template.Spec.Containers[0].Image = strings.Replace(dep.Spec.Template.Spec.Containers[0].Image, ":1.7.9@", "@", 1)
	r := f.call("POST", "/check", map[string]any{"targets": updateTargets("web")}, 200)
	if r.Items[0].State != "blocked" || !strings.Contains(r.Items[0].Reason, "version") {
		t.Fatal("a digest alone cannot establish a current version")
	}
}

func TestImageUpdateRecoveryCapacity(t *testing.T) {
	f := newUpdateFixture(t)
	q := &imageUpdateSession{imageUpdateEngine: newImageUpdateEngine(&f.server), scope: "fixture"}
	now := time.Now()
	err := q.db.Update(func(tx state.Tx) error {
		for i := range 256 {
			id := "r-" + strconv.Itoa(i)
			r := imageUpdateRecord{ID: id, Review: id, Created: now, Updated: now}
			if err := putRecord(tx, state.Meta, q.key(id), r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := imageUpdateRecord{ID: "extra", Review: "extra", Created: now, Updated: now}
	if q.reserve(rec, "") == nil {
		t.Fatal("new batch consumed recovery capacity")
	}
	rec.Parent = "r-0"
	_, raw, err := q.load(rec.Parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.reserve(rec, deskDigest(raw)); err != nil {
		t.Fatal("cannot recover at capacity", err)
	}
	parent, _, err := q.load(rec.Parent)
	if err != nil || parent.Successor != rec.ID {
		t.Fatal("lost original receipt")
	}
}

func TestImageUpdateDuringStackWrite(t *testing.T) {
	f := newUpdateFixture(t, "web")
	in := f.confirm("update", "", "web")
	f.server.Desk.lifecycleWrites.Lock()
	f.call("POST", "/apply", in, 409)
	f.server.Desk.lifecycleWrites.Unlock()
	if f.writes != 0 {
		t.Fatal("image patch interleaved with a stack operation")
	}
	f.call("POST", "/apply", in, 200)
	if f.writes != 1 {
		t.Fatal("unable to continue reviewed update after stack write")
	}
	sf := newStackFixture(t)
	intent := sf.review(client.StackRequest{Draft: stackTestDraft(t)}, "new")
	sf.s.Desk.lifecycleWrites.Lock()
	sf.call("POST", "apply", intent, 409)
	sf.s.Desk.lifecycleWrites.Unlock()
	if len(sf.writes) != 0 {
		t.Fatal("stack write interleaved with an image operation")
	}
}
