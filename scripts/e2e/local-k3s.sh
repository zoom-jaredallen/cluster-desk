#!/usr/bin/env bash
# Provision one fresh Docker-backed K3s and install Cluster Desk plus real CDI.
set -euo pipefail
: "${CDI_OPERATOR_FILE:?set to the multi-architecture CDI operator manifest}"
: "${CDI_CR_FILE:?set to its CDI custom resource}"
image=${DESK_IMAGE:-cluster-desk:local}
helm=${HELM:-helm}
repo=$(cd "$(dirname "$0")/../.." && pwd)
sandbox_dir=$(mktemp -d "${TMPDIR:-/tmp}/clusterdesk-e2e.XXXXXXXX")
name="clusterdesk-e2e-${sandbox_dir##*.}"
export KUBECONFIG="$sandbox_dir/kubeconfig"
umask 077
printf 'Sandbox %s\nKubeconfig %s\n' "$name" "$KUBECONFIG"
printf '%s\n' "$name" > "$sandbox_dir/container"
docker run --detach --name "$name" --privileged --label clusterdesk.qualification=true \
  --tmpfs /run --tmpfs /var/run -p 127.0.0.1::6443 \
  "${K3S_IMAGE:-rancher/k3s:v1.34.13-k3s1}" server --disable traefik,servicelb,metrics-server > "$sandbox_dir/id"
for ((i=0; i<90; i++)); do
  if docker exec "$name" kubectl get --raw=/readyz >/dev/null 2>&1; then break; fi
  sleep 1
done
port=$(docker port "$name" 6443/tcp)
docker exec "$name" cat /etc/rancher/k3s/k3s.yaml | sed "s/127.0.0.1:6443/$port/" > "$KUBECONFIG"
kubectl get --raw=/readyz
docker save "$image" | docker exec -i "$name" ctr images import -
kubectl apply --server-side -f "$CDI_OPERATOR_FILE"
kubectl wait --for=condition=Established crd/cdis.cdi.kubevirt.io --timeout=1m
kubectl create -f "$CDI_CR_FILE"
kubectl wait --for=condition=Available cdi --all --timeout=10m
kubectl get sc local-path -o json | jq '{apiVersion,kind,metadata:{name:"desk-e2e-immediate"},provisioner,parameters,reclaimPolicy,volumeBindingMode:"Immediate"}' | kubectl create -f -
kubectl create namespace desk-qualification
kubectl -n cdi get configmap cdi-uploadproxy-signer-bundle -o json |
  jq '{apiVersion,kind,metadata:{name:"desk-upload-ca",namespace:"desk-qualification"},data}' | kubectl create -f -
cat > "$sandbox_dir/values.yaml" <<'EOF'
allowWrites: true
uploadCA:
  configMap: desk-upload-ca
  key: ca-bundle.crt
env:
  - name: CLUSTERDESK_UPLOAD_PROXY
    value: https://cdi-uploadproxy.cdi.svc
EOF
"$helm" install cluster-desk "$repo/deploy/chart" -n desk-qualification \
  --values "$sandbox_dir/values.yaml" --set-string "image.repository=${image%:*}" \
  --set-string "image.tag=${image##*:}" --set image.pullPolicy=Never --wait --timeout 3m
printf '\nKubeconfig: %s\nRemove this sandbox after testing: docker rm -fv %s\n' "$KUBECONFIG" "$name"
