package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const editableGuest = `{"metadata":{"resourceVersion":"82","uid":"original"},"status":{"printableStatus":"Stopped"},"spec":{"runStrategy":"Manual","template":{"spec":{"domain":{"cpu":{"cores":2,"model":"host-model"},"resources":{"requests":{"memory":"2Gi"}},"devices":{"disks":[{"name":"boot","disk":{"bus":"virtio"},"bootOrder":2},{"name":"installer","cdrom":{"readonly":true},"bootOrder":1}],"interfaces":[{"name":"boot","masquerade":{}}]}}}}}}`

func TestVMSettings(t *testing.T) {
	const update = `{"resourceVersion":"82","cpu":4,"memoryMiB":4096,"bootOrder":{"disk/boot":1,"disk/installer":0,"interface/boot":2}}`
	const prefix = "/apis/kubevirt.io/v1/namespaces/lab/"
	for _, tc := range []struct {
		name, body, replace, with string
		vmi, want                 int
	}{
		{"read", "", "", "", 404, 200},
		{"edit", update, "", "", 404, 204},
		{"stale", `{"resourceVersion":"81","cpu":3}`, "", "", 404, 409},
		{"replacement", update, "original", "other", 404, 409},
		{"missing uid", update, "", "", 404, 400},
		{"read only", update, "", "", 404, 403},
		{"running instance", update, "", "", 200, 409},
		{"cannot check instance", update, "", "", 403, 403},
		{"auto start", update, "Manual", "Always", 404, 409},
		{"pending start", update, `"printableStatus"`, `"stateChangeRequests":[{"action":"Start"}],"printableStatus"`, 404, 409},
		{"deleting", update, `"uid"`, `"deletionTimestamp":"now","uid"`, 404, 409},
		{"not stopped", update, "Stopped", "Starting", 404, 409},
		{"invalid cpu", `{"resourceVersion":"82","cpu":0}`, "", "", 404, 400},
		{"invalid memory", `{"resourceVersion":"82","memoryMiB":1048577}`, "", "", 404, 400},
		{"unknown field", `{"resourceVersion":"82","domain":{}}`, "", "", 404, 400},
		{"incomplete order", `{"resourceVersion":"82","bootOrder":{"disk/boot":1}}`, "", "", 404, 400},
		{"duplicate order", strings.Replace(update, `"interface/boot":2`, `"interface/boot":1`, 1), "", "", 404, 400},
		{"instance type", update, `"runStrategy"`, `"instancetype":{"name":"large"},"runStrategy"`, 404, 422},
		{"complex topology", update, `"cores":2`, `"cores":2,"sockets":2`, 404, 422},
		{"unequal memory", update, `"cpu":{`, `"memory":{"guest":"1Gi"},"cpu":{`, 404, 422},
		{"patch denied", update, "", "", 404, 403},
		{"patch conflict", update, "", "", 404, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var patch any
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer caller" {
					t.Error("caller credential missing")
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET " + prefix + "virtualmachines/guest":
					w.Write([]byte(strings.Replace(editableGuest, tc.replace, tc.with, 1)))
				case "GET " + prefix + "virtualmachineinstances/guest":
					w.WriteHeader(tc.vmi)
					w.Write([]byte("{}"))
				case "PATCH " + prefix + "virtualmachines/guest":
					if r.Header.Get("Content-Type") != "application/json-patch+json" {
						t.Error("wrong patch type")
					}
					if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
						t.Error(err)
					}
					if tc.name == "patch denied" || tc.name == "patch conflict" {
						w.WriteHeader(tc.want)
					}
					w.Write([]byte(`{"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1"}`))
				default:
					t.Errorf("unexpected upstream request %s %s", r.Method, r.URL)
				}
			}))
			s := Server{Mode: "cluster", Writes: tc.name != "read only", Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
			method := "PATCH"
			if tc.body == "" {
				method = "GET"
			}
			r := httptest.NewRequest(method, "/api/v1/namespaces/lab/vms/guest/settings", strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer caller")
			r.Header.Set("X-ClusterDesk-Request", "1")
			if tc.name != "missing uid" {
				r.Header.Set("X-ClusterDesk-VM-UID", "original")
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			upstream.Close()
			if w.Code != tc.want {
				t.Fatalf("got %d %s, want %d", w.Code, w.Body, tc.want)
			}
			if tc.name == "read" {
				var got, want any
				json.Unmarshal(w.Body.Bytes(), &got)
				json.Unmarshal([]byte(`{"resourceVersion":"82","cpu":2,"memoryMiB":2048,"bootOrder":{"disk/boot":2,"disk/installer":1,"interface/boot":0}}`), &want)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("settings: %v", got)
				}
			}
			if tc.name == "edit" {
				var want any
				json.Unmarshal([]byte(`[
 {"op":"test","path":"/metadata/uid","value":"original"},
 {"op":"test","path":"/metadata/resourceVersion","value":"82"},
 {"op":"add","path":"/spec/template/spec/domain/cpu/cores","value":4},
 {"op":"add","path":"/spec/template/spec/domain/resources/requests/memory","value":"4096Mi"},
 {"op":"add","path":"/spec/template/spec/domain/devices/disks/0/bootOrder","value":1},
 {"op":"remove","path":"/spec/template/spec/domain/devices/disks/1/bootOrder"},
 {"op":"add","path":"/spec/template/spec/domain/devices/interfaces/0/bootOrder","value":2}
 ]`), &want)
				if !reflect.DeepEqual(patch, want) {
					t.Errorf("unexpected patch: %v", patch)
				}
			} else if patch != nil && !strings.HasPrefix(tc.name, "patch ") {
				t.Errorf("unexpected write: %v", patch)
			}
		})
	}
}

func TestSettingsUpdateMatchingMemoryFieldsTogether(t *testing.T) {
	var domain settingsDomain
	domain.Memory.Guest = "2Gi"
	domain.Resources.Requests = map[string]string{"memory": "2048Mi"}
	domain.Resources.Limits = map[string]string{"memory": "2147483648"}
	settings, devices, err := domain.settings("82", false)
	if err != nil || settings.MemoryMiB == nil || *settings.MemoryMiB != 2048 {
		t.Fatalf("settings = %+v, error = %v", settings, err)
	}
	n := 3072
	patch, err := domain.patch("original", settings, devices, client.VMSettingsChange{MemoryMiB: &n})
	if err != nil {
		t.Fatal(err)
	}
	want := []settingsOp{
		{"add", "/spec/template/spec/domain/memory/guest", "3072Mi"},
		{"add", "/spec/template/spec/domain/resources/requests/memory", "3072Mi"},
		{"add", "/spec/template/spec/domain/resources/limits/memory", "3072Mi"},
	}
	if !reflect.DeepEqual(patch[2:], want) {
		t.Fatalf("patch = %+v", patch)
	}
}

func TestManagedComputeStillAllowsBootChanges(t *testing.T) {
	var domain settingsDomain
	domain.Devices.Disks = []bootDevice{{Name: "boot", BootOrder: 1}}
	settings, devices, err := domain.settings("82", true)
	if err != nil || settings.CPU != nil || settings.MemoryMiB != nil || settings.CPUReason == "" || settings.MemoryReason == "" {
		t.Fatalf("settings = %+v, error = %v", settings, err)
	}
	patch, err := domain.patch("original", settings, devices, client.VMSettingsChange{BootOrder: map[string]int{"disk/boot": 0}})
	if err != nil {
		t.Fatal(err)
	}
	if len(patch) != 3 || patch[2] != (settingsOp{"remove", "/spec/template/spec/domain/devices/disks/0/bootOrder", nil}) {
		t.Fatalf("patch = %+v", patch)
	}
}
