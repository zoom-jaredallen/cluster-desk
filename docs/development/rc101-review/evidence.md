# RC101 evidence and reproduction

[Review](README.md) · [Phases 15–18](roadmap.md) · [RC101 qualification](../../candidate-qualification.md#rc101-on-pi5-and-kubelab)

## Baseline

A clean checkout of `6501bbd` on an Apple M5 Max produced the figures below. The later `5fa5036` commit records the release. Analysis covered 791 production files, 498 test files and three generated files used only in dependency analysis. This is a repository-wide scan with targeted manual review of the ten proposed changes. The lab results come from the release qualification. All additional experiments used synthetic data locally.

Go 1.27.5, Node 24.24.0, npm 11.21.3, Chrome 159.0.8154.113 and Python 3.14.11. The repository pins analysis tools separately from runtime dependencies. Use a clean worktree with both tags fetched, the pinned oasdiff on PATH and an authenticated GitHub CLI for history.

```sh
(cd web && mise exec -- npm ci)
mise exec -- sh scripts/quality/install.sh bin/analysis
mise exec -- uv run --managed-python python -B scripts/quality/baseline.py \
  --tools bin/analysis --base v1.5.0-rc.100 --output bin/report --with-history
go tool cover -func bin/report/root.cover
(cd web && mise exec -- node --test --test-name-pattern='^cold VM delivery|^bundled certificates' tests/browser.test.mjs)
GOMAXPROCS=2 CGO_ENABLED=0 go test -p 1 -run '^$' -benchmem -benchtime=3x -count=5 \
  -bench '^Benchmark(StorageCapacityHTTP|StorageCapacityRetention|ApplicationEvidencePages|ApplicationEvidenceHeavy|ManagedWorkloads)$' ./internal/app
```

Set `CHROME_BIN` to the local Chrome executable. The [baseline](../../../scripts/quality/baseline.py) builds the embedded web assets before Go tests. Retain raw reports locally. Compare a saved Phase 14 detail file to the new one with [review.py](../../../scripts/quality/review.py). History moves with main. Keep the original ten-run sample for comparisons.

| Gate | RC101 result |
| --- | --- |
| G1 · Unused code | Zero unused web bindings. 19 Go client symbols flagged for review, including public methods and their helpers. Static reachability cannot establish external use. |
| G2 · Duplication | Five production matches and 27 test matches at six lines and 80 tokens. No new fingerprint versus the Phase 14 profile. |
| G3 · Complexity | 62 Go functions above 50 cyclomatic points, 123 above 50 cognitive points and 46 web functions above 50 on the project approximation. No new complexity finding versus Phase 14. The metrics use different scales. |
| G4 · Delivery | All four route budgets and both additional cold checks passed. See below. |
| G5 · Runtime | Three 3-iteration samples per baseline case. Large remote sync median 296,877,605 B/op. Warm status at 87,600 entries used 5,136 B/op and 18 allocations. |
| G6 · Contracts | Generated API and TypeScript outputs clean. REST compatibility with RC100 passed. |
| G7 · Tests | Top-level Go results and statement coverage were 1,099 passed and 10 skipped at 73.19% in root, 12 passed at 79.05% in MCP, three passed at 67.88% in updater. |
| G8 · Dependencies | 31 Go packages and 264 web files in the graph. 920 static, 78 dynamic and 251 type edges in web. No runtime cycle members reported. |
| G9 · Hosted time | Ten successful main runs, median contracts job 1,346 s and Chromium step 1,268.5 s. [RC101](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52878433485) took 1,367 s and 1,299 s respectively. These intervals overlap. |

## Frontend

The [route budgets](../performance-budgets.md) and [cold lifecycle tests](../../../web/tests/offline/shell-lifecycle.suite.mjs) count compressed local scripts and styles. They exclude API payloads and external assets.

| Route | Gzip bytes | Limit | Spare | Files |
| --- | ---: | ---: | ---: | ---: |
| Dashboard | 148,651 | 150,000 | 1,349 | 6 |
| Fallback Discover | 168,005 | 205,000 | 36,995 | 15 |
| Signed Discover | 176,102 | 215,000 | 38,898 | 21 |
| Installed | 184,504 | 225,000 | 40,496 | 24 |
| Virtual machines | 249,868 | 250,000 | 132 | 26 |
| Certificates | 204,519 | 205,000 | 481 | 9 |

The Dashboard profile at 100, 1,000 and 5,000 hosts returned p95 of 21.5, 22.6 and 22.5 ms respectively, with 44 commits per case. This single throttled sample supports preserving the existing approach. Use matched runs for any speed claim.

[Console](../../../web/src/main.tsx) scored 440 on the web approximation. DNS, Ingress and LoadBalancer appear separately in detail naming, navigation, inventory suppression, breadcrumbs and rendering. [Operations routes](../../../web/src/console-routes.ts) already have a policy seam. [CreateVM](../../../web/src/create-vm.tsx) scored 144. In particular, lines 154–249 combine disk eligibility, topology and profile decisions with hooks and change handling. Evacuation scored 131 and Marketplace setup 119. A VM placement change offers a bounded exercise with [existing replacement and boot tests](../../../web/tests/offline/vm-builder.suite.mjs).

## Server decisions

| Function | Cognitive points | Covered statements | Why inspect it |
| --- | ---: | ---: | --- |
| [assessApplication](../../../internal/app/application_evidence.go) | 200 | 64.6% | Approval, live evidence, early exits and identity digests share a coordinator |
| [registerDNS](../../../internal/app/dns.go) | 184 | 37.6% | Registration includes the request handler, scoped reads, ticket issue and apply |
| [platform](../../../internal/app/platform.go) | 174 | 73.0% | Broad switch with better exercised paths than DNS and storage. Revisit after those two pilots |
| [lhPlan.resolve](../../../internal/app/longhorn_change.go) | 166 | 42.9% | Backup reveal, restore and deletion share mutable plan fields |
| [dnsSetup](../../../internal/app/dns_setup.go) | 163 | 58.6% | Setup and package lifecycle have their own review state. Keep them separate from record grants |

Coverage is from `go tool cover` on the root profile. It counts executed statements, including closures, and says little about combinations of permissions or stale evidence. For example, [ListPage](../../../internal/kube/clients.go) reached 91.7% and [decodeCustomPage](../../../internal/modules/custom_page.go) 90.0% despite both observations below.

## Local probes

Recreate each in a temporary Go test using `go test -overlay`. These are review experiments. Add durable regression cases before changing behavior.

1. With the [page test transport](../../../internal/kube/page_test.go), request `review.example/v1`, resource `examples`, namespace `lab` and limit 100. Supply `other.example/v2`, kind `DifferentList` and one named row. The low-level reader returned one row and a nil error. It checks only that the extension kind is nonempty.
2. Decode a custom `review.example/v1`, `ExampleList` with continue token `next` and one named row. Set `spec.replicas` to the number 1 and then the string `"one"`. The typed path retained the envelope. The exact-key fallback preserved the row and cursor but returned empty kind and version. The [viewer](../../../internal/modules/reader.go) separately checks discovery and namespace. Neither probe demonstrated an authorization bypass.
3. Reuse [statusFixture](../../../internal/app/settings_performance_test.go), prime the summary once and compare untouched polls with clearing only `d.remote.summary.Store(nil)` before each call. Check count and error every time. Use five samples of five calls with two Go processors. This forces a decode without adding network traffic or simulating disk failure.

| Owned entries | Warm B/op | Forced miss B/op | Warm median | Miss median |
| ---: | ---: | ---: | ---: | ---: |
| 100 | 5,136 | 31,336 | 0.016 ms | 0.087 ms |
| 10,001 | 5,136 | 1,968,321 | 0.256 ms | 2.359 ms |
| 87,600 | 5,136 | 16,118,944 | 1.813 ms | 14.299 ms |

[remoteStatus](../../../internal/app/desk_remote.go) hashes the committed bytes on every hit. A changed revision or a restart requires decoding the journal. Production miss frequency remains unknown. B/op measures cumulative allocations per operation. It cannot predict resident memory.

The five-sample benchmarks above measured 30,664,341 B/op for [capacity HTTP](../../../internal/app/storage_core_test.go) and 0.6963 MiB retained in the separate 2,000-claim, 2,000-volume projection test. The [heavy placement fixture](../../../internal/app/application_evidence_pages_test.go) used 748,890 B/op and two LISTs at 500 Pods, 782,320 and three at 501. Managed reads used 60 calls with one or two workers and ten in Deployment-only mode. Faster parallel fixture responses alone cannot justify more upstream load.

## Promotion history

The [journal test](../../../internal/app/promotion_journal_test.go) passed unchanged. A burst of 500 apply/reverse pairs encountered the expected [128-active-review limit](../../../internal/app/promotion_review.go) with HTTP 429. To isolate persisted history, repeat with `f.restart()` before each new batch of 50 pairs, reopening the same disposable database nine times. Require 1,000 verified writes, check the oldest and newest operation 25 times each and compare the journal hash, key count, database length and write count before and after reads. That run passed.

| Operations | Journal keys including heads | Logical bytes | Database file |
| ---: | ---: | ---: | ---: |
| 0 | 0 | 0 | 128 KiB |
| 10 | 20 | 45,920 | 256 KiB |
| 100 | 200 | 459,813 | 1 MiB |
| 500 | 1,000 | 2,301,897 | 8 MiB |
| 1,000 | 2,000 | 4,605,008 | 16 MiB |

These file lengths include database allocation and other state. They do not measure physical writes. The fixture used one workload with reversals. Per-operation sizes vary. [Existing guidance](../../multi-cluster-management.md) promises local receipts with no automatic expiry. [Portable backups](../../../internal/state/store.go) omit the metadata bucket. Neither lab enabled promotion writes for this experiment.

## Release and limits

[RC101](../../validation.md#rc101-on-pi5-and-kubelab), [RC100](../../validation.md#rc100-on-pi5-and-kubelab), [RC99](../../validation.md#rc99-on-pi5-and-kubelab) and the [RC98 review](../rc98-post-release-review.md) document intermediate Kubelab revisions 198, 196, 194 and 192 respectively. Both pins changed in one commit each time. The [GitRepository](https://github.com/zoom-jaredallen/kubelab/blob/7f4f5e53df2401222a56d4a77f8210f3a18cc45b/clusters/k3s-radxa-cluster/apps/cluster-desk/gitrepository.yaml) retains the same source name while the [HelmRelease](https://github.com/zoom-jaredallen/kubelab/blob/7f4f5e53df2401222a56d4a77f8210f3a18cc45b/clusters/k3s-radxa-cluster/apps/cluster-desk/helmrelease.yaml) changes image. Independent reconciliation is consistent with these observations. Verify the proposed ordering under delay before relying on it.

The [two-hour private Pi5 run](../../candidate-qualification.md#rc101-on-pi5-and-kubelab) measured 0.674 mCPU mean and 63.523 MiB peak working set, with median growth of −0.463 MiB. Browser step p95 went from 69 to 73 ms versus private RC100. Scoped workload p95 rose from 48 to 57 ms. The shorter diagnostic changed cache timing. Repeat the original cadence before attributing a regression or claiming an improvement. Public ARM64 deployments received smoke checks. AMD64 was built and checked in CI.

The review did not repeat the full release suite, Firefox, external services, live writes or assistive technology checks. The ten skipped root Go tests cover application reproduction, certificate retention, public preview, appearance, isolated installation, live planning, MinIO recovery, PKI export, advice admission and volume relay. Treat external, destructive and live qualification as separate from the synthetic results.
