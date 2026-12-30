# Evidence and reproducible baseline

[Review](README.md) · [Findings](findings.md) · [Scorecard](scorecard.md) · [Roadmap](roadmap.md)

## What was measured

[ca603885853be6b1d968474eb98b46db00873a42](https://github.com/zoom-jaredallen/cluster-desk/tree/ca603885853be6b1d968474eb98b46db00873a42) on 30 December 2026. Clean tracked archive on Apple M5 Max, macOS arm64, Go 1.27.5 (module minimum 1.26.4), CGO disabled, mise Node 24.24.0, npm 11.21.3 with the committed web lockfile, uv-managed Python 3.14 and installed Chrome. Analysis dependencies lived outside the repository. Lab credentials and private evidence were excluded. Timings are observations on this machine, with other checks running concurrently.

| Check | Observed result |
| --- | --- |
| Clean dependency install, production type check and build | Passed. Install 7.96 s and build 3.05 s, one warm-toolchain run |
| Web unit suite | 109 passed |
| Documentation framework | 12 development and 8 performance tests passed. The handbook checker verified seven agent profiles, 37 distinct direct Go modules and links |
| Focused production browser suite | 21 passed, covering route budgets, table profiles, VM freshness, managed reads and additional matching cases. Separate certificate platform test passed |
| Instrumented repeat | Three table scenarios passed. Used a temporary browser hook solely to count React root commits |
| Go tests with statement coverage | Root passed, 24 packages with test results. MCP and updater passed independently |
| Go vet | Root, MCP and updater passed |
| Marketplace and endurance Python suites | 34 and 3 passed. A separate seven-Pod positive fixture reproduced the topology rejection |
| Extra TypeScript unused checks | Seven diagnostics. Not enabled by the normal build |
| Full cross-platform qualification | Not repeated. No local race run, full UI suite, Firefox, Kubernetes integration, external S3, visual audit, live endurance or release |

Build embedded web assets before Go tests. An initial clean attempt lacked the embedded distribution. The first installer subprocess then picked up the macOS system Python shim and exited 69. With uv's managed Python directory first on PATH the complete suite passed, including [`internal/app/installation_test.go:29`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/installation_test.go#L29). These were harness setup failures. Do not disable the installer test.

### Repository size and boundaries

Counted tracked files once with `git ls-files -z`. Lines include comments and blanks. Non-UTF-8 files contribute zero lines. The buckets are operational definitions, so a test shell script under scripts counts as tooling.

| Corpus | Files | Physical lines |
| --- | ---: | ---: |
| Production | 786 | 204,290 |
| Tests | 426 | 90,226 |
| Generated | 6 | 10,567 |
| Documentation and design records | 523 | 47,973 |
| Samples and fixtures | 59 | 8,655 |
| Tooling, deployment and automation | 140 | 21,434 |
| Other assets, contracts and metadata | 73 | 49,779 |
| **Total** | **2,013** | **432,924** |

Classification order matters. Exclude the generated Go client and self-update version, SDK TypeScript contract, generated web API and both workspace bindings. Then count docs, .impeccable, .codex and Markdown, examples and paths containing testdata/ or fixture, web/tests and names matching `_test.go`, `.test.` or `test_`, scripts, web/scripts, .github, deploy, generate.py, build.py and Vite configs. Remaining Go, TS, TSX, CSS, JS, Python, AppleScript and HTML are production. No vendored dependencies or built bundles were added to the corpus.

- 424 production Go files have 100,268 lines. `internal/app` alone has 289 files and 79,956 lines. Its 367 Server methods make the receiver a wide interface. The root dependency traversal on this platform found 31 local packages and 61 local import edges, excluding tests and nested modules.
- 189 TSX files have 78,049 lines, 71 TS files have 6,298 and 92 CSS files have 18,684. `web/src` has 349 production files and 102,840 lines. Fourteen web files and one Go file exceed 1,000 lines. The largest web files are main (2,045), certificates (1,545) and dns-setup (1,414). The largest Go file is workload_protection_operations (1,187).
- Across the last 100 non-merge commits ending at this revision, `web/tests/browser.test.mjs` changed 16 times, `web/tests/qa-identity.browser.mjs` 14, `web/src/main.tsx` eight and `web/src/desk-settings.tsx` five. The same window touched app.go once. In the last 100 non-merge commits restricted to internal/app it changed 15 times. Churn can indicate sustained investment as well as friction. The ranking also requires a concrete maintenance failure mode.
- Root, MCP and updater have respectively 33, 3 and 7 direct modules out of 106, 113 and 111 requirements. Counts overlap. The web app declares seven runtime and five development dependencies. The presence of a package in a lockfile does not prove it ships to Dashboard. No direct dependency removal is justified by this review.

### Complexity and duplication

| Signal | Observation | Interpretation |
| --- | --- | --- |
| Go, gocyclo 0.6.0 | 233 reported functions >30, 63 >50. Handler 159, assessApplication 145, dnsSetup 102 | Nested callbacks contribute to enclosing scores. Characterize behavior before extraction |
| Go, gocognit 1.2.0 | 321 results >30, 124 >50. Handler 318, assessApplication 200, registerDNS 184 | Different counted constructs and denominators. Compare within each tool |
| TS scan | 7,293 function bodies, 109 >30 branch score and 102 >200 physical lines. Console 457, CreateVM 144, Evacuation 131 | A local approximation counts 1 plus if, loops, ternary, cases, catch, logical AND/OR and nullish branches, excluding nested functions |
| TS nesting proxy | Console 1,420, DNSSetup 254, CreateVM 189 | Add nesting depth to each control branch and one per logical operator. JSX conditionals dominate. This is a triage aid, unsuitable as a hard cross-language limit |
| Dependency cycles | Of 260 TS/TSX files in web/src including generated files, 911 static, 247 explicit type-only and 78 literal dynamic relative edges. No static runtime cycle found. main alone has 44 static and 36 dynamic edges | TypeScript 5.9.3 parser used only for analysis. Resolve local TS, TSX and index.ts, ignoring nonliteral, CSS, package and implicit type edges. The project build uses 7.0.2 |
| Clones | jscpd 4.0.8, six-line and 80-token minima. Six production matches, 157 reported duplicated lines. 27 test matches, 302 lines (0.34%) | The production tool reports 0.06% over 261,836 parser lines, including overlapping JSX/JS streams. Do not treat it as a percentage of unique source lines |

The production matches include [`web/src/guest-packages.tsx:27`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/guest-packages.tsx#L27) and [`web/src/guest-packages.tsx:43`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/guest-packages.tsx#L43) (overlapping lazy wrappers), two sign-in regions, tab keys in Deployment and Namespace Profiles, and three Go pairs in protection/restore and diagnostics/storage. The scanner's match lengths overlap. Repeated *decisions* are more useful than token volume. For example, [`web/tests/browser.test.mjs:68`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/tests/browser.test.mjs#L68) and related suites have 60 literal session route patterns across 17 MJS files. Share one isolated default fixture with explicit overrides. For tablists, share index movement only if Arrow wrapping, Home/End, single tab stop, disabled entries, focus and valid panels agree in three pilots. Keep per-domain activation and abort policies.

### Unused code and dependencies

The stricter compiler found `Star` at [`web/src/desk-settings.tsx:16`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/desk-settings.tsx#L16), `stringify` at [`web/src/market-values.ts:7`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/market-values.ts#L7), `PackageInfo` at [`web/src/marketplace.tsx:33`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/marketplace.tsx#L33), `X` at [`web/src/resource-table.tsx:12`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/resource-table.tsx#L12), `LifecycleNotice` at [`web/src/stack-editor.tsx:11`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/stack-editor.tsx#L11), `tab` at [`web/src/use-console-navigation.ts:37`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/use-console-navigation.ts#L37) and `ArrowLeft` at [`web/src/vm-workspace.tsx:13`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/vm-workspace.tsx#L13). Remove the binding only after checking side effects. Expect seven fewer diagnostics. Tree shaking means shipped-byte savings may be zero.

A conservative exported-name search found 162 names occurring in only one web code file, 142 in generated or binding files. Of the other 20, 17 had multiple occurrences within their file. The last three were default exports or an ambient declaration. For instance `sendCertificateChange` is used at lines 595 and 629 of its defining file. This scan does not prove any export removable. Verify individual decisions against the SDK, workspace loader and external consumers.

Go deadcode v0.42.0 with tests reported 19 unreachable functions, all in `api/client`. These include public methods and three internal helpers supporting that surface. Retain them. Review nested modules separately before claiming full reachability. Keep Protocol, binary, streaming and approval-specific behavior described in [`web/src/json-request.ts:1`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/src/json-request.ts#L1).

## Runtime baseline

### Browser

| Route | Initial JS + CSS gzip bytes | Limit | Headroom | Asset requests |
| --- | ---: | ---: | ---: | ---: |
| Dashboard | 148,472 | 150,000 | 1,528 | 6 |
| Discover fallback | 167,811 | 205,000 | 37,189 | 15 |
| Discover signed | 175,904 | 215,000 | 39,096 | 21 |
| Installed | 184,304 | 225,000 | 40,696 | 24 |

Bytes cover unique local scripts and styles after settling. Request counts include repeats. They exclude HTML, API responses and icons. In a separate hidden-source-map build the main chunk covers application code, React, React DOM, scheduler and Lucide at roughly 128 kB independently gzipped. The terminal chunk was about 82 kB, VNC 55 kB and YAML 30 kB. Mixed chunks prevent exact attribution to a single dependency. Keep optional chunks off initial routes. Compare the [enforced budgets](../performance-budgets.md) with the same route and compression method.

| Synthetic hosts | Elements | Post-GC JS heap bytes | Input p50 / p95 ms | React root commits over 22 inputs |
| ---: | ---: | ---: | ---: | ---: |
| 100 | 901 | 4,190,216 | 18.4 / 20.9 | 43 |
| 1,000 | 901 | 4,259,168 | 18.3 / 22.5 | 43 |
| 5,000 | 901 | 4,548,048 | 20.6 / 23.2 | 43 |

[`web/tests/performance.mjs:575`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/web/tests/performance.mjs#L575) measures input to two animation frames at 4× CPU slowdown. Two warm-ups and 20 samples per case. A separate instrumentation pass counted root commits from the first input until two frames after the last via React's DevTools hook. Commits include any background work and are not per-component render counts. The stable DOM size supports keeping existing pagination. This test neither measures the high-cardinality picker nor establishes the Pi's browser speed.

### Go and request behavior

Median of three 3-iteration runs, GOMAXPROCS=2, one package worker. Time, bytes and allocations are independent medians per operation. Small samples and a shared machine make wall times directional.

| Fixture | Time ms | B/op | Allocations/op | Reads |
| --- | ---: | ---: | ---: | --- |
| Managed workloads, one worker | 70.39 | 573,645 | 7,754 | 60 lists |
| Managed workloads, two workers | 35.07 | 573,629 | 7,754 | 60 lists |
| Two workers, Deployment only | 5.93 | 124,178 | 1,813 | 10 lists |
| Remote status, 100 entries | 0.024 | 5,136 | 18 | Local status |
| Remote status, 10,001 | 0.509 | 5,136 | 18 | Local status |
| Remote status, 87,600 | 1.802 | 5,136 | 18 | Local status |
| Activity, 10,000 | 0.149 | 7,634 | 58 | Local status |
| Forced S3 sync, 10,001 | 169.59 | 38,159,298 | 509,365 | 11 list pages plus upload and verification |
| Forced S3 sync, 87,600 | 481.66 | 333,323,074 | 4,432,470 | 88 list pages plus upload and verification |

[`internal/app/desk_remote_benchmark_test.go:24`](https://github.com/zoom-jaredallen/cluster-desk/blob/ca603885853be6b1d968474eb98b46db00873a42/internal/app/desk_remote_benchmark_test.go#L24) uses real TLS loopback, prebuilt XML pages, SDK pagination, conditional operations and durable state. A separate five-iteration allocation profile attributed **56.65% cumulatively** to List and **9.08% flat** to the same function. The SDK's object-list deserializer accounted for 43.16% cumulatively. Cumulative stacks overlap and include setup. Do not add these ratios or interpret them as attainable savings. Measure temporary heap and retained heap separately. The warm status path still scales with encoded bytes despite flat allocations. Keep its full validation until profiling demonstrates a user-visible cost.

### Historical Pi evidence

| Metric | Revision 47, retained | Revision 48 |
| --- | ---: | ---: |
| Mean CPU, mCPU | 0.669 | 0.670 |
| Peak working set, MiB | 65.531 | 64.914 |
| Final idle median, MiB | 16.563 | 18.867 |
| Growth, MiB | −0.330 | −0.099 |
| Overall / reconnect p95, ms | 64 / 68 | 71 / 78 |
| Browser API reads | 595 | 593 |

From the [two-hour qualification](../../candidate-qualification.md#phase-10-on-pi5). These are matched seven-Pod observations from earlier builds. The faster follow-up used a different cadence. Keep revision 47 as the comparison point and repeat the original cadence. The journey omits large archive histories and prolonged VM detail. An average idle observation cannot validate R6.

### Coverage and CI

Statement-weighted totals from coverage blocks (covered statements divided by all instrumented statements per module) were **39,526/54,088 = 73.08%** root, **298/377 = 79.05%** MCP and **205/302 = 67.88%** updater. The root includes generated code and examples. Selected packages were app 74.4%, state 82.8%, modules 83.2% and kube 40.5%. Cross-package calls can be missed when packages are instrumented separately. Use behavior tests for caller scoping, cancellation and response limits before imposing a kube threshold. There is no comparable TS line coverage measurement from this run.

[RC99 verification run 52652233135](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52652233135) succeeded on `1a4df30`. Native amd64 took 4m36s and arm64 5m28s. Developer kits took 2m21s and 1m40s respectively. Contracts took 20m52s, of which 20m06s was the Chromium step including install, builds and developer checks. Dependencies and publish were skipped for this run. One run is sufficient to prioritize measurement, insufficient for an enforced time threshold.

## Change amplification

Each row uses a real non-merge commit as a proxy. Count `git diff --name-only COMMIT^ COMMIT` once per path. “Dirs” counts distinct parent directories as a reproducible approximation of modules. Tests are Go test suffixes, web test directories, `.test.ts` and `/test_`. Config includes chart, scripts, workflows, JSON/YAML, Makefile and module manifests. Generated counts client and contract outputs. Docs include images. Remaining paths count as source. Columns sum to Files excluding Dirs. These changes have different scope, including bundled releases. They do not predict the size of a future feature.

| Representative change | Files | Dirs | Source | Tests | Config | Generated | Docs | Representative touch points |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| [Signed viewer and Flux snapshots](https://github.com/zoom-jaredallen/cluster-desk/commit/056cbc9) | 36 | 18 | 14 | 3 | 10 | 2 | 7 | internal/catalog/viewers, internal/kube, deploy/chart, web/src |
| [ExternalDNS Marketplace setup](https://github.com/zoom-jaredallen/cluster-desk/commit/5f000c6) | 96 | 17 | 35 | 18 | 33 | 2 | 8 | internal/catalog/externaldns, scripts/marketplace, internal/app, web/tests |
| [Workload rollout recovery](https://github.com/zoom-jaredallen/cluster-desk/commit/cae3234) | 13 | 6 | 8 | 1 | 1 | 2 | 1 | api/openapi.json, internal/app, web/src |
| [Settings panel readback](https://github.com/zoom-jaredallen/cluster-desk/commit/2bebcbc) | 2 | 2 | 1 | 1 | 0 | 0 | 0 | desk-settings.tsx, qa-storage.mjs |
| [DNS inventory endpoint and Activity](https://github.com/zoom-jaredallen/cluster-desk/commit/a6fde87) | 15 | 6 | 7 | 5 | 1 | 2 | 0 | api, app.go, dns_inventory.go, dns-api.ts |
| [Optional cert-manager and ACME clients](https://github.com/zoom-jaredallen/cluster-desk/commit/73f5449) | 10 | 5 | 4 | 1 | 4 | 0 | 1 | internal/kube, internal/app, root and MCP manifests |

### Repeatable change exercises

Run these as disposable design exercises against the pinned baseline and each candidate. Use the same scenario size. Count manual edits outside the owning domain separately from generated files, documentation and safety tests. The targets below are estimates for the exercise. Do not subtract them from the historical rows.

| Exercise | Decisions to trace now | Target after refactoring |
| --- | --- | --- |
| Add a viewer for an already supported API | Catalog declaration, review permissions, signed payload, navigation, fixture registration | No shell or runner edit when an existing viewer schema suffices. Retain signature and negative tests |
| Add an entry using an existing installer | Catalog, setup model, discovery, guided recovery, browser fixture | One catalog definition plus domain fixtures, zero changes to shared discovery logic |
| Add one reviewed workload action | Approval, route guards, audit, handler, UI, review and apply tests | One policy declaration outside the action implementation, no separate audit switch edit |
| Change one settings recovery outcome | View flags, readback, stale response handling, browser setup | One pure transition plus outcome tests. Zero changes to transport or unrelated UI callbacks |
| Add a scoped read endpoint | Schema, generation, server policy, read implementation, client, permissions | One registrar edit plus schema and implementation. No central Handler or audit edit |
| Add a read-only optional controller | Register SDK, scoped client, capability discovery, disabled state, fixtures | One adapter and explicit registration. Zero baseline polling and zero unrelated controller edits |

Track the median over at least three comparable changes before claiming productivity gains. A new well-tested module may increase total files while reducing coordination. Do not optimize away tests, generated clients or review safeguards.

## Reproduce locally

Use a clean archive of the reviewed revision. Run from its root with the repository's managed tooling, Go module cache and Chrome set up. Use an absolute temporary directory for results. Commands below show the focused run. Coverage, traces and raw logs stay outside version control.

```sh
out=$(mktemp -d)
export CGO_ENABLED=0
export PATH="$(dirname "$(uv run --managed-python python -c 'import sys;print(sys.executable)')"):$PATH"
export CHROME_BIN="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
(
  cd web
  mise exec -- npm ci
  mise exec -- npm run build
  mise exec -- npm test
  DESK_TABLE_PROFILE=1 mise exec -- node --test --test-name-pattern='performance budget|profile|VM overview keeps|managed workload detail narrows|resource checks only' tests/browser.test.mjs
  mise exec -- node --test tests/certificate-platform.test.mjs
)
go test -count=1 -coverprofile="$out/root.out" ./...
(cd integrations/mcp && go test -count=1 -coverprofile="$out/mcp.out" ./...)
(cd integrations/updater && go test -count=1 -coverprofile="$out/updater.out" ./...)
go vet ./...
(cd integrations/mcp && go vet ./...)
(cd integrations/updater && go vet ./...)
uv run --managed-python python -B -m unittest discover -s scripts/marketplace
uv run --managed-python python -B -m unittest discover -s scripts/endurance
GOMAXPROCS=2 go test -p 1 -run '^$' -bench 'Benchmark(SettingsPoll|ManagedWorkloads|RemoteS3Sync)' -benchtime=3x -count=3 -benchmem ./internal/app
GOMAXPROCS=2 go test -p 1 -run '^$' -bench '^BenchmarkRemoteS3Sync$/^87600$' -benchtime=5x -memprofile "$out/mem.pprof" -o "$out/app.test" ./internal/app
go tool pprof -top -alloc_space "$out/app.test" "$out/mem.pprof"
```

For the additional diagnostic run `mise exec -- ./node_modules/.bin/tsc --noEmit --noUnusedLocals --noUnusedParameters` from web. For the optional chunk inspection use `mise exec -- ./node_modules/.bin/vite build --sourcemap hidden --outDir "$out/assets-review"` and inspect map sources privately. Use gocyclo and gocognit on the production subset, `deadcode -test -json ./...` in the root and jscpd separately on production and tests with `--min-lines 6 --min-tokens 80 --max-lines 30000 --max-size 2mb`. Repeat under identical tool versions before adopting any proposed threshold. The ad hoc graph and render instrumentation must be converted into reviewed fixtures in Phase 11 before enforcement.
