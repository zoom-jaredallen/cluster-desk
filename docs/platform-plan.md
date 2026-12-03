# 1.3 implementation and verification

1. Extend the versioned REST contract and shared client-go layer. Check role, namespace, object identity and current permissions on writes. Keep Secret payloads out of responses, audit fields and saved browser state.
2. Add drawers for ConfigMaps, write-only Opaque Secrets, namespace lifecycle and Flux Helm releases. Use a dedicated release identity. Preserve existing GitOps ownership.
3. Extend workload creation and controller edits with validated container configuration, resource references, mounts, probes and sidecars.
4. Apply admission constraints before broadening service account grants. Test denials, stale reviews, mobile forms, chart rendering and native builds.
5. Verify the signed candidate, update Kubelab pins through Flux, exercise disposable fixtures, check existing guests and remove fixtures.
