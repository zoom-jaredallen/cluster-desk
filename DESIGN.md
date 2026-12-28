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

## Design review

For a significant new workflow or redesign, establish the operator's task and
the decision that needs design review. A small correction to an approved
interaction can use a focused before-and-after check. Follow the
[Marketplace review requirements](docs/development/app-marketplace.md#design-review-for-every-ui-change)
for Marketplace UI work, including changes to shared controls there.

1. **Agree on the brief.** Capture the current journey, common fixture data,
   success criteria and a realistic failure. Record any surfaces to preserve.
2. **Build three click-throughs with Impeccable.** Vary how the operator
   finds the target, makes a decision and recovers. Use the same task, real
   controls, synthetic data and both themes. Provide a comparison page with
   links, reset and a short task script. Each path must support Back, Cancel,
   correction and verification without live writes.
3. **Critique the rendered results.** Assess each independently with
   Impeccable and Keynote Critique before comparing them. Where did the
   operator hesitate? What can be removed? Could someone misread the target,
   consequences or result? Record the observation, severity, fix and retest.
   Identify any unavailable tool or untested path explicitly.
4. **Recommend and select.** Present the three working links, trade-offs,
   remaining risks and a recommendation. Record the owner's choice and
   requested changes before implementing the production interaction. Reuse a
   recorded choice within its approved scope.
5. **Verify the implementation.** Repeat the task and both critiques on the
   integrated build. Inspect phone and desktop screenshots in light and dark,
   keyboard navigation, error recovery, console errors and failed requests.
   Resolve blockers, retest and link the evidence from the feature brief.

The [Apps comparison](docs/development/apps-redesign/README.md) illustrates
the prototype format. Existing decisions apply to their specific workflows.

The owner selected [A for Clusters and D for recovery](docs/development/multi-cluster-management/README.md).
Keep Clusters as the first tab. Compare installation identity, health and
capacity in one table, then inspect the selected application. Anchor a
recovery to the destination, verify the served version and require a separate
review to restore a previous image.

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

## Guided setup and advanced editors

Start with the decision the operator must make. Show the target, the recommended
settings, material consequences and one clear next action. Keep optional detail
within reach. Remove repeated summaries, unchanged comparisons, instructional
captions on familiar controls and labels that describe the implementation.
Keep warnings about ownership, privileges, external access and data loss visible
before confirmation. Make Review and the final write separate actions.

- Align section titles, control labels, baselines and actions to a shared grid.
  Use the existing type scale, theme tokens, focus ring and stroke icons.
  Pair each heading with its content. Reserve link styling for navigation.
- Use a named button with a consistent chevron and announced expanded state
  for optional sections. Style native disclosures to match. Avoid default
  triangle markers and link-like headings. Use tabs for peer views of one
  document and support arrow keys, Home, End and visible keyboard focus.
- Put human messages in the interface font near the affected field. Reserve
  monospace for machine identifiers, commands and code. Identify the line,
  explain the correction and keep the draft in place. Hide stale output and
  explain any unavailable preview beside its control. Never display an error
  paragraph inside an empty code block.
- For YAML or JSON, provide indentation, syntax colors with adequate contrast
  in both themes, line numbers, find, copy, expand, formatting and a deliberate
  reset. Preserve comments and unrelated settings. Mark read-only views in
  their toolbar. Align paired editors by header, first line and viewport.
  Stack or switch panes on narrow screens. Identify edits by key and text
  as well as color. Separate editor actions from simulation and test tools.
- On phones make the primary action reachable without obscuring fields,
  warnings or focus. Verify long lines, keyboard-only recovery, zoom and
  both themes. Inspect actual screenshots for spacing and hierarchy.
  Passing automated accessibility checks alone cannot verify visual quality.

### Marketplace

Preserve the illustrated Discover home, navigation, theme and return state.
Compare the [twelve Discover captures](docs/development/performance-budgets.md#discover-regression-check)
when changing the shell, shared components or Marketplace. Preserve search,
filters, scroll and focus on return.
Begin setup on the application detail surface. Show an approved local project
icon or fallback, name, up to two sentences and the direct official website.
Default the release name and namespace without a typing challenge. Distinguish
chart and app versions. For new installs select the newest verified compatible
stable chart. Identify newer upstream releases and explain ineligibility.

Use Design A’s guided settings first. Keep **Helm values**, **Chart defaults**
and **Manifest preview** in an optional workspace. Only the user’s values are
editable. Keep a single validated draft shared with the form. Show meaningful
changes and locked settings in review. Invalid input blocks review and keeps
the correction visible. Preserve the existing release pin during maintenance.

### Workspace Apps

Keep the launcher distinct from Marketplace administration. Use Design A's
stable groups and recently used section. Show every visible installation,
including services without a browser destination. Open only a verified URL.
Otherwise offer guided access where supported or the relevant installation
and status. Count unique matches across repeated tiles. Keep approved icons
fully visible at their original aspect ratio in both themes.
