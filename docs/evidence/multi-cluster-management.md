# Multi-cluster management qualification

**29 December 2026 · Implementation evidence.** See the subsequent [Pi5 deployment](../validation.md#milestone-8-on-pi5) and [two-hour qualification](../candidate-qualification.md#milestone-8-on-pi5) for `554aa69`. The owner selected [A for Clusters and D for recovery](../development/multi-cluster-management/README.md). [Acceptance plan](../superpowers/plans/2026-12-28-multi-cluster-management.md) · [Setup and recovery](../multi-cluster-management.md) · [Trust boundary](../development/multi-cluster-management/trust.md).

The build at `89f9512` ran on two disposable ARM64 K3s installations. Revision `c809c7a` adds browser coverage and fixes a test clock. Revision `77d3906` adds journal and interrupted-stack tests. Neither follow-up changed the runtime. The comparison base was `0aae22a`. The development tests used isolated environments.

## Acceptance results

| Case | Result | Evidence |
| --- | --- | --- |
| F16-A · Identity | Pass | Two sites named Harbour each hosted garden/fieldnotes. The search returned two different Deployment UIDs. TLS tests rejected duplicate identities, changed origins, unsigned replies, redirected requests and the wrong audience. Local profiles and task ownership survive enrolment. |
| F16-B · Partial coverage | Pass | Ten simulated peers reached a peak of three concurrent peer reads. A timeout at three seconds returned partial results. The browser displayed local evidence while another installation was pending. Scoped readers received no cluster counts. Sign-in-only and local-only profiles did not delegate. |
| F16-C · Switching | Pass | Chromium tested a delayed response, simultaneous independent sessions, Back, session expiry, a scope change during review, keyboard selection, and a UID-bound Network link. History found the correct Deployment on page two and rejected a replacement. |
| F16-D · Revocation | Pass | Role and grant changes, replay, an in-flight revoke and a change of user during pagination were denied. Removing West's mapping removed remote results on the next search. The destination could still read its receipt and restore its own image. |
| F20-A · Release integrity | Pass in controlled registry, native mixed pair pending | The registry fixture verified an AMD64 source and a separate ARM64 child of its index. Missing platform, wrong runtime digest, tampering, expiry, another audience and stale review failed. Live ARM64 rejected a changed source resource version before the target generation advanced. |
| F20-B · Local bindings | Pass within supported scope | Both cross-installation and same-installation namespace changes preserved target replicas, Service, workload spec and credential bindings. Missing mandatory slots, a denied Secret and policy conflicts blocked review. The source descriptor carried binding fingerprints and no Secret contents. Distinct PVCs without recovery evidence were blocked and retained their checksums. |
| F20-C · Owner and admission | Standalone pass, Git simulated | A viewer was denied. Only one change won competing reviews. A status-only admission race allowed a fresh review without accepting the stale intent. Controlled GitHub and Flux fixtures separated approval, checks, merge, reconciliation and rollout. A Git stack exported a redacted comparison with no submit capability. |
| F20-D · Recovery | Standalone pass, Git simulated | Lost acknowledgement, durable restart, duplicate submission, historical outcomes after reversal and an interrupted stack journal were exercised. A real readiness failure was diagnosed by installation and UID. With the source disconnected, a new review restored the previous HTTP marker and exact destination configuration. |

## Isolated K3s

The [rehearsal](../../scripts/e2e/multi_cluster.py) started two independent K3s v1.33.5+k3s1 servers with tainted control planes and one ARM64 project-runtime worker per server. Each console used its own TLS certificate, signing key, state database and scoped Kubernetes identity. The disposable registry served the OCI metadata for two images preloaded into the workers. This tested registry verification and runtime digest selection. It did not exercise a remote registry layer download.

1. West served **1.7.10** on one replica. East served **1.7.9** on two replicas. A second East namespace provided a local source. Both sites had the same display name, namespace and Deployment name.
2. A stale export was rejected. Both source paths then produced the same HTTP sequence at East, **1.7.9 → 1.7.10 → 1.7.9**. Each submission was replayed using its original ID. The fixture checked the Deployment and Service UIDs, Secret UID and checksum, replica settings and full Deployment spec excluding only the image field.
3. A destination-specific readiness requirement rejected 1.7.10. The search identified only East's UID as unhealthy. Revoking federation left the receipt available. A separately reviewed reversal served **1.7.9** again. HTTP was measured through the internal Service from the worker.
4. After reconnecting the same identity, each worker mounted a different local PV through its site's StorageClass. A new review failed without a verified recovery rehearsal. Both claims, class names and distinct file checksums were unchanged. The fixture removed its containers, anonymous volumes and Docker networks. No project test networks remained.

Use a disposable local Docker engine that supports privileged K3s containers. The registry fixture needs the pinned K3s, BusyBox, curl and nginx images available to Docker. Run from the project root after building the web assets. The example assumes native ARM64 and a Homebrew OpenSSL with Ed25519 support.

```sh
mkdir -p bin/m8
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o bin/m8/desk ./cmd/clusterdesk
PATH=/opt/homebrew/bin:$PATH uv run --managed-python python -B scripts/e2e/multi_cluster.py --binary bin/m8/desk --arch arm64
```

## Automated checks

The full `make verify-development FRAMEWORK_PYTHON=python` run passed on `c809c7a`. All 438 main Chromium tests passed, along with the separate certificate and developer browser tests and three SDK tests. Two simulated confirmations timed out in the first integrated browser suite because test data expired ten minutes after module loading. Issuing a fresh timestamp per simulated response fixed both cases. The server continues to enforce two-minute reviews.

On `77d3906`, all 12 fleet and 16 promotion tests passed under the race detector across the eight named cases. The app and Kubernetes package race suites and app vet also passed again. Chromium passed 12 focused scenarios against API fixtures. Linux ARM64 and AMD64 builds, the web build, TypeScript, 107 web unit tests, Go race tests, vet, generated clients, chart renders and strict Helm lint passed. The optional Helm mount and write switch added no RBAC grants. The pinned oasdiff comparison found no breaking changes from the base. The new routes live under the workloads feature. No new Go or JavaScript dependency was added.

```sh
export MISE_NODE_VERSION=24
go test -race -count=1 -v ./internal/app -run '^Test(Fleet|Promotion)'
(cd web && mise exec -- node --test --test-name-pattern='M8-F' tests/browser.test.mjs)
mise exec -- uv run --managed-python make verify-development FRAMEWORK_PYTHON=python
```

[Clusters in light mode](multi-cluster-management/fleet-multiple-desktop-light.png) · [Dark mode](multi-cluster-management/fleet-multiple-desktop-dark.png) · [320 px](multi-cluster-management/fleet-mobile-dark.png) · [Recovery](multi-cluster-management/promotion-recovery-desktop.png) · [Phone review](multi-cluster-management/promotion-confirm-mobile-dark.png). The screenshots show the built console with fictional data. Chromium also covered 390 and 5120 px.

## Cost measurements

Development Mac, Apple M5 Max. The lazy Clusters bundle was 9,922 bytes of gzipped JavaScript and 2,193 bytes of gzipped CSS, excluding shared chunks. The new fleet endpoint has no direct predecessor. A local HTTP fixture paged through 500 Deployments for each reader. It included serialization and an in-process Kubernetes test server. It excluded WAN latency and browser rendering.

| Fleet search | Pages | Kubernetes reads | p50 per page | p95 per page | Largest response |
| --- | ---: | ---: | ---: | ---: | ---: |
| One session | 25 | 50 | 0.260 ms | 1.186 ms | 4,928 B |
| Five sessions | 125 | 250 | 0.655 ms | 1.376 ms | 4,928 B |

Each page used one namespace and one Deployment read. The fleet search fixture reported about 5.32 MB allocated per complete traversal and 27.03 MB per group of five over five benchmark iterations. These are cumulative allocations. The browser makes independent directory, local summary and selected search requests. It adds a separate remote summary when peers exist. There is no background fleet crawler.

A separate Chromium measurement used the built application with an intercepted local-only fleet API and 500 synthetic rows per session. Each browser made 27 fleet requests, including 25 search pages carrying 112,012 uncompressed JSON bytes. No further fleet request followed dashboard navigation and focus. One context reached its first page in 961 ms, including browser setup. Five simultaneous contexts took 1,194–1,207 ms each. For 24 Next actions per session, median and p95 times were 58.7 and 83.9 ms with one context, 52.3 and 80.3 ms with five. These are single-run observations on the development host.

For matched regression checks, both revisions used the existing `BenchmarkInventoryReaders` loopback fixture with the PVC count raised from 300 to 400 alongside 100 VMs using a test-only Go overlay. Five alternating samples of 50 operations used two Go processors. The values are medians. Time and peak RSS include local fixture overhead. CPU includes process startup divided by the iteration count.

| Inventory | Lists before / after | Bytes allocated before / after | Time before / after | CPU before / after | Peak RSS before / after |
| --- | --- | --- | --- | --- | --- |
| One reader | 9 / 9 | 647,162 / 646,973 | 1.28 / 1.27 ms | 2.40 / 2.37 ms | 41.20 / 40.98 MiB |
| Five identities | 45 / 45 | 3,213,619 / 3,211,925 | 4.37 / 4.06 ms | 8.15 / 7.85 ms | 45.95 / 45.59 MiB |

The [idle sampler](../../scripts/performance/idle.py) observed the baseline and candidate processes side by side on the Mac for ten minutes after a 15-second warm-up. Both averaged 0.033 mCPU. Median RSS rose from 33.73 to 34.28 MiB and peak RSS rose from 33.83 to 34.38 MiB. These measurements describe host processes. Pi5 container working set and endurance require a separate run.

Five promotions and their five reversals retained about 46 kB of journal keys and values. The fixture database grew from 128 to 256 KiB at its first operation and stayed there through ten operations. Twenty-five repeated reads preserved the record hash, file size and write count. The journal retains accepted intents and generation claims for replay protection. It has no automatic pruning. Monitor persistent disk use. The tab keeps at most 20 references. Reviews are bounded to 128 outstanding entries, two concurrent promotion requests and 4,096 binding keys per scan. Only presence and validation results are retained in the binding cache.

## Limits

- Native AMD64 to ARM64 execution, live GitHub approval and Flux delivery, and public DNS and external TLS checks for promoted applications remain separate. The subsequent Pi5 endurance run used a local-only installation.
- The admission path updates an existing Deployment container. Standalone stack components update through their owning journal. Git stacks require an owner-reviewed export. This does not create whole stacks, move Secrets or replicate data.
- The PVC test demonstrates a safe block. A successful live promotion of a protected stateful workload and its data restore need independent qualification. External identity proxies and production certificate rotation were outside this exercise.
- Automated browser evidence is Chromium. No manual screen-reader or Firefox review was performed.
