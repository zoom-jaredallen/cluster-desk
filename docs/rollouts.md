# Workload rollouts

Open **Rollouts** and search by workload name, namespace, kind or health. Open a row for readiness, update strategy, and the generation observed by the controller. **Revision history** shows retained Deployment ReplicaSets or StatefulSet and DaemonSet ControllerRevisions. **Problem Pods** links failing or unready Pods to scheduling and Pod diagnostics. Cluster Desk verifies owner references by UID, kind and name before associating Pods or history with a workload. Denied and partial reads are marked separately from empty inventories.

## Restart or restore a workload

1. Use **Review restart** for an eligible Deployment, StatefulSet or DaemonSet. A restart requests replacement Pods using the current template.
2. To restore a Deployment template, open **Revision history** and choose **Review rollback** on the earlier revision you want. The Deployment controller will reconcile the previous template, including its container settings, labels and volume references. This applies to the Pod template only. Deployment settings such as the replica count and update strategy stay in place. Referenced configuration and persistent data retain their current state.
3. Run the admission review, read the impact and type the exact workload name. Submit the confirmation within five minutes.
4. After Kubernetes accepts the change, refresh **Overview** and check the updated generation, readiness, and **Problem Pods**. If a request fails after confirmation, inspect the live workload before retrying.

Managed namespace administrators need Kubernetes patch access. Caller-token sessions use the caller's own Kubernetes permissions. Parent-owned workloads and workloads managed by Flux, Helm, Argo CD or other declared external sources are read-only here. A paused Deployment must be resumed before either change. StatefulSet partitions may leave some Pods on the older template. StatefulSets and DaemonSets with the **OnDelete** update strategy require manual Pod replacement. The **Recreate** Deployment strategy can interrupt all replicas.

Deployment rollback requires a complete, unambiguous revision history and a verified earlier ReplicaSet. If the selected object or revision changes during review, refresh and review again. A rollback can take time to observe and Kubernetes may later reject replacement Pods.

## API migration

Use the reviewed operations endpoint for restarts and rollbacks. The previous workload actions endpoint rejects these two requests with HTTP 409.

- List with `GET /api/v1/operations/rollouts?namespace=lab`. The namespace filter is optional.
- Read with `GET /api/v1/operations/rollouts/lab/Deployment/web`. Use the workload UID and, for rollback, a revision with `rollback: true`.
- Review with `POST /api/v1/namespaces/lab/operations/rollouts/Deployment/web`. Use the generation and revision resourceVersion from the selected detail. Submit `{"operation":"restart","targetUid":"<workload UID>","targetGeneration":3}` or `{"operation":"rollback","targetUid":"<workload UID>","targetGeneration":3,"revisionName":"<ReplicaSet name>","revisionUid":"<ReplicaSet UID>","revisionVersion":"<ReplicaSet resourceVersion>"}`.
- After HTTP 200, resubmit to the same endpoint with the selected intent and `"confirm":{"name":"web","token":"<review token>","expires":<review expires>}`. Preserve the integer expiry from review. HTTP 202 indicates Kubernetes accepted the patch.

Kubernetes reads require `get` and `list` on the relevant `apps/v1` workload types, `list` on `replicasets`, `controllerrevisions` and Pods, and `get` on the selected ReplicaSet for rollback. Writes require `patch` on the selected workload kind. The implementation uses the request's client-go transport and Kubernetes admission dry run. Restart updates the standard kubectl annotation. Deployment rollback copies the selected ReplicaSet Pod template. [kubectl restart source](https://github.com/kubernetes/kubectl/blob/v0.34.3/pkg/polymorphichelpers/objectrestarter.go), [kubectl rollback source](https://github.com/kubernetes/kubectl/blob/v0.34.3/pkg/polymorphichelpers/rollback.go).
