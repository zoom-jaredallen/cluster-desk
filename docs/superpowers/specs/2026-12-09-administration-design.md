# Cluster Desk administration redesign

**Design for review · RC34 proposal · 9 December 2026**

Baseline is RC31, release commit `52f0fe9`. RC34 is a working milestone name. The changes can follow RC31 without waiting for the placement or backup milestones. This document proposes product behaviour. The accompanying offline prototype uses fictional data and abbreviated forms. It has no Kubernetes or Git connection.

## The decision

Use one collapsible navy sidebar, a persistent context bar and full-width resource pages. Keep the inventory tree available as a grouping choice. A VM, disk, workload or certificate gets its own address and related resources link directly to one another. A short edit opens beside the resource. Closing it returns focus to the action that opened it.

A solo administrator should be able to find a guest, inspect its disk, change a supported setting and return to the same filtered list without losing context. On a phone the name, status, scope and available actions remain legible. On a small K3s installation the console still works without metrics, KubeVirt, Flux, Longhorn or additional controllers.

### Alternatives considered

| Approach | Benefit | Cost |
| --- | --- | --- |
| Retain the current shell and polish individual pages | Small initial diff | Every new module still implements its own navigation and return behaviour |
| **One sidebar and shared resource pages** | Familiar Portainer colours, more space for work, consistent cross-module journeys | Needs route adapters and careful state migration |
| Permanent inventory tree alongside the sidebar | Fast movement among sibling VMs on wide screens | Crowds detail pages and scales poorly across hundreds of namespaces |

The second approach is the recommendation. Allow grouping in the table and retain the optional VM tree for operators who prefer it. Never remove a current operation solely to simplify a preview.

## What changes from RC31

RC31 already has VM breadcrumbs, tabs, power icons, favourites, saved VM views, namespace selection, table utilities and profile storage. The biggest cost is that these behaviours vary across pages. The selected design extends them across the application.

| Area | Proposed behaviour |
| --- | --- |
| Breadcrumbs | Every normal route uses linked cluster, section or inventory, resource and current tab. Include the resource namespace when scope alone is ambiguous. Keep the final item as text. On phones collapse intermediate links behind a labelled menu. |
| Global search | Cmd+K and Ctrl+K, plus a visible button. Search pages, supported resources and actions. Show namespace, kind and status beside duplicate names. Open the resource or its review. Enter never executes a write from search. |
| Favourites and recent | Star pages, saved views or individual resources. Provide dedicated lists, optional sidebar shortcuts and empty search suggestions. Deduplicate by identity. Include Clear recent and an opt-out. |
| Context | Show the configured cluster identity and the selected namespace everywhere. A searchable picker replaces long namespace lists. Label cluster-wide pages explicitly and retain the last namespaced context when leaving them. |
| Toolbars | Reuse Lucide and extend `ToolButton`. Icon controls have an accessible name, hover and focus help, a disabled reason and an equivalent labelled touch action. Separate Delete from lifecycle controls. |
| Workspaces | Complex resources open as full pages. Link consumers, owners, storage, placement, related events and conditions. Put edits next to the relevant value. |
| Drawers | One short creation, edit or review task at a time. Keep input after recoverable errors. Use a full-page workflow for multi-step creation, rules, restoration and certificate setup. Preserve the RC31 creation controls and shortcuts during migration. |
| Direct administration | Selecting an existing disk opens its workspace. Expand, attach, clone and review the PVC there when supported. Remove redundant intermediate management buttons. Keep the required review for risky mutations. |
| Appearance | Light, Dark and System in the header and Settings. Apply before first paint where possible. Follow OS changes in System mode. Keep console pixels and terminal palettes independently controllable. |
| Tables | Remember visible columns, ordering, widths, page size, grouping and density per inventory. Provide Reset view. Keep identity and status visible. Retain search, filters, scroll and focus when returning. |
| Selection | A shared selection bar appears after the first selection. Show counts inside and outside the current view. Review eligible and skipped items individually. Track outcomes through Activity. |

## Navigation inventory

The prototype shows a representative subset. The release must account for every registered route, extension and existing entry point.

| Sidebar group | Destinations and related pages |
| --- | --- |
| Workspace | Overview, Favourites, Recent, Activity |
| Compute | Virtual machines, VM pools, templates, workloads, rollouts, nodes, SSH keys |
| Storage | Disks and images, volumes and claims, storage classes, snapshots, Longhorn |
| Networking | Virtual networks, Services, load balancers, Ingress, DNS, security groups, certificates and issuers |
| Applications | Helm releases, ConfigMaps, Secrets, GitOps, drift |
| Observability | Resource history, logs, scheduling and events |
| Administration | Namespaces, quotas and limits, marketplace, extensions, settings, access and integrations |

Preserve existing tabs and nested destinations when they make sense. A sidebar item can deep-link to an existing workspace tab. Each destination has one canonical parent. Register enabled module viewers under Extensions and expose them in search. Hide modules disabled for the session. If discovery is partial, show why. Do not invent services, additional clusters or permissions.

## Interaction contracts

### Location and return

- Introduce a typed destination registry around `web/src/main.tsx`. Each descriptor defines a stable ID, label, icon, parent, feature and access predicates, scope type, URL parser and builder, lazy page and optional search provider. Breadcrumbs, sidebar and search consume the same descriptors.
- Adapt `vm-route.ts`, `group-route.ts` and the existing certificate, DNS, diagnostics and storage navigation helpers. Keep existing hash URLs, tab parameters, console bookmarks, namespace links and external deep links working. Do not rewrite identity-bearing parameters to names alone. Reject external return URLs.
- Use the explicit URL first, then a valid personal scope, then the permitted default. Distinguish an explicitly all-namespace link from an omitted scope. Never silently broaden a restricted or expired scope. Show a scope change before navigating to an out-of-scope favourite. Require a decision before discarding unsaved edits.
- Keep a list snapshot in the browser history entry with filters, page, sort, scroll and triggering row identity. Browser Back restores the actual prior page. A breadcrumb returns to that inventory's last valid list, including after visiting another resource type. If a row vanished, focus the inventory heading and explain. Reloaded links recover the URL state even when history is absent.
- Bind all resource operations to cluster, API group, kind, namespace, name and UID. Recheck resource version and ownership on submission. A deleted and recreated name needs a fresh selection.
- Cluster Desk currently connects to one configured cluster. Show its configured display name and a stable opaque deployment identity. Do not expose kubeconfig details. A future multi-cluster router is outside this milestone.

### Search, favourites and privacy

- Rank an exact name above a prefix, then token matches. Boost valid favourites and recent hits within the same tier. Group resources, navigation and safe action entry points. Support kind and namespace filters. Distinguish loading, no results, partial access, timeout and unavailable provider.
- Search visible client inventory and route metadata immediately. Fetch missing kinds only on demand using bounded, cancellable queries. Start with VMs, disks, nodes, workloads, namespaces and certificates. Add remaining supported providers with the module migrations. Announce coverage and truncation. Do not claim exhaustive search when only a loaded page was checked.
- Use existing authorised Go clients and effective session identity. Return minimal metadata. Never search Secret values, manifests, log bodies, console history, credentials or arbitrary annotations. Do not grant new cluster-wide list access for convenience. Only expose Secret metadata through the existing authorised inventory where supported.
- Index nothing across users. Cancel pending queries and purge stale results on identity, capability or scope change. Validate a favourite again before showing its name after permissions change. Keep up to 20 recent resource identities by default per tab in session storage. Clear on logout. Disable recent persistence for shared identities. Never persist query text in recent items.
- Extend `DeskProfile` and `desk-profile.tsx` with optional, versioned fields. Keep existing favourites and the 100-entry limit. Resolve legacy links through the registry. Avoid echoing stale object data when lookups fail. Preserve console settings. Use the existing profile revision check. Reapply only independent changes after a conflict, otherwise ask the user to reload the view.
- Map an existing explicit dark preference to Light or Dark, and respect the existing density and VM column settings. New profiles default to System. Do not overwrite unrelated profile data or conflate an omitted legacy value with a deliberate choice. If profile storage is unavailable, keep changes in session memory and explain the limitation. On shared Basic Auth identities use device-local display settings and session-only recent history. Never imply individual privacy for a shared login.
- On a shared login, default **new resource favourites, saved searches and recent items** to this tab. Persist only non-sensitive presentation choices on the device. Keep existing server-side favourites and views under **Shared with this login**, after access checks. Offer an explicit **Save for everyone using this login** action for a favourite or view, with a warning about resource names and filters. Never copy old entries into private history or silently delete them. Clear tab data on identity change, logout and expiry. Treat an identity as shared when the deployment cannot assert that it represents one person. The offline prototype uses one fictional operator and browser storage so reviewers can try reloads.

### Tables, actions and safety

- Extend `resource-table.tsx`, `useRows`, `RowTable` and the VM selection and task patterns. Use stable column keys. Persist presentation settings per identity, cluster and inventory. Explicit URLs override saved defaults. Ignore retired fields. Clamp widths and pages after a schema or result change.
- Header checkbox selects only visible eligible rows on this page. Show the indeterminate state. Keep selections across paging and ordinary filtering with a visible hidden count. Provide Show selected and Clear. Clear selection on namespace, identity or cluster changes. Never imply all matching server pages were selected.
- Offer supported actions only. Ineligible controls explain the reason. A mixed selection review lists every namespace, resource and action, skips unsupported or Git-managed writes, and names the exact eligible count on the confirmation button. A separate Git review handles supported Flux changes. Unknown ownership is a blocker where ownership matters.
- Reuse existing server-side guards and task tracking. Limit initial bulk writes to already supported VM power actions. Add multi-select for non-mutating collection actions such as favourites. Introduce other bulk writes only after per-kind authorisation, bounded concurrency, per-item audit, conflict handling and partial failure tests. No generic bulk delete.
- Keep single deletion visible where supported. Review owner, affected disks, persistent state and retention. Preserve typed confirmation, server authorisation and identity checks. Show accepted, observed, failed, skipped and unknown outcomes distinctly. Never replay an ambiguous write automatically.
- Provide keyboard access to every action, labelled alternatives on touch, Escape dismissal, focus trapping and restoration, and clear loading and error announcements. Do not steal shortcuts from an active guest console, terminal, editor or input method composition. Support browser Back without losing edits silently.

### Visual system

Retain the cube mark, navy navigation, white work surfaces, restrained cyan accents and system typography. Define semantic light and dark tokens in `style.css` for canvas, surface, muted text, border, focus, selection, chart series and each status. Replace hard-coded colours across lazy modules, menus, native inputs, dialogs, charts, log viewers and empty states. Use a named status with each indicator. Highlight the current location and reserve red for destructive actions or actual errors.

Use a 230 px desktop sidebar, optional 68 px rail and one context bar. Start with comfortable rows around 60 px and compact rows around 44 px. Keep a single main action per page. On narrow screens switch to labelled rows and full-height editing sheets. Provide touch targets around 44 px, visible focus, reduced motion, readable names at 200% zoom and WCAG 2.2 AA contrast. Support forced colours. Never show invented data when guest telemetry, IP or placement is unavailable. Distinguish launcher utilisation from guest utilisation and identify the measurement window.

## Delivery sequence

| Slice | Work | Exit condition |
| --- | --- | --- |
| 1. Route audit and shell | Inventory all routes and permission modes. Add registry, responsive sidebar, context bar, breadcrumbs, focus and legacy URL tests. Put the new shell behind a reversible switch. | Every enabled page is reachable. Old bookmarks, Back, scope and read-only sessions work. |
| 2. Preferences and search | Expand the profile contract, regenerate clients, migrate existing values, implement System theme, favourites, recent items and keyboard search. | Cross-session and revoked-access tests pass. No elevated permissions or additional service. |
| 3. Shared tables and actions | Extract the accessible toolbar. Add persistent table configuration, density, grouping, selection and aggregate reviews. | Keyboard, touch, 500-row paging and mixed eligibility pass. No silent cross-scope operation. |
| 4. VM and disk pilot | Migrate inventory and workspace pages. Add contextual disk actions. Keep current VM console, recovery, hardware, Git and boot flows. | From a filtered VM list, inspect an attached disk, review expansion, return to the same row, then inspect a mixed restart without changing a protected VM. |
| 5. Remaining modules | Apply the same contracts to containers, storage, networks, certificates, delivery, diagnostics, administration and extension viewers. Retire old entry points only after parity checks. | Route coverage report has no unexplained omissions. Test one successful change and one denied or stale change per writable family. |
| 6. Qualification | Review with Impeccable, test both architectures, measure resource use and rehearse rollback. | Publish only after explicit release direction, verified artifacts and a recorded migration and rollback result. |

### Acceptance and release evidence

1. Test route round trips for every descriptor, legacy hash links, long names, duplicate names in separate namespaces, refreshed UIDs, closed tabs, unsupported routes and disabled features.
2. Test no access, partial visibility, viewer, administrator, shared login and caller-token sessions. Revoke access while search is open. Confirm stale results, cached names, selections and action tickets cannot be reused.
3. Exercise 500 resources, 300 namespaces, empty lists, failed discovery, filtered selections across pages and a concurrent ownership change. Confirm stale responses cannot change the new scope. Test profile revision conflicts, old profile import and downgrade without data loss.
4. Test Chromium and WebKit at 1440, 1024, 390 and 320 CSS pixels, keyboard-only use, screen reader announcements, 200% zoom, reduced motion, OS theme changes and forced colours. Include screenshots of an error, a disabled action and partial completion. Check floating overlays and console key forwarding separately.
5. Compare against RC31 on the same hardware. Target local palette results within 100 ms at 500 loaded resources. Debounce remote requests around 200 ms, cap concurrent providers at three, cancel on close and mark partial results. Measure bundle size, idle memory, request count and time to first useful inventory. Require an explanation for regressions above 10%. Keep optional pages lazy. No permanent cluster-wide index or additional controller.
6. Run the repository contract, Go, browser, chart, compatibility and native release checks. Verify stock container-only K3s, the mixed lab and a resource-constrained ARM host separately. Use disposable resources only. Recheck the original workload inventory and grants. Follow the existing release and Flux runbooks for any authorised deployment.
7. Keep old route readers and compatible profile fields for one release. Verify an older binary can read the new data before rollout. If it cannot, disable new persistence until a tested export and downgrade path exists. Roll back the shell switch first. Revert pinned chart and image together if needed.

## Review walkthrough

1. In Virtual machines select **zoom-node-01**, **sbc-edge-01** and **windows-admin**. Review Restart. The Flux-owned guest is skipped. Confirm the simulation and inspect Activity.
2. Press Cmd+K or Ctrl+K, find **zoom-node-01**, open its disk and expand the sample claim. Use Back to return.
3. Choose the **development** namespace. Group by namespace, change density in View, hide Memory, switch appearance and reload.
4. Return to **All namespaces** and open **edge-gateway** in the VM list. Inspect the state volume warning and try the simulated repair.
5. Open a stopped guest and review its deletion. Check Settings to restore the original examples.

The prototype covers representative interactions. A single connected cluster, selected navigation entries, shortened creation forms, local browser preferences and synthetic metrics are deliberate simplifications. Real authentication, reconciliation, backend writes, exhaustive module coverage and production accessibility qualification belong to implementation.


## Prototype verification

The review file is **cluster-desk.html**. Open it locally in a browser. Use **Settings → Restore sample data** to reset it. No service, login or installation is required.

The Browser plugin was unavailable. The walkthrough used Playwright with Chromium on the standalone file. The following checks passed. This evidence applies to the prototype only.

| Check | Observation |
| --- | --- |
| Page identity and rendering | Virtual machines opened with ten sample guests. Desktop, tablet and phone screenshots rendered without a blank page or error overlay. |
| Search and navigation | Both keyboard shortcuts opened search. Enter opened the guest. Its Disks tab linked to a claim. Back returned to the guest. |
| Actions and review | Mixed restart showed two eligible guests and one skipped Flux guest. Activity recorded the skip. The mock delete rejected a mismatched name. |
| Personalisation | Namespace choice, grouping, compact density, hidden columns, favourites and theme survived navigation or reload. System followed a simulated OS change. |
| Responsive behaviour | Checked 1440, 1024, 390 and 320 CSS pixel widths. No document-level horizontal overflow appeared. At tablet width the table can scroll independently. At the narrowest width breadcrumb segments truncate. Replace intermediate segments with the planned overflow menu in production. |
| Runtime | No page exceptions, browser console errors or external requests during the scripted walkthrough. |

The production pass still needs actual permission and identity changes, retries against Kubernetes, cross-browser and assistive technology checks, and measurements on constrained hardware. Keep the current application and Flux release unchanged during review.
