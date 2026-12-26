# Cluster Desk handoff

**Snapshot · 27 December 2026 AEDT.** Start with [AGENTS.md](AGENTS.md).
Check `git status --short --branch`, `git log -5 --oneline` and
`git worktree list` before resuming. These records describe the last
documented results. Verify live state before testing or deploying.

## Local Milestone 3 work

Resume on `codex/milestone-3-gitops-automation` in the separate
`cluster-desk-m3` worktree. The integrated starting point `60514bc`
includes main through `5a81c81`. See the
[development checkpoint](docs/superpowers/plans/2026-12-26-gitops-and-automation.md#development-checkpoint--27-december-2026-aedt)
for tested helpers and limits. The owner selected a running-versus-proposed comparison focused on one
image change, with no decorative icons. Review the
[revised mock](docs/development/gitops-automation/compare.html) and
[recovery checks](docs/development/gitops-automation/README.md) before production UI. Next, connect
read-only source and autoscaling evidence. No draft or policy writes are
enabled. All agent commits are integrated locally and their temporary
worktrees are removed. The following snapshot describes main.

## Where work stands

| Scope | Last documented state |
| --- | --- |
| Development | Milestone 2 merged into `main` at `019c070`. Pi5 uses `0e85a30`, which adds SSH documentation. See [qualification and limitations](docs/evidence/application-deployment.md). |
| Roadmap | [Milestone 1](docs/evidence/operational-intelligence.md) passed all nine acceptance cases for capacity, application traces and incident alerts. Full local verification ran on `9f48e18`. Affected suites and focused Chromium checks ran again on `f7ef736`. |
| Published | [RC98](docs/validation.md#15-rc98-mixed-architecture-qualification) · `v1.5.0-rc.98` at `a009d18`. Verified GHCR index and artifacts. No separate GitHub Release. Later main commits are outside this tag. |
| Deployed | Pi5 runs the [private Milestone 2 ARM64 build](docs/validation.md#milestone-2-on-pi5) at Helm revision 40. Kubelab was unchanged. Last recorded there was RC98 revision 193 via Flux commit `dbea8ef`. [Native AMD64 evidence](docs/candidate-qualification.md#15-rc98-mixed-architecture-qualification) came from an isolated deployment. |

## Next work

1. Follow the [four-milestone plan](docs/superpowers/plans/2026-12-26-cluster-desk-roadmap.md).
   The owner selected [revised B](docs/development/application-deployment/README.md)
   for [Milestone 2](docs/superpowers/plans/2026-12-26-application-deployment.md).
   Images, guided deployment with advanced YAML, and private templates
   passed full local verification on `0e85a30`. Preserve separate exposure
   reviews. Check the [Pi5 verification limits](docs/candidate-qualification.md#milestone-2-on-pi5) before broader use.
   [GitOps and automation](docs/superpowers/plans/2026-12-26-gitops-and-automation.md)
   has started locally. Review the design with the owner before implementing
   production UI. No Milestone 3 code is on main.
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
  For Pi5, check [revision 39 and retained state](docs/validation.md#milestone-2-on-pi5) before any recovery.
- [Standing test access](docs/development/testing.md#project-lab-access)
  and [release authority](docs/development/release.md) are separate. This
  handoff carries no new publication, promotion or host policy authorization.

## Maintaining this file

Refresh the snapshot at integration, qualification, release, rollback or
pause. Record the date, branch, last tested code, exact test scope, deployed
revisions, pending decisions, active tests, cleanup owner and next action.
Link durable evidence and [decisions](docs/development/decisions.md). Replace
stale status. Keep credentials, private endpoints and raw logs out of Git.
