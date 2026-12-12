# Marketplace developer experience proposal

## The first five minutes

A developer downloads a starter, opens it locally and sees the same listing
an administrator will see. Change a field and refresh. Break it and the tool
points to the file and field. The first preview needs no cluster, account,
signing key or Cluster Desk checkout. Public distribution requires verification.

A user searches once. Every result answers three questions before installation.
What will I get? Can it run here? What will it change? Show a clear primary
action and the reason when that action is unavailable. Keep the publisher,
upstream source, maintenance owner and verification result distinct. A
catalogue listing never implies upstream endorsement.

## One catalogue with three outcomes

| Kind | Primary action | What the administrator reviews | What success means |
| --- | --- | --- | --- |
| VM image | Create VM | Distribution, architecture, firmware, signed source, transfer size, expanded size, storage class and network | CDI completes and the booted guest passes the chosen readiness check. Keep the source disk separate from the VM. |
| Application | Install app | Chart publisher and digest, workload images, exposure, data volumes, permissions and upgrade path | The observed workload becomes Ready and the declared service check passes. Retain data according to the reviewed policy. |
| Extension | Enable feature | Added screens and verbs, supported API versions, required controllers, access scope and removal effects | The module loads in Cluster Desk and the authorized operator can use its declared capabilities. Removing it leaves separately owned controllers intact. |

Use one search index and one installed inventory. Filter by kind, architecture,
publisher, compatibility and state. Keep Updates and History together across
kinds. Treat an OCI image as an artifact. A container image by itself supplies
neither a service definition nor an installation policy. For example, a
monitoring application and the Cluster Desk view that reads it have separate
owners, permissions and uninstall actions. Link the two without installing
either as an unreviewed side effect.

## Build on the existing tools

1. **Starter and preview.** Package the existing [deskapp](../../cmd/deskapp)
   generator and the [viewer examples](../modules.md) with checksums,
   per-platform binaries, synthetic fixtures, agent guidance and an offline
   preview. Start with one signed viewer. Keep current v2 packages working.
2. **Shared presentation.** Render the listing, table, filters, review, health
   and history through the same React components in the preview and product.
   Inherit theme, spacing, typography, density, focus and keyboard behaviour.
   Include empty, denied, missing dependency, stale, partial and offline cases.
   Never let a package supply its own login, JavaScript or global CSS.
3. **Versioned contract.** Add a shared metadata envelope and a schema per
   kind. Include publisher, source, artifact digests, compatibility, required
   APIs and verbs, retention and recovery. Generate Go and TypeScript models
   from the API contract. The host owns sessions, authorization, confirmation
   and audit. New controller operations require reviewed platform adapters.
   Use a platform-owned Go adapter for privileged operations. A signed file
   alone cannot authorize writes or receive a token.
4. **Validation and packaging.** Extend check and preview with reproducible
   builds, signature verification, schema compatibility and a structured
   report. Verify all referenced artifacts, including helper and hook images.
   Include an offline inventory and rollback instructions. An unknown image
   architecture or denied probe must stay unknown. Gate a public label on
   current evidence for that package version and its exact dependencies.
5. **Qualification.** Separate requested resources, measured overhead and
   published minimums. Record CPU, peak memory, storage, startup and latency
   alongside hardware, test duration, sample count and workload. Run native
   ARM64 and AMD64 tests. Keep synthetic previews distinct from real K3s
   install, upgrade, rollback and removal tests. Document skipped checks.

## Gate before catalogue expansion

Give the starter to a developer without a checkout. Have them render and
validate a working viewer offline, then show a deliberately invalid package
and a denied operation. Compare the actual browser renders at phone and
desktop widths, using keyboard navigation and both themes. Require an
independent administrator to verify a signed package, identify the owner,
predict the removal effects and restore the prior version. Record elapsed
time, failures and any undocumented steps.

Use a single example for each new kind before adding more entries. Candidate
examples are an Ubuntu cloud image, a simple HTTP application packaged as a
Helm chart and the existing Flux Sources viewer. Verify source ownership,
licensing, digest availability and architecture support before selecting
the final artifacts. Keep a compatibility matrix per version.
