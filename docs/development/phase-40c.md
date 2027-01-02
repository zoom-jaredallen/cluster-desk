# Phase 40C · Idle memory reclamation and workload efficiency

## Decision · 2 January 2027 AEDT

**Hold the candidate for further testing.** The two ordinary pairs saved
3.6745 and 1.904 MiB of final idle memory. Their mean fell from 19.240 to
16.451 MiB (14.5%). Reconnect met the allocation target. Opening Workloads
missed it, and the second pair had slower tail responses. Keep published
RC103 on Pi5. The [tested candidate](https://github.com/zoom-jaredallen/cluster-desk/commit/bef83e6b263692ab463eaa9e6a5c4559a0a556fe)
is on `codex/phase-40c`. Neither the release nor Kubelab changed.

### Acceptance results

| Check | Result | Evidence |
| --- | --- | --- |
| Preserve about 0.70 MiB of live heap savings | Pass | Final diagnostic medians fell from 6.275 to 5.568 MiB. |
| Save at least 1 MiB final idle in both ordinary pairs | Pass | 18.5% and 10.2% below the corresponding fresh RC103 controls. |
| Cut workload navigation allocations by 20% | Miss | 4.0% scoped and 19.1% across all namespaces. |
| Cut reconnect allocations by 20% | Pass | 26.8% in the matched replay. |
| Preserve interactive performance | Mixed | First Dashboard visits improved. All-namespace first use and p95 were inconsistent. |
| Avoid a material CPU or page fault increase | Pass on this workload | Mean CPU changed by 0 and +0.012 mCPU in the ordinary pairs. Both had fewer faults and zero major faults. |
| Preserve features, pass regression checks and stay within endurance budgets | Pass for the tested paths | Six complete windows, local development suite and native AMD64 and ARM64 CI passed. |

### Six independent two-hour windows

All starts are on 2 January AEDT. A1 and B1 are private diagnostic builds
`29ad365` and `b7be14f` respectively. R1 and R2 are published RC103
(`cc02aac`). C1 and C2 use the same local ARM64 image of `bef83e6` without
the diagnostic patch. Helm revisions 64–69 changed only the server image.
Memory values are MiB. Initial and final are medians of the first and last
20 samples. Active includes the intervening 201 samples, including gaps
between journeys. Latency is the browser step median and p95 in milliseconds.

| Run | Helm | Start | Initial | Active | Final | Peak | Mean mCPU | API reads | Median / p95 | Page faults |
| --- | ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| A1 RC103 + probe | 64 | 06:47 | 18.910 | 20.977 | 19.480 | 64.004 | 0.699 | 635 | 50 / 63 | 32,609 |
| B1 40C + probe | 65 | 08:56 | 17.409 | 19.121 | 17.930 | 64.547 | 0.718 | 594 | 53 / 77 | 29,825 |
| R1 RC103 | 66 | 10:59 | 16.928 | 21.305 | 19.905 | 64.777 | 0.693 | 593 | 51 / 90 | 33,418 |
| C1 40C | 67 | 13:00 | 16.278 | 18.004 | 16.230 | 64.910 | 0.693 | 594 | 50 / 68 | 29,734 |
| R2 RC103 | 68 | 15:01 | 18.014 | 20.078 | 18.576 | 66.051 | 0.697 | 592 | 49.5 / 66 | 32,169 |
| C2 40C | 69 | 17:03 | 16.945 | 18.195 | 16.672 | 63.738 | 0.709 | 579 | 51 / 76 | 30,907 |

Each independent gate verified 241 host samples, 25 health and anonymous
inventory probe pairs and 20 authenticated browser cycles with paging.
Across 12 hours there were no alerts, lost leases, slow SQL, unexpected
restarts or major page faults. The largest peak was 66.051 MiB against a
192 MiB ceiling. Maximum growth between hourly medians was +0.162 MiB
against a 16 MiB limit. Faults are cgroup counter deltas sampled separately
every 30 seconds, with endpoints within three seconds of the windows.

First Dashboard steps after the opening idle period took 62 to 45 ms and
46 to 35 ms in the two ordinary pairs. The first all-namespace step took
72 to 46 ms and 47 to 88 ms. Its p95 moved from 105 to 62 ms and 57 to
81 ms. Reconnect p95 moved from 78 to 77 ms and 71 to 77 ms. The pooled
ordinary median went from 50 to 50.5 ms and p95 from 78 to 72 ms. Pooling
hides the second pair's regression. Each per-step p95 is the second-highest
of only 20 values. The diagnostic pair also showed higher p95 (+14 ms).

### Which work changed

The private replays ran after the gates passed. Allocated KiB measure
process-wide counter differences between checkpoints. Each checkpoint
forces collection and can empty scratch pools. These are individual
observations with background activity, not isolated request costs.

| Browser interval | RC103 KiB | 40C KiB | Reduction |
| --- | ---: | ---: | ---: |
| Scoped Workloads | 733.0 | 703.4 | 4.0% |
| All namespaces | 931.6 | 753.5 | 19.1% |
| Next and Previous | 375.9 | 241.1 | 35.9% |
| Reconnect | 784.0 | 574.0 | 26.8% |
| All four | 2,824.4 | 2,272.0 | 19.6% |

Both replays completed one scoped and three all-namespace workload reads.
Each completed read listed all six kinds once. An additional scoped request
was cancelled during the first Deployment read on scope change in each
replay. In order of initial scoped read, all namespaces, reconciliation
and reconnect, server durations were 23.1, 30.3, 20.3 and 27.6 ms on RC103
versus 25.8, 29.9, 21.5 and 29.4 ms on 40C. Each completed scoped response
set supplied 33,070 bytes to the decoder, and each all-namespace set
213,334 bytes. The inputs were unchanged.

| Decoded bytes per completed list | Scoped | All namespaces |
| --- | ---: | ---: |
| Deployment | 15,368 | 50,001 |
| StatefulSet | 101 | 101 |
| DaemonSet | 99 | 6,979 |
| Job | 94 | 44,131 |
| CronJob | 98 | 98 |
| Pod | 17,310 | 112,024 |

A separate timed trace on RC103 showed the follow-up read starting 404 ms
before Next. The [watch bootstrap](../../internal/watch/watch.go) invalidates
the list to cover changes between the initial GET and establishment of the
watch. The apparent paging cost includes this reconciliation. Dropping it
could leave stale data. Preserve it and existing per-caller sharing.

[The list reader](../../internal/kube/list_page.go) now streams into cleared,
reusable storage. The arm64 Mac benchmark with 100 synthetic rows, five
runs per build, reduced the median for the apps group from 348,387 to
10,965 B/op and 244 to 197 allocations/op. It used local Go 1.27.5.
The end-to-end comparison used the pinned Docker build. Across the full
diagnostic windows, cumulative allocation fell from 167.8 to 152.7 MiB.
The number of browser reads also varied.

In a separate warm test, each build handled three alternating batches
of 12 direct GETs per scope without profiling collections. Median allocated
KiB per request fell from 169.1 to 91.1 scoped and 677.2 to 168.0 across
all namespaces. Median batch elapsed time per request increased from
16.6 to 18.2 ms and 22.3 to 24.5 ms respectively. These small samples
include network and observer costs. They do not demonstrate a speedup.

### How much did explicit reclamation help?

The candidate's forced collection counter advanced twice, around 6 and
111 minutes. Across the adjacent 15-second readings, released heap rose
by only 0.258 and 0.062 MiB respectively. The control had no forced
collections. Both had 70 total collections between first and last ticks.
Final free heap medians were 2.633 and 2.023 MiB, while unused space in
occupied spans was 4.324 and 4.143 MiB. The latter cannot simply be returned
as free pages. The observed changes around the callbacks are net changes
and do not isolate their effect.

The comparison bundled the validators, scratch buffers and idle policy.
Both ordinary pairs ran control first on one Pi5. The earlier RC103
observation of 16.371 MiB is still below C2. These results establish a
saving against the matched controls, with no guaranteed absolute floor.

**Next experiment.** Retain the validator and bounded buffer changes for
review. Compare them with and without [the idle callback](../../internal/app/idle.go)
in reversed order. Require a repeatable incremental saving before enabling
forced reclamation in a release. Profile watch setup, gzip decoding and
server time separately during repeated cold navigations. Preserve password
cost, catalog verification, access checks, query scope and watch freshness.

### Verification and recovery

The full `make verify-development` run passed, including Go race tests,
vet, contracts, chart, updater, SDK and browser checks (669 Chromium
tests in the main browser suite). Focused race tests passed three times
after fixing a counter race in the test fixture. The Linux ARM64 Docker
test target passed. The emulated AMD64 health check needed a startup retry.
[Hosted verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53257108157)
passed contracts and both native architectures' image and developer kit
jobs for the tested commit. Dependency and publication jobs were skipped.
No Kubelab workload, live installer or native AMD64 endurance test was run.

Seven standalone image switches produced 32 unsuccessful one-second
homepage polls (three 502 and 29 503) outside the timed windows. Desktop,
phone, keyboard navigation, sign-in, Apps and Discover reload passed after
rollout. Helm revision 70 restored the published RC103 manifest, values,
grants and bound data claim from revision 68. Seven Pods were ready, restart
count stayed at 34 and both leases were current. Health and readiness
returned 200, anonymous inventory returned 401. All seven temporary Pi5
directories and three private image tags and associated digest references
were removed. Promotion writes remain disabled.

## Decision protocol

Compare with published RC103 (`cc02aac`) on the dedicated Pi5. Keep the
[Phase 40B](phase-40b-runtime.md) validator changes and tests. Measure
prior to changing request behaviour. Preserve authorisation, catalogue
verification, read scope, warning and continuation handling, timeouts,
password verification and the complete six-kind inventory.

1. Use two disposable ARM64 builds with identical private diagnostics.
   Capture live heap, free and unused pages, collections and allocations.
   Count workload reads by kind and scope, cancellations, bytes and elapsed
   time. Keep raw data and identities private. Profile only after a passing
   two-hour window. Look for redundant requests before considering merging
   them. Require around 0.70 MiB less live heap and 20% fewer allocated bytes
   on workload navigation and reconnect. Check paging separately.
2. Test a one-shot idle release behind quiet and memory pressure checks.
   Avoid periodic collection. Measure faults and first use after idle.
   Compare two fresh pairs of ordinary images independently of the probes.
   Require at least 1 MiB less final idle working set in **both** pairs.
   Report CPU, response medians, tails, peaks and reads, including adverse
   movements. Hold changes if there is a material regression.
3. Follow the [endurance protocol](testing.md#two-hour-endurance) for every
   window. Reject failed windows and preserve the seven-Pod topology
   apart from the server rollout. Run focused, race, regression and native checks where available.
4. Verify identity, storage, chart, immutable image and grants before writes.
   Stop on drift. Restore the saved RC103 release from Helm revision 63 or
   the verified intervening restoration. Check the manifest, values, grants,
   PVC, readiness, sign-in, Apps and Discover. Remove only study resources.
   No release, change to main or Kubelab deployment.

## What the Go guidance changes

- Track cumulative allocation and retained heap separately. Pair
  [allocation and heap profiles](https://pkg.go.dev/runtime/pprof) with
  [runtime counters](https://pkg.go.dev/runtime/metrics) and container
  samples. Free pages, space inside partially occupied spans and pages
  already returned to the OS have different meanings.
- Start with allocation rate. The [GC guide](https://go.dev/doc/gc-guide)
  explains why lowering a soft memory limit near a transient peak can
  spend more CPU collecting. Keep the existing GC and authentication
  settings. [Go 1.26](https://go.dev/doc/go1.26#io) already improves
  ReadAll. Measure the remaining benefit with the pinned compiler.
- Use [sync.Pool](https://pkg.go.dev/sync#Pool) only for temporary scratch
  buffers. Clear reused bytes, discard buffers larger than 256 KiB, and
  measure cold as well as warm reads. No response or caller state is cached.
  Keep strict decoding, the 8 MiB transport cap and the independent 512 KiB
  viewer limit.
- [FreeOSMemory](https://pkg.go.dev/runtime/debug#FreeOSMemory) forces GC.
  In this trial, an admitted workload list or password request arms a single
  check after six quiet minutes. Require 2 MiB of fully free pages and
  16 MiB of allocations since the previous release. Stop at shutdown.
  An active stream prevents a release. Evaluate CPU, faults and subsequent
  requests before considering promotion.
- Reserve [profile-guided optimisation](https://go.dev/doc/pgo) for a
  representative CPU profile. An idle trace or password-dominated startup
  is a poor proxy for interactive use.

## Private diagnostics

Use [instrument.py](../../scripts/endurance/_phase40c/instrument.py) with
a clean disposable worktree as its single argument, once for each base.
Format the modified Go files, build locally and keep these images private.
The tool adds the Phase 40B counters and numeric replay records. Only after
the independent gate passes, run the Phase 40B workflow checkpoints on that
exact process. P40C rows give start time in Unix milliseconds, kind number
(Deployment, StatefulSet, DaemonSet, Job, CronJob, Pod, workload handler,
numbered from 1), namespace presence, cancellation, decoded input bytes
and elapsed microseconds. The handler includes its Kubernetes calls. Do
not add those durations together. A failed read can have consumed data
without reaching decode. Treat collection counts separately from Phase 40B,
whose protocol prohibited any forced collection during the window.
