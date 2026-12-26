#!/usr/bin/env bash
# Use the pinned AO and Pi adapter without changing the system installation.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
unset GOROOT
export GOFLAGS=-mod=readonly
bin=$(bash "$root/scripts/build-synced-daemon.sh")
adapter="$root/scripts/pi-acp"
if [[ ! -x "$adapter/node_modules/.bin/pi-acp" ]] || ! cmp -s "$adapter/package-lock.json" "$adapter/node_modules/.installed-lock"; then
  npm ci --prefix "$adapter" --ignore-scripts --no-audit --no-fund
  cp "$adapter/package-lock.json" "$adapter/node_modules/.installed-lock"
fi
# Only override pi-acp. Its npm dependencies include a different pi CLI.
ln -sfn "$adapter/node_modules/.bin/pi-acp" "$bin/pi-acp"
export PATH="$bin:$PATH"
exec bash "$root/scripts/run-daemon.sh" "$@"
