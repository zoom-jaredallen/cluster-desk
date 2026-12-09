# Container workloads

Open **Workloads** and choose a namespace. Managed inventory combines separate reads in the configured namespaces. Use the type filter or search to narrow the table. The inventory refreshes every 15 seconds outside the creation and scope drawers. Selecting a row opens the workload workspace. The **Workloads** breadcrumb restores your filters. The link includes the resource kind, namespace and UID when available, so a replacement with a different UID needs a fresh selection. An accepted change can still fail scheduling, admission on child objects, image pull or readiness. Check the resulting controller and Pods.

Open the relevant action to edit the workload. A rejected input stays in the drawer for correction. If the underlying review changes, check the current object before submitting again. Pod workspaces link to logs, resource history and scheduling diagnostics where available. Supported controllers link to rollout and recovery tools.

## Create and operate

Choose **Create workload**, the namespace, kind and image. Prefer a digest with both Linux architectures or choose ARM64 or AMD64 to match the image. Optional node pinning checks the node identity and scheduling taints. Review tolerations carefully. A DaemonSet can otherwise run on every eligible node. A container port alone does not publish a Service.

The form creates one regular container with optional arguments, port and CPU/memory limits. Automatic service account token mounting is disabled. Keep credentials out of arguments. Use [advanced container settings](platform.md#advanced-container-settings) for mounts, probes, environment references and sidecars. Keep custom scheduling in the source manifest. Existing multi-container templates support individual regular container image updates where Kubernetes permits them.

| Kind | Operations beyond creation and deletion |
| --- | --- |
| Deployment | Scale including zero, pause or resume, restart, change image, restore a retained ReplicaSet template |
| StatefulSet | Supply an existing governing Service, scale, restart, change image |
| DaemonSet | Restart, change image |
| Job | Suspend or resume unfinished work |
| CronJob | Suspend or resume scheduling, edit a five-field schedule, change future images, run an independent Job immediately |
| Standalone Pod | Inspect status, read logs and open a terminal when eligible |

Use [Rollouts](rollouts.md) for reviewed restarts and rollback. A Deployment rollback replaces the **entire Pod template**, including configuration references. It leaves replica count and persistent data alone. Restart changes the Pod template. OnDelete strategies still require separate Pod replacement. Suspension can terminate active Job Pods. Suspending a CronJob leaves running Jobs alone. Check missed schedules before resuming. Review PVC retention before scaling or deleting a StatefulSet.

Changes check object identity and version. Refresh and review again on conflict. Deletion requires the exact name and runs in the background. Edit controller-owned objects through their owner. Recognized Flux, Argo CD and Helm markers also block direct changes. Unmarked managed resources can still be reconciled externally. Keep their source of truth up to date.

## Access

Enable writes explicitly. In managed mode only administrators in configured namespaces can change workloads, read Pod logs or open terminals. Direct sessions use the caller's Kubernetes permissions. Grant only the needed rows through namespace RoleBindings.

| API | Resources | Verbs |
| --- | --- | --- |
| core | pods | get, list, create, delete |
| core | pods/log | get |
| core | pods/exec | get, create |
| apps | deployments, statefulsets, daemonsets | get, list, create, patch, delete |
| apps | replicasets | get and list for rollback |
| apps | controllerrevisions | list for StatefulSet and DaemonSet history |
| batch | jobs, cronjobs | get, list, create, patch, delete |

Allow SelfSubjectAccessReview creation. Optional node review needs get on nodes. Workload access is powerful even without direct Secret reads. Images, logs and shells can access data and permissions mounted in Pods. Use trusted administrators, admission controls, quotas and separate namespaces. Omit exec permissions where shells are inappropriate.

Select a Pod to request bounded current or previous container logs. Live reads stop at 45 seconds or 128 KiB. Local mode uses kubectl proxy, which blocks Pod exec. Use an in-cluster installation for terminals. Terminals require a running regular container with /bin/sh, Kubernetes WebSocket v5 support and ingress upgrades. Host namespaces, host mounts, VM launchers and privileged targets are excluded. One-use tickets bind the caller, Pod and container instance. Two terminals per process are allowed. Idle sessions expire after two minutes and all sessions after ten. Close the drawer to disconnect.

## Repeat the lifecycle check

Build the app with web assets. Run `python3 scripts/e2e/workloads.py --help`. Supply a disposable existing namespace, two explicit Linux nodes, a multi-platform BusyBox digest and a kubeconfig authorized there. The suite creates a temporary headless Service and all six kinds, checks transitions and removes recorded fixture identities. Inspect the printed names and UIDs if interrupted.
