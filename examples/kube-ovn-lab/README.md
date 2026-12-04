# Kube-OVN secondary guest trial

Archived experiment outside the supported K3s security group feature set.

These are alternative **lab fixtures** for a disposable cluster. The resources include cluster-wide names and mutually exclusive versions of the same groups. Never apply this directory as a bundle. Cluster Desk RC8 does not reconcile Kube-OVN SecurityGroup objects. Keep its MultiNetworkPolicy provider setting unset for these attachments.

## Topology

The primary K3s network uses Flannel with Multus v4.3.2. A separate Kube-OVN v1.17.2 attachment uses an untagged Open vSwitch underlay. A virtual Ethernet pair stands in for the physical LAN. One end is `private0` on the provider bridge. The other is the independent LAN application client at `10.246.77.1`. Neither end connects to a shared uplink.

[values.yaml](values.yaml) contains the secondary CNI overrides used with the [upstream chart](https://github.com/kubeovn/kube-ovn/tree/v1.17.2/charts/kube-ovn). Supply the isolated control-plane node address as `MASTER_NODES` and label that node `kube-ovn/role=master`. The trial used a single control plane, the four core components only (controller, central, CNI and OVS), and pinned the image index recorded in the [provider assessment](../../docs/secondary-provider-options.md). We omitted Helm hooks, the node administration agent, monitor and pinger from the rendered trial deployment. These values alone do not reproduce those omissions. Confirm Multus still delegates the primary interface to Flannel. The K3s paths and example service CIDR are specific to the disposable cluster.

[network.yaml](network.yaml) defines the isolated LAN, address pool and attachment. Each guest keeps its primary masquerade interface. Its second interface uses KubeVirt bridge binding on `lab/lan`. This binding attaches to the Kube-OVN-managed network. An existing Linux bridge attachment needs a separate migration plan.

## Membership

Place the following annotations on the VM **template** metadata for the web guest. The prefix identifies the network attachment name, namespace and provider. Confirm the running launcher has the intended values after a cold start.

```yaml
spec:
  template:
    metadata:
      annotations:
        lan.lab.ovn.kubernetes.io/logical_switch: lab
        lan.lab.ovn.kubernetes.io/ip_address: 10.246.77.10
        lan.lab.ovn.kubernetes.io/port_security: "true"
        lan.lab.ovn.kubernetes.io/security_groups: web
```

| Guest | Namespace | Reserved secondary IPv4 | Guest configuration | Membership |
| --- | --- | --- | --- | --- |
| Web | lab | 10.246.77.10 | DHCP | web, later web and lan-client |
| Reader | lab | 10.246.77.11 | DHCP | reader |
| Reader | peer | 10.246.77.12 | DHCP | reader |
| Reader | static | 10.246.77.13 | Static address matching the reservation | reader |

Every guest references the same attachment. The trial allowed that reference from the other two namespaces. Check the installation's namespace isolation and authorization model before designing any shared attachment. The static guest still has a provider reservation.

## Expected application behaviour

Use the [two-greeting application](../../scripts/e2e/guestfixture/README.md) with the addresses above. The primary greeting and secondary TCP 8081 greeting are independent controls. Change one fixture at a time, wait for reconciliation and collect fresh application results. The resource names stay constant. Ingress and egress are enforced by separate native groups.

| Fixture | Expected secondary TCP 8080 greeting | Expected controls |
| --- | --- | --- |
| [allow.yaml](allow.yaml) | Delivered | Both delivered |
| [ingress.yaml](ingress.yaml) | Withheld by web ingress | Both delivered |
| [allow.yaml](allow.yaml) | Restored | Both delivered |
| [egress.yaml](egress.yaml) | Withheld by reader egress | Both delivered |
| [range.yaml](range.yaml) | Restored by the 8080–8081 range | Both delivered |

[lan-client.yaml](lan-client.yaml) adds a separate source CIDR allowance for TCP 8081. The trial attached it alongside the existing web group using the comma-separated value `web,lan-client`. The simulated LAN client occupied its own Linux network namespace. Its virtual Ethernet endpoint needed software transmit checksums for the greeting to work. That adjustment was confined to the test endpoint. No shared NIC settings changed.

The fixtures use explicit allow rules with higher precedence than the final drop rule. The opposite direction permits IPv4 traffic. These examples cover one bounded combination of groups. A general adapter must preserve additive membership when combining multiple groups and independent directions, including empty peer sets. It must also distinguish VM template updates from effective launcher membership.

The [observation log](observations.csv) includes 60 AMD64 guest samples and nine simulated LAN requests. The LAN run used a separate client with the original guest reader supplying both controls. The ARM64 installation used two application pods. It contributed 15 samples in `arm64_pods` and six after a CNI rollout in `arm64_cni_restart`.

The supplied chart values describe the AMD64 trial. On the single-core ARM64 VM we reduced CPU requests to 100m per core component. The [resource measurements](resources.csv) cover both installations.

See the [qualification record](../../docs/kube-ovn-qualification.md) for the measured results and remaining limits.
