# Milestone 7 · Application lifecycle implementation plan

> **For agentic workers** — Use superpowers:executing-plans or, when delegated, superpowers:subagent-driven-development. Track tasks with the checkboxes.

**Goal** — Import and operate a multi-service application outside Marketplace, then safely update individual container images.

**Architecture** — Reuse F3 deployment validation, F6 registry profiles, F9 private templates and F4 proposals. Both features use a shared component description. Keep conversion offline and require separate review for any external publication.

**Tech stack** — Pinned Go and client-go, OpenAPI 3.1, generated clients, TypeScript and React, Chromium and isolated K3s.

**Spec** — [Project roadmap](../../development/roadmap.md#next-four-milestones) · [Product principles](../../../PRODUCT.md) · Planning base `fb97392`. The owner chose [integrated design B](../../development/application-lifecycle/README.md). See [qualification evidence and outstanding live checks](../../evidence/application-lifecycle.md). Feature checkboxes track the implementation. Live GitHub review and Flux reconciliation still require separate qualification.

## Global constraints

Apply the [shared delivery rules](../../development/roadmap.md#shared-delivery-rules) to every task, including file ownership, design selection, permission checks, review and receipt semantics, performance limits and recovery. Paths use the [API shorthand](../../development/roadmap.md#shared-api-and-failure-contract). File names in the ownership table are proposed additions under the indicated directories unless marked existing. Place Go cases beside each implementation in a matching `_test.go` file and browser cases in `web/tests/`.

## Review focus

- A moving tag invalidates the reviewed digest (F15-A).
- One platform can vanish from a multi-platform release (F15-B).
- A successful commit can precede failed reconciliation (F15-C).
- An import must never read workstation files or resolve environment variables (F17-A).
- A retry must preserve independently created claims and services (F17-C).

---

## Build order and ownership

The integrator defines `ComponentSpec` with stable component ID, target kind, repository and immutable image digest, platform evidence, replicas, ports, resource requests, typed binding slots and dependencies. For existing targets include the observed workload and container identity. Use this projection in F15, F17 and F20. Keep installation history separate from [Marketplace](../../marketplace.md) and console upgrades.

| Owner | Go under `internal/app/` | UI under `web/src/` | Browser fixture and test prefix |
| --- | --- | --- | --- |
| F15 | `image_candidates.go`, `image_update_batch.go` | `image-updates.tsx` | `image-updates.browser.mjs` · M7-F15 |
| F17 | `compose_import.go`, `stack_plan.go`, `stack_steps.go` | `stack-editor.tsx`, `stack-progress.tsx` | `stacks.browser.mjs` · M7-F17 |

## F15 · Container image update management

**P0 · Large.** Use [registry and deployment evidence](../../evidence/application-deployment.md), [workload proposals](../../evidence/gitops-automation.md), F11 health and F12 checks. Require namespace workload get/list, permitted repository profiles and separate patch or Git draft authority. Keep registry read tokens separate from pull credentials. Do not retrieve layers. Access to release notes, advisories or SBOMs is optional and requires a configured trusted source.

**Contract.** `GET N/image-updates` groups current images by authorized profile, repository and digest. `POST N/image-updates/check` accepts selected workload references and a version policy. Return observed digest, candidate digest, platform matrix, change class, provenance, check time and blockers per container. `POST N/image-updates/{review,apply}` freezes a batch. `GET N/image-updates/operations/{id}` returns each item's phase and recovery action.

- [x] **F15-A** Add `TestImageCandidateOrder` and implement `selectCandidate(in candidateInput) candidateDecision`. Support pinned, patch, minor and explicitly selected versions. Respect prerelease selection and repository prefixes. Treat opaque tags as unordered. Show a moved tag separately from a version increase. Save per-app preferences by identity, with automatic upgrades off.
- [x] **F15-B** Test `TestImageCandidatePlatform`. Reuse `image_registry.go` and `image_platforms.go`. Coalesce identical authorized lookups in a request. Limit checks to 20 selected images, four simultaneous reads and the existing five-second, 2 MiB metadata limits per response. Show missing Linux platforms, unknown support, stale advisory source and rate-limit retry time separately. Identify end-of-support only with attributed evidence.
- [x] **F15-C** Add `TestImageUpdateResume`. Show the exact image-only diff, owner and recovery digest for up to ten items. Re-resolve the candidate at apply. For standalone targets patch only eligible named containers. For supported Git ownership use the existing draft PR and wait for review and reconciliation. Link other owners to their tools. Verify admitted digest, updated replicas, endpoints and selected route before advancing. Stop the batch at the first unresolved item.
- [x] **F15-D** Test `TestImageUpdateReverse`. Offer retry, skip remaining or review restoration of the known previous digest through the same owner. Include rollout history and the updated F11 timeline. Require F13 recovery review for data migration risks. Explain when image reversal cannot reverse data changes.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F15-A | A patch-only policy offers 1.7.10 ahead of 1.7.9 and excludes 1.8.0 and prereleases. Arbitrary tags never imply order. A moved digest after review invalidates apply. | Table tests, controlled registry with changed tags, replay after expiry, zero writes until explicit approval. |
| F15-B | A candidate missing ARM64 is blocked for a workload requiring both platforms. A denied or throttled provider cannot mark an image current. No optional source is contacted when disabled. | TLS registry fixtures for single manifest, index, timeout and 429. Assert no layer requests. On each architecture verify actual image and placement. |
| F15-C | In a three-item update, item two failing leaves item one verified and item three untouched. A lost response creates one operation. A merged draft alone never establishes health. | Browser filtering, review and restart recovery. Real standalone failure plus a separately qualified GitHub review, Flux reconciliation and failing rollout. |
| F15-D | Reverse review restores the exact verified digest, preserves sidecars and unrelated edits, and demonstrates healthy service. Missing previous digest or incompatible data blocks automatic recovery. | Admission mutation and concurrent edits, K3s before/after checks, reverse PR for Git, compare stored fixture data. |

**Recovery.** Stop the batch, retain the per-item receipts and re-read the live workload. Reverse only verified changes after fresh review. Disable candidate discovery without affecting existing workloads, registry profiles or Marketplace offers.

## F17 · Application stacks and Compose import

**P1 · Very large.** Start with a visual builder for a web frontend, API and database. Reuse the existing [guided draft](../../development/application-deployment/README.md), F9 templates, F18 bindings, F1 fit checks, F10 limits, F12 route verification and F13 protection status. Require target namespace get/list and dry-run/create or patch for each selected kind. Validate claim ownership and storage class visibility. Existing Secret references only. Do not grant cluster-wide creation or deletion by enabling stacks.

**Contract.** `POST N/stacks/import` accepts one bounded Compose document and returns a versioned draft, source locations, supported mappings, warnings and blockers. `POST N/stacks/{review,apply}` takes components, dependencies and destination bindings. `GET N/stacks/operations/{id}` returns the graph and owned resources. Use separate actions for create, update and retire. Published routes, claim deletion and Git changes keep separate owner-specific reviews.

- [x] **F17-A** Start with `TestComposeBoundary`. Evaluate a pinned Compose Go parser against the existing YAML reader and record the decision including footprint, interpolation and file-access behavior. Implement `parseStack(raw []byte) (stackDraft, []importFinding, error)` with a 256 KiB input ceiling, 20 services and bounded nesting. No execution, builds, includes, host reads, remote lookups or environment expansion. Reject duplicate keys, unsafe tags and unbounded aliases. Keep raw input out of logs and persistent drafts.
- [x] **F17-B** Test `TestStackRoundTrip`. Map image, replicas, declared ports, named volume slots and explicit service references. Translate supported readiness conditions into reviewed deployment gates. Flag differences in startup ordering, networking and restart behavior. Block privileged mode, host mounts, build contexts, host networking and unsupported semantics. Require replacement of sensitive literals with destination references. Do not silently discard fields.
- [x] **F17-C** Add `TestStackResume`. Use the same typed draft for visual editing and formatted, multi-document Kubernetes YAML. Validate the supported subset on every mode change. Preview dependency order, quota, platform, ownership, internal Services, temporary capacity and storage retention. Reject cycles, conflicting names and incomplete bindings before writes. Dry-run resources and reconcile in dependency order, recording each UID and readiness result.
- [x] **F17-D** Add `TestStackLifecycle`. Support saving a redacted template, fresh bindings on reuse, per-component F15 update review and explicit retirement preview. Require separate approval for an Ingress or LoadBalancer. Return from failed steps to the affected component. Retain volumes by default and never adopt same-name objects.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F17-A | A supported file yields a draft with zero provider calls or cluster writes. Every unsupported field has a location and resolution. No environment or file content enters output. | Golden Compose corpus, parser fuzz and size tests, sentinel environment and private file fixtures. Reject oversized or cyclic documents before expansion. |
| F17-B | Visual → YAML → visual retains semantic fields and stable component IDs. Invalid YAML preserves the prior valid draft. Cycles and duplicate names block review. | Go and TypeScript round-trip fixtures, browser keyboard editing at phone and 5K widths, lossless back/forward navigation. |
| F17-C | A database, API and frontend start in reviewed order. After failure at the API, retry reuses verified earlier steps. A replacement claim blocks resume. The app stays internal until a separate review. | Isolated K3s, inject admission denial and a lost response, restart the console, inspect UID counts, verify a data marker and actual HTTP responses on both architectures. |
| F17-D | Reusing the template in another namespace requires fresh bindings. An image change updates one component. Retiring the stack leaves external objects and claims intact. | Two namespaces, fresh secrets, changed ownership, Git-managed targets, partial retirement and checksum checks. Confirm Marketplace Discover and Quickstart regressions remain green. |

**Recovery.** Stop reconciliation and reopen the operation by request ID. Recheck all existing UIDs. Offer removal of owned stateless resources in reverse dependency order only after a fresh review. Preserve claims, imported resources and credentials. Use the F13 restore flow for data recovery.

## Integrated acceptance

The final shared UI lives in `application-lifecycle.tsx`, `image-updates.tsx`, `stack-editor.tsx` and `stack-progress.tsx`. Both sets of browser cases run from `web/tests/application-lifecycle.browser.mjs`. The shared API adds a stack inventory read to the proposed endpoints. Templates are downloadable redacted drafts. External publishing stays in the existing workload workflow.

- [x] Run the focused selection below before and after implementation. Check for each named test in the verbose output. A zero-test run fails this check.

```sh
go test -race -count=1 -v ./internal/app -run '^Test(ImageCandidate|ImageUpdate|ComposeBoundary|StackRoundTrip|StackResume|StackLifecycle)'
(cd web && mise exec -- node --test --test-name-pattern='M7-F' tests/browser.test.mjs)
```

- [x] Run the [shared verification suite](../../development/roadmap.md#verification-for-every-feature) on one integrated revision. Record each case and environment in `docs/evidence/application-lifecycle.md`. Include full, restricted and provider-free configurations, costs, failure recovery and fixture cleanup.
- [x] Import the three-component fixture, demonstrate a blocked conversion, repair and deploy it, test a compatible update and reverse a failed one while preserving application data.
- [x] Review the final diff and commit the qualification record, operator guidance and handoff with any remaining exclusions.
