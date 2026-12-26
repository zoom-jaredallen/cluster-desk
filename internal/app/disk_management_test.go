package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestDiskManagement(t *testing.T) {
	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "false")
	const base = "/api/v1/namespaces/lab"
	const id = `"uid":"disk","resourceVersion":"1","claimUid":"claim","claimVersion":"2"`
	const target = `"name":"new","capacityGiB":6`
	const mg = "/disks/data/management"
	const copyURL = "/disks/data/copies"
	type testCase struct {
		method, path, body, condition string
		want                          int
		payload                       string
	}
	cases := []testCase{
		{"GET", mg + "?uid=disk", "", "", 200, `"requestedGiB":4`},
		{"GET", mg + "?uid=disk", "", "flux", 200, "managed externally"},
		{"POST", copyURL, "{" + id + "," + target + "}", "flux", 201, `"pvc":{"namespace":"lab","name":"data"}`},
		{"GET", mg + "?uid=old", "", "", 409, ""},
		{"GET", mg + "?uid=disk", "", "denied", 200, "Cannot verify"},
		{"GET", mg + "?uid=disk", "", "pending", 200, "filesystem"},
		{"PATCH", mg, "{" + id + `,"capacityGiB":5}`, "", 202, `"path":"/spec/resources/requests/storage","value":"5Gi"`},
		{"PATCH", mg, "{" + id + `,"capacityGiB":4}`, "", 409, ""},
		{"PATCH", mg, "{" + id + `,"capacityGiB":5}`, "disabled", 409, ""},
		{"PATCH", mg, "{" + id + `,"capacityGiB":5}`, "pending", 409, ""},
		{"PATCH", mg, "{" + strings.Replace(id, "claimVersion\":\"2", "claimVersion\":\"3", 1) + `,"capacityGiB":5}`, "", 409, ""},
		{"POST", copyURL, "{" + id + "," + target + "}", "", 201, `"pvc":{"namespace":"lab","name":"data"}`},
		{"POST", copyURL, "{" + id + "," + target + "}", "stopped", 201, `"clusterdesk.local/format":"ISO"`},
		{"POST", copyURL, "{" + id + "," + target + "}", "replaced", 409, ""},
		{"POST", copyURL, "{" + id + "," + target + "}", "running", 409, ""},
		{"POST", copyURL, "{" + id + "," + target + "}", "denied", 409, ""},
		{"POST", copyURL, "{" + id + "," + target + "}", "foreign", 409, ""},
		{"DELETE", mg, "{" + id + `,"confirmName":"data"}`, "", 202, `"preconditions":{"uid":"disk","resourceVersion":"1"}`},
		{"DELETE", mg, "{" + id + `,"confirmName":"old"}`, "", 409, ""},
		{"DELETE", mg, "{" + id + `,"confirmName":"data"}`, "stopped", 409, ""},
		{"DELETE", mg, "{" + id + `,"confirmName":"data"}`, "copying", 409, ""},
		{"DELETE", mg, "{" + id + `,"confirmName":"data"}`, "foreign", 409, ""},
		{"POST", "/imports", "{" + target + `,"source":"http","url":"https://images.example.org/a.iso","format":"ISO"}`, "", 201, `"http":{"url":"https://images.example.org/a.iso"}`},
		{"POST", "/imports", "{" + target + `,"source":"registry","url":"docker://quay.io/demo/image:v1","format":"QCOW2"}`, "", 201, `"registry":{"url":"docker://quay.io/demo/image:v1"}`},
		{"POST", "/imports", "{" + target + `,"source":"http","url":"https://u:p@example.org/x","format":"ISO"}`, "", 400, ""},
		{"POST", "/imports", "{" + target + `,"source":"http","url":"https://example.org/x?sig=private","format":"ISO"}`, "", 400, ""},
		{"POST", "/imports", "{" + target + `,"source":"registry","url":"docker://quay.io/demo/image","format":"QCOW2"}`, "", 400, ""},
	}
	for _, condition := range []string{
		"flux", "protectedClaim", "vmiAttachment", "migration", "memoryDump", "templateSource",
		"nativeCopy", "staleDependency", "attached", "attachmentDenied", "clusterDetached",
	} {
		want := 409
		if condition == "clusterDetached" {
			want = 202
		}
		cases = append(cases,
			testCase{"PATCH", mg, "{" + id + `,"capacityGiB":5}`, condition, want, ""},
			testCase{"DELETE", mg, "{" + id + `,"confirmName":"data"}`, condition, want, ""},
		)
	}
	const remove = "{" + id + `,"confirmName":"data"}`
	for _, condition := range []string{"scaledDown", "statefulClone", "ephemeralClone", "podClone", "suspended", "pool", "snapshot", "readySnapshot", "deniedTemplates", "deniedSnapshots", "lateMissing", "incompleteTemplate", "staleOwner"} {
		cases = append(cases, testCase{"DELETE", mg, remove, condition, 409, ""})
	}
	cases = append(cases,
		testCase{"GET", mg + "?uid=disk", "", "statefulClone", 200, `"deleteReason":"A workload`},
		testCase{"GET", mg + "?uid=disk", "", "scaledDown", 200, `"deleteReason":"A workload`},
		testCase{"GET", mg + "?uid=disk", "", "deniedTemplates", 200, `"deleteReason":"Cannot verify`},
		testCase{"DELETE", mg, remove, "owned", 202, `"propagationPolicy":"Foreground"`},
		testCase{"PATCH", mg, "{" + id + `,"capacityGiB":5}`, "deniedTemplates", 202, ""},
		testCase{"POST", copyURL, "{" + id + "," + target + "}", "deniedTemplates", 201, ""},
	)
	for _, tc := range cases {
		t.Run(tc.method+tc.path+tc.condition, func(t *testing.T) {
			clusterStorage := tc.condition == "attached" || tc.condition == "attachmentDenied" || tc.condition == "clusterDetached"
			if clusterStorage {
				t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "true")
			}
			var written atomic.Pointer[string]
			var claimReads atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Header.Get("Authorization") != "Bearer operator" {
					w.WriteHeader(403)
					return
				}
				if r.Method != "GET" {
					var raw json.RawMessage
					if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
						t.Error(err)
					}
					mutation := string(raw)
					written.Store(&mutation)
					if r.Method == "PATCH" && (!strings.Contains(mutation, `"/metadata/uid"`) || !strings.Contains(mutation, `"/metadata/resourceVersion"`) || r.Header.Get("Content-Type") != "application/json-patch+json") {
						t.Error(mutation)
					}
					fmt.Fprint(w, `{"metadata":{"uid":"new"}}`)
					return
				}
				switch r.URL.Path {
				case "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes/data":
					labels := ""
					if tc.condition == "flux" {
						labels = `"labels":{"kustomize.toolkit.fluxcd.io/name":"disk","kustomize.toolkit.fluxcd.io/namespace":"flux-system"},`
					}
					fmt.Fprint(w, `{"metadata":{`+labels+`"name":"data","namespace":"lab","uid":"disk","resourceVersion":"1","annotations":{"clusterdesk.local/format":"ISO"}},"spec":{"source":{"http":{"url":"private"}}},"status":{"phase":"Succeeded","claimName":"data"}}`)
				case base + "/persistentvolumeclaims/data":
					if claimReads.Add(1) > 1 && tc.condition == "replaced" {
						fmt.Fprint(w, `{"metadata":{"uid":"replacement","resourceVersion":"3"}}`)
						return
					}
					owner := "disk"
					if tc.condition == "foreign" {
						owner = "different"
					}
					conditions := "[]"
					if tc.condition == "pending" {
						conditions = `[{"type":"FileSystemResizePending","status":"True"}]`
					}
					protected := ""
					if tc.condition == "protectedClaim" {
						protected = `"annotations":{"clusterdesk.local/protected":"true"},`
					}
					fmt.Fprintf(w, `{"metadata":{`+protected+`"name":"data","namespace":"lab","uid":"claim","resourceVersion":"2","ownerReferences":[{"uid":%q,"kind":"DataVolume","apiVersion":"cdi.kubevirt.io/v1beta1","name":"data","controller":true}]},"spec":{"volumeName":"pv","storageClassName":"fast","resources":{"requests":{"storage":"4Gi"}}},"status":{"phase":"Bound","capacity":{"storage":"4Gi"},"conditions":%s}}`, owner, conditions)
				case "/apis/storage.k8s.io/v1/volumeattachments":
					if !clusterStorage {
						t.Error("unexpected cluster-wide read")
					}
					switch tc.condition {
					case "attached":
						fmt.Fprint(w, `{"items":[{"metadata":{"name":"attachment","uid":"a","resourceVersion":"3"},"spec":{"source":{"persistentVolumeName":"pv"}}}]}`)
					case "attachmentDenied":
						w.WriteHeader(403)
					default:
						fmt.Fprint(w, `{"items":[]}`)
					}
				case base + "/persistentvolumeclaims":
					switch tc.condition {
					case "nativeCopy":
						fmt.Fprint(w, `{"items":[{"metadata":{"name":"clone","namespace":"lab","uid":"clone","resourceVersion":"4"},"spec":{"dataSourceRef":{"kind":"PersistentVolumeClaim","name":"data"}}}]}`)
					case "staleDependency":
						fmt.Fprint(w, `{"items":[{"metadata":{"name":"data","namespace":"lab","uid":"replaced","resourceVersion":"5"}}]}`)
					default:
						fmt.Fprint(w, `{"items":[]}`)
					}
				case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances":
					if tc.condition == "vmiAttachment" {
						fmt.Fprint(w, `{"items":[{"status":{"volumeStatus":[{"name":"alias","persistentVolumeClaimInfo":{"claimName":"data"}}]}}]}`)
						return
					}
					fmt.Fprint(w, `{"items":[]}`)
				case "/apis/storage.k8s.io/v1/storageclasses/fast":
					fmt.Fprintf(w, `{"allowVolumeExpansion":%t}`, tc.condition != "disabled")
				case base + "/pods":
					if tc.condition == "podClone" {
						fmt.Fprint(w, `{"items":[{"metadata":{"name":"pod","namespace":"lab"},"spec":{"volumes":[{"name":"cache","ephemeral":{"volumeClaimTemplate":{"spec":{"dataSource":{"kind":"PersistentVolumeClaim","name":"data"}}}}}]}}]}`)
						return
					}
					if tc.condition == "denied" {
						w.WriteHeader(403)
						return
					}
					if tc.condition == "running" {
						fmt.Fprint(w, `{"items":[{"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"data"}}]}}]}`)
						return
					}
					fmt.Fprint(w, `{"items":[]}`)
				case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines":
					switch tc.condition {
					case "migration":
						fmt.Fprint(w, `{"items":[{"status":{"volumeUpdateState":{"volumeMigrationState":{"migratedVolumes":[{"sourcePVCInfo":{"claimName":"data"}}]}}}}]}`)
						return
					case "memoryDump":
						fmt.Fprint(w, `{"items":[{"status":{"memoryDumpRequest":{"claimName":"data"}}}]}`)
						return
					case "templateSource":
						fmt.Fprint(w, `{"items":[{"spec":{"dataVolumeTemplates":[{"metadata":{"name":"copy"},"spec":{"source":{"pvc":{"name":"data"}}}}]}}]}`)
						return
					}
					if tc.condition == "stopped" {
						fmt.Fprint(w, `{"items":[{"status":{"printableStatus":"Stopped"},"spec":{"template":{"spec":{"volumes":[{"dataVolume":{"name":"data"}}]}}}}]}`)
						return
					}
					fmt.Fprint(w, `{"items":[]}`)
				case "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes":
					if tc.condition == "owned" || tc.condition == "staleOwner" {
						uid := "disk"
						if tc.condition == "staleOwner" {
							uid = "replaced"
						}
						fmt.Fprintf(w, `{"items":[{"metadata":{"name":"data","namespace":"lab","uid":%q,"resourceVersion":"1"}}]}`, uid)
						return
					}
					if tc.condition == "copying" {
						fmt.Fprint(w, `{"items":[{"metadata":{"name":"copy","namespace":"lab","uid":"clone","resourceVersion":"3"},"spec":{"source":{"pvc":{"namespace":"lab","name":"data"}}}}]}`)
						return
					}
					fmt.Fprint(w, `{"items":[]}`)
				default:
					if tc.method == "PATCH" || tc.method == "POST" {
						t.Errorf("unexpected deletion-only check for %s: %s", tc.method, r.URL.Path)
					}
					diskTemplateFixture(t, w, r, tc.condition)
				}
			}))
			defer upstream.Close()
			s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}
			r := httptest.NewRequest(tc.method, base+tc.path, strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer operator")
			r.Header.Set("X-ClusterDesk-Request", "1")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			mutation := ""
			if recorded := written.Load(); recorded != nil {
				mutation = *recorded
			}
			got := w.Body.String()
			if w.Code != tc.want || strings.Contains(got, "private") || !strings.Contains(got+mutation, tc.payload) || tc.want >= 400 && mutation != "" {
				t.Fatalf("status %d want %d, response %s mutation %s", w.Code, tc.want, got, mutation)
			}
		})
	}
}

func diskTemplateFixture(t *testing.T, w http.ResponseWriter, r *http.Request, condition string) {
	t.Helper()
	const metadata = `"metadata":{"name":"consumer","namespace":"lab","uid":"child","resourceVersion":"3"}`
	const pod = `{"spec":{"volumes":[{"name":"disk","persistentVolumeClaim":{"claimName":"data"}}]}}`
	switch r.URL.Path {
	case "/apis/apps/v1/namespaces/lab/statefulsets":
		if condition == "statefulClone" {
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"StatefulSetList","items":[{`+metadata+`,"spec":{"replicas":0,"volumeClaimTemplates":[{"spec":{"dataSource":{"kind":"PersistentVolumeClaim","name":"data"}}}]}}]}`)
			return
		}
	case "/apis/apps/v1/namespaces/lab/deployments":
		switch condition {
		case "ephemeralClone":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","items":[{`+metadata+`,"spec":{"template":{"spec":{"volumes":[{"name":"cache","ephemeral":{"volumeClaimTemplate":{"spec":{"dataSourceRef":{"kind":"PersistentVolumeClaim","name":"data"}}}}}]}}}}]}`)
			return
		case "scaledDown":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","items":[{`+metadata+`,"spec":{"replicas":0,"template":`+pod+`}}]}`)
			return
		case "deniedTemplates":
			w.WriteHeader(403)
			return
		case "incompleteTemplate":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","items":[{}]}`)
			return
		}
	case "/apis/batch/v1/namespaces/lab/cronjobs":
		if condition == "suspended" {
			fmt.Fprint(w, `{"apiVersion":"batch/v1","kind":"CronJobList","items":[{`+metadata+`,"spec":{"suspend":true,"jobTemplate":{"spec":{"template":`+pod+`}}}}]}`)
			return
		}
	case "/apis/pool.kubevirt.io/v1beta1/namespaces/lab/virtualmachinepools":
		if condition == "pool" {
			fmt.Fprint(w, `{"apiVersion":"pool.kubevirt.io/v1beta1","kind":"VirtualMachinePoolList","items":[{`+metadata+`,"spec":{"replicas":0,"virtualMachineTemplate":{"spec":{"template":{"spec":{"volumes":[{"name":"disk","dataVolume":{"name":"data"}}]}}}}}}]}`)
			return
		}
	case "/apis/snapshot.storage.k8s.io/v1/namespaces/lab/volumesnapshots":
		switch condition {
		case "snapshot", "readySnapshot":
			fmt.Fprintf(w, `{"apiVersion":"snapshot.storage.k8s.io/v1","kind":"VolumeSnapshotList","items":[{`+metadata+`,"spec":{"source":{"persistentVolumeClaimName":"data"}},"status":{"readyToUse":%t}}]}`, condition == "readySnapshot")
			return
		case "deniedSnapshots":
			w.WriteHeader(403)
			return
		case "lateMissing":
			if r.URL.Query().Get("continue") == "" {
				fmt.Fprint(w, `{"apiVersion":"snapshot.storage.k8s.io/v1","kind":"VolumeSnapshotList","metadata":{"continue":"next"},"items":[]}`)
				return
			}
		}
	}
	emptyStorageDependents(t, w, r)
}

func TestStorageConsumerScanCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var scan consumerScan
	if !scan.accept(ctx, kube.E(403, "denied")) {
		t.Fatal("a denied resource should still allow independent detail reads")
	}
	cancel()
	if scan.accept(ctx, ctx.Err()) || scan.firstError != context.Canceled {
		t.Fatal("cancelled detail scan attempted to continue")
	}
}

func TestManagedStoragePermissions(t *testing.T) {
	m, err := NewManaged("ingress.crt", `{"admin":"administrator","ops":"operator","view":"viewer"}`, `["lab"]`)
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "managed", Writes: true, Managed: m}
	for role := range map[string]bool{"administrator": true, "operator": true, "viewer": true} {
		for _, ns := range []string{"other", "lab"} {
			for _, op := range []string{"POST /imports", "POST /disks/{name}/copies", "PATCH /disks/{name}/management", "DELETE /disks/{name}/management"} {
				method, path, _ := strings.Cut(op, " ")
				req := httptest.NewRequest(method, "/", nil)
				req.SetPathValue("ns", ns)
				req = req.WithContext(context.WithValue(req.Context(), principalKey{}, principal{"user", role}))
				want := ns == "lab" && (role == "administrator" || role == "operator" && strings.HasSuffix(path, "/copies"))
				if s.permitWrite(req, method+" /api/v1/namespaces/{ns}"+path) != want {
					t.Errorf("%s %s %s", role, ns, path)
				}
			}
		}
	}
}
