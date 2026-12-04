# Secondary network providers for KubeVirt

> **Historical experiment.** Cluster Desk now limits [security groups](security-groups.md) to the standard K3s pod network. The secondary provider experiments and integration proposals below are outside the product scope. To reproduce the historical fixtures, use [the trial revision](https://github.com/zoom-jaredallen/cluster-desk/tree/d35b3e2).

Reviewed 4 December 2026. This comparison uses upstream documentation. See the [RC7 and RC8 results](multus-qualification.md) and the subsequent [Kube-OVN trial](kube-ovn-qualification.md) for measured behaviour.

## Decision

Keep the existing guest LAN attachments unchanged and marked unsupported. None of the reviewed alternatives documents all of Kubelab's requirements on the existing Linux bridge. Keeping the same physical subnet is possible with several designs, but replacing the virtual switch or the network attachment is an infrastructure migration.

For a separate Open vSwitch (OVS) attachment, **Kube-OVN in secondary mode** is the leading candidate. It passed the single-node AMD64 guest trial while preserving Flannel. If reusing the existing MultiNetworkPolicy API takes priority, evaluate **OVN-Kubernetes localnet** in a separate cluster. These are distinct projects. OVN-Kubernetes remains untested here.

## Existing provider

The review found no documented switch for bridged KubeVirt guest enforcement in the [upstream configuration guide](https://github.com/k8snetworkplumbingwg/multi-networkpolicy-iptables/blob/cbf2b11730b9fb0477d8d578129609df0c51f06b/docs/configurations.md) or [command options](https://github.com/k8snetworkplumbingwg/multi-networkpolicy-iptables/blob/cbf2b11730b9fb0477d8d578129609df0c51f06b/pkg/server/options.go). RC8 already included bridge in the selected CNI plugins. The [project describes pod networking](https://github.com/k8snetworkplumbingwg/multi-networkpolicy-iptables/tree/cbf2b11730b9fb0477d8d578129609df0c51f06b). [KubeVirt bridge binding](https://kubevirt.io/user-guide/network/interfaces_and_networks/) introduces a guest with a distinct interface lifecycle. RC8 established the observed result only. The exact cause and feasibility of an upstream change remain open. See the [draft maintainer question](multus-upstream-question.md).

The [upstream deployment](https://github.com/k8snetworkplumbingwg/multi-networkpolicy-iptables/blob/cbf2b11730b9fb0477d8d578129609df0c51f06b/deploy.yml) selects AMD64. The inspected snapshot image was AMD64. Our ARM64 pod tests used a local build. Mixed-node distribution needs its own verified images and scheduling coverage.

### If the Linux bridge must stay

First seek confirmation from upstream about the supported guest binding and address model. If maintainers welcome the work, propose a separate opt-in guest capability with the following acceptance criteria.

* Identify the guest interface throughout startup, migration overlap, restart and removal. Report unknown coverage when the identity is ambiguous.
* Specify which peer rules are possible for guest-only static addresses and external DHCP. Surface unsupported selectors before rollout.
* Cover independent inbound and outbound policies, multiple memberships and restoration. Preserve pod behavior and existing primary policies.
* Publish native node images for both architectures. Include a repeatable guest integration job and report measured cost per node.
* Require successful end-to-end results on each supported topology before advertising protection. An upstream answer or merged patch alone is insufficient.

Cluster Desk can retain its existing group model, history and scheduled evidence for that path. A provider with a different API needs a separate translation layer and explicit capability checks.

## Alternatives

| Candidate | Documented capabilities | Consequence for Cluster Desk |
| --- | --- | --- |
| Existing Multus bridge and iptables provider | [RC7](multus-qualification.md) passed for two ARM64 pods. RC8 failed for two AMD64 bridged KubeVirt guests in both directions, including a repeat egress check after restart. | Retain the pod result within its tested scope. A matching launcher and accepted policy cannot establish guest isolation. |
| [Kube-OVN 1.17 secondary mode](https://kubeovn.github.io/docs/v1.17.x/en/start/non-primary-mode/) | Can coexist with a primary CNI such as Flannel. [Underlay networking](https://kubeovn.github.io/docs/v1.17.x/en/start/underlay/) connects a physical NIC through OVS. The [project](https://github.com/kubeovn/kube-ovn) lists AMD64 and ARM64. | Requires a Kube-OVN attachment. Its native [SecurityGroup API](https://kubeovn.github.io/docs/v1.17.x/en/vpc/security-group/) would need an adapter. The isolated trial demonstrated secondary membership and independent ingress and egress for the example rules. |
| [OVN-Kubernetes 1.4 localnet](https://ovn-kubernetes.io/1.4/features/multiple-networks/multi-homing/) | Connects an OVN network to a physical LAN. Supports [MultiNetworkPolicy](https://ovn-kubernetes.io/1.4/features/multiple-networks/multi-network-policies/) and provider-managed persistent addresses. | Closest policy API fit. Requires OVN networking, bridge mapping and new attachments. Establish primary CNI compatibility, mixed-architecture image availability and attachment discovery before considering deployment. |
| [Antrea 2.7 secondary networks](https://antrea.io/docs/v2.7.0/docs/secondary-network/) | Documents alpha VLAN and SR-IOV networking. [Antrea installation](https://antrea.io/docs/main/docs/getting-started/) covers mixed ARM64 and AMD64 nodes. | Lower priority. The cited secondary networking guide does not establish policy enforcement or migration for the existing bridged KubeVirt guests. |

## Address ownership and mobility

* **Guest-only static addresses.** A guest can configure its own IP without registering it with the network provider. Neither OVN option has demonstrated identity-based policy for that arrangement here. Preserving the numeric address through an IP reservation still changes who manages it.
* **External DHCP.** OVN-Kubernetes 1.4 [localnet DHCP](https://ovn-kubernetes.io/1.4/features/user-defined-networks/dhcp-ipam-localnet/) documents initial address discovery for KubeVirt and integration with MultiNetworkPolicy. This mode supports IPv4 and cold migration. It explicitly excludes live migration. Do not generalise this restriction to every localnet mode.
* **Provider-managed addresses.** Kube-OVN documents [fixed VM addresses](https://kubeovn.github.io/docs/v1.17.x/en/kubevirt/static-ip/) and [live migration](https://kubeovn.github.io/docs/v1.17.x/en/kubevirt/live-migration/). Verify that these work together with secondary underlay security groups. OVN-Kubernetes documents persistent IP claims for configured subnet pools. Neither project's general migration documentation qualifies this particular combination.

## Image and API checks

On 4 December, the [Kube-OVN v1.17.2 release](https://github.com/kubeovn/kube-ovn/releases/tag/v1.17.2) used the following [published image](https://hub.docker.com/r/kubeovn/kube-ovn/tags). Registry inspection confirmed both platform manifests. The follow-up trial covers the four core components. Ancillary image checks are outstanding.

| Image | SHA-256 |
| --- | --- |
| `docker.io/kubeovn/kube-ovn:v1.17.2` index | `e690982cc5a114f001beb0fd97db40bb647ae632fcba2574bde6ba8ed4ef975c` |
| Linux AMD64 | `c6243ef3c9c8e4235620ec4697071594ae468531aff25eba947a7da9308248b7` |
| Linux ARM64 | `707f1db66232ca3c3acb07e1d02357e8c08ef0533463e6a3b61b49ac7c23952f` |

Kube-OVN's [pod controller](https://github.com/kubeovn/kube-ovn/blob/v1.17.2/pkg/controller/pod.go#L981) looks up security group membership by network provider. The follow-up trial demonstrated membership after cold restart. Live migration remains open. Require explicit handling of unmatched traffic, multiple groups, peer identity and policy ownership.

OVN-Kubernetes [limits peers on attachments without a subnet](https://ovn-kubernetes.io/1.4/features/multiple-networks/multi-network-policies/) to IP blocks in the documented traditional configuration. Cluster Desk uses selectors for group references. Reject unsupported group references during review. Never silently broaden them or convert dynamic memberships into stale addresses. Evaluate DHCP-aware networks separately.

## Read-only lab readiness

Run from the repository root with read access to nodes, selected namespace VM instances and their referenced network attachments. Repeat the namespace option as needed.

```sh
python3 scripts/e2e/secondary_readiness.py --kubeconfig /path/to/lab.yaml --namespace example
```

The report includes instance and attachment names. Keep raw results local. It omits addresses and raw plugin configuration. It reads existing instances only. A missing permission or failed API read stops the report. No traffic is generated between guests. Every row remains unverified. Node counts are an upper bound before CPU model, resources, placement, taints, network and storage constraints.

The 4 December Kubelab check found three AMD64 guests on separate namespace-local Linux bridge definitions. None declared CNI address allocation. That observation alone cannot distinguish guest DHCP from static configuration. All three reported `LiveMigratable=False` with `DisksNotLiveMigratable`. There was one ready, uncordoned AMD64 KVM node and six ARM64 KVM nodes. An AMD64 live migration trial needs a second compatible AMD64 destination and a [migration-capable disposable disk](https://kubevirt.io/user-guide/compute/live_migration/). ARM64 nodes can host an independent same-architecture trial subject to placement and storage checks.

## MultiNetworkPolicy iptables controller footprint on ARM64

An isolated single-node K3s v1.34.13 cluster ran in an ARM64 Linux VM on Apple silicon with two virtual CPUs. It used Multus v4.3.2, the RC7 bridge configuration and a locally compiled controller from the upstream revision above. Values below are per controller container. Each cell gives the median and observed range across five distinct Kubernetes Metrics API timestamps.

| Phase | CPU in millicores | Working set in MiB |
| --- | ---: | ---: |
| idle | 1.12 (0.22–8.59) | 8.94 (8.88–8.96) |
| paired | 5.45 (0.29–13.23) | 11.41 (11.34–11.57) |
| changes | 15.22 (14.78–19.41) | 12.16 (11.95–12.21) |

The idle phase had no application fixtures. The paired phase had two sleeping pods on the bridge and two peer policies. The changes phase alternated the two policy port settings every five seconds plus API time. The fixtures sent no application traffic. This measures controller reconciliation only. It excludes Multus, kernel, K3s, virtualization and traffic costs. These short samples cannot establish peak usage, production sizing or Raspberry Pi performance.

The upstream deployment requests 100m CPU and 80 MiB per node. Across seven nodes that would reserve 700m and 560 MiB before other services. Retain headroom until larger workload and startup tests are available.

<details>
<summary>Metrics samples and reproduction</summary>

Read the controller container from the Kubernetes Metrics API in its namespace. Record the timestamp, window, CPU and memory. Discard duplicate timestamps. Convert nanocores to millicores by dividing by 1,000,000 and KiB to MiB by dividing by 1,024. Collect each phase separately. Record restarts and discard a series spanning a pod replacement.

```text
phase timestamp window CPU memory
idle 2026-12-04T09:05:19Z 13.724114048s 8593560n 9096Ki
idle 2026-12-04T09:05:33Z 14.555s 314943n 9092Ki
idle 2026-12-04T09:05:48Z 14.689s 1122949n 9156Ki
idle 2026-12-04T09:06:03Z 15.532s 220126n 9156Ki
idle 2026-12-04T09:06:15Z 11.676s 1210774n 9180Ki
paired 2026-12-04T09:07:51Z 17.805s 318281n 11608Ki
paired 2026-12-04T09:08:18Z 26.766s 7599977n 11688Ki
paired 2026-12-04T09:08:35Z 17.06s 293786n 11684Ki
paired 2026-12-04T09:08:55Z 19.781s 5450482n 11740Ki
paired 2026-12-04T09:09:08Z 13.103s 13226055n 11852Ki
changes 2026-12-04T09:09:53Z 10.11s 17503165n 12236Ki
changes 2026-12-04T09:10:12Z 19.084s 15224324n 12236Ki
changes 2026-12-04T09:10:31Z 19.078s 19409843n 12456Ki
changes 2026-12-04T09:10:48Z 17.019s 14827956n 12496Ki
changes 2026-12-04T09:10:59Z 11.3s 14781769n 12500Ki
```

</details>

## What would justify a rollout

Use a separate cluster and isolated physical test segment. Keep the current LAN, primary CNI and guests outside the experiment.

1. Pin the exact controller, node, CNI and helper images. Confirm every required node image runs natively on each selected architecture. Record host kernel, OVS, K3s, KubeVirt and provider versions.
2. Test the actual address ownership model with disposable guests. Use the [paired application fixture](../scripts/e2e/guestfixture/README.md) and independent controls. Require correct application results for each direction, restoration and invalidation of obsolete reports. Include cross-namespace peers and same-node and cross-node placements.
3. Repeat after cold restart and, where supported, live migration between compatible nodes **of the same architecture**. Test mixed architectures through communication between separate native guests. Record unsupported cases separately.
4. Compare node CPU requests, idle and active CPU, memory, startup time and migration interruption against the same cluster without the candidate. Include OVS and controller overhead. Record cleanup and rollback before proposing any shared-node change.

If guest-only addressing and the existing Linux bridge are mandatory, stop before a topology change. Keep these interfaces outside the set of qualified providers until a compatible implementation demonstrates enforcement.
