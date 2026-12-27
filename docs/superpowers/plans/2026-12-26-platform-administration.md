# Milestone 4 · Platform administration — Implementation Plan

> **For agentic workers** — Use `superpowers:subagent-driven-development` or `superpowers:executing-plans` to implement the plan task by task. Track progress with the checkboxes.

[Roadmap and shared requirements](2026-12-26-cluster-desk-roadmap.md) · Proposed against `9707cf7` · [Implementation and acceptance results](../../evidence/platform-administration.md)

**Design review** — [Compare the three offline prototypes](../../development/governance/index.html) and read the [findings and recommendation](../../development/governance/README.md). The owner selected [Design D](../../development/governance/impact.html).

**Goal** — Inspect a previously unsupported operator and prepare a consistent namespace without granting unrestricted API access or replacing existing policies.

**Architecture** — Use Kubernetes discovery and a bounded metadata projection for unfamiliar types. Compose namespace creation and existing policy reviews into a resumable setup. Both features remain useful on stock K3s.

**Tech stack** — client-go discovery and the bounded REST transport for explicit metadata negotiation, core/v1 ResourceQuota and LimitRange, the existing signed viewer runtime and React directories.

## F7 · Read-only custom resource explorer

**Dependencies and files.** Reuse [signed viewers](../../modules.md) and the [existing viewer adapter](../../../internal/kube/viewer.go). Add `internal/kube/custom_resources.go`, `internal/app/custom_resources.go`, `web/src/custom-resources.tsx` and a small projection model. Use `TestCustomResources` and `custom-resources`. No dependency on catalog installation.

**Contract and access.** `GET /operations/custom-resource-types` returns visible group, kind, served versions, preferred version, scope and an opaque type ID. `GET /namespaces/{ns}/custom-resources/{typeId}` returns paged UID, name, age, version and permitted condition summaries. `GET /namespaces/{ns}/custom-resources/{typeId}/{name}?uid=…` returns authorized details and a signed viewer link if available. Require discovery, separately granted get/list on apiextensions.k8s.io/v1 customresourcedefinitions for definition details and explicit get/list on the approved namespaced resource. Never add blanket resource grants. Exclude cluster-scoped instances from the first version.

- [x] Use discovery to resolve served types. Distinguish APIs with confirmed CRDs from other aggregated APIs. With denied CRD reads, show only independently approved mappings and disclose missing definition coverage. Revalidate type ID, version, namespace, session and policy on every request. Reject subresources, arbitrary paths and stale discovery tokens.
- [x] Request partial metadata by default. Return a positive field allowlist. For approved kinds with explicit status access, map recognized condition type, status and transition time. If a metadata-only read is unsupported, stop unless a separately approved adapter exists. Omit raw status, messages, labels, annotations, spec, managed fields and unknown payloads.
- [x] Build **Resources → Definitions → Instances → Details** with version selection, search, pagination, partial states and direct links to signed viewers. Hide unavailable sensitive types from restricted sessions. Preserve selection through navigation and invalidate it on scope or UID change. No editor, shell or generic delete.
- [x] Verify version removal, cancellation and discovery refresh. Disable discovery and ensure existing signed viewers still load with their own permissions. Remove only synthetic definitions from a disposable cluster after checking the fixture instances.

| ID | Acceptance and test evidence |
| --- | --- |
| F7-A | On disposable K3s install a synthetic namespaced Widget CRD with two served versions. Verify instance count, correct preferred version, metadata fallback and optional approved condition state. A pre-existing curated viewer remains reachable. |
| F7-B | Seed sensitive fixture markers in every excluded field. Inspect browser payload, API, logs and audit. A forged type ID, wrong namespace, subresource, cluster-scoped target and direct mutation cannot access an unauthorized endpoint. Check upstream request paths and verbs. |
| F7-C | Test 500 synthetic instances, denied CRD read, one failed discovery group, expired continuation, replaced UID and removal of a served version. Browser preserves accessible results, reports missing coverage and restores keyboard focus. No background enumeration after leaving the page. |

## F10 · Namespace provisioning profiles

**Dependencies and files.** Reuse [namespace lifecycle](../../namespaces.md), [quota review](../../limits.md), `internal/app/namespaces.go` and `internal/app/ops_limits_changes.go`. F6 supplies optional registry profile IDs. Add `internal/app/namespace_profiles.go`, `internal/app/namespace_setup.go` and `web/src/namespace-profiles.tsx`. Integrate with `web/src/namespaces.tsx`. Use `TestNamespaceProfiles` and `namespace-profiles`.

**Contract and access.** `GET /namespace-profiles` returns approved versioned presets. `POST /namespace-setups/review` and `…/apply` accept a namespace name or authorized existing ref, profile ID, version and reviewed overrides. `GET /namespace-setups/{requestId}` returns ordered receipts, drift and remaining steps. Separate cluster-level namespace get/create from namespaced ResourceQuota and LimitRange get/list/create/patch, StorageClass reads and optional F6 registry assignment authority. Preserve [managed namespace enrollment](../../managed-ingress.md) restrictions. No implicit administration, RoleBinding, credential creation, namespace adoption or deletion.

- [x] Define versioned operator-provided presets with CPU, memory, storage, load balancer count, per-class storage, container defaults and optional registry profile references. Validate storage class names, quantities and default-to-limit relationships. Extend the existing policy validator only for explicitly supported additional quota keys. Recognize zero as an intentional restriction. Distinguish console registry selection from cluster admission enforcement.
- [x] Add **Namespaces → Create with profile** and **Compare profile** for eligible existing namespaces. Show configured and enforced policy values, current use, overrides, conflicts and unavailable checks. Preserve unrelated fields. For externally managed namespaces provide a reviewed manifest export with separately verified registry instructions. Never claim export applied a policy.
- [x] Review a namespace creation independently when admission checks need an existing target. After creation bind the returned UID, refresh workload authorization and run policy dry runs in that namespace. Require a second review if scope or effects change. Apply quota before defaults, then verify separately authorized registry selection. Never run sample workloads or grant access as a side effect.
- [x] Persist or reconstruct verified step receipts. Resume only missing steps against the same namespace UID and profile revision. Display unmanaged conflicts and subsequent drift. For rollback offer prior reviewed policy values or separately confirmed removal of owned policies. Explain effects on future admissions and preserve the namespace, workloads and claims.

| ID | Acceptance and test evidence |
| --- | --- |
| F10-A | Use a development fixture with requests.cpu 2, requests.memory 4Gi, requests.storage 20Gi and services.loadbalancers 0. Verify effective quota status, admitted container defaults, rejection above quota and rejection of a LoadBalancer Service by server dry run. Confirm a quota-only profile works with F6 disabled. |
| F10-B | Simulate permission to create a namespace but no permission to create policies. Report incomplete setup and the required approval. Test a protected namespace, conflicting unmanaged quota, missing StorageClass, malformed quantity and changed profile revision. Verify zero implicit grants or adoption. |
| F10-C | Drop the response after quota creation and fail the LimitRange step. Resume to one quota and one LimitRange. Reject a recreated namespace and changed existing policy. Restore prior owned values without changing an unrelated quota, bound claim or workload UID. |
| F10-D | Browser and disposable K3s tests verify mobile comparison, keyboard confirmation, server defaults, drift after an external edit and export for Flux ownership. Exercise namespace creation, removal and cluster-scoped changes only in an appropriately isolated authorized environment. |

## Exit demonstration

- [x] Run the [shared gates](2026-12-26-cluster-desk-roadmap.md#acceptance-gates-for-every-feature) and complete an end-to-end exercise. Create a disposable namespace from a profile, deploy an F9 template through F3 within its quota, inspect the resulting F5 route and F2 health, then verify F7 remains usable during an unrelated provider outage. Record permission diffs, surviving data and cleanup. Recheck stock K3s with every optional provider off.
