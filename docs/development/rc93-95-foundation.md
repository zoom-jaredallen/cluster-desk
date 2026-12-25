# Recovery, observation and efficiency through RC95

25 December 2026 · [RC92 review](rc92-post-release-review.md) · [RC92 Pi5 reference](rc92-performance.md#two-hour-qualification-on-pi5)

Use three consecutive local candidates to separate data protection, user-visible recovery and performance work. Each checkpoint must retain the Marketplace Discover layout and content, the existing installation settings and the current upgrade policy. Leave Kubelab on RC92. Publish no versions as part of this exercise.

## RC93 · Data protection and recovery

1. Before deleting a CDI disk, check the claim against namespaced workload templates and snapshots, including references without live pods. A dependency or unreadable required list must stop the write. Exercise a detached owner-controlled disk, an absent optional API, denied access and stale identity. Avoid changing copy eligibility.
2. Prevent a rejected installer start from becoming retryable Activity. Verify recovery with an injected persistence failure followed by an unrelated audit and restart. Check local start and terminal records across a previous writer and ignore identified imports. Recovery may observe an interrupted submission but must never send it again.
3. Preserve a missed scheduled backup and its filename across retention edits, restart and failed acknowledgement after rename. Cover schedule replacement, disablement and cleanup with a fixed clock. Keep the last usable copy.
4. Run the combined development suite. Compare all twelve light and dark Discover captures with RC92. Dry-run the chart with the existing Pi5 settings and reject unrelated changes. Check the pinned cluster, NVMe root, deployment, data claim, catalog, TLS, other pod identities, restart counts, node health and leases. Roll back a failed deployment to the confirmed good Pi5 revision 17 and check the same identities and protections. Drain or investigate outstanding installer work before switching writers.

### Endurance comparison

Use a fresh isolated authenticated Chrome session and the same two-hour observer schedule as RC92. Confirm Apps survives reload and Discover loads. Start with ten idle minutes, run 20 cycles at five-minute intervals and leave the final period idle. Exercise dashboard, refresh, scoped and all-namespace workloads, pagination, offline recovery and Marketplace. Record 241 host samples and 25 health and protected-inventory probe pairs.

Reject missed cycles, workload identity changes, restarts, throttling, pressure, failed requests, lost leases or observer alerts. Require working set below 192 MiB and growth between hourly medians at most 16 MiB. Compare dashboard and reconnect separately from the aggregate step p95. Report CPU and memory in absolute terms. Recheck suspect regressions using matched runs before changing the release decision. A single pair of runs cannot establish a causal improvement.

## RC94 · Trustworthy observations

- Reproduce truncated and malformed VM task responses in Chromium. Keep pending work visible while retrying reads with bounded backoff. Never resubmit a mutation. Stop observing on lost permission or a valid terminal response.
- Invalidate certificate delivery observations on a same-actor grant change, including late responses. Preserve same-scope navigation and installed workspace compatibility.
- Refresh Longhorn volume evidence on return to the health view, handle failed and recovered reads and avoid presenting the event timestamp as the health sample. Keep five initial dashboard GETs. Preserve explicit Unknown outcomes without automatic replay. Treat the policy for expiring ambiguous submissions separately from observation polling.
- Run the integrated suite and compare Discover with RC92. Exercise affected workspaces through fixtures where Pi5 lacks the optional controller.

## RC95 · Efficiency and maintainability

- Measure Activity first and deep pages against 10,000 rows. Replace repeated prefix scans with a scoped continuation. Retain insertion stability, reject missing anchors and check visibility on every read. Target less than 1 MiB allocated on the dense hundredth page. Measure sparse filters separately.
- Bound consumer history reads, propagate cancellation and report unavailable evidence explicitly. Preserve legacy Activity calls and distinguish empty history from incomplete data.
- Use one validated projection for Longhorn disk totals. Measure search index rebuilds and avoid rebuilding on unrelated renders while preserving freshness, keyboard order and lazy release on close.
- Repeat combined tests and Discover comparisons. Record unresolved risks and evidence for each candidate before any future promotion.

### RC93 evidence on Pi5

Private build `be9418759c2a`, image `sha256:737faa4f8faaa27f155e6f654e3c48de180d4adf5102cb92bca7d352d0545b1d`, Helm revision 18. The combined development suite passed, including 335 main Chromium cases. Twelve Discover captures matched RC92 byte for byte. The original failed-start, older-writer and retention probes passed. Twelve isolated database handoff steps with the actual RC91, RC92 and RC93 writers verified restart observation and completion. The six rendered resources matched after accounting for version and private digest. Optional controller and failure cases used fixtures.

The authenticated window ran 11:26:18–13:26:18 AEDT on 25 December 2026. All 241 host samples, 25 ingress probe pairs and 20 paginated Chrome cycles passed. Seven pods remained ready with no new restarts, memory kills, thermal alerts, slow SQL or lost leases. Both builds peaked at 49.6 °C.

| Same two-hour schedule | RC92 | RC93 |
|---|---:|---:|
| API reads | 568 | 593 |
| Median / p95 step, ms | 65 / 227 | 68 / 248 |
| Dashboard median / p95, ms | 159 / 275 | 217.5 / 306 |
| Reconnect median / p95, ms | 65.5 / 71 | 67.5 / 202 |
| Mean CPU, mCPU | 0.694 | 0.705 |
| Peak / warm median, MiB | 45.805 / 16.133 | 61.168 / 18.758 |
| Final idle median, MiB | 14.693 | 17.361 |
| Change in hourly median, MiB | +0.451 | −0.243 |

Four additional fresh deployments alternated RC92 and RC93 with twelve closely spaced authenticated journeys each. The two pairs gave p95 times of 118 vs 120 and 127 vs 128 ms. These checks do not exclude a slowdown after longer idle periods. Working sets after 142 seconds of rest were 14.56 vs 16.89 and 15.34 vs 16.43 MiB. Memory stayed within budget without progressive growth. The higher idle reading repeated, so the lab fallback is RC92 while the next candidates are evaluated. Retain the recovery changes on the development branch. Recheck idle memory against the same workload before retaining a new build.

### RC94 upgrade policy

For console-managed Helm upgrades, active Longhorn work blocks review and backup. After 24 hours an acknowledged request with no final observation becomes Unknown and stops blocking. If a submission is interrupted for 15 minutes or its acknowledgement is lost, verify the outcome in Longhorn before choosing Upgrade. This confirmation acknowledges the uncertainty for that upgrade only. The review and final backup check bind the confirmation to the same set of retained receipts. A changed set requires another review. The warning discloses no resource names or actors. The check reads the local journal, requires no provider access, never resends commands and does not change the Unknown outcome. Normal task retention still applies. GitOps proposals remain subject to operator review before merge.

### RC94 evidence on Pi5

Rollback to RC92 revision 23 passed twelve authenticated journeys before the next deployment. RC94 `fdf558a` (private image `sha256:7e336d7c5a737ac86d49262e176c99f05014d2d5e915680f82e46aa8edae2863`) then passed the development suite with 81 unit tests, 339 main browser cases and unchanged Discover captures. Focused tests reproduced truncated and malformed VM task results, stale certificate results after a grant change, missing Longhorn volume reads and an outdated upgrade approval. Fixtures exercised optional workspaces. Older installed certificate workspace packages need the updated code for the scope fix.

Revision 24 passed the Pi5 checks and twelve fresh authenticated journeys. It made 316 reads with 117 ms p95 per step. Dashboard, reconnect and Discover medians were 57.5, 59.5 and 27.5 ms. The working set was 19.83 MiB immediately afterwards and 14.79 MiB after 142 seconds of rest, within the RC92 repeat range. This is a short comparison only. It cannot settle the longer idle and startup differences seen on RC93.
