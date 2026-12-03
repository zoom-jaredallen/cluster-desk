#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp -d)
trap 'rm -r "$out"' EXIT
version=$(awk '$1=="version:" {print $2}' deploy/chart/Chart.yaml)
if [[ ${GITHUB_REF_TYPE:-} == tag && ${GITHUB_REF_NAME:-} != "v$version" ]]; then
  echo "Update chart and app versions before tagging a release" >&2
  exit 1
fi
repo=ghcr.io/example/cluster-desk
digest=sha256:$(printf '%064d' 1)
bash scripts/package-chart.sh "$version" "$repo" "$digest" "$out"
chart=$out/cluster-desk-$version.tgz
values=$out/cluster-desk-values.yaml
helm template desk "$chart" -f "$values" >"$out/rendered"
grep -Fq "image: \"$repo@$digest\"" "$out/rendered"
grep -q 'type: ClusterIP' "$out/rendered"
grep -Fq 'ingress: []' "$out/rendered"
if grep -Eq 'allow-writes=true|^kind: (Ingress|ClusterRoleBinding|RoleBinding)$' "$out/rendered"; then
  echo 'The default evaluation release must stay private and read-only' >&2
  exit 1
fi
for args in "0.0.0-wrong $repo $digest" "$version $repo sha256:bad" "$version $repo:latest $digest"; do
  read -r v r d <<<"$args"
  if bash scripts/package-chart.sh "$v" "$r" "$d" "$out/invalid" 2>/dev/null; then
    echo 'Unexpected acceptance of invalid release metadata' >&2
    exit 1
  fi
done
