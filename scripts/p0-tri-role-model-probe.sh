#!/usr/bin/env bash
set -euo pipefail

# P0 H02 tri-role model/provider probe for AO + Pi.
# Local-only, isolated AO runtime. No push/PR/external publishing.

ISO_ROOT="${AO_P0_TRI_ROOT:-$HOME/.ao/p0-tri-role}"
export AO_DATA_DIR="$ISO_ROOT/data"
export AO_RUN_FILE="$ISO_ROOT/running.json"
export AO_PORT="${AO_P0_TRI_PORT:-3047}"
export DO_NOT_TRACK="${DO_NOT_TRACK:-1}"
export AO_TELEMETRY_REMOTE="${AO_TELEMETRY_REMOTE:-off}"

PROJECT_ID="${AO_P0_PROJECT_ID:-ao-web-p0}"
PROJECT_PATH="${AO_P0_PROJECT_PATH:-/Users/fourhu/coderepo/github.com/fourhu/ao-web}"
MODEL_ID="${AO_P0_MODEL_ID:-openai-codex/gpt-5.6-luna}"

mkdir -p "$AO_DATA_DIR" "$ISO_ROOT/logs"

cleanup() {
  ao stop >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "[INFO] isolated tuple"
echo "  AO_DATA_DIR=$AO_DATA_DIR"
echo "  AO_RUN_FILE=$AO_RUN_FILE"
echo "  AO_PORT=$AO_PORT"

ao stop >/dev/null 2>&1 || true
nohup ao daemon >"$ISO_ROOT/logs/daemon.out" 2>&1 &

for i in {1..40}; do
  if ao status | grep -q "ready"; then
    echo "[INFO] isolated daemon ready at try=$i"
    break
  fi
  sleep 0.25
done

ao status

if ! ao project get "$PROJECT_ID" >/dev/null 2>&1; then
  ao project add \
    --id "$PROJECT_ID" \
    --name "ao-web p0 local" \
    --path "$PROJECT_PATH" \
    --worker-agent pi \
    --orchestrator-agent pi
fi

CFG=$(cat <<JSON
{"worker":{"agent":"pi","agentConfig":{"model":"$MODEL_ID","effort":"medium"}},"orchestrator":{"agent":"pi","agentConfig":{"model":"$MODEL_ID","effort":"high"}},"reviewers":[{"harness":"pi","agentConfig":{"model":"$MODEL_ID","effort":"high"}}]}
JSON
)

ao project set-config "$PROJECT_ID" --config-json "$CFG" >/dev/null

ao project get "$PROJECT_ID"

spawn_and_id() {
  local cmd="$1"
  local out
  out=$(eval "$cmd")
  echo "$out" >&2
  echo "$out" | grep -Eo "$PROJECT_ID-[0-9]+" | head -n1
}

ORCH_ID=$(spawn_and_id "ao spawn --project $PROJECT_ID --kind orchestrator --name 'P0 Orchestrator Luna Probe' --harness pi --model $MODEL_ID")
WORKER_ID=$(spawn_and_id "ao spawn --project $PROJECT_ID --kind worker --name 'P0 Worker Luna Probe' --harness pi --model $MODEL_ID")
REVIEWER_ID=$(spawn_and_id "ao spawn --project $PROJECT_ID --kind worker --name 'P0 Reviewer Luna Probe' --harness pi --model $MODEL_ID")

echo "[INFO] sessions: $ORCH_ID $WORKER_ID $REVIEWER_ID"

ao send --session "$ORCH_ID" --message "For P0 model-probe only. No external actions. Reply exactly: ORCH_OK"
ao send --session "$WORKER_ID" --message "For P0 model-probe only. No external actions. Reply exactly: WORKER_OK"
ao send --session "$REVIEWER_ID" --message "For P0 model-probe only. Behave as reviewer role and do not execute tools. Reply exactly: REVIEWER_OK"

sleep 2

for sid in "$ORCH_ID" "$WORKER_ID" "$REVIEWER_ID"; do
  echo "===== history: $sid ====="
  ao session history "$sid" --limit 3 || true
  echo
done

python3 - <<'PY'
import json,glob,os
base=os.path.expanduser('~/.ao/p0-tri-role/data/pi/sessions/*.jsonl')
providers=set(); models=set(); apis=set(); count=0
print('===== structured evidence =====')
for f in sorted(glob.glob(base)):
    print('---',os.path.basename(f))
    with open(f,'r',encoding='utf-8') as fh:
        for ln in fh:
            try: obj=json.loads(ln)
            except: continue
            if obj.get('type')=='model_change':
                print(json.dumps({'type':'model_change','provider':obj.get('provider'),'modelId':obj.get('modelId'),'timestamp':obj.get('timestamp')},ensure_ascii=False))
            elif obj.get('type')=='message':
                m=obj.get('message',{})
                role=m.get('role')
                text=''.join(c.get('text','') for c in m.get('content',[]) if c.get('type')=='text')
                if 'ORCH_OK' in text or 'WORKER_OK' in text or 'REVIEWER_OK' in text:
                    rec={'type':'message','role':role,'text':text[:120],'timestamp':obj.get('timestamp')}
                    if role=='assistant':
                        rec.update({'provider':m.get('provider'),'model':m.get('model'),'api':m.get('api')})
                        providers.add(m.get('provider'))
                        models.add(m.get('model'))
                        apis.add(m.get('api'))
                        count += 1
                    print(json.dumps(rec,ensure_ascii=False))
print('===== aggregate =====')
print('assistant_messages_with_provider_model=',count)
print('providers=',sorted(providers))
print('models=',sorted(models))
print('apis=',sorted(apis))
PY

echo "[PASS] P0 H02 local tri-role probe complete"
