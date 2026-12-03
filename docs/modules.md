# Package a resource viewer

Cluster Desk v0.1 accepts the `clusterdesk.local/v1` declarative manifest. The [schema](../api/module-v1.schema.json) lists the field projections. Each resource must be a listable namespaced API whose discovered kind matches the manifest. The server uses the requesting user's credential for discovery and reads. Optional modules open no background watches. Missing fields render as an em dash. A missing API, forbidden list or incompatible resource produces a separate diagnostic.

## Compatibility

| Cluster Desk 0.1 preview input | Behaviour |
| --- | --- |
| `clusterdesk.local/v1` viewer | Reads one to four namespaced resource types. Each type can project up to eight columns. The same JSON works on ARM64 and AMD64. |
| Unknown manifest version or invalid signature with trust configured | Package validation fails before the application starts. Use the matching release’s `modulecheck` before rollout. |
| Missing CRD version or mismatched kind | Discovery reports the unavailable or incompatible resource. Update the declared API and sign the revised package. |
| Missing optional status field | The viewer keeps the row and displays an em dash for that value. |
| Caller lacks namespace access | Kubernetes denies the read. Installing a viewer grants no permissions. |

## Validate a package

The [Velero example](../examples/modules/backups.json) comes with a detached Ed25519 signature and a demonstration public key. Run the same verifier used during application startup.

```sh
go run ./cmd/modulecheck -dir examples/modules -public-key examples/module-trust/example.pem
go test ./internal/modules
```

For a production package, use your own Ed25519 signing key. With OpenSSL 3, sign the exact manifest bytes, then Base64 encode the detached signature.

```sh
openssl pkeyutl -sign -rawin -inkey signer.pem -in backups.json -out signature.bin
openssl base64 -A -in signature.bin -out backups.json.sig
openssl pkey -in signer.pem -pubout -out public.pem
```

Mount the JSON and its sibling `.json.sig` in the directory specified by `CLUSTERDESK_MODULE_DIR`. Set `CLUSTERDESK_MODULE_PUBLIC_KEY` to the public PEM in an independently administered mount. Helm accepts separate `modulesConfigMap` and `moduleTrustConfigMap` names. The latter must contain `public.pem`. A bad signature prevents startup. Retain the previous chart revision until the new pod becomes Ready. Upgrading or removing a package requires a pod rollout. Removing the viewer preserves its underlying resources. Local administrator-managed unsigned manifests remain available when no public key is configured. Keep the signing private key off the cluster.

Set `CLUSTERDESK_DISABLED_MODULES` to a comma-separated list of module IDs, including `vms`, `disks`, or `workloads`. The profile filters navigation and enforces disabled operations on the server. Disabled VM and disk features allocate no inventory lists or watch streams.
