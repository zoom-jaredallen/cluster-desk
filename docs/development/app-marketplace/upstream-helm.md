# Installing upstream Helm charts

## Phase 1 · Native K3s

The catalog references the project's official chart. The registry protocol describes where to obtain the chart. It does not select an installation controller. An OCI chart can be verified and submitted to the [K3s Helm controller](https://docs.k3s.io/add-ons/helm) as the original archive in `HelmChart.spec.chartContent`. Pass a small values overlay in `valuesContent`. Keep the full upstream defaults available for inspection. Keep rendered manifests read-only.

A profile declares its supported controllers. The qualification scenario chooses one. For new home-lab profiles, use the built-in K3s controller by default. An existing release keeps its recorded owner. Detect an existing release, conflicting HelmChartConfig or competing controller before a write. Do not fall back to a different controller on error. A cluster with no K3s controller will need a separately tested standard Helm adapter.

### Seerr

The [official Seerr chart](https://docs.seerr.dev/getting-started/kubernetes/) is distributed over OCI. Package 1.0.1 uses the same 3.11.1 chart, image, volume, resource settings and private service as package 1.0.0. Only the controller and package identity change. Native qualification uses an isolated K3s server per architecture with Flux absent. Install, verify public settings over the private Service, write a volume marker, exercise a second Helm revision, restart the StatefulSet, return to the earlier revision and verify the marker after each change. Remove the controller resource and verify workload removal and claim retention. A repacked rehearsal fixture exercises revision changes without asserting a new upstream release.

On 18 December 2026 the [candidate build](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50173363803) reproduced package `sha256:70ed2d51d48124d73ae09dd9f50699f4e7a2e63eefaa12907921c2f9c2abf79d` using the [updated developer kit](https://github.com/zoom-jaredallen/cluster-desk/commit/8a457894b3ad7684f68dffacc1c8d3c8f5bd7a48). Both [ARM64](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50173362233/job/154727154622) and [AMD64](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50173362233/job/154727154748) completed the native lifecycle with identical input proof `1705b665971cfc6b5aeb60d401de38cd0e1bf10186364619c1a688b7a3169a83`. This rehearsal excluded the publisher, existing workloads, account connections, request approval and full backup restoration. See the [catalog transition](https://github.com/zoom-jaredallen/cluster-desk-apps/commit/e57c72a9c1f6a677f694abcb46cb4ef75966f771).

Sign the full inventory, including the optional Helm connection test. Exclude only recognized standalone test Pods from the installation inventory. Never execute `helm test` as part of this path. Reject unknown hooks, mixed lifecycle hooks and unapproved workload images. Keep the credentials decision independent of hook handling.

A previous Flux package or grant does not authorize a K3s install. A new controller requires a new immutable package, dual-architecture evidence, explicit Preview enrollment and matching local approvals. Rehearsals do not publish. Never change a controller as a side effect of refreshing the catalog.

## Reusable guided setup

Keep policy and cluster-specific resources in Cluster Desk. Keep application-specific behavior in chart values and the small set of inputs a user needs to change. Prefer the upstream database mode, image version, Service and persistence mechanisms. Only override them for a documented requirement. A fixed digest can lock the upstream image version without changing it.

The following are acceptance criteria for additional guided profiles. The initial Seerr profile uses a dedicated existing settings claim and a private HTTP service. It does not create DNS records, certificates or accounts.

| Decision | Default | Before applying |
| --- | --- | --- |
| Release and namespace | Chart recommendation when available, otherwise the lowercase app slug | Check ownership and name collisions. Require no name retyping. |
| Compute and image | Upstream image version and a verified multi-architecture index | Check architecture, taints, storage topology and available resources together. Avoid a node selector when the scheduler can choose. |
| Storage | Cluster default class for new claims, explicit selection for existing data | Show requested size and retention. Handle missing or ambiguous defaults and delayed binding. Record existing claim UIDs. |
| Secrets and ConfigMaps | Chart-supported references to existing resources | Validate names, required keys and access. Keep secret material out of values, logs, exports and Preview. Never overwrite an unrelated resource. |
| Access and DNS | Private service until the user chooses a route | Discover supported protocols and route providers. Present local and public zones separately. Preview the record, target and owner. Require explicit public exposure and prevent duplicate writers. |
| TLS | Use cert-manager only for a compatible, selected route | Check issuer scope and readiness, hostname coverage and target Secret. Verify issuance before advertising HTTPS. Preserve user-managed certificates. |
| Maintenance | Show the newest compatible verified stable chart for a new install | For an installed release, preserve the pinned version. Preview effective values and manifest differences, data migration requirements and restore steps. Apply only after review. |

These capabilities should share adapters across applications. Do not introduce a chart fork, copy a chart's entire values file, or require a custom controller per application. For each new adapter, test missing capabilities, denied reads, changed identities, conflicting ownership and safe cleanup in addition to the successful path.

## Phase 2 · Optional Flux handoff

Export the chart reference, verified digest, release name, target namespace, Helm storage namespace and explicit values. Use the original chart with a suspended [Flux HelmRelease](https://fluxcd.io/flux/components/helm/helmreleases/) and verified source. Resolve any `valuesFrom` references in the correct namespace. Export references only. Avoid placing secrets in Git. Never commit rendered workloads alongside a controller that owns the same release.

1. Verify the source controller, access, release history, storage driver, ownership markers, current values, data backup and exact Helm storage namespace. Stop if the source cannot be safely detached.
2. Produce the proposed Git files and a read-only comparison. Check generated names, Helm revision and chart labels, hooks, volumes, Services, DNS ownership, TLS and permissions. Leave Git publication and reconciliation off until approved.
3. Rehearse transfer on a disposable release. Prove that the old controller has stopped reconciling without uninstalling the release. Ordinary K3s HelmChart deletion can [uninstall the application](https://github.com/k3s-io/helm-controller/blob/master/pkg/controllers/chart/chart.go). Do not strip finalizers or assume deletion is a handoff.
4. Permit one active writer at a time. Activate Flux only after proving the old writer is inactive. Verify Helm history, endpoints, claim UIDs and a retained data marker. Rehearse rollback to a single owner. If safe transfer cannot be demonstrated, offer export only and document a separate backup and restore migration.

The first implementation must leave automatic upgrades off and preserve Discover. An upgrade, export, ownership transfer and removal are separate operations.
