# Phase 5 · Deployment planning

16 December 2026 · Host base `d222e14` · Catalog `c93c4fb` · [Ledger](../app-marketplace.md#phase-ledger)

## Private adapter boundary

`POST /api/v1/namespaces/{ns}/management/app-installs/plan` evaluates a selected signed package for an existing authorized namespace. The handler uses the management permission gate and the caller's Kubernetes transport. The browser cannot grant an install, select a controller, provide cluster facts, submit a manifest or obtain a review token. Review and dispatch are separate work. No product UI changes.

The host requires an independent, administrator-controlled, read-only directory at `CLUSTERDESK_APPLICATION_POLICY_DIR`, separate from all mirrors and publisher inputs. Leave it unset in production. In a qualification environment the operator pre-renders a single exact private configuration outside the server. Review the bytes, lock, private Service, identity, namespace UID, sizing and permission diff first. A change of inputs requires another independently reviewed render. The SHA-256 stem is the hexadecimal part of `application.Digest([]any{cluster, namespace, packagePin, profile})`. Place the raw approved Helm output in `<stem>.yaml` and [the approval record](../../../internal/app/application_plan.go) in `<stem>.json`. The render digest covers exact bytes. The intent digest covers normalized private intent. Bind signer fingerprint, pinned artifact, cluster, namespace UID, deadline, reconciler and policy revision. Never put approval files in the public repository. See [synthetic fixture](../../../internal/app/application_fixture_test.go) for the format. No real approvals were created.

This adapter verifies a single non-elevated Deployment and private ClusterIP with filesystem claims. Without a bound approval, return blocked. Incomplete facts, denied reads, an unsupported workload or a missing binding adapter cannot issue a digest. Flux source parity, multi-workload placement, external routing, TLS, device and credential attachment and optional controllers need additional adapters. Keep the unsupported paths disabled. Use the [offline scenarios](../../../sdk/marketplace/application/testdata/cases.json) for the wider contract. Do not interpret a private estimate as observed connectivity.

## Checks

The first route test returned 404. The first placement test failed without the new adapter. Additional tests caught default audience normalization and wrapped Kubernetes 404 responses. Ran `make contracts` and `go test -race ./internal/app ./internal/catalog ./internal/kube ./cmd/clusterdesk -run 'Application|Discovery|Market'`. Rejected namespace, hidden values, cross-namespace claim, unknown package, changed UID, quota competition and unsupported access. No Secret contents or writes. Read-only access reviews use a nonpersistent SelfSubjectAccessReview. Placement uses Kubernetes requests including init containers, free per-node capacity, taints, hard node affinity and volume topology. Four 4 GiB nodes cannot satisfy one 8 GiB Pod.

## Standards

Review of `d222e14...d0e15ee` found missing feature gating, insufficient claim identity binding, claim contention and incomplete installer checks. Corrected the workload switch. The independent grant must include `claimUIDs` by input ID and `installerRole` set to `cluster-admin` for the stock K3s Job. Reject a replaced claim even if the caller submits its new UID. Reject active consumers including read-only mounts. The administrator must attest to the controller mode. The host checks the server version, role, binding and service account names, then warns about the installer’s cluster-wide rights. These checks cannot prove the job that a future controller will run.

## Spec

Review flagged identity and installer gaps, collisions and limits-only resource accounting. Checked version floors and prospective Deployment, Service, ServiceAccount and binding names. Include limits-only requests for placement and quotas. Enforce documented minimum requests and writable storage separately from advisory recommendations. Added mixed-architecture, conflicting Deployment, disabled feature, cancellation and simulated Flux regressions. `a88aa8e` passed the targeted race tests, `go vet ./internal/app ./internal/kube`, `make contracts` and `make framework`.

## Pi measurement and decision

On the reserved single ARM64 Pi with K3s v1.37.3+k3s1, ran [TestApplicationPlanLive](../../../internal/app/application_live_test.go) via a private socket, using the cached synthetic Jellyfin package and two real, isolated 1 GiB claims. Harness setup created the test namespace, claims and scheduling Pod. The initial binder had no local image, so the corrected harness waited for both claims to bind and removed the binder before planning. The test transport allowed GET and nonpersistent access reviews only. The expanded identity checks took 133.94 ms cold and 104.62 ms warm p95 across 100 plans, 19 calls per plan, 1,890 bytes cold response. All digests matched. Timing preceded the final sizing checks for profiles with declared minimums. The host Pod was unchanged and the temporary namespace removed.

Accept the private planning path for isolated Phase 6 work. No authorization to dispatch follows from a plan. The remaining reference cases are offline only. No real mixed cluster, Flux source, external provider or credential qualification. Withhold review of those paths. Unset the policy directory to withdraw all proposals without changing installed resources.
