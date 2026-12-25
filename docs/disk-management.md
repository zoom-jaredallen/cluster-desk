# Manage disks and images

**Disks** lists CDI DataVolumes. Capacity shows the current PVC request when inventory can match the same-name claim and its controlling DataVolume. Otherwise it shows the original DataVolume request. Open a disk to distinguish these values. CDI filesystem overhead and driver allocation can make them differ.

Select a disk name to open its workspace. Follow the links to its claim, storage class, provisioning node and referencing guests when available. Use **Disks** in the breadcrumb to return to the filtered list. A bookmarked disk includes its UID. If another disk takes its name, select the replacement from inventory before acting.

**Copy disk**, **Expand claim** and **Delete disk** each open a separate review when your permissions and storage allow the operation. Eligible boot disks also offer **Create VM from disk**. Cancelling a review returns to the same disk.

## Bring in an image

Use **Upload image** for a local QCOW2 or ISO. For an image reachable from the cluster, use **Import image**.

### Upload a local file

1. Select the file, namespace and storage class. Check the expanded capacity. If several classes are marked default, select one explicitly.
2. **Storage profile default** shows the effective CDI volume and access modes. Cluster Desk reads the first property set again before creation and records both modes on the DataVolume. An incomplete or unreadable profile cannot be used as a default. Choose an explicit supported Filesystem or Block mode for ReadWriteOnce instead. Profile discovery uses optional cluster-level list and get permissions on `storageprofiles.cdi.kubevirt.io`.
3. For **WaitForFirstConsumer**, enter a compatible target node and confirm the reviewed tolerations. Local storage can tie future VMs to that node. Select **Start upload** and leave the drawer open. If placement is discovered later, confirm the node and select **Continue upload**. Cluster Desk keeps the selected file, requests binding and waits for UploadReady on the same disk before sending bytes.
4. A rejected claim stops preparation and shows safe CDI guidance. **View disk** opens the existing target. Check events, references and retention before removing any unfinished upload. After five minutes of pending preparation, check status again. This limit does not cut off the file transfer.

### Import from a remote source

1. Select a web server or container registry. Enter a direct HTTP(S) URL or a CDI-compatible registry disk such as `docker://registry.example.org/guests/linux:v1`. Prefer HTTPS and immutable registry digests.
2. Choose the image format, destination namespace, new disk name, capacity and storage class. Size a compressed image for its expanded contents. ISO media attaches as read-only installation media.
3. Review the source and destination before submitting. CDI performs the transfer. The disk workspace shows its phase and numeric progress when available. Wait for **Succeeded** before attaching.
4. For delayed binding, select a compatible node for a managed pending filesystem or block claim where supported. A temporary Job requests a read-only mount or device and exits without accessing the data. The CSI driver and container runtime must support the selected mode. Check Job events if provisioning stalls. An immediate-binding class simplifies imports and copies, particularly for raw block.

Use trusted sources that need no credentials. The URL persists on the DataVolume. Do not include secrets anywhere in it. User information, queries and fragments are rejected. The application does not download remote content or manage registry credentials. Configure importer egress, DNS and redirect restrictions in the cluster. URL syntax checks alone cannot enforce network policy. Plain HTTP offers no server authentication or transport protection.

On a mixed cluster, inspect the registry index and select the child manifest for the intended **guest** architecture. Use `docker://registry.example.org/images/guest@sha256:…` with the full child digest. Pinning the parent index still allows platform selection during import. See the [independent ARM64 and AMD64 readback](candidate-qualification.md).

## Recover an interrupted local upload

Select **Check disk status** in the upload drawer. This only reads CDI state. If processing finished, open the ready disk. If CDI is still working, check again later. When CDI reports UploadReady, **Retry entire file** starts at byte zero against the same DataVolume. A changed identity requires a fresh selection. If you closed the drawer, reopen the disk in **Disks** and select **Upload file** once it is ready to receive data.

## Create a VM from an imported disk

Open **Disks**, select a completed boot disk and choose **Create VM from disk**. The form pins the namespace and disk identity. Imported DataVolumes without a format label are supported. Alternatively open **Virtual machines → Create VM → Existing disk** and search by disk name, class or provisioning node.

Check the guest architecture against the image. Review the [placement checks and VM settings](templates.md), then create the stopped guest. Starting it can change the original disk. Make an independent copy first if you need a reusable image. Cluster Desk blocks writable disks referenced by another VM, instance or active pod.

A Flux-managed disk keeps its ownership. To manage the new VM through Flux, declare it separately in Git.

## Review an existing disk

Open the disk to see its available actions. For delayed local binding, enter a target node directly in the disk view. Check the reported architecture and tolerations, confirm the node and select **Bind pending claim**. The review checks current ownership, capacity and known consumers. Refresh the review after any change or conflict. Confirm observed completion before retrying a timed-out operation.

| Action | Requirements and effects |
| --- | --- |
| Copy disk | Stop guests using the source. Choose a new name in the same namespace. Allocate at least the larger of the source claim request and capacity, rounded up to GiB. CDI selects the supported clone method. Keep the source offline and unchanged until the copy succeeds. Check the resulting contents. |
| Expand claim | Use an independent, offline, bound disk on a class that allows expansion. Request a larger total PVC size in GiB. Check allocated capacity and remount if filesystem resize is pending. Guest partitions and filesystems may need separate growth. Shrinking is unsupported. |
| Delete disk | Back up data and detach the disk even from stopped VMs. Type the exact name. Deletion requires an independent completed or failed DataVolume and its exclusively owned same-name claim. Foreground garbage collection can remove the PVC and other dependents. The reclaim policy determines backing volume retention. Check external consumers too. |

Before deletion, Cluster Desk checks workload templates and VolumeSnapshots in the disk namespace. A scaled-down Deployment, suspended CronJob or VM pool can still depend on the disk. A ready snapshot can still need its source. Review those references before removing the disk. A denied, interrupted or incomplete list blocks deletion. An optional snapshot, VM pool or VM instance replica set API can be absent at the start of its scan. Copy and expansion keep their own eligibility checks.

The API checks both object identities and versions and rechecks namespace consumers. Expansion and deletion require the disk and claim to be free of external management markers. With cluster storage administration enabled, Cluster Desk also checks VolumeAttachments for the backing volume and blocks changes if the check fails or an attachment remains. Namespace-only access cannot verify cluster-wide attachments. Expansion tests the PVC identity and revision in the patch. Deletion sets DataVolume UID and revision preconditions. Kubernetes cannot make the entire review atomic across resources. CDI resolves clone sources by name. Coordinate changes with other operators and controllers. External consumers, cross-namespace references and future requests can be invisible. Manage unusual ownership, incomplete imports without a claim, external controllers and unsupported storage layouts directly with the responsible administrator.

## Access and API

Under `/api/v1/namespaces/{ns}`, use `POST /imports`, `GET /disks/{name}/management?uid=…`, `POST /disks/{name}/copies`, or `PATCH` and `DELETE` on the management path. Send the review identities unchanged and include `X-ClusterDesk-Request: 1` for writes. See the [request schemas](../api/openapi.json).

In the managed profile, operators can copy and administrators can additionally import, expand and delete within the configured namespaces. Kubernetes also checks the following permissions.

- Read and list DataVolumes and PVCs. List VMs, instances and pods to check consumers. Read storage classes to verify expansion.
- To review deletion, allow namespace-scoped lists of ReplicationControllers, Deployments, ReplicaSets, StatefulSets, DaemonSets, Jobs, CronJobs, VirtualMachineInstanceReplicaSets, VirtualMachinePools and VolumeSnapshots. See the [storage read example](../examples/managed/storage-roles.yaml) for the API groups. Only bind the list permissions needed in the disk namespace.
- Create DataVolumes for imports and copies. CDI may also require create on `datavolumes/source` in the source namespace for clone authorization.
- Patch PVCs only where expansion is needed. Grant DataVolume delete only where removal is intended. The app never issues a standalone PVC delete.
- For optional delayed placement, allow node reads and binding Job creation and inspection.

Grant these permissions separately from cluster-wide inventory reads. The chart does not add write grants automatically. Snapshot-based guest recovery is covered in the [recovery guide](recovery.md).
