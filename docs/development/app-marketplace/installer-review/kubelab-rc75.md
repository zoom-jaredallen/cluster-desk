# Kubelab RC75 Marketplace qualification

19 December 2026 UTC · [Release](../../../validation.md#15-rc75-guided-marketplace-installer) · [Earlier isolated runs](managed-preview-5.md)

**12 of 12 eligible applications passed the shared console checks.** Chrome submitted 11 fresh installs through the deployed RC75 Marketplace between 10:46 and 11:08. Seerr was already in use and passed a separate launch and refresh check. Eleven services reached endpoint readiness. Renovate remained suspended. Plex remained pending and Pi5 stayed paused.

This is one mixed-architecture deployment. See the [isolated matrix](managed-preview-5.md) for earlier per-architecture results. Open WebUI on ARM64 remains unverified.

## Why controllers restarted

The incidents are consistent with memory pressure and repeated reads from the system disk on one ARM64 worker. The strongest correlate was mapped memory in three gVisor development sandboxes outside the Marketplace. A second incident occurred while Marketplace installations were paused. The first Open WebUI cold start added load, but the repeat rules it out as a necessary trigger.

| UTC | Available GiB | Shared GiB | Three sandboxes mapped GiB | eMMC busy over 2 min | I/O wait over 2 min |
| --- | ---: | ---: | ---: | ---: | ---: |
| 09:35 | 0.88 | 22.43 | 22.36 | 82% | 7% |
| 09:36:30 | 1.37 | 22.46 | 22.37 | 100% | 35% |
| 10:05 | 0.84 | 22.88 | 22.84 | 80% | 9% |
| 10:08 | 13.64 | 10.22 | 10.30 | 99% | 48% |
| 10:54 | 11.94 | 11.82 | 11.87 | 0.5% | 0.08% |

Node exporter stopped reporting during each incident. The last sample before a gap cannot establish the true low point. The three-minute increase in major page faults peaked near 215,000. The CDI controller logged a lease renewal timeout and loss of leadership. Cluster API GET p99 stayed below 50 ms in available samples. There was no observed rise in kernel OOM kills. At 10:07 two development containers restarted, mapped memory dropped sharply and the worker recovered. The underlying cause of the memory growth remains unconfirmed.

The regular pod memory hierarchy missed a large part of the usage. Match cAdvisor system slice identifiers to pod UIDs and container IDs and compare mapped memory with host shared memory. One sandbox mapped over 10 GiB despite a 2 GiB pod container limit. The runtime owner should check actual cgroup placement and memory enforcement on workers 5 and 6. Alert on low available memory together with major fault rate, disk busy time and stale scrapes. Avoid restarting other users’ development sessions without coordination.

## Test conditions

The deployed RC75 console used signed Preview 5 and its existing private mirror. The UI prefers the lab identity when both sources contain the same version and digest. Sign against the identity shown to the operator. Grafana and VictoriaLogs also needed temporary GET access to their two exact Helm installer binding names for conflict checks.

The test used one confirmation at a time. Before submission, require stable controllers, ready nodes without pressure, fresh metrics, more than 5 GiB available on every node, less than 10% I/O wait and leases younger than 18 seconds. These thresholds describe this run. They are not default scheduler constraints. Pause on an unexpected restart. Verify the operation ID against the K3s HelmChart annotation and compare both its archive and Helm values to the approved bytes. Reload Installed and Workspace Apps. Independent loopback probes check service behavior separately from browser launch.

The original eMMC volumes and Seerr installation stay in place. New application data uses NVMe-backed Longhorn claims or the dedicated AMD64 SSD class. K3s image storage is unchanged. Existing lab test credentials are reused by reference. No public routes, account claims or automatic application upgrades are part of this run.

## Installation findings

* Grafana needed the named ConfigMap dry run allowed during review. Keep the exception specific to the object, service account and dry run. The installation itself proceeds through K3s.
* The AMD64 SSD class uses delayed binding and restricts eligible topology. RC75 requires an empty topology list for a pending claim. Review stopped before confirmation. A transient pod with a read-only mount ran `/bin/true` on AMD64 to let the scheduler select the volume. The pod was removed, the volume and claim identities checked, and a replacement signature approved the same claim as bound. The storage class, taint, Helm archive and values were unchanged.
* Improve the planning error to identify the incompatible storage topology. Offer existing bound claims when delayed provisioning is unsupported. Add coverage for topology-restricted classes, a changed claim UID and insufficient storage. Preserve scheduler placement and reject incompatible or unknown placement.
* These tests cover the signed existing-claim path, including real storage selection, and previously provisioned credential references. They do not establish that the UI can generate every secret, provision every storage class, or install edited values.

## Application checks

| Application | Platform | Evidence |
| --- | --- | --- |
| Headlamp | ARM64 | HTTP health returned 200 |
| Renovate | Suspended | No schedule run or active Job |
| Valkey | ARM64 | Authentication, denied operations, key write and read |
| VictoriaLogs | ARM64 | HTTP health, inserted and queried a synthetic log |
| VictoriaMetrics | ARM64 | HTTP health, submitted and read back a test metric |
| Grafana | ARM64 | Created and retrieved an authenticated dashboard |
| Jellyfin | ARM64 | Both SSD claims mounted, health passed twice |
| Stirling PDF | ARM64 | Health passed. Anonymous rotation returned HTTP 401. Authenticated processing remains open |
| EMQX | ARM64 | MQTT denial, authenticated login and retained message |
| RustFS | ARM64 | Both SSD claims mounted, anonymous denial and authenticated S3 object checksum |
| Open WebUI | AMD64 | Bound SSD volume, HTTP 200 and private landing page after Chrome reload |
| Seerr | ARM64 | Existing installation. Open Seerr reached the expected LAN origin and sign-in or setup page before and after refresh |

## Shared console verification and recovery

The deployed host ran `1.5.0-rc.75+bfc164f40231`. Chrome clicked Install, Configure, Review installation and the final confirmation. Each new operation returned HTTP 202 with the expected namespace and signed package digest. The inspection tools used Kubernetes reads to compare the resulting objects. No test installed an application with a Helm CLI command or a direct Kubernetes write.

After restoring the standard policy, both Marketplace → Installed and Workspace → Apps displayed all 12 without a namespace filter. The 11 new Workspace links pointed to the matching operation and namespace. These private entries offer access information. No new Ingress was created. Only Seerr was tested using a direct Marketplace launch. The newly running app containers showed zero restarts. Seerr retained three older restarts.

Temporary changes in Kubelab were `a90452e1`, `a4398269`, `6660534d` and `5ae09147`. Flux applied `7ac4b550` at Helm revision 173. Its Git tree matches `5f66a79f`. The normal approvals, admission policy, host activity claim and six chart access-control objects were verified. The extra role and binding were removed. Four inactive test ConfigMaps were removed after checking their content hashes, references and resource identities. Use the restored Git revision for recovery. Intermediate Helm revisions depend on temporary configuration that is no longer present.

Preserve the installed applications and their 11 new SSD claims, including the AMD64 class for Open WebUI. The original claim UIDs still match. Reinstallation of the SSD profiles requires new approval. No automatic upgrade was enabled. Anonymous console access returned HTTP 401, and the signed feed reported 13 entries with 12 qualified profiles. At 11:10 all controllers were ready and the last observed container restart was at 10:08:04.
