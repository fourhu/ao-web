#!/usr/bin/env bash
set -euo pipefail

# Isolated AO headless smoke check.
# This script only validates local daemon readiness and loopback bind.
# It does not create sessions, does not touch external repos, and does not publish anything.

AO_POC_ROOT="${AO_POC_ROOT:-$HOME/.ao/headless-poc}"
AO_POC_PORT="${AO_POC_PORT:-3037}"

# Safety default: force isolated runtime tuple unless caller explicitly opts in.
# Set AO_POC_USE_INHERITED_ENV=1 only if you intentionally want current AO_* envs.
if [[ "${AO_POC_USE_INHERITED_ENV:-0}" == "1" ]]; then
  export AO_DATA_DIR="${AO_DATA_DIR:-$AO_POC_ROOT/data}"
  export AO_RUN_FILE="${AO_RUN_FILE:-$AO_POC_ROOT/running.json}"
  export AO_PORT="${AO_PORT:-$AO_POC_PORT}"
else
  export AO_DATA_DIR="$AO_POC_ROOT/data"
  export AO_RUN_FILE="$AO_POC_ROOT/running.json"
  export AO_PORT="$AO_POC_PORT"
fi

export DO_NOT_TRACK="${DO_NOT_TRACK:-1}"
export AO_TELEMETRY_REMOTE="${AO_TELEMETRY_REMOTE:-off}"

LOG_DIR="$AO_POC_ROOT/logs"
mkdir -p "$AO_DATA_DIR" "$LOG_DIR"

cleanup() {
  ao stop >/dev/null 2>&1 || true
}
trap cleanup EXIT

# Stop any stale daemon in this isolated AO_RUN_FILE/AO_DATA_DIR tuple
ao stop >/dev/null 2>&1 || true

nohup ao daemon >"$LOG_DIR/daemon.out" 2>&1 &
DAEMON_PID=$!

echo "[INFO] started pid=$DAEMON_PID"
echo "[INFO] AO_DATA_DIR=$AO_DATA_DIR"
echo "[INFO] AO_RUN_FILE=$AO_RUN_FILE"
echo "[INFO] AO_PORT=$AO_PORT"

ready=0
for i in {1..40}; do
  if ao status | grep -q "ready"; then
    ready=1
    echo "[INFO] daemon ready after try=$i"
    break
  fi
  sleep 0.25
done

if [[ "$ready" -ne 1 ]]; then
  echo "[ERROR] daemon not ready"
  ao status || true
  exit 1
fi

echo "\n[STEP] status"
ao status

echo "\n[STEP] loopback-only listen check"
LISTEN_OUT=$(lsof -nP -iTCP:"$AO_PORT" -sTCP:LISTEN || true)
echo "$LISTEN_OUT"
if [[ -z "$LISTEN_OUT" ]]; then
  echo "[ERROR] no LISTEN socket on port $AO_PORT"
  exit 1
fi

# Fail if listening on non-loopback host
if echo "$LISTEN_OUT" | grep -E "TCP\s+\*:${AO_PORT}\s+\(LISTEN\)" >/dev/null; then
  echo "[ERROR] wildcard bind detected on *:$AO_PORT"
  exit 1
fi

if ! echo "$LISTEN_OUT" | grep -E "127\.0\.0\.1:${AO_PORT}|\[::1\]:${AO_PORT}" >/dev/null; then
  echo "[ERROR] loopback bind not detected"
  exit 1
fi

echo "\n[STEP] readiness probes"
curl -fsS "http://127.0.0.1:${AO_PORT}/healthz" | sed -n '1,1p'
curl -fsS "http://127.0.0.1:${AO_PORT}/readyz" | sed -n '1,1p'

echo "\n[PASS] P0-H01 headless daemon smoke passed in isolated environment"
