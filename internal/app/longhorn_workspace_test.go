package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const lhPath = "/api/v1/storage/longhorn-ops/"

func lhTestDesk(t *testing.T, path string) *Desk {
	t.Helper()
	d, _, err := OpenDesk(path, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestLonghornWorkspaceIsolation(t *testing.T) {
	var calls atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			longhornTestDiscovery(w)
		case longhornTestPath + "/replicas":
			fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"ReplicaList","items":[{"apiVersion":"longhorn.io/v1beta2","kind":"Replica","metadata":{"name":"copy","namespace":"longhorn-system","uid":"r","resourceVersion":"2","ownerReferences":[{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","uid":"owner-uid","name":"disk"}]},"spec":{"nodeID":"edge-03","volumeName":"disk","diskPath":"fixture-private"},"status":{"currentState":"stopped","ip":"fixture-private"}}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	for _, tc := range []struct {
		mode, role, path string
		want             int
	}{
		{"managed", "viewer", "replicas", 403}, {"local", "", "secrets", 400}, {"local", "", "replicas?namespace=lab", 403}, {"local", "", "replicas", 200}} {
		got := longhornTestRequest(up, tc.mode, tc.role, false, lhPath+tc.path)
		if got.Code != tc.want || strings.Contains(got.Body.String(), "fixture-private") {
			t.Fatalf("%s %d %s", tc.path, got.Code, got.Body.String())
		}
		if tc.want == 200 && (!strings.Contains(got.Body.String(), "owner-uid") || !strings.Contains(got.Body.String(), "edge-03")) {
			t.Fatal(got.Body.String())
		}
		if tc.want != 200 && calls.Load() != 0 {
			t.Fatal("unauthorized upstream read")
		}
	}
}

func TestLonghornChangeReview(t *testing.T) {
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "volumes,protection,maintenance")
	t.Setenv("CLUSTERDESK_LONGHORN_DESTRUCTIVE", "false")
	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "true")
	var writes, rv atomic.Int64
	rv.Store(1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			longhornTestDiscovery(w)
		case longhornTestPath + "/volumes/orders":
			size := "1073741824"
			if rv.Load() == 3 {
				size = "2147483648"
			}
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","metadata":{"name":"orders","namespace":"longhorn-system","uid":"volume-1","resourceVersion":"%d"},"spec":{"size":"%s","dataEngine":"v1"},"status":{"expansionRequired":false}}`, rv.Load(), size)
		case "/api/v1/namespaces/longhorn-system/services/http:longhorn-backend:9500/proxy/v1/volumes/orders":
			var body map[string]string
			if r.Method != "POST" || r.URL.RawQuery != "action=expand" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["size"] != "2Gi" {
				t.Errorf("unexpected request %v %v", r.URL, body)
			}
			writes.Add(1)
			fmt.Fprint(w, "{}")
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	s := &Server{Desk: lhTestDesk(t, t.TempDir()+"/desk.db"), Mode: "local", Writes: true, Cluster: &kube.Connection{Base: up.URL}}
	in := client.LonghornIntent{Action: "expand", Name: "orders", UID: "volume-1", Revision: "1", Values: map[string]string{"size": "2Gi"}}
	send := func(want int) client.StorageChangeResult {
		t.Helper()
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", lhPath+"volumes", bytes.NewReader(b))
		r.SetPathValue("collection", "volumes")
		w := httptest.NewRecorder()
		if err := s.lhChange(w, r, up.Client()); err != nil {
			fail(w, err)
		}
		if w.Code != want {
			t.Fatalf("want %d, got %d %s", want, w.Code, w.Body)
		}
		var out client.StorageChangeResult
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	s.Writes = false
	send(403)
	s.Writes = true
	in.Action = "delete"
	send(403)
	in.Action = "expand"
	in.Values["size"] = "1Gi"
	send(409)
	in.Values["size"] = "2Gi"
	in.Values["url"] = "other"
	send(400)
	delete(in.Values, "url")
	review := send(200)
	if review.State != "review" || review.Expires == nil {
		t.Fatal(review)
	}
	in.Confirm = &client.StorageConfirm{Name: in.Name, Token: review.Token, Expires: *review.Expires}
	rv.Store(2)
	send(409)
	rv.Store(1)
	in.Values["size"] = "3Gi"
	send(409)
	in.Values["size"] = "2Gi"
	if writes.Load() != 0 {
		t.Fatal("write before confirmation")
	}
	if send(202).State != "accepted" {
		t.Fatal("not accepted")
	}
	send(409)
	if writes.Load() != 1 {
		t.Fatal(writes.Load())
	}
	dbPath := s.Desk.path
	s.Desk.Close()
	s.Desk = lhTestDesk(t, dbPath)
	read := func(want string) {
		t.Helper()
		r := httptest.NewRequest("GET", lhPath+"tasks", nil)
		r.SetPathValue("collection", "tasks")
		w := httptest.NewRecorder()
		if err := s.lhCollection(w, r, up.Client()); err != nil {
			t.Fatal(err)
		}
		var tasks client.LonghornCollection
		if json.Unmarshal(w.Body.Bytes(), &tasks) != nil || len(tasks.Items) != 1 || tasks.Items[0].Fields["state"] != want || tasks.Items[0].Name != "orders" {
			t.Fatal(w.Body.String())
		}
	}
	rv.Store(2)
	read("Pending")
	rv.Store(3)
	read("Observed")
	if writes.Load() != 1 {
		t.Fatal("replayed a write during recovery")
	}
}

func TestLonghornRecoveryProtectsSource(t *testing.T) {
	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "volumes,protection,maintenance")
	var writes atomic.Int64
	var available atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			fmt.Fprint(w, `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"volumes","kind":"Volume","namespaced":true,"verbs":["get"]},{"name":"backups","kind":"Backup","namespaced":true,"verbs":["get"]},{"name":"backuptargets","kind":"BackupTarget","namespaced":true,"verbs":["get"]}]}`)
		case longhornTestPath + "/backups/point":
			fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"Backup","metadata":{"namespace":"longhorn-system","uid":"uid","name":"point","resourceVersion":"10"},"status":{"state":"Completed","volumeName":"orders","volumeSize":"8589934592","backupTargetName":"store","url":"s3://fixture-private.example/store?backup=point&volume=orders"}}`)
		case longhornTestPath + "/backuptargets/store":
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"BackupTarget","metadata":{"namespace":"longhorn-system","uid":"target","name":"store","resourceVersion":"6"},"spec":{"backupTargetURL":"s3://fixture-private.example/store"},"status":{"available":%t}}`, available.Load())
		case longhornTestPath + "/volumes/copy":
			certTestError(w, 404, "missing")
		case "/api/v1/namespaces/longhorn-system/services/http:longhorn-backend:9500/proxy/v1/volumes":
			var body map[string]any
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body["name"] != "copy" || body["fromBackup"] != "s3://fixture-private.example/store?backup=point&volume=orders" || body["standby"] != false || body["size"] != "8589934592" {
				t.Error("unexpected recovery payload")
			}
			writes.Add(1)
			fmt.Fprint(w, "{}")
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	s := &Server{Desk: lhTestDesk(t, t.TempDir()+"/desk.db"), Mode: "local", Writes: true, Cluster: &kube.Connection{Base: up.URL}}
	in := client.LonghornIntent{Action: "restore", Name: "point", UID: "uid", Revision: "10", Values: map[string]string{"name": "copy", "numberOfReplicas": "3", "dataEngine": "v1", "accessMode": "rwo"}}
	send := func(status int) client.StorageChangeResult {
		t.Helper()
		body, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", lhPath+"backups", bytes.NewReader(body))
		r.SetPathValue("collection", "backups")
		w := httptest.NewRecorder()
		if err := s.lhChange(w, r, up.Client()); err != nil {
			fail(w, err)
		}
		revealed := in.Action == "revealBackupURL" && status == 202
		if w.Code != status || strings.Contains(w.Body.String(), "fixture-private") != revealed || revealed && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected recovery response or disclosure: %d", w.Code)
		}
		var result client.StorageChangeResult
		json.Unmarshal(w.Body.Bytes(), &result)
		return result
	}
	send(409)
	available.Store(true)
	preview := send(200)
	if preview.Expires == nil || writes.Load() != 0 {
		t.Fatal("invalid preview")
	}
	in.Confirm = &client.StorageConfirm{Name: in.Name, Expires: *preview.Expires, Token: preview.Token}
	available.Store(false)
	send(409)
	available.Store(true)
	send(202)
	in = client.LonghornIntent{Action: "revealBackupURL", Name: "point", UID: "uid", Revision: "10", Values: map[string]string{}}
	t.Setenv("CLUSTERDESK_LONGHORN_DESTRUCTIVE", "false")
	send(403)
	t.Setenv("CLUSTERDESK_LONGHORN_DESTRUCTIVE", "true")
	preview = send(200)
	in.Confirm = &client.StorageConfirm{Name: in.Name, Expires: *preview.Expires, Token: preview.Token}
	send(202)
	send(409)
	if writes.Load() != 1 {
		t.Fatal("unexpected writes")
	}
}

func TestLonghornCommandsAndSettings(t *testing.T) {
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "false")
	if len(lhCommands("volumes")) > 0 {
		t.Fatal("operations enabled by default")
	}
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "volumes,protection,maintenance")
	t.Setenv("CLUSTERDESK_LONGHORN_DESTRUCTIVE", "true")
	for key := range lhCollections {
		seen := map[string]bool{}
		for _, cmd := range lhCommands(key) {
			if seen[cmd.Action] || cmd.Impact == "" || cmd.Title == "" {
				t.Fatalf("invalid action %s %s", key, cmd.Action)
			}
			seen[cmd.Action] = true
			if _, e := lhValues(cmd, map[string]string{"additional": "untrusted"}); e == nil {
				t.Fatal("unexpected field")
			}
		}
	}
	d := map[string]any{"dataEngineSpecific": true, "type": "int", "range": map[string]any{"minimum": float64(1), "maximum": float64(5)}}
	for _, value := range []string{`{"v1":"2"}`, `{"v1":"6","v2":"3"}`, `{"v2":"a","v1":"2"}`} {
		if lhSetting(d, `{"v1":"3","v2":"3"}`, value) == nil {
			t.Fatal("invalid override accepted")
		}
	}
	if err := lhSetting(d, `{"v1":"3","v2":"3"}`, `{"v1":"2","v2":"3"}`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		typ, value string
		ok         bool
	}{
		{"target", "s3://bucket@region/path", true}, {"target", "s3://user:pass@region/path", false}, {"target", "nfs://store/path?token=secret", false}, {"cron", "0 25 * * *", false}, {"cron", "0 5 * * *", true}, {"path", "/mnt/../etc", false}, {"quantity", "-1Gi", false},
	} {
		_, err := lhValues(client.LonghornCommand{Fields: []string{"field:" + tc.typ}}, map[string]string{"field": tc.value})
		if (err == nil) != tc.ok {
			t.Errorf("%s validated incorrectly", tc.typ)
		}
	}
}

func TestLonghornTransferBoundaries(t *testing.T) {
	var requests atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.Method {
		case "POST":
			file, _, e := r.FormFile("chunk")
			if e != nil {
				t.Error(e)
				return
			}
			defer file.Close()
			data, e := io.ReadAll(file)
			if e != nil || len(data) != 512 || r.URL.Query().Get("size") != "512" {
				t.Error("invalid upload")
			}
		case "GET":
			w.Header().Set("Content-Disposition", "inline")
			fmt.Fprint(w, "test disk")
		}
	}))
	defer up.Close()
	s := &Server{Cluster: &kube.Connection{Base: up.URL}}
	r := httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("0", 512)))
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("X-ClusterDesk-Longhorn", `{"name":"image","action":"upload","values":{"bytes":"513"},"confirm":{}}`)
	w := httptest.NewRecorder()
	var in client.LonghornIntent
	if lhDecode(w, r, &in) == nil {
		t.Fatal("accepted different upload length")
	}
	r.Header.Set("X-ClusterDesk-Longhorn", strings.Replace(r.Header.Get("X-ClusterDesk-Longhorn"), "513", "512", 1))
	if e := lhDecode(w, r, &in); e != nil {
		t.Fatal(e)
	}
	p := lhPlan{longhornRequest: longhornRequest{ctx: r.Context(), providerNamespace: "longhorn-system"}, path: "backingimages/image?action=upload&size=512", method: "POST"}
	if err := s.lhTransfer(w, r, up.Client(), &p, in); err != nil || w.Code != 202 {
		t.Fatal(err)
	}
	p.method = "GET"
	p.path = "backingimages/image/download"
	in.Action = "download"
	w = httptest.NewRecorder()
	if err := s.lhTransfer(w, r, up.Client(), &p, in); err != nil || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") || w.Body.String() != "test disk" {
		t.Fatal("invalid download", err)
	}
	if requests.Load() != 2 {
		t.Fatal("unexpected number of requests")
	}
}

func TestLonghornNodeReviewAdmission(t *testing.T) {
	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "volumes")
	var dry, applied atomic.Int64
	var managed atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		labels := "{}"
		if managed.Load() {
			labels = `{"kustomize.toolkit.fluxcd.io/name":"storage"}`
		}
		obj := fmt.Sprintf(`{"apiVersion":"longhorn.io/v1beta2","kind":"Node","metadata":{"labels":%s,"name":"edge","namespace":"longhorn-system","uid":"node-1","resourceVersion":"2"},"spec":{"disks":{"ssd":{"path":"/fixture-private","other":"preserve"}}},"status":{"conditions":[{"type":"Ready","status":"True"}]}}`, labels)
		switch r.URL.Path {
		case longhornTestGroup:
			fmt.Fprint(w, `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"nodes","kind":"Node","namespaced":true,"verbs":["get","list","patch"]}]}`)
		case longhornTestPath + "/nodes":
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"NodeList","items":[%s]}`, obj)
		case longhornTestPath + "/nodes/edge":
			if r.Method == "PATCH" {
				var patch struct {
					Metadata map[string]string
					Spec     map[string]any
				}
				if err := json.NewDecoder(r.Body).Decode(&patch); err != nil || patch.Metadata["resourceVersion"] != "2" || patch.Metadata["uid"] != "node-1" || len(patch.Spec) != 2 || patch.Spec["allowScheduling"] != false || patch.Spec["evictionRequested"] != true {
					t.Error("expected narrow, preconditioned patch")
				}
				if r.URL.Query().Get("dryRun") == "All" {
					dry.Add(1)
				} else {
					applied.Add(1)
				}
			}
			fmt.Fprint(w, obj)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	for _, suffix := range []string{"", "?inspect=wrong", "?inspect=edge"} {
		response := longhornTestRequest(up, "local", "", false, lhPath+"nodes"+suffix)
		if response.Code != 200 || strings.Contains(response.Body.String(), "fixture-private") != (suffix == "?inspect=edge") {
			t.Error("incorrect disk projection", suffix)
		}
	}
	s := &Server{Desk: lhTestDesk(t, t.TempDir()+"/desk.db"), Mode: "local", Writes: true, Cluster: &kube.Connection{Base: up.URL}}
	in := client.LonghornIntent{Action: "node", Name: "edge", UID: "node-1", Revision: "2", Values: map[string]string{"allowScheduling": "false", "evictionRequested": "true"}}
	send := func(status int) client.StorageChangeResult {
		t.Helper()
		body, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", lhPath+"nodes", bytes.NewReader(body))
		r.SetPathValue("collection", "nodes")
		w := httptest.NewRecorder()
		if err := s.lhChange(w, r, up.Client()); err != nil {
			fail(w, err)
		}
		if w.Code != status {
			t.Fatalf("want %d got %d %s", status, w.Code, w.Body)
		}
		var result client.StorageChangeResult
		json.Unmarshal(w.Body.Bytes(), &result)
		return result
	}
	send(403)
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "maintenance")
	preview := send(200)
	if dry.Load() != 1 || applied.Load() != 0 || preview.Expires == nil {
		t.Fatal("preview must only dry run")
	}
	in.Confirm = &client.StorageConfirm{Name: in.Name, Token: preview.Token, Expires: *preview.Expires}
	managed.Store(true)
	send(409)
	if applied.Load() != 0 {
		t.Fatal("changed externally managed node")
	}
	managed.Store(false)
	send(202)
	if dry.Load() != 2 || applied.Load() != 1 {
		t.Fatal("must revalidate before applying")
	}
}

func TestLonghornUnclaimedPVAndStandby(t *testing.T) {
	var v u.Unstructured
	if json.Unmarshal([]byte(`{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","metadata":{"uid":"copy","name":"restored"},"status":{"kubernetesStatus":{"pvName":"static-copy","pvStatus":"Available","namespace":"","pvcName":""}}}`), &v) != nil {
		t.Fatal("fixture")
	}
	row := lhProject("volumes", &v)
	if row.Fields["pv"] != "static-copy" || row.Fields["claim"] != "" {
		t.Fatal("cannot bind a new claim to the restored PV")
	}
	if projectLonghornVolume(&v).Pv != "" {
		t.Fatal("unbound PV escaped administrator view")
	}
}

func TestLonghornBackupLocation(t *testing.T) {
	const suffix = "?backup=point&volume=orders"
	for _, raw := range []string{"nfs://lab.example:/backup" + suffix, "s3://bucket@us-east-1/path" + suffix} {
		if !lhBackupLocation(raw, "point", "orders") {
			t.Error("refused expected location")
		}
	}
	for _, raw := range []string{"", "s3://name:pass@store" + suffix, "https://store" + suffix, "s3://store" + suffix + "&token=value", "s3://store" + suffix + "&volume=orders", "nfs://host" + suffix + "#token", "s3://store" + suffix + "-copy", "s3://host?backup=other&volume=orders"} {
		if lhBackupLocation(raw, "point", "orders") {
			t.Error("exposed unsupported location")
		}
	}
}

func TestLonghornBackupCatalogReusedVolume(t *testing.T) {
	// The store predates the new volume. Reimported Backup CRs all have a
	// newer Kubernetes timestamp, including the previous owner's point.
	const volume = `{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","metadata":{"namespace":"longhorn-system","name":"data","uid":"new-uid","creationTimestamp":"2026-12-17T01:00:00Z"},"spec":{"backupTargetName":"store"},"status":{"lastBackup":"latest","lastBackupAt":"2026-12-17T03:00:00Z"}}`
	point := func(name, at string) string {
		return fmt.Sprintf(`{"apiVersion":"longhorn.io/v1beta2","kind":"Backup","metadata":{"namespace":"longhorn-system","name":"%s","uid":"%s-id","creationTimestamp":"2026-12-18T00:00:00Z","labels":{"backup-volume":"data","backup-target":"store"}},"status":{"state":"Completed","volumeName":"data","backupTargetName":"store","volumeCreated":"2026-12-16T00:00:00Z","snapshotCreatedAt":"2026-12-17T%s:00Z","backupCreatedAt":"2026-12-17T%s:04Z"}}`, name, name, at, at)
	}
	latest := point("latest", "03:00")
	points := []string{point("old", "00:20"), point("boundary", "01:00"), point("first", "02:00"), latest,
		strings.Replace(point("wrong-target", "02:15"), `"backupTargetName":"store"`, `"backupTargetName":"other"`, 1),
		strings.Replace(point("foreign", "02:30"), `"backup-volume":"data"`, `"backup-volume":"foreign"`, 1),
		strings.Replace(point("invalid", "02:45"), "2026-12-17T02:45:00Z", "invalid", 1),
		strings.Replace(point("other-store", "02:55"), "2026-12-16", "2026-12-15", 1)}
	for _, tc := range []struct {
		name, source string
		matches      int
	}{
		{"current", volume, 2},
		{"inherited", strings.NewReplacer("latest", "old", "03:00:00", "00:20:00").Replace(volume), 0},
		{"missing anchor", strings.Replace(volume, "latest", "unseen", 1), 0},
		{"catalog only", "", 0},
		{"denied", "denied", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case longhornTestGroup:
					longhornTestDiscovery(w)
				case longhornTestPath + "/volumes":
					if tc.source == "denied" {
						w.WriteHeader(403)
						return
					}
					fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"VolumeList","items":[%s]}`, tc.source)
				case longhornTestPath + "/backups":
					fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"BackupList","items":[%s]}`, strings.Join(points, ","))
				default:
					t.Errorf("unexpected path %s", r.URL)
					w.WriteHeader(404)
				}
			}))
			defer up.Close()
			got := longhornTestRequest(up, "local", "", false, lhPath+"backups")
			var cat client.LonghornCollection
			if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &cat) != nil || len(cat.Items) != len(points) || cat.State != "available" {
				t.Fatalf("catalog unavailable: %s", got.Body)
			}
			matches := 0
			for _, b := range cat.Items {
				if uid := b.Fields["sourceVolumeUID"]; uid != "" {
					if uid != "new-uid" || (b.Name != "latest" && b.Name != "first") {
						t.Fatalf("incorrect source for %s: %s", b.Name, uid)
					}
					matches++
				}
			}
			if matches != tc.matches {
				t.Fatalf("got %d linked backups, want %d", matches, tc.matches)
			}
			if tc.name == "inherited" {
				got = longhornTestRequest(up, "local", "", false, lhPath+"volumes")
				if got.Code != 200 || strings.Contains(got.Body.String(), `"old"`) || strings.Contains(got.Body.String(), "00:20:00") {
					t.Fatalf("stale protection summary: %s", got.Body)
				}
			}
		})
	}
}
