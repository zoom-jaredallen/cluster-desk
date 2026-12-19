# Guided installer qualification

19 December 2026 UTC · [Integration review](integrated.md) · [Sanitized run records](evidence/browser-trials.json)

## What the runs establish

The browser submitted 12 eligible packages to Kubelab ARM64. Ten reached ready service endpoints. Renovate installed suspended as intended. Jellyfin failed to start. Two of three attempted AMD64 profiles passed their workload check. The Pi5 trial is incomplete. Plex stays pending. Automatic upgrades remain off.

These are **isolated browser trials**. No application has completed acceptance on the deployed Cluster Desk consoles in this round. The host was built locally from the changes leading to `2dca2e3` over `489f4c5`. The tests evolved during the run. The final local checks ran at `2dca2e3`. The candidate packages came from `cluster-desk-apps` revision `df3576b`. The test server verified a disposable signed catalog containing one pinned package at a time. Each target used its own namespace, network isolation, installation journal and qualification. The browser sent real requests to the local Cluster Desk host, which submitted native K3s Helm installs to the target cluster. Background desktop data and launcher addresses were simulated.

The harness created namespace boundaries and, except for the Grafana creation case, any required empty volumes and test credentials. The operator used the browser to select existing volumes. Seerr used two test claims to prove that a change in the editor affects the real mount. Grafana used the browser for generation and provisioning and an independent client to check the generated administrator login. The other web checks used local port forwarding. All accepted operations appeared in Installed and Apps. The evidence includes one recorded run per attempted target and the standalone Jellyfin retry. It excludes intermediate runs used while fixing the admission and browser tests. Apps was reloaded and linked back to the correct operation. A production launcher destination remains unverified.

## Results

| Application | Chart | Kubelab ARM64 | Kubelab AMD64 | Pi5 ARM64 | ARM64 check on Kubelab |
| --- | --- | --- | --- | --- | --- |
| EMQX | 6.3.3 | Ready | SSD blocked | Paused | Broker and discovery endpoints. MQTT login pending |
| Grafana | 15.4.0 | Ready | SSD blocked | Paused | New immutable admin Secret, 2 GiB Longhorn SSD claim, admin authentication and HTTP health |
| Headlamp | 0.46.0 | Ready | Ready | Paused | HTTP health, no storage |
| Jellyfin | 3.7.0 | Failed startup | SSD blocked | Paused | Browser accepted. Failed startup with an inotify or open-file limit |
| Open WebUI | 19.0.0 | Ready | SSD blocked | Paused | Offline profile, HTTP health |
| Renovate | 47.31.1 | Suspended | Suspended | Paused | Suspended CronJob. No repository access or execution |
| RustFS | 1.0.7 | Ready | SSD blocked | Paused | Two claims and HTTP readiness. S3 authentication pending |
| Seerr | 3.11.1 | Ready | Mount blocked | Paused during checks | Revised the claim in YAML. Verified the actual mount and HTTP settings response |
| Stirling PDF | 4.1.0 | Ready | SSD blocked | Paused | HTTP health. Document conversion pending |
| Valkey | 1.1.1 | Ready | SSD blocked | Paused | Authenticated readiness and owned TCP endpoints. Independent client pending |
| VictoriaLogs | 0.13.15 | Ready | SSD blocked | Paused | HTTP health |
| VictoriaMetrics | 0.53.0 | Ready | SSD blocked | Paused | HTTP health |
| Plex | Pending | Blocked | Blocked | Blocked | No account claim or playback |

## Findings and retest criteria

- **Storage placement.** Kubelab’s AMD64 node lacks the Longhorn CSI driver. The Seerr claim could bind but could not attach to that node. The local x86 SSD class retains data and restricts topology. No existing class was modified. Check the actual target driver and topology before offering a class. Repeat the ten storage-dependent profiles with a compatible disposable SSD policy.
- **Pi5 stability.** Seerr reached owned endpoints and mounted the revised claim. Three monitored CDI and KubeVirt controller restart counters increased by one each. The SSD evidence check could not confirm a unique running replica for each claim. Testing paused, the fixture was removed and seven consecutive observation checks passed. Keep the runtime on its current disk and use only SSD-backed claims. Re-establish stability and prove storage placement before resuming one app at a time.
- **Jellyfin.** The application reported the 128-instance inotify limit or a process file-descriptor limit and entered a restart loop. A fresh retry on the same worker with all other test workloads removed reproduced the exception. The test stopped after confirming the repeat failure. Isolate which limit was exhausted before changing any host setting. Require a ready workload and a successful health request on rerun.
- **Grafana.** Admission filled the downward API version on the pod IP reference. The host now normalizes an omitted version to v1 while retaining the field path and explicit versions in the fingerprint. The browser trial passed with a new immutable Secret and a selected 2 GiB claim. The generated login worked.
- **Release acceptance.** Repeat against signed-in deployed hosts using actual console permissions, catalog and routes. Confirm review, operation identity after reload in both lists, direct Open where supported, protocol-specific tasks, safe recovery and retained data. A successful HTTP probe alone does not meet these criteria.
