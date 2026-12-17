import Foundation

// Cross-check the actual parser output, not a second model of its schema.
// This executable needs Foundation only and also runs on non-Apple hosts.
@main
enum FileLayoutTests {
    static func checkChain(_ fixture: [String: Any], directory: URL) throws {
        let nodes = try (fixture["outbounds"] as! [[String: Any]]).map { try Endpoint($0) }
        var profile = Profile(label: "Chain", nodes: nodes, source: nil, selected: "Other")
        let data = try JSONSerialization.data(withJSONObject: fixture["policy"]!)
        profile.layout = try JSONDecoder().decode(FileLayout.self, from: data)
        precondition((try? profile.runtimeConfig()) == nil)
        let disconnected = TestPlan(kind: .delay, mib: 4, streams: 1, compare: false, labels: ["edge-3"])
        precondition((try? disconnected.request("edge-3", nodes: nodes)) == nil)
        profile.chosenMode = .rules
        let defaultSettings = try profile.smartSettings()
        precondition(!String(decoding: defaultSettings, as: UTF8.self).contains("smartProbe"))
        profile.fileProbeSettings = true
        let settings = try profile.smartSettings()
        precondition(String(decoding: settings, as: UTF8.self).contains("cp.cloudflare.com"))
        let runtime = try profile.runtimeConfig()
        let config = try JSONSerialization.jsonObject(with: runtime) as! [String: Any]
        let outbounds = config["outbounds"] as! [[String: Any]]
        precondition(outbounds[3]["detour"] as? String == "group-0")
        precondition(!String(decoding: runtime, as: UTF8.self).contains("Relay"))
        try settings.write(to: directory.appendingPathComponent("settings-chain.json"))
        try runtime.write(to: directory.appendingPathComponent("runtime-chain.json"))
        print("Proxy chains and opt-in Smart probe settings passed")
    }

    static func checkTunnelMeasurements(_ nodes: [Endpoint]) throws {
        let revision = UUID()
        var profile = Profile(label: "Test", nodes: nodes, source: "https://test.invalid/secret", selected: nodes[1].tag)
        let manual = try TunnelTestBinding(profile: profile, revision: revision)
        precondition(manual.labels == ["edge-1"] && manual.key.count == 32)
        let one = TestPlan(kind: .delay, mib: 4, streams: 1, compare: false, labels: ["edge-1"])
        let manualText = String(decoding: try manual.request(one, run: 1, position: 0), as: UTF8.self)
        precondition(manualText == "m1:\(manual.key):1:0:0:delay:0:0")
        let batch = TestPlan(kind: .download, mib: 4, streams: 8, compare: false, labels: ["edge-1", "edge-0"])
        precondition((try? manual.request(batch, run: 2, position: 0)) == nil)
        profile.chosenMode = .smart
        let group = try TunnelTestBinding(profile: profile, revision: revision)
        precondition(group.target != manual.target && group.key != manual.key)
        for (position, index) in [1, 0].enumerated() {
            let wire = try group.request(batch, run: 3, position: position)
            precondition(String(decoding: wire, as: UTF8.self) == "m1:\(group.key):3:\(position):\(index):download:4:8")
        }
        let direct = TestPlan(kind: .delay, mib: 4, streams: 1, compare: true, labels: ["edge-0", "direct"])
        precondition((try? group.request(direct, run: 3, position: 0)) == nil)
        precondition((try? group.request(batch, run: 3, position: 2)) == nil)
        precondition((try? group.request(batch, run: 0, position: 0)) == nil)
        precondition(String(decoding: group.cancel(3), as: UTF8.self) == "m1:\(group.key):3:cancel")
    }

    static func main() throws {
        let directory = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true)
        let bytes = try Data(contentsOf: directory.appendingPathComponent("apple-file.json"))
        let fixture = try JSONSerialization.jsonObject(with: bytes) as! [String: Any]
        try checkChain(fixture["chained"] as! [String: Any], directory: directory)
        let nodes = try (fixture["outbounds"] as! [[String: Any]]).map { try Endpoint($0) }
        try checkTunnelMeasurements(nodes)
        try checkLocalModules(fixture, nodes: nodes, directory: directory)
        try checkNetwork(fixture["networkPolicy"]!, nodes: nodes, directory: directory)
        for (mode, name) in ["h2": "H2 CONNECT", "trust-h3": "Trust Tunnel · HTTP/3", "trust-h2": "Trust Tunnel · HTTP/2", "masque": "MASQUE · HTTP/3"] {
            let endpoint = try Endpoint(["tag": "sample", "type": "http", "infin_connect": mode, "server": "example.invalid", "server_port": 443, "tls": ["enabled": true]])
            let roundtrip = try JSONDecoder().decode(Endpoint.self, from: JSONEncoder().encode(endpoint))
            precondition(roundtrip.protocolName == name && roundtrip.kind == "http")
        }
        let check = TestPlan(kind: .download, mib: 16, streams: 2, compare: true, labels: ["edge-1", "direct"])
        precondition(check.warning == nil && check.payload == 32)
        let probe = try JSONSerialization.jsonObject(with: Data(check.request("edge-1", nodes: nodes).utf8)) as! [String: Any]
        let baseline = try JSONSerialization.jsonObject(with: Data(check.request("direct", nodes: nodes).utf8)) as! [String: Any]
        precondition((probe["node"] as? [String: Any])?["tag"] as? String == nodes[1].tag && probe["compareDirect"] == nil)
        precondition(probe["streams"] as? Int == 2 && probe["mib"] as? Int == 16 && probe["action"] as? String == "download")
        precondition(baseline["node"] == nil && baseline["compareDirect"] as? Bool == true)
        precondition((try? check.request("edge-0", nodes: nodes)) == nil)
        precondition(TestPlan(kind: .udp, mib: 1, streams: 1, compare: true, labels: ["direct"]).warning != nil)
        precondition(TestPlan(kind: .delay, mib: 1, streams: 1, compare: false, labels: ["direct"]).warning != nil)
        precondition(TestPlan(kind: .upload, mib: 64, streams: 1, compare: false, labels: (0..<5).map(TestPlan.key)).warning != nil)
        precondition(TestPlan(kind: .upload, mib: 64, streams: 8, compare: false, labels: (0..<4).map(TestPlan.key)).warning == nil)
        precondition(TestPlan(kind: .delay, mib: 1, streams: 1, compare: false, labels: (0..<1025).map(TestPlan.key)).warning != nil)
        let sample = #"{"status":"ok","delay":119,"warmDelay":49,"stages":{"connectMs":43,"tlsMs":56,"waitMs":20,"reuse":"ok"}}"#
        let reading = try JSONDecoder().decode(TestReading.self, from: Data(sample.utf8))
        precondition(reading.value == "首响 119 ms · 复用 49 ms" && reading.stages?.connectMs == 43)
        let data = try JSONSerialization.data(withJSONObject: fixture["policy"]!)
        var layout = try JSONDecoder().decode(FileLayout.self, from: data)
        precondition(layout.groups.map(\.title) == ["AI-Fixed", "Smart", "Video", "Main", "Fast"])
        precondition(layout.displayName(layout.final, nodes: nodes) == "Main")
        precondition(layout.groups[3].selection == "group-1")
        precondition(layout.groups[0].selection == "edge-0")
        var old = Profile(label: "Fixture", nodes: nodes, source: "https://test.invalid/token", selected: "hy2")
        precondition(old.mode == .manual)
        old.chosenMode = .rules
        precondition((try? old.runtimeConfig()) == nil)
        layout.groups[0].selection = "edge-1"
        old.layout = layout
        var blocked = old
        blocked.layout = FileLayout(groups: layout.groups, plans: layout.plans, rules: layout.rules, final: "reject", count: layout.count)
        for pick in ["", "group:Smart", "node:" + nodes[1].tag] {
            blocked.fileDNSChoice = pick
            let config = try JSONSerialization.jsonObject(with: blocked.runtimeConfig()) as! [String: Any]
            let settings = try JSONSerialization.jsonObject(with: blocked.smartSettings()) as! [String: Any]
            let outs = config["outbounds"] as! [[String: Any]]
            let dns = (config["dns"] as! [String: Any])["servers"] as! [[String: Any]]
            let detour = pick == "" ? "reject" : (pick.hasPrefix("node:") ? "edge-1" : "group-1")
            precondition(outs[outs.count - 2]["type"] as? String == "block")
            precondition(dns.last?["detour"] as? String == detour)
            precondition((settings["dnsDetour"] as? String ?? "reject") == detour)
        }
        blocked.layout?.finalNotice = FileLayout.NoticeSpec(rule: 0, text: "Fallback", seconds: 600)
        let noticeConfig = try JSONSerialization.jsonObject(with: blocked.runtimeConfig()) as! [String: Any]
        let noticeRoute = noticeConfig["route"] as! [String: Any]
        precondition((noticeRoute["infin_final_notice"] as? [String: Any])?["text"] as? String == "Fallback")
        blocked.nodes.reverse()
        let updated = try JSONSerialization.jsonObject(with: blocked.smartSettings()) as! [String: Any]
        precondition(updated["dnsDetour"] as? String == "edge-0")
        blocked.fileDNSChoice = "node:removed"
        precondition((try? blocked.runtimeConfig()) == nil && (try? blocked.smartSettings()) == nil)
        blocked.proxyDNS = false
        let bootstrap = try JSONSerialization.jsonObject(with: blocked.runtimeConfig()) as! [String: Any]
        precondition((bootstrap["dns"] as! [String: Any])["final"] as? String == "bootstrap")
        var refreshed = try JSONDecoder().decode(FileLayout.self, from: data)
        try refreshed.keepSelections(from: old, nodes: Array(nodes.reversed()))
        precondition(refreshed.groups[0].selection == "edge-0")
        precondition(refreshed.groups[3].selection == "group-1")
        do {
            try refreshed.keepSelections(from: old, nodes: [nodes[0]])
            preconditionFailure("A removed manual choice must require review")
        } catch is Problem {}
        old.fileSchedule = false
        var current = try JSONDecoder().decode(Profile.self, from: JSONEncoder().encode(old))
        for scheduled in [false, true] {
            current.fileSchedule = scheduled
            let runtime = try current.runtimeConfig()
            let settings = try current.smartSettings()
            let configuration = try JSONSerialization.jsonObject(with: runtime) as! [String: Any]
            let out = configuration["outbounds"] as! [[String: Any]]
            let route = configuration["route"] as! [String: Any]
            precondition(route["final"] as? String == "group-3" && out.count == 8)
            precondition(out[2]["default"] as? String == "edge-1")
            precondition(!String(decoding: runtime, as: UTF8.self).contains("test.invalid"))
            precondition(!String(decoding: runtime, as: UTF8.self).contains("AI-Fixed"))
            let meta = try JSONSerialization.jsonObject(with: settings) as! [String: Any]
            let plans = meta["plans"] as! [[String: Any]]
            precondition(plans.count == 3 && plans[2]["onDemand"] as? Bool == true)
            for plan in plans.prefix(2) {
                precondition(plan["scheduled"] as? Bool == scheduled)
                precondition(plan["interval"] as? Int == (scheduled ? 300 : 0))
            }
            try runtime.write(to: directory.appendingPathComponent("runtime-rules-\(scheduled).json"))
            try settings.write(to: directory.appendingPathComponent("settings-rules-\(scheduled).json"))
        }
        print("File policy · parse, Codable round trip, selection persistence and schedule tests passed")
    }

    static func checkLocalModules(_ fixture: [String: Any], nodes: [Endpoint], directory: URL) throws {
        func data(_ key: String) throws -> Data { try JSONSerialization.data(withJSONObject: fixture[key]!) }
        let baseline = try JSONDecoder().decode(FileLayout.self, from: data("policy"))
        let first = LocalRuleModule(id: UUID(), source: fixture["layerText"] as! String,
            compiled: try JSONDecoder().decode(LocalRuleModule.Compiled.self, from: data("layer")), enabled: true)
        let second = LocalRuleModule(id: UUID(), source: "DOMAIN,work.test,DIRECT",
            compiled: try JSONDecoder().decode(LocalRuleModule.Compiled.self, from: data("layer2")), enabled: true)
        var base = Profile(label: "Base", nodes: nodes, selected: nodes[0].tag)
        base.layout = baseline
        base.chosenMode = .rules
        let original = try base.runtimeConfig()
        let combined = try base.replacingModules([second, first])
        let restored = try JSONDecoder().decode(Profile.self, from: JSONEncoder().encode(combined))
        precondition(base.modules.isEmpty && restored.modules.count == 2 && restored.ruleCount == base.ruleCount + 5)
        let clauses = try baseline.clauses(adding: restored.modules, nodes: nodes)
        precondition(clauses.first?["outbound"] as? String == "direct")
        let notice = clauses.compactMap { $0["infin_notice"] as? [String: Any] }.first
        precondition(notice?["rule"] as? Int == 2)
        let changed = try baseline.clauses(adding: [first, second], nodes: nodes)
        precondition(changed.first?["infin_pre"] as? Bool == true)
        let byName = try first.clauses(nodes: nodes.reversed(), layout: baseline)
        precondition(byName.contains { $0["outbound"] as? String == "edge-0" })
        precondition((try? first.clauses(nodes: [nodes[0]], layout: baseline)) == nil)
        var missing = baseline
        missing.groups.removeAll { $0.title == "Smart" }
        precondition((try? first.clauses(nodes: nodes, layout: missing)) == nil)
        var inactive = first
        inactive.enabled = false
        let off = try combined.replacingModules([inactive]).runtimeConfig()
        let removed = try combined.replacingModules([]).runtimeConfig()
        precondition(off == original && removed == original)
        precondition((try? combined.replacingModules([first, first])) == nil)
        let extended = try JSONDecoder().decode(FileLayout.self, from: data("extendedPolicy"))
        let extra = try extended.clauses(adding: [second, first], nodes: nodes)
        let resolve = extra.filter { $0["action"] as? String == "resolve" }
        precondition(resolve.count == 1 && resolve[0]["infin_dns_failed"] as? Bool == true)
        precondition(extra.first?["infin_domain"] as? String == "request")
        let runtime = try restored.runtimeConfig()
        let settings = try restored.smartSettings()
        let body = String(decoding: runtime, as: UTF8.self)
        precondition(!body.contains("#!name") && !body.contains(" [Rule]") && !body.contains("上班"))
        try runtime.write(to: directory.appendingPathComponent("modules-runtime.json"))
        try settings.write(to: directory.appendingPathComponent("modules-settings.json"))
        print("Local modules, order, notices, rebinding, disable/delete and DNS fallback passed")
    }

    static func checkNetwork(_ raw: Any, nodes: [Endpoint], directory: URL) throws {
        let data = try JSONSerialization.data(withJSONObject: raw)
        let layout = try JSONDecoder().decode(FileLayout.self, from: data)
        var copy = Profile(label: "Local", nodes: nodes, source: nil, selected: nodes[0].tag)
        copy.chosenMode = .rules
        copy.layout = layout
        let saved = try JSONEncoder().encode(Library(profiles: [copy], active: copy.id))
        let restored = try JSONDecoder().decode(Library.self, from: saved).current!
        let home = restored.layout!.groups[5]
        precondition(home.kind == "subnet" && home.selection == "group-1")
        precondition(home.subnet!.map(\.target) == ["group-2", "direct", "reject"])
        let runtime = try restored.runtimeConfig()
        let settings = try restored.smartSettings()
        let config = try JSONSerialization.jsonObject(with: runtime) as! [String: Any]
        let outs = config["outbounds"] as! [[String: Any]]
        let group = outs.first { $0["tag"] as? String == "group-5" }!
        let rules = group["infin_subnet"] as! [[String: String]]
        precondition(rules.map { $0["test"]! } == ["type:ethernet", "ssid:Test*", "type:other"])
        precondition(rules.map { $0["target"]! } == ["group-2", "direct", "reject"])
        precondition(group["default"] as? String == "group-1")
        precondition(outs.contains { $0["tag"] as? String == "reject" && $0["type"] as? String == "block" })
        precondition((config["route"] as! [String: Any])["final"] as? String == "group-5")
        let conditions = (config["route"] as! [String: Any])["rules"] as! [[String: Any]]
        precondition(conditions.contains { $0["infin_network"] as? String == "interface:en*" })
        precondition(conditions.contains { $0["infin_network"] as? String == "gateway:192.0.2.1" })
        precondition(conditions.contains { $0["default_interface_address"] as? [String] == ["192.0.2.0/24"] })
        precondition(conditions.contains { $0["default_interface_address"] as? [String] == ["2001:db8::/64"] })
        precondition(conditions.contains { $0["network_type"] as? [String] == ["cellular"] })
        var invalid = home
        invalid.subnet = nil
        precondition((try? invalid.outbound()) == nil)
        invalid.subnet = [.init(test: "type:ethernet", target: "unknown")]
        precondition((try? invalid.outbound()) == nil)
        try runtime.write(to: directory.appendingPathComponent("network-runtime.json"))
        try settings.write(to: directory.appendingPathComponent("network-settings.json"))
        print("Network selector, Smart, direct and reject mappings passed")
    }
}
