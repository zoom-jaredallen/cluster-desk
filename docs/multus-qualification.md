# Secondary network qualification

> **Historical experiment.** Cluster Desk now limits [security groups](security-groups.md) to the standard K3s pod network. The secondary provider experiments and integration proposals below are outside the product scope. To reproduce the historical fixtures, use [the trial revision](https://github.com/zoom-jaredallen/cluster-desk/tree/d35b3e2).

See [provider compatibility and lab readiness](secondary-provider-options.md) for the follow-up assessment.

## RC8 · KubeVirt bridge failed qualification

On 4 December 2026 two real AMD64 CirrOS guests ran under nested KVM in a disposable Debian 12 VM. Its separate K3s v1.34.13 cluster ran KubeVirt v1.9.1, Multus v4.3.2, bridge CNI with host-local IPv4 allocation and the upstream multi-networkpolicy-iptables image pinned to `sha256:eb21e1ef309b7531a09e029431cae2bed16ced5948901aab7a7853c8f89573e6`. Each guest booted from its own raw PVC copy of the CirrOS disk. The primary NIC used masquerade. The secondary NIC used KubeVirt bridge binding and DHCP.

Cluster Desk generated and applied the two peer policies. Both launcher identities matched. The reader guest consumed two greetings from the web guest. A primary greeting and the secondary control on TCP 8081 stayed available in all 15 distinct samples. Each changed stage allowed 28 seconds for convergence before sampling. The table counts replies on secondary TCP 8080.

| Stage | Expected | Observed |
| --- | ---: | ---: |
| Both peers allowed | 3 | 3 |
| Restrict web ingress | 0 | 3 |
| Restore | 3 | 3 |
| Restrict reader egress | 0 | 3 |
| Restore | 3 | 3 |

The RC8 scheduled runner separately repeated both directional checks. Each produced a failed Job and a failed interface result. Rebooting the reader from a fresh copy of its disk changed its address and invalidated the earlier evidence. After repinning, the scheduled egress check failed again with both controls healthy.

**Do not qualify this provider and binding for guest isolation.** The policy objects existed but the guest traffic remained reachable in both directions. The result establishes a forwarding difference from the earlier pod qualification. It does not establish a specific kernel cause. No shared node provider was installed. Keep live LAN attachments unsupported. A replacement must demonstrate both directions through guests, including after restart, before rollout. Cross-node forwarding, ARM64 guests on this secondary path, migration, UDP, IPv6 and guest-managed LAN addresses remain unqualified.

See the [scheduled guest fixture](../scripts/e2e/guestfixture/README.md) for the measurement contract and reproduction procedure.

## RC7 · Pod scope

RC7 exercised a real [MultiNetworkPolicy iptables controller](https://github.com/k8snetworkplumbingwg/multi-networkpolicy-iptables/tree/cbf2b11730b9fb0477d8d578129609df0c51f06b) in a disposable single-node ARM64 K3s cluster. The result applies to secondary IPv4 interfaces of pods on that bridge. Keep the provider disabled for guest-managed LAN bridges until their exact VM path passes separate qualification.

| Component | Tested configuration |
| --- | --- |
| Kubernetes | K3s v1.34.13+k3s1 in a separate Docker node on ARM64 |
| Primary network | Flannel |
| Secondary network | [Multus v4.3.2](https://github.com/k8snetworkplumbingwg/multus-cni/tree/v4.3.2), thin deployment, bridge CNI and host-local IPAM |
| Controller | Upstream commit `cbf2b11730b9fb0477d8d578129609df0c51f06b`, locally compiled for ARM64 with Go 1.26.11 and Alpine iptables 1.8.13 |
| Policy API | [MultiNetworkPolicy](https://github.com/k8snetworkplumbingwg/multi-networkpolicy) v1beta1. Tested scheme.yml SHA-256 was `7bbdf3419c3dadd12ac1af8c4ce7ff1997623f822fd618e027b232d6967836f0` |
| Application | Two BusyBox 1.36.1 pods in namespace `lab`, each attached to `lan` and its primary pod network |

The isolated node used K3s's CNI binary and configuration directories. The thin installer did not need bidirectional mount propagation in this nested runtime. The provider used the upstream DaemonSet with an ARM64 selector, the local image, the K3s containerd endpoint and bridge support enabled. The upstream provider needs node-level access. Do not copy the lab deployment onto shared hosts.

## Repeat the application checks

1. Provision a disposable cluster with the above components. Confirm the network attachment, provider and both pods are ready. Give the pods the label `security.clusterdesk.io/secondary` with values `web` and `reader` respectively. Serve the same fixed application response on TCP 8080 on both addresses of the web pod.
2. Render the test policies into a new directory with `CLUSTERDESK_PROVIDER_FIXTURES="$(mktemp -d)"` exported, then run `go test -count=1 ./internal/app -run '^TestSecondaryProviderFixtures$'`. This uses the application policy compiler with synthetic membership IDs. It writes four JSON objects without contacting a cluster.
3. Confirm that the reader receives the expected response over both paths. For each direction independently, apply the isolated definition, replace it with the peer definition, then remove the policy. Keep the primary path as the positive control. Record at least three consecutive matching observations per stage. Allow for asynchronous reconciliation.
4. Remove the disposable cluster. Never reuse its identities or readiness pins in a different cluster.

## Results on 4 December 2026

| Stage | Primary HTTP | Secondary HTTP |
| --- | --- | --- |
| Baseline | Reply | Reply |
| Inbound isolation | Reply | Timeout |
| Inbound peer allowance | Reply | Reply |
| Inbound policy removed | Reply | Reply |
| Outbound isolation | Reply | Timeout |
| Outbound peer allowance | Reply | Reply |
| Outbound policy removed | Reply | Reply |

Every stage reached three consecutive matching samples. The first request after some policy updates still reflected the previous state. These results establish convergence on the tested path. Do not infer immediate enforcement from API admission or DaemonSet readiness. The provider was removed with the disposable cluster.

## Limits

This exercise covers the provider, generated selectors and application traffic. The isolated host had no hardware virtualization device. It did not qualify a secondary KubeVirt guest, mixed-node forwarding, UDP, ranges, migration, IPv6, SR-IOV or a guest-managed bridge. A guest can have a different address and forwarding path from its launcher. Before enabling a real attachment, repeat the workload checks through that guest, verify both directions after restart, then follow the [provider pinning procedure](security-groups.md).
