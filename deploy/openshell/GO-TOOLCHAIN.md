# Go toolchain (IMG-01)

## Paired AO daemon

The Web module and its image stage retain the Go 1.26 pins. A separate daemon stage uses Go 1.27.5 as required by the pinned upstream `backend/go.mod` and `go.work`. The upstream revision comes from `official-renderer-v0159/UPSTREAM-COMMIT.txt`. The distribution in versions.lock now supplies tmux only.

## Previous local test (do not rewrite history)

On 2026-12-07 this worktree ran `go test ./internal/web` with **37 passing** tests using:

- `go version go1.27.4 darwin/arm64`
- `go.mod` at that time: `go 1.27.4` (base `d84ff1d`)

That result is not a Docker image proof. `golang:1.27.4-bookworm` exists on Docker Hub, but GH-01 pinned the module language and CI to **Go 1.26**.

## Coordinated pin (this round)

| Surface | Value | Evidence |
| --- | --- | --- |
| `go.mod` language | `go 1.26` | Matches GH-01 (`ao-web-12` `docs/GO-VERSION.md`: language floor 1.22, CI `1.26.x`) |
| Docker `GO_IMAGE` | `golang:1.26.11-bookworm` | Docker Hub tag `1.26.11-bookworm` last_updated 2026-11-24T19:23:04Z, linux/amd64 and linux/arm64 present. Rolling `1.26-bookworm` also exists; the patch tag is the fixed download. |
| This-round local retest | `go1.26.0 darwin/arm64`, `GOTOOLCHAIN=local` | `go test ./internal/web` 41 passed; `go test -race` ok; `go vet ./...` ok; `go build ./cmd/ao-web` ok |

Do not bump `go.mod` to the host compiler version. Future tests should name the toolchain in the log (`go env GOVERSION GOTOOLCHAIN`).
