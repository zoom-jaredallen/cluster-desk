# TypeScript SDK for Cluster Desk viewers

Author a v2 viewer with editor completion for its resource fields and column
projections. The SDK runs locally without an npm install. The output is a JSON
declaration. Cluster Desk owns the table, theme, authentication and permissions.
The host never executes a viewer's TypeScript.

## Create and check a manifest

From this directory, use Node 24 and put the developer kit's `deskapp`
executable on your PATH. Edit `example.ts` to choose the resource and its
columns. This example creates a new file without overwriting an existing one.

```sh
node --experimental-strip-types --input-type=module <<'JS'
import { writeFileSync } from "node:fs";
import { encode, requirements } from "./index.ts";
import { widgets } from "./example.ts";
console.table(requirements(widgets));
writeFileSync("app.json", encode(widgets), {flag: "wx"});
JS
deskapp check app.json
```

`defineViewer` checks typed inputs and reports the field to correct.
`requirements` lists the namespaced APIs the viewer wants to list. Check
actual API discovery and permissions with the signed viewer review in Cluster
Desk. `encode` writes UTF-8 JSON with one trailing newline. Run `deskapp check`
on the original file. Parsing hand-edited JSON in JavaScript can silently
discard duplicate keys.

Keep the original signed bytes. Formatting or encoding a file again may
change its signature, even if the resulting JSON has identical values.
`verifySignature(bytes, signature, trustedKey)` uses Web Crypto and an
independently provisioned Ed25519 public CryptoKey. This check alone does
not establish manifest validity, compatible APIs, administrator approval
or Kubernetes permissions. Keep all signing keys outside browser code.

## Test and regenerate

Run `node --experimental-strip-types --test viewer.test.mjs` here to test
typed drafts and exact-byte verification. In the source checkout use
`python3 sdk/typescript/generate.py --check` to check for drift against
`api/module-v2.schema.json`. Omit `--check` when regenerating after a reviewed
schema change. Run `web/node_modules/.bin/tsc -p sdk/typescript` for strict
type checks and `bash sdk/check-contract.sh` to exercise the Go projection
with the TypeScript example.
