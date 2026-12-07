# Contributing

Issues and pull requests are welcome. There is no CLA. By opening a PR you agree the change is licensed under Apache-2.0, same as the rest of this repo.

## Setup

- Go 1.26 (see `docs/GO-VERSION.md`)
- Node 22+ if you rebuild `official-renderer-v0159/`
- A local AO daemon only if you are doing a live run; Go unit tests do not need one

```bash
git clone https://github.com/fourhu/ao-web.git
cd ao-web
go test -race ./internal/web ./cmd/ao-web
```

## Checks to run

Always:

```bash
go test -race ./internal/web ./cmd/ao-web
go vet ./internal/web ./cmd/ao-web
go build -o /tmp/ao-web ./cmd/ao-web
```

If you change the official renderer or `internal/web/ui`:

```bash
cd official-renderer-v0159/frontend
npm ci --ignore-scripts
npx vitest run --config vite.renderer.config.ts vite.renderer.config.test.ts
cd ../..
bash scripts/verify-embedded-ui.sh
```

`vite.renderer.config.test.ts` is Vite/CSP build-config only. For web agent visibility run `npx vitest run --config vite.renderer.config.ts src/renderer/lib/agent-options.test.ts`. Report Chat/Agent checks for the files you changed. Do not tick leftover `frontend/` (`cd frontend && npm test`), local Docker build/run, live Pi Chat, full Playwright, or live Azure DevOps as passed unless you ran them. CI does not publish binaries, images, or GitHub Releases. The `image` job only runs `docker build --platform linux/amd64 -t ao-web:ci .` (no push). Image notes: [`deploy/openshell/README.md`](deploy/openshell/README.md).

## Scope

Keep the diff to the bug or feature. Do not reformat unrelated files. Do not commit `node_modules`, `dist`, `.env`, or login tokens.

The official renderer staging is `official-renderer-v0159/`. If you bump it:

1. Record the upstream tag and commit in `official-renderer-v0159/UPSTREAM-COMMIT.txt`.
2. Update `docs/UPSTREAM-ATTRIBUTION.md` and `docs/LICENSE-AUDIT.md`.
3. Rebuild with `scripts/build-official-frontend.sh` so `internal/web/ui` matches.

`frontend-official/` is leftover nightly staging. Do not use it for the active build.

## Commits

[Conventional Commits](https://www.conventionalcommits.org/) in Chinese or English, for example `fix(web): reject untrusted Origin on /mux`. One concern per commit when you can.

## Pull requests

Use the PR template. Say what you ran. Link an issue if there is one. New Go or TS files do not need a copyright header, but do not strip existing upstream headers.

## Code of conduct

See [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).
