package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const (
	longhornTestAPI    = "/api/v1/storage/longhorn"
	longhornTestGroup  = "/apis/longhorn.io/v1beta2"
	longhornTestPath   = longhornTestGroup + "/namespaces/longhorn-system"
	longhornTestVolume = `{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","metadata":{"name":"pvc-1","namespace":"longhorn-system","uid":"volume-1","creationTimestamp":"2025-01-01T00:00:00Z"},"spec":{"size":"1073741824","numberOfReplicas":2,"dataEngine":"v1","fromBackup":"fixture-private"},"status":{"actualSize":0,"robustness":"healthy","state":"attached","currentNodeID":"node-a","lastBackup":"backup-1","lastBackupAt":"2025-01-01T00:12:00Z","kubernetesStatus":{"namespace":"lab","pvcName":"data","pvName":"pv-1"},"conditions":[{"type":"Scheduled","status":"False","message":"fixture-private"}]}}`
	longhornTestPVC    = `{"apiVersion":"v1","kind":"PersistentVolumeClaim","metadata":{"name":"data","namespace":"lab","uid":"claim-1","creationTimestamp":"2025-01-01T00:00:00Z"},"spec":{"volumeName":"pv-1"},"status":{"phase":"Bound"}}`
	longhornTestPV     = `{"apiVersion":"v1","kind":"PersistentVolume","metadata":{"name":"pv-1","uid":"pv-uid","creationTimestamp":"2025-01-01T00:00:00Z"},"spec":{"claimRef":{"name":"data","namespace":"lab","uid":"claim-1"},"csi":{"driver":"driver.longhorn.io","volumeHandle":"pvc-1","volumeAttributes":{"private":"fixture-private"}}},"status":{"phase":"Bound"}}`
)

func longhornTestRequest(up *httptest.Server, mode, role string, allAdmins bool, path string) *httptest.ResponseRecorder {
	s := &Server{Mode: mode, Managed: &Managed{namespaces: []string{"lab"}, allAdmins: allAdmins}, Cluster: &kube.Connection{Base: up.URL}}
	mux := http.NewServeMux()
	s.registerStorageProvider(func(pattern string, _ bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(w, r, up.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "test", role: role}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func longhornTestDiscovery(w http.ResponseWriter) {
	fmt.Fprint(w, `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"volumes","kind":"Volume","namespaced":true,"verbs":["get","list"]},{"name":"nodes","kind":"Node","namespaced":true,"verbs":["list"]},{"name":"replicas","kind":"Replica","namespaced":true,"verbs":["list"]},{"name":"backups","kind":"Backup","namespaced":true,"verbs":["list"]}]}`)
}

func TestLonghornInventoryStates(t *testing.T) {
	for _, tt := range []struct {
		status int
		want   string
	}{{404, "missing"}, {403, "denied"}, {200, "available"}} {
		t.Run(tt.want, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/apis/longhorn.io":
					certTestError(w, http.StatusNotFound, "fixture")
				case longhornTestGroup:
					if tt.status != 200 {
						certTestError(w, tt.status, "fixture")
						return
					}
					longhornTestDiscovery(w)
				case longhornTestPath + "/volumes":
					if r.URL.Query().Get("limit") != "100" {
						t.Errorf("missing upstream limit: %s", r.URL)
					}
					fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"VolumeList","items":[%s]}`, longhornTestVolume)
				case longhornTestPath + "/nodes":
					fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"NodeList","items":[{"apiVersion":"longhorn.io/v1beta2","kind":"Node","metadata":{"name":"node-a","namespace":"longhorn-system","uid":"node-1"},"spec":{"disks":{"disk-one":{"storageReserved":200,"path":"fixture-private"}}},"status":{"diskStatus":{"disk-one":{"storageMaximum":1000,"storageAvailable":500,"storageScheduled":650}}}}]}`)
				default:
					t.Errorf("unexpected upstream path %s", r.URL)
					w.WriteHeader(http.StatusInternalServerError)
				}
			}))
			defer up.Close()
			got := longhornTestRequest(up, "local", "", false, longhornTestAPI)
			if got.Code != 200 || !strings.Contains(got.Body.String(), `"state":"`+tt.want+`"`) || strings.Contains(got.Body.String(), "fixture-private") {
				t.Fatalf("unexpected inventory: %d %s", got.Code, got.Body)
			}
			if tt.status == 200 && (!strings.Contains(got.Body.String(), `"actualBytes":0`) || !strings.Contains(got.Body.String(), `"availableBytes":500`)) {
				t.Fatalf("missing observed zero or physical capacity: %s", got.Body)
			}
		})
	}
}

func TestLonghornScopedDetailRejectsReboundClaim(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/longhorn.io":
			certTestError(w, http.StatusNotFound, "fixture")
		case longhornTestGroup:
			longhornTestDiscovery(w)
		case longhornTestPath + "/volumes/pvc-1":
			fmt.Fprint(w, longhornTestVolume)
		case "/api/v1/namespaces/lab/persistentvolumeclaims/data":
			fmt.Fprint(w, strings.Replace(longhornTestPVC, "claim-1", "replacement", 1))
		case "/api/v1/persistentvolumes/pv-1":
			fmt.Fprint(w, longhornTestPV)
		default:
			t.Errorf("read related diagnostics before proving the binding: %s", r.URL)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer up.Close()
	got := longhornTestRequest(up, "managed", "operator", false, longhornTestAPI+"/pvc-1?namespace=lab")
	if got.Code != http.StatusNotFound {
		t.Fatalf("unexpected response: %d %s", got.Code, got.Body)
	}
}

func TestLonghornMetricsRejectsUnauthorizedBeforeAnyLookup(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request %s", r.URL)
		w.WriteHeader(500)
	}))
	defer up.Close()
	for _, mode := range []string{"token", "managed", "proxy-viewer"} {
		got := longhornTestRequest(up, mode, "administrator", false, longhornTestAPI+"/pvc-1/metrics?uid=volume-1")
		if got.Code != http.StatusForbidden {
			t.Fatalf("%s: %d %s", mode, got.Code, got.Body)
		}
	}
}

func TestLonghornDetailProjectsCurrentRelatedRecords(t *testing.T) {
	const (
		replica = `{"apiVersion":"longhorn.io/v1beta2","kind":"Replica","metadata":{"namespace":"longhorn-system","name":"replica-1","uid":"replica-uid","labels":{"longhornvolume":"pvc-1"},"ownerReferences":[{"apiVersion":"longhorn.io/v1beta2","kind":"Volume","name":"pvc-1","uid":"volume-1"}]},"spec":{"volumeName":"pvc-1","nodeID":"node-b","diskID":"disk-1","diskPath":"fixture-private","healthyAt":"2025-01-01T00:01:00Z"},"status":{"currentState":"running","ip":"fixture-private"}}`
		backup  = `{"apiVersion":"longhorn.io/v1beta2","kind":"Backup","metadata":{"namespace":"longhorn-system","name":"backup-1","uid":"backup-uid","creationTimestamp":"2025-01-01T00:10:00Z","labels":{"backup-volume":"pvc-1","backup-target":"default"}},"status":{"volumeName":"pvc-1","backupTargetName":"default","volumeCreated":"2025-01-01T00:10:00Z","snapshotCreatedAt":"2025-01-01T00:12:00Z","backupCreatedAt":"2025-01-01T00:12:04Z","state":"Completed","progress":100,"url":"fixture-private","error":"fixture-private"}}`
	)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			longhornTestDiscovery(w)
		case longhornTestPath + "/volumes/pvc-1":
			fmt.Fprint(w, strings.Replace(longhornTestVolume, `"dataEngine":"v1"`, `"dataEngine":"v1","backupTargetName":"default"`, 1))
		case "/api/v1/namespaces/lab/persistentvolumeclaims/data":
			fmt.Fprint(w, longhornTestPVC)
		case "/api/v1/persistentvolumes/pv-1":
			fmt.Fprint(w, longhornTestPV)
		case longhornTestPath + "/replicas":
			if r.URL.Query().Get("labelSelector") != "longhornvolume=pvc-1" {
				t.Errorf("unexpected replica selector %s", r.URL)
			}
			stale := strings.ReplaceAll(strings.Replace(replica, `"replica-1"`, `"replica-obsolete"`, 1), "volume-1", "older-uid")
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"ReplicaList","items":[%s,%s]}`, replica, stale)
		case longhornTestPath + "/backups":
			if r.URL.Query().Get("labelSelector") != "backup-target=default,backup-volume=pvc-1" {
				t.Errorf("unexpected backup selector %s", r.URL)
			}
			// The backup CR may be resynchronised after a same-name replacement.
			old := strings.NewReplacer("backup-1", "backup-obsolete", "2025-01-01T00:12", "2024-01-01T00:12", "2025-01-01T00:10:00Z", "2024-01-01T00:10:00Z").Replace(backup)
			old = strings.Replace(old, "2024-01-01T00:10:00Z", "2025-02-01T00:10:00Z", 1)
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"BackupList","items":[%s,%s]}`, backup, old)
		default:
			t.Errorf("unexpected path %s", r.URL)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer up.Close()
	got := longhornTestRequest(up, "managed", "operator", false, longhornTestAPI+"/pvc-1?namespace=lab")
	body := got.Body.String()
	for _, expected := range []string{`"bindingState":"bound"`, `"name":"replica-1"`, `"name":"backup-1"`, `"schedulable":"False"`, `"metricsAllowed":false`} {
		if got.Code != http.StatusOK || !strings.Contains(body, expected) {
			t.Fatalf("missing %s: %d %s", expected, got.Code, body)
		}
	}
	for _, forbidden := range []string{"fixture-private", "obsolete"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("unexpected field: %s", body)
		}
	}
}

func TestLonghornScopedInventoryJoinsOnlyCurrentClaimIdentities(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			longhornTestDiscovery(w)
		case "/api/v1/namespaces/lab/persistentvolumeclaims":
			otherClaim := strings.ReplaceAll(strings.ReplaceAll(longhornTestPVC, "claim-1", "replacement-claim"), "pv-1", "pv-2")
			otherClaim = strings.Replace(otherClaim, `"data"`, `"older-data"`, 1)
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PersistentVolumeClaimList","items":[%s,%s]}`, longhornTestPVC, otherClaim)
		case "/api/v1/persistentvolumes":
			old := strings.NewReplacer("claim-1", "old-claim", "pv-1", "pv-2", "pvc-1", "old-volume", `"data"`, `"older-data"`).Replace(longhornTestPV)
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PersistentVolumeList","items":[%s,%s]}`, longhornTestPV, old)
		case longhornTestPath + "/volumes":
			old := strings.NewReplacer("pv-1", "pv-2", "pvc-1", "old-volume", "volume-1", "old-volume-uid", `"data"`, `"older-data"`).Replace(longhornTestVolume)
			other := strings.NewReplacer("pvc-1", "other-volume", "volume-1", "other-volume-uid", "lab", "other").Replace(longhornTestVolume)
			fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"VolumeList","items":[%s,%s,%s]}`, longhornTestVolume, old, other)
		default:
			t.Errorf("unexpected path (capacity and other namespaces are outside scope): %s", r.URL)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer up.Close()
	got := longhornTestRequest(up, "managed", "operator", false, longhornTestAPI+"?namespace=lab")
	if got.Code != 200 || !strings.Contains(got.Body.String(), `"name":"pvc-1"`) ||
		strings.Contains(got.Body.String(), "older-data") || strings.Contains(got.Body.String(), "other-volume") ||
		strings.Contains(got.Body.String(), `"capacity"`) {
		t.Fatalf("unexpected scoped inventory: %d %s", got.Code, got.Body)
	}
}

func TestLonghornEmptyBindingProbe(t *testing.T) {
	for _, tt := range []struct {
		name       string
		status     int
		item, want string
	}{
		{"available", 200, longhornTestVolume, "available"},
		{"denied", 403, "", "denied"},
		{"missing", 404, "", "missing"},
		{"malformed", 200, `{"kind":"Node"}`, "unavailable"},
		{"null items", 200, "", "unavailable"},
		{"oversized", 200, longhornTestVolume + "," + longhornTestVolume, "unavailable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var probes atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case longhornTestGroup:
					longhornTestDiscovery(w)
				case "/api/v1/namespaces/lab/persistentvolumeclaims":
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolumeClaimList","items":[]}`)
				case longhornTestPath + "/volumes":
					if probes.Add(1) != 1 || r.URL.Query().Get("limit") != "1" || r.URL.Query().Get("continue") != "" {
						t.Errorf("unexpected probe %s", r.URL)
					}
					if tt.status != 200 {
						certTestError(w, tt.status, "fixture")
						return
					}
					if tt.name == "null items" {
						fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"VolumeList","items":null}`)
						return
					}
					fmt.Fprintf(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"VolumeList","metadata":{"continue":"more"},"items":[%s]}`, tt.item)
				default:
					t.Errorf("unexpected upstream %s", r.URL)
					w.WriteHeader(500)
				}
			}))
			defer up.Close()
			got := longhornTestRequest(up, "managed", "operator", false, longhornTestAPI+"?namespace=lab")
			if probes.Load() != 1 || got.Code != 200 || !strings.Contains(got.Body.String(), `"state":"`+tt.want+`"`) || !strings.Contains(got.Body.String(), `"items":[]`) || strings.Contains(got.Body.String(), "pvc-1") {
				t.Fatalf("probes=%d response=%d %s", probes.Load(), got.Code, got.Body)
			}
		})
	}
}
