# Refactoring to 9 across all 43 criteria

31 December 2026 AEDT · [Scoring anchors](engineering-review/scorecard.md) · [RC101 assessment](rc101-review/README.md#scorecard) · [Phase 16 evidence](phase-16-verification.md)

The target applies to **each criterion**. Do not use the weighted average as a substitute. The last full assessment scored 15 criteria at 9, 23 at 8 and five at 7. Keep the original scores and record any changes with revision, repeatable checks, contrary evidence, reviewer and a recovery path. A projection, a moved function, a single fast sample or a disabled test cannot earn an increase. Recheck previously passing criteria after changes. Retain failed experiments.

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

Use the criterion names in the [original table](engineering-review/scorecard.md). The numbers in the ledger are identifiers. Phases 15 and 16 provide new evidence on identity, release pairing, recovery and domain boundaries. Reconsider them during the next assessment.
