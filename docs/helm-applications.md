# Helm applications

Open **Marketplace → Discover**. Use the search field or filter by category and architecture. The illustrated **Applications** tile shows the full signed directory. The website link opens the project’s site. Select **Install** to inspect the package and chart, then **Configure** to check settings. Installation requires a separate review and confirmation.

Setup proposes the chart namespace or the lowercase application ID. You can start from **All namespaces**. Keep the proposed namespace for the private lab catalog, choose the designated bound volumes when prompted and review the access and storage changes. A pending listing explains which check is outstanding.

Operators can read about [signed listings and local icons](development/marketplace-presentation.md). A missing signed catalog leaves the app shelf empty. Check the repository configuration and publisher trust before retrying.

## Legacy Cluster Desk charts

The following instructions apply to existing legacy releases and saved management links. NGINX, Pi-hole and Home Assistant no longer appear as built-in offers on Discover.

The charts are maintained by Cluster Desk. They use
pinned upstream image indexes for ARM64 and AMD64. Chart versions describe
the deployment templates. Version 1.1.0 adds a five-minute startup probe
to the readiness check in 1.0.0. Both versions use the same image per app.

| Package | Prepare before review | Service |
| --- | --- | --- |
| NGINX | Choose a release name beginning with `desk-` | HTTP 80, private by default. A load balancer can expose the welcome page externally. |
| Pi-hole | Dedicated filesystem PVC and existing Secret with a non-empty `password` key | DNS 53 over UDP and TCP, web 80. Cluster only, no DHCP or host networking. |
| Home Assistant | Dedicated filesystem PVC for /config | HTTP 8123. Cluster only. Use a private connection to finish onboarding promptly. LAN discovery and host devices are outside this profile. |

Use a trusted namespace. A ClusterIP can be reachable from other namespaces.
Restrict access with network policy as needed. The Pod receives no service
account token. Neither chart installation nor removal grants the app RBAC.
Requests reserve scheduling capacity. They do not limit memory or CPU.
The installer checks claim identity and Secret metadata. It cannot verify
the password key or prove a claim is unused. Do not share a claim.

## Controllers

Standalone K3s quickstart with built-in accounts uses HelmChart resources
in the target namespace. K3s installs the bundled archive using a privileged
controller job. Only use namespaces whose authors you trust as administrators.

For Flux, provision the existing namespace-scoped Cluster Desk Helm installer
(`cluster-desk-helm`) with access to Helm release Secrets, Deployments and
Services. Add this source through Git and allow cross-namespace Helm references.

```yaml
apiVersion: source.toolkit.fluxcd.io/v1
kind: HelmRepository
metadata:
  name: cluster-desk-apps
  namespace: flux-system
spec:
  interval: 1h
  url: https://raw.githubusercontent.com/zoom-jaredallen/cluster-desk/v1.5.0-rc.43/internal/app/charts/
```

Flux needs access to GitHub. Nodes need access to the image registries.
Use **Refresh releases** to check reconciliation. Review the controller's
events and Pod conditions if a release stalls. Flux must have a ready source
and a working installer in the target namespace. Server admission alone
cannot establish that the controller will succeed.

## Lifecycle and API

The administrator endpoint is `/api/v1/namespaces/{ns}/management/marketapps`.
GET lists recognized releases. POST a ManagedChange with action, name,
confirmName, chart, version and data (size, service and required references).
The first POST runs a Kubernetes server dry run. Repeat with the returned
reviewToken to submit the exact operation within five minutes. Tokens
expire at the second five-minute boundary. A changed UID, resource version,
reference identity or configuration requires a new review. Acceptance
means the request reached Kubernetes. Verify the resulting workload.

Update recreates the single replica. Rollback reapplies the immediately
preceding requested chart and settings, including network exposure. It
cannot restore application data or guarantee that revision was healthy.
Removal deletes the release through its controller and leaves the existing
PVC and Secret in place. Back up stateful applications before changes.
External, redirected or unrecognized specifications are excluded.

Rebuild with `python3 -B internal/app/charts/build.py`. Review the image
digests, templates, generated archives and index together. Retain published
chart versions when changing the source for future candidates.

## Inspect an installed application

Select the release name in **Marketplace → Applications**. The link binds
the namespace, name and release UID. If a release is replaced, reopen it
from the directory. The overview separates controller status from Pod
readiness and compares current CPU and memory use with requests. The bars
fill at the requested amount. The displayed usage can exceed that amount.

The workspace refreshes every 20 seconds while visible, pausing during
edits. Metrics Server is optional. Missing readings stay unavailable.
Pod details require read access to the Deployment, its ReplicaSet and Pods.
Open **Logs** and choose **View logs** or **Previous logs** to request
bounded logs through the existing pod log endpoint.

**Edit settings** opens the reviewed update flow. **Configuration** lists
the running image, requested settings and rollback and removal actions.
Only an NGINX LoadBalancer with a verified Service and assigned address
gets an HTTP link. The operator's browser still needs network access.
ClusterIP services show internal DNS and ports. No public route is created.

For API clients, pass both name and uid to the marketapps GET endpoint.
Only that detail request includes runtime information. Directory reads
do not fetch runtime metrics or stream logs.

## Publish through Traefik

Open the installed release and choose **Publishing**. This workflow creates
one web route per application. It needs a Traefik IngressClass, Ingress
permissions and the existing application and Service access. It uses
the same namespace as the release. Keep the bundled RC43 application
repository configured for these chart versions.

1. Enter an exact hostname. For a new certificate, select **Request
   certificate**, choose a ready cert-manager Issuer or ClusterIssuer and
   confirm the reviewed request. Check issuance before proceeding. An
   HTTP-01 solver may require DNS to point to the ingress controller first.
   You can prepare that record in DNS management.
2. Select **Configure route**. Choose a Traefik class and a ready
   Certificate or existing TLS Secret. Review the proposed hostname and
   backend before confirming. HTTP without TLS is available for tests.
   Authentication and network restrictions are separate responsibilities.
   Configure Home Assistant trusted proxies before enabling forwarded
   traffic. Pi-hole exposes its web interface only.
3. After Traefik reports an address, check the destination audience and
   record values. A Pod-only CoreDNS record does not make the hostname
   resolvable from a laptop. Use **Configure DNS** to review a supported
   zone. Git-managed destinations produce a handoff for a reviewed merge.
   Direct destinations require a separate confirmation. If an existing
   record needs editing, use DNS management. Use the lookup where available.
4. **Open application** opens the configured HTTP or HTTPS hostname.
   An address is evidence of controller assignment. Verify client DNS,
   certificate trust, upstream behavior and authentication separately.

The review checks the release UID, ownership, Service identity, web port,
host conflicts and TLS references. It accepts a root prefix on port 80 or
8123 according to the chart. An unavailable or conflicting route does not
produce a launch link. The release can still have an independent load
balancer. Changes to one exposure do not withdraw the other.

Use **Withdraw route** to remove the managed Ingress before replacing the
hostname or removing the release. Reconcile DNS and certificate cleanup
separately. Installing or removing a release checks namespace Ingresses
for references to the Service, including separately managed routes. This
requires Ingress list access. Routes from other APIs, such as IngressRoute,
are outside that check. The operations use independent confirmations and
are not a transaction. Check live state after an interrupted operation.

See [application backup and recovery](application-recovery.md) for scheduled protection and private restores.
