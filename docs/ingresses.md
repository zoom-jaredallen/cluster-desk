# Application Ingress

Networking → Ingresses lists standard Kubernetes Ingress resources. Search by name, hostname, path or backend Service. Open a route to see the class, controller-reported addresses, TLS configuration and observed TCP endpoint readiness. Follow the Service link for backend details and the Certificate link for issuance, renewal and issuer status when the route uses a Certificate.

## Create a route

1. Choose **Create ingress** and select a namespace and an installed IngressClass. Choose a class served by the intended controller.
2. Enter an exact lowercase DNS hostname and an absolute path. Use **Prefix** for path segments such as `/docs` and its subpaths, or **Exact** for one path.
3. Select a same-namespace Service and TCP port. Eligible Services use a workload selector. Publish a Deployment, StatefulSet or supported guest as a Service first when needed.
4. Choose HTTP, a ready same-namespace cert-manager Certificate, or a same-namespace TLS Secret by exact name. The Certificate must cover the hostname, report readiness for its current generation and identify its TLS Secret. A manually managed Secret must contain a current server certificate covering the hostname and its matching private key.
5. Review the dry run, inspect the route and exposure, confirm the Ingress name and apply. Point DNS to the intended ingress controller and verify the route from the intended clients. For HTTPS, verify the client trust chain as well.

Cluster Desk reserves each selected hostname for a single Ingress. An existing exact, overlapping wildcard or hostless HTTP rule can prevent creation. Resolve conflicts with the existing route owner. Confirmed creations are serialized within each Cluster Desk process. Kubernetes admission policies can enforce cluster-wide uniqueness across independent writers.

An address reported by the controller and ready endpoints describe separate observations. DNS, firewall rules and application responses determine client reachability.

## Withdraw a route

Open a Cluster Desk Ingress, choose **Withdraw ingress**, review the affected routes and confirm its name. Kubernetes checks the same Ingress UID and resource version when deleting it. Wait for the withdrawal to clear and verify that clients can no longer reach the route. Manage routes reconciled by an external controller at their source.

## Access

In managed mode, creation and withdrawal require an administrator in the selected namespace. Kubernetes permissions include cluster-wide Ingress list for conflict detection, Ingress get in readable namespaces, IngressClass get and list, and Service get and list. EndpointSlice list enables readiness observations. Grant namespaced Ingress create and delete only where operators should publish.

TLS validation uses an exact Secret get. Scope those optional grants to eligible TLS Secret names with Kubernetes `resourceNames` where possible. The Certificate flow also needs a namespaced cert-manager Certificate get. The Certificate and manually managed Secret flows use the normal request identity and return object names only. HTTP creation is independent of cert-manager and Secret permissions.

See [Kubernetes Ingress](https://kubernetes.io/docs/concepts/services-networking/ingress/) and the [cert-manager API reference](https://cert-manager.io/docs/reference/api-docs/).

### Destination and ownership checks

For standard K3s publication, grant EndpointSlice and Pod list in the selected namespace. At review and again after admission dry run, Cluster Desk checks the Service identity and verifies each current EndpointSlice against the standard Kubernetes controller, owning Service UID and selected Pod identities and addresses. Zero endpoints are allowed. Other endpoint controllers require separate qualification. Certificate-backed TLS also needs an explicit cert-manager association on the Secret.

Kubernetes reconciles Services and routes continuously. Independent changes can race the final write or redirect a route afterwards. Protect endpoint, workload, Secret and Ingress writes with RBAC and admission policy. Withdraw routes before reusing their Service names. Cluster Desk offers withdrawal only for its labelled routes whose live routing fields still belong to its field manager. Copied or externally managed objects stay read-only. Field management records are ownership hints and grant no permissions.
