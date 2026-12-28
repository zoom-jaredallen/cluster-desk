# Milestone 8 · Multi-cluster management

[D · Recovery workspace](recovery.html) · [Compare designs](index.html) · [Impeccable critique](critique.md) · [A · Cluster overview](fleet.html) · [B · Application comparison](compare.html) · [C · Release history](history.html) · [Implementation plan](../../superpowers/plans/2026-12-28-multi-cluster-management.md)

**Selected on 29 December 2026.** The owner chose A as the primary Clusters workspace and D for recovery. See the [operator guide](../../multi-cluster-management.md), [trust decision](trust.md) and [qualification record](../../evidence/multi-cluster-management.md). These local HTML studies use fictional data and require no sign-in, server or cluster. Opening a study or using Reset starts a fresh session. The theme switch, cluster picker, inspector, search and Scenario controls work offline.

## Decision

Which copy of Fieldnotes is failing, which release will work on its workers, and who can approve a recovery? Currently a solo administrator has to visit each console separately and keep track of the source and destination. F16 brings the authorized observations together. F20 moves the reviewed release to the destination, where a separate session must authorize the change.

**Use D for application recovery.** It puts the verified destination and its current route beside the proposed image, with local history and a separately approved reversal. A remains useful for fleet discovery. Preserve the existing local console and Marketplace Discover when no peers are configured. The [new critique](critique.md) covers more failure paths than the initial review below.

| Design | First decision | Trade-off |
| --- | --- | --- |
| [A · Cluster overview](fleet.html) | Select East among two Harbour installations and an offline Orchard. Check its architecture and spare capacity. | Strong for a general lab check. The application comparison takes an extra step. |
| [B · Application comparison](compare.html) | Compare the healthy West release with the running East version and retained settings. | Strong for a known incident. It assumes the operator already knows the application. |
| [C · Release history](history.html) | Trace HTTP 503 to revision 42. Choose a verified fix from West or restore East revision 41. | Fastest route to recovery. A timeline alone cannot establish causation or fleet coverage. |
| [D · Recovery workspace](recovery.html) | Decide whether to use West’s verified image or restore East’s last healthy one. | Fast incident response. The cluster picker is scoped to inspection, with East as the single simulated write destination. |

## Try D

1. Open **Scenario**, choose **HTTP check fails** and start. Use **/** to search for EA-73 or WE-41. Inspect West and close the dialog. East remains the target.
2. Try 1.7.12, inspect the image and correct the ARM64 conflict. Choose 1.7.11, expand **Keep East’s settings** and clear the Secret. Confirm promotion is blocked. Select **Restore 1.7.9** and check that East’s own saved reference is intact.
3. Return to **Use West 1.7.11**. Select east-auth and review the promotion. Simulate signing in to East. Try WE-41/garden before confirming with `EA-73/garden`.
4. Check the rollout, then the route. With three ready Pods and HTTP 503, review the restore, sign in again and confirm. Check for HTTP 200 serving 1.7.9. Open P-844 and P-845 separately from release history.
5. Use **Scenario** for Git and Flux, lost acknowledgement, source change, identity replacement and permission cases. Every scenario starts with a fresh draft. Reset returns to normal delivery.

## Rehearsal for A–C

1. Find Fieldnotes in namespace garden. Search for WE-41 or EA-73 to distinguish the two Deployments. Orchard is offline, so the summary is partial.
2. On East, choose **Prepare promotion**. Try 1.7.12, which lacks ARM64 support. Return to 1.7.11. Remove and restore the local Secret binding. Check the running and proposed values.
3. Use the simulated East sign-in. Review the change, go back to edit it, then try the wrong target before entering `EA-73/garden`. Switching installations must discard the review. No source permission or Secret value travels to East.
4. Promote and check the HTTP response. Open **Scenario** and choose **HTTP check fails**. Verify that ready endpoints alone do not establish recovery. Review restoration, sign in again and verify 1.7.9. Reopen the receipt from History.
5. Repeat with a lost acknowledgement, Git and Flux, viewer access, source change, revocation or changed identity. A merged proposal must wait for Flux and rollout evidence. Disconnect East in the inspector to clear its local projection.

## Initial A–C critique and corrections

Independent Impeccable design and detector reviews assessed the three studies. The initial heuristic totals below are reviewer judgments out of 40. They are not measured usability scores. The assessment used the existing KubeVirt toolbar, inspector and keyboard tabs, Longhorn list and detail conventions, console tokens and local stroke icons. Keynote Critique was unavailable. Reading order was checked manually.

| Location | Severity and observation | Correction and retest |
| --- | --- | --- |
| A · 27/40 | High. Selecting a cluster on a phone scrolled focus out of view and buried the affected application. | Focus the selected region and lead with Fieldnotes on narrow screens. Checked the search and selection path. |
| B · 31/40 | Medium. The promotion action was below the comparison on phones. Architecture support was unclear beside the source version. | Put the decision first at narrow widths. Show source platform support by the version. Reviewed both themes and exercised the correction. |
| C · 30/40 | High. The restore receipt could display the offered West version after navigating away. Time labels wrapped on small screens. | Use the accepted operation’s version and kind for both the receipt and timeline. Keep times together. Reopened P-845 after the route check. |
| All | High. Lost acknowledgement could present a requested version as running. Revoked results left a stale heading. | Show pending readback and clear the heading. Exercise lost-response recovery and scoped search after revocation. |
| Shared shell | Low. Tiny navigation labels, isolated last words and an oversized table label reduced readability. | Increased rail text, shortened labels and kept the active navigation marker. Retained the established type hierarchy and non-control shapes. |

An independent finish review passed the offline studies, including 320 and 390 px touch journeys from failed promotion through a separately approved restore, plus all desktop previews.

## Verification and limits

Run `mise exec -- node docs/development/multi-cluster-management/recovery.browser.mjs` for D and `mise exec -- node docs/development/multi-cluster-management/study.browser.mjs` for A–C and the gallery from the project root. Set `M8_PREVIEWS=1` to regenerate each suite’s checked-in previews from the actual 1440 × 900 Chrome pages at half pixel density. Additional captures are written under ignored `bin/m8`.

D scored **38/40** in the independent [finish review](critique.md). Chrome passed 136 layout checks and 36 scenario runs with no recorded page errors, failed requests or outbound HTTP requests. Both themes were checked from 320 to 5120 px, including 2560 at double pixel density and touch checks at 320 × 575 and 640 × 410. Tests cover keyboard skip and search, invalid bindings followed by restore, pending acknowledgements, changed source, Git approval and reconciliation, denial, disconnect, HTTP failure and independent inspection of the two receipts.

For A–C and the gallery, Chrome covered 104 layout assertions and 48 scenario runs with no recorded page errors, failed requests or outbound HTTP requests. The width matrix covers 320, 390, 768, 1024, 1440, 2560 and 5120 px, light and dark. The browser suite also exercises keyboard tabs, search, cancellation, destination switching, role denial, identity changes and receipt recovery.

Each click-through runs its own in-memory simulation of the same incident. Identity verification, grant checks, Git events and HTTP evidence are simulated. IDs and digests are illustrative. Reload discards state. These results cannot establish server-side isolation, accessibility with a screen reader, Firefox support or live promotion safety. Before production work, record the owner's selection, settle the trust decision and prove F16 isolation before enabling F20 submissions. See the plan for the full acceptance matrix and recovery path.
