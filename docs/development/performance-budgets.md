# Performance budgets for small K3s hosts

Use these checks for new features and changes to existing paths. Identify
which limits are enforced by tests, which are engineering targets and which
numbers describe a particular build. Record a baseline before tuning.

## Enforced checks

| Check | Limit | How to verify |
| --- | --- | --- |
| Dashboard | 150,000 bytes | Initial local JS and CSS, gzip |
| Marketplace Discover, fallback | 205,000 bytes | Same measurement without signed listings |
| Marketplace Discover, signed | 215,000 bytes | Same measurement with 25 fixture listings |
| Marketplace Installed | 225,000 bytes | Same measurement on the signed directory route |
| Two-hour Pi5 working set | Below 192 MiB at every observation | Compare the same container throughout the window |
| Two-hour Pi5 growth | At most 16 MiB | Median of the last 120 readings minus median of the first 120 |

The [browser tests](../../web/tests/offline/performance.suite.mjs) sum unique same-origin
script and stylesheet files after the route settles. They exclude HTML, API
responses and icons. Keep setup, Helm and operation code off the initial
Discover path. The [Pi5 verifier](../../scripts/endurance/gate.py) also checks
timing, resource health, probe results and authenticated activity. Check
[observer compatibility](testing.md#two-hour-endurance) before relying on it.
Change limits only with a measured justification and matching test updates.

## Engineering targets

- **Idle.** Over ten minutes after warm-up with no connected user, aim for
  mean CPU below 5 mCPU and steady working set below 64 MiB. Keep optional
  views dormant. Account for required server maintenance separately.
- **Traffic.** An inactive declarative viewer issues zero background requests.
  Hidden or offline inventory views stop polling. Coalesce resume events into
  one refresh. Count browser requests and upstream Kubernetes calls separately.
  Budget calls per page, including failed optional lookups. Check one reader,
  concurrent readers and distinct identities.
- **Storage.** Document retention, upper bounds and cleanup for each new
  persistent collection. Measure bytes and writes after repeated no-change
  syncs, high churn and pruning. Check free space and preserve unfinished work.
- **Responsiveness.** Record time to usable content, median and p95 steps,
  cold and warm visits, reconnect and recovery to idle. Set feature-specific
  targets in the brief. Investigate repeatable increases above 10% under
  matched conditions, and investigate any correctness or stability failure
  immediately. A single noisy timing does not establish a regression.

## Reproduce a comparison

The current Pi5 baseline is [Helm revision 47, Phase 9](../candidate-qualification.md#phase-9-on-pi5)
at `2a46936`. Retain its complete two-hour window and use the same seven-Pod
observer, scope and schedule for comparisons. Mean CPU was 0.669 mCPU, final
idle median 16.563 MiB, peak 65.531 MiB and median growth −0.330 MiB.
Recheck Dashboard median (53 ms) and reconnect p95 (68 ms) alongside the
595 API reads. These observations do not change the enforced limits.

1. Pin the baseline and candidate commits, toolchain, hardware, power policy,
   storage, data, account scope, browser and sample schedule. Use isolated
   builds and the same browser fixtures. Note any unavoidable differences.
2. With [local prerequisites](testing.md#local-checks) and web dependencies
   installed, run `make performance-local` on each build. Compare repeated
   benchmark results, allocations per operation, upstream calls and route
   sizes. Inspect profiles before optimizing. A lower allocation count may
   coexist with a larger live heap or process working set.
3. For lab claims, run the same [authenticated window](testing.md#two-hour-endurance)
   on the same target. Report sample counts, absolute results, deltas, failures
   and uncertainty. Separate CPU, working set, RSS, heap and disk measurements.
   Recheck suspect changes. Stop promotion on a confirmed regression and
   follow [recovery](release.md#4-recover).

The [RC98 Pi5 comparison](rc96-quality.md#two-hour-pi5-comparison) measured
0.648 mCPU mean CPU, 17.451 MiB mean working set, 40.988 MiB peak including
login and 213 ms browser step p95. These are reference observations for that
specific run. The [AMD64 run](../candidate-qualification.md#15-rc98-mixed-architecture-qualification)
used different instrumentation. Use [Milestone 1 measurements](../evidence/operational-intelligence.md#small-cluster-measurements)
for local request costs only.

## Discover regression check

Use separate empty output directories on the reference and candidate builds.
Run from the repository root after building production assets. On the
development Mac, use the [managed toolchain](testing.md#local-checks).

```sh
export DESK_PERF_CAPTURES="$(mktemp -d)"
echo "$DESK_PERF_CAPTURES"
(cd web && MISE_NODE_VERSION=24 mise exec -- node --test --test-name-pattern='performance budget' tests/browser.test.mjs)
```

Require twelve PNGs per build. Capture signed and fallback Discover at 390,
1440 and 2880 CSS pixels in both themes. Compare with `diff -qr` using the
same browser, fonts, fixtures and scale. Investigate every difference and
inspect the images. Keep the reference intact. Check filters, Back, scroll,
focus and app detail navigation separately.
