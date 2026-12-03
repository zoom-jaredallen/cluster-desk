# Local validation · 3 December 2026

The application was developed in this standalone repository. The workstation runs macOS on ARM64; the container engine is an ARM64 Colima VM. Results below distinguish read-only observations, Kubernetes validation and simulated integration tests.

| Area | Evidence |
|---|---|
| Live Kubernetes reads | Accessed the operator's K3s lab using a loopback server backed by a private kubectl proxy socket. A sample returned 7 nodes (6 ARM64, 1 AMD64), 3 VMs, 5 DataVolumes and CPU samples for all nodes. Inventory totals and workloads vary over time. The UI also rendered workload, certificate and Flux resources. |
| Permissions | Unprivileged impersonated caller received HTTP 403 for nodes, VMs and DataVolumes in the lab. HTTP tests cover denial of anonymous cluster inventory, read-only writes, invalid origins and non-loopback Host in local mode. Requests carry the caller's credential. A local TLS OIDC provider fixture exercised discovery, PKCE, nonce, signed ID tokens, session cookies and logout. |
| VM and disk admission | The lab API admitted an upload DataVolume and halted ARM64 and AMD64 VM templates around an existing ready disk using server-side dry-run. No VM, disk or controller was installed by these checks. |
| Stream and attach | The Go storage test compares the exact payload delivered via a TLS test upload proxy after obtaining a PVC-bound token. Tests cover ISO CD-ROM versus QCOW2 disk, stopped/running VM checks, resourceVersion preconditions, stale VM/DataVolume identities and repeated attachment. Chromium workflow tests use controlled API responses and inspect the actual file payload, headers and device selection. |
| VM consoles | Verified ticket binding, expiry/reuse, denied caller, replacement detection and binary data flow using a simulated KubeVirt endpoint. Browser decoders load separately. A live operator's active console was not opened. |
| Inventory watches | Live, read-only list/watch initialization and cancellation succeeded. Tests cover invalidation, expired resource versions and authorization boundaries. The application bounds simultaneous listeners and sends invalidations rather than VM contents. |
| Integrations | A real local stdio MCP client negotiated with the optional adapter, enumerated its four tools and exercised each against the running read-only API. Custom read-only module discovery and missing-API behavior passed. Catalog results are API-presence signals, separate from controller readiness and lifecycle ownership. |
| Packaging | Native ARM64 and emulated AMD64 Linux container health and frontend checks passed. Anonymous protected routes returned 401. Native TLS serving, chart rendering, Helm lint, actionlint and Kubernetes client dry-run of rendered chart objects passed. Local image assembly exercised both platforms. The remote tag workflow has not been run. |
| Build and tests | Frontend TypeScript/Vite production build, Go race suites, go vet, frontend unit tests and eight Chromium workflow tests. Core application JS is approximately 81 KiB gzip; reads do not load either console decoder. |

## Open release gates

- Execute write-enabled end-to-end CDI uploads in an isolated, KVM-capable cluster. Verify PVC byte ranges, real guest boot, serial/graphical console I/O and attachment on both native guest architectures. Earlier CDI sandbox tests predate this application and cannot stand in for this run. The prior sandbox kubeconfig's local endpoint was unreachable during this implementation.
- Exercise browser OIDC with the intended identity provider and Kubernetes audience, real ingress uploads with the selected CA and maximum file size, logout during an active console, and denied identities in the deployed chart.
- Measure the defined Raspberry Pi 4 load/soak and large-file budgets. Neither workstation RSS nor Colima results establish Pi performance. No claim of an 8 GiB successful transfer or performance advantage over another viewer.
- Qualify a native AMD64 job, remote release/signing and offline install before publishing. Add marketplace reconciliation and package lifecycle operations separately. The current catalog has no install or uninstall action.
