# Guided access for private Helm applications · RC83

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

## Regression checks

Run the following from the checkout with the browser dependencies installed.

```sh
go test -race ./internal/app -run 'Test(HelmAccessMetadata|ApplicationAccessLifecycle|ObservedWebBackend)$'
make web
(cd web && node --test --test-name-pattern='Apps counts every|pool publication|reviewed edits reject stale' tests/browser.test.mjs)
```

The application tests exercise both exposure types against an HTTP Kubernetes fixture, including the write and withdrawal requests. Reject cross-actor and out-of-scope requests, changed identities and ports, a different exposure type on confirmation, and private Service replacement during admission. Verify the chart Service remains protected. The browser test checks the workload revision and private Service identity on the request and ensures no generic target lookup occurs.

## Lab review · 22 December 2026

| Cluster | Fixture | NodePort | LoadBalancer |
| --- | --- | --- | --- |
| Kubelab | Headlamp, TCP 80 → 4466 | Admission passed in both themes | Admission passed in both themes |
| Pi5 | Headlamp, TCP 80 → 4466 | Admission passed in both themes | Admission passed in both themes |

An isolated local RC83 server used a temporary journal reconstructed from each lab’s signed qualification, rendered objects and live Helm controller. The checks compared namespace and controller identities, operation markers, chart and values digests and runtime fingerprints. Kubernetes requests used the lab’s Cluster Desk ServiceAccount identity. Only scoped reads and Service creation with `dryRun=All` were allowed. Kubelab’s Jellyfin values differed from its mounted approval, so Jellyfin was excluded from live verification.

Chrome opened Apps, searched for Headlamp, checked port forwarding, reviewed both routes, checked the typed confirmation gate, cancelled and refreshed. The review drawer was inspected at desktop and phone widths. Before and after inventories matched for the Helm controller, workload, Services, ingresses and claims.

This verifies browser review and Kubernetes admission. A deployed managed-session test, persistent publication, address assignment, external reachability and live withdrawal remain separate release checks. Use a disposable installation on an isolated network for those checks. Never withdraw the original chart Service.
