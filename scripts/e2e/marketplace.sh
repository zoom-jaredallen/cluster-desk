#!/usr/bin/env bash
# Explicitly invoked on an isolated Docker host. Never use an ambient cluster.
set -euo pipefail
umask 077
: "${ARCH:?Set ARCH to arm64 or amd64}"
case "$ARCH" in arm64|amd64) ;; *) exit 2 ;; esac
work=$(mktemp -d)
id=
cleanup() {
  if [[ -n "$id" ]]; then docker rm -fv "$id" >/dev/null; fi
  rm -rf -- "$work"
}
trap cleanup EXIT
export KUBECONFIG="$work/config"
unset HELM_KUBECONTEXT HELM_KUBEAPISERVER HELM_KUBETOKEN
curl --retry 3 -fsSL https://cert-manager.io/public-keys/cert-manager-keyring-2021-09-20-1020CF3C033D4F35BAE1C19E1226061C665DF13E.gpg -o "$work/keyring.gpg"
echo "3c150100c94f127dc92acbc5d71dc6417cd87b726fc542ea5e15e8f98653284c  $work/keyring.gpg" | shasum -a 256 -c -
for version in v1.21.2 v1.21.3; do
  helm pull oci://quay.io/jetstack/charts/cert-manager --version "$version" \
    --verify --keyring "$work/keyring.gpg" --destination "$work"
done
id=$(docker run -d --privileged --platform "linux/$ARCH" -p 127.0.0.1::6443 \
  rancher/k3s@sha256:fb940fd33b04fe6894e5c09ca1d976e25a5eb378e2ee49144401d660dd1d306f \
  server --disable=traefik,servicelb,metrics-server)
endpoint=$(docker port "$id" 6443/tcp)
[[ "$endpoint" =~ ^127\.0\.0\.1:[0-9]+$ ]]
for i in {1..90}; do
  docker exec "$id" cat /etc/rancher/k3s/k3s.yaml >"$work/raw" 2>/dev/null || { sleep 2; continue; }
  sed "s@127.0.0.1:6443@$endpoint@g" "$work/raw" >"$KUBECONFIG"
  if kubectl get node "${id:0:12}" >/dev/null 2>&1; then break; fi
  sleep 2
done
kubectl wait node/"${id:0:12}" --for=condition=Ready --timeout=120s
test "$(kubectl get node "${id:0:12}" -o jsonpath='{.status.nodeInfo.architecture}')" = "$ARCH"
kubectl -n kube-system wait --for=create deployment/coredns --timeout=100s
kubectl -n kube-system rollout status deployment/coredns --timeout=120s
run_tool() {
  python3 -B internal/catalog/standalone/lifecycle.py "$@" --kubeconfig "$KUBECONFIG" --context default \
    --chart-dir "$work" --keyring "$work/keyring.gpg" --approve-cluster-scope >"$work/result"
}
run_tool ensure
run_tool rollback --expected-revision 1
run_tool upgrade --expected-revision 2
kubectl -n cert-manager create -f - <<'YAML'
apiVersion: cert-manager.io/v1
kind: Issuer
metadata:
  name: rc36
spec:
  selfSigned: {}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: rc36
spec:
  dnsNames: [rc36.example.test]
  secretName: rc36-issued
  issuerRef:
    name: rc36
YAML
kubectl -n cert-manager wait --for=condition=Ready certificate/rc36 --timeout=90s
if run_tool remove --expected-revision 3 --approve-controller-removal 2>"$work/refusal"; then exit 1; fi
grep -q 'Live dependent resources' "$work/refusal"
kubectl -n cert-manager delete certificate/rc36 issuer/rc36
kubectl -n cert-manager wait --for=delete certificaterequests --all --timeout=60s
run_tool remove --expected-revision 3 --approve-controller-removal
test "$(kubectl get crd -o name | grep -c 'cert-manager.io$')" = 6
kubectl -n cert-manager get secret rc36-issued -o name
run_tool report
python3 - "$work/result" <<'PY'
import json, sys
with open(sys.argv[1]) as stream:
    data = json.load(stream)
assert data["marker"]["state"] == "retained"
assert data["release"]["status"] == "uninstalled"
assert [h["chart"] for h in data["history"]] == [
    "cert-manager-v1.21." + v for v in ("3", "2", "3")]
print("Install, rollback, upgrade, issuance, refusal and retention passed")
PY
