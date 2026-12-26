import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


class InstallerTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory(prefix="oni helper ")
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name)
        self.log = self.home / "calls"
        self.niri = self.home / ".config/niri"
        self.niri.mkdir(parents=True)
        (self.niri / "config.kdl").write_text('include "rebinds.kdl"\ninclude "user.kdl"\n')
        (self.niri / "rebinds.kdl").write_text('binds { Mod+Q { close-window; }; }\n')
        self.user = self.niri / "user.kdl"
        self.original = b'// existing settings\n// Alt+Alt_R is a comment'
        self.user.write_bytes(self.original)
        self.binary = self.home / ".local/bin/oni-helper"
        self.service = self.home / ".config/systemd/user/oni-helper.service"
        self.ui = self.home / ".local/share/oni-helper/ui/shell.qml"
        self.browser = self.ui.parents[1] / "browser"
        self.env = dict(os.environ, HOME=str(self.home), XDG_CONFIG_HOME=str(self.home / ".config"),
                        PATH=f"{self.home}:{os.environ['PATH']}")
        self.stub("systemctl", 'echo "systemctl $*" >> "$HOME/calls"')
        self.stub("ryoku", """
echo "ryoku $*" >> "$HOME/calls"
if [ "$1" = owner ]; then
  printf '[{"class":"%s","edit":"%s"}]' "${OWNER:-seed}" "$2"
elif [ "$1" = wm ]; then
  echo "window manager does not support this action" >&2
  exit 4
fi""")
        self.stub("go", 'while [ "$1" != "-o" ]; do shift; done; echo test-binary > "$2"')
        # The desktop's custom shortcuts: one [keys, command] pair per bind
        self.binds = self.home / "keybinds.json"
        self.binds.write_text('[["SUPER + Z", "kitty"]]')
        self.stub("ryoku-hub", 'exec python3 -I "$HOME/keybind.py" "$@"')
        (self.home / "keybind.py").write_text("""import json, os, sys
path = os.path.join(os.environ["HOME"], "keybinds.json")
binds = json.load(open(path))
if sys.argv[1:] == ["desktop", "get"]:
    print(json.dumps({"desktop": {"keybinds": [{"keys": k, "action":"exec", "value": v} for k, v in binds]}}))
    sys.exit(0)
_, _, _, verb, keys, command = sys.argv
if verb == "add" and [keys, command] not in binds:
    if keys in os.environ.get("TAKEN", "").split(","):
        sys.exit(f"keybind: {keys} is already used by Pin window")
    binds.append([keys, command])
elif verb == "remove" and [keys, command] in binds:
    binds.remove([keys, command])
json.dump(binds, open(path, "w"))
""")
        self.toggle = ["SUPER + ALT + Space", f"'{self.binary}' toggle"]
        self.open = ["SUPER + SHIFT + O", f"'{self.binary}' open"]

    def keybinds(self):
        return json.loads(self.binds.read_text())

    def legacy(self, chord="Super+slash", verb="toggle"):
        """What the niri-only installer left: its block in user.kdl and shortcuts true."""
        self.niri.mkdir(parents=True, exist_ok=True)
        self.user.write_text(self.original.decode() + f"""
// BEGIN Oni Helper shortcuts
binds {{
    {chord} repeat=false {{ spawn "{self.binary}" "{verb}"; }}
    Mod+Shift+O {{ spawn "{self.binary}" "open"; }}
}}
// END Oni Helper shortcuts
""")
        receipt = self.ui.parents[1] / ".install.json"
        receipt.parent.mkdir(parents=True, exist_ok=True)
        record = json.loads(receipt.read_text()) if receipt.exists() else {"files": {}}
        receipt.write_text(json.dumps(record | {"shortcuts": True}))

    def stub(self, name, command):
        path = self.home / name
        path.write_text("#!/bin/sh\nset -eu\n" + command + "\n")
        path.chmod(0o755)

    def invoke(self, *args, remove=False, fail=False):
        script = ROOT / ("uninstall.sh" if remove else "install.sh")
        result = subprocess.run([script, *args], cwd=self.home, env=self.env, capture_output=True, text=True, check=False)
        self.assertEqual(bool(result.returncode), fail, result.stderr)
        return result.stderr

    def test_files_only_install_update_and_remove(self):
        self.invoke("--no-start", "--shortcuts")
        self.invoke("--no-start", "--shortcuts")
        self.assertTrue(os.access(self.binary, os.X_OK))
        self.assertFalse((self.ui.parent / "tests").exists())
        # built here, so the service must not take it back to Ryoni's copy
        self.assertIs(json.loads((self.ui.parents[1] / ".install.json").read_text())["bundled"], False)
        face = "helper/faces/lightbulb.png"
        self.assertEqual((self.ui.parent / face).read_bytes(), (ROOT / "ui" / face).read_bytes())
        self.assertEqual(self.ui.read_bytes(), (ROOT / "ui/shell.qml").read_bytes())
        self.assertIn("ExecStart=%h/.local/bin/oni-helper serve", self.service.read_text())
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"], self.toggle, self.open])
        self.assertEqual(self.user.read_bytes(), self.original)
        config = self.home / ".config/oni-helper/model.env"
        config.parent.mkdir(parents=True)
        config.write_text("ONI_HELPER_MODEL=example")
        data = self.ui.parents[1] / "excerpts.json"
        data.write_text("[]")
        uninstall = self.ui.parents[1] / "uninstall.sh"
        result = subprocess.run([uninstall, "--no-start"], cwd=self.home, env=self.env, capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(uninstall.exists())
        self.invoke("--no-start", remove=True)
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])
        for path in (self.binary, self.ui, self.service):
            self.assertFalse(path.exists())
        self.assertEqual(config.read_text(), "ONI_HELPER_MODEL=example")
        self.assertEqual(data.read_text(), "[]")
        log = self.log.read_text()
        self.assertNotIn("systemctl", log)
        self.assertNotIn("reload", log)

    def test_bundled_binary_installs_without_go(self):
        # Ryoni ships the helper built, beside a copy of this installer
        bundle = self.home / "bundle"
        bundle.mkdir()
        for name in ("install.sh", "uninstall.sh", "packaging", "ui", "browser"):
            source = ROOT / name
            (shutil.copytree if source.is_dir() else shutil.copy2)(source, bundle / name)
        (bundle / "bin").mkdir()
        (bundle / "bin/oni-helper").write_bytes(b"bundled-binary")
        revision = "a" * 40
        (bundle / "REVISION").write_text(revision + "\n")
        self.stub("go", 'echo "go must not run" >&2; exit 1')
        result = subprocess.run([bundle / "install.sh", "--no-start"], cwd=self.home, env=self.env, capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(self.binary.read_bytes(), b"bundled-binary")
        self.assertTrue(os.access(self.binary, os.X_OK))
        receipt = json.loads((self.ui.parents[1] / ".install.json").read_text())
        self.assertEqual(receipt.get("revision"), revision)
        self.assertIs(receipt["bundled"], True)

    def test_an_install_cut_off_half_way_is_finished_by_the_next(self):
        self.invoke("--no-start")
        receipt = self.ui.parents[1] / ".install.json"
        record = json.loads(receipt.read_text())
        name = str(self.ui.relative_to(self.home))
        record["files"][name] = "0" * 64
        receipt.write_text(json.dumps(record))
        self.invoke("--no-start")
        self.assertNotEqual(json.loads(receipt.read_text())["files"][name], "0" * 64)

    def kept(self):
        """What was moved aside: {place in its folder: file}."""
        root = self.home / ".local/share/oni-helper-kept"
        return {str(p.relative_to(root).relative_to(p.relative_to(root).parts[0])): p for p in root.rglob("*") if p.is_file()}

    def test_a_file_edited_by_hand_is_moved_aside_with_its_time(self):
        self.invoke("--no-start")
        for path in (self.ui, self.binary):
            path.write_text("mine")
            os.utime(path, (1_000_000_000, 1_000_000_000))
        self.invoke("--no-start")
        self.assertEqual(self.kept().keys(), {"ui/shell.qml", "oni-helper"})
        for path in self.kept().values():
            self.assertEqual((path.read_text(), path.stat().st_mtime), ("mine", 1_000_000_000))
            self.assertRegex(path.relative_to(self.home / ".local/share/oni-helper-kept").parts[0], r"^\d{4}-\d\d-\d\d \d\d\.\d\d\.\d\d$")
        self.assertEqual(self.ui.read_bytes(), (ROOT / "ui/shell.qml").read_bytes())
        # the same file again goes beside the first, never over it, and removing keeps both
        self.ui.write_text("mine too")
        self.invoke("--no-start", remove=True)
        folders = self.home / ".local/share/oni-helper-kept"
        self.assertEqual({p.read_text() for p in folders.rglob("shell.qml")}, {"mine", "mine too"})

    def test_a_version_cut_off_without_a_word_is_healed_from_every_place(self):
        # versions before "writing" wrote their files first and the record last
        code = """if True:
            import json, sys
            sys.path.insert(0, sys.argv[1])
            sys.argv, ui, left = ['setup.py', 'install', '--no-start'], sys.argv[2], [int(sys.argv[3])]
            import setup
            from pathlib import Path
            read, put = Path.read_bytes, setup.write
            Path.read_bytes = lambda p: read(p) + (b'\\n// B' if p.suffix == '.qml' and str(p).startswith(ui) else b'')
            def write(path, *rest):
                if path == setup.RECEIPT and b'"writing"' in rest[0]:
                    return
                left[0] -= 1
                if left[0] < 0:
                    raise SystemExit('power cut')
                put(path, *rest)
            setup.write = write
            setup.apply(True, False, True)"""
        self.invoke("--no-start")
        record = json.loads((self.ui.parents[1] / ".install.json").read_text())
        clean = self.home / "clean"
        (self.home / ".local").rename(clean)
        places = len(record["files"]) + 1
        self.assertGreater(places, 50)
        moved = 0
        for writes in range(places):
            with self.subTest(writes=writes):
                shutil.rmtree(self.home / ".local", ignore_errors=True)
                shutil.copytree(clean, self.home / ".local")
                cut = subprocess.run([sys.executable, "-c", code, ROOT / "packaging", ROOT / "ui", str(writes)],
                                     env=self.env, capture_output=True, text=True)
                self.assertIn("power cut", cut.stderr)
                left = {str(p.relative_to(self.ui.parents[1])): p.stat().st_mtime_ns
                        for p in self.ui.parent.rglob("*.qml") if p.read_bytes().endswith(b"// B")}
                self.invoke("--no-start")
                self.assertEqual({name: p.stat().st_mtime_ns for name, p in self.kept().items()}, left)
                self.assertEqual({name: hashlib.sha256((self.home / name).read_bytes()).hexdigest() for name in record["files"]},
                                 record["files"])
                self.assertEqual(json.loads((self.ui.parents[1] / ".install.json").read_text())["files"], record["files"])
                moved = max(moved, len(left))
        self.assertGreater(moved, 10)

    def test_a_version_after_one_that_was_cut_off_is_installed(self):
        # B stops after some files, and the person gets C before B is ever tried again
        self.invoke("--no-start")
        receipt = self.ui.parents[1] / ".install.json"
        code = ("import sys; sys.path.insert(0, %r); sys.argv = ['setup.py', 'install', '--no-start']\n"
                "import setup\nfrom pathlib import Path\nread, put, left = Path.read_bytes, setup.write, [%d]\n"
                "Path.read_bytes = lambda p: read(p) + (b'\\n// B' if p.suffix == '.qml' and str(p).startswith(%r) else b'')\n"
                "def write(*args):\n    left[0] -= 1\n    if left[0] < 0: raise SystemExit('power cut')\n    put(*args)\n"
                "setup.write = write\nsetup.apply(True, False, True)")
        for writes in (30, 45):
            cut = subprocess.run([sys.executable, "-c", code % (str(ROOT / "packaging"), writes, str(ROOT / "ui"))],
                                 env=self.env, capture_output=True, text=True)
            self.assertIn("power cut", cut.stderr)
        qml = [p for p in self.ui.parent.rglob("*.qml") if p.read_bytes().endswith(b"// B")]
        self.assertTrue(qml, "the cut came before any file of B")
        self.invoke("--no-start")
        self.assertNotIn("writing", json.loads(receipt.read_text()))
        self.assertFalse([p for p in qml if p.read_bytes().endswith(b"// B")])
        self.assertEqual(self.kept(), {})

    def test_a_prebuilt_copy_without_a_revision_file_still_names_the_commit(self):
        # Ryoni compares this record with the bundle it carries. A blank one
        # makes it run the installer again at every start.
        sys.path.insert(0, str(ROOT / "packaging"))
        try:
            import setup as installer
            (self.home / "bin").mkdir()
            prebuilt = self.home / "bin/oni-helper"
            prebuilt.write_bytes(b"built")
            head = subprocess.run(["git", "-C", str(ROOT), "rev-parse", "HEAD"],
                                  capture_output=True, text=True).stdout.strip()
            installer.ROOT, installer.PREBUILT = ROOT, prebuilt
            self.assertFalse((ROOT / "REVISION").exists())
            self.assertEqual(installer.revision(), head)
        finally:
            sys.path.pop(0)

    def test_bundles_both_extensions_and_restores_host_on_uninstall(self):
        self.invoke("--no-start")
        script = self.browser / "register.py"
        self.assertEqual(script.read_bytes(), (ROOT / "browser/register.py").read_bytes())
        for engine in ("chromium", "firefox"):
            folder = self.browser / "dist" / engine
            self.assertEqual((folder / "manifest.json").read_bytes(),
                             (ROOT / f"browser/manifest.{engine}.json").read_bytes())
            for path in (ROOT / "browser/src").iterdir():
                self.assertEqual((folder / "src" / path.name).read_bytes(), path.read_bytes())
        host = self.home / ".config/BraveSoftware/Brave-Browser/NativeMessagingHosts/ryoku_theme.json"
        host.parent.mkdir(parents=True)
        host.write_text("original")
        result = subprocess.check_output([sys.executable, "-I", script, "hub", "install", "brave"], env=self.env)
        self.assertTrue(next(b for b in json.loads(result)["browsers"] if b["id"] == "brave")["registered"])
        self.invoke("--no-start")
        other = self.browser / "dist/chromium/extra"
        other.write_text("keep")
        self.invoke("--no-start", remove=True)
        self.assertFalse(script.exists())
        self.assertFalse((self.browser / "dist/chromium/src/helper.js").exists())
        self.assertEqual(host.read_text(), "original")
        self.assertEqual(other.read_text(), "keep")

    def test_extension_cannot_write_through_a_symlink_and_keeps_local_edits(self):
        folder = self.browser / "dist/chromium"
        folder.mkdir(parents=True)
        (folder / "src").symlink_to(self.home)
        self.invoke("--no-start", fail=True)
        self.assertFalse((self.home / "helper.js").exists())
        (folder / "src").unlink()
        self.invoke("--no-start")
        script = folder / "src/helper.js"
        script.write_text("local edits")
        self.invoke("--no-start", remove=True)
        self.assertFalse(self.binary.exists())
        self.assertEqual(self.kept()["browser/dist/chromium/src/helper.js"].read_text(), "local edits")

    def test_upgrade_moves_niri_shortcuts_and_installs_launcher(self):
        for chord, verb in (("Alt+Alt_R", "tap"), ("Super+slash", "toggle")):
            self.legacy(chord, verb)
            self.invoke("--no-start")
            self.assertEqual(self.user.read_bytes(), self.original)
            self.assertEqual(self.keybinds()[1:], [self.toggle, self.open])
        launcher = self.home / ".local/share/applications/dev.ryoku.OniHelper.desktop"
        self.assertIn("Name=Oni Helper", launcher.read_text())
        self.assertIn(f"//@ pragma AppId {launcher.stem}\n", self.ui.read_text())
        icon = self.home / f".local/share/icons/hicolor/scalable/apps/{launcher.stem}.svg"
        self.assertIn(f"Icon={icon.stem}\n", launcher.read_text())
        self.assertTrue(icon.is_file())
        self.assertIn("Exec=oni-helper settings", launcher.read_text())
        self.invoke("--no-start", remove=True)
        self.assertFalse(launcher.exists())
        self.assertFalse(icon.exists())
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])

    def test_service_lifecycle_without_shortcuts(self):
        self.invoke()
        self.invoke(remove=True)
        log = self.log.read_text()
        for action in ("enable", "restart", "disable --now"):
            self.assertIn(f"systemctl --user {action} oni-helper.service", log)
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])

    def test_shortcuts_without_niri(self):
        # Umbriel and Hyprland have no niri config; a niri-era receipt must not need one
        shutil.rmtree(self.niri)
        self.invoke("--no-start", "--shortcuts")
        self.assertEqual(self.keybinds()[1:], [self.toggle, self.open])
        self.invoke("--no-start", remove=True)
        self.legacy()
        shutil.rmtree(self.niri)
        self.invoke("--no-start")
        self.assertEqual(self.keybinds()[1:], [self.toggle, self.open])
        self.invoke("--no-start", remove=True)
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])
        self.assertFalse(self.niri.exists())

    def shortcuts(self, action):
        return json.loads(subprocess.check_output(
            [sys.executable, "-I", self.ui.parents[1] / "shortcuts.py", action], env=self.env))

    def shortcut_note(self, action):
        # What the shortcut tool says to the person, which is the one line a repair
        # leaves behind when it cannot bind what it was asked to bind.
        result = subprocess.run([sys.executable, "-I", self.ui.parents[1] / "shortcuts.py", action],
                                env=self.env, capture_output=True, text=True, check=False)
        return result.stderr

    def test_migrate_registered_slash_and_repair_when_missing(self):
        self.invoke("--no-start", "--shortcuts")
        receipt = self.ui.parents[1] / ".install.json"
        old = ["SUPER + slash", self.toggle[1]]
        receipt.write_text(json.dumps(json.loads(receipt.read_bytes()) | {"shortcuts": [old, self.open]}))
        self.binds.write_text(json.dumps([old, self.open]))
        self.invoke("--no-start")
        self.assertCountEqual(self.keybinds(), [self.toggle, self.open])
        self.assertCountEqual(json.loads(receipt.read_bytes())["shortcuts"], [self.toggle, self.open])
        self.assertTrue(self.shortcuts("status")["ready"])
        self.binds.write_text(json.dumps([self.open]))
        self.assertFalse(self.shortcuts("status")["ready"])
        self.assertEqual(self.keybinds(), [self.open])
        for _ in range(2):
            self.assertTrue(self.shortcuts("repair")["ready"])
            self.assertCountEqual(self.keybinds(), [self.toggle, self.open])
        self.invoke("--no-start", remove=True)
        self.assertEqual(self.keybinds(), [])

    def test_an_update_leaves_a_deleted_shortcut_deleted(self):
        # Ryoni re-runs the installer on its own update, so an update must never
        # press keys the owner freed.
        self.invoke("--no-start", "--shortcuts")
        receipt = self.ui.parents[1] / ".install.json"
        self.assertEqual(self.keybinds()[1:], [self.toggle, self.open])
        self.binds.write_text(json.dumps([["SUPER + Z", "kitty"]]))
        self.invoke("--no-start")
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])
        self.assertEqual(json.loads(receipt.read_bytes())["shortcuts"], [])
        # A repair is an explicit ask, so it may bind them again.
        self.assertTrue(self.shortcuts("repair"))
        self.assertIn(self.toggle, self.keybinds())

    def test_an_update_that_cannot_read_the_desktop_keeps_its_shortcuts(self):
        # With ryoku-hub unreadable the live list is unknown. Binding nothing is
        # safe; dropping the pairs from the receipt is not, because uninstall
        # takes the keys back from that list alone.
        self.invoke("--no-start", "--shortcuts")
        receipt = self.ui.parents[1] / ".install.json"
        self.assertEqual(self.keybinds()[1:], [self.toggle, self.open])
        self.stub("ryoku-hub", 'echo "ryoku-hub: desktop needs get|defaults" >&2; exit 1')
        self.invoke("--no-start")
        self.assertEqual(json.loads(receipt.read_bytes())["shortcuts"], [self.toggle, self.open])
        self.assertEqual(self.keybinds()[1:], [self.toggle, self.open])
        # Once the desktop answers again an update may still forget a freed pair.
        self.stub("ryoku-hub", 'exec python3 -I "$HOME/keybind.py" "$@"')
        self.binds.write_text(json.dumps([["SUPER + Z", "kitty"]]))
        self.invoke("--no-start")
        self.assertEqual(json.loads(receipt.read_bytes())["shortcuts"], [])

    def test_an_asked_install_that_cannot_read_the_desktop_names_the_keys(self):
        # Nothing was bound and nothing was kept, so the install must not finish in
        # silence: it was asked for these chords and it says which ones are missing.
        self.stub("ryoku-hub", 'echo "ryoku-hub: desktop needs get|defaults" >&2; exit 1')
        out = self.invoke("--no-start", "--shortcuts")
        self.assertIn("Oni Helper did not add these shortcuts: SUPER + ALT + Space, SUPER + SHIFT + O", out)
        self.assertIn("Add them by hand in Ryoku Settings.", out)
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])
        # A repair is the same ask, and a receipt that already holds both chords has
        # nothing left to name.
        self.invoke("--no-start")
        receipt = self.ui.parents[1] / ".install.json"
        self.stub("ryoku-hub", 'exec python3 -I "$HOME/keybind.py" "$@"')
        receipt.write_text(json.dumps(json.loads(receipt.read_bytes()) | {"shortcuts": [self.toggle]}))
        self.stub("ryoku-hub", 'echo "ryoku-hub: desktop needs get|defaults" >&2; exit 1')
        self.assertIn(self.open[0], self.shortcut_note("repair"))
        self.assertNotIn(self.toggle[0], self.shortcut_note("repair"))
        # An install that was asked again names only what it did not bind.
        self.assertIn(self.open[0], self.invoke("--no-start", "--shortcuts"))

    def test_a_first_update_from_a_bare_install_keeps_its_new_chords(self):
        # The niri-era slash chord is migrated by an update that was never asked
        # for shortcuts, because the pair it holds is not the recorded one.
        self.invoke("--no-start", "--shortcuts")
        receipt = self.ui.parents[1] / ".install.json"
        old = ["SUPER + slash", self.toggle[1]]
        receipt.write_text(json.dumps(json.loads(receipt.read_bytes()) | {"shortcuts": [old, self.open]}))
        self.binds.write_text(json.dumps([old, self.open]))
        self.invoke("--no-start")
        self.assertCountEqual(self.keybinds(), [self.toggle, self.open])

    def test_conflict_keeps_owned_slash_until_new_chord_is_available(self):
        self.invoke("--no-start")
        receipt = self.ui.parents[1] / ".install.json"
        old = ["SUPER + slash", self.toggle[1]]
        self.binds.write_text(json.dumps([old, self.open]))
        receipt.write_text(json.dumps(json.loads(receipt.read_bytes()) | {"shortcuts": [old, self.open]}))
        self.env["TAKEN"] = self.toggle[0]
        self.assertIn(self.toggle[0], self.invoke("--no-start"))
        self.assertEqual(self.keybinds(), [old, self.open])
        self.assertIn(old, json.loads(receipt.read_bytes())["shortcuts"])
        del self.env["TAKEN"]
        self.assertTrue(self.shortcuts("repair")["ready"])
        self.assertCountEqual(self.keybinds(), [self.toggle, self.open])

    def test_preserve_chosen_shortcut_and_unrelated_slash(self):
        self.invoke("--no-start", "--shortcuts")
        chosen = ["SUPER + ALT + T", self.toggle[1]]
        other = ["SUPER + slash", "other-app"]
        self.binds.write_text(json.dumps([chosen, other, self.open]))
        status = self.shortcuts("repair")
        self.assertTrue(status["ready"])
        self.assertEqual(status["keys"], chosen[0])
        self.assertCountEqual(self.keybinds(), [chosen, other, self.open])
        self.invoke("--no-start", remove=True)
        self.assertCountEqual(self.keybinds(), [chosen, other])

    def test_upgrade_keeps_niri_shortcuts_on_an_older_desktop(self):
        # A desktop without `desktop keybind` must not break Ryoni's Install button
        self.stub("ryoku-hub", 'echo "ryoku-hub: desktop needs get|defaults" >&2; exit 1')
        self.legacy()
        kept = self.user.read_bytes()
        self.invoke("--no-start")
        self.assertEqual(self.user.read_bytes(), kept)
        self.assertTrue(self.binary.is_file())
        self.assertIn("this desktop cannot take them yet", self.invoke("--no-start"))
        self.assertIn("Kept the earlier", self.invoke("--no-start", "--shortcuts"))

    def test_taken_keys_finish_the_install_and_report(self):
        for taken in ("SUPER + ALT + Space", "SUPER + SHIFT + O"):
            self.env["TAKEN"] = taken
            stderr = self.invoke("--shortcuts")
            self.assertIn("did not add", stderr)
            self.assertIn(taken, stderr)
            self.assertTrue(self.binary.is_file())
            kept = self.open if taken == "SUPER + ALT + Space" else self.toggle
            self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"], kept])
            self.invoke("--no-start", remove=True)
            self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])
        self.env["TAKEN"] = "SUPER + ALT + Space,SUPER + SHIFT + O"
        self.assertIn("did not add", self.invoke("--shortcuts"))
        self.assertTrue(self.binary.is_file())
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])

    def test_edited_legacy_or_unowned_config_is_untouched(self):
        self.legacy()
        edited = self.user.read_text().replace('"open"', '"other"')
        self.user.write_text(edited)
        self.assertIn("have been edited", self.invoke("--no-start", fail=True))
        # a refused upgrade takes back the binds it added: no receipt would own them
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])
        self.legacy()
        self.env["OWNER"] = "generated"
        refusal = self.invoke("--no-start", fail=True)
        self.assertIn("Ryoku does not let this account change", refusal)
        self.assertNotIn(str(self.home), refusal, "an absolute path is not a message")
        self.assertIn("Mod+Shift+O", self.user.read_text())
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])

    def test_owner_refusal_names_the_desktop_not_the_subprocess(self):
        # Ryoni shows the installer's last line, so a refusal must read as words.
        self.stub("ryoku", 'echo "ryoku $*" >> "$HOME/calls"\nexit 1')
        error = self.invoke("--no-start", fail=True)
        self.assertIn("Ryoku did not answer whether this account owns", error)
        self.assertIn("your own Ryoku session", error)
        self.assertNotIn(str(self.home), error, "an absolute path is not a message")
        self.assertNotIn("returned non-zero exit status", error)
        self.assertFalse(self.binary.exists())

    def test_a_failed_tool_call_is_not_the_python_repr(self):
        # systemctl failing reached the owner as Command '[...]' returned ...
        self.stub("systemctl", 'echo "systemctl $*" >> "$HOME/calls"\nexit 5')
        error = self.invoke("--shortcuts", fail=True)
        self.assertIn("Oni Helper could not run systemctl --user", error)
        self.assertNotIn("non-zero exit status", error)

    def test_do_not_write_through_ui_symlink(self):
        elsewhere = self.home / "elsewhere"
        elsewhere.mkdir()
        self.ui.parents[1].mkdir(parents=True)
        self.ui.parent.symlink_to(elsewhere)
        self.invoke("--no-start", fail=True)
        self.assertFalse(self.binary.exists())
        self.assertEqual(list(elsewhere.iterdir()), [])

    def test_a_strangers_program_stops_the_first_install(self):
        self.binary.parent.mkdir(parents=True)
        self.binary.write_text("other")
        said = self.invoke("--shortcuts", fail=True).strip()
        # Ryoni shows this line only when it is a plain sentence without a path
        self.assertRegex(said, r"^[A-Z][\w' ,.:;-]{4,298}\.$")
        self.assertIn("another oni-helper", said)
        self.assertEqual((self.binary.read_text(), self.kept(), self.ui.exists()), ("other", {}, False))
        self.assertEqual(self.keybinds(), [["SUPER + Z", "kitty"]])
        # one of ours that was cut off had put its setup.py there first
        self.ui.parents[1].mkdir(parents=True, exist_ok=True)
        (self.ui.parents[1] / "setup.py").write_text("an older one")
        self.invoke("--no-start")
        self.assertEqual(self.kept()["oni-helper"].read_text(), "other")

    def test_a_full_disk_leaves_the_program_and_keeps_it_once(self):
        self.invoke("--no-start")
        self.binary.write_text("mine")
        code = """if True:
            import sys
            sys.path.insert(0, sys.argv[1])
            sys.argv = ['setup.py', 'install', '--no-start']
            import setup
            put = setup.write
            def write(path, *rest):
                if path == setup.BINARY:
                    raise SystemExit('disk full')
                put(path, *rest)
            setup.write = write
            setup.apply(True, False, True)"""
        for _ in range(3):
            cut = subprocess.run([sys.executable, "-c", code, ROOT / "packaging"], env=self.env, capture_output=True, text=True)
            self.assertIn("disk full", cut.stderr)
            self.assertEqual(self.binary.read_text(), "mine")
        self.invoke("--no-start")
        self.assertNotEqual(self.binary.read_text(), "mine")
        folders = list((self.home / ".local/share/oni-helper-kept").iterdir())
        self.assertEqual([p.read_text() for f in folders for p in f.rglob("*") if p.is_file()], ["mine"])

    def test_a_shortcut_the_user_changed_is_theirs(self):
        self.invoke("--shortcuts")
        edited = ["SUPER + ALT + Space", "other"]
        self.binds.write_text(json.dumps([edited, self.open]))
        self.invoke(remove=True)
        self.assertEqual(self.keybinds(), [edited])
        self.assertFalse(self.service.is_file())


if __name__ == "__main__":
    unittest.main()
