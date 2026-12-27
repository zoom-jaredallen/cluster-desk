# Milestone 3 implementation ledger

The owner chose the revised [Deployment detail workspace](workspaces/deployment.html)
with the native toolbar and added workload networking to F4 and F8.
Base `1b919a2` preserves the approved local studies. The wire models
started at `fe03b6f`. Use the [roadmap acceptance cases](../../superpowers/plans/2026-12-26-gitops-and-automation.md)
for F4 and F8. Keep simulated events exclusive to the studies.

- The Git owner implements proposal handlers, the provider adapter and fixtures.
  Only configured, unambiguous plain Deployment edits can produce drafts.
  GitHub keeps review and merge authority. Reread the reviewed field for recovery.
- The autoscaling owner implements the Kubernetes adapter and policy handlers.
  Require independent ownership, fresh observations and a reviewed dry run.
  Removal leaves replicas alone. Recreate from prior bounds after another review.
- The interface owner implements the approved Deployment workspace and its entry
  points. The integrator owns shared API and access checks, the Network tab,
  browser tests, charts, live qualification and integration.

## Network acceptance

N-A. From the selected Deployment show matching Services by type, internal
and external access, protocol and ports, endpoint evidence and associated
Ingress rules. Distinguish incomplete access, no matches and stale identity.
N-B. Start a ClusterIP, NodePort or LoadBalancer Service with the selected
backend locked. Support multiple TCP or UDP port mappings and separate
review, correction and confirmation. Preserve the existing label, selector,
dry-run, scope and ownership protections. A changed UID must stop creation.
N-C. From a matching TCP Service choose a host, class, path, port and TLS
in the existing Ingress editor. Expose current routes and governed withdrawal.
The existing Service should survive a failed route. Keep external or shared
routes read-only. A change to a source-owned target belongs at its source.

Use the same reviewed editors as Networking. A new read endpoint binds the
Deployment UID and matches Service selectors. Treat matches as routing evidence,
never proof of exclusive ownership. Bound work by inventory size and cap response
size. Open the Network tab only on demand. Qualify with local fixtures first.
Use only disposable lab resources on selected non-control-plane workers.
No public release, external Git write, shared Ingress or node exposure is needed.

