#!/usr/bin/env bash
set -euo pipefail

# Interactive login for isolated test account.
# IMPORTANT: run manually in terminal; do not paste credentials in chat.

ISO_ROOT="${AO_W02_CHAT_ROOT:-$HOME/.ao/p3-w02-chat}"
PREF="$ISO_ROOT/npm-global"
PI_DIR="$ISO_ROOT/pi-agent-dir"

export PATH="$PREF/bin:$PATH"
export PI_CODING_AGENT_DIR="$PI_DIR"

echo "[info] Using isolated PI_CODING_AGENT_DIR=$PI_CODING_AGENT_DIR"
echo "[info] Starting interactive login. Follow prompts in terminal/browser."

# Keep command generic to follow whichever login flow Pi supports.
pi login
