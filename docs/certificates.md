# Certificates

Use **Networking → Certificates** to inspect cert-manager Certificates across the Kubernetes scope you can read. Search by Certificate name, issuer, DNS name or TLS Secret name and sort by readiness, expiry or renewal time. Open a Certificate for the issuer's readiness, the validity window and current issuance conditions. A condition for a previous resource generation is displayed as historical. A failed renewal can coexist with a currently valid Certificate. When routing is enabled, **Create ingress** opens a route draft for a Ready Certificate in its own namespace.

A missing cert-manager API, denied access and an empty inventory are separate outcomes. Select a namespace if your Kubernetes identity can list Certificates only in specific namespaces. Incomplete results are marked partial. The directory and issuer pickers read up to 2,000 objects per request. Narrow the directory scope if it exceeds that limit.

## Request issuance

1. Open **Request certificate** as an administrator and choose an active namespace.
2. Enter a unique Certificate name and up to 32 unique, fully qualified DNS hostnames. Choose an existing, Ready Issuer in the same namespace, or a ClusterIssuer when your Kubernetes identity has the separate grant.
3. Select **Review issuance**. Review the issuer, DNS names and the newly allocated TLS Secret destination. Kubernetes runs admission in dry-run mode.
4. Enter the exact Certificate name and select **Request issuance**. The five-minute review is scoped to the actor, request, namespace UID, issuer UID and resource version, and Secret destination. Cluster Desk checks the live dependencies again and submits a Certificate create.
5. Follow **Issuance and renewal**. Kubernetes accepting the Certificate starts reconciliation. The Ready condition reflects cert-manager's observation. Issuer access, signing failure and expiry appear independently. Use the supported issuer's own tooling to diagnose causes outside this view.

cert-manager owns key generation and automatic renewal. Each request uses a randomly generated TLS Secret name in the selected namespace. A pre-existing Certificate or TLS Secret at the destination blocks the request, including a Secret targeted by a differently named Certificate. If creation returns an uncertain outcome, look up the Certificate by name before reviewing another request. Existing Certificates, including ingress-shim and GitOps resources, remain available for inspection and are managed through their source. Change DNS and issuer policy through their owners.

## Kubernetes access

The `certificates` module uses `cert-manager.io/v1`. Inventory needs Certificate `get/list`, and issuer diagnostics and selection need namespaced Issuer `get/list`. ClusterIssuer `get/list` requires a separate cluster-scoped grant. Omit that grant to keep ClusterIssuers out of the workflow. Permissions to create a Certificate still depend on the app's administrator and namespace checks.

Issuance also needs Certificate `create`, Namespace `get`, and Secret `get` in the write namespace. Kubernetes uses the same `get` permission for metadata and full Secret representations. The application requests only `PartialObjectMetadata` at the newly allocated name and uses only the HTTP outcome. It never writes Secrets or lists them. The API reports the destination's name and excludes key bytes, issuer configuration, temporary key Secret names and raw controller messages. Audit records identify the review or apply step without its request body.

The check and Certificate creation use separate Kubernetes operations. Random destinations avoid accidental collisions with independent controllers. Cluster Desk checks for an occupied destination immediately before create, and Kubernetes enforces uniqueness of the Certificate name. A privileged external writer that deliberately claims the generated Secret name after the check can still race cert-manager. Keep other writers out of the generated name range.

## Client decision

**Accepted 5 December 2026 for RC11.** The integration uses the existing request-scoped client-go v0.34.3 dynamic client for Certificate, Issuer and ClusterIssuer. It discovers the served v1 resources and projects only the supported fields. Core namespace identity and metadata-only Secret reads use the existing typed Kubernetes transport.

The generated cert-manager v1.21.3 client matches the controller release but selects the Kubernetes v0.36.2 client family. Its package and the pinned KubeVirt v1.9.1 client failed to build together under the repository's kube-openapi replacement with an undefined `util.OpenAPIModelNamer`. The generated v1.19.3 client built alongside KubeVirt with the Kubernetes v0.34.3 family. It adds the older controller module, Gateway API v1.4.0 and transitive upgrades. The narrow v1 operation uses the upstream API contract and client-go admission operation without changing the Go dependency graph. Revisit the generated client when the Kubernetes and KubeVirt pins align with a supported cert-manager release. [v1.21.3 module](https://github.com/cert-manager/cert-manager/blob/v1.21.3/go.mod), [v1.19.3 module](https://github.com/cert-manager/cert-manager/blob/v1.19.3/go.mod), [Certificate API](https://github.com/cert-manager/cert-manager/blob/v1.21.3/pkg/apis/certmanager/v1/types_certificate.go).

The compatibility check used `go list -m all` and `go build` for the typed cert-manager and KubeVirt packages with temporary alternate module files. HTTP fixture tests exercise v1 discovery, admission dry run, collision rejection, stale reviews, denied ClusterIssuers, redaction and partial inventory. Cluster Desk adds no controller, background server polling or dependency. Real signing and renewal timing require lab qualification. Rolling back the console leaves existing Certificates and TLS Secrets with their controller.
