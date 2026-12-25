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

## Qualification record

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

### RC95 results and rollback decision

Private build `d5c2ea6`, image `sha256:b52a576c5c757284ccf10ca2a19df2d13be72761b2e8ab0608894fb0d3d1bc2b`. The initial suite caught an obsolete Activity URL in the guided recovery fixture. After checking the category, page size and namespace in that fixture, the complete development rerun passed. It included the Go race suite, contracts, 84 web unit tests, 340 main browser cases, certificate and developer journeys, and twelve unchanged Discover screenshots.

**Activity.** New tokens use the visible timestamp to locate a group of records. The server verifies the exact anchor against current access and filters. A removed anchor requires a refresh. Existing opaque cursors still work via one scan. Dense rows sharing a timestamp and sparse matches can require additional reads. Marketplace and certificate history request 100 matching entries at a time and offer older entries on demand. The unpaged API remains available. PKI traces and security group history include up to 100 matching actions and warn when limited or unavailable. Registry and provider evidence remain independently visible.

The local Go 1.26.4 bbolt benchmark used 10,000 records with 100 matches per page. Each figure is the median of three five-iteration means, excluding seeding and HTTP. The isolated cursor change measured 0.150 ms on dense page 100. The table uses the integrated candidate with the history filters. Small timing differences on the first page can reflect host load. Allocation counts are per read and do not measure process memory.

| Page | RC94 ms | RC95 ms | RC94 bytes | RC95 bytes |
|---|---:|---:|---:|---:|
| Dense 1 | 0.153 | 0.246 | 59,099 | 59,387 |
| Dense 100 | 20.173 | 0.223 | 7,266,739 | 59,363 |
| One match in ten, page 1 | 1.612 | 1.632 | 451,785 | 452,073 |
| One match in ten, page 10 | 15.116 | 1.404 | 4,602,310 | 448,128 |

**Search and storage.** In a 5,000-VM Chromium fixture the same open, redraws, session check, inventory replacement and reopen produced 15 search index builds on RC94 and three on RC95. Keyboard navigation reached the replacement VM. Longhorn now uses one disk projection for totals and placement. A fixture reporting 961 GiB free out of 960 GiB no longer produces credible-looking totals. Missing, unsafe and negative readings are covered as well.

**Pi5.** Each row is a fresh deployment with twelve authenticated browser journeys, followed by a working-set sample and another after 142 seconds of rest. API reads exclude sign-in and the opening smoke check. These short runs have a different cadence from the two-hour observer.

| Helm revision | Build | Reads | Step p95, ms | End of activity, MiB | After rest, MiB |
|---|---|---:|---:|---:|---:|
| 24 | RC94 | 316 | 117 | 19.83 | 14.79 |
| 25 | RC95 | 291 | 126 | 18.77 | 16.44 |
| 26 | RC94 | 343 | 137 | 20.32 | 14.43 |
| 27 | RC95 | 304 | 112 | 19.80 | 16.45 |

The live Marketplace History view requested the expected category and limit. Two single-row Activity pages matched one two-row request. Reusing a cursor with another category returned HTTP 409. Pi5 had one matching Marketplace record and no certificate events. Populated certificate history, failure handling, large inventories and Longhorn measurements used fixtures.

**Decision.** RC95 used fewer requests in both pairs. Latency varied in both directions. Its idle working set was higher by 1.66 and 2.02 MiB, even though both candidates met the absolute budget. The second RC95 idle sample included 15.76 MiB anonymous memory with no file cache charged to the container. These observations do not establish a leak or identify its cause. Keep RC95 off the shared release path. Before retrying, compare heap profiles on disposable databases of equal size after the same authentication and Activity sequence. Isolate the cursor and history changes from the web bundle. Repeat the paired idle readings before a longer soak.

Pi5 was restored to the exact RC94 image at Helm revision 28. The final twelve authenticated journeys passed with 317 reads, 118 ms step p95 and 14.79 MiB after rest (14.09 MiB anonymous). The deployment identity, bound storage, ingress and catalog matched the earlier RC94 deployment. Other pods and their restart counts were unchanged. No Kubelab deployment, public release or change to automatic application upgrades was made.

## RC95 follow-up · Pi5 heap investigation

On 25 December 2026 we compared RC94 `fdf558a`, original RC95 `d5c2ea6` and corrected RC95 `3546b0d`. All runs used the same NVMe-backed Pi5 deployment, catalog, ingress and bound claim. Helm server dry runs compared all six rendered resources before replacement. The database stayed live, so the runs do not isolate changes to server code, the UI bundle or background traffic.

### What stayed in memory

Private ARM64 builds used a Go build overlay to capture runtime counters and a sampled heap profile (4 KiB sampling rate set during startup). After 12 authenticated browser journeys and 142 seconds of rest, the probe read counters, ran a GC, read them again, then requested an OS page release and took the final profile. No HTTP profiler was exposed. These measurements include profiling overhead. Only the ordinary builds count for qualification.

| Profile run | API reads | Total Go allocations (MiB) | Unreleased idle heap¹ (MiB) | Live after one GC (MiB) | Live after diagnostic release (MiB) |
|---|---:|---:|---:|---:|---:|
| RC94 | 317 | 166.09 | 1.81 | 5.154 | 5.139 |
| Original RC95 | 303 | 163.01 | 3.88 | 5.220 | 5.139 |
| Corrected RC95 | 317 | 147.50 | 2.77 | 5.174 | 5.138 |

¹ Go's `HeapIdle - HeapReleased` before collection measures unused heap space the runtime has yet to release. The cgroup working set includes other memory as well.

Unreleased idle space accounted for about 2.07 MiB of a 2.46 MiB working-set difference between the two original profiles. After collection and page release the live heaps differed by 216 bytes. The profiles give no evidence of a comparably sized retained history or cursor object. They cannot rule out a slower leak.

### Reducing transient allocations

The cumulative allocation profile showed repeated PNG decoding on both versions. The icon path accounted for approximately 19.43 MiB of sampled allocations in original RC95. The fix validates the raster once per digest per catalog snapshot, including concurrent first reads. It caches only the verdict. Each request still requires a referenced digest, reads at most 64 KiB plus one overflow byte and verifies the file hash before consulting the verdict. A catalog replacement drops old verdicts. No GC settings, authentication parameters or browser caching rules changed.

- The patched profile attributed 4.82 MiB to the same path. Total Go allocations across the run fell 9.5% from original RC95. Request counts varied, so these are workload observations.
- Reproduce the warm-read benchmark with `go test ./internal/catalog -run '^$' -bench '^BenchmarkWarmIcon$' -benchmem -count 3`. The local ARM64 Mac measured about 322,416 to 2,345 bytes per operation for a 256-pixel PNG. These are allocated bytes per read, independent of resident memory.
- Race tests cover concurrent responses, corrupt bytes and repair, a truncated raster with a matching digest, and withdrawal of signed branding. `make verify-development` passed, including 84 web unit and 340 main browser tests. All 12 light and dark Discover captures matched the RC92 reference bytes.
- Uninstrumented revisions 31 and 33 each passed 12 authenticated journeys with 317 reads. Step p95 was 118 and 99 ms. After 142 seconds, memory was 15.52 and 16.39 MiB respectively. One reading still matched the earlier elevated range. The short check alone was inconclusive.
- Revision 33 passed the live Marketplace History, two-page cursor and cross-category rejection checks. The live fixture had one Marketplace event and no certificate events. The final executable was built without the overlay.

### Two-hour comparison

Every run passed with 241 contiguous half-minute samples, 25 paired HTTPS probes, 20 authenticated Chrome cycles with pagination, zero failed reads, zero alerts or OOMs and unchanged pod identities and restart counts. The first RC95 observation started shortly after the additional authenticated History check. The repeat used the same revision 33 process after an idle interval and a fresh browser login.

| Pi5 metric | RC94 | RC95 corrected | RC95 repeat |
|---|---:|---:|---:|
| Start, UTC | 04:03:27 | 06:41:28 | 08:43:07 |
| API reads | 595 | 594 | 595 |
| Final idle median, MiB | 15.020 | 14.928 | 14.926 |
| Working-set change, MiB | −0.127 | −0.133 | −0.123 |
| Overall mean, MiB | 18.165 | 18.319 | 18.107 |
| Maximum including login, MiB | 46.328 | 62.012 | 41.402 |
| Median after minute 10, MiB | 16.848 | 17.824 | 17.949 |
| Maximum after minute 10, MiB | 20.387 | 18.996 | 19.891 |
| Mean CPU, millicores | 0.700 | 0.646 | 0.650 |
| Step median / p95, ms | 73.5 / 235 | 72 / 240 | 72.5 / 251 |
| Discover median / p95, ms | 43.5 / 78 | 39.5 / 138 | 42 / 112 |
| Health p95, ms | 18.3 | 17.8 | 18.6 |

**Decision.** Keep revision 33 on Pi5. The original idle gap did not reproduce over either full window. Mean CPU fell 7–8% and the sustained peak declined. The higher first login peak did not repeat and cannot be attributed to the additional login from this comparison alone. Median memory after minute 10 was still about 1 MiB higher. Watch that distribution and Discover tail latency in later rounds. Only 20 Discover timings contribute to each p95. No public promotion, changes to Kubelab or changes to installed application upgrade settings.
