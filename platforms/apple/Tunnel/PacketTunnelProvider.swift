import Foundation
import Network
import NetworkExtension
import Tunnel

final class PacketTunnelProvider: NEPacketTunnelProvider {
    private let worker = DispatchQueue(label: "infin.packet")
    private var watcher: NWPathMonitor?
    private var stopping = false
    // Confined to worker. Never let an old settings callback start a new
    // tunnel. Drop captured startup configuration once the box has started.
    private var startup: (id: UUID, launch: () -> Int32, finish: (Error?) -> Void)?
    private func finishStartup(_ error: Error?) {
        let completion = startup?.finish
        startup = nil
        completion?(error)
    }
    private var folder: URL {
        FileManager.default.temporaryDirectory.appendingPathComponent("infin-engine", isDirectory: true)
    }
    private func issue(_ code: Int) -> Error {
        NSError(domain: "infin.tunnel", code: code, userInfo: [
            NSLocalizedDescriptionKey: "infin 隧道未能启动，请从应用内检查配置并重试（\(code)）。"
        ])
    }

    // en0 can mean Ethernet on Apple TV and Wi-Fi on another device.
    // Forward the actual active medium. Only address bytes for numeric
    // gateways cross the bridge, never a hostname, SSID or access point ID.
    private func reportPath(_ path: Network.NWPath) {
        guard path.status == .satisfied else {
            TunnelNetwork("", -1, "other", "", path.isExpensive, path.isConstrained)
            return
        }
        let used = path.availableInterfaces.filter { port in
            guard port.type != .loopback, !port.name.isEmpty,
                  port.index > 0, port.index <= Int(Int32.max) else { return false }
            return path.usesInterfaceType(port.type)
        }
        let physical = used.filter { !$0.name.hasPrefix("utun") }
        typealias Gateway = (index: Int?, name: String?, value: String)
        let routes: [Gateway] = path.gateways.prefix(16).compactMap { endpoint -> Gateway? in
            guard case let .hostPort(host, _) = endpoint else { return nil }
            switch host {
            case .ipv4(let address):
                return (address.interface?.index, address.interface?.name,
                        address.rawValue.map { String(format: "%02x", $0) }.joined())
            case .ipv6(let address):
                return (address.interface?.index, address.interface?.name,
                        address.rawValue.map { String(format: "%02x", $0) }.joined())
            default: return nil
            }
        }
        // usesInterfaceType() cannot distinguish two Wi-Fi or Ethernet
        // adapters. A unique matching gateway scope resolves that ambiguity.
        let scoped = physical.filter { item in
            routes.contains { $0.index == item.index && $0.name == item.name }
        }
        let verified = scoped.count == 1 || physical.count == 1
        guard let active = scoped.count == 1 ? scoped.first : physical.first else {
            TunnelNetwork("", -1, "other", "", path.isExpensive, path.isConstrained)
            return
        }
        let kind: String
        switch active.type {
        case .wifi: kind = "wifi"
        case .wiredEthernet: kind = "ethernet"
        case .cellular: kind = "cellular"
        default: kind = "other"
        }
        // A gateway with no scope is usable only on a single, unambiguous
        // path. Never mix it with scoped addresses reported for another link.
        let allowUnscoped = used.count == 1 && routes.allSatisfy { $0.index == nil }
        let gateways = Set(routes.compactMap { route -> String? in
            guard verified, allowUnscoped ||
                    (route.index == active.index && route.name == active.name) else { return nil }
            return route.value
        })
        // Keep connectivity even when a physical network cannot be proven.
        // In that case network policies use their explicit fallback.
        TunnelNetwork(active.name, Int32(active.index), verified ? kind : "unconfirmed",
                      gateways.sorted().joined(separator: ","), path.isExpensive, path.isConstrained)
    }

    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        let smartData = options?["smart"] as? Data ?? Data()
        guard let data = options?["runtime"] as? Data, data.count <= 192 * 1024,
              smartData.count <= 64 * 1024, let smart = String(data: smartData, encoding: .utf8),
              let session = options?["measureSession"] as? String, session.utf8.count == 32,
              let mode = options?["mode"] as? String,
              let config = String(data: data, encoding: .utf8) else {
            completionHandler(issue(10))
            return
        }
        let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "127.0.0.1")
        let v4 = NEIPv4Settings(addresses: ["172.19.0.1"], subnetMasks: ["255.255.255.252"])
        v4.includedRoutes = [.default()]
        settings.ipv4Settings = v4
        let v6 = NEIPv6Settings(addresses: ["fdfe:dcba:9876::1"], networkPrefixLengths: [126])
        v6.includedRoutes = [.default()]
        settings.ipv6Settings = v6
        let dns = NEDNSSettings(servers: ["172.19.0.2"])
        dns.matchDomains = [""]
        settings.dnsSettings = dns
        settings.mtu = 1400
        worker.async {
            guard self.startup == nil, self.watcher == nil else { completionHandler(self.issue(14)); return }
            self.stopping = false
            let id = UUID(), path = self.folder.path
            self.startup = (id, { TunnelStart(path, config, mode, smart, session) }, completionHandler)
            self.applySettings(settings, id: id)
        }
    }

    private func applySettings(_ settings: NEPacketTunnelNetworkSettings, id: UUID) {
        setTunnelNetworkSettings(settings) { error in
            self.worker.async {
                guard self.startup?.id == id else { return }
                guard !self.stopping, error == nil else { self.finishStartup(self.issue(11)); return }
                let files = FileManager.default
                try? files.removeItem(at: self.folder)
                do { try files.createDirectory(at: self.folder, withIntermediateDirectories: true) }
                catch { self.finishStartup(self.issue(12)); return }

                let monitor = NWPathMonitor()
                self.watcher = monitor
                monitor.pathUpdateHandler = { [weak self, weak monitor] path in
                    guard let self, let monitor, self.watcher === monitor, !self.stopping else { return }
                    self.reportPath(path)
                    guard let startup = self.startup, startup.id == id else { return }
                    let code = startup.launch()
                    if code != 0 {
                        monitor.cancel()
                        self.watcher = nil
                        try? files.removeItem(at: self.folder)
                        self.finishStartup(self.issue(Int(code)))
                    } else {
                        self.finishStartup(nil)
                    }
                }
                monitor.start(queue: self.worker)
                self.worker.asyncAfter(deadline: .now() + 12) {
                    guard self.startup?.id == id else { return }
                    monitor.cancel()
                    if self.watcher === monitor { self.watcher = nil }
                    self.finishStartup(self.issue(13))
                }
            }
        }
    }

    // This channel is private to the containing app. A latency test may
    // block for several seconds, so keep it off the tunnel lifecycle queue.
    private let controls = DispatchQueue(label: "infin.smart.controls")
    private let probes = DispatchQueue(label: "infin.packet.measure")
    private var measuring: UUID? // worker only
    override func handleAppMessage(_ messageData: Data, completionHandler: ((Data?) -> Void)? = nil) {
        guard messageData.count <= 1024, let message = String(data: messageData, encoding: .utf8) else {
            completionHandler?(nil)
            return
        }
        if message.hasPrefix("m1:") {
            guard messageData.count <= 112 else { completionHandler?(nil); return }
            worker.async {
                guard !self.stopping, self.watcher != nil, self.startup == nil else { completionHandler?(nil); return }
                // Never put cancellation behind the transfer it must stop.
                if message.hasSuffix(":cancel") {
                    let reply: String? = TunnelMeasureActive(message)
                    completionHandler?(reply?.data(using: .utf8))
                    return
                }
                guard self.measuring == nil else {
                    completionHandler?(Data(#"{"status":"busy"}"#.utf8))
                    return
                }
                let operation = UUID()
                self.measuring = operation
                self.probes.async {
                    let reply: String? = TunnelMeasureActive(message)
                    self.worker.async {
                        guard self.measuring == operation else { completionHandler?(nil); return }
                        self.measuring = nil
                        completionHandler?(reply?.data(using: .utf8))
                    }
                }
            }
            return
        }
        controls.async {
            let reply: String? = TunnelSmart(message)
            completionHandler?(reply?.data(using: .utf8))
        }
    }

    override func stopTunnel(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
        worker.async {
            self.stopping = true
            self.finishStartup(self.issue(11))
            self.watcher?.cancel()
            self.watcher = nil
            self.measuring = nil
            TunnelStop()
            try? FileManager.default.removeItem(at: self.folder)
            completionHandler()
        }
    }
}

