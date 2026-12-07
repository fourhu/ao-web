#!/usr/bin/env bash
set -euo pipefail

ISO_ROOT="${AO_W01_ROOT:-$HOME/.ao/p3-w01}"
AO_PORT="${AO_W01_AO_PORT:-3083}"
WEB_PORT="${AO_W01_WEB_PORT:-18110}"
TOKEN="${AO_W01_TOKEN:-w01-local-token}"
PROJECT_ID="ao-web-w01"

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

(ao stop >/dev/null 2>&1 || true)
nohup ao daemon >"$ISO_ROOT/logs/daemon.out" 2>&1 &
for i in {1..60}; do ao status | grep -q "ready" && break; sleep 0.2; done

ao project get "$PROJECT_ID" >/dev/null 2>&1 || \
  ao project add --id "$PROJECT_ID" --name "ao-web w01 local" --path /Users/fourhu/coderepo/github.com/fourhu/ao-web --worker-agent pi --orchestrator-agent pi >/dev/null

SOUT=$(ao spawn --project "$PROJECT_ID" --kind worker --name "W01 CLI Session" --harness pi --model openai-codex/gpt-5.6-luna --prompt "Reply exactly: W01_OK")
SID=$(echo "$SOUT" | grep -Eo "$PROJECT_ID-[0-9]+" | head -n1)
echo "session=$SID"

# wait for one completed turn in CLI history
READY=0
for i in {1..120}; do
  if ao session history "$SID" --limit 1 >/tmp/w01-cli-history.txt 2>/tmp/w01-cli-history.err; then
    if grep -q "W01_OK" /tmp/w01-cli-history.txt; then
      READY=1
      echo "cli_turn_ready_try=$i"
      break
    fi
  fi
  sleep 1
done
if [[ "$READY" -ne 1 ]]; then
  echo "W01_FAIL: CLI session turn not ready" >&2
  cat /tmp/w01-cli-history.err || true
  exit 1
fi

SECRET=$(python3 - <<'PY'
import os,base64
print(base64.b64encode(os.urandom(32)).decode())
PY
)
AO_WEB_LISTEN="127.0.0.1:${WEB_PORT}" AO_WEB_AO_URL="http://127.0.0.1:${AO_PORT}" AO_WEB_LOGIN_TOKEN="$TOKEN" AO_WEB_SESSION_SECRET="$SECRET" \
nohup go run ./cmd/ao-web >"$ISO_ROOT/logs/ao-web.out" 2>&1 &
WEB_PID=$!
for i in {1..80}; do
  code=$(curl -sS -o /tmp/w01-health -w '%{http_code}' "http://127.0.0.1:${WEB_PORT}/healthz" || true)
  [[ "$code" == "200" ]] && break
  sleep 0.2
done

curl -sS -c /tmp/w01-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\"}" "http://127.0.0.1:${WEB_PORT}/auth/login" >/dev/null

curl -sS -b /tmp/w01-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions?project=${PROJECT_ID}&active=true" >/tmp/w01-web-sessions.json
python3 - <<'PY'
import json
with open('/tmp/w01-web-sessions.json','r',encoding='utf-8') as f:
 d=json.load(f)
ss=d.get('sessions',[])
print('web_session_count=',len(ss))
print('web_session_ids=',[s.get('id') for s in ss])
PY

curl -sS -b /tmp/w01-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions/${SID}/history?limit=5" >/tmp/w01-web-history.json
python3 - <<'PY'
import json,sys
with open('/tmp/w01-web-history.json','r',encoding='utf-8') as f:
 d=json.load(f)
turns=d.get('turns',[])
print('web_turn_count=',len(turns))
ok=False
for t in turns:
 user=t.get('userRequest') or ''
 agent=t.get('assistantResponse') or t.get('agentResponse') or ''
 if 'W01_OK' in user or 'W01_OK' in agent:
  ok=True
print('history_contains_prompt_or_response=',ok)
if not ok:
 raise SystemExit(1)
PY

echo "PASS W01 web sees CLI data"
