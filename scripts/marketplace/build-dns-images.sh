#!/bin/bash
# Build reviewed source archives in a new directory. No registry writes.
set -euo pipefail
umask 077
export CGO_ENABLED=0 GOOS=linux GOTOOLCHAIN=local GOWORK=off GOFLAGS=
export GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org
unset GOPRIVATE GONOPROXY GONOSUMDB
test "$(go env GOVERSION)" = go1.27.5
script=$(cd "$(dirname "$0")" && pwd)
mkdir "${1:?New build directory required}"
cd "$1"
fetch() {
  curl -fsSL --retry 2 --proto '=https' --proto-redir '=https' "$2" -o "$1"
  echo "$3  $1" | shasum -a 256 -c -
}
dns_sha=a10c5665a5bc30e7163eb17e853e317964500e99
hook_sha=58b2afb01175c4bc9605f31cc32ddc31f52171fc
fetch dns.tgz "https://codeload.github.com/kubernetes-sigs/external-dns/tar.gz/$dns_sha" 0003b787d110420b2ae4f3aa0bc510a1c9580e2f69df790d9d60beb0f7d36879
fetch webhook.tgz "https://codeload.github.com/home-operations/external-dns-unifi-webhook/tar.gz/$hook_sha" 40a75ca521b13f3e5680bf06d54fbb7a6f0e33af5b607e383ebfe104077b4eca
fetch certifi.whl https://files.pythonhosted.org/packages/6d/39/5eec3296860b94ac20bb8ed807725b88f6adfab3f343df592afd975f5f86/certifi-2026.11.20-py3-none-any.whl 7422df25243767b9877031a2248cb14d09ddac9beee846f4cef3d5c9191d488f
for name in webhook dns; do
  mkdir "$name"
  tar -xzf "$name.tgz" --strip-components=1 -C "$name"
  (cd "$name" && go get golang.org/x/net@v0.64.0)
done
(cd dns && go get go.opentelemetry.io/otel@v1.47.0 go.opentelemetry.io/otel/trace@v1.47.0)
shasum -a 256 -c - <<'SUMS'
b5b1a3fcea9e750ce6eb9ca8dd0717697cb4998e46ecb5ddd7326f915774d526  dns/go.mod
c3a3f11913a7f995f7a05db9e3de2bd01f740073e075ae6139d3409328fcf61a  dns/go.sum
d2617dd7341393b159074e120effc66167042c2e9694ef1093658579086d91c3  webhook/go.mod
dbc20f928869bd5b0233d627ef23089f9d415f3106de1ec45ac699ab08555eab  webhook/go.sum
SUMS
for arch in arm64 amd64; do
  export GOARCH="$arch"
  (cd webhook && go build -mod=readonly -buildvcs=false -trimpath \
    -ldflags="-s -w -buildid= -X main.Version=0.10.14-cd.1 -X main.Gitsha=$hook_sha" \
    -o "../webhook-$arch" ./cmd/external-dns-unifi-webhook)
  (cd dns && go build -mod=readonly -buildvcs=false -trimpath \
    -ldflags="-s -w -buildid= -X sigs.k8s.io/external-dns/pkg/apis/externaldns.Version=v0.23.0-cd.2" \
    -o "../dns-$arch" .)
done
for name in webhook dns; do (cd "$name" && go mod verify); done
python3 "$script/dns_oci.py" .
