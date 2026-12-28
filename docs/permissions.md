# How Cluster Desk checks permissions

See [application stack and image update permissions](application-lifecycle.md#enablement-and-rollback) for the two optional lifecycle operations.

See [worker maintenance, recovery and resource request permissions](resilience-and-infrastructure.md#enablement-and-rollback) before enabling these optional writes.

Open a VM, disk, pool or network in the namespace you want to manage. Controls that check access stay disabled until the server confirms permission. A message explains a denial or an unavailable check. After a role change, select **Check again** to request a fresh decision.

See [platform deployment permissions](platform.md#deployment-permissions) before enabling configuration, Helm or namespace administration.

See [workload permissions](workloads.md#access) for container administration, terminal and log grants.

For inventory reads, open [API access](kubernetes-clients.md) to check the served API versions and list permissions in the selected namespace.

## Which identity is checked?

In managed mode, the authenticated ingress user must have the appropriate application role and write scope. Kubernetes then evaluates the deployment service account. Assigning the administrator role to an ingress user does not grant the service account new rights. Bind the required Kubernetes verbs only in the intended namespaces. In a direct Kubernetes session, the review uses the same credentials as the request.

Cluster Desk uses the official Go client for Kubernetes SelfSubjectAccessReview. No policy database, impersonation privilege or separate authorization service is required. If reviews fail, check connectivity and the caller's access to create SelfSubjectAccessReviews.

## API and limits

Use `GET /api/v1/namespaces/{ns}/permissions/{action}`. Supply `name` for named operations, such as the PVC for `expand`, the snapshot for `snapshotDelete`, or the migration for `cancelMigration`. Create operations check the namespace. The [OpenAPI definition](../api/openapi.json) lists supported actions. Responses include `allowed`, `state` and `reason`. Only an explicit allow enables the control.

- The server checks application scope and module availability before asking Kubernetes. Discovery covers individual power, edit, console, disk, recovery, pool, service, bridge and migration cancellation controls. Some workflows, including bulk operations, still rely on execution-time checks.
- A positive decision covers the primary operation. A missing API, additional reads, quotas, admission, resource changes or guest state can still block it. Bridge deletion additionally checks permission to list possible consumers across namespaces. Keep deletion separate where these reads would exceed the intended scope.
- Each process keeps at most 1,024 decisions for 45 seconds, keyed by caller identity and the exact Kubernetes resource attributes, including namespace, verb, version, subresource and target. Discovery runs at most four Kubernetes reviews concurrently with a six-second request deadline. Inconclusive reviews are never cached. Mounted controls recheck periodically. Use `refresh=1` to bypass the cache. A Kubernetes forbidden error returned through the API handler clears cached decisions.
- Discovery is advisory. Every operation still runs through the application's authorization checks and the Kubernetes API. Runtime and console ticket reviews do not reuse discovery decisions.

See [managed ingress](managed-ingress.md) and [guest connections](connections.md) for deployment and workstation access.
