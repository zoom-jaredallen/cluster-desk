# Cluster Desk MCP adapter

Run this optional binary on the operator's machine. It speaks MCP over standard input/output and reads the running Cluster Desk REST API with the operator's identity. The default origin, `http://127.0.0.1:8077`, matches the local server. The adapter has no listeners, shell tool or cluster credentials of its own.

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
| `list_certificates` | namespace, optional limit and after | Issuer, readiness, expiration and renewal when provided by cert-manager |

Lists default to 25 objects with a maximum of 100. Pass the response's `nextAfter` into the next call. Cursors resume in name order against the latest inventory. Responses include warnings for partially visible or unavailable resources. The upstream inventory has a 4 MiB cap and each structured tool result a 48 KiB cap.

This increment implements stdio. A shared Streamable HTTP MCP service with OAuth resource metadata and audience-bound credentials remains a future integration.
