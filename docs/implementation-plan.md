# Cluster Desk implementation plan

**Decision date** 3 December 2026
**Goal** Build a lightweight Kubernetes console for a solo operator. Its first complete workflow is uploading a local disk image, attaching it to a VM and reaching the guest console on a mixed ARM64/AMD64 cluster. Containers, certificates, GitOps and third-party integrations should fit the same application.

**Architecture** Ship a single Go service containing a static web client. Kubernetes owns resource state. Modules register capabilities with the application. The REST API, UI and optional MCP server invoke the same authorized operations. A future marketplace distributes modules and offers a separately privileged workflow for installing cluster software.

**Design inputs** Enterprise navy/cyan resource inventory, architecture-aware VM table, disk upload/attachment drawers and a cluster metrics dashboard. Production status comes from cluster observations.

## Implementation status · 3 December 2026

The 1.0 candidate adds [storage and recovery](disk-management.md), [network management](networks.md), [diagnostics and metrics](monitoring.md), [stateless pools](vm-pools.md) and [operational checks](operations.md). See [qualification and remaining release gates](candidate-qualification.md).

The 0.5 preview adds [VM administration](vm-administration.md), bulk power actions, activity history and an optional [managed ingress profile](managed-ingress.md).

The public preview implements M0–M6 with the qualification limits below. Checked items in section 7 have implementation and test evidence. Open items include partially qualified work. The original estimates describe the design process.

The [0.4 VM workflows](advanced-vms.md) extend M2 and M3 with a creation wizard, native instance types, topology and firmware editing, guest details, migration, disk hotplug and reviewed template YAML. See the [qualification record](validation.md) for the tested combinations. Treat migration as experimental until repeated transfers preserve an active guest workload on compatible hardware.

| Area | Delivered and verified | Remaining qualification |
| --- | --- | --- |
| M0–M1 | Native ARM64 and AMD64 images, Helm, read-only inventory, namespace isolation, watch revocation and Dex sign-in | Repeat on the next controller combination. [Validation](validation.md) · [OIDC](oidc.md) |
| M2 | QCOW2 and ISO upload, PVC readback, reviewed local placement, attachment and both KVM guest architectures | Shared Longhorn raw devices require runtime support. Isolated CSI block checks passed. [Guest tests](sandbox-validation.md) · [Block tests](raw-block.md) |
| M3 | Serial, VNC installer, reconnect, rollback and small-node benchmarks | Pi 4 measurements and browser paint comparisons remain open. [Performance](performance.md) |
| M4–M5 | Workloads, certificates, Flux inventory, signed viewer packages, REST client and read-only MCP | Module measurements used a Radxa CM5. MCP OAuth parity used a test issuer. [Modules](modules.md) · [MCP](../integrations/mcp/README.md) |
| M6 | Curated catalog, GitOps export, Flux reconciliation and a separate administrator CLI for standalone cert-manager | An interrupted pending Helm release requires manual review. Native AMD64 controller testing remains open. Third-party publishing is future work. [Marketplace](marketplace.md) |

## 1. Release boundaries and assumptions

| Release | Operator outcome | Completion evidence |
|---|---|---|
| Lab MVP | Install one chart, see actual host architecture, upload a QCOW2 or ISO, attach it, start a matching VM and reach its console. | Repeat on ARM64 and AMD64, compare PVC contents to a known source and retain benchmark results. |
| Extensible beta | Enable containers and certificates independently, use a documented REST API and a read-only MCP client, install a custom read-only module. | A contributor adds a resource viewer using the published module contract and conformance suite without editing core source. |
| Marketplace preview | Browse a curated catalog, discover already-installed services, preview an installation and follow reconciliation to readiness. | Exercise cert-manager on a disposable cluster, Flux on an existing GitOps cluster, and a separately authorized Flux bootstrap on a new cluster. |
| Broader Manager parity | Add snapshots/restores, pools, network attachment definitions, migration, SSH key workflows and Cluster API as demand warrants. | For each workflow record its upstream API, required controller, permissions, supported version range and end-to-end fixture. |

Start a standalone application repository. The existing CDI checkout supplies test experience and compatibility references. Target one cluster per installation initially. Carry a cluster identifier in resource keys from day one. Fleet aggregation, hosted multi-tenancy, a historical metrics database and a public open-submission marketplace each need their own release decision. The hardware target is **64-bit Linux on Pi-class hardware**. An ARM machine can host the management application even when its kernel or hardware cannot run KVM guests. Software emulation and guest workloads have separate resource budgets. [K3s hardware requirements](https://docs.k3s.io/installation/requirements)

## 2. Stack and operating model

| Layer | Choice | Reason and constraint |
|---|---|---|
| Browser client | React, TypeScript strict mode, Vite, React Aria Components, CSS variables, TanStack Query/Table and Virtual when needed | Reuse the mockup's navy/cyan palette and drawers. Share accessible inputs, status treatments and tables. Lazy-load each module and console. Generate API types from the contract. Node runs at build time only. [React Aria](https://react-aria.adobe.com/) · [TanStack Virtual](https://tanstack.com/virtual/latest/docs/introduction) |
| Server | Go, standard-library HTTP routing, embedded compressed frontend assets, client-go, KubeVirt Go client, CDI API types, dynamic client for discovered CRDs | One binary and one Deployment. Keep streaming end to end. Pin compatible Kubernetes Go modules together and verify the published module graph during dependency updates. [KubeVirt client](https://github.com/kubevirt/client-go) |
| Contracts and events | Versioned REST with OpenAPI 3, generated Go/TypeScript bindings, server-sent events for inventory, binary WebSockets for consoles | External integrations use stable application operations. Typed resource summaries let the UI evolve independently of raw CRD schemas. [Kubernetes API semantics](https://kubernetes.io/docs/reference/using-api/api-concepts/) |
| State and observability | Kubernetes resources, bounded in-process caches, structured logs and optional Prometheus scraping. Current metrics from metrics.k8s.io. | One replica by default. No always-on database, message broker, tracing collector or bundled metrics stack. Report missing metrics as unavailable with the last sample time. [Resource metrics pipeline](https://kubernetes.io/docs/tasks/debug/debug-cluster/resource-metrics-pipeline/) |
| Distribution | Multi-stage OCI image for linux/arm64 and linux/amd64, Helm chart, GHCR, native architecture CI and an SBOM per release | Publish a manifest list after both native builds pass. Pin artifact digests, retain license notices and provide offline installation inputs. Helm values set namespace scope, modules, auth, upload routes, resources and concurrency. |
| Quality | Go tests and race detector, envtest for API semantics, Vitest, Playwright and isolated K3s/KubeVirt end-to-end runs | Use real controllers for CDI readiness and VMI scheduling. A fake client can test logic but cannot demonstrate that a VM boots. |

**Request path.** A browser or API client authenticates to Cluster Desk. An HTTP handler validates its input and calls an operation such as AttachDisk. The operation uses a Kubernetes client bound to the caller's identity. The cluster authorizes the final request. The MCP adapter calls the same operation. The upload bytes take a separate streaming path to CDI; dashboards, API responses and logs carry metadata.

**Identity.** Implement single-cluster OIDC first, with secure HTTP-only browser sessions, CSRF protection on mutations, explicit origin checks for WebSockets and short stream lifetimes. In the first profile, require the Kubernetes API to trust the configured issuer and audience and use a credential explicitly issued for that API. Keep tokens server-side. Document a kubeconfig-authenticated loopback/local development profile. Where application and Kubernetes audiences differ, configure token exchange or a deliberately scoped impersonation deployment with server-controlled identity mapping. Never trust caller-supplied impersonation headers. An installation must fail closed until its identity mode is configured. Expiry, logout and RBAC changes close or reauthorize existing streams. Avoid cluster-admin as the dashboard identity. [Kubernetes authentication and impersonation](https://kubernetes.io/docs/reference/access-authn-authz/authentication/)

**Owner of persistent data.** VM specs, PVCs and status survive an app restart in Kubernetes. The browser stores display preferences and scoped filters. Recover upload state from the DataVolume UID and PVC after reconnect. Kubernetes Events are best-effort and expire. For future installs, Git commits and Flux or Helm release status supply durable history. Use bounded session history for the initial activity page and label its retention.

## 3. Performance contract for small nodes

Compare these acceptance thresholds with the [measured results](performance.md). Baseline hardware is a Raspberry Pi 4 with 4 GiB, a 64-bit OS, wired LAN and SSD. Repeat on a Pi 5 or available ARM64 lab node, and on AMD64. Record OS, Kubernetes version, model, architecture, storage, browser device and resolution. Run management and guest-host tests separately.

| Scenario | Initial target and measurement |
|---|---|
| Idle management pod | After ten minutes with one namespace and five watched resource kinds, RSS ≤96 MiB and CPU ≤25 millicores averaged over five minutes. Record pod working set separately. Start Helm tuning at 25m CPU / 64 MiB requests and 256 MiB memory limit. |
| Small active deployment | Five browser sessions, 100 VMs, 300 PVCs, two namespaces and one console. Pod RSS ≤192 MiB, no OOM during a 30-minute soak. On a Pi, allow one concurrent fallback upload and two active consoles initially. |
| Client delivery | Core route JS ≤250 KiB gzip excluding optional console/module chunks. Warm authorized inventory response p95 <350 ms and initial usable view <2 s on wired LAN. Measure browser transfer, rendering and API latency separately. |
| Large file | Stream an 8 GiB image through the in-cluster fallback. Additional app RSS ≤32 MiB versus the same workload without upload; no app-side scratch file. Measure ingress buffering and CDI scratch/PVC consumption independently. |
| Quiet cluster and load | Zero watches for disabled modules. Paginate lists, start watches on demand, close idle watches, limit queue sizes, evict slow subscribers and resync. At 1,000 simulated rows, test scrolling, filtering and updates while preserving focus and selection. |

Key a shared watch by cluster, effective subject/groups, authorization scope, resource kind, namespace and selector. Start from a list resourceVersion, tolerate expired versions by relisting, and use bounded queues with a resync signal for slow clients. On reconnect, rebuild from an authorized snapshot. Instrument upstream watches per browser and verify cleanup. A namespace-restricted user must never receive an object from another tenant through a cached list or SSE event. Start with per-identity subscriptions; share more broadly only after a demonstrated benefit and equivalent visibility proof. [Kubernetes list/watch and resource versions](https://kubernetes.io/docs/reference/using-api/api-concepts/)

## 4. Console decision and comparison experiment

**Ship serial plus noVNC first.** Serial is an excellent default for a Linux server with a configured serial console. Graphical VNC covers firmware, bootloader, OS installers and desktop guests. noVNC decodes on the operator's browser. Relay the authorized KubeVirt VNC subresource through the Go service without decoding or re-encoding the frames on the Pi. Verify KubeVirt's websocket subprotocol, binary framing, close semantics and ingress timeouts against the pinned version. Load the viewer on demand. [KubeVirt console access](https://kubevirt.io/user-guide/user_workloads/accessing_virtual_machines/) · [noVNC client](https://github.com/novnc/noVNC)

| Candidate | Good fit | Decision |
|---|---|---|
| xterm.js and KubeVirt serial | Linux administration, boot logs, recovery over a slow connection | First-class option. Surface whether a serial device exists and explain guest console configuration if output is blank. [xterm.js](https://xtermjs.org/) |
| noVNC and KubeVirt VNC | Browser graphical console before or after guest boot | Baseline. Test scale, keyboard layouts, special keys, resize, reconnect and multiple tabs. Start with negotiated defaults, then measure compression/quality settings. [noVNC API](https://novnc.com/noVNC/docs/API.html) |
| Native viewer through virtctl | Establishing a performance reference and providing an operator fallback | Compare against remote-viewer using the same VMI, resolution and network. Document an authenticated proxy-only launch for people who prefer a native client. [KubeVirt VNC proxy](https://kubevirt.io/user-guide/user_workloads/accessing_virtual_machines/) |
| Rust/WASM RFB client | Experimental alternative on the same graphical transport | Run a bounded spike only if profiling shows browser decode is the bottleneck. One public prototype advertises basic VNC functionality. Check maintenance, browser coverage, encodings and keyboard support before investing. WASM alone establishes no speed advantage. [Webgateway](https://github.com/HsuJv/webgateway) |
| IronRDP, or Guacamole for existing remote desktops | Responsive in-guest Windows/RDP sessions after networking and remote login are available | Optional desktop module. IronRDP offers WASM components and requires a browser-to-RDP transport. Guacamole adds guacd and protocol translation. Measure gateway resources and isolate permissions and guest credentials. [IronRDP](https://github.com/Devolutions/IronRDP) · [Guacamole architecture](https://guacamole.apache.org/doc/gug/guacamole-architecture.html) |
| KasmVNC / WebRTC desktop | Interactive Linux desktop with a separately managed guest service or encoder | Future experiment. KasmVNC documents protocol divergence from standard RFB. A generic WebRTC bridge requires capture/encoding and possibly a relay. Budget those processes on their actual hosts. [KasmVNC](https://github.com/kasmtech/KasmVNC) |

**Selection test.** Use the same 1280×720 guest and browser on LAN and at 80 ms RTT / 10 Mbit/s. Repeat boot/installer interactions, terminal scrolling and a moving desktop pattern at least five times. Record p50/p95 input-to-visible-pixel latency, delivered updates, bandwidth, browser CPU, guest CPU and gateway CPU/RSS. Compare graphical rescue clients on the same VNC source. Report desktop-session results separately. Promote an alternative if it improves the relevant p95 latency or bandwidth by at least 20% at equivalent quality, preserves required features and fits the pod budget. Publish raw samples, versions and limitations.

## 5. Application contracts and extensibility

Use a new monorepo. The following paths describe files to create in that repository.

| Boundary | Proposed entry points | Responsibility |
|---|---|---|
| Shell and shared UI | `web/src/app/router.tsx`, `web/src/ui/`, `web/src/api/generated/` | Navigation, namespace context, accessible drawers, filters, notifications and generated HTTP client. Put filters in URLs. Restore keyboard focus when a drawer closes. |
| Runtime and auth | `cmd/clusterdesk/main.go`, `internal/auth/`, `internal/cluster/`, `internal/watch/` | Static assets, authenticated Kubernetes clients, API discovery, identity-scoped streams, timeouts and cancellation. |
| Built-in features | `modules/{overview,virtualization,storage,workloads,certificates,gitops}/` and matching `web/src/features/` | Module-owned resource mapping, actions, API operations, lazy UI routes, tests and optional RBAC fragments. Keep VMI↔Node joins out of shell code. |
| Contracts and adapters | `api/openapi.yaml`, `api/module-v1.schema.json`, `internal/operations/`, `internal/mcp/` | Domain actions, API pagination/errors, capability metadata and integration bindings. Generate clients and check schema changes in CI. |
| Delivery and evidence | `deploy/chart/`, `examples/modules/`, `tests/{contract,e2e,performance}/`, `docs/compatibility.md` | Helm, runnable sample plugin, controller compatibility results, hardware baselines and console measurements. |

**Stable public API.** Begin with `GET /api/v1/capabilities`, `GET /api/v1/namespaces/{ns}/vms`, `GET /api/v1/namespaces/{ns}/disks`, `POST /api/v1/namespaces/{ns}/uploads`, `POST /api/v1/namespaces/{ns}/vms/{name}/attachments` and an authorized event stream. Define cursor pagination, cancellation, namespace scoping and a structured error envelope containing code, message, retryability and request ID. Return 403 for forbidden and 409 for conflicts. Mutations carry expected UID/resourceVersion where relevant. Make attachment repeatable by disk UID and target device, detect name collisions and reject stale replacements. Derive upload state from cluster resources so retries after a server restart remain meaningful.

**Custom module v1.** Make a declarative resource viewer the first external SDK. A package declares its ID and version, compatible core versions, required group/version/resources, namespaces, verbs, navigation, allowlisted field paths and condition mapping. For example, a Certificate viewer declares `cert-manager.io/v1/certificates`, name, issuer reference, expiration, renewal time and Ready condition. A built-in renderer supplies list, detail, filter and event views. A missing CRD disables only that capability. Forbidden and absent integrations get distinct operator messages. Resolve capability checks on the server on every action. Never treat hidden navigation as authorization. [cert-manager Certificate API](https://cert-manager.io/docs/usage/certificate/)

**Deeper third-party modules.** After the v1 contract is proven, offer an out-of-process provider using versioned HTTPS/JSON, identity-bound operation calls, timeouts, bounded concurrency and explicit resource limits. Require an administrative install and declared permission diff. Run each provider with its own service account. Keep arbitrary third-party JS outside the privileged app origin. Prefer schema-driven UI; a future custom-UI surface needs isolation, a narrow message contract and compatibility tests. First-party compiled modules remain the low-overhead path. Test a slow or crashed provider without delaying dashboard startup.

**MCP.** Add an opt-in Streamable HTTP endpoint via the official Go SDK. Start with `list_vms`, `get_vm_placement`, `get_disk_status` and `get_certificate_status`. Return structured, bounded data; expose resource URIs by cluster/namespace/kind/name. Use OAuth protected-resource metadata, validate audience and scopes and map the subject to the same Kubernetes authorization path as REST. Use separate Kubernetes credentials or explicit delegation for downstream access. Do not forward MCP bearer tokens to the Kubernetes API. Treat annotations, events and logs as untrusted resource data. Defer write tools until preview, idempotency, audit and an explicit user-authorized apply step work over REST. Catalog installation, arbitrary kubectl, shell and Secret reads are outside the initial MCP tool set. [Official MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) · [MCP authorization](https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization)

## 6. Marketplace and lifecycle ownership

Design the catalog schema before building the first external module. Build the marketplace UI after discovery, identity, the module SDK and installation ownership work in isolation.

| Package type | Example | What enabling it does |
|---|---|---|
| App module | Certificate inventory | Adds screens or read-only tools for APIs already installed. Grant only declared access. Removing the module removes its UI and routes. |
| Cluster add-on | cert-manager controllers and webhook | Installs a pinned upstream distribution via a selected lifecycle owner. Its CRDs, RBAC and workloads persist independently of Cluster Desk. |
| Bundle | cert-manager plus Certificate inventory | Presents both items in one walkthrough. Record distinct enablement and installation states. Detect a pre-existing controller and offer the compatible UI without taking ownership. |

**Catalog contract.** A signed, versioned index points to immutable package digests. Each entry includes publisher and source, license, type, version boundaries for Kubernetes/core/dependencies, supported architectures of **every** deployed image, required CRDs/verbs, cluster-wide effects, values schema, estimated resource requests, readiness checks, upgrade constraints and uninstall/data-retention policy. Support a built-in curated index and a locally mirrored index for disconnected homelabs. Catalog browsing uses a cache with an age indicator. An unavailable registry must leave installed features operational.

**Operator flow.** Discover → choose release → inspect compatibility and current owner → render a plan → review permissions, resources, architecture coverage, hooks, CRDs and cost → explicitly apply → watch reconciliation → verify health. Distinguish installed, externally managed, incompatible, progressing, ready and failed. Record package digest, values hash, actor and release revision without secrets. On restart, reconcile from the recorded owner. Serialize operations per package and reread observed state before retrying. The low-resource core should not run an always-on package reconciler.

**Two install paths.**

- **GitOps-managed clusters, including the live lab.** Prefer generating a branch/patch with pinned chart source, values and Flux HelmRelease or Kustomization. With separately authorized Git integration, offer a PR for review. Flux applies after merge. Cluster Desk monitors the actual reconciliation and links failures to the owning object. An externally managed release stays under its existing owner. Reverting the desired state is the normal rollback entry point. [Flux HelmRelease](https://fluxcd.io/flux/components/helm/helmreleases/)
- **Standalone homelabs.** Make a bounded on-demand installer Job an optional profile. Give it package-specific permissions, network restrictions and a timeout. Pin the verified chart and dependencies, render/sanity-check first, run preflight checks supported by the target API, then apply and wait for the declared health tests. Persist the release identity and surface partial failures. Require separate approval for ownership transfer, cluster-wide privileges or destructive removal.
- **Installing Flux itself.** A cluster without Flux cannot reconcile its first HelmRelease. Offer a bootstrap walkthrough or a separately authorized bootstrap action using the official mechanism, a selected Git repository/path and scoped credentials. Verify the source and reconciliation are healthy before handing future add-ons to Flux. Re-running bootstrap must detect an existing installation and owner. [Flux bootstrap](https://fluxcd.io/flux/installation/bootstrap/)
- **Uninstall and rollback.** Show dependent modules, releases, CR instances and retained data before acting. Default to disabling UI or retaining data where supported. Verify each package's CRD upgrade and retention behavior using its pinned upstream procedure. Helm rollback alone cannot undo an incompatible schema change. cert-manager belongs once per cluster; test its webhook and an issued disposable Certificate as completion evidence. [cert-manager Helm installation](https://cert-manager.io/docs/installation/helm/) · [Helm CRD lifecycle](https://helm.sh/docs/chart_best_practices/custom_resource_definitions/)

**First marketplace acceptance cases.** Existing cert-manager → enable viewer only. Empty test cluster → install cert-manager → issue a self-signed test certificate → upgrade one supported version → disable viewer while issuance continues. Existing Flux → generate a reviewed cert-manager change → observe Ready → revert in Git. Fresh cluster → bootstrap Flux → observe first reconciliation. Reject unsigned artifacts, unmet dependencies and images unsupported on eligible nodes. Rehearse a failed webhook rollout, interrupted install and uninstall with live Certificates before labeling installs supported.

## 7. Delivery sequence and acceptance tests

Plan for one experienced full-time engineer with AI assistance, an isolated sandbox and access to both architectures. Estimates are engineering ranges. They include implementation and test work, and exclude waiting on third-party maintainers, hardware procurement and formal external security review. Each milestone should produce a runnable increment. Keep the next milestone gated on its stated evidence.

| Milestone | Depends on | Effort | Definition of done |
|---|---|---:|---|
| M0 · Freeze contracts and fixtures | — | 3–5 days | New repository, mockup mapped to data sources, platform/version matrix, sample OIDC setup, test images/checksums and a repeatable Pi benchmark harness. |
| M1 · Installable read-only shell | M0 | 1–2 weeks | Native multi-arch deployment, per-user identities, authenticated API, scoped inventory and reconnecting watches. Dashboard works on K3s even when KubeVirt is absent. |
| M2 · VM and disk workflow | M1 | 2–3 weeks | Real dashboard, host architecture, VM mutations, functional local upload to CDI and durable attachment, verified on both architectures. |
| M3 · Consoles and lab release | M2 | 1–2 weeks | Serial and graphical installer access, browser tests, resource soak, rollback and release evidence. **Lab MVP exit.** |
| M4 · SDK and two more modules | M1; release after M3 | 2–3 weeks | Containers and cert-manager with independent capability detection. A separately packaged example passes the external module conformance suite. |
| M5 · Integration beta | M1, M4 | 1–2 weeks | Typed API client and read-only MCP adapter shipped with parity and authorization tests. GitOps inventory discovers existing Flux resources. |
| M6 · Curated marketplace preview | M4, M5 | 3–5 weeks | Catalog verification, observe-only adoption, reviewed GitOps changes, opt-in direct install, dry-run/recovery reports and tested lifecycle examples. |

**Planning envelope.** About **5–8 weeks** for the tested lab MVP and **11–18 weeks cumulative** for the curated marketplace preview. A public marketplace with third-party publishing, moderation, revocation, migration support and incident response is a later product with ongoing operating costs. Begin with a Git-backed curated catalog to learn which of those costs are justified.

### M0–M1 · Establish a deployable baseline

- [x] Capture reference workflows from the mockup. Record a known-good K3s/Kubernetes, KubeVirt and CDI combination and the candidate next supported combination. Record observed versions with each run.
- [x] Create `cmd/clusterdesk`, `api/openapi.json`, the UI skeleton and Helm chart together. First install the read-only build into an isolated namespace. Smoke-test an actual native image on each CPU architecture.
- [x] Add two users with disjoint namespace permissions. Test list, watch, detail and denied actions using actual Kubernetes authorization. Revoke access while a watch is open. Reconnect after a watch expires and verify the second user never sees the first user's cached rows.
- [x] Map VM spec guest architecture separately from host architecture. Resolve VMI nodeName to Node status architecture; label stopped VMs unassigned and hidden/inaccessible Node details unknown. A migration fixture must update host placement only when the observed VMI changes.
- [x] Build the dashboard with CPU/memory samples and a named denominator, such as allocatable capacity. Report PVC requested storage per bound class separately from physical free bytes. Some CSI backends replicate data or omit capacity metrics. Show unknown physical capacity unless a provider supplies it. Remove fake utilization and progress timers from production.

### M2 · Prove upload, attachment and lifecycle

- [x] Implement create/start/stop, a read-only VM details drawer and optimistic concurrency for updates. Surface admission failures verbatim where useful and reconcile from observed status. Prevent a repeated click from creating a second resource.
- [x] Create a CDI DataVolume with an upload source. Wait for UploadReady, mint a short-lived namespaced UploadTokenRequest and POST the file to the CDI upload proxy. Prefer a configured, browser-reachable HTTPS endpoint. Support a fixed, authenticated same-origin streaming route with verified upstream TLS when the proxy is internal. Never allow client-supplied proxy destinations. Test through the real ingress. [CDI upload protocol](https://github.com/kubevirt/containerized-data-importer/blob/v1.66.1/doc/upload.md)
- [x] Keep browser byte progress, CDI processing and disk readiness separate. Represent WaitForFirstConsumer and its storage/topology reason explicitly. Show interrupted and expired-token recovery; an interrupted binary transfer may require starting a new attempt. Recover existing completed imports by UID. Show cleanup choices for abandoned PVCs. Request sufficient expanded virtual capacity plus storage overhead and account for CDI scratch requirements.
- [x] Attach a ready same-namespace disk using VM template volume and matching device entries in a single conflict-checked change. QCOW2 uses disk and ISO uses read-only CD-ROM. Check bus support for the selected guest architecture. Make stopped-VM attachment the first guaranteed path. For a running VM, offer next-start configuration only where the tested version supports those semantics; otherwise offer a user-controlled stop/edit/start sequence. Gate live hotplug on later capability tests. Never silently restart the VM.
- [x] Upload a compressed QCOW2 with a known **raw virtual disk** digest and verify the matching raw byte range on the PVC. Separately upload ISO media and compare the **source ISO bytes** over its original length. Account for expansion and padding. Boot matching ARM64 and AMD64 guests, and confirm visible devices in the guest. Test filesystem and CSI raw-block targets, insufficient space, duplicate names, a cancelled upload and a cross-namespace attachment denial.

### M3 · Qualify the core for small hardware

- [x] Implement on-demand console session creation scoped to user, VMI UID and mode. Recheck the subresource permission. Bind upgrade/session credentials tightly, enforce short expiry, origin checks, bounded buffers, idle deadlines and cleanup on disconnect. Scope clipboard and input capabilities deliberately.
- [ ] Demonstrate serial login, a graphical installer before guest networking, reconnect after a dropped socket, denied console access, and failure when a VMI disappears. Capture the console comparison and Pi resource measurements from sections 3–4.
- [x] Test Helm upgrade and rollback on a sandbox with existing VMs/PVCs, and stop the app mid-upload. Existing cluster workloads keep running. A restarted UI converges on Kubernetes status and reports any transfer that needs retry.

### M4–M6 · Prove expansion, integration and installation

- [x] Move the virtual machine feature behind the same navigation/capability registry used by subsequent modules. Build workloads inventory for Deployments, StatefulSets and Pods with rollout/owner conditions. Add bounded log streaming under a separately checked permission. Launch the certificates module with Ready, issuer, notAfter and renewalTime. Reading private keys is unnecessary.
- [x] Publish a schema, an example package, signed artifact fixtures, a compatibility table and a conformance runner. An example resource viewer must install, render with missing fields, tolerate an incompatible CRD, respect namespace RBAC and uninstall independently. Test disabled modules for watch and memory cost.
- [x] Consume generated REST types in the UI and exercise the same read through an external client and a real MCP client. Compare results and deny decisions for two identities. Reject mismatched audiences and tool inputs outside the allowed namespace. Bound response sizes and redact sensitive values in logs.
- [ ] Implement catalog browse and externally managed detection before apply. Preview permissions, resources and lifecycle owner. Test each marketplace acceptance case in section 6 and prove repeated requests do not install a second copy. Expose direct installation only after recovery and uninstall tests pass.
- [x] Extend release CI with schema compatibility checks, dependency/license review, signed artifacts, native container startup, browser smoke tests and a repeatable offline install. Run controller-dependent tests on an ARM64 and AMD64 KVM-capable sandbox; native hosted build jobs alone do not establish virtualization support.

## 8. Release evidence and first engineering decision

For each release, keep the image digests, hardware and version matrix, redacted E2E results, console measurements, memory/CPU samples and known gaps together. Run the repository checks with `make test` for unit and contracts, `make test-e2e` for isolated controller workflows, `make bench-pi` for raw samples and `make verify-release` for chart, manifests and signatures.

Track new hardware, controller versions and console comparisons in the [qualification record](validation.md).
