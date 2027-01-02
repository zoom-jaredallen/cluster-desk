# Working on Cluster Desk

Build a lightweight K3s console for a home lab, including an 8 GB Raspberry Pi 5. Start with [HANDOFF.md](HANDOFF.md), check the current branch and working tree, then read the [product principles](PRODUCT.md) and the [handbook sections for the task](docs/development/README.md#standards-by-task). Follow the current request and preserve unrelated work. Treat historical plans as evidence for their revision.

- Challenge costly proposals. Explain the trade-off, recommend a course and continue through the authorized phases. For substantial work, save the plan, acceptance checks and recovery path in the repository. Keep progress updates short and flag blockers early.
- Apply the [engineering standards](docs/development/engineering-standards.md) and [architecture](docs/development/architecture.md) to the core and first-party integrations. Prioritize data safety, recovery and responsiveness. Compare CPU, memory, storage and request costs against the [performance budgets](docs/development/performance-budgets.md).
- Prefer upstream Go SDKs. Check the [client register](docs/development/clients.md) and existing request transport before adding a module. Record every new direct dependency and justify exceptions. Optional controllers must stay optional.
- For multi-feature work, agree on contracts, acceptance tests and file ownership first. When parallel work is requested, give each writer a separate worktree, explicit working directory and task brief. A role name alone provides no isolation. One integrator owns shared files.
- Keep authorization server-side. Check scope, live object identity, revision and management source before writes. Preserve unknown fields. Keep credentials, kubeconfigs, private keys and unredacted lab output out of commits and logs.
- Preserve the illustrated Marketplace Discover home. Follow the [design review process](DESIGN.md#design-review) for significant workflows and redesigns. Use Impeccable for three interactive alternatives, critique them and obtain the owner's choice before implementation. Verify both themes in a real browser.
- Test the failure before fixing it. Update OpenAPI at the source and regenerate clients when the wire contract changes. Run focused checks, then the applicable checks in the [testing standard](docs/development/testing.md). State skipped checks explicitly.
- Keep live changes with one designated coordinator following the [release runbook](docs/development/release.md). A coding assignment alone grants no deployment, external publication or shared cluster access. Use isolated fixtures for authorized lab tests. Never assume a current kube context is the intended target.

The owner authorises pushing any project branch for native GitHub Actions and testing it on the dedicated Pi5 without asking again. This covers CI and lab testing only. Merging to main, publishing releases and promoting to Kubelab have separate scope.

For Pi5 and Kubelab, follow [standing lab permissions](docs/development/testing.md#project-lab-access) and [target precautions](docs/development/lab-environments.md). Use the [SSH aliases and identity checks](docs/development/lab-environments.md#ssh-from-the-development-mac) with the account and endpoint inventory at `~/.ssh/cluster-desk-lab.md` on the development Mac.

Update [HANDOFF.md](HANDOFF.md) when a milestone, rollout or recovery changes the starting point for the next session. Report changed paths, tested revision, evidence, limitations and integration dependencies. Separate measurements from estimates.
