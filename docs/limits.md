# Namespace policies

Open **Namespace policies** from the workload navigation. Filter by namespace, name or kind. Select a namespace to open its policy workspace or select a policy to inspect its settings. The namespace filter and directory search stay in the URL when you open a policy.

## Read the admission rules

- **ResourceQuota** shows the configured limit, the enforced limit from quota status, observed usage and remaining headroom. Headroom is zero when recorded usage reaches or exceeds the enforced limit. A dash means Kubernetes has yet to report a value. Configured and enforced limits can differ while the quota controller reconciles. Each quota has its own headroom. Other quotas can restrict the same request, and scoped quotas apply to a subset of resources.
- **LimitRange** shows defaults, minimums, maximums and limit-to-request ratios by resource and object type. Kubernetes can supply container defaults during admission. If several LimitRanges define the same default, Kubernetes may use any of them.
- An admission rejection prevents Kubernetes from creating or updating the object. A Pod that exists and is pending can still have a scheduling problem involving its requests or node capacity. Use Diagnostics to inspect that Pod.

A partial, denied or unavailable read has its own state for each policy kind. Refresh or choose a narrower namespace when some observations are missing.

## Review a change

1. Open the namespace workspace. Choose **Create policy** or open a Cluster Desk policy and choose **Edit policy** or **Remove policy**.
2. Choose the kind and set the supported resource values. Use whole millicores for CPU (`250m`), whole bytes for memory and storage (`512Mi` or `2Gi`), and whole numbers for resource counts (`5`). Limit-to-request ratios start at `1`.
3. Select **Review change**. Read the consequences for future admissions and check the reviewed quantities. The review includes any standard LimitRange defaults Kubernetes derives from the submitted bounds.
4. Type the policy name and apply. Refresh for the current policy, observed quota usage or completed removal. An accepted response records the API write. Kubernetes may still be reconciling quota status or removing the policy.

ResourceQuota edits support CPU, memory, storage and ephemeral storage constraints and selected built-in resource counts. LimitRange edits support container and Pod CPU and memory rules and PVC storage bounds. Existing unfamiliar rules remain visible where Kubernetes exposes their resource quantities. Updating supported entries preserves other entries and quota scopes. Removing a policy removes its entire admission rule set. Existing Pods keep the resource requests and limits assigned when Kubernetes admitted them.

In managed mode an administrator needs namespace write scope. Caller-token sessions use Kubernetes authorization. The workspace protects reserved namespaces, terminating namespaces and namespaces marked `clusterdesk.local/protected`. A namespace administered through GitOps can have its own independent Cluster Desk policy. Policy changes require the policy itself to have Cluster Desk ownership. External controllers, owner references, finalizers and unverifiable ownership make a policy read-only. Update policies owned by another system at their source.

## API and permissions

Read `GET /api/v1/operations/limits?namespace=NAME`. Omit the filter for the available inventory. Managed viewers and scoped administrators see their enrolled namespaces. `quotaState` and `limitRangeState` report coverage independently.

Post review and apply requests to `/api/v1/namespaces/{ns}/operations/limits/change`. A review returns `200` and a five-minute actor-bound token after admission dry run. Repeat the reviewed intent with `confirm.name`, `confirm.token` and `confirm.expires` to request a `202` apply. Updates and removals require the selected `targetUid` and `targetRevision`. Namespace identity and sibling policy revisions are checked before review and rechecked before the write. Patch and deletion use UID and resourceVersion preconditions. Deletion uses orphan propagation to protect any separately owned dependents.

The request-scoped Kubernetes identity needs `list` on core/v1 `resourcequotas` and `limitranges`. Changes also require `get` on the target namespace and `get` and the operation verb (`create`, `patch`, or `delete`) on the relevant policy resource. Creation records `clusterdesk.local/policy-managed=true` under the `cluster-desk-policy` field manager. Cluster Desk compares observed managed fields and external ownership markers before editing or removing a policy.

See Kubernetes [Resource Quotas](https://v1-34.docs.kubernetes.io/docs/concepts/policy/resource-quotas/) and [Limit Ranges](https://v1-34.docs.kubernetes.io/docs/concepts/policy/limit-range/) for admission behavior.
