#!/bin/sh
set -eu
cd "$(dirname "$0")"
app=${1:?"Supply an absolute path for the new .app bundle"}
case "$app" in /*.app) ;; *) echo "Expected an absolute .app path" >&2; exit 1;; esac
if [ -n "${2:-}" ]; then
  case "$2" in /*) ;; *) echo "Expected an absolute kubeconfig path" >&2; exit 1;; esac
  test -f "$2" || { echo "Kubeconfig file does not exist" >&2; exit 1; }
fi
test ! -e "$app" || { echo "Destination already exists" >&2; exit 1; }
osacompile -o "$app" open.applescript
cp launcher.py "$app/Contents/Resources/"
if [ -n "${2:-}" ]; then
  printf '%s' "$2" >"$app/Contents/Resources/kubeconfig-path"
fi
plist="$app/Contents/Info.plist"
plutil -replace CFBundleIdentifier -string org.clusterdesk.viewer "$plist"
plutil -insert CFBundleURLTypes -json '[{"CFBundleURLName":"Cluster Desk viewer","CFBundleURLSchemes":["clusterdesk"]}]' "$plist"
plutil -lint "$plist"
codesign --force --sign - "$app"
codesign --verify "$app"
