package storage

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"fmt"
	"net/http"
)

type VMCreate struct {
	Placement       *Placement `json:"placement,omitempty"`
	ExpectedDiskUID string     `json:"expectedDiskUID,omitempty"`
	Name            string     `json:"name"`
	Architecture    string     `json:"architecture"`
	CPU             int        `json:"cpu"`
	MemoryGiB       int        `json:"memoryGiB"`
	Disk            string     `json:"disk"`
}

func CreateVM(ctx context.Context, c *http.Client, base, ns string, in VMCreate) error {
	if !kube.Label(in.Name) || !kube.Name(in.Disk) || (in.Architecture != "arm64" && in.Architecture != "amd64") || in.CPU < 1 || in.CPU > 128 || in.MemoryGiB < 1 || in.MemoryGiB > 1024 {
		return kube.E(400, "Invalid VM name, architecture, resources or boot disk")
	}
	dv, err := get(ctx, c, base, ns, in.Disk)
	if err != nil {
		return err
	}
	if in.ExpectedDiskUID != "" && dv.Metadata.UID != in.ExpectedDiskUID {
		return kube.E(409, "Boot disk was replaced; select it again")
	}
	if dv.Status.Phase != "Succeeded" {
		return kube.E(409, "The boot volume is not ready")
	}
	disk := object{"name": "boot", "bootOrder": 1, "disk": object{"bus": "virtio"}}
	if dv.Metadata.Annotations["clusterdesk.local/format"] == "ISO" {
		delete(disk, "disk")
		disk["cdrom"] = object{"bus": "scsi", "readonly": true}
	}
	virt := object{"architecture": in.Architecture, "nodeSelector": object{"kubernetes.io/arch": in.Architecture}, "domain": object{"cpu": object{"cores": in.CPU}, "resources": object{"requests": object{"memory": fmt.Sprintf("%dGi", in.MemoryGiB)}}, "devices": object{"disks": []any{disk}, "interfaces": []any{object{"name": "default", "masquerade": object{}}}}}, "networks": []any{object{"name": "default", "pod": object{}}}, "volumes": []any{object{"name": "boot", "dataVolume": object{"name": in.Disk}}}}
	if p := in.Placement; p != nil {
		if p.Architecture != in.Architecture {
			return kube.E(409, "The selected node must match the guest architecture")
		}
		if err := p.verify(ctx, c, base); err != nil {
			return err
		}
		p.apply(virt)
	}
	obj := object{"apiVersion": "kubevirt.io/v1", "kind": "VirtualMachine", "metadata": object{"name": in.Name, "namespace": ns}, "spec": object{"runStrategy": "Halted", "template": object{"spec": virt}}}
	return kube.JSON(ctx, c, "POST", base+"/apis/kubevirt.io/v1/namespaces/"+ns+"/virtualmachines", "application/json", obj, nil)
}
