# Inspect resources and set namespace limits

Use **Resources** to investigate an unfamiliar operator. Open **Namespaces** to compare admission rules, prepare a namespace or check an interrupted setup. **Namespaces → Resources** keeps the current namespace selected.

## Inspect a custom resource

Choose a namespace and an approved definition. The list starts on the preferred accessible API version. Use **Version** to change it, or **Search instances** to filter by name. Search and sorting can fetch up to five pages automatically. Check coverage before treating a missing match as evidence of absence. Load more when offered.

Select an instance to see its identity, age and any approved conditions. Press Escape to return to the row. A replacement object with the same name has a different UID and requires a fresh selection. If a page expires, return to the first page. **Refresh discovery** checks for changes to served versions or permissions. An unavailable API can leave the other approved definitions usable.

A confirmed CRD has a matching definition in Kubernetes. An approved mapping has discovery evidence only. A missing condition leaves readiness unknown. An available signed viewer opens separately with its own access checks. There are no generic edit, delete or shell operations.

### Approve a type

The chart defaults to an empty selection. Set `customResources` or the equivalent `CLUSTERDESK_CUSTOM_RESOURCES` string to at most eight distinct namespaced plural resource and API group pairs. For example, this configuration approves two APIs.

```yaml
customResources: "widgets.garden.example.test:conditions,reports.garden.example.test"
```

Use metadata mode unless the server may read full objects. With metadata mode, Kubernetes must support partial object metadata. With `:conditions`, the server reads full objects and returns only identity fields plus recognized condition type, status and transition time. Neither mode returns arbitrary messages, labels, annotations or specifications. Leave sensitive types out of the selection. In managed mode consider every user with read access to a selected namespace because the Kubernetes identity is shared.

The identity needs discovery and self-access reviews, plus `get` and `list` on the specific group and resource in the intended namespaces. Separately granting `get` and `list` on `customresourcedefinitions.apiextensions.k8s.io` enables definition confirmation. A denied definition read does not expand the approved list. An unconfirmed condition adapter expects the conventional list kind. Cluster-scoped instances and subresources are excluded. Approval changes no Kubernetes roles.

To stop exploration, clear the selection and restart the server. Existing [signed viewers](modules.md) remain independent.

## Prepare a namespace

1. Choose **Namespaces → Create with profile**, or open an active Cluster Desk namespace and choose **Compare profile**. Select the profile and its revision.
2. Check resource use, configured and enforced limits, proposed values and the quota left after the change. A zero load balancer allowance blocks new LoadBalancer Services. Remaining quota does not predict physical capacity. Expand **Container defaults** to see requests and limits for future admissions.
3. Review namespace creation separately. Confirm the name. The new namespace receives no workload grants. If prompted, arrange [workload enrolment](managed-ingress.md) independently before continuing.
4. Review the changes against the live namespace. Kubernetes checks the proposed policies with server dry runs. Confirm the named target. The quota is applied before container defaults. Existing workloads keep their current settings.
5. Open **Activity** to check each result. **View limits** shows configured values and the last enforced quota reported by Kubernetes. Enforcement may take time to catch up.

For externally managed namespaces, use **Review export** and download the manifest for review at its source. An export creates no resources. Resolve overlapping quotas, default rules and name collisions at their source. Cluster Desk does not adopt policies or grant registry permissions through this workflow.

### Recover or restore

If a response is lost, use **Check saved state** before trying again. Cluster Desk checks the namespace UID, policy identity and reviewed values. Review only the remaining steps. Copy the request ID under **Setup request** to use **Find setup** in another tab with the same account and cluster. Changed ownership, a replacement UID or drift requires investigation and a fresh comparison.

**Review rollback** restores previously owned values when every affected value had a prior setting. It does not remove a newly created policy, a namespace, a workload or a claim. It cannot undo admissions that have already occurred. Keep policy removal separate and review its effects in **Quotas and limits**.

Receipts require a persistent Cluster Desk database. The chart supplies it with a data claim. In local mode set `CLUSTERDESK_DATABASE` to a private database path. The journal holds 128 records per database, evicts the oldest completed record first and protects incomplete records. Receipts are local to that database and excluded from portable backups. Preserve the database across upgrades. Downgrading leaves Kubernetes policies in effect.

### Configure profiles

The built-in Development v3 profile allows 2 CPU, 4 GiB memory, 20 GiB storage and zero LoadBalancer Services. It supplies default container requests of 100m CPU and 128 MiB. The quota-only variant leaves defaults alone. Neither depends on a registry.

To replace the built-ins, set `namespaceProfilesConfigMap` to an existing ConfigMap in the console namespace with a `profiles.json` key. Outside Helm, set `CLUSTERDESK_NAMESPACE_PROFILE_DIR` to its containing directory. The document is a JSON array of up to 32 profiles. For example, use this profile when the namespace can request at most 10 GiB of its total through the `local-path` StorageClass.

```json
[
  {
    "id": "development",
    "name": "Development",
    "version": "v4",
    "quota": {
      "requests.cpu": "2",
      "requests.memory": "4Gi",
      "requests.storage": "20Gi",
      "services.loadbalancers": "0",
      "local-path.storageclass.storage.k8s.io/requests.storage": "10Gi"
    },
    "defaultRequest": { "cpu": "100m", "memory": "128Mi" },
    "defaultLimit": { "cpu": "500m", "memory": "512Mi" }
  }
]
```

Keep quantities as strings. A profile must contain at least one supported quota key. Only listed quota values can be overridden. Default requests must fit within the corresponding limits. If a default limit omits its request, the comparison shows the derived request. Increase the profile version when changing it. Changing the mounted content invalidates outstanding confirmations even if the revision was reused. Finish pending work before rotating profiles. An empty array withdraws all presets.

An optional `registryProfileIds` array references existing registry profiles. Each must already allow the namespace. The check also needs permission to list Deployments. This confirms console selection only. It does not create credentials, authorize a registry or enforce image admission. Never include credentials in this ConfigMap.

### Required access

The workflow requires writable access and, for managed installations, an administrator. Namespace creation also needs namespace administration enabled. Policy changes require existing workload write scope. The Kubernetes identity needs the following permissions for the selected tasks.

| Task | Kubernetes access |
| --- | --- |
| Identify or create a namespace | Get namespaces and separately create namespaces for new targets |
| Check ownership | Discover the Flux Kustomization group and, when present, list v1 Kustomizations across namespaces to check inventory |
| Review and apply | Get and list ResourceQuotas, plus LimitRanges if configured. Create or patch only the relevant policies in the target namespace. Dry runs require the same verbs |
| Per-class quota | Get the referenced StorageClass |
| Registry references | List Deployments in the namespace and verify the existing registry configuration |

No new roles are installed. A missing Flux group is supported. Incomplete inventory, unverified ownership or policy conflicts prevent writes. Keep [namespace access](permissions.md) and GitOps changes separately reviewed.

[Milestone 4 test evidence](evidence/platform-administration.md) · [API definitions](../api/openapi.json)
