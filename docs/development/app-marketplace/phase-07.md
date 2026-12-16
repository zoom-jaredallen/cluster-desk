# Phase 7 · Marketplace interaction review

16 December 2026 · Branch `codex/app-marketplace` · Host base `3b2b119` · [Phase ledger](../app-marketplace.md#phase-ledger)

[Compare the designs](phase-07/index.html) · [Owner decision](phase-07/decision.md) · [Impeccable review](phase-07/critique.md) · [Keynote Critique](phase-07/keynote.md)

Open the local comparison page in a browser. Use one synthetic Jellyfin release, two existing claims, an example K3s cluster and 500 listings. No app or cluster requests are made. Use **Failed install** for the primary task. Choose **media** and **media-settings**, confirm with `jellyfin`, recover by rechecking the same operation and verify the single request in History. Open from Apps. Return to results and check the original search and focus.

| Option | Interaction | Trade-off |
|---|---|---|
| [A · Guided search](phase-07/A/index.html) | Search, detail, setup, review and recovery | Recommended. Explains the workload first. Adds a step for experienced users. |
| [B · Library and inspector](phase-07/B/index.html) | Keep results beside the current draft | Fast switching on wide screens. The phone has room for one pane. |
| [C · Start with the task](phase-07/C/index.html) | Choose Stream my media, check storage, then browse Media | Good for goal-driven discovery. The task narrows a category without proving app suitability. |

## Rendered evidence

Each pair links to the same revised state at desktop and phone widths. Full-page captures include content below the fold. The fixed sidebar can appear offset by the current scroll position.

| Design | Discover | Missing storage | Review | Failed reconciliation |
|---|---|---|---|---|
| A | [Desktop](phase-07/evidence/A-discover-1440.png) · [Phone](phase-07/evidence/A-discover-390.png) | [Desktop](phase-07/evidence/A-missing-1440.png) · [Phone](phase-07/evidence/A-missing-390.png) | [Desktop](phase-07/evidence/A-review-1440.png) · [Phone](phase-07/evidence/A-review-390.png) | [Desktop](phase-07/evidence/A-failed-1440.png) · [Phone](phase-07/evidence/A-failed-390.png) |
| B | [Desktop](phase-07/evidence/B-discover-1440.png) · [Phone](phase-07/evidence/B-discover-390.png) | [Desktop](phase-07/evidence/B-missing-1440.png) · [Phone](phase-07/evidence/B-missing-390.png) | [Desktop](phase-07/evidence/B-review-1440.png) · [Phone](phase-07/evidence/B-review-390.png) | [Desktop](phase-07/evidence/B-failed-1440.png) · [Phone](phase-07/evidence/B-failed-390.png) |
| C | [Desktop](phase-07/evidence/C-discover-1440.png) · [Phone](phase-07/evidence/C-discover-390.png) | [Desktop](phase-07/evidence/C-missing-1440.png) · [Phone](phase-07/evidence/C-missing-390.png) | [Desktop](phase-07/evidence/C-review-1440.png) · [Phone](phase-07/evidence/C-review-390.png) | [Desktop](phase-07/evidence/C-failed-1440.png) · [Phone](phase-07/evidence/C-failed-390.png) |

The baseline is the [legacy assessment](phase-00.md) and RC64 desktop review. The independent reviews ran before corrections. Assessment A completed all three paths on desktop and phone. Assessment B ran the CLI and 24 browser overlays. All 24 preflights and injections succeeded in visible documents in headless Chrome. No ignore file, fallback or live server remains. The three local snapshot identifiers end in `ad6504f8`, `a67a807f` and `d8b1bcf9`. First run for each target. The combined critique records the original scores. The following results apply to the corrected mockups.

## Checks

- Node 26.3.0, Playwright Core 1.65.2, Chrome 159.0.8154.59 and axe-core 4.14.1. Opened local HTML files. The [journey checks](phase-07/review7.cjs) passed three designs in both themes. No page exceptions or HTTP requests. Verified no matches, missing volume, ineligible LAN access, retained claim on correction, confirmation, failed pull, same-operation recovery, private destination, one installation in History, launcher and restored query and focus.
- For each theme, design and five states checked the document width at 320, 390, 430, 768, 1024, 1366, 1440, 1920, 2560, 3440, 3840 and 5120 CSS pixels. Zero horizontal overflow. At 390 and 1440 ran axe WCAG A, AA and best-practice tags in those states. No automated violations returned. These checks cannot establish accessibility conformance.
- [Scenario checks](phase-07/cases.cjs) passed at 390 with emulated touch, 1440 and 2560 at double density. Exercised denial, missing controller API, conflict, cancellation, offline refresh, lowercase mismatch, replacement and fresh confirmation, success and lost connection. Verified Enter, Escape and operation focus, A’s blocked rail, B’s desktop draft and C’s restricted target. The first harness attempted to edit B's hidden list on phones. Limited that specific check to its two-pane layout and repeated all variants.
- From the project root install web test dependencies as in the [testing standard](../testing.md). Set `CHROME_BIN` to the Chrome executable and make axe-core 4.14.1 available on `NODE_PATH`. Run `node docs/development/app-marketplace/phase-07/cases.cjs` and `node docs/development/app-marketplace/phase-07/review7.cjs`. Set `RECORD=1` only to replace the light screenshots. No new shipped dependencies.
- [Keyboard-only runs](phase-07/keyboard.cjs) traversed the complete journey on all three variants at 320, 390 and 1440. Use native select typeahead with the letter m for media and media-settings. A down arrow alone opened the platform menu without committing a choice. Run with the same Chrome setting as above.
- Checked actual 200% tab zoom in a disposable Chrome for Testing 153.0.8010.12 profile. The initial file URL remained at 100%. Served only the mockup assets on loopback and verified the tab zoom factor of 2 and inner width of 720 in a 1440 px window. Each variant completed recovery and opened the simulated destination. No document overflow in discovery, setup, review or recovery. The browser and temporary server were closed.

## Implementation dependencies

The discovery API originally omitted access and storage details. The [detail projection](../../../internal/catalog/guidance.go) adds optional, display-only guidance to signed package details. Bind by profile ID. Present chart version, suggested namespace and isolation, workload, minimum and recommended sizes when known, mounts, dependencies and requested permissions. Show default audience, preferred access methods, service ports, routes, TLS termination and certificate sources per endpoint. The absence of sizing evidence means unknown. A preferred option is a publisher suggestion. Only the live plan can evaluate availability. Never derive a launch link or installation authority from a template. No form changes to the existing product are included in this contract.

The local development suite passed including 267 browser tests, with separate certificate and developer checks. After extending the profile projection and Plex fixture, reran contract generation checks, the framework, vet on app and catalog, race tests on app, catalog and API client, and TypeScript checking. All passed.

## Exit gate

The owner has approved the brief and independent reviewers. Await the [interaction decision](phase-07/decision.md) before changing production screens. Keep the real installer closed under [Phase 6 restrictions](phase-06.md). No installed-app success is implied by the walkthrough. The local session is a simulation. Only Jellyfin has a complete flow. The repository and update screens show navigation context only.

Remaining work includes real screen-reader feedback, physical device testing, independent operator comprehension, generated forms backed by the signed catalog and server planner, safe private access, the two-architecture pilot and legacy launcher regression tests. Repeat both critiques on the implemented journey. The pilot requires Stirling PDF document handling, Jellyfin playback with preferences and Plex private claim, playback and remount. No application qualifies for stable from this review.
