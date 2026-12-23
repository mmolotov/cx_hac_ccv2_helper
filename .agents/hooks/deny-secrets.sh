#!/usr/bin/env bash
# Before a shell command or a file read: refuse the hac config (vault, live portal cookies). Exit 2 blocks the call.
# For agents without deny rules of their own; Claude Code has the same patterns in .claude/settings.json.
set -uo pipefail
input=$(jq -c '.tool_input') || exit 2 # never let a call through unchecked
if grep -qE '\.config/hac|credentials\.enc|sessions/.*\.json' <<<"$input"; then
  echo "the hac config holds secrets and live sessions: never read, print or copy it (AGENTS.md, Safety)" >&2
  exit 2
fi
