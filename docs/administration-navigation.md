# Navigating Cluster Desk

The sidebar groups enabled pages by task. Set the chart value `clusterName` to a display label for the connected cluster. The browser hostname appears when no label is set. Selecting a namespace narrows inventory reads. The selected scope travels with links and the tab remembers it when reopening the root URL. Kubernetes permissions continue to apply.

Press **Cmd+K** or **Ctrl+K** to find a page, supported resource or creation form. Enter opens the highlighted result. Use the section filter or include a namespace in the search text to distinguish duplicate names. Search uses authorised VM, disk, host, workload, certificate, claim and namespace inventories. A partial result can reflect an unavailable controller or missing list permissions. Search does not index Secret values, console input or logs.

Use the star to save a page, filtered view or resource. Recent holds up to 20 resource links in this tab. Clearing or disabling it leaves favourites in place. On shared proxy logins, favourites and VM views default to this tab. **Shared with this login** switches to the account list. Anyone using that login can see saved names and filters. Changing lists does not copy existing entries.

Open a disk, workload or host by selecting its name. The breadcrumb leads back to inventory. A replacement with a different UID requires a new selection. The host inventory identifies nodes by name. Check the current node before any maintenance review.

[Table controls](table-controls.md) cover density, column layout and selection. Workload, disk and host selections support saving visible rows. VM power actions require a separate eligibility review. Activity records administrative outcomes.

See [Themes and branding](appearance.md) to choose a personal theme or publish an installation default, logo and favicon.

## Upgrade from RC31

The account support introduced in RC32 upgrades application storage to schema 2 on first open. Take a recovery snapshot before upgrading. Keep the same user mapping, recovery secret, retained claim and HTTPS configuration. An RC31 binary cannot open the upgraded database. For rollback, stop the writer and restore the pre-upgrade volume into a separate claim before switching the older release to that claim. Preserve the upgraded claim for reconciliation. The new quickstart profile is optional and should remain unset for existing managed ingress installations.
