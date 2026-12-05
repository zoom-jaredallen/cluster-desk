# Offline installation on K3s

The tag workflow produces a signed multi-architecture container image and two attested offline archives. Each archive contains one Linux image, SPDX inventories for the image and the web dependency lockfile, the Helm chart and installation values pinned to the release commit and architecture.

On a connected workstation, download the archive for your node from the [candidate release](https://github.com/zoom-jaredallen/cluster-desk/releases/tag/v1.5.0-rc.16). Tagged workflows also save both files in the `offline-distributions` Actions artifact. Set the expected repository and tag independently of the archive. Verify provenance, download the attestation and save a trusted root before moving the files across the air gap.

```sh
repo=zoom-jaredallen/cluster-desk
tag=v1.5.0-rc.16
arch=arm64
archive="offline-$arch.tar.gz"
workflow="$repo/.github/workflows/verify.yml"
gh attestation verify "$archive" --repo "$repo" --source-ref "refs/tags/$tag" --signer-workflow "$workflow"
gh attestation download "$archive" --repo "$repo"
gh attestation trusted-root > trusted-root.jsonl
```

Transfer the archive and the downloaded `sha256:….jsonl` attestation. Deliver the trusted root through your trusted administrative channel. On the disconnected workstation, set the same repository, release tag, architecture, archive and workflow variables. Point `bundle` to the downloaded JSONL attestation. Verify before extraction.

```sh
gh attestation verify "$archive" --repo "$repo" --source-ref "refs/tags/$tag" \
  --signer-workflow "$workflow" --bundle "$bundle" --custom-trusted-root trusted-root.jsonl
mkdir -p "cluster-desk-$tag-$arch"
tar -xzf "$archive" -C "cluster-desk-$tag-$arch"
cd "cluster-desk-$tag-$arch"
gzip -dc "cluster-desk-$arch.tar.gz" | sudo k3s ctr images import -
helm upgrade --install cluster-desk deploy/chart --namespace cluster-desk --create-namespace \
  --values offline-values.json --wait --timeout 3m
```

Run the image import on every eligible node. The chart uses `imagePullPolicy: Never` and an architecture selector from the bundled values. The management pod can observe both architectures. Existing KubeVirt and CDI controllers supply their own images. For an upgrade, import the new image first and retain the old one until the rollback window closes. An immutable tag per source commit lets Helm rollback select the previous release. Configure Cluster Desk's TLS and identity values for your installation before exposing the service.

## Optional Linux tools

The native bundles include `tools.tar.gz`. Once the outer bundle is verified, extract the inner archive for the native `clusterdesk-mcp` and `modulecheck` executables. The integration runs as a separate process. See the bundled MCP guide and [viewer migration instructions](modules.md).

For the published RC16 archives, stage the [v2 schema](https://github.com/zoom-jaredallen/cluster-desk/blob/33f227cdc4c94ef4c61bd1acf353cea818ec98b2/api/module-v2.schema.json) and [public Flux snapshots](https://github.com/zoom-jaredallen/cluster-desk/tree/33f227cdc4c94ef4c61bd1acf353cea818ec98b2/internal/catalog/viewers) separately if you need them offline. From a verified checkout, export those paths alongside the archive and extract them at its root.

```sh
git archive --format=tar -o viewer-inputs.tar 33f227cdc4c94ef4c61bd1acf353cea818ec98b2 api/module-v2.schema.json internal/catalog/viewers
```

Verify the trust key independently before enabling a viewer. The packager on main includes these files in subsequent tool bundles.
