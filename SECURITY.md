# Security policy

## Supported versions

This repo has no tagged release yet. Fixes land on `main`. Older snapshots are unsupported.

## How to report

Do not file a public GitHub issue for a vulnerability.

Use [GitHub private vulnerability reporting](https://github.com/fourhu/ao-web/security/advisories/new) on this repository.

Include:

- affected commit SHA if you have it
- what you did, what you expected, what happened
- whether the process was bound to loopback or a public address

Do not paste live `AO_WEB_LOGIN_TOKEN` values, session cookies, or ADO PATs.

## What this process trusts

`ao-web` is a local BFF, not a multi-tenant SaaS.

- Default listen address is `127.0.0.1:8080`.
- Login is a shared token (`AO_WEB_LOGIN_TOKEN`), then an HMAC session cookie.
- Host and Origin are checked before cookie login, logout, `/mux`, and unsafe methods.
- Browser `Cookie`, `Authorization`, `Origin`, and `Referer` are stripped before the request is forwarded to the AO daemon.
- API forwarding is an allowlist. `computer-use` and `approvals` routes are rejected.

Binding to a non-loopback address, skipping `AO_WEB_PUBLIC_URL`, or putting this in front of the public internet is out of the current threat model.

## Token rotation

Restart after changing `AO_WEB_LOGIN_TOKEN`. Existing cookies still work until `AO_WEB_SESSION_TTL` (default 12h) unless you also change `AO_WEB_SESSION_SECRET`. If that secret is unset, every restart already issues a new key and drops old cookies.
