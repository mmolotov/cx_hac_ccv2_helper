#!/usr/bin/env bash
# After an edit: gofmt the changed Go files and vet. Exit 2 shows the errors to the agent.
# The files come from git, because every agent names the edited file differently in the hook input.
set -euo pipefail
grep -F .go >/dev/null || exit 0 # not a Go edit
cd "$(dirname "$0")/../.."
IFS=$'\n'
files=$(git diff --name-only --diff-filter=d -- '*.go'; git ls-files -o --exclude-standard -- '*.go')
[[ -n "$files" ]] || exit 0
{ gofmt -w $files && go vet ./...; } >&2 || exit 2
