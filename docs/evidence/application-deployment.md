# Milestone 2 qualification

27 December 2026 AEDT · Base `7b19632` · Branch `codex/milestone-2-application-deployment`

The [implementation plan](../superpowers/plans/2026-12-26-application-deployment.md) defines ten cases. The [operator guide](../development/application-deployment/README.md) covers setup, permissions, recovery and backup. The design uses one deployment draft for arbitrary container images. See the [phone](application-deployment/guided-phone.png), [desktop](application-deployment/guided-desktop.png), [advanced YAML](application-deployment/advanced-yaml.png) and [5K](application-deployment/guided-5k.png) captures. They use synthetic fixtures.

## Acceptance evidence

| Case | Result | Observation |
| --- | --- | --- |
| F6-A · Image evidence | Pass | Disposable TLS registry tests returned dual-platform, AMD64-only, non-Linux and single-manifest results. Only manifests and the single image configuration were requested. A read-only Docker Hub profile listed five BusyBox tags and resolved 1.36.1 to the independently inspected index. K3s workers ran the pinned image on both architectures. |
| F6-B · Read boundary | Pass | Tests rejected unapproved repositories and namespaces, credential changes, unexpected challenge targets, redirects, oversized replies and timeouts. Cancellation propagated. The fixture verified the request destinations and read-only scope. No new default registry, credential or RBAC grant. |
| F6-C · Stale image | Pass | Chromium selected a registry tag and changed its digest before confirmation. The draft kept two replicas and issued no stale apply. Reviewing the replacement worked. An additional final-validation conflict followed by a missing receipt returned to the draft without replay. Partial cache evidence stayed qualified. The live browser used digest-only mode. |
| F3-A · Private HTTP | Pass | Chrome created a two-replica Deployment from the form, used YAML for the BusyBox startup command and mounted a bound Longhorn RWX claim. The test supplied ConfigMap and Secret keys by reference. Two ready endpoints served HTTP via the Kubernetes Service proxy. Pod replacement preserved the marker. No NodePort, Ingress or external address. |
| F3-B · Validation and scope | Pass | Tests rejected invalid probes, quota excess, selector collisions, stale claims, invalid references, changed images, altered ownership, unsafe volume placement and insufficient grants. Viewer calls never reached the cluster. Denied publication left the Deployment intact. A live invalid probe produced HTTP 400 before creation. |
| F3-C · Recovery | Pass | In each browser namespace, the harness discarded the successful Deployment and Service responses and reopened both receipts. Replaying the original creation returned the same UID. One Deployment, one private Service, expected Pods and the original claim remained. Additional Go tests covered lost upstream reads, replacement UIDs, Service interruption, foreign ownership, finalizers, dangling Ingress routes and cascading deletion risk. |
| F3-D · Mixed workers | Pass | A separate run used a pinned image, local-path storage and no optional application integration. Both architectures independently passed private publication, HTTP, restart, withdrawal and deletion. Chromium covered Marketplace discovery and install plus Workloads scaling and edit validation. |
| F9-A · Reuse | Pass | Chrome exported portable settings from the first namespace and imported them into a second. The receiving form required new bindings. The two workloads used distinct Secret, ConfigMap, claim and PV UIDs, independently served distinct persistent markers, and required separate live deployment reviews. Managed API and browser fixtures reused revision 1 after publishing revision 2. |
| F9-B · Data and access | Pass | Tests used planted markers in credentials, bindings, commands and unsupported fields. They checked the portable file, browser submissions, receipt records and backed-up database. Malformed and future versions, stale revisions, unauthorized detail reads and revoked access were rejected. Revocation and archive work at the version limit. Activity records use operation and identity metadata. |
| F9-C · Library recovery | Pass | Managed browser fixtures exercised keyboard revision choice, rebind, revoked reads and archive. File mode covered 320px, zoom, malicious imports and preserving safe input. The two live workloads ran without a persistent library. The Go fixture upgraded a disposable schema-one copy and reopened a cold copy with the prior profile, template history and revocation intact. |

## Lab method and timing

The coordinator checked the explicit `k3s-lab` context and expected kube-vip endpoint, node readiness, labels and taints. Kubernetes client v1.36.1 and K3s v1.36.3+k3s1 reported seven Ready nodes. All test Pods used worker placement. The AMD64 worker required a named Equal NoSchedule toleration. The standard AMD64 storage class retains volumes, so both local-path cases used a disposable Delete class. Shared tests used the Longhorn Delete class. No controller was removed.

The local loopback binary at `50c0175` ran against a temporary, single-context kubeconfig. Each fixture generated a fresh namespace and tracked its UID. The browser fixture used the same binary as the API fixture. Timings run from submission of the valid deployment workflow to the first verified HTTP response, excluding volume setup. These are individual observations.

| Workflow | Replicas | First HTTP | Restart | Removal |
| --- | ---: | ---: | --- | --- |
| ARM64 worker, local-path RWO | 1 | 5.8 s | Same marker | Service and Deployment removed separately |
| AMD64 worker, local-path RWO | 1 | 3.8 s | Same marker | Service and Deployment removed separately |
| ARM64, Chrome with Longhorn RWX | 2 | 21.5 s | Same marker | References retained |
| ARM64, Chrome with imported template and new RWX claim | 2 | 40.8 s | Independent marker preserved | References retained |

An earlier three-namespace API run and browser pair also passed. Two early browser harness attempts stopped at element selection. Both cleaned up before retry. The final cleanup check found zero test namespaces and zero associated PVs. Before and after, 269 non-completed Pods included the same four unready Pods. One baseline Pod UID changed, with one new Ready ReplicaSet-managed Pod observed. No persistent change to Flux, the Pi, production workloads or the installed console was requested.

To repeat, follow the [lab rules](../development/testing.md#project-lab-access), verify the target, build a loopback-only candidate using that same context and capture the raw multi-platform index. Run from the repository root with Node 24 and managed Python. The browser pair requires Chrome and installed web dependencies.

```sh
docker buildx imagetools inspect --raw docker.io/library/busybox:1.36.1 > "$INDEX"
IMAGE="docker.io/library/busybox@sha256:73aaf090f3d85aa34ee199857f03fa3a95c8ede2ffd4cc2cdb5b94e566b11662"
uv run --managed-python python -B scripts/e2e/image_deployment.py \
  --context k3s-lab --expect-server "$VERIFIED_SERVER" --port "$PORT" \
  --image "$IMAGE" --index "$INDEX" --amd-class local-path
MISE_NODE_VERSION=24 mise exec -- uv run --managed-python python -B scripts/e2e/image_deployment.py \
  --context k3s-lab --expect-server "$VERIFIED_SERVER" --port "$PORT" \
  --image "$IMAGE" --index "$INDEX" --shared-class longhorn --browser-pair
```

## Resource checks

A local Go 1.26.4 loopback harness compared `7b19632` and `6560ebe` using two Go processors, eight warmup batches and 70 measured batches. Values are medians of five alternating runs, with one and five reader identities. RSS includes the synthetic test process. These measurements exclude network latency and physical Pi resource use.

| Read | Upstream calls | Bytes | Base p95, ms | Candidate p95, ms | Base → candidate RSS, MiB |
| --- | ---: | ---: | --- | --- | --- |
| 500 Deployments | 5 | 93,547 | 1.95 / 4.75 | 2.12 / 4.83 | 39.22 / 44.80 → 39.75 / 45.55 |
| 100 VMs and 400 claims | 9 | 27,292 | 1.72 / 4.07 | 1.67 / 4.08 | 39.27 / 43.17 → 39.84 / 43.63 |
| First 50 of 500 repositories | 1 authorization | 5,144 | New | 0.46 / 1.06 | 37.80 / 40.73 |

The registry traversal returned all ten pages. Existing request counts and payloads stayed constant. Twelve additional paired measurements reduced the single-reader Deployment p95 difference to 0.28%. There was no sustained regression above 10%.

## Limits

- Registry configuration and durable template identity are optional. The shared lab used a loopback candidate in local mode. Managed account sharing and revocation were verified with fixtures. The normal Desk archive excludes template history and receipts. Use the documented cold backup for those records.
- The editor supports one regular container in a Deployment and its optional ClusterIP Service. Namespace rebinding, raw manifests outside that scope, and public exposure cannot bypass the server review. Commands and arguments must be re-entered when reusing a template.
- Only approved metadata endpoints are contacted. Redirected configuration blobs cannot be inspected. A manually supplied digest does not establish registry access or platform compatibility.
- Private access means no external route was created by this operation. Existing cluster policies and other controllers still govern reachability.

## Verification record

The local run used macOS ARM64, Go 1.26.4, Node 24.24.0 through mise, uv-managed Python 3.14.11, Helm 3.22.1, oasdiff 1.41.0 and Chrome. The first combined run started at `6560ebe`. The live deployment and recovery checks ran at `50c0175`. The final UI and test changes through `74c8f9b` added summary detail, recovery after an explicit missing-receipt check, a template archive warning and further fixture coverage. These changes received focused browser checks. The live candidate predates those last UI changes.

- `make verify-development` passed framework checks, builds, Go and MCP race tests, vet, console updates, contracts, release scripts, chart checks and 100 web unit tests. The browser suite ran all 362 tests. It passed 361 and failed a pre-existing calendar selector that matched three January headings in this locale.
- Reproduced the calendar failure independently and corrected the test in `7b1f245`. The production calendar did not change. A focused run passed all eight deployment, template, Marketplace, Workloads and calendar checks. The certificate-platform test, developer checks and developer browser test ran separately and passed. The [post-merge run on `0e85a30`](../candidate-qualification.md#milestone-2-on-pi5) subsequently passed end to end, including all 362 main browser cases.
- `go test -race ./internal/app ./internal/kube` passed at `50c0175`. The additional template migration and quota fixture passed under the race detector. The final 78 Python e2e fixture tests, Go vet, API generation check and handbook checks passed. The contract comparison against `7b19632` reported no breaking changes. Rendering the chart with the registry option added only the environment variable, read-only Secret mount and volume.
- Chromium checked widths of 320, 390, 1,440, 2,560 and 5,120 CSS pixels. Additional captures used a 5,120 × 2,880 viewport. Light and dark mode, keyboard interaction, zoom and narrow layout checks passed. A 5K browser viewport simulates the layout without requiring a physical 5K display.
