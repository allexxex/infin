import AppKit
import Darwin
import Foundation
import ServiceManagement

@main @MainActor final class InfinMenu: NSObject, NSApplicationDelegate {
    private var bar: NSStatusItem!
    private var app: Process?
    private var pipe: Pipe?
    private var ready = false
    private var closing = false
    private var quitting = false
    private var restartOption: String?
    private let status = NSMenuItem(title: "infin", action: nil, keyEquivalent: "")
    private let prefs = UserDefaults.standard
    private let fm = FileManager.default

    static func main() {
        _ = NSApplication.shared
        let delegate = InfinMenu()
        NSApp.setActivationPolicy(.accessory)
        NSApp.delegate = delegate
        withExtendedLifetime(delegate) { NSApp.run() }
    }
    func applicationDidFinishLaunching(_ notification: Notification) {
        bar = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        bar.button?.title = "∞"
        bar.button?.toolTip = "infin"
        let m = NSMenu()
        m.addItem(status)
        func entry(_ title: String,_ sel: Selector,_ selected: Bool = false) {
            let item = NSMenuItem(title: title, action: sel, keyEquivalent: "")
            item.target = self
            item.state = selected ? .on : .off
            m.addItem(item)
        }
        entry("打开工作台",#selector(openUI))
        entry("停止本机代理",#selector(stop))
        m.addItem(.separator())
        entry("安装或更新受管内核…",#selector(install))
        entry("回退内核…",#selector(rollback))
        entry("启动时从 GitHub 更新内核",#selector(updateMode(_:)),prefs.bool(forKey:"autoUpdate"))
        entry("模拟 DNS 时启用订阅 DoH…",#selector(dnsMode(_:)),prefs.bool(forKey:"subscriptionDoH"))
        if #available(macOS 13.0, *) {
            entry("登录后启动",#selector(login(_:)), SMAppService.mainApp.status == .enabled)
        }
        entry("停止并退出",#selector(quit))
        bar.menu = m
        launch(nil)
    }
    func send(_ command: String) {
        guard let pipe, app?.isRunning == true else { return }
        do { try pipe.fileHandleForWriting.write(contentsOf: Data((command+"\n").utf8)) }
        catch { status.title = "控制台通信已断开" }
    }
    private func shutdown() {
        guard !closing else { return }
        closing = true
        status.title = ready ? "正在停止代理和控制台…" : "正在等待启动任务结束…"
        send("exit")
        try? pipe?.fileHandleForWriting.close()
    }
    private func didExit(_ child: Process) {
        guard app === child else { return }
        app = nil
        pipe = nil
        ready = false
        closing = false
        if quitting {
            NSApp.reply(toApplicationShouldTerminate: true)
        } else if let option = restartOption {
            restartOption = nil
            launch(option)
        } else {
            status.title = "控制台已停止，请检查 18652 端口和内核"
        }
    }
    func launch(_ option: String?) {
        guard !closing, !quitting else { return }
        if app?.isRunning == true {
            restartOption = option
            shutdown()
            return
        }
        let p = Process(), input = Pipe(), output = Pipe()
        p.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/infin-console")
        var args = ["--desktop","--port","18652"]
        if prefs.bool(forKey: "subscriptionDoH") { args.append("--subscription-doh") }
        let local = fm.homeDirectoryForCurrentUser.appendingPathComponent("Library/Application Support/infin/cores/current.json")
        if let opt = option { args.append(opt) }
        else if prefs.bool(forKey:"autoUpdate") {args.append("--auto-update")}
        else if fm.fileExists(atPath:local.path) {args.append("--managed-core")}
        else {
            for file in ["/opt/homebrew/bin/sing-box","/usr/local/bin/sing-box"] where fm.isExecutableFile(atPath:file) {
                args += ["--core",file]
                break
            }
        }
        p.arguments = args
        p.standardInput = input
        p.standardOutput = output
        // A failing child must not terminate the menu process on a pipe write.
        _ = fcntl(input.fileHandleForWriting.fileDescriptor, F_SETNOSIGPIPE, 1)
        p.terminationHandler = { [weak self] child in
            DispatchQueue.main.async { self?.didExit(child) }
        }
        do {
            try p.run()
            app = p
            pipe = input
            ready = false
            status.title = args.contains("--auto-update") ? "正在检查受管内核…" : "正在启动本机工作台…"
            // Only the fixed, non-secret readiness marker is consumed. The
            // console opens the authorised URL itself over the private pipe.
            DispatchQueue.global(qos: .utility).async { [weak self] in
                var buffered = Data()
                let marker = Data("infin-ready\n".utf8)
                let reader = output.fileHandleForReading
                while let chunk = try? reader.read(upToCount: 4096), !chunk.isEmpty {
                    buffered.append(chunk)
                    if buffered.range(of: marker) != nil {
                        DispatchQueue.main.async {
                            guard let self, self.app === p, !self.closing, !self.ready else { return }
                            self.ready = true
                            self.status.title = "infin · 本机工作台 18652"
                            self.send("open")
                        }
                    }
                    buffered = Data(buffered.suffix(marker.count - 1))
                }
            }
        } catch { NSAlert(error:error).runModal() }
    }
    func relaunch(_ mode:String) {
        let a = NSAlert()
        a.messageText = "将停止当前代理并重启控制台。请先保存配置。"
        a.informativeText = mode == "--auto-update" ? "会从 GitHub 获取官方稳定版并核对发布摘要。" : "使用上一个已校验的版本。"
        a.addButton(withTitle:"继续")
        a.addButton(withTitle:"取消")
        if a.runModal() == .alertFirstButtonReturn { launch(mode) }
    }
    @objc func install() { relaunch("--auto-update") }
    @objc func rollback() { relaunch("--rollback-core") }
    @objc func updateMode(_ item:NSMenuItem) {
        item.state = item.state == .on ? .off : .on
        prefs.set(item.state == .on,forKey:"autoUpdate")
    }
    @objc func dnsMode(_ item:NSMenuItem) {
        if item.state != .on {
            let alert = NSAlert()
            alert.messageText = "允许订阅域名备用解析？"
            alert.informativeText = "遇到模拟 DNS 地址时，订阅域名会发给 Cloudflare，不含路径和密钥。下次启动控制台生效。"
            alert.addButton(withTitle: "允许")
            alert.addButton(withTitle: "取消")
            guard alert.runModal() == .alertFirstButtonReturn else { return }
        }
        item.state = item.state == .on ? .off : .on
        prefs.set(item.state == .on, forKey: "subscriptionDoH")
    }
    @objc func login(_ item:NSMenuItem) {
        if #available(macOS 13.0, *) {
            do {
                if item.state == .on { try SMAppService.mainApp.unregister() }
                else { try SMAppService.mainApp.register() }
                item.state = SMAppService.mainApp.status == .enabled ? .on : .off
                if SMAppService.mainApp.status == .requiresApproval {
                    SMAppService.openSystemSettingsLoginItems()
                }
            } catch { NSAlert(error:error).runModal() }
        }
    }
    @objc func stop() { if ready && !closing { send("stop") } }
    @objc func openUI() {
        if app?.isRunning != true { launch(nil) }
        else if ready && !closing { send("open") }
    }
    @objc func quit() { NSApp.terminate(nil) }
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard app?.isRunning == true else { return .terminateNow }
        quitting = true
        restartOption = nil
        shutdown()
        return .terminateLater
    }
    func applicationWillTerminate(_ notification:Notification) {
        try? pipe?.fileHandleForWriting.close()
    }
}
