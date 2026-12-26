# Install Cluster Desk alongside KubeVirt Manager

Use a separate namespace and Helm release. One replica can manage both architectures. Kubernetes holds workload state. Cluster Desk supports [persistent application settings, tasks and encrypted backups](application-storage.md). Existing managed Activity claims are migrated automatically. New installations can enable a retained claim with `persistence.enabled`. Without a claim, application records are temporary. Sessions and console tickets remain process-local. Use one replica.

See [S3 and MinIO backups](s3-backups.md) for the optional destination, Secret format, permissions and recovery checks.

Back up the existing claim before upgrading. Keep the matching recovery key separately from downloaded archives.

For password-based administration with the chart, see [managed ingress](managed-ingress.md). The optional claim persists profiles, Activity, power tasks and backup settings across restarts.

Review the [operations guide](operations.md) before an upgrade. It covers readiness, signed release verification, persistent history and rollback.

For reviewed namespace policy changes and optional node scheduling, follow the [operations installation order](cluster-operations.md#managed-installation). Install and verify the admission bindings before granting write access. The old workload restart and rollback actions require [client migration](rollouts.md#api-migration).

For optional Flux reconciliation, Loki and Prometheus, follow the [delivery and observability installation order](observability.md). Install and verify admission protections before granting patch access.

Before upgrading an installation with external modules, configure the separate signing key and migrate any unsigned packages. [Viewer migration and recovery](modules.md#before-upgrading)

## Install the evaluation release

To enable [DNS management](dns.md), enroll each destination in `dns.destinations`. The default is empty. Review permissions and installation prerequisites before selecting a write mode.

Download both [release files](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.64). The values file selects the verified multi-architecture GHCR image by digest. Omitting it selects the development image. Check your Kubernetes context before installing.

```sh
set -eu
repo=zoom-jaredallen/cluster-desk
tag=v1.5.0-rc.64
gh release download "$tag" --repo "$repo" \
  --pattern 'cluster-desk-1.5.0-rc.64.tgz' --pattern 'cluster-desk-values.yaml'
shasum -a 256 -c <<'SUMS'
49aeedaeba00d6427bec6e66f0706ebd73fcca337710a9ce2e486ca7ec708297  cluster-desk-1.5.0-rc.64.tgz
3869e3b01ac14d7d5f2c82424420b5d5a04a6c6cf27e821f94113846b2beef1c  cluster-desk-values.yaml
SUMS
kubectl config current-context
helm upgrade --install cluster-desk ./cluster-desk-1.5.0-rc.64.tgz \
  --namespace cluster-desk --create-namespace --values cluster-desk-values.yaml \
  --atomic --wait --timeout 3m
kubectl -n cluster-desk rollout status deployment/cluster-desk
```

GitHub provenance covers the image index, both offline archives, the chart and the pinned values. Verify each downloaded file with `gh attestation verify FILE --repo "$repo" --source-ref "refs/tags/$tag" --signer-workflow "$repo/.github/workflows/verify.yml"`.

## Quickstart on one node

For a single lab node, such as a Raspberry Pi 5 running K3s with its bundled Traefik, one value sets everything up. Use the release files from the previous section and choose the host name your browser will use.

```sh
helm upgrade --install cluster-desk ./cluster-desk-1.5.0-rc.64.tgz \
  --namespace cluster-desk --create-namespace --values cluster-desk-values.yaml \
  --set quickstart.host=pi5.local --wait --timeout 5m
```

The install output prints the address, `https://pi5.local`. Open it to create the administrator account. No code is needed. By default Traefik serves its default certificate. Verify that the certificate is trusted for the host before signing in.

`quickstart.host` turns on:

- built-in accounts, writes and a retained 1 GiB claim
- an Ingress for the host on Traefik's HTTPS entry point only, and a NetworkPolicy peer for K3s Traefik (`quickstart.ingressPeer`)
- **a ClusterRoleBinding to `cluster-admin` for the release service account.** Every Cluster Desk administrator can change anything in the cluster. Use the [managed profiles](managed-ingress.md) instead when that is too broad.

The host must resolve to the node. A `.local` name needs mDNS on the node, for example `avahi-daemon`. Otherwise use a DNS name or a hosts file entry.

**Account setup**

- **Whoever opens the address first creates the administrator, and so controls the cluster.** Install on a network you trust, and open the page straight after the install.
- Setup stays open for 30 minutes after each start of the pod, and only while no account exists. Once the first account exists, setup closes for good; later restarts do not reopen it.
- If the 30 minutes pass first, the page says so. Restart the node, or run `kubectl -n cluster-desk rollout restart deploy/cluster-desk`, then open the address again.
- `/clusterdesk setup-code` still issues a one-time link at any time, for example to finish setup without restarting: `kubectl -n cluster-desk exec deploy/cluster-desk -- /clusterdesk setup-code`.
- Installs without `quickstart.host` keep requiring a setup code. Only quickstart sets `CLUSTERDESK_OPEN_SETUP`.

`helm uninstall` keeps the claim, so the accounts survive a reinstall. Delete the `cluster-desk-data` claim for a fresh start.

### Retain an existing ingress certificate

From RC86, set `quickstart.tlsSecretName` to the name of an existing `kubernetes.io/tls` Secret in the release namespace that covers `quickstart.host`. Helm renders the name in the Ingress only. Leave `tls.secretName` empty because it enables HTTPS inside the pod and is incompatible with quickstart. The chart never creates or reads the certificate.

If the Ingress was patched by hand, capture its reference **before the first upgrade**. Check the cluster context, host and namespace. For a release and namespace both named `cluster-desk`, use the verified new chart and matching image digest.

```sh
kubectl config current-context
kubectl -n cluster-desk get ingress cluster-desk
tls_name=$(kubectl -n cluster-desk get ingress cluster-desk -o jsonpath='{.spec.tls[0].secretName}')
test -n "$tls_name" && helm upgrade cluster-desk "$chart" -n cluster-desk --reuse-values \
  --set-string quickstart.tlsSecretName="$tls_name" --set-string image.digest="$digest" --wait
kubectl -n cluster-desk get ingress cluster-desk -o jsonpath='{.spec.tls[0].secretName}'
```

Confirm the reference matches and verify HTTPS in the browser. Subsequent upgrades can reuse these values. For GitOps, store the Secret name in the release values. An empty name selects the controller default.

Before rolling back, check `helm history`. A revision with the same configured name restores it automatically. RC85 and earlier omit this field. After rollback to an older chart, restore the saved reference on the verified Ingress and recheck HTTPS before signing in.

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

Port forwarding provides transport only. The cluster API accepts a caller's Kubernetes bearer identity. Browser sign-in needs [OIDC](oidc.md) or [built-in accounts](managed-ingress.md#built-in-accounts). Until configured, use the [local profile](../README.md#run-locally) for interactive access with your kubeconfig. Keep administrative kubeconfigs off the server.

For shared browser access, arrange an HTTPS hostname and a trusted issuer and audience accepted by Kubernetes. Register the callback, store client credentials in a namespace Secret, and reference it with `envSecretName`. Configure the public URL, issuer and client ID. Allow just the ingress controller through `networkPolicy.allowedPeers`. Verify namespace permissions with a viewer before considering writes. Enabling writes also enables console input for authorized callers. Review [migration limitations](validation.md) first.

## Restrict outbound traffic

The bundled policy limits ingress by default. To isolate outbound traffic, enable `networkPolicy.egress.enabled` and supply Kubernetes NetworkPolicy rules with explicit destinations and ports. With no rules the policy permits no outbound connections. Other policies selecting the same pods can still grant access. Use a network plugin that enforces egress policies.

This example uses a documentation address. Replace it with the API destination and port observed by your network plugin. Check the DNS selectors against your cluster. Include every required connection before enabling the policy, including any OIDC issuer, registry, Git host, DNS provider, monitoring service or backup endpoint. A standard NetworkPolicy cannot select a destination by hostname.

```yaml
networkPolicy:
  enabled: true
  egress:
    enabled: true
    rules:
      - to:
          - namespaceSelector:
              matchLabels:
                kubernetes.io/metadata.name: kube-system
            podSelector:
              matchLabels:
                k8s-app: kube-dns
        ports:
          - {protocol: UDP, port: 53}
          - {protocol: TCP, port: 53}
      - to:
          - ipBlock: {cidr: 192.0.2.10/32}
        ports:
          - {protocol: TCP, port: 6443}
```

Render the chart and test DNS, API reads, sign-in and each enabled integration in isolation. Verify that an unlisted test destination is blocked. To roll back the outbound policy, clear its rules and disable egress in the same release change. Keep the ingress policy enabled.

## Upgrade or remove

Keep additional settings in a separate values file and pass it last during upgrades. Retain your pinned image and chart for rollback. Use `helm history cluster-desk -n cluster-desk` and, after a subsequent upgrade, `helm rollback cluster-desk REVISION -n cluster-desk --wait`. To remove the application, use `helm uninstall cluster-desk -n cluster-desk --wait`. This leaves the namespace and managed VMs intact.

For Flux Git sources using `reconcileStrategy: Revision`, this chart normalizes the revision suffix for Kubernetes labels.

If adopting Flux, give a single HelmRelease ownership of the same release and namespace. Carry forward the pinned image and access settings. Avoid parallel upgrades by hand once Flux reconciles it.

## Optional trusted ingress viewer

**Deprecated.** Use [built-in accounts](managed-ingress.md#built-in-accounts) with a `viewer` account instead.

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


## Scheduled security group verification

The [verification settings](security-groups.md#managed-verification-schedules) enable an optional CronJob, dedicated identity and named report ConfigMap. Supply trusted measurements or pin an application runner. Install the schedule before pinning fixture observations because its own NetworkPolicy can change the observed policy revision. Only primary masquerade interfaces are eligible. See the [secondary provider upgrade guide](security-groups.md#upgrade-from-the-experimental-secondary-provider).

## Optional storage integration

Enable Workloads or Disks for the storage workspace. Review [storage access](storage.md), [snapshot requirements](storage-recovery.md), [Longhorn compatibility](longhorn.md) and the [unbound example roles](../examples/managed/storage-roles.yaml). The chart settings grant no RBAC. Cluster-wide reads can expose other namespaces and infrastructure metadata. Use a trusted administration deployment for that scope.

Leave `storage.clusterAdministration` disabled unless this installation should manage non-default classes and change eligible PVs to Retain. Grant only the required verbs and enforce allowed fields through admission where cluster writes are enabled. Kubernetes RBAC alone cannot constrain a patch to one field. Removing grants or rolling the chart back leaves persisted storage changes in place.

For optional Longhorn history, set `storage.prometheusURL` to a trusted, network-reachable Prometheus endpoint without credentials. Restrict egress to that service. The console issues bounded queries on demand. Clear this value to disable history. No storage controller, backup target or metrics server is installed by the chart.

See [Helm applications](helm-applications.md) for Marketplace prerequisites and release management.
