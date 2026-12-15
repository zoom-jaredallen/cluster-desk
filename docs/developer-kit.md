# Cluster Desk developer kit

Build a read-only resource viewer without a cluster, login or checkout.
The kit runs on Linux and macOS on ARM64 or AMD64. Choose the archive
matching the computer where you develop. Your viewer remains a signed JSON
declaration, so it does not need a separate binary for each cluster architecture.

## First preview

Download the [release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.61).
Choose `linux` or `darwin` and `arm64` or `amd64`. Verify the archive on a
connected computer with GitHub CLI before transferring it offline.

```sh
repo=zoom-jaredallen/cluster-desk
tag=v1.5.0-rc.61
archive=deskapp-darwin-arm64.tar.gz
gh release download "$tag" --repo "$repo" --pattern "$archive"
gh attestation verify "$archive" --repo "$repo" --source-ref "refs/tags/$tag" \
  --signer-workflow "$repo/.github/workflows/verify.yml"
mkdir desk-kit
tar -xzf "$archive" -C desk-kit
cd desk-kit
./deskapp dev starters/flux-sources
```

Open the printed loopback address. Edit the first interval in
`starters/flux-sources/samples.json` and watch the Interval column change.
Try a missing field and restore it. Try dark mode, denied access and an empty
list. These are simulations. No draft grants access or contacts Kubernetes.
Stop the preview with Ctrl+C. The macOS builds carry GitHub attestations,
without Apple notarization. A local build is also available below.

## Start your own viewer

```sh
./deskapp new -template custom lab-widgets
./deskapp test lab-widgets
./deskapp compatibility lab-widgets
./deskapp benchmark -iterations 100 lab-widgets
./deskapp dev lab-widgets
```

The other starter names are `cert-manager` and `flux-sources`. Each has
a README, agent guidance, an editor schema, synthetic samples and the
manifest under `package/app.json`. Give each viewer a unique name. Use
the schema's projection list to select safe columns. Keep real exports,
credentials and signing keys outside the project. The preview server
exposes only compiled assets and the validated projection, never a file
browser or a Kubernetes proxy.

## Design and access

The preview and deployed viewer use the same table, status indicators,
filters, sorting, field summaries, focus treatment and colour tokens.
Cluster Desk owns navigation, authentication, namespace selection, live
permissions and the resource workspace. Preview toolbar controls are
development aids. Packages cannot inject executable code or replace login.
Review long values at phone width and keyboard-only navigation in both
themes. Verify the denied, partial, stale and unavailable states. An empty
table must never conceal a denied request.

The Go SDK lives in `go-sdk/sdk/viewer` and TypeScript sources in
`typescript` in the archive. In the repository they live under `sdk/`.
Read the README in each directory. Use the bundled CLI if developing
offline without a Go dependency cache. Compatibility lists required API
versions and verbs. Live access stays unknown until the host checks it.
Benchmarks measure local projection cost and process usage on synthetic
data. They cannot predict a controller's memory requirement or cluster
latency. Record host, fixture size and iteration count with results.

## Distribute a signed viewer

Use an Ed25519 PKCS#8 signing key with private file permissions. Verify
against a public key from an independent trust channel. Never add the
private key to the package or host. Packaging refuses to overwrite an
existing archive.

```sh
./deskapp package -key "$SIGNING_KEY" -out lab-widgets.zip lab-widgets
./deskapp verify -public-key "$PUBLIC_KEY" lab-widgets.zip
```

Extract the verified ZIP into an empty directory and present its two files
to **Marketplace → Repositories → Review signed viewer**. Check the signer,
namespace access and dependencies. Apply the reviewed configuration through
the existing owner. Verify the loaded revision. Retain the previous signed
version for recovery. Signing and review do not deploy a controller or
publish to a public registry. See the [operator guide](https://github.com/zoom-jaredallen/cluster-desk/blob/main/docs/modules.md).

## Build from source

From the repository root with the Go and Node versions used in CI, run
`(cd web && npm ci && npm run build:ui)`, then `make developer-kit`.
Find the host archive under `artifacts/`. The preview assets are built
separately from the cluster console. Run `make verify-development` with
Chrome and the repository test prerequisites for the full suite.

## Publish a repository snapshot

RC39 includes a lightweight Go module for viewer and Marketplace authoring.
Use the signed repository guide in REGISTRY.md (docs/registry.md in source)
and the example index and editor schemas in starters/marketplace. Registry
entries are descriptive and confer no installation or viewer permissions.

For independent host ABI 2 administration updates, follow the
[workspace signing and recovery guide](marketplace.md#independent-workspace-releases).
The viewer SDK and its publisher keys grant no executable workspace access.
