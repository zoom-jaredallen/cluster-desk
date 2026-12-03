# VM network interfaces

Open **Virtual machines**, select a guest and choose **View networks**. The list shows the VM template, including the default network, binding, and any configured model or MAC address. Use **Refresh networks** to reload it. For addresses reported by a running guest, see [VM diagnostics](vm-management.md).

## Add a secondary interface

1. Ask the cluster administrator which Multus network in the VM namespace supports KubeVirt bridge binding on the eligible nodes. Discovery lists existing NetworkAttachmentDefinitions. It cannot verify the node configuration, IP allocation or guest drivers.
2. Stop the VM and wait for its instance to disappear. Open **View networks**.
3. Choose the attachment and give the interface a unique name of up to 63 lowercase letters, digits and internal hyphens.
4. Select **Add interface**, review the updated list and start the VM when ready. Configure addressing in the guest if the network requires it.

To detach a supported secondary interface, stop the VM, select **Remove** beside the interface and confirm the VM and network. The network definition stays available to other guests. Neither action starts the VM.

## What stays protected

- The default pod or default Multus interface stays attached. If KubeVirt supplies an implicit pod network, the drawer shows it as an implicit default. Editing requires one explicit default and a one-to-one match between network and interface names. Adding an explicit interface could otherwise suppress the implicit default.
- Removal supports ordinary secondary Multus bridge interfaces in the VM namespace, including a configured model or MAC. Clear an explicit boot priority in **Edit VM settings** first. Use the manifest for other bindings, advanced device options or cross-namespace references.
- Controller-owned VMs and VMs with an instance type or preference are read-only here. Update their source configuration.
- Writes require a stopped VM with a Halted or Manual run strategy, or the older `running: false` setting. Wait for pending lifecycle, snapshot or restore operations to finish.

## Permissions and conflicts

Cluster Desk uses the caller’s Kubernetes permissions. The server must also allow writes.

| Operation | Namespace permissions |
| --- | --- |
| View template interfaces | Get virtualmachines.kubevirt.io |
| Discover attachments | List network-attachment-definitions.k8s.cni.cncf.io |
| Change an interface | Get and patch virtualmachines.kubevirt.io, get virtualmachineinstances.kubevirt.io |
| Add an interface | Also get the selected network-attachment-definitions.k8s.cni.cncf.io object |

If discovery fails, the existing interface list remains available. Check the Multus installation and namespace permissions. Cluster Desk returns attachment names and revisions without their CNI configuration.

A single JSON Patch tests the VM UID and resource version before changing both template arrays. Adding also checks the selected definition’s UID and revision immediately before the patch. Kubernetes stores its name in the VM, so a later change or replacement can affect the next boot. Coordinate changes to shared definitions. After a conflict, refresh the list and review the current configuration before retrying.
