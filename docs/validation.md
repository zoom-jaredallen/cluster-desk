# Cluster Desk qualification · 1 January 2027

## RC103 on Pi5

1 January 2027 AEDT · [Two-hour comparison](candidate-qualification.md#rc103-on-pi5) · [Verified distribution](#rc103-on-kubelab)

Standalone Helm upgraded the existing installation from RC102 revision 54 to RC103 revision 55. The dry run and installed manifest differed from the previous release only in image and chart labels. The existing NVMe claim, effective values apart from the digest, and grant identities were retained. Six HTTP 503 responses occurred during the single-Pod switch. Health, readiness, anonymous rejection and authenticated browser checks passed after rollout.

**Recovery.** Check the retained claim, active operations, backup and prior image availability before restoring the compatible [RC102 pair](#rc102-on-pi5) from Helm revision 54. Verify the exact image, access, storage and health again after recovery.

## RC103 on Kubelab

1 January 2027 AEDT · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/cc02aac059a6407a4145910eec5c73b1cf34352a) · [Qualification](candidate-qualification.md#rc103-on-kubelab)

Phase 39 fast-forwarded to `c4f31a7`. Release metadata advanced to `1.5.0-rc.103` at `cc02aac`. [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53040688215), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53040687428) and [signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53040688242) passed on main. Tag `v1.5.0-rc.103` triggered the [GHCR publication](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/53043612879). The independent verification report agreed with the workflow report for both architectures and all eight distribution files. The deployed image is `ghcr.io/zoom-jaredallen/cluster-desk@sha256:596c3f06a4dca2f7c04826d7d87f557010990d6446b61287a9655d0cc61e914f`. There was no separate console GitHub Release.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `596c3f06a4dca2f7c04826d7d87f557010990d6446b61287a9655d0cc61e914f` |
| linux/amd64 | `87d040ec3ce247a4a8eb72a3f7c625f06a66b43a173c361e49508369d287b322` |
| linux/arm64 | `342f00b33f6c5d438b93ee54981df53c8ce21c075984a4c3ebd1c5a226795f6a` |
| cluster-desk-1.5.0-rc.103.tgz | `9f5f7ddf2abea2f35db59167c92b66a5af1a4c115339b626cda2736fb23dd4f8` |
| cluster-desk-values.yaml | `ec20a244f112489b0f511117f63efca5c5a8f5be76760e4d94921e59e3e9ca7c` |
| deskapp-darwin-amd64.tar.gz | `d57b284c70bedf4e4e6b9853a5eee8cb42de3972a1f58fdf68a5ab8dd475a888` |
| deskapp-darwin-arm64.tar.gz | `905259581a9177896c54d5b4742c9b21a5ad048968f60412c5da28d7f5473b75` |
| deskapp-linux-amd64.tar.gz | `f64f5d88edc75b5a19650da2ca588c97b9e1c27cae185352a16e74ad7cd27708` |
| deskapp-linux-arm64.tar.gz | `0115e430b46e03f813566566eebd8f231bac320dde125dc0ace50a854e5ed132` |
| offline-amd64.tar.gz | `d001fadc103612b410b1e5416256ce190909efd992e03fd22d2d1ceebe6ceddf` |
| offline-arm64.tar.gz | `884b57ab60a26b9ef2c82c24290d33126e7c8c2efdd693ea3fb899a98bab7a63` |

The [staging commit](https://github.com/zoom-jaredallen/kubelab/commit/94cabf333870fd5734d1cb49b7e727da8704f6b1) retained RC102 at revision 200. The [switch commit](https://github.com/zoom-jaredallen/kubelab/commit/1af8d7378165b84f0553aaebd070fb6115a8a011) paired the verified index with chart `1.5.0-rc.103+cc02aac059a6` at revision 201.

**Recovery.** Keep both sources. Before rollback, verify live identity, retained storage, compatibility and availability of the [RC102 distribution](#rc102-on-kubelab). Revert only the HelmRelease switch in Kubelab Git. Confirm the RC102 pair through Flux, the bound claim, permissions, worker placement and authenticated checks before making further changes.

## RC102 on Pi5

31 December 2026 AEDT · Standalone Helm revision 54 runs the [RC102 distribution](#rc102-on-kubelab). After restoring power, the Pi5 completed [two hours of endurance testing](candidate-qualification.md#rc102-on-pi5). The active ARM64 image configuration matched the verified platform image. Promotion writes remain off.

**Recovery.** Verify storage, operations, grants and retained image availability before restoring the [RC101 pair](#rc101-on-pi5-and-kubelab) from Helm revision 53. Check the serving image, readiness, access, claim and authenticated navigation after recovery.

## RC102 on Kubelab

31 December 2026 AEDT · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/0e29c03c648eb5b1290f5abe653225fbed7707fb) · [Qualification](candidate-qualification.md#rc102-on-kubelab)

Phase 15 fast-forwarded to `ceb8c4c`. Tag `v1.5.0-rc.102` points to `0e29c03`. [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52922684937), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52922683571), [signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52922685086) and [tag publication](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52925743870) passed. Verified the GHCR tag, release provenance, both platform manifests and all eight files against the workflow report. No separate console GitHub Release.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `4f690c8b88b2a9d7ebfa9a736e5e3bba0dec48883612c5c641045d80a1c38791` |
| linux/amd64 | `44ab4846b27cf4a6e194b590fd39ed13f1589904c0cfb51ca13e8eb1d0016b7e` |
| linux/arm64 | `6319ddebca51145ba77f86e6cb1eea76ac14d08c93a2d659e7214999461a87ba` |
| cluster-desk-1.5.0-rc.102.tgz | `7bbd98accaeb0ee774f2f1cdf4c2ac4d3095b473b35693381f3dcbcdc858de98` |
| cluster-desk-values.yaml | `9887cd55f9705a10e41936eb427d6159f233a5b9b8418d54eae569a741b13f72` |
| deskapp-darwin-amd64.tar.gz | `d052f407450fa13621e1342252716f4e010950d76a32978c2633820de346aa4d` |
| deskapp-darwin-arm64.tar.gz | `77c7f86f3a7d61d9210d3c8d2615f40e775857633a2e7332c8bc8b434d715cb5` |
| deskapp-linux-amd64.tar.gz | `56fa40799d44575a0143c11fdad25b33b56f535b718cdcadeaf5c5b5c2f40759` |
| deskapp-linux-arm64.tar.gz | `7a665cd424671ea5ecdcf7abab81e7ddb3868293e04d50273f1e36a896938738` |
| offline-amd64.tar.gz | `0528b5ae47a2362d4d288e12a42aad0179ac8acdf67e69d77b0f3140dd0944bd` |
| offline-arm64.tar.gz | `6a8bcc18bb7867b63c67723864b7b60b786eb70db49b6300e3298724a682d4a1` |

**Flux history.** [Staged RC101](https://github.com/zoom-jaredallen/kubelab/commit/f4c494d1) and [adopted its HelmChart](https://github.com/zoom-jaredallen/kubelab/commit/cce91bfb) at revision 199. [Staged RC102](https://github.com/zoom-jaredallen/kubelab/commit/d00e0c40) while revision 199 served. [Switched the pair](https://github.com/zoom-jaredallen/kubelab/commit/40fef70d) in revision 200. After each staging commit the deployment template and serving Pod were unchanged. The Kubernetes Service proxy returned 502. Used a temporary loopback forward and [verified the downloaded artifact](development/release.md#verify-before-switching) against live controller status and the distribution before each switch. The checker change at `e8f7491` is release tooling only.

**Recovery.** Verify the retained RC101 GitRepository and HelmChart `cluster-desk-6501bbd3b06e` and [RC101 index](#rc101-on-pi5-and-kubelab). Revert only the switch `40fef70d` through Git, preserving both staged sources. Follow the [recovery checks](development/release.md#4-recover).

## RC101 on Pi5 and Kubelab

31 December 2026 AEDT · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/6501bbd3b06e528e3b794efdf901538b802f63af) · [Endurance and lab qualification](candidate-qualification.md#rc101-on-pi5-and-kubelab)

Phase 14 reached main at `50cd3b7`. Tag `v1.5.0-rc.101` points to the version commit `6501bbd`. [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52878433485), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52878432414), [workspace publication](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52878433407) and [tag publication](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52895732946) passed. The independent verifier checked provenance, both platform manifests and the eight distribution artifacts against the workflow report. The tag `ghcr.io/zoom-jaredallen/cluster-desk:1.5.0-rc.101` resolved to the verified index. No separate console GitHub Release was created.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `1f03c46becc9f85fa41fb12e51d38a3a5d502bad167381c704a1c51e6fa2fe2b` |
| linux/amd64 | `73ca2b52047f42deb6cbf40fb7246b4205cc2dac22896899f7f478479dd5c3c1` |
| linux/arm64 | `876da8df23c9e3c557611b0a26c5cbc32402b4fd089e47d9f367a26b3f2a3a1a` |
| cluster-desk-1.5.0-rc.101.tgz | `16653fdc3bf538a69062601a83b0535bb108b3be5d863ccb9d3d7c5e1f1b2af4` |
| cluster-desk-values.yaml | `40651f316ac7b4333455cd2d7af8aac61fed2e19646bf4a83a41a1b2e80f81de` |
| deskapp-darwin-amd64.tar.gz | `c585eaebeb41becd799fbd73d5fb7d4c25b82ee7653d318f9abfee3d7e6db420` |
| deskapp-darwin-arm64.tar.gz | `15815ef7019686c16939edcba5e8638fe7151a4b5a9d39c346eb851517f9db7d` |
| deskapp-linux-amd64.tar.gz | `4bd8aad8be9b3a2857d80599ea3f4ed190b976c0c51d604690a01b18e8beccb7` |
| deskapp-linux-arm64.tar.gz | `a2c3733f708e673fd14fa29d89b3d9b04b10f34f8a5036c8b7140946e9ab6f0e` |
| offline-amd64.tar.gz | `7c0c1974781a33410676286b048146042700df54bab36b5714b62312457226d5` |
| offline-arm64.tar.gz | `7bf2821bf888371d85a4c224fb22d6f77f193bd3ed8d9ffe851990896f6b2e2a` |

**Pi5.** Standalone Helm revision 52 passed the two-hour private qualification. Revision 53 uses the published chart and index.

**Kubelab.** [GitOps commit `7f4f5e53`](https://github.com/zoom-jaredallen/kubelab/commit/7f4f5e53df2401222a56d4a77f8210f3a18cc45b) pins the chart source and image. The parent and both application Kustomizations reconciled the commit. Revision 198 briefly paired the RC100 chart with RC101 image. Revision 199 uses chart `1.5.0-rc.101+6501bbd3b06e` and the verified RC101 index.

**Recovery.** Inspect current operations, retained data and image availability first. For Pi5 the [RC100](#rc100-on-pi5-and-kubelab) recovery pair is Helm revision 51. On Kubelab revert the two GitOps pins to [`0ca48c9d`](https://github.com/zoom-jaredallen/kubelab/commit/0ca48c9d7400e6d4d841ec2854735e8fb95e75ac), corresponding to revision 197. Avoid the intermediate pair at 198. Preserve backup ownership and receipts. Verify chart, live image, claim, permissions, login, Apps and scheduled verification again.

## RC100 on Pi5 and Kubelab

31 December 2026 AEDT · [RC100 source](https://github.com/zoom-jaredallen/cluster-desk/commit/2a2fa8f1897ae0d2db7b319459f7eb3b8fc72918) · [Qualification and endurance](candidate-qualification.md#rc100-on-pi5-and-kubelab)

Tag `v1.5.0-rc.100` includes Phases 11–13 and the version update on top of [Phase 13](development/phase-13-verification.md). [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52828276933), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52828276439), [signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52828276900) and [tag publication](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52852053001) passed. The independent verifier checked provenance, the chart, both platform manifests and eight distribution files. Its report matched the workflow report. The GHCR tag `ghcr.io/zoom-jaredallen/cluster-desk:1.5.0-rc.100` resolved to the following index. No separate console GitHub Release was created.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `0be1275683e2a71cb66ff3e04a205a0510e74705007ce98f2ea61878260a061a` |
| linux/amd64 | `ea591908e9f415048fcb3c2237f53ca6bd786a57a737edb940f1bacf4c7534bb` |
| linux/arm64 | `bf8b992898c526c6092c500e2a3228417737de4d7ac54570e809ea35bc25a60e` |
| cluster-desk-1.5.0-rc.100.tgz | `2c7e7ddc45319420f7b2c12b4ca22d7ee18f10aac07b0927314352c2b0c0c9f7` |
| cluster-desk-values.yaml | `ce6a336bd2eeb2c1166b791b069df674c3398c234e5b22cc5b1bfd90dc8d4144` |
| deskapp-darwin-amd64.tar.gz | `9a9c3f672a86a1eced4425a2ba35db7a688e9c8fe219c8084686d8544be94ebb` |
| deskapp-darwin-arm64.tar.gz | `d94af44fba01877a75c4135860d10bc38f681244e4b50b0fd89e79331d2ed860` |
| deskapp-linux-amd64.tar.gz | `0f6210c4e467831cbac2a9bd54da0e9494e2db9490660f68c2f1ab937c48c674` |
| deskapp-linux-arm64.tar.gz | `fe4f36985f657cb14267a3243c930bf75a1d8d31a0efcc98e91ed0be3c7f25b7` |
| offline-amd64.tar.gz | `87e1df34d7267e9db00be0fdfba4368e7e308f289c54e876414573dc3a771eab` |
| offline-arm64.tar.gz | `fe141f47318193f7f30e835d35cef2592056f80b2f2c92bfb98d11413395dd56` |

**Pi5.** Standalone Helm revision 50 passed private qualification. Revision 51 uses the public chart and index. The running ARM64 image configuration matched the verified platform manifest. Both upgrades retained the existing claim and grants.

**Kubelab.** [GitOps commit `0ca48c9d`](https://github.com/zoom-jaredallen/kubelab/commit/0ca48c9d7400e6d4d841ec2854735e8fb95e75ac) changed the chart source commit and image pin. The parent and both Cluster Desk Kustomizations reconciled that revision. Helm revision 196 used the RC99 chart with the RC100 image. Revision 197 reached the intended pair of chart `1.5.0-rc.100+2a2fa8f1897a` and the RC100 index.

**Recovery.** Verify retained data, current operations and image availability before reverting. On Pi5, restore the [RC99](#rc99-on-pi5-and-kubelab) pair from Helm revision 49. On Kubelab revert the scoped GitOps pin change to chart `1a4df30` and the RC99 index at [`432c54ff`](https://github.com/zoom-jaredallen/kubelab/commit/432c54ff2b9d96a2f1aeede6fcbb8237e710f754), matching revision 195. Avoid the intermediate combination in revision 196. Recheck the actual chart, image, readiness, claim, access and scheduled verification after recovery.

## RC99 on Pi5 and Kubelab

30 December 2026 AEDT · [RC99 source](https://github.com/zoom-jaredallen/cluster-desk/commit/1a4df305bc34b2ca69b6c20e0c2e63955b9948f3) · [Qualification](candidate-qualification.md#rc99-on-pi5-and-kubelab)

Tag `v1.5.0-rc.99` points to `1a4df30`. Relative to the private Phase 10 build, the application changes are the aligned chart, API, self-update and web versions. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52652233135), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52652232719), [signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52652233152) and the [tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52655442001) passed. The tag published the GHCR image. The independent release verifier checked the provenance, both platforms and all eight distribution files against the workflow report. No separate console GitHub Release was created.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `78899af4686b81969b8b6c15ca7168c1038d4db5e657278f8d9a40c5e64ed013` |
| linux/amd64 | `dcb52ea126449363c33184fea5918f3b2f0dc01dbf8afb3f3de3f211063a88fe` |
| linux/arm64 | `285b4567ca39193c92f10c04091f38c573c7ab0b96010438f81511dea5be1d84` |
| cluster-desk-1.5.0-rc.99.tgz | `ef21521847d52bdbe394d0be8e155f9e219929fdc48bb121764ccb415082e17c` |
| cluster-desk-values.yaml | `4599f193b4c37a47263654e4367104304450699e4b98372b19d1f0da87a9dfcd` |
| deskapp-darwin-amd64.tar.gz | `ad6056001de66cf4d785e9f4c75840902793e821ef863af3e686cd1988a0264f` |
| deskapp-darwin-arm64.tar.gz | `6c889bd69351106b08eb58e877f5afec89705bef5e76993b072a88ac00c022bd` |
| deskapp-linux-amd64.tar.gz | `f5a0423b815c793a8aeaced3ad35bfb9f2b19a4e628cb8ca6c796fe9199a41a8` |
| deskapp-linux-arm64.tar.gz | `ef5dca0322a92da7f4661f295de71cf393c2f14d334516e9f347c121d07e595e` |
| offline-amd64.tar.gz | `07406bae440ee683264e4c54f0099d12a4be42271e9bd158b88ba322c5538528` |
| offline-arm64.tar.gz | `1968a63397dfdfc9eac84c0752d7d3e8155ae6b3f6f86abf33a2b78ebbc6badb` |

**Pi5.** Standalone Helm upgraded revision 48 to **49**. The old chart label on the ClusterRoleBinding belonged to Helm's update manager. A separate server-side apply preview flagged this field. A strict admission dry run and Helm's client-side update preview matched the intended manifest. Only chart labels and the image reference changed. The live upgrade used Helm without forced conflicts. The pulled ARM64 configuration matched the verified manifest.

**Kubelab.** [GitOps commit `432c54ff`](https://github.com/zoom-jaredallen/kubelab/commit/432c54ff2b9d96a2f1aeede6fcbb8237e710f754) pinned the chart commit and GHCR index. Helm revision 194 briefly paired the RC98 chart with the RC99 image. Revision **195** reconciled chart `1.5.0-rc.99+1a4df305bc34` and the RC99 image. The HelmRelease reported no drift. The parent and both Cluster Desk Kustomizations reached the requested GitOps revision.

**Recovery.** Check current ownership, retained claims, application state and outstanding operations first. Back up state before reverting. On Pi5 the previous pair is [private revision 48](#phase-10-on-pi5). Verify the local image is still available. On Kubelab revert both pins through GitOps to [revision 193](#15-rc98-mixed-architecture-qualification), the last matched pair at `dbea8efd`. Avoid intermediate revision 194. Verify both the chart and live digest after reconciliation, then recheck access, storage and the verification job.

## Phase 10 on Pi5

30 December 2026 AEDT · [Source `7c2c041`](https://github.com/zoom-jaredallen/cluster-desk/commit/7c2c04180421d85c6a36f9f6bc68c3d91842202d) · [Endurance results](candidate-qualification.md#phase-10-on-pi5) · [Local measurements](development/phase-10-performance.md)

Main fast-forwarded two commits from `9cb9df6`. [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52624809605), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52624808822) and [Publish signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52624809840) passed on the first attempt. GitHub published [workspace-v1.5.0-rc.98.67](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.98.67). The private ARM64 image and chart were built from the same Git archive. The console version remains `1.5.0-rc.98`. No public console release or Kubelab change.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 manifest | `f446e761484e4f57ce2896706a6b6ecec4bea03fe2c7527f4a28359e086de9a4` |
| Image configuration | `c17a37da3434328776954b6f99d4b810c2bb1e18173d405e4957d02bf7f3429a` |
| Packaged chart | `a7ebd95de6d6e22d43ccae64135a44bcea32b0ddb6e9fa0b71c8f642449ea4a5` |

The non-root user, architecture, revision label, layer and transfer hashes, CRI image configuration and running digest matched. Server-side Helm preview and strict admission passed. Only the pinned image changed in the rendered manifest and effective values. Helm upgraded revision 47 to **48**, retaining the Deployment UID, grants, NVMe-backed claim and six other running Pods. Promotion writes remain disabled and no fleet peers are configured.

**Recovery.** The [revision 47 image](#phase-9-on-pi5) remained available after the comparison. Before a rollback, recheck the claim and image, back up the database and inspect outstanding receipts and proposals. Use the matching Helm revision, chart, values and image. Recheck permissions, data, ingress and authenticated access using the [recovery guide](multi-cluster-management.md#recover-or-disconnect).

## Phase 9 on Pi5

29 December 2026 AEDT · [Source `2a46936`](https://github.com/zoom-jaredallen/cluster-desk/commit/2a4693627d2bca47cb9140105ebc715c11f60624) · [Endurance results](candidate-qualification.md#phase-9-on-pi5) · [Local measurements](development/phase-9-performance.md)

Main fast-forwarded three commits from `ceb1fac`. [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52471225973), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52471223892) and [Publish signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52471225814) passed on the first attempt. The latter published [workspace-v1.5.0-rc.98.66](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.98.66). The private ARM64 build and chart came from the same Git archive. The console version remains `1.5.0-rc.98`. No public console release or Kubelab change.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 manifest | `4df1337fefc5eeedc50f807ea4edeacb6fc9e1c9e268a9a90fa439599e6cd3fb` |
| Image configuration | `44c7aa59ce2e77ceef253176479c0959f3a95063f55326e8d66c0200facd11cb` |
| Chart | `797f616c862f4878407e77e40a3b1bc0a192f272d9fc25a0e7b75c92be1a666d` |

Checked the revision label, non-root user, architecture, layers, transferred files, CRI configuration and running digest. The server-side Helm preview and strict admission passed. Helm upgraded revision 46 to **47**. Only the pinned image changed in the manifest and effective values. The Deployment UID, existing cluster-admin grants, six other running Pods and NVMe-backed claim were preserved. Promotion writes remain disabled and the Pi has no fleet peers.

**Recovery.** The [revision 46 image](#milestone-8-on-pi5) was still available after the window. Verify the bound claim, back up the database and check for outstanding receipts and proposals before rolling back to the matching chart, values and image. Follow the [recovery guide](multi-cluster-management.md#recover-or-disconnect). Recheck permissions, data, ingress, readiness and sign-in after recovery.

## Milestone 8 on Pi5

29 December 2026 AEDT · [Source `554aa69`](https://github.com/zoom-jaredallen/cluster-desk/commit/554aa691fa23786f6d4a92484c8fa5053587a40b) · [Endurance results](candidate-qualification.md#milestone-8-on-pi5) · [Feature evidence](evidence/multi-cluster-management.md)

Main fast-forwarded 20 commits from `64833b3`. [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52412443387), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52412440878) and [Publish signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52412443428) passed. The workspace workflow published [workspace-v1.5.0-rc.98.54](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.98.54). The private ARM64 image and chart came from the same Git archive. Console version `1.5.0-rc.98` is unchanged. No new console release or Kubelab rollout.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 manifest | `7ecee68394e081843f835e678f3016cb7677f115f750e63fa63fadadd0a043ec` |
| Image configuration | `acbfe27c063da960729c3e72fd23306ef3d01567887bc68707ad47c2639258b1` |
| Chart | `932f11c4d412b35bb89fac09a52c1307011820f51fc44c4610989ef0b1c415f9` |

Verified the source label, ARM64 platform, OCI layers, transferred files and CRI identity. The server-side Helm preview and strict admission passed. Helm upgraded revision 45 to **46**. Only the pinned image changed in the rendered manifest. The running image matched the new manifest. Existing permissions, grant identities, Deployment UID, NVMe-backed claim and the six other running Pods were preserved. The dedicated Pi retains its existing cluster-admin service account. The new `operations.promotions` switch was explicitly set to false. No fleet directory or promotion enablement variable was present in the Pod.

**Recovery.** The [revision 45 image](#milestone-7-on-pi5) remained available after the window. Verify the claim, back up the database and inspect outstanding receipts and proposals before rolling back to the matching previous chart, values and image. Follow the [recovery guidance](multi-cluster-management.md#recover-or-disconnect). Recheck ingress, storage, access and readiness after any recovery.

## Milestone 7 on Pi5

28–29 December 2026 AEDT · [Source `db459ae`](https://github.com/zoom-jaredallen/cluster-desk/commit/db459ae08699a3d0b4ce41f2cb29f21b1a11258e) · [Endurance results](candidate-qualification.md#milestone-7-on-pi5) · [Acceptance criteria](evidence/application-lifecycle.md)

Main advanced 26 commits from `e84419d` by fast-forward. [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52278763170), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52278758828) and [Publish signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52278763159) succeeded. The latter published [workspace-v1.5.0-rc.98.53](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.98.53). The private chart and ARM64 image came from the same Git archive. Console version `1.5.0-rc.98` is unchanged. No new console tag or Kubelab rollout.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 manifest | `a44aa33b990c6fec5f98b0d3aff30a673d3b7f17b220307ab7bc9a66983fb67c` |
| Image configuration | `0dfed91e8a0628c3107b89eda795d185d5014792d9dfd237d70715f7b4cae7cb` |
| Chart | `bc5db903cfd33d7fb0f33b763e4aa79826a03dfe91ab18cce7d3c04a97398471` |

The archive, transfer, layer and CRI identity checks passed. Server-side Helm preview and strict Kubernetes admission passed. Helm moved revision 44 to **45**. The installed manifest matched the previous manifest with only the pinned image replaced. The live container reported that manifest. Service account, grant identities, Deployment UID, bound NVMe claim, six other running Pods and existing values were preserved. The new image and stack write switches are off.

**Recovery.** The [revision 44 image](#milestone-6-on-pi5) remained available after qualification. Before reverting, verify Helm history, container image and claim identities, back up the database and inspect outstanding operations and proposals. Follow the [lifecycle recovery notes](application-lifecycle.md#enablement-and-rollback). Recheck storage, ingress, sign-in and workload readiness after a rollback.

## Milestone 6 on Pi5

28 December 2026 AEDT · [Source `11b4e27`](https://github.com/zoom-jaredallen/cluster-desk/commit/11b4e2700457f3af6f9d9438e2178f90806d2ede) · [Two-hour results](candidate-qualification.md#milestone-6-on-pi5) · [Feature acceptance](evidence/resilience-and-infrastructure.md)

Fast-forwarded main from `5e28940` by 19 commits. [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52233953843), [CodeQL](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52233951622) and [Publish signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52233953958) passed on that commit. The workspace workflow published [workspace-v1.5.0-rc.98.52](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.98.52). The private ARM64 image and chart came from one Git archive. The console version remains `1.5.0-rc.98`. No new console release tag, Kubelab change or application upgrade was made.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 manifest | `90c1eec5be3a91760fdf63b6edbbad50555f8807bda9563921bde87321fa3467` |
| Image configuration | `68d9d32898ddedfd1c94679e532f39e9278da6c2383a68eec2889144222171f0` |
| OCI index | `159a745453731423156e87743c2cc0bc1ccbbd0861b433ef326cdfe7e3c27295` |
| Archive | `294ea052cfccd670dc0aefe92db6868110276c36e8a85767acaab227ab630927` |
| Chart | `b2e1e131022b056b9aa33051b8af4af95d193736a2f771385706c1b3b6798fbe` |

The transfer checksums, image layers, source revision, CRI configuration, prior image availability, Helm server dry run and strict admission checks passed. The standalone Helm upgrade moved revision 43 to **44**. The previous, planned and installed manifests matched after substituting the image digest. The running Pod reported the pinned ARM64 manifest. The effective configuration retained its previous settings and all three new write switches defaulted off. The service account and grant identities, Deployment UID, NVMe data claim and six other running Pods remained unchanged. The existing service account still has broad Kubernetes grants, including node patch and Pod eviction. Keep node maintenance and evacuation disabled on this single control-plane host.

**Recovery.** Keep the [revision 43 image and chart](#milestone-5-on-pi5) available. Before rollback, confirm Helm history, local image availability, database compatibility, data claim and any maintenance, backup or rollout receipts. Follow the [recovery precautions](resilience-and-infrastructure.md) before restoring the paired revision. Recheck identities, ingress, storage, sign-in and application health after recovery. Never replay an uncertain mutation automatically.

## Milestone 5 on Pi5

28 December 2026 AEDT · [Source `979764e`](https://github.com/zoom-jaredallen/cluster-desk/commit/979764e9a9f5fea73de197a6c6a5107b71667d65) · [Candidate checks](candidate-qualification.md#milestone-5-on-pi5) · [Feature evidence](evidence/application-intelligence.md)

Fast-forwarded main from `fb97392` and pushed it. [Verify and package](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52191030948) passed, including both native Linux builds, both developer kits and the Chromium contract job. [Publish signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/52191030892) passed and published `workspace-v1.5.0-rc.98.51`. The clean worktree at the pushed commit also passed `make verify-development`, including 107 web unit tests, 401 Chromium cases and the separate certificate and developer suites.

The dedicated ARM64 Pi moved from standalone Helm revision 42 to 43. The private image and chart were built from the same Git archive. The chart version stays at `1.5.0-rc.98`. The Helm server dry run and strict admission checks passed. After substituting the image digest, the prior manifest, planned manifest and installed manifest were identical. The release retained its other values, Deployment identity, service account, role binding and bound NVMe data claim. The six other running Pods retained their identities and restart counts. There was no console release tag, Kubelab deployment or application upgrade.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 manifest | `9dc172f92d3e19d61d54fcda7ef82fa42d8966bebe6447ebb6d2d14aa3ee2a62` |
| Image configuration | `10da345a29a01e0a0cffa6234c4c1b48b80bce3fa78261159569de9a554185d0` |
| OCI index | `0d621eaed6919d3abbc796ead0960d19f092791bd532ee586f3e498958caa004` |
| Archive | `9581bc8ddb326c690b6461578b225c42a72a0102404a8c34da2212955753dd96` |
| Chart | `95d61b6acf34f4a7109cb3ebc0823024ab2b5bf36b644755491fa68943ffe0b0` |

The transferred package checksums matched. Containerd needed an explicit local digest alias after import. CRI resolved it to the expected configuration, architecture and full source revision before Helm switched. The Pod requests the pinned manifest. Its reported image ID matches the imported index, which contains only that manifest.

**Recovery.** Keep the [revision 42 chart and image](#milestone-4-on-pi5) and the bound data claim. Confirm Helm history, cached manifest, current jobs, compatible database state and any pending restart receipts before an authorized rollback. Restore the paired Helm revision, then verify identities, access, storage, application health and authenticated reloads. Never replay a restart based only on an interrupted response.

**Post-run verification.** The two-hour check passed with 241 samples, 20 browser cycles, 603 successful API reads and zero console restarts. After the window, Helm revision 43 still matched the dry run, all retained identities matched and the previous image remained available. The new bundle, HTTPS status checks, signed-in Health, Network and Configuration, Apps and Marketplace passed again. The observer stopped and the temporary runtime and staging files were removed. The private measurement record remains on the Pi.

## Milestone 4 on Pi5

27 December 2026 AEDT · Local main `3626be6ab9de123970a2af9061bc18fb3cd7dcd0` · [Qualification](candidate-qualification.md#milestone-4-on-pi5) · [Feature evidence](evidence/platform-administration.md)

The dedicated Raspberry Pi 5 moved from standalone Helm revision 41 to 42 for endurance testing. The private Helm package and Linux ARM64 image came from the same Git archive. Helm retained the existing release values and data claim. The server dry run, strict admission checks and live comparison confirmed the image digest was the only manifest change. The chart version remains `1.5.0-rc.98`. No GitHub push, tag, external publication, Kubelab change or application upgrade was part of this deployment.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 manifest | `e4d474ea1b9e7aef44e1d81b524abcd075dfaed6fffc049b4f4bb6f16473985f` |
| Image configuration | `497746ac339d535785e076f1cd2a931221e43ca18bf717b01fe5a69ede307a3c` |
| OCI index | `80dc4fdebb1e82cba30956e466da7efa1dae8895e707280ede48332c14ba9695` |
| Archive | `498895aa0bc8cf7c53ef52bd8b12a64d8916d81b621439012a271245256ec3fa` |
| Chart | `a5c9fc3aba1dc6968b2ffb46ef1e24f05daa25d393b704efee58f0ff620add32` |

Kubernetes reported the imported OCI index as the image ID. The index contains one matching ARM64 manifest. The Pod specification pins that manifest. CRI reported the expected configuration digest and the image revision label matched the source. SHA-256 transfer checks passed.

**Endurance.** The two-hour run passed with 603 successful API reads and no console restarts. After the window, the live manifest still matched the dry run. Storage, access checks and the six other running Pods matched the baseline. The console was ready, the board reported no throttling and the previous image was cached. HTTPS and authenticated browser checks passed again. The temporary observer stopped and its runtime and deployment staging files were removed.

**Recovery.** Keep the [revision 41 chart and image](#milestone-3-on-pi5) and the bound NVMe claim. Verify deployment identity, available image, retained data, active jobs and current Helm history before an authorized rollback. Restore the previous Helm revision with its paired image, then repeat identity, sign-in, protected route and storage checks. A console downgrade does not remove policies from Kubernetes.

## Milestone 3 on Pi5

27 December 2026 AEDT · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/26da31e0f8351a5f1b9e954aa97fb52674be85a9) · [Checks and limits](candidate-qualification.md#milestone-3-on-pi5)

Standalone Helm revision 41 replaced revision 40 on the ARM64 Raspberry Pi 5. Both the chart and the private OCI archive came from the same Git archive. SHA-256 checks passed after transfer. The installed chart version remains `1.5.0-rc.98`. Use the manifest digest and image revision label to identify this build. The live manifest differed from revision 40 only in the image digest. No console release tag, GHCR publication or Kubelab upgrade was requested.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 image manifest | `3c28194e7f53de78fae5563e807d5193454cf344b4cf08a0fb854037d0700616` |
| ARM64 image configuration | `702860ce61c92c456d8c3cf55164924021990530deaec41e4e5ff6292b18fdde` |
| OCI archive | `50c86cf20d70fc10ec5d073e6406fded3a25c9dc98884298f40848fedbc65056` |
| Private Helm package | `f7903e6d3343bc7bac2e942d0dba058995c7e53c1f0c51d2dad59b783c56f9be` |

**Recovery.** [Revision 40](#milestone-2-on-pi5) used `localhost/cluster-desk@sha256:32d8a13da2f473aed08e0dc0f08f8c5fb625b9d750f26c94d158fe370a177341`. The Pi runtime resolved that digest before the upgrade. Recheck it, the Helm history, the state claim and any changes since rollout before an authorized rollback. The upgrade used automatic rollback on failure. No rollback occurred. A console rollback leaves independent Kubernetes objects and external pull requests in place.

## Milestone 2 on Pi5

27 December 2026 AEDT · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/0e85a304776b174266fe8d2a66f2a2964ff93d46) · [Checks and limits](candidate-qualification.md#milestone-2-on-pi5)

Pi5 moved from standalone Helm revision 39 to 40. An ARM64 image built from the Git archive and a chart packaged from the same checkout were transferred privately and checked by SHA-256 on the host. The chart still reports `1.5.0-rc.98`. Use the digest to identify this build. No new console release, GHCR image or Kubelab change was made.

| Artifact | SHA-256 |
| --- | --- |
| ARM64 image manifest | `32d8a13da2f473aed08e0dc0f08f8c5fb625b9d750f26c94d158fe370a177341` |
| ARM64 image configuration | `544fda2f95d26d75ca85d7c1425057a1870ce928cdb4116f640eada6785466b4` |
| OCI archive | `0300a8207fc1e6245792043f889f4b31e218367802bce7018e4afb02d41e7283` |
| Private Helm package | `94a6e6fb161c4e8c1e4d521ddc68b0fdeb5e5a1b78994e8cfe4fdaf72c7a1b68` |

**Recovery.** Revision 39 used `localhost/cluster-desk@sha256:6cebd754986316be1a6d54dd28117bd54742af1f48e70bb070f821288770353e`. That image was available locally at upgrade time. Recheck availability, chart, values and state compatibility before an authorized rollback. Protect the [state volume and template history](development/application-deployment/README.md) first. An older binary cannot manage the new template records. Rollback was not exercised.

## 1.5 RC98 mixed-architecture qualification

26 December 2026 AEDT · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/a009d18985338c5775c68751a1f10f2f39fc7214) · [Main build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51878230335) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51879676300) · [Lab results](candidate-qualification.md#15-rc98-mixed-architecture-qualification)

Tag `v1.5.0-rc.98` published the GHCR image. The workflow retained the Helm package, values, offline archives and developer kits. Independent verification matched provenance, the index, both platform digests and all eight files to the reviewed revision. The Darwin ARM64 kit passed starter and local preview checks. Publication followed RC92 with no separate GitHub Release.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `24b6b0f94015db36a564e417e115110c37437042dca2ab4b7e71bd41a2479d40` |
| amd64 | `c0544b8a98430d5c1e582e800da64c39ec0274b2d42776f77135db644ef55cf5` |
| arm64 | `6066a41c7b9b674b8f2fad5f25680192f1beaf4eef9facc1b2f2bdbf1e13e400` |
| cluster-desk-1.5.0-rc.98.tgz | `62af6e333a4acf7fee3beebb74e45239d1134ef5390f74331b32b07ac7f34705` |
| cluster-desk-values.yaml | `d8272ef3735c08453a26dcabf2108ef28fc0787e55ea8a9aed2a7ef122932a9f` |
| deskapp-darwin-amd64.tar.gz | `8896d36d5691f36c9e1fbd40257589319d95094221cdbf49680ce88dc8347881` |
| deskapp-darwin-arm64.tar.gz | `168ebd00f1f40a9468b62751b13a504a13d5288b10fae199c7e39ec507997a16` |
| deskapp-linux-amd64.tar.gz | `6eefee9104ffc135761493e8fa72c716dac2a408151f88b97d95ad2e43c8970e` |
| deskapp-linux-arm64.tar.gz | `8ca51e5bd4a3e71fb20ea5a289e27705ff98b616d34c9c5e1b3d55c060124fc8` |
| offline-amd64.tar.gz | `c0bb97fa20c09037b073a968d02e9c255da8d381ce5b969283eddb7cbd802366` |
| offline-arm64.tar.gz | `265cc685a8ed512fc693bcc97d4ec93acbff0f43af5d87fc15f6a8acc2d165d0` |

**Kubelab recovery.** [GitOps change](https://github.com/zoom-jaredallen/kubelab/commit/dbea8efdf8fff10fcc48eb02a7764d1b4f4a3da0) pinned source and image. Flux briefly applied RC92's chart with the new image at Helm revision 192 before converging on `1.5.0-rc.98+a009d1898533` at revision 193. The prior known pair was revision 191. For recovery revert both pins to [the RC92 configuration](https://github.com/zoom-jaredallen/kubelab/commit/756d21e305cc7f536618835977c599ae4f797dc3) through Git, reconcile and verify the chart commit, running image, activity volume and protected routes. A one-step Helm rollback would retain the RC98 image.

**Pi5 recovery.** Revision 38 replaced the private image at revision 37 with the verified index. The previous reference was `localhost/cluster-desk@sha256:c7c0a70e270d912530abfc3ff638dae6b1d6e2d28ca7656741c42fde779d0cc2`. Before rolling back, verify revision 37 and the local image are still present. Restore that Helm revision with the existing data claim and TLS configuration. Recheck ingress, sign-in, inventory and Marketplace access. No data restore or application upgrade was exercised.

**Follow-up.** The [post-release review](development/rc98-post-release-review.md) reproduced five gaps in isolated fixtures. Prioritise disk deletion safeguards, archive verification and release-name reuse checks before broader deployment. Both labs have S3 backups disabled.

## 1.5 RC92 scalability and maintainability

24 December 2026 AEDT · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/1a1a82f5e1705c5dbb3d7853b66d284fd9622522) · [Main build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51577765378) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51579717101) · [Lab qualification](candidate-qualification.md#15-rc92-scalability-and-maintainability)

Tag `v1.5.0-rc.92` published a multi-architecture image to GHCR without a GitHub release. Chromium, contracts, native ARM64 and AMD64 builds and both developer kit jobs passed. Independent verification matched the tag workflow report for provenance, platform digests and eight artifacts. The Darwin ARM64 kit passed local starter and preview checks.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `f4f5729d495e8bdb3e804660b66b243fd53b5c5bd8c9f1f0b0e5335a48fb423a` |
| amd64 | `196bcb95f39b493000d34e9fcb3c89dc5f6edbd9c33422d936a2772a4027c7d2` |
| arm64 | `d963a3ee3ad8d4e418d5369d47b29ceda72a65ecd6506ab77732af32f64d3025` |
| cluster-desk-1.5.0-rc.92.tgz | `366f860c51af86e7a91355c379b7d22edd3f080aed310b489d09342c6da58c43` |
| cluster-desk-values.yaml | `9219ea9691212055f1ef9f98bc6f8007bfee2cbe90460ea9b07141656c2d34a4` |
| deskapp-darwin-amd64.tar.gz | `d8d24f55d4844f3acbda002531d5c93256e3f6ab8498966290341315952ac53d` |
| deskapp-darwin-arm64.tar.gz | `f90585b4fca65cf49004e65bf34e8f4e3835a80b7874fb17d1ccd2f7f1b79ca5` |
| deskapp-linux-amd64.tar.gz | `beca8be9a679925376cafbceae8ebc44ed576dbca9e1eb873c2da8939cb00a6e` |
| deskapp-linux-arm64.tar.gz | `47d916f7623f88ad8fa0d2043816c3b0b1c17884c4d616cd735af147e36e529c` |
| offline-amd64.tar.gz | `6e48bd60687bc19eeb2597e3b138e891a52725decb432a125b9d7510a00d4bcc` |
| offline-arm64.tar.gz | `893920d0a1dd062b2d8b16e3a2cef88f39cd231a18d415f578584b49818478af` |

**Kubelab.** [The Flux change](https://github.com/zoom-jaredallen/kubelab/commit/756d21e305cc7f536618835977c599ae4f797dc3) pinned the verified image and chart source. The 12 rendered resources differed only in image and version metadata. Deployment tests and server-side admission passed. Helm deployed revision 191 with chart `1.5.0-rc.92+1a1a82f5e170`. Flux reconciled the new image before the new chart. Revision 190 paired the RC92 image with the RC90 chart. Use revision 189 as the rollback reference. To recover, revert both pins together to [the RC90 configuration](https://github.com/zoom-jaredallen/kubelab/commit/1a1088c14488abbf70fa4599b03b62f7ac35b939) and reconcile Flux. Recheck the image, chart, activity volume, protected ingress, installations and schedules.

**Pi5.** The two-hour run covered the private ARM64 build of the tagged source at Helm revision 17. [The test record](development/rc92-performance.md#deployment-and-recovery) includes its digest and recovery instructions. The public image was tested on Kubelab.

## 1.5 RC90 recovery and efficiency

24 December 2026 AEDT · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/eb468784e4677ff2a532b8c21a5d0d89c165f027) · [Main build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51509074352) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51510800566) · [Lab qualification](candidate-qualification.md#15-rc90-recovery-and-efficiency)

RC89 was a development checkpoint. Tag `v1.5.0-rc.90` published the GHCR image without a GitHub release. Native ARM64 and AMD64 jobs, both developer kit jobs and Chromium passed. Independent provenance and packaging checks matched the tag workflow report for the image and eight workflow artifacts. The Darwin ARM64 kit passed the starter and preview checks.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `c03f514b761b225109b2f76717f8c634fb63997b56f808d5170a0e39be1ff9c7` |
| amd64 | `4ec1939ef1af3b0862e1d237d4c300947ca1c1657153eb781a21700940382803` |
| arm64 | `00c92c6b7f713e655554faeed6ede9c0260773c6f381004492307f0f74667b93` |
| cluster-desk-1.5.0-rc.90.tgz | `bd610dc4a9803efa655e473fc99889e30f11087473c576c6e65f1171c3304165` |
| cluster-desk-values.yaml | `0591384388f87ec3560dc7bfb45e04307712bec318a9c08dbac6d57a51ddc431` |
| deskapp-darwin-amd64.tar.gz | `4f11f786df212b785f98404842e176bf7976446c6a287e8cba5b4ded626f5c8f` |
| deskapp-darwin-arm64.tar.gz | `84652026270bd9267418b2b97a7bf1fc01daed0c67912b1554c78f414f9d8eda` |
| deskapp-linux-amd64.tar.gz | `8f7c6029993c5ffe63732527cc78c7a9a4452828d9d484731e7d06f85afc3886` |
| deskapp-linux-arm64.tar.gz | `070814e6be4cec935f481b46bba46328bdc0e89d215ae5444687935d1f0b5cde` |
| offline-amd64.tar.gz | `0b056131b5629812a1fa7c3f8a36fb66500965b982451ec2ebb2ba4355d2bd0a` |
| offline-arm64.tar.gz | `6a3624761e0fb70505b6b4b21cdb02aa095a4c134bb2557882e044efb36079d5` |

**Kubelab.** The verified chart rendered 12 resources. Only version metadata and the image changed. All 17 deployment tests and server-side admission checks passed. [The Flux change](https://github.com/zoom-jaredallen/kubelab/commit/1a1088c14488abbf70fa4599b03b62f7ac35b939) brought the release to revision 189. To recover, revert both pins together in Git to [the RC88 configuration](https://github.com/zoom-jaredallen/kubelab/commit/8535e0eb6a5e6b67aa446d9df6de93174c1ae1bb) and reconcile Flux. Confirm the image, chart, activity volume, protected ingress, installation identities and scheduled jobs.

**Pi5.** Helm revision 12 retained the private ARM64 image built from the tagged source, `sha256:80a934563c18478685a541c5d0e0b0e3bd35687c1d13900bcf2975f9063afd8e`. The endurance results apply to this build. Check history and storage compatibility before rolling back the console to revision 11 (RC88). Verify the original volume, HTTPS, sign-in and catalog. Neither lab upgraded installed applications.

## 1.5 RC88 performance and reliability

24 December 2026 AEDT · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.88) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/d57af82abe1c8d39fa756a55997fc06ae8b89791) · [Main build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51441232134) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51443609575) · [Lab qualification](candidate-qualification.md#15-rc88-performance-and-reliability)

RC86 and RC87 were development checkpoints. RC88 passed native ARM64 and AMD64 verification and Chromium CI. Independent verification matched the release report and all eight hosted assets. The Darwin ARM64 kit ran the starters and local preview outside the repository.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `d89e75060539873f0586d4b0123db5aab1d961695df5df533edb1648e346b9d9` |
| amd64 | `c5fa7e533ad093cdcfe12dd711ef3ee34da8e7e1f5c73318be88a66c90917cc1` |
| arm64 | `24f425b7857f4ce537b8fddb2b8b1a52ecece48ec9a45983d8976f112d94f428` |
| cluster-desk-1.5.0-rc.88.tgz | `800245a418a7f2f3493f5e60de0eb163d07dcf33f6824a4ba95491a8bc57838c` |
| cluster-desk-values.yaml | `881e51dbfaec47f8fdc6a10ae011297ca6e147bef7b68c55c11a4be44ec25fbe` |
| deskapp-darwin-amd64.tar.gz | `ac82fc7961366232b7ca9b2fad5862c529846a83def19f4a7f3dca23e6057e3b` |
| deskapp-darwin-arm64.tar.gz | `27da71717478add327683e0800e317e76439ea08b922bedbb0e72329ded4424d` |
| deskapp-linux-amd64.tar.gz | `1b367ab2afb3c0d1910a41413b7d7e970d3cc67f5f70e09161d7f2a350ce3961` |
| deskapp-linux-arm64.tar.gz | `182e1db6f106dcb6375d2708217c991c25d78ee2aeebf8a119af9be104d4ed3e` |
| offline-amd64.tar.gz | `d06fee8939c9208a064afcc504bbc26ec8aaca0c0c1abe9b68e3549d7f40619b` |
| offline-arm64.tar.gz | `1979411d59e5d53ccdeaa1e9c7fc64c331cc2ae911f459bcf97a46c4b17a0a43` |

Kubelab deployed [the chart and image pins](https://github.com/zoom-jaredallen/kubelab/commit/8535e0eb6a5e6b67aa446d9df6de93174c1ae1bb) at Helm revision 187. Revert that commit as a pair to restore [the prior RC85 pins](https://github.com/zoom-jaredallen/kubelab/commit/8938bd93d42a6c6558e92e3fe54d8024a865997a). Confirm Flux readiness, the previous image, HTTPS, installation IDs and the activity volume. Pi5 retained the [private ARM64 build and its existing recovery path](development/rc86-88-quality.md#pi5-deployment-and-recovery).

## 1.5 RC85 guided NetworkPolicy configuration

23 December 2026 AEDT · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.85) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/73bf3dc8990e22739a2a5111771d5cd35961e2fc) · [Main build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51268462319) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51268469732) · [Lab qualification](candidate-qualification.md#15-rc85-guided-networkpolicy-configuration)

The tagged source passed `make verify-development`, including 318 browser tests, 67 frontend unit tests, certificate and developer preview tests, Go race checks, API and chart validation. Both native image and developer kit builds passed. The independent report matched the workflow. The Darwin ARM64 kit passed the external starter and preview checks. All eight hosted assets matched the verified files.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `a6b051c5e2e359c31af87c30ce20151dfb8442a6614a15e7aec155c838fdacc0` |
| amd64 | `89921fe8a018a09ac9d11e4f13e64570bca07bd0ddcfc5bd4700567c67b6d6df` |
| arm64 | `76f636b1823b324b76618a9f15011d593b278c18b2d0885ca1ea72790a9db9dd` |
| cluster-desk-1.5.0-rc.85.tgz | `0cb1a1f578d18a1d9b964ed5bbb5c582a518d3db69225a289103d5528b26c515` |
| cluster-desk-values.yaml | `c0cfc7ec6800e4fb29afc0db17178f1392fefbf4043631c60e90eddbe38cb632` |
| deskapp-darwin-amd64.tar.gz | `f390f9db8fe2e58a4a77ef7ab2d92e3e6b1a1c75641bef999edb9a3cb43c3570` |
| deskapp-darwin-arm64.tar.gz | `56bd404ee60f1c73c61f9ea4a75ba838d0fe8327646e1fb8f9f83a1c8ca0b4ea` |
| deskapp-linux-amd64.tar.gz | `b28b21ff5ded92341ab063cd4a12fdb7b3c2020579d608374c0db3aca41fcc77` |
| deskapp-linux-arm64.tar.gz | `7c1006ce5ab94a9a2a6e85ba7c9296c3339d43e28a0d23438c04732c8a1789b5` |
| offline-amd64.tar.gz | `afdc8e34adbae05b9885740e744eae10fc8a35427b8a4bc8cca92e174a239402` |
| offline-arm64.tar.gz | `7084246bc3a66faed37a5a9652516eaa97ea51f18cea11d03184484434645cf8` |

**Kubelab** deployed Helm revision 185 on ARM64. Revert the [GitOps chart and image pins](https://github.com/zoom-jaredallen/kubelab/commit/8938bd93d42a6c6558e92e3fe54d8024a865997a) together to recover RC84. The [Headlamp admission exception](https://github.com/zoom-jaredallen/kubelab/commit/c78945dc93db5eb01a8cfaf27823ed9eb5de15ba) is independent. Remove any matching rule before reverting that exception so admission still permits cleanup.

**Pi5** deployed Helm revision 8 on ARM64 with the existing values and NVMe volume. For recovery, roll back to revision 7 and check the site-specific ingress TLS Secret reference and HTTPS.

## 1.5 RC84 guided NetworkPolicy checks

23 December 2026 AEDT · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.84) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/38ec0345ce4abf79012df3a78f7e70a237a03b7e) · [Main build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51239090069) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51239097284) · [Lab qualification](candidate-qualification.md#15-rc84-guided-networkpolicy-checks)

The tagged commit passed `make verify-development`, including 318 Chromium tests, 67 frontend unit tests, certificate and developer preview tests, Go race checks, API checks and chart validation. Both native builds and developer kit jobs passed. The independent provenance and packaging report matched the tag workflow. The Darwin ARM64 developer kit passed starter and preview checks outside the repository. All eight hosted asset hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `ce12d11794b648d72c9ce10264e42c112a87d594fd51359e57d824abf90130b6` |
| amd64 | `1a686c016c2ed9e93a3210cf06f24cb99f10ab5fe4ff2e7e91db18fc3ee457b4` |
| arm64 | `a2f98881524b4c75028c7adfcd44c4c9097b7893b53e70d38adb722ffa00363c` |
| cluster-desk-1.5.0-rc.84.tgz | `d479144dac7c7fadabc8a171cc511b5a3a29f34972415b8ddb6317415970c480` |
| cluster-desk-values.yaml | `133a2c8147b7c43ccaa1649aef8c86c5ab1565d847de3878f135f435231f8245` |
| deskapp-darwin-amd64.tar.gz | `578c41501d92a18312ae39a12a0ba8fdb340a1986b0c010fe33a6ed1843eda72` |
| deskapp-darwin-arm64.tar.gz | `68c566aa415eaea32d4bee351d97fde4701b006dbb6607e7e7880b11f72bd6f0` |
| deskapp-linux-amd64.tar.gz | `dec084bc43900a90a29820d5b61a70b3eacacfe7431a2d8e27ce3aa203fbb6fe` |
| deskapp-linux-arm64.tar.gz | `5dd2e87712a9ac1953d25efedce6019452ce8f5ebde7903b140e82f229f0987c` |
| offline-amd64.tar.gz | `5008c30d2c46c8d7c3df644508bf4b9a81821afc20a2375b3c3673846cde6f1a` |
| offline-arm64.tar.gz | `1ce51fa88301796a9b6e3b7cecd16a4c0d4942b1941bae020af65c5528b11393` |

**Kubelab** passed 17 deployment tests and server admission. [GitOps change d333dc99](https://github.com/zoom-jaredallen/kubelab/commit/d333dc99b3526768e68690996823c3f73edc4e60) pinned the chart and image. Flux reported Helm revision 183 on ARM64. Recover through GitOps by reverting that two-file change to the RC83 chart and image pair.

**Pi5** passed Helm admission and image pull. Helm revision 7 reused the values and NVMe claim on ARM64. The quickstart template omitted the site-specific TLS Secret reference. The deployment script restored it and HTTPS passed. For recovery, revision 6 contains the RC83 values. Recheck the ingress certificate reference after rollback.

## 1.5 RC83 guided Helm access

22 December 2026 AEDT · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.83) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/ab83c9a0486adf0956295b86b6e88d5a553e27ff) · [Main build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51048143860) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51048151471)

All 318 main Chromium tests, the certificate platform test and the developer preview test passed locally without skips. The 67 frontend unit tests, Go race checks, contract checks, native AMD64 and ARM64 jobs and developer kit checks passed. Independent verification matched the workflow report and all eight hosted file hashes. The signed catalog stayed at Preview 6.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `f478f2ce79a6d6e496b68615c0d67ce636da3bef4fb416e85237059847aab2db` |
| amd64 | `9d430c018deadc4538487a6b49553c17e5c33270d86b0a41bdf387b7430d0738` |
| arm64 | `bd3b7bf859bd79d1d4cd66116f4ee86d5581d97151848dd8212d6a085af6104d` |
| cluster-desk-1.5.0-rc.83.tgz | `ae006eb77d2dcf11fb5b3e1aec272f5c797fcbe1241e8954a1e5613d90d7eddd` |
| cluster-desk-values.yaml | `e9d07d728db8dd6a0572510409e8d2d208732a14c47dd37c534a7598374ee835` |
| deskapp-darwin-amd64.tar.gz | `d4067c78a464f22e1c8cba1298a1a3691585bfb5c05b57ed39cdd7833c2fe141` |
| deskapp-darwin-arm64.tar.gz | `df7f9e355acb5dd6169cf3b34515baba7df5e9daa7fcf439d5371daeb1c92763` |
| deskapp-linux-amd64.tar.gz | `a1311e104d7d4943710b44a4ac9de0d6b2ec54344663204948170e63d4fa06f8` |
| deskapp-linux-arm64.tar.gz | `33061f8bb4f134c2193aa91fe4fa3ca118a8ba8ba9deddab8bc06262a50826b4` |
| offline-amd64.tar.gz | `a195350e9fdb42b81e22a8b2c3f7226568a2e9a9eee73193222a43e28dab672f` |
| offline-arm64.tar.gz | `1c09c10c191b2ad8e0d8b7833b0fcc77d9ebf09e86440788bd8c6bd9b12856b0` |

### Lab checks

**Kubelab** passed 17 deployment tests. [GitOps change d15c2b47](https://github.com/zoom-jaredallen/kubelab/commit/d15c2b475ffb389e1ff5fee04af2ccb025d5d8de) deployed Helm revision 181. All 12 installation identities persisted and their Apps tiles rendered after refresh. The first tag run encountered a registry upload error. Retrying the failed publishing job on the same commit succeeded.

**Pi5** deployed the verified chart on ARM64 with Helm revision 6. The upgrade reused the existing values and NVMe claim. The deployment script restored the existing ingress TLS secret reference after Helm omitted it. HTTPS and the authenticated console worked afterwards.

Both hosts ran the verified image with zero restarts at inspection. The authenticated Marketplace home retained its Discover artwork, Applications and Infrastructure links and all 13 app icons in bounds. The Kubelab screenshot comparison found no pixel changes outside app icon areas. The original capture used lazy loading and the follow-up capture decoded all icons.

See the [guided access results](candidate-qualification.md#15-rc83-guided-helm-access) for the four successful live LAN tests and cleanup on 23 December. To recover, revert the Kubelab GitOps pin or use Pi5 Helm revision 5 and recheck its ingress TLS reference, image digest and persistent claim.

## 1.5 RC82 Apps and guided access

22 December 2026 AEDT · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.82) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/55d297a4c6826f646900e69dc4d36dde67478bf7) · [Main build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51024248195) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/51024256863)

All 318 main Chromium tests, the certificate platform test and the developer preview test passed locally without skips. The 67 frontend unit tests, Go race checks, contract checks, native AMD64 and ARM64 jobs and developer kit checks passed. Independent verification matched the workflow report and all eight hosted file hashes. The signed catalog stayed at Preview 6.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `6cd0b15cd369d239cdd470626cb7f7c74d40636a3c9d9f02b32582397fd4a63a` |
| amd64 | `9903c34e16bd647c1381ee00d410c00eecdf7275769e696c3aa3c4f8963157fd` |
| arm64 | `080afb15201de8c88ea69537d0c697e2b9c3fe8219b4eb1164b02498a02b5db3` |
| cluster-desk-1.5.0-rc.82.tgz | `f5cd33ed32d400afc48a2e13cb7b2842c7d17c7ad660cce3a68ac4ec1fd323a3` |
| cluster-desk-values.yaml | `9113fd5b07f761a78a8b056315448e4505a6c40718063e4826bba2687ea47755` |
| deskapp-darwin-amd64.tar.gz | `d330713a1c5bae0333cf823a2b8816a96e3c24d17a09dfcd0fa2134d1ee678ed` |
| deskapp-darwin-arm64.tar.gz | `3bad2470b1a0d0d21440752d6abda0142c3cd429edf26d45a91fedfa2d5671ef` |
| deskapp-linux-amd64.tar.gz | `ca9c489bc0cf6ea0411c56d1095e2747a497318944819a0c1f9b63502f8b39b3` |
| deskapp-linux-arm64.tar.gz | `817d5e88ffcf4c10e4483fdefd04ed106603671b6cacf59526086eb6b5658d7a` |
| offline-amd64.tar.gz | `d5cb2403c2566b8804e3800bc8f1442e9032e02da13b2b4d525fc64bb81fc4d8` |
| offline-arm64.tar.gz | `d3082ea3c82ffa02ed3b22121708df354c79229f35d08aa7f6253f3d284f999f` |

### Lab checks

**Kubelab** passed 17 deployment tests. [GitOps change e5c5936b](https://github.com/zoom-jaredallen/kubelab/commit/e5c5936b347fc524e4abcd2fa530647210b94da7) deployed Helm revision 179. All 12 existing installation IDs survived the upgrade. Apps displayed 12 tiles after reload in both themes. Jellyfin returned one search result. Enter opened its guide. Seerr retained its launch link, Valkey showed TCP port 6379 without web publishing controls and Renovate remained suspended. The illustrated Marketplace layout matched the RC81 capture outside app artwork, and all 13 signed icon digests verified.

**Pi5** deployed Helm revision 5 with its existing NVMe claim and browser TLS secret. The rebuilt lab started without installations. A lab-only approval and admission rule allowed the pinned private Headlamp chart and rejected modified values in a server dry run. An administrator installed Headlamp 0.46.0 through the signed Marketplace. A startup readiness check failed once before the endpoints became ready. Apps showed one tile in the application namespace and across all namespaces, including after refresh. Search showed one result. Both themes displayed the icon and guide. The private test installation remains available.

**Guided access** passed live Ingress dry runs for Jellyfin and Headlamp with no route applied. Loopback forwarding reached both web interfaces with HTTP 200. Both services remained ClusterIP. No automatic upgrades were enabled. Plex remained pending.

**Known limitation.** The guide lists NodePort and LoadBalancer for both deployments. The service editor blocks review because Helm manages the workloads. Neither path qualified for publication. Check managed target eligibility before offering these choices, retain server ownership checks and cover Helm-managed targets in browser fixtures.

**Recovery.** For Kubelab, restore the paired RC81 chart and image pins through GitOps. For Pi5, Helm revision 4 predates the test approval mounts. Verify ingress TLS after rollback and retain the data volume. A console rollback does not uninstall Headlamp.

## 1.5 RC81 Apps and Preview 6

22 December 2026 AEDT · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.81) · [Tag build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50955914812) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/af48d7c25b6a056c911755f74c30ebdca8b94feb) · [Lab checks and recovery](candidate-qualification.md#15-rc81-apps-and-preview-6)

Independent verification matched the tag workflow report before publication and again against all eight hosted files. The chart pins `ghcr.io/zoom-jaredallen/cluster-desk@sha256:6b90b6af148fbec286adf5e89c72718732627376c327da61490de331a5f04c67`. The Darwin ARM64 developer kit passed the starter checks and served the local Flux Sources preview outside the checkout.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `6b90b6af148fbec286adf5e89c72718732627376c327da61490de331a5f04c67` |
| amd64 | `2d1d3335d9cb73463d135ee9e07955276935d594fa8e84d8e82e209d317c38b6` |
| arm64 | `2166cd5a2153fcc573601cd3b024be0debbb315e17dd6ba0738eae2b212477cf` |
| cluster-desk-1.5.0-rc.81.tgz | `f5404c36989089eeb86791d0f3b1f3b03675dda8cc22f914c63ca11450f444f5` |
| cluster-desk-values.yaml | `d3b029db7e6d1ccc89bb699211b98c347d9d927e6b1a17e8cb9ab74d8156e3ff` |
| deskapp-darwin-amd64.tar.gz | `fb4e5e9496373434c9f50f7076a263bc2b2d79b2bc2730e294fdeb1f46f0bdac` |
| deskapp-darwin-arm64.tar.gz | `e0e5740c531f4445a4a24dd854253e528908ef3136a3553078723a511483b5c3` |
| deskapp-linux-amd64.tar.gz | `9b10351e80aeada9ac0762a26358c50cc1d8b4efcd0dac7699c7b0eb9e3f2658` |
| deskapp-linux-arm64.tar.gz | `5929fcfa03b9b899727378ee66859ab34c375da37678b5d80bd1c366df292598` |
| offline-amd64.tar.gz | `9698727f8f5a789c8a4bbcf7d3462bca7de0148737d34224ca03319e43b5b7aa` |
| offline-arm64.tar.gz | `1ab9dd95c0f0466aeebb5fb3f8aa66c25b5c7201cc3fa8954a2d0645c5bba086` |

[Signed Preview 6](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50955941254) points to `ghcr.io/zoom-jaredallen/cluster-desk-apps@sha256:b6bce770f0cdbca19927673a640a7db65fed908f1022f7117315ed71f9e2d9fc`. The revision tag and Preview tag resolved to the same digest. The downloaded envelope matched the [receipt](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/abb551070ed01717ea92705bc0baf20168398106/intake/preview-receipt.json). Both signatures, the root reference and all blob digests passed verification. Only artwork changed across the 13 listings. The 12 profiles and chart versions match revision 5. Plex remains pending. Stable and automatic application upgrades remain disabled.

## 1.5 RC77 performance and Pi5 endurance

21 December 2026 AEDT · [Verified build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50695737637) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/ae2300728523da97368d670c05d56f28aebe4b8d) · [Test scope](candidate-qualification.md#15-rc77-performance-and-pi5-endurance)

Independent attestation, chart, platform and offline checks matched the workflow report for `v1.5.0-rc.77`. The immutable image is `ghcr.io/zoom-jaredallen/cluster-desk@sha256:601df263878ffe6f1a3f8997774be2052e32cee3effbb9a6d15fb472157f83b7`. This promotion published the GHCR image and workflow artifacts only. This promotion made no changes to Kubelab. Pi5 uses a separate private test image. The Stable catalog and installed applications are unchanged.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `601df263878ffe6f1a3f8997774be2052e32cee3effbb9a6d15fb472157f83b7` |
| amd64 | `db29a586d07efecf15538a405ab21ce7f1d504400c69704bd7fbbd5ee10528e0` |
| arm64 | `e0d7f40542466687f72db58b4b02604fa887797323e64572692863b4a3f31892` |
| cluster-desk-1.5.0-rc.77.tgz | `8ade6fe38d946a3596216b88f4c31d71b167c224dc5187fb684d67cb012a7e88` |
| cluster-desk-values.yaml | `23ea89eb62d2543b5909f88c5db635b8a8e4db598a2157288631fcb364da74c0` |
| deskapp-darwin-amd64.tar.gz | `0bae6b0de5ab92e10b611a161537a1267764c4f3a0033046294975f5cf417360` |
| deskapp-darwin-arm64.tar.gz | `bb6eb447946b1071d9568ace921b7fcbcc52bf35d1b1d6a88febf070f9331573` |
| deskapp-linux-amd64.tar.gz | `8b32808a88c0e6237c6f2734fc2668bdfe61330038052d32ba7d1788eea9dd85` |
| deskapp-linux-arm64.tar.gz | `fa69aa22d775a3837573ddd56a7fc05824be6ef5352d5f8471015001facbbc5e` |
| offline-amd64.tar.gz | `1d6b479c3053990dafdfdbf39867f2d8c82b94113e81020262138f841642e4c9` |
| offline-arm64.tar.gz | `178aa3cf45de248105c7fcd9539f86f6c0b1a3e6e2a7420b6ed59457afb6d8eb` |

Keep the previous [RC76 image and chart](#15-rc76-performance-and-reliability) together for rollback. No GitHub Release was created.

## 1.5 RC76 performance and reliability

19 December 2026 UTC · [Verified build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50495933185) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/dde4389912b36b470945bbc152ea73ce1df9df62) · [Test scope](candidate-qualification.md#15-rc76-kubelab)

Independent verification matched the signed image, both platform digests and all eight files for `v1.5.0-rc.76`. Flux applied Kubelab revision `708e9d200c3ee0c1561d7209b004e0df970b89e8`. Helm revision 175 used chart `1.5.0-rc.76+dde4389912b3`. The ARM64 console was ready with zero restarts. The scheduled verification job succeeded on the same image index.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `ada4473fb18aa9bb8659764d042623414a79c5cef9396b83ffa12a725049e2e1` |
| amd64 | `335848da75d3825f78e513888def23319db6c9ae9c3e4142864fb99658917aad` |
| arm64 | `a1e64405e36246f26f54069a34a451ba213b87b845d651f760392617b8f0d12f` |
| cluster-desk-1.5.0-rc.76.tgz | `09a4239ee0ca99c6149617dd5f1e62b39c997c5c2d1d60610ed00f0d1d4fd3de` |
| cluster-desk-values.yaml | `ff512402a12ef2b79a89fd46c265f8bd8747b5427ff274545244bc43aad05b64` |
| deskapp-darwin-amd64.tar.gz | `fcce7274f43e206d1f36fcb846629a924534103373bf0d1cf473727a7d4aef5e` |
| deskapp-darwin-arm64.tar.gz | `6b57bc4618c5c010e7401609f69f4ce92791b83cbc7f2b82d1d28216177f2a6c` |
| deskapp-linux-amd64.tar.gz | `6f29fa9900a6b7821b0dc7dcc55cf88d7fdd3b8f60f5fd5d2ce9336c549ffa06` |
| deskapp-linux-arm64.tar.gz | `a573e43adf1ac363e53eeb08fe07b0a4c0892fd0062493b4729f39113176c72e` |
| offline-amd64.tar.gz | `80431e3d1d7803e4a2b4006428e5719d99def8c914149a7cab4b7181e31c1d68` |
| offline-arm64.tar.gz | `e6d7eed43045f5e200d0ba5dc8d13f3cd2992673e5f44980f76d65f1d306ce82` |

For recovery, revert the paired GitOps change to the pins in `3761b713ee0e6cb6d79a0a4b8d2c0c13468021e8`. Helm revision 173 used [RC75](#15-rc75-guided-marketplace-installer) chart commit `bfc164f4023157088436986960dc85641f9d56bd` and index `sha256:9913deaa61da0cc0df508a13dbc5f14793adfd73ddc9c94fbee08d511e5e173f`. Skip transitional revision 174, which paired the previous chart with the new image. Preserve activity data and application volumes, reconcile Flux and verify both pins and authenticated access.

## 1.5 RC75 guided Marketplace installer

[Shared Kubelab verification](development/app-marketplace/installer-review/kubelab-rc75.md) continued through Helm revision 173, including restoration of the standard policy and verification of installed apps.

19 December 2026 UTC · [Verified build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50474976110) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/bfc164f4023157088436986960dc85641f9d56bd) · [Test scope](candidate-qualification.md#15-rc75-kubelab)

The release verifier matched the tag workflow’s report for all eight files and the multi-architecture image. Kubelab applied GitOps revision `5f66a79f` through Flux. Helm revision 169 used chart `1.5.0-rc.75+bfc164f40231`. The ARM64 console ran the verified index with no restarts. The scheduled verification job completed on the same image.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `9913deaa61da0cc0df508a13dbc5f14793adfd73ddc9c94fbee08d511e5e173f` |
| amd64 | `85f0b4082ca1c19385a8ed07ee755627c8971d654775456b9790785b44cd0174` |
| arm64 | `ca7e0c3b68bd7c8789cefcd5482ad4c1248e22b2c59e6e37ebffe4b70f85478e` |
| cluster-desk-1.5.0-rc.75.tgz | `2878b480a3258e115bd1a5b1974474e326dd1f201690967cccb5dbcfc9cc5b9a` |
| cluster-desk-values.yaml | `80031f5b515d714cec5e64e6a02007360e4590982f37c13021c027f8c803a03e` |
| deskapp-darwin-amd64.tar.gz | `40f95ed0fac2d0da0e29016b5705c745e901777575fb196c718f044a13c995f3` |
| deskapp-darwin-arm64.tar.gz | `debfdecc8916f561a9bb3c46fd404b5774db010e15d3d1b5f0449b8aa271a925` |
| deskapp-linux-amd64.tar.gz | `0f2c034157c1c0d088bcb5d0a2e4ef43f460ae372bc7657711adda8814dab22b` |
| deskapp-linux-arm64.tar.gz | `6e10911c97c88dbc5fecf017b9ec22de9a285beca3c1cbf2d5f5d03952ddec21` |
| offline-amd64.tar.gz | `9109d85f80e77262b8dcb85ed50d68ad92fed32d12bbcdebd4899e20c8aab050` |
| offline-arm64.tar.gz | `6417cd585bb793b563c0df07ee7e99ee759441424d325f20ebb95f507b490646` |

Recovery starts from Kubelab revision `f563832e` and Helm revision 167. Revert the paired chart and image change in GitOps to restore RC73 chart commit `8b2b19092847f8ab8f0e04aa1a80497730a4635d` and image index `sha256:71d2f57b52256a6d0ee4aad5a43e410fa61aec2bbca27bc469fd262e5ead8e60`. Preserve the existing activity volume and review any installations made since rollout before reverting.

## 1.5 RC71 · Seerr installation and private access

18 December 2026 · [Verified build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50192462221) · [Source](https://github.com/zoom-jaredallen/cluster-desk/commit/1b3480a4e731670f226dc4d64f334737c5e44b2c) · [Kubelab rollout](https://github.com/zoom-jaredallen/kubelab/commit/32791e02957d9f3ba2bffef7c7af88b8d0683f2f)

The independent verifier matched all eight artifacts and both native platforms. `make verify-development` passed, including the illustrated Discover check in both themes. Both hosts verified signed Preview 3, ten approved K3s profiles and eleven listings. Plex remains blocked. Catalog refresh leaves installed applications unchanged.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture image | `05478ccb4e8c9e6ded18041fe23fff1721f4b3fcb3992e276d0bd4b2c3015f67` |
| Helm chart | `4380749c58c7652312bcb18d30d929cf90094042ba9cab6f08b606bc57a77cf1` |
| AMD64 offline archive | `406fe3bd3967a4ee98aa0c53b1938f2ed93e65cc8e2f74b1ca274d857802fa4e` |
| ARM64 offline archive | `56a8043b094384297c834fd269afdd699c4fcd21efeb6ff58b022b72fdbb1fad` |

Each browser test selected Seerr, kept its dedicated namespace, selected the approved empty configuration claim, reviewed and confirmed once, then opened the first-run page from the verified endpoint. Both live ARM64 clusters ran the pinned 3.11.1 chart and v3.5.2 application with native K3s Helm. The operator-managed HTTPS routes require a separate login. No media account was connected.

- **Kubelab** ran the test through the deployed host at Helm revision 163. Reloading the History entry and opening Seerr again also succeeded. The fresh installation remains available.
- **Pi5** ran the candidate Marketplace UI and server against the live cluster under the host service account with an isolated journal during a separate DNS test. The temporary release was removed by owner UID and the test volume cleared after backup. The deployed host at Helm revision 45 subsequently passed all ten plan and review checks with its mounted inputs in the isolated consumer. The managed account sign-in and persistent installation remain unverified.
- All monitored workloads and claims were healthy after rollout. The separate Pi5 DNS fixture namespace had been removed. Revert the linked GitOps change for the previous Kubelab host. Pi5 revision 43 is the preceding verified RC70 baseline. Revision 44 used a temporary test image. Keep journals and claims when recovering a host.

## 1.5 RC69 Longhorn task and volume reviews

18 December 2026 · [Host 4f29c00](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.69) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50151366021) · [Tag verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50152392772) · [Workspace signing](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50151366099) · [Kubelab GitOps](https://github.com/zoom-jaredallen/kubelab/commit/614fd43b2753918e4a132ce44821120d427ffc7a)

Independent release verification matched the workflow report. All eight hosted files matched their SHA-256 digests. The macOS ARM64 developer kit passed a starter test, permission comparison and compatibility check outside the checkout.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `aeaa2b9c3e0bb90d53f4899c00867352e9bc4e78b45eec7fd23189a7aeb25394` |
| amd64 | `a0b880e5a8f19152eb473f4ebd7bc13aa857237f92206b579c2174426f6e2df5` |
| arm64 | `3a68e557a039765d1850eaf856d7014deb3e139840457112187fdbb562154dc5` |
| cluster-desk-1.5.0-rc.69.tgz | `b21b38b3daa9a737df7c29454bc50bd0db5fabc86641e32a70184d791653cf65` |
| cluster-desk-values.yaml | `ba855916a464fd1094bbc2a9c6d5175077c8e0634b82ad960a45d44b77fce495` |
| deskapp-darwin-amd64.tar.gz | `67e7cd21019941f54d86c2d6ce90a41083cdeb93ad647ccb36b2717815017f6c` |
| deskapp-darwin-arm64.tar.gz | `33194a609516d41490b1d29c88208e11c6eb1d166e43b2b820999d623100e44d` |
| deskapp-linux-amd64.tar.gz | `3c32a0d4a54a4334964792d5b05886a133c73f5a47b525701a29bbb1d5be57b2` |
| deskapp-linux-arm64.tar.gz | `1dba7886e79ae15fb40b6a3430dc0c30d6ef6f6d41f2b2990a510d375a516154` |
| offline-amd64.tar.gz | `0a18af8cbea7def8f15eb933f0f0cc483a1ff6e97b5ca5fa8ab78b72ef409b7d` |
| offline-arm64.tar.gz | `90eae1c33442ae414f919d9207163e707cbec156f3cf9b655e1f876f50af0723` |
| Longhorn workspace | `adf07138680d50c809f494aa10aed9fea8df960d0f93b4f0c7d059d04c79e2fd` |

Flux applied Helm revision 158 with chart `1.5.0-rc.69+4f29c00b5c78`. The running image and successful scheduled verification job matched the index above. Marketplace installed [Longhorn 1.5.0-rc.69.23](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.69.23). The other three workspaces stayed bundled. [Live checks and limits](candidate-qualification.md#15-rc69-longhorn-task-and-volume-reviews).

For workspace recovery, restore the bundled workspace in Marketplace before reverting the host. For host recovery, revert GitOps commit `614fd43b` through Flux to restore chart source `ed792273505e203c7cd0f4958bfdf85a2d2c0f15` and the [RC68 image](#15-rc68-shared-marketplace-preview). Preserve the activity claim. Recheck access, image identity, volume health and scheduled verification after recovery.

## 1.5 RC68 Shared Marketplace Preview

17 December 2026 · [Host ed79227](https://github.com/zoom-jaredallen/cluster-desk/commit/ed792273505e203c7cd0f4958bfdf85a2d2c0f15) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50026374174) · [Tag verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50026442373) · [Kubelab GitOps](https://github.com/zoom-jaredallen/kubelab/commit/e5493ba30132cfc1beed1130e6f4bc12b954a696)

The independent verifier matched the workflow report for the native images, chart, evaluation values, developer kits and offline archives. RC68 is a development image. The [signed Preview publisher](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50024697797) operates separately from host publication. [Qualification and limitations](candidate-qualification.md#15-rc68-shared-marketplace-preview).

| Artifact | SHA-256 |
| --- | --- |
| Image index | `83c55d319f578024d7cc8149d3a48d071e3ff0b136e33cc652aa95e830c1e26d` |
| amd64 | `9142e45e7906b6f29c59c0e71fa7db2b874800978f92666a34d77a836fc79baa` |
| arm64 | `c96aefa1ceba9c36e2ca81403660ba111cc85e105c109a666466a64ab383b91e` |
| cluster-desk-1.5.0-rc.68.tgz | `2f3dc5024da832053b63d200ae256027f112dc4740c265dddffd227409ff232f` |
| cluster-desk-values.yaml | `7aa40d6e9d0d7e07b0a3d4c5436f5267b4fc76622f22e7998b5fcd7ffadc93fd` |
| deskapp-darwin-amd64.tar.gz | `2e35f65eb0a49c813108a87fad966590e1b5decd74005d1c6d1b7e8df0c17f21` |
| deskapp-darwin-arm64.tar.gz | `1be4c94c5f0cb8b37c0fc880df7dd3438fe84d1bdec4a410dabb1ab591f37648` |
| deskapp-linux-amd64.tar.gz | `a8662e53d0e07c9bf1fcea8f2745b6286c21975ecd3e4c4215ff43497d59816a` |
| deskapp-linux-arm64.tar.gz | `cae0872bcb7cfef82d07395c83122d7e81488f92e3db366e1304f53ef4486070` |
| offline-amd64.tar.gz | `046a7d3d531c4391f10294726f06fb7a171a928817eb30ce7961155c657c574f` |
| offline-arm64.tar.gz | `ede40c006d8b5e38feb468bbb70b27b25160e2321907b6ddc026c6ab4f2a8183` |

Flux reconciled Kubelab at Helm revision 156. Pi5 completed a Helm upgrade with its existing values and lab overlay at revision 38. Both hosts verified the 11-app catalog and retained their original persistent volume claim identities. Kubelab's authenticated ingress passed ten reviews, including Seerr through Flux, and rejected anonymous access. Pi5 passed nine through the service-account test harness. The former macOS LaunchAgent was unloaded after verification. Its plist is retained off-cluster for recovery. The existing [workspace workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50026373988) also published a separate workspace prerelease.

For rollback, revert the scoped Kubelab chart, image and Marketplace values to the RC67 pair at `740b36c9` through Flux. Pi5's previous Helm revision was 37. Verify current discovery before enabling reviews after rollback. RC67's former Pi5 capability snapshot predates the removal of several APIs. Preserve the host volumes, local grants and installed applications. A registry outage alone does not require host rollback.

## 1.5 RC67 Longhorn operations

17 December 2026 · [Host e06d7eb](https://github.com/zoom-jaredallen/cluster-desk/commit/e06d7eb13735ca595446a20ddd705b999faa0b3e) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50017111779) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50017112291) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.67) · [Kubelab 740b36c9](https://github.com/zoom-jaredallen/kubelab/commit/740b36c9026fda81fbd65f23a5c815512d5d46b3)

Both native Linux builds, both developer kit jobs, 273 Chromium tests and separate certificate and developer tests passed. The independent release verifier matched the workflow report and all eight hosted files. The macOS ARM64 kit passed the custom and Flux starter tests outside the checkout. The [signed workspaces](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/workspace-v1.5.0-rc.67.19) passed publisher verification.

| Artifact | SHA-256 |
| --- | --- |
| Image index | `6a11540a19a46b6886f355b73132120c09303d4b50ebdf1f7fdf4b8ec41c8ddb` |
| Linux ARM64 | `0c5ec0c34b63f430c25c16dbd9bfe841887ab71fe0c6eb84e35ea4e1901014ce` |
| Linux AMD64 | `95f6117f22f60cecf500785971a0dd12ec3b4dd398a980b997fe0aa44ca495a1` |
| cluster-desk-1.5.0-rc.67.tgz | `0d2c3564b673a2a766f9a12a83a19debe0771999db9e35a42a7ee3465671bd5a` |
| cluster-desk-values.yaml | `e30042010aebe5710a41b6a32a1dd33bbc95a752496976f9643e79225c320686` |
| deskapp-darwin-amd64.tar.gz | `331d83e7ce84ea0daa3bddaa7be65ffd0e28c515318d40df909d0721d390d8ba` |
| deskapp-darwin-arm64.tar.gz | `4c7dd9a36253d11e0ec6dc513d0ef6e365b5f8abff6407b2c9b0b70200e122b5` |
| deskapp-linux-amd64.tar.gz | `744574ace60af20474f35ba6d44d9a33ed9ece80db5dac15321ce3b8fcba4f73` |
| deskapp-linux-arm64.tar.gz | `3ad659d7001c96a409f656d2fda13915c0292a828599be2213da8cbe23047739` |
| offline-amd64.tar.gz | `dbef7736bd7244998b41e4d0b44c7ffaac591207301c8337415b78ba79398c72` |
| offline-arm64.tar.gz | `8e2d068eae223cdde3ed28bf6dcc55687f078d365376df06c1a99a35a4972d6a` |

Flux deployed the verified index on ARM64 with the bundled Longhorn workspace. The chart and image converged at Helm revision 154. Revision 153 briefly paired the RC66 chart with the RC67 image while Flux fetched the chart. A startup probe failed once on the intermediate pod. The final pod was ready with zero restarts. The next scheduled verification job succeeded using the RC67 image.

See [RC67 checks and limits](candidate-qualification.md#15-rc67-longhorn-operations). To recover the matched RC66 pair, revert the scoped Kubelab change to the configuration at `8172bb14` (Helm revision 152), including the prior role and manager access. Restore chart source `4f5f957e188b791a16862184ba2a212d3a6aa38d` and image index `sha256:ee1b16e231c5e03451846a10988c9a5c1fd645c646f3cf675650f1d8e9a21cf3`. Verify active tasks and data independently of application rollback.

## 1.5 RC66 Signed Marketplace discovery

17 December 2026 · [Host 4f5f957](https://github.com/zoom-jaredallen/cluster-desk/commit/4f5f957e188b791a16862184ba2a212d3a6aa38d) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49999643469) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/50000263198) · [Kubelab 09e1aedd](https://github.com/zoom-jaredallen/kubelab/commit/09e1aedd5c75e994977b87a4110b8ae1c77c982b)

The tagged RC66 image passed both native jobs, both developer kit jobs and Chromium. The independent verifier matched the workflow’s image index, chart pins, platform manifests and all eight artifact hashes. This is a lab image. The signed display files and project artwork remain in the private lab repositories.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:ee1b16e231c5e03451846a10988c9a5c1fd645c646f3cf675650f1d8e9a21cf3` |
| amd64 | `sha256:182e92822ac5f20a158638e283e21c8d0390a991bf072eb46d6f34c5342a08b8` |
| arm64 | `sha256:7b4fdf4881bfd1d727d0796247a5115627f32bd8583a328375e177df445756c4` |
| cluster-desk-1.5.0-rc.66.tgz | `90b4c0f5e445d32cade340785d4f643ecc4fb5147493cccdc2a61d5e96ee87d0` |
| cluster-desk-values.yaml | `dae7f02ae71b1185e95e0a892420a3fc6c61b43fcc122cd965c26dfa0edad21b` |
| deskapp-darwin-amd64.tar.gz | `2ce1bcb3a47337d3840feb71e9d85639c420ad0a3849452e3fdbc0692e33c6e8` |
| deskapp-darwin-arm64.tar.gz | `a00b5703ebb6ce3b7dbab8509e676f48b959ff58db56b1d47565cf799f7ced19` |
| deskapp-linux-amd64.tar.gz | `c654dce75bd00e267cb2dc5df2fce2bb93a11edce44bf2a44ee3b6b02df89a35` |
| deskapp-linux-arm64.tar.gz | `92bb420048be89fb63b129617a9cac8b51a9065cf65427509ef8a43fa97a6336` |
| offline-amd64.tar.gz | `e96ad50a723d91957bcc0b0a058615d6a15a2e3201b4644101c77e724634a884` |
| offline-arm64.tar.gz | `5a2ec67c8d47f86f781f85a177b4633437546af7cae07cf28ccab431940e6e7d` |

Pi5 upgraded directly from Helm revision 33 to 34. Kubelab reconciled through Flux from revision 149 to 151. Both ran the verified image on ARM64 with zero initial restarts. The Pi5 host PVC identity and Kubelab PVCs, guest identities, scheduled jobs and sampled permissions were preserved. All 19 designated application claims remained bound.

**Standing lab approvals, 17 December 2026.** Pi5 revision 35 and [Kubelab revision 152](https://github.com/zoom-jaredallen/kubelab/commit/8172bb14d637020b9267643b030bd95d42e2c9cd) use the same RC66 image and catalog. Only the approval deadline and corresponding signatures changed for the nine Pi5 and ten Kubelab configurations. All 19 reached review again. Plex stayed blocked on both labs and Seerr stayed blocked on Pi5. The preceding mounts at Pi5 revision 34 and Kubelab revision 151 contain the original time-limited approvals.

See [RC66 checks and limits](candidate-qualification.md#15-rc66-signed-marketplace-discovery). To recover Kubelab, restore the paired chart, image and catalog mount from GitOps revision `c7a06940`. For Pi5 use the retained release revision 33 with its RC65 mounts. Retain the previous immutable ConfigMaps until rollback is no longer needed.

## 1.5 RC65 Guided Marketplace testing

17 December 2026 · [Host 1585fe5](https://github.com/zoom-jaredallen/cluster-desk/commit/1585fe55ebd8c8b459e5116b488b4ece23ac65ef) · [Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49972981782) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49974201428) · [Catalog abb7607](https://github.com/zoom-jaredallen/cluster-desk-apps/commit/abb7607f3d191456d9fd52c245a862f1fa0e7e55) · [Catalog checks](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/49973510706)

RC65 is a tagged test image. No GitHub release or stable application catalog was published. The two labs have no candidate installation grants. See the [qualification limits](candidate-qualification.md#15-rc65-guided-marketplace-testing).

Both native builds, the developer kits and the Chromium suite passed on GitHub. The independent verifier matched the workflow report, chart pins, platform manifests and eight file attestations. The Flux Sources starter passed on Apple silicon and Raspberry Pi 5. The local development run passed Go race, vet, contract, web unit and packaging checks. One of 272 browser cases flagged a light-theme screenshot at 2880 pixels. A repeat timed out, as did the separate certificate panel on this workstation. Rerunning with longer browser timeouts in an isolated copy passed all six Discover comparisons at the original visual thresholds, the certificate check and the developer checks. No production thresholds changed.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:46bdebcda243167f9ac2448ec41e44aab3f66c0db69769a5de96801130a17010` |
| amd64 | `sha256:dcf4d0d1cc842fac05605209a2dc891f51299c02234155e7bef5ee8366651b2f` |
| arm64 | `sha256:66665aa7180a81e4baf402c44fe53080cfc88a571927b1800968595301aceb1b` |
| cluster-desk-1.5.0-rc.65.tgz | `5ee11f8785459893a24600840a9f38f5cdbc35a93ce3bcdc60d22cdbed453ac5` |
| cluster-desk-values.yaml | `365e9beb136c2e431030e08d8f23a66b9d34bf1e99a600ce847750fccf66a084` |
| deskapp-darwin-amd64.tar.gz | `380ad5724e25aa6454d0cbd176bb28bfd0aba448f2dbb9371512ebb34b2e9f41` |
| deskapp-darwin-arm64.tar.gz | `06a3cea828267736d090c4684713e9dd87dd68407f90e50139caa87344131638` |
| deskapp-linux-amd64.tar.gz | `8023d379837175360f67493b90b53879f76105477bdafd04142db791b025aa16` |
| deskapp-linux-arm64.tar.gz | `3db2fd8c40f2fc5d464baa50062631cc1701ab29163c91ac62eef576edc27d3a` |
| offline-amd64.tar.gz | `d55c178fee682416cd5f19dcf78b6cc5875aafea7e64731b58247222260f310d` |
| offline-arm64.tar.gz | `fbb09e773b5124a7d465c9a6d54d12dcfda9f84a5e864f2efb2710f2c0e3c398` |

Flux applied Kubelab commit `b6223a846848493f9b624e8b217da2b57bf4b19f` at Helm revision 148. Revision 147 briefly combined the preceding chart with the new image configuration. Raspberry Pi 5 reached Helm revision 32 with retained values. Both ARM64 deployments matched the verified image index, passed health and readiness checks and had zero restarts. Kubelab kept the same activity claim, VM instance and cert-manager Pod identities, sampled authorization results and job schedules. The scheduled workload also selected the verified image.

Use Kubelab `8f5b114017d1275b63771430cdf7248ecacd0e86` and Helm revision 146 for the paired RC64 source and image. The Pi rollback point is revision 31. Check retained state before rollback. No rollback was executed.

Kubelab rejected an anonymous request and served the authenticated session and controller directory. The application endpoint returned an empty list as intended, including a filtered Jellyfin query, and rejected a zero page size. The Pi served the login page and denied anonymous catalog requests. No signed-in Pi browser test was performed. Fifteen shell and Marketplace assets matched by SHA-256 across the clean build and both targets.

## 1.5 RC64 Host nodes, Rollouts and Resource history

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49705918089) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49705951271) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.64)

Verified `28cad46cfdd8ec5765644a55f7ffa165c11bb223` on ARM64 and AMD64. The development suite passed, including Go race tests, 31 web unit tests, 266 Chromium browser tests and the certificate platform test. All 11 focused cases passed in each of WebKit and Firefox after the security group test checked the ICMP option’s native disabled state. Independent verification covered the workflow report and eight release files. Developer kit checks passed on Apple silicon and a Raspberry Pi 5.

Hosts show measured usage alongside totals. Tests distinguish zero from missing readings and preserve ratios above 100% when system usage exceeds allocatable resources. Rollouts show readiness against the desired replica count and link reported problem pods to diagnostics. Resource history compares multiple readings at one selected time while preserving gaps.

At 390 × 844 CSS pixels, the first node plot moved from 553 to 362 pixels below the viewport top. The first cluster plot moved from 480 to 363 pixels. These measurements compare RC63 with the RC64 preview.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:43235e1250abf967d7dd28d8344906daf77c7f1d59129aad8c9aa5a3c11dbdc3` |
| amd64 | `sha256:bed4582f7f2f0101eb8bc09113a597a091d291a9def88d325c929d609df89f98` |
| arm64 | `sha256:a5175e57775364472b11bdd7b1ce6712391f3899e1ed07d7dab88f67af408ba7` |
| cluster-desk-1.5.0-rc.64.tgz | `49aeedaeba00d6427bec6e66f0706ebd73fcca337710a9ce2e486ca7ec708297` |
| cluster-desk-values.yaml | `3869e3b01ac14d7d5f2c82424420b5d5a04a6c6cf27e821f94113846b2beef1c` |
| deskapp-darwin-amd64.tar.gz | `76a4f6f5f25be854481a6f4a9ddb0c0e7957dcc7d1933671011d97234878d6cf` |
| deskapp-darwin-arm64.tar.gz | `1b5c6323d1491bcdd6d36a874b5e7e89e89339acb26e90bf2c7fcf3c755c248b` |
| deskapp-linux-amd64.tar.gz | `1fd443e93daa658666b0e7c2abb1d80cc86c97518e118f3159744b9c49c07374` |
| deskapp-linux-arm64.tar.gz | `7b12535944f295c2c46df36e23c92a99e4fa0670268b2aad62b6a0a93d1a6410` |
| offline-amd64.tar.gz | `afc0f850154ce6f8f8764868942e8ad4da7f75ad64982e1d809397d9d4706190` |
| offline-arm64.tar.gz | `568b8aff1940441ea0b3bc02beca56ead8d0053968dc6a9c71c53548442b98ac` |

Flux reconciled Kubelab commit `8f5b114017d1275b63771430cdf7248ecacd0e86` at Helm revision 146. Revision 145 briefly paired the RC63 chart with the RC64 image while Flux fetched the new chart. Use revision 144 for a matched RC63 pair. The Raspberry Pi 5 reached revision 31. Both deployments used the verified image with zero restarts. Kubelab retained the activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only checks covered host and rollout inventories and details plus node and cluster history at 12 widths from 320 to 5,120 CSS pixels in both themes. The preview also passed at 2× density. Keyboard focus and an emulated touch hold showed the history refresh tooltip. Keyboard navigation moved between samples. The six JavaScript and CSS files for the app shell, Rollouts and Resource history matched across both labs. Rollback, failure and sparse history scenarios used fixtures. Checks on the Pi covered the deployment, storage, health, authentication boundary and static assets. The signed-in browser checks used Kubelab.

For rollback, restore the paired RC63 source and image pins from Kubelab `296cc499b26f59280bf7a3eaf37e2b3a5b9bbe3b` (Helm revision 144) and the Pi chart and values at revision 30. Verify volume identity and readiness after reconciliation.

## 1.5 RC63 DNS, Ingress and Service details

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49657909098) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49658040938) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.63)

Verified `0c793490a9e33756db5963420c2cc05f830281fd` on ARM64 and AMD64. A Go proxy stream error interrupted the first AMD64 tag build. The retry used the same tag and source. The development suite passed, including Go race tests, 31 web unit tests, 265 Chromium browser tests and the certificate platform test. All 11 focused cases passed in each of WebKit and Firefox after the TLS test checked the individual option’s native disabled state. Independent verification covered the workflow report and eight release files. Developer kit checks passed on Apple silicon and a Raspberry Pi 5.

DNS pairs the requested values with a resolver check and keeps provider publication separate. Ingress rules link hosts and paths to their Services, with a separate section for configured TLS bindings. Service details put addresses and ports together. Tab navigation supports the arrow keys, Home and End. Tests cover unknown endpoint readiness and clipboard denial.

On the same resources at 390 × 844 CSS pixels, the resolver action moved from 977 to 522 pixels below the viewport top, the Ingress backend link from 362 to 300 and the address copy target grew from 28 to 44 pixels high. These measurements compare RC62 with the RC63 preview.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:e1532591c5ce4b88d29d86a98f1c5527663c3fed9b4a1fe9c34bc463a2b014b3` |
| amd64 | `sha256:ece51ae2dbbcb36c99196ca202a8e90af37160a35c5804be702012235db03cbb` |
| arm64 | `sha256:80caf4207c4ad63f202357c4a3afa2c6bd1083bba402db6b15fc678ae32c7a69` |
| cluster-desk-1.5.0-rc.63.tgz | `2aef1c9d4144ad603ec664f3c2342e13a2c9aaffb7e83f927b7af810ba146a71` |
| cluster-desk-values.yaml | `8fbb7b581958541f19db2472ebeb55b87906bb46850bae2209aec848fb7cc44e` |
| deskapp-darwin-amd64.tar.gz | `a790a811ba805972b2ba0510d954cf31067bb3a42935ec3266fc3d797f4748e0` |
| deskapp-darwin-arm64.tar.gz | `e8c24506cfb300bc7d2ccdf7c63206d0637174c3a807487cc810e992c4e4bf16` |
| deskapp-linux-amd64.tar.gz | `cdb2ad3211d350d0cd29aa48490caf997473f5c3d78f9f7f5d9888d1344802be` |
| deskapp-linux-arm64.tar.gz | `7b9f86a8a96b33c0cd67a47b581ec718122bab33a356dc3e9e233b426284c1f8` |
| offline-amd64.tar.gz | `6ca0e12dc237d2ea2571313b76bc95b68f6bbb74e57c9fe8d43f2fe1f4951651` |
| offline-arm64.tar.gz | `59fa922b6c7d0f4a7c8fdbe08ae4a9d02983512bb76e6fdad7ae462e6bee1b03` |

Flux reconciled Kubelab commit `296cc499b26f59280bf7a3eaf37e2b3a5b9bbe3b` at Helm revision 144. Revision 143 briefly paired the new image with the RC62 chart during source reconciliation. Revision 144 matched both RC63 pins. The Raspberry Pi 5 reached revision 30. Both deployments used the verified image with zero restarts. Kubelab retained the activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only checks covered DNS, Ingresses with and without TLS, a ClusterIP Service and an external LoadBalancer across 12 widths from 320 to 5,120 CSS pixels in both themes. The preview also passed at 2× density. Keyboard focus and emulated touch holds exposed the resolver and copy tooltips without activation. Changes and resolver checks used fixtures. No live DNS publication, Service withdrawal or authenticated Pi UI session was exercised.

For rollback, restore the paired RC62 source and image pins from Kubelab `a1868a132d226967127ec015d95fb7a0ba9058f7` (Helm revision 142) and the Pi chart and values at revision 29. Verify volume identity and readiness after reconciliation.

## 1.5 RC62 Workloads, storage and certificate details

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49646837120) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49646957695) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.62)

Verified `543cd44cc80817ab36fd751af5c30dd972106926` on ARM64 and AMD64. The development suite passed, including the Go race tests, 31 web unit tests, 265 Chromium browser tests and the certificate platform test. Eleven focused browser cases passed on each of WebKit and Firefox. Independent provenance checks matched the workflow report and all eight prerelease assets. Developer kit checks passed on Apple silicon and the Raspberry Pi 5.

Pod logs now sit alongside diagnostics. Complete storage reads with at most one consumer or attachment show the result directly. The new partial-read test verifies the incomplete result warning, an attachment being removed and suppression of claim deletion. Certificates distinguish issuance from delivery and keep the inspection command beside the evidence.

At 390 × 844, the top of View logs moved from 1,251 to 575 CSS pixels and Inspect public certificate moved from 849 to 566. On the same claim, the main content height fell from 1,657 to 1,136 pixels. Consumer details still require scrolling at this size. These measurements compare RC61 and the RC62 preview against the same Kubelab resources.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:0d9283e361b7ebdec8df6b6649bc6bdb40013300fb85f5e1f7a4f7b6db5d2112` |
| amd64 | `sha256:1a645f70bf57530c13614b4b46f62265c33e508a8c6704bd708b2824bea28a89` |
| arm64 | `sha256:a2f5355a83c9ed87c6ca1825af34617f05206750709fcc9dad5dd48543c3ff2e` |
| cluster-desk-1.5.0-rc.62.tgz | `a98711f82581c181e9f252bb9dc1a5998f2af33e2f355af4b03a7f815c82663a` |
| cluster-desk-values.yaml | `467e6f171903b340d8c367b5e9cddeae3e2d230f82106e1cda2fd98a442b84da` |
| deskapp-darwin-amd64.tar.gz | `e896bc1b97f5e13fdf9133c06be9eab88d41fdda3b72f6c4b19ef0f5a8534112` |
| deskapp-darwin-arm64.tar.gz | `55fe2088b965896c0aaab69ca36293b2f38d5b770718322d6d8aae08fc9a4c3e` |
| deskapp-linux-amd64.tar.gz | `4538eed38dfbab672af59433f26bc31cc0904a870237687be25d09609d4cd6e7` |
| deskapp-linux-arm64.tar.gz | `94c8e042bb09bd7a6674c0683b9a993840b35de8dc614a959f53e2888772c15b` |
| offline-amd64.tar.gz | `a18271dfdd51dad6007d425ebabceb2442ae24c0afc64e20281b90bf58bb70db` |
| offline-arm64.tar.gz | `2830a7b09191958c4bd4191c12a27f6c12d291070f2d59db7175b78870337b8c` |

Flux reconciled Kubelab commit `a1868a132d226967127ec015d95fb7a0ba9058f7` at Helm revision 142. Revision 141 briefly used the RC61 chart with the RC62 image while Flux reconciled the chart source. Revision 142 matched both RC62 pins. The Raspberry Pi 5 reached revision 29. Both deployments used the verified image with zero restarts. Kubelab retained the activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only checks covered the three detail routes in both themes from 320 through 5,120 CSS pixels. Additional checks covered a Deployment, PersistentVolume and StorageClass. The preview also passed at 2× density and touch holds exposed six tooltips without activation. The live smoke run included Workloads and Rollouts paging and the VM overview. Mutations, log streaming and certificate inspection used fixtures. No live terminal session, certificate renewal or authenticated Pi browser session was exercised.

Revision 140 was the last complete RC61 pair on Kubelab. For rollback, restore the paired RC61 Git and image pins from Kubelab `7426bcabeef54d42a3e758c270c21b4e99946c1b` and the Pi chart and values at revision 28. Verify retained volumes and readiness after reconciliation.

## 1.5 RC61 Keyboard tooltips and mobile inventories

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49520728828) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49520775430) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.61)

Verified `ffb3109ae6f20f739e7b449aa1aee399d8e99994` on ARM64 and AMD64. The Go suite, 31 frontend unit tests, 264 browser tests and the separate certificate platform test passed. Independent verification matched the CI report and all eight hosted asset hashes. Standalone developer kits passed on Apple silicon and the Pi 5.

The labs went directly from RC58 to RC61. Five narrow WebKit checks found 2–6 px of excess scroll width in RC59. The hidden native theme picker was extending the page beyond the icon. The theme picker now keeps its native menu within the icon target. RC60 still dismissed keyboard hints when Tab scrolled an action into view. RC61 repositions the hint while its focused control stays visible. All 15 focused tests passed on each of WebKit and Firefox. Rollout refresh now exposes its sample time through the tooltip and a live region.

On a 320 × 640 phone, inline filters pushed the claims pager 167 px below the top of Recent tasks and the snapshot pager 80 px below it. Moving filters and ordering into a drawer kept both pagers visible. The certificate filter grew from 22 to 44 px wide. The new browser regression checks paging and filter retention when crossing the phone breakpoint. Fixed page sizes and wrapped rows can still scroll inside results.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:60251ff48a6bf9451a7b4059c99e6356b4717c4c1101ccd2c009b7cda3b4ea2a` |
| amd64 | `sha256:e2174fbf1de67590f90ac827aadcfc68859ee6d14855f29312672960fc854b5d` |
| arm64 | `sha256:317df2f5267e0c24085f35fa75b1c11b48608609280f3aeb63ddd2f76298854b` |
| cluster-desk-1.5.0-rc.61.tgz | `e5045c1ea9d95ec883afc22e602f0af80292d54dc208676d1c46edc27299097c` |
| cluster-desk-values.yaml | `f0309af1f3c9c11e628d8c6ebfba0372d7bae0fa8cdd3f97a5f1d582c49dba96` |
| deskapp-darwin-amd64.tar.gz | `28ca94bd87ca4b1618391efac7936cc363fd4d78cdc589c64e0e53b5891d5186` |
| deskapp-darwin-arm64.tar.gz | `d59989e76fc817505b3bd9245befe22498d8f31cc024adc0684f03d99cd8bf42` |
| deskapp-linux-amd64.tar.gz | `4a1c31772ec8a07858a02947507f583b90c55fd90b54a31976b1cd50bcc6c44c` |
| deskapp-linux-arm64.tar.gz | `7c7d4c759a3e3b71838b219ec3eaae5084db1984dcfabf3c83a635700cf4a671` |
| offline-amd64.tar.gz | `d4968114b87c4ce8b433d62f528e86dcdffb155cc56b3c9a488d835eb1aed11e` |
| offline-arm64.tar.gz | `fd98f50806f7397c9770a6a7749c8bfd52b87399869d83f3fa39fcbd13e244a8` |

Kubelab reconciled GitOps commit `7426bcabee` through Flux at Helm revision 140. The Pi 5 upgraded to revision 28. Both labs ran the verified image with zero restarts. Kubelab retained its activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only operator checks covered Apps, Marketplace, Workloads, Rollouts, DNS, Disks, Volumes and claims, Volume snapshots, Certificates, Virtual machines and Dashboard. All 38 layout checks passed. The VM overview rendered from 320 to 5120 px. Next and Previous worked on Workloads and Rollouts. At 320 × 640 the claims, snapshots and certificate pagers each cleared Recent tasks by 21 px.

Keyboard focus and Escape worked for 96 toolbar controls across desktop and phone layouts. Tabbing to Open Certificates in Marketplace scrolled the action into view and kept its tooltip visible. The launcher was empty, so app launches used fixtures. Live VM mutations were excluded. Pi checks covered health, readiness, setup and anonymous access. No signed-in Pi browser session was tested.

For rollback restore the paired RC58 pins from Kubelab `c622276bd5` and the Pi chart and values at revision 27. No additional grants or storage migrations are required.

## 1.5 RC58 Contextual VM controls and icon toolbars

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49516082620) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49516227543) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.58)

Verified `f1ca4d9ae6fcf9b77d5d950cd390a7769ad3f0ff` on ARM64 and AMD64. The Go suite, 31 frontend unit tests, 263 browser tests and the separate certificate platform test passed. Independent verification matched the CI report and all eight hosted asset hashes. Standalone developer kits passed on Apple silicon and the Pi 5.

The guest toolbar now follows the observed VM state. Browser fixtures covered keyboard and touch tooltips, permission boundaries, uploads and confirmation flows. The first pass exposed a focus change that interrupted mobile uploads. The shared tooltip no longer shifts buttons on focus. Short phones still required page scrolling for some storage inventories.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:f5dc921bba81702266e6044a74e66e6e8a719c62793d1abb236f83ce32d553d8` |
| amd64 | `sha256:236c90fe4fee15ea8f1c90eca8c7cbff4a4d328ce875fab4b8d3bb0f12c36f0f` |
| arm64 | `sha256:7a8b25bdcf6844ae1c91741a687696e96b3f72d300b9613fc090bd4ab43ba7e6` |
| cluster-desk-1.5.0-rc.58.tgz | `4dff0f305aeec43abcf34c4ba7fa0b8b9cde29427a9bdc385ae4d21ee9f2e2f2` |
| cluster-desk-values.yaml | `98faae484b168121d739b92a191d8d7d823dd00f5c07aa8c123f24fb2244c543` |
| deskapp-darwin-amd64.tar.gz | `3c8db7707175c580381c1d25397842aa285f324ae1eefad2bdf2777bfc9e5e59` |
| deskapp-darwin-arm64.tar.gz | `f6bd43471bfb6257843ceb635caf65fdf194a169e1f4992e6cc484df1ea3e0b4` |
| deskapp-linux-amd64.tar.gz | `5f694d755e7a9d4057645ffb19d3ec70f208fa7740514e44fbb920d0997b804b` |
| deskapp-linux-arm64.tar.gz | `6111a51098e7be36b9b741b3542a366ec7db2a1ba700e78f01794333655a23d7` |
| offline-amd64.tar.gz | `46bbd7ae42d54c62ef405fcc589d0b5768f6d773e2c60be7914eb7eac5afc2af` |
| offline-arm64.tar.gz | `92036d29ee4035a30d891c7188151d45f6bf748ef63a93608388caa70ee9b971` |

Kubelab reconciled GitOps commit `c622276bd5` through Flux at Helm revision 138. The Pi 5 upgraded to revision 27. Both labs ran the verified image with zero restarts. Kubelab retained its activity volume, VM instance identities, cert-manager pods, sampled access decisions and verification schedule.

Read-only operator checks covered Apps, Marketplace, Workloads, Rollouts, DNS, Disks, Volumes and claims, Volume snapshots, Certificates, Virtual machines and Dashboard. The VM overview rendered from 320 to 5120 px. Next and Previous worked on Workloads and Rollouts. Live VM mutations were excluded. Pi checks covered health, readiness, setup and anonymous access. No signed-in Pi browser session was tested.

For rollback restore the paired RC57 pins from Kubelab `729ea06db2` and the Pi chart and values at revision 26. No additional grants or storage migrations are required.

## 1.5 RC57 Inventory and navigation

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49504353785) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49504357987) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.57)

Verified `0897bcaae8d4c7496cbd6781110e1e216780ebf9` on ARM64 and AMD64. RC56 cleared the page number in the address after a namespace change but kept showing the previous page. RC57 resets the results and preserves filters. Both labs upgraded directly from RC55.

The Go suite, 31 web unit tests, 259 browser tests and the separate certificate platform browser test passed. With 152 sample rollouts at 1440 × 800, the pager moved from y=2200 to y=671. At 390 × 844 it moved from y=9738 to y=625. At 320 × 640 one card fits. Fixed row counts, grouping and wrapped rows can require scrolling inside the table.

Independent release verification matched CI. All eight hosted asset hashes matched the manifest. The standalone developer kits passed on Apple silicon and the Pi 5.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:93ca1d4a09afdddbfe5f90bd398837ab608f129bc4833dc553c6a31601e35416` |
| amd64 | `sha256:20ad8aac7434c1d4ad8ec131abdab9f4a2986dc247bcca95691019c3e033b78a` |
| arm64 | `sha256:d87e80a690e2ccbc46bac5aaf92be92392d92e79ebeef580fa9f9a640a25ce7e` |
| cluster-desk-1.5.0-rc.57.tgz | `dbb845d5520ac0b9854658079be35c4efae6e32332c915ca51c73b755b518266` |
| cluster-desk-values.yaml | `565ff6b8205441e7488da7e4d1b17bbe1b5ac873d86c6c363c87e056a55ab33a` |
| deskapp-darwin-amd64.tar.gz | `330e4146acdd4864e5655c61985edc0c39edfff840810635eae68cbcf56bc7e5` |
| deskapp-darwin-arm64.tar.gz | `dd7f817aea8743cd814835cd39a716efcbb05693c81856a74372669fb724800e` |
| deskapp-linux-amd64.tar.gz | `5303f594fb43ad4e832d83dded83698bce106995e8b6b6174d5629c4a1d67ffc` |
| deskapp-linux-arm64.tar.gz | `efec6c1ad2df84fe55c440310c6b4cf4e4d2656dbbecce0d2207ae579894092c` |
| offline-amd64.tar.gz | `0a88bbf7884c0533919031324c06407e44632c6b3da807eaf0230b753f5983f0` |
| offline-arm64.tar.gz | `d662786a18f51a915687b8272fa30910a0a96c5328ec78c9afb46660d1855c44` |

Kubelab reconciled GitOps commit `729ea06db2` through Flux at Helm revision 136. The Pi 5 upgraded in place to Helm revision 26. Both deployments used the verified image and reported zero restarts. The Kubelab activity volume, sampled access checks, VM instance identities, cert-manager pods and scheduled verification settings matched the pre-upgrade snapshot.

Kubelab returned 401 for anonymous launcher access. The operator opened Apps, Marketplace, Rollouts, Workloads, DNS, Virtual machines and Dashboard. On the live Rollouts and Workloads pages, Next and Previous worked at 1440 × 800. Both pagers fit above Recent tasks without page scrolling at 320 × 640, 390 × 844, 1440 × 800 and 5120 × 2880. Pi checks covered health, readiness, setup and anonymous access. No authenticated Pi browser session was tested.

To recover, restore both RC55 pins from Kubelab `45626e97` and the Pi chart and values at revision 25. There are no new grants or storage migrations.

## 1.5 RC55 Apps and Marketplace

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49499111471) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49499115932) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.55)

Verified commit `850ba5e94ee549b0b72358b3b904c95ab74ff6f8` on ARM64 and AMD64. The independent provenance report matched CI and all eight hosted assets matched the verified hashes. The standalone kits passed on Apple silicon with OpenSSL 3 and on the Pi 5. The Mac preview recovered from invalid sample data and stayed offline at desktop and phone widths.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:0da7cab4a389000d358b5b92a6d9e9d2c976a43d92d7e4351a3fe4e4ebe10ef1` |
| amd64 | `sha256:0bd58058194c21d295aac5e9fa9e8b6c4a64ffcd65ee467aec0979c0f281c048` |
| arm64 | `sha256:0a04a86687d7e0d2f31d77a8fa21c3194e7b4dbca3ff2e604f38027596fbdd94` |
| cluster-desk-1.5.0-rc.55.tgz | `71e4c62ff672a85202c95bc1c1fbc4d0f2792f4859d6213a457eb1f423145854` |
| cluster-desk-values.yaml | `22d277074c7485fdff779a8834dffa902ebd88b5725dca8d0926396d3c069210` |
| deskapp-darwin-amd64.tar.gz | `4c70a9a663d0f85bd7aa67969659877696a346c6fdd036c9d8da7e9d3f9200ee` |
| deskapp-darwin-arm64.tar.gz | `924e45f55be7ff66bf4e18f9cc0bb787b0b08e85e56e38a675995254a619b856` |
| deskapp-linux-amd64.tar.gz | `f40d4dc08aeb74b682d6163c7790d6dfb3191531d7db87caac9dcbca4142ad74` |
| deskapp-linux-arm64.tar.gz | `f807cf536afe416101ec04a95704ab45d17db32241e2062d264aa489d6559e5c` |
| offline-amd64.tar.gz | `32d2f7612bc70db4342262aa902d8807c61d042311f3d9e3c7d047e3a2694d13` |
| offline-arm64.tar.gz | `21148ee9255d5d2f3d626388cc2d3de9f8fd4c231e621d075c83096e791f8faf` |

Kubelab GitOps commit `45626e97` reconciled through Flux at Helm revision 134. The Pi 5 upgraded in place to Helm revision 25. Both pods reported the verified image and zero restarts. The retained volumes, sampled Kubelab permissions, VM instances, certificate controller pods and scheduled verification configuration matched the pre-upgrade checks.

Kubelab rejected unauthenticated launcher access. The operator opened Apps, Marketplace, Rollouts, Workloads, DNS, Virtual machines and Dashboard. The launcher returned an empty inventory. Opening supported web links and handling duplicate app names were exercised with browser fixtures. Pi checks covered health, readiness, setup state and unauthenticated access. No signed-in Pi browser check was performed.

For rollback restore the paired RC54 pins from Kubelab `d3251072` and the previous Pi chart and values at revision 24. The shared table, scope and task tray refinements are outside this release.

## 1.5 RC54 Discover, verify and roll back signed Marketplace updates

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49472084674) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49473156985) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.54)

Verified commit `1f0d32f3ec8e2443c71a133a12d437b8032f3420`. Both native images and developer kits passed. All eight hosted release hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:4a6e95aaefaf8754d6f84228a7dc9a4db05aeb5d6cc045b58c8e0aa053d02e62` |
| amd64 | `sha256:d9981d074013598aad91fe119c24175cf260d138259fae9d94dad999a89d6b54` |
| arm64 | `sha256:32bd56414fd9718455f1763e9429385b73f7b089eef48c02c7687e19a7b97d33` |
| cluster-desk-1.5.0-rc.54.tgz | `dc1685d45064c36221d94c503f413336f762d8ee35fad2defbef8914f65f006d` |
| cluster-desk-values.yaml | `a3bf07375cd84da17a2e12fe41997eadb5bce946d8286fd31b0841e9ad8110a2` |
| deskapp-darwin-amd64.tar.gz | `22efc0da04acf4b9622b1abb4cb33a5d5014beeb21c47616ba31ccb30fd97e09` |
| deskapp-darwin-arm64.tar.gz | `49d137856e45c6bc7ce71f364ed694b05fa6e6e49c82080138fabee7d9d4f71c` |
| deskapp-linux-amd64.tar.gz | `bae19b98b1dda4fdc180cde075469717ba027bf7269ebc9b0325c8d3711c09e1` |
| deskapp-linux-arm64.tar.gz | `4c70cc87ad534d284e4a252d2b574c345964a069fcaca9da95e99d6c9e579431` |
| offline-amd64.tar.gz | `0659318e591a4dc74aead33a93270f8819aa97f9d88ad86bb705c8c7cc6d8abd` |
| offline-arm64.tar.gz | `747c18c1ff218f0a0082e03623ba5ad7432bb2377d56e51213168c6cb252e571` |

## 1.5 RC53 Automate signed Marketplace workspace releases

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49447146505) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49448271076) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.53)

Verified commit `7e753238a12bdaa6c983ed5f791151f1314f44f6`. Both native images and developer kits passed. All eight hosted release hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:bd577a3eda49bc927c8ce32e91224d1fcd5d55c06ad12d0effb2ee03646d26e6` |
| amd64 | `sha256:afb979bfb21ed820b246e1323ceee7472bd63597c5864792b6be0c1738b2e99e` |
| arm64 | `sha256:73279e6e66ff6ce9e7349d420298a3c2278ae30e0a70e881ad126be69c7873b9` |
| cluster-desk-1.5.0-rc.53.tgz | `581556f9f7d843eb82656e21f1491fb7e81edb5d0b7cd81159428bef585641a8` |
| cluster-desk-values.yaml | `31d2fe95d6e06d481a002a30f73525f87c43f0ac53c04ae4a4bae0e0d7bdf86e` |
| deskapp-darwin-amd64.tar.gz | `0cbac35ddaafe5ebf9f21d2537d0550512af9e90e3eb418960ddb732ae228eb0` |
| deskapp-darwin-arm64.tar.gz | `4170c0ccb3b9a35b0c93fa88fa21b811db2db547d11076c8bc22989a96631274` |
| deskapp-linux-amd64.tar.gz | `6764e12786b79f0b232626f0f5bb1810be947311d7e47f4533441d53b7337906` |
| deskapp-linux-arm64.tar.gz | `bfc56db14f4cd150ba10948f3dc87eb94a515feb7beee280975eae48e21af74e` |
| offline-amd64.tar.gz | `72287293ed71d262eb78d08b197f955a2e171a044ddae4fdf67d4caf350c555b` |
| offline-arm64.tar.gz | `a12603da9fbadb32149ee94dc824536bb91718ca33cef21757e6f3a8ad4eacc7` |

## 1.5 RC52 Manage signed workspace updates independently

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49439821888) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49440906319) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.52)

Verified commit `d4bed55303eb49f919eacd9181253ba31d26ce7a`. Both native images and developer kits passed. All eight hosted release hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:d574c0a099b3ea6bf8eb9996dc5135d904d916da15d9090b7f143617fb68ccea` |
| amd64 | `sha256:3e72e7db1b78b39364a557ded9e525337f71c5d201e0c8af95d364d59771520a` |
| arm64 | `sha256:2c58b81878757e87490bec4bc4ed310f8959b44348cde2880d441c0682d9b992` |
| cluster-desk-1.5.0-rc.52.tgz | `4b32eeb72f26de425cc256c452b9a313b3910e564203c7c53abe1cdf31a5831b` |
| cluster-desk-values.yaml | `ae7255d645be451a7ad9fd33564371ec0b3378926a932d6133bf7c65cb510045` |
| deskapp-darwin-amd64.tar.gz | `1794e518298ebff9bd0ac9a0da608e9c7d82591032108cdd206c921d21ea7ac7` |
| deskapp-darwin-arm64.tar.gz | `a970ee2f8e071a5dff3b8da0755bc15f7e99dc4b3316a3d9aa92b596cba2950f` |
| deskapp-linux-amd64.tar.gz | `e21f9ab5db1e72a40aaa91625bad3b995104fd2319816696c67db0632679e3cf` |
| deskapp-linux-arm64.tar.gz | `340e3833ede53999c9399bc17e76bdc6e51bd8f9c81d2c3542417d3b71948880` |
| offline-amd64.tar.gz | `cd6893506eacbb2854b00cb119abad4f76a27cd382ce53d67bf86c432b5c11ec` |
| offline-arm64.tar.gz | `fd9a6ebf50ce4c4f61a910bedc021661a3f0f26798e0bf7cf31da4624888b2a4` |

## 1.5 RC51 Reduce initial downloads and idle VM task polling

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49420201516) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49421417850) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.51)

Verified commit `0fe94710507e1bbedbd8f07ce25423c83322f8ff`. Both native images and developer kits passed. All eight hosted release hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:e1168a5af182e12953a75afe6b9a6c83ef8eb35f5eb6151d1de878d32ba4dbbb` |
| amd64 | `sha256:b46731d2a9af4d1d4570e32eb3b33216b4e5ae0118c67fd15463eb0fd9bbc84f` |
| arm64 | `sha256:593ead988434ed83024d29699895177a657c375136bbd087058483e65334984f` |
| cluster-desk-1.5.0-rc.51.tgz | `4b06179b30f7f48a85338fca8128bfb1edaabdbb32d1cf1af8ab616fffb23852` |
| cluster-desk-values.yaml | `0de8712c55d63e6e046d15d4a03ca6f5ecf4ccb62b5a23e54fed96bfdbff6045` |
| deskapp-darwin-amd64.tar.gz | `04bf5b4b88c7c84b865a89c2fd594f21c6791f0a18bfc4b7c139a205fdca0add` |
| deskapp-darwin-arm64.tar.gz | `dacb51a38a8f1826b57cc4ca76f5c9a496a59924458ae742018a8bcd8e3d704d` |
| deskapp-linux-amd64.tar.gz | `2e7b276079c92340d65a0063386f466ca977d714f95a5f95572f9e0597f8e575` |
| deskapp-linux-arm64.tar.gz | `fb3bfca55038f9951316ceee7b67787436e0d80430d1ed1dfdc664b8217644d9` |
| offline-amd64.tar.gz | `a2c11de47478aec88aa34b510ac46644bb4ed9ab0b887f3ecccdda4507a20028` |
| offline-arm64.tar.gz | `7ac9e815ec6536230603d14927796ea027ebd125082aa40a13f5130f2c13cebd` |

## 1.5 RC50 Package KubeVirt and CDI workspaces and review mixed-architecture placement

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49414163889) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49415382045) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.50)

Verified commit `18ace89b002b50affa48804b7607b8c06caf4632`. Both native images and developer kits passed. All eight hosted release hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:a7da9869463369014dc7c08acde28259e2eb83d2d08304d11383c52831dc4b37` |
| amd64 | `sha256:b4dda2281575e75e600dc31058d59f03d7108c89b03775a00b6fd54cd2dabac5` |
| arm64 | `sha256:fd9c699308ce9cf607ff7332c8606f8df4facdda3e5830c977fe259b6594cb3f` |
| cluster-desk-1.5.0-rc.50.tgz | `622ddcbb5d9decefb42df23c18c18375f33f96b9619a7a8050de20083c542c7c` |
| cluster-desk-values.yaml | `a43df362a5c27dd372672d54406ce2c28939779b94c1bc644b8a87a28d0c9579` |
| deskapp-darwin-amd64.tar.gz | `993c88a2b40c43ba58bc5b1a462d5f144b2e7dfab3590d698cde8a571510aa4f` |
| deskapp-darwin-arm64.tar.gz | `8fdc9d07ee9194cb5668b970a8e652d9232e4ab25ebfacf5057f71c0625ce69b` |
| deskapp-linux-amd64.tar.gz | `ef25cd74d69724573ae6eed4ef3b7dfa2c96a85f4459864e7fc18233160f9b7b` |
| deskapp-linux-arm64.tar.gz | `c1231faa775e284ad2ac85852805597bc9ab12ee98e066ac15e90a55ea0a67a4` |
| offline-amd64.tar.gz | `454b638c354177fc129a350a0fbf4525c6da392a859df79d2a7351a410f263c3` |
| offline-arm64.tar.gz | `1164ef5d6d809c9fd511522608a36efaccf7d2c8a7b9683250ea6f011b81f12f` |

## 1.5 RC49 Review Longhorn storage lifecycle and deliver its workspace independently

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49407508375) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49408711601) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.49)

Verified commit `7ca93631ed3e0e0b544c4eef486d71a1f4a4587f`. Both native images and developer kits passed. All eight hosted release hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:cbe381f1fcb90ebe8d972870c3ffd13a292f6b6dc748bebcbcbb2ae664bf417e` |
| amd64 | `sha256:2634dfc04c92a10b0c00031dec7a268786c109b10993e6e96d287b5de5e82948` |
| arm64 | `sha256:df14b102c26307780160f5531be97bb7a457d2111d0121120ad62367f4d9be31` |
| cluster-desk-1.5.0-rc.49.tgz | `88e42f9cda4f503fa9cfaf9d3b8db1459760ef95e881b601ef6265f387839941` |
| cluster-desk-values.yaml | `b6acf220862d3d3f78f3e95f3654bf3f1ad9d11409bdc78ae0d939b8df65be94` |
| deskapp-darwin-amd64.tar.gz | `62bfed0ffb6468d0759142bbed4b646b7cc2b42b51a708f578f1e4eb296b966f` |
| deskapp-darwin-arm64.tar.gz | `507034ddbb4a88fab3a5874cdc24a176e422717b24edf0c1cc5cf15ce4c0df0c` |
| deskapp-linux-amd64.tar.gz | `0bfc38330dce0cdf92d7e50f5569e91f481650aa5886487e0c11f64fcaa7dff8` |
| deskapp-linux-arm64.tar.gz | `cb22ebeac1aafa547db26aeba9acdbd4803ac0d5da5869ce091f71afa3d4c8b8` |
| offline-amd64.tar.gz | `6151cc20562b7c493bc135367b7cff50f4098b1cf679750b69fd718f99e3483d` |
| offline-arm64.tar.gz | `aae2b7f6285c1c73b2a39da7187e191c58343172259ed117b05fb31d2a41b7f4` |

## 1.5 RC48 Package cert-manager administration separately from the shell

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49400628516) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49401743656) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.48)

Verified commit `505ac136f0cd3365f11500e92cdf879c9edb641d`. Both native images and developer kits passed. All eight hosted release hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:1647ad8657115de09a23f2f5228c501b785a7b9036e8bf939e4b7c8a9f92fa55` |
| amd64 | `sha256:3380f3e3316786e35225d4337222af8f3b7c29a7e0ae232cd5c44e550ca94aa4` |
| arm64 | `sha256:1d6f9bfab79d2e4ec83f235c53d4110dd7f77a419e6bd90f3405dadd001e14f1` |
| cluster-desk-1.5.0-rc.48.tgz | `9d7a26867f1957a4b876323446309976746ff13b0df5ae80a13b13af2355b388` |
| cluster-desk-values.yaml | `f21c10301c5772b974f9482b89149b10ab83e828177f8b72799fc0a3e2dfe5ad` |
| deskapp-darwin-amd64.tar.gz | `d2db82ce4a87ed891daaa1cc8f3319f8565b0819015cbc81bc70ec262c592466` |
| deskapp-darwin-arm64.tar.gz | `7bc0a6043e185c7ce5037150cafb5058b51f5a89ccaa1e7ad3c5252c2c6d1840` |
| deskapp-linux-amd64.tar.gz | `b68ffd0d63d6d9ffdf461a53e90fb642e707cba0b31458c29da7ab0e42f1a255` |
| deskapp-linux-arm64.tar.gz | `2236e55b74beca3e48613dac1322b1039e00e4059145f750935d01fb0437ebdf` |
| offline-amd64.tar.gz | `f34aba66696c09f7db18d90e884de56ec4e0dfca46803c32cf2d7814ca621a23` |
| offline-arm64.tar.gz | `ac490dd9f417493d286c3618de058a436d5d8afa9bf4205a18dcf50a36194fd2` |

## 1.5 RC47 Discover infrastructure controllers and dependencies in Marketplace

[Main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49394908002) · [Tag checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49396148435) · [Prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.47)

Verified commit `59cb00da2bb52bbe16123cd9d320e4a179d6607c`. Both native images and developer kits passed. All eight hosted release hashes matched.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:69dad19bd9afe00cf683f505d366b35c4694a3c4a45904fa5cc3da57d05cc911` |
| amd64 | `sha256:481635c6d1b7b60a76a9879c1e7bb26bf53c05c9b47e60e60d0c1eb4cc8d0bcd` |
| arm64 | `sha256:2613ca6f0d405dddc93062f32022181330ee9fe5e2c69c81a49884b4cb3b3b95` |
| cluster-desk-1.5.0-rc.47.tgz | `da17e8b0282bf557b1ba21683c824decc9e102dacb7b2133345e6cb1c1636df7` |
| cluster-desk-values.yaml | `b7687caf180c4669869b7a6871a4e59657ec02a221bb12a1de0fd98e17e2dbc1` |
| deskapp-darwin-amd64.tar.gz | `b9b44be5f33b3dc90fc45083ebd4a41c5bcd9ac709d8396120d4dccde9df3e2f` |
| deskapp-darwin-arm64.tar.gz | `7194e2b2aa578b575e8bcfc8f55e479fabce408a3afa76cfb72b374782a55e33` |
| deskapp-linux-amd64.tar.gz | `11a393cd2131f00b5de15d9361a6738ed73bdb582057aa06d411b8d0d91c353a` |
| deskapp-linux-arm64.tar.gz | `e78c22d7fd912109d93280bbd4acee107acedc41c34385e1ad0bef0c848c03b8` |
| offline-amd64.tar.gz | `9f00c47ec8e5e99720ccac2dbe614f0356c01f10b60d716b41c6ae926cad99f6` |
| offline-arm64.tar.gz | `cb402461a32cd2eabbaba1ae1ef7c8d04b6dbfe0198d6cae7277f066e408de9b` |

## 1.5 RC46 Application recovery

[RC46 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.46) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49275877472) · [Recovery guide](application-recovery.md)

The verified tag points to `84033bcc1cf2566eb31bc56cccb604d85d25fa69`.
All eight published assets matched the verified hashes.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:0a90e32f85105b1b4eee11570ec561ac31724fed2d6e0b03f0529bd436bfe3cc` |
| amd64 | `sha256:ee135ede3dcfff8390f112d62fa9ee37f8361bf2823d24df81f8a2300b369d42` |
| arm64 | `sha256:4cc1889d89057df04adb0ac4db1cbaa44f25f09b087fa884c28ea43f3d3fee2d` |
| cluster-desk-1.5.0-rc.46.tgz | `15ed20cc0469430913cdf470ca6ed5523762192b74fa67e33ef9f1fa0416c56a` |
| cluster-desk-values.yaml | `46339aca1c6fde55dbdda3fd4e2f2884b90e2fd444f8337bf146ace72d5f342a` |
| deskapp-darwin-amd64.tar.gz | `c66f86326063c2a76bb3fb416464659c5d43539c8e2056df59d417d91db23070` |
| deskapp-darwin-arm64.tar.gz | `96efa24fd66d73e2932a41bee4d5bebeaf9ffb2b53de10b4183ab371112892e4` |
| deskapp-linux-amd64.tar.gz | `56f8474c1e36c738c8c7605317ffce60498d778fbc866cef08eedbdf4a54e940` |
| deskapp-linux-arm64.tar.gz | `2713b8a28dd3313d2e784d03a5456f7558b137cb830aa0ede29735ae58a46d98` |
| offline-amd64.tar.gz | `990d9f4db5299f920975b4d8ce29397e3a7905c81d5537d436ce6d20de26a598` |
| offline-arm64.tar.gz | `ec8ea9efef16b862a53ca0ff506a0d067ecce82844b3d78086a89af6b7727b40` |

## 1.5 RC45.1 Application publishing

[RC45.1 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.45.1) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49258453651) · [Test coverage](candidate-qualification.md#15-rc451-application-publishing)

The verified tag points to `45fb82ffa9ea87ca8bbdca4af2f6f505d1cf40d6`.
All eight published assets matched the verified hashes. RC45.1 supersedes
RC45, which misclassified a missing route on the live Kubernetes transport.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:f5092201b687b245c8c5fd603655fef6768371718fb5d836698c9c49e1edc2f6` |
| amd64 | `sha256:da3867f394555d9956e59e31d9bb5d989e17afed4fe0a5812de0775b75ee1aa5` |
| arm64 | `sha256:2041c4542de2d2379b097db844d97b23344486cee3ee94d4334d8a10a684cd2c` |
| cluster-desk-1.5.0-rc.45.1.tgz | `4f75ac3346d4d696af76c637f4fc2da48713716db8b8ebf52b13df2b06b380ac` |
| cluster-desk-values.yaml | `53af6d7ea90e10321e282c79e00c42f90ae6be37de536ea666277c75f932457d` |
| deskapp-darwin-amd64.tar.gz | `f1cbb336ce8f9ffc1f1e64ea284894932a382ff29ba0b8aae9facca47b8e2b62` |
| deskapp-darwin-arm64.tar.gz | `1f1b7ca0c4d5d564fbedb89d439f5491eb1cb3bb7ee42c12457afaf32648e76e` |
| deskapp-linux-amd64.tar.gz | `3912fe200b18f4f38fae18911dcf7bc62b173b53b59ae62d4b9013510ecd1133` |
| deskapp-linux-arm64.tar.gz | `ac7a301f3c3cf466fd45d1f1d2fa0762249a6023af7e930e33106fdbdc4225be` |
| offline-amd64.tar.gz | `acad4d3488fe012320efe670c10a2c14f7bfef89c9e186ca294bc261be9528de` |
| offline-arm64.tar.gz | `e0816b3dfd9feb5296737004d986ebfbdf0fbcb234972d33da76b411b887cd8a` |

## 1.5 RC44 Application workspace

[RC44 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.44) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49247369292) · [Test coverage](candidate-qualification.md#15-rc44-application-workspace)

The verified tag points to `424835e0a3da3dd789121919a9477bf26a330f51`.
All eight published assets matched the verified hashes.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:65e8ba7cd7e1f8e69a1437ad3efa2854cca2ae551363862ce8822e6357ca0c8e` |
| amd64 | `sha256:d652969c5a60dc9681e091273db80db68b5cb658ba77c794e90c4fcadc366b8a` |
| arm64 | `sha256:d188fb380e6beddfcf57b9a8da3fc6072b79a64b70de9b9c3163fe8dba86a122` |
| cluster-desk-1.5.0-rc.44.tgz | `d35d48c43ccb9290e9306af1e09214348f7a2a65fdb65bf49e3c5f7811378fec` |
| cluster-desk-values.yaml | `b5a55497502d662c2b20cf98b1b54b5c24ed38761f9c091a67887be8407d9e4a` |
| deskapp-darwin-amd64.tar.gz | `83ba6c8cc228286e134857325bee64ebb2cdcc48447c65fe602a7a439bf4edfa` |
| deskapp-darwin-arm64.tar.gz | `e17777d052ba19211aaece1e2224af197547c8e9f76d60ce0ac30d9b8e6756a6` |
| deskapp-linux-amd64.tar.gz | `6b7e9c442952ebab67e654d06c4cbeebdef21a189c8863e098d93374ce08b1b6` |
| deskapp-linux-arm64.tar.gz | `e19f862928e1d435891cd9e6aa0f1cd031177f17ac1851568e93738d346d54b8` |
| offline-amd64.tar.gz | `e40aa53a86583cfa243daad556166cba882fdafe8feef59078a712b4c9426748` |
| offline-arm64.tar.gz | `611ca0ded3517d613ed8b71a9226547027e1f5bf0a3f0d6b9288ebe381dd3be2` |

## 1.5 RC43 Helm applications

[RC43 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.43) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49241513381) · [Test coverage](candidate-qualification.md#15-rc43-helm-applications)

The verified tag points to `8ae5ad6cc1933a8704aae169d82d29f91c634da6`.
All eight published assets matched the verified hashes.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:48846b043c083d41045040cbf9101af9da18eb6930fdfda5c9a46917d53a2c03` |
| amd64 | `sha256:fc164794ef2c366cbaa7fb183ede2da14319a1f5f35ff29ec6bbcdc56506c925` |
| arm64 | `sha256:11fb6b6ab153ef9f0740e7e09e4a11142baf3979dc7a8ed82e43e1768cf172f1` |
| cluster-desk-1.5.0-rc.43.tgz | `662acc0f413273572e35f6db1908c22078dd5d293f8ee7fe1a8fc00c9ce9eb9e` |
| cluster-desk-values.yaml | `94b8482b868ccbecb2e779fe2819505dcf274058f7148991d99a71065dac74bd` |
| deskapp-darwin-amd64.tar.gz | `96e03ea583f0286e00df2d8c77b8f1bf5bf681739a234e6740b40afa7c93f534` |
| deskapp-darwin-arm64.tar.gz | `8491ddad7b151468d8c562f1d34646e847f0c1d256558a2e2ac471dad7e9891b` |
| deskapp-linux-amd64.tar.gz | `65be4b98ca6cd476a7fa8f8daddfc08d98dc55939c582e7ff068c17f7297a44b` |
| deskapp-linux-arm64.tar.gz | `26f92a38befc841d97d4cf16f58e75f34cf18dc08fac26fef4acfa34a1c54a24` |
| offline-amd64.tar.gz | `b1ff31cd44205baaab1f48fa54d15e89d554cda012f4479b0a3927ccb7eed1b6` |
| offline-arm64.tar.gz | `cc5972d34cbd072c2d0c880587d1397eb583270354d170123625b0c931e0cd70` |

## 1.5 RC42 Marketplace discovery

[RC42 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.42) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49219568509) · [Test coverage](candidate-qualification.md#15-rc42-marketplace-discovery)

The verified tag points to `7565125216711a916b1ca3ca983b8fe72070267a`.
All eight release assets matched the verified hashes.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:4513f387ccdf04b8a919a6c50e3c1ef7ab0a60dd0b6f5bab7eff31a969a3e780` |
| amd64 | `sha256:6dea1da44c1762f4025fc161647f1c6f57d8538a8bedf48a6016a8e3950f5d3a` |
| arm64 | `sha256:c64ced54a2f37d28d9e57564597549c3c5e92657c756a0d42c164dd6111cf166` |
| cluster-desk-1.5.0-rc.42.tgz | `bd84f757358a87a1bfe6e0add529feb77dd27ea1ed286e8bb80d10c8f9be4ab6` |
| cluster-desk-values.yaml | `5f908976ee9913aab99806f48ecdfd06526ee1cf0808c77a9aad8582d47965b6` |
| deskapp-darwin-amd64.tar.gz | `000bc5f9545d1c9f60cfa7652daa73ad9531865c18f5ddde219a1b2687fd7118` |
| deskapp-darwin-arm64.tar.gz | `b0d28a551628ae06d265659a0da6801a6afc395c21d7168e4f1311ab20eba11f` |
| deskapp-linux-amd64.tar.gz | `8991bb95aa4722f3b6aefe97a63b78b771db7bc23053e72634998f0731b5a05d` |
| deskapp-linux-arm64.tar.gz | `e13385c983345cbb7f0bc84051de9bb18a15cbe7bfff7178a2f8b5bedc6da43d` |
| offline-amd64.tar.gz | `8c5a0ede1dac732cfc895327a5ed6cf5beb3a6cb171c99120e90bf64eeac3f21` |
| offline-arm64.tar.gz | `5e058230010c6dfb40d612e2ab8e1e1597d1265e9a195f4a538d0cf3e6d1c7ca` |

## 1.5 RC41.1 responsive foundation

[RC41.1 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.41.1) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49193987717) · [Test coverage](candidate-qualification.md#15-rc411-responsive-foundation)

The verified tag points to `e896ec66784d935c3d2d03b4c4103ddd242aae10`.
All eight published assets matched the verified hashes.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:7c582c666b54313c259fa7919ce3d7aa81d7de752e00c55c99bbb3e950247dfa` |
| amd64 | `sha256:38adfdc6ae20c8fc5157e1bbbe69c8003c74ab207686a821c2a7335ec543a0f0` |
| arm64 | `sha256:54c7db93c1cbbb008e088e26597a443f3ab37a2b26a0d9d46a5719724a165a47` |
| cluster-desk-1.5.0-rc.41.1.tgz | `bcc7ea262ea0780b833d49e453a326b1922401532df5ba7017ae0964539ee300` |
| cluster-desk-values.yaml | `5dec91e8664c02f20bb9942140cc64bbbe08bab7170b608d78629164895d89ee` |
| deskapp-darwin-amd64.tar.gz | `ed8dafbba681dc2f5fcaa16b80e66972d3339d229d33c3a77a42410e87753817` |
| deskapp-darwin-arm64.tar.gz | `78da510dd96184a5a5f6441ddd768f0f58e677d29eb39b4096c26794f242ab71` |
| deskapp-linux-amd64.tar.gz | `574d567a7212e11dc11b5b7c8854b22dbf73ea69f5ae0e971481c2dee192b24b` |
| deskapp-linux-arm64.tar.gz | `e6db9110be7487a8a5ef64bafc6b5be5f848de2c5df4470815c47a7adb9223e5` |
| offline-amd64.tar.gz | `2c6f10dded3083f86f00ebe5b30a4a7ea7e56cd04dc56ef535ee47925b9205c9` |
| offline-arm64.tar.gz | `a42a7424e2e95cc61d3de2c1c34e647df962e2b5bd1348e088385b14e86af8f0` |

## 1.5 RC41 administration workspaces

[RC41 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.41) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49175357364) · [Test coverage](candidate-qualification.md#15-rc41-administration-workspaces)

The verified tag points to `f05c595b5c858e69fea181c9d6ab9bd90d0cf66e`.
All eight published files matched the verified hashes.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:ab2da3f177a5083c51ab2195f418f086803193ad75e31d43add0cabbb6403815` |
| amd64 | `sha256:f97833b0e7470f56ce9b45b414cfe86ced53bc53ddc7efa942157f37444a64b5` |
| arm64 | `sha256:d465af4f9fde1bd3920c19ecfa4c15bb87e7820f12ac668593702d4b791ab7ca` |
| cluster-desk-1.5.0-rc.41.tgz | `eb817106a0fa2db37c36407a395967e15998deb45461acbbf7fff6fe22478b04` |
| cluster-desk-values.yaml | `cd1e8b42f6d461f71119b87221d934cd286e2daab75fa4b1d65add28ea807284` |
| deskapp-darwin-amd64.tar.gz | `68837330e3d9b319c083fbc5d638b4db0851ae8865d4b9edb6db952e5627da53` |
| deskapp-darwin-arm64.tar.gz | `eca2b89caf897c1835da626d4012db02ead50e8c4f175f22c8b284b5ef33aa56` |
| deskapp-linux-amd64.tar.gz | `10ee20e4fea295be0dd2a70c5193f57fb3a49742d9e4edd36574f664c4cce6fe` |
| deskapp-linux-arm64.tar.gz | `dd051f236b937112cbf1f55cb44109a19862e95e935949910397dd8bf5382a2c` |
| offline-amd64.tar.gz | `d1000670be4266f0103bd491e576636ec8b945ad9738bb49e770765b535a08de` |
| offline-arm64.tar.gz | `be1781762efc78a9274a0deff4a2397b48fae956678e5e809845bd337a359555` |


## 1.5 RC40 viewer access and pagination

[RC40 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.40) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49171361904) · [Test coverage](candidate-qualification.md#15-rc40-viewer-access-and-pagination)

The verified tag points to `75158e2792e985b050a7653bea1f10e365e2a8d8`.
The published hashes of all eight assets matched independent verification.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:d72cbcfd381adaaef92dd980ee7acced9bdcbba048db4f2fd72ace0979fda971` |
| amd64 | `sha256:1c1f7b228812a7fc872b77f4d72a13706e24dce6bf2bfb8e970c91c6a4f7619c` |
| arm64 | `sha256:a15487dc3be9fb376418fcf4d9e2bb476cde90fd6e332e91d7bfb5c6a14bd2a1` |
| cluster-desk-1.5.0-rc.40.tgz | `a2de2e54f7131a5f23952d5630d5ac52a20a614e6bcc236a717af77d135f7f4f` |
| cluster-desk-values.yaml | `80893469b15e799ce9b31052884ad3da8dfe60e51626683762d3d6137ab1b409` |
| deskapp-darwin-amd64.tar.gz | `19ff4bfe44d62296ff9d3a0d674c0b469a9f92e0aeae39cffb6fb524976de4cb` |
| deskapp-darwin-arm64.tar.gz | `6f7be46e867c8cd3be5fffb529194e160c0babbbd19c8e8c63632dc86218bb75` |
| deskapp-linux-amd64.tar.gz | `7692fc417f31e322c6767019920f2da413c0c01a34cee9224c71e8cdfd336e6e` |
| deskapp-linux-arm64.tar.gz | `90ec7083a6ac28f6bb97fd54ddcd3f34ba0e6e345461d6eeb24c1f52989cc287` |
| offline-amd64.tar.gz | `9df21b49665c83824c1b6a205b8bf8c7485038ecfb0f18ed50c5d389163db4da` |
| offline-arm64.tar.gz | `89ed5e635956dbb2bd7e239362963957090110be597eb526b910c1f7882d39bc` |


## 1.5 RC39 Marketplace repositories

[RC39 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.39) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49049193359) · [Test coverage](candidate-qualification.md#15-rc39-marketplace-repositories)

Independent provenance and digest verification matched the tagged workflow
for `0f5a8d43f00972dce865bbb010330473100c647d`. All eight published assets
matched the verified files.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:e25f342e15727ae27cd3c0de982cfdc102b4288c992d5af83ea10e1bfa7f03c1` |
| amd64 | `sha256:3dd6e7bc58dae48edba8db8204530b369197470a737c65cbe32056ddfd712f0e` |
| arm64 | `sha256:aaa7d0b5fafb630662cb995acddbfc1d29c4e49cfa35f0cb960a51ad6e99ae65` |
| cluster-desk-1.5.0-rc.39.tgz | `af213634160242392f193e9aea27a10f7702c80dfea35ca721e9d27d8067493f` |
| cluster-desk-values.yaml | `7132268439ddf4882f72c20d932d52bb665fe485f16eb09ab46c5491263f322c` |
| deskapp-darwin-amd64.tar.gz | `352c799dce7ea794650a970b91655a225d162750829a1e6597f708bbd1d799de` |
| deskapp-darwin-arm64.tar.gz | `0a5bcd5005c7a6dad866215117672d9f314fdc139c4df85969fc2c8c725ae2fe` |
| deskapp-linux-amd64.tar.gz | `d55551d5976f65715306e647f556dcc5e231208c7e46609d7a3295d36434429a` |
| deskapp-linux-arm64.tar.gz | `b1a5bcac9926c1ab6c42e6934760a995feb309ded7e51699d0e2bd0ef890a3a6` |
| offline-amd64.tar.gz | `9d81891c3faec3336e5dc449c01fd435fa152663c953ed0bc09f36fab767dd24` |
| offline-arm64.tar.gz | `cf65afd5b81e60feda1698d5d289cbace767af54b9c31942d2b8a98e56f46624` |

The Pi 5 development release moved from Helm revision 6 to 7, retaining
its data claim and the separate RC35 soak pod. Kubelab applied GitOps
revision `2d70b7f6de004b598fdc96c4b0a6c3d8771f511e`. Helm moved from
revision 96 to 98. Both Flux Kustomizations were Ready. Both deployments
matched the verified image index and reported zero restarts at inspection.
No new key, Kubernetes permission or database migration was required.

Kubelab's authenticated browser showed all four bundled offers and their
package details. The signed Flux viewer, filters, drilldown, lifecycle
reviews, history and general navigation checks passed without runtime errors.
The viewer revision remained unchanged. Anonymous session access returned
HTTP 401. The Activity claim, three running VM identities, three ready
cert-manager pods, schedule and sampled permissions matched the baseline.
The scheduled verification job completed in eight seconds on the new digest.

Restore the verified RC38 chart and image pins together in Git or use Helm
revision 6 on the Pi development namespace. Keep the data claims. A host
that later adds scoped trust must first restore RC38-compatible viewer
files and an independently approved key.

## 1.5 RC38 viewer developer kit

[RC38 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.38) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49045160051) · [Test coverage](candidate-qualification.md#15-rc38-viewer-developer-kit)

Independent verification matched the workflow report for commit
`eece03d027d4f096b371c907d04388bc3adfcd63`. All eight published asset
digests matched the verified files.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:a6bf42c2f229bb37076517640dfd30761de2098d0e1c424805bd2ef78c46c2c4` |
| amd64 | `sha256:2ff6ccdb319a6e945d2fffdb1f2e5e93ca71e689d333046737106788c1de56cf` |
| arm64 | `sha256:cb0240a930be263f8b977b19177c2f58bb2e94ec9106c4013ff3101e70ccb1c3` |
| cluster-desk-1.5.0-rc.38.tgz | `f7286a8c9a29f04d09cfccd148bb568765727b63f55df2609588475711b09d43` |
| cluster-desk-values.yaml | `59becda91c834c45ba51ba09b4eaee0f84c4e2399647d82d41e39afbac5b8876` |
| deskapp-darwin-amd64.tar.gz | `b3163bf982371a02dd5b32d92105151e0299118f38ac26f40ca76cfafa0a1603` |
| deskapp-darwin-arm64.tar.gz | `a239a30af25976cb5146dbf76bc4c219b00faabd4f2d78fa95552654cec4d627` |
| deskapp-linux-amd64.tar.gz | `2cf32347d91687a6ed786426cc47b6c608be376a87a3f51cb3ce097cf9240b71` |
| deskapp-linux-arm64.tar.gz | `659fb6a8da35c896085d6c4432bbd355c3f622bac3e3bc592b38d68c33a10be3` |
| offline-amd64.tar.gz | `5e15457793085e9dfeaae46bab88868bd4a57edfc745b1e10c9a6379c8970216` |
| offline-arm64.tar.gz | `dec86a8b3a4f6e44b47176956ab55e4357f6436ec04c1f091c57d453ca9d875c` |

The Raspberry Pi 5 development release upgraded from revision 5 to 6.
The data claim remained bound with the same UID. The RC35 soak kept its
original pod. Kubelab applied GitOps commit `03924e244e1fc80f37dca3b25992c9136bfece17`
through Flux. Helm moved from revision 94 to 96. Both installations ran
the verified image index with zero restarts at inspection. Both lab
Kustomizations were Ready. The Activity claim, three running VM instances,
three ready cert-manager pods, sampled permissions and job schedule matched
the baseline. Anonymous session access returned HTTP 401 in Kubelab.
The scheduled verification job completed in eight seconds on the RC38 image.

To roll back, restore the verified RC37 chart and image pins together
in Git for Kubelab, or use Helm revision 5 for the Pi development release.
Retain the data claims. No new permissions or database migration were needed.

## 1.5 RC37 Marketplace administration

[RC37 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.37) · [Tagged build](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49036762617) · [Lifecycle evidence](candidate-qualification.md#15-rc37-marketplace-administration)

The candidate verifier confirmed commit `49bcd1f6e85ad97a230a23c71721c211d5b2ee6b`,
the image index, both native images and the release files. All four hosted checksums matched.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:b83bc1acf8912129750acf5890cf8ffe2fbf2551a54eb53e89f50a1ca8e869b2` |
| amd64 | `sha256:884fdf52cd5a0ea290d95c29d116c48ab37ffe772a69258e2639178eee9f2a8e` |
| arm64 | `sha256:1b27885e4c9e2bcfa748aac9bdc03478a2220325d8833119733f9baa5785350c` |
| cluster-desk-1.5.0-rc.37.tgz | `5d3b0fb6f905044722c0b4d83092c2fe773fa0a08fbb25c0df6f024c63cea926` |
| cluster-desk-values.yaml | `f74ee6e3f55c79fa3667de586d6ceedda280142720e7f1de9607519d2115c2e0` |
| offline-amd64.tar.gz | `d26531150f61e31593a0957571d2627cdd466e51a0651437272676944dd749d7` |
| offline-arm64.tar.gz | `02a76fa91a01f1b55df4c1c8d18aea2f2f4320102bcde34950b4fd118c9c6aca` |

Flux applied lab commit `224aaa5d74f2513ed81d7c8f48bdef045429ac35` on an ARM64 Radxa CM5.
Both Kustomizations reported Ready. Helm revision 94 ran the verified image
with no restarts. The scheduled verification job completed on the same image. Anonymous access returned 401. An authenticated administrator
checked Marketplace, VM search, disk navigation, scope, favourites, recent
items, workloads, nodes and settings. The Activity claim, three running VM
instances and three ready cert-manager pods retained their identities.
Reading certificates and listing deployments remained allowed. Deleting
nodes and creating cluster role bindings remained denied.

The ARM64 Raspberry Pi 5 development installation advanced from Helm revision
4 (RC32) to 5 (RC37). The image digest matched, readiness and health passed,
the data claim stayed bound and anonymous catalogue access returned 401.
The login screen and session check used loopback through SSH with the
default ingress certificate. No operator credentials were sent. Authenticated
UI checks ran in the shared lab. The separate [RC35 run](performance.md) uses
the RC34 image and cannot qualify RC37 endurance.

For recovery, revert the lab promotion in Git and reconcile the RC36 chart
and digest together (pre-upgrade revision 92). The Pi has a separate Helm
history. Check database compatibility and back up current state before
considering its older revision 4. Preserve both claims and recovery keys.
A console rollback does not undo external controller or Git changes.

## 1.5 RC36 Marketplace lifecycle

[RC36 prerelease](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.36) · [Tagged build and attestations](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/49030984505) · [Lifecycle tests](candidate-qualification.md#15-rc36-marketplace-lifecycle)

The candidate verifier checked commit `9be902556113d0427940b39e256791b67e8ff14c`, the image index, both native images and the release files. All four hosted checksums matched. The development suite passed with 225 browser checks.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:20c263e5d538a837caa3256293484ddf372c3acb9c4a1f30c46f96ca3ff4e59e` |
| amd64 | `sha256:52730f6e2c334f37d66cd674a784a05daf042efa545eaa3aecf81d5c31d5921a` |
| arm64 | `sha256:cc82d481960e2866211771dfd74ec36c63ce4d2d1f620ad561e25c0b0bcc570b` |
| cluster-desk-1.5.0-rc.36.tgz | `f0f6aae07ae48ae190208112fb155a9163da96c3e0a366b920c872533e8529f0` |
| cluster-desk-values.yaml | `5fbc947b7ad26766120e423243475af96d86af65a607cd5fae9e96de14966738` |
| offline-amd64.tar.gz | `935de5d11909a21a279986af9206c216718ed764bfbaf7ca40f1794238c604d5` |
| offline-arm64.tar.gz | `edf56554b2c311cef77c486b9a9131502e95ca95f11c2b4f8d648e6e749e16ca` |

Flux applied lab commit `8672f88e6fe64be2663ac5896f6790c1a5bab304` at Helm revision 92 on an ARM64 Radxa CM5. The pod ran the verified index with zero restarts. Both Kustomizations became Ready. Anonymous access returned 401 and the managed administrator session returned 200. VM search, disk navigation, scope, Marketplace, recent items, favourites, workloads, nodes and settings passed browser checks.

The scheduled verification job completed on the RC36 image. The Activity claim stayed bound. All three VM instances and three cert-manager pods retained their identities and health. The service account could read certificates and list deployments. Node deletion and cluster role binding creation remained denied. RC36 has no 24-hour stability result.

For recovery, revert the lab promotion through Flux to restore the RC34 chart and image listed below (pre-upgrade Helm revision 90). Keep the Activity claim and recovery key. RC36 requires no schema migration.

## 1.5 RC34 administration, Marketplace and inventory performance

[RC34 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.34) · [Native builds and attestations](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48961227402) · [Navigation and upgrades](administration-navigation.md)

The candidate verifier independently confirmed commit `bbff7d744212e1093a83ebbba1497492bb897dc6`, the signed index, both native images, chart and offline distributions. All four hosted release files matched their verified hashes.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:a46ae90e66db6e28db3d6ae0c8ddba941e530d99834df00919c5b75a4b039857` |
| amd64 | `sha256:5e09e3079e99e544b674cfba1d230a534a637344c1983f17c2864480d2696851` |
| arm64 | `sha256:8aa222900fd7f9a43ffa95fb7a5551718807f87c7058611499d6fc9ccaf1719b` |
| cluster-desk-1.5.0-rc.34.tgz | `a399b70d83afb8426f8afc1b972e5e288ab624795f22a3c5c9a2002aaef29614` |
| cluster-desk-values.yaml | `75276bc46b9d702158f419be2d24ee7b58921b58d2c71e4698ede301d1fceda0` |
| offline-amd64.tar.gz | `abbaf5f4f1243e1328a6eb6b0c723e680269bf03c23001b854b7883eb426aa61` |
| offline-arm64.tar.gz | `c2e53ec44e52b799726005eae4f1e63068a998cb92f746fc99d3013359b2826f` |

The local suite passed 223 browser checks, 27 web unit tests, Go race tests including MCP, vet, schema migration and compatibility, Helm, standalone recovery and framework checks. The tagged run passed. The parallel main run exposed a race in the disk breadcrumb test. After waiting for the filtered URL before recording it, five local repetitions passed. Only the test and release notes changed after tagging.

Flux applied the verified index and chart on an ARM64 lab host at Helm revision 90. The single-replica replacement briefly returned 502 and 503. After convergence, anonymous access returned 401 and the managed administrator session succeeded. Checked scoped VM search, disk navigation, Marketplace discovery, recent items, favourites, workloads, hosts and settings without changing lab resources through the UI. The original claim stayed bound. The verification CronJob completed on the new image. VM listing remained allowed and cluster role binding creation remained denied.

The upgrade from RC31 preserved a local crash-consistent volume snapshot before schema migration. Restore that snapshot into a separate claim before reverting to RC31. The test did not include a live recovery, a new controller installation, prolonged Pi load or destructive guest actions.

## Installation history recovery · Raspberry Pi 5 follow-up

Repeated the interrupted-console trial below with the reconciliation changes
in the `feature/marketplace-platform` working tree based on `95b3ca9`.
The native ARM64 binary had SHA-256
`13e97b8ddfc80157a29056180a8e5be800b67e81d27e61ef3b56a044b9b14fe3`;
the standalone worker had SHA-256
`3a6025bebfa136c863fee66c578d2bf98daaf1903cfb86a4b9ac441c7014506e`.
The disposable KVM guest ran K3s v1.36.3+k3s1 with the same pinned Helm
3.19.0 and cert-manager v1.21.3 artifacts as the first trial.

1. Started the reviewed install from the local REST API with persistent
   file Activity. Stopped only the console at marker state `installing`.
   The stored events for the operation were `started` and `unknown`.
2. Restarted the console while the worker was still running. Before any
   Marketplace or Activity request, the file gained one correlated
   `Marketplace installation reconciled: ready` event, 62.9 seconds after
   the interruption. The original actor and request ID matched. This is
   elapsed time including Helm completion, not observer latency alone.
3. The installation status returned `ready` for that ID. Three plan
   refreshes and another restart with the worker stopped retained exactly
   one resolution, both original events and Helm revision 1.
4. Verified the disposable namespace UID, removed it and destroyed the
   guest, test services and private storage. The host reported ready and
   the cluster and six existing workload UIDs matched the baseline.

This resolves the original observation gap for installations with the new
correlation metadata. Legacy markers are not attributed retrospectively.
Database persistence, mismatched identities, failed outcomes and concurrent
refreshes were exercised with isolated tests, not live failure injection.

## Marketplace installer · Raspberry Pi 5 qualification

The `feature/marketplace-platform` working tree based on `95b3ca9` was
tested separately from the published RC32 image. The ARM64 management
binary and Python installer ran natively on a Raspberry Pi 5 (8 GB, Ubuntu
26.10). Two successive disposable ARM64 KVM guests on that board each
ran Ubuntu 24.04, 3 vCPUs, 3,456 MiB RAM and K3s v1.36.3+k3s1. The host's
existing K3s v1.37.3 and Helm 4.3.3 are outside this recipe's qualification
window. Neither was replaced. Each guest had a distinct verified cluster
identity and a loopback-only forwarded API.

| Input | SHA-256 |
| --- | --- |
| Linux ARM64 binary (`CGO_ENABLED=0`, `-trimpath -ldflags='-s -w'`) | `38b62e7c13fd43392dd2d4bc4f1e87124553daef4482fd5d2b7ca591160edc9a` |
| Standalone `lifecycle.py` | `f2be68f87a004c901b918d98cd6106f900e849c85acf2a130a37320b980f1833` |
| Verified cert-manager v1.21.3 chart archive | `9ec67938b2981d8b333af61b3fcf53e26b4f6f5deb7ccda3de4ea116bb373a17` |
| Pinned chart values | `7ceb2d06c7aea1910122165fd4977bf738dd753391b1a2dcfca42f7296138bd2` |

**Fresh installation.** Following the [private installer workflow](marketplace.md#install-from-marketplace),
Helm 3.19.0 verified the upstream signing key, provenance and chart. Chrome
on macOS used a 390 × 844 viewport over SSH. From clicking Install to
Open Certificates took 60.5 seconds, including image pulls and observation.
The console reported checking, applying, verifying and ready. Activity
recorded start and completion. Six CRDs were present; the three controller
pods had zero restarts at inspection. A disposable self-signed Issuer and
Certificate both became Ready. The issued certificate matched `sample.invalid`
and Cluster Desk reported the same Ready certificate at revision 1 through
the API and displayed it in the UI. A second `ensure` kept Helm revision 1
and the same Deployment, Certificate and Issuer UIDs. A stale review returned
409 and a new plan offered no duplicate installation.

**Resource observations.** During the first run, 114 `/proc` samples over
115 seconds showed peak process RSS of 38.41 MiB for the console and 29.97 MiB
for the worker. The individual process measurements exclude subprocesses.
The separate systemd service memory peaks, including children and charged
cache, were 38.0 MiB and 67.8 MiB respectively. These are not concurrent
totals, idle consumption, or Kubernetes pod budgets.

**Interruption.** On a second fresh guest, an unapproved POST returned 400,
the approved POST returned 202 and replay returned 409. Stopping the console
while the marker said `installing` left the independent worker running.
The worker completed revision 1 with all three pods ready. After restart,
the live plan reported `installed`, the certificate inventory was available,
and `ensure` retained revision 1 and all Deployment UIDs. Activity retained
`unknown` for the interrupted observation; it does not backfill completion
from the marker. This trial interrupted the console, not the Helm process.

**Cleanup and limits.** Verified fixture namespace UIDs before deletion,
stopped both guests, workers, console processes and tunnel, checked loopback
ports and removed fixture storage, including temporary keys and kubeconfigs.
The original host `/readyz` returned `ok`; the cluster identity and all six
pre-existing Deployment, StatefulSet and DaemonSet UIDs matched baseline.
No live Flux, managed-account, AMD64, host-cluster installation or long soak
was exercised in this trial.

## Current candidate · v1.5.0-rc.32

[RC32 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.32) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48924130799)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/ea2d742ede4c71d85b6c73ca5011615bc1b4b400) adds the one-value [quickstart](helm.md#quickstart-on-one-node) for a single K3s node and first-run account setup without a setup code. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48923650691) passed on both architectures.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:441d39edf88454c95393eea9f5014a1bc49ebedf6bd35e59c48ec13e845f9055` |
| amd64 | `sha256:50119868ba22c72a8ed5c40705e16288be3ebc8d7dfda2cc108217f66d783894` |
| arm64 | `sha256:4c27cc177053aea3950cd8b83d8f7d661af5c26c5b1137c8c11ae80c98d1757c` |
| cluster-desk-1.5.0-rc.32.tgz | `26b2060a63be73e21a5082d06177f56cf9ec999d2d88dd86f70bd93643f4420f` |
| cluster-desk-values.yaml | `a3981265a34443d3a03427ca1461beba6ef7a15a559fe80d466220f47f89adc1` |
| offline-amd64.tar.gz | `8d9f6bb9e4dab0fa2d40a7baa378efc384e556b126944c0ab2ab4e3c31a6cb84` |
| offline-arm64.tar.gz | `ee4878695158408d5a56c96ce3f070c9c47a04c417b80a252215fa32f5936ba0` |

### Qualification

- Local checks passed for Go packages, generated contracts, Helm chart and release checks, and 196 web tests. The browser checks cover first-run setup at phone width, the setup window timing out, setup-code links and password rule feedback.
- Verified the two native images and release artifacts with the candidate verifier, then checked all four published file hashes.
- On a Raspberry Pi 5 (8 GB, Ubuntu 26.10, kernel 7.3.0-1004-raspi, SD card, K3s v1.37.3, Helm 4.3.3), locally built ARM64 images of the same application source were installed and upgraded with `quickstart.host`. Install took about 5 seconds and the pod used about 29 MiB. The Ingress served the welcome page over Traefik's HTTPS entry point with its default certificate, and plain HTTP returned 404. During the setup window the session reported `setupAccess: open` and setup without a code was accepted; a wrong setup code was rejected. The operator then created the administrator in the browser.
- The tagged image itself has not been rolled out through Flux or to the Pi. This candidate does not qualify trusted certificates, mDNS host names, multi-node quickstart or the Marketplace packages proposed in the [first-run design](superpowers/specs/2026-12-11-guided-install-design.md).

### Rollback

Upgrade to the RC31 chart without `quickstart.host` to restore the previous configuration. Built-in accounts and the data claim stay in place. Removing quickstart also removes its Ingress and `cluster-admin` binding.

## Previous candidate · v1.5.0-rc.31

[RC31 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.31) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48245507170) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/8c4dd4b2bb245c62f06b71462c7e2ada6b94b14e)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/52f0fe9664d48a7602037ec649fd9158d5e411cd) adds [firmware and boot configuration](hardware.md), persistent EFI variables, storage compatibility checks and hardware reporting. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48244847253) passed on both architectures.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:ff69c6bc5843db041ba418c1f286c1fcd5f86e41865c38e0351f8c9db2916cba` |
| amd64 | `sha256:37c463f430e691a5a58f25e7c0484a593b80208ef61fc63ec1bf64bfaa4629d7` |
| arm64 | `sha256:a4a1398d5f2a399baa3db03351b82a5c323c72e0f086a0889c602317e304b0e6` |
| cluster-desk-1.5.0-rc.31.tgz | `7785dbcfbb1e567d8ea4a5e04b6f261ce0509596144fb24b46c087d90fa13e89` |
| cluster-desk-values.yaml | `ff613e42425d3f41da11d1f5d00a09f332460f485973033abc5824d525ec7619` |
| offline-amd64.tar.gz | `2ab4a46a278187d2a1e7a1d152fb12b38f8d16536ae54fbbbb082275a6ac5dda` |
| offline-arm64.tar.gz | `94e4c20fb8e3919c2e704c343c52dc79dca8dcb20e675bab8ed56ea98a845d56` |

### Qualification

- Local checks passed for Go packages, race detection in the changed backend packages and MCP integration, generated contracts, RC30 compatibility, Helm, release checks, 68 Python harness tests and 216 web tests. The browser checks include narrow screens, architecture changes, persistent state protection and disk and interface priorities.
- Verified the two native images and release artifacts, then checked all four published file hashes. The rendered deployment changed only version and image pins. Flux reconciled the application and operations. The ARM64 application was ready, both health checks returned 200, unauthenticated access returned 401, grants matched the baseline and a scheduled verification job succeeded on the new digest.
- In the deployed browser, uploaded disposable Ubuntu 24.04 images, created stopped VMs from the disks, set disk first and pod adapter second, then removed the adapter priority in Settings. Hardware matched the running instances. One concurrent transfer received the configured single-transfer limit (HTTP 429). Both uploads succeeded in sequence.
- On AMD64, Linux reported Secure Boot enabled. After disabling it through the stopped editor, a new instance booted in UEFI and Linux reported Secure Boot disabled. Persistent variables were unavailable on that host because it lacked the state storage driver.
- On ARM64, KubeVirt 1.9.1 requested 10 MiB before overhead. The resulting 12 MiB state volume could not hold the 64 MiB firmware variable file. We expanded only the disposable state claim to 128 MiB. The cluster still needs suitable state claim sizing for future persistent guests. See [state storage](hardware.md).
- A pre-release stop and start exposed an Ubuntu guest losing DHCP when its pod adapter MAC changed. New standalone VM templates now store the generated address. Both released guests retained their own address and accepted SSH after instance replacement. The ARM64 guest read a test EFI variable written before the stop from the same state claim, then removed it.
- Removed the test guests, imported disks and state volume. The existing VM and disk identities matched the baseline. These tests cover the two Ubuntu guests, with manual state volume expansion on ARM64. They do not qualify a particular appliance image, persistent AMD64 firmware, network boot infrastructure or state migration.

### Rollback

Revert the linked Kubelab rollout to restore RC30 together with its image pin. Rolling back the application leaves guest firmware, boot order, disks and KubeVirt state claims in place. The previous builder lacks these creation controls. Preserve state volumes and review persistent configurations through their manifests before changing or deleting a guest.

## Previous candidate · v1.5.0-rc.30

[RC30 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.30) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48196721651) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/555d73243380e52e092e4d044cd41b1e92bd55f9)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/4910fe7ad4c911c7084732a20e87aab618ea7f48) adds [virtual network management](networks.md), LAN-only and mixed guest networking, and optional first-boot DHCPv4. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48196038185) passed on both architectures.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:33b7b3b79938a99445ae465c52be6441288cd960dbb7823090464eda6e506bc3` |
| amd64 | `sha256:9c39ebcae9bf7ef8121e38148d181cf65ec9061c9dca81202eeb252f9c61f29d` |
| arm64 | `sha256:843cbed2d6da649d63788e5c32936608ca343fd87d5f573f4224855e55ba6cff` |
| cluster-desk-1.5.0-rc.30.tgz | `dc70e1f73ac253da489eb1a02471814e23ebd2399f9532ebcf827a7ef4de7fac` |
| cluster-desk-values.yaml | `d876f6af38e16d93d8a8aa7c280e43fe06d76c6b5e6d70bc3b73665834881c4b` |
| offline-amd64.tar.gz | `76f6e6bb8a1e7793a8d0709d65f2ff7a13707e5d1873219823c177796e338d9e` |
| offline-arm64.tar.gz | `a891e37c115db524989368fe368d277322b44e624cc3b21cbc027b33c9bee473` |

### Qualification

- Local Go tests, storage and inventory race checks, MCP race tests, the development framework, generated contracts, explicit REST comparison against RC29, chart tests and release tooling passed. The web suites passed 25 unit tests and 188 browser tests. The Python end-to-end harness passed 68 tests. Checked the desktop network directory and both desktop and narrow-screen VM creation.
- Native ARM64 and AMD64 jobs passed on main and the tag. Independent release verification checked both platforms and provenance. All four published downloads matched their verified hashes.
- The lab promotion passed 16 configuration tests and server dry runs. All 12 rendered resources matched after substituting the version and digest. Flux reconciled the pinned source and Helm release. The ARM64 replica served healthy and ready responses, unauthenticated access returned 401, grants matched baseline and scheduled verification succeeded on the released digest.
- In the live UI, inspected three Flux-managed definitions, reviewed an existing imported disk without submitting, prepared a Git manifest without writing, then registered a disposable untagged bridge definition with host and subnet declarations. Uploaded a checksum-verified [Ubuntu Minimal 24.04 AMD64 image](https://cloud-images.ubuntu.com/minimal/releases/noble/release/) to local SSD through CDI. Verified stopped creation, UID navigation, host placement, tolerations, disk reuse prevention, network references, removal protection and reversible secondary adapter edits.
- Booted a LAN-only guest from the disk shortcut on KubeVirt 1.9.1. Verified one guest Ethernet device, the reviewed MAC, a dynamic /23 lease, the DHCP route, DNS through the gateway, completed cloud-init and SSH from the LAN with the host key checked against serial output. The VMI had no reported LAN address without guest agent reporting.
- Booted a separate Pod + LAN guest using the same disposable disk and fixed LAN MAC after removing the first VM. Configured guest DHCP for the additional adapter using a systemd-networkd fallback. Verified both addresses, route priorities and SSH over both the LAN and a KubeVirt port forward. DHCP issued a different LAN address. Check the server's client identifier policy for reservations.
- Removed the temporary definition through the UI, deleted the test guests and storage, checked both temporary PVs were gone and removed the test private key. Existing definition identities and configurations matched baseline, as did VM and disk inventory.

Live coverage used one AMD64 guest host and an untagged bridge. Tagged VLAN traffic, ARM64 guest boot in this release, migration, other CNIs and appliance-specific DHCP were outside this run. The VLAN manifest path has automated coverage. Host declarations describe operator knowledge. Verify physical connectivity independently.

### Rollback

Revert the linked Kubelab rollout to restore RC29 together with its image pin. The previous builder defaults to pod networking. Rolling back the application leaves bridge definitions, VM interfaces, cloud-init data and disks intact. Manage existing LAN-only templates through their manifests if using the previous console.

## Previous candidate · v1.5.0-rc.29

[RC29 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.29) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48184853320) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/839b9b98bd8dcc835dcb7e9be617d1cee6b3d2b4)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/d12fbaff65415f4671ed1a1f69c4dac74d396bab) adds the [Create VM form](templates.md) and [disk shortcut](disk-management.md). It checks writable disk references and known volume topology, then opens the new stopped guest by UID. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48184070921) passed on both architectures.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:950f54b1fed18e73ba1e6c72bcbbfdcd091516b8987e540ef3e4e51e3c83c79b` |
| amd64 | `sha256:a882b5e2da820e1dad6a8f64fa5283fc22e5d54502e463e110fd10d4b129a9e5` |
| arm64 | `sha256:a9a00a8b19a1837a6ac44e18d400ad971a18edfd6e2c682299942308ee295804` |
| cluster-desk-1.5.0-rc.29.tgz | `72e8bc908d96ecdad57026e0b20242e4e1772c54055325336dcb92093b0797a3` |
| cluster-desk-values.yaml | `c702f3c9ea29ca3c89f3bf778172d2bfe0cc1276bdd389219093c8fc9a03a3ba` |
| offline-amd64.tar.gz | `b7d2931e19e9507080b8c6ea95ba88c4be023e558a539aa27b2a179f179adb4f` |
| offline-arm64.tar.gz | `9baf96cf76cc0a70c6b697c957306177f6ec8e457fc8cc749bbe3d8497bec24f` |

### Qualification

- Local Go tests, storage and inventory race tests, MCP race tests, generated contracts, compatibility, framework, release and chart checks passed. The web suite passed 25 unit tests, 184 browser tests and one certificate platform test. Coverage included keyboard media selection, 506 disks, 320-pixel layout, mixed architecture conflicts, template reuse, ISO overwrite consent, stale identities and denied writes.
- The tag workflow passed both native builds. Independent verification checked provenance, OCI platform digests, chart pins, offline archives and published hashes. Kubelab passed 16 configuration tests and server admission previews. All 12 rendered objects matched the prior deployment after version and image substitution.
- Flux reconciled both application and operations configurations. Helm revision 84 served the verified image on ARM64 with zero restarts. Health and readiness returned HTTP 200. Anonymous access remained denied. Sampled namespace permissions and the application state claim matched the baseline. A scheduled verification Job completed with the new digest.
- In an isolated namespace, the authenticated browser uploaded a synthetic QCOW2 to local AMD64 storage. A read-only verifier matched all 64 MiB of virtual disk data against the source SHA-256 (`53280c52ff89c522984a0e409134527cbd26186a7eab7ae418df15b555bf317e`).
- The disk shortcut and the general media picker each created a separate stopped VM in sequence. Both opened the returned UID, preserved the intended DataVolume, constrained placement to the matching AMD64 host and included the reviewed toleration. The shortcut blocked reuse while the VM referenced the disk.
- A separate existing import was reviewed through the shortcut and cancelled without writing. No guest boot or operating system compatibility claim follows from these checks. The ISO, denied-access and large inventory cases used browser fixtures.
- Cleanup removed the disposable VMs, reader, DataVolume and target and scratch volumes. The original VM and DataVolume identities and states matched the pre-rollout inventory.

### Rollback

Revert the linked Kubelab rollout to restore RC28 together with its image pin. The previous UI lacks these creation checks. Rolling back the application leaves VMs, DataVolumes and claims intact. Older clients cannot import templates using the new live ISO method.

## Previous candidate · v1.5.0-rc.28

[RC28 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.28) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48167854682) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/4ff80a9bdfd48e234c7b7b094292ae5521cb6ac5)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/fadfcb1845f6ddaa2fee4be4c9b0dd1abdfb44e7) checks effective CDI upload defaults before creating a target, explains invalid claims and keeps the selected file through delayed node placement. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48166942991) passed on both architectures.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:516f5e6dc7c26b3293c690f57c8b1af9287942d63f10190202c29b6112146bb5` |
| amd64 | `sha256:abb5f6249104efd7b71c28ff7a36ee1c9532383c1d9115543c881fc1940fcf22` |
| arm64 | `sha256:ff6fc88e3e1242e7263e82a22540c606a3e2bcf7a3041322dc950124fcb48e65` |
| cluster-desk-1.5.0-rc.28.tgz | `faab08d945a8f42616ea28dd37c899d44a8c968b6fd69a4433b378c0eb48983a` |
| cluster-desk-values.yaml | `bcb4309fa229a8b63faacf0d10b51a247218f8185cfbde1dcff6caf09d0360bc` |
| offline-amd64.tar.gz | `f86e2448513dd70bfcaf5b3f892bd439eff8a83eda7b44f1efb1191d79bcc731` |
| offline-arm64.tar.gz | `f1cdf6c74ed05f600d8f23ed2513c3b1a96c04bad7b56675a5c7f5d5554137ae` |

### Qualification

- Local checks passed for Go, storage and MCP race tests, the generated API, compatibility, the development framework, release verification, Helm and all 205 web checks. Browser coverage includes delayed discovery, incomplete profiles, rejected claims, replaced identities and phone-width placement.
- The lab applied an independent [CDI StorageProfile change](https://github.com/zoom-jaredallen/kubelab/commit/f9b59fd3e1746b10a9a93d56bc37bfe2a55da6ac) for local SSD storage. CDI retained ownership and reported Filesystem with ReadWriteOnce. A custom provisioner can still report UnrecognizedProvisioner. The effective property set determines whether the default is usable.
- The release verifier checked the OCI index, native builds, provenance and published asset hashes. All 12 rendered resources matched the previous release after substituting version and digest. Flux reconciled the pinned chart and image at Helm revision 82. The ARM64 replica passed health and readiness checks, anonymous access returned 401, effective grants matched and the scheduled verification job succeeded.
- Through the live HTTPS interface, the browser disabled an incomplete profile and accepted the configured SSD default. A single node confirmation placed a disposable QCOW2 on an AMD64 host. The browser sent one bind request and one content request. The throttled transfer took 87 seconds, returned HTTP 202 and reached Succeeded.
- An independent read-only pod hashed all 64 MiB of source virtual disk data in the expanded 1 GiB disk. SHA-256 matched the original raw image at `53280c52ff89c522984a0e409134527cbd26186a7eab7ae418df15b555bf317e`. The test reader, binding job, DataVolume, target and scratch storage were removed. Only those two disposable volumes had their reclaim policy changed.
- This test crossed the former one-minute timeout. It used synthetic data and did not verify the contents of a user appliance or exercise a full multi-gigabyte transfer on RC28. Placement still depends on compatible node topology and free space. Interrupted uploads restart from the beginning.

### Rollback

Revert the linked Kubelab rollout to restore RC27 together with its image pin. The Kubelab StorageProfile is independent of this release. Keep its defaults in place for future claims. Rolling back the application leaves existing DataVolumes and claims intact.

## Previous candidate · v1.5.0-rc.27

[RC27 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.27) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48034936596) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/158d15f3b35dc5fed6c2e3cf650f9cafd0ef9c59)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/d0209519b1de7353922ad0db64a86801c6743a05) opens local disk placement directly, checks the entered node, keeps explicit toleration consent and combines duplicate guidance. Capacity uses binary units. Disk actions refresh on phase changes and remain stable during progress updates. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48034261148) passed on both architectures.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:461a938383ffe6b3bc0ad4ebc9aeb261786b40885a8f77623001d73eaff45de9` |
| amd64 | `sha256:653d56cc56dce874af6f6af4d4894ca0212231286f0ec4a6d77c8db9eaeb9f29` |
| arm64 | `sha256:bb41b2ac061c7ebcb3a920404bc0acb941c2e1db9f751f1ecd75357f7750f883` |
| cluster-desk-1.5.0-rc.27.tgz | `853acdfebf3926495839cc538df0fed4e3f7c0fdbd0634683f2f1ce49f753ce7` |
| cluster-desk-values.yaml | `671457d598388cb7bd7e7ba217e48559662aff27cbe8bf788e4038a9feace488` |
| offline-amd64.tar.gz | `28e753f6b6ba7381d413748f6138d8cb3e4049b3c938dd196e3fdd5e75db06ae` |
| offline-arm64.tar.gz | `f9341fef36a5f8891ea267871783233f3810f1cc9e84c37945e7f66f2b34ad1a` |

### Qualification

The Go suite, MCP race tests, chart checks, API compatibility checks, 25 frontend unit tests and 176 browser tests passed. Native ARM64 and AMD64 builds passed. Release verification checked the image index, platform artifacts, attestations and published file hashes.

Kubelab Helm revision 80 ran on ARM64. Health and readiness returned 200. The scheduled verification Job succeeded with the published image digest. The rendered release matched RC26 after version and image substitution. Sampled Kubernetes permissions and pre-existing VM, disk and application claim identities were unchanged.

In the live browser an administrator opened a pending local disk, saw one placement notice and entered an AMD64 node. The node review appeared automatically. Binding still required explicit consent to the displayed scheduling toleration. A small synthetic QCOW2 reached CDI Succeeded on local SSD storage. The test covered upload and conversion, without a multi-gigabyte transfer, guest boot or a byte comparison.

The browser stopped an unscheduled guest, opened its run strategy directly in Settings and deleted the halted VM through a separate review. The independent DataVolume kept its identity. Temporary guests, claims and volumes were cleaned up. Only disposable test volumes had their reclaim policy changed for cleanup.

The live browser also verified Git destination settings and Flux ownership guidance. The RC26 exercise below used a synthetic secret and local CLI authentication for disposable Git commits. A user-issued token was not installed or tested.

### Rollback

Revert the linked Kubelab rollout to restore RC26 together with its image pin. Revoke any provisioned GitHub token and remove its manifest and resource entry separately if disconnecting. Rolling back Cluster Desk leaves Git changes, VM lifecycle actions and storage in their current state.

## Previous candidate · v1.5.0-rc.26

[RC26 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.26) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48031892483) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/8d12586d1a412a3d25f93567b93ae31a75af4b4b)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/ccd573da1fc8ba76c47da5b61837156da93adac9) shows disk actions on open and administration directly in VM Settings. It adds Flux ownership markers, reviewed GitHub commits and optional [sealed credentials](git-integration.md). New local uploads request filesystem storage with a single writer by default. [Main verification](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48031144090) covered both architectures and the API compatibility check.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:c28e40281026a1546f5fb8dc280a95eb9b22ee207530e11d0f73e437c17794b0` |
| amd64 | `sha256:7a3f405acd214b7e8103c9b044b14320b4d6e73b3fb3807423c4336bbcf47893` |
| arm64 | `sha256:626f8b6a42bedc5ea967c920d2ba94dbe67d81fd6820c53d74b5d551b81f7cf8` |
| cluster-desk-1.5.0-rc.26.tgz | `ae9b76df40f31da0a86b2a0e7ce5f77e4576f6e783fa86c13b41e370c8b17976` |
| cluster-desk-values.yaml | `c9a3da483e83a3f6a1393b427879d598ac8f26ca2dbb9853eda9e29bf378b257` |
| offline-amd64.tar.gz | `754833b64ec99dfc7783aebe0a41edeb644d90d496bab7669134a01e7c756b4d` |
| offline-arm64.tar.gz | `a5ea3e03247d7d57be52e8fc65479b7f63c9138dabf84891104d70caba4e1a91` |

### Qualification

The Go suite, MCP race tests, chart checks, compatibility checks, 25 frontend unit tests and 176 browser tests passed. The first native builds caught an outdated nested MCP dependency file. The release reran both architectures after correcting it.

Kubelab Helm revision 78 ran on ARM64. Health and readiness returned 200, the verification Job succeeded on the new digest and sampled permissions matched RC25. The live browser showed the masked Git field, both ownership icons, reviewed Flux navigation and direct disk actions. Stop and subsequent deletion worked on a disposable pending guest while its independent disk survived. A synthetic QCOW2 reached CDI Succeeded on AMD64 local storage. This did not exercise a multi-gigabyte transfer or verify guest boot.

An isolated Git exercise used the application change planner and commit requests with local GitHub CLI authentication. Flux applied a stop and a removal, retained the independent disk and decrypted two successive synthetic credentials. Temporary resources were removed. The deployment has no production token. Authentication using a user-issued fine-grained PAT remains unverified.

### Rollback

Revert the linked Kubelab rollout to restore RC25 together with its image pin. Revoke any provisioned GitHub token and remove its manifest and resource entry separately if disconnecting. Rolling back Cluster Desk leaves Git changes, VM lifecycle actions and storage in their current state.

## Previous candidate · v1.5.0-rc.25

[RC25 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.25) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48019886754) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/5a4a87e9eb4fb357d2cc82999819e98e630d66e0)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/72f7f5d0b1708b56beb74c569ec614b5cbc25e70) unifies VM actions and adds single-guest deletion review, compact interface addresses and tab-local removal checks. The API contract and permissions are unchanged. [Main CI](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/48019227707) and both native release jobs passed. GHCR initially returned a missing index immediately after the push. A retry of the publication job succeeded with the same index digest. Independent verification checked the multi-architecture index, provenance, chart, offline bundles and published file hashes.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:f85a8fbb493e242e93a77275b7d3bea12f0b7c5a4feebe507002d8477c397a97` |
| amd64 | `sha256:1da0169d9234569e83d2fd011717d416c437fbaf3a80a16114a9b79b20e19488` |
| arm64 | `sha256:fc9fef2487584e85529f9646bb51d9612a3b315bdbae2aa63dee8097fdd18543` |
| cluster-desk-1.5.0-rc.25.tgz | `e97f62e10a9da4ba3371287a3940149e17425ea584b5369a1147fbde0d30a360` |
| cluster-desk-values.yaml | `b330473ec45ffd95c8ee2f44fea5abddd4414541521d99777419fd98a8bab91f` |
| offline-amd64.tar.gz | `4cb16580b5ce0d019248593d50c5524b4d50069a1d6796eef7d2478234f9a891` |
| offline-arm64.tar.gz | `1d99efa43dffda0761bb663238381e8d254ad1924776432222b576e0b97f160a` |

### Interface checks

The release revision passed 25 UI unit tests and 173 Chromium browser tests. Ten focused VM checks also passed in Firefox and WebKit after fixing focus restoration. Coverage included 500 guests, the 50-selection limit, identical names in different namespaces, filtered targets, keyboard focus, dark mode, a 320 px touch viewport and uncertain gateway responses. A read-only check can resolve an unknown outcome without replaying deletion. Browser automation checked accessible names and keyboard paths. Physical touch devices and spoken screen reader output remain unverified.

### Kubelab

Flux applied Helm revision 76. The ARM64 deployment, probes, scheduled verification and authenticated ingress passed. The Activity claim, sampled permissions in four namespaces and pre-existing VM and DataVolume identities matched the baseline after cleanup.

The live browser blocked deletion of a running guest and opened a separate stop review, which was cancelled. A changed test VM revision invalidated confirmation. Deleting two stopped fixtures through the UI exercised both disk choices. The default retained the owned DataVolume and claim. Explicit removal deleted the second owned DataVolume and claim. An independent disk survived both operations. After remounting, both marker files matched their original SHA-256 values (prefixes `9817c95fd8cb` on the retained root disk and `b6199b76ea29` on the independent disk). Recent tasks observed both VM removals.

The storage check used disposable x86 local SSD volumes. We set the reclaim policy to Delete on the three temporary volumes for cleanup. All test VMs, claims and volumes were removed. The class default remains Retain. The initial Longhorn import pods landed on a host without its CSI driver. Those fixtures were removed. This run does not qualify Longhorn placement or guest boot. No existing guest was stopped or deleted.

The post-release workflow retries failed registry reads up to twice and verifies the raw index digest before signing. Its tests cover delayed visibility, persistent failure, incorrect digest and missing platform. This change applies to future tags.

Revert the linked Kubelab promotion to restore the RC24 chart and image together. Rolling back the application cannot recover a deleted VM or disk. Restore those resources from a verified backup.

## Previous candidate · v1.5.0-rc.24

[RC24 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.24) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47737556200) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/8569097c6f9e26d49b591512e889b3c8b3a89e69)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/b20d3a292fb08c990a9ecb77ef299ad2c2e6d1b6) gives the disk drawer controls distinct React keys and replaces the administrator namespace suggestions with a searchable list. Existing permission restrictions remain in place. This release has no storage migration.

[Main CI](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47737108095) and both native release jobs passed. Independent verification matched the published image, attestations and all four hosted files.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:99c3cea564b155e97afda47b9289eae5b37f999aaaeda0ba188fbc308f2d278c` |
| amd64 | `sha256:5b71083f1d7ad6784cb8f96146cf298cd3c999d6c76a04bc875d68c66ad9937b` |
| arm64 | `sha256:ee444c0f9bf92ed57b2e3d2f8d0a7f6583051a824ba674ba824586f83608b5fe` |
| cluster-desk-1.5.0-rc.24.tgz | `820a01b3eed9135745123956b2cda674a1a890aa51adbbc2b8437549e34c2e89` |
| cluster-desk-values.yaml | `28553eb12bed8e877471e606973f9991ad528a246f8a302193b120cca0ed5870` |
| offline-amd64.tar.gz | `664cba602f30bf9a9ef35810bdde81636e0f851c6fb7c27ff41d177cce2d54a2` |
| offline-arm64.tar.gz | `f48c1107c57f80060929c32c3444a61dcf8a58a6cf2670bb603e3702561197ba` |

Local checks passed all 25 UI unit tests and 165 browser tests. One service form timeout cleared on an isolated retry and a complete rerun. Focused Firefox checks and Chromium and WebKit touch checks passed. The native CI jobs ran Go race tests.

Flux reconciled Helm revision 74 on Kubelab. The ARM64 pod passed health and readiness checks. The Activity PVC, effective grants checked in four namespaces, VM identities and disk identities matched the baseline. The scheduled verification job succeeded with the new image.

Through the authenticated ingress, desktop and phone layouts supported browsing from `default`, filtering, keyboard selection and keeping the chosen file and capacity. The test used a synthetic QCOW2 header with a 189 GiB virtual size. No image transfer was attempted. The scoped VM form explained its locked namespace. A pending disk kept one storage toggle and its open review through three inventory refreshes. No live guest or disk changes were requested.

Revert the linked Kubelab promotion to restore the RC23 chart and image together.

## Previous candidate · v1.5.0-rc.23

[RC23 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.23) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47633778334) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/ba98974fe308f7b13be14b9eee4e60961a6d859b)

The [patch](https://github.com/zoom-jaredallen/cluster-desk/commit/b4d1e3ed511b926697eada8f9f7a0b2a4a52a168) places long DNS review values below their labels on phones. The regression test reproduced the crowded layout in RC22 and passed after the fix. Enrollment, provider scope, permissions and storage format are unchanged. See the [DNS guide](dns.md) and RC22 qualification below for the isolated controller tests.

[Main CI](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47633333774), native ARM64 and AMD64 release jobs and independent provenance verification passed. All four hosted files matched the release report.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:85391edefb1f1624f4ccfe38961717d93809244ed8143d024c894b5f0aa0fc6f` |
| amd64 | `sha256:6699c3e272199aae3e00a78a7bd3696c4e73d54c0020d91148586a0a698a8485` |
| arm64 | `sha256:c9deb221baa465c69bddaf9dba1e9d438ccc9f833c606c4099f208b0c2ce1640` |
| cluster-desk-1.5.0-rc.23.tgz | `4351ee02371048c691ec966d3a5592490929b2fe52bf838a2d98e504dd396e33` |
| cluster-desk-values.yaml | `2f3a4008e18ab2c2b9ebe1677114112a523107940e43d6858ea976aeca3107f1` |
| offline-amd64.tar.gz | `f185d03d47a4e4030585ce902e22fd0b536ca368f20d413bf3fd07f1f7df288e` |
| offline-arm64.tar.gz | `1e130a314c0c4d3b2e01afd1deb7ad79017d50929d9ad9bcd22a682cbb6e314b` |

Kubelab reconciled Helm revision 72. Authenticated browser checks exercised Git review at 1440 and 390 pixels and verified the corrected label layout. Pod, private and public resolver checks passed. A public name outside the allowlist was rejected. No test endpoint was published. The existing AD forwarding and kube-dns Service were preserved. Backup review, record comparison, permission comparison and scheduled verification passed. A single post-check RSS sample was 14.2 MiB under the 256 MiB limit.

Reverting the RC23 promotion restores the verified RC22 chart and image together. The DNS enrollment and admission policy stay in place.

## Previous candidate · v1.5.0-rc.22

[RC22 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.22) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47631812768) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/2078e278267833af736fd0ea49cc0f53d01fd903)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/e2428763121d37a226e936a8b83c33d510ea50de) passed [main CI](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47631450236) and the tagged workflow on native Linux ARM64 and AMD64. Independent verification checked the image, platform manifests, attestations and all four published file hashes against the workflow report.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:f82149bf3127ad7d8840df02b4ce4aa26ef0afccb75a521283fac8b02d8c2e90` |
| amd64 | `sha256:a457a19c42e66ecdb7f0fe2466bc121c0d4583216c6915c06862baa206891c0b` |
| arm64 | `sha256:e73a6131815b03bb7fae5afca13b63e63ca698d4dc097f002f909e735aa4788b` |
| cluster-desk-1.5.0-rc.22.tgz | `40454170219ec44914ec82215755a88aed42ce81d9ed6eb76c6fcbf2358e0fe5` |
| cluster-desk-values.yaml | `817cf287f496aa81de4ffdc610dfb388d86c82ba4186ae53de5113e302b0b521` |
| offline-amd64.tar.gz | `bb51083fd6a0561263d1de16ba9deb6cc1cc1631b5d4080010d952fdf5d07b56` |
| offline-arm64.tar.gz | `723ad40011835b97443b35192009ae02a1bcba5df7e73bf8bcca7c1095e2cae2` |

### DNS qualification

- The [DNS guide](dns.md) covers optional enrollment, resolver scope, permissions and recovery. Ten focused Chromium scenarios covered desktop and phone layouts, Git handoff, discovery, restricted inventory, conflicts and denied access.
- In disposable ARM64 K3s, stock CoreDNS served A, AAAA and CNAME records. A pod resolved the alias. Updates, removal, stale review rejection, ticket replay rejection and preservation of another zone and Kubernetes discovery passed. Projection and SOA refresh took time. Wait for the expected serial before treating a saved change as served.
- ExternalDNS 0.23.0 reconciled a real DNSEndpoint against an isolated webhook provider. Removing the source under upsert-only retained the provider record. No live provider writes, IAM expansion, LAN exposure or production failover exercise were part of this test.
- Kubelab applied the [endpoint admission policy](https://github.com/zoom-jaredallen/kubelab/commit/4baa186c424262608d79dfa2e8f7bb8817d7f40d) first. Server dry runs denied direct selected endpoints and allowed the Flux identity for both audiences. Only then did the controllers add the CRD source alongside their existing sources. Cluster Desk gained get and list on DNSEndpoints. All three destinations use reviewed Git handoff.
- Helm revision 70 used the verified digest. Authenticated API and desktop and mobile browser checks exercised inventory and change review without applying test records. Pod DNS, existing AD forwarding, Kubernetes discovery and representative private and public answers were checked. The pod zone stayed absent from the LAN resolver. Encrypted backup review and comparison preserved existing application records. The scheduled verification job completed.
- ARM64 executable size changed from 46.1 to 46.5 MiB and AMD64 from 49.2 to 49.7 MiB. Single Kubelab cAdvisor RSS samples were 15.2 and 14.6 MiB under the same 256 MiB limit. These snapshots reflect different process ages and request histories. They provide no peak or sustained load guarantee.

For rollback, freeze DNS edits and inventory provider records including retained TXT ownership. Revert the deployment pins together to RC21. Preserve the claim, recovery key and independent CoreDNS entries. Withdraw endpoint watches before removing admission protection. Reverting Git alone cannot restore provider data. Review any active pod records before removing their zone.

## Previous candidate · v1.5.0-rc.21

[RC21 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.21) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47616890140) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/681f40bd5732e63a12e90e7ad63f761bbdad766d)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/1f8cf3e17eefeff03be0ea0ba001a40b84ef9277) passed [main CI](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47616581039) and the tagged workflow on native Linux ARM64 and AMD64. Independent verification matched the signed provenance, chart, image platforms, offline archives and all four hosted file hashes.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:2938271ab32795a1467ebccc77b009e091b8165f59db8a04d0c4483fe921d518` |
| amd64 | `sha256:221400f57bc4fe0dc1eb6a438566e54b0fde517577786acb0415aee1d86229a2` |
| arm64 | `sha256:d1c57455bfe44908fa676e7380043a4c511704be9c348526c9f5283d8f9a07ba` |
| cluster-desk-1.5.0-rc.21.tgz | `6a6fad8c9781a24212a8482833e7bde01fb145df7b92f3c8aaaab8c82284e2b7` |
| cluster-desk-values.yaml | `5be6c76a57927754ff153aa7999958da8a2458e86b273ed44bb2855c26e61748` |
| offline-amd64.tar.gz | `59937f49bc8c8dc7e0cb0f8209bb16a9b5d576b2668bf8486dd13bca8c7ae25c` |
| offline-arm64.tar.gz | `f4350e6cb1b1cd5ed38da142ea319f3ceb83533de6012a9fe90278d4ddfac3c3` |

### Backup and restore qualification

- The published ARM64 image ran against a disposable TLS MinIO server with synthetic credentials and a 256 MiB application container limit. The administrator created an encrypted backup. Automatic verification succeeded, and the downloaded object matched the local file. Viewer requests were denied. After loss of the temporary application volume, the new process discovered the remote archive, restored the profile through the reviewed workflow and passed its database check.
- Kubelab reconciled Helm revision 68 on ARM64. The application image matched the verified index. Protected ingress, readiness, authenticated settings, mobile layout, archive review, integrity and the scheduled security group verification job passed. The claim, VM identities, certificate identities, effective grants and admission checks matched the baseline.
- We restored encrypted backups from before and after the upgrade into isolated databases. Both passed integrity checks. The newer archive preserved every original record. No restore ran against the live database. The protected recovery key and local schedule remain in place. Local backups run at 02:00 UTC with seven days of retention.
- Kubelab has no assigned off-cluster bucket or dedicated credentials. Remote uploads and periodic remote restore tests remain disabled there. See the [S3 and MinIO guide](s3-backups.md). Amazon S3 interoperability and large archives remain unqualified.
- For rollback, preserve the claim, archives and recovery key. Revert the paired chart and image pins to the [previous configuration](https://github.com/zoom-jaredallen/kubelab/tree/ccdb4449efa46a8abeb8529755642d782bd6bd5c). RC20 reads the same database schema and does not run the remote worker.

## Previous candidate · v1.5.0-rc.20

[RC20 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.20) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47594974745) · [Flux rollout](https://github.com/zoom-jaredallen/kubelab/commit/ccdb4449efa46a8abeb8529755642d782bd6bd5c)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/3b67f997c4cd0b39f42ef8153ab21f9566b01fa9) passed [main CI](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47594631445) and tag verification on native Linux ARM64 and AMD64. Independent verification matched provenance, chart rendering, image platforms, offline archives and all four hosted checksums.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:638ac9d7be2fe304a89990374e052ad7ac0aaacfcf8914b15f113543a2d4cee4` |
| amd64 | `sha256:e146bfba0f4d564ab95b7c60e2e49fbbb58bf121f4b505f8ae06e2d9665ec899` |
| arm64 | `sha256:1dd0c8b2d6d9ba3f4214b49113268f292bbdeb378d98f5ba2e47723ce2964627` |
| cluster-desk-1.5.0-rc.20.tgz | `7561d8f258c20c94f123b7dde5f50a477ddf65240ee35c4d33a56b67c0fd4c86` |
| cluster-desk-values.yaml | `16d62df2680db03a7a13f541bda0e04eba9a839216a128615de11e55a906b23c` |
| offline-amd64.tar.gz | `8f68e300b3d42c63ff7b4cbb1fdf6d74f4dbe67d92e5b0e6c426f1dead97c882` |
| offline-arm64.tar.gz | `56de2a0b69b9964e79f7e6a1c34f60fe1f9b85a7ab81071a5fa63e839f28434f` |

### Application storage qualification

- Local development checks covered Go race tests, the API and chart contracts, 22 web unit tests, 151 browser tests and the certificate platform test. A loopback process test closed the tab after submission and restarted the server during observation. The simulated Kubernetes endpoint received one write. The task reached Observed.
- A Linux ARM64 container exercised the store with a 256 MiB limit. An encrypted logical archive travelled between ARM64 and AMD64. Local AMD64 user-mode emulation failed under repeated writes. Native CI on both architectures passed the regression that writes 1,000 revisions, reopens the file and checks integrity. No emulator workaround ships. Raspberry Pi performance remains unmeasured.
- Kubelab used a single ARM64 writer at Helm revision 66. Flux [paused the writer](https://github.com/zoom-jaredallen/kubelab/commit/1abecdac0afb58dd5fef68ee3162b40c93c2ffba), then [pinned the release](https://github.com/zoom-jaredallen/kubelab/commit/0b166c70574fe516fab2b181b59015190aa3aa8f) before resuming. The existing claim retained its identity. A quiesced Longhorn snapshot and an independently encrypted copy of the legacy file preceded startup. All 323 imported records matched every original field, including request IDs. The source JSON remained unchanged.
- The protected web interface exercised preferences, integrity checks, backup creation, download and restore review. The configured daily 02:00 UTC backup ran and its downloaded archive decrypted successfully. Local retention is seven days. A damaged archive failed authentication. A separate process with an isolated Kubernetes endpoint restored a downloaded lab archive, created its safety copy and matched all restored records apart from refreshed configuration revisions.
- Two disposable guests on matching ARM64 and AMD64 nodes completed start, restart and stop through the installed application. All six outcomes reached Observed. Graphical and serial consoles connected on both. A replacement application pod retained the preference and task history. The original preference was restored. Ingress briefly returned HTTP 503 during the single-writer replacement. Both health endpoints and the authenticated session recovered. The short-lived guests had current readings but no historical samples during this run. Fixture cleanup, protected ingress, scheduled verification, workload identities, effective grants and admission checks passed.

See [application storage and recovery](application-storage.md). Backups cover application records only. Keep downloads off the application volume and store the key independently. For rollback use the [pre-migration coordinates](https://github.com/zoom-jaredallen/kubelab/tree/f61f80e94cba2363adbec5cc8e5a81f3d9441d91), preserve the database and key, and follow the downgrade guidance. RC19 cannot read later database records. Reverting only the last rollout commit leaves the application stopped.

## Previous candidate · v1.5.0-rc.19

[RC19 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.19) · [Native builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47572499628) · [Flux promotion](https://github.com/zoom-jaredallen/kubelab/commit/f61f80e94cba2363adbec5cc8e5a81f3d9441d91)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/332b641e28df263ec3fc44e20114de0f708d92c1) passed [main CI](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47572162903) and local `make verify-development`. The native Linux ARM64 and AMD64 tag jobs published the multi-architecture image and candidate files. Independent verification checked provenance, platform digests, chart rendering, offline archives and the hosted release hashes.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:b7269c00aed3d4b478bc8b5b876c018fabd9b3cd98a8bba78cee0e894505c55a` |
| amd64 | `sha256:03bffdaf0b542f78e26bd312790d71ea600f83154f5238ac165a945d98e31d86` |
| arm64 | `sha256:36a25e2cb063b5e4cbd6949f96817a8003cef0b7106a3b34eca29d7274d8611a` |
| cluster-desk-1.5.0-rc.19.tgz | `b0d7172ae3e285305ab2c713f2b537fcc78b58b7393fe6f359726172d58a00cd` |
| cluster-desk-values.yaml | `9842616215e1e435d9aaab59510c3644cb4b28ce78f47300430e11ce8e162f4e` |
| offline-amd64.tar.gz | `0dec5fecf167f11b11e964ff588cdb83a0ec95307a9f9f5822be249b4d5eed55` |
| offline-arm64.tar.gz | `84592a7d70b248196acb1adcd71357f0dc1fb635b9832b14cf900eb71696c01b` |

### VM workspace qualification

The [operator guide](vm-workspace.md) covers navigation, authorization, task semantics and monitoring dependencies. Tests cover grouping and saved views, 1,000-row inventory navigation, keyboard return, mobile layout, stale UIDs, permission denial, explicit console connection and observed restart across navigation and reload.

Both the local candidate workflow and the installed application were exercised against disposable ARM64 and AMD64 guests. Use separate temporary VM identities with the pinned CirrOS image from the virtualization fixtures. Start both through the reviewed toolbar, verify native placement, connect graphical and serial consoles, restart both and compare ready instance UIDs, then stop both and verify instance removal. Clean up the namespace by its original UID. No existing guest was restarted.

Kubelab reconciled Helm revision 62 on arm64. The scheduled verification job succeeded on the pinned release. The Activity volume, existing guest identities and states, certificate revisions, signer identities, effective grants and admission checks matched the baseline. Anonymous ingress still required authentication.

On 6 December 2026 in Kubelab, the following checks passed.

- The final local suite included 22 UI unit cases, 148 browser cases, a separate platform browser test, Go race tests and contract, chart and framework checks. Kubelab passed 14 deployment tests and server-side dry runs.
- The installed workspace opened all seven sections, the inspector and the phone layout. Graphical and serial streams connected and disconnected on both architectures. Both guests reached the observed state for start, restart and stop. Kubernetes confirmed new ready instance identities after restart and removal after stop.
- One additional guest referenced a missing PVC. Events identified the claim despite the generic scheduling condition. Another explicitly disabled graphics. The page omitted graphical access and a real serial connection succeeded. All temporary namespaces were removed.
- Read-only inspection of the three existing guests showed live interface evidence and a secondary network coverage warning. This check did not establish Multus policy enforcement. The short-lived launchers had current readings and no historical samples at first inspection. Each longer-running launcher returned two historical series with 121 samples each. Launcher measurements include pod overhead.
- The new app pod was ready with zero restarts. During single-replica replacement, three authenticated probes returned HTTP 503. The next HTTP 200 arrived 9.45 seconds after the first failed probe. Sampling every three seconds bounds the observation, so exact downtime is unknown.

Keep the tab open while submitting bulk operations. The recent power task list is scoped to a browser tab and can resume observation after navigation or reload. Unsent work cannot survive a reload. Check Activity and the current guest before repeating an uncertain request. This rollout did not migrate or restore existing workloads.

To recover, revert the [Kubelab promotion](https://github.com/zoom-jaredallen/kubelab/commit/f61f80e94cba2363adbec5cc8e5a81f3d9441d91), reconcile the application and operations Kustomizations and check the RC18 chart at `865dbd9b3414`, its pinned image, readiness and Activity volume. The upgrade adds no controller, RBAC grant or storage migration. Close active console sessions before replacing the single replica.

## Previous candidate · v1.5.0-rc.18

[RC18 release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.18) · [Signed builds](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47564900752) · [Flux promotion](https://github.com/zoom-jaredallen/kubelab/commit/caaa5f53fb98da3699f3769cb5bd483538ec23ec)

The [release commit](https://github.com/zoom-jaredallen/cluster-desk/commit/865dbd9b34145e42ee4c71e86a1e1e3328565734) passed the [main workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47564514665) and local `make verify-development`. Both native jobs and the tag publication succeeded. Independent verification matched the workflow report, image index, signed provenance, chart, pinned values, offline distributions and hosted asset hashes.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:74886915b0f4ab6f276e6f96ad2e77aef46a2e7ea16f10935e7901c73ae50712` |
| amd64 | `sha256:d984c00762f4fd7163afb99e575a9652ddd305786133045053e228a762147124` |
| arm64 | `sha256:2968ed69981507916bd69c8f0375a1feee229111f16e15f59cd2cc9a5a78109b` |
| cluster-desk-1.5.0-rc.18.tgz | `cf69e9ee487fbb300647660e27523f82b711160dd7c0fffe08ba5f5404c6d9f2` |
| cluster-desk-values.yaml | `654f336c56bab24fe30269e28abfef59e38a776cd2e2fcfb6404be070402c4d0` |
| offline-amd64.tar.gz | `29f8748f994fa430d44da0b047c11bd4fe65b4116141608790ee69504161bb22` |
| offline-arm64.tar.gz | `27f54fc8019772f921a50ec8d2a77b38ed2d97e8be4231ae3511396e618cc08c` |

Kubelab reconciled Helm revision 60 on arm64. The running image matched the verified release. The prepared signer settings mirror the existing admission policy. The Activity claim, effective grants, existing certificate revisions, signer identities and VM identities were unchanged after testing. The scheduled verification job completed on RC18.

The authenticated desktop and phone checks covered inventory, Health, History and iCalendar export. The public PEM matched the trusted leaf served by ingress. Controller health and log access worked. Private export remained disabled and its review was refused. The registered production signer stayed protected. No public ACME order or DNS change was made. The installation had no configured endpoint targets, so the ingress comparison ran independently.

In an isolated namespace, a disposable self-signed ClusterIssuer issued a wildcard and apex certificate after name cleanup, preflight and review. Renewal and rotation reached ready revisions 2 and 3 with new serials and public keys. The stored leaf matched its owned request. A Flux label on this fixture routed an edit to Git without issuing a write token or changing the spec. No Git change was submitted. Retirement retained the TLS Secret until namespace cleanup. The temporary signer and namespace were removed.

The single-replica replacement briefly interrupted access. Three-second sampling saw two intervals of HTTP 503 within a roughly 26-second window before sustained HTTP 200. Anonymous access still returned 401. All 14 Kubelab application configuration tests passed after correcting stale expectations for Flux, scope and Service permissions. Effective grant comparisons ignore verb order.

See the [mixed-host qualification and limitations](certificate-workspace-qualification.md). To restore RC17, revert the [promotion commit](https://github.com/zoom-jaredallen/kubelab/commit/caaa5f53fb98da3699f3769cb5bd483538ec23ec) in Kubelab and reconcile the source, application and operations Kustomizations. Keep the independent admission policy, public export grants and Activity claim. Confirm the chart returns to `1.5.0-rc.17+c9d6a05db718` and verify readiness, authentication and the retained data.

## Previous candidate · v1.5.0-rc.17

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.17) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47506861985) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/b078b5c4e8932ed8e4540cda12831ad319136fb1)

The [certificate administration release](https://github.com/zoom-jaredallen/cluster-desk/commit/c9d6a05db7189b775e500231d32fd0b12d407e14) passed the [main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47506539749), native tag workflow and local development suite. The suite included both Go race suites, 16 web unit checks, 141 browser scenarios and the separate platform browser check. The compatibility comparison found no breaking REST changes against RC16. Independent provenance and file checks matched the release workflow and hosted assets.

| Artifact | Digest or SHA-256 |
| --- | --- |
| Multi-architecture index | `sha256:8649ad932420aced6c562489239ca642d0a373869f2d39689b2128691916a9cf` |
| amd64 | `sha256:ebdf72c1f5b5428ba5eb02cf136ec97a589f39f1018773770134e7268d24f587` |
| arm64 | `sha256:d5b8017fc11835d788da073e1ee8092275d69ce5fb34a10daa6721452bab7c98` |
| cluster-desk-1.5.0-rc.17.tgz | `81c92214b65f4d761d0ec17c008912de5ef85b38fdb789dc5727d9979482961e` |
| cluster-desk-values.yaml | `c8ce32842082125f7abda41bb8b2332510c0a3c3e7595725deb03b15438cd65d` |
| offline-amd64.tar.gz | `3369f2fc2a04807176aa3e2e96abfc37da183432202bccea645bbc9ccf0bcad5` |
| offline-arm64.tar.gz | `357446b0895ce5dcd37f71c76d6346475e588f5bcca2fc361b876c849201e1c3` |

The [lab report](certificate-qualification.md) separates pre-release ARM64 and AMD64 application checks from disposable K3s controller recovery. The [signer policy](https://github.com/zoom-jaredallen/kubelab/commit/e3acbadddd5ede6d8ad995f7e4ae54c4a998e23a) preceded the operations binding. Public downloads require a namespace grant. Private export, CA issuance, credential editing and manual decisions remain disabled in Kubelab.

### Kubelab

Flux applied the chart and operations grants at the pinned GitOps revision. Helm briefly reconciled the new values with the previous chart at revision 57. Revision 58 converged on RC17. The ARM64 serving pod on `radxa-cm5-5` matched the verified index with zero restarts. Both Flux layers reported Ready. Scheduled verification Job `cluster-desk-verification-29941090` succeeded with the same digest. A single sample measured 11m CPU and 14 MiB of memory. All seven nodes were Ready. The Activity claim and volume, three running VM instance identities and all 28 original certificate identities, revisions and expiration dates matched the baseline.

Traefik rejected anonymous access. Authenticated health and readiness returned 200. The operator inspected the directory, controller health and scoped logs. The browser downloaded the exact trusted leaf served by the ingress. The renewal calendar fit desktop and phone widths and exported iCalendar after selecting a window containing renewals. A private bundle review was refused. Admission dry runs accepted an independent console issuer and rejected external, Flux-labelled and protected-name fixtures. The service account lacked signer approval, request decision and ClusterRoleBinding creation grants.

Through the authenticated application API a disposable SelfSigned ClusterIssuer issued a leaf, renewed it with changed certificate bytes and retired both resources. The TLS Secret survived until test namespace removal. A separate [Route 53 staging trial](certificate-qualification.md#rc17-route-53-staging) verified DNS-01 with two names, including a wildcard. Neither trial replaced the live serving certificate.

### Recovery

Remove the new operations grant and verify pruning before withdrawing its admission policy. Restore the RC16 chart, image and values from Kubelab revision `4a307c719023664448620f3df8ca58de4a7c1d28`. Reconcile and verify the original Activity claim, ingress and controller health. Retain issued resources. A console rollback does not revoke certificates. See the [administration guide](certificates.md) and [export prerequisites](certificate-exports.md).

## Previous candidate · v1.5.0-rc.16

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.16) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47497888632) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/4a307c719023664448620f3df8ca58de4a7c1d28)

The [extensions and automation](development/extensions.md) candidate is [33f227cd](https://github.com/zoom-jaredallen/cluster-desk/commit/33f227cdc4c94ef4c61bd1acf353cea818ec98b2). The [main checks](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47497557594) and the tagged native jobs passed. Independent verification matched both architecture manifests, the index and all four hosted artifacts to the workflow and commit.

| Artifact | Digest or SHA-256 |
| --- | --- |
| OCI index | `sha256:e7ed1588cd5fd4cf97757364dff45d4b01d21513c92708ae3039e810197db9e5` |
| linux/arm64 | `sha256:70a001651ddc6c59b224c37b258086e65e7977bbf075d55ac79e81dc345efcfb` |
| linux/amd64 | `sha256:ef103d81120a393dce00321d293b65d6338333f2a83b42fc38e5a8080796956b` |
| cluster-desk-1.5.0-rc.16.tgz | `e83593c90c11c9dd14c5d9e9d1fa455be802b23583cf77458678130f130177b3` |
| cluster-desk-values.yaml | `7b366144476b6969f1fe099ab932988e30bcbfdc8fd83188f1db85629a21e38e` |
| offline-amd64.tar.gz | `5ee9ef9393d3c9d58ff454f0258af353d9d28880b759c7fa25c050ff4a030629` |
| offline-arm64.tar.gz | `026e36d2132faeefe74f0ff43c56dcde74fb48591b178e8b12f008a042ce61f4` |

Before upgrading, check the [viewer migration steps](modules.md#before-upgrading). Installations older than RC15 should also review the request authorization advisory in the RC15 record below.

### Qualification

- `make verify-development` passed on the tagged source, including both Go race suites, vet, generation, module and chart checks, 16 frontend unit tests and 133 Chromium scenarios. Both Go module trees verified and stayed tidy. The contract comparison against `2dd2a98` reported no breaking API changes. Deployed unsigned v1 directories require migration or explicit compatibility opt-in.
- Independent review caught case-insensitive projection, implicit legacy status reads, long object names, stale downloads, rollout refresh and disabled removal guidance. Regressions covered exact-case JSON keys, unrelated types, the complete projection vocabulary, legacy permission changes, 253-character object pagination and managed role changes during review. The follow-up review cleared the findings.
- Browser checks used the lab service account through a local server to exercise Marketplace, rollback, resource navigation and Activity at widths of 390, 720 and 1440 pixels. Both downloads matched the expected snapshot at every width. Expanded history now uses the whole row. The Go MCP adapter discovered the signed viewer, checked both resource permissions, read the Ready Git source and rejected all three tools outside the configured namespace. The two-identity HTTPS/OAuth test used fixtures.
- The [isolated trial](development/extensions.md#repeat-the-release-trial) ran with the verified chart and digest. Each host loaded a trust-only snapshot, installed 1.0.0, upgraded to 1.1.0, restored Helm revision 2 and removed the last viewer. The reviewed rollback files matched the original export. Each loaded hash matched the proposed revision. On each host the service account, Role and binding UIDs remained stable. The viewer could read its namespace, received a denial outside it and could no longer read through the removed route. Tampered input, stale revisions and direct viewer review were rejected.
- The trial hashed the suspended Git and OCI source UIDs and specs together with an independent ConfigMap UID and data. Each digest matched at all five stages. All three temporary namespaces were removed by UID. The trial measured Kubernetes object retention. The live rollout separately checked the existing activity PVC.

| Trial host | Architecture | Unchanged fixture SHA-256 |
| --- | --- | --- |
| k3svmhost1 | AMD64 | `7f8af9f4f21426cc599933eb40fd9feb5aad34c7d409796fe878b81c14c1126c` |
| radxa-cm5-4 | ARM64 | `b62306666a3ce5df643fbe316e70e7d83cca771d93e1d6143ec9e9177ed065bd` |
| radxa-cm5-6 | ARM64 | `36257e990e5dc8ae5407f6631da3f1016edc3b16662a40c27b0ab109e7b72729` |

Node 6 briefly reported NotReady and a probe timed out. Kubelet statistics were intermittently unavailable. Its trial recovered and completed. Node 4 independently passed the same steps with an explicit hostname selector. Kubelab now gives the console Deployment a soft preference for other hosts. Node 6 stays eligible.

In the deployed Marketplace, the administrator saw Flux sources 1.1.0 as enabled and verified. The server loaded revision `bfaf7ad813b407ecb370137b8289e07421fa851e9ec4a8ad856a61d22a9b2f60`. Previewing 1.0.0 showed the removal of the OCIRepository list permission from the viewer and offered both GitOps downloads. Activity recorded the review. The installed viewer still showed the live Cluster Desk GitRepository as Ready. The deployment reused existing Flux read permissions.

### Kubelab

The application pin landed in `7224dec43981390d12880f616c6689105b7d6c10`. Flux applied the signed viewer configuration at `4a307c719023664448620f3df8ca58de4a7c1d28`. Helm revision 56 ran on ARM64 host `radxa-cm5-5` with zero restarts at verification. Both Flux layers reconciled. The serving pod matched the verified image and the original activity volume remained bound. Health and readiness returned 200 and anonymous ingress returned 401. The seven original nodes were Ready and all three running VMI identities matched the baseline. Scheduled verification Job `cluster-desk-verification-29940990` succeeded. A point sample measured 5m CPU and 11Mi memory. The compressed initial scripts totalled 176,648 bytes, up 849 bytes from RC15.

### Offline tooling

The published archives contain the native binaries. For disconnected viewer authoring, stage the schema and public examples from the tagged source using the [offline instructions](offline.md). The packaging fix on main includes those files for subsequent builds. Repacking both architectures locally reproduced the viewer files byte for byte and preserved each image, tools archive, SPDX inventory and installation values. The table above identifies the original attested archives.

### Recovery and limits

Review exports require local write access or a cluster-wide managed administrator. Only one viewer signing key is active at a time. The lab uses the two-version snapshot key. Custom publishing needs an operator-controlled signer. The MCP adapter reads bounded current inventory and requires a separate stdio or OAuth setup. Git authorizes changes. A viewer removal retains controller data and independent grants. This trial covers declarative viewers on mixed K3s with Flux. Controller upgrades and constrained Raspberry Pi performance need separate qualification.

To undo the rollout, revert the viewer references and reconcile RC16 first. Then restore the previous application pin from Kubelab `24c19b0d099c20b1f63188f44ad7e6d9b27ec3bd`, chart commit `8b7b82e3d9f45385c57714407a5e251c7e636f60` and index `sha256:0b14294b504ace6b8b5c256ad3ad31a0e833c985dfb4e2d3f333ddab461ecf29`. Verify readiness, activity history and existing workloads. See [migration and recovery](modules.md).

## Previous candidate · v1.5.0-rc.15

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.15) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47493283293) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/24c19b0d099c20b1f63188f44ad7e6d9b27ec3bd)

The [advanced virtualization](development/advanced-virtualization.md) candidate is [8b7b82e3](https://github.com/zoom-jaredallen/cluster-desk/commit/8b7b82e3d9f45385c57714407a5e251c7e636f60). Both architectures passed on [main](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47492989270) and on the release tag. Independent verification matched the GitHub workflow, OCI index, architecture manifests, attestations, rendered chart and offline metadata. All four hosted assets matched their checksums.

**Upgrade advisory.** Earlier builds could dispatch a request under the wrong application permission check. RC15 requires the registered method before entering a protected handler. This applies to existing installations, including managed deployments. Restrict access to older builds and review the underlying service account permissions.

| Artifact | Digest or SHA-256 |
| --- | --- |
| OCI index | `sha256:0b14294b504ace6b8b5c256ad3ad31a0e833c985dfb4e2d3f333ddab461ecf29` |
| linux/arm64 | `sha256:248e5be9b4a4ff500e34b02a1dd82001abff08583ba5cb380583dfabcd1585a3` |
| linux/amd64 | `sha256:ab2f04f0ad7775d596adef198ea1dc10d90d39bba0e32fd63469dc895f98e047` |
| cluster-desk-1.5.0-rc.15.tgz | `77b49f5681ec2ab58034a4569fafc6b379abbb57a8b1dad447a75bb4d239d48b` |
| cluster-desk-values.yaml | `21a17683a45d5cf92646278deac33be2d04ae7b0cd0aa4f18794cd6dd434f5ce` |
| offline-amd64.tar.gz | `a7ecc92129190c87022479a918844da654b1ccb760beb22e6b6bb7fa12f5923a` |
| offline-arm64.tar.gz | `7efb424496e900f3f271146b426ac66483c67d5a382f20952f4e8f03c1b21d4d` |

### Verification

- The full development suite passed at `8b7b82e3d9f45385c57714407a5e251c7e636f60`, including Go and MCP race tests, vet, generated contracts, chart checks, Python fixtures and 121 Chromium journeys. The API compatibility check against RC14 found no breaking change. Both Go module trees verified and needed no tidy changes. The pinned KubeVirt and Kubernetes clients are unchanged. No additional application grant, controller or background inventory process is required.
- Reviewed placement, migration and recovery against real inventory at 390 and 1440 pixels. A compact table could scroll the drawer header out of view. The regression checks that the close control remains in place. Impeccable reported no findings on the changed UI sources. Initial compressed JavaScript measured 175,799 bytes, up from 173,613 in RC14. The deployed pod used 12m CPU and 21 MiB during verification and 2m CPU and 19 MiB after guest testing. These are individual samples. Raspberry Pi performance remains unmeasured.
- Independent review led to regressions for exact HTTP method dispatch, stale rollback identity and management changes, non-ready CSI evidence under restricted permissions, stale migration outcomes and empty fixture grants. Follow-up review found no remaining release blocker. KubeVirt still resolves some references by name after admission. Avoid concurrent changes during restore.

### Kubelab

Flux applied `24c19b0d099c20b1f63188f44ad7e6d9b27ec3bd`. Helm revision 53 ran on arm64 using the verified image. Both Flux layers, deployment readiness, retained activity volume, protected ingress and scheduled check `cluster-desk-verification-29940930` were verified. Through the authenticated operator interface I opened the captured disk evidence, verified a ready CSI disk and two configuration references, followed a pool member to the intended VM, checked migration exclusions and reconnected its serial console to the same instance. Open console links from the application. A separate cross-site navigation was refused. Helm briefly recorded a superseded RC14 revision 52 while the source advanced. The single-replica replacement had a short availability gap.

- **Pool placement.** K3s ran KubeVirt 1.9.1 across six ARM64 nodes and one AMD64 host. Two ARM64 members landed on separate CPU Manager hosts. Both AMD64 members shared the only matching host. Opposite-architecture readers reached both distinct guest boot IDs through TCP and UDP ClusterIP services. Separate application-created pools on each architecture paused, resumed and scaled from zero to two. Placement matched the observed VM and instance UIDs, readiness and host names. Stale pool reads failed closed. A Kubernetes Ready condition alone cannot establish guest login readiness.
- **Migration.** A dedicated one-vCPU ARM64 CirrOS guest moved from node 6 to 5 and back with unchanged instance and Linux boot IDs. Both directions rejected a stale target UID and an AMD64 target. The app reported transfer progress and completion. Serial and VNC reconnected on both hosts. Earlier RK3588 failures still matter. Two successful moves on one guest do not qualify every core pairing, persistent disk migration, cancellation under load or a second AMD64 destination.
- **Recovery.** A stopped ARM64 VM had one Longhorn filesystem data disk plus a container image and cloud-init reference. The report identified one ready CSI disk and both configuration references. A stale snapshot selection was refused. After changing the original, the independently restored claim matched the entire pre-snapshot disk image at `12af20dcf1e87120e64540efdb72ad4e88d8a5ea2ad87f3d259c06265b5f5d0b`. The original retained `af9618e8a50a61f59deff4bbb657254ca4e5a545bd10637bc0a89ec6955be619`. The copy booted and a restarted source rejected its old console identity. The AMD64 node had no Longhorn CSI registration. The initial AMD64 disk trial was removed. The harness now sets the architecture explicitly and checks for a matching CSI host before allocating storage.
- **Hardware and hotplug.** An isolated ARM64 trial verified dedicated instance type admission, rejected a stale selection, applied reviewed hardware and template changes, attached a live Longhorn disk, observed its device, detached it and retained the PVC identity. This checks device presentation. The fixture had no running guest agent or filesystem I/O proof on the hotplugged device. The [test-only follow-up](https://github.com/zoom-jaredallen/cluster-desk/commit/77f460d) carries dedicated CPU mode into the fixture's instance type. All 68 Python fixture tests passed after the change.
- **Capacity.** The separately authorised [Onyx placement change](https://github.com/zoom-jaredallen/kubelab/commit/9900105f028e081ec9724be285a73a4f53f84388) moved the monitoring worker from node 5 to node 4. The replacement was ready before the original started terminating. Required affinity keeps this worker off CPU Manager hosts. After testing, nodes 5 and 6 had 1,029m and 1,239m of unrequested CPU respectively. Other workloads can still consume that capacity.
- **Signed release.** A temporary ingress-denied installation on the same lab exercised bearer-token access. HEAD returned 405 on recovery, snapshot review and runtime. The recovery trial first observed missing CSI permissions, then used exact named snapshot and content reads. It rejected stale and occupied destinations, checked distinct claims and historical markers for both copies, rolled the stopped original back in place, verified the restored marker and removed the reviewed snapshot. No new grants were needed in the managed lab installation.
- **Console limits.** Serial output and two independent graphical frames were verified on both architectures. The ARM64 CirrOS graphical display reported inactive video even with a working VNC connection. Use serial for this image. Plain CirrOS pool members without a configuration disk took roughly 16 minutes to reach login while guest discovery retried. The AMD64 serial trace showed 20 failed requests and no data source. Seeded fixtures reached usable guest services much sooner. Use a guest readiness probe when publishing traffic.
- **Cleanup.** Both application-created pools scaled back to zero. The disposable namespaces, test grants, trial volumes and snapshot contents were removed. Two empty Longhorn backup catalog entries were removed after checking their identities, zero stored bytes and absence of backups. The three original running guests retained their instance UIDs. All seven nodes remained Ready.

### Recovery

Prefer a forward fix. If a downgrade is unavoidable, first restrict ingress and write access because RC14 lacks the method guard. Revert only the Cluster Desk GitOps change to restore chart source `303e98eae7ca604f0ea758a309e613146753694b` and image `ghcr.io/zoom-jaredallen/cluster-desk@sha256:cfc8da253ac4a0b493678241a2588a6d5d335850bec3f1ed58a3aa9e73b1db0a` together. Reconcile and repeat health, identity and access checks. Downgrading leaves guest changes, restores and the separately approved Onyx placement intact.

## Previous candidate · v1.5.0-rc.14

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.14) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47485208518) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/cc5460b3da925f708957c88dfdd114ce2891b74e)

The [delivery and observability](observability.md) candidate is `303e98eae7ca604f0ea758a309e613146753694b`. Both native jobs passed on [main](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47484722956) and the release tag. Independent verification matched the release attestations and artifacts to the reviewed commit, the multi-architecture image and the hosted checksums. Flux pins the chart source and `ghcr.io/zoom-jaredallen/cluster-desk@sha256:cfc8da253ac4a0b493678241a2588a6d5d335850bec3f1ed58a3aa9e73b1db0a`.

| Artifact | Digest or SHA-256 |
| --- | --- |
| linux/arm64 | `sha256:1b3f60e3e68f143ed9d1035b32f704778475fa1e092f6fc7ba087fd29e6fea6f` |
| linux/amd64 | `sha256:7b5246bd121b6fd036e7f829ecdb810992221681b5063139b53f4cdd0197ce6a` |
| cluster-desk-1.5.0-rc.14.tgz | `a944ed7725b434809ce34e6696582ff5dc62147342ac56f9409ecfd8bd88299a` |
| cluster-desk-values.yaml | `1c583a4d15bd0338a4e6689d28946d4b32e40730373987a2ab4115ba4215ac38` |
| offline-amd64.tar.gz | `c773e2ab2dfe0468b9223d078a6d2ccc489fed88b19f69e310fa9ce283dc0d8f` |
| offline-arm64.tar.gz | `7a9c26d00f485cdffc436a46e15c0c59a2ec0be0d76ae38091b900a8de3bbcdc` |

### Local checks

- `make verify-development` passed, including Go race tests, MCP, chart checks and 115 Chromium scenarios. OpenAPI comparison with `707e2b6` found no breaking changes. Both Go module trees verified.
- Reviewed GitOps inventory, Helm detail, drift inventory, manifest comparison, logs and history at 1440 and 390 pixels. Fixed detail spacing and consolidated navigation. The compressed initial JavaScript measured 173613 bytes, compared with 172422 for RC13.
- In isolated K3s, admission accepted ordinary timestamps and rejected unrelated changes, including inline Helm values. Tested remote targets, pending requests and dormant force/reset collisions. Repeated positive and negative server dry runs in Kubelab for a Kustomization, HelmRelease and GitRepository under the deployed service account.

### Mixed lab

- The [disposable trial](observability.md#disposable-qualification) changed one Deployment revision history limit. The candidate detected both the field difference and changed fingerprint. A reviewed reconciliation restored the field and fingerprint. The controller acknowledged the exact timestamp. Stale requests were refused.
- Checked Helm release history and revision evidence on the real installation. Found the synthetic marker in Kubernetes and Loki. Verified CPU and memory history for the trial pod. Cluster, node and namespace queries returned data in all four windows. The seven-day window included gaps where the provider had no samples.
- During the rollout Helm recorded a superseded RC13 revision 50 before deploying RC14 as revision 51 on ARM64. Both Flux layers became Ready on the pinned lab commit. Metrics Server supplied a reading after its first scrape. The signed-in operator reviewed and submitted a second trial request through the deployed interface. Flux acknowledged its exact timestamp. The operator saw two matching fields, live and archived markers, pod CPU and memory samples and matching desired, attempted and applied Helm revisions. Health and readiness returned 200, anonymous ingress returned 401 and scheduled verification Job `cluster-desk-verification-29940835` succeeded. The job checks its own configured targets.
- Removed the trial namespace after identity checks. Preserved seven node identities and scheduling states, three running guest identities and the activity volume. One post-rollout sample measured 6 millicores and 13 MiB of memory. This is a point observation.

### Limits and recovery

Inventory is paged. Unsupported, out-of-scope and remote objects do not count as matches. Comparison covers selected fields in a supplied manifest or a tab-local fingerprint. There is no continuous Git renderer, new alert dispatcher or telemetry store. Helm diagnostics read Flux status and exclude release Secrets. Provider access requires trusted scope and single-cluster data. Direct remote reconciliation is disabled. Review source consumers because a source refresh can still affect other destinations.

Withdraw the incremental delivery binding, remove the narrow Helm exception while retaining installer protections and disable the new chart settings. Restore RC13 chart commit `e15e59527ab312d0dae3e58507c94b220d990890` with `ghcr.io/zoom-jaredallen/cluster-desk@sha256:1905b2a97513f882b6e7ffe1c1fe03f1dfc1ab19bb3f988f2708fb8973af3369`. Confirm both Flux layers, admission, health and the scheduled job. Reverting the console cannot reverse changes already applied by a controller.

## Previous candidate · v1.5.0-rc.13

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.13) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47480794283) · [Flux commit](https://github.com/zoom-jaredallen/kubelab/commit/b83fa523a835a218e3d33db47c8bf9056f60ed83)

The cluster operations candidate is `e15e59527ab312d0dae3e58507c94b220d990890`. Independent checks matched the release artifacts and attestations to this commit, verified the image index and checked the published asset hashes. The GitOps source pins that commit and the workload pins `ghcr.io/zoom-jaredallen/cluster-desk@sha256:1905b2a97513f882b6e7ffe1c1fe03f1dfc1ab19bb3f988f2708fb8973af3369`.

| Platform | Image digest |
| --- | --- |
| linux/arm64 | `sha256:22c5262e9ead35574ec67cadfd293b52f66c0b6467f7f5d2354a3e6071e00af6` |
| linux/amd64 | `sha256:7d55a85a37905ca0f167777eb828ab6742b57c43583d1b4a685ccf9d9ab7e10a` |

### Published files

| Artifact | SHA-256 |
| --- | --- |
| `cluster-desk-1.5.0-rc.13.tgz` | `4577a3589c92ef7d45de92accc77e14d9e8e6d186849333c190f308021f6902f` |
| `cluster-desk-values.yaml` | `c47afacc9042811ef3de9c4d0c8b23062f761299c278b31437b634ca29a23265` |
| `offline-amd64.tar.gz` | `3aa7a8c4c2cd21a45c47081f9d90dd809f7197aecdad8d37f33b3bdeacd6a822` |
| `offline-arm64.tar.gz` | `dee5d66dd9a2df8b2424482bef36c0abf3139f909592ced755f200ed49ba1da5` |

### Local checks

- `make verify-development` passed, including Go race tests, the MCP integration, contract regeneration, chart checks and 109 Chromium tests. OpenAPI comparison against `3586015` found no structural break. **Behavior change** — legacy workload restart and rollback requests return 409. [Migrate clients](rollouts.md#api-migration).
- Tested search over 500 nodes, keyboard confirmation, stale admission and scoped reads. Inspected scheduling, policy and recovery views at 1440 and 390 pixels. The initial compressed JS measured 172,422 bytes versus 169,845 in RC12.
- A disposable ARM64 K3s v1.34.13+k3s1 node passed cordon, uncordon and replay rejection. Admission refused unrelated node metadata and taint edits. A Flux-labeled namespace admitted an independent quota, then rejected it after explicit protection.

The server uses the existing Kubernetes client-go transport and the matching official `k8s.io/component-helpers` v0.34.3 package for pod requests and required node affinity. The workspaces load on demand.

### Mixed lab

The [qualification harness](cluster-operations.md#qualification) used the candidate on loopback with the deployed Kubernetes service account impersonated for application calls. Fixture setup and independent checks used the lab coordinator. Six ARM64 and one AMD64 nodes were available.

- Verified LimitRange defaulting, quota rejection on a second pod, successful admission after increasing the budget, and reviewed removal of both policies.
- Deliberately missed a Deployment progress deadline, restored the chosen ReplicaSet template and verified a replacement pod on restart. StatefulSet and single-node DaemonSet restarts each produced a ready replacement. The latter exposed Kubernetes' template-generation increment. A regression test checks the permitted increment and rejection of unrelated edits.
- A pending ARM64 pod exposed insufficient CPU, the AMD64 architecture mismatch and actual scheduler evidence. The healthy replica's disruption budget reported zero voluntary disruptions. No live node was cordoned or drained.
- Flux held the grant layer while admission health evaluation was invalid. Corrected the expression, verified both layers and checked positive and negative server dry runs under the application identity. Existing grants must be withdrawn before removing protections.
- Helm revision 49 ran on ARM64 with zero restarts at verification. The administrator has reviewed node scheduling enabled in Kubelab. The chart defaults to disabled. The authenticated operator saw placement evidence, reviewed and cancelled a quota with no persisted object, and restarted the disposable Deployment. Kubernetes observed the desired generation and a new ready pod UID. Health and readiness returned 200, anonymous ingress returned 401, and the scheduled verification Job `cluster-desk-verification-29940780` succeeded. Job success alone does not establish new network enforcement coverage.
- All disposable namespaces were removed after identity checks. Seven node identities and scheduling states, three running guest identities and the activity volume were preserved. A single post-rollout sample was 6m CPU and 14Mi memory, compared with 7m CPU and 15Mi before. These samples do not establish peak usage or a Raspberry Pi performance budget.

### Recovery and limits

Withdraw the operations grants through Git before removing admission guards. Disable node maintenance and restore RC12 chart commit `27db9421967c8cd12eb1abbb37500eac5d727ff1` with image `ghcr.io/zoom-jaredallen/cluster-desk@sha256:f8139316bb058123ef7a66f77ba6c34e0b75a5a5e046c7e3820b4edde1bb4d18`. Check both Flux layers and the Helm rollout. Review persistent Kubernetes changes separately. No live downgrade was performed. Placement checks cannot predict every scheduler plugin. Only Deployment rollback is available. See [operations](cluster-operations.md).

## Previous candidate · v1.5.0-rc.12

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.12) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47476103377) · [Lab results](candidate-qualification.md)

Commit `27db9421967c8cd12eb1abbb37500eac5d727ff1` adds storage administration, CSI recovery and optional Longhorn diagnostics. Independent verification matched the native workflow report, provenance and all four hosted asset digests.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:f8139316bb058123ef7a66f77ba6c34e0b75a5a5e046c7e3820b4edde1bb4d18` |
| amd64 | `sha256:67427e6da471c5ead9cb85e3a7cd5dc41d9d47342776aeba059e591f4e5ef25d` |
| arm64 | `sha256:6cb959389ee2163ba22a19c18b596e114b6e2704765499f407f16bb3136a4226` |
| cluster-desk-1.5.0-rc.12.tgz | `83d4cd5396c71aafa2e4bacdb59ca23787dc2d078d54d56017922ad367cd94e8` |
| cluster-desk-values.yaml | `e3ce020efbc3426f9d98f8e9f473c811f039957c285ab2f224bebcd6f281b626` |
| offline-amd64.tar.gz | `976a0db65146a9c8d2316808a6fab208ce9279a82739dfdc80a7724b7be41f87` |
| offline-arm64.tar.gz | `73682b7f958fe6d7623092d9e2e741bb19673f01fbea665f1c47e99972d401a4` |

## Previous candidate · v1.5.0-rc.11

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.11) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47471136390) · [Lab results](candidate-qualification.md)

Commit `c952970b8c1f0597d89517552d7c50dbf62b4ce8` adds workload Services, certificate issuance and standard Ingress. Independent verification matched the native workflow report, image provenance and all four hosted asset digests.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:61a08f2eb49453e4ed8ae7134a6faa28d45e35c35216d12b9c7d746246759773` |
| amd64 | `sha256:7dc382520db6ab47aed51f2450cb5ddebd4e65b36aa1ad1b22161353e26d5499` |
| arm64 | `sha256:01a21f8a22fff3e976b7fb980164574a5752602ee8213a30f9010f53269233ea` |
| cluster-desk-1.5.0-rc.11.tgz | `a7035945a55b278b889dbc6c469ba142d6c7f7ad2b08c9f7d4cab93fd0373721` |
| cluster-desk-values.yaml | `78f77161b0dcc2956ab5003d10f1b5fd4adf9cfb80147444fa61dfac10227fc9` |
| offline-amd64.tar.gz | `0c6c085449644ceb83aa112d9480d5c6606b028db64925a4f77e9304bf7d88cd` |
| offline-arm64.tar.gz | `7a2daeb7374e5052de3edb7a9fe3c1d83504f45c57f4bdb766e4c2a918ccf3b4` |

## Previous candidate · v1.5.0-rc.10

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.10) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47433335614) · [Lab results](candidate-qualification.md)

Commit `6188d5b75288286dedd8fa4077cfe362583359e2` adds VM and pool load balancing. Native ARM64 and AMD64 jobs and contract checks passed. Independent verification matched the workflow report and the published hashes of all four files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:bcaa8a260c935a27b4241b23dc1d6f8c9efdbd1e08be6488fed61b4c4944c78b` |
| amd64 | `sha256:496b013635781f847faacfcb4103236cc88c93405ec412be7ce22fdfd1662c5f` |
| arm64 | `sha256:d6c2d95ecce137db095ea70684e96383a69e10bc33e09daf8c92f3ac732782e4` |
| cluster-desk-1.5.0-rc.10.tgz | `42fce3acd9f6612ff5a1a0f8dcd0cae857c8c2eb8bcc4baccd2bbc27860ed31c` |
| cluster-desk-values.yaml | `cb4868abcf53615d0b30c1b4707258a67e28bf000387279970201deaad4990b3` |
| offline-amd64.tar.gz | `e59e7aab0200a959cbdaf57b7684edf05032db13cf92f92c49bf4991c2b228d7` |
| offline-arm64.tar.gz | `6bb72660a8447b373e54bf187dfbc1ea50c2cf21c88ed07230008ee2debf46ba` |

## Previous candidate · v1.5.0-rc.9

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.9) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47312341039) · [Lab results](candidate-qualification.md)

Commit `981879375b230ebac837d16362d72dc82eeedee9` limits security groups to standard Kubernetes NetworkPolicy on primary masquerade interfaces. Both native builds and contract checks passed. Independent verification matched the workflow report and the hashes of all four hosted release files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:015a9b219dd119990147b3d23fd1aa0c17979783ec47eaebab9cf05e23b164ef` |
| amd64 | `sha256:338f1eb81c664c395bd85d6022b75926136d2a8daa35977aff4fc253b98b15ef` |
| arm64 | `sha256:012f1755130ca7a0de3ceffce391bbf296f2e02de89540e28e600b7499d00eb1` |
| cluster-desk-1.5.0-rc.9.tgz | `97817b6cda47463d0215475783bfd2b4ddb83868b91bda2764f008a17b0f3c47` |
| cluster-desk-values.yaml | `85dc24474d97b2be651da5cf04895f97d72d507d85e6d2550f6e661e5553ef83` |
| offline-amd64.tar.gz | `04cb93df6d8c9de77d3688c3fbce58cd4bf3b0658a7ec380900895020d33b60b` |
| offline-arm64.tar.gz | `e597938e590ce2eba7a07134a7496ebe4c3b1c249c4a4db1b64346b488833e9c` |

## Previous candidate · v1.5.0-rc.8

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.8) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47293947434) · [Lab results](candidate-qualification.md)

Commit `23c6dd12d64cdbb77b5b74be4728f42759e7b1ff` adds scheduled application verification and records the failed secondary guest qualification. Both native builds and the contract checks passed. Independent verification matched the workflow provenance report and all four hosted asset hashes.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:cc06540fb45faf526ca12a1b7022ad0c10cf1a768a80c77dee5b07076a25b5b8` |
| amd64 | `sha256:449f0e177eca7c2370550317b01ed491de7b904d6637794f6316bc570fc62361` |
| arm64 | `sha256:42522cc45d56ecd92f7037530e899a145392c386e0dc90912080b9ae1c0e47ba` |
| cluster-desk-1.5.0-rc.8.tgz | `fecd05b749ce9a845e08b50b205e6dfac859b1cdb3a678f0ad650f775b054109` |
| cluster-desk-values.yaml | `1678b7541a611b40a70d28cd75b7843401d0c09aa76ea0cde26d87e430e1602f` |
| offline-amd64.tar.gz | `cf487640f20168e04cd330a3070f26a42b7191302ffa91147fb89135685e9bcc` |
| offline-arm64.tar.gz | `ccacf5dda76406b68229d2fb1477bad0b44be60fa4bfef8f0fad51bd17986202` |

## Previous candidate · v1.5.0-rc.7

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.7) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47285735686) · [Lab results](candidate-qualification.md)

Commit `5bb1e8ee3b59a9a4bb3f1730a8538b60027c2a5b` adds automated report evaluation and security group history. Both native builds and the contract checks passed. Independent verification matched the workflow provenance report and all four hosted asset hashes.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:7c9efc04a47b358e67e7c48dd52fc671f24ab2725664f8b173c8aaf2007ca93a` |
| amd64 | `sha256:af52700d3d1c74acbe9eebab6122f00fe0253395f090eba635f0e4ba4b69e123` |
| arm64 | `sha256:1bc7ee630fbbee1c1640aa2661cab5c0f738120caa2548bba3c6d65f608aa6a2` |
| cluster-desk-1.5.0-rc.7.tgz | `46917ceafeea9ca2748e9f2b2ecf421280b413ede4e71d5311a42a7b8814592a` |
| cluster-desk-values.yaml | `7bbd18b7d5294d0f41d07bc1ff4800cd6c3450c97b8bdf21750085d63b44bda0` |
| offline-amd64.tar.gz | `94cbff0ac9ebe08abbe2368e6f84e2f404b3927b8d6dbf641ce5438080cb2b33` |
| offline-arm64.tar.gz | `93ea1937accf37255957a2146374c4c8e064f34091ffe443605e5911abba941c` |

## Previous candidate · v1.5.0-rc.6

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.6) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47277662404) · [Lab results](candidate-qualification.md)

Commit `1da3cf37238467cc7ffbe5d4fc9234df81544893` adds shared templates, rule notes and per-interface traffic observations. Both native builds and the contract checks passed. Independent verification matched the workflow provenance report and all four hosted asset hashes.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:bd36b1de6849042ae79d9869d7a112ffbba31acc814b60c76575b9a2aef80c0c` |
| amd64 | `sha256:76ece8fbd1cb4843b4b11d3c98d53651d5d64502135ec6f51cdd38d612b7f6c8` |
| arm64 | `sha256:43ce03193d76829c0d905b4b609c25e9f6b84f5d4f9077f4ed8de67db07b9d69` |
| cluster-desk-1.5.0-rc.6.tgz | `9a6296971f26e4b26f8e1c464a466caecdeeb5c790aa901692d67cb30a4818b2` |
| cluster-desk-values.yaml | `2ce98ed4c048d794ae4343a600024361b47858ae7b191e23f0dd3c6945c5d914` |
| offline-amd64.tar.gz | `a74ff481566df1136ee3faf6b49413cc875c7bbdd38aaf3f5cb435c3af0257c5` |
| offline-arm64.tar.gz | `de165094017fc991c9dbffabcd60bd6030f3d1105189c0af3a10c543cdeb314d` |

## Previous candidate · v1.5.0-rc.5

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.5) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47269512335) · [Lab results](candidate-qualification.md)

Commit `ea172f501d682ffd17280d2082d576a6ca4935d4` introduces [full-page security groups](security-groups.md), breadcrumbs and TCP/UDP ranges. Both native builds and the contract checks passed. Independent verification matched the workflow provenance report and all four hosted asset hashes.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:bacbc67d0913e884d29b5f729661a7db6d58c035b2769249adb05b02aeaaf3a2` |
| amd64 | `sha256:641ca889c4990dbf586853c8a58b78d6277b092bbcbb4a9ac5f52b0b27a9b93f` |
| arm64 | `sha256:6a6819772180cab0c1602915d1ddb0df31005147109f1cbf428834db7bae54f2` |
| cluster-desk-1.5.0-rc.5.tgz | `7a95c7e4e36d90f82a35ca35ca5a5b7b8e993600f7787bc91688ad20789ffe78` |
| cluster-desk-values.yaml | `099838dd0ddde0d03c6949810ec1c087298446790df822dc793600e6ec42b5de` |
| offline-amd64.tar.gz | `5349142b50553a8b5fa1a638bd75eb6e07cc51a7f8d0f4d2c5c5aaa2b2f83125` |
| offline-arm64.tar.gz | `adeb02cbda6f14b0675e22f954a68064727b35e0627775a5c674a7e0b0c3f2ac` |

## Previous candidate · v1.5.0-rc.4

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.4) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47267047296) · [Lab results](candidate-qualification.md)

Commit `041303aa4593906dd97f6e4e26ed0671f27dbc13` updates the [operator interface](interface-review.md), shared namespace selection and large inventory filters. Both native builds and the contract checks passed. Independent verification matched the workflow provenance report and all four hosted asset hashes.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:449d7bf958a0693ccfaf514930c44bd5658d6fbf9bd19a77b54e76d80bb9f70e` |
| amd64 | `sha256:805ca0d054733291f7447c76ec828e59428a78158cf78142d760bf87e332e7bf` |
| arm64 | `sha256:005d6c0b015f23db6a3ff9fcf4bccf482543b3a68ec42b095aa280e17d35e691` |
| cluster-desk-1.5.0-rc.4.tgz | `24084286647010b2f3cea480eeba9f9e7b42545f054d79d2af60c508d3a16494` |
| cluster-desk-values.yaml | `7efad5f29eefd187c234447b521dcd4b48a2abae7dbee91a5928e6209572d846` |
| offline-amd64.tar.gz | `a2641c1581ada6761097e83398224a5a365c326fcd92a7acefee359af7116a95` |
| offline-arm64.tar.gz | `831c2e3b51e739e6894e9ab19ecbb87b8a97906ac628472a2754576e96382691` |

## Previous candidate · v1.5.0-rc.3

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.3) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47264771189) · [Lab results](candidate-qualification.md)

Commit `2e4b62e28596e95a96bbc22fed0717bb74b2eaaf` adds cluster-wide administrator scope and a searchable namespace picker. All 84 Chromium tests and 14 frontend unit tests passed. Both native builds and the contract checks passed. Independent verification matched the workflow provenance report and all four hosted asset hashes.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:a080b297849e0da7b2c3c565e26b15e79f110a4ed5281d60452694b22a5f4e81` |
| amd64 | `sha256:236d779cc1002a03b2def203b1d8a8467730e780b6f773949e1bb7ec233afe15` |
| arm64 | `sha256:16256153852ffe3230a4fde5d0020dbc300898cf04596508414b10752033aa92` |
| cluster-desk-1.5.0-rc.3.tgz | `fe094bff0d8ecf838b3bb94a4150ed9fd6193572c933ce02aff9e410c2231f30` |
| cluster-desk-values.yaml | `cc76f07110743f7cf423b3d43e95c4e78f7614c1bdd17a8329a1136d12c5037f` |
| offline-amd64.tar.gz | `d4213e9bff2239f5265d7974f76cec6ef607cb1602bd672ebc1ece2babeca17b` |
| offline-arm64.tar.gz | `a7493915f5d34337d5a2316588c70721f54ca92f5c559244cf6c7a38acc7412c` |

## Previous candidate · v1.5.0-rc.2

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.2) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47263328239) · [Lab results](candidate-qualification.md)

Commit `54722369d5041b67b363ed85fb0466a5b22c0ee0` separates policy directions and adds optional dedicated ARM64 placement and secondary policy support. Both native builds and the contract checks passed. Independent verification matched the workflow provenance report and all four hosted asset hashes.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:92c77f4c18299ac004bd63fd948e0e2edc9b6951f2c15b3005477728bff079a3` |
| amd64 | `sha256:1752b3bce30e93510e38383a25604e158655f51126abcb930fbab2987bab8748` |
| arm64 | `sha256:2f463d140862890ebcc08bfcba403c043b3ffb472bf5a80ce9d01b95b268d310` |
| cluster-desk-1.5.0-rc.2.tgz | `82d44bb17741763ca30e92b88f3e9877fd6340a47484aa245188d39c1871ee44` |
| cluster-desk-values.yaml | `c38f9b0e500c98e3a1a75fed8c46665c87c89721300776f5d815c13f1eb3e54a` |
| offline-amd64.tar.gz | `503ff3e8eea13376707e4a41dee4bf6b6fbd09a3e64a22cba2a72a04e9e3c006` |
| offline-arm64.tar.gz | `6af5c48d3c86e34c0db451ee28c21dfc53482f18859c80898b4d6feade259cc8` |

## Previous candidate · v1.5.0-rc.1

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.1) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47259770678) · [Lab results](candidate-qualification.md)

Commit `0e3b029676a73ddf1c4fdb7ae73a911d2fc358f0` adds [SSH public keys](ssh-keys.md) and [shared VM security groups](security-groups.md). The browser suite passed 82 cases. Both native builds and contract checks passed. Independent provenance verification reproduced the workflow report. All four hosted download hashes matched.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:a216c97c8a0d8d4670766bc045a592cf61f1db29b0cb47309550b84256b4a120` |
| amd64 | `sha256:a38a3a9ded9a1189baf455ea8abe13f1f24c45759ac4daa31fb124280415cc9c` |
| arm64 | `sha256:b5dad2c122930687df67ce4ba3ce2cf27c5377da1ec22305557b3611f127d987` |
| cluster-desk-1.5.0-rc.1.tgz | `4f37b70d84f4f0995b1d7ac34cc4323ce88c6901b991c3932fa61b53d3543934` |
| cluster-desk-values.yaml | `c5ac75396cb70dac49c4da4f72b173abb6d1ead0ebdfb1d746e7429bbc8c16ef` |
| offline-amd64.tar.gz | `f656d50e2b61ad999678ec317356c5b8b802811c10ca1735a3cadc3395389897` |
| offline-arm64.tar.gz | `298836b3c6d1dd3b205b757a923c1075f8a9b397d4aeb2916a8b6ed7911b5b64` |

## Previous candidate · v1.4.0-rc.1

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.4.0-rc.1) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47231639743) · [Lab results](candidate-qualification.md)

Commit `cf0435bca71ccefebd60d8560bdca6701d19e0d0` introduces [namespace workspaces and reviewed adoption](namespaces.md). The integrated run passed 79 Chromium cases, 14 frontend unit tests and 41 Python fixture tests. Native Linux ARM64 and AMD64 jobs and contract checks passed. Independent attestation verification matched the workflow report for the index and all four downloads. Hosted file hashes matched the verified files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:bf279128f5d4baacca7b7b2ba81650eb231f8852088befb1beb2cd1575664a6b` |
| amd64 | `sha256:040804ed23278479e3964fd467db2ff0b95821adb00f8ca37dd7c823a0d5f702` |
| arm64 | `sha256:df4333686fb3f656c1b675d9778871b86ce86823eecc24e11456091fa246116d` |
| cluster-desk-1.4.0-rc.1.tgz | `243dce80e092113c5c1f4886534ade6dc30d8e1c5dfdad307b42347168cfbd10` |
| cluster-desk-values.yaml | `72f3d691b5bd38f8f28f82bfcfc0d4a5945d3776fd8598dfcb183f122380a934` |
| offline-amd64.tar.gz | `0b71d7586cf888dd71c86aa6379d00e403ba4ed60c67ddc8f68312ac56a2ce4c` |
| offline-arm64.tar.gz | `b78342374d0248f48ea1bfbff952c1995def295cd9cdbc26baa018b7089574f4` |

## Previous candidate · v1.3.0-rc.2

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.3.0-rc.2) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47221869027) · [Lab results](candidate-qualification.md)

Commit `416b52bc8b1eacfc1c550c2e3977f95ec20c5cbd` introduces [shared table controls and mobile layouts](table-controls.md). The integrated run passed 77 Chromium cases, 14 frontend unit tests and 41 Python fixture tests. Native Linux ARM64 and AMD64 jobs and contract checks passed. Independent attestation verification matched the workflow report for the index and all four downloads. Hosted file hashes matched the verified files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:ec60b501bf946851340d1567ecec9fee2799342762118f0daf88f8bbda75f459` |
| amd64 | `sha256:ff76c82d07f989fe7a6e000369a5662e7006e8529b865e47f5561620cd9a9826` |
| arm64 | `sha256:dba0354981b37b102ebf37bd8b4423fb98f828aae287cb06939bb8a7b9f60fae` |
| cluster-desk-1.3.0-rc.2.tgz | `179972e140d595aa3a5aac4e9d0db814e0a7c204fd899a01e5127e418ce27e56` |
| cluster-desk-values.yaml | `32fdae73f5ce2ef38aa6982824ad848ffa218d7a06c6533b00be2107d1e3cee5` |
| offline-amd64.tar.gz | `b02f1ec424b4cfb58fb01e7c24bc60255bdde3dcaa577030200d4a7ec1145817` |
| offline-arm64.tar.gz | `be1bb1d252752b0547697bf89202e258930bc460a83e056cbf6801cc2cda0dbd` |

## Previous candidate · v1.3.0-rc.1

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.3.0-rc.1) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47216524833) · [Lab results](candidate-qualification.md)

Commit `b56a56c93eeb0bda3858a92a1042208211c56b22` introduces [Helm, configuration, namespace and advanced container management](platform.md). The integrated run passed 73 Chromium cases, 14 frontend unit tests and 41 Python fixture tests. Native Linux ARM64 and AMD64 jobs and contract checks passed. Independent attestation verification matched the workflow report for the index and all four downloads. Hosted file hashes matched the verified files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:b2c3512055ec6215bf51261eb6edd6d3565d871da275159352455a124721da9b` |
| amd64 | `sha256:104bfabbbcfce60f8a0bcd9c17f5b7e1191963f68d0589afb208ada54bd892d4` |
| arm64 | `sha256:ffa7798c5dc9a799caed209826ae4e15da651bd77c8f51c386b4e4e7409edc8f` |
| cluster-desk-1.3.0-rc.1.tgz | `35146aeb8d3f071e74ac59ec275ef4c58075c4b245d2a6c4df7e638a7a24c389` |
| cluster-desk-values.yaml | `196c8a556db9427d548430a338c7a79a1b8a9a92e2e4fd29ddf216f98ef17cc1` |
| offline-amd64.tar.gz | `9d8337be3026c4b4bde8fcdc10de2f73db08992b66016726c2701fd9ed29f589` |
| offline-arm64.tar.gz | `13e0cd46e2f46376a872c6f972e531e237d0b40cb376d1e61d82326809b5c7ea` |

## Previous candidate · v1.2.0-rc.1

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.2.0-rc.1) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47207941247) · [Lab results](candidate-qualification.md)

Commit `ca5f51f0b41ca9f257357915cb157ffbd7e6dba4` introduces [container workload management](workloads.md). The integrated run passed 72 Chromium cases, 14 frontend unit tests and 41 Python fixture tests. Native Linux ARM64 and AMD64 jobs and contract checks passed. Independent attestation verification matched the workflow report for the index and all four downloads. Hosted file hashes matched the verified files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:d8a287e915ba5be88766fd10c3a9e2d02f18fdabf6e943695e3f2ded63dfa922` |
| amd64 | `sha256:5bc29e6b26d840dbdd12faa40d24c296c8e2852db7307962002a96c335860a83` |
| arm64 | `sha256:fc7d46b4f24ed201bb35943187e9ae9846842833ea19ebf7dd77d4d0ae6397e9` |
| cluster-desk-1.2.0-rc.1.tgz | `c095bb978fe796cd573c3dadd7c8202f9cb797edd492fdbe9ca9573d241d6c2e` |
| cluster-desk-values.yaml | `bc0e0c269cabe5e08f9ba842081618d6a05383fead5b2ea256a5bd3209059f05` |
| offline-amd64.tar.gz | `172ac63fae6f5a813c8881cddad2348b7ea9a02474d06c7570aac993215ac43c` |
| offline-arm64.tar.gz | `f381ca23904fa98603049d7aab4c30b85cecc15f9475a2f040bbb3877d16296d` |

## Previous candidate · v1.1.0-rc.1

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.1.0-rc.1) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47200382773) · [Lab results](candidate-qualification.md)

Commit `8ab6e6b654e3be8b65c070e3408e96836060acf1` introduces [shared Kubernetes clients and module access reports](kubernetes-clients.md). The integrated run passed 71 Chromium cases, 14 frontend unit tests and 41 Python fixture tests. Native Linux ARM64 and AMD64 jobs and contract checks passed. Independent attestation verification matched the workflow report for the index and all four downloads. Hosted file hashes matched the verified files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:496140018a18a33a1ac44d8fe11dae7cbc21f8f6f179cba4b6398b2a5ad83b25` |
| amd64 | `sha256:a3226e4894eb9de3ff0ee85671072ef29e634b2ff392e0c73631c37f01c51f02` |
| arm64 | `sha256:2d0fde1de364f946165705f33395104bfb004663f0595a1d6ea1820bf103964e` |
| cluster-desk-1.1.0-rc.1.tgz | `65dc3c5f26bf9dd592ee21446a7f8e2e7ac9902941bef59cdcdb1c3e81254459` |
| cluster-desk-values.yaml | `1ed83564428909eedd7d3bc83e8b72d93e56a04ff518f22846194d923d5be7d5` |
| offline-amd64.tar.gz | `e672c8e5db62aada7f84b018ccc5dc15013f2187ef7cc19f5bb6b19a35db57da` |
| offline-arm64.tar.gz | `bd6e313e0876bad1650b95ada12c1f898c0c1a0910c974d09125afc237a0a73c` |

## Previous candidate · v1.0.0-rc.4

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.0.0-rc.4) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47195552300) · [Lab results and remaining gates](candidate-qualification.md)

Commit `7b300b964d6caaba9774f5df1536ac97a7f31e81`. The official Kubernetes Go client checks access for 26 actions. See [permission checks](permissions.md) for scope, caching and execution-time limits. The integrated run passed 70 Chromium cases, 14 frontend unit tests and 40 Python fixture tests. Native ARM64, AMD64 and contract jobs passed. Independent attestation verification matched the workflow report for the index and four downloads. Hosted file hashes matched the verified files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:bbdf301d60b95cec59f075e3eff1ff0e50c739049bceb1e1951129f76320d6b3` |
| amd64 | `sha256:ba9163210b04dbba3bc2ecf056a23cad9a6eda13c2eaf11d9e21efd7f63580bf` |
| arm64 | `sha256:57e6e4367cd5bd3e1c67da93a403e1a1bb77e5988580394ad7ec78452fbf6d83` |
| cluster-desk-1.0.0-rc.4.tgz | `4ac0bebbf350508447e3f6215a8b711b5334e47e4d7d7c373a94bd8bd6175f42` |
| cluster-desk-values.yaml | `58db6254c434a78b553d668ad950d096c249c667823624bdb83a12e54d0530e5` |
| offline-amd64.tar.gz | `f6462eb15c6a087f860d3315554a664940ff2ce4572e6202af30b4d873b74f25` |
| offline-arm64.tar.gz | `a3a58a04f4512843116bf1fa2456bd10d84ada0450b7df47eeb3c8ecf7f93382` |

## Previous candidate · v1.0.0-rc.3

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.0.0-rc.3) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47193183702) · [Lab results and remaining gates](candidate-qualification.md)

Commit `b38a2681f9fca916d271d27a755195adbed013a0`. The [Connect menu](connections.md) groups serial, graphical and workstation access. The integrated run passed 69 Chromium cases and 14 frontend unit tests. Native ARM64, AMD64 and contract jobs passed. Independent attestation verification matched the workflow report for the index and four downloads. Hosted file hashes matched the verified files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:10d410aac5a28fd8a691e27908c7dd782c5f9f6426de657dea668ba5e5be224a` |
| amd64 | `sha256:f2493abd0ed77d24deb667c4dd7e990370c65d42317adadcc863307e8dc0cf5e` |
| arm64 | `sha256:b9a1b624c5eae28baebc1cfd05dce911f182fb154095d410ea161e3ce1a30846` |
| cluster-desk-1.0.0-rc.3.tgz | `870d59b0d35a907422c614ff3148829324340b4a2b89c9490a14e89ea5c04c34` |
| cluster-desk-values.yaml | `aa71629287eb7748aa395acc85cf632be42b95046718a08fd1b9fdc911a3083d` |
| offline-amd64.tar.gz | `b3e212afaf6ef26c847b8d27b7fb5cd7db25ed775f531204aa03b47f32fb01f1` |
| offline-arm64.tar.gz | `ed11571c5219631b66e6756b4d5d8ec7e11b52cbd4c60586fe3be3721cc2c3fb` |

## Previous candidate · v1.0.0-rc.2

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.0.0-rc.2) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47090285703) · [Lab results and remaining gates](candidate-qualification.md)

Commit `42786d4c1244b580224dbccef6996809b7a5b5a9` adds upload status checks before retry, migration destination warnings, registry guidance and repeatable qualification suites. The integrated run passed 66 Chromium cases, 12 frontend unit tests and 30 Python fixture tests. Native Linux ARM64 and AMD64 builds and the contract job passed. Independent verification matched the workflow report for the attested index and four downloadable files.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:aaa570a1cd41a588a1ed77117de0748bc41454fdb688d260e60a8b79b228dbce` |
| amd64 | `sha256:3479c3728c6006efab05104702da8d5cd017623d7956aacfa8b294ae669ed215` |
| arm64 | `sha256:c176d9545700f8b287c259efeac9f3d895390e9dd447588233bb2dd270b21169` |
| cluster-desk-1.0.0-rc.2.tgz | `d7dc21a656ac990851d7e322e91616c597a1b2fcc16b49d056db559777e1648e` |
| cluster-desk-values.yaml | `02c8f590eec1e87af11c6bc7098efe066d1e2dd30bb48e94e082372c7eaf84da` |
| offline-amd64.tar.gz | `3e9fe226fb6024ecb05dfabde4338892a932f6fdc2c50b913d3028cf6853635f` |
| offline-arm64.tar.gz | `99e07c9f499895aa50e184e9a7f1b0b9b193004662e7c9ed6560359e6836f925` |

## Previous candidate · v1.0.0-rc.1

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.0.0-rc.1) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47086507884) · [Mixed lab and limitations](candidate-qualification.md) · [Upgrade and rollback](operations.md)

Commit `baacca417b1bd895a92ee49e381d990f35c7025e` passed both native jobs and contract checks. The local integrated run passed 63 Chromium cases and 12 frontend unit tests. The tagged workflow and a separate local run verified GitHub attestations for the OCI index and four downloadable files against the expected workflow, source tag and commit. Platform digests below come from that index.

| Artifact | Digest |
| --- | --- |
| OCI index | `sha256:7a77fba4ea0107b219cfb83c7b8433f28cdfdcd786095b1804482ccf45772d4a` |
| amd64 | `sha256:762fd5e77cd87522566e5fa3373967334dff2b6a858c1fd2ab24513f99c5250c` |
| arm64 | `sha256:85d50dd272b0c00c6eac68b6c4baa377b5974a8b7b64334e12e960eadc12b3a7` |
| cluster-desk-1.0.0-rc.1.tgz | `a3507b713b4a0fccc94d86adf81171f9f1bdd0d472bbca66f936c241a4fee676` |
| cluster-desk-values.yaml | `57ade3566c72a79500db03697a6234334449be59557391ab8ca99b4aaa0fcda6` |
| offline-amd64.tar.gz | `5505e8eb16fdbe81ac1362986bbfdd897784f69bd98ac7cfc287cf940c14d476` |
| offline-arm64.tar.gz | `c650a333078cc8cff19c4c15142b07832761697652dd8c160e74206d75844cbf` |

## Previous preview · v0.5.0-rc.1

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v0.5.0-rc.1) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47076126869) · [VM administration](vm-administration.md) · [Managed ingress](managed-ingress.md)

Commit `39700d1` passed native Linux ARM64 and AMD64 builds, Go race tests, API compatibility checks and 47 Chromium scenarios using test responses. GitHub attestation verification matched the repository, tag and release workflow for the multi-architecture index, both offline packages and both Helm downloads.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture image index | `76afbd9100e27025610afbbb63c36f0c107ff9ede842c0d4d852a4fbae77eee6` |
| Linux ARM64 manifest | `91c46c4d64d88b8ed108dfdf765b205570e9c62cec94761ff995bfcdd9895565` |
| Linux AMD64 manifest | `96b2aea0e98246c4a71f4e81de44bfdc7e32c2b34fdbed44208a2e450904391a` |
| ARM64 offline archive | `e40a057b10a3bfd689263459b6dd797a2a4c0164dab4ef2b12aaee9dbba4b3d3` |
| AMD64 offline archive | `ad5ef57d04082f35ff2b89c19f6df6a617bd41f80902e53a820302eff073fefd` |
| Helm chart | `40807f6eda9a02fd467277ec17aa2161dda03dd00d5d2600a691e74b5d2b0dad` |
| Pinned values | `e259a85fa95c9b1335c28eb84e804669d224aad05b9021aadbea2d0ce0897d85` |

### Live mixed-cluster checks

Flux deployed the digest on ARM64 behind Traefik. Anonymous browser and inventory requests returned 401. The authenticated session reported the expected administrator role, upload capability and exactly four writable namespaces. Inventory and server-sent events worked. Chromium verified all four namespace choices in the live VM creation, image upload and blank disk drawers and loaded Activity.

See [the administration regression script](../scripts/e2e/administration.py) for a repeatable exercise. Supply a dedicated test namespace, the matching kubeconfig, a protected login file, a bootable QCOW2 with a known serial marker, its expanded SHA-256 and an ISO. Choose placement for delayed-binding storage. Run once per guest architecture. The script creates temporary objects and exercises real write operations.

| Check | Observed result |
| --- | --- |
| Local image uploads | Both guest architectures used the HTTPS application path. PVC readback matched SHA-256 for the expanded 117,440,512-byte QCOW2 payload and the 921,600-byte ISO. AMD64 used local-path and ARM64 used Longhorn. |
| Guest operations | Both guests booted natively, paused, resumed, restarted and stopped. Serial login and repeated VNC frames were checked before and after restart. See the ARM64 retry below. |
| Stopped configuration | Labels, supported annotations and Manual/Halted run strategy changes round-tripped. |
| Bulk controls | Chromium started, paused, resumed and stopped two additional disposable ARM64 guests together. Kubernetes confirmed each state. |
| Keep disks | Reviewed removal retained both independent DataVolumes and the original PVC identities on each architecture. |
| Delete owned disks | A separate halted VM had one exclusively owned blank Longhorn template disk. Explicit deletion removed the VM, DataVolume, PVC and backing PV. |
| Activity | All 76 recorded request IDs survived replacement of the application pod. |

**Restart reliability remains open on RK3588.** The ARM64 restart was accepted. Two successive replacement instances failed with QEMU/KVM register mismatches on the same Radxa host. KubeVirt retried and the third instance reached guest login. Host configuration was unchanged. On AMD64 a stale revision during resume required a fresh review. Do not infer reliable cold starts or migration from a successful API response.

**Cleanup.** Keep-disks deletion also left KubeVirt ControllerRevisions. We removed the disposable revisions after checking ownership. The follow-up harness on main records original revision identities and checks them before cleanup. Its guard has offline tests and the deletion path ran on the retained ARM64 revision. Both full guest runs preceded this harness update. This extra permission belongs to the test runner. The application has no revision deletion grant in this deployment.

**Scope.** Tests used disposable guests and small images. They do not establish large upload timeout limits, interrupted transfer recovery, live migration reliability or coverage of every storage driver. Priority class editing was not exercised on live guests. The three existing VMs retained their identities, generations and running instance UIDs. KubeVirt Manager remained deployed independently.

## Previous preview · v0.4.0-rc.1

[Release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v0.4.0-rc.1) · [Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47063882948) · [Advanced VM guide and regression suite](advanced-vms.md)

The release contains commit `10f5d64`. Both native jobs passed, including race tests. The first ARM64 run stalled during package inventory. A fresh runner completed it. The tagged workflow passed the API comparison and 33 Chromium tests. The follow-up browser test covers topology and firmware together. The follow-up test harness and this report live on main.

GitHub attestation verification matched the repository, tag and workflow for the index and both offline archives. The embedded server binaries measure 26.81 MiB on ARM64 and 28.63 MiB on AMD64.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture image index | `45d047f0d4742c98343876a95ce95de6be9f1845ae783aa5c14fa12512418c8a` |
| Linux ARM64 manifest | `8474ca1aedde528151fe245f921d086306f962e481ebbb6ac1c326d1ee1c510c` |
| Linux AMD64 manifest | `59bc28bd06e510be9a4f0ef4f1328df6e3146d462db8538f5dba87933178b959` |
| ARM64 offline archive | `eb61aa9d48247e7bd5085c04442fcd023248306ab1fff33afd108a5fdab75342` |
| AMD64 offline archive | `b57e0e25aa37fd86c0804ac44e03e100917c611c3370005229b24b9a91b62db4` |

### Mixed lab and limitations

Two temporary Helm deployments used the verified index on mixed K3s with KubeVirt v1.9.1 and CDI v1.66.1. We ran the individual fixtures in disposable namespaces. The signed services handled namespace-scoped operations. A matching loopback build handled placement where node visibility was needed. The AMD64 guest used delayed-binding local storage. The ARM64 guest used Longhorn.

| Check | Observations on both services |
| --- | --- |
| Permissions and networks | Anonymous and cross-namespace denials, watch revocation, reconnect and secondary interface configuration passed. Secondary network traffic was outside this test. |
| Advanced settings | Native instance type creation, stale selection refusal, topology and firmware edits, server YAML preview, stale review refusal, apply and volume preservation passed. |
| Running disk changes | Attached a scratch disk, observed readiness, required unmount acknowledgement, removed the disk and verified the original PVC remained. The fixture had no mounted guest filesystem. The ARM64 fixture needed a replacement instance after a QEMU register error. |
| Recovery | Longhorn snapshot, independent clone and point-in-time restore passed. Mounted copies contained the expected markers and had distinct identities. |
| Halted VM management | Installer target reuse refusal, partial diagnostics, CPU, memory, boot order, stale edits, protected boot disk and retained disk identities passed. |
| Upload cleanup | Rejected stale deletion and removed the matching unfinished DataVolume. |
| Guest media | Both expanded QCOW2 disks and the test ISO matched the SHA-256 values in the previous preview table over the payload length. Cross-namespace attachment failed as expected. The admitted template contained the requested NoCloud hostname. The serial probe checks for a login prompt. It does not assert that the guest applied cloud-init. |

Each architecture completed three cold boots with fresh instance identities, matching node architecture, a serial login prompt and two VNC connections per boot. No replacement warnings appeared in these six cycles.

We also [installed Alpine](installer-validation.md) through the graphical console on each architecture. After changing boot order and detaching the ISO, each guest reached its distinctive login prompt from the target alone on the first launch. Both original DataVolume and PVC identities survived. ARM64 experienced temporary storage attachment retries. KubeVirt reported crashes on installer shutdown after a sync and a normal stop request. The final ARM64 shutdown also emitted a warning. Treat those shutdowns as unconfirmed. The subsequent successful disk boots do not establish graceful shutdown.

The Alpine 3.22.8 installer ISO checksums also matched on the PVCs.

| Architecture | Bytes | SHA-256 |
| --- | ---: | --- |
| ARM64 | 80646144 | `dd3cec79d32a726d40bace8fc97c2d04f58d7da9dd9084e62a817ed6228181b7` |
| AMD64 | 68157440 | `93ccf2243ee4fc19c78063774f92ff3d328390bae76bda5bfeaf42db46ce5059` |

### Isolated controller and raw block checks

Separate disposable guests ran K3s v1.37.2+k3s1 and CDI v1.66.1 with hostpath CSI. Each architecture matched the expanded QCOW2 and ISO payloads on raw block PVCs. An overlapping upload on AMD64 broke its connection and succeeded on retry. The ARM64 guest K3s server restarted after a SQLite error during readback. Verification recovered. Keep these results separate from the shared lab storage driver.

Both environments deployed KubeVirt v1.10.0 and passed halted VM management, native instance type creation, hardware edits and reviewed YAML changes. ARM64 needed a fresh settings review after a stale revision returned 409. Restarting the isolated guest’s virt-handler restored scheduling after the K3s restart.

The AMD64 environment also verified the ARM64 payload, exercised hotplug and booted the matching AMD64 raw disk with serial and VNC checks. Acceleration was not independently confirmed in the nested environment. ARM64 raw guest boot remains unverified. The nested ARM64 node lacked KVM. Its firmware-only VM could not start with software emulation. Libvirt rejected host-passthrough and KubeVirt admission rejected the alternative CPU model. We stopped at raw readback on this node. The native ARM64 filesystem boots above used the outer lab.

### Resource sample

During five minutes of overlapping lab work, [kubelet samples](../scripts/bench-pod.py) showed a maximum application pod working set of 18.0 MiB on ARM64 and 18.9 MiB on AMD64. Sampled RSS peaked at 12.2 and 16.9 MiB respectively. We excluded one all-zero ARM64 memory reading, leaving 27 ARM64 and 31 AMD64 readings. These figures exclude guests and cluster controllers. Short spikes between samples can be higher. Use the [performance guide](performance.md) for repeatable comparisons.

### Live operations

The matching local build read guest-agent details and interfaces from Ubuntu 24.04.5 on both architectures. The agent reported version 8.2.2. Missing agent data remains a separate UI state.

Treat migration as experimental. With the local build, a diskless ARM64 instance reached its selected destination with the same VMI UID on the sixth request in one series. Five earlier requests failed on QEMU register setup. Other attempts also encountered launcher failures. This checks controller handoff only. Active workload continuity, shared-disk migration and AMD64 migration remain unverified. The lab has one AMD64 worker. Dedicated CPU placement lacked available capacity. A Raspberry Pi 4 was unavailable.

A prior AMD64 hotplug attempt with an unavailable CSI driver failed asynchronously. The preview checks affinity and driver registration when permitted. Namespace-only users can lack those reads. Verify the observed result. See [live operation limits](runtime.md) for concurrency details. A local stale hotplug request returned 409 during testing. The harness now refreshes revisions after its negative check and checks the target identities again.

For rollback, restore the previous Helm revision or pin the previous verified index below with its chart. This only reverts the application. Review submitted VM, disk and migration changes separately.

## Previous preview · v0.3.0-rc.3

[Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47058766622) built commit `a2972ab` with the [official KubeVirt and CDI clients](kubevirt-sdk.md). The ARM64 job took 136 seconds and AMD64 took 163 seconds. Both ran the Go race tests in the server and MCP modules. The contract and Chromium checks passed. GitHub provenance matched the tag and workflow for the image index and both offline archives.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture image index | `187a4f35763692858a587816e3adf7f3769c17712823c868d1163f8f844085af` |
| Linux ARM64 manifest | `32772602af8d1ca9eb242b4d00a85b6ec2c1913b25fd9316d704685fef8e4072` |
| Linux AMD64 manifest | `22953d9276165123fb0822b5c2027b25f9140ccf6d4a5af2eefc8db4949b6e61` |
| ARM64 offline archive | `e6f085a63e8b3e1ea0a382991682f1a94b0c444cc99e7ae11aa70cb7b5ab9b5e` |
| AMD64 offline archive | `60afc8730d61528151346aabdbd5986de34ab3433e1a1b061cd2d180fa2283c9` |

### Mixed K3s lab

One Helm deployment per architecture ran the verified index by digest against KubeVirt v1.9.1 and CDI v1.66.1. Each test created temporary namespaces. Local read-only mode also retrieved recovery reports for all three existing VMs through the kubectl Unix socket.

| Check on both services | Observed result |
| --- | --- |
| [Namespace permissions](../scripts/e2e/rbac.py) | Anonymous and cross-namespace requests failed as expected. Revoking a role binding closed the watch and blocked reconnect. |
| [Unfinished uploads](../scripts/e2e/discard.py) | A stale UID returned 409. The current UID allowed removal of the test DataVolume on local-path storage. |
| [VM management](../scripts/e2e/vm_management.py) | ISO checksum matched. Blank disks, installer configuration, CPU, memory, boot order, stale edits, attachment and detachment passed. PVC identities survived detachment. |
| [Networking](../scripts/e2e/networks.py) | Added and removed a secondary interface on a halted VM. Protected the default network and rejected stale references. This checks configuration only. |
| [Recovery](../scripts/e2e/recovery.py) | Longhorn snapshots produced independent clone and restore PVCs. Mounted each disk and verified its expected before or after marker, distinct identity and associated VM settings. |
| [Native guests](../scripts/e2e/media.py) | QCOW2 and ISO upload, checksum, attach, start, serial output, two VNC connections and shutdown all passed. KubeVirt reported matching guest and node architectures. |

The ARM64 guest used Longhorn. The AMD64 guest used local-path storage and the matching loopback helper for delayed binding and placement on the tainted node. Both signed services handled upload streaming, attachment, power and consoles. The installer configuration test also created VMs through each signed service.

SHA-256 matched the source over the image length on each filesystem PVC. This excludes provisioned padding.

| Payload | Bytes checked | SHA-256 |
| --- | ---: | --- |
| Expanded ARM64 disk | 117440512 | `b9778d19cafa38f17fbb4ff8364b8b934017d8828b7217e54a2ed3aba236be13` |
| Expanded AMD64 disk | 117440512 | `809dc3e0e993cd8ec736e28d55b8356ccc4ee9051cad9ad1be66fad9a79470f1` |
| ISO on both | 921600 | `12328859318cecbc05dd7d2062a7b5d367330d1593cf077d97d3249fb93677bd` |

### Resource observations and limits

The [pod sampler](../scripts/bench-pod.py) read kubelet statistics roughly every ten seconds for five minutes during the tests. Neither application pod restarted.

| Application pod | Samples | Highest sampled RSS | Highest sampled working set |
| --- | ---: | ---: | ---: |
| ARM64 | 29 | 10.30 MiB | 11.11 MiB |
| AMD64 | 31 | 16.36 MiB | 18.34 MiB |

These observations cover the management pods only. Sampling can miss short spikes and the two services handled different placement work. Keep headroom for concurrent users and larger inventories. This run did not repeat raw block storage, full guest OS installation, Raspberry Pi 4 performance or other KubeVirt and CDI versions.

## v0.3.0-rc.2

[Native workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47054534050) built commit `2713b36` in 94 seconds on ARM64 and 101 seconds on AMD64. The OpenAPI checks and 28 Chromium tests passed. A separate local check opened live diagnostics, network and recovery controls at 375 and 1440 pixels. For the [SDK footprint experiment](kubevirt-sdk.md), all four builds ran on Linux AMD64.

GitHub provenance verification matched the release tag and signing workflow for the image index and both offline archives.

| Artifact | SHA-256 |
| --- | --- |
| Multi-architecture image index | `ecea51903efdc5c567e1086016c0feac70fe890e48a4a1f2a6cb52768070adb6` |
| Linux ARM64 manifest | `f9b0836c71cbc109eb63cd05e69700a4ff7b8028eef97e9272ed3234548f0e0c` |
| Linux AMD64 manifest | `77b38b3c25fbfc6e9d9b20efb39e72304f1ea02733a03ff0c76a3fc1fa06551c` |
| ARM64 offline archive | `81b45fd4372387fb67180fbb8bc513604cd29f54c714b153da141b06763781bc` |
| AMD64 offline archive | `975158b1f5b01166bed8dabffcba998574df767d7d7ae269c0aa49dbde991f32` |

### Install and first boot

The installer and first-boot paths were exercised on the mixed lab with the existing signed 0.2 preview and its matching local placement helper. These paths are unchanged in 0.3. The new 0.3 checks below use the signed candidate. All guest tests used disposable namespaces.

| Guest | Installation media | Installed system | Cloud image |
| --- | --- | --- | --- |
| AMD64 | Alpine virtual 3.22.8 x86_64 ISO, local-path storage | Booted from the installed target alone to the configured hostname | Alpine 3.22.4 BIOS NoCloud |
| ARM64 | Alpine virtual 3.22.8 aarch64 ISO, Longhorn filesystem | Booted from the installed target alone to the configured hostname | Alpine 3.22.4 UEFI NoCloud |

Both ISO transfers matched the source SHA-256 on the PVC. Installation used the graphical console and the Alpine package repository. Each VM was stopped, the target moved to first boot priority and the installer detached before the final boot. See the [installation procedure](installer-validation.md).

Both cloud guests accepted the requested temporary public key. An SSH command inside each guest verified hostname, native machine architecture and completed cloud-init status. The harness opens a new virtctl stream per connection attempt while networking starts. The ARM64 cloud guest hit two QEMU register failures before a successful retry. This remains a cold-boot reliability limitation on the lab workers.

### Recovery and networking

The first 0.3 candidate exposed a data availability problem on both architectures. Direct KubeVirt clones reported success and allocated distinct claims, yet Longhorn reported missing backup data during replica restore. This is consistent with temporary snapshot cleanup preceding completion of asynchronous volume restoration. The test established the missing backup and failed mount. It did not establish the exact controller deletion sequence.

Use RC2 or later. Disk-backed copies now require a named snapshot and its reviewed UID. Keep the snapshot until you verify the destination. API clients sending the earlier direct clone request for a disk-backed VM receive HTTP 409. See the [migration notes](recovery.md).

Both RC2 management pods ran the verified index on their respective architectures. The recovery suite used halted VMs and Longhorn filesystem PVCs. It wrote a marker, took a snapshot, changed the marker and CPU count, and took another snapshot. The current clone contained the new marker and two cores. The historical restore contained the original marker and one core. Both runs verified the contents from mounted claims, three distinct VM and claim identities, and rejection of stale identities and occupied destinations. These checks cover configuration and disk contents. They do not boot a cloned operating system.

Both RC2 services discovered a same-namespace Multus definition, added and removed a secondary bridge interface on a stopped VM, refused a stale definition and protected the default interface. Guest connectivity on a secondary network still needs a configured lab network and a traffic test. The ARM64 service also passed the namespace isolation suite, including watch revocation after 27.6 seconds.

The graphs retain observations only in the current tab. Templates are browser-local with JSON exchange. Historical performance measurements from earlier previews remain specific to those builds. Raw block support still needs qualification on the lab storage backend.

## v0.2.0-rc.1

[GitHub Actions](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47050286549) built commit `f13f59b` on native AMD64 (91 seconds) and ARM64 (93 seconds). The API compatibility check and all 21 Chromium tests passed. GitHub provenance verification matched the release tag and workflow for the multi-architecture index and both offline archives.

| Artifact | SHA-256 |
| --- | --- |
| `ghcr.io/zoom-jaredallen/cluster-desk:0.2.0-rc.1` | `435efe559c92c11c51a985458af1a4106828b256eb58e940341d85f420fb37eb` |
| Linux ARM64 manifest | `774d76c58f7124a7af5884ad3a1bff2fadf8d643ed72ebe692239773b82f58e5` |
| Linux AMD64 manifest | `a5e38ada55828447f9c38540bad52fd99e6a8aa2d718dc863645cf4955f20879` |
| ARM64 offline archive | `146414ab4b1f7f154d5411fcbc2f3fa0a9394aef22d45bd29730027547fa9051` |
| AMD64 offline archive | `ef1d20063015aa51f23d6fd51ce7eb03a5ffd53cece6fd84e8cedb24ffde255b` |

Both digest-pinned Helm installs reached Ready on the mixed K3s cluster. The AMD64 service passed the two-identity namespace suite. Revoking access closed the watch after 27.6 seconds. A local read-only build showed launcher CPU and memory for all three running guests. Chromium opened a live diagnostics drawer at 375 and 1440 pixels without document overflow.

### VM and storage workflows

Both services passed `scripts/e2e/vm_management.py` with disposable namespace identities and immediate-binding Longhorn filesystem claims. The test verified the uploaded ISO against the PVC, created a halted installer VM with a separate blank target, rejected a second VM using that target and returned partial diagnostics when event access was denied. It changed CPU, memory and boot order, rejected a stale resource version, attached scratch storage, refused boot disk removal and detached both scratch and installation media. The original DataVolume and PVC identities survived.

### Native guest boots

On each architecture the media suite verified the expanded QCOW2 and original ISO byte ranges on filesystem PVCs using SHA-256. It checked the requested NoCloud hostname in the admitted VM, cross-namespace attachment denial, actual guest placement, serial login output, two independent VNC connections and shutdown. The `--first-boot-hostname` test option was added to the harness after tagging. The tested application images are the signed release artifacts.

| Guest | Storage and placement | Observed result |
| --- | --- | --- |
| AMD64 | Local-path, reviewed node placement and first-consumer binding through the matching local build | Booted and returned two 720 × 400 frames |
| ARM64 | Longhorn filesystem, placement by architecture | First launch failed with a QEMU KVM register error. KubeVirt retried successfully and returned two 1280 × 800 frames |

During the ARM64 failure, Chromium showed the previous launch events and KVM guidance after the failed instance disappeared. Reliable cold boot on these ARM workers remains open.

The ISO fixture tests device configuration and storage integrity. It does not contain an OS installer. A complete interactive installation, guest-side cloud-init behavior and SSH login remain unverified. Earlier resource measurements and offline startup results below apply to their named releases. Raw block storage still needs separate qualification.

## v0.1.0 RC4

Commit `9cc965f` adds a confirmed stop action during startup and crash retries. The only production change since RC3 is the VM actions component. The migration fixture also checks that placement tracks the observed instance node. The detailed storage and 30-minute resource results below use RC3. [Source changes](https://github.com/zoom-jaredallen/cluster-desk/compare/v0.1.0-rc.3...v0.1.0-rc.4)

GitHub’s standard native jobs passed in 87 seconds on ARM64 and 96 seconds on AMD64. The index and both archives passed provenance verification against the tag and workflow. Both mixed-cluster Helm upgrades reached Ready. The AMD64 deployment passed the two-identity suite, including watch revocation in 27.6 seconds. A fresh ARM64 K3s instance imported the offline image and served health with pulls disabled. [Release workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47044157375)

| Artifact | SHA-256 |
| --- | --- |
| `ghcr.io/zoom-jaredallen/cluster-desk:0.1.0-rc.4` | `6103ea8cf87ec94a2f71d265f62b5813fd82fd6fe75eff7c66caacef8965eb6d` |
| Linux ARM64 manifest | `2c99557328d668e803d069b2462c39a8e5c84fbd771f1e1bfd19dbef95b2d484` |
| Linux AMD64 manifest | `21d951216b685a267bbfc8d8f2acce86e45588f10ad0dc90ea708ced505dd18e` |
| Offline ARM64 archive | `2d5b384e1bed2c399ca66eda5cf5d7290a8e7797621bd2c0d42c6f8d5da802e9` |
| Offline AMD64 archive | `dd829e24e149b81d2c7a11e14777214f2af7f897245e60ee51fd71b4bb5f1eac` |

The first ARM64 module check rejected a manually transferred example. The archived input files matched the repository on both platforms. Repeating the transfer as one archive and checking each destination hash passed signature validation on both architectures. Both native MCP executables initialized and listed five tools.

Chromium opened the running guest through the upgraded ARM64 service. The graphical console rendered a 1280 × 800 canvas. The original serial session showed CirrOS waiting for its metadata service. After adding a NoCloud seed to the disposable guest, the serial terminal reached the login prompt. A subsequent browser run started the guest, observed `Starting`, dismissed the stop confirmation, then confirmed it. KubeVirt accepted the stop and returned to `Stopped`. Browser fixtures cover both `Starting` and `CrashLoopBackOff`. The operator can now cancel retries from the drawer. The underlying Radxa KVM failures remain open.

## Native release · RC3

GitHub Actions built commit `dc728b8` on the standard Ubuntu 24.04 runners. The AMD64 job took 83 seconds and ARM64 took 85 seconds, including native startup. The contract job and publication passed. GitHub CLI verified provenance for the index and both offline bundles against the release tag and workflow. Both Helm upgrades pulled the same index and reached Ready. [Release run](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47041070098) · [Tagged source](https://github.com/zoom-jaredallen/cluster-desk/tree/v0.1.0-rc.3)

| Artifact | SHA-256 |
| --- | --- |
| `ghcr.io/zoom-jaredallen/cluster-desk:0.1.0-rc.3` | `610c247f159de36b07c199e2d46cff1cd03345fda92f0d23f451e187288673e4` |
| Linux ARM64 manifest | `8c7e5c4ee427988ecb97ee25165c4ba76ff2d6c5e8debea056f69fda8c4df422` |
| Linux AMD64 manifest | `0d9a618551da6caea5ee7df207f90e3cf6a0bddc534ef25e0e3525e2e927b67a` |
| Offline ARM64 archive | `7d217583f645dd44bfaf4b1d56d7b140ebc7018edb62ab7c7aae7243f9eaecc5` |
| Offline AMD64 archive | `558b69d25f2ed867c30fd77ec5886dd9d8759a93644bec2a6c2c53e18adbecce` |

Each offline bundle includes the native image, chart, SPDX inventories, MCP executable, module validator and example package. Both bundles passed a second verification using downloaded attestations and a saved trust root. A fresh ARM64 K3s v1.34.13+k3s1 instance imported the bundled image and served the health endpoint with the bundled chart and image pull policy `Never`. On each native architecture the bundled validator accepted the signed example and the MCP executable completed initialization and listed five tools. [Offline installation](offline.md)

## RC3 guest tests

Both signed management images served real CDI transfers, stopped-VM attachment, start, serial, two VNC connections and stop. Each run checked the expanded QCOW2 and original ISO byte ranges from a read-only PVC mount. A different namespace’s operator received 403 on attachment. Both disposable guests and their claims were removed after testing.

| Management pod and guest | Storage | Result |
| --- | --- | --- |
| ARM64 | Longhorn filesystem | Both hashes matched. The first launcher hit a QEMU KVM register error. KubeVirt retried and the guest reached serial login and returned two 1280 × 800 frames. |
| AMD64 | Local-path filesystem | Both hashes matched. Delayed binding and reviewed placement succeeded. The guest reached serial login and returned two 720 × 400 frames. |

For AMD64, a separate local build from the release source performed node review, first-consumer Jobs and placed VM creation using the lab operator’s permissions. The namespaced test account handled the other operations through the released image. The AMD64 image also passed reciprocal namespace denial and closed the revoked watch after 27.5 seconds.

### Browser workflow on real storage

Chromium used the published ARM64 service with an isolated namespace identity. It uploaded the local CirrOS QCOW2, created a VM, uploaded the ISO and attached it. The VM spec contained a VirtIO boot disk and a read-only SCSI CD-ROM. Independent reads of both PVCs matched the reference hashes before startup. A test locator initially matched both the guest heading and “Guest access”. Inspection of the saved VM confirmed the attachment.

The two-vCPU guest repeatedly hit QEMU KVM register errors on the Radxa workers. One attempt remained in Starting and later attempts reached CrashLoopBackOff. The operator stopped the test VM through the API, reduced its CPU count to one through Kubernetes and started it again from the browser. It booted and noVNC rendered a 1280 × 800 display twice. The earlier one-vCPU API run also experienced a register failure. CPU count alone cannot explain the behaviour. The shared hosts need further investigation before claiming reliable cold starts.

The next proposed compatibility run pairs [K3s v1.37.2+k3s1](https://github.com/k3s-io/k3s/releases/tag/v1.37.2%2Bk3s1), [KubeVirt v1.10.0](https://github.com/kubevirt/kubevirt/releases/tag/v1.10.0) and [CDI v1.66.1](https://github.com/kubevirt/containerized-data-importer/releases/tag/v1.66.1). That combination awaits testing.

## Controller workflows

- Mixed lab testing used K3s v1.36.3+k3s1, KubeVirt v1.9.1 and CDI v1.66.1. Both guest architectures booted under KVM, exposed their attached ISO and reached serial login. The filesystem PVC hashes matched the expanded QCOW2 bytes and original ISO byte ranges. See the source-build details, interrupted transfer, Helm rollback and console measurements in the [sandbox report](sandbox-validation.md).
- A real raw-block claim bound on Longhorn after Cluster Desk supplied an explicit access mode. The CDI worker ran as UID 107 and could not open the device. The same access check failed on all six storage-capable ARM64 nodes. The AMD64 worker lacked this CSI driver. In an isolated ARM64 guest with runtime device ownership enabled, both formats passed on CSI host-path block volumes through the direct service and verified HTTPS ingress. [Raw-block evidence](raw-block.md)
- Two users with separate namespace roles exercised Kubernetes authorization, watch revocation and reconnect in disposable K3s. Browser sign-in through Dex, permitted and denied reads, logout and post-logout denial passed. [OIDC setup](oidc.md)
- A separate Helm installation loaded signed packages, projected missing fields, rejected an inconsistent kind and denied another namespace. Removing the packages returned 404 and preserved the test Issuer. Repeat with `scripts/e2e/modules.py`. [Module contract](modules.md)
- The REST and MCP parity suite used two identities, real SDK clients and local TLS services for the authorization and Kubernetes endpoints. It checked namespace denial, revoked access and invalid OAuth inputs. [Integration setup](../integrations/mcp/README.md)
- The marketplace qualification exercised standalone installation, interruption and recovery, dependency retention, webhook failure, certificate issuance, Flux bootstrap, reconciliation and Git revert. The administrator invokes the standalone lifecycle separately. [Marketplace evidence](marketplace.md)

## Interface and resource checks

Chromium exercised upload, attachment, stale selection, access denial, pod logs, mobile navigation, cleanup confirmation, session expiry and a 1,002-VM list. The local read-only service loaded the real dashboard, VM, disk, workload and marketplace pages. All 15 RC4 Playwright cases and four frontend unit tests passed locally. Both Go race suites, vet, chart lint and module conformance passed.

A macOS ARM64 loopback test streamed 8 GiB through the production HTTP handler to a synthetic TLS receiver. Peak process RSS increased by 851,968 bytes compared with its 8 MiB control. This process included the generator and receiver. Hardware measurements and repeatable workload definitions are in the [performance guide](performance.md).
