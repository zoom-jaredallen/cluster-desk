# Phase 6 · Reviewed installation and observation

16 December 2026 · Base `c59c30a` · [Ledger](../app-marketplace.md#phase-ledger)

## Decision before enabling writes

Inspected [Homarr 8.46.0](https://github.com/homarr-labs/charts/releases/tag/homarr-8.46.0) at the verified candidate digest. With the database enabled and an existing encryption Secret, the render creates a PVC, a Service and a Deployment using the namespace default account. The workload template selects a named service account only when RBAC is enabled. That setting also adds Kubernetes integration permissions. The private profile requires a dedicated account with token automount disabled. Do not enable RBAC as a workaround. The chart also needs separately verified key attachment, claim creation and coordinated recovery. Hold the Homarr gate. Exercise shared controls on the restricted Jellyfin fixture without claiming pilot qualification.

## Acceptance tests

A fresh identical review authorizes one operation for five minutes. Reject changed or incomplete plans, forged confirmations, unavailable durable storage and unqualified controller inputs before dispatch. Bind replay to the original actor and intent. Test concurrent and lost responses, restart, UID replacement and delayed readiness. Keep the release disabled without proven controller parity. No UI changes.
