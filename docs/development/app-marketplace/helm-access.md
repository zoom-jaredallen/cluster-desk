# Guided access for private Helm applications · RC83–85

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

## Guided ingress exceptions · RC85

The scoped operation read also returns `webBackend.policySources` for recognised access policies. A verified native web workload can open the editor from the restriction warning or through **Manage access** after saving a launch address. Discovery and background inventory make no additional policy calls.

Use `POST /api/v1/namespaces/{ns}/management/app-installs/operations/{id}/network-policy` for both steps. The server accepts only a source, action, observed Service UID, workload UID and revision on review. An enabled local writer or a managed administrator with write access to the app namespace must own the installation record. The request uses that caller’s Kubernetes client throughout.

- **Peer.** Accept one unicast IP as a host prefix, or the K3s Traefik preset. For Traefik, verify the ingress class and ready, non-host-network controller pods. A single peer combines the namespace and pod selectors. Never accept arbitrary selectors, ranges or YAML. The preset requires read access to the Traefik IngressClass and matching pods in kube-system.
- **Target.** Require a complete policy inventory, matching Helm identity and release fingerprints, an unambiguous selector and ready endpoint membership. Every selected replica must have a separate ingress restriction. Creating the first selecting ingress policy could isolate a previously open pod. Removing the last could open it. Either case stops review.
- **Review.** Generate one ingress-only policy per operation and source for the actual TCP target. Kubernetes dry-runs the create or delete. An altered create response fails review. A five-minute token binds the actor, scope, controller and target identities, members, policy revisions, action and reviewed YAML. The server never updates existing policies.
- **Confirmation.** Require the token, expiration and reviewed name. Repeat dry run and recheck the plan before writing. Delete only an exact matching policy with the workload owner reference, expected metadata and no external manager or finalizers. Send both UID and resource version preconditions. Review, create and delete use the existing activity log. No IP or YAML is copied into the journal.
- **Operational limits.** The namespace needs list and the requested create or delete permission. Admission can deny either. Existing Helm, Flux and administrator policies stay under their original ownership. The workload owner reference supports garbage collection on workload deletion. Check exceptions before upgrades or changes to the selector, port or base policy. Drift can require manual cleanup at the source. Pod label changes and cross-resource writes cannot be made atomic. Always retest actual traffic.

## Regression checks

Run the following from the checkout with the browser dependencies installed.

```sh
go test -race ./internal/app -run 'Test(AccessSource|AccessSourceController|HelmAccessMetadata|ApplicationAccessLifecycle|ObservedWebBackend|CheckWebPolicy|WebPolicyStatus)$'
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

## RC85 lab review · 23 December 2026

The development build served the Apps UI and API from an isolated local server with a disposable installation journal. Requests used the deployed Cluster Desk service account permissions through each lab’s Kubernetes API. Both existing consoles stayed on RC84. Chromium covered light and dark themes, a 390 px YAML preview and saved-address re-entry. The saved-address regression used the browser fixture.

| Lab | Evidence |
| --- | --- |
| Pi5 | The existing private Headlamp had no restriction and exposed no policy action. An isolated copy used the same verified chart and values in a disposable namespace with a restricted baseline. The browser reviewed the Traefik peer by server dry run, applied an IP rule, reloaded, found the rule and removed it. A tokenless test client went from denied to HTTP 200 to denied in both themes. The temporary HelmChart and namespace were removed. |
| Kubelab | Headlamp’s existing ingress restriction was detected on TCP 4466. Admission denied the Cluster Desk service account’s IP and controller dry runs. The drawer showed a recovery message and no Apply action. The subsequent scoped admission change and live results are recorded below. |

Both original deployments, HelmChart identities and Service inventories were unchanged. No NodePort, LoadBalancer or Ingress was published. Controller peer review does not prove end-to-end ingress connectivity.

**Kubelab after admission.** The [GitOps exception](https://github.com/zoom-jaredallen/kubelab/commit/c78945dc93db5eb01a8cfaf27823ed9eb5de15ba) permits creation and deletion of one rule for the verified Headlamp operation and workload, TCP 4466 and source `192.0.2.25/32`. Admission rejected changes to the source, port, selector or owner and rejected the Traefik preset. The isolated candidate and deployed RC85 console each completed review, creation, refresh and removal in both themes. The original `private-lab` policy retained its UID and spec. The admission exception remains in GitOps. No additional rule remains.

The documentation-only address tests policy management. Kubelab LAN traffic and end-to-end Traefik access remain unverified for this rule. Pi5 supplied the isolated client enforcement test. See [deployment checks and recovery](../../validation.md#15-rc85-guided-networkpolicy-configuration).
