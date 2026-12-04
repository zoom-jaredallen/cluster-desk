# Draft upstream question

> **Historical experiment.** Cluster Desk now limits [security groups](security-groups.md) to the standard K3s pod network. The secondary provider experiments and integration proposals below are outside the product scope. To reproduce the historical fixtures, use [the trial revision](https://github.com/zoom-jaredallen/cluster-desk/tree/d35b3e2).

Intended for the [multi-networkpolicy-iptables maintainers](https://github.com/k8snetworkplumbingwg/multi-networkpolicy-iptables). This draft has not been submitted.

## Is KubeVirt bridge binding a supported MultiNetworkPolicy target?

We are evaluating secondary interface policy for KubeVirt. Does the project support the combination of bridge CNI, KubeVirt bridge binding and guest DHCP? Is there a documented configuration or planned implementation for this combination? We would also like to understand whether guest-managed addresses without CNI IPAM are in scope.

In a disposable single-node AMD64 cluster we used K3s v1.34.13, KubeVirt v1.9.1, Multus v4.3.2, bridge CNI with host-local IPv4 IPAM and the provider image pinned in our [qualification record](https://github.com/zoom-jaredallen/cluster-desk/blob/v1.5.0-rc.8/docs/multus-qualification.md). Bridge was explicitly included in the controller's network plugin selection.

Two CirrOS guests had primary masquerade and secondary bridge interfaces. We observed successful application responses in both restricted directions, including a repeated egress check after restarting the reader. Both independent application controls remained healthy. Our earlier ARM64 pod-only trial succeeded. The trials differ in architecture and workload type, so we cannot attribute the difference to a specific cause.

If this combination is outside current support, would maintainers welcome a guest-specific integration test and a design proposal? What address ownership, lifecycle and supported CNI constraints should the proposal respect?
