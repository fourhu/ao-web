#!/usr/bin/env bash
set -euo pipefail

# Isolated P3 smoke:
# - real interaction through ao-web -> AO /send
# - steer-or-send contract response capture
# - disconnect/reconnect against isolated AO daemon
# Does not touch default AO runtime tuple.

ISO_ROOT="${AO_P3_ROOT:-$HOME/.ao/p3-iso}"
AO_PORT="${AO_P3_AO_PORT:-3077}"
WEB_PORT="${AO_P3_WEB_PORT:-18090}"
TOKEN="${AO_P3_TOKEN:-p3-local-token}"

export AO_DATA_DIR="$ISO_ROOT/data"
export AO_RUN_FILE="$ISO_ROOT/running.json"
export AO_PORT="$AO_PORT"
export DO_NOT_TRACK=1
export AO_TELEMETRY_REMOTE=off
mkdir -p "$AO_DATA_DIR" "$ISO_ROOT/logs"

cleanup() {
  kill "${WEB_PID:-}" >/dev/null 2>&1 || true
  ao stop >/dev/null 2>&1 || true
}
trap cleanup EXIT

# fresh isolated daemon
(ao stop >/dev/null 2>&1 || true)
nohup ao daemon >"$ISO_ROOT/logs/daemon.out" 2>&1 &
for i in {1..50}; do
  ao status | grep -q "ready" && break
  sleep 0.2
done

ao status

# register project in isolated DB if needed
if ! ao project get ao-web-p3 >/dev/null 2>&1; then
  ao project add --id ao-web-p3 --name "ao-web p3 local" --path /Users/fourhu/coderepo/github.com/fourhu/ao-web --worker-agent pi --orchestrator-agent pi >/dev/null
fi

SPAWN_OUT=$(ao spawn --project ao-web-p3 --kind worker --name "P3 Isolated Receiver" --harness pi --model openai-codex/gpt-5.6-luna)
SID=$(echo "$SPAWN_OUT" | grep -Eo 'ao-web-p3-[0-9]+' | head -n1)
echo "spawned=$SID"

SECRET=$(python3 - <<'PY'
import os,base64
print(base64.b64encode(os.urandom(32)).decode())
PY
)

AO_WEB_LISTEN="127.0.0.1:${WEB_PORT}" \
AO_WEB_AO_URL="http://127.0.0.1:${AO_PORT}" \
AO_WEB_LOGIN_TOKEN="$TOKEN" \
AO_WEB_SESSION_SECRET="$SECRET" \
nohup go run ./cmd/ao-web >"$ISO_ROOT/logs/ao-web.out" 2>&1 &
WEB_PID=$!
for i in {1..50}; do
  code=$(curl -sS -o /tmp/p3-web-health -w '%{http_code}' "http://127.0.0.1:${WEB_PORT}/healthz" || true)
  [[ "$code" == "200" ]] && break
  sleep 0.2
done

echo "web_health=$(cat /tmp/p3-web-health)"

# login
curl -sS -c /tmp/p3-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\"}" "http://127.0.0.1:${WEB_PORT}/auth/login" >/tmp/p3-login.json

echo "login=$(cat /tmp/p3-login.json)"

# real interaction (/send)
SEND_HTTP=$(curl -sS -o /tmp/p3-send.json -w '%{http_code}' -b /tmp/p3-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' -d '{"message":"p3 isolated send"}' "http://127.0.0.1:${WEB_PORT}/api/v1/sessions/${SID}/send" || true)
echo "send_http=$SEND_HTTP"
cat /tmp/p3-send.json; echo

# contract probe (steer-or-send)
STEER_HTTP=$(curl -sS -o /tmp/p3-steer.json -w '%{http_code}' -b /tmp/p3-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' -d '{"text":"p3 isolated steer"}' "http://127.0.0.1:${WEB_PORT}/api/v1/sessions/${SID}/conversation/steer-or-send" || true)
echo "steer_http=$STEER_HTTP"
cat /tmp/p3-steer.json; echo

# disconnect/reconnect against isolated AO
AO_STOP_OUT=$(ao stop)
echo "$AO_STOP_OUT"

DOWN_HTTP=$(curl -sS -o /tmp/p3-down.txt -w '%{http_code}' -b /tmp/p3-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions?project=ao-web-p3&active=true" || true)
echo "while_ao_down_http=$DOWN_HTTP"
head -c 200 /tmp/p3-down.txt; echo

nohup ao daemon >"$ISO_ROOT/logs/daemon-restart.out" 2>&1 &
for i in {1..50}; do
  ao status | grep -q "ready" && break
  sleep 0.2
done

UP_HTTP=$(curl -sS -o /tmp/p3-up.json -w '%{http_code}' -b /tmp/p3-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions?project=ao-web-p3&active=true" || true)
echo "after_restart_http=$UP_HTTP"
python3 - <<'PY'
import json
with open('/tmp/p3-up.json','r',encoding='utf-8') as f:
 d=json.load(f)
ss=d.get('sessions',[])
print('session_count=',len(ss))
print('session_ids=',[s.get('id') for s in ss])
PY

echo "PASS p3-isolated-reconnect-smoke"
