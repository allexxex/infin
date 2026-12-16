import Foundation
import Network
import NetworkExtension
import Tunnel

final class PacketTunnelProvider: NEPacketTunnelProvider {
    private let worker = DispatchQueue(label: "infin.packet")
    private var watcher: NWPathMonitor?
    private var stopping = false
    private var folder: URL {
        FileManager.default.temporaryDirectory.appendingPathComponent("infin-engine", isDirectory: true)
    }
    private func issue(_ code: Int) -> Error {
        NSError(domain: "infin.tunnel", code: code, userInfo: [
            NSLocalizedDescriptionKey: "infin 隧道未能启动，请从应用内检查配置并重试（\(code)）。"
        ])
    }

    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        let smartData = options?["smart"] as? Data ?? Data()
        guard let data = options?["runtime"] as? Data, data.count <= 192 * 1024,
              smartData.count <= 64 * 1024, let smart = String(data: smartData, encoding: .utf8),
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
        worker.async { self.stopping = false }
        setTunnelNetworkSettings(settings) { error in
            self.worker.async {
                guard !self.stopping, error == nil else { completionHandler(self.issue(11)); return }
                let files = FileManager.default
                try? files.removeItem(at: self.folder)
                do { try files.createDirectory(at: self.folder, withIntermediateDirectories: true) }
                catch { completionHandler(self.issue(12)); return }

                let monitor = NWPathMonitor()
                self.watcher = monitor
                var didStart = false
                monitor.pathUpdateHandler = { [weak self, weak monitor] path in
                    guard let self, let monitor, self.watcher === monitor, !self.stopping else { return }
                    let interface = path.availableInterfaces.first {
                        $0.type != .loopback && !$0.name.hasPrefix("utun") && path.usesInterfaceType($0.type)
                    }
                    TunnelNetwork(interface?.name ?? "", Int32(interface?.index ?? -1),
                                  path.isExpensive, path.isConstrained)
                    guard !didStart else { return }
                    didStart = true
                    let code = TunnelStart(self.folder.path, config, mode, smart)
                    if code != 0 {
                        monitor.cancel()
                        self.watcher = nil
                        try? files.removeItem(at: self.folder)
                        completionHandler(self.issue(Int(code)))
                    } else {
                        completionHandler(nil)
                    }
                }
                monitor.start(queue: self.worker)
                self.worker.asyncAfter(deadline: .now() + 12) {
                    guard !didStart else { return }
                    didStart = true
                    monitor.cancel()
                    if self.watcher === monitor { self.watcher = nil }
                    completionHandler(self.issue(13))
                }
            }
        }
    }

    // This channel is private to the containing app. A latency test may
    // block for several seconds, so keep it off the tunnel lifecycle queue.
    private let controls = DispatchQueue(label: "infin.smart.controls")
    override func handleAppMessage(_ messageData: Data, completionHandler: ((Data?) -> Void)? = nil) {
        guard messageData.count <= 1024, let message = String(data: messageData, encoding: .utf8) else {
            completionHandler?(nil)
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
            self.watcher?.cancel()
            self.watcher = nil
            TunnelStop()
            try? FileManager.default.removeItem(at: self.folder)
            completionHandler()
        }
    }
}

