#!/usr/bin/env python3
"""Standalone Linux GTK window with an optional status indicator."""
import base64
import errno
import os
from pathlib import Path
import re
import signal
import socket
import time
import subprocess
import sys
import tempfile
import shutil
import threading


APP_ID = "app.infin.Desktop"
ROOT = Path(__file__).resolve().parent
CONFIG = Path(os.environ.get("XDG_CONFIG_HOME") or Path.home()/".config")
DATA = Path(os.environ.get("XDG_DATA_HOME") or Path.home()/".local/share")
CACHE = Path(os.environ.get("XDG_CACHE_HOME") or Path.home()/".cache")
ICON = ROOT / "infin.svg"
MENU = DATA / "applications" / (APP_ID + ".desktop")
AUTOSTART = CONFIG / "autostart/infin-console.desktop"
UPDATE = CONFIG / "infin/tray-auto-update"
CHECKS_OFF = CONFIG / "infin/no-app-checks"
CHECKED = CACHE / "infin/app-checked"
ORIGIN = "http://127.0.0.1:18652/"
WINDOW = re.compile(re.escape(ORIGIN) + r"\?desktop=1#token=[a-f0-9]{64}")
BLOB = re.compile("blob:" + re.escape(ORIGIN) + r"[0-9a-fA-F-]{36}")
MARKER = "X-Infin-DesktopLauncher=true"
DESKTOP_PAGE = ORIGIN + "?desktop=1"
BUNDLED = "--bundled"
MANAGED = "--managed-core"
UPDATE_CORE = "--auto-update"
ROLLBACK = "--rollback-core"
CORE_ACTIONS = {"core-install": UPDATE_CORE, "core-bundled": BUNDLED, "core-rollback": ROLLBACK}
WORLD = "infinLinuxUI"
CHANNEL = "infinLinux"

# The normal page, including imported user data, never receives a native handler.
# Only top-frame, trusted button clicks in the authenticated local UI can request
# one of these three actions. GTK still checks the live view and asks the user.
CORE_BUTTONS = r"""
(() => {
  const here = () => window === window.top &&
    location.origin === 'http://127.0.0.1:18652' && location.pathname === '/' &&
    location.search === '?desktop=1';
  if (!here() || !/^#token=[a-f0-9]{64}$/.test(location.hash)) return;
  addEventListener('DOMContentLoaded', () => {
    if (here()) document.documentElement.dataset.infinLinux = '1';
  }, {capture: true, once: true});
  addEventListener('click', event => {
    if (!event.isTrusted || !here() || location.hash) return;
    const button = event.target.closest('#app .w-main article button[data-act]');
    if (!button || button.disabled) return;
    const code = button.dataset.act;
    if (!['core-install', 'core-bundled', 'core-rollback'].includes(code)) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    window.webkit.messageHandlers.infinLinux.postMessage(code);
  }, true);
})()
"""


def web_import_link(value):
    return (isinstance(value, str) and len(value) <= 8192
            and value.startswith(("infin://import?", "infin://import/?"))
            and all(32 < ord(c) < 127 and c not in '"\\#' for c in value))


def launcher(silent=False):
    # Exec quoting is parsed after desktop-entry string escapes.
    script = str(ROOT / "infin-tray.py")
    if any(ord(c) < 32 for c in script):
        raise ValueError("桌面入口不支持包含控制字符的路径。")
    escaped = re.sub(r'(["$\x60\\])', r'\\\1', script).replace("%", "%%").replace("\\", "\\\\")
    command = 'python3 "' + escaped + '"' + (" --silent" if silent else " %u")
    return "\n".join([
        "[Desktop Entry]", "Type=Application", "Name=infin",
        "Comment=管理订阅、节点和本机代理", "Categories=Network;",
        "Terminal=false", "StartupNotify=true", "StartupWMClass=" + APP_ID,
        *([] if silent else ["MimeType=x-scheme-handler/infin;"]),
        "Exec=" + command, "Icon=" + str(ICON).replace("\\", "\\\\"),
        MARKER, "",
    ])


def setting(path, value, enabled):
    if path.is_symlink() or (path in (MENU, AUTOSTART) and path.exists()
                             and MARKER not in path.read_text(encoding="utf-8").splitlines()):
        raise ValueError("目标文件已被其他程序使用。")
    if enabled:
        path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        with tempfile.NamedTemporaryFile("w", dir=path.parent, delete=False, encoding="utf-8") as stream:
            stream.write(value)
        try:
            os.replace(stream.name, path)
        finally:
            Path(stream.name).unlink(missing_ok=True)
    else:
        path.unlink(missing_ok=True)


def executable(path):
    return path.is_file() and os.access(path, os.X_OK)


def default_mode():
    if UPDATE.exists():
        return UPDATE_CORE
    if (CONFIG / "infin/cores/current.json").is_file():
        return MANAGED
    return BUNDLED if (ROOT / "sing-box").is_file() else None


def console_args(mode=None):
    args = [str(ROOT / "infin-console"), "--desktop", "--port", "18652"]
    mode = mode or default_mode()
    if mode == BUNDLED:
        args.extend(["--core", str(ROOT / "sing-box")])
    elif mode in (MANAGED, UPDATE_CORE, ROLLBACK):
        args.append(mode)
    elif mode is not None:
        raise ValueError("未知内核选项。")
    return args


def port_busy():
    # Never contact an unknown listener or change the WebKit storage origin.
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
        probe.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            probe.bind(("127.0.0.1", 18652))
        except OSError as exc:
            return exc.errno == errno.EADDRINUSE
    return False


def window_address(line):
    prefix = "infin-window "
    url = line[len(prefix):]
    return url if line.startswith(prefix) and WINDOW.fullmatch(url) else None


def load_gtk():
    global Gtk, GLib, WebKit, Indicator, webkit_api
    import gi
    from importlib import import_module
    gi.require_version("Gtk", "3.0")
    from gi.repository import Gtk, GLib
    for api in ("4.1", "4.0"):
        try:
            gi.require_version("WebKit2", api)
            webkit_api = api
            break
        except ValueError:
            continue
    else:
        raise ImportError("WebKit2")
    from gi.repository import WebKit2 as WebKit
    if (WebKit.get_major_version(), WebKit.get_minor_version()) < (2, 40):
        raise ValueError("WebKitGTK")
    Indicator = None
    for namespace in ("AyatanaAppIndicator3", "AppIndicator3"):
        try:
            gi.require_version(namespace, "0.1")
            Indicator = import_module("gi.repository." + namespace)
            break
        except (ValueError, ImportError):
            pass


def diagnose():
    # No listeners, network access, profile contents or system changes.
    print("GTK %d.%d · WebKitGTK %d.%d.%d (WebKit2 %s)" % (
        Gtk.get_major_version(), Gtk.get_minor_version(), WebKit.get_major_version(),
        WebKit.get_minor_version(), WebKit.get_micro_version(), webkit_api))
    print("托盘组件：" + ("已安装" if Indicator else "未安装，使用窗口菜单"))
    print("随附内核：" + ("可执行" if executable(ROOT / "sing-box") else "缺少或不可执行"))
    ok = executable(ROOT / "infin-console")
    print("本机服务：" + ("可执行" if ok else "请检查 infin-console 和执行权限"))
    return 0 if ok else 1


def exchange_install(root, stage, launch):
    # Only an isolated portable tree can be replaced. State and subscriptions
    # live under XDG, never in this directory. Don't hide unrelated user files.
    if (root == Path.home() or root == root.parent or root.is_symlink()
            or stage.is_symlink() or stage.parent.parent != root.parent
            or not stage.parent.name.startswith(".infin-update-")
            or not all(executable(base / n) for base in (root, stage)
                       for n in ("infin", "infin-console", "infin-tray.py", "sing-box"))):
        raise ValueError("Not an isolated infin desktop directory")
    if any(p.is_symlink() or not (stage / p.relative_to(root)).exists()
           for p in root.rglob("*")):
        raise ValueError("Application folder contains additional files")
    import ctypes
    exchange = ctypes.CDLL(None, use_errno=True).renameat2
    # AT_FDCWD / RENAME_EXCHANGE. If unsupported, keep the original in place.
    def swap():
        if exchange(-100, os.fsencode(root), -100, os.fsencode(stage), 2):
            raise OSError(ctypes.get_errno(), "无法原子替换安装目录")
    swap()
    try:
        launch(str(root / "infin"), [str(root / "infin")])
    except Exception:
        swap()
        raise


class Desktop:
    def __init__(self, silent):
        from gi.repository import Gio
        self.app = Gtk.Application(application_id=APP_ID, flags=Gio.ApplicationFlags.HANDLES_OPEN)
        self.app.connect("open", self.open_files)
        self.app.connect("activate", self.activate)
        self.app.connect("shutdown", self.quit)
        self.window = self.view = self.child = self.tray = None
        self.silent = silent
        self.closing = self.ready = self.stopping = self.requested = False
        self.toggles = {}
        self.mode = self.restart = self.manager = None
        self.deadline = 0
        self.opening = self.confirming = self.software = False
        self.startup_aborted = False
        self.after_load = None
        self.compatible = False
        self.update_busy = False
        self.replacement = None

    def open_files(self, app, files, count, _hint):
        if count != 1 or self.closing or self.confirming:
            return
        link = files[0].get_uri()
        if not web_import_link(link):
            return
        self.silent = False
        app.activate()
        if self.after_load:
            self.inform("请先处理正在打开的内容，再重新点击导入链接。")
            return
        # Only the base64 alphabet is embedded in the fixed JavaScript call.
        data = base64.b64encode(link.encode("ascii")).decode("ascii")
        def deliver():
            if self.action_ready(deliver):
                self.evaluate("window.infinDesktop?.importLink(atob('%s')) === true" % data,
                              self.action_result)
        deliver()

    def run(self, link=None):
        GLib.set_application_name("infin")
        GLib.set_prgname(APP_ID)
        for sig in (signal.SIGTERM, signal.SIGINT):
            GLib.unix_signal_add(GLib.PRIORITY_DEFAULT, sig, self.quit)
        result = self.app.run([sys.argv[0]] + ([link] if link else []))
        if self.replacement is not None and self.child and self.child.poll() is None:
            self.dialog("本机服务仍在退出，暂未替换应用。请稍后重新检查。")
            return 1
        if self.replacement is not None:
            try:
                exchange_install(ROOT, self.replacement, os.execv)
            except (AttributeError, OSError, ValueError):
                self.dialog("无法替换应用。请检查应用目录是否可写、是否有额外文件，以及文件系统是否支持原子交换。旧版仍保留。")
                return 1
        return result

    def activate(self, app):
        # Gtk.Application forwards a second launch over the session bus.
        if self.window:
            self.show()
            return
        self.window = Gtk.ApplicationWindow(application=app, title="infin")
        self.window.set_default_size(1160, 780)
        self.window.set_size_request(760, 520)
        if ICON.exists():
            try:
                self.window.set_icon_from_file(str(ICON))
            except GLib.Error:
                pass
        self.window.connect("delete-event", self.close_window)
        header = Gtk.HeaderBar(title="infin", show_close_button=True)
        self.window.set_titlebar(header)
        menu = Gtk.MenuButton(tooltip_text="应用菜单")
        menu.add(Gtk.Image.new_from_icon_name("open-menu-symbolic", Gtk.IconSize.BUTTON))
        menu.set_popup(self.make_menu(False))
        header.pack_end(menu)
        header.show_all()
        shortcuts = Gtk.AccelGroup()
        self.window.add_accel_group(shortcuts)

        def shortcut(key, action):
            keyval, mods = Gtk.accelerator_parse("<Control>" + key)
            shortcuts.connect(keyval, mods, Gtk.AccelFlags.VISIBLE, lambda *_: (action(), True)[1])

        for n, destination in enumerate((0, 3, 2, 4, 5)):
            shortcut(str(n + 1), lambda page=destination: self.go(page))
        shortcut("o", lambda: self.go(2))
        shortcut("q", self.request_quit)
        layout = Gtk.Box(orientation=Gtk.Orientation.VERTICAL)
        self.window.add(layout)
        self.notice = Gtk.InfoBar(show_close_button=True, message_type=Gtk.MessageType.INFO)
        self.notice.connect("response", lambda *_: self.notice.hide())
        self.notice_text = Gtk.Label()
        self.notice.get_content_area().add(self.notice_text)
        layout.pack_start(self.notice, False, False, 0)
        self.stack = Gtk.Stack()
        layout.pack_start(self.stack, True, True, 0)
        layout.show()
        status = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=18,
                         halign=Gtk.Align.CENTER, valign=Gtk.Align.CENTER)
        self.message = Gtk.Label(label="正在启动 infin…", wrap=True, max_width_chars=48,
                                 justify=Gtk.Justification.CENTER)
        status.pack_start(self.message, False, False, 0)
        self.retry = Gtk.Button(label="重试")
        self.retry.connect("clicked", self.retry_clicked)
        status.pack_start(self.retry, False, False, 0)
        self.stack.add_named(status, "status")
        self.stack.show_all()

        data = WebKit.WebsiteDataManager(
            base_data_directory=str(DATA / "infin/webkit"),
            base_cache_directory=str(CACHE / "infin/webkit"))
        data.set_network_proxy_settings(WebKit.NetworkProxyMode.NO_PROXY, None)
        self.context = WebKit.WebContext.new_with_website_data_manager(data)
        self.context.connect("download-started", self.download)
        if Indicator:
            self.tray = Indicator.Indicator.new(
                "infin", str(ICON), Indicator.IndicatorCategory.APPLICATION_STATUS)
            self.tray.set_menu(self.make_menu(True))
            self.tray.set_status(Indicator.IndicatorStatus.ACTIVE)
            self.tray.connect("connection-changed", self.tray_changed)
        self.launch()
        GLib.timeout_add_seconds(20, self.scheduled_check)
        if self.silent and self.tray:
            GLib.timeout_add(1800, self.check_tray)
        else:
            self.show()

    def tray_changed(self, tray, connected):
        if not connected and not self.closing:
            GLib.timeout_add(1800, self.check_tray)

    def check_tray(self):
        if not self.closing and self.tray and not self.tray.get_property("connected"):
            self.show()
        return False

    def close_window(self, *_):
        if self.tray and self.tray.get_property("connected"):
            self.window.hide()
        else:
            self.request_quit()
        return True

    def request_quit(self):
        if self.view and self.stack.get_visible_child() is self.view:
            self.window.present()
            self.view.try_close()  # Run the page's unsaved-data check.
        else:
            self.quit()

    def make_menu(self, tray):
        menu = Gtk.Menu()

        def item(label, action):
            row = Gtk.MenuItem(label=label)
            row.connect("activate", lambda _: action())
            menu.append(row)

        def toggle(label, path, content, inverted=False):
            row = Gtk.CheckMenuItem(label=label)
            row.set_active(path.exists() != inverted)
            self.toggles.setdefault(path, []).append(row)

            def changed(widget):
                if (widget.get_active() != inverted) == path.exists():
                    return
                try:
                    setting(path, content(), widget.get_active() != inverted)
                except (OSError, ValueError):
                    self.dialog("无法更改设置，请检查配置目录权限。")
                for other in self.toggles[path]:
                    other.set_active(path.exists() != inverted)

            row.connect("toggled", changed)
            menu.append(row)

        if tray:
            item("显示主窗口", self.show)
        item("启动本机代理", self.start_proxy)
        item("停止本机代理", self.stop_proxy)
        menu.append(Gtk.SeparatorMenuItem())
        item("概览", lambda: self.go(0))
        item("策略组", lambda: self.go(3))
        item("订阅", lambda: self.go(2))
        item("连接", lambda: self.go(4))
        item("路由规则", lambda: self.go(5))
        item("检查 infin 应用更新…", self.check_app)
        toggle("每日检查 infin 应用更新", CHECKS_OFF, lambda: "1", inverted=True)
        item("内核管理", lambda: self.go(11))
        item("安装或更新标准内核…", lambda: self.relaunch(UPDATE_CORE))
        item("本次使用随附内核…", lambda: self.relaunch(BUNDLED))
        item("回退标准内核…", lambda: self.relaunch(ROLLBACK))
        menu.append(Gtk.SeparatorMenuItem())
        toggle("启动时联网更新标准内核", UPDATE, lambda: "1")
        toggle("登录后启动", AUTOSTART, lambda: launcher(True))
        menu.append(Gtk.SeparatorMenuItem())
        item("停止并退出", self.request_quit)
        menu.show_all()
        return menu

    def dialog(self, text, confirm=False):
        dialog = Gtk.MessageDialog(
            transient_for=self.window, modal=True, text=text,
            message_type=Gtk.MessageType.QUESTION if confirm else Gtk.MessageType.WARNING,
            buttons=Gtk.ButtonsType.YES_NO if confirm else Gtk.ButtonsType.OK)
        result = dialog.run()
        dialog.destroy()
        return result == Gtk.ResponseType.YES

    def show(self):
        if self.closing:
            return
        self.window.present()
        if self.child and self.ready and not self.view:
            self.request_window()

    def inform(self, text):
        self.notice_text.set_text(text)
        self.notice.show_all()

    def status(self, message, retry=False):
        self.stack.set_visible_child_name("status")
        self.message.set_text(message)
        self.retry.set_visible(retry)
        if retry:
            self.after_load = None
            self.window.present()

    def launch(self, mode=None, fallback=False):
        self.mode = mode or default_mode()
        self.stopping = self.requested = self.ready = self.startup_aborted = False
        self.pending = b""
        if not fallback:
            self.notice.hide()
        self.status("正在下载并校验标准内核…" if self.mode == UPDATE_CORE else "正在启动 infin…")
        try:
            self.child = subprocess.Popen(
                console_args(self.mode), cwd=ROOT, stdin=subprocess.PIPE,
                stdout=subprocess.PIPE, stderr=subprocess.DEVNULL)
        except OSError:
            self.child = None
            self.status("无法启动 infin-console，请检查同目录文件和执行权限。", True)
            return
        self.deadline = time.monotonic() + (420 if self.mode == UPDATE_CORE else 40)
        GLib.io_add_watch(self.child.stdout.fileno(), GLib.PRIORITY_DEFAULT,
                          GLib.IO_IN | GLib.IO_HUP | GLib.IO_ERR,
                          self.on_output, self.child)
        GLib.timeout_add(300, self.poll, self.child)

    def request_window(self):
        if not self.requested and not self.stopping and self.ready:
            self.requested = self.send("window")
            self.deadline = time.monotonic() + 12
            if not self.requested:
                self.status("本机服务没有响应，请重试。", True)

    def on_output(self, fd, condition, child):
        if self.child is not child or self.stopping or self.closing or self.startup_aborted:
            return False
        try:
            chunk = os.read(child.stdout.fileno(), 4096)
        except OSError:
            return False
        if not chunk:
            return False
        self.pending += chunk
        while b"\n" in self.pending:
            raw, self.pending = self.pending.split(b"\n", 1)
            line = raw.rstrip(b"\r").decode("utf-8", "replace")
            if line == "infin-ready" and not self.ready:
                self.ready = True
                if self.window.get_visible():
                    self.request_window()
            elif self.requested and line.startswith("infin-window "):
                self.requested = False
                address = window_address(line)
                if address is None:
                    self.status("无法验证本机服务地址，请重新启动。", True)
                else:
                    self.open_view(address)
        if len(self.pending) > 4096:
            self.pending = b""
        return True

    def send(self, command):
        if self.child and self.child.poll() is None and command in ("window", "stop", "exit"):
            try:
                self.child.stdin.write((command + "\n").encode("ascii"))
                self.child.stdin.flush()
                return True
            except (OSError, ValueError):
                pass
        return False

    def poll(self, child):
        if self.child is not child or self.closing:
            return False
        if child.poll() is None:
            if time.monotonic() < self.deadline:
                return True
            if self.stopping:
                self.status("正在等待本机服务安全退出。不会强制中断现有连接。")
                self.deadline = time.monotonic() + 30
            elif not self.ready:
                # Only this instance's pre-handshake child is eligible. No
                # service that has accepted any user work is force-stopped.
                if self.startup_aborted:
                    child.kill()
                else:
                    self.startup_aborted = True
                    child.terminate()
                self.deadline = time.monotonic() + 4
            elif self.requested or self.opening:
                self.requested = self.opening = False
                self.status("主窗口加载超时。可重新连接，不会重启代理。", True)
            return True
        was_ready = self.ready
        self.child = None
        self.ready = self.requested = False
        self.destroy_view()
        try:
            child.stdin.close()
        except OSError:
            pass
        child.stdout.close()
        if self.stopping:
            self.launch(self.restart)
        elif not was_ready and port_busy():
            self.status("本机端口 18652 已被占用。请先退出旧版或释放端口，再重试。", True)
        elif not was_ready and self.mode in (UPDATE_CORE, ROLLBACK, MANAGED) and executable(ROOT / "sing-box"):
            # The console already tries any previously verified managed build.
            # Fall back once, offline, without rewriting the managed pointer.
            self.inform("标准内核未能启动，已改用随附内核。本次切换不更改启动设置。")
            self.launch(BUNDLED, fallback=True)
        elif self.startup_aborted:
            self.status("启动超时。请检查内核文件和网络后重试。", True)
        else:
            self.status("本机服务已停止。请检查内核和当前版本的 infin-console，再重试。", True)
        return False

    def current_page(self, view):
        return (self.view is view and view is not None and self.child is not None
                and self.child.poll() is None and self.ready and not self.stopping
                and not self.closing and self.stack.get_visible_child() is view
                and view.get_uri() == DESKTOP_PAGE and not view.is_loading())

    def evaluate(self, script, callback):
        # Use fixed scripts, numeric page IDs and base64-encoded import data only.
        def done(view, result):
            try:
                value = view.evaluate_javascript_finish(result)
                ok = value.is_boolean() and value.to_boolean()
            except GLib.Error:
                ok = False
            if self.current_page(view):
                callback(ok)

        self.view.evaluate_javascript(script, -1, None, None, None, done)

    def action_ready(self, action):
        # A tray-only launch has no WebView until the first user action.
        self.show()
        if not self.current_page(self.view) or self.opening:
            if self.child and not self.retry.get_visible() and not self.stopping:
                self.after_load = action
            return False
        if not self.compatible:
            self.inform("窗口和本机服务版本不同，请使用同一包中的 infin-console。")
            return False
        return True

    def go(self, page):
        if page not in (0, 3, 2, 4, 5, 11) or self.confirming:
            return
        if self.action_ready(lambda: self.go(page)):
            self.evaluate("window.infinDesktop?.go(%d) === true" % page, self.action_result)

    def action_result(self, ok):
        if not ok:
            self.inform("请先完成当前操作，保存或取消编辑后再试。")

    def start_proxy(self):
        if not self.confirming and self.action_ready(self.start_proxy):
            self.evaluate("window.infinDesktop?.start() === true", self.action_result)

    def stop_proxy(self):
        if not self.ready or self.stopping or not self.send("stop"):
            self.show()
            self.inform("本机服务尚未就绪，未执行停止操作。")

    def scheduled_check(self):
        if self.closing:
            return False
        if not CHECKS_OFF.exists():
            try:
                elapsed = time.time() - CHECKED.stat().st_mtime
            except OSError:
                elapsed = 86400
            if not 0 <= elapsed < 86400:
                self.check_app(silent=True)
        GLib.timeout_add_seconds(3600, self.scheduled_check)
        return False

    def check_app(self, version=None, silent=False):
        if self.closing or self.stopping or self.update_busy:
            return
        self.update_busy = True
        if not silent:
            self.show()
            self.inform("正在下载并校验更新…" if version else "正在检查 GitHub 上的 Linux 版本…")

        def worker():
            folder = None
            try:
                cmd = [str(ROOT / "infin-console"), "--app-release"]
                if version:
                    folder = Path(tempfile.mkdtemp(dir=ROOT.parent, prefix=".infin-update-"))
                    cmd.append(version)
                value = subprocess.run(cmd, cwd=folder, stdin=subprocess.DEVNULL,
                                       stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                       check=True, timeout=14460 if version else 50).stdout.decode().strip()
                if value and not re.fullmatch(r"[0-9]+[.][0-9]+[.][0-9]+", value):
                    raise ValueError()
                if version and value != version:
                    raise ValueError()
                setting(CHECKED, value, True)
            except (OSError, subprocess.SubprocessError, ValueError):
                value = None
            GLib.idle_add(self.update_result, value, folder, silent)
        threading.Thread(target=worker, daemon=True).start()

    def update_result(self, version, folder, silent):
        self.update_busy = False
        if self.closing or self.stopping or version is None:
            if folder:
                shutil.rmtree(folder, ignore_errors=True)
            if not silent and not self.closing:
                self.inform("未能获取或校验更新，请检查网络和安装目录写入权限。")
        elif not version:
            if not silent:
                self.inform("已是最新可用的 Linux 版。")
        elif folder:
            def approve(ok):
                if not ok or self.closing or self.stopping or not self.current_page(self.view):
                    shutil.rmtree(folder, ignore_errors=True)
                    self.action_result(False)
                    return
                self.replacement = folder / "stage"
                self.quit()
            if self.current_page(self.view):
                self.evaluate("window.infinDesktop?.canChange() === true", approve)
            else:
                approve(not self.child)
        elif silent:
            self.inform("发现 infin v%s，可在菜单中检查并更新。" % version)
        elif self.dialog("一键更新到 infin v%s？校验完成后将断开并重启，保留已保存的配置和订阅。" % version, True):
            if self.action_ready(lambda: self.check_app(version)):
                self.check_app(version)
        return False

    def relaunch(self, mode, from_page=False):
        if self.confirming or self.stopping or self.closing or mode not in CORE_ACTIONS.values():
            return
        if self.child and not self.action_ready(lambda: self.relaunch(mode)):
            return
        self.show()
        if mode == BUNDLED and not executable(ROOT / "sing-box"):
            self.dialog("未找到可执行的随附 sing-box，请检查应用目录和执行权限。")
            return
        text = {
            UPDATE_CORE: "将从 GitHub 下载并校验标准内核。",
            ROLLBACK: "将回退到上一个已校验的标准内核。",
            BUNDLED: "本次使用随附内核，下次启动仍按原设置选择。",
        }[mode] + "此操作会停止当前代理并断开连接。是否继续？"
        check = "window.infinDesktop?.canChange() === true"
        if from_page:
            check += """ && !!document.querySelector('#app article[data-st="11"]')"""

        def approved(ok):
            if not ok:
                self.action_result(False)
            elif not self.closing and not self.stopping:
                self.restart_service(mode)

        def ask(ok):
            if self.confirming or self.stopping or self.closing:
                return
            if not ok:
                self.action_result(False)
                return
            self.confirming = True
            previous = self.view
            try:
                accepted = self.dialog(text, True)
            finally:
                self.confirming = False
            if not accepted or previous is not self.view or self.closing:
                return
            if previous is None:
                approved(True)
            elif self.current_page(previous):
                self.evaluate(check, approved)

        if self.current_page(self.view):
            self.evaluate(check, ask)
        elif not self.child:
            ask(True)
        else:
            self.inform("请等主窗口准备好后再切换内核。")

    def restart_service(self, mode):
        if not self.child:
            self.launch(mode)
            return
        self.stopping, self.restart = True, mode
        self.deadline = time.monotonic() + 20
        self.destroy_view()
        self.status("正在安全停止旧服务…")
        self.send("exit")

    def retry_clicked(self, _):
        if self.child and self.ready and self.child.poll() is None:
            self.destroy_view()
            self.status("正在重新连接…")
            self.request_window()
        elif not self.child:
            self.launch()

    def quit(self, *_):
        if self.closing:
            return False
        self.closing = True
        if self.tray:
            self.tray.set_status(Indicator.IndicatorStatus.PASSIVE)
        self.destroy_view()
        if self.child:
            if not self.ready and self.child.poll() is None:
                self.child.terminate()
            self.send("exit")
            try:
                self.child.stdin.close()
                self.child.wait(timeout=8)
            except (subprocess.TimeoutExpired, OSError):
                # Pipe EOF requests graceful shutdown for an active service.
                if not self.ready and self.child.poll() is None:
                    self.child.kill()
                    self.child.wait()
        self.app.quit()
        return False

    def destroy_view(self):
        self.opening = self.compatible = False
        if self.manager:
            self.manager.unregister_script_message_handler_in_world(CHANNEL, WORLD)
            self.manager = None
        if self.view:
            self.after_load = None
            view, self.view = self.view, None
            view.destroy()

    def open_view(self, address):
        self.destroy_view()
        manager = WebKit.UserContentManager()
        manager.connect("script-message-received::" + CHANNEL, self.core_message)
        if not manager.register_script_message_handler_in_world(CHANNEL, WORLD):
            self.status("无法创建隔离桌面环境。请检查 WebKitGTK 版本并重试。", True)
            return
        self.manager = manager
        manager.add_script(WebKit.UserScript.new_for_world(
            CORE_BUTTONS, WebKit.UserContentInjectedFrames.TOP_FRAME,
            WebKit.UserScriptInjectionTime.START, WORLD, None, None))
        view = self.view = WebKit.WebView(web_context=self.context, user_content_manager=manager)
        if self.software:
            view.get_settings().set_hardware_acceleration_policy(WebKit.HardwareAccelerationPolicy.NEVER)
        view.connect("close", self.quit)
        view.connect("decide-policy", self.policy)
        view.connect("context-menu", lambda *_: True)
        view.connect("create", lambda *_: None)
        view.connect("load-failed", self.load_failed)
        view.connect("web-process-terminated", self.process_failed)
        self.stack.add_named(view, "infin")
        view.show()
        self.stack.set_visible_child(view)
        self.opening = self.first_navigation = True
        self.deadline = time.monotonic() + 45
        view.load_uri(address)
        GLib.timeout_add(400, self.check_page, view)

    def check_page(self, view):
        if view is not self.view or not self.opening or self.closing:
            return False
        if self.current_page(view):
            def loaded(compatible):
                if not self.opening:
                    return
                self.opening = False
                self.compatible = compatible
                if not compatible:
                    self.inform("旧版服务已连接。请配套使用同一版本的 infin-console，窗口菜单的切换功能已暂停。")
                action, self.after_load = self.after_load, None
                if action:
                    GLib.idle_add(action)

            def checked(ok):
                if ok and self.opening:
                    self.evaluate("typeof window.infinDesktop?.canChange === 'function'", loaded)

            self.evaluate("typeof window.infinCanClose === 'function' && "
                          "!!document.querySelector('#app .st-top, #app .w-side')", checked)
        return True

    def core_message(self, manager, message):
        if (manager is not self.manager or self.opening or not self.compatible or not self.current_page(self.view)
                or not self.window.get_visible()):
            return
        value = message.get_js_value()
        if value.is_string():
            mode = CORE_ACTIONS.get(value.to_string())
            if mode:
                self.relaunch(mode, from_page=True)

    def process_failed(self, view, *_):
        if self.view is view and not self.closing:
            self.software = True
            self.opening = False
            self.status("窗口渲染已中断。重试将使用软件渲染，保持本机代理运行。", True)

    def load_failed(self, view, *_):
        if self.view is view and not self.closing:
            self.opening = False
            self.status("主窗口加载失败。可重新连接，不会重启代理。", True)
        return True

    def policy(self, view, decision, kind):
        if kind == WebKit.PolicyDecisionType.NAVIGATION_ACTION:
            uri = decision.get_navigation_action().get_request().get_uri()
            if self.view is view and self.first_navigation and WINDOW.fullmatch(uri):
                self.first_navigation = False
                return False
            if self.current_page(view) and BLOB.fullmatch(uri):
                decision.download()
                return True
            decision.ignore()
            return True
        if kind == WebKit.PolicyDecisionType.NEW_WINDOW_ACTION:
            decision.ignore()
            return True
        return False

    def download(self, context, download):
        request = download.get_request()
        if (not self.current_page(download.get_web_view()) or not request
                or not BLOB.fullmatch(request.get_uri())):
            download.cancel()
            return
        download.connect("decide-destination", self.choose_file)

    def choose_file(self, download, suggested):
        dialog = Gtk.FileChooserNative.new(
            "导出文件", self.window, Gtk.FileChooserAction.SAVE, "保存", "取消")
        dialog.set_do_overwrite_confirmation(True)
        name = (suggested or "").split("/")[-1]
        if name not in ("infin-backup.json", "infin-config.json", "infin-runtime.json", "infin-usage.json",
                        "infin-redacted.har", "infin-wg.conf", "infin-debug-ca.pem"):
            name = "infin-export.json"
        dialog.set_current_name(name)
        path = dialog.get_filename() if dialog.run() == Gtk.ResponseType.ACCEPT else None
        dialog.destroy()
        if not path:
            download.cancel()
            return True
        # WebKit writes a private file first. Cancel/failure leaves existing backups intact.
        target = Path(path)
        try:
            folder = tempfile.TemporaryDirectory(dir=target.parent)
        except OSError:
            download.cancel()
            self.dialog("无法在此位置写入文件。")
            return True
        saved = Path(folder.name) / "export.json"
        failed = False

        def fail(*_):
            nonlocal failed
            failed = True

        def finish(*_):
            try:
                if failed:
                    raise OSError()
                saved.chmod(0o600)
                os.replace(saved, target)
            except OSError:
                if not self.closing:
                    self.dialog("文件未能保存，请重试。")
            finally:
                folder.cleanup()

        download.connect("failed", fail)
        download.connect("finished", finish)
        download.set_destination(saved.as_uri())
        return True


def main(argv):
    os.umask(0o077)
    if argv in (["--install-launcher"], ["--remove-launcher"]):
        install = argv[0] == "--install-launcher"
        try:
            setting(MENU, launcher(), install)
        except (ValueError, OSError) as error:
            print("无法更改桌面入口：", error, file=sys.stderr)
            return 1
        print("已添加应用菜单入口。" if install else "已移除应用菜单入口。")
        return 0
    link = argv[0] if len(argv) == 1 and web_import_link(argv[0]) else None
    if argv and not link and argv not in (["--silent"], ["--diagnose"]):
        print("Usage: ./infin [--silent | --diagnose | --install-launcher | --remove-launcher]")
        return 0 if argv == ["--help"] else 2
    try:
        load_gtk()
    except (ImportError, ValueError):
        message = ("请安装 Python 3、PyGObject、GTK 3 和 WebKitGTK 2.40 或更高版本"
                   "（WebKit2 接口 4.1 或 4.0）。可在终端运行 ./infin --diagnose。")
        print(message, file=sys.stderr)
        if argv != ["--diagnose"] and "Gtk" in globals() and Gtk.init_check()[0]:
            dialog = Gtk.MessageDialog(text=message, message_type=Gtk.MessageType.WARNING,
                                       buttons=Gtk.ButtonsType.OK)
            dialog.run()
            dialog.destroy()
        return 1
    if argv == ["--diagnose"]:
        return diagnose()
    if not Gtk.init_check()[0]:
        print("没有可用的图形会话。无桌面 Linux 请使用 ./infin-console --help。", file=sys.stderr)
        return 1
    return Desktop("--silent" in argv).run(link)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
