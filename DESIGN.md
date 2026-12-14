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

<!-- impeccable:design-map -->
Name: Cluster Desk
Colors: primary #0877a5, navigation #112e42, text #183246, muted #536c7c, border #d9e4ea, background #f3f6f8, surface #ffffff
Fonts: -apple-system (body)
Type sizes: body 14px
Radius: control 6px
Map: PRODUCT.md
Map: web/src/style.css
Map: web/src/components.tsx
Map: web/src/resource-table.tsx
Map: docs/table-controls.md
Full: .impeccable/design-full.md (read a section when you need its detail)

## Inventory and workspace rules

Use the shared resource table and its density preferences. Keep identifiers
and status legible when values are long. Show one useful value and an
explicit way to inspect the remainder of a collection. Preserve the entire
value for search and copy. Keep touch actions reachable at 320 and 390 px.
Use Layout for table presentation and Saved views for named queries.
Resource workspaces should return to the same filtered inventory. Surface
current threshold exceptions before optional charts. Distinguish missing
data from a high reading and session observations from stored history.

## Adaptive workspaces

Use the available panel width for tables. Resource cards take over at
610 CSS pixels, or 840 for VM inventory. Preserve sorting, selection and
filter state across transitions. Keep Activity filters directly accessible.
Phone catalogue tables group ordering and secondary filters under Filters.
Use the same components in the local developer preview and installed viewers.

Bound page gutters independently of viewport width. Keep explanatory text
readable while letting inventories and independent panels use the remaining
space. The VM explorer and inspector list are adjustable from 1440 pixels.
At 1920 pixels a single selected VM can show a summary from the current
inventory. Match its UID and avoid extra reads on resize or selection.

Check 320, 390, 430, 768, 1024, 1366, 1440, 1920, 2560, 3440, 3840 and
5120 CSS pixels, plus 2560 at double pixel density. Include both themes,
touch, keyboard traversal, browser zoom, long names, empty and large lists.
Check the first actionable row, horizontal overflow, focus above Recent
tasks and access to drawer footers. Keep warnings visible.
