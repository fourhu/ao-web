# Web BFF API coverage contract

The Web BFF exposes only renderer-backed API combinations, checked by exact
HTTP method and path in `internal/web/server.go`. Dynamic IDs and file path
segments are checked separately; no API prefix is implicitly forwarded.

## Audit baseline

The pinned renderer review in AUDIT-03-R2 observed 282 method/path combinations:

| Classification | Count | Contract |
| --- | ---: | --- |
| Retained | 220 | Keep the existing UI flow where local policy allows it. |
| Disabled | 50 | Keep denied; includes Cloud, mobile, remote-host, telemetry, installer and update flows. |
| Ambiguous | 12 | Keep denied until a retained user-visible callsite and safe semantics are established. |

The maintained route matrix has the following forwardable row counts by
capability configuration; the 50 disabled and 12 ambiguous rows remain denied
in every mode:

| Mode | Forwardable combinations |
| --- | ---: |
| Both opt-ins off | 179 |
| Account management on | 204 |
| SCM network on | 193 |
| Both opt-ins on | 218 |

At the audited base, 135 retained combinations reached the daemon and 85 were
denied. The 85 have now been dispositioned as follows:

| Previously denied retained combination | Count | Current behavior |
| --- | ---: | --- |
| Local chat, reviewer lifecycle/policy, artifact history, search, session import/cleanup, terminal shell and transition flows | 45 | Forwarded through exact method/path branches and validated safe path segments. |
| Agent auth, account login/default/removal/usage, provider-key operations and session account handoff | 24 | Exact routes remain default-off; require `AO_WEB_ENABLE_ACCOUNT_MANAGEMENT=1`, supported agent, and transport checks. |
| User initiated PR/SCM reads and mutations | 14 | Exact routes remain default-off; require `AO_WEB_ENABLE_SCM_NETWORK=1`. No hover/viewport preloads are enabled. |
| Unsupported Claude account API-key creation/replacement operations | 2 | Explicitly denied; the pinned controller only supports Claude API-key accounts, which are not an approved Web harness. The extra `/api-key/*` alias is also denied. |
| **Total** | **85** | **No prefix-based forwarding.** |

The other 50 disabled and 12 ambiguous observations remain denied. The 2
unsupported key routes are documented exceptions inside the retained audit
set, not counted as newly enabled routes. Route tables in `internal/web/server_test.go`
exercise `ServeHTTP` with a fake upstream, including valid and invalid login
payloads, policy fields, disabled defaults, exact methods and disallowed
aliases. Evidence and the 282-row callsite inventory are in the AUDIT-03-R2
review artifact. Changes to renderer API callers must update the maintained
classification and fake-upstream coverage in the same change.

## Sensitive capabilities

Both capabilities are disabled by default. Set an environment variable to
`1` to opt in at process startup:

* `AO_WEB_ENABLE_ACCOUNT_MANAGEMENT=1` enables exact agent auth, account and
  provider-key routes for the Web-supported agents only (`pi`, `codex`,
  `opencode`). New account login is currently constrained to the supported
  Codex provider. Account API-key creation/replacement stays denied because
  the pinned API only supports Claude Code for that operation. Provider-key
  listing returns display hints, never raw values.
  Secret-bearing bodies and provider responses must not be logged or cached.
* `AO_WEB_ENABLE_SCM_NETWORK=1` enables the enumerated PR/SCM routes. These
  actions can contact configured SCM providers and must remain user initiated;
  automatic hover/viewport previews and diagnostics remain disabled.

The index advertises the effective startup settings through fixed boolean
meta values `ao-web-enable-account-management` and `ao-web-enable-scm-network`.
The renderer must not infer either capability from endpoint availability.

For public deployments, use HTTPS at the public edge, set
`AO_WEB_PUBLIC_URL` to that exact HTTPS origin, and enable
`AO_WEB_COOKIE_SECURE=1`. Do not expose login or secret-entry flows over plain
HTTP. Local loopback deployments may use HTTP. A reverse proxy's forwarded
headers do not establish a trusted host or scheme.

Example for a container behind an HTTPS edge:

```sh
AO_WEB_LISTEN=0.0.0.0:8080
AO_WEB_PUBLIC_URL=https://web.example.test
AO_WEB_COOKIE_SECURE=1
AO_WEB_ENABLE_ACCOUNT_MANAGEMENT=1
AO_WEB_ENABLE_SCM_NETWORK=1
```

Only set the final two variables when those user-initiated capabilities are
intended. The account opt-in is rejected for a configured non-loopback HTTP
origin, for HTTPS without secure cookies, or for a non-loopback listener
without a configured HTTPS public origin.

These opt-ins do not enable Cloud account, mobile, remote-host, telemetry,
automatic SCM preview, or other disabled/ambiguous routes. Tests use fake
providers only; no real credentials, provider requests, or SCM operations are
part of the validation suite.

## HTML pages in headless Web chat

The pinned AO daemon advertises `html_preview`, but that tool calls the desktop
render check. Without the desktop app it returns `RENDER_CHECK_UNAVAILABLE`.
Skip that check and call `html_render` (or `ao render`) to publish the page in
the chat thread. The Web viewer displays a static copy: text, tables, layout,
safe inline CSS, and embedded PNG/JPEG/GIF/WebP images remain visible. It removes
agent JavaScript, forms, frames, automatic navigation, and external resources.
The page opens at the requested frame height and can scroll; desktop height
measurement and dynamic charts are unavailable. The source view (`?source=1`)
remains the original page; the page download contains the safe static copy.

The Web response is limited to the authenticated exact render GET route and
uses a same-origin frame policy with an opaque sandbox. The BFF does not route
`/renders/check` to the browser. Fully suppressing the unsupported MCP tool
requires a supported AO daemon capability and corresponding session prompt;
the pinned daemon has neither. The Web notice is guidance, not a fake preview
result or a guarantee that every agent will avoid the tool.
