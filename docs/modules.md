# Signed resource viewers

Open **Marketplace → Installed** to inspect loaded resource viewers, the signing key fingerprint and read permissions. A viewer displays a projection of an existing Kubernetes API. Cluster Desk loads the signed JSON at startup. The Kubernetes controller continues to own its resources.

## Build your first Marketplace app

Download the [developer kit](developer-kit.md) for Linux or macOS to
preview viewers offline. The quickstart below is for source checkouts.
The SDKs support read-only resource viewers. The host supplies login,
authorization, table rendering and resource navigation.

From a Cluster Desk checkout, choose a new directory and a unique ID:

```sh
APP="$PWD/lab-sources"
go run ./cmd/deskapp new -template flux-sources -name lab-sources "$APP"
go run ./cmd/deskapp check "$APP/package/app.json"
go run ./cmd/deskapp preview "$APP/package/app.json" "$APP/samples.json"
```

The preview prints the exact declared fields, computed status and row identity
using the server's projection functions. Look for a ready GitRepository and a
not-ready OCIRepository. Edit `samples.json` to exercise your own resources
or use `[]` for an empty inventory. Use synthetic examples only. The preview
accepts at most 500 objects and 1 MiB. It does not contact Kubernetes or
verify permissions. The `check` command validates a draft, not its signature.

Other starter choices are `cert-manager` (Certificate and Issuer) and `custom`
(replace the example Widget API). The existing `certificates` and `gitops`
IDs are reserved. See the [v2 schema](../api/module-v2.schema.json) for
supported columns and the [generated guide](../cmd/deskapp/starter.md) for
signing and verification. Distribute only `app.json` and `app.json.sig`.
Keep signing keys, fixtures and credentials out of the package.

In **Marketplace → Repositories**, choose **Review signed viewer** and select
the two files. Review the publisher, scope, API dependencies and permission
changes. Only the platform can match an exact missing resource to a curated
controller. A same-named resource in another group cannot choose a chart.
After reviewing any [controller prerequisites](marketplace.md), stage the
viewer with the normal GitOps workflow below. **Updates** compares installed
numeric versions with the offers bundled in this release. It does not query
external registries or automatically install an update.

## Before upgrading

Deployed profiles now require a separate Ed25519 public key when mounting a viewer directory. Sign legacy v1 packages and set the trust reference before upgrading. As a temporary migration option, set `CLUSTERDESK_ALLOW_UNSIGNED_V1=true` without a trust key for an existing administrator-managed v1 directory. Local loopback mode also accepts that legacy format. Versioned v2 viewers always require signatures. Explicit viewer grants take precedence over the default key.

Keep trust and package publishing under separate control. Use immutable, independently named ConfigMaps and restrict who can replace them, change the Deployment or edit its Git source. The default key covers unscoped viewers. [Publisher grants](registry.md) can restrict individual names. To rotate, validate the complete set under the new key and roll out both references together. Retain the old pair for recovery.

## Try the curated Flux viewer

The release includes two [signed snapshots](../internal/catalog/viewers). Version 1.0.0 displays GitRepository readiness and interval. Version 1.1.0 adds OCIRepository. Both use Flux source v1. The snapshot signer was generated once and the private key discarded. For ongoing publication, use your own trust key and sign your own copy. The controller catalog has a separate trust root.

1. Independently verify [public.pem](../internal/catalog/viewers/public.pem) against the reviewed release. Its raw Ed25519 key fingerprint is `a20b19dfc8030cea4c31db4cc2b337fd80b0766a9c7f0e0a127b5e1c438a597e` (SHA-256). Selecting a catalog entry grants no trust.
2. In the application namespace, stage the key as an immutable ConfigMap containing `public.pem`. Set the chart value `moduleTrustConfigMap` to that name. Start with an empty `modulesConfigMap` on a fresh install. For local use set `CLUSTERDESK_MODULE_PUBLIC_KEY` to the PEM path and start with writes enabled.
3. As a cluster-wide managed administrator or local operator, review a curated version or supply a JSON file and detached signature. Check the current and proposed versions, all added or removed fields, live API discovery and access warnings. A missing optional API can be staged. An installed API with incompatible scope, kind or list support blocks review.
4. Save the immutable ConfigMap in the application's GitOps path. Set its namespace there and include it in the Kustomization. Merge the exported values into the existing HelmRelease's `spec.values`, preserving the separate key reference. Keep exact string bytes, including trailing newlines. Avoid substitutions or formatters inside signed content. Review other desired changes since the loaded revision. Rebuild the plan if another change landed. Stage the ConfigMap before the updated mount.
5. After Flux reconciliation check readiness, refresh the directory and compare the loaded revision with the reviewed target. Open the viewer, select a namespace and check API access and rows. A valid signature authenticates the publisher. Kubernetes still evaluates each list with the session identity, or the shared service account in managed mode. Review that identity's existing access before exposing fields to other console users.

**History.** In Activity, clear the namespace filter and expand the viewer review. The event records the actor, hashes and before/after read declarations. It describes a proposed change. Git history records approval and the startup log records the loaded snapshot. Keep external history for periods longer than the activity window.

**Rollback.** Review the earlier signed version or restore its ConfigMap, trust reference and chart values in Git. Keep the previous immutable objects in the reconciled path while rollback is needed. A failed signature stops startup. A single-replica Recreate deployment needs recovery through Git if a bad mount prevents startup. Before downgrading to an older binary, remove v2 mounts and any trust-only configuration unsupported by that release.

**Removal.** Review removal and apply the new complete set. For the last viewer, clear `modulesConfigMap` and keep the trust key. To retire a disabled viewer, keep it disabled until a single Git rollout removes both its files and its disabled-profile entry. The operation retains controller resources, user data, existing roles and older package ConfigMaps that remain in Git. Review obsolete grants separately.

## Automate a review

`GET /api/v1/extensions` returns visible packages, offers and a snapshot revision. Direct bearer sessions use a Kubernetes SelfSubjectReview before receiving metadata. The Go client exposes `Extensions` and `ReviewExtension`. The optional [MCP tools](../integrations/mcp/README.md) support scoped discovery, access checks and projected reads.

With a trusted, write-enabled local server, prepare a review in a fresh directory. Inspect the result before staging it.

```sh
set -eu
url=http://127.0.0.1:8077/api/v1/extensions
curl -fsS "$url" > inventory.json
jq -e '.revision as $r | .offers[] | select(.name=="flux-sources" and .version=="1.1.0") |
  {action:"review",revision:$r,manifest,signature}' inventory.json > request.json
curl -fsS -H 'X-ClusterDesk-Request: 1' -H 'Content-Type: application/json' \
  --data-binary @request.json "$url/review" > plan.json
jq '{action,added,removed,retained,warnings,revision}' plan.json
jq -er '.configMap | select(length>0)' plan.json > viewers.json
jq -er .values plan.json > viewer-values.json
```

For removal send `{"action":"remove","revision":"<loaded revision>","name":"flux-sources"}`. A conflict requires checking the loaded set and package version. Repeating a review has no cluster write effect. The target hash includes the trust key, package set and disabled profile. The API exports the whole set at once. Preserve other chart values and review concurrent Git changes before merging.

## Publish a viewer

The [v2 schema](../api/module-v2.schema.json) adds a required numeric major.minor.patch version of up to 64 characters to the [v1 projection format](../api/module-v1.schema.json). Each resource declares namespaced list access and the displayed fields. The legacy v1 status can also use phase and Ready. Reviews label these implicit reads when the package omits them. In v2 only explicitly selected projections contribute to status. Object name, namespace, kind and UID identify each row. Derived fields such as rollout summarize specific status and generation inputs. Use a new version for any byte change. Resource discovery verifies the API kind, scope and list support. A module can declare one to four resource types with up to eight columns each. Keep at most 32 external modules, each JSON at most 64 KiB, with the complete ConfigMap export within 1 MiB. Keep each release in its own directory when validating multiple versions of one name.

Each live list must use the resource's declared group and version in `apiVersion` and its conventional list kind, such as `BackupList` for `Backup`. Row type fields may be omitted by Kubernetes. Any supplied row type must match the declared resource. Both decoders keep exact JSON key spelling. A conflicting envelope, row identity or malformed page rejects the result instead of displaying rows from that resource.

If the controller declares a nonstandard list kind, set `listKind` on that resource in a signed v2 manifest and publish a new package version. The override establishes the exact list envelope kind, including case. Discovery still verifies the item kind, namespace scope and list verb on the same endpoint. No extra role or CRD reads are required. Existing packages with conventional list responses remain compatible. Hosts before Phase 15 reject the new optional field, so upgrade the host before publishing a package that uses it. Disable an affected viewer while its package is corrected.

Viewer pages keep a bounded list of recent continuation fingerprints inside the signed position, within the existing 8,192-character limit. A repeated recent position fails the page. The longest positions retain at least the previous fingerprint when they fit the older format. Previously issued positions are accepted for the existing session. Restarting the server still invalidates viewer cursors.

Sign exact bytes offline with OpenSSL 3. Keep the private key outside the package directory and cluster. For example, with a protected Ed25519 key named `signer.pem` and a directory containing `sources.json` only, run the following.

```sh
openssl pkeyutl -sign -rawin -inkey signer.pem -in package/sources.json -out signature.bin
openssl base64 -A -in signature.bin -out package/sources.json.sig
openssl pkey -in signer.pem -pubout -out public.pem
go run ./cmd/modulecheck -dir package -public-key public.pem
```

To validate the bundled legacy Velero example, use `go run ./cmd/modulecheck -dir examples/modules -public-key examples/module-trust/example.pem`. Local servers load the directory from `CLUSTERDESK_MODULE_DIR`.

Set `CLUSTERDESK_DISABLED_MODULES` to a comma-separated list of module IDs, including `vms`, `disks`, or `workloads`. The profile filters navigation and enforces disabled operations on the server. Disabled VM and disk features allocate no inventory lists or watch streams.

### Reading large viewers

Use `GET /api/v1/modules/{module}?page=viewer&namespace=lab` for a signed
viewer. Pass the returned opaque `next` value as the URL-encoded `cursor`
with the same scope until omitted. Each batch contains at most 100 items
of a single kind. Search, sorting and selection apply to the current batch.
A server restart, expired Kubernetes continuation or changed declaration
can invalidate a cursor. Choose **First batch** to start over. Each call
uses current access. Concurrent identical reads can share in-flight work
within one credential and identity. Completed results are discarded.
Omit both paging parameters for the existing aggregate endpoint.
