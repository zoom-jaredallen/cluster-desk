# Recovery, observation and efficiency through RC95

25 December 2026 · [RC92 review](rc92-post-release-review.md) · [RC92 Pi5 reference](rc92-performance.md#two-hour-qualification-on-pi5)

Use three consecutive local candidates to separate data protection, user-visible recovery and performance work. Each checkpoint must retain the Marketplace Discover layout and content, the existing installation settings and the current upgrade policy. Leave Kubelab on RC92. Publish no versions as part of this exercise.

## RC93 · Data protection and recovery

1. Before deleting a CDI disk, check the claim against namespaced workload templates and snapshots, including references without live pods. A dependency or unreadable required list must stop the write. Exercise a detached owner-controlled disk, an absent optional API, denied access and stale identity. Avoid changing copy eligibility.
2. Prevent a rejected installer start from becoming retryable Activity. Verify recovery with an injected persistence failure followed by an unrelated audit and restart. Check local start and terminal records across a previous writer and ignore identified imports. Recovery may observe an interrupted submission but must never send it again.
3. Preserve a missed scheduled backup and its filename across retention edits, restart and failed acknowledgement after rename. Cover schedule replacement, disablement and cleanup with a fixed clock. Keep the last usable copy.
4. Run the combined development suite. Compare all twelve light and dark Discover captures with RC92. Dry-run the chart with the existing Pi5 settings and reject unrelated changes. Check the pinned cluster, NVMe root, deployment, data claim, catalog, TLS, other pod identities, restart counts, node health and leases. Roll back a failed deployment to the confirmed good Pi5 revision 17 and check the same identities and protections. Drain or investigate outstanding installer work before switching writers.

### Endurance comparison

Use a fresh isolated authenticated Chrome session and the same two-hour observer schedule as RC92. Confirm Apps survives reload and Discover loads. Start with ten idle minutes, run 20 cycles at five-minute intervals and leave the final period idle. Exercise dashboard, refresh, scoped and all-namespace workloads, pagination, offline recovery and Marketplace. Record 241 host samples and 25 health and protected-inventory probe pairs.

Reject missed cycles, workload identity changes, restarts, throttling, pressure, failed requests, lost leases or observer alerts. Require working set below 192 MiB and growth between hourly medians at most 16 MiB. Compare dashboard and reconnect separately from the aggregate step p95. Report CPU and memory in absolute terms. Recheck suspect regressions using matched runs before changing the release decision. A single pair of runs cannot establish a causal improvement.

## RC94 · Trustworthy observations

- Reproduce truncated and malformed VM task responses in Chromium. Keep pending work visible while retrying reads with bounded backoff. Never resubmit a mutation. Stop observing on lost permission or a valid terminal response.
- Invalidate certificate delivery observations on a same-actor grant change, including late responses. Preserve same-scope navigation and installed workspace compatibility.
- Refresh Longhorn volume evidence on return to the health view, handle failed and recovered reads and avoid presenting the event timestamp as the health sample. Keep five initial dashboard GETs. Preserve explicit Unknown outcomes without automatic replay. Treat the policy for expiring ambiguous submissions separately from observation polling.
- Run the integrated suite and compare Discover with RC92. Exercise affected workspaces through fixtures where Pi5 lacks the optional controller.

## RC95 · Efficiency and maintainability

- Measure Activity first and deep pages against 10,000 rows. Replace repeated prefix scans with a scoped continuation. Retain insertion stability, reject missing anchors and check visibility on every read. Target less than 1 MiB allocated on the dense hundredth page. Measure sparse filters separately.
- Bound consumer history reads, propagate cancellation and report unavailable evidence explicitly. Preserve legacy Activity calls and distinguish empty history from incomplete data.
- Use one validated projection for Longhorn disk totals. Measure search index rebuilds and avoid rebuilding on unrelated renders while preserving freshness, keyboard order and lazy release on close.
- Repeat combined tests and Discover comparisons. Record unresolved risks and evidence for each candidate before any future promotion.
