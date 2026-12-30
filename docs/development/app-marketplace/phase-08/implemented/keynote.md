# Keynote Critique · Review a Jellyfin update

A home-lab operator needs to know what can write to the library and who can reach Jellyfin before considering an update. The first problem in the rendered comparison was finding out too late that the update could not proceed.

1. **Make the decision obvious.** The first phone capture put the restriction below every change. Operators could work through a long list before learning that backup verification was missing. Moved the warning above the comparison and made the return action primary. Confirmed the warning comes before the first changed volume in both themes.
2. **Identify the target.** The shell can show a different browsing namespace from the actual install. Two identical Jellyfin names separated by a slash did not explain their roles. Labelled the installation namespace and release separately beside the controller. The phone view wraps both labels.
3. **Describe actual access.** A LoadBalancer can expose the app directly without an Ingress. The initial label for a missing route could imply that no external traffic was possible. The revised summary names the service type, audience, Ingress choice and TLS termination separately. The currently observed Service and port remain outside the publisher comparison. Rechecked the changed access row and the read-only to writable transition.
4. **Discard stale evidence.** A missing candidate must not imply that the installation is up to date when the signed history lists a newer version. The browser case verifies that the old diff disappears on inconsistent history and on an ownership error.

**Keep** the original Discover screen, the observed Service, the scope labels and separate storage and permission changes.

**Verdict** — Suitable for comparing declarations. Deployment changes require a live, verified render and a tested recovery path.

**Not seen** — Live upgrade, successful restore, checksum verification on an actual backup, physical touch input or assistive technology.

**Code** — [Comparison](../../../../../web/src/market-maintenance.tsx), [server check](../../../../../internal/app/application_update.go), [catalog](../../../../../internal/catalog/application_maintenance.go) and [browser tests](../../../../../web/tests/offline/market-guided.suite.mjs) on `codex/app-marketplace` at `1c7d3e7`.
