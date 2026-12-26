# Trace application dependencies

Choose **Trace application** from a workload, an application with a supported runtime resource, an [Ingress](ingresses.md) or a [Service](workload-services.md). Open an Ingress to compare HTTP routes. Open a Service to compare its ports. A workload trace starts with its verified controller chain and shows related Services by selector.

**Path health** puts failures first. A failed connection identifies the first affected object on that path. If two paths share a Service, the dependency view shows one Service and preserves the relationships. In **Tree**, use Up and Down to move between resources, Left and Right to collapse and expand branches, and Home and End to move to the first and last resources. **Ordered list** includes the same objects and relationship evidence without indentation.

Choose **Pod diagnostics** to inspect a failing Pod by UID. Return to the trace and choose **Refresh trace** after making a repair at the workload's source. A replaced root must be opened again. Verify DNS, TLS trust and an actual application request from the intended client separately. The trace makes no network probes.

## Interpreting the evidence

- A missing Service or mismatched backend TCP port breaks the affected route. An external, selectorless or resource backend is unverified.
- A selector matching no Pods differs from selected Pods with no published endpoints. A verified owner requesting zero replicas can explain an empty Service. A selector alone cannot prove ownership.
- A ready endpoint requires a matching Service owner and EndpointSlice controller, port, Pod namespace, UID, address, selector and readiness evidence. Unknown readiness and inconsistent snapshots remain explicit. A false Pod readiness condition can justify inspecting a configured probe, but does not by itself prove the probe caused the failure.
- Controller links require a matching live owner reference. Claim names, certificate associations by TLS Secret name, and matching Flux Kustomization or HelmRelease names are side branches. They carry no authority to change an object. The trace never reads Secrets, Helm release records, private keys or TLS material.
- **Incomplete trace** identifies denied reads, unavailable APIs, inconsistent observations or collection limits. A partial result leaves other paths usable. Check permissions and refresh before inferring that a resource is absent.

## Access and limits

The full console workloads feature must be enabled. The proxy viewer cannot open traces. Managed users are limited to a permitted namespace. The request uses the current Kubernetes identity for `get` on the selected root and namespaced `list` on each related collection it needs. These can include Services, EndpointSlices, Pods, ReplicaSets, Deployments, DaemonSets, StatefulSets, Jobs and CronJobs. PVCs, cert-manager Certificates and Flux objects require independent list access. Disabled certificate and GitOps features skip their reads. No new write grant is required.

For example, request `GET /api/v1/namespaces/lab/operations/application-trace?kind=Ingress&name=shop&uid=<live-uid>`. Other supported roots are Service, Pod, Deployment, StatefulSet, DaemonSet, ReplicaSet, Job and CronJob. Use the exact kind, name and UID. The Go client exposes `Client.ApplicationTrace`.

A page defaults to 50 objects and accepts a `limit` from 1 to 100. Send the opaque `continue` value with the same query and identity to append nodes and edges. A changed graph or expired continuation returns HTTP 409. Refresh from the first page. Reads stop at 10 pages of 100 items per kind, 32 collection requests overall, 100 paths and 1,200 relationships. Controller traversal stops at depth 10. Large inventories can require a narrower investigation starting from a specific Pod or Service.
