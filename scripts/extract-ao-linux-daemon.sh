#!/usr/bin/env bash
# Extract the official AO v0.15.9 linux/amd64 daemon + ACP runtime from the
# GitHub .deb. Does not copy Electron, chrome-sandbox, or desktop bits.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck disable=SC1091
source "$ROOT/deploy/openshell/versions.lock"

OUT="${1:-/out/ao}"
WORKDIR="${TMPDIR:-/tmp}/ao-deb-$$"
mkdir -p "$WORKDIR" "$OUT"
trap 'rm -rf "$WORKDIR"' EXIT

deb="$WORKDIR/ao.deb"
echo "download $AO_LINUX_DEB_URL" >&2
curl -fsSL "$AO_LINUX_DEB_URL" -o "$deb"
got="$(sha256sum "$deb" | awk '{print $1}')"
if [[ "$got" != "$AO_LINUX_DEB_SHA256" ]]; then
  echo "AO deb sha256 mismatch: got $got want $AO_LINUX_DEB_SHA256" >&2
  exit 1
fi

dpkg-deb -x "$deb" "$WORKDIR/root"
daemon="$(find "$WORKDIR/root" -type f -path '*/resources/daemon/ao' | head -n 1)"
if [[ -z "$daemon" ]]; then
  echo "resources/daemon/ao not found in official deb; refusing to guess" >&2
  find "$WORKDIR/root" -type f -name 'ao' | head >&2 || true
  exit 1
fi
res_dir="$(cd "$(dirname "$daemon")/.." && pwd)"
mkdir -p "$OUT/daemon"
cp -a "$res_dir/daemon/." "$OUT/daemon/"
mkdir -p "$OUT/acp-runtime"
if [[ -d "$res_dir/acp-runtime" ]]; then
  cp -a "$res_dir/acp-runtime/." "$OUT/acp-runtime/"
fi
# Official linux-x64.deb ships resources/tmux (3.5a). TUI sessions need it on PATH.
if [[ ! -e "$res_dir/tmux/bin/tmux" && ! -f "$res_dir/tmux" ]]; then
  echo "resources/tmux not found in official deb" >&2
  exit 1
fi
cp -a "$res_dir/tmux" "$OUT/tmux"
chmod 0755 "$OUT/daemon/ao" "$OUT/daemon/ao-chat-host" "$OUT/daemon/ao-mcp" 2>/dev/null || true
# Fail if Electron leaked into the extract tree.
if find "$OUT" -iname '*electron*' -o -iname 'chrome-sandbox' | grep -q .; then
  echo "refusing extract that still contains Electron" >&2
  exit 1
fi
echo "extracted AO daemon from official deb into $OUT" >&2
