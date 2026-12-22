import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
import types
import unittest
import zipfile
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "register.py"
sys.path.insert(0, str(SCRIPT.parent))

import register


class RestartWording(unittest.TestCase):
    # Ryoni's browser row (desktop/electron/oni-browser-controls.mts) says the same
    # words; change both together or the row and this notice disagree.
    def test_restart_step_wording_matches_the_ryoni_row(self):
        src = SCRIPT.read_text()
        self.assertIn("turn on Help with selections.", src)
        self.assertIn('"Confirm the extension when prompted."', src)
        self.assertNotIn("Allow selections in the Ryoku menu", src)


class SignedReleases(unittest.TestCase):
    def test_signed_builds_ship_exactly_the_reviewed_extension(self):
        root = SCRIPT.parent
        for engine, suffix in (("chromium", "crx"), ("firefox", "xpi")):
            manifest = (root / f"manifest.{engine}.json").read_bytes()
            version = json.loads(manifest)["version"]
            package = root / "packages" / f"ryoku-{version}.{suffix}"
            self.assertIn(hashlib.sha256(package.read_bytes()).hexdigest(), SCRIPT.read_text())
            with zipfile.ZipFile(package) as archive:
                names = set(archive.namelist())
                src = [p for p in (root / "src").iterdir() if p.is_file()]
                self.assertEqual({n for n in names if not n.startswith("META-INF/")},
                                 {"manifest.json", *("src/" + p.name for p in src)})
                self.assertEqual(json.loads(archive.read("manifest.json")), json.loads(manifest))
                for path in src:
                    self.assertEqual(archive.read("src/" + path.name), path.read_bytes(), path)
                if suffix == "xpi":
                    self.assertIn("META-INF/mozilla.rsa", names)
                else:
                    self.assertEqual(package.read_bytes()[:4], b"Cr24")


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
        result = subprocess.run([SCRIPT, *args], env=self.env, capture_output=True, text=True, check=False)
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

    def test_move_legacy_executable_without_replacing_edited_launchers(self):
        self.run_script("install", self.binary)
        moved = self.binary.with_name("new binary")
        self.binary.rename(moved)
        self.run_script("install", moved)
        launcher = self.root / "oni-helper-browser-host"
        custom = launcher.read_bytes() + b"# custom\n"
        launcher.write_bytes(custom)
        self.run_script("remove", ok=False)
        self.assertEqual(launcher.read_bytes(), custom)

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


class HubTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix="oni helper ")
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name)
        self.config = self.home / "config"
        self.bin = self.home / ".local/bin"
        self.bin.mkdir(parents=True)
        self.env = dict(os.environ, HOME=str(self.home), XDG_CONFIG_HOME=str(self.config), PATH=str(self.bin))
        self.binary = self.bin / "oni-helper"
        self.binary.write_text("#!/bin/sh\nexit 0\n")
        self.binary.chmod(0o755)
        self.base = self.home / ".local/share/oni-helper/browser"
        self.dist = self.base / "dist"
        for family in ("firefox", "chromium"):
            folder = self.dist / family
            shutil.copytree(SCRIPT.parent / "src", folder / "src")
            shutil.copyfile(SCRIPT.parent / f"manifest.{family}.json", folder / "manifest.json")
        shutil.copyfile(SCRIPT, self.base / "register.py")
        self.external = self.config / "chromium/External Extensions/anelliohcjmclnbdmacmnnbjoogpifaa.json"

    def hub(self, *args, ok=True, signed=None, image_digest=None):
        command = [sys.executable, "-I", "register.py", "hub"]
        if signed is not None or image_digest is not None:
            setup = ("register.known_crx = lambda: register.external_record(register.CRX, '1.1.0')"
                     if signed else "register.known_crx = lambda: None")
            if image_digest:
                setup = f"register.PACKAGES = [(register.IMAGE_CRX, register.os.getuid(), '1.2.0', {image_digest!r})]"
            command = [sys.executable, "-B", "-c", f"import register, sys; {setup}; register.hub(sys.argv[1:])"]
        result = subprocess.run([*command, *args], cwd=self.base, env=self.env, capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode == 0, ok, result)
        if not ok:
            self.assertTrue(result.stderr.strip())
            self.assertNotIn("Traceback", result.stderr)
        doc = json.loads(result.stdout)
        return {b["id"]: b for b in doc["browsers"]}

    def signed_packages(self):
        shutil.copytree(SCRIPT.parent / "packages", self.base / "packages")

    def desktop(self, browser):
        self.default(browser)
        root = self.home / "Browser Files" / browser
        root.mkdir(parents=True)
        (root / "application.ini").write_text("[App]\nName=" + browser)
        exe = root / browser
        exe.write_text("#!/bin/sh\ntouch 'should never start'\n")
        exe.chmod(0o755)
        (self.bin / browser).symlink_to(exe)
        return root / "distribution/policies.json"

    def default(self, browser):
        xdg = self.bin / "xdg-settings"
        xdg.write_text(f"#!/bin/sh\necho {browser}.desktop\n")
        xdg.chmod(0o755)

    def test_default_system_gecko_asks_ryoku_for_the_signed_policy(self):
        self.signed_packages()
        ryoku = self.bin / "ryoku"
        # Only the stub directory is on PATH, so this fake uses shell builtins.
        # An install leaves <name>-on; a remove leaves <name>-off instead.
        ryoku.write_text("""#!/bin/sh
name=$3
if [ "$1$2" = "browserinstall" ]; then
    echo "$*" >> "$HOME/requests"; : > "$HOME/$name-on"
elif [ "$1$2" = "browserremove" ]; then
    echo "$*" >> "$HOME/requests"; : > "$HOME/$name-off"
elif [ "$1$2" != "browserstatus" ]; then
    exit 4
fi
if [ -e "$HOME/$name-on" ] && [ ! -e "$HOME/$name-off" ]; then
    echo '{"available":true,"installed":true}'
else
    echo '{"available":true,"installed":false}'
fi
""")
        ryoku.chmod(0o755)
        for browser in ("firefox", "zen"):
            with self.subTest(browser=browser):
                self.default(browser)
                (self.bin / browser).symlink_to("/usr/bin/false")
                self.assertTrue(self.hub("list")[browser]["automatic"])
                row = self.hub("setup")[browser]
                self.assertTrue(row["pending"] and row["registered"])
                self.hub("setup")
        self.assertEqual((self.home / "requests").read_text().split(), "browser install firefox browser install zen".split())
        row = self.hub("remove", "firefox")["firefox"]
        self.assertFalse(row["installed"])
        self.assertTrue(row["registered"] is False)
        self.assertEqual((self.home / "requests").read_text().splitlines()[-1], "browser remove firefox")

    def test_default_zen_signed_policy_is_reversible_and_never_launches_a_browser(self):
        self.signed_packages()
        policy = self.desktop("zen")
        policy.parent.mkdir()
        original = {"policies": {"DisableTelemetry": True, "ExtensionSettings": {"other": {"installation_mode": "allowed"}}}}
        policy.write_text(json.dumps(original))
        for _ in range(2):
            rows = self.hub("setup")
            self.assertTrue(rows["zen"]["default"] and rows["zen"]["pending"] and rows["zen"]["registered"])
            self.assertFalse(rows["chromium"]["registered"])
        self.assertFalse((self.base / "should never start").exists())
        data = json.loads(policy.read_text())
        settings = data["policies"]["ExtensionSettings"]
        self.assertEqual(settings["other"], original["policies"]["ExtensionSettings"]["other"])
        entry = settings["ryoku-theme@ryoku.arch"]
        self.assertEqual(entry["installation_mode"], "normal_installed")
        self.assertEqual(entry["install_url"], next((self.base / "packages").glob("*.xpi")).as_uri())
        self.hub("remove", "zen")
        self.assertEqual(json.loads(policy.read_text()), original)
        self.hub("setup")
        self.assertEqual(json.loads(policy.read_text()), original, "an automatic repair overrode an explicit disconnect")
        self.hub("install", "zen")
        policy.write_text(policy.read_text().replace("normal_installed", "blocked"))
        self.hub("remove", "zen")
        self.assertIn("blocked", policy.read_text())

    def bump_package(self, suffix):
        old = self.base / f"packages/ryoku-1.3.0.{suffix}"
        new = old.with_name(f"ryoku-1.4.0.{suffix}")
        old.rename(new)
        script = self.base / "register.py"
        script.write_text(script.read_text().replace('VERSION = "1.3.0"', 'VERSION = "1.4.0"'))
        return new

    def test_setup_repairs_a_missing_gecko_entry_only_for_the_default_browser(self):
        self.signed_packages()
        stale = self.desktop("firefox")
        self.hub("setup")
        marker = self.base / ".policy-firefox"
        saved = marker.read_bytes()
        original = '{"policies":{"ExtensionSettings":{"other":{"installation_mode":"allowed"}}}}'
        stale.write_text(original)

        current = self.desktop("zen")
        self.assertTrue(self.hub("setup")["zen"]["pending"])
        self.assertTrue(current.is_file())
        self.assertEqual(stale.read_text(), original)
        self.assertEqual(marker.read_bytes(), saved)

        stale.unlink()
        stale.parent.rmdir()
        self.default("firefox")
        self.assertTrue(self.hub("setup")["firefox"]["pending"])
        self.assertEqual(json.loads(stale.read_text())["policies"]["ExtensionSettings"]["ryoku-theme@ryoku.arch"],
                         json.loads(saved)["entry"])

    def test_setup_continues_after_a_browser_conflict(self):
        self.signed_packages()
        policy = self.desktop("zen")
        self.hub("setup")
        self.desktop("chromium")
        launcher = self.external.parent.parent / "NativeMessagingHosts/oni-helper-browser-host"
        launcher.parent.mkdir(parents=True)
        launcher.write_text("edited launcher")
        new = self.bump_package("xpi")
        self.assertTrue(self.hub("setup")["zen"]["pending"])
        self.assertIn(new.as_uri(), policy.read_text())
        self.assertEqual(launcher.read_text(), "edited launcher")

    def test_setup_migrates_owned_gecko_policy_after_a_version_bump(self):
        self.signed_packages()
        policy = self.desktop("zen")
        self.hub("setup")
        new = self.bump_package("xpi")
        rows = self.hub("setup")
        entry = json.loads(policy.read_text())["policies"]["ExtensionSettings"]["ryoku-theme@ryoku.arch"]
        self.assertEqual(entry["install_url"], new.as_uri())
        self.assertEqual(entry["default_area"], "navbar")
        marker = json.loads((self.base / ".policy-zen").read_text())
        self.assertEqual(marker, {"file": str(policy), "entry": entry})
        self.assertTrue(rows["zen"]["pending"])
        self.hub("remove", "zen")
        self.assertNotIn("ryoku-theme@ryoku.arch", policy.read_text())

    def test_disconnect_can_remove_an_old_gecko_policy_without_the_old_xpi(self):
        self.signed_packages()
        policy = self.desktop("firefox")
        self.hub("setup")
        self.bump_package("xpi")
        self.hub("remove", "firefox")
        self.assertNotIn("ryoku-theme@ryoku.arch", policy.read_text())
        self.assertFalse((self.base / ".policy-firefox").exists())

    def test_current_gecko_policy_matches_what_older_installers_remove(self):
        self.signed_packages()
        policy = self.desktop("zen")
        self.hub("setup")
        released_entry = {"installation_mode": "normal_installed",
                          "install_url": (self.base / "packages/ryoku-1.3.0.xpi").as_uri()}
        entry = json.loads(policy.read_text())["policies"]["ExtensionSettings"]["ryoku-theme@ryoku.arch"]
        self.assertEqual(entry, released_entry)
        marker = self.base / ".policy-zen"
        self.assertEqual(marker.read_bytes(), json.dumps({"file": str(policy), "entry": released_entry},
                                                        sort_keys=True).encode())
        manifest = json.loads((self.dist / "firefox/manifest.json").read_text())
        self.assertEqual(manifest["browser_action"].get("default_area"), "navbar")

    def test_zen_keeps_conflicts_and_requires_real_signed_bytes(self):
        self.signed_packages()
        policy = self.desktop("zen")
        policy.parent.mkdir()
        conflict = '{"policies":{"ExtensionSettings":{"ryoku-theme@ryoku.arch":{"installation_mode":"blocked"}}}}'
        policy.write_text(conflict)
        self.assertFalse(self.hub("install", "zen")["zen"]["automatic"])
        self.assertEqual(policy.read_text(), conflict)
        policy.unlink()
        target = self.home / "unrelated"
        target.write_text("{}")
        policy.symlink_to(target)
        self.assertFalse(self.hub("install", "zen")["zen"]["automatic"])
        self.assertEqual(target.read_text(), "{}")
        policy.unlink()
        next((self.base / "packages").glob("*.xpi")).write_bytes(b"fake")
        self.assertFalse(self.hub("install", "zen")["zen"]["automatic"])
        self.assertFalse(policy.exists())

    def test_setup_upgrades_a_known_chromium_record_and_restores_it(self):
        self.signed_packages()
        self.desktop("chromium")
        self.external.parent.mkdir(parents=True)
        old = json.dumps({"external_crx": str(self.base / "ryoku-1.2.0.crx"), "external_version": "1.2.0"}, indent=2)
        self.external.write_text(old)
        for _ in range(2):
            row = self.hub("setup")["chromium"]
            self.assertTrue(row["pending"] and row["automatic"] and row["registered"])
            self.assertEqual(json.loads(self.external.read_text())["external_version"], "1.3.0")
        new = self.bump_package("crx")
        self.assertTrue(self.hub("setup")["chromium"]["pending"])
        self.assertEqual(json.loads(self.external.read_text()),
                         {"external_version": "1.4.0", "external_crx": str(new)})
        self.assertTrue(self.external.samefile(self.external.with_name(".oni-helper-external")))
        self.hub("remove", "chromium")
        self.assertEqual(self.external.read_text(), old)

    def test_setup_upgrades_each_earlier_system_chromium_record(self):
        self.signed_packages()
        self.desktop("chromium")
        self.external.parent.mkdir(parents=True)
        for version in ("1.1.0", "1.2.0"):
            with self.subTest(version=version):
                old = json.dumps({"external_crx": "/usr/share/ryoku/browser/ryoku-theme.crx",
                                  "external_version": version})
                self.external.write_text(old)
                self.assertTrue(self.hub("setup")["chromium"]["pending"])
                self.assertEqual(json.loads(self.external.read_text())["external_version"], "1.3.0")
                self.hub("remove", "chromium")
                self.assertEqual(self.external.read_text(), old)
                (self.base / ".disconnected-chromium").unlink()

    def test_disconnect_removes_owned_old_chromium_registration_without_a_crx(self):
        self.signed_packages()
        self.desktop("chromium")
        self.hub("setup")
        self.bump_package("crx").unlink()
        self.hub("remove", "chromium")
        self.assertFalse(self.external.exists())
        self.assertFalse(self.external.with_name(".oni-helper-external").exists())

    def test_setup_and_disconnect_preserve_a_separately_replaced_chromium_record(self):
        self.signed_packages()
        self.desktop("chromium")
        self.hub("setup")
        data = self.external.read_bytes()
        self.external.unlink()
        self.external.write_bytes(data)
        self.bump_package("crx")
        self.assertFalse(self.hub("setup")["chromium"]["automatic"])
        self.hub("remove", "chromium")
        self.assertEqual(self.external.read_bytes(), data)
        self.assertFalse(self.external.with_name(".oni-helper-external").exists())

    def test_setup_migrates_only_an_owned_gecko_policy_with_browser_selections_off(self):
        self.signed_packages()
        policy = self.desktop("zen")
        self.hub("setup")
        manifest = self.home / ".mozilla/native-messaging-hosts/ryoku_theme.json"
        manifest.unlink()
        foreign = self.desktop("firefox")
        foreign.parent.mkdir()
        existing = policy.read_bytes()
        foreign.write_bytes(existing)
        (self.config / "oni-helper").mkdir(parents=True)
        (self.config / "oni-helper/settings.json").write_text(
            '{"on":true,"helper":{"on":true,"browser":false}}')
        new = self.bump_package("xpi")
        self.assertTrue(self.hub("setup")["zen"]["pending"])
        self.assertIn(new.as_uri(), policy.read_text())
        self.assertEqual(foreign.read_bytes(), existing)
        self.assertFalse((self.base / ".policy-firefox").exists())
        self.assertFalse(manifest.exists())

    def test_setup_honors_disabled_browser_and_unknown_default(self):
        self.signed_packages()
        policy = self.desktop("zen")
        (self.config / "oni-helper").mkdir(parents=True)
        settings = self.config / "oni-helper/settings.json"
        for master, browser in [(False, True), (True, False)]:
            settings.write_text(json.dumps({"on": master, "helper": {"on": True, "browser": browser}}))
            self.assertFalse(self.hub("setup")["zen"]["registered"])
            self.assertFalse(policy.exists())
        settings.unlink()
        (self.bin / "xdg-settings").write_text("#!/bin/sh\necho not-zen.desktop\n")
        self.assertFalse(self.hub("setup")["zen"]["registered"])
        self.assertFalse(policy.exists())

    def test_detect_profiles_and_open_only_the_selected_browser(self):
        (self.config / "zen").mkdir(parents=True)
        browser = self.bin / "brave-browser"
        browser.write_text('#!/bin/sh\necho "$*" > "$HOME/opened"\n')
        browser.chmod(0o755)
        rows = self.hub("list")
        self.assertEqual(len(rows), 8)
        self.assertEqual(set(list(rows)[:2]), {"zen", "brave"})
        self.assertTrue(rows["zen"]["available"])
        self.assertFalse(rows["chromium"]["available"])
        self.assertEqual(Path(rows["zen"]["path"]), self.dist / "firefox/manifest.json")
        self.assertEqual(Path(rows["brave"]["path"]), self.dist / "chromium")
        self.assertFalse(rows["brave"]["automatic"])
        self.hub("open", "zen", ok=False)
        self.hub("open", "../brave-browser", ok=False)
        self.assertFalse((self.home / "opened").exists())
        self.hub("open", "brave")
        self.assertEqual((self.home / "opened").read_text().strip(), "brave://extensions/")

    def test_flatpak_browsers_show_with_their_reason(self):
        (self.home / ".var/app/app.zen_browser.zen").mkdir(parents=True)
        (self.home / ".var/app/org.mozilla.firefox").mkdir(parents=True)
        rows = self.hub("list")
        for browser in ("zen", "firefox"):
            self.assertTrue(rows[browser]["available"], browser)
            self.assertIn("Flatpak", rows[browser]["reason"])
            self.assertFalse(rows[browser]["automatic"])
        self.assertEqual(rows["chromium"]["reason"], "")
        (self.bin / "zen").write_text("#!/bin/sh\nexit 0\n")
        (self.bin / "zen").chmod(0o755)
        self.assertEqual(self.hub("list")["zen"]["reason"], "")

    def test_native_host_is_separate_from_the_extension(self):
        profile = self.config / "microsoft-edge/Profile 1/Extensions" / self.external.stem / "1.1.0_0"
        profile.mkdir(parents=True)
        shutil.copyfile(self.dist / "chromium/manifest.json", profile / "manifest.json")
        rows = self.hub("install", "microsoft-edge")
        self.assertTrue(rows["microsoft-edge"]["registered"])
        self.assertFalse(rows["microsoft-edge"]["installed"])
        self.assertFalse(rows["chromium"]["registered"])
        shutil.copytree(self.dist / "chromium/src", profile / "src")
        self.assertTrue(self.hub("list")["microsoft-edge"]["installed"])
        self.binary.chmod(0o600)
        self.assertFalse(self.hub("list")["microsoft-edge"]["registered"])
        self.binary.chmod(0o755)
        launcher = self.config / "microsoft-edge/NativeMessagingHosts/oni-helper-browser-host"
        changed = launcher.read_text() + "# custom"
        launcher.write_text(changed)
        self.assertFalse(self.hub("list")["microsoft-edge"]["registered"])
        self.hub("remove", "microsoft-edge", ok=False)
        self.hub("install", "microsoft-edge", ok=False)
        self.assertEqual(launcher.read_text(), changed)

    def test_firefox_family_shares_a_host_but_has_separate_extension_state(self):
        xpi = self.home / ".zen/person/extensions/ryoku-theme@ryoku.arch.xpi"
        xpi.parent.mkdir(parents=True)
        with zipfile.ZipFile(xpi, "w") as archive:
            for path in (self.dist / "firefox").rglob("*"):
                archive.write(path, path.relative_to(self.dist / "firefox"))
        rows = self.hub("install", "zen")
        self.assertTrue(rows["zen"]["installed"])
        self.assertFalse(rows["firefox"]["installed"])
        self.assertTrue(rows["librewolf"]["registered"])
        self.assertFalse(self.hub("remove", "firefox")["zen"]["registered"])
        self.assertTrue(xpi.is_file())

    def test_do_not_offer_a_broken_extension_path(self):
        (self.dist / "firefox/src/popup.html").unlink()
        self.assertEqual(self.hub("list", ok=False), {})
        self.assertEqual(self.hub("install", "firefox", ok=False), {})
        self.assertFalse((self.home / ".mozilla/native-messaging-hosts").exists())

    def test_conflict_rolls_back_a_pending_install(self):
        root = self.config / "chromium/NativeMessagingHosts"
        root.mkdir(parents=True)
        launcher = root / "oni-helper-browser-host"
        launcher.write_text("other launcher")
        self.hub("install", "chromium", signed=True, ok=False)
        self.assertEqual(launcher.read_text(), "other launcher")
        self.assertFalse(self.external.exists())

    def test_signed_image_bundle_uses_only_the_pinned_digest(self):
        bundle = self.base / "ryoku-1.2.0.crx"
        bundle.write_bytes(b"test signed bundle")
        digest = hashlib.sha256(bundle.read_bytes()).hexdigest()
        bundle.chmod(0o666)
        self.assertFalse(self.hub("list", image_digest=digest)["chromium"]["automatic"])
        bundle.chmod(0o600)
        rows = self.hub("install", "chromium", image_digest=digest)
        self.assertTrue(rows["chromium"]["pending"])
        self.assertEqual(json.loads(self.external.read_bytes()),
                         {"external_crx": str(bundle), "external_version": "1.2.0"})
        bundle.write_bytes(b"other extension")
        self.assertFalse(self.hub("list", image_digest=digest)["chromium"]["automatic"])
        self.hub("remove", "chromium", image_digest=digest)
        self.assertFalse(self.external.exists())

    def test_automatic_only_for_verified_package_and_preserve_existing_external_record(self):
        rows = self.hub("install", "chromium", signed=False)
        self.assertFalse(rows["chromium"]["automatic"])
        self.assertFalse(rows["chromium"]["installed"])
        self.assertFalse(self.external.exists())
        rows = self.hub("install", "chromium", signed=True)
        self.assertTrue(rows["chromium"]["automatic"])
        self.assertTrue(rows["chromium"]["installed"])
        self.assertTrue(rows["chromium"]["pending"])
        data = self.external.read_bytes()
        self.hub("install", "chromium", signed=True)
        profile = self.config / "chromium/Default/Extensions" / self.external.stem / "1.1.0_0"
        shutil.copytree(self.dist / "chromium", profile)
        rows = self.hub("list", signed=True)
        self.assertFalse(rows["chromium"]["pending"])
        self.assertTrue(rows["chromium"]["installed"])
        self.hub("remove", "chromium", signed=False)
        self.assertFalse(self.external.exists())
        self.external.write_bytes(data)
        self.hub("install", "chromium", signed=True)
        self.hub("remove", "chromium", signed=True)
        self.assertEqual(self.external.read_bytes(), data)
        self.external.write_text("other owner")
        rows = self.hub("install", "chromium", signed=True)
        self.assertFalse(rows["chromium"]["automatic"])
        self.assertEqual(self.external.read_text(), "other owner")


    # --- the root-owned system policy -------------------------------------------
    # A Firefox or Zen from the distribution is set up by `ryoku browser`, which
    # waits for a typed administrator password. The uninstaller, the Disconnect row
    # and the report of what is left all have to survive that.

    SYSTEM_STUB = """#!/bin/sh
name=$3
case "$1$2" in
  browserinstall) echo "$*" >> "$HOME/requests"; : > "$HOME/$name-on";;
  browserremove) echo "$*" >> "$HOME/requests"
      [ "${ONI_REFUSE_REMOVE:-}" = 1 ] && exit 1
      : > "$HOME/$name-off";;
  browserstatus) :;;
  *) exit 4;;
esac
if [ -e "$HOME/$name-on" ] && [ ! -e "$HOME/$name-off" ]; then
  echo '{"available":true,"installed":true}'
else
  echo '{"available":true,"installed":false}'
fi
"""

    def system_ryoku(self, **env):
        ryoku = self.bin / "ryoku"
        ryoku.write_text(self.SYSTEM_STUB)
        ryoku.chmod(0o755)
        self.env.update(env)

    def system_browser(self, browser="firefox"):
        self.signed_packages()
        self.default(browser)
        (self.bin / browser).symlink_to("/usr/bin/false")

    def requests(self):
        # A run that asked root for nothing leaves no file at all.
        path = self.home / "requests"
        return path.read_text().splitlines() if path.exists() else []

    def hub_message(self, *args):
        command = [sys.executable, "-I", "register.py", "hub", *args]
        result = subprocess.run(command, cwd=self.base, env=self.env, capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode, 0, result)
        return json.loads(result.stdout)["message"]

    def cleanup(self, ok=True):
        result = subprocess.run([sys.executable, "-I", "register.py", "cleanup"], cwd=self.base,
                                env=self.env, capture_output=True, text=True, check=False)
        self.assertEqual(result.returncode == 0, ok, result)
        self.assertNotIn("Traceback", result.stderr)
        return result

    def test_uninstall_takes_back_the_recorded_system_policy(self):
        self.system_browser()
        self.system_ryoku()
        self.assertTrue(self.hub("setup")["firefox"]["installed"])
        self.cleanup()
        self.assertIn("browser remove firefox", self.requests())
        self.assertFalse(self.hub("list")["firefox"]["installed"])

    def test_a_refused_system_removal_says_what_remains(self):
        self.system_browser()
        self.system_ryoku(ONI_REFUSE_REMOVE="1")
        self.hub("setup")
        self.assertTrue(self.hub("remove", "firefox")["firefox"]["installed"])
        message = self.hub_message("remove", "firefox")
        self.assertNotIn("reads nothing more", message)
        self.assertIn("still holds the Ryoku extension", message)
        self.assertIn("ryoku browser remove firefox", message)

    def silent_ryoku(self):
        # A Ryoku that never answers: no JSON, no exit it means. The policy may be
        # there, and nothing here can prove that it is not.
        ryoku = self.bin / "ryoku"
        ryoku.write_text('#!/bin/sh\necho "$1 $2 $3" >> "$HOME/requests"\nexit 1\n')
        ryoku.chmod(0o755)

    def test_a_silent_read_still_asks_root_and_says_what_may_remain(self):
        self.system_browser()
        self.silent_ryoku()
        self.assertTrue(self.hub("list")["firefox"]["system"])
        note = self.cleanup().stderr
        self.assertIn("Firefox may still hold the Ryoku extension", note)
        self.assertIn("ryoku browser remove firefox", note)
        self.assertIn("browser remove firefox", self.requests())

    def test_a_silent_disconnect_names_what_may_remain(self):
        self.system_browser()
        self.silent_ryoku()
        message = self.hub_message("remove", "firefox")
        self.assertNotIn("reads nothing more", message)
        self.assertIn("Firefox may still hold the Ryoku extension", message)
        self.assertIn("ryoku browser remove firefox", message)

    def test_an_other_version_policy_is_taken_back_by_the_uninstall(self):
        self.system_browser()
        ryoku = self.bin / "ryoku"
        # installed:false, held:true: the entry names another packaged version.
        ryoku.write_text("""#!/bin/sh
echo "$1 $2 $3" >> "$HOME/requests"
if [ "$2" = remove ]; then : > "$HOME/taken-back"; fi
if [ "$2" = status ] && [ -e "$HOME/taken-back" ]; then
  echo '{"available":true,"installed":false,"held":false}'; exit 0
fi
echo '{"available":true,"installed":false,"held":true}'
""")
        ryoku.chmod(0o755)
        self.cleanup()
        self.assertIn("browser remove firefox", self.requests())
        self.assertTrue((self.home / "taken-back").exists(), "the removal never asked root")
        self.assertEqual(self.cleanup().stderr, "")

    def test_a_disconnect_after_the_package_left_still_asks_root(self):
        # Ryoni can leave with the add-on it carried while its root-owned policy
        # stays in the browser. That row is still Ryoku's, and Disconnect is still
        # the one control that finishes it, so the system state is read whatever
        # this helper's own package says.
        self.system_browser()
        self.system_ryoku()
        self.assertTrue(self.hub("setup")["firefox"]["installed"])
        shutil.rmtree(self.base / "packages")
        self.assertTrue(self.hub("list")["firefox"]["system"], "the row forgot whose browser it is")
        self.hub("remove", "firefox")
        self.assertIn("browser remove firefox", self.requests())
        self.assertTrue((self.home / "firefox-off").exists(), "the disconnect never took the policy back")

    def test_a_connect_without_the_bundled_addon_never_asks_root(self):
        # The system read is for the removal. An install has nothing to put in the
        # browser once the signed add-on went away with Ryoni, so no password here.
        self.system_browser()
        self.system_ryoku()
        shutil.rmtree(self.base / "packages")
        self.hub("install", "firefox")
        self.assertNotIn("browser install firefox", self.requests())

    def test_uninstall_reports_a_system_policy_it_could_not_take_back(self):
        self.system_browser()
        self.system_ryoku(ONI_REFUSE_REMOVE="1")
        self.hub("setup")
        note = self.cleanup().stderr
        self.assertIn("Firefox still holds the Ryoku extension", note)
        self.assertIn("ryoku browser remove firefox", note)



class SystemGeckoBound(unittest.TestCase):
    """`ryoku browser install|remove` waits for a typed password, so it is never
    cut short, and what the person is told comes from a status read after it."""

    def setUp(self):
        self.calls = []
        self.answers = []
        register.find_binary = lambda browser: "/usr/lib/firefox/firefox"
        # The read only asks for the Ryoku command; the answer comes from the stub.
        register.shutil = types.SimpleNamespace(which=lambda name: "/usr/bin/ryoku")
        self.addCleanup(delattr, register, "find_binary")
        self.addCleanup(delattr, register, "shutil")

        def run(command, **kwargs):
            self.calls.append((command[2], kwargs.get("timeout")))
            answer = self.answers.pop(0) if self.answers else '{"available":true,"installed":true}'
            if isinstance(answer, Exception):
                raise answer
            return subprocess.CompletedProcess(command, 0, answer, "")

        # register.subprocess is the shared module: put the real run back instead
        # of deleting it, which would take it from every later test.
        self.real_run = register.subprocess.run
        register.subprocess.run = run
        self.addCleanup(setattr, register.subprocess, "run", self.real_run)

    def test_a_privileged_verb_waits_and_is_answered_by_the_read(self):
        self.assertEqual(register.system_gecko("firefox", "remove").state, register.INSTALLED)
        self.assertEqual(self.calls[0][0], "remove")
        self.assertGreaterEqual(self.calls[0][1], 60, "a password prompt must not be killed on a read timer")
        self.assertEqual(self.calls[-1][0], "status", "the answer is the state the read confirms")

    def test_a_refused_prompt_still_answers_with_the_real_state(self):
        # pkexec exits non-zero when the prompt is dismissed; the policy is still there.
        self.answers = [subprocess.CalledProcessError(1, ["ryoku"]), '{"available":true,"installed":true,"held":true}']
        self.assertEqual(register.system_gecko("firefox", "remove").state, register.INSTALLED)
        self.assertEqual([call[0] for call in self.calls], ["remove", "status"])

    def test_a_home_browser_never_asks_root(self):
        register.find_binary = lambda browser: str(Path.home() / ".local/firefox/firefox")
        answer = register.system_gecko("firefox", "install")
        self.assertEqual((answer.managed, answer.state), (False, register.ABSENT))
        self.assertEqual(self.calls, [])

    def test_a_read_that_did_not_answer_is_unknown(self):
        # A timeout or an unreadable answer is not evidence that nothing is left.
        for error in (subprocess.TimeoutExpired(["ryoku"], 5), ValueError("no json"),
                      subprocess.CalledProcessError(1, ["ryoku"])):
            with self.subTest(error=type(error).__name__):
                self.calls.clear()
                self.answers = [error]
                self.assertEqual(register.system_gecko("firefox").state, register.UNKNOWN)

    def test_an_entry_from_another_packaged_version_counts(self):
        # Ryoku says the browser holds a Ryoku entry that is not this version. It
        # is not installed, and it is still Ryoku's to take back.
        self.answers = ['{"available":true,"installed":false,"held":true}']
        self.assertEqual(register.system_gecko("firefox"), register.System(True, register.INSTALLED, False))

    def test_a_policy_ryoku_did_not_write_is_not_ours_to_take_back(self):
        # installed:true with a foreign path and nothing recorded: a password prompt
        # would change nothing, so it must not read as a leftover to remove.
        self.answers = ['{"available":true,"installed":true,"held":false,"foreign":"/etc/firefox/policies/policies.json"}']
        self.assertEqual(register.system_gecko("firefox").state, register.ABSENT)
        self.answers = ['{"available":true,"installed":true,"held":true,"foreign":"/etc/x"}']
        self.assertEqual(register.system_gecko("firefox").state, register.INSTALLED, "a recorded entry still is")


class CleanupBudget(unittest.TestCase):
    """Firefox and Zen share one time budget in a single uninstall. Two prompts
    of 90 s each run past every caller that waits on the uninstaller, which then
    kills the shell with a password dialog still open."""

    SCRIPT = """
import json, subprocess, sys, time, types
sys.path.insert(0, sys.argv[1])
import register
register.CLEANUP_BOUND = 2
register.SYSTEM_BOUND = 1.5
register.find_binary = lambda browser: {"firefox": "/usr/lib/firefox/firefox",
                                        "zen": "/usr/lib/zen/zen"}.get(browser)
calls = []
def run(command, **kwargs):
    verb = command[2]
    calls.append([verb, kwargs["timeout"]])
    if verb in ("install", "remove"):
        time.sleep(kwargs["timeout"])
    return subprocess.CompletedProcess(command, 0,
        '{"available":true,"installed":true,"held":true}', "")
register.subprocess.run = run
started = time.monotonic()
register.cleanup()
print(json.dumps({"took": time.monotonic() - started, "calls": calls}))
"""

    def test_two_prompts_share_the_runs_deadline(self):
        home = self.enterContext(tempfile.TemporaryDirectory(prefix="oni budget "))
        env = dict(os.environ, HOME=home, XDG_CONFIG_HOME=str(Path(home) / "config"))
        result = subprocess.run([sys.executable, "-B", "-c", self.SCRIPT, str(SCRIPT.parent)],
                                env=env, capture_output=True, text=True, check=False, timeout=60)
        self.assertEqual(result.returncode, 0, result.stderr)
        answer = json.loads(result.stdout)
        removals = [wait for verb, wait in answer["calls"] if verb == "remove"]
        self.assertEqual(len(removals), 2, "the uninstall never asked root for both browsers")
        self.assertLessEqual(answer["took"], 2 + 0.6,
                             f"the two prompts took {answer['took']:.1f} s over one bound of 2 s")



class HubBudget(unittest.TestCase):
    """One Connect or Disconnect runs a read, the privileged verb, a read again and
    then the row list, each with its own bound. Ryoni waits 100 s for a browser
    call, so these must share one deadline instead of adding up past it."""

    SCRIPT = """
import json, subprocess, sys, time
sys.path.insert(0, sys.argv[1])
import register
register.HUB_BOUND = 4
register.SYSTEM_BOUND = 3
register.SYSTEM_READ = 1
register.find_binary = lambda browser: {"firefox": "/usr/lib/firefox/firefox"}.get(browser)
calls = []
def run(command, **kwargs):
    if command[0] != "ryoku":
        # xdg-settings is not here at all: it must not eat the budget.
        raise OSError("no desktop answers")
    verb = command[2]
    calls.append([verb, kwargs["timeout"]])
    time.sleep(kwargs["timeout"])
    return subprocess.CompletedProcess(command, 0,
        '{"available":true,"installed":false,"held":true}', "")
register.subprocess.run = run
started = time.monotonic()
try:
    register.hub(sys.argv[2:])
except SystemExit:
    pass
print(json.dumps({"took": time.monotonic() - started, "calls": calls}))
"""

    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix="oni hub budget ")
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name)
        base = self.home / ".local/share/oni-helper/browser"
        for family in ("chromium", "firefox"):
            shutil.copytree(SCRIPT.parent / "src", base / "dist" / family / "src")
            shutil.copyfile(SCRIPT.parent / f"manifest.{family}.json", base / "dist" / family / "manifest.json")
        self.bin = self.home / ".local/bin"
        self.bin.mkdir(parents=True)
        for name in ("oni-helper", "ryoku"):
            path = self.bin / name
            path.write_text("#!/bin/sh\nexit 0\n")
            path.chmod(0o755)
        self.base = base
        self.env = dict(os.environ, HOME=str(self.home), XDG_CONFIG_HOME=str(self.home / "config"),
                        PATH=str(self.bin))

    def signed(self):
        shutil.copytree(SCRIPT.parent / "packages", self.base / "packages")

    def budget(self, *args):
        result = subprocess.run([sys.executable, "-B", "-c", self.SCRIPT, str(SCRIPT.parent), *args],
                                cwd=self.base, env=self.env, capture_output=True, text=True,
                                check=False, timeout=120)
        self.assertNotIn("Traceback", result.stderr)
        return json.loads(result.stdout.strip().splitlines()[-1])

    def test_a_disconnect_stays_inside_the_runs_deadline(self):
        answer = self.budget("remove", "firefox")
        prompts = [wait for verb, wait in answer["calls"] if verb == "remove"]
        self.assertEqual(len(prompts), 1, "the disconnect never asked root")
        self.assertLessEqual(answer["took"], 4 + 0.6,
                             f"the disconnect took {answer['took']:.1f} s over one bound of 4 s")
        self.assertLessEqual(max(prompts), 4, "the verb was given more than the run has left")

    def test_a_connect_stays_inside_the_runs_deadline(self):
        self.signed()
        answer = self.budget("install", "firefox")
        prompts = [wait for verb, wait in answer["calls"] if verb == "install"]
        self.assertEqual(len(prompts), 1, "the connect never asked root")
        self.assertLessEqual(answer["took"], 4 + 0.6,
                             f"the connect took {answer['took']:.1f} s over one bound of 4 s")
        self.assertLessEqual(max(prompts), 4, "the verb was given more than the run has left")


if __name__ == "__main__":
    unittest.main()
