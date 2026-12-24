# GitOps delivery

Open **GitOps** and select a namespace. Filter by **Attention** and **Flux kind**, then open the failing resource. **Incomplete Flux APIs** shows which kinds were denied, missing or only partially read. Try a narrower namespace or refresh after resolving cluster access. The inventory uses stable Flux APIs and remains available for supported kinds when other controllers are absent. Connections in proxy viewer mode use the read-only GitOps module.

A bookmark with a **Flux kind** filter loads only that kind. **Refresh** also reads the selected kind. When the inventory already includes complete results for a kind, selecting it filters the loaded rows immediately. Choose **All Flux kinds** to inspect coverage across controllers.

## Trace the failure

1. Check the controller reason and the suggested next step. Compare the generation with the observed generation. Current conditions, source artifacts and earlier actions can have different observation times.
2. Open the source and any dependencies. Cross-namespace reads follow the session's namespace scope and Kubernetes permissions. Source links carry the UID when the source was verified. Dependency references follow their configured names.
3. Compare **Desired**, **Attempted** and **Applied**. Desired can be an artifact reported ready by the referenced source or a configured selector. For a HelmRelease backed by an OCIRepository, the source artifact revision can use a tag and digest while the attempted revision uses a chart version and digest suffix. Applied comes from the Kustomization status or the deployed Helm history entry. **Unknown** means the corresponding evidence is missing or ambiguous.
4. For a HelmRelease, review the status history, per-action failures and remediation settings. The view reads up to 20 entries from the HelmRelease status. The configured drift detection mode describes the controller policy. **Inspect drift** opens comparison for the selected Flux identity.
5. Open **Rollout recovery** or **Workload logs** for the target namespace when specified, or the Flux object's namespace. These views show workloads in that namespace. For controller logs, choose the namespace where the Flux controllers run.

The inventory reads Kustomization v1, HelmRelease v2 and GitRepository, HelmRepository, OCIRepository and HelmChart v1. An OCI-type HelmRepository holds connection settings and has no artifact reconciliation of its own. Controller status messages, source URLs, manifests, chart values and Helm release Secrets are excluded from the view.

## Request reconciliation

Installations can enable manual requests with `CLUSTERDESK_FLUX_RECONCILE=true` alongside server writes. Managed sessions require administrator access in the object's namespace. Kubernetes must authorize reading and patching the exact object. Enable the corresponding admission restriction before granting patch rights.

1. Open **Review reconcile**. Verify the namespace, kind, name, UID and resource version. Flux can fetch content or apply its current configuration, affecting the workloads it manages.
2. Run the admission review, then type the resource name within two minutes to confirm. If the object changes, refresh and review the new identity and revision. Terminating, suspended, stale and explicitly protected objects are ineligible.
3. Refresh the resource. **Pending controller acknowledgement** means the request value differs from what Flux last reported handling. **Handled by Flux** means the values match. Check health and revisions separately for delivery success.

Remote targets expose controller diagnostics only. Inspect their workloads at the destination. Wait for any pending request to be handled before requesting another. A stalled request needs investigation in Flux. Refreshing a source can still affect downstream remote consumers.

The request sets `reconcile.fluxcd.io/requestedAt` under an atomic UID and resource-version check. It leaves the spec, force and reset settings in place. If a response times out, inspect the live resource before retrying. Correct delivery configuration through its owner, such as a reviewed Git change.

The revision and request semantics follow the [Flux Kustomization documentation](https://fluxcd.io/flux/components/kustomize/kustomizations/) and the [Flux HelmRelease documentation](https://fluxcd.io/flux/components/helm/helmreleases/).
