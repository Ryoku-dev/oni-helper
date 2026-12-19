"""Install the standalone helper for the current Ryoku user."""

import argparse
import hashlib
import json
import os
import shlex
from pathlib import Path
import stat
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
PREBUILT = ROOT / "bin/oni-helper"
HOME = Path.home()
BINARY = HOME / ".local/bin/oni-helper"
LAUNCHER = HOME / ".local/share/applications/dev.ryoku.OniHelper.desktop"
ICON = HOME / ".local/share/icons/hicolor/scalable/apps/dev.ryoku.OniHelper.svg"
UNIT = HOME / ".config/systemd/user/oni-helper.service"
SHARE = HOME / ".local/share/oni-helper"
BROWSER = SHARE / "browser"
RECEIPT = SHARE / ".install.json"
# Before the desktop kept custom shortcuts, --shortcuts wrote this niri block.
LEGACY = HOME / ".config/niri/user.kdl"
BEGIN = "// BEGIN Oni Helper shortcuts"
END = "// END Oni Helper shortcuts"
SHORTCUTS = (("SUPER + slash", "toggle"), ("SUPER + SHIFT + O", "open"))


def run(*args):
    subprocess.run(args, check=True)


def owner(path):
    result = subprocess.check_output(["ryoku", "owner", str(path), "--json"])
    verdict, = json.loads(result)
    if verdict["class"] not in ("user", "seed") or verdict.get("edit") != str(path):
        raise SystemExit(f"Ryoku does not authorize edits to {path}")


def check_file(path):
    if path.is_symlink() or (path.exists() and not path.is_file()):
        raise SystemExit(f"Refusing to change {path}")


def write(path, data, mode):
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
        tmp.write(data)
    try:
        os.chmod(tmp.name, mode)
        os.replace(tmp.name, path)
    finally:
        Path(tmp.name).unlink(missing_ok=True)


def keybind(verb, keys, command):
    run("ryoku-hub", "desktop", "keybind", verb, keys, command)


def unbind(pairs, owned):
    for pair in pairs:
        if pair not in owned:
            keybind("remove", *pair)


def bind_shortcuts(owned, moving):
    """Add both chords to the desktop's custom shortcuts, which every compositor renders.

    None when an upgrade could not move niri-era shortcuts: they stay where they are.
    A key already in use is reported and left out; it never fails the install."""
    added, skipped = [], []
    for keys, verb in SHORTCUTS:
        pair = [keys, f"{shlex.quote(str(BINARY))} {verb}"]
        try:
            keybind("add", *pair)
            added.append(pair)
        except (OSError, subprocess.CalledProcessError):
            skipped.append(keys)
    if skipped:
        if moving:
            unbind(added, owned)
            print("Kept the earlier Oni Helper shortcuts: this desktop cannot take them yet.", file=sys.stderr)
            return None
        print("Oni Helper did not add these shortcuts: " + ", ".join(skipped) +
              ". Free the keys in Ryoku Settings, then run install.sh --shortcuts again.", file=sys.stderr)
    return added


def drop_legacy_block():
    """Take out the niri block an earlier install wrote, if that file is still there."""
    if not LEGACY.is_file() or BEGIN not in LEGACY.read_text():
        return
    owner(LEGACY)
    check_file(LEGACY)
    text = LEGACY.read_text()
    binary = json.dumps(str(BINARY), ensure_ascii=False)
    block = f"""
{BEGIN}
binds {{
    Super+slash repeat=false {{ spawn {binary} "toggle"; }}
    Mod+Shift+O {{ spawn {binary} "open"; }}
}}
{END}
"""
    legacy = block.replace("Super+slash", "Alt+Alt_R").replace('"toggle"', '"tap"')
    managed = legacy if legacy in text else block
    if text.count(BEGIN) != 1 or text.count(END) != 1 or managed not in text:
        raise SystemExit(f"The Oni Helper shortcuts in {LEGACY} have been edited. Resolve them before continuing.")
    write(LEGACY, text.replace(managed, "").encode(), stat.S_IMODE(LEGACY.stat().st_mode))


def digest(data):
    return hashlib.sha256(data).hexdigest()


def apply(install, add_shortcuts, no_start):
    for directory in (SHARE, SHARE / "ui", BROWSER):
        if directory.is_symlink():
            raise SystemExit(f"Refusing to install through a symbolic link at {directory}")
    check_file(RECEIPT)
    if not install and not RECEIPT.exists():
        return
    old = json.loads(RECEIPT.read_text()) if RECEIPT.exists() else {}
    owned = {HOME / name: value for name, value in old.get("files", {}).items()}
    owner(UNIT)
    # A receipt from the niri-only installer says true instead of listing its binds.
    owned_binds = old["shortcuts"] if isinstance(old.get("shortcuts"), list) else []
    want_binds = install and (add_shortcuts or bool(old.get("shortcuts")))
    files = {}
    if install:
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
            if path.suffix in (".qml", ".js") or path.name == "qmldir":
                files[SHARE / path.relative_to(ROOT)] = path.read_bytes()
        source = ROOT / "browser"
        files[BROWSER / "register.py"] = (source / "register.py").read_bytes()
        for family in ("chromium", "firefox"):
            folder = BROWSER / "dist" / family
            files[folder / "manifest.json"] = (source / f"manifest.{family}.json").read_bytes()
            for path in (source / "src").iterdir():
                if path.suffix in (".js", ".html"):
                    files[folder / "src" / path.name] = path.read_bytes()
    for path in owned.keys() | files.keys():
        if path not in (BINARY, UNIT, LAUNCHER, ICON):
            if ".." in path.parts or not (path.is_relative_to(SHARE / "ui") or path.is_relative_to(BROWSER)):
                raise SystemExit(f"Invalid install record for {path}")
            for parent in path.parents:
                if parent == SHARE:
                    break
                if parent.is_symlink():
                    raise SystemExit(f"Refusing to install through a symbolic link at {parent}")
        check_file(path)
        if path.exists() and digest(path.read_bytes()) != owned.get(path):
            raise SystemExit(f"Refusing to overwrite an unrecognized or edited file at {path}")
    binds = bind_shortcuts(owned_binds, not owned_binds and bool(old.get("shortcuts"))) if want_binds else []
    if binds is not None:
        try:
            drop_legacy_block()
        except BaseException:
            # No receipt would own them: take back what this run added
            unbind(binds, owned_binds)
            raise
    if not install:
        for pair in owned_binds:
            keybind("remove", *pair)
        run(sys.executable, ROOT / "browser/register.py", "cleanup")
        if not no_start:
            run("systemctl", "--user", "disable", "--now", UNIT.name)
    for path, data in files.items():
        write(path, data, 0o755 if path == BINARY else 0o644)
    for path in owned.keys() - files.keys():
        path.unlink(missing_ok=True)
    if install:
        record = {"files": {str(path.relative_to(HOME)): digest(data) for path, data in files.items()},
                  "shortcuts": old.get("shortcuts") if binds is None else binds}
        write(RECEIPT, json.dumps(record, indent=2).encode(), 0o600)
    if not install:
        RECEIPT.unlink()
    if not no_start:
        run("systemctl", "--user", "daemon-reload")
        if install:
            run("systemctl", "--user", "enable", UNIT.name)
            run("systemctl", "--user", "restart", UNIT.name)
    print("Installed Oni Helper" if install else "Removed Oni Helper. Settings and saved items were kept.")


if __name__ == "__main__":
    action = sys.argv[1] if len(sys.argv) > 1 else ""
    install = action == "install"
    if action not in ("install", "uninstall"):
        raise SystemExit("Run ./install.sh or ./uninstall.sh")
    parser = argparse.ArgumentParser(prog=f"./{action}.sh", description=f"{action.capitalize()} Oni Helper for the current Ryoku user.")
    parser.add_argument("--no-start", action="store_true", help="change files without calling systemctl")
    if install:
        parser.add_argument("--shortcuts", action="store_true", help="add Super+/ and Super+Shift+O to the desktop's custom shortcuts")
    options = parser.parse_args(sys.argv[2:])
    try:
        apply(install, install and options.shortcuts, options.no_start)
    except (OSError, ValueError, subprocess.CalledProcessError) as exc:
        raise SystemExit(str(exc))
