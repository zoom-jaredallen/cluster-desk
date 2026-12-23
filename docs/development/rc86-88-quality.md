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

## Implementation record for the private Pi5 trial

The three development milestones are integrated on `codex/rc86`. RC86 and RC87 are checkpoints, with one combined RC88 rebuild for Pi5. No tag, feed publication, catalog promotion or Kubelab change forms part of this trial.

| Area | Delivered | Evidence and limits |
| --- | --- | --- |
| Quickstart TLS | Helm owns the selected ingress Secret through `quickstart.tlsSecretName` | Existing out-of-band references must be supplied once. Older charts need the documented recovery step. |
| Inventory | Shared bounded walk, namespace and cursor validation, 100-row network pages | 64 pages and 5,000 rows per network list. Drop partial endpoint rows. Placement keeps its existing evidence limits. |
| HTTP | Shared JSON transport for ordinary changes, status-aware errors and one attempt | Specialised identity, binary and confirmation exchanges remain explicit. See `web/src/json-request.ts`. |
| Guided access | Reuse ReplicaSet observations only within one plan | For 1 and 100 workloads, Service review reads fell from 16 to 15 and confirmation from 32 to 30. Policy reads fell from 17 to 16 and 34 to 32. Confirmation repeats observation. |
| Apps | Opt-in combined installation and route response, four workers and a 200 ms fallback | Client tests cover 1, 10, 100 and 250 apps. Slow responses can trigger a second metadata request. The legacy release cap is 500. Signed route configuration remains capped at 100. |
| Background work | In-flight permission reads shared per console scope and URL, no retained permission cache | Hidden and offline views stop polling. A visible view refreshes on resume. Idle archive polling backs off from 15 to 60 seconds. Active checks retain the two-second interval. Tabs remain independent. |
| Installer | Browser reducer owns draft, review, confirmation and ambiguous results. Go checks inputs, live objects, endpoints and access separately | No record migration or change to approval policy. Fixture tests cover expired review, duplicate confirmation, recovery, ownership and drift. |
| Console | Navigation hook owns URL transitions, unsaved group edits, titles, menu and notices. Row focus restoration is separate. | Session and lazy page ownership remain with the existing console. Larger page composition and certificate and storage workspaces remain follow-ups. |
| Memory | Keep projected scheduled pods until the page passes validation. Expand one Pod at a time. Grow wide certificate summaries in bounded batches. | Native profiles identified repeated slice growth. Remaining allocation hotspots include SDK decoding and resource demand accounting. |

### Reproduce the comparison

Use the same Go version, host, architecture, GOMAXPROCS (2) and memory limit (180 MiB). Copy only `internal/app/network_inventory_bench_test.go` into the RC85 baseline. Build the two ARM64 test binaries with `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go test -trimpath -ldflags='-s -w' -c -o inventory.test ./internal/app`. Run the following on the Pi for each version, saving stdout separately.

```sh
GOMAXPROCS=2 GOMEMLIMIT=180MiB ./inventory.test -test.run '^$' \
  -test.bench '^Benchmark(NetworkInventory|PKIInventory|ApplicationEvidenceHeavy)$' \
  -test.benchtime=10x -test.count=5 -test.benchmem
python3 -B scripts/performance/compare_inventory.py rc85.bench rc88.bench
```

Native Pi5 medians over five ten-iteration samples follow. The baseline uses RC85 code from 0f73211, the comparison uses b9c406b. Subsequent launcher-only fixes do not modify the measured paths. These are SDK and handler fixtures with fixed synthetic data. Timing is directional. Allocation volume is per operation and differs from idle process memory.

| Fixture | RC85 lists → RC88 | Bytes allocated, RC85 → RC88 | Median ms, RC85 → RC88 |
| --- | --- | --- | --- |
| Network inventory, 1 pod | 8 → 8 | 139,936 → 140,561 | 1.58 → 1.69 |
| Network inventory, 500 pods | 20 → 12 | 11,397,017 → 10,463,014 | 64.62 → 60.99 |
| Placement, 500 heavy pods | 2 → 2 | 2,030,254 → 747,064 | 32.64 → 31.56 |
| Placement, 501 heavy pods | 3 → 3 | 2,060,936 → 775,639 | 32.77 → 31.79 |
| Certificate inventory, 500 | Unmeasured | 1,798,124 → 1,584,938 | 8.70 → 8.48 |
| Certificate inventory, 2,000 | Unmeasured | 8,286,628 → 6,790,358 | 34.89 → 32.93 |

The smallest network case went up by 625 bytes and 0.11 ms. Larger fixtures met the comparison thresholds. The network request budget failed on RC85 for 100, 101 and 500 pods and passed on RC88. Separate allocation profiles used 24 iterations. Fourteen focused Go tests passed natively on Pi5 using loopback fixtures. No lab credentials or private snapshots belong in Git.

### Review and regression evidence

The integration used separate worktrees for Helm and launcher, inventory and ownership, and web requests and installer transitions. Peer review identified several incomplete-read and ownership cases. The changes discard incomplete backend counts, check the live namespace and duplicate owners before showing scoped installations, skip route lookups when discovery is incomplete and stop requesting pages after overflow. A second review also preserved the reserved legacy lab namespace without granting it signed installation rights. The security-group rollout fixture now returns empty arrays for empty API lists. It previously sent null and triggered the new incomplete-inventory check.

The browser run used production assets. All 321 main Chromium tests and the separate certificate platform scenario passed. The signed and fallback Discover screenshots matched RC85 byte for byte at 390, 1440 and 2880 CSS pixels in both themes. Dashboard, fallback, signed and installation views transferred 142,556, 161,314, 169,395 and 177,830 gzip bytes respectively. All remained within the existing thresholds. No change to the Marketplace home screen was needed.

On the local browser fixture, a separate warm refresh series varied the displayed titles for 100 installations and waited for the new last tile each time. The 20 refreshes had a median of 64 ms and nearest-rank p95 of 119 ms. The full suite measured 80 ms for 250 tiles and 339 ms for metadata when route verification was delayed. These are browser-side fixture measurements. Network latency and the number of live resources will affect a real cluster.

### Pi5 deployment and recovery

Production source b42acb7 built the private Linux ARM64 image. Revision 4a8908f corrects only a test fixture. Compare the production diff before and after that commit to reproduce the build. The tested image digest is `sha256:302b19ca362375d6a16d941fedd9dff44dd30bc48ee4a60a64a38cd902261223`. This image is imported into the Pi's local container runtime. Retain its OCI archive until a published image replaces it. A replacement host or runtime cache loss requires reimporting it.

The first private packaging helper applied mode 0644 to parent directories as well as the certificate bundle. Startup failed on the mounted publisher policy. The RC85 rollback was verified and the previous TLS reference restored. The corrected helper sets the source bundle mode before copying so directories remain traversable. Inspect OCI layer modes before import. Repackaging preserved the compiled binary byte for byte and required no change to security settings. The repository Dockerfile already copies the bundle without this override.

Helm revision 11 runs RC88. The server dry run matched all six resources after normalising chart labels, image and the pre-existing ingress certificate reference. The new pod became ready with the expected image digest, a bound original PVC, unchanged ingress specification and matching Preview cache hash. HTTPS health and readiness passed. The served JavaScript matched the local production build. Chromium reached sign-in and the combined launcher returned 401 without a session. Seven sign-in observations per version, including cold navigation and six reloads, had medians of 512 ms and 844 ms respectively. That small sample includes concurrent test load and browser polling. A second RC88 run without competing tests measured 833 ms by polling. A separate measurement timed the first frame after the username field became visible, at 609 ms cold and 349 ms median over six warm reloads. The associated session requests took 5–8 ms. No equivalent frame measurement was taken on RC85, so the effect of the build on sign-in speed is inconclusive.

The integrated verification ran the development target in stages. Production web assets and the SSH worker were built once. The main browser and certificate suites ran separately from Go checks. The first attempt to compile during integration missed a newly moved Go file. Subsequent runs used the integrated source. After correcting the rollout fixture, Go race tests, vet, API and SDK generation checks, framework, chart and compatibility tests, 75 web unit tests, three SDK tests and one developer browser test passed. The final count across the three browser suites was 323 passed with no skips.

### Container measurements

Each idle window uses 31 samples over 60 seconds on Pi5. CPU is the percentage of one core. The working set and anonymous memory are cgroup measurements, excluding inactive file cache from the working set. Treat these as short samples. Pod age, garbage collection and recent page loads differ between runs.

| Sample | CPU | Median working set | Median anonymous memory | Median CPU temperature |
| --- | --- | --- | --- | --- |
| RC85 existing pod | 0.0216% | 14.97 MiB | 14.07 MiB | 46.85 °C |
| RC88 after rollout | 0.0134% | 40.23 MiB | 39.53 MiB | 46.30 °C |
| RC88 after two minutes | 0.0140% | 40.82 MiB | 40.13 MiB | 46.85 °C |
| RC88 at about five minutes | 0.0139% | 13.03 MiB | 12.39 MiB | 46.30 °C |

The early working set fell by the five-minute check. Full process RSS including file-backed mappings measured 43.25 MiB at the end of the last window. All windows had zero observed SQL delays, lost controller leases and thermal throttling. Non-console pod identities and restart counts matched before and after. The installed pod recorded no restarts after the successful rollout. Compare with an equal-age baseline during a longer run before claiming sustained savings.

### Limits before promotion

- The trial is for Pi5 testing only. It does not qualify the image for general distribution. The registry, signed update feed, public catalog and other clusters remain unchanged.
- Run an authenticated UI pass, a disposable installation with a retained volume, and the private Headlamp network lifecycle in an approved maintenance window before promotion. The current installation and access checks used isolated fixtures. No user applications were installed or published by this trial.
- Run the activity endurance test before promotion. Do not extrapolate long-run leak or thermal behaviour from one-minute samples. If a rollback is necessary, verify both the old image and the ingress certificate because the RC85 chart did not own the TLS Secret reference.
