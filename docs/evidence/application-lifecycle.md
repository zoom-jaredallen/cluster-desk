# Milestone 7 qualification

28 December 2026 AEDT · [Plan and acceptance criteria](../superpowers/plans/2026-12-28-application-lifecycle.md) · [Approved design](../development/application-lifecycle/README.md) · [Operator guide](../application-lifecycle.md)

Merged [build and Pi5 qualification](../validation.md#milestone-7-on-pi5) · Implementation branch `codex/milestone-7-application-lifecycle` from design baseline `e88a75d`. The integrated verification started at `8f6b735`. Follow-up changes at `c2774fd` and `06a3e2b` cover aggregate quota preview, second-namespace testing and a clearer receipt for an unconfirmed image patch. Tests at `868e597` add an actual private file sentinel and a registry denial after throttling. The browser fixture at `6623553` also checks aggregate demand and the namespace confirmation. The production web sources and API contract are identical across these revisions. No publication, deployment or release qualification is implied.

## Acceptance cases

| Case | Result | Evidence |
| --- | --- | --- |
| F15-A · version policy | Pass | Patch selected 1.7.10 over 1.7.9 while excluding 1.8.0 and prereleases. Tests cover pinned, minor, explicit, opaque and opt-in prerelease references. A moved tag or expired review prevented a write. The private cluster retained tag provenance for the pinned stack image. |
| F15-B · platform support | Pass | TLS index lacking ARM64 blocked the mixed target. Two matching rows shared one manifest read. Registry fixtures exercised single images, indexes, denied access, cancellation, timeout and retry time on 429. Inventory made no registry calls. Native runs verified placement and running digests on each architecture. |
| F15-C · controlled batch | Standalone pass, live Git pending | Admission blocked the second change. The first stayed verified and the third untouched. Replay, restart, replacement UID and lost access were exercised. Git fixtures separated draft, merge, reconciliation, failed rollout and later recovery. Real GitHub and Flux validation remains open. |
| F15-D · recovery | Standalone pass, reverse Git proposal simulated | Returned the changed component to its previous digest and HTTP response. The data marker survived. Tests cover rejected vs admitted patches, admission mutation, concurrent changes, unrelated containers, missing protection and a separately reviewed reverse proposal. |
| F17-A · import | Pass | Duplicate keys, tags, aliases, extra documents, oversized input and deep nesting were rejected. Unsupported fields had locations and remedies. File references, interpolation and source literals did not leak into the draft. The conversion route made zero upstream calls. |
| F17-B · editing | Pass | Semantic round trip through multi-document Kubernetes YAML, stable IDs, duplicate names and cycle validation. Browser cases cover invalid input, keyboard control, draft preservation, cancelled navigation and re-entry. |
| F17-C · ordered recovery | Pass | A denied API creation after database startup survived process restart. Resume reused verified steps. Fixtures rejected replacement claims, missing permissions, duplicate dispatch, quota shortfall and conflicting storage use. Private HTTP checks passed on both native architectures. Fault injection used the disposable ARM64 cluster. |
| F17-D · reuse and retirement | Pass | Second namespace rejected missing bindings and admitted a dry run with a different Secret and claim. Single-component update kept stack state consistent. Reverse-order retirement removed six owned objects while retaining the claim, Secret and independent Deployment by UID. Tests refused changed ownership, a Flux-managed resource and a claim at risk of garbage collection. |

## Automated verification

The full `make verify-development FRAMEWORK_PYTHON=python` run passed, including Go and MCP checks, web builds and type checking, 107 web unit tests, 426 main Chromium tests, the certificate-platform and developer browser cases, three viewer SDK tests, Python suites, Helm and release tooling. The complete run started before the follow-up changes. We repeated Go race tests and vet after the server and Go test changes, all six focused browser cases after the fixture changes, and contracts, framework and release checks with the documentation.

The final Compose fuzz run passed 10,915 executions. The named test selection ran 31 top-level tests under the race detector, including all eight plan prefixes, shared access controls, journal retention, cross-feature serialization and reader costs. All passed. The generated-client check, Ruff and OpenAPI compatibility comparison passed. The additive contract introduces ten operations and twelve schemas. A Helm render with both switches enabled differed from the disabled render by only two environment variables. No role or binding changed.

The original combined browser run at `ab07fd1` exposed a navigation race in the template test. The active tab could hide the form after cancelling a navigation. The corrected flow passed all six focused Chromium cases. An independent review also prompted rechecking verified batch predecessors, checking exclusive storage consumers by UID, preserving version evidence, serializing conflicting writes and reserving journal space for recovery.

[Phone inventory](application-lifecycle/image-inventory-light-320.png) · [Phone review](application-lifecycle/stack-review-dark-390.png) · [Fresh bindings](application-lifecycle/template-rebind-light-390.png) · [Service path](application-lifecycle/service-path-light-1440.png) · [Restored image](application-lifecycle/image-restored-dark-1440.png) · [5K update queue](application-lifecycle/image-queue-dark-5120.png)

Reproduce with the [development checks](../development/testing.md#local-checks) and the following targeted commands.

```sh
go test -race -count=1 -v ./internal/app -run '^Test(ImageCandidate|ImageUpdate|ComposeBoundary|StackRoundTrip|StackResume|StackLifecycle|ResilienceWritePermissions)'
(cd web && mise exec -- node --test --test-name-pattern='M7-F' tests/browser.test.mjs)
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o bin/clusterdesk-m7 ./cmd/clusterdesk
uv run --managed-python python -B scripts/e2e/application_lifecycle.py --binary bin/clusterdesk-m7 --arch arm64
```

### Parser and storage decisions

The existing `go.yaml.in/yaml/v3` v3.0.5 node reader exposes line numbers before conversion. The bounded mapper accepts only fields it can translate. A source review of `github.com/compose-spec/compose-go/v2` v2.4.9 found 15 direct module requirements including test libraries, and separate loader options for interpolation, includes, extends and environment resolution. Its full project loader would still need the bounded input and unsupported-field checks. Keeping the existing reader added zero modules. This comparison counted declared dependencies and loader behavior, without estimating a linked size for the alternative.

A disposable compatibility check copied real fixture receipts into a clean database. The current, baseline and current storage implementations opened it in turn, passed store checks and returned identical hashes for the active stack pointer, stack receipt and image receipt (150, 1,768 and 2,298 bytes respectively). Older code preserves these entries. It cannot operate the new workflows. Before rollback preserve a database backup and record uncompleted changes.

## Disposable ARM64 K3s

The [Docker fixture](../../scripts/e2e/application_lifecycle.py) uses a private server and worker, TLS registry metadata and two preloaded HTTP images. It blocks a host path, then uses named storage, internal Services and a Secret reference. A second namespace validates template rebinding by dry run. No second installation is left running.

A validation policy denies real API Deployment creation after dry run. After console restart, replay and fresh review, database, API and web responded in dependency order. An admission denial during the three-image operation left the receipt at verified, blocked, pending. The original API image was still specified. Web returned 1.7.9, then 1.7.10, then 1.7.9 again after restoration. The persistent marker stayed intact. Foreground retirement resumed until removal was confirmed. The test checks object identities before tearing down the Docker fixture. The database component is an HTTP stand-in with a real claim. This does not test a database engine or schema migration.

## Native Kubelab

The earlier integrated build at `ab07fd1` used two disposable namespaces after endpoint and placement checks. Each used a fresh Secret and three internal HTTP components. A control-plane node was never selected. The readback checked the node architecture, runtime image ID and Service response at each stage.

| Worker | Initial database, API and web | Updated web | Restored web |
| --- | --- | --- | --- |
| ARM64 project runtime | 3 passed | Passed | Passed |
| AMD64 worker | 3 passed | Passed | Passed |

The runtime index changed from `sha256:7377697a821c131a924a7105fafbe7414db4e9fcc77a6f08f776f33f141ec3f8` to `sha256:0c79d56aee561a1d81c63f00eee5fb5fe29279560cdc55e91425133104c7fbe6` and back. A transient HTTP 502 on startup cleared on retry. Check the application independently of replica and endpoint readiness. Native reversal was verified by image and response. The disposable run also checked the reverse receipt.

An initial startup attempt ended before workload creation. Its namespace was removed. A transient availability change in an existing controller prompted a pause until two stable baseline checks. After the successful runs both test namespaces were removed. Comparison showed unchanged readiness of the existing 130 Deployments, 28 StatefulSets and 10 DaemonSets, restart counts, claims, leases and Flux revisions. No shared-cluster fault was injected.

## Cost

Ten paired runs against `e88a75d` and `8f6b735` on the development Mac. Times are medians of each run's median and p95 in milliseconds. Each simulated reader requested ten pages of 50 Deployments. These are in-process handler measurements with fixture upstreams.

| Fixture | One reader median / p95 | Five readers median / p95 | Upstream calls and bytes per response |
| --- | --- | --- | --- |
| Existing 500-event timeline, baseline | 4.781 / 7.282 | 7.381 / 8.526 | 14 reads, 24,910 bytes |
| Same timeline, integrated | 4.793 / 7.411 | 7.616 / 8.745 | 14 reads, 24,910 bytes |
| New image inventory, 500 Deployments | 0.474 / 1.436 | 0.844 / 1.326 | 2 reads, 25,080 bytes |

The existing timeline fixture excludes the optional image-history callback. Its test process used median peak footprint 30.96 → 30.92 MiB and CPU time 0.260 → 0.265 s. The new inventory process used 26.74 MiB and 0.080 s. Read-only inventory added no journal data. The local executable grew from 77,354,594 to 77,956,194 bytes. These measurements include neither a live Kubernetes network nor registry transfer time.

Ten idle minutes per local console, with a loopback fixture and no browser traffic. After startup, the baseline averaged 0.050 mCPU and 48.61 MiB median resident memory (48.62 MiB peak). With both switches enabled, the integrated build averaged 0.033 mCPU and 47.11 MiB median and peak. These are process CPU and RSS samples, with no Pi container working-set measurement.

The browser suite measured dashboard 147,383 bytes across six requests, fallback Discover 166,342 across 15, signed Discover 174,428 across 21 and Installed 182,831 across 24. All four gzip totals passed their [budgets](../development/performance-budgets.md). The illustrated Discover home passed in both themes, as did first-run administrator creation without a code at phone width and the Quickstart Helm checks.

## Limits

- No external pull request, human merge, live Flux deployment or live reverse proposal. Use an approved disposable repository and reviewer for F15-C and the Git part of F15-D. The fixture provides no evidence of real provider credentials or branch policy.
- No automatic version changes, external advisory feed or end-of-support attribution. The console labels unavailable evidence. A selected Service verifies routing identity and endpoint readiness. Application HTTP checks in the lab ran separately.
- The subsequent [Pi5 trial](../candidate-qualification.md#milestone-7-on-pi5) covered the read-only deployment. Firefox and spoken screen-reader checks remain unqualified. Browser captures use deterministic test data. Native runs preceded the final review fixes. The private ARM64 run, local regressions and fixture coverage are recorded separately.
