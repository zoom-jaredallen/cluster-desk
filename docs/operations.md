# Operating Cluster Desk

One replica serves both guest architectures. Sessions and console tickets are process-local. A second replica can route a request away from the process that issued its ticket. Use one replica and schedule interruptions for upgrades and recovery. The optional application claim uses Recreate to keep one writer. See [application storage](application-storage.md) for the RC20 migration, backup key, retention and rollback procedure. Guest workloads continue independently of the web application.

## Verify the release before promotion

Use a trusted repository, tag and full source commit supplied by the release review. On a connected workstation with Python 3.9+, GitHub CLI, Helm 3 and Docker Buildx, place the two offline archives, chart and pinned values in one directory. The tagged workflow provides the Actions artifacts `offline-distributions` and `helm-distribution`. The tagged workflow also saves a successful verification report as `release-verification`. A failed final verification leaves the image and build artifacts staged. Check the entire workflow result before promotion. Attach the same four verified files when publishing the release.

```sh
set -eu
repo=zoom-jaredallen/cluster-desk
: "${TAG:?Set the reviewed v-prefixed tag}" "${COMMIT:?Set its reviewed full Git SHA}"
dir=$(mktemp -d)
gh release download "$TAG" --repo "$repo" --dir "$dir" \
  --pattern 'offline-*.tar.gz' --pattern 'cluster-desk-*.tgz' --pattern 'cluster-desk-values.yaml'
python3 scripts/verify_release.py --repo "$repo" --tag "$TAG" --commit "$COMMIT" \
  --directory "$dir" > "$dir/verification.json"
cat "$dir/verification.json"
```

The command checks GitHub provenance on each file before parsing its contents. It verifies the chart version, the rendered GHCR digest, provenance of that immutable index and the two Linux platform descriptors. It checks offline placement, source tags and packaged inventory files. Retain the resulting digests, both native CI results and the qualification record. If verification fails, resolve the mismatch before promotion. An air-gapped installation needs the separate [offline transfer procedure](offline.md).

## Upgrade or revert

1. Record the running image digest, chart commit, effective configuration, role bindings and working ingress transport. Store sensitive configuration through the existing secret manager. Keep the previous artifacts and a history backup.
2. Complete active uploads, close consoles and advise users of the interruption. A termination signal stops new requests and cancels long-lived reads and consoles. Ordinary in-flight HTTP operations have up to 20 seconds to finish within the chart's 30-second termination grace period. Inspect Kubernetes state before repeating an interrupted request.
3. Update the image and chart pins together. When Flux reconciles a chart source separately from the image values, stage `legacyReadinessProbe: true` in the HelmRelease before changing the chart source if the old image lacks /readyz. The new chart will temporarily probe /healthz. Remove this override with the new image pin. Another option is to suspend the release while preparing both pins and resume only once the compatible chart artifact is available.
4. Check the release, rollout, pod conditions and both probes. Verify authenticated inventory, expected role and namespace scope, live updates and Activity. Check that anonymous inventory is rejected. For enabled write workflows, exercise disposable guests and storage under the intended identity. Verify actual guest and disk state after requests return.
5. On a regression, restore the previous compatible chart, image, values, authentication transport and RBAC in Git. For standalone Helm, inspect `helm history` and roll back to the reviewed revision with `helm rollback RELEASE REVISION -n NAMESPACE --wait`. Restore external grants and ingress separately. Recheck scope, probe health and application behavior. A Helm rollback does not reverse guest or storage changes.

## Interpret probes

| Signal | Meaning and response |
| --- | --- |
| GET /healthz | HTTP is serving. Startup allows about a minute. Liveness checks every 30 seconds. Check listener TLS, pod events and restarts on failure. |
| GET /readyz | Returns 200 or generic 503. Two consecutive failed probes ten seconds apart remove the endpoint from service. Check the items below. |
| Both green, requests fail | Check ingress routing, client certificate rotation, Kubernetes availability, controller health and the permissions required by the operation. |

Readiness checks locally projected prerequisites. For TLS it loads the serving pair and checks leaf dates. Proxy profiles need a readable nonempty workload identity projection. Managed mode also checks the pinned ingress certificate and validity dates. During rotation, allow both ingress and backend projections to converge. The probes do not authenticate to Kubernetes, check authorization, validate DNS names or establish guest readiness. An API outage alone does not trigger a liveness restart.

With persistent history, readiness checks file availability and periodically checks directory writes, at most once a minute when healthy. A failed history save is logged. The next readiness check retries the pending write from memory. Check volume attachment, space and permissions for UID/GID 65532. A malformed history file prevents startup. Preserve it before attempting recovery. Treat requests accepted during a storage interruption as potentially missing from the persisted history.

Keep both unauthenticated probe paths private to the backend network. Apply normal browser ingress authentication to all routes. The lightweight probe responses omit implementation details and credentials.

## Back up and rehearse recovery

- Keep the GitOps source and the independent means of recovering encrypted configuration. Track certificate issuers and recovery dependencies. Keep backups outside the cluster's failure domain.
- Back up VM definitions, attached data, application data inside guests and required cluster resources through the storage and workload backup system. Verify that each intended disk was included. Cluster Desk history and CSI snapshots on the same backend are insufficient for disaster recovery.
- If history matters, quiesce writes and disconnect streams. Take a storage snapshot or backup of the existing activity claim while the writer is stopped through the deployment owner. Prevent automatic reconciliation from restarting it during the backup. Keep the claim's retention policy and single-writer constraint in mind. The legacy JSON file holds only the latest 500 records. The RC20 database uses configurable retention and a separate count limit. Export logs separately for durable attribution.
- Restore to an isolated namespace or cluster first. Restore the identity configuration through its normal provisioning path. Restore history into a separate claim with the same file layout and permissions, point the test release at it and compare expected request IDs. Keep writes off until access scope is verified. A memory-only installation starts with empty history.
- Restore a disposable copy of a guest on a compatible node with isolated networking. Check historical file contents against a known checksum, boot and console access. Record recovery duration, missing data and any manual actions. Set recovery objectives for the installation and repeat after storage, controller or architecture changes.

## Stable release decisions

Record the actual Kubernetes, KubeVirt, CDI, ingress, CSI, kernel and hardware versions tested. Include native boot and restart repetitions, storage restore readback, upload size and interruption behavior, console reconnection, namespace permissions, resource use under sustained load, certificate renewal, history recovery and rollback. Mark unsupported combinations and unresolved failures explicitly. Passing CI and signed artifacts alone cannot establish host reliability or a deployment's recovery objectives.

## Repeat the managed recovery rehearsal

Use a dedicated test namespace with no concurrent writers. Verify the release first. Supply the matching evaluation chart and digest-pinned values, a CSI filesystem class and a matching snapshot class with Delete policies. The workstation needs Python, OpenSSL, Helm and kubectl. The test identity must be able to manage this temporary release, its TLS fixtures, claims and snapshot, scale its Deployment and forward a local port.

```sh
python3 -B scripts/e2e/operations.py \
  --kubeconfig "$TEST_KUBECONFIG" --namespace "$TEST_NAMESPACE" \
  --chart "$CHART" --values "$PINNED_VALUES" \
  --storage-class "$TEST_STORAGE_CLASS" --snapshot-class "$TEST_SNAPSHOT_CLASS"
```

The release has one viewer, no management grants and no public route. The runner generates short-lived certificates and acts as the ingress over loopback. It checks both projections, rejection of the retired client and continued service. The simulated ingress private key stays on the workstation. This checks the application side of rotation. Test the actual ingress controller and certificate issuer separately.

Denied writes to a nonexistent test guest provide identifiable activity records. The runner stops the writer before the snapshot, restarts it, adds a second record, then switches to a separate restored claim. It checks the original request ID, absence of the later ID and a new write. This exercises point-in-time recovery on one storage backend. Keep independent backups.

Cleanup removes the named test release and requests UID-guarded deletion of its standalone fixtures. Allow CSI finalizers to finish. After an interruption compare the printed identities with the actual objects before cleaning up. Never delete the whole namespace as a shortcut.
