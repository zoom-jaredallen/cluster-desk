#!/usr/bin/env bash
# Registry replicas may briefly return 404 immediately after the index push.
# Retry only the read. Never republish or sign a different index.
set -euo pipefail
image=${1:?expected image tag}
digest=${2:?expected index digest}
[[ "$digest" =~ ^sha256:[a-f0-9]{64}$ ]]
index=$(mktemp)
trap 'rm -f "$index"' EXIT

for attempt in 1 2 3; do
  if docker buildx imagetools inspect "$image" --raw >"$index"; then
    actual=$(shasum -a 256 "$index" | cut -d ' ' -f1)
    if [[ "sha256:$actual" != "$digest" ]]; then
      echo "Registry tag resolved to an unexpected digest for $image" >&2
      exit 1
    fi
    jq -e '[.manifests[].platform | select(.os=="linux") | .architecture] | sort == ["amd64","arm64"]' "$index"
    exit 0
  fi
  if [[ $attempt -lt 3 ]]; then sleep 15; fi
done
echo "Could not read the published index for $image" >&2
exit 1
