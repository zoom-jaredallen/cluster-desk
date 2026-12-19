# App Marketplace design and delivery plan

**In progress · Updated 17 December 2026 · Cluster Desk product and engineering lead**
Baseline: RC57, code at `0897bca` and qualification notes at `78201e6`. Implementation started on RC64. See the [phase ledger](#phase-ledger).

## Decision and definition of done

ExternalDNS is a separate controller package. Keep Discover unchanged. Offer setup through Infrastructure, Marketplace search and DNS → Domains. See the [ExternalDNS plan](app-marketplace/external-dns.md), [provider onboarding](app-marketplace/external-dns-provider-onboarding.md) and [qualification record](app-marketplace/external-dns-qualification.md).

Build the Marketplace around versioned application templates. An operator should be able to find Jellyfin, select two existing volumes, understand who can reach it, install it, play a test video and remove it without losing media. A maintainer should be able to deliver the next app through a catalog pull request without changing or rebuilding Cluster Desk, provided it uses supported controls and permissions.

The [Deployment Planning and Compatibility Engine](#deployment-planning-and-compatibility-engine) turns [application requirements](#application-template-schema), verified chart capabilities, live cluster evidence, administrator policy and user preferences into a reviewable deployment. Success means an operator can explain why the proposed configuration fits, identify any limitations and confirm that the intended task works afterwards.

**Native Helm decision · 18 December 2026.** Prefer the unmodified official chart through K3s Helm. Require separate evidence for each delivery controller. [Native Seerr qualification and the optional Flux handoff](app-marketplace/upstream-helm.md) cover both architectures, the guided defaults and the phase 2 ownership checks.

**Helm setup decision · 17 December.** Preserve Discover. The owner selected editable Helm values in YAML and read-only rendered manifests. Default new installs to the newest compatible, verified stable chart and identify newer upstream releases. The selected workflow uses guided setup with optional Helm values YAML and read-only defaults.

The first release needs **at least 20 distinct, usable home-lab applications** in a separate official Git repository. Require a project-published or explicitly endorsed, actively maintained Helm chart and a working Linux ARM64 and AMD64 profile for each. Track infrastructure separately. Plan for hundreds of apps from the first schema. A chart render, catalog row or second configuration of one app cannot earn another place in the count.

A release qualifies when the following checks have evidence.

- An operator completes each advertised profile’s first useful task, upgrade, recovery and removal on native ARM64 and AMD64 nodes for every supported installation path. Record any hardware, controller or external service prerequisites.
- The [reference cases](#schema-and-planner-acceptance-cases) pass before schema adoption and again against the live planner. A blocked or unverified plan cannot reach the installer.
- The same package works from the preview tool and the product. The release records the exact chart, images, values, responsibilities, permissions, tests and recovery procedure.
- An administrator can distinguish available, blocked, unverified, installing, healthy, accessible and failed states. Losing a repository leaves installed workload management available.
- The UI review, scalability, compatibility, independent review and rollback gates below pass. An authorized release coordinator publishes a verifiable catalog and proves a catalog-only update on an unchanged host build.

**Start with Phase 0.** Work one phase at a time. Use the [phase ledger](#phase-ledger), [design review](#design-review-for-every-ui-change), [candidate list](#official-catalog-candidates) and [verification matrix](#verification-matrix) throughout. Treat the proposed names, limits and APIs below as design decisions to test. This document creates no repositories, deployments or permissions.

## Starting point

| Observed in RC57 or its qualification record | Design consequence |
| --- | --- |
| [Showcase](../../web/src/market-showcase.tsx), [app definitions](../../web/src/market-charts.ts) and [configuration form](../../web/src/market-apps.tsx) name three apps. The [server](../../internal/app/market_apps.go) recognizes their exact settings and chart versions 1.0.0 and 1.1.0. | Keep the existing read and recovery path. Move new listings, inputs and supported operations into a common contract. |
| [Signed repositories](../registry.md) supply inventory. [Viewer and controller trust](marketplace-platform.md) have separate scopes. [Helm releases](../platform.md) already offer a scoped Flux path. | Introduce an explicit application installation policy. Importing a directory, enabling a viewer or matching a name cannot authorize execution. |
| Built-in accounts use embedded K3s HelmChart archives. Flux checks a specific Ready `flux-system/cluster-desk-apps` source at RC43. [Runtime](../../internal/app/market_runtime.go) expects one Deployment. [Publishing](../../internal/app/market_publish.go) assumes bundled selectors and ports 80 or 8123. | Separate source, reconciler, resources and access. Support named Services and multiple workloads. A submitted Helm request only establishes acceptance. |
| [Application recovery](../application-recovery.md) covers the bundled recipes. NGINX is a welcome page, Pi-hole supplies in-cluster DNS and Home Assistant needs manual integrations. [Existing profiles](../helm-applications.md) omit household DNS exposure, LAN discovery and host devices. | Explain limits before installation. Keep the three available to existing owners as **Legacy**. Retain their pinned archives, source, ownership checks, backups, links and removal flow. Do not automatically replace them with a similarly named upstream release. |
| The readiness review matched six published archives and three dual-platform image indexes. [RC43 qualification](../candidate-qualification.md#15-rc43-helm-applications) exercised all three via the ARM64 controller and NGINX via the Flux UI. The original shortlist covered 21 rendered charts and 32 image references for 20 candidates. | Reproduce the reported failure before attributing a cause. Verify actual reachability, native runtime, upgrades and restores independently. Recheck every candidate at intake. |

Build on the [developer experience proposal](marketplace-developer-experience.md), [architecture](architecture.md), [client register](clients.md) and [project interface standards](../../DESIGN.md). Keep VM images, resource viewers, controller installation and arbitrary manifest editing outside the application template contract.

## Template and installation model

Borrow the small, reusable forms and source separation from [Portainer custom templates](https://docs.portainer.io/user/docker/templates/custom), the [app template format](https://docs.portainer.io/advanced/app-templates/format) and [Kubernetes templates](https://docs.portainer.io/user/kubernetes/templates/add). Use typed assignments into Helm values. The host renders the controls, enforces policy and decides which actions exist.

| Object | Identity and responsibility |
| --- | --- |
| Catalog release | Publisher, repository, positive revision, signer fingerprint and signed content digest. Contains compact searchable summaries and references to immutable packages. |
| Application template | Publisher, repository, application ID, template version and digest. Describes a purpose, a pinned chart, supported profiles, questions, expected resources and evidence. Template version, chart version, upstream app version and catalog revision evolve independently. |
| Profile | Named subset of a template with fixed values, editable inputs, requirements and qualification results. Start with a private CPU-only profile. Add hardware acceleration or alternate databases only with independent evidence. |
| Installation | Cluster identity, namespace UID, release name and live owner UID. Record exact package and profile, reconciler, normalized settings references, rendered resource inventory, operation ID and prior known-good revision. Preserve history outside the discovery index. |
| Personal preset | A private reference to an approved package version plus an allowlist of non-sensitive preferences. Require new bindings at deployment. Never grant extra capabilities through a preset. |

### Chart defaults and guided setup

Start with the official chart. The catalog should store the smallest set of overrides that makes a supported home-lab installation persistent, private and usable. Record the reason for each override. Keep existing defaults for unrelated options. Qualify the rendered result, including enabled subcharts. A new application that fits a supported workload and access model should need only catalog files and qualification evidence.

| Decision | Default experience | Advanced or separate review |
| --- | --- | --- |
| Database | Prefer a supported embedded database for one instance. Otherwise use a supported bundled database when its lifecycle and resource needs fit the target. Show what will be installed and where data will live. | Offer an existing database when required or requested. Explain the reason if the bundled option is unsuitable. A change to an installed database requires a migration plan and verified backup. |
| Credentials | Resolve approved existing references automatically. Keep raw credentials out of Helm values, previews and activity. Explain any missing prerequisites before installation. | Provisioning or rotation requires a separately supported workflow. A chart that generates a credential must have verified ownership, persistence and upgrade behavior. |
| Storage and access | Show the recommended persistent layout, space request, exposure and intended access method. Ask only for missing choices with consequences for the user. | Keep chart settings in optional Helm values YAML and rendered manifests read-only. Replan changed values, including changes to subcharts, permissions and data retention. |
| Maintenance | Preserve the selected storage engine, access method and data. | Never silently replace an existing database during a chart update or treat a database change as a normal Helm rollback. |

Gitea's home-lab profile uses its supported SQLite mode with one volume. Its HA PostgreSQL and Valkey cluster defaults add unnecessary workloads for that profile. The authentik chart can create PostgreSQL for a disposable lab. Its [upstream guide](https://docs.goauthentik.io/install-config/install/kubernetes/) recommends a separately managed database for production. Immich's pinned chart does not bundle PostgreSQL. Check required extensions and versions before offering a database there.

**Acceptance.** Compare an unmodified chart render with the recommended profile. Account for every added or removed workload, claim, permission and listener. A user with valid prerequisites must be able to install without editing YAML, typing the application name, or answering database tuning questions. Verify that the default and equivalent advanced values produce the same plan and that changing the database invalidates the prior review. Keep chart-specific health and recovery tests with the catalog or test fixtures. Add host behavior only for reusable Kubernetes capabilities. Preserve Discover in both themes.

### Application template schema

The publisher describes supported ways to run the application. Cluster Desk owns placement checks, exposure decisions, authorization, rendering and execution. The operator chooses the desired outcome. A recommendation has to satisfy all three.

Use `marketplace.clusterdesk.local/v1alpha1` for the proposed template contract. Keep the existing signed v1 inventory format. Its `artifact` and `digest` reference a package with strict canonical JSON, a lock file, rendered inventories, qualification evidence and documentation. Author in YAML. The packaging tool resolves references and rejects unknown fields, duplicate IDs, ambiguous bindings and unsupported schema versions before signing.

| Field location | Authored guidance | Generated or independently checked |
| --- | --- | --- |
| `metadata` | ID, template version, title, one or two plain-text sentences, categories, official website, optional project icon and documentation | Verify publisher, direct HTTPS link, asset provenance and permission. Use a local fallback |
| `spec.distribution` | Upstream chart repository, chart name, exact chart version and archive digest | Record appVersion independently when available. Source ownership, maintenance, OCI manifest and chart layer where applicable, subcharts and all image indexes in the lock |
| `spec.compatibility` | OS, architectures, host and Kubernetes constraints, supported reconcilers | Actual image platforms, served APIs, renderer and installed versions |
| `spec.deployment` | Optional documented Helm chart namespace default, isolation preference, allowed namespace choices, named profiles and intended workloads | Live namespace policy, UIDs, workload inventory and ownership |
| `networking` and `tls` per profile | Named endpoints, required protocols, supported routes, audience preferences, termination and renewal behaviour | Rendered ports, controller capabilities, address scope, DNS and certificate evidence |
| `resources` and `storage` per profile | Workload assumptions, supported minimums, recommendations, volume roles, mount mode, access, capacity and retention | Effective requests and limits, schedulable candidates, topology and measured usage |
| `configuration` and `credentials` per profile | Typed inputs, fixed values, ConfigMap and Secret contracts, approved generation or reference methods | Effective settings, required key availability where authorized and reference identities |
| `dependencies` and `permissions` per profile | Capability requirements and expected host, installer and runtime access | Dependency graph, rendered access diff, cluster policy and effective authorization |
| `health`, `lifecycle` and `experience` per profile | Workload expectations, checks, migration and recovery rules, user and admin destinations, first-run steps and troubleshooting | Observed readiness, reachable destinations, retention and tested restore results |
| `qualification` per profile | Test scenario IDs and known exclusions | CI evidence bound to profile, chart, resolved images, settings, platform and reconciler. Only the promotion process can mark a profile qualified. |

Each `spec.deployment.profiles[]` entry is a complete deployment choice with a stable ID. Do not introduce inheritance or a general-purpose expression language. A required fact cannot disappear through omission. Empty lists explicitly mean no items. Missing optional measurements mean unknown. Unspecified capabilities remain unavailable. Profiles with materially different storage, hardware or privilege requirements need separate evidence.

### Jellyfin authoring example

This candidate illustrates a CPU-only profile with private access by default for direct playback. The requested CPU and memory are fixture inputs for testing the renderer. Minimum and recommended sizes still need measurement. The package must pass qualification before the catalog offers it for installation.

```yaml
apiVersion: marketplace.clusterdesk.local/v1alpha1
kind: ApplicationTemplate
metadata:
  id: jellyfin
  version: "1.0.0"
  title: Jellyfin
  description: Stream an existing media library to home devices.
  categories: [Media]
  documentation: https://github.com/jellyfin/jellyfin-helm
spec:
  distribution:
    repository: https://jellyfin.github.io/jellyfin-helm
    name: jellyfin
    version: "3.7.0"
    archiveDigest: sha256:d649534398b4e04f08ab6a38f7344f09ac7d6d9767dc000820c7e61d9f7a8b8b
  compatibility:
    os: linux
    architectures: [arm64, amd64]
    reconcilers: [k3s, flux]
  deployment:
    namespace:
      suggestedName: jellyfin
      preferredIsolation: dedicated
      choices: [existing, create]
    profiles:
      - id: direct-play
        resources:
          workload: Single direct stream without transcoding
          minimum: null
          recommended: null
        storage:
          - {input: config, purpose: settings, mount: /config, readOnly: false}
          - {input: media, purpose: library, mount: /media, readOnly: true}
        configuration:
          inputs:
            - id: config
              label: Jellyfin settings
              help: Choose a dedicated writable volume.
              type: existingFilesystemClaim
              required: true
              valuesPath: [persistence, config, existingClaim]
            - id: media
              label: Media library
              help: Choose the volume containing your movies and music.
              type: existingFilesystemClaim
              required: true
              valuesPath: [persistence, media, existingClaim]
          distinctInputs: [[config, media]]
          fixedValues:
            image:
              tag: "12.4@sha256:fea863d0cd9ec445985d9c75fc6ed64e38a1d2766cf0c250a33d553f4fc1b771"
            persistence:
              media: {readOnly: true}
            resources:
              requests: {cpu: 500m, memory: 512Mi}
            serviceAccount: {automount: false}
            service: {type: ClusterIP}
        credentials: []
        dependencies: []
        networking:
          endpoints:
            - id: web
              applicationProtocol: http
              ports: [{servicePortName: service, servicePort: 8096, transport: TCP}]
              defaultAudience: cluster
              options:
                - {id: internal, audience: cluster, serviceType: ClusterIP, route: none, tls: offInternal}
                - {id: home, audience: lan, serviceType: ClusterIP, route: ingress, tls: edge}
              preferred: {cluster: internal, lan: home}
        tls:
          - {id: offInternal, termination: none}
          - id: edge
            termination: ingress
            certificateSources: [existingSecret, certManager]
            renewal: controllerReload
        permissions:
          hostReads: [persistentvolumeclaims, services, deployments.apps]
          installerResources: [deployments.apps, services, serviceaccounts]
          runtimeApiAccess: false
          elevatedAccess: []
        health:
          workloads: [{kind: Deployment, count: 1}]
          checks: [{endpoint: web, type: http, path: /health}]
        lifecycle:
          retainExistingClaims: [config, media]
          backupInputs: [config]
        experience:
          destinations: [{id: open, endpoint: web, path: /, audienceRole: user}]
          onboarding: [Create an administrator privately, Add /media as a library, Test playback]
        qualification:
          scenarios: [direct-play, restart, restore-settings]
          exclusions: [hardware-transcoding]
```

The [Jellyfin chart](https://github.com/jellyfin/jellyfin-helm) fixture must render one ServiceAccount with token automount disabled, a ClusterIP Service on 8096, one Deployment, writable `/config` and read-only `/media`. The `home` option leaves that Service private and proposes a separate host-managed Ingress with TLS. Qualify each option independently. Never infer the LAN path works from the internal render. A profile's installer declaration covers the chart. The host must add its own route, certificate, storage and DNS permissions to the complete review.

### Field contracts for the authoring kit

Use explicit, typed references. The following fragments describe individual records in the profile. They illustrate field names and constraints for the Phase 1 schema tests. They are independent of the Jellyfin example.

| Record | Required meaning and validation |
| --- | --- |
| `resources.minimum` and `resources.recommended` | Supply `scope` (per Pod or whole installation), CPU, memory and storage quantities for the stated workload. Compare like scopes. Reject a recommendation below its minimum. Link resource evidence to the tested workload and hardware. |
| `networking.endpoints[].ports[]` | Require `servicePortName`, `servicePort` and `transport`. Check the rendered target port separately. A DNS profile can declare `fixedClientPort: 53` and `stableAddress: true` on its endpoint with distinct TCP and UDP port names. |
| `tls[]` | Reference by ID. A native TLS option includes `secretType`, `certificateKey`, `privateKey`, mount references and `renewal`. Certificate source can be an existing Secret or issuance through cert-manager. Renewing a Secret must not imply that a process has reloaded it. |
| `credentials[]` | Declare `id`, `purpose`, `sources`, `requiredKeys`, `secretNamePath`, `retainOnUninstall` and `rotation`. A generated Secret must have an approved recovery mechanism. Allow only a name reference at the bound Helm path. |
| `configuration.inputs[]` | For a `configMapRef` declare the keys, scope, `valuesPath` and reload requirements. Enforce the same typed paths and explicit consent for creation as for existing storage. |
| `dependencies[]` | An MQTT broker can use `{id: mqtt, kind: service, capability: mqtt-broker, class: required, providers: [installedApplication, externalService]}`. Conditional entries use `when` with one typed field ID and an equality test. Reject unknown providers, free-form expressions and cycles. |
| `experience.destinations[]` | A separate admin link can declare `{id: admin, endpoint: management, path: /admin, audienceRole: administrator}`. The endpoint must exist. Generate links from the actual verified scheme, host, port and base path. |

The compiler generates an inventory of the full permission rules for each action and option. The short author declarations identify the expected resources and privilege boundary. Never synthesize an RBAC grant from that shorthand. If discovery or verification requires additional host reads, the platform contract must identify those separately from app-specific requests.


### Endpoint, certificate and discovery rules

Ask **who needs access to each endpoint** before offering implementation choices. Keep cluster, home network, VPN and public access distinct. Default to the narrowest functional scope. Require explicit choices for broader access, including LAN. Retain unsupported options in the explanation with the blocking reason. Advanced selections pass through the same checks.

- An endpoint declares a stable ID, application protocol, one or more named Service ports and transports, fixed client port and stable address requirements where needed. Bind by release ownership, Service identity and port. A shared port name across Services requires a unique selector. Ambiguity blocks the option. Check all endpoints together for collisions and shared exposure. If changing one Service would also expose an admin port, split the Service through an approved adapter or reject the plan.
- Each option pairs an audience with a [Service type](https://kubernetes.io/docs/concepts/services-networking/service/), optional [HTTP route](https://kubernetes.io/docs/concepts/services-networking/ingress/) and TLS policy. Use a reviewed chart binding for any Service type change. Never substitute a NodePort for a fixed client port or assume a LoadBalancer has a private address. Check provider scope, port availability, allowed sources and [K3s ServiceLB host port conflicts](https://docs.k3s.io/networking/networking-services). Distinguish an expected audience from verified reachability on a client network.
- Model traffic to the app, traffic from the app to local devices, multicast and physical device access separately. For [Home Assistant](https://www.home-assistant.io/integrations/http), review trusted proxies for the UI and test [mDNS](https://www.home-assistant.io/integrations/zeroconf/) and [SSDP](https://www.home-assistant.io/integrations/ssdp/) for discovery. A reachable web page proves neither discovery nor USB access. Offer manual integrations when explicitly selected. Never enable host networking as a fallback.
- Model TLS independently for each endpoint. Allow `none` only where policy permits. Support `ingress`, `application`, `reencrypt` and `passthrough` only with compatible controllers and verified chart bindings. Re-encryption needs a verified upstream identity and trust chain. Passthrough requires an approved controller-specific route. For [cert-manager at ingress](https://cert-manager.io/docs/usage/ingress/) or an existing TLS Secret, check scope, issuer readiness where needed, DNS challenge prerequisites, hostname coverage and client trust. For native TLS describe Secret type, certificate and key names, mounts and [renewal behaviour](https://cert-manager.io/docs/usage/certificate/). Test reload or planned restart. Withhold a trusted HTTPS link until issuance and endpoint checks succeed.
- Describe user and admin destinations with endpoint IDs, authorization roles and relative paths. Resolve only against a verified owned route or address. Reject external schemes, authority-relative paths, credentials and traversal. Role-filtered links do not secure the upstream application. Show private connection instructions or protocol-specific connection details when there is no browser destination. Include onboarding, credential retrieval or reset, known limitations, support links and recovery guidance.

**Two-endpoint test case.** For Pi-hole, request a private HTTPS admin route and a stable household DNS address on both TCP and UDP 53. If only HTTP ingress exists, the plan can explain the working admin route but must block household DNS. A separate cluster-only choice needs explicit acceptance. For [SMB](https://learn.microsoft.com/en-us/troubleshoot/windows-server/networking/direct-hosting-of-smb-over-tcpip), require a usable client path to TCP 445. A browser link or HTTP ingress is irrelevant.

### Placement, configuration and data rules

- **Namespace.** Suggest a dedicated namespace derived from the app ID. Offer an existing shared namespace only when permitted. Explain the trust boundary. Namespace creation requires its own review. Replan with its real UID before installation. Never silently select `default`.
- **Sizing.** Define `minimum` and `recommended` as CPU, memory and storage quantities with workload and scope. A documented minimum is a hard constraint. A recommendation is advisory. Capture measured startup, steady and peak use with hardware, load and sample duration in qualification evidence. Compare these separately with effective Kubernetes [requests and limits](https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/) after defaults, init containers, replicas, overhead, dependent workloads and upgrade overlap. Never translate a recommendation automatically into a hard limit. Publish supported profiles with justified sizing or a reviewed explanation of any inapplicable dimension.
- **Placement.** Evaluate individual eligible nodes using architecture, allocatable capacity less scheduled requests, taints, affinity, extended resources and volume topology. Account for competing replicas, namespace quotas, LimitRanges and storage access modes. Four nodes with 4 GiB free each cannot satisfy one 8 GiB Pod. Respect [delayed volume binding](https://kubernetes.io/docs/concepts/storage/storage-classes/). A feasible plan is an estimate. Recheck actual scheduling and claim binding after dispatch.
- **Configuration.** Bind `configMapRef` inputs to approved names and keys, declare optional defaults, and flag changes requiring a restart. Describe volume purpose, ownership, temporary versus durable data, sharing, requested size, backup and retention. The UI previews which claims survive removal and which data require a separate backup.
- **Credentials.** Declare purpose, required keys, permitted sources (`existingSecret` or `generatedSecret`), allowed binding paths, rotation, retrieval or reset procedure and retention. Validate [attachment rights](https://kubernetes.io/docs/concepts/security/secrets-good-practices/) independently. Metadata alone cannot confirm key presence. Use an authorized key check returning presence only, or report unknown. Creation and rotation need distinct confirmation. Bind the resulting name and UID, never a literal password. Block charts that require exposing sensitive values through this workflow.
- **Dependencies.** Each entry has an ID, kind, capability, version constraints where applicable, permitted providers, classification and any activation condition. Kinds cover application, service, Kubernetes API, controller, storage, hardware, network, external account and configuration. Require `mqtt-broker` for Zigbee2MQTT and allow a compatible existing broker or approved external service. Use typed references and capability probes. A matching display name proves nothing.


### Form and validation rules

1. Allow a bounded vocabulary of text, integers, booleans, enums, quantities and typed references. Each field has an ID, label, help, required flag, legal range or choices and one approved value path. Support simple visibility conditions on earlier fields. Reject unknown types, cycles, duplicate keys, YAML aliases, conflicting paths, unbounded nesting and hidden submitted values.
2. Resolve namespace, existing filesystem claim, Secret reference and storage class through authorized live data. Add hostname, IngressClass, issuer, explicit dependency and device selectors only as their adapters qualify. Never offer an unverified default for a missing reference. Clearing the namespace clears all dependent selections.
3. Begin with pinned chart defaults. Apply the selected profile's fixed values and valid defaults, then allowed answers. Accept Helm values as YAML through the same approved typed paths, including declared advanced-only fields. Preserve unrelated edits, reject unknown paths and locked value collisions, and keep the rendered manifest preview read-only. Reject additional manifests. Validate the effective tree against the chart schema where supplied. Include hooks, init containers, subcharts and generated resources in review. Block dynamic or unresolved outputs that cannot be compared with execution.
4. Keep templates declarative. Prohibit publisher scripts, HTML, CSS, executable expressions, remote form callbacks and arbitrary probe URLs. Bundle sanitized assets. Only approved chart sources and image digests enter the installer. Secret inputs use references. Never embed credential contents in exported plans, Helm values, logs, telemetry or fixtures.
5. Report each requirement as satisfied, missing, incompatible, denied or unknown. Detect dependency cycles and version conflicts. Offer a separate reviewed setup or a link to an existing compatible instance. Never install a dependency silently or take ownership of a shared database. Keep stock K3s useful when optional APIs are absent.

## Deployment Planning and Compatibility Engine

**Decision.** Run the planner in the Go application layer before the installer. Give the developer kit the same pure evaluation rules with synthetic inputs. Keep live discovery in scoped adapters. Only the host can issue a review token. A package recommendation cannot override operator intent, policy or observed constraints.

### Inputs and evaluation order

1. **Collect intent.** Take the exact package digest, action, target cluster and namespace, workload profile, required features, audience per endpoint, typed inputs and optional advanced selections. Allow incomplete drafts. Never infer permission to publish from a preferred method.
2. **Check provenance and scope.** Resolve the pinned template, chart, image inventory, qualification and installation policy. Reject incompatible schema, revoked artifacts or unauthorized targets. Derive allowed reconcilers from ownership. The operator cannot change the owner by changing a form field.
3. **Discover only what the profile needs.** Build a time-stamped snapshot with caller-visible node, storage, quota, network, certificate, hardware and dependency facts. Keep reference UIDs, versions and evidence sources. Bound reads to the selected task, deduplicate checks and cancel obsolete requests. Use no cluster probes while browsing. Record provider, timestamp and freshness limit for each decision. Distinguish a denied discovery call from a known refusal of the requested action. Never treat access denial or a timeout as an absent controller.
4. **Enumerate supported configurations.** Resolve conditional requirements and dependencies by capability. Filter to options satisfying the selected audience, protocol, provider, data and authorization boundaries. Check combinations across endpoints and dependencies. Reject unbounded expansion at packaging time. Start with at most 32 complete options per profile. Show a specific reason for every rejection.
5. **Verify the proposed effect.** Render each remaining candidate in isolation with pinned inputs. Include separately managed resources and calculate placement. Compare declared permissions with required operations, rendered workloads and RBAC, host policy and effective caller and installer grants. Show differences by identity, API group, resource, subresource, verb and scope. Check service account tokens, host access, devices and elevated security settings separately. Any unexplained privilege or unresolved mandatory binding blocks review.
6. **Rank only eligible plans.** Honor explicit supported choices first. Prefer the least privilege and exposure within that audience, reuse compatible existing resources, then prefer qualified template guidance and lower operational cost. Break ties by stable option ID. Show the decisive evidence and trade-offs. Explicitly blocked choices remain blocked until the operator selects an alternative. Never widen access, disable required TLS, mount a different claim or add a controller silently.
7. **Return the plan.** Include chosen and rejected options, reasons, evidence freshness, remediation, effective non-sensitive values, resource and permission diffs, reachability assumptions, dependency order and separate approvals. Repeat the evaluation for changes, upgrades and recovery. Recheck at review and confirmation. After installation, the observer compares actual resources and service tests with the approved plan. The observer records drift and partial outcomes in Activity.

### Decision table

Evaluate each applicable fact as `satisfied`, `missing`, `incompatible`, `denied` or `unknown`. Record skipped conditions separately. Never turn a warning into a pass for a hard constraint.

| Requirement class | Effect on the selected plan |
| --- | --- |
| Required | Only satisfied passes. Explain the missing evidence or corrective action without revealing hidden objects. |
| Conditional | Apply the required rule when the declared feature is selected. If activation cannot be resolved, request input. |
| Recommended | Explain the consequence of proceeding without it. Allow a qualified alternative. |
| Optional | Disable the unavailable feature. If the operator explicitly requires it, reevaluate it as required. |
| Conflicting | Require verified absence of the conflict. A present conflict blocks. A denied or unknown check cannot establish safe coexistence. |

Separate checks possible before dispatch from checks possible only afterwards. For example, verify a compatible private address pool and policy before publishing, then verify the assigned address and client access afterwards. Report the second check as pending. If a mandatory prerequisite cannot be verified before a write, do not defer it to make a plan eligible.

### Plan states and review binding

| Result | Operator sees | Permitted next step |
| --- | --- | --- |
| `needsInput` | Missing audience, setting or binding | Complete the draft and recalculate |
| `blocked` | Violated requirement, forbidden action or known conflict | Resolve the cause or explicitly change intent |
| `unverified` | Evidence for a required check is unavailable or stale | Refresh, obtain authorized verification or choose a supported profile |
| `eligible` | A feasible configuration with reasons, warnings and pending post-install checks | Request a fresh review of that configuration |

Choose the most restrictive known state in the order blocked, unverified, needsInput, eligible. A complete permission denial on the endpoint itself returns 403. Ineligible results have no token or write action. Only label an alternative eligible once its own rendered effects pass verification. When the user has not selected a specific method, an incompatible alternative does not block another eligible option for the same intent.

For a complete plan the planner returns a digest over canonical intent, pinned artifacts, selected options, normalized values, material evidence, resolved identities, policy revision, planner version and rendered effects. Exclude timestamps and volatile usage samples from the digest. Enforce freshness separately. The host recomputes material eligibility on review and confirmation. A changed identity, policy, selected effect or failed constraint invalidates the review. Repeated planning with equivalent inputs yields the same choice and digest.

**Example decision.** A user wants Jellyfin on the home network. The cluster has Traefik but its external audience is unknown. The result is `unverified` with an explanation of the missing scope evidence. An operator can verify the controller's LAN boundaries or choose cluster-only access. With verified LAN scope, valid hostname, trusted TLS source and authorized route creation, recommend a ClusterIP Service plus Ingress. Issuance, actual route assignment and playback remain separate post-install checks.

### Schema and planner acceptance cases

Use these eleven reference applications as versioned contract fixtures before freezing the schema. Exercise each with a passing and failing snapshot. Templates for excluded or legacy products remain synthetic fixtures and never qualify as official catalog entries.

| Fixture | Expected recommendation or action | Counterexample and required result |
| --- | --- | --- |
| NGINX | Route HTTP from an existing LAN ingress to a private Service. | Unknown ingress audience gives `unverified`. No public fallback. |
| Jellyfin | Select separate claims, mount media read-only and use the chosen web audience. | Duplicate claim, wrong access mode or no eligible node blocks. A replaced claim invalidates review. |
| Plex | Mount StatefulSet configuration and advertise the requested reachable media endpoint. | Port conflict or unavailable stable address blocks that option. A private playback test remains separate. |
| Pi-hole | Separate admin HTTPS from stable DNS over TCP and UDP 53. | Missing UDP support blocks household DNS even when the admin page responds. |
| Samba | Provide a verified LAN path for SMB on TCP 445. | HTTP-only ingress or an unusable high client port fails the request. |
| Home Assistant | Test web proxy settings and LAN discovery separately. | Without multicast evidence, block required discovery and offer explicit manual setup. |
| Immich | Verify external database extensions, cache, library, helper images and coordinated recovery. | Missing extension, incompatible database or dependency cycle blocks. No automatic install. |
| Gitea | Independently plan HTTPS, SSH and any approved Secret and ConfigMap bindings. | Denied binding or unreviewed exposure of another port blocks. No credential bytes in results. |
| Zigbee2MQTT | Reuse an authorized broker and a reachable coordinator. | Missing coordinator blocks. Never substitute host access for a network adapter. |
| Beszel | Review Hub and Agent separately and show continuing host access. | A rendered host mount or runtime role exceeding the declaration blocks dispatch. |
| Renovate | Show CronJob schedule, scoped credentials and last observed execution. | No HTTP endpoint is needed. A submitted Job alone cannot mark the task successful. |


## Host contract and trust boundaries

Reuse the current Go server, generated clients, Kubernetes transport, Activity and reviewed changes. Keep `/api/v1/namespaces/{ns}/management/marketapps` intact for legacy releases. Only plan and review scoped actions in an existing authorized namespace. An operator who selects a new namespace completes the separate namespace workflow first. The following paths are proposed additions under `/api/v1`. Draft names and error codes in Phase 0. Freeze the initial contract after the Phase 1 fixture review.

| Operation | Inputs and result |
| --- | --- |
| `GET /marketplace/applications` | Query, category, publisher, architecture, cursor and limit. Return summaries, revision, next cursor and source warnings. Never resolve every chart or make per-row Kubernetes calls. |
| `GET /marketplace/applications/{publisher}/{repo}/{id}/versions/{version}` | Verify the requested digest. Return public metadata, input schema, evidence, installation modes and lifecycle capabilities. Resolve eligible chart choices separately from template history. Fetch details on demand. |
| `GET /namespaces/{ns}/management/app-installs` and `GET …/app-installs/{name}?uid=…` | List scoped installations. On detail, resolve owned objects, current operation, release health, access status, recovery options and history. Refuse replaced UIDs. |
| `POST …/app-installs/plan` | Accept partial intent, audiences and typed answers. Return state, digest, selected option per endpoint, alternatives, evidence, blockers, warnings and pending checks. No token, writes or reservations. |
| `POST …/app-installs/review` | Require complete intent, prior identity for changes and the selected plan digest. Recompute eligibility and reject drift. Return requirements, rendered diff, permissions, retention, exposure, risks, expiry and opaque review token only when eligible. No writes. |
| `POST …/app-installs/confirm` | On explicit Install, submit the same intent and plan digest, automatically bound release name, token and idempotency key. Return an operation reference or a Git proposal. Status 202 means accepted. |
| `GET …/app-installs/operations/{id}/update-plan?uid=…` | Recheck the actor, namespace, controller identity and observed endpoints. Compare the exact installed package with the newest version under the same signed root. Return source proof, declared data and access changes and blockers. Never issue a write token. |
| `GET …/app-installs/operations/{id}` | Return authorized progress, last observed state, redacted failures, next check and recovery actions. Persist a record even after removal. |

Example planning request for `POST /api/v1/namespaces/media/management/app-installs/plan` uses illustrative identity placeholders. The namespace was explicitly chosen. This operator wants a cluster-only deployment.

```json
{
  "action": "install",
  "name": "desk-jellyfin",
  "package": {
    "publisher": "cluster-desk", "repository": "apps", "id": "jellyfin",
    "version": "1.0.0", "digest": "<verified package SHA-256>"
  },
  "profile": "direct-play",
  "access": [{"endpoint": "web", "audience": "cluster", "option": "internal"}],
  "answers": {
    "config": {"name": "jellyfin-config", "uid": "<claim UID>"},
    "media": {"name": "movies", "uid": "<different claim UID>"}
  }
}
```

Example response excerpt for a qualified fixture with both claims available. Use the digest to request review. Keep credentials and raw provider results out of the response.

```json
{
  "state": "eligible",
  "planDigest": "<SHA-256 of canonical plan>",
  "selected": [{"endpoint": "web", "option": "internal", "serviceType": "ClusterIP"}],
  "reasons": ["Cluster access requested", "Two distinct compatible claims verified"],
  "alternatives": [{"option": "home", "reason": "Requires a different audience"}],
  "blockers": [],
  "warnings": ["Home devices cannot connect directly to this address"],
  "pending": ["Workload readiness", "HTTP service check", "Playback test"]
}
```

- **Review.** Derive the reconciler from deployed policy and live ownership. Verify source trust, package and chart bytes, architecture coverage, namespace, quotas, claim compatibility, port conflicts and applicable admission checks. Show generated objects and any checks deferred to reconciliation. A dry run of a controller object cannot prove admission of its children.
- **Confirm.** Bind a one-use, five-minute review to principal, cluster, namespace UID, release owner UID and resourceVersion, reference identities and revisions, source revision, policy, profile, settings and planned digest. Recompute the plan and recheck authorization, revocation, ownership and current inputs. Never accept client-supplied rendered objects, recommendation scores or claims of compatibility. Return 403 on denial, 409 on change or expiry, 422 on invalid settings and a retryable failure for unavailable verification. Stale intent requires a fresh review.
- **Recover.** Persist operation and idempotency key before dispatch. Serialize changes per target. Identical retries return the original operation within the authorized scope. Reject key reuse with different intent. Reconcile after restart or a lost response using the operation marker and owner UID. Stop pending reads on navigation. Closing a view never cancels accepted work. Mark ambiguous results unknown and refresh before retrying.
- **Observe.** Track submitted → reconciling → workload ready → service verified. Display user access separately. A web link needs a verified route or address. Provide private access instructions for ClusterIP. Support non-web services, scheduled jobs and multi-workload health checks without inventing a launch button. Bind Services, endpoints, workloads and routes by unambiguous ownership and live identity. A failed or timed-out check exposes events, logs and a safe next action.
- **Change and remove.** Reuse review for upgrades, rollback and removal. Diff pinned images, values, workload identities, permissions, storage migrations, downtime, routes and data effects. Block unsupported downgrades. Require tested backup and restore steps for irreversible migrations. Restoring chart settings and restoring data are separate operations. Withdraw owned routes first. Retain pre-existing volumes, credentials, external services and dependencies. Show orphaned resources and require independent confirmation for destructive cleanup.
- **Clients.** Update OpenAPI at source, regenerate Go and TypeScript clients and test old callers. Document read-only MCP parity where existing permissions allow it. Exclude new MCP writes in the first release. Use the same server review path for any later automation.

### Execution policy

Build the host's trusted installation policy separately from the catalog. It grants a repository, signer and package digest set access to a bounded profile of resource kinds, namespaces, permissions and source locations. Release automation can publish an independently approved policy update alongside catalog data. A template signer cannot expand those rights. During qualification, a separate isolated test policy can authorize candidate digests. Stable installations require current qualification evidence for the selected profile, options and reconciler. Revoke new use immediately on withdrawal. Preserve read, backup, restricted removal and reviewed recovery of already installed versions.

| Actor | Scope and allowed operations | Explicit checks |
| --- | --- | --- |
| Reader | Authorized summaries and namespace-scoped `get/list` of installations and permitted status. | Deny writes and hidden namespaces. Omit inaccessible details and raw Secrets. |
| Write-enabled administrator | Review and confirm in approved namespaces. Server uses caller-scoped discovery, `get/list` of required resources and authorized `pods/log` reads. | Check both caller and service identity. Separate access to Secret metadata from permission to attach specific references. Reject unapproved references even if their names are known. |
| K3s installer | Approved standalone namespaces and exact `helm.cattle.io/v1 HelmChart` operations. Controller executes verified chart content. | K3s controller jobs can run privileged. Require trusted namespaces, approved immutable bytes, size limits and explicit capability review. Block profiles that cannot meet those conditions. |
| Flux installer | `helm.toolkit.fluxcd.io/v2 HelmRelease` with fixed namespace installer account and approved source. Permit only required namespaced `get/list/watch/create/patch/update/delete` by rendered resource kind, including Helm storage. | Verify immutable source and digest enforcement end to end. If exact bytes cannot be guaranteed, withhold installation. Git-owned objects use a reviewed Git proposal and subsequent observed reconciliation. |
| Running workload | Dedicated service account with token automount disabled unless explicitly justified. | Reject unexpected RBAC, cluster scope, host paths, elevated containers, hooks and devices. Route operator and privileged prerequisites to separately reviewed platform operations. |
| Publisher and maintainer | Propose, test, sign and promote independently reviewed package revisions. | No cluster credentials in catalog jobs. Untrusted pull requests cannot sign or publish. Keep deployment credentials outside packages. |

Use typed client-go where available and existing dynamic clients for K3s and Flux. Keep rendering isolated from credentials and untrusted network access. Phase 0 must resolve how the host verifies rendered objects against the exact controller input, including identity-dependent templates, Helm versions and sources. Restrict initial charts to deterministic inputs. A controller path that can refetch mutable inputs cannot be approved on the strength of a preview. Record the renderer choice, dependency and memory impact in a [decision record](decision-template.md) before adopting libraries or a worker. Keep one reconciler per release and avoid a shell in the server.

## Design review for every UI change

**Required before implementing a UI phase.** Use the **Impeccable plugin** in Operate mode and **Keynote Critique** for each UI work package. This includes discovery, details, configuration, status, upgrades, recovery, templates, repository administration and later changes to shared controls. A backend-only phase can proceed with contract fixtures. Adding UI to it triggers the same review.

1. Read [PRODUCT.md](../../PRODUCT.md) and [DESIGN.md](../../DESIGN.md). Run Impeccable context in the project and shape the task, evidence of success, states and scope. Capture the existing journey and record the tested revision. Reuse current navigation, tables, forms, drawers, scope and theme conventions. Confirm the brief with the owner.
2. **Produce three distinct clickable mockups** with Impeccable for the same job and fixture data. Provide a comparison page linking to A, B and C, reset controls, a task script, mobile layouts and keyboard paths. Each must let the reviewer finish, back up, cancel, trigger a realistic error, recover and inspect the result. Vary interaction and information order. Three color variations or static screenshots fail this gate.
3. Run Impeccable critique on each rendered alternative and audit accessibility and adaptive layout. Save its own findings and evidence. Then run the **Keynote Critique** skill, currently in the sibling design workspace at `cluster-desk-designs/keynote-critique/SKILL.md`. Walk each path at phone and desktop sizes. Name the operator's task and first hesitation. Rank observed failures by harm, blocked task, misleading outcome, off-task content, noise, meaning and emphasis. For each give evidence, cost, fix and a retest. Close with Keep, Verdict, Not seen and Code where relevant.
4. Present the three working links, trade-offs, recommendations and open risks for **owner selection**. Record the decision, date, approved screens and requested revisions. If combining alternatives, retest and present the combined click-through. Hold production UI work until selection. Historical mockups and review scores are context only.
5. Implement the selected path. Rerun the task with fresh rendered evidence, Impeccable audit and Keynote Critique. Resolve and retest blockers. Preserve the approved interaction or return material deviations for review. Save durable links under the phase record, including `A/index.html`, `B/index.html`, `C/index.html`, screenshots, critiques and `decision.md`. Use synthetic data and no live writes.

**First review brief agreed with the project owner.** A home-lab administrator finds Jellyfin among 500 entries, checks the default Jellyfin namespace or chooses media, resolves a missing configuration volume, reviews read-only media access, recovers from a failed reconciliation and opens the verified app. Compare A, search and a guided sequence, B, a filtered library with persistent detail and review, and C, a task-led setup with prerequisites first. Preserve search, filters, scroll and focus on return. Keep **Discover**, **Installed**, **Updates**, **Repositories** and **History** connected. The Apps launcher opens verified destinations and returns to the relevant release when access needs attention.

**Planner interaction across all three designs.** Start with “Who needs access?” for each relevant service. Show a plain-language recommendation, the supporting facts, alternatives, blocked reasons and changes to reachability and data. Reveal Service type, port, route, certificate source and effective Helm settings on demand. Let the reviewer change an audience and see recalculation without losing unrelated answers. Test both a preflight blocker and a failed reconciliation after confirmation. Offer **Open** only for a verified destination. For a private endpoint, demonstrate the approved private connection path.

**Baseline critique.** The existing Discover capture makes home automation understandable in one glance. Its strongest invitation leads to a profile that requires manual device setup. The [showcase target](../../web/src/market-showcase.tsx) selects Home Assistant without checking local suitability. Show the limitation and next action before committing to setup. Test whether an operator can predict LAN discovery, household DNS availability and what survives removal without opening a log. This is a design hypothesis for the walkthrough. The [first review](app-marketplace/phase-07.md) records three simulated alternatives.

Cover empty, loading, no results, unavailable source, missing API, denied access, offline, long names, stale review, partial progress, conflicts and successful recovery. Verify both themes, keyboard focus, touch, 200% zoom, screen-reader labels, accessible status changes and the full width and density matrix in [DESIGN.md](../../DESIGN.md). Keep primary actions and warnings visible at 320 and 390 px.

## Official catalog repository

Use the public [Cluster Desk application candidates](https://github.com/zoom-jaredallen/cluster-desk-apps) repository created in Phase 3. Publication authority currently covers candidate files only. Keep Cluster Desk as the owner of the schema, validator, trusted installer and client. Pin the released developer kit in the catalog. The catalog owns templates, tests, metadata, evidence and immutable release references. It must be possible to work from a catalog checkout alone.

```text
cluster-desk-apps/
  README.md  CONTRIBUTING.md  SECURITY.md  LICENSE  CODEOWNERS
  catalog.yaml                     # categories, owners and release channels
  schema.lock                      # compatible schema and developer kit pins
  fixtures/planner/                # synthetic cluster snapshots, intents and expected decisions
  applications/<id>/
    template.yaml                  # questions, locked settings and requirements
    chart.lock.json                # chart, dependencies, image indexes and platforms
    profiles/                      # optional reviewed configuration overlays
    tests/                         # plan results, rendered resources and first-use tests
    README.md                      # prerequisites, exposure, updates and recovery
    icon.svg                       # reviewed asset with provenance
  evidence/<id>/<version>/         # redacted evidence references and checksums
  .github/workflows/               # validate, qualify, propose updates and release
```

- **Governance.** For this personal home lab the owner maintains the catalog and reviews changes to permissions, sources, dependencies and data. Backup maintainers and non-author approvals are optional. Protect the default branch and signing environment. Require passing automated checks and separate release authority. Revisit ownership and review requirements before broader community use. Document upstream licenses, logo use, redistribution and vulnerability reporting. Link to upstream packages when mirroring is restricted. Never commit signing keys, credentials, user data or raw cluster output.
- **Intake.** Record the project-owned chart or explicit upstream endorsement, chart-specific maintenance evidence and issue response. Use 180 days as a screening interval. A regenerated index timestamp alone is insufficient. Defer archived, abandoned or unverifiable charts. Capture versions, archive and OCI digest types, upstream signature verification where available, subcharts, image indexes and both native platform digests. Revalidate mutable tags at every publication. Resolve runtime-pulled images and optional helpers before enabling a profile.
- **Pull requests.** Strict parse, check duplicate IDs across publishers and stable package identity, validate links and assets, lint, replay planner fixtures, render every supported profile and endpoint option with representative inputs, compare resource and permission changes, verify both platforms, scan pinned artifacts and run policy tests. Require deterministic rebuilds. Restrict untrusted jobs to isolated read-only fixtures. Never run proposed templates against a shared lab from a pull request.
- **Qualification and distribution.** Promote a reviewed commit through candidate and stable channels. Publish signed index, immutable packages, checksums, evidence and a manifest for offline mirrors. Verify independently from a clean consumer, then promote the new revision atomically. Keep signer rotation, minimum revision, revocation, provenance and prior working artifacts separate from application release history. Recover catalog contents by signing a higher revision pointing to known-good packages. Never lower the rollback floor.
- **Maintenance.** Check upstream changes weekly and support status monthly. Open scoped update proposals with diffs, architecture evidence and migration notes. Re-run affected tests before promotion. Freeze unsafe new installs, show withdrawal reasons and contact owners. Preserve diagnostics and recovery for installed releases. Publish explicit replacement and retirement instructions. Keep at least 20 eligible apps in stable by qualifying reserves ahead of routine retirement. Withdraw unsafe entries immediately even if the count drops.
- **Private sources.** Namespace identities by publisher, repository and app ID. Scope grants by source and purpose. Keep personal presets distinct from signed templates. Editing an official recipe creates a private draft that loses official status. Require the same installation policy and review. Offline installations use verified local content and explicit mirror mappings. Reject missing layers before dispatch.

### Official catalog candidates

These are proposed packages in delivery order. The chart versions are **screening evidence only**. None has release approval in this plan. Recheck the current upstream release and dependency set in the catalog repository. A profile passes only after its test below and the common matrix pass on both architectures. Maintain a replacement queue based on user demand, setup cost and maintenance evidence.

| Wave | Application and source | Chart snapshot | First useful task and qualification constraint |
| --- | --- | --- | --- |
| Pilot | 1. [Stirling PDF](https://github.com/Stirling-Tools/Stirling-PDF-chart) | 4.1.0 | Merge two synthetic PDFs, open the result and verify temporary file handling. |
| Pilot | 2. [Jellyfin](https://github.com/jellyfin/jellyfin-helm) | 3.7.0 | Play a sample from read-only media and preserve preferences. Start with CPU direct play. |
| Pilot | 3. [Plex](https://github.com/plexinc/pms-docker/tree/master/charts/plex-media-server) | 1.9.0 | Claim the server privately, play a sample and verify the StatefulSet remounts its configuration. |
| A | 4. [Headlamp](https://github.com/kubernetes-sigs/headlamp/tree/f85ea57e52f09ad7ebd2677b19b0928c4e71c1ca/charts/headlamp) | 0.46.0 | Inspect a namespaced workload with an existing read-only identity. Verify cross-namespace denial and exclude cluster role bindings. |
| A | 5. [Seerr](https://docs.seerr.dev/getting-started/kubernetes/) | 3.11.1 | Connect a media server and approve a test request. Verify OCI package retrieval. |
| A | 6. [Gitea](https://docs.gitea.com/installation/install-on-kubernetes/) | 12.7.0 | Push and clone over HTTPS. Test a single-instance SQLite profile with HA dependencies disabled. |
| A | 7. [Open WebUI](https://docs.openwebui.com/deployment/kubernetes/) | 19.0.0 | Use an existing model endpoint and reopen a chat. Disable unqualified bundled services. |
| A | 8. [Valkey](https://github.com/valkey-io/valkey-helm) | 1.1.1 | Set and retrieve a key privately. Explain cache and persistent modes. |
| B | 9. [EMQX](https://docs.emqx.com/en/emqx/latest/get-started/deploy/kubernetes/chart.html) | 6.3.3 | Exchange authenticated MQTT messages. Review single-node licensing, TCP exposure and persistence. |
| B | 10. [Zigbee2MQTT](https://github.com/Koenkk/zigbee2mqtt-chart) | 2.14.4 | Pair a sensor using a network coordinator and see a broker event. Check the helper image and private UI. |
| B | 11. [Beszel](https://github.com/henrygd/beszel/tree/main/supplemental/helm) | 0.1.11 / 0.1.10 | Pair Hub with an agent and observe a node. Review host access separately. Count both charts once. |
| B | 12. [VictoriaMetrics Single](https://github.com/VictoriaMetrics/helm-charts/tree/master/charts/victoria-metrics-single) | 0.53.0 | Query a sensor series after restart. Verify disk retention. |
| B | 13. [Renovate](https://github.com/renovatebot/helm-charts) | 47.31.1 | Run a scheduled dry run against a fixture repository with limited credentials. |
| B | 14. [RustFS](https://github.com/rustfs/rustfs/tree/main/helm) | 1.0.7 | Retrieve a test object by checksum. Pin the helper, disable public ingress and explain single-node risk. |
| C | 15. [Immich](https://docs.immich.app/install/kubernetes/) | 0.13.4 | Upload and restore a photo with its metadata. Verify external database extensions, cache and library. |
| C | 16. [Nextcloud AIO](https://github.com/nextcloud/all-in-one/tree/main/nextcloud-aio-helm-chart) | 15.2.0 | Sync a file between clients. Test TLS and load balancer conflicts, coordinated recovery and all image pins. |
| C | 17. [authentik](https://docs.goauthentik.io/install-config/install/kubernetes/) | 2026.11.0 | Sign into a test application and verify recovery access, database and worker privileges. |
| C | 18. [Authelia](https://github.com/authelia/chartrepo) | 0.11.23 | Protect one test route and recover an administrator account without a lockout. |
| C | 19. [Netdata](https://github.com/netdata/helmchart) | 3.7.185 | Observe a test node, review host access and pin the floating helper image. |
| C | 20. [SeaweedFS](https://seaweedfs.github.io/seaweedfs/helm/index.yaml) | 4.58.0 | Recover a stored file by checksum and review topology and permissions. |

Authelia, Netdata and SeaweedFS replace the three infrastructure entries in the original shortlist. On 16 December the owner approved substituting an eligible application for [Homarr](https://github.com/homarr-labs/charts). Keep Homarr 8.46.0 pending outside the count until its service account, database and encryption-key requirements pass [review](app-marketplace/phase-06.md). Stirling PDF moved to the pilot. Headlamp moved from reserve to screening. Its 9 December chart update and Linux ARM64 and AMD64 entries in the v0.46.0 image index justify screening only. Evaluate [Vault](https://developer.hashicorp.com/vault/docs/platform/k8s/helm) as a reserve and recruit additional candidates if needed. Require a supported application profile with bounded privileges. Move any candidate requiring unsupported cluster-wide changes into infrastructure or defer it and replace its slot.

Keep [Tailscale Operator](https://tailscale.com/docs/kubernetes-operator/install-operator), [Velero](https://github.com/vmware-tanzu/helm-charts/tree/main/charts/velero) and [CloudNativePG](https://github.com/cloudnative-pg/charts/tree/main/charts/cloudnative-pg) in a **separate infrastructure backlog**. Operators, CRDs, extensions, duplicate profiles, test fixtures and the legacy trio count as zero toward the 20. Revisit [Home Assistant](https://www.home-assistant.io/installation/), [Pi-hole](https://github.com/MoJo2600/pihole-kubernetes) and [NGINX](https://helm.nginx.com/) only when a qualifying upstream chart for the intended application is verified.

## Scaling to hundreds of applications

The [v1 parser](../../sdk/marketplace/package.go) accepts 256 offers and 256 KiB per index. The [directory adapter](../../internal/catalog/repositories.go) accepts 32 snapshots and 512 offers in total. Multiple versions consume entries. Keep these limits and legacy signature semantics intact.

- Introduce a separate versioned signed root with a revision, minimum host version, shard digests, sizes, counts and immutable references. Partition stable IDs deterministically. Store a compact current summary per app and fetch version history, icons, instructions and templates on demand. Validate limits, signatures, missing or duplicated IDs and all required shards in staging before an atomic swap. Retain the last known-good revision and show its age. Enforce revocation even during an outage.
- Build a local search index once per revision. Serve cursor pages bound to revision, query, sort and publisher. Default to 25 and cap at 100. Return a refresh signal on stale cursors. Cache verified public metadata by digest with bounded eviction. Keep authorization and cluster state request-scoped. Keep old snapshots readable during migration, deduplicate exact identities and prevent downgrade or namespace shadowing.
- Test 20, 100, 256, 257, 500, 512, 513 and 1,000 distinct apps with three versions each, long titles and multiple publishers. Include malformed, offline and partially updated repositories. Compare with Phase 0 on the same Pi 5 and browser using cold and warm runs. At 1,000 apps target warm first-page and search API p95 ≤250 ms over 100 queries, first-page payload ≤128 KiB, ≤32 MiB extra steady server RSS and ≤64 MiB extra peak during refresh. Record timings, bytes, peak memory, CPU and sample counts.
- Require zero idle Marketplace browser requests with views closed. Allow the independent server-side Preview refresh every six hours, zero cluster reads per unselected result and no automatic image pulls during browsing. Cancel obsolete searches. Keep qualification separate from browsing. Test a full rebuild plus incremental validation of one changed app. A single catalog-only update must leave existing installations untouched.

## Phase ledger

**RC65 lab update.** The [qualification record](../candidate-qualification.md#15-rc65-guided-marketplace-testing) and [verified rollout](../validation.md#15-rc65-guided-marketplace-testing) cover the host on both labs. The test image contains no installation grants. Catalog promotion remains closed.

The lead updates the table after each phase. An owner selection applies only to the reviewed UI scope. The initial order is sequential. Each row depends on the accepted evidence for the previous row. A UI label invokes the complete [design review](#design-review-for-every-ui-change) before product code. If later phases introduce a new interaction, run the review again for that scope.

| Phase | Accountable owner and primary paths | Status | Exit record |
| --- | --- | --- | --- |
| 0 · Baseline and decisions | Lead · `docs/development`, contract fixtures | Baseline passed · proceed to 1 | [Results and review](app-marketplace/phase-00.md) |
| 1 · Schema and reference cases | Architect and QA · `sdk/marketplace`, contract fixtures and `api` | Accepted offline · proceed to 2 | [Results and review](app-marketplace/phase-01.md) |
| 2 · Template developer kit | SDK owner · `sdk/marketplace`, `cmd/deskapp`, `examples/marketplace` | Accepted offline · proceed to 3 | [Results and review](app-marketplace/phase-02.md) |
| 3 · Official Git repository | Catalog lead · `cluster-desk-apps`, CI and governance | Candidate verified · proceed to 4 | [Results and review](app-marketplace/phase-03.md) |
| 4 · Catalog ingestion and search | Platform owner · `internal/catalog`, `internal/app`, `api` | Verified in isolation · proceed to 5 | [Results and review](app-marketplace/phase-04.md) |
| 5 · Deployment Planning and Compatibility Engine | Platform owner · `internal/app`, `internal/kube`, `sdk/marketplace` and `api` | Immutable Secret and ConfigMap checks tested with [scoped access](../candidate-qualification.md#15-rc65-guided-marketplace-testing) · restricted Phase 6 | [Results and review](app-marketplace/phase-05.md) |
| 6 · Reviewed installation engine | Platform owner · `internal/app`, `internal/kube`, `deploy/chart` | [EMQX](../candidate-qualification.md#15-rc65-guided-marketplace-testing), [Valkey, RustFS and suspended Renovate](../candidate-qualification.md#15-rc65-guided-marketplace-testing) on K3s and Seerr on direct Flux · both architectures · production disabled | [Work record](app-marketplace/phase-06.md) · [Qualification](app-marketplace/private-installation.md) |
| 7 · UI and pilot | UI owner · `web/src/market-*`, launcher, `web/tests` | Discover preserved · production HTTP router with temporary trust and local session · Plex claim and playback deferred | [Review and pilot gates](app-marketplace/phase-07.md) |
| 8 · UI and lifecycle | Feature owner · runtime, publishing, backup, application workspace | Guided comparison and [Valkey, RustFS and Gitea restore trials](../candidate-qualification.md#15-rc65-guided-marketplace-testing) on both architectures · lifecycle writes closed | [Lifecycle designs and checks](app-marketplace/phase-08.md) |
| 9 · UI and reusable templates | SDK and UI owners · preview, repository and preset tools | SDK export and import tested in isolation · UI pending | [Preference boundaries](../candidate-qualification.md#15-rc65-guided-marketplace-testing) |
| 10 · Catalog expansion | Catalog maintainers · per-app packages and tests | 11 packageable candidates and 9 blocked projects · 60 native image configurations checked · 0 release-qualified | [Candidate checks](../candidate-qualification.md#15-rc65-guided-marketplace-testing) |
| 11 · Release and operations | QA, independent reviewer and release coordinator · both repositories | Signed evidence must match reproducible package digests · no promotion | [Evidence requirements](https://github.com/zoom-jaredallen/cluster-desk-apps/blob/abb7607/QUALIFICATION.md) |

One integrator owns API source, generated clients, shared navigation, release configuration and integration tests. Assign exact file and test ownership before each phase. Record an immutable base and head in each participating repository. For each phase start with a failing fixture, run the applicable checks and obtain an independent review of the fixed revision. Resolve blocking findings, rerun affected tests and link the evidence before advancing. Record a blocked dependency and the next safe action if a gate fails.

### Phase 0 · Reproduce the current experience and settle decisions

- Record the target version, installation mode, roles and namespace. Reproduce a disabled Configure action, a submitted but stalled release and a running private app. Trace source readiness, controller events, claim and Secret requirements, endpoints and routes. Verify NGINX HTTP, Pi-hole TCP and UDP DNS from a Pod, and Home Assistant private onboarding. Separate confirmed defects from intentional restrictions. Preserve an anonymized regression fixture for each.
- Capture baseline search, time to first useful action, API calls, idle activity and memory on the reference Pi. Inventory v1 clients, published chart versions and legacy backup restore paths. Record the legacy fallback before altering behavior.
- Agree on a draft schema envelope, the division between package guidance and host policy, owner and visibility of the new repo, trust separation, renderer isolation, signing authority, durable operation storage, supported Kubernetes and Helm versions and Flux source pinning. Resolve release artifact redistribution terms and support boundaries.

**Exit review.** Product, platform and QA agree on the acceptance matrix, API examples, baseline, files, recording location and rollback responsibilities. Defer any unsafe profile with an explicit reason. No live change is needed for design approval.

### Phase 1 · Prove the schema before freezing it

- Draft the versioned schema and typed plan result. Map each field to its author, validation rule, source of evidence, default, failure behaviour and user-visible decision. Define schema compatibility, deprecation and migration. Reject unknown versions without breaking installed inventory.
- Write the [eleven reference cases](#schema-and-planner-acceptance-cases) as synthetic fixtures, each with a template, intent, scoped cluster snapshot, policy, expected status, reasons and rendered effects or rejection. Exercise the decision table in a small offline evaluator. Keep official catalog eligibility separate.
- Have platform, product, security and a template author review the same fixtures. Remove redundant fields and ad hoc programming constructs. Record unresolved adapter requirements and unsupported combinations.

**Exit review.** All eleven pairs are expressible without per-app installer branches. Validate positive and malformed examples, prove the negative cases cannot yield a confirmable plan and verify that the current v1 inventory still parses unchanged. Freeze the alpha contract only after review. If a case fails, revise the schema and rerun every pair.

### Phase 2 · Deliver a template authoring kit

- Implement the reviewed schema and canonical packaging rules. Add proposed `deskapp application init`, `check`, `plan`, `render` and `pack` commands with file and field diagnostics. Bundle the Jellyfin fixture, helper image and multi-workload examples, and negative cases. Use the same planner rules for offline previews with synthetic evidence. Label simulations clearly and never issue tokens.
- Verify fixed and editable values remain disjoint. Generate permission and image reports from actual rendered resources. Compare builds in two clean directories. Add strict schema compatibility and old index, controller and signed viewer regression tests.

**Exit review.** A maintainer outside the host checkout packages a valid template. QA rejects duplicate keys, hidden answers, path traversal, unsupported capabilities, missing architectures, altered bytes and undeclared resources. Keep existing CLI verbs unchanged on rollback.

### Phase 3 · Create the official marketplace Git repository

- Create the dedicated repository under the approved owner and apply the governance rules above. Pin the developer kit and CI dependencies. Add contribution and retirement guides, branch protections, review owners, license inventory, issue forms, automated link checks and release tooling.
- The initial candidates were Homarr, Jellyfin and Plex. Keep Homarr pending and add Stirling PDF under the Phase 6 substitution. Build a signed test release from synthetic or independently reviewed artifacts. Test HTTPS archive, OCI and disconnected import paths. Sign using a test identity outside untrusted CI. Leave stable empty until qualification.

**Exit review.** A second maintainer checks out only the catalog, reproduces package hashes, verifies the index, detects a corrupted archive and demonstrates signer rotation and rollback to prior content at a higher revision. Record the repository URL, commit and policy. If bootstrap fails, disable publication and retain verified sources.

### Phase 4 · Connect signed inventory to scalable discovery

- Implement the signed root, shard reader, search API and lazy detail loading. Support staged online and offline imports. Keep v1 snapshots inventory-only unless an independently approved application policy and package match. Show the reason for each unavailable action in the API.
- Exercise concurrent refresh, stale cursors, revoked keys, same-name private offers and disconnected clients. Test 1,000 entries before adding a production catalog UI.

**Exit review.** Meet the [scaling targets](#scaling-to-hundreds-of-applications), prove rejected content cannot displace the last verified release and verify zero writes from discovery. Switching off the new reader restores legacy inventory without losing release records.

### Phase 5 · Build the Deployment Planning and Compatibility Engine

- Implement the read-only plan operation and typed discovery adapters. Reuse the SDK evaluator, isolate request-scoped facts and bind permission reports to rendered effects. Include the desired audience, namespace, dependencies, per-node placement, available network providers, TLS and reference checks.
- Compare the live adapter against the offline fixtures using recorded sanitized inputs. Exercise stock K3s, optional Flux, mixed architectures and a restricted namespace. Test timeouts, cancellation, repeated calls, stale identities and changing quotas. Ensure no discovery occurs for unselected listings.
- Capture plan time, call counts and payload size on the reference Pi. Start with a warm p95 target of two seconds across 100 private Jellyfin plans with cached verified artifacts. Record slow or unavailable providers separately. Bound the live discovery deadline and return unverified on missing mandatory evidence.

**Exit review.** Pass the [planner checks](#planner-acceptance-criteria) for evaluation and direct API calls. Confirm deterministic decisions and digest stability on reordered inputs, no writes and no secret contents. Test review and dispatch enforcement in Phase 6. If planning fails, disable new installs for affected profiles while keeping installed inventory available.

### Phase 6 · Implement review, confirmation and observation

- Connect review and confirmation to server-recomputed plans. Add the remaining namespaced operations, permission diff, durable operation records, idempotency and scoped reads. Implement a private Stirling PDF installation through the approved standalone path first, then Flux and Git handoff. Verify the bytes each controller consumes. Add Jellyfin's two claims and Plex's StatefulSet.
- Test one accepted change, delayed readiness, admission denial, replaced claim UID, forged answer, lost confirmation response, concurrent approval and server restart. Compare the actual objects with the reviewed inventory and mark discrepancies for investigation. A Git handoff remains pending until observed.

**Exit review.** Bypass the browser in tests. Verify a forged plan digest, stale evidence, failed prerequisite or denied action performs zero writes. Complete the review and dispatch rows of the planner matrix. Demonstrate one release after duplicate confirmation and a recoverable partial operation. Disable new submissions while preserving observation and safe cleanup if the engine regresses.

### Phase 7 · Design and deliver the first complete UI journey

- Preserve the illustrated Discover home, existing app shortcuts, viewer packages, controller catalog and theme tokens. With the same inventory, mounting the signed directory alone must leave the rendered home unchanged. Open guided browsing through Applications or search. Verify both themes at phone, desktop and wide sizes and test the return path after any Marketplace routing change.
- Create three Impeccable click-throughs for **find → install → recover from failure → open** using the common brief. Run both critique processes, obtain the owner's choice and attach the approved artifacts before UI implementation.
- Replace hardcoded discovery for new applications with summaries and generated forms. Show target, owner, the planner’s recommendation and reasons, unmet requirements, persistent data, exposure and cost. Replan after relevant edits. Link failures to evidence, preserve valid answers through correction and invalidate stale reviews. Provide an explicit return to the filtered inventory.
- Use the existing light and dark theme tokens. Set the release to the canonical application ID. Preselect the chart’s documented namespace if supplied by `spec.deployment.namespace.chartDefault` and validated. Otherwise use the lowercase application ID, preserving hyphens. Keep `suggestedName` for compatibility. It cannot establish an upstream default. Show the target and controller on review. Changing the namespace drops bound references and invalidates the review. Never silently create a namespace or select a different one after a denial.
- Add direct project links, short summaries and approved icons. Use a version dropdown for multiple deployable charts and fixed text for one. Revalidate retained overrides on chart change, flag any incompatible paths and invalidate prior reviews. Test equivalent guided and YAML input, locked fields, preview redaction and stale confirmation.
- Verify an explicit Install click sends the reviewed release name automatically. Preserve backend equality checks, expiry, idempotency and separate destructive-action safeguards. Test chart defaults, lowercase fallback, source changes, replaced volumes, uncertain outcomes, a denied operation reopened from History and stale launcher identities.
- Qualify Stirling PDF, Jellyfin and Plex via the browser. Check duplicate names across namespaces, mobile drawers, no privileges, no storage provider, in-cluster-only access and a lost controller connection.

**Exit review.** An independent operator predicts who can connect and what survives removal, changes a blocked plan, completes each task without writing YAML and recovers from a deliberately failed install without creating a second release. Verify legacy management and launcher deep links. Retain the prior navigation behind the rollout switch until the pilot passes.

### Phase 8 · Finish lifecycle, networking and data protection

- Run the three-design review for the installed workspace and lifecycle decisions. Extend supported workloads to multiple Deployments, StatefulSets, DaemonSets and scheduled tasks as needed. Bind observed resources to the release. Show readiness, service availability and actual access separately.
- Extend the private pilot with reviewed claim, Secret and ConfigMap provisioning, LAN access choices, optional ingress, TLS renewal and DNS handoffs. Keep unqualified paths disabled. Validate TCP and UDP separately. Include a private path without Traefik or cert-manager. Offer backup scheduling only for supported data sets. Keep multi-volume and database recovery app-specific.
- Test update diffs, unsupported downgrades, failed upgrades, data restore to an isolated namespace, retained claims, stale routes and partial removal. Keep legacy restores available. Use a separate migration review with verified backups if a supported replacement exists.

**Exit review.** Verify certificate renewal and administrator access, reopen a restored application, compare content checksums and demonstrate cleanup without modifying shared storage, dependencies, routes or controllers. Disable an unsafe action per profile until retested.

### Phase 9 · Enable reusable personal and private templates

- Run the three-design review for creating, reviewing and reusing templates. Add guided creation, file import, approved Git revision and path selection, local preview and **Save as template** from supported installations. Require a clean separation between a saved preference and a newly authored package.
- Export safe settings only. Strip UIDs, release identity, namespace, hostnames, credentials, Secret and claim bindings, generated defaults and exposure approvals. On reuse, show the selected package revision, require new references and recompute the plan against the destination cluster. Never save approval tokens or cached compatibility verdicts.

**Exit review.** Reuse a preset in a second namespace and export it for inspection. No original binding survives. A private package cannot impersonate an official publisher, bypass policy or change another user's presets. Disable private import independently of official installations.

### Phase 10 · Expand from three to at least twenty

- Complete waves A, B and C in order. Aim for cumulative totals of 8, 14 and 20 qualified apps. Run the full package matrix on each addition and affected dependency. Verify a successful and an incompatible plan for every profile. Collect evidence per endpoint option, architecture, reconciler and tested revision. Run the UI review for newly required control types before coding them.
- Recruit replacements for any deferred candidate. Publish a machine-checked eligibility count of distinct qualified application IDs and a separate infrastructure count. Block promotion below 20. Add a previously unseen app using the released developer kit without a host diff.

**Exit review.** QA samples the catalog independently and checks every evidence link and pinned source. A maintainer removes one candidate, substitutes a reserve and rebuilds a verifiable catalog without disturbing installed releases.

### Phase 11 · Qualify, publish and maintain

- Freeze host SHA, catalog SHA, policy revision and package digests. Run the integrated suite, planner regression matrix, native matrix, performance and offline tests. Commission an independent review of both exact revisions, user-facing claims, permissions and residual risks.
- Follow the [release runbook](release.md). With publication authority, publish immutable artifacts and checksums, verify from a clean consumer, enable on one isolated target, then expand by explicit promotion. Exercise a catalog-only upgrade and recovery while retaining the host version. Check the unaffected workloads and document cleanup.
- Hand over maintainer rotation, support contacts, compatibility matrix, release notes, upgrade and recovery guides and a monthly eligibility report. Track failed installs, time to readiness, recovery results and recency from redacted test records. Avoid background reporting from private labs.

**Exit review.** Record the stable catalog URL, 20 or more qualifying IDs, independent verdict, both architecture results, outstanding limitations, tested rollback and owner acceptance. If promotion fails, halt new installs, retain existing management and publish the last verified content at a higher revision. Restore the previous host only after testing its ability to manage or safely hand off newer releases.

## Automated Helm qualification and shared Preview

**Decision · 17 December 2026.** Keep Discover, its artwork, filters and existing detail workflow. Run read-only candidate checks daily in the catalog repository. The catalog repository owns promotion to the signed, public Preview channel. Hosts subscribe by default and enforce local policy independently. Stable publication and automatic upgrades of installed releases are disabled. A catalog change must never trigger an application reconciliation or edit an installed application release. The 20-app stable gate still applies.

The following phases extend phase 11. Each phase has its own negative test. Record execution evidence and distinguish a successful check with no new eligible version from an actual promotion. Pilot Headlamp, Jellyfin and Stirling PDF. Continue discovery for all candidate apps. Require an app-specific task and a controller-specific test before expanding automatic promotion. Preserve Plex and the Pi5 Flux exclusion.

| Phase | Implementation and owner | Acceptance and review |
| --- | --- | --- |
| 12 · Discover | Catalog automation reads the approved HTTPS and OCI sources, compares strict stable semantic versions and verifies immutable chart pins. Run daily and on demand with read-only credentials. | Ignore prereleases, reject ambiguous or republished versions, bound downloads, isolate upstream failures and retry on the next run. Check that no-op scans write nothing to either lab. |
| 13 · Isolate qualification | Host trust code and the catalog publisher track evidence by publisher, repository, signer, application, package digest, profile and target. Bind chart, values, render, controller, architecture, policy, cluster and resource identities. | Change an unrelated catalog row. Its neighbor retains its evidence. Reject rollback, withdrawal, a different signer or digest and changed runtime inputs. Preserve existing strict v1 proofs. RC66 and RC67 require fresh root envelopes whenever the root changes. |
| 14 · Compare candidates | Catalog tooling verifies the chart archive, locks images and dependencies and renders reviewed values twice. Compare the complete workload and access configuration with the prior signed package. | Reject nondeterminism, changed ownership, roles, host access, networking, hooks, mounts, database topology or unverified images. Require both Linux platforms. Reject unexpected changes even on a patch release. |
| 15 · Exercise lifecycle | Use disposable native AMD64 and ARM64 environments, never installed apps. Exercise installation, readiness, service access, application task, restart, upgrade, rollback and cleanup. Include durable test data where applicable. | Check both reports against the same inputs and trusted workflow revision. Missing tasks, controller paths, data retention, unhealthy rollout or partial cleanup block promotion. Test Flux separately where required. |
| 16 · Decide and sign | A protected main-branch job signs a new Preview revision after both native jobs and a clean rebuild. Patch or minor updates within scope may pass. Hold majors, source or dependency changes, migrations, permission increases, exceptions and incomplete evidence. | No signing secrets in candidate jobs. Verify trust independently, reject mismatched or stale results and repeat the scope check before signing. Never broaden the 19 approvals. |
| 17 · Distribute | Publish a signed snapshot to GHCR. Verify the complete snapshot before swapping it on hosts. Keep permissions, credentials and approved baseline mounts local. Preserve GitOps on Kubelab and Helm ownership on Pi5. | Compare the active revision before swapping, verify each target independently and preserve the last good snapshot on failure. Exercise recovery. Never use the stable channel or delete installed history. |
| 18 · Report | Publish version status, skipped checks and actionable reasons in the scheduled job summary and host logs. Reuse existing version selection and update comparison. | A newer unverified chart cannot become the selected version. No background requests from Discover. Review mobile and desktop regression results if any web code changes. |
| 19 · Installed upgrades | Keep catalog synchronization separate from installed versions. Default to manual review, including for existing installations and missing policy. | Test that promotions, retries and failures make zero writes to installed applications. Any future opt-in needs separate authorization per release, backup and rollback evidence, an owner-selected design under the UI review gate and a tested upgrade executor. Do not enable it under this decision. |

**Implementation record.** The [automation runbook](app-marketplace/helm-automation.md) records the live schedule, evidence and recovery steps. [Preview revision 3](https://github.com/zoom-jaredallen/cluster-desk-apps/actions/runs/50177219797) qualifies ten native K3s Helm profiles for chart-version-only updates with locked images. Both labs verified Seerr using the official OCI chart without Flux. Plex remains pending. Every other change stays in review. Kubelab additionally pins each allowed archive through admission policy. A new digest can appear while that independent policy still denies installation. A host refresh never edits admission policy. The first eligible upstream promotion remains unobserved.

**Recovery.** Suspend publication or disable Preview, preserve evidence and keep local baseline mounts available for rollback. Respect replay floors by republishing the previous good content under a higher signed revision when required. Revoke a single package by withdrawing it from current offers and policy. Preserve all unrelated scopes, data and the ability to inspect installed revisions.

## Upstream Helm chart compatibility

See the [implementation and verification guide](app-marketplace/helm-compatibility.md) for supported profiles, operator commands and remaining restrictions.

This extension follows phase 19. Keep Discover and the existing guided workflow intact. Use the original upstream archive, chart defaults and reviewed overrides. Keep manifests read-only. Do not fork charts or run package-supplied post-renderers. Plex remains pending. Catalog checks, planning, recovery, and optional Flux export must never opt an installed release into automatic upgrades.

Use the [catalog matrix](https://github.com/zoom-jaredallen/cluster-desk-apps/tree/main/intake/labs) and its compatibility log as separate evidence from signed Preview. Of 53 intake profiles with only preflight results in the December 18 run, 49 flagged service accounts and 40 created claims or Secrets. The groups overlap by 37. These are review signals. A supported Kubernetes resource kind does not qualify an app.

| Phase and owner | Deliverable | Exit review |
| --- | --- | --- |
| 20 · Catalog discovery | Generate a per-version report for the entire tracker from immutable inventory, both image architectures and the latest lab observations. Distinguish held, pending, conditional, review, lab and published states. | CI detects stale reports, unsafe inputs and missing entries. No test result changes the publisher or approval policy. |
| 21 · Data and identity | SDK and host distinguish retained existing claims, separately provisioned claims and chart-created claims including StatefulSet templates. Check topology, capacity and delayed binding. Model existing, generated and chart-owned Secrets by reference, with explicit ownership, rotation and retention. Check named tokenless accounts per workload. | Test an empty and a reused volume, restart, restore, uninstall and changed identity. Never adopt existing data, expose Secret values, silently fall back to another disk or grant ambient API access. Confirm retention before enabling a new ownership mode. |
| 22 · Values and dependencies | Catalog tooling proposes upstream paths from defaults, schema and dependency metadata. Prove the effect with a second render. Keep user YAML within reviewed inputs. Prefer supported SQLite, then a bundled database, then a selected external service. Include helpers and subcharts in both image locks. | Reject ignored settings, invalid digest labels, overlapping paths and missing APIs. Test nested placement, private services, restored keys and data, immutable images and repeatability. |
| 23 · Initialization and permissions | Inspect Jobs, hook events, service accounts and exact grants. Separate no API access, scoped reads, scoped management, cluster reads and infrastructure review. | Verify duration, retries, identity, cleanup and idempotence. Deny unknown hooks, broad grants and host privileges. Test denied access outside the approved namespace. Never authorize by a profile label alone. |
| 24 · Install and recovery | Separate retrieval, storage, pull, initialization, migration and app readiness. Start lab budgets at 2, 5, 20, 5, 15 and 5 minutes respectively, bounded by an overall deadline. Use reviewed controller settings and distinguish Job deadlines. | Measure cold and warm starts. Detect stalled progress, migration failures with a green probe, and changed endpoints. Verify useful service response before Open. No retry that deletes data. |
| 25 · Qualification | Retest the 100-project tracker on Pi5 ARM64 and Kubelab ARM64 and AMD64. Record unsupported prerequisites and skipped Plex separately. | Report render, API admission, native install, managed install, useful task, restart, rollback, restore and cleanup independently. Require production-path evidence before promotion. Keep the source, archive, overrides, runtime and test target bound to every result. |
| 26 · Access and optional GitOps | Verify DNS ownership, route, certificate and actual private destination where supported. Keep native Helm the default. Prepare an optional review-only Flux handoff for a fixed revision. | Compare chart, values, release identity, storage and credentials. Block simultaneous reconcilers. Require explicit cutover and tested rollback before any live ownership transfer. Verify manual upgrades remain the default. |

The [approved guided installer](app-marketplace/installer-review/decision.md) combines default settings and optional synchronized Helm values. Track [live browser results](app-marketplace/installer-review/qualification.md) per app and architecture.

**Track chart compatibility separately from a Marketplace installation.** A CLI Helm trial can establish chart and workload behavior. A modified workload can only establish the behavior of the modified fixture. Neither satisfies the guided browser acceptance test. Record the host build, catalog revision, chart and values digests, architecture, actual cluster, UI actions, external prerequisites and any simulated endpoints. Keep the browser result partial whenever a required user step was bypassed. See [the operator workflow checks](app-marketplace/helm-compatibility.md#test-the-installed-product).

**Installed visibility is a release check for phases 25 and 26.** After a managed install, verify the release under Administration → Marketplace → Installed and Workspace → Apps with All namespaces selected. Reload, select its namespace, then switch to an unrelated namespace. Verify access checks, delayed readiness, duplicate release names, missing routes, partial inventory and actor isolation. Keep Discover unchanged.

Each phase may ship independent checks while an unsupported execution path stays blocked. Resolve compatibility issues through upstream values first. Use separately managed resources when the chart supports references. Require a separate design and lifecycle review for any deterministic manifest transformation. Record exact remaining gaps alongside passing evidence. No release, controller replacement, public DNS write or ownership change follows from this plan.

## Verification matrix

Use [testing.md](testing.md) for tooling, permitted lab targets and isolation. Run all relevant rows against a single integrated revision. Mark each case passed, failed, blocked or untested with a reason and evidence. Keep a blocked app outside the supported count.

| Check | Execution and expected result |
| --- | --- |
| Documentation and contracts | Run `make framework` and `git diff --check`. For API work run `python3 api/generate.py` and `make contracts`. Review generated diffs, old callers and compatibility with v1 snapshots. |
| Go and SDK | Run `make web` before embedded asset tests, then `go test -race ./sdk/marketplace ./internal/catalog ./internal/app ./internal/kube`. Include direct calls with invalid scope and assert no dispatch. |
| Web | In `web` run `npm ci`, `npm test` and `npm run test:browser`. Walk the approved prototypes and implementation at the same sizes. Record functional, visual and accessibility findings separately. |
| Catalog | In Phase 3 define `make validate`, `make render`, `make qualify` and `make verify-catalog` in the new repo. The first two are offline fixture checks. Qualification uses explicit isolated targets. Verification recomputes trust, checksums, evidence coverage and eligible count. |
| Release integration | Run `make verify-release` for packaging changes. Provide pinned oasdiff and run `make verify-development` on the integrated host. Review permission diffs and independent CI for both repositories. |
| Native runtime | Use stock K3s on ARM64 and AMD64 plus a mixed cluster. Validate actual node architecture, image digest and successful first use on each supported path. Test with optional providers disabled and with the declared versions present. |
| Safety and disruption | Try a revoked signer, stale digest, wrong actor, recreated namespace, unsupported API, changed Secret, missing storage, interrupted job and reconnect. Ensure no unauthorized writes, no duplicated resources and useful recovery. |
| Upgrade and recovery | Install the previous supported version, write sample data, upgrade, interrupt and recover. Restore a backup to a fresh target, compare data and verify retained resources. For a new app qualify a predecessor before counting it toward the stable target. Label fresh-install-only packages as candidates. |
| Scale and idle | Run the stated cardinalities and budgets with cold and warm caches, slow network, malformed shards and a closed view. Preserve access to installed apps during repository failures. |
| Cleanup | Save baseline identities, use unique fixture namespaces and remove only verified owned resources. Check workload health, route and IP release, retained data, absence of leaked credentials and expected authorization after cleanup. |

### Planner acceptance criteria

Run evaluation cases offline in Phases 1–2 and against the read-only host in Phase 5. Verify confirmation enforcement in Phase 6, operator comprehension in Phase 7 and live lifecycle effects in Phase 8. Repeat applicable rows per candidate and on the combined release. Record the input snapshot, expected decision and reason, observed effects and upstream write count.

| Case | Pass condition |
| --- | --- |
| Schema coverage | All 11 [reference pairs](#schema-and-planner-acceptance-cases) have matching expected results. Unknown fields, paths, endpoints, TLS references, cycles, duplicate IDs and conflicting fixed values fail with a field-specific diagnostic. |
| Intent and alternatives | Switching one audience updates that endpoint and rechecks shared effects. No automatic exposure increase, TLS downgrade, public fallback or additional privilege. Unsupported choices explain the failure and require explicit reselection. |
| Plan consistency | Reorder equivalent capability results and repeat the same intent. The selected option and digest stay identical. A different policy, owner, resolved package or material reference produces a new review. Preview and host agree on identical facts. |
| Missing or partial evidence | Missing input prompts for it. A known missing prerequisite blocks. Denied discovery and timeout remain distinct from absence. An unavailable optional feature leaves a valid base path. No token for incomplete, blocked or unverified plans. |
| Network and TLS | Exercise port collision, incomplete TCP/UDP coverage, absent ingress, private and public address allocation, proxy settings, missing issuer, wrong hostname, untrusted CA and renewal. Verify the effective audience from an intended client and a restricted client. A private non-TLS profile works without cert-manager when permitted. |
| Placement and storage | Reject an 8 GiB Pod on four nodes with 4 GiB free each. Test mixed architectures, replica competition, quotas, local volumes on the wrong node, late binding and absent devices. Show minimums, recommendations, requests, limits and measured results distinctly. |
| References and permissions | Test shared namespace denial, cross-namespace Secret, unknown key presence, replaced ConfigMap, generated credentials, undeclared RBAC, privileged hook and unexpected host access. Confirm no credential contents appear in responses, logs, presets, diffs or audit. |
| Dependencies | Reuse a compatible external capability. Reject incompatible versions, cycles and unresolved required conflicts. A separate setup confirmation must complete before re-planning the dependent app. No hidden controller install. |
| Review and dispatch | Forge the audience or digest, replay a token, replace a claim and revoke a signer between review and confirm. Expect zero new writes. A genuine retry of one accepted operation returns its identity without redispatch. |
| Operator outcome | A first-time reviewer can identify who has access, what remains private, why an option is unavailable and how to fix it. Verify launch and admin paths independently. Test a non-web task, a failed install and restored data from the intended client. |


### Record for each handoff

Store a short phase record under `docs/development/app-marketplace/phase-NN.md` when work begins. Keep larger evidence in durable, access-controlled artifacts. Link it from the record. Update the ledger with the record and decision.

```text
Phase, owner, date, scope and exclusions
Host base and head, catalog base and head, policy and package digests
Decisions, changed paths and dependency versions
Profile, endpoint, sanitized intent, evidence age, expected and observed plan, dispatch count
Commands, environment, expected and observed results, skipped checks
UI brief, three working links, both critiques, owner decision and retest
Independent findings, fixes, tested revision and remaining risks
Cleanup, retained identities, rollback rehearsal and evidence links
Outcome, next eligible phase and first unresolved action
```

For a non-UI phase record why the design review does not apply. Protect private endpoints and identities in shared evidence. The completion record must distinguish source checks, simulated flows, actual deployment and publication.
