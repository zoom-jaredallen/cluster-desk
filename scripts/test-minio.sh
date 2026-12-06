#!/usr/bin/env bash
# Disposable loopback integration test. Supply MINIO_BIN or install minio on PATH.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
dir=$(mktemp -d)
pid=
cleanup() {
  if [[ -n "$pid" ]]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  rm -rf "$dir"
}
trap cleanup EXIT
mkdir "$dir"/{data,certs,keys}
openssl req -new -newkey rsa:2048 -nodes -x509 -days 1 -subj /CN=localhost \
  -addext subjectAltName=IP:127.0.0.1 -keyout "$dir/certs/private.key" -out "$dir/certs/public.crt" 2>"$dir/openssl.log"
cp "$dir/certs/public.crt" "$dir/keys/ca.crt"
openssl rand -hex 12 >"$dir/keys/accessKeyId"
openssl rand -hex 24 >"$dir/keys/secretAccessKey"
port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
export DESK_TEST_MINIO="https://127.0.0.1:$port" DESK_TEST_MINIO_KEYS="$dir/keys"
MINIO_ROOT_USER="$(cat "$dir/keys/accessKeyId")" MINIO_ROOT_PASSWORD="$(cat "$dir/keys/secretAccessKey")" \
  MINIO_BROWSER=off MINIO_UPDATE=off "${MINIO_BIN:-minio}" server --address "127.0.0.1:$port" \
  --certs-dir "$dir/certs" "$dir/data" >"$dir/server.log" 2>&1 &
pid=$!
for i in {1..60}; do
  kill -0 "$pid" || { echo "MinIO did not start. Check MINIO_BIN." >&2; exit 1; }
  if curl -fs --cacert "$dir/keys/ca.crt" "$DESK_TEST_MINIO/minio/health/ready" >/dev/null; then
    go test -count=1 -v ./internal/app -run '^TestMinIORecovery$'
    exit
  fi
  sleep 1
done
echo "MinIO did not become ready over TLS" >&2
exit 1
