---
name: Cluster Desk
description: Compact K3s administration for mixed architecture labs
colors:
  primary: "#0877a5"
  navigation: "#112e42"
  text: "#183246"
  muted: "#536c7c"
  border: "#d9e4ea"
  background: "#f3f6f8"
  surface: "#ffffff"
typography:
  body:
    fontFamily: "-apple-system, BlinkMacSystemFont, Segoe UI, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.45
    letterSpacing: normal
rounded:
  control: "6px"
---
# Cluster Desk

## Overview

Design for operation. The operator should find a resource, understand what it depends on and act without losing their place. Follow [product context](../PRODUCT.md). The implementation lives in [shared styles](../web/src/style.css) and [components](../web/src/components.tsx).

## Colors

Use navy navigation, pale backgrounds, white work surfaces and blue actions. Reuse CSS variables. Give every status a text label. Reserve warning and destructive styles for actual risk.

## Typography

Use the system stack and existing hierarchy. Keep names readable and copyable. Let long DNS names wrap. Use monospace for commands, manifests and machine identifiers where helpful.

## Layout

Keep the sidebar stable. Use linked breadcrumbs and a searchable namespace picker. Preserve scope, filters, ordering and return location across detail navigation. Use a full page with tabs for related inventories, rules, history and diagnostics. Use a drawer for a focused change. Align primary actions through PageActions. Keep one clear primary action per task.

## Elevation & Depth

Use spacing and fine borders for grouping. Reserve overlays for focused interactions. Avoid nested drawers and decorative dashboard cards.

## Shapes

Use the shared control radius, padding and focus ring. Match adjacent button heights and align actions across tables.

## Components

- Reuse [RowTable and useRows](../web/src/resource-table.tsx) for searchable, sortable, filterable inventories. Follow [table conventions](../docs/table-controls.md). Show counts and searchable choices for large collections.
- Distinguish unavailable APIs, denied access, unknown health, partial data, loading, no resources and no filter results. Give a recovery action when possible.
- Show resource identity, affected dependants and exposure changes before confirmation. Preserve input on recoverable failure. Re-read after a conflict. Show pending reconciliation separately from health.
- Keep keyboard focus visible. Label icon controls, restore focus after drawers close, announce errors and support reduced motion. Target WCAG 2.2 AA contrast. Check keyboard-only navigation and 200% zoom.
- At phone width keep identity, status and actions accessible. Move secondary detail into the workspace. Confine unavoidable horizontal scrolling to the table.

## Do's and Don'ts

Use realistic mixed-architecture fixtures, long names and 500-row inventories. Check desktop and phone layouts in Chromium. Capture the main journey and a failure state without private data. Avoid walls of namespace names, raw API errors as instructions, hover-only actions and custom controls that duplicate existing ones.


## Appearance and scope

Use the semantic tokens in the shared stylesheet for light, dark and system themes. Check compact and comfortable rows at narrow widths. Keep selection, disabled actions and keyboard focus distinct in both palettes.

Apply the same scope and access checks to search, favourites, recent items and direct links. Preserve the operator’s filters on return. Keep resource history in the current tab and separate display preferences by cluster and operator.
