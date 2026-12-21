# RC80 console upgrade qualification

The first trial on 21 December 2026 used two isolated direct Helm installations on Kubelab. The initial RC80 source was `60cf563cc5ef31d040f8d5546327fc153c200351`. A [second trial](#external-ingress-and-interruption) found an archive retry defect and qualified a corrected private build.

## Scope

The first console with the update protocol is RC80. For the starting point, a private build of the same source carried a version overlay of `1.5.0-rc.0`. The forward target used the RC80 version and application code. Earlier releases still need manual enrollment. This trial cannot establish database migration compatibility from a released RC79.

All version numbers below identify local fixtures only. Both machines ran Linux and K3s v1.36.3. Each had one managed console, one independently installed updater, one local account, its own recovery key and a dedicated 1 GiB SSD claim. ARM64 used a single replica on Longhorn NVMe. AMD64 used local SSD and a test-only scheduling toleration. No node taints or StorageClasses changed.

## Evidence

Timing begins at the browser’s HTTP 202 confirmation and ends at the first observed terminal worker status. Polling adds up to about four seconds. These figures include waiting for the worker and recovery. They do not measure the exact period of downtime.

| Trial | ARM64 | AMD64 | Helm history per installation |
| --- | --- | --- | --- |
| Upgrade to RC80 | Complete in 33 s | Complete in 26 s | Revision 1 superseded by 2 |
| HTTP 503 readiness | Restored in 199 s | Restored in 199 s | Revision 3 failed, revision 4 restored 2 |
| Unavailable image | Restored in 208 s | Restored in 195 s | Revision 5 failed, revision 6 restored 4 |

Each of the six UI confirmations returned HTTP 202. Closing the browser did not interrupt the operation. All three encrypted archives on each installation passed restore review with the expected administrator account. On both architectures the final console reported RC80 as current after signed feed revision 3 withdrew both failure fixtures. Deployment and claim UIDs remained unchanged. Each failed target generated exactly one rollback. The HTTPS port forward had to reconnect to the new pod after replacement. That transport is specific to the test setup.

Restarting each independent worker after recovery left the terminal status and Helm revision 6 unchanged. Both temporary namespaces, their dynamically provisioned PVs, cluster-level RBAC and admission objects were removed. The temporary registry tunnels and HTTPS endpoint were stopped. All seven nodes remained Ready at final inspection. The shared console pod and three running virtual machine instances retained their original UIDs.

## Reproduction and controls

1. Follow [offline channel setup](../../console-updates.md#prepare-the-signing-identity-once). Use a private Preview signer and a temporary HTTPS origin. Keep the signing seed off-cluster. Submit only public trust material to the console and updater. Use an independent per-installation backup key.
2. Package the chart with matching chart and app versions. Assemble the two native manifests and their OCI index. Verify all digests and the exact archive bytes. The trial used static binaries in scratch images with a fixture CA bundle and a read-only registry over loopback SSH forwarding. No image was published to a shared registry.
3. Enforce restricted Pod Security in each disposable namespace. Pin both workloads to the same architecture in each trial and enroll the worker against the observed namespace UID. Scope temporary admission controls to each trial namespace and updater identity. Require the designated console service account, one container and an approved image pin. Confirm server dry runs reject a different image or account. Check RBAC denies patching the worker or the shared console, changing grants and writing the request ConfigMap as the worker.
4. In a new Chromium session use the managed administrator account over HTTPS through a loopback port forward. Choose **Settings → Cluster Desk updates → Review update**, then confirm the target once. Close the browser after the server accepts the operation. Record worker status independently. Reconnect the port forward to the replacement pod, sign in again, refresh the page and check the original operation.
5. For the first failure, use an isolated target with a healthy process that returns 503 at `/readyz`. For the second, withhold a newly signed image index from the registry to trigger `ImagePullBackOff`. Allow the three-minute Helm timeout. Never run a manual rollback during measurement. Withdraw each failed fixture in a higher signed revision. Verify the original deployment and claim UIDs, running digest, persisted account, Helm revision and restored message.
6. Download all encrypted archives from each recovered console and submit the bytes to restore review. Require successful authentication and the expected account count. Do not apply a restore. Compare the original shared workloads and remove only UID-verified trial resources.

## Private artifact identities

The digests identify this trial and its fixture trust bundle. Public release artifacts require separate verification.

| Artifact | SHA-256 |
| --- | --- |
| RC80 chart | `56177c50dc512a09809abbe7d489936dc8203e49fc21e5155a94b9661dc64f60` |
| RC80 image index | `1ebe9872b797e87111ddea2152ca741774de22d7019ec11cda6cc5a6b7e275fb` |
| ARM64 manifest | `5c8ad66db06a73cda62ac069e08c1d489f3c46de3493be43c8868697651a9f2f` |
| AMD64 manifest | `a1d711307b61b138d4767e944f0d89dc15bfc9de056fba5f2dc5f14c165e2900` |
| Independent worker index | `62d53b06606c311f2ad9fe5bc4f767da0a7baf905514fdd5df686bd6cd4ac585` |

## Initial trial limits

K3s reported the pinned index in the running image ID. The trial used native scheduling and registry requests for each child manifest to verify platform selection. The console and worker were both pinned. Idle worker point samples were 2 mCPU and 9 MiB on ARM64, and 0 mCPU (rounded) and 12 MiB on AMD64. These samples cannot establish a long-term performance budget.

## External ingress and interruption

The second trial used a browser outside Kubernetes and the existing Kubelab LAN Traefik endpoint. Each ephemeral hostname had its own TLS certificate. Chrome used scoped hostname mappings and certificate public key pins. The independent probes used the fixture certificate with hostname verification. No public DNS record, shared ingress setting or production signing identity changed. The old port forward was unnecessary.

Two administrator sessions on each architecture exercised separate, direct Helm installations. The starting build still used the RC0 version overlay. The deliberately unhealthy RC81 fixture was private. All four controls below ran on both architectures before the retry correction.

| Input | Observed behavior |
| --- | --- |
| Signed release requiring manual migration | The UI explained the incompatibility and offered no upgrade review. This exercised the release flag, without running a schema migration. |
| Missing backup key | Review returned HTTP 409 before Helm ran. |
| Valid review followed by a real Helm revision change | Confirmation returned HTTP 409. The old review could not authorize the new revision. |
| Admission policy withholding backup acknowledgement for five minutes | Helm stayed at revision 3. Both administrators saw **Upgrade stopped before installation** after reloading. Each console nevertheless created 30 encrypted files. |

### Backup retry correction

Commit `49d12a967bdcaaf309b15c22fa2bce16c7cae242` reuses the archive only for the same request while the original write lock is held. It checks the archive against the mounted key on retry and on replacement pod acknowledgement. The regression test [TestConsoleUpdateBackupAcknowledgementRetry](../../../internal/app/console_updates_test.go) covers both repetition and corruption. A lost lock invalidates the in-memory association. A restart during backup can require another archive.

| Corrected private build | SHA-256 |
| --- | --- |
| Console image index | `8d3e2a9f9a23f65d7384a94c8be982f0e6c4936ed40223a1263aada783188999` |
| ARM64 manifest | `f243e2fcc738e747743f1fb16a510392f71221fd3e42703385d785ced08455c1` |
| AMD64 manifest | `8cc39d1f4bc0d025db8ca26088e1c4d3c817364d8ddad94c649895a55a5447f6` |
| Independent worker index | `09cbe96d6455b63b8b6eecad6109dee70be34e3dbd7b9b903aa4a2374c7322a2` |

The RC80 chart digest matched the initial trial. In each fresh installation two administrators reviewed the same version concurrently. One confirmation returned 202 and the other 409. After 54 seconds of blocked acknowledgement each console had one archive, an outstanding acknowledgement and Helm revision 1. Releasing the scoped block allowed the original operation to finish at revision 2. Both administrators signed in again, refreshed **Upgrade verified** and authenticated the archive in restore review.

### Interrupt a real write

1. Initiate a second update through the UI. Wait for worker phase `updating`, Helm revision 3 in `pending-upgrade`, the pinned failure image running unready and a real HTTP 503 readiness event. Identify the trial by namespace UID. Delete only the trial worker pod with a UID precondition and a one-second grace period.
2. Observe the replacement worker and check history before intervening. Both workers changed UID. Each left exactly three revisions, recorded **Manual recovery required** and made no replay. Helm marked revision 3 failed. Each external readiness URL returned 503 while the application was unavailable. The operator needs out-of-band access at this point.
3. Check that the original namespace, deployment, PVC and bound volume are intact and the admission policy still applies. Withdraw the failed target with a higher signed feed revision. Confirm the previous image and data are rollback-compatible. In these isolated fixtures an operator rolled back once to revision 2 with hooks disabled and waited for readiness.
4. On both architectures revision 4 was deployed with the original RC80 index. The same claims were bound. External health and readiness returned 200 and unauthenticated inventory returned 401. Both administrators signed in, refreshed **Manual recovery required** and verified both encrypted archives via restore review (HTTP 200, two accounts each). No data restore ran. The retained recovery record continued to prevent automatic re-entry.

| Cached status, 45 browser requests per setting per machine | ARM64 p95 | AMD64 p95 | Response bytes |
| --- | ---: | ---: | ---: |
| Discovery off, no worker | 10.9 ms | 11.0 ms | 79 |
| Initial enabled build | 27.6 ms | 27.9 ms | 440 |
| Corrected build, enabled | 13.2 ms | 9.6 ms | 441 |

The disabled run made no requests to the trial origin. The first 20 pre-activity samples (9.5 minutes between endpoints) on the corrected build showed mean worker CPU of 0.52 mCPU on ARM64 and 0.15 mCPU on AMD64. Peak worker working sets over that interval were 11.43 and 17.07 MiB respectively. No worker was present in the disabled profile. The measurements describe the worker pod only. They do not establish the total cluster or control-plane cost. These are LAN measurements on Kubelab. The Pi5 budget needs a separate measurement. The operator still owns any decision to re-enable updates after manual recovery.

The full `make verify-development` suite passed on a clean checkout of `49d12a9` with limited Go build parallelism. This included the worker and feed, race checks, chart validation and 315 passing cases in the main browser suite.

## Two-hour endurance gate

**ARM64 passed the initial window. AMD64 passed a [later window under a temporary energy policy](#amd64-energy-preference-trial).** The initial AMD64 run failed on host throttling. The [independent verifier](../../../scripts/endurance/gate.py) evaluated the corrected private RC80 index on Kubelab from 04:05:43 to 06:05:43 UTC on 21 December 2026. The browser used live API responses, a scoped test account and pinned external TLS. The observer sampled kubelet pod counters and node temperatures every 30 seconds. Every five minutes it checked protected ingress, console and worker identities, four shared infrastructure pods and four control-plane leases. The log check covered the console and updater, not the cluster datastore.

| Measurement | ARM64 | AMD64 |
| --- | ---: | ---: |
| Samples including endpoints | 241 | 241 passive |
| Health 200 and protected inventory 401 | 25/25 | 25/25 |
| Browser cycles | 20/20 | 0/20, paused |
| Browser API reads | 351 | No browser load |
| Peak temperature | 72.1 °C | 87 °C |
| Peak console working set | 37.13 MiB | 15.44 MiB idle |
| Peak worker working set | 12.44 MiB | 17.73 MiB |
| Mean worker CPU | 0.53 mCPU | 0.15 mCPU |

ARM64 recorded zero browser failures. Median step time was 118 ms and p95 was 813 ms. Console CPU averaged 1.143 mCPU. Median working set grew 3.19 MiB between hours against a 16 MiB ceiling. There were no tracked restarts, OOMs, lost leases or slow-query log matches. The scoped inventory did not exercise pagination. This is native ARM64 evidence on a Radxa board. The original Pi5 test and all scheduled deployments remained independent.

### AMD64 stop conditions and retry

The initial pre-fix pair was retired after the AMD64 host hit 84 °C. On the corrected pair the host continued throttling before live browser activity. The browser was paused and observation continued. Twenty samples reached at least 80 °C, first at index 22. The verifier rejected the run there. Between 04:13:23 and 06:06:09 UTC, the package throttle counter increased by 234 events and the recorded duration by 896 ms. These host-wide counters include other workloads and cannot attribute the events to Cluster Desk.

| Quiet baseline with unchanged counters | New attempt | Stop condition |
| --- | --- | --- |
| 182 seconds, at most 69 °C | 04:58:11 UTC | Two new throttle events after 90 seconds |
| 302 seconds, at most 72 °C | 05:19:20 UTC | Three new throttle events after 60 seconds |

Both retries stopped before the first scheduled browser cycle. No uninterrupted ten-minute baseline followed before the ARM64 window ended. The host's cooling, CPU settings, taints and existing workloads were left unchanged. For each retry, first confirm ten minutes below 80 °C with unchanged package throttle counters on a quiet native AMD64 host. Then run a fresh 241-sample window and 20 live cycles on the same candidate. Stop on renewed throttling. Do not combine partial windows.

### Cleanup and scope

The temporary ingresses, namespaces, volumes, admission rules, worker grants, HTTPS origins, image tunnels and trial credentials were removed. Private signing seeds remained off-cluster. All seven nodes were Ready. The shared console and three VM instance identities and status were unchanged, as were the K3s HelmChart UIDs and generations. No public feed, release, application upgrade or scheduled deployment was triggered by this qualification.

## AMD64 energy preference trial

On 21 December 2026 the Kubelab AMD64 host passed the full two-hour gate with a temporary `balance_power` preference. The operator restored `balance_performance` after qualification. This result applies to the private pilot at `49d12a9` under the tested conditions. It does not qualify the original power profile or authorize publication.

### Host measurements

All eight CPU policies kept the `powersave` governor, 4.2 GHz ceiling and original turbo setting. A short-lived maintenance pod mounted only the eight preference files, with no service account token, no Linux capabilities and a deny-all network policy. Host reads verified the changes independently. No change persisted in boot configuration. The first ten minutes at four samples per second had a median of 55 °C, a 75 °C peak and zero new package events. The first 30 minutes included the test deployment and peaked at 75 °C.

The two columns use the same host metrics sampled every 15 seconds. The first window ended just before changing the preference. The second is the successful two-hour run. Existing VM activity varied between windows.

| Measurement | Prior two hours | Qualified two hours |
| --- | ---: | ---: |
| Package temperature, median / p95 / peak | 66 / 74 / 86 °C | 51 / 53 / 63 °C |
| Package thermal event counter increase | 114 | 0 |
| Mean CPU busy, from idle counters | 10.26% | 13.83% |
| Time with tasks waiting for CPU | 0.386% | 0.496% |
| Time with tasks waiting for I/O | 0.161% | 0.174% |

A two-minute follow-up after restoring the original preference reached 82 °C and recorded no new thermal events. This exceeded the test ceiling again. More CPU time was consumed at the lower operating frequencies. Host telemetry and VM readiness cannot establish guest response times or voice quality. Verify these separately before making a permanent policy decision.

### Endurance evidence

Verified the original signed private feed and pinned image bytes, including the RC80 index `sha256:8d3e2a9f9a23f65d7384a94c8be982f0e6c4936ed40223a1263aada783188999`. The isolated deployment used a new SSD volume, temporary TLS trust mounted read-only for the test origin and the same scoped account model. No production feed or app changes were needed.

- At 09:01 UTC the first attempt started after a clean baseline. Eight cycles passed. Cycle nine timed out waiting for a live Workloads response after an immediate offline/online transition. No thermal events occurred. This incomplete attempt was excluded.
- The local browser harness then required delivery of the browser's offline event, held disconnection for one second, checked the browser was still offline and required the online event before accepting the normal Workloads response. Three smoke checks passed. The original short disconnect may race event delivery. Its exact cause remains unconfirmed. The application, API assertions, timeouts, cadence, shared scripts and independent gate stayed unchanged.
- A further 645 seconds of samples reached 61 °C with flat throttle counters. From **10:05:20 to 12:05:20 UTC**, a fresh window passed the [independent gate](../../../scripts/endurance/gate.py) with 241 samples, 25 health and authentication checks, 20 browser cycles and 350 successful API reads. No sample from the interrupted attempt was reused.
- All 20 disconnects delivered both events. Median step duration was 115 ms and p95 was 1,799 ms including the deliberate one-second disconnect. Across the 100 other steps, p95 was 405 ms. No pagination was exercised.
- The console averaged 0.576 mCPU with 65.39 MiB peak working set and a −0.91 MiB change in hourly medians. The worker averaged 0.244 mCPU and peaked at 14.92 MiB. There were no observed restarts, lost leases, OOMs or slow-query log matches in the monitored components.

The temporary releases, PVC, volume, ingress, admission and RBAC objects, namespaces, private servers, tunnel and trial credentials were removed. All seven original running pods on the AMD64 host retained their container IDs and restart counts. The three VMs remained Ready. Existing HelmChart and CronJob identities and generations were unchanged. No release or deployment schedule changed.
