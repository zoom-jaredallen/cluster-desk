# Finding resources in Cluster Desk

## Search and narrow the list

Type one or more words in the search box. Each word must match somewhere in the same row. Matching ignores case. For example, `running amd64` finds running VMs with an AMD64 guest or host. Use **Host architecture** to select where a VM is actually running.

Combine search with the filters beside it. Available filters depend on the view, such as node, architecture, phase, storage class, workload kind, status or access. **Clear filters** clears the search and filters together, keeping the current ordering. Search runs over the loaded inventory in your current scope. It never requests Secret values.

## Order and page through results

- Select a column heading to sort. Select it again to reverse the order. The arrow shows which column is active. Keyboard users can focus the heading button and press Enter or Space.
- On narrow screens, choose the column and direction from the order menu. Each resource shows its fields underneath its name.
- Capacities sort by size across units. Hover over a disk capacity for the original Kubernetes quantity. Missing measurements sort last in either direction.
- Filtering and sorting happen before pagination. Larger tables offer 10, 25, 50 or 100 rows per page. The dashboard host table includes nodes beyond the initial ten. Each dashboard table has independent controls.
- VM selections follow resource identity across ordering, filtering and pages. Review the full selection before a bulk action.

The VM, disk, host and module inventory links retain search, filters, order and page size on reload. Treat those URLs as potentially sensitive if they contain resource names. Dashboard, administration and Activity controls stay local to their view.

Activity opens with the newest requests first. Filter by outcome, search by resource or request ID, or change ordering. Expand **Request details** for the original route and identifier.
