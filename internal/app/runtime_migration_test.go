package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestMigrationDestinationEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, change, want string
		block              bool
	}{
		{"dedicated CPU", "dedicated", "CPU Manager", true},
		{"source host-model feature", "host model", "source CPU model", true},
		{"source launcher constraint", "launcher selector", "observed launcher selectors", false},
		{"node allocatable", "capacity", "launcher requests", false},
		{"in-use capacity", "used", "headroom from observed pod requests", false},
		{"non-shared claim", "ReadWriteOnce", "ReadWriteMany", true},
		{"local volume", "local", "local to", true},
		{"stale PV binding", "rebound", "binding changed", true},
		{"excluded PV topology", "topology", "storage topology", true},
		{"missing CSI driver", "driver missing", "does not register", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := migrationEvidenceFixture(tc.change)
			status, body, writes := migrationEvidenceRequest(t, fixture, http.MethodGet)
			if writes != 0 || status != 200 || !strings.Contains(body, tc.want) || strings.Contains(body, "private-marker") {
				t.Fatalf("GET status=%d writes=%d body=%s, want %q", status, writes, body, tc.want)
			}
			status, body, writes = migrationEvidenceRequest(t, fixture, http.MethodPost)
			if tc.block && (status != 409 || writes != 0 || !strings.Contains(body, tc.want)) {
				t.Fatalf("POST status=%d writes=%d body=%s, expected excluded destination", status, writes, body)
			}
			if !tc.block && (status != 202 || writes != 1) {
				t.Fatalf("POST status=%d writes=%d body=%s, expected advisory evidence", status, writes, body)
			}
		})
	}
}

func TestMigrationMissingOptionalEvidence(t *testing.T) {
	fixture := migrationEvidenceFixture("denied")
	code, body, _ := migrationEvidenceRequest(t, fixture, http.MethodGet)
	if code != 200 || !strings.Contains(body, "observedAt") || !strings.Contains(body, `"state":"unknown"`) ||
		!strings.Contains(body, "Backing volume unavailable") || strings.Contains(body, "private-marker") {
		t.Fatalf("status=%d body=%s", code, body)
	}
	code, body, writes := migrationEvidenceRequest(t, fixture, http.MethodPost)
	if code != 202 || writes != 1 {
		t.Fatalf("status=%d body=%s writes=%d", code, body, writes)
	}
}

func TestMigrationFailureBeforeHandoff(t *testing.T) {
	fixture := migrationEvidenceFixture("")
	fixture[rtMigrations] = `{"items":[{"metadata":{"name":"failed-move","uid":"migration","resourceVersion":"4","creationTimestamp":"2026-01-01T00:00:00Z"},"spec":{"vmiName":"guest"},"status":{"phase":"Failed","phaseTransitionTimestamps":[{"phase":"Failed","phaseTransitionTimestamp":"2026-01-01T00:01:00Z"}],"migrationState":{"failureReason":"Failed to put registers private-marker","sourceNode":"one","targetNode":"two"}}}]}`
	status, body, _ := migrationEvidenceRequest(t, fixture, http.MethodGet)
	for _, want := range []string{`"target":"two"`, `"finished":"2026-01-01T00:01:00Z"`, "CPU registers", "Verify"} {
		if status != 200 || !strings.Contains(body, want) || strings.Contains(body, "private-marker") {
			t.Fatalf("status=%d body=%s, want %q", status, body, want)
		}
	}
}

func migrationEvidenceFixture(change string) map[string]string {
	fixture := runtimeFixture(false)
	fixture[rtCore+"pods"] = `{"items":[{"metadata":{"namespace":"lab","name":"launcher","uid":"launcher","labels":{"kubevirt.io/created-by":"instance","kubevirt.io":"virt-launcher"},"ownerReferences":[{"kind":"VirtualMachineInstance","apiVersion":"kubevirt.io/v1","name":"guest","uid":"instance","controller":true}]},"spec":{"nodeName":"one","containers":[{"name":"compute","resources":{"requests":{"cpu":"2","memory":"2Gi"}}}]},"status":{"phase":"Running"}}]}`
	fixture["/api/v1/pods"] = `{"items":[]}`
	fixture["/api/v1/nodes"] = strings.ReplaceAll(fixture["/api/v1/nodes"], `"nodeInfo"`, `"allocatable":{"cpu":"4","memory":"8Gi","pods":"100"},"nodeInfo"`)
	switch change {
	case "dedicated":
		fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"devices"`, `"cpu":{"dedicatedCpuPlacement":true},"devices"`, 1)
	case "host model":
		fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"devices"`, `"cpu":{"model":"host-model"},"devices"`, 1)
		fixture["/api/v1/nodes"] = strings.Replace(fixture["/api/v1/nodes"], `"host1",`, `"host1","host-model-cpu.node.kubevirt.io/Skylake-Client":"true","host-model-required-features.node.kubevirt.io/avx2":"true",`, 1)
		fixture["/api/v1/nodes"] = strings.Replace(fixture["/api/v1/nodes"], `"host2",`, `"host2","cpu-model-migration.node.kubevirt.io/Skylake-Client":"true",`, 1)
	case "launcher selector":
		fixture[rtCore+"pods"] = strings.Replace(fixture[rtCore+"pods"], `"nodeName":"one"`, `"nodeName":"one","nodeSelector":{"required.zone":"west"}`, 1)
	case "capacity":
		fixture["/api/v1/nodes"] = strings.ReplaceAll(fixture["/api/v1/nodes"], `"memory":"8Gi"`, `"memory":"1Gi"`)
	case "used":
		fixture["/api/v1/pods"] = `{"items":[{"metadata":{"namespace":"work","name":"other","uid":"other","resourceVersion":"1"},"spec":{"nodeName":"two","containers":[{"name":"work","resources":{"requests":{"cpu":"3"}}}]},"status":{"phase":"Running"}}]}`
	case "ReadWriteOnce", "local", "rebound", "topology", "driver missing", "denied", "shared":
		fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"containerDisk":{"image":"test"}`, `"persistentVolumeClaim":{"claimName":"boot-pvc"}`, 1)
		mode := "ReadWriteMany"
		if change == "ReadWriteOnce" {
			mode = change
		}
		fixture[rtCore+"persistentvolumeclaims/boot-pvc"] = fmt.Sprintf(`{"metadata":{"namespace":"lab","name":"boot-pvc","uid":"boot-uid","resourceVersion":"1"},"spec":{"volumeName":"boot-pv","accessModes":[%q]},"status":{"phase":"Bound"}}`, mode)
		fixture["/api/v1/persistentvolumes/boot-pv"] = `{"metadata":{"name":"boot-pv","uid":"pv-uid","resourceVersion":"1"},"spec":{"claimRef":{"namespace":"lab","name":"boot-pvc","uid":"boot-uid"},"csi":{"driver":"storage.example"}},"status":{"phase":"Bound"}}`
		fixture["/apis/storage.k8s.io/v1/csinodes/two"] = `{"metadata":{"name":"two","uid":"driver-uid","resourceVersion":"1","ownerReferences":[{"apiVersion":"v1","kind":"Node","name":"two","uid":"node2"}]},"spec":{"drivers":[{"name":"storage.example"}]}}`
		switch change {
		case "local":
			fixture["/api/v1/persistentvolumes/boot-pv"] = strings.Replace(fixture["/api/v1/persistentvolumes/boot-pv"], `"csi":{"driver":"storage.example"}`, `"local":{"path":"/private-marker"}`, 1)
		case "rebound":
			fixture["/api/v1/persistentvolumes/boot-pv"] = strings.Replace(fixture["/api/v1/persistentvolumes/boot-pv"], "boot-uid", "replacement", 1)
		case "topology":
			fixture["/api/v1/persistentvolumes/boot-pv"] = strings.Replace(fixture["/api/v1/persistentvolumes/boot-pv"], `"csi"`, `"nodeAffinity":{"required":{"nodeSelectorTerms":[{"matchExpressions":[{"key":"kubernetes.io/hostname","operator":"In","values":["host1"]}]}]}},"csi"`, 1)
		case "driver missing":
			fixture["/apis/storage.k8s.io/v1/csinodes/two"] = strings.Replace(fixture["/apis/storage.k8s.io/v1/csinodes/two"], "storage.example", "different.example", 1)
		case "denied":
			fixture["/api/v1/persistentvolumes/boot-pv"] = "deny"
			fixture["/api/v1/pods"] = "deny"
		}
	}
	return fixture
}

func migrationEvidenceRequest(t *testing.T, fixture map[string]string, method string) (int, string, int) {
	t.Helper()
	writes := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer migration-caller" {
			t.Error("caller identity lost")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			writes++
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if r.URL.Path == rtCore+"pods" && r.URL.Query().Get("labelSelector") != "" &&
			r.URL.Query().Get("labelSelector") != "kubevirt.io/created-by=instance" &&
			r.URL.Query().Get("labelSelector") != "kubevirt.io/created-by=instance,kubevirt.io/migrationJobUID=move-uid" {
			t.Errorf("wrong launcher selector %q", r.URL.RawQuery)
		}
		if r.URL.Path == "/api/v1/pods" && r.URL.Query().Get("fieldSelector") != "spec.nodeName=two" {
			t.Errorf("capacity scan was not limited to the destination: %q", r.URL.RawQuery)
		}
		body, found := fixture[r.URL.Path]
		if !found || body == "deny" {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"message":"private-marker"}`)
			return
		}
		io.WriteString(w, body)
	}))
	defer upstream.Close()
	s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	action, input := "runtime", ""
	if method == http.MethodPost {
		action, input = "migrate", rtMove
	}
	r := httptest.NewRequest(method, "/api/v1/namespaces/lab/vms/guest/"+action, strings.NewReader(input))
	r.Header.Set("Authorization", "Bearer migration-caller")
	r.Header.Set("X-ClusterDesk-VM-UID", "vm")
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w.Code, w.Body.String(), writes
}

func TestMigrationSchedulingReportsMatchedLauncher(t *testing.T) {
	fixture := migrationEvidenceFixture("")
	fixture[rtMigrations] = `{"items":[{"metadata":{"namespace":"lab","name":"active-move","uid":"move-uid","resourceVersion":"4"},"spec":{"vmiName":"guest","addedNodeSelector":{"kubernetes.io/hostname":"host2"}},"status":{"phase":"Scheduling"}}]}`
	fixture[rtCore+"pods"] = `{"items":[{"metadata":{"namespace":"lab","name":"target-launcher","uid":"launcher","labels":{"kubevirt.io/created-by":"instance","kubevirt.io/migrationJobUID":"move-uid","kubevirt.io":"virt-launcher"},"ownerReferences":[{"apiVersion":"kubevirt.io/v1","kind":"VirtualMachineInstance","name":"guest","uid":"instance","controller":true}]},"status":{"phase":"Pending","conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable","message":"private-marker"}]}}]}`
	status, body, _ := migrationEvidenceRequest(t, fixture, http.MethodGet)
	for _, want := range []string{`"targetPod":"target-launcher"`, `"requestedHost":"host2"`, "scheduler cannot place", `"active":true`} {
		if status != 200 || !strings.Contains(body, want) || strings.Contains(body, "private-marker") {
			t.Fatalf("status=%d body=%s, want %q", status, body, want)
		}
	}

	fixture[rtCore+"pods"] = strings.Replace(fixture[rtCore+"pods"], `"uid":"instance","controller"`, `"uid":"replaced","controller"`, 1)
	status, body, _ = migrationEvidenceRequest(t, fixture, http.MethodGet)
	if status != 200 || strings.Contains(body, "target-launcher") {
		t.Fatalf("status=%d body=%s contained a launcher from another instance", status, body)
	}
}

func TestMigrationDeniedListKeepsMatchedInstanceState(t *testing.T) {
	fixture := migrationEvidenceFixture("")
	fixture[rtMigrations] = "deny"
	fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"nodeName":"one"`, `"nodeName":"one","migrationState":{"migrationUid":"old-move","sourceNode":"one","targetNode":"two","mode":"PreCopy","failed":true}`, 1)
	status, body, _ := migrationEvidenceRequest(t, fixture, http.MethodGet)
	if status != 200 || !strings.Contains(body, `"uid":"old-move"`) || !strings.Contains(body, `"stage":"Transfer failed"`) ||
		!strings.Contains(body, "Migration requests are unavailable") || strings.Contains(body, "private-marker") {
		t.Fatalf("status=%d body=%s", status, body)
	}
	status, body, writes := migrationEvidenceRequest(t, fixture, http.MethodPost)
	if status != 403 || writes != 0 || strings.Contains(body, "private-marker") {
		t.Fatalf("status=%d body=%s writes=%d", status, body, writes)
	}
}

func TestMigrationStorageUsesVolumeSourceSemantics(t *testing.T) {
	for _, tc := range []struct {
		name, fixture, source, status, want string
	}{
		{
			"ephemeral PVC overlay", "ReadWriteOnce",
			`"ephemeral":{"persistentVolumeClaim":{"claimName":"boot-pvc"}}`,
			"", "Ephemeral backing claim",
		},
		{
			"host disk translated from PVC", "shared",
			`"hostDisk":{"path":"/private-marker","type":"Disk"}`,
			`"volumeStatus":[{"name":"boot","persistentVolumeClaimInfo":{"claimName":"boot-pvc","accessModes":["ReadWriteMany"]}}]`,
			"The claim is bound",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := migrationEvidenceFixture(tc.fixture)
			fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"persistentVolumeClaim":{"claimName":"boot-pvc"}`, tc.source, 1)
			if tc.status != "" {
				fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"volumeStatus":[]`, tc.status, 1)
			}
			code, body, writes := migrationEvidenceRequest(t, fixture, http.MethodGet)
			if code != 200 || writes != 0 || !strings.Contains(body, tc.want) || strings.Contains(body, "private-marker") {
				t.Fatalf("status=%d writes=%d body=%s, want %q", code, writes, body, tc.want)
			}
			code, body, writes = migrationEvidenceRequest(t, fixture, http.MethodPost)
			if code != 202 || writes != 1 {
				t.Fatalf("status=%d writes=%d body=%s", code, writes, body)
			}
		})
	}
}

func TestRuntimeMigrationOrdersRetainedAndListedOutcomes(t *testing.T) {
	const cancelled = `{"migrationUid":"retained","sourceNode":"one","targetNode":"cancelled-target","completed":true,"abortStatus":"Succeeded","startTimestamp":"2026-01-01T00:03:00Z","endTimestamp":"2026-01-01T00:04:00Z"}`
	const earlier = `{"metadata":{"name":"earlier","uid":"earlier","creationTimestamp":"2026-01-01T00:01:00Z"},"spec":{"vmiName":"guest"},"status":{"phase":"Succeeded","migrationState":{"completed":true,"targetNode":"previous-target","endTimestamp":"2026-01-01T00:02:00Z"}}}`
	const later = `{"metadata":{"name":"later","uid":"later","creationTimestamp":"2026-01-01T00:05:00Z"},"spec":{"vmiName":"guest"},"status":{"phase":"Failed","phaseTransitionTimestamps":[{"phase":"Failed","phaseTransitionTimestamp":"2026-01-01T00:06:00Z"}]}}`
	const tie = `{"metadata":{"name":"tied","uid":"tied"},"spec":{"vmiName":"guest"},"status":{"phase":"Succeeded","phaseTransitionTimestamps":[{"phase":"Succeeded","phaseTransitionTimestamp":"2026-01-01T00:04:00Z"}]}}`
	const undated = `{"metadata":{"name":"undated","uid":"undated"},"spec":{"vmiName":"guest"},"status":{"phase":"Succeeded"}}`
	const pending = `{"metadata":{"name":"pending","uid":"move-uid","resourceVersion":"3","creationTimestamp":"2026-01-01T00:05:00Z"},"spec":{"vmiName":"guest"},"status":{"phase":"Pending"}}`
	for _, tc := range []struct {
		name, state, listed          string
		uid, phase, finished, target string
		active                       bool
	}{
		{"earlier success", cancelled, earlier, "retained", "Cancelled", "2026-01-01T00:04:00Z", "cancelled-target", false},
		{"later pre-handoff failure", cancelled, later, "later", "Failed", "2026-01-01T00:06:00Z", "", false},
		{"equal outcome timestamps", cancelled, tie, "retained", "Cancelled", "2026-01-01T00:04:00Z", "cancelled-target", false},
		{"undated listed result", cancelled, undated, "retained", "Cancelled", "2026-01-01T00:04:00Z", "cancelled-target", false},
		{"undated retained result", `{"migrationUid":"retained","completed":true,"failed":true}`, earlier, "retained", "Failed", "", "", false},
		{"new pending request", cancelled, pending, "move-uid", "Pending", "", "", true},
		{"active retained request", `{"migrationUid":"retained","mode":"PreCopy","startTimestamp":"2026-01-01T00:03:00Z"}`, earlier, "retained", "Running", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := migrationEvidenceFixture("")
			fixture[rtVMI] = strings.Replace(fixture[rtVMI], `"nodeName":"one"`, `"nodeName":"one","migrationState":`+tc.state, 1)
			fixture[rtMigrations] = `{"items":[` + tc.listed + `]}`
			status, body, _ := migrationEvidenceRequest(t, fixture, http.MethodGet)
			var review client.VMRuntime
			if status != 200 || json.Unmarshal([]byte(body), &review) != nil || review.Migration == nil {
				t.Fatalf("status=%d body=%s", status, body)
			}
			m := review.Migration
			if m.UID != tc.uid || m.Phase != tc.phase || m.Finished != tc.finished || m.Target != tc.target || m.Active != tc.active || m.CancelReason == "" {
				t.Fatalf("got progress %+v, want uid=%s phase=%s finished=%s target=%s active=%t and cancellation unavailable", *m, tc.uid, tc.phase, tc.finished, tc.target, tc.active)
			}
		})
	}
}
