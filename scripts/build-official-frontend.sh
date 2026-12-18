#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
RENDERER_DIR="$ROOT_DIR/official-renderer-v0159"
FRONTEND_DIR="$RENDERER_DIR/frontend"
UI_DIR="$ROOT_DIR/internal/web/ui"

cd "$FRONTEND_DIR"
if [[ ! -x "$FRONTEND_DIR/node_modules/.bin/vite" ]]; then
	npm ci --ignore-scripts
fi
VITE_NO_ELECTRON=1 VITE_AO_WEB=1 VITE_AO_WEB_VISIBLE_AGENTS="${VITE_AO_WEB_VISIBLE_AGENTS:-pi,codex,opencode}" VITE_AO_API_BASE_URL= npx vite build --config vite.renderer.config.ts

rm -rf "$UI_DIR"/*
cp -R "$FRONTEND_DIR/dist/." "$UI_DIR/"
printf 'synced official AO renderer (%s) to %s\n' "$(cat "$RENDERER_DIR/UPSTREAM-COMMIT.txt" | grep '^Pinned upstream commit:' | cut -d' ' -f4)" "$UI_DIR"
