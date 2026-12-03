# Cluster Desk 0.5 VM administration

The release should let a solo operator complete everyday VM work through the existing password-protected browser. Keep the existing read-only, local and Kubernetes caller profiles available.

1. Add guarded KubeVirt power actions, stopped configuration changes and deletion review in the Go API. Verify identity, revision, storage ownership and conflict behavior before connecting the controls.
2. Add a separate managed ingress profile. Require TLS in both directions, an exact trusted client certificate, an explicit username-to-role mapping and a namespace allowlist. Continue to enforce Kubernetes RBAC through a rotating workload identity. Preserve caller separation for consoles and activity.
3. Show permissions and eligible namespaces in the UI. Add individual and bulk controls, per-VM outcomes, metadata editing and disk retention review. Cover desktop and mobile in Chromium.
4. Record bounded operation history without bodies, credentials or query strings. Distinguish accepted work from observed completion. Refresh the CDI signer bundle on uploads.
5. Publish native images, Helm files and offline artifacts. Verify provenance. Roll out by Flux with an authenticated Traefik backend, namespace RoleBindings and a dedicated test namespace. Keep existing VM workloads untouched.
6. Exercise disposable native guests on both architectures, inspect stored bytes, test consoles and lifecycle actions and confirm cleanup. Document unsupported combinations and rollback.

## Decisions

- The existing login receives the application administrator tier in four user-selected namespaces. The Kubernetes identity has only the required verbs. Use a dedicated lab namespace for mutations during qualification.
- The ingress removes Basic credentials. A dedicated client certificate authenticates its identity header to the backend. The existing header-only viewer stays read-only.
- Retention is the default when removing a VM. Require explicit review of storage ownership before a destructive option.
