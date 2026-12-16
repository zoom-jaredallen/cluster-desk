# Phase 8 · Review the installed application lifecycle

17 December 2026 · Base `0aa9e9c` · [Ledger](../app-marketplace.md#phase-ledger)

[Compare offline](phase-08/index.html) · [Decision](phase-08/decision.md) · [Impeccable](phase-08/critique.md) · [Keynote Critique](phase-08/keynote.md)

This is a design exercise while pilot qualification is open. Start with a running revision 17. Check revision 18, handle a plugin startup failure after a schema change and restore revision 17 to `jellyfin-restore`. A simulated mismatch stops the first attempt. Leave and resume recovery, verify the source again and restore a fresh copy. Check playback, review removal and compare the receipt with the approval. Everything in the walkthrough is synthetic, including revisions, migration behavior, plugin diagnostics, checksums and media.

| Alternative | What changes | Best fit |
|---|---|---|
| [A · Guided maintenance](phase-08/A/index.html) | Four stages with one primary next action | Occasional maintenance and phone recovery |
| [B · Compare revisions](phase-08/B/index.html) | Compare values at review and inspect storage or activity without losing the draft | Frequent operators who want evidence alongside the diff |
| [C · Recovery journal](phase-08/C/index.html) | Place outcomes alongside time-stamped events, with the receipt first | Reconstructing a failure after an interruption |

## Evidence after corrections

Each pair shows light desktop and dark phone.

| Design | Installed | Failed update | Checksum failure | Removal | Receipt |
|---|---|---|---|---|---|
| A | [1440](phase-08/evidence/A-start-1440.png) · [390](phase-08/evidence/A-start-390.png) | [1440](phase-08/evidence/A-failed-1440.png) · [390](phase-08/evidence/A-failed-390.png) | [1440](phase-08/evidence/A-mismatch-1440.png) · [390](phase-08/evidence/A-mismatch-390.png) | [1440](phase-08/evidence/A-removal-1440.png) · [390](phase-08/evidence/A-removal-390.png) | [1440](phase-08/evidence/A-retained-1440.png) · [390](phase-08/evidence/A-retained-390.png) |
| B | [1440](phase-08/evidence/B-start-1440.png) · [390](phase-08/evidence/B-start-390.png) | [1440](phase-08/evidence/B-failed-1440.png) · [390](phase-08/evidence/B-failed-390.png) | [1440](phase-08/evidence/B-mismatch-1440.png) · [390](phase-08/evidence/B-mismatch-390.png) | [1440](phase-08/evidence/B-removal-1440.png) · [390](phase-08/evidence/B-removal-390.png) | [1440](phase-08/evidence/B-retained-1440.png) · [390](phase-08/evidence/B-retained-390.png) |
| C | [1440](phase-08/evidence/C-start-1440.png) · [390](phase-08/evidence/C-start-390.png) | [1440](phase-08/evidence/C-failed-1440.png) · [390](phase-08/evidence/C-failed-390.png) | [1440](phase-08/evidence/C-mismatch-1440.png) · [390](phase-08/evidence/C-mismatch-390.png) | [1440](phase-08/evidence/C-removal-1440.png) · [390](phase-08/evidence/C-removal-390.png) | [1440](phase-08/evidence/C-retained-1440.png) · [390](phase-08/evidence/C-retained-390.png) |

Two independent assessments used headless Chrome. All 18 detector overlay runs succeeded with no visible anti-patterns. The three first-run snapshots are identified by `20de2e51`, `7e5e2d5a` and `099c1f3d`. No ignored items or overlay fallback. The initial Nielsen scores are preserved. All nine review findings have corresponding corrections in the walkthroughs. An early axe run caught insufficient contrast during a fade. Removed the opacity change. Keyboard checks use native typeahead for the verified backup. The original End key attempt did not select it on the test Mac.

From the project root install web test dependencies and make axe-core 4.14.1 available on `NODE_PATH`. Set `CHROME_BIN` to the Chrome executable. Run `node docs/development/app-marketplace/phase-08/check.cjs`. Add `RECORD=1` only to refresh evidence.

The [browser checks](phase-08/check.cjs) passed all three flows in both themes. Five states were checked at 320, 390, 430, 768, 1024, 1366, 1440, 1920, 2560, 3440, 3840 and 5120 CSS pixels. No horizontal overflow or page errors. At 390 and 1440, axe returned no A, AA or best-practice findings for the checked states. Repeated the task with Tab, Enter, Space and select typeahead at 320 and 1440. Verified Back, cancel, acknowledgement reset, Escape, resume, checksum mismatch, scope, storage inspection and matching removal effects. No HTTP requests.

## Remaining gates

Hold production lifecycle UI for owner selection. The service must independently prove source and destination identity, immutable versions, permission changes, backup and restore integrity, ownership and retained data. A migration can make an older version incompatible. A failed or absent evidence check cannot authorize downgrade, cleanup or replacement. Real playback, storage, certificate renewal, restore isolation, shared resource protection and failure recovery require the live matrix. Retain the existing management and recovery paths until each replacement is qualified.
