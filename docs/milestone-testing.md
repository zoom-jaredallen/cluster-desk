# Live milestone qualification

Run these opt-in checks from the repository root on a trusted workstation with
Python 3.9+, kubectl and the Cluster Desk binary under test. Supply a dedicated
kubeconfig whose current context points at your test cluster and an existing
disposable namespace with no concurrent writers. The runner starts a temporary
write-enabled loopback server. Its permissions come from that kubeconfig. It
does not exercise the deployed ingress, browser or login.

Run the offline guard tests first.

```sh
python3 -B -m unittest discover -s scripts/e2e -p test_milestones.py
```

## Services and diagnostics

Set `DESK`, `TEST_KUBECONFIG` and `TEST_NAMESPACE` locally. Select one or more
suites per invocation. Use a schedulable KubeVirt node of the chosen architecture.
On main after RC1, pass `--placement-node NAME` to constrain the network guest
as well as any pool to the reviewed host. This opts the fixture into the host's
current NoSchedule tolerations. The monitoring fixture stays unschedulable.

```sh
python3 -B scripts/e2e/milestones.py --binary "$DESK" \
  --kubeconfig "$TEST_KUBECONFIG" --namespace "$TEST_NAMESPACE" \
  --arch arm64 --suite network --suite monitoring
```

- **Network** publishes a persistent ClusterIP for a stopped VM, starts the
  VM, publishes a second ClusterIP for that instance, checks ready EndpointSlices
  and lifetimes, withdraws both Services and stops the VM. No external port
  opens. Endpoint readiness alone does not prove a guest process accepts traffic.
- **Monitoring** deliberately creates an unschedulable VM. It checks for a
  placement finding, namespace-scoped VM status and node CPU and memory samples.
  This requires a functioning Kubernetes Metrics API and permissions to read
  metrics, workload state, nodes and diagnostic events.

## VM pools

Enable the VirtualMachinePool API and controller. Supply a trusted container
disk image with an explicit registry and SHA-256 digest. Repeat with each guest
architecture and a compatible image. Optionally add `--placement-node NAME`
to exercise Cluster Desk's reviewed node placement.

```sh
python3 -B scripts/e2e/milestones.py --binary "$DESK" \
  --kubeconfig "$TEST_KUBECONFIG" --namespace "$TEST_NAMESPACE" \
  --arch amd64 --suite pool --pool-image "$CONTAINER_DISK"
```

The runner pauses and resumes a zero-replica pool, requests one replica,
checks readiness and VMI architecture, verifies explicit placement if selected,
then scales down, waits for members to disappear and deletes the pool.
Guest login and application health require separate checks.

## Storage

Use CDI and a filesystem StorageClass with immediate binding, expansion and
Delete reclaim policy. Allow space for two small claims and expansion. Supply
a public HTTPS QCOW2 URL without credentials or query parameters. Its converted
raw disk must fit a 1 GiB request including filesystem overhead. Compute the
byte count and SHA-256 from an independently converted raw image before testing.
Use a trusted digest-pinned BusyBox image compatible with the storage nodes.

```sh
python3 -B scripts/e2e/milestones.py --binary "$DESK" \
  --kubeconfig "$TEST_KUBECONFIG" --namespace "$TEST_NAMESPACE" \
  --arch arm64 --suite storage --storage-class "$TEST_STORAGE_CLASS" \
  --image-url "$QCOW2_URL" --raw-bytes "$RAW_BYTES" --sha256 "$RAW_SHA256" \
  --verifier-image "$BUSYBOX"
```

This suite imports, copies and expands a disk, checks reported PVC capacity
and hashes the raw prefix of both claims to exclude CDI padding. The copied
claim mounts writable for CSI resize. The verifier only reads it. No guest
boots in this suite, so the architecture flag does not constrain pod placement.

## Failures and cleanup

Each wait defaults to 300 seconds. Adjust with `--timeout` for slow storage
or image pulls. Individual requests have their own timeouts. A failed check
or cleanup exits nonzero. Save the printed fixture names and UIDs.

The runner removes its own VM and verifier pod with UID preconditions and
foreground collection. Kubernetes collects owned Services when their VM or
instance disappears. Pool and disk cleanup uses fresh Cluster Desk reviews
and identity checks. It never deletes a namespace. An interruption, lost create
response, replacement object, unfinished import or refused review can leave
resources behind. Inspect only the printed names, compare UIDs and ownership,
then finish cleanup through the reviewed workflow. Never delete by prefix.

## Registry readback on mixed clusters

Use a public, single-platform QCOW2 container disk. Resolve the desired child
manifest with `docker buildx imagetools inspect`. An index digest can select
different content depending on where CDI runs. The runner checks the imported
bytes independently of pod placement. The architecture argument does not
select a registry platform.

Extract the pinned disk locally without starting the guest. Convert the source
with `qemu-img convert -f qcow2 -O raw input.qcow2 expected.raw`. Set
`RAW_BYTES` to the raw file length and `RAW_SHA256` to its SHA-256. Use a
trusted digest-pinned BusyBox verifier, an immediate Delete-policy class and
an image that fits the 1 GiB test claim.

```sh
python3 -B scripts/e2e/milestones.py --binary "$DESK" \
  --kubeconfig "$TEST_KUBECONFIG" --namespace "$TEST_NAMESPACE" \
  --arch arm64 --suite registry --registry-image "$PLATFORM_IMAGE" \
  --storage-class "$TEST_STORAGE_CLASS" --raw-bytes "$RAW_BYTES" \
  --sha256 "$RAW_SHA256" --verifier-image "$BUSYBOX"
```

Repeat with AMD64 and its own reference bytes. Use separate runs for different
expected content. The verifier reads the entire source-length prefix on the
PVC, excluding CDI padding. It checks image integrity only. Boot separately.

On main after RC4, add `--expand-registry-copy` to clone the imported disk,
expand the copy and verify its contents and final claim capacity. This needs
an expansion-capable storage class and space for both claims. If CSI signals
a pending filesystem resize after the verifier exits, the suite mounts the
same disposable claim once more and repeats the checksum.

## Guest connectivity and console reconnect

The opt-in connectivity suite verifies a response from inside
a guest. Use Python with `websocket-client`, a compatible KubeVirt node,
pod masquerade networking and working
cluster DNS. The test publishes only a ClusterIP. It needs permissions for test
VMs, serial consoles, Services, EndpointSlices, ConfigMaps and verifier pods.

Choose a CirrOS child manifest from the [registry readback table](candidate-qualification.md).
Set `GUEST_IMAGE` to the complete digest-pinned container reference. The
tested CirrOS build lacks an HTTP server. Supply a trusted static BusyBox
executable for the **guest** architecture. For example, extract it without
starting a container on a connected Docker workstation. Use a new temporary
directory for each architecture.

```sh
arch=arm64
tools=busybox@sha256:3c6ae8008e2c2eedd141725c30b20d9c36b026eb796688f88205845ef17aa213
dir=$(mktemp -d)
docker pull --platform "linux/$arch" "$tools"
id=$(docker create --platform "linux/$arch" "$tools" /bin/true)
docker cp "$id:/bin/busybox" "$dir/busybox"
docker rm "$id"
python3 -B scripts/e2e/milestones.py --binary "$DESK" \
  --kubeconfig "$TEST_KUBECONFIG" --namespace "$TEST_NAMESPACE" \
  --arch "$arch" --suite connectivity --guest-image "$GUEST_IMAGE" \
  --guest-busybox "$dir/busybox" --verifier-image "$BUSYBOX"
```

`BUSYBOX` is a digest-pinned verifier container suitable for the cluster's
pod architectures. The runner compresses the guest executable into a temporary
ConfigMap. CirrOS mounts it as the third VirtIO disk and serves a unique marker
containing the Linux boot ID. Two independently opened serial connections must
agree. A separate pod must read the same value three times over HTTP. Cleanup
uses fixture UIDs and waits for the instance-owned Service to disappear.

Add `--browser-console` to exercise both browser renderers against the same
disposable guest. Install the web dependencies and Chromium first. Set
`CHROME_BIN` if Chrome is outside the default macOS location and Playwright
has no bundled browser. The check reads the serial boot marker, opens the VNC
display, sends Escape, changes quality, tests fullscreen where available and
reconnects to each console. It uses the local app on loopback.

Use `--placement-node NAME` for a fixed host, including reviewed NoSchedule
tolerations. Alternatively, opt into one live migration by appending
`--migration-target NAME` once per acceptable destination in preference order.
Review CPU, kernel, storage and capacity compatibility first. This permits the
runner to submit the move automatically, including when advisory warnings
exist. Only eligible named destinations of the guest architecture qualify.
The source must use automatic placement. On completion the test checks the
instance identity, destination, serial marker and HTTP response again. A failed
move still fails the suite even when the original guest responds. Before and
after probes cannot measure interruption duration or prove uninterrupted service.

Add `--cancel-migration` to exercise cancellation on that disposable transfer.
The suite checks the instance, migration UID and destination, then uses the
app's normal pre-copy eligibility checks. A conflict requires a fresh review.
Success requires an accepted request, KubeVirt confirmation, the original
host and matching serial and HTTP results. A missed cancellation window
fails the test. Never rely on the request being fast enough to prevent a move.
