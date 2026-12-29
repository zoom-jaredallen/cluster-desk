# Phase 10 · Polling and settings reads

Use [Pi 5 Helm revision 47](../candidate-qualification.md#phase-9-on-pi5) as the retained baseline. The deployed build is `2a46936`. The local comparison starts at `9cb9df6`, which adds only qualification documentation. Keep the Pi unchanged during development.

## Scope and acceptance

1. Keep VM health and metrics at 15 seconds. On a stable overview refresh event evidence at least every minute. Fetch complete evidence immediately on identity or health changes, failed launch, migration, explicit refresh and return to the page. Show separate sample times. Keep Events and diagnostic downloads complete. Budget 19 Kubernetes reads for four stable ticks with one launcher, down from 28.
2. Separate display-only backup status from ownership and upload receipts. Keep the journal authoritative for writes, downloads, verification and retention. Check cold starts, concurrent readers, stale state, interrupted commits, malformed records and destination changes.
3. Count profiles, Activity entries and tasks inside one consistent settings transaction without materializing keys. Check memory and disk stores, rollback, replacement and deletion. Avoid new durable counters.
4. Use the existing kind filter only when managed workload detail requires a single kind. Preserve all-kind lists, search, facets, warnings, polling backoff, cancellation and authorization. Expect ten single-page reads for ten namespaces with one kind and 60 for all six.

Exercise focused regressions, matched benchmarks and the full development suite. Check both themes and narrow screens. Treat local measurements separately from the next two-hour Pi run. Recheck the Dashboard median against 53 ms and reconnect p95 against 68 ms.

## Recovery

Revert the affected change and rebuild the UI and server together. Keep the existing remote backup journal, upload receipts and database. No state migration, controller, permissions or deployment changes are planned.

## Local results · 30 December 2026 AEDT

The implementation is `a34bf7d`. The initial browser and allocation assertions reproduced the problems on the baseline. Both VM viewports kept requesting the full event set. Managed Pod detail requested every kind. Settings and remote status allocations grew with history.

### VM diagnostics

A loopback API fixture counted seven requests on opening a healthy VM. The next four refreshes used 4 + 4 + 4 + 7 = **19 reads**, down from 28 (32%). The first four reads always check the VM UID, owned instance, launcher list and metrics. The optional `eventRevision` identifies healthy, stable placement and conditions. No event response is cached on the server. A changed VM, instance or launcher, migration, previous failure, launcher restart, warning or denied read requires full evidence. Older clients omit the parameter and older servers omit the hint.

A warning visible only in Events can take up to four 15-second ticks to appear on a healthy overview. The view retains the prior event time during those ticks. The Events pane always requests a full report. Browser tests exercised offline recovery, timestamps and downloaded JSON on the production bundle. The desktop case also checked manual refresh. The phone used a 390 px dark viewport and the desktop a 1,440 px light viewport.

### Managed workloads

The restricted all-namespace detail view sends the existing kind filter. Ten managed namespaces with six single-page kinds went from **60 lists to 10** (83%). With two workers and 1 ms injected latency per list the median fell from 38.71 ms to 6.51 ms. The all-kind control remained at 60 lists and 38.74 ms. A list with an active facet still needs global counts. Opening search for workloads fetches all kinds separately. The focused browser test started on a Pod, found a Job through search, switched kind and returned to the mixed list.

Keep the existing healthy-response backoff. On Node 24 a synthetic 60-row comparison of two equal parsed lists by JSON serialization cost 16.36 µs. Comparing a stored SHA-256 with a digest of an already encoded 9,446-byte response cost 3.48 µs. That saving excludes encoding, validation, transport and browser overhead. It does not justify introducing another server revision contract.

### Settings and remote backups

Results are medians of three alternating baseline and candidate runs, 30 operations per run on Apple M5 Max ARM64 with `GOMAXPROCS=2`. Each fixture uses the same synthetic records and a temporary database. The remote benchmark primes one status read and displays up to 100 backups.

| Fixture | Time before → after (ms) | Allocated bytes per read | Allocations per read |
| --- | ---: | ---: | ---: |
| Settings, 10,000 Activity rows | 0.194 → 0.076 | 646,069 → 5,748 | 10,059 → 55 |
| Remote, 100 owned | 0.087 → 0.019 | 27,072 → 5,136 | 110 → 18 |
| Remote, 10,001 owned | 2.162 → 0.416 | 1,964,066 → 5,136 | 10,148 → 18 |
| Remote, 87,600 owned | 13.176 → 1.858 | 16,114,680 → 5,136 | 88,200 → 18 |

The disk count still visits each key. The in-memory store reads map lengths. Neither adds a durable counter. The remote status projection belongs to one destination and is validated against the hash of the committed journal inside a read transaction. A cold read or changed journal still decodes the complete record. Warm reads still hash the journal and check pending receipts. The projection cannot grant ownership. Concurrent reads, rollback, caller mutation, corrupt records, interrupted uploads, verification failure and destination changes are covered by tests. Keep the existing full-journal path for all ownership decisions.

These local figures measure request counts, elapsed time and cumulative allocation. The Pi5 endurance window does not normally hold a VM overview open or exercise a large backup history. Use separate fixtures to evaluate those paths without changing the retained comparison workload.

### Reproduction

Use the [managed toolchain](testing.md#local-checks). To measure the baseline, copy the benchmark fixtures from `internal/app/settings_performance_test.go` into an isolated checkout at `9cb9df6`. Build one test binary per checkout, then run each from its own `internal/app` directory. Alternate the pair three times.

```sh
go test -c -o bin/phase10.test ./internal/app
cd internal/app
GOMAXPROCS=2 ../../bin/phase10.test -test.run '^$' \
  -test.bench 'BenchmarkSettingsPoll|BenchmarkManagedWorkloads/parallelism=2' \
  -test.benchtime 30x -test.benchmem
```

## Verification

- `make performance-local` passed. Gzipped bytes were 148,476 for Dashboard, 167,812 for fallback Discover, 175,898 for signed Discover and 184,297 for Installed. All four stayed within budget.
- `make verify-development` passed with the production build, Go race suite and vet, generated API checks, compatibility checks, Python fixtures, module conformance, Helm lint and chart tests. All 109 web unit tests, three TypeScript SDK tests and 643 Chromium tests (641 application, one certificate and one developer) passed with zero skips.
- The focused status concurrency and VM request tests also passed three consecutive runs under the race detector. The handbook link and framework checks passed.
- Local fixtures only. No GitHub workflow, live Kubernetes, external S3, real guest, Firefox or new Pi5 endurance run was performed. Revision 47 remains the retained reference.
