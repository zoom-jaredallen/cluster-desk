#!/bin/bash
# Read-only gate on the dedicated lab node. Run from its private test directory.
set -euo pipefail
function pi_kube() { sudo -n k3s kubectl "$@"; }
test "$(hostname)" = pi5
test "$(uname -m)" = aarch64
test "$(pi_kube config current-context)" = default
test "$(pi_kube config view --minify -o jsonpath='{.clusters[0].cluster.server}')" = https://127.0.0.1:6443
test "$(pi_kube get namespace kube-system -o jsonpath='{.metadata.uid}')" = "$(cat cluster.uid)"
test "$(pi_kube get nodes -o name)" = node/pi5

operation=${1:?Expected lifecycle operation}
profile=${2:?Expected fixture profile}
commit=${3:?Expected reviewed Git revision}
[[ "$commit" =~ ^[0-9a-f]{40}$ ]]
[[ "$profile" = qaunifi || "$profile" = qaaws || "$profile" = qacf ]]
branch=main
if [[ -n "${DNS_PI_GITHUB_REPO:-}" ]]; then
  branch=${DNS_PI_GITHUB_BRANCH:?Set the dedicated qualification branch}
  [[ "$branch" = codex/externaldns-pi5-* ]]
  [[ "$DNS_PI_GITHUB_REPO" =~ ^[a-zA-Z0-9-]+/cluster-desk-qualification$ ]]
  source_url=$(pi_kube -n cd-dns-flux get gitrepository dns -o jsonpath='{.spec.url}')
  test "$source_url" = "ssh://git@ssh.github.com:443/$DNS_PI_GITHUB_REPO.git"
  test "$(pi_kube -n cd-dns-flux get gitrepository dns -o jsonpath='{.spec.ref.branch}')" = "$branch"
else
  test "$commit" = "$(git -C desk.git rev-parse HEAD)"
fi
ns="cd-dns-$profile"
case "$operation" in
  connect|retire) expected=1 ;;
  rotate|rollback) expected=2 ;;
  remove) expected=0 ;;
  *) exit 2 ;;
esac

function revision_applied() {
  local revision="$branch@sha1:$commit"
  test "$(pi_kube -n cd-dns-flux get gitrepository dns -o jsonpath='{.status.artifact.revision}')" = "$revision" &&
    test "$(pi_kube -n cd-dns-flux get kustomization dns -o jsonpath='{.status.lastAppliedRevision}')" = "$revision"
}
function credentials_converged() {
  local sealed secrets
  sealed=$(pi_kube -n "$ns" get sealedsecrets -o name) || return 1
  secrets=$(pi_kube -n "$ns" get secrets -o name) || return 1
  test "$(printf '%s' "$sealed" | awk 'END {print NR}')" = "$expected" &&
    test "$(printf '%s' "$secrets" | awk 'END {print NR}')" = "$expected"
}
for i in {1..60}; do
  if revision_applied && credentials_converged; then break; fi
  sleep 2
done
revision_applied
credentials_converged
pi_kube wait -n cd-dns-flux --for=condition=Ready gitrepository/dns kustomization/dns --timeout=60s
if test "$expected" = 0; then
  # Keep the test-only RoleBindings separate from the signed application's RBAC.
  test -z "$(pi_kube -n "$ns" get deployment/external-dns serviceaccount/external-dns role/external-dns rolebinding/external-dns-viewer --ignore-not-found -o name)"
  pi_kube wait -n "$ns" --for=delete pod -l app.kubernetes.io/name=external-dns --timeout=90s
  test -z "$(pi_kube -n "$ns" get pods -o name)"
else
  pi_kube -n "$ns" rollout status deployment/external-dns --timeout=120s
  refs=$(pi_kube -n "$ns" get deployment external-dns -o 'jsonpath={.spec.template.spec.containers[*].env[*].valueFrom.secretKeyRef.name}' | xargs -n1 | sort -u)
  [[ "$refs" =~ ^provider(-[a-z0-9-]+)?$ ]]
  if test "$operation" = rotate; then test "$refs" != provider; fi
  if test "$operation" = rollback; then test "$refs" = provider; fi
  pi_kube -n "$ns" wait --for=condition=Synced --timeout=60s "sealedsecret/$refs"
  uid=$(pi_kube -n "$ns" get sealedsecret "$refs" -o jsonpath='{.metadata.uid}')
  test -n "$uid"
  test "$uid" = "$(pi_kube -n "$ns" get secret "$refs" -o jsonpath='{.metadata.ownerReferences[0].uid}')"
  test "$(pi_kube -n "$ns" get secret "$refs" -o jsonpath='{.immutable}')" = true
fi
revision_applied
echo "PASS Flux $operation $profile $commit"
