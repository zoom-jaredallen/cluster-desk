# Administer virtual machines

Open **Virtual machines**. The explorer groups guests by namespace and then by the VM label `app.kubernetes.io/name`, falling back to `app`. Unlabelled guests appear under Ungrouped. Switch to Node for current placement. These are navigation groups. They never change Kubernetes permissions, labels or scheduling.

Collapse the explorer for the fleet table. On desktop the top bar also collapses the main navigation and switches the VM colour theme. Use **Saved views** to save filters, scope, order and columns in your profile where available. Use **Columns** to choose details and row density. The inspector keeps a searchable guest list alongside the workspace. Open a VM name for the full page. The breadcrumb and inventory link return to the list. Detail links carry namespace, VM name and UID. A replacement needs a fresh selection.

## Use the toolbar

Select a guest to see its power controls. The first icon starts a stopped VM, pauses a running VM or resumes a paused VM. Stop and Restart stay in place. The trash icon opens a separate deletion review.

Hover, focus or press and hold an icon to see its purpose and any restriction. Escape dismisses the hint. **More** lists all commands, including Settings on narrow screens. To keep labels beside the icons, use **More → Show action labels** on the guest page or the captions icon in the inventory. This browser remembers the choice.

Click unused space in a row to select that VM alone. Open its name to work on that guest independently of any fleet selection. The IP column favours a usable IPv4 address and keeps the row compact. Select **+N** for the reported addresses by interface. Search also matches the additional addresses.

The trash icon opens a [storage review](vm-administration.md#delete-with-a-storage-review) for exactly one visible guest. There is no bulk deletion. A running guest needs a separate stop request. Reopen deletion when it has stopped.

## Operate a fleet

Select up to 50 VMs. Review lists unavailable targets and the reasons they will be skipped. The header checkbox applies to the current page. Check the count outside the visible page before proceeding. Choose Start, Stop or Restart. More includes Pause and Resume. Console is for one running guest. Review eligibility, namespace and impact before confirming. Restart can replace the running instance and close sessions. It is a KubeVirt restart, not an in-guest command. There is no automatic force or retry.

In RC20, local and managed operators can close the tab after the server acknowledges the queue. Follow **Recent tasks** or **Settings → Task history**. Enable [application storage](application-storage.md) for restart recovery. Caller-token sessions and RC19 use the browser queue. Keep that tab open during submission. Reloading interrupts unsent browser work.

Requested means the API accepted a request. Observed means inventory showed the target state. Restart requires a different ready instance under the same VM UID. Stop requires a stopped VM without an instance. An unobserved outcome becomes unknown after five minutes. Check Events and Activity before retrying. These observations do not establish guest application readiness.

## Work on one guest

| Tab | What to check |
| --- | --- |
| Overview | Guest and host architecture, application, configured resources, readiness evidence and launcher utilization. A host count is advisory. CPU features, scheduling constraints, shared storage and network bindings still matter. |
| Console | Explicitly open graphical or serial access in the page. Switching or leaving closes the embedded session. Use the viewer controls to reconnect or expand. An explicitly disabled device on the running instance is identified and omitted from the connection options. Separate windows, native clients and virtctl remain available for enabled devices. |
| Hardware | Review template resources, attached volumes and live operations. Follow the settings link for stopped-guest edits. Check destination eligibility before migration. |
| Network | Compare configured bindings and attachments with VMI-reported devices, MACs, addresses and sources. Inspect Services, security groups and SSH assignments where permitted. Missing agent reports are unknown. Multus alone cannot establish secondary policy enforcement. |
| Recovery | Check snapshot readiness, included and excluded volumes and identity before clone or restore. Keep independent backups. |
| Events | Inspect launch conditions, findings, warnings and timestamps. Follow the suggested checks and export a diagnostic report if needed. |
| Settings | Review administration controls, edit a stopped guest in a drawer and inspect the template. Existing ownership, permission and admission checks still apply. |

Launcher CPU and memory include pod overhead. Short history accumulates while viewing the guest. Historical resource usage opens the existing UID-bound pod history, which requires configured Prometheus access and suitable metrics. Missing observations do not mean zero. See [observability](observability.md) and [console access](connections.md).

## Deployment

No additional controller, database or RBAC grant is required. Only the dedicated console document permits same-origin framing. The rest of the application retains its existing framing policy. A reverse proxy that independently blocks all frames may require a path-specific exception for the viewer. Separate-window access remains available.

## Working from a phone

Use **More** for API access, VM pools, Explorer, Saved views and Inspector.
The plus button opens VM creation. Filters and Layout remain beside search.
Choose the copy icon to copy one address, or select the additional address
count to see all reported interfaces. A single long address has a **Full**
action. Several interfaces can report the same address. The count includes
each distinct address once. The displayed address is a convenience, not a
connectivity check.
