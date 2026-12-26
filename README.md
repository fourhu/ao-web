# ao-web

Local browser front for [Agent Orchestrator](https://github.com/OrchestratorInc/agent-orchestrator). A small Go process sits in front of a running AO daemon, serves the Web build of the AO renderer, and handles login, Host/Origin checks, and `/mux` proxying.

This is not the desktop app. Electron, tray, updater, and native computer-use stay in AO.

## Status

Public source snapshot. No tagged release yet. Bind to loopback unless you have a reason not to.

The Web build and paired daemon use [AO main 8b23dfa678](https://github.com/OrchestratorInc/agent-orchestrator/commit/8b23dfa678f9b2d75a950aee1cc8bea90c1548ab), which includes changes beyond the v0.16.2 release. The historical directory `official-renderer-v0159/` holds the active sources. `scripts/build-official-frontend.sh` rebuilds `internal/web/ui`. See the [sync notes](docs/upstream-web-sync-2026-12-26.md) for message delivery, V2 and Pi Chat.

Container image notes: [`deploy/openshell/README.md`](deploy/openshell/README.md). Local docker build/run is **NOT RUN** until a linux/amd64 Docker engine is available. CI defines `docker build --platform linux/amd64 -t ao-web:ci .` with no push, no registry login, and no GHCR/Release. That job is a workflow definition, not a completed local run. Do not treat code review PASS as a usable image.

## Requirements

- Go 1.27.5 for the paired daemon, Go 1.26+ for the Web server alone
- Git, Python 3, Node 22+, npm and the local agent CLI you intend to use
- Bun for Pi Chat

## Run

Start the matching daemon and Web server together. The first run builds the pinned source from `AO_UPSTREAM_DIR` (default `../../OrchestratorInc/agent-orchestrator` relative to this checkout) or fetches the commit from GitHub, and installs the pinned Pi adapter locally. It leaves global executables unchanged.

**Data migration** — the daemon updates the SQLite database in `AO_DATA_DIR` on startup. Back up your stopped daemon’s data before upgrading. To try the new version with separate state, run

```bash
AO_DATA_DIR="$HOME/.ao/web-preview" bash scripts/run-synced.sh --foreground --no-password --agent codex --web-port 8090
```

For the usual data directory and password login, run

```bash
bash scripts/run-synced.sh --foreground
```

The script prompts for a Web login token unless `AO_WEB_LOGIN_TOKEN` is already set. Open http://127.0.0.1:8080 and use that token. Press Ctrl+C to stop both services it started.

### Local startup without a Web password

On a trusted, single-user machine, skip the Web login prompt and open the renderer directly at http://127.0.0.1:8090.

```bash
bash scripts/run-synced.sh --foreground --no-password --agent codex --web-port 8090
```

Add `--reuse-existing` to attach to a running daemon. For a separately launched Web process, use `AO_WEB_NO_PASSWORD=1 go run ./cmd/ao-web`. The explicit opt-in ignores any login token and issues no Web session cookie. Omit the flag and unset `AO_WEB_NO_PASSWORD` to restore normal login on the next start.

**Any local process or user can access the Web API in this mode.** Use only a loopback listener (`127.0.0.1`, `localhost` pinned to IPv4, or `[::1]`) and leave `AO_WEB_PUBLIC_URL` unset. Do not expose the listener through a proxy, tunnel, or port forward. Host, Origin, route and agent approval checks still apply.

### Reuse an existing daemon

If AO is already running after a reboot, explicitly attach Web to that daemon:

```bash
bash scripts/run-synced.sh --foreground --reuse-existing
```

`bash scripts/run-daemon.sh serve --foreground --reuse-existing` is equivalent. The launcher requires a ready daemon with a live PID and the same canonical `AO_DATA_DIR`. It reads the port and PID from `ao status --json`, then checks the daemon's own loopback `/readyz` identity, PID and working directory before and after building Web. If you set `AO_PORT` or `--port`, it must match the running daemon. Ctrl+C stops Web only; it never stops or restarts the reused AO daemon. If AO is stopped or stale, this flag starts both processes as usual. A mismatched, unhealthy, or unverified daemon is rejected; an older daemon without these identity fields must be started separately.

The launcher's privacy, Cloud, telemetry, and harness environment settings apply only when it starts AO. They cannot change an existing daemon; inspect that daemon's own startup settings before reuse. `--pi-approve` (or `AO_WEB_PI_AUTO_APPROVE=1`) is rejected when attaching because it requires daemon startup. Agent, role, and permission defaults supplied here still configure Web only when attaching. Web login remains enabled by default. Origin checks and mobile pairing checks remain active in both modes. Use a local AO daemon; the launcher does not attach to remote URLs.

To select different ports, run:

```bash
bash scripts/run-synced.sh --foreground --port 3002 --web-port 8090
```

`--port` sets the AO daemon port. `--web-port` sets the Web port, and the launcher automatically connects Web to the selected daemon. You can also set `AO_PORT` and `AO_WEB_LISTEN` in the environment, including the listen address for Web. The launcher disables usage analytics, error reporting and the AO Cloud control plane.

Select the default agent at startup without rebuilding the frontend:

```bash
bash scripts/run-synced.sh --foreground --agent codex --web-port 8090
```

`--agent` accepts `pi` (default), `codex`, and `opencode`. It configures the daemon and the Web defaults for new projects and standalone sessions. Existing projects retain their configured agents, and the Web agent picker still offers the supported alternatives. Install and authenticate the chosen CLI locally before launching sessions. When starting the services separately, pass the same `AO_WEB_DEFAULT_AGENT` environment variable to both the launcher and Web process (or set `AO_AGENT`).

Set reusable defaults for all three project roles:

```bash
bash scripts/run-synced.sh --foreground --agent codex \
  --orchestrator-agent codex --orchestrator-model gpt-5.4 --orchestrator-effort high \
  --worker-agent codex --worker-model gpt-5.4 --worker-effort medium \
  --reviewer-agent codex --reviewer-model gpt-5.4 --reviewer-effort high
```

Each role inherits `--agent` when its independent agent is omitted. The specified agent, model and effort are copied into the corresponding role of each newly registered project, and can be changed in that project's settings. Existing projects keep their saved configuration. Use each selected harness's supported model ID and reasoning effort.

Add standing instructions to new projects with `--orchestrator-rules "Prefer the simplest implementation that satisfies the task. Test the result."`. The instructions are stored in the project's orchestrator rules and included in its system prompt. Project-specific instructions or a project rules file take precedence, and existing projects keep their saved instructions.

Choose the default permission mode for new Codex sessions created through Web:

```bash
bash scripts/run-synced.sh --foreground --agent codex --approve-for-me
bash scripts/run-synced.sh --foreground --agent codex --ask-for-approval
bash scripts/run-synced.sh --foreground --agent codex --full-access
```

`--approve-for-me` uses Codex's automatic approval reviewer within the workspace-write sandbox; potentially unsafe requests may still ask for confirmation. `--ask-for-approval` uses the workspace-write sandbox with user approval, and `--full-access` permits unrestricted filesystem and network access without approval prompts. These are mutually exclusive startup defaults for new Codex sessions. An explicit per-session permission choice takes precedence. When Web runs separately, use `AO_WEB_CODEX_APPROVAL_MODE=auto`, `accept-edits`, or `default`.

For Pi versions supporting the `project_trust` extension event (tested with Pi 1.10.0), opt in to automatic project trust for AO sessions:

```bash
bash scripts/run-synced.sh --foreground --pi-approve
```

The option also works with `serve`. The launcher installs a small extension into the Pi agent directory (`PI_CODING_AGENT_DIR`, default `~/.pi/agent`). It approves project-local resources, including extensions and MCP configuration, during Pi sessions with both the launcher opt-in and AO session ID present. Trust applies for that Pi process; ordinary Pi launches retain their configured trust behavior. Projects that select a separate Pi agent directory need the extension in that directory as well. To opt in using environment configuration, set `AO_WEB_PI_AUTO_APPROVE=1`.

To run the services separately, launch AO with `bash scripts/run-daemon.sh serve` and start Web in another terminal:

```bash
read -rs -p "Web login token: " AO_WEB_LOGIN_TOKEN; echo
export AO_WEB_LOGIN_TOKEN
go run ./cmd/ao-web
```

The local folder picker browses the daemon's filesystem. Container deployments can select paths that are mounted in the container. The container uses the same launcher in daemon mode.

The Web interface hides AO Cloud, mobile pairing, remote hosts, Electron-only browser and computer-use settings, and desktop updates. Usage analytics, error reporting, diagnostic uploads and automatic external link previews are disabled. The Web proxy also denies Cloud credential, mobile and skill-bundle routes. The launcher disables harness update checks and removes AO Cloud service keys from the daemon environment. Web login secrets are supplied only to the Web process. Agent chat uses the model provider you configure.

The lower-level `scripts/run-daemon.sh` uses the AO on PATH. Reusing an older daemon leaves its API and scheduling in place. Use `run-synced.sh` without `--reuse-existing` for the synced features. Switch V1/V2 under Settings → General → Advanced. The Web exposes the switch whenever the daemon supports it.

Pi works for standalone Chat and workers with `@victor-software-house/pi-acp@0.17.1` and `bypass-permissions` only. Pi can execute tools without requesting approval. It cannot enforce the V2 orchestrator’s restriction on file edits. Use Codex as the orchestrator and select Pi for its workers. `--pi-approve` concerns project trust and does not supply an approval channel.

`.env.example` lists the variables. The process does not load `.env` itself; export them in the shell.

## Environment

| Name | Default | Notes |
| --- | --- | --- |
| `AO_WEB_LISTEN` | `127.0.0.1:8080` | Bind address. |
| `AO_WEB_AO_URL` | `http://127.0.0.1:3001` | AO daemon. `http` only. |
| `AO_WEB_DEFAULT_AGENT` | `pi` | Default agent for new projects and standalone sessions. Also accepts `codex` or `opencode`; falls back to `AO_AGENT` if set. |
| `AO_WEB_ORCHESTRATOR_AGENT` | inherits default agent | Initial orchestrator agent for new projects. |
| `AO_WEB_ORCHESTRATOR_MODEL` | unset | Initial orchestrator model override for new projects. |
| `AO_WEB_ORCHESTRATOR_EFFORT` | unset | Initial orchestrator reasoning effort for new projects. |
| `AO_WEB_ORCHESTRATOR_RULES` | unset | Initial standing instructions for new projects' orchestrators. |
| `AO_WEB_WORKER_AGENT` | inherits default agent | Initial worker agent for new projects. |
| `AO_WEB_WORKER_MODEL` | unset | Initial worker model override for new projects. |
| `AO_WEB_WORKER_EFFORT` | unset | Initial worker reasoning effort for new projects. |
| `AO_WEB_REVIEWER_AGENT` | inherits default agent | Initial reviewer agent for new projects. |
| `AO_WEB_REVIEWER_MODEL` | unset | Initial reviewer model override for new projects. |
| `AO_WEB_REVIEWER_EFFORT` | unset | Initial reviewer reasoning effort for new projects. |
| `AO_WEB_CODEX_APPROVAL_MODE` | unset | New Codex session permission default. Values `auto` (Approve for me), `accept-edits` (Ask for approval), and `default` (Full access). |
| `AO_WEB_PUBLIC_URL` | empty | Public origin used for Host/Origin checks when you are not on loopback. |
| `AO_WEB_NO_PASSWORD` | unset | Set `1` to skip Web login on loopback only. Equivalent to the launcher flag `--no-password`. |
| `AO_WEB_LOGIN_TOKEN` | required unless passwordless | Shared login secret. Not an AO account token. |
| `AO_WEB_SESSION_SECRET` | random each start | base64, at least 32 bytes after decode. Unset means restart drops cookies. |
| `AO_WEB_SESSION_TTL` | `12h` | Session cookie lifetime. |
| `AO_WEB_COOKIE_SECURE` | unset | Set `1` for `Secure` cookies (https). |

## Token rotation

Change `AO_WEB_LOGIN_TOKEN` and restart. The old token cannot log in. Cookies already issued stay valid until TTL, unless you also rotate `AO_WEB_SESSION_SECRET`.

ADO PATs belong to the OpenShell provider. This process never takes them.

## Develop

```bash
go test -race ./internal/web ./cmd/ao-web
go vet ./internal/web ./cmd/ao-web
go build -o /tmp/ao-web ./cmd/ao-web
python3 scripts/run-daemon_test.py
bash scripts/verify-embedded-ui.sh
```

`verify-embedded-ui.sh` rebuilds the official renderer and checks CSP plus `/assets/` refs (Vite hashes are not bit-stable). Renderer tests that belong with agent visibility: `npx vitest run --config vite.renderer.config.ts src/renderer/lib/agent-options.test.ts`. Vite/CSP config only: `vite.renderer.config.test.ts`. Do not treat leftover `frontend/` (`cd frontend && npm test`), local Docker build/run, live Pi Chat, full Playwright, or live Azure DevOps as passed unless you ran them.

Web agent pickers offer `pi,codex,opencode`. Override with `VITE_AO_WEB_VISIBLE_AGENTS` before the build script; see `docs/Web-agent-visibility.md`.

## License

Original ao-web code is Apache License 2.0. The official renderer at `8b23dfa678f9b2d75a950aee1cc8bea90c1548ab` has an Apache-2.0 LICENSE file; its `frontend/package.json` and `product-ui` declare MIT. Details: [NOTICE](NOTICE), [docs/UPSTREAM-ATTRIBUTION.md](docs/UPSTREAM-ATTRIBUTION.md), [docs/LICENSE-AUDIT.md](docs/LICENSE-AUDIT.md).

## Security

See [SECURITY.md](SECURITY.md). Report vulnerabilities privately; do not open a public issue.
