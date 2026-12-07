# Go version evidence

This round does not change `go.mod`. It stays at `go 1.26` as in `fad5fac`.

## What the base actually declared

Commit `d84ff1d` (`go.mod`) had `go 1.27.4` and no `require` directives. The BFF is stdlib-only. `1.27.4` matches a toolchain line more than a language feature: nothing in `cmd/ao-web` or `internal/web` needs Go 1.27.

## Language floor from this module's APIs

| API | Package | Added in |
| --- | --- | --- |
| `http.FileServerFS` | `internal/web/ui.go` | Go 1.22 |

No uses of `log/slog`, `slices`, `maps`, `cmp`, `unique`, `iter`, or `WaitGroup.Go` in `cmd/` or `internal/web`. Embed (`//go:embed`) is Go 1.16.

So the code would compile on Go 1.22+. That is the language floor, not the tested version.

## What we actually test

Local toolchain here is `go1.26.0`. CI pins `go-version: "1.26.x"` with `GOTOOLCHAIN: local` to match the current `go.mod`.

## Docker image pin

`Dockerfile` `ARG GO_IMAGE=golang:1.26.11-bookworm` (Docker Hub tag exists for linux/amd64). Same language as `go.mod` (`go 1.26`) and CI `go-version: "1.26.x"`. Local docker build/run remains NOT RUN until an engine is available; the GitHub `image` job is a definition, not a completed local run.
