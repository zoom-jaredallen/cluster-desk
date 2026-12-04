# Interface review for 1.5 RC4

The review covered the 15 destinations visible to a cluster administrator, including the dashboard, infrastructure, VM tools, application resources, add-ons and activity. The priority was keeping common decisions easy to find as the cluster grows.

| Observation | Change |
| --- | --- |
| Unrelated pages accumulated under Modules. Optional links changed where the section headings appeared. | Group destinations by Cluster, Virtualization, Applications and Services. Keep the signed-in account visible while the navigation scrolls. |
| Helm, ConfigMaps and Secrets had their own namespace field. A restricted account could land on its first permitted namespace without choosing it. | Use the header picker and URL across these pages. Ask for a target before loading a namespaced management list. Keep the target explicit in change reviews. |
| Every directory row repeated the same access text for a cluster-wide administrator. | Show the access column and filter only when grants vary by namespace. Keep the access explanation inside the namespace workspace. |
| Long workload details split short labels across lines. Large filter menus were difficult to scan. | Reserve space for kind and status. Show two lines of detail, search the full text and keep it in the resource drawer. Above 20 choices, offer a searchable filter with ten results per page. |
| Empty libraries showed inactive table controls. Primary actions appeared at different heights. | Put creation actions in the page header and show a short empty state. Keep filters available when a query returns zero matches. |
| Large sets of assignments, network attachments and rollout namespaces could fill a drawer. | Show a count and expandable list above three entries. Keep individual resource changes available for review. |
| Raw API paths obscured the purpose of activity entries. | Show the operation when recorded. Use a neutral request label when the exact action is unknown. Keep routes and request IDs searchable and available in details. |
| Dashboard totals were hard to compare at a glance. | Show utilization percentages, use TiB for large requested storage totals and identify single readings while history accumulates. |

## Verification boundaries

Browser fixtures exercise restricted and cluster-wide access, navigation history, narrow screens, long names and large inventories. The live review uses existing data and avoids submitting workload changes. Namespace filtering never grants permission. The server and Kubernetes continue to authorize operations. Helm releases, ConfigMaps and Secrets still require a single target namespace.

For future pages, use the shared header actions, inventory table and scope picker. Keep the resource name, namespace, state and any review warnings visible. Preserve exact identifiers in details so operators can diagnose a problem without guessing from abbreviated text.
