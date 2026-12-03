package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const placementNode = `{"metadata":{"name":"worker.example","uid":"host-1","labels":{"kubernetes.io/arch":"amd64","kubevirt.io/schedulable":"true"}},"spec":{"taints":[{"key":"worker","value":"lab","effect":"NoSchedule"},{"key":"soft","effect":"PreferNoSchedule"}]},"status":{"nodeInfo":{"architecture":"amd64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}]}}`
const placementDisk = `{"metadata":{"uid":"disk-1","annotations":{"clusterdesk.local/format":"ISO"}},"spec":{"source":{"upload":{}}},"status":{"phase":"WaitForFirstConsumer","claimName":"claim"}}`
const placementClaim = `{"metadata":{"uid":"claim-1","ownerReferences":[{"apiVersion":"cdi.kubevirt.io/v1beta1","kind":"DataVolume","name":"disk","uid":"disk-1","controller":true}]},"spec":{"volumeMode":"Filesystem"},"status":{"phase":"Pending"}}`
const jobsPath = "/apis/batch/v1/namespaces/lab/jobs"

func reviewedPlacement() Placement {
	return Placement{Node: "worker.example", ExpectedNodeUID: "host-1", Architecture: "amd64", Tolerations: []Toleration{{Key: "worker", Value: "lab", Effect: "NoSchedule", Operator: "Equal"}}}
}
func placementAPI(t *testing.T, node, disk, claim string, write http.HandlerFunc) *httptest.Server {
	t.Helper()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/nodes/worker.example":
			if node == "denied" {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, node)
		case "GET /apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes/disk":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, disk)
		case "GET /api/v1/namespaces/lab/persistentvolumeclaims/claim":
			io.WriteString(w, claim)
		default:
			if write != nil {
				write(w, r)
				return
			}
			if r.Method == "GET" && strings.HasPrefix(r.URL.Path, jobsPath+"/") {
				w.WriteHeader(404)
				return
			}
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(api.Close)
	return api
}
func checkPlacement(t *testing.T, spec object) {
	t.Helper()
	if spec["nodeName"] != nil || group(spec, "nodeSelector")["kubernetes.io/arch"] != "amd64" {
		t.Error("incorrect scheduler constraints", spec)
	}
	affinity := group(group(spec, "affinity"), "nodeAffinity")
	terms := entries(group(affinity, "requiredDuringSchedulingIgnoredDuringExecution"), "nodeSelectorTerms")
	expected := []any{object{"matchFields": []any{object{"key": "metadata.name", "operator": "In", "values": []any{"worker.example"}}}}}
	if !reflect.DeepEqual(terms, expected) {
		t.Error("expected named-node affinity", terms)
	}
	tolerations := []any{object{"key": "worker", "value": "lab", "effect": "NoSchedule", "operator": "Equal"}}
	if !reflect.DeepEqual(spec["tolerations"], tolerations) {
		t.Error("expected exact NoSchedule toleration", spec["tolerations"])
	}
}
func TestBindingUsesOneBoundedReadOnlyJob(t *testing.T) {
	for _, tc := range []struct {
		concurrent bool
		disk, mode string
	}{
		{false, placementDisk, "Filesystem"}, {true, placementDisk, "Filesystem"},
		{false, strings.Replace(strings.Replace(placementDisk, `"upload":{}`, `"http":{"url":"https://images.example/test.iso"}`, 1), `"annotations":{`, `"annotations":{"clusterdesk.local/image":"true",`, 1), "Block"},
	} {
		concurrent := tc.concurrent
		var lock sync.Mutex
		var job object
		api := placementAPI(t, placementNode, tc.disk, strings.Replace(placementClaim, "Filesystem", tc.mode, 1), func(w http.ResponseWriter, r *http.Request) {
			lock.Lock()
			defer lock.Unlock()
			if r.Method == "GET" && strings.HasPrefix(r.URL.Path, jobsPath+"/") {
				if job == nil {
					w.WriteHeader(404)
					return
				}
				json.NewEncoder(w).Encode(job)
				return
			}
			if r.Method != "POST" || r.URL.Path != jobsPath || job != nil {
				t.Errorf("unexpected duplicate write %s", r.URL.Path)
				w.WriteHeader(500)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&job); err != nil {
				t.Error(err)
				return
			}
			owner := entries(group(job, "metadata"), "ownerReferences")[0].(object)
			if owner["uid"] != "disk-1" || owner["kind"] != "DataVolume" {
				t.Error(owner)
			}
			spec := group(job, "spec")
			if spec["backoffLimit"] != float64(0) || spec["activeDeadlineSeconds"] != float64(180) || spec["ttlSecondsAfterFinished"] != float64(300) {
				t.Error("unbounded job", spec)
			}
			pod := group(group(spec, "template"), "spec")
			checkPlacement(t, pod)
			if pod["automountServiceAccountToken"] != false || group(pod, "securityContext")["runAsNonRoot"] != true || pod["restartPolicy"] != "Never" {
				t.Error("invalid pod profile", pod)
			}
			container := entries(pod, "containers")[0].(object)
			if tc.mode == "Block" {
				if container["volumeMounts"] != nil || !reflect.DeepEqual(container["volumeDevices"], []any{object{"name": "target", "devicePath": "/dev/target"}}) {
					t.Error("unexpected raw device mapping", container)
				}
			} else if container["volumeDevices"] != nil || entries(container, "volumeMounts")[0].(object)["readOnly"] != true {
				t.Error("unexpected filesystem mapping", container)
			}
			claim := group(entries(pod, "volumes")[0].(object), "persistentVolumeClaim")
			if container["image"] != bindingImage || !reflect.DeepEqual(container["command"], []any{"/bin/true"}) || claim["readOnly"] != true || claim["claimName"] != "claim" {
				t.Error("unexpected consumer", pod)
			}
			if concurrent {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(201)
		})
		p, err := ReviewNode(context.Background(), api.Client(), api.URL, "worker.example")
		if err != nil || !reflect.DeepEqual(p, reviewedPlacement()) {
			t.Fatal(p, err)
		}
		in := BindRequest{ExpectedDiskUID: "disk-1", Placement: p}
		first, err := BindUpload(context.Background(), api.Client(), api.URL, "lab", "disk", in)
		if err != nil || first.Job == "" {
			t.Fatal(first, err)
		}
		repeat, err := BindUpload(context.Background(), api.Client(), api.URL, "lab", "disk", in)
		if err != nil || repeat != first {
			t.Fatal(repeat, err)
		}
	}
}
func TestBindingRejectsDriftAndUnownedClaims(t *testing.T) {
	for _, tc := range []struct {
		label, node, disk, claim string
		status                   int
	}{
		{"node access denied", "denied", placementDisk, placementClaim, 403},
		{"replaced node", strings.Replace(placementNode, "host-1", "host-2", 1), placementDisk, placementClaim, 409},
		{"taint drift", strings.Replace(placementNode, "lab", "changed", 1), placementDisk, placementClaim, 409},
		{"eviction taint", strings.Replace(placementNode, "NoSchedule", "NoExecute", 1), placementDisk, placementClaim, 409},
		{"not ready", strings.Replace(placementNode, "True", "False", 1), placementDisk, placementClaim, 409},
		{"cordoned", strings.Replace(placementNode, `"taints"`, `"unschedulable":true,"taints"`, 1), placementDisk, placementClaim, 409},
		{"replaced disk", placementNode, strings.Replace(placementDisk, "disk-1", "disk-2", 1), placementClaim, 409},
		{"deleting disk", placementNode, strings.Replace(placementDisk, `"uid"`, `"deletionTimestamp":"2026-01-01T00:00:00Z","uid"`, 1), placementClaim, 409},
		{"complete upload", placementNode, strings.Replace(placementDisk, "WaitForFirstConsumer", "Succeeded", 1), placementClaim, 409},
		{"wrong owner", placementNode, placementDisk, strings.Replace(placementClaim, "disk-1", "disk-2", 1), 409},
		{"noncontrolling owner", placementNode, placementDisk, strings.Replace(placementClaim, "true", "false", 1), 409},
		{"unknown mode", placementNode, placementDisk, strings.Replace(placementClaim, "Filesystem", "Unknown", 1), 409},
		{"already bound", placementNode, placementDisk, strings.Replace(placementClaim, "Pending", "Bound", 1), 409},
	} {
		t.Run(tc.label, func(t *testing.T) {
			api := placementAPI(t, tc.node, tc.disk, tc.claim, nil)
			_, err := BindUpload(context.Background(), api.Client(), api.URL, "lab", "disk", BindRequest{"disk-1", reviewedPlacement()})
			if !hasCode(err, tc.status) {
				t.Fatal(err)
			}
		})
	}
}
func TestVMPlacementRequiresMatchingGuestAndExactTaints(t *testing.T) {
	disk := strings.Replace(placementDisk, "WaitForFirstConsumer", "Succeeded", 1)
	api := placementAPI(t, placementNode, disk, placementClaim, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/virtualmachines") {
			t.Error("unexpected request", r.URL.Path)
		}
		var vm object
		if err := json.NewDecoder(r.Body).Decode(&vm); err != nil {
			t.Error(err)
			return
		}
		checkPlacement(t, group(group(group(vm, "spec"), "template"), "spec"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(vm)
	})
	p := reviewedPlacement()
	in := VMCreate{Name: "guest", CPU: 1, MemoryGiB: 2, Architecture: "amd64", Disk: "disk", ExpectedDiskUID: "disk-1", Placement: &p}
	create := func() error { return CreateVM(context.Background(), api.Client(), api.URL, "lab", in) }
	if err := create(); err != nil {
		t.Fatal(err)
	}
	in.Architecture = "arm64"
	if err := create(); !hasCode(err, 409) {
		t.Fatal(err)
	}
	in.Architecture = "amd64"
	p.Tolerations[0].Operator = "Exists"
	if err := create(); !hasCode(err, 409) {
		t.Fatal(err)
	}
	p.Tolerations = nil
	if err := create(); !hasCode(err, 400) {
		t.Fatal(err)
	}
}
