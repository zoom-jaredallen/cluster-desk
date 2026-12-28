# Milestone 5 acceptance evidence

28 December 2026 AEDT · Local branch `codex/milestone-5-application-intelligence` · [Implementation plan](../superpowers/plans/2026-12-28-application-intelligence.md) · [Operator guide](../application-intelligence.md)

The integrated server, API and chart are at `460b182`. The final UI candidate `02ac92e` includes the browser viewport fix, interval preservation across tabs, compact layout regression checks and a corrected accessible restart prompt. The baseline for the implementation diff is `f828a7a`. No release or installation change was made.

The selected design puts the timeline and incomplete restarts together on **Health**. The same Deployment opens [Network](application-intelligence/network.png) and [Configuration](application-intelligence/configuration.png). Compare [desktop Health](application-intelligence/health.png) and [phone Health](application-intelligence/phone.png). These images use synthetic browser fixtures.

## Acceptance cases

| Case | Result | What was observed |
| --- | --- | --- |
| F11-A | Passed | The image change preceded the failed readiness event. Duplicate evidence appeared once, the selected Service lost endpoints and the healthy sibling stayed separate. Chromium followed Alerts to Health and UID-bound Pod logs, then returned to the original filter. |
| F11-B | Passed | Paging through 500 tied events returned each once. A permission change invalidated continuation. A replacement Deployment with the same name rejected the earlier UID in K3s. Sentinel fields were absent from the timeline. |
| F11-C | Passed | Skewed times and inaccessible history produced gaps. Breaking the readiness endpoint degraded the app. Restoring the file and re-reading the workload and endpoints showed recovery. A 24-hour interval survived Network and refresh. The fixture restored the health endpoint directly. Revision review and rollback use the existing rollout workflow. |
| F18-A | Passed | Consumers included direct references, init containers, optional keys, projected sources, subPath, pull credentials, a scaled-down Deployment and scheduled work. Owner resolution avoided double counting. The UI distinguished replacement, future runs and manual follow-up. |
| F18-B | Passed | Partial access remained incomplete. Reference lookup used Secret metadata. Synthetic values were excluded from the projections and restart receipts. Controller ownership blocked direct actions. ConfigMap comparisons required explicit retention. |
| F18-C | Passed | Losing a patch response and reopening the database preserved completed work. Retry only processed eligible remaining targets. Replacement, owner changes and concurrent submissions blocked unsafe replay. In K3s, one of two consumers picked up the new marker. Repeating the request left its generation and its sibling unchanged. |
| F12-A | Passed | One bad target port failed independently of a healthy sibling. Opening the view issued no active checks. Missing policy evidence stayed unknown. |
| F12-B | Passed | Internal HTTP succeeded while the wrong certificate hostname failed. Unapproved, expired and changed destinations produced no outbound connection. An independent client verified the repaired HTTPS path. The console identifies the source of its own checks and leaves outside-client access unverified. |
| F12-C | Passed | A stale selection could not probe a replacement Service. After repairing the mapping, the operator explicitly refreshed and retested. The internal Service and independent NodePort client returned their distinct expected markers. The Ingress trial also recovered. |

## Local checks

Use the [repository toolchain](../development/testing.md#local-checks) and a built web distribution. Run from the project root.

```sh
export MISE_NODE_VERSION=24
mise exec -- uv run --managed-python make verify-development FRAMEWORK_PYTHON=python
go test -race -count=1 ./internal/app ./internal/kube
go test -race -count=1 -v ./internal/app -run '^Test(Timeline|ConfigConsumers|ConfigVisibility|ConfigResume|ConfigMapHistory|Route|ApplicationTrace)'
(cd web && mise exec -- npm run build && mise exec -- node --test --test-name-pattern='M5-F' tests/browser.test.mjs)
```

- **Integrated checks** — `make verify-development` passed in a clean worktree at `460b182`. This included Go race tests, vet, framework, API and release checks, 107 web tests, 400 Chromium tests, separate certificate and developer browser suites and SDK checks. An earlier draft hid existing workload actions on Health and exposed a viewport reset issue. All five failing cases passed again.
- **Candidate checks** — 33 focused Go tests passed under the race detector. On `6aa4559`, both Go packages passed a fresh race run, the generated client check passed, 107 web unit tests passed and 46 Chromium tests passed, including all 11 Milestone 5 browser cases. The selection included existing workload actions, Git proposals, scaling, networking, discovery and performance checks. After changing the confirmation label, the production web build and all 11 Milestone 5 browser cases passed again on `02ac92e`. These selections overlap. The full suite ran on the integrated revision.
- **Contract** — Compared all pre-existing OpenAPI paths and component schemas with the baseline. Eight paths and 25 schemas were added. The generated clients match. Default and enabled Helm templates omitted and included the three optional settings respectively. No new Kubernetes grant or third-party dependency was added.
- **Recovery** — Tests cover admission, journal capacity, an interrupted request, server restart, re-review by the same account, denial, replacement and partial completion. A browser regression previously reset the interval to one hour. Another split eight mobile tabs into uneven rows. Both now have focused checks.
- **Browser** — Chromium covered light and dark themes at widths from 320 through 5120 px. The compact view keeps the Delivery tab when the duplicate toolbar shortcut would wrap. A shared zoom helper now restores the actual phone viewport after a desktop check.

## Isolated K3s

On `6aa4559` both isolated trials passed. The [two-node fixture](../../scripts/e2e/application_intelligence.py) uses a private Docker network, K3s v1.33.5 and an ARM64 worker. It requires Docker with the K3s and BusyBox images available. Run only on an isolated development host. The temporary K3s nodes require privileged containers.

```sh
mkdir -p bin/m5
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o bin/m5/desk ./cmd/clusterdesk
uv run --managed-python python scripts/e2e/application_intelligence.py --binary bin/m5/desk --arch arm64
```

The fixture confirmed a console Secret edit against the live UID and revision. It detected the old application marker, reviewed and applied one selected restart, verified a fresh response, then replayed the receipt. It broke and restored a Service mapping, failed and restored readiness, and recreated the Deployment. A separate temporary trial added Traefik, ServiceLB, private DNS, two locally trusted test certificates and a client outside K3s. That trial extends the committed fixture and requires separate setup.

| Path | Observation |
| --- | --- |
| ClusterIP | A Cluster Desk GET reached the expected application marker after the reviewed restart. |
| NodePort | A separate Docker client reached the worker port, lost access with the invalid mapping and verified the repaired edge marker. |
| DNS | A client on the private network resolved the test hostname to the worker. |
| LoadBalancer | K3s ServiceLB allocated the worker address. The independent client reached Traefik through that address. |
| TLS | The client and the console rejected the wrong hostname. Both accepted the corrected certificate. |
| Ingress | The HTTPS response matched the expected marker. Breaking the named port failed the request. Repair and a new test restored it. |

Both trials removed their containers and private networks. These tests cover a client outside K3s on an isolated network. Public Internet routing and cloud load balancers remain untested. Both built-in checks originate at Cluster Desk.

## Mixed Kubelab

On `460b182`, the coordinator verified the explicit lab context and API endpoint, node readiness, labels, taints and pressure. A temporary namespace contained two BusyBox Deployments, a ConfigMap and ClusterIP Services. The local console used read-only access with probes and restart writes disabled.

| Worker | Placement and evidence |
| --- | --- |
| ARM64 project runtime | Verified actual node and image, healthy timeline, configuration reference, ready route and Service proxy marker. |
| AMD64 | Verified actual node and image, healthy timeline, configuration reference, ready route and Service proxy marker. |

The disposable namespace was removed after checking identity. All seven nodes were Ready. Pre-existing identities and readiness for 168 controllers, 101 claims, 20 Flux reconciliations, tracked restart counts and available throttle counters were unchanged. Four older failed Pod records were left untouched. The Service proxy check covers internal access only.

## Cost and limits

A local non-race run of `go test -count=1 -v ./internal/app -run '^TestTimelineReaderCost$'` measured five rounds against 500 synthetic events. Each first page used 14 upstream HTTP calls and returned 24,910 bytes. One reader measured 5.64 ms median and 10.44 ms p95. Five concurrent readers measured 7.76 ms median and 9.91 ms p95. These small loopback samples measure a single endpoint. They cannot predict a whole page or a Pi5 installation.

The on-demand view installs no history collector. Unobserved changes, missing identities and unavailable providers leave gaps. Rollout verification establishes replica state. Confirm adoption with an application-specific check. Active probes, restart writes and optional ConfigMap retention remain disabled by default.

The later [Pi5 deployment](../validation.md#milestone-5-on-pi5) and [two-hour comparison](../candidate-qualification.md#milestone-5-on-pi5) cover the integrated main revision with optional writes and probes off. Persistent growth under enabled writes and downgrade with retained records still require separate qualification.
