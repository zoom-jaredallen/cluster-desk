package inventory

import (
	"encoding/json"
	"testing"
)

func TestBootInventory(t *testing.T) {
	var vm, instance object
	if err := json.Unmarshal([]byte(`{"metadata":{"uid":"u","namespace":"lab"},"spec":{"template":{"spec":{"domain":{"firmware":{"bootloader":{"efi":{"secureBoot":false,"persistent":true}}},"devices":{"disks":[{"name":"root","bootOrder":2}],"interfaces":[{"name":"lan","bootOrder":1}]}}}}}}`), &vm); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"metadata":{"namespace":"lab","uid":"i","ownerReferences":[{"controller":true,"apiVersion":"kubevirt.io/v1","kind":"VirtualMachine","uid":"u"}]},"spec":{"domain":{"firmware":{"bootloader":{"efi":{}}}}}}`), &instance); err != nil {
		t.Fatal(err)
	}
	v := projectVMs([]*object{&vm}, []*object{&instance}, nil)[0]
	b := v.TemplateBoot
	if b == nil || b.Firmware != "uefi" || !b.PersistentEFI || b.BootOrder["disk/root"] != 2 || b.BootOrder["interface/lan"] != 1 || v.InstanceBoot == nil || v.InstanceBoot.Firmware != "uefi-secure" {
		t.Fatal(v)
	}
	if projectVMs([]*object{&vm}, nil, nil)[0].InstanceBoot != nil {
		t.Fatal("invented runtime settings")
	}
}
