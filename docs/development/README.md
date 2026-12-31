# Develop Cluster Desk

Start a new session at the Cluster Desk repository root. Read [AGENTS.md](../../AGENTS.md), [HANDOFF.md](../../HANDOFF.md) and the [product principles](../../PRODUCT.md). Check the working tree and the latest evidence for your task. A published tag, the development branch and the running labs can represent three different revisions.

Keep small fixes small. Use a [feature brief](feature-template.md) for multi-module work and the [review template](../../.github/pull_request_template.md) for contributions. Report skipped checks and update the handoff when a milestone or rollout changes.

## Standards by task

| Task | Source |
| --- | --- |
| Plan the next milestone or check an earlier choice | [Milestones 5–8 and implementation plans](roadmap.md#next-four-milestones), [completed foundation](roadmap.md#completed-foundation) and [project decisions](decisions.md) |
| Prioritize refactoring and verify quality gains | [Current 43-criterion assessment](refactoring-to-nine.md), [Phases 19–39 verification](phase-19-39-verification.md), [RC101 review](rc101-review/README.md), [Phases 15–18](rc101-review/roadmap.md), [Phase 16 verification](phase-16-verification.md), [Phase 15 verification](phase-15-verification.md), [Phase 14 verification](phase-14-verification.md), [Phase 13 verification](phase-13-verification.md), [Phase 12 verification](phase-12-verification.md), [Phase 11 verification](phase-11-verification.md), [RC99 engineering review](engineering-review/README.md), [scorecard](engineering-review/scorecard.md) and [Phases 11–14](engineering-review/roadmap.md) |
| Implement or review the core and first-party integrations | [Engineering standards](engineering-standards.md) |
| Place a feature, select an upstream client or design a reviewed operation | [Architecture](architecture.md) and [Go clients](clients.md) |
| Prototype, select and verify an operator journey | [Design review and Impeccable workflow](../../DESIGN.md#design-review) |
| Plan an implementation or document an exception | [Feature brief](feature-template.md) and [decision template](decision-template.md) |
| Measure request, CPU, memory, storage and UI costs | [Performance budgets](performance-budgets.md) |
| Choose hardware or run an endurance comparison | [Lab environments](lab-environments.md) and [two-hour protocol](testing.md#two-hour-endurance) |
| Choose tests and record evidence | [Testing standard](testing.md) |
| Verify a tag, publish, deploy or recover | [Release runbook](release.md) |
| Plan administrator-initiated console upgrades | [Console updates](../console-updates.md) and [design](cluster-desk-updates.md) |

## Background and historical evidence

Read dated proposals and test records for context. Their rollout instructions, temporary permissions and hardware restrictions describe that particular exercise.

See the [App Marketplace design and delivery plan](app-marketplace.md) for application templates, UI reviews, the official catalog and phased qualification.

The [Milestones 1–4 plan](../superpowers/plans/2026-12-26-cluster-desk-roadmap.md) records the original ten features. The [evidence index](roadmap.md#completed-foundation) includes the additional Deployment networking work and qualification limits.

The [Apps prototypes](apps-redesign/README.md) compare the three launcher layouts reviewed for RC81. The [RC88 engineering review](rc88-engineering-review.md) records the earlier recovery and performance priorities.

The [RC92 review](rc92-post-release-review.md) and [RC93–95 plan and Pi5 results](rc93-95-foundation.md) cover data protection, observation reliability and resource use.

The [RC96 engineering review](rc96-quality.md) ranks twenty improvements and tracks Pi5 qualification. The [RC98 follow-up](rc98-post-release-review.md) lists the next ten priorities and includes reproducible tests.

See the [performance and reliability plan](performance-reliability.md) for RC76 budgets, regression checks and small-node qualification. The [follow-up plan and Pi5 measurements](performance-after-rc76.md) cover scoped refreshes, inventory allocations, Marketplace reads and pagination. See the [RC86 through RC88 plan](rc86-88-quality.md) for the next ten improvements.

## Project roles

[Codex custom agents](https://developers.openai.com/codex/subagents) live in [.codex/agents](../../.codex/agents). Open a fresh session rooted in this trusted repository to pick up project instructions. The parent session retains its selected model. Choose Astra High as coordinator or Astra Extra High for planning. Name the roles explicitly when requesting delegation. If the client only exposes generic agents, supply the matching profile's instructions, model and effort explicitly where supported, or execute the roles sequentially. Record substitutions.

| Role | Model | Reasoning | Output |
| --- | --- | --- | --- |
| desk_architect | `gpt-6.2-astra` | `xhigh` | Multi-phase brief, SDK decision, UI flows, tests and dependency order |
| desk_lead | `gpt-6.2-astra` | `high` | Shared contracts, assignments, integration and evidence |
| desk_feature | `gpt-6.2-sol` | `high` | One bounded feature with implementation and regression tests |
| desk_ui | `gpt-6.2-sol` | `high` | Impeccable design, accessible controls and browser checks |
| desk_qa | `gpt-6.2-sol` | `high` | Independent negative, compatibility and recovery tests |
| desk_reviewer | `gpt-6.2-astra` | `xhigh` | Independent read-only findings against a fixed commit |
| desk_release | `gpt-6.2-sol` | `medium` | Verify artifacts, coordinate authorized rollout and record recovery evidence |

These are task instructions. Agents inherit the parent environment and permissions. Worktrees isolate tracked edits only. They share Git refs, network access, local credentials, ports and possibly a cluster. Keep worker sessions free of unnecessary credentials. The parent can perform the lead role directly. Use two concurrent writers initially and add a third only for disjoint changes.

### Example request

> Use desk_architect to plan container Service backends and certificate lifecycle from the roadmap. Include Impeccable flows, upstream client choices, API contracts and tests. As lead, commit the shared contract first. Delegate each feature to a separate desk_feature agent in its own worktree. Assign shared UI to desk_ui. Integrate, have desk_qa exercise the combined change and desk_reviewer review the resulting commit independently. Report evidence and release readiness. Leave publication and deployment for a separate instruction.

## From brief to integrated change

1. **Plan.** Copy the feature template into a named proposal under docs/development. Record material decisions with the [decision template](decision-template.md). Check existing capabilities first. Define success, failure and recovery for every permission level.
2. **Freeze shared contracts.** The lead owns wire models, generated clients, shared navigation, dependency pins, migrations, RBAC, chart values and release files unless explicitly assigned. Land a tested base commit. Define who owns each test file. Avoid two agents editing the same browser test or OpenAPI file.
3. **Isolate writers.** Run the following from the common committed base. The helper creates sibling checkouts at HEAD and refuses collisions. Uncommitted changes stay in the original checkout. Supply each agent its absolute path, branch, base SHA, permitted files, exclusions, test command and handoff format. If its tools cannot target that path, run sequentially in the intended checkout.

```sh
git status --short --branch
git rev-parse HEAD
scripts/development/worktree.sh service-backends
scripts/development/worktree.sh certificate-lifecycle
git worktree list
```

4. **Implement.** Start with a failing regression. Keep side effects behind named operations. Share contract changes through the lead. Commit only assigned paths on the feature branch. Return the commit, tests, remaining gaps and cross-feature conflicts. Assign separate local ports and temporary directories.
5. **Integrate.** Review each branch against the agreed base. Merge reviewed commits into the integration checkout in dependency order. Regenerate clients once from the merged contract. Resolve semantic conflicts, then rerun combined tests. Give the reviewer a fixed base and head and reproduce findings. Recheck fixes. Merge to main under the requested delivery policy.
6. **Hand off.** Inspect the final diff and confirm each integrated branch's history, edits, untracked files and local evidence. Update [HANDOFF.md](../../HANDOFF.md) at milestone boundaries. Remove clean redundant worktrees with `git worktree remove PATH` after preserving their work. Use `git branch -d BRANCH` only for merged branches. Never force cleanup of someone else's edits.

## Verification and release

Run `make framework` for agent profiles, handbook consistency, module coverage, worktree isolation and release guard tests. It requires Git, Go, Bash, jq and Python 3.11 or newer. Run `make verify-development` for the integrated application. See the [testing standard](testing.md) for setup and evidence. Keep one coordinator responsible for the [release and recovery procedure](release.md).

### Release coordinator

Use the [candidate verifier](../../scripts/development/verify-candidate.sh) against the reviewed tag before promotion. Record the actual deployed revision and evidence. Framework-only updates need no application rollout.
