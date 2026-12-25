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

    var protocolName: String {
        guard let node = try? unpack() else { return kind.uppercased() }
        switch node["infin_connect"] as? String {
        case "h2": return "H2 CONNECT"
        case "masque": return "MASQUE · HTTP/3"
        case "trust-h2": return "Trust Tunnel · HTTP/2"
        case "trust-h3": return "Trust Tunnel · HTTP/3"
        default:
            if (node["tls"] as? [String: Any])?["enabled"] as? Bool == true {
                if kind == "socks" { return "SOCKS5 · TLS" }
                if kind == "http" { return "HTTPS" }
            }
            return kind.uppercased()
        }
    }

    init(_ object: [String: Any]) throws {
        guard let name = object["tag"] as? String, let kind = object["type"] as? String,
              !name.isEmpty else { throw Problem("节点格式无效。") }
        guard object["plugin"] == nil else {
            throw Problem("Apple 隧道不加载外部插件。")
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

// A data-only, normalized layout produced by our bundled parser. The only
// opaque strings are JSON arrays of rule clauses and bounded group settings.
// The extension validates every destination again before opening a tunnel.
struct FileLayout: Codable {
    struct NoticeSpec: Codable {
        let rule: Int
        let text: String
        let seconds: Int
        var value: [String: Any] { ["rule": rule, "text": text, "seconds": seconds] }
    }
    var finalNotice: NoticeSpec? = nil
    var dnsFailed: Bool? = nil
    var probeSummary: String? = nil
    struct NetworkCondition: Codable {
        let test: String
        let target: String
    }
    struct Group: Codable, Identifiable {
        let title: String
        let tag: String
        let kind: String
        let nativeTest: Bool
        let members: [String]
        var selection: String
        let interval: Int
        let tolerance: Int
        var subnet: [NetworkCondition]? = nil
        var id: String { tag }
        var description: String {
            switch kind {
            case "smart": return "Smart"
            case "chain": return "固定链 · 出口筛选"
            case "selector": return "手动选择"
            case "subnet": return "按网络选择"
            case "fallback": return "故障转移"
            case "load-balance": return "负载均衡"
            default: return "自动优选"
            }
        }
        func outbound() throws -> [String: Any] {
            guard !members.isEmpty, members.count <= 89, members.contains(selection),
                  (30...86400).contains(interval), (0...10000).contains(tolerance)
            else { throw Problem("策略组参数或选中的成员无效。") }
            if kind == "subnet" {
                guard !nativeTest, let subnet, (1...128).contains(subnet.count),
                      Set(subnet.map(\.test)).count == subnet.count,
                      subnet.allSatisfy({ (1...264).contains($0.test.utf8.count) }),
                      Set(members).count == members.count,
                      Set(members) == Set([selection] + subnet.map(\.target)) else {
                    throw Problem("网络策略条件、成员或默认出口无效。")
                }
                return ["type": "selector", "tag": tag, "outbounds": members, "default": selection,
                        "infin_subnet": subnet.map { ["test": $0.test, "target": $0.target] }]
            }
            guard subnet == nil else { throw Problem("请检查网络策略组类型。") }
            if nativeTest {
                var item: [String: Any] = ["type": "urltest", "tag": tag, "outbounds": members,
                    "url": "https://www.gstatic.com/generate_204", "interval": "\(interval)s", "tolerance": tolerance]
                if interval > 1800 { item["idle_timeout"] = "\(interval * 2)s" }
                return item
            }
            return ["type": "selector", "tag": tag, "outbounds": members, "default": selection]
        }
    }
    var groups: [Group]
    let plans: String
    let rules: String
    let final: String
    let count: Int

    func displayName(_ tag: String, nodes: [Endpoint]) -> String {
        if tag == "direct" { return "直连" }
        if tag == "reject" { return "拒绝" }
        if tag.hasPrefix("edge-"), let index = Int(tag.dropFirst(5)), nodes.indices.contains(index) {
            return nodes[index].tag
        }
        return groups.first(where: { $0.tag == tag })?.title ?? tag
    }

    func clauses() throws -> [[String: Any]] {
        guard groups.count <= 24, (0...512).contains(count),
              let result = try JSONSerialization.jsonObject(with: Data(rules.utf8)) as? [[String: Any]],
              result.count <= 513 else { throw Problem("规则太多或内容无效。") }
        return result
    }

    func settings(nodes: [Endpoint], scheduled: Bool, dnsDetour: String? = nil, useProbeSettings: Bool = false) throws -> Data {
        guard groups.count <= 24, nodes.count <= 64,
              var specs = try JSONSerialization.jsonObject(with: Data(plans.utf8)) as? [[String: Any]],
              specs.count <= groups.count else { throw Problem("策略组设置无效。") }
        if !useProbeSettings || probeSummary == nil {
            for i in specs.indices { specs[i].removeValue(forKey: "smartProbe") }
        }
        if !scheduled {
            for i in specs.indices where specs[i]["type"] as? String == "smart" {
                specs[i]["scheduled"] = false
                specs[i]["interval"] = 0
            }
        }
        var payload: [String: Any] = [
            "names": nodes.map(\.tag), "kinds": groups.map(\.kind), "plans": specs
        ]
        if let dnsDetour { payload["dnsDetour"] = dnsDetour }
        let data = try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
        guard data.count <= 64 * 1024 else { throw Problem("多组策略超出 64 KiB，请精简配置。") }
        return data
    }

    // Carry forward explicit menu choices by human-readable names, never
    // by position. Reordering a provider feed can change every edge-N.
    mutating func keepSelections(from old: Profile, nodes: [Endpoint]) throws {
        guard let saved = old.layout else { return }
        for i in groups.indices where groups[i].kind == "selector" {
            let title = groups[i].title
            guard let before = saved.groups.first(where: { $0.title == title && $0.kind == "selector" }) else { continue }
            let label = saved.displayName(before.selection, nodes: old.nodes)
            let options = groups[i].members
            guard let current = options.first(where: { candidate in
                candidate.split(separator: "-").first == before.selection.split(separator: "-").first &&
                displayName(candidate, nodes: nodes) == label
            }) else { throw Problem("手选组中原来的成员消失了，请重新预览配置。") }
            groups[i].selection = current
        }
    }
}

// An overlay contains only user-entered text and normalized rule clauses.
// Do not retain subscription credentials or splice compiled rows into the
// original layout. Disabling the last module restores the original layout.
struct LocalRuleModule: Identifiable, Codable {
    struct Compiled: Codable {
        let name: String
        let count: Int
        let rules: String
        let bindings: [String: String]
    }
    let id: UUID
    let source: String
    let compiled: Compiled
    var enabled: Bool

    // edge-N and group-N are positions, not identity. Resolve by original
    // name and kind again after each refresh, even if N is still in range.
    func clauses(nodes: [Endpoint], layout: FileLayout) throws -> [[String: Any]] {
        guard (1...256).contains(compiled.count), compiled.rules.utf8.count <= 128 * 1024,
              var rows = try JSONSerialization.jsonObject(with: Data(compiled.rules.utf8)) as? [[String: Any]],
              !rows.isEmpty, rows.count <= 513 else { throw Problem("本地模块内容无效。") }
        var choices = ["direct": "direct"]
        for (key, name) in compiled.bindings {
            var matches: [String] = []
            if key.hasPrefix("group-") {
                matches = layout.groups.filter { $0.title == name }.map(\.tag)
            } else if key.hasPrefix("edge-") {
                matches = nodes.indices.filter { nodes[$0].tag == name }.map { "edge-\($0)" }
            }
            guard matches.count == 1 else {
                throw Problem("模块「\(compiled.name)」使用的出口「\(name)」已消失或重名，请先停用或修改此模块。")
            }
            choices[key] = matches[0]
        }
        for i in rows.indices {
            switch rows[i]["action"] as? String {
            case "route":
                guard let key = rows[i]["outbound"] as? String, let tag = choices[key] else {
                    throw Problem("本地模块的规则出口无效。")
                }
                rows[i]["outbound"] = tag
            case "reject", "resolve": break
            default: throw Problem("本地模块含不支持的操作。")
            }
        }
        return rows
    }
}

extension FileLayout {
    // When any rule uses extended matching, ordinary domain conditions must
    // continue matching the requested name. This mirrors InfinPolicy.byName.
    private static func extended(_ row: [String: Any]) -> Bool {
        row["infin_domain"] as? String == "either" || row["infin_http_alternate"] as? Bool == true ||
            (row["rules"] as? [[String: Any]])?.contains(where: extended) == true
    }
    private static func requestNames(_ row: [String: Any]) -> [String: Any] {
        var result = row
        if let children = row["rules"] as? [[String: Any]] {
            result["rules"] = children.map(requestNames)
        } else if row["infin_domain"] == nil,
                  ["domain", "domain_suffix", "domain_keyword", "domain_regex"].contains(where: { row[$0] != nil }) {
            result["infin_domain"] = "request"
        }
        return result
    }

    func clauses(adding modules: [LocalRuleModule], nodes: [Endpoint]) throws -> [[String: Any]] {
        let original = try clauses()
        let enabled = modules.filter(\.enabled)
        guard !enabled.isEmpty else { return original }
        let fallback = dnsFailed == true || original.contains { $0["infin_dns_failed"] as? Bool == true }
        var rows: [[String: Any]] = []
        var resolved = false, offset = 0
        func append(_ entries: [[String: Any]], count: Int) throws {
            guard count <= 512 - offset else { throw Problem("模块与原配置合计最多 512 条规则。") }
            for var row in entries {
                if row["action"] as? String == "resolve" {
                    if resolved { continue }
                    resolved = true
                    if fallback { row["infin_dns_failed"] = true }
                }
                if var notice = row["infin_notice"] as? [String: Any], let n = notice["rule"] as? Int {
                    guard n > 0, n <= count else { throw Problem("模块提醒的规则编号无效。") }
                    notice["rule"] = offset + n
                    row["infin_notice"] = notice
                }
                rows.append(row)
            }
            offset += count
        }
        for module in enabled {
            try append(module.clauses(nodes: nodes, layout: self), count: module.compiled.count)
        }
        try append(original, count: count)
        guard rows.count <= 513 else { throw Problem("含提前匹配步骤的规则过多。") }
        if rows.contains(where: Self.extended) {
            return rows.map { $0["infin_pre"] as? Bool == true ? $0 : Self.requestNames($0) }
        }
        return rows
    }
}

enum ExitMode: String, Codable, CaseIterable {
    case manual, urltest, smart, fallback, balance = "load-balance", rules

    var title: String {
        switch self {
        case .rules: return "配置分流"
        case .manual: return "手动"
        case .urltest: return "自动测速"
        case .smart: return "Smart 智能选择"
        case .fallback: return "按序故障切换"
        case .balance: return "轮询分配"
        }
    }
    var explanation: String {
        switch self {
        case .rules: return "按配置顺序匹配规则。局域网和本机直连例外优先。各 Smart 组独立学习。"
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
    var smartExitInclude: String?
    var smartExitExclude: String?
    var smartProbe: Bool?
    var smartEvaluateBeforeUse: Bool?
    var layout: FileLayout?
    var localModules: [LocalRuleModule]?
    var modules: [LocalRuleModule] { localModules ?? [] }
    var ruleCount: Int { modules.filter(\.enabled).reduce(layout?.count ?? 0) { $0 + $1.compiled.count } }
    func replacingModules(_ next: [LocalRuleModule]) throws -> Profile {
        guard layout != nil, next.count <= 12, Set(next.map(\.id)).count == next.count,
              next.allSatisfy({ $0.source.utf8.count <= 65536 }),
              next.reduce(0, { $0 + $1.source.utf8.count }) <= 256 * 1024 else {
            throw Problem("文件策略最多保存 12 个模块，原文合计不能超过 256 KiB。")
        }
        var copy = self
        copy.localModules = next.isEmpty ? nil : next
        var check = copy
        check.chosenMode = .rules
        _ = try check.runtimeConfig()
        _ = try check.smartSettings()
        return copy
    }
    var fileSchedule: Bool?
    var fileProbeSettings: Bool?
    var mode: ExitMode { chosenMode ?? (automatic ? .urltest : .manual) }
    var bypassLAN = true
    var directDomains = ""
    var proxyDNS = true
    // Persist the display name with its kind, not a feed-dependent array index.
    var fileDNSChoice: String?

    private func fileDNSDetour() throws -> String? {
        guard mode == .rules, proxyDNS, let layout, let choice = fileDNSChoice, !choice.isEmpty else { return nil }
        let matches = layout.groups.filter { "group:" + $0.title == choice }.map(\.tag) +
            nodes.indices.filter { "node:" + nodes[$0].tag == choice }.map { "edge-\($0)" }
        guard matches.count == 1 else { throw Problem("配置中的 DNS 出口已消失或重名，请到 DNS 中重新选择。") }
        return matches[0]
    }

    // Keep user-visible node names separate from the sing-box edge-N tags.
    // This extra metadata only crosses the in-memory app/extension boundary.
    func smartSettings() throws -> Data {
        if mode == .rules {
            guard let layout else { throw Problem("未找到文件策略。") }
            return try layout.settings(nodes: nodes, scheduled: fileSchedule ?? true, dnsDetour: fileDNSDetour(),
                                       useProbeSettings: fileProbeSettings == true)
        }
        guard mode == .smart else { return Data() }
        let priority = (smartPriority ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let probe = smartProbe ?? false
        let evaluate = smartEvaluateBeforeUse ?? false
        func countries(_ text: String?) throws -> [String] {
            let raw = (text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            if raw.isEmpty { return [] }
            let valid = Set("AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW".split(separator: " ").map(String.init))
            var result: [String] = []
            for field in raw.replacingOccurrences(of: "，", with: ",").components(separatedBy: ",") {
                let code = field.trimmingCharacters(in: .whitespacesAndNewlines).uppercased()
                guard valid.contains(code) else { throw Problem("请使用两位地区码，用逗号分隔，例如 JP,SG。") }
                if !result.contains(code) { result.append(code) }
            }
            return result
        }
        let include = try countries(smartExitInclude)
        let exclude = try countries(smartExitExclude)
        guard !include.isEmpty || !exclude.isEmpty || !priority.isEmpty || probe || evaluate else { return Data() }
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
        var settings: [String: Any] = ["priority": priority, "probe": probe, "evaluateBeforeUse": evaluate, "names": nodes.map(\.tag)]
        if !include.isEmpty { settings["includeExitCountries"] = include }
        if !exclude.isEmpty { settings["excludeExitCountries"] = exclude }
        let data = try JSONSerialization.data(withJSONObject: settings, options: [.sortedKeys])
        guard data.count <= 64 * 1024 else { throw Problem("Smart 节点名称过长，请减少节点。") }
        return data
    }

    func exportNodes() throws -> Data {
        var config = ["outbounds": try nodes.filter { $0.kind != "wireguard" }.map { try $0.unpack() }]
        let endpoints = try nodes.filter { $0.kind == "wireguard" }.map { try $0.unpack() }
        if !endpoints.isEmpty { config["endpoints"] = endpoints }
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
            if mode != .rules && item["detour"] != nil {
                throw Problem("此节点需要前置代理。请使用文件策略模式，以保留完整链路。")
            }
            item["tag"] = "edge-\(index)"
            return item
        }
        var finalTag = mode == .manual ? "edge-0" : (mode == .urltest ? "best" : "PROXY")
        if mode == .rules {
            guard let layout else { throw Problem("请重新导入含策略的配置。") }
            outs.append(contentsOf: try layout.groups.map { try $0.outbound() })
            finalTag = layout.final
        } else if mode == .urltest {
            outs.append(["type": "urltest", "tag": finalTag, "outbounds": included.indices.map { "edge-\($0)" },
                         "url": "https://www.gstatic.com/generate_204", "interval": "5m", "tolerance": 80])
        } else if mode != .manual {
            outs.append(["type": "selector", "tag": finalTag, "outbounds": included.indices.map { "edge-\($0)" }])
        }
        if finalTag == "reject" || (mode == .rules && layout?.groups.contains(where: {
            $0.kind == "subnet" && $0.members.contains("reject")
        }) == true) {
            outs.append(["type": "block", "tag": "reject"])
        }
        outs.append(["type": "direct", "tag": "direct"])
        var rules: [[String: Any]] = [["action": "sniff"], ["port": 53, "action": "hijack-dns"]]
        if !domains.isEmpty { rules.append(["domain_suffix": domains, "action": "route", "outbound": "direct"]) }
        if bypassLAN { rules.append(["ip_is_private": true, "action": "route", "outbound": "direct"]) }
        if mode == .rules, let layout { rules.append(contentsOf: try layout.clauses(adding: modules, nodes: nodes)) }
        var servers: [[String: Any]] = [
            ["type": "https", "tag": "bootstrap", "server": "1.1.1.1", "tls": ["server_name": "cloudflare-dns.com"]]
        ]
        let dnsTag = try fileDNSDetour() ?? finalTag
        if proxyDNS && dnsTag != "direct" {
            servers.append(["type": "https", "tag": "via-node", "server": "1.1.1.1",
                            "tls": ["server_name": "cloudflare-dns.com"], "detour": dnsTag])
        }
        var route: [String: Any] = ["rules": rules, "final": finalTag, "default_domain_resolver": "bootstrap"]
        if mode == .rules, let notice = layout?.finalNotice { route["infin_final_notice"] = notice.value }
        let config: [String: Any] = [
            "log": ["disabled": true],
            "inbounds": [["type": "tun", "tag": "device", "address": ["172.19.0.1/30", "fdfe:dcba:9876::1/126"],
                          "mtu": 1400, "auto_route": true, "stack": "gvisor"]],
            "dns": ["servers": servers, "final": servers.count == 2 ? "via-node" : "bootstrap"],
            "route": route,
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

