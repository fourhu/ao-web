#!/usr/bin/env bash
set -euo pipefail

# Non-sensitive post-login checks for isolated account readiness.

ISO_ROOT="${AO_W02_CHAT_ROOT:-$HOME/.ao/p3-w02-chat}"
PREF="$ISO_ROOT/npm-global"
PI_DIR="$ISO_ROOT/pi-agent-dir"
export PATH="$PREF/bin:$PATH"
export PI_CODING_AGENT_DIR="$PI_DIR"

echo "[info] PI_CODING_AGENT_DIR=$PI_CODING_AGENT_DIR"

if [[ ! -f "$PI_DIR/auth.json" ]]; then
  echo "auth_present=false"
  exit 1
fi

bytes=$(wc -c < "$PI_DIR/auth.json" | tr -d ' ')
echo "auth_json_bytes=$bytes"

# No credential dump; only shape checks.
python3 - <<'PY'
import json, os, sys
p=os.path.expanduser('~/.ao/p3-w02-chat/pi-agent-dir/auth.json')
obj=json.load(open(p,'r',encoding='utf-8'))
print('auth_json_type=', type(obj).__name__)
print('auth_json_empty=', (obj=={}))
PY

# Best-effort model visibility probe (non-fatal informational)
python3 - <<'PY'
import os, json
p=os.path.expanduser('~/.ao/p3-w02-chat/pi-agent-dir/models-store.json')
if not os.path.exists(p):
    print('models_store_present=false')
    raise SystemExit(0)
obj=json.load(open(p,'r',encoding='utf-8'))
raw=json.dumps(obj, ensure_ascii=False)
print('models_store_present=true')
print('has_gpt_5_6_luna=', 'gpt-5.6-luna' in raw)
PY

echo "ready_check_done=true"
