# Cluster diagnostics

Open **Diagnostics** from the Workloads workspace. Use **Nodes** for host conditions and eviction impact, **Pending pods** for scheduling and startup failures, and **Events** for recent observations. Search and filter the directories, then open the affected resource. The namespace picker filters pods and events. Node requests and eviction impact cover the namespaces visible to the session.

## Investigate a pending pod

1. Open the pod to see whether it has a node assignment. An assigned pod can stay Pending during mount, image pull or initialization.
2. Check **Recent pod events** for the scheduler's reported failure and when it happened. Events are retained for a limited time and relate to a specific pod identity. Older events may describe conditions that have since changed.
3. Compare **Current node checks** with the scheduler evidence. A node may be ruled out by a selector or required node affinity, a cordon, an untolerated hard taint or insufficient allocatable CPU, memory, ephemeral storage or pod slots. An architecture mismatch checks the node label the scheduler uses. Confirm that the workload's image supports the intended architecture before changing placement.
4. Follow checks marked **Unverified** to the responsible workload or controller. Kubernetes scheduler profiles, storage binding, inter-pod constraints, host ports, RuntimeClass handlers and dynamic resource allocation can affect placement. The scheduler also sees in-flight work beyond this API snapshot.

## Inspect node capacity and eviction impact

**Requested capacity** compares requests from active, assigned pods with the Node object's allocatable values. CPU or memory usage requires separate telemetry. The request calculation uses Kubernetes' resource accounting for init containers, restartable init sidecars, pod overhead, pod-level requests and reported in-place resize allocations. A partial read or managed namespace subtotal can omit requests from other pods.

**Eviction impact** shows active assigned pods and their matching policy/v1 PodDisruptionBudgets. The current allowance is shared across matching pods. Several visible pods can match the same budget, even if its allowance only covers one disruption. Overlapping budgets and stale status need investigation. An unhealthy Running pod may qualify for an exception. This view reports current status without issuing an eviction request.

Check pods without a controller reference, DaemonSet and static mirror pods, and pods that use local or ephemeral storage. An emptyDir is removed with its pod. A hostPath ties data access to the host. When available data cannot identify the locality of a claim or CSI volume, verify the volume and StorageClass separately.

## Access and evidence

Full console sessions with the Workloads feature can open diagnostics. Caller-token sessions use Kubernetes RBAC. Scoped managed sessions see pods, events and disruption budgets only in their managed namespaces. Cluster-wide capacity checks require cluster-wide pod list access. An unreadable source is shown as denied, missing, unavailable or partial. Refresh after correcting access, or reopen from the directory if a resource was replaced.

The Kubernetes reads are core/v1 Nodes (get and list), Pods (get and list), Events (list), and policy/v1 PodDisruptionBudgets (list in namespaces with observed pods). Each inventory request reads at most twenty Kubernetes pages of up to 100 objects per relevant resource, follows cancellation and returns allowlisted fields. Pod details display up to 50 retained events. The event summaries use recognized reason and scheduler message patterns without returning the provider's text. [Kubernetes scheduler request accounting](https://github.com/kubernetes/kubernetes/blob/v1.34.3/pkg/scheduler/framework/plugins/noderesources/fit.go) · [PodDisruptionBudget API and unhealthy policy](https://kubernetes.io/docs/tasks/run-application/configure-pdb/)

For a proposed replica count, rollout surge or new workload, use the [capacity preview](capacity-planning.md) before changing the cluster.
