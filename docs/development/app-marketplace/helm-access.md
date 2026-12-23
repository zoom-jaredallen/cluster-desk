# Guided access for private Helm applications · RC83–84

## Ownership boundary

Start in **Workspace → Apps → Set up access**. The general load balancer target picker excludes Helm resources. Guided publication uses the installation record in the caller’s cluster, namespace UID, identity and mode. A managed session needs administrator access to that namespace and writes enabled.

| Check | Required evidence |
| --- | --- |
| Installation | One ready native K3s Helm operation, matching controller UID, operation marker and spec digest, no HelmChartConfig override, matching fingerprints and ready endpoints |
| Private Service | Recorded UID, single TCP web port on a private ClusterIP, exact workload selector and matching release annotations |
| Workload | Recorded Deployment or StatefulSet UID, current resource version, exact Helm owner, no other controller or protection marker, unambiguous pod membership |
| Publication | New Service name, NodePort or LoadBalancer, same TCP protocol and resolved backend port. Only the LoadBalancer listener can use a different Service port, bound to the confirmation. The new Service carries Cluster Desk’s manager and release labels and a non-controller reference to the workload UID. |

The server rechecks the binding on review, confirmation and after confirmation admission, before writing. Kubernetes cannot make a cross-object check and creation atomic. An intervening change can still occur after the final read. Recheck the Service and its endpoints before relying on the address.

Cluster Desk can withdraw the separate Service after verifying its ownership, selector, UID and revision. To change a published listener, withdraw the publication and start a new review. Changes to a chart-owned object stay with Helm. Flux-managed releases remain excluded.

## Guided NetworkPolicy checks · RC84

The Apps drawer opts into `checkNetworkPolicy=true` on the scoped GET for a single operation. The server first verifies the caller, journal, private backend and ready endpoints. It uses the same caller’s client to list `networking.k8s.io/v1` NetworkPolicies in that namespace. No role changes, watches, additional pod lookups or policy writes are required. The optional response fields are never journaled or fetched by inventory polling.

The assessment uses each endpoint pod’s live labels and TCP target port. It combines ingress rules across selecting policies, including empty selectors, expressions, default TCP, named ports and inclusive ranges. Egress-only policies do not isolate ingress. The most restrictive result across replicas wins. `policyExample` identifies one selecting policy for an affected pod, not the entire effective policy.

| `webBackend.networkPolicy` | Interpretation |
| --- | --- |
| `noMatchingRule` | At least one isolated pod lacks an ingress rule for the TCP target. |
| `restrictedSources` | A matching rule specifies sources and no all-source rule for that target was found on at least one pod. |
| `unrestricted` | No applicable source restriction was found. No warning appears. |
| `unknown` | The backend or policy list could not be evaluated. The check stops after two seconds or four pages of 100 policies. |
| Omitted | The caller did not request the check, no ready web backend was verified, or the server predates RC84. |

This snapshot is advisory. It cannot establish CNI enforcement, compute the source after address translation, evaluate vendor-specific policy resources or prove connectivity. It remains visible through guided Ingress, NodePort and LoadBalancer review. Reopen the drawer to resample. Publication still follows the existing ownership and admission checks. See [Kubernetes Network Policies](https://kubernetes.io/docs/concepts/services-networking/network-policies/).

## Regression checks

Run the following from the checkout with the browser dependencies installed.

```sh
go test -race ./internal/app -run 'Test(HelmAccessMetadata|ApplicationAccessLifecycle|ObservedWebBackend|CheckWebPolicy|WebPolicyStatus)$'
make web
(cd web && node --test --test-name-pattern='Apps counts every|pool publication|reviewed edits reject stale' tests/browser.test.mjs)
```

The application tests exercise both exposure types against an HTTP Kubernetes fixture, including the write and withdrawal requests. Reject cross-actor and out-of-scope requests, changed identities and ports, a different exposure type on confirmation, and private Service replacement during admission. Verify the chart Service remains protected. The browser test checks the workload revision and private Service identity on the request and ensures no generic target lookup occurs.

## RC83 lab review · 22 December 2026

| Cluster | Fixture | NodePort | LoadBalancer |
| --- | --- | --- | --- |
| Kubelab | Headlamp, TCP 80 → 4466 | Admission passed in both themes | Admission passed in both themes |
| Pi5 | Headlamp, TCP 80 → 4466 | Admission passed in both themes | Admission passed in both themes |

An isolated local RC83 server used a temporary journal reconstructed from each lab’s signed qualification, rendered objects and live Helm controller. The checks compared namespace and controller identities, operation markers, chart and values digests and runtime fingerprints. Kubernetes requests used the lab’s Cluster Desk ServiceAccount identity. Only scoped reads and Service creation with `dryRun=All` were allowed. Kubelab’s Jellyfin values differed from its mounted approval, so Jellyfin was excluded from live verification.

Chrome opened Apps, searched for Headlamp, checked port forwarding, reviewed both routes, checked the typed confirmation gate, cancelled and refreshed. The review drawer was inspected at desktop and phone widths. Before and after inventories matched for the Helm controller, workload, Services, ingresses and claims.

See [RC83 live LAN verification](../../candidate-qualification.md#15-rc83-guided-helm-access) for the subsequent publication and withdrawal results. Never withdraw the original chart Service.

## RC84 lab review · 23 December 2026

An isolated RC84 server used the scoped journal and Kubernetes admission procedure above. Both deployed consoles stayed on RC83. No route or NetworkPolicy was created, changed or removed.

| Check | Result |
| --- | --- |
| Pi5 Headlamp, live K3s | No selecting ingress restriction. Chrome showed no policy warning. NodePort and LoadBalancer passed server dry runs in light and dark themes. The before and after inventories and Helm identity matched. |
| Pi5 Cluster Desk, live K3s | A separate read-only check against the running pod and its policy returned `restrictedSources` on TCP 8080. Evaluating the same policy with 8081 as a hypothetical target returned `noMatchingRule`. |
| Kubelab policy replay | Substituting the recorded `private-lab` ingress rule in the Pi5 test transport showed the source warning for TCP 4466 through both publication reviews. Desktop and mobile layouts were checked in both themes. |
| Kubelab, live K3s | The recovered API and all seven nodes were ready. The live `private-lab` policy returned `restrictedSources` on TCP 4466. Both NodePort and LoadBalancer (listener 18083) passed server dry runs in light and dark themes. The warning persisted through confirmation, including at phone width. Headlamp inventory and Helm ownership matched before and after. |

An initial attempt during outage recovery encountered API rate limiting and a browser timeout. A fresh run after recovery passed all four reviews without those errors. The RC84 checks cover policy detection and admission. See the separate RC83 record for LAN reachability.
