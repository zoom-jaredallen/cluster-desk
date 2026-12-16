# Phase 2 · Candidate authoring kit

16 December 2026 · SDK owner · Base `cf605b8` · [Ledger](../app-marketplace.md#phase-ledger)

The first CLI test failed on the missing `application` verb. Added the [standalone workflow](../../../examples/marketplace/README.md) in `cmd/deskapp`, render inspection and values binding under `sdk/marketplace/application` and two example directories. No production UI, live access or signing. No module changes.

Built `go build -o "$scratch/deskapp" ./cmd/deskapp` with Go 1.26.4. From a separate directory, ran all five commands twice against Jellyfin chart 3.7.0 using Helm 3.19.0 and Kubernetes 1.34.0 capabilities. Compared new outputs with `cmp`. The candidate was byte-identical with SHA-256 `cde31e2299e182b5ba518ed2d4382e06aa512d3cdf61784f2969c58de308cdac`. Both tests used simulated claims in media with fresh synthetic evidence and private 8096/TCP. The Deployment, tokenless ServiceAccount and internal Service matched. The local index pin and both Linux manifest digests came from the [registry record](https://hub.docker.com/v2/repositories/jellyfin/jellyfin/tags/12.4). The synthetic two-Deployment example rendered all three expected images including the init container.

`DESK_JELLYFIN_CHART=/path/to/verified.tgz go test -race ./sdk/marketplace/... ./cmd/deskapp ./sdk/viewer` passed. Scoped `go test -race ./internal/app -run 'TestMarket'` and `make framework` passed. Altered bytes, symlinks, missing architecture, traversal, hidden inputs, unapproved workloads, privileged init, mismatched image, token automount and hooks rejected. Zero writes to Kubernetes. No native execution, registry promotion, dependency charts, privileged workloads or managed external routes tested. Delete local outputs to clean up. Revert this phase to remove the application subcommand without changing the old registry or viewer verbs.

## Standards

Three findings at `cf605b8...1ef4cbb`. A promoted Go buffer method bypassed the output limit. A subprocess regression now enforces it. The private adapter rejects native TLS, extended resources and Pod resource claims. Extracted initialization and render stages.

## Spec

Three findings on the same revision, including the device issue above. The adapter now also rejects an unmounted PVC and excess accounts. The independent reviewer reproduced the same digest twice outside the checkout. All five commands ran with no host files needed at runtime.

Corrected head `ba97a47`. Reproduced the negative cases before repair, reran the SDK, viewer and CLI race suites and Go vet. The rebuilt kit produced the same candidate hash. Accept for private offline candidate work in Phase 3. This binary is local and unreleased.
