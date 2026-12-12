# Marketplace platform · first integration

Design E (`prototype/marketplace` at `a1af1af`) was selected for a single
review that explains both application access and controller setup. A package
publisher must not be able to select the code or Helm chart that runs in a
cluster. Keep the signed viewer and the curated controller as separate trust
domains, including when the operator reviews both in the same workspace.

## Contract and ownership

One integrator owns the following changes, based on `95b3ca9`.

1. `cmd/deskapp` scaffolds a resource viewer, checks drafts and previews local
   JSON examples through the runtime field projection. Use the [v2 schema](../../api/module-v2.schema.json)
   and the existing `internal/modules` parser, signature verifier and projections.
   A required API is the exact group, version, plural and kind already signed
   by the developer. There is no duplicate, unsigned dependency manifest.
2. `internal/app` and `api/openapi.json`: add optional `dependencies` to
   `POST /api/v1/extensions/review`. Reuse the uncached, caller-scoped discovery
   and list authorization report. At most four entries, no new calls in the
   viewer review. Explicit controller preflight checks all six cert-manager
   CRDs, three standard deployments and both webhook configurations by name.
   Only an exact platform mapping can offer a controller plan. A missing API
   is not proof that a controller is absent. Never suggest installation for
   denied or incomplete discovery. Reject incompatible API shapes as before.
3. `web/src`: show each dependency alongside the signed change. Fetch
   `GET /api/v1/catalog/{package}/plan` only on demand. For Flux management,
   review the pinned HelmRelease and viewer files together through Git.
   For standalone cert-manager use the separately authorized Helm tool.
   Changing the proposed package or losing admin scope invalidates the review.
4. `internal/catalog/standalone`: an explicit administrator invocation can
   satisfy the Certificates dependency. Reuse a compatible existing installation
   without assuming ownership; never repair or delete someone else's release.
   A failed check is not permission to install. Keep the existing signed chart,
   marker, version, dry-run, health and recovery checks.

## Acceptance and boundaries

| Actor or scenario | Required evidence |
| --- | --- |
| Independent developer | Generate Flux Sources and a custom app without editing Cluster Desk; verify signatures and reject tampering and existing destinations. |
| Write-enabled local or managed all-namespace admin | Signed review returns exact dependencies with existing warnings. Removing the viewer retains controllers and data. |
| Other identities | No direct extension review. No new RBAC, credential access, installation endpoint or MCP write. |
| Denied, mixed or unknown discovery | No implied controller absence or automatic redeployment. Only explicit catalog plans produce deployment files. |
| Existing or partial Helm state | Verify readiness, stop on inconsistent evidence, and never adopt an unrelated release. |
| Phone and keyboard | Operate the dependency check inside the review, with no nested dialog. Show an actionable error and retry. |
| Small boards | Zero idle requests, timers or new services; test with isolated HTTP and Helm fixtures. |

The first increment supports signed offline files. Private OCI distribution,
multi-publisher trust, advanced management actions and a persistent in-console
installer require separate contracts. A review is not a deployment. Keep
the older v1/v2 install, rollback and GitOps retention paths available.

## Execution contract · cert-manager

One integrator owns `api`, `internal/app`, `internal/catalog`, the standalone
helper and Marketplace UI. The first executable recipe targets the compiled
Certificates app only. It is independently enabled by a private Unix socket
and a separately started administrator process. The controller installer is
not a runtime for publisher scripts. No Helm library, shell access, installer
identity or expanded RBAC is added to the management pod. The existing
administrator tool remains the owner of pinned Helm commands (Helm 3.19,
cert-manager v1.21.3); revisit the Helm SDK if additional recipes justify
a dedicated installer binary.

- `GET /api/v1/catalog/cert-manager/plan` provides a five-minute, one-use
  confirmation only for an authorized standalone plan. Bind actor, cluster,
  target namespace identity/revision, reviewed plan and pinned inputs. The
  legacy `standaloneAvailable: false` contract continues to describe direct
  Helm execution; the optional `installation` field is the separate worker
  capability. Removing the old constant breaks RC32 API clients.
- `POST /api/v1/catalog/cert-manager/installation` rechecks live ownership,
  feature, permissions and review identity. It accepts no executable input.
  One operation may be active. Record acceptance and terminal outcome.
- `GET /api/v1/catalog/cert-manager/installation` observes the actor's latest
  operation. The request stops with the browser; the bounded job continues.
  On restart reconcile interrupted Activity against the release marker and
  live APIs. Keep Helm history as independent recovery evidence.
- Only write-enabled loopback operators and all-namespace managed admins may
  use this opt-in capability. Deny callers, namespace operators, viewers and
  disabled apps. Flux ownership always uses the Git handoff. MCP gets no write.
- Accept only verified controller rollout, webhook and rediscovered APIs as
  success. Test stale review, replay, concurrent requests, socket failure,
  conflicting ownership, wrong cluster, terminal audit and browser recovery
  with isolated fixtures. No idle polling or installation on a real cluster.

### Worker boundary and recovery

The worker is an opt-in alternative to the proposed temporary Kubernetes
installer Job for the standalone profile. It avoids granting the console
permission to create Jobs with privileged service accounts. The existing
dry-run Job stays read-only. Each worker serves a single explicit kubeconfig
and context. Use one management process and one worker for a target; grants
and progress are process-local. Stop the worker after use on constrained nodes.
See [operator setup](../marketplace.md#install-from-marketplace).

The socket carries one newline-delimited request, at most 2 KiB. It includes
cluster and target namespace identities, namespace revision, version, chart
digest, values digest, operation reference and expiry. The operation reference
is a SHA-256 digest of the random request ID, actor, mode, cluster identity
and pinned recipe. It is correlation evidence, not an authorization token.
The only responses are fixed phase names.
Treat a lost response as an unknown result. Neither the socket nor the API
accepts executable inputs or returns command output. The server waits at most
18 minutes. A closed connection cannot undo changes already accepted by
Helm. The worker uses the retained release marker to distinguish interrupted
work from a fresh install. Review the owner and revision before recovery.

On startup the coordinator checks only the most recent cert-manager
installation event. An interrupted or start-only attempt wakes a read-only
observer. Named reads back off from two seconds to one minute, stopping
after 18 minutes from the event. A fresh lifecycle plan can resolve late
outcomes. Verify the cluster, release, pins, namespace UID, marker UID and
operation reference. Re-read the marker after discovery to reject revision
drift. Append the verified outcome with the original actor and request ID
under the same lock used for dispatch. Never rewrite the original audit event.

### Regression checks

| Contract | Isolated evidence |
| --- | --- |
| Role changed, another admin, stale plan, replay or concurrent request | `go test -race ./internal/app -run '^TestInstall'` |
| Worker protocol across Go and Python | `TestInstallerProtocol` uses an inherited Unix socket and substitutes the cluster calls. |
| Chart pin, approval expiry, namespace replacement, rollout and marker | `python3 -B -m unittest discover -s internal/catalog/standalone` |
| Phone confirmation, progress, stale operation ID, interrupted POST | `node --test --test-name-pattern='Marketplace' tests/browser.test.mjs` from `web` after the build |
| Real admission, rollout, runtime cost and recovery on ARM64 and AMD64 | See [candidate qualification](../candidate-qualification.md) for measured coverage and [lab permissions](testing.md#project-lab-access) for target selection. |

See the [developer experience proposal](marketplace-developer-experience.md) for the proposed three package types and acceptance tests.
