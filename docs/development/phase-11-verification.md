# Phase 11 · Reproducible verification

**30 December 2026 · Local implementation on `codex/phase-11` from [ca60388](https://github.com/zoom-jaredallen/cluster-desk/commit/ca603885853be6b1d968474eb98b46db00873a42).** [Plan](engineering-review/roadmap.md#phase-11--make-results-reproducible) · [Findings](engineering-review/findings.md) · [Measured summary](phase-11-baseline.json) · [Operating instructions](testing.md)

## Decision

The next console refactor needs the same check coverage locally and in CI, a repeatable comparison with Pi revision 47 and a known source and performance baseline. Phase 11 changes verification tooling and removes seven unused TypeScript bindings. It leaves live installations, credentials, APIs, permissions, persisted records, Quickstart and Discover behavior unchanged. The native test image gains Python. The runtime image still copies from the build stage.

The work was split among offline verification, observer validation and static analysis in isolated worktrees. The integrator owned the web patch, measured baseline, workflow integration and documentation. Reviewers cross-checked the suite wiring and observer independently. This record describes pre-merge verification only. Check GitHub Actions on the integrated revision for remote results.

## Acceptance

| Requirement | Evidence | Result |
| --- | --- | --- |
| R3 · Same portable checks | `make suite-manifest` expands local recipes and the shared CI targets plus the native Docker commands. Both list 35 unique commands with zero differences. Compare the same command set across platform jobs, counting each architecture-independent command once. | Passed locally |
| R3 · Detect failures | Five disposable failure injections each ran through `verify-development` and CI's `verify-offline`. All ten stopped at the injected Marketplace, endurance, Helm rejection, updater test or updater vet command. Mutating a workflow step to skip, tolerate failure or disappear and removing test-stage Python also fail the guard. | Passed |
| R5 · Supported topologies | 14 offline tests with independent six- and seven-Pod manifests. Each complete window requires 241 samples, 25 pairs of probes and 20 live authenticated cycles. Verify the exact identity and build before evaluating observations. | Passed |
| R5 · Reject incomplete or unsafe evidence | Negative fixtures cover missing or duplicated Pods, replacement, restart, reboot, changed claim, mismatch even when all observations agree, wrong revision, late probes, gaps, counter reset, unauthorized or absent activity, bad timings, resource pressure, malformed records and growth over 16 MiB. | Passed |
| R5 · Replay retained windows | Sanitized copies of revisions 47 and 48 reproduced all legacy verdict fields with 595 and 593 browser reads. The old preflights did not retain every required identifier. These replays use anonymized historical baseline IDs solely to check compatibility. Only synthetic evidence was available for six Pods. | Compatible. No new qualification |
| Unused bindings | The stricter compiler reproduced seven diagnostics before cleanup and zero afterwards. Imports still load their modules. The route destructure dropped only the unused tab. The normal TypeScript build now enforces both unused checks. | Passed |
| Nine quality measurements | See the table below. Hard limits remain unchanged. No generated contract, chart, RBAC or database changes. | Collected locally |

## Verification record

The local machine ran the verification groups individually, with the long Chromium suite running alongside independent checks. A separate worktree repeated the offline and chart targets and generated the baseline. Every non-documentation source file in that copy matched the integrated diff. The browser runner was already in progress when opt-in instrumentation landed. Separate runs exercised the updated performance fixtures, including both themes at 390 and 1,440 pixels.

| Check | Result |
| --- | --- |
| Shared verification | 203 Python tests passed, including 34 Marketplace, 14 endurance, 14 development, 8 performance and 11 quality-analysis tests. Handbook, SDK register, module conformance, Helm lint, rendering, updater negative cases and REST compatibility passed |
| Suite manifest | macOS GNU Make 3.81 and isolated Linux ARM64 GNU Make 4.4.1 passed parity and failure tests. Both workflows passed actionlint 1.7.12 |
| Go | Root and MCP race tests passed on macOS ARM64 and the Linux ARM64 Docker test stage. All three modules passed vet. The updater passed its three tests. The real inherited-socket installer protocol also passed separately under the race detector |
| Coverage run | 1,083 root, 12 MCP and 3 updater top-level tests passed. Ten opt-in root tests skipped. Three of those passed separately with isolated fixtures for appearance publication, certificate export and a 16 MiB upload relay |
| Web | Production build, strict unused checks, 109 unit tests, three SDK viewer cases, 641 main Chromium cases, one certificate platform case and one developer preview case passed. The focused run separately passed nine budget, profile and responsive cases |
| Report tooling | The weekly command and the full baseline command ran locally with freshly installed pinned tools. JavaScript fixtures covered fingerprint stability, import kinds and nested branch counts |

**Limits.** The seven opt-in cases left out require a pinned Jellyfin chart, external registry, disposable cert-manager and application fixtures, a disposable MinIO service or a K3s admission rehearsal. No remote action was dispatched. The new scheduled job cannot be observed until it runs on GitHub. Native AMD64, Firefox, a live cluster and a new two-hour Pi run were outside this verification. Existing release and live qualification requirements remain in force.

## Quality measurements

The [baseline JSON](phase-11-baseline.json) preserves tool versions, reviewed Git parent, the edited source digest, individual clone fingerprints, repeated benchmark samples, per-module statement counts and CI run IDs. The parent alone cannot identify uncommitted edits. The digest covers the analyzer input paths and their bytes. Record the merged SHA separately during release qualification. Never replace the reviewed baseline automatically.

| Gate | Observation | Disposition |
| --- | --- | --- |
| G1 · Reachability | Strict TS checked seven diagnostics down to zero. Go deadcode with tests found 19 API client candidates and zero in both nested modules. | TS enforced. Kept the public methods and supporting helpers for external consumers. Weekly review only for Go |
| G2 · Clones | Six production and 27 test matches using six lines and 80 tokens. A second static run matched every fingerprint. | Report only. Overlap and deliberate adapter similarities need human review |
| G3 · Complexity | 63 Go functions over 50 cyclomatic, 321 over 30 cognitive and 109 TS function bodies over 30 branch points. | Store symbols privately. Track changed behavior before setting blocking thresholds |
| G4 · Bundles and rendering | Dashboard 148,481 of 150,000 gzip bytes. Discover fallback 167,827 of 205,000, signed 175,925 of 215,000 and Installed 184,330 of 225,000. At 100/1,000/5,000 hosts the 4× input p95 was 21.1/20.8/21.3 ms with 44 observed root commits in each fixture. | All four budgets pass. Only 1,519 bytes of Dashboard headroom. Do not claim speedup from a single run |
| G5 · Allocation and calls | Median 5,136 bytes and 18 allocations per warm remote poll across all three sizes. Managed 60 lists for all kinds, 10 for Deployment. Forced remote sync 38,146,677 and 333,326,709 B/op at 10,001 and 87,600 objects. | Reference only. No allocation optimization in this phase |
| G6 · Contracts | Go, web and SDK TypeScript generation checks passed. oasdiff 1.41.0 against RC99 commit 1a4df30 passed. | Enforced. No generated diff |
| G7 · Coverage | Root 73.08%, MCP 79.05%, updater 67.88%. Retained module profiles and top-level test counts. | Keep module baselines separate. Browser counts do not imply TS line coverage |
| G8 · Architecture | 31 root Go packages, 61 local edges. 260 web files, 911 static, 247 explicit type and 78 dynamic relative edges. Zero detected static web cycle members. | Same graph on second scan. Import directions below |
| G9 · CI time | Ten successful main pushes ending at ca60388. Ubuntu 24.04, ten Go cache restores, nine first attempts and one second attempt. Median contracts job 1,281.5 s, including a median 1,238.5 s Chromium step. | Historical sample only. Compare like jobs after integration. Vet, Helm, updater and fixture coverage affect job duration |

Two independent invocations of the static checks produced identical G1, G2, G3 and G8 summaries and source digest. The [RC99 review](engineering-review/evidence.md) gives the earlier context. The new render counter includes the full interval around the 22 interactions. The earlier temporary hook started at the first input event. Treat this fixture as the reference for future commit counts.

The six [change exercises](engineering-review/evidence.md#repeatable-change-exercises) remain fixed for later comparisons. Keep new viewer, Marketplace entry, workload action, settings outcome, scoped API and optional-controller exercises comparable. Count manual cross-domain edits separately from tests, configuration, documentation and generated clients. No Phase 11 productivity gain is asserted.

### Architecture boundary for the next comparison

Keep shell imports of optional features lazy. Pure domain code must stay independent of rendering, HTTP and credential handling. Web and SDK code consume generated contracts. Server handlers delegate Kubernetes transport to scoped adapters, with authorization on the server. Preserve the optional-controller boundary and the [client register](clients.md). The detailed graph records observed edges for review. Presence in the graph alone does not grant approval for future imports. Phase 12 can enforce new-cycle and eager-import checks after comparing the same compiler and source set.

## Reproduce

Use an isolated checkout and the [managed toolchain](testing.md#local-checks). Supply the pinned oasdiff binary on PATH. The commands below use a new directory under ignored `bin/`. Keep full coverage profiles, analyzer details and console output private. The checked-in summary contains counts, names, paths and timings only.

```sh
export MISE_NODE_VERSION=24
export PATH="$PWD/bin/tools:$PATH"
mise exec -- uv run --managed-python make verify-development FRAMEWORK_PYTHON=python
mise exec -- sh scripts/quality/install.sh bin/analysis
mise exec -- uv run --managed-python python -B scripts/quality/baseline.py \
  --tools bin/analysis --base v1.5.0-rc.99 --output bin/phase11-review --with-history
```

The first target uses the lockfile and builds the web assets. Run `make web` first if collecting measurements on their own. Use the wrappers above on the development Mac. The baseline command rebuilds the production UI, checks both generators and the REST comparison, runs the instrumented browser fixtures, Go coverage and benchmarks, then invokes the static tools. Select the actual earlier published revision for future comparisons. Explicit `--with-history` uses an authenticated read-only GitHub CLI to obtain the latest ten successful main pushes. It processes cache indicators in memory and stores no job logs. Omit the option for offline work and record G9 as pending. The output path must be new. Review `summary.json` before copying it into a dated record. Never publish `detail.json` or the three `.cover` files as documentation.

The [weekly report](../../.github/workflows/quality.yml) runs separately from PR and release verification. It needs only read access to the repository. On Mondays at 03:17 UTC or manual dispatch it collects the unused-code inventory, clone fingerprints, complexity and import summaries with 14-day artifact retention. It cannot change the reviewed baseline. To run just that inventory after installing tools and building web assets use the following command.

```sh
CGO_ENABLED=0 mise exec -- uv run --managed-python python -B scripts/quality/static.py \
  --tools bin/analysis --summary
```

### Measurement boundaries

- [Tool installation](../../scripts/quality/install.sh) pins standalone Go analyzers and analysis-only npm tools outside application dependencies. The parser version is separate from the web compiler. [Static analysis](../../scripts/quality/static.py) checks versions and uses the reviewed file classification. Commit or stage only the intended files in an isolated checkout before scanning. Untracked and ignored files are excluded. Generated web types and workspace bindings enter the import graph only. The other generated files, examples, fixtures, documentation, built assets, tooling and unsupported formats are excluded from production clone and complexity calculations. Tests form a separate clone corpus.
- A clone identity uses the language, ordered pair of file paths and token content without blanks. A line shift alone preserves the fingerprint. TS branch scores count function-local branches and logical operators. Use the same tool versions for comparisons. The JS fixture tests path sensitivity, type-only imports, nested functions and line shifts.
- The browser fixture uses production assets. The host table receives 22 alternating inputs under 4× CPU throttling. Timing discards two warm-ups. React root commits include background work during this interval. Heap values follow explicit collection. Do not compare individual render timings from busy machines as a hard threshold.
- Go coverage is statement-weighted with CGO disabled. Record top-level outcomes per module, counting subtests under their parent. Use the separate race runs for concurrency evidence. Benchmarks use GOMAXPROCS=2, one package worker and three runs of three iterations. The archive fixture uses a TLS loopback server. Bytes per operation measure allocation traffic, not resident memory. No external bucket is contacted.

## Score and recovery

Using the [original weights](engineering-review/scorecard.md), the provisional local assessment is **72.3/100** against the **72.4** Phase 11 planning target. The review assigned 8 to unused code (criterion 7), dependency and build hygiene (13), and regression prevention (41). Repeatable qualification (42) reaches 7 because the verifier has independent topology controls, with complete identity records still needed for future live evidence. Local and CI parity (39) reaches 7 pending the first integrated remote run. All other baseline scores are unchanged. Reassess criterion 39 against the actual GitHub jobs before crediting the remaining point in that criterion. A quality estimate cannot override failed checks.

If a verification change fails, revert the affected Make targets, parity checks and workflow wiring together. Keep the previous serial checks available and document any suite gap. Revert the analyzer or binding patch independently. Keep the original observer alongside its evidence. Stop comparisons on any preflight mismatch and begin a new window only after resolving it. Never change a topology, threshold or identity to obtain a pass. The [revision 47 reference](../candidate-qualification.md#phase-9-on-pi5) stays unchanged. No workload rollback or database migration is required.
