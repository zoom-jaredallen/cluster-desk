# Phase 14 · Backup inventory and table performance

31 December 2026 AEDT · [Plan](phase-14-plan.md) · [Change exercises](phase-14-exercises.md) · [Scorecard](engineering-review/scorecard.md)

The integrated application at `d90bb6e` starts from `0cdc975` (Phase 13). RC99 at `1a4df30` is the second control. The independent review covered the complete application diff. It found one measurement problem. A median could hide a warm poll above the limit. The [regression](../../scripts/quality/test_paired.py) failed before `fd9d14d` changed the comparison to inspect each observation. The application and measurement workload were unchanged.

## R6 · Remote backup inventory

[The SDK adapter](../../internal/app/desk_s3.go) builds a single map keyed by archive name, replacing a growing slice, duplicate set and second map. Only a truncated first page can use the previous ownership count as a capacity hint, capped at the existing 100 pages of 1,000 objects. The hint conveys no authority. Every page still goes through SDK decoding and scope, token, count, duplicate and metadata validation. Invalid dates participate in duplicate checks before [reconciliation](../../internal/app/desk_remote.go) excludes them.

**Failure first.** When cancellation coincided with a successful final page and there were no local files, the old backfill loop missed cancellation. The [ownership regression](../../internal/app/desk_capacity_test.go) failed before the fix. A cancelled listing now stops before the status or ownership transition. Malformed and repeated pages, interrupted XML, out-of-scope keys, duplicates with different tags and invalid dates cannot supply deletion evidence. Overflow still allows conditional creation of new objects while pausing retention and verification. The previous journal and permission model are unchanged.

The [TLS benchmark](../../internal/app/desk_remote_benchmark_test.go) verifies that the temporary upload receipt is durable before download and folded into the final journal. The [recovery cases](../../internal/app/desk_remote_test.go) include restart, destination changes, foreign objects, replacement tags and conditional retention. A separate [MinIO run](../../scripts/test-minio.sh) on loopback TLS passed creation, rejected overwrite and stale delete, exact downloaded bytes, scheduled recovery, retention and fresh installation. It used the official Go module at `9e49d5e7a648`, built outside the project without a dependency change.

### Allocation and operations

Nine rotating rounds per revision, three forced syncs per observation. Values are medians. The remote benchmark and the settings and managed workload fixtures were unchanged across the three builds.

| Allocated bytes per sync | RC99 | Phase 13 | Phase 14 | Change from parent |
| --- | ---: | ---: | ---: | ---: |
| 10,001 objects | 38,243,882 | 38,241,320 | 34,242,074 | −10.46% |
| 87,600 objects | 333,365,208 | 333,370,314 | 296,946,602 | −10.93% |

The large case finished 3,053,398 bytes below the trial limit. Large-sync median elapsed time was 417.6 → 420.5 ms. All 27 candidate warm remote poll results (three sizes in each round) held at 18 allocations per poll. Managed workload queries still made 60 lists across all kinds and 10 for Deployment.

Separate diagnostic runs used five alternating parent and candidate pairs on the same Mac. An uncommitted test overlay sampled Go HeapAlloc after forced collection before and after each pass, every tenth LIST, at PUT and at GET. A state transaction wrapper counted logical value bytes. These measurements include the fixture. Forced collection perturbs allocation and latency, so these samples are separate from the uninstrumented gate.

| Objects | Median sampled peak live bytes, parent → candidate | Final live bytes | Logical bytes written per pass, both | LIST / PUT / GET, both |
| ---: | ---: | ---: | ---: | ---: |
| 10,001 | 11,896,544 → 11,634,880 | 8,660,704 → 8,664,296 | 1,042,573 | 11 / 1 / 1 |
| 87,600 | 69,404,704 → 67,300,904 | 43,479,880 → 43,478,872 | 8,957,671 | 88 / 1 / 1 |

Every pass used two state transactions, two value puts and one receipt removal. No extra persistent index or write was introduced. These are sampled values, with no claim about absolute heap peaks, RSS or physical disk writes. Median process CPU for three syncs including fixture setup was 0.17 → 0.17 seconds for the small case and 1.29 → 1.31 seconds for the large case. The large ranges overlapped (1.21–1.50 and 1.20–1.45 seconds). The evidence supports an allocation saving. CPU savings remain unproven.

## R9 · Resource tables

The [picker](../../web/src/resource-table.tsx) normalizes the query once while open. A blank query reuses all options. Nonblank matching still searches every label. The [Dashboard](../../web/src/dashboard.tsx) pilot uses stable projections only for bound storage, where inventory refresh replaces the array and projections depend on row values alone.

[Chromium tests](../../web/tests/offline/table-filter.suite.mjs) at 1440 light and 390 dark measured 5,000 distinct options. The parent failed the new zero-work assertions. An independent reproduction also showed Enter activating the newly refocused trigger after selection. Only the single-match, non-composing Enter path now prevents the default activation. IME, Escape, focus return, paging, retained selection after removal, totals, refresh and hidden views passed.

| Matching conversions | Parent | Candidate |
| --- | ---: | ---: |
| Cold mount, two renders | 10,000 | 0 |
| Closed rerender | 5,000 | 0 |
| Newly opened, blank or next page, each | 5,000 | 0 |
| Nonblank search | 5,000 | 5,000 |

Each open blank page still displays ten labels. On one off-page storage row, paging and repeat search each fell from one claim read to zero. Sorting and first search retained one read. Replacement with the same number of rows refreshed order, results and totals. A disposable 1,000-class test used WeakRefs and forced collection every third refresh across 12 replacements. Both builds retained the initial and current snapshots without accumulating prior snapshots. No general heap saving is assumed.

### Dashboard and Marketplace

The 4× CPU Dashboard fixture measures input to the second animation frame, excluding two warmups. Each cell below shows the median p50 / median p95 in milliseconds across nine runs of 20 inputs. The 5,000-host p95 stayed within the 10% tolerance against both controls. Candidate p95 observations ranged from 20.3 to 28.1 ms. These are local fixture results, with concurrent offline tests on the host. They do not establish a live speedup.

| Hosts | RC99 | Phase 13 | Phase 14 |
| ---: | ---: | ---: | ---: |
| 100 | 18.1 / 21.3 | 19.2 / 21.4 | 19.3 / 21.5 |
| 1,000 | 17.9 / 21.4 | 19.1 / 21.7 | 19.5 / 22.0 |
| 5,000 | 19.6 / 21.9 | 18.5 / 22.2 | 18.7 / 21.3 |

| Route | Phase 13 gzip bytes | Phase 14 gzip bytes | Limit | JS and CSS requests |
| --- | ---: | ---: | ---: | ---: |
| Dashboard | 148,637 | 148,650 | 150,000 | 6 |
| Fallback Discover | 167,997 | 167,997 | 205,000 | 15 |
| Signed Discover | 176,098 | 176,092 | 215,000 | 21 |
| Installed | 184,501 | 184,492 | 225,000 | 24 |

All twelve signed and fallback Discover PNGs matched the parent byte for byte at 390, 1440 and 2880 CSS pixels in both themes. Cold VM delivery used 249,859 bytes across 26 files, only 141 bytes below its limit. Certificates used 204,515 bytes across nine files against 205,000.

## Checkpoint

| Check | Parent | Phase 14 result |
| --- | --- | --- |
| Weighted assessment | 80.4 | 81.8 out of 100. Projection of 84.7 unmet |
| Unused TypeScript diagnostics | 0 | 0 |
| Offline topologies | Six and seven Pods | Both retained |
| Offline suite parity | 36 commands | Same 36 commands, new cases discovered |
| Shell policy and runner | One policy entry, zero runner edits | [Repeated on all three builds](phase-14-exercises.md) |
| Delivery and recovery | One count per failure, one scan for eight claims | Retained in race-enabled tests |
| Dashboard and largest remote sync | 148,637 B and 333.37 MB/op | 148,650 B and 296.95 MB/op |
| Revision, reviewer, date | `0cdc975` | `d90bb6e`, Codex and independent reviewer, 31 December 2026 AEDT |
| Exceptions and recovery | RC100 | See limits below. Pre-phase point `0cdc975` |

### Quality gates

- **G1–G3.** No unused bindings. The 19 public-client reachability candidates remain advisory. Five production and 27 test clone matches, no new fingerprints. No new or increased scores above 30 in either Go analyzer or the TypeScript check. Go cyclomatic counts above 50 stayed at 62. TypeScript counts above 30 stayed at 109.
- **G4–G5.** All matched comparisons above passed, including a replay of the raw samples with the per-observation warm-poll check. The list, write and receipt checks are separate from browser timings.
- **G6–G8.** Clean OpenAPI and TypeScript generation and RC99 compatibility. No changed grants, dependencies, schemas, route registrations or storage formats. Root Go statement coverage went from 73.18% to 73.19% (1,099 top-level passes, ten optional skips in coverage). MCP stayed at 79.05% and updater at 67.88%. Node line, branch and function coverage held at 93.13%, 87.91% and 87.92% for the TypeScript unit subset, excluding JSX. No web runtime cycles. One additional type-only edge, unchanged 78 dynamic edges and 31 root Go packages.
- **G9.** The last ten successful main pushes through `0cdc975` were first attempts. Median contracts time was 1,298 seconds with 1,247 in Chromium. Nine reported a restored Go cache, one unknown. The subsequent [Phase 14 push](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52875153753) passed in 1,365 seconds for contracts and 1,296 for Chromium. [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52875152014) and [signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52875153773) passed.

### Reproduce and recover

Run from clean worktrees with [managed tooling](testing.md#local-checks). This run used macOS ARM64, Go 1.27.5, Node 24.24.0, Python 3.14.11 and Chrome 159.0.8154.113. Use disposable local checkouts for the [paired comparison](../../scripts/quality/paired.py). It reinstalls web dependencies and builds each checkout, using one browser fixture for all revisions. Keep the output outside the worktrees. Inspect both the review lists and the samples. Timing is advisory. Use the [Phase 13 procedure](phase-13-verification.md#reproduce-and-recover) for the static and coverage comparison.

```sh
export MISE_NODE_VERSION=24
mise exec -- uv run --managed-python make verify-development FRAMEWORK_PYTHON=python
mise exec -- uv run --managed-python python -B scripts/quality/paired.py "$PHASE13" "$RC99" --count 9 > "$OUT/paired.json"
MINIO_BIN="$DISPOSABLE_MINIO" uv run --managed-python bash scripts/test-minio.sh
```

**Verification.** `make verify-development` passed at `d90bb6e`. Go race tests, vet, updater, contracts, SDK generation, Helm and module checks passed. The suite ran 210 Python tests, 131 web unit tests, seven offline fixture checks, 654 Chromium cases, three TypeScript SDK cases and one each for the certificate and developer browser checks. The subsequent framework run included the additional warm-poll regression (19 quality cases). Type checking and the macOS ARM64 application build passed.

A separate focused race run passed all 32 top-level tests, including the single-scan and failed-delivery assertions, appearance publishing, certificate export and a 64 MiB TLS upload. MinIO passed separately. The remaining opt-in tests need a pinned Jellyfin archive, a public registry, disposable certificates, application planning and installation fixtures or an admission fixture. Firefox and live cluster checks were outside this local qualification.

The [review score](engineering-review/scorecard.md#phase-14-assessment) is judgment. The measured exit conditions passed. After local qualification, [RC101](../validation.md#rc101-on-pi5-and-kubelab) was published and deployed. See [the two-hour comparison](../candidate-qualification.md#rc101-on-pi5-and-kubelab) for live results. No performance claim transfers to live ARM64 or AMD64 clusters from this Mac.

For local recovery revert the storage pilot (`d90bb6e`) and picker (`3f051c2`) separately. Revert the backup adapter and reconciliation together (`5b39ce2`), preserving the cancellation guard and its regression test. Preserve the journal, recovery key and upload receipts. No data migration is required.
