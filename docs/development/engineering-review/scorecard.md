# Engineering scorecard

[Review](README.md) · [Findings](findings.md) · [Baseline](evidence.md) · [Roadmap](roadmap.md)

Scores are a structured opinion about [ca60388](https://github.com/zoom-jaredallen/cluster-desk/commit/ca603885853be6b1d968474eb98b46db00873a42). The original table keeps its RC99 assessment and P11–P14 planning targets. See the [Phase 14 assessment](#phase-14-assessment) for actual results. Scores never override a failed safety or performance check.

Use 1 for a critical recurring failure, 3 for fragile manual controls, 5 for average inconsistent practice, 7 for sound practice with visible debt, 8 for strong practice with contained gaps, 9 for repeatably excellent results and 10 for exceptional practice independently verified across representative cases. Intermediate values indicate partial evidence. H means direct inspection or a repeatable measurement and M means sampled evidence or judgment about broader use. Confidence applies to today's observation. All projections have lower confidence.

Each criterion has equal weight within its area. Multiply the unrounded area mean by its percentage weight divided by ten and sum. This gives 70.839 points today. A one-point change in one architecture criterion moves the overall score by 0.33. Rounded display values can differ by 0.01. Performance and structure each carry substantial weight because the console must remain small on an 8 GB Pi and affordable to extend.

| Area | Weight | Now | P11 | P12 | P13 | P14 |
| --- | --- | --- | --- | --- | --- | --- |
| Architecture | 20% | 6.50 | 6.50 | 7.50 | 8.17 | 8.17 |
| Code quality | 20% | 6.71 | 7.14 | 7.71 | 8.00 | 8.00 |
| Frontend | 15% | 7.00 | 7.00 | 7.62 | 7.88 | 8.38 |
| Backend | 15% | 7.75 | 7.75 | 7.75 | 8.75 | 8.75 |
| Performance | 20% | 7.57 | 7.57 | 7.71 | 8.00 | 8.86 |
| Reliability | 10% | 7.14 | 7.86 | 8.14 | 8.71 | 9.00 |
| **Weighted /100** | 100% | **70.8** | **72.4** | **77.1** | **82.0** | **84.7** |

## Phase 14 assessment

31 December 2026 AEDT · [Measurements and exceptions](../phase-14-verification.md) · [Change exercises](../phase-14-exercises.md)

The same weighting gives **81.8/100**, up from 80.4 for Phase 13 and 70.8 for RC99. The 84.7 projection was missed. This assessment credits observed changes only. Read each sequence in criterion order. The following sections preserve the original review and targets.

| Area | Criteria | Phase 13 | Phase 14 | Actual mean |
| --- | --- | --- | --- | ---: |
| Architecture | 1–6 | 8 8 8 8 8 7 | 8 8 8 8 8 7 | 7.83 |
| Code quality | 7–13 | 8 8 8 8 8 8 8 | 8 8 8 8 8 8 8 | 8.00 |
| Frontend | 14–21 | 7 8 7 7 8 8 7 8 | 7 8 7 9 8 8 7 8 | 7.75 |
| Backend | 22–29 | 9 7 9 9 9 8 8 9 | 9 7 9 9 9 8 8 9 | 8.50 |
| Performance | 30–36 | 8 7 8 8 8 8 9 | 8 9 8 8 9 8 9 | 8.43 |
| Reliability | 37–43 | 9 9 8 9 9 8 9 | 9 9 8 9 9 9 9 | 8.86 |

- **17, rendering.** Zero closed matching work and counted selector reuse, including refresh and keyboard regressions. One storage pilot gives limited evidence about other hooks and screens.
- **31 and 34, allocation and scale.** Both large fixtures used fewer allocated bytes. A single bounded map preserves incomplete-list safety. Process CPU and API counts were broadly unchanged.
- **42, repeatability.** Nine matched rounds on three builds, pinned fixtures and rejection tests for incomplete or mixed samples. CI parity remains at the prior score until the candidate runs on hosted workers.

Broader shell separation, legacy server policy, independent assistive technology checks and live resource measurements still limit confidence. No uplift is assigned for unchanged areas or projected savings.

## Architecture

| # | Criterion | Now | P11 | P12 | P13 | P14 | Confidence | Evidence and remaining gap | Work |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | Separation of concerns | 7 | 7 | 8 | 8 | 8 | H | Typed clients isolate Kubernetes. Shell policy still lives inside rendering. [`web/src/main.tsx:523`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L523) | [R1](findings.md#r1) |
| 2 | Cohesion and locality | 6 | 6 | 7 | 8 | 8 | H | The app package groups useful domain files but a single registration site spans domains. [`internal/app/app.go:124`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L124) | [R2](findings.md#r2) |
| 3 | Single responsibility | 6 | 6 | 7 | 8 | 8 | H | Recovery records have types. Persistence, execution and HTTP still change in one file. [`internal/app/workload_protection_operations.go:325`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/workload_protection_operations.go#L325) | [R7](findings.md#r7) |
| 4 | Boundaries and coupling | 8 | 8 | 8 | 9 | 9 | M | Caller-specific clients constrain authority. Route annotations still depend on manual agreement. [`internal/kube/clients.go:45`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/kube/clients.go#L45) | [R2](findings.md#r2) |
| 5 | Ease of change | 7 | 7 | 8 | 8 | 8 | M | A desk registrar demonstrates a usable seam. Other policy decisions sit outside the registrar. [`internal/app/app.go:240`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L240) | [R2](findings.md#r2) |
| 6 | Oversized modules | 5 | 5 | 7 | 8 | 8 | H | Feature modules exist. Console covers 1,715 lines and Handler spans 697. [`web/src/main.tsx:330`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L330) | [R1](findings.md#r1) |

## Code quality

| # | Criterion | Now | P11 | P12 | P13 | P14 | Confidence | Evidence and remaining gap | Work |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 7 | Unused code | 6 | 8 | 8 | 8 | 8 | H | Normal compilation passes. Seven extra TypeScript diagnostics are actionable. [`web/src/desk-settings.tsx:16`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/desk-settings.tsx#L16) | [G1](roadmap.md#quality-gates) |
| 8 | Duplication and boilerplate | 7 | 7 | 8 | 8 | 8 | M | Few long clones. Keyboard behavior and fixture setup recur across features. [`web/src/deployment-workspace.tsx:165`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/deployment-workspace.tsx#L165) | [R4](findings.md#r4) |
| 9 | Branch complexity | 6 | 6 | 7 | 8 | 8 | H | Small helpers are common. Handler and application assessment lead the Go tail. [`internal/app/application_evidence.go:45`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/application_evidence.go#L45) | [R2](findings.md#r2) |
| 10 | Readability and naming | 7 | 7 | 8 | 8 | 8 | M | Domain actions are explicit. Nested conditional route selection obscures decision order. [`web/src/main.tsx:1316`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L1316) | [R1](findings.md#r1) |
| 11 | Type safety and invalid states | 7 | 7 | 8 | 8 | 8 | M | Generated types cover the wire. Recovery flags still admit hard-to-reason-about combinations. [`web/src/desk-settings.tsx:619`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/desk-settings.tsx#L619) | [R8](findings.md#r8) |
| 12 | Consistency and conventions | 7 | 7 | 7 | 8 | 8 | M | A single JSON helper is widely used. Failure visibility differs across response types. [`internal/app/app.go:68`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L68) | [R10](findings.md#r10) |
| 13 | Dependencies and build hygiene | 7 | 8 | 8 | 8 | 8 | M | Pinned lockfiles and a client register exist. Separate module checks drift between entry points. [`Makefile:81`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/Makefile#L81) | [R3](findings.md#r3) |

## Frontend

| # | Criterion | Now | P11 | P12 | P13 | P14 | Confidence | Evidence and remaining gap | Work |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 14 | Business logic outside UI | 6 | 6 | 7 | 8 | 8 | H | Shared helpers exist. Administration reconciles remote writes inside a component. [`web/src/desk-settings.tsx:647`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/desk-settings.tsx#L647) | [R8](findings.md#r8) |
| 15 | Reusable UI modules | 7 | 7 | 8 | 8 | 8 | M | Shared tables and dialogs save work. Several workflows implement their own tab behavior. [`web/src/namespace-profiles.tsx:424`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/namespace-profiles.tsx#L424) | [R1](findings.md#r1) |
| 16 | State flow | 6 | 6 | 7 | 8 | 8 | H | Readback is deliberate. Combinations of checking, restore and review state complicate recovery. [`web/src/desk-settings.tsx:619`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/desk-settings.tsx#L619) | [R8](findings.md#r8) |
| 17 | Rendering efficiency | 7 | 7 | 7 | 7 | 9 | H | Dashboard memoizes selectors. Closed facets still traverse options. [`web/src/resource-table.tsx:733`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/resource-table.tsx#L733) | [R9](findings.md#r9) |
| 18 | Hooks and lifecycle | 8 | 8 | 8 | 8 | 9 | M | Visibility, abort and offline handling are shared. Other screens must still select a refresh owner. [`web/src/use-visible-refresh.ts:5`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/use-visible-refresh.ts#L5) | [R1](findings.md#r1) |
| 19 | Bundles and lazy loading | 7 | 7 | 8 | 8 | 8 | H | Feature imports are lazy. The Dashboard has about 1% of its budget left. [`web/src/main.tsx:110`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L110) | [G4](roadmap.md#quality-gates) |
| 20 | Design system consistency | 7 | 7 | 8 | 8 | 8 | M | Shared primitives are strong. Focus movement is independently implemented. [`web/src/application-lifecycle.tsx:246`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/application-lifecycle.tsx#L246) | [R1](findings.md#r1) |
| 21 | Accessibility and responsiveness | 8 | 8 | 8 | 8 | 9 | M | Dialog focus restoration and multi-width browser tests exist. Independent assistive technology evidence is missing. [`web/src/components.tsx:48`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/components.tsx#L48) | [R9](findings.md#r9) |

## Backend

| # | Criterion | Now | P11 | P12 | P13 | P14 | Confidence | Evidence and remaining gap | Work |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 22 | API consistency | 8 | 8 | 8 | 9 | 9 | M | Standard responses cover most endpoints. Route exceptions need parity checks. [`internal/app/app.go:73`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L73) | [R2](findings.md#r2) |
| 23 | Domain and infrastructure separation | 6 | 6 | 6 | 8 | 8 | H | Storage has a transaction interface. Eligibility callers still repeat traversal per claim. [`internal/app/image_update_execute.go:271`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/image_update_execute.go#L271) | [R7](findings.md#r7) |
| 24 | SDK and client reuse | 9 | 9 | 9 | 9 | 9 | H | Lazy typed clients share a bounded caller transport. Keep exceptions documented. [`internal/kube/sdk.go:28`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/kube/sdk.go#L28) | [G8](roadmap.md#quality-gates) |
| 25 | Concurrency and cancellation | 8 | 8 | 8 | 9 | 9 | M | Scoped inventory reads coalesce and cancel. Extend parity checks to route changes. [`internal/app/inventory_reads.go:25`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/inventory_reads.go#L25) | [R2](findings.md#r2) |
| 26 | Error handling | 8 | 8 | 8 | 9 | 9 | H | Domain errors map centrally. A JSON encoding failure disappears. [`internal/app/app.go:71`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/app.go#L71) | [R10](findings.md#r10) |
| 27 | Logging and observability | 7 | 7 | 7 | 9 | 9 | H | Activity is bounded and correlated. Response delivery cannot be inferred from selected status. [`internal/app/activity.go:198`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/activity.go#L198) | [R10](findings.md#r10) |
| 28 | Persistence and recovery | 8 | 8 | 8 | 8 | 8 | M | Transactions protect receipts. Promotion history lacks a measured growth envelope. [`internal/app/promotion_steps.go:89`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/promotion_steps.go#L89) | [G5](roadmap.md#quality-gates) |
| 29 | Contract management | 8 | 8 | 8 | 9 | 9 | H | Generated clients and compatibility checks exist. Runtime route registration is separate. [`api/generate.py:93`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/api/generate.py#L93) | [G6](roadmap.md#quality-gates) |

## Performance

| # | Criterion | Now | P11 | P12 | P13 | P14 | Confidence | Evidence and remaining gap | Work |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 30 | CPU efficiency | 8 | 8 | 8 | 8 | 9 | M | Idle history is strong. Large remote inventory and repeated filter work merit measurement. [`internal/app/desk_remote.go:372`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/desk_remote.go#L372) | [R6](findings.md#r6) |
| 31 | Memory and allocations | 7 | 7 | 7 | 7 | 9 | H | Warm settings allocations stay flat. Large forced sync incurs substantial allocation traffic. [`internal/app/desk_remote_benchmark_test.go:138`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/desk_remote_benchmark_test.go#L138) | [R6](findings.md#r6) |
| 32 | API request economy | 8 | 8 | 8 | 8 | 9 | H | A scoped managed read uses 10 lists versus 60. Shell exclusions are fragile. [`web/src/main.tsx:523`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L523) | [R1](findings.md#r1) |
| 33 | Caching and invalidation | 7 | 7 | 7 | 8 | 9 | M | Inventory sharing respects identity. Refresh eligibility is duplicated across views. [`web/src/main.tsx:1042`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/main.tsx#L1042) | [R1](findings.md#r1) |
| 34 | Scaling and bounded work | 8 | 8 | 8 | 8 | 9 | M | Page and journal limits exist. Claim checks multiply a bounded scan. [`internal/app/workload_protection_operations.go:300`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/workload_protection_operations.go#L300) | [R7](findings.md#r7) |
| 35 | Storage and I/O | 7 | 7 | 7 | 8 | 8 | M | Ownership receipts protect archives. A full inventory still involves multiple representations. [`internal/app/desk_s3.go:128`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/desk_s3.go#L128) | [R6](findings.md#r6) |
| 36 | Performance regression controls | 8 | 8 | 9 | 9 | 9 | H | Browser budgets are enforced. Allocation baselines and verifier topology need automation. [`web/tests/performance.mjs:575`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/tests/performance.mjs#L575) | [G5](roadmap.md#quality-gates) |

## Reliability

| # | Criterion | Now | P11 | P12 | P13 | P14 | Confidence | Evidence and remaining gap | Work |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 37 | Test coverage and depth | 8 | 8 | 8 | 9 | 9 | M | Three modules have offline tests. Root coverage hides package variation. [`internal/app/installation_test.go:29`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/installation_test.go#L29) | [G7](roadmap.md#quality-gates) |
| 38 | Testability and isolation | 8 | 8 | 9 | 9 | 9 | H | Loopback fixtures isolate writes. A large shared browser entry point couples unrelated cases. [`web/tests/browser.test.mjs:68`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/tests/browser.test.mjs#L68) | [R4](findings.md#r4) |
| 39 | Local and CI parity | 5 | 8 | 8 | 8 | 9 | H | Both paths run substantial checks. Each misses suites present in the other. [`.github/workflows/verify.yml:25`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/.github/workflows/verify.yml#L25) | [R3](findings.md#r3) |
| 40 | Failure recovery | 8 | 8 | 8 | 9 | 9 | M | Reviewed workflows handle lost responses. Model transition invariants independently of rendering. [`web/src/desk-settings.tsx:647`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/desk-settings.tsx#L647) | [R8](findings.md#r8) |
| 41 | Regression prevention | 7 | 8 | 8 | 9 | 9 | M | Permissions and compatibility checks exist. Delivery and topology failures need explicit fixtures. [`internal/app/permissions_test.go:151`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/permissions_test.go#L151) | [R10](findings.md#r10) |
| 42 | Repeatable qualification | 6 | 7 | 8 | 8 | 9 | H | Samples and identity are verified. The checked-in baseline rejects seven Pods. [`scripts/endurance/gate.py:23`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/scripts/endurance/gate.py#L23) | [R5](findings.md#r5) |
| 43 | Documentation and operability | 8 | 8 | 8 | 9 | 9 | M | The handbook records observer compatibility. Reproduction still needs a separate verifier. [`docs/development/testing.md:107`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/docs/development/testing.md#L107) | [R5](findings.md#r5) |

## How to re-score

Keep this baseline. For each phase copy the table into a dated evidence record, preserve the weights and cite a revision, a reproducible observation and a reviewer for each change. Record unchanged scores when evidence is missing. Have a second reviewer resolve disagreements of two points or more. Publish both the numeric delta and the remaining risk. Never give credit for moving code alone.

At the final modeled 84.7, the 90 goal still needs about 5.3 points. Even raising both architecture and code quality to 9 across the board adds only 3.7 points. Look for repeated improvement in real feature changes, accessibility, measured storage growth and longer-term release reliability before proposing further work. Reconsider the stretch goal when the evidence supports it.
