#!/usr/bin/env bash
# Read-only GitHub checks. Keep the independently verified files for the coordinator.
set -euo pipefail
if [[ $# -lt 4 || $# -gt 5 || ( $# == 5 && $5 != --published ) ]]; then
  echo "Usage: $0 OWNER/REPO TAG EXPECTED_FULL_SHA RUN_ID [--published]" >&2
  exit 2
fi
repo=$1 tag=$2 commit=$3 run=$4
if [[ ! $repo =~ ^[[:alnum:]_.-]+/[[:alnum:]_.-]+$ || ! $tag =~ ^v[0-9][0-9A-Za-z.-]*$ || ! $commit =~ ^[0-9a-f]{40}$ || ! $run =~ ^[0-9]+$ ]]; then
  echo "Supply a repository, version tag, full reviewed commit and numeric run ID." >&2
  exit 2
fi
cd "$(dirname "$0")/../.."
if [[ $(git rev-parse --verify "refs/tags/$tag^{commit}") != "$commit" ]]; then
  echo "Fetch the tag and check it against the reviewed commit." >&2
  exit 1
fi
dir=$(mktemp -d "${TMPDIR:-/tmp}/cluster-desk-verification.XXXXXXXX")
echo "Evidence directory: $dir"
gh run view "$run" --repo "$repo" --json headBranch,headSha,event,conclusion,jobs >"$dir/run.json"
jq -e --arg tag "$tag" --arg sha "$commit" '
  .event == "push" and .headBranch == $tag and .headSha == $sha and .conclusion == "success"
  and ((["contracts","Native amd64","Native arm64","publish"] -
        [.jobs[] | select(.conclusion == "success") | .name]) == [])
' "$dir/run.json" >/dev/null || { echo "Wrong run or missing successful release jobs." >&2; exit 1; }

for artifact in helm-distribution offline-distributions; do
  gh run download "$run" --repo "$repo" -n "$artifact" -D "$dir/files"
done
if jq -e '.jobs[] | select(.name == "Developer kit arm64")' "$dir/run.json" >/dev/null; then
  for arch in amd64 arm64; do
    gh run download "$run" --repo "$repo" -n "developer-$arch" -D "$dir/files"
  done
fi
gh run download "$run" --repo "$repo" -n release-verification -D "$dir/report"
python3 -B scripts/verify_release.py --repo "$repo" --tag "$tag" --commit "$commit" \
  --directory "$dir/files" >"$dir/local.json"
jq -e --slurp 'length == 2 and .[0] == .[1]' \
  "$dir/local.json" "$dir/report/release-verification.json" >/dev/null || {
  echo "Independent verification differs from the workflow report." >&2
  exit 1
}
if [[ ${5:-} == --published ]]; then
  gh release view "$tag" --repo "$repo" --json isDraft,assets >"$dir/hosted.json"
  jq -e --slurpfile report "$dir/local.json" '
    (.isDraft == false) and
    ((.assets | map({key:.name,value:.digest}) | from_entries) ==
     ($report[0].sha256 | with_entries(.value = "sha256:" + .value)))
  ' "$dir/hosted.json" >/dev/null || { echo "Hosted release or asset digests differ." >&2; exit 1; }
  echo "Published asset hashes match."
fi
echo "Verified candidate"
cat "$dir/local.json"
