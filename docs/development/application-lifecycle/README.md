# Milestone 7 · Application lifecycle design review

[Compare designs](index.html) · [A · Update queue](updates.html) · [B · Stack detail](stack.html) · [C · Service path](path.html) · [Implementation plan](../../superpowers/plans/2026-12-28-application-lifecycle.md)

**Decision · Approved.** Use B for stack and component detail, A for the update queue and C for service dependencies and recovery. The [implemented workflow](../../application-lifecycle.md) keeps the namespace, selected component and receipt in context. Marketplace Discover and console upgrades keep their own entry points.

**Production review.** The first receipt reused a running-image label after a successful change, making the recovery target ambiguous. The [retested receipt](../../evidence/application-lifecycle/image-restored-dark-1440.png) names the previous and verified images. An unconfirmed patch that left the original image in place no longer reads as a rollout failure. A cancelled navigation now keeps the edited draft and active tab together. [Browser and recovery evidence](../../evidence/application-lifecycle.md) covers the production workspace separately from these simulations.

Open the HTML files directly from this checkout. They reuse the console theme, local SVG symbols and deployment shell at `e84419d`. KubeVirt supplies the resource heading, grouped commands, icon tabs, inspector and recent tasks. Longhorn supplies the selected-resource pattern and the placement of operational evidence beside a decision. Unrelated navigation items are shown for context. All data and results are synthetic. Changing the simulation or refreshing the page starts over. These studies make no API calls.

## Walkthrough

1. Select **Compose import** on the comparison page. In each design, inspect source lines 12 and 14. Choose a new empty claim or an existing one and reference a Secret. Existing host data needs a separate migration. Try changing the API replica count in YAML, then return to Visual.
2. Review the internal deployment, cancel, and reopen it. Simulate admission denial, review the corrected CPU request and retry. Database starts first. Reuse the verified claim and start the API before Web.
3. Choose **Check image updates**. Compare the running and proposed versions, Linux platforms, ownership and full digests. Review all three patches. Web updates first. The API returns HTTP 503 and Database stays on hold.
4. Review restoring only API to 1.7.9. Confirm Web still runs 2.3.5, Database still runs 16.4.1, the correct claim is retained and the route returns HTTP 200. Inspect History. Use **Reset** to repeat.
5. Try **Missing ARM64**, **Tag moved**, **Git-managed API** and **Restore unavailable**. A moved digest invalidates the review. The Git path separates review, merge, reconciliation and live checks. The restore blocker must prevent a reversal when the digest is missing.

## Comparison and recommendation

| Starting point | Decision it supports | Trade-off |
| --- | --- | --- |
| [A · Update queue](updates.html) | Compare running and proposed images side by side, exclude components, and review the remaining batch in order. | Most efficient across releases. The impact on dependent services needs a second view. |
| [B · Stack detail](stack.html) | Select a service, see ownership and replica health, then review one image or a batch with its storage context. | Most useful for the full lifecycle. Large batches are easier to scan in A. |
| [C · Service path](path.html) | Follow a request through Web, API and Database. Select the affected service and inspect the previous digest. | Strongest during recovery. The map needs a list fallback for large or branching stacks. |

**Recommend B** as the stack landing view. Keep A as the Updates tab and C as the incident path. Use the same component selection, change review and receipt across all three. A stack should never imply that every selected service has one owner or that reversing a container image will reverse data changes.

## Critique and retest

The first review assessed each rendered design separately before comparing them. Independent reviewers checked the existing interfaces, plan and failure paths. Impeccable guided the design and viewport checks. Keynote Critique was unavailable. Presentation and reading order were assessed manually.

| Observation | Severity | Change and retest |
| --- | --- | --- |
| A’s primary review button slipped behind the task bar on a phone. | Medium | Shortened the compact rows and retained full digests in the detail view. The action is visible and clickable at 390 × 844. |
| B’s receipt repeated fixture defaults after changing the claim and replica count. | High | Derive readiness and the receipt from the deployed bindings. Rehearsed three replicas and both claim choices through failure and recovery. |
| C showed a failed downstream link without a probe. Its review action was below the map and detail panels. | High | Mark the unobserved hop as untested, keep Database health separate and put the review under the path. Rechecked phone and desktop. |
| Choosing replacement storage could suggest host data would be copied. | High | Explain empty versus existing storage in the editor and the review. Rechecked both paths. |
| Leaving a reverse Git proposal could lose the current step. | High | Preserve the review and merge states while switching tabs. Tested returning from History before and after merge. |
| A phone showed too little of the design comparison. | Medium | Use compact previews so all three choices fit together at 390 px. |
| Result banners were easy to miss by keyboard and the unavailable digest still looked restorable. | High | Move focus to the result, update the status region, identify the unavailable image, and show recovery point R-018 with the registry follow-up. Removed the ambiguous probe count. |

The independent finish reviewer cleared the corrections for prototype review. Browser assertions check focus and the status region. Screen-reader speech was not independently tested.

## Verification and limits

Run from the project root with Chrome and the pinned web dependencies installed.

```sh
mise exec -- node docs/development/application-lifecycle/study.browser.mjs
```

Chromium passed 27 scenarios and 176 layout checks including light and dark, keyboard navigation, review cancellation, invalid YAML retention, the simulated retries and recovery. Widths were 320, 390, 720, 1024, 1440, 2560 and 5120 CSS pixels. The harness fails on unexpected network requests, browser exceptions and console errors. Local captures go to ignored `bin/m7/evidence`. Impeccable verified the main action and first viewport at 390 and 1440 px for the comparison and each entry. Its detector reported advisory type and radius differences from the short DESIGN.md token list. The studies follow existing console controls and compact type.

The Compose source is a fixed redacted sample. The YAML editor supports just the displayed draft slots and replica counts. History lasts for the open page. The studies do not parse arbitrary Compose documents, contact registries, deploy, migrate data, verify live recovery or implement the full template and retirement lifecycle. Production F15 and F17 acceptance, Firefox, cluster tests and performance qualification remain separate. No cluster rollback is required. Close the page to discard all simulated operations.
