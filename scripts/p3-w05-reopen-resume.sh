#!/usr/bin/env bash
set -euo pipefail

ISO_ROOT="${AO_W05_ROOT:-$HOME/.ao/p3-w05}"
AO_PORT="${AO_W05_AO_PORT:-3085}"
WEB_PORT="${AO_W05_WEB_PORT:-18120}"
TOKEN="${AO_W05_TOKEN:-w05-local-token}"
PROJECT_ID="ao-web-w05"
SECRET_FILE="$ISO_ROOT/session-secret.b64"

export AO_DATA_DIR="$ISO_ROOT/data"
export AO_RUN_FILE="$ISO_ROOT/running.json"
export AO_PORT="$AO_PORT"
export DO_NOT_TRACK=1
export AO_TELEMETRY_REMOTE=off
mkdir -p "$AO_DATA_DIR" "$ISO_ROOT/logs"

cleanup() {
  kill "${WEB1_PID:-}" >/dev/null 2>&1 || true
  kill "${WEB2_PID:-}" >/dev/null 2>&1 || true
  ao stop >/dev/null 2>&1 || true
}
trap cleanup EXIT

(ao stop >/dev/null 2>&1 || true)
nohup ao daemon >"$ISO_ROOT/logs/daemon.out" 2>&1 &
for i in {1..60}; do ao status | grep -q "ready" && break; sleep 0.2; done

ao project get "$PROJECT_ID" >/dev/null 2>&1 || \
  ao project add --id "$PROJECT_ID" --name "ao-web w05 local" --path /Users/fourhu/coderepo/github.com/fourhu/ao-web --worker-agent pi --orchestrator-agent pi >/dev/null

SOUT=$(ao spawn --project "$PROJECT_ID" --kind worker --name "W05 Session" --harness pi --model openai-codex/gpt-5.6-luna)
SID=$(echo "$SOUT" | grep -Eo "$PROJECT_ID-[0-9]+" | head -n1)
echo "session=$SID"

if [[ ! -f "$SECRET_FILE" ]]; then
  python3 - <<'PY' >"$SECRET_FILE"
import os,base64
print(base64.b64encode(os.urandom(32)).decode())
PY
fi
SECRET=$(cat "$SECRET_FILE")

# start ao-web instance #1
AO_WEB_LISTEN="127.0.0.1:${WEB_PORT}" AO_WEB_AO_URL="http://127.0.0.1:${AO_PORT}" AO_WEB_LOGIN_TOKEN="$TOKEN" AO_WEB_SESSION_SECRET="$SECRET" \
nohup go run ./cmd/ao-web >"$ISO_ROOT/logs/ao-web-1.out" 2>&1 &
WEB1_PID=$!
for i in {1..80}; do
  code=$(curl -sS -o /tmp/w05-health1 -w '%{http_code}' "http://127.0.0.1:${WEB_PORT}/healthz" || true)
  [[ "$code" == "200" ]] && break
  sleep 0.2
done

curl -sS -c /tmp/w05-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\"}" "http://127.0.0.1:${WEB_PORT}/auth/login" >/dev/null
curl -sS -b /tmp/w05-cookies.txt "http://127.0.0.1:${WEB_PORT}/auth/me" >/tmp/w05-me1.json
curl -sS -b /tmp/w05-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions?project=${PROJECT_ID}&active=true" >/tmp/w05-sessions1.json

# simulate browser reconnect by restarting ao-web process while reusing cookie+secret
kill "$WEB1_PID" >/dev/null 2>&1 || true
sleep 1

AO_WEB_LISTEN="127.0.0.1:${WEB_PORT}" AO_WEB_AO_URL="http://127.0.0.1:${AO_PORT}" AO_WEB_LOGIN_TOKEN="$TOKEN" AO_WEB_SESSION_SECRET="$SECRET" \
nohup go run ./cmd/ao-web >"$ISO_ROOT/logs/ao-web-2.out" 2>&1 &
WEB2_PID=$!
for i in {1..80}; do
  code=$(curl -sS -o /tmp/w05-health2 -w '%{http_code}' "http://127.0.0.1:${WEB_PORT}/healthz" || true)
  [[ "$code" == "200" ]] && break
  sleep 0.2
done

curl -sS -b /tmp/w05-cookies.txt "http://127.0.0.1:${WEB_PORT}/auth/me" >/tmp/w05-me2.json
curl -sS -b /tmp/w05-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions?project=${PROJECT_ID}&active=true" >/tmp/w05-sessions2.json

python3 - <<'PY'
import json
with open('/tmp/w05-me1.json','r',encoding='utf-8') as f: me1=json.load(f)
with open('/tmp/w05-me2.json','r',encoding='utf-8') as f: me2=json.load(f)
with open('/tmp/w05-sessions1.json','r',encoding='utf-8') as f: s1=json.load(f)
with open('/tmp/w05-sessions2.json','r',encoding='utf-8') as f: s2=json.load(f)
ids1=[s.get('id') for s in s1.get('sessions',[])]
ids2=[s.get('id') for s in s2.get('sessions',[])]
print('auth_before=',me1.get('authenticated'))
print('auth_after_restart=',me2.get('authenticated'))
print('ids_before=',ids1)
print('ids_after=',ids2)
if not me1.get('authenticated') or not me2.get('authenticated'):
 raise SystemExit(1)
if ids1 != ids2:
 raise SystemExit(1)
PY

echo "PASS W05 reopen/resume"
