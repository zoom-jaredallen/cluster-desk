# Kubernetes clients and module access

## Try the feature

Open **Workloads**, **Certificates**, **GitOps**, **Virtual machines**, **Disks** or an installed resource viewer. Choose a namespace and select **API access**. The drawer works even if inventory cannot load. **All namespaces** checks permission to list across the cluster. A denial there can coexist with permission in individual namespaces.

| Result | Meaning |
| --- | --- |
| Can list | Kubernetes serves this version and allows the current identity to list this resource in the selected scope. |
| Access denied | Discovery succeeded and Kubernetes denied the list operation. |
| API missing | The group version or resource was absent from discovery. Check the installed version. |
| Incompatible | The kind, scope or supported verbs differ from the module declaration. |
| Unverified | Discovery or the access review failed. Check connectivity and discovery permissions, then retry. |

**Check again** requests fresh discovery and bypasses cached reviews. A successful list check can return an empty inventory. It confers no permission to modify resources, open consoles or read logs. Existing [action checks](permissions.md) still apply.

## Integration contract

`GET /api/v1/modules/{module}/capabilities?namespace=lab` returns the module, namespace and an array of resource decisions. Omit namespace for all namespaces. Add `refresh=1` for a fresh review. The [Go client](../api/client/client.go) exposes `ModuleCapabilities(ctx, namespace, module)` for a single namespace. See [OpenAPI](../api/openapi.json) for the generated model.

Only enabled, registered resources participate. VM and disk reports describe their primary inventory collections. Reports for built-in and [custom viewers](modules.md) follow their resource declarations. The endpoint does not accept arbitrary API paths or return object contents. Kubernetes discovery and SelfSubjectAccessReview use the same identity as inventory. Managed sessions use the configured service account for reads. Namespace write scope remains independent.

## Adding a module

1. Declare the exact group, version, plural, kind and permitted display fields. Use a signed viewer manifest for a compatible namespaced custom resource.
2. For compiled features, construct [request-scoped clients](../internal/kube/clients.go) with the caller's existing HTTP transport. Never share a client or discovery response across identities. Core, apps, authorization and dynamic clients initialize on first use. KubeVirt and CDI keep their generated clients and share the transport adapter.
3. Use typed group clients for built-ins. The inventory reader uses their REST requests with narrow JSON projections to preserve omitted fields. Extension lists use the dynamic client. Validate custom declarations against discovery before reading data. Only approved summary fields reach the UI or integrations.
4. Register any new mutations explicitly. Apply module, role and namespace checks on the server. Keep execution-time authorization, resource identity checks and audit logging. A discovery result is advisory.

Discovery targets individual group versions, honors cancellation and shares a response only within the request. The marketplace uses the same discovery path. Module reports run on demand with a 12-second deadline and at most four simultaneous reports per process. Discovery responses are limited to 512 KiB and inventory pages to 8 MiB. Readers request 100 objects per page and stop at 500 displayed objects per resource. No background informer, database, new service account grant or additional deployment is required.

[Container administration](workloads.md) uses the shared clients for namespace operations and access checks. [Configuration, namespace and Flux release management](platform.md) also use this connection.
