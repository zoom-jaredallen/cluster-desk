# Phase 6 · Reviewed installation and observation

16 December 2026 · Base `c59c30a` · [Ledger](../app-marketplace.md#phase-ledger)

## Decision before enabling writes

Inspected [Homarr 8.46.0](https://github.com/homarr-labs/charts/releases/tag/homarr-8.46.0) at the verified candidate digest. With the database enabled and an existing encryption Secret, the render creates a PVC, a Service and a Deployment using the namespace default account. The workload template selects a named service account only when RBAC is enabled. That setting also adds Kubernetes integration permissions. The private profile requires a dedicated account with token automount disabled. Do not enable RBAC as a workaround. The chart also needs separately verified key attachment, claim creation and coordinated recovery. Hold the Homarr gate. Exercise shared controls on the restricted Jellyfin fixture without claiming pilot qualification.

## Acceptance tests

A fresh identical review authorizes one operation for five minutes. Reject changed or incomplete plans, forged confirmations, unavailable durable storage and unqualified controller inputs before dispatch. Bind replay to the original actor and intent. Test concurrent and lost responses, restart, UID replacement and delayed readiness. Keep the release disabled without proven controller parity. No UI changes.

## Standards

The two independent reviews of `c59c30a...7b6e832` found that later HelmChartConfig overrides and changed catalog roots could go undetected. Reproduced a stale confirmation accepting a new source root with the same package. The planner now refreshes mounted trust, includes the selected root revision and hash, and refuses stale data on refresh failure. The observer checks for overrides again. Registered preview with the server audit wrapper, separate from acceptance. Separated preview and confirmation code.

## Spec

Recovery previously left the name permanently reserved. Added `recoverOperation` to review and confirmation. A new plan must independently find no conflicting objects. An atomic transaction checks the exact prior request, namespace UID, actor, package and target. Only an unsent reservation or definitive admission denial can be superseded. A second transaction records uncertainty before dispatch. A timeout never automatically resubmits. A known HelmChart must match UID, marker and spec. An authorized local or managed administrator can observe with writes disabled. The journal lives in the local state database and survives Activity pruning. It does not transfer with a backup. Keep new submissions disabled on replacement hosts until existing resources have been reconciled.

Observed inventory includes Helm ownership, object UIDs, the Deployment's Pod spec and selector, resource requests, service account and private Service settings. Store hashes instead of raw objects. A missing previously observed resource or changed UID triggers investigation. Report ready endpoints only for an available Deployment and an owned EndpointSlice with a ready address. This covers selected runtime effects. It does not attest every admission mutation, authenticate clients or guarantee application readiness.

## Isolated ARM64 evidence

The [opt-in Pi fixture](../../../internal/app/application_install_live_test.go) runs with an independently verified upstream Jellyfin 3.7.0 archive, two empty disposable claims, synthetic resolver and test-only authority. Use the [lab rules](../testing.md#project-lab-access). Provide a private socket and unique namespace to the same harness as Phase 5. Label the namespace and both claims `marketplace.clusterdesk.local/fixture=temporary` and set `DESK_INSTALL_TEST_UID` to that namespace's UID. The fixture checks both file hashes in the private socket directory before using the adapter. It is never part of the product server. The coordinator owns teardown.

- Rendered release `test` using the example claim names, settings and image lock with Helm 3.19.0. Kubernetes 1.34 and 1.37.3 outputs matched. SHA-256 of the render was `13403bf87bf2e8fed4e637e63170c1145714af70ec8057252b5686ad83f6a8f4`.
- On K3s v1.37.3+k3s1 the first attempt reported drift. The CRD defaults the Helm storage driver to `secret`. Made that explicit and retained `failurePolicy: abort`. Used the pinned ARM64 klipper-helm image digest in the test. No Helm storage Secret was fetched by Cluster Desk.
- Subsequent runs returned one operation and one HelmChart UID for two confirmations. SHA-256 of the controller's decoded chart ConfigMap was `d649534398b4e04f08ab6a38f7344f09ac7d6d9767dc000820c7e61d9f7a8b8b`. The HelmChart values digest was `60169fda0e1634f15c91ed8b12da73f501b0c4675ef17a960e09ba14d8f98dca`. Both matched the review. The first service proxy check used a numeric port and was inconclusive. Repeated with the named Service port.
- Final run in 24.94 s including delayed readiness. Observer confirmed the owned inventory and endpoints. The private Service proxy returned HTTP 200 on `/health`. Independently checked ClusterIP, tokenless account, read-only media and exact image. Removing the HelmChart retained both claims. Removed the disposable namespace and verified the original Cluster Desk Pod was unchanged. No customer files, external exposure, sign-in or playback.
