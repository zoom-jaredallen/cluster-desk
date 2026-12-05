#!/usr/bin/env bash
# Destructive only inside this new, privileged Docker K3s. Never reuse a context.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
binary=${1:?supply a freshly built Cluster Desk binary}
k=$(command -v kubectl)
work=$(mktemp -d)
export KUBECONFIG="$work/kubeconfig"
cleanup() {
  if [[ -n ${pid:-} ]]; then kill "$pid" 2>/dev/null || true; wait "$pid" || true; fi
  if [[ -n ${id:-} ]]; then docker rm -fv "$id" >/dev/null; fi
  rm -rf "$work"
}
trap cleanup EXIT
id=$(docker run -d --privileged -p 127.0.0.1::6443 "${K3S_IMAGE:-rancher/k3s:v1.34.13-k3s1}" server --disable traefik,servicelb,metrics-server,local-storage,coredns)
address=$(docker port "$id" 6443)
for _ in {1..90}; do
  if docker exec "$id" cat /etc/rancher/k3s/k3s.yaml >"$work/config" 2>/dev/null; then
    sed "s/127.0.0.1:6443/$address/" "$work/config" >"$KUBECONFIG"
    if kubectl get "node/${id:0:12}" >/dev/null 2>&1; then break; fi
  fi
  sleep 2
done
node=${id:0:12}
kubectl wait --for=condition=Ready "node/$node" --timeout=2m
kubectl apply -f examples/managed/operations-policy.yaml -f examples/managed/operations-roles.yaml
sa=cluster-desk:cluster-desk
kubectl create clusterrolebinding read --clusterrole=cluster-desk-operations-read --serviceaccount=$sa
kubectl create clusterrolebinding scheduling --clusterrole=cluster-desk-node-scheduling --serviceaccount=$sa
kubectl create clusterrolebinding limits --clusterrole=cluster-desk-namespace-limits --serviceaccount=$sa
kubectl create namespace trial
printf '#!/bin/sh\nexec "%s" --as=system:serviceaccount:%s "$@"\n' "$k" "$sa" >"$work/kubectl"
chmod 700 "$work/kubectl"
deny() {
  if "$@" >"$work/result" 2>&1 || ! grep -q 'denied request' "$work/result"; then
    echo 'Expected admission denial' >&2
    exit 1
  fi
}
for _ in {1..30}; do
  if "$work/kubectl" -n trial create quota unmanaged --hard=pods=2 --dry-run=server >"$work/result" 2>&1; then sleep 1; else
    if grep -q 'denied request' "$work/result"; then break; fi
    sleep 1
  fi
done
deny "$work/kubectl" -n trial create quota unmanaged --hard=pods=2 --dry-run=server
for patch in '{"spec":{"unschedulable":true,"taints":[{"key":"test","effect":"NoSchedule"}]}}' \
  '{"spec":{"unschedulable":true},"metadata":{"labels":{"test":"x"}}}' \
  '{"spec":{"unschedulable":true},"metadata":{"annotations":{"test":"x"}}}'; do
  deny "$work/kubectl" patch node "$node" --dry-run=server --type merge -p "$patch"
done
# A namespace may be reconciled by Flux while the policy itself is independent.
kubectl label namespace trial kustomize.toolkit.fluxcd.io/name=example
claim='{"apiVersion":"v1","kind":"ResourceQuota","metadata":{"name":"probe","labels":{"clusterdesk.local/policy-managed":"true"}},"spec":{"hard":{"pods":"2"}}}'
echo "$claim" >"$work/probe.json"
"$work/kubectl" -n trial create --dry-run=server -f "$work/probe.json"
kubectl label namespace trial clusterdesk.local/protected=true
deny "$work/kubectl" -n trial create --dry-run=server -f "$work/probe.json"
port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
PATH="$work:$PATH" CLUSTERDESK_NODE_MAINTENANCE=true "$binary" -listen "127.0.0.1:$port" -allow-writes -kubeconfig "$KUBECONFIG" >"$work/server" 2>&1 &
pid=$!
for _ in {1..30}; do
  kill -0 "$pid"
  if curl -fs "http://127.0.0.1:$port/readyz" >/dev/null; then break; fi
  sleep 1
done
python3 - "$node" "$port" <<'PY'
import json, subprocess, sys, urllib.error, urllib.request

node, port = sys.argv[1:]
def get():
    return json.loads(subprocess.check_output(["kubectl", "get", "node", node, "-o", "json"]))

def post(body, expected):
    req = urllib.request.Request("http://127.0.0.1:"+port+"/api/v1/operations/node-scheduling",
        data=json.dumps(body).encode(), headers={"Content-Type":"application/json","X-ClusterDesk-Request":"1"})
    try:
        response = urllib.request.urlopen(req, timeout=30)
    except urllib.error.HTTPError as e:
        response = e
    if response.status != expected:
        raise RuntimeError(f"Expected {expected}, got {response.status}")
    return json.load(response)

for operation in ["cordon","uncordon"]:
    body = dict(operation=operation,name=node,targetUid=get()["metadata"]["uid"])
    post(dict(body,targetUid="changed"),409)
    review = post(body,200)
    if get()["spec"].get("unschedulable",False) != (operation=="uncordon"):
        raise RuntimeError("Review mutated scheduling")
    body["confirm"] = {key:review[key] for key in ("name","token","expires")}
    post(body,202)
    if get()["spec"].get("unschedulable",False) != (operation=="cordon"):
        raise RuntimeError("Scheduling change not observed")
    post(body,409)
    print(operation, "and replay rejection verified")
PY
