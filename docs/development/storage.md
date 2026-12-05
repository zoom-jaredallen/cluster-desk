# Storage management · RC12

Trace a claim through its bound volume, class, consumers, attachments, snapshots and optional Longhorn replicas. Let an administrator create and grow capacity, manage classes, protect data and restore into a new claim. Retain the existing KubeVirt Disks and guest recovery workflows. Stock K3s must remain useful without optional controllers. No new controller, resident inventory or automatic installation.

## Shared contract and implementation order

Use feature gates shared with Workloads or Disks. Exclude proxy-viewer. All writes are administrator-only in managed mode. Check the selected namespace server-side. Cluster writes require unrestricted administration and an explicit installation opt-in. Keep ordinary caller-token requests subject to Kubernetes authorization. Provider metrics use a separately configured trusted endpoint and require local or unrestricted managed administration. No arbitrary query, URL, credential, Secret or provider credential references in public responses. Use bounded pages, lazy details and cancellation. Keep public OpenAPI additive. MCP expansion is separate.

1. Storage owns PVC, PV and class directories, trace, capacity totals and reviewed administration. Use GET /api/v1/storage/... and /api/v1/namespaces/{ns}/storage/... for scoped details and writes. Use typed core and storage clients. Show requested, provisioned and available capacity distinctly. A binding needs matching claim identity. Show pending causes and competing consumers. Preserve provider fields and external ownership. Require a named class. Protect in-use and externally managed resources. Avoid arbitrary PV specifications, default class switches and destructive bulk operations.
2. Recovery owns a CSI v1 snapshot directory, class capabilities and reviewed creation, backup, fresh-claim restore and removal. Use the official external-snapshotter client. Bind class, driver, source and destination identities. Explain consistency, retention and asynchronous readiness. Never overwrite a claim. Treat local-path as unsupported for CSI recovery. Distinguish Longhorn backup and local snapshot class semantics, including the driver's default.
3. Provider owns an optional Longhorn directory and detail, capacity, health, placement, replica and backup diagnostics and live I/O history. Verify the official generated client against pinned dependencies. Use the supported CR API via request-scoped client-go when incompatible. Read only. Restrict metrics to fixed queries and authorized volume identities. Report missing samples separately from zero.
4. Lead owns shell, shared authorization, release and dependency register, merged OpenAPI, browser checks, Helm and Flux. Each feature owns a separate worktree and additive paths and schemas, regenerated locally then merged by the lead. Use desk_feature and desk_ui instructions for each vertical task, followed by independent desk_reviewer review. Generic agent equivalents use the configured models.

## Navigation

Use the existing shared table, accessible review drawers and full-page details with breadcrumbs. Keep the global namespace query when linking. The Storage section has Storage, Snapshots and Longhorn pages. Use #/storage?scope=NS&claim=NAME, #/storage?volume=PV, #/storage?class=NAME, #/snapshots?scope=NS&snapshot=NAME, #/snapshots?scope=NS&create=1&claim=NAME and #/longhorn?volume=HANDLE. Respect browser history, filters, long identifiers and phone width. Avoid polling hidden screens or loading provider details for every claim.

## Qualification

Start with negative tests for denial, stale review, missing APIs, cross-namespace references and retained resources. Use Kubernetes dry run, actor-bound short reviews and explicit confirmation. Recheck live dependencies immediately before writes and use UID and revision preconditions. Audit review separately from apply. Keep controller messages and sensitive configuration out of logs and responses. Independent writers can race separate API calls. RBAC and admission remain authoritative.

Run the combined suite and inspect desktop and phone workflows. Use uniquely labelled, disposable lab objects and synthetic bytes only. Verify binding, expansion where supported, local-path fallback, CSI snapshot and backup restore checksums, placement, missing metrics, cleanup and original workload identities. Prefer disposable Delete-policy classes for trials so retained data is intentional. Compare with RC11's 168425 bytes of compressed initial JavaScript and 9 MiB idle spot sample. Target less than 10% initial JS growth, zero provider reads on unrelated screens and no new background service. Record unloaded and active measurements separately. Verify both native artifacts before promotion. Downgrade through Git. Persisted classes, claims, snapshots, backups and capacity changes survive a console rollback.

## Reproduce the mixed lab trial

Use a disposable, authorized mixed K3s lab. This test writes a synthetic 4 MiB file, sends it to the configured backup target and creates real cluster resources. It needs an ARM64 node with expandable Longhorn storage, an AMD64 node with local-path, working CSI snapshot and backup classes with Delete retention, a working backup target and enough room for two restores. Verify the target context and classes before starting. Keep the work directory private and run stages sequentially.

Run a reviewed Cluster Desk binary on loopback port 18812 against that same cluster. Enable writes and cluster storage administration. Use a kubeconfig restricted to the deployed service account or a local kubectl wrapper that impersonates it. Keep the separate fixture kubeconfig available to the script for namespace creation, workload checks and cleanup. Point the app at trusted Prometheus for the optional metrics assertion. Never expose the local write listener to other users.

```sh
set -eu
work=$(mktemp -d)/storage
for stage in setup classes source grow local retain snapshot restore_snapshot backup restore_backup trace withdraw cleanup
do
  python3 -B scripts/e2e/storage_management.py "$stage" --kubeconfig "$KUBECONFIG" --work "$work" --metrics
done
```

Use `--snap` and `--backup` to select equivalent Longhorn classes. Omit `--metrics` if unavailable and record the gap. The retention test switches only its disposable local PV back to Delete through the fixture identity after confirming Retain. Growth can remount the test writer if kubelet requests a filesystem resize. Both restores mount read-only and must match the source SHA-256. An accepted request, a Bound claim and readable bytes are separate checks.

On interruption, inspect the saved trial identities and live state before resuming. A timed-out write may have succeeded. Remove only matching disposable objects. Unmount readers, wait for detach, withdraw restored claims, snapshots and backup, then remove the source. Check PV, CSI content, Longhorn backup and volume cleanup, including the temporary class. Check the namespace for unrelated objects before removal. Never force finalizers. Keep only redacted evidence.

Longhorn can leave an empty BackupVolume after its last backup disappears. The trial script leaves this provider cleanup to the fixture administrator. Compare the exact source PV in the private trial record with the BackupVolume source, verify that the volume is gone, no backups refer to it, the last backup name is empty and stored bytes are zero. Only then remove that disposable record with UID and revision preconditions. The [Longhorn controller](https://github.com/longhorn/longhorn-manager/blob/v1.12.1/controller/backup_volume_controller.go) can also remove data at the remote target. Leave ambiguous or shared records in place.
