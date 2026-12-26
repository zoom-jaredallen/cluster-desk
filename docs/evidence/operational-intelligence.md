# Operational intelligence qualification

26 December 2026 · Baseline `9707cf7` · Integration `9f48e18` · Trace corrections `b606255` · Tested code and fixtures `f7ef736`

## Acceptance results

| Case | Outcome | Evidence |
| --- | --- | --- |
| F1-A · Fragmentation | Pass | Two AMD64 workers each had 1500m of CPU available. The 2000m draft fit neither. Two 1000m replicas split across the workers and the surge replica did not fit. The ARM64 node was excluded. A 25% Deployment surge rounded up to five extra Pods for 19 replicas. Recreate added none. |
| F1-B · Incomplete evidence | Pass | Denial on a subsequent Pod page, unavailable metrics and denied PVC evidence produced independent states. No remaining capacity was reported for partial or namespace-only coverage. Disabled metrics made zero metric calls. |
| F1-C · Actual scheduling | Pass | Browser tests changed architecture, selector, toleration and quota independently. K3s scheduled each test Pod on its predicted worker. Previewing two replicas from one counted one additional Pod. The untolerated AMD64 taint, impossible selector and quota each blocked placement. |
| F5-A · First failing connection | Pass | Three paths, a TLS reference and two Services shared a graph. Both healthy routes stayed ready. Only the affected path identified the unready Pod. The selector mismatch fixture instead identified the Service. No TLS Secret was fetched. |
| F5-B · Identity and scope | Pass | Tests covered a changed UID, cyclic ownership, duplicate labels, foreign namespace, unavailable optional APIs and a 500-Pod graph. Its first 50-node page required seven upstream calls. Failed current rollouts override old ready replicas. A successful Job retry and a recovered CronJob preserve failed history without failing the current path. |
| F5-C · Diagnosis and recovery | Pass | Chromium opened the failing Pod by UID, returned to the original trace with Back and refreshed after repair. Both lab Services failed real HTTP requests before the selector repair and returned the correct architecture marker afterward. |
| F2-A · Incident lifecycle | Pass | With a fake clock, three observations of one failed backup produced one fingerprint and linked the original Job. A verified later receipt resolved it. Unavailable receipts retained unknown status, including on first read. A replacement UID produced a new fingerprint. |
| F2-B · Scope and optional providers | Pass | Restricted viewers, operators and namespace administrators received no shared provider data and could not POST a silence or export a shared rule. Tests exercised permission loss, partial sources, recommendations, trace links and unavailable delivery. Local checks worked in the lab with the connector disabled. |
| F2-C · Delivery | Pass | Real Prometheus evaluated the exported rule at a threshold of three restarts for one minute. The local webhook received firing. Alertmanager accepted the five-minute silence, the proxy returned 502 and the repeated confirmation found the same receipt. Only one write reached Alertmanager. No notifications arrived during the silence. Firing resumed after expiry and the receiver got a resolved message when the ten-minute counter window closed. Both containers exited and were removed. |

The [capacity](../capacity-planning.md), [trace](../application-trace.md) and [alert](../monitoring.md#alerts) guides describe supported inputs, permissions and limitations. No Kubernetes writes were added to Cluster Desk. The optional silence is a write to the configured Alertmanager.

## Verification

The host ran macOS ARM64, Go 1.27.5, mise Node 24.24.0 with npm 11.21.3, uv Python 3.14.11, Helm 3.22.1 and Chrome 159.0.8154.113 in headless English (US) mode. The lab ran K3s v1.36.3+k3s1.

- `mise exec -- make verify-development` passed on `9f48e18`, including 359 main Chromium cases, one certificate-platform browser case and one developer browser case. The final trace changes are server-side. The final browser test changes extend the same four workflows. All affected suites were rerun below.
- On `f7ef736`, `mise exec -- make framework test lint verify-release` passed the framework checks, OpenAPI generation check, production UI build and type check, all Go and MCP race suites, 96 UI unit tests, vet, module conformance, release tests and Helm checks. MCP vet, all 68 Python end-to-end fixture tests and a focused 15-test Chromium rerun also passed. npm reported an existing install-script warning for optional fsevents. No dependency or lockfile changed.
- `go test -race ./internal/app ./internal/accounts ./api/client -run 'Test(CapacityPlan|ApplicationTrace|IncidentInbox)' -count=1 -v` passed all 43 top-level tests, plus 23 subtests.
- Reviewed all three workspaces at desktop and 390 px. The four Chromium workflows also exercised the equivalent of 200% desktop zoom (640 × 450 CSS pixels and device scale 2), keyboard tree navigation, ordered text, tabs, stale delivery and recovery. No uncaught page errors, console errors, failed HTTP statuses or unexpected transport failures appeared in the instrumented run. Four existing browser transfer budgets passed.
- The initial lab fixture exposed an empty EndpointSlice encoded with explicit null endpoints. A failing regression preceded the fix. The fixture also needed to check the failed connection separately from resource health and isolate its deliberately impossible selector from the next architecture. All three corrections were retested.

## Disposable K3s exercise

The test used a loopback, read-only local console pinned to the verified lab context. The coordinator checked the endpoint, worker labels, readiness and taints before writes. [The opt-in fixture](../../scripts/e2e/operational_intelligence.py) uses a random namespace, worker-only selectors, UID-checked Service patches and a namespace identity check before cleanup. Run only with the approved lab endpoint and a matching local console.

```sh
uv run --managed-python python scripts/e2e/operational_intelligence.py \
  --context k3s-lab --expect-server "$EXPECTED_LAB_SERVER" --port "$LOCAL_DESK_PORT"
```

| Worker | Placement and scale | Failed route to responsible object | After repair |
| --- | --- | --- | --- |
| AMD64 | Predicted and observed the same tainted worker after toleration. One additional replica. | 0.14 s, two Desk requests | HTTP body matched, trace ready, incident resolved |
| ARM64 | Predicted and observed the same project-runtime worker. One additional replica. | 0.14 s, two Desk requests | HTTP body matched, trace ready, incident resolved |

Times cover the failed HTTP probe, incident lookup and trace lookup in the final automated run. They do not measure human diagnosis time. After repair the only active incident in the fixture was the intentionally blocked Pod. No unexpected active incidents remained. The namespace was removed. All pre-existing namespace and workload controller UIDs, desired counts and ready counts matched the pre-run snapshot. All seven nodes were Ready and all 168 existing controllers met their desired counts.

## Disposable provider exercise

The [Docker Desktop fixture](../../scripts/e2e/alert_delivery.py) uses Prometheus 3.5.0 and Alertmanager 0.28.1 with a local metric source, webhook and a proxy that drops a successful silence response. It creates its own console processes with a dummy kubeconfig. It never needs a real channel or lab credentials.

```sh
go build -trimpath -o bin/clusterdesk ./cmd/clusterdesk
uv run --managed-python python scripts/e2e/alert_delivery.py --binary bin/clusterdesk
```

Promtool also checked the exported expression with a synthetic counter before, during and after the firing interval. A separate Alertmanager replay returned the same receipt after the forced 502, sent the next firing notification about 303 seconds after the first, then sent the resolved message. The delivery implementation was identical in `9f48e18` and `f7ef736`.

## Small-cluster measurements

A temporary Go test overlay exercised the existing loopback inventory fixture with 100 VMs and 400 claims and a separate synthetic 500-Pod inventory for each new handler. Each run used two Go workers, five warm-up batches and 40 measured batches with one or five distinct readers. Each reader's request was timed separately. Existing inventory numbers are medians of three runs per configuration. The new endpoints had no baseline implementation. Their figures are one run each. Upstream reads include unsuccessful optional-source lookups. RSS is peak memory of the complete test process, including its fixture.

| Endpoint and revision | Upstream calls per request | Response bytes | p95 ms, 1 / 5 readers | Peak RSS MiB, 1 / 5 readers |
| --- | ---: | ---: | ---: | ---: |
| Existing inventory, `9707cf7` | 9 | 27,292 | 1.52 / 3.52 | 39.12 / 42.89 |
| Existing inventory, `f7ef736` | 9 | 27,292 | 1.36 / 3.62 | 39.20 / 43.30 |
| Capacity | 6 | 1,352 | 3.75 / 16.01 | 41.81 / 49.70 |
| Service trace | 7 | 13,527 | 2.49 / 6.58 | 41.23 / 52.05 |
| Local incident inbox | 15 | 30,428–30,431 | 2.75 / 9.87 | 40.33 / 47.30 |

The existing inventory did not show a repeatable regression above 10%. All measured responses stayed below 512 KiB. There is no new idle polling loop. These are local fixture results. Actual times depend on cluster latency, permissions and the installed controllers.

## Limits

- Placement is a bounded greedy estimate. Admission-time changes, scheduler plugins, races and unknown storage topology can change the decision.
- The live probe used the Kubernetes Service proxy. External DNS, ingress reachability from the public internet and TLS trust were outside the exercise. Optional controller failures and authorization changes were exercised with isolated fixtures.
- Local alerts describe observations while the console is in use. Continuous evaluation requires the operator to install a rule and configure routing. The included draft covers Pod restarts. Silence reviews are process-local and expire after two minutes.
- No shared monitoring rules, release, production deployment, GitOps change or external notification recipient was used.
