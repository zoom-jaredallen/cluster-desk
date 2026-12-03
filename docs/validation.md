# Cluster Desk qualification · 3 December 2026

## Native release

GitHub Actions built and started Linux ARM64 and AMD64 images on their respective native runners. The first release candidate exposed a browser assertion that still selected a boot disk by name and an intermittent startup connection reset. The second passed both builds, Chromium checks and publication. The public image index resolved on both lab architectures. GitHub CLI verified the index provenance and each offline archive against the repository and tag. [Release workflow](https://github.com/zoom-jaredallen/cluster-desk/actions/runs/47038268554)

| Artifact | Digest |
| --- | --- |
| `ghcr.io/zoom-jaredallen/cluster-desk:0.1.0-rc.2` | `sha256:b26a40a7cf770e5f326c209ba8a0aa7b2d39a59b84b30f790e3b7aaaa7357e42` |
| Linux ARM64 | `sha256:45047db10ca390d264174a8fe9d22b83a21c878387ab551c71f7c074502e10dc` |
| Linux AMD64 | `sha256:0cd7705c7b63e9b021af568967f4a00e200b38c1d58d96467dd43fb0679d5cb5` |

An offline ARM64 rehearsal imported a local archive into disposable K3s, installed the bundled chart with image pulls disabled and reached Ready. The workflow includes SPDX inventories for each native image and the frontend lockfile. [Offline installation](offline.md)

## Controller workflows

- Mixed lab testing used K3s v1.36.3+k3s1, KubeVirt v1.9.1 and CDI v1.66.1. Both guest architectures booted under KVM, exposed their attached ISO and reached serial login. The filesystem PVC hashes matched the expanded QCOW2 bytes and original ISO byte ranges. See the source-build details, interrupted transfer, Helm rollback and console measurements in the [sandbox report](sandbox-validation.md).
- A real raw-block claim bound on Longhorn after Cluster Desk supplied an explicit access mode. The CDI worker ran as UID 107 and could not open the device. The same access check failed on all six storage-capable ARM64 nodes. The AMD64 worker lacked this CSI driver. The shared node runtime remains an infrastructure dependency.
- Two users with separate namespace roles exercised Kubernetes authorization, watch revocation and reconnect in disposable K3s. Browser sign-in through Dex, permitted and denied reads, logout and post-logout denial passed. [OIDC setup](oidc.md)
- A separate Helm installation loaded signed packages, projected missing fields, rejected an inconsistent kind and denied another namespace. Removing the packages returned 404 and preserved the test Issuer. Repeat with `scripts/e2e/modules.py`. [Module contract](modules.md)
- The REST and MCP parity suite used two identities, real SDK clients and local TLS services for the authorization and Kubernetes endpoints. It checked namespace denial, revoked access and invalid OAuth inputs. [Integration setup](../integrations/mcp/README.md)
- The marketplace qualification exercised standalone installation, interruption and recovery, dependency retention, webhook failure, certificate issuance, Flux bootstrap, reconciliation and Git revert. The administrator invokes the standalone lifecycle separately. [Marketplace evidence](marketplace.md)

## Interface and resource checks

Chromium exercised upload, attachment, stale selection, access denial, pod logs, mobile navigation, cleanup confirmation, session expiry and a 1,002-VM list. The local read-only service loaded the real dashboard, VM, disk, workload and marketplace pages. Browser plugin not available. The repository Playwright harness ran these checks.

A macOS ARM64 loopback test streamed 8 GiB through the production HTTP handler to a synthetic TLS receiver. Peak process RSS increased by 851,968 bytes compared with its 8 MiB control. This process included the generator and receiver. Hardware measurements and repeatable workload definitions are in the [performance guide](performance.md).
