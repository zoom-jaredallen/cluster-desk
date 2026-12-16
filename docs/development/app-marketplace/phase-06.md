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

## Pilot substitution and functional test

On 16 December the owner approved a replacement while Homarr remains pending. The [candidate catalog](https://github.com/zoom-jaredallen/cluster-desk-apps/tree/d0c5d87/applications/stirling-pdf) now includes Stirling PDF 4.1.0 with a dedicated service account and an explicit token opt-out on the Pod. The [Kubernetes service account rules](https://kubernetes.io/docs/tasks/configure-pod-container/configure-service-account/) give that setting precedence. Reject an implicit default identity or ambiguous token configuration. The [upstream release](https://github.com/Stirling-Tools/Stirling-PDF-chart/releases/tag/stirling-pdf-chart-4.1.0) and image index were checked before testing. The [candidate CI](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/49780205506) renders Jellyfin, Plex and Stirling PDF.

Use the same isolated fixture with `DESK_INSTALL_TEST_PROFILE=stirling-pdf` on the Pi. Place the candidate package in `package.json`, the verified chart in `chart.tgz` and the exact Helm 3.19.0 output for release `test` and namespace `media` in `render.yaml`. Test hashes are pinned in [the harness](../../../internal/app/application_install_live_test.go). Only the three explicit namespace fields are rebound. This profile uses the settings claim. The second empty claim is a retention control.

- With the extended fixture on base `3616220` the first run took 303.94 seconds. The private status check succeeded, then anonymous merge returned HTTP 401. A healthy endpoint alone would have overstated success.
- A fresh install took 73.67 seconds. Duplicate confirmation returned one operation and one controller owner. The chart SHA-256 was `53f5107f371380e8b25789bd79fa22bd9c0ad8baabb0409eec578e71c10c998c` and values SHA-256 was `972f3e79e4b8fd4931db2e83100266cd11dbf357c65c806060b2af84faf01f42`. Controller bytes matched. Verified the tokenless Pod and private Service.
- Through a loopback-only connection, sign-in to the disposable instance and merging two synthetic one-page PDFs both returned HTTP 200. Parsed the result independently with pypdf and verified exactly two pages in alpha then beta order. Credentials, documents and tokens stay out of this record.
- On both runs the original Cluster Desk Pod retained its UID. Removing the HelmChart retained both claims. The teardown stopped the temporary connections and deleted the UID-checked namespace. This checks fixture disposal. In-app temporary file expiry, credential rotation, durable recovery and a native AMD64 execution still need evidence.

## Controller review and remaining gates

The [host checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49779559204) passed after the second review. The observer now checks the exact owner and endpoint Pod UID of the single-replica StatefulSet, including ordinal zero. Plex is limited to existing storage and a read-only media library. An offline render does not prove a private server claim, restart or playback.

The [Flux adapter](../../../internal/app/application_flux.go) verifies a digest-pinned [OCIRepository](https://fluxcd.io/flux/components/source/ocirepositories/) with a copied chart layer, the [HelmRelease](https://fluxcd.io/flux/components/helm/helmreleases/) spec, scoped account permissions and observed revision. Preserve current failure or stall conditions. On a repeated Git request, check for the matching release before preparing another proposal. Git stays pending until observed. Fixture tests cover these paths. No live Flux source, Git write or release promotion occurred.

**Decision.** Accept isolated K3s evidence for the design walkthrough. Keep new production dispatch disabled. The server has no qualified adapter and returns 503 on a new review without one. Require proof of isolated rendering, admission, immutable input parity and the supported controller and profile matrix before activation. Remove planning policy to stop new plans. Retain scoped observation and investigate unknown outcomes without redispatch. Complete native pilot tasks and cleanup checks before counting any app.

## Private Plex StatefulSet observation

Used the [Plex candidate](https://github.com/zoom-jaredallen/cluster-desk-apps/tree/d0c5d87/applications/plex) at template version 1.0.1 and chart 1.9.0 with `DESK_INSTALL_TEST_PROFILE=plex`. Follow the same isolated procedure with the two claims, the exact package, archive and render in the test socket directory. Outputs for Kubernetes 1.34 and 1.37.3 matched. The profile excludes external routes and uses no claim token.

The first live observation stopped for StatefulSet drift after 2.39 seconds. A regression test reproduced different fingerprints for an empty template annotations map and its omitted API representation. Normalize only the empty map. A nonempty annotation still changes the digest. Keep the ordinal, revision, controller UID and endpoint target checks. This chart has no readiness probe. Allow bounded waits for an unavailable HTTP listener after the endpoint appears.

The second isolated run passed in 10.61 seconds. Two confirmations produced one owner. The controller chart SHA-256 was `d6b026d8ddb212d496b6aae5f23f4168506211df24bc1588ec79928309a27ff6` and values SHA-256 was `4de85935b1a4a12b1803bf33aaa9f20d547fe0fe864cb29b34ee16c153a26a53`. Both matched the reviewed inputs. The private Service proxy returned HTTP 200 for `/identity`. Verified the pinned image, dedicated account with no token, read-only library, private Service and original host Pod identity. Both uninstallations retained both test claims before the respective temporary namespaces were removed. The host remained ready. No private account was linked. Server claiming, direct play, restart, remount, restore and AMD64 execution remain open.
