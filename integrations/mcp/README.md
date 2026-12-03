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

Lists default to 25 objects with a maximum of 100. Pass the response's `nextAfter` into the next call. Cursors resume in name order against the latest inventory. Responses include warnings for partially visible or unavailable resources. The upstream inventory has a 4 MiB cap and each structured tool result a 48 KiB cap.

Each item includes a readable resource URI such as `clusterdesk://lab/team-a/certificate/ingress`. Resource reads use the same identity and namespace checks as tool calls. Set `CLUSTERDESK_CLUSTER_ID` in stdio mode to identify the installation. It defaults to `local`.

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

Use the issuer's immutable subject identifier. Mount a separate, rotating Kubernetes-audience credential for each user with that user's intended RBAC permissions. Cluster Desk forwards the mapped credential to Kubernetes for authorization on every read. The adapter rereads the credential files and introspects each authenticated MCP request. Before each resource read, it checks the Cluster Desk session is authenticated and running in cluster mode. Protect the TLS key, introspection secret and mapped credentials with filesystem permissions. The adapter uses system TLS trust roots for the issuer and Cluster Desk.

Start the binary with `clusterdesk-mcp -remote-config /etc/clusterdesk/mcp.json` and configure an OAuth-capable MCP host with the public `resource` URL. Preserve the public Host header when deploying behind a TLS proxy. On a missing or invalid bearer token, the response advertises `/.well-known/oauth-protected-resource/mcp`. Tool calls and resource reads use stateless Streamable HTTP, accept only the configured origin when a browser sends Origin, and cap incoming requests at 64 KiB. The server grants read access only to mapped subjects in their assigned namespace.

To run the two-identity REST and MCP parity test, use `go test -race -run TestRemoteParityAndAuthorization` in this directory. It exercises HTTPS and the production application handler with an isolated authorization-server and Kubernetes fixture.
