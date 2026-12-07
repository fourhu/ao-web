#!/usr/bin/env bash
# Sources helper functions only. Does not start AO, bind 3001, or fake a daemon.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck disable=SC1091
source "$ROOT/deploy/openshell/entrypoint.sh"
if declare -F main >/dev/null && [[ "$(type -t main)" == "function" ]]; then
  : # main exists but this test file must not call it
fi

fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "PASS: $*"; }

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT
export HOME="$tmpdir/home"
export PI_MCP_PATH="$HOME/.pi/agent/mcp.json"
export OPENCODE_CONFIG_PATH="$HOME/.config/opencode/opencode.json"
mkdir -p "$HOME"

# Missing org/placeholder disables MCP and does not set PERSONAL_ACCESS_TOKEN.
unset PERSONAL_ACCESS_TOKEN ADO_PAT ADO_ORGANIZATION ADO_ORG || true
prepare_ado
[[ -z "${PERSONAL_ACCESS_TOKEN:-}" ]] || fail "PERSONAL_ACCESS_TOKEN set without provider"
grep -q '"enabled": false' "$PI_MCP_PATH" || fail "pi mcp should be disabled"
grep -q '"disabled": true' "$OPENCODE_CONFIG_PATH" || fail "opencode mcp should be disabled"
pass "missing org/placeholder disables MCP"

# Raw PAT env is refused.
export PERSONAL_ACCESS_TOKEN="not-a-placeholder"
if refuse_raw_pat_env PERSONAL_ACCESS_TOKEN; then
  fail "raw PERSONAL_ACCESS_TOKEN should be refused"
fi
pass "raw PERSONAL_ACCESS_TOKEN refused"

export ADO_PAT="abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuv"
if refuse_raw_pat_env ADO_PAT; then
  fail "raw ADO_PAT should be refused"
fi
unset ADO_PAT
pass "raw ADO_PAT refused"

# Secret file substitute is refused.
mkdir -p "$tmpdir/run"
export HOME
ln -s "$tmpdir/run" /tmp 2>/dev/null || true
mkdir -p "$HOME"
# refuse_secret_files checks /run/secrets/... which we cannot write; test the function against HOME auth.json.
mkdir -p "$HOME/.pi/agent"
echo 'secret' >"$HOME/.pi/agent/auth.json"
if refuse_secret_files; then
  fail "host Pi auth.json should be refused"
fi
rm -f "$HOME/.pi/agent/auth.json"
pass "host credential file refused"

# Valid placeholder encodes to Basic payload without printing it.
unset PERSONAL_ACCESS_TOKEN || true
export ADO_ORGANIZATION="contoso"
export ADO_PAT="openshell:resolve:env:ADO_PAT"
token="$(encode_basic_placeholder "$ADO_PAT")"
[[ -n "$token" ]] || fail "expected encoded token"
decoded="$(node -e 'process.stdout.write(Buffer.from(process.argv[1],"base64").toString("utf8"))' "$token")"
[[ "$decoded" == "ado:openshell:resolve:env:ADO_PAT" ]] || fail "encoded payload mismatch: $decoded"
# The encoded value must not appear in function logs; capture encode stdout only.
if [[ "$token" == *"openshell:resolve:env"* ]]; then
  fail "placeholder leaked unencoded"
fi
prepare_ado
[[ "${PERSONAL_ACCESS_TOKEN}" == "$token" ]] || fail "prepare_ado did not export encoded token"
grep -q '"enabled": false' "$PI_MCP_PATH" && fail "enabled MCP should not be disabled"
grep -q 'contoso' "$PI_MCP_PATH" || fail "org missing from pi mcp"
grep -q '"type": "local"' "$OPENCODE_CONFIG_PATH" || fail "opencode mcp type"
grep -q 'mcp-server-azuredevops' "$OPENCODE_CONFIG_PATH" || fail "opencode command"
pass "placeholder Basic encoding"

# Non-placeholder after base64(email:pat) is refused.
fake="$(node -e 'process.stdout.write(Buffer.from("user:realpatvalue").toString("base64"))')"
export PERSONAL_ACCESS_TOKEN="$fake"
if refuse_raw_pat_env PERSONAL_ACCESS_TOKEN; then
  fail "base64(user:pat) should be refused"
fi
pass "base64 raw PAT refused"

echo "entrypoint tests ok"
