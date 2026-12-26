# Estimate placement before changing a workload

Open **Capacity** to inspect requests by architecture and node. Select an architecture to filter the current page. Select a node to see its three largest contributors by requested CPU, then memory. Contributors are grouped by the direct controller reference on each visible pod, or by pod for standalone workloads. A Deployment can appear as multiple ReplicaSets.

**Show measured usage** reads current Metrics Server samples on demand. Open **Node resource history** from a node for the existing historical view when available. Measured consumption can differ from requests. A quiet container can still reserve a whole core.

## Preview a change

1. Choose a namespace and select **Preview change**, or open the preview from a supported workload. A Deployment, ReplicaSet or StatefulSet uses its current UID, pod template and desired replica count. Reopen a replaced workload from the directory.
2. Enter the desired total number of replicas. When opening a Deployment from Rollouts, leave **Surge** blank to use the live strategy. The API accepts `rollout: true` with a Deployment target and no explicit surge. A percentage rounds up against the desired count. Recreate requires no surge. Enter a number to override the estimate. The basic Create link assumes limits become requests. For pinned nodes or advanced container settings, model their constraints separately. For a new workload, enter the CPU and memory requests for one pod. For an existing workload, leave both fields blank to use its effective requests, including init containers and declared overhead. An override replaces the effective amount for the whole pod.
3. Select the required architecture. Enter additional required labels such as `pool=apps,zone=east`. A selector overrides the same key on the template. Enter tolerations such as `pool=apps:NoSchedule` for equal values or `gpu:NoExecute` for any value of a key. List claim names in the selected namespace, separated by commas.
4. Select **Estimate placement**. Read any quota or coverage warnings before comparing individual nodes. Change one constraint at a time to identify the blocker. Use [Diagnostics](diagnostics.md) for the scheduler's actual reasons after deployment.

For example, two AMD64 nodes with 1500m each cannot take one pod requesting 2000m. Two 1000m replicas can fit, one per node. A third 1000m surge pod would be blocked even with another 4000m on ARM64.

## How to interpret the estimate

The preview counts assigned, nonterminal pods across the cluster. It adds only the positive difference between the proposed peak and the current desired replica count. It leaves existing requests in place, then assigns each additional pod in node-name order and subtracts its requests and a pod slot before trying the next one. The **After placement** column reflects only tentative placements. A node that accepted a pod may show the reason it could not take another.

Cluster Desk checks architecture, required node selectors and affinity, hard taints, cordons, node readiness, known bound-volume affinity and unscoped request and pod quotas. Missing, partial and denied reads are reported independently. Remaining capacity is hidden for scoped managed sessions and incomplete pod inventories. Unknown volume bindings, attachment restrictions, changing replica counts, scoped quotas and admission defaults can leave the estimate incomplete.

This read-only calculation makes no reservations. It does not simulate preemption, replacement ordering, scheduling races, custom scheduler profiles, inter-pod affinity, host port conflicts, dynamic resource allocation, image compatibility or admission webhooks. Check the actual scheduler events before treating a greedy shortfall as final.

## API and access

The Workloads feature exposes two read-only operations to full console sessions. Proxy viewers have no access. Use the caller's existing Kubernetes permissions. No chart permission changes are required.

- `GET /api/v1/operations/capacity` lists nodes and active assigned pods. The default page has 50 nodes, with a maximum of 100. Follow `next` as `continue` with the same query and identity. Refresh from the beginning on HTTP 409. Architecture totals span all observed nodes. Pass `metrics=true` for a bounded node metrics list.
- `POST /api/v1/namespaces/{ns}/operations/capacity/preview` accepts a read-only draft. It also lists ResourceQuotas and LimitRanges in the namespace, gets a named apps/v1 controller when supplied, and gets up to eight named PVCs and their bound PVs when authorized. A scoped managed session reads only its permitted pod namespaces and skips PV and node metrics reads. An out-of-scope namespace returns HTTP 403 before upstream reads. The preview checks at most 100 nodes and reports a partial inventory above that limit.

A new draft can use the following body.

```json
{"replicas":2,"surge":1,"architecture":"amd64","requests":{"cpu":"1","memory":"256Mi"}}
```

To scale an existing controller, use its live identity. A supplied resourceVersion is checked alongside the UID.

```json
{"target":{"kind":"Deployment","name":"shop","uid":"example-uid","resourceVersion":"42"},"replicas":3}
```

An incomplete response may include `"podsState":"partial"`, `"metricsState":"missing"` and `"volumeState":"denied"` together. In this case the node rows omit `remaining`. An estimate can still identify independent selector or taint mismatches. Each inventory is bounded to twenty Kubernetes pages of 100 items. Metrics are disabled by default and never enter the placement calculation. Closing the workspace stops its requests. Existing [diagnostic checks](diagnostics.md) work independently.
