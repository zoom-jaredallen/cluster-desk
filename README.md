# Cluster Desk

A small Kubernetes management application for mixed ARM64 and AMD64 clusters. One Go binary serves a React/TypeScript interface, relays authorized console and upload streams, and reads Kubernetes APIs as the operator. It runs in read-only mode by default.

## Run locally

Install Go 1.26 or newer, Node 24 LTS with npm, and kubectl. From this directory:

```sh
make build
./bin/clusterdesk -kubeconfig /path/to/kubeconfig
```

Open **http://127.0.0.1:8077**. The local profile starts a private Unix-socket kubectl proxy with your chosen kubeconfig, including its normal exec credential plugins. This profile is for a single trusted OS account. It accepts only a numeric loopback bind address and validates the HTTP Host. Keep this local profile off shared reverse proxies. Closing the service terminates its kubectl process.

## What works

- **Dashboard, nodes and VMs.** CPU/memory from Metrics API, per-node architecture, configured guest architecture versus actual placement, and storage requested by visible DataVolumes. Missing metrics, unavailable APIs and permission failures have explicit states. A stopped VM has no host. Resource telemetry is scoped to what your account can read. SSE invalidates inventory on observable resource changes.
- **Disks.** Create a CDI upload DataVolume, request a short-lived token for its claim, stream a local QCOW2 or ISO through a fixed HTTPS upload proxy and wait for CDI completion. Attach a ready same-namespace volume to a stopped VM. Existing device aliases and repeated attachments are handled. QCOW2 uses VirtIO disk; ISO uses a read-only SCSI CD-ROM.
- **Lifecycle and consoles.** Create a halted VM around an existing ready volume, start/stop it through KubeVirt subresources, and open serial or graphical consoles in a dedicated tab. xterm.js and noVNC load on demand. A one-use ticket is bound to the authenticated credential and VM/VMI identities. A console can send input and is gated by write mode as well as Kubernetes RBAC.
- **Modules.** Workload, certificate and GitOps inventories; declarative external read-only resource viewers. [Example module](examples/modules/backups.json). Set `CLUSTERDESK_MODULE_DIR` to an administrator-controlled directory to load manifests at startup. The API and UI report unavailable prerequisites.
- **Marketplace preview.** Reads a curated cert-manager and Flux catalog, probes API discovery under the caller's identity and links to pinned upstream releases and ownership guidance. Catalog versions describe the curated release; discovery alone does not identify an installed controller version or its lifecycle owner. Installing/upgrading packages is a later milestone.
- **Integrations.** [OpenAPI 3.1 contract](api/openapi.json), served at `/api/openapi.json`, and [optional local MCP stdio adapter](integrations/mcp/README.md). Remote OAuth-protected MCP and fleet management remain later milestones.

## Writes and CDI connectivity

Launch with `-allow-writes` to enable VM lifecycle, console tickets, uploads and attachments. Each request executes under the operator's Kubernetes permissions. Leave this flag off for a dashboard-only installation.

Configure `CLUSTERDESK_UPLOAD_PROXY` with the HTTPS base URL of a reachable CDI upload proxy and `CLUSTERDESK_UPLOAD_CA` with its CA bundle when it uses a private CA. The service adds the CDI upload path. A local app may require a reachable ingress hostname with a matching certificate. An in-cluster example is `https://cdi-uploadproxy.cdi.svc` where the signer bundle is mounted from a ConfigMap. The server verifies TLS and never follows upload redirects. Configure ingress body limits, timeouts and streaming for your disk sizes. A single transfer is allowed per instance. A browser interruption may require starting a new transfer. WaitForFirstConsumer storage may need a storage-aware binding workflow. The initial choice for an isolated test is an Immediate-binding storage class.

For API clients, send `X-ClusterDesk-Request: 1` on POST and JSON where specified. A browser request should originate at the application's public origin. Use `GET /api/v1/namespaces/{ns}/uploads/{name}` for readiness. CDI reports Succeeded when a disk is ready.

## In-cluster Helm deployment

Build/publish or import the multi-architecture image to your own registry, then set the chart image and tag. The initial source distribution includes a local Helm chart. The service account has no application read/write bindings and its API token is not mounted.

```sh
helm upgrade --install cluster-desk deploy/chart --namespace cluster-desk --create-namespace \
  --set image.repository=YOUR_REGISTRY/cluster-desk --set image.tag=YOUR_TAG
```

The cluster profile accepts caller bearer tokens explicitly valid for Kubernetes. For browser OIDC configure `CLUSTERDESK_OIDC_ISSUER`, `CLUSTERDESK_OIDC_CLIENT_ID`, `CLUSTERDESK_OIDC_CLIENT_SECRET` (if needed) and `CLUSTERDESK_PUBLIC_URL`. Register `https://YOUR_HOST/auth/callback`. Configure the API server to trust the **same issuer and ID-token audience**, with appropriate username/group mappings and RBAC bindings. Browser sessions hold their credential only on the server. One replica is the supported default. Sign-in state expires at five minutes; logout/restart clears the browser session, and API-token expiry is respected by Kubernetes.

Use an HTTPS ingress or native TLS before transmitting credentials. `tls.secretName` configures native server TLS. Leave network-policy ingress denied until the intended access path is configured. `allowWrites`, `envSecretName`, `uploadCA.configMap` and `modulesConfigMap` are described in [values.yaml](deploy/chart/values.yaml). For a quick API check using port-forward, an anonymous GET to /healthz succeeds and an anonymous GET to /api/v1/inventory returns 401. Viewer permissions typically include list/watch on nodes, VMs, VMIs and DataVolumes and list on node metrics. Writes need the corresponding namespace-specific operations, including create on uploadtokenrequests.upload.cdi.kubevirt.io, get on DataVolumes, VM patch or create, and the relevant KubeVirt subresources. Console checks additionally use SelfSubjectAccessReview. Start with your existing Kubernetes roles.

## Verification and release

`make test` builds the web assets, runs root Go race tests, nested MCP race tests and frontend unit tests. Browser acceptance tests live under web/tests. `make lint` uses go vet. To probe a disposable or approved cluster without persisting resources, run `KUBECONFIG=/path/to/config go run ./scripts/admission-check -namespace NS -disk READY_DV`; it appends dryRun=All to every create. `scripts/bench-local.sh SERVER_PID` samples an existing local app. On Linux use cgroup memory/CPU counters for pod-only performance qualification, and report Kubernetes components separately.

CI defines both native architectures and a version-tag publish workflow. A local emulated AMD64 smoke test is distinct from native AMD64 CI and from booting an AMD64 guest. See the [implementation plan](docs/implementation-plan.md) and [validation record](docs/validation.md) for remaining release gates.
