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
