# Kube-OVN secondary interface qualification

> **Historical experiment.** Cluster Desk now limits [security groups](security-groups.md) to the standard K3s pod network. The secondary provider experiments and integration proposals below are outside the product scope. To reproduce the historical fixtures, use [the trial revision](https://github.com/zoom-jaredallen/cluster-desk/tree/d35b3e2).

On 4 December 2026 Kube-OVN v1.17.2 passed all 90 application checks across two isolated installations. These included 60 AMD64 guest samples, nine simulated LAN requests and 21 ARM64 pod samples. We recommend it as an opt-in provider candidate for Cluster Desk. The current application still uses Kubernetes NetworkPolicy and optional MultiNetworkPolicy. It does not yet manage these native groups.

## What was tested

A disposable AMD64 KVM guest hosted a separate K3s v1.34.13 cluster with KubeVirt v1.9.1, Multus v4.3.2, Flannel and [Kube-OVN v1.17.2](https://github.com/kubeovn/kube-ovn/tree/d8827f41c98fb2244fd88a7b42abbf6e8ac9a9d7). The secondary network used an untagged OVS underlay and an isolated virtual Ethernet pair. No interface was connected to the shared LAN. The [example resources](../examples/kube-ovn-lab/README.md) describe the templates, address reservations and group rules.

Four real CirrOS guests used separate PVC-backed disks. Each had a primary masquerade interface and a secondary KubeVirt bridge binding on the shared Kube-OVN attachment. A web guest served the same greeting on two ports. Three readers consumed it. One reader shared the web namespace, one lived in a separate namespace and one used an in-guest static address in a third namespace. All four addresses were reserved in Kube-OVN.

The first run used one reader. The second used all three after cold restarts and the addition of a second web group. Each stage allowed at least 18 seconds for reconciliation, then required three distinct fresh samples per reader. Every sample required the primary greeting and the secondary TCP 8081 greeting to remain available. A stale status page, missing control or ambiguous application error could not pass.

| Stage | Expected secondary TCP 8080 | First run | Three-reader run |
| --- | --- | ---: | ---: |
| Allow named peers | Greeting | 3/3 | 9/9 |
| Restrict web ingress | Timeout | 3/3 | 9/9 |
| Restore peer allowance | Greeting | 3/3 | 9/9 |
| Restrict reader egress | Timeout | 3/3 | 9/9 |
| Restore with TCP range 8080–8081 | Greeting | 3/3 | 9/9 |

All 60 samples met expectations. The [observation log](../examples/kube-ovn-lab/observations.csv) records the guest sample times in UTC. For the simulated LAN trial the timestamp belongs to the independent reader control collected alongside each client request. The range trial covers its endpoints. It does not establish behaviour just outside a range, interruption during convergence or handling of existing long-lived connections.

### Guest lifecycle and multiple groups

* A cold stop and start replaced the reader instance while retaining its disk and reserved secondary address. Its primary pod address changed. The egress restriction remained effective when the guest application resumed.
* A cold restart of the web guest retained its disk and reserved address and activated membership in two groups. The shared reader group continued to work across the three namespaces.
* The second web group allowed the simulated LAN client by IPv4 /32 on TCP 8081. Three requests succeeded, three timed out after withdrawal and three succeeded after restoration. The independent guest controls remained available. These nine observations are separate from the 60 above.
* The first LAN request timed out even with the allowance. Moving the test client to its own network namespace did not fix it. Enabling software transmit checksums on the synthetic client endpoint restored the application response with the policy unchanged. The full allowance, withdrawal and restoration sequence then passed. A real NIC and switch remain untested.

### Limits

This qualifies a single-node IPv4 topology with explicit provider address ownership. Static configuration inside a guest worked when it agreed with the reservation. Guest addresses unknown to Kube-OVN, external DHCP, physical VLANs, multiple secondary NICs, cross-node traffic, live migration, IPv6, UDP and ICMP require separate evidence. The original [Linux bridge provider failure](multus-qualification.md) still applies to that configuration.

## Native ARM64 trial

A separate ARM64 Debian VM on a Radxa node ran the same provider image index and secondary network model. The VM had one dedicated vCPU and 4 GiB of RAM. It lacked nested KVM. This trial used two native ARM64 application pods. They are separate from the AMD64 guest results above. No mixed-node traffic was tested.

To fit the four core components beside K3s on one CPU, the disposable installation requested 100m CPU for each of them. Startup was slow. The CNI container restarted twice while starting up. Its previous log reported that the local Open vSwitch database was unavailable. The provider network also took additional time to become ready after the workloads reported readiness. The Metrics API temporarily returned ServiceUnavailable. Metrics Server restarted once and recovered.

All 15 initial samples passed, with three per stage in the same five-stage sequence as the guest trial. Once Open vSwitch, central and the controller were ready, we deliberately restarted the CNI DaemonSet. We waited for rollout completion and provider network readiness. Three more egress restriction samples and three range restoration samples passed. Both pods were running and the replacement CNI had zero restarts at inspection.

The 21/21 result demonstrates recovery. Traffic continuity during rollout and repeatable cold startup on a single core remain unmeasured. On constrained hosts, check the OVS database, central services, CNI and provider network in sequence before starting workloads. ARM64 guest enforcement still needs a host with KVM.

## Resource measurements

The AMD64 environment had four virtual CPUs and 8 GiB of RAM. Kubernetes Metrics API readings cover the four provider components only. We omitted the optional monitor, pinger and node administration agent. Each entry is the median of five snapshots with distinct timestamps for every component. The combined median is computed from the totals in each snapshot.

| Trial stage | CNI and OVS per node | Controller and central combined | Four-component total |
| --- | ---: | ---: | ---: |
| Before guest application traffic | 21.5m CPU, 62.4 MiB | 20.6m, 96.3 MiB | 41.1m, 158.7 MiB |
| During initial application trials | 24.7m CPU, 69.3 MiB | 18.8m, 102.0 MiB | 44.6m, 171.3 MiB |
| Four guests after policy changes | 22.2m CPU, 72.8 MiB | 16.5m, 103.1 MiB | 39.3m, 175.9 MiB |
| ARM64 with two application pods | 183.0m CPU, 92.7 MiB | 141.4m, 102.7 MiB | 341.7m, 195.4 MiB |

[Component samples](../examples/kube-ovn-lab/resources.csv) include the architecture and timestamps. CPU is expressed in millicores. The hardware, CPU allocation and workloads differ. Do not infer an architecture performance ratio from these figures. On the single-core ARM64 trial, the median for the provider alone was about a third of a core. Allow extra capacity for installation and control-plane work.

All four components were ready with zero restarts at final AMD64 inspection. The upstream chart requested 300m CPU and 300 MiB per node plus 500m CPU and 400 MiB for one copy of the central services. Plan placement against requests. These small samples exclude kernel, guest, primary CNI, Multus and Kubernetes costs. They do not establish peak throughput, failover capacity or Raspberry Pi sizing.

## Cleanup

We removed the disposable namespace, both trial VMs, their persistent volumes and the temporary access key. The three original Kubelab VM instances retained their UIDs and were running after cleanup. Flux still reported Cluster Desk RC8 ready. The experiment left the existing LAN attachments unchanged.

## Integration decision

Prototype a separate opt-in adapter for the native `kubeovn.io/v1` SecurityGroup API. Keep the existing primary and MultiNetworkPolicy paths independent. The experiment used native resources directly. Its test reports must not appear as live Cluster Desk verification.

1. Discover the exact attachment, provider version, IP ownership and node coverage. Start with reserved IPv4 and the tested shared attachment model. Require explicit enrolment.
2. Generate stable cluster-wide object names scoped to the installation and attachment. Use minimal RBAC for managed resources. Protect foreign objects and show cross-namespace effects before applying a change.
3. Preserve additive group semantics across both directions. The trial used explicit priorities and a final drop in the restricted direction. A permissive rule for an unrestricted direction in one group must not undo another group's isolation. Compile the complete effective membership and test overlapping groups before allowing general combinations.
4. Track desired VM template annotations separately from running launcher membership. Show restart requirements. Bind scheduled evidence to the provider, reservations, effective rules, peers and current launchers.
5. Require native guest results on each target architecture and a cross-node trial on a separate physical segment before proposing migration of existing LAN guests.
