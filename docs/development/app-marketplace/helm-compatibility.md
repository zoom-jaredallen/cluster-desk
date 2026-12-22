# Upstream Helm compatibility

Use this guide with [phases 20–26](../app-marketplace.md#upstream-helm-chart-compatibility). The [catalog report](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/main/intake/labs/CHARTS.md) identifies candidates for review. The [test matrix](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/main/intake/labs/README.md) and [issue register](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/main/intake/labs/COMPATIBILITY.md) track each target separately.

## 20. Review a chart update

1. Verify the official archive, lock and original values. Include subcharts, hooks, init containers and sidecars in the image inventory. Check both Linux platforms for every image. Skip Plex.
2. In the catalog checkout, run the commands below on an isolated machine with Helm 3.19.0 and PyYAML with LibYAML. Use the reviewed archive cache. Discard incomplete output if any command fails. Do not include live credentials in test values.
3. Review the proposed settings against the diff between renders. Repeat the exact final render twice. Test the previous version's values with the new chart. Reject unexpected generated passwords, ignored settings, changed permissions and new network exposure.
4. Refresh the matrix only with observations tied to the reviewed profile. Run the candidate checks before merging. These checks cannot sign an approval, promote an app or upgrade an installed release.

```sh
set -eu
for version in 1.36.3 1.37.3
do
  report="intake/labs/paths-$version.json"
  python3 -B scripts/chart_paths.py "$ARCHIVES" --kubernetes "$version" > "$report.tmp"
  mv "$report.tmp" "$report"
done
python3 -B scripts/compatibility.py --update
make validate
```

A marker reaching one rendered target proves only that the setting has an effect. Verify all workloads again with the intended values. Probe results are tied to chart inputs and Kubernetes versions. The offline Helm simulation does not prove live API availability.

## 21. Choose a storage and credential model

| Upstream behavior | Installation decision |
| --- | --- |
| Accepts a claim name | Prefer the chart's existing-claim setting. Pin the claim UID. A bound claim must meet access, capacity and placement requirements. |
| New claim waits for the first consumer | Review the pending filesystem claim in setup. Require a local K3s approval with the claim UID and the exact dynamic StorageClass UID and provisioner. Refuse preselected nodes, restored data sources, selectors, prebinding, special topology and block devices. Recheck the resulting volume and claim before reporting readiness. |
| StatefulSet creates a volume | Use the SDK's optional `claimTemplate` on a storage mount. The input and template names must match and cannot double as an editable value. Declare the exact requested capacity, RWO access and retention. Use a single replica starting at ordinal zero with an explicit class. Reject an existing generated claim, destructive retention or changed provisioner. Require a local `templateClasses` entry. |
| Chart creates a separate PVC or Secret | Check whether a supported existing reference can replace it. Otherwise hold it for ownership and recovery review. A keep annotation alone cannot establish safe reuse. |
| Application needs a password | Prefer an existing Secret reference. An operator may create a separate immutable Secret before qualification. Do not put values in the catalog, browser, grant, logs or user YAML. To rotate, create a replacement and explicitly review a new binding. Keep the previous version until rollback has been tested. |

The operator helper runs from the Cluster Desk checkout. Supply a private JSON specification with the real namespace UID, StorageClass UID and names the chart accepts. This example uses a new disposable namespace.

```json
{
  "namespace": "media-test",
  "namespaceUID": "replace-with-namespace-uid",
  "resources": {
    "config": {
      "kind": "PersistentVolumeClaim",
      "name": "settings",
      "storageClass": "local-path",
      "classUID": "replace-with-class-uid",
      "size": "2Gi"
    },
    "auth": { "kind": "Secret", "name": "app-login", "keys": ["password"] },
    "service-account": { "kind": "ServiceAccount", "name": "app-private" }
  }
}
```

```sh
python3 -B scripts/marketplace/resources.py inputs.json
```

The default is offline inspection. Only add `--create --kubeconfig PATH --context NAME` for an approved target. The helper creates resources one at a time and prints references. It cannot adopt or delete an object. If an operation fails midway, inspect the objects already created. Never delete an existing claim to clear a collision.

Review the references in the local authorization before running `prepare.py`. Existing signed catalog data cannot grant these permissions. Record backup, recovery and cleanup results for the exact class, dataset and credentials. Local storage depends on node placement. Record the actual disk backing the volume and the container image cache separately.

## 22–23. Map values and review privileges

Prefer a documented SQLite mode for a suitable single-instance app, followed by an upstream bundled database when the application needs one. Only use a separate database with an explicit connection and a tested restore. A dependency appearing in Chart.yaml does not establish that it is enabled or that the host can observe a second workload. Keep multi-workload applications under review until placement, capacity and readiness are verified for every component.

Use `placement.valuesPrefix` to target an upstream values map, for example `["server", "pod"]`. Leave the prefix absent for root settings. A fixed scalar, a reserved key or an existing selector or toleration blocks the override. Check the final image reference and labels. If the chart reuses a tag as a label, require a separate digest setting or an upstream fix.

Review every service account, token mount, role, binding and projected input. The SDK checks dedicated tokenless accounts and their workload overrides. Test the effective identity inside and outside the namespace. A scoped read can still expose credentials. Hold unverified runtime RBAC, active scheduled tasks, standalone Jobs and hooks. Test bootstrap work with an explicit deadline, retry bound, cleanup and a second execution against restored data. A successful fixture does not grant permission to run an arbitrary chart Job.

## 24. Diagnose an installation

The local K3s grant can set `helmTimeoutSeconds` between 300 and 3000 inclusive. Omit it to preserve the controller default. The stage timers are observation limits. They never trigger an uninstall, retry or data change.

| Stage | Minutes | First check |
| --- | ---: | --- |
| Chart | 2 | Check the HelmChart and installer Job. |
| Storage | 5 | Check claim events, node placement and provisioner. |
| Image | 20 | Check the image digest, registry and available disk. |
| Init | 5 | Check init container status and required inputs. |
| Migration | 15 | Check application startup and database state. |
| Readiness | 5 | Verify the owned endpoints and service. |

The total observation limit is 52 minutes from acceptance. Repeated reads do not extend the current stage. Check Job and controller deadlines independently. Pod status can only suggest a stage. A healthy process can still be waiting for migrations. When a chart supports it, set the upstream readiness path through fixed values. Add `requireReadinessProbe: true` to the matching HTTP health check on a single TCP port. Inspection must find the exact path and target on the serving container. A different host, header, port or sidecar cannot satisfy this check. Existing profiles keep their reviewed settings.

The separate Jellyfin candidate uses `readinessProbe.httpGet.path` set to `/System/Info/Public`. During qualification, verify the product, server ID and version in the response body. A production kubelet HTTP probe checks the response status only. Do not depend on an API server proxy for this check. Kubelab returned 502 to the proxy while isolated application requests succeeded.

## 25. Qualification records

Record the version, immutable inputs, native architecture, cluster, storage, useful task, pod replacement and cleanup for each trial. Keep API admission, modified fixtures, native Helm, managed setup and published packages distinct. Record backup, restore, rollback and authenticated Open separately. The test coordinator must check shared workloads and target identity before and after running disposable trials.

Run the host checks with `go test ./...`, `python3 api/generate.py --check` and `python3 -B -m unittest discover -s scripts/marketplace`. The opt-in Seerr browser test uses `DESK_INSTALL_DELAYED_CLASS_UID` for a fresh pending local-path claim. It uses isolated session and storage fixtures with real application handlers. Do not infer a production login, LAN route or managed upgrade from this test.

### Test the installed product

See the [guided installer review and implementation notes](installer-review/implementation.md) for the signed preparation contract, editable Helm file, replica limits, recovery tests and remaining live checks.

Use a fresh namespace and an approved test profile. Record pass, blocked, skipped or inapplicable for each step on every target. Preserve the reason and distinguish a prerequisite the product documents from a step the UI promises to perform.

1. Sign in through the deployed host. Select the real signed catalog entry. Check the default release name, namespace, version and architecture. Exercise the installed host's permissions and storage inventory.
2. For credentials, distinguish **generate** and **use existing**. When generation is offered, confirm the reviewed Secret exists, required keys are populated, and generation is idempotent. Validate authentication without recording the secret. Check references, events, previews, logs and history for disclosure. A pre-created test Secret covers only reuse. Apply equivalent reference and drift checks to ConfigMaps.
3. For persistence, test the default StorageClass and a supported alternate, requested size, access mode, binding and restart behavior. Confirm the mounted PV and replica placement. Selecting an existing claim tests reuse only. Pi5 trials must use the SSD.
4. For profiles that support scaling, choose a safe non-default replica count and inspect the live workload, readiness, anti-affinity and data ownership. Verify unsupported changes are blocked before submission. Rejection proves the guard, never scaling support.
5. Change one approved setting in the form and another through YAML where available. Verify round-trip edits, type errors, locked values and the read-only manifest. Check the reviewed values against the live resources. A precomputed render alone cannot prove arbitrary value changes.
6. Submit once through the UI, verify the controller identity, finish readiness and perform a useful task. Check Installed, Apps, refresh, recovery, and a real browser launch where supported. Test cleanup and data retention. Keep automatic upgrades disabled.
7. Use a separate **partial** result for an isolated browser connected to real Kubernetes. In the Seerr test, `DESK_TEST_EDIT_CLAIM=1` requires two dedicated empty claims named `draft` and `settings`. The approved target remains `settings`. Verify the editor rejects a missing claim and an unapproved replica setting, accepts the mapped claim change, and binds the correct UID. Inspect the running pod independently. The private setup does not exercise the public catalog, login, automatic provisioning or an actual browser route.

## 26. Verify access and prepare an optional handoff

### Find a managed installation

Open **Administration → Marketplace → Installed**. All namespaces shows your recorded installations in accessible, active namespaces. Selecting a namespace narrows the list. The list shows the last recorded state. Select a row to recheck its live controller and service. **Workspace → Apps** shows launchable destinations and links to check access for releases with a controller identity but no verified browser address. Recheck a private release from its installation details. No new ingress is created by viewing an app.

The read-only `GET /api/v1/management/app-installs` endpoint filters by cluster, mode, actor and allowed namespaces before checking live namespace UIDs. It checks at most four namespaces concurrently, up to 100 per request, with a six-second budget. A partial response means the operator should select a namespace and retry. A missing catalog card can remove the display title or artwork while the record remains visible. Opening a link requires a verified identity and route or an explicitly configured shortcut. Failed requests without a controller UID remain in the journal.

An isolated lab trial uses a disposable journal and namespace. A chart installed directly with Helm, an unrelated user's release, or a removed qualification fixture does not create a managed installation in the running host's journal. Never adopt a chart by name. Verify this boundary with `TestApplicationInventoryAcrossNamespaces`, the Marketplace and Apps reload browser test, and the opt-in isolated signed install test. The latter uses the real journal and stubs browser addresses. Test the actual private destination separately.

### Organise Workspace apps

Choose **New group** to name a group and select apps. An app can appear in multiple groups. Use its options menu to change membership, pin it, or inspect its address. **All apps** lists every launchable item once. Search also finds apps in collapsed groups. Removing a group keeps its apps installed.

Group membership follows the installation identity. Reinstalling a release under the same name does not restore its old membership. Personal groups and pins are stored in this browser for the current cluster and user. Shared logins keep them in the current tab. Shortcuts and **Recently used** are always tab-specific. Recent history keeps up to 50 identities and launch times, and resolves addresses from the current inventory. A missing or inaccessible destination cannot be reopened from history.

Verify artwork with the catalog repository’s [icon review instructions](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/main/preview/icons/README.md). Missing or invalid signed images use the generic application icon. Keep the existing Discover layout and test both themes with phone and desktop widths.

### Check private access

For an approved existing private HTTPS destination use `handoff.py verify-lan PLAN` with a JSON object containing `host`, `ip`, `path` and `expectedStatus`. It requires one private address, a valid certificate for that hostname and the expected 2xx status. It never follows redirects or bypasses authentication.

For a single-host root ingress, `ingress.py PLAN --kubeconfig PATH --context NAME` additionally checks the current namespace, ingress, certificate and service before and after the request. The plan contains `destination` as above plus `namespace`, `ingress`, `certificate` and `service`, each with a name and UID. Other ingress topologies require separate review. Verify the endpoint belongs to the application and test Open again after refreshing the signed-in browser. A 401 or 403 still needs an authenticated check.

For native Helm installations, keep K3s as the only active owner. `handoff.py propose PLAN CHART VALUES` accepts the [review inputs](../../../scripts/marketplace/test_handoff.py) for a pinned OCI source and an existing values Secret. Compare archive, release revision, storage namespace, driver, values hash, controller UID and retained claim UIDs with the live release. The command emits a suspended HelmRelease and a review record with cutover disabled. It cannot verify the source in a live cluster, write Git, detach K3s or resume Flux. Do not apply or resume the proposal. A live transfer requires a separate rollback rehearsal and explicit authorization. Automatic upgrades remain disabled.
