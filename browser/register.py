#!/usr/bin/env python3
"""Manage the current user's Ryoku native host for one browser at a time."""

import argparse
import hashlib
import json
import os
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
import zipfile
from collections import namedtuple
from pathlib import Path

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
BUNDLES = DIST.parent / "packages"
VERSION = "1.3.0"
BUNDLED_CRX = BUNDLES / f"ryoku-{VERSION}.crx"
XPI = BUNDLES / f"ryoku-{VERSION}.xpi"
BUNDLED_SHA256 = "77c567eb328b3cc825c7341a22d115547dcffa3abbbb4435f67a79e8faa46022"
XPI_SHA256 = "35a91b9e875d68879824d8befb700f1563fdb6a1959dd60c50359c89c995d19a"
IMAGE_CRX = DIST.parent / "ryoku-1.2.0.crx"
IMAGE_SHA256 = "9bba3b16042f2ee300974c70506f5377d68a542276ab198f9ae4fec7b12967a8"
# Earlier verified builds are upgrade sources for existing users.
PACKAGES = [(BUNDLED_CRX, os.getuid(), VERSION, BUNDLED_SHA256),
            (CRX, 0, "1.2.0", IMAGE_SHA256), (IMAGE_CRX, os.getuid(), "1.2.0", IMAGE_SHA256),
            (CRX, 0, "1.1.0", CRX_SHA256)]
HELPER_FILES = ("manifest.json", "src/helper-core.js", "src/helper.js", "src/background.js")
BUNDLE = HELPER_FILES + ("src/content.js", "src/popup.html", "src/popup.js", "src/popup.css",
                         "src/ryoku-32.png", "src/ryoku-48.png", "src/ryoku-128.png")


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
    doc: dict[str, str | list[str]] = {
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


def verified(path, owner, digest):
    try:
        info = path.stat()
        return (not path.is_symlink() and not path.parent.is_symlink() and path.is_file()
                and info.st_uid == owner and not info.st_mode & 0o022
                and hashlib.sha256(path.read_bytes()).hexdigest() == digest)
    except OSError:
        return False


def known_crx():
    for path, owner, version, digest in PACKAGES:
        if verified(path, owner, digest):
            return external_record(path, version)


def known_xpi():
    return verified(XPI, os.getuid(), XPI_SHA256)


def external_files():
    folder = config() / "chromium/External Extensions"
    return folder / f"{ID}.json", folder / ".oni-helper-external"


def managed_external(marker):
    if marker.is_symlink() or not marker.is_file():
        return False
    try:
        data = marker.read_bytes()
        version = json.loads(data).get("external_version")
        records = [(file, v) for file, _, v, _ in PACKAGES]
        # An upgrade may have already deleted the old bundled CRX. Trust the
        # exact marker format and path, not the presence of an old package.
        if (isinstance(version, str) and re.fullmatch(r"[0-9]+(?:\.[0-9]+){0,3}", version)
                and marker.stat().st_uid == os.getuid()):
            records.append((BUNDLES / f"ryoku-{version}.crx", version))
        return any(data == (json.dumps(external_record(file, v)) + "\n").encode() for file, v in records)
    except (AttributeError, ValueError, OSError):
        return False


def external_status():
    path, marker = external_files()
    package = known_crx()
    if not package or any(p.is_symlink() for p in (path, marker, path.parent, path.parent.parent)):
        return False, False
    if not path.exists():
        return not marker.exists(), False
    try:
        if not path.is_file():
            return False, False
        record = json.loads(path.read_bytes())
        if record == package:
            return True, True
        previous = any(record == external_record(file, version) for file, _, version, _ in PACKAGES[1:])
        if marker.exists():
            previous = marker.samefile(path) and (previous or managed_external(marker))
        return previous and package["external_version"] == VERSION, False
    except (ValueError, OSError):
        return False, False


def remove_external():
    path, marker = external_files()
    backup = path.parent / ".ryoku-before-oni-helper"
    if path.parent.is_symlink() or path.parent.parent.is_symlink() or backup.is_symlink():
        return
    if not managed_external(marker):
        return
    if not path.is_symlink() and path.exists() and marker.samefile(path):
        if backup.is_file():
            backup.replace(path)
        else:
            path.unlink()
    marker.unlink()


def install_external():
    path, marker = external_files()
    backup = path.parent / ".ryoku-before-oni-helper"
    package = known_crx()
    if not package or external_status() != (True, False):
        raise SystemExit("The signed extension or registration changed during setup. Try again.")
    path.parent.mkdir(parents=True, exist_ok=True)
    # Keep our own record and its public name hard linked. A later edit or
    # replacement by another installer must survive cleanup.
    data = (json.dumps(package) + "\n").encode()
    if path.exists() and not marker.exists():
        os.link(path, backup)
    try:
        write(marker, data, 0o600)
        with tempfile.TemporaryDirectory(dir=path.parent) as tmp:
            new = Path(tmp) / path.name
            os.link(marker, new)
            new.replace(path)
    except OSError:
        marker.unlink(missing_ok=True)
        raise


def gecko_policy(browser):
    """Only manage a user-owned browser installation, never a profile or system policy."""
    binary = find_binary(browser)
    if not binary:
        return None
    root = Path(binary).resolve().parent
    path = root / "distribution/policies.json"
    if (not root.is_relative_to(Path.home().resolve()) or not (root / "application.ini").is_file()
            or any(p.is_symlink() or (p.exists() and (p.stat().st_uid != os.getuid() or not os.access(p, os.W_OK)))
                   for p in (root, path.parent, path))
            or (path.exists() and not path.is_file()) or (path.parent.exists() and not path.parent.is_dir())):
        return None
    try:
        data = json.loads(path.read_bytes()) if path.exists() else {}
        settings = data.setdefault("policies", {}).setdefault("ExtensionSettings", {})
        if not isinstance(settings, dict):
            return None
    except (OSError, AttributeError, ValueError):
        return None
    return path, data, settings


# What the root half answers about a system browser's Ryoku entry. A read that
# failed, timed out or came back unreadable is unknown: it is never "absent",
# because the entry may still be there and offer a file that has gone.
INSTALLED, ABSENT, UNKNOWN = "installed", "absent", "unknown"
# managed: Ryoku sets this browser up, because it belongs to the distribution.
# state: whether it holds a Ryoku entry, at any packaged version.
# current: the entry names the version this helper carries.
System = namedtuple("System", "managed state current")

# A system install or removal opens a polkit prompt that waits for a typed
# password. Cutting it short can leave the policy on disk while the caller is
# told nothing happened, so the verb is waited for and the answer comes from a
# status read afterwards. Both bounds stay under the callers that wait on this
# script: Ryoni gives a browser verb 100 s and the installer 120 s, the Hub 120 s.
SYSTEM_BOUND = 90
# One budget for every browser in a single uninstall, so two prompts cannot run
# past the caller and be killed with a password dialog still open.
CLEANUP_BOUND = 100
# One Connect or Disconnect shares the same kind of deadline: it is a read, a verb,
# a read and then the row list, which together used to add up past the 100 s Ryoni
# gives a browser call. A few seconds under it leaves room for the answer to land.
HUB_BOUND = 95
SYSTEM_READ = 5


def bound(until, seconds):
    """How long to wait, cut short by the deadline this run shares."""
    return seconds if until is None else max(0, min(seconds, until - time.monotonic()))


def system_status(browser, until=None):
    """Ask Ryoku what a system browser holds. A read that did not answer is
    unknown, so no caller may tell the person the browser is clear of it."""
    if (wait := bound(until, SYSTEM_READ)) <= 0:
        return System(False, UNKNOWN, False)
    # With no Ryoku command here there is no root half either, so nothing of ours
    # can be waiting in a system browser. A read that fails with the tool present
    # stays unknown.
    if shutil.which("ryoku") is None:
        return System(False, ABSENT, False)
    try:
        result = subprocess.run(["ryoku", "browser", "status", browser], capture_output=True, text=True,
                                timeout=wait, check=True)
        data = json.loads(result.stdout)
    except (OSError, subprocess.SubprocessError, ValueError, AttributeError):
        return System(False, UNKNOWN, False)
    if not data.get("available"):
        return System(False, ABSENT, False)
    # An older Ryoku answers without `held`; its `installed` is all it can say.
    held = data.get("held") is True or (data.get("installed") is True and not data.get("foreign"))
    return System(True, INSTALLED if held else ABSENT, data.get("installed") is True)


def system_gecko(browser, action="status", until=None):
    binary = find_binary(browser)
    if browser not in ("firefox", "zen") or not binary or Path(binary).resolve().is_relative_to(Path.home().resolve()):
        return System(False, ABSENT, False)
    if action != "status" and (wait := bound(until, SYSTEM_BOUND)) > 0:
        try:
            subprocess.run(["ryoku", "browser", action, browser], capture_output=True, text=True,
                           timeout=wait, check=True)
        except (OSError, subprocess.SubprocessError, ValueError):
            pass
    # Ryoku answers with the state it wrote; only the read is the truth here.
    return system_status(browser, until)


def gecko_entry():
    entry = {"installation_mode": "normal_installed", "install_url": XPI.as_uri()}
    # Released 1.3.0 installers only remove the exact entry they know.
    # The next version can set the toolbar placement in policy too.
    if VERSION != "1.3.0":
        entry["default_area"] = "navbar"
    return entry


def policy_marker(browser):
    return DIST.parent / (".policy-" + browser)


def saved_policy(marker, path):
    if marker.is_symlink() or not marker.is_file() or marker.stat().st_uid != os.getuid():
        return None
    try:
        data = json.loads(marker.read_bytes())
        entry = data.get("entry")
        if data.get("file") == str(path) and isinstance(entry, dict) and entry.get("installation_mode") == "normal_installed":
            return entry
    except (OSError, AttributeError, ValueError):
        pass
    return None


def owns_policy(browser, policy):
    path, _, settings = policy
    entry = settings.get(GECKO_ID)
    return isinstance(entry, dict) and entry == saved_policy(policy_marker(browser), path)


def gecko_status(browser):
    if not known_xpi() or not (policy := gecko_policy(browser)):
        return False, False
    _, _, settings = policy
    if GECKO_ID in settings:
        installed = settings[GECKO_ID] == gecko_entry()
        return installed or owns_policy(browser, policy), installed
    wildcard = settings.get("*", {})
    return isinstance(wildcard, dict) and wildcard.get("installation_mode") != "blocked", False


def change_policy(browser, remove=False, owned_only=False):
    marker = policy_marker(browser)
    policy = gecko_policy(browser)
    if policy is None:
        return
    path, data, settings = policy
    previous = saved_policy(marker, path)
    current = settings.get(GECKO_ID)
    if remove:
        if previous is None:
            return
        if current == previous:
            del settings[GECKO_ID]
            write(path, (json.dumps(data, indent=2) + "\n").encode(), path.stat().st_mode & 0o777)
        marker.unlink()
        return
    owned = previous is not None and current == previous
    if owned_only and (not owned or current == gecko_entry() or not known_xpi()):
        return
    stale = previous is not None and GECKO_ID not in settings
    if marker.is_symlink() or (marker.exists() and not (owned or stale)):
        raise SystemExit("Browser policy changed. Check the Ryoku extension in your browser.")
    if (GECKO_ID in settings and not owned) or gecko_status(browser) != (True, False):
        raise SystemExit("The browser policy or signed extension changed during setup. Try again.")
    entry = gecko_entry()
    record = json.dumps({"file": str(path), "entry": entry}, sort_keys=True).encode()
    old_record = marker.read_bytes() if owned or stale else None
    path.parent.mkdir(mode=0o755, exist_ok=True)
    settings[GECKO_ID] = entry
    mode = path.stat().st_mode & 0o777 if path.exists() else 0o644
    write(marker, record, 0o600)
    try:
        write(path, (json.dumps(data, indent=2) + "\n").encode(), mode)
    except OSError:
        if old_record is None:
            marker.unlink(missing_ok=True)
        else:
            write(marker, old_record, 0o600)
        raise


def install(browser, row, owned_only=False, until=None):
    if gecko(browser):
        register("install", browser, BINARY)
        # `signed` keeps the old reach of this call: with no add-on in this bundle
        # there is nothing for the root half to put in the browser, so a Connect must
        # not open a password prompt for it. The system read is for the removal.
        if row["signed"] and row["system"] and not row["installed"] and not owned_only \
                and not os.environ.get("ONI_HELPER_NO_SYSTEM_SETUP"):
            answer = system_gecko(browser, "install", until)
            state, current = answer.state, answer.current
            if current:
                pass
            elif state == UNKNOWN:
                # A prompt may still be open, so this says what is not known and
                # names the one control that finishes it.
                raise SystemExit(f"Ryoku did not answer whether {row['name']} holds the signed extension. "
                                 "Press Connect again and allow the administrator prompt.")
            else:
                raise SystemExit(f"Ryoku did not install the signed extension in {row['name']}. "
                                 "Press Connect again and allow the administrator prompt, or open the signed extension yourself.")
        elif row["automatic"] and gecko_status(browser) == (True, False):
            change_policy(browser, owned_only=owned_only)
    elif row["automatic"] and external_status() == (True, False):
        install_external()
        try:
            register("install", browser, BINARY)
        except (OSError, SystemExit):
            remove_external()
            raise
    else:
        register("install", browser, BINARY)


def leftover_note(browser, may, action):
    # One line per browser that still holds the policy, in both apps, each ending
    # with the one thing that finishes it.
    return (f"{BROWSERS[browser].name} " + ("may still hold" if may else "still holds") +
            " the Ryoku extension that Ryoku's system setup added. " + action)


def cleanup():
    # A source checkout may have a separate registration for its own binary.
    # Every browser shares one deadline, so the caller that waits on this always
    # outlives it and reads the state instead of killing a password prompt.
    left, until = [], time.monotonic() + CLEANUP_BOUND
    for browser in BROWSERS:
        if gecko(browser):
            change_policy(browser, remove=True)
            # Ask root whenever the read is not clear of us, unknown included: a
            # silence must not read as "nothing was left behind".
            if system_status(browser, until).state == ABSENT:
                continue
            after = system_gecko(browser, "remove", until).state
            if after != ABSENT:
                left.append((browser, after == UNKNOWN))
        root = native_dir(browser)
        if matches(root / "oni-helper-browser-host", command(BINARY)):
            register("remove", browser, BINARY)
    remove_external()
    for browser, may in left:
        # An unrecorded policy keeps force-offering an XPI that left with Ryoni.
        print(leftover_note(browser, may, f"Run ryoku browser remove {browser} to take it back."),
              file=sys.stderr)


# Sandboxed builds keep their profile and native-host lookup inside a Flatpak
# instance, which this account's registration does not reach.
FLATPAK = {"firefox": "org.mozilla.firefox", "zen": "app.zen_browser.zen",
           "librewolf": "io.gitlab.librewolf-community"}


def flatpak(browser):
    app = FLATPAK.get(browser)
    return bool(app) and (Path.home() / ".var/app" / app).is_dir()


def find_binary(browser):
    for name in BROWSERS[browser].bins:
        if path := shutil.which(name):
            return path


def has_extension(browser, profiles, required=None):
    for profile in profiles:
        if gecko(browser):
            for xpi in profile.glob(f"*/extensions/{GECKO_ID}.xpi"):
                try:
                    with zipfile.ZipFile(xpi) as archive:
                        if all(name in archive.namelist() for name in HELPER_FILES) and (
                                not required or json.loads(archive.read("manifest.json")).get("version") == required):
                            return True
                except (OSError, ValueError, AttributeError, zipfile.BadZipFile):
                    continue
        else:
            for folder in profile.glob(f"*/Extensions/{ID}/*"):
                if all((folder / name).is_file() for name in HELPER_FILES):
                    try:
                        if not required or json.loads((folder / "manifest.json").read_bytes()).get("version") == required:
                            return True
                    except (OSError, ValueError, AttributeError):
                        continue
    return False


def status(browser, until=None):
    info = BROWSERS[browser]
    profiles = [config() / info.profile]
    family = "firefox" if gecko(browser) else "chromium"
    path = DIST / family
    sandbox = flatpak(browser)
    if sandbox:
        profiles.append(Path.home() / ".var/app" / FLATPAK[browser])
    if gecko(browser):
        profiles.append(Path.home() / ("." + info.profile))
        path /= "manifest.json"
    root = native_dir(browser)
    launcher = root / "oni-helper-browser-host"
    registered = (executable(BINARY) and executable(launcher) and matches(launcher, command(BINARY))
                  and matches(root / "ryoku_theme.json", host_data(browser)))
    automatic, external = external_status() if browser == "chromium" else (False, False)
    signed = system = unknown = False
    if gecko(browser):
        signed = known_xpi()
        if signed:
            path = XPI
        automatic, external = gecko_status(browser)
        # The root half is read whatever this helper carries: Ryoni can be gone with
        # its add-on while the policy it added stays, and that is a row Disconnect
        # still has to finish rather than one to call clear.
        answer = system_gecko(browser, "status", until)
        state = answer.state
        system = answer.managed or state == UNKNOWN
        unknown = state == UNKNOWN
        # A read that did not answer still counts as Ryoku's browser: only the
        # privileged verb can say what it holds, so it is the row's one action.
        if system and not automatic and gecko_policy(browser) is None:
            external = answer.current
            automatic = True
    elif browser == "chromium":
        signed = known_crx() is not None
    required = VERSION if external and (gecko(browser) or (known_crx() or {}).get("external_version") == VERSION) else None
    installed = has_extension(browser, profiles, required)
    return {"id": browser, "name": info.name, "family": family, "page": info.page, "path": str(path),
            "available": bool(find_binary(browser)) or any(p.is_dir() for p in profiles),
            "registered": registered, "installed": installed or external,
            "reason": (f"{info.name} runs as a Flatpak, whose sandbox does not read this account's "
                       "extension registration. Oni connects the packaged or AUR build instead.")
                      if sandbox and not find_binary(browser) else "",
            "pending": external and not installed, "automatic": automatic, "signed": signed,
            "system": system, "unknown": unknown}


def open_manager(browser):
    binary = find_binary(browser)
    if not binary:
        raise SystemExit(f"Could not find the {BROWSERS[browser].name} executable.")
    page = BROWSERS[browser].page
    if gecko(browser) and known_xpi():
        page = "about:addons" if status(browser)["installed"] else XPI.as_uri()
    child = subprocess.Popen([binary, page], start_new_session=True,
                             stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        if child.wait(timeout=0.25):
            raise SystemExit("The browser could not open its extensions page.")
    except subprocess.TimeoutExpired:
        pass


def default_browser():
    try:
        desktop = subprocess.check_output(["xdg-settings", "get", "default-web-browser"],
                                          timeout=2, text=True, stderr=subprocess.DEVNULL).strip()
    except (OSError, subprocess.SubprocessError):
        return None
    for browser, info in BROWSERS.items():
        if desktop in {name + ".desktop" for name in (browser, *info.bins)}:
            return browser
    return {"app.zen_browser.zen.desktop": "zen", "org.mozilla.firefox.desktop": "firefox",
            "io.gitlab.librewolf-community.desktop": "librewolf"}.get(desktop)


def enabled():
    settings = config() / "oni-helper/settings.json"
    if not settings.exists():
        return True
    try:
        root = json.loads(settings.read_bytes())
        helper = root.get("helper", {})
        return root.get("on") is True and helper.get("on") is True and helper.get("browser", True) is True
    except (ValueError, AttributeError, OSError):
        return False


def disconnected(browser):
    # Gecko profiles share one native host. A disconnect must survive an
    # upgrade and an off/on cycle, even if the default changes within the family.
    return DIST.parent / (".disconnected-" + ("gecko" if gecko(browser) else browser))


def connect(browser, owned_only=False, until=None):
    row = status(browser, until)
    install(browser, row, owned_only=owned_only, until=until)
    path = disconnected(browser)
    if matches(path, b"disconnected\n"):
        path.unlink()
    row = status(browser, until)
    if row["pending"]:
        return (f"Restart {row['name']} to load Ryoku. " +
                (f"Then open the Ryoku menu in {row['name']} and turn on Help with selections."
                 if gecko(browser) else "Confirm the extension when prompted."))
    if row["installed"]:
        return (f"Open the Ryoku menu in {row['name']} and check Help with selections."
                if gecko(browser) else f"Reload Ryoku or restart {row['name']} to connect.")
    if gecko(browser):
        if row["signed"]:
            return f"Open the signed Ryoku extension in {row['name']} to approve it."
        return "Choose Load Temporary Add-on and select manifest.json."
    return "Enable Developer mode and choose Load unpacked."


def automatic_setup(default, until=None):
    selections_on = enabled()
    messages = []
    # Refresh existing connections even when another browser is now default.
    # Never launch a browser or set up an unused profile.
    for browser in BROWSERS:
        if not find_binary(browser) or disconnected(browser).exists():
            continue
        try:
            if not selections_on:
                if gecko(browser):
                    change_policy(browser, owned_only=True)
                continue
            if browser != default:
                managed = (browser == "chromium" and status(browser, until)["registered"]
                           or gecko(browser) and known_xpi() and (policy := gecko_policy(browser))
                           and owns_policy(browser, policy))
                if not managed:
                    continue
            root = native_dir(browser)
            manifest = root / "ryoku_theme.json"
            if manifest.exists() and not matches(manifest, host_data(browser)):
                try:
                    old = json.loads(manifest.read_bytes())
                    if old.get("name") != "ryoku_theme" or Path(old.get("path", "")).name != "ryoku-browser-host":
                        continue
                except (OSError, ValueError, TypeError, AttributeError):
                    continue
            messages.append(connect(browser, owned_only=browser != default, until=until))
        except SystemExit as error:
            messages.append(str(error))
    return " ".join(messages)


def hub(args):
    # Every read and the verb share this one deadline, so a browser call always
    # answers for itself instead of being killed with a password dialog open.
    until = time.monotonic() + HUB_BOUND
    try:
        message = ""
        for family in ("chromium", "firefox"):
            if not all((DIST / family / name).is_file() for name in BUNDLE):
                raise SystemExit("Reinstall Oni Helper to restore the browser extension files.")
        default = default_browser()
        if args == ["setup"]:
            message = automatic_setup(default, until)
        elif args != ["list"]:
            if len(args) != 2 or args[0] not in ("install", "remove", "open") or args[1] not in BROWSERS:
                raise SystemExit("Choose a supported browser and action.")
            action, browser = args
            row = status(browser, until)
            if action == "open":
                open_manager(browser)
            elif action == "install":
                message = connect(browser, until=until)
            else:
                register("remove", browser, BINARY)
                note = ""
                if gecko(browser):
                    change_policy(browser, remove=True)
                    # Something to take back, or a read nobody could answer from:
                    # both ask root, and both get said to the person.
                    if row["system"]:
                        after = system_gecko(browser, "remove", until).state
                        if after != ABSENT:
                            note = leftover_note(browser, after == UNKNOWN,
                                                 "Press Disconnect again and allow the administrator prompt, "
                                                 f"or run ryoku browser remove {browser}.")
                    row = status(browser, until)
                write(disconnected(browser), b"disconnected\n", 0o600)
                if browser == "chromium":
                    remove_external()
                message = (note if note else
                           "Oni reads nothing more from this browser. Restart it to finish disconnecting. Remove the extension in the browser if you no longer need it.")
            if action != "open" and gecko(browser):
                message += " Firefox, Zen and LibreWolf share this connection."
        rows = [dict(status(browser, until), default=browser == default) for browser in BROWSERS]
        rows.sort(key=lambda item: (not item["default"], not item["available"]))
        print(json.dumps({"browsers": rows, "message": message}))
    except (SystemExit, OSError) as error:
        message = str(error) if isinstance(error, SystemExit) else "Could not access the browser files or executable."
        print(json.dumps({"browsers": [], "message": message}))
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
