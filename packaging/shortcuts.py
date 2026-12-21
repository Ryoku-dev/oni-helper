"""Own only the exact key/command pairs added by the Oni Helper installer."""

import json
import os
import shlex
import stat
import subprocess
import sys
import tempfile
from pathlib import Path

HOME = Path.home()
BINARY = HOME / ".local/bin/oni-helper"
SHARE = HOME / ".local/share/oni-helper"
RECEIPT = SHARE / ".install.json"
# Before the desktop kept custom shortcuts, --shortcuts wrote this niri block.
LEGACY = HOME / ".config/niri/user.kdl"
BEGIN = "// BEGIN Oni Helper shortcuts"
END = "// END Oni Helper shortcuts"
TOGGLE = "SUPER + ALT + Space"
COMMAND = shlex.quote(str(BINARY))
SHORTCUTS = ([TOGGLE, COMMAND + " toggle"], ["SUPER + SHIFT + O", COMMAND + " open"])
PREVIOUS = ["SUPER + slash", COMMAND + " toggle"]
FAILURES = (OSError, ValueError, subprocess.SubprocessError)


def owner(path, what):
    # A refusal arrives as a non-zero exit. Say what was refused and who to ask,
    # in words: Ryoni shows the installer's last line, so a path or a subprocess
    # repr lands on screen as it is.
    try:
        result = subprocess.check_output(["ryoku", "owner", str(path), "--json"])
    except (OSError, subprocess.SubprocessError):
        raise SystemExit(f"Ryoku did not answer whether this account owns {what}. "
                         "Run this from your own Ryoku session.")
    verdict, = json.loads(result)
    if verdict["class"] not in ("user", "seed") or verdict.get("edit") != str(path):
        raise SystemExit(f"Ryoku does not let this account change {what}. "
                         "Run this from your own Ryoku session.")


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
    subprocess.run(["ryoku-hub", "desktop", "keybind", verb, keys, command],
                   check=True, stdout=subprocess.DEVNULL, timeout=8)


def current():
    try:
        data = subprocess.check_output(["ryoku-hub", "desktop", "get"], timeout=5)
        rows = json.loads(data)["desktop"].get("keybinds") or []
        return [[row["keys"], row["value"]] for row in rows
                if row.get("action") == "exec" and not row.get("release")]
    except (*FAILURES, KeyError, TypeError, AttributeError):
        return None


def owned_pairs(record):
    pairs = record.get("shortcuts")
    return [p for p in (*SHORTCUTS, PREVIOUS) if isinstance(pairs, list) and p in pairs]


def toggle_keys(pairs):
    return next((keys for keys, command in pairs or [] if command == SHORTCUTS[0][1]), "")


def status(record):
    pairs = current()
    keys = toggle_keys(pairs)
    if not keys and record.get("shortcuts") is True and LEGACY.is_file() and BEGIN in LEGACY.read_text():
        keys = PREVIOUS[0] if "Super+slash" in LEGACY.read_text() else ""
    pending = keys == PREVIOUS[0] and (PREVIOUS in owned_pairs(record) or record.get("shortcuts") is True)
    return {"keys": keys or TOGGLE, "ready": bool(keys) and not pending, "available": pairs is not None}


def bind_shortcuts(record, asked=True):
    """Preserve custom bindings. Replace a previous default only once the new one works.

    `asked` is a first install that wanted the keys or an explicit repair. An
    update passes false, so a pair the owner freed stays gone."""
    owned = owned_pairs(record)
    live = current()
    if live is None:
        # The desktop did not answer, so nothing is known about what is bound.
        # Bind nothing and keep every pair the receipt owns: an empty list here
        # would tell a later uninstall there is nothing left to take back.
        if record.get("shortcuts") is True:
            print("Kept the earlier Oni Helper shortcuts: this desktop cannot take them yet.", file=sys.stderr)
            return True
        if asked:
            # The keys were asked for and none of them landed, so say which ones and
            # where to put them: a silent return reads as a finished install.
            missing = [keys for keys, command in SHORTCUTS if [keys, command] not in owned]
            if missing:
                print("Oni Helper did not add these shortcuts: " + ", ".join(missing) +
                      ". Ryoku Settings did not answer. Add them by hand in Ryoku Settings.",
                      file=sys.stderr)
        return owned
    moving = record.get("shortcuts") is True
    added, skipped = [], []
    try:
        for pair in SHORTCUTS:
            # A user-provided shortcut works as-is, and is never ours to uninstall.
            if any(p[1] == pair[1] and p != pair and p not in owned for p in live or []):
                continue
            if pair in (live or []):
                if pair in owned or moving:
                    added.append(pair)
                continue
            if not asked and pair in owned:
                continue
            try:
                keybind("add", *pair)
                added.append(pair)
            except FAILURES:
                skipped.append(pair[0])
        if skipped:
            if moving:
                for pair in added:
                    if pair not in (live or []):
                        keybind("remove", *pair)
                print("Kept the earlier Oni Helper shortcuts: this desktop cannot take them yet.", file=sys.stderr)
                return True
            print("Oni Helper did not add these shortcuts: " + ", ".join(skipped) +
                  ". Free the keys in Ryoku Settings and repair the shortcut.", file=sys.stderr)
        drop_legacy_block()
        if PREVIOUS in owned:
            if TOGGLE in skipped or live is None:
                added.append(PREVIOUS)
            elif PREVIOUS in live:
                keybind("remove", *PREVIOUS)
        return added
    except BaseException:
        for pair in added:
            if pair not in owned and pair not in (live or []):
                keybind("remove", *pair)
        raise


def drop_legacy_block():
    """Take out the niri block an earlier install wrote, if that file is still there."""
    if not LEGACY.is_file() or BEGIN not in LEGACY.read_text():
        return
    owner(LEGACY, "your niri shortcut file")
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


def main():
    if sys.argv[1:] not in (["status"], ["repair"]):
        raise SystemExit("Choose status or repair.")
    if SHARE.is_symlink() or not RECEIPT.is_file():
        raise SystemExit("Reinstall Oni Helper to manage its shortcuts.")
    check_file(RECEIPT)
    record = json.loads(RECEIPT.read_text())
    if sys.argv[1] == "repair":
        record["shortcuts"] = bind_shortcuts(record)
        write(RECEIPT, json.dumps(record, indent=2).encode(), 0o600)
    print(json.dumps(status(record)))


if __name__ == "__main__":
    try:
        main()
    except FAILURES as exc:
        raise SystemExit(str(exc))
