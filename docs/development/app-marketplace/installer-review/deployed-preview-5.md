# Kubelab deployed Marketplace checks

19 December 2026 UTC · [Browser records](evidence/deployed-rc73.json) · [Isolated tests](qualification.md)

**Follow-up** · [Managed Preview 5 verification](managed-preview-5.md) covers fresh installation attempts of all 12 eligible apps on both Kubelab architectures, including Jellyfin 1.0.2. Open WebUI on ARM64 remains paused. The results below describe the earlier run.

## Published catalog

[Preview revision 5](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50459500119) passed fresh native Jellyfin jobs on AMD64 and ARM64. The two GHCR tags `preview` and `preview-r5` returned identical signed envelopes with SHA-256 `af9066878626772cb2fce9053cda6dc9ac03df6d9ad19071c31d4f11dde673a6`. The release retains the prior version in history. Only Jellyfin changed. Ten other services and the suspended Renovate profile have unchanged proofs. Plex remains pending.

Jellyfin package 1.0.2 is `sha256:9f068a55658724eab8726cd3ad428395cdfcae86072133c5c05f63728920c718`. It keeps chart 3.7.0 and the pinned image. Its template matches the non-root candidate after the package version change, and its rendered report matches the tested candidate. Require a new approval for this digest. The old 2 GiB settings volume is too small. Use fresh storage with at least 4 GiB capacity and 2 GiB free for a clean test. Preserve existing data and the read-only media binding.

## What the deployed browser verified

A clean Chrome session used Kubelab’s existing authenticated RC73 console. All 12 listings opened configuration. Nine returned review responses with an enabled Install button. Three stopped at planning. No confirm request was sent. Existing claims were selected for review only. No test release was installed in these shared namespaces.

| Application | Package | Last step | Result |
| --- | --- | --- | --- |
| EMQX | 1.0.0 | Review | Review reached. No installation submitted. |
| Grafana | 1.0.0 | Blocked | No matching approval for this namespace. |
| Headlamp | 1.0.0 | Review | Review reached. No installation submitted. |
| Jellyfin | 1.0.1 | Review | Old package and 2 GiB settings claim. Does not verify 1.0.2. |
| Open WebUI | 1.0.0 | Review | Review reached. No installation submitted. |
| Renovate | 1.0.0 | Review | Review reached. No installation submitted. |
| RustFS | 1.0.0 | Review | Review reached. No installation submitted. |
| Seerr | 1.0.1 | Blocked | Existing release ready. Open passed twice. New plan blocked. |
| Stirling PDF | 1.0.1 | Review | Review reached. No installation submitted. |
| Valkey | 1.0.0 | Review | Review reached. No installation submitted. |
| VictoriaLogs | 1.0.0 | Blocked | No matching approval for this namespace. |
| VictoriaMetrics | 1.0.0 | Review | Review reached. No installation submitted. |

The Installed tab required selecting the Seerr namespace. The existing K3s Helm release showed ready endpoints. Its private link requires separate LAN authentication. Open Seerr reached the setup page, then succeeded again after reloading Cluster Desk and reopening the installed entry. No setup form was submitted.

## Acceptance still open

The deployed host still served Jellyfin 1.0.1 after publication and browser reload. The exact RC73 reader from `8b2b19092847` separately accepted signed snapshots 4 and 5 in sequence. That reader check does not prove that the deployed process refreshed. The host polls every six hours. A listing does not establish an approval, a successful install or an upgrade.

Use isolated namespaces, non-production credentials and fresh volumes for fresh installation tests. Verify the catalog digest, generated resources, readiness and operation identity after reload in Installed and Workspace Apps. Verify launch only where an approved route exists. Preserve the existing Seerr release, keep Pi5 paused, leave Plex pending and keep upgrades disabled.
