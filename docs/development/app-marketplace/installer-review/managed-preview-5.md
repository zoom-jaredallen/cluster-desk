# Preview 5 on an isolated Kubelab deployment

[Subsequent shared RC75 qualification](kubelab-rc75.md) records the deployed console checks separately from this architecture matrix.

19 December 2026 UTC · [Per-install evidence](evidence/managed-preview-5.json) · [Shared console baseline](deployed-preview-5.md) · [Earlier fixtures and Pi5](qualification.md)

**23 of 24 installation checks passed.** The managed UI accepted all 24 combinations. AMD64 passed 12 of 12. ARM64 passed 11 of 12. Open WebUI on ARM64 stopped before readiness. The passing results comprise 21 ready services and two suspended schedules. Two additional installs repeated Grafana on AMD64 and VictoriaLogs on ARM64 for functional checks. The test left the shared console untouched.

## What was tested

Chrome opened a running Cluster Desk server in Kubelab, selected a signed catalog entry, configured a fresh namespace, reviewed the plan and clicked Install. No browser requests were mocked. Each successful run required a matching package digest and namespace in the confirmation, a successful controller observation, and the same installation after refreshing both Marketplace → Installed and Workspace → Apps with no namespace filter. The Apps link had to point to the accepted operation ID and target namespace.

The host ran on ARM64. The two columns below describe the **application workload architecture**. The Renovate columns describe installation of a suspended CronJob with the selected placement. No Renovate worker ran.

| Application | Chart | ARM64 | AMD64 | Additional checks |
| --- | --- | --- | --- | --- |
| EMQX | 6.3.3 | Ready | Ready | MQTT login, denial and retained message |
| Grafana | 15.4.0 | Ready | Ready | Generated credentials, admin login and dashboard write/read |
| Headlamp | 0.46.0 | Ready | Ready | HTTP health only |
| Jellyfin | 3.7.0 | Ready | Ready | Two health checks 10 seconds apart, zero restarts |
| Open WebUI | 19.0.0 | Paused | Ready | AMD64 private page reloaded. ARM64 stopped before readiness |
| Renovate | 47.31.1 | Suspended | Suspended | No scheduled execution or repository access |
| RustFS | 1.0.7 | Ready | Ready | S3 object write/read, checksum and anonymous denial |
| Seerr | 3.11.1 | Ready | Ready | YAML claim validation and HTTP settings. ARM64 private page reloaded |
| Stirling PDF | 4.1.0 | Ready | Ready | HTTP health passed. PDF rotation needs authentication on both targets |
| Valkey | 1.1.1 | Ready | Ready | Authenticated read/write, key and command restrictions |
| VictoriaLogs | 0.13.15 | Ready | Ready | Wrote and queried a synthetic log entry |
| VictoriaMetrics | 0.53.0 | Ready | Ready | Wrote and queried a synthetic metric |

## Boundaries

- On the first server the browser opened setup through the app title. After the button fix the browser used Install. Both temporary servers used the production UI and Linux binary, managed mode, a private loopback tunnel, a pinned client certificate and a temporary administrator identity. The tests exercised the real managed authorization path. They did not test the shared ingress login. The original build was `452072b`. Build `13efe4f` corrected the scoped administrator button and ran the subsequent tests. The evidence identifies the build per run.
- The servers verified the exact [published revision 5](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50459500119) from a local cache. Registry refresh was intentionally unreachable in the isolated network. The cache and production signature verifier were real. Neither host imported a test catalog. This does not verify distribution to an existing installation.
- A local preparation tool rendered each pinned upstream archive twice, checked the result and signed short-lived approvals for the exact namespace UID, package, values, storage and placement. Test signing keys stayed off-cluster. The service account could create resources only within the disposable namespaces. The built-in K3s Helm installer still runs with its own elevated role.
- The harness created isolation policies and synthetic prerequisites. Grafana used the product’s resource review and creation flow for both its immutable administrator Secret and 2 GiB claim. Other storage profiles reused new empty test claims. EMQX, Valkey, RustFS and Renovate used existing test Secrets. Grafana rejected a changed Secret reference in YAML. Seerr rejected an unsupported replica count and a missing claim, then accepted a quoted reference to the selected settings claim. These checks cover a fixed replica profile. They do not establish arbitrary scaling or unrestricted YAML editing.
- ARM64 storage checks verified a running Longhorn replica on NVMe-backed storage. AMD64 used a temporary non-default SSD class, delayed binding, node affinity and a fixture-only scheduling exception. Jellyfin used 4 GiB for settings and separate read-only media. No existing volumes were adopted.
- The profiles were cluster-private. Workspace provided **Check access** for services without a verified HTTPS route. Independent HTTP and native client checks used loopback port forwarding. A port-forwarded page is not an Open link. The earlier [shared Seerr result](deployed-preview-5.md) remains separate.
- The harness removed only the test HelmCharts through Kubernetes, checked retained claim identities, then deleted the disposable namespaces and verified PV cleanup. This covers retention on Helm removal. It does not prove UI removal, restoring data after restart, or recovering a failed upgrade.

## Issues found

1. A managed administrator with namespace write access saw **Details** because the catalog used the permission for global Desk settings. The fix uses the installation role and namespace grants for discovery and retains the exact namespace check during setup. Local tests cover an administrator with and without grants, an operator and the unchanged illustrated home screen in both themes.
2. The first review lacked permission for server-side dry runs of rendered objects. The fixture role now permits the exact kinds used by those charts inside disposable namespaces. An authorization check confirmed that creating a HelmChart in the default namespace and reading shared host Secrets were denied.
3. The initial deny-all policy could also block the controller’s installation Job. On AMD64, Open WebUI’s Helm Job retried after losing API access. Allowing Kubernetes API egress only for the corresponding install and delete Jobs let the original operation recover. The user submitted one confirmation. Workload network isolation stayed in place.
4. A pending Grafana volume briefly produced a generic binding error before it became eligible. Show provisioning progress separately from a permanent incompatibility, and re-evaluate when the claim binds. A committed review should continue to require verified storage.
5. Stirling PDF 4.1.0 accepted both installations. Its status endpoint returned HTTP 200 while anonymous PDF rotation returned HTTP 401 on both architectures. An [offline double render](evidence/stirling-secret-references.json) confirmed that the upstream `envs` setting can reference a username and password through `secretKeyRef`. Only the two environment references changed. Adding these to a future signed profile still requires reviewed generation, authenticated processing, credential rotation and restore tests. No credential or rendered secret was written to the report.

## ARM64 hold

The last Open WebUI operation was accepted at 09:31 UTC. The ARM64 worker pulled the image in 144 seconds and the init container completed. The app was still starting when the worker heartbeat fell behind. A request for container logs timed out and the browser never observed service readiness. The fixture was removed. Five unrelated deployments or StatefulSets briefly reported fewer ready replicas. Thirteen containers outside the fixtures showed recent terminations between 09:35:44 and 09:36:20 UTC, including CDI, Flux and storage components. Previous container logs were available for five affected components. Four showed leadership or lease errors and four showed timeouts. The worker had previously reported 92% memory use. These observations do not establish a cause.

During nine recovery samples from 09:37:00 to 09:39:03 UTC, every non-test Deployment, StatefulSet and DaemonSet had its requested replicas ready. All nodes reported Ready without resource pressure. No further container terminations appeared in the sampled statuses. This short observation window cannot establish sustained stability.

Keep installs paused. Before a retry, inspect node resource and disk latency history and controller lease events. Use an approved, capacity-checked SSD worker with explicit placement, preserve image and values pins, separate cold image retrieval from application startup, and monitor controller health continuously through cleanup. Require fresh UI confirmation, ready endpoints, actual ARM64 placement, both refreshed inventories, HTTP health, private browser reload and a stable cleanup window. No Pi5 fallback.

## Cleanup and regression checks

Both temporary hosts, their scoped roles and bindings, test namespaces, volumes and the temporary AMD64 class were removed. The original SSD class and VM scheduling taint were unchanged. Focused Go tests for provisioning, qualification and route permissions passed. The web build, 46 unit tests and 24 focused browser tests passed, including 1,008 mounted palette checks. These tests cover both Cluster Desk themes. The full browser suite and release pipeline were outside this run.

## Still open

The shared GitOps host and real applications were left unchanged. These tests do not authorize production deployment, new package promotion or installed upgrades. Pi5 remains paused and Plex still requires a claim and playback. Before broader rollout, check the shared host’s catalog refresh, private HTTPS launch and recovery with data, and repeat the applicable workflow for each new package. Keep browser acceptance separate from native chart trials in the 100-project tracker.
