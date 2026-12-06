# DNS management

Open **Networking → DNS** as a cluster-wide managed administrator or in a local session. Start in **Destinations** to check what is enrolled and which sources are active. A standalone K3s installation can use the pods destination by itself. No provider tokens belong in Cluster Desk.

| Audience | Where the record lives | Who normally resolves it |
| --- | --- | --- |
| Pods | A dedicated zone served by bundled K3s CoreDNS | Pods using cluster DNS, across namespaces |
| Private | A source selected by a private ExternalDNS controller | Clients of the configured private resolver |
| Public | A source selected by a public ExternalDNS controller | Clients of public recursive DNS after propagation |

Pod visibility depends on resolver reachability. A name does not grant network access. Keep kube-dns internal and check networks separately. No step here requires publishing CoreDNS to a LAN or installing an etcd DNS backend. Private and public destinations can coexist when their controllers select distinct sources.

## Enroll destinations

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

## Set up a pod zone

1. Reserve an unused suffix. Every name under it will be answered by the new zone. Check existing forwarding, internal search domains, aliases and upstream records first. Keep Kubernetes service discovery and existing AD zones separate.
2. Review the setup fragment in the DNS workspace. K3s must mount the custom directory and import `*.server`. See the [K3s custom imports](https://docs.k3s.io/advanced#coredns-custom-configuration-imports). Do not edit the packaged Corefile.
3. Merge the generated server and zone keys into `kube-system/coredns-custom`. If the map does not exist, the bootstrap supplies a complete object. On Flux, merge at the original source and reconcile. On standalone K3s an administrator performs this one-time bootstrap, then direct mode can patch the enrolled zone file. Do not overwrite unrelated keys. Never apply an incomplete fragment as a replacement ConfigMap.
4. Wait for the projected volume and CoreDNS reload. If the directory was absent at pod startup and the import stays missing, check the mount, CoreDNS logs and replica health before considering a controlled restart. Cluster Desk never restarts DNS.
5. Create a record. Use the short name or its full name. Enter literal addresses for A and AAAA. Enter the complete alias target for CNAME. Use a TTL between 30 and 86400 seconds. The apex and nameserver are reserved. The zone is limited to 1,000 record sets and 256 KiB. Addresses copied from workloads are snapshots and can change.
6. Verify the answer from a pod using the absolute name with a trailing dot. Lookup checks the zone authority and SOA serial before requesting the name. A successful result samples one resolver path. Allow time for projection, the file plugin's serial poll, and positive or negative caches. Check every replica when troubleshooting.

For Git changes compare the current source with the review, merge the indicated keys, review the diff and submit through the repository. The browser handoff never writes Git. Resolve concurrent edits in Git and increment the SOA serial beyond the current live and pending serials. Preserve the generated file format. For rollback restore the last good contents with a newer serial. To retire a zone, remove only its two keys through the bootstrap owner. Test normal Service discovery and existing forwarding after each change.

## Set up ExternalDNS

1. Register every potentially competing controller. Inspect its namespace, source kinds, label and domain filters, managed record types, policy and TXT ownership. Use distinct selectors and owners for different audiences. Do not give an untrusted namespace permission to publish into a shared zone.
2. Existing selected Services and Ingresses remain managed at their original sources. To publish standalone records install the matching [DNSEndpoint CRD](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/sources/crd.md) and append `crd` to the controller's existing sources. Keep all previous sources and filters. Check the controller has get/list/watch on endpoints and update on their status. The upstream Helm chart can supply these grants.
3. Restrict who can set publication labels, including on standalone endpoints. Protect enrolled namespaces and ownership markers with admission. Check existing endpoints across the controller's entire watch scope before enabling the source. Dry-run with a disposable suffix and verify only the intended controller selects it. Check provider permissions and allowed names independently.
4. Enroll the destination namespace and exact labels in Cluster Desk. For direct writes additionally set `exclusive: true` only after establishing exclusive authority. A deployment flag cannot prevent another DNS client from writing. Use Git review whenever ownership is uncertain.
5. Review the generated resource, target, audience and TTL. Git users add the manifest to the relevant Kustomization and reconcile. Direct mode uses a short-lived, single-use review and live object preconditions. Re-review after conflicts or uncertain writes. Check the source, controller events and actual resolver answer independently.

Inventory covers selected Kubernetes sources. It cannot enumerate arbitrary provider-only records or guarantee IAM, controller permissions or publication. With `upsert-only`, removing a source can leave both DNS and TXT records in the provider. Verify ownership and clean up deliberately. Keep existing ownership records and policies when rolling back controller configuration.

## Authorization

The chart passes configuration only. Provision grants separately according to the installation profile. No new Secret access is required.

| Operation | Kubernetes grants for the request identity |
| --- | --- |
| CoreDNS inspection | Named get in kube-system on ConfigMaps coredns and coredns-custom, Service kube-dns and Deployment coredns |
| CoreDNS direct change | Additional patch on the named coredns-custom ConfigMap only |
| ExternalDNS inspection | Named get on enrolled Deployments, API discovery and list on all watched source kinds within the controller's full scope. Allow get on endpoints in the enrolled namespaces for collision checks |
| ExternalDNS direct change | Additional create, patch and delete on dnsendpoints.externaldns.k8s.io in enrolled namespaces and access reviews |

Kubernetes RBAC cannot limit a ConfigMap grant to a single data key. Use admission to constrain the writer or keep the map under Git review. Do not give Cluster Desk permission to create arbitrary kube-system ConfigMaps. Review any wider grants from other management modules. Managed operators and namespace administrators can read ExternalDNS sources only inside a selected namespace that is both managed and enrolled. Their requests list resources within that namespace. Pod zones, discovery, resolver checks and change review require cluster administration. Proxy viewers and caller-token sessions cannot use the DNS API. With no destinations configured, administrators can check for the standard CoreDNS deployment and up to 100 labelled ExternalDNS deployments. This optional check uses existing read access and never grants publication rights. No DNS-specific MCP writes ship in this release.

See the [design and acceptance scenarios](superpowers/specs/2026-12-06-dns-design.md) and [release procedure](development/release.md).
