# Small-node measurements

## RC51 browser delivery compared with RC50

The same Chromium fixture opened each route from a blank document against
the production build. At 1.7 seconds after navigation the sample counted
script and stylesheet resource entries and summed the precompressed gzip
file sizes for unique local paths. Both builds used the same fixture data.
A separate cold dashboard check verified that no administration package ran.

| Route | RC50 gzip bytes | RC51 gzip bytes | Resource entries before → after |
| --- | ---: | ---: | ---: |
| Dashboard | 217,637 | 163,825 | 39 → 26 |
| Virtual machines | 313,594 | 242,908 | 41 → 28 |
| Certificates | 274,283 | 214,444 | 41 → 28 |
| Marketplace | 217,637 | 178,447 | 39 → 31 |

These samples exclude HTML, API responses and transport overhead. They
measure payload size for the observed requests. They do not establish
latency, sustained memory savings or CPU reduction. When no remote power
task is pending, the closed tray outside the VM page stops its 30-second
interval. An active operation still uses the three-second refresh. A new
task started in another session may appear when the user returns to VMs.

## RC40 viewer benchmark on Raspberry Pi 5

We repeated the RC39 signed viewer loopback benchmark below on the shared
ARM64 K3s board after the RC35 soak ended. One Go worker ran at low
priority. Each cell is the median of three runs of 20 operations.

| 500 available rows | Elapsed per operation | Allocated bytes | HTTP requests |
| --- | ---: | ---: | ---: |
| Complete read | 7.30 ms | 1,526,644 | 6 |
| First 100 | 1.56 ms | 305,880 | 2 |
| Complete read with 4 KiB unused per row | 24.68 ms | 6,146,302 | 6 |
| First 100 with 4 KiB unused per row | 4.93 ms | 1,227,161 | 2 |
| Bundled catalog and JSON | 0.0086 ms | 2,334 | 0 |

The first batch answers a smaller query. Fetching every batch repeats
discovery. These measurements cover synthetic reader latency and allocation
traffic only. Host load differed between runs. Use separate measurements
for peak memory, sustained CPU and end-to-end latency.

## RC39 viewer and Marketplace review

On 13 December 2026 the Raspberry Pi 5 ran an ARM64 test binary from
`0f5a8d4` with Go 1.26.4, GOMAXPROCS=1 and low scheduling priority.
The RC35 soak and K3s shared the host. Each cell is the median of three
20-iteration Go benchmark runs. Time is elapsed time per operation.
Bytes allocated are cumulative heap traffic per operation, not retained
heap, peak RSS or a memory limit.

| Workload | Time | Bytes allocated | Kubernetes requests |
| --- | ---: | ---: | ---: |
| Synthetic SDK preview, 2 rows | 0.047 ms | 8,894 | 0 |
| Synthetic SDK preview, 100 rows | 1.53 ms | 329,786 | 0 |
| Synthetic SDK preview, 500 rows | 8.12 ms | 1,612,945 | 0 |
| Reader and JSON, 2 rows | 0.35 ms | 49,317 | 2 |
| Reader and JSON, 100 rows | 4.63 ms | 814,940 | 2 |
| Reader and JSON, 500 rows | 21.51 ms | 3,959,037 | 6 |
| Reader and JSON, 500 rows plus 4 KiB unused per row | 130.12 ms | 15,310,507 | 6 |
| Four bundled entries and JSON | 0.089 ms | 14,446 | 0 |
| Precomputed entries and JSON, comparison only | 0.008 ms | 2,334 | 0 |

The reader called the signed Flux sources 1.0.0 viewer for one namespace.
A loopback test server returned discovery and pre-encoded GitRepository
lists in pages of 100. Each row included identity, interval and one Ready
condition. The larger case added an unrelated 4,096-byte string to each
resource. The benchmark included both sides of loopback HTTP, the real
module reader and response serialization. It excluded real API-server
latency, ingress, authentication and browser rendering. The SDK preview
parsed a synthetic array and projected it without HTTP. The cached catalog
comparison marshaled an already constructed slice. It is not deployed.

Separately the downloaded Linux kit ran 100 iterations against the standard
two-row, 782-byte starter. The projection p95 was 66.5 µs, with 6.00 ms total
process CPU and 1,102,984 allocated bytes. This short run cannot establish
a sustained improvement over RC38. The development preview and signing CLI
run on the developer machine, outside the deployed console.

### Optimization priorities

1. Bound large reads before decoding. Keep the current limits and exact
   field allowlist. Add cursor-based pages and test request cancellation,
   missing pages and denied access. Distinguish page filters from inventory
   search. Kubernetes list requests do not generally provide arbitrary
   column projection.
2. Benchmark decoding a bounded page directly into the allowed fields.
   Keep exact key case and type semantics. Compare allocations and peak
   working set with large managedFields, conditions and unrelated spec data.
3. Coalesce concurrent identical reads only within the same authorization
   scope and revision. Avoid idle watchers per installed package. Verify
   revocation and namespace changes before reusing any result.
4. In deskapp dev, hash the bounded source inputs before validation and
   projection. A matching ETag currently saves the response but repeats the
   parse every two seconds while visible. Invalidate on edits and failed reads.
5. Cache the verified static release inventory once per process. Keep
   caller-specific permissions and review checks separate. Absolute savings
   are small compared with optimizing Kubernetes list calls.

### Post-rollout samples

Five metrics-server samples over 101 seconds showed 1 millicore and
27 MiB for the Pi development pod. The shared lab pod reported 14–17 MiB
and 2–122 millicores (median 3). A single higher CPU sample followed UI
testing. These are short observations under different workloads. They
do not establish idle costs, sustained capacity or appropriate limits.

## RC38 local viewer projection

On 13 December 2026, the verified Linux ARM64 kit ran on a Raspberry Pi 5
with K3s and the RC35 soak active. One run of the command below projected
two synthetic Flux rows (782 input bytes) 100 times. The p95 was 72.6 µs,
with 6.35 ms of process CPU time, 1,384,584 bytes allocated across the run
and 19.1 MiB peak process RSS. Peak RSS includes the CLI runtime. These
measurements exclude browser rendering, Kubernetes requests and controller
work. They do not estimate the cost of a live installation.

```sh
./deskapp benchmark -iterations 100 starters/flux-sources
```

## RC36 Marketplace dependency review

On 13 December 2026 (Sydney), a Raspberry Pi 5 ran a Linux ARM64 test
binary on one CPU with GOMAXPROCS=1 and low scheduling priority. Each
iteration read all six empty dependent lists from a loopback fixture and
generated rollback patches for a matching Flux pair. Three runs of 100
iterations took 744,038, 708,999 and 709,103 ns per review. The median was
0.709 ms with 99,857 allocated bytes per review and six bounded GETs.
Allocations include the fixture. This measures only the dependency and patch
logic. Browser work, Kubernetes discovery, remote latency and controller
rollout are outside the benchmark. The subsecond run fell between two RC35
samples and used no live cluster credentials.

```sh
GOMAXPROCS=1 go test ./internal/catalog -run '^$' -bench '^BenchmarkControllerReview$' -benchtime 100x -count 3
```

## RC35 qualification of the deployed RC34 image

During the soak, a separate development release on this board was upgraded
from RC32 to RC37 at 23:01 UTC on 12 December 2026. On 13 December the
RC38 SDK checks and development upgrade at 00:30 UTC also shared host
resources with the soak. RC39 kit checks, the 01:14 UTC upgrade and
brief synthetic projection and reader benchmarks shared the board too. The measured RC34
release and pod identity stayed unchanged. Treat the run as a shared-host
measurement. It cannot establish RC37, RC38 or RC39 endurance or isolated idle costs.

The initial trial on 12 December 2026 used a Raspberry Pi 5 (8 GB), ARM64 K3s
v1.37.3+k3s1 and the digest in [the pinned values](../scripts/performance/rc34-values.yaml).
All 15 trial requests succeeded. The eight-second trial checks connectivity only.
The full capture ran from 12 December at 10:29:20 UTC to 13 December at
10:59:21 UTC. The report found no issues. All 7,600 inventory reads completed
without errors and the original pod had zero restarts.

| Phase | Samples | Reads | p95 (ms) | Mean CPU (mCPU) | Peak RSS (MiB) | Peak working set (MiB) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Idle, 10 min | 41 | 0 | — | 0.123 | 12.03 | 13.37 |
| Shared identity, 10 min | 41 | 200 | 9.29 | 0.739 | 11.55 | 12.78 |
| Distinct identities, 10 min | 41 | 200 | 107.65 | 3.516 | 15.80 | 16.67 |
| Distinct identities, 24 h | 1,441 | 7,200 | 44.16 | 0.966 | 16.12 | 17.50 |

The 15,200 warnings match the expected two per read for restricted readers
in the empty namespace. These results cover low-rate, direct-to-pod reads
of that inventory only. Sampling can miss brief peaks. The capture remains
private and its SHA-256 matched the host copy before test cleanup.

### Reproduce the measurement

Use a trusted single-node test host with Python 3.11+, local kubectl admin access,
Helm and the verified RC34 chart. The sampler needs kubelet summary access and
short-lived TokenRequests. Only the five restricted readers send inventory
requests. Use the node locally because the test uses direct pod HTTP with bearer
credentials. Keep the output private. Stop if the namespace already exists.

```sh
set -eu
umask 077
ns=desk-rc35
kubectl create namespace "$ns"
kubectl create -f scripts/performance/soak-role.yaml
for i in 1 2 3 4 5; do
  kubectl -n "$ns" create serviceaccount reader-$i
  kubectl -n "$ns" create rolebinding reader-$i --role=rc35-read --serviceaccount="$ns:reader-$i"
done
helm install "$ns" cluster-desk-1.5.0-rc.34.tgz -n "$ns" -f scripts/performance/rc34-values.yaml --wait
pod=$(kubectl -n "$ns" get pods -o jsonpath='{.items[0].metadata.name}')
uid=$(kubectl -n "$ns" get pod "$pod" -o jsonpath='{.metadata.uid}')
image=ghcr.io/zoom-jaredallen/cluster-desk@sha256:a46ae90e66db6e28db3d6ae0c8ddba941e530d99834df00919c5b75a4b039857
python3 -B scripts/performance/soak.py "$ns" "$pod" "$uid" "$image" > samples.jsonl
python3 -B scripts/performance/soak_report.py samples.jsonl
```

Allow 24 hours and 30 minutes. Each of the first three phases lasts ten minutes.
Idle measures CPU over the last five minutes. Shared and distinct phases each
issue five concurrent inventory GETs every 15 seconds using one or five identities.
The 24-hour phase issues five distinct reads per minute. Expect 7,600 completed
GETs overall. The empty test namespace returns two warnings per read because the
readers lack node and node metrics access. Verify their meaning before the run.
The report checks counts only. Traffic here measures client requests to Cluster
Desk. Upstream Kubernetes API calls, browser rendering and large inventories
require separate measurements.

The report uses elapsed kubelet counter time for average millicores, sampled
peak RSS and working set in MiB, and nearest-rank p95 response time. A failed
batch can omit partial successes. Reject incomplete captures, errors or restarts.
After collecting evidence, verify namespace ownership and contents before
uninstalling the test release and removing its temporary resources.

## Raspberry Pi 5 (8 GB) · RC32 performance worktree

Compared `ea2d742` with the `perf/pi5` working tree on the same Raspberry Pi
5 Model B Rev 1.0, Linux ARM64, Go 1.26.4. The tests used loopback HTTP
fixtures and a temporary local database. No cluster, provider or deployment
was involved. These results measure the cost of completing work, not idle
millicores, server-only RSS, Kubernetes latency or 24-hour stability.

### Complete inventory HTTP requests

`BenchmarkInventoryReaders` exercises the handler and a synthetic upstream
with 100 VMs and 300 claims. Each batch starts one or five simultaneous GETs.
Shared readers use one bearer identity; distinct readers use five.
Values are medians of three fresh processes per case per build, with
before/after order reversed on the middle trial. Each process performed
100 timed batches. CPU is process user + system time divided by 100,
including startup, Go benchmark calibration, HTTP client and fixture.
RSS is Linux `wait4` maximum for the whole process, including the test binary.

| Readers | CPU ms/batch, before → after | Peak RSS MiB | Elapsed ms/batch | Upstream lists/batch |
| --- | ---: | ---: | ---: | ---: |
| One | 13.72 → 9.51 | 39.28 → 39.07 | 6.08 → 4.39 | 8 → 8 |
| Five shared | 71.87 → 12.19 | 47.54 → 39.71 | 20.58 → 4.79 | 40 → 8 |
| Five distinct | 71.99 → 45.82 | 47.31 → 43.10 | 20.42 → 13.02 | 40 → 40 |

The single-reader RSS change is negligible. Shared reads require overlap:
there is no cache after completion. Separate identities still pay for separate
Kubernetes requests.

### Focused benchmarks

Median of three runs. **Allocated bytes are cumulative per operation, not
resident memory.** The metrics baseline built the complete inventory before
formatting; the new run uses `ReadMetrics`. The archive fixture seals 1,024
8 KiB JSON strings; JSON buffer reuse varies across runs.

| Operation | Elapsed ms, before → after | Allocated MB (decimal), before → after |
| --- | ---: | ---: |
| Inventory projection, 100 VMs and 300 claims | 5.35 → 3.48 | 1.98 → 0.67 |
| Inventory + metrics | 5.75 → 3.80 | 2.06 → 0.74 |
| Certificate list, 500 | 19.38 → 8.90 | 4.44 → 1.84 |
| Certificate list, 2,000 | 77.87 → 36.18 | 18.81 → 8.44 |
| Archive seal | 102.31 → 94.39 | 45.66 → 29.32 |

To repeat the HTTP comparison, copy `internal/app/inventory_bench_test.go`
into an isolated RC32 checkout and build each revision separately. Use
`GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -ldflags='-s -w' -o app.test ./internal/app`.
On the board run `python3 scripts/performance/readers.py ./before.test ./after.test`
to compare the two binaries, or run one case (`solo`, `shared`, `distinct`) separately:

```sh
./app.test -test.run='^$' -test.bench='^BenchmarkInventoryReaders$/^solo$' -test.benchtime=100x -test.benchmem
```

For focused runs build the same way for `internal/app`, `internal/inventory`
and `internal/state`, using `-test.run='^$' -test.bench='Benchmark(SmallNode|Archive|PKIInventory)$' -test.benchmem -test.count=3`.
The older source needs the new benchmark functions copied in, with `Read`
in place of `ReadMetrics` for the baseline. Keep pod requests and limits
under review until the deployment soak below is repeated with current code.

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
