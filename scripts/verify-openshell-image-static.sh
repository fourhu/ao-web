#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "PASS: $*"; }

cd "$ROOT"
for f in Dockerfile .dockerignore deploy/openshell/entrypoint.sh deploy/openshell/versions.lock deploy/openshell/provider-azure-devops.example.yaml deploy/openshell/README.md scripts/extract-ao-linux-daemon.sh scripts/build-synced-daemon.sh scripts/pi-acp/package-lock.json scripts/run-daemon.sh scripts/refuse-mobile-pairings.py deploy/openshell/licenses/AO-LICENSE deploy/openshell/licenses/AO-WEB-LICENSE deploy/openshell/licenses/Pi-LICENSE deploy/openshell/licenses/OpenCode-LICENSE deploy/openshell/licenses/ADO-MCP-LICENSE.md deploy/openshell/licenses/NOTICE deploy/openshell/GO-TOOLCHAIN.md; do
  [[ -f "$f" ]] || fail "missing $f"
done
pass "required files exist"

source_paths=(Dockerfile deploy/openshell scripts ':!scripts/verify-openshell-image-static.sh')
if git grep -nF 'github.com/fourhu/ao/' -- "${source_paths[@]}" >/dev/null 2>&1; then
  fail "forbidden source github.com/fourhu/ao"
fi
if git grep -nF 'victor-software-house/pi' -- "${source_paths[@]}" >/dev/null 2>&1; then
  fail "forbidden source victor-software-house/pi"
fi
if git grep -nF 'opencode-dev/opencode' -- "${source_paths[@]}" >/dev/null 2>&1; then
  fail "forbidden source opencode-dev/opencode"
fi
pass "rejected draft URLs absent"

if grep -E 'PERSONAL_ACCESS_TOKEN=.+[A-Za-z0-9]{20}' deploy/openshell/README.md; then
  fail "README looks like it embeds a PAT"
fi
if grep -R "^docker run .* -e .*PAT=" deploy/openshell Dockerfile 2>/dev/null; then
  fail "docs must not recommend docker -e PAT"
fi
pass "no PAT in docs"

grep -q 'agent-orchestrator-linux-x64.deb' deploy/openshell/versions.lock || fail "deb URL missing"
grep -q 'ef692a87255819fbb99c5fad06bb9c8b6ddcce3c111ea75a5e947c93974f44dc' deploy/openshell/versions.lock || fail "deb sha missing"
grep -q '@earendil-works/pi-coding-agent' deploy/openshell/versions.lock || fail "pi pin missing"
grep -q 'anomalyco/opencode' deploy/openshell/versions.lock || fail "opencode pin missing"
grep -q '@azure-devops/mcp' deploy/openshell/versions.lock || fail "mcp pin missing"
grep -q 'EXPOSE 8080' Dockerfile || fail "web port"
if grep -q 'EXPOSE 3001' Dockerfile; then
  fail "must not expose AO 3001"
fi
if grep -E 'COPY .*[Ee]lectron' Dockerfile; then
  fail "Dockerfile copies Electron"
fi
pass "pins and ports"

grep -q 'golang:1.26.11-bookworm' Dockerfile || fail "GO_IMAGE must be golang:1.26.11-bookworm"
grep -q 'GO_IMAGE=golang:1.26.11-bookworm' deploy/openshell/versions.lock || fail "versions.lock GO_IMAGE"
grep -Fq 'FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS gobuild' Dockerfile || fail "Web must use GO_IMAGE"
grep -Fq 'ARG GO_IMAGE=golang:1.26.11-bookworm' Dockerfile || fail "Web build pin"
grep -Fq 'FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm AS daemon' Dockerfile || fail "AO requires Go 1.27.5"
grep -Fq 'COPY --from=daemon /out-ao /opt/ao/resources/daemon/ao' Dockerfile || fail "runtime must use paired daemon"
grep -Fq 'COPY official-renderer-v0159/backend ' Dockerfile || fail "missing renderer artifact helper"
pass "go toolchain pin"

if grep -q 'AO_WEB_LISTEN=127.0.0.1:8080' Dockerfile; then
  fail "container web listen must not default to 127.0.0.1:8080 (docker -p would be unreachable)"
fi
grep -q 'AO_WEB_LISTEN=0.0.0.0:8080' Dockerfile || fail "container web must listen 0.0.0.0:8080"
grep -q 'AO_WEB_LISTEN="${AO_WEB_LISTEN:-0.0.0.0:8080}"' deploy/openshell/entrypoint.sh || fail "entrypoint default listen"
pass "web listen 0.0.0.0:8080"

grep -q 'ca-certificates git tini bash python3' Dockerfile || fail "runtime Python 3 required by pairing guard"
grep -q 'COPY scripts/refuse-mobile-pairings.py /usr/local/bin/ao-web-refuse-mobile-pairings' Dockerfile || fail "pairing guard missing from image"
pass "mobile guard interpreter and script"

grep -q 'COPY --from=ao-extract /out/ao/tmux' Dockerfile || fail "tmux not copied into runtime"
grep -q '/opt/ao/resources/tmux/bin' Dockerfile || fail "tmux not on PATH"
grep -q 'resources/tmux not found' scripts/extract-ao-linux-daemon.sh || fail "extract must require tmux"
pass "tmux in runtime"

if grep -q '^\*.md$' .dockerignore && ! grep -q '!deploy/openshell/licenses' .dockerignore; then
  fail ".dockerignore *.md would drop license notices without an exception"
fi
grep -q 'COPY deploy/openshell/licenses' Dockerfile || fail "licenses not copied into image"
grep -q 'Apache License' deploy/openshell/licenses/AO-LICENSE || fail "AO-LICENSE is not Apache"
grep -q 'MIT License' deploy/openshell/licenses/Pi-LICENSE || fail "Pi-LICENSE is not MIT"
grep -q 'MIT License' deploy/openshell/licenses/OpenCode-LICENSE || fail "OpenCode-LICENSE is not MIT"
grep -q 'Microsoft Corporation' deploy/openshell/licenses/ADO-MCP-LICENSE.md || fail "ADO MCP license missing"
if grep -qi 'electron contributors' deploy/openshell/licenses/AO-LICENSE; then
  fail "deb Electron MIT must not substitute for AO Apache LICENSE"
fi
pass "license files"

if grep -nE 'ao daemon|wait_http|main "' deploy/openshell/entrypoint_test.sh; then
  fail "entrypoint tests must not start or impersonate AO"
fi
pass "entrypoint tests stay helpers-only"

# dash cannot parse `set -euo pipefail`. Dockerfile RUN lines that use it
# must follow SHELL ["/bin/bash", "-c"] in that stage.
if dash -c 'set -euo pipefail' 2>/dev/null; then
  fail "this dash unexpectedly accepts set -euo pipefail; check the regression"
fi
pass "dash rejects set -euo pipefail"

python3 - <<'PY' || fail "Dockerfile shell/pipefail staging"
from pathlib import Path
text = Path("Dockerfile").read_text()
stage = None
shell_is_bash = False
for i, line in enumerate(text.splitlines(), 1):
    s = line.strip()
    if s.startswith("FROM "):
        stage = s
        # debian/node default sh is dash until SHELL bash
        shell_is_bash = False
        continue
    if s.startswith("SHELL ") and "/bin/bash" in s:
        shell_is_bash = True
        continue
    if s.startswith("RUN ") and "set -euo pipefail" in s:
        if not shell_is_bash:
            raise SystemExit(f"line {i} uses set -euo pipefail before SHELL bash in {stage}")
print("pipefail RUN lines are behind SHELL bash")
PY
pass "Dockerfile pipefail is bash-only"

echo "static image checks ok"
