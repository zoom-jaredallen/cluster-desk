# Milestone 4 design review

[Compare the three designs](index.html) · [Platform administration plan](../../superpowers/plans/2026-12-26-platform-administration.md) · [Interface standards](../../../DESIGN.md#design-review)

**Design D approved.** [Open D · Namespace changes](impact.html) or read the [operator guide](../../platform-administration.md). The original designs remain available for comparison.

## Design D · What changes in this namespace?

Try changing the proposed load balancer limit from 0 to 1. The warning clears and the review count drops from six to five. Set storage to 18 GiB. With 6 GiB in use the result is 12 GiB of remaining quota. This arithmetic says nothing about the free space on a node.

Choose **Review**, then **Apply to sandbox**. The default simulation drops a response. Check the saved quota and move between **Limits** and **Activity**. Verify only the missing defaults need another attempt. Open **Resources** and select relay-003. A partial discovery warning stays beside the affected evidence. Use **New namespace** to try creation separately.

### What the second critique changed

Two independent Impeccable assessments of `e9180d9` and a follow-up inspection of D informed this revision. Design reviewer `designcut` scored A and B 28/40 and C 29/40 on the ten usability heuristics. Browser reviewer `verifycut` examined the controls, supported states and detector output independently. Scores are reviewer judgments. The first critique below covered an earlier iteration.

| Study | What got in the way | Decision for D |
| --- | --- | --- |
| A | The operator had to find the same row twice and subtract usage from proposed limits. A verified result repeated identical columns. | Put use, current, proposed and remaining quota together. Show one set of enforced limits after verification. |
| B | A warning about an unrelated API dominated the selected Widget. Readiness appeared twice. | Lead with the selected condition and last transition. Keep the list on desktop and preserve the selection on return. |
| C | The four-step display implied separate decisions for quota and defaults. It even suggested writes for a protected target. | Confirm creation independently and show the exact namespace on the policy action. Show recovery only when needed. Keep protected targets read-only and Flux targets export-only. |
| D | A short phone hid the confirmation. During recovery the Limits tab reopened Activity. | Remove the repeated toolbar from confirmation. Show last confirmed values during uncertainty, verified quota after checking, and a separate replacement state. |

### Revised mockup verification

Tested code `19f3360`. The browser command below now runs 12 Chrome journeys across A–D and 1,109 layout checks including both themes. No failed requests or console errors in the offline suite. D adds checks for recalculated limits, cancellation, a dropped response, the missing-defaults state and replacement identity. The headless review at 390 × 844 showed the final action in view. A shorter 320 × 720 viewport can require scrolling. No physical device, screen reader, browser zoom or live Kubernetes tests. The prototypes use local fixtures. Production acceptance and owner selection remain open.

Impeccable used the existing governance surface brief. No extra ignores. The final changed-source scan found 21 type-size advisories and one radius advisory, with no primary findings. The rendered detector flagged the existing desktop sidebar selection marker. No visible overlay or persistent server. The review server was stopped. Keynote Critique was unavailable.

## Original studies

The first review recommended [A · Namespace detail](namespace.html) for the everyday workspace. Borrow B’s inspector for browsing instances on desktop and C’s progress steps for creating a namespace. Keep creation and inspection independent. The links below open the original studies.

## What to try

Open the HTML files from a local checkout. Each starts with the same synthetic Cedar lab, fits the existing KubeVirt toolbar and uses the Longhorn inventory and evidence patterns. Switch themes from the top bar. Offline events changes the simulation. Reset study or reload to start over. No cluster connection, stored credentials or installation is needed.

1. Compare **sandbox** with Development v3. Identify current use, proposed CPU and storage, and what a load balancer quota of zero will do. Try an invalid storage override and correct it.
2. Choose **Create with profile** for **relay-dev**. Review namespace creation, then review the policies. Apply and simulate a lost response. Verify the quota before retrying. Leave setup, return from Recent tasks and apply just the missing defaults. Confirm one quota and one LimitRange. Repeat with the quota-only choice.
3. Inspect **relay-073** in **sandbox** through Resources. Find it among 500 Widgets. Check Ready, then switch to metadata only. Use Offline events to remove v1beta1 or replace a selected Widget. Check that the old selection clears and the filter survives.
4. Try **relay-git** for a reviewed manifest download, **kube-system** for a protected namespace and the denied-access scenario for a namespace that survives incomplete setup.

The common profile sets requests of 2 CPU, 4 GiB memory, 20 GiB storage and zero LoadBalancer Services. Container defaults are requests of 100m and 128 MiB. These are illustrative choices. Changing a profile grants no access. Only the simulation changes, and receipts last until reload.

## Independent Impeccable review

Two independent reviewers assessed each rendered design before comparison. One applied the design rubric in headless Chrome. The other ran the CLI and browser detector and independently checked the flows. Scores are initial heuristic judgments out of 40, before corrections. They are not usability study results.

| Alternative | Operator decision | Strength | Trade-off |
| --- | --- | --- | --- |
| [A · Namespace detail](namespace.html) · 29 | Start with a known namespace. Compare values in context and reopen its setup record. | Ownership, actual use and proposed changes are visible together. | Creation is a secondary action. Repeated resource checks require more navigation. |
| [B · Resource inspector](inspector.html) · 29 | Inspect a selected Widget while retaining the inventory. Switch namespace from the policy roster and resume inline. | Fastest route between instances and their conditions. | The inspector becomes a separate view on phones. The roster also narrows policy review. |
| [C · Guided setup](setup.html) · 28 | Start with a name and profile, follow ordered checks and pick a scope and definition for inspection. | Clearest account of which step completed after an interruption. | More steps for operators who already know the target. |

| Severity | Observation | Correction and verification |
| --- | --- | --- |
| P1 | A replaced namespace trapped the user in an expired review. | Preserve the expired record. A new comparison binds to the replacement. Tested stale resume rejection and fresh review. |
| P1 | Quota-only confirmation named the full profile. | Carry the choice through preview, confirmation and receipt. Tested exclusion of defaults. |
| P1 | A phone hid both scope controls. | Added Switch namespace beside the explorer and in More. Tested changing scope on phones. |
| P2 | Small screens separated use and consequences from the decision. Missing quota could read as zero. | Inline usage in narrow comparisons, show the external Service restriction before creation and label unconfigured or uncertain quotas. Tested narrow screens and interrupted setup. |
| P2 | A misleading selector, B’s repeated title and C’s duplicate navigation obscured the next action. | Name the storage edit, retain one target heading and give C a return to setup. Checked override correction and re-entry. |
| P2 | B’s selection was visual only. A long list and the study footer competed for space. | Expose pressed state and selected identity, return focus to the row and let short screens scroll the footer. Tested keyboard selection recovery and long names. |
| P2 | The next creation reused an occupied name. | Clear the submitted draft and distinguish conflicts from invalid syntax. Tested second creation and Back. |
| P3 | Small sidebar labels and clipped scope text at intermediate widths. | Set 11px group labels and reserve room for the chevron. Preserve the console’s selected navigation stripe. |

## Evidence and limits

Tested prototype revision `b47c4ad` from `dd8284d`. With the existing dependencies installed under `web`, run the following from the repository root.

```sh
mise exec -- node docs/development/governance/platform.browser.mjs
```

The Chrome suite checks both themes for the comparison and the three studies at 320, 390, 430, 768, 900, 1024, 1280, 1366, 1440, 1920, 2560, 3440, 3840 and 5120 CSS pixels, plus 2560 at double pixel density. It runs nine interaction journeys at 320, 390 and 1440 with touch emulation on phones. 810 layout checks passed. No console errors, failed application requests or network attempts were recorded in the offline suite.

Impeccable target `docs-development-governance-index-html`. No added ignores. The initial browser detector sampled 1280 and 390 in both themes. The final changed-source detector reported 29 advisories about type sizes and radii outside the small DESIGN.md scale and no primary findings. No persistent hooks were installed. The delegated browser review used a temporary loopback server that was stopped. Its favicon probe returned 404. No injected overlay or trend snapshot. Keynote Critique was unavailable. Browser zoom, physical touch devices, screen-reader output and other browser engines remain unverified.

**Production scope.** Today an operator must move between Namespaces, Quotas and limits and individual signed viewers. Preserve those routes. The proposed Resources destination and simulated policy checks do not implement Kubernetes access. Before enabling writes, decide the visible kind allowlist and versioned profile source. Keep registry assignment optional and access changes separate. Server-side scope and identity checks, field exclusion, dry runs, durable receipts, drift, rollback, optional providers and the disposable K3s exercise remain in the [acceptance plan](../../superpowers/plans/2026-12-26-platform-administration.md). No production acceptance case is claimed here.
