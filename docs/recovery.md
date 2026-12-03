# Snapshots, clones and restore

Open **Virtual machines**, select a VM and expand **Snapshots and clones**. The panel refreshes every ten seconds while visible. **Refresh status** requests an immediate update. Closing the drawer leaves submitted work running in KubeVirt.

## Take a snapshot

1. Check that the cluster serves the [KubeVirt snapshot API](https://kubevirt.io/user-guide/storage/snapshot_restore_api/). Persistent disks need compatible CSI snapshot support, a snapshot controller and a matching VolumeSnapshotClass. A local storage class may lack this capability.
2. For application consistency, quiesce the application or shut down the guest first. Online consistency depends on guest support. Keep separate backups outside the cluster.
3. Select **Take snapshot**, enter a unique snapshot name and select **Create snapshot**.
4. Wait for **Ready**. Review included and excluded volumes when KubeVirt reports them. A ready snapshot can omit disks. Confirm the contents and dependencies before relying on it.

## Create a separate VM

- To copy current state, take a fresh snapshot and wait for readiness. Select **Clone VM**, choose the source snapshot, enter an unused VM name and select **Create clone**.
- To use an earlier point in time, choose **Restore to new VM** beside a ready snapshot, enter an unused VM name and select **Restore snapshot**. Keep the original VM available so the drawer can verify its identity.

Both paths submit a [KubeVirt clone](https://kubevirt.io/user-guide/storage/clone_api/) in the source namespace. Both use an explicitly retained snapshot. Keep it until the new disks mount and their contents have been verified. A controller can delete a temporary snapshot while a storage backend is still restoring its data. The lab reproduced this failure with Longhorn backup-backed snapshots. Use this path when the original guest must remain unchanged. Use lowercase letters, digits and internal hyphens for new names, up to 63 characters.

An accepted request can still fail. Wait for **Succeeded**, then inspect the new VM and its storage in inventory. Check guest hostnames, addresses, credentials, external configuration references and service selectors before running both VMs. Allow storage capacity for new claims.

## Roll back the original VM

Use **Review snapshot** beside the recovery point. Review current disk names, native restore requests and the snapshot deletion policy. Refresh the review to see progress. Prefer recovery to a separate guest when validating a backup.

For a rollback, stop the VM and wait for the instance to disappear. Use Halted or Manual. Confirm a separate backup, type the VM name and submit. The server checks the source identity, revisions, current disk coverage, other consumers, active restores and controller ownership. Missing evidence can block this action. Managed installations require the administrator role.

The [KubeVirt restore controller](https://kubevirt.io/user-guide/storage/snapshot_restore_api/) replaces guest configuration and restores volumes with randomized names. Old DataVolumes can be removed. The request uses FailImmediate if the target is no longer ready. The controller resolves names asynchronously. Avoid concurrent GitOps edits, renames, storage changes and deletion. Verify the resulting claims and guest contents before relying on the restore.

## Remove a snapshot

First verify that every copy has mounted its own storage. A successful clone status alone is insufficient. Review the content policy, acknowledge the impact and type the snapshot name. The application checks native clone and restore requests, refuses unfinished dependencies and binds deletion to the snapshot UID and revision. CSI retention is controlled separately by the storage provider.

The review requires get/list on snapshots and restores, list on clones, VM and instance reads and pod inventory for disk checks. Disk rollback also requires get on snapshot contents and PVCs to match captured claim identities. A changed claim or detached template requires recovery to a separate VM. Bind create on virtualmachinerestores and delete on virtualmachinesnapshots only in the intended namespaces. The review endpoint is GET /api/v1/namespaces/{ns}/vms/{name}/recovery/{snapshot}. POST requests rollback and DELETE removes the snapshot.

## Understand status and conflicts

The panel shows snapshots associated with the current VM UID and copies submitted through Cluster Desk. A new Cluster Desk snapshot can appear as pending before KubeVirt records its source UID. Restore requires a matching observed source UID, the selected snapshot UID, a successful phase and readiness. Deleting snapshots cannot be restored. Operation history lasts only as long as the native objects.

Cluster Desk checks the source VM UID and rejects an existing target. These checks happen before submission. KubeVirt resolves references by name asynchronously. Avoid replacing the source, snapshot or target while a request is pending. Each copy request uses its target name as the clone object name. An earlier request can occupy that name even if no target VM exists. Check status before retrying after a timeout.

For failures, inspect the controller message, storage support and namespace quota. Administrators can inspect the native snapshot or clone and its events with kubectl. Manage retention and cleanup in Kubernetes.

## Permissions

Enable the VM module. Writes also require the server write switch. Grant only the required namespace permissions to the caller. Treat permission to create clones as authority to copy VM configuration and disk data through the KubeVirt controllers.

| Resource | Access |
| --- | --- |
| virtualmachines.kubevirt.io | Get the source and check destination names |
| virtualmachinesnapshots.snapshot.kubevirt.io | List for status, create for snapshots, get for restore |
| virtualmachineclones.clone.kubevirt.io | List for status, create for clone and restore |

The panel reports missing v1beta1 APIs and denied lists separately. A missing list permission disables the corresponding controls in the drawer. Kubernetes checks create permission at submission.

## Repeat the integration check

Use a disposable deployment with writes enabled. The harness creates a temporary namespace and a scoped caller, then requests namespace deletion on exit.

```sh
python3 -B scripts/e2e/recovery.py --kubeconfig "$KUBECONFIG" \
  --app-namespace desk-qualification --release cluster-desk --arch arm64
```

The default fixture stays halted and has no disks. It verifies the source identity, stale selections, an occupied target and a CPU configuration change that distinguishes a current clone from a historical restore. Add `--storage-class my-csi-class` for an immediate-binding, snapshot-capable filesystem class. This also checks disk inclusion and separate claim identities. Verify application data recovery independently.

With CSI storage the harness writes a marker before the snapshot, changes it afterwards and mounts each resulting claim in a disposable verifier pod. It expects the original marker on the restored claim and the updated marker on the live clone. Use a filesystem storage class with automatic reclamation for disposable tests, or arrange cleanup of retained volumes.

### Migration from the first 0.3 candidate

Avoid direct VM clones with the 0.3 RC1 image on backup-backed storage. The lab observed successful KubeVirt clone status followed by a faulted Longhorn destination. The backup was missing when the replicas tried to restore. From RC2, API callers cloning a VM with disks must first obtain a ready snapshot and send both `snapshot` and `snapshotUID`. An old direct request for a disk-backed VM returns HTTP 409 with guidance. Diskless direct requests remain supported. The interface always uses named snapshots for copies.
