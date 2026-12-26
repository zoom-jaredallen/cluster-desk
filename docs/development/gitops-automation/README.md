# Milestone 3 design review

**Owner direction · 27 December 2026.** Lead with the running and proposed
values. Rethink the workflow around a single task and remove decorative
icons. [Open the revised comparison](compare.html) in a browser. It is an
offline prototype using synthetic data. No sign-in or local server is needed.

## Review an image change

1. Compare Fieldnotes 1.7 and 1.8 on the `web` container in `garden`.
   **Change version** offers 1.9. Check the full digests, the image on
   main and the autoscaler’s six-replica capacity estimate. The scaling
   policy is read-only here. Editing another workload is a separate task.
2. Choose **Review change**. Select **Offline events** and **New commit on main**.
   Check that the draft action disappears. Refresh, verify the choice survived,
   then review again. **Cancel** always leaves the observed rollout intact.
3. Select **Create draft PR**. Simulate passing checks and a merge.
   Confirm the running image stays on the original version until Flux applies
   the commit. Check Pod readiness separately from Service endpoints.
4. After Flux applies the change, simulate **Two Pods fail**. Inspect the
   failed Pods. Try a revert, cancel it, then propose it again. The reverse
   draft must preserve the 1 of 3 observation until new cluster evidence
   arrives. Verify the recovery through the Service, then return to the
   Deployment. Reset in the study menu restores the original fixtures.

Run the checks from the repository root with the existing web dependencies
and Chrome installed.

```sh
MISE_NODE_VERSION=24 mise exec -- node --test docs/development/gitops-automation/compare.test.mjs
MISE_NODE_VERSION=24 mise exec -- node docs/development/gitops-automation/compare.browser.mjs
```

This study covers the interaction before production integration. It does
not contact GitHub, Flux or Kubernetes. Keep the independent autoscaling
editor as a separate design decision.

## Revised comparison evidence

Five state tests passed. Chrome passed 364 state checks across 13 widths
from 320 to 5120 CSS pixels in both themes. The run included touch emulation,
a moved branch, review cancellation, merge, failure and recovery. No page
errors, console errors, failed requests or external calls were observed.
Keyboard-only spot checks reached the reverse review at 320, 390, 1366
and 1920 px. No physical device or screen reader was tested.

An independent review flagged the missing simulation label at approval and
an isolated capacity heading on a small phone. Both were corrected and
rechecked. The visual detector returned 28 advisory findings for size,
radius and colour choices relative to the limited token list in DESIGN.md.
Treat the study's typography and spacing as proposals for this task only.
The project-wide design system is unchanged.

## Original alternatives

[Compare the three earlier studies](index.html). These preserve the prior
behaviours for comparison, including an incorrect recovery indication when
creating a reverse proposal. Use the revised study for that scenario.

An admin who finds a Flux-managed Deployment in Workloads currently needs
to locate its source, open a pull request and track delivery across tools.
Keep GitHub in charge of approval, Flux in charge of applying Git and the
Horizontal Pod Autoscaler in charge of replicas. Preserve the Marketplace,
the existing Workloads view and the independent manual scaling path.

## Try the same task three ways

1. Find the `web` container in `garden/fieldnotes`. Explain the 70% CPU
   target, why manual scaling is locked and why only six of the maximum
   eight replicas are estimated to fit.
2. Choose Fieldnotes 1.8. Inspect the file, base commit and both image
   digests. Use **Simulate new commit on main** during review. Confirm that
   the old review cannot create a draft. Refresh, review again and create
   the draft.
3. Use **Next event** to replay external decisions. Stop at merge and check
   the live Deployment. Continue through Flux, Pod readiness and Service
   endpoints. Repeat with a failed rollout after Flux applies the change.
   Review a reverse proposal. Cancel should return to the blocked rollout.
4. From replica ownership, inspect the independent `garden/thumbnailer`
   policy. Try a minimum of ten with a maximum of eight, then correct the
   minimum to two. Review a new CPU target, apply it and inspect the result.

## Impeccable review of the rendered studies

| Design | Observation and severity | Revision and retest |
| --- | --- | --- |
| [A · Deployment inspector](a.html) | The target and replica owner are easy to find. **High** — the source path disappeared when entering review, making it easy to approve a digest against the wrong file. | Kept the source disclosure in the editor and review. Rechecked the file and commit through stale review recovery. The path still takes a click. |
| [B · Source comparison](b.html) | A Git operator sees the exact field immediately. **Medium** — at phone width, source and ownership panels pushed the selector beyond the first screen. The source disclosure appeared twice. | Put the digest comparison first in reading and keyboard order, expanded the file context and removed its duplicate. At 390 px the selector is visible on entry. The ownership details still require scrolling. |
| [C · Delivery timeline](c.html) | Separate Flux, rollout and endpoint checks help diagnose partial success. **High** — an empty timeline beside a verified rollout looked like a stalled deployment. It also displaced the action on phones. | Labelled the empty sequence **Next delivery**, put the action first on phones and tested both a failed rollout and a successful reversal. The timeline still takes space before a proposal exists. |

**Earlier recommendation, superseded.** Start in A. Show B's source comparison at review and
C's timeline once a draft exists. This keeps the first decision close to
the workload and exposes the evidence needed at each later decision.
The owner subsequently chose a comparison-first revision.

## Evidence and limits

Chrome checks used local files in light and dark at 320, 390, 430, 768,
1024, 1366, 1440, 1920, 2560, 3440, 3840 and 5120 CSS pixels. Tab and
Enter covered each path at 320, 390 and 1366 pixels, including Back,
Cancel, correction, failure and recovery. The checks found no horizontal
page overflow, browser errors, failed requests or external requests.
Chrome touch emulation at 390 × 844 and 2× pixel density covered stale
review, failed delivery and a verified reverse change in all three designs.

Keynote Critique was unavailable. These are design observations, without
a moderated user study. Live GitHub approval, Flux reconciliation, real
metrics, controller behavior, policy removal, authorization and integration
tests remain outside the simulation. No application routes changed.
