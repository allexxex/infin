import Foundation

struct Problem: LocalizedError {
    let message: String
    init(_ text: String) { message = text }
    var errorDescription: String? { message }
}

struct Endpoint: Identifiable, Codable {
    let tag: String
    let kind: String
    let payload: Data
    var id: String { tag }

    init(_ object: [String: Any]) throws {
        guard let name = object["tag"] as? String, let kind = object["type"] as? String,
              object["plugin"] == nil, !name.isEmpty else {
            throw Problem("无法在扩展中使用此节点或外部插件。")
        }
        tag = name
        self.kind = kind
        payload = try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    }

    func unpack() throws -> [String: Any] {
        guard let node = try JSONSerialization.jsonObject(with: payload) as? [String: Any] else {
            throw Problem("节点格式错误。")
        }
        return node
    }
}

enum ExitMode: String, Codable, CaseIterable {
    case manual, urltest, smart, fallback, balance = "load-balance"

    var title: String {
        switch self {
        case .manual: return "手动"
        case .urltest: return "自动测速"
        case .smart: return "Smart 智能选择"
        case .fallback: return "按序故障切换"
        case .balance: return "轮询分配"
        }
    }
    var explanation: String {
        switch self {
        case .manual: return "只使用下方选中的节点。"
        case .urltest: return "URLTest 每 5 分钟访问 gstatic 测试地址，切换容差 80 毫秒。"
        case .smart: return "根据首个响应、连接失败和传输表现选路。握手过慢时尝试备用节点。TCP 与 UDP 分开记录，断开后清空。可在「分流与更新」设置权重与定时测试。"
        case .fallback: return "新连接优先按订阅顺序尝试，短暂避开刚失败的节点。"
        case .balance: return "新连接依次轮换起始节点，优先选择未被临时降级的出口。"
        }
    }
}

struct Profile: Identifiable, Codable {
    var id = UUID()
    var label: String
    var nodes: [Endpoint]
    var source: String?
    var updated = Date()
    var selected: String
    var interval = 0
    var automatic = false // Migration from the first, two-mode profile format.
    var chosenMode: ExitMode?
    // Nil on profiles saved before the Smart settings were added.
    var smartPriority: String?
    var smartProbe: Bool?
    var smartEvaluateBeforeUse: Bool?
    var mode: ExitMode { chosenMode ?? (automatic ? .urltest : .manual) }
    var bypassLAN = true
    var directDomains = ""
    var proxyDNS = true

    // Keep user-visible node names separate from the sing-box edge-N tags.
    // This extra metadata only crosses the in-memory app/extension boundary.
    func smartSettings() throws -> Data {
        guard mode == .smart else { return Data() }
        let priority = (smartPriority ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let probe = smartProbe ?? false
        let evaluate = smartEvaluateBeforeUse ?? false
        guard !priority.isEmpty || probe || evaluate else { return Data() }
        if !priority.isEmpty {
            let rules = priority.split(separator: ";", omittingEmptySubsequences: false)
            guard priority.utf8.count <= 4096, rules.count <= 32 else {
                throw Problem("权重最多 32 条，共 4096 字节。")
            }
            for rule in rules {
                guard let colon = rule.lastIndex(of: ":") else { throw Problem("每条权重需要填写正则和系数，例如 Premium:0.9。") }
                let pattern = String(rule[..<colon]).trimmingCharacters(in: .whitespacesAndNewlines)
                let factor = String(rule[rule.index(after: colon)...]).trimmingCharacters(in: .whitespacesAndNewlines)
                guard !pattern.isEmpty,
                      (try? NSRegularExpression(pattern: pattern)) != nil,
                      factor.range(of: #"^(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)$"#, options: .regularExpression) != nil,
                      let value = Double(factor), value.isFinite, value > 0 else {
                    throw Problem("检查 Smart 权重。请使用有效的正则与正数系数，多条用英文分号分隔。")
                }
            }
        }
        let settings: [String: Any] = ["priority": priority, "probe": probe, "evaluateBeforeUse": evaluate, "names": nodes.map(\.tag)]
        let data = try JSONSerialization.data(withJSONObject: settings, options: [.sortedKeys])
        guard data.count <= 64 * 1024 else { throw Problem("Smart 节点名称过长，请减少节点。") }
        return data
    }

    func exportNodes() throws -> Data {
        let config = ["outbounds": try nodes.map { try $0.unpack() }]
        return try JSONSerialization.data(withJSONObject: config, options: [.prettyPrinted, .sortedKeys])
    }

    func runtimeConfig() throws -> Data {
        guard let chosen = nodes.first(where: { $0.tag == selected }) else { throw Problem("先选择节点。") }
        let domains = directDomains.split(whereSeparator: { $0.isWhitespace || $0 == "," || $0 == "，" })
            .map { String($0).lowercased() }
        for domain in domains {
            guard domain.count < 254, domain.range(of: #"^[a-z0-9-]+(\.[a-z0-9-]+)+$"#,
                                                    options: .regularExpression) != nil else {
                throw Problem("直连域名需要填写完整域名，多个域名用逗号分隔。")
            }
        }
        guard mode == .manual || nodes.count <= 64 else { throw Problem("多节点策略最多支持 64 个节点，请改为手动。") }
        let included = mode == .manual ? [chosen] : nodes
        var outs = try included.enumerated().map { index, value -> [String: Any] in
            var item = try value.unpack()
            item["tag"] = "edge-\(index)"
            return item
        }
        let final = mode == .manual ? "edge-0" : (mode == .urltest ? "best" : "PROXY")
        if mode == .urltest {
            outs.append(["type": "urltest", "tag": final, "outbounds": included.indices.map { "edge-\($0)" },
                         "url": "https://www.gstatic.com/generate_204", "interval": "5m", "tolerance": 80])
        } else if mode != .manual {
            outs.append(["type": "selector", "tag": final, "outbounds": included.indices.map { "edge-\($0)" }])
        }
        outs.append(["type": "direct", "tag": "direct"])
        var rules: [[String: Any]] = [["action": "sniff"], ["port": 53, "action": "hijack-dns"]]
        if !domains.isEmpty { rules.append(["domain_suffix": domains, "action": "route", "outbound": "direct"]) }
        if bypassLAN { rules.append(["ip_is_private": true, "action": "route", "outbound": "direct"]) }
        var servers: [[String: Any]] = [
            ["type": "https", "tag": "bootstrap", "server": "1.1.1.1", "tls": ["server_name": "cloudflare-dns.com"]]
        ]
        if proxyDNS {
            servers.append(["type": "https", "tag": "via-node", "server": "1.1.1.1",
                            "tls": ["server_name": "cloudflare-dns.com"], "detour": final])
        }
        let config: [String: Any] = [
            "log": ["disabled": true],
            "inbounds": [["type": "tun", "tag": "device", "address": ["172.19.0.1/30", "fdfe:dcba:9876::1/126"],
                          "mtu": 1400, "auto_route": true, "stack": "gvisor"]],
            "dns": ["servers": servers, "final": proxyDNS ? "via-node" : "bootstrap"],
            "route": ["rules": rules, "final": final, "default_domain_resolver": "bootstrap"],
            "outbounds": outs
        ]
        let bytes = try JSONSerialization.data(withJSONObject: config, options: [.sortedKeys])
        guard bytes.count <= 192 * 1024 else { throw Problem("运行配置过大，请改用手动节点。") }
        return bytes
    }
}

struct Library: Codable {
    var profiles: [Profile] = []
    var active: UUID?
    var current: Profile? { profiles.first { $0.id == active } }
}

