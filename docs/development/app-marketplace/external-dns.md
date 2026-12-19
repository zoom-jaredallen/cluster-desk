# ExternalDNS as one signed Marketplace application

17 December 2026 · Feasibility and proposed scope · Cluster Desk RC66

**Achievable with host and installer changes.** Keep CoreDNS available in **Networking → DNS** on every supported installation. Install ExternalDNS once. An administrator can then create several named provider profiles, including multiple accounts with the same provider. Each profile has its own connection, DNS authority and lifecycle. A provider may require a separate browser approval or key. The administrator should never need a terminal, manifest editor or signing tool.

**First release recommendation.** Prove private UniFi and public Amazon Route 53 together, including the existing Flux releases. Keep GoDaddy unavailable until a supported authentication method works end to end. Do not promise one OAuth protocol across providers.

## Implementation status

The working tree adds a [single bundled application](../../../internal/catalog/externaldns/package.json), a [signature verifier](../../../internal/catalog/externaldns/package.go), a [controller-specific installer](../../../internal/app/dns_install.go) and a [browser wizard](../../../web/src/dns-setup.tsx). See the [setup instructions](../../dns.md). The observations below describe the RC66 baseline before these changes.

- The application is signed with a one-time development Ed25519 key. Only its public key and detached signature are included. It has no production publisher grant or stable catalog promotion. The signed bytes cover the v1alpha1 template, image lock, shared CRD and all three pre-rendered Helm variants. The general-purpose application inspector continues to reject arbitrary controller privileges.
- For 1.0.3, use the [image rebuild and scan procedure](external-dns-images.md). The dedicated Pi uses locally imported images while publication is on hold. [Reproduce the unsigned package](../../../scripts/marketplace/external_dns.py) with Helm 3.19.0, PyYAML, the pinned chart 1.23.0 as `chart.tgz` and the rebuilt OCI indexes as `dns.json` and `webhook.json`. The builder checks the three input digests and compares two renders per profile. A changed package requires a fresh signature.
- The Admin UI installs and removes the pinned package in Marketplace. It supports provider discovery, direct or Flux profile provisioning, rotation, rollback, retirement, removal and independent CoreDNS setup. AWS setup uses a CloudFormation template and IAM key creation in the browser. See [Pi qualification and release gaps](external-dns-qualification.md) for the tested boundary. There is no delegated AWS OAuth or production catalog promotion.

### Upgrade or restore ExternalDNS

In **Marketplace → Installed**, open **ExternalDNS** and check the installed version. The bundled adapter recognizes the exact 1.0.2, 1.0.3, 1.1.0, 1.2.0, 1.3.0 and 1.4.0 development digests. It refuses changes to unknown registrations. Fresh installs use 1.4.0. A successful upgrade records the previous package for rollback. The 1.0.3 and 1.1.0 workloads match. Their version change checks ownership and health without replacing controllers. The wizard ships with the Admin UI, so package rollback alone does not downgrade the host UI.

1. Finish any credential rotation or profile removal. For GitOps, wait for the configured branch and Flux to agree. Keep the same repository, branch and Kustomization throughout the rollout.
2. Select **Review upgrade to 1.4.0** or the offered rollback version. Check the version, digest, affected controllers and Git destination. Type **ExternalDNS** and confirm.
3. If probe changes require a restart, wait for readiness and select **Review progress**. Review any remaining changes before confirming. When the controllers are ready, confirm the final version. An installation without external profiles finishes in one confirmation.
4. Verify the installed version, provider readiness and DNS answers. During a pending change, **Restore** returns the controllers to the registered version. If a write was interrupted, refresh Marketplace and review progress. Cluster Desk rechecks ownership and the current state before retrying. Resolve drift or Flux errors first. Do not delete the registry, namespaces or provider Secrets to force a retry.

Moving from 1.0.2 changes only health probes. The controller images, access rules, DNS sources, credential references and shared API stay in place. Direct deployments use a patch conditional on Deployment identity and resource version. GitOps writes the affected Deployment documents in one commit against the reviewed branch head. Flux must reconcile it before completion. The stored version changes only after the target probes and readiness are verified. Switching the package version is separate from rolling back provider credentials.

The [previous payload](../../../internal/catalog/externaldns/previous.json) matches the archived 1.0.2 SHA-256. The original signature was unavailable. A separate development key signed those bytes for this migration. The verifier pins both that key and the payload digest. This trust is limited to the bundled adapter.

## 1.4.0 authentication

The installed package signs the supported methods and UniFi console environment variable. The updated host validates the provider, method and credential source before discovery. Earlier packages keep the original inline forms. Upgrading preserves existing profiles, image pins, CRD and baseline Helm renders. Rollback to an earlier app version requires removing Site Manager profiles and rotating imported credentials to inline credentials or removing those profiles first.

- **UniFi** keeps private IPv4 and TLS checks for local access. Site Manager uses the fixed HTTPS host `api.ui.com`, paginated console discovery and a validated console ID for site and policy requests. The webhook uses the [same cloud connector](https://github.com/home-operations/external-dns-unifi-webhook/blob/0.10.14/README.md#cloud-connector). Rotation retains the console.
- **Route 53** accepts existing IAM keys or guides CloudFormation creation, filters discovery to the entered stack output and checks record access. Both paths still require dedicated IAM keys.
- **Cloudflare** checks the active status of an [account token](https://developers.cloudflare.com/api/accounts/tokens/methods/verify/) or [user token](https://developers.cloudflare.com/api/user/tokens/methods/verify/) separately from zone and record access.
- **Secret import** uses a named get after an access review. The confirmation digest binds the source UID, resource version and selected values. Only the required fields enter the destination Secret or strictly scoped SealedSecret. The registry tracks source metadata across rotation and rollback. See the [required keys](../../dns.md#use-an-existing-kubernetes-secret).

## 1.3.0 DNS experience

The development-signed recipe changes the version only. Upgrade the Cluster Desk host for the **Records**, **Domains** and **Diagnostics** views, persistent test recovery and reviewed cleanup. Installing this package on an older host cannot add those capabilities. Keep the updated host in place through package rollback. Clear any outstanding tests before downgrading the host.

The optional test stores its generated name in the managed profile, using the registry revision reviewed by the administrator. A write interrupted after saving the reminder can leave no source. Follow [the recovery and cleanup steps](../../dns.md#optional-dns-verification) before trying again. Cleanup requires a fresh review, a confirmed missing DNSEndpoint and a separate administrator check at the provider. It grants no additional provider permissions.

## 1.2.0 provider onboarding

The server intersects the verified template profiles with the [supported provider definitions](../../../internal/app/dns_provider.go). The Admin UI offers the resulting list, including Cloudflare starting with 1.2.0. Discovery, credential mapping, version checks and deployment use the same provider identifier. New profiles use their own namespace, labelled sources, Secret and TXT owner. The [Cloudflare adapter](../../../internal/app/dns_cloudflare.go) uses fixed HTTPS endpoints, paginated active zone discovery and an exact zone and account check at inspection, review, confirmation and rotation. The optional provider verification uses a separate explicit read grant.

The existing UniFi and Route 53 renders match 1.1.0 byte for byte. An active Cloudflare profile blocks rollback to every earlier package, including profiles deployed via Flux. Remove it through its current owner before downgrading. See [qualification results](external-dns-qualification.md) and the [operator guide](../../dns.md#add-private-or-public-dns).

## 1.1.0 onboarding

The [wizard](../../../web/src/dns-setup.tsx) calls the setup API for credential-free UniFi HTTPS checks, discovery and selected destination inspection. The [verification flow](../../../web/src/dns-verify.tsx) reuses the reviewed record and lookup APIs. No issuer, controller or IAM grant changes are necessary. See the [operator procedure](../../dns.md#add-private-or-public-dns).

To enable the [AWS quick-create link](../../../web/scripts/route53.mjs), configure `CLUSTERDESK_ROUTE53_TEMPLATE_URL` for the web build with a readable regional HTTPS S3 path-style URL ending in `.json?versionId=<immutable-version>`. The build rejects redirects, additional query parameters, credentials, unversioned objects and bytes differing from [the reviewed IAM template](../../../web/src/route53-access.json). Leave the variable unset to use the guided download and upload path. No template is published by the build.

For proposed additions after 1.1.0, see [Guided onboarding for additional ExternalDNS providers](external-dns-provider-onboarding.md).

## Proposed administrator experience

| Step | Administrator sees | Cluster Desk handles |
| --- | --- | --- |
| 1. Install | **Marketplace → ExternalDNS → Install** shows the target cluster, required permissions, controller ownership and resources retained on removal. | Verify the signed application, detect existing controllers and check the shared DNSEndpoint API. Reuse compatible infrastructure. A bare installation publishes nothing. |
| 2. Add provider | **Networking → DNS → Add provider** offers provider cards, a profile name and **Connect existing** for detected installations. | Show the owner and capabilities. Never create a second writer for an existing authority. |
| 3. Connect | Open the provider’s approval page or select an existing credential. If needed, guide key creation and accept it once over HTTPS. | Keep the draft while the administrator switches tabs. Verify identity and access server-side. Report expired approval, denied access and connection failure separately. |
| 4. Choose where to publish | Pick a hosted zone or a UniFi site and suffix. Show the account, stable ID and **Private** or **Public** on each choice. | Verify authority, source filters and competing controllers. Default new profiles to dedicated DNSEndpoints and a restricted namespace. Preserve existing source types on migration. |
| 5. Review and enable | Show the actual names, targets and ownership records the controller would change. Require explicit approval for public publication. | Run a dry run, recheck the plan at confirmation and apply once through the current owner. Stop if existing sources would cause unexpected changes. |
| 6. Verify | Distinguish **Connected**, **Controller ready** and **DNS answer verified**. Offer **Create first record**, **Retry**, **Reconnect** and **View activity**. | Track reconciliation, check the intended resolver and show propagation delays. A successful login or running Pod alone cannot prove publication. |

An empty profile can be ready before it has a record to verify. Never create a public test record silently. Preserve completed steps on cancellation or retry. Confirm the account, site or zone again after reauthorization.

## Provider feasibility

### Amazon Route 53 · Browser approval and zone selection

AWS supports [interactive OAuth](https://docs.aws.amazon.com/signin/latest/userguide/oauth-sign-in-overview.html), but [the supported service list](https://docs.aws.amazon.com/signin/latest/userguide/oauth-services-supporting.html) excludes Route 53. A **Connect AWS** button is feasible. The running controller needs renewable AWS credentials after the administrator closes the browser.

**Recommended flow for an account without a connection**

1. Present the exact permissions and open a [CloudFormation quick-create link](https://docs.aws.amazon.com/AWSCloudFormation/latest/UserGuide/cfn-console-create-stacks-quick-create-links.html) to a reviewed, version-pinned template in S3. The administrator signs in to AWS and approves creation of the scoped identity. AWS permissions to create the stack and IAM resources are prerequisites.
2. Use the [CloudFormation hosted-zone parameter](https://docs.aws.amazon.com/AWSCloudFormation/latest/UserGuide/cloudformation-supplied-parameter-types.html) to offer a dropdown before Cluster Desk has any AWS access. Start with one zone per profile. Scope writes to its ID and [restrict names, types and actions](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/specifying-conditions-route53.html), including only the necessary TXT ownership records. Do not grant deletes for the initial upsert-only profile.
3. Return to the saved wizard. For a self-hosted installation, allow pasting one non-secret connection descriptor from [stack outputs](https://docs.aws.amazon.com/AWSCloudFormation/latest/UserGuide/outputs-section-structure.html) containing the role and resource identifiers. Verify the identity and selected zone against AWS. A quick-create link does not provide an OAuth callback. Automatic return needs a separately authenticated pairing mechanism.
4. For an already authorized account, populate the picker inside Cluster Desk using paginated [ListHostedZones](https://docs.aws.amazon.com/Route53/latest/APIReference/API_ListHostedZones.html). Distinguish public and private zones with identical names. When account-wide listing is denied, use the specifically authorized zone ID. A newly selected zone requires corresponding write authorization. Never infer access from its appearance in a list.

**How the controller keeps working**

| Environment | Recommended approach | Remaining proof |
| --- | --- | --- |
| Cluster with a trusted OIDC issuer | Bind an IAM role to the exact service account and audience. Exchange projected tokens for [temporary STS credentials](https://docs.aws.amazon.com/STS/latest/APIReference/API_AssumeRoleWithWebIdentity.html). | AWS must reach [issuer discovery and signing keys](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_providers_create_oidc.html). Never assume a private K3s issuer qualifies. |
| Private K3s without a public issuer | Prototype [IAM Roles Anywhere](https://docs.aws.amazon.com/rolesanywhere/latest/userguide/trust-model.html) using a dedicated certificate identity. CloudFormation can provision the [trust anchor](https://docs.aws.amazon.com/AWSCloudFormation/latest/TemplateReference/aws-resource-rolesanywhere-trustanchor.html) and [profile](https://docs.aws.amazon.com/AWSCloudFormation/latest/TemplateReference/aws-resource-rolesanywhere-profile.html). | Prove unattended [credential refresh](https://docs.aws.amazon.com/rolesanywhere/latest/userguide/credential-helper.html) in the pinned controller image, certificate issuance, key isolation, rotation and revocation on both architectures. This is a development project. |
| Existing Kubelab deployment | Keep the existing credential reference and IAM restrictions during migration. For an initial standalone fallback, allow a dedicated restricted key entered once through the UI where policy permits. | Demonstrate revocation and rotation. Explain long-lived key exposure before accepting it. Never request root credentials or return keys in stack outputs. |

A hosted broker could assume [cross-account roles with unique external IDs](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_roles_common-scenarios_third-party.html). It adds a remote service and a new trust relationship. Keep the self-hosted design independent of it.

### UniFi · Private DNS

Use the existing [community webhook 0.10.14](https://github.com/home-operations/external-dns-unifi-webhook/blob/0.10.14/README.md) as the test baseline. It uses the official Network Integration API and specifies UniFi OS 5.x, Network 10.3.58 and ExternalDNS 0.21.0 as minimums. Pin the tested build. The [current project documentation](https://github.com/home-operations/external-dns-unifi-webhook) describes a different, undocumented static DNS endpoint. Requalify API behavior before upgrading.

Guide the administrator through creating a key in the UniFi web console or selecting an existing credential. Local and cloud keys differ. Require a trusted certificate or a private CA for local connections. Load [sites](https://developer.ui.com/network/v11.0.97/getsiteoverviewpage), bind the selected site UUID and check its [DNS policies](https://developer.ui.com/network/v11.0.97/getdnspolicypage). Ask for a private suffix. The reviewed APIs expose sites and DNS policies, with no equivalent hosted-zone picker identified. Start with A records and reject wildcards. The webhook uses an API key. No delegated browser consent flow was verified.

### GoDaddy · Defer production support

[Chart 1.23.0](https://github.com/kubernetes-sigs/external-dns/blob/external-dns-helm-chart-1.23.0/charts/external-dns/Chart.yaml) defaults to ExternalDNS 0.23.0. Its [GoDaddy provider](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/provider/godaddy/godaddy.go) calls Domains v1 and its [client](https://github.com/kubernetes-sigs/external-dns/blob/v0.23.0/provider/godaddy/client.go#L209) sends a classic key and secret. [GoDaddy’s authentication reference](https://developer.godaddy.com/en/docs/api-users/auth) marks classic keys deprecated for Domains through 2026 and requires a personal access token for v3. Require a verified compatible upstream release or a separately qualified webhook before enabling this profile.

Guide token creation in the provider portal. Request only [domain reads and DNS changes](https://developer.godaddy.com/en/docs/api-users/domains/manage/dns). Check account eligibility, [list registered domains](https://developer.godaddy.com/en/docs/references/rest/domains/v3/list-domains), then verify [zone access](https://developer.godaddy.com/en/docs/references/rest/domains/v3/list-dns-records) and authoritative nameservers before offering a domain. [Domain Connect OAuth](https://www.godaddy.com/resources/news/domain-connect) covers approved DNS templates. It does not establish ongoing authority for arbitrary ExternalDNS reconciliation.

### Provider activity and brand assets

For Route 53, start with a link to the relevant [CloudTrail events in US East (N. Virginia)](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/logging-using-cloudtrail.html). Offer in-app [Change History](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/hosted-zone-change-history.html) for Advanced hosted zones with explicit read access. [Public DNS query logs](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/query-logs.html) answer a different question and require configuration. Leave them off by default. Keep audit access separate from controller credentials. Restrict and redact events before display.

Link to [UniFi System Logs](https://help.ui.com/hc/en-us/articles/33349041044119-UniFi-System-Logs-SIEM-Integration) or offer an optional existing SIEM integration. [GoDaddy’s Domain Protection Activity Log](https://www.godaddy.com/en-uk/help/what-is-domain-protection-32311) covers DNS edits and deletions for protected domains. Link to it when available. Neither source establishes a complete pull API for DNS audit events. Label controller logs separately.

Include approved provider artwork in the signed package with provenance, digest and usage terms. Use the provider name and a neutral icon where rights are unclear. Check [AWS trademark terms](https://aws.amazon.com/trademark-guidelines/) for the specific asset and use. [Ubiquiti’s trademark guidelines](https://dl.ui.com/compliance/Trademark_Guidelines_v2.pdf) distinguish the corporate logo from limited descriptive uses of product marks. [GoDaddy reviews permission requests individually](https://www.godaddy.com/en/legal/agreements/brand-guidelines-and-permissions).

## Current boundaries

| Component | What it does today |
| --- | --- |
| [Networking → DNS](../../../web/src/dns.tsx) | Reads destinations from the host. [Helm](../../../deploy/chart/templates/deployment.yaml) maps `dns.destinations` to `CLUSTERDESK_DNS`. Changing enrollment requires a rollout. The independent CoreDNS pod zone shares this workspace. |
| [DNS API](../../../internal/app/dns.go) | Serves destinations, records, review, apply and lookup under `/api/v1/dns`. Scoped readers get inventory only. Administrators can review changes according to the destination mode. Git produces a fragment for the owner to merge. Direct mode requires write access, exclusive authority and a fresh, single-use review. |
| [ExternalDNS adapter](../../../internal/app/dns_external.go) | Inspects controller Deployments, filters and selected Kubernetes sources. Existing Services and Ingresses stay with their owners. Only eligible standalone DNSEndpoints can be edited here. Resolver checks sample an answer. Cluster Desk does not enumerate provider zones or hold provider credentials for this workflow. |
| [Kubelab enrollment](https://github.com/zoom-jaredallen/kubelab/blob/c7a06940c8ec2338a6cde8cd149ff01e78c1c8d0/clusters/k3s-radxa-cluster/apps/cluster-desk/helmrelease.yaml#L165-L207) | Both destinations use Git, A records and the `cluster-desk` endpoint namespace. The [admission policy](https://github.com/zoom-jaredallen/kubelab/blob/c7a06940c8ec2338a6cde8cd149ff01e78c1c8d0/clusters/k3s-radxa-cluster/infra/external-dns-route53/endpoint-policy.yaml) reserves selected endpoint writes for the Flux Kustomization controller and rejects dual labels. |
| Marketplace | Neither the [candidate catalog](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/abb7607f3d191456d9fd52c245a862f1fa0e7e55/catalog.yaml) nor [bundled controller index](../../../internal/catalog/curated/index.json) includes ExternalDNS. [Signed viewers](../../modules.md) support read-only projections. They cannot supply the existing reviewed operations. |

Both Flux HelmReleases use chart **1.23.0**, the legacy annotation prefix, distinct selectors and TXT identities, and `upsert-only`. Preserve these details during comparison. The version is a migration baseline, subject to independent chart review.

| Release in `external-dns` | Sources | Controls to preserve |
| --- | --- | --- |
| [external-dns-unifi](https://github.com/zoom-jaredallen/kubelab/blob/c7a06940c8ec2338a6cde8cd149ff01e78c1c8d0/clusters/k3s-radxa-cluster/infra/external-dns-unifi/helmrelease.yaml) | Service, Ingress, DNSEndpoint | Private webhook sidecar, internal selector, ignore ingress TLS names, existing API key reference. Resolve the lab TLS verification exception before general release. |
| [external-dns-route53](https://github.com/zoom-jaredallen/kubelab/blob/c7a06940c8ec2338a6cde8cd149ff01e78c1c8d0/clusters/k3s-radxa-cluster/infra/external-dns-route53/helmrelease.yaml) | Service, DNSEndpoint | Public opt-in, public selector, exact zone, four-name allowlist aligned with IAM, existing AWS Secret references. An allowed name need not be active. |

## Why a template alone is insufficient

The [v1alpha1 ApplicationTemplate](../../../sdk/marketplace/application/types.go) describes a Helm distribution, profiles and permissions. The [pack command](../../../cmd/deskapp/application.go) renders the selected scenario and calls [Inspect](../../../sdk/marketplace/application/inspect.go). That checker rejects runtime API access, elevated access and dependencies. It requires a tokenless workload and excludes RBAC and CRD objects. ExternalDNS must authenticate to Kubernetes to watch its sources. Precreating RBAC alone cannot fix this.

The [host assessment](../../../internal/app/application_evidence.go) expects a serving workload or a suspended job. A metrics Service cannot establish publication. The [private pilot](private-installation.md) covers new releases through K3s or direct Flux outside Git reconciliation. Production dispatch remains disabled. The [signed directory](phase-04.md) authenticates packages by digest through a signed root. A separate operator approval and target qualification govern installation.

## Required changes in delivery order

1. **Finish independent CoreDNS setup.** Retain the built-in pod destination when ExternalDNS is absent, unhealthy, disabled or removed. The [current bootstrap](../../../internal/app/dns_core.go) produces a handoff. Add an authorized UI action to create or merge only the reserved keys in `coredns-custom` through the correct owner. Validate the K3s import and resolver, preserve forwarding, check revisions and maintain the SOA serial. Do not require Marketplace trust or external credentials. Keep the scope to managed pod zones.
2. **Implement one app with repeatable profiles.** Give `external-dns` one signed identity, version, Installed entry and update path. Extend [candidate packaging](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/abb7607f3d191456d9fd52c245a862f1fa0e7e55/scripts/candidates.py) to bind every supported provider variant to its exact chart, images, ARM64 and AMD64 digests, deterministic render and test evidence. Separate publisher-defined provider choices from administrator-created profiles. Keep secrets and customer settings outside signed artifacts. Update the SDK, schema, CLI, host, OpenAPI and generated clients together.
3. **Store profiles without a host rollout.** Add authorized create, test, discover, review, enable, rotate, pause and disconnect operations. Persist a stable profile ID, provider, external account and zone or site IDs, audience, credential reference, ownership, release identity and revision. Project these into [DNS bindings](../../../internal/app/dns_config.go) alongside existing operator-managed entries. Retain collision checks and account for the current 12-destination limit. Isolate errors per profile and preserve CoreDNS. Use one independently reconciled controller per authority, with unique selectors and TXT owner. Keep the shared CRD outside individual profile removal.
4. **Remove the operator file and terminal steps.** Ship verified catalog discovery and an isolated installer with explicit, narrowly scoped authorization. Add an ExternalDNS-specific render checker for source-specific reads, endpoint status updates, named service accounts, shared CRD compatibility and admission controls. Keep ordinary application checks unchanged. Replace manual per-install artifacts with policy-bound review and independently verifiable target evidence. Do not give the browser a signing key or blanket cluster privileges. Handle credentials in an isolated connection service with write-only input, secret references and rotation. Limit provider requests to approved endpoints. Never put credentials in logs, URLs, Helm values, Git plaintext or browser storage.
5. **Complete both ownership paths.** On standalone K3s, submit the approved release and prerequisites, then track health and recover partial installs. In GitOps, extend [Git integration](../../git-integration.md) to prepare the appropriate DNS, enrollment, encrypted credential and release changes, submit through the authorized repository workflow and track the exact Flux revision. Include browser setup for repository access and verified sealing keys. Honor required reviews and never bypass branch protection. Detect existing controllers first. Preserve current release names, source selection, TXT ownership and restrictions. Treat unknown ownership as a blocker.
6. **Ship private and public profiles against isolated test zones.** Prove UniFi key and site selection, then Route 53 access after browser closure and credential expiry. Add GoDaddy only after verifying token support, account eligibility and record ownership. In every case use [the existing workspace](../../../web/src/dns-navigation.ts) for record review and lookup. Keep DNS authorization on the server.

## Release checks and recovery

- On a clean K3s installation, an administrator can set up a pod zone, create a record and verify it entirely in the browser. Repeat after removing ExternalDNS. Preserve ordinary Service lookups and existing forwarding.
- Install one signed app and create two independent profiles from a browser on ARM64 and AMD64. Test a second account, same-name public and private zones, partial permissions, cancellation, restart, expired identity, revoked trust and rollback. Fail if any administrator step requires a shell, editing YAML or handling signing files.
- Prove both direct and GitOps flows. Reject an altered package, missing prerequisite, stale review, conflicting selector, unauthorized name or duplicate writer. Exercise a failed reconciliation and resume the same request without creating a second release.
- Verify each approved answer from its intended resolver, inspect TXT ownership and confirm no cross-publication. Pausing or disconnecting must stop the intended writer without disturbing peers. Show retained records and revocation instructions. Removing a source under `upsert-only` can leave A and TXT records. Never delete shared CRDs, existing controllers or provider data implicitly.

## Review evidence

Reviewed Cluster Desk `4f5f957`, candidate catalog `abb7607` and Kubelab `c7a06940`. Existing tests passed with Go 1.26.4 and Python.

```sh
# cluster-desk
go test -count=1 ./internal/app -run '^TestDNS'
go test -count=1 ./sdk/marketplace/application ./internal/catalog

# kubelab
python3 -B -m unittest discover -s tests/infra -p '*dns*.py'
```

The original feasibility review covered source and declared configuration. The [qualification record](external-dns-qualification.md) documents subsequent tests. The acceptance scenarios above remain proposed.
