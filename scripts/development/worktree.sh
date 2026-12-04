#!/usr/bin/env bash
# Print the absolute checkout path on stdout. Git diagnostics go to stderr.
set -euo pipefail
if [[ $# != 1 || ! $1 =~ ^[a-z0-9][a-z0-9-]{0,47}$ ]]; then
  echo 'Usage: worktree.sh short-lowercase-ticket' >&2
  exit 2
fi
root=$(git rev-parse --show-toplevel)
dest="$root-$1"
if [[ -e "$dest" || -L "$dest" ]]; then
  echo "Destination already exists: $dest" >&2
  exit 1
fi
base=$(git rev-parse --verify HEAD)
git worktree add -b "codex/$1" "$dest" "$base" >&2
printf '%s\n' "$dest"
