# Phase 9 · Dashboard and inventory performance

Baseline [ceb1fac](https://github.com/zoom-jaredallen/cluster-desk/commit/ceb1faca0773db553987be41a5b3c3d667ea5b8d) includes the QA fixes published after the initial review. Limit this pass to four read paths. Preserve authorization, write previews, caller isolation, wire contracts and the [performance budgets](performance-budgets.md).

## Plan and acceptance checks

1. Mount detailed Dashboard resource rows only while expanded. Keep the summary, three urgent nodes, disk alerts, threshold, keyboard interaction and scoped download. Check refresh while closed on desktop and reopen on desktop and mobile. Compare collapsed DOM and heap at 100, 1,000 and 5,000 hosts.
2. Project network Pod identity, labels, ownership, deletion and phase. Keep terminating Pods and exclude terminal ones. Fail closed on incomplete or mis-scoped pages. Share one read within a review and recheck membership for writes. Compare 500 Pods including large annotations and run mixed VM and workload tests.
3. Reuse storage response space within each independent paginated read. Release buffers over 1 MiB between pages. Exercise size limits, closed bodies, cancellation, truncated and denied pages, duplicates, loops, partial results and replacement claims. Compare allocations and peak process memory with 2,000 claims and 2,000 volumes.
4. Project Deployment data for fleet search only. Preserve namespace and Deployment identity, generation, replica health, container identity, partial results and continuation checks. Verify one and five sessions over 500 Deployments. Keep promotion evidence on the existing full read path.

Reduce cumulative allocation at equal upstream request counts. Use repeated runs to assess CPU and elapsed time. Investigate a repeatable slowdown over 10%. Run the development suite after focused regressions.

## Recovery

Revert the affected change on the integration branch and rebuild the previous assets and server together. No migration, cluster edit, persisted cache or change to promotion settings is required. Re-run the affected fixture before resuming qualification.

## Local comparison · 29 December 2026

The candidate is `0014b6f`. Commit `eee9f31` adds tests for overlapping VM launchers, a recreated namespace and revoked access between pages. All figures use synthetic data on an Apple M5 Max running macOS ARM64, Go 1.27.5, Node 24.24.0 and Chrome 159.0.8154.113. No shared cluster participated.

### Dashboard

One Chromium run per build at 4× CPU throttling, after sorting the host table and collecting garbage through DevTools. The counts cover the entire document. Heap values are decimal MB on the browser device.

| Flagged hosts | Elements before → after | JS heap before → after |
| ---: | ---: | ---: |
| 100 | 1,201 → 901 | 4.30 → 4.19 |
| 1,000 | 3,901 → 901 | 5.58 → 4.26 |
| 5,000 | 15,901 → 901 | 11.29 → 4.55 |

With 5,000 hosts, the 20-sample input-to-paint-opportunity p95 was 31.8 → 22.7 ms. This is a local observation. The performance gate checks the mounted rows and route size. The Dashboard used 148,359 of 150,000 gzip bytes (+24) across six requests. All three Marketplace budgets also passed. Expanding Resource checks still mounts every flagged row. Summaries and the first three urgent nodes still require examining the snapshot while closed.

The original two-frame timer showed a higher median on smaller tables. For example, the 1,000-host median was 13.0 → 20.2 ms in three further runs, even as p95 improved from 25.0 to 22.4 ms. This timer includes the wait for a frame after Playwright input. In a separate diagnostic, dispatching input at the start of an animation frame and observing the first table mutation gave the following results. Each number is the median of three runs of 40 inputs with two warmups.

| Hosts | Input to DOM update, median ms | Input to DOM update, p95 ms |
| ---: | ---: | ---: |
| 100 | 2.4 → 2.0 | 3.4 → 3.1 |
| 1,000 | 3.1 → 2.3 | 5.9 → 3.2 |
| 5,000 | 5.6 → 2.9 | 17.0 → 3.7 |

The frame-aligned two-frame median was 33.3 ms on both 1,000-host builds. These measurements suggest sensitivity to frame timing. They do not establish a field interaction latency improvement.

### Server

Medians from three paired processes per build, swapping the order of the second pair. MB measures **cumulative allocation per operation**. CPU is process user plus system time per operation, including the loopback fixture and amortized startup. Elapsed time comes from the Go benchmark timer. The five-session row measures a whole concurrent batch.

| Operation | MB before → after | CPU ms before → after | Elapsed ms before → after | Kubernetes reads on both |
| --- | ---: | ---: | ---: | ---: |
| Network inventory, 500 Pods | 9.44 → 1.71 | 12.04 → 9.82 | 9.65 → 8.03 | 12 |
| Storage capacity, 2,000 claims and 2,000 volumes | 67.23 → 30.64 | 70.95 → 66.92 | 36.39 → 34.17 | 40 |
| Fleet search, 500 Deployments | 4.86 → 3.25 | 6.42 → 6.01 | 4.91 → 4.73 | 50 |
| Fleet search, five sessions of 500 | 24.97 → 17.02 | 25.80 → 24.43 | 13.33 → 12.63 | 250 |

The network and storage fixtures include 4 KiB annotations. Both readers use the same code to reuse space across pages while keeping each caller and traversal separate. The SDK limits each response to 8 MiB. The 1 MiB reuse threshold applies to buffer capacity between pages. The storage process peak RSS was 47.30 → 46.11 MiB. A separate retention fixture measured 0.733 → 0.730 MiB after collection. Treat retention as unchanged. These results cannot establish Pi 5 working set, idle CPU or endurance.

Both builds passed `make performance-local` with 35 benchmark cases and four route budgets. Some short 30-iteration runs on journal and distinct-reader paths were over 10% slower. With four alternating pairs at 2,000 journal and 300 distinct-reader iterations, the largest median increase was 7.4%. A 1,000-iteration one-Pod network check took 0.364 → 0.356 ms across four pairs. Expect small benefits on a single-node system with little inventory.

### Reproduction

Use isolated checkouts, the managed toolchain from the [testing standard](testing.md#local-checks), and the same Chrome binary. Build each revision with `make web`. For the baseline browser profile only, copy the candidate's instrumented `web/tests/performance.mjs` into the disposable baseline checkout. Leave the production assets untouched.

```sh
mise exec -- uv run --managed-python make performance-local
(cd web && DESK_TABLE_PROFILE=1 mise exec -- node --test --test-name-pattern='table profile|performance budget' tests/browser.test.mjs)
mkdir -p bin
go test -c -o "$PWD/bin/phase9.test" ./internal/app
cd internal/app
export GOMAXPROCS=2
../../bin/phase9.test -test.run='^$' -test.bench='^BenchmarkNetworkInventory$/^500$' -test.benchtime=100x -test.benchmem
../../bin/phase9.test -test.run='^$' -test.bench='^BenchmarkStorageCapacityHTTP$' -test.benchtime=30x -test.benchmem
../../bin/phase9.test -test.run='^$' -test.bench='^BenchmarkFleetSearch500$/^sessions_1$' -test.benchtime=140x -test.benchmem
../../bin/phase9.test -test.run='^$' -test.bench='^BenchmarkFleetSearch500$/^sessions_5$' -test.benchtime=40x -test.benchmem
../../bin/phase9.test -test.run='^$' -test.bench='^BenchmarkStorageCapacityRetention$' -test.benchtime=4x -test.benchmem
```

Record each test process with `wait4` or macOS `/usr/bin/time -l`. Divide total CPU time by the iteration count. Convert peak RSS from bytes to MiB.

## Verification

- `make verify-development` passed on the implementation at `0014b6f`. It covered the production build, Go race checks and vet, contract generation and compatibility, module conformance, Python fixtures, Helm checks, 109 web unit tests, three TypeScript SDK tests and 640 Chromium tests (638 application, one certificate and one developer). All Node suites reported zero failures and zero skips.
- The new Dashboard regression failed against the baseline with 101 hidden rows at both widths. The candidate passed on a 1,440 px light desktop and a 390 px dark phone, including keyboard expansion and threshold persistence. The desktop case refreshed while closed.
- The baseline materialized 256 unused environment variables at a cost of 532 extra allocations for network and 277 for fleet. Both passed the new 64-allocation tolerance. The 88 focused Go cases covered target selection, storage, fleet and related lifecycle behavior. After adding the handoff and namespace tests in `eee9f31`, the full `go test -race ./internal/app` and `go vet ./internal/app` passed again.
- Remote CI, live Kubernetes and endurance checks remain for release qualification. There are no new direct dependencies or API changes.
