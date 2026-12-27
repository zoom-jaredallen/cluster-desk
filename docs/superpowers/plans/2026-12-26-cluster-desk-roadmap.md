# Cluster Desk roadmap — Implementation Plan

> **For agentic workers** — Use `superpowers:subagent-driven-development` or `superpowers:executing-plans` to implement the plan task by task. Track progress with the checkboxes.

**Goal** — Deliver ten improvements for a solo operator running mixed ARM64 and AMD64 K3s. The first useful result is an explanation of whether a workload can fit before it is deployed.

**Architecture** — Extend the existing request-scoped Go service, generated REST clients and lazy React workspaces. Keep stock K3s useful without extra controllers. A Git-managed resource stays under its reconciler.

**Tech stack** — Go and client-go pinned in go.mod, OpenAPI 3.1, TypeScript, React, the existing Chromium harness and optional provider adapters. See the [architecture guide](../../development/architecture.md), [client register](../../development/clients.md) and [interface standards](../../../DESIGN.md).

**Status** — Proposal based on [9707cf7](https://github.com/zoom-jaredallen/cluster-desk/tree/9707cf7). [Milestone 1 passed its nine acceptance cases](../../evidence/operational-intelligence.md). [Milestone 2](../../evidence/application-deployment.md) is merged. [Milestone 3](../../evidence/gitops-automation.md) is merged at `26da31e`, including owner-requested Deployment networking. Milestone 4 implements the approved [Design D](../../development/governance/README.md), merged into local main at `3626be6` and passed [Pi5 endurance testing](../../candidate-qualification.md#milestone-4-on-pi5). See [platform administration evidence](../../evidence/platform-administration.md). Feature numbers preserve the review's impact ranking. Order within a milestone follows dependencies. Paths, budgets and contracts below are proposed. No release number, deployment or new external service is assumed.

## Delivery sequence

| Plan | Build order and dependency | Milestone demonstration |
| --- | --- | --- |
| [1 · Operational intelligence](2026-12-26-operational-intelligence.md) | F1 capacity and F5 relationships can start separately. F2 alerts consumes their links and independently handles missing data. | Predict a blocked rollout, trace a failed route, then follow its alert through recovery. |
| [2 · Application deployment](2026-12-26-application-deployment.md) | F6 image evidence and F1 feed F3 deployment. Freeze the F3 draft before F9 templates. | Deploy a private app, recover from failed publication and repeat in another namespace from a clean template. |
| [3 · GitOps and automation](2026-12-26-gitops-and-automation.md) | F4 uses existing Git and Flux support. F8 uses F1 for advice and recognizes F4's ownership boundaries. Networking reuses Service and Ingress reviews. All three work independently of Marketplace. | Trace a pull request to a verified rollout. Observe autoscaling and explain a blocked scale decision. Publish a Service and review its route. |
| [4 · Platform administration](2026-12-26-platform-administration.md) | F7 discovery stands alone. F10 builds on existing namespace policies and reuses F6 registry references when configured. | Investigate an unfamiliar operator, then provision and safely resume a bounded namespace setup. |

The sequence is a product priority. Independent reads may ship earlier. F3 must still work with an approved digest and explicit unknown platform state when registry access is disabled. F8 needs reliable resource metrics for CPU scaling, but its read view must work without them. F10 must allow quota-only profiles without F6. Keep existing VM, Marketplace, Quickstart and standalone workflows available throughout.

## Sizing and scope decisions

These are relative estimates for planning. Medium extends a bounded read model or existing policy workflow. Large crosses multiple resource lifecycles or external authorization boundaries. There is no staffing or calendar assumption.

| Milestone | Relative effort | First independently useful increment | Decision before enabling writes |
| --- | --- | --- | --- |
| 1 | F1 medium, F5 large, F2 medium to large | Per-node fit and a read-only incident list | Identify the Alertmanager owner, allowed receivers and silence scope. Keep the inbox read-only until verified. |
| 2 | F6 medium to large, F3 large, F9 medium | Show image platforms alongside node eligibility | Approve registry hosts and identity storage. Start with a private Deployment and existing claims. |
| 3 | F4 large, F8 medium, networking | Show source evidence, scaling owner and network access | Establish the allowed repository root, branch policy and HPA write identity. Keep unsupported sources link-only. |
| 4 | F7 medium, F10 medium | Discover allowed kinds and preview policy differences | Approve the list of visible kinds and the namespace preset source. Keep access changes separately reviewed. |

## Shared work before each milestone

- [ ] **Lead** — Record the base SHA, fixtures and acceptance IDs. Check the [feature brief](../../development/feature-template.md), discovery versions and existing SDK transport. Record a [client decision](../../development/decision-template.md) before a new external client, worker or datastore is introduced. Compare both Go module graphs and update the register for new direct dependencies.
- [ ] **Integrator** — Own `api/openapi.json`, `api/client/generated.go`, `web/src/api/generated.ts`, `internal/app/app.go`, shared authorization, navigation, `web/tests/browser.test.mjs`, chart settings and shared migrations. Add one vertical contract at a time, include denied and incomplete examples, regenerate and publish the base SHA to feature owners. Avoid an all-features API change.
- [ ] **Feature owner** — Own the named new Go files, adapters and fixtures for one feature. **UI owner** owns its new React files and tests. Existing files named as integration points stay with the integrator when shared. Keep changes in a single checkout for sequential work. If parallel work is requested, use separate worktrees and agree on exact paths before editing.
- [ ] **QA and reviewer** — Reproduce failure first, verify the merged revision, inspect the permission and dependency diffs, and record the acceptance IDs against the tested SHA. One coordinator owns any authorized lab run. Keep release approval separate.

## Contract conventions

Paths use the prefix `/api/v1`. A feature with `POST …/review` and `POST …/apply` uses the same resource prefix for both. `GET` lists take a bounded `limit` and opaque `continue` token tied to the query and caller. Reject scope changes. A read-only POST computes a preview without applying or granting an operation. Register full-console routes under the relevant enabled module. Preserve proxy-viewer exclusions. Add typed Go client calls alongside generated models. Exclude new MCP tools initially and test that existing tools cannot invoke a new write through a generic argument.

| Shared shape | Fields and rules |
| --- | --- |
| ResourceRef | cluster identity resolved by server, group, version, kind, namespace where applicable, name, UID, resourceVersion. Resolve through live reads. Names alone cannot establish ownership. |
| Evidence | source, observedAt, state, reasonCode, relevant refs. States include complete, partial, unavailable, unsupported, forbidden, stale and unknown. Keep zero distinct from absent. |
| Review | reviewId, expiresAt, proposed steps, effects, preconditions, evidence. Bind for at most five minutes to actor, cluster, namespace, intent digest and observed revisions. No credentials or raw provider payloads in output. |
| Apply | reviewId, exact target confirmation, requestId. Recheck authority, live identity, ownership and versions. Check absence on create. A changed plan or expired review returns 409 with fresh review guidance. |
| Operation | requestId, per-step state, observed refs, next action. Distinguish accepted, pending, verified, partial, failed and uncertain. A repeated ID with different intent conflicts. An uncertain write requires readback before retry. |

For example, a placement result can include `{"state":"partial","reasonCode":"pod_scope_incomplete","eligibleNodes":null}`. A two-step response can include `{"requestId":"trial-1","state":"partial","steps":[{"kind":"Deployment","state":"verified"},{"kind":"Service","state":"failed"}]}`.

**Authorization.** Every feature requires both the session's feature and scope grants and applicable Kubernetes permissions. Direct sessions use caller credentials. Managed reads respect configured namespace scope even when the service account can see more. Require a write-enabled administrator for managed mutations and separate explicit grants for cluster-wide or provider operations. Reject unapproved actions before upstream effects. Never expand default chart RBAC to make optional features work. Each plan lists incremental verbs. Any existing subworkflow retains its stricter conditions.

**Recovery.** Use server-side dry runs where available, narrow patches, revision tests and UID preconditions. Recheck on apply. Multi-object changes are resumable steps, never an assumed atomic transaction. Reuse the installation journal pattern for persistent receipts where available. Without durable receipts, re-read verified objects and stop for manual review if identity is ambiguous. Audit actor, intent category, target, request ID, review or apply and outcome. Exclude secrets, tokens, raw manifests and user-supplied sensitive strings. Disabling a feature stops its integration and preserves user resources.

## Repeatable test cycle

For each feature use its Go test prefix and file stem from the milestone. For example F1 uses `TestCapacityPlan` and `capacity-plan`. Create `internal/app/<snake_case_stem>_test.go`, `web/tests/<stem>.test.ts` and browser cases named with the stem in the existing browser suite. Add adapter tests beside the adapter. The numbered acceptance cases define fixture inputs and expected assertions.

1. Add a failing case and run the corresponding focused command. Verify it fails for the expected behavior. Implement the smallest passing slice, rerun, add boundary cases and review the diff. Keep each feature independently reviewable.
2. Generate contracts when changed. On this Mac use the managed runtimes below. The project uses npm and its existing package-lock inside Make. Run Make under mise with uv's managed interpreter directory on PATH for recipes invoking python3. Use the pinned toolchain and the [testing standard](../../development/testing.md).

```sh
export PATH="$(uv run --managed-python python -c 'import pathlib,sys; print(pathlib.Path(sys.executable).parent)'):$PATH"
uv run --managed-python python api/generate.py
mise exec -- make contracts web
go test -race ./internal/app -run '^TestCapacityPlan' -count=1
go test -race ./internal/kube
(cd web && mise exec -- node --experimental-strip-types --test tests/capacity-plan.test.ts)
(cd web && mise exec -- node --test --test-name-pattern='capacity-plan' tests/browser.test.mjs)
```

3. Require the named tests to execute and pass. Zero matched tests is a failure. For each milestone run `mise exec -- make framework`, `mise exec -- make verify-development` and `git diff --check`. Install pinned oasdiff via `make install-oasdiff` if absent. Review the generated diff and run the repository's breaking-change comparison against the base OpenAPI. Check chart renders and `mise exec -- make verify-release` for role or deployment changes. Record native builds separately.
4. After review, group the feature, its contract, tests and operator instructions in a focused commit when executing the approved work. Record the exact SHA and any excluded cases. A passing local check does not imply a successful remote build or live qualification.

## Acceptance gates for every feature

- **Identity and failure isolation** — Test the normal case, direct unauthorized request, restricted namespace, changed UID or revision, unavailable API, timeout and cancellation. Check that forbidden objects leave no name, count or detail in results. For writes add expired confirmation, duplicate execution, lost response, external ownership and rollback. Assert zero unintended upstream writes and scan responses, audit and fixtures for planted sensitive values.
- **Browser** — Exercise desktop and 390 px phone, 200% zoom, keyboard, focus return, accessible labels, long names, empty, partial, stale and retry states. Check console errors and failed requests. Retain filters and selection through Back. Test 500 rows for directories. Use the existing table, drawer, review and workspace patterns. Provide a text equivalent for visualizations.
- **Proposed performance gates** — No new idle polling or background worker in a stock install. Default 50 rows, maximum 100 per page and 512 KiB response per new list. Return explicit partial results at a cap. Use bounded joins and at most four concurrent provider reads per request. Cancel on navigation. Measure provider calls, p95, payload and RSS against the same 500-object fixture at the base SHA with one and five sessions. Investigate repeatable regressions above 10% on existing paths before sign-off. Follow [small-cluster measurements](../../development/performance-reliability.md).
- **Live evidence** — Run local fixtures first. Follow [lab access](../../development/testing.md#project-lab-access). On Kubelab verify the k3s-lab context and expected kube-vip endpoint before writes, check readiness, labels and taints, record baseline identities and isolate disposable fixtures. Use compatible images on an ARM64 project-runtime worker and an AMD64 worker, verify placement, and record both separately. Keep workloads off control-plane nodes. Use disposable local K3s for disruptive changes. Never send test notifications or create external PRs without authorization.
- **Completion** — Record feature and case ID, SHA, environment, versions, architecture, command, expected and actual observations, redacted evidence, cleanup and residual risk. Mark passed, failed, blocked or untested. Restore only owned fixtures, verify existing UIDs and data survive and rehearse disabling the feature. Resolve supported-path failures before promotion through the [release runbook](../../development/release.md).

## Review focus

| Risk | Required regression |
| --- | --- |
| Partial inventory looks like spare capacity | F1-B, F8-B |
| A guessed relationship exposes another tenant's object | F5-B, F7-B |
| A failed external request is replayed | F2-C, F3-C, F4-C, F10-C |
| Private inputs survive reuse or reach a different provider | F6-B, F9-B |
| Two controllers fight over replicas | F4-B, F8-C |
