package storage

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	"golang.org/x/crypto/ssh"
)

type VMCreate struct {
	Placement         *Placement `json:"placement,omitempty"`
	ExpectedDiskUID   string     `json:"expectedDiskUID,omitempty"`
	Name              string     `json:"name"`
	Architecture      string     `json:"architecture"`
	CPU               int        `json:"cpu"`
	MemoryGiB         int        `json:"memoryGiB"`
	Disk              string     `json:"disk"`
	InstallTarget     string     `json:"installTarget,omitempty"`
	ExpectedTargetUID string     `json:"expectedTargetUID,omitempty"`
	Hostname          string     `json:"hostname,omitempty"`
	SSHPublicKey      string     `json:"sshPublicKey,omitempty"`
}

// JSON is a YAML subset. Serialize only the two supported cloud-config fields,
// dropping the free-form comment so it never enters the readable VM template.
func (in VMCreate) firstBoot() (string, error) {
	config := object{}
	if in.Hostname != "" {
		if !kube.Label(in.Hostname) {
			return "", kube.E(400, "Use a lowercase hostname of up to 63 letters, digits or hyphens")
		}
		config["hostname"] = in.Hostname
	}
	if raw := in.SSHPublicKey; raw != "" {
		invalid := kube.E(400, "Enter one OpenSSH public key without options")
		if len(raw) > 8192 || strings.ContainsAny(raw, "\r\n") {
			return "", invalid
		}
		key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(raw))
		if err != nil || len(options) != 0 || len(rest) != 0 || strings.Fields(raw)[0] != key.Type() {
			return "", invalid
		}
		if _, cert := key.(*ssh.Certificate); cert {
			return "", invalid
		}
		config["ssh_authorized_keys"] = []string{strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}
	}
	if len(config) == 0 {
		return "", nil
	}
	data, err := json.Marshal(config)
	if err != nil {
		return "", err
	}
	userData := "#cloud-config\n" + string(data) + "\n"
	if len(userData) > 2048 {
		return "", kube.E(400, "First-boot settings exceed the KubeVirt inline limit of 2048 bytes")
	}
	return userData, nil
}

// CDI records how a disk was created, not whether it still holds data.
// Check current consumers before offering it to the installer. These reads
// cannot reserve a disk against another concurrent Kubernetes operation.
func (in VMCreate) checkInstallTarget(ctx context.Context, c *http.Client, base, ns, sourceClaim string) error {
	name, uid := in.InstallTarget, in.ExpectedTargetUID
	dv, err := get(ctx, c, base, ns, name)
	if err != nil {
		return err
	}
	if dv.Metadata.UID != uid || dv.Metadata.DeletionTimestamp != "" {
		return kube.E(409, "Installation target changed. Select it again.")
	}
	if group(dv.Spec.Source, "blank") == nil || dv.Metadata.Annotations["clusterdesk.local/format"] == "ISO" || (dv.Status.Phase != "Succeeded" && dv.Status.Phase != "WaitForFirstConsumer") {
		return kube.E(409, "Select a disk created blank that is ready or waiting for its first consumer")
	}
	claim := cmp.Or(dv.Status.ClaimName, name)
	if claim == sourceClaim {
		return kube.E(409, "Installer and target must use separate storage claims")
	}
	virt := base + "/apis/kubevirt.io/v1/namespaces/" + ns
	for _, list := range []string{virt + "/virtualmachines", virt + "/virtualmachineinstances", base + "/api/v1/namespaces/" + ns + "/pods"} {
		if err := checkConsumers(ctx, c, list, name, claim); err != nil {
			return err
		}
	}
	return nil
}

// Read only the reference fields from VM templates, VMIs and pods.
type volumeRefs struct {
	Volumes []struct {
		DataVolume            struct{ Name string }
		PersistentVolumeClaim struct{ ClaimName string }
	}
}

func checkConsumers(ctx context.Context, c *http.Client, list, name, claim string) error {
	next := ""
	for {
		var page struct {
			Metadata struct{ Continue string }
			Items    []struct {
				Spec struct {
					volumeRefs
					Template *struct{ Spec volumeRefs }
				}
				Status struct{ Phase string }
			}
		}
		if err := kube.JSON(ctx, c, "GET", list+"?limit=100&continue="+url.QueryEscape(next), "", nil, &page); err != nil {
			return err
		}
		if page.Items == nil {
			return kube.E(502, "Could not check installation target usage")
		}
		for _, item := range page.Items {
			if strings.HasSuffix(list, "/pods") && (item.Status.Phase == "Succeeded" || item.Status.Phase == "Failed") {
				continue
			}
			volumes := item.Spec.Volumes
			if tmpl := item.Spec.Template; tmpl != nil {
				volumes = tmpl.Spec.Volumes
			}
			for _, volume := range volumes {
				if volume.DataVolume.Name == name || volume.PersistentVolumeClaim.ClaimName == claim {
					return kube.E(409, "Another VM, instance or pod references this installation target. Choose an unused disk.")
				}
			}
		}
		next = page.Metadata.Continue
		if next == "" {
			return nil
		}
	}
}

func CreateVM(ctx context.Context, c *http.Client, base, ns string, in VMCreate) error {
	if !kube.Label(ns) || !kube.Label(in.Name) || !kube.Name(in.Disk) || (in.Architecture != "arm64" && in.Architecture != "amd64") || in.CPU < 1 || in.CPU > 128 || in.MemoryGiB < 1 || in.MemoryGiB > 1024 {
		return kube.E(400, "Invalid namespace, VM name, architecture, resources or boot disk")
	}
	install := in.InstallTarget != ""
	if (install || in.ExpectedTargetUID != "") && (!kube.Name(in.InstallTarget) || in.InstallTarget == in.Disk || in.ExpectedTargetUID == "" || in.ExpectedDiskUID == "" || in.ExpectedTargetUID == in.ExpectedDiskUID) {
		return kube.E(400, "Select separate installer and target volumes with their current UIDs")
	}
	userData, err := in.firstBoot()
	if err != nil {
		return err
	}
	dv, err := get(ctx, c, base, ns, in.Disk)
	if err != nil {
		return err
	}
	if dv.Metadata.DeletionTimestamp != "" || (in.ExpectedDiskUID != "" && dv.Metadata.UID != in.ExpectedDiskUID) {
		return kube.E(409, "Boot disk changed. Select it again.")
	}
	if dv.Status.Phase != "Succeeded" {
		return kube.E(409, "The boot volume is not ready")
	}
	iso := dv.Metadata.Annotations["clusterdesk.local/format"] == "ISO"
	if install && !iso {
		return kube.E(409, "Select an ISO as the installer")
	}
	if iso && userData != "" {
		return kube.E(400, "First-boot settings require a cloud-init compatible disk image")
	}

	sourceName := "boot"
	if install {
		sourceName = "installer"
	}
	source := object{"name": sourceName, "bootOrder": 1}
	if iso {
		source["cdrom"] = object{"bus": "scsi", "readonly": true}
	} else {
		source["disk"] = object{"bus": "virtio"}
	}
	disks := []object{source}
	volumes := []object{{"name": sourceName, "dataVolume": object{"name": in.Disk}}}
	if install {
		disks = append(disks, object{"name": "boot", "bootOrder": 2, "disk": object{"bus": "virtio"}})
		volumes = append(volumes, object{"name": "boot", "dataVolume": object{"name": in.InstallTarget}})
	}
	if userData != "" {
		disks = append(disks, object{"name": "cloudinit", "disk": object{"bus": "virtio"}})
		volumes = append(volumes, object{"name": "cloudinit", "cloudInitNoCloud": object{"userData": userData}})
	}
	virt := object{
		"architecture": in.Architecture,
		"nodeSelector": object{"kubernetes.io/arch": in.Architecture},
		"domain": object{
			"cpu":       object{"cores": in.CPU},
			"resources": object{"requests": object{"memory": fmt.Sprintf("%dGi", in.MemoryGiB)}},
			"devices":   object{"disks": disks, "interfaces": []object{{"name": "default", "masquerade": object{}}}},
		},
		"networks": []object{{"name": "default", "pod": object{}}},
		"volumes":  volumes,
	}
	if p := in.Placement; p != nil {
		if p.Architecture != in.Architecture {
			return kube.E(409, "The selected node must match the guest architecture")
		}
		if err := p.verify(ctx, c, base); err != nil {
			return err
		}
		p.apply(virt)
	}
	if install {
		if err := in.checkInstallTarget(ctx, c, base, ns, cmp.Or(dv.Status.ClaimName, in.Disk)); err != nil {
			return err
		}
	}
	obj := object{"apiVersion": "kubevirt.io/v1", "kind": "VirtualMachine", "metadata": object{"name": in.Name, "namespace": ns}, "spec": object{"runStrategy": "Halted", "template": object{"spec": virt}}}
	return kube.JSON(ctx, c, "POST", base+"/apis/kubevirt.io/v1/namespaces/"+ns+"/virtualmachines", "application/json", obj, nil)
}
