# Cluster Desk performance improvements after RC76

## Objective and reference

Make an active console responsive on a single small K3s host while keeping idle CPU, live memory, API load and background writes low. RC76 application code is the reference at 4be33f1. See [previous measurements](performance-reliability.md). This plan adopts selective invalidation, bounded reads, targeted key lookups and separate detail retrieval from the [Portainer CE review](https://github.com/portainer/portainer/releases/tag/2.45.6). Use [keyed invalidation](https://github.com/portainer/portainer/blob/2.45.6/app/react-tools/react-query.ts#L24-L41), [release projections](https://github.com/portainer/portainer/blob/2.45.6/pkg/libhelm/sdk/list.go#L61-L86) and [prefix seeks](https://github.com/portainer/portainer/blob/2.45.6/api/database/boltdb/tx.go#L163-L179) as references. Keep the existing React and Go stacks. Count actual Kubernetes operations behind an HTTP response.

The four phases below are cumulative private Pi5 engineering builds. They are independent of release numbering. No tag, public push, production promotion, Kubelab change, automatic application upgrade, Plex activation or Marketplace qualification is part of these tests. Preserve the Discover home screen, both themes, scoped authorization, controller ownership and read-only rendered manifests.

## Execution contract

One integrator reviews diffs and owns all live changes. Each writer has a dedicated Git worktree, scoped files and local fixtures. Reproduce the problem, implement the smallest fix, run focused regression tests, then hand the commit to the integrator. Update OpenAPI first for any wire change. Keep published API compatibility. Each phase ends with integration review, a Pi5 rollout, a paired measurement and a recorded decision. Use the next phase only after the previous deployment is healthy. Revert a regression or document its actual unresolved cause before continuing.

Record the original deployment UID, pod/image identity, permissions, ingress, storage and Helm revision privately. Save the partial RC76 observation before phase changes. Confirm the host, cluster and NVMe mounts before each deployment. Build a Linux ARM64 artifact from the reviewed revision, import privately into Pi5 containerd and change only the identified console image. Preserve configuration, TLS, service account, claim and existing access. Check rollout, digest, readiness, HTTP 200 health, protected inventory 401, restarts and leases. Revert to the recorded prior image on rejection. Retain the ability to read existing journal data after rollback.

Keep sensitive material outside Git. Run identical, bounded fixtures on Pi5 for baseline and candidate. Record medians across at least three samples, counts, allocated bytes and elapsed time where applicable. Distinguish native process benchmarks from deployed HTTP checks and from browser tests. Never claim improved resident RAM based on allocation counts. Record non-improvements. A failed correctness check blocks advancement. A noisy time comparison requires a repeat or a deterministic work-count check. Stop the load on controller instability, pressure, throttling or restart.

## Phase 1 — Make refresh work proportional to the change

**Ownership.** The browser writer owns use-data, main, incremental refresh helpers and browser tests. The workload writer owns the managed route and module read coordinator. The integrator owns workload cost fixtures, dashboard checks and rollout.

- Preserve a pending section or kind when an in-flight request overlaps another. Full requests dominate and mixed keys widen. Force full recovery after access loss, invalid merge, reconnect, or identity change. Retain periodic session checks and explicit refresh.
- Give workload completion its own revision. Reload the workload projection without restarting unrelated session or capability requests. Keep dependencies explicit and avoid changes to global write authorization.
- Move restricted all-namespace reads into the scoped in-flight reader. Include effective actor, credential, namespace, filters and write generation. Never broaden permissions. Share one budget across concurrent restricted reads. Start with two concurrent namespace reads, a deadline for the group, deterministic output and cancellation when the final waiter departs.
- Set repeatable budgets for full, compute and disk inventory, and multi-tab workloads. Reuse inventory summaries for dashboard counts. No new count endpoints or unbounded request bursts.

**Exit.** A slow disk event followed by another disk event yields two disk-only updates. Same-scope overlapping workload requests issue one set of lists. Independent readers stay isolated. Compare ten namespaces with six types and a fixed delay. Include partial denial, cancellation and ordering cases. Confirm dashboard values and request counts, plus recovery and role tests.

## Phase 2 — Reduce allocations and idle scanning

**Ownership.** Separate writers handle inventory projection, background tasks and HTML delivery. The integrator owns the allocation profiles and comparative runner.

- Reduce JSON slice growth and avoid retaining unused fields during inventory projection. Keep small and empty pages cheap. Test omissions, page boundaries, VM ownership, storage relationships, missing optional APIs and cancellation.
- Use existing prefix seeks for pending power work and Longhorn records. Avoid ordering completed history on worker scans. Keep invalid matching keys visible to validation and preserve recovery semantics.
- Reuse compressed public entry documents by exact content, bounded per server. Maintain branding isolation, no-store, HEAD, range and encoding behaviour. Do not cache session or private data.

**Exit.** Measure bytes per full inventory, empty task scan with unrelated journal history and warm branded HTML. Require improvement in the target operation without increasing list count. Exercise cold and changed documents, concurrent readers, restart and recovery. Compare working set separately.

## Phase 3 — Scale installed applications and the guided workflow

**Ownership.** The journal writer owns operation lookup, storage integration and tests. The discovery writer owns the signed detail cache and planning debounce. The launcher writer owns Apps, route inventory and related tests. Coordinate shared interfaces before editing.

- Use scoped operation and current-release lookup paths. Keep immutable idempotency identity and primary journal records authoritative. Validate scope and record identity. Rebuild or invalidate accelerators after restore, changes or interrupted writes. Check duplicate, missing and corrupt records, namespace recreation, historical lookup, upgrades and safe downgrade.
- Share authorized installation work where possible. Keep tiles available independently of slow route checks. Use keyed joins. Reject ambiguous identity and stale routes. Defer expensive details while keeping full live route and ownership verification before Open. Preserve partial results and navigation to scoped inventory.
- Evict individual least recently used catalog entries at the existing eight-entry bound. Keep catalog revisions isolated. Share matching concurrent detail reads where safe. Installation must independently verify the selected source. Keep local YAML feedback immediate. Debounce live plan requests during editing, cancel stale drafts and retain fresh confirmation.

**Exit.** Compare single operation and current lookup as history grows, including 2,000 records. Exercise a mixed 100-entry browsing workload and a sequential scan. Compare call counts for typing and route discovery. Verify a changed digest, disabled upgrades, stale previews, permission denial, missing endpoints and recovery. Compare Discover fixtures with RC76.

## Phase 4 — Consolidate pagination, request policy and table processing

**Ownership.** Separate writers own Kubernetes evidence pagination, the first frontend request families and table processing. The integrator owns release checks and the observation handoff.

- Add bounded Kubernetes page traversal with cancellation, page and item limits, repeated-token detection and explicit incomplete results. Apply first to placement and a second compatible reader. Keep resource validation local, including PVC conflicts on later pages. Never infer placement from an incomplete list.
- Consolidate JSON transport for at least two feature families. Handle session expiry, aborts, timeouts and structured errors once. Preserve custom headers, feature messages, special streams, confirmation state and no automatic write retries.
- Reuse table ordering, grouping and search work for stable snapshots. Exercise a real server-paged list, with its filter scope clear across pages. Use existing cursor APIs and server-side selectors where they are already supported. Keep global and page-local actions distinct. Avoid unbounded caches or a new frontend framework.

**Exit.** Test 501 pods, a conflict on page two, repeated and expired tokens, denied access and cancellation. Compare large-table perf and small-table behavior. Confirm keyboard selection, filtering, cursor changes and no stale data after scope switches. Run integrated verification, document skipped checks and fixes, then deploy the final phase.

## Final endurance and decision

Start a new independent 24-hour Pi5 window only after the last candidate and fixtures settle. Require 2,881 samples including both endpoints at 30 seconds, 289 deeper checks every five minutes, stable host and pod identities, no OOM, restarts, lease loss or time gaps, and healthy ingress with protected endpoints. Compare first and last hour working-set medians, sustained growth, peak memory, SSD activity, temperature and idle CPU. Investigate growth above 16 MiB and peak at or above 192 MiB. Report ten-minute idle targets below 5 mCPU and 64 MiB separately. Record partial, started and passed states distinctly. Do not resume Marketplace qualification based only on a running observer.
