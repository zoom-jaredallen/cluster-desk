#!/bin/sh
# Rebuild from the pinned offline inputs before qualifying Marketplace delivery.
set -eu
inputs=${1:?Supply the directory containing chart.tgz, dns.json and webhook.json}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
python3 scripts/marketplace/external_dns.py "$inputs" > "$tmp/package.json"
cmp "$tmp/package.json" internal/catalog/externaldns/package.json
go test -count=1 ./internal/catalog/externaldns
go test -count=1 ./internal/app ./internal/gitvm -run 'DNS'
echo "Verified ExternalDNS Marketplace package"
