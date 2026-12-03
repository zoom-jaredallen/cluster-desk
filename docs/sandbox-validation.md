# Sandbox validation · 3 December 2026

Cluster Desk uploaded, attached and booted disks on native ARM64 and AMD64 KVM hosts. Both guests reached serial login. The filesystem runs passed. Raw-block uploads and readback passed on isolated CSI storage. Longhorn device permissions blocked raw uploads in the mixed lab.

## Environments

| Run | Platform | Scope |
| --- | --- | --- |
| Disposable local cluster | ARM64 Colima, K3s v1.34.13+k3s1, Helm 3.19.0 | Native application image, real API authorization and watch revocation, CDI installed without KubeVirt |
| Mixed hardware lab | K3s v1.36.3+k3s1, KubeVirt v1.9.1, CDI v1.66.1 | Dedicated namespaces, ARM64 application pod, ARM64 and AMD64 KVM guests |
| ARM64 guest storage | Longhorn, Immediate, Filesystem, ReadWriteOnce | Two completed DataVolumes |
| AMD64 guest storage | K3s local-path, WaitForFirstConsumer, Filesystem, ReadWriteOnce | Cluster Desk bound both claims on the reviewed AMD64 node and applied its existing scheduling toleration. |

The mixed lab used development builds. A Helm post-renderer mounted the ARM64 executable from temporary ConfigMaps into BusyBox 1.36.1 pods. This allowed successive fixes to run without publishing images. The final application binary used for local-path testing had SHA256 `04dccf60d9d79edda3c141a721caf2c325b0839fc6b59fca558a2f79d321d9dc`. Release image and browser checks have their own evidence. These API runs used a loopback Kubernetes port-forward, short-lived namespaced ServiceAccount credentials and the CDI upload proxy over verified in-cluster HTTPS.

## Authorization and watches

Two identities had disjoint namespace Roles. Each saw its own disk and could fetch its details. Both cross-namespace detail requests returned 403 and anonymous inventory returned 401. A change in the other namespace produced no invalidation during the observation window. An authorized change produced a disk invalidation without row data.

After removing one RoleBinding, the detail request returned 403 and its existing SSE connection closed in 27.5 seconds locally and 27.6 seconds in the mixed lab. Reconnecting with the revoked identity produced no inventory events. The second identity still received its initial invalidation.

## Upload byte verification

The client sent each file through Cluster Desk. CDI issued the upload authorization and reconciled the DataVolume to Succeeded. A separate read-only verifier mounted each completed PVC and hashed the indicated prefix of `disk.img`. For QCOW2, an independent `qemu-img convert -O raw` supplied the expected digest. ISO checks covered the original byte count before PVC padding.

| Input | Uploaded bytes | Verified bytes | Expected and observed SHA256 |
| --- | ---: | ---: | --- |
| CirrOS 0.6.3 ARM64 | 25,166,336 | 117,440,512 | `b9778d19cafa38f17fbb4ff8364b8b934017d8828b7217e54a2ed3aba236be13` |
| CirrOS 0.6.3 AMD64 | 21,692,416 | 117,440,512 | `809dc3e0e993cd8ec736e28d55b8356ccc4ee9051cad9ad1be66fad9a79470f1` |
| Small ISO attached on both architectures | 921,600 | 921,600 | `12328859318cecbc05dd7d2062a7b5d367330d1593cf077d97d3249fb93677bd` |
| Alpine virt 3.22.2 AMD64 installer | 68,157,440 | 68,157,440 | `b6c45d69829b1b0416ada798353805099d57b8bef9093b85a8319fe5373595d5` |

The small ISO was generated locally with a text file and volume label ISO_SOURCE. Its timestamp affects the digest. Both downloaded QCOW2 files matched the published source checksums. The independently reproducible installer can serve as the ISO fixture. [CirrOS checksums](https://download.cirros-cloud.net/0.6.3/SHA256SUMS) · [Alpine checksum](https://dl-cdn.alpinelinux.org/alpine/v3.22/releases/x86_64/alpine-virt-3.22.2-x86_64.iso.sha256)

**Capacity and recovery.** Duplicate upload names returned 409. A real 2 GiB virtual QCOW2 submitted to a 1 GiB target exceeded the available 1,067,712,512 bytes. CDI rejected it and kept the disk in UploadReady. Restarting the app Deployment after transmitting 4 MiB of the Alpine ISO broke the HTTP connection. The replacement pod read UploadReady for the same DataVolume UID. Resending the entire file reached Succeeded and reproduced the installer hash above.

**Raw block in the mixed lab.** Explicit ReadWriteOnce fixed the initial missing StorageProfile access mode. Longhorn then bound the 1 GiB Block PVC and filesystem scratch. The upload worker ran as UID 107 with fsGroup 107. Its block device had owner 0, group 6 and mode 0660. The worker could not open it, reported available capacity −1 and returned HTTP 400 upstream. A separate read-only fixture reproduced the permission denial on the six ARM64 nodes eligible for Longhorn. The AMD64 node lacked that CSI driver. An isolated guest with runtime device ownership enabled passed direct service and HTTPS ingress uploads. Read-only verifiers matched both hashes. [Isolated CSI test](raw-block.md) [CDI device ownership notes](https://github.com/kubevirt/containerized-data-importer/blob/main/doc/block_cri_ownership_config.md)

## Placement and identity

The AMD64 node requires a NoSchedule toleration and has node-local storage. In the first run, test infrastructure provided a first consumer and added the node toleration. A repeat used the application's placement APIs. The dedicated namespace identities lacked cluster-level Node reads. A loopback local-profile instance using the lab kubeconfig reviewed the named node, requested binding and created the placed VM. The scoped in-cluster identity handled uploads, attachment, start, console and stop. Both profiles targeted the same disposable namespace.

The app rejected a stale node UID and an omitted toleration with 409. Retrying each valid bind returned its original Job. Both Jobs completed, the claims progressed from WaitForFirstConsumer to UploadReady, and the two uploaded PVC digests matched. The VM scheduled on the reviewed AMD64 worker, retained the requested toleration and reached the serial prompt. Two VNC connections returned full frames.

**ARM64 repeatability.** During a repeat run, QEMU failed twice while programming KVM registers on an ARM64 worker. The controller retried and the guest reached Ready, serial login and both VNC checks on the same worker. Include startup retries when interpreting readiness on this hardware.

## VM lifecycle and console

- The app created halted VMs, attached the same-namespace ISO as a read-only SCSI CD-ROM and started each VM. Both launchers requested a KVM device. A stale disk UID and a stale VM UID each returned 409. Repeating a valid attachment kept a single device. Another namespace's identity received 403 for attachment and console issuance.
- A real KubeVirt dry-run reproduced HTTP 406 on JSON-only lifecycle requests. Accepting an empty response produced 202. Both start and stop were then exercised through the application.
- The test added a NoCloud seed disk to shorten CirrOS metadata discovery. Serial logins returned `aarch64` and `x86_64`. Guest commands identified the root filesystem and the attached ISO label. Each capture below is an unedited framebuffer read through a fresh app VNC connection after writing the guest command output to its display. [ARM64 guest](evidence/arm64-guest.png) · [AMD64 guest](evidence/amd64-guest.png)
- A separate AMD64 VM booted the uploaded Alpine ISO. The test removed the guest network and disabled automatic interface attachment before start. Keyboard input through the app VNC connection opened the installer and reached keyboard selection. [Installer before networking](evidence/networkless-installer.png)
- A second VNC connection obtained a fresh frame. Stopping a guest closed its live socket. Requesting another ticket after its VMI disappeared returned 404.
- With a running ARM64 guest, Helm upgraded the application's CPU request and rolled back to the original values. Revisions 1, 2 and 3 retained the VM, running VMI, both DataVolumes and both PVC UIDs. The guest remained accessible after rollback.

## Console latency

The client used the same 1280 × 800 Alpine installer and raw RFB encoding over both routes. Each run alternated ten typed characters and ten backspaces. Timing ran from queuing the key event until the decoded framebuffer changed in the prompt row. The comparison excluded the cursor underline and checked that each backspace restored the original prompt. The shaped runs queued each direction independently at 10 Mbit/s with 40 ms added propagation time each way.

| Route | Added RTT | Median | p95 |
| --- | ---: | ---: | ---: |
| Cluster Desk through port-forward | 0 ms | 105.24 ms | 154.00 ms |
| virtctl 1.9.0 VNC proxy | 0 ms | 88.48 ms | 131.58 ms |
| Cluster Desk through port-forward | 80 ms | 255.40 ms | 790.01 ms |
| virtctl 1.9.0 VNC proxy | 80 ms | 177.00 ms | 362.18 ms |

These samples measure a text echo on one network path per client. They exclude connection setup and browser paint. Desktop motion, terminal scrolling, browser CPU and decoder choice require independent measurements. p95 uses nearest rank. Byte counts cover the RFB exchange observed for each key. [Raw samples](evidence/console-latency.jsonl)

## Repeat the checks

Use Python 3.9+, kubectl, a dedicated write-enabled Cluster Desk release and a kubeconfig authorized to create disposable namespaces and their test resources. The harness port-forwards the chart's HTTP service on port 8080. Set the chart's upload proxy to `https://cdi-uploadproxy.cdi.svc` and mount the public CA from the CDI namespace's `cdi-uploadproxy-signer-bundle` ConfigMap using `uploadCA.configMap` and `uploadCA.key=ca-bundle.crt`.

For a fresh Docker-backed ARM64 or AMD64 K3s, build or import a tagged application image into Docker. The first local installation completed with native container snapshots. One bootstrap timed out waiting for CDI during workstation contention. A clean replay with the default snapshotter brought up CDI and the chart. A Node reader retrieved the ARM64 host inventory on this cluster without KubeVirt installed. Supply matching CDI operator and custom resource manifests with accessible images. The bootstrap uses Docker, jq, kubectl and Helm. It prints the new kubeconfig and a removal command for its own container. Use its `desk-e2e-immediate` storage class for the media-only checks. [Bootstrap](../scripts/e2e/local-k3s.sh)

```sh
CDI_OPERATOR_FILE=./cdi-operator.yaml CDI_CR_FILE=./cdi-cr.yaml \
  DESK_IMAGE=cluster-desk:local scripts/e2e/local-k3s.sh
```

For native guest checks, install the optional WebSocket and PNG dependencies in a virtual environment. Set the environment variables below to a dedicated kubeconfig, application namespace, matching guest image and ISO. The raw digest must match the complete expanded virtual disk. A supported example is the ARM64 digest in the table.

```sh
python3 -m pip install websocket-client==1.9.0 Pillow==11.3.0
make test-e2e E2E_KUBECONFIG="$TEST_CONFIG" E2E_NAMESPACE="$APP_NS" \
  E2E_ARGS="--storage-class $CLASS --qcow2 $IMAGE --raw-sha256 $RAW_SHA --iso $ISO --boot-arch arm64 --cirros-seed --screenshot guest.png"
```

- Omit the boot, seed and screenshot flags for CDI-only runs. Use `--block` on a raw-block CSI target. The verifier hashes the corresponding device prefix.
- For the two-profile placement run, start a second Cluster Desk instance on loopback in local mode with the same test kubeconfig and writes enabled. Choose the matching image and digest, set `--boot-arch amd64`, and pass `--placement-node "$NODE" --placement-port "$LOCAL_PORT"`. The test reviews the node and requests application-created binding Jobs for delayed classes. CDI must already be schedulable there.
- To repeat the interruption experiment, run `python3 scripts/e2e/restart.py --kubeconfig "$TEST_CONFIG" --app-namespace "$APP_NS" --storage-class "$CLASS" --iso "$ISO"` with an immediate-binding class and an ISO larger than 4 MiB. This restarts the selected application Deployment.
- Add `--helm-rollback` only on a disposable application release. It performs a real upgrade and rollback. The default release name is `cluster-desk`. The media script removes its temporary namespace on exit unless `--keep` is set.
- To repeat the latency measurement, open a dedicated Alpine installer at the empty keyboard layout prompt on the final text row. The script sends actual keys. Set the namespace and guest name for this fixture and select a ServiceAccount authorized to open its console. The direct path also requires virtctl access through the selected kubeconfig.

```sh
python3 scripts/e2e/rfb_bench.py --kubeconfig "$TEST_CONFIG" --app-namespace "$APP_NS" \
  --namespace "$GUEST_NS" --guest "$VM" --subject "$ACCOUNT" --pairs 10
```
