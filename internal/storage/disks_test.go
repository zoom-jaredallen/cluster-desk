package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestBlankDisk(t *testing.T) {
	posts := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "POST" || r.URL.Path != "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			return
		}
		posts++
		var body object
		json.NewDecoder(r.Body).Decode(&body)
		spec := group(body, "spec")
		if group(group(spec, "source"), "blank") == nil || len(group(spec, "source")) != 1 || group(body, "metadata")["annotations"] != nil {
			t.Error(body)
		}
		want := object{"resources": object{"requests": object{"storage": "8Gi"}}}
		if posts == 2 {
			want["storageClassName"] = "fast.local"
			want["volumeMode"] = "Block"
			want["accessModes"] = []any{"ReadWriteOnce"}
		}
		if !reflect.DeepEqual(group(spec, "storage"), want) {
			t.Error(body)
		}
		fmt.Fprint(w, `{"metadata":{"uid":"dv"}}`)
	}))
	defer api.Close()
	for _, in := range []BlankCreate{{Name: "data", CapacityGiB: 8},
		{Name: "data", CapacityGiB: 8, StorageClass: "fast.local", VolumeMode: "Block"}} {
		uid, err := CreateBlank(context.Background(), api.Client(), api.URL, "lab", in)
		if err != nil || uid != "dv" {
			t.Fatal(uid, err)
		}
	}
	for _, in := range []BlankCreate{{Name: "bad/name", CapacityGiB: 8},
		{Name: "data"},
		{Name: "data", CapacityGiB: 65537},
		{Name: "data", CapacityGiB: 8, VolumeMode: "bad"},
		{Name: "data", CapacityGiB: 8, StorageClass: "!"}} {
		if _, err := CreateBlank(context.Background(), api.Client(), api.URL, "lab", in); !hasCode(err, 400) {
			t.Error(in, err)
		}
	}
	if posts != 2 {
		t.Error(posts)
	}
}

func TestLargestDiskPreservesBinaryCapacity(t *testing.T) {
	storage, err := requestedStorage("data", 65536, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := storage.Resources.Requests.Storage().Value(); got != 64<<40 {
		t.Fatalf("expected 64 TiB, got %d bytes", got)
	}
}

func TestDetachOnlySecondaryDataVolume(t *testing.T) {
	const vm = `{"metadata":{"uid":"vm","resourceVersion":"9"},"spec":{"runStrategy":"Halted","template":{"spec":{"volumes":[{"name":"os","dataVolume":{"name":"boot"}},{"name":"alias","dataVolume":{"name":"data"}}],"domain":{"devices":{"disks":[{"name":"os","bootOrder":1},{"name":"alias","disk":{}}]}}}}}}`
	for _, tc := range []struct {
		name, from, to     string
		vmi, patch, status int
	}{
		{"controller owner", `"uid"`, `"ownerReferences":[{"controller":true}],"uid"`, 404, 0, 409},
		{"pool", `"uid"`, `"ownerReferences":[{"kind":"VirtualMachinePool","controller":true}],"uid"`, 404, 0, 409},
		{"Flux", `"uid"`, `"labels":{"kustomize.toolkit.fluxcd.io/name":"demo"},"uid"`, 404, 0, 409},
		{"Helm", `"uid"`, `"annotations":{"meta.helm.sh/release-name":"demo"},"uid"`, 404, 0, 409},
		{"starting", `"spec":{"runStrategy"`, `"status":{"printableStatus":"Starting"},"spec":{"runStrategy"`, 404, 0, 409},
		{"pending start", `"spec":{"runStrategy"`, `"status":{"stateChangeRequests":[{"action":"Start"}]},"spec":{"runStrategy"`, 404, 0, 409},
		{"duplicate alias", `"name":"os","dataVolume"`, `"name":"alias","dataVolume"`, 404, 0, 409},
		{"success", "", "", 404, 200, 0},
		{"concurrent edit", "", "", 404, 409, 409},
		{"live instance", "", "", 200, 0, 409},
		{"cannot read VMI", "", "", 403, 0, 403},
		{"autostart", "Halted", "Always", 404, 0, 409},
		{"replaced VM", `"uid":"vm"`, `"uid":"new"`, 404, 0, 409},
		{"replaced DV", "", "", 404, 0, 409},
		{"boot order", `"disk":{}`, `"bootOrder":2`, 404, 0, 409},
		{"implicit boot", `"name":"os","bootOrder":1},{"name":"alias","disk":{}`, `"name":"alias"},{"name":"os"`, 404, 0, 409},
		{"template owned", `"runStrategy"`, `"dataVolumeTemplates":[{"metadata":{"name":"data"}}],"runStrategy"`, 404, 0, 409},
		{"PVC alias", `"dataVolume":{"name":"data"}`, `"persistentVolumeClaim":{"claimName":"data"}`, 404, 0, 409},
		{"duplicate source", `"name":"boot"`, `"name":"data"`, 404, 0, 409},
		{"missing device", `"alias","disk"`, `"other","disk"`, 404, 0, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			patches := 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET /apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes/data":
					fmt.Fprint(w, `{"metadata":{"uid":"dv"}}`)
				case "GET /apis/kubevirt.io/v1/namespaces/lab/virtualmachines/guest":
					fmt.Fprint(w, strings.Replace(vm, tc.from, tc.to, 1))
				case "GET /apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances/guest":
					w.WriteHeader(tc.vmi)
					fmt.Fprint(w, "{}")
				case "PATCH /apis/kubevirt.io/v1/namespaces/lab/virtualmachines/guest":
					patches++
					var got []object
					json.NewDecoder(r.Body).Decode(&got)
					want := []object{{"op": "test", "path": "/metadata/uid", "value": "vm"},
						{"op": "test", "path": "/metadata/resourceVersion", "value": "9"},
						{"op": "remove", "path": "/spec/template/spec/domain/devices/disks/1"},
						{"op": "remove", "path": "/spec/template/spec/volumes/1"}}
					if !reflect.DeepEqual(got, want) || r.Header.Get("Content-Type") != "application/json-patch+json" {
						t.Error(got)
					}
					if tc.patch != 0 {
						w.WriteHeader(tc.patch)
						fmt.Fprint(w, "{}")
					}
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL)
					w.WriteHeader(500)
				}
			}))
			defer api.Close()
			in := Detachment{ExpectedVMUID: "vm", ExpectedDiskUID: "dv", Disk: "data"}
			if tc.name == "replaced DV" {
				in.ExpectedDiskUID = "old"
			}
			err := Detach(context.Background(), api.Client(), api.URL, "lab", "guest", in)
			if tc.status == 0 && err != nil || tc.status != 0 && !hasCode(err, tc.status) {
				t.Fatalf("got %v, want %d", err, tc.status)
			}
			if tc.patch == 0 && patches != 0 || tc.patch != 0 && patches != 1 {
				t.Error(patches)
			}
		})
	}
}

func TestDeferredBlankAttachment(t *testing.T) {
	for _, tc := range []struct {
		source, phase string
		allow         bool
	}{{"blank", "WaitForFirstConsumer", true},
		{"blank", "Succeeded", true},
		{"blank", "Pending", false},
		{"upload", "WaitForFirstConsumer", false},
		{"upload", "Succeeded", false}} {
		patches := 0
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == "PATCH":
				patches++
				fmt.Fprint(w, "{}")
			case strings.Contains(r.URL.Path, "/datavolumes/"):
				fmt.Fprintf(w, `{"metadata":{"uid":"dv"},"spec":{"source":{"%s":{}}},"status":{"phase":"%s"}}`, tc.source, tc.phase)
			case strings.Contains(r.URL.Path, "/virtualmachineinstances/"):
				w.WriteHeader(404)
			default:
				fmt.Fprint(w, `{"metadata":{"uid":"vm","resourceVersion":"1"},"spec":{"runStrategy":"Manual","template":{"spec":{"domain":{}}}}}`)
			}
		}))
		err := Attach(context.Background(), api.Client(), api.URL, "lab", "guest", Attachment{ExpectedVMUID: "vm", ExpectedDiskUID: "dv", Disk: "data", Format: "Blank"})
		api.Close()
		if tc.allow != (err == nil) || tc.allow != (patches == 1) {
			t.Error(tc, err, patches)
		}
	}
}

func TestDetachInstallerRequiresRemainingBootDisk(t *testing.T) {
	var spec object
	err := json.Unmarshal([]byte(`{"template":{"spec":{"volumes":[{"name":"installer","dataVolume":{"name":"iso"}},{"name":"boot","dataVolume":{"name":"target"}}],"domain":{"devices":{"disks":[{"name":"installer","bootOrder":1,"cdrom":{"readonly":true}},{"name":"boot","bootOrder":2,"disk":{"bus":"virtio"}}]}}}}}`), &spec)
	if err != nil {
		t.Fatal(err)
	}
	if vi, di, err := secondaryDisk(spec, "iso"); vi != 0 || di != 0 || err != nil {
		t.Fatal(vi, di, err)
	}
	if _, _, err := secondaryDisk(spec, "target"); !hasCode(err, 409) {
		t.Fatal("allowed detaching boot target")
	}
	tmpl := group(group(spec, "template"), "spec")
	disks := entries(group(group(tmpl, "domain"), "devices"), "disks")
	delete(disks[1].(object), "bootOrder")
	if _, _, err := secondaryDisk(spec, "iso"); !hasCode(err, 409) {
		t.Fatal("allowed detaching sole boot device")
	}
}
