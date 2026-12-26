# Application deployment review

[Milestone 2 plan and ten acceptance cases](../../superpowers/plans/2026-12-26-application-deployment.md) · [Shared gates](../../superpowers/plans/2026-12-26-cluster-desk-roadmap.md#acceptance-gates-for-every-feature) · Base `7b19632`

## Operator task

Today the operator can create a workload, then review a Service separately. The signed Marketplace catalog provides package installation. Its preview reader accepts a fixed GHCR repository and a layer redirect. Runtime image inspection needs a distinct metadata-only boundary. Preserve Discover, Quickstart, existing Workloads, standalone forms and separate exposure reviews.

Use the [comparison](index.html) to deploy two replicas of Fieldnotes in `garden`. Inspect Linux compatibility, bind an existing configuration and claim, recover from a changed tag, and verify private HTTP access. Save reusable defaults and deploy into `studio` with fresh bindings. The sample data is synthetic. No live requests, credentials or resource changes are required.

## Integration contract

One integrator owns shared files and generated clients. Deployment, recovery, registry and browser fixture changes were developed in isolated worktrees. Use the existing request-scoped Kubernetes transport. No new MCP operations, default RBAC, controllers or idle polling. Each vertical change gets its own tests and API regeneration.

| Order | Boundary and acceptance | Recovery |
| --- | --- | --- |
| F6 · image_registry.go, image_platforms.go and Images | Scope profiles by namespace and repository. Resolve platform evidence against the selected digest. Respect cancellation, five seconds and 2 MiB per metadata response. F6-A through C cover index, manifest, authority and stale tags. | Disable the profile. Preserve running workloads and namespace pull references. |
| F3 · image_deployment.go, image_deployment_steps.go and guided form | Bind the reviewed draft to identity, scope, UID evidence and digest for at most five minutes. Recheck create grants for each object. F3-A through D cover admission, readiness, data, retry and publication. | Reopen the receipt and verify ownership before resuming. Withdraw only an owned Service. Preserve the workload, claims and referenced configuration. |
| F9 · private_templates.go and template editor | Derive reusable fields from the frozen draft. Require explicit reader grants and fresh namespace bindings. F9-A through C cover safe revisions, hostile inputs, backup and offline use. | Disable persistence or archive a template without touching deployments. |

Compare one and five sessions on 500 fixtures with the base. Cap list pages at 100 rows and 512 KiB, use at most four concurrent provider reads and investigate regressions above 10%. See the [budgets](../performance-budgets.md). Keep registry profiles and identity storage opt-in. Approval of a design does not authorize a release.

## Client decision · F6

Use a dedicated Go standard-library HTTPS reader for the [OCI Distribution 1.1.1](https://github.com/opencontainers/distribution-spec/blob/v1.1.1/spec.md) metadata subset and [image index](https://github.com/opencontainers/image-spec/blob/v1.1.1/image-index.md). The catalog reader's hardcoded publisher, token and blob redirect rules cannot be applied to runtime images. A general pull client would add a second dependency graph and layer, credential discovery and redirect behaviors outside this task. Revisit a maintained distribution SDK if artifact transfer or general registry authentication is requested. No change to the signed catalog, Kubernetes SDK pins, module graphs or licenses.

The server owns allowed HTTPS origins and repository paths. Pass only a profile ID, repository and validated tag or SHA-256 digest from the browser. An optional read token is mounted separately from workload pull credentials. Never pass a Kubernetes transport, follow a redirect, accept a challenge-selected issuer or request a layer. Read only index metadata or a single manifest and its digest-verified image configuration. Unknown platforms stay unknown. See the [qualification record](../../evidence/application-deployment.md) for measurements.

## Design decision

Read the [critique and rendered measurements](critique.md) and [try the revised B](refined.html). The operator requested a workflow inspired by [Portainer's application form](https://docs.portainer.io/user/kubernetes/applications/add). The recommendation uses one form with entry points from Images and Templates. The owner selected revised B. The implementation adds a responsive admin form and advanced YAML without Marketplace branding.

## Registry implementation checkpoint

The registry reader is disabled by default. Set `imageRegistrySecret` to a **dedicated** existing Secret in the release namespace to mount the registry directory. Outside Helm set `CLUSTERDESK_IMAGE_REGISTRY_DIR` to a trusted directory. Include `profiles.json` and only the referenced CA and read-only bearer token files. Omit either optional file field when unused. An illustrative profile follows.

```json
[{"id":"lab","host":"registry.example.org","namespaces":["garden"],"repositories":["team/fieldnotes"],"caFile":"ca.pem","tokenFile":"reader"}]
```

A repository entry permits that name and descendants separated by a slash. Inspection requires permission to list Deployments in the selected namespace. Node observation is optional and unavailable to namespace-scoped managed sessions. The API checks exact digest references on the first page of Deployments and reports observed node caches separately. Neither provides proof of successful pulling. Removing the profile stops new inspection once the volume update is visible. No grants or registry credentials are added to workloads.

See [registry setup](registry.md) for anonymous inspection, preissued bearer tokens and scoped token exchange. No registry is trusted by default.

## Owner selection and final design

Revised B was selected for arbitrary images outside the Marketplace. The operator starts in Workloads and can inspect an image or load a private template. One deployment draft has guided controls and editable Kubernetes YAML. Both views require the same server-side review. A narrow screen stacks the sections. Wide screens bring image evidence, settings and a live manifest into view together. Use the installed theme and controls without app artwork. Scope defaults to the active namespace. Storage starts ephemeral and suggests the default class for existing claims. Never silently attach data or create a public route.

## Deployment workflow

Open **Compute → Deploy workload** as a write-enabled administrator. See the [phone](../../evidence/application-deployment/guided-phone.png), [desktop](../../evidence/application-deployment/guided-desktop.png), [5K](../../evidence/application-deployment/guided-5k.png) and [YAML](../../evidence/application-deployment/advanced-yaml.png) views.

1. Choose the destination namespace. The form prefers the current permitted namespace, then the first permitted one or `default`. Paste a digest-pinned image or use **Images** with an approved repository. The name follows the image until edited. Mutable tags are checked at review and again before deployment.
2. Start with one replica, 100m CPU, 128 MiB memory and no Service. Select existing ConfigMap and Secret keys by name. To keep data, mount a claim in the selected namespace. A single default storage class sorts first. With multiple defaults, select a class to narrow the list. The operator must always choose a claim.
3. Set architecture, worker placement, requests, limits and probes as needed. **Advanced YAML** edits the same Deployment and optional ClusterIP Service. It supports commands, arguments and explicit Equal NoSchedule tolerations. Format preserves comments. Rebuilding from the typed draft drops comments. Extra documents, unsupported fields and scope changes are rejected.
4. Review placement, effects and admission. Choose **Deploy** for the named destination. Refresh the receipt until the Deployment is ready. If requested, review and confirm the private Service separately. Inspect ready endpoints, then test HTTP from inside the cluster. Use the dedicated networking workflows for external access. ClusterIP alone is not a network isolation policy.
5. After an interrupted response, reopen the receipt using the same actor and namespace. The tab retains a request link only. Receipts expire seven days after the last persisted update. Volatile installations lose them on restart. If there is no receipt, check Workloads and Services before starting another review. A missing Deployment can require the original draft. Never adopt an object solely by name.
6. To remove a deployment, withdraw its Service first, then review workload deletion. Removal stops when a referenced claim, Secret or ConfigMap has an owner whose lifecycle could affect data retention. Resolve ownership separately. A receipt cannot prevent an independent controller from changing the cluster.

## Private template storage and recovery

- **Save as private template** exports version 1 defaults. The image digest, resources, mount paths, probe settings and input definitions are portable. Namespace, bindings, commands, arguments, tolerations, actual hostnames and approvals are excluded. Bind credentials and data again, then review a new deployment. Do not put sensitive material in names, paths or descriptions.
- Managed installations with durable identity and Desk storage can maintain an owner library. Administrators can grant a read group, revoke it, publish revisions or archive. A read grant confers no Kubernetes access. Old versions follow the current grant. Revocation cannot recall an exported file. The library allows 100 active names and 50 revisions per name. Revocation and archival still work at the revision limit. Archival retires the name and removes the history from the library. Export needed revisions first.
- The ordinary Desk backup omits the local metadata bucket containing templates and receipts. For history and sharing, quiesce the instance and take an access-controlled cold copy of its state volume. Protect that copy as sensitive installation data. Restore to an isolated volume for the same installation, identity configuration and cluster. Verify owner access, historical defaults and revoked grants before resuming. Review live Kubernetes identities independently after a restore.
- For a portable copy, export a revision and import it on the destination. File mode works without persistence. Unsupported schema versions fail without changing the current draft. Existing deployments remain in Kubernetes when registry access or template persistence is removed. The state schema has not changed. Earlier binaries ignore the new metadata and cannot manage these workflows.
