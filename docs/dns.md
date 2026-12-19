# DNS management

Open **Networking → DNS** as a cluster-wide managed administrator or in a local session. Start in **Domains** to check what is enrolled and which sources are active. A standalone K3s installation can use the pods destination by itself. Keep credentials out of Helm values and DNS destination configuration.

| Audience | Where the record lives | Who normally resolves it |
| --- | --- | --- |
| Pods | A dedicated zone served by bundled K3s CoreDNS | Pods using cluster DNS, across namespaces |
| Private | A source selected by a private ExternalDNS controller | Clients of the configured private resolver |
| Public | A source selected by a public ExternalDNS controller | Clients of public recursive DNS after propagation |

Pod visibility depends on resolver reachability. A name does not grant network access. Keep kube-dns internal and check networks separately. No step here requires publishing CoreDNS to a LAN or installing an etcd DNS backend. Private and public destinations can coexist when their controllers select distinct sources.

## Set up DNS in the Admin UI

This development build includes one signed ExternalDNS application with three provider choices. Direct deployment is the default and requires no Git repository, Flux or Sealed Secrets. The same Marketplace app also supports optional GitOps delivery per profile. Use a write-enabled local session on loopback or a cluster-wide administrator over HTTPS. The request identity needs Kubernetes permissions to perform the reviewed changes. Existing Git-managed destinations keep their original workflow. Never create a second profile to take over a controller owned by Flux.

### Start with CoreDNS

1. Open **Networking → DNS → Domains** and choose **Set up CoreDNS**. CoreDNS works independently of Marketplace.
2. Pick a unique destination ID and an unused pod suffix. Check that no existing upstream names or pending Git changes use it.
3. Choose **Review setup**, confirm the suffix and select **Create pod zone**. Cluster Desk checks the CoreDNS deployment, Service and custom imports. It creates the custom ConfigMap or patches just the two managed keys with live revision checks. Externally managed maps require their owner's workflow.
4. After reload, open **Records**, add a record and use **Diagnostics → Check answer** to verify the answer. If enrollment succeeded but the ConfigMap change failed, return to **Domains** and retry the setup with the same ID and suffix.

### Add private or public DNS

The wizard shows **Deploy directly to this cluster** when you select a site or hosted zone. Leave **Advanced GitOps settings** closed to use the default. Cluster Desk stores the provider key in an immutable Kubernetes Secret and manages the controller directly. You can rotate credentials, roll back, remove profiles and uninstall from the Admin UI.

1. Open **Networking → DNS → Domains**. Choose **UniFi**, **Amazon Route 53** or **Cloudflare**. If prompted, review the signed ExternalDNS package and install it through the embedded Marketplace listing. The wizard resumes with the selected provider. Installing alone creates no provider records.
2. Connect from an HTTPS or localhost session.
   - **UniFi**. Enter the console hostname without a protocol, port or path. Use **Check console** to test private IPv4 and trusted HTTPS. In **Open UniFi Console**, go to **Settings → Control Plane → Integrations → Create API Key**. Use a local integration key with access to the intended site. The webhook requires Network 10.3.58 or later and a trusted certificate. A successful console check alone cannot verify this. With 1.4.0, choose **Use UniFi Site Manager** for a remote console. Create an account API key in [Site Manager](https://unifi.ui.com), enter it, select the console and choose **Find sites**. Use a resolver reachable from the cluster. Site Manager provides API access only.
   - **Amazon Route 53**. Choose **I already have access keys** for a dedicated IAM user. To create a user, follow the CloudFormation instructions. Use **Launch CloudFormation in AWS** when available. Otherwise download the template and upload it in the AWS console. Select a public zone and review permissions. The template allows account-wide zone discovery, reads of records and tags in the selected zone, and A and TXT creates and upserts in that zone. Prefer a dedicated test subdomain. Create the key in IAM and return to **Enter new access key**. In 1.4.0 copy **PublicZoneId** from the stack’s **Outputs** tab. Only that public hosted zone appears. Cluster Desk checks zone visibility and record reads. It cannot prove which stack issued the key or whether the key has wider permissions. CloudFormation does not transfer credentials back to the app.
   - **Cloudflare** (1.2.0 or later). Select **Create Cloudflare token**, sign in and choose the account that hosts the public zone. Verify the Zone Read and DNS Edit grants and restrict access to one zone before creating the token. Copy it into **Cloudflare API token**. In 1.4.0, **Token owner** defaults to **Account**. For a personal token select **User** before entering it. Cluster Desk checks the token status for the selected owner when you choose your zone. DNS Edit can delete records. Keep this credential dedicated to the profile. [Cloudflare token templates](https://developers.cloudflare.com/fundamentals/api/how-to/account-owned-token-template/)
3. Select **Check connection**. Search by name or ID. For Cloudflare, select an active, unpaused zone and confirm the account and zone ID. Only DNS-only A records are offered. The client connects directly to the destination IP. An address update can replace the old record. Choose the exact public hosted zone from the stack or a UniFi site. Check read access before continuing. A public NS response alone cannot prove the parent delegates to this specific Route 53 zone. For UniFi, confirm the private suffix and resolver. Cluster Desk suggests a suffix from consistent DNS policies and a console IP only if it answers a DNS query. Open **Advanced profile settings** to edit the generated profile ID. Use a unique name and keep access to its `cd-dns-<id>` namespace restricted.
4. Select **Review setup**. Confirm the audience, DNS suffix, provider ID and namespace. Type the suffix and choose **Connect provider**. The key is sent for checks before confirmation. With direct deployment the confirmed key is stored in an immutable Kubernetes Secret. Protect cluster storage, workloads and backups.
5. Wait for the controller. Use **Manage records** to manage A records or return to **Domains**. You can reopen **Verify DNS** on a connected profile.

### Use an existing Kubernetes Secret

In 1.4.0, select **Use an existing Kubernetes Secret** on the credentials screen for a new profile or during rotation. Enter the namespace and name of an independent Opaque Secret that you can read. You can also enter the credentials directly. No command line or pre-created Secret is required.

| Provider | Fields copied |
| --- | --- |
| UniFi | `UNIFI_API_KEY`. A local console also needs the source annotation `clusterdesk.local/unifi-host` set to its hostname. |
| Route 53 | `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` |
| Cloudflare | `CF_API_TOKEN` |

Cluster Desk reads the named Secret during discovery and again at review and confirmation. If it changes after review, review again. The profile gets its own copy. **Settings** shows where the copy came from. Updating the original Secret has no effect until you choose **Rotate credentials** and import it again. Removing a profile leaves the original Secret intact.

### Optional DNS verification

Use a dedicated test site or zone. **Review DNS test** checks a randomly generated name for an NXDOMAIN answer and reviews creation of a 60-second A record pointing to the documentation address `192.0.2.45`. This also creates an ownership TXT record. The check samples a resolver and checks cluster sources. It cannot rule out a conflicting change at the provider after review.

For Cloudflare, after publishing you can also expand **Check records in Cloudflare**. Supply a token with Zone Read and DNS Read for the same zone. Select **Check Cloudflare records** to compare the address and the profile’s TXT ownership with the provider. Cluster Desk discards this additional token after the check. A provider match and a matching DNS answer are separate checks.

1. Type the generated name and select **Publish test record**. Cluster Desk saves the name on the managed profile before creating the source. After an interruption, open **Domains → Resume DNS test**. Check the existing source before making any further changes.
2. Select **Check DNS answer**. Cluster Desk queries your private resolver or 1.1.1.1 for a public zone. Allow time for propagation. For ordinary record changes, **Diagnostics** shows the saved target and the answer from that resolver. A match applies to that resolver at the time of the check.
3. Choose **Review source removal**, check the name, then confirm **Remove test source**. If the source changed, inspect it under **Records**. A removed source can leave both provider records behind.
4. Use **Copy names**. In the provider console, check the exact A name and the ownership TXT name prefixed with `k8s.a-`. Remove only entries belonging to this test. Select **Review cleanup**, type the domain and select **Confirm cleanup**. This clears the reminder after Cluster Desk checks that the source is absent. You must finish this step before disconnecting the profile.

Each new controller watches only its own labelled DNSEndpoints. Existing Service and Ingress publication rules remain untouched. Upsert-only operation can leave A and TXT records when a source is removed. If provisioning stops after resource creation, check the reported namespace and ownership before retrying. Cluster Desk never adopts an existing namespace. If a partial install, concurrent registry edit or unconfirmed Git commit leaves resources behind, inspect the namespace and commit history before retrying. Use a fresh ID for a new installation.

### Advanced GitOps settings

On clusters with the existing Git integration configured, select a site or zone, expand **Advanced GitOps settings** and choose **Deploy through Flux**. The deployment summary shows the selected repository even when the settings are collapsed. Clear **Deploy through Flux** before review to switch back to direct deployment. Enter the Flux Kustomization as `namespace/name`. Review the repository, branch, profile path and provider scope. The Kustomization must use the configured directory, track the configured branch at its current revision, allow pruning and have a plain resources list. The cluster needs a Sealed Secrets controller and a pinned, current public certificate. The option is hidden without a configured repository credential.

Cluster Desk creates the isolated namespace and commits the service account, namespaced RBAC, controller and strictly scoped SealedSecret. Git receives encrypted credentials. A commit acknowledges the requested change. Check Flux reconciliation, controller readiness and a provider write before relying on it. Individual records in these new profiles remain directly managed in **DNS → Records**. Previously configured Git destinations retain their existing handoff.

### Rotate credentials

1. Create a replacement key at the provider and keep the old key active. Under **DNS → Domains**, expand **Settings** and choose **Rotate credentials** for the existing profile.
2. Enter the new credential. Review the existing console or hosted zone and confirm the suffix. The controller switches to a separate credential. Wait for the rollout and test a record change at the provider.
3. If the check fails, choose **Roll back**. Verify the restored connection. Choose **Finish rotation** to remove the unused credential once the controller is ready. For GitOps, wait for Flux to prune it. Revoke the unused key in the provider console.

### Remove a profile or the app

Remove the profile’s sources under **Records**. Check retained provider A and TXT records before removing any at the provider. Choose **Settings → Remove profile** in **Domains** and confirm the suffix. For GitOps, wait for Flux to prune the resources, then choose **Finish removal**. Revoke the provider credentials.

After removing all installed profiles, open **Marketplace → Installed → ExternalDNS → Review uninstall** and type `ExternalDNS` to confirm. The shared DNSEndpoint API, profile namespaces, CoreDNS and separately configured destinations remain. Removing a profile or uninstalling the app never deletes provider records automatically.

## Enroll operator-managed destinations

Supply a list in Helm values. For local mode provide the same JSON array through `CLUSTERDESK_DNS`. The default is empty. Configuration changes require an application rollout. Set `mode` to `observe` for inventory, `git` for reviewed handoff or `direct` for standalone administration. Direct changes also require write mode and Kubernetes permissions. Keep the deployment configuration under administrator control.

```yaml
dns:
  destinations:
    - id: pods
      kind: core
      audience: pods
      zone: pods.home.arpa
      mode: git
      gitURL: https://github.com/example/lab/tree/main/dns
    - id: public
      kind: external
      audience: public
      zone: example.org
      controller: external-dns/external-dns-route53
      mode: git
      allowPublic: true
      namespaces: [dns-sources]
      labels:
        example.org/public-dns: "true"
      types: [A]
      resolver: 1.1.1.1
      gitURL: https://github.com/example/lab/tree/main/dns
```

Substitute the actual zones, controller, labels, namespace, resolver and trusted Git browser paths. Keep credentials and signed URLs out of this configuration. A resolver is an optional literal IP on port 53 for the matching ExternalDNS audience. The pod destination discovers kube-dns itself. Use an optional `allowedNames` list of exact lowercase names to mirror a narrow provider write policy. It limits changes and leaves the inventory visible. Update it alongside provider permissions. Only enable public changes deliberately. A public DNS entry does not configure firewall rules, NAT or TLS.

## Set up an operator-managed pod zone

1. Reserve an unused suffix. Every name under it will be answered by the new zone. Check existing forwarding, internal search domains, aliases and upstream records first. Keep Kubernetes service discovery and existing AD zones separate.
2. Review the setup fragment in the DNS workspace. K3s must mount the custom directory and import `*.server`. See the [K3s custom imports](https://docs.k3s.io/advanced#coredns-custom-configuration-imports). Do not edit the packaged Corefile.
3. Merge the generated server and zone keys into `kube-system/coredns-custom`. If the map does not exist, the bootstrap supplies a complete object. On Flux, merge at the original source and reconcile. On standalone K3s an administrator performs this one-time bootstrap, then direct mode can patch the enrolled zone file. Do not overwrite unrelated keys. Never apply an incomplete fragment as a replacement ConfigMap.
4. Wait for the projected volume and CoreDNS reload. If the directory was absent at pod startup and the import stays missing, check the mount, CoreDNS logs and replica health before considering a controlled restart. Cluster Desk never restarts DNS.
5. Create a record. Use the short name or its full name. Enter literal addresses for A and AAAA. Enter the complete alias target for CNAME. Use a TTL between 30 and 86400 seconds. The apex and nameserver are reserved. The zone is limited to 1,000 record sets and 256 KiB. Addresses copied from workloads are snapshots and can change.
6. Verify the answer from a pod using the absolute name with a trailing dot. Lookup checks the zone authority and SOA serial before requesting the name. A successful result samples one resolver path. Allow time for projection, the file plugin's serial poll, and positive or negative caches. Check every replica when troubleshooting.

For Git changes compare the current source with the review, merge the indicated keys, review the diff and submit through the repository. The browser handoff never writes Git. Resolve concurrent edits in Git and increment the SOA serial beyond the current live and pending serials. Preserve the generated file format. For rollback restore the last good contents with a newer serial. To retire a zone, remove only its two keys through the bootstrap owner. Test normal Service discovery and existing forwarding after each change.

## Enroll an existing ExternalDNS controller

1. Register every potentially competing controller. Inspect its namespace, source kinds, label and domain filters, managed record types, policy and TXT ownership. Use distinct selectors and owners for different audiences. Do not give an untrusted namespace permission to publish into a shared zone.
2. Existing selected Services and Ingresses remain managed at their original sources. To publish standalone records install the matching [DNSEndpoint CRD](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/sources/crd.md) and append `crd` to the controller's existing sources. Keep all previous sources and filters. Check the controller has get/list/watch on endpoints and update on their status. The upstream Helm chart can supply these grants.
3. Restrict who can set publication labels, including on standalone endpoints. Protect enrolled namespaces and ownership markers with admission. Check existing endpoints across the controller's entire watch scope before enabling the source. Dry-run with a disposable suffix and verify only the intended controller selects it. Check provider permissions and allowed names independently.
4. Enroll the destination namespace and exact labels in Cluster Desk. For direct writes additionally set `exclusive: true` only after establishing exclusive authority. A deployment flag cannot prevent another DNS client from writing. Use Git review whenever ownership is uncertain.
5. Review the generated resource, target, audience and TTL. Git users add the manifest to the relevant Kustomization and reconcile. Direct mode uses a short-lived, single-use review and live object preconditions. Re-review after conflicts or uncertain writes. Check the source, controller events and actual resolver answer independently.

Inventory covers selected Kubernetes sources. It cannot enumerate arbitrary provider-only records or guarantee IAM, controller permissions or publication. With `upsert-only`, removing a source can leave both DNS and TXT records in the provider. Verify ownership and clean up deliberately. Keep existing ownership records and policies when rolling back controller configuration.

## Authorization

The browser setup uses a named `clusterdesk-dns-profiles` ConfigMap in kube-system for non-secret enrollment and the application digest. Restrict writes to the same administrators who control Helm values. Setup checks create or update permissions on this registry, patch or initial create on the CoreDNS custom map, and get or initial create of the DNSEndpoint CRD. External profiles require named namespace checks, namespace creation, deployment inventory and creation of service accounts, roles, role bindings, Secrets and Deployments in the new namespace. Grant these only to a trusted installer. No additional grants ship by default.

For operator-managed destinations, the chart passes configuration only. Provision grants separately according to the installation profile. No new Secret access is required.

| Operation | Kubernetes grants for the request identity |
| --- | --- |
| CoreDNS inspection | Named get in kube-system on ConfigMaps coredns and coredns-custom, Service kube-dns and Deployment coredns |
| CoreDNS direct change | Additional patch on the named coredns-custom ConfigMap only |
| ExternalDNS inspection | Named get on enrolled Deployments, API discovery and list on all watched source kinds within the controller's full scope. Allow get on endpoints in the enrolled namespaces for collision checks |
| ExternalDNS direct change | Additional create, patch and delete on dnsendpoints.externaldns.k8s.io in enrolled namespaces and access reviews |

Kubernetes RBAC cannot limit a ConfigMap grant to a single data key. Use admission to constrain the writer or keep the map under Git review. Do not give Cluster Desk permission to create arbitrary kube-system ConfigMaps. Review any wider grants from other management modules. Managed operators and namespace administrators can read ExternalDNS sources only inside a selected namespace that is both managed and enrolled. Their requests list resources within that namespace. Pod zones, discovery, resolver checks and change review require cluster administration. Proxy viewers and caller-token sessions cannot use the DNS API. With no destinations configured, administrators can check for the standard CoreDNS deployment and up to 100 labelled ExternalDNS deployments. This optional check uses existing read access and never grants publication rights. No DNS-specific MCP writes ship in this release.

See the [design and acceptance scenarios](superpowers/specs/2026-12-06-dns-design.md) and [release procedure](development/release.md).
