# Phase 9 · Dashboard and inventory performance

Baseline [ceb1fac](https://github.com/zoom-jaredallen/cluster-desk/commit/ceb1faca0773db553987be41a5b3c3d667ea5b8d) includes the QA fixes published after the initial review. Limit this pass to four read paths. Preserve authorization, write previews, caller isolation, wire contracts and the [performance budgets](performance-budgets.md).

## Plan and acceptance checks

1. Mount detailed Dashboard resource rows only while expanded. Keep the summary, three urgent nodes, disk alerts, threshold, keyboard interaction and scoped download. Check refresh while closed and reopen on desktop and mobile. Compare collapsed DOM and heap at 100, 1,000 and 5,000 hosts.
2. Project network Pod identity, labels, ownership, deletion and phase. Keep terminating Pods and exclude terminal ones. Fail closed on incomplete or mis-scoped pages. Share one read within a review and recheck membership for writes. Compare 500 Pods including large annotations and run mixed VM and workload tests.
3. Reuse storage response space within each independent paginated read. Release buffers over 1 MiB between pages. Exercise size limits, closed bodies, cancellation, truncated and denied pages, duplicates, loops, partial results and replacement claims. Compare allocations and peak process memory with 2,000 claims and 2,000 volumes.
4. Project Deployment data for fleet search only. Preserve namespace and Deployment identity, generation, replica health, container identity, partial results and continuation checks. Verify one and five sessions over 500 Deployments. Keep promotion evidence on the existing full read path.

Reduce cumulative allocation at equal upstream request counts. Use repeated runs to assess CPU and elapsed time. Investigate a repeatable slowdown over 10%. Run the development suite after focused regressions.

## Recovery

Revert the affected change on the integration branch and rebuild the previous assets and server together. No migration, cluster edit, persisted cache or change to promotion settings is required. Re-run the affected fixture before resuming qualification.
