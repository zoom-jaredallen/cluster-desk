package storage

import "testing"

func TestCreateBootConfiguration(t *testing.T) {
	in := guestRequest()
	in.InstallTarget = "target"
	in.Firmware = "uefi-secure"
	in.PersistentEFI = true
	in.BootOrder = map[string]int{"disk/installer": 2, "disk/boot": 1, "interface/default": 3}
	g := &in.virtualMachine("lab", true, "").Spec.Template.Spec
	if err := in.configureBoot(g); err != nil {
		t.Fatal(err)
	}
	d := g.Domain
	e := d.Firmware.Bootloader.EFI
	if !*e.SecureBoot || !*e.Persistent || !*d.Features.SMM.Enabled || *d.Devices.Disks[0].BootOrder != 2 || *d.Devices.Disks[1].BootOrder != 1 || *d.Devices.Interfaces[0].BootOrder != 3 {
		t.Fatal("wrong firmware or priority")
	}
	in = guestRequest()
	in.Architecture = "arm64"
	in.Firmware = "uefi"
	in.BootOrder = map[string]int{"disk/boot": 0, "interface/default": 1}
	g = &in.virtualMachine("lab", false, "#cloud-config").Spec.Template.Spec
	if err := in.configureBoot(g); err != nil {
		t.Fatal(err)
	}
	if *g.Domain.Firmware.Bootloader.EFI.SecureBoot || g.Domain.Devices.Disks[0].BootOrder != nil || g.Domain.Devices.Disks[1].BootOrder != nil {
		t.Fatal("ARM EFI or excluded device")
	}
	for _, tc := range []struct {
		arch, mode string
		persistent bool
		order      map[string]int
	}{
		{"arm64", "bios", false, nil}, {"arm64", "uefi-secure", false, nil}, {"amd64", "bios", true, nil}, {"amd64", "", true, nil}, {"amd64", "bad", false, nil},
		{"amd64", "", false, map[string]int{"disk/boot": 1}}, {"amd64", "", false, map[string]int{"disk/boot": 1, "interface/default": 1}}, {"amd64", "", false, map[string]int{"disk/boot": -1, "interface/default": 0}}, {"amd64", "", false, map[string]int{"disk/boot": 1, "disk/cloudinit": 0}},
	} {
		in := guestRequest()
		in.Architecture = tc.arch
		in.Firmware = tc.mode
		in.PersistentEFI = tc.persistent
		in.BootOrder = tc.order
		if err := in.configureBoot(&in.virtualMachine("lab", false, "data").Spec.Template.Spec); err == nil {
			t.Errorf("accepted %+v", tc)
		}
	}
	for _, mode := range []string{"", "bios", "uefi"} {
		in := guestRequest()
		in.Firmware = mode
		g := &in.virtualMachine("lab", false, "").Spec.Template.Spec
		if err := in.configureBoot(g); err != nil {
			t.Fatal(err)
		}
		if *g.Domain.Devices.Disks[0].BootOrder != 1 || g.Domain.Devices.Interfaces[0].BootOrder != nil {
			t.Fatal("lost default priorities")
		}
		f := g.Domain.Firmware
		if mode == "" && f != nil || mode == "bios" && f.Bootloader.BIOS == nil || mode == "uefi" && *f.Bootloader.EFI.SecureBoot {
			t.Fatal(mode)
		}
	}
}

func TestBootRequestReachesKubeVirt(t *testing.T) {
	in := guestRequest()
	in.Firmware = "uefi-secure"
	in.PersistentEFI = true
	in.BootOrder = map[string]int{"disk/boot": 2, "interface/default": 1}
	vm, err := makeGuest(t, in, vmSource, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := group(group(group(group(vm, "spec"), "template"), "spec"), "domain")
	efi := group(group(group(d, "firmware"), "bootloader"), "efi")
	if efi["persistent"] != true || efi["secureBoot"] != true || group(group(d, "features"), "smm")["enabled"] != true {
		t.Fatal(d)
	}
	for name, priority := range map[string]float64{"disks": 2, "interfaces": 1} {
		item := entries(group(d, "devices"), name)[0].(map[string]any)
		if item["bootOrder"] != priority {
			t.Fatal(item)
		}
	}
	in.BootOrder["interface/default"] = 2
	if posted, err := makeGuest(t, in, vmSource, "", nil); err == nil || posted != nil {
		t.Fatal("invalid priority reached Kubernetes")
	}
}
