# Refactoring verification for Phases 19–39

[43-criterion assessment](refactoring-to-nine.md) · [Phase 16](phase-16-verification.md) · [Phase 17](phase-17-verification.md) · [Phase 18](phase-18-verification.md)

The [Phase 39 branch](https://github.com/zoom-jaredallen/cluster-desk/tree/codex/phase-39) contains local application revision `3928bd9` and the RC102 documentation from main at `f23bdab`. The branch integrated at `c4f31a7` and shipped in [RC103](../validation.md#rc103-on-kubelab). Candidate tests used disposable state and loopback upstreams. Separate read-only checks verified the public Marketplace preview and a pinned chart. The [RC103 comparison](../candidate-qualification.md#rc103-on-pi5) covers the released build.

## What changed and how to check it

| Phase and revision | Acceptance evidence |
| --- | --- |
| 19 · `b2654db` | The managed directory now accepts exactly 2,000 rows and rejects row 2,001 with 413, even on the final page. A repeated cursor fails at the second call with 502. No partial success or Secret values. The directory handler fell from 174 to 10 cognitive points. Navigation, sidebar, breadcrumbs, observation and storage now have named owners. |
| 20 · `34c72f9` | At double zoom the 1,440 px toolbar previously needed 1,570 px. It now fits 1,440 px and returns keyboard focus after Search. Shared expiry handling covers background tabs. A maintenance review naming another worker is rejected before confirmation. |
| 21 · `5a64c9f` | A failed fleet response previously attempted a second write. The delivery test now counts one. Nine buffered response paths share cancellation and short-write accounting without logging bodies or retrying a committed response. Dedicated streams keep their own handling. The first parity checks caught swallowed errors, missing architectures and optional jobs. |
| 22 · `b0f4818` | Removed five production duplicate fingerprints. Shared status conversion, diagnostic authorization and rehearsal namespace lookup. Shared administrator sign-up preserves the first-account workflow. The guest package coordinator fell from 160 to 46 measured branches. |
| 23 · `554e0ee` | The shell delegates access, headings, panels and toolbar behavior. Review identified complex evacuation and promotion functions in phases 20 and 21. Their revised scores were 23 and 44. Large CSS compression recovered 599 gzip bytes in the trial. |
| 24 · `208ea39` | DNS setup delegates identity, discovery and single-use grants. A stale grant cannot operate against a newer revision. The Firefox Back case failed twice with a synthetic 204 stream. The local fixture now delivers SSE and permits cancellation only for the matching navigation request. All 36 Firefox cases subsequently passed. |
| 25 · `52e7d7b` | Inventory recovery and lazy editor wiring belong to the resource screen. Compressing scripts from 128 KiB retained the smaller verified output and reduced the trial VM and certificate transfers by 2,501 and 1,729 bytes. The compression trial cost an extra 414 ms during the build. |
| 26–27 · `2567bea`, `dc69bc3` | Longhorn admission and replica evidence use live ownership and binding checks. New comparison rules reject production clones, import cycles and newly eager code. The Phase 26 suite passed but its paired review correctly flagged a relocated volume dispatcher at 34 cyclomatic points. Phase 28 brought it to 28. |
| 28 · `cd78e73` | Independent reviewers found incomplete survivor evidence, unbounded empty pages, upstream DNS failures mapped to permission errors, two browser races and two false passes in CI checks. Regression tests reproduced each class before fixes. See below. |
| 29 · `a6f0303` | Application evaluation separates preflight, discovery, inspection and guidance. The orchestrator fell from 98 to 3 cognitive points. Repeated ordered trace tests preserve claim and template decisions. Stack references keep per-key outcomes and make one read per object. |
| 30 · `45cde1e` | The shell names route precedence explicitly. Provider lifetimes follow the active grant. Automatic, pending and confirmed placement have distinct representations. Only confirmed placement can carry a host UID. |
| 31 · `ed5cd34` | Moved VM, disk, inventory and session handlers behind the same audience-specific registrars. Concurrent upload receives 429 and discard receives 409, in either order. Failure releases the slot. Rehearsed a full local restore. Delayed storage discovery and host removal before confirmation had failing browser reproductions and now pass. |
| 32 · `1508492` | VM submission uses current disk identities, limits key data to first boot and removes public key comments. Worker approval binds the action, worker UID, typed name and run ID. Six decision tests and 21 focused browser tests passed. |
| 33–35 · `1f48555`, `3144872`, `0dfd71e` | Marketplace separates installation attempts, claim readiness, cancellation and expiry from rendering. The inventory view has separate disk, host and module details. VM sizing and review, worker history and confirmation have dedicated components. Focused browser runs passed 26, 37 and 27 cases respectively. Counts overlap. |
| 36 · `2a949d2` | A mismatched deployment profile previously opened an unrelated outcome. The Plex fixture now requires an uncertain result followed by an explicit check with the exact original body and idempotency key. The modified case failed before the guard. All nine selected delivery, profile and recovery cases passed afterward. |
| 37 · `b0a2bfb` | Consolidated the VM timing cases. An additional regression held the 350 ms debounce across removal and same-name replacement. The old checkbox reappeared before any fresh read. The corrected form discards the observation immediately, waits for the replacement GET and sends exactly one POST with the new UID. |
| 38 · `3928bd9` | Separated DNS setup policy, effect handling and rendering. [Three policy tests](../../web/tests/dns-setup-policy.test.ts) cover discovery, rotation, exact profile matching and retained orphans. The 1,000-row fixture fell from 500,500 profile ID reads to 1,000. This counts property access in memory. It does not measure network traffic. |
| 39 · assessment | Compare the integrated code with Phase 19, repeat the status benchmarks under controlled load and record each criterion independently. |

## Review and failure evidence

Three reviewers independently examined the web, server and quality checks at `dc69bc3`, rechecked the fixes at `45cde1e` and reviewed the remaining changes through `2a949d2`. The web reviewer rechecked the last two findings at `3928bd9`. Reproduce the important cases using the linked tests.

- [Directory](../../internal/app/platform_pages_test.go) caps both routes at 128 requests even when every continuation is different and empty. The normal namespace picker still accepts 32,000 names. [Longhorn](../../internal/app/longhorn_replica_test.go) requires an identified surviving replica with matching volume, owner, node and disk. Rejection makes zero manager writes. Reordering valid survivors still permits exactly one removal.
- DNS GET, POST and PUT preserve safe failure distinctions for forbidden access, stale revision, throttle, deadline, cancellation and service failure. The response excludes upstream details. Application, DNS and storage changes remained within their domain code and tests.
- [Networking and storage](../../web/tests/offline/networking-routes.suite.mjs) issue no target reads while discovery is pending, failed or disabled. Refresh after 503 accepts a successful legacy document without a features array. [VM builder](../../web/tests/offline/vm-builder.suite.mjs) discards obsolete evidence before and after confirmation. A fresh 404 leaves no confirmation and zero create requests. The server remains responsible for identity checks.
- [Verification manifest](../../scripts/development/suites.py) checks the blocking native step, both runner pairs and architecture binding. The reviewer independently confirmed that hard-coded AMD64 and a skipped command now fail. All 36 selected commands matched locally. [Import comparison](../../scripts/quality/review.py) now catches a deferred DNS dependency imported under a lazy screen, even when the screen itself remains lazy.
- [Promotion recovery](../../internal/app/promotion_commit_test.go) copies a quiesced database to a second private directory, reopens it with promotion writes disabled and checks integrity, IDs, both directions of the reversal link, unrelated settings and byte-for-byte preservation of the original file. Exactly two original submissions and zero recovery submissions. ENOSPC was injected at commit. No physical disk exhaustion, live PVC restore or cluster promotion was attempted.

## Cost and scope

Use the pinned [quality tools](../../scripts/quality) on clean revisions. For static comparison use the same capture mode on both sides. The standalone comparison used `ade6392` as its control and the full comparison used `b2654db`. Code moved between files is still subject to the complexity check. No limits were raised.

| Measure | Phase 17 | Candidate |
| --- | ---: | ---: |
| Go functions over 50 cognitive points | 122 | 115 |
| Go functions over 50 cyclomatic points | 61 | 54 |
| Web functions over 50 on the web analyzer | 46 | 39 |
| Runtime cycle members | 0 | 0 |

The web analyzer now measures Console 50, Marketplace SetupForm 50, Evacuation 49, CreateVM 48, DNSSetup 45 and ResourceWorkspace 41. The before values observed during review were 117, 119, 75, 91, 109 and 111 respectively. The measurements use the same tool and compare those functions at different stages. The counts above show the remaining legacy tail. Individual complexity scores are not directly comparable between Go and TypeScript.

At the 80-token, six-line duplicate threshold the candidate has zero production matches and 26 test matches. The paired comparison found no new matches, import cycles, eager imports or increased over-limit complexity. TypeScript reported zero unused bindings. The Go reachability scan retained the existing 19 client methods and supporting functions. Internal callers cannot establish that public methods are unused by consumers.

[Stack reference benchmark](../../internal/app/stack_heap_test.go) measures live heap after forced collection between the first and tenth Secret GETs, with ten 512 KiB objects. Five paired local samples gave a median delta of 4,802,632 bytes before the change and 3,224 bytes after. The checked-in benchmark repeated at 3,544 bytes. Reproduce with two Go processors and `go test ./internal/app -run '^$' -bench '^BenchmarkStackReferenceHeap$' -benchtime=1x -count=5`. This measures retention during a single request. It cannot predict process RSS or per-request allocation totals. The implementation keeps the outcome for requested keys and checks claims independently.

### Cold web delivery

The same Chromium budgets from [Phase 17](phase-17-verification.md#cold-delivery) exercised six cold loads. Numbers are compressed asset bytes. All six improved against Phase 16. The dashboard grew 1,631 bytes since Phase 17 and the virtual machines view has just 1,246 bytes to spare against its tighter target. Keep the existing checks on both.

| View | Phase 16 | Candidate | Files in both | Target |
| --- | ---: | ---: | ---: | ---: |
| Dashboard | 148,648 | 145,992 | 6 | 148,500 |
| Marketplace fallback | 167,987 | 165,336 | 15 | 205,000 |
| Signed Marketplace | 176,084 | 173,452 | 21 | 215,000 |
| Installed Marketplace | 184,489 | 181,853 | 24 | 225,000 |
| Virtual machines | 249,877 | 246,254 | 26 | 247,500 |
| Certificates | 204,517 | 200,213 | 9 | 202,950 |

### Backup status under controlled load

After both integrated suites exited, the Phase 18 control `eb98d97` and candidate `3928bd9` ran in nine alternating pairs. Build each with `CGO_ENABLED=0 go test -c -o "$OUT" ./internal/app` on Darwin ARM64 using Go 1.27.5. From `internal/app`, set `GOMAXPROCS=2` and invoke each binary with `-test.run='^$' -test.benchmem`. Use `-test.bench='^BenchmarkRemoteStatusPaths$' -test.benchtime=10x` and then `-test.bench='^BenchmarkRemoteS3Sync$' -test.benchtime=3x`. Reverse the order of binaries in each successive pair. The table reports the median time per operation on each side. Reopen excludes database startup.

| Owned files | Warm ms, control → candidate | Cold ms, control → candidate | Cold bytes/op, control → candidate | Reopen ms, control → candidate |
| ---: | ---: | ---: | ---: | ---: |
| 100 | 0.00794 → 0.00811 | 0.0467 → 0.0426 | 32,319 → 20,658 | 0.118 → 0.098 |
| 10,001 | 0.461 → 0.447 | 2.652 → 1.711 | 1,968,905 → 20,629 | 3.726 → 2.959 |
| 87,600 | 2.012 → 2.086 | 14.254 → 7.996 | 16,119,501 → 20,629 | 17.281 → 10.407 |

Large misses took 44% less time and at most 20,716 bytes against a 1,000,000-byte target. Large warm polls took 3.7% more time in this short sample. Phase 18 had seen a 9% increase. The isolated hash at 100 and 87,600 entries and receipt check at 10,001 rose by 22%, 11% and 29% respectively in the short comparison. These unchanged helpers warranted a longer check.

Repeat nine pairs with `-test.bench='^BenchmarkRemoteStatusPaths$/.*/^(hit|hash|receipts)$' -test.benchtime=250ms`. Large warm reads measured 1.7446 → 1.7454 ms, hashing 1.7412 → 1.7401 ms and receipt checks 310 → 311 ns. At all three sizes each of these medians changed by less than 0.5%. All 54 candidate warm samples across both runs used 5,136 bytes and 18 allocations. The short-run variation did not persist. There is no evidence here of a meaningful warm-path speedup.

S3 synchronization at 10,001 entries measured 87.39 → 88.95 ms and 34,234,893 → 34,242,720 bytes/op, within the 5% limit. At 87,600 it measured 376.50 → 375.64 ms with a maximum candidate allocation of 296,954,792 bytes/op, below the 300,000,000-byte cap. These are elapsed times and allocation costs for the [specified workload](rc101-review/roadmap.md#r9-backup-status). The benchmark cannot establish CPU utilization on a Pi or the frequency of cache misses in a running installation.

## Repeatable qualification

On the development Mac run the following from the candidate worktree. Use the existing [analyzer versions](engineering-review/evidence.md), a separate output directory per revision and a complete Git history. The machine used Go 1.27.5 and Node 24. The project uses the npm lockfile.

```sh
mise exec -- uv run --managed-python make verify-development FRAMEWORK_PYTHON=python
mise exec -- uv run --managed-python make performance-local
mise exec -- uv run --managed-python python -B scripts/quality/baseline.py \
  --tools "$TOOLS" --base v1.5.0-rc.102 --output bin/report --with-history
uv run --managed-python python -B scripts/quality/review.py "$CONTROL/detail.json" bin/report/detail.json
git diff --check f23bdab..HEAD
```

Set `TOOLS` to the pinned analyzer directory and `CONTROL` to the full Phase 19 capture. A documentation-only head can differ from the application head. Compare the trees before attributing results to another revision.

| Local application head | Root Go passed / skipped | Root statements | Web unit | Chromium offline | Paired comparison |
| --- | ---: | ---: | ---: | ---: | --- |
| `b2654db` | 1,128 / 10 | 73.67% | 136 | 661 | Passed |
| `34c72f9` | 1,128 / 10 | 73.67% | 139 | 663 | Review required |
| `5a64c9f` | 1,130 / 10 | 73.68% | 139 | 663 | Review required |
| `554e0ee` | 1,130 / 10 | 73.65% | 142 | 663 | Passed |
| `2567bea` | 1,130 / 10 | 73.65% | 143 | 663 | Review required |
| `45cde1e` | 1,133 / 10 | 73.73% | 144 | 665 | Passed |
| `2a949d2` | 1,135 / 10 | 73.76% | 149 | 668 | Two test duplicates |
| `3928bd9` | 1,135 / 10 | 73.76% | 152 | 669 | Passed |

The two Phase 36 duplicate blocks were in the VM browser fixture. Neither appeared in the final comparison.

The application head passed `verify-development`, `verify-release` and `performance-local`. These exercised Go race tests, vet, builds, the chart, Python tools, API contracts, module conformance and offline browsers. The G1–G9 capture reported clean generation and compatibility against RC102. MCP passed 12 tests and the updater passed three. Go pass counts and statement coverage above come from the coverage capture. Repeated runs of the same test do not add to the count.

Of ten root skips, six passed separately on the same source. These were appearance publishing, PKI export, a 64 MiB TLS relay transfer, recovery with an isolated MinIO server, public Marketplace preview verification and Jellyfin package reproducibility. The preview verified revision 6. The Jellyfin test correctly refused the development Helm 3.22.1. With separately checksum-verified Helm 3.19.0 and [the locked archive](../../examples/marketplace/jellyfin/chart.lock.json), it rejected a modified chart and produced two byte-identical packages. The project tool pin stayed unchanged. The web build also reported a non-blocking warning about preserving the `use client` directive in lucide-react.

Four cluster-dependent tests were outside this local run. They cover disposable certificate retention, isolated application installation, live application planning and resource advice using a Kubernetes admission response. Pi5 endurance was measured separately after publication.

### Browser evidence

Chromium exercised the Ingress detail at 320, 390, 720, 1,440 and 5,120 px in both themes with reduced motion. All ten cases checked keyboard refresh, page width, console and network failures and zero writes. Guidepup virtual screen reader 0.38.0 ran from isolated test tooling at 390 and 1,440 px with Chromium accessibility snapshots. Verify the routing heading, then open worker evacuation review by keyboard, read the labelled confirmation and disabled primary action, type the worker name and advance the clock past expiry. Check the expiry alert, refresh action, Escape dismissal and restored focus. All four worker width and theme combinations passed with only a review request. This is a browser accessibility-tree and virtual reader test. Native VoiceOver output, physical touch devices and live host replacement remain unverified.

All 91 selected offline cases also passed in Firefox. The development Mac used the managed `pw-firefox` runner with the existing browser fixtures and a test-only launcher adapter. The sample covered DNS, Marketplace, networking, storage, virtual machines and worker maintenance. It is a subset of the Chromium suite. The browser matrix and reader exercises used separate local harnesses outside the application build.

## Hosted verification

On 1 January 2027 AEDT, [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53034436838) passed on `codex/phase-39` at [320e3eeeebc5a945082a6c6a7347384eaa9ff4ae](https://github.com/zoom-jaredallen/cluster-desk/commit/320e3eeeebc5a945082a6c6a7347384eaa9ff4ae). Only documentation changed after local application revision `3928bd9`. Every required job passed on the first run.

| Job | Runner | Evidence |
| --- | --- | --- |
| [Contracts](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53034436838/job/164218497195) | `ubuntu-24.04` | Offline suites, manifest comparison, REST compatibility, 669 Chromium cases and Go vet passed. |
| [Native AMD64](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53034436838/job/164218497803) | `ubuntu-24.04` | Chart verification, native test stage and running image checks passed. |
| [Native ARM64](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53034436838/job/164218497611) | `ubuntu-24.04-arm` | Chart verification, native test stage and running image checks passed. |
| [Developer kit AMD64](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53034436838/job/164218497604) | `ubuntu-24.04` | Offline kit build and tests passed. |
| [Developer kit ARM64](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53034436838/job/164218497634) | `ubuntu-24.04-arm` | Offline kit build and tests passed. |

Both native job logs show 152 passing web unit tests and completed Go race tests for the root and MCP modules. The [workflow](../../.github/workflows/verify.yml) ran both `Test native image` and `Verify native image` on each architecture. The latter checks the image architecture, starts a read-only container with capabilities dropped, checks health, readiness and the HTML response, and requires an unauthenticated inventory request to return 401.

The local `make suite-manifest FRAMEWORK_PYTHON=python` comparison matched 36 commands on each side. This evidence closes criterion 39 for the selected suites. The dependency review job only runs on pull requests and publication requires a release tag. Both were skipped as expected on a branch push.

## Recovery and remaining scope

- This candidate requires no storage format, public contract, chart, deployment, permission or Marketplace illustration changes. For recovery, use the retained RC102 image and chart together as described in the [deployment record](../validation.md#rc103-on-pi5).
- If a regression is discovered during integration, back out the affected feature and its caller together. Restore the previous compressor and lockfile together for an asset regression. Repeat the failed route, generated-contract comparison and delivery budgets. Never disable the regression test to accept a change.
- Keep promotion writes off. After an ambiguous confirmation, query the original operation and compare the live destination. Preserve the source before following the [whole database procedure](phase-18-verification.md#whole-database-recovery). A portable archive omits promotion history.
- Recheck the [workflow](../../.github/workflows/verify.yml) on any integration revision. Publishing an image and changing either lab are separate operations. The [RC102 Pi5 window](../candidate-qualification.md#rc102-on-pi5) is historical context for this work. Keep revision 47 as the performance baseline.
