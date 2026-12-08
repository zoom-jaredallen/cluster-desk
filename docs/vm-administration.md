# VM administration

Open the guest workspace or select one visible VM in the inventory. Review the namespace and current instance before requesting a power change. Managed deployments also check the signed-in role and namespace. Kubernetes makes the final authorization and admission decisions.

## Provisioning and Flux ownership

A branch icon identifies a Flux Kustomization in the VM and disk inventories. For a tracked guest, review Start, Stop and Delete through [Git integration](git-integration.md). Confirm the resulting Flux revision before continuing. A direct change can be reconciled away.

For a standalone guest waiting on an upload or placement, Stop checks that the reviewed pending instance still belongs to the VM and has no assigned node. Wait for the instance to disappear before reviewing deletion. A halted guest can show Stopped while its DataVolume is still provisioning. Inspect the named disk and preserve it if you intend to resume the upload.

## Restart, pause and resume

Restart shuts down the current instance and asks KubeVirt to boot a replacement. Save work and expect connections to close. Pause suspends execution and keeps resources allocated. Resume continues the paused instance. A paused guest can miss network timeouts and application deadlines.

The application offers actions for a running instance controlled by the selected VM. It checks both object revisions, instance ownership and observed state before requesting the action through the official KubeVirt client. These subresources are addressed by name. A concurrent replacement after the final check can still race a request. Coordinate with other operators. A successful request means KubeVirt accepted it. Refresh and inspect the instance before retrying a timeout.

### When restart is accepted but the guest stays down

Check the replacement instance, VM events and launcher status before sending another request. In testing on Radxa RK3588 hosts, KubeVirt accepted restart and a new launcher failed during QEMU register initialization. A VM can then show Starting or CrashLoopBackOff while KubeVirt retries. A successful HTTP response and a running launcher alone do not prove the guest booted. Check the serial or graphical console and the guest workload. Keep the disks while diagnosing host compatibility.

## Edit a stopped VM

Stop the guest and wait for pending power, disk, snapshot and restore work to finish. Resolve pool or GitOps ownership before editing. A controller may revert a direct change.

| Setting | Effect |
| --- | --- |
| Halted | Keep the guest stopped until explicitly started. |
| Manual | Allow explicit lifecycle commands. |
| Always | Maintain a running guest, including after shutdown. |
| RerunOnFailure | Run the guest and retry failures. A normal shutdown can leave it stopped. |
| Once | Run a single instance. |

Changing a run strategy can immediately start the VM. Editing a legacy boolean power setting converts it to a run strategy when the strategy changes. Priority class applies to the next launch. Use an existing non-system class or clear the field for the cluster default. An unavailable class can prevent scheduling.

Labels and annotations apply to the VM object. Use ordinary labels and avoid controller namespaces. Editable annotations are `description`, `notes`, `owner`, `environment`, `purpose` and `user.clusterdesk.io/*`. Sensitive-looking keys are filtered. Keep credentials out of all metadata. Only the displayed keys can be changed through this editor. Hidden annotations such as the last applied manifest remain untouched.

The API tests the VM UID and resource version in the JSON Patch. On conflict, reload the current settings and review your edits again.

## Delete with a storage review

1. Open the separate trash icon or **Settings → Manage VM → Review deletion**. Verify backups. Stop the VM separately and open a fresh review once its instance disappears. Check whether GitOps or another controller will recreate it.
2. Review the persistent disks and type the VM name. Keeping persistent disks requests Kubernetes orphan propagation. This is the default and applies to other dependents too. Independently managed disks stay independent. Temporary guest state such as an empty disk does not survive deletion.
3. Select **Also delete VM-owned disks** only when you intend to remove their contents. Check the disposition beside every disk and acknowledge the data loss. This requests foreground garbage collection. The application requires attached, ready template DataVolumes with a single matching VM controller owner, bound claims owned by those DataVolumes and no detected additional consumers. Another VM template, instance or active pod referencing an owned claim blocks this choice. Uncertain ownership or incomplete consumer checks also block it. The application never sends a separate disk delete request.
4. Submit once. A conflict clears confirmation and requires a new review. Follow **Recent tasks** in this browser tab. Requested means the API accepted the operation. Observed requires the guest to disappear from inventory and a direct check to confirm absence. If the outcome is unknown, use **Check removal** for a read-only check and consult Activity before retrying. Verify retained DataVolumes and PVCs independently. Kubernetes finalizers can delay deletion. The storage reclaim policy controls what happens to the backing volume after claim deletion.

**Retained configuration.** KubeVirt can leave orphaned ControllerRevisions after a keep-disks deletion. These records can contain previous guest configuration. Account for them in your retention policy. Before any cleanup, verify the original owner UID, the exact revision identity and the absence of other consumers. Cluster Desk does not request permission to remove revisions in the managed deployment example.

The review covers persistent VM volume references and directly owned DataVolumes and claims in the namespace. It fingerprints identities, ownership and readiness, and checks again at submission. Kubernetes enforces UID and revision preconditions on the VM delete. There is no atomic transaction across the VM and storage, and garbage collection can affect other dependents. Avoid concurrent ownership, attachment and storage changes. The review cannot detect every external controller or future consumer. Keep disks when uncertain.

## API and permissions

Under `/api/v1/namespaces/{ns}/vms/{name}`, supply `X-ClusterDesk-VM-UID`. Mutations also require `X-ClusterDesk-Request: 1`. See the [OpenAPI models](../api/openapi.json).

| Request | Kubernetes permissions and payload |
| --- | --- |
| `GET /administration` | Get VM and instance. Disk review lists namespace DataVolumes and PVCs. A missing disk permission can disable deletion while leaving other settings visible. |
| `POST /restart`, `/pause`, `/resume` | Send the VM revision, instance UID and instance revision. Update the corresponding `subresources.kubevirt.io` resource, respectively `virtualmachines/restart`, `virtualmachineinstances/pause` and `virtualmachineinstances/unpause`. |
| `PATCH /administration` | Patch the VM. Send the reviewed revision and changed fields. A supplied metadata map replaces the editable subset. Omit untouched maps. Send an empty priority class to clear it. |
| `DELETE /administration` | Delete the VM. Send the reviewed revision, exact confirmation name, both disk lists and the opaque storage review. Omit `deleteOwnedDisks` or set it to false to retain disks. Cascade also requires listing VMs, instances and pods. |
