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
		{"controller owner", update, `"uid"`, `"ownerReferences":[{"controller":true}],"uid"`, 404, 409},
		{"pool", update, `"uid"`, `"ownerReferences":[{"kind":"VirtualMachinePool","controller":true}],"uid"`, 404, 409},
		{"Flux", update, `"uid"`, `"labels":{"kustomize.toolkit.fluxcd.io/name":"demo"},"uid"`, 404, 409},
		{"Helm", update, `"uid"`, `"annotations":{"meta.helm.sh/release-name":"demo"},"uid"`, 404, 409},
		{"edit", update, "", "", 404, 204},
		{"stale", `{"resourceVersion":"81","cpu":3}`, "", "", 404, 409},
		{"replacement", update, "original", "other", 404, 409},
		{"missing uid", update, "", "", 404, 400},
		{"read only", update, "", "", 404, 403},
		{"running instance", update, "", "", 200, 409},
		{"cannot check instance", update, "", "", 403, 403},
		{"auto start", update, "Manual", "Always", 404, 409},
		{"pending snapshot", update, `"printableStatus"`, `"snapshotInProgress":"save","printableStatus"`, 404, 409},
		{"pending restore", update, `"printableStatus"`, `"restoreInProgress":"copy","printableStatus"`, 404, 409},
		{"pending disk", update, `"printableStatus"`, `"volumeRequests":[{}],"printableStatus"`, 404, 409},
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
				json.Unmarshal([]byte(`{"resourceVersion":"82","cpu":2,"memoryMiB":2048,"memoryFields":{"request":2048},"firmware":"default","firmwareReason":"Firmware changes require an explicit AMD64 or ARM64 guest architecture.","bootOrder":{"disk/boot":2,"disk/installer":1,"interface/boot":0}}`), &want)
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
	settings, devices, err := domain.settings("82", "amd64", false)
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
	settings, devices, err := domain.settings("82", "amd64", true)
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

func TestHardwareChanges(t *testing.T) {
	const base = `"architecture":"amd64","domain":{"firmware":{"serial":"keep","bootloader":{"bios":{}}},"memory":{"guest":"3Gi"},"cpu":{"cores":2,"sockets":2,"model":"host-model"},"resources":{"requests":{"memory":"2Gi"},"limits":{"memory":"4Gi"}}`
	const topology = `"topology":{"sockets":4,"cores":2,"threads":2}`
	for _, tc := range []struct {
		name, replace, with, change string
		want                        int
		paths                       string
	}{
		{"enable persistence", `"bios":{}`, `"efi":{"secureBoot":false,"future":1}`, `"persistentEFI":true`, 204, "firmware/bootloader/efi/persistent"},
		{"new persistent EFI", "amd64", "arm64", `"firmware":"uefi","persistentEFI":true`, 204, "firmware/bootloader/bios firmware/bootloader/efi firmware/bootloader/efi/persistent"},
		{"no BIOS persistence", "", "", `"persistentEFI":true`, 422, ""},
		{"protect saved state", `"bios":{}`, `"efi":{"persistent":true}`, `"persistentEFI":false`, 422, ""},
		{"Flux ownership", `"uid":"original"`, `"uid":"original","labels":{"kustomize.toolkit.fluxcd.io/name":"lab"}`, `"firmware":"uefi"`, 409, ""},
		{"ARM UEFI", "amd64", "arm64", `"firmware":"uefi"`, 204, "firmware/bootloader/bios firmware/bootloader/efi"},
		{"no firmware", `"firmware":{"serial":"keep","bootloader":{"bios":{}}},`, "", `"firmware":"uefi-secure"`, 204, "firmware firmware/bootloader firmware/bootloader/efi features"},
		{"existing features", `"firmware":`, `"features":{"future":true},"firmware":`, `"firmware":"uefi-secure"`, 204, "firmware/bootloader/bios firmware/bootloader/efi features/smm"},
		{"unconfigured memory", `"memory":{"guest":"3Gi"},`, "", `"memoryFields":{"guest":1024}`, 400, ""},
		{"managed firmware", `"runStrategy"`, `"instancetype":{"name":"managed"},"runStrategy"`, `"firmware":"uefi"`, 422, ""},
		{"hotplug CPU", `"cores":2`, `"cores":2,"maxSockets":8`, topology, 422, ""},
		{"hotplug memory", `"guest":"3Gi"`, `"guest":"3Gi","maxGuest":"4Gi"`, `"memoryFields":{"guest":1024}`, 422, ""},
		{"advanced", "", "", topology + `,"firmware":"uefi","memoryFields":{"request":2560}`, 204, "cpu/sockets cpu/threads resources/requests/memory firmware/bootloader/bios firmware/bootloader/efi"},
		{"secure", "", "", `"firmware":"uefi-secure"`, 204, "firmware/bootloader/bios firmware/bootloader/efi features"},
		{"existing EFI", `"bios":{}`, `"efi":{"secureBoot":false,"future":1}`, `"firmware":"uefi-secure"`, 204, "firmware/bootloader/efi/secureBoot features"},
		{"unknown BIOS", `"bios":{}`, `"bios":{"future":1}`, `"firmware":"uefi"`, 422, ""},
		{"persistent", `"bios":{}`, `"efi":{"persistent":true}`, `"firmware":"bios"`, 422, ""},
		{"disabled SMM", `"firmware":`, `"features":{"smm":{"enabled":false}},"firmware":`, `"firmware":"uefi-secure"`, 422, ""},
		{"architecture", "amd64", "arm64", `"firmware":"bios"`, 422, ""},
		{"unknown architecture", "amd64", "unknown", `"firmware":"uefi"`, 422, ""},
		{"arm threads", "amd64", "arm64", topology, 400, ""},
		{"oversized", "", "", `"topology":{"sockets":128,"cores":2,"threads":1}`, 400, ""},
		{"partial", "", "", `"topology":{"cores":1}`, 400, ""},
		{"mixed", "", "", topology + `,"cpu":2`, 400, ""},
		{"managed", `"runStrategy"`, `"preference":{"name":"managed"},"runStrategy"`, topology, 422, ""},
		{"limit", "", "", `"memoryFields":{"limit":1024}`, 400, ""},
		{"unknown memory", "", "", `"memoryFields":{"other":2048}`, 400, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vm := strings.Replace(editableGuest, `"domain":{"cpu":{"cores":2,"model":"host-model"},"resources":{"requests":{"memory":"2Gi"}}`, base, 1)
			vm = strings.Replace(vm, tc.replace, tc.with, 1)
			var ops []settingsOp
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == "PATCH":
					if err := json.NewDecoder(r.Body).Decode(&ops); err != nil {
						t.Error(err)
					}
					w.Write([]byte("{}"))
				case strings.Contains(r.URL.Path, "virtualmachineinstances"):
					w.WriteHeader(404)
				default:
					w.Write([]byte(vm))
				}
			}))
			defer upstream.Close()
			s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
			r := httptest.NewRequest("PATCH", "/api/v1/namespaces/lab/vms/guest/settings", strings.NewReader(`{"resourceVersion":"82",`+tc.change+"}"))
			r.Header.Set("Authorization", "Bearer caller")
			r.Header.Set("X-ClusterDesk-Request", "1")
			r.Header.Set("X-ClusterDesk-VM-UID", "original")
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status %d, body %s", w.Code, w.Body.String())
			}
			if tc.want != 204 {
				if ops != nil {
					t.Fatalf("unexpected patch %+v", ops)
				}
				return
			}
			if len(ops) < 3 || ops[0] != (settingsOp{"test", "/metadata/uid", "original"}) || ops[1] != (settingsOp{"test", "/metadata/resourceVersion", "82"}) {
				t.Fatalf("missing identity guard %+v", ops)
			}
			if tc.name == "advanced" {
				want := []settingsOp{
					{"add", domainPath + "cpu/sockets", float64(4)},
					{"add", domainPath + "cpu/threads", float64(2)},
					{"add", domainPath + "resources/requests/memory", "2560Mi"},
					{"remove", domainPath + "firmware/bootloader/bios", nil},
					{"add", domainPath + "firmware/bootloader/efi", map[string]any{"secureBoot": false}},
				}
				if !reflect.DeepEqual(ops[2:], want) {
					t.Fatalf("unexpected changes %+v", ops)
				}
			}
			var paths []string
			for _, op := range ops[2:] {
				paths = append(paths, strings.TrimPrefix(op.Path, domainPath))
			}
			if strings.Join(paths, " ") != tc.paths {
				t.Fatalf("patch %+v", ops)
			}
		})
	}
}

func TestHardwareReadProjectsSupportedFields(t *testing.T) {
	var domain settingsDomain
	if err := json.Unmarshal([]byte(`{"cpu":{"sockets":2},"memory":{"guest":"2Gi"},"resources":{"requests":{"memory":"1Gi"}},"firmware":{"bootloader":{"efi":{"secureBoot":false,"persistent":true}}}}`), &domain); err != nil {
		t.Fatal(err)
	}
	got, _, err := domain.settings("1", "amd64", false)
	if err != nil {
		t.Fatal(err)
	}
	if got.CPU != nil || got.Topology == nil || *got.Topology != (client.CPUTopology{Cores: 1, Sockets: 2, Threads: 1}) {
		t.Fatalf("unexpected topology %+v", got)
	}
	if got.MemoryMiB != nil || !reflect.DeepEqual(got.MemoryFields, map[string]int{"guest": 2048, "request": 1024}) {
		t.Fatalf("unexpected memory %+v", got)
	}
	if got.Firmware != "uefi" || !reflect.DeepEqual(got.FirmwareOptions, []string{"uefi", "uefi-secure"}) {
		t.Fatalf("unexpected firmware %+v", got)
	}
	arm, _, err := domain.settings("1", "arm64", false)
	if err != nil || !reflect.DeepEqual(arm.FirmwareOptions, []string{"uefi"}) || arm.FirmwareReason == "" {
		t.Fatalf("ARM firmware %+v, %v", arm, err)
	}
}
