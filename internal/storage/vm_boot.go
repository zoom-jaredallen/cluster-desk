package storage

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	virt "kubevirt.io/api/core/v1"
)

// Resolve priorities against the completed device list so a changed attachment
// cannot silently receive another device's boot priority.
func (in VMCreate) configureBoot(g *virt.VirtualMachineInstanceSpec) error {
	d := &g.Domain
	if in.PersistentEFI && in.Firmware != "uefi" && in.Firmware != "uefi-secure" {
		return kube.E(422, "Select UEFI before enabling persistent firmware variables.")
	}
	switch in.Firmware {
	case "":
	// Keep KubeVirt architecture defaults for existing clients.
	case "bios":
		if g.Architecture != "amd64" {
			return kube.E(422, "BIOS requires an AMD64 guest.")
		}
		d.Firmware = &virt.Firmware{Bootloader: &virt.Bootloader{BIOS: &virt.BIOS{}}}
	case "uefi", "uefi-secure":
		secure := in.Firmware == "uefi-secure"
		if secure {
			if g.Architecture != "amd64" {
				return kube.E(422, "Secure Boot requires an AMD64 guest.")
			}
			if d.Features == nil {
				d.Features = &virt.Features{}
			}
			d.Features.SMM = &virt.FeatureState{Enabled: new(true)}
		}
		efi := &virt.EFI{SecureBoot: &secure}
		if in.PersistentEFI {
			efi.Persistent = new(true)
		}
		d.Firmware = &virt.Firmware{Bootloader: &virt.Bootloader{EFI: efi}}
	default:
		return kube.E(400, "Choose a supported boot firmware.")
	}
	if in.BootOrder == nil {
		return nil
	}
	devices := map[string]**uint{}
	for i := range d.Devices.Disks {
		disk := &d.Devices.Disks[i]
		if disk.Name != "cloudinit" {
			devices["disk/"+disk.Name] = &disk.BootOrder
		}
	}
	for i := range d.Devices.Interfaces {
		nic := &d.Devices.Interfaces[i]
		devices["interface/"+nic.Name] = &nic.BootOrder
	}
	if len(devices) != len(in.BootOrder) {
		return kube.E(400, "Review the priorities of all current boot devices.")
	}
	used := map[int]bool{}
	for k, dest := range devices {
		n, ok := in.BootOrder[k]
		if !ok || n < 0 || int64(n) > 4294967295 || n > 0 && used[n] {
			return kube.E(400, "Use distinct positive priorities or zero for each current boot device.")
		}
		*dest = nil
		if n > 0 {
			used[n] = true
			*dest = new(uint(n))
		}
	}
	return nil
}
