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

## Pi5 implementation record

### Method and limits

Replaced only the console image for each phase on the authorized NVMe Pi5. Kept the original deployment, role bindings, TLS, data claim and settings. The private ARM64 builds use Go 1.26.4 and the same frontend build pipeline as the release. The initial local image check rolled back because the runtime identified a locally imported image by its config digest. The corrected verifier checks the imported manifest and the exact running config referenced by it. Preserve both when reproducing a rollout.

Three kinds of evidence answer different questions.

1. **Running console.** Check the actual deployment, Ready pods, restarts, leases and bound claim. Probe HTTPS for the entry page, health endpoint and unauthorized inventory. Seven requests per path are a smoke test. Network timings include fresh connections.
2. **Native Pi5 measurements.** Run Linux ARM64 test binaries outside the deployment with two Go processors, a synthetic inventory and disposable databases. Use three runs and medians. Compare work per operation and allocated bytes. Resident memory and idle CPU require a separate observation window.
3. **Browser.** Load the actual Pi5 HTML and assets in isolated desktop Chrome. Intercept API requests with deterministic fixtures and block unexpected writes. Use the same fixture across builds. These tests do not install apps or measure live authenticated cluster latency.

### Phase 1 · 1e88c23

Reproduced all three failures against RC76. The second overlapping disk or Pod refresh widened to a full read. Workload completion reloaded session and capabilities. All five targeted cases passed after rollout, including role change and reconnect. The completion fixture now requests two resources instead of four. The managed workload fixture with ten namespaces, six lists per namespace and a 1 ms simulated delay took 68.14 ms with one slot and 33.59 ms with two. Both issued 60 lists. This compares two settings on the same build.

### Phase 2 · bb6dc81

| Native fixture | Phase 1 | Phase 2 | Invariant |
|---|---:|---:|---|
| Full inventory | 736,144 B | 568,603 B | Eight lists |
| Compute inventory | 446,152 B | 286,776 B | Four lists |
| Disk read | 3.36 ms | 3.35 ms | Four lists |
| Empty power queue with 2,000 unrelated installations | 192,640 B | 632 B | Corrupt matching rows still fail |
| Branded gzip entry | 577 µs | 30 µs | Exact public bytes only |

Inventory uses 12 iterations per run. A short disk sample looked slower, so the disk row uses three alternating 150-iteration runs per build. Disk bytes stayed near 302 KB and allocations fell from 3,028 to 2,835. The gzip sample includes one cold compression in 60 requests. Its average allocations fell from 1,224,288 to 34,631 bytes per request. The ingress root median stayed around 12 ms. All 12 signed and fallback Discover captures matched the RC76 fixtures byte for byte at 390, 1440 and 2880 pixels in both themes.

### Phase 3 · 9b4ad32

The new index keeps only primary keys and release identities in memory. It reads matching authoritative records inside the same snapshot. Journal writes invalidate it. Restarts rebuild it, and the persisted schema is unchanged. A journal larger than 16,384 entries falls back to validated scans.

| Native fixture | Before | Phase 3 |
|---|---:|---:|
| Find one operation among 2,000 | 39.63 ms | 0.029 ms |
| List ten current operations among 2,000 | 20.40 ms | 0.278 ms |
| Find one operation among 10,000 | 198.08 ms | 0.031 ms |
| List ten current operations among 10,000 | 178.24 ms | 0.293 ms |
| Unrelated write plus current lookup among 10,000 | 178.44 ms | 0.339 ms |
| Mixed catalog browsing | 40% misses, 440 µs | 22% misses, 253 µs |
| Sequential catalog browsing | 100% misses, 1.093 ms | 100% misses, 1.119 ms |

RC76 is the 2,000-record and catalog reference. The 10,000-record reference uses phase 2 journal code. Keep ten active records, seed the rest as superseded and report warm reads. A single ID lookup at 10,000 records went from 15,361,256 to 3,120 allocated bytes. The first read after rewriting an installation still pays for full validation and indexing. Including the rewrite took 245 ms and 16.7 MB at 10,000 records. This remains costly for a write-heavy console. Normal reads skip unchanged observations. Revisit incremental maintenance if churn becomes material.

The catalog uses 200 requests across 100 signed fixture identities. The mixed workload visits four favorites then one rotating identity. Serial scans gained nothing and showed a small per-miss overhead. The cache stays at eight entries, shares identical in-flight reads and never supplies install authority.

A delayed initial plan followed by four edits 275 ms apart made five requests on phase 2 and two on phase 3. The first plan retains its 200 ms delay. Edits now wait 450 ms while local validation remains immediate. The deployed Apps and setup fixtures passed, including stale response rejection. In targeted Go tests overlapping launch and installation reads went from three namespace GETs to one. Ineligible routes avoided their two unnecessary checks. Ownership, address and readiness verification remain mandatory.

Loading platform editors only on demand reduced dashboard gzip from 179,923 to 176,884 bytes. The new budget is 178,000. All 12 Discover captures again matched RC76.

### Phase 4 · 9301eeb

- Kubernetes placement, limit range and quota readers follow continuation tokens. Each list is capped at 500 items per page, 20 pages and 5,000 items total. Only node capacity and observations needed for the decision outlive a pod page. Incomplete evidence cannot qualify a deployment. Pi5 passed tests for a conflicting claim and capacity consumption on the second page, cancellation, bounds, repeated tokens, expiry and access denial. The 500-pod case used two lists including nodes. The 501-pod case used three. Allocated bytes per check were 2.19 and 2.21 MB respectively.
- DNS and workload JSON requests have one 30-second deadline and no write retries. Session expiry, aborts, validation failures, ambiguous outcomes and structured errors have regression coverage. Redirects are rejected. Other request families remain independent.
- Only dashboard hosts opt into stable projection reuse. The 5,000-row grouping fixture went from 54,002 group selector calls to 5,000. Repeating a host search on the same snapshot required zero extra metric formats, down from 4,999. Viewer filters remain batch-local. Changing batch resets the local page. A scope switch drops the server cursor. Catalog search still runs across server results.
- Chrome at 4× CPU slowdown measured 20 inputs per size from input to a paint opportunity. On the 5,000-host fixture the phase 1 and phase 2 medians were 140.7 and 114.1 ms. Phase 4 measured 34.7 ms. The corresponding p95 values were 221.3, 140.3 and 58.5 ms. At 1,000 hosts the two earlier medians were 23.5 and 22.8 ms, and the three final runs were 16.8, 15.3 and 17.2 ms. These timings describe synthetic interaction in desktop Chrome, independent of Kubernetes latency.
- Small-table results were noisy. At 100 hosts the deployed phase 1 and 2 medians were 14.3 and 14.8 ms, versus 22.1, 15.4 and 23.9 ms on phase 4. A separate alternating local comparison of phases 3 and 4 over four runs each gave median-of-medians of 14.55 and 14.90 ms and p95 medians of 26.90 and 26.75 ms. No small-table speedup is established.

### Release checks and observation handoff

The integrated development target passed on revision 9301eeb, including Go race tests, vet, contract checks, Helm checks, 61 frontend unit tests and 308 main Chrome tests. The build used Node 26.3 rather than the handbook's Node 24 baseline. The separate certificate and developer suites also passed. Deployed Pi5 assets passed five budget and appearance checks, 15 targeted browser checks and three table profiles. All 12 Discover captures matched the RC76 fixtures exactly. Dashboard, fallback, signed Discover and Installed compressed assets measured 177,161, 195,293, 203,214 and 211,737 bytes. The live entry page and health returned 200. Anonymous inventory returned 401. No live release, application install, credentialed mutation or Kubelab test was run as part of this acceptance suite.

The original RC76 observation stopped after 176 samples over 87½ minutes with zero alerts. Its separate archives on Pi5 and the development machine were compared before changing the image. This is a partial result. The fresh observer for 9301eeb ran from 20 December 2026 at 10:18:20 AEDT to 21 December at 10:18:20 AEDT. An independent check of the archived window confirmed all 2,881 samples, 289 successful probe pairs and 0.183 MiB growth between first and last hour medians. The [full results](../candidate-qualification.md#15-rc77-performance-and-pi5-endurance) distinguish this idle run from the subsequent private RC78 tests.

Keep the private phase 3 image as the immediate rollback target and the original RC76 deployment snapshot for full rollback. Verify the Pi5 host and cluster identity and current image before a change. Replace only the console image, recheck readiness, leases, storage, ingress and private API protection. A rollout invalidates the current observation. Archive it separately before restarting a fresh window.

## RC78 · Kubernetes reads and deployment planning

These changes follow the Pi5 phase 4 build above. The running endurance window evaluates 9301eeb. Its results must stay separate from RC78 testing.

### Refresh behaviour

- For a restricted managed account viewing workloads across namespaces, a cluster-wide watch would exceed the user's scope. Keep the two-reader limit and the same per-namespace authorisation. Start with a 15-second poll. After identical, warning-free responses use intervals of 30 and then 60 seconds. Changes, errors and warnings reset the interval. An external change on a quiet dashboard may therefore take about a minute to appear. Manual refresh and workload actions still request fresh data immediately.
- Stop periodic session and inventory work when hidden or offline. Reconcile when the tab returns. An explicit session-expired event still triggers a check immediately. Keep live authorisation for every server operation. Single-namespace workload streams still need all six watches before they reduce polling.
- Refresh nodes and their metrics separately from VMs and instances. Join host architecture by node name whenever either side changes. Keep the existing compute and disk sections and full reconciliation after gaps, mixed events, ambiguous warnings or a scope change. No new cluster permissions are needed.
- Read each Pod through the caller's bounded client-go transport and discard unrelated fields during decoding. Keep node assignment, phase, namespace, volumes, Pod and container resources, init sidecar policy and overhead. Reuse Kubernetes resource accounting. Default absent requests without mutating the source. Reject malformed pages and continue checking every page for claim conflicts. Confirmation still checks fresh evidence. No cross-user or cross-plan cache is introduced.

### Local acceptance evidence

| Scenario | RC77 candidate | RC78 candidate |
|---|---:|---:|
| Unchanged restricted workload view, simulated hour, refreshes after initial load | 240 | 61 |
| Node or VM event, Kubernetes lists per isolated clean refresh in the fixture | 4 | 2 |
| 500 larger Pods, allocated bytes per planning check | 13,448,128 | 2,029,801 |
| 500 larger Pods, median time per planning check | 29.10 ms | 14.03 ms |

The browser comparison uses local production bundles, a mocked API, one foreground tab, an unchanged workload and a virtual clock. Both runs checked the session 61 times including initial load. Six single-page lists across ten managed namespaces translate to 14,400 versus 3,660 list calls after initial load. This estimate excludes pagination, other users and concurrent read sharing. No cluster traffic was generated.

The placement comparison uses an in-memory transport on Apple M1 with GOMAXPROCS=2, three runs of twelve iterations, 4 KiB of annotations and 32 environment variables per Pod. Allocated bytes measure allocation volume, not resident memory. Both candidates performed two lists for 500 Pods. RC78 used three lists for 501 Pods. Reproduce with `go test ./internal/app -run '^Test(PlacementPodProjection|InventoryListBudget|ApplicationEvidencePages.*)$' -bench '^BenchmarkApplicationEvidence(Pages|Heavy)$' -benchmem -benchtime=12x -count=3`. The browser regressions are in `web/tests/performance.mjs`. All twelve local signed and fallback Discover captures matched the previous Pi5 fixtures exactly.

### Pi5 rollout boundary

Only replace the console after archiving and independently validating the complete 24-hour observation. Check the old image, Pi5 and deployment identities, storage, leases, controllers, ingress and permissions. Import the locally tested ARM64 image, verify its manifest, and conditionally replace only the deployment image. Confirm the running image, zero restarts, health and protected API responses. Repeat the placement benchmark on Pi5 with local fixtures and test the deployed frontend using simulated API responses. Restore the phase 4 image on a failed rollout. Keep Kubelab, application installations and automatic upgrade settings unchanged.

Local verification on 20 December 2026 passed `make verify-development` with Go 1.26.4 and Node 26.3.0. This covered race detection, vet, contracts, Helm, 62 frontend unit tests, 309 main browser tests and the certificate and developer suites. The compressed dashboard measured 177,353 bytes against its 178,000-byte budget. The Linux AMD64 build is a cross-compile check. Native Pi5 results and the preceding 24-hour test are pending.

## RC79 · Console startup and refreshes

This candidate builds on RC78 at `f9d591b`. It stays local during the current Pi5 observation and the scheduled RC78 rollout. It requires no API migration, new packages, permissions or changes to installed apps.

### Implementation

1. Separate session, dashboard inventory and module inventory state. Give each refresh its own scope. Keep preference identity stable through role changes while expiring inventory, search results and viewer cursors when access changes. Derive dashboard totals once per input change and reuse them for history.
2. Share the JSON transport across VM settings, live operations, service access, recovery, Git and Marketplace requests. Carry VM identity, cancellation and deadlines through each request. Distinguish a successful acknowledgement from a required JSON result. Never replay a write after an uncertain response. Leave streaming and binary transfers on their dedicated paths.
3. Load sign-in forms, catalog controls, module permissions and signed workspace bindings on demand. Clear welcome codes from the address bar before routing. Keep the workspace integrity checks and the standalone console independent of the main bundle. Keep shared action and tooltip styles available even when a VM page has never opened.

### Local browser evidence

The production bundle was served to Chromium with fixture APIs. Bytes cover unique gzip-compressed JavaScript and CSS assets. Request counts cover those asset types. These measurements do not estimate Pi5 RAM or wall-clock latency.

| Cold page | RC78 bytes | RC79 bytes | Requests before → after |
|---|---:|---:|---:|
| Dashboard | 177,353 | 141,555 | 37 → 6 |
| Discover with fallback catalog | 195,490 | 160,232 | 43 → 15 |
| Discover with 25 signed apps | 203,411 | 168,149 | 48 → 21 |
| Installed | 211,932 | 176,578 | 51 → 24 |

The dashboard budget is now 150,000 bytes. For visual comparison, set `DESK_PERF_CAPTURES` to a separate directory for each build and run `node --test --test-name-pattern='performance budget' tests/browser.test.mjs` from the built web directory. The twelve Discover captures matched RC78 byte for byte at 390, 1440 and 2880 pixels, with light and dark themes and both catalog states.

Stopping one VM in the same namespace previously triggered two inventory reads, a session read and a capability read. The regression tests now require one inventory read for both Starting and CrashLoopBackOff. The task tracker can share a full inventory read started after submission. It reads independently when the namespace differs or the page no longer needs inventory. The five-minute observation limit still applies.

### Proposed endurance policy for future builds

Use a two-hour smoke and endurance run for routine development builds. Retain a 24-hour run for release milestones, changes to watches, caches, background jobs or storage, and periodic checks for slow growth. Escalate an unexplained trend to a full run. Preserve the existing 24-hour test and RC78 deployment gate.

- Keep the existing identity, restart, OOM, controller, storage and access checks. At 30-second intervals a complete two-hour observation has 241 readings including both endpoints and 25 five-minute checks. A short run cannot satisfy the 24-hour gate.
- Include repeatable read-only browser activity during the shorter run. Exercise dashboard, workload paging, namespace changes, Marketplace navigation, backgrounding and reconnect. Measure request counts and latency during activity, then check recovery at idle. Compare builds under the same workload.
- The current Pi5 observation of `9301eeb` is an idle baseline. Through 20 h 54 min 30 s, it recorded 2,510 continuous samples, no alerts or OOM events, and 251 successful pairs of health (200) and unauthenticated inventory (401) probes. Comparing the first two hours with the remainder, mean CPU was 0.1629 vs 0.1630 mCPU, mean working set 12.589 vs 12.615 MiB, and median health latency 12.1 ms in both windows. First-hour and last-hour median working sets were 12.516 and 12.742 MiB. This small change warrants periodic long runs. These partial data cannot establish daily stability or active-use performance.

### Verification

On 21 December 2026, `make verify-development` passed with Go 1.26.4 and Node 26.3.0. This included Go race detection and vet, contract and chart checks, 64 frontend unit tests, 310 main browser tests and the certificate and developer suites. The Linux AMD64 cross-compile passed. RC79 has no live performance results yet.

## RC78 two-hour Pi5 qualification

Run this check after the earlier 24-hour observation, RC78 image verification and deployed smoke tests have passed. The observer uses its own systemd unit, directory and clock. Keep all lab configuration and archives outside Git. Check the current context, node, SSD mounts, cluster UID, deployment UID, image digest, controller baseline and bound PVC before and after. Allow no additional pod replacements, restarts, pressure, expired leases, slow SQL, OOM events or failed ingress checks. Preserve historical controller restart counts.

| Elapsed time | Activity |
|---|---|
| 0–10 minutes | Observe idle CPU and memory. |
| Minutes 10, 15, …, 105 | Run 20 cycles in one isolated Chrome session. Refresh Dashboard, switch Workloads from a specific namespace to all namespaces, page if possible, disconnect and reconnect the browser, then open Marketplace Discover, Installed and Discover again. |
| 110–120 minutes | Close Chrome and compare recovery with the idle baseline. |
| After 120 minutes | Collect the raw records and independently check the full window before allowing RC79. |

Use a dedicated test identity that can read inventory, workloads in the target namespace and across namespaces, and the Marketplace. It needs no write access. Use the real HTTPS origin and the expected versioned browser entry script. A local login file must contain string fields `username` and `password`, belong to the running user and have mode 0600. Keep it out of the checkout. The alternative `interactive` opens a temporary browser for one sign-in. The runner blocks cross-origin requests and all writes except one password sign-in. Browser reports contain timings and counts. Session cookies disappear when the isolated context closes.

The lab coordinator supplies a unique private evidence directory, a pinned host observer and the following commands. Run Chrome from the workstation with `CHROME_BIN` set. Begin the browser runner immediately after the host creates its window. It waits for the scheduled offset. Keep the workstation awake and connected.

```sh
node web/scripts/run-endurance.mjs "$ORIGIN" "$RUN" "$LOGIN_FILE" "$EXPECTED_ASSET" "$NAMESPACE"
# After collecting the completed host window, result and samples in the same directory
# Current verifier requires an independent manifest captured before the window.
python3 -B scripts/endurance/gate.py "$RUN" "$EXPECTED_COMMIT" --manifest "$PREFLIGHT"
```

Require 241 consecutive 30-second samples including both endpoints, 25 five-minute checks with HTTP 200 for health and 401 for unauthenticated inventory, and 20 on-time cycles with successful API responses and UI assertions. Stop on an activity gap, changed identity, incorrect build, unexpected write, browser error or invalid response. Require working set below 192 MiB and at most 16 MiB median growth between hours. Keep the 80 °C limit, 512 MiB minimum available memory and 5 GiB minimum free space. Only the live runner qualifies. Fixture smoke results cannot promote a build.

After a pass, verify that the observed RC78 pod is still running. Recheck the private RC79 image archive and manifest, then conditionally patch only the console image. Verify readiness, protected access, controller and PVC continuity, deployed assets and the unchanged Marketplace captures. Restore RC78 if the new console fails rollout. Preserve both test archives. No app changes or public release are part of this step.

For local checks use `python3 -B -m unittest discover -s scripts/endurance` and, from the built web directory, `node --test --test-name-pattern='endurance browser' tests/browser.test.mjs`. Fixture runs cover authentication and repeated journeys on both RC78 and RC79. They provide no live endurance evidence.
