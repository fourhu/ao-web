#!/usr/bin/env bash
# PID1 helper for the OpenShell image: start AO on loopback :3001, then ao-web :8080.
# Does not log secrets. Does not accept a raw ADO PAT.
set -euo pipefail

PLACEHOLDER_RE='^openshell:resolve:env:[A-Za-z0-9_]+$'
BASIC_USER="${ADO_BASIC_USER:-ado}"
AO_LISTEN="${AO_LISTEN:-127.0.0.1}"
AO_PORT="${AO_PORT:-3001}"
AO_WEB_LISTEN="${AO_WEB_LISTEN:-0.0.0.0:8080}"
AO_DATA_DIR="${AO_DATA_DIR:-/var/lib/ao}"
AO_WEB_AO_URL="${AO_WEB_AO_URL:-http://127.0.0.1:${AO_PORT}}"
PI_MCP_PATH="${PI_MCP_PATH:-$HOME/.pi/agent/mcp.json}"
OPENCODE_CONFIG_PATH="${OPENCODE_CONFIG_PATH:-$HOME/.config/opencode/opencode.json}"
TEMPLATE_DIR="${TEMPLATE_DIR:-/usr/lib/ao-web/templates}"

log() { printf '%s\n' "$*" >&2; }

refuse_raw_pat_env() {
  local name="$1"
  local value=""
  value="${!name-}"
  if [[ -z "$value" ]]; then
    return 0
  fi
  if [[ "$value" =~ $PLACEHOLDER_RE ]]; then
    return 0
  fi
  # MCP PAT mode stores base64(user:secret). Allow only user:placeholder.
  local decoded=""
  decoded="$(node -e 'try{process.stdout.write(Buffer.from(process.argv[1],"base64").toString("utf8"))}catch(e){process.exit(2)}' "$value" 2>/dev/null || true)"
  if [[ "$decoded" == "${BASIC_USER}:"* ]]; then
    local rest="${decoded#${BASIC_USER}:}"
    if [[ "$rest" =~ $PLACEHOLDER_RE ]]; then
      return 0
    fi
  fi
  log "refusing $name: value is not an OpenShell placeholder (openshell:resolve:env:...). Raw PAT, docker -e PAT, and secret-file substitutes are not allowed."
  return 1
}

refuse_secret_files() {
  local f
  for f in /run/secrets/ado_pat /run/secrets/ADO_PAT /run/secrets/PERSONAL_ACCESS_TOKEN "$HOME/.pi/agent/auth.json"; do
    if [[ -e "$f" ]]; then
      log "refusing to start: $f exists. Container must not hold a raw ADO PAT or host Pi credentials."
      return 1
    fi
  done
}

encode_basic_placeholder() {
  local placeholder="$1"
  if [[ ! "$placeholder" =~ $PLACEHOLDER_RE ]]; then
    log "ADO placeholder is missing or not openshell:resolve:env:<KEY>; Azure DevOps MCP will stay disabled (no azcli/oauth fallback)."
    return 1
  fi
  if [[ -z "$BASIC_USER" ]]; then
    log "ADO_BASIC_USER must be a non-empty Basic username."
    return 1
  fi
  node -e 'process.stdout.write(Buffer.from(process.argv[1]+":"+process.argv[2]).toString("base64"))' "$BASIC_USER" "$placeholder"
}

write_mcp_disabled() {
  local reason="$1"
  log "$reason"
  mkdir -p "$(dirname "$PI_MCP_PATH")" "$(dirname "$OPENCODE_CONFIG_PATH")"
  cat >"$PI_MCP_PATH" <<'EOF'
{
  "$schema": "https://pi.dev/schemas/mcp.schema.json",
  "mcpServers": {
    "ado": {
      "command": "mcp-server-azuredevops",
      "args": ["missing-organization", "--authentication", "pat"],
      "enabled": false,
      "description": "Azure DevOps MCP disabled until ADO_ORGANIZATION and OpenShell placeholder are present."
    }
  }
}
EOF
  cat >"$OPENCODE_CONFIG_PATH" <<'EOF'
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "ado": {
        "type": "local",
        "command": ["mcp-server-azuredevops", "missing-organization", "--authentication", "pat"],
        "disabled": true
      }
    }
  }
}
EOF
}

write_mcp_enabled() {
  local org="$1"
  mkdir -p "$(dirname "$PI_MCP_PATH")" "$(dirname "$OPENCODE_CONFIG_PATH")"
  node -e '
    const fs = require("fs");
    const org = process.argv[1];
    const pi = {
      $schema: "https://pi.dev/schemas/mcp.schema.json",
      mcpServers: {
        ado: {
          type: "stdio",
          command: "mcp-server-azuredevops",
          args: [org, "--authentication", "pat"],
          description: "Azure DevOps local stdio MCP. PERSONAL_ACCESS_TOKEN is OpenShell Basic placeholder encoding, not a raw PAT."
        }
      }
    };
    const oc = {
      $schema: "https://opencode.ai/config.json",
      mcp: {
        servers: {
          ado: {
            type: "local",
            command: ["mcp-server-azuredevops", org, "--authentication", "pat"]
          }
        }
      }
    };
    fs.writeFileSync(process.argv[2], JSON.stringify(pi, null, 2));
    fs.writeFileSync(process.argv[3], JSON.stringify(oc, null, 2));
  ' "$org" "$PI_MCP_PATH" "$OPENCODE_CONFIG_PATH"
}

prepare_ado() {
  refuse_secret_files
  refuse_raw_pat_env PERSONAL_ACCESS_TOKEN
  refuse_raw_pat_env ADO_PAT
  refuse_raw_pat_env AZURE_DEVOPS_EXT_PAT
  refuse_raw_pat_env SYSTEM_ACCESSTOKEN

  local org="${ADO_ORGANIZATION:-${ADO_ORG:-}}"
  local placeholder="${ADO_PAT:-}"
  if [[ -z "$org" || -z "$placeholder" ]]; then
    write_mcp_disabled "ADO organization or OpenShell placeholder env ADO_PAT is unset; Azure DevOps MCP disabled. No other auth fallback."
    unset PERSONAL_ACCESS_TOKEN || true
    return 0
  fi
  local token
  if ! token="$(encode_basic_placeholder "$placeholder")"; then
    write_mcp_disabled "OpenShell ADO placeholder is not usable; Azure DevOps MCP disabled."
    unset PERSONAL_ACCESS_TOKEN || true
    return 0
  fi
  export PERSONAL_ACCESS_TOKEN="$token"
  write_mcp_enabled "$org"
}

wait_http() {
  local url="$1"
  local tries="${2:-60}"
  local i
  for i in $(seq 1 "$tries"); do
    if node -e 'fetch(process.argv[1]).then(r=>process.exit(r.ok?0:1)).catch(()=>process.exit(1))' "$url"; then
      return 0
    fi
    sleep 1
  done
  return 1
}

shutdown() {
  local pid
  for pid in "${WEB_PID:-}" "${AO_PID:-}"; do
    if [[ -n "${pid}" ]] && kill -0 "$pid" 2>/dev/null; then
      kill -TERM "$pid" 2>/dev/null || true
    fi
  done
  wait || true
}

main() {
  umask 077
  export AO_PORT AO_DATA_DIR AO_WEB_LISTEN AO_WEB_AO_URL
  mkdir -p "$AO_DATA_DIR" "$(dirname "$PI_MCP_PATH")" "$(dirname "$OPENCODE_CONFIG_PATH")"

  python3 /usr/local/bin/ao-web-refuse-mobile-pairings "$AO_DATA_DIR" || {
    log "registered or unreadable mobile pairing state found; use a separate AO_DATA_DIR or unpair devices through the supported mobile UI"
    exit 1
  }

  if [[ -z "${AO_WEB_LOGIN_TOKEN:-}" ]]; then
    log "AO_WEB_LOGIN_TOKEN is required. Not generating or printing a token."
    exit 1
  fi

  prepare_ado

  trap shutdown TERM INT
  log "starting AO daemon on ${AO_LISTEN}:${AO_PORT}"
  ao-web-daemon &
  AO_PID=$!
  if ! wait_http "http://127.0.0.1:${AO_PORT}/healthz" 60; then
    if wait_http "http://127.0.0.1:${AO_PORT}/readyz" 5; then
      :
    else
      log "AO daemon did not become ready on loopback :${AO_PORT}"
      shutdown
      exit 1
    fi
  fi

  log "starting ao-web on ${AO_WEB_LISTEN}"
  ao-web &
  WEB_PID=$!

  while true; do
    if ! kill -0 "$AO_PID" 2>/dev/null; then
      log "AO daemon exited"
      shutdown
      exit 1
    fi
    if ! kill -0 "$WEB_PID" 2>/dev/null; then
      log "ao-web exited; stopping AO"
      shutdown
      exit 1
    fi
    sleep 1
  done
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
