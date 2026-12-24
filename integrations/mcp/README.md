# Cluster Desk MCP adapter

By default this optional binary runs on the operator's machine. It speaks MCP over standard input/output and reads the running Cluster Desk REST API with the operator's identity. The default origin, `http://127.0.0.1:8077`, matches the local server. The default stdio profile opens no listeners.

From the repository root:

```sh
mkdir -p bin
(cd integrations/mcp && go test ./... && go build -o ../../bin/clusterdesk-mcp .)
```

Start the main Cluster Desk server, then register this configuration in a local MCP host, substituting your actual executable path:

```json
{
  "mcpServers": {
    "cluster-desk": {
      "command": "/absolute/path/to/bin/clusterdesk-mcp",
      "env": {
        "CLUSTERDESK_URL": "http://127.0.0.1:8077",
        "CLUSTERDESK_NAMESPACE": "lab"
      }
    }
  }
}
```

Every tool call requires a namespace. Setting `CLUSTERDESK_NAMESPACE` additionally binds this adapter to that namespace. For a remote Cluster Desk REST origin, use verified HTTPS and supply the caller's `CLUSTERDESK_TOKEN` through the MCP host's secret environment. HTTP is permitted only for tokenless loopback access. The server applies its normal Kubernetes authorization and data visibility rules.

| Tool | Arguments | Result |
|---|---|---|
| `list_vms` | namespace, optional limit and after | VM summaries including observed placement |
| `get_vm_placement` | namespace, name | Guest architecture, observed node and host architecture |
| `get_disk_status` | namespace, name | CDI phase, capacity and storage class |
| `get_certificate_status` | namespace, name | One certificate’s issuer, readiness, expiration and renewal |
| `list_certificates` | namespace, optional limit and after | Issuer, readiness, expiration and renewal when provided by cert-manager |
| `list_modules` | namespace | Enabled module names and origins, external viewer versions, verification status and configured signer fingerprint |
| `get_module_capabilities` | namespace, module | Resource APIs, their effective list access in the namespace and declared external projection columns |
| `list_module_resources` | namespace, module, optional limit and after | Projected resource summaries from workloads, GitOps, certificates or an enabled external viewer |

Lists default to 25 objects with a maximum of 100. Pass `nextAfter` back as `after` to continue against the latest inventory. VM and certificate lists resume in name order. Module resource lists resume in kind and name order with an opaque cursor tied to the module and namespace. Module inventory contains the fields selected by the server's module projection. Responses include warnings for partially visible or unavailable resources. Upstream responses have a 4 MiB cap and structured tool results have a 48 KiB cap.

Use `list_modules` to find configured viewers, then `get_module_capabilities` to check whether their APIs are installed and the caller can list resources. Earlier Cluster Desk versions supply module names and projections with a warning that extension trust metadata is unavailable.

VM, disk and certificate tool results include a readable resource URI such as `clusterdesk://lab/team-a/certificate/ingress`. Resource reads use the same identity and namespace checks as tool calls. Set `CLUSTERDESK_CLUSTER_ID` in stdio mode to identify the installation. It defaults to `local`.

Upgrade the REST server before the MCP adapter. Both `get_certificate_status` and certificate URI reads use a namespaced `metadata.name` selector with the existing Kubernetes list permission. This finds certificates beyond the 500-row module inventory limit. A mismatched or ambiguous projection fails the read.

## Go extension client

For typed extension REST requests, call `Extensions(ctx)` to read the inventory, then supply its revision in an `ExtensionRequest` to `ReviewExtension(ctx, request)`. A review sends exact UTF-8 manifest text and a detached base64 signature. A removal review uses the module name. The review returns the plan, ConfigMap and Helm values for Git. Cluster Desk authorizes the review using the configured caller transport. The Go client keeps HTTP status available through `*client.HTTPError` and limits JSON responses to 4 MiB. [Go client](../../api/client)

## Remote OAuth profile

To expose the tools to remote clients, configure an HTTPS Cluster Desk instance in cluster mode, a resource-aware OAuth authorization server and one Kubernetes credential per mapped subject. The authorization server must support client discovery or preregistration, public-client PKCE, the resource parameter, and confidential-client token introspection. Configure it to issue access tokens for the exact public MCP URL and the `clusterdesk.read` scope. Its introspection response must include `active`, `token_type` (Bearer for access tokens), `iss`, `sub`, `aud`, `scope` and `exp`. [MCP authorization specification](https://modelcontextprotocol.io/specification/2025-11-25/basic/authorization) · [OAuth token introspection](https://www.rfc-editor.org/rfc/rfc7662.html)

Create a configuration file using deployment-specific values.

```json
{
  "listen": ":8443",
  "resource": "https://mcp.example.org/mcp",
  "issuer": "https://login.example.org",
  "introspectionUrl": "https://login.example.org/oauth/introspect",
  "clientId": "clusterdesk-introspection",
  "clientSecretFile": "/run/credentials/oauth-client-secret",
  "clusterDeskUrl": "https://desk.example.org",
  "clusterId": "lab",
  "certificateFile": "/run/tls/tls.crt",
  "keyFile": "/run/tls/tls.key",
  "subjects": {
    "issuer-subject-234": {
      "namespace": "team-a",
      "tokenFile": "/run/credentials/team-a-kubernetes-token"
    }
  }
}
```

Use the issuer's immutable subject identifier. Mount a separate, rotating Kubernetes-audience credential for each user with that user's intended RBAC permissions. Cluster Desk forwards the mapped credential to Kubernetes for authorization on every read. The adapter rereads the credential files and introspects each authenticated MCP request. Before each tool call or resource read, it checks the Cluster Desk session is authenticated and running in cluster mode. Protect the TLS key, introspection secret and mapped credentials with filesystem permissions. The adapter uses system TLS trust roots for the issuer and Cluster Desk.

Start the binary with `clusterdesk-mcp -remote-config /etc/clusterdesk/mcp.json` and configure an OAuth-capable MCP host with the public `resource` URL. Preserve the public Host header when deploying behind a TLS proxy. On a missing or invalid bearer token, the response advertises `/.well-known/oauth-protected-resource/mcp`. Tool calls and resource reads use stateless Streamable HTTP, accept only the configured origin when a browser sends Origin, and cap incoming requests at 64 KiB. The server grants read access only to mapped subjects in their assigned namespace.

To run the two-identity REST and MCP parity test, use `go test -race -run TestRemoteParityAndAuthorization` in this directory. It exercises HTTPS and the production application handler with an isolated authorization-server and Kubernetes fixture, including reads from the example signed viewer.
