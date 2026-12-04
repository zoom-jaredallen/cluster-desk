# VM load balancing implementation plan

**Delivery** · Cluster Desk 1.5 RC10. LB1–LB4 are implemented. See [qualification and remaining limits](../../candidate-qualification.md) for LB5. The sections below retain the original acceptance criteria and estimates. The release record takes precedence where lab evidence changed the design.

**Goal** · Publish one stable address for a VM pool, see which replicas can receive traffic and change or withdraw the Service without editing YAML.

**Architecture** · Use core Kubernetes Services for transport and discovery.k8s.io/v1 EndpointSlices for observed backends. Reuse the existing request-scoped Go clients, KubeVirt SDK, React tables and reviewed write flow. Kubernetes and the installed load balancer handle traffic. Cluster Desk adds no proxy, CRD, node agent, database or continuously running controller.

**Implementation workflow** · Use the executing-plans skill task by task. Within each milestone, write the named regression tests first, confirm the expected failure, implement, rerun and commit the passing change. Keep the existing VM API functional throughout.

## Delivery record

| Milestone | Result |
| --- | --- |
| LB1 | Shipped directory, workspace, paged inventory and EndpointSlice inspection. Chromium exercised 500 Services and mobile navigation. |
| LB2 | Shipped reviewed VM and pool publication. Live replicas confirmed label propagation. The original single-port VM API remains compatible. |
| LB3 | Shipped edits, withdrawal, portable export for supported managed routes and ownership checks. Kubelab needed Service patch in its cluster management role. Detected kube-vip allocations require replacement for downgrade. |
| LB4 | Shipped optional TCP and HTTP readiness for new pools and backend diagnostics. Guest HTTP failure and recovery were exercised on both architectures. |
| LB5 | Released and deployed to Kubelab. Multi-replica ARM64, migration under traffic, stock ServiceLB with guests and controlled performance measurements remain open. Rollback is documented and was not exercised against live workloads. |

See [release digests](../../validation.md) and [operator instructions](../../networks.md#load-balancers).

## Product decision and current evidence

[KubeVirt Manager's feature list](https://kubevirt-manager.io/features.html) describes exposing VM pools through three Service types. Its [load balancer component at the reviewed revision](https://github.com/kubevirt-manager/kubevirt-manager/blob/db3a85bcdf0c5c47920fc0f122d4f66045cfa131/src/app/components/load-balancers/load-balancers.component.ts) includes multiple port mappings, metadata, inspection, type changes and deletion.

| Capability | Cluster Desk RC9 | Proposed delivery |
| --- | --- | --- |
| Publish one VM | [Service access](../../networks.md) supports ClusterIP, NodePort and LoadBalancer with one TCP or UDP mapping. Running VM access follows the instance. Persistent publication starts from a stopped standalone VM. | Retain these lifetimes and link both views to the same Service. |
| Balance replicas | [VM pools](../../vm-pools.md) already place a random pool identity on both templates. | Select a same-namespace pool once. Let Kubernetes track scaling and replacement. |
| Discover Services | The VM drawer lists its own supported Services. | Add a cluster-wide, namespace-filtered directory, including externally managed Services as read-only. |
| Operate a Service | Publish and withdraw from a VM. | Review named ports, type changes and deletion. Show endpoint details and ownership. |
| Health | Kubernetes readiness is available for individual VM routes. | Distinguish address allocation, endpoint readiness and guest application readiness. |
| Advanced metadata | Limited to application-generated fields. | Support non-reserved labels and an allowlist of annotations. Defer arbitrary selectors, tenant clusters and unrestricted provider configuration. |

**Kubelab observation, 4 December 2026** · Read-only inspection found 18 LoadBalancer Services with kube-vip allocation and host annotations, a kube-vip DaemonSet and cloud provider, and no VM pools. All three existing guests use only the lab-lan Multus bridge. Keep these VMs and their addresses unchanged. A new disposable pool with a primary masquerade interface is required for the first end-to-end test.

## Global constraints

- Use the portable [Service API](https://kubernetes.io/docs/concepts/services-networking/service/) on stock K3s and Kubelab. Default to ClusterIP. NodePort publishes a node port. LoadBalancer requests external publication from the installed controller. Show every assigned address or hostname. Never promise a dedicated VIP.
- Stock [K3s ServiceLB](https://docs.k3s.io/networking/networking-services#service-load-balancer) uses eligible nodes and available host ports. Traefik may already occupy 80 and 443. [Kube-vip](https://kube-vip.io/docs/usage/kubernetes-services/) can supply a LAN address in Kubelab. Request automatic assignment first. Never enable competing controllers or allocate from an assumed free address. A provider-specific reserved address picker can follow separately.
- The supported VM path follows [KubeVirt Service objects](https://kubevirt.io/user-guide/network/service_objects/). New pool targets require an explicit primary pod masquerade interface. Preserve existing single-VM eligibility checks for implicit, masquerade and supported pod bridge interfaces. Display security group eligibility separately. A secondary LAN address needs a separate routing and health design. No automatic NIC changes, selectorless external backends or manually written EndpointSlices.
- Keep security groups independent. Publication creates no NetworkPolicy allowance. Show the guest target port and explain source translation, guest firewalls and other policies. Pool membership alone grants no security group coverage. Never imply that RC9 per-VM assignments automatically follow future replicas.
- Balance independent connections or UDP flows. Persistent connections can remain on one replica. Even request counts, connection migration, TLS termination and HTTP routing are outside the Layer 4 guarantee. Use the existing Traefik installation for a later HTTP host/path and certificate workflow.
- Keep namespace permissions, read-only mode, operation audit and server-side validation authoritative. Support ordinary Kubernetes clients without Kubernetes administrator credentials embedded in the UI.

### What this means for existing LAN guests

For a new replicated application, create a pool with the primary pod network and publish its Service. For an existing standalone guest that must keep its LAN address, a separately reviewed primary pod NIC could provide a second application path. Check guest routing, listener bindings and restart requirements before considering that change. A single backend provides a stable endpoint with no replica redundancy.

Kubernetes also supports [Services without selectors](https://kubernetes.io/docs/concepts/services-networking/service/#services-without-selectors) backed by explicit EndpointSlices. This could preserve LAN-only addressing if every forwarding node can reach the guest addresses. Someone must maintain endpoint membership, port mappings and failure withdrawal. Defer this option until there is a clear owner and a tested health model. It would provide no additional security group coverage.

## Operator experience

Add **Networking → Load balancers** beside the network views. The directory opens with published VM and pool Services and offers **All Services** for inspection. Include type, namespace, target, addresses, ports, ready endpoints, ownership and status. Search names, addresses and ports. Sort, filter and paginate. Collapse long port lists to a count with a details link. Kubelab already contains a Service with hundreds of ports.

Open a dedicated workspace with breadcrumbs such as **Networking / Load balancers / web** and a persistent namespace indicator. Provide **Overview**, **Ports**, **Backends** and **Events** tabs. Preserve filters on return. The same page opens from a VM or pool. Use drawers for focused edits and a full review before changing external exposure.

Example creation path

1. Choose namespace and target. For a pool, show desired replicas, currently matched launchers, architectures and any unexpected matches. Disable LAN-only targets with a reason.
2. Choose **Internal**, **Node port** or **External address**. Default to automatic port and address allocation where applicable. Explain reachability before submission.
3. Add named mappings, for example TCP 8080 to guest 80 and TCP 8443 to guest 443. Show TLS as an application responsibility. Allow TCP and UDP. Validate duplicate names, duplicate protocol/port pairs, valid numeric ranges and KubeVirt interface port restrictions. Each Service port is discrete.
4. Review the generated selector, affected replicas, ownership lifetime, exposure change and dry-run result. Confirm. Return to the details page as addresses and backends appear.
5. Show separate observations such as **Address pending**, **2 of 3 endpoints ready**, **Application readiness unknown**, **Scaled to zero** or **Inventory unavailable**. Offer copyable addresses and links to the owning VM or pool.

## Review focus

| Failure mode | Required behaviour | Test owner |
| --- | --- | --- |
| An identically named pool or Service is recreated during review | Reject stale UIDs and require fresh review | LB2, LB3 |
| A foreign pod matches the pool label | Block publication, identify the conflicting object and report subsequent drift | LB2 |
| EndpointSlice reads are forbidden or a migration produces duplicates | Show unknown on denied reads and count distinct usable targets across slices | LB1 |
| A provider leaves allocation pending or assigns several addresses | Preserve the Service and show actual status, events and retry guidance | LB1, LB5 |
| A type change, pool deletion or rollback could release an address or leave exposure behind | Explain consequences, require explicit review and verify cleanup | LB3, LB5 |

## LB1 · Inventory and backend visibility

- Add failing tests in `internal/app/load_balancers_test.go` for paginated lists, duplicate slices, replaced Service owners, missing permissions, multiple addresses, named ports, headless and selectorless Services, and namespace isolation.
- Extend `internal/kube/clients.go` and its tests with lazy typed discovery/v1 access. Use the existing CoreV1 client. In new `internal/app/load_balancers.go`, join Services, [EndpointSlices](https://kubernetes.io/docs/concepts/services-networking/endpoint-slices/), pod target references and KubeVirt ownership by namespace and UID. Do not trust name matches alone. Expose ready, serving, terminating and unknown conditions per port. Distinguish replicas from endpoints during migration.
- Add read routes in `internal/app/app.go` and schemas in `api/openapi.json`. Propose `GET /api/v1/load-balancers` with namespace, cursor and limit, and `GET /api/v1/namespaces/{ns}/load-balancers/{name}`. Return summary rows and a detail record with typed ports, addresses, backend identities, conditions, permitted actions and explanations. Regenerate Go and TypeScript clients via `python3 api/generate.py`.
- Use bounded pages and namespace batches. Fetch Pod and Event detail on demand. Avoid one API request per Service in the directory. Refresh only the visible view, pause while hidden and discard stale responses after namespace changes. Keep independent read failures visible.
- Wire `web/src/main.tsx`, new `web/src/load-balancers.tsx` and the shared `resource-table.tsx`. Add desktop and mobile cases to `web/tests/browser.test.mjs` covering navigation, filters, 500 Services, hundreds of ports and incomplete status.
- Run `go test ./internal/kube ./internal/app`, `make contracts` and `cd web && npm run test:browser`. Commit the read-only directory.

## LB2 · Publish a pool or standalone VM

- Add failing tests for zero replicas, stale pool identity, selector collisions, unexpected owner chains, cross-namespace targets, LAN-only guests, port restrictions and supported standalone lifetimes.
- Extract the common Service builder and ownership checks from `internal/app/services.go`. Keep the original VM endpoints and payloads compatible. Ensure the legacy drawer cannot edit or withdraw a multi-port object on a partial view. Link those objects to the workspace.
- In new `internal/app/pool_services.go`, derive a nonempty equality selector from the managed pool's existing `clusterdesk.local/pool-id` in `internal/app/pools.go`. Verify pool selector, VM and VMI templates, live launcher labels and owners. Prove label propagation on a real replica before qualifying this path. Permit a previously validated pool to scale to zero. Treat an unproven empty pool as pending and require a replica before first publication. Keep arbitrary and external selectors read-only initially.
- Bind new Services to the target UID with an owner reference and application metadata. Verify target ownership on every mutation. Labels alone do not authenticate backends. Require trusted namespace writers and document label reservation. Report unexpected matches after creation because Kubernetes may route to them immediately.
- Add `POST /api/v1/namespaces/{ns}/load-balancers` with target kind, name, UID, version, Service name, type and named port mappings. Derive selectors server-side. Use server dry run and a short-lived review bound to caller, target revision and exact proposed fields. Recheck at confirmation. Return conflict on drift. Report partial VM label changes and avoid duplicates on retries.
- Connect `web/src/pools.tsx`, `service-access.tsx` and the workspace creation drawer. Explain the lifetime and show every address and mapped port. Add browser coverage for external exposure review and pending allocation.
- Run the LB1 checks plus existing Service and pool regressions. Commit publication support.

## LB3 · Reviewed changes and ownership

- Test session affinity, supported type transitions, node port allocation and release, preservation of provider fields, stale updates, external ownership and deletion preconditions.
- Add PATCH and DELETE on the detail route. Allow reviewed type and port changes, optional ClientIP affinity and supported external traffic policy. Default externalTrafficPolicy to Cluster where applicable and sessionAffinity to None. Explain Local behaviour on nodes without local endpoints. Keep target changes out of the first editor. Offer a replacement Service for incompatible immutable fields.
- Patch only reviewed fields with UID and resourceVersion checks. Preserve cluster IPs, families, provider annotations and valid allocated ports. Let Kubernetes allocate new ports. Show which addresses and node ports might be released. Never silently delete and recreate. Require typed confirmation for withdrawal and monitor finalization. Do not remove provider finalizers.
- Keep Flux, Helm, foreign and unsupported Services read-only. Offer manifest export for GitOps with status, transient fields and allocated values omitted unless intentionally configured. Do not grant arbitrary annotation writes. Review pool deletion and orphan propagation against dependent Services in `pools.go`. Require explicit withdrawal of managed pool Services before pool deletion. Surface any foreign routes that may still select orphaned replicas. Avoid accidental exposure of orphaned replicas.
- Update `internal/app/managed.go`, permission tests and `examples/managed/guest-role.yaml`. Reuse namespace-scoped read permissions for Services, EndpointSlices, pods, VMs, VMIs and pools. Event reads are optional. Require authorized write mode and administrator rights for the new managed mutations. Limit Service verbs to get/list/create/patch/delete as needed. Preserve existing VM permissions explicitly. Never grant writes to EndpointSlices or provider configuration. Kubelab already has broader Service grants through its platform role. Check effective access before proposing any Flux RBAC changes.
- Add audit records, API tests for direct requests and browser tests for edit, deletion, stale review and viewer mode. Run LB1 checks and commit.

## LB4 · Guest readiness and diagnostics

- Test a running guest whose application is unavailable, a missing readiness probe, terminating targets and denied event reads. Display endpoint readiness independently of external reachability.
- Add optional native [KubeVirt TCP or HTTP readiness probes](https://kubevirt.io/user-guide/user_workloads/liveness_and_readiness_probes/) to new pool templates in `pools.go`, the pool form and API. Validate timing, path and numeric port. Show existing probes read-only initially. Explain that one readiness result affects all Services selecting that launcher. Avoid automatic liveness restarts or changes to existing VM templates.
- Add actionable states for selector mismatch, no running replicas, guest unready, address pending, node port conflict and missing policy evidence. Show recent object-specific events where authorized. Avoid automatic network changes. Keep the application usable without a metrics stack.
- Run pool, API and UI tests. Commit diagnostics. Defer health-triggered automation and traffic graphs until separately scoped.

## LB5 · Qualification, release and rollback

- Add `scripts/e2e/load_balancers.py` and fixture tests. Use a disposable namespace with ownership checks, a small multi-architecture guest responder returning its instance identity, and independently verified client reachability. Record versions, resource requests, convergence times and cleanup evidence.
- Test ClusterIP from a client pod and NodePort from an authorized lab client. Test LoadBalancer separately on stock K3s ServiceLB and Kubelab kube-vip. Use a free test port and verify address availability before external publication. Do not reconfigure either controller. Record blocked cases honestly.
- Run a two-replica pool on each architecture in turn, subject to dedicated ARM CPU capacity. Exercise cross-node clients in both directions. Keep each pool single-architecture. Record missing placements. Use fresh connections with affinity disabled, bounded retries and at least one response from each ready replica. Avoid a strict 50/50 assertion. Check TCP and UDP separately and report any mixed-protocol provider limitation.
- Scale 2 → 3 → 1 → 0 → 2 and replace a replica. Confirm stable Service UID and expected backend convergence. Fail a disposable guest readiness check, observe withdrawal from new connections, restore the application and observe recovery. Exercise guest restart, allowed and restricted NetworkPolicy cases, external address pending, type changes, stale review and withdrawal. Verify the original lab VMs and unrelated Services are unchanged.
- Remove test Services first. Confirm address release, endpoint cleanup and removal of disposable workloads. Compare idle CPU, memory and API calls with RC9 using the same workload. Record any untested combinations in `docs/candidate-qualification.md` and usage in `docs/networks.md`.
- Run `make test`, `make verify-release`, browser tests, Python fixture tests and native ARM64/AMD64 CI. Publish a verified candidate only after the supported paths pass. Pin chart commit and image digest through Kubelab Flux. Check Helm readiness, ingress authentication, logs and retained activity storage.
- Roll back by withdrawing newly exposed Services or transferring management explicitly before reverting the Flux pins. An app downgrade alone leaves Kubernetes Services routing traffic. Verify external address release separately.

## Delivery estimate

One engineer familiar with this codebase, with lab capacity available. These are planning ranges, excluding infrastructure changes.

| Milestone | Engineer days |
| --- | ---: |
| LB1 inventory and workspace | 2–3 |
| LB2 publication and pool selection | 2–3 |
| LB3 changes, permissions and cleanup | 2–3 |
| LB4 readiness and diagnostics | 1–2 |
| LB5 mixed-architecture qualification and release | 2–4 |
| **Total** | **9–15** |

The first useful demonstration is LB1–LB2 in a disposable namespace. Include a tested withdrawal path for the demo fixture and keep general write access gated until LB3. A later release can reuse the same Service workspace for Deployments, StatefulSets, approved external pools and Traefik HTTP routing. Direct balancing of guest-managed LAN IPs would require a separate endpoint ownership and health model.
