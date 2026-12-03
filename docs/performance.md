# Reproduce the small-node measurements

Run each scenario in an isolated namespace on the intended hardware. Record node model, architecture, RAM, cluster version, image digest and the browser/network path. Use an existing administrator connection for kubelet summaries. The application needs no permission to proxy node requests.

## Quiet service

Install the chart on the selected node and forward the service HTTP port to loopback. Create a dedicated test ServiceAccount with list/watch on PVCs, VMs, VMIs and DataVolumes in its namespace. Add node visibility only if the test identity already has that scope. Run both samplers together.

```sh
make bench-pi NAMESPACE=desk-test POD=APP_POD BENCH_ARGS="--seconds 610" > pod.csv
python3 scripts/bench-watch.py desk-test reader 18080 --seconds 600
```

Use the final five minutes of cumulative CPU nanoseconds divided by elapsed sample nanoseconds, multiplied by 1,000 for millicores. Use the kubelet CPU timestamp because successive queries can return the same sample. Record RSS and working set independently. Exclude restarted pods.

## Active service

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

## Upload memory

Use the real CDI endpoint and a write-enabled chart in a disposable namespace. Supply a small valid ISO, a sparse-file-capable local filesystem, an Immediate filesystem storage class with Delete reclaim policy and sufficient temporary space in the cluster. Start the pod sampler first. The driver extends the ISO to 8 GiB, calculates its source digest, uploads it and compares the same byte range in the resulting PVC. It removes its own generated namespace on exit.

```sh
python3 -B scripts/e2e/large_upload.py --kubeconfig /path/to/kubeconfig --app-namespace desk-test --release cluster-desk --storage-class CLASS --iso /path/to/fixture.iso
```

For a local relay-only control, set `CLUSTERDESK_RELAY_BYTES=8589934592` and run `go test -run TestUploadRelayVolume ./internal/app`. Its receiver discards the TLS stream. Remove the dedicated benchmark namespace after collecting the results.
