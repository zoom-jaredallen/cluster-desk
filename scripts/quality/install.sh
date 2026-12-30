#!/bin/sh
# Install analysis-only binaries outside the application's module and lockfiles.
set -eu
mkdir -p "${1:?pass a dedicated directory under bin/}"
export GOBIN="$(cd "$1" && pwd)"
go install golang.org/x/tools/cmd/deadcode@v0.42.0
go install github.com/fzipp/gocyclo/cmd/gocyclo@v0.6.0
go install github.com/uudashr/gocognit/cmd/gocognit@v1.2.0
npm install --prefix "$GOBIN" --no-save --ignore-scripts --no-package-lock \
  jscpd@4.0.8 @jscpd/tokenizer@4.0.4 typescript@5.9.3
