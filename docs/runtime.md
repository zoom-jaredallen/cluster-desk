# Live migration and disk changes

Open a running VM and expand **Live operations**. Cluster Desk reads the current instance and checks each action using your Kubernetes identity. Select **Refresh live operations** to see updated migration and disk status. A successful submission means KubeVirt accepted the request. Check the observed result before submitting another one.

## Move a running VM

1. Review the guest, its current host and the observation time. The KubeVirt method shows whether the move copies memory or also copies disks. Under **Excluded nodes**, check the reason a host cannot be selected.
2. Choose a **Destination node** to compare the observed checks. **Review** flags an earlier failed move, a kernel difference, a launcher constraint or low estimated headroom. **Unknown** means that Cluster Desk could not establish the result from your visible cluster data.
3. Select **Migrate live**, verify the guest and both hosts, and confirm. The guest can pause briefly. Follow **Migration progress** and verify the current host, guest connectivity and workload.

The instance must report `LiveMigratable=True`. Cluster Desk checks matching Linux architecture, the unique hostname label, node readiness, KubeVirt scheduling, the instance's node selector and required affinity, hard taints, and advertised CPU requirements. Dedicated CPU placement needs `kubevirt.io/cpumanager=true`. The label cannot show free exclusive CPUs, SMT alignment or NUMA topology. A kernel or architecture match alone does not establish CPU register compatibility.

Destination capacity uses the running launcher's requests, including init containers and pod overhead. When available, the comparison subtracts requests for non-terminal pods bound to the candidate node. The target launcher is rendered separately. Admission, preemption, affinities, resource devices and changing allocations can change the result. KubeVirt and the scheduler make the final placement decision.

For claim-backed disks, the review checks shared access, current PVC and PV binding identity, destination PV node affinity and CSI node registration where visible. An ordinary directly attached PVC transfer needs `ReadWriteMany`. For ephemeral disk overlays, check that the destination can mount the backing claim while KubeVirt copies the overlay. A KubeVirt-managed volume migration uses separate source and destination claims. Check those claims with the storage administrator when the instance records such a move. Also check persistent EFI or TPM state, storage health and capacity, and whether each network binding supports migration.

Use a KubeVirt version that honors `MigrateOptions.addedNodeSelector`. Cluster Desk sends the destination's unique hostname label and architecture to the VM migrate subresource and leaves the VM placement rules unchanged. Verify the observed target host after the move.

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
| Optional launcher evidence | List pods in the selected guest namespace |
| Optional mount and topology evidence | Get the guest's persistentvolumeclaims, their bound persistentvolumes and destination csinodes in storage.k8s.io |
| Optional requested capacity | List pods across namespaces filtered to the candidate node. In managed mode this is available only to all-namespace administrators. |
| Disk eligibility | List virtualmachines, virtualmachineinstances, datavolumes in cdi.kubevirt.io, persistentvolumeclaims and pods |
| Disk change | Update virtualmachines/addvolume or virtualmachines/removevolume in subresources.kubevirt.io |

Extra evidence uses your existing Kubernetes permissions. Ask for narrowly scoped read access if you need details you cannot see. Each review bounds discovery by time and size. Capacity and CSI registration checks cover up to eight prospective destinations per review, and submission checks the selected destination.

Under `/api/v1/namespaces/{ns}/vms/{name}`, read `GET /runtime` with `X-ClusterDesk-VM-UID`. Send the reviewed VM revision, instance UID and instance revision with `POST /migrate` or `POST /hotplug`. Include `X-ClusterDesk-Request: 1`. The [OpenAPI contract](../api/openapi.json) lists the node, disk and claim identity fields. Detach also requires `unmounted: true`.

The server repeats destination identity, CPU, placement and available storage checks, then rereads VM and instance revisions and checks for pending operations before submission. KubeVirt addresses these subresources by name without atomic UID preconditions. Concurrent replacements, label changes and new consumers can still race the request. Coordinate changes with other operators. After a timeout, refresh and inspect cluster state before retrying.

See the [KubeVirt live migration guide](https://kubevirt.io/user-guide/compute/live_migration/) for cluster requirements.

Live attachment requires an existing hard disk so that the added device can be removed safely. On submission the server checks the backing volume identity, required node affinity and CSI driver registration when the caller can read the relevant PersistentVolume, Node and CSINode. A namespace-only caller can still submit without those optional reads. Check storage placement separately and follow the observed attachment status. A successful submission can still fail asynchronously.

## Follow or cancel a migration

Open **Live operations** to follow destination scheduling, preparation, transfer and handoff. The panel shows observed source and destination hosts, mode, start and finish times, and the verified target launcher when visible. A requested hostname can appear before Kubernetes assigns a target node. Refreshes run every five seconds for visible active transfers outside confirmation, with one read in flight.

If scheduling stalls, read the target launcher's events for quota, capacity, affinity, image or storage problems. After failure, verify the current host and guest connectivity. Compare the source and destination events in **Diagnostics** before retrying. For CPU register failures, compare the destination kernel, KVM and CPU topology. After an interrupted request or failed read, use **Refresh live operations** to check for an existing transfer before submitting again.

For a matching active pre-copy transfer, an administrator can review **Cancel migration** and submit **Request cancellation**. The server reads the VM, instance and migration again, checks their identities and requests deletion of the exact migration UID and revision. KubeVirt may complete the transfer before cancellation takes effect. There is no atomic lock across these objects.

The action stays unavailable while the instance is unmatched, after handoff, during an existing cancellation, for detected controller or evacuation work, or when the effective configuration does not explicitly disable post-copy. Let those transfers finish or coordinate with the cluster administrator. In managed mode the login needs administrator access in the guest namespace. Kubernetes must permit get and delete on virtualmachineinstancemigrations. The REST operation is DELETE on the VM's `/migration` route. See [VM pool and migration permissions](vm-pools.md).
