# Phase 40B · Runtime memory diagnostics

## Protocol

Hold Phase 40. Apply the identical private [probe](../../scripts/endurance/_phase40b/probe.go)
to RC103 at cc02aac (A) and Phase 40 at 6b64a51 (B) in isolated checkouts.
Compile the probe into cmd/clusterdesk only for these local builds. No release
image, new HTTP endpoint, credentials, dumped heap content or request data.
Use ordinary sampling and GC settings. Do not change the chart, Kubernetes
permissions, signed catalog, storage or browser workload.

1. Compare image contents, validate counters locally and run race tests.
2. Check Pi5 identity, grants, storage, active work, image and Helm revision.
   Preserve RC103 revision 57. Admit image-only changes and verify each rollout.
3. Run A1, B1, A2, B2 using the [two-hour protocol](testing.md#two-hour-endurance)
   with fresh sessions and independent manifests. Reject interrupted windows.
   Separate these probes from earlier uninstrumented results. Check live heap
   at previous GC, allocated objects, unused span space, idle unreleased
   memory, stacks, profiler overhead, collections and observed working set.
4. After each window replay sign-in, Dashboard, refresh, scoped and all
   workloads, paging, reconnect, Discover and Installed. Take allocation
   profiles before and after each operation separately from endurance. Compare
   retained bytes, total allocation deltas and sampled allocation stacks.
5. Require both paired comparisons to save at least 0.5 MiB final idle without
   losing functionality or slowing responses for a positive recommendation.
   Identify variation and measurement limits. Only pursue optimisations
   supported by the live evidence.
6. Stop on health or identity drift. Check recorded Helm history and restore
   the original published image, values and grants from revision 57. Verify
   identity, storage, health, sign-in, Apps and Marketplace. Remove only the
   temporary artifacts from this exercise. Leave Kubelab and GitHub unchanged.

## Decision · 2 January 2027 AEDT

**Retain published RC103 on Pi5.** The length checks delivered a reproducible
live-heap saving of about 0.71 MiB. This justifies retaining that implementation
for review. Withdraw the earlier inference that Phase 40 reliably increases
resident memory. The [original comparison](phase-40-idle-memory.md) remains
valid for its particular windows. The end-to-end savings and response-time
effects were inconsistent across trials, so do not claim a fixed resident
saving or promote the branch based on memory alone.

### Endurance evidence

The first four windows used diagnostic commits built locally with Go 1.26.11
for Linux ARM64. A and B differ from their base revisions only by the same
private probe. Each window used the same seven-Pod topology and browser
schedule. Each had its own preflight, isolated sign-in and independent
endurance verdict. At the end I added an ordinary-image pair in reverse order
because the two diagnostic pairs contradicted the earlier result. Revision 62
used the exact manifest digest from Phase 40. Revision 63 restored the
published RC103 image and chart from revision 57. The last two runs had no
probe and no forced profiles.

| Build | Helm | Start AEDT | Initial | Active | Final | Peak | Mean mCPU | Reads | Step median / p95 ms |
| --- | ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| RC103 + probe A1 | 58 | Jan 1 15:12 | 19.852 | 24.523 | 22.959 | 64.348 | 0.703 | 632 | 49.5 / 68 |
| Phase 40 + probe B1 | 59 | Jan 1 17:13 | 18.797 | 22.949 | 20.979 | 63.219 | 0.703 | 609 | 52 / 66 |
| RC103 + probe A2 | 60 | Jan 1 19:15 | 19.824 | 23.340 | 22.002 | 66.344 | 0.719 | 612 | 52 / 90 |
| Phase 40 + probe B2 | 61 | Jan 1 21:16 | 17.547 | 20.883 | 19.477 | 64.938 | 0.705 | 616 | 50.5 / 63 |
| Phase 40 | 62 | Jan 1 23:18 | 18.217 | 20.109 | 17.803 | 65.605 | 0.689 | 595 | 50 / 71 |
| RC103 | 63 | Jan 2 01:19 | 19.577 | 24.105 | 21.863 | 64.617 | 0.707 | 595 | 54 / 109 |

Memory values are MiB. Initial and final are medians of 20 observations each.
Active is the median of 201 intervening readings, including the gaps between
journeys. The first four runs used private commits `b64f2dcfe` and `659f7bec4`.
Ordinary images used `6b64a51` and `cc02aac`. All six windows passed with 1,446
samples, 150 health and anonymous inventory probe pairs, 120 authenticated
journeys with paging, no OOM, lost lease, slow SQL, unexpected restart,
throttle or observer alert. Peak working set and growth met the project
budgets. The maximum increase between hourly medians was 0.213 MiB.

The candidate saved 1.981 and 2.525 MiB of final working set in the two
diagnostic pairs and 4.060 MiB in the ordinary pair. Earlier, RC103 at
16.371 MiB beat Phase 40 at 19.623 MiB. RC103 alone moved 5.492 MiB between
ordinary runs. This is larger than the latest gap. The same binary can have
different page residency after a restart. Installation history, time of day,
timers, contention, observer effects and the variable counts of browser reads
limit attribution. No single instrumented versus ordinary subtraction
isolates the probe overhead.

Mean CPU was equal or lower and aggregate browser p95 was lower in each
new comparison. First-pair median latency rose 2.5 ms. All-namespace p95
rose from 65 to 75 ms in the first pair. Discover p95 went from 31 to
113 ms in the second pair, with two slow steps (113 and 149 ms). RC103
also had outliers, including reconnect p95 of 231 ms in the last run.
Individual p95 values are second-highest observations from 20 cycles.
Unchanged latency is unproven. Future runs should separate client,
network, server and Kubernetes request timings.

### Where the working set moved

Runtime medians in MiB from the final ten minutes. Each diagnostic window
supplied 480 measurements at 15-second intervals. The Linux observer used a
separate 30-second schedule. Columns overlap, particularly live, allocated and
scannable bytes. Do not add them to calculate the container working set.

| Run | Live at last GC | Allocated objects | Unused in occupied spans | Free, unreleased | Stacks | Scannable heap |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| A1 | 6.264 | 6.269 | 4.448 | 6.086 | 1.031 | 3.963 |
| B1 | 5.563 | 5.567 | 4.277 | 5.074 | 1.094 | 3.556 |
| A2 | 6.287 | 6.291 | 4.584 | 5.094 | 1.063 | 3.988 |
| B2 | 5.563 | 5.569 | 4.437 | 3.531 | 1.000 | 3.560 |

- The repeatable difference was 0.700 and 0.724 MiB of live objects. It was
  already about 0.69 MiB at minute eight, before the first scheduled journey.
  This agrees with the 0.696 MiB isolated saving from simplifying 17 bounded
  ASCII patterns. The scannable heap was 0.41–0.43 MiB smaller.
- Unused space within occupied spans fell only 0.17 and 0.15 MiB. The larger
  variable difference was fully free pages still held by Go, down 1.01 and
  1.56 MiB. On the same Phase 40 binary, live memory moved less than 0.001
  MiB between trials while those free pages moved 1.54 MiB. This implicates
  page retention in the variability. It does not prove the cause of the
  earlier regression, which lacked these counters.
- Every run had 70 collections between its first and last diagnostic ticks,
  including five in the final ten minutes. There were zero forced collections
  during each measured window. Total allocation between ticks was
  167.2–168.0 MiB, including about 0.5 MiB at final idle. The observed benefit
  concerns retained state. No repeatable reduction in allocation traffic
  or collection count was visible.
- Free memory is eligible for return to the OS. Unused space inside occupied
  spans cannot be treated as entirely reclaimable.
  [Go runtime counter definitions](https://pkg.go.dev/runtime/metrics)
  and [the Go page scavenger](https://go.dev/src/runtime/mgcscavenge.go)
  describe these distinctions. Runtime-released pages are already excluded
  from the free, unreleased measure.

### Workflow allocation profiles

After each diagnostic window, repeat one fresh sign-in and browser journey.
After a prime and idle checkpoint, sample before and after each action.
Runtime counters measure cumulative allocations across the interval and the
change in live heap after collection. The profile reader runs after the
collected reading, then collects again to keep its buffers out of the next
interval. These forced collections alter reuse and timing. Never include the
replay in the endurance result. The following are medians of four replays,
rounded to KiB.

| Workflow | Allocated KiB | Live change KiB |
| --- | ---: | ---: |
| Sign-in and initial landing | 20,340 | +158 |
| Dashboard | 372 | +28 |
| Refresh | 412 | −1 |
| Scoped workloads | 647 | +157 |
| All namespaces | 954 | +24 |
| Page forward and back | 432 | +1 |
| Reconnect | 800 | +16 |
| Discover | 15 | −211 |
| Installed and return | 252 | +40 |

The sign-in allocation includes a recurring 19,456 KiB sample, consistent
with the [existing password verifier](../../internal/accounts/accounts.go).
Keep its security parameters and concurrency bounds unchanged. Most of that
temporary allocation became unreachable. Negative changes can include earlier
work becoming unreachable. Discover follows a warm signed listing and the
workload screen. A negative delta is not a guaranteed saving from opening it.

Raw site counts are sparse at normal sampling rates and grouped by stack
precedence. They are not population estimates. The total-allocation counter
is the appropriate metric for bytes over a workflow. Sampled Kubernetes frames
appeared for workload and reconnect activity. A separate synthetic, profiled
ten-namespace benchmark on the development Mac compared 60 lists per read
(648,887 B/op) with ten when restricted to Deployment (136,500 B/op).
The latter returns fewer results. It is useful only for a genuine kind filter.
The profile included URL construction, request creation, header cloning,
decoding and the fixture itself. It cannot be extrapolated to Pi5 idle savings.

### Recommended changes, in order

1. Retain the existing bounded ASCII change for review. Expect about 0.7 MiB
   less live heap on this workload. Keep the original expression tests. Do
   not promise a stable absolute working set or a page-load speedup. Low
   remaining implementation effort. Investigate the latency outliers first.
2. Measure duplicate reads on all-namespace navigation, paging and reconnect.
   Record request counts per resource and scope, cancellations, bytes decoded
   and server duration without user data. The three steps together allocated
   about 2.1 MiB per replay, mostly temporary. Only eliminate demonstrated
   duplicate work within the same authorized scope. Preserve freshness, paging,
   all kinds, warnings, deadlines and partial failure handling. Medium effort.
3. If working-set variability remains a priority, test an idle-only page-return
   experiment in a disposable build with an unchanged control. Measure memory
   recovered, page faults, CPU, first navigation after idle and p95. The
   3.53–6.09 MiB free pool is an observation, not a promised saving. Medium
   effort. Avoid periodic forced GC, lower password costs, disabled catalog
   verification, new cache lifetimes or tighter global GC settings.

No additional shipping optimisation was justified by a reproducible increase
in live allocations. Retain both ordinary-image results in future comparisons.

### Verification and final state

The build comparison against each base contained only the identical probe
file in the private command. Local web builds, Go race tests for the console,
application and Kubernetes adapter, vet, ARM64 container health and admission
checks passed. Both local containers emitted numeric counters and completed
two profile requests. All 14 existing endurance tests and seven new analysis
tests passed. The independent gate accepted all six windows on replay.
The [analysis instructions](../../scripts/endurance/_phase40b/README.md)
describe the format and rejection checks. Chart and framework checks passed.
The study did not run native AMD64 jobs, the full application regression
suite, a live installer or an endurance test on Kubelab.

Each standalone change caused four or five failed homepage polls (one 502
and 26 responses of 503 across six changes) during rollout, outside the timed
windows. Readiness, desktop and phone checks, keyboard navigation, Apps,
Marketplace, authenticated paging and reload passed after each switch.

Revision 63 matched the original RC103 chart, image, manifest, effective values,
permissions, Deployment and data claim. Seven Pods were ready, aggregate
restarts stayed at 34 and both leases were current. A further ten minutes
of read-only mapping checks on revision 63 showed a 16.879 MiB median Go
heap region, versus 11.824 MiB after revision 55 on the same published
image. Persistent Go metadata changed from 3.109 to 3.070 MiB. Those are
separate, later mapping samples. The historical increase in the heap mapping
is therefore reproducible on RC103 itself. It cannot be attributed solely
to the validator change. All temporary Pi5 study directories and private
image references were removed. No diagnostic service remains on Pi5.
