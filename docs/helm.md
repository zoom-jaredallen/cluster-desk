# Install Cluster Desk alongside KubeVirt Manager

Use a separate namespace and Helm release. One replica can manage both architectures. The Deployment survives pod replacement. Kubernetes holds VM and disk state, so the application needs no persistent volume. Browser sessions end on restart. Keep one replica while sessions are held in memory.

For password-based administration with the 0.5 chart, see [managed ingress](managed-ingress.md). An optional claim persists activity across restarts.

## Install the evaluation release

Download both [release files](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v0.4.0-rc.1). The values file selects the verified multi-architecture GHCR image by digest. Omitting it selects the development image. Check your Kubernetes context before installing.

```sh
set -eu
repo=zoom-jaredallen/cluster-desk
tag=v0.4.0-rc.1
gh release download "$tag" --repo "$repo" \
  --pattern 'cluster-desk-0.4.0-rc.1.tgz' --pattern 'cluster-desk-values.yaml'
shasum -a 256 -c <<'SUMS'
f7857c6f213b931b5d02934a0b1a491726a20c0e8fc48f692647e73f70e980ca  cluster-desk-0.4.0-rc.1.tgz
932a9274705e762a4df318746a2fc5438bd960e56acc66b80be53b6759e60386  cluster-desk-values.yaml
SUMS
kubectl config current-context
helm upgrade --install cluster-desk ./cluster-desk-0.4.0-rc.1.tgz \
  --namespace cluster-desk --create-namespace --values cluster-desk-values.yaml \
  --atomic --wait --timeout 3m
kubectl -n cluster-desk rollout status deployment/cluster-desk
```

The preview chart was packaged locally from the unchanged tag after the image release. The two checksums above cover the separately added Helm files. GitHub provenance for this tag covers the image index and offline archives. Future matching tags package and attest the chart and values in the `helm-distribution` Actions artifact. Release maintainers should attach both files to the corresponding release.

## Access and identity

The evaluation profile creates a ClusterIP service, denies incoming pod traffic by NetworkPolicy on enforcing clusters, and leaves writes disabled. The pod service account has no application role binding. The chart creates no public route, DNS record or cluster-wide role.

```sh
kubectl -n cluster-desk port-forward --address 127.0.0.1 svc/cluster-desk 18080:8080
```

From a second terminal, expect HTTP 200 for health and 401 for anonymous inventory.

```sh
curl -fsS http://127.0.0.1:18080/healthz
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:18080/api/v1/inventory
```

Port forwarding provides transport only. The cluster API accepts a caller's Kubernetes bearer identity. Browser sign-in needs [OIDC](oidc.md). Until configured, use the [local profile](../README.md#run-locally) for interactive access with your kubeconfig. Keep administrative kubeconfigs off the server.

For shared browser access, arrange an HTTPS hostname and a trusted issuer and audience accepted by Kubernetes. Register the callback, store client credentials in a namespace Secret, and reference it with `envSecretName`. Configure the public URL, issuer and client ID. Allow just the ingress controller through `networkPolicy.allowedPeers`. Verify namespace permissions with a viewer before considering writes. Enabling writes also enables console input for authorized callers. Review [migration limitations](validation.md) first.

## Upgrade or remove

Keep additional settings in a separate values file and pass it last during upgrades. Retain your pinned image and chart for rollback. Use `helm history cluster-desk -n cluster-desk` and, after a subsequent upgrade, `helm rollback cluster-desk REVISION -n cluster-desk --wait`. To remove the application, use `helm uninstall cluster-desk -n cluster-desk --wait`. This leaves the namespace and managed VMs intact.

For Flux Git sources using `reconcileStrategy: Revision`, use the corrected chart on main or a subsequent release containing the label fix. The original 0.4.0-rc.1 chart cannot render the Git revision suffix as a Kubernetes label. The corrected template converts the SemVer plus sign to an underscore for labels. The image digest stays unchanged.

If adopting Flux, give a single HelmRelease ownership of the same release and namespace. Carry forward the pinned image and access settings. Avoid parallel upgrades by hand once Flux reconciles it.

## Optional trusted ingress viewer

Starting with 0.4.0-rc.2, set `proxyViewerUser` only for a private, single-operator
installation behind an authenticating proxy. Set `CLUSTERDESK_PUBLIC_URL` to
the exact HTTPS origin. Configure Traefik BasicAuth on every route, set
`headerField: X-ClusterDesk-User` and `removeHeader: true`. Traefik verifies
the password and supplies the authenticated username. Use a sealed or externally
managed password Secret. Browsers may cache Basic credentials until closed.

**The ingress is the authentication boundary.** The app trusts the username
header from that proxy. Require enforced NetworkPolicy, select only the trusted
controller by namespace and pod labels, and restrict access to the nodes,
host networking, pod forwarding and service proxying. Do not expose the backend
directly or allow alternate routes. Use the default caller-authenticated profile
when these assumptions do not hold.

The viewer projects a rotating Kubernetes service account token. Bind only the
inventory reads needed by that release. The chart creates no role bindings.
All viewer reads share that identity. The backend rejects writes and the chart
refuses `allowWrites` in this profile. Console input and uploads remain disabled.
The default cluster profile still requires each caller’s Kubernetes identity
and mounts no workload token.
