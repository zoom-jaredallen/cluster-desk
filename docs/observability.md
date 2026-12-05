# Install delivery and observability

Use **GitOps** to start with a failing [Flux reconciliation or Helm release](delivery.md). Inspect [configuration drift](drift.md), then follow the affected workload into [Logs](logbook.md) and [Resource history](resource-history.md). Enable the GitOps and Workloads modules in a full console. The proxy viewer keeps its read-only module view. There is no additional collector, database or mandatory controller.

## Start with reads

Grant only the relevant reads. See [incremental roles](../examples/managed/delivery-roles.yaml). Bind the read role separately from reconciliation. Namespace RoleBindings can restrict namespaced resources. Cluster-wide lists and node metrics require cluster scope. The normal workload permissions supply workload and Pod reads. Grant get on pods/log only to trusted operators. Kubernetes logs can contain sensitive content despite best-effort masking. The API uses the caller's Kubernetes identity in direct sessions. Managed mode also checks Cluster Desk roles and namespace access.

Stock K3s can supply current container logs and Metrics Server readings. Install Flux separately for controller diagnostics. To add retained logs and history, point the chart at existing, trusted **single-cluster** read services. Leave either URL empty to disable that integration.

```yaml
observability:
  prometheusURL: http://prometheus.monitoring.svc:9090
  lokiURL: http://loki.monitoring.svc:3100
delivery:
  reconcile: false
```

The application never forwards a Kubernetes token to these services. Use network policy and a trusted read gateway if the provider needs authentication, tenant selection or label isolation. Avoid shared multi-cluster datasets with overlapping names. These data sources bypass Kubernetes per-object authorization and can include deleted resources. They are limited to local mode or managed administrators with unrestricted namespace access. Restrict access to the local listener accordingly. Retention, scraping and ingestion remain provider responsibilities. Storage's existing Prometheus setting is independent.

## Enable reviewed requests

A reconcile can deploy, prune or trigger automation with controller privileges. Grant it only where the operator may trigger those effects. A source refresh can affect multiple downstream consumers.

1. Adapt the service account name in the [admission policy and binding](../examples/managed/delivery-policy.yaml). Install both **before** binding patch. Verify policy status, binding and enforcement using server dry runs as that identity. Test a changed timestamp alone, then confirm denial when also changing the spec, a label or another annotation. RBAC alone cannot limit patch to one annotation.
2. The example restricts even HelmRelease patches to reconciliation. If the installation also manages independent Helm releases, keep the existing installer guard. Give it a narrowly scoped exception for HelmRelease UPDATE only when the full expression in the example passes, then omit HelmRelease from the second guard. Test both paths including inline values. Never exempt all annotations or all Helm releases.
3. Bind only the needed reconciliation permissions. Verify namespace boundaries. Enable writes and set `delivery.reconcile: true`. The independently managed Helm shortcut then moves to the reviewed GitOps flow. With opt-in disabled the earlier independent Helm workflow remains available under its existing permissions.
4. Review identity, revision and effects. Confirm the exact name. Check the handled timestamp and Ready condition separately. A successful HTTP request only queues work.

To roll back, disable manual requests and remove incremental write bindings before removing guards. Remove the exact Helm exception from any independent installer policy as well. Its original role may retain patch access. Preserve pre-existing installer restrictions. Clear provider URLs and revert chart and image pins together. This does not undo any changes already reconciled by Flux.

## Disposable qualification

Use a reviewed public commit containing [the fixture](../scripts/e2e/delivery-source/workload.yaml). Run a loopback candidate against the same lab, using the intended Kubernetes permissions, writes, manual requests and both read endpoints. The fixture runner needs a separate administrative kubeconfig for setup and cleanup. It creates one random namespace, a namespaced deployment-only Flux identity, a pinned source, a Kustomization and one small workload. It changes the disposable Deployment's revision history limit, checks detection and restoration, checks stale confirmation rejection and looks for the synthetic marker and real samples. Keep the private state directory until cleanup succeeds.

```sh
trial() {
  python3 -B scripts/e2e/delivery_observability.py "$@" \
    --kubeconfig "$KUBECONFIG" --work "$STATE" --port 18814
}
trial setup --commit "$REVIEWED_SHA"
trial verify
trial observe
trial teardown
```

Run teardown even after failed verification. It checks identities and stops on unexpected remaining objects. Inspect those before retrying. No existing application needs a reconcile for this test.
