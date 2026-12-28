# Project decisions

These are working defaults for new changes. The linked records provide
rationale and evidence for particular versions. Check [HANDOFF.md](../../HANDOFF.md)
for current work and [release scope](release.md) before any publication.

## Product and interface

| Decision | Reason and boundary |
| --- | --- |
| Design for small, mixed K3s installations first. | A solo operator needs a useful console during a provider outage. Keep optional adapters independent, load them on demand and measure [resource costs](performance-budgets.md). |
| Keep the illustrated Marketplace Discover home. | Preserve familiar navigation, artwork, filters and return state. Start setup in details. Use [Design A](../../DESIGN.md#marketplace) for guided chart setup and review. |
| Use [Apps Design A](apps-redesign/README.md) for the launcher. | Stable groups and recent launches serve different tasks. Show all authorized installations, including private apps. Offer [guided access](../marketplace.md#open-an-installed-application) or status if there is no verified link. |
| Prove new workflows with interactive alternatives. | An operator must be able to recover from errors on a phone or desktop. Follow the [design review](../../DESIGN.md#design-review) and record the selection for each workflow. |

## Deployment and ownership

[Installation trust](multi-cluster-management/trust.md) keeps peer reads optional and user-scoped. Only the destination console can authorize a promotion. Keep writes disabled until the owner enables them and verifies recovery.

- **Keep charts close to upstream.** Prefer native K3s Helm and supported
  chart values. Preserve suitable embedded or bundled databases for simple
  installs. Use the chart's documented namespace or lowercase app ID, generate
  the release name and use the newest verified compatible stable chart for new
  installs. Explain newer ineligible versions. Edit supported Helm values as
  YAML and keep rendered manifests read-only. See [guided installation](../marketplace.md#guided-application-installation).
- **Let Kubernetes schedule.** Show compatibility and capacity evidence.
  Keep architecture pins for native tests separate from production defaults.
  A [capacity estimate](../capacity-planning.md) cannot guarantee placement.
- **Respect delivery ownership.** A standalone installation should work
  without Flux. Qualify each delivery controller separately. Never silently
  adopt or transfer an existing release. Route persistent Git-managed changes
  through its source. See [upstream Helm compatibility](app-marketplace/upstream-helm.md).
- **Separate catalog and release decisions.** The [catalog repository](https://github.com/zoom-jaredallen/cluster-desk-apps)
  publishes signed [Preview metadata](app-marketplace/helm-automation.md).
  Only verified, unchanged-scope updates qualify for automatic promotion.
  A listing grants no installation rights. Retain namespace, package,
  storage and permission checks, including for until-revoked lab approvals.
  Stable publication is separate. Keep automatic application upgrades
  disabled by default. [Administrator-initiated console updates](../console-updates.md)
  have their own verification and recovery path.

## Qualification and change history

Use [two hours of authenticated activity](testing.md#two-hour-endurance) for
routine candidate endurance. The older [24-hour profile](../performance.md)
answers a longer stability question. Qualify native ARM64 and AMD64 separately
and retain the last verified chart, image and configuration as a recovery set.

When a decision changes, add the date, scope, rationale, replacement and
evidence here or link a [decision record](decision-template.md). Preserve
historical results. Record temporary holds and rollout facts in the handoff
so they cannot become permanent product restrictions by accident.
