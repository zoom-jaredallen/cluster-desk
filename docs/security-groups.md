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

1. Choose **Create group**. Select ingress, egress or both. Each selected direction isolates the corresponding launcher traffic when the policy takes effect. An empty direction contributes zero allowances. Other policies selecting the same pod can still allow traffic.
2. Add TCP or UDP allowances with a numeric port and a canonical IPv4 CIDR or peer group. Self references work. Peer membership is direct. An empty peer contributes zero allowances.
3. Select **Interfaces** in the drawer, or open **Virtual machines → VM → Security groups**. A VM can have several groups. Assignments follow the VM UID and network name. Multus assignments also record the attachment UID. Recreated objects require fresh selection.
4. Review and save the library. The central `clusterdesk-security-groups` ConfigMap holds the current and previous definitions, capped together at 900 KiB. This design needs no additional database, CRD or continuously running controller.
5. Open **Rollout**. Inspect the proposed resources, choose one namespace for a staged change or all enrolled namespaces, then review the server dry run. Table filters affect display only. Confirm the reviewed scope within five minutes.

## Interpret coverage

**Kubelab qualification** found working primary ingress controls and a failed outbound isolation check on the tested guest path. Treat egress as unqualified there. See the [candidate results](candidate-qualification.md).

| Interface or observation | Meaning |
| --- | --- |
| Explicit masquerade on the pod network | Eligible for a namespaced Kubernetes NetworkPolicy targeting launcher pods |
| Automatic, bridge or other unqualified primary binding | Review required before assignment |
| Multus with a known attachment | Assignment intent only. Secondary LAN traffic requires a separate provider |
| Missing or replaced interface | Remove the stale assignment and review its replacement |
| Template pending or awaiting instance | Inspect the VM template and active instance. Schedule a restart separately if necessary |
| Launcher matched | Observed primary binding, running launcher labels and matching desired policy specs agree |
| Revision matches | The generated object's policy spec matches the desired revision |

Refresh to resample observations. A matching spec or launcher leaves actual traffic enforcement unverified. Verify the cluster's policy engine and guest path separately. Review independent policies listed in the VM drawer, port translation, node traffic exceptions and any guest firewall. A group allowance creates no publication endpoint.

The compiler uses the official Kubernetes networking client and KubeVirt client. It emits one policy per group and target namespace. A peer combines the namespace name and selected VM identities in the same selector entry. Only eligible primary assignments contribute identities. Changes to peer membership can change another group's generated spec at the same group revision.

## Rollout and recovery

* Check DNS, guest access, management and migration dependencies before introducing isolation. Removing the final selecting policy can reopen a direction. Keep a separate isolation group assigned where a baseline is required.
* Cluster Desk stages policy creates and updates, changes VM template labels, then retires obsolete policies. Existing launchers can retain earlier labels. Check all launchers during migration. Schedule any necessary guest restart independently.
* Each confirmation rereads the plan and repeats admission dry runs. Changes use Kubernetes identity and version checks. Writes across objects are sequential. A namespace rollout can affect cross-namespace peers while other namespaces await rollout. On interruption, refresh and review remaining changes.
* For a Git-managed VM, apply the proposed template labels through its owner and refresh. Resolve foreign ownership or unexpected spec drift at the source. Refresh and review after corrections.
* **Restore previous** restores one library snapshot. Review and apply the resulting rollout separately. To retire a group, remove references and assignments, save, roll out cleanup, then delete the group. Complete cleanup before removing a namespace from enrolment.
* The REST entry point is `/api/v1/security-groups`. GET reads the plan. POST previews a save, rollback or rollout. Confirmation resubmits the same request with the returned review token, expiry and confirmation flag. See the [OpenAPI contract](../api/openapi.json).
