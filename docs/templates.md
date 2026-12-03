# Create a VM and reuse its settings

Open **Virtual machines → Create VM**. The wizard creates a stopped KubeVirt VM only after you review it and select **Create VM**. Use **Back** to change a selection.

1. **Basics**. Enter the VM name and namespace. Choose the boot method and match the guest architecture to the image. If the visible workers have only one supported architecture, the wizard selects it. Check the choice on mixed clusters and when node inventory is unavailable. The count of matching nodes does not guarantee scheduling.
2. **Compute**. Set CPU and memory manually or select a KubeVirt instance type. Leave placement automatic or review a named node and accept its exact tolerations. For local storage, choose a node that can access the disk.
3. **Media**. Select a ready DataVolume from the same namespace. A live ISO boots read-only. For installation, select a separate target and confirm the installer can overwrite it. A disk created blank can now contain data. For compatible disk images, you can set a cloud-init hostname and SSH public key.
4. **Review**. Check the destination, architecture, sizing, placement and disks. If you started from a template, check the effective settings after any edits. Select **Create VM** and start it separately when ready. See [Managing a VM](vm-management.md) for installation steps.

## Choose an instance type

**Compute profile** lists namespace and cluster types separately, even when they share a name. The picker shows guest CPU and memory. An explicit `kubernetes.io/arch` selector that conflicts with the guest disables that choice. Check any additional requirements, such as device access, CPU models and other node labels, with your cluster administrator.

Discovery uses your Kubernetes access to `instancetype.kubevirt.io/v1beta1`. Allow `list` to discover types and `get` to verify the selected type. Grant access to `virtualmachineinstancetypes` in the target namespace and/or `virtualmachineclusterinstancetypes` at cluster scope. If one scope is unavailable you can still use the other or size manually.

Cluster Desk checks the selected object's UID and resource version immediately before submitting the VM. If it changed, go back to **Compute**, select **Refresh types** and review the current settings. The VM references the KubeVirt type by kind and name. KubeVirt applies the full definition, including placement and device requirements. The check cannot reserve the type against concurrent changes. Admission and scheduling can still fail.

## Save and apply a template

1. Choose the architecture and boot method. In **Compute**, set sizing or select an instance type. You can save these settings before selecting media.
2. Expand **VM templates**, enter a descriptive name and select **Save template**.
3. To reuse the settings, choose a **Saved template**, review it and select **Apply**. The wizard returns to **Basics** and keeps the current VM name and namespace. It resets placement and clears media, overwrite confirmation, hostname and SSH key.
4. Review **Compute** again. A saved instance type resolves by scope and name in the current cluster and destination namespace. Its settings can differ from the original. If unavailable or incompatible, explicitly choose another profile or manual sizing.

Templates live in browser storage for this site. Anyone using the same browser profile can see them, including after sign-out. Keep sensitive information out of template names. Clearing site data removes saved templates.

- Select **Export JSON** to share or back up one template.
- Use **Import template (JSON)** to add a shared file. Review it before applying. Names must be unique ignoring case.
- Select **Delete → Confirm delete** to remove a local template. Existing VMs and exported files are unaffected.

## Template files

Imports accept one JSON object up to 16 KiB. Use a visible name of 1–64 characters, `arm64` or `amd64`, and `boot` for a disk or live ISO or `install` for ISO installation. Extra fields are rejected.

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
