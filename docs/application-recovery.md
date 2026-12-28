# Recover a Marketplace application

For a directly managed Deployment, use [Workloads → Recovery](resilience-and-infrastructure.md#rehearse-a-recovery). Marketplace releases use the process below.

Use **Marketplace → Applications → select release → Backups** for Cluster Desk installations of NGINX, Pi-hole and Home Assistant. This feature is separate from [Cluster Desk's own database backups](s3-backups.md). It creates Jobs on demand and a CronJob only when scheduled.

## Connect storage

Choose a dedicated HTTPS S3 or MinIO bucket prefix outside the source cluster. Use a separate repository for each trust boundary. Administrators with access to this repository can recover **every** application in it. Allow the worker to list the bucket and read, write and remove objects under the prefix, including restic locks. Preserve the repository password independently. Losing it makes recovery impossible.

Provision a Secret in the application namespace through your secret manager. Replace all placeholders privately. Never commit credentials or paste them into the application.

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: desk-repo-default
  labels:
    clusterdesk.local/backup-repository: "true"
type: Opaque
stringData:
  RESTIC_REPOSITORY: s3:https://storage.example.org:9000/backups/apps
  RESTIC_PASSWORD: REPLACE_WITH_INDEPENDENT_RANDOM_PASSWORD
  AWS_ACCESS_KEY_ID: REPLACE_WITH_ACCESS_KEY
  AWS_SECRET_ACCESS_KEY: REPLACE_WITH_SECRET_KEY
  # Optional ca.crt holds the PEM certificate chain for private storage.
```

Use a name beginning with `desk-repo-`. Cluster Desk checks Secret metadata. The digest-pinned restic 0.20.0 worker mounts the Secret read-only and runs without a service account token. The namespace must admit this filesystem worker, including DAC_OVERRIDE, CHOWN and FOWNER. Permit access to the registry and storage endpoint. Only use trusted repository writers.

1. Choose **Initialize repository** only for a new, empty destination. Review and confirm. Wait for completion. For existing repositories, choose **Browse snapshots**.
2. Choose **Back up now** and wait for **Verified**. The worker captures chart, version, size and release name plus files from one bound filesystem claim where applicable. NGINX saves settings only. Secret references and public routes are omitted. Application files can still contain credentials.
3. Choose **Schedule backups** for every six hours, daily at 02:00 UTC or Sunday at 02:00 UTC. Stop the schedule before changing the release or its storage. Recreate it afterward. Stopping removes its Jobs and leaves repository data intact.

## Restore elsewhere

In the destination cluster and namespace, configure the same repository and password. Check chart availability, permissions and capacity. Choose **Applications → Recover application → Browse snapshots**. The scan returns the latest twelve matching snapshots. Check the source name, time, version and snapshot ID. Repository scans can include snapshots whose original verification failed.

Choose **Restore** and specify an unused claim name and storage class for stateful apps. The worker checks the saved profile and verifies restored files in a new ReadWriteOnce filesystem claim. After **Verified**, choose **Configure recovered app**, supply a fresh name and any required Secret, and review the private installation. Check health, application data and authentication before reconnecting traffic. Avoid concurrent external automation from restored applications.

## Operating limits

- A live file copy can include inconsistent database state. Pause writes or use application-native exports first. Verification tests a restore and file integrity. Test the running application separately.
- The read-only source mount must be schedulable alongside the application. Reserve temporary node space for a full test restore plus working space. Jobs have a two-hour deadline, one CPU and 384 MiB memory limit. Large datasets can exceed those limits.
- Recent Job receipts expire after 24 hours or earlier if history is cleaned up. Inspect failed Jobs and volume events. Check credentials, TLS, available capacity and mount constraints. Failed restore claims stay in place for inspection. Retry with a fresh claim.
- No automatic repository pruning occurs. Schedule external restic maintenance and monitor capacity. Avoid overlapping maintenance with backups. For older snapshots or recovery without Cluster Desk, use restic snapshots with tag `clusterdesk-v1` and restore the exact ID to an empty staging directory with verification. Inspect `plan/release` and `data/` before rebuilding.
- Before downgrading Cluster Desk, stop schedules and wait for active Jobs. Preserve the repository, password and restored claims.
