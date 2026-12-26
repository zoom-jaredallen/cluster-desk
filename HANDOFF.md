# Cluster Desk handoff

**Snapshot · 27 December 2026 AEDT.** Start with [AGENTS.md](AGENTS.md).
Check `git status --short --branch`, `git log -5 --oneline` and
`git worktree list` before resuming. These records describe the last
documented results. Verify live state before testing or deploying.

## Where work stands

| Scope | Last documented state |
| --- | --- |
| Development | `main` at `fcdc6e0` before this handbook update. The latest application and fixture revision in that snapshot is `f7ef736`. |
| Roadmap | [Milestone 1](docs/evidence/operational-intelligence.md) passed all nine acceptance cases for capacity, application traces and incident alerts. Full local verification ran on `9f48e18`. Affected suites and focused Chromium checks ran again on `f7ef736`. |
| Published | [RC98](docs/validation.md#15-rc98-mixed-architecture-qualification) · `v1.5.0-rc.98` at `a009d18`. Verified GHCR index and artifacts. No separate GitHub Release. Later main commits are outside this tag. |
| Deployed | Last recorded RC98 rollout ran on ARM64 on both labs. Pi5 Helm revision 38. Kubelab revision 193 via Flux commit `dbea8ef`. [Native AMD64 evidence](docs/candidate-qualification.md#15-rc98-mixed-architecture-qualification) came from an isolated deployment. |

## Next work

1. Follow the [four-milestone plan](docs/superpowers/plans/2026-12-26-cluster-desk-roadmap.md).
   [Milestone 2](docs/superpowers/plans/2026-12-26-application-deployment.md)
   started on `codex/milestone-2-application-deployment` from `7b19632`.
   The [design review](docs/development/application-deployment/critique.md)
   includes three offline prototypes and a revised application form. Record
   the owner's selection before implementing the production interaction.
   The opt-in registry reader (F6) has local fixture coverage. Finish F6,
   then guided deployment (F3) and reusable templates (F9). No Milestone 2
   deployment or live qualification has taken place.
   GitOps and automation, then platform administration, remain planned.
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
- No active endurance window or temporary host change was recorded at this
  handoff. Check for newer activity. The AMD64 power trial ended and the
  original policy was restored. Confirm [observer compatibility](docs/development/testing.md#two-hour-endurance)
  before a new window.
- For RC98 recovery use the [recorded chart and image pairs](docs/validation.md#15-rc98-mixed-architecture-qualification).
  Kubelab revision 192 had a mixed pair. The previous known pair was 191.
  Verify Pi5's local revision 37 image still exists before relying on it.
- [Standing test access](docs/development/testing.md#project-lab-access)
  and [release authority](docs/development/release.md) are separate. This
  handoff carries no new publication, promotion or host policy authorization.

## Maintaining this file

Refresh the snapshot at integration, qualification, release, rollback or
pause. Record the date, branch, last tested code, exact test scope, deployed
revisions, pending decisions, active tests, cleanup owner and next action.
Link durable evidence and [decisions](docs/development/decisions.md). Replace
stale status. Keep credentials, private endpoints and raw logs out of Git.
