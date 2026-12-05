# Storage

Open **Storage → Volumes and claims** to find persistent volume claims, persistent volumes, and StorageClasses. Select a namespace to narrow the claim directory and capacity totals. PVs, StorageClasses, and available PV capacity have cluster scope.

## Trace a claim

Open a claim to see its request, reported capacity, class, consumers, and volume attachments. A PV link requires the PVC and PV to point to each other, including the claim UID. A replacement claim with the same name does not inherit the old PV link. Where both objects are readable, the volume detail links back to its verified claim.

A pending claim in a class with `WaitForFirstConsumer` binds after Kubernetes schedules a consumer. Current conditions come from the PVC. Recorded events describe past provisioning or resize attempts. Check the consuming pod and PV attachments if multiple workloads use the same claim.

For a verified CSI binding, follow the Snapshots link to check recovery support. A verified Longhorn binding also links to the provider volume. K3s local-path provisioning works independently of the optional recovery and Longhorn pages.

## Compare capacity

- **Requested** sums the PVC storage requests in the selected scope.
- **Provisioned** sums the PV capacities. With a namespace selected it includes only PVs with verified bindings to claims in that namespace.
- **Available PVs** sums cluster-wide PVs in the Available phase with no claim reference. This measures unbound Kubernetes PVs. Free space on provisioner disks is a separate metric.

The capacity view marks affected totals unavailable if their inventories were denied or incomplete. The directories can show the pages they read before a request stopped.

## Review storage changes

Select a specific namespace before creating a claim. Choose a named StorageClass, access mode, volume mode, and capacity. Local-path uses ReadWriteOnce and Filesystem. Kubernetes handles allocation and binding after the create is accepted.

A managed claim can grow when its verified CSI binding and live class support expansion. The requested capacity increases first. The provisioner and kubelet update reported size asynchronously. Repeated growth is blocked while an earlier resize remains incomplete.

Deleting a claim requires verified Cluster Desk ownership and a complete dependency check. Existing workloads, claim clones, snapshots including ready recovery points, attachments, and controller protection can block removal. Check the PV reclaim policy before confirming. Delete permits the provisioner to remove the PV and its data. Retain leaves both for manual reclamation.

With cluster storage writes enabled, an unrestricted administrator can create a non-default StorageClass from the installed local-path or Longhorn provisioner profile. The source class identifies the provisioner. The new class uses the provisioner's defaults with the reviewed reclaim policy and the profile's binding and expansion settings. A verified Cluster Desk class can be removed after the claim, volume, and workload-template checks find no references. A PV provisioned for a verified Cluster Desk claim can be switched from Delete to Retain.

A storage review runs Kubernetes admission in dry-run mode and expires after five minutes. Confirm by entering the exact resource name. Apply rechecks permissions, live object revisions, and dependencies. Kubernetes reconciles accepted changes separately. If an apply times out, inspect the live object before retrying.

## Access and limits

Managed namespace writes require an administrator and a writable namespace. Cluster writes also require an unrestricted administrator and the installation's cluster storage opt-in. Caller-token mode uses the caller's Kubernetes RBAC. The proxy viewer has no Storage workspace.

PVC removal checks the selected namespace's pods, built-in controllers, KubeVirt guests and pools, CDI DataVolumes, claim clones, and CSI snapshots where the APIs are served. It also checks cluster-wide PVC, CDI DataVolume and DataSource references, VM templates, attachments and retained CSI contents. A ready local snapshot can still depend on the source volume. Keep independent backups. Native provider snapshots outside CSI can be lost with the source. Other Kubernetes or third-party resources may refer to a claim indirectly, and controllers may create a reference after the final check. Kubernetes admission and storage protection remain authoritative. The console performs no PV deletion and leaves existing reclaim policy unchanged when removing a claim.

Inventory requests stop after twenty pages of at most one hundred resources per collection. A larger or inaccessible inventory can prevent a safe review.
