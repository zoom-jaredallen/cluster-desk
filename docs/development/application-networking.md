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
