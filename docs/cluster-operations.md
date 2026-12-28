# Cluster operations

For reviewed evacuation, use [Plan maintenance](resilience-and-infrastructure.md). The optional workflow moves one Pod at a time and checks storage and Service endpoints before the next move.

For a failing Deployment, start with [Health, Configuration and Network](application-intelligence.md).

Use the Workloads module in a full console session. These views query Kubernetes on demand using the existing client-go transport. No additional controller is required.

- Use [Capacity](capacity-planning.md) to estimate placement before creating, scaling or rolling out a workload.
- Open [Alerts](monitoring.md#alerts) to review current failures and recommendations. Follow [Trace application](application-trace.md) to locate the first broken connection on a route.
- Start in [Scheduling and events](diagnostics.md) for a Pending pod. Compare the scheduler's evidence with current capacity, architecture, affinity and taints. Open a node to inspect conditions and disruption budgets. Missing permissions or incomplete inventory limit what the checks can establish.
- Use [Quotas and limits](limits.md) when admission rejects new pods or assigns unexpected defaults. Select a namespace to review policies. Changes affect subsequent admissions.
- Open [Rollouts](rollouts.md) for controller health, problem pods, revision history and reviewed recovery. Restart a supported workload or restore a verified Deployment revision. Reconcile externally managed workloads at their source.

Reviews use a server-side admission dry run and expire in five minutes. Type the target name to apply. Refresh after a conflict, lost response or server restart. Check the live state before retrying. Kubernetes controllers can change resources while you review.

## Node scheduling

Open a node and inspect its pods, capacity and disruption budgets before selecting **Cordon node**. Ordinary new placements stop. Existing pods stay in place. Direct assignments, tolerations and DaemonSets can still permit placement. This action never evicts pods, migrates guests, drains or reboots the host. **Uncordon node** restores eligibility subject to normal scheduler checks. Recheck readiness afterwards.

The chart defaults to scheduling changes disabled. Managed mode requires writes, an administrator with all-namespace access, the Workloads feature and `operations.nodeMaintenance: true`. For a standalone server set `CLUSTERDESK_NODE_MAINTENANCE=true` with writes enabled. Caller-token sessions use the caller's own Kubernetes permissions. Proxy viewers have no operations routes.

## Managed installation

Start with the workload profile. Inventory needs reads on nodes, pods, events, namespaces, controllers, history, disruption budgets, quotas and limit ranges. Rollout recovery uses existing workload patch access. Review the [incremental roles](../examples/managed/operations-roles.yaml). Bind reads and namespace writes separately. Prefer RoleBindings where scope permits. A RoleBinding cannot grant node access.

1. Before granting writes, adapt **both** identity conditions in the [admission example](../examples/managed/operations-policy.yaml). Install the policies and Deny bindings on a cluster supporting [ValidatingAdmissionPolicy](https://kubernetes.io/docs/reference/access-authn-authz/validating-admission-policy/). Check observed generations and type checking. Maintain the node field comparisons when upgrading Kubernetes.
2. Bind only the roles needed. Test dry runs as that service account. A scheduling toggle must succeed, a simultaneous label or taint edit must fail and a quota without the management label must fail. Admission applies only to the named identity. Independently secure any additional identities. RBAC alone cannot restrict a patch to one field. The app also checks live identity, ownership and revision.
3. Enable node scheduling only after those checks. No new node create, delete, status or eviction permission is required. Monitor admission bindings for drift. Remove write bindings before removing guards.

Downgrade by disabling scheduling, revoking incremental grants and restoring the previous chart commit and image digest through Git. Older releases have different rollout controls. Restore intended scheduling, namespace policies and workload templates separately. A software rollback leaves those Kubernetes objects intact.

## Qualification

Run `bash scripts/e2e/node_scheduling.sh ./bin/clusterdesk` on a disposable Docker host. This starts and removes a privileged single-node K3s container and exercises real scheduling changes, denied patches and stale requests.

For a mixed lab, run the local candidate on loopback with the intended Kubernetes identity and writes enabled. Use [cluster_operations.py](../scripts/e2e/cluster_operations.py) with the same explicit kubeconfig, port and a fresh private work directory. Run stages `setup`, `admission`, `recovery`, `controllers`, `pending`, `check` and `finish` in order. Keep the state file for cleanup. The fixture deliberately fails one disposable rollout, requests more CPU than fits and creates a disruption budget. Run finish after failures too. Investigate identity conflicts or unexpected objects before removing anything. No existing node or guest is a mutation target.
