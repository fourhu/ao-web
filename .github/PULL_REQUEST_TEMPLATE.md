## Summary

## Test plan

Tick only commands you actually ran. Do not tick Docker build/run, live Pi Chat, or Playwright as passed if they were not executed.

Always:

- [ ] `go test -race ./internal/web ./cmd/ao-web`
- [ ] `go vet ./internal/web ./cmd/ao-web`
- [ ] `go build -o /tmp/ao-web ./cmd/ao-web`

If you changed `official-renderer-v0159/` or `internal/web/ui`:

- [ ] `cd official-renderer-v0159/frontend && npm ci --ignore-scripts && npx vitest run --config vite.renderer.config.ts vite.renderer.config.test.ts`
- [ ] `bash scripts/verify-embedded-ui.sh`

`vite.renderer.config.test.ts` is Vite/CSP build-config only. It is not Chat or Agent product regression. Report Chat/Agent checks against the files you touched.

Leftover `frontend/` (`cd frontend && npm test`) is not the served UI. Do not use it as the default UI check.

## Notes

- [ ] No secrets, `.env`, or tokens in the diff
- [ ] Upstream renderer bump updates `UPSTREAM-COMMIT.txt` and attribution docs
