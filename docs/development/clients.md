# Go integration policy

Use the component maintainer's supported Go client and API types where available. Prefer the smallest public typed group that implements the operation. Keep controller reconciliation in the controller. A Go package in an upstream repository can still be internal, unstable or expensive. Verify its support, release tag, license, security status, dependency graph and compatibility before adopting it.

## Choose the API

| Area | Current path and next integration |
| --- | --- |
| K3s and Kubernetes | Use [client-go](https://github.com/kubernetes/client-go) typed clients for workloads, RBAC, namespace access, caller identity checks, Secrets, networking, discovery and storage. PV and PVC list pages use the typed core client’s REST transport and decode once into the expected core types. Validate the list envelope, item identity and scope before use. K3s exposes standard Kubernetes APIs. Keep distribution-specific diagnostics optional. |
| KubeVirt and CDI | Reuse [KubeVirt client-go](https://github.com/kubevirt/client-go) typed groups, including its CDI clients, and compatible API types. Preserve the tested subresource and streaming paths. See [SDK notes](../kubevirt-sdk.md). |
| cert-manager | Use the official cert-manager and ACME v1 clients with the caller transport. Preserve the existing dynamic path where round-trip checks require unknown fields. The [client decision](../certificates.md#client-decision) records the generated-client compatibility check. cert-manager owns key issuance and renewal. |
| Storage and Longhorn | Start with PVC, PV, StorageClass and CSI APIs. Use the [CSI snapshot client](https://github.com/kubernetes-csi/external-snapshotter/tree/master/client) at the compatible module major. For optional Longhorn diagnostics evaluate [Longhorn's generated client](https://github.com/longhorn/longhorn-manager/tree/master/k8s/pkg/client/clientset/versioned/typed/longhorn) and its matching API types. Discover the served version. Begin read-only. Verify that each mutation is a documented user operation. Some operations belong to the [manager API](https://github.com/longhorn/longhorn-manager/tree/master/client). Treat direct manager access as a separate authentication and network design decision. Never edit controller status. |
| Flux and Helm | Use dynamic client-go for stable Flux CRDs, status projections and a preconditioned annotation patch. This preserves unknown fields without coupling optional controller versions to the server. Prefer controller-owned API modules such as [helm-controller/api](https://github.com/fluxcd/helm-controller/tree/main/api), [source-controller/api](https://github.com/fluxcd/source-controller/tree/main/api) and [kustomize-controller/api](https://github.com/fluxcd/kustomize-controller/tree/main/api) for richer schemas. Reserve the [Helm Go SDK](https://helm.sh/docs/sdk/gosdk/) for an explicit direct Helm mode. Keep a single reconciler per release. |
| Ingress, routes and policy | Use Kubernetes networking/v1 and discovery/v1 first. Discover [Gateway API](https://github.com/kubernetes-sigs/gateway-api) support and actual accepted routes before offering it. For Traefik-only features assess its [CRD client](https://github.com/traefik/traefik/tree/master/pkg/provider/kubernetes/crd/generated/clientset/versioned) and compatibility cost. Stock K3s security groups stay within supported primary NetworkPolicy coverage. |
| Archived logs | Use the [Loki HTTP range API](https://grafana.com/docs/loki/latest/reference/loki-http-api/) for a fixed, bounded query. The server needs one endpoint and a narrow streams decoder. Avoid importing the full Loki server or CLI. |
| Metrics and extensions | Use [Kubernetes metrics](https://github.com/kubernetes/metrics) for resource metrics and [Prometheus client_golang](https://github.com/prometheus/client_golang) for optional queries. Discover availability. Keep ordinary inventory usable without telemetry. Use [signed viewer modules](../modules.md) for declarative read-only extensions. |
| REST and MCP | Maintain the [OpenAPI contract](../../api/openapi.json) and generated clients. Use the [official MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) in the separate integration module. Reuse the same authorization, review and audit path as the UI. |

[Projected list reads](../../internal/kube/list_page.go) use the caller's bounded JSON transport. Each call supplies a known resource and list kind contract. The decoder verifies the envelope and page boundaries, and callers verify row type and domain identity before projection. Signed viewers use a separate 512 KiB response budget and may explicitly declare a nonstandard list kind. Inventory and certificate reads keep the 8 MiB budget. The CRD inspector keeps its separate metadata-negotiation rules.

Upstream branch links identify candidates. Only the module files pin what ships. The [Longhorn adapter](../longhorn.md) uses the official Kubernetes dynamic client for v1beta2 projections, guarded merge patches and preconditioned deletes. Selected manager operations use the request-scoped Kubernetes Service proxy with fixed paths, explicit opt-in and redirect rejection. The Longhorn 1.12.1 generated client would upgrade Kubernetes beyond the KubeVirt client family. Recheck compatibility when either pin changes.

## Adapter and dependency review

1. Identify the exact operation, API group, version, scope, verbs and controller owner. Check discovery and the caller's effective authorization separately. Treat missing, forbidden, incompatible and unknown as distinct states.
2. Extend [request-scoped clients](../../internal/kube/clients.go) and [transport adapters](../../internal/kube/sdk.go) lazily. Preserve identity, TLS, cancellation, response limits, timeouts and audit correlation. Avoid cluster-wide background polling. Never fall back to a more privileged kubeconfig. Keep provider types behind small feature interfaces and project them to stable DTOs.
3. Use official types with client-go dynamic or REST transport for missing generated operations, signed generic viewers, version skew or a justified footprint constraint. Restrict resource paths, verbs and returned fields. Use targeted patches with UID and resourceVersion checks. Keep credentials out of inventory. Avoid shelling out to CLIs in the server. Operational scripts may use them.
4. Evaluate new pins in an isolated worktree. Compare `go list -m all`, `go mod graph`, `go mod why -m MODULE`, `go mod tidy -diff` and `go mod verify` in both Go modules. Check the selected Kubernetes minor family and KubeVirt compatibility. Replacements do not propagate across module boundaries. Review sums, licenses, vulnerabilities, transitive upgrades and native binary sizes. Use [small-node measurements](../performance.md) for runtime costs.
5. For a new integration or exception, attach a [decision record](decision-template.md) with upstream evidence, alternatives, exact tested versions, measurements and a revisit trigger. Update the register when direct modules change. Human review verifies official provenance and suitability. CI checks coverage and catches stale entries.

## Direct module register

One row per distinct direct dependency across tracked Go modules. Keep version pins in the module files. Include the reason for any supporting library or exception.

| Module | Role and rationale |
| --- | --- |
| `github.com/kubernetes-csi/external-snapshotter/client/v8` | Official Kubernetes CSI typed snapshot v1 client. |
| `github.com/prometheus/client_golang` | Official Prometheus query client for optional storage metrics and bounded historical queries. |
| `github.com/prometheus/common` | Prometheus sample and time series types. |
| `github.com/blang/semver/v4` | Compare signed Stable and Preview console releases using the existing transitive dependency. |
| `helm.sh/helm/v3` | Isolated updater only. Render, upgrade and roll back a named direct release using native Helm history. |
| `k8s.io/cli-runtime` | Helm SDK configuration isolated to the independent worker and its service account. |
| `k8s.io/client-go` | Official Kubernetes typed and dynamic clients, discovery and transports. |
| `k8s.io/utils` | Kubernetes pointer helpers for optional API fields and log limits. |
| `sigs.k8s.io/gateway-api` | Official listener and Secret reference types for optional Gateway consumer checks. |
| `github.com/cert-manager/cert-manager` | Official v1.21.3 API clients and condition helpers for certificate administration. |
| `k8s.io/klog/v2` | Logger required by Kubernetes v0.36 scheduling helpers. |
| `k8s.io/component-helpers` | Official pod resource accounting and required node affinity helpers, pinned with client-go. Scheduling diagnostics report constraints without simulating the entire scheduler. |
| `k8s.io/api` | Official Kubernetes resource types. |
| `k8s.io/apimachinery` | Official metadata, validation, serialization and selectors. The MCP adapter uses the same pinned Kubernetes object-name validation for rows and cursors. |
| `sigs.k8s.io/yaml` | Kubernetes YAML serialization for reviewed policy changes. |
| `sigs.k8s.io/json` | Kubernetes SIG JSON decoding for strict container settings and signed viewer manifests. |
| `kubevirt.io/client-go` | Official virtualization and CDI clients. |
| `kubevirt.io/api` | Official virtualization resource types. |
| `kubevirt.io/containerized-data-importer-api` | Official import and upload types. |
| `github.com/modelcontextprotocol/go-sdk` | Official MCP implementation in the optional integration. |
| `clusterdesk.local/clusterdesk` | Local REST client reused by MCP. Its module replacement points at the repository root. |
| `github.com/go-webauthn/webauthn` | [Certificate export](certificate-export-decision.md) registration and fresh user verification. |
| `github.com/youmark/pkcs8` | Password-encrypted PKCS#8 output unavailable in the Go standard library. |
| `software.sslmate.com/src/go-pkcs12` | Modern password-protected PKCS#12 encoding for certificate export. |
| `github.com/fxamacker/cbor/v2` | Constructs WebAuthn authenticator responses in isolated tests. |
| `github.com/coreos/go-oidc/v3` | OIDC discovery and token verification for optional sign-in. |
| `github.com/gorilla/websocket` | WebSocket transport for interactive sessions. |
| `github.com/bitnami/sealed-secrets` | Official strict-scope hybrid encryption for the GitHub credential. The 0.38.4 module matches the Kubernetes 0.36.2 baseline. GitHub branch changes use a fixed HTTPS GraphQL endpoint and an expected head revision. |
| `go.yaml.in/yaml/v3` | YAML node parsing and validation for templates and read-only drift comparisons. |
| `github.com/aws/aws-sdk-go-v2` | Official AWS request signing, static credential provider interface and SDK options for remote archives. |
| Cloudflare DNS REST v4 | Bounded, read-only HTTPS calls to list [zones](https://developers.cloudflare.com/api/zones/methods/list/), check the selected zone and inspect DNS records. The small response projections use Go’s HTTP client to keep credentials request-specific, disable redirects and avoid adding a second provider SDK to the host. The signed controller performs writes. |
| `github.com/aws/aws-sdk-go-v2/service/route53` | Official Route 53 client v1.73.0 for paginated public hosted zone discovery and a bounded record read. Uses explicit credentials for the request. ExternalDNS performs reconciliation. |
| `github.com/aws/aws-sdk-go-v2/service/s3` | Official S3 client for AWS and MinIO, including pagination and conditional object operations. |
| `go.etcd.io/bbolt` | Embedded transactional application storage, maintained by the etcd project. |
| `github.com/robfig/cron/v3` | Parse and evaluate bounded UTC backup schedules inside the single writer. |
| `golang.org/x/net` | Go DNS wire messages for single-resolver checks, including SOA serials and TCP fallback. Reuses the existing module version. |
| `golang.org/x/crypto` | Go cryptography and SSH support. |
| `golang.org/x/oauth2` | Go OAuth flows for authenticated connections. |

Review the explicit kube-openapi replacement in both [server](../../go.mod) and [MCP](../../integrations/mcp/go.mod) when upgrading the virtualization stack.

## Web build tools

`@gfx/zopfli` 1.0.15 is a development-only gzip encoder used by the [asset builder](../../web/scripts/compression.mjs) for JavaScript files of at least 256 KiB and stylesheets of at least 64 KiB. It runs once per large file at build time. The extra build cost avoids deferring interactive code. Use one pass, keep ordinary gzip if smaller and verify decompression against the source. The package and its base64 helper are pinned in the web lockfile. Neither is imported by the console or server. Reconsider this dependency if the primary scripts stay within delivery margins using native compression alone.
