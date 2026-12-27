# Milestone 5 · Application intelligence implementation plan

> **For agentic workers** — Use superpowers:executing-plans or, when delegated, superpowers:subagent-driven-development. Track tasks with the checkboxes.

**Goal** — Explain an outage from one workload, establish what changed and verify the repair from the relevant client location.

**Architecture** — Join existing Activity, controller and trace observations on demand. Keep historical gaps visible and separate passive diagnosis from opt-in connectivity tests.

**Tech stack** — Pinned Go and client-go, OpenAPI 3.1, generated clients, TypeScript and React, Chromium and isolated K3s.

**Spec** — [Project roadmap](../../development/roadmap.md#next-four-milestones) · [Product principles](../../../PRODUCT.md) · Planning base `fb97392`. The [acceptance record](../../evidence/application-intelligence.md) distinguishes the implemented behavior, qualification environments and exclusions.

**Design review** — [Compare A, B and C](../../development/application-intelligence/index.html) · [Secret rotation fixture, observation contract and browser results](../../development/application-intelligence/README.md). Owner approved A as the default with B and C integrated as Network and Configuration.

## Global constraints

Apply the [shared delivery rules](../../development/roadmap.md#shared-delivery-rules) to every task, including file ownership, design selection, permission checks, review and receipt semantics, performance limits and recovery. Paths use the [API shorthand](../../development/roadmap.md#shared-api-and-failure-contract). File names in the ownership table are proposed additions under the indicated directories unless marked existing. Place Go cases beside each implementation in a matching `_test.go` file and browser cases in `web/tests/`.

## Review focus

- Reused workload names cannot join unrelated history (F11-B).
- Clock skew and inaccessible sources leave causality uncertain (F11-C).
- Scaled-to-zero and scheduled consumers still count (F18-A).
- A successful config write can precede a failed restart (F18-C).
- A passing Service check can coexist with failed public TLS (F12-B).

---

## Build order and ownership

Select a Deployment from Workloads or Alerts. Preserve its namespace, original filters and selected incident when returning from a linked resource. Start with F11-A. Freeze the reference and observation types, then develop F18 and F12 independently. Merge their links into the existing `web/src/deployment-workspace.tsx` through the integrator.

| Owner | Go under `internal/app/` | UI under `web/src/` | Browser fixture and test prefix |
| --- | --- | --- | --- |
| F11 | `workload_timeline.go` | `workload-timeline.tsx` | `application-intelligence.browser.mjs` · M5-F11 |
| F18 | `config_consumers.go`, `config_rollout.go` | `config-consumers.tsx` | `application-intelligence.browser.mjs` · M5-F18 |
| F12 | `route_diagnosis.go`, `route_probe.go` | `route-diagnosis.tsx` | `application-intelligence.browser.mjs` · M5-F12 |

## F11 · Application health and change timeline

**P0 · Large.** Build on [application traces](../../application-trace.md), [rollouts](../../rollouts.md), F2 incidents and Activity. Require namespace-scoped get/list on the workload, Pods, ReplicaSets and events for full coverage. Check Activity visibility separately. Flux, Prometheus and Loki are optional. No new history daemon.

**Contract.** `GET N/operations/timeline?kind=Deployment&name=fieldnotes&uid=…&window=1h` returns health, source coverage and ordered observations. Each observation has a stable ID, target reference, source, occurrence time if known, observed time, safe summary, optional field changes and authorized links. Offer 15m, 1h and 24h. Default to 50 rows. Only compare values from retained revisions or recorded changes. Keep raw logs behind their own authorization.

- [x] **F11-A** Write `TestTimelineOrder` with duplicate events and two rollouts. Implement `mergeTimeline(rows []timelineObservation) []timelineObservation` with source-specific deduplication and stable time/ID ordering. Resolve live ownership through `application_trace.go` and `ops_rollouts_detail.go`.
- [x] **F11-B** Add the timeline handler with bounded per-source reads, UID-bound continuation and an allowlist of image, replica, port and reference changes. Link relevant Git revision, Flux observation, certificate, claim, incident and Pod logs without inferring missing history. Cover replacement with `TestTimelineReplacement`.
- [x] **F11-C** Add current health, the first failed relationship, change comparison and separate evidence for subsequent recovery. Link to the existing owner-specific rollback review. Cover missing sources with `TestTimelinePartial`. Refresh after repair without losing the selected interval.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F11-A | One image change precedes the failed readiness event and lost endpoints. Duplicate events appear once. A healthy sibling stays healthy. | Fake-clock Go tests, 500-row paging with tied timestamps and browser navigation from Alerts to logs and back. |
| F11-B | Recreating the same name changes the timeline. A stale link or cursor cannot attach the predecessor's events. No raw config or credentials appear. | API identity and redaction tests, permission loss on page two, disposable Deployment replacement. |
| F11-C | Missing history or a skewed provider clock yields explicit gaps and no assertion of cause. Recovery requires fresh workload and endpoint observations. | Disable each provider, simulate timeout and deny Activity. In K3s break a readiness check, observe failure, restore the reviewed revision and verify recovery. |

**Recovery.** Discard a stale cursor and reload by live identity. Disable the timeline and retain existing Activity, traces and rollout history. Never reverse an incident automatically.

## F18 · Configuration and Secret dependencies

**P1 · Medium.** Reuse [configuration management](../../platform.md), F11 references and existing restart reviews. Resolve consumers from permitted Pod specs and controller templates. Request get/list for the visible workload kinds only. Reverse lookup adds no Secret value grant. A separately authorized editor may replace a write-only Opaque Secret. External issuers and Git owners retain control.

**Contract.** `GET N/operations/config-consumers?kind=Secret&name=db` returns consumer references, reference type, required/optional state, evidence of presence and suggested refresh action. Return missing only on definitive authorized absence. `POST N/operations/config-rollouts/{review,apply}` takes the changed reference and selected eligible controllers. Return one result per consumer. Keep values entirely outside the rollout request and receipt.

- [x] **F18-A** Write `TestConfigConsumers` then implement `collectConfigRefs(spec corev1.PodSpec) []configUse` for env, envFrom, volume, projected, subPath, init and pull references. Deduplicate owned Pods by controller UID while keeping distinct uses. Include CronJob templates and controllers with zero replicas.
- [x] **F18-B** Add dependency review before edit/delete. Show missing, optional, unknown and possibly unused separately. Implement opt-in comparisons for explicitly retained, non-sensitive ConfigMap revisions only. Link approved external secret-manager references to their owner. Test `TestConfigVisibility`.
- [x] **F18-C** After a confirmed edit, offer a separate rolling restart for eligible controllers. Show future Jobs, mount refresh, application reload and manual actions separately. Record progress by configuration revision and controller UID. Test `TestConfigResume`.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F18-A | One shared reference identifies a scaled-down Deployment, a running app and its scheduled Job, with no owner double-counting. Environment and subPath consumers require replacement. | PodSpec table tests including optional keys, repeated references, init containers and pending Pods. Confirm the browser shows each effect. |
| F18-B | Partial access cannot certify an unused Secret. No Secret values appear in responses, diffs, Activity, errors or storage. External ownership blocks direct edit. | Restricted client with request recording, sentinel redaction checks, denied namespace and missing provider fixtures. |
| F18-C | After one restart succeeds and one fails, retry acts only on remaining verified consumers. A changed UID blocks retry. | Drop the apply response, restart the server, repeat the request and count rollout generations. In K3s verify a synthetic new value by an application health marker. |

**Recovery.** Stop further restarts, retain completed steps and show the operator which consumers already refreshed. Restore an approved ConfigMap revision or have the credential owner supply a valid replacement. Recheck health before resuming. No stored Secret rollback copy.

## F12 · End-to-end network diagnostics

**P0 · Large.** Extend F5 and [Deployment publishing](../../workload-services.md). Passive checks need scoped get/list on Ingress, Services, EndpointSlices and Pods. NetworkPolicies and certificate status are optional evidence. Active tests require separate administrator enablement, an authorized route and an approved vantage point. The base view works without a probe provider.

**Contract.** `GET N/operations/route-diagnosis?kind=Ingress&name=shop&uid=…` returns separate paths by host, path, port and protocol. `POST N/operations/route-checks` takes a signed route selection and configured vantage ID. Return hop, source, timestamp, elapsed milliseconds, bounded HTTP status or error class and observed/inferred/unknown state. Exclude response bodies. Recheck target identity and permission before testing.

- [x] **F12-A** Add `TestRouteEvidence` then derive DNS expectations, load balancer allocation, Ingress class and rules, TLS references, Service ports, endpoint readiness and policy evidence from `application_trace_network.go`. Keep unobserved listeners and ambiguous policy evaluation unknown.
- [x] **F12-B** Implement `checkRoute(ctx context.Context, target approvedRoute) (routeResult, error)` using an approved internal origin or optional trusted external observer. Validate destination against configured policy and fresh resolution, fix the connection to an approved address and preserve hostname verification. Limit to three attempts, five seconds each. Reject caller-supplied URLs, redirects and credential forwarding. Test `TestRouteCheckScope`.
- [x] **F12-C** Render separate internal and external results, show the earliest confirmed failure and link to the existing Service, Ingress or Git review. Require an explicit retest after correction. Add `TestRouteRecheck`.

| Case | Acceptance criteria | Required evidence |
| --- | --- | --- |
| F12-A | A bad target port affects one path. A healthy sibling stays ready. No active request occurs on opening the view. | Fake clients for missing endpoints, zero replicas, named ports, absent CRDs, conflicting policies and partial lists. Count network calls. |
| F12-B | Internal HTTP success and an external hostname mismatch remain separate. Unsupported sources stay unverified. An invalid target generates zero outbound calls. | Controlled DNS and HTTPS fixtures, changed address, timeout, redirect and direct denial tests. Record external TLS, DNS, NodePort and LoadBalancer results individually in an authorized lab. |
| F12-C | A repair clears the finding only after a fresh test sees the expected response. Replaced Services invalidate prior results. | Browser test through review, cancel and retry. In K3s break one Service mapping and repair it. Check both client locations with distinct response markers. |

**Recovery.** Disable active probes independently and preserve passive traces. Reverse a reviewed mapping through its owner and retest. Remove only the temporary routes and probe fixtures created by the test.

## Integrated acceptance

- [x] Run the focused selection below before and after implementation. Check for each named test in the verbose output. A zero-test run fails this check.

```sh
go test -race -count=1 -v ./internal/app -run '^Test(Timeline|ConfigConsumers|ConfigVisibility|ConfigResume|RouteEvidence|RouteCheckScope|RouteRecheck)'
(cd web && mise exec -- node --test --test-name-pattern='M5-F' tests/browser.test.mjs)
```

- [x] Run the [shared verification suite](../../development/roadmap.md#verification-for-every-feature) on one integrated revision. Record each case and environment in `docs/evidence/application-intelligence.md`. Include full, restricted and provider-free configurations, costs, failure recovery and fixture cleanup.
- [x] Change a disposable port configuration, follow the incident to the consumer and failed route, restore through its owner and verify the response from both locations. Keep external verification pending if only the internal path ran.
- [x] Review the final diff and commit the qualification record, operator guidance and handoff with any remaining exclusions.
