# ExternalDNS Marketplace qualification

18 December 2026 · Linux AMD64 and ARM64 · K3s v1.37.3+k3s1

**Publication remains on hold until the stable publisher is enabled.** Kubelab was excluded.

## 1.4.0 authentication on Raspberry Pi 5

The development-signed package has digest `sha256:4b601267e366e6776296fc350fdc4c25705878bb65544fdb12def95446da296c`. The [previous release](../../../internal/catalog/externaldns/experience.json) remains independently pinned. The image lock, shared CRD and three baseline renders are unchanged.

The dedicated single-node Pi ran a test-only Cluster Desk host with the updated Admin UI over a loopback SSH tunnel. Its test build included the Pi and authentication fixtures and disabled Go optimization for the host application package. K3s ran the actual ARM64 controllers against isolated TLS provider APIs and a test resolver. The test host was separate from the installed Cluster Desk Deployment. This run covers direct deployment. Live provider authorization, live 1.4.0 Flux and Sealed Secrets, native AMD64 and stable signing remain separate gates.

| Gate | Result |
| --- | --- |
| Signed Marketplace changes | The Admin UI upgraded 1.3.0 to 1.4.0, rolled back to 1.3.0 and upgraded again. With Site Manager and Secret import in use, a rollback review failed without changing profiles. |
| Authentication | Six focused Go tests passed on the Pi. The UI selected a Site Manager console and site, scoped Route 53 to the supplied PublicZoneId and imported a Cloudflare account token. Only CF_API_TOKEN appeared in the destination Secret. |
| Runtime | Verified the image index, ARM64 manifest and running executable hashes for all four containers. |
| DNS verification | Each reviewed test survived a browser reload, returned 192.0.2.45 through the fixture resolver and passed source removal and cleanup confirmation. Cloudflare also confirmed the A and ownership TXT through the API. |
| Rotation | Verified A and ownership TXT writes with both credential generations. The Cloudflare profile switched to a user token and cleared the import reference. The immediate Cloudflare comparison showed the prior value. Fresh lookups through the Cluster Desk API after reconciliation returned 192.0.2.46 for all three. Restoring the original UniFi credential returned both containers to Ready. |
| Removal and reinstall | Retired unused credentials, removed sources and all three profiles, uninstalled the app, checked the CoreDNS setup control and reinstalled through Marketplace. The original Secret retained its UID and resource version until fixture teardown. The CoreDNS data hash, shared CRD UID, registry UID and boot ID matched baseline. The final registry contains 1.4.0 and zero profiles. No fixture namespaces or DNSEndpoints remain. |

**Environment check.** The separate Cluster Desk Deployment retained its UID but changed from generation 71 at 07:34 UTC to 74 at teardown. Its last Helm spec update was at 07:58:13 UTC. The new ReplicaSet predates the isolated fixture creation at 08:18:36 UTC and the first test request at 08:18:50 UTC. The Deployment was Ready at generation 74. The full-window generation check therefore differed from baseline. The DNS run used its own binary throughout.

**Local validation.** The offline render reproduced the signed package byte for byte. Catalog, DNS application and Git tests, API generation checks, framework checks, 37 web unit tests and 39 DNS and Marketplace browser tests passed. The browser and framework runs were repeated after workstation resource contention. The local Go run disabled optimization for the app package and omitted debug symbols.

To repeat the authentication variant, use the [isolated fixture](../../../scripts/marketplace/dns-pi/fixture.yaml) with the [synthetic Secret](../../../scripts/marketplace/dns-pi/auth-fixture.yaml), the onboarding resolver and the tagged qualification server. Set `DNS_PI_AUTH=1` and `DNS_PI_CLOUDFLARE=1` for [the browser runner](../../../web/tests/dns-pi.mjs). The `blocked-auth` action requires an upgrade from 1.3.0 followed by all three fixture connections. Record the input Secret UID and resource version before connecting and compare both after removal. Never supply production tokens to the simulator.

## 1.3.0 DNS experience on Raspberry Pi 5

**Development build.** The signed recipe has digest `sha256:9f9e3a1910be8ff3725590b849901b73246c3d477a98c57ff89e17af97081f9f`. Its only change from 1.2.0 is the version. The independently pinned 1.2.0 recipe remains available for rollback. The UI and server changes require this Cluster Desk build.

The browser used the tagged qualification host on the dedicated ARM64 Pi through a loopback tunnel. Actual K3s workloads communicated with isolated TLS provider simulators. The test overlay directed only the synthetic profile lookups under `.desk.test` to a local DNS responder. No customer DNS credentials, production publishing keys or live zones participated.

| Gate | Evidence |
| --- | --- |
| Marketplace | Upgraded the installed 1.2.0 application to 1.3.0. Connected UniFi, Route 53 and Cloudflare through the Admin UI using direct delivery. Rolled back to 1.2.0 with all three profiles and upgraded again. Both transitions preserved profile identities. |
| Record identity | Browser fixtures distinguished same-name A and AAAA records and checked layout at 320, 390, 768 and 1366 pixels. Hiding Type left targets, sources and last observations visible. |
| Diagnostics | After a Cloudflare update the browser showed the saved `192.0.2.46` alongside the simulator’s previous `192.0.2.45` answer. The provider then recorded the replacement address. |
| Test recovery | The first pass caught a premature inventory request, stale revisions after controller status changes, and incorrect handling of a wrapped Kubernetes 404. Resumed the original test names across host restarts. The API blocked early acknowledgement and profile removal. Compared A answers on all three profiles and read back Cloudflare ownership TXT. Removed sources, cleared only those A and TXT names from the simulators, then acknowledged cleanup in the UI. |
| Credentials | All three profiles published `192.0.2.45` with the initial credentials and `192.0.2.46` with the replacements. Rolled UniFi back. Profile and application removal were blocked while in use. |
| Final pass | With the fixes in place, repeated rollback and upgrade and completed fresh tests without restarting the test host. All three survived reload, matched the resolver and completed reviewed removal and cleanup. UniFi used the restored credential. Route 53 and Cloudflare used their replacements. All four running ARM64 binaries matched the reviewed hashes, with zero container restarts at the checks. |
| Teardown | Removed all three profiles and uninstalled the app. Confirmed the built-in CoreDNS setup remained available, then installed 1.3.0 fresh via Marketplace. Verified the exact digest, empty registry of profiles, no DNS sources, unchanged CoreDNS data, shared CRD and registry UIDs, and unchanged existing Cluster Desk Deployment UID and generation. Removed the qualification host, simulators, temporary keys and all four fixture namespaces. The boot ID stayed unchanged. |
| Local checks | Offline recipe rebuild and signature verification, focused Go and race tests, API contracts, framework validation, UI build, 37 web unit tests and 38 DNS and Marketplace browser tests passed. |

For repeat runs use [the onboarding fixture](../../../scripts/marketplace/dns-pi/onboarding-fixture.py) and the [browser driver](../../../web/tests/dns-pi.mjs). Record each created namespace UID in the private Pi run directory. With `DNS_PI_CLOUDFLARE=1`, point `DNS_PI_CLEAR_TEST` at a wrapper that runs [clear-test.sh](../../../scripts/marketplace/dns-pi/clear-test.sh) there with the profile ID. This simulates the provider console step. It only interacts with the isolated test process. Use `resume-dns` after interruption and `confirm-cleanup` after verifying the fixture records are gone.

The following section covers the separate live Flux and Sealed Secrets run for 1.3.0. Earlier results are version specific.

## 1.3.0 live GitOps on Raspberry Pi 5

**Passed on 18 December 2026.** The Admin UI installed the development-signed 1.3.0 package through Marketplace on the dedicated single-node ARM64 Pi. The run used K3s v1.37.3+k3s1, Flux source-controller and kustomize-controller v1.9.4, and Sealed Secrets 0.41.2. The package digest was `sha256:9f9e3a1910be8ff3725590b849901b73246c3d477a98c57ff89e17af97081f9f`. The tagged qualification host was built from the working tree based on `4f51644` with SHA-256 `489b2ea5f118d587838d009340bfe16f6b8e35273cc462b68b7f9dd19c3c957d`.

Flux fetched real commits from a private repository on the Pi with no external remote. A test adapter handled the GitHub commit API. The three ARM64 controllers used isolated TLS provider simulators and a local DNS responder for synthetic names. This run covers in-cluster reconciliation. Live GitHub authorization, live DNS provider access, public propagation, native AMD64 and production publisher signing remain separate.

### Git revisions and credential checks

For each of 13 profile commits after seed `ef2a96f8ebc5`, the [Flux verifier](../../../scripts/marketplace/dns-pi/verify-flux.sh) matched the full commit ID returned by Cluster Desk to both the source artifact and the applied Kustomization revision. The table shows the first 12 characters.

| Provider | Connect | Rotate | Roll back credential | Retire unused credential | Remove |
| --- | --- | --- | --- | --- | --- |
| Cloudflare | `919b8f1a5fd6` | `2079c1333f57` | `3c9b886627c4` | `a37774157ec3` | `a1e3d557b3da` |
| UniFi | `8c2cd7c2e391` | `a1a418fe674d` | Not exercised | `53a1d9426616` | `e9b1b96f0e8e` |
| Amazon Route 53 | `fca50d920b7e` | `3cdee2028010` | Not exercised | `5fdd5a1c757b` | `3c3128d496e7` |

- **Sealed Secrets.** Every active Secret was immutable, owned by the synced SealedSecret and referenced by the Deployment. The controller rejected a copy of the Cloudflare ciphertext under another name. It created no Secret for that copy.
- **Interrupted reconciliation.** With only the isolated Kustomize controller paused, Flux fetched `2079c1333f57` while the applied revision stayed at `fca50d920b7e`. Cluster Desk rejected premature credential retirement. Kustomize applied the same rotation commit after restart without a second submission.
- **DNS and rotation.** All three profiles resumed a reviewed test after browser reload, matched the resolver answer and completed source removal and cleanup confirmation. The provider simulators recorded A and ownership TXT writes at `192.0.2.45` with the original credentials and `192.0.2.46` with the replacements. A fresh Cloudflare test after rollback confirmed the restored credential could publish both records. The UI separately verified Cloudflare A and TXT ownership by API. All four running binaries matched the reviewed ARM64 hashes at provisioning, rotation and retirement checks, with zero restarts on the checked pods.
- **History and pruning.** The private repository passed integrity checks. The linear history audit checked file scope, namespaces, encrypted fields and Deployment references. It found no plaintext fixture credentials, private keys or Secret manifests. Flux pruned the workloads, profile access rules, SealedSecrets and Secrets for all three profiles. Only the seed ConfigMap remained in the Kustomization inventory. The UI completed each disconnection.
- **Final state.** Marketplace uninstall and fresh installation passed, leaving the exact signed 1.3.0 registration with zero profiles and DNS sources. The run removed all five isolated namespaces, eight temporary CRDs, two temporary ClusterRoles, test listeners and keys. CoreDNS data, shared DNSEndpoint CRD and registry UIDs, existing Cluster Desk Deployment UID and generation, cluster-wide RBAC and CRD inventories matched the baseline. The Pi retained the same boot ID and reported no throttling at completion. The only namespace delta was an unrelated `cd-pi-store-7401` namespace, left untouched.

The [offline package check](../../../scripts/marketplace/check-external-dns.sh) also passed the deterministic rebuild, signature verification and focused Go tests. The existing Cluster Desk deployment was left in place. Publication remains on hold.

## 1.2.0 shared onboarding and Cloudflare on Raspberry Pi 5

**Direct Marketplace qualification passed with simulated provider APIs.** Working tree based on `4f51644`. The development-signed bundle has SHA-256 `b719a5bd333619b6f6272951a8c2c7702032abe0101559a1abe61c557534e983`. Two offline renders matched the embedded package. The application template schema, signature, exact version-specific profile set and historical digests were checked. No publisher or catalog changes were made.

| Gate | Evidence |
| --- | --- |
| Marketplace migration | Installed 1.1.0 with a simulated UniFi profile. The final lab host upgraded to 1.2.0, rolled back to 1.1.0 and upgraded again with the profile intact. Connected Route 53 and Cloudflare. Marketplace rejected rollback with Cloudflare installed. |
| Onboarding and verification | The three real ARM64 controllers wrote A records and ownership TXT to isolated TLS fixtures. The Admin UI observed all three addresses through the test resolver and removed the test sources. The additional Cloudflare API check verified the exact DNS-only address and profile TXT owner with an explicitly supplied read token. |
| Cloudflare lifecycle | Created an A source at 192.0.2.45. Removal and uninstall were blocked while in use. Rotated credentials and observed the replacement A value 192.0.2.46 and ownership TXT with the new token. Rolled credentials back, retired the alternate credential and removed the source. |
| Images | Four running executables across the three profiles matched the prior reviewed ARM64 hashes and unchanged image lock before and after the lifecycle tests. Both checks found ready containers and zero restarts. Trivy 0.76.1 with the 18 December database reported zero medium or higher findings for all four pinned controller and webhook manifests across ARM64 and AMD64. |
| Cleanup | Removed all three profiles, uninstalled and installed 1.2.0 fresh via Marketplace. Confirmed the exact registered digest and zero profiles. Removed the isolated fixture namespaces and stopped the test host. The CoreDNS ConfigMap data hash, shared API UID and registry UID matched. |
| Local checks | Focused Go race tests including GitOps and SealedSecret manifest lifecycle against a temporary Git repository and simulated reconciliation, 37 web unit tests, 34 DNS and Marketplace browser tests, responsive UI inspection, API generation and release checks. |

The first rehearsal exposed a test name allowlist limited to two suffixes, repeated Cloudflare pages and a fixture that rejected the delete/create batch used to replace an address. A transient review refusal while other controllers were rolling out left one test source. Its exact identity was checked and it was removed through review and confirmation. The final run used a fresh fixture and waited for all controllers before verification.

The original host generation check detected a separate scale down and up of the existing Cluster Desk Deployment during rehearsal. Its UID was unchanged. ReplicaSet events show the last scale-up around 04:01 UTC, before the final run started at 04:04 UTC. The host was healthy at generation 68 after testing. No production host upgrade was performed. The tagged test host and temporary resolver were separate from that Deployment.

For another isolated run, use [the test fixture generator](../../../scripts/marketplace/dns-pi/onboarding-fixture.py) with the tagged test binary and set `DNS_PI_CLOUDFLARE=1` for the [lifecycle driver](../../../scripts/marketplace/dns-pi/lifecycle.sh) and runtime verifier. The driver requires a fresh, dedicated lab. The targeted upgrade run above used individual browser actions and preserved the existing pod DNS configuration.

**Open gates.** Live Cloudflare dashboard consent, permission boundaries, revocation and public propagation require a scoped token, delegated test zone and separate control zone. UniFi and Route 53 were also simulated. Live GitHub and native AMD64 testing for 1.2.0 remain open. The Pi GitOps run below used local Git and simulated provider APIs. The bundled development app requires the matching host and preloaded images. Stable publication remains on hold.

## 1.2.0 live GitOps on Raspberry Pi 5

**Passed on 18 December 2026 after recovery from a power interruption.** All three profiles passed provisioning, DNS verification, rotation, credential retirement and removal. The Admin UI used the installed development-signed 1.2.0 package above on the dedicated single-node ARM64 Pi. The tagged qualification host was built from the working tree based on `4f51644` with SHA-256 `1ec22bd99c77dfb86b7acab6d1ae78feeed36e10a1b347f05fb2c329a1843fd1`.

The Pi ran Flux source-controller and kustomize-controller v1.9.4 and Sealed Secrets 0.41.2. A test adapter handled the GitHub commit API against a fresh Pi-hosted Git repository without a remote. Flux fetched actual commits from this repository. The test build restricted the lab repository identity to its local URL, routed provider traffic to isolated TLS fixtures and used a test resolver for three synthetic zones. The lab supplied the sealing certificate, namespace watch scope, controller permissions and fixture CA. Production GitOps requires an authorized repository, a matching Flux source and pruning Kustomization, and a Sealed Secrets controller with access to each profile namespace.

### Revision checks

For each profile commit, the [Flux verifier](../../../scripts/marketplace/dns-pi/verify-flux.sh) matched the full reviewed commit to the Git head, source artifact and applied revision. Both Flux resources reached Ready. The table shows the first 12 characters of each commit after seed `cfead6304ec8`.

| Provider | Connect | Rotate | Roll back credential | Retire unused credential | Remove |
| --- | --- | --- | --- | --- | --- |
| Cloudflare | `6865c5eb2d54` | `9c8b0d50dbe0` | `7dd1116973ab` | `4b81c595a554` | `78cb4718019c` |
| UniFi | `4e9da3354270` | `2c557b14e40e` | Not exercised | `778c3fd790be` | `70245c244945` |
| Route 53 | `e0357f720d67` | `37bdbe8fd4b3` | Not exercised | `0f06b3ca75f1` | `c02b74207150` |

- **Provisioning and credentials.** The first Cloudflare confirmation returned HTTP 409 during the Flux readiness check. It left no commit or profile namespace. A fresh review succeeded. Each active Secret was immutable, owned by the synced SealedSecret and referenced by its Deployment. The controller rejected a copy of the Cloudflare ciphertext under another name and created no Secret for it.
- **Recovery.** With the isolated Kustomize controller paused, the source fetched the Cloudflare rotation commit. The Admin UI blocked credential retirement while the applied revision lagged. On restart, Flux applied the same commit without a second submission.
- **DNS and rotation.** All three controllers wrote A and ownership TXT records with the original credentials and changed the address from `192.0.2.45` to `192.0.2.46` with replacement credentials. The UI verified DNS answers against the fixtures. After Cloudflare credential rollback and retirement of the replacement, a new verification record confirmed the original token worked. The UI also checked the Cloudflare A record and TXT owner through the fixture API. UniFi and Route 53 kept their replacement credentials. Runtime checks at provisioning, rotation and retirement matched all four ARM64 executables to their expected hashes. Each check preceded the power interruption and found zero restarts.
- **History audit.** All 13 profile commits formed a linear history from the seed. The audit checked changed files, profile namespaces, sealed fields and Deployment credential references. It found no plaintext fixture keys, private keys or Secret manifests.

### Completion after power recovery

The Pi lost power after Flux pruned Cloudflare and UniFi. After restoring pod networking, the operator verified the cluster and namespace identities, host checksum, repository integrity and 12 existing commits. The isolated Git server, TLS fixtures and tagged host restarted. Both Flux controllers reconciled the UniFi removal at `70245c244945`. The remaining Route 53 controller became ready with its synced, immutable Secret.

The Admin UI committed Route 53 removal at `c02b74207150aeff1ed125cecf0482c5fc74b2e0`. Flux fetched and applied that revision and pruned the profile. Only the seed ConfigMap remained in the Flux inventory. The first uninstall check timed out because the registry still showed UniFi in the removing phase after the outage, despite an earlier successful UI confirmation. After verifying the original UniFi removal commit and absence of its resources, the operator used **Finish removal** again. This cleared the registration without another commit.

Marketplace uninstall and fresh installation passed with the same signed 1.2.0 digest, zero profiles and zero DNS sources. The CoreDNS data hash, shared DNS API UID and registry UID matched the baseline. Cleanup removed all five isolated namespaces, temporary controller CRDs and ClusterRoles, lab listeners and test keys. Cluster-wide CRD and RBAC inventories matched the baseline.

Two unrelated changes remained. Helm advanced the existing Cluster Desk Deployment from generation 68 to 69 at 05:52:50 UTC. Its UID stayed the same and the rollout completed. A separate `cd-pi-store-7302` namespace appeared at 05:53:34 UTC. Both were left in place.

### Pi 5 restart investigation

On 18 December the Pi repeatedly reached about 30 seconds of Linux uptime. New boot IDs appeared about 61 seconds apart. On four consecutive boots the firmware boot count was 1 and the RTC started at 00:00:14 UTC on 1 January 1970 before time synchronization. Raspberry Pi documents that [the counter survives resets and clears when power is disconnected](https://www.raspberrypi.com/documentation/computers/config_txt.html#boot_count). This points to repeated loss of board power. The failing component has not been isolated.

The firmware reported a 3 A source, a zero [PMIC reset bit field](https://www.raspberrypi.com/documentation/computers/configuration.html) and no USB overcurrent flag. During one boot, 34 input samples from 11.6 to 28.7 seconds ranged from 4.812 to 4.902 V. No throttling flags appeared. Sampling over SSH cannot capture the instant power disappears. The runtime watchdog and Ubuntu boot-switch service were inactive. The captured log stream contained no shutdown request, panic or storage error before disconnect. The same symptom occurred with K3s stopped.

**After the USB-C supply change**, the Pi kept one boot ID through recovery and qualification for over seven minutes. Across 53 samples, the input ranged from 4.801 to 4.996 V with no throttling flags. The firmware reported 1.5 A available from the replacement source. This short run established stability for the test window only. Raspberry Pi [recommends the 27 W adapter](https://www.raspberrypi.com/documentation/computers/raspberry-pi.html#power-supply) for the Pi 5.

**Pod networking needed separate recovery.** Flannel could not allocate an address. All 253 pod IP files in the [host-local IP allocator](https://github.com/containernetworking/plugins/blob/main/plugins/ipam/host-local/backend/disk/backend.go) were empty and predated the current boot. There were no ready sandboxes, running container tasks or attached bridge interfaces. With the allocator lock held, the operator rechecked those conditions and moved just those files to a root-only backup on the Pi. K3s then recreated the pod networks. At the post-cleanup check, all 34 running pods were ready and all 34 address reservations matched live sandboxes. CoreDNS and Cluster Desk were available.

## 1.1.0 guided onboarding on Raspberry Pi 5

The signed development bundle rebuilt byte for byte with digest `sha256:925444886996e698bf7a8bd87895efab4d7a8e1d172e36045ce536470f5d239f`. The host used the working tree based on `4f51644`. The signed 1.0.3 and 1.1.0 image locks, shared CRD and controller renders matched. The earlier image scan supplied the ARM64 manifest and executable checksums. This run did not perform a new vulnerability scan.

| Gate | Result |
| --- | --- |
| Marketplace on the Pi | Upgraded an empty 1.0.3 registration to 1.1.0, rolled back to 1.0.3 and upgraded again. Uninstalled and installed 1.1.0 fresh. |
| Direct provider setup | Both simulated providers connected through the guided UI. Three executable hashes matched. Both runtime checks showed zero container restarts. |
| DNS verification | Both simulators accepted A and ownership TXT writes. The test resolver returned the expected A result for each randomly generated hostname. The wizard removed each source and warned about retained provider records. |
| Cleanup | Removed both simulated profiles and uninstalled the test package. Removed all three fixture namespaces, local test servers and temporary keys. The CoreDNS configuration, registry UID and shared API UID matched. |
| Live handoff | A separate regular ARM64 build installed 1.1.0 through Marketplace using the preloaded images. Both provider entry screens opened without sending keys. |

An attempted rollback after a fresh installation initially failed the driver because there was no previous registration. The final check explicitly verified that no rollback was offered. A separate run exposed a missing **Verify DNS** action when returning to a connected profile. After adding it, both browser verification flows passed on the Pi. An independent deployment generation check detected a change to the pre-existing Cluster Desk deployment from 58 to 65. Its UID was unchanged and both services were available. The qualification host ran separately.

For reproduction, run [onboarding-fixture.py](../../../scripts/marketplace/dns-pi/onboarding-fixture.py) from the repository root with a new private output directory. Use its Go overlay only in the tagged Pi test build and its generated fixture in place of the standard TLS simulator. The test resolver listens on loopback UDP 21444 and serves the two synthetic zones from the TLS fixtures' current data. The [browser driver](../../../web/tests/dns-pi.mjs) supports `verify-dns qaunifi` and `verify-dns qaaws` with both profiles ready. Use only isolated fixtures. The regular live binary excludes the overlay and the test tag.

This qualification used simulated TLS providers and isolated DNS replies. Real provider authorization, public propagation, a hosted AWS stack launch, live GitOps, native AMD64 and stable delivery remain outside this 1.1.0 run. The [AWS quick-create tests](../../../web/tests/route53.test.ts) use local responses. The live wizard offers template download and console upload while publication is held.

## Earlier 1.0.3 results

The bundled 1.0.3 development package passed the direct Marketplace gate on native AMD64 and on the dedicated ARM64 Pi. Both used preloaded images and simulated TLS provider endpoints. Kubelab was excluded.

**Pi upgrade and rollback passed.** Both direct and GitOps installations completed the [version change sequence](#102-to-103-upgrade-and-rollback) with active UniFi and Route 53 profiles.

## 1.0.2 to 1.0.3 upgrade and rollback

On 18 December 2026 the Admin UI completed three version changes per delivery mode on the dedicated Raspberry Pi 5. Both runs used the same candidate lab binary built from the working tree based on `4f51644`. Each run began with an installed 1.0.2 package and two active profiles. The registry retained the source digest until the administrator confirmed readiness. Each GitOps change updated both manifests in a single commit. Flux fetched and applied the exact revision shown.

| Admin action | Installed version after confirmation | Direct | GitOps revision |
| --- | --- | --- | --- |
| Upgrade | 1.0.3 | Passed | `755bc69726f9` |
| Roll back | 1.0.2 | Passed | `efe5aec802c4` |
| Upgrade again | 1.0.3 | Passed | `301bd5e2cd47` |

All 12 replacement pods were ready with zero container restarts at verification. The 18 runtime checks matched the expected ARM64 manifests and binaries. Only the startup, liveness and readiness probes changed. The namespace, Deployment, RBAC, service account, immutable Secret, DNSEndpoint and shared API identities were preserved. The DNS sources, profile configuration and CoreDNS configuration stayed unchanged.

Git rollback restored both files byte for byte. Repeating the upgrade reproduced the first upgrade's files. Each Secret remained owned by its synced SealedSecret with unchanged encrypted data. After the final upgrade in each delivery mode, both TLS simulators received the A record change from `192.0.2.45` to `192.0.2.46`. The administrator removed the sources, disconnected both profiles and uninstalled ExternalDNS through Marketplace. The built-in CoreDNS record still resolved after each uninstall.

The lab used live Flux v1.9.4 and Sealed Secrets v0.41.2, preloaded images, scoped test grants and a local Git repository with no remote. A test adapter handled GitHub requests. This run excludes live GitHub, provider authorization, public propagation, mixed delivery modes and stable catalog distribution. See the separate [GitHub-backed fresh install](#103-live-gitops-on-raspberry-pi-5).

During rehearsal, the browser driver needed an unambiguous confirmation button selector. The first GitOps review rejected a manifest whose trailing newline changed during serialization. That review stopped before the version commit. The corrected serializer preserves the original formatting.

After cleanup the Pi was Ready and both CoreDNS and Cluster Desk were available. The main CoreDNS configuration, namespace list, cluster RBAC names, CRD names and workload identities matched the baseline. No new image references remained. The cache had lost 21 unrelated references before test image removal. The cleanup left unrelated images alone.

### Reproduction and evidence

The upgrade offer was checked at desktop and mobile widths of 1280 and 390 pixels. Neither view required horizontal scrolling.

The 1.0.2 fixture used the archived payload and a new, separately pinned development signature. Its original signature was unavailable. The older lab host installed it through Marketplace. The candidate used the existing 1.0.3 signed package without changing its bytes. The test switched only the loopback server between host builds. The administrator used Marketplace for the entire application lifecycle. Observers used the cluster API to check the results without editing the registry, replacing credentials or recreating profiles.

1. Start the earlier lab host on the dedicated Pi. Create the CoreDNS zone and test record. Install ExternalDNS, connect UniFi and Route 53, and create an A source in each profile through the UI. For the GitOps run, start with a fresh isolated pair of namespaces, enable Flux in the wizard and verify each commit before continuing.
2. Capture the [upgrade baseline](../../../scripts/marketplace/dns-pi/verify-upgrade.py) on the Pi in the private fixture directory with delivery mode `direct` or `git` and phase `start`. Keep the same cluster, namespaces, registry and DNS sources throughout the three transitions.
3. Switch to the candidate lab host. Use the [browser driver](../../../web/tests/dns-pi.mjs) with `version 1.0.3`. Wait for Flux to apply the exact Git head where applicable, then wait for both Deployments. Run the [runtime verifier](../../../scripts/marketplace/dns-pi/verify-runtime.py) and the upgrade verifier with phase `upgrade`. Use `finish-version 1.0.3` to confirm readiness and record the new version. Repeat with 1.0.2 and phase `rollback`, then 1.0.3 and phase `again`.
4. Verify that the recorded digest only changes after completion. Check the namespace, controller, service account, RBAC, Secret, source and shared API identities. Compare non-probe Deployment configuration, CoreDNS, credential references and DNS records. For GitOps compare SealedSecret ownership, encrypted data and file contents in each revision. Confirm that removal and uninstall still work and the built-in zone resolves.

The [recovery test](../../../internal/app/dns_upgrade_test.go) exercises stale review rejection, a lost patch response, restart, delayed readiness and controller identity replacement against a simulated Kubernetes API. The [Git lifecycle test](../../../internal/app/dns_git_test.go) checks byte-preserving round trips with both active and rotating credentials. The [catalog test](../../../internal/catalog/externaldns/package_test.go) compares both pinned releases and rejects changes outside the supported migration.

## 1.0.3 live GitOps on Raspberry Pi 5

**Passed on 18 December 2026.** The ARM64 test server used the Cluster Desk working tree based on `4f51644`. The package rebuilt byte for byte and the embedded development signature verified. All 26 browser actions passed in sequence, including the two GitOps removal confirmations. Every action checked the same 1.0.3 digest as the direct gate. The GitHub client wrote to a temporary private branch. Flux source-controller and kustomize-controller v1.9.4 and Sealed Secrets v0.41.2 ran on the Pi.

The [GitHub gate](../../../scripts/marketplace/dns-pi/verify-github.sh) and [Flux verifier](../../../scripts/marketplace/dns-pi/verify-flux.sh) matched the branch head, fetched revision and applied revision. Each active Secret was immutable and owned by the corresponding synced SealedSecret. The table gives the first 12 characters of each applied commit after the initial seed `b9cfd4546c6b`.

| Operation | UniFi | Route 53 |
| --- | --- | --- |
| Connect | `0686f1aedb05` | `2baca4e268a3` |
| Rotate | `ee2d89bc71c0` | `d151ef0fd028` |
| Concurrent change | Shared branch | `c72063346dc3` |
| Roll back | `7099e6a79f4b` | Kept replacement |
| Retire unused credential | `5b10ec51df94` | `4e5fa02ffc9e` |
| Remove | `bfe616a85aef` | `928aeef8d42f` |

Both TLS simulators accepted A and ownership TXT writes for `192.0.2.45` and then `192.0.2.46` with replacement credentials. All six running executable and manifest comparisons passed across the two generations. All three UniFi pods and two Route 53 pods reached readiness with zero restarts and no overlapping ready writers within a profile.

GitHub rejected a stale branch head. After Flux reconciled the concurrent change, Cluster Desk declined the earlier retirement approval with HTTP 409 and the Route 53 profile stayed unchanged. After rollback and retirement each controller referenced its sole remaining Secret. The UI blocked premature removal. Flux pruned both profiles, leaving only the seed ConfigMap in its inventory. The CoreDNS lookup succeeded after uninstall and again after reinstall and removal.

GitHub verified all 11 commits. A review of 13 distinct file contents found encrypted provider fields and no plaintext Secret manifests or fixture key markers. The read-only deploy key and branch were removed. Main stayed at `d917382c1bfb`. As in the earlier GitHub run, the workstation supplied authentication through a constrained relay and the lab supplied namespace grants, test CA mounts and host aliases. This run did not qualify production token onboarding, live provider authorization, public DNS propagation or stable catalog delivery.

## Historical upgrade failure on Raspberry Pi 5

**Resolved by the version-aware workflow above.** The upgrade test used the archived 34,165-byte 1.0.2 payload with the digest recorded below. Its original signature was unavailable. An isolated build used a temporary development key to sign those bytes, with the same host source as the candidate. The test changed only the lab server between versions. The deployed Cluster Desk service, 1.0.3 package, publisher trust and registry data were never manually patched.

1. With the existing CoreDNS zone and DNSEndpoint API, install 1.0.2 from Marketplace. Create both direct profiles and an A source per profile. Record the registry, CoreDNS configuration, credential, workload and endpoint identities.
2. Switch to the 1.0.3 lab server. The listing offers **Review installation**. Review returns HTTP 409 because ExternalDNS is already registered. The 1.0.3 server also refuses profile removal and uninstall. Both old controllers remained ready. Registry and custom CoreDNS resource versions, Deployment generations, pod and Secret UIDs and endpoint identities matched the snapshots.
3. Return to 1.0.2. Delete the two test sources and remove the profiles through the UI. Switch to 1.0.3 again. The same HTTP 409 occurs even with no external profiles.
4. Return to 1.0.2 and uninstall. A fresh 1.0.3 install and uninstall then succeed. The retained CoreDNS answer resolves after both versions are removed. This sequence requires the old host and removes provider state. It does not demonstrate a migration.

A second fresh 1.0.3 install confirmed that connecting either original profile ID returns HTTP 409 during review. The old namespaces still exist. [Profile setup](../../../internal/app/dns_install.go) refuses to adopt existing namespaces. The namespace check protects resources owned by others.

The earlier registry handler recognized only the latest digest and refused a new installation over any existing registration. The [version handler](../../../internal/app/dns_version.go) now recognizes both approved digests and exposes a separate reviewed transition. Existing unowned namespaces remain protected.

After both suites, the Pi was Ready, CoreDNS and Cluster Desk were available, and the main CoreDNS configuration, workload UIDs, CRDs and cluster RBAC matched the baseline. The only namespace difference at comparison was an unrelated `seerr` addition. Test resources, temporary keys, the SSH tunnel and relay were removed.

## 1.0.3 native AMD64

The [private qualification run](https://github.com/zoom-jaredallen/cluster-desk-qualification/actions/runs/50175049231) used a disposable GitHub-hosted Ubuntu 24.04 x86-64 worker. It checked the runner architecture, a fresh single-node AMD64 K3s cluster, its local API and cluster identity. The test host was cross-compiled from the working tree based on `4f51644`. The [runner](../../../scripts/marketplace/dns-pi/amd64.sh) verified the original review ZIP and repeated the Helm render. The development signature and package digest `sha256:beafea7d7df9cc839fddfcec5e9ddd481b160538c8d7dd6bb803cbd4440d190c` matched throughout.

All 24 [browser operations](../../../scripts/marketplace/dns-pi/lifecycle.sh) passed in one sequence. Both simulators accepted A and TXT updates with both credential generations. The gate checked blocked removal, UniFi rollback, retirement, record and profile removal, uninstall and reinstall. CoreDNS resolved the pod record after both uninstalls. All three UniFi pods and two Route 53 pods reached readiness with zero restarts. The upstream suites passed 58 AWS and 33 webhook tests with no skips. The isolated Git lifecycle tests passed for both providers with K3s Kustomize.

| Observed readiness after setup | UniFi | Route 53 |
| --- | ---: | ---: |
| Connection | 7.56 s | 7.61 s |
| Rotation | 7.76 s | 7.59 s |
| Rollback | 7.68 s | Not exercised |

The [runtime verifier](../../../scripts/marketplace/dns-pi/verify-runtime.py) checked the signed index, native manifest, configuration and live executable before and after rotation. The final job independently compared all six logged pairs with the review inventory.

| Image | Linux AMD64 manifest | Running executable |
| --- | --- | --- |
| ExternalDNS | `sha256:1b79327d4100023c0996471aec07dca7520a6adbc9bac0b08bb75ecaa1618c24` | `sha256:e8d20c2a3720eabd63c20b2c52043f960ec25e7dfdf301c8c8bd7f7e80fb41ea` |
| UniFi webhook | `sha256:556ded5adc534df0fda3a6d277bcf91710e64e62e0cc0b84b6300e295ea9b0ea` | `sha256:edbb1de3095653aa226ce33e96d4ff7cac8476caabdc7b470c560d9a6936f152` |

The first job printed the webhook manifest beside the controller executable. Its output failed the independent comparison. The verifier now records the manifest for each container. A second worker timed out before completing the first browser action. The hosted test now checks the package on an empty cluster before opening the UI and allows 30 seconds per ordinary browser operation. The controller readiness deadline and Pi limits are unchanged.

The results above use the complete rerun on a new VM at private test revision `7e7a542206100affaa000440ca193155fbc199f0`. The temporary branch and one-time input key were removed. The original 1.0.3 package and image digests did not change.

This run covered direct delivery and isolated Git tests. It did not replay Pi storage contention, connect to live providers, reconcile live Flux or Sealed Secrets, exercise upgrades or install from a stable catalog.

## 1.0.3 controller startup and readiness

[Rebuild and scan](external-dns-images.md) · working tree based on `4f51644` · 37,108-byte package · `sha256:beafea7d7df9cc839fddfcec5e9ddd481b160538c8d7dd6bb803cbd4440d190c`

The previous package could restart a controller during startup after two failed liveness checks. The pinned chart does not expose a startup probe. The builder adds a startup probe to each container before signing. Both controllers and the UniFi webhook in K3s had the expected probes. The Recreate strategy still prevents concurrent writers. The browser waits for the host to report readiness after connection, rotation and rollback. Its rollout limit matches the live Deployment progress deadline of 600 seconds. A setup response can take up to 60 seconds. The driver never resubmits a timed-out write.

The 1.0.3 review ZIP has SHA-256 `16d18b9b6f9f5d918c3679b5862b088bc828ebe0197c34d977c72b27ad77522d`. It contains the unsigned package payload and the verified 1.0.2 image digests. The staged payload, repeat render and embedded development package matched. Trivy 0.76.1 reported zero vulnerabilities across both images on ARM64 and AMD64 using the database from 17 December at 19:10 UTC. The Pi ran ARM64 with preloaded images and isolated TLS simulators.

### Results under storage load

One uninterrupted run completed all 24 browser operations in order. No setup action was retried. Both credential generations produced A and TXT writes on both simulators. The three running ARM64 executables and image configurations matched the reviewed images before and after rotation. Pod watches covered creation through deletion for three UniFi pods and two Route 53 pods. All five reached readiness, with zero container restarts and no overlapping ready pods within a profile.

| Time from setup response to observed readiness | UniFi | Route 53 |
| --- | ---: | ---: |
| Initial connection | 12.8 s | 12.9 s |
| Rotation | 28.0 s | 25.7 s |
| Rollback | 36.4 s | Not exercised |

All five observations fell within the prior 150-second limit. The run also verified blocked removal with records present, retirement, record and profile removal, uninstall, standalone CoreDNS setup, reinstall and a second uninstall. CoreDNS returned the expected result both times. The separate isolated Git lifecycle test passed for both profiles on the Pi using K3s Kustomize. Live GitHub, Flux, Sealed Secrets, provider credentials and stable catalog delivery were outside this run.

The Pi ran four staggered, time-limited readers using 128 KiB random direct reads from the local controller archive. During the fourth reader's 383-second sampling window, Linux I/O pressure averaged approximately 71% for `some` and 61% for `full`, calculated from increments of the stall counters in `/proc/pressure/io`. These readings describe system-wide stalls. The load was synthetic and read-only. The earlier mixed workload was not replayed.

After cleanup the original namespace, CRD, cluster RBAC, workload identity and container image inventories matched. The CoreDNS configuration and deployment identity were unchanged. The node and CoreDNS were Ready.

### Repeat the restart check

Follow the [Pi lab setup](#initial-test-boundary-and-reproduction). On the verified Pi, start two pod watches in the private fixture directory before installing. Keep each watch open through removal. The watches record only pod names, restart counts and readiness.

```sh
for profile in qaunifi qaaws; do
  sudo -n k3s kubectl -n "cd-dns-$profile" get pods --watch --output-watch-events \
    -l app.kubernetes.io/name=external-dns \
    -o go-template='{{.type}} {{.object.metadata.name}}{{range .object.status.containerStatuses}} {{.name}}={{.restartCount}}:{{.ready}}{{end}}{{"\n"}}' \
    > "$profile.pods" 2> "$profile.err" &
  echo "$!" > "$profile.pid"
done
```

After both final deletion events, stop the watches and check for errors. Run `python3 scripts/marketplace/verify_dns_rollouts.py "$WATCH_DIRECTORY"` against the two logs. Expect three UniFi pods and two Route 53 pods. An object can remain visible briefly after its containers stop. The verifier checks readiness overlap, missing events, incomplete lifecycles and nonzero restart counts.

## 1.0.2 OpenTelemetry remediation

The [build and scan procedure](external-dns-images.md) on the working tree based on `4f51644` produced a 34,165-byte package with digest `sha256:f715a7545b7b0188b98ed391162562a26e1ca9ac9b604fa86ea084ed56aec67b`. The embedded development signature covers the exact bytes staged for independent review. The offline review ZIP has SHA-256 `4e5fea177a47cecb9107990ac4799fc0df688e7438823095e18aa6ff4a1b057e`. Its extracted checksums, repeat render and image scans passed.

Trivy 0.76.1 used one database snapshot from 17 December at 19:10 UTC for both releases. It reproduced [CVE-2026-128085](https://pkg.go.dev/vuln/GO-2026-6974) in each 1.0.1 controller. ExternalDNS `v0.23.0-cd.2` contains OpenTelemetry Go core, log, metric and trace v1.47.0. The UniFi webhook index remained identical. The scanner checks the controller trace version independently of its advisory data and rejects any medium, high or critical finding in either image.

| Component | 1.0.1 medium per platform | 1.0.2 ARM64 findings | 1.0.2 AMD64 findings |
| --- | ---: | ---: | ---: |
| ExternalDNS | 1 | 0 | 0 |
| UniFi webhook | 0 | 0 | 0 |

The workstation cross-compiled the binaries. The Pi rebuilt both OCI archives from those binaries and matched both workstation archive and index hashes. On the Pi, 58 upstream AWS tests and 33 webhook provider tests passed with network isolation. The Marketplace tests verified the running ARM64 executables, image configurations and signed manifests before and after rotation. Both TLS simulators accepted A and TXT records with each generation of credentials.

The first run needed retries during heavy storage contention. The UniFi controller restarted twice and the Route 53 connection timed out, leaving a partial test namespace. After verifying ownership and removing the partial namespace, the test resumed with longer browser timeouts. All 24 operations completed, including rollback, retirement, profile removal, two uninstalls and two successful CoreDNS lookups. Concurrent Open WebUI changes accounted for separate workload and cluster RBAC differences during that run.

**The 1.0.2 run under load required retries.** A fresh fixture with the original timeouts completed both connections, record changes and credential rotations. The controller in the UniFi profile restarted once during the rollout. After rollback, the previous pod was still terminating when the browser reached its 150-second readiness limit. The UI kept retirement blocked. Both profiles returned to ready without forced deletion or changes to the package or probes. The test resumed at retirement with the original timeouts and completed the remaining checks. Both runs passed all 24 operations in order with retries.

After cleanup the Pi was Ready. The final namespaces, CRDs, cluster RBAC and workload identities matched the original inventory. The CoreDNS Deployment identity and primary configuration were unchanged. The DNS image inventory matched its starting state, including the existing webhook cache entry. The test fixtures, temporary keys and tunnel were removed.

This was a fresh install from the bundled development package. The DNS Go suites exercised both delivery modes. The live GitHub, Flux and Sealed Secrets evidence below applies to 1.0.0. Native AMD64 execution, live DNS accounts, upgrades and installation from the production catalog remain unqualified.

## 1.0.1 dependency remediation

17 December 2026 · development build based on `4f51644` · [Rebuild and scan](external-dns-images.md)

ExternalDNS 1.0.1 supersedes the 1.0.0 review below. Its 34,165-byte package has digest `sha256:95453c5cee46eabcc75f527634a738f6b745c8300e2c9e1ab946e01a88fe95fd`. The signed development package and the unsigned release input contain identical payload bytes. Publication remains on hold.

The upstream ExternalDNS 0.24.0 and UniFi webhook 0.11.0 images still had high matches. The Pi instead rebuilt the previously qualified controller 0.23.0 and webhook 0.10.14 source revisions using Go 1.27.5 and golang.org/x/net v0.64.0. Go verified the modules. Independent OCI assembly on the Pi and workstation produced identical archives. The chart, profile settings, RBAC and controller arguments stayed the same.

| Component | 1.0.0 high matches | 1.0.1 high or critical | 1.0.1 medium |
| --- | ---: | ---: | ---: |
| ExternalDNS | 14 | 0 | 1 |
| UniFi webhook | 9 | 0 | 0 |

Counts are per architecture from Trivy 0.76.1 using the same database updated at 07:10 UTC. ARM64 and AMD64 matched. The 1.0.1 medium finding was CVE-2026-128085 in go.opentelemetry.io/otel/trace v1.45.0. Trivy lists v1.47.0 as fixed. The scanner checked the exact platform manifests. Tests rejected a modified image layer and swapped platform identities. The Pi ran Linux ARM64. AMD64 was cross-compiled and scanned only.

The signed development package passed all 24 browser operations in the direct-deployment gate on the Pi. The image cache was preloaded locally. Containerd recorded an outer import index, so each running container was traced through the import index, signed index, ARM64 manifest and image configuration. Both pre-rotation and post-rotation checks matched. The two provider simulators accepted A and TXT writes with each credential generation. Rollback and retirement left UniFi using its original key and Route 53 using the replacement. Removal, reinstall, a second uninstall and both CoreDNS lookups passed. The Pi remained Ready. Namespaces, CRDs, cluster RBAC and workload identities matched the baseline after cleanup. All test image references were removed.

The 1.0.1 image set had no live provider or production catalog test. The GitHub and Flux observations below apply to 1.0.0. The 1.0.1 DNS Go suites cover both delivery modes locally. This was a fresh install. A 1.0.0 installation was not upgraded in place.

## Original 1.0.0 Marketplace gate

The [offline check](../../../scripts/marketplace/check-external-dns.sh) takes the [pinned input directory](external-dns.md#implementation-status), renders the chart again, compares the bytes, verifies the detached signature and runs the DNS suites. The [Pi gate](../../../scripts/marketplace/dns-pi/qualify.sh) starts with that check. Its browser driver computes the local bundle digest independently. A missing or changed digest, a missing listing, failed installation, missing Installed entry or missing provider write fails qualification. The DNS setup route rejects package installation and uninstall. No manually applied ExternalDNS deployment counts.

| Check | Observed on the Pi |
| --- | --- |
| Signed package | ExternalDNS 1.0.0, Helm 3.19.0, chart 1.23.0. Rebuilt SHA-256 `46a2985bb58ff883de30d24ffebab9ac78484ce29211affc9c1abff735b1f1a1` matched the signed bundle, review and cluster registration. |
| Browser delivery | Discover → Review installation → Install ExternalDNS → Installed → Manage providers. One application created the shared API and registered the digest. Each connected profile deployed its own controller. |
| ARM64 workloads | Two ExternalDNS v0.23.0 containers and one UniFi webhook 0.10.14. The running image IDs matched the signed image indexes. The repeat run reached 2/2 and 1/1 ready with zero restarts. |
| Provider writes | The browser created `gate.private.desk.test` and `gate.public.desk.test`. Both TLS fixtures received an A record for `192.0.2.45` and the corresponding ownership TXT. After rotation both received `192.0.2.46` and TXT using the replacement credentials. |
| Recovery and removal | UniFi rollback restored requests with its previous key. Both profiles completed retirement. A remaining source blocked removal and enrolled profiles blocked uninstall. After source deletion, both profiles and the Marketplace installation were removed. No controller, credential Secret or profile RBAC remained. |
| CoreDNS after uninstall | Created `pods.desk.test` and its A record in the browser. Cluster Desk verified the zone authority and resolved `gate.pods.desk.test` to `192.0.2.45` through cluster DNS. The original CoreDNS Deployment remained ready. |
| Initial offline GitOps check | Both providers passed connect, rotate, rollback, retire, prune request and removal confirmation against temporary Git repositories. K3s Kustomize rendered each revision. GitHub GraphQL and Flux status/inventory were simulated. A separate encryption test rejected a different namespace or Secret name. |

The first pass exposed a missing DELETE operation in the UniFi fixture and an uninitialized module registry in the tagged test server. Both were corrected. The repeat run recorded no server panics. Setup correctly refused a second writer while the first controller was starting. The driver now polls for all enrolled controllers before continuing. The component checks were run in stages while the gate was being developed.

## Live Flux and Sealed Secrets follow-up

The second qualification used the working tree based on `eb89b96` and the same signed package digest on the same Pi. Cluster Desk installed the package through Discover and opened it through Installed. The browser selected **Deploy through Flux** for each profile. No ExternalDNS Deployment or provider Secret was applied manually.

Flux CLI 2.9.4 generated the source-controller and kustomize-controller v1.9.4 manifests. Sealed Secrets v0.41.2 supplied the public certificate used for both profiles. The controllers watched isolated namespaces. The test supplied namespace grants in each newly created profile namespace. Flux initially denied a dry run while waiting for those grants and recovered after they were added. A production installation needs an established way to grant its controllers access to new profile namespaces.

The Pi hosted a disposable repository with no upstream remote. The tagged test build used a local adapter for GitHub GraphQL, matched only that repository URL for the test identity, and added test CA mounts and host aliases to route the providers to the TLS fixtures. The source controller fetched real commits. The Kustomization, SealedSecrets, immutable Secrets, Deployments, reconciliation status and pruning were live Kubernetes resources. The test did not publish a repository, exercise GitHub authorization, contact a physical console or write public DNS.

| Gate | Evidence from the disposable main branch |
| --- | --- |
| Provision | Flux applied `1fa01baf9d11` for UniFi and `15325eea1d85` for Route 53. Both controllers became ready. Each SealedSecret reported `Synced=True`. Its UID matched its immutable Secret’s owner. |
| Rotate | Flux applied `c0e9038c17f5` and `000a0ce38caa`. Both profiles retained two credentials through rollout. A and TXT writes at each fixture used generation 1 for the initial address and generation 2 for the update. |
| Block and recover | An intentionally missing seed manifest in `4303229c940e` produced `BuildFailed`. The last applied revision stayed at `000a0ce38caa`. Cluster Desk rejected retirement without changing either profile. Reverting the fixture yielded Ready at `c14c99fcf5cf`. |
| Roll back and retire | UniFi returned to generation 1 at `e1863015e02e`. Commits `42e26f5c86e4` and `32107c3b5567` each pruned the unused credential. One Secret remained per profile. |
| Remove and uninstall | Route 53 pruned at `3a3f4b845c5c` while UniFi remained ready. UniFi pruned at `c8a824cf3ea5`. Only the seed ConfigMap remained in the Kustomization inventory. Both removal confirmations and Marketplace uninstall passed. |
| Cleanup | All 12 commits were checked for the synthetic key markers and plaintext Secret manifests. No matches. Test controllers, temporary namespaces, test-created CRDs, access grants, local Git history and test keys were removed. Namespaces, CRDs, cluster RBAC names and workload UIDs matched the pre-run inventories. The node was Ready. |

For the Pi-hosted repository, set `DNS_PI_FLUX=cd-dns-flux/dns` and point `DNS_PI_RECONCILE` at a wrapper that runs [verify-flux.sh](../../../scripts/marketplace/dns-pi/verify-flux.sh) from the private Pi directory. It requires the test repository in `desk.git` and the captured UID in `cluster.uid`. The verifier takes the operation, profile and commit from the browser. It checks both Flux revisions, readiness, credential ownership and pruning before the next step. Run the separate `stalled qaaws` browser case during an intentionally stalled reconciliation with rotation pending. The live run used the individual checks in stages. The wrapper assumes the lab transport and scoped controller permissions are already in place.

## Live GitHub qualification

A third run used a temporary `codex/externaldns-pi5-*` branch in the private `zoom-jaredallen/cluster-desk-qualification` repository. This run exercised the signed Marketplace package, the Pi’s Cluster Desk Admin UI and Go GitHub client, GitHub’s GraphQL API, Flux pulling over SSH, and live Sealed Secrets reconciliation. The same simulated UniFi and Route 53 endpoints received A and ownership TXT records using both credential generations. No live provider accounts or DNS zones were used.

The tagged lab build routed the GitHub client's unchanged GraphQL requests through a loopback SSH tunnel to a workstation relay. It allowed only the three application queries and mutations, the private test repository, the chosen branch and the fixture files. The authenticated GitHub CLI supplied authorization and returned GitHub's response. The account credential stayed on the workstation. Flux used a separate temporary read-only deploy key. This qualifies live API delivery independently of installing a fine-grained GitHub credential through the production UI. The lab still supplied the controller namespace grants, fixture CA and host aliases.

| Check | Observed result |
| --- | --- |
| Marketplace and profiles | The independently computed package digest matched the application installed through Discover. The Installed view opened the provider wizard. GitHub returned `ec2c2148f7fc` for UniFi and `f79cd4afa1ef` for Route 53. Flux applied both exact revisions. |
| Rotation | GitHub accepted `372c39fc4cc4` and `4bfc88b0e5c5`. Both controllers rolled out on replacement Secrets. Each Secret was immutable and owned by its synced SealedSecret. |
| Concurrent change | A separate commit `bef30ed6e6d7` advanced the branch after review. GitHub refused another mutation based on the previous head. Once Flux applied the newer revision, Cluster Desk returned HTTP 409 for the old approval. Both credentials remained available and the profile was unchanged. |
| Rollback and retirement | UniFi rolled back at `92ac1a1b327a`. Revisions `3875d34ed7ff` and `8726dec0716f` retired the unused credentials. Each namespace retained one credential. |
| Remove and uninstall | Flux pruned Route 53 at `8b31b904db22` and UniFi at `bf775ac04f89`. Only the seed ConfigMap remained in the inventory. Both removal confirmations and Marketplace uninstall passed. |
| Git history | GitHub verified all 11 branch commits. The 13 distinct file contents contained no fixture key markers or plaintext Secret manifests. The profile files used encrypted SealedSecret data. |
| Cleanup | The temporary branch and deploy key were removed. The private repository retained only the unchanged README on main. The relay and tunnel stopped. Test resources and keys were removed from the Pi. The node was Ready and CoreDNS passed its rollout check. Only unrelated Longhorn additions differed from the namespace, CRD, cluster RBAC and workload inventories. |

For a provisioned GitHub lab, use `DNS_PI_FLUX=cd-dns-flux/dns` and set `DNS_PI_RECONCILE` to [verify-github.sh](../../../scripts/marketplace/dns-pi/verify-github.sh) on the workstation. Set `DNS_PI_GITHUB_REPO` to the private `owner/cluster-desk-qualification` repository and `DNS_PI_GITHUB_BRANCH` to the isolated `codex/externaldns-pi5-*` branch. Set `DNS_PI_TARGET` to an executable that verifies the Pi's SSH identity and runs standard input in its private test directory. Copy [verify-flux.sh](../../../scripts/marketplace/dns-pi/verify-flux.sh) there alongside the captured `cluster.uid`. The workstation checks the private branch head before and after the Pi verifies the source URL, branch, applied revision and profile state. This run used the individual checks in stages. The verifier does not provision the lab or supply GitHub credentials.

## Direct deployment and Marketplace reinstall

The next run used the development tree based on `e8b2f6e`, the signed package above and a new isolated fixture on the same Pi. The Admin UI defaulted to direct deployment. No Git integration, Flux or Sealed Secrets was used. Browser tests covered the default with a Git connection, selecting Flux and clearing the option. The direct and Flux summaries were checked at 375 and 1280 pixels. A separate browser case covered a cluster without Git. The live run used the tagged lab server with synthetic provider credentials.

| Check | Evidence |
| --- | --- |
| Install | The offline build matched the signed package. The server rejected a changed digest, the DNS setup route and duplicate installation. The browser verified the digest in Discover and opened the wizard from Installed. |
| Direct deployment | The two profiles had no Flux target or commit. Both controllers used namespace-local service accounts, Roles, RoleBindings and immutable Secrets. The three running containers matched the signed image references. Independent containerd checks matched the index, ARM64 manifest and running image configuration digests before and after rotation. |
| Provider lifecycle | Both TLS fixtures received A and ownership TXT writes using generation 1, then generation 2 with the updated address. The controller references and remaining Secrets confirmed that UniFi rolled back and Route 53 retained its replacement. The app blocked premature removal and uninstall. |
| Uninstall | The browser removed the two sources and profiles, then uninstalled the app. No profile Deployment, pod, Secret, Role, RoleBinding, controller service account or DNSEndpoint remained. The shared API kept its original UID. |
| Reinstall and CoreDNS | With ExternalDNS absent, the Admin UI created the built-in pod zone and resolved `gate.pods.desk.test` to `192.0.2.45`. Reinstall reused the API, preserved the CoreDNS profile and passed the three rejection checks again. The same lookup passed after the second uninstall. |
| Registry conflict | An ARM64 test using a simulated Kubernetes API rejected a registry save after CRD creation. The previous approval could not be reused. A fresh review reused the CRD, preserved the concurrent edit and registered the app. The digest and both direct provisioning test cases also passed on the Pi. |
| Cleanup | All 24 browser operations passed in one run. The fixture, test credentials and test-created resources were removed. Namespace, CRD and cluster RBAC names and workload UIDs matched the baseline. The main CoreDNS configuration and Deployment identity were unchanged, CoreDNS was available and the sole node was Ready. |

The workstation passed the signed package rebuild, DNS Go suites, 36 web unit tests, 278 browser tests, API contract checks and framework checks. The Pi results apply to the tested development build. Separate Marketplace Preview changes landed during workstation testing.

The recovery test covers Marketplace registration. A failed registry write after a controller change or Git commit can still require administrator inspection. The direct run did not exercise production publisher trust or live provider authorization.

## Initial test boundary and reproduction

- Build the UI before compiling the [tagged test server](../../../internal/app/dns_pi_live_test.go) with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -tags dnspi -c -o check ./internal/app`. It requires an explicit opt-in, a single node named `pi5`, the expected kube-system UID and the local K3s API. Use a dedicated, empty test scope with no existing DNS installer registry, test namespaces, DNSEndpoint CRD or custom CoreDNS map. Capture baseline identities first.
- The [fixture](../../../scripts/marketplace/dns-pi/fixture.yaml) maps a test Service to the Pi CNI gateway on TCP 21443. In a fresh private directory run [TLS setup](../../../scripts/marketplace/dns-pi/tls.sh), then [the simulator](../../../scripts/marketplace/dns-pi/fixture.py) with a fresh log. The test server reads the Service IP from `service`, a random 32-byte hex token from `gate.key` and the independently verified cluster identity from `cluster.uid`. Run `DESK_PI_GATE=1 ./check -test.run '^TestExternalDNSPi$' -test.timeout=35m` there. Use a loopback SSH forward on port 18736. Never supply live provider keys to this harness.
- The test transport adds host aliases and a test CA mount to the two lab Deployments and directs discovery to the same fixture. The real provider SDK, webhook, signed controller images, command arguments, Secret references, RBAC, Kubernetes admission and DNS source reconciliation run on the Pi. The fixtures verify request formats and distinguish synthetic key IDs. They do not validate AWS signatures, IAM policy enforcement, external DNS propagation or a physical gateway.
- On the workstation set `DNS_PI_KEY` to the matching private token file and `DNS_PI_OBSERVE` to an executable that prints only the current fixture log. Run the Pi gate with the offline input directory. Run `DESK_DNS_KUSTOMIZE=1 ./check -test.run '^TestDNSGitLifecycle$'` on the Pi for isolated Git and rendering. Neither the real GitHub branch nor a live Flux installation is changed.
- Afterward verify the retained resources, then remove only the test-owned objects using captured UID and resource version preconditions. Check the shared API is empty before removing a test-created CRD. Verify CoreDNS reload and readiness. Stop both test processes and discard the temporary credentials. The Pi baseline comparison showed changes confined to four unrelated Longhorn workloads. DNS tests did not modify them.

## Historical 1.0.0 release preparation

On 17 December 2026 the reviewed package was staged without a signature. Its 34,085 bytes match the Pi digest above. The [apps repository at the checked revision](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/9848367ec102b722bf778ac8b5fa027baf1623c8/CONTRIBUTING.md) disables stable publication. The available GitHub environment signs Preview. Neither the catalog nor its trust settings changed. A stable consumer still needs an independently trusted publisher and a path to load the signed controller package. The bundled development verifier cannot qualify that path.

The following command applies only to an archived 1.0.0 checkout and its original pinned inputs. Use the [current procedure](external-dns-images.md) for 1.0.3. The [staging script](../../../scripts/marketplace/prepare-external-dns.sh) verifies the development build, repeats the render, validates the template and requires the independently reviewed digest. The new directory contains only the original package bytes and their checksum.

```sh
scripts/marketplace/prepare-external-dns.sh "$INPUTS" "$NEW_DIRECTORY" \
  sha256:46a2985bb58ff883de30d24ffebab9ac78484ce29211affc9c1abff735b1f1a1
```

Trivy 0.76.1 scanned the four pinned Linux manifests using the 17 December 2026 database. On each architecture it reported 14 high matches for the controller and 9 for the webhook. No critical matches were reported. Matches can repeat across packages and platforms. Review the Go standard library and golang.org/x/net findings, distribution terms and dependency license flags before signing. Changing a pin requires rebuilding and qualifying the new digest.

Complete the released validator checks. Native AMD64 results for 1.0.3 are recorded above. After stable publication, verify the signed catalog and package with a clean host, prove the app came from the published revision without falling back to embedded bytes, and repeat the Pi gate. The existing browser driver compares the bundle digest but cannot establish catalog origin by itself.

## Remaining release checks

Repeat the migration with stable publisher signatures and verify the upgrade commit against a private GitHub branch. Check a mixed installation with one profile in each delivery mode.

Use a delegated test zone and a dedicated UniFi site to verify real permissions, key revocation and DNS answers. Test the production GitHub credential setup with a fine-grained token and verify how scoped controllers receive access to newly created profile namespaces. Exercise recovery if a registry save fails after a provider controller change or Git commit. Keep the development signing key scoped to this bundled adapter. A production catalog release requires its own publisher approval.
