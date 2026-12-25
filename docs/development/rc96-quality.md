# Cluster Desk engineering review and Pi5 qualification

25 December 2026 · [RC95 heap evidence](rc93-95-foundation.md#rc95-follow-up--pi5-heap-investigation) · [Testing standard](testing.md)

Three independent reviewers examined the Go host, first-party integrations and web console at `3546b0d`. The integration pass checked the highest-risk findings against code, failure fixtures and Pi5. No upstream KubeVirt, Longhorn or Kubernetes project is being graded. The findings apply to Cluster Desk's adapters and their callers.

## Priority order

Effort estimates are engineering days for one contributor including focused tests. Effects are acceptance targets or calculations from the stated workload, except where a measured result is explicitly identified. A browser or synthetic fixture is not a production capacity forecast. A reduction in allocated bytes per operation is not the same as an equal reduction in RSS.

| # | Improvement and source at review | Effort | Expected effect and check |
|---:|---|---:|---|
| 1 | Recheck CDI disk and claim identity immediately before KubeVirt hotplug. [Runtime](../../internal/app/runtime.go) | 1–2 d | No write on a late replacement, denial or loss of readiness. Two filtered reads on the successful path. |
| 2 | Bound stalled policy and restore bodies outside backup locks. [Archive](../../internal/app/desk_backups.go) and [remote](../../internal/app/desk_remote.go) | 1–2 d | Four routes hold no maintenance lock while reading. One admitted archive at a time. Roll back cancelled transactions. |
| 3 | Bound module and namespace leaders even when the shared table fills. [Shared reads](../../internal/app/inventory_reads.go) | 1 d | 40 unique blocked reads → at most eight concurrent per class, 80% fewer leaders. Preserve same-key sharing and last-reader cancellation. |
| 4 | Reject incomplete, foreign or looping Ingress evidence during release reuse. [Route guard](../../internal/app/market_publish.go) | 0.5–1 d | One bounded network pager. Detect a repeated token in two reads and permit no mutation on invalid pages. |
| 5 | Drain admitted requests on listener failure as well as termination. [Listener](../../internal/app/listen.go) | 1–2 d | Finish a delayed audit before store teardown on accept failure. Reserve three seconds of the shutdown budget for cancellation. |
| 6 | Give reviewed Longhorn transfers a separate deadline and matching journal lifetime. [Transfer](../../internal/app/longhorn_transfer.go) and [journal](../../internal/app/longhorn_tasks.go) | 1–2 d | An 8 GiB upload currently needs over 273 MiB/s within 30 seconds. A 30-minute ceiling permits about 4.6 MiB/s. Preserve cancellation and ordinary review limits. |
| 7 | Require confirmed Flux generations and typed readiness conditions. [Releases](../../internal/app/market_apps.go) | 0.5 d | No false readiness on absent generations and no panic on malformed conditions. |
| 8 | Unify Longhorn node and disk eligibility. [Disk projection](../../web/src/longhorn-disks.ts) | 0.5 d | Zero positive scheduling decisions from missing or unknown inputs. Verify totals, headroom and grouping together. |
| 9 | Scope certificate activity at the server on every page. [Events](../../web/src/certificate-events.tsx) | 0.5 d | With 1,000 newer unrelated rows, 11 pages → one to find the latest scoped event. Keep UID filtering. |
| 10 | Retry maintenance after a busy cleanup tick. [Maintenance](../../internal/app/desk_backups.go) | 1 d | Recover at the next available 20-second tick instead of losing an hourly opportunity. Bound repeated failures. |
| 11 | Replace VM worker waves with five continuously reusable slots. [Power dispatcher](../../internal/app/desk_tasks.go) | 0.5–1 d | Ten 25-second guests spaced among 40 immediate tasks → 50 seconds from 250. Keep deduplication and review ordering. |
| 12 | Validate nested activity evidence, cursor progress and error handling in one place. [History](../../web/src/activity-history.tsx) | 1–2 d | No render exceptions or endless paging on malformed pages. Purge on authorization loss or scope change. |
| 13 | Add a bounded lifetime for read-only session and history requests. [Data hook](../../web/src/use-data.ts) | 1 d | A stalled GET releases pending refreshes within an explicit budget. Zero automatic mutation retries. |
| 14 | Contain failed lazy built-in routes. [Shell](../../web/src/main.tsx) | 1–2 d | A missing chunk leaves navigation and recovery available. Exercise repeated failure and another route. |
| 15 | Avoid an unbounded main Activity fetch while retaining global search. [Activity](../../web/src/activity.tsx) | 3–5 d | 10,000 → 100 initially transferred and decoded rows, 99% fewer on the full fixture. Require globally correct filtering and stable cursors before replacement. |
| 16 | Replace local deployment lookups with a permission-aware paged join. [App inventory](../../internal/app/market_apps.go) | 2–3 d | 101 → two LIST calls for 100 applications on single pages where authorized. Preserve exact ownership, denial semantics and GET-only roles. |
| 17 | Skip excess Longhorn pages on an empty binding set. [Provider](../../internal/app/storage_provider.go) | 1 d | With no bound claims and 2,000 volumes, 20 pages → one access/availability probe. Preserve denied and missing states. |
| 18 | Make remote S3 retention recoverable above 10,000 objects. [S3](../../internal/app/desk_s3.go) | 3–5 d | A full hourly schedule can hit the ceiling in 417 days. Continue safely at object 10,001, preserve conditional delete and bound each reconciliation. |
| 19 | Store remote receipts incrementally. [Backup sync](../../internal/app/desk_remote.go) | 3–5 d | At 1,000 acknowledged uploads, encode 1,000 receipts rather than 500,500 accumulated entries. Require restart, restore and migration tests. |
| 20 | Reduce allocation churn for Kubernetes list pages and metadata watches. [Client](../../internal/kube/clients.go) and [watch](../../internal/watch/watch.go) | 1–3 d | RC95 sampled about 21 MiB in ListPage and 10 MiB in watch setup/follow across 12 journeys. Target ≥25% fewer bytes on fixture hot paths. Keep page limits, cancellation, malformed-input rejection and caller isolation. |

## Standards

The RC94 to RC95 standards review found inconsistent Longhorn scheduling evidence against the [architecture](architecture.md). Two judgement calls concerned duplicated action-string classification between Go and TypeScript, and a navigation builder with thirteen dependencies. Share cross-language fixtures before removing the compatibility fallback. Generated OpenAPI output matched its source.

## Spec

The RC95 consumer review found missing certificate namespace filtering, incomplete validation of nested history data and inconsistent Longhorn scheduling. The unpaged main Activity view is a separate legacy cost. The combined RC95 retest closed the original gap in screenshot and endurance evidence. No new visual scope was requested. The most consequential of the three standards findings and three implementation findings was contradictory scheduling evidence.

## Go review criteria

- Make [goroutine lifetimes](https://go.dev/wiki/CodeReviewComments#goroutine-lifetimes), cancellation, admission limits and cleanup owners evident at the point of creation. A handler timeout alone cannot interrupt every socket read. Preserve regular write completion during draining and test the forced path.
- Pass caller contexts through storage and clients, release derived resources and preserve error classification. Check cancellation before committing staged data. See [Go cancellation guidance](https://go.dev/doc/database/cancel-operations).
- Keep domain-specific checks close to writes and use shared bounded pagers for common transport work. Avoid generic helpers that erase ownership, scope, partial-read or denial semantics.
- Measure with [Go diagnostics](https://go.dev/doc/diagnostics). Check allocation and in-use space separately. Exercise cancellation, timeouts, malformed data and concurrent changes with deterministic clocks or test servers. The [race detector](https://go.dev/doc/articles/race_detector) covers only executed paths.

## Loop and scoring

Treat scores as engineering judgements for reviewed paths. A 9 requires an independent review with no unresolved material correctness issue in the category, a representative adversarial or scale test and integration evidence. A 10 also requires repeated evidence at realistic scale across architectures and failure modes. A 7 indicates a demonstrated gap. An 8 indicates a fix with residual implementation or coverage risk. Do not round a category up from a passing suite or average away a low category.

For each private candidate, run focused failures first, then the complete development verification and byte comparison of twelve Discover captures. Confirm the Pi5 deployment, claim, ingress, catalog, health and controller identities. Compare authenticated, paginated journeys and idle memory with the prior verified build. Recheck noisy changes. Roll back a reproduced regression or a correctness failure to the last verified image and values. Use fixtures for writes involving actual data or external infrastructure. No public release or Kubelab rollout.

## Implementation and evidence

The review covered the host, console and first-party adapters. Three reviewers identified the initial risks, three assessed the next iteration and implemented isolated fixes, and three independent reviewers assessed the combined work. One coordinator integrated the changes and controlled the Pi5 deployment. All builds in this review are local candidates.

### RC96 · Reliability and bounded work

At `c2fa133`, items 1, 2, 3, 5, 8, 9 and 11 addressed workload identity, shutdown, resource contention and incorrect scheduling evidence.

- KubeVirt checks both the CDI disk and claim again immediately before submission. Eight negative cases cover stale identity, ownership and readiness failures. There are two extra filtered reads on success. The upstream hotplug request names the volume and cannot atomically check its UID.
- A stalled request body no longer monopolises backup maintenance. Admission bounds the number of active archive uploads. Listener failure drains requests before store teardown. The forced path reserves three seconds to cancel and join handlers after 17 seconds of draining.
- Forty different stalled reads admit eight leaders per class. Identical requests can still share work. Five VM worker slots refill independently. The synthetic mixed-duration schedule falls from five slow waves to two slow operations per slot in the illustrated arrangement. Actual guest boot time is outside the dispatcher.
- Longhorn treats missing scheduling evidence as unknown. Certificate history applies namespace selection on every request and checks identity after retrieval.

The combined Go checks, 85 web unit tests, 340 Chromium cases and twelve Discover comparisons passed. Pi5 revision 34 passed the short authenticated run with 317 API reads and a 130 ms step p95. The longer run had slightly higher mean memory than RC95 and lower tail latency. Keep this build as the rollback point.

### RC97 · Read costs and recovery

At `6ce285f`, items 4, 6, 7, 10, 12–14 and 17–20 added bounded inventory checks, cancellation, storage recovery and route-level failure handling.

- The same Ingress pager now checks continuation tokens and namespace scope before a release name can be reused. Empty Longhorn binding sets still probe availability once. The Flux source gate requires current controller evidence.
- Approved Longhorn transfers receive a separate 30-minute ceiling. Review and ordinary calls keep short deadlines. A busy maintenance tick retries at the next available 20-second opportunity, with a five-minute backoff on errors.
- Remote inventory reads stop at 100 pages of up to 1,000 objects. Reconciliation caps uploads and deletes at 100 each. Incomplete evidence permits conditional creation only and prevents deletion. The compatibility format keeps a checkpoint alongside individual receipts. Ten fully populated batches of 100 uploads encode 5,500 cumulative checkpoint entries and 1,000 individual tags, down from 500,500 cumulative entries. Older binaries see the previous checkpoint until the newer code resumes an interrupted pass.
- The web client validates nested activity evidence, rejects looping cursors and limits session and history reads. Route failures preserve navigation. The combined test exposed a timing race in a polling fixture. The fixture now waits for the response before advancing virtual time.
- One projection path serves built-in and extension resources. A 100-row Gateway fixture fell from 1.58–1.59 MB to 349 kB allocated per operation, and from 4.51–4.99 ms to 0.53 ms. The apps fixture remained near 348 kB. Short watch allocations fell from 19,256 to 4,920 bytes per operation. Buffer growth retains the 2 MiB limit.

The combined Go checks, 87 web unit tests, 345 Chromium cases and twelve Discover comparisons passed. Revision 35 passed the short authenticated run with 304 reads and a 132 ms step p95.

**Rollback decision.** The endurance alarms stayed clear, but a real-socket fixture reproduced a truncated download that left a successful audit and a pending journal entry. RC97 had doubled the potential recovery delay from 15 to 30 minutes. Browser p95 also rose from 198 to 249 ms. The latter alone did not establish a regression. Restored the verified RC96 image and values at Pi5 revision 36, checked pod and claim identity and repeated the authenticated browser check with 303 reads and 121 ms p95.

### RC98 · Failure paths and scoped inventories

- A partial Longhorn response now records a failed download before the HTTP abort, without adding JSON to a binary stream. The normal failure audit is 502. Injected journal rollback records a 503 audit and leaves the durable pending entry subject to expiry. A complete rollback of the journal cannot persist the terminal receipt. Client cancellation has a separate status.
- Delayed scheduled archives retain their original keys. A recent modification time allows a late occurrence to reach the authenticated creation-time check. Files with both an expired occurrence and backdated modification time are skipped. Remote ordering still follows the occurrence. A single pass maintains the newest 100 entries. Apple M1 synthetic allocation fell from 3,263,066 to 1,457,202 bytes at 10,001 objects and 25,947,912 to 11,554,488 bytes at 87,600. Both reductions are about 55%, excluding network and database commits.
- Module tests now reject missing and oversized lists. Watch fixtures cover buffer growth and the upper bound. Flux repository and release views share readiness logic. Six previously positive invalid cases now withhold Ready.
- Item 16 replaces 101 requests with two on the 100-app lab fixture. The legacy Helm inventory projects each authorized page before reading the next. A first-page 403 retains named GET access. A failed continuation, foreign namespace or duplicate row discards the result. Detail reads share one Deployment response. A namespace with many unrelated Deployments can still cost more to scan than a few individual reads. The bundled charts label Pod templates, so selecting by that label on Deployment metadata would lose valid installations.
- Items 14 and 15 cover sign-in and panel chunk recovery and scoped Activity reads. The initial request asks for 100 records. Next requests a continuation and Previous uses local rows. Localized global search, filtering or custom ordering can still request a full scoped snapshot. Refresh after expansion retains that cost until navigation or a scope change.

**Changes after independent review.** Stopped `fdacf8c` before deployment. The reviewers found a regression in the projection limit, incomplete resource evidence, Activity refresh errors and recovery gaps in backup maintenance. Each failure was exercised before the fix. The integrated build at `313d6e8` includes the following corrections.

- Ordinary Kubernetes projection keeps the 8 MiB response budget. Discovery and custom viewers retain 512 KiB. A 100-item page with 6 KiB annotations fits only the larger budget. Untyped extension responses fail. A malformed Deployment never contributes a partially decoded object to runtime checks. The Longhorn probe and legacy app inventory validate the raw list envelope because client-go's dynamic decoder normalizes missing or null items into an empty list.
- Unchanged session checks preserve the current Activity page. A persistent 401 cannot cause a session-driven read loop. A manual refresh invalidates the old cursor immediately. Changed grants clear scoped state. Chromium covered focus, denial and a delayed refresh.
- A malformed or out-of-prefix S3 key aborts the pass before ownership changes. Backup body rejection closes stalled HTTP/1.1 reads, including on busy admission. The scheduler separates cleanup from failed scheduled backup retries. A missing backup key leaves the last archive intact while expired activity can still be pruned.

**Integration.** The development gate passed with Go race detection and vet, 87 web units, 355 main Chromium cases and the additional browser suites. Twelve Discover captures at 390, 1440 and 2880 pixels in both themes matched the established baseline byte for byte. Pi5 revision 37 passed 12 authenticated journeys with 290 reads and 133 ms step p95. Idle memory was 15.15 MiB after 142 seconds. Live History checks passed for paging and scope. Only one Marketplace event and zero certificate events were present, so the cross-namespace and scale cases rely on fixtures.

### Storage performance review

The first review of the fixed host left performance at 8 pending a benchmark that included the SDK and durable state. The [full reconciliation fixture](../../internal/app/desk_remote_benchmark_test.go) uses loopback TLS and the production SDK with pre-rendered XML. It checks a conditional upload, an intermediate receipt, a conditional download, a verified restore into scratch space and the final bbolt commit. The repeated-token test now uses different objects on consecutive pages to isolate the cursor failure. These are test-only additions after the Pi5 build.

| Initial keys | LIST calls | Median elapsed | Median bytes allocated per pass |
|---:|---:|---:|---:|
| 10,001 | 11 | 132.03 ms | 36,503,784 |
| 87,600 | 88 | 730.18 ms | 325,740,216 |

Three one-iteration runs on Apple M1 with two Go processors include the test server's I/O and exclude fixture generation. Allocation is cumulative, including temporary buffers. Do not treat this as a resident-memory measurement or a Pi5 capacity claim. The test uses one replacement upload per pass. Remote service latency, 100 simultaneous missing objects and peak Pi5 memory during large remote sync remain unmeasured.

```sh
GOMAXPROCS=2 go test ./internal/app -run '^$' -bench '^BenchmarkRemoteS3Sync$' -benchtime=1x -benchmem -count=3
```

The integrated checkout repeated the benchmark once at 149 ms and 679 ms. The full host package passed vet and race testing again after integrating the benchmark. The production executable stayed at `313d6e8`.

## Two-hour Pi5 comparison

Each window collected 241 half-minute observations, 25 paired health and unauthenticated inventory probes and 20 authenticated Chrome cycles with pagination. The three windows completed with zero failed browser reads, alerts or OOMs. The observer confirmed workload identities and restart counts. Each build also passed a short authenticated check and a live History check. The RC95 column uses the quieter repeat from the [prior comparison](rc93-95-foundation.md).

| Metric | RC95 repeat | RC96 | RC97 withdrawn | RC98 retained |
|---|---:|---:|---:|---:|
| Start on 25 Dec 2026, UTC | 08:43:07 | 11:14:59 | 13:55:24 | 16:35:59 |
| API reads | 595 | 608 | 594 | 606 |
| Mean working set, MiB | 18.107 | 19.032 | 17.935 | 17.451 |
| Final idle median, MiB | 14.926 | 15.812 | 14.701 | 14.512 |
| Median after minute 10, MiB | 17.949 | 18.242 | 17.332 | 17.230 |
| Peak after minute 10, MiB | 19.891 | 20.883 | 18.434 | 18.375 |
| Maximum including login, MiB | 41.402 | 43.359 | 60.980 | 40.988 |
| Mean CPU, millicores | 0.650 | 0.646 | 0.645 | 0.648 |
| Step median / p95, ms | 72.5 / 251 | 68.5 / 198 | 65 / 249 | 66 / 213 |
| Dashboard median / p95, ms | 205.5 / 355 | 107.5 / 221 | 214 / 324 | 157 / 256 |
| Discover median / p95, ms | 42 / 112 | 34.5 / 41 | 36.5 / 120 | 36.5 / 122 |
| Reconnect p95, ms | 135 | 153 | 123 | 105 |
| Health p95, ms | 18.6 | 20.2 | 18.2 | 17.4 |

**Decision on 26 December, local time.** Retain RC98 on Pi5. Against the restored RC96 baseline, mean working memory fell 8.3%, warm peak fell 12.0%, CPU was essentially flat and median step time fell 3.6%. Overall p95 increased 7.6%. The dashboard and Discover tails deserve monitoring. Two of twenty Discover visits took 122 and 124 ms. Three visits in the RC95 repeat exceeded 100 ms, compared with none in RC96. The identical visual captures rule out changes to the rendered home screen in those fixtures. They cannot rule out a load-time regression.

A further 12 authenticated journeys on the same RC98 process passed with 304 reads and 117 ms overall p95, against 121 ms after rollback to RC96. Both short RC98 checks had 33 ms Discover p95 compared with 30 ms on RC96. One repeat visit reached 110 ms. This did not reproduce the extent of the endurance difference. Short checks use tighter spacing and cannot replace a two-hour comparison. The observed timing variation does not establish a sustained regression. Use matched cold and warm windows on subsequent builds. The cluster state and pod checks still matched after the repeat.

## Final independent review

The initial review exposed material gaps in reliability, resource limits and performance. RC97 improved memory but failed interruption recovery. At the first RC98 review, session-driven paging, backup cleanup and malformed responses still scored 7 for error handling. The same independent reviewers revisited their findings after fixes. The final table records their assessments after integration, Pi5 verification and review of the full storage fixture. The lowest applicable score determines each category.

| Category | Go host | First-party adapters | Console | Final |
|---|---:|---:|---:|---:|
| Duplication and boilerplate | 9 | 9 | 9 | 9 |
| CPU, memory and storage | 9 | 9 | 9 | 9 |
| Application performance | 9 | 9 | 9 | 9 |
| Hardening and error handling | 9 | 9 | 9 | 9 |
| Code quality | 9 | 9 | 9 | 9 |
| Refactoring and maintainability | 9 | 9 | 9 | 9 |
| Go practices | 9 | 9 | N/A | 9 |

The reviewers inspected source and test cases independently and relied on the integration coordinator and focused test runs for execution evidence. These scores cover the reviewed foundation and adapters. The review does not certify every path in Cluster Desk or the upstream controllers. No live VM hotplug, Longhorn disruption, external S3 operation, AMD64 soak or 24-hour milestone run was performed in this round. Pi5 was the only live deployment. Installed upgrade policy, Plex qualification and Kubelab were unchanged.

Remaining follow-ups include narrowing the page helper to its supported options, removing redundant client construction, consolidating expiry checks and avoiding a full Activity refresh after clearing global controls. Before making capacity claims at the upper S3 limit, collect peak working memory during a large sync on constrained hardware. Repeat the Discover latency comparison separately from any UI work.
