#!/usr/bin/env bash
# Exercise production sign-in against isolated Dex and K3s. All kubectl calls
# run inside this test's control plane, independent of the operator kubeconfig.
set -euo pipefail
cd "$(dirname "$0")/../.."
: "${DESK_IMAGE:=cluster-desk:local}"
dex_image=ghcr.io/dexidp/dex@sha256:65b72ca0f4b0bf6d4ada84ec21da8851782563404ac7b8f926923d27ceced9ab
k3s_image=rancher/k3s@sha256:fb940fd33b04fe6894e5c09ca1d976e25a5eb378e2ee49144401d660dd1d306f
work=$(mktemp -d "$HOME/.desk-oidc.XXXXXXXX")
work=$(cd "$work" && pwd -P)
name="desk-oidc-${work##*.}"
umask 077
cleanup() {
  if (( $? != 0 )); then
    for suffix in dex api app; do
      docker inspect -f '{{.Name}} {{.State.Status}} {{.State.Error}}' "$name-$suffix" 2>/dev/null || true
    done
    docker logs "$name-api" 2>&1 | grep -Ei 'fatal|panic|failed to' | grep -Evi 'token|secret|password|credential' | tail -5 | cut -c1-240 || true
  fi
  docker rm -fv "$name-app" "$name-api" "$name-dex" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
docker image inspect "$DESK_IMAGE" >/dev/null
read -r issuer_port app_port < <(python3 - <<'PY'
import socket
with socket.socket() as a, socket.socket() as b:
    for s in (a, b):
        s.bind(("127.0.0.1", 0))
    print(a.getsockname()[1], b.getsockname()[1])
PY
)
issuer="https://localhost:$issuer_port/dex"
app="https://127.0.0.1:$app_port"
password=$(openssl rand -hex 20)
secret=$(openssl rand -hex 24)
hash=$(printf '%s\n' "$password" | htpasswd -niB -C 12 reader | cut -d: -f2)
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
  -addext 'subjectAltName=DNS:localhost,IP:127.0.0.1' \
  -keyout "$work/key.pem" -out "$work/cert.pem" 2>"$work/keygen.log"
spki=$(openssl x509 -in "$work/cert.pem" -pubkey -noout | openssl pkey -pubin -outform der | openssl dgst -sha256 -binary | openssl base64 -A)
cat > "$work/dex.yaml" <<EOF
issuer: $issuer
storage:
  type: memory
web:
  https: 0.0.0.0:$issuer_port
  tlsCert: /fixture/cert.pem
  tlsKey: /fixture/key.pem
oauth2:
  skipApprovalScreen: true
  grantTypes: [authorization_code]
enablePasswordDB: true
staticClients:
  - id: cluster-desk
    name: Cluster Desk
    secret: "$secret"
    redirectURIs: ["$app/auth/callback"]
staticPasswords:
  - email: reader@example.org
    hash: '$hash'
    username: reader
    userID: 87654321-4321-4321-8321-123456789abc
EOF
# Files need to be readable by the unprivileged container users. Their private
# parent directory remains mode 0700 on the host.
chmod 0444 "$work"/{cert.pem,key.pem,dex.yaml}
docker run -d --name "$name-dex" -p "127.0.0.1:$issuer_port:$issuer_port" -p "127.0.0.1:$app_port:$app_port" \
  -v "$work/cert.pem:/fixture/cert.pem:ro" -v "$work/key.pem:/fixture/key.pem:ro" \
  -v "$work/dex.yaml:/fixture/dex.yaml:ro" "$dex_image" dex serve /fixture/dex.yaml >/dev/null
curl -fsS --retry 20 --retry-delay 1 --retry-all-errors --max-time 5 --cacert "$work/cert.pem" "$issuer/.well-known/openid-configuration" >/dev/null
sed -e "s|https://login.example.org/dex|$issuer|" \
  -e 's|/etc/rancher/k3s/issuer-ca.pem|/fixture/cert.pem|' \
  examples/oidc/k3s.yaml > "$work/k3s.yaml"
apiserver_args=()
while read -r arg; do
  apiserver_args+=(--kube-apiserver-arg "$arg")
done < <(sed -n 's/^  - //p' "$work/k3s.yaml")
docker run -d --name "$name-api" --network "container:$name-dex" \
  -v "$work/cert.pem:/fixture/cert.pem:ro" \
  "$k3s_image" server "${apiserver_args[@]}" --disable-agent \
  --disable traefik,servicelb,metrics-server,local-storage,coredns --disable-cloud-controller >/dev/null
k() { docker exec "$name-api" kubectl --request-timeout=15s "$@"; }
for ((i=0; i<90; i++)); do
  if [[ $(docker inspect -f '{{.State.Running}}' "$name-api") != true ]]; then
    echo "The disposable K3s control plane stopped" >&2
    exit 1
  fi
  if k get --raw=/readyz >/dev/null 2>&1; then break; fi
  sleep 1
done
k get --raw=/readyz
k create namespace team-a
k create namespace team-b
docker exec -i "$name-api" kubectl apply -f - <examples/oidc/reader.yaml
k -n team-a create deployment visible-workload --image=registry.k8s.io/pause:3.10 --replicas=0
docker exec "$name-api" cat /var/lib/rancher/k3s/server/tls/server-ca.crt >"$work/api.crt"
chmod 0444 "$work/api.crt"
cat > "$work/app.env" <<EOF
CLUSTERDESK_PUBLIC_URL=$app
CLUSTERDESK_OIDC_ISSUER=$issuer
CLUSTERDESK_OIDC_CLIENT_ID=cluster-desk
CLUSTERDESK_OIDC_CLIENT_SECRET=$secret
CLUSTERDESK_TLS_CERT=/fixture/cert.pem
CLUSTERDESK_TLS_KEY=/fixture/key.pem
SSL_CERT_FILE=/fixture/cert.pem
KUBERNETES_SERVICE_HOST=127.0.0.1
KUBERNETES_SERVICE_PORT_HTTPS=6443
EOF
docker run -d --name "$name-app" --network "container:$name-dex" --read-only --cap-drop ALL \
  --env-file "$work/app.env" -v "$work/cert.pem:/fixture/cert.pem:ro" -v "$work/key.pem:/fixture/key.pem:ro" \
  -v "$work/api.crt:/var/run/secrets/kubernetes.io/serviceaccount/ca.crt:ro" \
  "$DESK_IMAGE" -mode=cluster "-listen=:$app_port" >/dev/null
curl -fsS --retry 20 --retry-delay 1 --retry-all-errors --max-time 5 --cacert "$work/cert.pem" "$app/healthz" >/dev/null
OIDC_TEST_PASSWORD="$password" node web/tests/oidc.mjs "$app" "$spki"
