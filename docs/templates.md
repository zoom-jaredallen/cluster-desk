# Create a VM and reuse its settings

Open **Virtual machines → Create VM** or use **Disks → Create VM from disk** to lock in a ready imported disk and its namespace. On a phone, open **VM summary** to see the checks. Select any check to return to its settings.

1. Enter the name and namespace. Search boot media by name, class or provisioning node. **Existing disk** uses the original writable volume. Make a separate copy first to preserve a reusable image. **Live ISO** boots read-only. **Install ISO** requires a separate target and explicit overwrite approval. A disk created blank can contain data.
2. Check the image architecture yourself. Cluster Desk can suggest an architecture from storage placement but cannot inspect the guest OS. Set CPU and memory or select a KubeVirt instance type.
3. Review placement. When visible, the bound PV's required node affinity narrows the host list. Installation needs a common host for both volumes. A single match suggests a node. Confirm the live node and its exact tolerations, or clear the field for automatic scheduling. A provisioning annotation is only a hint. Unknown placement, unbound claims, instance type constraints, taints and free capacity can affect scheduling.
4. Optionally expand **First boot** for a cloud-init hostname or SSH key. Under **Networking**, keep the pod default or select [LAN only or Pod + LAN](networks.md). Review the VM-specific adapters again after applying a template.
5. In **[Firmware and boot order](hardware.md)**, match the bootloader to your image, optionally keep UEFI variables and set disk or network priorities. Recheck these choices after applying a template.
6. Select **Review VM**. Each section has an **Edit** shortcut. **Create VM** opens the new stopped guest by UID. Start it separately when ready. See [Managing a VM](vm-management.md) for installation steps.

Creating a writable boot disk reference requires permission to list VMs, instances and pods in the namespace. Cluster Desk checks these consumers and the selected disk identities again before creation. Concurrent changes are still possible. Optional topology discovery reads the claim, bound PV and matching node labels with the caller's permissions.

## Choose an instance type

**Compute profile** lists namespace and cluster types separately, even when they share a name. The picker shows guest CPU and memory. An explicit `kubernetes.io/arch` selector that conflicts with the guest disables that choice. Check any additional requirements, such as device access, CPU models and other node labels, with your cluster administrator.

Discovery uses your Kubernetes access to `instancetype.kubevirt.io/v1beta1`. Allow `list` to discover types and `get` to verify the selected type. Grant access to `virtualmachineinstancetypes` in the target namespace and/or `virtualmachineclusterinstancetypes` at cluster scope. If one scope is unavailable you can still use the other or size manually.

Cluster Desk checks the selected object's UID and resource version immediately before submitting the VM. If it changed, go back to **Compute**, select **Refresh types** and review the current settings. The VM references the KubeVirt type by kind and name. KubeVirt applies the full definition, including placement and device requirements. The check cannot reserve the type against concurrent changes. Admission and scheduling can still fail.

## Save and apply a template

1. Choose the architecture and boot method. In **Compute**, set sizing or select an instance type. You can save these settings before selecting media.
2. Expand **VM templates**, enter a descriptive name and select **Save template**.
3. To reuse the settings, choose a **Saved template**, review it and select **Apply**. The form keeps the name, namespace and any locked source disk. It resets placement, other media, overwrite confirmation, hostname and SSH key.
4. Review **Compute** again. A saved instance type resolves by scope and name in the current cluster and destination namespace. Its settings can differ from the original. If unavailable or incompatible, explicitly choose another profile or manual sizing.

Templates live in browser storage for this site. Anyone using the same browser profile can see them, including after sign-out. Keep sensitive information out of template names. Clearing site data removes saved templates.

- Select **Export JSON** to share or back up one template.
- Use **Import template (JSON)** to add a shared file. Review it before applying. Names must be unique ignoring case.
- Select **Delete → Confirm delete** to remove a local template. Existing VMs and exported files are unaffected.

## Template files

Imports accept one JSON object up to 16 KiB. Use a visible name of 1–64 characters, `arm64` or `amd64`, and `boot` for a disk, `live` for a live ISO or `install` for ISO installation. Extra fields are rejected.

Version 1 remains supported for manual sizing. Choose 1–128 whole virtual CPUs and 1–1024 whole GiB of memory.

```json
{
  "version": 1,
  "name": "Small ARM guest",
  "architecture": "arm64",
  "cpu": 2,
  "memoryGiB": 4,
  "bootMethod": "boot"
}
```

Version 2 saves an instance type by `namespace` or `cluster` scope and Kubernetes resource name. It omits cluster identities and revisions so you can review a fresh selection at the destination.

```json
{
  "version": 2,
  "name": "Lab installer",
  "architecture": "amd64",
  "instanceType": { "scope": "cluster", "name": "general.small" },
  "bootMethod": "install"
}
```
