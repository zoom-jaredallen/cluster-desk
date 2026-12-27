# Milestone 3 qualification · 27 December 2026 AEDT

The owner selected [revised Design A](../development/gitops-automation/workspaces/deployment.html) and added [Deployment networking](../development/gitops-automation/implementation.md#network-acceptance) alongside [GitOps proposals and autoscaling](../superpowers/plans/2026-12-26-gitops-and-automation.md). The [operator guide](../workloads.md#deployment-workspace) explains access, setup and recovery. Marketplace and Quickstart retain their existing flows.

**Revision.** The local branch `codex/milestone-3-gitops-automation` includes main through `5a81c81`. The approved studies were recorded at `1b919a2`. Integrated production code was tested at `20c4cf8` with additional inventory and browser cases at `421c687` and screenshot timing checks at `8ad18c2`. Later documentation commits do not alter the application.

## Results by acceptance case

| Case | Result | Observations |
| --- | --- | --- |
| F4-A | Pass, fixtures | A single image or explicit replica field changed. The reviewed bytes preserved comments and unrelated values. The fixture rejected unexpected Kubernetes mutations. Checks, merge, Flux and rollout advanced separately. A failed rollout stayed unresolved. |
| F4-B | Pass, fixtures | Changed UID, branch head, ownership, transforms, permissions, scope, intent, expiry and a competing HPA stopped proposals. Restricted requests produced no branch. Responses omit source YAML. A changed admitted Pod image or missing endpoint evidence prevented verification. |
| F4-C | Pass, fixtures | Lost branch and PR responses resumed to one branch, one commit and one PR. Conflicting history stopped the request. Covered closed, superseded, failed and reverse cases. A verified zero count required drained revisions. Tagged digest recovery succeeded and tag-only recovery stayed blocked. |
| F4-D | Pass, isolated integration | Chromium exercised source links, keyboard review, return to the selected Deployment, stale recovery and Git privilege boundaries. A local bare Git remote received the actual patch and a separate fixture reviewer merged it. Flux observation remained pending until the applied revision and matching field were verified. External integration remains untested. |
| F8-A | Pass | A 2–8 replica policy at 70% CPU went through dry run and admission. Tests distinguished current and desired counts, limiting conditions and scale events. A six-replica estimate left the maximum at eight. |
| F8-B | Pass | Missing requests, denied or stale metrics, unavailable API, incomplete placement and invalid bounds had explicit outcomes. No estimate appeared with missing placement evidence. Multi-metric policies were inspectable with no edit action. |
| F8-C | Pass | Server tests covered ownership changes, concurrent use of a review, stale revisions, a second HPA, revoked permissions, lost responses and replaced objects. Manual and Git replica actions require verified ownership. Recovery uses a fresh review. |
| F8-D | Pass, Kubelab | Both architectures ran a bounded HTTP workload under real HPA control. Observed scale-up, scale-down, retained events, independent policy removal and the same surviving Deployment UID on each worker. |
| N-A | Pass | The view joined selectors, ports, addresses, routes and endpoint readiness. Tests covered a replaced Deployment, denied reads, externally managed objects, an empty selector, unrelated Services and 500 matches. The real browser displayed both private Services and their ready endpoints. |
| N-B | Pass | ClusterIP served traffic on both architectures. Chromium verified the fixed target, LoadBalancer default, NodePort review, correction, mixed TCP/UDP mappings and confirmation. API tests covered identity, collisions, controller ownership and admission changes. |
| N-C | Pass, fixtures | Selected a TCP port and reviewed and confirmed a dedicated route. A rejected TLS review left the Service intact. Server tests covered class, host conflicts, TLS, withdrawn or replaced objects, changed Service selector and revision, and changed Deployment identity or ownership. Shared routes did not offer withdrawal. |

## Lab evidence

The coordinator verified the explicit `k3s-lab` context and expected kube-vip endpoint, inspected node readiness, labels and taints, and checked Metrics Server. All seven nodes were Ready. The local console listened on loopback only, using kubectl proxy pinned to that context. The opt-in [live fixture](../../scripts/e2e/deployment_automation.py) used a new namespace and checked its identity before cleanup. It never wrote to shared workloads, Flux objects or the public network.

| Worker | Placement and HTTP | HPA and removal |
| --- | --- | --- |
| ARM64 | Project-runtime worker selected by architecture and hostname. The Service proxy returned the ARM64 marker. | 1 → 2 → 1 ready. Two events in the first run and four in the repeat. Same Deployment at one replica after removal. |
| AMD64 | Worker selected by architecture and hostname, with its specific NoSchedule toleration. The Service proxy returned the AMD64 marker. | 1 → 2 → 1 ready. Two events in each run. Same Deployment at one replica after removal. |

The multi-architecture BusyBox 1.36.1 fixture ran as non-root without an API token. Each Pod requested 20 mCPU and was capped at 60 mCPU and 32 MiB. Each policy used 1–2 replicas at 70% CPU. A 90-second CPU load was followed by the controller stabilization period. The smaller live bounds limited lab impact. The 2–8 case used local fixtures.

The initial lab build was `cc886a9`. A repeat used `20c4cf8` after the additional ownership checks. On the integrated build a read-only Chromium journey opened **Network** and **Scaling** against the running fixtures at 390, 720, 1440 and 5120 CSS pixels. No failed requests, console errors or horizontal document overflow were observed. Both runs removed their fixture namespace and stopped the loopback server. All 168 pre-existing Deployment, StatefulSet and DaemonSet identities were still present and healthy after each run. The browser used both light and dark modes. The 720-pixel run used double density.

## Local verification

- macOS ARM64, Go 1.27.5, Node 24.24.0 through mise, uv-managed Python 3.14.11, Chrome 159 and K3s v1.36.3+k3s1.
- `make verify-development` passed on the integrated application. It covered builds, contracts, Go and MCP race tests and vet, Python fixtures, charts, release tooling, SDK checks, 100 web unit tests, 381 main Chromium cases, one certificate platform case and one developer browser case. No Chromium failures or skips. The final test-only additions also passed the focused suite, `go test -race ./...` and `go vet ./...`.
- `go test -race ./internal/app -run '^TestWorkloadPublishingBudget$'` passed. The focused Chromium pattern `workload-publishing|workload-proposal|horizontal-scaling` passed 20 of 20, including a 640 × 450 CSS viewport equivalent to 200% desktop zoom and 320-pixel access checks.
- Cross-compiled the console with `CGO_ENABLED=0 GOOS=linux` for ARM64 and AMD64. The browser and API ran against the local macOS binary. Only fixture workloads ran on the two Kubernetes workers.
- `oasdiff breaking` against the implementation base found no breaking changes. Default chart rendering and the existing Git-enabled configuration were byte-identical to the base. Supplying the workload directory added only `CLUSTERDESK_GIT_WORKLOAD_DIRECTORY`. Clearing it disables the new drafts. No new direct dependencies, permission grants or background workers.

### Resource checks

Compared the existing Service target picker against `1b919a2` using the same 500-Pod SDK fixture with 4 KiB annotations. Each of five paired trials ran 80 reads per session after warm-up with two Go execution threads. Values are medians of the trial p95s and peak resident memory, measured on a shared Mac. The fixture contains Pods without eligible parent targets, so the 27-byte empty result measures the cost of the join. The upstream count remained 15 per request in both builds.

| Sessions | Base p95 | Candidate p95 | Base peak RSS | Candidate peak RSS |
| --- | --- | --- | --- | --- |
| 1 | 11.27 ms | 12.18 ms | 53.2 MiB | 52.8 MiB |
| 5 | 38.61 ms | 38.57 ms | 65.6 MiB | 65.9 MiB |

The short initial one-session sample was noisy. The longer run showed an 8% increase with one session and stable performance with five. These measurements cover the existing target picker. End-to-end provider latency will vary. The new Network view with 500 matching Services used eight reads and 45,540 response bytes, explicitly showing the first 100 matches. The lazy Deployment workspace chunk measured 10,132 bytes of gzipped JavaScript and 2,132 bytes of gzipped CSS.

## Limitations

- No external GitHub draft, human review, merge or real Flux reconciliation was performed. That integration requires a separately approved repository and reviewer. The isolated Git test uses a real file-only remote with simulated GraphQL and Flux observations.
- Public NodePort exposure, load balancer allocation, DNS and Ingress traffic were not exercised in the shared lab. The new tab starts from one Deployment. It does not edit arbitrary provider annotations or append paths to another owner's shared Ingress.
- Kubernetes cannot make checks across several objects atomic. Reviews recheck the target and relevant dependencies near submission. Autoscaling reviews are short-lived and process-local. Refresh after a restart or uncertain response. No release, push or deployment was performed.
