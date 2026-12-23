#!/usr/bin/env bash
# Before the agent stops: if something the tests cover changed, format the code and run make check. Exit 2 sends the
# agent back on failure.
set -uo pipefail
input=$(cat)
# avoid infinite loops when the agent is already continuing because of this hook
[[ $(jq -r '.stop_hook_active' <<<"$input") == "true" ]] && exit 0
cd "$(dirname "$0")/../.."
git status --porcelain -- '*.go' go.mod go.sum README.adoc .agents | grep -q . || exit 0
if ! out=$(make -s fmt check 2>&1); then
  echo "make check failed:" >&2
  echo "$out" | grep -v '^ok\|no test files' | tail -40 >&2
  exit 2
fi
