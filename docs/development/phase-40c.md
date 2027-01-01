# Phase 40C · Idle memory reclamation and workload efficiency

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
   window. Require functional checks, forecast no improvement from a failed
   window, and keep the same seven Pods apart from the server
   rollout. Run focused, race, regression and native checks where available.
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
