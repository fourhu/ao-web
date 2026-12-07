#!/usr/bin/env bash
set -euo pipefail

# Prepare strict isolated runtime for W02 chat validation.
# No credential copy from existing environment.

ISO_ROOT="${AO_W02_CHAT_ROOT:-$HOME/.ao/p3-w02-chat}"
PREF="$ISO_ROOT/npm-global"
PI_DIR="$ISO_ROOT/pi-agent-dir"
AO_DATA="$ISO_ROOT/data"
AO_RUN="$ISO_ROOT/running.json"
AO_PORT="${AO_W02_CHAT_AO_PORT:-3093}"

mkdir -p "$PREF" "$PI_DIR" "$AO_DATA" "$ISO_ROOT/logs"

cat <<EOF
[isolated-env]
ISO_ROOT=$ISO_ROOT
PATH(add)=$PREF/bin
PI_CODING_AGENT_DIR=$PI_DIR
AO_DATA_DIR=$AO_DATA
AO_RUN_FILE=$AO_RUN
AO_PORT=$AO_PORT
EOF

# Safety checks (no secret output)
if [[ -f "$PI_DIR/auth.json" ]]; then
  bytes=$(wc -c < "$PI_DIR/auth.json" | tr -d ' ')
  echo "auth.json_bytes=$bytes"
else
  echo "auth.json_missing=true"
fi

if [[ -x "$PREF/bin/pi-acp" ]]; then
  echo "pi_acp_installed=true"
else
  echo "pi_acp_installed=false"
fi

if [[ -f "$PI_DIR/models-store.json" ]]; then
  echo "models_store_present=true"
else
  echo "models_store_present=false"
fi

echo "ready=true"
