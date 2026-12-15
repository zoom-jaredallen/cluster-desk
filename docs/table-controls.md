# Finding resources in Cluster Desk

Hover, focus or press and hold a toolbar icon to see what it does. Use the filter icon to narrow the list, the columns icon for table settings, and the left and right arrows to move between pages.

## Search and narrow the list

Type one or more words in the search box. Each word must match somewhere in the same row. Matching ignores case. For example, `running amd64` finds running VMs with an AMD64 guest or host. Use **Host architecture** to select where a VM is actually running.

Combine search with the filters beside it. On Virtual machines, choose **Filters** to see architecture, host and status. The status shortcuts show counts across the current inventory group. **Other** includes every state except Running and Stopped. Available filters depend on the view, such as node, architecture, phase, storage class, workload kind, status or access. **Clear filters** clears the search and filters together, keeping the current ordering. Search runs over the loaded inventory in your current scope. It never requests Secret values.

## Order and page through results

- Select a column heading to sort. Select it again to reverse the order. The arrow shows which column is active. Keyboard users can focus the heading button and press Enter or Space.
- On narrow screens, choose the column and direction from the order menu. Each resource shows its fields underneath its name.
- Capacities sort by size across units. Hover over a disk capacity for the original Kubernetes quantity. Missing measurements sort last in either direction.
- Filtering and sorting happen before pagination. Long inventories default to **Fit to screen**. The row count adjusts to the available height. Choose 10, 25, 50 or 100 under **Rows per page** for a fixed count. Taller rows scroll inside the table. Short lists stay together. The dashboard host table includes nodes beyond the initial ten. Each dashboard table has independent controls.

## Adjust the view

Select **Layout** on a resource table to set compact rows, visible columns, their order and minimum widths. Where available, **Group rows by** keeps matching resources together. A group can span several pages. The first column and essential identifiers stay visible. **Reset view** restores the default layout and clears the table filters and ordering.

The browser remembers presentation settings separately for each inventory, cluster and login. VM column visibility and density also use the existing profile when available. Explicit link settings take precedence. On Virtual machines, **Explorer** opens the optional namespace or host tree. **Saved views** saves a named VM search including its scope, grouping, sorting and visible columns.

## Work with a selection

A row checkbox selects one resource. The header checkbox selects visible rows on the current page, up to 50. Selections survive ordinary filtering and paging. A star changes a favourite. Bulk favourites affect selected rows on the current page.

In Virtual machines, **Show selected** lists the exact targets and lets you remove individual guests. Power reviews exclude off-page selections by default. Include them explicitly only after checking every target. The final button names the eligible count. Deleted or replaced guests need a new selection. Delete remains a single-VM review.

The VM, disk, host and module inventory links retain search, filters, order and page size on reload. Treat those URLs as potentially sensitive if they contain resource names. Dashboard and Activity searches stay local to their view.

Activity opens with the newest requests first. Filter by outcome, search by resource or request ID, or change ordering. Expand **Request details** for the original route and identifier.

## Move between checks and resources

On the dashboard, select a highlighted host to inspect its current CPU or
memory reading. **Resource checks** lets you change the threshold, see
missing samples and check the rest of the affected hosts. The warning uses
current readings. A single high reading does not establish a persistent
capacity problem. Session charts appear after the second sample and clear
on reload. Use **Open resource history** when historical monitoring is enabled.

In a disk, workload or node workspace, use the breadcrumb link above the resource
name to return to the inventory with its query and namespace intact.
