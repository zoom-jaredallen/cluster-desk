# Your first Cluster Desk viewer

Open a terminal in this directory with the released `deskapp` on your PATH.
Start a private preview and open the loopback link printed in the terminal.

```sh
deskapp dev
```

Edit a column label in `package/app.json`, save and refresh. Change
`condition.Ready` in the manifest to an unsupported path and check the
validation message. Undo that change before continuing. Stop the server with
Ctrl+C. No cluster, credentials or signing key are needed for this step.

Use the bundled `module-v2.schema.json` as the editor schema for
`package/app.json`. Keep editor settings outside the manifest. The host
owns navigation, tables, accessible controls, authentication and permissions.
Choose namespaced Kubernetes APIs with list access and the smallest useful
set of projections. Use a unique ID for the viewer and increment its numeric
version for each published change.

## Check the result

```sh
deskapp check package/app.json
deskapp preview package/app.json samples.json
deskapp test
deskapp compatibility
deskapp benchmark -iterations 100
```

The preview prints projected rows. Edit the synthetic examples to match
any API or kind changes. The test command runs `samples.json`, then the
optional `samples-empty.json` and `samples-not-ready.json`. The latter two
must return zero rows and a first row with status “Not ready”, respectively.
If your viewer has no readiness column, remove the optional not-ready fixture.

The compatibility report lists required APIs and verbs. Live access stays
unknown offline. The benchmark measures repeated local validation and
projection of `samples.json`. The process CPU time and lifetime peak RSS
are available on Linux and macOS. Cumulative heap allocations are separate
from resident memory. The numbers exclude browser rendering, network requests
and cluster controllers. Never infer a deployment minimum from these samples.

## Sign and verify

Keep a protected Ed25519 PKCS#8 PEM signing key outside the project. The
operator obtains the trusted public key independently in PKIX PEM format.
Set `SIGNING_KEY` and `PUBLIC_KEY` to their absolute paths. Restrict the
signing key to its owner with `chmod 600` on Linux and macOS.

```sh
deskapp package -key "${SIGNING_KEY:?Select your signing key}" -out viewer.zip
deskapp verify -public-key "${PUBLIC_KEY:?Select a trusted key}" viewer.zip
```

The command signs the exact manifest bytes, checks the result and writes a
new ZIP. Choose a fresh output name for each build. Distribute this ZIP
unchanged. Verification checks its canonical format and signature. Compare
the reported signer fingerprint against the operator's trusted key.

Extract only the verified `app.json` and `app.json.sig` files into a fresh
folder. In Marketplace → Repositories, choose **Review signed viewer** and
select those two files. Review access and version differences before applying
through the deployment owner. Retain the prior signed package for recovery.
A viewer cannot grant access, run custom code or install a controller.

## Permission review

Read permissions.yaml before approval. It includes the SHA-256 digest of
package/app.json, the host list operations, and empty installer and runtime
sections. This report cannot grant access. The server derives privileges
again from the signed manifest. After changing app.json, regenerate the report
from this directory and inspect the difference before signing.

```sh
deskapp permissions > permissions.new && mv permissions.new permissions.yaml
deskapp test
```

Keep the report alongside the signed ZIP for review. Do not put a Role,
RoleBinding, service account token or private key in the viewer archive.
