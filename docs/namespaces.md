# Namespace directory and workspace

Use the header picker to search and switch views. It shows up to eight results at a time and supports keyboard selection. Restricted writers can filter to managed namespaces. Cluster-wide administrators can work in newly created namespaces immediately when Kubernetes grants permit. The Flux enrolment flow applies to listed deployments. Namespace ownership and deletion protections apply in both modes. See [administrator scope](managed-ingress.md).

Open **Namespaces** beside Dashboard. Search names and descriptions, filter by owner, phase, available actions or workload scope, and sort by age or requested storage. Select a namespace to open its workspace. The URL identifies the namespace and can be bookmarked. Browser Back restores the directory filters.

- **Storage** shows requested capacity, claims and observed reclaim policies. This measures requests, not used space. Policy lookup covers up to 100 bound volumes. Verify unknown policies with the storage administrator.
- **Compute** counts VMs and Pods independently. A VM launcher is also a Pod. Links open the corresponding scoped inventory.
- **Access** distinguishes ownership of the namespace from the ability to administer workloads inside it.

## Lifecycle

**Create namespace** accepts a Kubernetes DNS label up to 63 characters. No application prefix is required. The existing Helm release naming convention is unchanged. Creating a namespace records the actor and leaves workload permissions unchanged.

**Review adoption** is available for active, independent namespaces when adoption is enabled. Verify ownership outside Kubernetes, including any automation. Confirm the exact name. Cluster Desk records the actor and namespace UID without renaming the namespace or changing its contents. System namespaces, recognised external management markers, parent ownership and active workload enrolment prevent adoption. Add the label clusterdesk.local/protected to exclude another namespace. External tools may leave no detectable ownership marker.

**Delete namespace** removes all namespaced resources. Back up data and check external dependencies first. Remove workload enrolment and wait for reconciliation. Review the affected VMs, Pods and claims and type the exact name. Other resources, including custom resources, may also be deleted. The server checks the namespace UID and revision and rechecks the displayed inventory. Concurrent changes after that check remain possible. The directory tracks deletion until Kubernetes removes the namespace. Investigate outstanding finalizers if it remains Terminating.

## Deployment requirements

Enable Workloads and writes. Managed deployments require the administrator role, CLUSTERDESK_NAMESPACE_ADMIN=true and get/list/create/patch/delete on namespaces. Before enabling writes, install a fail-closed admission policy that protects system and externally owned namespaces, restricts metadata changes and checks ownership on both sides of updates. Keep deletion limited to independently managed namespaces. Existing labelled desk- namespaces remain compatible.

Set CLUSTERDESK_NAMESPACE_ADOPTION=true only with compatible admission rules. This mode requires list access to Flux Kustomizations to check their inventories. Failure to read inventory disables namespace changes on existing objects. Resource review requires VM, Pod and PVC lists and uses individual PV reads for reclaim information. Missing inventory is reported as unavailable. Access to complete Kubernetes objects can expose sensitive configuration.

Managed installations can export a versioned enrolment or removal request. The Kubelab helper verifies the current UID and prepares a local Git change. Review, commit and reconcile it separately. Other deployments should use their own GitOps process. Kubernetes namespace bindings are name-based. Remove grants before retiring a namespace, including when deleting outside Cluster Desk.

## API clients

Use GET /api/v1/managed-namespaces?name=NAME immediately before mutation. Submit the reviewed name, confirmName, uid and resourceVersion. Adoption also needs acknowledgeOwnership=true. Deletion now requires the reviewToken from that GET. Reopen review after conflicts. The token detects changes and never grants access.
