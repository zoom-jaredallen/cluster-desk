# Stateless VM pools

Open **Virtual machines → VM pools** and choose a namespace. The drawer loads the KubeVirt `pool.kubevirt.io/v1beta1` API on demand. It shows desired, observed and ready counts, member names and controller conditions. It refreshes every ten seconds while visible outside creation and confirmation. A cluster that lacks this API can still manage individual VMs. A permission error means the inventory could not be read.

## Create guests

1. Select **New pool**. Choose a unique name up to 50 characters and a bootable KubeVirt container disk. Include the registry, repository and tag or SHA-256 digest. Prefer an immutable digest. Ensure the nodes can pull it and that the guest image boots on the selected architecture.
2. Choose ARM64 or AMD64, 1–8 virtual CPUs, 128–16384 MiB per guest and 0–16 replicas. Zero lets you inspect the pool before starting a guest.
3. Leave placement automatic to use matching hosts, or select one node and review every required NoSchedule toleration. Pinning concentrates all replicas on that node and limits migration. The application checks node identity and taints on creation. Review later node replacements separately.
4. Review and submit. KubeVirt maintains the replica count using the Always run strategy. Each guest has a private temporary VirtIO boot disk and uses pod networking with masquerade. Scaling down, restarting or replacing a guest can discard local changes. Keep durable data elsewhere.
5. Check the member names under **Virtual machines**. Verify guest readiness in the console. A created pool can still fail to launch guests because of capacity, admission policy, architecture or registry access.

## When a ready guest has no login prompt

A ready launcher can precede guest initialization. On Kubelab the plain CirrOS
image retried data source discovery 20 times before presenting a serial login.
This took roughly 16 minutes. Inspect the serial console before replacing a
member. Use an image prepared for the pool environment and configure a TCP or
HTTP readiness probe for the service you need. A connected VNC session can
also show an inactive display on a serial-only boot.

## Diagnose placement and a stalled scale

Open a pool and select **Inspect placement**. This takes a fresh observation for the selected pool UID. The report shows per-member readiness, the assigned host and launch signals from the pool controller, the guest's instance and its launcher Pods. Open a guest by name to inspect its events and console. Refresh placement after a change to see what the controllers reconciled.

- If the desired count exceeds the current count, check pool reconciliation, admission and namespace quota. A paused pool waits for reconciliation to resume.
- If an instance is pending or a launcher is unschedulable, check **Node headroom**. The report checks host architecture, KubeVirt and CPU Manager labels, readiness, cordons, required node selector and affinity, taints and tolerations. It shows the observed distribution of members on each host.
- If a launcher cannot pull an image, verify the image tag or digest, registry access and host connectivity. A running guest can still be missing readiness. Check its application listener and configured probe.
- Expand **Pool template and limits of the estimate** for the request baseline. Headroom subtracts the scheduler requests of bound, nonterminal Pods from node allocatable capacity. An excluded host has an observed blocker. A host with no observed blocker can still fail admission, placement, device allocation or launch. KubeVirt computes defaults and overhead for the final launcher Pod. Dedicated CPU additionally requires free pinned cores and compatible topology, which allocatable CPU cannot establish. [KubeVirt resource requests](https://kubevirt.io/user-guide/compute/resources_requests_and_limits/) and [dedicated CPU](https://kubevirt.io/user-guide/compute/dedicated_cpu_resources/).
- If inventory is denied, unavailable or partial, use the remaining evidence and treat headroom as unknown. The report does not change the pool, move existing members or gate scaling.

## Change or remove a pool

- **Review scale** changes the desired count. Save work first. KubeVirt chooses which guests disappear when shrinking.
- **Review pause** suspends pool reconciliation. Running guests continue. **Review resume** can create or remove members as the controller converges.
- To remove a pool, scale to zero, wait until membership and observed counts clear, then select **Review deletion**. Deletion uses orphan propagation. Review any retained controller records separately.

Each change requires the exact pool name. A stale pool UID or resource version requires fresh review. The application lists other pools for inspection and limits writes to standalone pools bearing its management label and supported selector and template. It rejects duplicate managed selectors, conflicting member ownership and unsupported persistent templates. Before scaling or resuming an occupied pool it also checks for live attachments and member-owned claims and DataVolumes, including detached disks.

These checks are observations across multiple API objects. Other controllers can change ownership, volumes or membership during a review. Labels indicate management intent and do not prove authorship. Coordinate with GitOps, autoscalers and other administrators. Avoid attaching durable disks or changing individual replicas outside their controller. Use standalone VMs for persistent guests.

## Access and API

In managed ingress mode only an administrator in a selected writable namespace can mutate pools or cancel migrations. The server also requires writes enabled. Kubernetes RBAC and admission still apply.

| Operation | Kubernetes access |
| --- | --- |
| Inspect pools | List virtualmachinepools in pool.kubevirt.io and virtualmachines in kubevirt.io within the namespace |
| Inspect placement | Get the selected virtualmachinepool and list virtualmachines, virtualmachineinstances and Pods in its namespace. List nodes for host evidence. |
| Calculate node headroom | List Pods across namespaces to account for all bound requests. Managed ingress also requires the all-namespace administrator setting and role for this particular read. Without it, headroom stays unknown. |
| Manage pools | Also create, patch and delete virtualmachinepools |
| Scale or resume occupied pools | Also list virtualmachineinstances, persistentvolumeclaims and CDI datavolumes |
| Optional reviewed placement | Get the chosen node and enable the application disks module |
| Monitor or cancel migration | Existing runtime reads plus get and delete on kubevirt.io virtualmachineinstancemigrations for cancellation |

The placement report runs on demand through existing Kubernetes permissions. It needs no Secret reads or write grants. A namespace-scoped Pod list is sufficient for member launch signals. Cluster-wide Pod list access is optional and should be bound only for actors who may inspect aggregate capacity. Bind these permissions only where required. Permission to create pools can start multiple guests. Deleting migration resources can interrupt transfers. The chart grants neither permission automatically.

Under `/api/v1/namespaces/{ns}`, use GET or POST on `/pools` and PATCH or DELETE on `/pools/{name}`. GET on `/pools/{name}/placement?uid={uid}` reads placement for the selected pool identity. A replaced or deleting pool requires a fresh selection. PATCH accepts either a replica count or a reconciliation pause flag. See [OpenAPI](../api/openapi.json) for the reviewed identities, change headers and optional placement object.

## Repeat a disposable check

Use an empty test namespace. Start at zero replicas, pause and resume reconciliation, then scale to one with a known matching container disk. Inspect placement before and after scaling. Check the owner UID, architecture, actual host, ready count and observed request headroom. Verify the console, then scale to zero. Confirm that the test VM and instance are gone before deleting the empty pool. Check for retained dependents by original owner identity. Repeat on the other architecture with appropriate placement. Do not change shared node taints or production pools to run this check.

## Serve traffic from a pool

Choose optional TCP or HTTP guest readiness when creating a pool. Configure the port, timing and HTTP path as appropriate. Make the listener reachable from the probe. A failed probe removes the launcher from normal ready endpoints across its Services. It does not restart the guest. Without a guest probe, a ready launcher may still host an unavailable application. Existing probes are shown for inspection.

After a replica starts, use [Load balancers](networks.md#load-balancers) to publish a stable Service. Scaling to zero keeps the route. Withdraw or retarget dependent Services before deleting the pool. Deletion checks now also require Service list access.
