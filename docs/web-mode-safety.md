# ao-web mode safety

The foreground and `serve` modes in `scripts/run-daemon.sh`, and the OpenShell container entrypoint, check the effective `AO_DATA_DIR` before starting the bundled daemon. The default is `~/.ao/data` for the local script and `/var/lib/ao` in the container. If `mobile/push-devices.json` contains registered devices, startup stops without changing the file. Use a separate data directory or unpair devices in the supported mobile UI before reusing the directory.

This guard applies only to these ao-web launch wrappers. Starting an independent daemon with `ao serve`, invoking `go run ./cmd/ao-web` against an externally started daemon, or embedding the web server in another process is outside their control; those setups must independently ensure that the daemon data directory has no mobile pairings.

For a TLS-terminating reverse proxy, set `AO_WEB_PUBLIC_URL` to the exact external `http://` or `https://` origin, including a non-default port when present. The web server compares the request Host to that configured host and does not trust forwarded headers. Container listeners default to `0.0.0.0:8080`; host port mappings can use any port because browser same-origin validation uses the public Host and origin.
