# Milestone 6 acceptance evidence

28 December 2026 AEDT · `codex/milestone-6-resilience` · [Implementation plan](../superpowers/plans/2026-12-28-resilience-and-infrastructure.md) · [Operator guide](../resilience-and-infrastructure.md)

The implementation starts at `4720db7`. The final server revision is `121debc`. The browser workflow is at `b592408`, with the final disruption-budget fixture and captures at `0e5f44b`. This is local development evidence. The subsequent [Pi5 rollout](../validation.md#milestone-6-on-pi5) and [two-hour run](../candidate-qualification.md#milestone-6-on-pi5) are recorded separately. Kubelab was unchanged.

The owner selected worker maintenance with integrated application recovery, placement and resource review. In the [desktop](resilience-and-infrastructure/worker-1440-light.png) and [phone](resilience-and-infrastructure/worker-390-dark.png) browser fixtures, one remaining replica is serving. The replacement is waiting for its volume. The worker must stay online.

## Acceptance cases

| Case | Result | Evidence and scope |
| --- | --- | --- |
| F13-A · Coverage | Passed for the Deployment profile | Local-path and CSI filesystem inventory, inaccessible and unsupported claims, multiple claims, names-only Secret dependencies and disabled writes. The live archive manifest was inspected for repository credential sentinels. Local data alone produced no backup claim. |
| F13-B · Restore | Passed for one filesystem claim | A fresh namespace, new local-path claim, matching restic tree, independent SHA-256 over 4 MiB and HTTP marker. Source Deployment and PVC UIDs matched. An occupied destination and truncated archive blocked startup. A second restore succeeded after deliberate source Deployment deletion. Private startup has separate readiness and isolation checks. |
| F13-C · Schedules and recovery | Passed with fault-test limits | Live schedule and suspend retained the point. Fixtures cover missed schedules, a lost response, restart, vanished Job, bounded journal retention and stale evidence. An old backup cannot certify a newer workload generation. The worker has a two-hour deadline. A pending Job that expires before observation cannot earn a success receipt. |
| F19-A · Recommendations | Passed on deterministic data | Seven and thirty days, nearest-rank p95, spikes, rounding and totals. The 200m CPU vector proposes 250m. A 400 MiB peak overrides the lower memory estimate. Projected request changes are separate from measured usage. |
| F19-B · Insufficient evidence | Passed on provider fixtures and disabled K3s | 89% coverage, mixed revisions, missing risk evidence, idle usage, sustained throttling and OOM cases. Growing, shrinking and resized claim histories. Disabled or restricted history preserves current requests. |
| F19-C · Apply | Passed with synthetic history | HPA, CPU and ReplicaSet quota, permission and admission blockers, lost-response retry and sidecar preservation. The production recommendation and patch builder generated a 50m to 80m CPU change per replica. K3s accepted server dry run, apply and reversal. Placement and the original Deployment spec were checked after rollback. |
| F14-A · Preflight | Passed for supported workloads | Single worker blocked without cordoning. A second worker enabled the proposed placement. Aggregate fit, architecture, incomplete PDB coverage, missing eviction API and provider denial are fixture-tested. Node policy denied unrelated annotations. |
| F14-B · Move and pause | Passed on stateless K3s and simulated storage | Two replicas, one allowed disruption and two separate evictions. HTTP and ready endpoints were sampled between actions. The observed replacement names and worker matched the plan. CSI and Longhorn fixtures held the next eviction for storage. HTTP 429, earlier replacement health loss and endpoint loss on replay prevented a false ready result. |
| F14-C · Recovery | Passed for the tested interruptions | Exact retries, interrupted return, stale or replaced worker, stopped run and pre-existing cordon. A stopped run may review the current healthy controller replicas without rewriting the historical replacement UID. A changed successor invalidates that review. Live return restored scheduling on the original worker. |

The cases above distinguish supported behavior from untested provider combinations. A passed test of a blocker does not qualify the blocked operation.

## Automated checks

- `make verify-development` passed on the initial integration (415 Chromium cases) and in a clean checkout of `645c5a1` (418 Chromium cases). It includes development framework checks, chart render and lint, race tests, vet, web build and unit tests, browser, certificate, developer and SDK checks. The later source-loss, retry and Pod-evidence changes received the targeted reruns below.
- The final UI build and all 107 web unit tests passed. The 56-test Chromium selection covered Milestones 5 and 6, responsive and performance checks, deployment, networking and autoscaling paths. A separate selection ran all 19 M6 cases. Worker and placement views ran at 320, 390, 720, 1024, 1440, 2560 and 5120 CSS pixels in light and dark. Navigating to another view submitted no changes. Archived recovery and the old-run review were reachable without saved IDs.
- The final focused Go 1.26.4 race selection passed 24 top-level tests. The stdin-only admission test is skipped in standalone runs and executed separately by the K3s driver. The full Go 1.26.4 race and vet checks passed for the root module at `121debc` and the MCP module at `b26b222`. Linux ARM64 and AMD64 builds passed. No new Go or npm runtime dependencies were added.
- OpenAPI adds eleven routes and 25 schemas. The generated Go and TypeScript clients were checked against the source. The compatibility checker reported no breaking change against `4720db7`. The chart defaults all new operations off and rejects evacuation without node maintenance. The optional managed policy is tested separately.

## Disposable K3s

The drivers run privileged Docker containers in fresh private networks with a tainted K3s v1.33.5 server. They use the container's explicit kubeconfig and local console. Preload the referenced images on the Docker host, including the tags and digests in the two scripts. Choose the native Linux architecture of that host. Run from the project root.

```sh
export GOTOOLCHAIN=go1.26.4
mkdir -p bin/m6
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o bin/m6/desk ./cmd/clusterdesk
go test -c -o bin/m6/admission ./internal/app
uv run --managed-python python -B scripts/e2e/workload_protection.py --binary bin/m6/desk --arch arm64 --exercise-source-loss --exercise-corruption
uv run --managed-python python -B scripts/e2e/resilience.py --binary bin/m6/desk --arch arm64 --admission-test bin/m6/admission
go test -race -count=1 -v ./internal/app -run '^Test(Protection|RestoreFreshTargets|Advice|Evacuation|ResilienceWritePermissions|OperationsNodeScheduling)'
(cd web && mise exec -- npm run build && mise exec -- node --test --test-name-pattern='M6-F' tests/browser.test.mjs)
```

The protection driver uses an ephemeral TLS S3 service on the Docker network. It provisions its own credentials and one worker. The optional faults remove only the synthetic source Deployment and truncate only this test repository's packs after the successful restore. The maintenance driver has two disposable workers. Only the fixture worker was cordoned. Service checks sampled a known response before, between and after moves. This provides no continuous availability guarantee.

## Native Kubelab

The coordinator verified the explicit context, expected API identity, node roles, readiness, taints and available capacity. Separate generated namespaces isolated the two exercises. No existing workload was targeted. Existing controller, PVC, lease and Flux identities were checked after cleanup.

| Target | Observed |
| --- | --- |
| ARM64 project-runtime | Pinned curl init and restic worker ran on the selected architecture. A 4 MiB local repository round trip matched the checksum and marker. A separate run between two new 128 MiB Longhorn filesystem claims also matched. Both generated PVs and Longhorn volumes were reclaimed. |
| AMD64 virtualization worker | The same pinned tools, local repository, 4 MiB restore, checksum and marker passed with an explicit architecture, hostname and fixture-only toleration. No additional thermal throttle count was observed. |

Before the CSI exercise a Deployment had two of three requested replicas. The first attempt stopped before namespace creation. A fresh baseline showed all controllers ready. After both trials, 130 Deployments, 28 StatefulSets and 10 DaemonSets were fully ready. Original claim identities, Flux revisions and lease holders matched. The first run observed two additional Pods. One previous Pod differed after the CSI run. A subsequent inspection found no recent terminated container in the surviving Pods. The lab was shared and transient Pod membership was not held fixed.

## Cost and limits

- The Go preview exercise used 500 Pods, two proposed moves and one or five concurrent readers. It measured 15 upstream calls per preview, about 620 response bytes and no journal file growth. Median and p95 handler times were 4.63 and 7.59 ms with one reader, 7.43 and 8.18 ms with five. These are local loopback measurements.
- On a matched 500-event timeline fixture, a five-run comparison showed an initial one-reader p95 increase above 10%. Ten alternating repeats in reversed order at `4720db7` and `645c5a1` did not reproduce it. One-reader median/p95 went from 4.21/6.85 to 4.35/6.81 ms. Five-reader values went from 7.05/8.15 to 6.95/8.04 ms. Both used 14 calls and 24,910 bytes per page. Median test-process peak footprint was 33.98 and 33.39 MiB, with 0.24 CPU seconds for each process.
- The ten-minute read-only macOS idle exercise at `645c5a1` measured 0.033 mCPU mean, 33.73 MiB median RSS and 33.77 MiB maximum. This host measurement excludes the proxy. It cannot qualify container working set or Pi5 endurance.

## Limits

- Full HTTPS S3 and evacuation workflows ran on disposable ARM64 K3s. Native AMD64 tested the worker tools. Longhorn tested a separate data copy. Neither exercise drained a shared node. Live Longhorn detach, degraded rebuild and VM migration remain unqualified. KubeVirt moves are blocked because the pinned API cannot enforce the reviewed VMI UID.
- Recovery supports Deployments with zero or one supported filesystem claim. StatefulSet mappings, multi-claim restore, CSI snapshot staging and automatic database export profiles remain outside the supported implementation. Independently verify consistency and repository failure-domain separation. Repository lock contention and a physically full repository were not fault-injected.
- Long-window Prometheus behavior used deterministic fixtures. Actual savings and long-term growth accuracy require later comparable observations. The K3s patch rehearsal exercised real admission using synthetic inputs. No live history provider was connected.
- Chromium was exercised locally. Firefox, an authenticated managed installation with the new permissions, compatibility of an older binary with an active journal, two-hour Pi5 endurance and publication checks were not run. These exclusions describe the development run before the Pi5 upgrade.
