# Cluster Desk

A small Kubernetes management application for mixed ARM64 and AMD64 clusters. One Go binary serves a React/TypeScript interface, relays authorized console and upload streams, and accesses Kubernetes using the configured identity. It runs in read-only mode by default.

**[Preview v1.5.0-rc.64](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.64)** runs on Linux ARM64 and AMD64. The same image reference works on both architectures. [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49705951271) · [Lab results and limitations](docs/validation.md) · [Offline installation](docs/offline.md)

[Build a resource viewer](docs/developer-kit.md) with the offline developer kit, Go and TypeScript SDKs, and three starter templates.

The [DNS workspace](docs/dns.md) manages a dedicated pod zone in bundled K3s CoreDNS and selected ExternalDNS sources. Enable destinations explicitly.

Cluster Desk supports [automatic S3 and MinIO backups](docs/s3-backups.md), separate remote retention and periodic isolated restore checks. Remote storage is opt-in.

The [application storage and recovery guide](docs/application-storage.md) covers personal preferences, encrypted backups and background VM power operations. Back up the existing Activity claim before upgrading.

The [VM workspace](docs/vm-workspace.md) covers inventory navigation, bulk power reviews, observed task outcomes, consoles and guest diagnostics. See [firmware and boot order](docs/hardware.md) for UEFI, Secure Boot, persistent variables and storage requirements.

**Release status.** See the [qualification report](docs/candidate-qualification.md) before promotion. Inbound and outbound isolation passed on the tested ARM64 and AMD64 K3s masquerade interfaces. Multus interfaces are outside security group coverage. Live migration on RK3588 remains experimental.

- [Manage namespaces and review workload enrolment](docs/namespaces.md).
- [Search, filter and sort resource tables](docs/table-controls.md).
- [Manage Helm releases, ConfigMaps, Secrets, namespaces and advanced container settings](docs/platform.md).
- [Manage container workloads, rollouts, schedules, Pod logs and terminals](docs/workloads.md).
- [Manage disks and images](docs/disk-management.md) and [check disk coverage before restoring snapshots](docs/recovery.md).
- [Balance TCP and UDP traffic across VM pool replicas](docs/networks.md#load-balancers).
- [Manage guest networking and publish Services](docs/networks.md).
- [Publish a workload](docs/workload-services.md), [administer certificates and issuers](docs/certificates.md) and [route HTTP or HTTPS](docs/ingresses.md).
- [Investigate launch failures and collect metrics](docs/monitoring.md).
- [Check VM pool placement and capacity](docs/vm-pools.md), [review migration destinations and progress](docs/runtime.md) and [reconnect to the selected guest](docs/connections.md).
- [Operate and roll back the application](docs/operations.md) and [repeat the lab checks](docs/milestone-testing.md).

See [VM administration](docs/vm-administration.md) for power controls, reviewed settings and deletion. See [Git integration](docs/git-integration.md) for Flux ownership and optional sealed GitHub access. [Managed administration](docs/managed-ingress.md) explains built-in sign-in accounts, namespace permissions and activity history. See [permission checks](docs/permissions.md) for disabled controls and Kubernetes access reviews.

See [advanced VM management](docs/advanced-vms.md) for the [Create VM form](docs/templates.md), instance types, hardware, guest details, live migration, disk hotplug and reviewed YAML edits.

Trace [Flux and Helm delivery](docs/delivery.md), check [configuration drift](docs/drift.md), search [workload logs](docs/logbook.md) and inspect [resource history](docs/resource-history.md). See [installation and verification](docs/observability.md) for optional providers and reconciliation permissions.

## Contributing

Start with the [current handoff](HANDOFF.md) and [development handbook](docs/development/README.md). Follow the [engineering standards](docs/development/engineering-standards.md), [Go client policy](docs/development/clients.md) and [UI standards](DESIGN.md). Run `make framework` for the lightweight project checks or `make verify-development` for the combined local suite.

## Run locally

Install Go 1.26 or newer, Node 24 LTS with npm, and kubectl. From this directory:

```sh
make build
./bin/clusterdesk -kubeconfig /path/to/kubeconfig
```

Open **http://127.0.0.1:8077**. The local profile starts a private Unix-socket kubectl proxy with your chosen kubeconfig, including its normal exec credential plugins. This profile is for a single trusted OS account. It accepts only a numeric loopback bind address and validates the HTTP Host. Keep this local profile off shared reverse proxies. Closing the service terminates its kubectl process.

## What works

See [navigation and workspace preferences](docs/administration-navigation.md) for global search, favourites, history and upgrade notes.

- **[Clusters and recovery](docs/multi-cluster-management.md)** — compare independently authorized installations, find a failing Deployment and review a verified image change or reversal at its destination.
- **[Platform administration](docs/platform-administration.md)** — inspect approved custom resources, compare namespace limits and recover an interrupted setup.
- **[Cluster operations](docs/cluster-operations.md)** — inspect scheduling constraints, events and disruption budgets, manage namespace quotas and limits, recover failed rollouts and opt in to reviewed cordon and uncordon.
- **[Storage](docs/storage.md)** — trace claims to volumes, consumers and attachments, review expansion and retention, [restore snapshots and backups](docs/storage-recovery.md) into new claims and inspect [Longhorn replicas and I/O](docs/longhorn.md).
- **[Application networking](docs/ingresses.md)** — publish a Deployment or StatefulSet, manage issuers and certificate lifecycles and route HTTP or HTTPS to a Service. Review the [optional permissions](examples/managed/networking-roles.yaml) before enabling writes.
- **[Snapshots and clones](docs/recovery.md)** — take a native KubeVirt snapshot, clone a VM or restore a ready snapshot to a separate VM.
- **[Reusable VM templates](docs/templates.md)** — save hardware and boot presets in this browser or share versioned JSON files. Select storage and placement for each guest.
- **[Network interfaces](docs/networks.md)** — inspect bindings and add or remove supported secondary Multus bridge interfaces on stopped guests.
- **Performance history** — compare 5, 15 or 60 minutes of CPU, memory and requested storage on the dashboard. Inspect launcher CPU and memory in the VM drawer. The charts reuse authorized inventory and diagnostics reads. Each series retains at most 241 observations in memory. Inventory history resets on scope changes or lost access. Pod history lasts while its drawer remains open. Reloading clears both. The slider selects observations, and gaps indicate missing readings. Requested storage measures claim capacity.

The server uses the [official KubeVirt and CDI Go clients](docs/kubevirt-sdk.md) for VM and disk operations. Inventory reads and streaming paths remain lightweight.

See the [VM management guide](docs/vm-management.md) for launch diagnostics, blank disk creation, ISO installation, first-boot configuration, stopped VM editing and disk removal.

- **Dashboard, nodes and VMs.** CPU/memory from Metrics API, per-node architecture, configured guest architecture versus actual placement, and bound PVC requests grouped by storage class. Missing metrics, unavailable APIs and permission failures have explicit states. A stopped VM has no host. Resource telemetry is scoped to what your account can read. SSE invalidates inventory on observable resource changes.
- **Disks.** Create a CDI upload DataVolume, request a short-lived token for its claim, stream a local QCOW2 or ISO through a fixed HTTPS upload proxy and wait for CDI completion. Attach a ready same-namespace volume to a stopped VM. Existing device aliases and repeated attachments are handled. QCOW2 uses VirtIO disk; ISO uses a read-only SCSI CD-ROM.
- **[VM security groups](docs/security-groups.md).** Share inbound and outbound rules across namespaces using standard Kubernetes NetworkPolicy on the primary masquerade interface. Schedule application checks to verify enforcement. Multus interfaces remain visible and outside coverage. No additional network controller is required on stock K3s.
- **[SSH keys](docs/ssh-keys.md).** Generate encrypted keys locally, import or export public keys, select a first-boot key and manage compatible Linux guests through KubeVirt.
- **Lifecycle and consoles.** Create a halted VM around an existing ready volume, start it, cancel startup or stop crash retries through KubeVirt subresources, and open serial or graphical consoles in a dedicated tab. The [Connect menu](docs/connections.md) offers on-demand xterm.js and noVNC, display preferences, a workstation virtctl launcher and optional browser SSH/RDP gateway links. A one-use ticket is bound to the authenticated credential and VM/VMI identities. A console can send input and is gated by write mode as well as Kubernetes RBAC.
- **Modules.** Inspect workload owners and rollout state, follow bounded pod logs under separate Kubernetes permissions, and view certificates and GitOps resources. Mount signed declarative resource viewers and disable unused modules at startup. [Module packaging](docs/modules.md) · [API access and shared clients](docs/kubernetes-clients.md)
- **Apps.** Open web applications in a new tab. Search by name or namespace in the top bar, use the tile menu to pin an app, or choose **Use Apps as my start page**. The launcher checks up to 100 managed releases and shows supported web routes and NGINX load balancers. For other sites, **Add shortcut** saves a link in the current tab until sign-out. To configure a private release, open **Marketplace → Applications** and select its namespace.
- **Marketplace.** [Build and preview a signed resource viewer](docs/modules.md#build-your-first-marketplace-app) with `deskapp`. Review installation, upgrades, rollback and removal with scoped API checks and GitOps exports. Inspect ownership and review pinned setup plans for cert-manager and Flux. [Enable standalone cert-manager installation](docs/marketplace.md#install-from-marketplace) with a separate administrator worker.
- **Integrations.** The server exposes OpenAPI at `/api/openapi.json`. Use the generated Go client or the optional read-only MCP adapter over stdio or OAuth-protected HTTPS. [REST contract](api/README.md) · [MCP setup](integrations/mcp/README.md)

## Writes and CDI connectivity

Launch with `-allow-writes` to enable VM lifecycle, console tickets, uploads and attachments. Kubernetes checks the configured identity. Managed ingress also checks the signed-in role and namespace. Leave this flag off for a dashboard-only installation.

Configure `CLUSTERDESK_UPLOAD_PROXY` with the HTTPS base URL of a reachable CDI upload proxy and `CLUSTERDESK_UPLOAD_CA` with its CA bundle when it uses a private CA. The service adds the CDI upload path. A local app may require a reachable ingress hostname with a matching certificate. An in-cluster example is `https://cdi-uploadproxy.cdi.svc` where the signer bundle is mounted from a ConfigMap. The server verifies TLS and never follows upload redirects. Configure ingress body limits, timeouts and streaming for your disk sizes. A single transfer is allowed per instance. A browser interruption may require starting a new transfer.

For a filesystem or block claim waiting for its first consumer, open **Disks**, select the pending upload, import or copy and expand **Choose a node for local storage**. Review the architecture and tolerations, then select **Bind pending claim**. This needs read access to the node, claim and DataVolume and permission to get and create Jobs in that namespace. A temporary Job requests the claim read-only and exits without reading the data. It has a three-minute deadline and becomes eligible for cleanup five minutes after it finishes. Select **Upload file** when CDI reports `UploadReady`. Choose the same host for a VM using node-local storage. Removing an abandoned DataVolume can also delete its PVC and contents.

For API clients, send `X-ClusterDesk-Request: 1` on POST, PATCH and DELETE. Use JSON where specified. A browser request should originate at the application's public origin. Use `GET /api/v1/namespaces/{ns}/uploads/{name}` for readiness. CDI reports Succeeded when a disk is ready.

## In-cluster Helm deployment

For a standalone installation, download the [Helm chart](https://github.com/zoom-jaredallen/cluster-desk/releases/download/v1.5.0-rc.64/cluster-desk-1.5.0-rc.64.tgz) **and** [pinned values](https://github.com/zoom-jaredallen/cluster-desk/releases/download/v1.5.0-rc.64/cluster-desk-values.yaml). Follow the [Helm installation guide](docs/helm.md) for verification, access and rollback.

From the repository root, install the verified preview by digest. The chart starts read-only with individual Kubernetes identities. For shared browser access, configure [OIDC](docs/oidc.md) or [built-in accounts](docs/managed-ingress.md#built-in-accounts) and TLS.

```sh
helm upgrade --install cluster-desk deploy/chart --namespace cluster-desk --create-namespace \
  --set image.repository=ghcr.io/zoom-jaredallen/cluster-desk \
  --set image.digest=sha256:ff69c6bc5843db041ba418c1f286c1fcd5f86e41865c38e0351f8c9db2916cba --wait
```

The cluster profile accepts caller bearer tokens explicitly valid for Kubernetes. For a working Dex configuration, follow the [OIDC walkthrough](docs/oidc.md). For browser OIDC configure `CLUSTERDESK_OIDC_ISSUER`, `CLUSTERDESK_OIDC_CLIENT_ID`, `CLUSTERDESK_OIDC_CLIENT_SECRET` (if needed) and `CLUSTERDESK_PUBLIC_URL`. Register `https://YOUR_HOST/auth/callback`. Configure the API server to trust the **same issuer and ID-token audience**, with appropriate username/group mappings and RBAC bindings. Browser sessions hold their credential only on the server. One replica is the supported default. Sign-in state expires at five minutes; logout/restart clears the browser session, and API-token expiry is respected by Kubernetes.

Use an HTTPS ingress or native TLS before transmitting credentials. `tls.secretName` configures native server TLS. Leave network-policy ingress denied until the intended access path is configured. `allowWrites`, `envSecretName`, `uploadCA.configMap` and `modulesConfigMap` are described in [values.yaml](deploy/chart/values.yaml). For a quick API check using port-forward, an anonymous GET to /healthz succeeds and an anonymous GET to /api/v1/inventory returns 401. Viewer permissions typically include list/watch on nodes, VMs, VMIs, PVCs and DataVolumes and list on node metrics. Writes need the corresponding namespace-specific operations, including create on uploadtokenrequests.upload.cdi.kubevirt.io, get on DataVolumes, VM patch or create, and the relevant KubeVirt subresources. Console checks additionally use SelfSubjectAccessReview. Start with your existing Kubernetes roles.

## Verification and release

Follow the [architecture guidelines](docs/development/architecture.md), [testing standard](docs/development/testing.md) and [release and rollback runbook](docs/development/release.md).

`make test` builds the web assets, runs root Go race tests, nested MCP race tests and frontend unit tests. Browser acceptance tests live under web/tests. `make lint` uses go vet. To probe a disposable or approved cluster without persisting resources, run `KUBECONFIG=/path/to/config go run ./scripts/admission-check -namespace NS -disk READY_DV`; it appends dryRun=All to every create. `scripts/bench-local.sh SERVER_PID` samples an existing local app. For pod RSS, CPU, browser sessions and the 8 GiB upload scenario, use the [performance harness](docs/performance.md).

GitHub Actions tests each architecture on its native standard runner. Version tags trigger publication after the contract, browser and native checks pass. The [implementation plan](docs/implementation-plan.md) tracks qualification against the [validation record](docs/validation.md).

Run `make verify-release` for local schema, module signature and Helm checks. Tagged builds produce native images, a multi-architecture registry index and signed offline bundles. [Offline installation](docs/offline.md)
