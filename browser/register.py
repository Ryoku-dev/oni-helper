#!/usr/bin/env python3
"""Manage the current user's Ryoku native host for one browser at a time."""

import argparse
import json
import os
from pathlib import Path
import shlex
import tempfile


PROFILES = {
    "chromium": "chromium",
    "google-chrome": "google-chrome",
    "brave": "BraveSoftware/Brave-Browser",
    "vivaldi": "vivaldi",
    "microsoft-edge": "microsoft-edge",
    "firefox": None,
}
HEADER = b"#!/bin/sh\n# Managed by Oni Helper\n"
ID = "anelliohcjmclnbdmacmnnbjoogpifaa"


def native_dir(browser):
    if browser == "firefox":
        return Path.home() / ".mozilla/native-messaging-hosts"
    config = Path(os.environ.get("XDG_CONFIG_HOME") or Path.home() / ".config")
    if not config.is_absolute():
        raise SystemExit("XDG_CONFIG_HOME must be absolute")
    return config / PROFILES[browser] / "NativeMessagingHosts"


def write(path, data, mode):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
        tmp.write(data)
    try:
        os.chmod(tmp.name, mode)
        os.replace(tmp.name, path)
    finally:
        Path(tmp.name).unlink(missing_ok=True)


def register(action, browser, binary):
    root = native_dir(browser)
    manifest = root / "ryoku_theme.json"
    backup = root / ".ryoku_theme.before-oni-helper"
    launcher = root / "oni-helper-browser-host"
    doc = {
        "name": "ryoku_theme",
        "description": "Ryoku palette and Oni Helper",
        "type": "stdio",
        "path": str(launcher),
    }
    if browser == "firefox":
        doc["allowed_extensions"] = ["ryoku-theme@ryoku.arch"]
    else:
        doc["allowed_origins"] = [f"chrome-extension://{ID}/"]
    expected = (json.dumps(doc, indent=2) + "\n").encode()
    for path in (manifest, backup, launcher):
        if path.is_symlink() or (path.exists() and not path.is_file()):
            raise SystemExit(f"Refusing to replace {path}")

    ours = manifest.exists() and manifest.read_bytes() == expected
    if launcher.exists() and not launcher.read_bytes().startswith(HEADER):
        raise SystemExit(f"Unexpected launcher at {launcher}")
    if not ours and (launcher.exists() or backup.exists()):
        raise SystemExit(f"Host registration changed. Inspect {root} before continuing.")

    if action == "remove":
        if not ours:
            return
        if backup.exists():
            backup.replace(manifest)
        else:
            manifest.unlink()
        launcher.unlink(missing_ok=True)
        print(f"Removed the Oni Helper registration for {browser}")
        return

    if not binary or not binary.is_absolute() or not binary.is_file() or not os.access(binary, os.X_OK):
        raise SystemExit("Supply the absolute path to the installed oni-helper executable")
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    command = f'exec {shlex.quote(str(binary))} browser-host "$@"\n'
    if not ours and manifest.exists():
        # Keep the previous file and its permissions untouched across updates.
        os.link(manifest, backup)
    try:
        write(launcher, HEADER + command.encode(), 0o700)
        if not ours:
            write(manifest, expected, 0o600)
    except OSError:
        if not ours:
            launcher.unlink(missing_ok=True)
            backup.unlink(missing_ok=True)
        raise
    print(f"Registered Oni Helper in {manifest}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("install", "remove"))
    parser.add_argument("binary", type=Path, nargs="?")
    parser.add_argument("--browser", default="chromium", choices=PROFILES)
    args = parser.parse_args()
    register(args.action, args.browser, args.binary)
