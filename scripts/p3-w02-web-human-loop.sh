#!/usr/bin/env bash
set -euo pipefail

ISO_ROOT="${AO_W02_ROOT:-$HOME/.ao/p3-w02}"
AO_PORT="${AO_W02_AO_PORT:-3081}"
WEB_PORT="${AO_W02_WEB_PORT:-18100}"
TOKEN="${AO_W02_TOKEN:-w02-local-token}"
PROJECT_ID="ao-web-w02"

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
for i in {1..60}; do
  ao status | grep -q "ready" && break
  sleep 0.2
done

ao project get "$PROJECT_ID" >/dev/null 2>&1 || \
  ao project add --id "$PROJECT_ID" --name "ao-web w02 local" --path /Users/fourhu/coderepo/github.com/fourhu/ao-web --worker-agent pi --orchestrator-agent pi >/dev/null

ORCH=$(ao spawn --project "$PROJECT_ID" --kind orchestrator --name "W02 Orchestrator" --harness pi --model openai-codex/gpt-5.6-luna)
SID=$(echo "$ORCH" | grep -Eo "$PROJECT_ID-[0-9]+" | head -n1)
echo "orchestrator_session=$SID"

SECRET=$(python3 - <<'PY'
import os,base64
print(base64.b64encode(os.urandom(32)).decode())
PY
)
AO_WEB_LISTEN="127.0.0.1:${WEB_PORT}" AO_WEB_AO_URL="http://127.0.0.1:${AO_PORT}" AO_WEB_LOGIN_TOKEN="$TOKEN" AO_WEB_SESSION_SECRET="$SECRET" \
nohup go run ./cmd/ao-web >"$ISO_ROOT/logs/ao-web.out" 2>&1 &
WEB_PID=$!
for i in {1..80}; do
  code=$(curl -sS -o /tmp/w02-web-health -w '%{http_code}' "http://127.0.0.1:${WEB_PORT}/healthz" || true)
  [[ "$code" == "200" ]] && break
  sleep 0.2
done

curl -sS -c /tmp/w02-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\"}" "http://127.0.0.1:${WEB_PORT}/auth/login" >/dev/null

# Step 1: ask orchestrator to ask one clarification question.
curl -sS -b /tmp/w02-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' \
  -d '{"message":"Please ask me exactly one clarification question about repo/branch/scope, then wait for my answer."}' \
  "http://127.0.0.1:${WEB_PORT}/api/v1/sessions/${SID}/send" >/tmp/w02-send1.json

echo "send1=$(cat /tmp/w02-send1.json)"

# Wait for first assistant response in history
QFOUND=0
for i in {1..50}; do
  curl -sS -b /tmp/w02-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions/${SID}/history?limit=5" >/tmp/w02-history1.json
  if python3 - <<'PY'
import json,sys
with open('/tmp/w02-history1.json','r',encoding='utf-8') as f:
 d=json.load(f)
turns=d.get('turns',[])
ok=False
if turns:
 a=(turns[0].get('assistantResponse') or '')
 if '?' in a or '？' in a:
  ok=True
print('1' if ok else '0')
sys.exit(0 if ok else 1)
PY
  then
    QFOUND=1
    echo "question_observed_try=$i"
    break
  fi
  sleep 1
done

if [[ "$QFOUND" -ne 1 ]]; then
  echo "W02_FAIL: no clarification question observed in history" >&2
  cat /tmp/w02-history1.json || true
  exit 1
fi

# Step 2: user replies via ao-web send.
curl -sS -b /tmp/w02-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' \
  -d '{"message":"Repo: /Users/fourhu/coderepo/github.com/fourhu/ao-web ; Branch: main ; Scope: only local P3 validation."}' \
  "http://127.0.0.1:${WEB_PORT}/api/v1/sessions/${SID}/send" >/tmp/w02-send2.json

echo "send2=$(cat /tmp/w02-send2.json)"

# Wait for second assistant response to prove continuation.
CFND=0
for i in {1..60}; do
  curl -sS -b /tmp/w02-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions/${SID}/history?limit=10" >/tmp/w02-history2.json
  if python3 - <<'PY'
import json,sys
with open('/tmp/w02-history2.json','r',encoding='utf-8') as f:
 d=json.load(f)
turns=d.get('turns',[])
# continuation evidence: at least 2 turns and latest assistant non-empty
ok=False
if len(turns)>=2:
 a=(turns[0].get('assistantResponse') or '')
 ok=bool(a.strip())
print('1' if ok else '0')
sys.exit(0 if ok else 1)
PY
  then
    CFND=1
    echo "continuation_observed_try=$i"
    break
  fi
  sleep 1
done

if [[ "$CFND" -ne 1 ]]; then
  echo "W02_FAIL: continuation not observed" >&2
  cat /tmp/w02-history2.json || true
  exit 1
fi

python3 - <<'PY'
import json
with open('/tmp/w02-history2.json','r',encoding='utf-8') as f:
 d=json.load(f)
turns=d.get('turns',[])
print('turn_count=',len(turns))
if turns:
 print('latest_user=',(turns[0].get('userRequest') or '')[:120].replace('\n',' '))
 print('latest_assistant=',(turns[0].get('assistantResponse') or '')[:120].replace('\n',' '))
PY

echo "PASS W02 web human loop"
