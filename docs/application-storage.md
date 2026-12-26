# Application storage and recovery

RC20 adds **Settings** to local and managed sessions. Kubernetes, KubeVirt, CDI, Helm and Flux continue to own cluster resources. Replacing the application database cannot change a VM definition, rotate a certificate or restore a guest disk.

## Choose storage

The release keeps one writer. Existing managed installations with `managed.activityClaim` automatically reuse that claim and import its Activity file. A new installation without a claim uses memory, so a restart loses application records. Enable a retained claim for persistent operation. Use a filesystem volume with local file locking and reliable sync. A Longhorn RWO block volume mounted as a filesystem works with this design. Never open the same database from multiple replicas or a shared network filesystem.

```yaml
persistence:
  enabled: true
  storageClass: longhorn
  size: 1Gi
database:
  driver: bbolt
  path: /var/lib/clusterdesk/cluster-desk.db
activity:
  retentionDays: 90
tasks:
  retentionDays: 30
backup:
  existingSecret: cluster-desk-recovery
  enabled: true
  schedule: "0 2 * * *"
  retentionDays: 7
```

Use `persistence.existingClaim` to attach an existing volume. The chart sets Recreate and runs as UID/GID 65532. A chart-created claim has the Helm keep annotation. Reattach it by name after uninstall. Allow time for the old pod to release the volume. Storage replication does not make application sessions highly available.

For a loopback process set `CLUSTERDESK_DATABASE` to a private file in an existing writable directory. Set `CLUSTERDESK_ACTIVITY_FILE` to import previous JSON records and `CLUSTERDESK_BACKUP_KEY_FILE` to the key file. A standalone legacy Activity file without a database keeps its earlier JSON behaviour. The rest of that installation is temporary.

## Provision the recovery key

Create 32 random bytes and encode them as one line of base64 text. Save that text in your password manager or another independent recovery store. Supply it as the **contents** of the Secret item named `key`. Kubernetes applies its usual additional base64 encoding to Secret `data`. Use the established encrypted GitOps Secret workflow. Never commit the cleartext key, include it in Helm values or put it in a browser form.

For a standalone installation with an existing protected key file, use the following command.

```sh
kubectl -n cluster-desk create secret generic cluster-desk-recovery \
  --from-file=key=/secure/path/cluster-desk-recovery.key
```

Set `backup.existingSecret` to mount only that item. The app needs no Kubernetes permission to list Secrets for backups. Archives use authenticated AES-256-GCM encryption with a fresh random nonce. The database itself relies on volume access controls and storage encryption. A rotated key cannot open earlier downloads. Keep previous keys with their recovery instructions. Test rotation and restore in isolation.

## Use Settings

- **Preferences** stores VM display options, saved views, console defaults and favourite links by authenticated identity. The star pins the current page. The first six favourites appear in navigation. Import earlier browser settings explicitly on a trusted device. A conflicting save requires a reload. Changes to console defaults apply to new sessions.
- **Task history** shows your retained background VM power requests. Search by guest, namespace or task ID. Check Events and Activity before acting on an unknown outcome.
- **Storage** shows database size, schema and record counts. Run the integrity check before a planned upgrade. It checks bbolt page consistency and can briefly delay writes. It cannot verify the health of guest storage.
- **Backup & restore** creates, downloads and reviews encrypted application archives. Keep independent copies off the application volume. The local archive list shares the database's failure domain.

Storage administration requires writes plus a local operator or a managed administrator with cluster-wide scope. A namespace administrator cannot export other users' profiles. Managed identities come from the pinned ingress. Users who share an ingress login also share its profile. Caller-token and proxy-viewer sessions retain their existing browser experience. Cluster Desk never saves caller credentials to execute later.

## Task safety

The browser posts one reviewed batch with up to 50 eligible targets. Wait for the queue acknowledgement before closing the page. A repeated batch ID with identical intent returns retained results. A conflicting intent is rejected. Up to five different guests run concurrently. Each worker checks the configured role, namespace, live Kubernetes authorization, VM UID and current instance before dispatch. Restart, pause and resume also require the reviewed resource versions. KubeVirt power subresources accept names and cannot atomically enforce all these preconditions. Avoid replacing a guest during a power operation.

Queued work expires after five minutes. An interrupted **Sending** request becomes **Unknown** and is never automatically resubmitted. A **Requested** record resumes observation after restart. **Observed** restart requires a different ready instance under the original VM. Stop requires a stopped VM with no instance. Observation times out after five minutes. The worker supports local and managed identities only. Other operations such as uploads and restores retain their existing execution behaviour.

New submissions are limited to 50 unfinished operations including observations. A full queue returns HTTP 429. Older larger queues drain normally. Ten waves of five 25-second steps budget 250 seconds against the five-minute review window. The worker checks expiry again after preflight. The tray reserves space for your authorized unfinished tasks and fills the remaining slots with recent history, up to 100 rows in total. Hiding finished items affects this view only. History cleanup runs hourly, retaining up to 4,000 terminal tasks and 10,000 Activity records within the configured age limits. The queue refuses further submissions at 5,000 total records until space is available. Export logs separately for longer audit retention.

## Backup and restore

Helm supplies initial retention and scheduling defaults when the database is created. **Settings** owns later edits. Mounting a key after installation enables the controls. Enable the schedule in Settings on an existing installation. Use a five-field UTC cron expression with a single minute, at most hourly. The running process creates the archives on the same volume as the database. For RC21 and later, configure [automatic S3 or MinIO copies and test restores](s3-backups.md). Otherwise arrange a separate off-volume copy for disaster recovery. Check the last successful backup and the failure warning after an interruption. Automatic retention deletes expired local archives, including manual and safety copies. From RC92, while scheduling is enabled the newest local archive that passes validation with the mounted key is retained even if expired. If none validate, local archive cleanup stops. Check the key, free space and backup status before removing anything.

A missed backup stays due while its schedule is active. The server retries after five minutes or when it restarts. In RC93, changing retention keeps the same due time and archive name. If the archive reached disk before an interruption, the server validates and acknowledges that file before advancing. A damaged file or key change can require operator recovery. Preserve the file and its original key.

Disabling the schedule, changing its cron expression or restoring a configuration cancels the previous retry. Check the last successful backup before making these changes. Let pending retries complete before downgrading to a version that uses the settings revision alone to identify archives.

RC92 rebuilds the local application journal index from authoritative records during startup. Allow time and free space for large histories. Restoring an archive adds audit entries without transferring standalone installation work. Existing databases migrate their most recent standalone installation event on first open. Before downgrading or switching versions, finish or investigate outstanding installations. Older versions infer pending work from history.

RC93 marks imported installer events and checks for changes written by older versions when reopening a database. It observes interrupted work without resubmitting the install. Earlier archives merged by older writers can leave events without an origin marker. An unresolved event can therefore require manual review. Compare Activity with the live release and its resources before retrying. Avoid restoring archives on older versions during a rollback.

1. Open **Backup & restore** and choose **Create backup**. Download the verified archive. Store the matching key separately.
2. In a separate installation, mount the same key and a fresh claim. Use the same identity mode and usernames. Keep cluster mutation permissions isolated.
3. Choose **Restore** and select the encrypted file. The server authenticates it and validates the logical records. Review the timestamp, counts, retention and schedule. Confirm `RESTORE` within five minutes. A change to the archive, actor or current profile/settings revisions invalidates the review.
4. The server creates a safety archive first. One transaction replaces matching profiles and policy, preserves unrelated profiles and merges missing Activity and task records. Imported unfinished tasks become Unknown. Existing queued work continues. Wait for a quiet queue before recovery. Reload other open browsers.
5. Verify favourites, Activity request IDs, task states, storage integrity and the next backup. The maximum encrypted archive is 12 MiB. If a backup fails, preserve the volume, export required audit evidence and review retention and free space. Logical deletion permits page reuse but does not necessarily shrink the file.

Treat archives and restore workspaces as sensitive identity data. Encrypted archives include built-in accounts, password hashes, identities, roles and bindings. Restoring accounts replaces current accounts and can reinstate older grants. Archives without accounts preserve the current accounts. Every restore signs everyone out. Review account access before resuming service. Archives exclude setup tokens, live sessions, Kubernetes manifests, guest disks, process logs, monitoring samples and the recovery key. Restrict downloads, keep the key separately and protect the live volume and snapshots.

## Upgrade and rollback

Before upgrading, drain active work, stop the writer through its deployment owner and take a recoverable copy of the volume. Record the image, chart, role bindings, volume identity and recent Activity request IDs. Resume through the deployment owner. First startup imports `activity.json` once in a transaction and preserves the source file. A malformed file or unsupported database schema blocks startup. Preserve both files before investigating. Check readiness, old request IDs and a new entry after restart.

For rollback, stop RC20, preserve its database and archives, and restore the previous chart, image, configuration and claim through GitOps. RC19 reads the original JSON file and cannot see new database records. Export newer Activity separately. Reinstalling RC20 with the same database skips the completed import, including changes made to the legacy file during rollback. Reconcile those audit records externally. For physical recovery, restore a quiesced volume copy into an isolated claim and test before promotion. Do not copy a live mmap file or edit database pages.
