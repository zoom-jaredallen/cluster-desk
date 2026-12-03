#!/usr/bin/env bash
# Keep the chart identical to the tagged source and supply the verified index separately.
set -euo pipefail
if [[ $# != 4 ]]; then
  echo "Usage: $0 VERSION GHCR_REPOSITORY INDEX_DIGEST OUTPUT_DIRECTORY" >&2
  exit 2
fi
version=$1
repo=$2
digest=$3
out=$4
chart=$(dirname "$0")/../deploy/chart
[[ "$repo" =~ ^ghcr\.io/[a-z0-9._-]+/[a-z0-9._-]+$ ]] || { echo "Invalid GHCR repository" >&2; exit 1; }
[[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || { echo "Expected a SHA-256 image index digest" >&2; exit 1; }
metadata=$(helm show chart "$chart")
for key in version appVersion; do
  actual=$(awk -v key="$key:" '$1==key {gsub(/"/,"",$2); print $2}' <<<"$metadata")
  [[ -n "$actual" && "$actual" == "$version" ]] || { echo "Chart $key must match $version" >&2; exit 1; }
done
mkdir -p "$out"
helm package "$chart" --destination "$out"
cat >"$out/cluster-desk-values.yaml" <<VALUES
image:
  repository: $repo
  digest: $digest
allowWrites: false
networkPolicy:
  enabled: true
  allowedPeers: []
VALUES
helm template cluster-desk "$out/cluster-desk-$version.tgz" -f "$out/cluster-desk-values.yaml" >/dev/null
