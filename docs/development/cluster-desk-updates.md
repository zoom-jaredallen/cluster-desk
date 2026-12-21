# Update Cluster Desk from Settings

**Status** RC80 opt-in direct Helm pilot tested on [native ARM64 and AMD64](rc80/qualification.md) with private signing. External ingress and interrupted writes were verified on both architectures. [Both architectures passed endurance](rc80/qualification.md#amd64-energy-preference-trial). AMD64 used a temporary host energy preference and an instrumented disconnect test. Production distribution remains separate. See [operator instructions](../console-updates.md), the [three interactive designs](rc80/index.html) and [review findings](rc80/critique.md). The release maintainer owns promotion. The installation administrator decides when to upgrade. Estimates below assume one engineer and the existing release pipeline.

## Outcome

An administrator sees **Cluster Desk 1.5.1 available**, opens a short review and selects **Upgrade to 1.5.1**. Cluster Desk verifies the release, protects its data, performs the upgrade and reports the running version. The version is illustrative. No terminal, credentials pasted into a form, chart editing or manual restart should be needed on a supported installation.

Start with installations managed directly by Helm on K3s. Ship discovery to other installations with an action appropriate to their deployment method. Keep the Marketplace home screen unchanged. This feature has no authority to upgrade Marketplace apps, controllers, K3s or the operating system. All installations require an explicit administrator decision for each version.

## What to borrow

| Product | Observed behaviour | Cluster Desk decision |
| --- | --- | --- |
| Portainer | Community Edition shows a dismissible notice with release notes. Business Edition documents a confirmation for in-app LTS upgrades. Kubernetes instructions follow the installation method. [CE source](https://github.com/portainer/portainer/blob/211706e9e2a74735893e20c6ceb92b7b14b221cd/app/react/sidebar/Footer/UpdateNotifications.tsx) · [In-app upgrade](https://docs.portainer.io/start/upgrade) · [Kubernetes guide](https://docs.portainer.io/start/upgrade/kubernetes) | Keep the prompt small, dismissible per version and honest about who can apply the update. |
| Home Assistant | Supported installation types expose updates in Settings. Supervisor can take a backup, check Core startup, revert a failed start and report the problem. [Updating](https://www.home-assistant.io/common-tasks/general/updating) · [Supervisor architecture](https://contributors.home-assistant.io/os/supervisor/architecture/) | Give recovery to a component that survives the console restarting. |
| TrueNAS | Update profiles select a release train. Major versions can require intermediate upgrades. The interactive flow offers a configuration backup. [TrueNAS update guide](https://www.truenas.com/docs/scale/25.10/scaletutorials/systemsettings/updatescale/) | Show the next supported release and explain any intermediate step. Keep prereleases opt-in. |

## Administrator experience

1. **Discover.** Show a quiet badge beside Settings for eligible instance administrators. Offer **Review update** and **Remind me later**. Dismissal is personal and version-specific. Keep the update visible in **Settings → Cluster Desk updates** beside [Backup & restore](../../web/src/desk-settings.tsx). No modal on sign-in.
2. **Review.** Show current and target versions, release channel, what changed, full release notes, deployment owner, backup status and any blocking issue with a remedy. Expand technical details for chart versions and digests. Warn that the console will briefly disconnect, active terminal sessions will end and sign-in may be required. Leave the current page usable until confirmation.
3. **Upgrade.** One explicit confirmation starts the entire operation. Show **Backing up → Updating → Verifying → Complete**. Disable duplicate submissions. Allow cancellation before work begins. After acceptance, closing the browser has no effect on execution.
4. **Reconnect.** Retain the opaque operation ID across reloads. During expected downtime show **Waiting for Cluster Desk to reconnect** with elapsed time and bounded retries. On return reload the new UI, sign in if necessary and retrieve the result. Show **Running 1.5.1**, **Restored 1.5.0** or **Recovery required** with the last completed step. Never interpret a lost connection as success or resubmit the request.
5. **Recover.** Before starting, make the out-of-band recovery steps available, including the namespace, Helm release, previous revision and a read-only way to inspect updater status. A new tab cannot load a console that is down. After the timeout, the existing tab must retain those instructions.

The [current chart](../../deploy/chart/templates/deployment.yaml) uses one replica and Recreate with persistent storage. [Sessions are process-local](../helm.md). Measure downtime on each architecture before quoting an estimate. Running workloads should continue independently.

## Decide who owns the installation

Bind the feature to the console's own cluster, namespace UID and release identity at installation. Never use the browser's selected workload cluster or namespace. Require explicit enrollment and corroborate it against live ownership, release history, chart and running image. A Helm label alone cannot distinguish a direct release from Flux.

| Installation | Action on the review screen | Execution |
| --- | --- | --- |
| Direct Helm, enrolled and compatible | **Upgrade to …** | Separate updater performs a pinned Helm upgrade of the existing release. |
| Direct Helm without updater | **View setup** | Show one-time Helm setup instructions and exact permission changes. Recheck after setup. |
| Flux HelmRelease, including the Kubelab deployment pattern | **View GitOps change** | Initially show the exact chart source commit and image digest changes. Later offer **Create upgrade PR** with configured repository access. Track merge, Flux reconciliation and running version separately. |
| K3s HelmChart controller, Argo CD or another reconciler | **View upgrade instructions** | Direct the owner to the controlling manifest or repository. Leave live resources alone. |
| Plain YAML, local binary, unknown ownership or private build | **View instructions** | Explain the detected version and any mismatch. Require explicit alignment with a verified release before enrollment. |
| Offline | **View offline guide** | Disable network checks by configuration. Continue to support verified [offline packages](release.md). |

Flux can correct manual changes through [drift detection](https://fluxcd.io/flux/components/helm/helmreleases/#drift-detection). Follow the [existing GitOps procedure](release.md#3-deploy-through-flux). Never suspend reconciliation or silently push to a branch. A Pi5-style private image override on an older chart must never trigger an apparent upgrade to an older binary.

## Release discovery and eligibility

The [tag workflow](../../.github/workflows/verify.yml) and [release verifier](../../scripts/verify_release.py) already cover multi-architecture images and provenance. Workflow artifacts can expire and GitHub Releases are optional. Add a small signed channel index and durable, digest-addressed chart and image artifacts to GHCR. Promote only after verification and qualification. Keep the trust policy separate from the Marketplace catalog.

- Default to **Stable**. Offer **Preview** to explicitly enrolled RC testers. Compare semantic versions numerically, including rc.9 before rc.10. An empty channel means no published releases. Never select a floating tag, an unpromoted build or a downgrade.
- Sign the channel, increasing revision, expiry, withdrawal status, version, source commit, chart digest, image index and platform digests, supported upgrade paths, Kubernetes and updater requirements, database compatibility, rollback eligibility and release notes link. Pin an independent trust root. Reject stale, replayed, revoked or invalid metadata. Reverify at execution.
- Check server-side after startup with jitter, then daily. Share a conditional request and cache across sessions. Provide **Check now** with a five-minute cooldown. Bound request time, response size, retries and redirects. Send no inventory, installation ID or credentials to the publisher. Expose last successful check, stale information and retry separately from **Up to date**. Network filtering can otherwise hide updates. [Portainer troubleshooting](https://docs.portainer.io/faqs/troubleshooting/ui-and-features/why-can-i-not-see-an-option-to-update-the-portainer-version-within-the-ui)
- Proposed budgets are one routine metadata check per day, 128 KiB maximum index, cached status under 4 KiB and p95 below 100 ms on Pi5. No external call on the sign-in or navigation path. With updates disabled, require zero background checks and no updater pod.

## Execution and recovery

**Bootstrap once.** Install the optional updater independently of the release it upgrades. Prototype a small, idle reconciler using the Helm SDK in a separate deployment with its own identity. Compare idle cost with a preconfigured scheduled worker before rollout. Record the [client decision](decision-template.md) in the [client register](clients.md) and keep Helm dependencies out of the console binary. Target less than 1 millicore idle and 32 MiB incremental working set on Pi5. Measure peak memory separately.

**Before stopping the console**, the updater independently checks the signed target and the actual Helm revision. Lock one installation, verify the previous artifacts are recoverable, check capacity and reject pending operations. Render the verified chart with the installation's saved overrides and reviewed migrations. Preserve unknown settings, existing claim, ingress, TLS, secret references and user configuration. Block unexpected live drift, new hooks, extra permissions, resource ownership changes, immutable changes or incompatible schema transitions. Compare the rendered change with the approved plan again immediately before the write.

After the updater accepts the preflight, the running console blocks conflicting writes, drains active work and takes a fresh encrypted [application backup](../../internal/app/desk_backups.go). It validates the archive and acknowledges the same operation and revision before the updater can start Helm. Keep the recovery key in the console. A missing acknowledgement times out before mutation and releases the maintenance lock. Check recovery key availability and retain the previous Helm revision separately. If backup is unavailable, provide setup in Settings before proceeding. The backup covers [application state](../application-storage.md), excluding Kubernetes workloads, Helm history and external secrets. Warn explicitly about loss of temporary state on ephemeral installs and exclude these from the first automated pilot.

**During rollout**, persist the operation outside the retiring pod and application database. Apply the pinned chart and image together through Helm. Watch rollout, readiness, actual running platform digest, reported build, database access and retained claim identity. Check protected ingress and confirm authenticated access after reconnect. Record operator verification separately so an absent browser cannot cause a rollback.

**On failure**, stop before mutation if a prerequisite fails. After mutation, attempt one bounded rollback to the previous revision only when backward compatibility is proven. Verify it using the same checks. A stuck Helm operation, unsafe data migration or failed rollback must produce durable recovery instructions and a redacted event trail. Never automatically restore the database, delete a PVC or loop retries. Resume observation after a worker restart before deciding whether any action remains.

## Authority and API

| Principal | Allowed scope |
| --- | --- |
| Regular user, namespace administrator, viewer | No instance update prompts or access to update endpoints. Enforce denial on the server. |
| Writable instance administrator | Use [deskAdmin](../../internal/app/desk.go) plus explicit installation permission, authenticated session and existing request protections. Recheck authorization on apply. |
| Console service account | Get and conditionally update one precreated request object. Read a separate named status object. Add no general workload creation or Helm Secret access for this feature. |
| Updater service account | Read the named intent, update status and lock, read rollout state and manage only the reviewed Helm resource set and history in a dedicated namespace. No cluster-admin grant. |

Helm history can expose namespace Secrets. Workload changes can confer the workload's privileges. [Kubernetes RBAC guidance](https://kubernetes.io/docs/concepts/security/rbac-good-practices/#workload-creation) Treat this as a release blocker. Test admission restrictions and isolate unrelated secrets. The [quickstart chart](../../deploy/chart/templates/quickstart.yaml) includes a cluster-wide binding. Prove that privileged resources can remain separately managed and unchanged before enabling that profile. If the proof fails, keep guided instructions. Never grant broad permissions to make the pilot pass.

Propose the following authenticated routes under `/api/v1/desk/updates`. Define them in [OpenAPI](../../api/openapi.json) and regenerate clients when implementing. Exclude MCP and unattended execution initially.

| Request | Result |
| --- | --- |
| `GET /` and `POST /check` | Cached status or coalesced refresh, channel, installed version, next version, owner, last success and blockers. |
| `POST /review` | Accept a published target ID. Return a short-lived review ID bound to actor, installation UID, Helm revision, configuration hash and target digests. |
| `POST /apply` | Accept only review ID and idempotency key. Persist intent before returning 202 and operation ID. Return the same operation on retry, 409 on conflicting or stale review. |
| `GET /operations/{id}` | Return phase, timestamps, verified version and redacted recovery information. Reject cross-installation access. |

Audit requester, versions, digests, checks, decisions, timings, Helm revisions and outcome. Exclude tokens, raw values, backup bytes and credentials. Reject arbitrary URLs, image names, commands or YAML in every request.

## Delivery and acceptance

| Phase | Owner and effort | Evidence required before moving on |
| --- | --- | --- |
| 1. Release discovery and feasibility | Release and platform, 3–5 days | Publish to a fixture registry. Test signatures, withdrawals, outages, RC ordering and private builds. Prove least-privilege Helm upgrade and rollback on an isolated release before promising support for each profile. |
| 2. Admin notice and review | API and UI, 3–4 days | Review three Impeccable click-throughs with Keynote Critique before UI implementation. Verify both themes, keyboard and phone use, dismissals, denied direct requests, stale and offline states. Compare Marketplace Discover against its existing baseline. |
| 3. Confirmed direct upgrade | Platform and UI, 5–8 days | Exercise backup, change detection, double clicks, competing admins, browser closure, sign-in after restart and durable status. Demonstrate no changes to app releases or unrelated resources. |
| 4. Failure qualification | QA and release, 3–5 days | On isolated native ARM64 and AMD64 fixtures, inject failed pulls, bad readiness, lost worker, missing key and incompatible schema. Verify retained data, bounded recovery, resource budgets and the two-hour active browser endurance test. |
| 5. Optional Flux automation | GitOps, 4–7 additional days | Demonstrate a reviewed PR, merge conflict, declined PR, failed reconciliation and verified rollout. No direct Helm writes. |

**Estimated first delivery** is 14–22 engineering days for phases 1–4, excluding external review time and any chart ownership refactor uncovered in phase 1. The first independently useful milestone is notification with release notes and accurate upgrade instructions. Reserve **Upgrade** for profiles that pass the full execution and recovery tests.

## RC80 implementation record

Work began from the browser endurance branch at 0f3baf4, which contains the RC79 application. The updater and pilot are opt-in. No live policy, test observer, scheduled deployment, catalog, Marketplace Discover component or release workflow changed.

| Phase | Local evidence | Remaining release gate |
| --- | --- | --- |
| 1 | [Signed feed](../../internal/selfupdate/feed.go), [offline signing command](../../cmd/console-feed/main.go) and TLS fixture. Rejected tampering, stale revisions after restart, invalid channels and changed archives. | Set up the production distribution origin, key rotation and operator-controlled promotion. No production feed or key has been provisioned. |
| 2 | [Settings](../../web/src/console-updates.tsx) and the admin notice use existing UI controls. Browser checks covered reminder expiry by version, confirmation, refresh, draft review and the illustrated Marketplace in both themes. | Human usability and assistive technology review. |
| 3 | [Independent worker](../../integrations/updater/main.go) uses the Helm SDK. The request and status have separate named ConfigMaps. Tests used real chart bytes, local HTTPS, in-memory Helm history and a Kubernetes API double. Failed readiness led to one verified rollback. The console test verified an encrypted archive, retry identity, stale plans, competing administrators and a write barrier. | The [native trials](rc80/qualification.md#external-ingress-and-interruption) verified external LAN ingress, concurrent administrators, interrupted Helm writes and manual recovery on both architectures. Keep an out-of-band recovery path. Automated recovery after an uncertain write remains blocked. |
| 4 | The integrated development suite passed at `49d12a9` after fixing redundant archives on acknowledgement retries. Use `make verify-console-updates` for the worker, chart and feed checks and `make verify-development` for the integrated suite. | ARM64 and [AMD64](rc80/qualification.md#amd64-energy-preference-trial) each passed 241 samples and 20 live browser cycles. The original fast reconnect timeout remains a separate follow-up. Keep publication separate from qualification. |
| 5 | The optional Flux action verifies the configured plain manifests and base SHA, edits two pins and opens a draft on a new branch. GitHub requests and stale-head rejection were exercised with a fake transport. No direct Helm update is offered under Flux. | Validate repository permissions and branch protections on a disposable repository. Merge, closure and Flux readiness are checked by the operator. Automatic PR lifecycle tracking is deferred. |

### Scope decisions and known limits

- The pilot uses an operator-supplied HTTPS endpoint for the signed index and chart bytes, with digest-pinned container images. This supports a private mirror without embedding publisher credentials. Native GHCR index distribution remains open.
- The [worker chart](../../deploy/updater/templates/worker.yaml) uses a separate Recreate deployment. Helm history requires broad Secret access within its dedicated namespace. The worker has no cluster-admin binding. Namespace isolation alone does not prove the workload identity safe. Keep quickstart, shared namespaces and externally managed releases outside the direct pilot.
- The release guard permits only the digest, its projected environment value and the chart label to change. Non-identical resource sets, unsupported hooks, missing previous archives and incompatible schema changes block rollout. Changing chart functionality requires a manually reviewed update.
- The updater checks ownership markers, deployment and claim identity, Kubernetes compatibility, startup, digest and application acknowledgement. It does not prove every live object is drift-free, predict free capacity, exercise an external ingress or simulate signing in. A lost worker with uncertain state stops for recovery rather than repeating a write.
- The most recent operation is retained outside the application database. Recovery can require operator intervention. The worker never restores data automatically.

### Native qualification checklist

1. Establish the signed source and successor in a disposable namespace with a retained claim, recovery key and two dummy administrator accounts. Record the build SHA, release revision, namespace, Deployment, PVC and unrelated workload identities.
2. Capture idle CPU, memory, API request rate and cached status latency with discovery disabled, then enabled. Compare the worker against the stated budgets. Deny cross-namespace writes and attempts to alter other deployments, grants or approval objects. Prove the deployment admission policy constrains service account and image selection.
3. Through the UI, reject a stale plan and a missing key, confirm once, close the tab, reconnect and check backup readability, settings, readiness, authenticated ingress, build identity and unchanged application releases.
4. Repeat with failed readiness, failed image pull, withheld backup acknowledgement and worker interruption. Confirm one bounded rollback or explicit recovery. Never delete the retained volume. Check both ARM64 and AMD64 separately.
5. Run the [browser endurance gate](../../scripts/endurance/gate.py) for a new two-hour window only when isolated or separately scheduled. Record results under the [testing standard](testing.md) and [release runbook](release.md). Keep publication separate from validation.
