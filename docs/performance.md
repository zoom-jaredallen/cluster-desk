# Small-node measurements

## Release candidate 3 · 3 December 2026

The public image ran on a Radxa CM5 (ARM64, Debian 12) and an AMD64 worker (Debian 13), each with about 31 GiB of reported memory. Both used the chart’s 256 MiB pod memory limit. A Raspberry Pi 4 still needs a separate run. Chrome 158 on macOS used a 1280 × 720 Playwright viewport. The initial JavaScript payload was about 85 KiB gzip. Both console clients load on demand. [Image and cluster versions](validation.md) · [Kubelet samples](evidence/rc3-pod-samples.csv)

### Quiet inventory

| Profile | Peak RSS | Peak working set | Final five-minute CPU | Forwarded p95 |
| --- | ---: | ---: | ---: | ---: |
| ARM64 | 8.18 MiB | 9.02 MiB | 2.42 m | 146.9 ms |
| AMD64 | 10.55 MiB | 12.51 MiB | 0.61 m | 186.4 ms |
| ARM64 with VM and workload modules disabled | 7.89 MiB | 8.65 MiB | 2.16 m | 157.4 ms |

One namespace reader held an event stream and requested inventory 60 times over ten minutes. The namespace held zero guest and disk rows. Node and metrics reads were denied, leaving four permitted watch kinds in the full profile. A second in-cluster client briefly overlapped the two full profiles. It reused one HTTP connection and measured 60 warm requests at three-second intervals. Its p95 was 39.5 ms on ARM64 and 46.0 ms on AMD64. The disabled profile retained disk access. Disabling disks as well left this account with no readable inventory and returned 403.

Both full profiles met the 96 MiB and 25 millicore targets for this scope. A previous RC2 ARM64 port-forward run exceeded the 350 ms latency target at 454.7 ms. An initial direct connection to that ARM pod was refused. A fresh ARM placement with an explicit ingress peer passed. Placement, transport and concurrent lab activity varied between runs.

### Active inventory

Each management pod served five Chromium sessions for 30 minutes. A separate pod simulated the Kubernetes API with 100 VMs and 300 PVCs across two namespaces. A serial echo client renewed its ticket every nine minutes. Both management pods finished with zero restarts. [Client measurements](evidence/rc3-client-results.json)

| Architecture | Peak RSS | Peak working set | Slowest first view | Warm inventory p95 | Warm requests | Serial echoes |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| ARM64 | 12.61 MiB | 13.58 MiB | 841 ms | 237.7 ms | 1,085 | 1,736 |
| AMD64 | 15.46 MiB | 23.02 MiB | 417 ms | 196.4 ms | 1,066 | 1,717 |

Both passed the 192 MiB RSS, two-second first-view and 350 ms warm-response targets in this workload. First view ends when the resource count becomes visible. Response timing includes the port-forward. The AMD64 figures use a complete repeat after the initial browser driver was stopped during diagnosis. The serial client started separately, so its timing window differs slightly from the browser run. Real guest startup and console behaviour are covered in the [sandbox report](sandbox-validation.md).

### Large upload

The ARM64 release streamed an 8 GiB padded ISO through the application and the real CDI HTTPS proxy. Longhorn provisioned 8,684 MiB each for target and scratch. CDI reached Succeeded. A separate read-only pod hashed exactly 8,589,934,592 bytes and matched the source SHA-256 `3aa1b5288e94f1750e02faf0128e4705447cab41413db3fd16cbc6b00ab9d615`.

The same pod’s sampled RSS peaked at 7.30 MiB immediately before the run and 7.44 MiB during transfer, a 0.14 MiB increase against the 32 MiB budget. Kubelet sampling can miss short peaks. This run used a kubectl SPDY forward. An earlier forward stalled during the RC2 test. Repeating with `KUBECTL_PORT_FORWARD_WEBSOCKETS=false` passed on both releases. The separate [HTTPS ingress test](raw-block.md) used smaller files.

## Reproduce the measurements

Run each scenario in an isolated namespace on the intended hardware. Record node model, architecture, RAM, cluster version, image digest and the browser/network path. Use an existing administrator connection for kubelet summaries. The application needs no permission to proxy node requests.

### Quiet service

Install the chart on the selected node and forward the service HTTP port to loopback. Create a dedicated test ServiceAccount with list/watch on PVCs, VMs, VMIs and DataVolumes in its namespace. Add node visibility only if the test identity already has that scope. Run both samplers together.

```sh
make bench-pi NAMESPACE=desk-test POD=APP_POD BENCH_ARGS="--seconds 610" > pod.csv
python3 scripts/bench-watch.py desk-test reader 18080 --seconds 600
```

Use the final five minutes of cumulative CPU nanoseconds divided by elapsed sample nanoseconds, multiplied by 1,000 for millicores. Use the kubelet CPU timestamp because successive queries can return the same sample. Record RSS and working set independently. Exclude restarted pods.

### Active service

Install the chart in a fresh namespace with the desired architecture selector and limits. The fixture setup derives the image and scheduling settings from that Deployment, creates a synthetic HTTPS API and starts an isolated copy of the application. Use a cluster enforcing NetworkPolicy. The test pod trusts a private fixture CA and has no mounted API token. It accepts synthetic browser identities for this exercise.

```sh
python3 scripts/performance/setup.py desk-test cluster-desk
kubectl -n desk-test port-forward pod/load-cluster-desk 18081:8080
```

In separate terminals, run the following concurrently. Install the web dependencies and Python websocket-client first. Set CHROME_BIN to a local Chromium executable.

```sh
python3 scripts/bench-pod.py desk-test load-cluster-desk --seconds 1870 > active.csv
python3 scripts/performance/serial.py 18081 --seconds 1860
node web/scripts/soak.mjs 18081 1800
```

Five Chromium contexts render 100 simulated VMs across two namespaces, with 300 bound claims. Metadata invalidations trigger periodic refreshes. A separate serial client checks binary echoes and renews its connection before the session deadline. The fixture runs in a separate pod. Report API response timing including port-forward latency separately from guest console latency. Check pod restart counts and OOM status after the run.

### Upload memory

Use the real CDI endpoint and a write-enabled chart in a disposable namespace. Supply a small valid ISO, a sparse-file-capable local filesystem, an Immediate filesystem storage class with Delete reclaim policy and sufficient temporary space in the cluster. Start the pod sampler first. The driver extends the ISO to 8 GiB, calculates its source digest, uploads it and compares the same byte range in the resulting PVC. It removes its own generated namespace on exit.

```sh
python3 -B scripts/e2e/large_upload.py --kubeconfig /path/to/kubeconfig --app-namespace desk-test --release cluster-desk --storage-class CLASS --iso /path/to/fixture.iso
```

To exercise an ingress instead, pass the trusted HTTPS origin and optional CA as described in the [ingress test](raw-block.md).

For a local relay-only control, set `CLUSTERDESK_RELAY_BYTES=8589934592` and run `go test -run TestUploadRelayVolume ./internal/app`. Its receiver discards the TLS stream. Remove the dedicated benchmark namespace after collecting the results.

### Interrupted transfer rehearsal

For the disposable caller-profile environment above, add `--size-gib 1 --interrupt-after-mib 8` to the large upload command. This disconnects once after the prefix, waits for the same DataVolume to report UploadReady, then sends the complete file and checks the PVC digest. Choose a positive offset smaller than the padded image. Omit both switches for the original uninterrupted 8 GiB run. A retry transfers the entire file again. Allow time for CDI to release the previous request.
