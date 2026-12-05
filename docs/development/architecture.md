# Architecture guidelines

Build each feature around an operator task and the controller responsible for the outcome. Keep the default installation useful on a small, container-only K3s node. A cluster with KubeVirt, Flux, cert-manager or Longhorn should gain capabilities through discovery and explicit permissions.

## Where code belongs

| Boundary | Responsibility | Starting point |
| --- | --- | --- |
| Web console | Navigation, accessible controls, local drafts and rendering observed state | [React application](../../web/src/main.tsx), [design rules](../../DESIGN.md) |
| REST contract | Stable public requests, responses and errors. Regenerate Go and TypeScript clients from the schema | [OpenAPI](../../api/openapi.json), [generator](../../api/generate.py) |
| Automation | Expose scoped actions through the same API, authorization and review process | [Go client](../../api/client), [MCP integration](../../integrations/mcp) |
| Application | Compose workflows, enforce permissions, validate intent, record audit outcomes and describe partial changes | [Routes](../../internal/app/app.go), [managed authorization](../../internal/app/managed.go), [activity](../../internal/app/activity.go) |
| Kubernetes adapters | Request-scoped official clients, transport, bounded reads, version handling and error translation | [Clients](../../internal/kube/clients.go), [SDK adapter](../../internal/kube/sdk.go) |
| Inventory and observation | Join by namespace and UID, preserve unknowns, page results and cancel obsolete watches | [Inventory](../../internal/inventory), [watch](../../internal/watch) |
| Extensions | Declare narrow read models, verify signed packages and isolate optional installation permissions | [Modules](../../internal/modules), [catalog](../../internal/catalog), [viewer contract](../modules.md) |
| Deployment | Package defaults, optional permissions, health and resource limits. Keep lab-specific pins in GitOps | [Helm chart](../../deploy/chart), [managed examples](../../examples/managed) |

Keep SDK objects inside the server. Return only fields the operator needs. Browser and MCP clients use the public contract. A client must never need direct provider credentials to perform a normal Cluster Desk action.

## Choose the smallest integration

1. Use a Kubernetes primitive when it expresses the operation. For instance, publish a workload with a Service and inspect EndpointSlices. Let the installed provider handle allocation.
2. Use a signed resource viewer for simple read-only summaries. Validate group, version, kind, scope, allowed fields and effective access. Installation and authorization are distinct operations.
3. Build a compiled integration for writes, streaming, complex joins or provider-specific validation. Follow the [official Go client policy](clients.md). Keep provider behaviour in a focused adapter and expose stable operations. Reuse the existing caller transport, context, deadlines and response limits.
4. Introduce a new controller, datastore, elevated identity or background process only with a documented lifecycle, failure isolation, resource cost and removal path. Record material choices in a [decision record](decision-template.md) beside the feature brief.

For example, a Longhorn detail panel can start from a PVC and its bound PV. Discover the CSI driver and permitted Longhorn API before looking up the provider volume. A missing CRD, denied provider read or unsupported version should leave ordinary claim operations available. Mutations need a separate review of the supported manager operation and identity.

## Read path

- Distinguish disabled by configuration, API absent, incompatible version, access denied, temporarily unavailable, empty and healthy. Never infer absence from a forbidden or incomplete list.
- Scope capability results, caches and watches to cluster, effective identity and namespace. Invalidate on scope changes. A managed service account can have more rights than the signed-in operator. Apply both layers. See [permissions](../permissions.md).
- Prefer selectors, bounded pages and batched joins. Fetch costly events and logs on demand. Stop stale requests and retry transient reads with a bound. Avoid one API call per table row or an informer per browser session.
- Show desired, observed and verified state separately. A ready endpoint may still be unreachable. Label stale observations and keep unrelated pages functional during provider failures.

## Write path

| Stage | Required behaviour for new mutations |
| --- | --- |
| Authorize | Resolve the authenticated actor, enabled feature, namespace, action and upstream identity on the server. Reject unauthorized direct requests even if the UI hides the control. Scope cluster-level verbs separately. |
| Resolve | Fetch live identity and revision. Check ownership, dependent resources and reconciliation source. Direct Flux or externally owned changes to their source where appropriate. |
| Review | Validate exact fields. Explain exposure, interruption, irreversible effects and affected resources. Use admission dry run when supported. For sensitive changes bind a short-lived confirmation to actor, scope, intent and observed revisions. |
| Apply | Recheck permissions, target and review before execution. Use narrow writes and the applicable UID or resourceVersion preconditions. Preserve fields owned elsewhere. Handle deletion finalizers and replacement objects explicitly. |
| Observe | Report accepted, pending, completed and failed outcomes accurately. After timeout, read live state before retrying. Explain completed steps and recovery for partial multi-object operations. |
| Audit | Distinguish preview and application. Include actor, scope, action, resource, correlation ID and outcome. Exclude bearer tokens, Secret values, private keys, console content and raw sensitive payloads. |

See [load balancer changes](../../internal/app/load_balancer_changes.go) for a reviewed operation. Use explicit allowlists at each boundary. Avoid arbitrary API proxies, generic unrestricted patches and implicit privilege escalation.

## Compatibility and scale

Prefer additive optional fields. Preserve older callers and make unsupported operations explicit. Coordinate changes to OpenAPI, generated clients, API examples, MCP exposure and permission documentation in the same milestone. Record rollout order when clients and server can temporarily differ.

Measure cost on the smallest supported profile affected by a change. Compare the same hardware, versions, workload, sample duration and cache state. Capture idle and active memory, CPU, API calls, response latency and relevant binary or UI size changes. Define a budget in the brief, investigate regressions and document exceptions. Keep expensive optional dependencies lazy. Never infer Raspberry Pi performance from a larger ARM server.

Start implementation with the [testing standard](testing.md). Use the [release runbook](release.md) for promotion and recovery.
