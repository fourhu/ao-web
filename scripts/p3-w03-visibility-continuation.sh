#!/usr/bin/env bash
set -euo pipefail

ISO_ROOT="${AO_W03_ROOT:-$HOME/.ao/p3-w03}"
AO_PORT="${AO_W03_AO_PORT:-3087}"
WEB_PORT="${AO_W03_WEB_PORT:-18130}"
TOKEN="${AO_W03_TOKEN:-w03-local-token}"
PROJECT_ID="ao-web-w03"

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
  ao project add --id "$PROJECT_ID" --name "ao-web w03 local" --path /Users/fourhu/coderepo/github.com/fourhu/ao-web --worker-agent pi --orchestrator-agent pi >/dev/null

ORCH=$(ao spawn --project "$PROJECT_ID" --kind orchestrator --name "W03 Orchestrator" --harness pi --model openai-codex/gpt-5.6-luna)
W1=$(ao spawn --project "$PROJECT_ID" --kind worker --name "W03 Worker" --harness pi --model openai-codex/gpt-5.6-luna --prompt "Reply exactly: W03_WORKER_OK")
W2=$(ao spawn --project "$PROJECT_ID" --kind worker --name "W03 Reviewer Probe" --harness pi --model openai-codex/gpt-5.6-luna --prompt "Reply exactly: W03_REVIEWER_OK")

ORCH_ID=$(echo "$ORCH" | grep -Eo "$PROJECT_ID-[0-9]+" | head -n1)
W1_ID=$(echo "$W1" | grep -Eo "$PROJECT_ID-[0-9]+" | head -n1)
W2_ID=$(echo "$W2" | grep -Eo "$PROJECT_ID-[0-9]+" | head -n1)
echo "orch=$ORCH_ID worker=$W1_ID reviewerProbe=$W2_ID"

SECRET=$(python3 - <<'PY'
import os,base64
print(base64.b64encode(os.urandom(32)).decode())
PY
)
AO_WEB_LISTEN="127.0.0.1:${WEB_PORT}" AO_WEB_AO_URL="http://127.0.0.1:${AO_PORT}" AO_WEB_LOGIN_TOKEN="$TOKEN" AO_WEB_SESSION_SECRET="$SECRET" \
nohup go run ./cmd/ao-web >"$ISO_ROOT/logs/ao-web.out" 2>&1 &
WEB_PID=$!
for i in {1..80}; do
  code=$(curl -sS -o /tmp/w03-health -w '%{http_code}' "http://127.0.0.1:${WEB_PORT}/healthz" || true)
  [[ "$code" == "200" ]] && break
  sleep 0.2
done

curl -sS -c /tmp/w03-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' -d "{\"token\":\"$TOKEN\"}" "http://127.0.0.1:${WEB_PORT}/auth/login" >/dev/null

# visibility check
curl -sS -b /tmp/w03-cookies.txt "http://127.0.0.1:${WEB_PORT}/api/v1/sessions?project=${PROJECT_ID}&active=true" >/tmp/w03-sessions.json
python3 - <<'PY'
import json,sys
with open('/tmp/w03-sessions.json','r',encoding='utf-8') as f:
 d=json.load(f)
ss=d.get('sessions',[])
ids=[s.get('id') for s in ss]
names=[s.get('displayName') for s in ss]
print('visible_ids=',ids)
print('visible_names=',names)
if len(ss) < 3:
 raise SystemExit(1)
PY

# worker sessions should complete their one-turn prompt eventually
for sid in "$W1_ID" "$W2_ID"; do
  for i in {1..80}; do
    if ao session history "$sid" --limit 1 >/tmp/w03-h.txt 2>/dev/null; then
      if grep -Eq "W03_WORKER_OK|W03_REVIEWER_OK" /tmp/w03-h.txt; then
        echo "worker_turn_done sid=$sid try=$i"
        break
      fi
    fi
    sleep 1
  done
done

# orchestrator continuity minimal proof: web send endpoint still accepts message after workers done
ORCH_SEND_HTTP=$(curl -sS -o /tmp/w03-orch-send.json -w '%{http_code}' -b /tmp/w03-cookies.txt -H "Origin: http://127.0.0.1:${WEB_PORT}" -H 'Content-Type: application/json' -d '{"message":"W03 continuity probe"}' "http://127.0.0.1:${WEB_PORT}/api/v1/sessions/${ORCH_ID}/send" || true)
echo "orch_send_http=$ORCH_SEND_HTTP"
cat /tmp/w03-orch-send.json; echo

if [[ "$ORCH_SEND_HTTP" != "200" ]]; then
  echo "W03_FAIL: orchestrator send endpoint not accepting message" >&2
  exit 1
fi

echo "PASS W03 visibility+continuation(minimal)"
