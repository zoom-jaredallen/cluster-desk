package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestLonghornReplicaRemovalReview(t *testing.T) {
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "maintenance,volumes")
	t.Setenv("CLUSTERDESK_LONGHORN_DESTRUCTIVE", "true")
	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "true")
	var writes, step atomic.Int64
	replica := func(name string) string {
		return fmt.Sprintf(`{"apiVersion":"longhorn.io/v1beta2","kind":"Replica","metadata":{"namespace":"longhorn-system","name":%q,"uid":%q,"resourceVersion":"10","ownerReferences":[{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","name":"disk","uid":"owner"}]},"spec":{"volumeName":"disk","nodeID":%q,"diskID":"volume-disk","healthyAt":"2026-12-18T05:00:12Z","active":true},"status":{"currentState":"running"}}`, name, name, name)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			fmt.Fprint(w, `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"volumes","kind":"Volume","namespaced":true,"verbs":["get","list"]},{"name":"replicas","kind":"Replica","namespaced":true,"verbs":["get","list"]}]}`)
		case longhornTestPath + "/replicas/local":
			local := replica("local")
			if step.Load() == 2 {
				local = strings.Replace(local, `"resourceVersion":"10"`, `"resourceVersion":"12"`, 1)
			}
			fmt.Fprint(w, local)
		case longhornTestPath + "/volumes/disk":
			i := step.Load()
			volume := fmt.Sprintf(`{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","metadata":{"name":"disk","namespace":"longhorn-system","uid":"owner","resourceVersion":"%d"},"spec":{"size":"268435456","numberOfReplicas":3},"status":{"state":"attached","robustness":"healthy","actualSize":%d}}`, 11+i, 4096*(1+i))
			switch i {
			case 3:
				volume = strings.Replace(volume, "healthy", "degraded", 1)
			case 4:
				volume = strings.Replace(volume, `"numberOfReplicas":3`, `"numberOfReplicas":2`, 1)
			case 5:
				volume = strings.Replace(volume, `"uid":"owner"`, `"uid":"recreated"`, 1)
			}
			fmt.Fprint(w, volume)
		case longhornTestPath + "/replicas":
			remote, spare := replica("remote"), replica("spare")
			switch step.Load() {
			case 6:
				remote = strings.Replace(remote, `"uid":"remote"`, `"uid":"replacement"`, 1)
			case 7:
				remote = strings.Replace(remote, `"metadata":{`, `"metadata":{"deletionTimestamp":"2026-12-18T05:03:29Z",`, 1)
			case 8:
				remote = strings.Replace(remote, "running", "stopped", 1)
				spare = strings.Replace(spare, "running", "stopped", 1)
			case 9:
				remote = strings.Replace(remote, `"active":true`, `"active":false`, 1)
			case 10:
				remote = strings.Replace(remote, `"uid":"owner"`, `"uid":"recreated"`, 1)
			case 11:
				remote = strings.Replace(remote, `"nodeID":"remote"`, `"nodeID":"different"`, 1)
			case 12, 13, 14, 15:
				fields := map[int64][2]string{
					12: {`"diskID":"volume-disk"`, `"diskID":""`},
					13: {`"nodeID":"remote"`, `"nodeID":""`},
					14: {`"name":"disk"`, `"name":"wrong"`},
					15: {`"uid":"remote"`, `"uid":""`},
				}
				pair := fields[step.Load()]
				remote = strings.Replace(remote, pair[0], pair[1], 1)
				spare = strings.Replace(spare, "running", "stopped", 1)
			case 1:
				remote, spare = spare, remote
			}

			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"ReplicaList","items":[%s,%s,%s]}`, replica("local"), remote, spare)
		case "/api/v1/namespaces/longhorn-system/services/http:longhorn-backend:9500/proxy/v1/volumes/disk":
			var body map[string]string
			if r.Method != "POST" || r.URL.RawQuery != "action=replicaRemove" || json.NewDecoder(r.Body).Decode(&body) != nil || body["name"] != "local" {
				t.Error("unexpected manager request")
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
	in := client.LonghornIntent{Action: "replicaRemove", Name: "local", UID: "local", Revision: "10", Values: map[string]string{}}
	send := func(want int) client.StorageChangeResult {
		t.Helper()
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", lhPath+"replicas", bytes.NewReader(b))
		r.SetPathValue("collection", "replicas")
		w := httptest.NewRecorder()
		if err := s.lhChange(w, r, up.Client()); err != nil {
			fail(w, err)
		}
		if w.Code != want {
			t.Fatalf("step %d wanted %d, got %d", step.Load(), want, w.Code)
		}
		var out client.StorageChangeResult
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	for i := int64(12); i <= 14; i++ {
		step.Store(i)
		send(409)
	}
	// The shared Longhorn decoder rejects a missing UID before projection.
	step.Store(15)
	send(502)
	step.Store(0)
	review := send(200)
	in.Confirm = &client.StorageConfirm{Name: in.Name, Token: review.Token, Expires: *review.Expires}
	// None of these changes may consume the token or reach the manager.
	for i, name := range []string{"target revision", "volume health", "replica policy", "owner identity", "survivor identity", "deleting survivor", "no running survivor", "inactive survivor", "foreign owner", "moved survivor"} {
		t.Log(name)
		step.Store(int64(i + 2))
		send(409)
	}
	if writes.Load() != 0 {
		t.Fatal("unsafe manager write")
	}
	step.Store(1)
	send(202)
	send(409)
	if writes.Load() != 1 {
		t.Fatal(writes.Load())
	}
}
