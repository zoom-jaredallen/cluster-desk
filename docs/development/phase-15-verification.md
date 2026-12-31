# Phase 15 · Release pairing and resource identity

31 December 2026 AEDT · [Plan](phase-15-plan.md) · [Acceptance criteria](rc101-review/roadmap.md#phase-15) · [Release procedure](release.md#3-deploy-through-flux)

## R4 · Staged Flux charts

**Integration dependency.** The separate Kubelab branch `codex/p15-pairing` starts at `7f4f5e53`. Commit `f4c494d1` adds the commit-specific GitRepository and HelmChart. Commit `cce91bfb` switches the HelmRelease from a generated chart to the existing HelmChart. Both commits are local. Deliver the first commit alone, wait for verification, then deliver the second. Pushing the tip directly loses the staging barrier. The existing production pins remain at [RC101](../validation.md#rc101-on-pi5-and-kubelab).

The Kubelab regression failed before each change. The staging render kept all 77 existing resources unchanged, adding only the pair. The switch changed just the HelmRelease chart selection. All 12 resources from the verified chart rendered identically with the two value sets. The 18 application, three DNS and 12 Flux infrastructure checks passed. The checked-in Flux schemas accepted the three objects. The proposed release and both sources also passed strict server dry runs against the disposable API.

The [verification command](../../scripts/development/verify_flux_pair.py) checks the proposed rendered HelmRelease against the independently verified release report, the actual staged sources and the served chart archive. It reads from an explicit Kubernetes context. Compare permissions, post-render patches and the final running image separately. The tool cannot prevent a subsequent edit to a staged resource. Release-specific sources must remain immutable in Git. A human coordinator controls the switch.

### Controller rehearsal

A disposable ARM64 K3s v1.33.5+k3s1 cluster ran in Docker Desktop with its API bound to loopback and a private kubeconfig. Used source-controller v1.9.4 and helm-controller v1.6.3 to match the observed Kubelab controllers. Installed only the source and Helm portions needed for the exercise. The controllers fetched the public release commits. Local test manifests simulated each GitOps stage through the API. No production Secret, external ingress, shared controller restart or deployment was involved.

| Check | Observation |
| --- | --- |
| Reproduce revision 198 | With the source held at RC100, the separate negative control accepted an RC101 digest and reported a successful Helm upgrade. Helm revision 2 contained the RC100 chart and its Ready Pod ran RC101. |
| Delay and failed fetch | A suspended candidate and a nonexistent commit left the original positive release serving RC100. The failed fetch reported GitOperationFailed. |
| Wrong source | A Ready chart built from RC100 under the RC101 resource name failed the source check. The original Pod kept serving. |
| Restart between stages | Restarted both controllers after staging. The checker refused the temporarily unavailable chart. The RC100 Pod passed authenticated reads during the rebuild. The check passed again after both sources recovered. |
| Switch | From revision 1, chart `1.5.0-rc.100+2a2fa8f1897a`, a single upgrade reached revision 2, chart `1.5.0-rc.101+6501bbd3b06e`. The ARM64 runtime configuration ID matched the verified platform manifest. |
| Repeat reconciliation | Two acknowledged requests left the same Helm history, Pod UID, image, grants, claim and rendered Deployment template. |
| Recovery | Restoring the prior inline chart spec and RC100 digest produced revision 3. The rendered Pod template matched revision 1 byte for byte. No mixed or failed revision in the positive release. |
| Existing RC101 adoption | A separate RC101 install changed to the exact prepared chart reference. Flux observed generation 2 while Helm stayed at revision 1 with the same Pod UID. |

The positive release used the real chart and verified image pins with minimal caller-authenticated settings and a 64 MiB local-path claim. Compared Helm history and every revision’s Deployment template with the ReplicaSets, actual image and Deployment UID. The namespace reader had only PVC get/list rights. Checked its role, binding, service account and the bound claim identity before and after. Home, health, readiness, session and authenticated namespace disk inventory returned 200. Anonymous inventory returned 401. An initial fixture with only Service and Pod rights correctly received 403 for disk inventory. The grant was narrowed to PVC reads before capturing the comparison.

### Reproduce safely

1. In a disposable cluster install matching source and Helm controllers. Check the API endpoint and identity. Create an isolated namespace and a read-only identity. Use no shared secrets. Start from the RC100 GitRepository and embedded chart configuration with the [verified RC100 image](../validation.md#rc100-on-pi5-and-kubelab).
2. On a second fixture release, change just the digest while holding the source back. Compare Helm history, the rendered image at each revision and the serving Pod. Keep this deliberately mixed control separate from the positive run.
3. Stage the two RC101 resources. In the disposable fixture alone, inject suspension, a missing commit and the old commit before restoring the intended full SHA. Verify the old release independently after each step. Run the release checker against the wrong and then the correct source. Restart the test controllers. Require current readiness and verify the chart files again.
4. Submit the proposed chart reference and image together. Wait for Ready at the requested generation, annotate the HelmRelease twice with distinct reconcile requests, and wait for each matching lastHandledReconcileAt. Record every Helm revision, ReplicaSet image, Pod UID, storage and grants. Revert the reference and image as a pair and repeat checks. Exercise same-version adoption independently.
5. Keep only redacted results. Tear down the isolated cluster and credentials. Never run the deliberate mismatch or restart steps on Kubelab.

## R2 · Resource page identity

Both [original probes](rc101-review/evidence.md#local-probes) failed on the parent. A typed reader accepted a list from the wrong API and the custom viewer lost identity when a string replica count triggered its fallback. The [shared reader](../../internal/kube/list_page.go) now requires a matching group, version and list kind. Both [viewer paths](../../internal/modules/custom_page.go) retain the envelope. Callers check supplied row types before exposing results. Some Kubernetes lists legitimately omit individual type fields. Explicit null, empty or conflicting fields fail validation.

| Check | Result |
| --- | --- |
| Valid collections | Preserved omitted item types where supported, selectors, caller scope, namespace boundaries and continuation. The certificate path still filters by name. Only limit, continuation, label and field selectors can be sent through this reader. |
| Rejected pages | Wrong list or row type, duplicate identity, divergent page two, absent or null items, too many rows, oversized bodies, truncation and cancellation fail without presenting partial success. Retained the 8 MiB typed and 512 KiB viewer response limits. |
| Optional resources | Preserved unavailable, denied and missing API warnings and the expired-list restart path. No added CRD access. |
| Progress | Rejected immediate repeats, a return to an earlier position and a cycle at the aggregate row limit. Tested legacy positions and a 5,000-character continuation. The signed viewer position remembers up to 32 previous fingerprints per resource. Near the 8,192-character limit fewer fit. Longer cycles across requests may escape detection. |
| Compatibility | Conventional list kinds work unchanged. A nonstandard kind now needs the exact, case-sensitive [signed v2 declaration](../modules.md). The schema, Go and TypeScript kits support it. Legacy or unsigned overrides fail. Upgrade the host before distributing a new package that uses this field. |

**Change exercise.** With the host fixed, changing the resource declaration alone allowed a nonstandard list response. No transport edit, endpoint exception or broader role was needed. For Flux, the staging commit changed the source manifest, kustomization and tests. The switch changed the HelmRelease, instructions and tests. Neither commit changed application code, privileges or storage.

### Live page exercise

Ran a temporary Go test overlay against the isolated K3s API using a short-lived service account restricted to listing Deployments and two custom resources in one namespace. Reading CRDs was forbidden. Created 101 Gadgets with list kind `GadgetCollection` and a string replica count to force fallback. One discovery request and two LISTs returned 100 and one distinct rows with no invented replica count. Removing the override produced an error and zero rows. A second resource with list kind `widgetCollection` and a typed Deployment list each returned one row. All four cases together used five LISTs. The [permanent regression tests](../../internal/modules/page_contract_test.go) need no cluster.

## Cost of validation

Medians from nine alternating paired rounds on the same M5 Max, Go 1.27.5, CGO disabled and two Go scheduler threads. Compared `c73621d` with `d38364f`. The RC101 tag precedes only test and documentation changes in the control. Each cell shows parent → candidate. The browser suite ran concurrently. Treat elapsed times as local observations.

| Operation | Milliseconds per operation | Bytes allocated | Allocations |
| --- | ---: | ---: | ---: |
| Apps page, 100 rows | 0.159 → 0.340 | 346,690 → 347,567 | 132 → 244 |
| Gateway page, 100 rows | 0.164 → 0.359 | 347,954 → 348,928 | 141 → 253 |
| Typed viewer, 100 rows | 0.458 → 0.473 | 114,350 → 133,474 | 421 → 424 |
| Fallback viewer, 100 rows | 1.010 → 1.024 | 517,879 → 573,003 | 4,538 → 5,048 |
| K3s Deployment LIST, one row | 0.851 → 0.866 | 23,703 → 25,338 | 157 → 186 |
| K3s custom LIST, 100 rows | 17.778 → 17.756 | 629,282 → 688,761 | 8,314 → 9,127 |

Used `BenchmarkListPage` with a 1,536-byte ignored field per row and `BenchmarkViewerPageDecode` with numeric and string replica fields. Applied equivalent fixtures to the old signatures through a test overlay. Each synthetic benchmark ran for 180 ms per round. For the live overlay, warmed each client twice and measured 15 calls per round. Both versions made one LIST per operation.

The synthetic Apps and Gateway readers took about twice as long. A two-second Apps CPU profile pointed to strict JSON validation, string scanning and literal decoding. Retained the checks because they detect conflicting identities. Allocated bytes rose by 16.7% for the typed viewer and 10.6% for fallback. The measured local K3s times do not establish a speed improvement or predict memory use on a Pi.

### Managed workload allocation check

The quality scan exceeded the 5% allocation review threshold. The original RC101 fixture omitted the list kind and version, so the repeat used the same corrected response on both sides through a test overlay. Nine alternating rounds of four iterations each gave these medians.

| Ten namespaces | LISTs per operation on both versions | Milliseconds | Bytes allocated | Allocations |
| --- | ---: | ---: | ---: | ---: |
| Serial | 60 | 77.76 → 77.94 | 608,070 → 645,854 | 7,949 → 8,924 |
| Two concurrent | 60 | 38.72 → 38.92 | 578,570 → 644,130 | 7,874 → 8,770 |
| Deployments only, two concurrent | 10 | 6.53 → 6.53 | 124,834 → 150,586 | 1,833 → 1,975 |

The fixture delays each request by one millisecond. An allocation profile comparison attributed the increase mainly to the strict object decoder, scanner and field tracking. The concurrent case allocates 11.3% more bytes and the filtered case 20.6% more. These measure allocation traffic. Check retained memory, CPU and tail latency on the Pi before wider rollout.

## Qualification

Tested code at `d38364f` on `codex/phase-15`. The [work plan](phase-15-plan.md) and independent review covered both repositories. Review follow-ups included release target restrictions, exact list-kind casing and cursor history.

- The offline checks, Helm checks, root and MCP race suites, updater tests, vet, build, conformance checks and 131 web unit tests passed. The offline job reused the web build from the browser job.
- Chromium passed all 654 main browser cases, including viewer, certificate, phone-width and both theme journeys. Seven fixture checks, the certificate platform test, four TypeScript viewer tests and the developer kit browser test also passed.
- The separate coverage run recorded 1,111 root Go tests passed and 10 skipped, with 73.24% statement coverage. MCP passed 12 at 79.05% and updater passed three at 67.88%. The [opt-in test categories](rc101-review/evidence.md) remain separate.
- All four browser delivery budgets passed. The 35 local performance cases ran on both revisions. Every recorded inventory LIST count matched. No new clone or complexity findings, unused web bindings, runtime cycles or dependencies. The 19 Go reachability candidates remain review-only. Generated outputs were clean and REST compatibility with RC101 passed. Keep the 81.8/100 assessment until reassessment.

### Limits and recovery

Removed the disposable cluster, local test credentials and kubeconfig. No shared deployment, public release or hosted CI run. Live coverage was ARM64 with the real RC100 and RC101 application images and a separate candidate reader test. The shared Git reconciliation path, external ingress, AMD64, a packaged Phase 15 build and two-hour Pi5 endurance remain unverified. Firefox, assistive technology and expanded visual checks were outside this change to the backend, release tooling and SDK. No console layout or workflow changed.

Before rollout run hosted checks and verify nonstandard viewer packages. Stop on a mixed revision, changed grants, lost claim identity or misleading page. Use the [release recovery procedure](release.md#4-recover) for Flux. For reader issues, disable an incompatible viewer and retain the rejection tests. Revert the reader independently if needed. Restore a compatible package before reverting to a host without the optional field.
