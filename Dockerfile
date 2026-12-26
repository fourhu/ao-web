# syntax=docker/dockerfile:1.7
# OpenShell linux/amd64 image for ao-web + headless AO pinned to the renderer revision.
# docker build/run is expected NOT RUN on the current host (no Docker engine).
# Target: linux/amd64. Do not copy Electron.
#
# node:*-bookworm-slim /bin/sh is dash (no `set -euo pipefail`). Stages that
# need bash pipefail set SHELL to /bin/bash after installing bash.

ARG NODE_IMAGE=node:24-bookworm-slim
ARG GO_IMAGE=golang:1.26.11-bookworm
ARG DEBIAN_IMAGE=debian:bookworm-slim

FROM ${NODE_IMAGE} AS frontend
WORKDIR /src
RUN apt-get update \
  && apt-get install -y --no-install-recommends git ca-certificates bash \
  && rm -rf /var/lib/apt/lists/*
COPY official-renderer-v0159/frontend/package.json official-renderer-v0159/frontend/package-lock.json official-renderer-v0159/frontend/
COPY official-renderer-v0159/packages official-renderer-v0159/packages
COPY official-renderer-v0159/backend official-renderer-v0159/backend
COPY official-renderer-v0159/UPSTREAM-COMMIT.txt official-renderer-v0159/UPSTREAM-COMMIT.txt
COPY official-renderer-v0159/frontend official-renderer-v0159/frontend
COPY scripts/build-official-frontend.sh scripts/build-official-frontend.sh
RUN mkdir -p internal/web/ui \
  && VITE_AO_WEB_VISIBLE_AGENTS=pi,opencode bash scripts/build-official-frontend.sh

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS gobuild
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd cmd
COPY internal internal
COPY --from=frontend /src/internal/web/ui internal/web/ui
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/ao-web ./cmd/ao-web

FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm AS daemon
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY official-renderer-v0159/UPSTREAM-COMMIT.txt official-renderer-v0159/
COPY scripts/build-synced-daemon.sh scripts/
RUN bin=$(CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} bash scripts/build-synced-daemon.sh) \
  && cp "$bin/ao" /out-ao

# Keep the checksummed distribution only for its bundled tmux.
FROM ${DEBIAN_IMAGE} AS ao-extract
RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates curl dpkg binutils bash \
  && rm -rf /var/lib/apt/lists/*
COPY deploy/openshell/versions.lock /src/deploy/openshell/versions.lock
COPY scripts/extract-ao-linux-daemon.sh /src/scripts/extract-ao-linux-daemon.sh
WORKDIR /src
RUN chmod +x scripts/extract-ao-linux-daemon.sh \
  && bash scripts/extract-ao-linux-daemon.sh /out/ao

FROM ${NODE_IMAGE} AS tools
WORKDIR /opt/ao-web/tools
RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates curl unzip bash \
  && rm -rf /var/lib/apt/lists/*
SHELL ["/bin/bash", "-c"]
COPY deploy/openshell/versions.lock /tmp/versions.lock
COPY deploy/openshell/npm-tools/package.json /opt/ao-web/tools/package.json
# Official npm registry only. Versions are pinned in package.json + versions.lock.
RUN npm install --ignore-scripts --omit=dev
COPY scripts/pi-acp/package*.json /opt/ao-web/adapter/
RUN npm ci --prefix /opt/ao-web/adapter --ignore-scripts --omit=dev
COPY official-renderer-v0159/frontend/acp-runtime /opt/ao/resources/acp-runtime
RUN npm ci --prefix /opt/ao/resources/acp-runtime --ignore-scripts --omit=dev
# OpenCode CLI (not desktop Electron).
RUN set -euo pipefail; \
  . /tmp/versions.lock; \
  curl -fsSL "$OPENCODE_LINUX_X64_URL" -o /tmp/opencode.tgz; \
  echo "$OPENCODE_LINUX_X64_SHA256  /tmp/opencode.tgz" | sha256sum -c -; \
  mkdir -p /opt/opencode; \
  tar -xzf /tmp/opencode.tgz -C /opt/opencode; \
  bin="$(find /opt/opencode -type f -name opencode | head -n 1)"; \
  test -n "$bin"; \
  install -m 0755 "$bin" /usr/local/bin/opencode
# Bun runtime for Pi Chat; packaging does not fix known Bun TLS / Playwright limits.
RUN set -euo pipefail; \
  . /tmp/versions.lock; \
  curl -fsSL "$BUN_LINUX_X64_URL" -o /tmp/bun.zip; \
  echo "$BUN_LINUX_X64_SHA256  /tmp/bun.zip" | sha256sum -c -; \
  unzip -q /tmp/bun.zip -d /tmp/bun; \
  bin="$(find /tmp/bun -type f -name bun | head -n 1)"; \
  test -n "$bin"; \
  install -m 0755 "$bin" /usr/local/bin/bun

FROM ${NODE_IMAGE} AS runtime
USER root
RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates git tini bash python3 \
  && rm -rf /var/lib/apt/lists/* \
  && groupadd --system --gid 10001 ao \
  && useradd --system --uid 10001 --gid ao --home-dir /home/ao --create-home ao
COPY --from=daemon /out-ao /opt/ao/resources/daemon/ao
COPY --from=tools /opt/ao/resources/acp-runtime /opt/ao/resources/acp-runtime
COPY --from=tools /opt/ao-web/adapter /opt/ao-web/adapter
COPY --from=ao-extract /out/ao/tmux /opt/ao/resources/tmux
COPY --from=gobuild /out/ao-web /usr/local/bin/ao-web
COPY --from=tools /usr/local/bin/opencode /usr/local/bin/opencode
COPY --from=tools /usr/local/bin/bun /usr/local/bin/bun
COPY --from=tools /opt/ao-web/tools /opt/ao-web/tools
COPY deploy/openshell/entrypoint.sh /usr/local/bin/ao-web-entrypoint
COPY scripts/run-daemon.sh /usr/local/bin/ao-web-daemon
COPY scripts/refuse-mobile-pairings.py /usr/local/bin/ao-web-refuse-mobile-pairings
ENV AO_WEB_MOBILE_PAIRING_CHECKER=/usr/local/bin/ao-web-refuse-mobile-pairings
COPY scripts/ao-web-project-trust.ts /usr/local/bin/ao-web-project-trust.ts
COPY deploy/openshell/provider-azure-devops.example.yaml /usr/lib/ao-web/provider-azure-devops.example.yaml
COPY deploy/openshell/versions.lock /usr/lib/ao-web/versions.lock
COPY deploy/openshell/licenses /usr/share/doc/ao-web/licenses
COPY deploy/openshell/GO-TOOLCHAIN.md /usr/share/doc/ao-web/GO-TOOLCHAIN.md
RUN chmod 0755 /usr/local/bin/ao-web /usr/local/bin/ao-web-entrypoint /usr/local/bin/ao-web-daemon \
      /usr/local/bin/ao-web-refuse-mobile-pairings \
      /opt/ao/resources/daemon/ao /opt/ao/resources/tmux/bin/tmux \
  && ln -sf /opt/ao/resources/daemon/ao /usr/local/bin/ao \
  && ln -sf /opt/ao/resources/tmux/bin/tmux /usr/local/bin/tmux \
  && ln -sf /opt/ao-web/tools/node_modules/.bin/pi /usr/local/bin/pi \
  && ln -sf /opt/ao-web/adapter/node_modules/.bin/pi-acp /usr/local/bin/pi-acp \
  && ln -sf /opt/ao-web/tools/node_modules/.bin/mcp-server-azuredevops /usr/local/bin/mcp-server-azuredevops \
  && mkdir -p /var/lib/ao /home/ao/.pi/agent /home/ao/.config/opencode \
  && chown -R ao:ao /var/lib/ao /home/ao /opt/ao /opt/ao-web \
  && if find /opt/ao \( -iname '*electron*' -o -iname 'chrome-sandbox' \) | grep -q .; then echo 'electron leaked' >&2; exit 1; fi
# Web must bind 0.0.0.0:8080 so docker -p and OpenShell port-forward work.
# Host/Origin still require loopback or AO_WEB_PUBLIC_URL; AO stays on 127.0.0.1:3001.
ENV PATH="/opt/ao/resources/daemon:/opt/ao/resources/tmux/bin:/opt/ao-web/tools/node_modules/.bin:/usr/local/bin:${PATH}" \
    AO_DATA_DIR=/var/lib/ao \
    AO_PORT=3001 \
    AO_WEB_LISTEN=0.0.0.0:8080 \
    AO_WEB_AO_URL=http://127.0.0.1:3001 \
    DO_NOT_TRACK=1 \
    AO_TELEMETRY_REMOTE=off \
    HOME=/home/ao \
    NPM_CONFIG_UPDATE_NOTIFIER=false
USER ao
WORKDIR /home/ao
EXPOSE 8080
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/ao-web-entrypoint"]
