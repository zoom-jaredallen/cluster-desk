# Cluster Desk engineering review

**30 December 2026 · [main at ca60388](https://github.com/zoom-jaredallen/cluster-desk/commit/ca603885853be6b1d968474eb98b46db00873a42) · RC99 · Review only**

[Ranked findings](findings.md) · [43-criterion scorecard](scorecard.md) · [Measurements and change analysis](evidence.md) · [Four-phase roadmap and quality gates](roadmap.md)

## Decision

**Score 70.8/100. Start with verification parity and a reproducible Pi baseline.** Then give each console route one place to declare the data it needs. Today an administrator can open a new view whose author correctly added the screen but missed a separate list that suppresses cluster reads. The server has the same maintenance problem at a higher consequence level. Route registration, access checks and auditing have to agree. Keep their execution order intact.

Three results change the order of work.

- **Evidence quality comes first.** A healthy seven-Pod fixture fails the checked-in six-Pod verifier. Earlier Pi results used an adapted verifier. Local checks include the updater while the release verification workflow has a different set of tests. Resolve both before interpreting a performance comparison.
- **The common path is close to its budget.** Dashboard uses 148,472 of 150,000 gzip bytes. The sampled 5,000-host table already responds in 23.2 ms at p95 with CPU throttling. Protect lazy loading and measure the expensive filter separately. There is little evidence for rewriting the table.
- **The largest measured allocation opportunity is occasional.** One forced remote sync over 87,600 records allocated about 333 MB in a loopback benchmark. That includes the SDK and fixture traffic. It says nothing directly about resident memory or normal idle cost. Prototype a single inventory index only after establishing correctness checks.

## Investment order

Impact combines expected benefit and delivery cost. The phase order accounts for dependencies. Scores describe engineering judgment. Effort is hands-on engineering time including focused tests and review.

| Rank | Change | Impact /100 | Rating inputs | Days | Risk | Phase |
| --- | --- | --- | --- | --- | --- | --- |
| R1 | [Shell route ownership](findings.md#r1) | 87.0 | 10 / 8 / 8 / 10 / 10 / 5 | 5–7 | High | 12 |
| R2 | [Server route policy](findings.md#r2) | 82.5 | 10 / 5 / 10 / 9 / 10 / 4 | 4–7 | High | 13 |
| R3 | [Local and CI parity](findings.md#r3) | 80.5 | 8 / 4 / 10 / 9 / 10 / 9 | 2–3 | Low | 11 |
| R4 | [Browser fixtures and registration](findings.md#r4) | 77.5 | 9 / 4 / 8 / 10 / 10 / 6 | 5–7 | Medium | 12 |
| R5 | [Endurance verifier](findings.md#r5) | 74.0 | 8 / 4 / 10 / 8 / 7 / 7 | 3–5 | Medium | 11 |
| R6 | [Remote archive inventory](findings.md#r6) | 73.5 | 7 / 10 / 9 / 6 / 5 / 4 | 5–8 | High | 14 |
| R7 | [Protection evidence](findings.md#r7) | 72.5 | 8 / 7 / 9 / 7 / 6 / 4 | 4–7 | High | 13 |
| R8 | [Settings recovery](findings.md#r8) | 71.5 | 9 / 3 / 10 / 8 / 6 / 5 | 4–6 | High | 12 |
| R9 | [Closed filters and table selectors](findings.md#r9) | 71.0 | 7 / 8 / 5 / 7 / 8 / 9 | 2–3 | Low | 14 |
| R10 | [JSON delivery diagnostics](findings.md#r10) | 69.5 | 7 / 2 / 9 / 8 / 10 / 8 | 2–3 | Medium | 13 |

Rate each input from 1 to 10. Left to right they are maintainability (25%), performance (20%), reliability (20%), developer productivity (15%), breadth (10%) and ease of delivery including risk (10%). A higher ease rating means cheaper and safer. Multiply by each integer weight, add and divide by ten. For R1 this gives (250 + 160 + 160 + 150 + 100 + 50) / 10 = 87. Close scores are ties for planning purposes. R5 precedes R6 because it enables comparable qualification. R10 is inexpensive enough to pair with R2.

The ten changes total **36–56 engineer-days**. Allow **43–67 engineer-days** including shared measurement, cleanup and qualification. A small first commitment of **7–11 days** buys reproducible checks and retires confirmed unused bindings. Re-estimate after each phase. The model projects **84.7/100** if all planned outcomes hold. **90 is a stretch**, contingent on further evidence across more workflows.

## Keep these decisions

| Existing strength | Preserve during refactoring |
| --- | --- |
| Caller-scoped Go clients, bounded transport and cancellation | Keep SDKs and the request identity attached to each call. Never share mutable authorization state across sessions. |
| Reviewed writes and recovery receipts | Keep live UID, revision, management source, admission and readback checks on the server. Do not replay an uncertain write. |
| Optional controllers and signed workspaces | Keep unsupported features dormant. A disabled controller must cost no background requests. Preserve Quickstart and the illustrated Discover landing page. |
| Lazy bundles and bounded tables | Retain separate terminal, VNC, YAML and optional workspace loading. Keep pagination and responsive semantics. |
| Existing contract and qualification tooling | Extend the generator, compatibility checker, loopback benchmarks, browser budgets and Pi verification. Keep previous receipts with their original revision. |

## Scope and confidence

Three independent read-only passes covered Go architecture, web architecture and QA. The integrator compared their findings against source, change history and local measurements. The review sampled critical flows across the tracked repository, including first-party integrations, test and release infrastructure. It does not establish exhaustive line coverage, security assurance, live-cluster performance or accessibility certification. The external app catalog was outside this repository.

Local `main`, `origin/main` and GitHub agreed on the reviewed revision before documentation edits. Only documentation differs between [the RC99 build](https://github.com/zoom-jaredallen/cluster-desk/commit/1a4df305bc34b2ca69b6c20e0c2e63955b9948f3) and that revision. The [qualification record](../../candidate-qualification.md) retains **Pi revision 47** for comparisons. Revision 49 and Kubelab revision 195 establish deployment and smoke evidence only. No release, live probe, source refactor or configuration change is part of this review.

## Deferred work

- **Long-lived promotion receipts.** [The existing contract](../../multi-cluster-management.md) promises non-expiring receipts. Measure store growth by operation count and bytes before considering admission limits with reserved recovery space. Never automatically prune reversal or replay evidence.
- **Further domain splits.** `assessApplication` at [`internal/app/application_evidence.go:45`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/application_evidence.go#L45) scores 145 cyclomatic. Characterize partial and contradictory evidence first. Revisit after the first route extraction demonstrates lower change cost. Splitting by line count would scatter the decision.
- **Reusable components.** Eleven TSX files declare tablists. Pilot one shared key-to-index function in three workflows if keyboard behavior changes together. Keep focus, dirty state and cancellation local. Preserve deliberate differences between JSON, binary, streaming and one-use ticket transports.
- **Broad dependency removal, package migration and component rewrites.** A scanner cannot see every SDK consumer or dynamic binding. No evidence supports replacing React, rewriting the Go server, adding a global state library, raising budgets or restructuring every package. Reconsider a dependency only when a measured alternative reduces shipped or operational cost at equivalent behavior.
