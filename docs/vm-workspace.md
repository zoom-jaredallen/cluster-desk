# Administer virtual machines

Open **Virtual machines**. The explorer groups guests by namespace and then by the VM label `app.kubernetes.io/name`, falling back to `app`. Unlabelled guests appear under Ungrouped. Switch to Node for current placement. These are navigation groups. They never change Kubernetes permissions, labels or scheduling.

Collapse the explorer for the fleet table. On desktop the top bar also collapses the main navigation and switches the VM colour theme. Use **Views** to save filters, scope, order and columns in this browser. Use **Columns** to choose details and row density. The inspector keeps a searchable guest list alongside the workspace. Open a VM name for the full page. The breadcrumb and inventory link return to the list. Detail links carry namespace, VM name and UID. A replacement needs a fresh selection.

## Operate a fleet

Select up to 50 writable VMs. The header checkbox applies to the current page. Check the count outside the visible page before proceeding. Choose Start, Stop or Restart. More includes Pause and Resume. Console is for one running guest. Review eligibility, namespace and impact before confirming. Restart can replace the running instance and close sessions. It is a KubeVirt restart, not an in-guest command. There is no automatic force or retry.

Keep the browser tab open during submission. Each request has its own authorization and identity checks. Queued requests run sequentially. The recent tasks tray follows power requests across pages in this tab and stores up to 100 brief records per signed-in identity in session storage. It drops records older than a day on load. It does not store console tickets or raw errors. Reload interrupts unsent work. Check unknown outcomes against Events and Activity before repeating an action.

Requested means the API accepted a request. Observed means inventory showed the target state. For restart this requires a different ready instance under the same VM UID. Absence alone cannot prove a stop. The foreground tab checks one inventory every five seconds while waiting, scoped to one namespace when possible. An unobserved outcome becomes unknown after five minutes. These observations do not establish application readiness. The tray is a browser convenience. Use server Activity for the request record.

## Work on one guest

| Tab | What to check |
| --- | --- |
| Overview | Guest and host architecture, application, configured resources, readiness evidence and launcher utilization. A host count is advisory. CPU features, scheduling constraints, shared storage and network bindings still matter. |
| Console | Explicitly open graphical or serial access in the page. Switching or leaving closes the embedded session. Use the viewer controls to reconnect or expand. An explicitly disabled device on the running instance is identified and omitted from the connection options. Separate windows, native clients and virtctl remain available for enabled devices. |
| Hardware | Review template resources, attached volumes and live operations. Follow the settings link for stopped-guest edits. Check destination eligibility before migration. |
| Network | Compare configured bindings and attachments with VMI-reported devices, MACs, addresses and sources. Inspect Services, security groups and SSH assignments where permitted. Missing agent reports are unknown. Multus alone cannot establish secondary policy enforcement. |
| Recovery | Check snapshot readiness, included and excluded volumes and identity before clone or restore. Keep independent backups. |
| Events | Inspect launch conditions, findings, warnings and timestamps. Follow the suggested checks and export a diagnostic report if needed. |
| Settings | Review power and administration controls, edit a stopped guest in a drawer and inspect the template. Existing ownership, permission and admission checks still apply. |

Launcher CPU and memory include pod overhead. Short history accumulates while viewing the guest. Historical resource usage opens the existing UID-bound pod history, which requires configured Prometheus access and suitable metrics. Missing observations do not mean zero. See [observability](observability.md) and [console access](connections.md).

## Deployment

No additional controller, database or RBAC grant is required. Only the dedicated console document permits same-origin framing. The rest of the application retains its existing framing policy. A reverse proxy that independently blocks all frames may require a path-specific exception for the viewer. Separate-window access remains available.
