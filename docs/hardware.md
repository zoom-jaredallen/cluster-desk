# Change VM hardware and inspect a guest

## Edit the next boot

Stop the VM, wait for **Stopped**, then open **Edit VM settings**. Save the changes and start the VM when ready. Reopen settings if the VM changed while the editor was open.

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
