#!/usr/bin/env bash
# Match the compatibility checker in .github/workflows/verify.yml.
set -euo pipefail
cd "$(dirname "$0")/../.."
version=1.41.0
case "$(uname -s)/$(uname -m)" in
  Darwin/arm64|Darwin/x86_64)
    platform=darwin_all
    digest=0452671a98a290ab7c5e49b274fdc77b34c5cdb595b4305cfdb64ae011f7f1ee ;;
  Linux/x86_64)
    platform=linux_amd64
    digest=96365453163118e6503eb71742643d9ee67f91aedbaadd1a1ce9c6213e3b71c7 ;;
  Linux/aarch64|Linux/arm64)
    platform=linux_arm64
    digest=8d4b8ddd467440885675db918e229ab8db330111c6428eb864e7eb766a7f4071 ;;
  *) echo 'Install oasdiff 1.41.0 for this platform on PATH.' >&2; exit 1 ;;
esac
mkdir -p bin/tools
tmp=$(mktemp -d bin/tools/.oasdiff.XXXXXX)
trap 'rm -rf "$tmp"' EXIT
url="https://github.com/oasdiff/oasdiff/releases/download/v$version/oasdiff_${version}_$platform.tar.gz"
curl -fsSL --retry 3 "$url" -o "$tmp/archive.tgz"
if command -v sha256sum >/dev/null; then
  echo "$digest  $tmp/archive.tgz" | sha256sum -c -
else
  echo "$digest  $tmp/archive.tgz" | shasum -a 256 -c -
fi
tar -xzf "$tmp/archive.tgz" -C "$tmp" oasdiff
chmod 755 "$tmp/oasdiff"
mv "$tmp/oasdiff" bin/tools/oasdiff
echo "Installed oasdiff $version in bin/tools"
