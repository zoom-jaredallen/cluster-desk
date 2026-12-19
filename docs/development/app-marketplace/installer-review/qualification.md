# Guided installer qualification

19 December 2026 UTC · [Integration review](integrated.md) · [Initial trials](evidence/browser-trials.json) · [Retests](evidence/browser-retests.json) · [Deployed console checks](deployed-preview-5.md)

**Follow-up** · [Managed Preview 5 verification](managed-preview-5.md) covers fresh installation attempts of all 12 eligible apps on both Kubelab architectures, including Jellyfin 1.0.2. Open WebUI on ARM64 remains paused. The results below describe the earlier run.

## Browser results

Kubelab has a working test configuration for 12 of 12 eligible apps on both architectures, including one suspended schedule. ARM64 needs the separate Jellyfin candidate. Pi5 has three clean workload checks, one successful health check followed by controller instability and eight apps without a completed workload check. **Pi5 testing is paused.** Plex remains pending and automatic upgrades are off.

| Application | Chart | Kubelab ARM64 | Kubelab AMD64 | Pi5 ARM64 | Check |
| --- | --- | --- | --- | --- | --- |
| EMQX | 6.3.3 | Ready | Ready | Paused | Broker and discovery endpoints. MQTT login pending |
| Grafana | 15.4.0 | Ready | Ready | Paused | Browser generated immutable credentials and provisioned 2 GiB. Admin login and HTTP health passed |
| Headlamp | 0.46.0 | Ready | Ready | Ready | HTTP health, no storage |
| Jellyfin | 3.7.0 | Candidate only | Both passed | Paused | Preview failed on ARM64. Non-root candidate passed twice at /health on each Kubelab architecture |
| Open WebUI | 19.0.0 | Ready | Ready | Paused | Offline profile, HTTP health |
| Renovate | 47.31.1 | Suspended | Suspended | No confirmation | Suspended CronJob. No repository access or execution |
| RustFS | 1.0.7 | Ready | Ready | Paused | Two claims and HTTP readiness. S3 authentication pending |
| Seerr | 3.11.1 | Ready | Ready | Ready | Actual settings mount and HTTP response. Kubelab ARM64 also exercised a YAML claim change |
| Stirling PDF | 4.1.0 | Ready | Ready | Paused | HTTP health. Document conversion pending |
| Valkey | 1.1.1 | Ready | Ready | Paused | Authenticated readiness and owned TCP endpoints. Independent client pending |
| VictoriaLogs | 0.13.15 | Ready | Ready | Ready | HTTP health |
| VictoriaMetrics | 0.53.0 | Ready | Ready | Hold | HTTP health passed. Pi5 controllers restarted during cleanup |
| Plex | Pending | Blocked | Blocked | Blocked | No account claim or playback |

## What the runs establish

Chromium used the production UI on a local, isolated Cluster Desk server based on `2dca2e3`. Each run used a signed, single-package test catalog, its own namespace, network policy and journal. The browser reviewed and confirmed the installation. The server submitted native K3s Helm installs to the real clusters. Installed and Apps showed the accepted operations, and Apps linked back to the correct operation after reload. Browser tests used simulated background desktop data and launcher addresses. HTTP checks used independent local port forwarding.

The harness supplied empty claims and credentials except for Grafana, where the browser created both. The first Seerr run on Kubelab ARM64 selected a different settings claim in YAML. Pi5’s retry used a single claim and verified the one mounted by the live pod. An unused, detached draft volume does not establish a running storage replica. Every recorded fixture was cleaned up. The records retain the original failures and selected reruns. Intermediate diagnostics are described below. No deployed-console acceptance or catalog promotion is implied.

## Retest findings

### Jellyfin

The original package repeatedly hit the 128-instance inotify or process descriptor limit on the same ARM64 worker. Running Jellyfin under a dedicated UID exposed a second error. A formatted 2 GiB Longhorn settings claim had only 1.9 GiB free. An intermediate run with 4 GiB reached readiness but the independent HTTP connection closed. The final check requires two successful responses ten seconds apart from the same pod with zero restarts.

The lab candidate uses the official chart and image, UID and GID 16542, the same filesystem group, no privilege escalation, all capabilities dropped and a read-only media mount. It declares a 4 GiB minimum for settings. Capacity alone cannot guarantee the required 2 GiB of free space on reused storage. Verify ownership and available space before reusing any data. No host limit or existing volume was changed. Both Kubelab targets returned HTTP 200 and `Healthy` twice, including the worker that reproduced the error.

Use the catalog repo’s `intake/labs/jellyfin-nonroot.patch` in an isolated copy. The host fixture accepts only the separate package digest `sha256:06a51f15443d3ecddc5aa8e5a172d1ff9285b89702f76606e64845a267b4a818` when `DESK_TEST_JELLYFIN_NONROOT=1` is set. This test digest was never published. Preview revision 5 subsequently published the same configuration as package 1.0.2 under a new digest.

### Kubelab SSD

The AMD64 node lacks the Longhorn CSI driver. The temporary non-default class used the dedicated x86 local provisioner, WaitForFirstConsumer binding and Delete reclamation. The fixture pinned its name and UID with `DESK_TEST_X86_CLASS` and `DESK_TEST_SSD_UID`. The reserved node toleration applied only to the test placement. The read-only library was bound by a disposable unprivileged consumer before selection. Grafana tested creating a delayed claim directly in the browser.

All ten storage profiles passed. Each check matched the mounted PVC UID, PV class, reclaim policy, SSD directory, node affinity and actual workload architecture. Local directory capacity is not evidence of a per-volume quota. The temporary class was removed after all associated PVCs and PVs disappeared. The fixture later gained additional class-label, default and retention checks in `3597fef`. Those checks passed local compilation after the live runs. The original retaining class, taints and defaults were unchanged. Future AMD64 installs need their own approved storage path.

### Pi5

The Seerr retry validated the active replica on NVMe and returned the public settings response. Headlamp and VictoriaLogs also passed. Renovate returned a successful resource request but the browser stopped before confirmation. Capture the browser failure on retry. No CronJob was counted.

VictoriaMetrics recovered from a read timeout without replaying the install. Its HTTP check passed. During cleanup at 07:13 UTC, six controllers restarted after losing leadership. K3s logged slow SQL and deadline failures. Full I/O pressure reached 48% over ten seconds. The runtime and database remained on microSD. These observations correlate with storage stalls but do not isolate a single cause. The guard stopped Valkey before namespace creation.

Require healthy controller replicas and unchanged restart counts through cleanup. The expanded guard checks all eight pods across six deployments, including virt-controller, virt-operator, virt-template-controller, cdi-deployment, cdi-operator and csi-attacher. Keep one app at a time with SSD-backed PVCs. Seven subsequent read-only checks from 07:15:41 to 07:18:48 UTC found all eight controller pods ready with unchanged UIDs and restart counts. This verifies recovery at idle. Testing remains paused.

## Remaining acceptance

Repeat against signed-in deployed hosts using actual console permissions, catalog and routes. Check operation identity after reload in both lists, direct Open where supported, protocol-specific tasks, safe recovery and retained data. Preserve separate results for CLI chart tests, browser installation and deployed acceptance.
