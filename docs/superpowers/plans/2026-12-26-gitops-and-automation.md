# Milestone 3 · GitOps and automation — Implementation Plan

> **For agentic workers** — Use `superpowers:subagent-driven-development` or `superpowers:executing-plans` to implement the plan task by task. Track progress with the checkboxes.

[Roadmap and shared requirements](2026-12-26-cluster-desk-roadmap.md) · Proposed against `9707cf7` · All acceptance tests pending

**Goal** — Let an operator propose a source-controlled workload change and understand or configure automatic scaling without competing with an existing controller.

**Architecture** — Keep GitHub responsible for review and Flux responsible for reconciliation. Use the Kubernetes autoscaling API for independent Deployments. Changes in ownership invalidate pending reviews.

**Tech stack** — Existing GitHub client, Flux discovery, Kubernetes autoscaling/v2, resource metrics, Go and React.

## Development checkpoint · 27 December 2026 AEDT

The local branch `codex/milestone-3-gitops-automation` starts from `0e85a30`.
[Compare the three interactive designs](../../development/gitops-automation/README.md)
before choosing a production workflow. The proposed sequence starts in the
Deployment inspector, compares the field in Git at review and shows delivery
events after submission. The studies run on synthetic data.

- **F4-A and F4-B, partial.** `WorkloadImageEdit.Plan` checks the selected
  file and its siblings within one plain Kustomization of up to 32 direct
  YAML resources. It refuses ambiguous identities, transforms and stale
  image values. Only the named regular container's image may change.
  The caller must pin every read to one verified commit and prove Flux
  inventory, source ownership, configuration, access and live identity.
  Keep `Change.Content` inside the Git writer. Return only the field diff.
- **F8-A through F8-C, partial.** `horizontalScalingEvidence` checks policy
  ownership, target and policy revisions, bounds, CPU requests, and coverage.
  Tests include K3s-managed resources, a sidecar added at admission and
  a Pod from an older ReplicaSet. The caller must supply fresh, authorized
  observations for all eligible Pods and complete namespace policy lists.
  Run the checks both at review and before a write. Replica changes still
  need their own source and permission checks.
- **Verification.** At `8f5eeaa`, the three packages `internal/gitvm`,
  `internal/app` and `internal/kube` passed Go race tests and vet. The web
  build and handbook checks passed. No handler, OpenAPI or runtime UI
  changed. The helpers cannot open a pull request or change a live policy.
- **Next.** Connect read-only evidence and permissions with fake GitHub,
  Flux and Kubernetes clients first. Cover stale reads and denied access
  before implementing draft creation, retry handling, dry runs and writes.
  No acceptance case is complete. No external draft, lab mutation or live
  controller test was performed for Milestone 3.

## F4 · GitOps changes and pull requests

**Dependencies and files.** Extend [Flux delivery](../../delivery.md), [drift inspection](../../drift.md) and the [console proposal pattern](../../../internal/app/console_proposal.go). Add `internal/gitvm/workload.go` for source edits, `internal/app/workload_proposal.go` for policy and tracking and `web/src/workload-proposal.tsx`. Integrate with Workloads and GitOps. Use `TestWorkloadProposal`, `workload-proposal` and `go test -race ./internal/gitvm -run '^TestWorkloadProposal'`.

**Contract and access.** `POST /namespaces/{ns}/workload-proposals/review` accepts workload ref, container name and target digest. Return source ref, repository-relative file, base commit, redacted field diff and excluded reasons. `…/apply` creates a draft only. `GET /namespaces/{ns}/workload-proposals/{requestId}` returns branch, PR, checks, merge, applied source revision, rollout and endpoint evidence. Require authorized Deployment, ReplicaSet, Pod, HPA, Flux GitRepository and Kustomization reads. Gate EndpointSlice reads separately. Require explicit Git administrator capability and a configured repository, branch and path. Use a scoped identity with repository content and pull request permissions. No Kubernetes workload write, default-branch update or auto-merge.

- [ ] Start with a plain single-document Deployment tracked by one local Kustomization. Verify live inventory, ownership, applied commit and Git source. Resolve exactly one file within the configured root. Reject ambiguous overlays, generated files, path escapes, remote bases and multiple owners. Offer a source link when safe. Refuse edits when file identity is uncertain.
- [ ] Change one named container image to an immutable digest, preserving unrelated bytes. Compare parsed before and after to ensure the only semantic change is the reviewed field. Avoid displaying unfiltered source content. Recheck the base and live UID before creating the feature branch. Abort on conflict. Add replicas as a second slice only after F8 proves that no HPA owns scaling and the desired field is explicit.
- [ ] Add **Propose change in Git → Review diff → Create draft PR**. Use a deterministic request-specific branch and verify its base and patch before resuming. Recover a lost create response by finding the matching branch and PR. Never force-push, merge, close or delete a human-owned branch.
- [ ] Track closed, blocked, merged, reconciled and workload-ready independently. Match the merge commit or a verified descendant retaining the intended field, then check observed generation, ready replicas and applicable endpoints. Show pending or unknown on missing evidence. Offer a fresh reverse proposal based on current source after failure. Leave human approval intact.

| ID | Acceptance and test evidence |
| --- | --- |
| F4-A | Fake GitHub and Flux fixtures produce a single-field draft. Assert comments and unrelated settings survive, no Kubernetes write occurs and checks, merge, reconciliation and readiness are independently visible. A failed rollout after merge stays unresolved. |
| F4-B | Replace the Deployment UID, edit the branch head, introduce a transform, revoke repository permission or add an HPA before a replica edit. Reject the stale change. Verify direct restricted requests create no remote branch and rendered diffs contain no fixture secrets. |
| F4-C | Simulate timeout after branch creation and again after PR creation. Repeating the same request yields one branch and one PR. A colliding mismatched branch stops. Exercise closed-unmerged, superseded and revert paths. |
| F4-D | Browser tests cover source links, keyboard diff review and return to deployment. Use an isolated Git remote and Flux fixture for reconciliation. An actual GitHub draft and merge test requires a separately authorized disposable repository and reviewer. Record that integration as untested until exercised. |

## F8 · Horizontal Pod Autoscaling

**Dependencies and files.** Reuse [manual scaling](../../workloads.md), [rollout health](../../rollouts.md) and F1 capacity preview. Add `internal/app/horizontal_scaling.go`, `internal/kube/autoscaling.go` and `web/src/horizontal-scaling.tsx`. Integrate with manual Scale and F4. Use `TestHorizontalScaling` and `horizontal-scaling`.

**Contract and access.** `GET /namespaces/{ns}/autoscalers` returns matched target refs, minimum, maximum, current and desired replicas, metrics, freshness, conditions and last scale time. `POST /namespaces/{ns}/autoscalers/review` and `…/apply` accept create, edit or removal of an independently managed CPU policy. Get/list autoscaling/v2 horizontalpodautoscalers, apps/v1 deployments, Pods, authorized events and metrics.k8s.io Pod metrics. Separately gate HPA create, patch and delete. No new permission to mutate the scale subresource. The HPA controller handles scaling.

- [ ] Discover autoscaling/v2. Resolve scaleTargetRef by group, kind and name, then bind the live Deployment UID at review. Detect multiple autoscalers, ambiguous ownership, stale observations and unsupported metrics. Keep complex or externally managed policies read-only. Provide recent scaling events with retention limits.
- [ ] Expose current and desired counts, conditions, limiting reasons and F1's estimated headroom at maximum replicas. Warn on conflicting manual Scale. Require a fresh HPA ownership check before manual replica writes and F4 replica proposals. A forbidden HPA lookup must never be represented as proof of absence. Keep ordinary read workflows usable.
- [ ] For an independent Deployment validate positive bounds, minimum no greater than maximum, positive CPU target, relevant CPU requests and current metric availability. Use server dry run. Recheck the target, policy UID, resourceVersion and absence of competing owners before apply. Do not rewrite container requests automatically. For Flux-owned HPA changes provide a source link until a specific policy editor is approved.
- [ ] Show **Remove autoscaler** consequences. Preserve observed replicas after removal and offer separately reviewed manual scaling. Record a sanitized prior policy for a new recovery review. Do not restore replicas implicitly during rollback.

| ID | Acceptance and test evidence |
| --- | --- |
| F8-A | Use min 2, max 8 and CPU target 70%. Test admission, valid status, observed transitions and ScalingLimited. When F1 estimates six replicas fit, display the discrepancy without silently reducing max. |
| F8-B | Missing CPU requests, stale or denied metrics, incomplete placement data, unsupported APIs, zero bounds and reversed bounds each have an explicit explanation. No fabricated utilization or improper create. Verify complex existing policies remain inspectable. |
| F8-C | Add a second HPA or Flux owner between preview and apply. Reject stale manual and Git replica changes. Test concurrent edits, lost replies and UID replacement. Verify one HPA per intended target and no change to existing external policies. |
| F8-D | Browser and disposable K3s tests use a capped CPU workload with Metrics Server. Observe a real increase, then scale-down after the controller's stabilization period. Record events and observed count within bounds. Remove the owned policy and verify the workload survives on both architectures. |

## Exit demonstration

- [ ] Run the [shared gates](2026-12-26-cluster-desk-roadmap.md#acceptance-gates-for-every-feature). Demonstrate one Git-controlled image rollout and one independent autoscaler. Keep reviewer approval and scaling authority visible. Report local, real controller and external GitHub evidence separately.
