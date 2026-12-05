# CSI storage recovery

Open **Storage → Volume snapshots** to see CSI VolumeSnapshots. Select a snapshot to inspect its source claim, content binding, CSI driver, readiness, minimum restore size and retention policy. Open the claim’s snapshots from its claim detail to filter the directory by source. Expand **Snapshot classes** to see available drivers and recovery types. Cluster Desk uses the Kubernetes CSI snapshot v1 API. The distribution must provide the snapshot CRDs and controller, and the installed CSI driver must support the operation. K3s local-path volumes do not support this workflow. The Disks screen continues to handle KubeVirt guest recovery.

## Create a recovery point

1. Choose **New snapshot** or **Create backup**. A claim detail also opens the snapshot form with its namespace and claim filled in.
2. Select a bound claim and a named VolumeSnapshotClass for its CSI driver. Review and confirm the new name.
3. Refresh the snapshot detail until both the snapshot and its content report readiness. The API response accepts the request for reconciliation. Controller errors are shown without provider details.

Coordinate an application quiesce or application-native backup when you need consistency beyond the storage driver's capture guarantees. A live snapshot may capture in-flight writes. For Longhorn 1.12.1, a class with `type: snap` creates a local snapshot. A class with `type: bak`, the legacy `bs`, or an omitted `type` creates a backup to the volume's configured backup target. The Kubernetes default-class annotation and the Longhorn `type` default are independent. Cluster Desk requires an explicit class selection. [Longhorn v1.12.1 CSI controller](https://github.com/longhorn/longhorn-manager/blob/v1.12.1/csi/controller_server.go), [Longhorn backup class documentation](https://longhorn.io/docs/1.12.1/snapshots-and-backups/csi-snapshot-support/csi-volume-snapshot-associated-with-longhorn-backup/).

## Restore to a new claim

1. Open a ready snapshot and choose **Restore to new claim**.
2. Enter an unused PVC name in the snapshot's namespace. Select a storage class with the same CSI provisioner, an access mode it supports and a size at least as large as the snapshot's minimum restore size. The new claim uses the original volume mode verified from the bound content.
3. Review and confirm the new PVC name. Follow the link to the claim and wait for it to bind. A `WaitForFirstConsumer` class may wait for a workload. Verify the restored application data before switching workloads to the new PVC.

The controller provisions a fresh volume from the snapshot. A restore needs verified snapshot-to-content identity and source, matching driver, known volume mode and size, and readiness from both resources. It can use pre-provisioned content or a recovery point whose original claim was removed. [Kubernetes VolumeSnapshot documentation](https://kubernetes.io/docs/concepts/storage/volume-snapshots/).

## Delete a recovery point

Cluster Desk deletes snapshots it manages whose bound content and policy it can verify. The content controls what happens next even if the original class was replaced. With **Delete**, the CSI controller attempts to remove the content and underlying recovery data. Before removing a Delete-policy snapshot, the console checks other CSI contents for a shared provider handle. With **Retain**, the content and physical recovery data remain after the namespaced snapshot is removed. The storage administrator manages retained content and provider data through their existing tools. Removal is blocked while a claim references the snapshot, even after binding. Cross-namespace checks also cover direct CDI and VM template references. Keep recovery points needed by restored workloads. Do not delete a working claim simply to clear a reference. A provider such as Longhorn can continue restoring after Kubernetes reports a bound claim. Verify the restored data before deleting a recovery point with the **Delete** policy. Kubernetes and the CSI controller own finalizers and reconciliation.

## Access and review

Managed deployments require administrator authority in the selected namespace for mutations. The caller also needs Kubernetes access to the affected resources. Reads need `get` and `list` on VolumeSnapshots, `get` on VolumeSnapshotContents and `get` or `list` on VolumeSnapshotClasses. Review needs namespace `get`, bound PVC and PV `get` for capture, StorageClass `get` and PVC `get` for restore, and cluster-wide dependency reads including snapshot content listing for deletion as shown in the [example roles](../examples/managed/storage-roles.yaml). The preview and application both require the relevant `create` or `delete` permission because Kubernetes runs admission in dry-run mode.

Reviews are bound to the actor, namespace, operation and live object revisions. A review expires after five minutes. Cluster Desk rechecks the dependencies after the application dry run. Kubernetes provides name collision protection for creates and snapshot UID and resource-version preconditions for deletes. Other Kubernetes writers can still change a separate dependency between calls. After a timeout or ambiguous response, refresh the affected resource before retrying.
