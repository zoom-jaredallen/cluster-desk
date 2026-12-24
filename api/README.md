# Cluster Desk REST client

For signed viewer discovery, permission reviews and GitOps export, see the [extensions API example](../docs/modules.md#automate-a-review). The Go client provides the same operations.

## Cluster Desk and KubeVirt

The browser and external clients use the Cluster Desk contract described below. The Go server uses the [official KubeVirt Go client](https://github.com/kubevirt/client-go/tree/v1.9.1) for VM and CDI operations. See the [integration guide](../docs/kubevirt-sdk.md) for the streaming and inventory paths. The generated client in this directory targets Cluster Desk.

| Operation | Upstream interface |
| --- | --- |
| VM and instance inventory, VM templates and edits | `kubevirt.io/v1` |
| Start, stop, serial and VNC | `subresources.kubevirt.io/v1` |
| Snapshot and clone, including restore to a new VM | `snapshot.kubevirt.io/v1beta1` and `clone.kubevirt.io/v1beta1` |
| DataVolumes and uploads | CDI DataVolume and upload token APIs, then the CDI upload proxy |
| Secondary network discovery | Multus NetworkAttachmentDefinitions |

The local OpenAPI compatibility check covers callers of Cluster Desk. Upstream compatibility also depends on the installed Kubernetes resources, admission rules and controllers. See [lab validation](../docs/validation.md) for tested configurations.

## Calling Cluster Desk

Cluster Desk serves its OpenAPI 3.1 contract at `GET /api/openapi.json`. The web inventory and the Go read client use models generated from the component schemas in that document. To regenerate the checked-in Go and TypeScript files, run `python3 api/generate.py` with `gofmt` on your PATH. Use `python3 api/generate.py --check` to detect drift.

From the repository root, run this external client against a running local Cluster Desk profile.

```sh
go run ./examples/rest-client -namespace lab -module certificates
```

For a remote origin, set `CLUSTERDESK_URL` to its HTTPS origin and supply the caller's Kubernetes-audience credential in `CLUSTERDESK_TOKEN`. Omitting `-module` reads the VM, disk and host inventory. The client prints JSON to standard output and returns a failing exit status when the application denies the read.

Go consumers can import `clusterdesk.local/clusterdesk/api/client` from a checked-out module. Call `client.New(origin, token, transport)` and pass the request context and namespace to `Inventory` or `Module`. A nil transport uses the system trust store. Each read has a 25-second deadline, a 4 MiB response limit, and a typed `*client.HTTPError` on non-200 status. Partial visibility and missing optional APIs appear in the returned warnings. The server remains authoritative for Kubernetes access.

Use `GET /api/v1/delivery?namespace=lab&kind=HelmRelease` to read one Flux kind. The response reports coverage only for the selected kind. Omit `kind` for all six kinds.

Use `Certificate(ctx, namespace, name)` or `GET /api/v1/modules/certificates?namespace=lab&name=site` for one certificate projection, including certificates beyond the module inventory limit. This requires the same namespaced list permission. An empty list indicates no match only when warnings are empty. Upgrade the server before using named reads. An older server can ignore the name filter and return an ambiguous inventory, which the client rejects.

The remote parity test starts the application handler and a TLS Kubernetes fixture with two separate identities. It exercises the Go client and MCP SDK over HTTPS, compares projected certificate fields, revokes one identity's access, and checks OAuth audience, issuer, expiration and scope handling. From `integrations/mcp`, run `go test -race -run TestRemoteParityAndAuthorization`.

For paged reads use `GET /api/v1/namespaces/{ns}/vms` or `GET /api/v1/namespaces/{ns}/disks`. The optional `limit` defaults to 50 and accepts 1 through 100. Pass the returned opaque `cursor` back unchanged with the same namespace. An absent cursor ends the list. Restart at the first page after HTTP 410. Placement joins use the current VMI and node observations and report inaccessible dependencies in `warnings`. The typed Go client exposes these operations as `VMs` and `Disks`.

Use `Diagnostics(ctx, namespace, name, uid)` with the identity from inventory. Inspect warnings before interpreting missing telemetry. The REST settings routes use `X-ClusterDesk-VM-UID` and require the current resource version for PATCH. Send `X-ClusterDesk-Request: 1` on mutations. See the [VM guide](../docs/vm-management.md) for permissions and storage semantics.
