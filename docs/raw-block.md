# CSI raw-block upload qualification

This test exercises the Cluster Desk REST upload path, CDI conversion and raw PVC contents on a disposable single-node ARM64 cluster. The outer KubeVirt guest isolates the container runtime and CSI driver. Its boot disk uses a filesystem volume. Each run provisions two test PVCs inside the guest.

## Result on 3 December 2026

**Passed through HTTPS ingress and a direct service port-forward.** Cluster Desk created each DataVolume (201), rejected a duplicate name (409) and accepted the UID-bound content request (202). In each run both DataVolumes reached `Succeeded`. Their 1 GiB ReadWriteOnce PVs reported `Block`, `Bound` and CSI driver `hostpath.csi.k8s.io`. Independent read-only verifier pods matched both expected SHA-256 digests.

| Input | File bytes | Bytes verified from offset zero | SHA-256 of verified bytes |
| --- | ---: | ---: | --- |
| CirrOS 0.6.3 ARM64 QCOW2 | 25,166,336 | 117,440,512 | `b9778d19cafa38f17fbb4ff8364b8b934017d8828b7217e54a2ed3aba236be13` |
| ISO | 921,600 | 921,600 | `12328859318cecbc05dd7d2062a7b5d367330d1593cf077d97d3249fb93677bd` |

The input QCOW2 SHA-256 was `611879b8299363fe60ff0f84982e4da08e63f476e8481170223db982959783cb`. A separate `qemu-img convert` produced the reference raw digest. The ISO reference came directly from the input file. See [fixture provenance and the shared Longhorn result](sandbox-validation.md).

- **Release** — `ghcr.io/zoom-jaredallen/cluster-desk:0.1.0-rc.2`. The running pod reported image ID digest `sha256:b26a40a7cf770e5f326c209ba8a0aa7b2d39a59b84b30f790e3b7aaaa7357e42`.
- **Guest** — K3s v1.34.13+k3s1, containerd v2.2.10-k3s1, CDI v1.66.1, CSI host-path plugin v1.17.1. The uploader ran as UID 107. The CRI reported device ownership from the pod security context enabled. Only the disposable guest used this runtime change.
- **Streaming** — Traefik 3.7.15 terminated TLS with a private test CA. The client verified the certificate and hostname. It paused after sending 4 MiB of QCOW2. During the pause the dedicated CDI upload pod's received-byte counter rose from 520 to 4,230,024 in kubelet summary statistics. The client then sent the remainder. This confirms delivery to CDI before the complete request reached ingress.
- **Failure handling** — A separate 1 MiB ingress limit returned 413 for the QCOW2 and the disk remained UploadReady. The normal route accepted the retry. An overlapping service upload got 429 while the first transfer was active. The sequential service run then passed both digests.

After both runs, the disposable VM and namespace were deleted. Both outer persistent volumes and their Longhorn volumes were confirmed absent. No shared runtime or ingress configuration changed.

This qualifies the upload and readback paths with loop-backed CSI storage. Shared storage drivers, other node runtimes, booting these specific PVCs and larger ingress payloads need their own checks.

## Reproduce the environment

1. Provision an isolated ARM64 Ubuntu 24.04 guest with two vCPUs, 4 GiB RAM, 20 GiB storage, loop-device support and outbound registry access. Install K3s and use a kubeconfig targeting this guest for every subsequent command.
2. In the disposable guest's K3s containerd v3 configuration template (`/var/lib/rancher/k3s/agent/etc/containerd/config-v3.toml.tmpl`), enable `device_ownership_from_security_context = true` under `plugins.'io.containerd.cri.v1.runtime'`. Restart the guest's K3s service, verify the effective setting with `sudo k3s crictl info` and wait for the node to become Ready. CDI's non-root uploader needs write access to the mapped block device. [K3s containerd configuration](https://docs.k3s.io/advanced#configuring-containerd) · [containerd CRI configuration](https://github.com/containerd/containerd/blob/main/docs/cri/config.md)
3. Deploy the upstream CSI host-path test driver and its provisioner and attacher RBAC. Use a single replica with the node registrar, liveness probe, attacher and provisioner. Define an Immediate-binding StorageClass named `raw-local` with provisioner `hostpath.csi.k8s.io` and reclaim policy `Delete`. This driver provisions loop-backed block devices for testing. [Kubernetes CSI host-path example](https://github.com/kubernetes-csi/csi-driver-host-path/tree/v1.18.0/deploy/kubernetes-1.34)
4. Install CDI with a filesystem scratch class such as K3s `local-path`. Wait for the CDI resource to report Available. Copy the upload proxy signer bundle into the Cluster Desk namespace and configure `uploadCA.configMap`, `uploadCA.key` and `CLUSTERDESK_UPLOAD_PROXY=https://cdi-uploadproxy.cdi.svc`. Use the release image in the repository chart with writes enabled.

From the repository root, with `GUEST_KUBECONFIG` set to the disposable guest's kubeconfig, install Cluster Desk as follows. The copied public CA is a snapshot for this short test. Refresh it if the signer rotates.

```sh
export KUBECONFIG="${GUEST_KUBECONFIG:?set the disposable guest kubeconfig}"
kubectl create namespace desk-qualification
kubectl -n cdi get configmap cdi-uploadproxy-signer-bundle \
  -o jsonpath='{.data.ca-bundle\.crt}' |
  kubectl -n desk-qualification create configmap desk-upload-ca \
    --from-file=ca-bundle.crt=/dev/stdin
helm install cluster-desk deploy/chart -n desk-qualification --wait \
  --set image.repository=ghcr.io/zoom-jaredallen/cluster-desk \
  --set image.tag=0.1.0-rc.2 --set allowWrites=true \
  --set uploadCA.configMap=desk-upload-ca --set uploadCA.key=ca-bundle.crt \
  --set 'env[0].name=CLUSTERDESK_UPLOAD_PROXY' \
  --set 'env[0].value=https://cdi-uploadproxy.cdi.svc'
```

## Verify both payloads

Run the media harness below with an independent raw disk digest. It creates a temporary namespace and scoped operator account, requests Block DataVolumes through Cluster Desk, checks duplicate-name rejection, uploads the files and waits for CDI to reach Succeeded. A separate pod reads each block device through `volumeDevices`. The harness compares the expanded QCOW2 virtual byte range and the original ISO byte range, excluding capacity padding. Remove the disposable cluster after collecting results.

```sh
qemu-img convert -O raw "$QCOW2" reference.raw
raw_hash=$(sha256sum reference.raw | cut -d' ' -f1)
python3 -B scripts/e2e/media.py --kubeconfig "$GUEST_KUBECONFIG" \
  --app-namespace desk-qualification --storage-class raw-local --block \
  --qcow2 "$QCOW2" --raw-sha256 "$raw_hash" --iso "$ISO" --timeout 360
```

## Exercise an HTTPS ingress

Point the media harness at the **trusted Cluster Desk origin for the same disposable cluster**. It sends a short-lived operator bearer token to that origin. Append `--ingress-url https://desk.test --ingress-ca /path/to/test-ca.crt` to the command above, omitting the CA flag for a publicly trusted certificate. This skips the service port-forward, validates the server certificate and hostname, and uses the same readback checks. The optional VM console probe requires the service forward.

For the ingress test, use an HTTPS-only Traefik route to port 8080 of the Cluster Desk Service. Allow ingress from the Traefik pods in their namespace through the chart's `networkPolicy.allowedPeers`. Leave request buffering off on the upload route. For a separate size-limit check, attach a Traefik buffering middleware with `maxRequestBodyBytes: 1048576` to a second test hostname. Send a larger fixture there while the disk is UploadReady. Expect HTTP 413 and confirm the disk stays UploadReady before retrying on the streaming route.

To check streaming independently, pause the client partway through the upload. Compare the upload pod's `network.rxBytes` before sending and while paused using the disposable node's kubelet summary statistics. Allow time for the sample to refresh. Resume the client and check the final digest. Use the cluster operator's existing monitoring access for this observation. The media harness itself runs the full upload and readback without pausing.
