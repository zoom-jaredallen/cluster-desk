# Phase 15 · Release pairing and resource identity

[Acceptance and recovery](rc101-review/roadmap.md#phase-15) · [RC101 evidence](rc101-review/evidence.md)

Start from main at `c73621d` with review `d9887fe`. The earlier RC101 release is the runtime control. The only intervening changes are tests and documentation.

- **Release coordinator** owns Cluster Desk checks, local Flux rehearsal, integration, evidence and handoff. Reproduce the race on a separate release. Stage the new source while the old pair serves. Require current generation, exact source, chart contents and verified image before switching. Compare Helm and ReplicaSet history, persistence, RBAC and authenticated reads across two reconciliations and rollback. Destroy only the disposable cluster.
- **GitOps maintainer** owns two local Kubelab commits from `7f4f5e53`. Stage a commit-specific source and HelmChart, then switch the release to the direct chart reference. Preserve the old source, values, permissions and recovery path. Publication and changes to shared deployments remain separate.
- **Kubernetes client maintainer** owns typed and viewer page identity, callers, compatibility fixtures and viewer authoring changes. Test both RC101 probes first. Keep existing read bounds and scope. Compare rejected pages, conflicting rows, cursor handling and allocations. Keep the name-filtered certificate request distinct.
- **Independent review** checks compatibility assumptions and the integrated change. Preserve the existing server authority, request transport, signed contracts and optional-controller behavior. Apply the [testing standard](testing.md) and record any outstanding qualification.

Stop on any mixed positive revision, stale identity, widened access or hidden partial result. Keep the working chart and image together and revert independently by area. Preserve rejection tests and leave unverified viewers disabled.
