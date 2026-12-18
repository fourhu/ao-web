#!/usr/bin/env bash
set -euo pipefail

# Use a loopback destination because an empty control-plane URL enables the
# upstream default. This also covers account-linked host address refreshes.
export AO_CLOUD_CONTROL_PLANE_URL=http://127.0.0.1:1
export AO_CLOUD_OFFERING=off
export DO_NOT_TRACK=1
export AO_TELEMETRY_REMOTE=off
export AO_TELEMETRY_EVENTS=off
export AO_SENTRY_DSN=

if [[ "${1:-}" == serve ]]; then
  exec ao "$@"
fi

exec ao daemon "$@"
