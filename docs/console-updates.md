# Update Cluster Desk

RC80 adds an opt-in console update pilot. **Settings → Cluster Desk updates** is available to write-enabled installation administrators. If discovery is disabled, the console makes no release checks. Existing installations keep their deployment method. Enabling the pilot requires a one-time change by the installation owner.

This feature does not upgrade Marketplace applications, Kubernetes or the updater itself.

## Review a release

The sidebar shows **Update** beside Settings. Open **Cluster Desk updates** and select **Review update**. Check the installed and target versions, channel and release notes. A seven-day reminder is local to the current profile and browser. A different version gets its own reminder.

- **Direct Helm** shows the release namespace and revision. Close active terminal sessions. Select **Upgrade to …** once. Installation waits for an encrypted backup and stops if the release has changed. Expect a brief disconnect and possibly a fresh sign-in. Return to Settings to check the result.
- **Flux** shows the chart commit and multi-architecture image digest together. If proposal creation is enabled, review the repository and base revision before selecting **Create draft pull request**. Inspect the two-file diff, CI results and branch rules. Merge separately. Confirm the Flux source and HelmRelease are ready, then check the running version in Settings. A draft alone changes no running workload.
- **K3s HelmChart, other controllers and custom installations** follow the original deployment method. Never give two reconcilers ownership of one release.
- **Unknown builds** require explicit alignment with a verified chart and image. A newer private image over an older chart can otherwise look like an upgrade candidate. Keep that installation on its existing manual path.

## Configure discovery

Use an operator-controlled HTTPS origin with direct responses. Redirects, inline credentials and query strings are refused. Configure the [console chart](../deploy/chart/values.yaml) alongside the verified image repository and digest. Replace the sample settings before use.

```yaml
consoleUpdates:
  url: https://updates.example.org/preview.json
  publicKey: "<base64 Ed25519 public key>"
  channel: preview
  owner: external
  enrolled: false
  draftPR: false
```

Choose stable for GA releases. Preview allows RC versions. Discovery checks at startup after a short delay and daily thereafter. Failed checks retry after 30 minutes. Manual checks share a five-minute cooldown. If the last check is stale, verify network access, clock, channel and key. Expired metadata cannot authorize an update.

Set the owner to helm, flux, k3s or external. For Flux, draftPR requires the existing gitIntegration configuration and permission to create a branch, commit and open a pull request. Support is limited to plain gitrepository.yaml and helmrelease.yaml files under the configured directory, with the same release name and namespace and the official Cluster Desk source and image. The two pins must match the signed current version. The draft branch starts from the reviewed base SHA. A partial failure can leave a branch. Inspect GitHub before retrying.

## Direct Helm pilot

Use a dedicated disposable namespace for qualification. Do not enable on a shared namespace, a quickstart cluster-admin binding, a GitOps release, a K3s HelmChart resource, a privately overridden image or a chart with extra resources. Use a managed, writable release with one replica, a retained claim, a configured recovery key, standard readiness, a verified image digest and an encrypted backup tested outside the cluster. See [storage and recovery](application-storage.md).

Review [the independent worker permissions](../deploy/updater/templates/worker.yaml) first. Helm uses namespace Secret history. The worker needs access to Secrets in this namespace and permission to patch the named deployment, which can act as the console service account. Require isolation and admission controls appropriate to that authority. Never reuse the worker identity for the console. The only cluster-scoped lookup in the worker role is the named namespace.

1. Build the [worker image](../integrations/updater/Dockerfile) with the repository root as context. Verify both target platforms and pin the image by digest. Keep the independent updater outside the console Helm release.
2. Render [deploy/updater](../deploy/updater/values.yaml) under a distinct Helm release name in the same namespace. Set enabled, the console release name, the namespace UID, the pinned worker image, the console image repository, url, channel and publicKey. Check the two named ConfigMaps and RoleBindings. The worker has no Service or public endpoint.
3. Enroll the console through the original Helm release with the same trusted channel, owner helm and enrolled true. Keep unrelated values. Check the worker status before approving a release. Only the chart label, pinned image and its digest environment value may change during automated upgrade. A new setting, permission, hook, storage or service change requires separate review.
4. The first supported update needs **two** signed releases, including the enrolled source. A change from an earlier console that lacks this protocol requires manual enrollment. An RC80 build alone cannot test a real forward upgrade.

## Publish a test channel

The RC80 branch provides an offline signer. No signing key or production endpoint ships with the build. Start from the [verified release evidence](development/release.md). Check the exact chart archive, source commit, image index and both platform manifests. Use an independent signing key kept off-cluster. The input is one JSON object with these fields.

| Field | Meaning |
| --- | --- |
| Channel, Revision, Expires | stable or preview, increasing positive integer, RFC 3339 UTC expiry |
| Releases | Array containing the current release and supported targets |
| Version, From | SemVer without a v prefix, array of explicitly supported predecessor versions |
| Commit, Index, ARM64, AMD64, Chart | Full source SHA and four sha256-prefixed digests for the index, platform images and chart archive |
| MinimumKubernetes, Protocol | Minimum Kubernetes SemVer and updater protocol integer 1 |
| Rollback, Withdrawn | Booleans. Require tested backward compatibility before enabling rollback |
| Summary | Optional plain text release summary, at most 512 bytes |

### Prepare the signing identity once

Use a separate protected directory for each trust domain. Keep the seed on the signing machine, outside the repository, distribution directory, Kubernetes and CI. Back it up through the operator’s secret store. Give the verifier the public key through a separate authenticated path. A new identity requires a separate trust change on both the worker and the console.

```sh
set -eu
umask 077
keys="$HOME/.local/share/cluster-desk/console-preview"
mkdir -p "$(dirname "$keys")"
mkdir -m 700 "$keys"
go run ./cmd/console-feed init "$keys/seed" > "$keys/preview.pub"
```

The command creates a new private file exclusively with mode 0600. Its only standard output is the base64 public key. Use the same identity for subsequent revisions. Keep Preview and Stable keys separate.

### Stage and verify a revision

Use the reviewed input above. Check the build and both platform manifests against the registry independently. Stage the exact archives named `cluster-desk-<Version>.tgz`, including all supported predecessors. Keep old archives available. On the verifier, set `floor` to the next expected revision and use the independently provisioned public key. The following local example uses the first revision.

```sh
set -eu
umask 077
keys="$HOME/.local/share/cluster-desk/console-preview"
floor=1
go run ./cmd/console-feed "$keys/seed" < reviewed.json > candidate.json
go run ./cmd/console-feed verify "$keys/preview.pub" preview "$floor" stage < candidate.json
```

Verification checks the signature, channel, expiry, minimum revision, metadata and the compressed bytes of each active chart. An accepted minimum is inclusive. Confirm the displayed revision matches the intended revision. Upload archives before replacing the signed envelope atomically at the configured HTTPS URL. Serve only the envelope and chart files. Record the published revision and envelope digest, then advance the minimum for the next change. Withdraw a failed release by signing a higher revision. Keep the running version listed. A withdrawal never initiates a downgrade.

The [native qualification record](development/rc80/qualification.md) uses a disposable Preview origin and its own trust root. Registry publication, production key custody and approval for a public channel remain separate.

## Recovery

Inspect the original installation context and these read-only commands with the actual release and namespace. Use the approved configuration from the review.

```sh
kubectl -n "$NS" get configmap "$RELEASE-updates-status" -o yaml
kubectl -n "$NS" get deployment "$RELEASE" "$RELEASE-updates"
helm history "$RELEASE" -n "$NS"
```

A blocked preflight makes no Helm change. A failed compatible rollout allows one rollback. Recovery required means the worker cannot prove a safe action. Preserve the status, revision history, backup and recovery key. Check ownership, image pulls, the retained claim and migration state. Follow [the recovery runbook](development/release.md#4-recover). Never clear the operation record to retry an uncertain write. Never delete the PVC or automatically restore data. The request and status ConfigMaps retain the most recent operation and survive removal of the worker release.

If the updater stops during a Helm write, the ingress can return 503 while the replacement worker checks the release. Use the commands above from a separate administrative session. Wait for the worker to finish checking. If it reports **Manual recovery required**, identify the last verified revision, confirm that the failed version has been withdrawn and verify data compatibility before an operator rollback. A successful manual rollback restores service but leaves the update record in recovery. Confirm readiness, authenticated access, the image digest and backup readability. Keep automated execution blocked pending operator review. See the [interruption trial](development/rc80/qualification.md#interrupt-a-real-write).

Turn off enrollment through the original deployment method only after the operation has stopped. Remove the independent worker and its grants separately. Clear the console feed URL to disable discovery.
