#!/usr/bin/env bash
# Build the local AO binary from the same revision as the embedded renderer.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
pin=$(awk '/^Pinned upstream commit:/ {print $4}' "$root/official-renderer-v0159/UPSTREAM-COMMIT.txt")
[[ $pin =~ ^[0-9a-f]{40}$ ]] || { echo "Invalid renderer pin" >&2; exit 1; }
cache="$root/.cache/ao/$pin"
upstream=${AO_UPSTREAM_DIR:-"$root/../../OrchestratorInc/agent-orchestrator"}
unset GOROOT
export GOFLAGS=-mod=readonly
if [[ ! -x "$cache/bin/ao" ]]; then
  mkdir -p "$cache/bin"
  work=$(mktemp -d "$cache/build.XXXXXXXX")
  trap 'rm -rf "$work"' EXIT
  if ! git -C "$upstream" cat-file -e "$pin^{commit}" 2>/dev/null; then
    upstream="$work/repo"
    git init -q "$upstream"
    git -C "$upstream" fetch --depth=1 https://github.com/OrchestratorInc/agent-orchestrator.git "$pin"
  fi
  git -C "$upstream" archive "$pin" go.work go.work.sum backend | tar -x -C "$work"
  cli=github.com/aoagents/agent-orchestrator/backend/internal/cli
  (cd "$work" && GOWORK="$work/go.work" go build -ldflags "-X $cli.Version=0.16.2-web.${pin:0:10} -X $cli.Commit=$pin" -o "$work/ao" ./backend/cmd/ao)
  mv "$work/ao" "$cache/bin/ao"
  rm -rf "$work"
  trap - EXIT
fi
printf '%s\n' "$cache/bin"
