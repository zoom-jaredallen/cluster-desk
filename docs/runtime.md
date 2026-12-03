# Live migration and disk changes

Open a running VM and expand **Live operations**. Cluster Desk reads the current instance and checks each action using your Kubernetes identity. Select **Refresh live operations** to see updated migration and disk status. A successful submission means KubeVirt accepted the request. Check the observed result before submitting another one.

## Move a running VM

On main after RC1, **Review** beside a destination means the reported kernel versions differ or the current instance records a failed move to that node name. Select the node to see why. A node may have been replaced since the failure. These warnings leave the decision with the operator. Matching versions and architecture cannot guarantee CPU register compatibility, particularly on heterogeneous-core ARM hosts. Inspect the previous failure and verify the guest after a move.

1. Review the source host and **Excluded nodes**. If KubeVirt reports that the instance cannot migrate, review its reason first. Local storage, network bindings or a VM pinned to its current node can prevent migration.
2. Choose a **Destination node**, select **Migrate live** and confirm the move. The guest can pause briefly.
3. Refresh and verify the migration result and host. If the request stays pending, check scheduling events and the migration resource in the VM namespace.

Use a KubeVirt version that honors `MigrateOptions.addedNodeSelector`. Cluster Desk sends the destination's unique hostname label and architecture to the VM migrate subresource. It leaves the VM's placement rules unchanged. Check that the cluster supports this selector before relying on a particular destination.

The instance must report `LiveMigratable=True`. Cluster Desk checks the source and destination Linux host architectures against the running guest. It excludes the current node, unavailable or cordoned nodes, nodes without KubeVirt scheduling enabled, ambiguous hostname labels and conflicts with the instance's node selector, required node affinity, explicit CPU model, required CPU features or hard taints. KubeVirt and the scheduler make the final decision, including host CPU compatibility, available resources, pod affinity, networking and storage topology.

## Change a running disk

These operations use the KubeVirt VM subresources and persist across restarts. The cluster must support [volume hotplug](https://kubevirt.io/user-guide/storage/hotplug_volumes/). Feature gates vary by version. A permission check can pass even when admission rejects the operation. Cluster Desk shows the upstream error and never restarts the guest to work around it.

- **Attach live** adds a writable SCSI disk. Verify guest driver support first. Choose a completed DataVolume in the same namespace with a matching, bound, writable claim that it controls. The name must be a DNS label. Cluster Desk excludes VM-owned disks, known ISO images, archives, name conflicts and claims referenced by VM templates, instances, pending additions or active pods. Verify the disk contents and identity in the guest before writing.
- **Detach live** keeps the DataVolume and claim. Stop applications using the device, flush writes and unmount or offline it inside the guest. Verify that it holds no boot, swap or other active data. Confirm this in the drawer. Cluster Desk cannot verify guest usage. Removing an active disk can corrupt data.

Removal requires a ready hotplug attachment with a device target and matching secondary SCSI mappings in the VM and instance. The disk, volume and DataVolume names must match. Explicit boot entries, the first hard disk and VM template volumes are protected. For unsupported devices, review the VM configuration and plan a stopped change.

## Permissions and API

Both actions require writes enabled in Cluster Desk. The disks module must also be enabled for disk changes. Grant permissions to the caller in the intended namespace, with cluster scope only where the resource requires it.

| Check | Kubernetes access |
| --- | --- |
| Instance identity and pending operations | Get virtualmachines and virtualmachineinstances, list virtualmachineinstancemigrations in kubevirt.io |
| Caller permission | Create selfsubjectaccessreviews in authorization.k8s.io |
| Migration | List nodes and update virtualmachines/migrate in subresources.kubevirt.io |
| Disk eligibility | List virtualmachines, virtualmachineinstances, datavolumes in cdi.kubevirt.io, persistentvolumeclaims and pods |
| Disk change | Update virtualmachines/addvolume or virtualmachines/removevolume in subresources.kubevirt.io |

Under `/api/v1/namespaces/{ns}/vms/{name}`, read `GET /runtime` with `X-ClusterDesk-VM-UID`. Send the reviewed VM revision, instance UID and instance revision with `POST /migrate` or `POST /hotplug`. Include `X-ClusterDesk-Request: 1`. The [OpenAPI contract](../api/openapi.json) lists the node, disk and claim identity fields. Detach also requires `unmounted: true`.

The server repeats eligibility checks and reads both VM and instance revisions again immediately before submission. KubeVirt addresses these subresources by name without atomic UID preconditions. Concurrent replacements, label changes and new consumers can still race the request. Coordinate changes with other operators. After a timeout, refresh and inspect cluster state before retrying.

See the [KubeVirt live migration guide](https://kubevirt.io/user-guide/compute/live_migration/) for cluster requirements.

Live attachment requires an existing hard disk so that the added device can be removed safely. On submission the server checks the backing volume identity, required node affinity and CSI driver registration when the caller can read the relevant PersistentVolume, Node and CSINode. A namespace-only caller can still submit without those optional reads. Check storage placement separately and follow the observed attachment status. A successful submission can still fail asynchronously.

## Follow or cancel a migration

Open **Live operations** to see the migration name, phase, source, destination, mode and start time as KubeVirt reports them. The panel polls active transfers every five seconds while visible outside review. Use **Refresh live operations** to check again after a failed read or scheduling delay. Verify the final node and guest workload even after KubeVirt reports success.

For a matching active pre-copy transfer, an administrator can review **Cancel migration** and submit **Request cancellation**. The server reads the VM, instance and migration again, checks their identities and requests deletion of the exact migration UID and revision. KubeVirt may complete the transfer before cancellation takes effect. There is no atomic lock across these objects.

The action stays unavailable while the instance is unmatched, after handoff, during an existing cancellation, for detected controller or evacuation work, or when the effective configuration does not explicitly disable post-copy. Let those transfers finish or coordinate with the cluster administrator. In managed mode the login needs administrator access in the guest namespace. Kubernetes must permit get and delete on virtualmachineinstancemigrations. The REST operation is DELETE on the VM's `/migration` route. See [VM pool and migration permissions](vm-pools.md).
