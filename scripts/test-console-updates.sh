#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp -d)
trap 'rm -r "$out"' EXIT
export KUBECONFIG=/dev/null
helm lint deploy/updater --strict
helm template worker deploy/updater >"$out/off"
if grep -q '^kind:' "$out/off"; then exit 1; fi
key="$(printf '%043d' 0)="
image="registry.example/worker@sha256:$(printf '%064d' 1)"
helm template worker deploy/updater -n lab --set enabled=true,namespaceUID=demo,release=desk \
  --set-string "image=$image,publicKey=$key,url=https://example.org/preview.json" >"$out/on"
grep -q 'name: desk-updates-status' "$out/on"
grep -q 'name: desk-updates-request' "$out/on"
if grep -Eq 'cluster-admin|verbs:.*(delete|bind|escalate)|^kind: (Job|Service)$' "$out/on"; then exit 1; fi
if helm template desk deploy/chart --set consoleUpdates.enrolled=true > /dev/null 2>&1; then exit 1; fi
if helm template desk deploy/chart --set consoleUpdates.draftPR=true > /dev/null 2>&1; then exit 1; fi
if helm template desk deploy/chart --set consoleUpdates.url=http://lab > /dev/null 2>&1; then exit 1; fi
if helm template desk deploy/updater --set enabled=true,release=desk > /dev/null 2>&1; then exit 1; fi
