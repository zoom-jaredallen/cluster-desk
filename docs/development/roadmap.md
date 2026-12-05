# K3s management roadmap

Application networking, storage, cluster operations, delivery, observability, advanced virtualization, extensions and automation shipped in [RC11 through RC16](../candidate-qualification.md). Later milestones remain proposals. Sequence by independently testable operator journeys. Existing capabilities are the starting point. Assign versions after scoping and qualification. No optional component is installed by adopting this plan.

## Target architecture

Keep a small Go service, React interface and stable REST contract with generated clients. Reuse Kubernetes identity, discovery, RBAC, ownership checks, audit and the optional MCP integration. Expose stock K3s features first. Detect optional APIs per cluster and caller. Separate installation, permission, configuration, readiness and verified reachability. Preserve useful pages on container-only clusters and clusters without Flux, storage extensions or metrics.

Use [official Go clients](clients.md) for compiled operations. Keep read-only resource viewers declarative and signed. Give richer extensions explicit contracts, permissions, lifecycle and resource budgets. Prefer on-demand paginated reads and bounded watches. Measure before adding resident controllers, mandatory databases or cluster-wide caches.

## Application networking · RC11

**Outcome.** Publish a container application or VM through a Service and optionally expose it over HTTPS. Diagnose a failed endpoint, certificate or route from the same workspace.

| Order | Work and ownership | Acceptance evidence |
| --- | --- | --- |
| A · Shared contract | Lead defines target identities, ownership states, route relationships, capability checks, redacted DTOs, audit and shared navigation. Agree on API fixtures and isolated test namespaces. | Generated clients and permission tests pass on the shared base. Missing optional CRDs leave Service management usable. |
| B1 · Workload Services | One feature agent extends the RC10 workflow for eligible Deployments and StatefulSets. Derive same-namespace selectors, reject collisions and unsupported expressions, preserve provider fields and follow replacement and scale-to-zero. | Two distinct backends answer fresh connections. Stale or foreign targets are rejected. Withdrawal preserves workloads. Retest kube-vip and stock ServiceLB separately. |
| B2 · Certificates | A second feature agent extends the current certificate inventory with issuer links, expiry and failure diagnostics. Evaluate the official client, then add reviewed issuance for eligible issuers. Treat cluster-wide issuers separately. | Test absent and denied CRDs, failed issuance, Ready, renewal and a recreated issuer. Verify a disposable certificate chain without exposing private keys. |
| B3 · Shared UI | UI agent owns common relationship navigation and status components. Feature agents own their screens. Lead integrates shared files and browser fixtures. | Impeccable review covers desktop and mobile, 500 resources, partial access and keyboard navigation. |
| C · HTTPS | After B1–B3, add standard Ingress, class selection, DNS host and path review, Service port selection and optional TLS referencing an eligible same-namespace Secret. Preserve existing GitOps ownership. | Exercise Traefik from a client, verify host routing, TLS chain and wrong-host failure, diagnose missing endpoints and test renewal. Avoid exposing Secret contents. |
| D · Qualification | QA validates the merged SHA. Independent reviewer checks direct API authorization, cross-namespace references and rollback. Release coordinator owns any authorized rollout. | Record native CI, lab data paths, resource deltas, rollback, cleanup and explicitly unqualified combinations. |

B1, B2 and B3 can run concurrently after A. Use the [brief](feature-template.md) to assign concrete files before launch. Shared API, generated outputs, main navigation, common browser harness, RBAC and dependency changes stay with the lead. Start with read-only diagnostics where provider compatibility is uncertain.

## Storage · RC12

[Storage administration](../storage.md) traces claims to their consumers and attachments. [CSI recovery](../storage-recovery.md) restores to fresh claims. [Longhorn diagnostics](../longhorn.md) adds optional replica and I/O inspection. See the [trial](storage.md) for scope and remaining provider limits.

## Cluster operations · RC13

[Cluster operations](../cluster-operations.md) covers scheduling evidence, node conditions, disruption impact, quotas, limits and reviewed workload recovery. Node scheduling is a separate opt-in. See [qualification](../validation.md) for the mixed-lab and isolated results.

## Delivery and observability · RC14

[Delivery and observability](../observability.md) connects Flux sources and Helm history with reviewed reconciliation, selected drift checks, central log search and bounded resource history. The [qualification record](../validation.md) distinguishes live observations from provider and coverage limits. Alert routing remains future work.

## Advanced virtualization · RC15

[Pool placement, migration review, recovery evidence and console identity](advanced-virtualization.md) shipped with mixed-lab qualification. Keep RK3588 migration experimental. Repeat with a second AMD64 host, shared CSI storage on both architectures and more guest CPU combinations before broadening the support claim.

## Extensions and automation · RC16

[Signed resource viewers](extensions.md) add versioned projections, live access checks, GitOps export, review history and scoped MCP discovery. The curated Flux source pair exercised installation, upgrade, rollback and removal on both architectures. See [qualification](../validation.md) for the deployment and limits.

## Further work

Evaluate independent publisher key rotation, additional curated packages and controller lifecycle qualification against the [marketplace design](../marketplace.md). Keep controller deletion and retention decisions explicit. Revisit ordering after each milestone. Keep release evidence separate from proposals. Use a stock container-only lab, a mixed KubeVirt lab and a constrained ARM board as distinct qualification profiles.
