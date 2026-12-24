package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func storageRequest(t *testing.T, upstream *httptest.Server, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	s := &Server{Cluster: &kube.Connection{Base: upstream.URL}}
	mux := http.NewServeMux()
	s.registerStorage(func(pattern string, write bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(&activityWriter{ResponseWriter: w}, r, upstream.Client()); err != nil {
				fail(w, err)
			}
		})
	})
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestStorageDoesNotLinkReplacementClaim(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/persistentvolumes/pv-one":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolume","metadata":{"name":"pv-one","uid":"pv-uid","resourceVersion":"3"},"spec":{"claimRef":{"namespace":"lab","name":"data","uid":"old-claim"},"csi":{"driver":"driver.longhorn.io","volumeHandle":"provider-private-handle"}},"status":{"phase":"Bound"}}`)
		case "/api/v1/namespaces/lab/persistentvolumeclaims/data":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolumeClaim","metadata":{"name":"data","namespace":"lab","uid":"new-claim","resourceVersion":"4"},"spec":{"volumeName":"pv-one"},"status":{"phase":"Bound"}}`)
		case "/apis/storage.k8s.io/v1/volumeattachments":
			fmt.Fprint(w, `{"apiVersion":"storage.k8s.io/v1","kind":"VolumeAttachmentList","items":[]}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	got := storageRequest(t, upstream, "GET", "/api/v1/storage/volumes/pv-one", "", "")
	var detail struct {
		BindingState string
		Claim        *struct{ Name string }
	}
	if err := json.Unmarshal(got.Body.Bytes(), &detail); err != nil || got.Code != 200 || detail.BindingState != "stale" || detail.Claim != nil {
		t.Fatalf("joined a replacement claim, got %d %s, err %v", got.Code, got.Body, err)
	}
}

func TestStorageRedactsDeniedInventory(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/apis/storage.k8s.io/v1/storageclasses" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		w.WriteHeader(403)
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Failure","reason":"Forbidden","code":403,"message":"PRIVATE upstream credential"}`)
	}))
	defer upstream.Close()
	got := storageRequest(t, upstream, "GET", "/api/v1/storage/classes", "", "")
	if got.Code != 200 || !strings.Contains(got.Body.String(), `"state":"denied"`) || strings.Contains(got.Body.String(), "PRIVATE") {
		t.Fatalf("unexpected inventory response %d %s", got.Code, got.Body)
	}
}

func TestStorageCreateReviewRejectsReplacedClass(t *testing.T) {
	classUID, persistent := "class-one", 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":"ns-uid","resourceVersion":"5"},"status":{"phase":"Active"}}`)
		case "/apis/storage.k8s.io/v1/storageclasses/seeded":
			fmt.Fprint(w, `{"apiVersion":"storage.k8s.io/v1","kind":"StorageClass","metadata":{"name":"seeded","uid":"seed","resourceVersion":"6"},"provisioner":"driver.longhorn.io","parameters":{"fromBackup":"PRIVATE"}}`)
		case "/apis/storage.k8s.io/v1/storageclasses/local-path":
			fmt.Fprintf(w, `{"apiVersion":"storage.k8s.io/v1","kind":"StorageClass","metadata":{"name":"local-path","uid":%q,"resourceVersion":"6"},"provisioner":"rancher.io/local-path","volumeBindingMode":"WaitForFirstConsumer","reclaimPolicy":"Delete"}`, classUID)
		case "/api/v1/namespaces/lab/persistentvolumeclaims/data":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Failure","code":404,"reason":"NotFound"}`)
		case "/api/v1/persistentvolumeclaims":
			fmt.Fprint(w, `{"kind":"PersistentVolumeClaimList","apiVersion":"v1","items":[]}`)
		case "/api/v1/namespaces/lab/persistentvolumeclaims":
			if r.Method != "POST" {
				t.Errorf("unexpected method %s", r.Method)
			}
			if r.URL.Query().Get("dryRun") != "All" {
				persistent++
			}
			var draft map[string]any
			if err := json.NewDecoder(r.Body).Decode(&draft); err != nil {
				t.Error(err)
			}
			meta, _ := draft["metadata"].(map[string]any)
			meta["uid"], meta["resourceVersion"] = "new-claim", "7"
			draft["kind"], draft["apiVersion"] = "PersistentVolumeClaim", "v1"
			json.NewEncoder(w).Encode(draft)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	const path = "/api/v1/namespaces/lab/storage/claims/change"
	const input = `{"action":"create","name":"data","storageClass":"local-path","capacity":"1Gi","accessMode":"ReadWriteOnce","volumeMode":"Filesystem"}`
	bad := storageRequest(t, upstream, "POST", path, "caller", strings.Replace(input, "local-path", "seeded", 1))
	if bad.Code != 422 || strings.Contains(bad.Body.String(), "PRIVATE") {
		t.Fatalf("unsafe preloaded class response %d", bad.Code)
	}
	got := storageRequest(t, upstream, "POST", path, "caller", input)
	var review struct {
		Token   string
		Expires int
	}
	if err := json.Unmarshal(got.Body.Bytes(), &review); got.Code != 200 || err != nil || review.Token == "" || persistent != 0 {
		t.Fatalf("expected a dry-run review, got %d %s (err %v, writes %d)", got.Code, got.Body, err, persistent)
	}
	classUID = "class-replacement"
	confirm := fmt.Sprintf(`%s,"confirm":{"name":"data","token":%q,"expires":%d}}`, strings.TrimSuffix(input, "}"), review.Token, review.Expires)
	got = storageRequest(t, upstream, "POST", path, "caller", confirm)
	if got.Code != 409 || persistent != 0 {
		t.Fatalf("applied a stale review, got %d %s, writes %d", got.Code, got.Body, persistent)
	}
}

func TestStorageAttachmentLongName(t *testing.T) {
	const attachmentName = "csi-0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/persistentvolumes/pv-one":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolume","metadata":{"name":"pv-one","uid":"pv-uid","resourceVersion":"3"},"status":{"phase":"Available"}}`)
		case "/apis/storage.k8s.io/v1/volumeattachments":
			fmt.Fprintf(w, `{"apiVersion":"storage.k8s.io/v1","kind":"VolumeAttachmentList","items":[{"metadata":{"name":%q,"uid":"attach-uid","resourceVersion":"4"},"spec":{"source":{"persistentVolumeName":"pv-one"},"nodeName":"node-one","attacher":"driver.longhorn.io"},"status":{"attached":true,"attachmentMetadata":{"private":"hidden-fixture"}}}]}`, attachmentName)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	got := storageRequest(t, upstream, "GET", "/api/v1/storage/volumes/pv-one", "", "")
	var detail struct {
		Attachments struct {
			State string
			Items []struct {
				Name     string
				Attached bool
			}
		}
	}
	if err := json.Unmarshal(got.Body.Bytes(), &detail); err != nil || got.Code != 200 ||
		detail.Attachments.State != "available" || len(detail.Attachments.Items) != 1 ||
		detail.Attachments.Items[0].Name != attachmentName || !detail.Attachments.Items[0].Attached ||
		strings.Contains(got.Body.String(), "hidden-fixture") {
		t.Fatalf("expected projected attachment, got %d %s, err %v", got.Code, got.Body, err)
	}
}

func TestStorageDeleteRechecksConsumersAndRetainsVolume(t *testing.T) {
	for _, scenario := range []string{"retained", "late consumer", "denied attachment check", "pending detach", "ready snapshot", "late snapshot", "bound clone"} {
		t.Run(scenario, func(t *testing.T) {
			persisted, dryRuns := 0, 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/apis/kubevirt.io/v1/virtualmachines", "/apis/pool.kubevirt.io/v1beta1/virtualmachinepools", "/apis/cdi.kubevirt.io/v1beta1/datavolumes", "/apis/cdi.kubevirt.io/v1beta1/datasources":
					w.WriteHeader(404)
					fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":404,"reason":"NotFound"}`)
				case "/api/v1/namespaces/lab":
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":"ns-uid","resourceVersion":"1"},"status":{"phase":"Active"}}`)
				case "/api/v1/namespaces/lab/persistentvolumeclaims/data":
					if r.Method == http.MethodGet {
						fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolumeClaim","metadata":{"name":"data","namespace":"lab","uid":"claim-uid","resourceVersion":"2","labels":{"clusterdesk.local/storage-managed":"true"},"finalizers":["kubernetes.io/pvc-protection"],"managedFields":[{"manager":"cluster-desk-storage","operation":"Update","apiVersion":"v1","fieldsType":"FieldsV1","fieldsV1":{"f:metadata":{"f:labels":{"f:clusterdesk.local/storage-managed":{}}}}}]},"spec":{"volumeName":"pvc-claim-uid","storageClassName":"local-path","resources":{"requests":{"storage":"1Gi"}}},"status":{"phase":"Bound"}}`)
						return
					}
					if r.Method != http.MethodDelete {
						t.Errorf("unexpected claim mutation %s", r.Method)
					}
					var options struct {
						DryRun        []string
						Preconditions struct {
							UID, ResourceVersion string
						}
					}
					if err := json.NewDecoder(r.Body).Decode(&options); err != nil ||
						options.Preconditions.UID != "claim-uid" || options.Preconditions.ResourceVersion != "2" {
						t.Errorf("deletion lacks live UID and resource version preconditions %+v, err %v", options, err)
					}
					if len(options.DryRun) == 1 && options.DryRun[0] == "All" {
						dryRuns++
					} else {
						persisted++
					}
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Success"}`)
				case "/api/v1/persistentvolumes/pvc-claim-uid":
					if r.Method != http.MethodGet {
						t.Errorf("retained PV received a mutation %s", r.Method)
					}
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolume","metadata":{"name":"pvc-claim-uid","uid":"pv-uid","resourceVersion":"3"},"spec":{"claimRef":{"namespace":"lab","name":"data","uid":"claim-uid"},"persistentVolumeReclaimPolicy":"Retain","capacity":{"storage":"1Gi"},"storageClassName":"local-path"},"status":{"phase":"Bound"}}`)
				case "/apis/storage.k8s.io/v1/volumeattachments":
					if scenario == "denied attachment check" {
						w.WriteHeader(http.StatusForbidden)
						fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Failure","code":403,"reason":"Forbidden"}`)
						return
					}
					if scenario == "pending detach" {
						fmt.Fprint(w, `{"apiVersion":"storage.k8s.io/v1","kind":"VolumeAttachmentList","items":[{"metadata":{"name":"csi-draining","uid":"attachment-uid","resourceVersion":"5","deletionTimestamp":"2026-12-05T00:00:00Z"},"spec":{"source":{"persistentVolumeName":"pvc-claim-uid"},"nodeName":"node-one"},"status":{"attached":false}}]}`)
						return
					}
					fmt.Fprint(w, `{"apiVersion":"storage.k8s.io/v1","kind":"VolumeAttachmentList","items":[]}`)
				case "/apis/snapshot.storage.k8s.io/v1/namespaces/lab/volumesnapshots":
					if scenario == "ready snapshot" || scenario == "late snapshot" && dryRuns == 2 {
						fmt.Fprint(w, `{"apiVersion":"snapshot.storage.k8s.io/v1","kind":"VolumeSnapshotList","items":[{"metadata":{"name":"local","namespace":"lab","uid":"snap-id","resourceVersion":"4"},"spec":{"source":{"persistentVolumeClaimName":"data"}},"status":{"readyToUse":true}}]}`)
					} else {
						emptyStorageDependents(t, w, r)
					}
				case "/api/v1/persistentvolumeclaims":
					fmt.Fprint(w, `{"kind":"PersistentVolumeClaimList","apiVersion":"v1","items":[]}`)
				case "/api/v1/namespaces/lab/persistentvolumeclaims":
					if scenario == "bound clone" {
						fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolumeClaimList","items":[{"metadata":{"name":"copy","namespace":"lab","uid":"copy-id","resourceVersion":"4"},"spec":{"dataSource":{"kind":"PersistentVolumeClaim","name":"data"}},"status":{"phase":"Bound"}}]}`)
					} else {
						emptyStorageDependents(t, w, r)
					}
				case "/api/v1/namespaces/lab/pods":
					if scenario == "late consumer" && dryRuns == 2 {
						fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[{"metadata":{"name":"using-claim","namespace":"lab","uid":"pod-uid","resourceVersion":"4"},"spec":{"volumes":[{"name":"data","persistentVolumeClaim":{"claimName":"data"}}]},"status":{"phase":"Running"}}]}`)
						return
					}
					fmt.Fprint(w, `{"apiVersion":"v1","kind":"PodList","items":[]}`)
				default:
					emptyStorageDependents(t, w, r)
				}
			}))
			defer upstream.Close()
			const path = "/api/v1/namespaces/lab/storage/claims/change"
			stale := storageRequest(t, upstream, "POST", path, "caller", `{"action":"delete","targetUid":"old","name":"data"}`)
			if stale.Code != 409 || dryRuns != 0 || persisted != 0 {
				t.Fatal("replacement accepted", stale.Code)
			}
			got := storageRequest(t, upstream, "POST", path, "caller", `{"action":"delete","targetUid":"claim-uid","name":"data"}`)
			if scenario == "denied attachment check" {
				if got.Code != http.StatusForbidden || dryRuns != 0 || persisted != 0 {
					t.Fatalf("attachment denial did not block deletion: %d %s", got.Code, got.Body)
				}
				return
			}
			if scenario == "pending detach" || scenario == "ready snapshot" || scenario == "bound clone" {
				if got.Code != http.StatusConflict || dryRuns != 0 || persisted != 0 {
					t.Fatalf("a remaining dependency did not block deletion: %d %s", got.Code, got.Body)
				}
				return
			}
			var review struct {
				Token         string
				Expires       int
				ReclaimPolicy string
				Impact        []string
			}
			if err := json.Unmarshal(got.Body.Bytes(), &review); got.Code != http.StatusOK || err != nil ||
				review.ReclaimPolicy != "Retain" || len(review.Impact) == 0 || review.Token == "" || dryRuns != 1 || persisted != 0 {
				t.Fatalf("expected retained data review before any persistent operation, got %d %s (dry runs %d, writes %d, err %v)", got.Code, got.Body, dryRuns, persisted, err)
			}
			body := fmt.Sprintf(`{"action":"delete","targetUid":"claim-uid","name":"data","confirm":{"name":"data","token":%q,"expires":%d}}`, review.Token, review.Expires)
			got = storageRequest(t, upstream, "POST", path, "caller", body)
			if scenario == "late consumer" || scenario == "late snapshot" {
				if got.Code != http.StatusConflict || persisted != 0 || dryRuns != 2 {
					t.Fatalf("consumer appeared between dry run and apply: %d %s (dry runs %d, writes %d)", got.Code, got.Body, dryRuns, persisted)
				}
			} else if got.Code != http.StatusAccepted || dryRuns != 2 || persisted != 1 {
				t.Fatalf("reviewed removal did not apply: %d %s (dry runs %d, writes %d)", got.Code, got.Body, dryRuns, persisted)
			}
		})
	}
}

func emptyStorageDependents(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	base := strings.Split(r.URL.Path, "/namespaces/lab/")
	if r.Method != http.MethodGet || len(base) != 2 {
		t.Errorf("unexpected storage dependency request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	kinds := map[string]string{
		"replicationcontrollers": "ReplicationController", "deployments": "Deployment", "statefulsets": "StatefulSet",
		"daemonsets": "DaemonSet", "replicasets": "ReplicaSet", "jobs": "Job", "cronjobs": "CronJob",
		"persistentvolumeclaims": "PersistentVolumeClaim",
	}
	if kind, allowed := kinds[base[1]]; allowed {
		version := strings.TrimPrefix(strings.TrimPrefix(base[0], "/apis/"), "/api/")
		fmt.Fprintf(w, `{"apiVersion":%q,"kind":%q,"items":[]}`, version, kind+"List")
		return
	}
	switch base[1] {
	case "virtualmachineinstancereplicasets", "virtualmachines", "virtualmachineinstances", "virtualmachinepools", "datavolumes", "volumesnapshots":
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Failure","code":404,"reason":"NotFound"}`)
	default:
		t.Errorf("unexpected dependent resource %s", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	}
}

func TestStorageCapacityUsesClaimBindingAndClusterAvailability(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/persistentvolumeclaims":
			fmt.Fprint(w, `{"kind":"PersistentVolumeClaimList","apiVersion":"v1","items":[]}`)
		case "/api/v1/namespaces/lab/persistentvolumeclaims":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolumeClaimList","items":[
			  {"metadata":{"name":"one","namespace":"lab","uid":"claim-one","resourceVersion":"4"},"spec":{"volumeName":"pv-one","storageClassName":"class-one","resources":{"requests":{"storage":"1Gi"}}},"status":{"phase":"Bound"}},
			  {"metadata":{"name":"two","namespace":"lab","uid":"claim-replacement","resourceVersion":"4"},"spec":{"volumeName":"pv-two","storageClassName":"class-one","resources":{"requests":{"storage":"2Gi"}}},"status":{"phase":"Bound"}},
			  {"metadata":{"name":"three","namespace":"lab","uid":"claim-three","resourceVersion":"4"},"spec":{"storageClassName":"class-one","resources":{"requests":{"storage":"4Gi"}}},"status":{"phase":"Pending"}}
			]}`)
		case "/api/v1/persistentvolumes":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"PersistentVolumeList","items":[
			  {"metadata":{"name":"pv-one","uid":"volume-one","resourceVersion":"3"},"spec":{"claimRef":{"namespace":"lab","name":"one","uid":"claim-one"},"storageClassName":"class-one","capacity":{"storage":"2Gi"}},"status":{"phase":"Bound"}},
			  {"metadata":{"name":"pv-two","uid":"volume-two","resourceVersion":"3"},"spec":{"claimRef":{"namespace":"lab","name":"two","uid":"claim-old"},"storageClassName":"class-one","capacity":{"storage":"3Gi"}},"status":{"phase":"Bound"}},
			  {"metadata":{"name":"pv-three","uid":"volume-three","resourceVersion":"3"},"spec":{"claimRef":{"namespace":"other","name":"one","uid":"claim-one"},"storageClassName":"class-one","capacity":{"storage":"5Gi"}},"status":{"phase":"Bound"}},
			  {"metadata":{"name":"pv-free","uid":"volume-free","resourceVersion":"3"},"spec":{"storageClassName":"class-one","capacity":{"storage":"6Gi"}},"status":{"phase":"Available"}},
			  {"metadata":{"name":"pv-reserved","uid":"volume-reserved","resourceVersion":"3"},"spec":{"claimRef":{"namespace":"lab","name":"three"},"storageClassName":"class-one","capacity":{"storage":"7Gi"}},"status":{"phase":"Available"}}
			]}`)
		default:
			t.Errorf("unexpected capacity request %s", r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer upstream.Close()
	got := storageRequest(t, upstream, "GET", "/api/v1/storage/capacity?namespace=lab", "", "")
	var capacity struct {
		ClaimsState, VolumesState string
		Totals                    struct {
			Requested, Provisioned, Available string
			Claims, Volumes, PendingClaims    int
		}
	}
	if err := json.Unmarshal(got.Body.Bytes(), &capacity); got.Code != http.StatusOK || err != nil ||
		capacity.ClaimsState != "available" || capacity.VolumesState != "available" ||
		capacity.Totals.Requested != "7Gi" || capacity.Totals.Provisioned != "2Gi" || capacity.Totals.Available != "6Gi" ||
		capacity.Totals.Claims != 3 || capacity.Totals.Volumes != 1 || capacity.Totals.PendingClaims != 1 {
		t.Fatalf("incorrect scoped totals: %d %s, err %v", got.Code, got.Body, err)
	}
}

func TestStorageQuantityExponent(t *testing.T) {
	for _, s := range []string{"1e-2147483647", "1E+4294967296", "1e-9999999999999999999999", "1e129"} {
		if _, err := parseStorageQuantity(s); err == nil {
			t.Fatalf("accepted unsafe exponent %q", s)
		}
	}
	for _, s := range []string{"2Gi", "1E", "1Ei", "12e+6", "100e-2"} {
		if _, err := parseStorageQuantity(s); err != nil {
			t.Errorf("rejected %q: %v", s, err)
		}
	}
}

func TestStorageCapacityPartialCursor(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "claims") {
			next := map[string]string{"": "a", "a": "b", "b": "a"}[r.URL.Query().Get("continue")]
			fmt.Fprintf(w, `{"kind":"PersistentVolumeClaimList","apiVersion":"v1","metadata":{"continue":"%s"},"items":[{"metadata":{"namespace":"lab","name":"claim-%s","uid":"id","resourceVersion":"1"}}]}`, next, next)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer up.Close()
	got := storageRequest(t, up, "GET", "/api/v1/storage/capacity", "", "")
	body := got.Body.String()
	if !strings.Contains(body, `"claimsState":"partial"`) || !strings.Contains(body, `"claims":2`) || !strings.Contains(body, `"volumesState":"denied"`) {
		t.Fatal(body)
	}
}

func TestStorageProjectionRejectsInvalidPage(t *testing.T) {
	for _, bad := range []string{
		`"items":[]`,
		`"kind":"PersistentVolumeClaimList","items":[],"items":[]`,
		`"kind":"PersistentVolumeList","items":[]`,
		`"kind":"PersistentVolumeClaimList","items":null`,
		`"kind":"PersistentVolumeClaimList","items":[{"metadata":{"name":"p","namespace":"other","uid":"1","resourceVersion":"1"}}]`,
		`"kind":"PersistentVolumeClaimList","items":[{"kind":"Secret","metadata":{"name":"p","namespace":"lab","uid":"1","resourceVersion":"1"}}]`,
	} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/namespaces/lab/persistentvolumeclaims" || r.URL.Query().Get("limit") != "100" {
				t.Error(r.URL)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"apiVersion":"v1",%s}`, bad)
		}))
		got := storageRequest(t, up, "GET", "/api/v1/storage/claims?namespace=lab", "", "")
		up.Close()
		if !strings.Contains(got.Body.String(), `"state":"unavailable"`) || !strings.Contains(got.Body.String(), `"items":[]`) {
			t.Errorf("input %s returned %s", bad, got.Body.String())
		}
	}
}

func capacityFixture(t *testing.B, counts *atomic.Int64) *httptest.Server {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		kind := "PersistentVolume"
		ns := ""
		if strings.HasSuffix(r.URL.Path, "claims") {
			kind = "PersistentVolumeClaim"
			ns = "lab"
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("continue"))
		next := ""
		if page < 19 {
			next = strconv.Itoa(page + 1)
		}
		fmt.Fprintf(w, `{"kind":"%sList","apiVersion":"v1","metadata":{"continue":"%s"},"items":[`, kind, next)
		annotation := strings.Repeat("a", 4096)
		for i := 0; i < 100; i++ {
			if i > 0 {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintf(w, `{"metadata":{"name":"p-%d","namespace":"%s","resourceVersion":"1","uid":"id-%d","annotations":{"example.com/data":"%s"}}}`, page*100+i, ns, page*100+i, annotation)
		}
		fmt.Fprint(w, "]}")
	}))
	t.Cleanup(up.Close)
	return up

}

func BenchmarkStorageCapacityHTTP(t *testing.B) {
	var counts atomic.Int64
	up := capacityFixture(t, &counts)
	s := &Server{Mode: "local", Cluster: &kube.Connection{Base: up.URL}}
	for t.Loop() {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/storage/capacity", nil)
		if err := s.storageCapacity(w, r, up.Client()); err != nil || w.Code != 200 || counts.Swap(0) != 40 || !strings.Contains(w.Body.String(), `"claims":2000`) || !strings.Contains(w.Body.String(), `"volumes":2000`) {
			t.Fatalf("unexpected response %d %v %s", w.Code, err, w.Body.String())
		}
	}
}

func BenchmarkStorageCapacityRetention(t *testing.B) {
	var counts atomic.Int64
	up := capacityFixture(t, &counts)
	a, err := openStorage(up.URL, up.Client())
	if err != nil {
		t.Fatal(err)
	}
	for t.Loop() {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		claims, err := collectClaims(t.Context(), a, "", projectCapacityClaim)
		if err != nil {
			t.Fatal(err)
		}
		volumes, err := collectVolumes(t.Context(), a, projectCapacityVolume)
		if err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		if counts.Load() != 40 || len(claims) != 2000 || len(volumes) != 2000 {
			t.Fatalf("lists %d claims %d volumes %d", counts.Load(), len(claims), len(volumes))
		}
		runtime.KeepAlive(claims)
		runtime.KeepAlive(volumes)
		t.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/(1<<20), "MiB-retained")
		counts.Store(0)
	}
}
