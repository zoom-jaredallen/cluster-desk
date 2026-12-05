# Advanced virtualization · RC15

A lab operator needs to know whether a second guest can start, whether an existing guest can move, and which disks can be recovered before making changes. Keep the existing VM, pool, console and recovery entry points. Use the pinned KubeVirt 1.9.1 typed clients and Kubernetes client-go through the caller transport. Keep optional APIs independent. No new controller, resident inventory loop, dependency, public console port or implicit placement change.

## Shipped clients

The release uses KubeVirt client-go v1.9.1, Kubernetes client-go v0.34.3 and the
CSI external-snapshotter client v8.4.0. The [qualification record](../candidate-qualification.md)
covers measured results, limits and the separate test fixture follow-up.

## Shared contracts and ownership

Use the established drawer sections and tables. Show the selected guest and host, actionable exclusions, time of observation and what remains unknown. Keep actions usable with a keyboard at 390 and 1440 pixels. Cancel stale reads. Never expose secrets, inline guest data or raw upstream errors. Scope reads to the selected identity and bound lists, time and response sizes. Treat missing optional evidence as unknown. Recheck authoritative conditions at write time. Preserve existing API clients and MCP behaviour. No new MCP mutation surface.

Each feature owner starts with a failing test. Author additive OpenAPI paths and schemas in an isolated checkout and regenerate clients for local testing. The lead merges the independent schema deltas, owns shared routing, versioning, browser suite and permissions. Supply one self-contained Chromium test snippet per feature for integration.

1. Pool owner. Add GET /api/v1/namespaces/{ns}/pools/{name}/placement?uid= via s.poolPlacement. On-demand per-member readiness, actual distribution, launch failures and per-node scheduling headroom against the pool template. Include dedicated CPU Manager, architecture, placement, requests and observed constraints. Explain why scale can stall. Surface safe navigation to affected guests. Keep scheduling estimates advisory. Own pools and pool_placement files, pool UI and guide.
2. Migration owner. Extend existing runtime and migration contracts and UI with actionable destination checks, storage and hardware constraints, and observable transfer progress or failure and recovery steps. Revalidate before migration. Avoid claiming candidate eligibility guarantees success. Own runtime Go and TS/CSS files, migration tests and guide.
3. Recovery owner. Add GET /api/v1/namespaces/{ns}/vms/{name}/recovery/{snapshot}/disks via s.recoveryDisks, with X-ClusterDesk-VM-UID and snapshot UID query. Trace each captured volume through KubeVirt snapshot content to CSI readiness, omissions and restore evidence. Make the existing restore workflow explain partial coverage and prevent unsafe assumptions. Own recovery and snapshot review files, UI and guide.
4. Lead. Bind browser console attempts to selected guest and running instance, distinguish replacement from disconnect and offer deliberate recovery. Test both graphical and serial paths. Integrate and independently review. Qualify actual pool scaling, scheduling, migration limits, disk recovery and console connectivity on disposable guests. Verify resulting data and retained identities. Publish native builds and deploy the verified pair via Flux after local checks.

## Access and qualification

Keep all routes behind the VM feature and caller checks. Managed writes retain role and namespace gates. Reads use existing VM, instance, pool, launcher, node, claim, snapshot and migration permissions where available. Document any incremental read grants before enabling. Never grant broad write, host access or Secret reads for diagnostics. Require live UIDs, ownership and versions on changes. Test denied, absent, stale, cancelled, replacement and partial cases alongside successful reads. Leave unrelated workloads and controller settings unchanged unless explicitly authorised.

Run the development and API compatibility gates, Chromium and native workflows. Measure initial JS and idle resident use against RC14. Record machine, storage, actual guest evidence and unsupported paths separately. Restore temporary resources by recorded identity. Roll back by reverting the chart commit and image digest together, then withdrawing incremental permissions. A console downgrade cannot undo guest operations. Publish evidence in the qualification record.

## Repeating the guest checks

Use an isolated lab with KubeVirt, CDI, hardware acceleration and the snapshot and clone APIs. Use a fresh private directory for each trial. The harness creates real guests and storage. Supply a kubeconfig for fixture setup and cleanup. Run a loopback Cluster Desk candidate on the same cluster with writes enabled and the intended service account permissions. Never expose that local listener. Install websocket-client in a local Python environment.

The disk trial needs a disposable filesystem StorageClass with Delete reclamation, a matching snapshot driver, a working default snapshot class and space for two claims. Confirm the driver is installed on the guest hosts. The ARM fixture requests one dedicated CPU on a CPU Manager node. On tainted hosts add the applicable `--tolerate key=value` to setup. Both architectures use a pinned CirrOS container disk and explicitly request the guest architecture.

```sh
work=$(mktemp -d)
trial() {
  python3 -B scripts/e2e/virtualization.py --work "$work/storage" \
    --kubeconfig "$KUBECONFIG" --port "$PORT" "$@"
}
trial setup --arch arm64 --disk --storage-class longhorn
trial start && trial console && trial stop
trial start && trial console && trial stop
trial snapshot && trial coverage
trial restore && trial verify
trial start --name copy && trial console --name copy && trial stop --name copy
trial cleanup
```

The second boot must reject the previous console identity. Each probe reads an architecture and boot ID over serial and requests two independent graphical frames. This proves the console transport. For recovery, the stopped source is hashed before capture. The harness checks the CSI evidence, changes the source marker, rejects a stale snapshot reference, and restores to a new VM. A reader pod checks the entire restored disk image against the saved digest and checks that the changed source remains different. The ephemeral operating system is recreated from its image.

For migration use a separate work directory and omit `--disk`. Run `setup`, `start`, then `destinations`. Inspect the hosts and choose a compatible peer with spare capacity. Run `migrate --to HOST` to exercise rejection and submit one real transfer. Success requires a completed transfer to that host with unchanged instance and boot IDs. On failure inspect **Live operations** and confirm the guest's current host before retrying. Stop the guest and run cleanup. The [pool and service checks](../networks.md) use separate disposable pools. Compare the placement report to live member UIDs, readiness and host distribution.

Keep trial state until cleanup finishes. If a controller leaves objects behind, inspect ownership and finalizers. Remove only confirmed fixtures by UID. Check for retained PVs, CSI snapshot contents and provider backups. Avoid deleting namespaces by prefix or changing shared storage defaults.
