# Milestone 8 design critique

Method: dual-agent (A: /root/heuristics · B: /root/detector)

[Open the studies](index.html) · A–C at `e38f44f`. Independent heuristic review and Impeccable CLI scans in Chrome. These are judgments about an offline rehearsal. They do not measure production usability. The previous README scores covered an earlier pass with different task coverage. The broader review here includes invalid drafts and recovery after leaving the editor.

| Heuristic | A · Fleet | B · Compare | C · History | Evidence |
| --- | ---: | ---: | ---: | --- |
| Status | 2 | 3 | 2 | F3 F4 F8 |
| Real-world match | 3 | 3 | 3 | F5 F6 F9 |
| User control | 2 | 2 | 2 | F1 F10 |
| Consistency | 3 | 3 | 2 | F5 F7 F8 |
| Prevention | 2 | 3 | 2 | F1 |
| Recognition | 2 | 3 | 2 | F4 F5 F6 F9 |
| Efficiency | 2 | 3 | 2 | F4 F7 F11 |
| Minimalism | 2 | 3 | 3 | F4 F9 F12 |
| Recovery | 2 | 2 | 2 | F1 F2 F8 |
| Help | 2 | 3 | 2 | F2 F5 F9 |
| **Total** | **22/40** | **28/40** | **22/40** | Acceptable · Good · Acceptable |

## Verdict

The installation IDs, separate destination sign-in and distinction between ready Pods and a working route feel specific to Cluster Desk. B is the strongest starting point. The biggest risk surfaces during recovery. A discarded promotion can leave the administrator unable to restore a healthy release. All three completed the ordinary failed-promotion and restore path.

A solo administrator on a phone has to scroll through capacity in A. In B the operator must remember which side is the destination. In C a returning operator cannot inspect both receipts. Keyboard users need focus on the result, and the correction needs to stay with the field. CLI scans found one real typography issue. Six rail warnings matched the production marker. Three inherited dialog advisories reflect incomplete radius coverage in the design map. Manual inspection and browser interaction supplemented headless scans.

## Priority issues

1. F1 · P1 · Harden restore with its own known-good settings.
2. F5 and F6 · P1 · Clarify the destination and comparison direction.
3. F4 · P1 · Distill the first screen to the current outage and next action.
4. F2 · P1 · Adapt field corrections to a phone.
5. F3 and F8 · P1 · Audit result focus, announcements and recency.

## All Findings

| ID | P | H | Where | What | Fix |
| --- | --- | --- | --- | --- | --- |
| F1 | P1 | 3,5,9 | All · restore | Removing a promotion Secret disables restore with no selector to repair it | Start from East’s retained settings |
| F2 | P1 | 9,10 | All · release | At 390 px the ARM64 correction starts 219 px above the viewport with the select visible | Attach the correction to its field |
| F3 | P1 | 1 | All · receipt | Focus stays on main and the announcement still says Review updated | Focus and announce target, operation, version and HTTP result |
| F4 | P1 | 1,6,7,8 | A · inventory | Capacity hides the failing app and action | Put the symptom and action together |
| F5 | P1 | 2,4,6,10 | A · West | East history appears under West | Keep region and ID with each action |
| F6 | P1 | 2,6 | B · comparison | Column direction changes during review | Keep East on the left and label candidate origin and platform |
| F7 | P2 | 4,7 | B · failure | Receipt takes precedence over restore | Offer restore directly |
| F8 | P1 | 1,4,9 | C · latest failure | An older error has more emphasis | Lead with the newest result |
| F9 | P2 | 2,6,8,10 | C · options | Repeated identity hides platform and trade-offs | Explain promotion and restore by the choice |
| F10 | P2 | 3 | All · edit | Back returns to an invalid review | Revalidate after editing |
| F11 | P2 | 7 | C · history | Older evidence becomes plain text | Keep each receipt inspectable |
| F12 | P2 | 8 | B · editor | Unchanged rows compete with the image | Summarize retained settings and disclose details |
| F13 | P3 | 8 | B · phone | Isolated last word in promotion copy | Balance line breaks |

## Design D · Recovery workspace

Method: dual-agent (A: /root/new_review · B: /root/detector)

[Open D](recovery.html). **38/40 · Excellent.** A fresh design reviewer received the rubric without the other scores or the requested target. D went from 32 to 37 to 38 in iterative review. The final score is the reviewer’s judgment before a last correction to the Orchard picker. The pre-existing designs were reviewed by a different reviewer on the same rubric, so treat the comparison as directional.

| Heuristic | Score | Evidence |
| --- | ---: | --- |
| Status | 4 | Separate submission, rollout and served-version evidence. An unanswered request remains unconfirmed. |
| Real-world match | 4 | The picker groups West releases separately from East’s saved revision. |
| User control | 4 | Cancel and Escape return to the decision after a source change. |
| Consistency | 3 | Desktop offered an Orchard explanation missing on the phone. |
| Prevention | 4 | Architecture, local reference, role and destination mismatches block the change. |
| Recognition | 4 | Fixed comparison order, named toolbar controls and accessible source label. |
| Efficiency | 3 | Search and a keyboard skip help. Each verification step still needs a separate action. |
| Minimalism | 4 | Retained settings fold away. The installation list replaces repeated toolbar actions. |
| Recovery | 4 | A failed check leads to an independent restore with both receipts available. |
| Help | 4 | Specific compatibility guidance, a recovery guide and local explanations. |

### Verdict

The KubeVirt toolbar and Longhorn-style resource rows serve one decision. A solo administrator sees the failing destination, a compatible candidate and the last healthy local version. A phone user can reach the next step before reading the entire receipt. Keyboard users have a skip control, named results and a release selector whose accessible name includes the visible origin.

The strongest rehearsal took East from one ready Pod to three, with HTTP 503 still visible. The operator then separately approved revision 41, verified 1.7.9 with HTTP 200 and reopened P-844 and P-845 independently. Repeated verification deliberately exposes each observation. A production console could observe transitions automatically and retain explicit approval for writes.

### Corrections and retests

- P2 · Corrected wording that treated a lost acknowledgement as acceptance and contradicted missing ARM64 support. Verified both detail dialogs and single-request readback.
- P2 · Restored focus after a source change invalidated review. Verified Escape and Cancel.
- P3 · Grouped release origins, moved actions above evidence, removed the sticky footer on short screens, labelled toolbar commands and restored 12 px minimum installation labels and digests. Checked 320 × 575 and 640 × 410.
- P3 · The native label now includes the visible release origin and purpose. Replaced duplicated navigation with installation details and provided a first-Tab skip to the current decision.

The CLI pass found zero primary source findings and 18 type and radius advisories. Its desktop marker warning matches the production active indicator. At 390 px there were no rendered findings. The 320 px hierarchy advisory was checked visually in both themes. Keynote Critique was unavailable. No actual screen reader speech or browser zoom was tested.

### All Findings

| ID | P | H | Where | What | Fix |
| --- | --- | --- | --- | --- | --- |
| D1 | P3 | 4 | Phone installation picker | Orchard had static text where desktop offered details | Added the same offline explanation after scoring |
| D2 | P3 | 7 | Delivery | Repeated checks need separate actions | Keep explicit simulation steps and consider automatic readback for production |
