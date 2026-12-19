#!/bin/bash
# Workstation side of the live GitHub gate. The caller supplies the existing
# identity-checked SSH wrapper that runs stdin in the private Pi test directory.
set -euo pipefail
repo=${DNS_PI_GITHUB_REPO:?Set the private qualification repository}
branch=${DNS_PI_GITHUB_BRANCH:?Set the isolated test branch}
target=${DNS_PI_TARGET:?Set the approved Pi test wrapper}
[[ "$repo" =~ ^[a-zA-Z0-9-]+/cluster-desk-qualification$ ]]
[[ "$branch" =~ ^codex/externaldns-pi5-[a-zA-Z0-9-]+$ ]]
[[ "$1" =~ ^(connect|rotate|rollback|retire|remove)$ ]]
[[ "$2" =~ ^(qaunifi|qaaws)$ ]]
[[ "$3" =~ ^[0-9a-f]{40}$ ]]

function verify_head() {
  test "$(gh api --hostname github.com "repos/$repo" --jq '.private')" = true
  test "$(gh api --hostname github.com "repos/$repo/git/ref/heads/$branch" --jq '.object.sha')" = "$3"
}
verify_head "$@"
"$target" <<END
DNS_PI_GITHUB_REPO=$repo DNS_PI_GITHUB_BRANCH=$branch bash verify-flux.sh $1 $2 $3
END
verify_head "$@"
