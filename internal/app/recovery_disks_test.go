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
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const (
	recoveryContentsPath   = "/apis/snapshot.kubevirt.io/v1beta1/namespaces/lab/virtualmachinesnapshotcontents/vmsnapshot-content-snap-id"
	recoveryCSIPath        = "/apis/snapshot.storage.k8s.io/v1/namespaces/lab/volumesnapshots/vmsnapshot-snap-id-volume-root"
	recoveryCSIBindingPath = "/apis/snapshot.storage.k8s.io/v1/volumesnapshotcontents/csi-root-content"
	recoveryRestoresPath   = "/apis/snapshot.kubevirt.io/v1beta1/namespaces/lab/virtualmachinerestores"
	recoveryDisksPath      = "/api/v1/namespaces/lab/vms/guest/recovery/saved/disks"
	recoveryVMWithDisk     = `{"metadata":{"namespace":"lab","name":"guest","uid":"original","resourceVersion":"11"},"spec":{"runStrategy":"Halted","template":{"spec":{"domain":{},"volumes":[{"name":"root","persistentVolumeClaim":{"claimName":"disk"}}]}}},"status":{"printableStatus":"Stopped"}}`
	recoveryBoundSnapshot  = `{"metadata":{"namespace":"lab","name":"saved","uid":"snap-id","resourceVersion":"22"},"spec":{"source":{"apiGroup":"kubevirt.io","kind":"VirtualMachine","name":"guest"}},"status":{"phase":"Succeeded","sourceUID":"original","readyToUse":true,"virtualMachineSnapshotContentName":"vmsnapshot-content-snap-id","snapshotVolumes":{"includedVolumes":["root"],"excludedVolumes":["extra"]}}}`
	recoveryCapturedRoot   = `{"metadata":{"namespace":"lab","name":"vmsnapshot-content-snap-id","uid":"content-id","resourceVersion":"33"},"spec":{"virtualMachineSnapshotName":"saved","source":{"virtualMachine":{"metadata":{"namespace":"lab","name":"guest","uid":"original","annotations":{"private":"never-expose-this"}},"spec":{"template":{"spec":{"domain":{},"volumes":[{"name":"root","persistentVolumeClaim":{"claimName":"disk"}},{"name":"extra","persistentVolumeClaim":{"claimName":"extra-data"}},{"name":"seed","cloudInitNoCloud":{"userData":"never-expose-this"}}]}}}}},"volumeBackups":[{"volumeName":"root","volumeSnapshotName":"vmsnapshot-snap-id-volume-root","persistentVolumeClaim":{"metadata":{"namespace":"lab","name":"disk","uid":"claim-id"}}}]},"status":{"readyToUse":true}}`
	recoveryCSIRoot        = `{"metadata":{"namespace":"lab","name":"vmsnapshot-snap-id-volume-root","uid":"csi-id","resourceVersion":"44","ownerReferences":[{"apiVersion":"snapshot.kubevirt.io/v1beta1","kind":"VirtualMachineSnapshotContent","name":"vmsnapshot-content-snap-id","uid":"content-id","controller":true}]},"spec":{"source":{"persistentVolumeClaimName":"disk"},"volumeSnapshotClassName":"longhorn"},"status":{"boundVolumeSnapshotContentName":"csi-root-content","readyToUse":true,"restoreSize":"1Gi"}}`
	recoveryCSIRootBinding = `{"metadata":{"name":"csi-root-content","uid":"csi-content-id","resourceVersion":"55"},"spec":{"volumeSnapshotRef":{"name":"vmsnapshot-snap-id-volume-root","namespace":"lab","uid":"csi-id"},"driver":"driver.longhorn.io","deletionPolicy":"Delete","volumeSnapshotClassName":"longhorn","source":{"volumeHandle":"never-expose-this"},"sourceVolumeMode":"Filesystem"},"status":{"snapshotHandle":"never-expose-this","readyToUse":true,"restoreSize":1073741824}}`
	recoveryRootRestore    = `{"metadata":{"namespace":"lab","name":"restored","uid":"restore-id","resourceVersion":"66","annotations":{"clusterdesk.local/source-snapshot-uid":"snap-id"}},"spec":{"virtualMachineSnapshotName":"saved","target":{"apiGroup":"kubevirt.io","kind":"VirtualMachine","name":"copy"}},"status":{"complete":true,"restores":[{"volumeName":"root","persistentVolumeClaim":"copy-root","volumeSnapshotName":"vmsnapshot-snap-id-volume-root"}]}}`
)

func TestRecoveryDisks(t *testing.T) {
	for _, tc := range []struct {
		name, uid, query, path, replace, with, state string
		code, fail                                   int
	}{
		{name: "partial capture", state: "ready", code: 200},
		{name: "configuration references alongside a ready disk", path: recoveryContentsPath,
			replace: `"persistentVolumeClaim":{"claimName":"extra-data"}`,
			with:    `"containerDisk":{"image":"image"}`, state: "ready", code: 200},
		{name: "cyclic restore history", path: recoveryRestoresPath, state: "ready", code: 200},
		{name: "denied restore history", path: recoveryRestoresPath, fail: 403, state: "ready", code: 200},
		{name: "missing VM UID", uid: "-", code: 400},
		{name: "missing snapshot UID", query: "-", code: 400},
		{name: "replaced VM", uid: "old", code: 409},
		{name: "replaced snapshot", query: "snapshotUID=old", code: 409},
		{name: "source unobserved", path: recoverySnapshots + "/saved", replace: `"sourceUID":"original",`, with: "", code: 409},
		{name: "denied VM", path: recoveryVMs + "guest", fail: 403, code: 403},
		{name: "missing snapshot API", path: recoverySnapshots + "/saved", fail: 404, code: 404},
		{name: "denied content", path: recoveryContentsPath, fail: 403, code: 200, state: "unknown"},
		{name: "denied CSI", path: recoveryCSIPath, fail: 403, code: 200, state: "unknown"},
		{name: "missing CSI", path: recoveryCSIPath, fail: 404, code: 200, state: "unknown"},
		{name: "changed CSI owner", path: recoveryCSIPath, replace: "content-id", with: "other-content", code: 200, state: "unknown"},
		{name: "changed CSI binding", path: recoveryCSIBindingPath, replace: `"uid":"csi-id"`, with: `"uid":"recreated"`, code: 200, state: "unknown"},
		{name: "CSI failure", path: recoveryCSIPath, replace: `"readyToUse":true`, with: `"readyToUse":false,"error":{"message":"never-expose-this"}`, code: 200, state: "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uid, query := tc.uid, tc.query
			if uid == "" {
				uid = "original"
			}
			if query == "" {
				query = "snapshotUID=snap-id"
			}
			r := httptest.NewRequest(http.MethodGet, recoveryDisksPath+"?"+query, nil)
			r.Header.Set("Authorization", "Bearer caller")
			if uid != "-" {
				r.Header.Set("X-ClusterDesk-VM-UID", uid)
			}
			restorePages := 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Header.Get("Authorization") != "Bearer caller" || r.Method != http.MethodGet {
					t.Error("disk tracing used an unexpected identity or method")
				}
				fixture := map[string]string{
					recoveryVMs + "guest":        recoveryVMWithDisk,
					recoverySnapshots + "/saved": recoveryBoundSnapshot,
					recoveryContentsPath:         recoveryCapturedRoot,
					recoveryCSIPath:              recoveryCSIRoot,
					recoveryCSIBindingPath:       recoveryCSIRootBinding,
					recoveryRestoresPath:         fmt.Sprintf(`{"items":[%s,%s]}`, recoveryRootRestore, strings.NewReplacer("restored", "older", "copy-root", "older-root", "snap-id\"", "old-id\"").Replace(recoveryRootRestore)),
				}[r.URL.Path]
				if fixture == "" {
					t.Errorf("unexpected request %s", r.URL.String())
					recoveryFailure(w, 404)
					return
				}
				if tc.name == "cyclic restore history" && r.URL.Path == recoveryRestoresPath {
					restorePages++
					item := strings.Replace(recoveryRootRestore, "restored", fmt.Sprintf("restore-%d", restorePages), 1)
					fmt.Fprintf(w, `{"metadata":{"continue":"%s"},"items":[%s]}`, []string{"a", "b"}[restorePages%2], item)
					return
				}
				if r.URL.Path == tc.path {
					if tc.fail != 0 {
						recoveryFailure(w, tc.fail)
						return
					}
					fixture = strings.Replace(fixture, tc.replace, tc.with, 1)
				}
				io.WriteString(w, fixture)
			}))
			defer api.Close()
			s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: api.URL, Transport: http.DefaultTransport}}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != tc.code || strings.Contains(w.Body.String(), "never-expose-this") || strings.Contains(w.Body.String(), "upstream Forbidden") {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
			if tc.code != 200 {
				return
			}
			var report struct {
				Coverage, ObservedAt, RestoreIssue string
				Volumes                            []struct {
					Name, State, SourceClaim, Driver string
					Restores                         []struct{ Claim, State string }
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			states := map[string]string{}
			for _, disk := range report.Volumes {
				states[disk.Name] = disk.State
				if tc.state == "ready" && disk.Name == "root" && tc.path != recoveryRestoresPath {
					if disk.SourceClaim != "disk" || disk.Driver != "driver.longhorn.io" || len(disk.Restores) != 1 || disk.Restores[0].State != "complete" || disk.Restores[0].Claim != "copy-root" {
						t.Fatalf("unexpected disk evidence: %s", w.Body.String())
					}
				}
			}
			wantCoverage, wantExtra := "partial", "omitted"
			if tc.with == `"containerDisk":{"image":"image"}` {
				wantCoverage, wantExtra = "complete", "configuration"
			}
			if tc.name == "cyclic restore history" && (restorePages != 3 || !strings.Contains(report.RestoreIssue, "incomplete") || strings.Count(w.Body.String(), `"claim":"copy-root"`) != 2) {
				t.Fatalf("read %d restore pages, body %s", restorePages, w.Body)
			}
			if tc.path == recoveryRestoresPath && tc.fail == 403 && !strings.Contains(report.RestoreIssue, "Access denied") {
				t.Fatalf("missing partial history notice: %s", w.Body.String())
			}
			if report.ObservedAt == "" || report.Coverage != wantCoverage || states["root"] != tc.state || states["extra"] != wantExtra || tc.state == "ready" && states["seed"] != "configuration" {
				t.Fatalf("unexpected coverage: %s", w.Body.String())
			}
		})
	}
}

func TestRecoveryCopyRechecksCapturedCSI(t *testing.T) {
	const copy = `{"action":"restore","name":"copy","snapshot":"saved","snapshotUID":"snap-id"}`
	for _, tc := range []struct {
		name                    string
		fail, bindingFail, want int
		contentPending          bool
	}{
		{"CSI not ready", 0, 0, 409, false},
		{"CSI not ready and binding denied", 0, 403, 409, false},
		{"CSI read denied to older caller", 403, 0, 202, false},
		{"KubeVirt content not ready", 0, 0, 409, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			w := serveRecovery(t, "original", copy, true, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case recoveryVMs + "copy":
					recoveryFailure(w, 404)
				case recoverySnapshots + "/saved":
					io.WriteString(w, recoveryBoundSnapshot)
				case recoveryContentsPath:
					content := recoveryCapturedRoot
					if tc.contentPending {
						content = strings.Replace(content, `"readyToUse":true`, `"readyToUse":false`, 1)
					}
					io.WriteString(w, content)
				case recoveryCSIPath:
					if tc.contentPending {
						io.WriteString(w, recoveryCSIRoot)
					} else if tc.fail != 0 {
						recoveryFailure(w, tc.fail)
					} else {
						io.WriteString(w, strings.Replace(recoveryCSIRoot, `"readyToUse":true`, `"readyToUse":false`, 1))
					}
				case recoveryCSIBindingPath:
					if tc.bindingFail != 0 {
						recoveryFailure(w, tc.bindingFail)
						return
					}
					io.WriteString(w, recoveryCSIRootBinding)
				case recoveryClones:
					writes++
					io.WriteString(w, "{}")
				default:
					t.Errorf("unexpected request %s", r.URL)
					recoveryFailure(w, 404)
				}
			})
			if w.Code != tc.want || writes != map[int]int{202: 1}[tc.want] {
				t.Fatalf("got %d writes %d: %s", w.Code, writes, w.Body.String())
			}
		})
	}
}

func TestRecoveryDisksCancelsCSIRead(t *testing.T) {
	started, cancelled := make(chan struct{}), make(chan struct{})
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case recoveryVMs + "guest":
			io.WriteString(w, recoveryVMWithDisk)
		case recoverySnapshots + "/saved":
			io.WriteString(w, recoveryBoundSnapshot)
		case recoveryContentsPath:
			io.WriteString(w, recoveryCapturedRoot)
		case recoveryCSIPath:
			close(started)
			<-r.Context().Done()
			close(cancelled)
		default:
			t.Errorf("continued reading after cancellation: %s", r.URL.Path)
			recoveryFailure(w, 404)
		}
	}))
	defer api.Close()
	s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: api.URL, Transport: http.DefaultTransport}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := httptest.NewRequest(http.MethodGet, recoveryDisksPath+"?snapshotUID=snap-id", nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer caller")
	r.Header.Set("X-ClusterDesk-VM-UID", "original")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Handler().ServeHTTP(w, r)
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("CSI request did not start")
	}
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("CSI read remained in flight")
	}
	select {
	case <-done:
		if w.Body.Len() != 0 {
			t.Fatalf("cancelled read published a report: %s", w.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("disk review did not stop")
	}
}
