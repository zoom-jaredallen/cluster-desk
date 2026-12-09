package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
)

const testPublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"
const guestVolumesPath = "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes"
const vmSource = `{"metadata":{"uid":"a","annotations":{"clusterdesk.local/format":"QCOW2"}},"spec":{"source":{"upload":{}}},"status":{"phase":"Succeeded"}}`
const vmTarget = `{"metadata":{"uid":"b"},"spec":{"source":{"blank":{}}},"status":{"phase":"Succeeded","claimName":"actual-claim"}}`

func makeGuest(t *testing.T, in VMCreate, source, target string, lists map[string]string) (object, error) {
	t.Helper()
	var posted object
	const virt = "/apis/kubevirt.io/v1/namespaces/lab/"
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /apis/kubevirt.io/v1/kubevirts":
			w.WriteHeader(403)
		case "GET /api/v1/namespaces/lab/persistentvolumeclaims/source", "GET /api/v1/namespaces/lab/persistentvolumeclaims/actual-claim", "GET /api/v1/namespaces/lab/persistentvolumeclaims/target":
			w.WriteHeader(403)
		case "GET " + guestVolumesPath + "/source":
			io.WriteString(w, source)
		case "GET " + guestVolumesPath + "/target":
			io.WriteString(w, target)
		case "GET " + virt + "virtualmachines", "GET " + virt + "virtualmachineinstances", "GET /api/v1/namespaces/lab/pods":
			body := lists[strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, virt), "/api/v1/namespaces/lab/")+r.URL.Query().Get("continue")]
			if body == "denied" {
				w.WriteHeader(403)
				return
			}
			if body == "" {
				body = `{"items":[]}`
			}
			io.WriteString(w, body)
		case "POST " + virt + "virtualmachines":
			if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
				t.Error(err)
			}
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(posted)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(500)
		}
	}))
	defer api.Close()
	err := CreateVM(context.Background(), api.Client(), api.URL, "lab", in)
	return posted, err
}

func guestRequest() VMCreate {
	return VMCreate{Name: "guest", Architecture: "amd64", CPU: 2, MemoryGiB: 4, Disk: "source", ExpectedDiskUID: "a"}
}

func TestCreateVMTemplate(t *testing.T) {
	in := guestRequest()
	in.Architecture = "arm64"
	vm, err := makeGuest(t, in, vmSource, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	meta, spec := group(vm, "metadata"), group(vm, "spec")
	if vm["apiVersion"] != "kubevirt.io/v1" || vm["kind"] != "VirtualMachine" || meta["namespace"] != "lab" || meta["name"] != "guest" || spec["runStrategy"] != "Halted" || spec["running"] != nil {
		t.Fatal(vm)
	}
	guest := group(group(spec, "template"), "spec")
	if guest["architecture"] != "arm64" || group(guest, "nodeSelector")["kubernetes.io/arch"] != "arm64" || guest["affinity"] != nil || guest["tolerations"] != nil {
		t.Fatal(guest)
	}
	domain := group(guest, "domain")
	if group(domain, "cpu")["cores"] != float64(2) || group(group(domain, "resources"), "requests")["memory"] != "4Gi" {
		t.Fatal(domain)
	}
	devices := group(domain, "devices")
	nics := entries(devices, "interfaces")
	if len(nics) != 1 {
		t.Fatal(nics)
	}
	mac, _ := nics[0].(object)["macAddress"].(string)
	if mac == "" || !reflect.DeepEqual(nics, []any{object{"name": "default", "masquerade": object{}, "macAddress": mac}}) ||
		!reflect.DeepEqual(entries(guest, "networks"), []any{object{"name": "default", "pod": object{}}}) ||
		!reflect.DeepEqual(entries(devices, "disks"), []any{object{"name": "boot", "bootOrder": float64(1), "disk": object{"bus": "virtio"}}}) ||
		!reflect.DeepEqual(entries(guest, "volumes"), []any{object{"name": "boot", "dataVolume": object{"name": "source"}}}) {
		t.Fatal(guest)
	}
}

func TestCreateVMConflict(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/namespaces/lab/persistentvolumeclaims/source", "GET /api/v1/namespaces/lab/persistentvolumeclaims/actual-claim", "GET /api/v1/namespaces/lab/persistentvolumeclaims/target":
			w.WriteHeader(403)
		case "GET /apis/kubevirt.io/v1/namespaces/lab/virtualmachines", "GET /apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances", "GET /api/v1/namespaces/lab/pods":
			io.WriteString(w, `{"items":[]}`)
		case "GET " + guestVolumesPath + "/source":
			io.WriteString(w, vmSource)
		case "POST /apis/kubevirt.io/v1/namespaces/lab/virtualmachines":
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"apiVersion":"v1","kind":"Status","status":"Failure","reason":"AlreadyExists","message":"guest already exists","code":409}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(500)
		}
	}))
	defer api.Close()
	if err := CreateVM(context.Background(), api.Client(), api.URL, "lab", guestRequest()); !hasCode(err, http.StatusConflict) {
		t.Fatal(err)
	}
}

func TestInstallBootOrder(t *testing.T) {
	in := guestRequest()
	in.InstallTarget, in.ExpectedTargetUID = "target", "b"
	for _, phase := range []string{"Succeeded", "WaitForFirstConsumer"} {
		vm, err := makeGuest(t, in, strings.Replace(vmSource, "QCOW2", "ISO", 1), strings.Replace(vmTarget, "Succeeded", phase, 1), nil)
		if err != nil {
			t.Fatal(err)
		}
		spec := group(vm, "spec")
		guest := group(group(spec, "template"), "spec")
		disks := entries(group(group(guest, "domain"), "devices"), "disks")
		want := []any{object{"name": "installer", "bootOrder": float64(1), "cdrom": object{"bus": "scsi", "readonly": true}}, object{"name": "boot", "bootOrder": float64(2), "disk": object{"bus": "virtio"}}}
		volumes := []any{object{"name": "installer", "dataVolume": object{"name": "source"}}, object{"name": "boot", "dataVolume": object{"name": "target"}}}
		if spec["runStrategy"] != "Halted" || !reflect.DeepEqual(disks, want) || !reflect.DeepEqual(entries(guest, "volumes"), volumes) {
			t.Fatal(vm)
		}
	}
}

func TestFirstBoot(t *testing.T) {
	for _, tc := range []struct {
		host, key string
		want      object
	}{
		{"", "", nil},
		{"yes", "", object{"hostname": "yes"}},
		{"", testPublicKey + " user: comment", object{"ssh_authorized_keys": []any{testPublicKey}}},
		{"lab-1", testPublicKey, object{"hostname": "lab-1", "ssh_authorized_keys": []any{testPublicKey}}},
	} {
		in := guestRequest()
		in.Hostname, in.SSHPublicKey = tc.host, tc.key
		vm, err := makeGuest(t, in, vmSource, vmTarget, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.key != "" {
			annotations := group(group(vm, "metadata"), "annotations")
			fp, _ := annotations["clusterdesk.local/first-boot-key"].(string)
			if !strings.HasPrefix(fp, "SHA256:") {
				t.Fatal("missing first-boot provenance")
			}
		}
		guest := group(group(group(vm, "spec"), "template"), "spec")
		volumes := entries(guest, "volumes")
		disks := entries(group(group(guest, "domain"), "devices"), "disks")
		if tc.want == nil {
			if len(volumes) != 1 || len(disks) != 1 {
				t.Fatal(vm)
			}
			continue
		}
		if len(volumes) != 2 || len(disks) != 2 || volumes[1].(object)["name"] != "cloudinit" || disks[1].(object)["name"] != "cloudinit" || disks[1].(object)["bootOrder"] != nil {
			t.Fatal(vm)
		}
		data, _ := group(volumes[1].(object), "cloudInitNoCloud")["userData"].(string)
		var config object
		if !strings.HasPrefix(data, "#cloud-config\n") || json.Unmarshal([]byte(strings.TrimPrefix(data, "#cloud-config\n")), &config) != nil || !reflect.DeepEqual(config, tc.want) {
			t.Fatal(data)
		}
	}
}

func TestRejectUnsafeFirstBoot(t *testing.T) {
	for _, key := range []string{"-----BEGIN PRIVATE KEY-----", "ssh-ed25519 invalid", testPublicKey + "\n" + testPublicKey, `command="foo" ` + testPublicKey, strings.Replace(testPublicKey, "ssh-ed25519", "ssh-rsa", 1), testPublicKey + strings.Repeat("x", 8192)} {
		in := guestRequest()
		in.SSHPublicKey = key
		if vm, err := makeGuest(t, in, vmSource, vmTarget, nil); vm != nil || !hasCode(err, 400) || strings.Contains(err.Error(), key) {
			t.Fatal(vm, err)
		}
	}
	in := guestRequest()
	in.Hostname = "host\nruncmd"
	if vm, err := makeGuest(t, in, vmSource, vmTarget, nil); vm != nil || !hasCode(err, 400) {
		t.Fatal(vm, err)
	}
}

func TestRejectConflictingInstall(t *testing.T) {
	iso := strings.Replace(vmSource, "QCOW2", "ISO", 1)
	for _, tc := range []struct {
		name, source, target, diskUID, targetName, targetUID, host string
		lists                                                      map[string]string
		code                                                       int
	}{
		{"missing source UID", iso, vmTarget, "", "target", "b", "", nil, 400},
		{"missing target UID", iso, vmTarget, "a", "target", "", "", nil, 400},
		{"missing target", iso, vmTarget, "a", "", "b", "", nil, 400},
		{"same disk", iso, vmTarget, "a", "source", "a", "", nil, 400},
		{"invalid name", iso, vmTarget, "a", "../target", "b", "", nil, 400},
		{"shared claim", strings.Replace(iso, `"phase"`, `"claimName":"actual-claim","phase"`, 1), vmTarget, "a", "target", "b", "", nil, 409},
		{"stale ISO", iso, vmTarget, "old", "target", "b", "", nil, 409},
		{"stale target", iso, vmTarget, "a", "target", "old", "", nil, 409},
		{"wrong media", vmSource, vmTarget, "a", "target", "b", "", nil, 409},
		{"missing source", iso, strings.Replace(vmTarget, `"source":{"blank":{}}`, `"sourceRef":{"name":"image"}`, 1), "a", "target", "b", "", nil, 409},
		{"nonblank origin", iso, strings.Replace(vmTarget, "blank", "upload", 1), "a", "target", "b", "", nil, 409},
		{"deleting", iso, strings.Replace(vmTarget, `"uid"`, `"deletionTimestamp":"2026-01-01T00:00:00Z","uid"`, 1), "a", "target", "b", "", nil, 409},
		{"not ready", iso, strings.Replace(vmTarget, "Succeeded", "Pending", 1), "a", "target", "b", "", nil, 409},
		{"first boot on ISO", iso, vmTarget, "a", "target", "b", "host", nil, 400},
		{"VM uses disk", iso, vmTarget, "a", "target", "b", "", map[string]string{"virtualmachines": `{"items":[{"spec":{"template":{"spec":{"volumes":[{"dataVolume":{"name":"target"}}]}}}}]}`}, 409},
		{"VMI uses claim", iso, vmTarget, "a", "target", "b", "", map[string]string{"virtualmachineinstances": `{"items":[{"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"actual-claim"}}]}}]}`}, 409},
		{"pod uses claim", iso, vmTarget, "a", "target", "b", "", map[string]string{"pods": `{"metadata":{"continue":"more"},"items":[]}`, "podsmore": `{"items":[{"spec":{"volumes":[{"persistentVolumeClaim":{"claimName":"actual-claim"}}]}}]}`}, 409},
		{"no permission", iso, vmTarget, "a", "target", "b", "", map[string]string{"pods": "denied"}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := guestRequest()
			in.ExpectedDiskUID, in.InstallTarget, in.ExpectedTargetUID, in.Hostname = tc.diskUID, tc.targetName, tc.targetUID, tc.host
			if vm, err := makeGuest(t, in, tc.source, tc.target, tc.lists); vm != nil || !hasCode(err, tc.code) {
				t.Fatal(vm, err)
			}
		})
	}
}

func TestLiveISORemainsReadOnlyWithoutInstallPermissions(t *testing.T) {
	in := guestRequest()
	in.ExpectedDiskUID = ""
	vm, err := makeGuest(t, in, strings.Replace(vmSource, "QCOW2", "ISO", 1), "", map[string]string{"virtualmachines": "denied", "virtualmachineinstances": "denied", "pods": "denied"})
	if err != nil {
		t.Fatal(err)
	}
	guest := group(group(group(vm, "spec"), "template"), "spec")
	disks := entries(group(group(guest, "domain"), "devices"), "disks")
	if len(disks) != 1 || group(disks[0].(object), "cdrom")["readonly"] != true || len(entries(guest, "volumes")) != 1 {
		t.Fatal(vm)
	}
}

func TestCreateVMInstanceType(t *testing.T) {
	const root = "/apis/instancetype.kubevirt.io/v1beta1/"
	for _, tc := range []struct {
		label, scope, kind, uid, version, arch string
		cpu, want                              int
	}{
		{"local", "namespace", "VirtualMachineInstancetype", "uid", "3", "amd64", 0, 201},
		{"shared", "cluster", "VirtualMachineClusterInstancetype", "uid", "3", "amd64", 0, 201},
		{"replaced", "namespace", "", "old", "3", "amd64", 0, 409},
		{"changed", "namespace", "", "uid", "2", "amd64", 0, 409},
		{"wrong architecture", "cluster", "", "uid", "3", "arm64", 0, 409},
		{"mixed", "cluster", "", "uid", "3", "amd64", 1, 400},
		{"unknown scope", "other", "", "uid", "3", "amd64", 0, 400},
		{"missing revision", "namespace", "", "uid", "", "amd64", 0, 400},
		{"denied", "cluster", "", "uid", "3", "amd64", 0, 403},
	} {
		t.Run(tc.label, func(t *testing.T) {
			var posted object
			path, namespace := root+"namespaces/lab/virtualmachineinstancetypes/small", "lab"
			if tc.scope == "cluster" {
				path, namespace = root+"virtualmachineclusterinstancetypes/small", ""
			}
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET /api/v1/namespaces/lab/persistentvolumeclaims/source", "GET /api/v1/namespaces/lab/persistentvolumeclaims/actual-claim", "GET /api/v1/namespaces/lab/persistentvolumeclaims/target":
					w.WriteHeader(403)
				case "GET /apis/kubevirt.io/v1/namespaces/lab/virtualmachines", "GET /apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances", "GET /api/v1/namespaces/lab/pods":
					io.WriteString(w, `{"items":[]}`)
				case "GET " + guestVolumesPath + "/source":
					io.WriteString(w, vmSource)
				case "GET " + path:
					if tc.label == "denied" {
						w.WriteHeader(403)
						return
					}
					io.WriteString(w, `{"metadata":{"namespace":"`+namespace+`","name":"small","uid":"uid","resourceVersion":"3"},"spec":{"nodeSelector":{"kubernetes.io/arch":"amd64"},"cpu":{"guest":2},"memory":{"guest":"512Mi"}}}`)
				case "POST /apis/kubevirt.io/v1/namespaces/lab/virtualmachines":
					if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
						t.Error(err)
					}
					w.WriteHeader(201)
					json.NewEncoder(w).Encode(posted)
				default:
					t.Errorf("unexpected %s", r.URL)
					w.WriteHeader(500)
				}
			}))
			defer api.Close()
			in := guestRequest()
			in.CPU, in.MemoryGiB, in.Architecture = tc.cpu, 0, tc.arch
			in.InstanceType = &client.InstanceTypeRef{Scope: tc.scope, Name: "small", UID: tc.uid, ResourceVersion: tc.version}
			err := CreateVM(t.Context(), api.Client(), api.URL, "lab", in)
			if tc.want != 201 {
				if !hasCode(err, tc.want) || posted != nil {
					t.Fatalf("want %d, got %v, posted %v", tc.want, err, posted)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			spec := group(posted, "spec")
			guest := group(group(spec, "template"), "spec")
			domain := group(guest, "domain")
			if !reflect.DeepEqual(spec["instancetype"], object{"kind": tc.kind, "name": "small"}) || spec["runStrategy"] != "Halted" {
				t.Fatal(spec)
			}
			if domain["cpu"] != nil || domain["memory"] != nil || group(domain, "resources")["requests"] != nil || guest["nodeSelector"] != nil {
				t.Fatal(guest)
			}
			terms := entries(group(group(group(guest, "affinity"), "nodeAffinity"), "requiredDuringSchedulingIgnoredDuringExecution"), "nodeSelectorTerms")
			want := []any{object{"matchExpressions": []any{object{"key": "kubernetes.io/arch", "operator": "In", "values": []any{"amd64"}}}}}
			if !reflect.DeepEqual(terms, want) {
				t.Fatal(terms)
			}
		})
	}
}

func TestInstanceTypePreservesReviewedPlacement(t *testing.T) {
	in := guestRequest()
	in.CPU, in.MemoryGiB = 0, 0
	in.InstanceType = &client.InstanceTypeRef{Scope: "namespace", Name: "small"}
	in.Placement = &Placement{Node: "worker-a"}
	guest := in.virtualMachine("lab", false, "").Spec.Template.Spec
	terms := guest.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	if len(terms) != 1 || len(terms[0].MatchExpressions) != 1 || len(terms[0].MatchFields) != 1 || terms[0].MatchFields[0].Values[0] != "worker-a" || terms[0].MatchExpressions[0].Values[0] != "amd64" {
		t.Fatal(terms)
	}
}

func TestDedicatedARMPlacement(t *testing.T) {
	t.Setenv("CLUSTERDESK_ARM64_DEDICATED", "true")
	in := guestRequest()
	in.Architecture = "arm64"
	in.CPU = 1
	spec := in.virtualMachine("lab", false, "").Spec.Template.Spec
	if !spec.Domain.CPU.DedicatedCPUPlacement || spec.NodeSelector["kubevirt.io/cpumanager"] != "true" || spec.Domain.Resources.Requests.Cpu().Value() != 1 || !reflect.DeepEqual(spec.Domain.Resources.Requests, spec.Domain.Resources.Limits) {
		t.Fatal("expected dedicated ARM CPU and guaranteed sizing")
	}
	in.Architecture = "amd64"
	if in.virtualMachine("lab", false, "").Spec.Template.Spec.Domain.CPU.DedicatedCPUPlacement {
		t.Fatal("AMD64 changed")
	}
}
