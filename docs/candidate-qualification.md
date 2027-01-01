# Cluster Desk candidate qualification

The 1.0 series covers the [0.5–1.0 implementation milestones](superpowers/plans/2026-12-03-release-roadmap.md). Use the [release record](validation.md) for published digests. Treat migration on heterogeneous-core RK3588 hosts as experimental.

## RC103 on Pi5

1 January 2027 AEDT · [Published build and recovery](validation.md#rc103-on-pi5) · [Phase 39 assessment](development/refactoring-to-nine.md#phase-39-assessment)

The ARM64 image passed a local read-only smoke test before the standalone upgrade. The Pi5 then ran the published digest at revision 55. Browser checks covered login, keyboard navigation, the live Deployment identity, desktop and phone layouts, recovery and history, Apps and Marketplace. The browser loaded the same application asset as the local container and Kubelab.

**Two-hour endurance.** From 09:14:06 to 11:14:06 AEDT the independent verifier accepted 241 samples, 25 probe pairs and 20 authenticated browser journeys. All used paging. Seven Pods remained ready, the console had zero restarts, total restarts remained at 34 and both leases stayed current. No OOM, slow SQL, throttle or observer alert was recorded.

| Measure | [Baseline 47](#phase-9-on-pi5) | RC102 public 54 | RC103 public 55 |
| --- | ---: | ---: | ---: |
| Mean CPU (mCPU) | 0.669 | 0.712 | 0.711 |
| Peak working set (MiB) | 65.531 | 65.891 | 64.863 |
| Active median (MiB) | 19.094 | 19.457 | 19.438 |
| Median change between hours (MiB) | −0.330 | −0.279 | −1.207 |
| Initial / final idle median (MiB) | 16.707 / 16.563 | 18.154 / 17.656 | 16.270 / 16.371 |
| API reads | 595 | 619 | 609 |
| Browser step median / p95 (ms) | 48.5 / 64 | 48.5 / 70 | 50 / 72 |
| Dashboard median / p95 (ms) | 53 / 56 | 47.5 / 60 | 52.5 / 61 |
| Refresh median / p95 (ms) | 51 / 60 | 52 / 61 | 51 / 57 |
| Scoped workloads median / p95 (ms) | 41 / 46 | 45 / 49 | 44.5 / 53 |
| All workloads median / p95 (ms) | 49 / 54 | 53 / 58 | 52.5 / 59 |
| Reconnect median / p95 (ms) | 60.5 / 68 | 64 / 78 | 64 / 74 |
| Discover median / p95 (ms) | 19 / 25 | 17.5 / 32 | 20.5 / 25 |

**Comparison.** Keep revision 47 as the baseline. Relative to RC102, mean CPU changed by −0.001 mCPU, peak memory fell 1.028 MiB and the final idle median fell 1.285 MiB. The browser made ten fewer API reads. Reconnect p95 fell from 78 to 74 ms and Discover p95 returned to 25 ms. Overall browser-step p95 rose from 70 to 72 ms and scoped workload p95 rose from 49 to 53 ms. Both exceed revision 47 by 8 and 7 ms respectively. Repeat the same workload before attributing the change to the refactor. This window exercised ARM64, with no live AMD64 endurance comparison. These observations do not establish a general speedup.

## RC103 on Kubelab

1 January 2027 AEDT · [Publication and recovery](validation.md#rc103-on-kubelab) · [Phase 39 verification](development/phase-19-39-verification.md#hosted-verification)

**Release checks.** The combined local suite passed on `cc02aac` using the installed Command Line Tools SDK after the first link failed to resolve the macOS resolver library. It included 669 Chromium cases, 152 web unit tests, seven fixture tests, the certificate and developer browser checks, Go race tests, vet, API compatibility and chart checks. Hosted contracts, native images and developer kits passed on both the main and tag runs. Only ARM64 ran the live console in the two labs.

**Staging and switch.** All seven nodes were ready. The original 81 rendered objects stayed unchanged while the new source and chart were staged. All 33 focused manifest tests passed on each commit. Server dry runs passed for the source objects, HelmRelease and post-rendered chart. The chart downloaded over a loopback port-forward to the source controller passed file and digest verification. Helm revision 200, the Deployment template and the serving Pod remained unchanged until the switch. The switch changed only the chart reference and image digest.

Flux applied both commits separately. Helm recorded one upgrade to revision 201 with exactly one new ReplicaSet and no mixed versions. The Pod moved from ARM64 worker 4 to `radxa-cm5-5`. After an initial multi-attach warning and five volume-not-ready events, attachment succeeded 23 seconds after the first warning. Longhorn reported a healthy volume attached only to the new worker. The claim, grants and schedules matched preflight. Two acknowledged reconciliations preserved the Pod and Helm history. A scheduled job succeeded after the switch. The existing stale Onyx lease was unchanged.

The ready endpoint, expected allowed and denied verbs, protected ingress, authenticated navigation and Marketplace reload passed. The new Pod had zero restarts. Promotion writes stayed disabled.

## RC102 on Pi5

31 December 2026 AEDT · [Published build and recovery](validation.md#rc102-on-pi5)

After power was restored, the Pi5 passed host and cluster identity, clock, storage, workload and access checks. The standalone installation moved directly from RC101 revision 53 to the verified public RC102 chart and ARM64 image at revision 54. Private build smoke coverage ran locally while the Pi was offline. The single-Pod transition produced seven 503 probe results. After rollout, readiness, protected inventory, authenticated navigation, resource checks, Apps and Marketplace reloads passed. The original claim and grants were retained.

**Two-hour endurance.** From 19:35:34 to 21:35:34 AEDT all 241 samples, 25 probe pairs and 20 authenticated browser journeys passed. All 20 used paging. Seven Pods remained ready, total restarts stayed at 34 with zero on the new console, and both leases remained current. No OOMs, observer alerts, slow SQL messages or lost leases occurred.

| Measure | [Baseline 47](#phase-9-on-pi5) | RC101 private 52 | RC102 public 54 |
| --- | ---: | ---: | ---: |
| Mean CPU (mCPU) | 0.669 | 0.674 | 0.712 |
| Peak working set (MiB) | 65.531 | 63.523 | 65.891 |
| Active median (MiB) | 19.094 | 20.430 | 19.457 |
| Median change between hours (MiB) | −0.330 | −0.463 | −0.279 |
| Initial / final idle median (MiB) | 16.707 / 16.563 | 19.479 / 18.830 | 18.154 / 17.656 |
| API reads | 595 | 593 | 619 |
| Browser step median / p95 (ms) | 48.5 / 64 | 49 / 73 | 48.5 / 70 |
| Dashboard median / p95 (ms) | 53 / 56 | 48 / 54 | 47.5 / 60 |
| Refresh median / p95 (ms) | 51 / 60 | 50.5 / 58 | 52 / 61 |
| Scoped workloads median / p95 (ms) | 41 / 46 | 43 / 57 | 45 / 49 |
| All workloads median / p95 (ms) | 49 / 54 | 51 / 57 | 53 / 58 |
| Reconnect median / p95 (ms) | 60.5 / 68 | 64.5 / 78 | 64 / 78 |
| Discover median / p95 (ms) | 19 / 25 | 18 / 27 | 17.5 / 32 |

The peak remained below 192 MiB and median growth below 16 MiB. Relative to RC101, scoped p95 fell by 8 ms. Reconnect p95 stayed at 78 ms with one 126 ms sample. Discover p95 increased by 5 ms. The 26 additional reads coincide with two fewer low-read cycles of 20–21 reads. Check the request mix on the next run. Retain revision 47 as the reference. The Pi rebooted before this run. Treat differences as observations across separate windows. No live AMD64, destructive rollback or install test was performed.

## RC102 on Kubelab

31 December 2026 AEDT · [Publication and recovery](validation.md#rc102-on-kubelab) · [Phase 15 verification](development/phase-15-verification.md)

**Source and image.** The combined local suite passed at `0e29c03` after separating ignored historical test overlays from Go package discovery. Coverage included 654 Chromium cases, 131 web unit cases, seven fixture checks, four viewer SDK cases, certificate and developer browser tests, race, vet, chart and contract checks. Native ARM64 and AMD64 image and developer jobs passed. On the Mac both private and published ARM64 containers passed read-only health and readiness checks, denied anonymous inventory and served the same application asset.

**Kubelab.** Verified all seven nodes, Flux source revision, operator access and protected ingress. All 33 focused manifest checks passed for each stage and switch. Strict server dry runs passed. The staging renders kept the original 77 and then 79 resources unchanged, adding only two sources each time. Switching to RC101 changed only the chart reference. The RC102 switch changed the reference and digest. Helm output differed only in the expected chart labels and image.

Flux observed all four commits separately. Revision 200 installed `1.5.0-rc.102+0e29c03c648e` with the reviewed image. Helm history and the single new ReplicaSet showed one upgrade and zero mixed revisions. Two further acknowledged reconciliations preserved Helm history and the serving Pod. ARM64 worker `radxa-cm5-4` had a Ready endpoint and zero console restarts. The Deployment, retained claim, volume, grants and job schedule kept their identities. Pod listing remained allowed and ClusterRoleBinding creation denied for the console identity. Anonymous ingress returned 401. The authenticated session and workload calls returned 200. Apps and Marketplace reloaded without browser errors. The same unrelated overdue lease was present before and after. The scheduled verification job passed at 19:15 AEDT.

**Limits.** The Kubelab migration used ARM64. The [Pi5 qualification](#rc102-on-pi5) followed restoration of power.

## RC101 on Pi5 and Kubelab

31 December 2026 AEDT · [Publication and rollback](validation.md#rc101-on-pi5-and-kubelab) · [Phase 14 qualification](development/phase-14-verification.md)

**Candidate.** The combined offline suite passed on `6501bbd`, including 654 Chromium cases, 131 web units, Go race and vet, contract, chart and framework checks. Native ARM64 and AMD64 jobs passed. Both lab Pods ran on ARM64. The remote backup benchmark and 5,000-option tests used disposable local data. The Pi5 window exercised the standard console workflow.

**Pi5 endurance.** The private ARM64 manifest was `sha256:ee66f6dbd77031baf0ca10bb7cfaccc367d0627016bd9c0dfed25d7c04a9513e` at Helm revision 52. The independent preflight pinned the same seven-Pod topology, claim, boot and six other Pods as the previous run. From 12:35:53 to 14:35:53 AEDT, 241 samples, 25 health and protected inventory probe pairs and 20 authenticated journeys passed. All 20 paged. Seven Pods stayed ready, aggregate restarts held at 27 with zero on the console, and both leases stayed current. No OOMs, observer alerts, slow SQL messages or lost leases were recorded.

| Measure | [Baseline 47](#phase-9-on-pi5) | [RC100 private 50](#rc100-on-pi5-and-kubelab) | RC101 private 52 |
| --- | ---: | ---: | ---: |
| Mean CPU (mCPU) | 0.669 | 0.716 | 0.674 |
| Peak working set (MiB) | 65.531 | 63.641 | 63.523 |
| Active median (MiB) | 19.094 | 18.652 | 20.430 |
| Median change between hours (MiB) | −0.330 | −0.232 | −0.463 |
| Initial / final idle median (MiB) | 16.707 / 16.563 | 17.020 / 17.016 | 19.479 / 18.830 |
| API reads | 595 | 593 | 593 |
| Browser step median / p95 (ms) | 48.5 / 64 | 49 / 69 | 49 / 73 |
| Dashboard median / p95 (ms) | 53 / 56 | 47 / 63 | 48 / 54 |
| Refresh median / p95 (ms) | 51 / 60 | 52 / 61 | 50.5 / 58 |
| Scoped workloads median / p95 (ms) | 41 / 46 | 42 / 48 | 43 / 57 |
| All workloads median / p95 (ms) | 49 / 54 | 52 / 55 | 51 / 57 |
| Reconnect median / p95 (ms) | 60.5 / 68 | 63.5 / 72 | 64.5 / 78 |
| Discover median / p95 (ms) | 19 / 25 | 19.5 / 31 | 18 / 27 |

Dashboard and Discover p95 improved relative to RC100. Scoped reads took 136 ms on the first cycle and 57 ms on cycle seven, when all workloads took 113 ms and reconnect took 90 ms. Twenty separate diagnostic journeys with 15-second pauses had scoped and reconnect p95 of 42 and 54 ms. That shorter cadence may favor warm caches. Keep revision 47 as the reference and repeat the original cadence before attributing the higher tail or idle memory to the application.

**Pi5 rollout.** The public chart matched the private chart after extraction. The ARM64 configuration matched the published manifest. Both upgrades preserved the deployment identity, grants, effective settings except image, NVMe-backed claim and other running Pods. The console could list and patch Deployments. The namespace default account could not patch them. Promotion writes stayed off. Four home probes returned 503 during private installation. Seven returned 503 and one 502 during the public switch. Health, home and readiness recovered to 200, anonymous inventory to 401. Desktop and phone checks covered the live Deployment, storage, keyboard, search, comparison, recovery, history, Apps, Marketplace reloads and sign-out. Each build also passed a separate 41-read smoke cycle. The public build at revision 53 received smoke checks only.

**Kubelab.** The Helm comparison, Kustomize build and strict dry run of both Flux objects passed. All seven nodes were ready. The console on ARM64 worker `radxa-cm5-4` reached a ready endpoint with zero restarts. The Deployment, claim, volume and grant identities and CronJob schedule remained unchanged. The service account could list Pods and could not create ClusterRoleBindings. The RC101 scheduled verification passed at 15:10 AEDT. One unrelated late lease predated the upgrade and stayed unchanged.

Home, health and readiness returned 200 authenticated and 401 anonymously. Anonymous inventory also returned 401. The managed browser session matched the live Deployment and application asset on Pi5. Detail reload, dark phone Dashboard, Apps and Marketplace passed. Neither lab reported unexpected browser failures. No application upgrade or change to promotion permissions was requested or applied.

## RC100 on Pi5 and Kubelab

31 December 2026 AEDT · [Publication, digests and recovery](validation.md#rc100-on-pi5-and-kubelab)

**Build.** The combined development suite on `2a2fa8f` passed, including Go race and vet, API and SDK checks, chart validation, 131 web unit tests and 650 Chromium tests. GitHub verified native ARM64 and AMD64 images. Both lab consoles ran on ARM64. No live AMD64 deployment or Firefox run was part of this release.

**Pi5 endurance.** Private Helm revision 50 used the release source and ARM64 manifest `sha256:8074430079b94565ce55d15e17ccf987f6e8c5813a8527b363d80cc1746c456e`. The independent seven-Pod preflight matched the complete 07:20:54–09:20:54 AEDT window. All 241 samples, 25 health and anonymous inventory probe pairs and 20 authenticated browser cycles passed. Pagination ran in every cycle. All seven Pods stayed ready. Aggregate restarts held at 27 with zero for the console. Both leases stayed current. There were no observer alerts, OOM events, slow SQL messages or lost leases.

| Measure | [Revision 47](#phase-9-on-pi5) | RC100 revision 50 |
| --- | ---: | ---: |
| Mean CPU (mCPU) | 0.669 | 0.716 |
| Peak working set (MiB) | 65.531 | 63.641 |
| Active median working set (MiB) | 19.094 | 18.652 |
| Median change between hours (MiB) | −0.330 | −0.232 |
| Initial / final idle median (MiB) | 16.707 / 16.563 | 17.020 / 17.016 |
| API reads | 595 | 593 |
| Browser step median / p95 (ms) | 48.5 / 64 | 49 / 69 |
| Dashboard median / p95 (ms) | 53 / 56 | 47 / 63 |
| Refresh median / p95 (ms) | 51 / 60 | 52 / 61 |
| Scoped workloads median / p95 (ms) | 41 / 46 | 42 / 48 |
| All workloads median / p95 (ms) | 49 / 54 | 52 / 55 |
| Reconnect median / p95 (ms) | 60.5 / 68 | 63.5 / 72 |
| Discover median / p95 (ms) | 19 / 25 | 19.5 / 31 |

Keep revision 47 as the baseline. Dashboard and Discover p95 rose by more than 10% in this window. Each has only 20 observations. Repeat both measurements under comparable conditions before attributing the difference to code. The local signed and fallback Discover performance checks passed.

**Pi5 rollout.** The public chart matched the private chart after extraction. Revision 51 used the verified GHCR index. Both upgrades preserved the Deployment, six other Pods, NVMe-backed claim, grant identities and effective settings apart from the image. Promotion writes stayed off. During the single-replica switches, five homepage probes returned 503 on the private rollout and seven returned 503 and one 502 on the public rollout. Both recovered to 200 for home, health and readiness, with 401 for anonymous inventory. The console account could list and patch Deployments. The namespace default account could not patch them.

Both Pi5 builds passed desktop and phone checks for the live workload, storage, keyboard navigation, search, comparison, recovery, history, Apps and Marketplace reloads and sign-out. Each separate smoke cycle made 41 API reads. The published image received smoke checks only.

**Kubelab.** Kustomize, the Helm comparison and strict admission passed. Only the rendered image and chart labels changed. All seven nodes were ready. The console on ARM64 worker `radxa-cm5-4` had one refused startup readiness probe, then a ready endpoint and zero restarts. The Deployment, storage, grants and schedule retained their identities or settings. The console account could list Pods and could not create ClusterRoleBindings. One unrelated expired lease predated this upgrade and stayed unchanged. The scheduled verification job using the new digest succeeded at 09:55 AEDT.

The protected ingress returned 401 anonymously and 200 for authenticated health, readiness and home. The browser verified the managed session, live Deployment UID, detail reload, dark phone Dashboard, desktop Apps and Marketplace reloads and the same application asset as Pi5. Neither lab reported browser errors or unexpected request failures. No installed application was upgraded.

## RC99 on Pi5 and Kubelab

30 December 2026 AEDT · [Publication, digests and recovery](validation.md#rc99-on-pi5-and-kubelab)

**Build passed.** On `1a4df30`, `make verify-development` passed Go race and vet, API generation and compatibility, Python fixtures, module conformance, Helm checks, 109 web unit tests, three TypeScript SDK tests and 643 Chromium tests. A local OCI rebuild verified both architectures, the source label, layer hashes and non-root configuration. The labs used the independently verified GHCR index from the tag workflow. Both live Pods ran on ARM64. No AMD64 lab rollout or new endurance comparison was performed.

**Pi5 passed.** The verified chart and image retained the Deployment UID, permissions, six other running Pods, NVMe-backed claim and previous effective settings. Promotion writes remained off and no peers were configured. Five homepage samples returned HTTP 503 during the single-replica switch. Health, readiness and homepage recovered to 200. Anonymous inventory returned 401. Authenticated desktop and phone checks covered the live Deployment, storage, keyboard controls, fleet navigation and search, recovery, history, Apps and Marketplace reloads and sign-out. A fresh browser smoke cycle completed 41 API reads without failure. Keep [revision 47](#phase-9-on-pi5) as the performance reference. The [two-hour Phase 10 comparison](#phase-10-on-pi5) used revision 48.

**Kubelab infrastructure passed.** Kustomize built successfully. The Helm render changed only chart labels and image references. Both changed Flux objects passed strict server-side admission. The Deployment, claim, volume, grants and CronJob schedule retained their identities or settings. The Pod on the ARM64 worker became ready after one refused readiness probe during startup. The service had a ready endpoint, the console had zero restarts and the service account could list Pods but could not create ClusterRoleBindings. The first scheduled verification job on the new image succeeded at 13:05 AEDT. One expired lease in an unrelated namespace predated the rollout and did not change.

**Kubelab browser check passed.** After correcting the local sign-in configuration, authenticated session and scoped Deployment reads returned 200 through HTTPS. The live Deployment UID and the frontend asset matched the expected deployment and Pi5 build. Chromium opened and reloaded workload detail, checked the dark Dashboard at a 390 px phone width and reloaded Apps and Marketplace at desktop width. No browser errors or failed requests were observed. The access policy and ingress credentials on the cluster were unchanged.

## Phase 10 on Pi5

30 December 2026, 09:35:59–11:35:59 AEDT · [Build and recovery](validation.md#phase-10-on-pi5) · [Local comparisons](development/phase-10-performance.md)

**Passed on `7c2c041`.** The same seven-Pod verifier accepted 241 contiguous samples at 30-second intervals, 25 HTTPS probe pairs (health 200 and anonymous inventory 401) and 20 authenticated Chromium cycles with pagination in every cycle. All 593 API reads succeeded. There were no observer alerts, restarts, OOM kills, lost leases, slow SQL events or throttling. The host stayed on the same boot as revision 47. Peak temperature was 49.6 °C. The final check matched revision 48, the image, manifest, effective values and frontend asset. Health and readiness returned 200.

| Measurement | Revision 47 · Phase 9 | Revision 48 · Phase 10 |
| --- | ---: | ---: |
| Browser API reads | 595 | 593 |
| Median / p95 step (ms) | 48.5 / 64 | 49 / 71 |
| Median / p95 Dashboard (ms) | 53 / 56 | 46.5 / 56 |
| Median / p95 refresh (ms) | 51 / 60 | 54.5 / 60 |
| Median / p95 scoped workloads (ms) | 41 / 46 | 42 / 61 |
| Median / p95 all workloads (ms) | 49 / 54 | 51 / 71 |
| Median / p95 reconnect (ms) | 60.5 / 68 | 63.5 / 78 |
| Median / p95 Discover (ms) | 19 / 25 | 17.5 / 21 |
| Health p95 (ms) | 17.7 | 18.1 |
| Mean CPU (mCPU) | 0.669 | 0.670 |
| Initial idle mean CPU (mCPU) | 0.192 | 0.194 |
| Initial idle median (MiB) | 16.707 | 16.676 |
| Active median (MiB) | 19.094 | 19.742 |
| Final idle median (MiB) | 16.563 | 18.867 |
| Mean working set (MiB) | 20.579 | 22.335 |
| Peak working set (MiB) | 65.531 | 64.914 |
| Median growth (MiB) | −0.330 | −0.099 |

The first and last 20 readings define the idle periods. Initial CPU uses the first 19 intervals. Growth compares the last 120 readings with the first 120. Both builds met the limits of 192 MiB peak and 16 MiB growth. Revision 48 used 2.30 MiB more at final idle. Its last 20 readings ranged from 18.82 to 19.61 MiB. CPU was nearly unchanged. Dashboard median improved by 6.5 ms. The slowest scoped and all-namespace workload reads coincided in cycles 7 and 15. Overall p95 rose by 7 ms and reconnect p95 by 10 ms.

**Timing recheck outside the window.** A separate session completed 20 cycles at 15-second intervals, with pagination and 629 successful API reads. The p95 times were 54 ms overall, 39 ms for scoped workloads, 48 ms for all workloads and 53 ms for reconnect. The higher latency did not recur at this faster cadence. The five-minute interval remains the basis for comparison.

Keep [revision 47](#phase-9-on-pi5) as the reference. Watch workload latency, reconnect and final idle memory in the next matched window. This application journey opens workload lists. It does not hold VM detail open, poll a single managed workload kind or exercise large backup and Activity histories. The local fixtures measure those changes independently.

**Outside the window.** Five homepage probes returned HTTP 503 during the single-replica Recreate switch. The next probe returned 200. Authenticated checks before and after verified storage and the Deployment identity, Apps and Marketplace reloads and sign-out. Post-upgrade checks also covered keyboard navigation, threshold controls, fleet search, compare, recovery and history at desktop and phone sizes. No browser errors or unexpected failed requests occurred during these checks.

## Phase 9 on Pi5

29 December 2026, 18:39:13–20:39:13 AEDT · [Build and recovery](validation.md#phase-9-on-pi5) · [Local comparisons](development/phase-9-performance.md)

**Passed on `2a46936`.** The same seven-Pod verifier used for revision 46 accepted all 241 consecutive 30-second readings, 25 probe pairs (health 200 and unauthenticated inventory 401) and 20 authenticated Chromium cycles through HTTPS. All 595 API reads passed, with pagination in every cycle. The workload identities, readiness, restart counts and claim stayed stable. There were no observer alerts, OOM kills, lost leases, slow SQL events or throttling. Peak temperature was 46.3 °C. The final check confirmed revision 47, the same frontend asset, healthy ingress and a ready console with zero restarts.

| Measurement | Revision 46 · Milestone 8 | Revision 47 · Phase 9 |
| --- | ---: | ---: |
| Browser API reads | 603 | 595 |
| Median / p95 step (ms) | 47 / 67 | 48.5 / 64 |
| Median / p95 Dashboard (ms) | 47 / 53 | 53 / 56 |
| Median / p95 reconnect (ms) | 62.5 / 75 | 60.5 / 68 |
| Median / p95 Discover (ms) | 17.5 / 29 | 19 / 25 |
| Health p95 (ms) | 18.8 | 17.7 |
| Mean CPU (mCPU) | 0.691 | 0.669 |
| Initial idle mean CPU (mCPU) | 0.194 | 0.192 |
| Initial idle median (MiB) | 16.004 | 16.707 |
| Active median (MiB) | 20.844 | 19.094 |
| Final idle median (MiB) | 18.770 | 16.563 |
| Peak working set (MiB) | 62.938 | 65.531 |
| Median growth (MiB) | −1.246 | −0.330 |

The first and last 20 readings define the idle periods. The initial CPU figure uses the first 19 intervals. Growth compares the last 120 readings with the first 120. Both peaks occurred before scheduled browser activity. Phase 9 stayed below 192 MiB peak and 16 MiB growth. Final idle memory fell 2.21 MiB. Dashboard median rose 6 ms (13%), with a 3 ms increase at p95. Refresh p95 held at 60 ms. Repeat the Dashboard comparison on the next candidate. This single-node comparison includes intervening QA changes as well as Phase 9. The [synthetic inventory benchmarks](development/phase-9-performance.md) isolate the Phase 9 changes.

**Outside the window.** Five roughly one-second homepage probes failed during the single-replica Recreate switch (one 502 and four 503s). Homepage, health and readiness recovered to 200. Before and after the rollout, authenticated checks matched one bound claim and volume, the expected Deployment target and one optional inventory warning. The post-upgrade browser verified Resource checks keyboard interaction and threshold persistence, fleet search and Deployment identity, disabled promotion, Compare, Recovery, History, Apps, Discover, Installed and reload. Desktop light and phone dark checks recorded no browser errors or failed requests. A separate smoke cycle completed 41 API reads. Remote peers, promotion writes and installer changes were outside this exercise.

## Milestone 8 on Pi5

29 December 2026, 11:14:12–13:14:12 AEDT · [Private build and recovery](validation.md#milestone-8-on-pi5) · [Feature evidence](evidence/multi-cluster-management.md)

**Passed on `554aa69`.** The seven-Pod verifier accepted 241 contiguous 30-second samples, 25 health and anonymous inventory probe pairs (200 and 401) and 20 authenticated Chromium cycles. All 603 API reads succeeded. Every cycle exercised pagination. Pod identities, readiness, restart counts and the bound data claim stayed stable. There were no alerts, OOM kills, lost leases, slow SQL entries or new throttling. Peak temperature was 47.4 °C. The final smoke check confirmed revision 46, the same served asset and a ready console with zero restarts. Later QA commits on main were outside this run.

**Outside the window.** Five roughly one-second homepage probes failed during the single-replica Recreate switch (one 502 and four 503s). Home, health and readiness recovered to 200. A short authenticated cycle completed 41 API reads. Chromium verified the changed asset, one local installation, the live Deployment UID, application search, keyboard tab navigation, Compare, Recovery, History, reload, Apps, Marketplace Discover, Installed and sign-out. Light desktop and dark phone checks recorded no browser errors or failed requests. The Pi ran without peers and with promotion writes disabled throughout. Remote comparison, promotion and reversal on the Pi were outside the test.

| Measurement | Milestone 7 | Milestone 8 |
| --- | ---: | ---: |
| Browser API reads | 590 | 603 |
| Median / p95 step (ms) | 49.5 / 64 | 47 / 67 |
| Median / p95 reconnect (ms) | 62 / 70 | 62.5 / 75 |
| Median / p95 Discover (ms) | 20 / 31 | 17.5 / 29 |
| Health p95 (ms) | 17.6 | 18.8 |
| Mean CPU (mCPU) | 0.689 | 0.691 |
| Initial idle mean CPU (mCPU) | 0.198 | 0.194 |
| Initial idle median (MiB) | 16.475 | 16.004 |
| Active interval median (MiB) | 19.137 | 20.844 |
| Final idle median (MiB) | 16.412 | 18.770 |
| Peak working set (MiB) | 61.730 | 62.938 |
| Median growth (MiB) | −1.623 | −1.246 |

Peak memory stayed below 192 MiB. The median of the final 120 readings was 1.246 MiB lower than the first 120, within the 16 MiB growth limit. Idle medians use the first and last 20 samples. Active medians exclude both idle periods. Initial CPU uses the first 19 intervals. Final idle memory rose 2.358 MiB compared with Milestone 7. Recheck that difference and the 5 ms increase in reconnect p95 on the next comparable run.

## Milestone 7 on Pi5

28 December 22:04:25 through 29 December 00:04:25 AEDT · [Private build and recovery](validation.md#milestone-7-on-pi5) · [Feature evidence](evidence/application-lifecycle.md)

**Passed.** The independent verifier accepted 241 consecutive samples at 30-second intervals, 25 probe pairs and 20 authenticated Chromium cycles on `db459ae`. All 590 browser API reads succeeded. Pagination ran in every cycle. Health returned 200 and anonymous inventory returned 401 every time. Seven running Pods kept their identities, readiness and restart counts. No alerts, lost leases, slow SQL entries, OOM events or new throttling. Peak board temperature was 50.7 °C. A final smoke test confirmed revision 45 with one ready replica.

**Outside the window.** Each short authenticated cycle made 41 API reads. Five homepage probes at roughly one-second intervals returned 503 during the single-replica Recreate switch. Home, readiness and health then returned 200. Chromium verified the changed asset, keyboard access to the live update inventory, Service path, History, conversion from Compose to Visual and YAML and back, draft discard, reload, Apps, Marketplace Discover, Installed and sign-out. Light desktop and dark phone checks recorded no browser errors or failed requests. This read-only trial did not exercise stack creation, image writes or provider reconciliation on the Pi.

| Measurement | Milestone 6 | Milestone 7 |
| --- | ---: | ---: |
| Browser API reads | 628 | 590 |
| Median / p95 step (ms) | 51 / 67 | 49.5 / 64 |
| Median / p95 reconnect (ms) | 62 / 92 | 62 / 70 |
| Median / p95 Discover (ms) | 20 / 28 | 20 / 31 |
| Health p95 (ms) | 18 | 17.6 |
| Mean CPU (mCPU) | 0.712 | 0.689 |
| Initial idle mean CPU (mCPU) | 0.198 | 0.198 |
| Initial idle median (MiB) | 19.686 | 16.475 |
| Active interval median (MiB) | 20.754 | 19.137 |
| Final idle median (MiB) | 19.221 | 16.412 |
| Peak working set (MiB) | 59.254 | 61.730 |
| Median growth (MiB) | −0.098 | −1.623 |

The 192 MiB peak and 16 MiB growth limits passed. Each initial idle CPU calculation uses the first 19 complete intervals. Active medians exclude the first and last 20 readings. Discover p95 rose by 3 ms (10.7%) with a stable median. The three slowest samples were 30, 31 and 34 ms compared with 25, 28 and 30 ms. Recheck the tail on the next comparable run. API totals varied with the number of lower-read cycles. No causal performance claim follows from one window.

## Milestone 6 on Pi5

28 December 2026 AEDT · [Deployment and recovery](validation.md#milestone-6-on-pi5) · [Operator guide](resilience-and-infrastructure.md)

**Passed · 06:03:45–08:03:45 UTC on 28 December 2026.** The private ARM64 build at `11b4e27` ran on the dedicated Pi5 with K3s v1.37.3+k3s1 and Helm 4.3.3. The observer and independent verifier passed all 241 consecutive samples, 25 probe pairs and 20 authenticated Chromium cycles. All seven Pods retained their identities, ready state and restart counts. Health returned 200 and anonymous inventory returned 401 every time. Pagination ran in every cycle. All 628 browser API reads succeeded. There were no alerts, console restarts, out-of-memory events, new throttling, lost leases or slow SQL entries. Peak board temperature was 44.65 °C.

**Rollout and smoke.** Each short browser exercise before and after the upgrade made 41 API reads outside the timed window. During the single-replica Recreate switch, five homepage probes one second apart returned one 502 and four 503 responses. Home, readiness and health then returned 200. Chromium loaded the changed asset over real ingress. It verified sign-in, Deployment health, configuration, passive routes, the retained timeline selection, Apps and Discover reloads, Installed and sign-out. Recovery rejected the reserved console namespace with 403 as designed. Recovery and Resources returned 200 on an application Deployment. Keyboard and phone checks covered light and dark layouts. The maintenance preview reported both control-plane and single-node blockers with no evacuation action. No maintenance or recovery writes ran. See [provider limits](evidence/resilience-and-infrastructure.md#limits) for remaining work.

**Method.** The observer used the prior seven-Pod baseline with the new console Pod, image digest and build identity. A temporary uv-managed ARM64 runtime ran the observer. The independent verifier used the seven-Pod count with all three tests passing. A fresh browser profile began the scheduled workload after ten minutes idle. The final interval was idle.

| Measurement | Milestone 5 | Milestone 6 |
| --- | ---: | ---: |
| Browser API reads | 603 | 628 |
| Median / p95 step (ms) | 48 / 66 | 51 / 67 |
| Median / p95 reconnect (ms) | 63 / 74 | 62 / 92 |
| Median / p95 Discover (ms) | 20.5 / 29 | 20 / 28 |
| Health p95 (ms) | 18 | 18 |
| Mean CPU (mCPU) | 0.677 | 0.712 |
| Initial idle mean CPU (mCPU) | 0.197 | 0.206 |
| Initial idle median (MiB) | 19.260 | 19.686 |
| Final idle median (MiB) | 19.201 | 19.221 |
| Peak working set (MiB) | 44.113 | 59.254 |
| Peak after the first ten minutes (MiB) | 44.113 | 44.355 |
| Change in hourly medians (MiB) | −0.317 | −0.098 |

The peak occurred 30 seconds into the initial idle period following smoke checks. Working set stayed below the 192 MiB limit. The hourly medians were 20.621 and 20.524 MiB, within the 16 MiB growth allowance. Final idle memory was 0.020 MiB higher than Milestone 5. Reconnect p95 rose by 18 ms while its median fell by 1 ms. Repeat the comparison on the next candidate before attributing this change or the 25 additional reads to specific code.

## Milestone 5 on Pi5

28 December 2026 AEDT · [Deployment and recovery](validation.md#milestone-5-on-pi5) · [Investigate a failing Deployment](application-intelligence.md)

**Scope.** Qualify `979764e` on the dedicated ARM64 Pi running K3s v1.37.3+k3s1 and Helm 4.3.3. Preserve the existing installation settings. Compare against [Milestone 4](#milestone-4-on-pi5) under the same two-hour procedure.

**Smoke checks.** Before and after the rollout, Chromium signed in, opened Workloads, reloaded Apps and Marketplace Discover, checked Installed and signed out. Each short endurance exercise made 41 successful API reads. During the single-replica Recreate switch, five homepage samples about one second apart returned 503. Home, health and readiness subsequently returned 200. Anonymous inventory, timeline, configuration consumer and route diagnosis requests returned 401.

The served application bundle changed. Authenticated Deployment Health reported a healthy workload with nine evidence sources and four configuration references. Network showed two passive paths. Keyboard navigation, light desktop and dark phone layout checks passed. The 24-hour selection survived a return from Network and Configuration. The browser recorded no unexpected failures. Active probes, ConfigMap retention and restart writes stayed off. See [isolated K3s results](evidence/application-intelligence.md#isolated-k3s) for fault injection and restart coverage. This read-only trial excluded Marketplace installs, live Secret changes, external client probes and downgrade.

**Method.** The existing observer was pinned to the new commit, Pod UID, imported index and requested manifest. Its baseline included every running Pod and 27 existing restarts across the other six Pods. A temporary uv-managed ARM64 runtime ran the observer. All three independent verifier tests passed with the expected count adjusted from six to seven. A fresh Chromium session checked the new asset with the standard exercise. Smoke activity was outside the timed window.

**Passed · 00:11:47–02:11:47 UTC on 28 December 2026.** The observer and independent verifier agreed. All 241 host samples arrived on schedule. The 25 identity checks found all seven Pods ready with stable identities and restart counts. Health returned 200 and anonymous inventory returned 401 every time. The 20 authenticated browser cycles each exercised pagination. All 603 API reads succeeded. Median browser step time was 48 ms and p95 was 66 ms, compared with 47.5 ms and 65 ms on Milestone 4.

| Browser step | Median (ms) | p95 (ms) | Maximum (ms) |
| --- | ---: | ---: | ---: |
| Dashboard | 51 | 58 | 60 |
| Refresh | 50.5 | 56 | 57 |
| Namespace scope | 44 | 48 | 49 |
| All namespaces | 53 | 60 | 61 |
| Reconnect | 63 | 74 | 76 |
| Discover | 20.5 | 29 | 32 |

| Measurement | Milestone 4 | Milestone 5 |
| --- | ---: | ---: |
| Peak working set | 54.785 MiB | 44.113 MiB |
| Change in hourly medians | +0.211 MiB | −0.317 MiB |
| Initial idle median | 14.022 MiB | 19.260 MiB |
| Final idle median | 14.285 MiB | 19.201 MiB |
| Mean CPU | 0.655 mCPU | 0.677 mCPU |
| Initial idle mean CPU | 0.184 mCPU | 0.197 mCPU |
| Health p95 | 17.5 ms | 18 ms |

The working set stayed below 192 MiB and hourly growth stayed below the 16 MiB allowance. Final idle memory increased by 4.916 MiB from Milestone 4. The difference was already visible before the first cycle and appeared in anonymous resident memory as well. The final idle median was slightly lower than the initial one within this run. Recheck idle memory and reconnect timing on the next comparable run before attributing the differences to a specific feature. Peak board temperature reached 50.7 °C. There were no alerts, out-of-memory events, console restarts, new throttling, slow SQL entries or lost leases.

## Milestone 4 on Pi5

27 December 2026 AEDT · [Deployment and recovery](validation.md#milestone-4-on-pi5) · [Platform administration](evidence/platform-administration.md)

**Scope.** Fast-forward local main from `dd8284d` to `3626be6`. Run the two-hour [endurance procedure](development/testing.md#two-hour-endurance) on the dedicated ARM64 board with its existing configuration. The K3s version is v1.37.3+k3s1 and Helm is 4.3.3. Keep revision 41 available. Stop on instability and investigate before promotion.

**Smoke checks.** Workloads, Apps and Marketplace reloads, Installed and sign-out succeeded before and after the upgrade. One homepage request returned 503 during the switch. Subsequent HTTPS home, health, readiness and session checks returned 200. Anonymous requests to inventory, profiles, receipt lookup and discovery returned 401. Authenticated profile discovery returned both v3 presets with zero load balancers allowed. The existing namespace administration restriction returned 403. Discovery returned its expected disabled state with an empty approved type list. These defaults limit feature coverage on Pi5. The [K3s integration results](evidence/platform-administration.md) cover enabled exploration and setup writes.

**Endurance method.** A private copy of the Pi's seven-Pod observer pinned the new build, UID and imported index while checking the manifest in the Pod spec. A temporary uv-managed interpreter kept the host installation unchanged. The independent verifier used seven expected Pods in place of its six-Pod default. All three verifier tests passed at seven. The Chromium driver read the Pi account privately, kept the original live exercise and checked the served bundle. The smoke cycles each used 41 successful API reads and exercised pagination. Smoke data is excluded from the timed window.

**Passed · 04:30:39–06:30:39 UTC on 27 December 2026.** The observer and independent verifier agreed. All 241 samples arrived on schedule. All 25 checks confirmed stable Pod identities and restart counts, health HTTP 200 and anonymous inventory HTTP 401. The 20 signed-in Chrome cycles exercised pagination every time and made 603 successful API reads with zero failures. Across all browser steps the median was 47.5 ms and p95 was 65 ms.

| Browser step | Median (ms) | p95 (ms) | Maximum (ms) |
| --- | ---: | ---: | ---: |
| Dashboard | 48 | 59 | 65 |
| Refresh | 48 | 58 | 81 |
| Namespace scope | 44 | 47 | 49 |
| All namespaces | 54.5 | 58 | 59 |
| Reconnect | 57 | 72 | 72 |
| Discover | 19.5 | 32 | 33 |

The console working set peaked at 54.785 MiB against a 192 MiB limit. The median grew by 0.211 MiB between hours against a 16 MiB allowance. CPU averaged 0.655 mCPU overall and 0.184 mCPU during the initial idle period. Peak board temperature was 44.1 °C. Health latency reached 17.5 ms at p95. There were no alerts, out-of-memory events, slow SQL queries or lost leases.

## Milestone 3 on Pi5

27 December 2026 AEDT · [Artifacts and recovery](validation.md#milestone-3-on-pi5) · [Feature evidence](evidence/gitops-automation.md) · [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52034778544)

**Integration.** Main fast-forwarded from `5a81c81` to `26da31e`. The application tree matches `20c4cf8`, which passed the combined local suite. Later changes cover tests and documentation. Local framework and generated contract checks passed. GitHub verified the contract and browser suite, both native architectures and both developer kits. The [signed workspace workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52034778555) published `workspace-v1.5.0-rc.98.49` from the application commit.

**Deployment.** K3s v1.37.3+k3s1, Helm 4.3.3, standalone ARM64. The server dry run and final manifest comparison showed only the digest changed. The running container matched the reviewed revision and configuration digest. The Pod was ready with zero restarts, no warning events and no panic or error log markers. The retained claim was bound on NVMe. The Deployment, Service, Ingress, service account, volume, claim, cluster role bindings, scheduled job identities and six other active Pods matched the baseline. The sampled workload, Service, Ingress and autoscaler permissions were unchanged.

**Ingress and sign-in.** Health, readiness, session discovery and the home page returned 200 over verified HTTPS. Setup stayed closed. Inventory and all three new read paths rejected anonymous requests with 401. Chromium signed in and out before and after the upgrade. The signed-in Network view showed the Helm ownership restriction. Scaling reported no autoscaler on the console Deployment. A 390-pixel dark view reopened Network after reload. The 1440-pixel light view passed. Apps and Marketplace Discover reloaded and the Installed view opened. A first smoke attempt selected the namespace control instead of the Deployment and encountered a 403 on namespace discovery. After scoping selection to the workload list, two runs passed. The only error response in those runs was the expected 409 explaining unconfigured Git proposals. No draft action appeared.

**Limits.** The Pi has no Flux controllers or Git integration configured. No application install, external Git write, public networking change or two-hour endurance run was performed during this upgrade. Mixed-worker scaling and private HTTP checks are recorded separately in the feature evidence.

## Milestone 2 on Pi5

27 December 2026 AEDT · [Artifacts and recovery](validation.md#milestone-2-on-pi5) · [Feature evidence](evidence/application-deployment.md) · [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52021542331)

**Integrated checks.** The full local `make verify-development` run on `0e85a30` passed. It covered Go and MCP race tests, vet, chart and API checks, 100 web unit tests, 78 Python end-to-end fixtures, all 362 main Chromium cases, the certificate platform, and developer kit and browser checks. This run included the corrected calendar regression and all three new deployment and template browser scenarios. GitHub verification passed on both native architectures. The [automatic workspace workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52021542456) published `workspace-v1.5.0-rc.98.48` from this commit.

**Standalone upgrade.** ARM64 Pi5, K3s v1.37.3+k3s1. The server dry run passed. Comparing rendered manifests before and after showed only the image digest changed. The Deployment, bound claim, backing volume, service account, ingress and cluster role bindings were retained. The Pod became ready with zero restarts. The running image configuration and revision matched `0e85a30`. Other active Pod identities were unchanged.

**Ingress.** Health, readiness, the root page and session discovery returned HTTP 200. Setup stayed closed. Inventory, template and namespace registry reads returned HTTP 401 without a session. Chrome loaded and reloaded the protected deployment route at 390 px in dark mode and 1440 px in light mode. Both showed sign-in. Tab moved from username to password. There was no page overflow, failed request, console error or page exception. The served application and deployment JavaScript and CSS matched the local build byte for byte.

**Authenticated follow-up.** After the main rollout record, a separate read-only Chrome session signed in through the Pi5 ingress and checked the same application asset. It exercised Dashboard, refresh, scoped and all-namespace Workloads, reconnect, Marketplace Discover and installed resource viewers. The new deployment view survived reload on desktop (1440 px) and phone (390 px). Editing the draft from one replica to two in Advanced YAML carried the count back to Guided. Images and Private templates opened in both layouts. The session recorded 56 successful API reads, zero blocked requests, zero HTTP errors and zero browser errors. Only password sign-in and same-origin GETs were permitted. No workload was submitted.

**Scope.** These checks do not establish an authenticated installation, recovery through Marketplace or two-hour endurance on this build. The previous endurance results below apply only to their stated builds. Kubelab was outside this rollout.

## 1.5 RC98 mixed-architecture qualification

26 December 2026 AEDT · [Verified artifacts and recovery](validation.md#15-rc98-mixed-architecture-qualification) · [ARM64 comparison](development/rc96-quality.md#two-hour-pi5-comparison)

**Before publication.** The full development suite on `a009d18` passed, including Go race tests and vet, 87 web unit tests and 355 main Chromium cases. Pi5's earlier two-hour run covered `313d6e8`. Only tests and documentation changed between that build and the tag. Kubelab's isolated AMD64 deployment used the release source, a new local account, read-only Kubernetes access and 16 zero-replica fixtures. The browser used a loopback port forward. The private AMD64 image and the published ARM64 rollout exercise different paths.

| Two-hour result | Pi5 ARM64 | Kubelab AMD64 |
|---|---:|---:|
| Samples / probe pairs / authenticated cycles | 241 / 25 / 20 | 241 / 25 / 20 |
| API reads | 606 | 555 |
| Browser step median / p95 | 66 / 213 ms | 98 / 232 ms |
| Peak working memory | 40.99 MiB | 51.95 MiB |

Pi5 used its host observer. AMD64 used Kubernetes metrics at 30-second intervals. Differences in scope, traffic, instrumentation and hardware preclude a direct speed or memory comparison.

**Thermal condition.** The default `balance_performance` profile failed twice on new hardware throttle events. A third attempt under `balance_power` stopped after 19 cycles because the observer assumed fixed metric suffixes. After correcting the observer, the full run passed on `balance_power` from 10:33 to 12:33 AEDT. It peaked at 51 °C with zero new throttle events, restarts or browser failures. All eight preferences returned to their original values. Test credentials, namespace, temporary RBAC and maintenance pods were removed. Existing AMD64 pod identities, VM readiness and chart and schedule generations matched the baseline. The original power profile remains unqualified for sustained AMD64 load.

**Published image.** Pi5 and Kubelab both ran the verified index on ARM64. Pi5 retained all six rendered resources with only the image changed. Twelve authenticated journeys completed with 329 reads and a 132 ms p95 step time. Kubelab passed 17 deployment checks and server admission. Only version metadata and the image changed across 12 rendered resources. Anonymous probes returned 401 and authenticated health, readiness, inventory and installation probes returned 200. All seven nodes were ready. Storage, scheduled jobs and the tested service account permissions matched the baseline.

**Workspace and Marketplace.** Before and after each rollout, Chrome showed the same installation IDs (12 on Kubelab, one on Pi5). Apps group creation opened and cancelled, then Apps reloaded. All 13 catalog icons matched their digests and fit within their frames. Each lab's Discover screenshot matched its own baseline byte for byte. Twelve install options remained available and Plex stayed blocked. No live install, hotplug, storage disruption or automatic app upgrade was performed.

**Follow-up.** The [post-release review](development/rc98-post-release-review.md) reproduced five gaps in isolated fixtures. Prioritise disk deletion safeguards, archive verification and release-name reuse checks before broader deployment. Both labs have S3 backups disabled.

## 1.5 RC92 scalability and maintainability

24 December 2026 AEDT · [Artifacts and rollback](validation.md#15-rc92-scalability-and-maintainability) · [Pi5 measurements and methodology](development/rc92-performance.md#two-hour-qualification-on-pi5)

**Pi5.** All 241 samples, 25 ingress probe pairs and 20 authenticated Chrome cycles passed over two hours on ARM64. Compared with RC91, median reconnect fell from 1,449.5 ms to 65.5 ms. Browser step p95 fell from 1,482 ms to 227 ms. The dashboard median rose from 118.5 ms to 159 ms. Mean CPU rose by 0.033 millicores and the mean working set rose by 0.726 MiB. A separate short recheck left a 6 ms dashboard median difference. Repeat the scheduled comparison to track the effect of idle time.

**Kubelab.** Flux applied [the pinned configuration](https://github.com/zoom-jaredallen/kubelab/commit/756d21e305cc7f536618835977c599ae4f797dc3) on a seven-node cluster with six ARM64 nodes and one AMD64 node. The console served authenticated health, readiness, inventory and installation requests over HTTPS. Anonymous requests returned 401. Inventory reported seven nodes. The PVC and installation IDs stayed unchanged. The service account checks and scheduled jobs matched the baseline.

Chrome found the same 12 installations on Apps, opened and cancelled group creation, then reloaded the page. Discover matched the pre-deployment capture byte for byte at 1440 × 1050 in dark mode. All 13 catalog icons matched their expected hashes and fit their containers. Twelve apps offered installation. Plex stayed blocked. The test did not upgrade applications or change the catalog.

## 1.5 RC90 recovery and efficiency

24 December 2026 AEDT · [Artifacts and rollback](validation.md#15-rc90-recovery-and-efficiency) · [Implementation and local tests](development/rc89-90.md)

**Pi5 on ARM64.** The private image from the exact RC90 commit passed a continuous run from 13:25:23 to 15:25:23 AEDT. A previous attempt ended before its first scheduled browser cycle. Its 23 samples were excluded. The fresh session passed sign-in, Apps reload and Marketplace checks, followed by 20 scheduled cycles covering dashboard refresh, namespace changes, workload pagination, offline recovery, Installed and Discover. Chrome recorded 561 successful API reads and no failures in those cycles.

All 241 samples and 25 pairs of ingress checks passed. Health returned 200 and anonymous inventory returned 401. The same seven pods stayed ready with no new restarts. No observer alerts, out-of-memory kills, slow SQL or lost leases were recorded. CPU temperature peaked at 49.05 °C. Console CPU averaged 0.676 millicores. The working set peaked at 45.09 MiB and its median fell 0.81 MiB between hours.

Median browser step time was 79.5 ms and p95 was 1,430 ms. Reconnect was the slowest step, with a maximum of 1,446 ms. Every other timed step finished within 250 ms. The RC88 run had a lower p95 of 1,115 ms and lower peak working set of 21.04 MiB. The runs used different browser automation and initial memory conditions, so these observations alone cannot establish a regression or an improvement.

**Isolated Pi5 checks.** After the endurance window, a separate ARM64 test process exercised the inventory HTTP handler against synthetic Kubernetes pages on loopback. Each scenario had a two-core limit. Latencies cover successful requests. RSS includes the fixture and test server.

| Scenario | HTTP 200 | HTTP 429 | p50 | p95 | Upstream LISTs | Peak RSS |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 40 sequential requests | 40 | 0 | 3.62 ms | 5.98 ms | 320 | 42.6 MiB |
| Five batches of eight matching requests | 40 | 0 | 4.71 ms | 10.12 ms | 40 | 40.4 MiB |
| Three batches of 40 distinct namespaces | 96 | 24 | 51.44 ms | 85.99 ms | 768 | 47.5 MiB |

The distinct-scope overload triggered the configured limit of four active and 28 queued reads. The sign-out fixture rejected reuse of a logged-out session. No burst traffic was sent to the live Kubernetes API. The endurance test covered read-only use and did not exercise application upgrades or sustained installation load.

**Kubelab.** Flux reconciled Helm revision 189 on a Radxa CM5. The running console matched the verified multi-architecture digest and had zero restarts. Anonymous ingress requests returned 401. Authenticated health, readiness, inventory and installation reads returned 200. Inventory showed seven nodes. The activity volume identity, ingress TLS reference, sampled service account permissions and scheduled job settings matched the baseline. Renovate remained suspended.

Authenticated Chromium showed the same 12 installation IDs and all 12 Apps tiles, including icons. The group dialog opened and cancelled, and Apps reloaded. Marketplace showed 13 verified icons and 12 install actions. Plex remained pending. The Discover capture matched the pre-deployment image byte for byte. No browser errors or HTTP 5xx responses were observed.

## 1.5 RC88 performance and reliability

24 December 2026 AEDT · [Artifacts and rollback](validation.md#15-rc88-performance-and-reliability) · [Design and benchmarks](development/rc86-88-quality.md)

**Pi5.** The two-hour run covered 06:21:56–08:21:56 AEDT on the private ARM64 build from `b42acb7`. The release commit differs only in a test fixture and documentation. The observer pinned all seven pod identities and their pre-existing restart counts. The interactive runner timed out before the test. A separate authenticated Chrome tab ran the same six timed UI steps with network event checks. It measured 20 cycles of dashboard, refresh, namespace and all-workload reads, offline recovery and Marketplace discovery. All 20 also paged forward and back, visited Installed and returned to Discover. Apps showed Headlamp after a reload. The recorded timings include browser automation overhead.

The independent gate passed 241 samples, 25 probe pairs and 634 successful API reads with zero browser errors. Median step time was 176 ms and p95 was 1,115 ms. The console averaged 1.491 millicores and peaked at 21.039 MiB working set. The median fell by 0.172 MiB between hours. CPU temperature peaked at 49.6 °C. No restarts, memory kills, throttle flags, slow SQL or lost leases were recorded during the window.

**Kubelab.** Flux reached Helm revision 187 with the verified index. The authenticated browser retained all 12 installation IDs and displayed the 13 expected icons, 12 install actions and pending Plex. The before and after Discover captures matched. The activity claim, sampled permissions, ingress reference and scheduled job suspension settings were preserved. The published image did not replace the private build on Pi5.

**Limits.** The run covered read-only use. It did not qualify sustained installation load. Two isolated checks reproduced existing RC85 issues on RC88. Built-in account roles were missing from scratch backup verification, pausing remote retention. The VM boot placement guard treated a 404 for a missing PVC as unknown. Verify recovery separately and confirm backing storage before VM creation.

## 1.5 RC85 guided NetworkPolicy configuration

23 December 2026 AEDT · [Release evidence and recovery](validation.md#15-rc85-guided-networkpolicy-configuration) · [Guided access checks](development/app-marketplace/helm-access.md#rc85-lab-review--23-december-2026)

| Check | Kubelab | Pi5 |
| --- | --- | --- |
| Deployed console | Flux reached revision 185. The console ran on a Radxa CM5. All seven nodes were Ready. | Helm reached revision 8 on the Raspberry Pi 5. The upgrade script restored the TLS Secret reference omitted by the quickstart chart. Signed-in Chrome verified HTTPS. |
| Guided access | Light and dark Chromium sessions detected the restriction, reviewed, applied, rediscovered and removed the approved Headlamp rule. Traefik admission remained blocked. NodePort and LoadBalancer passed review only. | Signed-in Chrome showed the existing private Headlamp with no unnecessary policy action. An isolated restricted installation on the candidate demonstrated denied → HTTP 200 → denied in both themes. |
| Marketplace | All 12 installation IDs survived. Discover had zero changed pixels at 1212 × 1688 compared with RC84. | The Preview file matched the expected hash. The hero, category links and application grid loaded. All 15 visible images decoded. |

Both consoles showed 13 catalog entries and 12 install actions. Plex remained pending. Both pods ran the verified image with zero restarts. PVC identities, sampled permissions, scheduled job suspension settings and Headlamp ownership, endpoints and private Service matched the baseline. Headlamp’s page and JavaScript hashes matched over loopback. No new LAN route was published.

## 1.5 RC84 guided NetworkPolicy checks

23 December 2026 AEDT · [Release evidence and recovery](validation.md#15-rc84-guided-networkpolicy-checks) · [Assessment rules](development/app-marketplace/helm-access.md#guided-networkpolicy-checks--rc84)

Kubelab recovered from a power outage. The API identity matched and all seven nodes were Ready. After a transient rate limit and browser timeout, the isolated candidate passed four Headlamp admission reviews against live Kubelab. Pi5 passed the same candidate checks without a policy warning.

| Deployed RC84 check | Kubelab | Pi5 |
| --- | --- | --- |
| Authenticated Apps | 12 installation identities preserved and tiles visible after reload | Headlamp remained private after reload |
| Headlamp access | The drawer and both reviews named `private-lab` and TCP 4466 in light and dark themes | No false warning for the unrestricted backend |
| Server dry runs | NodePort and LoadBalancer passed in both themes | Both passed in the existing Chrome session |
| Marketplace Discover | Zero differing pixels in the 1212 × 1688 comparison | Hero, all 13 icon dimensions and install options matched the baseline |

NodePort kept Service port 80. LoadBalancer used listener 18083. Both targeted TCP 4466. Reviews stopped before Apply. The original Helm ownership, workload, endpoint, private Service and policy snapshots matched, and private Headlamp HTML and JavaScript hashes stayed identical. These checks exercise detection and admission. No new LAN route was published.

Both Cluster Desk pods ran the verified index with zero restarts at inspection. Storage identities and sampled permissions stayed unchanged. Preview revision 6 retained 12 install options and a blocked Plex entry. Renovate stayed suspended on Kubelab.

## 1.5 RC83 guided Helm access

22 December 2026 AEDT · [Release evidence and hashes](validation.md#15-rc83-guided-helm-access) · [Ownership checks and procedure](development/app-marketplace/helm-access.md)

The guided workflow creates a separate Service for a verified native K3s Helm web application. The listener port can be changed for LoadBalancer when another service already uses the chart port. Workload identity, selectors, TCP backend and target port remain fixed.

### Headlamp on Kubelab and Pi5

Both authenticated Chrome sessions opened **Workspace → Apps → Set up access** for the native Helm installation. Each lab passed two server dry runs. NodePort requested automatic allocation with local traffic policy and Service port 80. LoadBalancer used cluster traffic policy and Service port 18083 to avoid the Pi5 Traefik listener. Both kept the workload selector and TCP target 4466 fixed. A mismatched name blocked Apply, an exact match enabled it and clearing the field blocked it again.

The private Service returned HTTP 200 for its page and JavaScript bundle through loopback port forwarding on both labs before and after rollout. The response hashes matched. The Kubernetes resource snapshots and Helm operation identifiers stayed unchanged through review.

### Live LAN verification · 23 December 2026 AEDT

RC83 (`ab83c9a0486a`) passed all four publication and withdrawal checks. The operator used **Apps → Headlamp → Set up access** in Chrome and **Networking → Load balancers → Withdraw** between tests. The existing Helm Service remained private. Both Headlamp backends ran on ARM64.

| Lab | NodePort with Local policy | LoadBalancer with Cluster policy |
| --- | --- | --- |
| Kubelab · K3s 1.36.3+k3s1 · kube-vip 1.0.4 | HTTP 200 on the node hosting Headlamp | HTTP 200 on the assigned VIP, port 18083 |
| Pi5 · K3s 1.37.3+k3s1 · ServiceLB | HTTP 200 on the assigned node port | HTTP 200 on the node address, port 18083 |

From the LAN Mac, `curl --noproxy '*' --fail` (8.7.1) retrieved the HTML and JavaScript through each route. Both SHA-256 hashes matched the corresponding private baseline obtained with `kubectl -n headlamp port-forward --address 127.0.0.1 service/headlamp :80` (kubectl 1.36.2). Both LoadBalancer URLs also reached Headlamp’s cluster chooser in Chrome. Headlamp authentication was outside this connectivity test.

Kubelab initially denied ingress. The temporary policy allowed TCP 4466 to Headlamp from a single /32 at a time. NodePort required the client address. LoadBalancer required the forwarding node’s overlay address. Address assignment and ready endpoints alone did not establish LAN reachability.

After withdrawal, the four routes and both additional LoadBalancer node ports stopped accepting connections. The temporary policy and released kube-vip lease were removed. No test ServiceLB workload remained. Deployment, private Service, ready endpoint, original policy and Helm ownership snapshots matched the baseline. Both private backends still served identical content and both Apps tiles showed **Set up access** after reload.

## 1.5 RC81 Apps and Preview 6

22 December 2026 AEDT · [Artifact hashes](validation.md#15-rc81-apps-and-preview-6) · [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50955906803) · [Tag verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50955914812)

The local Chromium suite passed 317 main tests, one certificate test and one developer test with no skips. The signed artwork check covered both themes at 320 and 1440 pixels. The native ARM64 job on main initially failed during temporary Git directory cleanup in the Route 53 fixture. Twenty local repetitions with race detection, the failed job retry and the independently built tag passed. Both native architectures and both kit jobs passed. The catalog suite passed 101 tests.

### Lab rollout

The verified chart rendered 12 resources for Kubelab and six for Pi5. Only version metadata and the image changed against the previous chart with the same values. Both ARM64 consoles used the verified index, became ready with zero restarts and returned HTTPS 200 for health and readiness and 401 for anonymous installation inventory. Claim identities, ingress TLS references, sampled service account grants and scheduled job settings matched the baseline. Renovate stayed suspended. No application upgrades or endurance runs were part of these checks.

- **Kubelab** passed 17 deployment tests and server admission checks. [GitOps change 1041f992](https://github.com/zoom-jaredallen/kubelab/commit/1041f9927a521356caed11d9b5129994d3ae998f) reconciled through Flux to Helm revision 177, chart `1.5.0-rc.81+af48d7c25b6a`, on a Radxa CM5. Authenticated Chromium verified the same 12 installation identities, one launchable app, 11 private entries, 12 installation icons, group creation dialog cancellation and reload. Discover served 13 verified icons and 12 install buttons. All changes in the 1212 × 1688 Discover captures were confined to the three icon columns.
- **Pi5** retained the NVMe claim. Existing local patches to the image and ingress TLS list conflicted with Helm server-side apply and its automatic rollback. The old pod remained ready. A client-side Helm upgrade with existing values and the verified digest succeeded at revision 4. The quickstart chart omits the per-host TLS secret. Restoring that reference resolved a transient default certificate response. The cached Preview matched revision 6 byte for byte. Headless Chromium reached sign-in over trusted HTTPS. The original desktop Chrome profile reported an unreachable address. The authenticated follow-up used the in-app browser. Desktop Chrome connectivity remains unconfirmed.

### Authenticated Pi5 browser checks

On 22 December 2026 AEDT, Settings showed `1.5.0-rc.81` with the console update channel off. The signed-in session used the Classic palette at 1280 × 720. The pod remained ready with zero restarts.

- **Apps** had no Marketplace installations. A temporary shortcut opened Pi5’s HTTPS health page in a new tab and returned `ok`. The grid and list, pinning, group creation and collapse, recent launches, keyboard tab navigation, matching and empty searches, and reload passed. The shortcut and group rendered in both modes. Removing the group kept its shortcut. After cleanup and reload, Apps returned to its original empty state and Dark mode. Installed application tiles were covered separately by the populated browser fixture and the Kubelab check.
- **Marketplace** displayed the illustrated Discover banner and all 13 Preview 6 icons in both modes. All 13 image references and positions matched across modes. Every image loaded within a square frame with at least 5 CSS pixels of clearance and preserved its aspect ratio. No clipping, horizontal overflow or browser console warnings or errors were observed. The ARM64 filter retained 13 listings and 12 install buttons. Media showed Jellyfin, Plex and Seerr. Plex remained pending. Both filters were restored. No applications were installed or upgraded.

### Recovery

For Kubelab, revert the paired GitOps pins to the configuration at `8598ca3a` (Helm revision 175, chart source `dde43899`, RC76 index `sha256:ada4473fb18aa9bb8659764d042623414a79c5cef9396b83ffa12a725049e2e1`) and confirm Flux, the actual running digest and the retained claim. For Pi5, revision 1 records the RC76 chart. Its live test image was separately patched to `localhost/cluster-desk:pi5-f9d591b598b5`. Confirm the intended image is available, preserve the claim and explicitly restore the existing TLS secret reference after any Helm change. Verify HTTPS and the effective image independently of Helm history. Review data compatibility before any downgrade. Catalog corrections require a higher signed revision.

## 1.5 RC77 performance and Pi5 endurance

[Artifact verification](validation.md#15-rc77-performance-and-pi5-endurance) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50694566958) · [Performance methodology](development/performance-after-rc76.md)

The standalone Pi5 ran [9301eeb](https://github.com/zoom-jaredallen/cluster-desk/commit/9301eeb799b0d98e62febfcaadd1ed8159710b37) from 20 December 2026 at 10:18:20 AEDT to 21 December at 10:18:20 AEDT. RC77 commit `ae23007` differs only in version metadata and documentation. The integrated local verification passed Go race tests, vet, API and Helm checks, 61 web unit tests, 308 main browser tests and the certificate and developer suites.

All 2,881 readings were continuous and all 289 pairs of HTTPS checks returned 200 for health and 401 for anonymous inventory. The NVMe system, boot and claim checks passed. All six pods stayed ready across the checks with unchanged identities and restart counts. No alerts, OOM kills, lost leases or slow SQL were recorded. The earlier interrupted RC76 test is excluded.

| Idle observation | Mean | Peak |
|---|---:|---:|
| Console CPU | 0.163 mCPU | 0.499 mCPU |
| Console working set | 12.627 MiB | 16.906 MiB |
| Pi5 temperature | 47.0 °C | 50.7 °C |

First-hour and last-hour working-set medians were 12.516 and 12.699 MiB, an increase of 0.183 MiB. Health latency was 18.0 ms at p95. This window measured idle stability. It did not exercise logged-in workflows or the published image.

### Private RC78 smoke test

After archiving that window, Pi5 switched only the console image to `f9d591b`. The ARM64 manifest, deployment, ingress, PVC, controllers and lease checks passed, with zero console restarts. All 11 browser checks passed on deployed assets with fixture API responses. The initial 2880-pixel light fallback capture differed by one red-channel level in one pixel. The unchanged rerun matched all twelve Discover baselines exactly. The authenticated two-hour run is separate.

The native Pi5 placement fixture used three sets of twelve iterations with two Go processors. Medians for 500 and 501 Pods were 3.19 ms and 3.10 ms, respectively, with two and three Kubernetes lists. For 500 Pods with larger annotations and environment data, the median was 32.98 ms and 2,029,804 allocated bytes per operation. These are fixture results, independent of live cluster latency. Restore the previous private `9301eeb` image if the RC78 rollout regresses, then verify readiness, storage, ingress and controller continuity.

## 1.5 RC76 Kubelab

[Artifacts and recovery](validation.md#15-rc76-performance-and-reliability) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50494903003) · [Performance plan](development/performance-reliability.md)

On 19 December 2026, `make verify-development` passed at `dde4389912b36b470945bbc152ea73ce1df9df62` including 300 browser tests. Native ARM64 and AMD64 checks passed in CI. The live console ran on ARM64. All 12 Marketplace home fixture images matched the reference byte for byte across both themes, both catalog states and three widths. Live layout matched RC75 with small differences confined to icon rendering.

The GitOps render and admission checks passed. Four live RBAC objects matched the render. The service account could get pods and retained its existing ability to list secrets across namespaces. It could neither delete nodes nor create cluster role bindings. The protected session endpoint returned 401 without login. The rollout preserved 97 claim identities, bindings and phases, 14 K3s HelmChart identities and the identities and restart counts of 25 monitored controller pods.

Authenticated browser checks found 13 listings including pending Plex. Installed retained 12 entries after reload. Workspace Apps retained 11 private entries and one Open Seerr action after reload. These were read-only checks. No applications were installed or upgraded. Automatic upgrades remained disabled and Pi5 stayed paused.

### Inventory timing

Four rounds per concurrency level used one authenticated operator via ingress. Times are client milliseconds per inventory request. The first RC76 trial was excluded because another workload fell below its desired replica count during the health check. The repeat passed all checks.

| Concurrent readers | Requests per build | RC75 median | RC76 median | RC75 p95 | RC76 p95 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 | 4 | 184.55 | 175.15 | 310.4 | 194.1 |
| 5 | 20 | 166.50 | 155.75 | 412.9 | 192.2 |

These small sequential runs cannot establish a sustained improvement. A separate 24-hour observation began at 14:14:19 UTC on 19 December, ending at 14:14:19 UTC on 20 December 2026. At rollout the result was pending. Review 30-second metrics for CPU, working set, RSS, restarts, readiness, storage, leases, verification jobs and node health alongside five-minute ingress and pod checks. Report gaps and compare the first and last hour before concluding.

## 1.5 RC75 Kubelab

Follow-up [shared Marketplace qualification](development/app-marketplace/installer-review/kubelab-rc75.md) covered all 12 eligible apps after recovery. The initial rollout checks below preceded those installations.

[Artifacts and recovery](validation.md#15-rc75-guided-marketplace-installer) · [Earlier isolated installation trials](development/app-marketplace/installer-review/managed-preview-5.md)

On 19 December 2026, `make verify-development` passed locally with Node 26, including 283 browser tests. GitHub verified the UI with Node 24 and the native images on ARM64 and AMD64. Kubelab controllers restarted before deployment on RC73. Rollout waited for stable readiness and leases. The chart retained the existing permissions, storage and scheduling preferences. Live roles and bindings matched the render, the activity claim retained its identity and unauthenticated ingress returned 401.

Authenticated Chrome showed 13 signed Preview 5 listings and 12 Install controls. Plex stayed pending. Jellyfin package 1.0.2 opened setup with namespace `jellyfin`. After reload, Seerr appeared in both Marketplace → Installed and Workspace → Apps. No provisioning or install confirmation was submitted. Namespace approval and storage requirements still apply. Existing K3s HelmChart identities and generations were unchanged.

Pi5 stayed paused and automatic application upgrades stayed off. Open WebUI on ARM64 and authenticated Stirling PDF processing remain outside the verified scope.

## 1.5 RC69 Longhorn task and volume reviews

[Published artifacts and recovery](validation.md#15-rc69-longhorn-task-and-volume-reviews) · [Longhorn operator guide](longhorn.md)

On Kubelab, Chrome reviewed the source, publisher and package digest before installing the signed Longhorn workspace. Chrome could not route directly to the private address, so the browser used a temporary loopback relay to the authenticated HTTPS ingress. The relay restricted updates to the verified Longhorn package and was removed after testing. The ingress rejected anonymous access.

The dashboard matched 78 volumes across six Longhorn nodes. All 54 attached volumes were healthy and the other 24 were detached. Chrome checks covered node placement, volume details, recovery points, snapshots, backups, backup targets, recurring jobs, events, settings and task history. Create and both clone forms loaded the applied two-replica default. All 21 provider collections responded. An unconfirmed creation review produced no task. Destructive operations stayed disabled, with volume and snapshot deletion also denied by Kubernetes RBAC.

All 84 PVC identities and binding states, the 40 Longhorn pod identities, and three running VM instances were retained. All 155 workload controllers met their desired counts. One unrelated workload scaled down through its autoscaler. No Kubelab storage changes were confirmed. Purge completion and automatic refresh after mutations were tested on the isolated ARM64 Pi with the same application fixes before release. Multi-node recovery was outside this rollout.

## 1.5 RC68 Shared Marketplace Preview

[Release evidence](validation.md#15-rc68-shared-marketplace-preview) · [Catalog operation and rollback](development/app-marketplace/helm-automation.md)

Anonymous GHCR retrieval, Ed25519 verification, all eleven package checks and an offline restart passed. A corrupt package, signer mismatch, lower revision and conflicting revision failed closed. [A second run](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50027586717) found no change and skipped publication. An isolated simulation with a separate temporary key advanced each of the three chart versions on both lab fixtures without changing the approved workloads. No genuine newer upstream version was promoted in this check.

Both hosts verified revision 1. Local test journals using the deployed service account permissions exercised ten Kubelab and nine Pi5 plans and reviews without confirmation. The Pi5 cluster no longer advertised the same API set. Each of its nine archives, values and repeated renders matched the approved bytes before the lab operator signature was refreshed for the new inventory. No additional permissions were granted. Plex remains pending and Pi5 lacks the Flux HelmRelease API. The host rollout performed no application installations or upgrades.

## 1.5 RC67 Longhorn operations

[Release evidence and rollback](validation.md#15-rc67-longhorn-operations) · [Operator guide](longhorn.md)

Isolated ARM64 recovery checks during development used Longhorn 1.12.1. A Raspberry Pi 5 with NVMe storage and K3s 1.37.3 recovered the original marker through a snapshot clone after the source changed. Disposable K3s 1.34.13 storage passed NFS backup restore, standby activation after fencing, snapshot revert and configuration-only system restore. After remounting all three claims, each marker matched the original SHA-256. An attached-volume restore review returned HTTP 409. The journal reported all 14 operations after restarts in the disposable cluster and all five operations on the Pi.

The live Kubelab rollout retained the activity volume, all 84 claim identities and phases, three running VM instances, 40 Longhorn pods and five job schedules. All 142 Deployments and StatefulSets met their replica targets. Of 78 Longhorn volumes, 54 were healthy and attached and 24 were detached with unknown robustness. These counts and identities were unchanged after rollout.

The protected ingress denied anonymous access. Fourteen authenticated desktop and phone checks covered 11 distinct views without page errors or horizontal overflow. All 21 Longhorn collections were available with 116 manager definitions and five Helm-owned defaults. The server exposed 38 collection actions across the volume, protection and maintenance families. A create preview returned a review without creating a task. A delete preview returned HTTP 403. The destructive switch remains off. Operations such as expansion and scheduling changes still have real consequences.

Live validation stopped before confirming any storage operation. Git submission and reconciliation for user-initiated storage edits used test transports and local replay. The Flux deployment itself exercised the real GitOps path. Multi-node failure, faulted-replica salvage, encrypted and v2 recovery remain unqualified.

## 1.5 RC66 Signed Marketplace discovery

17 December 2026 · [Host 4f5f957](https://github.com/zoom-jaredallen/cluster-desk/commit/4f5f957e188b791a16862184ba2a212d3a6aa38d) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49999643469) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50000263198) · [Kubelab 09e1aedd](https://github.com/zoom-jaredallen/kubelab/commit/09e1aedd5c75e994977b87a4110b8ae1c77c982b)

**Lab testing only.** Both labs expose 11 signed listings. Nine K3s app configurations reached installation review in each lab. Kubelab also reviewed Seerr through Flux. Pi5 lacks Flux. Plex remains blocked for account claim and playback. The 19 existing configurations are approved until revoked. No new applications were installed by this check.

RC66 requires an RFC 3339 timestamp, so the lab uses `9999-12-31T23:59:59Z` for these standing approvals. Each installation still requires a fresh five-minute review. Changes to the package digest, namespace identity, volumes, approved settings or controller evidence can invalidate an approval. To revoke an approval, remove the corresponding grant and qualification files from the mounted policy and roll out the updated mount. New versions require separate review.

The server verified each mounted file and eligible plan against its lab scope. Chromium exercised the 19 setup paths using captured lab responses with confirmation disabled. Kubelab also passed authenticated ingress checks, the AI filter, all 11 icons and links, and ten guided installation reviews in a live browser. Pi5 served 17 matching frontend assets and denied unauthenticated catalog access. Its ingress certificate was not trusted on the test machine. The Pi5 route checks used the verified mounts and scoped service account without a signed-in browser session.

A local regression check initially read a stale volume option while its replacement was still loading. The [test-only follow-up](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50000980629) waits for the new UID and verifies the old UID is absent. All 272 browser tests and the separate certificate platform test passed. The illustrated home layout was checked at 390, 1440 and 2880 pixels in both themes.

## 1.5 RC65 Guided Marketplace testing

17 December 2026 · [Host 1585fe5](https://github.com/zoom-jaredallen/cluster-desk/commit/1585fe55ebd8c8b459e5116b488b4ece23ac65ef) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49972981782) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49974201428) · [Catalog abb7607](https://github.com/zoom-jaredallen/cluster-desk-apps/commit/abb7607f3d191456d9fd52c245a862f1fa0e7e55) · [Catalog checks](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/49973510706)

**Ready for host testing.** Guided setup, optional Helm values YAML and a read-only manifest preview ship behind the existing catalog and installation checks. Discover keeps its illustrated home. This tag supplies a test image and workflow artifacts only. See [validation and recovery](validation.md#15-rc65-guided-marketplace-testing).

**Application delivery remains gated.** Of 20 screened projects, 11 have reproducible packages and nine remain in review. None has complete signed lifecycle evidence. Twenty-seven catalog tests passed. Offline checks covered 30 image indexes and 60 native child manifests and configurations. Eight blocked components rendered twice. Two have external schema dependencies. Operators and Homarr do not count toward the target. Plex account claim and playback remain deferred.

Earlier isolated trials used temporary trust and scoped reference checks for Secrets, ConfigMaps, service accounts and volumes. EMQX, Valkey, RustFS and suspended Renovate ran through K3s on both architectures. Seerr used direct Flux. Separate Valkey, RustFS and Gitea trials checked data after cold copies. Those checks do not establish a production upgrade path. The preference API accepts only selected non-sensitive settings for an exact package. Credentials, namespaces and storage bindings stay outside reusable preferences.

| Project | Native or offline evidence | Still open |
| --- | --- | --- |
| authentik | The server initially came up without a base URL on AMD64 and failed after replacement. A loopback base URL restored access. With that correction both architectures passed an authenticated administrator API call and invalid-token denial after Pod replacement, with a worker and bundled PostgreSQL. | Test an actual relying application, account recovery and backup restore with a verified URL. |
| SeaweedFS | Both architectures returned the same checksum after replacing all three Pods and retaining the same claims. | Independent backup restore, topology and controller ownership. |
| Zigbee2MQTT | The network profile removes privileged mode and added capabilities. The original render failed the stricter host-access check. | Dedicated identity, migration, coordinator and sensor pairing. |
| Gitea | Earlier SQLite trials recovered the private repository on both architectures. | Generated configuration, TLS and SSH isolation. |
| Beszel and Netdata | Reviewed Hub, agent and node access separately. | Pairing and revocation for Beszel, host privileges for Netdata. |
| Immich, Authelia and Nextcloud AIO | Offline checks identified external schemas for the first two projects and six mutable images plus an external Service for Nextcloud AIO. | Resolve these upstream findings before deployment. |

The trials used isolated test namespaces and disposable data. At the final fixture check all 75 recorded namespace identities were absent, with no remaining associated volumes or installer bindings. All monitored controllers met their ready counts. No production application was enabled.

## 1.5 RC64 Host nodes, Rollouts and Resource history

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49705918089) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49705951271) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.64)

Verified `28cad46cfdd8ec5765644a55f7ffa165c11bb223` on ARM64 and AMD64. The development suite passed, including Go race tests, 31 web unit tests, 266 Chromium browser tests and the certificate platform test. All 11 focused cases passed in each of WebKit and Firefox after the security group test checked the ICMP option’s native disabled state. Independent verification covered the workflow report and eight release files. Developer kit checks passed on Apple silicon and a Raspberry Pi 5.

Hosts show measured usage alongside totals. Tests distinguish zero from missing readings and preserve ratios above 100% when system usage exceeds allocatable resources. Rollouts show readiness against the desired replica count and link reported problem pods to diagnostics. Resource history compares multiple readings at one selected time while preserving gaps.

At 390 × 844 CSS pixels, the first node plot moved from 553 to 362 pixels below the viewport top. The first cluster plot moved from 480 to 363 pixels. These measurements compare RC63 with the RC64 preview.

Flux reconciled Kubelab commit `8f5b114017d1275b63771430cdf7248ecacd0e86` at Helm revision 146. Revision 145 briefly paired the RC63 chart with the RC64 image while Flux fetched the new chart. Use revision 144 for a matched RC63 pair. The Raspberry Pi 5 reached revision 31. Both deployments used the verified image with zero restarts. Kubelab retained the activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only checks covered host and rollout inventories and details plus node and cluster history at 12 widths from 320 to 5,120 CSS pixels in both themes. The preview also passed at 2× density. Keyboard focus and an emulated touch hold showed the history refresh tooltip. Keyboard navigation moved between samples. The six JavaScript and CSS files for the app shell, Rollouts and Resource history matched across both labs. Rollback, failure and sparse history scenarios used fixtures. Checks on the Pi covered the deployment, storage, health, authentication boundary and static assets. The signed-in browser checks used Kubelab.

For rollback, restore the paired RC63 source and image pins from Kubelab `296cc499b26f59280bf7a3eaf37e2b3a5b9bbe3b` (Helm revision 144) and the Pi chart and values at revision 30. Verify volume identity and readiness after reconciliation.

## 1.5 RC63 DNS, Ingress and Service details

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49657909098) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49658040938) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.63)

Verified `0c793490a9e33756db5963420c2cc05f830281fd` on ARM64 and AMD64. A Go proxy stream error interrupted the first AMD64 tag build. The retry used the same tag and source. The development suite passed, including Go race tests, 31 web unit tests, 265 Chromium browser tests and the certificate platform test. All 11 focused cases passed in each of WebKit and Firefox after the TLS test checked the individual option’s native disabled state. Independent verification covered the workflow report and eight release files. Developer kit checks passed on Apple silicon and a Raspberry Pi 5.

DNS pairs the requested values with a resolver check and keeps provider publication separate. Ingress rules link hosts and paths to their Services, with a separate section for configured TLS bindings. Service details put addresses and ports together. Tab navigation supports the arrow keys, Home and End. Tests cover unknown endpoint readiness and clipboard denial.

On the same resources at 390 × 844 CSS pixels, the resolver action moved from 977 to 522 pixels below the viewport top, the Ingress backend link from 362 to 300 and the address copy target grew from 28 to 44 pixels high. These measurements compare RC62 with the RC63 preview.

Flux reconciled Kubelab commit `296cc499b26f59280bf7a3eaf37e2b3a5b9bbe3b` at Helm revision 144. Revision 143 briefly paired the new image with the RC62 chart during source reconciliation. Revision 144 matched both RC63 pins. The Raspberry Pi 5 reached revision 30. Both deployments used the verified image with zero restarts. Kubelab retained the activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only checks covered DNS, Ingresses with and without TLS, a ClusterIP Service and an external LoadBalancer across 12 widths from 320 to 5,120 CSS pixels in both themes. The preview also passed at 2× density. Keyboard focus and emulated touch holds exposed the resolver and copy tooltips without activation. Changes and resolver checks used fixtures. No live DNS publication, Service withdrawal or authenticated Pi UI session was exercised.

For rollback, restore the paired RC62 source and image pins from Kubelab `a1868a132d226967127ec015d95fb7a0ba9058f7` (Helm revision 142) and the Pi chart and values at revision 29. Verify volume identity and readiness after reconciliation.

## 1.5 RC62 Workloads, storage and certificate details

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49646837120) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49646957695) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.62)

Verified `543cd44cc80817ab36fd751af5c30dd972106926` on ARM64 and AMD64. The development suite passed, including the Go race tests, 31 web unit tests, 265 Chromium browser tests and the certificate platform test. Eleven focused browser cases passed on each of WebKit and Firefox. Independent provenance checks matched the workflow report and all eight prerelease assets. Developer kit checks passed on Apple silicon and the Raspberry Pi 5.

Pod logs now sit alongside diagnostics. Complete storage reads with at most one consumer or attachment show the result directly. The new partial-read test verifies the incomplete result warning, an attachment being removed and suppression of claim deletion. Certificates distinguish issuance from delivery and keep the inspection command beside the evidence.

At 390 × 844, the top of View logs moved from 1,251 to 575 CSS pixels and Inspect public certificate moved from 849 to 566. On the same claim, the main content height fell from 1,657 to 1,136 pixels. Consumer details still require scrolling at this size. These measurements compare RC61 and the RC62 preview against the same Kubelab resources.

Flux reconciled Kubelab commit `a1868a132d226967127ec015d95fb7a0ba9058f7` at Helm revision 142. Revision 141 briefly used the RC61 chart with the RC62 image while Flux reconciled the chart source. Revision 142 matched both RC62 pins. The Raspberry Pi 5 reached revision 29. Both deployments used the verified image with zero restarts. Kubelab retained the activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only checks covered the three detail routes in both themes from 320 through 5,120 CSS pixels. Additional checks covered a Deployment, PersistentVolume and StorageClass. The preview also passed at 2× density and touch holds exposed six tooltips without activation. The live smoke run included Workloads and Rollouts paging and the VM overview. Mutations, log streaming and certificate inspection used fixtures. No live terminal session, certificate renewal or authenticated Pi browser session was exercised.

Revision 140 was the last complete RC61 pair on Kubelab. For rollback, restore the paired RC61 Git and image pins from Kubelab `7426bcabeef54d42a3e758c270c21b4e99946c1b` and the Pi chart and values at revision 28. Verify retained volumes and readiness after reconciliation.

## 1.5 RC61 Keyboard tooltips and mobile inventories

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49520728828) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49520775430) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.61)

Verified `ffb3109ae6f20f739e7b449aa1aee399d8e99994` on ARM64 and AMD64. The Go suite, 31 frontend unit tests, 264 browser tests and the separate certificate platform test passed. Independent verification matched the CI report and all eight hosted asset hashes. Standalone developer kits passed on Apple silicon and the Pi 5.

The labs went directly from RC58 to RC61. Five narrow WebKit checks found 2–6 px of excess scroll width in RC59. The hidden native theme picker was extending the page beyond the icon. The theme picker now keeps its native menu within the icon target. RC60 still dismissed keyboard hints when Tab scrolled an action into view. RC61 repositions the hint while its focused control stays visible. All 15 focused tests passed on each of WebKit and Firefox. Rollout refresh now exposes its sample time through the tooltip and a live region.

On a 320 × 640 phone, inline filters pushed the claims pager 167 px below the top of Recent tasks and the snapshot pager 80 px below it. Moving filters and ordering into a drawer kept both pagers visible. The certificate filter grew from 22 to 44 px wide. The new browser regression checks paging and filter retention when crossing the phone breakpoint. Fixed page sizes and wrapped rows can still scroll inside results.

Kubelab reconciled GitOps commit `7426bcabee` through Flux at Helm revision 140. The Pi 5 upgraded to revision 28. Both labs ran the verified image with zero restarts. Kubelab retained its activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only operator checks covered Apps, Marketplace, Workloads, Rollouts, DNS, Disks, Volumes and claims, Volume snapshots, Certificates, Virtual machines and Dashboard. All 38 layout checks passed. The VM overview rendered from 320 to 5120 px. Next and Previous worked on Workloads and Rollouts. At 320 × 640 the claims, snapshots and certificate pagers each cleared Recent tasks by 21 px.

Keyboard focus and Escape worked for 96 toolbar controls across desktop and phone layouts. Tabbing to Open Certificates in Marketplace scrolled the action into view and kept its tooltip visible. The launcher was empty, so app launches used fixtures. Live VM mutations were excluded. Pi checks covered health, readiness, setup and anonymous access. No signed-in Pi browser session was tested.

For rollback restore the paired RC58 pins from Kubelab `c622276bd5` and the Pi chart and values at revision 27. No additional grants or storage migrations are required.

## 1.5 RC58 Contextual VM controls and icon toolbars

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49516082620) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49516227543) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.58)

Verified `f1ca4d9ae6fcf9b77d5d950cd390a7769ad3f0ff` on ARM64 and AMD64. The Go suite, 31 frontend unit tests, 263 browser tests and the separate certificate platform test passed. Independent verification matched the CI report and all eight hosted asset hashes. Standalone developer kits passed on Apple silicon and the Pi 5.

The guest toolbar now follows the observed VM state. Browser fixtures covered keyboard and touch tooltips, permission boundaries, uploads and confirmation flows. The first pass exposed a focus change that interrupted mobile uploads. The shared tooltip no longer shifts buttons on focus. Short phones still required page scrolling for some storage inventories.

Kubelab reconciled GitOps commit `c622276bd5` through Flux at Helm revision 138. The Pi 5 upgraded to revision 27. Both labs ran the verified image with zero restarts. Kubelab retained its activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only operator checks covered Apps, Marketplace, Workloads, Rollouts, DNS, Disks, Volumes and claims, Volume snapshots, Certificates, Virtual machines and Dashboard. The VM overview rendered from 320 to 5120 px. Next and Previous worked on Workloads and Rollouts. Live VM mutations were excluded. Pi checks covered health, readiness, setup and anonymous access. No signed-in Pi browser session was tested.

For rollback restore the paired RC57 pins from Kubelab `729ea06db2` and the Pi chart and values at revision 26. No additional grants or storage migrations are required.

## 1.5 RC57 Inventory and navigation

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49504353785) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49504357987) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.57)

Verified `0897bcaae8d4c7496cbd6781110e1e216780ebf9` on ARM64 and AMD64. RC56 cleared the page number in the address after a namespace change but kept showing the previous page. RC57 resets the results and preserves filters. Both labs upgraded directly from RC55.

The Go suite, 31 web unit tests, 259 browser tests and the separate certificate platform browser test passed. With 152 sample rollouts at 1440 × 800, the pager moved from y=2200 to y=671. At 390 × 844 it moved from y=9738 to y=625. At 320 × 640 one card fits. Fixed row counts, grouping and wrapped rows can require scrolling inside the table.

Independent release verification matched CI. All eight hosted asset hashes matched the manifest. The standalone developer kits passed on Apple silicon and the Pi 5.

Kubelab reconciled GitOps commit `729ea06db2` through Flux at Helm revision 136. The Pi 5 upgraded in place to Helm revision 26. Both deployments used the verified image and reported zero restarts. The Kubelab activity volume, sampled access checks, VM instance identities, cert-manager pods and scheduled verification settings matched the pre-upgrade snapshot.

Kubelab returned 401 for anonymous launcher access. The operator opened Apps, Marketplace, Rollouts, Workloads, DNS, Virtual machines and Dashboard. On the live Rollouts and Workloads pages, Next and Previous worked at 1440 × 800. Both pagers fit above Recent tasks without page scrolling at 320 × 640, 390 × 844, 1440 × 800 and 5120 × 2880. Pi checks covered health, readiness, setup and anonymous access. No authenticated Pi browser session was tested.

To recover, restore both RC55 pins from Kubelab `45626e97` and the Pi chart and values at revision 25. There are no new grants or storage migrations.

## 1.5 RC55 Apps and Marketplace

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49499111471) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49499115932) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.55)

Verified commit `850ba5e94ee549b0b72358b3b904c95ab74ff6f8` on ARM64 and AMD64. The independent provenance report matched CI and all eight hosted assets matched the verified hashes. The standalone kits passed on Apple silicon with OpenSSL 3 and on the Pi 5. The Mac preview recovered from invalid sample data and stayed offline at desktop and phone widths.

Kubelab GitOps commit `45626e97` reconciled through Flux at Helm revision 134. The Pi 5 upgraded in place to Helm revision 25. Both pods reported the verified image and zero restarts. The retained volumes, sampled Kubelab permissions, VM instances, certificate controller pods and scheduled verification configuration matched the pre-upgrade checks.

Kubelab rejected unauthenticated launcher access. The operator opened Apps, Marketplace, Rollouts, Workloads, DNS, Virtual machines and Dashboard. The launcher returned an empty inventory. Opening supported web links and handling duplicate app names were exercised with browser fixtures. Pi checks covered health, readiness, setup state and unauthenticated access. No signed-in Pi browser check was performed.

For rollback restore the paired RC54 pins from Kubelab `d3251072` and the previous Pi chart and values at revision 24. The shared table, scope and task tray refinements are outside this release.

## 1.5 RC54 Discover, verify and roll back signed Marketplace updates

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49472084674) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49473156985) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.54)

Verified commit `1f0d32f3ec8e2443c71a133a12d437b8032f3420`. Both native images and developer kits passed. All eight hosted release hashes matched.

Local development checks passed, including 253 browser tests. Pi Helm revision 24 passed health and authentication checks. Kubelab GitOps commit `d3251072` deployed Helm revision 132. The live infrastructure inventory and Marketplace viewer passed. The sampled workload, volume and RBAC baseline was unchanged.

Verified all four signed files for [build 4](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.54.4) and [build 5](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.54.5). These builds have different release identifiers and identical feature code. An isolated K3s pod on the Pi used the deployed image and publisher key. It installed the first Longhorn file, discovered the second online, applied it, rejected tampered and stale writes, rolled back to the previous signed version and restored the bundle. The temporary namespace was removed. In the existing Kubelab console Chromium verified both rendered workspace assets, online review, application, signed rollback and bundled recovery without changing the application container or restarting it. The Longhorn controller and storage stayed with their existing owner.

To roll back, restore the RC53 chart and image pins together. Controller ownership remains unchanged.

## 1.5 RC53 Automate signed Marketplace workspace releases

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49447146505) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49448271076) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.53)

Verified commit `7e753238a12bdaa6c983ed5f791151f1314f44f6`. Both native images and developer kits passed. All eight hosted release hashes matched.

Local development checks passed, including 252 browser tests. Pi Helm revision 23 passed health and authentication checks. Kubelab GitOps commit `be8714bc` deployed Helm revision 130. The live infrastructure inventory and Marketplace viewer passed. The sampled workload, volume and RBAC baseline was unchanged.

GitHub Actions published [workspace build 2](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.53.2) and [build 3](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.53.3) from the same commit. All eight downloaded packages matched the pinned Ed25519 public key, version and source. The releases differ in build identification, with the same feature code. The Pi installation received the publisher pin. A disposable K3s pod on the Pi used that image and key to upgrade Longhorn through both versions, reject tampering and stale writes and restore the bundle. Its namespace was removed. Kubelab ran the upgrade through Marketplace on the existing installation. Chromium rendered both signed scripts and the restored bundled workspace. The container identity and restart count stayed unchanged during the independent updates. No controller was adopted or upgraded.

To roll back, restore the RC52 chart and image pins together. Controller ownership remains unchanged.

## 1.5 RC52 Manage signed workspace updates independently

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49439821888) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49440906319) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.52)

Verified commit `d4bed55303eb49f919eacd9181253ba31d26ce7a`. Both native images and developer kits passed. All eight hosted release hashes matched.

Local development checks passed, including 252 browser tests. Pi Helm revision 22 passed health and authentication checks. Kubelab GitOps commit `fe902f5c` deployed Helm revision 128. The live infrastructure inventory and Marketplace viewer passed. The sampled workload, volume and RBAC baseline was unchanged.

A local Chromium run loaded two separately signed Longhorn builds and exercised disable, enable, remove, reinstall and bundled recovery. The isolated Pi ARM64 binary retained the update across restarts and rejected asset reads after signer revocation. The live Kubelab workspace list and cancelled change review were checked without modifying any controllers. No lab trusts the disposable signer. To accept independent updates configure a trusted publisher as described in the Marketplace guide. Restore bundled versions before downgrading to RC51. Portable backups exclude executable updates.

To roll back, restore the RC51 chart and image pins together. Controller ownership remains unchanged.

## 1.5 RC51 Reduce initial downloads and idle VM task polling

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49420201516) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49421417850) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.51)

Verified commit `0fe94710507e1bbedbd8f07ce25423c83322f8ff`. Both native images and developer kits passed. All eight hosted release hashes matched.

Local development checks passed, including 251 browser tests. Pi Helm revision 21 passed health and authentication checks. Kubelab GitOps commit `56e0f09d` deployed Helm revision 126. The live infrastructure inventory and Marketplace viewer passed. The sampled workload, volume and RBAC baseline was unchanged.

The four independently rebuilt workspace manifests matched the image build inputs. The fixture loaded zero workspace assets on the dashboard. A simulated 32-second clock advance produced no extra idle VM task read away from the VM page. Returning to VM inventory resumed checks. See the performance record for the scope of the browser measurements. Restore matching host and package versions together.

To roll back, restore the RC50 chart and image pins together. Controller ownership remains unchanged.

## 1.5 RC50 Package KubeVirt and CDI workspaces and review mixed-architecture placement

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49414163889) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49415382045) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.50)

Verified commit `18ace89b002b50affa48804b7607b8c06caf4632`. Both native images and developer kits passed. All eight hosted release hashes matched.

Local development checks passed, including 250 browser tests. Pi Helm revision 20 passed health and authentication checks. Kubelab GitOps commit `42648a01` deployed Helm revision 124. The live infrastructure inventory and Marketplace viewer passed. The sampled workload, volume and RBAC baseline was unchanged.

Two disposable network-isolated CirrOS guests booted on native AMD64 and ARM64 hosts in Kubelab. Guest serial console markers confirmed x86_64 and aarch64. The ARM guest used dedicated CPU placement. Both test guests were removed. This verified the existing hypervisors independently of the packaging change. No controller replacement or end-to-end fresh KubeVirt installation was performed.

To roll back, restore the RC49 chart and image pins together. Controller ownership remains unchanged.

## 1.5 RC49 Review Longhorn storage lifecycle and deliver its workspace independently

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49407508375) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49408711601) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.49)

Verified commit `7ca93631ed3e0e0b544c4eef486d71a1f4a4587f`. Both native images and developer kits passed. All eight hosted release hashes matched.

Local development checks passed, including 249 browser tests. Pi Helm revision 19 passed health and authentication checks. Kubelab GitOps commit `40c031c4` deployed Helm revision 122. The live infrastructure inventory and Marketplace viewer passed. The sampled workload, volume and RBAC baseline was unchanged.

The isolated Pi installation exercised Helm install 1.12.0, patch upgrade to 1.12.1 and removal. Two initial manager restarts while the webhook became available resolved without intervention. A 4 MiB test file on a 256 MiB claim retained its SHA-256 after the upgrade and after detach and read-only remount. The original PV inventory was preserved. Kubelab ran read-only lifecycle checks. No production-volume migration, HA failover, engine upgrade or downgrade was tested. Controller changes remain reviewed operator handoffs.

To roll back, restore the RC48 chart and image pins together. Controller ownership remains unchanged.

## 1.5 RC48 Package cert-manager administration separately from the shell

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49400628516) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49401743656) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.48)

Verified commit `505ac136f0cd3365f11500e92cdf879c9edb641d`. Both native images and developer kits passed. All eight hosted release hashes matched.

Local development checks passed, including 248 browser tests. Pi Helm revision 18 passed health and authentication checks. Kubelab GitOps commit `104ba32f` deployed Helm revision 120. The live infrastructure inventory and Marketplace viewer passed. The sampled workload, volume and RBAC baseline was unchanged.

The independently built cert-manager manifest matched the packaged copy. A modified script was blocked in a browser test. The controller was neither replaced nor adopted. The UI supports separate builds and host-pinned delivery, not arbitrary runtime upgrades.

To roll back, restore the RC47 chart and image pins together. Controller ownership remains unchanged.

## 1.5 RC47 Discover infrastructure controllers and dependencies in Marketplace

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49394908002) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49396148435) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.47)

Verified commit `59cb00da2bb52bbe16123cd9d320e4a179d6607c`. Both native images and developer kits passed. All eight hosted release hashes matched.

Local development checks passed, including 247 browser tests. Pi Helm revision 17 passed health and authentication checks. Kubelab GitOps commit `97ef0346` deployed Helm revision 118. The live infrastructure inventory and Marketplace viewer passed. The sampled workload, volume and RBAC baseline was unchanged.

Tested named deployment discovery across all five targets on Kubelab. The availability signal covers one deployment per target. Custom namespaces and alternate release names may need manual inspection.

To roll back, restore the RC46 chart and image pins together. Controller ownership remains unchanged.

## 1.5 RC46 Application recovery

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49274839736)
and [tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49275877472)
passed for `84033bc`. Local development verification passed 246 browser cases,
27 web unit tests, Go race tests and the framework, chart and SDK checks.
The API comparison against RC45.1 found no breaking changes. Both native
builds and developer kits passed. Hosted hashes matched [the release record](validation.md).

- The Pi 5 passed settings-only initialization, backup, discovery and restore using isolated worker Jobs and MinIO. Helm revision 16 passed health, readiness and anonymous access checks.
- Kubelab deployed revision 116 through Flux. The verification Job passed. The sampled VM, certificate controller, Activity volume and authorization baseline stayed unchanged. The live Marketplace viewer and recovery workspace passed browser checks, including recovery layouts at 320, 1440 and 5120 pixels.
- A disposable Pi-hole 1.0.0 release used a 1 GiB local-path filesystem claim. The UI created and removed a schedule. A manually triggered Job from its template completed. A separate on-demand backup restored into a fresh claim and a second private release reached Ready. A second namespace browsed the same HTTPS MinIO repository and restored the snapshot. The 4 MiB marker matched the source SHA-256 in both destinations. A local worker test also refused a nonempty restore directory. Temporary resources were removed.

The trial used synthetic data and temporary in-cluster storage. It did not exercise an independent off-site provider, a transfer between clusters, a natural scheduled interval, a database recovery guarantee or a large-volume stress test. No ongoing protection was enabled. For rollback stop schedules, wait for running Jobs, retain repositories and claims and restore the RC45.1 chart and digest together. See [application recovery](application-recovery.md).

## 1.5 RC45.1 Application publishing

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49257282347)
and [tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49258453651)
passed for `45fb82f`. Local verification passed 245 browser cases, 27 web
unit tests, certificate and developer suites, SDK and chart checks and Go
race checks. No breaking API changes were detected. Both native builds
and release verification passed.

RC45 at `69e2e96` passed CI but blocked first publication during live
qualification. The shared transport wraps Kubernetes errors. RC45.1
recognizes its HTTP 404 while keeping 403 and 500 unavailable. Regression
tests also check release replacement during admission, web port restrictions
and paginated Ingress references.

The Pi 5 passed kit, health and authentication boundary checks at Helm
revision 15. Kubelab applied GitOps revision `347b81d0` and Helm revision
114. The live UI issued a temporary certificate from a namespace-scoped
self-signed Issuer and published an isolated NGINX release via Traefik.
OpenSSL verified the exact certificate and hostname using the assigned
address and SNI. HTTPS returned the expected page and HTTP 200. The
macOS system curl and Python TLS clients rejected the self-signed leaf
with an empty issuer. This does not establish public or browser trust.

The workspace displayed the HTTPS link and prepared a CoreDNS Git
handoff. No DNS configuration was applied. Light and dark layouts fit
six widths from 320 to 5120 pixels. Removal was blocked until withdrawal.
The certificate remained ready after withdrawal. All test resources were
cleaned up. Viewer checks and scheduled verification passed. Sampled VM
identities, controller pods, activity storage and permissions were unchanged.

Public DNS, ACME, direct DNS writes, authenticated Pi publishing and
stateful application publishing were outside this live check. For recovery
restore the RC44 chart and image from GitOps revision `00944e28` or Pi
Helm revision 13. Review existing routes separately before downgrading.

## 1.5 RC44 Application workspace

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49246362032)
and [tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49247369292)
passed for `424835e`. Local verification passed 244 Chromium cases,
27 web unit tests, certificate and developer suites, Go race checks,
SDK and chart checks. The RC43 API comparison found no breaking changes.
Tests covered unrelated ReplicaSet ownership, private Services, malformed
addresses, resource readings, on-demand logs and degraded Pod state.

The Pi 5 passed developer kit, authentication boundary and health checks
at Helm revision 13. The mixed K3s lab applied GitOps revision `00944e28`
and Helm revision 110. The live workspace passed at six widths from 320
to 5120 pixels in light and dark themes. An isolated ARM64 NGINX Pod
served a test request. Its log entry, CPU and memory appeared in the
workspace. A stale UID returned HTTP 409. Metrics were initially missing
during startup and became available on a subsequent read.

Workspace controls changed chart 1.0.0 to 1.1.0 and restored 1.0.0.
Removal cleared the test release, Deployment, Service and Pod. Existing
viewer checks and the scheduled verification job passed. Sampled VM
identities, controller pods, activity
storage and selected permissions were unchanged.

External HTTP links used test fixtures. Authenticated Pi UI, stateful
workloads and AMD64 runtime were outside this live check. Restore the
RC43 chart commit and image together from GitOps revision `95eea2d2`
or Pi Helm revision 12 for recovery. Application charts are unchanged.

## 1.5 RC43 Helm applications

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49240641997)
and [tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49241513381)
passed for `8ae5ad6`. Local verification passed 243 Chromium cases,
27 web unit tests, certificate and developer suites, Go race checks,
SDK and chart checks. The RC42 API comparison found no breaking changes.
The review test rejected changing a private service to a load balancer
after preview. Release verification covered both native architectures.

On a dedicated ARM64 Pi 5, the K3s Helm controller ran all three 1.1.0
archives in a disposable namespace. NGINX returned 200. Pi-hole answered
a DNS query from another Pod. Pi-hole and Home Assistant returned web
redirects. Both claims remained bound after Helm removal. The test
namespace was removed. These were direct controller tests. The Pi
passed developer kit, health and authentication boundary checks at
Helm revision 12. Its authenticated application UI was not exercised.

The mixed K3s lab applied GitOps revision `95eea2d2` and Helm revision 108.
The live UI exercised the Flux installer in an isolated namespace.
NGINX ran on ARM64, served its welcome page, advanced from chart 1.0.0
to 1.1.0 and returned to 1.0.0. Removal cleared the release, Deployment,
Service and Pod. The application directory fit six widths from 320 to
5120 pixels. Existing viewer checks and the scheduled verification job passed.
Sampled VM identities,
controller pods, the activity claim and selected permissions were unchanged.
External load balancing, stateful UI upgrades, onboarding and native
AMD64 application runtime remain unqualified.

To recover, restore the RC42 chart and image together from GitOps
revision `ae355ac7`, retaining the application repository for dependent
releases. The Pi's prior Helm revision is 11. Reverting Cluster Desk
leaves installed applications and their data in place.

## 1.5 RC42 Marketplace discovery

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49218852212)
and [tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49219568509)
passed for `7565125`. Local verification passed 242 Chromium cases, 27
web unit tests, certificate and developer suites, Go race checks, SDK and
chart checks. The API comparison against RC41.1 found no breaking changes.

Live checks on a Flux-managed cluster exercised the directory, signed viewer
and controller details at seven widths from 320 to 5120 pixels in both themes.
All 42 states fit without horizontal page or dialog overflow. The separate
156-case responsive sweep passed. Search by ID, spaced title and publisher
found one viewer with two versions. Reload and Back preserved context.
Certificates opened directly. An external controller's installed version
remained unverified. Cancelling review returned to package details. Rollback
and removal previews preserved the viewer revision. The live run did not
install, remove or change a controller. Standalone operations, denied review
and same-name snapshot isolation used browser fixtures.

The Pi 5 passed developer kit, readiness and authentication boundary
checks. Both Flux reconciliations and the scheduled verification job
succeeded. Sampled VM identities, the activity claim, controller pods and
access checks matched the prior baseline. Touch was emulated. Physical
phones and sustained large-catalog performance remain unqualified.

## 1.5 RC41.1 responsive foundation

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49193364851)
and [tag verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49193987717)
passed for `e896ec6`. The local development suite passed 239 browser
cases, 27 web unit tests, certificate and developer checks, Go race tests
and chart validation. The API comparison found no breaking change.

The signed candidate ran on a Raspberry Pi 5 and a Flux-managed mixed
cluster. The Pi passed readiness and unauthenticated access checks. A
100-iteration two-row synthetic viewer projection measured 69.13 µs p95.
That measurement excludes browser rendering and Kubernetes requests.

Chromium checked VMs, Dashboard, Workloads, Disks, Marketplace and
Certificates at 12 CSS widths from 320 to 5120 and at 2560 with double
pixel density. Both colour schemes completed 156 checks in total with no
document overflow or uncaught page errors. The default VM inventory fit
at 1024. At 320 by 640 the first VM, workload, disk and certificate rows
started at 309, 316, 368 and 446 CSS pixels from the top. The tray began at 592.
These positions depend on data and visible warnings. The Marketplace
featured action precedes the controller list. Dashboard metrics precede
host rows. Touch and keyboard coverage used browser automation. Physical
phone safe areas, other browser engines and sustained Pi load remain
unqualified.

Both Flux reconciliations and scheduled verification succeeded. The
sampled VM identities, retained claim, certificate controller pods and
access checks matched the pre-upgrade baseline. Viewer navigation and
filtering left the extension revision unchanged.

## 1.5 RC41 administration workspaces

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49174796491)
and [tag verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49175357364)
passed for `f05c595`. A clean local development run passed 235 main
browser cases, 27 unit tests, the certificate and developer preview suites,
SDK checks, Go race tests and chart checks. Rebuilding only the UI can
remove the SSH WebAssembly assets. Use the complete web build before
browser testing and keep the served files unchanged during the run.

The Pi development installation upgraded to revision 9. Health, readiness,
anonymous access denial, PVC identity and Linux ARM64 starter checks passed.
Kubelab applied GitOps commit `1425b5b2` at Helm revision 102. Both Flux
reconciliations reached Ready. The pre-upgrade Activity claim, VM instance
identities and states, cert-manager pod identities and sampled permissions
matched after rollout. The scheduled verification job completed on the RC41 digest.

In Chromium at 1440 × 900 the three observed guest rows measured 55 px
each, including one with ten additional addresses. At 390 and 320 px the
first VM started at 309 px. The address drawer and mobile tools opened
successfully. The 1024 px dark layout kept document width within the
viewport. A table can still scroll inside the panel. These are observations
from one inventory, not guarantees for other column sets or assistive
technologies. Dashboard threshold and clipboard checks used fixtures.
Live checks covered the dashboard, workload list, guest navigation, viewer
reviews and seven matching paged and aggregate viewer identities.

## 1.5 RC40 viewer access and pagination

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49170715841)
and [tag verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49171361904)
passed for `75158e2`. Local verification included Go race checks, 233
browser tests, 27 web unit tests, certificate and preview checks, SDK tests,
chart validation and compatibility against RC39. Kubelab admitted a
synthetic Role and RoleBinding proposal in a server dry run only. No
grants were installed or removed. Upgrade and retirement remain separate
Git approvals. Unknown and unscoped checks do not produce access files.

The released macOS and Linux ARM64 tools regenerated all three viewer
reports byte for byte and rejected a changed signed index. The macOS
signing example required OpenSSL 3 after LibreSSL rejected Ed25519.
The repository snapshot example is separate from the three viewer starters.
See [Pi measurements](performance.md) for the synthetic reader workload.

The Pi development release reached revision 8 with the original bound
claim, healthy probes and anonymous catalog denial. Kubelab reconciled
GitOps revision `2248dae1` to Helm revision 100. The signed viewer returned
the same seven identities through paged and aggregate reads. The live
operator reviewed namespace-scoped rollback and removal, package details,
controller ownership, viewer search and navigation without changing the
viewer revision. Multi-batch and denied access cases used test fixtures.
The Activity claim, guest states, certificate controller pods and sampled
access checks matched the baseline.

## 1.5 RC39 Marketplace repositories

[Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49048653770)
and [tag verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49049193359)
cover commit `0f5a8d4`. The local development suite passed 231 browser
tests, the separate developer preview and certificate checks, 27 web unit
tests, three TypeScript SDK tests, Go race and framework checks. The focused
20-test Marketplace rerun included keyboard focus restoration and 390 px
layout. Comparing the API with RC38 identified no breaking changes.

On macOS ARM64, Go 1.26.4 reported 150 packages for
`go list -deps ./sdk/viewer` versus 549 in RC38, with no k8s.io client
packages remaining. This counts build dependencies, not runtime memory.
The packaged Go module pins the strict JSON decoder. Local tests exercised
a pinned Git commit and a SHA-256 OCI layout blob, changed bytes, rejected
kinds, minimum revisions, revoked keys and scoped viewer signing.

With a synthetic loopback kubeconfig and temporary trust policy, the running
server showed four bundled entries and three signed examples. After key
revocation and restart it reported the rejected snapshot and retained
the four bundled entries. No host trust was changed in the labs. These
checks did not exercise remote registry synchronization, application
installation or VM imports. The reference offers contain synthetic data.

The verified macOS ARM64 and Linux ARM64 downloads signed and verified
the reference index and rejected a one-byte change. The Pi ran all three
viewer starters and served the preview. The macOS browser exercised narrow
and desktop layouts, invalidation and recovery. Intel macOS was cross-built
only. The Pi ingress checks used SSH loopback with HTTPS certificate checking
disabled. Authenticated UI checks used Kubelab with normal TLS validation.

See the [Pi measurements](performance.md) and [administrator permission
review](registry.md#what-an-administrator-can-verify-before-approval).

## 1.5 RC38 viewer developer kit

On 13 December 2026, [main](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49044658939)
and [tag verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49045160051)
passed at `eece03d`. Local `make verify-development` covered 230 application
browser tests, the separate certificate and preview checks, 27 web unit
tests, three TypeScript SDK tests and Go race checks. API comparison found
no breaking changes. Both native Linux jobs tested starter projects and
the Go reader consumed a TypeScript declaration.

The downloaded Apple Silicon kit ran outside the checkout. Go SDK tests
used cached dependencies with the proxy disabled. Chromium exercised the
shared viewer table at desktop and phone widths, including invalid edits
and recovery without cluster requests. The Pi ran all three starter tests,
served the loopback preview and returned 404 for the raw fixture path.
See [projection timing and limits](performance.md). The Intel macOS build
was cross-compiled only. Neither macOS archive is Apple notarized.

Authenticated Kubelab browser checks verified the developer guide link
in Marketplace, opened the installed signed Flux viewer, searched, cleared
the search, filtered GitRepositories and opened a resource. Rollback and
removal reviews left the viewer revision unchanged. VM search, disks,
scope, favourites, workloads, nodes and settings reported no browser errors.
The Pi checks used verified SSH with local HTTP probes and loopback HTTPS
without certificate validation. They included the password gate and an
unauthenticated catalogue denial. Authenticated browser coverage used Kubelab.

## 1.5 RC37 Marketplace administration

On 13 December 2026 (Sydney), [main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49036254057)
and the [native controller workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49036279400)
passed at `49bcd1f`. Local `make verify-development` included 229 browser
checks, the certificate platform test, 27 web unit tests, Go race checks,
31 standalone tests and the framework checks. The API comparison with RC36
passed after separating optional maintenance eligibility from the legacy
constant field. The browser rerun included an explicit unconfigured Git
fixture. A worker regression test verifies a fresh bind after SIGTERM.

On disposable ARM64 K3s v1.34.13, Chromium and a local private worker
installed cert-manager v1.21.3, rolled back to v1.21.2 and upgraded to
v1.21.3. A self-signed certificate reached Ready. Removal review stayed
blocked while dependents existed. After fixture removal, the browser
removed the controller. All six CRDs, the issued Secret identity and three
ConfigMap-backed Helm history entries remained. The worker released its
socket on shutdown. The test cluster and its volumes were removed.

In the shared lab, Installed and Updates identified external cert-manager
ownership. Flux reported Ready. Rollback and removal previews left the
viewer revision unchanged. History fit at 390 px. Git mutation tests used
a simulated GitHub transport. The console deployment exercised real Flux
reconciliation independently. There was no live controller mutation in
either persistent environment. The Pi runs K3s 1.37, outside the curated
controller range. See the [release and recovery record](validation.md#15-rc37-marketplace-administration).

## 1.5 RC36 Marketplace lifecycle

On 13 December 2026 (Sydney), a disposable ARM64 K3s v1.34.13+k3s1
node ran the [Marketplace workflow](marketplace.md). Local Chromium used the
loopback console and private installer socket. The browser installed
cert-manager v1.21.3 and showed verified readiness. Helm 3.22.1 reapplied
the verified v1.21.2 recipe at revision 2 and v1.21.3 at revision 3. A
self-signed certificate reached Ready. The removal check refused live
dependents. After fixture removal, the administrator tool retained the issued
Secret, all six CRDs and Helm history. Run `ARCH=arm64 scripts/e2e/marketplace.sh`
for the standalone controller portion. The script exercises the CLI path.

A second disposable ARM64 K3s node used Flux CLI 2.9.4 with source,
Kustomize and Helm controllers. The local console returned two guarded
patches per review. Rendering and applying the overlays on the test cluster
reconciled revisions `1.21.3+e482675aec32`, `1.21.2+634dce9c13b5` and
`1.21.3+e482675aec32` in order. This exercised the live OCI and Helm
controllers. A Git push and GitRepository sync were outside this check.
Deleting the test HelmRelease retained all six CRDs. The disposable nodes
and their volumes were removed.

The [small-node benchmark](performance.md) covers a synthetic dependency
review. Ten native Linux AMD64 Go tests passed in a temporary, unprivileged
Kubelab pod with no service account token and deny-all networking. They
covered catalog tampering, ownership, dependency checks, GitOps plans,
viewer lifecycle and authorisation. The first run lacked the example public
key. The corrected fixture included the repository's signed examples.
Both temporary namespaces were removed. All three VM instances stayed
Running and the three cert-manager pods retained identity and readiness.

The [native Marketplace run](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49030070659)
passed on [AMD64](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49030070659/job/150811710297)
in 86 seconds and [ARM64](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49030070659/job/150811710426)
in 80 seconds at [commit 22e77c2](https://github.com/zoom-jaredallen/cluster-desk/commit/22e77c2b8b4b6087f16cfd0583c2ebc7d55d283d).
Both jobs verified standalone installation, rollback, upgrade, certificate
issuance, refusal to remove a controller with live dependents, and retention
of the issued Secret, six CRDs and Helm history after removal. This closes
the AMD64 gap left by local emulation. Browser installation and live Flux
reconciliation were exercised on ARM64 only. No release or Kubelab promotion
was part of these checks.

The subsequent [RC36 rollout and recovery record](validation.md#15-rc36-marketplace-lifecycle)
covers Helm revision 92 on ARM64. In the authenticated lab UI, cert-manager
remained externally managed. Removal was blocked. Certificates, requests,
issuers, cluster issuers and orders were present. No challenges were observed.
The signed flux-sources viewer stayed at 1.1.0 after previewing rollback to
1.0.0 and removal. History showed the reviews at 390 px without horizontal
overflow. These checks left the viewer revision and installed controllers unchanged.

## 1.5 RC34 administration, Marketplace and inventory performance

[RC34 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.34) · [Native builds and attestations](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48961227402) · [Navigation and upgrades](administration-navigation.md)

The managed Flux deployment passed read-only smoke checks. See [validation](validation.md) for the verified digests, storage migration, rollout observations and remaining hardware checks.

## 1.5 RC32 quickstart and first-run setup

[RC32 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.32) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48924130799)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/ea2d742ede4c71d85b6c73ca5011615bc1b4b400) adds the one-value [quickstart](helm.md#quickstart-on-one-node) and first-run account setup without a setup code. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48923650691) passed on both architectures.

See [qualification evidence](validation.md) for the Raspberry Pi 5 results and limits.

## 1.5 RC31 firmware and boot configuration

[RC31 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.31) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48245507170) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/8c4dd4b2bb245c62f06b71462c7e2ada6b94b14e)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/52f0fe9664d48a7602037ec649fd9158d5e411cd) adds [firmware and boot configuration](hardware.md), persistent EFI variables, storage compatibility checks and hardware reporting. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48244847253) passed on both architectures.

See [qualification evidence](validation.md) for browser, native guest and rollout evidence.

## 1.5 RC30 virtual networks

[RC30 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.30) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48196721651) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/555d73243380e52e092e4d044cd41b1e92bd55f9)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/4910fe7ad4c911c7084732a20e87aab618ea7f48) adds [virtual network management](networks.md), LAN-only and mixed guest networking, and optional first-boot DHCPv4. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48196038185) passed on both architectures.

See [qualification evidence](validation.md) for browser, guest networking and rollout evidence.

## 1.5 RC29 virtual machine creation

[RC29 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.29) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48184853320) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/839b9b98bd8dcc835dcb7e9be617d1cee6b3d2b4)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/d12fbaff65415f4671ed1a1f69c4dac74d396bab) adds the [Create VM form](templates.md) and [disk shortcut](disk-management.md). It checks writable disk references and known volume topology, then opens the new stopped guest by UID. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48184070921) passed on both architectures.

See [qualification evidence](validation.md) for browser, storage and rollout evidence.

## 1.5 RC28 local image uploads

[RC28 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.28) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48167854682) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/4ff80a9bdfd48e234c7b7b094292ae5521cb6ac5)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/fadfcb1845f6ddaa2fee4be4c9b0dd1abdfb44e7) checks effective CDI upload defaults before creating a target, explains invalid claims and keeps the selected file through delayed node placement. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48166942991) passed on both architectures.

See [qualification evidence](validation.md) for upload and rollout evidence.

## 1.5 RC27 local disk placement

[RC27 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.27) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48034936596) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/158d15f3b35dc5fed6c2e3cf650f9cafd0ef9c59)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/d0209519b1de7353922ad0db64a86801c6743a05) opens local disk placement directly, checks the entered node, keeps explicit toleration consent and combines duplicate guidance. Capacity uses binary units. Disk actions refresh on phase changes and remain stable during progress updates. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48034261148) passed on both architectures.

See [qualification evidence](validation.md) for storage, token and rollout boundaries.

## 1.5 RC26 Flux ownership and direct administration

[RC26 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.26) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48031892483) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/8d12586d1a412a3d25f93567b93ae31a75af4b4b)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/ccd573da1fc8ba76c47da5b61837156da93adac9) shows disk actions on open and administration directly in VM Settings. It adds Flux ownership markers, reviewed GitHub commits and optional [sealed credentials](git-integration.md). New local uploads request filesystem storage with a single writer by default. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48031144090) covered both architectures and the API compatibility check.

See [qualification evidence](validation.md) for storage, token and rollout boundaries.

## 1.5 RC25 VM controls and deletion review

[RC25 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.25) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48019886754) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/5a4a87e9eb4fb357d2cc82999819e98e630d66e0)

The [VM toolbar](vm-workspace.md) shares actions across the inventory, inspector and guest workspace. Deletion requires one visible target and a fresh [storage review](vm-administration.md#delete-with-a-storage-review). Persistent disks stay by default. Read the [qualification results](validation.md) for browser coverage, Kubelab disk checks and rollback limits.

## 1.5 RC24 disk controls and namespace selection

[RC24 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.24) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47737556200) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/8569097c6f9e26d49b591512e889b3c8b3a89e69)

The disk drawer keeps one storage control across inventory refreshes. Namespace selection supports browsing from a prefilled value, keyboard search and touch. Forms tied to the current scope explain how to change it. See the [qualification results](validation.md) for coverage and rollback.

## 1.5 RC23 mobile DNS review

[RC23 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.23) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47633778334) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/ba98974fe308f7b13be14b9eee4e60961a6d859b)

See the [qualification results](validation.md) for release hashes, mobile regression coverage and rollback.

## 1.5 RC22 DNS management

[RC22 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.22) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47631812768) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/2078e278267833af736fd0ea49cc0f53d01fd903)

See the [DNS setup guide](dns.md) and [qualification results](validation.md) for pod resolution, ExternalDNS ownership, scoped access and rollback.

## 1.5 RC21 remote backups

[RC21 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.21) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47616890140) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/681f40bd5732e63a12e90e7ad63f761bbdad766d)

See the [release evidence](validation.md) for the signed artifacts, isolated MinIO recovery test and Kubelab rollout.

The [S3 setup and recovery guide](s3-backups.md) covers credentials, retention, restore checks and disabling the integration. Remote storage is opt-in.

- The development suite passed, including 22 web unit tests, 152 browser tests and the certificate platform check. Focused checks covered the final mobile layout and damaged-file handling. Go race tests, vet, chart and generated contract checks passed.
- A disposable TLS MinIO server built from upstream revision `9e49d5e7a648` accepted a scheduled upload. A simulated outage left the local copy available. Restarting with storage available uploaded the missed file. A fresh database discovered the bucket and completed a reviewed restore with its own safety copy. Desktop and 390-pixel browser checks exercised remote inventory, policy editing, verification and download.
- Tests advanced the clock to exercise periodic verification and retention. Focused Linux tests passed with a 256 MiB container limit on native ARM64 and emulated AMD64. Release CI passed on native AMD64 and ARM64. Amazon S3, large-archive memory behaviour and a live Kubelab destination remain unqualified.

## 1.5 RC20 application storage

[RC20 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.20) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47594974745) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/ccdb4449efa46a8abeb8529755642d782bd6bd5c)

See the [storage and recovery guide](application-storage.md) and [qualification record](validation.md) for migration, restart and archive evidence, platform coverage and downgrade limits.

## 1.5 RC19 VM administration

[RC19 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.19) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47572499628) · [Flux promotion](https://github.com/zoom-jaredallen/kubelab/commit/f61f80e94cba2363adbec5cc8e5a81f3d9441d91)

See [VM administration](vm-workspace.md) and the [live qualification record](validation.md) for tested workflows, limits and recovery.

## 1.5 RC18 certificate workspace

[RC18 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.18) · [Signed builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47564900752) · [Flux promotion](https://github.com/zoom-jaredallen/kubelab/commit/caaa5f53fb98da3699f3769cb5bd483538ec23ec)

See the [workspace qualification](certificate-workspace-qualification.md) and [live rollout record](validation.md) for the tested workflows, verified artifacts, limits and recovery steps.

## 1.5 RC17 certificate administration

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.17) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47506861985) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/b078b5c4e8932ed8e4540cda12831ad319136fb1)

See [certificate qualification](certificate-qualification.md) for mixed-host tests and [the rollout record](validation.md) for the deployed settings. Private exports remain disabled. The shared administrator can already manage workloads and read Secrets. Do not rely on the download policy to isolate keys from that administrator.

## 1.5 RC16 extensions and automation

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.16) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47497888632) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/4a307c719023664448620f3df8ca58de4a7c1d28)

Kubelab ran Helm revision 56 from `33f227cdc4c94ef4c61bd1acf353cea818ec98b2` with the signed Flux sources 1.1.0 viewer. Both native architectures exercised install, upgrade, rollback and removal in isolated namespaces. Source identities, specs and independent ConfigMap checksums survived. Read the [qualification evidence, constraints and recovery coordinates](validation.md) and [viewer migration guide](modules.md) before upgrading deployments with external packages.

## 1.5 RC15 advanced virtualization

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.15) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47493283293) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/24c19b0d099c20b1f63188f44ad7e6d9b27ec3bd)

Kubelab ran Helm revision 53 from reviewed commit `8b7b82e3d9f45385c57714407a5e251c7e636f60`. See the [release record](validation.md) for artifact hashes, the API method security update and downgrade precautions. The [repeatable guest checks](development/advanced-virtualization.md) distinguish transport, guest continuity and disk integrity.

- **Pool placement.** K3s ran KubeVirt 1.9.1 across six ARM64 nodes and one AMD64 host. Two ARM64 members landed on separate CPU Manager hosts. Both AMD64 members shared the only matching host. Opposite-architecture readers reached both distinct guest boot IDs through TCP and UDP ClusterIP services. Separate application-created pools on each architecture paused, resumed and scaled from zero to two. Placement matched the observed VM and instance UIDs, readiness and host names. Stale pool reads failed closed. A Kubernetes Ready condition alone cannot establish guest login readiness.
- **Migration.** A dedicated one-vCPU ARM64 CirrOS guest moved from node 6 to 5 and back with unchanged instance and Linux boot IDs. Both directions rejected a stale target UID and an AMD64 target. The app reported transfer progress and completion. Serial and VNC reconnected on both hosts. Earlier RK3588 failures still matter. Two successful moves on one guest do not qualify every core pairing, persistent disk migration, cancellation under load or a second AMD64 destination.
- **Recovery.** A stopped ARM64 VM had one Longhorn filesystem data disk plus a container image and cloud-init reference. The report identified one ready CSI disk and both configuration references. A stale snapshot selection was refused. After changing the original, the independently restored claim matched the entire pre-snapshot disk image at `12af20dcf1e87120e64540efdb72ad4e88d8a5ea2ad87f3d259c06265b5f5d0b`. The original retained `af9618e8a50a61f59deff4bbb657254ca4e5a545bd10637bc0a89ec6955be619`. The copy booted and a restarted source rejected its old console identity. The AMD64 node had no Longhorn CSI registration. The initial AMD64 disk trial was removed. The harness now sets the architecture explicitly and checks for a matching CSI host before allocating storage.
- **Hardware and hotplug.** An isolated ARM64 trial verified dedicated instance type admission, rejected a stale selection, applied reviewed hardware and template changes, attached a live Longhorn disk, observed its device, detached it and retained the PVC identity. This checks device presentation. The fixture had no running guest agent or filesystem I/O proof on the hotplugged device. The [test-only follow-up](https://github.com/zoom-jaredallen/cluster-desk/commit/77f460d) carries dedicated CPU mode into the fixture's instance type. All 68 Python fixture tests passed after the change.
- **Capacity.** The separately authorised [Onyx placement change](https://github.com/zoom-jaredallen/kubelab/commit/9900105f028e081ec9724be285a73a4f53f84388) moved the monitoring worker from node 5 to node 4. The replacement was ready before the original started terminating. Required affinity keeps this worker off CPU Manager hosts. After testing, nodes 5 and 6 had 1,029m and 1,239m of unrequested CPU respectively. Other workloads can still consume that capacity.
- **Signed release.** A temporary ingress-denied installation on the same lab exercised bearer-token access. HEAD returned 405 on recovery, snapshot review and runtime. The recovery trial first observed missing CSI permissions, then used exact named snapshot and content reads. It rejected stale and occupied destinations, checked distinct claims and historical markers for both copies, rolled the stopped original back in place, verified the restored marker and removed the reviewed snapshot. No new grants were needed in the managed lab installation.
- **Console limits.** Serial output and two independent graphical frames were verified on both architectures. The ARM64 CirrOS graphical display reported inactive video even with a working VNC connection. Use serial for this image. Plain CirrOS pool members without a configuration disk took roughly 16 minutes to reach login while guest discovery retried. The AMD64 serial trace showed 20 failed requests and no data source. Seeded fixtures reached usable guest services much sooner. Use a guest readiness probe when publishing traffic.
- **Cleanup.** Both application-created pools scaled back to zero. The disposable namespaces, test grants, trial volumes and snapshot contents were removed. Two empty Longhorn backup catalog entries were removed after checking their identities, zero stored bytes and absence of backups. The three original running guests retained their instance UIDs. All seven nodes remained Ready.

## 1.5 RC14 delivery and observability

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.14) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47485208518) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/cc5460b3da925f708957c88dfdd114ce2891b74e)

[Evidence and rollback](validation.md) · [Reproduce the trial](observability.md#disposable-qualification)

Verified reviewed Flux reconciliation, Helm diagnostics, controlled drift, live and archived logs and historical metrics. The release leaves log collection, retention and controller reconciliation with the existing infrastructure. See the evidence for scope and provider limits.

## 1.5 RC13 cluster operations

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.13) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47480794283) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/b83fa523a835a218e3d33db47c8bf9056f60ed83)

[Validation and rollback](validation.md) · [Reproduce the trial](cluster-operations.md#qualification)

Qualified reviewed namespace policies, scheduler evidence, disruption visibility and controller recovery on disposable mixed-lab workloads. Cordon and uncordon were tested in isolation. This candidate introduces a [restart and rollback API migration](rollouts.md#api-migration) and optional incremental permissions. It adds no drain, forced eviction or persistent background inventory.

## 1.5 RC12 storage management

[Release and checksums](validation.md) · [Reproduce the trial](development/storage.md) · [Flux deployment](https://github.com/zoom-jaredallen/kubelab/commit/0562d0987c64f5831d23def2769ca9ac429fb484)

The release commit passed `make verify-development`, including Go and MCP race tests, generated contracts, Helm checks and 104 Chromium tests. OpenAPI comparison against RC11 found no breaking changes. The new browser cases cover a 500-volume directory, keyboard navigation, optional APIs, separate cluster privileges and reviewed capture and restore at phone width. Live data was inspected at 1440 and 390 pixels.

| Mixed K3s test | Observation |
| --- | --- |
| Claim lifecycle | A disposable ARM64 Longhorn filesystem grew from 1 GiB to 2 GiB. The mounted size increased and the synthetic source file retained its hash. |
| Recovery | A Longhorn local CSI snapshot and a backup to the configured target each restored into a separate 2 GiB claim. Both read-only mounts matched the original 4 MiB file, SHA-256 `229407912fa848e6e71169c81a32980e18e4e336d1550094dd022fee85bcab39`. A Bound claim could precede a successful mount. |
| Local-path | An AMD64 writer bound successfully. The console rejected a CSI snapshot and removal while mounted. It created and removed a non-default class and switched the trial PV to Retain. The fixture administrator restored Delete on that PV for cleanup. |
| Diagnostics | Verified PVC and PV identity, consumer, CSI attachment, provider replicas and six Prometheus I/O series. The live trial caught valid CSI attachment names with a segment longer than 63 characters. |
| Protection | Admission dry runs denied unrelated PV changes, foreign claim deletion and unsupported class settings. The console refused to remove a referenced recovery point and a detached source still referenced by snapshots. All three trials were cleaned up. Longhorn retained empty backup volume records after the backups disappeared. The fixture administrator verified zero stored data and removed those three records separately. |
| Rollout | Flux applied Helm revision 47 on ARM64. Health and readiness returned 200, anonymous ingress returned 401 and the scheduled verification job succeeded. The activity volume and three original running VM identities were preserved. |
| Footprint | Initial compressed JavaScript including preloads was 169,845 bytes, up 0.84% from 168,425 in RC11. Kubernetes reported 2 millicores and 13 MiB in a quiet sample and 2 millicores and 12 MiB after the operator restore. These are spot samples. |

The automated trial ran a local build of the tagged source with the permissions of the deployed Kubelab service account. A separate fixture identity created test pods and checked bytes. After rollout, the authenticated operator session through Traefik showed the expanded claim, recorded events, attachment, three healthy replicas, both ready recovery points and live I/O history. A third restore submitted through the deployed UI produced distinct review and apply audit entries. Its read-only mount matched the same source SHA-256.

The server checks for resource replacement between selection and review, cross-namespace references, shared provider snapshot handles and unsafe size exponents. Deletion fails closed when required inventories are incomplete. References from bound restores also block removal. Independent writers can still race multi-resource checks. Check provider-native dependencies and maintain independent backups.

The [Longhorn adapter](longhorn.md) uses client-go dynamic reads because the generated client selects a Kubernetes family incompatible with this KubeVirt pin. Native artifacts cover both architectures. Longhorn recovery ran on ARM64. This exercise did not qualify raw block restore, other CSI providers, application quiescing, disaster recovery from a lost cluster or Raspberry Pi performance.

### Rollback

Use Kubelab commit `4fd1aa7c` as the RC11 reference. Revert the console pins and storage settings through Git. Remove added grants before withdrawing admission controls. Keep the local snapshot class while recovery data depends on it. Reconcile and verify the image, activity claim and original guests. Downgrading the console does not undo snapshots, backups, retention or expansion. A rollback drill was outside this trial.

## 1.5 RC11 application networking

[Release and checksums](validation.md) · [Reproduce the trial](development/application-networking.md) · [Flux change](https://github.com/zoom-jaredallen/kubelab/commit/4fd1aa7c372161a402f6076fc60e6bd77b68a2b3)

The reviewed commit passed `make verify-development`, including the Go and MCP race suites, API generation, chart checks and 100 Chromium tests. New browser fixtures exercised issuance through TLS publication, scoped navigation, denied reads, read-only access, keyboard navigation and a directory of 500 certificates. The desktop and phone review used live cluster data. A separate review caught dependency changes during admission, foreign endpoints and ambiguous TLS ownership. Regression tests cover these cases.

| Mixed K3s trial | Observation |
| --- | --- |
| Workloads | A Deployment and StatefulSet each received a ClusterIP Service. EndpointSlices reported two and one ready backends respectively. A separate post-rollout HTTP route reached the ARM64 StatefulSet pod. |
| HTTP and HTTPS | Traefik routed fresh requests to both AMD64 and ARM64 Deployment replicas. The client verified a private CA and the SHA-256 fingerprint of the exact leaf. OpenSSL accepted its intended host and rejected a different name on that same leaf. |
| Issuance | cert-manager signed a namespaced request. A forced renewal produced a new served leaf. An unready issuer, duplicate host, mismatched DNS name and stale Service review were rejected. |
| Recovery | Scaling from two replicas to zero removed healthy responses. Two replacement pods answered after scale-up, preserving the Service identity. Client recovery could lag endpoint readiness. |
| Policy | A temporary deny policy blocked requests while the TLS listener stayed available. Both backends answered again after removal. |
| Withdrawal | Removing both routes and Services left the controllers healthy. Trial namespaces were deleted using UID preconditions. |

The local binary used the release commit against Kubelab. After rollout the client repeated the trial with Kubernetes impersonation of the deployed service account. This checks the data path and effective Kubernetes permissions. Chromium submitted the real namespace issuer request and both Ingress creations through that loopback server. Automated fixtures exercised managed role gates. The live browser password login was not exercised.

Flux installed Helm revision 45 on ARM64 using the verified multi-architecture digest. Health and readiness returned 200, unauthenticated ingress returned 401 and a scheduled verification Job succeeded on the pinned image. The activity volume and three original running VM instance identities were unchanged.

The RC11 pod spot sample was 3m CPU and 9 MiB memory, compared with 2m CPU and 12 MiB for RC10. Initial JavaScript including module preloads measured 168,425 gzip bytes locally. These spot measurements vary with load. Public ACME, timed renewal and alternate controllers remain untested. Independent writers can still change resources between Kubernetes API calls. The repeatable script checks StatefulSet endpoint readiness and uses the Deployment for client traffic. [Client selection and limitations](certificates.md)

Flux reconciled the image and chart in two Helm revisions. To roll back both pins and permissions, revert the Flux change and reconcile to the previous Git state. Avoid selecting the intermediate Helm revision. Withdraw unwanted routes before downgrading. Services, Certificates and TLS Secrets persist independently of the console. Check external DNS and issuer state separately.

## 1.5 RC10 load balancing

The [Kubelab Flux update](https://github.com/zoom-jaredallen/kubelab/commit/5958b8a4710515b01aa7ff6c01673eb3620e8e32) pinned the chart and verified image, and granted Service patch to the management role. Helm revision 43 was ready on ARM64. Health and readiness returned 200. Unauthenticated ingress returned 401. A scheduled verification job completed on the new image. The activity volume and all three original VM identities were preserved. Trial namespaces and Service allocations were removed.

Guest tests used the local application against the live cluster before rollout. Post-rollout checks covered deployment, permissions, authentication and scheduling. Idle snapshots were 1–2m CPU and 17 MiB for RC9, then 2–3m CPU and 8–11 MiB memory for RC10. These are spot measurements. No controlled performance or API request benchmark was run. The directory batches Service and EndpointSlice reads by page and loads guest and event details on demand.

Kubelab used K3s v1.36.3+k3s1, KubeVirt 1.9.1 and its existing kube-vip provider. Disposable pools used primary masquerade networking, 512 MiB guest memory and an HTTP readiness listener. Each ARM64 guest requested one dedicated core. An opposite-architecture client pod tested ClusterIP. A workstation tested NodePort and the assigned VIP. Guest responses contained architecture and boot identity.

| Check | AMD64 | ARM64 |
| --- | --- | --- |
| TCP and UDP through all three Service types | Both replicas answered | One replica answered |
| Scale with stable Service identity | 2 → 3 → 1 → 0 → 2 | 1 → 0 → 1 |
| Replace an instance | New boot identity answered | New boot identity answered |
| Pause readiness for 40 seconds | Ten fresh connections reached the remaining guest | Three Service requests failed while direct controls succeeded |
| Recover readiness | Both returned | Guest returned |
| Restrict ingress | Denied with positive control, recovered on removal | Same |
| Review changes | ClientIP and metadata saved, changed and stale confirmations rejected | Same |

A first request occasionally timed out during convergence. Bounded retries succeeded. The tests require distinct replies, without assuming equal distribution. An isolated ARM64 stock K3s v1.34.13 ServiceLB test used pods. Both backends answered across 20 requests. A port collision stayed pending until withdrawal freed the port.

**Provider limitation.** Downgrading a kube-vip Service left provider metadata and a lease. Reusing a name could leave a subsequent allocation pending even with healthy backends. A fresh name restored TCP and UDP distribution. RC10 rejects in-place downgrades on detected kube-vip allocations and blocks re-promotion with retained address settings. Withdraw while the provider owns the allocation. Check provider cleanup before reusing names or addresses.

**Coverage limits.** Dedicated CPU capacity allowed one ARM64 replica. Multi-replica ARM64 distribution, live migration during traffic, stock ServiceLB with nested guests, mixed-architecture replicas in one pool and sustained performance remain unqualified. The existing three LAN-only guests are outside the primary network workflow. No provider was installed in Kubelab.

### Repeat in a disposable namespace

Use a trusted test cluster, an operator kubeconfig, Go, kubectl and a local write-enabled Cluster Desk server on loopback against that same cluster. The fixture creates guests, changes policy, replaces an instance and exposes test ports externally. Choose an authorized node address and confirm capacity and port availability. The opposite architecture must be schedulable for the reader. Add the site's required toleration to setup. Use a separate new work path per trial.

```sh
trial() { python3 -B scripts/e2e/load_balancers.py "$@" --work "$work" --kubeconfig "$KUBECONFIG" --port 18796; }
work="$(mktemp -d)/amd64"
trial setup --arch amd64 --replicas 2
trial inspect
# Wait for the requested number of ready replicas before creating the Service.
for stage in create review health policy scale replace external delete; do
  trial qualify --stage "$stage" --node "$TEST_NODE" || break
done
# Verify withdrawal and address release, including after a failed stage.
trial cleanup
```

Cleanup checks the saved namespace UID and trial label. Keep the work directory until cleanup completes. If a stage fails, inspect the Service, its endpoints and provider state before retrying. Never remove a provider finalizer to force completion.

## 1.5 RC9 qualification on 4 December 2026

The [Flux update](https://github.com/zoom-jaredallen/kubelab/commit/4f7d4fde3b1164ff3365870873f38f376e35d775) pinned the verified multi-architecture image and matching chart revision. Helm revision 41 was ready on ARM64 with zero application restarts at inspection. Both HTTPS health probes returned 200 and the public ingress required authentication. The activity claim retained its volume and the original three VM instances retained their identities.

RC9 limits assignments to primary masquerade interfaces. All three existing guests use only a Multus LAN bridge. This rollout verifies application health and deployment configuration. It supplies no new guest enforcement measurements. Follow the [upgrade guide](security-groups.md#upgrade-from-the-experimental-secondary-provider) if you used the earlier experimental provider.

## 1.5 RC8 qualification on 4 December 2026

[Flux change](https://github.com/zoom-jaredallen/kubelab/commit/170bcc6bc0aacffdce5a7633cb2bde6e1dae0a0f) deployed the verified index and matching chart. Helm revision 39 was ready on ARM64 with zero application restarts. The activity claim remained bound.

### Guest enforcement failed

Two AMD64 CirrOS guests ran on a separate K3s cluster inside a disposable KVM guest. The tested Multus bridge provider allowed all six restricted requests across ingress and egress. All primary and secondary controls passed. The failure persisted on egress after replacing the reader instance. See the [matrix and scope](multus-qualification.md). The provider remains disabled on the shared LAN. The disposable cluster, namespace and volume were removed. All three original VM instances remained running with their original identities.

### Scheduled verification passed

The isolated CronJob ran the digest-pinned application fixture. Both directional failures surfaced in the appropriate interface and Job. A changed policy or replacement guest invalidated old evidence. Repinning produced a fresh failure. External input mode preserved the original sample timestamp and reproduced the same verdict. Restoring the policy cleared the match. This qualifies failure reporting. Positive verdicts have automated test coverage and RC7 primary guest evidence. No successful secondary guest isolation is claimed.

The shared deployment uses the five-minute external input schedule. The first scheduled ARM64 Job completed with zero samples. The live Interfaces page showed **Waiting for measurements** and marked all three LAN attachments unsupported. No synthetic results or LAN assignments were added.

## 1.5 RC7 qualification on 4 December 2026

Flux applied the verified release. Helm revision 37 was ready on ARM64 with zero application restarts at inspection. The activity volume remained bound. The three existing VM instances retained their UIDs and were running after cleanup.

### Automated verification and history

* The [mixed-architecture fixture](security-groups.md#repeat-the-mixed-architecture-qualification) passed with separate ARM64 and AMD64 namespaces. Both primary masquerade guests exchanged the expected TCP and UDP replies across namespaces. Directional isolation, range boundaries, restoration and cold restart passed.
* The runner published measured counts to a separate fixture registry namespace. The API returned Verified for both interfaces. Both reports stopped matching after restart. The test also confirmed saved library history. All disposable namespaces were removed.
* The deployed UI loaded History and Interfaces. The live library had no recorded changes. No live group was edited. Automatic report consumption is enabled. Existing workloads have no measurement publisher installed by this release. See the [report contract and retention limits](security-groups.md#automated-verification).
* Both native release jobs, API compatibility, Go race tests, vet, MCP, Helm checks, 92 Chromium scenarios, 14 frontend unit tests and 42 Python lab tests passed. A local browser timeout cleared on rerun. A repeat fixture setup ran out of temporary build space. Cleanup and a fresh run succeeded.

### Secondary provider

The [isolated ARM64 provider qualification](multus-qualification.md) passed inbound and outbound isolation, peer allowances and restoration on a secondary pod bridge. The primary service stayed available. Some requests reflected the previous policy during convergence. The disposable provider cluster was removed. The three live guest-managed LAN bridges remain unsupported and the live provider setting remains disabled.

## 1.5 RC6 qualification on 4 December 2026

Flux applied the verified image and chart. Helm revision 35 was ready on ARM64 with zero application restarts at inspection. The activity claim remained bound. All three existing VM instances retained their UIDs and remained running. No live guest assignments or LAN policies changed.

### Primary guest networking

The [paired qualification](security-groups.md#repeat-the-mixed-architecture-qualification) used the candidate backend with a separate registry and disposable KubeVirt guests in two namespaces. A fresh setup repeated the full run. Each stage required three fresh matching reports from both architectures.

| Check | Result on ARM64 and AMD64 |
| --- | --- |
| Baseline and restoration | Both protocols returned the peer guest identity on all five test ports |
| Cross-namespace group references | TCP and UDP replies on 18081, 18082 and 18083, none on 18080 or 18084, with inbound and outbound ranges tested separately and together |
| Directional isolation | No application replies in either isolated case. Restoring allowances between cases restored all replies. The separate reader remained available. |
| Cold restart | Both boot IDs changed, the combined range still held and both observation fingerprints changed |

The test waited for convergence after policy changes and boot. It does not measure uninterrupted isolation during transitions. Both pairs of fixture namespaces were removed. Results cover primary masquerade on this cluster. Other network plugins, secondary paths and ICMP remain outside this qualification.

### Application and delivery

* All 91 Chromium scenarios, 14 frontend unit tests and 41 Python lab regression tests passed. Go race tests, vet, MCP, API generation, Helm checks and both native release jobs passed.
* Browser fixtures covered template creation, independent copies, self references, duplicate rules, notes, narrow layouts and expiry on time or changed observations. Verified and Failed are operator records in the current tab.
* The deployed UI showed four starter templates. The unsaved remote desktop draft selected TCP and UDP 3389. The interface directory correctly reported unsupported LAN bridges. No draft was saved in the live library.

## 1.5 RC5 qualification on 4 December 2026

Flux applied the verified release. Helm revision 33 was ready on ARM64 with zero application restarts at inspection. The activity claim stayed bound and the three existing guests remained running.

* The live library was empty. In an unsaved group, the browser displayed the full-page editor, protocol presets and breadcrumbs. A custom UDP range survived switching between inbound and outbound tabs. The draft was cleared. No live group or policy was changed.
* Browser fixtures covered opening saved groups, assignments, range review, deep links, narrow screens, stale revisions and unsaved changes. All 89 browser scenarios and 14 frontend unit tests passed. Go race tests, vet, MCP, generated API checks, chart tests and both native builds passed.
* Server dry runs retained inbound TCP 8443–8445 and outbound UDP 5000–5010. Compiler tests covered primary ranges, explicit secondary ports, expansion limits, duplicates and unsupported ICMP. Guest traffic across ranges remains unverified. See the [provider limits and downgrade guidance](security-groups.md#protocol-and-range-support).

## 1.5 RC4 qualification on 4 December 2026

Flux applied the pinned chart and verified multi-architecture image. Helm revision 31 was ready. The ARM64 application pod reported zero restarts, the activity claim stayed bound and all three existing guests were running at inspection.

* The [interface review](interface-review.md) covered 15 administrator destinations. After deployment, the authenticated browser showed 54 namespaces with eight choices per picker page. The directory omitted the repeated cluster-wide grant. Selecting a namespace loaded its ConfigMaps and carried the scope into Helm and Workloads. The workload drawer opened, and returning to all namespaces restored the directory. The SSH and security group libraries showed their header actions and empty states. The dashboard displayed utilization and TiB storage.
* Local checks passed for 88 Chromium scenarios, 14 frontend unit tests, Go race tests, vet, MCP, generated API files and Helm. Fixtures covered 500 namespaces, 180 filter options, narrow layouts, scoped authorization and browser history. Both native release jobs passed.
* Live checks used read-only interactions. Destructive actions and high-cardinality mobile cases were exercised with fixtures. This UI release leaves the authorization and network enforcement model unchanged. Earlier virtualization and network qualification limits still apply.

## 1.5 RC3 qualification on 4 December 2026

Flux reconciled the verified chart and image. Helm revision 29 was ready on ARM64 with zero application restarts at inspection. The activity claim remained bound. The existing LAN guests remained running.

* The authenticated browser showed cluster-wide administration and 54 namespaces, matching Kubernetes. The picker displayed eight per page. Searching for a namespace outside the previous list enabled VM creation there. No VM was created in that namespace.
* The managed service identity passed 24 workload permission checks across the original four namespaces, another existing namespace and a newly created disposable namespace. ConfigMap admission passed a server dry run there. RoleBinding and ClusterRoleBinding creation remained denied. The temporary namespace was removed.
* Browser fixtures covered 500 names, restricted filtering, a long namespace name on mobile and selecting a new VM destination. Go tests checked administrative and restricted sessions, paginated name discovery and role boundaries.
* Cluster-wide workload grants are powerful, including Secret reads and pod access. The lab retains separate namespace ownership protections and namespace-specific Flux Helm installer identities. The optional secondary network provider remains disabled.

## 1.5 RC2 qualification on 4 December 2026

Flux deployed the verified image on ARM64. Helm revision 28 was ready with zero application restarts at inspection. Functional checks used a local build against a disposable lab namespace. The three existing LAN guests remained running. The lab fixtures and isolated K3s instance were removed.

| Check | Result |
| --- | --- |
| Primary egress | With the original combined policy, both guests still received changing timestamps from the other guest despite zero outbound allowances. Splitting directions stopped both flows. Restoring the combined object reproduced the failure. This establishes a working policy layout on this path. The underlying network engine cause remains undetermined. |
| Upgrade and recovery | The planner created outbound isolation before updating the original policy. Both guests passed allow, deny and restore with the new layout. Inbound client filtering passed. Detaching restored all four client-to-guest combinations. The managed identity passed admission dry runs for both policy names. |
| ARM64 placement | A zero-replica pool generated the CPU, memory and placement settings for a disposable one-vCPU guest. After freeing requested CPU capacity, three consecutive cold boots on one RK3588 CPU Manager node reached HTTP with distinct guest boot IDs, stable instance identity per boot and Guaranteed QoS. Multi-vCPU topology, other nodes, migration and existing guest conversion remain unqualified. |
| Secondary provider | An isolated K3s API server used the upstream v1beta1 MultiNetworkPolicy CRD, attachment and KubeVirt schemas and a readiness fixture. The application reviewed, created, updated, rolled back and removed primary and secondary policies and template labels. Changing the attachment configuration blocked rollout. The fixture provided no packet enforcement. No controller was installed in Kubelab. Guest-managed LAN traffic remains outside the qualified scope. |

## 1.5 RC1 qualification on 4 December 2026

Flux deployed the verified image and chart. Helm revision 26 became ready on ARM64 with zero application restarts at inspection. The pre-existing guest instance UIDs and activity volume binding matched the pre-upgrade snapshot. The ingress required authentication. Browser sign-in to the deployed release remains unverified.

The test used a local build of the tagged server against the live K3s cluster, a separate registry in the lab namespace, and disposable ARM64 and AMD64 guests with primary masquerade networking. Both guests served a boot identifier through a ClusterIP Service. One client ran on each architecture. Kubernetes authorization checks passed across all four enrolled namespaces. Server dry runs under the managed service identity accepted a generated policy, central registry and VM-owned SSH public key source.

| Check | Observation |
| --- | --- |
| Ingress | Both clients reached both guests. Selecting each client in turn admitted only that client. Empty ingress blocked all four combinations. |
| Recovery | Restoring the previous revision restored the expected client access. Detachment retired the managed policy and restored all four connections. |
| Peer membership | Both guests received the other guest's boot identifier with a shared peer allowance. |
| Egress isolation | **Failed.** Both guests continued receiving fresh HTTP responses after the live policy selected both launchers with egress isolation and zero outbound allowances. The cause remains open. Treat outbound isolation as unqualified on this path. |
| Multus | Existing LAN attachments reported an external provider requirement. |
| Guest startup | RK3588 register mismatches interrupted ARM64 starts. Shared CPU placement eventually booted. Neither CPU Manager node had enough unallocated requested CPU for the dedicated placement trial. |

The test covered one workload namespace. Cross-namespace peer selection has compiler coverage. Live cross-namespace traffic and SSH guest delivery remain unverified in this run. The test groups, registry, VMs, clients, services and helper ConfigMaps were removed.

## 1.4 RC1 qualification on 4 December 2026

Flux upgraded the mixed K3s lab to the verified RC1 image. Helm revision 24 was ready on ARM64 with zero restarts. All 236 earlier activity entries remained available. VM identities, generations, running instances and the activity volume binding were unchanged. The temporary snapshot was removed after verification.

### Namespace lifecycle

Through the managed ingress, the administrator created an ordinary namespace without a prefix, edited its description and confirmed deletion. A second disposable namespace was created independently, explicitly adopted and deleted. Both disappeared from Kubernetes. System and externally managed examples stayed read-only. The directory and workspace were checked in Chromium at widths of 320, 390, 768, 1024 and 1440 CSS pixels.

The exported workload request matched the live UID. The Kubelab helper generated both enrolment and removal in a temporary checkout. Kubernetes accepted the proposed bindings and installer in a server-side dry run. No enrolment was merged and the four existing scopes remained unchanged. All 104 existing action permission checks passed across those scopes. Both admission policies passed Kubernetes type checking. Thirteen Kubelab deployment tests passed.

### Upgrade notes

Install the dedicated namespace admission policy and binding before retiring the old shared namespace prefix rule. Update API callers to submit the current deletion review token. Adoption requires explicit enablement and Flux inventory access. Operators must still verify external ownership, backups and the current UID before applying changes. The separate Helm release naming convention remains in effect. See the [namespace guide](namespaces.md).

## 1.3 RC2 qualification on 4 December 2026

Flux upgraded the mixed K3s lab to the verified RC2 image. Helm revision 22 was ready on ARM64 with zero restarts. The deployment changed the source and image pins only. All 236 earlier activity records remained available. VM identities, generations, running instances and the activity volume binding were unchanged. Anonymous requests returned 401. The temporary pre-upgrade snapshot was removed after verification.

### Interface checks

The [table controls](table-controls.md) were exercised in Chromium at widths of 320, 390, 768, 1024 and 1360 CSS pixels. Local checks covered all twelve views. Live checks covered VMs, disks, nodes, workloads, dashboard, activity, ConfigMaps, Secrets, Helm releases, namespaces and namespace-scoped GitOps, plus the Certificates access-denied view. No page or table overflow, hidden mobile cells or mismatched page action heights were detected in the tested layouts.

Reloading inventory links preserved the search, architecture filter and sort order. The lab had six ARM64 nodes, one AMD64 node and three running VMs, all on AMD64. Browser regression tests also cover mixed-unit capacities, keyboard sorting, independent dashboard pagination and selection across filtered VM lists.

### Limits

The managed login received 403 for Certificates and cluster-wide GitOps. The Certificates table was checked locally. GitOps controls were checked live within a managed namespace. Permissions were unchanged. The checks used browser viewports and did not cover physical phones or other browser engines. Search operates on loaded rows. RC1 feature limits still apply.

## 1.3 RC1 qualification on 4 December 2026

Flux upgraded the mixed K3s lab from 1.2 RC1 to 1.3 RC1. Helm revision 20 ran on ARM64 with one ready replica, the verified image digest and zero restarts. Anonymous requests returned 401. All 179 pre-upgrade activity entries remained available.

| Check | Result |
| --- | --- |
| Namespace lifecycle | Created, described, updated and removed a disposable namespace. No automatic workload grant was added. |
| ConfigMaps and Secrets | Edited a text map and replaced synthetic Opaque Secret keys. The projected response omitted Secret values. An ARM64 Pod consumed the new reference. |
| Container configuration | Verified a mounted ConfigMap, environment references, resource settings, a regular sidecar, HTTP readiness and a subsequent TCP liveness rollout. |
| Helm through Flux | Installed Podinfo 6.9.1, suspended, resumed, reconciled, upgraded to 6.9.2, restored 6.9.1 and uninstalled. Checked deployed versions against Flux history. |
| Scope | Four approved namespaces allowed management. The default namespace was denied. Server dry runs rejected an unowned ConfigMap and a namespace outside the prefix. Cluster-wide workload lists remained denied. |
| Browser | Created, inspected and removed a ConfigMap, checked the mobile install drawer, masked Secret entry and the advanced editor. Current logs, previous logs and interactive shell output passed. |
| Regression | Repeated all six workload lifecycles across ARM64 and AMD64. Checked 26 VM and storage permission decisions across five scopes and console links on three existing guests. |

The [management suite](../scripts/e2e/platform_management.py) ran locally and through managed ingress. VM identities, generations, runtime phases and the activity PVC binding matched the baseline. Temporary workloads, namespace, repository, release and pre-upgrade snapshot were removed.

**Limits.** Helm testing covered a namespaced chart and a version change with the same values. Standalone Helm releases, cluster-wide charts, hooks, CRD installation and historical data restoration are outside this workflow. Secret handling covers write-only Opaque text values. Kubernetes grants remain sensitive. Read the [operator guide](platform.md) before granting access. Earlier VM qualification limits still apply.

## 1.2 RC1 qualification on 4 December 2026

Flux deployed the verified chart and image on the mixed K3s lab. Helm revision 18 ran on ARM64 with one ready replica and zero restarts. Anonymous requests returned 401. The authenticated API reported 1.2.0-rc.1. All 145 earlier activity records survived.

| Check | Result |
| --- | --- |
| AMD64 Deployment | Scaled to two and zero, paused and resumed, changed the image reference, restored a retained template and requested a restart |
| ARM64 Pods and controllers | Standalone Pod ran, StatefulSet became ready and scaled down, single-node DaemonSet became ready and accepted a restart |
| ARM64 batch | Suspended and resumed Job and CronJob, edited schedule and observed successful completion of an immediate Job |
| Browser through ingress | Reviewed a digest on mobile, created a Pod, streamed logs, opened a terminal, verified shell output and disconnected |
| Previous logs | Retrieved the expected marker from an earlier container instance through the managed API |
| Scope | All six kinds available in four approved namespaces, creation unavailable in default, all six cluster-wide lists denied, combined namespace inventory working |
| VM regression | Checked 26 permission decisions in five namespaces and console link availability on three guests. VM identities and generations, instance identities and phases, and the activity volume binding matched the baseline |

The [workload suite](../scripts/e2e/workloads.py) ran locally and through managed ingress. Temporary fixtures and the pre-upgrade activity snapshot were removed. The tag workflow passed on retry after a mobile reload timeout. A subsequent test-only change waits for the document and checks application controls separately.

**Limits.** This run used disposable workloads. The Deployment image references shared the same BusyBox digest, so rollback verified template restoration only. No production workload upgrade, persistent StatefulSet recovery, scheduled clock trigger, sustained load or guest console input was exercised. The [workload guide](workloads.md) lists supported fields and terminal restrictions. Earlier VM qualification limits still apply.

## 1.1 RC1 qualification on 4 December 2026

Flux upgraded the mixed K3s lab from 1.0 RC4 to 1.1 RC1. The lab had six ARM64 nodes and one AMD64 node. Helm revision 16 ran on ARM64 with the verified image digest, a ready pod and zero restarts at verification. All 139 pre-upgrade activity records remained available. The release changed the chart and image pins without changing the lab's RBAC.

| Check | Result |
| --- | --- |
| Native builds | Both architectures passed. The release record includes the verified image index, platform digests and downloadable file hashes. |
| Read-only local profile | Using the lab kubeconfig, checked all five built-in module reports and read real workload, cert-manager and Flux summaries. |
| Managed access | Verified 60 list decisions across five modules in four managed namespaces, one excluded namespace and the all-namespaces view. All 130 existing action decisions matched expectations in the five individual namespaces. |
| Browser | Opened all five [API access drawers](kubernetes-clients.md) through ingress, including mobile layouts. Verified scope, explicit refresh and keyboard focus return. Checked serial and graphical link targets for the three existing guests without opening their console sessions. |
| Partial inventory | The application could list Pods in each managed namespace. Deployment, StatefulSet, certificate and Flux object lists remained restricted. The drawer remained available when inventory was denied. |
| Disposable guest | Started an AMD64 guest, observed its launcher through the workload module, checked persistent and temporary ClusterIP Services and their endpoints, withdrew them and stopped the guest. Removed the fixture. |
| Continuity | The three existing VM identities, generations, running instance identities and activity volume matched the pre-upgrade baseline. Anonymous inventory returned HTTP 401. |

The new checks report inventory access. They do not install controllers or enable workload editing. The earlier RK3588 migration limitation remains open.

## RC3 and RC4 qualification on 4 December 2026

Flux deployed both signed candidates to the mixed ARM64 and AMD64 K3s lab. The application ran on ARM64. Each rollout matched the expected chart commit and image digest, rejected anonymous inventory requests and retained the activity volume. RC3 retained 79 earlier entries. RC4 retained all 117 entries present at its upgrade. The three existing VM identities, generations and running instance identities were unchanged.

The following checks used the managed Traefik login on both candidates. Writes targeted disposable resources in the lab namespace.

| Check | Observed result |
| --- | --- |
| Guest access | Chromium opened Connect in each existing VM namespace and checked the serial and graphical link targets. These checks left guest sessions unopened. |
| Compute and services | An AMD64 pool produced a ready replica. A separate guest exercised start, stop, persistent and temporary ClusterIP publication, endpoint discovery and withdrawal. |
| Networks | Created and read an unattached bridge definition. A separate lab administrator removed the fixture by UID. No host bridge configuration changed. |
| Storage | Imported a pinned AMD64 CirrOS registry disk, copied it with CDI and expanded the Longhorn copy to 3 GiB. Both PVCs matched the source SHA-256 over the first 117,440,512 raw bytes, excluding padding. |
| Recovery | Wrote a marker, took a VM snapshot, changed the marker and restored in place. Readback found the original bytes. Snapshot deletion completed. |

RC4 returned the expected result for all 26 discovery actions in four managed namespaces and one excluded namespace. Each managed namespace allowed 25 primary operations and denied bridge removal. All 26 were out of scope in the excluded namespace. Explicit refresh worked in each namespace. These checks cover authorization, including migration cancellation. They do not establish that every workload satisfies placement, admission or device requirements.

The [fixture guide](milestone-testing.md) covers a test improvement on main after the tag. Longhorn can signal a pending filesystem resize after the short checksum pod exits. A second mount of the same disposable claim completed expansion and matched the source again. The fixture now handles that case and supports an optional registry copy and expansion run. The original registry comparison used a truncated expected hash in the local driver. Recomputing it from the raw source and rerunning gave `f6cf80deee39c2b007b3f2ad6b93018b220738e905186737afff8645450e414c`.

The lab keeps bridge removal outside the application account because checking all consumers requires cross-namespace reads. External SSH and RDP gateways remain optional. The migration limitations below still apply.

## RC2 qualification on 3 December 2026

The [published prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.0.0-rc.2) passed native builds on both architectures. Independent verification matched the workflow attestations for the image index, both offline archives, the chart and pinned values. All four hosted file digests matched the verified local files.

| Check | Evidence |
| --- | --- |
| Upgrade and rollback | Separate disposable ARM64 and AMD64 installations went from 0.5.0-rc.1 to the signed RC2 chart and back. Each revision served health checks, rejected anonymous inventory and ran the expected digest. RC2 also passed readiness. The existing Flux release stayed on 0.5.0-rc.1. |
| Interrupted upload | Disconnected after 8 MiB and retried the entire 1 GiB ISO on the same DataVolume through a temporary signed RC2 deployment. CDI succeeded. Read-only verification matched the full SHA-256 recorded below. This used a loopback ingress peer. The separate Traefik test below ran on 0.5. |
| Certificate replacement | Replaced the serving and ingress peer certificates without restarting the signed application. The new client worked and the retired client was rejected. The test used projected certificates and a local peer. Issuer renewal through the actual ingress remains open. |
| Activity recovery | The first request survived a restart. A separate claim restored from a Longhorn snapshot contained the earlier request, excluded a later request and accepted a fresh write. Both claims relied on the same storage system. |
| Guest access | With a local build of the tagged source and the [connectivity suite](milestone-testing.md#guest-connectivity-and-console-reconnect) added on main, separate ARM64 and AMD64 guests each returned the same boot ID over two serial connections and three HTTP reads from an independent pod via ClusterIP. |

### Migration follow-up on main

Two more ARM64 moves failed. In the first, the client socket closed and a subsequent serial read timed out. HTTP recovery was unverified. The second destination reported a QEMU KVM register mismatch. The original instance still answered both probes with the same boot ID. These samples cannot establish uninterrupted availability.

Two separate ARM64 pre-copy cancellation trials passed. In both, KubeVirt confirmed the abort, the original instance stayed on the source and both probes matched the original boot ID. One guest needed a launch retry. Cancellation does not qualify a successful move.

The changes after the RC2 tag distinguish confirmed cancellations, provide guidance for closed connections and unclassified failures, and run both post-request probes even if one fails. Use main to repeat these checks. The published RC2 image predates those changes.

Local checks on the follow-up commits passed the Go and MCP suites, vet, chart checks, 12 frontend unit tests, 66 Chromium cases, 39 Python fixture tests and five release verification tests. Cleanup left no temporary releases, guests, claims or retained lab PVs. Existing VM identities and generations and running instance identities and phases matched the baseline. The original managed inventory and stream responded normally.

## Earlier mixed lab results on 3 December 2026

K3s 1.36.3+k3s1, containerd 2.3.2-k3s2, KubeVirt 1.9.1, CDI 1.66.1 and Longhorn 1.12.1. The ARM64 hosts ran kernel 6.1.84-8-rk2410. The single AMD64 host ran 6.12.101+deb13-amd64. Feature tests used development builds on loopback against disposable resources. A separate Helm rehearsal used the signed release. These checks do not certify a managed ingress deployment or a particular RBAC profile.

| Workflow | Observed result |
| --- | --- |
| VM administration | The [0.5 record](validation.md) covers live administration. The integrated suite rechecked role restrictions, bulk power, reviewed edits and deletion in Chromium. |
| Snapshot rollback | Wrote one marker, took a CSI snapshot, changed the marker and restored the stopped original twice in separate trials. Verified historical contents on the replacement claim and the original VM identity. A later review refused to treat the replacement claim as the original. Removed the test snapshots. |
| Images | Imported CirrOS 0.6.3 ARM64 QCOW2 over HTTPS. The imported disk and independent copy matched SHA-256 `b9778d19cafa38f17fbb4ff8364b8b934017d8828b7217e54a2ed3aba236be13` over 117440512 expanded bytes. The copy expanded to 3 GiB after a writable mount. An active consumer blocked deletion. A separate pinned registry import succeeded and the first MiB was readable. No full registry checksum was recorded. |
| Delayed binding | The server admitted both generated Job shapes in dry runs. Tests check read-only PVC requests, device versus mount mapping, ownership and placement. A live delayed-binding block CSI class remains unqualified. See [earlier raw block checks](raw-block.md). |
| Networking | Published VM-lifetime and instance-lifetime ClusterIP Services, observed ready endpoints and withdrew both. Created and removed an unattached bridge definition. No new host bridge, external listener, guest protocol or cross-network connectivity was tested. |
| Monitoring | A deliberately unschedulable VM produced placement guidance. A real failed launch produced KVM register findings for the VM and instance. Scraped namespace-filtered Prometheus samples. A regression fixture covers retained migration failures. |
| Pools | On both architectures, created an empty stateless pool, paused and resumed reconciliation, reached one ready native instance, scaled to zero and removed the pool. This checks controller readiness. Guest applications and durable pool disks were outside the test. |
| Migration | One ARM64 fixture timed out before boot. Two others eventually ran, but both destination QEMU processes failed to initialize CPU registers. No successful migration in this series. Cancellation is covered by fixtures. There was no second AMD64 host. |

## Repeat run and packaged upgrade

The [repeatable suites](milestone-testing.md) passed storage, monitoring, networking and pool checks. Both native architectures passed the Service and pool cases. ARM64 needed launch retries after register errors. The AMD64 Service run used the explicit network placement option added to the test runner on main after the tag.

In a disposable read-only Helm release on ARM64, installed 0.5.0-rc.1, upgraded to the verified 1.0.0-rc.1 index, then rolled back to the original chart and digest. Each revision became ready, served health checks and returned 401 for anonymous inventory. The candidate also served the dedicated readiness endpoint. Removed the test release. This rehearsal did not exercise persistent history recovery.

After cleanup the lab had no test guests, pools, Services, storage claims or retained PVs. Existing VM UIDs and generations and running instance UIDs and phases matched the baseline. At that stage the Flux installation remained on the previous preview. The later RC3 and RC4 rollouts are recorded above.

## Registry readback follow-up

The [registry suite](milestone-testing.md) on main imported both platform manifests from `quay.io/kubevirt/cirros-container-disk-demo`. Both PVCs matched independent local QCOW2 conversions over all 117440512 raw bytes. Verification excluded CDI padding. Both test disks and their claims were removed.

| Guest | Child manifest SHA-256 | Raw SHA-256 |
| --- | --- | --- |
| ARM64 | `fbd1aa3148e2364ca438ff918dfc2a71ce548156e7e0a8de7319e5aed115d5a4` | `79ff78f8cdc19a98cea928277a7777caaee368a0b143b8d44b8f568fd0d8bb8c` |
| AMD64 | `e2a45211b1f4a73e40b5356e503786c6dc7b5fb003b5d1d4ffa0a450a3dfdefe` | `f6cf80deee39c2b007b3f2ad6b93018b220738e905186737afff8645450e414c` |

## Rotation, recovery and interrupted upload

The signed RC1 chart passed the [managed recovery rehearsal](operations.md) on Longhorn. Both projected certificates changed on the same pod. The replacement ingress certificate worked and the old one was rejected. The first activity record survived a restart. A separate claim restored from the snapshot contained the first request ID, excluded the later one and accepted another record. The test simulated the ingress peer over loopback. It did not rotate production certificates or exercise off-cluster disaster recovery.

Through the existing Traefik deployment on 0.5, a client disconnected after 8 MiB of a padded 1 GiB ISO. CDI reported UploadReady. A full retry to the same DataVolume succeeded. A read-only pod matched all 1073741824 bytes against SHA-256 `ffe340e65f8dac75f858c4039575ce54883422ba2372365cd42ea4d3244999f4`. The final marker ensured the check included the tail. The test disk was removed. Browser tests separately cover checking completion, retrying and refusing a replaced disk.

## Before a stable release

- Reproduce reliable cold boots, restarts and workload continuity on compatible ARM64 hosts. Qualify successful migrations on matched hosts and repeat cancellations on both architectures. The lab has one AMD64 host. Dedicated CPU placement also needs spare whole cores on eligible hosts. Do not infer CPU compatibility from the architecture label alone.
- Exercise delayed block binding on a supporting CSI driver. The available delayed classes provide filesystem storage. Repeat interrupted uploads, guest connectivity and storage recovery through the intended deployment.
- Repeat ingress access, issuer-driven certificate renewal, independent backup recovery, console reconnection through the production proxy and sustained Raspberry Pi 4 measurements against the intended release. See [operations](operations.md), [performance](performance.md) and the [repeatable lab suites](milestone-testing.md).

Keep existing workloads on their reviewed configuration until the applicable checks pass. Roll back application releases independently of guest and disk recovery.
