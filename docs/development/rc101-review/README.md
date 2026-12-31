# RC101 engineering review

31 December 2026 AEDT · [Source at 6501bbd](https://github.com/zoom-jaredallen/cluster-desk/tree/6501bbd3b06e528e3b794efdf901538b802f63af) · [Evidence](evidence.md) · [Implementation plan](roadmap.md) · [Project roadmap](../roadmap.md)

**Start with release consistency and resource identity.** Over four consecutive Kubelab upgrades, Flux installed the new image alongside the previous chart before reaching the intended pair. Separately, two local probes showed where conflicting or missing type information can survive resource decoding. Both cases have small, observable failure tests. Fix them before moving larger areas of policy.

The broadest maintenance opportunity remains the React console. Phase 12 proved that one route definition can own several decisions. Apply that pattern to the three networking screens after creating room in the cold bundles. A **132-byte** margin on Virtual machines makes even a small shared import consequential.

## Ten priorities

Impact uses the [RC99 method](../engineering-review/README.md#investment-order). Ratings are judgments on a 1–10 scale for maintainability, performance, reliability, productivity, reach and ease of delivery, weighted 25%, 20%, 20%, 15%, 10% and 10%. Multiply the weighted mean by ten. Rank ties favor a reproduced failure. Sequencing accounts for risk and prerequisites. Estimates include focused tests and review. Risk describes the consequences of an incorrect change. High risk touches authority, persistence, release integrity or session isolation. Benefits are proposed targets.

| Rank and scope | Impact /100 | Ratings | Engineer-days | Risk | Expected improvement | Phase |
| --- | ---: | --- | ---: | --- | --- | ---: |
| [1 · Networking routes](roadmap.md#r1-networking-routes) | 85.0 | 10/7/8/10/10/5 | 5–7 | High | A route policy change needs one definition and zero shell edits | 17 |
| [2 · Resource page identity](roadmap.md#r2-resource-page-identity) | 81.5 | 9/5/10/8/9/8 | 3–4 | Medium | Reject contradictory pages before displaying a row, with no extra LIST | 15 |
| [3 · Application assessment](roadmap.md#r3-application-assessment) | 81.5 | 10/5/10/9/8/5 | 5–8 | High | Isolate storage decisions and cut the coordinator’s cognitive complexity from 200 to at most 100 | 16 |
| [4 · Flux release pairing](roadmap.md#r4-flux-release-pairing) | 79.5 | 9/5/10/8/9/6 | 3–5 | High | One successful upgrade per new pair, zero mixed revisions | 15 |
| [5 · Cold delivery](roadmap.md#r5-cold-delivery) | 78.0 | 7/9/8/7/10/6 | 3–5 | Medium | Recover at least 1% spare capacity on each of three tightly budgeted routes | 17 |
| [6 · DNS operations](roadmap.md#r6-dns-operations) | 76.5 | 9/5/10/8/7/5 | 4–6 | High | Test every authorization and ticket outcome independently of provider setup | 16 |
| [7 · Longhorn recovery](roadmap.md#r7-longhorn-recovery) | 75.5 | 9/5/10/8/6/5 | 4–6 | High | Make each backup decision testable before creating any mutation | 16 |
| [8 · VM placement](roadmap.md#r8-vm-placement) | 74.5 | 9/5/9/8/6/6 | 3–5 | Medium | Check the proposed host, architecture and disk identity together outside React | 17 |
| [9 · Backup status](roadmap.md#r9-backup-status) | 70.5 | 7/9/8/6/5/5 | 4–7 | High | Aim below 1 MB per large cache miss while retaining the warm path | 18 |
| [10 · Promotion journal](roadmap.md#r10-promotion-journal) | 66.5 | 7/6/9/6/4/6 | 3–5 | High | Forecast local capacity and protect recovery when storage runs low | 18 |

Allow **37–58 engineer-days** for these ten items, plus **6–10 days** for integrated comparisons, qualification and handoff. Total **43–68 days** for one engineer, excluding waiting on outside approvals and lab availability. Review the estimate after Phase 15. The Flux change spans a second repository. The backup experiment may end with benchmarks alone.

## Scorecard

Reassessment using the [43 named criteria and anchors](../engineering-review/scorecard.md) in their original order. Each row averages the individual scores before weighting. A 5 means inconsistent controls, 7 means sound with visible debt, 9 requires repeatable excellence and 10 requires independent verification. The weighted result remains **81.8/100**, compared with **70.8** at RC99. Phase 14’s projected 84.7 remains unearned.

| Area | Weight | Criteria and individual scores out of ten | Mean | Evidence limiting the score |
| --- | ---: | --- | ---: | --- |
| Architecture | 20% | 1–6 · 8 8 8 8 8 7 | 7.83 | No runtime import cycles found. Several screens still share one orchestration function. |
| Code quality | 20% | 7–13 · 8 8 8 8 8 8 8 | 8.00 | Stable duplicate count and clean web unused scan. 123 Go functions exceed 50 cognitive points. |
| Frontend | 15% | 14–21 · 7 8 7 9 8 8 7 8 | 7.75 | Fast tested table interactions. Placement rules still live in the form and cold routes have little margin. |
| Backend | 15% | 22–29 · 9 7 9 9 9 8 8 9 | 8.50 | Compatibility passed. The page probes and intertwined assessment logic limit confidence. |
| Performance | 20% | 30–36 · 8 9 8 8 9 8 9 | 8.43 | Pi5 stayed within budget. Cold status cost grows with archive history. |
| Reliability | 10% | 37–43 · 9 9 8 9 9 9 9 | 8.86 | Hosted release checks passed. A transient chart mismatch still recurs and local and hosted test sets differ. |

There is no numerical uplift since the [Phase 14 assessment](../engineering-review/scorecard.md#phase-14-assessment). The released revision reproduces that implementation’s main results. The page and Flux findings were already recorded at RC98. Revisit individual scores only with a repeatable exercise, comparable measurements or a demonstrated regression. A higher aggregate score cannot waive a failed gate.

## Work to defer

- **Broad deletion and deduplication.** Confirm downstream use of exported client methods before any removal. Review duplicate tests when changing their fixtures. Avoid merging unrelated domain rules solely because the text matches.
- **Higher browser concurrency.** Chromium dominates hosted verification. The [Phase 12 trial](../phase-12-verification.md) has one complete local pair. Require at least five comparable hosted pairs, 20% median savings, matching test identities, no added retries and reported runner cost before switching.
- **More table and PVC rewrites.** The table profile is fast on this fixture. Capacity already beat the [earlier trial target](../rc98-post-release-review.md) locally. Reopen with a slow trace or an actual retained-memory regression.
- **Automatic deletion of receipts, broader privileges and product redesign.** These require separate decisions. Keep promotion writes off and preserve Marketplace Discover.
