# Marketplace

Use **Resource viewers** to review signed packages, compare read permissions and export install, upgrade, rollback or removal changes for Flux. [Signed viewer guide](modules.md)

## Controller catalog

In **Marketplace**, open a package and select **Review lifecycle**. Refresh the report to read the current conditions. Open the resource module to inspect existing objects with your Kubernetes identity. Enabling or disabling the viewer is independent of the controller lifecycle.

The read-only REST operation is `GET /api/v1/catalog/{package}/plan`. Discovery and live checks use the caller’s permissions. The server exports a manifest for Git review. A separately invoked administrator tool handles standalone changes.

## Trust and offline copies

The binary verifies the Ed25519 signature over the exact bytes of `internal/catalog/curated/index.json` and checks the SHA-256 hashes of the GitOps plan and Helm values. The public key is a preview snapshot trust anchor generated for this build. Rotate it with a reviewed source change when publishing a new signed snapshot. Production publishing requires an independently controlled signing key. The archive used for standalone installation also has the upstream maintainer’s Helm provenance signature.

The index identifies the publisher, license, release, upstream manifest and digest. The cert-manager plan additionally pins the OCI chart, the selected Helm content layer through that OCI digest, and the multi-platform indexes for all five images. The fixed values enable and retain CRDs. Review the controller RBAC, Secrets access, cluster-wide admission webhooks and startup check before installation. The Kubernetes compatibility window is 1.33–1.36. The preview limits placement to schedulable Linux ARM64 and AMD64 nodes. Check taints, storage, quotas and capacity separately.

The embedded snapshot works offline. For a byte-identical mirror, mount the curated directory read-only, set `CLUSTERDESK_CATALOG_DIR` and restart. The server trusts its compiled key, validates once per process and displays the snapshot publication date. A failed signature or digest prevents catalog access. Other modules operate independently. Disconnected installations also need matching chart and image content in an accessible registry mirror.

## Flux ownership

On a new cluster, choose a repository, branch and cluster path. Have its owner authorize bootstrap and provide a scoped deploy credential to the Flux CLI. Follow the [upstream bootstrap procedure](https://fluxcd.io/flux/installation/bootstrap/generic-git-server/). The preview observes the default `flux-system/flux-system` GitRepository and Kustomization. For another layout, inspect the appropriate resources through the GitOps module.

After both objects report Ready at the same revision, review cert-manager. A new installation requires the v1 OCIRepository and v2 HelmRelease APIs, access to the ownership inventory and compatible nodes. Save **Download GitOps manifest** on a review branch under the reconciled repository path. Include the file in the parent kustomization when it has an explicit resource list. Inspect the diff and existing release ownership before merging. The exported names are deterministic. The chart layer selector skips the provenance layer. Refresh the report to follow the HelmRelease and OCIRepository. A stale Ready condition stays in progress.

For an upgrade, change the pin and values through the same owner and review CRD compatibility. To roll back, revert the desired change in Git and inspect reconciliation. Removing a HelmRelease with pruning enabled can uninstall its controllers. Inventory dependents first. Reverting a chart revision cannot restore deleted data or reverse every schema change. [Flux Helm releases](https://fluxcd.io/flux/components/helm/helmreleases/) and [cert-manager installation](https://cert-manager.io/docs/installation/helm/).

## Standalone administrator profile

Use the repository tools with Python 3, kubectl and Helm 3.19. The browser has no direct install endpoint. Choose the intended kubeconfig and context explicitly. Prepare the dedicated `cert-manager` namespace. The following commands use a local working directory named `bundle`.

```sh
mkdir -p bundle
curl -fsSL https://cert-manager.io/public-keys/cert-manager-keyring-2021-09-20-1020CF3C033D4F35BAE1C19E1226061C665DF13E.gpg -o bundle/keyring.gpg
helm pull oci://quay.io/jetstack/charts/cert-manager --version v1.21.3 --verify --keyring bundle/keyring.gpg --destination bundle
```

For an independently reviewed in-cluster dry-run, prepare the isolated `clusterdesk-installer` namespace. Select the API destination IP and port seen by your CNI. Review the generated read-only bindings, bundled public files, network policy and fixed-name Job before submitting the JSON with kubectl. The Job checks hashes, Helm provenance, rendering and the server-connected Helm dry-run. Its two-minute deadline and zero retries bound execution. Inspect its logs and clean up the reviewed objects after use. Enforcement requires a network-policy-capable CNI and an isolated namespace without overlapping egress grants.

```sh
python3 internal/catalog/standalone/job.py --chart-dir bundle --keyring bundle/keyring.gpg \
  --api-ip "$API_IP" --api-port "$API_PORT" --actor "$OPERATOR" > bundle/review.json
```

The opt-in apply command runs as the current kubeconfig identity. It checks platform, existing ownership and artifact provenance, renders the chart, submits Kubernetes server-side dry-runs and records the authenticated actor, chart digest, values digest, phase and release revision in a fixed ConfigMap. The caller needs the chart’s cluster-level permissions, including creating CRDs, admission webhooks and RBAC, plus management of release ConfigMaps in the dedicated namespace. Inspect rendered manifests with `helm template` using the pinned values before granting permissions. Helm tracks this profile with the ConfigMap driver.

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
  --approve-cluster-scope --approve-controller-removal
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
