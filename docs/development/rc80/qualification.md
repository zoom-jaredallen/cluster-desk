# RC80 console upgrade qualification

Tested 21 December 2026 on Kubelab using two isolated, direct Helm installations. The RC80 source was `60cf563cc5ef31d040f8d5546327fc153c200351`. The CLI and regression tests added after the build do not change the console, updater or chart.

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

## Limits

K3s reported the pinned index in the running image ID. The trial used native scheduling and registry requests for each child manifest to verify platform selection. The console and worker were both pinned. Idle worker point samples were 2 mCPU and 9 MiB on ARM64, and 0 mCPU (rounded) and 12 MiB on AMD64. These samples cannot establish a long-term performance budget.

The local suite checks stale plans, conflicting confirmations, expired backup acknowledgement and an interrupted worker with the origin unavailable. External ingress, live concurrent administrators, live interruption during Helm writes and a fresh browser endurance window remain separate release checks. The running observer and scheduled deployments were outside this trial.
