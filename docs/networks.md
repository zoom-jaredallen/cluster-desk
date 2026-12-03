# VM network interfaces

Open **Virtual machines**, select a guest and choose **View networks**. The list shows the VM template, including the default network, binding, and any configured model or MAC address. Use **Refresh networks** to reload it. For addresses reported by a running guest, see [VM diagnostics](vm-management.md).

## Add a secondary interface

1. Ask the cluster administrator which Multus network in the VM namespace supports KubeVirt bridge binding on the eligible nodes. Discovery lists existing NetworkAttachmentDefinitions. It cannot verify the node configuration, IP allocation or guest drivers.
2. Stop the VM and wait for its instance to disappear. Open **View networks**.
3. Choose the attachment and give the interface a unique name of up to 63 lowercase letters, digits and internal hyphens.
4. Optionally open **Adapter options** to select a guest adapter model and an explicit unicast MAC. Check driver compatibility and network-wide uniqueness. Leave both unset for cluster defaults.
5. Select **Add interface**, review the updated list and start the VM when ready. Configure addressing in the guest if the network requires it.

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

If discovery fails, the existing interface list remains available. Check the Multus installation and namespace permissions. Cluster Desk returns attachment names, revisions and, when recognizable, the first CNI plugin and IP allocation provider. The full CNI configuration stays outside the browser.

A single JSON Patch tests the VM UID and resource version before changing both template arrays. Adding also checks the selected definition’s UID and revision immediately before the patch. Kubernetes stores its name in the VM, so a later change or replacement can affect the next boot. Coordinate changes to shared definitions. After a conflict, refresh the list and review the current configuration before retrying.

## Publish SSH, Remote Desktop or another guest port

Open **Virtual machines**, select the guest and choose **View service access**. The list covers Services labeled for this VM by Cluster Desk. Users with read access can inspect routes and connection instructions. In managed ingress mode only administrators can publish or withdraw within a writable namespace. The default cluster and local profiles require writes enabled and the corresponding Kubernetes permissions.

1. Select **Publish a port**. Choose SSH, Remote Desktop or a custom TCP/UDP port. Confirm that the guest is listening, that its firewall allows the connection and that the primary pod interface forwards the target port. A Multus address is independent of this workflow.
2. Leave **ClusterIP** selected for internal access. **NodePort** allocates a port on reachable nodes. **LoadBalancer** requests an address from the cluster provider and may expose a public endpoint, allocate node ports or incur charges. Review routing, firewall and access policy before confirming either external type.
3. Review the namespace, VM, lifetime and port mapping. Confirm the VM name. External exposure and persistent template changes each require explicit acknowledgement.
4. Refresh to see addresses and ready endpoint counts. A pending load balancer may need provider configuration. A ready endpoint only establishes launcher readiness. Check the guest application separately. **How to connect** shows a local port-forward command for TCP. Run it under your own Kubernetes identity and use an available local port.
5. To end access, choose **Withdraw**, confirm the Service name and refresh until it disappears. Kubernetes can take time to release a load balancer. Confirm deprovisioning with the provider when appropriate.

### Choose the lifetime before publishing

| VM state when publishing | Routing and cleanup |
| --- | --- |
| Running | The Service belongs to the exact VMI and selects its launcher by instance UID. Stopping or restarting replaces that identity. Kubernetes normally collects the old Service. Publish again for the replacement. |
| Stopped, Manual or Halted | The Service belongs to the VM. Publishing adds the VM UID as `clusterdesk.local/vm-uid` on the launcher template. Routing requires both this label and the matching KubeVirt `vmi.kubevirt.io/id` name label. Use a compatible KubeVirt release and a VM name that fits a label. The route can serve future starts. |

Persistent publication uses separate Kubernetes requests. The label remains after withdrawal or a failed create. Refresh before retrying. Coordinate with GitOps and other operators. A cloned template can inherit the original label. Review and remove an inherited label in the clone's source before publishing. Never reuse an existing Service by changing its labels. **Withdraw persistent Services before deleting the VM.** Keep-disks deletion orphans dependents, so an allocated address and charges can remain even without guest endpoints. Inspect orphaned or externally modified Services in Kubernetes.

### Additional namespace permissions

| Resource | Verbs | Purpose |
| --- | --- | --- |
| `virtualmachines.kubevirt.io`, `virtualmachineinstances.kubevirt.io` | get | Check the reviewed owner and observed state |
| `services` | list, get | Show managed routes and verify individual identities |
| `endpointslices.discovery.k8s.io` | list | Optional readiness counts |
| `services` | create, delete | Publish and withdraw |
| `virtualmachines.kubevirt.io` | patch | Add a persistent routing label to a stopped template |

The chart grants none of these permissions automatically. A namespace Service grant is powerful. Use a trusted workload identity and admission policy appropriate to the cluster. Cluster Desk does not request node mutations or pod forwarding permission for this workflow. Running the suggested local TCP command separately requires Service and pod lookup and pod port forwarding rights.

The API uses `GET`, `POST` and `DELETE` on `/api/v1/namespaces/{ns}/vms/{name}/services`. Supply `X-ClusterDesk-VM-UID` and the usual write header for changes. Use the current revision from GET. Withdrawal checks the managed labels, VM or instance owner, routing selector and reviewed Service UID and resource version. Kubernetes enforces both deletion preconditions. These checks cannot transact across multiple resources. Confirm observed state after timeouts.

## Define an existing bridge

In a VM drawer, open **Namespace networks**. The inventory covers the VM namespace and shows the first plugin and bridge where available. Existing definitions remain available in the interface picker. Missing Multus support disables definition creation.

1. Provision Multus, the bridge CNI plugin and the same Linux bridge on every eligible host. Verify the layer-two network, isolation and guest addressing. The bridge plugin can create a missing Linux bridge on attachment, which can leave guests isolated on individual nodes.
2. Choose **Define bridge**, enter a new definition name and the existing bridge device, then review the namespace. The form registers a single bridge plugin with empty IPAM. It sends no node changes and attaches no guests. Configure addresses inside the guest or use DHCP on the attached network.
3. For a stopped guest, use **View networks** to add a secondary interface. A later start invokes the CNI plugin.

The managed profile reserves definition changes for administrators in selected namespaces. Give the release account namespace-level list on `network-attachment-definitions.k8s.cni.cncf.io` for discovery, create for registration, and get/delete only where removal is appropriate. Kubernetes grants on this resource are powerful. Restrict the workload identity and enforce local admission rules independently.

**Removal checks.** Only definitions with the Cluster Desk field manager and label, exact generated configuration and no extra labels, annotations, owners or finalizers qualify. These metadata checks identify matching objects and cannot establish provenance against another authorized writer. Kubernetes enforces the reviewed UID and resource version. Removal preserves dependents and does not detach interfaces.

Multus allows cross-namespace references. Removal requires cluster-wide list access for pods, replication controllers, Deployments, DaemonSets, StatefulSets, ReplicaSets, Jobs, CronJobs, VMs, instances, instance replica sets and v1beta1 VM pools. Missing APIs, unreadable inventory, ambiguous references and known consumers block removal. Keep restricted deployments narrow. Use a separately authorized local identity for cleanup if necessary. Review custom controllers, saved templates, external automation and concurrent changes yourself. Kubernetes cannot lock all references while removing a definition.

Use GET, POST or DELETE on `/api/v1/namespaces/{ns}/bridge-networks`. The [API contract](../api/openapi.json) documents typed inputs and confirmations.
