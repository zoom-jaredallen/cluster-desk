# Marketplace

## ExternalDNS

A write-enabled cluster administrator can open **Marketplace → Infrastructure → ExternalDNS** or search for ExternalDNS and return to the installed app from **Installed**. The [DNS setup wizard](dns.md#set-up-dns-in-the-admin-ui) supports multiple UniFi, Route 53 and Cloudflare profiles. It deploys directly by default without Git, Flux or Sealed Secrets. Administrators with a configured Git connection can opt into **Advanced GitOps settings** per profile. The 1.0.3 development images are [available offline for qualification](development/app-marketplace/external-dns-images.md) and must be preloaded on the target nodes until publication. This bundled development package uses a dedicated verifier and a fixed controller installer. It does not enable general catalog dispatch. CoreDNS remains built in.

## Guided application installation

From RC68, **Discover** shows the signed [Marketplace Preview](development/app-marketplace/helm-automation.md) by default. Select **Applications** or search by name or category. The host checks the shared catalog at startup and every six hours. A persistent host keeps its last verified copy when offline. Administrators can turn off public checks with the Helm value `marketplace.preview=false`.

A listing does not authorize installation. The host separately checks local approval, namespace access, available resources and controller support. An updated listing never upgrades an installed app. Open **Installed** to review a change. Choose **Discover** to return home.

Start with the newest compatible, verified stable chart and its reviewed defaults. A newer upstream release may still be awaiting verification. **Edit Helm values** accepts YAML for supported settings. The rendered manifest is read-only. Review storage and access before continuing. For a single instance the catalog can use an embedded database or a supported bundled database. An existing database requires a migration and backup plan before switching.

1. Search by application name, ID or publisher. Check the source, chart version, architectures and profile. Select **Configure**.
2. Check **Namespace**. Cluster Desk uses a documented chart default when present, then the lowercase application ID such as `plex`, `jellyfin` or `stirling-pdf`. You can select an existing authorized namespace. Changing it clears volume choices.
3. Choose who should connect and bind the required volumes. Check the writable settings mount separately from read-only media. If a claim changes, verify its replacement and select it again. **View storage claims** opens a separate tab when storage is missing. Return and select **Recheck settings**.
4. Select **Review installation**. Check the cluster, namespace, publisher, versions, settings, controller privileges, access and retained claims. On a qualified host, select **Install** once. The release name is filled in automatically. A Git proposal needs separate reconciliation.
5. If the response is lost, choose **Check same request**. Use **Recheck installation** to inspect the same operation. In the installation namespace, **History** can reopen a denied or unsent request for a fresh review. Verify current bindings again. An uncertain result requires investigation before another installation.

### Open an installed application

**Workspace → Apps** shows installations in the selected namespace or across all accessible namespaces. Search includes private apps, services and suspended jobs. You can pin or group any tile. Only launches with a web address appear in **Recent**.

- Select a tile with a verified URL to open the app in a new tab. The tile menu also links to its installation.
- Choose **Set up access** to check a private web app. **Port forwarding** gives a loopback-only command. Verify the kubectl context before using it.
- With write access, choose **Ingress** for a hostname. Choose a certificate or TLS Secret and point DNS to the assigned address.
- For an eligible private K3s Helm app, choose **NodePort** to use a port on the nodes or **LoadBalancer** to request an address from your provider. For K3s ServiceLB, choose an unused **Service port** if another app or the ingress controller already uses the default. The target port stays fixed. Review the proposed Service and who can reach it. A successful dry run checks admission. Your provider still needs to assign the address after confirmation.
- Cluster Desk publishes the verified web port through a separate Service. The chart keeps its private Service and workload. To change the publication, withdraw the separate Service under **Load balancers**, then return to **Apps**.

**Check incoming traffic.** When you open **Set up access**, Cluster Desk checks Kubernetes NetworkPolicies for the ready pods. A warning names a matching policy and the pod’s TCP port. For example, a listener on port 18083 can forward to port 4466. Check rules for 4466 and the source the pod sees, which may be the ingress controller or a forwarding node. Policies combine, so review all policies selecting the pod before changing any rule.

**Allow a source.** If a private web app has a restriction, select **Configure NetworkPolicy**. For an app with a saved address, open the tile’s **Options → Manage access** first.

1. Choose **Client or forwarding IP** for one IPv4 or IPv6 address. A forwarding address can represent multiple clients. Choose **K3s Traefik** for an Ingress served by the default K3s controller. All routes using those controller pods share the allowance.
2. Choose **Review rule**. Verify the namespace, workload, TCP port and source. Expand **NetworkPolicy YAML** for the exact proposed rule. Kubernetes checks admission without saving it.
3. Choose **Apply rule**. Cluster Desk adds a separate ingress policy. Existing rules, the Helm chart and the route stay unchanged. Publish a route separately if needed and test it from the intended client. A warning may remain because other sources are still restricted.
4. To withdraw the exception, return to **Configure NetworkPolicy**, find the source under **Rules added by Cluster Desk**, choose **Remove…** and review **Remove rule**. Check the route again. Another policy could still allow it.

If the check is unavailable, verify list access in the app namespace. If Kubernetes denies the review, ask the cluster administrator to check admission and the scoped create or delete permission. For policies maintained in Git, review the change there. Port forwarding remains available for local testing.

NodePort and LoadBalancer require a ready installation with a matching Helm release, one Deployment or StatefulSet, and a verified Service selector and web port. If the backend changes during review, reopen **Set up access**. For Flux or another external owner, manage publication at its source.

- After checking a web address, choose **Use existing URL** and confirm it. This saves the shortcut for this tab until sign-out. A URL saved here does not grant access or configure networking.
- Choose **Connection details** for client services. Suspended jobs and failed installations open their operation for inspection. **Check access** refreshes details for installations without an access hint.

### Review a possible app update

In the installation namespace, open the operation in **Installed** or **History**. Once its endpoints are ready, choose **Plan update**. Check the cluster, namespace, release and controller. Compare the mounted paths, read-only settings, backup inputs, migration notes, access choices and permissions. The private service is observed separately. A route offered in a new package might never be enabled.

**Check again** rereads the installation and signed package versions. If the controller identity changes or either package is unavailable, verify the installation and catalog before continuing. **Back to installation** or Escape closes the review. This preview cannot apply updates, restore data or remove a guided release. Confirm a tested backup and an isolated restore before considering a migration.

See [signed repositories](registry.md) for the RC39 package specification, offline Git and OCI adapters, publisher grants and key rotation.

Use **Discover** for the controller catalog, **Installed** for loaded viewers,
**Updates** for newer bundled offers and **Repositories** for publisher trust
and signed offline files. [Build a viewer and review its permissions](modules.md).

The `dependencies` array in `POST /api/v1/extensions/review` reports each
signed resource as `allowed`, `denied`, `missing` or `unknown` for the
current all-namespace check. A missing API may indicate a version mismatch
or an interrupted installation. Check the controller plan before adding
anything. Incompatible scope, kind or list support still rejects the
review. Review again after setup to verify API availability and access.

## Infrastructure

Cluster administrators can open **Marketplace → Infrastructure** to inspect
cert-manager, Longhorn, KubeVirt, CDI and Flux. Refresh runs a bounded set
of named Deployment reads and checks matching HelmRelease identities when
Helm annotations are present. No polling or installation runs in the background.
The owner column summarizes controller metadata. It grants no authority to
modify the installation. Unknown ownership, denied access and absent standard
names are distinct outcomes. Check custom namespaces separately.

Availability describes the named Deployment. Check the corresponding workspace
for service, volume or guest health. KubeVirt disk imports use CDI. A missing
CDI deployment does not imply that existing guests have stopped.

## Controller catalog

In **Marketplace**, open a package and select **Review lifecycle**. Refresh the report to read the current conditions. Open the resource module to inspect existing objects with your Kubernetes identity. Enabling or disabling the viewer is independent of the controller lifecycle.

The read-only REST operation is `GET /api/v1/catalog/{package}/plan`. Discovery and live checks use the caller’s permissions. The server exports a manifest for Git review. A separate administrator tool handles standalone changes, either manually or through the opt-in installer below.

When cert-manager appears absent, the plan checks all six CRD names,
the three standard Deployments in `cert-manager` and both admission webhook
configurations by name. The reviewing Kubernetes identity needs `get` for
these checks. A denied read or a leftover resource prevents a fresh install
export. Resolve the existing installation through its owner before retrying.
These checks run only on explicit setup review.

## Changing an installed application

In **Installed**, select a verified viewer to see versions from the trusted
signer. Choose **Upgrade** or **Roll back** and compare the read permissions.
Removing the viewer leaves the controller and its data in place. Apply the
reviewed configuration through the current owner, then refresh and compare
the loaded revision with the proposed revision. **History** filters Activity
to installation requests, verification outcomes and viewer reviews. A reviewed
viewer is not evidence that Git or Helm applied the change.

For cert-manager, open **Discover → cert-manager → Review lifecycle**. The
report probes at most one object per dependent kind using your current access.
Resolve every present or unknown result before controller maintenance. Keep
issuance running while you arrange a migration. Never delete working issuers
or certificates just to enable the controls.

### Supported controller transitions

RC37 supports the exact pinned v1.21.3 and v1.21.2 recipes. Rollback reapplies
the verified older chart with its matching image indexes. It does not restore
data or play arbitrary historical Helm hooks. Review upstream fixes and
schema compatibility before choosing an older version. The older chart is
pinned separately in the source tree, outside the current signed catalog.

- **Flux** supports a [reviewed direct commit](git-integration.md) for a dedicated, unmodified cert-manager declaration. Check the branch and current revision, compare the six pins and type the controller name. Use **Check Flux** to verify the exact applied commit, then refresh the lifecycle report. A subsequent commit can supersede that revision. For other layouts, use the Kustomize fragment when both objects are Ready and the
  source and release match the curated configuration. Append the downloaded
  entries to the owning overlay's patches list. Render with
  `kubectl kustomize PATH` and inspect the diff. Confirm that both the source
  digest and all five image pins change. A stale test or a missing target
  requires another review. Merge through the repository owner, then verify
  both Ready conditions and the actual Helm revision. For removal, inventory
  dependents again and review pruning and retention with the Git owner.
- **Standalone** offers browser maintenance with the private installer, or commands for the administrator tool. Use
  one explicit kubeconfig and context. Run `report` to see the latest ten
  Helm revisions. Verify the revision, marker UID and namespace before
  changing the controller. Older markers without bound identities require
  manual ownership review. Keep both chart archives and their provenance files beside the keyring.
  Download the target with the verified keyring from the setup instructions.

```sh
helm pull oci://quay.io/jetstack/charts/cert-manager --version v1.21.2 \
  --verify --keyring bundle/keyring.gpg --destination bundle
```

For each operation, check the observed release and all three deployments.
A marker in `changing` blocks replay. If Helm completed successfully but the
client disconnected, use `reconcile --expected-revision N` with the resulting
revision, `--approve-cluster-scope`, kubeconfig and context. This verifies the
target release, values, revision, rollouts and admission before updating the
marker. A failed or unexpected Helm revision requires administrator recovery.
Serialize changes through one administrator. External writes between the
final check and Helm execution cannot be made atomic.

### Disposable qualification

On a dedicated Docker host with Helm 3, kubectl, curl, shasum and Python 3,
run `ARCH=arm64 scripts/e2e/marketplace.sh` or use `ARCH=amd64` on x86.
This starts a privileged K3s container on a random loopback port. The script
uses a temporary kubeconfig, checks cluster identity and removes the container
and its volumes on exit. The manual Marketplace qualification workflow runs
the same exercise on native GitHub runners without deployment credentials.

## Trust and offline copies

The binary verifies the Ed25519 signature over the exact bytes of `internal/catalog/curated/index.json` and checks the SHA-256 hashes of the GitOps plan and Helm values. The public key is a preview snapshot trust anchor generated for this build. Rotate it with a reviewed source change when publishing a new signed snapshot. Production publishing requires an independently controlled signing key. The archive used for standalone installation also has the upstream maintainer’s Helm provenance signature.

The index identifies the publisher, license, release, upstream manifest and digest. The cert-manager plan additionally pins the OCI chart, the selected Helm content layer through that OCI digest, and the multi-platform indexes for all five images. The fixed values enable and retain CRDs. Review the controller RBAC, Secrets access, cluster-wide admission webhooks and startup check before installation. The Kubernetes compatibility window is 1.33–1.36. The preview limits placement to schedulable Linux ARM64 and AMD64 nodes. Check taints, storage, quotas and capacity separately.

The embedded snapshot works offline. For a byte-identical mirror, mount the curated directory read-only, set `CLUSTERDESK_CATALOG_DIR` and restart. The server trusts its compiled key, validates once per process and displays the snapshot publication date. A failed signature or digest prevents catalog access. Other modules operate independently. Disconnected installations also need matching chart and image content in an accessible registry mirror.

## Flux ownership

On a new cluster, choose a repository, branch and cluster path. Have its owner authorize bootstrap and provide a scoped deploy credential to the Flux CLI. Follow the [upstream bootstrap procedure](https://fluxcd.io/flux/installation/bootstrap/generic-git-server/). The preview observes the default `flux-system/flux-system` GitRepository and Kustomization. For another layout, inspect the appropriate resources through the GitOps module.

After both objects report Ready at the same revision, review cert-manager. A new installation requires the v1 OCIRepository and v2 HelmRelease APIs, access to the ownership inventory and compatible nodes. Save **Download GitOps manifest** on a review branch under the reconciled repository path. Include the file in the parent kustomization when it has an explicit resource list. Inspect the diff and existing release ownership before merging. The exported names are deterministic. The chart layer selector skips the provenance layer. Refresh the report to follow the HelmRelease and OCIRepository. A stale Ready condition stays in progress.

For an upgrade, change the pin and values through the same owner and review CRD compatibility. To roll back, revert the desired change in Git and inspect reconciliation. Removing a HelmRelease with pruning enabled can uninstall its controllers. Inventory dependents first. Reverting a chart revision cannot restore deleted data or reverse every schema change. [Flux Helm releases](https://fluxcd.io/flux/components/helm/helmreleases/) and [cert-manager installation](https://cert-manager.io/docs/installation/helm/).

## Standalone administrator profile

Use the repository tools with Python 3, kubectl and Helm 3.19. Choose the intended kubeconfig and context explicitly. Prepare the dedicated `cert-manager` namespace for the manual `install` workflow. The following commands use a local working directory named `bundle`.

```sh
mkdir -p bundle
curl -fsSL https://cert-manager.io/public-keys/cert-manager-keyring-2021-09-20-1020CF3C033D4F35BAE1C19E1226061C665DF13E.gpg -o bundle/keyring.gpg
helm pull oci://quay.io/jetstack/charts/cert-manager --version v1.21.3 --verify --keyring bundle/keyring.gpg --destination bundle
```

### Install from Marketplace

The built-in **Certificates** workspace needs the cert-manager controller.
For standalone clusters the administrator can authorize one pinned recipe
through a local Unix socket. This is off by default. The installation uses
the worker's chosen identity, **not** the browser's credentials. Keep the
socket in a private directory accessible only to the worker and the trusted
Cluster Desk process. Access to it grants permission to install the controller.
The worker never accepts chart URLs, flags, commands or credentials from an app.

On a trusted administrator machine, prepare the bundle above and select a
dedicated kubeconfig whose current context is the intended cluster. Set
`CONFIG` to its absolute path and `CONTEXT` to the explicit context name.
Start the worker in the repository root:

```sh
export CLUSTERDESK_INSTALLER_SOCKET="$(mktemp -d)/install.sock"
python3 -B internal/catalog/standalone/lifecycle.py serve \
  --socket "$CLUSTERDESK_INSTALLER_SOCKET" \
  --kubeconfig "${CONFIG:?Select a kubeconfig}" --context "${CONTEXT:?Select a context}" \
  --chart-dir bundle --keyring bundle/keyring.gpg --approve-cluster-scope
```

In a second terminal, set `CLUSTERDESK_INSTALLER_SOCKET` to **the same
absolute socket path** and `CONFIG` to the same kubeconfig. Run the matching
Cluster Desk binary with `-mode local -allow-writes -kubeconfig "$CONFIG"`.
The local proxy uses the file's current context. The server and worker both
check the UID of `kube-system` and the identity and revision of the target
namespace. Changing the worker kubeconfig requires a restart. The two processes
need compatible Unix permissions. A managed deployment requires a separately
provisioned private socket and an all-namespace administrator. The default
chart neither mounts a socket nor grants installer privileges.

1. Open **Marketplace → Discover → cert-manager → Review → Review lifecycle**.
   Check the cluster ID, version, affected resources and namespace. Only an
   eligible standalone plan offers **Install cert-manager**. If Flux owns
   deployment, use the GitOps workflow above.
2. Confirm the cluster-wide effects and type `cert-manager`. Approval expires
   after five minutes. Submission rechecks the live plan before dispatch.
   A missing namespace may be created; it is retained on failure or removal.
3. Follow preflight, Helm and webhook checks. Closing the drawer stops browser
   polling, not the installation. Reopen the review to reconnect. **Open
   Certificates** appears after the worker verifies rollout and webhook
   admission, and Cluster Desk observes the matching release marker and APIs.
   Configure issuers separately. Installing a controller does not load a
   third-party signed viewer or change its trust key.
4. After a timeout, disconnect or restart, inspect Activity, the release
   marker and Helm history before retrying. The live server holds one
   operation at a time. It never automatically resubmits a mutation.
   For controller recovery use the administrator workflow below.
   Stop the worker after use and unset the socket variable on the next
   server start. Never replace a socket while its worker is still running.

For API clients the optional `installation` field of the plan carries a
single-use `review`, `clusterUID` and `expiresAt`. POST the review, `confirmName`
(`cert-manager`) and `approveClusterScope` (`true`) to
`/api/v1/catalog/cert-manager/installation`. A 202 acknowledges dispatch only.
GET the same route and match the returned `id` before displaying status.
For an owned installation, open **Updates** and check the controller version.
Choose **Review upgrade** or **Review rollback**. **Installed** also offers
a removal review when the dependency checks pass. Confirm the exact version,
cluster and release revision. Type `cert-manager` for a version change.
For removal, the worker must have started with the additional
`--approve-controller-removal` flag. Type `remove cert-manager` in the browser.
The worker retains the namespace, CRDs and Helm history. There is no purge
option. Check **History** for the recorded outcome.

A true `maintenanceAvailable` means the console can request a maintenance
review. Add `?action=upgrade`, `?action=rollback` or `?action=remove` to
the plan request. Require a fresh review for that action and send the same
`action` with the typed confirmation and cluster approval. The worker
independently checks its permissions and the live release. An absent
`installation` never authorizes a write.

### Recover interrupted installation history

Run matching versions of the console and worker. To retain history through
restart, configure `CLUSTERDESK_DATABASE` or `CLUSTERDESK_ACTIVITY_FILE` and
reopen the same store with the installer enabled. No private key or kubeconfig
is stored in Activity. The controller marker includes an opaque operation
reference plus the target namespace and marker identities.

When a connection is lost or a console restarts without observing completion,
Cluster Desk checks the named marker with bounded backoff. After the retry
window, **Refresh lifecycle report** can still resolve a late outcome. The
worker does not have to remain online for verification. A matching terminal
marker and ownership checks are required. Success also needs the current
Certificate and Issuer APIs and a positive Helm revision.

Activity retains the original event. Search by its request ID to see the
later **Installation verified after interruption** or **Installation failure
confirmed after interruption** event. A missing, replaced, incompatible or
legacy marker without a matching operation reference cannot resolve history.
Check that release manually. Reconciliation never calls Helm, writes to the
cluster or changes the release owner.

### Manual administrator commands

For an independently reviewed in-cluster dry-run, prepare the isolated `clusterdesk-installer` namespace. Select the API destination IP and port seen by your CNI. Review the generated read-only bindings, bundled public files, network policy and fixed-name Job before submitting the JSON with kubectl. The Job checks hashes, Helm provenance, rendering and the server-connected Helm dry-run. Its two-minute deadline and zero retries bound execution. Inspect its logs and clean up the reviewed objects after use. Enforcement requires a network-policy-capable CNI and an isolated namespace without overlapping egress grants.

```sh
python3 internal/catalog/standalone/job.py --chart-dir bundle --keyring bundle/keyring.gpg \
  --api-ip "$API_IP" --api-port "$API_PORT" --actor "$OPERATOR" > bundle/review.json
```

The opt-in apply command runs as the current kubeconfig identity. It checks platform, existing ownership and artifact provenance, renders the chart, submits Kubernetes server-side dry-runs and records the authenticated actor, chart digest, values digest, phase and release revision in a fixed ConfigMap. The caller needs the chart’s cluster-level permissions, including creating CRDs, admission webhooks and RBAC, plus management of release ConfigMaps in the dedicated namespace. Inspect rendered manifests with `helm template` using the pinned values before granting permissions. Helm tracks this profile with the ConfigMap driver.

For Marketplace setup use `ensure` instead of `install` below. With no
controller present, `ensure` uses the same pinned chart and may create the
dedicated namespace after verifying the chart. The namespace is retained
even if a later dry-run or install fails. A complete external installation
with all six v1 APIs is checked using the standard deployment names and
dry-run Issuer. A healthy installation is reused without writing a marker
or changing its owner. Incomplete APIs, custom deployment names, unhealthy
controllers or denied reads require review by the current owner. For a
matching standalone marker, the normal Helm revision checks apply.

```sh
tool=internal/catalog/standalone/lifecycle.py
python3 "$tool" report --kubeconfig "$CONFIG" --context "$CONTEXT"
python3 "$tool" install --kubeconfig "$CONFIG" --context "$CONTEXT" \
  --chart-dir bundle --keyring bundle/keyring.gpg --approve-cluster-scope
```

Check a disposable self-signed Certificate for Ready after installation. The CLI waits for the Helm hook and Deployments and exercises webhook admission with a server-dry-run Issuer. For an interruption, rerun the report and inspect `HELM_DRIVER=configmap helm history cert-manager -n cert-manager` against the same cluster. A repeat install checks an existing matching release and repairs a stale marker after successful health checks. If the installer stopped before creating its Helm release, confirm the original process has exited. Repeat the approved install with `--resume-interrupted`. It checks the cluster again and updates the marker with a Kubernetes resource-version precondition. A failed or pending Helm release needs operator review. Inspect the webhook Deployment, endpoints, startup Job and Helm history. Restore the reviewed release under the same name before retrying. Preserve the marker and release records while investigating.

The report counts all six cert-manager resource kinds. Stop new issuance and concurrent writers before removal. The separately approved removal checks ownership, CRD retention annotations and current dependents, then retains the namespace, CRDs, issued Secrets, marker and Helm history. Reinstalling over retained CRDs requires owner review.

```sh
python3 "$tool" remove --kubeconfig "$CONFIG" --context "$CONTEXT" \
  --expected-revision "${REVISION:?Use the reviewed Helm revision}" --approve-cluster-scope --approve-controller-removal
```

## Validation

On 3 December 2026 a disposable ARM64 K3s 1.34.13 cluster installed the verified v1.21.2 chart and issued a self-signed Certificate. Helm upgraded it to v1.21.3 with the curated values. Scaling the webhook to zero caused admission to fail. Restoring it allowed a second Certificate to become Ready. The live retention test observed external ownership and live Certificates. Reproduce that check with `CLUSTERDESK_CERT_TEST_PROXY=http://127.0.0.1:PORT go test ./internal/catalog -run TestDisposableCertificateRetention` against a disposable authenticated kubectl proxy.


The restricted preview Job completed a server-connected Helm dry-run in a second disposable ARM64 K3s cluster. Its log confirmed the upstream signer fingerprint and the pinned chart archive hash. Run `python3 -B -m unittest discover -s internal/catalog/standalone` for local recovery and retention checks. Run `go test -race ./internal/catalog` for signature, ownership, compatibility and reconciliation tests.

In the same second cluster, interrupting the installer after marker creation left the operation in progress. Explicit resume repeated the ownership and admission checks and installed revision 1. Repeating the install verified the workloads and webhook at revision 1. A live self-signed Certificate blocked removal before Helm ran.

After removing only the test Certificate and Issuer, the separately approved uninstall completed. The six CRDs remained, the issued TLS Secret still existed and the report showed an uninstalled Helm revision with a retained marker. These results cover an interruption before Helm persisted a release.

A separate ARM64 K3s rehearsal interrupted the installer **after** Helm persisted revision 1. A zero-pod quota in the disposable cert-manager namespace kept the rollout pending. The operator stopped the installer process group after the webhook Deployment appeared. The report showed an `installing` marker and a `pending-install` release. Both a normal retry and an explicit resume requested manual review. The revision and marker stayed intact. After verifying that all dependent resource counts were zero, the operator removed the disposable release with Helm and retained history. The report showed `uninstalled`, the original marker and retained CRDs. The disposable cluster was then removed. For a real interruption, review the marker, Helm history, installed resources and dependents together before choosing recovery.

### Flux acceptance on ARM64

After recording retention, the test removed its own disposable CRDs and release records so the same K3s server could host a fresh Flux installation. Flux v2.10.1 bootstrapped the source, Kustomize and Helm controllers against a throwaway local Git repository. The repository address in the bootstrap commit was adjusted for the container host gateway. The marketplace observed matching Ready source and Kustomization revisions.

The test saved the REST-exported manifest on a local review branch and merged it. Flux fetched the pinned OCI digest. The report advanced from progressing to Ready at Helm revision `1.21.3+e482675aec32`. With the certificate module disabled, its API returned HTTP 404 and a new disposable Certificate reached Ready. Reverting the Git change removed the HelmRelease, retained the Certificate CRD and reconciled both Flux resources to the revert revision. Repeating official bootstrap reported up-to-date manifests and three healthy controllers.

This run covered a local Git remote and the default Flux object names. Repository publication, PR creation and credentials remain under operator control. Native AMD64 marketplace controller qualification remains open.

## First-party administration packages

The certificate workspace is a separate JavaScript and CSS package. Open
**Infrastructure → Workspace** and select the bundled manifest link.
The manifest lists the shell interface version, entry point, byte sizes and
SHA-384 integrity values. The build pins these values in the shell. The
browser fetches the files only when opening the administration workspace.
A missing or modified package leaves the rest of the console available.

Run `npm run package:workspace -- cert-manager` in `web` to build it
independently under `dist-packages/workspaces`. Compare the manifest with
the release before serving those files. Production ships matching copies
in the verified image for offline use. A trusted signed update can override the bundled version. The host exposes shared React, navigation and namespace
contexts only to the compiled first-party entry points. These packages run
with the authority of the signed-in user. Never load arbitrary publisher
JavaScript. Third-party viewers continue through the declarative SDK.

The controller lifecycle and Kubernetes permissions stay independent of
workspace delivery. Opening Certificates does not adopt an existing release.
Use the reviewed controller workflow above for changes.

## Longhorn storage lifecycle

Open **Infrastructure → Longhorn → Review lifecycle**. The manager and CSI
rollouts are checked separately from the driver deployer. A one-object
metadata check detects volumes, replicas, backups, backing images, volume
attachments and recurring jobs. Denied reads must be resolved before
maintenance. Check PVs, snapshots and external backup targets separately.

For a new test cluster, confirm prerequisites, then select Flux or standalone
delivery. The opt-in profile keeps the existing default StorageClass and
uses one replica. It provides no redundancy. Review disk paths and free
space, node iSCSI support, mount propagation, privileged workloads and NFS
requirements before applying. Flux references a chart version. Independently
verify the source and digest before merging. For standalone Helm, verify
the archive hash as shown in the review.

For an existing 1.12.0 release, compare the actual chart version with the
manager image. The Flux version document is a strategic merge patch for the
existing release, never a replacement manifest. Review the existing values,
backup health, volume robustness, engine compatibility and upstream upgrade
instructions. Check the new rollout, mount a disposable claim and verify
data before migrating engines. Do not perform an automatic Helm downgrade.

Controller removal is deliberately owner-operated. Resolve storage blockers,
protect all data, then use the [upstream removal procedure](https://longhorn.io/docs/1.12.1/deploy/uninstall/).
The Longhorn workspace can be rebuilt with `npm run package:workspace -- longhorn`.

## KubeVirt and CDI

**Infrastructure → Review lifecycle** distinguishes node architecture,
readiness, KubeVirt schedulability, advertised KVM and CPU Manager labels.
These are placement hints. Node taints, resource requests, firmware and
accelerator availability still determine whether a specific guest can run.
A partial or denied inventory blocks the new-install handoff.

The KubeVirt plan checks virt-handler and existing operators, VMs, instances
and disk import resources. The CDI plan checks CDI declarations, DataVolumes,
DataImportCrons and the upload proxy. Inspect retained claims independently.
The standard installation review references KubeVirt v1.9.1 and CDI v1.66.1.
The generated download commands verify the upstream operator and custom
resource files against fixed SHA-256 digests. Verify compatibility with
the Kubernetes version and installed extensions. Apply the operator and
wait for API establishment before reviewing the custom resource separately.
Reconcile CDI before offering image imports. Keep Flux changes in Git.
Never use the fresh installation manifests to replace an existing deployment.

Build with `npm run package:workspace -- kubevirt` or
`npm run package:workspace -- cdi` from the web directory. The VM
workspace, creation and pools use the KubeVirt package. The CDI package
delivers import, upload, blank disk, attachment and disk management
controls. Host integration retains navigation, task tracking and identity.

## Independent workspace releases

In **Marketplace → Infrastructure**, choose **Workspace** beside cert-manager,
Longhorn, KubeVirt or CDI. A write-enabled local operator or cluster-wide
administrator can manage these four interfaces. The controller, its data,
Kubernetes permissions, Go APIs and Flux ownership stay unchanged. Workspace
visibility is not an access control. Direct routes may still show the shell
and explain that a component is unavailable.

- **Disable** retains the package for **Enable**. **Remove** deletes any
  installed update and hides the workspace. **Restore bundled version**
  returns to the copy in the running image, including after a failed update.
- To install after removal or upgrade an active workspace, choose a signed
  file. Check its version and publisher fingerprint before confirming.
  Reload other open tabs. Already running scripts remain active until reload.
- An update must be newer than the bundled and active versions. Pin the
  publisher key separately from the signed viewer registry. Without the key,
  bundled controls still work and external installs are unavailable. Changing
  the key blocks previously signed packages until restored or replaced.
- Local installation state is in the Desk database. Use a persistent volume
  to keep it across restarts. Portable backups intentionally exclude executable
  packages and their overrides. Keep signed files separately for recovery.
  Before rolling back to RC51 restore the bundled versions. RC51 ignores
  overrides and returning to RC52 reads the local records again.

### Publish a workspace

Only trust an operator with authority to deploy the whole console. Code
executes with the current user's browser access. Use an offline Ed25519
private key and an independently verified public key. In a reviewed checkout
with the web dependencies installed, run the following from the web directory.

```sh
node scripts/sign-workspace.mjs longhorn 1.5.1 /secure/workspace.pem longhorn.desk
```

The signer prints the public key and SHA-256 fingerprint. Pin the raw public
key in Helm values using the existing environment list, preserving other
entries. Apply the change through the deployment owner. Keep private keys
outside Git and the application. The following placeholder must be replaced.

```yaml
env:
  - name: CLUSTERDESK_WORKSPACE_KEY
    value: "<base64 of the 32-byte Ed25519 public key>"
```

One pinned key covers all four host ABI 2 entry points. A package contains
at most 1 MiB of JavaScript and CSS combined. Test every exported component
against the target shell before signing. ABI and signature checks cannot
prove behavioural compatibility. A shell upgrade keeps installed overrides,
so review those versions before upgrading. The server validates the signed
payload during review, activation and asset reads. The browser checks
SHA-384 integrity on each loaded asset. Changes use revision checks and
are recorded in Activity. The UI reloads after applying a change.

### Automated publisher (RC53)

[Publish signed workspaces](../.github/workflows/workspaces.yml) runs on
main pushes affecting the web application or publisher and on manual dispatch
from main. It waits for a passing main push verification of the same commit.
The build job has no signing access. A separate environment job uses Node
built-ins to check the four manifests and sign the exact package bytes. Only
the publication job has release write permission. It checks every signature
and compares the downloaded draft assets before publishing a prerelease.

Use the GitHub release named **Marketplace workspaces**. Download the
matching `.desk` file and check its SHA-256 against `index.json`. The
signed payload binds the source commit, host ABI, package ID, version and
code. The index can be regenerated from these files. For example, run
`node scripts/workspace-release.mjs verify 1 "$(git rev-parse HEAD)"`
from the web directory at the source commit with the five assets in
`signed/`. Replace 1 with the workflow run number. Versions append the run
number to the host release candidate. A new dispatch gets a new number.
Published versions are immutable by convention. Never replace an existing tag.

The first-party pin is [workspace-publisher.pub](../web/workspace-publisher.pub).
Verify its fingerprint independently before enrolling a deployment. Never
download a key from an unverified release. The signing environment
`workspace-publisher` allows the main branch only. Store the Ed25519 PKCS#8
PEM in its `WORKSPACE_SIGNING_KEY` Actions secret. Protect write access to
main and review workflow and signer changes as console code. Forks need
their own key and pin. To rotate, restore bundled versions, replace the
environment secret and reviewed pin together, then update deployment values
and verify a new package before installing it. GitHub secrets cannot be
exported. Loss of the signing secret requires rotation without an offline copy.

### Online updates and rollback (RC54)

Open **Marketplace → Updates → Check for updates** as a cluster administrator.
This checks the 20 most recent public Cluster Desk GitHub releases on demand.
The server caches release metadata for two minutes. No scheduled poll runs
on a small node. Only newer signed-workspace candidates in the running
release candidate series are listed for active workspaces. Disabled or
removed workspaces stay inactive. The release notes come from GitHub and
are informational.

Choose **Review update** to fetch one package. The server verifies the
SHA-256 digest and pinned Ed25519 signature, host ABI, package ID, version
and source commit. **Apply update** downloads and checks the exact reviewed
package again and rejects stale local revisions. The browser reloads after
success. Other tabs need a reload. The server needs outbound HTTPS to
api.github.com, github.com and release-assets.githubusercontent.com. No
repository credential is sent. Offline installations can continue using
signed files through **Infrastructure → Workspace**.

After replacing a signed update, choose **Infrastructure → Workspace → Roll
back** for the previous signed build from this series. The server keeps
one previous signed package in the local Desk database and revalidates it
against the current key before rollback. Rollback consumes that copy.
Choose **Restore bundled version** for the original image copy. Removing
a workspace or restoring the bundle clears its saved update history.
These actions affect the administration interface only.
