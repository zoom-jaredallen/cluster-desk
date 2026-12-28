# Worker maintenance, recovery and resource requests

Start at **Host nodes → select a worker → Plan maintenance**. A successful preflight means you can review the first move. **Keep the worker online until evacuation completes.** Placement is an estimate. Recheck status immediately before shutdown and confirm that the application still answers on its normal route. Cluster Desk never powers off a host.

## When a replacement is waiting for storage

1. Open **Preflight**. Match the source Pod to its replacement and destination. Keep the remaining replica serving. A healthy storage replica count alone cannot establish that the replacement mounted its volume.
2. Inspect the replacement's scheduling and mount events, bound claim, CSI attachment and Longhorn volume. Check that the original Service has a ready endpoint. Restore access if any evidence is missing. Never force-delete the Pod or detach its volume to clear the warning.
3. Select **Recheck status**. The replacement needs to appear under the expected controller on another ready node, with its storage, Pod readiness and endpoint checks satisfied. Earlier replacements are checked again. A zero disruption allowance or an eviction refused by Kubernetes also holds the queue.
4. Select **Review next step** and confirm the worker name. This authorizes at most one more eviction. **Stop evacuation** holds future moves. A submitted eviction can still complete. Reopen the same worker and run after a lost response. Check the receipt before attempting any further work. If the node was replaced or removed, open Plan maintenance on a remaining worker as the same operator. Select **Review previous run** and verify the original UID before stopping it.
5. Once the worker has returned and is Ready, select **Review return to service**. This is a separate decision. The run can release only its own cordon on the original node UID. A prior cordon stays in place. Returning the worker does not rebalance Pods.

**Placement** accounts for reservations across the whole proposed move. A single eligible worker, unsupported placement, unmanaged Pod, local data, insufficient space or missing provider evidence can prevent evacuation. Mirror and DaemonSet Pods are identified separately. Coordinate VM moves through KubeVirt before proceeding. The migration API cannot enforce the required instance UID precondition. The worker workflow never submits a migration or bypasses an eviction budget.

**Recovery** and **Resources** link to the exact Deployment and namespace. A verified recovery point cannot make a node-local disk portable. For a supported persistent move, both the original backup and successful private startup must be within seven days and match the workload generation and claim identity. Proposed resource savings never count as free space.

## Rehearse a recovery

Open **Workloads → select a Deployment → Recovery**. Review covered objects, missing access, excluded volumes and separately supplied Secrets. A local snapshot alone cannot provide off-cluster protection.

1. Provision a dedicated, initialized restic repository on HTTPS S3 or MinIO outside the worker and cluster failure domain. Its owner is responsible for physical independence, retention, encryption credentials and periodic repository checks. Keep the password in independent custody. A repository label and TLS cannot prove where the storage lives.
2. In each authorized namespace provision a Secret named `desk-repo-…` with label `clusterdesk.local/backup-repository: "true"`. Supply `RESTIC_REPOSITORY` in `s3:https://…/bucket/prefix` form, `RESTIC_PASSWORD`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and optionally `ca.crt`. Use a credential manager. Anyone able to mount this Secret could read the whole repository. Isolate trust boundaries.
3. Select **Back up now** or **Schedule backups**. Schedules run every six hours, daily at 02:00 UTC or Sunday at 02:00 UTC. Overlapping scheduled Jobs are forbidden. Suspend before an on-demand run. Suspension preserves in-flight Jobs and all repository data. Check for missed runs and review a new schedule after changing source bindings.
4. Select **Verify fresh restore** on a completed point. Choose another active namespace labeled `clusterdesk.local/protection-rehearsal: "true"`, an unused name, the repository Secret there and a suitable storage class. Restore uses the exact snapshot and manifest, a new claim and restic byte verification. Existing data is never overwritten.
5. Provision application Secret references independently. In a dedicated namespace with enforced NetworkPolicy, select **Start private application**. Check the separate HTTP readiness result. The rehearsal creates a deny-all policy and one replica. It creates no public Service, Ingress, traffic cutover or schedule. Inspect retained claims even if startup failed. Remove only the verified rehearsal resources when finished.

The first profile covers directly managed Deployments and at most one bound ReadWriteOnce or ReadWriteMany filesystem claim up to 64 GiB. The manifest is limited to 32 KiB. Only approved text ConfigMaps labeled `clusterdesk.local/backup-config: "true"` are eligible. Check these for confidential data first. Secret references are recorded by name. Live filesystem copies can span application writes. Quiesce writers or use a separately tested database export. StatefulSet mappings, automated database exports and CSI snapshot staging are outside this profile.

Private startup requires one digest-pinned ordinary container using its default entry point, a supported local HTTP readiness path and supported mounts and configuration references. A valid archive can fail that profile. Keep the database and original request IDs with recovery records. If the Deployment has disappeared, the original operator can select its namespace in **Workloads**, open **Archived Deployments** and select the original name and UID. The archive list requires a complete namespace inventory of at most 100 Deployments. For a known point, the [protection review API](../api/openapi.json) accepts the saved name, UID and completed point ID, first for `verify`, then for `restore` with the verification ID. The source namespace must still have its original UID. A replacement Deployment, lost journal or recreated namespace requires separate repository recovery. See [Marketplace backups](application-recovery.md) for managed releases.

## Review resource requests

Open **Workloads → select a Deployment → Resources**. Select seven or thirty days of [Prometheus history](resource-history.md). Compare each running request with the proposed request, p95, peak, sample coverage and projected scheduling effect. The recommendation rounds 125% of p95 up to 10m CPU and 16 MiB memory, with memory covering at least the observed peak. The analysis bounds the selected set to eight Pods, twelve containers and eight claims.

Incomplete risk coverage, a changed rollout, idle usage, under 90% sample coverage, OOM events and sustained throttling can withhold advice. PVC estimates require at least seven comparable daily readings with sustained growth. Resizing and falling usage invalidate the estimate. Missing Prometheus leaves current requests visible.

Select only the fields you intend to change. Check autoscalers, surge capacity, quota, limits, owner and admission results. Export the diff for an externally managed workload. Keep previous values before confirming. Review expires in five minutes or on process restart. A request change causes a rollout. Monitor readiness and collect subsequent usage before claiming savings. To reverse a change, review the former values through the current workload owner. Limits stay unchanged.

## Enablement and rollback

All three write switches default off. Enable writes and the Workloads feature separately. For managed installations bind the minimum Kubernetes permissions to the console service account. Enabling a switch grants no Kubernetes permissions.

| Chart value under `operations` | Standalone environment variable | Additional access |
| --- | --- | --- |
| `workloadProtection` | `CLUSTERDESK_WORKLOAD_PROTECTION` | Administrator in both namespaces, persistent database, workload, Service, PVC, configuration, Pod, Job and CronJob reads. Grant Job creation separately from scheduling. Rehearsal needs fresh PVC, approved ConfigMap, policy and Deployment creation with reads for verification, including Pod list and ReplicaSet get. |
| `resourceAdvice` | `CLUSTERDESK_RESOURCE_ADVICE` | Local or unrestricted managed administrator with access to shared history, namespace, workload, autoscaler, node, quota and limit evidence. Grant patch only on selected Deployments. |
| `evacuations` and `nodeMaintenance` | `CLUSTERDESK_EVACUATIONS` and `CLUSTERDESK_NODE_MAINTENANCE` | Persistent database, unrestricted visibility, node patch and separate `create` on `pods/eviction`. Include PDBs, owner chains, Services, EndpointSlices, storage attachments and applicable provider reads. |

The [ordinary node policy](../examples/managed/operations-policy.yaml) disallows annotation changes. For evacuations use the [optional node policy and binding](../examples/managed/evacuation-policy.yaml) in place of its node documents. Preserve the independent quota policy. Adapt the service account match first. Test a dry run and an unrelated annotation denial before granting node patch.

Provision `cluster-desk-protection-reader` in each worker namespace. Give only named `get` access to the repository Secret, relevant PVC and, at the source, Deployment and approved ConfigMaps. The init container uses a projected token for identity checks. The restic container mounts the repository Secret. Restrict Job and CronJob creation using admission that pins the [worker profile](../internal/app/workload_protection_worker.go), commands, service account, credential names, mounts and approved destinations. Permit API, DNS and repository traffic for workers. Keep private application traffic isolated.

Before downgrading, suspend schedules, reconcile submitted work, finish or explicitly stop maintenance and resolve owned cordons. Preserve the database, claim identities and repository keys. Disable incremental writes before revoking grants and restoring the prior policy. A software rollback leaves Kubernetes objects in place. See the [qualification record](evidence/resilience-and-infrastructure.md) for tested boundaries.
