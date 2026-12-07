#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FRONTEND_DIR="$ROOT/frontend"
UI_DIR="$ROOT/internal/web/ui"

cd "$FRONTEND_DIR"

if [ ! -d node_modules ]; then
  npm install
fi

npm run build

# Keep legacy files for fallback/debug, but refresh web-build outputs.
mkdir -p "$UI_DIR/assets"
rm -rf "$UI_DIR/assets"/*
cp -f "$FRONTEND_DIR/dist/index.html" "$UI_DIR/index.html"
cp -rf "$FRONTEND_DIR/dist/assets/." "$UI_DIR/assets/"

echo "[build-frontend] synced dist -> internal/web/ui"
