# RC92 scalability and maintainability

24 December 2026 · [Ranked engineering review, effort and targets](rc92-engineering-review.md) · [RC91 two-hour reference](rc91-performance.md)

**Pi5 revision 17 passed the short checks and the two-hour test.** We rolled back revision 15 after reproducing a storage regression and retested the fix before accepting it. All twelve authenticated journeys on revision 17 passed. Pi5 reported no throttling, new restarts or failed pods. The other six pods retained their identities.

## Method

The three rounds use private ARM64 builds on Pi5. Each has a separate commit, image and Helm revision. Before deployment, run the development suite, compare the twelve light and dark Discover captures with RC91 and verify the server dry run changes only the expected version and image. Check the existing Pi5 installation, data volume, ingress, catalog checksum and other pods again immediately before and after rollout. Verify the running image, TLS, anonymous rejection, UI bundle and authenticated access.

The short Chrome comparison uses the same account and browser, sign-in, Apps reload, pagination, workload scope changes, offline/online events and Marketplace navigation, with twelve cycles per build. Each cycle times six steps. Percentiles use the sorted sample at floor(0.95 × (count − 1)). The short comparison uses different timing from the two-hour test. Use it for regressions and request traces. It cannot establish steady-state CPU, memory or endurance.

## Round 1 · Recovery, ownership and bounded history

Commit `0d3b879` ran as Pi5 revision 14 with image `sha256:1be49d8f1837629744096ed78e9ca30f38e81d360851e7337c9cc76e081dd842`. The development suite passed, including 79 web units and 332 main Chromium cases, plus certificate platform and developer preview checks. All twelve Discover images matched. No change to automatic upgrades or catalog policy.

| Review priorities | What changed | Boundary to retain |
| --- | --- | --- |
| 1, 2, 11 | Share ownership checks across VM publication paths, guard disk edits and stop cyclic recovery pagination before visiting a repeated page. | Incomplete evidence must block destructive work. Keep namespace and permission checks. |
| 3, 8, 9 | Reset console data on grant changes, contain workspace rendering faults and retry interrupted reads of pending VM tasks. | Losing access clears old rows. Retry observation only. |
| 4–6 | Protect the installer during console updates, separate restored Activity from local recovery and retry interrupted schedules with archive validation. | Keep uncertain operations visible and never repeat an ambiguous mutation. |
| 7 | Rebuild disposable indexes on exclusive open in batches of 512. Maintain them with journal writes. | Keep original records authoritative. Startup costs move to open. A local 16k reopen took about 575 ms and 99.5 MB in cumulative allocations. Peak resident memory was not measured by this fixture. |
| 18 | Generate shared workspace declarations and defer VM-only bindings. | The local cold Certificates fixture fell from 25 to nine JS/CSS files and 213,976 to 197,227 gzip bytes. VM increased by one file and 1,043 bytes. Dashboard increased by 483 bytes. |
| RC91 follow-up | Treat a queued offline event as a gap even if Chrome is already online when the event runs. | Eleven of twelve short RC91 trials hit this race. Keep reconnect and initial load separate in diagnostics. |

### Pi5 journal measurements

Separate ARM64 test processes used a temporary bbolt database, private networking, a two-CPU limit, 16,385 synthetic records and ten current operations. Go reports time and cumulative allocations per operation over three iterations. These are warm server operations. They do not measure browser latency or whole-process memory.

| Operation | RC91 time | Round 1 time | RC91 bytes | Round 1 bytes |
| --- | ---: | ---: | ---: | ---: |
| Lookup by ID | 764.65 ms | 0.083 ms | 52,439,786 | 6,570 |
| Record observation and lookup | 1,157.10 ms | 0.225 ms | 81,336,872 | 58,944 |
| Read ten current installations | 758.08 ms | 0.294 ms | 52,459,282 | 44,485 |

### Short authenticated checks

| Metric | RC91 | Round 1 | Round 2 (rolled back) | Round 3 |
| --- | ---: | ---: | ---: | ---: |
| Completed cycles | 12 | 12 | 12 | 12 |
| Median browser step | 53 ms | 54.5 ms | 54 ms | 52.5 ms |
| Browser step p95 | 1,288 ms | 62 ms | 66 ms | 61 ms |
| Median reconnect | 1,288 ms | 57.5 ms | 57.5 ms | 57 ms |
| Median Discover | 36 ms | 27 ms | 27.5 ms | 26.5 ms |
| API reads during timed cycles | 280 | 317 | 316 | 278 |

Eleven of twelve offline events reached the handler after Chrome was already online on each build. Correct handling of that race accounts for most of the p95 improvement. The all-workloads step varied from 52.5 ms median on RC91 to 59 ms on the final build. The short runs do not establish a general UI speedup. Tracing round 1 showed variable lazy icon loads and a conditional ExternalDNS status read, with two inventory, three workload and two catalog application reads per cycle. Compare request types before interpreting the totals.

## Round 2 · Scoped work and bounded concurrency

| Review priorities | Implementation and evidence | Trade-off or follow-up |
| --- | --- | --- |
| 10 | Limit each wave to five distinct VM guests. In simulated time, 50 full 25-second steps completed in 250 seconds. The task deadline applies through the final preflight and submission. Confirming the same batch ID still returns its original result. | The server accepts **50 unfinished tasks** including observations, previously 100. Larger existing queues drain. Requests beyond capacity get 429. The 50 seconds of headroom do not guarantee delivery through outages. No live VM was powered on or off. |
| 12, 19 | Longhorn returns the winning committed observation, expires overdue work locally and shares observation work between concurrent readers in one scope. The dashboard fixture used five GETs, down from seven. Eight failed observations took nine upstream requests across concurrent and immediate readers. | Successful observations remain refreshable. Failed reads back off for two seconds. Missing timestamps and corrupt records still block updates. Expiry marks uncertainty, never success. |
| 13 | Project volume and claim pages immediately. On the same local Go fixture with 40 LISTs and 4 KiB annotations, retained heap fell from 19.37–19.51 to 0.72–0.75 MiB, about 96%. Binding still checks namespace, name, UID and volume. | Live heap after GC for two synthetic collections of 2,000 records each. Decode work and total allocated bytes remain higher than retained bytes. |
| 14 | Activity reads newest first. The DNS view asks for ten visible entries. On a local 10,000-entry fixture this path took 24.94 µs and 7,584 B, down from 16.92 ms and 10,203,656 B for the old full read. A database failure now surfaces to the caller. | Visibility and filters precede the limit. Sparse matches or continuations can still scan the log. Clients which omit a limit retain their existing full result. |
| 15 | One complete DNS projection returned the same 500 rows in order with five upstream service LISTs instead of 25. | The 2 MiB ceiling includes warnings. Larger responses fall back to paging or return HTTP 413 if even the first page is too large. Review and apply still read independently. |
| 16, 17 | A Flux kind query over ten namespaces took ten LISTs instead of 60. Named certificate selection took one instead of five and reached row 501, with the original field restrictions. | Install the REST host before a newer MCP adapter. Previously complete Flux kinds still filter locally. |
| 20 | The browser uses only a settled directory from the mounted page, matching the namespace and login scope, sampled less than 30 seconds ago when consulted. A fresh Certificates section needed zero additional GETs instead of one. Stale and changed-scope tests each issued a new GET. | No global cache. The optional reporting hook falls back cleanly on an older ABI 2 workspace host. Detail and write checks are independent. |

### Search cost

A local Node run bundled the actual navigation module with Vite. It compared the original filter and sort against the new search code with the same 5,000 VM rows, ten warmups and sixty timed samples. Broad-query p95 fell from 8.46 ms to 0.50 ms. Index construction cost 5.26 ms median and 7.28 ms p95. Retained heap increased by about 812 kB with the index live. The palette releases it on close and rebuilds it when choices change. A one-off search can see little benefit. Exact, prefix and substring ordering and duplicate precedence were compared with the prior implementation.

### Reproduction

Run `make verify-development` at the integrated source revision. Use `go test ./internal/app -run '^$' -bench '^Benchmark(ActivityRead|StorageCapacityRetention|ApplicationJournal|ApplicationJournalReopen)$' -benchmem -benchtime=3x` in an isolated checkout with temporary disk space. Keep the Go toolchain, CPU quota and storage medium fixed when comparing timings. The synthetic tests use temporary stores and loopback fixtures. Real authenticated browser checks read the Pi5 console without modifying guest, disk, catalog or application state.

## Regression, rollback and corrected build

Round 2 (`3b12749`, revision 15) passed the development suite, the Marketplace comparisons, the isolated Pi5 fixtures and the authenticated browser journey. Its capacity benchmark showed much less retained heap but a slower read. Collection time on Pi5 went from 440 to 451 ms. That benchmark also moved some work earlier, so a second test exercised the complete HTTP handler with both upstreams active and all aggregation and serialization included.

The regression repeated in two preliminary comparisons and a balanced comparison. Six batches of five requests per variant gave a median batch mean of **245.06 ms at baseline and 249.98 ms on round 2**. Skipping empty storage-class validation alone still took 247.47 ms. All 90 responses matched. We restored revision 14 as revision 16, confirmed the previous image and bundle, the same data volume, catalog, ingress and other pods, and repeated all twelve authenticated checks successfully.

Round 3 uses the same typed core client’s authenticated REST transport. It decodes one typed page at a time, checks the list kind and version, rejects duplicate fields, contradictory item types and wrong namespaces, then projects only the needed fields. Existing page, byte and cancellation limits remain. An absent initial envelope is an unavailable read. Later bad pages produce a partial read, never complete evidence for a change.

For the final comparison, isolated processes on the same Pi5 ran with private networking, two CPUs and a 256 MiB cap. The same harness called the actual capacity handler against two loopback lists, each with 2,000 objects, 4 KiB annotations and 20 pages. The reference used RC91 storage code, unchanged in round 1. Each build ran six batches of five calls in alternating order. Each response included both totals. SHA-256 matched across **all 60 responses**.

| Median of six batch means | Reference | Corrected build | Reduction |
| --- | ---: | ---: | ---: |
| Whole capacity response | 245.23 ms | 162.53 ms | 33.7% |
| Allocated bytes per response | 73,351,171 | 67,317,626 | 8.2% |
| Allocations per response | 87,894 | 80,392 | 8.5% |

These numbers measure the handler in a controlled fixture. Network latency to a real API server, controller workload and persistent volume sizes vary. The retained heap result measures an intermediate collection, so it cannot be applied to the host working set.

## Pi5 checks on the corrected build

The full development suite passed on source `1a1a82f5e1705c5dbb3d7853b66d284fd9622522`. It included Go race tests and vet, MCP, contracts, chart tests, 80 web unit tests, 335 main browser cases, the certificate platform and developer preview journeys, and all four browser performance budgets. All 12 Discover captures matched RC91 byte for byte across both catalog sources, both themes and all three widths. The final Certificates cold load used 197,616 gzip bytes in nine files, down 7.6% from RC91. VMs used 244,061 in 26 files. Dashboard used 143,646 in six files, up 336 bytes from round 1.

The following are isolated tests on ARM64. They run against temporary data and local test servers. No production disk deletion, VM actions, DNS writes, Longhorn backups or controller changes were used to generate these figures.

- All 30 top-level test executions passed, including the three inventory scenarios. Sequential requests passed 40/40 at 5.15 ms p95. Shared requests passed 40/40 at 6.50 ms p95 using 40 upstream LISTs instead of 320. Deliberate overload returned the expected 96 successes and 24 HTTP 429s.
- The capacity fixture retained 0.7124 MiB after GC, down from 19.40 MiB on Pi5. The committed end-to-end handler benchmark averaged 172.36 ms across three calls. Use the separate paired comparison above for the percentage improvement.
- For 10,000 entries, fetching the ten recent DNS entries took 0.075 ms and 7,765 allocated bytes. Fetching all entries still took 49.78 ms and 10.20 MB, compared with 48.96 ms and 10.20 MB on RC91. The benefit depends on callers using filters and limits. No unfiltered speedup is claimed.

## Deployment and recovery

Pi5 Helm revision 17 uses the private ARM64 image `sha256:1caf62118aa246d6e20144a6d92980da99e5aa87faab140282ae272a848da320`. For recovery, verify the Pi5 deployment UID and digest, volume UID and history, then restore Helm revision 16. This is the first accepted RC92 image. Skip the rejected revision 15. Verify readiness, digest, TLS, catalog, the same PVC, sign-in and authenticated navigation again. The rollback exercise covered switching host code and did not restore or replace the database.

## Two-hour qualification on Pi5

The observer followed the same private revision 17 from 20:39:39 to 22:39:39 AEDT on 24 December 2026. All 241 samples and 25 ingress probe pairs passed. Health returned 200 and anonymous inventory returned 401. Seven pods stayed ready. No new restarts, lost leases, slow SQL, out-of-memory kills or throttling were recorded. CPU temperature peaked at 49.6 °C.

After sign-in and an Apps reload, Chrome completed all 20 scheduled cycles. Each included dashboard navigation, refresh, namespace changes, workload pagination, offline recovery and Marketplace navigation. The table compares the two complete windows. Short diagnostic runs are excluded.

| Metric | RC91 | RC92 |
| --- | ---: | ---: |
| Successful API reads | 574 | 568 |
| Median browser step | 69.5 ms | 65 ms |
| Browser step p95 | 1,482 ms | 227 ms |
| Median reconnect | 1,449.5 ms | 65.5 ms |
| Median Discover | 44 ms | 33 ms |
| Median dashboard | 118.5 ms | 159 ms |
| Dashboard p95 | 249 ms | 275 ms |
| Mean console CPU | 0.661 mCPU | 0.694 mCPU |
| Mean working set | 16.876 MiB | 17.602 MiB |
| Peak working set | 45.145 MiB | 45.805 MiB |
| Change in median working set between hours | +0.335 MiB | +0.451 MiB |

Reconnect accounted for most of the improvement in the slowest steps. The dashboard took longer in the scheduled run. A separate 12-cycle recheck measured 55.5 ms median and 63 ms maximum, compared with 49.5 ms median and 265 ms maximum in the RC91 short test. Those closely spaced requests cannot rule out a slowdown after idle time. Track dashboard timing, CPU and memory in the next scheduled run. Profile unfiltered Activity, sparse cursor scans and cold journal reopening separately.
