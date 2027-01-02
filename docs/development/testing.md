# Testing standard

Start with the smallest test that demonstrates the requested behaviour or reproduces the defect. For a fix, observe the failure before changing the implementation. Run focused tests while iterating and check the integrated revision before release. Keep tests repeatable, isolate fixtures and avoid production credentials.

## Local checks

From the repository root use Git, Bash, jq, Go matching go.mod, Node 24 with npm, Python 3.11 or newer, Helm 3 and Chromium. Set CHROME_BIN if detection fails. Set FRAMEWORK_PYTHON when selecting a Python interpreter explicitly.

On the development Mac, keep the checked-in npm lockfile and run Node tools
through mise. Use uv-managed Python for scripts and Make targets that invoke
Python. These examples select Node 24 when the workstation default differs.

```sh
export MISE_NODE_VERSION=24
mise exec -- node --version
uv run --managed-python python --version
mise exec -- uv run --managed-python make framework FRAMEWORK_PYTHON=python
```

Apply the same wrappers to the commands below. For instance, use
`uv run --managed-python python api/generate.py` for generation and
`mise exec -- npm ci` inside `web`. Keep workstation-specific browser
launchers for any separate Firefox coverage. The repository browser suite
uses Chromium.

| Change | Minimum local evidence |
| --- | --- |
| Handbook, agents or dependency policy | Run `make framework` and `git diff --check`. Check the resulting instructions in a clean checkout when changing setup. |
| Go workflow or adapter | Run `make web` once before Go tests embed assets. Run focused tests such as `go test -race ./internal/app ./internal/kube`. Include upstream errors, cancellation and caller identity. |
| API or MCP | Run `python3 api/generate.py`, inspect generated diffs, then `make contracts`. Check old callers, invalid payloads and the nested MCP module. CI compares the published contract. |
| UI | From web run `npm ci`, `npm test` and `npm run test:browser`. Exercise actual navigation and failure recovery. Review against [DESIGN.md](../../DESIGN.md). |
| Deployment or release tooling | Run `make verify-release`, render the target configuration and inspect the permission diff. Exercise both success and rejection paths of the affected tooling. |
| Combined application revision | Run `make install-oasdiff` once per checkout or provide the pinned oasdiff 1.41.0 on PATH. Run `make verify-development`. This includes the framework, Go and MCP race tests, vet, UI, Chromium, Python fixtures, module conformance, chart and local contract checks. It performs no live deployment. |

The [workflow](../../.github/workflows/verify.yml) runs contract checks, Chromium and native ARM64 and AMD64 builds. Dependency review applies to pull requests. Publication applies to version tags. A local pass cannot establish the outcome of a remote job.

### Offline suite parity

Run `mise exec -- uv run --managed-python make suite-manifest FRAMEWORK_PYTHON=python` for the expanded local and CI commands. The manifest compares the portable Make targets and the native Docker test stage. It fails on command drift, conditional shared steps or a missing Python prerequisite for the installer protocol. Run `make verify-offline verify-chart` for the fixture, generator, conformance, updater and Helm groups. These include negative tests that deliberately break individual commands inside a disposable directory. A manifest match alone does not establish successful execution or identical case-level coverage.

`make verify-development` adds the native Go race suites, unit tests, browser and developer checks and vet. It builds the common web assets once. GitHub runs race and web unit checks in the native Docker builds, runs the browser and vet on the contracts runner, and performs platform image smoke checks separately. Previous-release lookup, dependency review, publication and lab runs are outside the shared offline list. See [Phase 11](phase-11-verification.md) for the measured baseline and weekly reports.

## Cases to cover

Select applicable rows in the [feature brief](feature-template.md). State why a row is excluded.

| Boundary | Positive case | Failure or recovery case |
| --- | --- | --- |
| Identity and access | Authorized actor in the intended namespace | Call the endpoint directly as a viewer, lower role or wrong namespace. Verify rejection and absence of upstream writes. Check cluster-scope permissions separately. |
| Object ownership | Change a supported resource while preserving unrelated fields | Replace its UID, change resourceVersion, expire a review or introduce a Flux owner. Reject stale intent. |
| Provider integration | Exercise the supported API version with actual controller reconciliation | Missing CRD, denied list, unsupported version, timeout, partial results and controller outage leave unrelated pages usable. |
| Data integrity | Verify contents, checksum, certificate chain or distinct backend replies as appropriate | Interrupt, retry, recover and check for duplicates, leaked resources and unredacted sensitive values. |
| User experience | Complete the main journey with keyboard and pointer at desktop and phone widths | Exercise long names, 500 rows where relevant, focus return, no results, denied access, stale confirmation and recovery. Review redacted screenshots. |
| Resource usage | Measure on comparable hardware before and after the change | Check cancellation, hidden views, bounded requests and idle recovery against the [budgets](performance-budgets.md) and feature baseline. |
| Upgrade and rollback | Preserve existing objects, configuration and persistent storage | Identify state that survives downgrade. Rehearse recovery in isolation for changes with persistent effects. |

## Live qualification

- Confirm authorized cluster context and ownership before invoking [lab fixtures](../../scripts/e2e). Some create workloads, expose ports, replace instances or delete resources. Keep live testing separate from default local checks.
- Use a uniquely named namespace, save fixture UIDs and capture baseline workload identities. Assign one coordinator to shared network, RBAC and Flux changes. Remove only owned objects. Verify controller cleanup, address release and surviving workloads.
- Exercise stock K3s without optional controllers for baseline claims. Test each optional integration against its installed version. Use real guests for guest claims and physical target hardware for board-specific claims.
- Record commit, tool and provider versions, architecture, commands, expected and observed results, redacted evidence and cleanup. Mark each case passed, failed, blocked or untested. A passing mocked test, native build or empty scheduled job establishes only that specific result.

Before promotion, resolve failures in supported paths. Document outstanding limits in the [qualification record](../candidate-qualification.md) and follow the [release runbook](release.md).

### Authenticated workflow checks

Exercise the deployed build under the intended identity. Verify the served
asset and API responses, reload the page and confirm the result without
resubmitting the change. Check both themes, desktop and phone layouts,
keyboard operation, console errors and failed requests. Mark mocked,
loopback and real ingress results separately.

For Marketplace qualification, start at Discover and use the signed listing.
Exercise supported secret generation, storage class and claim selection,
replicas, Helm values, review and confirmation through the UI. Check one
recoverable failure and verify the final release, Installed entry and Apps
tile after reload. For web apps open the verified route from the intended
client. For a private service, prove its first useful operation and check
the access guidance. Record per-app, per-architecture results and cleanup.
A CLI install covers chart compatibility only. A read-only endurance run
cannot establish installer or recovery behavior.

### Two-hour endurance

Use a fresh two-hour window for routine candidate qualification on Pi5 and
for native AMD64 endurance when in scope. Use a longer, separately reported
24-hour run for requested milestones or long-lived risks. The [historical soak](../../scripts/performance/soak.py)
has a different workload and schedule.

1. Check [target health and placement](lab-environments.md). Record the
   candidate, chart, image digest, workload UIDs, container identities,
   restart counts, storage and comparison build. Test the observer's units,
   clocks and connectivity, and try a short authenticated cycle first.
2. Verify Apps and Discover after reload. Start a fresh isolated session for
   the window. Keep credentials outside the checkout. Collect host readings
   every 30 seconds including both endpoints. Probe health and unauthenticated
   inventory every five minutes, expecting 200 and 401 respectively.
3. Leave ten minutes idle. Run 20 [browser cycles](../../web/scripts/run-endurance.mjs)
   at five-minute intervals starting at minute 10. Exercise Dashboard, refresh,
   scoped and all-namespace workloads, pagination where available, offline
   recovery, Discover and Installed. Record whether paging actually ran.
   Leave the final interval idle. Keep smoke data separate.
4. Require **241 contiguous samples, 25 probe pairs and 20 authenticated
   cycles** on the same build. Check [working set and growth](performance-budgets.md#enforced-checks).
   Reject missed checks, unexpected identity changes, failed reads, restarts,
   lost leases, resource pressure, new throttling or observer alerts. Preserve
   partial evidence. Restart the window after recovery.
5. Compare API reads, median and p95 steps, Discover and reconnect separately,
   CPU, warm and peak memory and final idle values. Record coverage and limits
   for each target. Keep the last verified build available for recovery.

**Pin the target before starting.** The [verifier](../../scripts/endurance/gate.py) uses an independent preflight manifest for schema `pi5/v1`. Select `reference-seven` for comparison with [revision 47](../candidate-qualification.md#phase-9-on-pi5). Use `legacy-six` only for a verified six-Pod target. For any other observer or topology stop and validate a new profile. Never remove extra Pods from a result.

Use [the synthetic example](../../scripts/endurance/expected.example.json) for field names. Save the real manifest in an owner-only private directory outside Git. Confirm the cluster and namespace UIDs, approved image and workload before collecting the preflight independently of the measured run. Record the exact Git build, boot ID, console Pod UID, container ID, bound claim UID, full ordered list of non-completed Pod UIDs in the observer's order, aggregate restart count, ready count, lease count and empty late-lease list. Confirm the timeout and clock settings. Freeze the manifest before sampling. Never generate it from the window being judged.

After the window, supply the observer's `window.json`, `samples.jsonl`, `result.json` and the browser's `browser.jsonl` together in the run directory. Use the expected revision verified independently at deployment.

```sh
uv run --managed-python python -B scripts/endurance/gate.py "$RUN" "$EXPECTED_COMMIT" --manifest "$PREFLIGHT"
```

The verifier checks the preflight against the baseline and every five-minute identity observation. Half-minute records include UTC times, resource counters and pressure evidence. Preserve partial or rejected windows privately and investigate mismatches before a fresh run. Never combine partial runs or substitute matching historical metadata for a missing preflight. Sanitized schema replays are useful compatibility tests only.

## Project lab access

The project owner gives standing permission to push any project branch for
native GitHub Actions and deploy that branch to Pi5 for lab testing. No
further confirmation is needed for those actions. Verify the tested commit
and follow the [rollout and recovery procedure](release.md).

The project owner has authorised the following test targets. Confirm the actual
host, Kubernetes context and cluster identity before each run. Keep credentials
and private connection details outside the repository.

- The project Raspberry Pi 5 is dedicated to Cluster Desk. Breaking changes,
  replacement installations and resets are allowed for project testing. There
  is no production data to retain. Coordinate with active tests first and save
  measurements before resetting the host.
- Kubelab is a shared home lab. Use it for testing while preserving existing
  workloads, persistent data, credentials and GitOps ownership. Prefer an
  isolated namespace. Use the dedicated Pi or disposable local K3s for
  controller removal, CRD replacement, storage resets and disruptive failures.
  Check workload health before and after shared tests.
- These testing permissions do not authorise publishing a release or promoting
  it through Flux. Follow the [release runbook](release.md) for rollout.
