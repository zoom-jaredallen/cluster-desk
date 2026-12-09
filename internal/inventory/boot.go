package inventory

import "clusterdesk.local/clusterdesk/api/client"

// Decode only non-sensitive boot settings from both the template and the VMI.
// Never project kernel arguments, cloud-init data or other firmware identifiers.
type bootDomain struct {
	CPU      *struct{ Cores, Sockets, Threads int }
	Memory   struct{ Guest string }
	Firmware *struct {
		KernelBoot *struct{}
		Bootloader *struct {
			BIOS *struct{}
			EFI  *struct {
				SecureBoot *bool
				Persistent bool
			}
		}
	}
	Devices struct {
		AutoattachGraphicsDevice, AutoattachSerialConsole, AutoattachPodInterface *bool
		Disks, Interfaces                                                         []struct {
			Name      string
			BootOrder int
		}
	}
}

func (d *bootDomain) boot() *client.BootConfiguration {
	b := &client.BootConfiguration{Firmware: "default", BootOrder: map[string]int{}}
	for _, disk := range d.Devices.Disks {
		b.BootOrder["disk/"+disk.Name] = disk.BootOrder
	}
	for _, nic := range d.Devices.Interfaces {
		b.BootOrder["interface/"+nic.Name] = nic.BootOrder
	}
	if f := d.Firmware; f != nil {
		if l := f.Bootloader; l != nil {
			if l.BIOS != nil {
				b.Firmware = "bios"
			}
			if e := l.EFI; e != nil {
				b.PersistentEFI = e.Persistent
				b.Firmware = "uefi"
				if e.SecureBoot == nil || *e.SecureBoot {
					b.Firmware = "uefi-secure"
				}
				if l.BIOS != nil {
					b.Firmware = "custom"
				}
			}
		}
		if f.KernelBoot != nil {
			b.Firmware = "custom"
		}
	}
	return b
}
