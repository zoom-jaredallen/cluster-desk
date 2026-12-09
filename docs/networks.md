# VM network interfaces

Open **Virtual machines**, select a guest and choose **View networks**. The list shows the VM template, including the default network, binding, and any configured model or MAC address. Use **Refresh networks** to reload it. For addresses reported by a running guest, see [VM diagnostics](vm-management.md).

## Choose networking during creation

Open **Networking → Virtual networks**. Filter by namespace or owner, then select a network to see the bridge, VLAN, declared subnet, eligible hosts and links to visible VM templates. A template reference includes stopped guests. A missing reference count means VM discovery was incomplete. A subnet is descriptive. Confirm the physical connection separately.

From **Create VM** or **Create VM from disk**, choose one of these modes.

| Mode | Guest interfaces | When to use it |
| --- | --- | --- |
| Pod only (default) | One masquerade adapter | Kubernetes Services and pod connectivity |
| LAN only | One or more Multus bridge adapters | Appliances that need a physical LAN address and a single default route |
| Pod + LAN | Pod adapter followed by LAN adapters | Guests that also serve Kubernetes clients. Check routes and DNS inside the guest |

Select a definition in the VM namespace. Review adapter order, model and MAC addresses. Keep the generated locally administered address for a DHCP reservation, enter a unique unicast MAC, or clear it for automatic assignment. Some DHCP servers identify clients by a guest-supplied identifier instead of the MAC. Verify the reservation against the actual lease. Confirm the uplink, switch VLAN, guest driver and firewall before creating the stopped VM. LAN traffic bypasses ordinary pod policies. A pod Service or port forward cannot reach a LAN-only guest through masquerade.

For example, to join an existing untagged `192.168.50.0/23` LAN, choose **LAN only** and its bridge definition. Enable DHCP on that interface in the appliance. Alternatively, on a compatible fresh cloud disk with one fixed-MAC LAN interface, select **Request DHCPv4 with cloud-init on first boot**. This supplies [NoCloud network data](https://kubevirt.io/user-guide/user_workloads/startup_scripts/) using a [version 2 MAC match](https://cloudinit.readthedocs.io/en/latest/reference/network-config-format-v2.html). Leave it off for images with their own setup. Start the guest and check its lease, prefix, route and DNS in the console or DHCP server. KubeVirt may need a guest agent to report the address.

Creation checks each definition UID and revision and compares explicit MACs against VM templates in the namespace. These checks cannot reserve a LAN address, see other networks' allocations or prevent concurrent changes. The VM stores definition names. Recheck them after changes. Saved sizing templates omit network selections and applying one resets networking to pod only.

The optional `networkPlan` on VM creation accepts `lan` or `dual`, ordered adapters, confirmation and optional DHCP. Omit it for the existing pod default. LAN only keeps the launcher's cluster networking and omits the guest pod adapter. The first LAN adapter stays protected in the stopped guest editor. Use Git for Flux-owned VM edits.


## Add a secondary interface

1. Ask the cluster administrator which Multus network in the VM namespace supports KubeVirt bridge binding on the eligible nodes. Discovery lists existing NetworkAttachmentDefinitions. It cannot verify the node configuration, IP allocation or guest drivers.
2. Stop the VM and wait for its instance to disappear. Open **View networks**.
3. Choose the attachment and give the interface a unique name of up to 63 lowercase letters, digits and internal hyphens.
4. Optionally open **Adapter options** to select a guest adapter model and an explicit unicast MAC. Check driver compatibility and network-wide uniqueness. Leave both unset for cluster defaults.
5. Select **Add interface**, review the updated list and start the VM when ready. Configure addressing in the guest if the network requires it.

To detach a supported secondary interface, stop the VM, select **Remove** beside the interface and confirm the VM and network. The network definition stays available to other guests. Neither action starts the VM.

## What stays protected

- The default pod or default Multus interface stays attached. If KubeVirt supplies an implicit pod network, the drawer shows it as an implicit default. Editing requires one explicit default or an all-LAN layout and a one-to-one match between network and interface names. Adding an explicit interface could otherwise suppress the implicit default.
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

1. Install Multus and a compatible bridge CNI plugin. Provision and verify the Linux bridge, physical uplink and switch configuration on each eligible node. A missing bridge can be created locally by CNI and leave the guest isolated.
2. In **Virtual networks**, choose **Create network**, the namespace, a name and the existing bridge. Leave VLAN blank on an untagged connection. Set an access VLAN only on a correctly configured trunk. Do not infer a VLAN ID from an IP subnet.
3. Optionally declare a subnet and eligible node names. These become `clusterdesk.local/lan-subnet` and `clusterdesk.local/bridge-hosts` annotations. For restricted definitions select and confirm a compatible named node when creating the VM. This application check is not a cluster admission rule. Without a host list, verify every possible destination, including migration targets.
4. Review and create the definition, or prepare the YAML for Git, include it in the intended Flux source and wait for reconciliation. The preview makes no write. Existing shared definitions remain under their owner's control. The builder supports guest-addressed Linux bridges, including a bridge first in a plugin chain. Inspect any additional plugins in the source.
5. Creating a definition does not change node uplinks, configure a switch, allocate addresses, install DHCP or attach guests. Reuse it in the builder or attach to a supported stopped guest.

The managed profile reserves definition changes for administrators in selected namespaces. Give the release account namespace-level list on `network-attachment-definitions.k8s.cni.cncf.io` for discovery, create for registration, and get/delete only where removal is appropriate. Kubernetes grants on this resource are powerful. Restrict the workload identity and enforce local admission rules independently.

**Removal checks.** Only definitions with the Cluster Desk field manager and label, exact generated configuration and no extra labels, annotations, owners or finalizers qualify. These metadata checks identify matching objects and cannot establish provenance against another authorized writer. Kubernetes enforces the reviewed UID and resource version. Removal preserves dependents and does not detach interfaces.

Multus allows cross-namespace references. Removal requires cluster-wide list access for pods, replication controllers, Deployments, DaemonSets, StatefulSets, ReplicaSets, Jobs, CronJobs, VMs, instances, instance replica sets and v1beta1 VM pools. Missing APIs, unreadable inventory, ambiguous references and known consumers block removal. Keep restricted deployments narrow. Use a separately authorized local identity for cleanup if necessary. Review custom controllers, saved templates, external automation and concurrent changes yourself. Kubernetes cannot lock all references while removing a definition.

Cluster-wide discovery uses GET `/api/v1/bridge-networks` and requires cluster list access. The scoped POST suffix `/manifest` prepares YAML. Use GET, POST or DELETE on `/api/v1/namespaces/{ns}/bridge-networks`. The [API contract](../api/openapi.json) documents typed inputs and confirmations.

## Load balancers

Open **Networking → Load balancers**. The directory starts with VM-related Services. Switch to all Services to inspect other applications. Filter by namespace, exposure, ownership or status. Open a row for addresses, port mappings, backend identities and Service events. A dual-stack launcher counts once. During migration, more than one launcher can represent a guest.

### Publish a route

1. Select **Publish service**, a writable namespace and a target. Use a Cluster Desk pool with at least one verified replica on the primary masquerade network. After publication the pool can scale to zero. A running standalone VM gets instance access. For access across restarts, start publication with an eligible stopped VM. The review explains any persistent template label.
2. Choose **ClusterIP** for cluster clients, **NodePort** for a node address and allocated port, or **LoadBalancer** for the installed provider. Stock K3s ServiceLB needs available host ports. A provider may restrict protocols or address availability. The app installs no network components.
3. Give each TCP or UDP mapping a unique name, listener port and numeric guest port. Verify the application listens on the guest interface and permits the traffic. Direct Multus LAN addresses, arbitrary selectors, weighted routing, HTTP routing and TLS termination are outside this workflow.
4. Leave affinity off to distribute new connections. ClientIP affinity can send repeated connections to one backend. External traffic policy Local requires a ready backend on the receiving node. Test from the intended client network, including firewall and NetworkPolicy behaviour. Publishing never changes security groups.
5. Review the server dry run and type the Service name. The review expires after five minutes and is bound to the actor, desired change, target and observed revisions. Refresh after a conflict or server restart. A dry run reserves no addresses or ports. Check live state after any uncertain result, especially if admission changed a write.

### Diagnose and change exposure

Check **Backends** for pod, guest, architecture, probe, port and termination state. Endpoint readiness alone cannot prove client reachability. Missing or unverified slice ownership makes totals uncertain. Manual slices may still carry traffic. For pending addresses inspect **Events**, provider capacity, host port conflicts and stale leases. Test each protocol independently.

Use **Edit service** to change supported fields. Kubernetes allocates ports. Unchanged named mappings retain applicable node ports. Review existing allocations before removing a mapping or changing type. For kube-vip allocations or retained address metadata, publish a differently named replacement and test it before withdrawing the old route. Verify the old address was released. Never assume a provider reservation means traffic is flowing.

**Withdraw** deletes only the selected Service, subject to UID and revision checks. The workspace follows finalization. Do not remove provider finalizers. Withdraw dependent Services before deleting a pool. Before rolling the console back, withdraw new routes or arrange independent management. A console rollback leaves Services active.

### Ownership and permissions

Use trusted namespace writers. Reserve pool and VM identity labels for Cluster Desk. Kubernetes routes by label continuously and another matching pod can receive traffic before the next inspection. Cluster Desk verifies observed identities at review and confirmation. These checks across several objects are non-atomic.

Managed mutations require write mode and administrator access to the namespace. Grant Service get, list, create, patch and delete, plus list access to pods, EndpointSlices, VMs, VMIs and pools. Event list access supplies diagnostics. Persistent VM publication also needs VM patch. No EndpointSlice or provider writes are required. Keep Flux, Helm and unsupported resources under their existing ownership. Portable YAML for supported managed routes omits ownership, allocated values and controller state. Review selectors and arrange a single owner before using it in Git.

The directory uses paged Service lists and batches EndpointSlice reads by page. Detail adds namespace inventory and optional events. The visible view refreshes at 30-second intervals and pauses automatic refresh when hidden. No background collector runs. See the [API contract](../api/openapi.json) and [qualification results](candidate-qualification.md).
