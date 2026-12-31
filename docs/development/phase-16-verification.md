# Phase 16 · Application assessment, DNS and Longhorn

31 December 2026 AEDT · [Acceptance and recovery](rc101-review/roadmap.md#phase-16) · [Baseline and reproduction](phase-16-baseline.md)

The local code candidate is `af5bae6` on `codex/phase-16`. The parent is `630e221`. RC102 contains the parent application code. No web, SDK, OpenAPI, RBAC, chart, schema, controller or dependency changes. The labs still run RC102.

## R3 · Application assessment

[Claim decisions](../../internal/app/application_storage.go) operate on the current observation. The coordinator still controls evidence order. It collects fresh state for each pass through review and apply. No new cache or informer.

The [read contract](../../internal/app/application_storage_contract_test.go) ran before and after extraction. In three repetitions of seven cases the normalized response hashes, plan digests, first blockers and complete ordered request traces matched. Only the discovery timestamp was normalized. Cases included a retained volume, a replaced claim despite a healthy controller, quota denial, an unavailable class, a stale approval, a denied claim and delayed binding. Further fixture checks cover StatefulSet claim creation, refusing adoption even on an inconclusive read and counting repeated mounts once. Existing tests cover cancellation, review and recheck. No writes were added.

For a change exercise, a temporary overlay required 1 GiB spare capacity above the stated minimum. A claim with exactly the minimum failed the new test under the old policy. Changing just the capacity comparison in `claimResources` passed it. Only the test and domain file changed in the overlay. The extra reserve is excluded from the shipped behavior.

### Matched placement measurements

Go 1.27.5 on Darwin ARM64, M5 Max. GOMAXPROCS set to 2, CGO disabled. Compile one application test binary per revision. Run each with `-test.run='^$' -test.bench='^BenchmarkApplicationEvidenceHeavy$' -test.benchtime=30x -test.benchmem`. Alternate execution order for nine rounds, retaining every sample. Figures are medians.

| Pods | LISTs before and after | Parent → candidate ms | Change | Bytes per operation | Allocations |
| ---: | ---: | --- | ---: | --- | --- |
| 500 | 2 | 4.177 → 4.153 | −0.59% | 749,446 → 749,177 | 4,322 → 4,322 |
| 501 | 3 | 4.077 → 4.138 | +1.50% | 777,023 → 776,928 | 4,415 → 4,414 |

Both pass the 10% limit. The 500 Pod range was 4.047–4.431 ms for the parent and 4.077–4.486 ms for the candidate. At 501 it was 4.034–4.512 and 4.001–4.448 ms respectively. The ranges overlap. No speedup claim. RC101 remains [historical evidence](rc101-review/evidence.md).

## R6 · DNS operations

The same nine method and path pairs use independent DNS and setup grant stores. [Read handlers](../../internal/app/dns_reads.go) preserve scoped projections. [Review and apply](../../internal/app/dns_changes.go) retain authorization, decode order, actor and confirmation checks, one-time redemption, fresh evidence, digest comparison and audit scope. Both setup aliases remain covered.

The [route fixtures](../../internal/app/dns_operations_test.go) freeze the ordered registry, zone, Service, CoreDNS configuration, Deployment and access review requests. Concurrent redemption returned 200 and 409 with exactly one provider mutation. Wrong actor, revoked role, wrong confirmation, replay, expired grants and a switch to Git did not authorize a direct write. The Git preview issued no ticket. Tests include malformed requests, missing provider, an expired resolver deadline, the 60-lookup limit and reset. The focused race run passed all 55 top-level DNS and route cases.

## R7 · Longhorn recovery

[Recovery planning](../../internal/app/longhorn_recovery.go) checks target references and stages the dependency versions and admission callback separately. The caller sees the new plan only on success. [Controller fixtures](../../internal/app/longhorn_recovery_test.go) compare exact manager payloads, native delete preconditions and request order for target create, update, sync and delete, volume sync and delete, backup restore, standby, reveal and delete. Each has a denial. Native deletion still requires preview admission. No whole-resource update discards unknown fields.

**Behavior correction.** The previous planner accepted ten invalid combinations across restore, standby and reveal. It also left review versions or an admission callback on rejected plans. All 23 rejection checks now pass. A completed backup with size must identify the selected point, volume and configured target before disclosure or recovery. One optional trailing slash is allowed. Missing, different or unrecognized store locations require administrator verification. The target URL is read from the existing target response. Errors omit private locations. A target version change between review and confirmation invalidates the action. The journal restart test prevents repeating an interrupted restore.

## Verification

| Operation family | Parent statements hit | Candidate statements hit | Coordinator cognitive complexity | Largest new helper |
| --- | ---: | ---: | --- | ---: |
| Assessment and claim predicates | 165/252 (65.5%) | 217/269 (80.7%) | 200 → 98 | 19 |
| DNS registration and operation handlers | 50/133 (37.6%) | 113/140 (80.7%) | 184 → 0 | 20 |
| Longhorn resolver and target checks | 70/155 (45.2%) | 111/180 (61.7%) | 166 → 129 | 17 |

Use statement counts in the application package profile from the same Go toolchain. Include moved helpers on both sides. For assessment include the three existing claim predicates. For Longhorn include the original availability check.

The application package passed 836 top-level tests with seven opt-in skips and 75.0% statement coverage, up from 827 passes and 74.5%. Skips covered appearance, isolated installation, live planning, MinIO, PKI export, advice admission and relay upload. The focused race selection passed 225 top-level tests with three live fixture skips before the final stale-target test was added.

The combined `make verify-development FRAMEWORK_PYTHON=python` run at `af5bae6` passed, including the stale-target regression under race, vet, chart checks, contract generation, build, 131 web unit tests, seven fixtures, 654 Chromium cases, the certificate and developer checks and four viewer SDK tests. Browser coverage included DNS review conflicts and confirmation, Longhorn recovery and gateway errors, Marketplace setup and Discover. `make performance-local` passed. Firefox and assistive technology checks were omitted because the diff has no UI changes.

The G1–G9 report compared clean candidate code with the Phase 15 report at `d38364f`. No new duplicate or over-budget complexity findings. Functions above 50 cognitive points fell from 123 to 122 and above 50 cyclomatic points from 62 to 61. Unused web bindings remained zero. Client generation and compatibility against RC102 passed. The root module passed 1,120 tests with ten optional skips and 73.61% coverage, up from 73.24%. MCP and updater passed 12 and three respectively with unchanged coverage. Dashboard used 148,648 bytes in six requests. A single 5,000-host sample showed 23.5 ms p95 versus 21.5 ms previously. This is a smoke check only. No frontend performance claim.

To reproduce, run the [parent commands](phase-16-baseline.md#reproduction) at both revisions, including the same cover exclusions. Run the combined suite and performance target sequentially. Generate the quality report with `scripts/quality/baseline.py --tools <pinned-tools> --base v1.5.0-rc.102 --output bin/report --with-history`. Use `scripts/quality/review.py` with the two private detail reports. The hosted history in that report describes main. Phase 16 remains local.

## Integration and recovery

Keep the [43-criterion score](rc101-review/README.md#scorecard) at 81.8/100 pending wider review. Three coordinators improved and the DNS authorization path now has repeatable coverage. Two coordinators still exceed 50 points and unchanged areas retain their previous evidence. Check hosted results on the exact proposed merge before release. No Phase 16 deployment or live restore was attempted. A future runtime candidate needs separate Pi5 endurance qualification. RC102 measurements apply only to Phase 15.

Revert the affected extraction and its caller together. Keep the safety checks on backup identity and private locations and retain the characterization cases. Invalidate uncertain reviews, then check resource identity and task receipts before attempting another operation. Never retry a submitted restore, DNS mutation or delete automatically.
