# Helm, configuration and namespaces

Enable Workloads and writes. In managed mode sign in as an administrator. The four management screens appear in the sidebar. Each namespaced screen has a target selector. Check it before applying a change, especially when the top bar shows all namespaces.

Cluster Desk uses the shared Kubernetes client-go connection. Kubernetes reviews permissions and enforces admission. Changes require the reviewed name, UID and resource version for existing objects. Refresh after a conflict. A successful request means the API accepted it. Check controller status for completion.

## Install and operate a chart

1. Provision a trusted Flux v1 HelmRepository in the selected namespace or flux-system. The installer suggests visible repository names. You can also type namespace/name. The cluster needs Flux source-controller and helm-controller with the v2 HelmRelease API.
2. If needed, create a ConfigMap in the target namespace with a text key named `values.yaml`. Use the chart's existing-Secret references for credentials.
3. Open **Helm releases → Install chart**. Supply a unique `desk-` release name, repository, chart, exact version and optional ConfigMap name. Review the target and type the name to confirm.
4. Refresh to see the reconciliation state and latest recorded chart. Updating the version or values reference requests an upgrade. After changing a values file, use **Reconcile now**. Suspension pauses reconciliation while installed resources continue running.
5. **Restore chart version** pins a previously recorded version with the current values. This creates a new reconciliation and requires that version to remain available. It does not restore historical values, PVCs or application data. **Uninstall** deletes the HelmRelease and lets Flux remove managed resources.

The application manages its own Flux releases. Other visible HelmReleases are read-only. Standalone Helm CLI releases are outside this inventory. Repository creation, arbitrary chart uploads, cluster-wide charts and installation of CRDs or hooks are outside this release. Check chart permissions and storage retention before installation. Use unique names to avoid collisions with existing Helm storage.

## ConfigMaps and Secrets

- **ConfigMaps** supports text keys, including multiline files. Updating replaces the text map. Existing binary keys are left alone. Treat ConfigMaps as readable configuration.
- **Secrets** lists metadata and accepts write-only Opaque text values. A replacement rotates the entire key set. Keep an independent copy and supply every required key. No stored values, raw annotations or Secret bodies appear in the response or activity record. Use a separate secret manager or GitOps for binary material, TLS and registry credentials.
- The request limit is 64 KiB including JSON overhead. Workloads consuming environment variables generally need a restart. Review consumers before deleting configuration.

## Namespaces

The Namespaces page is cluster scoped. In managed mode enable `CLUSTERDESK_NAMESPACE_ADMIN=true` only after installing the corresponding admission policy and grants. Use a `desk-` name. Cluster Desk can edit its description or request deletion. **Namespace deletion removes everything inside**, including resources created by other tools. Confirm backups and ownership first.

Namespace creation deliberately leaves the management allowlist and RoleBindings unchanged. Enroll a namespace by adding it to the deployment's managed write namespaces and provisioning the desired bindings and Helm identity through GitOps.

## Advanced container settings

Open **Workloads → Create workload → Advanced container settings**, or choose **Configure container** on an editable Deployment, StatefulSet, DaemonSet or CronJob. Select a regular container on edits. Start with an example and adapt its JSON. The editor sends only the supplied fields. A supplied container field replaces that entire field, including existing array entries. Omitted fields survive. Avoid specifying the same settings in both the basic and advanced form. Advanced settings take precedence.

```json
{
  "container": {
    "env": [
      {"name": "MODE", "valueFrom": {"configMapKeyRef": {"name": "settings", "key": "mode"}}},
      {"name": "APP_KEY", "valueFrom": {"secretKeyRef": {"name": "credentials", "key": "key"}}}
    ],
    "resources": {"requests": {"cpu": "25m", "memory": "32Mi"}},
    "readinessProbe": {"httpGet": {"path": "/ready", "port": 8080}},
    "volumeMounts": [{"name": "data", "mountPath": "/data"}]
  },
  "volumes": [{"name": "data", "persistentVolumeClaim": {"claimName": "existing-claim"}}]
}
```

Other supported fields include command, args, workingDir, imagePullPolicy, ports, envFrom, HTTP and TCP startup/liveness probes, and resource limits. Append new named volumes (emptyDir, PVC, Secret or ConfigMap) and regular sidecars through `volumes` and `sidecars`. Sidecars require name and image and accept the same container settings. Supply `imagePullSecrets` to replace the Pod's registry references. Keep literal credentials out of the editor. Kubernetes validates the final template. Use the source manifest for privileged settings, init containers and unsupported fields.

## Deployment permissions

The chart grants no implicit permissions. Bind get/list/create/patch/delete for core ConfigMaps and Secrets and Flux HelmReleases only in approved namespaces. Optional repository suggestions use list on HelmRepositories there and in flux-system. Use a separate `cluster-desk-helm` ServiceAccount and RoleBinding per target namespace with Helm storage and the minimum chart resource permissions. Never grant the installer cluster administration. The app sends a fixed installer, local target and local storage. Flux performs the actual Helm operations.

**Kubernetes Secret list/get permissions allow reading full values**, even though the application requests metadata for inventory and does not expose values. Protect the service account and ingress. Installed workloads can access mounted data. Restrict these capabilities to trusted administrators.

Namespace CRUD needs cluster-level permissions. Kubernetes RBAC cannot constrain creation by prefix. Before granting writes, enforce a fail-closed admission policy on the application identity. Require the Cluster Desk ownership label on both existing and replacement objects, the namespace and release prefix, Opaque Secret type, and a fixed local Helm installer and target. Verify the policy and binding before granting permissions. Remove grants before removing the policy on downgrade. GitOps, Helm and parent ownership checks provide additional application guards. Labels are not proof of provenance.

## Verification

Run `python3 scripts/e2e/platform_management.py --help` for the opt-in live suite. It creates a temporary namespace and uses a separate existing disposable management scope, an explicit ARM64 node, a pinned BusyBox image and the public Podinfo chart repository. It checks the installed Flux history, exercises configuration changes and removes recorded fixture identities. If interrupted, inspect the printed UIDs before cleanup.
