# Milestone 4 · Platform administration

27 December 2026 AEDT · [Plan and criteria](../superpowers/plans/2026-12-26-platform-administration.md) · [Design D](../development/governance/impact.html) · [Operator guide](../platform-administration.md)

The implementation is on `codex/milestone-4-platform-administration`. The integrated server, API and chart were tested at `032b924`. The final UI revision `34d3810` keeps step labels together on narrow screens and shows each condition once. The implementation adds no Go or web dependencies, default RBAC rules, controllers, persistent agents or new database buckets. No release or upgrade was performed.

[Compare namespace limits](platform-administration/limits.png) · [Review on a phone](platform-administration/review.png) · [Inspect a Widget](platform-administration/resources.png). These Chromium screenshots use synthetic browser data.

## Acceptance results

| Case | Result | Observed evidence |
| --- | --- | --- |
| F7-A | Pass | Disposable K3s served 500 Widgets through v1 and v1beta1. Discovery preferred v1. Metadata-only reads had no conditions. Explicit condition mode returned Ready, False and its transition time. The bundled signed Flux viewer opened against 500 synthetic GitRepositories and still returned rows after disabling exploration. |
| F7-B | Pass | The test marker in fixture specs, status, messages, reasons, labels and annotations was absent from projected responses, browser response bodies, server logs and the local activity database. Go fixtures also covered managed fields, verified upstream verbs and paths, and rejected forged IDs, wrong users and namespaces, subresources, cluster-scoped targets and direct changes. A limited Kubernetes account saw no definition name or count in a second namespace. |
| F7-C | Pass | Chromium found the last of 500 objects in five requests, returned keyboard focus, retained prior rows on an expired continuation and stopped enumerating after navigation. K3s allowed only metadata for an approved mapping with CRD access denied. Removing the beta version invalidated the old selection. Deleting and recreating an instance invalidated the old UID. An absent group and a simulated 503 left the healthy group available. |
| F10-A | Pass | Observed enforced CPU 2, memory 4Gi, storage 20Gi and LoadBalancer count 0. A server dry run admitted 100m CPU and 128Mi memory requests. Both a 3 CPU Pod and a LoadBalancer Service were rejected for exceeding quota. Chromium created a namespace with quota only, confirmed the second review by keyboard and reloaded Activity. Exactly one quota and no LimitRange existed, with no registry configuration. |
| F10-B | Pass | A Kubernetes account with namespace creation but no policy permissions received incomplete setup and no write token for the remaining work. The namespace contained no new RoleBinding, quota or LimitRange. Tests blocked protected and unclaimed namespaces, conflicting quotas, a missing StorageClass, malformed values, lost authorization, unavailable inventory and rotated profiles. |
| F10-C | Pass | Fault-injection tests dropped the first quota response, then denied defaults. Recovery after reopening the database completed only the missing work. Another test lost the final write response and verified rollback eligibility after readback. Recreated namespaces, drift and superseded receipts stopped stale operations. K3s rollback restored storage from 32Gi to 20Gi and preserved the Deployment, Service, bound claim and unrelated quota identities and values. |
| F10-D | Pass | Browser fixtures covered 320, 390 and 1440 CSS pixels, both themes, keyboard confirmation, 200% zoom equivalent, cancellation, replacement identity, Activity lookup, lost replies and export. The loopback browser used the real API on K3s, including a 5120-pixel resource layout. A live external edit produced drift. Synthetic Flux inventory on K3s produced an export that passed server-side dry run and wrote nothing. A conflicting quota blocked the export. |

## Live exercise

The candidate ran as a loopback process on macOS ARM64. The isolated Docker cluster used K3s v1.33.5+k3s1 and an ARM64 worker. The local kubectl client was v1.36, outside the server's recommended minor version range. Admission, readback and controller state were checked independently through Cluster Desk. No optional controllers were required. The Flux objects used in the local integration were synthetic. The test did not exercise a remote Git write or controller reconciliation of a new manifest.

1. Start with `-mode=local -allow-writes` on loopback, a disposable kubeconfig and a private `CLUSTERDESK_DATABASE`. Review and create a namespace through the setup API. Bind the second review to the returned UID and request ID. Inspect ResourceQuota status and dry-run Pod and Service admission.
2. Round-trip safe defaults through the F9 template exporter and importer. Rebind a disposable local-path claim and use a pinned multi-architecture BusyBox image in F3. Observe the Ready ARM64 Pod and resume publication after rollout. F5 reported the private ClusterIP Service on port 80 targeting 8080. F2 traced the Deployment, ReplicaSet, Pod, Service and claim. F7 remained usable with another configured provider absent.
3. Restart the server with the same database. Review and restore prior owned values. Check surviving identities and then simulate an external edit. Open the same database with the previous `dd8284d` binary and its signed viewer, return to the current binary and read the saved setup again. Policies stayed in Kubernetes.
4. In Kubelab v1.36.3+k3s1 verify the explicit `k3s-lab` kube-vip endpoint, all seven nodes, taints, capacity, controller health and thermal counters. Use a fresh namespace through the loopback candidate and the real Flux inventory. Admit two Pods without requests from the same verified multi-architecture index. Check the defaulted requests, actual node, running image and combined CPU requests of 200m. No RoleBindings were created.

| Worker | Architecture | Actual outcome |
| --- | --- | --- |
| radxa-cm5-4 | ARM64 | Ready on a project-runtime worker with 100m and 128Mi |
| k3svmhost1 | AMD64 | Ready with the existing virtualization taint and a Pod-specific toleration, 100m and 128Mi |

Both workloads stayed off control-plane nodes. The candidate console process itself ran on ARM64. These probes establish mixed-worker admission and placement. They do not establish a native AMD64 console endurance result.

## Cost and permissions

The API defaults to 50 instances and accepts at most 100 per page. The browser requests 100. Metadata negotiation has no fallback to full objects. Discovery checks approved mappings only and rechecks scope on page and detail requests. For the two-version Widget fixture, each page requires one group lookup, two version discoveries, four instance access reviews, two CRD access reviews, one definition lookup and one page read. These counts follow the exercised client path. Browser request counts were observed directly. The features add no idle timer or background scan after leaving these pages.

Two interleaved passes used the same 500 GitRepositories and 500 Widgets. Each measured 20 rounds per process after two warm-ups, with one and five concurrent loopback readers using the same local principal. RSS is the process reading after each series. This is a development comparison, not a Pi5 performance qualification.

| Route | Readers | p95 over two runs | Response bytes | RSS MiB |
| --- | ---: | ---: | ---: | ---: |
| Existing signed viewer at dd8284d | 1 | 23.79–26.38 ms | 21,546 | 50 |
| Same viewer at 032b924 | 1 | 26.02–26.87 ms | 21,546 | 47–52 |
| Existing signed viewer at dd8284d | 5 | 23.94–26.11 ms | 21,546 | 51 |
| Same viewer at 032b924 | 5 | 21.24–23.26 ms | 21,546 | 52–53 |
| Widget conditions, 100 rows | 1 | 30.96–34.41 ms | 20,683 | 52–53 |
| Widget conditions, 100 rows | 5 | 31.74–34.01 ms | 20,683 | 54 |

No repeated regression above 10% appeared on the existing route. The [configuration guide](../platform-administration.md#required-access) lists optional grants. The chart only mounts an existing profile ConfigMap and configures the approved types when requested. Managed workload enrolment, registry allowlists and GitOps ownership remain separate. In-memory installations can inspect and export profiles but cannot apply them without persistent receipt storage.


## Verification and cleanup

Go 1.27.5, Node 24.24.0, Helm 3.22.1, oasdiff 1.41.0 and headless Chrome were used on the Mac. The managed Python environment supplied the interpreter to Make. The first integrated pass overlapped a local asset rebuild. Two unrelated Chromium cases timed out while testing viewer recovery and SSH key download. Both passed on restored assets. The clean `make verify-development` rerun passed at `032b924` in a separate checkout. It included Go and MCP race tests, vet, generation, release and chart checks, Python fixtures, 107 web unit tests, 390 main Chromium cases, one certificate browser case, three SDK tests and one developer browser case. No tests in those browser suites were skipped.

The final two display adjustments were checked separately. On `34d3810` the production web build, 107 web unit tests, the 16 selected browser cases, client and handler race tests, Go vet, framework checks, generated contracts, chart tests and strict Helm lint passed. oasdiff reported no breaking changes. Gzipped dashboard, Marketplace fallback, signed and installed routes measured 146,683, 165,621, 173,693 and 182,094 bytes respectively, within all four budgets. Repeated the live mobile setup, 500-instance search and workload exercise after the UI adjustment.

```sh
mise exec -- make verify-development
go test -race ./api/client ./internal/app ./internal/kube -run 'NamespaceProfiles|CustomResources|Platform|Policy' -count=1
go vet ./cmd/clusterdesk ./api/client ./internal/app ./internal/kube
helm lint deploy/chart --strict
bash scripts/test-chart.sh
cd web
mise exec -- npm run build
mise exec -- npm test
mise exec -- node --test --test-name-pattern='custom-resources|namespace-profiles|namespace directory|namespace administration|viewer directory recovers independently|SSH library generates|performance budget' tests/browser.test.mjs
```

The API and browser fault cases use [Go request fixtures](../../internal/app/namespace_setup_test.go), [scope checks](../../internal/app/custom_resources_test.go), [journal tests](../../internal/app/namespace_journal_test.go), [Chromium profile fixtures](../../web/tests/offline/namespace-profiles.suite.mjs) and the [browser suite](../../web/tests/browser.test.mjs). Live actions above were separate qualification exercises. Do not install or replace synthetic CRDs on a shared cluster.

The Kubelab namespace was deleted after checking its UID and contents. The same 158 Deployment and StatefulSet UIDs, 101 claim UIDs and 20 ready Flux revisions remained. No existing container restart count increased. The AMD64 throttle counter did not advance. Local teardown verified 1,002 synthetic instances across three fixture definitions, removed those definitions and seven disposable namespaces, confirmed volume reclamation, then removed the two labelled containers, private network, temporary test credentials and database.

Pi5 upgrade, release publication, live ingress and endurance testing remain outside this development run. No production registry assignment, external Git change or persistent lab configuration was made.
