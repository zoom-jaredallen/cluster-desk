#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/dist/ssh-runtime.js
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o web/dist/ssh-generator.wasm ./cmd/sshkeygen
for file in web/dist/ssh-runtime.js web/dist/ssh-generator.wasm; do
  gzip -9 -c "$file" > "$file.gz"
done
