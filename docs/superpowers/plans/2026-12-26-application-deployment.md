# Milestone 2 · Application deployment — Implementation Plan

> **For agentic workers** — Use `superpowers:subagent-driven-development` or `superpowers:executing-plans` to implement the plan task by task. Track progress with the checkboxes.

[Roadmap and shared requirements](2026-12-26-cluster-desk-roadmap.md) · Proposed against `9707cf7` · [Implementation and acceptance evidence](../../evidence/application-deployment.md)

**Goal** — Turn a container image into a healthy private application and repeat the deployment in another namespace without hand-written manifests.

**Architecture** — Resolve metadata through approved OCI endpoints, bind evidence to a typed deployment draft and run scoped operations in sequence. Templates persist only reusable choices. Existing workload, Marketplace and network ownership checks remain authoritative.

**Tech stack** — Go, OCI metadata, Kubernetes apps/v1 and core/v1, generated REST models, React and existing Service and Ingress reviews.

## F6 · Registry and image management

**Dependencies and files.** Keep [signed catalog trust](../../registry.md) separate from runtime images. Reuse [pull references](../../../internal/app/container_settings.go). Add `internal/app/image_registry.go`, `internal/app/image_platforms.go` and `web/src/image-registry.tsx`. Register approved profiles through opt-in chart settings. Use `TestImageRegistry` and `image-registry`.

**Contract and access.** `GET /namespaces/{ns}/image-registries` lists permitted profile IDs. `GET /namespaces/{ns}/image-registries/{id}/tags?repository=…` returns a bounded page. `POST /namespaces/{ns}/images/resolve` accepts profile, repository and tag or digest. Return immutable index digest, supported Linux platforms, evidence age, optional compatible node count, credential-reference status and warnings. Separate registry read credentials from namespace pull credentials. Require approved repository prefixes and namespace access. Get/list nodes for cache hints and authorized workloads for consumers. Do not grant general Secret reads to populate selectors.

- [x] Define admin-controlled host, repository prefixes, namespace assignments, CA and read-only credential references. Reuse the existing OCI client where compatible after the client decision. No arbitrary browser-supplied destinations, redirects or cross-origin credential forwarding. Permit token exchange only with approved authentication endpoints.
- [x] Add paginated browse for configured repositories and tags. Resolve both image indexes and single manifests with bounded platform metadata. Verify digest identity, cap metadata at 2 MiB per response, time out after five seconds and never download filesystem layers. Distinguish incompatible, denied, unavailable and unknown. Surface changed tags as reviewable digest differences.
- [x] Add an **Images** workspace and picker in F3. Show matching workloads, observed per-node cache hints, incomplete coverage and available newer candidates without claiming all tags have version order. Provide a digest selection and a namespace-local pull reference. Keep automatic upgrades disabled.
- [x] Re-resolve mutable input at review and before use. Require new confirmation on digest drift. Disable the profile to stop further requests. Running workloads and namespace credentials remain intact.

| ID | Acceptance and test evidence |
| --- | --- |
| F6-A | A disposable registry serves a dual-architecture index, an AMD64-only image and a single manifest. Assert expected Linux platform sets, digest pinning and no layer downloads. Verify one pull on each supported architecture. |
| F6-B | Fake transports cover denied repository, wrong namespace, unapproved redirect or token host, revoked credentials, oversized replies, timeout and canceled navigation. Check no credentials reach another endpoint, UI, logs or audit. |
| F6-C | In the browser select a tag and change its digest in the fixture between review and apply. Block stale use and preserve the draft for review. Test absent registry access and partial node cache results. Neither a cached image nor a missing cache entry is a definitive pull result. |

## F3 · Guided application deployment from an image

**Dependencies and files.** Consume F1 preview and F6 evidence. Reuse [workload creation](../../../internal/app/workloads.go), [Service publication](../../workload-services.md), [Ingress](../../ingresses.md) and [operation receipts](../../../internal/app/application_operations.go). Add `internal/app/image_deployment.go`, `internal/app/image_deployment_steps.go`, `web/src/image-deployment.tsx` and `web/src/image-deployment.ts`. Use `TestImageDeployment` and `image-deployment`.

**Contract and access.** Define `ImageDeploymentDraftV1` with name, namespace, image digest, explicit platform constraints, pull reference, replicas, CPU and memory requests and limits, environment references, claim mounts, probes, container ports and optional Service intent. `POST /namespaces/{ns}/image-deployments/review` and `…/apply` return a plan or receipt. `GET /namespaces/{ns}/image-deployments/{requestId}` rechecks live progress. Require get/list on relevant Deployments, ReplicaSets, Pods, claims, policy and network objects, create on Deployments and separately on Services when requested. Use existing reference permissions for ConfigMaps and Secrets. Keep exposure and certificate operations under their own reviews.

- [x] Implement a typed form with Image, Configuration, Storage, Resources, Networking and Review steps. Start with one regular container in a Deployment. Support existing PVCs, ConfigMap and Secret key references, private access by default, configurable readiness and liveness, placement and replica count. Keep privileged settings, host mounts, arbitrary JSON and silent service account token mounting out of the draft.
- [x] Validate names, resource quantities, limits, mount collisions, probe ports, claim compatibility and namespace scope server-side. Recheck image evidence, storage identity, selector collisions and quota. Where F6 is disabled allow an explicit digest with unverified architecture disclosed. Show F1 estimates. Block known mismatches. Use admission dry run for supported objects and identify dependent checks requiring an actual UID.
- [x] Store a receipt for the reviewed intent. Create the Deployment, observe its UID and controller readiness, then revalidate the Service against the new live owner and endpoints. Require fresh review if dependent effects changed. Offer existing NodePort, LoadBalancer and HTTPS workflows as distinct exposure decisions. Enable progress after navigation and a link to F5. Treat admission, readiness and reachability as distinct results.
- [x] Reconcile uncertain responses against a server-owned operation identity and live UID. Resume only missing verified steps. Never adopt a matching name alone. Provide reviewed withdrawal of an owned Service and separate workload deletion. Never remove a user claim or referenced configuration during compensation.

| ID | Acceptance and test evidence |
| --- | --- |
| F3-A | Browser creates a two-replica private HTTP Deployment with an existing configuration key and claim on a compatible storage class. No JSON input. Verify ready endpoints, a real HTTP response and a persisted marker on restart. Verify no external address is created. |
| F3-B | Unit and admission fixtures reject an invalid probe, excess quota, conflicting selector, replaced claim, foreign reference, changed digest or new external owner. Direct viewer submission causes zero writes. A denied publication leaves the Deployment intact. |
| F3-C | Drop the create response, reopen the receipt, interrupt Service creation and retry. Verify exactly one Deployment and one intended Service, no duplicate Pods beyond controller behavior and unchanged claim UID and data. If ownership cannot be proven, stop. |
| F3-D | On each architecture deploy a pinned compatible image with optional integrations off, then exercise separate publishing and withdrawal in isolation. Verify reachability and cleanup independently. Smoke-test existing Marketplace install and Workloads forms. |

## F9 · Reusable private application templates

**Dependencies and files.** Freeze F3's draft schema first. Follow the [VM template journey](../../templates.md) while isolating private drafts from [signed Marketplace packages](../../marketplace.md). Add `internal/app/private_templates.go`, `web/src/private-templates.tsx` and `web/src/private-templates.ts`. Use `TestPrivateTemplates` and `private-templates`.

**Contract and access.** `PrivateTemplateV1` contains schema version, owner, immutable revision, digest, description, safe defaults and typed parameter definitions. `GET /private-templates`, `GET /private-templates/{id}/versions/{revision}` and `POST /private-templates/review`, `…/apply` cover create, new revision, share and archive. Use the authenticated private workspace store when supported. Require an installation-managed identity and separate owner and explicit group-read grants for sharing. No Kubernetes grants are conveyed. Offer sanitized file export/import for installations without durable identity storage.

- [x] Create a positive allowlist from F3. Preserve image digest, resource defaults, mount destinations, probes and parameter definitions. Strip literal environment values, Secret and pull references, credentials, claim names, namespace, route values, UIDs, prior review tokens and operation IDs. Require new bindings. Strictly reject unknown keys, unbounded inputs and free-form expression evaluation.
- [x] Add **Save as private template**, version comparison, owner-controlled sharing, archive and **Use template**. Offer typed inputs for replicas, architecture, storage class preference and optional hostname. Apply server-defined bounds. Resolve storage against a compatible existing claim. Public access always requires a new explicit review.
- [x] Recheck read grants on list, detail and reuse. Send expanded drafts through F3 without authority inherited from authors. Keep old immutable versions reproducible. Document export, backup and backward-read behavior before enabling persistence. Archiving must leave running applications untouched.

| ID | Acceptance and test evidence |
| --- | --- |
| F9-A | Save in namespace A, instantiate in B with a new claim and credentials. Check explicit F3 review, safe defaults, new UIDs, private access and independent data. Verify the first revision still works after a second is published. |
| F9-B | Plant markers in credential references, routes, environment values and unknown fields. Inspect persisted bytes, exports, logs and UI. Reject malformed types, unauthorized direct reads, revoked sharing, concurrent edits and unsupported future schema versions. |
| F9-C | Browser tests with keyboard and phone layouts cover version selection, errors preserving safe inputs, archive and offline import. Disable persistence and verify both existing deployments survive. Reopen the previous schema after upgrade using a disposable backup. |

## Exit demonstration

- [x] Run the [shared gates](2026-12-26-cluster-desk-roadmap.md#acceptance-gates-for-every-feature) and deploy the same template into two isolated namespaces. Record time from image to first verified response, evidence for both architectures, publication failure recovery, claim preservation and absence of leaked bindings.
