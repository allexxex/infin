"""Offline launcher checks. Uses only a temporary profile, no display or network."""
import importlib.util
import io
import os
from pathlib import Path
import sys
import tempfile
import types
import unittest
from unittest.mock import patch


class DesktopTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name)
        overrides = {key: str(self.base / key) for key in
                     ("XDG_DATA_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME")}
        spec = importlib.util.spec_from_file_location("desktop", Path(__file__).with_name("infin-tray.py"))
        self.d = importlib.util.module_from_spec(spec)
        with patch.dict(os.environ, overrides):
            spec.loader.exec_module(self.d)
        self.d.ROOT = self.base

    def test_upgrade_rollback_and_foreign_files(self):
        d = self.d
        root = self.base / "infin-app"
        stage = self.base / ".infin-update-qa" / "stage"
        for base in (root, stage):
            base.mkdir(parents=True)
            for name in ("infin", "infin-console", "infin-tray.py", "sing-box"):
                (base / name).write_bytes(b"test")
                (base / name).chmod(0o755)
        # Exercise the authorization and rollback paths without launching GTK.
        import ctypes
        with patch.object(d, "executable", lambda p: p.is_file()), patch.object(ctypes, "CDLL") as lib:
            swap = lib.return_value.renameat2
            swap.return_value = 0
            def fail(*_):
                raise OSError("could not launch")
            with self.assertRaises(OSError):
                d.exchange_install(root, stage, fail)
            self.assertEqual(swap.call_count, 2)
            (root / "profile.json").write_bytes(b"fixture")
            with self.assertRaises(ValueError):
                d.exchange_install(root, stage, fail)
            self.assertEqual(swap.call_count, 2)

    def test_endpoint(self):
        d = self.d
        url = d.DESKTOP_PAGE + "#token=" + "0" * 64
        self.assertEqual(d.window_address("infin-window " + url), url)
        for invalid in (url[:-1], url + "0", url.replace("127.0.0.1", "localhost"),
                        url.replace(":18652", ":8080"), url.replace("/?", "/other?"),
                        url.replace("http://", "http://user@"), url.replace("?desktop=1", "")):
            self.assertIsNone(d.window_address("infin-window " + invalid))
        self.assertIsNone(d.window_address(url))

    def test_web_import_link_and_launcher(self):
        d = self.d
        self.assertTrue(d.web_import_link("infin://import?url=https%3A%2F%2Fexample.org"))
        self.assertTrue(d.web_import_link("infin://import/?url=test"))
        for bad in ("file:///tmp/file", "infin://start?url=test", "infin://import?x=#",
                    'infin://import?x="', "infin://import?x=\\", "infin://import?x= ",
                    "infin://import?" + "a"*8192):
            self.assertFalse(d.web_import_link(bad))
        self.assertIn("MimeType=x-scheme-handler/infin;", d.launcher())
        self.assertIn(" %u\n", d.launcher())
        self.assertNotIn(" %u", d.launcher(True))
        self.assertNotIn("x-scheme-handler", d.launcher(True))

    def test_local_start_order(self):
        d = self.d
        bundled = self.base / "sing-box"
        bundled.touch(mode=0o700)
        self.assertEqual(d.console_args()[-2:], ["--core", str(bundled)])
        manifest = d.CONFIG / "infin/cores/current.json"
        manifest.parent.mkdir(parents=True)
        manifest.touch()
        self.assertEqual(d.console_args()[-1], "--managed-core")
        d.setting(d.UPDATE, "1", True)
        self.assertEqual(d.console_args()[-1], "--auto-update")
        self.assertNotIn("--auto-update", d.console_args(d.BUNDLED))
        self.assertEqual(d.console_args(d.ROLLBACK)[-1], "--rollback-core")
        with self.assertRaises(ValueError):
            d.console_args("--unknown")

    def test_foreign_entries_and_symlinks(self):
        d = self.d
        for entry in (d.MENU, d.AUTOSTART):
            entry.parent.mkdir(parents=True)
            entry.write_text("[Desktop Entry]\nName=Foreign\n")
            for enable in (True, False):
                with self.assertRaises(ValueError):
                    d.setting(entry, d.launcher(), enable)
            self.assertIn("Foreign", entry.read_text())
            entry.unlink()
            d.setting(entry, d.launcher(True), True)
            self.assertIn(d.MARKER, entry.read_text().splitlines())
            d.setting(entry, "", False)
            entry.symlink_to(self.base / "missing")
            with self.assertRaises(ValueError):
                d.setting(entry, d.launcher(), True)

    def test_binding_fallback_and_version_gate(self):
        gi = types.ModuleType("gi")
        repo = types.ModuleType("gi.repository")
        repo.Gtk = repo.GLib = object()
        repo.WebKit2 = types.SimpleNamespace(get_major_version=lambda: 2, get_minor_version=lambda: 42)
        tried = []

        def require(namespace, version):
            if namespace == "WebKit2":
                tried.append(version)
            if (namespace, version) not in (("Gtk", "3.0"), ("WebKit2", "4.0")):
                raise ValueError()

        gi.require_version = require
        with patch.dict(sys.modules, {"gi": gi, "gi.repository": repo}):
            self.d.load_gtk()
            self.assertEqual(tried, ["4.1", "4.0"])
            self.assertEqual(self.d.webkit_api, "4.0")
            self.assertIsNone(self.d.Indicator)
            repo.WebKit2.get_minor_version = lambda: 38
            with self.assertRaises(ValueError):
                self.d.load_gtk()

    def test_pipe_and_startup_deadline(self):
        d = self.d
        desk = object.__new__(d.Desktop)
        actions = []
        desk.child = types.SimpleNamespace(poll=lambda: None, stdin=io.BytesIO(),
                                           terminate=lambda: actions.append("terminate"))
        desk.ready = desk.closing = desk.stopping = desk.startup_aborted = False
        desk.deadline = 0
        self.assertFalse(desk.send("exit\nwindow"))
        self.assertTrue(desk.poll(desk.child))
        self.assertEqual(actions, ["terminate"])
        desk.ready = True
        desk.startup_aborted = desk.requested = desk.opening = False
        desk.request_window()
        self.assertEqual(desk.child.stdin.getvalue(), b"window\n")
        self.assertTrue(desk.requested)
        desk.deadline = 0
        desk.status = lambda *_: actions.append("retry")
        self.assertTrue(desk.poll(desk.child))
        self.assertFalse(desk.requested)
        self.assertEqual(actions, ["terminate", "retry"])
        self.assertFalse(desk.poll(object()))


if __name__ == "__main__":
    unittest.main()
