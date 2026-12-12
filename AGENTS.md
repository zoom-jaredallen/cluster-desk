# Working on Cluster Desk

Build a lightweight K3s administration console for mixed ARM64 and AMD64 labs. Start with [product scope](PRODUCT.md), [architecture](docs/development/architecture.md) and the [development handbook](docs/development/README.md). Follow the user's current task and preserve unrelated work.

- Prefer upstream Go SDKs. Check the [client register](docs/development/clients.md) and existing request transport before adding a module. Record every new direct dependency and justify exceptions. Optional controllers must stay optional.
- For multi-feature work, agree on contracts, acceptance tests and file ownership first. When parallel work is requested, give each writer a separate worktree, explicit working directory and task brief. A role name alone provides no isolation. One integrator owns shared files.
- Keep authorization server-side. Check scope, live object identity, revision and management source before writes. Preserve unknown fields. Keep credentials, kubeconfigs, private keys and unredacted lab output out of commits and logs.
- Follow [interface conventions](DESIGN.md). Use Impeccable when available for new workflows and visual reviews. Start from the operator's task and existing controls.
- Test the failure before fixing it. Update OpenAPI at the source and run `python3 api/generate.py` when the wire contract changes. Run focused checks, then the applicable checks in the [testing standard](docs/development/testing.md). State skipped checks explicitly.
- Keep live changes with one designated coordinator following the [release runbook](docs/development/release.md). A coding assignment alone grants no deployment, external publication or shared cluster access. Use isolated fixtures for authorized lab tests. Never assume a current kube context is the intended target.

Return changed paths, tested revision, evidence, limitations and integration dependencies. Separate observations from proposed work.

For standing Raspberry Pi 5 and Kubelab test permissions, follow [project lab access](docs/development/testing.md#project-lab-access).
