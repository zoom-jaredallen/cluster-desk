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

func TestLonghornSnapshotBackupReview(t *testing.T) {
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "protection")

	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "true")
	for _, scenario := range []string{"unchanged", "poll requested", "poll completed", "volume accounting", "poll and writes"} {
		t.Run(scenario, func(t *testing.T) {
			var writes atomic.Int64
			var step atomic.Value
			step.Store("unchanged")
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				i := step.Load().(string)
				switch r.URL.Path {
				case longhornTestGroup:
					fmt.Fprint(w, `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"volumes","kind":"Volume","namespaced":true,"verbs":["get"]},{"name":"snapshots","kind":"Snapshot","namespaced":true,"verbs":["get"]},{"name":"backuptargets","kind":"BackupTarget","namespaced":true,"verbs":["get"]}]}`)
				case longhornTestPath + "/snapshots/point":
					snapshot := `{"apiVersion":"longhorn.io/v1beta2","kind":"Snapshot","metadata":{"name":"point","namespace":"longhorn-system","uid":"snap","resourceVersion":"10","ownerReferences":[{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","name":"disk","uid":"owner"}]},"spec":{"volume":"disk"},"status":{"readyToUse":true,"size":123}}`
					if i == "snapshot revision" {
						snapshot = strings.Replace(snapshot, `"10"`, `"11"`, 1)
					}
					fmt.Fprint(w, snapshot)
				case longhornTestPath + "/volumes/disk":
					volume := `{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","metadata":{"name":"disk","namespace":"longhorn-system","uid":"owner","resourceVersion":"11"},"spec":{"size":"268435456","backupTargetName":"store"},"status":{"state":"attached","robustness":"healthy","actualSize":4096}}`
					if i == "volume accounting" || i == "poll and writes" {
						volume = strings.Replace(strings.Replace(volume, "4096", "8192", 1), `"11"`, `"12"`, 1)
					}
					switch i {
					case "health":
						volume = strings.Replace(volume, "healthy", "degraded", 1)
					case "owner UID":
						volume = strings.Replace(volume, "owner", "different", 1)
					case "volume policy":
						volume = strings.Replace(volume, "268435456", "536870912", 1)
					}
					fmt.Fprint(w, volume)
				case longhornTestPath + "/backuptargets/store":
					target := `{"apiVersion":"longhorn.io/v1beta2","kind":"BackupTarget","metadata":{"namespace":"longhorn-system","uid":"target","name":"store","resourceVersion":"6"},"spec":{"backupTargetURL":"s3://one@test/","credentialSecret":"key"},"status":{"available":true,"lastSyncedAt":"2026-12-18T05:00:00Z"}}`
					if i == "poll requested" || i == "poll and writes" {
						target = strings.Replace(target, `"resourceVersion":"6"`, `"resourceVersion":"8","generation":2`, 1)
						target = strings.Replace(target, `"spec":{`, `"spec":{"syncRequestedAt":"2026-12-18T05:01:00Z",`, 1)
					}
					if i == "poll completed" || i == "poll and writes" {
						target = strings.Replace(strings.Replace(target, "05:00", "05:01", 1), `"6"`, `"7"`, 1)
					}
					switch i {
					case "target UID":
						target = strings.Replace(target, `"target"`, `"different"`, 1)
					case "destination":
						target = strings.Replace(target, "one@test", "two@test", 1)
					case "credentials":
						target = strings.Replace(target, `"key"`, `"other"`, 1)
					case "unavailable":
						target = strings.Replace(target, "true", "false", 1)
					case "deleting":
						target = strings.Replace(target, `"metadata":{`, `"metadata":{"deletionTimestamp":"2026-12-18T05:00:05Z",`, 1)
					}
					fmt.Fprint(w, target)
				case "/api/v1/namespaces/longhorn-system/services/http:longhorn-backend:9500/proxy/v1/volumes/disk":
					var body map[string]string
					if r.Method != "POST" || r.URL.RawQuery != "action=snapshotBackup" || json.NewDecoder(r.Body).Decode(&body) != nil || body["name"] != "point" || body["backupMode"] != "full" {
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
			in := client.LonghornIntent{Action: "snapshotBackup", Name: "point", UID: "snap", Revision: "10", Values: map[string]string{"backupMode": "full"}}
			send := func(want int) client.StorageChangeResult {
				t.Helper()
				b, _ := json.Marshal(in)
				r := httptest.NewRequest("POST", lhPath+"snapshots", bytes.NewReader(b))
				r.SetPathValue("collection", "snapshots")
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
			review := send(200)
			in.Confirm = &client.StorageConfirm{Name: in.Name, Token: review.Token, Expires: *review.Expires}

			if scenario == "unchanged" {
				// A stale or unsafe confirmation must neither reach the manager nor consume the review.
				for _, change := range []string{"snapshot revision", "health", "owner UID", "volume policy", "target UID", "destination", "credentials", "unavailable", "deleting"} {
					t.Log(change)
					step.Store(change)
					send(409)
				}
				if writes.Load() != 0 {
					t.Fatal("unsafe manager write")
				}
			}
			step.Store(scenario)
			send(202)
			send(409)
			if writes.Load() != 1 {
				t.Fatal(writes.Load())
			}
		})
	}
}
