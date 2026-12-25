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
| 15 | Avoid an unbounded main Activity fetch while retaining global search. [Activity](../../web/src/activity.tsx) | 3–5 d | 10,000 → 100 initial rendered rows, 99% fewer on the full fixture. Require globally correct filtering and stable cursors before replacement. |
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
