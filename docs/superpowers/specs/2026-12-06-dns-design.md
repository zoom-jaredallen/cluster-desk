# DNS management for ExternalDNS and stock K3s

Design for review, 6 December 2026. Cluster Desk baseline `ebe32c0`. One implementation owner across API, UI, packaging and tests. Follow the [architecture](../../development/architecture.md), [testing](../../development/testing.md) and [release](../../development/release.md) standards.

## Operator outcome

An administrator can give a VM, Service or other stable address a name, see who publishes it and check what pods actually resolve. A small K3s installation can provide internal names using its bundled CoreDNS alone. Existing ExternalDNS installations can publish through their configured providers. Installing Cluster Desk changes no DNS records or controller configuration.

The operator chose pod access for new internal names, reviewed changes for Flux and direct administration for standalone K3s. Keep existing LAN, public and Active Directory DNS intact. Pod scope describes the resolver path. A client with network access to cluster DNS may also query it. DNS provides neither network isolation nor automatic connectivity to the target.

### What the administrator sees

For example, an administrator chooses **Pods**, enters `build`, selects a stable address and reviews `build.pods.home.arpa` with a five-minute TTL. In Kubelab the next action opens the configured Git source and supplies a merge fragment. On an enrolled standalone installation the administrator can apply the change directly. After propagation a lookup shows the answer from cluster DNS. The existing UniFi and Route 53 destinations receive no request.

The suffix in this example is a design suggestion. Select an unused zone during setup. A pod name is visible across namespaces that use the cluster resolver. Pods with custom DNS settings may receive a different answer.

## Decisions and alternatives

| Destination | Source of truth | How changes reach DNS |
| --- | --- | --- |
| Pods | A dedicated zone in the K3s custom ConfigMap | The stock CoreDNS file plugin serves a small authoritative zone |
| ExternalDNS provider | A selected Service, Ingress or DNSEndpoint | The selected ExternalDNS controller reconciles its existing provider |
| Existing controller or Git owner | Its original source | Open the owner and prepare a reviewed change |

Use the [K3s custom imports](https://docs.k3s.io/advanced#coredns-custom-configuration-imports) and [CoreDNS file plugin](https://coredns.io/plugins/file/). A zone file supports record TTLs and aliases with no extra controller. A second hosts stanza conflicts with K3s's existing hosts plugin in the root server block. A separate hosts block is possible but limits record types. The [ExternalDNS CoreDNS provider](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/tutorials/coredns.md) expects a DNS data backend in etcd. Adding one increases deployment and recovery costs. Never connect to the K3s datastore for DNS.

Keep ExternalDNS in charge of its provider records. No additional provider SDK, credential collection, standalone DNS deployment, LAN listener, router change, zone delegation or scheduled synchronizer. No automatic migration, cleanup or exposure of existing records.

## Observed baseline and opt-in setup

Kubelab GitOps baseline `681f40bd` uses K3s 1.36.3+k3s1 with CoreDNS 1.14.6. The default service is ClusterIP. The Flux-owned `kube-system/coredns-custom` contains an existing AD forwarding block. Leave that key, the main Corefile, NodeHosts, Service, upstream resolvers and AD servers unchanged. No new LoadBalancer, NodePort, ingress, host port or external forwarding. No replication into UniFi.

ExternalDNS 0.23.0 already handles Route 53 Services and UniFi Services and Ingresses. Both select labels, manage A records with TXT ownership and use upsert-only. The [DNSEndpoint CRD](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/sources/crd.md) is installed. Neither deployment currently enables the CRD source. Show existing sources immediately when authorized. Mark standalone endpoint publication unavailable until the chosen controller watches the CRD and has permission. Keep both existing source lists, filters, owner IDs, TXT prefixes and policies. The AWS write allowlist is a separate restriction. Never silently broaden it.

Each integration is optional and disabled for writes by default. Document a reviewed bootstrap for each. Give an administrator a rendered setup fragment and verification steps. No automatic installation or cluster-wide permission expansion. Standalone K3s needs neither ExternalDNS nor Flux for pod records.

### Enrollment and discovery boundary

Use versioned, administrator-controlled deployment configuration supplied by Helm or the equivalent local configuration. Each destination has an immutable ID, explicit audience, allowed suffixes, mode (observe, Git review or standalone), and permitted source namespaces. Pin the CoreDNS map, server block and Service or the ExternalDNS deployment, selectors and source kinds. Optionally bind a trusted Git browser location. Reject overlapping destinations unless their audiences and selectors explicitly separate them. A resource label alone never grants authority. Missing configuration permits discovery within existing read permissions only.

For direct ExternalDNS writes require a cluster administrator to register the complete set of potentially competing controllers, including any outside the cluster, and dedicate the writable suffix and selector to one controller per audience. If the controller set cannot be established, allow review only. Enrollment cannot override incomplete source visibility. Re-read all registered controller settings and require complete reads of **every watched namespace and relevant source kind** that could claim the name. Cluster-wide watchers therefore need cluster-wide source reads for direct mode. Refuse direct mode for unsupported sources, conflicting names, ambiguous matches, missing pages, excessive inventories or denied scopes. Do not reveal hidden object names in errors. Recheck on apply and report later drift. Kubernetes does not provide a cross-object transaction, so use admission and exclusive delegation to prevent competing writers.

## Pod zones

1. Require an operator-selected exclusive suffix. Suggest `pods.home.arpa` as an editable example. Never activate a guessed zone. Reject the root, single labels, reverse trees, service discovery suffixes, overlapping configured zones and conflicting imports or forwarders. Check the actual cluster domain. If discovery is ambiguous require manual review. Explain that the entire suffix becomes authoritative and shadows matching upstream names. Reserve the apex and nameserver. Keep the AD suffix outside this zone.
2. Verify the active Corefile imports `*.server`, the custom volume is mounted as a directory, and the DNS Service has an appropriate address. On unsupported distributions allow inventory and a diagnostic explanation. Never rewrite a packaged K3s manifest. Detect ownership through Flux labels, Helm annotations, controlling references and the configured source binding. Treat unclear ownership as review only.
3. Bootstrap once through an administrator-reviewed manifest or Git change. Merge two unique data keys into the existing custom ConfigMap. Never replace the whole map. The fixed server block serves just this suffix from the adjacent zone file. The generated file contains an ownership marker, SOA, NS, a nameserver address pointing to the DNS Service, and sorted records. Choose a separate key pair per zone. Show precisely which additional keys are introduced. Require a reviewed bootstrap even on standalone installs when the ConfigMap is missing. This avoids granting ConfigMap creation in kube-system to the app.
4. Use a strict generated subset of zone syntax. Accept relative labels from the editor and display normalized absolute names before review. Support multiple A or AAAA values per set and one absolute CNAME target. Require literal addresses of the correct family, canonical ASCII DNS names, and integral TTLs from 30 to 86400 seconds, default 300. Reject unsupported types, duplicate values, alias coexistence, local alias cycles, reserved names, wildcards, directives, control characters and raw zone or Corefile text. Reject ambiguous relative targets. Preserve unrelated keys byte for byte. If a managed file no longer round-trips, stop writes and show manual recovery.
5. Increment the live SOA serial on every changed zone, including rollback. Refuse unsafe serial transitions. Render deterministic output, cap each zone at 1,000 sets and 256 KiB, and check the complete ConfigMap size before review. Re-read on commit. Direct mode can patch only an enrolled zone file after the initial server block matches exactly. Changing the suffix, server block or removing a whole zone requires separate administrative review. Removing the last record leaves a valid empty zone.
6. Observe propagation. Kubelet projections, Corefile reload, the zone serial poll and resolver caches can delay answers. Show saved, waiting, observed, mismatch and query failure separately. Never restart CoreDNS automatically. Report stale serials or failed reloads with a runbook. For rollback restore the last good records with a newer serial, or remove only the two owned keys via the original bootstrap path. Verify cluster discovery and existing forwarding afterward.

## ExternalDNS

- Discover configured controller deployments and allow explicit bindings for nonstandard names. Report readiness, watched namespace and sources, compatible record types, domain restrictions, ownership mode and source selection. Return allowlisted fields only. Ignore environment values, unknown args, Secret data and arbitrary provider URLs. Distinguish a webhook from a positively identified provider. Never infer public visibility from the provider name alone.
- Inventory the caller's authorized Services, Ingress rules and endpoints. Show source, requested names, targets, effective TTL if known, publication destination and owner. A request is distinct from an observed answer. Label unavailable provider inventory clearly. Exclude TXT ownership values from editing. Existing provider-only records remain outside this inventory.
- For standalone records use the official Kubernetes dynamic client for the discovered, namespaced `externaldns.k8s.io/v1alpha1` resource. One record set per new object. A server-configured destination fixes zone, allowed namespaces, public or private audience, ownership, required labels and annotations. Validate actual controller selectors including exclusions. Fail closed for ambiguous matches, unsupported filters, conflicting sources, missing versions or incomplete discovery. Never infer that CRD presence alone enables publishing.
- First allow A. Offer AAAA and CNAME only with explicit matching controller and provider support. Validate the target, domain boundary, TTL and duplicate sets. Keep public publishing separately enabled and reviewed. Never copy a VM address into a public record automatically. The review shows destination, before and after values, ownership and expected deletion behaviour. Recheck immediately before applying. Unknown provider IAM remains a possible reconciliation failure.
- Direct writes cover only enrolled Cluster Desk endpoints. Preserve unrelated metadata and unknown fields. Other sources link to their owner for changes. Never edit a generated equivalent behind a Service, Ingress or another reconciler. Keep source deletion distinct from actual DNS removal. With upsert-only, label the action **Remove source**, warn that remote records can remain and give cleanup checks. Never globally switch a controller to sync.
- Document enabling the additional CRD source on a chosen controller, its namespaced list/watch/read and required status permissions, and a dry run with a unique test suffix. Validate label separation using the installed version before broadening an existing controller. Roll back source configuration only after reviewing surviving records and ownership markers.

## Review, access and changes

Use existing Go request transport and client-go v0.36.2 typed clients for core objects and dynamic discovery for the optional CRD. Keep generated types at the API boundary. No new runtime daemon, provider API tokens or database schema. Check the [client register](../../development/clients.md) if an additional DNS wire library is needed for bounded queries. Prefer an existing compatible dependency. Record its version and cost before introducing a direct dependency.

| Identity or feature | Requested Kubernetes access | Restrictions |
| --- | --- | --- |
| Inventory user | get/list authorized Services, Ingresses and optional DNSEndpoints | Enforce namespace scope on every request. Expose cluster-wide zone contents only to cluster administrators |
| Diagnostics | get named DNS Service, CoreDNS and enrolled ExternalDNS Deployments, named CoreDNS ConfigMaps | Administrator only. Project safe fields. No Secret reads, pod exec or arbitrary log access |
| Flux review | Same reads and existing scoped source discovery | Produce a patch and trusted browser handoff. No live patch, Git credentials or automatic push |
| Standalone pod writer | get/patch only the named custom ConfigMap | Separate opt-in cluster administrator permission. Limit keys in application and document admission enforcement |
| Standalone endpoint writer | get/list/create/patch/delete DNSEndpoints in enrolled namespaces | Explicit DNS administration and destination grant. No status writes by Cluster Desk |

Kubernetes RBAC cannot restrict individual ConfigMap keys or labels. Keep write grants off by default and restrict other write paths using admission in shared installations. Guard the named map and enrolled records in generic Cluster Desk editors so DNS restrictions cannot be bypassed there. Do not grant broader kube-system access to enable DNS. User, session mode, Kubernetes authorization and destination policy must all allow the operation. Denied and unsupported are separate states.

Use reviewed Git handoff for all Flux-owned resources, including Kubelab's custom map and controller configuration. Link only to trusted configured repository paths. The first release has no repository reader. Always produce a manual merge fragment with the intended keys, observed object revision, expected prior managed values, new values and any known Flux revision. A Flux revision describes the last observed reconciliation. It cannot prove the content of a Git file. Show a browser link only for a configured, trusted location. If the path is unknown, tell the operator how to locate the controlling source. Require comparison with the current source before merging. Offer no live apply in this mode. Recompute the serial from the newest Git and live versions if another change is pending. Never present a rendered object as a source file. Never export live metadata, Secret values or unrelated Corefile text. The operator reviews the diff and submits the Git change. Mark pending until the desired source and resolver answer are observed. Keep the handoff usable without a write token in the browser.

For unmanaged standalone installations use a short-lived, single-use review bound to actor, mode, scope, destination, action, content hash, source identity and version. Recheck ownership, permissions, uniqueness and controller settings on apply. Use JSON Patch tests for UID, resourceVersion and original key value, create-only on new endpoints, and UID/version preconditions on deletion. Return conflict on drift. Do not blindly retry uncertain writes. Refresh before resubmission. Record action, identity, object reference, outcome and correlation in Activity. Omit credentials, raw manifests and arbitrary query contents.

## Interface and contract

Follow [Cluster Desk design](../../../DESIGN.md). Add **Networking → DNS** with linked breadcrumbs, a full-page directory and tabs for Records, Destinations and Lookup. Default to Records. Use existing RowTable filtering, sorting, pagination, search and namespace scope. Keep pod zones visibly cluster-wide. Use text for audience and status. The default table shows name, type, target, audience, source and last observation. Distinguish requested, observed and stale. Preserve filters and scroll position on return.

A record opens a full page with answers, ownership, change history available to the caller and checks. A single drawer handles a focused create or edit. Select destination first, then name, type, values and TTL. Show the resulting FQDN, audience and review diff. Use **Prepare Git change** or **Apply record** according to the verified path. Destructive review requires the exact name. A VM or Service may prefill a stable address after explicit selection. Mark ephemeral addresses and explain that a copied value is static. Never silently follow DHCP changes.

Use accessible keyboard controls, return focus, announce errors and preserve drafts on conflicts. On phones prioritize name, audience and state and move remaining fields into details. Distinguish disabled, denied, unavailable, partial, empty and filtered results. Provide a concrete next action in each state. No additional dashboard or provider credential forms.

Proposed REST operations under `/api/v1/dns` follow existing session, origin and write guards. Define them first in OpenAPI and regenerate clients.

| Method and path | Result |
| --- | --- |
| GET /destinations | Scoped ID, audience, zone, source kinds, capabilities, readiness and blockers |
| GET /records | Bounded page by destination, namespace and opaque cursor, with partial-source reasons |
| POST /review | Validate typed intent. Return a safe diff and one of direct ticket, Git handoff, or blocked reason |
| POST /apply | Consume a direct ticket. Return object identity and pending state |
| POST /lookup | Report observed answer, TTL, resolver perspective, time and result code when available |

Example review input for an enrolled pod zone:

```json
{"destination":"pods","action":"create","name":"build","type":"A","values":["192.0.2.15"],"ttl":300}
```

Derive scope, ownership and suffix from server state. For edits include the selected object's identity, revision and record key. Never accept free-form patches, arbitrary resolver addresses or API paths. Return 403 for denied actions, 409 for conflicts, 422 for invalid intent and a recoverable unavailable response for missing prerequisites. Make previews and lookups side-effect free. Defer MCP writes until the same approval and scope checks are available.

For pod lookups verify that the dedicated zone answers authoritatively with its expected SOA before requesting any record name. If it is absent, report that setup is pending. Query absolute names through the configured cluster resolver using bounded DNS requests and never follow aliases outside the enrolled suffix automatically. Label the vantage point. In local mode report unavailable if the cluster resolver is unreachable. Never send pod-only names to a public resolver. External checks require explicitly configured, trusted resolver destinations for the matching audience. No arbitrary recursive probing. Bound requests to three seconds per resolver with cancellation, rate limits, response size limits and TCP fallback for truncated replies. Distinguish NXDOMAIN, no data, timeout, denied, server failure and a matching answer. A single successful query is a sample. It does not establish propagation to every replica or internet reachability.

## Delivery and acceptance

One owner implements these stages sequentially. Use deterministic fixtures, a disposable K3s cluster and an isolated ExternalDNS test provider. Keep publication and live deployment separate from local implementation.

| Stage | Work and exit checks |
| --- | --- |
| Discovery and contract | Add OpenAPI fixtures and negative tests first. With either integration absent, the other still works. Verify missing CRD, unreadable scope, unsupported versions and inactive CRD source. Inventory fetches only on demand, pages at 100, bounds concurrent reads to four and cancels on navigation. Report partial results. No background watch or list traffic when disabled. |
| Pod records | Test syntax, TTLs, serial increments, stale concurrent edits, unrelated keys, ownership drift and denied direct writes. On stock K3s resolve new A, AAAA and CNAME records from a pod, change and remove them, and confirm serial and answer updates. Check negative answers, normal Service discovery, existing conditional forwarding, reload failure and rollback. Confirm no new LAN listener or public record. |
| ExternalDNS | Run an isolated controller with CRD source and scoped ownership. Verify create, update, source removal and retained provider data under upsert-only. Exercise overlapping selectors, disabled public writes, spoofed ownership, foreign resources, IAM failures and missing status grants. Prove no mutation reaches a second destination. |
| UI and handoff | Desktop and phone tests cover search, sorting, breadcrumbs, keyboard, long names, forbidden states, direct review, conflict recovery and Git handoff. Merge a generated fragment into a fixture with an unrelated forwarding key, reconcile and verify both the new answer and unchanged forwarding. Test a stale source and an unknown source location. Assert no live mutation in Git mode. Check for credential disclosure. |
| Packaging | Helm lint and render permissions off and on. Verify named grants, no Secret access added, no new default controller and no automatic exposure. Run repository development checks and native release gates before publication. Compare binary size and idle RSS against baseline under the existing 256 MiB test limit. Document observed costs, skipped checks and recovery. |

Follow-on work can cover richer provider setup, unmanaged inventory, additional types, migration of existing records and marketplace installation. Each needs its own capability checks. No migration or live DNS changes are part of this design review.
