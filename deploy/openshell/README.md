# OpenShell image (IMG-01)

Linux **amd64** image: AO daemon built from the renderer pin in `official-renderer-v0159/UPSTREAM-COMMIT.txt`, this repo’s ao-web (official renderer + Go BFF), Pi `@earendil-works/pi-coding-agent@1.8.0`, OpenCode CLI v2.4.5, `@azure-devops/mcp@2.11.1`, and the official `resources/tmux` helper.

Pinned URLs and checksums: `deploy/openshell/versions.lock`.
Go image pin: `golang:1.26.11-bookworm` (see `GO-TOOLCHAIN.md`).

## What is not in this image

- Electron, noVNC, systemd
- A raw Azure DevOps PAT
- Host `~/.pi` credentials or model keys

AO v0.15.9 does **not** publish a linux/amd64 headless tarball (only `ao-host-linux-arm64.tar.gz`). The Dockerfile downloads the official `agent-orchestrator-linux-x64.deb` for its bundled tmux. The daemon comes from the pinned Go source and the adapters from their npm locks. Redistribute under the **upstream Apache-2.0 LICENSE** in `deploy/openshell/licenses/AO-LICENSE`. The `.deb` `copyright` file is Electron MIT and is **not** a substitute.

Image copies `deploy/openshell/licenses/` to `/usr/share/doc/ao-web/licenses`.

## Build

Requires Docker for linux/amd64. On this development host the engine socket was missing (`unix:///Users/fourhu/.colima/default/docker.sock`), so **docker build / docker run were not executed**.

```bash
docker build --platform linux/amd64 -t ao-web:img-01 .
```

## Run (OpenShell)

Only port **8080** is published. The web process listens on **`0.0.0.0:8080` inside the container** so `docker -p` and OpenShell port-forward work. AO stays on loopback `:3001` and is not published.

Required:

- `AO_WEB_LOGIN_TOKEN` — sandbox login token (cookie + CSRF still apply). Do not put it in a URL.

Host/Origin policy is **not** wide open:

- Loopback Host/Origin (`127.0.0.1`, `localhost`) is allowed (local `docker -p 127.0.0.1:8080:8080`).
- A public hostname is allowed only when it matches `AO_WEB_PUBLIC_URL` exactly (host + scheme). Other Host/Origin values stay 403.

TLS reverse-proxy example (do not disable cookie auth):

```bash
docker run --rm --name ao-web \
  -e AO_WEB_LOGIN_TOKEN \
  -e AO_WEB_PUBLIC_URL=https://ao-web.example.com \
  -e AO_WEB_COOKIE_SECURE=1 \
  -e ADO_ORGANIZATION=contoso \
  -e ADO_PAT=openshell:resolve:env:ADO_PAT \
  -p 127.0.0.1:8080:8080 \
  ao-web:img-01
```

Put TLS on the proxy in front of `127.0.0.1:8080`. Set `AO_WEB_PUBLIC_URL` to the public `https://` origin the browser uses. Do not add extra Host/Origin wildcards.

Optional ADO MCP (both Pi and OpenCode):

- `ADO_ORGANIZATION` — Azure DevOps org name, not a secret
- Attach the OpenShell provider so `ADO_PAT` in the sandbox is the placeholder `openshell:resolve:env:ADO_PAT`
- The entrypoint encodes `ado:<placeholder>` as base64 into `PERSONAL_ACCESS_TOKEN` for `--authentication pat`. It never logs that value.

If the org or placeholder is missing, MCP is written disabled. There is no azcli/oauth fallback.

Do **not** put a raw PAT in the container environment, mount a PAT file, or forward host port 3001.

OpenShell port-forward should target sandbox `8080`. Data dir: `/var/lib/ao` (uid 10001). Import `deploy/openshell/provider-azure-devops.example.yaml` after editing `binaries` to match the image.

## Agents

Web UI visibility defaults to `pi,codex,opencode`. The BFF filters agent catalogs (`/agents`, readiness, installers, auth-plans, install-jobs, chat/unavailable) and rejects create/role/provider-switch/automation/ensure bodies that name other harnesses. Models and model refresh routes are limited to these supported agents. The container image packages Pi and OpenCode; Codex requires a separately installed CLI with local/provider authentication. Set `AO_WEB_DEFAULT_AGENT` to choose the default at runtime.

## Known limits (unchanged by packaging)

- Pi Chat Bun TLS issues are not fixed by putting Bun in the image
- Full Playwright / browser-use is not part of this image
- ADO MCP against a real org was **not** verified here (no PAT, no paid turn)
- **docker build / docker run remain NOT RUN** until a linux/amd64 Docker engine is available
