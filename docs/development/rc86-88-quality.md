# Cluster Desk reliability and performance plan, RC86 to RC88

## Objectives and limits

Start from RC85 (73bf3dc, documented on main at 0f73211). Optimise for a single administrator on a Raspberry Pi 5 and a mixed-architecture lab. Prioritise upgrade safety and predictable resource use. Keep the Marketplace Discover layout, assets, themes and navigation unchanged. Keep Plex pending, installed upgrades off and catalog signing and approval rules unchanged. Do not require optional controllers or expand RBAC. All work below is estimated in engineering days including focused tests.

| Release | Review items | Expected impact | Estimate |
| --- | --- | --- | --- |
| RC86 | 1, 3, 5, 10 | Preserve TLS, bound reads, make failed writes understandable, prevent regressions | 9–14 |
| RC87 | 2, 4, 6 | Reduce Kubernetes requests and time to useful Apps tiles | 10–16 |
| RC88 | 7, 8, 9 | Reduce install defects, isolate console changes and lower allocation volume | 13–21 |

## Phase 0 — Establish evidence

1. Pin the source, chart, image, toolchain, fixture sizes and environment. Use isolated worktrees for the chart, pagination and HTTP changes. One integrator owns contract versions, performance checks, reviews and all live operations.
2. Record Pi5 host and cluster identity, SSD mounts, node readiness, current workload restarts, throttling, running image, ingress certificate reference, PVC identity and active test units. Preserve existing work. Avoid concurrent lab tests. Keep all credentials and raw lab evidence outside Git.
3. Use the same workload for both versions. Measure API requests, time and allocation volume separately. Compare the same executable architecture and workload size. Report medians and sample counts, including negative and inconclusive results. Never equate synthetic allocation bytes with process memory.
4. Capture RC85 Discover for signed and fallback catalogs in light and dark at narrow, desktop and wide widths. Freeze fixture data. Require exact image equality on the same browser and machine.

## RC86

### Phase 1 — Preserve quickstart ingress TLS (1–2 days)

Reproduce the missing ingress Secret reference seen during RC84 and RC85 upgrades. Add an optional quickstart ingress Secret name distinct from the native HTTPS certificate. Keep default certificate behaviour when unset. Validate names and reject incompatible settings. Document how to capture a manually patched reference in Helm values before upgrading. Keep rendering deterministic offline. Check that template changes introduce no unrelated permissions or volume changes.

Exercise default, configured and invalid inputs, a subsequent upgrade with reused values and rollback to a compatible chart. Document recovery for older charts that omit the field. On Pi5 compare TLS and storage identity before and after, verify HTTPS and avoid printing private key material.

### Phase 2 — Bound network inventory reads (2–3 days)

Cover the shared sgPages callers in security groups, Ingress, load balancer and pool paths. Use a reusable page walker with cancellation, repeated cursor detection and page, row and per-response limits. Reuse existing bounded pagination logic where contracts permit. Tune network page size against a fixed fixture. Preserve upstream error translation, authorization, workload ownership and the final fresh read at write time. Do not let incomplete results validate a write.

Test empty and exact limits, continuation at a limit, overlong pages, repeated and cycling tokens, upstream errors, cancellation and mixed namespaces. Count lists and verify row equivalence. Benchmark large Pod lists before increasing default page size. Reject unbounded growth or a change that hides a conflicting owner.

### Phase 3 — Consolidate ordinary browser writes (3–5 days)

Use the existing JSON transport for certificate, networking and other compatible single-response mutations. Preserve structured errors, signals, methods, session expiry, server confirmation and per-operation deadlines. A lost response must prompt verification before retry. Do not replay writes automatically. Keep streaming, file upload, sign-in, raw downloads and specialised confirmation protocols separate. Inventory the remaining exceptions and explain follow-up work.

Test expired sessions, invalid success payloads, cancellation, redirects, timeout, dropped responses, status-specific recovery and exactly one attempt. Keep form drafts and permissions intact. Run the relevant browser flows and compare Discover captures.

### Phase 4 — Regression gates and hardware trial (3–4 days)

Add deterministic request budgets to normal verification. Run the same fixed network inventory fixture on RC85 and RC86, varying only implementation. Check full results, continuation and errors before accepting performance numbers. Add a reproducible benchmark comparison with explicit regression thresholds. Reject missing or incompatible samples. Keep wall-clock thresholds off shared CI runners where scheduling noise overwhelms small changes.

| Metric | Initial target | Enforcement |
| --- | --- | --- |
| List calls | No unexplained growth. Fewer requests for a multi-page network inventory | Deterministic fixture tests in CI |
| Allocation bytes per operation | Investigate increases over 10% for equivalent work | Matched benchmark comparison |
| UI | Zero unintended Discover pixel changes, existing transfer budgets | Browser fixtures and release comparison |
| Idle CPU and memory | At most 1% of one core and 100 MiB resident | Calibrate with Pi5 samples. Report separately from allocations |
| Warm navigation, 100 apps | p95 below 300 ms, first usable tiles within 1 s | RC87 fixture and browser timing |
| Background reads | No unnecessary requests from hidden tabs | RC87 visibility tests |

Run make verify-development, chart checks and a separate review of the integrated diff. For the authorised private Pi trial use a local ARM64 image built from the exact candidate and existing Helm values with an explicit certificate reference. Verify healthy rollout, matching image, HTTPS, storage and ownership. Run matched native benchmarks on the Pi, record sample windows and distinguish deployed checks from fixture tests. Stop on controller instability, thermal throttling, unexpected writes, identity drift or permission changes. Recover using the previous known chart and image, restoring the site TLS reference if the old template omits it. Public release, GitOps promotion and Kubelab deployment are separate decisions.

## RC87

### Phase 5 — Guided access (4–6 days)

Instrument request counts for review and confirm separately. Today each plan walks eight workload kinds and a complete change builds three plans. Share projections within each observation only. Replace formatted pod membership strings with typed identity tuples. Retain checks for competing selectors, recreated controllers, named ports and altered labels. Never reuse review evidence to authorise confirmation. Test multi-replica changes, admission denial, partial lists and rollback. Compare request counts for one and 100 workloads and repeat the private Headlamp lifecycle.

### Phase 6 — Apps inventory (4–6 days)

Unify the launcher and installation read model behind a backward-compatible, scoped interface. Return verified display metadata first. Resolve addresses progressively with bounded concurrency. Add stable pagination beyond 100 entries. Invalidate on actor, cluster, namespace UID or write generation changes. Keep unknown and unavailable distinct. Measure 1, 10, 100 and 250 installations with repeated and distinct identities. Require no missing, duplicated or cross-scope tiles, no unverified launch link and a working partial-state recovery path.

### Phase 7 — Background work (2–4 days)

Migrate backup and permission polling to visibility-aware refresh. Coalesce identical reads by identity and resource. Use bounded backoff, cancel on unmount and refresh once on resume. Preserve tracking for active changes. Test visible, offline, hidden, restored and multiple tab scenarios. Measure idle request counts, CPU and stale duration before and after.

## RC88

### Phase 8 — Installation lifecycle (5–8 days)

Separate planning, storage and secret preparation, execution, live ownership, readiness, access and recovery. Move the installer draft and confirmation transitions to a reducer with explicit states. Keep persisted records and idempotency compatible. Characterise changed chart pins, expired plans, interrupted writes, duplicate confirmation and retained PVC recovery before extraction. Test a fresh install, edited YAML, refresh and recovery with a disposable release.

### Phase 9 — Console structure (5–8 days)

Extract navigation, page composition, permission state and operation feedback from main.tsx in separate changes. Keep lazy loading and one owner for session transitions. Follow with certificate and storage workspaces only where state can be isolated. Test route history, unsaved edits, keyboard focus, scoped logout and cold transfer budgets. Avoid size-only rewrites.

### Phase 10 — Inventory memory (3–5 days)

Profile certificate inventory at 500 and 2,000 rows and heavy pod evidence at 500 and 501. Project only necessary fields, release completed pages and avoid duplicate serialisation. Compare heap profiles, allocation volume and output equivalence including partial responses. Reject any optimisation that crosses caller scopes or loses unknown status.

## Exit criteria for each candidate

Run focused tests followed by the integrated suite and independent review. Record tested SHA, actual counts, before and after results, platform, skipped checks, recovery and unresolved risks. Retain the existing two-hour activity run for routine promotion and 24 hours for major changes to watches, caches or storage. Treat short trials as directional evidence only. Publish only after the separate release checks in [the runbook](release.md). Revert isolated commits if a phase misses its gate.
