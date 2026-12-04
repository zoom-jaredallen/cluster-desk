# VM security groups

Open **Security groups** in Infrastructure to manage one shared definition across namespaces. The namespace picker narrows the Interfaces view and sets the initial rollout scope. The library and its edits always span enrolled namespaces.

## Configure access

Enable the VM module and writes for changes. Managed mode requires the administrator role and uses the enrolled workload namespaces. Local and caller-token modes use the Kubernetes caller and need cluster-wide inventory reads. Proxy viewer mode excludes this feature.

* Choose a protected management namespace. The default is `cluster-desk`. Set `CLUSTERDESK_SECURITY_NAMESPACE` in the chart's `env` list to override it.
* Bind the [registry Role](../examples/managed/security-registry-role.yaml) there. The first save creates the ConfigMap. Remove the general ConfigMap create grant afterwards if other features permit.
* Bind the [workload Role](../examples/managed/security-workload-role.yaml) separately in each enrolled VM namespace. For inventory alone, retain the read verbs. A shared attachment must also be visible in an enrolled namespace.
* Use admission controls to reserve `security.clusterdesk.io/*` metadata for trusted writers, including KubeVirt label propagation. Restrict edits to the central registry and generated policies. Kubernetes RBAC grants VM patch and policy writes across a namespace. Group references depend on trustworthy pod labels.

The examples define Roles. Bind them to the managed application service account through your normal deployment process. Back up the registry before changing its namespace or replacing it. Its Kubernetes UID identifies its generated resources.

## Create and assign a group

1. Open **Security groups** and select a group name or **Create group**. Use the **Inbound rules** and **Outbound rules** tabs to choose isolation independently. The breadcrumb returns to the directory. The URL identifies the group and tab. Unsaved changes stay in this browser page. Each selected direction isolates the corresponding launcher traffic when the policy takes effect. An empty direction contributes zero allowances. Other policies selecting the same pod can still allow traffic.
2. Choose a common service such as SSH, HTTPS or DNS, or choose custom TCP or UDP. Enter the destination port and optionally a larger inclusive end port. Specify a canonical IPv4 CIDR or peer group as the inbound source or outbound destination. Self references work. Peer membership is direct. An empty peer contributes zero allowances.
3. Select the **Interfaces** tab, or open **Virtual machines → VM → Security groups**. A VM can have several groups. Assignments follow the VM UID and network name. Multus assignments also record the attachment UID. Recreated objects require fresh selection.
4. Review and save the library. The central `clusterdesk-security-groups` ConfigMap holds the current and previous definitions, capped together at 900 KiB. This design needs no additional database, CRD or continuously running controller.
5. Open **Rollout**. Inspect the proposed resources, choose one namespace for a staged change or all enrolled namespaces, then review the server dry run. Table filters affect display only. Confirm the reviewed scope within five minutes.

## Protocol and range support

* Single ports from 1 through 65535 work with both policy types. Service presets fill the protocol and numeric port. Editing those values changes the actual rule.
* Primary policies use Kubernetes `endPort`. Verify the first, middle and last ports on your network plugin. API admission alone cannot establish enforcement. A plugin without range support may honor only the first port.
* On configured secondary networks the compiler emits individual ports to avoid depending on a provider-specific range field. To bound generated policy size, Cluster Desk blocks rollout above 256 expanded ports per group on a secondary path. Unmanaged attachments remain intent only.
* ICMP appears disabled because [Kubernetes NetworkPolicy](https://kubernetes.io/docs/concepts/services-networking/network-policies/) has no ICMP selector. A separate provider integration would be needed to express a ping rule. ICMP has no TCP or UDP ports.
* Before downgrading to a release without range support, back up the registry and replace ranges in both the current and rollback definitions. Older clients can discard the optional `endPort` when rewriting the library.

## Interpret coverage

**Kubelab qualification** confirmed primary ingress and outbound isolation using separate policies per direction on the tested ARM64 and AMD64 masquerade guests. See the [candidate results and limits](candidate-qualification.md).

| Interface or observation | Meaning |
| --- | --- |
| Explicit masquerade on the pod network | Eligible for a namespaced Kubernetes NetworkPolicy targeting launcher pods |
| Automatic, bridge or other unqualified primary binding | Review required before assignment |
| Multus with a known attachment | Intent only by default |
| Configured secondary bridge | Eligible for MultiNetworkPolicy on the pinned attachment. Verify traffic separately |
| Missing or replaced interface | Remove the stale assignment and review its replacement |
| Template pending or awaiting instance | Inspect the VM template and active instance. Schedule a restart separately if necessary |
| Launcher matched | Observed binding, running launcher labels and desired policy specs agree. Secondary matches also require the attachment in every launcher network status |
| Revision matches | The generated object's policy spec matches the desired revision |

Refresh to resample observations. A matching spec or launcher leaves actual traffic enforcement unverified. Verify the cluster's policy engine and guest path separately. Review independent policies listed in the VM drawer, port translation, node traffic exceptions and any guest firewall. A group allowance creates no publication endpoint.

The compiler uses the official Kubernetes networking client and KubeVirt client. It emits one policy per direction, group and target namespace. A peer combines the namespace name and selected VM identities in the same selector entry. Primary peers use only primary assignments. Secondary peers use only members on the same attachment. Changes to peer membership can change another group's generated spec at the same group revision.

## Rollout and recovery

* Check DNS, guest access, management and migration dependencies before introducing isolation. Removing the final selecting policy can reopen a direction. Keep a separate isolation group assigned where a baseline is required.
* Cluster Desk stages policy creates and updates, changes VM template labels, then retires obsolete policies. Existing launchers can retain earlier labels. Check all launchers during migration. Schedule any necessary guest restart independently.
* Each confirmation rereads the plan and repeats admission dry runs. Changes use Kubernetes identity and version checks. Writes across objects are sequential. A namespace rollout can affect cross-namespace peers while other namespaces await rollout. On interruption, refresh and review remaining changes.
* For a Git-managed VM, apply the proposed template labels through its owner and refresh. Resolve foreign ownership or unexpected spec drift at the source. Refresh and review after corrections.
* **Restore previous** restores one library snapshot. Review and apply the resulting rollout separately. To retire a group, remove references and assignments, save, roll out cleanup, then delete the group. Complete cleanup before removing a namespace from enrolment.
* The REST entry point is `/api/v1/security-groups`. GET reads the plan. POST previews a save, rollback or rollout. Confirmation resubmits the same request with the returned review token, expiry and confirmation flag. See the [OpenAPI contract](../api/openapi.json).

## Upgrade existing primary groups

Review **Rollout** after upgrading. Inbound rules keep the original name. Outbound rules use the same name with an `-egress` suffix. Update any admission naming constraints first. The planner stages the new outbound policy before converting or retiring a combined or outbound-only object. Existing policies change only on confirmation. Recheck both directions after convergence. A partial rollout can leave overlapping allowances. Complete the migration before relying on isolation. Before reverting to an older binary, detach and retire the new policies using the current version.

## Optional secondary provider (experimental)

Cluster Desk can write [MultiNetworkPolicy](https://github.com/k8snetworkplumbingwg/multi-networkpolicy) v1beta1 through the shared client-go dynamic client. An administrator must supply and qualify a compatible network controller. Installing the CRD alone does not enforce traffic. Leave this option unset for untested bridges, including guest-managed LAN addresses in Kubelab.

1. In an isolated environment, verify controller support for the exact CNI, KubeVirt binding, address allocation, node architectures, selector expressions, namespace peers, IPv4 CIDRs and independent directions. Include every possible guest destination node. A healthy DaemonSet can still omit a node. Use a disposable pair of guests and a timestamped application response on the secondary interface. Confirm allowance, isolation in each direction, restoration, restart and cleanup. Check that the primary interface remains independent. Repeat after any provider, node or network change.
2. Bind the [optional Roles](../examples/managed/security-multus-roles.yaml) separately, alongside the normal workload Role. Reserve membership labels, the policy target annotation and generated policy names with admission controls. The default chart installs no controller or secondary write grants.
3. Pin the attachment UID, SHA-256 of the exact UTF-8 `spec.config` bytes (without an added newline), and the provider DaemonSet identity and generation. Replace all sample values. Each key must name an enrolled namespace and its own attachment.

```yaml
env:
  - name: CLUSTERDESK_MULTUS_POLICIES
    value: >-
      {"lab/blue":{"uid":"attachment-uid","configSHA256":"replace-with-64-hex-digits","controller":"network-system/secondary-policy-controller","controllerUID":"daemonset-uid","generation":1}}
```

4. Review **Interfaces** and **Rollout**, including previously saved intent. Only a unique, non-default Multus attachment with a bridge binding in the guest namespace is eligible. Policies carry a single local `k8s.v1.cni.cncf.io/policy-for` target. The separate `security.clusterdesk.io/secondary` VM identity keeps primary and secondary memberships independent. Empty peer sets grant nothing. Shared definitions can generate separate policies on several networks.
5. Confirm the dry run, inspect actual launcher attachment status and repeat traffic checks. Cluster Desk reports observed selection only. It does not monitor packets, move guests or continuously reconcile policies. Missing permissions or APIs can prevent loading inventory. Changed pins or incomplete controller readiness block rollout. Existing objects remain until explicitly reconciled.
6. Before removing a pin, provider, namespace or grant, detach assignments, confirm retirement and verify cleanup. Restore the original configuration to reconcile leftover objects. If an attachment has been replaced, review orphaned objects manually before enrolling the replacement.

For a repeatable API lifecycle check, install the upstream CRD in a disposable K3s instance and run the following from the repository. The test creates and removes a temporary namespace. It checks server dry runs and persistence for create, update and delete on both directions. It does not install a network controller or certify traffic.

```sh
CLUSTERDESK_TEST_MULTUS_KUBECONFIG=/path/to/isolated.yaml \
  go test -count=1 ./internal/app -run TestSecondaryAPISandbox
```
