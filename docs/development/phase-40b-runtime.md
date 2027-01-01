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
