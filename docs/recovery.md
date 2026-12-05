# Snapshots, clones and restore

Open **Virtual machines**, select a VM and expand **Snapshots and clones**. The panel refreshes every ten seconds while visible. **Refresh status** requests an immediate update. Closing the drawer leaves submitted work running in KubeVirt.

## Take a snapshot

1. Check that the cluster serves the [KubeVirt snapshot API](https://kubevirt.io/user-guide/storage/snapshot_restore_api/). Persistent disks need compatible CSI snapshot support, a snapshot controller and a matching VolumeSnapshotClass. A local storage class may lack this capability.
2. For application consistency, quiesce the application or shut down the guest first. Online consistency depends on guest support. Keep separate backups outside the cluster.
3. Select **Take snapshot**, enter a unique snapshot name and select **Create snapshot**.
4. Wait for **Ready**, then expand **Inspect snapshot disks**. Check which volumes were captured, whether their CSI snapshots are ready and which data was omitted. Configuration references such as container images, cloud-init and Secrets may still depend on resources available at boot.

## Create a separate VM

- To copy current state, take a fresh snapshot and wait for readiness. Select **Clone VM**, choose the source snapshot, enter an unused VM name and select **Create clone**.
- To use an earlier point in time, choose **Restore to new VM** beside a ready snapshot, enter an unused VM name and select **Restore snapshot**. Keep the original VM available so the drawer can verify its identity.

Review **Disk coverage** before submitting either copy. An omitted data volume or unverified backing snapshot prompts you to acknowledge possible missing data. A known failure, pending snapshot or identity mismatch stops submission until you resolve it. Missing permission to read the bound content cannot override a pending CSI snapshot. An unknown result can still permit a copy. Verify the resulting disks before using it. Keep omitted disks backed up separately. Controller-reported restore claims show where to verify the data after the copy.

Both paths submit a [KubeVirt clone](https://kubevirt.io/user-guide/storage/clone_api/) in the source namespace. Both use an explicitly retained snapshot. Keep it until the new disks mount and their contents have been verified. A controller can delete a temporary snapshot while a storage backend is still restoring its data. The lab reproduced this failure with Longhorn backup-backed snapshots. Use this path when the original guest must remain unchanged. Use lowercase letters, digits and internal hyphens for new names, up to 63 characters.

An accepted request can still fail. Wait for **Succeeded**, then inspect the new VM and its storage in inventory. Check guest hostnames, addresses, credentials, external configuration references and service selectors before running both VMs. Allow storage capacity for new claims.

## Roll back the original VM

Use **Review snapshot** beside the recovery point. Review current disk names, native restore requests and the snapshot deletion policy. Refresh the review to see progress. Prefer recovery to a separate guest when validating a backup.

For a rollback, stop the VM and wait for the instance to disappear. Use Halted or Manual. Confirm a separate backup, type the VM name and submit. The server checks the source identity, revisions, captured disk coverage, current claim identities, verified CSI readiness, other consumers, active restores and controller ownership. Disk rollback requires positive readiness from both KubeVirt snapshot content and the underlying CSI snapshots. A diskless VM can still use a legacy snapshot that reports no included or excluded volumes and has no content reference. Cluster Desk also blocks rollback of protected or externally managed VMs and deletion of protected or externally managed snapshots. Use their managing controller for changes. Managed installations require the administrator role.

The [KubeVirt restore controller](https://kubevirt.io/user-guide/storage/snapshot_restore_api/) replaces guest configuration and restores volumes with randomized names. Old DataVolumes can be removed. The request uses FailImmediate if the target is no longer ready. The controller resolves names asynchronously. Avoid concurrent GitOps edits, renames, storage changes and deletion. Verify the resulting claims and guest contents before relying on the restore.

## Remove a snapshot

First verify that every copy has mounted its own storage. A successful clone status alone is insufficient. Review the content policy, acknowledge the impact and type the snapshot name. The application checks native clone and restore requests, refuses unfinished dependencies and binds deletion to the snapshot UID and revision. CSI retention is controlled separately by the storage provider.

The review requires get/list on snapshots and restores, list on clones, VM and instance reads and pod inventory for disk checks. Disk rollback also requires the inspection reads below and get on PVCs to match captured claim identities. A changed claim or detached template requires recovery to a separate VM. Bind create on virtualmachinerestores and delete on virtualmachinesnapshots only in the intended namespaces. The review endpoint is GET /api/v1/namespaces/{ns}/vms/{name}/recovery/{snapshot}. POST requests rollback and DELETE removes the snapshot.

## Understand status and conflicts

The panel shows snapshots associated with the current VM UID and copies submitted through Cluster Desk. A new Cluster Desk snapshot can appear as pending before KubeVirt records its source UID. Restore requires a matching observed source UID, the selected snapshot UID, a successful phase and readiness. Deleting snapshots cannot be restored. Operation history lasts only as long as the native objects.

Cluster Desk checks the source VM UID and rejects an existing target. These checks happen before submission. KubeVirt resolves references by name asynchronously. Avoid replacing the source, snapshot or target while a request is pending. Each copy request uses its target name as the clone object name. An earlier request can occupy that name even if no target VM exists. Check status before retrying after a timeout.

For failures, check storage support and namespace quota. Use your Kubernetes credentials to inspect native snapshots, restores, clones and events. Manage retention and cleanup in Kubernetes.

## Permissions

Enable the VM module. Writes also require the server write switch. Grant only the required namespace permissions to the caller. Treat permission to create clones as authority to copy VM configuration and disk data through the KubeVirt controllers.

| Resource | Access |
| --- | --- |
| virtualmachines.kubevirt.io | Get the source and check destination names |
| virtualmachinesnapshots.snapshot.kubevirt.io | List for status, create for snapshots, get for restore |
| virtualmachineclones.clone.kubevirt.io | List for status, create for clone and restore |

The panel reports missing v1beta1 APIs and denied lists separately. A missing list permission disables the corresponding controls in the drawer. Kubernetes checks create permission at submission.

Disk inspection uses the same caller identity and binds the request to the current VM and snapshot UID. It reads KubeVirt snapshot content, then follows named references to CSI VolumeSnapshots and their bound contents. The report shows permission gaps, captured configuration references, omitted data and controller-reported restore claims. Verify the actual claim binding, mount and data before relying on a restore.

| Additional evidence | Read grant and scope |
| --- | --- |
| Captured volume and claim metadata | `get` on `virtualmachinesnapshotcontents.snapshot.kubevirt.io` in the VM namespace |
| CSI readiness and backing content | `get` on `volumesnapshots.snapshot.storage.k8s.io` in the VM namespace and `get` on the referenced cluster-scoped `volumesnapshotcontents.snapshot.storage.k8s.io` |
| Prior restore claims | `list` on `virtualmachinerestores.snapshot.kubevirt.io` in the VM namespace |

Review cluster-scoped content access before binding it. For a bounded set of known recovery points, restrict both CSI reads with `resourceNames`. Inspection needs neither CSI list access nor new write permissions. Missing optional reads appear as unverified evidence. The report reviews up to 32 volumes and 32 restored claims across at most four restore pages in a seven-second request budget. A limit or partial scan can leave evidence unavailable.

The API is `GET /api/v1/namespaces/{ns}/vms/{name}/recovery/{snapshot}/disks?snapshotUID={uid}` with `X-ClusterDesk-VM-UID`. A stale selection returns HTTP 409. Refresh recovery status and select the snapshot again.

## Repeat the integration check

Use a disposable deployment with writes enabled. The harness creates a temporary namespace and a scoped caller, then requests namespace deletion on exit.

```sh
python3 -B scripts/e2e/recovery.py --kubeconfig "$KUBECONFIG" \
  --app-namespace desk-qualification --release cluster-desk --arch arm64
```

The default fixture stays halted and has no disks. It verifies the source identity, stale selections, an occupied target and a CPU configuration change that distinguishes a current clone from a historical restore. Add `--storage-class my-csi-class` for an immediate-binding, snapshot-capable filesystem class. This also checks disk inclusion and separate claim identities. Verify application data recovery independently.

With CSI storage the harness verifies missing CSI access first, then grants only the named CSI snapshots and bound contents it created. It checks that the fixture caller cannot list CSI inventories, read an unrelated CSI object or delete bound content. This option requires authority to create temporary ClusterRoles and ClusterRoleBindings. Cleanup removes those grants by UID.

With CSI storage the harness writes a marker before the snapshot, changes it afterwards and mounts each resulting claim in a disposable verifier pod. It expects the original marker on the restored claim and the updated marker on the live clone. Use a filesystem storage class with automatic reclamation for disposable tests, or arrange cleanup of retained volumes.

### Migration from the first 0.3 candidate

Avoid direct VM clones with the 0.3 RC1 image on backup-backed storage. The lab observed successful KubeVirt clone status followed by a faulted Longhorn destination. The backup was missing when the replicas tried to restore. From RC2, API callers cloning a VM with disks must first obtain a ready snapshot and send both `snapshot` and `snapshotUID`. An old direct request for a disk-backed VM returns HTTP 409 with guidance. Diskless direct requests remain supported. The interface always uses named snapshots for copies.
