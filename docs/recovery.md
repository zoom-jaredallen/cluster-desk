# Snapshots, clones and restore

Open **Virtual machines**, select a VM and expand **Snapshots and clones**. The panel refreshes every ten seconds while visible. **Refresh status** requests an immediate update. Closing the drawer leaves submitted work running in KubeVirt.

## Take a snapshot

1. Check that the cluster serves the [KubeVirt snapshot API](https://kubevirt.io/user-guide/storage/snapshot_restore_api/). Persistent disks need compatible CSI snapshot support, a snapshot controller and a matching VolumeSnapshotClass. A local storage class may lack this capability.
2. For application consistency, quiesce the application or shut down the guest first. Online consistency depends on guest support. Keep separate backups outside the cluster.
3. Select **Take snapshot**, enter a unique snapshot name and select **Create snapshot**.
4. Wait for **Ready**. Review included and excluded volumes when KubeVirt reports them. A ready snapshot can omit disks. Confirm the contents and dependencies before relying on it.

## Create a separate VM

- To copy current state, select **Clone VM**, enter an unused VM name and select **Create clone**.
- To use an earlier point in time, choose **Restore to new VM** beside a ready snapshot, enter an unused VM name and select **Restore snapshot**. Keep the original VM available so the drawer can verify its identity.

Both paths submit a [KubeVirt clone](https://kubevirt.io/user-guide/storage/clone_api/) in the source namespace. Restore uses the selected snapshot as its source. Cluster Desk never requests an in-place rollback. Use lowercase letters, digits and internal hyphens for new names, up to 63 characters.

An accepted request can still fail. Wait for **Succeeded**, then inspect the new VM and its storage in inventory. Check guest hostnames, addresses, credentials, external configuration references and service selectors before running both VMs. Allow storage capacity for new claims.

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
