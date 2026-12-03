# Cluster Desk qualification · 3 December 2026

## Current preview · v0.3.0-rc.3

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
