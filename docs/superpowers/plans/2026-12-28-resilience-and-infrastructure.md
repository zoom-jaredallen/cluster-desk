# Milestone 6 · Resilience and infrastructure implementation plan

> **For agentic workers** — Use superpowers:executing-plans or, when delegated, superpowers:subagent-driven-development. Track tasks with the checkboxes.

**Goal** — Restore an application to fresh storage, understand resource headroom and take a worker out of service safely.

**Architecture** — Reuse the existing backup Jobs, capacity estimator and node scheduling controls. Persist progress for long operations and let Kubernetes and installed storage or VM controllers execute their own actions.

**Tech stack** — Pinned Go and client-go, OpenAPI 3.1, generated clients, TypeScript and React, Chromium and isolated K3s.

**Spec** — [Project roadmap](../../development/roadmap.md#next-four-milestones) · [Product principles](../../../PRODUCT.md) · Planning base `fb97392`. The [three interactive studies](../../development/resilience-and-infrastructure/index.html) and [design review](../../development/resilience-and-infrastructure/README.md) cover a paused drain. The owner approved A with integrated application recovery (B) and placement (C). Run the tests below on the integrated revision.

## Implementation status

The owner approved the integrated worker workflow. The [acceptance record](../../evidence/resilience-and-infrastructure.md) distinguishes observed results, simulations and the [remaining provider work](../../evidence/resilience-and-infrastructure.md#limits). Checked tasks cover the supported Deployment and eviction profiles. Cross-provider qualification remains separate. In particular, unsupported storage and guests block a drain. Additional StatefulSet claim mappings, database exporter profiles and automatic VM migration have no qualification claim.

## Global constraints

Apply the [shared delivery rules](../../development/roadmap.md#shared-delivery-rules) to every task, including file ownership, design selection, permission checks, review and receipt semantics, performance limits and recovery. Paths use the [API shorthand](../../development/roadmap.md#shared-api-and-failure-contract). File names in the ownership table are proposed additions under the indicated directories unless marked existing. Place Go cases beside each implementation in a matching `_test.go` file and browser cases in `web/tests/`.

## Review focus

- A valid archive can still fail application startup (F13-B).
- A missed schedule or lock must not erase the last recovery point (F13-C).
- Intermittent metrics can hide OOM events or startup peaks (F19-B).
- Two evictions can compete for one disruption allowance (F14-B).
- Resuming maintenance must respect a previously cordoned node (F14-C).

---

## Build order and ownership

F13 starts with a single Deployment and claim. F19 can run independently. Start F14's read-only preflight once placement inputs are fixed. Require tested restore evidence for protected stateful moves. Feed F19 estimates into the preview only as a separate scenario.

| Owner | Go under `internal/app/` | UI under `web/src/` | Browser fixture and test prefix |
| --- | --- | --- | --- |
| F13 | `workload_protection.go`, `workload_restore.go` | `workload-protection.tsx` | `workload-protection.browser.mjs` · M6-F13 |
| F19 | `resource_advice.go` | `resource-advice.tsx` | `resource-advice.browser.mjs` · M6-F19 |
| F14 | `evacuation_plan.go`, `evacuation_steps.go` | `evacuation-review.tsx` | `evacuation.browser.mjs` · M6-F14 |

## F13 · Universal application backup and recovery

**P0 · Very large.** Extend [Marketplace recovery](../../application-recovery.md) to ordinary workloads. Reuse `market_backup.go`, [CSI recovery](../../storage-recovery.md), F18 bindings and F11 links. Build a coverage directory for every visible application, with execution limited to qualified workload, storage and consistency combinations. Keep the console database and VM backup flows separate.

**Contract and access.** `GET N/protection` lists workload UID, covered objects, exclusions, latest successful backup, latest tested point, consistency and policy status. `POST N/protection/{review,apply}` takes action (backup, schedule, suspend, verify or restore), source, policy, repository reference, point and destination as applicable. `GET N/protection/operations/{id}` returns progress. Require scoped reads of workloads, volumes, config references and Jobs. Separate Job creation, CronJob changes, snapshot permissions and destination resource creation. Authorize both namespaces independently. Only the approved worker mounts repository credentials. Restrict its image, commands, service account, mounts and destinations through admission.

- [x] **F13-A** Start with `TestProtectionCoverage`. Implement `buildProtectionPlan(in protectionInput) (protectionPlan, error)` for selected Deployments, services, safe configuration and filesystem PVCs. Add qualified StatefulSet claim mappings separately. Inventory excluded volumes, external resources, blocked mounts and required Secret references. Strip runtime identity, raw credentials and unrelated metadata.
- [x] **F13-B** Write a versioned recovery manifest with image digests, bindings, per-volume checksums and exact snapshot IDs. Use on-demand Jobs, compatible CSI staging or an existing approved S3/MinIO repository. Distinguish crash consistency from a verified application-native export. Support only reviewed exporter profiles. Test `TestRestoreFreshTargets` against a fresh namespace and new claims before offering workload start.
- [x] **F13-C** Add schedules with overlap prevention, retention previews, last-success age and explicit missed-run state. Keep repository deletion under its existing owner. Rehearse recovery with external exposure and scheduled workloads disabled, validate bytes and application response separately, then publish a durable verification receipt. Test `TestProtectionResume`.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F13-A | Each application shows protected, partial, unprotected or unknown with reasons. A local snapshot cannot establish off-cluster protection. Missing credentials or unsupported volumes block affected jobs. | Table tests for stock local-path, CSI, multi-claim, database with and without export, read-only and denied access. Inspect archive, logs and UI for sentinel credentials. |
| F13-B | A deterministic 4 MiB fixture restores byte-for-byte to fresh claims and serves a known marker. Source identity and data remain unchanged. A bad checksum, missing binding or occupied name prevents startup. | Isolated K3s with test object storage, separate CSI run, restore into another namespace, corrupt one disposable copy and simulate valid bytes with failed readiness. Test both native worker architectures. |
| F13-C | Concurrent triggers yield one owned job per point. Recovery after a lost response finds that job. A failed run retains the last good point. A schedule stops without pruning data. | Fake clock, repository lock, storage-full and process restart tests. Browser schedule, suspend and restore rehearsal. Verify a receipt survives Job cleanup. |

**Recovery.** Suspend the owned schedule, reconcile in-flight Jobs and retain repository keys, recovery points and failed restore claims. Verify source health before removing only owned scratch resources. Never automatically cut over traffic, overwrite a source volume or prune the last verified copy.

## F19 · Resource optimisation and recommendations

**P1 · Medium.** Combine [resource history](../../resource-history.md), F1 capacity, F8 scaling and namespace limits. Require scoped workload, Pod, HPA and quota reads. Preserve existing shared Prometheus access restrictions. Without sufficient history show current requests and explain the gap. Metrics Server snapshots alone cannot justify an adjustment.

**Contract.** `GET N/operations/resource-advice?uid=…&window=7d` returns per-container requests, coverage, p95, peaks, throttling, OOM observations, recommendation, reasons, projected request delta and PVC growth evidence. Support 7d and 30d. `POST N/operations/resource-advice/{review,apply}` targets explicit request changes on eligible Deployments with patch permission. Export an exact diff for other owners. Keep limit reductions and automatic writes out of scope.

- [x] **F19-A** Implement `recommendRequests(in usageWindow) resourceAdvice` after `TestAdviceQuantiles`. Aggregate matching container lifetimes by rollout. Use homogeneous samples and nearest-rank percentiles. As initial policy propose CPU p95 × 1.25 and the greater of memory p95 × 1.25 or observed peak. Round up to 10m and 16 MiB. Surface policy and coverage.
- [x] **F19-B** Test `TestAdviceGaps`. Suppress reductions below 90% sample coverage, across incomparable revisions, after OOM or sustained throttling, and where a higher request would exceed a limit. Mark idle workloads for review. Report a PVC exhaustion range only with at least seven comparable daily samples and sustained positive growth. Label forecasts as estimates.
- [x] **F19-C** Test `TestAdviceReview`. Re-evaluate capacity, quota, LimitRange and HPA request denominators against the proposed revision. Show admitted changes, projected scheduling effect, ownership and previous requests. Block conflicting controllers. Apply only approved fields, then compare rollout health and subsequent observations.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F19-A | A 200m CPU p95 proposes 250m. A 256 MiB memory p95 and 400 MiB peak yield 400 MiB. Show replica-adjusted requested capacity separately from actual usage. | Deterministic Go vectors with unit conversion, zero use, missing requests, high spikes, mixed replicas and 7d/30d windows. |
| F19-B | An 89% series, OOM event or missing provider cannot generate an actionable reduction. Shrinking or resized filesystems give no misleading forecast. | Prometheus fixtures for gaps, resets, repeated Pod names and changing capacity. Browser tests with the provider absent and restricted. |
| F19-C | HPA conflicts and exceeded quotas block direct apply. An accepted patch preserves sidecars and unrelated fields. Actual savings require subsequent measurements. | Admission and concurrent edit tests, real resource requests in isolated K3s, before/after placement comparison and restoration of prior requests. |

**Recovery.** Discard expired advice. Review restoring the exact previous requests against the current owner, limits and admission. Retain the original evidence for comparison.

## F14 · Intelligent node maintenance and evacuation

**P0 · Large.** Extend [node scheduling](../../cluster-operations.md), F1 and disruption diagnostics. Require complete placement visibility across the affected node and possible destinations. Include storage attachments, local claims, affinity, taints, architectures, PDBs and installed Longhorn/KubeVirt evidence. Missing relevant access blocks execution. Grant node patch, `create pods/eviction` and provider-specific migration separately, disabled by default. No force deletion or host reboot.

**Contract.** `GET /operations/evacuations/preview?node=…&uid=…` returns workload groups, candidate nodes, data and downtime risks and blockers. `POST /operations/evacuations/{review,apply}` accepts start, resume, stop or return-to-service. `GET /operations/evacuations/{id}` exposes the original cordon state, exact step target, owner, observed outcome and next action. Require an unrestricted eligible administrator and durable state for writes.

- [x] **F14-A** Write `TestEvacuationFit`. Implement `planEvacuation(in evacuationInput) evacuationPlan` by excluding the source and reserving each simulated placement once. Classify DaemonSets and mirror Pods as remaining. Block unmanaged Pods, irreplaceable local storage, unavailable backup evidence for protected data and unsafe replica or VM placement. Explain single-node downtime.
- [x] **F14-B** Test `TestEvacuationBudget`. Cordon after review. Serialize one migration or policy-respecting eviction at a time with UID preconditions. Refresh disruption allowance, provider health and destination capacity between moves. Wait for the correct replacement to be Ready and attached before continuing. Pause on refusal, timeout or concurrent maintenance.
- [x] **F14-C** Test `TestEvacuationRestart`. Reconcile pending operations after interruption, verify target node readiness, application paths and storage health after maintenance, then offer a separate reviewed uncordon only for the same node cordoned by this run.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F14-A | Single-node, incompatible architecture, unschedulable storage or insufficient aggregate space produces an explicit blocker. No eviction occurs in preview. | Fake scheduler vectors, local-path and Longhorn fixture, optional provider denied, non-migratable VM, mixed worker constraints. Compare simulated placements with observed K3s results. |
| F14-B | With two replicas and one disruption allowed, a second eviction waits for readiness. Zero allowance, provider degradation or HTTP 429 pauses progress. | Disposable multi-worker cluster only. Watch PDBs, endpoint availability, replacement nodes and checksums. Qualify VM migration and Longhorn rebuilding on separate capable fixtures. |
| F14-C | A lost response never causes a second eviction of a replacement. A previously cordoned or recreated node stays untouched. Stop leaves completed moves visible. | Inject restart at each step, refresh the browser, race another operator and verify original scheduling state and retained data at cleanup. |

**Recovery.** Stop new moves, inspect actual placement and finish or recover controller-owned operations. Preserve cordon until readiness and storage checks pass. Re-enable scheduling through explicit review. Moving Pods back is a separate scheduling decision.

## Integrated acceptance

- [x] Run the focused selection below before and after implementation. Check for each named test in the verbose output. A zero-test run fails this check.

```sh
go test -race -count=1 -v ./internal/app -run '^Test(Protection|RestoreFreshTargets|Advice|Evacuation)'
(cd web && mise exec -- node --test --test-name-pattern='M6-F' tests/browser.test.mjs)
```

- [x] Run the [shared verification suite](../../development/roadmap.md#verification-for-every-feature) on one integrated revision. Record each case and environment in `docs/evidence/resilience-and-infrastructure.md`. Include full, restricted and provider-free configurations, costs, failure recovery and fixture cleanup.
- [x] Restore a fixture and verify its response, inspect advice, demonstrate a blocked evacuation, clear the blocker safely and complete maintenance. Compare endpoint availability and data checksums before and after.
- [x] Review the final diff and commit the qualification record, operator guidance and handoff with any remaining exclusions.
