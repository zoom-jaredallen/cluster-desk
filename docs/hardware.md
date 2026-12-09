# Change VM hardware and inspect a guest

## Choose firmware during creation

Open **Virtual machines → Create VM** or **Disks → Create VM from disk**. After selecting media, architecture and adapters, open **Firmware and boot order**. Review the choices before creating the stopped guest.

| Guest | Automatic | Explicit choices |
| --- | --- | --- |
| AMD64 | Normally BIOS | BIOS, UEFI, UEFI with Secure Boot |
| ARM64 | UEFI without Secure Boot | UEFI without Secure Boot |

New standalone VMs created here keep a generated MAC address on their primary pod adapter across stops. Some cloud images bind DHCP to the first MAC they see. Existing VMs and Multus addresses stay unchanged. When copying a VM manifest, give the copy a distinct address and check guest network matching.

Automatic leaves the choice to KubeVirt, including any applicable preference. Select explicit UEFI for persistent variables. For an imported disk, match the original firmware. Changing the VM setting does not install an EFI bootloader or convert a disk. Secure Boot needs a trusted signed boot chain. See [virtual hardware](https://kubevirt.io/user-guide/compute/virtual_hardware/#biosuefi) and [ARM64 support](https://kubevirt.io/user-guide/cluster_admin/virtual_machines_on_Arm64/).

### Keep UEFI variables across stops

Enable this option to retain boot entries and other nonvolatile firmware settings across replacement of the launcher pod. It is off by default. KubeVirt provisions backend storage on start. Check `spec.configuration.vmStateStorageClass` on the KubeVirt resource, or the cluster default when unset, its filesystem storage profile, available capacity and namespace quota. This claim is separate from the OS disk. An accepted stopped template does not guarantee successful provisioning. Inspect claims and VM events if startup stalls.

Cluster Desk checks the state storage class independently of the boot disk. Discovery follows the explicit VM state class, then the virtualization default, then the Kubernetes default. It blocks enabling persistence when the named host lacks the known CSI driver, no node of the guest architecture has it registered, or the configured class is missing. It checks again on submission. Registration cannot establish free capacity, access modes or scheduling. Limited permissions, non-CSI provisioners and complex placement can leave discovery inconclusive. Verify these manually. Read-only discovery uses the caller’s existing access to KubeVirt installations, storage classes, CSI drivers, CSI nodes and nodes.

**Size the state claim before first boot.** In our ARM64 test, KubeVirt 1.9.1 requested 10 MiB before overhead. The firmware needed a 64 MiB variables file. A 128 MiB filesystem claim worked for this image. Size other configurations for their firmware, filesystem and any additional state. Cluster Desk leaves claim creation to KubeVirt.

If startup reports no space while writing a VARS file, stop the guest. Find its state claim using the `persistent-state-for` label and verify the VM owner. Protect any existing state and expand that claim if the class supports it. Wait for the resize to complete, including any required remount, then check guest startup. Increasing the boot disk does not change the state claim. For future VMs, configure a suitable minimum for new state claims in the cluster.

The stopped editor can enable persistence on an editable UEFI guest. It protects existing persistent state from accidental removal or a switch to BIOS. Back up required variables before deleting the VM, even when keeping its disks. Review state storage separately for migration, backup and recovery. See [KubeVirt persistent state](https://kubevirt.io/user-guide/compute/persistent_tpm_and_uefi_state/).

### Set device priority

The builder starts with the selected medium first and an installation target second. Choosing an occupied priority swaps the two. **Off** leaves a device attached without an explicit priority. When any device has a number, only numbered devices participate. Set everything to **Off** for firmware defaults. A network priority requires a compatible boot server and reachable network. After installation put the target disk first or detach the ISO.

Changing architecture resets incompatible choices. Changing devices can reset custom priorities. Applying a sizing template resets firmware and order. Check the review screen. **Hardware** shows the template and, when available, the instance specification. These describe requested settings. Verify an actual Linux EFI boot with `test -d /sys/firmware/efi` inside the guest.

The optional creation fields are `firmware`, `persistentEFI` and `bootOrder`. Omission preserves earlier defaults. Supply the whole priority map when customizing, including zero for unnumbered devices. Keys use `disk/boot`, `disk/installer` when installing, and `interface/<name>`. The builder excludes the cloud-init seed. Changes to stopped guests retain the existing identity and revision checks. Edit Flux-owned templates in Git.


## Edit the next boot

Stop the VM, wait for **Stopped**, then open **Settings → Edit VM settings**. Save the changes and start the VM when ready. Reopen settings if the VM changed while the editor was open.

| Setting | What you can change |
| --- | --- |
| CPU | On AMD64 and ARM64 guests with explicit topology, set sockets and cores per socket. AMD64 also allows threads per core. The product must be 1–128 vCPUs. |
| Memory | Set existing guest, request and limit quantities in whole MiB up to 1 TiB. Matching values move together by default. Select **Edit memory values separately** to split them. Different values appear separately from the start. |
| Firmware | AMD64 supports BIOS and UEFI with or without Secure Boot. On ARM64 the editor offers UEFI without Secure Boot. A cluster default stays in place until you select a mode. |
| Boot order | Set distinct positive priorities for disks and interfaces. Lower values boot first. With every device set to **Off**, firmware chooses the order. |

Check the installed OS and boot disk before changing firmware. A guest installed for BIOS may fail to boot under UEFI. Secure Boot requires signed boot software. Enabling it also enables System Management Mode (SMM) when absent. Explicitly disabled SMM blocks that choice. Disabling Secure Boot leaves SMM unchanged. The editor preserves firmware identifiers and blocks switches that would discard persistent EFI state, BIOS options or unfamiliar bootloader fields.

Choose a memory limit that covers the request and guest memory, and allow for virtualization overhead. Changing the request affects scheduling. Cluster admission, available resources and the guest image determine whether the VM can start.

Use the manifest for CPU pinning, NUMA, explicit CPU requests or limits, hotplug ceilings, huge pages and custom kernel boot settings. An instance type or preference keeps hardware fields read-only. Boot order remains independent. Without a supported explicit architecture, the editor retains the simple single-socket core control where compatible and leaves firmware unchanged.

The server checks the VM UID, resource version, run strategy, pending operations and absence of a running instance. It patches changed fields together. Reading requires `get` on virtual machines and instances in `kubevirt.io`. Saving also requires the server write switch and `patch` on virtual machines.

## Read a running guest

Expand **Guest details** to read the running instance and its network interfaces. Use **Refresh guest details** for a new reading. The panel makes no background polling requests.

The instance can report addresses from several sources. A pod network address may differ from an address inside the guest. The panel shows the source when available. A connected QEMU guest agent can provide its version, the guest hostname, operating system, kernel, machine and time zone. If the agent is disconnected or inaccessible, the panel keeps available instance data, which can be stale. The response omits guest user lists, commands and filesystem contents.

The caller needs `get` on `virtualmachineinstances` in `kubevirt.io`. For the additional agent fields, grant `get` on `virtualmachineinstances/guestosinfo` in `subresources.kubevirt.io`. The panel works with writes disabled.

## REST clients

Use the VM UID from inventory in `X-ClusterDesk-VM-UID` on both endpoints.

- `GET /api/v1/namespaces/{ns}/vms/{name}/guest` returns a projection of the running instance. Check `warning` before interpreting missing data.
- `GET /api/v1/namespaces/{ns}/vms/{name}/settings` returns the current revision and available controls. For `PATCH`, send that revision, changed settings and the `X-ClusterDesk-Request: 1` header. Use either `cpu` or the complete `topology` object. Use either `memoryMiB` or selected keys from `memoryFields`. Choose firmware from `firmwareOptions`.

See the [API contract](../api/openapi.json) and [VM management guide](vm-management.md).
