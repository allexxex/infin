// No platform imports. These decisions can be exercised separately from AppKit.
enum DesktopSupport {
    static let origin = "http://127.0.0.1:18652"
    static let page = origin + "/?desktop=1"
    static let prefix = page + "#token="
    static let signal = "local.infin.menu.show-existing-window"
    static let channel = "infinMacKernel"
    static let navigation = ["概览", "策略组", "订阅", "连接", "路由规则",
                             "网络设置", "DNS", "运行日志", "安全与备份", "内核管理", "高级工具"]
    static let destinations = [0, 3, 2, 4, 5, 7, 6, 8, 10, 11, 9]

    static func acceptsImport(_ link: String) -> Bool {
        (link.hasPrefix("infin://import?") || link.hasPrefix("infin://import/?")) &&
            link.utf8.count <= 8192 && link.utf8.allSatisfy {
                (33...126).contains($0) && $0 != 34 && $0 != 35 && $0 != 92
            }
    }

    enum Core {
        case bundled, managed, update, rollback, system

        static func preferred(autoUpdate: Bool, managed: Bool, bundled: Bool) -> Core {
            if autoUpdate { return .update }
            if managed { return .managed }
            return bundled ? .bundled : .system
        }

        var canRecoverWithBundle: Bool {
            switch self {
            case .update, .managed, .rollback: return true
            case .bundled, .system: return false
            }
        }

        func arguments(bundled: String, system: String?, doh: Bool) -> [String] {
            var args = ["--desktop", "--port", "18652"]
            if doh { args.append("--subscription-doh") }
            switch self {
            case .bundled: args += ["--core", bundled]
            case .managed: args.append("--managed-core")
            case .update: args.append("--auto-update")
            case .rollback: args.append("--rollback-core")
            case .system:
                if let system { args += ["--core", system] }
            }
            return args
        }
    }

    static func accepts(_ address: String) -> Bool {
        guard address.hasPrefix(prefix) else { return false }
        let tail = address.utf8.dropFirst(prefix.utf8.count)
        return tail.count == 64 && tail.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }

    // Only the authenticated top-level editor can ask for a confirmation.
    // The fragment is consumed at startup. Never accept an arbitrary URL
    // alongside the operation, or a command containing argument strings.
    static func canUseEditor(document: String?, frame: String?, mainFrame: Bool,
                             scheme: String, host: String, port: Int) -> Bool {
        guard mainFrame, document == page, let frame,
              scheme == "http", host == "127.0.0.1", port == 18652 else { return false }
        return frame == page || accepts(frame)
    }

    static func requestedCore(command: String, channel: String, privateWorld: Bool,
                              active: Bool, trustedEditor: Bool) -> Core? {
        guard active, trustedEditor, privateWorld, channel == Self.channel else { return nil }
        switch command {
        case "core-install": return .update
        case "core-bundled": return .bundled
        case "core-rollback": return .rollback
        default: return nil
        }
    }

    static func pageIndex(_ tag: Int) -> Int? { destinations.indices.contains(tag) ? destinations[tag] : nil }

    static func shouldFocusExisting(candidate: Int32, current: Int32,
                                    launched: Bool, terminated: Bool) -> Bool {
        candidate > 0 && candidate != current && !terminated && (launched || candidate < current)
    }

    // Reject a stale approval if the document or native service changed.
    static func confirmRestart(approved: Bool, sameView: Bool, prior: Int, current: Int,
                               closing: Bool, quitting: Bool) -> Bool {
        approved && sameView && prior == current && !closing && !quitting
    }

    static func allowsBlob(_ address: String) -> Bool {
        let base = "blob:" + origin + "/"
        guard address.hasPrefix(base) else { return false }
        let id = address.utf8.dropFirst(base.utf8.count)
        guard id.count == 36 else { return false }
        for (index, byte) in id.enumerated() {
            if [8, 13, 18, 23].contains(index) {
                if byte != 45 { return false }
            } else if !(48...57).contains(byte) && !(65...70).contains(byte) && !(97...102).contains(byte) {
                return false
            }
        }
        return true
    }

    static func exportName(_ suggested: String) -> String {
        let names = ["infin-config.json", "infin-runtime.json", "infin-backup.json", "infin-usage.json",
                     "infin-redacted.har", "infin-wg.conf", "infin-debug-ca.pem"]
        return names.contains(suggested) ? suggested : "infin.json"
    }
}
