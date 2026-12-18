# Web agent visibility

The embedded Web renderer can narrow which agents are offered in Web UI pickers without changing the AO daemon's registered agents or authentication state.

## Configuration

Set the comma-separated build variable before running `scripts/build-official-frontend.sh`:

```bash
VITE_AO_WEB_VISIBLE_AGENTS=pi,codex,opencode scripts/build-official-frontend.sh
```

When the variable is omitted, Web builds default to:

```text
pi,codex,opencode
```

Desktop/non-Web builds retain the upstream agent catalog. The currently running agent remains visible in an existing session so the session does not lose its active-agent context; it is not added as a new switch target.

Select the runtime default separately using `bash scripts/run-daemon.sh --foreground --agent codex`. The selected default is also visible in the Web pickers, and existing projects retain their configured agents. The Web proxy allows Pi, Codex, and OpenCode. AO Cloud routes remain disabled. Codex uses the local installed CLI and its configured authentication.
