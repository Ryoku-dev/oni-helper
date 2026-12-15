import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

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
        self.env = dict(os.environ, HOME=str(self.home), PATH=f"{self.home}:{os.environ['PATH']}")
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
        if not shutil.which("niri"):
            self.stub("niri", 'test -f "$3"')

    def stub(self, name, command):
        path = self.home / name
        path.write_text("#!/bin/sh\nset -eu\n" + command + "\n")
        path.chmod(0o755)

    def invoke(self, *args, remove=False, fail=False):
        script = ROOT / ("uninstall.sh" if remove else "install.sh")
        result = subprocess.run([script, *args], cwd=self.home, env=self.env, capture_output=True, text=True)
        self.assertEqual(bool(result.returncode), fail, result.stderr)
        return result.stderr

    def test_files_only_install_update_and_remove(self):
        self.invoke("--no-start", "--shortcuts")
        self.invoke("--no-start", "--shortcuts")
        self.assertTrue(os.access(self.binary, os.X_OK))
        self.assertEqual(self.ui.read_bytes(), (ROOT / "ui/shell.qml").read_bytes())
        self.assertIn("ExecStart=%h/.local/bin/oni-helper serve", self.service.read_text())
        self.assertIn(f'Alt+Alt_R repeat=false {{ spawn "{self.binary}" "tap"; }}', self.user.read_text())
        self.assertEqual(self.user.read_text().count("Mod+Shift+O"), 1)
        config = self.home / ".config/oni-helper/model.env"
        config.parent.mkdir(parents=True)
        config.write_text("ONI_HELPER_MODEL=example")
        data = self.ui.parents[1] / "excerpts.json"
        data.write_text("[]")
        self.user.write_bytes(self.user.read_bytes() + b"\n// user addition\n")
        self.invoke("--no-start", remove=True)
        self.invoke("--no-start", remove=True)
        self.assertEqual(self.user.read_bytes(), self.original + b"\n// user addition\n")
        for path in (self.binary, self.ui, self.service):
            self.assertFalse(path.exists())
        self.assertEqual(config.read_text(), "ONI_HELPER_MODEL=example")
        self.assertEqual(data.read_text(), "[]")
        log = self.log.read_text()
        self.assertIn(f"ryoku owner {self.user}", log)
        self.assertNotIn("systemctl", log)
        self.assertNotIn("reload", log)

    def test_service_lifecycle_without_shortcuts(self):
        self.invoke()
        self.assertEqual(self.user.read_bytes(), self.original)
        self.invoke(remove=True)
        log = self.log.read_text()
        for action in ("enable", "restart", "disable --now"):
            self.assertIn(f"systemctl --user {action} oni-helper.service", log)
        self.assertNotIn("user.kdl", log)

    def test_live_niri_watches_includes_without_a_reload_action(self):
        self.invoke("--shortcuts")
        self.assertIn("Alt+Alt_R", self.user.read_text())
        self.invoke(remove=True)
        self.assertEqual(self.original, self.user.read_bytes())
        self.assertNotIn("wm act config.reload", self.log.read_text())

    def test_refuse_conflicts_before_install(self):
        for key in ("Alt+Alt_R", "Mod+Shift+O", "Shift+Super+o"):
            (self.niri / "rebinds.kdl").write_text(f'binds {{ {key} {{ spawn "other"; }}; }}\n')
            self.assertIn("already in use", self.invoke("--shortcuts", fail=True))
            self.assertEqual(self.user.read_bytes(), self.original)
            self.assertFalse(self.binary.exists())

    def test_invalid_or_unowned_config_is_untouched(self):
        self.stub("niri", 'echo "invalid config" >&2; exit 1')
        self.assertIn("invalid config", self.invoke("--shortcuts", fail=True))
        self.env["OWNER"] = "generated"
        self.assertIn("does not authorize", self.invoke("--shortcuts", fail=True))
        self.assertEqual(self.user.read_bytes(), self.original)
        self.assertFalse(self.service.exists())

    def test_do_not_write_through_ui_symlink(self):
        elsewhere = self.home / "elsewhere"
        elsewhere.mkdir()
        self.ui.parents[1].mkdir(parents=True)
        self.ui.parent.symlink_to(elsewhere)
        self.invoke("--no-start", fail=True)
        self.assertFalse(self.binary.exists())
        self.assertEqual(list(elsewhere.iterdir()), [])

    def test_refuse_foreign_files_and_local_changes(self):
        self.binary.parent.mkdir(parents=True)
        self.binary.write_text("other")
        self.invoke("--shortcuts", fail=True)
        self.assertEqual(self.binary.read_text(), "other")
        self.assertEqual(self.user.read_bytes(), self.original)
        self.binary.unlink()
        self.invoke("--shortcuts")
        changed = self.user.read_text().replace('"tap"', '"other"')
        self.user.write_text(changed)
        self.invoke(remove=True, fail=True)
        self.assertEqual(self.user.read_text(), changed)
        self.assertTrue(self.service.is_file())


if __name__ == "__main__":
    unittest.main()
