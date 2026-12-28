# Application stacks and image updates

Choose **Compute → Application stacks** and select one namespace. **Overview** opens a stack and its components. **Updates** also works for existing Deployments. Use **Service path** to follow dependencies and **History** to reopen operations. Marketplace installations and console upgrades keep their own workflows.

## Enablement and rollback

Both write switches default off. Set only the operations you need in the Helm values.

```yaml
operations:
  applicationStacks: true
  imageUpdates: true
```

The corresponding process settings are `CLUSTERDESK_APPLICATION_STACKS=true` and `CLUSTERDESK_IMAGE_UPDATES=true`. Keep the console database on persistent storage (`CLUSTERDESK_DATABASE`). Use a write-enabled session and, in managed mode, an administrator account. The switches add no Kubernetes grants. Keep namespace access restricted to the intended destinations.

- Inventory needs namespace and Deployment reads. Checking images needs an [approved registry profile](development/application-deployment/registry.md) for the repository. Registry metadata credentials and the workload's pull Secret serve different purposes.
- Review needs live reads of the affected workloads, ownership, placement and dependencies. Allow reads of Services, EndpointSlices, Pods, ReplicaSets, nodes, quotas, referenced objects and StorageClasses as required by the draft. Grant dry-run and real write verbs only for the intended actions. A standalone image change needs Deployment patch. Stack creation can create Deployments, internal Services and selected claims. Retirement needs delete on the owned Deployments and Services. It never needs claim deletion.
- A supported Flux-owned Deployment needs the existing [Git workload proposal configuration](evidence/gitops-automation.md), approved workload directory and separate draft authority. Use the source owner's tools when the owner or mapping cannot be verified. For workloads with persistent data, check [Recovery](resilience-and-infrastructure.md) before planning a migration.

To suspend changes, disable the corresponding switch and retain the database, claims and request IDs. Closing the browser cannot retract an accepted Kubernetes request or a Git proposal. Reopen the operation under the same identity and namespace and inspect live state before continuing. Preserve a database backup and check compatibility before reverting the binary.

## Import a private stack

1. Choose **Import Compose**, **New stack** or **Import YAML**. Start with a small file such as this one, using images from your own approved repositories.

   ```yaml
   name: notes
   services:
     api:
       image: registry.example.org/team/api:1.7.9
       expose: ["8080"]
     web:
       image: registry.example.org/team/web:1.7.9
       depends_on: [api]
       expose: ["8080"]
   ```

2. Read each conversion finding. Pin the images to immutable digests, choose eligible workers and review CPU, memory and replica counts. Bind each variable to an existing destination key. Choose a new claim with a confirmed StorageClass and size or verify the identity of an existing claim. A new volume starts empty. Migrating existing data requires a separate plan.
3. Switch between visual editing and formatted multi-document Kubernetes YAML. Correct invalid YAML before changing modes. The last valid draft is preserved. Review dependency order, temporary resource demand, quota, storage and the resources Kubernetes would admit. Confirm the exact destination shown in the review.
4. Check each step. When a dependency needs time, refresh the receipt and review resuming once it is ready. After a denial, correct the cause first. If a response is lost, reopen the existing request ID. A changed UID, different owner or missing claim needs investigation. Never recreate a claim to bypass a conflict.
5. Verify the internal Service and application response. Open the live Service path for diagnostics. Use a separate [network publishing review](workloads.md) for external access.

The importer accepts one Compose document up to 256 KiB with up to 20 services. It translates a limited subset of images, replica counts, ports, named volumes and dependencies. Kubernetes readiness gates replace Compose startup timing. Host port publication, build contexts, host mounts, privileged settings, custom restart semantics, includes and environment expansion do not transfer. Source values are discarded. Supply references in the destination. Never paste credentials into an import. Conversion runs without registry or Kubernetes calls. Opening the workspace can read the selected namespace.

**Download redacted template** exports a reusable draft. Import it in the new namespace and fill the empty bindings again. To retire a stack, review the recorded resources in reverse dependency order. Confirm removals as they finish. Keep retained claims and external credentials until the data owner has verified recovery and approved any separate cleanup.

## Check or restore images

1. Select the component or open **Updates** for the namespace. Choose an approved profile and version policy. Pinned checks track a reference, patch and minor checks use version ordering, and explicit selection accepts a tag or digest. Select prereleases deliberately. A digest without known tag provenance needs an explicit choice. Policy preferences are local to the browser. There is no automatic updater.
2. Check up to 20 images. Compare running and proposed digests, required Linux platforms, ownership, check time and any blockers. Provider denial, throttling or missing evidence leaves the check unresolved. A changed tag requires a new review.
3. Review up to ten changes, one container per Deployment. Specify a Service to verify when appropriate. Apply only the reviewed change. A standalone patch targets the named image. A Git proposal must be reviewed, merged, reconciled and then observed in the cluster. A merge alone cannot prove a healthy rollout.
4. Inspect the receipt. The batch pauses at the first unresolved item. Refresh to observe progress, then review retry or skip the remaining items. Observation alone cannot submit another patch. Check the actual application response separately. Ready endpoints cannot prove a successful HTTP transaction.
5. To reverse an admitted change, review the previous verified digest through the same owner. If a write was denied before admission there is no change to restore. If the previous digest or required Recovery evidence is unavailable, stop. Restoring an image cannot undo a schema migration or recover deleted data.

See the [qualification record](evidence/application-lifecycle.md) for exercised paths and remaining limits.
