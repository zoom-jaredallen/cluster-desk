# Proposed Phases 15–18

[Investment order and estimates](README.md) · [Measured baseline](evidence.md) · [Engineering standards](../engineering-standards.md)

These phases start from RC101. Each phase is independently releasable. No release number, deployment or behavior change is authorized by this plan. Use the latest verified main for implementation and retain RC101 as the comparison. Record intervening changes before measuring.

| Phase | Lead and sequence | Focused days | Demonstration |
| --- | --- | ---: | --- |
| 15 | Release coordinator and Kubernetes client maintainer. R4 and R2 can proceed independently. | 6–9 | Delay a chart fetch without changing the running pair. Reject a conflicting second page without showing a partial success. |
| 16 | Server maintainer. R3 first to establish the test pattern, then R6 and R7 independently. | 13–20 | Change one storage rule, deny a stale DNS ticket and prove a backup cannot be restored from the wrong target. |
| 17 | Web maintainer. R5 first, then R1 and R8. Recheck cold costs on the combined build. | 11–17 | Add a route rule without editing the shell. Replace the selected boot disk while the VM review is open. |
| 18 | State maintainer. R9 and R10 share the database test harness. Serialize persistence changes. | 7–12 | Reopen a large journal and recover an accepted operation with little space left. |

## Phase 15

[Implementation and verification](../phase-15-verification.md) · [RC102 publication and staged migration](../../validation.md#rc102-on-kubelab)

### R4 Flux release pairing

**Owner and dependency.** The release coordinator owns the [release procedure](../release.md) and the separate Kubelab GitOps change. Obtain the verified chart source commit, image index, platform manifests and last working pair from the [release record](../../validation.md#rc101-on-pi5-and-kubelab). The application repository can deliver the checker and fixtures independently.

1. Reproduce the history of revision 198 with old and new fixture charts that render different version markers. Delay the new source. Capture every Helm revision and Pod template, including failures.
2. Prepare an immutable, release-specific source and chart artifact while the old pair serves. Verify the ready artifact’s revision and chart content. Switch the HelmRelease to the prepared chart reference and verified digest together. Confirm the installed Flux version supports the chosen reference. A renamed source feeding a reused generated chart still needs a race test.
3. Keep the prior artifact available until health, identity, permissions and rollback are verified. Restrict Git changes to the owned release files. Never patch the live workload around Flux.

**Accept.** In an isolated Flux rehearsal, require exactly one successful upgrade, zero mismatched revisions or Pod templates, the intended platform image and unchanged grants and PVC identity. Slow, failed and wrong-revision fetches leave the old pair serving. Restart the controller between stages, reconcile twice and prove a rollback to the old pair. Compare rendered manifests, run strict validation, check Flux readiness and perform authenticated smoke tests. Mark live verification pending if only offline tests ran.

**Recover.** Before cutover, discard only the staged fixture. After cutover revert the chart reference and image together through Git. Keep the old source. Stop if either history or serving Pods show a mixed pair.

### R2 Resource page identity

**Owner and dependency.** The client maintainer owns [page transport](../../../internal/kube/clients.go), [custom decoding](../../../internal/modules/custom_page.go) and [projection](../../../internal/modules/reader.go). Inventory every caller and the metadata actually available from discovery, signed viewers and built-in resource definitions.

1. Turn both [page probes](evidence.md#local-probes) into failing tests. Add a valid nonstandard list kind and a divergent item on page two. Identify which callers legitimately receive omitted item metadata.
2. Preserve the envelope on both decode paths. Validate version, allowed list kinds and any supplied item identity before projection. Make list-kind exceptions explicit in trusted configuration. Do not assume discovery supplies every custom list kind. Fail closed on unknown contracts and avoid adding CRD read privileges.
3. Keep exact-case handling, namespace checks and current limits. Narrow the transport options to the supported selectors, cursor and limit after checking all callers.

**Accept.** Valid rows and cursors match RC101 including the name-filtered certificate path. Wrong group, version, kind, conflicting item, duplicate identity fields, repeated cursor, oversized page, truncated input or cancellation yields no misleading success. Never display rows from a rejected resource. Preserve optional-resource warnings. Compare upstream call counts, bounds and allocations on typed and fallback pages. Run Go tests for kube, modules, projection and inventory, plus existing viewer browser tests and `BenchmarkListPage`.

**Recover.** Revert transport changes separately if necessary. Keep any independently verified rejection checks. Disable an affected optional viewer if its identity cannot be established. Document the compatibility boundary before rollout.

## Phase 16

[Baseline and fixtures](../phase-16-baseline.md) · [Local verification and recovery](../phase-16-verification.md)

### R3 Application assessment

**Owner and dependency.** The application maintainer owns [assessment](../../../internal/app/application_evidence.go). Capture existing error precedence, evidence keys, digest inputs and read order before extraction. Reuse Phase 15 page behavior where applicable.

1. Build a decision table for a retained claim, delayed binding and a StatefulSet template. Include an apparently healthy controller with a replaced claim, a denied quota read and an unavailable storage class.
2. Move storage decisions into pure helpers over typed observations. Keep live reads, cancellation and early exits in the coordinator. Pass explicit outcomes for blocked, unverified and missing input. Never reuse a review result to authorize apply.
3. Compare response fields, evidence digests, status, first reason and ordered Kubernetes calls against the parent. Keep a focused fixture for each ordinary and contradictory case.

**Accept.** The coordinator falls from 200 cognitive points to at most 100, with no new helper above 50. Demonstrate a changed claim rule with one domain edit and fixture. Preserve unknowns and stale-identity blocks with zero unintended writes. Test review and recheck, cancellation, quota, claim replacement, template adoption and denied reads. Keep the heavy placement fixture at two LISTs for 500 Pods and three for 501, within 10% of paired parent allocation and latency measurements. Check Marketplace setup and Discover.

**Recover.** Revert each extracted decision together with its caller if ordering or evidence differs. Retain the characterization tests. A newly discovered decision error needs its own regression and review.

### R6 DNS operations

**Owner and dependency.** DNS maintainer, using [Phase 13 route tests](../phase-13-verification.md) and the existing [DNS handler](../../../internal/app/dns.go). Freeze the nine method/path registrations, including both setup aliases. Keep setup grants separate.

1. Capture the administrator, scoped reader, denied, Git-managed and direct-write outcomes at the HTTP boundary. Include malformed input, timeout, missing provider and rate limits.
2. Separate scoped reads and lookup from review and execution. Preserve the point where input is decoded, the actor-bound ticket is taken, the digest is recomputed and the audit is emitted. Centralize only identical error mapping.
3. Compare ordered provider calls and sanitized audit fields in fixtures. Include wrong actor, wrong confirmation, replay, expiry, changed destination and revoked permission between review and apply.

**Accept.** Every method has an allow and deny case where applicable. A denied request makes zero provider mutations. A successful direct apply makes exactly the intended mutation once. Git review cannot silently become a direct write. Preserve route matrix, error codes, audit redaction and lookup throttling. Run DNS tests, race tests for concurrent redemption and offline DNS browser journeys. Report coverage over the original operation family after moving code.

**Recover.** Revert operations separately. Preserve distinct grant stores and require fresh review for uncertain submissions. Never automatically replay a write.

### R7 Longhorn recovery

**Owner and dependency.** Storage maintainer, using the [Longhorn planner](../../../internal/app/longhorn_change.go) and existing [change tests](../../../internal/app/longhorn_workspace_test.go). Reuse the R3 fixture approach. Keep task observation and controller versions unchanged.

1. Characterize the backup target, volume and backup cases in the resolver. Record allowed fields, relevant identity versions and exact proposed operations with sensitive values redacted.
2. Extract target availability and action-specific decisions. Keep fresh reads, review binding and execution at the existing boundary. Isolate reveal, standby, restore and delete. Ensure a rejected decision cannot leave a partially populated write plan.
3. Exercise incomplete data, reused volume name, invalid backup location, unavailable target, stale version, in-progress deletion, failed admission and interrupted task recovery.

**Accept.** One fixture per permitted action and its denial, identical accepted payloads including unknown fields that must survive, no new requests or writes on denial, and no backup URL in ordinary logs. Compare planned and actual requests using a fake controller. Run storage and Longhorn Go tests, race checks and recovery browser cases. Any live restore uses newly created disposable data and verifies restored content.

**Recover.** Revert the planner and caller together. Continue observation of any submitted task by identity. Never retry delete or restore based solely on a timeout.

## Phase 17

### R5 Cold delivery

**Owner and dependency.** The web maintainer owns measurements and imports. Use the [six-route baseline](evidence.md#frontend) and [lifecycle checks](../../../web/tests/offline/shell-lifecycle.suite.mjs) before editing shared code.

1. Trace the unique initial script and stylesheet files back to their importers. Separate shared React and shell cost from workspace registration, editor and operation code. Measure the first interaction that would need each deferred component.
2. Trial one low-frequency dependency at a time. Prefer dropping unnecessary static imports or reusing an existing lazy boundary. Keep host initialization, CDI identity, certificate ABI compatibility and fallback handling intact.
3. Rebuild from the lockfile after R1 and R8. Check initial load, the first deferred action, chunk failure and recovery after a version change.

**Accept.** Target at most 148,500 gzip bytes for Dashboard, 247,500 for Virtual machines and 202,950 for Certificates. Hold initial files at or below 6, 26 and 9 respectively. Keep all Marketplace budgets and preserve Discover visually. No extra API requests, failed chunks, loading loops or repeatable first-action p95 increase above 10%. Keep existing hard limits even if a target is missed.

**Recover.** Revert the individual import change if the first action becomes slower or loses recovery. If the margin cannot be earned, record that result and require byte-neutral implementation of remaining pilots.

### R1 Networking routes

**Owner and dependency.** Web maintainer, after R5. Use the [Operations pattern](../../../web/src/console-routes.ts) and compare against the [current shell](../../../web/src/main.tsx). Coordinate with R6 on permission fixtures. The server retains authority.

1. Freeze a matrix for DNS, Ingress and LoadBalancer that covers disabled features, scoped readers, direct bookmarks, details, refresh, navigation back, same-name resources in different namespaces and session expiry.
2. Move eligibility, scope reset, inventory policy, detail labels, refresh ownership and lazy screen selection into typed route definitions. Keep shared chrome and the session boundary in the shell. Do not force unrelated certificate behavior into a generic abstraction.
3. Repeat the [Phase 14 exercise](../phase-14-exercises.md) with an existing networking route. Change a refresh or detail rule through one entry. Record the number of shared files touched.

**Accept.** Zero edits to the shell for that exercise. One refresh owner per page, no unexpected inventory reads, stale cross-scope detail or new runtime cycle. Match the parent’s method, path, scope, counts and write order for each scenario. Test keyboard focus, session downgrade, offline recovery and failed imports. Report complexity of the shell and new components together. Reject a move that only relocates the same branch chain.

**Recover.** Migrate and revert one route at a time. Restore its original flags and mount keys together. Re-run bookmark and denied-read cases.

### R8 VM placement

**Owner and dependency.** VM maintainer after the R5 baseline. Keep [CreateVM](../../../web/src/create-vm.tsx) responsible for data acquisition and focus. Preserve the existing create contract and live admission checks.

1. Capture payloads and disabled reasons for imported disk, installer and first boot. Cover mixed architectures, unknown or delayed topology, mismatched boot and target volumes, changed profile and user-selected placement.
2. Derive available hosts, architecture, selected type and blocking reasons from immutable inputs in a pure TypeScript function. Keep explicit choices only while the same scope and identities remain eligible.
3. Change namespace, disk UID and host availability while the review is open. Verify no stale selection survives and no automatic submission occurs.

**Accept.** Table-driven tests run without React. [Browser fixtures](../../../web/tests/offline/vm-builder.suite.mjs) preserve exact accepted payloads and reviewed identity. A same-name replacement requires a fresh review. Check pending topology, cancellation, back navigation, keyboard order, both architectures in fixtures and the R5 budgets. Report live architecture coverage separately.

**Recover.** Revert the decision helper and form wiring as one change. Keep stale-identity tests. Never retry creation automatically.

## Phase 18

### R9 Backup status

**Owner and dependency.** Backup maintainer, using the [summary and journal](../../../internal/app/desk_remote.go), [Phase 14 controls](../phase-14-verification.md) and the [forced-miss benchmark](evidence.md#local-probes).

1. Check in paired hit, miss and reopen benchmarks with 100, 10,001 and 87,600 entries. Measure actual hit frequency during synthetic sync and polling. Separate hashing, decoding, receipt checks, durable bytes and live heap.
2. Trial a read-only status projection from the same committed record on a miss. First prove equivalent validation of malformed ownership, tags and interrupted receipts. A fast parser that silently ignores corrupt data fails the gate.
3. Retain the current format and transaction boundary. Compare failed commits, rollback, busy state, concurrent readers, destination changes, cancellation, caller mutation and recovery after restart. Consider a new durable index only in a separate design with migration and downgrade tests.

**Accept or stop.** Target below 1,000,000 B/op on the large miss and at most 18 allocations on every warm poll. Keep large sync at or below 300,000,000 B/op and small sync within 5% of the parent. No new durable writes or remote requests, no change to ownership or pruning, no repeatable slowdown above 10%. Run the race detector, malformed journal tests and paired S3 fixtures. If misses are negligible or validation cannot be preserved, keep the tests and stop.

**Recover.** Revert the read optimization and reopen the unchanged journal. Confirm identical status, verification results and retained ownership before allowing cleanup.

### R10 Promotion journal

**Owner and dependency.** State maintainer after the persistence harness is stable. Use the [receipt contract](../../multi-cluster-management.md), [reservation and save logic](../../../internal/app/promotion_steps.go) and [growth experiment](evidence.md#promotion-history). Keep writes opt-in.

1. Add a repeatable diagnostic that measures record and head bytes, database growth and free space at 10, 100 and 1,000 operations. Use the existing restart fixture. Keep raw receipts, identities and tokens out of reports. Run diagnostics on demand with bounded work.
2. Estimate room for the largest supported outstanding observation and reversal link under concurrent admissions. Treat file growth and free space separately. If evidence supports it, check headroom before accepting new work while preserving observation and recovery of existing work. Document the limits of any estimate and handle actual write failure independently.
3. Inject space or commit failures before reservation, after admission and during reversal. Reopen, reconcile by original ID and verify the original and reversal remain linked. Test scope isolation, repeated submissions, concurrent attempts, an expired review and the 128-review limit.

**Accept.** No upstream submission after failed reservation. No second submission after uncertain acknowledgement. No receipt removal, loss of history, new periodic scans or writes on repeated reads. Demonstrate 25 reads each of the oldest and newest records after nine reopens. Provide a recovery procedure for the entire database, since the portable settings archive excludes these records. Keep the diagnostic alone if an admission threshold cannot be justified.

**Recover.** Revert any experimental admission policy. Keep promotion writes disabled when capacity is uncertain. Preserve the database and reconcile outstanding IDs before resuming. Never clear the journal as a recovery step.

## Shared exit checks

- Start each item with a failing regression or a measured control. Use separate commits for behavior, tests and optional optimizations where they can safely stand alone. Record the parent, candidate, fixture, count, cost and failure cases. Keep the [quality gates](../engineering-review/roadmap.md#quality-gates) and [performance budgets](../performance-budgets.md).
- Run focused tests, then the [combined development suite](../testing.md) including race, vet, contracts, build, browser and chart checks. Review dependencies, client generation, redaction, cancellation, audit continuity and failed requests. For performance claims use nine matched alternating rounds against the parent with RC101 as the historical control. Retain outliers and report estimates separately.
- For web changes test desktop and mobile in both themes, keyboard navigation, zoom, a wide desktop and a screen reader. Use Chromium and Firefox for affected journeys. Preserve the illustrated Marketplace home. Significant workflow changes follow the [design process](../../../DESIGN.md#design-review).
- Record a changed-file exercise, score movements with evidence, skipped tests, deployment dependencies and recovery instructions in the handoff. Integrate only after checking hosted results for the exact candidate. A failed experiment can close with a documented rejection and retained tests.
- For authorized lab work follow the [target checks](../lab-environments.md) and [release procedure](../release.md). Isolate test resources, confirm platform and placement, and verify cleanup. For a runtime candidate repeat Pi5 endurance at the same cadence, including reconnect and scoped workload tails. Keep the two-hour working set below 192 MiB and median growth at most 16 MiB. Report any untested architecture or external service.
