# Publish a workload through a Service

## From a Deployment

Open **Workloads → Deployment → Network**. The three Service types show counts for the selected workload. Check the address, Service name, port mappings and ready endpoints. A selector can match more than one workload. A missing endpoint read leaves readiness unknown. The workspace shows up to 100 matching Services and 100 matching Ingresses.

1. Choose **ClusterIP**, **NodePort** or **LoadBalancer**, then **Create Service**. The namespace and backend stay fixed. Verify the suggested port against the application listener. Add named TCP or UDP mappings as needed.
2. Review the manifest and any exposure warnings. Use **Back** to correct it. Confirm the exact Service name to apply. A pending external address can require a load balancer provider or available host ports.
3. For HTTP or HTTPS, select **Add Ingress** on the intended TCP port. Set a dedicated hostname, Ingress class, path, path type and TLS option. Review the [Ingress](ingresses.md) and confirm its name. A stale Deployment or Service requires a fresh selection. An unsuccessful Ingress creation leaves the Service in place.
4. Check DNS, client reachability and TLS separately. Withdraw the Ingress before the Service when retiring both. Shared routes and externally controlled resources remain visible for inspection. Change them through their owners.

## From Networking

Use **Networking → Load balancers → Publish service** to expose a Deployment or StatefulSet in its own namespace. Choose ClusterIP for an internal listener, NodePort for a node listener or LoadBalancer to request an address from the installed provider. Enter a numeric target port where the application listens. Review the selector and exposure, then confirm the Service name. The operation uses a Kubernetes Service and does not require KubeVirt or a certificate issuer.

A supported workload has a nonempty equality selector that matches its pod template. Cluster Desk confirms controller ownership of matching pods and checks for collisions with other standard pod templates in the namespace, including workloads scaled to zero. Deployment pods must be owned by ReplicaSets that belong to that Deployment. StatefulSet pods must be owned directly by the StatefulSet. A workload controlled by a parent or external reconciler remains read-only through this workflow.

The Service selector is based on workload labels. It follows new pods with those labels as the same workload scales or rolls out. Cluster Desk binds each review to the live workload UID, revision and observed pod membership. A Deployment or StatefulSet recreated with the same name has a different UID. It cannot inherit Cluster Desk's authority to edit or withdraw the old Service. Kubernetes garbage collection manages the old ownership reference. Wait for withdrawal or garbage collection before recreating a target with the same labels. Keep selectors unique when creating other workloads or pods, because Kubernetes continuously evaluates them and Cluster Desk checks for collisions when reading or reviewing a Service.

The Service detail shows EndpointSlice observations, including **Scaled to zero** for an empty Service whose target requests zero replicas. Test application responses separately. To route HTTP traffic, open **Create ingress** from the Service overview when Ingress is available. The action carries the Service namespace and name. Withdrawing a Service releases its endpoint and address configuration and leaves the workload running.

Publication requires administrator access in the chosen namespace and upstream list access to Pods and ReplicationControllers, Deployments, StatefulSets, ReplicaSets and DaemonSets, and Jobs and CronJobs. If any required read fails, Cluster Desk disables workload publication in that namespace. Service inventory and eligible VM publication remain available when their own APIs and permissions allow them.
