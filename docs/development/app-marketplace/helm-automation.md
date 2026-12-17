# Shared Marketplace Preview

[Implementation phases](../app-marketplace.md#automated-helm-qualification-and-shared-preview) · [Catalog source](https://github.com/zoom-jaredallen/cluster-desk-apps) · [Daily checks](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/workflows/helm-watch.yml)

## Publishing

The catalog repository checks 12 feeds daily at 02:17 UTC. Preview revision 1 contains 11 packaged applications. Homarr remains outside the package set. Plex remains pending. [Run 50024697797](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50024697797) tested Headlamp, Jellyfin and Stirling PDF on disposable native Linux AMD64 and ARM64 K3s clusters. These tests exercise controller installation, HTTP response, restart, upgrade, rollback, retention where applicable and cleanup. They do not certify every user journey or satisfy the 20-app Stable gate.

Only those three profiles can advance automatically. Changes to chart contents beyond the chart version, locked images, dependencies or rendered effects require review. The isolated assembly job repeats the comparison and matches the input hashes from both successful native jobs. The publisher uses a Preview-only Ed25519 key in the main-only GitHub environment. Rehearsals have no publication path. The initial revision exercised a repackaged fixture against the real baseline. A later eligible upstream promotion remains unobserved.

The public OCI reference is `ghcr.io/zoom-jaredallen/cluster-desk-apps:preview`. Revision 1 has manifest digest `sha256:6d345aee82de4dad2ace2520aa3115e21b93f494c7f704566073e56f872d5ac5`. Its signed layer is `sha256:36bec1e525a74cce0eb7d3ac9be95d6a852ffdf2318d71b1daedf196c7337d5e`. No cluster credentials, namespace grants, signing seeds or private icon assets travel with it.

## Host behavior

Cluster Desk checks GHCR anonymously at startup and every six hours. Discover issues no background registry requests. Set `marketplace.preview=false` or `CLUSTERDESK_PREVIEW=off` for disconnected or mounted-only use. Persistent chart installations retain the last verified signed snapshot in `/var/lib/clusterdesk/preview.json`. Without storage the cache and revision floor last for the process lifetime. A fresh host requires access to GHCR or an existing local mirror. An unavailable registry cannot revoke a previously cached offer until the host reconnects. Disable local authorization immediately in an emergency.

The client pins the Preview key independently of local signers. It verifies the layer digest, signature, revision, signed metadata, every package, profile and embedded blob before switching. A conflicting or older revision leaves the last good snapshot intact. A matching lab entry retains its exact local grant identity and private icon. A withdrawal removes that offer. Independent repositories stay separate.

Catalog membership conveys no write permission. Existing grants require the cluster, namespace UID, approved values, release, resources, controller, signed snapshot and admission checks to match. The lab-only `marketplace.allowEquivalentCharts=true` setting can carry a valid local K3s baseline forward to an equivalent signed pilot chart for a new install. It defaults to false. The host rechecks the baseline signature, compares package scope and the original render apart from chart labels, verifies current capabilities and repeats server dry runs at review and confirmation. Kubelab admission also binds the archive digest. An unlisted digest requires an independent GitOps policy change. Seerr requires Flux and stays blocked on Pi5. No host can sign, publish, automatically upgrade or modify an installed release through this feed.

## Operations

- Run `CLUSTERDESK_TEST_PUBLIC_PREVIEW=1 go test -count=1 ./internal/catalog -run TestPreviewPublic -v` to exercise the public path. Inspect the host logs for the verified revision or a refresh failure. Compare the deployed image, mounted ConfigMaps and live app reviews independently.
- To withdraw an offer, change its state to `withdrawn` in the catalog decision file, review and merge, then dispatch the normal workflow. Retain the original pins. Never move a revision tag back or delete the cache to bypass a replay check.
- Suspend the workflow if evidence or publisher integrity is in doubt. For a key compromise, disable the subscription, revoke affected grants, rotate the environment secret and ship the reviewed replacement public key before resuming. For ordinary recovery publish corrected content at a higher revision.
- The former Mac polling agent and private publisher are retired after the lab cutover. Keep existing signed mounts for local policy and RC67 recovery. The old scripts remain for historical recovery only. Do not run two publishers.
