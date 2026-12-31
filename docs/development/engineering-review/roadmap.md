# Refactoring roadmap · Phases 11–14

[Review](README.md) · [Ten detailed work items](findings.md) · [Scorecard](scorecard.md) · [Measurements](evidence.md)

**[Phase 11](../phase-11-verification.md) and [Phase 12](../phase-12-verification.md) are on main. [Phase 13](../phase-13-verification.md) joined them in [RC100](../../validation.md#rc100-on-pi5-and-kubelab). [Phase 14](../phase-14-verification.md) shipped in [RC101](../../validation.md#rc101-on-pi5-and-kubelab).** Each phase should produce a releasable checkpoint with unchanged user behavior, supported wire formats and on-disk recovery semantics. A checkpoint does not authorize publication or rollout. Keep unrelated feature development independent. Never use a target score as a reason to weaken a check.

| Phase | Outcome | Work | Added effort | Cumulative days | Target /100 |
| --- | --- | --- | ---: | ---: | ---: |
| Baseline | RC99 code at ca60388 | Review | — | 0 | 70.8 assessed |
| 11 | Trustworthy checks | R3, R5, unused bindings, baseline tooling | 7–11 | 7–11 | 72.4 |
| 12 | Local changes to screens and tests | R4, R1, R8 | 16–23 | 23–34 | 77.1 |
| 13 | Explicit server boundaries | R2, R7, R10 | 11–19 | 34–53 | 82.0 |
| 14 | Lower measured resource costs | R6, R9, qualification | 9–14 | 43–67 | 84.7 |

Estimates are engineer-days for an experienced contributor including focused tests. Shared baseline, instrumentation, cleanup, integration, review and qualification add 2–3, 2–3, 1–2 and 2–3 days respectively. No allowance for external approvals, release windows, unresolved environment issues or a second architecture redesign. Allow the two-hour observation window separately. Potential parallelism reduces elapsed time only.

## Phase 11 · Make results reproducible

**First change.** Add failing tests for a valid seven-Pod topology and for missing suite coverage. Do this before changing verification. Agree on an expected identity manifest, scope of offline tests, result schema, redaction and the six [change exercises](evidence.md#repeatable-change-exercises).

1. **Build owner, [R3](findings.md#r3).** Own Makefile and workflow edits. Export comparable suite names, normalize platform-specific cases, and run Marketplace, updater, Helm rejection and observer cases locally and in CI. Keep separate architecture-specific checks.
2. **Qualification owner, [R5](findings.md#r5).** In parallel own scripts/endurance and its fixtures. Add independently selected six- and seven-Pod schemas and negative tests for each invariant. Version expected topology with sanitized examples. The build owner wires their checks into CI.
3. **Integrator.** Remove the seven confirmed unused bindings in an isolated patch. Verify side effects, compiler, browser budgets and generated-client cleanliness. Record pinned analysis commands and exclusions. Capture a machine-readable baseline artifact with revision, source set, tool versions and benchmark samples. Keep raw diagnostics private.

**Exit.** Compare suite manifests, force a failure per new group and verify detection. Pass both valid topology fixtures and fail all corrupt variants. Re-run all nine gate measurements below or mark a gate pending with an owner and reason. Require zero unused-binding diagnostics. No API, RBAC, database or runtime behavior changes.

**Recovery.** Revert each build or verifier change separately. Keep prior evidence and a serial offline run path. Withhold any unmatched topology result. Do not reinterpret a prior pass using new relaxed assumptions.

## Phase 12 · Make one feature change local

**Prerequisites.** Phase 11 suite parity, a captured list of browser case IDs, route/request snapshots and bundle measurements. Establish the route interface and state-machine events with examples before any parallel writers start.

1. **QA owner, [R4](findings.md#r4).** Extract offline transport and isolated state, then domain fixtures. Demonstrate case parity in serial before testing balanced shards. Reserve the shared runner for this owner.
2. **Shell owner, [R1](findings.md#r1).** In parallel map Operations routes to scope, loader and refresh owner. Compare legacy and candidate policies in tests. Migrate in small groups, removing corresponding exclusions. Keep eager dependencies out. Only the integrator changes shared imports or navigation bindings.
3. **Settings owner, [R8](findings.md#r8).** After the restore fixture is stable, extract policy readback transitions, then backup and restore outcomes. Test all effect counts independently of rendering. Retain workflow-specific confirmation, focus, revision checks and local edits.
4. **Optional reuse pilot within the allowance.** Compare the three tab behaviors in deployment-workspace, namespace-profiles and application-lifecycle. Extract key movement only if it removes independent changes. Otherwise leave the domain-specific code in place and record why.

**Exit.** Zero missing tests or accidental live requests. Adding a pilot route needs one policy edit and adding a suite needs no runner edit. One mutation per confirmation. Verify deep links, role and scope changes, disabled modules, offline recovery, stale tickets, keyboard and focus. Check light and dark at 320/390, 1,440 and a wide desktop in a real browser. Run the repository browser suite, focused Firefox cases under the managed wrapper where supported and existing bundle checks. Inspect console errors and failed requests. Recheck Discover and Quickstart.

**Recovery.** Keep serial registration available until parity is demonstrated. Revert a route family or settings transition and its consumers together. An ambiguous settings result always requires readback. No data repair should be necessary.

## Phase 13 · Separate server policy from domain work

See the [implementation plan](../phase-13-plan.md) and [verification results](../phase-13-verification.md). The two pilot registrars cover workload proposals and load balancers.

**Prerequisites.** Phase 11 checks and Phase 12 client traces. The server owner defines a route policy matrix and an independent denied-operation corpus. The recovery owner defines the claim snapshot boundary. Prove behavior under missing optional controllers.

1. **Server integrator, [R2](findings.md#r2).** Capture all patterns, verbs, permissions, timeout classes, invalidation and audit behavior. Extract two domain registrars using the existing executor. Keep any remaining routes on the same guard chain. Own app.go and shared Activity registration.
2. **Recovery owner, [R7](findings.md#r7).** In parallel isolate receipt verification behind one scoped read. Compare every predicate with the old implementation. Test bounds and re-read evidence at apply. No new persistent index or background worker.
3. **Server integrator, [R10](findings.md#r10).** After route parity, add bounded delivery failure reporting. Verify JSON, binary, upgraded and streaming paths. Preserve the distinction between the outcome of the operation and delivery of the response.

**Exit.** No route matrix drift, unknown policy fails closed, no duplicated action labels, no altered authorization or cache identity. Compare generated contracts and run compatibility, race, vet, concurrency, interruption and restart tests. One receipt traversal per scoped decision, fresh at apply. One sanitized event per simulated failed delivery and none on success. No new request, storage or success-path allocation cost.

**Recovery.** Revert the observer, registrar or read strategy independently. Re-run denial, mutation, recovery and streaming fixtures. If any caller scope leaks or retention predicate changes, stop qualification immediately and restore the preceding verified build through the normal release process.

## Phase 14 · Optimize only measured work

See the [plan](../phase-14-plan.md), [results](../phase-14-verification.md), [six exercises](../phase-14-exercises.md) and [assessed scores](scorecard.md#phase-14-assessment).

**Prerequisites.** Phases 11–13 and fresh same-revision profiles. Compare paired runs against both the immediate parent and the original RC99 fixtures. Earlier Phase 9 and 10 improvements must remain intact.

1. **Backup owner, [R6](findings.md#r6).** Time-box the inventory prototype. Start with 10,001 objects, then 87,600, duplicate pages, overflow and interruption. Measure bytes allocated, peak live heap, CPU, page count, writes and ownership after restart. Keep SDK parsing and the receipt order. Stop if savings depend on weakening completeness or adding persistent writes.
2. **Web owner, [R9](findings.md#r9).** In parallel add closed-picker counters and one immutable-selector pilot. Compare cold, open, blank-query and filtered interactions. Check IME input, focus, stale props, totals, paging and hidden views. Repeat the Dashboard and Marketplace profiles.
3. **Integrator and QA owner.** Re-run the six change exercises. Review each gate, record actual changes in the scorecard and identify remaining unknowns. Run the standard verification suite after integration. For an authorized release only, the release coordinator may use the matched Pi protocol below.

**Exit.** ≤300 MB/op for the largest sync, no more than 5% regression for the smaller one, unchanged remote operations and no unsafe deletion in any failure case. Zero closed-picker filtering conversions and no Dashboard p95 regression beyond the agreed matched-run tolerance. If an experiment misses its target, revert it and record the negative result. Mark that objective unmet. Ship other independent changes only if their own checks pass.

**Recovery.** Revert one optimization at a time with no storage migration. For a deployed candidate follow the [release runbook](../release.md), preserve the journal and use the immediate pre-rollout revision. Use revision 47 only as the performance reference.

## Quality gates

These are **proposed additions and extensions**. Existing limits remain enforceable today. Begin new noisy measurements in report-only mode. Pin tool versions and a reviewed baseline artifact. Compare merge-base and candidate on identical inputs. Ratchet accepted improvements after a green run. Require an explicit owner, expiry, reason and replacement test for an exception. Never automatically refresh a baseline after a failure.

| Gate and owner | Starting evidence | Rule and timing |
| --- | --- | --- |
| G1 · Unused code · web/build | Seven TS diagnostics. 19 public-client reachability candidates | P11 clear and enforce zero unused locals/parameters at build time. Report Go reachability per module on a schedule. Require public API and loader review before removal |
| G2 · Duplication · maintainers | Six production matches and 27 test matches with jscpd 4.0.8 | P11 publish fingerprints by file and token content. P12 require review for a new ≥80-token, ≥6-line clone. Ignore generated output and avoid gates on overlapping line percentages |
| G3 · Complexity · domain owners | 63 Go functions >50 cyclomatic. 109 TS bodies >30 in the local approximation | P11 pin analyzers and capture symbol baselines. P12 flag new functions >30 and changed high scorers that grow. P13 block unapproved growth once stable. Require tests for moved branches. No automatic pass for renames |
| G4 · Bundle and rendering · web | Existing 150/205/215/225 kB decimal caps. Dashboard 148,472 B. 5k-host p95 23.2 ms | Keep hard route limits in every PR. P12 require review when Dashboard grows ≥1 kB even below cap. P14 compare median p95 across ≥5 matched runs. Investigate >10% drift, enforce zero closed-filter work deterministically |
| G5 · Allocations and reads · Go | Remote 18 allocs/poll, large sync 333.3 MB/op, managed 60/10 lists | P11 record repeated benchmark artifacts. P13 enforce deterministic read and scan counts. P14 compare ≥5 paired runs and investigate >5% allocation drift. Keep time advisory on heterogeneous runners. Include bytes written and retained state |
| G6 · Contract · API | Existing generation and compatibility checks, separate runtime registration | Keep generation checks and previous-release comparison. P13 require exact route, method, authorization and audit parity. Update source OpenAPI then regenerate for deliberate changes. Fail unexplained drift |
| G7 · Coverage · QA | Root 73.08%, MCP 79.05%, updater 67.88%. No comparable web baseline | P11 retain per-module profiles and test counts. Compare like toolchains and exclusions. P12 collect web coverage separately. Review drops >0.5 percentage points. Require failing-first behavior tests for fixes and each new denial or recovery branch |
| G8 · Architecture · integrator | No detected static web runtime cycles. 31 local root packages | P11 record approved package and import directions. P12 forbid new runtime cycles or eager optional workspace imports. P13 keep extracted domain modules free of dependencies on HTTP or UI adapters. Keep Go compile, SDK register and optional-module checks |
| G9 · CI time · build | Single successful RC99 contracts job 20m52s | P11 collect ten comparable green runs with runner, cache and retries. P12 investigate median >10% above baseline or any new flake. Test ≥20% reduction by sharding with case parity. Report p95 only with adequate history. Never skip cases for speed |

## Acceptance record for each checkpoint

The [Phase 13](../phase-13-verification.md#checkpoint) and [Phase 14](../phase-14-verification.md#checkpoint) evidence records separate results from the targets below. Copy this table into the dated evidence record. The [scorecard](scorecard.md) contains all criterion targets. A phase is complete only with actual results, test links and an explicit disposition for every missed or deferred goal.

| Check | Baseline | P11 | P12 | P13 | P14 |
| --- | --- | --- | --- | --- | --- |
| Weighted quality | 70.8 | 72.4 | 77.1 | 82.0 | 84.7 |
| Unused TS diagnostics | 7 | 0 | 0 | 0 | 0 |
| Topologies accepted offline | 6 only | 6 and 7 | Retain | Retain | Retain |
| Offline suite parity | Diverges | Same groups | Same case IDs | Retain | Retain |
| Shell policy and runner | Multiple decisions, manual import | Snapshot | 1 policy edit, 0 runner edits | Retain | Repeat exercises |
| Delivery errors and claim reads | Ignored error, up to 8 scans for 8 claims | Characterize | Retain fixtures | 1 signal, 1 scan | Retain |
| Dashboard and remote sync | 148,472 B and 333.3 MB/op | Set guards | Within caps | Within caps | <150 kB and ≤300 MB/op |
| Actual revision, reviewer, date | ca60388, 30 Dec 2026 | [Phase 11](../phase-11-verification.md) | [Phase 12](../phase-12-verification.md) | [Phase 13](../phase-13-verification.md) | d90bb6e, Codex, 31 Dec 2026 |
| Actual score, checks, exceptions, rollback revision | [Evidence](evidence.md) | [Phase 11](../phase-11-verification.md) | [Phase 12](../phase-12-verification.md#checkpoint) | [80.4](../phase-13-verification.md#checkpoint) | [81.8](../phase-14-verification.md#checkpoint) |

**Authorized endurance protocol.** Confirm the identity, build, topology, permissions and observer schema independently before starting. Compare with [revision 47](../../candidate-qualification.md#phase-9-on-pi5). Collect 241 half-minute samples over two hours, 25 probe pairs and 20 authenticated journeys five minutes apart with stable identities and no counter resets. Keep every working-set sample below 192 MiB and median growth at most 16 MiB. Report mean CPU, peak, final idle, request counts, p50/p95 by action, errors and restarts. Investigate recurrent workload or reconnect regression under the original cadence. Keep raw host evidence private and record only sanitized aggregates. A smoke test cannot replace this window.

**Common completion requirements.** Use isolated worktrees for parallel writers, one integrator for shared files and one release coordinator. Follow [testing](../testing.md) and [engineering standards](../engineering-standards.md). Keep app behavior, API, writes, scope and recovery unchanged. Include test failures before fixes, evidence after, a reviewed diff, risk, rollback and any untested platform. A new workflow or redesign requires the normal design process. Any publication, deployment or shared-environment test needs its own applicable authorization.
