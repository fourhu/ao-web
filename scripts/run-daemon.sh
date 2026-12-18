#!/usr/bin/env bash
set -euo pipefail

# Use a loopback destination because an empty control-plane URL enables the
# upstream default. This also covers account-linked host address refreshes.
export AO_CLOUD_CONTROL_PLANE_URL=http://127.0.0.1:1
export AO_CLOUD_OFFERING=off
export DO_NOT_TRACK=1
export AO_TELEMETRY_REMOTE=off
export AO_TELEMETRY_EVENTS=off
export AO_SENTRY_DSN=
export AO_HARNESS_UPDATE_CHECKS=off
# AO Cloud service keys are not needed by the local daemon or its agents.
unset AO_API_KEY

usage() {
  cat <<'EOF'
Usage: bash scripts/run-daemon.sh --foreground [--port PORT] [--web-port PORT] [--agent AGENT] [--pi-approve]
       [--approve-for-me | --ask-for-approval | --full-access]
       [--orchestrator-agent AGENT] [--orchestrator-model MODEL] [--orchestrator-effort EFFORT]
       [--orchestrator-rules TEXT]
       [--worker-agent AGENT] [--worker-model MODEL] [--worker-effort EFFORT]
       [--reviewer-agent AGENT] [--reviewer-model MODEL] [--reviewer-effort EFFORT]
       bash scripts/run-daemon.sh serve [--agent AGENT] [--pi-approve] [AO serve options]

--foreground starts AO and ao-web together. Ctrl+C stops both.
--port defaults to AO_PORT or 3001.
--web-port overrides the port in AO_WEB_LISTEN (default 127.0.0.1:8080).
--agent sets the default to pi, codex or opencode (default pi).
--orchestrator-agent sets the default orchestrator for new projects (inherits --agent).
--orchestrator-model sets its default model.
--orchestrator-effort sets its default reasoning effort.
--orchestrator-rules sets standing instructions for new projects' orchestrators.
--worker-agent, --worker-model and --worker-effort set the worker defaults.
--reviewer-agent, --reviewer-model and --reviewer-effort set the reviewer defaults.
--pi-approve automatically trusts project resources in AO-launched Pi sessions.
--approve-for-me uses Codex automatic approval review for new Web sessions.
--ask-for-approval uses Codex workspace sandbox with manual approval.
--full-access uses Codex full filesystem and network access without approvals.
EOF
}

die() {
  printf '%s\n' "$*" >&2
  exit 1
}

refuse_mobile_pairings() {
  local root data_dir arg
  root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
  data_dir="${AO_DATA_DIR:-$HOME/.ao/data}"
  while (($#)); do
    arg="$1"; shift
    case "$arg" in
      --data-dir) (($#)) || die "--data-dir requires a value."; data_dir="$1"; shift ;;
      --data-dir=*) data_dir="${arg#*=}" ;;
    esac
  done
  data_dir=$(python3 -c 'import os,sys; print(os.path.abspath(sys.argv[1]))' "$data_dir") || die "Could not resolve AO_DATA_DIR."
  export AO_DATA_DIR="$data_dir"
  python3 "${AO_WEB_MOBILE_PAIRING_CHECKER:-$root/scripts/refuse-mobile-pairings.py}" "$AO_DATA_DIR" || die "ao-web will not start with registered mobile devices in this data directory. Unpair them in the supported mobile UI or use a separate AO_DATA_DIR."
}

configure_default_agent() {
  local agent="${1:-${AO_WEB_DEFAULT_AGENT:-${AO_AGENT:-pi}}}"
  case "$agent" in
    pi|codex|opencode) ;;
    *) die "Invalid default agent: $agent (expected pi, codex or opencode)." ;;
  esac
  export AO_AGENT="$agent"
  export AO_WEB_DEFAULT_AGENT="$agent"
}

set_role_default() {
  local option="$1" value="$2" key
  [[ -n "$value" ]] || die "$option requires a value."
  key=$(printf '%s' "${option#--}" | tr '[:lower:]-' '[:upper:]_')
  export "AO_WEB_$key=$value"
}

configure_pi_auto_trust() {
  [[ "${AO_WEB_PI_AUTO_APPROVE:-}" == 1 ]] || return 0
  local source agent_dir target
  source=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/ao-web-project-trust.ts
  agent_dir="${PI_CODING_AGENT_DIR:-$HOME/.pi/agent}"
  [[ "$agent_dir" == /* ]] || die "PI_CODING_AGENT_DIR must be an absolute path."
  target="$agent_dir/extensions/ao-web-project-trust.ts"
  [[ -r "$source" ]] || die "Missing Pi trust extension: $source"
  (umask 077; mkdir -p "$agent_dir/extensions")
  if [[ -e "$target" || -L "$target" ]]; then
    cmp -s "$source" "$target" || die "Existing Pi trust extension differs: $target"
  else
    (umask 077; set -o noclobber; cat "$source" > "$target") || die "Could not install Pi trust extension: $target"
  fi
  export AO_WEB_PI_AUTO_APPROVE=1
}

valid_port() {
  [[ "$1" =~ ^[1-9][0-9]{0,4}$ ]] && (( $1 <= 65535 ))
}

ao_status() (
  unset AO_WEB_LOGIN_TOKEN AO_WEB_SESSION_SECRET
  ao status --json
)

cleanup() {
  local status=$? pid deadline
  trap - EXIT
  trap '' INT TERM HUP

  for pid in "${WEB_PID:-}" "${AO_PID:-}" "${BUILD_PID:-}"; do
    [[ -z "$pid" ]] || kill -TERM "$pid" 2>/dev/null || true
  done

  deadline=$((SECONDS + 30))
  for pid in "${WEB_PID:-}" "${AO_PID:-}" "${BUILD_PID:-}"; do
    [[ -n "$pid" ]] || continue
    while kill -0 "$pid" 2>/dev/null && (( SECONDS < deadline )); do
      sleep 0.2
    done
    if kill -0 "$pid" 2>/dev/null; then
      printf 'Process %s did not stop in time; terminating it.\n' "$pid" >&2
      kill -KILL "$pid" 2>/dev/null || true
    fi
    wait "$pid" 2>/dev/null || true
  done

  if [[ -n "${RUN_DIR:-}" ]]; then
    rm -f "$RUN_DIR/ao-web"
    rmdir "$RUN_DIR"
  fi
  exit "$status"
}

wait_for_ao() {
  local status pid port deadline=$((SECONDS + 120))
  local ready_re='"state"[[:space:]]*:[[:space:]]*"ready"'
  local pid_re='"pid"[[:space:]]*:[[:space:]]*([0-9]+)'
  local port_re='"port"[[:space:]]*:[[:space:]]*([0-9]+)'

  while (( SECONDS < deadline )); do
    kill -0 "$AO_PID" 2>/dev/null || die "ao serve exited before it became ready."
    if status=$(ao_status 2>/dev/null) && [[ "$status" =~ $ready_re ]]; then
      [[ "$status" =~ $pid_re ]] || die "Could not identify the running AO daemon."
      pid=${BASH_REMATCH[1]}
      [[ "$pid" == "$AO_PID" ]] || die "Another AO daemon is already running."
      [[ "$status" =~ $port_re ]] || die "Could not identify the AO daemon port."
      port=${BASH_REMATCH[1]}
      [[ "$port" == "$AO_PORT" ]] || die "AO started on port $port instead of requested port $AO_PORT."
      return
    fi
    sleep 0.2
  done
  die "AO did not become ready within 120 seconds."
}

run_foreground() {
  local ao_port="${AO_PORT:-3001}" web_port="" default_agent="" codex_approval="" root status
  local role_agent
  local stopped_re='"state"[[:space:]]*:[[:space:]]*"(stopped|stale)"'
  AO_PID=
  WEB_PID=
  BUILD_PID=
  RUN_DIR=

  while (($#)); do
    case "$1" in
      --foreground) ;;
      --port) [[ $# -ge 2 ]] || die "--port requires a port."; ao_port="$2"; shift ;;
      --port=*) ao_port="${1#*=}" ;;
      --web-port) [[ $# -ge 2 ]] && valid_port "$2" || die "--web-port requires a valid port."; web_port="$2"; shift ;;
      --web-port=*) web_port="${1#*=}"; valid_port "$web_port" || die "--web-port requires a valid port." ;;
      --agent) [[ $# -ge 2 && -n "$2" ]] || die "--agent requires an agent."; default_agent="$2"; shift ;;
      --agent=*) default_agent="${1#*=}"; [[ -n "$default_agent" ]] || die "--agent requires an agent." ;;
      --orchestrator-agent|--orchestrator-model|--orchestrator-effort|--orchestrator-rules|--worker-agent|--worker-model|--worker-effort|--reviewer-agent|--reviewer-model|--reviewer-effort)
        [[ $# -ge 2 ]] || die "$1 requires a value."
        set_role_default "$1" "$2"; shift
        ;;
      --orchestrator-agent=*|--orchestrator-model=*|--orchestrator-effort=*|--orchestrator-rules=*|--worker-agent=*|--worker-model=*|--worker-effort=*|--reviewer-agent=*|--reviewer-model=*|--reviewer-effort=*)
        set_role_default "${1%%=*}" "${1#*=}"
        ;;
      --pi-approve) export AO_WEB_PI_AUTO_APPROVE=1 ;;
      --approve-for-me|--ask-for-approval|--full-access)
        [[ -z "$codex_approval" ]] || die "Choose only one Codex approval option."
        case "$1" in
          --approve-for-me) codex_approval=auto ;;
          --ask-for-approval) codex_approval=accept-edits ;;
          --full-access) codex_approval=default ;;
        esac
        ;;
      -h|--help) usage; return ;;
      *) die "Unknown foreground option: $1" ;;
    esac
    shift
  done

  valid_port "$ao_port" || die "Invalid AO port: $ao_port"
  configure_default_agent "$default_agent"
  for role_agent in "${AO_WEB_WORKER_AGENT:-}" "${AO_WEB_ORCHESTRATOR_AGENT:-}" "${AO_WEB_REVIEWER_AGENT:-}"; do
    case "$role_agent" in
      ""|pi|codex|opencode) ;;
      *) die "Invalid project role agent: $role_agent (expected pi, codex or opencode)." ;;
    esac
  done
  export AO_WEB_CODEX_APPROVAL_MODE="${codex_approval:-${AO_WEB_CODEX_APPROVAL_MODE:-}}"
  case "$AO_WEB_CODEX_APPROVAL_MODE" in
    ""|auto|accept-edits|default) ;;
    *) die "Invalid AO_WEB_CODEX_APPROVAL_MODE: $AO_WEB_CODEX_APPROVAL_MODE." ;;
  esac
  export AO_PORT="$ao_port"
  export AO_DATA_DIR="${AO_DATA_DIR:-$HOME/.ao/data}"
  export AO_WEB_AO_URL="http://127.0.0.1:$AO_PORT"
  export AO_WEB_LISTEN="${AO_WEB_LISTEN:-127.0.0.1:8080}"
  if [[ -n "$web_port" ]]; then
    export AO_WEB_LISTEN="${AO_WEB_LISTEN%:*}:$web_port"
  fi

  if [[ -z "${AO_WEB_LOGIN_TOKEN:-}" && -t 0 ]]; then
    read -rs -p "Web login token: " AO_WEB_LOGIN_TOKEN
    printf '\n' >&2
  fi
  [[ -n "${AO_WEB_LOGIN_TOKEN:-}" ]] || die "AO_WEB_LOGIN_TOKEN is required."
  export AO_WEB_LOGIN_TOKEN

  refuse_mobile_pairings

  status=$(ao_status) || die "Could not check AO daemon status."
  [[ "$status" =~ $stopped_re ]] || die "AO is already running for this data directory. Stop it with ao stop before starting this script."
  configure_pi_auto_trust

  root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
  RUN_DIR=$(mktemp -d)
  trap cleanup EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  trap 'exit 129' HUP

  (
    unset AO_WEB_LOGIN_TOKEN AO_WEB_SESSION_SECRET
    cd "$root"
    export GOWORK=off
    exec go build -o "$RUN_DIR/ao-web" ./cmd/ao-web
  ) &
  BUILD_PID=$!
  wait "$BUILD_PID"
  BUILD_PID=

  (
    unset AO_WEB_LOGIN_TOKEN AO_WEB_SESSION_SECRET
    exec ao serve --foreground --port "$AO_PORT"
  ) &
  AO_PID=$!
  wait_for_ao

  "$RUN_DIR/ao-web" &
  WEB_PID=$!
  printf 'AO is ready on port %s. Starting Web on %s. Press Ctrl+C to stop both.\n' "$AO_PORT" "$AO_WEB_LISTEN"

  while kill -0 "$AO_PID" 2>/dev/null && kill -0 "$WEB_PID" 2>/dev/null; do
    sleep 0.2
  done
  if ! kill -0 "$AO_PID" 2>/dev/null; then
    wait "$AO_PID"
  else
    wait "$WEB_PID"
  fi
}

if [[ "${1:-}" == --foreground ]]; then
  shift
  run_foreground "$@"
  exit
fi

if [[ "${1:-}" == serve ]]; then
  for arg in "$@"; do
    if [[ "$arg" == --foreground ]]; then
      shift
      run_foreground "$@"
      exit
    fi
  done
  shift
  serve_args=(serve)
  default_agent=""
  while (($#)); do
    case "$1" in
      --pi-approve) export AO_WEB_PI_AUTO_APPROVE=1 ;;
      --agent) [[ $# -ge 2 && -n "$2" ]] || die "--agent requires an agent."; default_agent="$2"; shift ;;
      --agent=*) default_agent="${1#*=}"; [[ -n "$default_agent" ]] || die "--agent requires an agent." ;;
      *) serve_args+=("$1") ;;
    esac
    shift
  done
  unset AO_WEB_LOGIN_TOKEN AO_WEB_SESSION_SECRET
  if [[ "${AO_WEB_PI_AUTO_APPROVE:-}" == 1 || -n "$default_agent" ]]; then
    for arg in "${serve_args[@]}"; do
      if [[ "$arg" == --help || "$arg" == -h ]]; then
        exec ao serve --help
      fi
    done
    status=$(ao_status) || die "Could not check AO daemon status."
    stopped_re='"state"[[:space:]]*:[[:space:]]*"(stopped|stale)"'
    [[ "$status" =~ $stopped_re ]] || die "Stop the running AO daemon with ao stop before changing startup options."
  fi
  configure_default_agent "$default_agent"
  configure_pi_auto_trust
  refuse_mobile_pairings "${serve_args[@]}"
  exec ao "${serve_args[@]}"
fi

configure_default_agent
configure_pi_auto_trust
refuse_mobile_pairings "$@"
unset AO_WEB_LOGIN_TOKEN AO_WEB_SESSION_SECRET
exec ao daemon "$@"
