# Themes and branding for Cluster Desk

**Feature proposal · 18 December 2026 · Console and application platform maintainers**

Give administrators one place to publish a shared visual identity. Let each user choose an approved theme and a display mode. A change should follow the user from an inventory into a Marketplace app without losing their place, restarting a terminal or changing the cluster.

Allow **24–34 engineering days**, about **5–7 focused weeks for one engineer**. This includes eleven paired themes, an admin editor, approved choices, branding, migration, tests and documentation. The implementation can reuse most of the existing styling. Coverage, approval enforcement and recovery account for more work than the eleven palettes.

## Implementation notes

See the [operator guide](../appearance.md) for the shipped controls. The shared [preset list](../../internal/app/appearance-presets.json) feeds the Go server and both web builds. The editor saves resolved colors for each mode and a base preset. Reopening a theme starts from those colors. This keeps published themes stable when the color generator changes.

Run `npm test`, `npm run build` and `npm run build:developer` from `web`. Run `node --test --test-name-pattern='paired themes|withdrawal falls|serial console follows|proxy viewer uses|administration appearance' tests/browser.test.mjs` and `node --test tests/developer.test.mjs` there. From the repository root, run `CLUSTERDESK_BROWSER_TEST=1 go test ./internal/app -run Appearance -count=1` to include the browser publication journey against disposable storage. Use `CHROME_BIN` to select Chromium and optionally set `DESK_SCREENSHOTS` to an existing absolute output directory. The route matrix includes restricted and absent-provider states. It does not substitute for deployment checks of previously signed packages or live controllers.

## Product decisions

- Administrators alone create, edit, approve, unpublish and delete shared themes, choose the installation default and change branding. One authorized admin can review and publish. No second approver is assumed.
- Users choose **Follow default** or an approved theme and independently select **System**, **Light** or **Dark**. System follows the device, including changes while the app is open. An explicit mode survives theme changes. A user cannot supply colors, a logo or a private theme.
- Ship eleven immutable presets. I recommend initially approving all eleven with **Classic** as the default. An admin can restrict the list to one, including a custom theme. Always require one approved default. With one option, show its name and keep the mode control.
- Cover all Cluster Desk-managed UI, including sign-in, setup, compact and mobile layouts, every Marketplace workflow, installed viewers, signed workspaces and separate console windows. Stop at **Open application**, which [launches another site](../../web/src/application-workspace.tsx). Preserve guest pixels, application output, project artwork, signed package bytes and external identity-provider pages.
- The installation name, logo and favicon are independent of the selected theme. Keep Kubernetes names, ownership checks, API keys, CLI commands, product attribution and audit identifiers stable. For example, [namespace ownership](../../web/src/namespaces.tsx) compares a literal product name. Replacing every occurrence would break behavior.

## Recommended presets

![Eleven light and dark palette samples showing navigation, text, link and button colors](theme-pairs.svg)

Each row is one theme. The two hex values are **link colors**, deliberately separate from button fills. The [comparison sheet](theme-pairs.svg) contains the panel, navigation and button values. The examples show how an identical action would look across the set.

| Theme | Light link | Dark link | Character |
| --- | --- | --- | --- |
| Classic | `#076891` | `#78D3FF` | Preserve the familiar blue console on upgrade |
| Cobalt | `#244DB1` | `#A2C2FF` | Royal blue actions and cool panels |
| Lagoon | `#006960` | `#62E0D1` | Teal accents on sea glass |
| Forest | `#256337` | `#91DCA2` | Leaf green and moss |
| Olive | `#596214` | `#CBDD74` | Yellow green with muted neutrals |
| Ochre | `#874B04` | `#FFCA71` | Amber accents on warm parchment |
| Terracotta | `#9B4225` | `#FFA882` | Burnt orange and clay |
| Berry | `#993060` | `#FFA1D3` | Raspberry accents on blush |
| Iris | `#6542A7` | `#CAB0FF` | Violet accents on lavender |
| Neon Circuit | `#8B079E` | `#FF79E5` | Cyberpunk cyan controls, magenta links and violet surfaces |
| Graphite | `#363A40` | `#E3E5E8` | Neutral controls with color reserved for status and data |

**Neon Circuit** pairs electric cyan buttons (`#00EAF2` light, `#00F5FF` dark) with deep violet labels and a magenta link. Light mode uses an ice-lilac panel and a darker cyan button outline. Dark mode uses near-black violet. Reserve the neon highlights for actions and navigation. Skip glow, animated effects and bright body copy so dense logs, warnings and failures remain easy to read.

The sheet's 22 samples were checked numerically for navigation text, body text, links and button labels. The lowest text ratio is 5.01:1. Classic keeps the [current blue](../../web/src/style.css). Its dark button fill (`#086B94`) against the panel (`#182B3A`) measures 2.45:1, so the sample adds a light outline. These checks cover the illustrated pairs only. Hover, selection, focus, charts and actual page composition still need testing.

## Operator experience

**Settings → Preferences → Appearance** extends [My workspace](../../web/src/desk-settings.tsx). Show radio choices with a named light/dark swatch, selected indicator and default label. Keep the quick mode picker. Where [Settings is unavailable](../../web/src/desk-settings.tsx), offer the same approved choices from the header. A user can switch in place and return to the same filtered inventory, open drawer or installation draft. Show whether the choice follows the account, this browser or the current session.

**Settings → Appearance** is the proposed administration section. Use **Themes** and **Branding** tabs. Keep the existing [type, spacing and keyboard conventions](../../DESIGN.md).

1. **Choose a starting point.** The list shows name, paired preview, approval state and default. Select **Create theme** or **Duplicate**. Start with the current default. Editing a published custom theme opens a private working copy in the current tab. Cancel discards it without altering the live theme.
2. **Pick a color.** Enter a name and choose a primary color using a labeled native picker or paste a hex value. Generate both modes immediately. Offer optional navigation color and a surface tint, then independent mode overrides under **Fine-tune**. Pin status meanings and chart order. Give each override a reset. This avoids asking an operator to coordinate dozens of low-level values. [HTML color input](https://html.spec.whatwg.org/multipage/input.html#color-state-(type=color)) · [WAI form labels](https://www.w3.org/WAI/tutorials/forms/labels/)
3. **Check both modes.** Show a scoped preview with the actual navigation, a selected row, a Marketplace action, a warning, a chart and a focused field. On a phone, switch between Light and Dark previews above the action row. Keep editor controls on the last known good theme. For a failure, name the pair, show its ratio and offer **Use suggested color**. Never require dragging or identifying a hue.
4. **Review and publish.** Save a new theme as unapproved for later or approve it for everyone. Keep edits to an approved theme local until publication. Show changes to the default, list and sign-in appearance. Warn when existing users will fall back. Require a replacement before disabling the default. Publishing an edit updates the same stable ID. Deleting a custom theme retires its ID. Users who lose a choice follow the current default, retain mode and see a notice. Do not silently reselect an old choice after retirement.
5. **Brand the installation.** Set a display name, upload a logo and a separate square favicon. Preview expanded and collapsed navigation, sign-in and a browser tab in both modes. Fit the logo without stretching and use a neutral backing if needed. Keep the name accessible when truncated. Explicitly show what is visible before sign-in. Allow replacing or resetting each field and **Restore Cluster Desk branding** without losing themes.

## Why this fits the current code

Reviewed the local working tree at `4f51644` including in-progress Marketplace and DNS changes. Also checked the web changes through `origin/main` at `810e63b` for overlap. Include the newer Longhorn backup and replica workflows in coverage. Recheck the inventory at implementation start.

| Observation | Consequence |
| --- | --- |
| [Appearance](../../web/src/appearance.tsx), [early paint](../../web/public/appearance.js) and [CSS](../../web/src/style.css) already resolve System, Light and Dark using `.vm-dark` and named variables. | Keep the existing mode path. Introduce a separate palette ID. Avoid per-theme stylesheet copies, a new runtime styling library or a picker dependency. |
| A scan of 74 CSS files under `web/src` found hex or RGB/HSL literals in 23. Four Marketplace stylesheets had 25 matches combined. The [sidebar](../../web/src/desk-navigation.css) even overrides the navigation background. | Audit literal colors, named colors, gradients and inline SVG. Classify decorative art separately. Counts include valid token definitions and fallbacks. Use them to prioritize the audit. |
| [Workspace loading](../../web/src/workspace-host.tsx) inserts approved CSS into the document. [Four packages](../../web/scripts/workspaces.mjs) use host ABI 2. [Declarative viewers](../../web/src/developer.tsx) share table controls. | Use inherited variables across the shell, Discover, Installed, app details, setup, review, update, recovery, dashboard, extension viewers, cert-manager, Longhorn, KubeVirt and CDI. Test both bundled and independently updated packages. |
| [Charts](../../web/src/chart-appearance.ts) observe class changes only. [Pod terminals](../../web/src/pod-terminal.tsx) set a fixed background. The [VM viewer](../../web/src/viewer.ts) and [offline developer preview](../../web/vite.developer.config.ts) are separate documents. | A palette-only change needs a redraw. Share a small resolver across entry points. An open VM console must stay connected. The offline preview uses bundled fixtures without access to installation data. |
| [Profile storage](../../internal/app/desk.go) already checks revisions. [Restore validation](../../internal/app/desk_backups.go) accepts exactly one settings record today. | Add an optional appearance record and update backup validation, review and merge together. Dropping a new record into settings alone would break restore. |

## Technical decision

**Proposed for v1.** Reuse the [React and Vite console](../../web/package.json), the Go standard library and the [existing application store](../../internal/state/store.go). No new direct dependency, Kubernetes resource, controller, permission grant, background poll or external font request. Revisit the picker only if native controls plus text entry fail usability tests. Arbitrary CSS, theme scripts, remote assets, custom fonts, layout changes, per-namespace brands, theme import/export and third-party site integration are outside this estimate.

### Shared rendering

- Give a single appearance module a small interface. Resolve an approved theme and mode, apply the resulting variables to a document or preview root, and notify mounted non-CSS renderers. Use a single versioned preset source for Go and the browser. Keep existing variable names as aliases and add roles for navigation, on-primary text, selected rows, focus, code, charts and terminal colors. Inherited properties let late-loaded pages use the active palette immediately. Set `color-scheme` and the theme-color meta tag too. [CSS custom properties](https://www.w3.org/TR/css-variables-1/#defining-variables) · [Color adjustment](https://www.w3.org/TR/css-color-adjust-1/#color-scheme-prop) · [System preference](https://www.w3.org/TR/mediaqueries-5/#prefers-color-scheme)
- Start each custom mode from a complete preset. Store a version, base preset ID, original seed colors and named opaque sRGB overrides for both modes. For each accent, test the requested color on its actual surfaces. Derive hover, link, focus and on-button colors by mixing toward black or white until each required pair passes. Preserve the original seed, show the applied value, and offer a correction if a locked override fails. Use common fixtures for browser previews and server validation. Accept only known roles and `#RRGGBB` values. Reject missing modes, duplicate IDs, executable content and arbitrary property names.
- Require 4.5:1 for normal text, 3:1 for large text and 3:1 against adjacent colors for required controls and graphics. Test focus against both surrounding surfaces, composite transparent layers and pair status colors with labels or symbols. Honor forced colors. [WCAG text contrast](https://www.w3.org/TR/WCAG22/#contrast-minimum) · [Non-text contrast](https://www.w3.org/TR/WCAG22/#non-text-contrast) · [Use of color](https://www.w3.org/TR/WCAG22/#use-of-color)
- Preserve [workspace integrity checks](../marketplace.md#independent-workspace-releases). Require host tokens in new package styles and test theme switches before and after loading a package. Rebuild, qualify and re-sign affected first-party packages. An installed older bundle with literal colors can defeat inheritance. Identify those versions and require a compatible update or restore the bundled workspace before claiming complete coverage. Keep approved [project icons](marketplace-presentation.md) unchanged.
- Update the document's appearance revision once per change, including same-mode edits. Have mounted charts observe it and update [xterm's theme option](https://xtermjs.org/docs/api/terminal/interfaces/iterminaloptions/#theme) in place. Resolve the same session and preference in [console.html](../../web/console.html), including when opened directly. Use same-origin change notifications to trigger a fresh read for the current identity, with a refresh on focus as fallback. Never transmit console tickets or profile data between windows.

### Storage, access and rollout

Use an optional versioned `appearance` record in the `settings` bucket containing the published configuration, unapproved custom themes and bounded normalized image bytes. Store the user's chosen ID in the existing [DeskProfile](../../api/openapi.json). Keep `theme` for mode and preserve legacy `dark`. Example profile fields are `{"theme":"system","themeId":"neon-circuit"}`. Legacy profiles without a theme ID follow the installation default. Use an explicit `"default"` value to clear a selection so older full-profile saves that omit the new field preserve it.

| Actor and scope | Proposed interface and enforcement |
| --- | --- |
| Anyone allowed to load the sign-in page | Render only the public display name, default colors and current image references into [initial HTML](../../internal/app/static.go) as escaped data. Serve `GET /branding/{digest}` only for active public assets. Keep origin and ingress checks. Never expose the admin record or unapproved themes. |
| Authenticated users including read-only viewers | `GET /api/v1/desk/appearance` returns the revision, default and approved options. Presets travel by ID. Fetch once per session and revalidate on revision change or window focus. Use the existing session response for the revision. No theme fetch per route. |
| Personal preferences | Existing `GET/PUT /api/v1/desk/profile` validates the selection against live approval inside the write transaction. Reject attempts to set hidden IDs or submit definitions. Preserve the [existing shared-login and browser fallback](../../web/src/preference-key.ts). Store only selection and mode there. Browser-only and proxy viewers also resolve IDs against the approved list. |
| Writable local or managed cluster-wide admins | Require [deskAdmin](../../internal/app/desk.go) on `GET /api/v1/desk/appearance/admin`, `POST /api/v1/desk/appearance/review` and `PUT /api/v1/desk/appearance`. Deny other direct writes, including namespace operators. Review returns normalized previews, changed fields and a short-lived ticket bound to actor, digest and revision. Recheck on apply and commit atomically. |
| Automation | Define data shapes in OpenAPI and regenerate Go and TypeScript clients. No new MCP actions in v1. No cluster API access is needed. |

**Publishing and failure behavior.** Bound the list to 20 custom themes plus the presets for v1. Only load the admin editor when opened. After publication, refresh the current window immediately and other sessions on focus or reload. Clear retired selections when next resolving them, without rewriting all profiles or blocking unrelated preference saves. On a stale revision, return 409, keep the draft and offer reload and review. After a timeout read the live revision and compare before retrying. Cancel obsolete reads on sign-out. Audit review, apply and reset with actor, revision, changed fields, outcome and request ID. Omit image data and tickets.

**First paint and identity.** Extend [early paint](../../web/public/appearance.js) to use the installation default and the existing mode hint. Only resolve personal choices after identifying the user. Apply them before the authenticated workspace mounts. Keep the brand during sign-out and clear personal colors. Update [sidebar and page titles](../../web/src/main.tsx), [sign-in and welcome](../../web/src/sign-in.tsx), launcher, search labels, help text, errors and console title from a shared display name. Keep current [content security restrictions](../../internal/app/app.go). If appearance data is unavailable, keep the last valid state for the same session or render Classic with the built-in mark. Disable selection until the approved list is known.

**Uploads.** Proposed limits are 1–40 trimmed characters for the name, a static PNG logo up to 256 KiB and 512 × 512, and a square PNG favicon of 32–256 px up to 64 KiB. Show dimensions before upload. Reject control characters, deceptive direction overrides, remote URLs, SVG, animation and incorrect formats. Cap the entire JSON write at 512 KiB including base64. Check dimensions before decoding, re-encode server-side, enforce output limits and discard originals. Serve only normalized PNG with a generated digest and `nosniff`. Change the icon URL on replacement and verify on reload since browsers may delay refreshing it. [Marketplace icon precedent](../../internal/catalog/presentation.go) · [OWASP upload guidance](https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html) · [Go image safety](https://pkg.go.dev/image#hdr-Security_Considerations) · [HTML icon processing](https://html.spec.whatwg.org/multipage/links.html#rel-icon)

**Recovery.** Show a restart warning when the [database is in memory](../../internal/app/managed.go). Accept legacy policy-only archives and explicitly allow and validate the extra record in new ones. Show brand and default changes in restore review, revalidate images, refresh revisions and reset to factory appearance when restoring a legacy archive. Test near the [12 MiB archive limit](../../internal/state/archive.go). Keep a pre-upgrade backup for downgrade, since old binaries reject archives with the extra settings key. Provide a built-in recovery appearance for the admin reset screen even if a custom theme fails.

## Delivery and estimate

The ranges assume one engineer familiar with Go and React, existing test fixtures, PNG uploads and access to the normal workspace signing process. They include implementation and review fixes. They exclude waiting for release approval and deployment. Confidence is moderate. The biggest variables are older signed styles, sign-in bootstrapping and backup compatibility.

| Work in dependency order | Owner and primary files | Engineering days | Exit evidence |
| --- | --- | ---: | --- |
| Confirm contract and prove two contrasting themes | Lead · OpenAPI, shared fixtures, appearance module | 3–4 | Classic and Neon Circuit switch on an inventory, one signed workspace and a chart without reload |
| Add approved choices and publication | Go · desk, managed access, backups | 4–5 | Role checks, profile compatibility, stale edits and restore fixtures pass |
| Complete eleven presets and migrate surfaces | UI · shared CSS, page styles, workspace packages, viewer | 4–6 | All managed surfaces use the same roles, including separate windows |
| Build admin editing and user selection | UI · Settings, header, previews | 4–6 | Keyboard and phone journeys work through approval and retirement |
| Add name, logo and favicon | Go and UI · static assets, sign-in and identity display | 4–6 | Safe uploads, branding before login, replacement and reset work |
| Integrate and qualify | QA and release owner · browser tests, workspace tests, documentation | 5–7 | Accessibility, upgrade, performance and platform checks below pass |
| **Total** | | **24–34** | **All requested capabilities** |

The first usable increment is the preset selector with enforced approval, after the first three work items (**11–15 days**). Follow with custom authoring and branding before general release. Re-estimate after the two-theme proof if a signed package needs a host interface change.

## Acceptance and budgets

These are the original proposed release gates. Use the checks above for local regression testing.

| Check | Expected result |
| --- | --- |
| Coverage | Generate the test list from registered routes and workspace exports. Smoke-test every managed page and Marketplace renderer in all 22 preset variants plus a custom pair. Verify late loading, install review, disabled, empty, denied and recovery states. Check for literal color regressions with named exceptions for art. |
| Accessibility | Run contrast fixtures for all roles in both modes, including hover, selection, errors and focus. Manually review Classic, Neon Circuit, Graphite and a custom theme at the [design widths](../../DESIGN.md), 200% zoom, keyboard only and forced colors. Verify long names at 320 px. |
| Policy and persistence | Attempt denied direct requests, unknown IDs, last-default removal, stale publication and a cross-account switch. Check pre-upgrade profiles, disabled browser storage, shared logins, mode changes, session expiry and retirement while another window is open. |
| Branding and recovery | Test oversized, spoofed, animated and corrupt images, injection-like names, missing logo, cleared favicon, partial upload, retry, encrypted backup round trip and legacy restore. No partial publication. No change to ownership logic or cluster resources. |
| Lightweight operation | Target ≤10 KiB extra compressed initial JS and CSS, ≤30 KiB compressed lazy editor and ≤32 KiB approved-list response excluding images. Aim for ≤100 ms p95 from selection to paint on a specified reference browser with 500 rows. No extra idle polling, Kubernetes calls or inactive app downloads. Verify ≤5 MiB extra idle server memory on a matched small-node run. |
| Qualification | Follow the [testing standard](testing.md) and [release runbook](release.md). Run contract generation and checks, Go race tests, UI and browser tests, both workspace delivery paths, offline startup and matched ARM64 and AMD64 checks. Record the SHA, baseline, measurements and rollback evidence before release. |
