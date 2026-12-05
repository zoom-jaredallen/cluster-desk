# Application networking · RC11 plan

An administrator can publish a Deployment, StatefulSet or supported guest, request a certificate from an existing issuer and route a DNS host to a TCP Service. Kubernetes owns endpoints, cert-manager owns key material and Traefik reconciles standard Ingress. Plain HTTP and Service inventory must work when cert-manager is absent. Container publication must work without KubeVirt.

## Shared contract

Keep the existing Service API and add workload target kinds. Add /api/v1/certificates and /api/v1/ingresses collections with optional namespace filtering. Put detail and reviewed operations under /api/v1/namespaces/{ns} in their respective collections. Use the existing request-scoped transport, generated types, scoped administrator write gate and audit. Distinguish missing APIs, denied reads and empty lists. Keep externally reconciled resources read-only. Bind review to actor, intent and live dependencies. Fail closed on stale identity. Exclude arbitrary annotations, key material, cross-namespace references, automatic DNS changes and direct controller writes. Keep MCP expansion separate until the new REST contracts are qualified.

## Operator journey

Use searchable, sortable directories under Networking, linked breadcrumbs and full-page details. Drawers handle bounded tasks and review. Keep the namespace filter when navigating. Deep links use #/load-balancers?scope=NS&service=NAME, #/certificates?scope=NS&certificate=NAME and #/ingresses?scope=NS&ingress=NAME. Link related objects by name. Show issuer readiness, renewal and issuance failures separately from route configuration, endpoint readiness and observed client reachability. Check long names, keyboard focus, read-only access and phone layouts.

## Delivery and acceptance

1. Lead owns routing, shared permissions, audit, navigation, generated contract integration and release files. Workers own separate feature files and additive schema fragments on isolated branches. Freeze shared route names and page props first. Rebuild both clients after merging.
2. Service worker proves same-namespace selectors, controller membership, collision rejection, scale-to-zero, replacement and withdrawal. Certificate worker evaluates the official client against pinned Kubernetes libraries, exercises issuer choice, reviewed issuance and failure states. Route worker builds standard Ingress with class, host, path, Service port and optional same-namespace TLS. Integrate TLS only after reconciling certificate identity. Each worker adds focused tests.
3. Lead verifies direct API denials, stale confirmation, optional dependencies, UI navigation, mobile and end-to-end behaviour. Independent review covers privilege expansion, data leakage and GitOps drift. Resolve findings before tagging.
4. Use uniquely owned lab fixtures, private test CA and reserved test DNS names. Probe real TCP/HTTP and HTTPS, hostname rejection, certificate replacement, workload distribution, policy boundaries and cleanup. Compare footprint with RC10. Record untested cases. Never use the public production issuer for trials.
5. Follow the [release runbook](release.md). Verify both native builds and attestations, roll the pinned chart, image and minimal RBAC through Flux, then check health, access, workload identities and scheduled verification. Remove fixture routes before rollback. Existing Services and certificates survive a console downgrade.

## Repeat the data path checks

Use a disposable mixed-architecture K3s lab with Traefik, enforced NetworkPolicy, cert-manager, kubectl, cmctl, OpenSSL 3 and curl. The client needs both HTTP and HTTPS access to the selected controller address. Check node taints and scheduling first. The fixture tolerates the Kubelab virtualization taint. It creates a unique namespace and a private CA, publishes reserved test hosts on the selected shared controller, scales its own Deployment and temporarily denies traffic to its own pods. It creates no public DNS records. Allow several minutes for certificate rotation and controller convergence.

Run the built console on loopback with writes enabled against the same explicit kubeconfig. Choose a new work directory below an existing private directory. Keep it until cleanup succeeds. Replace the example address with the approved controller IPv4 address.

```sh
clusterdesk -listen 127.0.0.1:18811 -allow-writes -kubeconfig "$KUBECONFIG"
# In another terminal with the same KUBECONFIG, from the checkout
trial() {
  python3 -B scripts/e2e/application_networking.py "$1" \
    --work "$HOME/desk-network-trial" --kubeconfig "$KUBECONFIG" \
    --address 192.0.2.10 --class-name traefik
}
for stage in setup services issue routes verify reject renew scale policy withdraw cleanup
do
  trial "$stage" || break
done
```

A failed stage can leave resources running. Inspect the recorded namespace and UID before resuming. Check for partially created objects before retrying a write. If withdrawal is incomplete, remove remaining trial Ingresses and Services individually after verifying their identity. Check the namespace contains only trial resources, run cleanup with the original work directory and stop the loopback server. Cleanup requires the original ownership label and sends a namespace UID precondition. Never substitute another namespace.

The workflow verifies both architectures behind the Deployment and endpoint readiness for the StatefulSet. Renewal is triggered with cmctl. The policy test keeps the TLS listener as a positive control. The fixture does not qualify public DNS, ACME, arbitrary ingress controllers or unattended renewal timing. For issuance and publication grants see the [unbound role examples](../../examples/managed/networking-roles.yaml), [workload Services](../workload-services.md), [certificates](../certificates.md) and [Ingress](../ingresses.md).
