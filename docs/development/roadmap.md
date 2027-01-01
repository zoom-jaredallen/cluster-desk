# K3s management roadmap

## Engineering phases since RC101

The [RC101 review](rc101-review/README.md) ranks ten changes and records the [measurements](rc101-review/evidence.md) behind them. The [implementation plan](rc101-review/roadmap.md) includes dependencies, acceptance tests and recovery. [Phase 15](phase-15-verification.md) shipped in [RC102](../validation.md#rc102-on-kubelab). [Phase 16](phase-16-verification.md) passed local verification. [Phase 17](phase-17-verification.md) and [Phase 18](phase-18-verification.md) passed local verification. [Phases 19–39](phase-19-39-verification.md) extended this work across the [43 criteria](refactoring-to-nine.md). The [hosted candidate](phase-19-39-verification.md#hosted-verification) passed on AMD64 and ARM64 and meets 9/10 on every criterion. The integrated changes shipped in [RC103](../validation.md#rc103-on-kubelab). The effort estimates below are from the original plan.

| Phase | Outcome | Focused effort |
| --- | --- | ---: |
| [15](rc101-review/roadmap.md#phase-15) | Keep chart and image paired during Flux upgrades and validate resource identity before displaying rows | 6–9 days |
| [16](rc101-review/roadmap.md#phase-16) | Isolate application storage, DNS and Longhorn recovery decisions | 13–20 days |
| [17](rc101-review/roadmap.md#phase-17) | Make room in cold bundles, consolidate networking routes and separate VM placement from the form | 11–17 days |
| [18](rc101-review/roadmap.md#phase-18) | Measure and bound backup status costs and protect promotion recovery as the journal grows | 7–12 days |

## Completed engineering phases

The [RC99 engineering review](engineering-review/README.md) covers [refactoring Phases 11–14](engineering-review/roadmap.md) after the [Phase 9](phase-9-performance.md) and [Phase 10](phase-10-performance.md) performance work. Phases [11](phase-11-verification.md), [12](phase-12-verification.md) and [13](phase-13-verification.md) shipped in [RC100](../validation.md#rc100-on-pi5-and-kubelab). [Phase 14](phase-14-verification.md) shipped in [RC101](../validation.md#rc101-on-pi5-and-kubelab). The [scorecard](engineering-review/scorecard.md) separates measured results from future targets.

**28 December 2026 · Planning baseline [`fb97392`](https://github.com/zoom-jaredallen/cluster-desk/commit/fb973923ff03e8c58a79fad6ce33d18dfc400dc4).** Milestones 1–8 are integrated on main. Milestone 5 passed [Pi5 endurance](../candidate-qualification.md#milestone-5-on-pi5). See its [acceptance evidence](../evidence/application-intelligence.md) and [operator guide](../application-intelligence.md). Milestone 6 passed [Pi5 endurance](../candidate-qualification.md#milestone-6-on-pi5) on Helm revision 44. See its [operator guide](../resilience-and-infrastructure.md) and [qualification limits](../evidence/resilience-and-infrastructure.md#limits). Milestone 7 passed [Pi5 endurance](../candidate-qualification.md#milestone-7-on-pi5) on Helm revision 45 with [integrated design B](application-lifecycle/README.md). [External Git and Flux qualification](../evidence/application-lifecycle.md#limits) remains open. Milestone 8 passed [Pi5 endurance](../candidate-qualification.md#milestone-8-on-pi5) on Helm revision 46 with promotions disabled, using [A for Clusters and D for recovery](multi-cluster-management/README.md). Review the [qualification record](../evidence/multi-cluster-management.md) and [operator guide](../multi-cluster-management.md) before rollout. The plan assigns no release number or deployment date.

## Next four milestones

This historical plan covers the four product milestones integrated after Milestone 4. See the [engineering phases since RC101](#engineering-phases-since-rc101) for the subsequent refactoring work.

| Order and implementation plan | Features in build order | Exit demonstration |
| --- | --- | --- |
| [5 · Application intelligence](../superpowers/plans/2026-12-28-application-intelligence.md) | F11 health and change timeline · F18 configuration and Secret dependencies · F12 network diagnostics | Trace an outage to a changed configuration, verify the failing network hop, review a correction and prove recovery. |
| [6 · Resilience and infrastructure](../superpowers/plans/2026-12-28-resilience-and-infrastructure.md) | F13 application backup and recovery · F19 resource optimisation · F14 node maintenance and evacuation | Recover a test application with its data, evaluate headroom and evacuate a worker without losing service or storage. [Approved design](resilience-and-infrastructure/README.md) · [Acceptance evidence](../evidence/resilience-and-infrastructure.md). |
| [7 · Application lifecycle](../superpowers/plans/2026-12-28-application-lifecycle.md) | F15 container image updates · F17 application stacks and Compose import | Import a multi-service app, review its conversion, deploy it, update a component and recover from a failed rollout. [Operator guide](../application-lifecycle.md) · [Acceptance evidence](../evidence/application-lifecycle.md). |
| [8 · Multi-cluster management](../superpowers/plans/2026-12-28-multi-cluster-management.md) | F16 federated cluster overview · F20 application promotion | Find a problem across two installations and promote a verified release with destination-specific bindings and a tested reversal. [Isolated ARM64 rehearsal and remaining gates](../evidence/multi-cluster-management.md). |

**How to sequence the work.** Numbers F11–F20 preserve impact ranking. P0 is the core outcome and P1 completes the milestone. Both require acceptance evidence. Medium extends an existing workflow, large crosses several resource types or providers, and very large introduces a new lifecycle or trust boundary. These are relative estimates.

- **5** establishes workload identity and evidence links. F18 and F12 can proceed independently once F11 defines those types. A passive route trace stays available with active tests disabled.
- **6** uses F18 for configuration references and F11 for recovery evidence. F19 can start alongside F13. F14 previews use live placement constraints. Executing moves of protected stateful workloads needs verified recovery evidence. A recommendation never authorizes an eviction.
- **7** uses the existing registry, deployment and Git proposal workflows. F17 can start its importer against the frozen component contract while F15 implements update reviews. F13 supplies restore evidence for changes involving persistent data.
- **8** starts with read-only federation. Single-workload promotion can reuse existing image drafts. Stack promotion also requires F17. Neither mode can write across clusters until destination identity, independent authorization and receipt recovery pass.

## Completed foundation

The [original plan](../superpowers/plans/2026-12-26-cluster-desk-roadmap.md) records scope and ordering. These reports distinguish implemented behavior from live qualification.

| Milestone and evidence | Available to reuse |
| --- | --- |
| [1 · Operational intelligence](../evidence/operational-intelligence.md) | F1 placement estimates, F5 application traces, F2 incidents and optional Alertmanager integration |
| [2 · Application deployment](../evidence/application-deployment.md) | F6 registry metadata, F3 reviewed workload drafts and F9 reusable templates |
| [3 · GitOps and automation](../evidence/gitops-automation.md) | F4 Git proposals, F8 CPU autoscaling and the additional Deployment networking workflow |
| [4 · Platform administration](../evidence/platform-administration.md) | F7 scoped custom resource discovery and F10 namespace profiles with resumable setup |

### Qualification work alongside development

| Before claiming support | Required evidence |
| --- | --- |
| External diagnosis in F12 | An [independent client on an isolated network](../evidence/application-intelligence.md#isolated-k3s) verified DNS, HTTPS, Ingress, NodePort and an allocated K3s ServiceLB address. Repeat from the intended client network before claiming Internet or cloud-provider reachability. |
| Managed updates in F15, F17 and F20 | Use an authorized disposable repository, human review and live Flux. Record the PR, merged revision, reconciliation, actual image and reverse change. Existing file-remote tests cover only part of this chain. |
| Namespace setup in F17 and F20 | Repeat enabled and restricted F7/F10 checks on the intended installation, including persistent receipts. Preserve its settings after testing. [Pi5 endurance](../candidate-qualification.md#milestone-4-on-pi5) ran with optional administration restricted. |
| Wider promotion | Recheck the five regression fixes after RC98. Track [review items 6–10](rc98-post-release-review.md) separately, including paired chart/image delivery, extension identity, S3 and storage allocation costs and portable endurance checks. |

## Shared delivery rules

The four plans share this implementation and acceptance contract. Each case starts pending until its evidence is recorded. Record each as passed, failed, blocked or untested with the candidate SHA, environment, commands, observed result, redacted evidence, remaining gap and cleanup in `docs/evidence/` using the plan filename without its date. Mark fixture, native, isolated K3s and actual provider results separately.

### Ownership and execution

1. The integrator records the baseline and the [feature brief](feature-template.md) decisions. Agree on request fixtures, response examples, permission tests, review expiry, limits and file owners first. Each case table defines the required assertions. Use its case ID in the Go subtest and prefix browser titles with the milestone and case, for example `M5-F11-A`. Review [client pins](clients.md) and the [decision record](decision-template.md) before adding a module, new persistent state, privileged identity or background process.
2. The integrator owns `api/openapi.json`, `api/client/generated.go`, `web/src/api/generated.ts`, `internal/app/app.go`, managed authorization, shared migrations, Helm settings, `web/src/main.tsx`, navigation and `web/tests/browser.test.mjs`. Generate one contract at a time. Register focused browser cases with the shared harness. Hold new MCP operations until the equivalent scoped review and recovery contract has tests.
3. Feature owners take the named Go files and adjacent tests. UI owners take the named React features and browser fixtures. Assign separate worktrees, explicit paths and briefs to concurrent writers. QA owns isolated scenarios. One coordinator handles authorized live work. Review the integrated SHA independently before delivery.
4. Before production UI work, use [Impeccable and the design review](../../DESIGN.md#design-review) for three interactive alternatives, critique and owner selection. Reuse KubeVirt and Longhorn navigation, toolbar and review patterns. Preserve Marketplace Discover, Quickstart and existing return paths. Test focus restoration, keyboard, screen reader announcements, light/dark, 200% zoom and 320, 390, 1440, 2560 and 5120 CSS pixels. Capture loading, empty, restricted, stale, partial and retry states. Investigate console errors and failed requests.

### Shared API and failure contract

Paths in the plans are proposed relative to `/api/v1`. Each namespaced route starts at `/namespaces/{ns}`, abbreviated `N`. A resource reference binds installation ID, namespace UID, group/version/kind, name, UID and resourceVersion. Verify controller chains against live UIDs. Separate observed time, source and coverage. Restrict read pages to 100 items and 512 KiB of projected data by default. Bind opaque continuation to caller, query and snapshot. Restart after conflicts. Cancel obsolete work.

- Check module, effective identity and scope on every request. In managed mode require the application role and Kubernetes service account grants. Otherwise use caller credentials. Deny direct requests without authority. Default optional providers and new writes off. Keep partial evidence useful while blocking dependent actions.
- For a plan's `POST <path>/{review,apply}` pair, review returns an actor-bound ID, target references, redacted diff, owner, blockers, recovery instructions and expiry (target five minutes). Apply requires the request header `X-ClusterDesk-Request: 1`, fresh authorization, review ID, exact target confirmation and a unique request ID. Recheck relevant dependencies and admission immediately before a write. Return 403 on denial and 409 on changed identity, intent or revision. Preserve unknown fields. Route Git-managed changes through the owner. Never silently adopt a resource.
- Multi-step writes record intent before acting. Persist actor-scoped progress in existing durable state, keyed by operation and request ID. A retry returns the original receipt or reconciles observed steps. Conflicting reuse fails. If durable state is unavailable, keep previews and disable actions that need restart recovery. Proposed retention is 30 days for completed operation summaries, preserving pending work and recovery references. Bound per-step data, test full storage and pruning, and keep backup retention independent. Log outcomes without Secret bodies, access tokens, raw manifests or provider responses.

### Verification for every feature

Use the case tables as executable test specifications. Start each task by adding its named test and observing the expected failure on the base. Run the focused command again after implementation. Require every named case to execute and pass. Commit each reviewed slice with its tests and documentation. Run commands from the root using the [pinned tools](testing.md#local-checks), including the existing web lockfile. On the development Mac use the following sequence as applicable.

```sh
export MISE_NODE_VERSION=24
uv run --managed-python python api/generate.py
mise exec -- uv run --managed-python make web
mise exec -- uv run --managed-python make contracts
go test -race ./internal/app ./internal/kube
(cd web && mise exec -- npm test && mise exec -- npm run test:browser)
mise exec -- uv run --managed-python make verify-development FRAMEWORK_PYTHON=python
git diff --check
```

- Compare API and generated diffs against the base. Test old clients, denial, expiry, concurrent edits, replacement UIDs, cancellation, timeouts and a lost response. Test migration, restart, cleanup and recovery for persisted state. Render disabled and enabled charts, diff grants and run `make verify-release` for deployment tooling changes.
- Run local checks first. Use [lab rules](testing.md#project-lab-access) for isolated fixtures, dedicated namespaces, explicit context and endpoint checks. Verify native ARM64 and AMD64 placement separately on eligible workers. Use disposable clusters for destructive faults, drains and federation. Verify retained data and original resource identities after cleanup. Never infer live support from a mock.
- Compare one and five sessions over 500 objects against the same base. Count browser and upstream calls, median and p95 steps, CPU, working set, response bytes and persistent growth. Target zero inactive feature requests, at most four concurrent upstream reads per request, and investigate repeatable regressions above 10%. Follow [performance budgets](performance-budgets.md), including ten idle minutes below 5 mCPU mean and 64 MiB steady working set as targets. For Pi5 qualification require the comparable two-hour window below 192 MiB throughout and growth at most 16 MiB. Confirm observer compatibility first.
- On a failed gate, stop promotion, disable the affected operation, preserve receipts and follow the plan's recovery procedure. Verify the previous supported version can read retained state before reverting. Keep release, deployment and lab permission decisions separate under the [runbook](release.md).

## Earlier release history

[RC11 through RC16](../candidate-qualification.md) established the capabilities below. The original acceptance tables describe their delivery sequence.

## Target architecture

Keep a small Go service, React interface and stable REST contract with generated clients. Reuse Kubernetes identity, discovery, RBAC, ownership checks, audit and the optional MCP integration. Expose stock K3s features first. Detect optional APIs per cluster and caller. Separate installation, permission, configuration, readiness and verified reachability. Preserve useful pages on container-only clusters and clusters without Flux, storage extensions or metrics.

Use [official Go clients](clients.md) for compiled operations. Keep read-only resource viewers declarative and signed. Give richer extensions explicit contracts, permissions, lifecycle and resource budgets. Prefer on-demand paginated reads and bounded watches. Measure before adding resident controllers, mandatory databases or cluster-wide caches.

## Application networking · RC11

**Outcome.** Publish a container application or VM through a Service and optionally expose it over HTTPS. Diagnose a failed endpoint, certificate or route from the same workspace.

| Order | Work and ownership | Acceptance evidence |
| --- | --- | --- |
| A · Shared contract | Lead defines target identities, ownership states, route relationships, capability checks, redacted DTOs, audit and shared navigation. Agree on API fixtures and isolated test namespaces. | Generated clients and permission tests pass on the shared base. Missing optional CRDs leave Service management usable. |
| B1 · Workload Services | One feature agent extends the RC10 workflow for eligible Deployments and StatefulSets. Derive same-namespace selectors, reject collisions and unsupported expressions, preserve provider fields and follow replacement and scale-to-zero. | Two distinct backends answer fresh connections. Stale or foreign targets are rejected. Withdrawal preserves workloads. Retest kube-vip and stock ServiceLB separately. |
| B2 · Certificates | A second feature agent extends the current certificate inventory with issuer links, expiry and failure diagnostics. Evaluate the official client, then add reviewed issuance for eligible issuers. Treat cluster-wide issuers separately. | Test absent and denied CRDs, failed issuance, Ready, renewal and a recreated issuer. Verify a disposable certificate chain without exposing private keys. |
| B3 · Shared UI | UI agent owns common relationship navigation and status components. Feature agents own their screens. Lead integrates shared files and browser fixtures. | Impeccable review covers desktop and mobile, 500 resources, partial access and keyboard navigation. |
| C · HTTPS | After B1–B3, add standard Ingress, class selection, DNS host and path review, Service port selection and optional TLS referencing an eligible same-namespace Secret. Preserve existing GitOps ownership. | Exercise Traefik from a client, verify host routing, TLS chain and wrong-host failure, diagnose missing endpoints and test renewal. Avoid exposing Secret contents. |
| D · Qualification | QA validates the merged SHA. Independent reviewer checks direct API authorization, cross-namespace references and rollback. Release coordinator owns any authorized rollout. | Record native CI, lab data paths, resource deltas, rollback, cleanup and explicitly unqualified combinations. |

B1, B2 and B3 can run concurrently after A. Use the [brief](feature-template.md) to assign concrete files before launch. Shared API, generated outputs, main navigation, common browser harness, RBAC and dependency changes stay with the lead. Start with read-only diagnostics where provider compatibility is uncertain.

## Storage · RC12

[Storage administration](../storage.md) traces claims to their consumers and attachments. [CSI recovery](../storage-recovery.md) restores to fresh claims. [Longhorn diagnostics](../longhorn.md) adds optional replica and I/O inspection. See the [trial](storage.md) for scope and remaining provider limits.

## Cluster operations · RC13

[Cluster operations](../cluster-operations.md) covers scheduling evidence, node conditions, disruption impact, quotas, limits and reviewed workload recovery. Node scheduling is a separate opt-in. See [qualification](../validation.md) for the mixed-lab and isolated results.

## Delivery and observability · RC14

[Delivery and observability](../observability.md) connects Flux sources and Helm history with reviewed reconciliation, selected drift checks, central log search and bounded resource history. The [qualification record](../validation.md) distinguishes live observations from provider and coverage limits. Milestone 1 later added [incident and delivery checks](../monitoring.md#alerts).

## Advanced virtualization · RC15

[Pool placement, migration review, recovery evidence and console identity](advanced-virtualization.md) shipped with mixed-lab qualification. Keep RK3588 migration experimental. Repeat with a second AMD64 host, shared CSI storage on both architectures and more guest CPU combinations before broadening the support claim.

## Extensions and automation · RC16

[Signed resource viewers](extensions.md) add versioned projections, live access checks, GitOps export, review history and scoped MCP discovery. The curated Flux source pair exercised installation, upgrade, rollback and removal on both architectures. See [qualification](../validation.md) for the deployment and limits.

## Other candidates

Evaluate independent publisher key rotation, additional curated packages and controller lifecycle qualification against the [marketplace design](../marketplace.md). Keep controller deletion and retention decisions explicit. Revisit ordering after each milestone. Keep release evidence separate from proposals. Use a stock container-only lab, a mixed KubeVirt lab and a constrained ARM board as distinct qualification profiles.
