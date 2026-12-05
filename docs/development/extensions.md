# Signed extensions and automation · RC16

A lab administrator needs to know what a viewer can read, which version is running and how to undo a change. Use the existing immutable startup registry and a reviewed Git diff. The curated controller catalog keeps its independent trust root and owner checks. A viewer is a namespaced projection. Its lifecycle never executes publisher code, installs a controller or grants RBAC.

## Decision and shared contract

Use Go Ed25519 over exact bytes, Kubernetes apimachinery and the existing caller transport for dynamic resources, and the pinned official MCP Go SDK. Keep discovery on demand. No new client, store, signing service, watcher or privileged installer is needed. Preserve legacy v1 startup compatibility. Require verification for versioned v2 packages. Their signed resource declarations define the permission contract, one namespaced list per resource and an explicit field projection. A stable numeric major.minor.patch version identifies upgrade direction. A SHA-256 digest identifies content. Reject ambiguous replacements, invalid schemas, unsupported versions and unsigned candidates. Review an older signed version to roll back.

See [OpenAPI](../../api/openapi.json) for wire types. GET /api/v1/extensions returns loaded external viewers, signer fingerprint, revision and review eligibility. POST /api/v1/extensions/review takes the inventory revision plus either review with exact manifest text and detached signature, or remove with a name. Return the before and after viewers, changed permissions including projections, retention, warnings and downloadable ConfigMap and values. Bind revision to the full snapshot. Reject stale submissions. Use a fresh immutable content name for a changed set. Preserve sibling viewers, including disabled ones. Keep trust independent. Retain prior files for rollback. Compare the loaded revision again after reconciliation. Git review must also check concurrent desired changes and ownership.

| Identity | Access |
| --- | --- |
| Authenticated readers | Enabled viewer metadata and existing scoped projections subject to discovery and Kubernetes list permissions |
| Write-enabled local operator or managed all-namespace administrator | Review signed changes with a configured trust anchor. Record actor, versions, hashes and permission deltas in Activity. Git authorizes publication separately |
| Namespace operators, proxy viewers and bearer sessions | Direct review denied. Keep hidden viewers out of reader inventory |
| MCP clients | Bounded namespace reads with the caller identity and configured namespace restriction. Exclude mutation and package export |

Marketplace keeps controller browsing and adds a viewer directory. Inspect identity, status, read scope and fields. Review signed files or removal in a focused workspace. Show the diff, retention and Git handoff before download. Offer retry, return and refresh. Exercise keyboard operation, narrow screens, empty trust, denied, invalid and stale states. Bound uploads, package count, export size and tool results. Target zero new idle requests outside Marketplace and under 15 KiB additional compressed application JavaScript against RC15. Record measured costs.

## Sequence and acceptance

1. Lead owns OpenAPI, generated types, routes, authorization, audit, deployment and integration. Registry owner handles internal/modules, modulecheck and v2 schema. UI owner handles Marketplace and browser scenarios. Automation owner handles integrations/mcp and additive Go client helpers. Use separate checkouts from this contract. Test rejection first.
2. Prove tamper rejection, version compatibility, stale review, permission expansion and removal, safe error reporting, namespace limits, cancellation and complete export round trips. Review the integrated revision independently. Run the development suite and compatibility check.
3. Qualify disposable releases on ARM64 and AMD64. Verify reads, rollback, removal and survival of independently owned data. Compare actual workload identities, permissions and retained storage. Record failures and exclusions in [validation](../validation.md).
4. Verify native CI, tag provenance and offline assets. Pin chart and index through Kubelab Flux. Check health, identity, signed reads and denied access. Recover by restoring the prior compatible chart, image, module set and independent trust reference together.

## Repeat the release trial

Use an explicit disposable or authorized lab context with the Flux v1 GitRepository and OCIRepository CRDs, Helm 3, kubectl and OpenSSL 3. Supply the verified chart path, repository@sha256 index and platform digests. Run once per architecture. For an approved tainted host pool pass its exact NoSchedule key and value with `--tolerate KEY=VALUE`.

```sh
python3 -B scripts/e2e/extensions.py --kubeconfig "$KUBECONFIG" --chart "$CHART" --image "$IMAGE" --arch arm64 --platform-digest "$ARM64_DIGEST"
python3 -B scripts/e2e/extensions.py --kubeconfig "$KUBECONFIG" --chart "$CHART" --image "$IMAGE" --arch amd64 --platform-digest "$AMD64_DIGEST"
```

The trial creates an isolated namespace, ephemeral TLS credentials, suspended sources, independent user data and a namespaced reader. It validates denials, signed exports, Activity, projected reads, actual Helm rollback and removal. Each stage checks source identities and specs and a user ConfigMap checksum. Cleanup uses the namespace UID. This exercises the viewer lifecycle independently of the controller installation path.
