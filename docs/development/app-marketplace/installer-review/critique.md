# Guided installer review

Method — Independent Impeccable design assessment by installer_design and detector assessment by installer_detect. Tested against Cluster Desk 63d5840. Scores are for the initial prototypes, before repairs. They measure usability, never installation eligibility.

| Heuristic | A | B | C | Next improvement |
|---|---:|---:|---:|---|
| Status | 3 | 2 | 2 | State what changes and which steps block progress |
| Real-world fit | 3 | 3 | 3 | Name each retained resource |
| Control | 3 | 3 | 2 | Contain expanded editor focus |
| Consistency | 3 | 3 | 2 | Preserve focus and keep the draft synchronized |
| Prevention | 2 | 2 | 2 | Keep data warnings visible |
| Recognition | 3 | 2 | 3 | Show changed keys and hidden blockers |
| Efficiency | 3 | 2 | 3 | Support a verified render for every permitted change |
| Minimalism | 4 | 3 | 2 | Shorten the phone path |
| Recovery | 3 | 2 | 2 | Identify exact invalid key and safe retry point |
| Help | 2 | 2 | 2 | Guide the user to the sign-in Secret |
| Total | 29 | 24 | 23 | Maximum 40 |

A gives a solo operator a legible account of the changes before a write. B reassures a first-time user but hides decisions on earlier steps. C gives an experienced administrator an immediate connection between a claim and the file, at the cost of six form controls, three tabs and five editor actions. Keyboard users lose confidence if focus escapes. All three peak when the selected claim appears in the real Helm output. The most consequential moment is recovery, when the operator needs evidence that another pod has released their data.

## All findings

| ID | P | H | Where | Observation | Fix and retest |
|---|---|---|---|---|---|
| F1 | P0 | 7 | All | Only two name substitutions, memory edits blocked | Offline fixtures now use eight Helm renders. Change the requests memory to 256Mi and check the Deployment. Live parity still required. |
| F2 | P1 | 5 | All | Inspecting the file hid the write warning | Keep the saved-data warning beside Install with either view. |
| F3 | P1 | 1 | All | Review repeated setup without clarifying writes | Name resources, memory delta and policy locks. Test mixed create and reuse. Production needs all changed paths. |
| F4 | P1 | 3 | All | Expanded editor leaked focus | Make siblings inert. Traverse eleven Tabs then Escape. |
| F5 | P2 | 4 | All | Number changes stole Tab | Update validation in place and test blur. |
| F6 | P1 | 9 | B | LAN blocker invisible at Replicas | Mark step and link back to Access. |
| F7 | P1 | 3 | C | Invalid values could be silently replaced | Keep the form inert through tab switches. |
| F8 | P1 | 5 | All | SQLite allowed an impossible choice | Explain one replica and offer correction in the demo. Production should lock unsupported counts. |
| F9 | P2 | 2 | All | Reused volume called new | State each write separately. |
| F10 | P1 | 9 | All | Wrong memory line identified | Use the parsed node range. Test two memory keys. |
| F11 | P2 | 8 | C | Review below fold | Keep action reachable, check scrolling and focused inputs. Long phone form remains. |
| F12 | P2 | 7 | B | Three extra steps | Offer immediate review. |
| F13 | P1 | 9 | All | Retry gave no detach evidence | Show blocking pod, check attachment, reuse resources. Simulated only. |
| F14 | P2 | 10 | All | Login Secret hard to find | Identify namespace, Secret and keys at connection. A scoped console link belongs in production. |
| F15 | P2 | 4 | A and C | Heading level skipped | Use H2 on setup and H3 under review. |
| F16 | P3 | 8 | All | Control radius diverged | Return to 6px controls. Retain the shared product icon fallback. |

Static scan of four HTML files and the CSS recorded 29 advisories including 17 type sizes, eight radii and four colors. Two colors are shared tokens. The fallback gradient repeats the existing AppIcon. Injected browser detector in six headless Chrome sessions reported 2/2 for A, 1/1 for B and 46/4 for C (1366 light and 390 dark). C's 44 editor overlap reports came from the syntax layer under a transparent textarea. Text remained legible. C had two orphan words on mobile. Both assessments found F4 and F6. Only the browser detector found the heading skip. No user-visible overlay. Local servers stopped. No previous score for this new surface.

Run node check.cjs and node verify.cjs here after installing the web dependencies. See [rendered evidence](evidence/) for both themes. No cluster requests. Icons and parser rebuild with node build.mjs using the project lockfile, with licenses alongside. Fixture source is Grafana chart 15.4.0 at the catalog digest, release and namespace grafana, rendered offline with Helm 3 using admin or saved-admin, settings or saved-data and 128Mi or 256Mi. No live values. Chart defaults are shown independently of the complete values file passed to Helm.
