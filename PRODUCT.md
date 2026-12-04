# Cluster Desk

## Users

A solo administrator manages a mixed ARM64 and AMD64 K3s lab, often from a laptop and sometimes a phone during an outage. Some clusters run on small boards. Others have hundreds of namespaces. The operator knows Kubernetes concepts and wants to complete routine tasks without assembling manifests by hand.

## Product purpose

Provide one place to inspect a cluster, diagnose a failing application, make a scoped change and confirm the outcome. Cover containers and virtual machines, networking, certificates, persistent storage, delivery and extensions. A stock K3s cluster must remain useful without KubeVirt, Longhorn, Flux or cert-manager. Treat this as a product direction. Check the [roadmap](docs/development/roadmap.md) for current coverage.

## Principles

- Show cluster, namespace, architecture, ownership and freshness where they affect decisions.
- Connect symptoms to the responsible object. A Service leads to endpoints and workloads. A certificate leads to the issuer and renewal condition.
- Respect the controller that owns a resource. Explain when to change a Git source and show the observed reconciliation state.
- Make consequences visible before a write and provide a concrete way to verify it afterwards.
- Keep the base install small. Load optional clients and screens on demand. Prefer Kubernetes as the source of truth.
- Give the UI, API and optional MCP tools consistent actions and authorization. Keep private material out of routine inventory.

## Personality

Calm, precise and practical. Use familiar Kubernetes names and short action labels. Reserve strong visual emphasis for decisions, failures and the next useful action.
