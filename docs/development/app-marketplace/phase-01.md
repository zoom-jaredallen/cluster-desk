# Phase 1 · Offline application contract

16 December 2026 · Base `9128f89` · SDK and QA · [Ledger](../app-marketplace.md#phase-ledger)

No UI, host API, catalog, release, live adapter or controller changes. The editor [schema](../../../api/application-template.schema.json) is generated from the [SDK](../../../sdk/marketplace/application/types.go). The Go reader is authoritative for semantic validation. Treat schema editing, simulated eligibility and official qualification as separate decisions.

## Contract and migration

The [author guidance table](../app-marketplace.md#application-template-schema) and [field contracts](../app-marketplace.md#field-contracts-for-the-authoring-kit) define the publisher inputs. Required properties in the schema must be present, including explicit empty lists. The alpha accepts bounded JSON-compatible YAML, one document up to 1 MiB with nesting up to 32. Unknown keys, aliases, floating point numbers and version mismatches are errors. Quote quantities and versions. Validate at intake and again on use. Any wire change that changes meaning requires a new API version, explicit converter, regeneration of the lock and evidence, review and re-signing. Keep the old inventory decoder for listing, recovery and removal. No automatic migration of deployed values or authority.

| Inputs and authority | Rule, fallback and visible effect |
| --- | --- |
| Publisher metadata, distribution, compatibility | IDs and exact three-part versions, HTTPS or pinned OCI and archive SHA-256, both Linux architectures. Reject malformed pins. The host must separately verify project ownership, image platforms, renderer and minimum versions. |
| Publisher namespace, profiles and resources | No implicit default namespace. Existing namespace UID and approved scope required. Creation is separate. Sizing may be unknown. Require evidence and comparable quantity scopes for published figures. Placement and quota assessments belong to adapters. |
| Configuration, credentials, storage and lifecycle | Only supplied answers or typed defaults on disjoint paths. Earlier-field equality only. Require explicit attachment evidence per name, key contract, mount and identity. A missing answer prompts. An unavailable key check prevents verification. Retain existing claims. A generated Secret requires separate reviewed creation before binding. |
| Endpoints, TLS, health and experience | No audience inference beyond an authored cluster default. No alternate audience on failure. At most 32 combinations. Port, scope, issuer, trust, proxy and shared exposure checks are independently supplied facts. Paths are local only. All health and launch verification remains pending. |
| Dependencies and permissions | Dependency order is topological. Enforce provider, minimum version, condition and conflict state. Rendered inventory and independent policy must agree. No runtime privilege inferred from installer resources. Withhold unsupported combinations. |
| Qualification | Scenario and exclusion IDs describe tests. Neither conveys execution authority. |
| Operator intent, policy, snapshot, result | An isolated test policy binds the canonical template hash in this phase. The fixture adapter supplies namespaced identities, scoped decisions and a synthetic render. Missing, denied or stale evidence cannot pass a hard requirement. Outputs contain reason codes and pending checks. Only eligible simulations have a digest. No result contains a token. |

## Evidence

The first test failed on missing `Parse` and scenario types. The [eleven pairs](../../../sdk/marketplace/application/testdata/cases.json) cover the [reference matrix](../app-marketplace.md#schema-and-planner-acceptance-cases). Each contains a full synthetic template and two independent scenarios with policy, intent, snapshot and expected render or rejection. Each positive selected its requested method, each negative returned the expected reason and no digest. Zero dispatches. No private data. Freshness is simulated. The actual [Jellyfin example](../../../sdk/marketplace/application/testdata/jellyfin.yaml) parses separately.

Go 1.26.4, `go test -race ./sdk/marketplace/... ./cmd/deskapp` passed including v1 regression, malformed template, conflict, identity replacement and reordered inventory tests. Validated all eleven templates against Draft 2020-12 with Python jsonschema in a disposable environment. No new Go dependencies. Regenerate with `UPDATE_APPLICATION_SCHEMA=1 go test -run TestSchema ./sdk/marketplace/application`.

Remaining work includes artifact binding, real rendering, versioned scoped evidence and controller parity. No native TLS, hardware, multi-Service, elevated role, generated credential or live install adapter is authorized here. Removing the isolated SDK subpackage and schema restores the baseline.

## Standards

Two findings on `9128f89...9847270`. Mixed-case OCI now requires a manifest digest. The alpha accepts only earlier, unconditional, required prerequisites. Split storage and dependency checks out of the binding validator.

## Spec

Three findings on the same revision, one overlapping the prerequisite issue. Added Home Assistant's manual profile, a separately policy-gated Beszel Agent, a failed prior Renovate execution independent of pending job success, and independent image and exposure comparisons. Tests reject missing helper images and added ports. Also rejected alternate TLS downgrades for the same audience and duplicate transport/port pairs.

Fixed and retested at `e394b71`. All eleven pairs and separate profile tests passed. Repeated the race suite and editor check. `go vet ./sdk/marketplace/...` passed. Accept the alpha for offline Phase 2 use. This is an engineering review with simulated role perspectives. No operator, signer or live rollout approval is implied.
