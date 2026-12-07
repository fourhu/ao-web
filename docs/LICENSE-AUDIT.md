# License audit (2026-12-07)

Not legal advice. Original code owned by this repo's author is Apache-2.0 (user authorization 2026-12-07). Upstream files keep their own MIT/Apache notices. This audit does not relicense third-party code.

Re-check npm lockfiles inside the official renderer before a tagged release.

## This repository (original code)

| Item | Result |
| --- | --- |
| Author-owned new code | Apache License 2.0 (`LICENSE`) |
| Copyright notice | `NOTICE` |
| Go module dependencies | none (`go.mod` has no `require`) |
| `cmd/ao-web`, `internal/web` (except embedded `internal/web/ui`) | original BFF, Apache-2.0 |
| `frontend/` leftover adapters | local adaptations of AO chat UI; attribution comments stay; not the active renderer |

## Upstream Agent Orchestrator (pinned)

Do not use `main` as the license source. All of the following are commit `b9504148a7f87ec8e3f1ba7284870dfe63bfe406` (tag `v0.15.9`).

| Claim | Evidence at b9504148 |
| --- | --- |
| Canonical repo | https://github.com/OrchestratorInc/agent-orchestrator |
| LICENSE path | `LICENSE` |
| LICENSE html | https://github.com/OrchestratorInc/agent-orchestrator/blob/b9504148a7f87ec8e3f1ba7284870dfe63bfe406/LICENSE |
| LICENSE raw | https://raw.githubusercontent.com/OrchestratorInc/agent-orchestrator/b9504148a7f87ec8e3f1ba7284870dfe63bfe406/LICENSE |
| LICENSE blob | `0963902dbd478bcf554d8d16ece3887338520535` (size 11339) |
| LICENSE text | starts with `Apache License` / `Version 2.0, January 2004` |
| Tag | `v0.15.9` → `b9504148a7f87ec8e3f1ba7284870dfe63bfe406` |

GitHub's repository SPDX field reported `Apache-2.0` on 2026-12-07. That field is not commit-pinned; the LICENSE blob above is.

`https://github.com/aoagents/agent-orchestrator` redirected to `aoagents/ReverbCode` on 2026-12-07, with GitHub `license` null and without commit `b9504148`. It is not a license source.

## Third-party regions (do not relicense)

Paths below keep the license declared in that tree. Apache-2.0 here covers original ao-web code only.

| Path | Declared license | Where |
| --- | --- | --- |
| `official-renderer-v0159/frontend/package.json` | MIT (`"license": "MIT"`) | staged v0.15.9 renderer |
| `official-renderer-v0159/packages/product-ui/package.json` | MIT | staged package |
| `packages/product-ui/package.json` | MIT | repo copy of the same package |
| `packages/cloud-client/package.json` | Apache-2.0 | repo copy |
| `internal/web/ui` | build output of the MIT-licensed renderer plus its npm deps (KaTeX fonts and others keep their own terms) | `scripts/build-official-frontend.sh` |
| `frontend/src/chat/*` | adapted from AO renderer chat; keep source comments | leftover local adapters, not the served UI |

`official-renderer-v0159/frontend/acp-runtime/package.json` and `.../src/docs/package.json` have no `license` field.

## Out of scope / follow-ups

- Full `npm ls --all` license scan of `official-renderer-v0159/frontend` after `npm ci`.
- Historical Polymath mirror `polymath-ventures/agent-orchestrator-fscked` is local reference only.
- Docker image files are not in this tree; no image or GitHub Release is published from this change.
