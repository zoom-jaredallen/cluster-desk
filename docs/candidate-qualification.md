# 1.0 candidate qualification

The candidate covers the [0.5–1.0 implementation milestones](superpowers/plans/2026-12-03-release-roadmap.md). Use the [release record](validation.md) for published digests. Treat migration on heterogeneous-core RK3588 hosts as experimental.

## Mixed lab on 3 December 2026

K3s 1.36.3+k3s1, containerd 2.3.2-k3s2, KubeVirt 1.9.1, CDI 1.66.1 and Longhorn 1.12.1. The ARM64 hosts ran kernel 6.1.84-8-rk2410. The single AMD64 host ran 6.12.101+deb13-amd64. Feature tests used development builds on loopback against disposable resources. A separate Helm rehearsal used the signed release. These checks do not certify a managed ingress deployment or a particular RBAC profile.

| Workflow | Observed result |
| --- | --- |
| VM administration | The [0.5 record](validation.md) covers live administration. The integrated suite rechecked role restrictions, bulk power, reviewed edits and deletion in Chromium. |
| Snapshot rollback | Wrote one marker, took a CSI snapshot, changed the marker and restored the stopped original twice in separate trials. Verified historical contents on the replacement claim and the original VM identity. A later review refused to treat the replacement claim as the original. Removed the test snapshots. |
| Images | Imported CirrOS 0.6.3 ARM64 QCOW2 over HTTPS. The imported disk and independent copy matched SHA-256 `b9778d19cafa38f17fbb4ff8364b8b934017d8828b7217e54a2ed3aba236be13` over 117440512 expanded bytes. The copy expanded to 3 GiB after a writable mount. An active consumer blocked deletion. A separate pinned registry import succeeded and the first MiB was readable. No full registry checksum was recorded. |
| Delayed binding | The server admitted both generated Job shapes in dry runs. Tests check read-only PVC requests, device versus mount mapping, ownership and placement. A live delayed-binding block CSI class remains unqualified. See [earlier raw block checks](raw-block.md). |
| Networking | Published VM-lifetime and instance-lifetime ClusterIP Services, observed ready endpoints and withdrew both. Created and removed an unattached bridge definition. No new host bridge, external listener, guest protocol or cross-network connectivity was tested. |
| Monitoring | A deliberately unschedulable VM produced placement guidance. A real failed launch produced KVM register findings for the VM and instance. Scraped namespace-filtered Prometheus samples. A regression fixture covers retained migration failures. |
| Pools | On both architectures, created an empty stateless pool, paused and resumed reconciliation, reached one ready native instance, scaled to zero and removed the pool. This checks controller readiness. Guest applications and durable pool disks were outside the test. |
| Migration | One ARM64 fixture timed out before boot. Two others eventually ran, but both destination QEMU processes failed to initialize CPU registers. No successful migration in this series. Cancellation is covered by fixtures. There was no second AMD64 host. |

## Repeat run and packaged upgrade

The [repeatable suites](milestone-testing.md) passed storage, monitoring, networking and pool checks. Both native architectures passed the Service and pool cases. ARM64 needed launch retries after register errors. The AMD64 Service run used the explicit network placement option added to the test runner on main after the tag.

In a disposable read-only Helm release on ARM64, installed 0.5.0-rc.1, upgraded to the verified 1.0.0-rc.1 index, then rolled back to the original chart and digest. Each revision became ready, served health checks and returned 401 for anonymous inventory. The candidate also served the dedicated readiness endpoint. Removed the test release. This rehearsal did not exercise persistent history recovery.

After cleanup the lab had no test guests, pools, Services, storage claims or retained PVs. Existing VM UIDs and generations and running instance UIDs and phases matched the baseline. The existing Flux installation remained on the previous preview.

## Registry readback follow-up

The [registry suite](milestone-testing.md) on main imported both platform manifests from `quay.io/kubevirt/cirros-container-disk-demo`. Both PVCs matched independent local QCOW2 conversions over all 117440512 raw bytes. Verification excluded CDI padding. Both test disks and their claims were removed.

| Guest | Child manifest SHA-256 | Raw SHA-256 |
| --- | --- | --- |
| ARM64 | `fbd1aa3148e2364ca438ff918dfc2a71ce548156e7e0a8de7319e5aed115d5a4` | `79ff78f8cdc19a98cea928277a7777caaee368a0b143b8d44b8f568fd0d8bb8c` |
| AMD64 | `e2a45211b1f4a73e40b5356e503786c6dc7b5fb003b5d1d4ffa0a450a3dfdefe` | `f6cf80deee39c2b007b3f2ad6b93018b220738e905186737afff8645450e414c` |

## Rotation, recovery and interrupted upload

The signed RC1 chart passed the [managed recovery rehearsal](operations.md) on Longhorn. Both projected certificates changed on the same pod. The replacement ingress certificate worked and the old one was rejected. The first activity record survived a restart. A separate claim restored from the snapshot contained the first request ID, excluded the later one and accepted another record. The test simulated the ingress peer over loopback. It did not rotate production certificates or exercise off-cluster disaster recovery.

Through the existing Traefik deployment on 0.5, a client disconnected after 8 MiB of a padded 1 GiB ISO. CDI reported UploadReady. A full retry to the same DataVolume succeeded. A read-only pod matched all 1073741824 bytes against SHA-256 `ffe340e65f8dac75f858c4039575ce54883422ba2372365cd42ea4d3244999f4`. The final marker ensured the check included the tail. The test disk was removed. Browser tests separately cover checking completion, retrying and refusing a replaced disk.

## Before a stable release

- Reproduce reliable cold boots, restarts and workload continuity on compatible ARM64 hosts. Test migration and cancellation with two matched hosts per architecture. Do not infer CPU compatibility from the architecture label alone.
- Exercise delayed block binding on a supporting CSI driver, interrupted uploads through the candidate ingress, guest connectivity and storage recovery on the intended infrastructure.
- Repeat ingress access, issuer-driven certificate renewal, independent backup recovery, console reconnection and sustained small-host measurements against the intended release. See [operations](operations.md), [performance](performance.md) and the [repeatable lab suites](milestone-testing.md).

Keep existing workloads on their reviewed configuration until the applicable checks pass. Roll back application releases independently of guest and disk recovery.
