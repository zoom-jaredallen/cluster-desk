# Performance and reliability on small clusters

> Historical RC76 plan. The Pi5 pause, storage limits and 24-hour trial
> below describe that release. For current work use the
> [performance budgets](performance-budgets.md), [lab environments](lab-environments.md)
> and [endurance protocol](testing.md#two-hour-endurance).

## Scope and release decision

RC76 prioritizes phases 1–3. Reduce work on the browser, Cluster Desk pod and Kubernetes API before changing resource requests or limiting the Go heap. Operators must retain the existing Marketplace Discover layout, artwork, themes, search, filtering, installation review and recovery. Keep Plex pending and automatic upgrades off. Pi5 is paused. Use local fixtures and keep release publication and cluster rollout separate.

Integrate and verify one phase at a time. The API change belongs to inventory and its generated clients. The UI owns event routing, rendering, timers and component boundaries. Tests own the browser fixtures, asset accounting and workload simulations. Use existing React, Chromium, Go and bbolt tooling. No new services, client caches, permissions or chart dependencies are required.

The reference revision is 5f000c6. The initial measurements below used the original loopback connection pool. Use the matched harness results in the evidence section for comparisons. On a local Apple M1 with two Go workers, a simulated inventory with 100 VMs and 300 claims used eight upstream lists and about 773 KB of allocations per full request. A disk-only request used four lists and 301 KB. Five overlapping requests with a shared identity used eight lists. Separate credentials used 40. Signed Discover with 25 synthetic offers fetched 252,260 gzip bytes of JS and CSS. Dashboard fetched 179,321. See [historical measurements](../performance.md) for earlier hardware and workloads. Allocation traffic, resident memory and browser payload are separate metrics.

## Delivery status

| Phase | Local status | Release review |
| --- | --- | --- |
| 1. Baselines | Complete | Keep the cost and visual comparisons with the build |
| 2. Inventory, loading and tables | Complete | Deploy generated clients and API together where possible |
| 3. Background work | Complete | Confirm idle and resume behavior on the release image |
| 4. Marketplace scale | Implemented and tested locally | Check controller latency and connections in the lab |
| 5. Interactive performance | Review state and table improvements tested locally | Repeat interaction profiles on fixed hardware |
| 6. Qualification | Local checks complete | Mixed load, hardware qualification and 24-hour soak remain open |

Review phases 1–3 together first. Phases 4–5 are separable follow-on changes. The installation review helper builds on the phase 2 setup split. The phase 4 journal benchmark builds on phase 1. No release number, host image, chart, lab configuration or approval changed.

## Phase 1 · Reproducible baseline and regression checks

1. Build a production web bundle. In fresh Chrome contexts open Dashboard, Discover with and without a signed catalog, and Installed. Count unique local script and stylesheet paths, their generated gzip sizes and requests. Wait for visible route content and dynamic imports. Exclude HTML, icons, API replies and transport overhead. Treat missing assets and failed renders as failures.
2. Capture the Marketplace main area at 390, 1440 and 2880 CSS pixels in light and dark themes with and without signed listings. Compare against the reference build with identical fixture data, browser, fonts and viewport. Do not accept new images to silence a difference.
3. Measure full, compute and disk reads with the same loopback data, server and token. Include simultaneous identical and different identities, cancellation and optional API failures. Track lists, elapsed time and allocated bytes. Add a history-size sweep with ten active records.
4. Keep workload checks deterministic in CI. Investigate repeatable changes above 10% on a matching runner. Do not gate a release on noisy single-run wall times. Track first usable render separately from transfer size.

**Exit criteria.** Reproduce the warning fallback and eager Helm download on the baseline. Preserve comparable evidence after changes. Signed Discover must stay at or below 215,000 gzip bytes, Dashboard at or below 180,000. Keep a separate limit for Installed. No setup or editor chunk on arrival.

## Phase 2 · Remove avoidable work

- **Inventory.** Add optional structured warning metadata alongside the established warning strings. Map lists to compute or disks at the source. Only an explicitly classified, unrelated optional API warning may allow an incremental read. Preserve warnings belonging to the untouched section. A denial, missing metadata, unknown cause, conflicting data, mixed invalidation or reconnect requires full reconciliation. Never keep rows from a lost authorization. Verify old client and server combinations.
- **Discover.** Extract the official website link and pure chart selection helpers. Begin loading setup when an app is selected, alongside its detail request. Defer operation and maintenance components. Keep CSS, text, DOM order and navigation stable. Check stale requests, Back, keyboard focus, setup defaults, YAML validation and recovery.
- **Tables.** Filter and order without mutating caller data, including grouping without explicit sort. Count status buckets in one pass. Test frozen rows, ties, empty results and filters. Keep paged rendering and accessible controls.

**Exit criteria.** Three spaced disk events with a node metrics warning issue three disk reads and zero full refreshes after the initial snapshot. Unknown or denied access still reconciles. The browser budgets pass and all twelve Discover comparisons match. Run type checks, generated contract checks, focused Go and UI tests before integration.

## Phase 3 · Background activity and reliability

Use one route decision for the inventory subscription and query. Keep existing identity, namespace, section and generation boundaries for in-flight coalescing. Cancel obsolete requests and stop event sources and nonessential timers when hidden or offline. Coalesce simultaneous visibility, focus and reconnect signals into one refresh. Retain a full periodic refresh and conservative recovery for event gaps. Preserve the workloads fallback until all watches have bootstrapped.

Migrate compatible read-only timers to the existing visibility helper. Keep authentication expiry, destructive review expiry, server-side work and user-initiated confirmations independent. Never replay a mutation on resume. Restrict local refreshes to the affected data when safe. Continue a full refresh on ownership, permission or ambiguous changes.

**Exit criteria.** No background inventory fetches while hidden or disconnected. One catch-up read on return, no stale data after route or namespace changes and no leaked timers after unmount. Test denied partial responses, a slow in-flight request, mixed events and simultaneous online and visibility events. Check unrelated routes never subscribe. Run the complete development suite.

## Phase 4 · Scale Installed, Apps and Preview

Measure 10, 100 and 1,000 journal records with ten current rows. Limit scans to installation keys. If history dominates, skip decoding only when exact stored bytes match a previously validated superseded operation. Avoid a second persistent source of truth. Verify upgrade, interrupted builds, corruption detection, duplicate identities, recovery and actor isolation. Keep the full journal as the source of truth. Never prune dispatch or retry evidence to improve speed.

For signed launch routes, use bounded parallel live validation with deterministic output. Exercise 1, 10 and 50 routes, missing controllers, slow namespaces, changed ownership, cancellation and partial results. Reject ambiguous or stale links. For Preview, compare the OCI layer descriptor against an available verified snapshot before downloading unchanged data. Keep signature, rollback, rotation and local refresh checks. Measure peak memory with 100 signed listings.

**Exit criteria.** An unchanged valid layer avoids the blob download. A failed verification retains the last good catalog. Slow routes do not prevent independent checks from starting. Live checks remain mandatory before showing Open. Compare results and resource costs against phase 1.

## Phase 5 · Maintainability and interactive performance

Separate shell route decisions from query orchestration. Isolate draft setup, resource review and submission transitions. Add tests for a late reply, an expired token, a changed namespace and a double click. Keep responsibilities explicit across application, API and UI boundaries. Avoid broad component rewrites. Profile filtering, grouping, sorting and paging at 100, 1,000 and 5,000 rows. Optimize repeated work only after profiling. Check keyboard use, narrow layouts, both themes, back navigation and input responsiveness.

**Exit criteria.** Pure state transitions have deterministic tests. A superseded result cannot enable a write. Aim for p95 input-to-next-paint below 200 ms on a fixed throttled browser runner. Report sample count, target device and throttling separately.

## Phase 6 · Qualification, rollout and rollback

Run [the testing standard](testing.md) and compare with the [release runbook](release.md). Begin with disposable data on a constrained local runner. Separate host process, Kubernetes controllers, image extraction, Helm jobs and application workloads. Capture p50/p95 latency, CPU, RSS, working set, GC, disk wait, upstream calls, goroutines and restarts without sensitive labels. Use zero, one and five sessions, a background tab, 100 offers, unavailable optional controllers, concurrent plan requests and slow storage. Exercise interruption and recovery. Repeat on AMD64 and ARM64 when authorized.

| Test | Initial goal |
| --- | --- |
| Ten minutes after warm-up with no connected user | Mean below 5 mCPU and steady working set below 64 MiB |
| Ordinary mixed activity | Peak working set below 192 MiB within the 256 MiB chart limit |
| 24-hour soak | No unexpected restarts, sustained memory growth, controller lease loss or authorization failures |
| Discover and guided install | Identical home screen, usable direct links, no new serial request chain and no duplicate mutation |

Stop on controller instability, memory pressure, incorrect authorization or mismatched release identity. Leave Pi5 paused pending explicit resumption. Allow SSD use only for approved PVCs. Preserve current lab applications, approvals, storage and history. No DNS changes, release tags or automatic upgrades are part of verification.

Roll back a failing phase before proceeding. Restore the preceding UI and API together, retain old warning strings for mixed versions and use full refreshes on incomplete metadata. Keep older records readable and rebuild any derived index from source. In deployment, retain the last verified image digest and known-good configuration. Check readiness, history, visibility and controller health after rollback.

## Reproduction and review

Use the repository toolchain, a working local Chrome installation and an empty kubeconfig. Run from the root with web dependencies installed. The local profiles use loopback HTTP, generated credentials, fixture data and temporary databases. No cluster context is needed.

```sh
export KUBECONFIG=/dev/null
make verify-development
make performance-local
GOMAXPROCS=2 go test -count=1 -v ./internal/catalog -run '^TestDiscoveryScale$/^100$'
go test -race ./internal/app ./internal/catalog ./internal/state
captures=$(mktemp -d)
(cd web && DESK_PERF_CAPTURES="$captures" DESK_TABLE_PROFILE=1 node --test \
  --test-name-pattern='performance budget|table profile|inventory refresh isolates|Guided catalog|Marketplace and Apps' tests/browser.test.mjs)
```

For a visual comparison, use the same capture test on an isolated build of the reference revision. Copy the test harness only, leaving the reference production code unchanged. Compare the two directories with `diff -qr` and require twelve PNGs in each. Inspect any changed image before accepting an intentional change. A gzip budget failure on the reference signed routes is expected. Use `oasdiff breaking` with the reference and candidate OpenAPI documents.

## Local evidence against 5f000c6

### Phases 1–3 · RC76 priority

Production build in local Chrome with identical fixtures. Amounts are generated gzip bytes for unique script and stylesheet paths. Counts in parentheses are observed asset requests. The final column includes the later installer and metric formatting work.

| Route | Reference | Phases 1–3 | Integrated | Limit |
| --- | ---: | ---: | ---: | ---: |
| Dashboard | 179,321 (36) | 179,833 (37) | 179,825 (37) | 180,000 |
| Discover without a signed source | 197,406 (42) | 197,957 (43) | 197,946 (43) | 205,000 |
| Discover with 25 offers | 252,260 (48) | 205,879 (48) | 205,865 (48) | 215,000 |
| Installed | 260,785 (51) | 214,407 (51) | 214,386 (51) | 225,000 |

The signed routes save about 46 KB each. The other two routes grew by one request and under 600 bytes each. Dashboard has very little headroom. Review its import graph before adding any eager dependency. No Marketplace CSS or Discover layout changes. The RC76 captures matched all twelve reference images byte for byte.

The browser fixture confirmed that a node metrics outage no longer forces full reads for disk events. Hidden and offline event sources stopped, resumption produced one full read, and denied partial responses dropped old data before reconciliation. The generated clients keep legacy warning strings. The API comparison found no breaking changes.

On Apple M1, macOS ARM64, two Go workers, 100 VMs and 300 claims, medians from three runs of 30 iterations were as follows. Five-reader results are per overlapping group. List counts are observed on loopback. Scheduling affects whether reads overlap.

| Handler | Upstream lists | Reference bytes | Integrated bytes |
| --- | ---: | ---: | ---: |
| Full | 8 | 723,854 | 723,917 |
| Compute | 4 | 434,804 | 433,763 |
| Disks | 4 | 301,380 | 301,487 |
| Five sharing credentials | 8 | 763,365 | 759,779 |
| Five distinct credentials | 40 | 3,596,799 | 3,593,592 |

The same reads have similar costs on both builds. The saving comes from choosing the smaller read when safe. In the metrics-outage scenario three disk events after the initial snapshot take 12 upstream lists instead of 24, based on the browser request pattern and handler measurements. One disk read allocates about 58% fewer bytes than one full read. This does not imply a 58% decrease in resident memory.

### Phase 4 · Marketplace scale

On disk with ten active rows, the warm summary scan allocates 34,920, 43,608 and 130,008 bytes at 10, 100 and 1,000 total records. The corresponding reference scans allocated 34,912, 173,192 and 1,555,582 bytes. At 1,000 records median elapsed time changed from 7.04 ms to 0.49 ms. This fixture intentionally has 990 superseded rows. A first read, an all-active journal or historical operation lookup still decodes the records. The summary path still scans installation keys and hashes previously recognized bytes. It stores up to 1,024 key and digest pairs per activity store. A miss, restart or changed value goes through normal validation. No migration, pruning or persistent index is required.

Open checks use at most two workers per request under the existing five-second deadline. Tests cover deterministic ordering, cancellation and independent progress with a slow first check at 1, 10 and 50 rows. The registry fixture requested no blob on an unchanged verified layer, fetched a replacement when the restart copy was missing or damaged, and rejected a damaged update. The separate 100-entry signed discovery test reported 9.77 ms cold refresh, 57.5 microseconds p95 query plus encoding over 100 queries, 11,285 bytes maximum page and 27.34 MiB peak RSS for the entire isolated test process. This includes runtime and fixture memory.

### Phase 5 · Interaction and review safety

The installer now binds a review response to the exact draft key as well as its plan digest and recovery operation. This covers namespace, serialized intent, revision and refresh generation even if the server returns the same digest. Invalid timestamps fail closed. The existing submission lock and explicit replay of an uncertain request retain their original roles. The review logic is independent of rendering. Browser tests exercise the guided paths against fixtures only.

Dashboard search formatted two metrics per host by constructing new locale formatters. Reusing the formatter preserves rounding and unavailable values. The optional Chrome profile sorts hosts by CPU and alternates a unique search with clearing it. It verifies the filtered page and a bounded page size. Each run discards two warm-ups and samples 20 events with 4× CPU throttling. Timing covers the input event to a second animation frame, a paint opportunity. It excludes loading the table and is only a local approximation of responsiveness.

| Hosts | Before formatter reuse, p95 | After, p50 | After, p95 |
| ---: | ---: | ---: | ---: |
| 100 | 31.2 ms | 22.7 ms | 27.6 ms |
| 1,000 | 121.7 ms | 25.9 ms | 31.1 ms |
| 5,000 | 602.5 ms | 81.1 ms | 104.4 ms |

The other local verification work ran concurrently. Repeat on an idle fixed runner before using these numbers as a release threshold. Group ordering is covered by correctness tests. The timing scenario does not isolate grouping, navigation or initial render. The integrated captures matched the same twelve reference files.

### Phase 6 · Local qualification and outstanding checks

A time-based run exhausted loopback ports with the test transport's default two idle HTTP/1.1 connections. Twelve still failed with five independent readers. The fixture now retains up to thirty upstream connections for five readers issuing six concurrent list types, plus five downstream connections. Production transport settings are unchanged. The identical two-second benchmark repeated twice passed all five cases. The combined HTTP handler, fake upstream and test process peaked at 44.17 MiB RSS. This is a synthetic stress result. Use fixed iterations for comparisons and run stress experiments separately from browser qualification.

For an idle comparison on macOS, build each binary with its own production assets. Use the same version of kubectl for both. The script runs a local read-only process with a disposable database, a reserved loopback address as a fake upstream, Preview disabled and no connected users. It measures the host process only. Allow 15 seconds to start, then sample RSS and cumulative CPU time every ten seconds for ten minutes.

```sh
go build -o bin/clusterdesk ./cmd/clusterdesk
python3 scripts/performance/idle.py bin/clusterdesk
```

| Ten minutes, zero users | Mean CPU | Median sampled RSS | Maximum sampled RSS |
| --- | ---: | ---: | ---: |
| Reference | 0.083 mCPU | 9.38 MiB | 25.55 MiB |
| Integrated | 0.100 mCPU | 8.55 MiB | 32.50 MiB |

The CPU difference amounts to one hundredth of a CPU second over ten minutes, at the resolution of the local process counter. The higher sampled RSS maximum did not repeat in three paired runs. Sampling every two seconds for 24 seconds after the same warm-up yielded maxima of 31.00, 32.84 and 29.03 MiB for the reference, and 30.44, 32.55 and 27.98 MiB for the candidate. Local builds and tests shared the machine. There is no demonstrated reduction in idle host CPU or RAM.

The first development run timed out once on the paired-theme browser test during concurrent stress testing. The same test passed in isolation on the RC76 subset and integrated builds. A clean integrated `make verify-development` then passed, including Go race testing and vet, generated contracts, 53 web unit tests, 300 main browser tests with 1,008 mounted palette checks, certificate and developer checks. The performance harness and idle sampler unit tests passed separately. No test timeout or budget was relaxed.

For release qualification, repeat the resource checks with the actual Preview feed, representative sessions and production configuration. Keep real controller work and image unpacking separate in the report. The local fixture does not measure container working set, kubectl proxy memory, ARM board storage latency, live Kubernetes load or installed application resource use. The mixed workload target and 24-hour soak on deployment hardware remain open. No live qualification or publication is implied by these results.
