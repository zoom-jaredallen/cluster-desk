package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const recoveryStore = "s3://fixture@region/private"
const recoverySource = recoveryStore + "?backup=point&volume=orders"

type lhRecoveryFixture struct {
	t                                                *testing.T
	mu                                               sync.Mutex
	calls                                            []string
	target, revision, source, state, size, reference string
	unavailable, occupied, reject, deleting, absent  bool
	bodies                                           []map[string]any
	changeAfterReview                                bool
}

func newLHRecoveryFixture(t *testing.T) *lhRecoveryFixture {
	return &lhRecoveryFixture{t: t, target: recoveryStore + "/", revision: "6", source: recoverySource, state: "Completed", size: "8589934592"}
}

func (f *lhRecoveryFixture) object(kind, name string) *u.Unstructured {
	obj := &u.Unstructured{Object: map[string]any{
		"apiVersion": "longhorn.io/v1beta2", "kind": lhCollections[kind].kind,
		"metadata": map[string]any{"namespace": "longhorn-system", "name": name, "uid": "uid-" + name, "resourceVersion": "10"},
		"spec":     map[string]any{"backupTargetName": "store", "futureField": "keep"},
	}}
	switch kind {
	case "backuptargets":
		obj.SetResourceVersion(f.revision)
		obj.Object["spec"] = map[string]any{"backupTargetURL": f.target, "futureField": "keep"}
		obj.Object["status"] = map[string]any{"available": !f.unavailable}
		if f.deleting {
			now := meta.Now()
			obj.SetDeletionTimestamp(&now)
		}
	case "backups":
		obj.Object["status"] = map[string]any{"state": f.state, "volumeName": "orders", "volumeSize": f.size, "backupTargetName": "store", "url": f.source}
	}
	return obj
}

func (f *lhRecoveryFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	if r.URL.Path == longhornTestGroup {
		var resources []meta.APIResource
		for _, kind := range []string{"backups", "backuptargets", "volumes", "backupvolumes", "backupbackingimages"} {
			resources = append(resources, meta.APIResource{Name: kind, Kind: lhCollections[kind].kind, Namespaced: true, Verbs: meta.Verbs{"get", "list", "delete"}})
		}
		enc.Encode(meta.APIResourceList{GroupVersion: "longhorn.io/v1beta2", APIResources: resources})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, longhornTestPath+"/")
	kind, name, single := strings.Cut(path, "/")
	if r.Method == "GET" {
		f.calls = append(f.calls, "GET "+path)
		if !single {
			items := []*u.Unstructured{}
			if f.reference == kind {
				items = append(items, f.object(kind, "linked"))
			}
			enc.Encode(map[string]any{"apiVersion": "longhorn.io/v1beta2", "kind": lhCollections[kind].kind + "List", "metadata": map[string]string{"resourceVersion": "9"}, "items": items})
		} else if (path == "volumes/copy" && !f.occupied) || (path == "backuptargets/store" && f.absent) {
			certTestError(w, 404, "missing")
		} else {
			enc.Encode(f.object(kind, name))
		}
		return
	}
	if r.Method == "DELETE" {
		var opts meta.DeleteOptions
		if json.NewDecoder(r.Body).Decode(&opts) != nil || opts.Preconditions == nil || opts.Preconditions.UID == nil || string(*opts.Preconditions.UID) != "uid-"+name || opts.Preconditions.ResourceVersion == nil || *opts.Preconditions.ResourceVersion != f.object(kind, name).GetResourceVersion() {
			f.t.Error("missing delete preconditions")
		}
		if slices.Equal(opts.DryRun, []string{"All"}) {
			f.calls = append(f.calls, "PREVIEW "+path)
			if f.reject {
				certTestError(w, 403, "admission denied")
				return
			}
		} else {
			f.calls = append(f.calls, "DELETE "+path)
		}
	} else {
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			f.t.Error("missing manager body")
		}
		f.bodies = append(f.bodies, body)
		f.calls = append(f.calls, r.Method+" "+strings.TrimPrefix(r.URL.RequestURI(), "/api/v1/namespaces/longhorn-system/services/http:longhorn-backend:9500/proxy/v1/"))
	}
	fmt.Fprint(w, "{}")
}

func (f *lhRecoveryFixture) exercise(key string, in client.LonghornIntent, deny int) {
	t := f.t
	t.Helper()
	up := httptest.NewServer(f)
	defer up.Close()
	s := Server{Desk: lhTestDesk(t, t.TempDir()+"/desk.db"), Mode: "local", Writes: true, Cluster: &kube.Connection{Base: up.URL}}
	send := func(status int) client.StorageChangeResult {
		t.Helper()
		body, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", lhPath+key, bytes.NewReader(body))
		r.SetPathValue("collection", key)
		w := httptest.NewRecorder()
		if err := s.lhChange(w, r, up.Client()); err != nil {
			fail(w, err)
		}
		var result client.StorageChangeResult
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &result) != nil || strings.Contains(w.Body.String(), "fixture@") != (status == 202 && in.Action == "revealBackupURL") {
			t.Fatalf("unexpected status or disclosure for %s: got %d, want %d", in.Action, w.Code, status)
		}
		return result
	}
	if deny != 0 {
		send(deny)
		return
	}
	preview := send(200)
	if preview.Expires == nil || preview.Token == "" {
		t.Fatal("missing review")
	}
	in.Confirm = &client.StorageConfirm{Name: in.Name, Expires: *preview.Expires, Token: preview.Token}
	if f.changeAfterReview {
		f.mu.Lock()
		f.revision = "7"
		f.mu.Unlock()
		send(409)
		return
	}
	send(202)
}

func recoveryPermissions(t *testing.T) {
	t.Helper()
	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "volumes,protection,maintenance")
	t.Setenv("CLUSTERDESK_LONGHORN_DESTRUCTIVE", "true")
}

func TestLonghornRecoveryOperations(t *testing.T) {
	recoveryPermissions(t)
	volume := map[string]string{"name": "copy", "numberOfReplicas": "3", "dataEngine": "v1", "accessMode": "rwo"}
	target := map[string]string{"backupTargetURL": recoveryStore, "credentialSecret": "reference", "pollInterval": "5m"}
	restored := func(standby bool) map[string]any {
		return map[string]any{"name": "copy", "numberOfReplicas": float64(3), "dataEngine": "v1", "accessMode": "rwo", "fromBackup": recoverySource, "standby": standby, "size": "8589934592"}
	}
	store := map[string]any{"name": "store", "backupTargetURL": recoveryStore, "credentialSecret": "reference", "pollInterval": "300"}
	const check = "GET backuptargets/store"
	for _, c := range []struct {
		key, name, action string
		values            map[string]string
		reads             []string
		write             string
		body              map[string]any
	}{
		{"backuptargets", "store", "create", target, nil, "POST backuptargets", store},
		{"backuptargets", "store", "backupTargetUpdate", target, nil, "POST backuptargets/store?action=backupTargetUpdate", store},
		{"backuptargets", "store", "backupTargetSync", nil, nil, "POST backuptargets/store?action=backupTargetSync", map[string]any{"syncBackupTarget": true}},
		{"backuptargets", "store", "delete", nil, []string{"GET volumes", "GET backupvolumes", "GET backupbackingimages", "PREVIEW backuptargets/store"}, "DELETE backuptargets/store", nil},
		{"backupvolumes", "orders", "backupVolumeSync", nil, []string{check}, "POST backupvolumes/orders?action=backupVolumeSync", map[string]any{"syncBackupVolume": true}},
		{"backupvolumes", "orders", "delete", nil, []string{check, "PREVIEW backupvolumes/orders"}, "DELETE backupvolumes/orders", nil},
		{"backups", "point", "delete", nil, []string{check, "PREVIEW backups/point"}, "DELETE backups/point", nil},
		{"backups", "point", "restore", volume, []string{check, "GET volumes/copy"}, "POST volumes", restored(false)},
		{"backups", "point", "standby", volume, []string{check, "GET volumes/copy"}, "POST volumes", restored(true)},
		{"backups", "point", "revealBackupURL", nil, []string{check}, "", nil},
	} {
		t.Run(c.key+"/"+c.action, func(t *testing.T) {
			f := newLHRecoveryFixture(t)
			in := client.LonghornIntent{Action: c.action, Name: c.name, Values: c.values, UID: "uid-" + c.name, Revision: f.object(c.key, c.name).GetResourceVersion()}
			if c.action == "create" {
				in.UID = ""
				in.Revision = ""
				f.absent = true
			}
			f.exercise(c.key, in, 0)
			reads := append([]string{"GET " + c.key + "/" + c.name}, c.reads...)
			expected := slices.Concat(reads, reads)
			if c.write != "" {
				expected = append(expected, c.write)
			}
			if !slices.Equal(f.calls, expected) {
				t.Fatalf("calls changed: %v", f.calls)
			}
			if c.body != nil && !reflect.DeepEqual(f.bodies, []map[string]any{c.body}) {
				t.Fatal("manager request differs from plan")
			}
		})
	}
}

func TestLonghornRecoveryDenials(t *testing.T) {
	recoveryPermissions(t)
	for _, c := range []struct {
		key, name, action string
		state             func(*lhRecoveryFixture)
		status            int
		reads             []string
	}{
		{"backuptargets", "store", "create", nil, 409, nil},
		{"backuptargets", "store", "backupTargetUpdate", nil, 400, nil},
		{"backuptargets", "store", "backupTargetSync", func(f *lhRecoveryFixture) { f.revision = "7" }, 409, nil},
		{"backuptargets", "default", "delete", nil, 409, nil},
		{"backuptargets", "store", "delete", func(f *lhRecoveryFixture) { f.reference = "backupvolumes" }, 409, []string{"GET volumes", "GET backupvolumes"}},
		{"backupvolumes", "orders", "backupVolumeSync", func(f *lhRecoveryFixture) { f.unavailable = true }, 409, []string{"GET backuptargets/store"}},
		{"backupvolumes", "orders", "delete", func(f *lhRecoveryFixture) { f.deleting = true }, 409, []string{"GET backuptargets/store"}},
		{"backups", "point", "delete", func(f *lhRecoveryFixture) { f.state = "InProgress" }, 409, []string{"GET backuptargets/store"}},
		{"backups", "point", "delete", func(f *lhRecoveryFixture) { f.reject = true }, 403, []string{"GET backuptargets/store", "PREVIEW backups/point"}},
		{"backups", "point", "restore", func(f *lhRecoveryFixture) { f.occupied = true }, 409, []string{"GET backuptargets/store", "GET volumes/copy"}},
		{"backups", "point", "standby", func(f *lhRecoveryFixture) { f.size = "" }, 409, []string{"GET backuptargets/store"}},
		{"backups", "point", "revealBackupURL", func(f *lhRecoveryFixture) { f.source += "&credential=hidden" }, 409, []string{"GET backuptargets/store"}},
	} {
		t.Run(c.key+"/"+c.action, func(t *testing.T) {
			f := newLHRecoveryFixture(t)
			in := client.LonghornIntent{Action: c.action, Name: c.name, UID: "uid-" + c.name, Revision: f.object(c.key, c.name).GetResourceVersion()}
			expected := append([]string{"GET " + c.key + "/" + c.name}, c.reads...)
			switch c.action {
			case "create":
				in.UID = ""
				in.Revision = ""
				in.Values = map[string]string{"backupTargetURL": recoveryStore, "pollInterval": "10m"}
			case "backupTargetUpdate":
				in.Values = map[string]string{"backupTargetURL": recoverySource, "pollInterval": "10m"}
				expected = nil
			case "restore", "standby":
				in.Values = map[string]string{"name": "copy", "numberOfReplicas": "3", "dataEngine": "v1", "accessMode": "rwo"}
			}
			if c.state != nil {
				c.state(f)
			}
			f.exercise(c.key, in, c.status)
			if !slices.Equal(f.calls, expected) {
				t.Fatalf("unexpected requests on denial: %v", f.calls)
			}
		})
	}
}

func TestLonghornRejectedPlanIsUnchanged(t *testing.T) {
	for _, test := range []struct {
		reason string
		amend  func(*lhRecoveryFixture)
	}{
		{"wrong point", func(f *lhRecoveryFixture) { f.source = recoveryStore + "?backup=wrong&volume=orders" }},
		{"different store", func(f *lhRecoveryFixture) { f.target = recoveryStore + "-other" }},
		{"missing store", func(f *lhRecoveryFixture) { f.target = "" }},
		{"unexpected query", func(f *lhRecoveryFixture) { f.source += "&credential=hidden" }},
		{"unfinished", func(f *lhRecoveryFixture) { f.state = "InProgress" }},
		{"missing size", func(f *lhRecoveryFixture) { f.size = "" }},
		{"unavailable", func(f *lhRecoveryFixture) { f.unavailable = true }},
	} {
		for _, action := range []string{"restore", "standby", "revealBackupURL"} {
			t.Run(test.reason+"/"+action, func(t *testing.T) {
				f := newLHRecoveryFixture(t)
				test.amend(f)
				f.assertRejected(t, "backups", action)
			})
		}
	}
	t.Run("admission", func(t *testing.T) {
		f := newLHRecoveryFixture(t)
		f.reject = true
		f.assertRejected(t, "backups", "delete")
	})
	t.Run("catalog", func(t *testing.T) {
		f := newLHRecoveryFixture(t)
		f.unavailable = true
		f.assertRejected(t, "backupvolumes", "backupVolumeSync")
	})
}

func (f *lhRecoveryFixture) assertRejected(t *testing.T, key, action string) {
	up := httptest.NewServer(f)
	defer up.Close()
	q := longhornRequest{ctx: t.Context(), providerNamespace: "longhorn-system", c: kube.NewClients(up.URL, up.Client())}
	p := lhPlan{longhornRequest: q, path: key, action: action, body: map[string]any{"name": "copy"}, versions: []string{"existing"}}
	in := client.LonghornIntent{Name: "point", Action: action}
	obj := f.object(key, in.Name)
	before := obj.DeepCopy()
	err := p.resolve(key, in, obj)
	if err == nil {
		t.Fatal("accepted invalid recovery")
	}
	if p.path != key || !slices.Equal(p.versions, []string{"existing"}) || p.apply != nil || !reflect.DeepEqual(p.body, map[string]any{"name": "copy"}) || !reflect.DeepEqual(obj, before) {
		t.Fatal("rejection altered the plan or source")
	}
	expected := []string{"GET backuptargets/store"}
	if action == "delete" {
		expected = append(expected, "PREVIEW backups/point")
	}
	if !slices.Equal(f.calls, expected) {
		t.Fatal("unexpected calls on rejection", f.calls)
	}
}

func TestLonghornRecoveryTargetRevisionChanged(t *testing.T) {
	recoveryPermissions(t)
	f := newLHRecoveryFixture(t)
	f.changeAfterReview = true
	in := client.LonghornIntent{Action: "restore", Name: "point", UID: "uid-point", Revision: "10", Values: map[string]string{"name": "copy", "numberOfReplicas": "3", "dataEngine": "v1", "accessMode": "rwo"}}
	f.exercise("backups", in, 0)
	reads := []string{"GET backups/point", "GET backuptargets/store", "GET volumes/copy"}
	if !slices.Equal(f.calls, slices.Concat(reads, reads)) {
		t.Fatalf("unexpected requests after a target revision change: %v", f.calls)
	}
}
