import Foundation

@main
enum PolicyTests {
    static func main() throws {
        let assets = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
            .appendingPathComponent("App/Resources")
        let yaml = """
        proxies:
          - {name: example, type: trojan, server: example.invalid, port: 443, password: test}
        rules: [MATCH,example]
        """
        let a = try DecoderService.parse(yaml, resources: assets)
        precondition(a.nodes.count == 1 && a.skipped == 0 && !a.notes.isEmpty)
        let raw = "trojan://example@example.invalid:443#node-a\nsocks5://proxy.invalid:1080#node-b"
        let b = try DecoderService.parse(Data(raw.utf8).base64EncodedString(), resources: assets)
        precondition(b.nodes.count == 2 && b.nodes[0].tag == "node-a")
        var profile = Profile(label: "Test", nodes: b.nodes, source: "https://private.invalid/token",
                              selected: b.nodes[0].tag)
        let exported = try profile.exportNodes()
        let imported = try DecoderService.parse(String(decoding: exported, as: UTF8.self), resources: assets)
        precondition(imported.nodes.map(\.tag) == b.nodes.map(\.tag))
        let legacy = try JSONEncoder().encode(profile)
        profile = try JSONDecoder().decode(Profile.self, from: legacy)
        precondition(profile.smartPriority == nil && profile.smartProbe == nil && profile.smartEvaluateBeforeUse == nil)
        profile.chosenMode = .smart
        for invalid in ["A:0", "B:-1", "A", "(:1", "A:1;", ":1", "A:NaN"] {
            profile.smartPriority = invalid
            precondition((try? profile.smartSettings()) == nil)
        }
        profile.smartPriority = "^node-b:0.7;node:1.2"
        profile.smartProbe = true
        profile.smartEvaluateBeforeUse = true
        profile = try JSONDecoder().decode(Profile.self, from: JSONEncoder().encode(profile))
        let smart = try JSONSerialization.jsonObject(with: profile.smartSettings()) as! [String: Any]
        precondition(smart["priority"] as? String == profile.smartPriority && smart["probe"] as? Bool == true)
        precondition(smart["evaluateBeforeUse"] as? Bool == true)
        precondition(smart["names"] as? [String] == ["node-a", "node-b"])
        for mode in ExitMode.allCases {
            for proxyDNS in [false, true] {
                profile.chosenMode = mode
                profile.proxyDNS = proxyDNS
                profile.directDomains = "example.org, internal.invalid"
                let data = try profile.runtimeConfig()
                let settings = try profile.smartSettings()
                precondition(settings.isEmpty == (mode != .smart))
                precondition(!String(decoding: data, as: UTF8.self).contains("node-b"))
                precondition(!String(decoding: data, as: UTF8.self).contains("private.invalid"))
                let obj = try JSONSerialization.jsonObject(with: data) as! [String: Any]
                let outbound = obj["outbounds"] as! [[String: Any]]
                precondition(outbound.count == (mode == .manual ? 2 : 4))
                if mode != .manual && mode != .urltest {
                    precondition(outbound[2]["type"] as? String == "selector" && outbound[2]["tag"] as? String == "PROXY")
                }
                let tunnel = (obj["inbounds"] as! [[String: Any]])[0]
                precondition(tunnel["type"] as? String == "tun" && tunnel["mtu"] as? Int == 1400)
                precondition(tunnel["stack"] as? String == "gvisor")
                let suffix = "\(mode.rawValue)-\(proxyDNS)"
                try data.write(to: URL(fileURLWithPath: ".build/runtime-\(suffix).json"))
            }
        }
        profile.directDomains = "/etc/hosts"
        precondition((try? profile.runtimeConfig()) == nil)
        print("本地解析、节点导出、运行配置与规则校验通过")
    }
}

