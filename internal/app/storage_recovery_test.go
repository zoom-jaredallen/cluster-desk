package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	generated "clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestStorageRecoverySnapshotDirectoryStates(t *testing.T) {
	for _, test := range []struct {
		status int
		state  string
	}{{404, "missing"}, {403, "denied"}, {503, "unavailable"}, {0, "partial"}} {
		t.Run(test.state, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/apis/snapshot.storage.k8s.io/v1/namespaces/field/volumesnapshots" || r.URL.Query().Get("limit") != "100" {
					t.Errorf("unexpected upstream request %s", r.URL)
				}
				if test.status != 0 || r.URL.Query().Has("continue") {
					status := test.status
					if status == 0 {
						status = 403
					}
					recoveryFixtureError(w, status)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"apiVersion":"snapshot.storage.k8s.io/v1","kind":"VolumeSnapshotList","metadata":{"continue":"second"},"items":[{"metadata":{"name":"saved","namespace":"field","uid":"st1","resourceVersion":"1"},"spec":{"source":{"persistentVolumeClaimName":"source"}},"status":{"error":{"message":"private s3://customer-bucket"}}}]}`))
			}))
			defer upstream.Close()
			s := Server{Mode: "local", Cluster: &kube.Connection{Base: upstream.URL}}
			req := httptest.NewRequest("GET", "/api/v1/storage/snapshots?namespace=field", nil)
			w := httptest.NewRecorder()
			if err := s.storageSnapshotInventory(w, req, upstream.Client()); err != nil {
				t.Fatal(err)
			}
			body := w.Body.String()
			if !strings.Contains(body, `"state":"`+test.state+`"`) || strings.Contains(body, "customer-bucket") || strings.Contains(body, "provider secret") {
				t.Fatalf("state or redaction mismatch: %s", body)
			}
			if test.state == "partial" && !strings.Contains(body, `"name":"saved"`) {
				t.Fatalf("partial inventory dropped a verified row: %s", body)
			}
		})
	}
}

func TestStorageRecoveryLonghornType(t *testing.T) {
	for input, want := range map[string]string{"snap": "snapshot", "bak": "backup", "bs": "backup", "": "backup", "bi": "unsupported", "third-party": "unsupported"} {
		if got := recoveryClassKind("driver.longhorn.io", input); got != want {
			t.Errorf("Longhorn type %q = %q, want %q", input, got, want)
		}
	}
	if got := recoveryClassKind("example.storage.io", "bak"); got != "snapshot" {
		t.Fatalf("third-party type inherited Longhorn behavior: %s", got)
	}
}

func TestStorageRecoveryWriteScope(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"permitted"}}}
	for _, test := range []struct{ role, ns string }{{"administrator", "other"}, {"operator", "permitted"}} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"operation":"delete","name":"saved"}`))
		req.SetPathValue("ns", test.ns)
		req = req.WithContext(context.WithValue(req.Context(), principalKey{}, principal{actor: "actor", role: test.role}))
		w := httptest.NewRecorder()
		if err := s.changeStorageRecovery(w, req, nil); err != nil {
			fail(w, err)
		}
		if w.Code != 403 {
			t.Fatalf("role %s namespace %s accepted without scoped administrator permission: %d", test.role, test.ns, w.Code)
		}
	}
}

func recoveryFixtureError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"apiVersion": "v1", "kind": "Status", "status": "Failure", "code": status, "message": "provider secret"})
}

func TestStorageRecoveryReviewedWrites(t *testing.T) {
	for _, test := range []struct {
		name, intent, confirmation, method, path string
	}{
		{"backup", `{"operation":"backup","name":"new-point","sourceClaim":"source","snapshotClass":"capture"}`, "new-point", "POST", "/apis/snapshot.storage.k8s.io/v1/namespaces/field/volumesnapshots"},
		{"restore", `{"operation":"restore","name":"saved","destinationClaim":"fresh","storageClass":"volumes","size":"2Gi"}`, "fresh", "POST", "/api/v1/namespaces/field/persistentvolumeclaims"},
		{"delete with retention", `{"operation":"delete","name":"saved"}`, "saved", "DELETE", "/apis/snapshot.storage.k8s.io/v1/namespaces/field/volumesnapshots/saved"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newRecoveryFixture(t)
			const actor = "operator-a"
			if test.name == "backup" {
				wrongType, _ := fixture.change(strings.Replace(test.intent, `"backup"`, `"snapshot"`, 1), actor)
				if wrongType != 422 || len(fixture.writes) != 0 {
					t.Fatalf("implicit Longhorn backup admitted as a local snapshot: %d, %+v", wrongType, fixture.writes)
				}
			}
			status, review := fixture.change(test.intent, actor)
			if status != 200 || review.State != "review" || review.Name != test.confirmation || review.Token == "" || review.Expires == nil {
				t.Fatalf("unexpected review %d: %+v", status, review)
			}
			if len(fixture.writes) != 1 || !fixture.writes[0].dryRun {
				t.Fatalf("review persisted a write or omitted dry run: %+v", fixture.writes)
			}
			if test.name == "delete with retention" && review.RetentionPolicy != "Retain" {
				t.Fatalf("review ignored the content's effective Retain policy: %+v", review)
			}
			apply := test.intent[:len(test.intent)-1] + fmt.Sprintf(`,"confirm":{"name":%q,"token":%q,"expires":%d}}`, review.Name, review.Token, *review.Expires)
			if status, _ := fixture.change(apply, "operator-b"); status != 409 || len(fixture.writes) != 1 {
				t.Fatalf("changed actor could apply a reviewed write: %d, %+v", status, fixture.writes)
			}
			fixture.version = "8"
			if status, _ := fixture.change(apply, actor); status != 409 || len(fixture.writes) != 1 {
				t.Fatalf("changed revision could apply a reviewed write: %d, %+v", status, fixture.writes)
			}
			fixture.version = "7"
			if status, result := fixture.change(apply, actor); status != 202 || result.State != "accepted" || result.UID == "" {
				t.Fatalf("apply returned %d: %+v", status, result)
			}
			if len(fixture.writes) != 3 || !fixture.writes[1].dryRun || fixture.writes[2].dryRun || fixture.writes[2].method != test.method || fixture.writes[2].path != test.path {
				t.Fatalf("unexpected write sequence: %+v", fixture.writes)
			}
			body := fixture.writes[2].body
			if test.name == "restore" && (!strings.Contains(body, `"dataSource":{"apiGroup":"snapshot.storage.k8s.io","kind":"VolumeSnapshot","name":"saved"}`) || !strings.Contains(body, `"clusterdesk.local/storage-managed":"true"`) || !strings.Contains(body, `"storage":"2Gi"`)) {
				t.Fatalf("restore diverged from intent: %s", body)
			}
			if test.name == "delete with retention" && !strings.Contains(body, `"preconditions":{"uid":"snapshot-uid","resourceVersion":"7"}`) {
				t.Fatalf("delete omitted identity preconditions: %s", body)
			}
		})
	}
}

func TestStorageRecoveryRefusesUnsafeObjects(t *testing.T) {
	for _, test := range []struct {
		caseName, intent string
		modify           func(*recoveryFixture)
		want             int
	}{
		{"source claim changed before review", `{"operation":"backup","name":"new-point","sourceClaim":"source","sourceClaimUid":"replaced-uid","snapshotClass":"capture"}`, func(f *recoveryFixture) {}, 409},
		{"snapshot changed before review", `{"operation":"restore","name":"saved","snapshotUid":"replaced-uid","destinationClaim":"fresh","storageClass":"volumes","size":"2Gi"}`, func(f *recoveryFixture) {}, 409},
		{"wrong namespace in content", `{"operation":"restore","name":"saved","destinationClaim":"fresh","storageClass":"volumes","size":"2Gi"}`, func(f *recoveryFixture) { f.contentNamespace = "different" }, 409},
		{"recreated snapshot in content", `{"operation":"restore","name":"saved","destinationClaim":"fresh","storageClass":"volumes","size":"2Gi"}`, func(f *recoveryFixture) { f.contentSnapshotUID = "another" }, 409},
		{"snapshot error", `{"operation":"restore","name":"saved","destinationClaim":"fresh","storageClass":"volumes","size":"2Gi"}`, func(f *recoveryFixture) { f.contentError = `,"error":{"message":"s3://customer-bucket"}` }, 409},
		{"too small", `{"operation":"restore","name":"saved","destinationClaim":"fresh","storageClass":"volumes","size":"512Mi"}`, func(f *recoveryFixture) {}, 422},
		{"new claim name already used", `{"operation":"restore","name":"saved","destinationClaim":"source","storageClass":"volumes","size":"2Gi"}`, func(f *recoveryFixture) {}, 409},
		{"retained but externally managed", `{"operation":"delete","name":"saved"}`, func(f *recoveryFixture) { f.unowned = true }, 409},
		{"remote CDI restore without a PVC", `{"operation":"delete","name":"saved"}`, func(f *recoveryFixture) { f.remoteRestore = true }, 409},
		{"remote discovery denied", `{"operation":"delete","name":"saved"}`, func(f *recoveryFixture) { f.denyRemote = true }, 403},
		{"pending restore consumes snapshot", `{"operation":"delete","name":"saved"}`, func(f *recoveryFixture) { f.pendingRestore = true }, 409},
		{"local-path source", `{"operation":"backup","name":"new-point","sourceClaim":"source","snapshotClass":"capture"}`, func(f *recoveryFixture) { f.localPath = true }, 422},
		{"volume belongs to another claim", `{"operation":"backup","name":"new-point","sourceClaim":"source","snapshotClass":"capture"}`, func(f *recoveryFixture) { f.claimUID = "another" }, 409},
	} {
		t.Run(test.caseName, func(t *testing.T) {
			fixture := newRecoveryFixture(t)
			test.modify(fixture)
			status, _ := fixture.change(test.intent, "actor")
			if status != test.want || len(fixture.writes) != 0 {
				t.Fatalf("expected %d without Kubernetes writes, got %d and %+v", test.want, status, fixture.writes)
			}
		})
	}
}

type recoveryFixtureWrite struct {
	method, path, body string
	dryRun             bool
}

type recoveryFixture struct {
	alias                                              string
	t                                                  *testing.T
	upstream                                           *httptest.Server
	writes                                             []recoveryFixtureWrite
	version                                            string
	claimUID                                           string
	contentNamespace, contentSnapshotUID, contentError string
	remoteRestore, denyRemote                          bool
	unowned, pendingRestore, localPath                 bool
}

func newRecoveryFixture(t *testing.T) *recoveryFixture {
	t.Helper()
	f := &recoveryFixture{t: t, version: "7", claimUID: "claim-uid", contentNamespace: "field", contentSnapshotUID: "snapshot-uid"}
	f.upstream = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.upstream.Close)
	return f
}

func (f *recoveryFixture) change(body, actor string) (int, generated.StorageRecoveryResult) {
	f.t.Helper()
	s := Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: f.upstream.URL}}
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	req.SetPathValue("ns", "field")
	req = req.WithContext(context.WithValue(req.Context(), principalKey{}, principal{actor: actor}))
	w := &activityWriter{ResponseWriter: httptest.NewRecorder()}
	if err := s.changeStorageRecovery(w, req, f.upstream.Client()); err != nil {
		fail(w, err)
	}
	response := w.ResponseWriter.(*httptest.ResponseRecorder)
	var result generated.StorageRecoveryResult
	if strings.Contains(response.Body.String(), "provider secret") || strings.Contains(response.Body.String(), "customer-bucket") {
		f.t.Fatalf("leaked upstream text: %s", response.Body.String())
	}
	if response.Code < 300 {
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			f.t.Fatal(err)
		}
	}
	return response.Code, result
}

func (f *recoveryFixture) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != "GET" {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Error(err)
			return
		}
		f.writes = append(f.writes, recoveryFixtureWrite{r.Method, r.URL.Path, string(body), r.URL.Query().Get("dryRun") == "All" || strings.Contains(string(body), `"dryRun":["All"]`)})
		if r.Method == "DELETE" {
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Success"}`)
			return
		}
		if r.URL.Query().Get("fieldManager") != "cluster-desk-storage" || r.URL.Query().Get("fieldValidation") != "Strict" {
			f.t.Errorf("unexpected create options: %s", r.URL)
		}
		var object map[string]any
		if err := json.Unmarshal(body, &object); err != nil {
			f.t.Error(err)
			return
		}
		metadata := object["metadata"].(map[string]any)
		metadata["uid"], metadata["resourceVersion"] = "new-uid", "100"
		if object["kind"] == "PersistentVolumeClaim" {
			metadata["finalizers"] = []string{"kubernetes.io/pvc-protection"}
			spec := object["spec"].(map[string]any)
			spec["dataSourceRef"] = spec["dataSource"]
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(object)
		return
	}
	switch r.URL.Path {
	case "/apis/cdi.kubevirt.io/v1beta1/datavolumes":
		if f.denyRemote {
			recoveryFixtureError(w, 403)
			return
		}
		if f.remoteRestore {
			fmt.Fprint(w, `{"apiVersion":"cdi.kubevirt.io/v1beta1","kind":"DataVolumeList","items":[{"metadata":{"name":"copy","namespace":"remote","uid":"remote-uid","resourceVersion":"1"},"spec":{"source":{"snapshot":{"name":"saved","namespace":"field"}}}}]}`)
			return
		}
		recoveryFixtureError(w, 404)
	case "/apis/kubevirt.io/v1/virtualmachines", "/apis/pool.kubevirt.io/v1beta1/virtualmachinepools", "/apis/cdi.kubevirt.io/v1beta1/datasources":
		w.WriteHeader(404)
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":404,"reason":"NotFound"}`)
	case "/api/v1/namespaces/field":
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"field","uid":"namespace-uid","resourceVersion":%q},"status":{"phase":"Active"}}`, f.version)
	case "/api/v1/namespaces/field/persistentvolumeclaims/source":
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PersistentVolumeClaim","metadata":{"name":"source","namespace":"field","uid":"claim-uid","resourceVersion":%q},"spec":{"volumeName":"source-volume","storageClassName":"volumes","accessModes":["ReadWriteOnce"]},"status":{"phase":"Bound"}}`, f.version)
	case "/api/v1/persistentvolumes/source-volume":
		source := `"csi":{"driver":"driver.longhorn.io","volumeHandle":"provider-volume"}`
		if f.localPath {
			source = `"hostPath":{"path":"/local/provider-volume"}`
		}
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PersistentVolume","metadata":{"name":"source-volume","uid":"pv-uid","resourceVersion":%q},"spec":{"claimRef":{"name":"source","namespace":"field","uid":%q},"storageClassName":"volumes",%s},"status":{"phase":"Bound"}}`, f.version, f.claimUID, source)
	case "/apis/storage.k8s.io/v1/storageclasses/volumes":
		fmt.Fprintf(w, `{"apiVersion":"storage.k8s.io/v1","kind":"StorageClass","metadata":{"name":"volumes","uid":"storageclass-uid","resourceVersion":%q},"provisioner":"driver.longhorn.io"}`, f.version)
	case "/apis/snapshot.storage.k8s.io/v1/volumesnapshotclasses/capture":
		fmt.Fprintf(w, `{"apiVersion":"snapshot.storage.k8s.io/v1","kind":"VolumeSnapshotClass","metadata":{"name":"capture","uid":"snapshotclass-uid","resourceVersion":%q},"driver":"driver.longhorn.io","deletionPolicy":"Delete","parameters":{"csi.storage.k8s.io/snapshotter-secret-name":"provider secret"}}`, f.version)
	case "/apis/snapshot.storage.k8s.io/v1/namespaces/field/volumesnapshots/saved":
		owned := ""
		if !f.unowned {
			owned = fmt.Sprintf(`,"labels":{"clusterdesk.local/storage-managed":"true"},"annotations":{"clusterdesk.local/snapshot-kind":"backup","clusterdesk.local/snapshot-source":%q},"managedFields":[{"manager":"cluster-desk-storage","apiVersion":"snapshot.storage.k8s.io/v1","operation":"Update","fieldsType":"FieldsV1","fieldsV1":{"f:metadata":{"f:labels":{"f:clusterdesk.local/storage-managed":{}}}}}]`, recoverySourceDigest("driver.longhorn.io", "provider-volume"))
		}
		fmt.Fprintf(w, `{"apiVersion":"snapshot.storage.k8s.io/v1","kind":"VolumeSnapshot","metadata":{"name":"saved","namespace":"field","uid":"snapshot-uid","resourceVersion":%q%s},"spec":{"volumeSnapshotClassName":"capture","source":{"persistentVolumeClaimName":"source"}},"status":{"boundVolumeSnapshotContentName":"content","readyToUse":true,"restoreSize":"1Gi"}}`, f.version, owned)
	case "/apis/snapshot.storage.k8s.io/v1/volumesnapshotcontents":
		if f.alias == "denied" {
			recoveryFixtureError(w, 403)
			return
		}
		fmt.Fprintf(w, `{"apiVersion":"snapshot.storage.k8s.io/v1","kind":"VolumeSnapshotContentList","items":[{"metadata":{"name":"alias","uid":"alias-uid","resourceVersion":"8"},"spec":{"deletionPolicy":"Retain","driver":"driver.longhorn.io","source":{"snapshotHandle":%q}}}]}`, f.alias)
	case "/apis/snapshot.storage.k8s.io/v1/volumesnapshotcontents/content":
		policy := "Retain"
		if f.alias != "" {
			policy = "Delete"
		}
		fmt.Fprintf(w, `{"apiVersion":"snapshot.storage.k8s.io/v1","kind":"VolumeSnapshotContent","metadata":{"name":"content","uid":"content-uid","resourceVersion":%q},"spec":{"volumeSnapshotRef":{"name":"saved","namespace":%q,"uid":%q},"driver":"driver.longhorn.io","deletionPolicy":%q,"volumeSnapshotClassName":"capture","source":{"volumeHandle":"provider-volume"},"sourceVolumeMode":"Filesystem"},"status":{"snapshotHandle":"bak://provider-volume/backup-1","readyToUse":true,"restoreSize":1073741824%s}}`, f.version, f.contentNamespace, f.contentSnapshotUID, policy, f.contentError)
	case "/api/v1/persistentvolumeclaims":
		items := `[]`
		if f.pendingRestore {
			items = `[{"metadata":{"name":"fresh","namespace":"field","uid":"another","resourceVersion":"1"},"spec":{"dataSource":{"apiGroup":"snapshot.storage.k8s.io","kind":"VolumeSnapshot","name":"saved"}},"status":{"phase":"Pending"}}]`
		}
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"PersistentVolumeClaimList","items":%s}`, items)
	case "/apis/snapshot.storage.k8s.io/v1/namespaces/field/volumesnapshots/new-point", "/api/v1/namespaces/field/persistentvolumeclaims/fresh":
		recoveryFixtureError(w, 404)
	default:
		f.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		recoveryFixtureError(w, 404)
	}
}

func TestStorageRecoveryAcceptsLongDNSSubdomain(t *testing.T) {
	name := strings.Repeat("a", 68) + ".recovery"
	if err := validateRecoveryIntent(&generated.StorageRecoveryRequest{Operation: "snapshot", Name: name, SourceClaim: name, SnapshotClass: name}); err != nil {
		t.Fatalf("Kubernetes accepts long DNS-subdomain segments: %v", err)
	}
}

func TestStorageRecoverySharedHandle(t *testing.T) {
	for _, tc := range []struct {
		handle string
		want   int
	}{{"bs://provider-volume/backup-1", 409}, {"bak://provider-volume/backup-1", 409}, {"denied", 403}, {"bak://provider-volume/other", 200}} {
		t.Run(tc.handle, func(t *testing.T) {
			f := newRecoveryFixture(t)
			f.alias = tc.handle
			status, _ := f.change(`{"operation":"delete","name":"saved"}`, "operator-a")
			if status != tc.want || status != 200 && len(f.writes) != 0 {
				t.Fatalf("status %d, writes %d", status, len(f.writes))
			}
		})
	}
}

func TestStorageRecoveryCursorCycle(t *testing.T) {
	pages := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"metadata":{"continue":"%s"},"items":[{"metadata":{"name":"s-%d","namespace":"lab","uid":"id-%d","resourceVersion":"1"}}]}`, []string{"a", "b"}[pages%2], pages, pages)
	}))
	defer up.Close()
	s := Server{Mode: "local", Cluster: &kube.Connection{Base: up.URL}}
	got := httptest.NewRecorder()
	err := s.storageSnapshotInventory(got, httptest.NewRequest("GET", "/api/v1/storage/snapshots?namespace=lab", nil), up.Client())
	body := got.Body.String()
	if err != nil || pages != 3 || !strings.Contains(body, `"state":"partial"`) || strings.Count(body, `"name":"s-`) != 2 {
		t.Fatalf("err %v, pages %d, body %.550s", err, pages, body)
	}
}
