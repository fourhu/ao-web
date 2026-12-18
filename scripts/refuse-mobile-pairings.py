#!/usr/bin/env python3
"""Fail closed when an ao-web wrapper is pointed at a paired mobile registry."""
import json
import os
from pathlib import Path
import sys


def main() -> int:
    # Match Go filepath.Abs: normalize relative paths against cwd, but never
    # perform shell-style tilde expansion.
    data_dir = Path(os.path.abspath(sys.argv[1]))
    mobile_dir = data_dir / "mobile"

    def load_object(name: str):
        path = mobile_dir / name
        try:
            raw = path.read_text(encoding="utf-8")
        except FileNotFoundError:
            return None
        except OSError:
            raise RuntimeError("Cannot safely inspect mobile state") from None
        try:
            value = json.loads(raw)
        except (ValueError, TypeError):
            raise RuntimeError("Mobile state is malformed") from None
        if not isinstance(value, dict):
            raise RuntimeError("Mobile state has an unknown shape")
        return value

    try:
        config = load_object("config.json")
        if config is not None and (
            any(config.get(key) is True for key in ("enabled", "securePairing", "serveCleanupPending", "useTailscale"))
            or (isinstance(config.get("servePort"), int) and config["servePort"] > 0)
        ):
            raise RuntimeError("Mobile listener or tunnel is configured active")
        for name, keys in (("access-devices.json", ("id", "tokenHash")), ("push-devices.json", ("installId", "token"))):
            registry = load_object(name)
            if registry is None:
                continue
            rows = registry.get("devices", [])
            if not isinstance(rows, list):
                raise RuntimeError("Mobile device registry has an unknown shape")
            # Inspect structure only; never read or print credential values.
            if any(isinstance(row, dict) and any(key in row for key in keys) for row in rows):
                raise RuntimeError("Registered mobile devices are present")
    except RuntimeError as error:
        print(f"{error}; refusing ao-web daemon startup. Keep the original data unchanged and use a separate AO_DATA_DIR, or unpair devices through the supported mobile UI first.", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
