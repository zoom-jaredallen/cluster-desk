# Cluster Desk release milestones

Build on the tested 0.5 baseline. Each milestone needs an operable browser workflow, bounded server behavior, namespace and role checks, versioned contracts, tests and documentation. Commit tested changes in order. A version target is not evidence for a stable release.

| Target | Implementation and acceptance |
| --- | --- |
| 0.5 VM administration | Preserve reviewed lifecycle, bulk actions, settings, console, deletion and history. Recheck the existing suites. Keep the RK3588 retry limitation visible. |
| 0.6 Storage and images | Extend Disks with reviewed expansion, copy and remote image sources. Preserve local streaming. Improve snapshot readiness, restore decisions and lifecycle cleanup. Test stale identities, unsupported classes, partial coverage and real disposable storage. |
| 0.7 Networking and access | Extend guest networking with scoped Service publishing and withdrawal, endpoint visibility and accessible controls. Exercise keyboard use, namespace limits and unrelated Service protection. |
| 0.8 Monitoring | Explain guest launch failures and trends using bounded cluster observations. Distinguish incomplete evidence, accepted actions and actual readiness. Cover the lab register failure, scheduling, storage and unavailable metrics. |
| 0.9 Advanced virtualization | Add VM pool management and migration visibility/control to existing hardware, placement and runtime workflows. Verify ownership, stale revisions and optional APIs. |
| 1.0 Operational readiness | Add deployment checks, observability, recovery and release gates. Run native CI, browser and disposable integration checks. Record limitations. Require reproducible evidence before declaring stable support. |

## Integration decisions

| Work | Shared surface | Resolution |
| --- | --- | --- |
| Storage, recovery | Disk versus VM drawers | Keep separate handlers. Combine generated contracts and rerun browser checks. |
| Networking, monitoring | VM details | Preserve existing network and diagnostics entry points. Test focus and failure states. |
| Pools, prior milestones | Navigation, routing and contract | Integrate sequentially. Regenerate clients after each merge. |
| Operations, all features | Chart, role policy, tests | No implicit cluster-wide grants. Check actual deployment capabilities independently of build success. |

Use the existing Portainer-inspired dark navigation, compact tables, labeled drawers and explicit review for consequential changes. Keep the cluster lightweight. Use only disposable lab objects for mutations and leave existing guests, nodes and controllers alone.
