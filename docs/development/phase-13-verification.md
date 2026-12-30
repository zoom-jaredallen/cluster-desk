# Phase 13 · Server policy, recovery and delivery

30 December 2026 AEDT · [Plan](phase-13-plan.md) · [Review and phase targets](engineering-review/roadmap.md) · [Phase 12 baseline](phase-12-verification.md)

**31 December 2026 AEDT.** Phase 13 fast-forwarded into [main at `e903a5f`](https://github.com/zoom-jaredallen/cluster-desk/commit/e903a5f1d273502c064005581b03d08d50a42376). [Verification and packaging](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52828029518) and [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52828027852) passed. [RC100](../validation.md#rc100-on-pi5-and-kubelab) adds the release version changes. See [Pi5 endurance and both rollouts](../candidate-qualification.md#rc100-on-pi5-and-kubelab).

The development branch started at [GitHub main e8a302b](https://github.com/zoom-jaredallen/cluster-desk/commit/e8a302b46f72f27e695f583939f3cb0dc518f6c6). Phase 12 fast-forwarded from `1cfad02`. [Verification and packaging](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52738849779), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52738846869) and [signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52738849745) passed. The two skipped jobs are for pull requests and version tags. Local and remote main matched with zero divergence. All 18 remote branch tips matched their tracking refs and all 158 tags matched, including `workspace-v1.5.0-rc.99.70`.

## R2 · Route registration

[The policy table](../../internal/app/testdata/routes.tsv) records 308 distinct patterns from the pre-refactor server at `e8a302b`. A temporary Go test overlay traced direct and guarded registrations, with optional Desk, static assets, OIDC and managed account routes included. Both authentication modes register logout. The table counts that pattern once. The fixture is checked in and has no update switch. A deliberate policy change requires reviewing the affected rows alongside the API and permission tests.

- [The matrix test](../../internal/app/route_matrix_test.go) compares all 293 guarded patterns and 15 direct patterns. Direct paths retain their own authentication and response handling. The trace covers modules, session or peer audience, proxy exclusions, deadline, read sharing, write invalidation, upgrade lock exception, grants and an example Activity projection. It samples 128 mutations in 16 role and feature configurations each. A dot means denied, Y means granted. In order, the cases are read-only local, writable local, caller, viewer, operator, administrator in scope, administrator outside scope and all-namespace administrator. Repeat with optional grants enabled. An equals sign represents the registered pattern in the Activity column.
- [The two registrars](../../internal/app/route_domains.go) bind six load balancer and three workload proposal operations. Authorization, HTTP dispatch and Activity use the same declarations. Each added operation in these families needs one domain entry plus contract, handler and tests. The other 284 guarded registrations use [the compatibility adapter](../../internal/app/route_policy.go) and the same [executor](../../internal/app/route_executor.go). The adapter retains the existing authorization rules. There is no new router generator.
- [Independent denial cases](../../internal/app/route_denials_test.go) cover HEAD, unsigned requests, disabled modules, invalid paths and read-only writes without a usable upstream client. Three direct checks for removed or unsupported operations initially inherited a generic grant during extraction. They now deny even when a caller bypasses HTTP routing. Registered policies were unchanged. Invalid access, deadline, cache and method classes fail registration.
- The existing permission, cache, session, stale review, scope, controller, console, streaming and Activity tests remain part of qualification. An action sample cannot by itself establish the safety of every handler branch.

## R7 · Recovery evidence

[One decision](../../internal/app/protection_evidence.go) belongs to a cluster, namespace UID, workload UID and generation. Its first requested claim starts one read with one observation time. Remaining checks only consult eligible UIDs in that scope. This keeps PVC lookups lazy and avoids holding a journal transaction over a network call. No claim means no journal read. A single volume uses no map. A new review, apply, evacuation observation or closure starts a fresh decision. The existing 256-record admission and recovery reserve remain in force.

The [instrumented image check](../../internal/app/protection_decision_test.go) initially counted 2,048 and 8,192 visits for eight and 32 claims. The revised check visits 256 records once for each nonempty case. It issues exactly one PVC GET per visited claim and still stops on the first rejection. [Predicate tests](../../internal/app/protection_evidence_test.go) compare an independent reference against single and batched lookups. They cover replacement, scope, generation, missing proof, corrupt rows, time boundaries, a failed transaction, cancellation and a writer committing between claim checks. Evacuation's storage-pending test now consumes a real receipt.

Five trials on the same Apple M5 Max, Go 1.27.5, in-memory store and 256 valid fixture records. Times and bytes are medians per decision. The baseline used the same fixture with the original per-claim loop. These figures exclude Kubernetes round trips.

| Claims | Visits before → after | Time before → after | Allocated bytes before → after |
| ---: | ---: | ---: | ---: |
| 1 | 256 → 256 | 0.823 → 0.823 ms | 639,316 → 639,239 |
| 8 | 2,048 → 256 | 6.539 → 0.965 ms | 5,114,319 → 666,679 |
| 32 | 8,192 → 256 | 26.106 → 0.959 ms | 20,457,820 → 666,728 |

## R10 · Delivery diagnostics

[The observer](../../internal/app/json_delivery.go) counts a failed JSON delivery once in one of three process-local counters. Logs sample counts 1, 2, 4, 8 and subsequent powers of two per cause. Fields are the fixed cause, committed status, aggregate count and a validated 16-byte hexadecimal request ID or a dash. A canceled write requires a cancellation error. Other socket errors count as write failures. The signal covers failures visible to the encoder. It cannot prove what a remote client received after a successful buffered write.

[Failure tests](../../internal/app/json_delivery_test.go) initially reported missing diagnostics for failed writes, unsupported values and cancellation. They check the success case, response envelope, ID preservation, redaction, sampling, one mutation and one invalidation, a single Activity decision, binary output, flush and hijack. There is no retry, second response or persistent event. Five [benchmark trials](../../internal/app/json_benchmark_test.go) retained 56 B and 4 allocations per successful output and 1,152 B and 21 allocations per complete Activity read.

## Checkpoint

The server at `8eb25ec` adds the final fallback rejection to `4911036`. Commit `b7a7ed1` adds tests for console expiry, caller credentials, invalidation and Service actions. No web, generated client, API, RBAC, Helm, dependency or persistence format changed.

| Check | Phase 12 | Phase 13 |
| --- | --- | --- |
| Weighted assessment | 76.5 | 80.4, target 82.0 |
| Unused TypeScript diagnostics | 0 | 0 |
| Topology fixtures | Six and seven Pods | Both retained |
| Suite parity | 36 commands | 36 commands |
| Shell and runner | One route policy entry, no runner edit | No changes |
| Delivery and recovery | Silent delivery failure, eight scans for eight claims | One count per failed delivery, one scan |
| Dashboard gzip | 148,639 B | 148,639 B |
| Large remote sync, median | 333,321,330 B/op | 333,310,805 B/op |
| Recovery revision | `1cfad02` | `e8a302b` |

### Quality gates

The paired reports used clean checkouts of `e8a302b` and `8eb25ec` on the same Mac with Node 24.24.0 and managed Python 3.14.11. The initial run from the development tree found temporary baseline Go overlay files under ignored bin as a package. Moving them outside Go discovery resolved the build failure. The recorded comparison uses the same 28 root coverage packages on each side.

- **G1–G3.** No unused web bindings. Go reachability remains advisory. Five production and 27 test clone matches on both revisions, with zero new fingerprints. Handler fell from 159 to 2 cyclomatic and 318 to 1 cognitive. The registrar scores 10 and 11, the binder 17 and 29. Six extracted bodies initially exceeded the cognitive review threshold. Further splits left no new or growing score over 30. The paired [review command](../../scripts/quality/review.py) now exits nonzero for that growth. A regression test demonstrated its previous zero exit. It requires full reports and does not change GitHub job triggers.
- **G4–G5.** Dashboard, fallback, signed Discover and Installed stayed at 148,639 / 167,988 / 176,081 / 184,486 gzip bytes with 6 / 15 / 21 / 24 requests. Managed workload list counts remain 60 for all kinds and 10 for one kind. Remote settings polls retained 18 allocations. Large sync remains above the Phase 14 goal of 300 MB. Wall times may vary with concurrent tests.
- **G6–G8.** REST and TypeScript generation checks and compatibility with RC99 passed. No contract or module dependency change. Statement coverage rose from 73.08% to 73.17% in the root, with MCP at 79.05% and updater at 67.88%. Both profiles skipped the same number of optional cases. The graph retains 31 Go packages, 61 local import edges and no web cycle members. The journal reader imports context, JSON, time and the existing store. It has no HTTP handler dependency.
- **G9.** Ten successful hosted main pushes through Phase 12 had median contracts duration 1,298 seconds, including 1,255 seconds in Chromium. Phase 12 took 1,357 and 1,312 seconds on attempt one. Nine runs reported restored Go cache, one unknown. Phase 13 took 1,297 seconds overall and 1,239 seconds in Chromium on attempt one.

### Assessment

Codex reviewed the local diff and retained the [original weights and criterion numbers](engineering-review/scorecard.md). The rows show the scores in criterion order. The weighted improvement is 3.84 points before rounding. This is an engineering judgment.

| Area | Weight | Criteria | Phase 12 | Phase 13 | Evidence for changes |
| --- | ---: | --- | --- | --- | --- |
| Architecture | 20% | 1–6 | 8 7 7 8 8 6 | 8 8 8 8 8 7 | Two registrars, scoped evidence reader and smaller executable handlers. Legacy policy and a large shell remain. |
| Code quality | 20% | 7–13 | 8 8 7 8 8 7 8 | 8 8 8 8 8 8 8 | Paired complexity check and uniform delivery reporting |
| Frontend | 15% | 14–21 | 7 8 7 7 8 8 7 8 | 7 8 7 7 8 8 7 8 | No UI change |
| Backend | 15% | 22–29 | 8 6 9 8 8 7 8 8 | 9 7 9 9 9 8 8 9 | Route matrix, consistent snapshot, cancellation and one counted result. Remaining legacy domains and sampled diagnostics limit credit. |
| Performance | 20% | 30–36 | 8 7 8 7 8 7 9 | 8 7 8 8 8 8 9 | Cache scope checked through the executor and measured read reduction |
| Reliability | 10% | 37–43 | 8 9 8 8 8 8 8 | 9 9 8 9 9 8 9 | Denial corpus, receipt parity, failed delivery, operator diagnostics and recovery steps |

## Reproduce and recover

The combined offline run started on `4911036` and passed. The later direct permission fix and additional test cases received a fresh full root race run and vet at `b7a7ed1`. The web, MCP, updater and chart sources did not change between those runs. The application built on macOS ARM64. The focused executor, recovery and delivery regressions passed three consecutive race-enabled runs. The final Go coverage check reported 1,097 top-level passes, 10 optional skips and 73.18% statement coverage in the root.

| Offline group | Result |
| --- | --- |
| Root and MCP race, vet, updater, generation, module conformance, release fixtures, Helm rendering and rejection tests | Passed |
| Python, including review gate and topology checks | 207 passed |
| Web unit, offline fixtures and Chromium application suite | 131, 7 and 650 passed |
| Certificate and developer browser checks, SDK tests | 1, 1 and 3 passed |
| Separate opt-in checks with Go handlers | Appearance publishing, certificate export and a 64 MiB TLS upload relay passed |

The other seven optional cases need a pinned Jellyfin archive, a public registry, disposable certificate, application planning and install fixtures, MinIO or an admission fixture. Local implementation checks excluded shared clusters, production services and a new Firefox run. The subsequent main and release checks are linked above.

Run in a clean checkout with the pinned [local tools](testing.md#local-checks). Use the [Phase 12 procedure](phase-12-verification.md#review-method) to create matched static reports. For coverage, bundles, compatibility and allocation samples, run the baseline command once per revision with a fresh output directory and the same pinned analyzer installation. Compare both full reports with the Phase 13 review script. Keep private diagnostics under ignored bin and keep temporary Go source overlays outside package discovery.

```sh
export MISE_NODE_VERSION=24
mise exec -- uv run --managed-python make verify-development FRAMEWORK_PYTHON=python
go test -race ./internal/app -run 'Route|Executor|Protection|Receipt|Evidence|ImageDecision|Evacuation|Delivery|NonJSON|Session'
go test ./internal/app -run '^$' -bench '^Benchmark(ProtectionEvidence|JSONDelivery)$' -benchmem -count=5
CLUSTERDESK_BROWSER_TEST=1 CLUSTERDESK_TEST_EXPORT_BROWSER=1 mise exec -- go test -race ./internal/app -run '^Test(AppearanceBrowser|PKIExportBrowser)$'
CLUSTERDESK_RELAY_BYTES=67108864 go test -race ./internal/app -run '^TestUploadRelayVolume$'
mise exec -- uv run --managed-python python -B scripts/quality/baseline.py --tools "$TOOLS" --base v1.5.0-rc.99 --output "bin/review-$(git rev-parse --short HEAD)"
uv run --managed-python python -B scripts/quality/review.py "$BASE_REPORT" "$CANDIDATE_REPORT"
```

For a JSON delivery warning, correlate the request ID with Activity and check the resource or receipt before repeating a write. A counter increase does not establish an operation failure. If qualification fails, stop integration. Revert the relevant changes with their tests. The delivery change is `d6c6e37`, recovery is `975e48e` and route changes are `f8f0ebd`, `456ecb8`, `8eb25ec` and the extra tests in `b7a7ed1`. Resolve shared app.go context when reverting selectively. The clean pre-phase revision is `e8a302b`. Recheck denials, recovery, streaming, contracts and allocations before resuming. No journal migration or data repair is required.
