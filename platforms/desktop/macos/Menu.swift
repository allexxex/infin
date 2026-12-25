import AppKit
import Darwin
import Foundation
import ServiceManagement
import WebKit

@main @MainActor final class InfinMenu: NSObject, NSApplicationDelegate, NSWindowDelegate,
    WKNavigationDelegate, WKUIDelegate, WKDownloadDelegate, WKScriptMessageHandler, NSMenuDelegate {
    private var window: NSWindow!
    private var content: WKWebView?
    private let hint = NSTextField(labelWithString: "正在启动 infin…")
    private let retry = NSButton(title: "重新连接", target: nil, action: nil)
    private let spinner = NSProgressIndicator()
    private typealias Core = DesktopSupport.Core
    private var activeCore = Core.system
    private var recoveredCore = false
    private var waitingForPage = false
    private var navigationStarted = false
    private var requestGeneration = 0
    private var exitReview = 0
    private var lastRecovery: Date?
    private var confirming = false
    private var checkingExit = false
    private var pendingImport: String?
    private var deferredAction: (() -> Void)?
    private var bundled: URL {
        Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/sing-box")
    }
    private var exports = [ObjectIdentifier: (folder: URL, target: URL, replace: Bool)]()

    private var bar: NSStatusItem!
    private var app: Process?
    private var pipe: Pipe?
    private var ready = false
    private var closing = false
    private var quitting = false
    private var restartOption: Core?
    private let status = NSMenuItem(title: "infin", action: nil, keyEquivalent: "")
    private let controlWorld = WKContentWorld.world(name: "local.infin.kernel-controls")
    private weak var startItem: NSMenuItem?
    private weak var stopItem: NSMenuItem?
    private let tunService = SMAppService.daemon(plistName: "local.infin.menu.tun.plist")
    private weak var tunServiceItem: NSMenuItem?
    private var lastTunMode: String?
    private var temporaryTun = false
    private var localTunInstalled: Bool {
        fm.fileExists(atPath: "/Library/LaunchDaemons/local.infin.menu.tun.local.plist")
    }
    private let prefs = UserDefaults.standard
    private weak var appUpdateItem: NSMenuItem?
    private var updatingApp = false
    private var pendingReplacement: URL?
    private let fm = FileManager.default

    static func main() {
        _ = NSApplication.shared
        let delegate = InfinMenu()
        NSApp.setActivationPolicy(.regular)
        NSApp.delegate = delegate
        withExtendedLifetime(delegate) { NSApp.run() }
    }
    func applicationDidFinishLaunching(_ notification: Notification) {
        // Launch Services normally routes a second launch to this delegate.
        // Also handle a direct second invocation of the bundle executable.
        if let id = Bundle.main.bundleIdentifier,
           let owner = NSRunningApplication.runningApplications(withBundleIdentifier: id).first(where: {
               DesktopSupport.shouldFocusExisting(candidate: $0.processIdentifier,
                   current: ProcessInfo.processInfo.processIdentifier,
                   launched: $0.isFinishedLaunching, terminated: $0.isTerminated)
           }) {
            DistributedNotificationCenter.default().postNotificationName(
                Notification.Name(DesktopSupport.signal), object: nil, userInfo: nil, deliverImmediately: true)
            owner.activate(options: [.activateIgnoringOtherApps])
            NSApp.terminate(nil)
            return
        }
        setupWindow()
        setupMenu()
        DistributedNotificationCenter.default().addObserver(
            self, selector: #selector(revealExisting(_:)), name: Notification.Name(DesktopSupport.signal), object: nil)

        bar = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        bar.button?.title = "∞"
        bar.button?.toolTip = "infin"
        let m = NSMenu()
        m.delegate = self
        m.autoenablesItems = false
        status.isEnabled = false
        m.addItem(status)
        @discardableResult func entry(_ title: String,_ sel: Selector,_ selected: Bool = false) -> NSMenuItem {
            let item = NSMenuItem(title: title, action: sel, keyEquivalent: "")
            item.target = self
            item.state = selected ? .on : .off
            m.addItem(item)
            return item
        }
        entry("显示 infin",#selector(openUI))
        startItem = entry("启动本机代理",#selector(startProxy))
        stopItem = entry("停止本机代理",#selector(stop))
        let serviceItem = NSMenuItem(title: "TUN 服务", action: nil, keyEquivalent: "")
        m.addItem(serviceItem)
        tunServiceItem = serviceItem
        refreshTunService()
        NotificationCenter.default.addObserver(self, selector: #selector(refreshTunAfterSettings(_:)),
            name: NSApplication.didBecomeActiveNotification, object: nil)
        m.addItem(.separator())
        appUpdateItem = entry("检查 infin 应用更新…",#selector(checkApplication))
        entry("自动检查应用更新",#selector(toggleAppChecks(_:)),!prefs.bool(forKey:"disableAppChecks"))
        m.addItem(.separator())
        entry("安装或更新受管内核…",#selector(install))
        entry("本次使用随附增强内核…",#selector(useBundled))
        entry("回退标准内核…",#selector(rollback))
        entry("启动时从 GitHub 更新内核",#selector(updateMode(_:)),prefs.bool(forKey:"autoUpdate"))
        entry("模拟 DNS 时启用订阅 DoH…",#selector(dnsMode(_:)),prefs.bool(forKey:"subscriptionDoH"))
        if #available(macOS 13.0, *) {
            entry("登录后启动",#selector(login(_:)), SMAppService.mainApp.status == .enabled)
        }
        entry("停止并退出",#selector(quit))
        bar.menu = m
        DispatchQueue.main.asyncAfter(deadline: .now() + 25) { [weak self] in self?.scheduledAppCheck() }
        if pendingImport != nil || !CommandLine.arguments.contains("--silent") { showWindow() }
        launch(nil)
    }

    private func scheduledAppCheck() {
        guard !closing else { return }
        if !prefs.bool(forKey:"disableAppChecks") &&
           Date().timeIntervalSince1970 - prefs.double(forKey:"appCheckedAt") >= 86400 {
            checkRelease(silent:true)
        }
        DispatchQueue.main.asyncAfter(deadline:.now() + 3600) { [weak self] in self?.scheduledAppCheck() }
    }
    @objc private func toggleAppChecks(_ sender: NSMenuItem) {
        let disable = sender.state == .on
        prefs.set(disable,forKey:"disableAppChecks")
        sender.state = disable ? .off : .on
        if !disable { checkRelease(silent:true) }
    }
    @objc private func checkApplication() { checkRelease(silent:false) }
    private func checkRelease(silent:Bool, download:String? = nil) {
        guard !updatingApp, !closing else { return }
        let p = Process(), output = Pipe()
        p.executableURL = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/infin-console")
        p.arguments = ["--mac-app-release"] + (download.map { [$0] } ?? [])
        p.standardOutput = output
        p.standardError = FileHandle.nullDevice
        p.standardInput = FileHandle.nullDevice
        updatingApp = true
        appUpdateItem?.isEnabled = false
        appUpdateItem?.title = download == nil ? "正在检查应用更新…" : "正在下载并校验应用…"
        do {
            var destination:URL?
            if download != nil {
                let root = Bundle.main.bundleURL.deletingLastPathComponent()
                guard fm.isWritableFile(atPath:root.path), !root.path.contains("/AppTranslocation/") else {
                    updatingApp = false
                    appUpdateItem?.isEnabled = true
                    appUpdateItem?.title = "检查 infin 应用更新…"
                    messageBox("请先将 infin 移至可写的应用程序目录，再更新。",cancel:false).runModal()
                    return
                }
                let folder = root.appendingPathComponent(".infin-update-" + UUID().uuidString, isDirectory:true)
                try fm.createDirectory(at:folder,withIntermediateDirectories:false,attributes:[.posixPermissions:0o700])
                destination = folder
                p.currentDirectoryURL = folder
            }
            let target = destination
            p.terminationHandler = { [weak self] child in
                let data = output.fileHandleForReading.readDataToEndOfFile()
                let version = String(data:data,encoding:.utf8)?.trimmingCharacters(in:.whitespacesAndNewlines) ?? ""
                let ok = child.terminationStatus == 0 && (download == nil || version == download)
                DispatchQueue.main.async {
                    self?.releaseResult(ok ? version : nil, silent:silent, folder:target)
                }
            }
            try p.run()
        } catch { releaseResult(nil,silent:silent,folder:nil) }
    }
    private func releaseResult(_ version:String?, silent:Bool, folder:URL?) {
        updatingApp = false
        appUpdateItem?.isEnabled = true
        appUpdateItem?.title = "检查 infin 应用更新…"
        guard !closing else { if let folder { try? fm.removeItem(at: folder) }; return }
        guard let version, version.isEmpty || version.range(of:"^[0-9]+[.][0-9]+[.][0-9]+$",options:.regularExpression) != nil else {
            if let folder { try? fm.removeItem(at:folder) }
            if !silent { messageBox("无法读取或校验 GitHub 正式版，请检查网络和应用目录权限后重试。",cancel:false).runModal() }
            return
        }
        prefs.set(Date().timeIntervalSince1970,forKey:"appCheckedAt")
        if version.isEmpty {
            if !silent { messageBox("当前已是最新可用的 macOS 版。",cancel:false).runModal() }
            return
        }
        if let folder {
            pendingReplacement = folder
            NSApp.terminate(nil)
            return
        }
        appUpdateItem?.title = "更新到 infin \(version)…"
        guard !silent else { return }
        let alert = messageBox("更新到 infin \(version)？将从 GitHub 下载并校验安装包，完成后断开连接并重启，保留已保存的配置和订阅。使用 TUN 时可能需要修复本机服务。",cancel:true)
        alert.buttons.first?.title = "一键更新"
        if alert.runModal() == .alertFirstButtonReturn { checkRelease(silent:false,download:version) }
    }

    // Invoked only after the existing unsaved-work guard and service shutdown.
    // Both bundles are on the same filesystem, so a failed swap leaves the
    // installed application untouched. Keep the previous bundle for rollback.
    private func finishAppUpdate(_ folder:URL) {
        let current = Bundle.main.bundleURL
        let staged = folder.appendingPathComponent("infin.app")
        guard renamex_np(current.path, staged.path, UInt32(RENAME_SWAP)) == 0 else {
            NSWorkspace.shared.activateFileViewerSelecting([staged])
            messageBox("系统未允许替换应用。旧版已保留，可在访达中手动安装已校验的新版。",cancel:false).runModal()
            return
        }
        let launcher = Process()
        launcher.executableURL = URL(fileURLWithPath:"/bin/sh")
        launcher.arguments = ["-c", #"while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; exec /usr/bin/open -n "$2""#, "infin", String(ProcessInfo.processInfo.processIdentifier), current.path]
        do { try launcher.run() }
        catch {
            _ = renamex_np(current.path, staged.path, UInt32(RENAME_SWAP))
            NSWorkspace.shared.activateFileViewerSelecting([current])
        }
    }

    // Keep a single view alive while the window is hidden so unsaved edits and
    // the current session survive closing and reopening the window.
    private func setupWindow() {
        let bounds = NSScreen.main?.visibleFrame.size ?? NSSize(width: 1200, height: 860)
        let size = NSSize(width: min(1190, bounds.width * 0.93), height: min(800, bounds.height * 0.9))
        window = NSWindow(contentRect: NSRect(origin: .zero, size: size),
                          styleMask: [.titled, .closable, .miniaturizable, .resizable],
                          backing: .buffered, defer: false)
        window.title = "infin"
        window.isReleasedWhenClosed = false
        window.contentMinSize = NSSize(width: 780, height: 510)
        window.delegate = self
        window.center()
        _ = window.setFrameAutosaveName("InfinMain")
        guard let base = window.contentView else { return }
        spinner.style = .spinning
        spinner.controlSize = .small
        spinner.isDisplayedWhenStopped = false
        hint.textColor = .secondaryLabelColor
        hint.alignment = .center
        retry.target = self
        retry.action = #selector(retryWindow)
        retry.bezelStyle = .rounded
        let loading = NSStackView(views: [spinner, hint, retry])
        loading.orientation = .vertical
        loading.alignment = .centerX
        loading.spacing = 14
        loading.translatesAutoresizingMaskIntoConstraints = false
        base.addSubview(loading)
        NSLayoutConstraint.activate([
            loading.centerXAnchor.constraint(equalTo: base.centerXAnchor),
            loading.centerYAnchor.constraint(equalTo: base.centerYAnchor)
        ])
    }

    private func setupMenu() {
        let mainMenu = NSMenu()
        func submenu(_ title: String) -> NSMenu {
            let item = NSMenuItem(title: title, action: nil, keyEquivalent: "")
            let menu = NSMenu(title: title)
            item.submenu = menu
            mainMenu.addItem(item)
            return menu
        }
        let appMenu = submenu("infin")
        appMenu.addItem(withTitle: "关于 infin", action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)), keyEquivalent: "")
        appMenu.addItem(.separator())
        appMenu.addItem(withTitle: "隐藏 infin", action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        appMenu.addItem(withTitle: "停止并退出 infin", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        let edit = submenu("编辑")
        // Send these to the first responder, including WKWebView input fields.
        edit.addItem(withTitle: "撤销", action: Selector(("undo:")), keyEquivalent: "z")
        edit.addItem(withTitle: "重做", action: Selector(("redo:")), keyEquivalent: "Z")
        edit.addItem(.separator())
        edit.addItem(withTitle: "剪切", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        edit.addItem(withTitle: "复制", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        edit.addItem(withTitle: "粘贴", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        edit.addItem(withTitle: "全选", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        let pages = submenu("前往")
        for (index, title) in DesktopSupport.navigation.enumerated() {
            if [5, 8, 10].contains(index) { pages.addItem(.separator()) }
            let shortcut = index < 9 ? String(index + 1) : ""
            let item = pages.addItem(withTitle: title, action: #selector(goToPage(_:)), keyEquivalent: shortcut)
            item.target = self
            item.tag = index
        }
        let windows = submenu("窗口")
        windows.addItem(withTitle: "显示 infin", action: #selector(openUI), keyEquivalent: "0").target = self
        windows.addItem(withTitle: "最小化", action: #selector(NSWindow.performMiniaturize(_:)), keyEquivalent: "m")
        windows.addItem(withTitle: "关闭窗口", action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        NSApp.mainMenu = mainMenu
        NSApp.windowsMenu = windows
    }

    @objc private func revealExisting(_ note: Notification) {
        // No data or command in a notification can change proxy state.
        if !quitting && !closing { showWindow() }
    }

    private func showWindow() {
        if window.isMiniaturized { window.deminiaturize(nil) }
        NSApp.activate(ignoringOtherApps: true)
        window.makeKeyAndOrderFront(nil)
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool {
        sender.orderOut(nil)
        return false
    }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if window != nil { openUI() }
        return false
    }

    private func showState(_ text: String, failed: Bool = false) {
        status.title = text
        startItem?.isEnabled = false
        stopItem?.isEnabled = ready && !closing && !quitting
        hint.stringValue = text
        retry.isHidden = !failed
        if failed { spinner.stopAnimation(nil) }
        else { spinner.startAnimation(nil) }
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        guard menu === bar?.menu else { return }
        refreshTunService()
        refreshMenuState()
    }

    @objc private func refreshTunAfterSettings(_ note: Notification) {
        refreshTunService()
    }

    // The native menu owns registration. Web content cannot request an
    // installation or change the authorization mode on the private pipe.
    private func refreshTunService() {
        guard let item = tunServiceItem else { return }
        let state = tunService.status
        let title: String
        let mode: String
        let installed = localTunInstalled
        if installed {
            temporaryTun = false
            title = fm.fileExists(atPath: "/private/var/run/local.infin.menu.tun.local.sock")
                ? "本机服务已安装" : "已安装，等待系统启动"
            mode = "mac-tun-service"
        } else {
            switch state {
            case .enabled:
                title = "已注册"
                mode = "mac-tun-service"
            case .requiresApproval:
                title = "待批准"
                mode = "mac-tun-pending"
            case .notRegistered, .notFound:
                title = temporaryTun ? "临时授权" : "未安装"
                mode = temporaryTun ? "mac-tun-temporary" : "mac-tun-needs-install"
            @unknown default:
                title = "状态未知"
                mode = "mac-tun-pending"
            }
        }
        if lastTunMode != mode, pipe != nil, app?.isRunning == true, !closing {
            send(mode)
            lastTunMode = mode
        }
        item.title = "TUN 服务 · " + title
        let choices = NSMenu(title: "TUN 服务")
        func add(_ label: String, _ action: Selector) {
            let choice = NSMenuItem(title: label, action: action, keyEquivalent: "")
            choice.target = self
            choices.addItem(choice)
        }
        if installed {
            add("修复本机 TUN 服务…", #selector(installLocalTun))
            add("卸载本机 TUN 服务…", #selector(removeLocalTun))
        } else if state == .notRegistered || state == .notFound {
            add("安装本机 TUN 服务…", #selector(installLocalTun))
            if state == .notRegistered {
                add("使用系统注册方式…", #selector(installTunService))
            }
            add(temporaryTun ? "停用临时授权" : "临时授权（每次可能要求密码）", #selector(toggleTemporaryTun))
        } else if state == .requiresApproval {
            add("查看修复说明…", #selector(tunServiceHelp))
        }
        add("打开后台运行设置…", #selector(openTunSettings))
        if !installed && (state == .enabled || state == .requiresApproval) {
            choices.addItem(.separator())
            add("卸载 TUN 服务…", #selector(removeTunService))
        }
        item.submenu = choices
    }

    @objc private func toggleTemporaryTun() {
        temporaryTun.toggle()
        refreshTunService()
    }

    @objc private func installLocalTun() { openTunPackage(removing: false) }
    @objc private func removeLocalTun() { openTunPackage(removing: true) }

    private func openTunPackage(removing: Bool) {
        let file = removing ? "Remove-TUN" : "Install-TUN"
        guard let package = Bundle.main.url(forResource: file, withExtension: "pkg") else {
            tunServiceHelp()
            return
        }
        let detail = removing
            ? "系统安装器将卸载 infin 的本机 TUN 服务。请先关闭 TUN。配置和订阅会保留。"
            : "系统安装器将请求管理员授权，安装按需启动的本机网络服务。服务只接受本机当前账户和匹配签名的 infin 控制台，不会读取订阅。安装本身不会开启 TUN。"
        let alert = messageBox(detail, cancel: true)
        alert.messageText = removing ? "卸载本机 TUN 服务？" : "安装或修复本机 TUN 服务？"
        alert.buttons.first?.title = "打开系统安装器"
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        if !NSWorkspace.shared.open(package) { tunServiceHelp() }
    }

    @objc private func openTunSettings() {
        SMAppService.openSystemSettingsLoginItems()
    }

    @objc private func tunServiceHelp() {
        let alert = messageBox("请使用完整的 infin.app，在应用程序目录中打开。若已移动或重新构建，请先用原版卸载服务，再从新版安装。", cancel: false)
        alert.runModal()
    }

    @objc private func installTunService() {
        guard tunService.status == .notRegistered else { refreshTunService(); return }
        let alert = messageBox("安装后，请在系统设置中允许 infin 在后台运行。服务仅在请求 TUN 时创建虚拟网卡和路由，不读取订阅。安装不会开启 TUN。", cancel: true)
        alert.messageText = "安装 TUN 服务？"
        alert.buttons.first?.title = "安装"
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        do {
            try tunService.register()
            if tunService.status == .requiresApproval { openTunSettings() }
        } catch {
            let notice = NSAlert(error: error)
            notice.informativeText += "\n请确认已将应用移到应用程序目录，且系统允许后台运行。"
            notice.runModal()
        }
        refreshTunService()
    }

    @objc private func removeTunService() {
        guard tunService.status == .enabled || tunService.status == .requiresApproval else {
            refreshTunService()
            return
        }
        let alert = messageBox("当前连接会保持到你关闭 TUN。再次使用时可重新安装或选择临时授权。配置和订阅不变。", cancel: true)
        alert.messageText = "卸载 TUN 服务？"
        alert.buttons.first?.title = "卸载"
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        do { try tunService.unregister() }
        catch { NSAlert(error: error).runModal() }
        refreshTunService()
    }

    private func refreshMenuState() {
        // Only reflect the live editor's controls. A running console does
        // not imply the proxy is active, or that its core is available.
        let available = ready && !closing && !quitting && app?.isRunning == true
        stopItem?.isEnabled = available
        guard available, let view = content, !view.isHidden, view.url?.absoluteString == DesktopSupport.page else {
            startItem?.isEnabled = false
            return
        }
        startItem?.isEnabled = true
        let check = """
        (() => {
          if (window.top !== window || location.hash) return '';
          return window.infinDesktop?.state() ?? '';
        })()
        """
        view.evaluateJavaScript(check) { [weak self, weak view] value, _ in
            guard let self, let view, self.content === view, self.ready, !self.closing, !self.quitting,
                  self.app?.isRunning == true, view.url?.absoluteString == DesktopSupport.page else { return }
            let state = value as? String ?? ""
            self.startItem?.isEnabled = state == "stopped" || state == "locked" || state == "missing"
            self.startItem?.title = state == "locked" ? "解锁本机配置…" : state == "missing" ? "打开内核管理…" : "启动本机代理"
            // Retain an emergency stop action if the UI is unavailable.
            self.stopItem?.isEnabled = state == "running" || state.isEmpty
            let labels = ["running": "本机代理运行中", "stopped": "本机代理已停止", "locked": "本机配置已锁定",
                          "missing": "未找到可用内核"]
            self.status.title = (labels[state] ?? "无法确认当前代理状态") + (self.recoveredCore ? " · 本次已回退到随附内核" : "")
        }
    }
    private func discardPage() {
        requestGeneration += 1
        waitingForPage = false
        navigationStarted = false
        content?.navigationDelegate = nil
        content?.uiDelegate = nil
        content?.configuration.userContentController.removeScriptMessageHandler(
            forName: DesktopSupport.channel, contentWorld: controlWorld)
        content?.stopLoading()
        content?.removeFromSuperview()
        content = nil
    }
    private func showFailure(_ text: String = "本机服务不可用。请检查 18652 端口和应用文件，再重试。") {
        deferredAction = nil
        discardPage()
        showState(text, failed: true)
    }
    @objc private func retryWindow() {
        guard !quitting, !closing else { return }
        if ready && app?.isRunning == true { requestPage() }
        else if app?.isRunning != true { launch(nil) }
    }

    private func requestPage() {
        guard ready, !waitingForPage, content == nil, let process = app, process.isRunning else { return }
        requestGeneration += 1
        let ticket = requestGeneration
        waitingForPage = true
        showState("正在连接本机服务…")
        send("window")
        DispatchQueue.main.asyncAfter(deadline: .now() + 12) { [weak self] in
            guard let self, self.app === process, self.waitingForPage,
                  self.requestGeneration == ticket, self.ready, !self.closing else { return }
            self.showFailure("窗口连接超时。重试会保留当前代理。")
        }
    }
    // A line from the private child pipe must match the entire fixed endpoint.
    // Never send the URL to Launch Services, program arguments or logs.
    private func receive(_ line: String, from process: Process) {
        guard app === process, !closing, !quitting else { return }
        if line == "infin-ready", !ready {
            ready = true
            requestPage()
            return
        }
        let marker = "infin-window "
        guard ready, waitingForPage, content == nil, line.hasPrefix(marker) else { return }
        waitingForPage = false
        let address = String(line.dropFirst(marker.count))
        guard DesktopSupport.accepts(address), let url = URL(string: address), let base = window.contentView else {
            showFailure("无法验证本机服务地址。")
            return
        }
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .default()
        config.preferences.javaScriptCanOpenWindowsAutomatically = false
        let controller = WKUserContentController()
        controller.add(self, contentWorld: controlWorld, name: DesktopSupport.channel)
        controller.addUserScript(WKUserScript(source: Self.coreButtons, injectionTime: .atDocumentStart,
                                               forMainFrameOnly: true, in: controlWorld))
        config.userContentController = controller
        let view = WKWebView(frame: base.bounds, configuration: config)
        view.navigationDelegate = self
        view.uiDelegate = self
        view.allowsBackForwardNavigationGestures = false
        view.autoresizingMask = [.width, .height]
        view.isHidden = true
        base.addSubview(view)
        content = view
        view.load(URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 15))
        DispatchQueue.main.asyncAfter(deadline: .now() + 30) { [weak self, weak view] in
            guard let self, let view, self.content === view, view.isHidden, !self.closing else { return }
            self.showFailure("窗口加载超时。重试不会重启代理。")
        }
    }

    func send(_ command: String) {
        guard ["window", "stop", "exit", "mac-tun-temporary", "mac-tun-pending", "mac-tun-service", "mac-tun-needs-install"].contains(command),
              let pipe, app?.isRunning == true else { return }
        do { try pipe.fileHandleForWriting.write(contentsOf: Data((command+"\n").utf8)) }
        catch { status.title = "本机服务连接已断开" }
    }
    private func shutdown() {
        guard !closing else { return }
        closing = true
        discardPage()
        showState("正在关闭本机服务…")
        if ready { send("exit") }
        else if let child = app, child.isRunning { child.terminate() }
        try? pipe?.fileHandleForWriting.close()
        // A slow exit never launches another copy over the same port.
        // Only send SIGTERM to the exact owned child if EOF was insufficient.
        if let child = app {
            DispatchQueue.main.asyncAfter(deadline: .now() + 15) { [weak self, weak child] in
                guard let self, let child, self.app === child, self.closing, child.isRunning else { return }
                self.showState("正在等待本机服务退出，现有端口尚未释放…")
                child.terminate()
            }
        }
    }
    private func didExit(_ child: Process) {
        guard app === child else { return }
        let failedBeforeReady = !ready && !closing
        deferredAction = nil
        discardPage()
        app = nil
        pipe = nil
        ready = false
        closing = false
        if quitting {
            NSApp.reply(toApplicationShouldTerminate: true)
        } else if let option = restartOption {
            restartOption = nil
            launch(option)
        } else if failedBeforeReady && activeCore.canRecoverWithBundle && fm.isExecutableFile(atPath: bundled.path) {
            // The console already tries the previous verified managed file.
            // One offline fallback leaves both the pointer and preferences intact.
            launch(.bundled, recovering: true)
        } else {
            showFailure()
        }
    }

    private func launch(_ option: Core?, recovering: Bool = false) {
        guard !closing, !quitting else { return }
        if app?.isRunning == true {
            guard let option else { return }
            restartOption = option
            shutdown()
            return
        }
        discardPage()
        let p = Process(), input = Pipe(), output = Pipe()
        let helper = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/infin-console")
        guard fm.isExecutableFile(atPath: helper.path) else {
            showFailure("应用缺少可执行的本机服务，请重新构建完整应用。")
            return
        }
        p.executableURL = helper
        let local = fm.homeDirectoryForCurrentUser.appendingPathComponent("Library/Application Support/infin/cores/current.json")
        activeCore = option ?? Core.preferred(autoUpdate: prefs.bool(forKey:"autoUpdate"),
            managed: fm.fileExists(atPath: local.path), bundled: fm.isExecutableFile(atPath: bundled.path))
        recoveredCore = recovering
        let system = ["/opt/homebrew/bin/sing-box", "/usr/local/bin/sing-box"].first { fm.isExecutableFile(atPath: $0) }
        let args = activeCore.arguments(bundled: bundled.path, system: system, doh: prefs.bool(forKey:"subscriptionDoH"))
        p.arguments = args
        p.standardInput = input
        p.standardOutput = output
        p.standardError = FileHandle.nullDevice
        // A failing child must not terminate the menu process on a pipe write.
        _ = fcntl(input.fileHandleForWriting.fileDescriptor, F_SETNOSIGPIPE, 1)
        p.terminationHandler = { [weak self] child in
            DispatchQueue.main.async { self?.didExit(child) }
        }
        do {
            try p.run()
            app = p
            pipe = input
            lastTunMode = nil
            refreshTunService()
            ready = false
            showState(args.contains("--auto-update") ? "正在检查受管内核…" : "正在启动本机服务…")
            // Only a child that has never completed the startup handshake can time out here.
            let delay: TimeInterval = activeCore == .update ? 420 : 40
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self, weak p] in
                guard let self, let p, self.app === p, p.isRunning, !self.ready, !self.closing else { return }
                p.terminate()
            }
            DispatchQueue.global(qos: .utility).async { [weak self] in
                var buffered = Data()
                let reader = output.fileHandleForReading
                while true {
                    let chunk = reader.availableData
                    if chunk.isEmpty { break }
                    buffered.append(chunk)
                    while let newline = buffered.firstIndex(of: 10) {
                        let line = String(decoding: buffered[..<newline], as: UTF8.self)
                        buffered.removeSubrange(...newline)
                        DispatchQueue.main.async { [weak self] in self?.receive(line, from: p) }
                    }
                    if buffered.count > 512 { buffered.removeAll(keepingCapacity: true) }
                }
            }
        } catch { showFailure() }
    }
    // This controller exists only in a private WKContentWorld. Imported page
    // data cannot access the handler or synthesize a trusted button click.
    private static let coreButtons = #"""
    (() => {
      const here = () => window === window.top && location.origin === 'http://127.0.0.1:18652' &&
        location.pathname === '/' && location.search === '?desktop=1';
      if (!here() || !/^#token=[a-f0-9]{64}$/.test(location.hash)) return;
      addEventListener('DOMContentLoaded', () => {
        if (here()) document.documentElement.dataset.infinMac = '1';
      }, {capture:true, once:true});
      addEventListener('click', event => {
        if (!event.isTrusted || !here() || location.hash || event.button !== 0) return;
        const button = event.target?.closest?.('#app .w-main article button[data-act]');
        if (!button || button.disabled || !button.isConnected) return;
        const code = button.dataset.act;
        if (!['core-install','core-bundled','core-rollback'].includes(code)) return;
        event.preventDefault();
        event.stopImmediatePropagation();
        window.webkit.messageHandlers.infinMacKernel.postMessage(code);
      }, true);
    })()
    """#

    private func trustedEditor(_ view: WKWebView, _ frame: WKFrameInfo) -> Bool {
        guard ready, !closing, !quitting, app?.isRunning == true, content === view, !view.isHidden else { return false }
        let origin = frame.securityOrigin
        return DesktopSupport.canUseEditor(document: view.url?.absoluteString, frame: frame.request.url?.absoluteString,
            mainFrame: frame.isMainFrame, scheme: origin.protocol, host: origin.host, port: origin.port)
    }

    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        guard let view = message.webView, let code = message.body as? String,
              view.configuration.userContentController === userContentController,
              let mode = DesktopSupport.requestedCore(command: code, channel: message.name,
                privateWorld: message.world == controlWorld,
                active: window.isKeyWindow && window.isVisible && !confirming && !checkingExit,
                trustedEditor: trustedEditor(view, message.frameInfo)) else { return }
        relaunch(mode)
    }

    // Navigation actions run only in the currently verified local document.
    private func perform(_ script: String, completion: @escaping (Bool) -> Void) {
        guard let view = content, !view.isHidden, ready, !closing, !quitting,
              app?.isRunning == true, isAppPage(view.url) else { return }
        view.evaluateJavaScript(script) { [weak self, weak view] result, _ in
            guard let self, let view, self.content === view, self.ready, !self.closing, !self.quitting,
                  self.isAppPage(view.url) else { return }
            completion((result as? Bool) == true)
        }
    }

    // Launch Services can deliver the URL before the initial page exists.
    func application(_ application: NSApplication, open urls: [URL]) {
        guard !closing, !quitting, !confirming, pendingImport == nil, urls.count == 1,
              let link = urls.first?.absoluteString, DesktopSupport.acceptsImport(link) else { return }
        pendingImport = link
        guard window != nil else { return }
        openUI()
        deliverImport()
    }

    private func deliverImport() {
        guard let link = pendingImport, let view = content, !view.isHidden, ready,
              !closing, !quitting, view.url?.absoluteString == DesktopSupport.page else { return }
        pendingImport = nil
        // Only base64 data enters the script, never the incoming URL itself.
        let payload = Data(link.utf8).base64EncodedString()
        perform("window.infinDesktop?.importLink(atob('\(payload)')) === true") { [weak self] ok in
            if !ok { self?.messageBox("请先完成当前操作，再重新点击导入链接。", cancel: false).runModal() }
        }
    }

    private static let canLeave = """
    (() => {
      return window.top === window && !location.hash && window.infinDesktop?.canChange() === true;
    })()
    """

    private func afterEditing(_ action: @escaping () -> Void) {
        guard !confirming, !checkingExit, !closing, !quitting else { return }
        openUI()
        if content?.isHidden != false {
            if app?.isRunning == true {
                deferredAction = action
                if ready, content == nil { requestPage() }
            }
            return
        }
        perform(Self.canLeave) { [weak self] ok in
            guard let self, !self.confirming else { return }
            if ok { action() }
            else {
                self.confirming = true
                self.messageBox("请先完成当前操作，保存或取消编辑后再试。", cancel: false).runModal()
                self.confirming = false
            }
        }
    }

    @objc private func goToPage(_ item: NSMenuItem) {
        guard let page = DesktopSupport.pageIndex(item.tag) else { return }
        afterEditing { [weak self] in
            self?.perform("""
            (() => {
              return window.infinDesktop?.go(\(page)) === true;
            })()
            """) { _ in }
        }
    }

    @objc private func startProxy() {
        afterEditing { [weak self] in
            self?.perform("""
            (() => {
              return window.infinDesktop?.start() === true;
            })()
            """) { _ in }
        }
    }

    private func relaunch(_ mode: Core) {
        let description: String
        switch mode {
        case .update: description = "从 GitHub 获取官方稳定版并核对发布摘要。"
        case .rollback: description = "回退到上一个已校验的受管版本。"
        case .bundled:
            guard fm.isExecutableFile(atPath: bundled.path) else {
                messageBox("未找到随附内核，请重新构建完整应用。", cancel: false).runModal()
                return
            }
            description = "本次改用随附增强内核，下次启动仍按原设置选择。"
        default: return
        }
        let confirm: () -> Void = { [weak self] in
            guard let self, !self.confirming, !self.closing, !self.quitting else { return }
            let prior = self.content
            let request = self.requestGeneration
            let alert = NSAlert()
            alert.messageText = "切换内核将停止当前连接并重启本机服务。"
            alert.informativeText = description
            alert.addButton(withTitle: "继续")
            alert.addButton(withTitle: "取消")
            self.confirming = true
            let accepted = alert.runModal() == .alertFirstButtonReturn
            self.confirming = false
            guard DesktopSupport.confirmRestart(approved: accepted, sameView: self.content === prior,
                prior: request, current: self.requestGeneration, closing: self.closing, quitting: self.quitting) else { return }
            if prior == nil { self.launch(mode) }
            else { self.afterEditing { [weak self] in self?.launch(mode) } }
        }
        if app?.isRunning == true { afterEditing(confirm) }
        else { confirm() }
    }
    @objc func install() { relaunch(.update) }
    @objc private func useBundled() { relaunch(.bundled) }
    @objc func rollback() { relaunch(.rollback) }
    @objc func updateMode(_ item:NSMenuItem) {
        item.state = item.state == .on ? .off : .on
        prefs.set(item.state == .on,forKey:"autoUpdate")
    }
    @objc func dnsMode(_ item:NSMenuItem) {
        if item.state != .on {
            let alert = NSAlert()
            alert.messageText = "允许订阅域名备用解析？"
            alert.informativeText = "遇到模拟 DNS 地址时，订阅域名会发给 Cloudflare，不含路径和密钥。下次启动 infin 生效。"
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
        guard !quitting else { return }
        showWindow()
        if app?.isRunning != true && !closing { launch(nil) }
    }
    @objc func quit() { NSApp.terminate(nil) }
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard app?.isRunning == true else { return .terminateNow }
        if quitting || checkingExit { return .terminateLater }
        restartOption = nil
        deferredAction = nil
        if let view = content, !view.isHidden, !closing {
            checkingExit = true
            exitReview += 1
            let ticket = exitReview
            view.evaluateJavaScript(Self.canLeave) { [weak self, weak view] value, _ in
                guard let self, self.exitReview == ticket else { return }
                self.finishExitReview(view != nil && self.content === view && value as? Bool == true)
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + 5) { [weak self] in
                if self?.exitReview == ticket { self?.finishExitReview(false) }
            }
        } else {
            quitting = true
            shutdown()
        }
        return .terminateLater
    }

    private func finishExitReview(_ safe: Bool) {
        guard checkingExit else { return }
        exitReview += 1
        if !safe, let folder = pendingReplacement {
            pendingReplacement = nil
            try? fm.removeItem(at:folder)
            checkingExit = false
            NSApp.reply(toApplicationShouldTerminate: false)
            showWindow()
            messageBox("暂未更新。请先完成编辑并保存配置，再重试。",cancel:false).runModal()
            return
        }
        if !safe {
            showWindow()
            let alert = NSAlert()
            alert.messageText = "配置可能还未保存。"
            alert.informativeText = "继续退出会丢失未保存的输入并停止当前连接。"
            alert.addButton(withTitle: "继续编辑")
            alert.addButton(withTitle: "仍然退出")
            if alert.runModal() != .alertSecondButtonReturn {
                checkingExit = false
                NSApp.reply(toApplicationShouldTerminate: false)
                return
            }
        }
        checkingExit = false
        quitting = true
        if app?.isRunning == true { shutdown() }
        else { NSApp.reply(toApplicationShouldTerminate: true) }
    }
    func applicationWillTerminate(_ notification:Notification) {
        DistributedNotificationCenter.default().removeObserver(self)
        discardPage()
        try? pipe?.fileHandleForWriting.close()
        for export in exports.values { try? fm.removeItem(at: export.folder) }
        if let folder = pendingReplacement { finishAppUpdate(folder) }
    }
}

extension InfinMenu {
    // The desktop process only hosts the app document. No redirects, popups,
    // arbitrary local pages, or external navigations may replace it.
    private func isAppPage(_ url: URL?) -> Bool {
        guard let address = url?.absoluteString else { return false }
        return address == DesktopSupport.page || DesktopSupport.accepts(address)
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard content === webView, ready, !closing, !quitting, app?.isRunning == true,
              let url = navigationAction.request.url else { return .cancel }
        if navigationAction.shouldPerformDownload, navigationAction.sourceFrame.isMainFrame,
           !webView.isHidden, isAppPage(webView.url),
           DesktopSupport.allowsBlob(url.absoluteString) { return .download }
        guard !navigationStarted, navigationAction.targetFrame?.isMainFrame == true,
              navigationAction.request.httpMethod == "GET", isAppPage(url) else { return .cancel }
        navigationStarted = true
        return .allow
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationResponse: WKNavigationResponse) async -> WKNavigationResponsePolicy {
        guard content === webView, ready, !closing, navigationResponse.isForMainFrame,
              let response = navigationResponse.response as? HTTPURLResponse,
              response.statusCode == 200, response.mimeType == "text/html", isAppPage(response.url)
        else {
            if content === webView && webView.isHidden { showFailure() }
            return .cancel
        }
        return .allow
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        awaitEditor(webView)
    }

    private func awaitEditor(_ view: WKWebView) {
        // Finishing the document download does not imply that the editor has
        // connected and loaded its data. The per-view timer bounds retries.
        guard content === view, view.isHidden, ready, !closing, !quitting else { return }
        let check = "window.top===window && !location.hash && typeof window.infinDesktop?.canChange==='function' && !!document.querySelector('#app .st-top')"
        view.evaluateJavaScript(check) { [weak self, weak view] value, _ in
            guard let self, let view, self.content === view, self.ready, !self.closing, !self.quitting else { return }
            guard value as? Bool == true, self.isAppPage(view.url) else {
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.35) { [weak self, weak view] in
                    if let view { self?.awaitEditor(view) }
                }
                return
            }
            self.spinner.stopAnimation(nil)
            self.status.title = self.recoveredCore ? "受管版本不可用，本次使用随附内核" : "本机服务已就绪"
            view.isHidden = false
            self.window.makeFirstResponder(view)
            self.refreshMenuState()
            self.deliverImport()
            if let action = self.deferredAction {
                self.deferredAction = nil
                self.afterEditing(action)
            }
        }
    }
    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        if content === webView && webView.isHidden { showFailure() }
    }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        if content === webView && webView.isHidden { showFailure() }
    }
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        guard content === webView, !closing, !quitting else { return }
        if ready, app?.isRunning == true, Date().timeIntervalSince(lastRecovery ?? .distantPast) > 60 {
            lastRecovery = Date()
            discardPage()
            requestPage()
        } else {
            showFailure("窗口渲染中断。请重试，已启动的代理将继续运行。")
        }
    }

    func webView(_ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters,
                 initiatedByFrame frame: WKFrameInfo) async -> [URL]? {
        guard trustedEditor(webView, frame) else { return nil }
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        guard await panel.beginSheetModal(for: window) == .OK, trustedEditor(webView, frame) else { return nil }
        return panel.urls
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) {
        download.delegate = self
    }

    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse,
                  suggestedFilename: String) async -> URL? {
        guard !quitting, !closing, ready, download.webView === content, isAppPage(content?.url),
              let raw = download.originalRequest?.url?.absoluteString, DesktopSupport.allowsBlob(raw)
        else { return nil }
        let panel = NSSavePanel()
        panel.title = "保存 infin 文件"
        panel.nameFieldStringValue = DesktopSupport.exportName(suggestedFilename)
        panel.canCreateDirectories = true
        guard await panel.beginSheetModal(for: window) == .OK, let target = panel.url,
              !quitting, !closing else { return nil }
        // WebKit requires a nonexistent destination. Commit atomically after
        // the user confirmed the path, keeping the previous file until then.
        do {
            let folder = try fm.url(for: .itemReplacementDirectory, in: .userDomainMask,
                                    appropriateFor: target, create: true)
            exports[ObjectIdentifier(download)] = (folder, target, fm.fileExists(atPath: target.path))
            return folder.appendingPathComponent("infin-export.json")
        } catch {
            _ = await NSAlert(error: error).beginSheetModal(for: window)
            return nil
        }
    }
    func downloadDidFinish(_ download: WKDownload) {
        guard let record = exports.removeValue(forKey: ObjectIdentifier(download)) else { return }
        defer { try? fm.removeItem(at: record.folder) }
        let file = record.folder.appendingPathComponent("infin-export.json")
        do {
            try fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
            if record.replace {
                _ = try fm.replaceItemAt(record.target, withItemAt: file, options: .usingNewMetadataOnly)
            } else {
                try fm.moveItem(at: file, to: record.target)
            }
        } catch { NSAlert(error: error).runModal() }
    }
    func download(_ download: WKDownload, didFailWithError error: Error, resumeData: Data?) {
        guard let record = exports.removeValue(forKey: ObjectIdentifier(download)) else { return }
        try? fm.removeItem(at: record.folder)
        if !quitting { NSAlert(error: error).runModal() }
    }

    private func messageBox(_ message: String, cancel: Bool) -> NSAlert {
        let alert = NSAlert()
        alert.messageText = "infin"
        alert.informativeText = message
        alert.addButton(withTitle: "确定")
        if cancel { alert.addButton(withTitle: "取消") }
        return alert
    }
    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo) async {
        guard trustedEditor(webView, frame) else { return }
        _ = await messageBox(message, cancel: false).beginSheetModal(for: window)
    }
    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo) async -> Bool {
        guard trustedEditor(webView, frame) else { return false }
        let accepted = await messageBox(message, cancel: true).beginSheetModal(for: window) == .alertFirstButtonReturn
        return accepted && trustedEditor(webView, frame)
    }
    func webView(_ webView: WKWebView, runJavaScriptTextInputPanelWithPrompt prompt: String,
                 defaultText: String?, initiatedByFrame frame: WKFrameInfo) async -> String? {
        guard trustedEditor(webView, frame) else { return nil }
        let alert = messageBox(prompt, cancel: true)
        let input = NSTextField(frame: NSRect(x: 0, y: 0, width: 320, height: 24))
        input.stringValue = defaultText ?? ""
        alert.accessoryView = input
        alert.window.initialFirstResponder = input
        guard await alert.beginSheetModal(for: window) == .alertFirstButtonReturn, trustedEditor(webView, frame) else { return nil }
        return input.stringValue
    }
}
