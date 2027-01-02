# Cluster Desk handoff

**Snapshot · 2 January 2027 AEDT.** Start with [AGENTS.md](AGENTS.md).
Check `git status --short --branch`, `git log -5 --oneline` and
`git worktree list` before resuming. These records describe the last
documented results. Verify live state before testing or deploying.

## Where work stands

| Scope | Last documented state |
| --- | --- |
| Phase 40C | [Paired Pi5 results](docs/development/phase-40c.md) at `bef83e6` saved 3.67 and 1.90 MiB at idle. Native CI passed. Hold for cold navigation, latency and an isolated test of forced reclamation. Pi5 is back on RC103 revision 70. |
| Phase 40B | [Six Pi5 endurance runs](docs/development/phase-40b-runtime.md) confirmed 0.70–0.72 MiB less live heap with the Phase 40 validators. Working-set effects varied across deployments. Review latency before promotion. Revision 63 restored RC103 before Phase 40C. |
| Phase 40 | [Idle memory trial](docs/development/phase-40-idle-memory.md) at `6b64a51` passed native CI and the two-hour stability checks. Hold the branch. Final idle rose from 16.371 to 19.623 MiB. Revision 57 restored RC103 before Phase 40B. |
| Phases 19–39 | [All 43 criteria](docs/development/refactoring-to-nine.md#phase-39-assessment) met 9/10 at Phase 39. The [tested branch](docs/development/phase-19-39-verification.md#hosted-verification) integrated at `c4f31a7` and shipped in RC103. |
| Phase 18 | [Backup status and promotion recovery](docs/development/phase-18-verification.md) passed local checks at `b34abc7`. Preserve the journal and keep promotion writes off. |
| Phase 17 | [Web delivery, networking and VM placement](docs/development/phase-17-verification.md) passed local checks on `ade6392`. Monitor the toolbar under zoom. |
| Phase 16 | [Application assessment, DNS operations and Longhorn recovery](docs/development/phase-16-verification.md) passed local verification at `af5bae6`. The labs run Phase 15. No client, schema or deployment changes. |
| Phase 15 | [Release pairing and resource identity](docs/development/phase-15-verification.md) integrated at `ceb8c4c`. The [loopback download option](docs/development/release.md#verify-before-switching) at `e8f7491` retains live identity and archive checks when the Service proxy fails. |
| Phase 14 | [Backup inventory and table performance](docs/development/phase-14-verification.md) reached main at `50cd3b7`. Keep complete listing validation and cancellation checks before changing ownership. Limit selector reuse to immutable inventory. All main workflows passed. |
| Phase 13 | [Server policy, recovery and delivery](docs/development/phase-13-verification.md) reached main at `e903a5f`. Verification and CodeQL passed. Preserve the [route matrix](internal/app/testdata/routes.tsv) and create a new claim decision at each apply or observation. |
| Phase 12 | [Implementation and evidence](docs/development/phase-12-verification.md) reached [GitHub main at `e8a302b`](https://github.com/zoom-jaredallen/cluster-desk/commit/e8a302b46f72f27e695f583939f3cb0dc518f6c6). Verify and package, CodeQL and signed workspace publication passed. New offline browser cases belong in [the discovery directory](web/tests/offline/README.md). Keep Operations policy in [console-routes.ts](web/src/console-routes.ts) and settings recovery in [settings-workflow.ts](web/src/settings-workflow.ts). Included in RC100. |
| Phase 11 | [Verification and code hygiene](docs/development/phase-11-verification.md) reached [GitHub main at `1cfad02`](https://github.com/zoom-jaredallen/cluster-desk/commit/1cfad02dde90d2e34208aecd41f7284e6eef37f2). Verification, CodeQL and signed workspace publication passed. Endurance checks now require a separately captured [preflight manifest](docs/development/testing.md#two-hour-endurance). Revision 47 remains the comparison baseline. |
| Phase 10 | [Polling and settings reads](docs/development/phase-10-performance.md) reached [GitHub main at `7c2c041`](https://github.com/zoom-jaredallen/cluster-desk/commit/7c2c04180421d85c6a36f9f6bc68c3d91842202d). All three workflows passed. Retain [Pi5 revision 47](docs/candidate-qualification.md#phase-9-on-pi5) as the baseline. Recheck workload and reconnect p95 and final idle memory in the next matched window. |
| Phase 9 | [Dashboard and inventory performance](docs/development/phase-9-performance.md) reached [GitHub main at `2a46936`](https://github.com/zoom-jaredallen/cluster-desk/commit/2a4693627d2bca47cb9140105ebc715c11f60624) on top of the QA fixes through `ceb1fac`. Verification, CodeQL and signed workspace publication passed. |
| Development | Milestone 8 reached [GitHub main at `554aa69`](https://github.com/zoom-jaredallen/cluster-desk/commit/554aa691fa23786f6d4a92484c8fa5053587a40b). Verification, CodeQL and signed workspace publication passed. Milestone 7 reached [GitHub main at `db459ae`](https://github.com/zoom-jaredallen/cluster-desk/commit/db459ae08699a3d0b4ce41f2cb29f21b1a11258e). Verification, CodeQL and workspace publication passed. Milestone 6 reached [GitHub main at `11b4e27`](https://github.com/zoom-jaredallen/cluster-desk/commit/11b4e2700457f3af6f9d9438e2178f90806d2ede). Verification, CodeQL and workspace publication passed. Read the [operator guide](docs/resilience-and-infrastructure.md) and [acceptance evidence](docs/evidence/resilience-and-infrastructure.md) before enabling writes. Milestone 5 reached [GitHub main at `979764e`](https://github.com/zoom-jaredallen/cluster-desk/commit/979764e9a9f5fea73de197a6c6a5107b71667d65). Both push workflows passed. See [feature evidence](docs/evidence/application-intelligence.md) and the [operator guide](docs/application-intelligence.md). |
| Roadmap | [Milestones 1–4](docs/development/roadmap.md#completed-foundation) and Milestones 5–7 are integrated. The owner approved [integrated Design A](docs/development/resilience-and-infrastructure/README.md) for Milestone 6. Its three write switches default off. The owner approved [B with A for batches and C for incidents](docs/development/application-lifecycle/README.md). See the [operator guide](docs/application-lifecycle.md) and [qualification record](docs/evidence/application-lifecycle.md). Neither write switch is enabled by default. Milestone 8 is integrated on main. The owner chose [A for Clusters and D for recovery](docs/development/multi-cluster-management/README.md). F16 adds optional read-only federation. F20 adds reviewed promotion and reversal at the destination. See the [operator guide](docs/multi-cluster-management.md) and [qualification limits](docs/evidence/multi-cluster-management.md#limits). |
| Published | [RC103](docs/validation.md#rc103-on-kubelab) · `v1.5.0-rc.103` at `cc02aac`. Verified both architectures and eight distribution files. No separate console GitHub Release. |
| Deployed | [Kubelab RC103](docs/candidate-qualification.md#rc103-on-kubelab) reached revision 201 through `1af8d737`. [Pi5 revision 55](docs/candidate-qualification.md#rc103-on-pi5) passed two hours on the same published index. [Revision 70](docs/development/phase-40c.md#verification-and-recovery) restored that build after Phase 40C. Promotion writes remain off. |

## Next work

Keep revision 47 as the Pi5 performance reference. Review [nonstandard viewer list kinds](docs/modules.md). Retain the RC102 source and follow the [paired rollback procedure](docs/validation.md#rc103-on-kubelab) if needed.

Use the [Phase 39 scorecard](docs/development/refactoring-to-nine.md) for subsequent reviews. Keep the [RC101 review](docs/development/rc101-review/README.md) as the historical baseline. Monitor volume attachment time across workers during future upgrades.

Review the Milestone 8 [trust model](docs/development/multi-cluster-management/trust.md) before connecting installations. Peer registration is opt-in. Keep promotions disabled until each destination has the intended write grants, registry access and persistent receipts. Reserve separate exercises for native mixed-architecture promotion, live GitHub and Flux, and stateful recovery. Compare the next Pi5 build with revision 47. Final idle memory and reconnect p95 improved. Recheck the Dashboard median, which rose from 47 to 53 ms.

Before wider promotion of Milestone 7, review [remaining qualification](docs/evidence/application-lifecycle.md#limits). Use a separately authorized disposable Git repository, human reviewer and Flux target to prove the proposal and reverse proposal paths. Preserve the database and receipt IDs. Inspect outstanding Kubernetes changes and Git proposals before disabling an operation or reverting the console. Both lifecycle write switches stayed off on Pi5. Recheck Discover p95 on the next comparable run. The latest median held at 20 ms while p95 moved from 28 to 31 ms.

1. Review the [Milestone 6 qualification limits](docs/evidence/resilience-and-infrastructure.md#limits) before release. Preserve the database, tested recovery points, worker UIDs and active cordon markers. Use the optional node admission policy only after enabling its exact identity match and testing rejection of unrelated changes. Leave evacuation disabled on the single-node Pi. Verify any remaining provider paths on disposable infrastructure. Preserve the [integrated Deployment workspace](docs/application-intelligence.md). Keep active probes, ConfigMap retention and restart writes disabled unless explicitly configured. Preserve the database and request IDs before rollback. Continue [provider qualification](docs/development/roadmap.md#qualification-work-alongside-development) separately. Recheck reconnect p95 and API reads on the next comparable Pi5 run. Final idle memory was within 0.020 MiB of Milestone 5.

   The owner chose revised A for the Deployment workspace, including Git proposals, CPU autoscaling and networking. See [Pi5 qualification](docs/candidate-qualification.md#milestone-3-on-pi5).
   The standalone Pi has no Flux controllers or Git integration. Keep drafts disabled unless a repository, credential and explicit workload root are approved. External GitHub and live Flux qualification still needs a disposable repository and a reviewer. The owner approved [Design D](docs/development/governance/impact.html) for Milestone 4. Before enabling the optional features, review the installation’s resource allowlist and profile source. Discovery defaults off. A persistent database is required for setup writes. Keep enablement and Kubernetes grants separate.
2. RC99 includes the fixes from `9707cf7` and passed the
   [regression tests](internal/app/security_regression_test.go). Items 6–10
   in the [RC98 review](docs/development/rc98-post-release-review.md)
   remain follow-up candidates.
3. Preserve Marketplace Discover and keep automatic app upgrades disabled.
   **Plex remains pending** for private claim and playback. Do not collect
   account credentials or claim qualification from a chart install.

## Operational cautions

- Milestone 1 used disposable fixtures and the Kubernetes Service proxy.
  [Coverage limits](docs/evidence/operational-intelligence.md#limits) include
  external ingress, public DNS and TLS trust. No release or persistent lab
  rollout was part of that exercise.
- The [RC101 private window](docs/candidate-qualification.md#rc101-on-pi5-and-kubelab)
  passed at Pi5 revision 52. Keep revision 47 as the reference. Recheck
  scoped workload and reconnect p95 plus idle memory at the same cadence.
- The previous verified Kubelab pair is revision 199. Revision 198 combined the previous chart with the new image.
- [Standing test access](docs/development/testing.md#project-lab-access)
  and [release authority](docs/development/release.md) are separate. This
  handoff carries no new publication, promotion or host policy authorization.

## Maintaining this file

Refresh the snapshot at integration, qualification, release, rollback or
pause. Record the date, branch, last tested code, exact test scope, deployed
revisions, pending decisions, active tests, cleanup owner and next action.
Link durable evidence and [decisions](docs/development/decisions.md). Replace
stale status. Keep credentials, private endpoints and raw logs out of Git.
