# Milestone 1 · Operational intelligence — Implementation Plan

> **For agentic workers** — Use `superpowers:subagent-driven-development` or `superpowers:executing-plans` to implement the plan task by task. Track progress with the checkboxes.

[Roadmap and shared requirements](2026-12-26-cluster-desk-roadmap.md) · Proposed against `9707cf7` · [All nine acceptance cases passed](../../evidence/operational-intelligence.md)

**Goal** — Predict a scheduling problem, identify the failing component of a route and surface the incident without relying on an open dashboard.

**Architecture** — Reuse the diagnostics and network adapters. Produce bounded evidence on demand. Delegate unattended evaluation and notification delivery to an optional external provider.

**Tech stack** — Existing Kubernetes request accounting, client-go, Metrics Server, optional Prometheus and Alertmanager, React workspaces.

## F1 · Capacity planning and placement simulator

**Dependencies and files.** Start with [diagnostics](../../diagnostics.md), [request accounting](../../../internal/app/ops_diagnostics_capacity.go) and [node checks](../../../internal/app/ops_diagnostics_pod.go). Create `internal/app/capacity_plan.go` for simulation and `web/src/capacity-plan.tsx` for results. Integrate with Dashboard, Workloads and Rollouts. Test with `TestCapacityPlan` and `capacity-plan`.

**Contract and access.** `GET /operations/capacity` returns per-architecture and node totals. `POST /namespaces/{ns}/operations/capacity/preview` accepts a new draft or an existing workload ref plus requests, replica count, architecture, required selectors, tolerations, claim references and surge. Return candidates, exclusions, unknown constraints, remaining resources and observation time. Get/list nodes and pods, read authorized controller and policy details, optionally get claims, PVs, metrics and history. Full free-capacity claims require complete cluster-wide accounting. Limit cross-namespace consumer details to authorized rows.

- [x] Write F1-A and F1-B first. Split reusable request and predicate evaluation out of diagnostics without changing existing pending-pod results. Use scheduler quantities, init containers, overhead, pod slots and allocatable values. Compare measured usage separately from requests.
- [x] Add a deterministic preview. Count only the extra replicas when scaling up. For rolling updates include coexistence with old pods and peak surge. Subtract each tentative placement before testing the next. Respect architecture, cordons, required affinity, taints, known volume topology and quota headroom. Flag unsupported scheduler constraints and unknown defaults. A greedy failure is an estimate. Never claim the scheduler has guaranteed placement.
- [x] Show **Capacity → Architecture → Node → Contributors** with top requesting workloads, usage history when available and a **Preview change** action. Reuse the same preview from Create, Scale and Rollouts. Show per-node reasons in a table and mobile list. F3 and F8 consume the same preview contract. No write route.
- [x] Run the focused tests and compare predictions with scheduled nodes in an isolated fixture. Remove temporary workloads and confirm disabling the preview restores the existing diagnostic paths.

| ID | Acceptance and test evidence |
| --- | --- |
| F1-A | Go fixture with two AMD64 nodes each having 1500m available and an ARM64 node with 4000m. One 2000m AMD64 pod has zero fitting nodes. Two 1000m AMD64 replicas fit on separate nodes. Verify a third surge pod is flagged. |
| F1-B | Denied pod page, missing metrics and unknown PVC topology produce independent incomplete states. Never display unrestricted headroom from a namespace subtotal. Verify no metrics request when disabled. |
| F1-C | Browser and K3s tests switch architecture and add a selector, taint and quota individually. Each shows the correct blocker. Compare actual placement on both worker architectures. Confirm a running workload is counted once during scale-up. |

## F5 · Application dependency and health visualization

**Dependencies and files.** Reuse [Service links](../../workload-services.md), [Ingress](../../ingresses.md), [rollout identity](../../rollouts.md) and the [application workspace](../../../web/src/application-workspace.tsx). Create `internal/app/application_trace.go`, `web/src/application-trace.tsx` and a pure `web/src/application-trace.ts` for ordering. F1 is optional. Tests use `TestApplicationTrace` and `application-trace`.

**Contract and access.** `GET /namespaces/{ns}/operations/application-trace?kind=Ingress&name=shop&uid=…` accepts Ingress, Service or workload roots. Return nodes with stable IDs, edges with evidence type, health, first failing step per path and continuation. Require scoped get/list on each traversed Ingress, Service, EndpointSlice, Pod, ReplicaSet and controller. Independently gate claim, certificate, Flux and Helm reads. Never retrieve TLS Secret contents. Show external DNS as unverified unless existing authorized evidence is available.

- [x] Add F5-A with two paths and one shared backend. Batch by resource kind and namespace. Verify backend port, EndpointSlice association, target UID, controller chain and owner UID. Use visited IDs, maximum depth 10 and 100 visible objects per page. Flag inconsistent snapshots and truncated branches.
- [x] Add optional certificates, PVCs and delivery owners as side branches. Label selector and name associations separately from verified ownership. Preserve routes with no endpoints, intentional scale-to-zero, missing readiness, denied reads and unsupported external backends as distinct states.
- [x] Add **Trace application** to Apps, workloads and network details. Show a compact, keyboard-navigable tree and ordered text view. Link to diagnostics by UID. Back restores the original root and filters. Expose stable, scope-checked trace links to F2.
- [x] Verify with an isolated HTTP backend and real requests. Compare ready endpoints with actual reachability. Remove the fixture and check the original network pages without optional APIs.

| ID | Acceptance and test evidence |
| --- | --- |
| F5-A | With a valid TLS reference, a healthy route and a second service selecting no ready pods, only the affected branch flags the first broken connection. Separate a mismatched selector from a failing readiness probe. |
| F5-B | Test a replacement UID, cycle, duplicate labels, foreign namespace and denied optional read. No false owner, loop, hidden identity or write action appears. Verify bounded calls at 500 pods. |
| F5-C | Browser opens the failing pod, returns to the same trace, then observes recovery. On disposable K3s compare a failed response before repair with a successful response after repair. Never infer external reachability solely from readiness. |

## F2 · Centralized alerting and recommendations

**Dependencies and files.** Build on [monitoring](../../monitoring.md), [certificate rule drafts](../../certificate-platform.md), application and desk backup status, GitOps and Longhorn. F1 and F5 supply optional context links. Add `internal/app/incident_inbox.go`, `internal/app/alert_delivery.go`, `web/src/incident-inbox.tsx` and operator instructions in `docs/monitoring.md`. Use `TestIncidentInbox` and `incident-inbox`.

**Contract and access.** `GET /operations/incidents` returns severity, fingerprint, state, first/last observed times where known, affected ref, reason, recovery link and provider coverage. `POST /operations/alerts/rules/preview` exports scoped rule drafts. Add `POST /operations/alerts/silences/review` and `…/apply` only for an explicitly authorized integration. Reuse each source's read permissions. Restrict provider-wide reads and silences to unrestricted managed administrators or trusted local administrators with explicit configuration. No new Kubernetes writes. Credentials remain server-side.

- [x] Start with deterministic checks for failed backups, degraded volume replicas, certificate expiry, stalled Flux revision, failed rollout and pending pod. Add node pressure, missing endpoints, guest failures and authorized authentication-failure summaries. Use a fingerprint of cluster, source, UID and rule. Deduplicate repeated evidence, preserve severity and distinguish actionable failure from preventive advice. Never resolve an incident from missing evidence.
- [x] Add **Operations → Alerts** with Active, Silenced, Resolved and Recommendations. Filter by severity, namespace and source. Show a reason, last observation, relevant trace and next action. When history is unavailable, label current checks as a snapshot. Keep a bounded local session history separate from provider history.
- [x] Offer threshold and duration presets, rule export, receiver mapping and read-only delivery health for an approved existing Prometheus/Alertmanager installation. Validate the rule source and metric availability. Delegate channel secrets, routing, retries and resolved notifications to the provider. Use an exact rule and resource match, reason, actor and expiry for silences. Refuse broad matches. Query existing receipts after timeouts. Distinguish provider reachability from confirmed delivery.
- [x] Exercise with a disposable receiver. Disable the connector, remove only test rules and silences, and confirm local checks remain available. Document which conditions have continuous coverage and which require the console to be open.

| ID | Acceptance and test evidence |
| --- | --- |
| F2-A | A fake-clock test replays a failed backup three times. One incident links to the correct job. A verified replacement backup clears it. A provider outage leaves status unknown. A recreated resource starts a distinct incident. |
| F2-B | A restricted user receives only authorized local evidence and cannot silence via direct POST. Browser tests verify recommendation separation, failed source disclosure, deep links and useful operation with all external providers disabled. |
| F2-C | With a disposable evaluator and local notification sink, cross a threshold for the configured duration, observe firing, create a 5-minute silence, simulate a lost reply and verify one silence. Verify expiry, renewed firing and resolved notification. Never use a real recipient for this test. |

## Exit demonstration

- [x] Run the [shared gates](2026-12-26-cluster-desk-roadmap.md#acceptance-gates-for-every-feature) on one candidate. Stage an unschedulable replica and a failing route, explain both from the console, restore service and observe recovery. Record time to identify the responsible object, false positives, API calls and disabled-provider behavior.
