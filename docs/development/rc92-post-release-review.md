# RC92 post-release review

24 December 2026 · [RC92 source](https://github.com/zoom-jaredallen/cluster-desk/tree/v1.5.0-rc.92) · [Qualification results](rc92-performance.md) · [Original requirements](rc92-engineering-review.md)

**First action — protect CDI disks.** Until the disk review covers workload templates and snapshots, verify those dependencies separately before confirming deletion. The mock API accepted two deletes with outstanding references. Backing storage loss depends on garbage collection and the reclaim policy. No live data was deleted.

Three independent reviewers examined standards, implementation against the RC92 requirements, and the KubeVirt, CDI and Longhorn integrations. A separate verification pass reproduced the highest-impact cases and measured Activity pagination. This covers the 92-file diff from RC91 `17ec3e2` to `edab75a` plus related call paths. The latter has the same application code as tag `v1.5.0-rc.92` at `1a1a82f`. References below use that source tree. The review covers Cluster Desk's integrations, excluding the upstream controllers themselves.

Effort is estimated engineering time for one developer including focused tests. Quoted measurements are observations on their respective fixtures. Acceptance targets describe what a fix must prove.

## First-party integrations

### I1 · High · CDI deletion misses consumers without a running pod · 2–4 days

**Reproduced, existing gap.** In separate namespace-scoped tests, a zero-replica Deployment template referenced the disk PVC and a pending VolumeSnapshot named it as its source. In both cases the handler returned HTTP 202 and sent a foreground DataVolume DELETE. The reviewed UID and resource version were correct. They cannot establish whether a different resource still needs the volume.

[Disk checks](../../internal/app/disk_management.go#L234) cover guests, instances, pods and [copy dependencies](../../internal/app/disk_management.go#L348). [The deletion path](../../internal/app/disk_management.go#L121) reaches the upstream client. Share the relevant [claim consumer checks](../../internal/app/storage_core_trace.go#L215) for destructive operations. Exclude only the exact owning DataVolume. Preserve the distinction between an absent optional API and an incomplete or denied read. Keep copy and expansion eligibility separate.

**Acceptance.** Both fixtures return a conflict and send zero deletes. Add cases for suspended CronJobs, VM pools, inaccessible lists, an absent snapshot API and a detached disk. Keep ordinary namespace-only operation available where evidence is complete. Document the residual race across Kubernetes resources.

### I2 · High · Longhorn can present old volume health after returning to Dashboard · 1–2 days

**Reproduced in Chromium.** Load Dashboard, switch to Backup & Restore, make the volume endpoint unavailable and return. RC92 reread nodes, replicas and events. It made zero volume requests. [The shared volume hook](../../web/src/longhorn-workspace.tsx#L97) stays mounted while the [refresh timestamp](../../web/src/longhorn-workspace.tsx#L282) uses events. The view cannot detect the new outage. The same pattern can hide a newly faulted volume.

**Acceptance.** Keep the five initial dashboard requests. Revalidate volume data on return when invalidated or stale. Show sample age for health independently of event polling. Exercise healthy → unavailable → recovered and healthy → faulted with the tab inactive.

### I3 · Medium · Decide when an interrupted Longhorn submission stops blocking console updates · 2–3 days

**Policy decision.** [Expiry](../../internal/app/longhorn_tasks.go#L62) turns a 15-minute-old submission or a 24-hour-old observation into Unknown. The [update check](../../internal/app/console_updates.go#L376) only considers active rows. [Existing tests](../../internal/app/longhorn_tasks_test.go#L278) deliberately allow this, while requirement 12 says to preserve barriers where the result is uncertain. An unconfirmed submission and an overdue observation deserve separate decisions.

**Acceptance.** Document the intended policy. For an interrupted submission, retain an explicit reconciliation or acknowledgement path before upgrade. Let stale observations age out without making provider reads under a removed role. Do not replay a mutation.

## Standards

The [architecture read rules](architecture.md#read-path) require scoped state, clear handling of incomplete responses and bounded retry. S1 and S2 concern those rules. S3 and S4 are maintainability judgements.

### S1 · High · A truncated response stops VM progress tracking · 1–2 days

**Reproduced in Chromium.** With the task tray collapsed on Dashboard, the first GET returned a Requested task. The second returned HTTP 200 with truncated JSON. The tray disappeared and the count remained at two GETs after another 31 simulated seconds. The original 503 test passed. This affects visibility. There was no evidence that the guest operation itself failed.

[useData](../../web/src/use-data.ts#L89) records HTTP status before decoding. [Task polling](../../web/src/vm-tasks.tsx#L142) treats an error carrying status 200 as terminal. A successful decode with missing `items` also reaches an unchecked filter. Distinguish incomplete bodies from successful empty results. Validate the task array before accepting it.

**Acceptance.** Retry GETs with capped backoff for body timeout, invalid JSON and invalid shape. Retain only same-scope pending rows. Clear on a valid empty result, permission loss or completion. Verify zero additional POSTs.

### S2 · Medium · Delivery observations outlive a grant change · 1 day

**Static finding.** [The console remount](../../web/src/main.tsx#L304) changes on a new read scope. The [module-level certificate map](../../web/src/certificate-health-model.ts#L60) keys by certificate identity and revision. [Its expiry listener](../../web/src/certificates.tsx#L84) clears it on a session-expired event. A normal role refresh for the same actor can leave a verification result visible for up to ten minutes. No server permission bypass was demonstrated.

**Acceptance.** Tie the cache to the effective session scope. Change the role through ordinary polling with the same certificate and revision, without simulating logout. The old verification must disappear. Reject late observations from the old scope.

### S3 · Medium · Two Longhorn disk projections use different validation · 1 day

[Capacity](../../web/src/longhorn-health.tsx#L103) and [allocation](../../web/src/longhorn-health.tsx#L213) independently join desired disks with `diskStatus`. One uses nonnegative checks, the other converts values using `Number` and tests finiteness. Extract a single typed join with explicit unknowns, then derive each total separately. Verify missing, negative, blank, unsafe and impossible free-space values produce consistent incomplete states.

### S4 · Low · Search can rebuild the index on unrelated provider renders · 1–2 days

[The choices array](../../web/src/desk-navigation.tsx#L392) is newly allocated each render. [The index memo](../../web/src/desk-navigation.tsx#L490) depends on its identity. The previous 5,000-VM measurement found 7.28 ms p95 per index build and 0.50 ms per broad query. The number of avoidable renders in real sessions remains unmeasured. Profile it first. Keep the index lazy and release it on close. Verify a shell-only refresh causes zero additional builds and a changed UID invalidates the matching entry.

## Spec

### R1 · High · A rejected install can become a phantom pending job · 1–2 days

**Reproduced in the storage layer.** Requirement 6 asks for “zero phantom jobs.” [The installer](../../internal/app/installation.go#L277) returns 503 without submitting when recording the start fails. [Activity](../../internal/app/activity.go#L123) retains both that event and a local marker in its retry buffer. After an injected write failure, one unrelated successful audit flush and a database reopen, [recovery](../../internal/app/installation_recovery.go#L82) returned the rejected ID as interrupted. A pending job can then [block an upgrade](../../internal/app/console_updates.go#L365).

**Acceptance.** Make durable acceptance atomic with its start record and prevent rejected starts from being promoted by audit retries. Verify no worker submission, no pending marker after reopen and no loss of unrelated audit entries. Preserve recovery for starts committed before a crash.

### R2 · High · A previous writer can leave a newer operation invisible · 2–4 days

**Reproduced with the prior record format.** Requirement 6 says “Preserve unresolved write barriers.” Startup [initializes the marker](../../internal/app/desk.go#L158) once. [Migration](../../internal/app/installation_recovery.go#L54) trusts it on every later open. After initialization, the fixture wrote a start to Activity only, as RC91 did. Reopening RC92 returned no interrupted installation. This modeled the prior write directly. No older binary was deployed. The [operator guidance](../application-storage.md#backup-and-restore) to drain work before switching versions reduces exposure.

**Acceptance.** Detect conflicting writer generations or a missing handoff and require reconciliation. Avoid silently treating every imported audit record as a local operation. Exercise RC92 → prior writer → RC92 with starts, terminal events, imported history and pruning.

### R3 · High · Editing retention can skip an overdue backup · 1–2 days

**Reproduced through the settings handler.** The [storage contract](../application-storage.md#backup-and-restore) says “A missed backup remains due until it succeeds.” A 02:00 backup failed with a missing key. After restoring the key and changing only retention, the 02:05 retry created no file. The next occurrence was 02:00 the following day. [Saving any policy](../../internal/app/desk_backups.go#L93) clears `next` and changes the revision used for [the occurrence filename](../../internal/app/desk_backups.go#L524).

**Acceptance.** Preserve due time and occurrence identity across unrelated edits. Test schedule changes and disablement independently. After a file rename followed by a failed acknowledgement, a retention change and restart must still yield one verified archive.

### R4 · Medium · The last-good-backup test can pass without expiring anything · Under half a day

[The test](../../internal/app/desk_maintenance_test.go#L60) uses wall time minus 120 days for a cleanup clock fixed in January 2026. On the review date that places the supposedly expired file in August, months after the fixture clock. Requirement 5 calls for “no loss of the last good local copy.” Derive both times from the same fixture. Include an expired sibling and prove it was removed while the last valid archive survived.

## Performance and error handling

### P1 · Medium · Deep Activity pages rescan all preceding entries · 2–4 days

**Measured on Apple M1, Go 1.26.4, disk bbolt.** The test seeded 10,000 visible entries and fetched 100 rows per request. Median of three benchmark means with five iterations each, excluding seeding and HTTP.

| Page | Time per read | Allocated bytes per read |
| --- | ---: | ---: |
| First | 0.263 ms | 59,124 |
| Hundredth | 19.69 ms | 7,267,094 |

[The cursor loop](../../internal/app/activity_read.go#L87) starts from the newest key, decodes each entry and recomputes a token until it reaches the anchor. The last page took about 75 times as long and allocated 123 times as many bytes. These are per-read allocations on a synthetic fixture. They do not predict whole-process RAM or Pi5 CPU savings. The cost applies to clients that follow cursors.

**Acceptance.** Add a seekable continuation with scope and visibility checks. Preserve insert stability and explicit rejection of missing anchors. Target under 1 MiB allocated on page 100 with the same dense fixture. Measure sparse filters separately.

### P2 · Medium · Internal Activity consumers turn failures into empty history · 1–2 days

[The compatibility helper](../../internal/app/activity_read.go#L142) uses a background context, logs a read failure and returns an empty slice. [PKI traces](../../internal/app/pki_trace.go#L150) and [security group history](../../internal/app/security_history.go#L116) can silently omit audit evidence. Both read the full visible log before filtering. [Marketplace history](../../web/src/marketplace.tsx#L62) and [certificate events](../../web/src/certificate-events.tsx#L25) also request unbounded Activity, although their HTTP paths can show errors.

**Acceptance.** Apply filters before limiting, propagate request cancellation and return explicit partial coverage on read failure. Test a corrupt row and a cancelled read. Keep independent provider evidence visible. Avoid silently dropping older matching events when introducing page limits.

## Verification and sequencing

1. **Protect data and recovery first.** Add failing tests for I1, R1–R4, then repair deletion checks, installer acceptance and scheduler state. Exercise restart and rollback against isolated databases.
2. **Restore trustworthy status.** Cover S1, I2 and S2 in Chromium. Resolve the I3 policy independently. Verify readiness and recovery without replaying operations.
3. **Measure efficiency.** Address P1 and P2, then S3 and S4. Repeat the paired benchmarks and include cold Activity, idle dashboard returns and working set in the next Pi5 comparison.

The existing focused Go checks for Activity, scheduled retries, installer state and power dispatch passed. The two unmodified Chromium controls passed. Temporary overlays and browser fixtures reproduced five failing Go cases and two failing Chromium cases across six findings. They used synthetic local data, a mock Kubernetes API and a loopback browser fixture. No full release suite, live lab changes, additional endurance test or production remediation was part of this review.

The repository has no `docs/agents/issue-tracker.md`. This review used the checked-in RC92 requirements. For future issue-linked reviews, run `/setup-matt-pocock-skills` to configure the issue tracker.

**Review totals** — four standards findings led by lost VM progress, four spec findings led by false installer recovery, three integration findings including one policy decision, and two additional performance and error-handling findings.
