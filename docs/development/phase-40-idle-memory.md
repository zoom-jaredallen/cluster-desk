# Phase 40 · Idle memory on Pi5

## Plan and limits

Use [RC103 revision 55](../candidate-qualification.md#rc103-on-pi5) as the
matched control. Keep revision 47 as the long-term reference. Compare the
same standalone installation, authenticated workload and measurement schedule.
Keep the RC103 chart, data, permissions, signed catalog, runtime defaults,
profiling support and promotion settings. No schema, client or UI changes.

Replace counted repetitions in 17 anchored ASCII validators in internal/app
with the original character classes and an explicit byte range. This includes
the twelve profiled expressions and five more with the same shape for batch
IDs, Compose fields, DNS sites, security groups and guest accounts. Count a
required first character in both bounds. Preserve different first-character
rules. Leave substring limits, Unicode, captures and complex image patterns
alone. Use test-only copies of the old expressions as independent oracles.

## Checks

- Exercise byte and length boundaries, invalid UTF-8, random mutations and
  large inputs. Compare per-batch timings and allocations with the control.
- Require at least 0.5 MiB less retained Go object memory in a matched Linux
  ARM64 fixture. Measure after collection away from the live service.
- Run the full development suite and track both native image builds separately.
- For live testing verify identity, saved values, chart, claim, image, grants
  and rollout health. Require an image-only change. Check authenticated
  navigation, reload, Apps and Marketplace before collecting evidence.
- Follow the [two-hour schedule](testing.md#two-hour-endurance). Require a
  final idle median at least 0.5 MiB below 16.371 MiB, with a consistent
  saving across idle samples. Compare CPU, active memory, API reads, peak,
  browser median and p95 against RC103. Flag regressions even within budget.
  A single pair cannot establish repeatability across separate deployments.

## Recovery

Stop on identity drift, pressure, throttle, lease loss or unexpected restarts.
Preserve partial evidence. If the candidate is unhealthy, verify the deployed
revision and prior RC103 digest, roll the standalone Helm release back to the
saved revision and recheck the manifest, bound claim, grants, browser and
service health. Do not reset storage or change Kubelab. Keep private build
identifiers separate from published RC103.

## Decision · Hold Phase 40

The private candidate [6b64a51](https://github.com/zoom-jaredallen/cluster-desk/commit/6b64a51444a44232daae30a06392b428825d0e92)
passed functional and stability checks. It missed the idle memory and response
time goals. Keep RC103. The isolated object saving did not translate into a
smaller Pi5 working set. Do not promote this candidate on the strength of the
fixture alone.

### Validation and local memory

The test oracle reproduced the original 17 expressions. Across 394,195 input
comparisons there were no differences. This covers boundaries, substitutions
at three positions using every byte, invalid UTF-8, randomized byte changes
and large strings. It does not exhaust all possible inputs.

The first five-run microbenchmark showed a small typical-input slowdown
(3.561 to 3.641 µs). A second test alternated the order of two separately
compiled test binaries for ten pairs. The control used the RC103 validator
files with the same benchmark. Phase 40 was faster in all ten pairs for
each category. Times are medians for batches of 17 checks on the development
Mac. Both allocated zero bytes per batch.

| Input | RC103 | Phase 40 |
| --- | ---: | ---: |
| Typical, 24 bytes | 3.808 µs | 3.609 µs |
| At each limit | 18.530 µs | 14.478 µs |
| One byte over | 18.555 µs | 0.056 µs |

Five runs per version alternated order in isolated Linux ARM64 containers
with four CPUs, 256 MiB of memory, Go 1.26.11, an empty database, synthetic
account setup, signed revision 6 catalog and no external network. The
diagnostic build sampled every allocation and collected four times after
startup. Median retained allocations fell from 5.037 to 4.341 MiB. Compiled
expression allocations fell from 1.720 to 1.019 MiB. The Pi ran the regular
image without profiling changes or forced collections.

An initial local run found mixed-package Go experiment files under ignored
build directories. Those scratch sources were isolated. A clean checkout
passed the full development target including race tests, Chromium (669 main
cases), UI, contract, chart, Python, SDK and vet checks.
[GitHub Actions](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53066408402)
passed contracts and native image and developer-kit jobs on AMD64 and ARM64.
Pull-request dependency review and tag publication were inapplicable.

### Pi5 · 1 January 2027 AEDT

The independent verifier accepted both RC103 (09:14–11:14) and Phase 40
(12:25–14:25) with separate frozen preflights. Each had seven ready Pods,
241 contiguous samples, 25 probe pairs and 20 authenticated browser cycles
with pagination. No OOM, unexpected restart, lease loss, slow SQL, throttle
or observer alert occurred in the candidate window. Four homepage probes
returned 503 during the single-replica rollout before the window. Desktop and
phone checks passed after readiness, including reload, Apps and Marketplace.
There was no live AMD64 comparison or Marketplace installation exercise.

The standalone Helm upgrade from revision 55 to 56 changed only the image.
The private ARM64 manifest digest was
`sha256:3268b0bb111b6ff441ce98bba5591a8b06275d19c1654d564bedf6c58b4feb39`.
The chart and displayed version stayed at RC103. Both binaries had matching
Go versions, build settings and module lists. No promotion writes were enabled.

| Measure | RC103 | Phase 40 |
| --- | ---: | ---: |
| Initial idle median (MiB) | 16.270 | 17.815 |
| Active median (MiB) | 19.438 | 21.367 |
| Final idle median (MiB) | 16.371 | 19.623 |
| Final idle range (MiB) | 16.266–16.805 | 19.363–20.113 |
| Final anonymous median (MiB) | 15.598 | 18.387 |
| Peak working set (MiB) | 64.863 | 65.414 |
| Change between hourly medians (MiB) | −1.207 | +0.070 |
| Mean CPU (mCPU) | 0.711 | 0.696 |
| API reads | 609 | 607 |
| Browser median / p95 (ms) | 50 / 72 | 50 / 74 |
| Dashboard median / p95 (ms) | 52.5 / 61 | 48.5 / 59 |
| Refresh median / p95 (ms) | 51 / 57 | 52 / 59 |
| Scoped workloads median / p95 (ms) | 44.5 / 53 | 42.5 / 54 |
| All namespaces median / p95 (ms) | 52.5 / 59 | 55 / 85 |
| Reconnect median / p95 (ms) | 64 / 74 | 62.5 / 83 |
| Discover median / p95 (ms) | 20.5 / 25 | 20.5 / 24 |

The final 20 samples all exceeded the control range. Idle working set rose
3.252 MiB (19.9%) against a target of 15.871 MiB or below. The median of
anonymous memory rose 2.789 MiB. CPU improved slightly. Browser p95
increased, particularly for all namespaces and reconnect. Those individual
p95 values are the second-highest of 20 observations. This single pair
cannot establish a repeatable latency change or isolate causation.

### Follow-up and recovery

Two separate read-only follow-ups sampled Linux process mappings every
15 seconds for ten minutes, 41 readings per version. The median resident Go
heap mapping was 11.824 MiB for RC103 and 14.684 MiB for Phase 40. Persistent
Go metadata was 3.109 and 3.043 MiB respectively. These readings locate the
increase in the heap region. They cannot distinguish live objects from unused
allocator space or goroutine stacks.

A separate Linux ARM64 replay ran four containers per build, alternating
launch order. After 315 loopback requests and 375 seconds of natural idle,
median Go allocated heap was 5,179 versus 4,458.5 KiB. Unused space within
occupied spans was 3,290 versus 2,905 KiB. This fixture had no authenticated
cluster data and did not reproduce the Pi5 regression. Avoid attributing the
increase to fragmentation without a profile of the same authenticated
workload. The next experiment should instrument both private builds equally
and alternate control and candidate runs with identical warm-up and traffic.
Keep that instrumentation out of release builds.

After checking the cached RC103 digest, revision pair, saved state and server
dry run, Helm restored revision 55 as revision 57. The original chart, image,
manifest, values, grants, Deployment and data claim identities matched.
Seven Pods were ready, both leases were current and aggregate restarts
remained at 34. Health and readiness returned 200 and anonymous inventory
returned 401. Authenticated desktop and phone checks, Apps, Marketplace and
one fresh browser cycle passed. A local recovery checker initially looked
for the saved release JSON in the wrong directory. After correcting that
path, the independent image and health checks passed. The temporary observer
and private image references were removed. Reimport the private build
before any future trial. Kubelab and main were unchanged.
