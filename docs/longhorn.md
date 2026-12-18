# Longhorn storage and I/O history

Open **Storage → Longhorn** to inspect attachment, robustness, provisioned size and the controller-reported size per replica. The all-namespace view also shows disk capacity, physical free space, reserved space and scheduled replica space. Longhorn applies its own scheduling and placement policy when deciding whether another replica can fit. Scope-limited managed sessions see volumes with a verified PVC and PV binding in a permitted namespace. Select a namespace when the session covers more than one. Open a volume to see its placement, replicas, last successful backup and observed backup records. The claim and persistent volume links require a current binding.

Kubernetes reads use the active Cluster Desk connection. Installations can set `CLUSTERDESK_LONGHORN_NAMESPACE` if Longhorn runs outside `longhorn-system`. Grant the connection `get` and `list` on `volumes` in that namespace and `list` on `nodes`, `replicas` and `backups` in the same namespace. Verified bindings use PVC `get` and `list` in the selected workload namespace and PV `get` and `list` at cluster scope. Supported read operations are discovered against `longhorn.io/v1beta2`. Cluster Desk shows missing, unsupported, denied and incomplete reads independently of the other storage workspaces.

## All namespaces

With the updated Cluster Desk host, local sessions and unrestricted managed administrators can open the full workspace. Selecting a workload namespace returns to verified volume diagnostics. A restricted account cannot query provider-wide names, node paths, settings or recovery sources through the new endpoints.

| View | What to check |
| --- | --- |
| Dashboard | Inspect the highest priority volume exception, then follow **View replica placement**. Health counts link to filtered volumes. Scheduled allocation and physical disk usage measure different things. An incomplete inventory cannot establish totals. |
| Nodes | Select a matrix cell for the runtime, failure time, disk and other copies. Open **Nodes & disks** for reservations, scheduling, tags and placement. The replica and attachment lists also include records without a verified volume owner. |
| Volumes | Search by workload, claim or name. Use Layout to show more columns. Saved views keep searches and filters in the current browser tab. Open the volume for attachment tickets, snapshot history, engine progress, recovery points, provider policies, verified Kubernetes links and I/O history. |
| Recurring Jobs | Inspect schedules, next UTC run, execution counts and memberships inferred from explicit job and group labels. Check assignments before deleting a shared job. |
| Backup & Restore | Filter the timeline by day, cutoff and source. A circle is a local snapshot. A square is a remote backup. Nearby points occupy separate rows at their original times. Crowded rows and narrow screens use a named list. Check the selected name and UTC time before reviewing a change. Backups with missing or conflicting source creation times remain separately accessible. System backups and restores use separate histories. |
| Events | Filter by resource, kind and type. Events refresh every 30 seconds while visible. Refresh the workspace to update the other inventories. |
| Advanced | Inspect backing image copies, orphan references, engine versions, instance managers and support bundles. Opening Support does not generate an archive. |
| Settings | Select an entry for its current value and application status. Manager definitions add descriptions, allowed choices, ranges and engine-specific values when available. |

### Which backups belong to this volume?

The timeline and volume history use the same host check. Longhorn records when the backup store first saw a volume. That time can differ from the Kubernetes creation time and can survive reuse of a volume name. Cluster Desk checks the volume and target labels against provider status, matches the latest completed backup ID and snapshot time reported by the volume, and links completed points from the same store whose snapshot times fall after this volume was created and through that latest snapshot. The timeline checks the current UID and target again. A resynchronized catalog record does not reset the age of a backup.

If the latest point is missing, timestamps are ambiguous, or the host cannot verify the source, check **Backup & Restore → Backups**. The catalog retains independent records, including failed and in-progress operations. A point marked **source unverified** does not establish protection for a new volume with the same name. Verify restored data independently before switching workloads. Upgrade the host alongside the signed workspace to enable these associations.

### Provider access

Keep the original storage Role for the existing diagnostics. For additional read access, review the separate [example Role](../examples/managed/longhorn-workspace.yaml). Bind only permissions appropriate for the connection. The chart creates no extra grant. Kubernetes Events and Longhorn settings can contain sensitive information even when Cluster Desk shows only selected fields.

The workspace uses the host's `/api/v1/storage/longhorn-ops/{collection}` routes. Install the matching host before upgrading the workspace. If an independent workspace override is installed it takes precedence over the bundled version. An older host without these routes falls back to the previous diagnostics.

### Enabling changes

Writes are off by default. Writes require persistent application state. The available operations depend on the session, the selected namespace, the API version and the installation switches. A visible action can still fail Kubernetes admission, RBAC or a manager check.

| Helm value | Server setting | Effect |
| --- | --- | --- |
| `allowWrites` | Host write switch | Enables change requests for authorized sessions. |
| `storage.clusterAdministration` | `CLUSTERDESK_STORAGE_CLUSTER_ADMIN` | Enables cluster storage administration. |
| `storage.longhornManager` | `CLUSTERDESK_LONGHORN_MANAGER` | Enables manager definitions and the manager adapter. |
| `storage.longhornOperations` | `CLUSTERDESK_LONGHORN_OPERATIONS` | Select operation families. Use a Helm list or a comma-separated environment variable. The empty default allows no writes. Choose `volumes` for volume and replica changes, `protection` for snapshots, jobs and recovery, and `maintenance` for infrastructure, settings and diagnostics. |
| `storage.longhornDestructive` | `CLUSTERDESK_LONGHORN_DESTRUCTIVE` | Adds selected higher-risk actions with typed confirmation. Examples include resource deletion, detach, salvage, restore in place, engine deployment, settings and transfers. |

Set each applicable boolean switch to `true`. Even the first set of writes can allocate storage, create Kubernetes resources, change placement or expose data to a workload. Only enable it on a trusted installation. Test the exact manager version, roles and network path on isolated infrastructure before production use.

For managed installations with a protected cluster network, `storage.longhornService` (`CLUSTERDESK_LONGHORN_SERVICE=true`) routes approved manager operations directly to `http://longhorn-backend.<provider-namespace>.svc:9500`. This client uses no Kubernetes credentials, proxy, cookies or redirects. Grant ingress only from the Cluster Desk pod and namespace to Longhorn manager TCP port 9500. This port exposes privileged unencrypted management operations. Protect namespace writers, endpoints and pod identity. Service mode requires a trusted cluster network. Kubernetes resource reads and native writes still use Kubernetes authorization.

By default manager calls go through the authenticated Kubernetes Service proxy to `longhorn-backend` on port 9500 in the configured provider namespace. The connection needs the corresponding verbs on `services/proxy` in that namespace. GET, POST and PUT map to get, create and update. This is a powerful grant that can expose operations beyond the Cluster Desk interface. The example Role omits it. Restrict the service, endpoint writers, namespace, network and account accordingly. The browser cannot choose a proxy path, HTTP method or remote server. Manager operations run under Longhorn's privileges and can create resources outside the provider namespace.

Bound volume changes require verified PV and PVC reads. Volume deletion and PV creation require a complete PV list. Claim creation checks the destination namespace and claim name. Node and disk edits and recurring job edits require `patch` on the corresponding Longhorn resources. Deletions require `delete` on the selected resource. Both use Kubernetes dry-run admission before applying preconditions for the current identity and resource version. Other writes use an allowlist of manager actions. Manager requests lack atomic Kubernetes resource-version preconditions. Avoid concurrent changes during review and execution.

### Recent tasks and recovery

Use a persistent Cluster Desk database. The server records the task before dispatch. It refuses a write when it cannot record the request. Open **Recent tasks** or **Advanced → Longhorn tasks** to follow the destination after closing a dialog. A source and destination may have different names. Confirmations expire after five minutes and a restart invalidates them.

When you review **Back up snapshot**, routine backup target polling and updates to the parent volume’s byte count can continue. Cluster Desk still checks the exact snapshot revision, volume ownership and binding, target configuration and availability. If confirmation reports a conflict, inspect the snapshot and target, then open a fresh review. Check **Recent tasks** before retrying an interrupted request.

For a replica count change, compare **Desired replicas** with **Running replicas** on the volume. The task stays pending until the volume is healthy and the active engine confirms the same set of healthy, read-write replicas. A detached volume may need to be attached to verify this. Check placement and rebuild progress before intervening. Backup target edits compare equivalent whole-second intervals, so a two-minute interval also matches 120 seconds.

The journal belongs to this installation and is scoped to the cluster, provider namespace and actor. Database imports exclude it. The journal retains roughly 100 recent records per scope plus active and recently submitted work. The server checks the current role before observing background work every 15 seconds in managed and local mode. A history refresh checks up to eight active tasks. Neither observation path resends requests.

| State | Operator response |
| --- | --- |
| Submitting | Wait for acknowledgement. An interrupted submission becomes unknown after 15 minutes. |
| Pending | Check the resource, its events and the Flux revision when present. Observation expires after 24 hours. |
| Observed | The requested provider state was seen. Mount the destination independently and check its data before cutover. |
| Replaced | The resource UID changed. Reopen the replacement and review its owner. |
| Failed or Unknown | Check Activity and the provider before issuing another request. A lost response can leave a completed operation on the server. |

For a completed backup, **Reveal backup URL** requires the protection and destructive switches, a fresh review and typed confirmation. The address is displayed only in that dialog. Only supported storage URLs with matching backup and volume names and no extra query parameters are eligible. Keep the location private.

For a restored copy, wait for restore completion and detachment. Create the PV, wait for its name, then create the claim in the destination namespace. If admission rejects the claim, retain the PV and check its binding and storage class before a fresh claim review. For standby activation, stop and fence the source first. Compare the latest known backup with the active engine and all replica restore records. Check the new claim with an independent workload. For system restore, stop consumers, detach every volume and confirm that no competing restore is active. A configuration-only system backup requires separate data backups.

### Changes through Flux

Set `storage.longhornFlux` to enable Git review with the configured Cluster Desk GitHub connection and the corresponding storage operation family. Direct Flux-owned resources require a manifest path relative to the applied Kustomization root. The server checks the inventory, UID, source generation, branch, ready conditions, applied revision and exact manifest identity during review and confirmation. Changes use an expected branch head. No Kubernetes patch is sent for these changes. The operator can inspect the commit in task history and revert it through the repository.

Supported direct declarations include node scheduling and disks, recurring job edits, settings, volume policies and backing image copy counts. Use a single YAML document with an explicit namespace and a direct chain of `kustomization.yaml` resources. The editor rejects transformations, mixed owners, protected resources, aliases and multi-document files. It preserves unknown fields and can normalize YAML formatting. Imperative operations and deletes on externally managed objects remain blocked.

For a Longhorn HelmRelease in the provider namespace set `storage.longhornFluxRelease` and `storage.longhornFluxManifest` together. With `longhorn` and `helmrelease.yaml`, the supported defaults are v1 and v2 data engines, default data locality, replica auto balance and taint toleration. Each must be present in `spec.values.defaultSettings` and match the running setting. A missing or inconsistent source blocks the edit. Other Helm values, overlays and external value references require repository review. Flux must report the reviewed commit and the desired state must be visible. If Flux skips that commit, inspect the history and applied state manually.

### Reviewing an operation

1. Select a resource or select rows on the current page. Check the source, proposed destination, placement and retention. Review exclusions in a bulk request. Each resource is reviewed separately.
2. Review the impact and values. A five-minute review binds the operator, cluster, provider namespace, action, input and checked dependencies. A changed resource requires a new review. Restarting the host invalidates existing reviews.
3. Confirm the eligible requests. Higher-risk actions require typing the target or batch count. Bulk changes are sequential and can partially succeed. An interrupted request may have reached the provider. Inspect state before retrying.
4. Check observed state and events. Acceptance alone does not establish completion. For recovery, verify a known file or application marker in the restored volume before cutover. A restored copy does not switch an existing claim. A snapshot revert overwrites subsequent changes and requires an attached maintenance volume with the frontend disabled.

For an upload, create a backing image with the upload source and its expected SHA-512 checksum. Select the pending image to upload a sector-aligned file up to 8 GiB. Check the resulting checksum and copy status. Downloads are limited to 256 MiB. Support bundles contain sensitive diagnostics. Download access is limited to the requesting operator on the same host process for 30 minutes. Longhorn removes the bundle after download. Do not include credentials in descriptions, URLs, labels or parameters.

### Rollback

Disable the Longhorn write switches and revoke proxy and mutation grants. Restore the previous signed workspace or bundled version, then roll back the host if needed. These steps do not undo workload changes, data loss, storage expansion, snapshots, backups or system restores. Check in-flight actions separately.


## Optional I/O history

Set `CLUSTERDESK_STORAGE_PROMETHEUS` to an operator-controlled Prometheus HTTP or HTTPS base URL that scrapes Longhorn metrics. The base can include a path prefix. Use a URL without user information, a query string or a fragment. Cluster Desk uses fixed I/O queries through a dedicated transport with a four-second request budget and a 384 KiB cap per upstream response. The transport follows no redirects, uses no environment proxy and forwards no browser or Kubernetes credentials.

Local sessions and unrestricted managed administrators can select **Load I/O history** on a volume detail. A volume with a current Kubernetes claim binding can show read and write throughput, IOPS and latency. The supported windows are one hour at 15-second steps, six hours at one-minute steps and 24 hours at five-minute steps. Each query matches the live `volume`, `pvc` and `pvc_namespace` labels and groups by `node`. Duplicate scrapes for the same node use the maximum observation. Window starts respect volume, claim and PV creation times. An observed zero remains visible. A missing sample leaves a gap. Disabled and unreachable Prometheus endpoints leave the Longhorn inventory and diagnostics available.

The API reports throughput in bytes per second, IOPS in operations per second and latency in nanoseconds. The UI displays latency in milliseconds and scales throughput with IEC units. [Longhorn 1.12 metrics](https://longhorn.io/docs/1.12.0/monitoring/metrics/)

## Client decision

The Longhorn v1.12.1 integration uses the request-scoped Kubernetes dynamic client for custom resource projections and preconditioned changes. It uses the official Prometheus `api/prometheus/v1` Go client from `github.com/prometheus/client_golang` v1.25.0 and sample types from `github.com/prometheus/common` v0.72.0. Inventory responses project operational fields from the upstream object schema. The adapter excludes arbitrary annotations, CR condition messages, replica network addresses, backup URLs, destination URLs and credential references. Replica matches require the current Volume UID. Backup matches use the provider label and ignore records that predate the current Volume.

In a temporary module copied from the Cluster Desk pins, importing the Longhorn v1.12.1 generated typed group and KubeVirt `kubecli` v1.9.1 selected Kubernetes API, apimachinery and client-go v0.36.3. The compile failed because those versions remove autoscaling v2beta1 and v2beta2, scheduling v1alpha1 and storagemigration v1alpha1 packages used by KubeVirt. Explicit replacements for Kubernetes API, apimachinery, client-go and apiextensions-apiserver at v0.34.3 made the import probe compile. That graph overrides Longhorn's declared Kubernetes family and falls outside its upstream pins. The dynamic client preserves the repository’s v0.34.3 family and existing KubeVirt compatibility. Revisit the generated client when both clients support the same Kubernetes dependency family. [Longhorn v1.12.1 Go module](https://github.com/longhorn/longhorn-manager/blob/v1.12.1/go.mod) · [KubeVirt v1.9.1 client module](https://github.com/kubevirt/client-go/blob/v1.9.1/go.mod)

Inventory reads are request-driven. Longhorn and Prometheus failures leave existing Kubernetes storage operations usable. The task journal persists across restarts. Review signing keys and short-lived support bundle ownership remain in memory.
