# Ten changes worth making

[Priority calculation](README.md#investment-order) · [Scorecard](scorecard.md) · [Measurements](evidence.md) · [Delivery sequence](roadmap.md)

These are proposals. Each rating covers the affected decision or workflow on the [scorecard scale](scorecard.md). The estimates include tests and review. M means 2–3 days and L means 3–8 days with a cross-cutting change or new fixtures. Impact confidence describes the forecast. All counts refer to the reviewed revision. The diagrams show who would own a decision. Proposed filenames illustrate boundaries.

## R1

### Give each console route one owner for data and refresh

**6 → 8 · L · 5–7 days · High regression risk · High confidence in locality, medium in request savings**

[`web/src/main.tsx:330`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L330) contains a 1,715-line Console with 117 direct page comparisons (120 in the file). Inventory has 14 exclusions at [`web/src/main.tsx:523`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L523). Toolbar refresh has another list at [`web/src/main.tsx:1042`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L1042). Rendering begins its own decisions at [`web/src/main.tsx:1316`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L1316). Operations membership lives in [`web/src/use-console-navigation.ts:43`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/use-console-navigation.ts#L43). Moving individual JSX blocks would leave the cost of adding a page unchanged.

**Before** · Navigation → inventory exclusions → refresh exclusions → screen selection<br>
**After** · Typed route entry → shell reads policy → lazy screen

The shell owner should first snapshot current behavior, including exceptions. Introduce a typed `console-routes.ts` entry for each Operations route, declaring scope, inventory needs, refresh owner and loader. Let existing navigation and inventory hooks consume that entry. Keep screen implementation behind a lazy import. Keep permissions on the server. Delete the corresponding negative checks once all consumers read the entry. Avoid a generic plugin framework or an eager barrel of every screen.

**Acceptance.** One policy edit for a new pilot route instead of checking four decision sites. Every pilot route declares a refresh owner. No unexpected inventory calls on first load, back, role or namespace change, offline resume, disabled feature or deep link. Compare request traces in `routing-regressions.browser.mjs`, `shell-lifecycle.mjs` and `performance.mjs`, including both themes and narrow layouts. Stay under all gzip limits. A 5–10 kB reduction is a stretch experiment only if the import graph identifies deferrable code.

**Dependency and recovery.** Capture R3 and R4 inventories first. Migrate one family per change. Revert that family's entry and consumers together on any request, identity or loading regression.

## R2

### Make server route policy explicit at registration

**6 → 8 · L · 4–7 days · High risk · High confidence in locality**

[`internal/app/app.go:124`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L124) spans 697 lines through line 820. [`internal/app/app.go:155`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L155) combines a route's access, cache, timeout, invalidation and audit decisions. [`internal/app/activity.go:249`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/activity.go#L249) separately translates route patterns to actions. The Go analyzer scores Handler at 159 cyclomatic and 318 cognitive, including nested handlers. A new endpoint can be reachable before all related decisions are reviewed.

**Before** · Handler closure + suffix rules + action string matching<br>
**After** · Domain registrar → explicit policy → existing guard chain

The server integrator should start with the pattern at [`internal/app/app.go:240`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L240). Extract one cohesive registrar, then a second to validate the interface. Give each route an explicit method, pattern, scope, mutation classification, timeout/stream class, cache behavior and audit label. Keep one common executor and fail closed on an unknown class. Reuse permission parity tests. Avoid introducing another route generator or moving authorization into the UI.

**Acceptance.** Snapshot every method and pattern with its observable policy before extraction. Require no additions, disappearances or changes outside the approved diff. Test GET/HEAD, denied access, session expiry, stale revisions, read-only mode, audit redaction, cancellation, cache invalidation and streaming. Aim for ≥20% lower Handler complexity (≤127) without a new oversized dispatcher. Two migrated families must no longer edit scattered policy lists. A score drop alone earns no credit.

**Dependency and recovery.** R3 plus a golden route matrix. Coordinate R10 through the same integrator. Revert each registrar as a unit if a denied route becomes reachable, a stream changes or any snapshot drifts.

## R3

### Give local and continuous verification the same offline suite

**5 → 8 · M · 2–3 days · Low risk · High confidence**

`Makefile:44` and `Makefile:81` include updater tests and vet plus chart rejection cases in [`scripts/test-console-updates.sh:7`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/scripts/test-console-updates.sh#L7). The native build in `Dockerfile:7` and [`.github/workflows/verify.yml:69`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/.github/workflows/verify.yml#L69) covers root and MCP separately. The updater has its own Go module. Root traversal misses it. CI discovers 34 Marketplace tests at [`.github/workflows/verify.yml:33`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/.github/workflows/verify.yml#L33). Local `verify-development` lacks that discovery. Neither entry point includes the three tests at [`scripts/endurance/test_gate.py:31`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/scripts/endurance/test_gate.py#L31).

**Before** · Local list and workflow list evolve separately<br>
**After** · One offline suite manifest → local target and CI jobs

The build owner should extract shared named Make targets. Keep architecture-specific race runs, publishing and live checks separate. Record the expanded suite identifiers and compare local and CI sets after platform exclusions. Reuse the existing scripts. A second handwritten checklist would reproduce the drift.

**Acceptance.** Zero unexplained suite differences. Both paths exercise the updater's three tests and vet, Helm negative cases, 34 Marketplace and three existing endurance cases plus R5 additions. In an isolated fixture, force a failure in each newly covered group and prove both entry points fail. Baseline each job's wall time and avoid duplicate browser builds.

**Dependency and recovery.** Start here. Restore the old entry points if runner setup fails, keep the extra targets callable and report any gap explicitly. No release permissions or new cluster credentials are required.

## R4

### Separate browser fixtures from suite registration

**6 → 8 · L · 5–7 days · Medium risk · High confidence in change cost, low in speed**

[`web/tests/browser.test.mjs:11`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/tests/browser.test.mjs#L11) contains browser startup and interception. A single 16,047-line file includes domain fixtures near lines 3,055, 6,175 and 9,478 plus registration at [`web/tests/browser.test.mjs:15983`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/tests/browser.test.mjs#L15983). It held 335 of 587 literal .route( calls across web/tests MJS files and changed in 16 of the last 100 non-merge commits. Five small changes primarily wired suites into the runner, including [certificate](https://github.com/zoom-jaredallen/cluster-desk/commit/5ebd326) and [storage](https://github.com/zoom-jaredallen/cluster-desk/commit/48a02d6) regressions. The RC99 UI job took about 20 minutes.

**Before** · One entry point owns transport, scenario state and all suite imports<br>
**After** · Offline runner → isolated per-test fixture → domain scenarios

The QA owner should extract network denial, lifecycle and per-page state first. Move two domains, then the remaining shared fixture blocks. Discover only files in an explicitly designated offline directory. Never glob all MJS files. Keep live, destructive and special runners opt-in. Compare stable case IDs before considering two balanced workers. Avoid shared mutable seed objects.

**Acceptance.** Identical case names, counts, skip reasons and request denials in serial and randomized runs. A new offline suite needs zero edits to the runner. Cut the entry point below 4,000 lines without a new shared monolith. Test cancellation, route ordering, per-case teardown, unexpected external requests and at least five repeat runs. Only keep sharding if median wall time improves ≥20% with no increase in retries or missing cases. Extraction alone carries no speed promise.

**Dependency and recovery.** R3 establishes the manifest. Keep a single serial invocation as fallback. Revert discovery or worker changes independently of the extracted fixtures.

## R5

### Make the endurance verifier reproduce the retained baseline

**6 → 9 · L · 3–5 days · Medium risk · High confidence**

[`scripts/endurance/gate.py:23`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/scripts/endurance/gate.py#L23) requires exactly six ready Pods. [`docs/development/testing.md:107`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/docs/development/testing.md#L107) records the seven-Pod observer for revision 47. A disposable fixture with all expected identities made consistent at seven fails with `unhealthy baseline`. Historical results used the matching observer. This is a reproducibility gap in the checked-in tool.

**Before** · Implicit six-Pod assumption → reject valid seven-Pod evidence<br>
**After** · Explicit reviewed topology + observer schema → exact checks

The qualification owner should version a small, non-secret topology description. Require an independently selected expected set and build, never derive the accepted count from the samples under test. Retain the legacy six-Pod mode for legacy evidence. Validate complete identities, counters and timestamps at the documented cadence. Keep all health, authentication, growth and resource limits.

**Acceptance.** Both known-good topologies pass offline. Fail an unknown topology, duplicated/missing/replaced Pod, wrong target, mismatched build, restart, gap, reset, late sample, missing authentication and a threshold breach. Test 241 samples, 25 probe pairs and 20 complete cycles. Replay sanitized retained evidence where available. Mark a topology unqualified until its observer is independently verified.

**Dependency and recovery.** R3 can integrate the tests in parallel. Keep the prior verifier with its evidence. If the match fails, withhold the comparison and use the independently verified matching observer. Never relax identity checks.

## R6

### Build one validated inventory for remote backups

**7 → 9 · L · 5–8 days · High data risk · Medium confidence in allocation savings**

[`internal/app/desk_s3.go:128`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/desk_s3.go#L128) accumulates objects plus duplicate and token tracking. [`internal/app/desk_remote.go:372`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/desk_remote.go#L372) constructs another map before reconciliation. The 87,600-object fixture allocated 333,323,074 bytes per forced sync. The SDK's XML work is substantial. The size of removable overlap is unproven.

**Before** · SDK pages → complete slice + seen set → second map → decision<br>
**After** · SDK pages → validated inventory → completeness check → decision

The backup owner should prototype an internal page visitor or an inventory builder behind the bucket adapter. Preserve SDK decoding, duplicate checking for every relevant key, continuation limits and status handling. Never let the callback trigger retention. Commit decisions only at the same verified completeness boundary as today. A disk-backed index adds writes and recovery obligations. Consider it only if measurements show the one-map design falls short.

**Acceptance.** Target 10–20% less allocation traffic at 87,600 (about 33–67 MB per operation), with ≤300 MB/op as the trial threshold. Measure peak live heap separately. Keep the 10,001 case within 5% of baseline and warm polls at 18 allocations under the same harness. Verify duplicate and looping pages, overflow, interruption, wrong tags, destination changes, upload receipts before verification, restarts, foreign objects and zero deletions or ownership revocations from incomplete evidence. Compare actual list/upload/download counts. No claim of equivalent RSS savings.

**Dependency and recovery.** Require R3, R5 and the allocation baseline. Keep the existing journal format. Discard the prototype if it fails safety or gives negligible benefit. Revert the adapter and caller together. Never roll back by deleting receipts.

## R7

### Check all claims against one recovery evidence snapshot

**6 → 8 · L · 4–7 days · High risk · High confidence in scan count**

[`internal/app/workload_protection_operations.go:300`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/workload_protection_operations.go#L300) scans the receipt prefix for one claim. [`internal/app/image_update_execute.go:271`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/image_update_execute.go#L271) and [`internal/app/stack_steps.go:449`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/stack_steps.go#L449) consume this decision. The same file also handles journal admission at line 242, HTTP at 325 and execution after 522. The cap of 256 limits absolute cost. A one-claim operation gains little.

**Before** · Each claim → full receipt scan → yes/no<br>
**After** · One review snapshot → verified claim set → per-claim decision

The recovery owner should isolate a typed journal read that accepts cluster, namespace UID, workload UID, generation, requested claims and one observation time. Keep the existing restore, completed-state, byte, rehearsal, point and age checks. A read failure yields no verified evidence. Refresh independently on apply and at subsequent safety decisions. Never cache authorization across requests. Avoid a persistent index until scan costs justify migration.

**Acceptance.** With eight claims against 256 records, reduce the upper bound from 2,048 to 256 record visits per decision (87.5%). That is a model, not measured latency. Count visits in 1/8/32-claim fixtures and benchmark CPU and bytes. Compare results to the old predicate for stale, future, corrupt, replaced, wrong-generation and mixed-scope records, and for evidence expiring between review and apply. Fail closed under concurrent updates.

**Dependency and recovery.** Capture predicate parity after R3. Can run alongside R2 outside shared registration files. Revert the callers and read helper together. Keep the existing journal and recovery capacity unchanged.

## R8

### Put uncertain settings writes behind one recovery workflow

**6 → 8 · L · 4–6 days · High risk · High confidence in testability**

[`web/src/desk-settings.tsx:572`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/desk-settings.tsx#L572) mixes administration UI with policy reconciliation, save, backup, restore, review tickets and invalidation. At [`web/src/desk-settings.tsx:619`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/desk-settings.tsx#L619) the meaning of the next action depends on several flags. The current readback protection is valuable. Reducing the number of visual controls would leave the underlying complexity.

**Before** · Callback flags → branch on draft, review, restore and network state<br>
**After** · Explicit transition → one effect → readback outcome → view

The settings owner should extract a pure transition function into `settings-workflow.ts` with typed events. For example a lost policy response moves from submitting to checking, then matched, unchanged, conflict or still unknown. Keep backup and restore outcomes distinct. Use the existing single-attempt transport where compatible. Keep file handles, focus and confirmation in the component. Do not persist tickets or introduce a general state-machine library.

**Acceptance.** Exactly one mutation per confirmation, no automatic replay, explicit outcomes for each response and no lost local edits. Drive a table of transition tests for timeout, failed readback, 409, changed draft, wrong revision, consumed ticket, logout and late response. Extend the restore case at [`web/tests/browser.test.mjs:9587`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/tests/browser.test.mjs#L9587). Verify keyboard focus, narrow and wide layouts and both themes. Target zero UI-owned reconciliation branches after extraction.

**Dependency and recovery.** R4 captures the current outcomes first. Coordinate changes to shell navigation with R1. Revert the controller and view as one unit. After an uncertain result require readback before another attempt.

## R9

### Avoid work for closed table filters

**7 → 9 · M · 2–3 days · Low risk · High confidence in operation count**

[`web/src/resource-table.tsx:733`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/resource-table.tsx#L733) filters all options before checking whether the picker is open. Count and facet projections at [`web/src/resource-table.tsx:302`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/resource-table.tsx#L302) and [`web/src/resource-table.tsx:345`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/resource-table.tsx#L345) depend on selector identity. Of 61 `useRows` calls across 35 TSX files, Dashboard hosts are the existing stable-selector example at [`web/src/dashboard.tsx:26`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/dashboard.tsx#L26).

**Before** · Parent render → normalize and filter every option → closed trigger<br>
**After** · Trigger only → open drawer → query-dependent matches

The web component owner should move matching into open content, normalize the query once and reuse all options for a blank query. Preserve the selected label. Adopt stable selectors in one inventory only after proving unchanged inputs. Avoid blanket memoization because stale closures and retained arrays can cost more than the calculation.

**Acceptance.** Remove the 5,000 filter conversions per closed 5,000-option render, excluding the current label. Instrument display and selector calls. Test open/close, blank and nonblank search, IME, Escape, focus return, changing rows, retained filters and pagination. Add a high-cardinality fixture alongside [`web/tests/performance.mjs:575`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/tests/performance.mjs#L575). Keep Dashboard p95 within 10% on matched repeated runs and all bundle checks green. Dashboard's existing profile does not exercise this case.

**Dependency and recovery.** Use R4 fixtures. Revert memoization separately from lazy filtering if retained state grows or a label becomes stale.

## R10

### Record failed JSON delivery without changing the operation result

**7 → 9 · M · 2–3 days · Medium risk · High confidence in diagnostic coverage**

[`internal/app/app.go:68`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L68) writes status and discards the encoder error. A scan found 228 statement-level calls to `output` across 103 production files. [`internal/app/activity.go:198`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/activity.go#L198) observes the HTTP decision. A successful operation can therefore have an unsuccessful response delivery. No production error rate was measured.

**Before** · Commit status → encode → discard error<br>
**After** · Commit status → encode once → bounded delivery signal on failure

The server integrator should attach a request-scoped observer at the existing response boundary. Distinguish cancellation, encoding and write failure where reliable. Preserve the original decision, audit subject and request ID. Use a bounded counter or sampled structured event without URLs, raw errors, bodies, credentials or high-cardinality metric labels. Keep streaming and upgrade paths outside this helper. Avoid buffering every response or adding a logger per handler.

**Acceptance.** A failing writer, unsupported JSON value and canceled connection each produce the expected signal exactly once. A normal response produces none. No duplicate headers, retries, second mutation or change to existing error envelopes. Check redaction, missing ID, streaming, flushing and hijacking. Compare success-path allocations. Target zero new allocations on the normal path.

**Dependency and recovery.** Use R2's route matrix and one integrator for `app.go`. Revert the observer without changing response status, journal entries or the underlying operation.
