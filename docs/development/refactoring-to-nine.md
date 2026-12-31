# Refactoring to 9 across all 43 criteria

31 December 2026 AEDT · [Scoring anchors](engineering-review/scorecard.md) · [RC101 assessment](rc101-review/README.md#scorecard) · [Phase 16 evidence](phase-16-verification.md)

The target applies to **each criterion**. Do not use the weighted average as a substitute. The last full assessment scored 15 criteria at 9, 23 at 8 and five at 7. Keep the original scores and record any changes with revision, repeatable checks, contrary evidence, reviewer and a recovery path. A projection, a moved function, a single fast sample or a disabled test cannot earn an increase. Recheck previously passing criteria after changes. Retain failed experiments.

## Phase 39 assessment

**All 43 criteria meet 9/10.** On 1 January 2027 AEDT, [GitHub Actions verified the Phase 39 candidate](phase-19-39-verification.md#hosted-verification) at `320e3ee`. Its application code matches the locally tested `3928bd9`. Compared with RC101, 28 criteria improved and 15 retained their score. The weighted result rose from 81.8 to 90.0 out of 100.

**Criterion 39, local and CI parity, rose from 8 to 9.** The local and CI manifests matched across all 36 selected commands. The contracts job and both native Linux jobs executed the required steps on the same commit. The [verification record](phase-19-39-verification.md) includes the runner labels, job links, negative tests and remaining limits.

These scores are an engineering assessment under the [review standard](engineering-standards.md#review-and-delivery). Independent reviewers covered web behavior and structure (1–6 and 14–21), server boundaries and contracts (1–6 and 22–29), and quality, performance and reliability (7–13 and 30–43). The integrated qualification resolves the conditional performance and regression checks. A 9 recognizes repeatable evidence within the tested scope. Legacy complex functions, test duplication, native assistive technology, the four live fixtures and Pi5 performance on this revision remain areas to monitor.

| ID | Criterion | RC101 | Candidate | Evidence and limits |
| ---: | --- | ---: | ---: | --- |
| 1 | Separation of concerns | 8 | 9 | Dedicated functions now decide application eligibility, DNS policy, storage access, certificate scope and log access. |
| 2 | Cohesion and locality | 8 | 9 | Disk, inventory, session and VM handlers belong to their respective route files. All 31 original server functions were compared. |
| 3 | Single responsibility | 8 | 9 | Installation planning, confirmation, operation identity and rendering now have distinct owners. |
| 4 | Boundaries and coupling | 8 | 9 | Stable audience registrars, grant-keyed providers and an acyclic runtime graph preserve boundaries. |
| 5 | Ease of change | 8 | 9 | The temporary capacity policy and Ingress refresh changes each stayed in the owning feature. Both were discarded. |
| 6 | Oversized modules | 7 | 9 | Console 50, DNS setup 45 and inventory workspace 41. Domain handlers moved out of server composition. Legacy hotspots remain. |
| 7 | Unused code | 8 | 9 | Zero unused TypeScript bindings. The Go scan identifies 19 public client methods or their helpers, retained for compatibility. |
| 8 | Duplication and boilerplate | 8 | 9 | No production clones at 80 tokens and six lines. The VM timing cases share setup. Test-only matches remain. |
| 9 | Branch complexity | 8 | 9 | Independent decision tests accompany the largest reductions. The paired scan found no new or increased complexity above 30. |
| 10 | Readability and naming | 8 | 9 | Route precedence, disk eligibility and recovery steps are named and tested explicitly. |
| 11 | Type safety and invalid states | 8 | 9 | Only confirmed placement carries an identity. Pending, automatic and confirmed choices are distinct. An uncertain install retains its body. |
| 12 | Consistency and conventions | 8 | 9 | Shared error mapping, response delivery, expiry and keyboard handling have multiple consumers. |
| 13 | Dependencies and build hygiene | 8 | 9 | Locked build-time compression and round-trip checks. No additional Go runtime dependency or controller requirement. |
| 14 | Business logic outside UI | 7 | 9 | VM requests, worker confirmations, Marketplace attempts and DNS destination matching can be tested outside React. |
| 15 | Reusable UI modules | 8 | 9 | Shared navigation, panels, toolbar, tab handling, expiry and guest package loading cover multiple features. |
| 16 | State flow | 7 | 9 | Host removal before or after confirmation invalidates prior evidence, including a same-name return before the next lookup. |
| 17 | Rendering efficiency | 9 | 9 | Existing selector reuse and idle-filter checks remain green. DNS profile matching reads 1,000 IDs for 1,000 rows. |
| 18 | Hooks and lifecycle | 8 | 9 | Placement cancellation, late reads, background expiry, grant replacement and offline reconnect have regression fixtures. |
| 19 | Bundles and lazy loading | 8 | 9 | Six cold views remain within budget. Pulling a child of a deferred DNS screen into the shell fails review. |
| 20 | Design system consistency | 7 | 9 | Shared controls, keyboard navigation and two-theme checks preserve the established workflows and Marketplace Discover. |
| 21 | Accessibility and responsiveness | 8 | 9 | Keyboard recovery at double zoom, reduced motion and reader checks across review, expiry and cancellation passed. Native VoiceOver was not exercised. |
| 22 | API consistency | 9 | 9 | Directory responses fail without partial data. DNS operations preserve distinctions between denial, stale state and outages. |
| 23 | Domain and infrastructure separation | 7 | 9 | Preflight, owner and storage policy are isolated from Kubernetes discovery and HTTP delivery. |
| 24 | SDK and client reuse | 9 | 9 | Existing typed callers and caller-specific grants are retained. Generated compatibility checks remain clean. |
| 25 | Concurrency and cancellation | 9 | 9 | Directory page limits, aborted reads, overlapping transfers and concurrent receipt operations passed race checks. |
| 26 | Error handling | 9 | 9 | Safe SDK mapping preserves deadlines, cancellation, throttling and status. Failed delivery cannot append another error. |
| 27 | Logging and observability | 8 | 9 | Bounded delivery failure logging uses request identity and counts, without recording response content. |
| 28 | Persistence and recovery | 8 | 9 | Commit rollback, ambiguous acknowledgement, reopening and whole-store restoration preserve linked receipt history. |
| 29 | Contract management | 9 | 9 | Generated client checks and compatibility with the published RC102 API passed. |
| 30 | CPU efficiency | 8 | 9 | At 87,600 entries the cold median fell from 14.25 ms to 8.00 ms. Longer warm and helper comparisons differed by less than 0.5%. See the [paired measurements](phase-19-39-verification.md#backup-status-under-controlled-load). |
| 31 | Memory and allocations | 9 | 9 | Cold status allocation is under 21 KB at 87,600 entries. The ten-Secret fixture separately measures live heap between object reads. |
| 32 | API request economy | 8 | 9 | One fetch per shared stack object. Disabled or unresolved storage and networking bookmarks make no target reads. |
| 33 | Caching and invalidation | 8 | 9 | Synthetic polls, committed record changes, rollback, caller mutation and grant changes exercise invalidation. |
| 34 | Scaling and bounded work | 9 | 9 | 128-page limit even with distinct empty pages. Large inventory, 1,000 promotions and 87,600 backup entries exercised. |
| 35 | Storage and I/O | 8 | 9 | No updates during 50 journal reads. A second local database retained unrelated state, linked IDs and the untouched original. |
| 36 | Performance regression controls | 9 | 9 | Regression gates cover route bytes, response counts, deferred imports and reproducible fixture sizes. |
| 37 | Test coverage and depth | 9 | 9 | Failure-first browser and server regressions, schema checks and scale fixtures complement statement coverage. |
| 38 | Testability and isolation | 9 | 9 | Disposable stores, fake upstreams, clock-controlled timing and independently testable decisions isolate failures. |
| 39 | Local and CI parity | 8 | 9 | [Hosted verification](phase-19-39-verification.md#hosted-verification) confirmed the contracts and native image tests on AMD64 and ARM64. Local checks reject skipped tests, ignored failures and incorrect runner bindings. |
| 40 | Failure recovery | 9 | 9 | Lost replies, rollback and restart show zero repeated submissions. Discard and upload release admission after upstream errors. |
| 41 | Regression prevention | 9 | 9 | Tests reproduce skipped native work, wrong architecture, newly eager imports and invalid approvals before fixing them. |
| 42 | Repeatable qualification | 9 | 9 | Revisions, pinned analyzers, matched samples, retained counterexamples and workload-specific limits are recorded. |
| 43 | Documentation and operability | 9 | 9 | Updated handoff, qualification, scoring evidence and recovery path distinguish deployed and local revisions. |

## Sequence and ownership

| Phase | Evidence required before reassessment |
| --- | --- |
| [17](rc101-review/roadmap.md#phase-17) | Web delivery, route policy and VM placement. Change one networking rule without touching the shell. Measure six cold routes, first interaction and recovery. Test namespace and identity transitions across architectures. Preserve existing UI, controller contracts and Marketplace. |
| [18](rc101-review/roadmap.md#phase-18) | Status reads and promotion history. Keep archive verification and recovery intact, measure cold and warm reads and verify old and new receipts across restarts, failures and reversals. No threshold without capacity evidence. |
| 19 | Architecture and change cost. Reassess the highest remaining orchestration and import coupling in the shell and server. Select two independent feature changes. Make each change with domain tests and no shell or cross-feature edits. Measure cycles, duplicate blocks, complexity, unused code and generated contracts before and after. |
| 20 | UI state, consistency and accessibility. Characterize another high-risk review workflow, separate business decisions from effects, share existing focus and keyboard behavior. Exercise both themes, touch, zoom, reduced motion, screen reader behavior and real browser recovery. Obtain design approval for significant workflow changes. |
| 21 | Reliability, build and performance. Compare local and hosted test selection, SDK exceptions and dependency pins. Close remaining cancellation, logging, storage and memory gaps with fault and scale fixtures. Verify representative live behavior only within authorized scope. |
| Further iterations | Reassess the whole table. For each remaining gap name a counterexample, fix or document the constraint, repeat the relevant checks and update the ledger. Retain all safety gates. |

Use isolated worktrees with one integrator for shared paths. Keep changes local until integration is authorized. A new release or lab deployment requires its own scope. For any regression revert the affected caller and implementation together, retain behavior tests and preserve original data. Never recover by replaying an uncertain write or removing a receipt.

## Score ledger at the start of Phase 17

| Area | 7 | 8 | 9 |
| --- | --- | --- | --- |
| Architecture | 6 | 1–5 | — |
| Code quality | — | 7–13 | — |
| Frontend | 14, 16, 20 | 15, 18, 19, 21 | 17 |
| Backend | 23 | 27, 28 | 22, 24–26, 29 |
| Performance | — | 30, 32, 33, 35 | 31, 34, 36 |
| Reliability | — | 39 | 37, 38, 40–43 |

Use the criterion names in the [original table](engineering-review/scorecard.md). The numbers in the ledger are identifiers. Phases 15 and 16 provide new evidence on identity, release pairing, recovery and domain boundaries. The candidate assessment above incorporates that evidence.
