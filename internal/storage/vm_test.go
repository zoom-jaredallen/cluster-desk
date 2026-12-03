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
	if !reflect.DeepEqual(entries(devices, "interfaces"), []any{object{"name": "default", "masquerade": object{}}}) ||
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
