# Milestone 8 · Multi-cluster management implementation plan

> **For agentic workers** — Use superpowers:executing-plans or, when delegated, superpowers:subagent-driven-development. Track tasks with the checkboxes.

**Goal** — Compare independent installations, open the correct cluster safely and promote a verified application to another environment.

**Architecture** — Federate independently authorized Cluster Desk installations. Keep Kubernetes credentials and writes local to each destination. Exchange bounded summaries and a portable release description with explicit provenance.

**Tech stack** — Pinned Go and client-go, OpenAPI 3.1, generated clients, TypeScript and React, Chromium and isolated K3s.

**Spec** — [Project roadmap](../../development/roadmap.md#next-four-milestones) · [Product principles](../../../PRODUCT.md) · Planning base `fb97392`. The owner selected A for the primary workspace and D for recovery. See the [qualification record](../../evidence/multi-cluster-management.md) for executed checks and separate live gates.

## Global constraints

Apply the [shared delivery rules](../../development/roadmap.md#shared-delivery-rules) to every task, including file ownership, design selection, permission checks, review and receipt semantics, performance limits and recovery. Paths use the [API shorthand](../../development/roadmap.md#shared-api-and-failure-contract). File names in the ownership table are proposed additions under the indicated directories unless marked existing. Place Go cases beside each implementation in a matching `_test.go` file and browser cases in `web/tests/`.

## Review focus

- Two clusters can share display names, namespaces and object names (F16-A).
- A slow peer must not hide a healthy local cluster (F16-B).
- An expired login or peer replacement must invalidate old selections (F16-C).
- A multi-architecture index can resolve to different images per platform (F20-A).
- Two operators may race to promote different revisions (F20-C).

---

## Build order and ownership

Start with a local switcher and two isolated Cluster Desk installations. Require a recorded trust-model decision and compatibility tests before remote reads. Prove F16 isolation before F20 can submit a destination review. A single-cluster installation continues to operate with no peer configuration.

| Owner | Go under `internal/app/` | UI under `web/src/` | Browser fixture and test prefix |
| --- | --- | --- | --- |
| F16 | `fleet_peers.go`, `fleet_summary.go` | `cluster-switcher.tsx`, `fleet-overview.tsx` | `fleet.browser.mjs` · M8-F16 |
| F20 | `promotion_export.go`, `promotion_review.go`, `promotion_steps.go` | `promotion-review.tsx`, `promotion-history.tsx` | `promotion.browser.mjs` · M8-F20 |

## F16 · Multi-cluster management

**P0 · Very large.** Reuse [navigation](../../administration-navigation.md), [permission checks](../../permissions.md), F1 capacity, F2 incidents and F11 evidence. F16 needs no promotion permissions. Begin with administrator-configured peer entries and independent sign-in. Treat per-user federation as an opt-in extension. A permanent central administrator credential would widen the impact of a single failure and complicate revocation.

**Contract and authority.** `GET /fleet/peers` lists permitted labels, stable installation IDs, trust state and supported capabilities. `GET /fleet/summary?peers=…` and `GET /fleet/search?q=…` aggregate only registered peers. Each peer serves `GET /federation/summary` and `GET /federation/search` under its own current access rules. Return source ID, observation time, scope, count coverage, compatible version and an authorized resource reference. A restricted identity gets namespace-scoped results only. No new remote write route.

- [x] **F16-A** Test `TestFleetIdentity`. Register approved HTTPS origins with a stable identity pinned to the expected installation. Reject duplicate IDs, origin changes and incompatible protocols until reviewed. A display label is never a routing key. Key favourites, recent items and pending selections by installation ID. Keep legacy links local. Default to independent sign-in and allowlisted navigation without tokens in URLs.
- [x] **F16-B** Test `TestFleetPartial`. Choose a supported identity exchange through a decision record. Require short-lived, peer-audience-bound, user-scoped read authority validated at the destination. Recheck access on each request. Without compatible delegation, show sign-in links only. Never forward the source cookie, Kubernetes token or kubeconfig. Limit summary fan-out to ten selected peers, three in flight and three seconds per peer. No background crawl or shared user cache.
- [x] **F16-C** Test `TestFleetSwitch`. Implement toolbar switching, health and versions, architecture and capacity comparison, incident links and scoped application search. Use opaque identity-bound cursors and surface partial totals. Cancel on switch, discard late responses, clear pending actions and reauthorize destination links. Isolate tab state, recent items and user preferences.
- [x] **F16-D** Test `TestFleetRevocation`. Add disconnect and trust replacement handling. Expire delegated access and remove local projections on revocation. Show stale timestamps only while access remains valid. Keep peer health, permission denial, unavailable features and failed connectivity distinguishable.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F16-A | Two installations with identical names and resources open the intended UID. A duplicate installation ID or changed origin cannot be silently trusted. | Two TLS test servers and two distinct isolated clusters. Test renamed labels, recycled URLs, duplicate identities, deep links and single-cluster regression. |
| F16-B | Two responsive peers remain usable with a third offline. No global total appears complete. A restricted user sees zero unauthorized names or counts. No configured peers means zero remote requests. | Ten-peer simulation including timeout, older protocol, restricted namespace, unsupported delegation and redirects. Count peak concurrency, local time to usable content and per-user isolation. |
| F16-C | Switching during search or review clears the draft and cannot redirect a write. Late responses from the old cluster never update the new view. | Chromium with two tabs, simultaneous users, history navigation, network reordering, session expiry and saved references. Verify destination identity before any follow-up. |
| F16-D | Removing a peer or revoking a role invalidates access on the next request. Both consoles remain independently usable and their workloads unchanged. | Rotate test trust, revoke one identity during paging, inspect sanitized audit and request captures, compare resource identities before and after disconnect. |

**Recovery.** Disable federation at either installation, revoke the integration grant and return to local navigation. Preserve all independent server configurations and resources. Require deliberate re-enrolment for a changed identity.

## F20 · Application promotion between environments

**P1 · Large.** Require F16 identity for cross-cluster transfer. Same-installation namespace promotion reuses local authentication. Reuse F3 drafts, F6 digest evidence, F10 destination policy, F18 bindings, F15 health and rollback, F4 owner-specific delivery and F12 route checks. F17 adds stacks after single-Deployment promotion. F13 is required for reviewed data recovery where applicable. No source data replication or credential copying.

**Contract and authority.** At the source, `POST N/promotions/export` requires explicit export rights plus scoped reads of the selected revision and its verification evidence. Produce a short-lived, integrity-protected descriptor bound to source identity, UID, revision, approved digest, expected destination, components, binding requirements and expiry. Include no raw resource, Secret, PVC data, live URLs containing credentials or source permissions. At the destination, `POST N/promotions/{review,apply}` and `GET N/promotions/operations/{id}` use that installation's authenticated session. Require target reads and operation-specific create/patch grants or its approved Git identity. A source grant confers no destination authority.

- [x] **F20-A** Write `TestPromotionDescriptor`. Export only a verified revision with immutable image references. Preserve the parent index and selected platform manifest separately. Reject unverified artifacts, stale source evidence, altered descriptors and another destination's descriptor. Require live source revalidation immediately before submission. If unavailable, keep comparison read-only.
- [x] **F20-B** Write `TestPromotionBindings`. Implement `comparePromotion(src releaseDescriptor, dst destinationSnapshot) promotionPlan`. Compare desired and running values by component. Resolve destination namespace, storage classes, claim mapping, replicas, quotas, pull access, image platforms, domain, certificate and Secret slots locally. Show retained target overrides. Require a new review for any changed mapping or target revision. Resolve a missing platform by choosing a different approved release.
- [x] **F20-C** Write `TestPromotionOwnership`. Require target identity and namespace in confirmation. Bind a unique promotion ID, request intent and reviewed target version. Use the destination's existing standalone change path or draft PR. For unsupported Git stack transformations provide a reviewed export and no direct mutation. Track approval, merge, Flux observation, rollout, ready endpoints and route checks independently. Associate Activity receipts through a non-sensitive correlation ID.
- [x] **F20-D** Write `TestPromotionRecovery`. Resume by checking existing PRs, applied UIDs and actual digests. Compare the prior known-good target release with the current state before offering reversal through its owner. Retain prior destination-specific configuration. Block destructive reversal where data compatibility is unknown.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F20-A | An AMD64 source can promote an approved multi-platform index to ARM64 when the target child is verified. An AMD64-only digest cannot pass. Source drift or expired evidence blocks submission. | Controlled registry, descriptor integrity and replay tests. Verify actual platform digests and Pod placement separately on native nodes. |
| F20-B | Destination replicas, storage class, host and credentials remain local. Missing bindings, policy conflicts or insufficient capacity block apply. No source Secret or volume content leaves the source. | Same-cluster two-namespace test, two-installation test, different storage classes, denied Secret evidence and sentinel inspection across exports, logs, history and browser state. |
| F20-C | A destination viewer cannot write even as source administrator. Two conflicting promotions produce at most one accepted change to the same base. A PR alone is pending. | Direct API and double-submit tests. Run standalone and authorized real GitHub plus Flux cases separately. Verify approval, commit, observed revision and served version. |
| F20-D | Retry after timeout or restart yields one receipt and no duplicate PR or resource. A failed rollout can return to the prior target version while preserving both environments' data and overrides. | Disconnect the source after submission, lose an acknowledgement, interrupt a stack, reverse through the owner and compare both fixture checksums, replica settings and source UIDs. |

**Recovery.** Stop additional promotion steps, reconcile each receipt locally and leave the source intact. Close an unmerged draft through its owner or prepare a separately approved reverse change. If data changed incompatibly, rehearse a fresh-target restore before switching traffic. Disconnecting a peer never rolls back completed work.

## Integrated acceptance

- [x] Run the focused selection below before and after implementation. Check for each named test in the verbose output. A zero-test run fails this check.

```sh
go test -race -count=1 -v ./internal/app -run '^Test(Fleet|Promotion)'
(cd web && mise exec -- node --test --test-name-pattern='M8-F' tests/browser.test.mjs)
```

- [x] Run the [shared verification suite](../../development/roadmap.md#verification-for-every-feature) on one integrated revision. Record each case and environment in `docs/evidence/multi-cluster-management.md`. Include full, restricted and provider-free configurations, costs, failure recovery and fixture cleanup.
- [x] Find the failing instance among identically named applications. Compare a known-good build, promote between two disposable installations with different configuration, verify the expected HTTP marker and demonstrate a safe reverse change. Record any unqualified ownership or architecture combination.
- [x] Review the final diff and commit the qualification record, operator guidance and handoff with any remaining exclusions.
