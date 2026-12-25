# Off-cluster application backups

RC21 can copy encrypted Cluster Desk archives to Amazon S3 or an S3-compatible service such as MinIO. Put the destination outside the cluster and its storage failure domain. A MinIO pod on the same Longhorn pool shares that pool's failure risk.

Use **Settings → Backup & restore** to check the last local backup, remote inventory and most recent successful test restore separately. Only writable local sessions and cluster-wide managed administrators have access. No new Kubernetes RBAC grants are required.

## Configure the destination

1. Provision a private bucket and reserve an exclusive prefix for this installation. Give the application a dedicated identity. Keep the recovery key in an independent recovery store.
2. In the application namespace, provision the existing recovery Secret described in [application storage](application-storage.md). Separately provision a Secret for S3 containing `accessKeyId` and `secretAccessKey`. Optional files are `sessionToken` and `ca.crt` (PEM trust roots for private TLS). Use your encrypted GitOps workflow. Keep plaintext credentials out of Git, values and browser forms.
3. Apply matching RC21 chart and image versions. Use the following values as an example. Keep your existing claim settings when upgrading.

```yaml
persistence:
  enabled: true
backup:
  enabled: true
  existingSecret: cluster-desk-recovery
  schedule: "0 2 * * *"
  retentionDays: 7
  s3:
    enabled: true
    endpoint: https://minio.example.org:9000
    region: us-east-1
    bucket: private-backups
    prefix: kubelab/cluster-desk
    pathStyle: true
    existingSecret: cluster-desk-s3
    retentionDays: 30
    verifyDays: 7
```

For Amazon S3 use the regional HTTPS origin, for example `https://s3.ap-southeast-2.amazonaws.com`, the matching region and normally `pathStyle: false`. Use a dedicated hostname without embedded credentials, query or path. Redirects are refused. Allow outbound DNS and HTTPS to that endpoint if egress is restricted. Credential files are read when signing requests. Restart after changing the trust bundle. No ambient node credentials or metadata service are used.

The chart values seed local scheduling when the database is created and remote policy on first use of that destination. For an existing database, confirm **Edit schedule → Create automatic backups** is enabled. Choose **Edit remote policy** to change retention and verification later. The application copies manual, scheduled and pre-restore safety archives, including eligible files already on the claim. Turning off the local schedule still allows manual copies. Set `backup.s3.enabled: false` to stop all remote operations.

For a standalone process use `CLUSTERDESK_S3_` followed by `ENDPOINT`, `REGION`, `BUCKET`, `PREFIX`, `PATH_STYLE` and `CREDENTIALS_DIR`. Optional initial settings are `RETENTION_DAYS` and `VERIFY_DAYS`. Also set the database and recovery key paths in the [storage guide](application-storage.md). Omit the endpoint to disable remote access.

### Example bucket permissions

Replace the example bucket and prefix consistently. The application never creates buckets, changes lifecycle rules or deletes historical versions. Supply any additional permissions required by your own server-side encryption policy.

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": "s3:ListBucket",
      "Resource": "arn:aws:s3:::private-backups",
      "Condition": {"StringLike": {"s3:prefix": "kubelab/cluster-desk/desk-*"}}
    },
    {
      "Effect": "Allow",
      "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"],
      "Resource": "arn:aws:s3:::private-backups/kubelab/cluster-desk/desk-*.cdesk"
    }
  ]
}
```

## Check the first backup

1. Choose **Create backup**. The local result confirms encrypted archive creation. Check **Remote** separately for the uploaded file.
2. Choose **Verify now**. The application syncs and downloads the newest archive. It authenticates and validates the contents, merges into a temporary bbolt database, closes and reopens it, checks page integrity and compares every record. The comparison allows refreshed revisions and the required conversion of unfinished tasks to Unknown. No worker starts on the temporary database.
3. Check the successful restore timestamp and archive identifier. An earlier success can refer to an older archive. Review any current error before relying on the result. Scheduled tests cover the newest copy every 1–90 days, default seven, with up to one reconciliation interval of delay.
4. To recover after losing the claim, stop the old writer. Deploy an isolated installation with a fresh claim, the same recovery key and access to the original prefix. Use the same identity mode and usernames. Open **Remote**, download the archive, then use **Restore** to review and confirm it. Check the recovered settings and task states. Reconfigure remote retention as needed. The [restore procedure](application-storage.md#backup-and-restore) explains merge and rollback behaviour.

A successful test covers application records. Back up Kubernetes resources, guest disks and recovery keys separately. Keep space for the temporary database and the next local backup. Scratch directories named `.desk-verify-*` are removed after each check. A hard process interruption can leave one behind. Inspect and remove only abandoned verification directories while the writer is stopped.

## Retention and failure handling

- A single worker runs on startup, on new backups and on demand. It reconciles at least hourly while healthy and retries errors after five minutes. Remote outages leave local creation available. **Local retention continues during outages.** Recover connectivity before unsent files expire. Only files inside the remote retention window are eligible for upload.
- Remote retention is 1–3650 days, default 30. Both archive age and object modification age must exceed the limit. Shortening retention can remove older uploads at the next sync. The newest and last verified copies are protected. Cleanup pauses on sync or verification errors. When pruning would rely on an older verification, the worker first tests the newest copy.
- The writer records upload ETags against the destination in local database metadata. It ignores unrelated names, never overwrites an existing key and only prunes its own matching receipts. A fresh claim or a crash before saving a receipt can leave objects that require independent lifecycle management. Receipts, credentials and remote policy are excluded from portable archives. Restoring an archive cannot grant deletion authority over another installation's uploads.
- Use one writer per prefix. The client checks the current ETag and sends conditional DELETE. Compatible services that ignore this header cannot protect against simultaneous external replacements. A denied delete or an object lock can delay cleanup. Versioned buckets may retain noncurrent versions behind delete markers. Manage those with separate bucket lifecycle rules. Consider independent immutable copies for disaster recovery.
- The worker checks up to 100 pages of 1,000 objects per pass. A 3,650-day hourly schedule produces 87,600 archives before manual and safety copies. Each pass checks up to 100 eligible local files for upload and deletes at most 100 expired, owned copies. Larger backlogs continue on later passes. The browser lists the newest 100 from the last complete inventory. Retrieve older archives directly from the provider. Each encrypted file is limited to 12 MiB.
- If a listing needs more than 100 pages, the worker reports the limit and pauses verification and deletion. It continues create-only uploads of eligible local files without an existing receipt. Existing remote objects remain untouched. Check the prefix with your storage administrator and preserve recovery copies before reducing its size. A complete listing allows verification and retention to resume. A failed or malformed listing stops the pass.
- Each upload receipt is saved immediately in local database metadata. At the end of a pass the worker folds those receipts into the existing ownership journal in one transaction. After an interruption, restart the current version to finish this step before downgrading. Older versions only recognize receipts already folded into the journal. They also stop remote sync beyond ten pages.
- Keep old recovery keys when rotating. Archives require the original key. Use a fresh prefix and preserve the prior files and receipts. Resolve any local files that cannot be authenticated with the current key. Verify the new destination before retiring old material.

## Administrator API

The same application administration checks apply to direct API calls. Use the normal authenticated session and `X-ClusterDesk-Request: 1` on writes. The endpoint, prefix and credentials are deployment settings.

| Request | Result |
| --- | --- |
| `GET /api/v1/desk/settings` | The optional `remote` object contains policy, recent archives, timestamps and the latest error. |
| `PUT /api/v1/desk/remote` | Save `revision`, `retentionDays` and `verifyDays`. Reload after a stale revision or busy response. |
| `POST /api/v1/desk/remote/verify` | Queue a sync and isolated restore. HTTP 202 acknowledges the request. Poll settings for the outcome. |
| `GET /api/v1/desk/remote/{file}` | Download the encrypted bytes for an archive in the current inventory. |

Disabling remote storage or reverting the chart and image to RC20 stops remote processing. It leaves the bucket and existing local archive format intact. Keep the recovery key available.

## Qualification

Run `MINIO_BIN=/path/to/minio bash scripts/test-minio.sh` with Go, Python, OpenSSL and curl. The test starts a disposable TLS server on loopback, creates a unique bucket and removes its temporary data on exit. The normal suite exercises outage retry, authorization, corrupted archives, scheduled verification, retention, replacement protection and recovery isolation. See the [design brief](development/remote-backups.md).
