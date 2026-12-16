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
        case .smart: return "根据真实连接的首个响应、失败和近期表现选择出口。TCP 与 UDP 分开记录，同一目标优先沿用稳定节点。断开后清空。"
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
    var mode: ExitMode { chosenMode ?? (automatic ? .urltest : .manual) }
    var bypassLAN = true
    var directDomains = ""
    var proxyDNS = true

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

