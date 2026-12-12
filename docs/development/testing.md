# Testing standard

Start with the smallest test that demonstrates the requested behaviour or reproduces the defect. For a fix, observe the failure before changing the implementation. Run focused tests while iterating and check the integrated revision before release. Keep tests repeatable, isolate fixtures and avoid production credentials.

## Local checks

From the repository root use Git, Bash, jq, Go matching go.mod, Node 24 with npm, Python 3.11 or newer, Helm 3 and Chromium. Set CHROME_BIN if detection fails. Set FRAMEWORK_PYTHON when selecting a Python interpreter explicitly.

| Change | Minimum local evidence |
| --- | --- |
| Handbook, agents or dependency policy | Run `make framework` and `git diff --check`. Check the resulting instructions in a clean checkout when changing setup. |
| Go workflow or adapter | Run `make web` once before Go tests embed assets. Run focused tests such as `go test -race ./internal/app ./internal/kube`. Include upstream errors, cancellation and caller identity. |
| API or MCP | Run `python3 api/generate.py`, inspect generated diffs, then `make contracts`. Check old callers, invalid payloads and the nested MCP module. CI compares the published contract. |
| UI | From web run `npm ci`, `npm test` and `npm run test:browser`. Exercise actual navigation and failure recovery. Review against [DESIGN.md](../../DESIGN.md). |
| Deployment or release tooling | Run `make verify-release`, render the target configuration and inspect the permission diff. Exercise both success and rejection paths of the affected tooling. |
| Combined application revision | Run `make install-oasdiff` once per checkout or provide the pinned oasdiff 1.41.0 on PATH. Run `make verify-development`. This includes the framework, Go and MCP race tests, vet, UI, Chromium, Python fixtures, module conformance, chart and local contract checks. It performs no live deployment. |

The [workflow](../../.github/workflows/verify.yml) runs contract checks, Chromium and native ARM64 and AMD64 builds. Dependency review applies to pull requests. Publication applies to version tags. A local pass cannot establish the outcome of a remote job.

## Cases to cover

Select applicable rows in the [feature brief](feature-template.md). State why a row is excluded.

| Boundary | Positive case | Failure or recovery case |
| --- | --- | --- |
| Identity and access | Authorized actor in the intended namespace | Call the endpoint directly as a viewer, lower role or wrong namespace. Verify rejection and absence of upstream writes. Check cluster-scope permissions separately. |
| Object ownership | Change a supported resource while preserving unrelated fields | Replace its UID, change resourceVersion, expire a review or introduce a Flux owner. Reject stale intent. |
| Provider integration | Exercise the supported API version with actual controller reconciliation | Missing CRD, denied list, unsupported version, timeout, partial results and controller outage leave unrelated pages usable. |
| Data integrity | Verify contents, checksum, certificate chain or distinct backend replies as appropriate | Interrupt, retry, recover and check for duplicates, leaked resources and unredacted sensitive values. |
| User experience | Complete the main journey with keyboard and pointer at desktop and phone widths | Exercise long names, 500 rows where relevant, focus return, no results, denied access, stale confirmation and recovery. Review redacted screenshots. |
| Resource usage | Measure on comparable hardware before and after the change | Check cancellation, hidden views, bounded requests and idle recovery. Document material regressions against the brief and [baseline](../performance.md). |
| Upgrade and rollback | Preserve existing objects, configuration and persistent storage | Identify state that survives downgrade. Rehearse recovery in isolation for changes with persistent effects. |

## Live qualification

- Confirm authorized cluster context and ownership before invoking [lab fixtures](../../scripts/e2e). Some create workloads, expose ports, replace instances or delete resources. Keep live testing separate from default local checks.
- Use a uniquely named namespace, save fixture UIDs and capture baseline workload identities. Assign one coordinator to shared network, RBAC and Flux changes. Remove only owned objects. Verify controller cleanup, address release and surviving workloads.
- Exercise stock K3s without optional controllers for baseline claims. Test each optional integration against its installed version. Use real guests for guest claims and physical target hardware for board-specific claims.
- Record commit, tool and provider versions, architecture, commands, expected and observed results, redacted evidence and cleanup. Mark each case passed, failed, blocked or untested. A passing mocked test, native build or empty scheduled job establishes only that specific result.

Before promotion, resolve failures in supported paths. Document outstanding limits in the [qualification record](../candidate-qualification.md) and follow the [release runbook](release.md).

## Project lab access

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
