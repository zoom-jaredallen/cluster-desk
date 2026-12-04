# Secondary network qualification

## Scope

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
