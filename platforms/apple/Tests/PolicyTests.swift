import Foundation

@main
enum PolicyTests {
    static func main() throws {
        let assets = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
            .appendingPathComponent("App/Resources")
        let feed = "https://subscription.example.org/feed?a=1&b=2%2B%2F"
        let wrapped = "sub://" + Data(feed.utf8).base64EncodedString() + "?remarks=Demo"
        let address = try DecoderService.subscriptionURL(wrapped, resources: assets)
        precondition(address == feed)
        let nested = "sub://" + Data(wrapped.utf8).base64EncodedString()
        precondition((try? DecoderService.subscriptionURL(nested, resources: assets)) == nil)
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
        let inspected = try DecoderService.parse("\n# one\n\n" + raw + "\nsecret-protocol://credential@invalid", resources: assets)
        precondition(inspected.nodes.count == 2 && inspected.skipped == 1)
        precondition(inspected.notes.contains { $0.hasPrefix("第 6 行 · ") })
        precondition(inspected.notes.allSatisfy { !$0.contains("credential") && !$0.contains("secret-protocol") })
        var profile = Profile(label: "Test", nodes: b.nodes, source: "https://private.invalid/token",
                              selected: b.nodes[0].tag)
        let copiedRules = """
        [Proxy Group]
        AI-Fixed = select, node-b, node-a
        Smart = smart, node-a, node-b
        Home = subnet, default=Smart, TYPE:WIRED=AI-Fixed, SSID:Test*=DIRECT
        [Rule]
        DOMAIN,foo.invalid,AI-Fixed
        FINAL,Home
        """
        let attached = try DecoderService.parse(copiedRules, resources: assets, full: true, current: profile)
        let copy = try attached.makeProfile(label: "Local", source: "https://test.invalid/groups",
                                            scheduled: false, current: profile)
        precondition(copy.id != profile.id && copy.source == nil && copy.mode == .rules && copy.interval == 0)
        precondition(copy.layout?.final == "group-2" && copy.fileSchedule == false)
        let overlay = try DecoderService.localModule("#!name=Work\n[Rule]\nDOMAIN,work.test,Smart", profile: copy, resources: assets)
        let changedRules = try copy.replacingModules([overlay])
        precondition(changedRules.ruleCount == copy.ruleCount + 1 && overlay.compiled.bindings["group-1"] == "Smart")
        var disabled = overlay
        disabled.enabled = false
        let updated = try DecoderService.localModule("DOMAIN,home.test,node-b", profile: copy, replacing: disabled, resources: assets)
        precondition(updated.id == disabled.id && !updated.enabled && updated.compiled.bindings["edge-1"] == "node-b")
        precondition((try? DecoderService.localModule("FINAL,DIRECT", profile: copy, resources: assets)) == nil)
        precondition((try? DecoderService.localModule("DOMAIN,work.test,DIRECT", profile: profile, resources: assets)) == nil)
        precondition(copy.nodes.map(\.payload) == profile.nodes.map(\.payload))
        precondition(profile.source == "https://private.invalid/token" && profile.layout == nil)
        precondition((try? DecoderService.parse(copiedRules, resources: assets, full: true)) == nil)
        precondition((try? DecoderService.parse(copiedRules, resources: assets, current: profile)) == nil)
        let conflicting = "[Proxy]\nnode-a = socks5,127.0.0.1,8822\n" + copiedRules
        precondition((try? DecoderService.parse(conflicting, resources: assets, full: true, current: profile)) == nil)
        var changed = profile
        changed.nodes.reverse()
        precondition((try? attached.makeProfile(label: "Stale", source: nil, scheduled: false, current: changed)) == nil)
        changed = profile
        changed.updated.addTimeInterval(1)
        precondition(!attached.matches(changed) && !attached.matches(copy) && !attached.matches(nil))
        let subscription = try b.makeProfile(label: "Nodes", source: profile.source, scheduled: false, current: nil)
        precondition(subscription.source == profile.source && subscription.layout == nil)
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
        profile.smartExitInclude = "ZZ"
        precondition((try? profile.smartSettings()) == nil)
        profile.smartExitInclude = "jp,SG,JP"
        profile.smartExitExclude = "US"
        profile.smartPriority = "^node-b:0.7;node:1.2"
        profile.smartProbe = true
        profile.smartEvaluateBeforeUse = true
        profile = try JSONDecoder().decode(Profile.self, from: JSONEncoder().encode(profile))
        let smart = try JSONSerialization.jsonObject(with: profile.smartSettings()) as! [String: Any]
        precondition(smart["includeExitCountries"] as? [String] == ["JP", "SG"])
        precondition(smart["excludeExitCountries"] as? [String] == ["US"])
        precondition(smart["priority"] as? String == profile.smartPriority && smart["probe"] as? Bool == true)
        precondition(smart["evaluateBeforeUse"] as? Bool == true)
        precondition(smart["names"] as? [String] == ["node-a", "node-b"])
        for mode in ExitMode.allCases where mode != .rules {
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
        let policyText = """
        [Proxy]
        one = socks5, 127.0.0.1, 8811
        two = socks5, 127.0.0.1, 8822
        [Proxy Group]
        AI-Fixed = select, one, two
        Smart = smart, one, two
        Video = smart, two, one
        [Rule]
        DOMAIN-SUFFIX,example.org,Smart
        FINAL,Video
        """
        let strategy = try DecoderService.parse(policyText, resources: assets, full: true)
        precondition(strategy.policy?.groups.count == 3 && strategy.policy?.final == "group-2")
        precondition(strategy.policy?.groups[2].members == ["edge-1", "edge-0"])
        let plain = try DecoderService.parse(policyText, resources: assets)
        precondition(plain.policy == nil && plain.nodes.count == 2)
        precondition(plain.notes.contains(where: { $0.contains("只保存节点") }))
        let invalidFile = policyText.replacingOccurrences(of: "FINAL,Video", with: "FINAL,Missing")
        precondition((try? DecoderService.parse(invalidFile, resources: assets, full: true)) == nil)
        let privateKey = Data(repeating: 3, count: 32).base64EncodedString()
        let peerKey = Data(repeating: 8, count: 32).base64EncodedString()
        let wire = """
        [Interface]
        PrivateKey = \(privateKey)
        Address = 10.90.1.2/32
        DNS = 10.90.1.1
        [Peer]
        PublicKey = \(peerKey)
        Endpoint = 127.0.0.1:51820
        AllowedIPs = 10.90.1.1/32
        """
        let wg = try DecoderService.parse(wire, resources: assets, validateWire: { $0.contains("infin_dns") })
        precondition(wg.nodes.count == 1 && wg.nodes[0].kind == "wireguard")
        let mixed: [String: Any] = [
            "outbounds": [
                try b.nodes[0].unpack(),
                ["type": "shadowsocks", "tag": "Plugin A", "server": "127.0.0.1", "server_port": 9012,
                 "method": "aes-128-gcm", "password": "test", "plugin": "obfs-local", "plugin_opts": "obfs=tls"]
            ],
            "endpoints": [try wg.nodes[0].unpack()]
        ]
        let mixedText = String(decoding: try JSONSerialization.data(withJSONObject: mixed), as: UTF8.self)
        let subset = try DecoderService.parse(mixedText, resources: assets, validateWire: { _ in true })
        precondition(subset.skipped == 1 && subset.nodes.count == 2 && subset.nodes[1].kind == "wireguard")
        precondition(subset.notes.contains(where: { $0.contains("Plugin A") && $0.contains("插件") }))
        let smaller = try DecoderService.parse(mixedText, resources: assets, validateWire: { _ in false })
        precondition(smaller.skipped == 2 && smaller.nodes.count == 1)
        precondition(smaller.notes.allSatisfy { !$0.contains(privateKey) && !$0.contains(peerKey) })
        let combined = """
        [Proxy]
        Tunnel = wireguard, section-name=Local
        Second = socks5, 127.0.0.1, 8821
        [WireGuard Local]
        private-key = \(privateKey)
        self-ip = 10.90.1.2
        dns-server = 10.90.1.1
        peer = (public-key=\(peerKey), allowed-ips=10.90.1.1/32, endpoint=127.0.0.1:51820)
        [Proxy Group]
        Adaptive = smart, Tunnel, Second
        [Rule]
        FINAL,Adaptive
        """
        let fullWG = try DecoderService.parse(combined, resources: assets, full: true, validateWire: { _ in true })
        precondition(fullWG.policy?.groups.first?.members == ["edge-0", "edge-1"])
        precondition((try? DecoderService.parse(combined, resources: assets, full: true, validateWire: { _ in false })) == nil)
        let savedWG = try fullWG.makeProfile(label: "WG", source: nil, scheduled: false, current: nil)
        let exportedWG = try JSONSerialization.jsonObject(with: savedWG.exportNodes()) as! [String: Any]
        precondition((exportedWG["outbounds"] as! [[String: Any]]).count == 1)
        precondition((exportedWG["endpoints"] as! [[String: Any]]).first?["type"] as? String == "wireguard")
        print("WireGuard、混合订阅、整份策略拒绝降级和导出通过")
        profile.directDomains = "/etc/hosts"
        precondition((try? profile.runtimeConfig()) == nil)
        print("本地解析、节点导出、运行配置与规则校验通过")
    }
}

