#!/usr/bin/env python3
"""Optional Linux status menu. The console owns tokens and all network state."""
import os, pathlib, subprocess, shlex, signal
import gi
gi.require_version('Gtk', '3.0')
from gi.repository import Gtk, GLib
try:
    gi.require_version('AyatanaAppIndicator3','0.1')
    from gi.repository import AyatanaAppIndicator3 as Indicator
except (ValueError,ImportError):
    gi.require_version('AppIndicator3','0.1')
    from gi.repository import AppIndicator3 as Indicator

root=pathlib.Path(__file__).resolve().parent
home=pathlib.Path(os.environ.get("XDG_CONFIG_HOME") or pathlib.Path.home()/".config")
startup=home/"autostart"/"infin-console.desktop"
pref=home/"infin"/"tray-auto-update"
child=None
icon=Indicator.Indicator.new("infin",str(root/"infin.svg"),Indicator.IndicatorCategory.APPLICATION_STATUS)
icon.set_status(Indicator.IndicatorStatus.ACTIVE)
menu=Gtk.Menu()
def add(title,action):
    item=Gtk.MenuItem(label=title)
    item.connect("activate",action)
    menu.append(item)
    return item
def toggle(title,file,fn):
    item=Gtk.CheckMenuItem(label=title)
    item.set_active(file.exists())
    item.connect("toggled",lambda sender:fn(sender.get_active()))
    menu.append(item)
def setting(file,value,enabled):
    if enabled:
        file.parent.mkdir(mode=0o700,parents=True,exist_ok=True)
        file.write_text(value,encoding="utf-8")
    elif file.exists() and not file.is_symlink():
        file.unlink()
def auto(enabled):
    exe=str(root/"infin-tray.py").replace('\\','\\\\').replace('"','\\"').replace('%','%%').replace('$','\\$').replace(chr(96),'\\'+chr(96))
    setting(startup,'[Desktop Entry]\nType=Application\nName=infin\nExec=/usr/bin/python3 "'+exe+'" --silent\n',enabled)
def send(cmd):
    if child and child.poll() is None:
        try:
            child.stdin.write((cmd+"\n").encode())
            child.stdin.flush()
        except (OSError,ValueError):
            pass
def finish():
    global child
    if child and child.poll() is None:
        send("exit")
        child.stdin.close()
        try: child.wait(timeout=7)
        except subprocess.TimeoutExpired: return False
    child=None
    return True
def start(mode=None,show=True):
    global child
    if not finish():
        status.set_label("正在等待上一进程退出")
        return
    args=[str(root/"infin-console"),"--desktop","--port","18652"]
    if mode:args.append(mode)
    elif pref.exists():args.append("--auto-update")
    elif (home/"infin/cores/current.json").is_file():args.append("--managed-core")
    elif (root/"sing-box").is_file():args.extend(["--core",str(root/"sing-box")])
    if show:args.append("--open")
    child=subprocess.Popen(args,stdin=subprocess.PIPE,stdout=subprocess.DEVNULL)
    status.set_label("本机工作台 · 18652")
def relaunch(mode):
    dialog=Gtk.MessageDialog(message_type=Gtk.MessageType.QUESTION,buttons=Gtk.ButtonsType.YES_NO,text="此操作会停止当前代理并重启控制台。请先保存配置。继续吗？")
    ok=dialog.run()==Gtk.ResponseType.YES
    dialog.destroy()
    if ok:start(mode)
def quit_app(*args):
    if finish(): Gtk.main_quit()
    return False
def poll():
    if child and child.poll() is not None:status.set_label('已停止，请检查端口和内核')
    return True
status=add("infin",lambda sender:None)
status.set_sensitive(False)
add("打开工作台",lambda sender:send("open") if child and child.poll() is None else start())
add("停止本机代理",lambda sender:send("stop"))
add("从 GitHub 安装或更新内核…",lambda sender:relaunch("--auto-update"))
add("回退内核…",lambda sender:relaunch("--rollback-core"))
toggle("下次启动时联网更新内核",pref,lambda enabled:setting(pref,"1",enabled))
toggle("登录后启动托盘",startup,auto)
add("停止并退出",quit_app)
menu.show_all()
icon.set_menu(menu)
for sig in (signal.SIGTERM,signal.SIGINT):GLib.unix_signal_add(GLib.PRIORITY_DEFAULT,sig,quit_app)
GLib.timeout_add_seconds(2,poll)
start(show="--silent" not in os.sys.argv)
Gtk.main()

