#!/usr/bin/env python3
"""Manage the current user's Ryoku native host for one browser at a time."""

import argparse
from collections import namedtuple
import hashlib
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile
import zipfile


Browser = namedtuple("Browser", "name profile bins page")
GECKO_PAGE = "about:debugging#/runtime/this-firefox"
BROWSERS = {
    "chromium": Browser("Chromium", "chromium", ("chromium", "chromium-browser"), "chrome://extensions/"),
    "google-chrome": Browser("Google Chrome", "google-chrome", ("google-chrome-stable", "google-chrome"), "chrome://extensions/"),
    "brave": Browser("Brave", "BraveSoftware/Brave-Browser", ("brave", "brave-browser"), "brave://extensions/"),
    "microsoft-edge": Browser("Microsoft Edge", "microsoft-edge", ("microsoft-edge-stable", "microsoft-edge"), "edge://extensions/"),
    "vivaldi": Browser("Vivaldi", "vivaldi", ("vivaldi", "vivaldi-stable"), "vivaldi://extensions/"),
    "firefox": Browser("Firefox", "mozilla/firefox", ("firefox", "firefox-esr"), GECKO_PAGE),
    "zen": Browser("Zen", "zen", ("zen", "zen-browser", "zen-bin"), GECKO_PAGE),
    "librewolf": Browser("LibreWolf", "librewolf", ("librewolf",), GECKO_PAGE),
}
HEADER = b"#!/bin/sh\n# Managed by Oni Helper\n"
ID = "anelliohcjmclnbdmacmnnbjoogpifaa"
GECKO_ID = "ryoku-theme@ryoku.arch"
BINARY = Path.home() / ".local/bin/oni-helper"
DIST = Path.home() / ".local/share/oni-helper/browser/dist"
CRX = Path("/usr/share/ryoku/browser/ryoku-theme.crx")
# The palette-only build also uses this extension ID and version. Pin the
# helper-enabled archive verified with browser/crx3 -verify and its src files.
CRX_SHA256 = "c8ec3783a9c3e75471fea897eed26d15d2c30914a2a8bb89b53e0f00c8d8d4a1"
IMAGE_CRX = DIST.parent / "ryoku-1.2.0.crx"
IMAGE_SHA256 = "9bba3b16042f2ee300974c70506f5377d68a542276ab198f9ae4fec7b12967a8"
# Prefer the signed image menu build. Existing desktop installations can
# still offer the earlier selection helper until their package is updated.
PACKAGES = [(CRX, 0, "1.2.0", IMAGE_SHA256), (IMAGE_CRX, os.getuid(), "1.2.0", IMAGE_SHA256),
            (CRX, 0, "1.1.0", CRX_SHA256)]
HELPER_FILES = ("manifest.json", "src/helper-core.js", "src/helper.js", "src/background.js")
BUNDLE = HELPER_FILES + ("src/content.js", "src/popup.html", "src/popup.js")


def config():
    path = Path(os.environ.get("XDG_CONFIG_HOME") or Path.home() / ".config")
    if not path.is_absolute():
        raise SystemExit("XDG_CONFIG_HOME must be absolute")
    return path


def gecko(browser):
    return BROWSERS[browser].page == GECKO_PAGE


def native_dir(browser):
    if gecko(browser):
        return Path.home() / ".mozilla/native-messaging-hosts"
    return config() / BROWSERS[browser].profile / "NativeMessagingHosts"


def write(path, data, mode):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
        tmp.write(data)
    try:
        os.chmod(tmp.name, mode)
        os.replace(tmp.name, path)
    finally:
        Path(tmp.name).unlink(missing_ok=True)


def host_data(browser):
    doc = {
        "name": "ryoku_theme",
        "description": "Ryoku palette and Oni Helper",
        "type": "stdio",
        "path": str(native_dir(browser) / "oni-helper-browser-host"),
    }
    if gecko(browser):
        doc["allowed_extensions"] = [GECKO_ID]
    else:
        doc["allowed_origins"] = [f"chrome-extension://{ID}/"]
    return (json.dumps(doc, indent=2) + "\n").encode()


def command(binary):
    return HEADER + f'exec {shlex.quote(str(binary))} browser-host "$@"\n'.encode()


def executable(path):
    return path and path.is_absolute() and path.is_file() and os.access(path, os.X_OK)


def matches(path, data):
    return not path.is_symlink() and path.is_file() and path.read_bytes() == data


def managed_launcher(path):
    # The original CLI accepts any absolute binary, including one that moved.
    data = path.read_bytes()
    try:
        args = shlex.split(data.removeprefix(HEADER).decode())
    except ValueError:
        return False
    return len(args) == 4 and Path(args[1]).is_absolute() and data == command(args[1])


def register(action, browser, binary, legacy=False):
    root = native_dir(browser)
    manifest = root / "ryoku_theme.json"
    backup = root / ".ryoku_theme.before-oni-helper"
    launcher = root / "oni-helper-browser-host"
    expected = host_data(browser)
    if root.is_symlink() or root.parent.is_symlink():
        raise SystemExit(f"Refusing to change a linked directory at {root}")
    for path in (manifest, backup, launcher):
        if path.is_symlink() or (path.exists() and not path.is_file()):
            raise SystemExit(f"Refusing to replace {path}")

    ours = matches(manifest, expected)
    if launcher.exists():
        valid = managed_launcher(launcher) if legacy else matches(launcher, command(binary))
        if not valid:
            raise SystemExit(f"Different or edited launcher at {launcher}")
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
        return f"Removed the Oni Helper registration for {browser}"

    if not executable(binary):
        raise SystemExit("Supply the absolute path to the installed oni-helper executable")
    root.mkdir(parents=True, exist_ok=True, mode=0o700)
    if not ours and manifest.exists():
        # Keep the previous file and its permissions untouched across updates.
        os.link(manifest, backup)
    try:
        write(launcher, command(binary), 0o700)
        if not ours:
            write(manifest, expected, 0o600)
    except OSError:
        if not ours:
            launcher.unlink(missing_ok=True)
            backup.unlink(missing_ok=True)
        raise
    return f"Registered Oni Helper in {manifest}"


def external_record(path, version):
    return {"external_crx": str(path), "external_version": version}


def known_crx():
    for path, owner, version, digest in PACKAGES:
        try:
            info = path.stat()
            if (not path.is_symlink() and path.is_file() and info.st_uid == owner and not info.st_mode & 0o022
                    and hashlib.sha256(path.read_bytes()).hexdigest() == digest):
                return external_record(path, version)
        except OSError:
            continue
    return None


def external_files():
    folder = config() / "chromium/External Extensions"
    return folder / f"{ID}.json", folder / ".oni-helper-external"


def external_status():
    path, marker = external_files()
    package = known_crx()
    if not package or path.is_symlink() or path.parent.is_symlink() or path.parent.parent.is_symlink():
        return False, False
    if not path.exists():
        return not marker.exists() and not marker.is_symlink(), False
    try:
        pending = path.is_file() and json.loads(path.read_bytes()) == package
        return pending, pending
    except (ValueError, OSError):
        return False, False


def remove_external():
    path, marker = external_files()
    if path.parent.is_symlink() or path.parent.parent.is_symlink():
        return
    if not any(matches(marker, (json.dumps(external_record(file, version)) + "\n").encode())
               for file, _, version, _ in PACKAGES):
        return
    # A desktop installer may have replaced the record with an identical one.
    if not path.is_symlink() and path.exists() and marker.samefile(path):
        path.unlink()
    marker.unlink()


def install(browser, row):
    if not row["automatic"] or row["installed"]:
        register("install", browser, BINARY)
        return
    path, marker = external_files()
    package = known_crx()
    if not package:
        raise SystemExit("The signed extension changed during setup. Try again.")
    path.parent.mkdir(parents=True, exist_ok=True)
    with marker.open("x") as stream:
        stream.write(json.dumps(package) + "\n")
    try:
        os.link(marker, path)
        register("install", browser, BINARY)
    except (OSError, SystemExit):
        remove_external()
        raise


def cleanup():
    # A source checkout may have a separate registration for its own binary.
    for browser in BROWSERS:
        root = native_dir(browser)
        if matches(root / "oni-helper-browser-host", command(BINARY)):
            register("remove", browser, BINARY)
    remove_external()


def find_binary(browser):
    for name in BROWSERS[browser].bins:
        if path := shutil.which(name):
            return path


def has_extension(browser, profiles):
    for profile in profiles:
        if gecko(browser):
            for xpi in profile.glob(f"*/extensions/{GECKO_ID}.xpi"):
                try:
                    with zipfile.ZipFile(xpi) as archive:
                        if all(name in archive.namelist() for name in HELPER_FILES):
                            return True
                except (OSError, zipfile.BadZipFile):
                    continue
        else:
            for folder in profile.glob(f"*/Extensions/{ID}/*"):
                if all((folder / name).is_file() for name in HELPER_FILES):
                    return True
    return False


def status(browser):
    info = BROWSERS[browser]
    profiles = [config() / info.profile]
    family = "firefox" if gecko(browser) else "chromium"
    path = DIST / family
    if gecko(browser):
        profiles.append(Path.home() / ("." + info.profile))
        path /= "manifest.json"
    root = native_dir(browser)
    launcher = root / "oni-helper-browser-host"
    registered = (executable(BINARY) and executable(launcher) and matches(launcher, command(BINARY))
                  and matches(root / "ryoku_theme.json", host_data(browser)))
    automatic, external = external_status() if browser == "chromium" else (False, False)
    installed = has_extension(browser, profiles)
    return dict(id=browser, name=info.name, family=family, page=info.page, path=str(path),
                available=bool(find_binary(browser)) or any(p.is_dir() for p in profiles),
                registered=registered, installed=installed or external,
                pending=external and not installed, automatic=automatic)


def open_manager(browser):
    binary = find_binary(browser)
    if not binary:
        raise SystemExit(f"Could not find the {BROWSERS[browser].name} executable.")
    child = subprocess.Popen([binary, BROWSERS[browser].page], start_new_session=True,
                             stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        if child.wait(timeout=0.25):
            raise SystemExit("The browser could not open its extensions page.")
    except subprocess.TimeoutExpired:
        pass


def hub(args):
    try:
        message = ""
        for family in ("chromium", "firefox"):
            if not all((DIST / family / name).is_file() for name in BUNDLE):
                raise SystemExit("Reinstall Oni Helper to restore the browser extension files.")
        if args != ["list"]:
            if len(args) != 2 or args[0] not in ("install", "remove", "open") or args[1] not in BROWSERS:
                raise SystemExit("Choose a supported browser and action.")
            action, browser = args
            if action == "open":
                open_manager(browser)
            elif action == "install":
                row = status(browser)
                install(browser, row)
                if row["pending"] or (row["automatic"] and not row["installed"]):
                    message = "Restart Chromium and confirm the Ryoku extension."
                elif row["installed"]:
                    message = "Reload the Ryoku extension or restart the browser."
                elif gecko(browser):
                    message = "Choose Load Temporary Add-on and select manifest.json."
                else:
                    message = "Enable Developer mode and choose Load unpacked."
            else:
                register("remove", browser, BINARY)
                if browser == "chromium":
                    remove_external()
                message = "Restart the browser to finish disconnecting. Remove the extension in the browser if you no longer need it."
            if action != "open" and gecko(browser):
                message += " Firefox, Zen and LibreWolf share this connection."
        rows = sorted(map(status, BROWSERS), key=lambda item: not item["available"])
        print(json.dumps(dict(browsers=rows, message=message)))
    except (SystemExit, OSError) as error:
        message = str(error) if isinstance(error, SystemExit) else "Could not access the browser files or executable."
        print(json.dumps(dict(browsers=[], message=message)))
        raise SystemExit(message)


if __name__ == "__main__":
    if sys.argv[1:2] == ["hub"]:
        hub(sys.argv[2:])
        sys.exit(0)
    if sys.argv[1:] == ["cleanup"]:
        cleanup()
        sys.exit(0)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("install", "remove"))
    parser.add_argument("binary", type=Path, nargs="?")
    parser.add_argument("--browser", default="chromium", choices=BROWSERS)
    args = parser.parse_args()
    result = register(args.action, args.browser, args.binary, legacy=True)
    if result:
        print(result)
