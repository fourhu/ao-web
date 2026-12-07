# Upstream Attribution (Desktop → Browser Migration)

This repository's browser migration work uses the official AO renderer as the only direct renderer source:

- Canonical upstream: `https://github.com/OrchestratorInc/agent-orchestrator`
- Active renderer commit: `b9504148a7f87ec8e3f1ba7284870dfe63bfe406` (tag `v0.15.9`, matching the daemon baseline)
- LICENSE at that commit: https://github.com/OrchestratorInc/agent-orchestrator/blob/b9504148a7f87ec8e3f1ba7284870dfe63bfe406/LICENSE (blob `0963902dbd478bcf554d8d16ece3887338520535`, Apache License 2.0 text)
- Historical URL `https://github.com/aoagents/agent-orchestrator` currently redirects elsewhere and is not the license source
- Previously evaluated nightly renderer: `960f87cc712d486d14aa0affb74491dacfd4b661`, preserved for comparison only
- Historical browser-server reference only: local Polymath mirror `polymath-ventures/agent-orchestrator-fscked`

Original ao-web code is Apache-2.0. Redistributed upstream source keeps its own headers and package.json licenses (renderer/`product-ui` MIT, `cloud-client` Apache-2.0). npm dependency licenses remain a release-time review item; see `docs/LICENSE-AUDIT.md`.

## What is reused in this phase

- The active AO v0.15.9 renderer browser build is staged under `official-renderer-v0159/` and is synchronized into embedded `internal/web/ui` by `scripts/build-official-frontend.sh`.
- The previous nightly staging remains under `frontend-official/` and is not used by the active build script.
- The stable staging includes its matching renderer source, `packages/product-ui`, and `packages/shared`; it does not import the nightly artifact helper or Polymath code.
- Browser-only fallback behavior from the official renderer is retained; Electron main/preload execution is not moved into the Go BFF.
- Session/chat UI interaction patterns and route/API surface alignment.
- Browser fallback bridge approach (desktop native APIs safely downgraded in web mode).
- API contract-first approach via AO daemon OpenAPI surface.
- Web adapter boundary pattern for authenticated static serving, exact `/mux` upgrade proxying, trusted Host/Origin checks, and removal of browser Origin before AO daemon forwarding.

### Direct upstream reuse (path-level)

1. Upstream source: `frontend/src/renderer/hooks/useConversation.ts`
   - Reused logic: `steerRefusal`, `steerNonAcceptance`, definitive non-acceptance code set.
   - Local adapted file: `frontend/src/chat/steerPolicy.ts`.
   - Adaptation notes:
     - kept refusal semantics and code taxonomy;
     - replaced upstream helper dependencies (`apiErrorCode/apiErrorMessage`) with local equivalents compatible with current web bridge error shape.

1b. Upstream source: `frontend/src/renderer/components/chat/HistoryAnchorSnapshot.tsx`
   - Reused component: `HistoryAnchorSnapshot` class component (getSnapshotBeforeUpdate-based history scroll anchoring).
   - Local adapted file: `frontend/src/chat/HistoryAnchorSnapshot.tsx`.
   - Adaptation notes:
     - kept component structure and lifecycle semantics;
     - added source attribution comment;
     - integrated into local `frontend/src/App.tsx` history panel with real session turn data keying.

1c. Upstream source: `frontend/src/renderer/components/chat/ChatLoginBand.tsx`
   - Reused visible chat UI component semantics: login-required status band for chat retries.
   - Local adapted file: `frontend/src/chat/ChatLoginBand.tsx`.
   - Adaptation notes:
     - kept upstream state model (`signedOut|waiting|sending|loggedIn|failed`) and action semantics (`onLogin`, `onSendAgain`);
     - replaced desktop UI/i18n/icon/avatar dependencies with local web-safe primitives while preserving behavior intent;
     - integrated in `frontend/src/App.tsx` only for agent-auth semantic failures (`CHAT_AUTH_REQUIRED`) to avoid mixing with BFF cookie auth.

1d. Upstream source: `frontend/src/renderer/components/chat/UnsentMessageStrip.tsx`
   - Reused visible composer-area unsent/retry/discard strip semantics.
   - Local adapted file: `frontend/src/chat/UnsentMessageStrip.tsx`.
   - Adaptation notes:
     - preserved retry/discard/undo behavior intent;
     - wired to real failed-message state in `frontend/src/App.tsx` with no auto replay.

1e. Upstream source: `frontend/src/renderer/components/chat/ChatBox.tsx`
   - Reused core message box framing/header pattern.
   - Local adapted file: `frontend/src/chat/ChatBox.tsx`.
   - Adaptation notes:
     - preserved `CHAT_BOX_CLASS`/header intent and copy action behavior;
     - integrated into session history message rendering in `frontend/src/chat/SessionChatSurfaceCore.tsx`.

1f. Upstream source group: `frontend/src/renderer/components/chat/SessionChatSurface.tsx` + `ChatComposer.tsx` (structure-level)
   - Reused responsibilities split (surface container vs composer container) as migration scaffold.
   - Local adapted files:
     - `frontend/src/chat/SessionChatSurfaceCore.tsx`
     - `frontend/src/chat/ChatComposerCore.tsx`
   - Adaptation notes:
     - preserves real-data wiring and send/retry boundaries from existing web bridge;
     - avoids desktop-only runtime dependencies while keeping core surface/composer separation.

2. Upstream source: `frontend/src/renderer/lib/api-error-exception.ts` (pattern-level)
   - Reused pattern: wrap unknown API errors into stable UI exception message flow.
   - Local usage: applied through `frontend/src/chat/sendPolicy.ts` classification path and explicit user-facing messages.

3. Upstream source reference for web fallback bridge shape:
   - AO upstream: `frontend/src/renderer/lib/bridge.ts`
   - Polymath reference: `frontend/src/renderer/lib/bridge.ts`, `ops/ao-web-server.mjs`
   - Local adapted files:
     - `frontend/src/bridge.ts` (web-only bridge)
     - Go BFF route/security boundary in `internal/web/server.go`.

## What is intentionally NOT reused/copied in this phase

- Electron main/preload native process integration.
- Desktop-native runtime features (window controls, tray, updater, OS-level integrations).
- Any scheduler/session orchestration reimplementation in web backend.

## Direct renderer integration boundary

The Polymath `ops/ao-web-server.mjs` implementation remains an architectural reference for the `/mux` and browser trust boundary. The canonical Go BFF implements its own smaller equivalent in `internal/web/server.go` and does not copy the Node server or its release/service-management system.

The official v0.15.9 renderer is now integrated through a reproducible browser build matching the local daemon. Its official CSP meta policy is used for the served renderer index, including the required WebAssembly directive. Stable Web adaptations are explicitly marked in the staging tree: real-data mode via `VITE_AO_WEB=1` and same-origin `/healthz` probing. The BFF still uses explicit route allowlists: confirmed daemon-supported session/project/agent read routes are enabled, while unsupported `computer-use` and `approvals` routes remain rejected; no wildcard API forwarding was introduced.

## Local-only status

Current migration output is local-only and not published.
