# Develop Cluster Desk

Use the [review template](../../.github/pull_request_template.md) for contributions. Start with the [roadmap](roadmap.md), [Go client policy](clients.md), [product](../../PRODUCT.md) and [interface standards](../../DESIGN.md). These workflows work with a single engineer or several agents. Keep small fixes small. Use a full [feature brief](feature-template.md) for multi-module work.

## Project roles

[Codex custom agents](https://developers.openai.com/codex/subagents) live in [.codex/agents](../../.codex/agents). Open a fresh session rooted in this trusted repository to pick up project instructions. The parent session retains its selected model. Choose Astra High as coordinator or Astra Extra High for planning. Name the roles explicitly when requesting delegation. If the client only exposes generic agents, supply the matching profile's instructions, model and effort explicitly where supported, or execute the roles sequentially. Record substitutions.

| Role | Default | Output |
| --- | --- | --- |
| desk_architect | Astra 6.2 Extra High | Multi-phase brief, SDK decision, UI flows, tests and dependency order |
| desk_lead | Astra 6.2 High | Shared contracts, assignments, integration and evidence |
| desk_feature | Sol 6.2 High | One bounded feature with implementation and regression tests |
| desk_ui | Sol 6.2 High | Impeccable design, accessible controls and browser checks |
| desk_qa | Sol 6.2 High | Independent negative, compatibility and recovery tests |
| desk_reviewer | Astra 6.2 Extra High | Independent read-only findings against a fixed commit |
| desk_release | Sol 6.2 Medium | Verify artifacts, coordinate authorized rollout and record recovery evidence |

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
5. **Integrate.** Review each branch against the agreed base. Merge reviewed commits into the integration checkout in dependency order. Regenerate clients once from the merged contract. Resolve semantic conflicts, then rerun combined tests. Give the reviewer a fixed base and head and reproduce findings. Recheck fixes. Merge to main under the requested delivery policy. Remove clean worktrees with `git worktree remove PATH` after preserving their work. Use `git branch -d BRANCH` only for merged branches. Never force cleanup of someone else's edits.

## Verification and release

| Gate | Commands or evidence |
| --- | --- |
| Framework | `make framework` checks role files, direct module coverage, handbook links and worktree isolation. Requires Git, Go and Python 3.11+ with tomllib. Set `FRAMEWORK_PYTHON` to select an interpreter. |
| Local change | Use Go matching go.mod, Node 24, npm, Helm 3 and Chromium. Run `make web` once in a new checkout before Go tests embed the UI. Run focused tests per change. For API edits run `python3 api/generate.py` then `make contracts`. |
| Combined revision | `make verify-development` builds the UI, runs Go and MCP race tests, vet, frontend unit and Chromium tests, Python fixture tests and chart, release and contract checks. Run `make install-oasdiff` once per checkout for the checksum-verified compatibility tool in ignored bin/tools, or provide oasdiff 1.41.0 on PATH. Set CHROME_BIN when needed. CI also compares against the previous published release. No live deployment. |
| UX | Check desktop and mobile, keyboard and focus return, realistic counts, unavailable APIs, denied actions, conflicts and recovery. Attach redacted screenshots and reproducible steps. |
| Security | Test the direct endpoint as viewer, operator and administrator across allowed and denied namespaces. Verify the exact service account verbs, object replacement, audit redaction and GitOps ownership. Inspect dependency and permission diffs. |
| Small hosts | Compare stripped binaries, compressed UI payload, idle and active RSS/CPU, request count and latency at the same scale. Investigate regressions against the [baseline](../performance.md). Record hardware, cache state and sample window. A board claim needs that board. |
| Native CI | Inspect [the actual workflow](../../.github/workflows/verify.yml) for the tested SHA. Require successful relevant contracts and ARM64 and AMD64 jobs. Distinguish skipped jobs, emulation, fixture results and real guest tests. |
| Lab | Only with scoped access, verify context and target, record prior pins and identities, use unique owned fixtures and a cleanup plan. Test stock K3s with optional APIs absent and the relevant installed provider. Verify data paths, negative cases, recovery and cleanup. Record anything untested. |

### Release coordinator

Maintain one writer for shared infrastructure. No worker publishes artifacts, edits shared RBAC or changes Flux independently. A framework or documentation change alone needs no application rollout.

1. Record exact app commit, prior chart and image, GitOps revision, recovery steps and any persistent effects. Verify reviewed versions, clean status and explicit release scope.
2. Follow [release verification](../../README.md#verification-and-release). For an authorized tag, require both native images, OCI index and attestations. Run `scripts/verify_release.py` as documented, compare workflow evidence and hosted checksums, then pin the verified chart commit and image digest together in the deployment repository.
3. Render with target values, inspect RBAC and changes, and reconcile through Flux. Verify applied source revision, Helm, running digest, health, protected ingress, logs, storage and effective permissions. Exercise the feature as the intended identity. A green pod alone proves little about routing or authorization.
4. Stop promotion on mismatched artifacts, unsafe permissions, data loss, failed readiness or a failing supported path. Revert the deployment change through Git, reconcile, and verify recovery. Address persistent resources separately. Withdrawing a Service, restoring data or changing ownership requires its own impact review.
5. Record results, limitations and rollback coordinates in [qualification](../candidate-qualification.md) and [release evidence](../validation.md). Redact credentials and customer data.
