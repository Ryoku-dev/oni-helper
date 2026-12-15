import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "register.py"


class Registration(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        home = Path(temp.name) / "test user's dir"
        self.env = dict(os.environ, HOME=str(home), XDG_CONFIG_HOME=str(home / "config"))
        self.root = home / "config/chromium/NativeMessagingHosts"
        self.root.mkdir(parents=True)
        self.manifest = self.root / "ryoku_theme.json"
        self.binary = home / "oni helper"
        self.binary.write_text('#!/bin/sh\nprintf "%s\\n" "$@"\n')
        self.binary.chmod(0o700)

    def run_script(self, *args, ok=True):
        result = subprocess.run([SCRIPT, *args], env=self.env, capture_output=True, text=True)
        self.assertEqual(result.returncode == 0, ok, result)

    def test_restore_existing(self):
        old = b'{"path":"previous host"}\n'
        self.manifest.write_bytes(old)
        self.run_script("install", self.binary)
        self.run_script("install", self.binary)
        doc = json.loads(self.manifest.read_text())
        self.assertEqual(doc["allowed_origins"], ["chrome-extension://anelliohcjmclnbdmacmnnbjoogpifaa/"])
        launcher = Path(doc["path"])
        args = subprocess.check_output([launcher, "chrome-extension://test/"], text=True, env=self.env)
        self.assertEqual(args, "browser-host\nchrome-extension://test/\n")
        self.run_script("remove")
        self.run_script("remove")
        self.assertEqual(self.manifest.read_bytes(), old)
        self.assertEqual(list(self.root.iterdir()), [self.manifest])

    def test_remove_new(self):
        self.run_script("install", self.binary)
        self.run_script("remove")
        self.assertEqual(list(self.root.iterdir()), [])

    def test_dont_overwrite_external_change(self):
        self.manifest.write_text("existing")
        self.run_script("install", self.binary)
        self.manifest.write_text("someone else")
        self.run_script("remove", ok=False)
        self.run_script("install", self.binary, ok=False)
        self.assertEqual(self.manifest.read_text(), "someone else")
        self.assertEqual((self.root / ".ryoku_theme.before-oni-helper").read_text(), "existing")

    def test_reject_symlink(self):
        self.manifest.symlink_to(self.binary)
        self.run_script("install", self.binary, ok=False)
        self.assertTrue(self.manifest.is_symlink())

    def test_firefox(self):
        self.run_script("install", self.binary, "--browser", "firefox")
        manifest = Path(self.env["HOME"]) / ".mozilla/native-messaging-hosts/ryoku_theme.json"
        self.assertEqual(json.loads(manifest.read_text())["allowed_extensions"], ["ryoku-theme@ryoku.arch"])
        self.run_script("remove", "--browser", "firefox")
        self.assertFalse(manifest.exists())


if __name__ == "__main__":
    unittest.main()
