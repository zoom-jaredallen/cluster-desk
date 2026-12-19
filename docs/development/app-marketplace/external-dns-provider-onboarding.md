# Guided onboarding for additional ExternalDNS providers

**Proposal for the release after 1.1.0 · 18 December 2026**

Start with **Cloudflare DNS** for public zones. Use **PowerDNS Authoritative** as the first self-hosted expansion and **DNSimple** to evaluate browser consent on private installations. Qualify and enable each independently. Keep one signed Marketplace application, one profile per destination and CoreDNS available in Cluster Desk even when the app is absent.

**Implementation update.** Development version 1.2.0 includes the shared provider controls and Cloudflare. See [the qualification record](external-dns-qualification.md) for evidence and remaining live checks. The following inventory describes the 1.1.0 baseline.

## What was available in 1.1.0

The [1.1.0 setup](../../dns.md#add-private-or-public-dns) offers UniFi and public Route 53. The [package generator](../../../scripts/marketplace/external_dns.py) renders those two profiles and the [package verifier](../../../internal/catalog/externaldns/package.go) expects exactly those renders and two locked images. Adding a card to the wizard alone would leave installation, rotation and recovery incomplete.

The [image build](../../../scripts/marketplace/build-dns-images.sh) pins the ExternalDNS v0.23.0 source. Its 19 named in-tree integrations include Route 53, CoreDNS and AWS Cloud Map. The tables below cover the remaining 16, counting Azure public and private as one family. A compiled provider still needs a reviewed Cluster Desk integration. [Upstream catalogue](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/README.md#L186-L215) · [Provider constructors](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/provider/factory/provider.go#L76-L103)

## First three candidates

| Order | What the administrator does | What must work before enablement |
| --- | --- | --- |
| 1. Cloudflare DNS | Open **Create Cloudflare token** with Zone Read and DNS Edit prefilled. Restrict access to the intended zone in Cloudflare, create the token and paste it once into Cluster Desk. Pick the account and active zone from the results. | List all authorized pages. Recheck the zone ID, name, account and status. Configure the exact zone ID and suffix, use DNS-only records and prohibit proxy overrides. Verify A and ownership TXT in that zone and confirm a second zone remains unchanged. Explain that DNS Edit permits deletion even with an upsert-only controller. |
| 2. PowerDNS Authoritative | Enter the HTTPS API address, trust chain if needed and server ID. Check connectivity before entering the API key. Select a primary or native zone, confirm its audience and choose a resolver for private DNS. | Check access from both the Admin service and the controller network. Exclude secondary and ambiguous zones. Require a dedicated authority or a tested API access boundary where the key can alter other zones. Show a read-only comparison of current records and proposed changes. The pinned provider rejects controller dry runs. |
| 3. DNSimple | Start with a scoped account token and discover zones. Pilot **Connect DNSimple** in a browser separately. Show the selected account and active zone again on return. | Prove the same authorization can enumerate zones and manage A and TXT after the browser closes. Test restricted account access and the controller's account ID requirements. If a grant cannot enumerate zones, guide the admin to a compatible token. Never infer authority from registered domains. |

Cloudflare templates prefill the dashboard and still require the administrator to create the token. Prototype OAuth separately if the consent and renewal model supports a zone-limited controller. [Token templates](https://developers.cloudflare.com/fundamentals/api/how-to/account-owned-token-template/) · [Zone discovery](https://developers.cloudflare.com/api/zones/methods/list/) · [Controller zone filter](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/provider/cloudflare/cloudflare.go#L382-L403)

For PowerDNS, compare the server's zone data with the actual controller filter, especially when both a parent zone and a delegated child are present. Fail closed if the controller could write to both. [PowerDNS zone API](https://doc.powerdns.com/authoritative/http-api/zone.html) · [Provider restrictions](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/provider/pdns/pdns.go#L270-L279)

For DNSimple, test an authorization code flow with PKCE, a registered redirect usable from a private Admin UI, session-bound state and single-use callbacks. Do not ship a shared client secret. Test expiry, revocation, refresh and recovery on both deployment paths before offering browser consent. [DNSimple OAuth](https://developer.dnsimple.com/v2/oauth/) · [Zones API](https://developer.dnsimple.com/v2/zones/) · [Controller discovery](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/provider/dnsimple/dnsimple.go#L157-L186)

## Subsequent candidates

These are proposed discovery and authorization flows. Validate the minimum permission set, account eligibility and runtime credential format against each provider before committing a release. [Pinned controller setup guides](https://github.com/kubernetes-sigs/external-dns/tree/v0.23.0/docs/tutorials)

| Provider | Guided connection and destination | Main qualification dependency |
| --- | --- | --- |
| Google Cloud DNS | Choose project, then [managed zone](https://docs.cloud.google.com/dns/docs/reference/rest/v1/managedZones/list). Show visibility and network. | Prove a durable workload identity on the target cluster or guide a scoped service account through the console. Exclude forwarding and peering zones. |
| Azure DNS and Azure Private DNS | Choose tenant, subscription, resource group and [zone](https://learn.microsoft.com/en-us/rest/api/dns/zones/list?view=rest-dns-2018-05-01). Separate public and private results. | Select the correct controller mode and identity. Verify private network access and disambiguate identical suffixes by resource ID. |
| Civo, Linode, NS1 | Link to each provider's token or API key screen. Identify the account and list hosted zones. | Build three independent permission checks and credential mappings. Confirm writable authority and token revocation per provider. |
| Exoscale, Scaleway DNS | Guide key pair creation, confirm account or project, then list zones. | Validate API environment and project isolation separately. Rotate both parts together. |
| OVHcloud | Choose region, guide application and consumer key approval, then select a hosted zone. | Confirm regional endpoint, grant lifetime and DNS record rights through the full approval flow. |
| Alibaba Cloud DNS | Select account and region, guide a restricted identity, then list managed zones. | Verify managed subdomains, record routing and ownership TXT behavior. |
| Oracle Cloud Infrastructure DNS | Select tenancy, region and compartment, then choose a managed zone. | Prove signing key handling or workload identity and restrict visibility to supported views. |
| RFC 2136 | Offer advanced setup for an existing dynamic DNS server. Ask for server, zone and a scoped TSIG key. | Validate authorized reads and updates for the named zone only. Require separately authorized transfer if needed. No network scanning. Require a UI path for all setup in scope. [Controller example](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/tutorials/rfc2136.md) |

Private Route 53 zones can follow the same private resolver work as Azure and Google. Keep the existing public Route 53 flow unchanged. Do not send private names to a public resolver.

## Providers to hold back

| Provider | Decision and condition for reconsideration |
| --- | --- |
| GoDaddy | The [pinned client](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/provider/godaddy/client.go#L209) uses classic keys with Domains v1. [GoDaddy](https://developer.godaddy.com/en/docs/api-users/auth) deprecates classic Domains authentication through 2026 and requires a personal access token for v3. Require a compatible controller or reviewed webhook, then test account eligibility, authoritative hosting, discovery and A/TXT changes. Skip a new legacy key wizard. |
| Pi-hole | The [pinned guide](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/docs/tutorials/pihole.md#L100-L106) describes A, AAAA and CNAME with no TXT ownership. Require a durable ownership mechanism with conflict detection, restore and uninstall tests before allowing writes. |
| AWS Cloud Map | Service discovery requires a separate namespace and service workflow. Keep it outside the DNS zone picker. |

Keep the upstream CoreDNS/SkyDNS integration out of the app to preserve independent built-in management. Exclude aliases, the in-memory test provider and the generic webhook selector from the picker.

DigitalOcean, Hetzner, AdGuard Home, MikroTik, Namecheap and Porkbun are examples from the [external webhook catalogue](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/README.md#L130-L183). Evaluate each sidecar separately for maintenance, licensing, protocol compatibility, credential scope, ownership and ARM64/AMD64 support. Pin and scan its image in the same signed app before enabling that profile. Never accept an arbitrary webhook URL or image from the setup form.

## Shared Admin UI and delivery work

1. **Connect.** Show only providers supported by the installed signed version and the Admin API. Label the connection method, required rights and ongoing access. Open the provider's console in another tab. Keep non-sensitive progress on return. Handle denied, expired and cancelled approvals without provisioning. Use approved artwork with recorded rights or a neutral icon.
2. **Discover.** Perform paginated, searchable discovery server-side using the supplied grant. Distinguish missing rights, no zones, unreachable servers, throttling and invalid credentials. For custom hosts, verify TLS, restrict destinations and redirects, and block metadata endpoints. Do not send credentials during a connectivity probe.
3. **Configure.** Suggest an editable profile name and stable ID. Bind one authority, account, zone ID, suffix and audience per profile. Block reserved domains, conflicting writers and ambiguous views. Preserve the existing destination limit and explain when it is reached. Default to direct installation. Offer Flux and Sealed Secrets under Advanced when configured.
4. **Review.** Show the exact scope, controller permissions, credential storage, existing conflicts and records retained after removal. Require explicit public approval. Revalidate identity and scope at confirmation. Install into an isolated namespace with labelled DNSEndpoints, A records, a unique TXT owner and upsert-only policy. A read check does not prove write access.
5. **Verify and manage.** Show connection, rollout, provider write and DNS resolution separately. Offer a reviewed, optional random test name, check for conflicts including existing ownership, then require confirmation. Read back A and TXT with an explicitly authorized session, requesting reconnection if needed. Check the chosen resolver independently. Support retry, record edits, rotation, recovery and disconnect in **Networking → DNS**. Explain that removing a source can leave records. Link to the provider console for reviewed cleanup and revocation. Separate controller activity from provider audit logs.

### Implementation sequence

- **Shared foundation.** Replace two-provider branching in the [wizard](../../../web/src/dns-setup.tsx), [discovery and profile creation](../../../internal/app/dns_provider.go) and [credential lifecycle](../../../internal/app/dns_lifecycle.go) with explicit provider definitions. Include validated inputs, target identity, audience, credential keys, render mapping and verification capabilities. Reject unknown IDs. Keep resource and permission decisions in reviewed server code.
- **First release slice.** Add the Cloudflare render, token guide, discovery, exact-zone binding, [verification](../../../web/src/dns-verify.tsx) and lifecycle tests. Supply the token via a Secret reference. Keep plaintext out of Git, arguments, URLs, logs, browser storage and plan responses. Preserve the existing direct record workflow for profiles provisioned via Flux.
- **Packaging and upgrades.** Generate deterministic provider renders and validate exact expected sets per signed version. Native providers can reuse the pinned controller image. Retain the 1.1.0 verifier and reject unknown digests. Test upgrade with existing profiles and block rollback to versions missing an active provider. Show which profiles require removal or migration first.
- **Independent follow-ups.** Add self-hosted TLS and server checks for PowerDNS. Run the DNSimple browser pilot separately. Bring forward a cloud identity integration when an isolated test project and private resolver are available. Each provider needs its own acceptance evidence.

## Acceptance for each new profile

- Complete install, discovery, review, connection and ongoing record management from the Admin UI and linked provider consoles without a shell, manual manifests or a required Git repository. Cancelling before confirmation must leave no controller, stored credential or DNS change.
- Exercise invalid and read-only credentials, multiple accounts, pagination, duplicate names, delegated zones, stale selections, interrupted setup and expired grants. Show actionable recovery. Verify no credentials appear in errors or captured evidence.
- Install the development-signed package through Marketplace on the designated Raspberry Pi 5. Test direct and live Flux with Sealed Secrets, restart, rotation, failed rotation recovery, upgrade, rollback protection and uninstall. Check native AMD64 separately. Recheck UniFi, Route 53 and built-in CoreDNS with the app present and absent as applicable.
- With an authorized disposable zone and a second control zone, verify creation and update of an A record, ownership TXT, resolver propagation, retained records and cleanup. Confirm unrelated records and the control zone are unchanged. Record separate simulated and live results. Leave provider activation pending until live checks pass.

This scope authorizes no deployment or publication. Keep Kubelab excluded and stable publication on hold.
