#!/usr/bin/env bash
# The host tool creates fixtures. Target binaries are never run under emulation.
set -euo pipefail
cd "$(dirname "$0")/.."
arch=$(go env GOHOSTARCH)
host=$(go env GOHOSTOS)
case "$arch" in arm64|amd64) ;; *) exit 2;; esac
test -s cmd/deskapp/preview/dist/developer.html
commit=$(git rev-parse HEAD)
out=${1:-"$PWD/artifacts"}
mkdir -p "$out"
out=$(cd "$out" && pwd)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export CGO_ENABLED=0
build() { GOOS="$1" GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$work/deskapp" ./cmd/deskapp; }
build "$host"
bash sdk/check-contract.sh "$work/deskapp"
mkdir "$work/starters" "$work/go-sdk" "$work/typescript"
for t in flux-sources cert-manager custom; do
  dir="$work/starters/$t"
  "$work/deskapp" new -template "$t" -name "lab-$t" "$dir"
  "$work/deskapp" test "$dir" >/dev/null
  "$work/deskapp" permissions "$dir" | cmp - "$dir/permissions.yaml"
  "$work/deskapp" compatibility "$dir" >/dev/null
done
"$work/deskapp" benchmark -iterations 5 "$work/starters/custom" >/dev/null
cp docs/developer-kit.md "$work/README.md"
cp web/dist/third-party-notices.txt "$work/"
cp sdk/typescript/{index.ts,marketplace.ts,contract.ts,example.ts,README.md,viewer.test.mjs,tsconfig.json} "$work/typescript/"
awk '/^module |^go / {print} $1=="sigs.k8s.io/json" {print "require " $1 " " $2}' go.mod >"$work/go-sdk/go.mod"
grep '^sigs.k8s.io/json ' go.sum >"$work/go-sdk/go.sum"
cp -R examples/marketplace "$work/starters/marketplace"
cp docs/registry.md "$work/REGISTRY.md"
# Include only the SDK's local source dependency graph. No checkout needed.
go list -deps -f '{{if and .Module .Module.Main}}{{range .GoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}{{range .EmbedFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}{{end}}' ./sdk/viewer ./sdk/marketplace |
while IFS= read -r file; do
  [[ -n "$file" ]] || continue
  [[ "$file" == "$PWD/"* ]]
  dest="$work/go-sdk/${file#"$PWD/"}"
  mkdir -p "$(dirname "$dest")"
  cp "$file" "$dest"
done
cp sdk/viewer/{README.md,viewer_test.go} "$work/go-sdk/sdk/viewer/"
(cd "$work/go-sdk" && go test ./sdk/...)
node --experimental-strip-types --test "$work/typescript/viewer.test.mjs"
pack() {
  printf '%s\n' "$commit" >"$work/COMMIT"
  tar -czf "$out/deskapp-$1-$arch.tar.gz" -C "$work" deskapp COMMIT README.md REGISTRY.md starters go-sdk typescript third-party-notices.txt
}
pack "$host"
if [[ "$host" == linux ]]; then
  build darwin
  pack darwin
fi
