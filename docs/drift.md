# Investigate configuration drift

Open **GitOps**, select a Kustomization and choose **Inspect drift**. Start with inventory ownership, then compare the settings that matter to your workload. A Ready condition tells you about a controller observation. Resources can change after that observation.

## Check inventory

Cluster Desk reads up to 32 entries per page from the local Kustomization status. It checks live existence and both Flux ownership labels. A missing object, changed owner or pending deletion merits investigation. A denied, remote, unsupported or out-of-scope check leaves coverage incomplete. Inventory omits resources the controller has never recorded. Permissions and reads can change between pages.

**Remember this page** saves identities, observation time and fingerprints of selected settings in this browser tab. Refresh to detect replacements or changes since that observation. A changed fingerprint can reflect a legitimate rollout. Clear the baseline when it no longer represents the deployment you want. No polling worker or historical database runs for this check.

## Compare an intended change

Choose **Compare** beside a resource or open **Configuration drift** directly. Render the intended revision yourself. Remove secrets and private values before sending one namespaced YAML or JSON object (up to 128 KiB). Include apiVersion, kind, metadata.name, metadata.namespace and the desired spec fields. The comparison reads the exact live object. A link with an old UID fails if the object was replaced.

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  namespace: shop
  name: web
spec:
  replicas: 2
  template:
    spec:
      containers:
        - name: web
          image: registry.example.org/shop:2
```

The report checks explicit supported fields only. It matches containers by name and normalises resource quantities. It covers selected rollout, image, scheduling and resource settings on Deployments, StatefulSets and DaemonSets, selected Service and PVC settings, and selected reconciliation, source and chart settings on the six supported Flux kinds. See the [field list](../internal/app/drift_compare.go). Omitted fields, admission defaults, external dependencies, Secret contents, Helm values and arbitrary annotations are outside the comparison. A match applies only to the displayed paths. No manifest is saved to history or sent to an apply endpoint.

Review unexpected differences with the resource owner. Correct Git when the intended configuration has changed. To reapply the current source, use the [reviewed Flux request](delivery.md) after checking the source revision, pruning behaviour and target cluster.
