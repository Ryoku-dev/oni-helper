"""Install the standalone helper for the current Ryoku user."""

import argparse
import fcntl
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

from shortcuts import (
    BINARY,
    HOME,
    RECEIPT,
    SHARE,
    bind_shortcuts,
    check_file,
    drop_legacy_block,
    keybind,
    owned_pairs,
    owner,
    write,
)

HERE = Path(__file__).resolve().parent
ROOT = SHARE if HERE == SHARE else HERE.parent
PREBUILT = ROOT / "bin/oni-helper"
LAUNCHER = HOME / ".local/share/applications/dev.ryoku.OniHelper.desktop"
ICON = HOME / ".local/share/icons/hicolor/scalable/apps/dev.ryoku.OniHelper.svg"
UNIT = HOME / ".config/systemd/user/oni-helper.service"
BROWSER = SHARE / "browser"
KEYS = SHARE / "shortcuts.py"
REMOVE = SHARE / "uninstall.sh"
SETUP = SHARE / "setup.py"
KEPT = SHARE.with_name("oni-helper-kept")


def run(*args):
    # A CalledProcessError repr is a Python line; the person gets the tool, and
    # the one thing they can do about it.
    try:
        subprocess.run(args, check=True)
    except subprocess.CalledProcessError:
        raise SystemExit(f"Oni Helper could not run {' '.join(args[:2])}. Try again, or restart this computer first.")


def digest(data):
    return hashlib.sha256(data).hexdigest()


def revision():
    try:
        packed = ROOT / "REVISION"
        value = (packed.read_text() if PREBUILT.is_file() and packed.is_file() else subprocess.check_output(
            ["git", "-C", ROOT, "rev-parse", "HEAD"], text=True, stderr=subprocess.DEVNULL, timeout=4)).strip()
    except (OSError, subprocess.SubprocessError):
        return ""
    return value if re.fullmatch(r"[a-f0-9]{40}", value) else ""


def set_aside(paths):
    """Keeps files this installer does not know in a folder of their own, and never over another file. They also
    stay in place until the new ones replace them: a run cut off here must not leave the person without a program.
    Ryoni reads these folders and tells the person until they dismiss the line."""
    # one a cut-off run already keeps is not kept twice
    paths = [path for path in paths if not any(p.is_file() and p.samefile(path) for p in KEPT.rglob(path.name))]
    if not paths:
        return
    stamp = time.strftime("%Y-%m-%d %H.%M.%S")
    folder, n = KEPT / stamp, 1
    while folder.exists():
        n += 1
        folder = KEPT / f"{stamp}-{n}"
    for path in paths:
        # as in the installed copy, and what lives elsewhere by its name: no hidden folders to look through
        to = folder / (path.relative_to(SHARE) if path.is_relative_to(SHARE) else path.name)
        to.parent.mkdir(parents=True, exist_ok=True)
        try:
            os.link(path, to)
        except OSError:
            try:
                shutil.copy2(path, to)
            except OSError:
                to.unlink(missing_ok=True)
                raise
    print(f"Moved {len(paths)} file(s) Oni Helper does not recognise to {folder}")


def apply(install, add_shortcuts, no_start):
    for directory in (SHARE, SHARE / "ui", BROWSER):
        if directory.is_symlink():
            raise SystemExit(f"Refusing to install through a symbolic link at {directory}")
    # Ryoni's window and the service both renew this copy, at login perhaps at once. The second
    # one waits, or it would take the first one's new files for edited ones.
    lock = os.open(HOME, os.O_RDONLY)
    fcntl.flock(lock, fcntl.LOCK_EX)
    check_file(RECEIPT)
    if not install and not RECEIPT.exists():
        return
    old = json.loads(RECEIPT.read_text()) if RECEIPT.exists() else {}
    # "writing" holds what installs that were cut off had begun to put in place
    begun = old.get("writing", [])
    owned = {}
    for part in [old.get("files", {}), *begun]:
        for name, value in part.items():
            owned.setdefault(HOME / name, set()).add(value)
    owner(UNIT, "the Oni Helper service file")
    want_binds = install and (add_shortcuts or bool(old.get("shortcuts")))
    files = {}
    if install:
        if HERE == SHARE:
            raise SystemExit("Install Oni Helper from Ryoni or a source checkout.")
        files[KEYS] = (ROOT / "packaging/shortcuts.py").read_bytes()
        files[REMOVE] = (ROOT / "uninstall.sh").read_bytes()
        files[SETUP] = Path(__file__).read_bytes()
        # Ryoni carries a built helper beside this script; a checkout builds one
        if PREBUILT.is_file():
            files[BINARY] = PREBUILT.read_bytes()
        else:
            with tempfile.TemporaryDirectory() as tmp:
                binary = Path(tmp) / "oni-helper"
                subprocess.run(["go", "build", "-trimpath", "-o", binary, "./cmd/oni-helper"], cwd=ROOT, check=True)
                files[BINARY] = binary.read_bytes()
        for path in (LAUNCHER, ICON, UNIT):
            files[path] = (ROOT / "packaging" / path.name).read_bytes()
        for path in (ROOT / "ui").rglob("*"):
            if path.is_relative_to(ROOT / "ui/tests"):
                continue
            # the apps' faces are the only pictures the window loads
            if path.suffix in (".qml", ".js", ".png") or path.name == "qmldir":
                files[SHARE / path.relative_to(ROOT)] = path.read_bytes()
        source = ROOT / "browser"
        files[BROWSER / "register.py"] = (source / "register.py").read_bytes()
        for package in (source / "packages").glob("ryoku-*"):
            if package.suffix in (".crx", ".xpi") and not package.is_symlink():
                files[BROWSER / "packages" / package.name] = package.read_bytes()
        for family in ("chromium", "firefox"):
            folder = BROWSER / "dist" / family
            files[folder / "manifest.json"] = (source / f"manifest.{family}.json").read_bytes()
            for path in (source / "src").iterdir():
                if path.suffix in (".js", ".html", ".css", ".png"):
                    files[folder / "src" / path.name] = path.read_bytes()
    strange = []
    for path in owned.keys() | files.keys():
        if path not in (BINARY, UNIT, LAUNCHER, ICON, KEYS, REMOVE, SETUP):
            if ".." in path.parts or not (path.is_relative_to(SHARE / "ui") or path.is_relative_to(BROWSER)):
                raise SystemExit(f"Invalid install record for {path}")
            for parent in path.parents:
                if parent == SHARE:
                    break
                if parent.is_symlink():
                    raise SystemExit(f"Refusing to install through a symbolic link at {parent}")
        check_file(path)
        # an install from before "writing" that was cut off left some of these very files
        if path.exists() and path.read_bytes() != files.get(path) and digest(path.read_bytes()) not in owned.get(path, ()):
            strange.append(path)
    # Every version wrote its setup.py before these, so without one here they are another program's
    if not old and not SETUP.exists():
        for path in strange:
            if not path.is_relative_to(SHARE):
                raise SystemExit(f"This computer already has another {path.name}, which Oni Helper did not put there. "
                                 "Rename that one, then install Oni Helper again.")
    binds = bind_shortcuts(old, asked=add_shortcuts) if want_binds else []
    if not install:
        drop_legacy_block()
        for pair in owned_pairs(old):
            keybind("remove", *pair)
        run(sys.executable, ROOT / "browser/register.py", "cleanup")
        if not no_start:
            run("systemctl", "--user", "disable", "--now", UNIT.name)
    new = {str(path.relative_to(HOME)): digest(data) for path, data in files.items()}
    if install:
        write(RECEIPT, json.dumps({**old, "writing": [*begun, new]}, indent=2).encode(), 0o600)
    # edited by hand, or left by an older version that was cut off and wrote nothing down
    if strange:
        set_aside(strange)
    for path, data in files.items():
        write(path, data, 0o755 if path in (BINARY, REMOVE) else 0o644)
    for path in owned.keys() - files.keys():
        path.unlink(missing_ok=True)
    if install:
        record = {"files": new,
                  "shortcuts": binds, "revision": revision(),
                  # Ryoni's own copy, which the service may renew from Ryoni
                  "bundled": PREBUILT.is_file() and (ROOT / "REVISION").is_file()}
        write(RECEIPT, json.dumps(record, indent=2).encode(), 0o600)
    if not install:
        RECEIPT.unlink()
    if not no_start:
        run("systemctl", "--user", "daemon-reload")
        if install:
            run("systemctl", "--user", "enable", UNIT.name)
            run("systemctl", "--user", "restart", UNIT.name)
            result = subprocess.run([sys.executable, "-I", BROWSER / "register.py", "hub", "setup"],
                                    stdout=subprocess.PIPE, text=True, check=False)
            if result.returncode == 0:
                message = json.loads(result.stdout)["message"]
                if message:
                    print(message)
    print("Installed Oni Helper" if install else "Removed Oni Helper. Settings and saved items were kept.")


if __name__ == "__main__":
    action = sys.argv[1] if len(sys.argv) > 1 else ""
    install = action == "install"
    if action not in ("install", "uninstall"):
        raise SystemExit("Run ./install.sh or ./uninstall.sh")
    parser = argparse.ArgumentParser(prog=f"./{action}.sh", description=f"{action.capitalize()} Oni Helper for the current Ryoku user.")
    parser.add_argument("--no-start", action="store_true", help="change files without calling systemctl")
    if install:
        parser.add_argument("--shortcuts", action="store_true", help="add Super+Alt+Space and Super+Shift+O to the desktop's custom shortcuts")
    options = parser.parse_args(sys.argv[2:])
    try:
        apply(install, install and options.shortcuts, options.no_start)
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        raise SystemExit(str(exc))
