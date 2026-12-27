# Milestone 5 · Application intelligence

[Compare the three interactive designs](index.html) · [Implementation plan](../../superpowers/plans/2026-12-28-application-intelligence.md) · [Design review](../../../DESIGN.md#design-review)

**Approved integrated design. A is the default, B is Network and C is Configuration.** These are offline HTML studies against the shared Cluster Desk styles at `fb97392`. Open them directly from this checkout. Existing Quickstart, Marketplace, Deployment and administration screens stay unchanged. The rail shows the surrounding console for context. Only destinations relevant to the exercise are active.

## The decision

When an application fails, what changed and how can the administrator recover it? Today the operator would move between Activity, Rollouts, configuration references and the application trace. The owner selected a partial restart after Secret rotation as the shared case. Compare three ways into the same incident. Each path supports the others through the workspace tabs, preserving the current recovery state.

| Starting point | First decision | Trade-off |
| --- | --- | --- |
| [A · Change timeline](health.html) | Start from Fieldnotes. Compare the failed API restart with the completed web restart. | Strongest default from an alert. The idle and scheduled consumers require opening All consumers. |
| [B · Request path](route.html) | Start from the failing URL. Select a hop to explain why /api returns 503. Check the internal and public clients separately. | Strongest network verification. It takes longer to understand the rotation from a hostname alone. |
| [C · Configuration impact](impact.html) | Start from db-access. Compare four consumers and select each to see which ones can safely be left alone. | Fastest when the operator knows the Secret. Requires that starting knowledge. |

**Recommendation.** Open A for an incident. Link to C for the complete consumer decision and B to confirm recovery. Use the same workload identity and restart receipt in all three views. For an administrator starting at a Secret, C is the more direct route.

## Exercise

1. In the synthetic Cedar lab, open Fieldnotes in `garden`. Compare 14:09 with the rotation at 14:32 and the successful web restart at 14:33. Open the interrupted event and read the logs. Return with Back.
2. Inspect `db-access` in Configuration. Switch between `fieldnotes-web`, `nightly-export`, `report-worker` and `fieldnotes-api`. Only the last one needs an immediate restart. No Secret values are present.
3. Review the API restart. Cancel and check that no change was applied. Reopen review and try typing the web name. Only `fieldnotes-api` enables the simulated restart. Verify that three web Pods remain ready.
4. Check both paths. Require a fresh successful HTTP response and application marker from both locations before showing recovery. Review Recent tasks, or use Reset to try another design.
5. Under Simulation (top-right menu on phones), try each failure below. Selecting a scenario starts a fresh incident. Refresh observations keeps the current study state. Reloading the file starts over.

| Scenario | Expected recovery |
| --- | --- |
| Activity unavailable | Timeline explains the gap. Startup observations and rollout receipts remain accessible. Retry restores missing Activity. |
| Deployment changes during review | No restart. Refresh consumers and confirm a new review. |
| Restart response lost | No second submit. Check the original restart status and verify fresh client results. |
| External TLS mismatch | Internal success remains visible. Inspect the certificate, simulate an independent owner repair and repeat both checks. |

## F11 fixture and proposed observation contract

The synthetic root is the `fieldnotes-api` Deployment (short UID `7b1d2a`). Fieldnotes is the application label. The web Deployment, scheduled export and idle worker are related consumers of the same namespace-scoped binding. A shared reference does not give them the same rollout identity or authorize a restart.

| Local time | Observation | Source and boundary |
| --- | --- | --- |
| 14:09 | Two API Pods in revision 41 started and were ready. | Rollout history |
| 14:32 | The credential owner rotated db-access. | Activity, with illustrative revision labels 17 and 18. Never infer contents from versions. |
| 14:33 | Three web Pods started and became ready. | Web rollout and independent web logs |
| 14:34 | The API restart stopped before submission. The original two Pods failed database authentication. | API restart receipt, readiness and redacted log observations |
| 14:35 | The API Service had no ready endpoints. External /api returned 503. | Internal and external observations. The web route still returned 200. |
| 14:42 | Only after confirmation, two replacement API Pods became ready. | API rollout receipt. A missing response requires a receipt lookup. |
| 14:43 | Separate HTTP and marker checks determine recovery. | In the TLS variant only internal access succeeds initially. |

For implementation, bind an observation to installation ID, namespace UID, group, version, kind, name and resource UID. Preserve resourceVersion as opaque revision evidence. Carry a stable source event ID, source, occurrence and observation times, permitted summary, evidence links and coverage per source. A missing occurrence time stays unknown. Join actual owners by UID. Never carry a list position, a matching name or a client-supplied Secret version into a write review. Restarting depends on a newly authorized review against current controller and configuration identities. Confirm readiness and client reachability independently.

The prototype keeps a fixed fixture in memory. These requirements describe the future server contract. No Kubernetes call, persistent write, actual authentication, credential access, DNS request or external probe occurs. The remaining F11, F12 and F18 production acceptance cases stay pending.

## Rendered critique and retest

Two independent reviewers examined the layouts and browser journeys. A separate finish review assessed the comparison. The standalone Keynote Critique tool was unavailable. A manual presentation critique asked what the administrator can decide from the first screen.

| Design | Observation and severity | Change and retest |
| --- | --- | --- |
| A | P1 · The web event opened API logs. A successful restart could look like a failure. | Open the selected web evidence. Assert the web identity and absence of the API error. |
| A | P2 · New events displaced a selected historical observation. An unavailable Activity source could still appear in the detail. | Preserve the original event key across restart and Back. Test returning to 14:09 and load 14:42 from the rollout receipt with Activity disabled. |
| B | P2 · On a phone the successful hops hid the earlier change. External TLS failure looked pending. | Put the rotation above the path. Show the TLS failure and consistent observation time. Check hostname mismatch followed by successful verification. |
| B | P2 · Duplicate links competed with the task bar at laptop height. | Keep the direct Secret link and Timeline tab. Remove the duplicate row and recheck 1440 × 900. |
| C | P1 · Removing the time column on phones hid the reason to restart the API. | Include start times in secondary text. Assert 14:09 and 14:33 at phone and desktop sizes. |
| All | P2 · A transient message could intercept review. | Make it pointer-transparent and clear it on action. Verify Cancel, keyboard dismissal, focus return and replay. |

The independent browser review scored A 33/40, B 31/40 and C 35/40 for the rotation task. These are reviewer judgements. A puts the initial failure and recovery decision together, B makes the failed boundary visible, and C gives the clearest reason to exclude three consumers. Impeccable's changed-source detector reported 24 type-size and five radius advisories against the small published token set, with no higher-severity findings. Keep the existing workspace typography and selection treatments for comparison.

## Reproduce

Run from the repository root with the existing web dependencies and Chrome installed.

```sh
export MISE_NODE_VERSION=24
M5_CAPTURE=1 mise exec -- node docs/development/application-intelligence/study.browser.mjs
```

**Prototype result** · 30 Chrome journeys and 156 layout checks passed, with zero console errors, uncaught page exceptions or failed requests.

The harness uses local files, blocks remote requests and writes optional captures under ignored `bin/m5/`. It tests the comparison and A–C at 320, 390, 430, 768, 1024, 1366, 1440, 1920, 2560, 3440, 3840 and 5120 CSS pixels in both themes. Each design runs the full exercise at 320 × 568, 390 × 844, 1440 × 900, 720 × 450 at double density and 2560 × 1440 at double density, in both themes. Reduced viewport coverage approximates enlarged content. Physical phones, native browser zoom, screen readers and live cluster behavior are outside this study.
