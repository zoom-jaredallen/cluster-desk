# Cluster Desk handoff

**Snapshot · 28 December 2026 AEDT.** Start with [AGENTS.md](AGENTS.md).
Check `git status --short --branch`, `git log -5 --oneline` and
`git worktree list` before resuming. These records describe the last
documented results. Verify live state before testing or deploying.

## Where work stands

| Scope | Last documented state |
| --- | --- |
| Development | Milestone 5 is implemented locally on `codex/milestone-5-application-intelligence` at `02ac92e` plus documentation. See [acceptance evidence](docs/evidence/application-intelligence.md) and the [operator guide](docs/application-intelligence.md). The last verified main was `fb97392` with Milestone 4. |
| Roadmap | [Milestones 1–4](docs/development/roadmap.md#completed-foundation) are integrated. Milestone 5 has nine local acceptance results. [Milestones 6–8](docs/development/roadmap.md#next-four-milestones) remain planned. |
| Published | [RC98](docs/validation.md#15-rc98-mixed-architecture-qualification) · `v1.5.0-rc.98` at `a009d18`. Verified GHCR index and artifacts. No separate GitHub Release. Later main commits are outside this tag. |
| Deployed | Pi5 runs the [private Milestone 4 ARM64 build](docs/validation.md#milestone-4-on-pi5) at Helm revision 42. Kubelab was unchanged. Last recorded there was RC98 revision 193 via Flux commit `dbea8ef`. [Native AMD64 evidence](docs/candidate-qualification.md#15-rc98-mixed-architecture-qualification) came from an isolated deployment. |

## Next work

1. Review the [Milestone 5 candidate](docs/evidence/application-intelligence.md) before integration. The selected [integrated design](docs/development/application-intelligence/README.md) opens Deployment Health with Network and Configuration alongside it. Keep active probes, ConfigMap retention and restart writes disabled unless explicitly configured. Preserve the database and request IDs before rollback. [Provider and Pi5 qualification](docs/development/roadmap.md#qualification-work-alongside-development) remain separate from local acceptance. There is no Milestone 5 release or rollout. The next development step is the Milestone 6 design review under [DESIGN.md](DESIGN.md#design-review).

   The owner chose revised A for the Deployment workspace, including Git proposals, CPU autoscaling and networking. See [Pi5 qualification](docs/candidate-qualification.md#milestone-3-on-pi5).
   The standalone Pi has no Flux controllers or Git integration. Keep drafts disabled unless a repository, credential and explicit workload root are approved. External GitHub and live Flux qualification still needs a disposable repository and a reviewer. The owner approved [Design D](docs/development/governance/impact.html) for Milestone 4. Before enabling the optional features, review the installation’s resource allowlist and profile source. Discovery defaults off. A persistent database is required for setup writes. Keep enablement and Kubernetes grants separate.
2. Before wider deployment, qualify a build containing the fixes from
   `9707cf7`. The five [regression tests](internal/app/security_regression_test.go)
   for clone sources, installer restore, Ingress evidence, pending VM tasks
   and Longhorn disk evidence passed locally on `fcdc6e0` during this handoff.
   The published RC98 image predates those fixes. Items 6–10 in the
   [RC98 review](docs/development/rc98-post-release-review.md) remain
   follow-up candidates.
3. Preserve Marketplace Discover and keep automatic app upgrades disabled.
   **Plex remains pending** for private claim and playback. Do not collect
   account credentials or claim qualification from a chart install.

## Operational cautions

- Milestone 1 used disposable fixtures and the Kubernetes Service proxy.
  [Coverage limits](docs/evidence/operational-intelligence.md#limits) include
  external ingress, public DNS and TLS trust. No release or persistent lab
  rollout was part of that exercise.
- The [Pi5 endurance run](docs/candidate-qualification.md#milestone-4-on-pi5) passed on revision 42 with 241 samples, 25 probe pairs and 20 browser cycles. The observer stopped. The AMD64 power trial ended and the
  original policy was restored. Confirm [observer compatibility](docs/development/testing.md#two-hour-endurance)
  before a new window.
- For RC98 recovery use the [recorded chart and image pairs](docs/validation.md#15-rc98-mixed-architecture-qualification).
  Kubelab revision 192 had a mixed pair. The previous known pair was 191.
  For Pi5, check [revision 41 and retained state](docs/validation.md#milestone-4-on-pi5) before any recovery.
- [Standing test access](docs/development/testing.md#project-lab-access)
  and [release authority](docs/development/release.md) are separate. This
  handoff carries no new publication, promotion or host policy authorization.

## Maintaining this file

Refresh the snapshot at integration, qualification, release, rollback or
pause. Record the date, branch, last tested code, exact test scope, deployed
revisions, pending decisions, active tests, cleanup owner and next action.
Link durable evidence and [decisions](docs/development/decisions.md). Replace
stale status. Keep credentials, private endpoints and raw logs out of Git.
