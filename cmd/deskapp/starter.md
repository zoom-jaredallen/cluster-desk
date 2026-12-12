# Cluster Desk viewer

Edit `package/app.json`. Replace example resources with namespaced, listable
APIs. The application ID belongs to your package, not the controller.
Increment the numeric version for every published change. Cluster Desk
supplies the table, namespace controls, navigation and permission feedback.

From a Cluster Desk source checkout, set `APP` to the absolute path of
this directory. Use OpenSSL 3 and a protected Ed25519 signing key outside
the project. `PUBLIC_KEY` must be independently trusted by the operator.

```sh
set -eu
go run ./cmd/deskapp check "$APP/package/app.json"
go run ./cmd/deskapp preview "$APP/package/app.json" "$APP/samples.json"
openssl pkeyutl -sign -rawin -inkey "$SIGNING_KEY" -in "$APP/package/app.json" -out "$APP/signature.bin"
openssl base64 -A -in "$APP/signature.bin" -out "$APP/package/app.json.sig"
go run ./cmd/modulecheck -dir "$APP/package" -public-key "$PUBLIC_KEY"
```

Distribute only `app.json` and `app.json.sig`. In Marketplace → Resource
viewers, review the pair and compare access, dependencies and versions.
Controllers are managed by the deployment owner. No application grants RBAC
or supplies executable code. Verify the loaded version after reconciliation.

Before releasing, exercise a populated namespace, an empty namespace, denied
list access, a missing API and a stale review. Confirm that unrelated fields
and credentials never appear. Test keyboard navigation, phone widths and
rollback with the previous signed package. Removing this viewer must retain
the controller and its data.
