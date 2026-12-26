# Cluster Desk

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Design first for a solo administrator running a mixed ARM64 and AMD64 K3s lab. Assume familiarity with pods and namespaces. Explain unfamiliar provider terms, consequences and recovery steps where the operator encounters them. Routine work should not require assembling manifests by hand.

Team administrators manage shared access and private app catalogs. Third-party developers build and test packages that fit the console. Give each a dedicated workflow. When their needs compete with an operator resolving an incident, prioritize the operator.

## Product Purpose

Provide one place to inspect a cluster, diagnose a failing application, make a scoped change and confirm the outcome. Cover containers and virtual machines, networking, certificates, persistent storage, delivery and extensions. A stock K3s cluster must remain useful without KubeVirt, Longhorn, Flux or cert-manager. Treat this as a product direction. Check the [roadmap](docs/development/roadmap.md) for current coverage.

## Positioning

Cluster Desk gives small K3s installations a common way to operate containers, virtual machines and optional controllers. Administrators choose the capabilities they need. A third-party app should use the same scope, permission checks and review process as a built-in feature. The operator should be able to move between them without learning a second console.

## Operating Context

An operator may investigate from a laptop or respond to an outage from a phone. Some clusters run on small boards such as the 8 GB Raspberry Pi 5. Others have hundreds of namespaces. Keep resource identity and the next safe action clear in both situations.

Follow deployment ownership. For GitOps, prepare the desired change and track reconciliation. For standalone installations, use a scoped installer. Reviewing an app and installing its underlying controller are separate decisions. Removing the interface must preserve independently owned controllers and data.

## Capabilities and Constraints

Today, [signed resource viewers](docs/modules.md) describe read-only projections of namespaced Kubernetes resources. The [controller catalog](docs/marketplace.md) has its own trust and lifecycle rules.

The application platform is a product direction. Progressively move suitable optional capabilities into packages. Use Flux Sources as the first reference app. An independent developer should be able to build, test, sign and distribute it without editing the core. Support private OCI registries and offline bundles. Cluster Desk renders declarative interfaces and controls administrative operations, including authorization, validation, confirmation and auditing. An inactive declarative app should generate no background requests.

## Evidence on Hand

- [Signed Flux Sources packages](internal/catalog/viewers) provide real examples for version and permission comparisons.
- [Performance measurements](docs/performance.md) distinguish Raspberry Pi 5 fixture results from deployed cluster measurements. Use comparable workloads before claiming savings.
- [Qualification records](docs/validation.md) document tested environments and limitations. Use these and the roadmap to distinguish shipped behavior from planned capabilities.

## Product Principles

- Start with the smallest change that helps an operator finish a task. Prefer Kubernetes scheduling, Services, storage classes and controller reconciliation. Explain a placement constraint or a failed route where the operator can act on it.
- Offer a working default with an advanced path for supported overrides. Preserve upstream chart behavior, including suitable bundled databases, and make a change in data ownership or access explicit. Keep catalog updates separate from installed upgrades.
- During an outage, protect data and make recovery possible first. A partial observation must identify what remains unknown. Let the operator retry a read, find the owner or inspect an interrupted operation before offering another write.
- Show cluster, namespace, architecture, ownership and freshness where they affect decisions.
- Connect symptoms to the responsible object. A Service leads to endpoints and workloads. A certificate leads to the issuer and renewal condition.
- Respect the controller that owns a resource. Explain when to change a Git source and show the observed reconciliation state.
- Make consequences visible before a write and provide a concrete way to verify it afterwards. Give the UI, API and optional MCP tools consistent actions and authorization. Keep private material out of routine inventory.
- Keep the base install small. Load optional clients and screens on demand. Prefer Kubernetes as the source of truth.

## Evaluating a feature

Describe the manual steps it removes and how the operator verifies success. Check its cost on a small board with no optional controllers and on a busy mixed cluster. If it requires a resident process, cluster-wide access, another database or a chart fork, compare a simpler alternative and document the cost of maintaining and removing it. Defer the feature when the benefit does not justify that cost.

Use the [decision record](docs/development/decisions.md) for settled choices and [HANDOFF.md](HANDOFF.md) for the latest implementation and qualification evidence.

## Personality

Calm, precise and practical. Use familiar Kubernetes names and short action labels. Reserve strong visual emphasis for decisions, failures and the next useful action.

## Accessibility & Inclusion

Support keyboard-only operation, visible focus, labeled controls, focus restoration, announced errors and reduced motion. Target WCAG 2.2 AA contrast. Verify workflows at 200% zoom and on a phone, including access to resource identity, status and actions.
