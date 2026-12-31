import Foundation
import JavaScriptCore

enum DecoderService {
    struct Preview {
        let nodes: [Endpoint]
        let notes: [String]
        let skipped: Int
        let format: String
        let policy: FileLayout?
        let copiedID: UUID?
        let copiedAt: Date?

        func matches(_ current: Profile?) -> Bool {
            guard let copiedID else { return true }
            guard let current, current.id == copiedID, current.updated == copiedAt else { return false }
            return nodes.elementsEqual(current.nodes) { $0.tag == $1.tag && $0.payload == $1.payload }
        }

        func makeProfile(label: String, source: String?, scheduled: Bool, current: Profile?, useProbeSettings: Bool = false) throws -> Profile {
            guard matches(current) else { throw Problem("所用节点已变化，请重新预览配置。") }
            guard let first = nodes.first else { throw Problem("未找到节点。") }
            // A rules-only document cannot refresh the copied nodes. Keep
            // both original source URLs out of this new local profile.
            var profile = Profile(label: label, nodes: nodes, source: copiedID == nil ? source : nil, selected: first.tag)
            if let policy {
                profile.layout = policy
                profile.fileSchedule = scheduled
                profile.fileProbeSettings = useProbeSettings && policy.probeSummary != nil
                profile.chosenMode = .rules
                _ = try profile.runtimeConfig()
                _ = try profile.smartSettings()
            }
            return profile
        }
    }

    // Subscription wrappers are input to the preview only. Downloaded
    // content goes straight to parse(), which cannot initiate another fetch.
    static func subscriptionURL(_ text: String, resources: URL? = nil) throws -> String {
        let input = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let context = try parser(resources)
        guard let unwrap = context.evaluateScript("InfinCodec.subscriptionURL"),
              let result = unwrap.call(withArguments: [input]), result.isString, context.exception == nil,
              let address = result.toString(), let url = URL(string: address),
              url.scheme?.lowercased() == "https", let host = url.host, !host.isEmpty,
              url.user == nil, url.password == nil, url.fragment == nil else {
            throw Problem("sub:// 链接无效。请提供只封装一个 HTTPS 订阅地址的链接。")
        }
        return address
    }

    static func parse(_ text: String, resources: URL? = nil, full: Bool = false, current: Profile? = nil,
                      validateWire: ((String) -> Bool)? = nil) throws -> Preview {
        if let current {
            guard full, (1...64).contains(current.nodes.count) else {
                throw Problem("复用当前节点时，需要 1 至 64 个节点，并开启策略组与分流规则。")
            }
        }
        guard text.utf8.count <= 2 * 1024 * 1024 else { throw Problem("导入上限为 2 MiB。") }
        let context = try parser(resources)
        return try decode(text, context: context, full: full, current: current, validateWire: validateWire)
    }

    static func localModule(_ text: String, profile: Profile, replacing old: LocalRuleModule? = nil,
                            resources: URL? = nil) throws -> LocalRuleModule {
        guard let layout = profile.layout, !text.isEmpty, text.utf8.count <= 65536 else {
            throw Problem("请在文件策略下输入 64 KiB 以内的本地模块。")
        }
        let context = try parser(resources)
        let names = profile.nodes.map(\.tag), groups = layout.groups.map(\.title)
        guard Set(names + groups).count == names.count + groups.count,
              let parse = context.evaluateScript("InfinApplePolicy.localModule"),
              let result = parse.call(withArguments: [text, names, groups])?.toDictionary(),
              context.exception == nil else { throw Problem("无法解析模块，请检查节点与组名是否重复。") }
        if let message = result["error"] as? String { throw Problem(message) }
        let compiled = try JSONDecoder().decode(LocalRuleModule.Compiled.self,
                                                 from: JSONSerialization.data(withJSONObject: result))
        return LocalRuleModule(id: old?.id ?? UUID(), source: text, compiled: compiled, enabled: old?.enabled ?? true)
    }

    private static func parser(_ resources: URL?) throws -> JSContext {
        guard let context = JSContext() else { throw Problem("离线解析组件无法启动。") }
        let url: @convention(block) (String) -> String = { input in
            guard let c = URLComponents(string: input), let host = c.host, !host.isEmpty,
                  ["proxy", "http", "https"].contains(c.scheme?.lowercased() ?? "") else { return "null" }
            let fields: [String: Any] = [
                "hostname": host.contains(":") && !host.hasPrefix("[") ? "[" + host + "]" : host, "port": c.port.map(String.init) ?? "",
                "username": c.percentEncodedUser ?? "", "password": c.percentEncodedPassword ?? "",
                "pathname": c.percentEncodedPath, "search": c.percentEncodedQuery.map { "?" + $0 } ?? "",
                "items": (c.queryItems ?? []).map { [$0.name, $0.value ?? ""] }
            ]
            guard let json = try? JSONSerialization.data(withJSONObject: fields) else { return "null" }
            return String(decoding: json, as: UTF8.self)
        }
        context.setObject(url, forKeyedSubscript: "nativeURL" as NSString)
        for name in ["environment", "js-yaml.min", "codec", "proxy-profile", "policy", "groups", "surge-rules", "smart-probe", "native-policy"] {
            guard let resource = resources?.appendingPathComponent(name + ".js") ??
                    Bundle.main.url(forResource: name, withExtension: "js") else {
                throw Problem("离线解析组件缺失。")
            }
            context.evaluateScript(try String(contentsOf: resource, encoding: .utf8))
            guard context.exception == nil else { throw Problem("离线解析组件未能加载。") }
        }
        #if arch(x86_64)
        let coreArch = "amd64"
        #else
        let coreArch = "arm64"
        #endif
        context.evaluateScript("InfinCodec.setCoreArch")?.call(withArguments: [coreArch])
        guard context.exception == nil else { throw Problem("离线解析组件未能初始化。") }
        return context
    }

    private static func decode(_ text: String, context: JSContext, full: Bool, current: Profile?,
                               validateWire: ((String) -> Bool)?) throws -> Preview {
        let entry = full ? "InfinApplePolicy.parse" : "InfinCodec.parse"
        var arguments: [Any] = [text]
        if let current { arguments.append(current.nodes.map(\.tag)) }
        guard let parse = context.evaluateScript(entry),
              let result = parse.call(withArguments: arguments)?.toDictionary(), context.exception == nil else {
            throw Problem("无法解析。请确认来源和配置格式。")
        }
        if full, let error = result["error"] as? String { throw Problem(error) }
        var policy: FileLayout?
        if full {
            guard let object = result["policy"] as? [String: Any] else { throw Problem("未发现分流配置。") }
            policy = try JSONDecoder().decode(FileLayout.self, from: JSONSerialization.data(withJSONObject: object))
        }
        var nodes: [Endpoint] = []
        var notes = result["warnings"] as? [String] ?? []
        var skipped = result["skipped"] as? Int ?? 0
        if full && skipped > 0 { throw Problem("配置包含未识别的节点。请修正后重新预览，策略组和规则保持不变。") }
        if let current {
            for node in current.nodes where try node.unpack()["detour"] != nil {
                throw Problem("前置代理依赖原配置的节点顺序和策略组。请在同一文件提供节点及策略。")
            }
            nodes = current.nodes
        } else {
            guard let raw = result["outbounds"] as? [[String: Any]], !raw.isEmpty else {
                if let issue = notes.first(where: { $0.hasPrefix("第 ") }) { throw Problem(issue) }
                throw Problem("未发现可用的节点。支持 sing-box JSON、Clash YAML、分享链接及 Base64。")
            }
            guard full || !raw.contains(where: { $0["detour"] != nil }) else {
                throw Problem("配置含前置代理。请开启「同时导入策略组与分流规则」后重新预览。")
            }
            for (i, item) in raw.enumerated() {
                do {
                    let node = try Endpoint(item)
                    if node.kind == "wireguard" {
                        guard let validateWire, validateWire(String(decoding: node.payload, as: UTF8.self)) else {
                            throw Problem("WireGuard 仅支持应用内隧道。请检查密钥、对端和允许的 IP 范围，专用 DNS 也须在范围内。")
                        }
                    }
                    nodes.append(node)
                } catch let error as Problem {
                    let tag = item["tag"] as? String ?? ""
                    let title = tag.isEmpty || tag.contains("://") ? "第 \(i + 1) 项" : "「\(tag)」"
                    let reason = "未导入\(title)。\(error.message)"
                    if full { throw Problem(reason + "请先修正整份配置，以保留原策略组和规则。") }
                    skipped += 1
                    notes.append(reason)
                }
            }
            guard !nodes.isEmpty else { throw Problem(notes.last ?? "未发现可用的节点。") }
        }
        let format = result["format"] as? String ?? "订阅"
        if nodes.contains(where: { $0.kind == "wireguard" }) {
            notes.append("WireGuard 只在应用内运行。对端的允许 IP 不会改写系统路由，专用 DNS 只用于该端点。")
        }
        if !full && format == "Surge 节点",
           text.range(of: #"(?im)^[ \t]*\[[ \t]*(?:proxy[ \t]+group|rule)[ \t]*\]"#, options: .regularExpression) != nil {
            notes.insert("本次只保存节点。若还需要文件中的策略和规则，请开启「同时导入策略组与分流规则」后重新预览。", at: 0)
        }
        return Preview(nodes: nodes, notes: notes,
                       skipped: skipped, format: format, policy: policy,
                       copiedID: current?.id, copiedAt: current?.updated)
    }
}

private final class NoRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest,
                    completionHandler: @escaping (URLRequest?) -> Void) { completionHandler(nil) }
}

enum Subscription {
    static func fetch(_ text: String) async throws -> String {
        guard let url = URL(string: text), url.scheme?.lowercased() == "https",
              let host = url.host, !host.isEmpty, url.user == nil, url.password == nil,
              url.fragment == nil else { throw Problem("订阅地址必须使用 HTTPS，不允许内嵌账号密码。") }
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 20
        config.timeoutIntervalForResource = 45
        config.httpShouldSetCookies = false
        config.urlCache = nil
        let session = URLSession(configuration: config, delegate: NoRedirects(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        let (bytes, response) = try await session.bytes(from: url)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else {
            throw Problem("获取失败。请使用没有跳转的最终订阅地址。")
        }
        var data = Data()
        for try await byte in bytes {
            guard data.count < 2 * 1024 * 1024 else { throw Problem("订阅超过 2 MiB。") }
            data.append(byte)
        }
        guard let text = String(data: data, encoding: .utf8) else { throw Problem("订阅不是 UTF-8 文本。") }
        return text
    }
}

