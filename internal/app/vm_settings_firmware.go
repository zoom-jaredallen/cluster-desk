package app

import (
	"encoding/json"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

// Switching bootloaders removes one subtree. Only permit that when every
// discarded option is understood and disposable. Toggling Secure Boot in
// place preserves all other EFI fields.
func (d *settingsDomain) firmwareSettings(out *client.VMSettings, managed bool) {
	var loader map[string]json.RawMessage
	if d.Firmware != nil {
		loader = d.Firmware.Bootloader
	}
	out.Firmware = "default"
	canSwitch := true
	if len(loader) > 0 {
		out.Firmware = "custom"
		var fields map[string]json.RawMessage
		switch {
		case len(loader) != 1:
		case loader["bios"] != nil && json.Unmarshal(loader["bios"], &fields) == nil && fields != nil:
			out.Firmware = "bios"
			canSwitch = len(fields) == 0
		case loader["efi"] != nil && json.Unmarshal(loader["efi"], &fields) == nil && fields != nil:
			out.Firmware = "uefi-secure"
			if string(fields["secureBoot"]) == "false" {
				out.Firmware = "uefi"
			}
			if string(fields["persistent"]) == "true" {
				out.PersistentEFI = new(true)
			}
			delete(fields, "secureBoot")
			if string(fields["persistent"]) == "false" {
				delete(fields, "persistent")
			}
			canSwitch = len(fields) == 0
		}
	}
	switch {
	case managed:
		out.FirmwareReason = "An instance type or preference manages this VM. Edit firmware in the manifest."
	case d.Firmware != nil && d.Firmware.KernelBoot != nil || out.Firmware == "custom":
		out.FirmwareReason = "Edit custom boot settings in the VM manifest."
	case out.Architecture != "amd64" && out.Architecture != "arm64":
		out.FirmwareReason = "Firmware changes require an explicit AMD64 or ARM64 guest architecture."
	default:
		if out.Architecture == "amd64" && canSwitch {
			out.FirmwareOptions = append(out.FirmwareOptions, "bios")
		}
		if canSwitch || out.Firmware != "bios" {
			out.FirmwareOptions = append(out.FirmwareOptions, "uefi")
			if out.Architecture == "amd64" && (d.Features == nil || d.Features.SMM == nil || d.Features.SMM.Enabled == nil || *d.Features.SMM.Enabled) {
				out.FirmwareOptions = append(out.FirmwareOptions, "uefi-secure")
			}
		}
		if len(out.FirmwareOptions) == 0 || len(out.FirmwareOptions) == 1 && out.FirmwareOptions[0] == out.Firmware {
			out.FirmwareReason = "No other supported firmware mode is available for this architecture and boot configuration."
		}
	}
}

func (d *settingsDomain) firmwarePatch(cur client.VMSettings, in client.VMSettingsChange) ([]settingsOp, error) {
	ops, err := d.loaderPatch(cur, in)
	if err != nil || in.PersistentEFI == nil {
		return ops, err
	}
	saved := cur.PersistentEFI != nil && *cur.PersistentEFI
	if saved == *in.PersistentEFI {
		return ops, nil
	}
	if saved {
		return nil, kube.E(422, "Existing persistent EFI state is protected. Review retention and recovery before changing it in the manifest.")
	}
	mode := in.Firmware
	if mode == "" {
		mode = cur.Firmware
	}
	if (mode != "uefi" && mode != "uefi-secure") || !slices.Contains(cur.FirmwareOptions, mode) {
		return nil, kube.E(422, "Select an editable UEFI mode before enabling persistent state.")
	}
	return append(ops, settingsOp{"add", domainPath + "firmware/bootloader/efi/persistent", true}), nil
}

func (d *settingsDomain) loaderPatch(cur client.VMSettings, in client.VMSettingsChange) ([]settingsOp, error) {
	mode := in.Firmware
	if mode == "" {
		return nil, nil
	}
	if !slices.Contains(cur.FirmwareOptions, mode) {
		return nil, kube.E(422, "This firmware mode is unavailable for the current architecture and boot configuration")
	}
	if mode == cur.Firmware {
		return nil, nil
	}
	const loader = domainPath + "firmware/bootloader"
	secure := mode == "uefi-secure"
	var ops []settingsOp
	if mode != "bios" && (cur.Firmware == "uefi" || cur.Firmware == "uefi-secure") {
		ops = append(ops, settingsOp{"add", loader + "/efi/secureBoot", secure})
	} else {
		if d.Firmware == nil {
			ops = append(ops, settingsOp{"add", domainPath + "firmware", map[string]any{}})
		}
		if d.Firmware == nil || d.Firmware.Bootloader == nil {
			ops = append(ops, settingsOp{"add", loader, map[string]any{}})
		}
		if cur.Firmware != "default" {
			old := "efi"
			if cur.Firmware == "bios" {
				old = "bios"
			}
			ops = append(ops, settingsOp{"remove", loader + "/" + old, nil})
		}
		if mode == "bios" {
			ops = append(ops, settingsOp{"add", loader + "/bios", map[string]any{}})
		} else {
			ops = append(ops, settingsOp{"add", loader + "/efi", map[string]bool{"secureBoot": secure}})
		}
	}
	if secure && (d.Features == nil || d.Features.SMM == nil) {
		smm := map[string]bool{"enabled": true}
		if d.Features == nil {
			ops = append(ops, settingsOp{"add", domainPath + "features", map[string]any{"smm": smm}})
		} else {
			ops = append(ops, settingsOp{"add", domainPath + "features/smm", smm})
		}
	}
	return ops, nil
}
