import Foundation
import SwiftUI
import NetworkExtension

@MainActor
final class Workspace: ObservableObject {
    @Published private(set) var library = Library()
    @Published private(set) var status: NEVPNStatus = .invalid
    @Published private(set) var busy = false
    @Published private(set) var locked = false
    @Published var notice: String?
    private var manager: NETunnelProviderManager?
    private var lastAutomaticCheck = Date.distantPast
    private var providerID: String { (Bundle.main.bundleIdentifier ?? "") + ".Packet" }
    var profile: Profile? { library.current }
    var canEdit: Bool { !locked && !busy && (status == .disconnected || status == .invalid) }
    var canStop: Bool { [.connecting, .connected, .reasserting].contains(status) }
    var stateTitle: String {
        switch status {
        case .invalid: return "尚未启用 VPN"
        case .disconnected: return "未连接"
        case .connecting: return "正在连接"
        case .connected: return "已连接"
        case .reasserting: return "正在恢复"
        case .disconnecting: return "正在断开"
        @unknown default: return "状态未知"
        }
    }

    init() {
        do { library = try Vault.load() }
        catch { locked = true; notice = "本地数据未能解锁。已停用写入以保护原配置，请解锁后重新启动。" }
    }

    func restoreVPN() async {
        do {
            let managers = try await NETunnelProviderManager.loadAllFromPreferences()
            manager = managers.first { m in
                (m.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerID
            }
            observeStatus()
        } catch { notice = "未能读取系统 VPN 设置。请检查签名和网络扩展授权。" }
    }

    func observeStatus() {
        let old = status
        status = manager?.connection.status ?? .invalid
        if status == .disconnected && (old == .connecting || old == .reasserting) {
            notice = "系统未建立隧道。请检查节点配置、扩展签名和 VPN 授权。"
        }
    }

    func connect() async {
        guard canEdit, let profile else { return }
        busy = true
        defer { busy = false }
        do {
            let data = try profile.runtimeConfig()
            let smart = try profile.smartSettings()
            let target = manager ?? NETunnelProviderManager()
            let settings = NETunnelProviderProtocol()
            settings.providerBundleIdentifier = providerID
            settings.serverAddress = "infin"
            // Scope the two default routes to this VPN, including requests
            // made by apps selecting a particular physical interface.
            settings.enforceRoutes = true
            #if os(iOS)
            settings.excludeLocalNetworks = profile.bypassLAN
            #endif
            target.protocolConfiguration = settings
            target.localizedDescription = "infin"
            target.isEnabled = true
            try await target.saveToPreferences()
            try await target.loadFromPreferences()
            manager = target
            guard let session = target.connection as? NETunnelProviderSession else {
                throw Problem("系统未返回可用的 VPN 会话。")
            }
            // Do not persist the subscription address or node credentials in VPN preferences.
            try session.startTunnel(options: ["runtime": data as NSData, "mode": profile.mode.rawValue as NSString,
                                              "smart": smart as NSData])
            observeStatus()
        } catch { notice = (error as? Problem)?.message ?? "启动失败。请确认 VPN 授权、签名和网络扩展可用。" }
    }

    func stop() {
        manager?.connection.stopVPNTunnel()
        observeStatus()
    }

    func smartCommand(_ data: Data) async throws -> Data {
        guard status == .connected, profile?.mode == .smart,
              let session = manager?.connection as? NETunnelProviderSession else {
            throw Problem("请先连接 Smart 策略。")
        }
        return try await withCheckedThrowingContinuation { continuation in
            do {
                try session.sendProviderMessage(data) { answer in
                    if let answer {
                        continuation.resume(returning: answer)
                    } else {
                        continuation.resume(throwing: Problem("扩展没有返回状态。"))
                    }
                }
            } catch { continuation.resume(throwing: error) }
        }
    }

    private func commit(_ next: Library) throws {
        try Vault.save(next)
        library = next
    }

    func save(_ candidate: Profile) throws {
        guard !locked, status == .disconnected || status == .invalid else { throw Problem("请先断开 VPN。") }
        var next = library
        if let index = next.profiles.firstIndex(where: { $0.id == candidate.id }) {
            next.profiles[index] = candidate
        } else {
            next.profiles.append(candidate)
        }
        next.active = candidate.id
        try commit(next)
    }

    func activate(_ item: Profile) {
        guard canEdit else { return }
        do { try save(item) } catch { notice = "未能写入加密配置。" }
    }

    func remove(_ id: UUID) {
        guard canEdit else { return }
        var next = library
        next.profiles.removeAll { $0.id == id }
        if next.active == id { next.active = next.profiles.first?.id }
        do { try commit(next) } catch { notice = "未能更新加密配置。" }
    }

    func checkDue() async {
        guard canEdit, let item = profile, item.source != nil, item.interval > 0,
              Date().timeIntervalSince(item.updated) >= Double(item.interval * 60),
              Date().timeIntervalSince(lastAutomaticCheck) >= 300 else { return }
        lastAutomaticCheck = Date()
        await refresh()
    }

    func refresh() async {
        guard canEdit, var item = profile, let source = item.source else { return }
        busy = true
        defer { busy = false }
        do {
            let text = try await Subscription.fetch(source)
            let preview = try await Task.detached { try DecoderService.parse(text) }.value
            guard !Task.isCancelled, preview.skipped == 0,
                  item.mode == .manual || preview.nodes.count <= 64,
                  !preview.notes.contains(where: { $0.contains("关闭 TLS") }),
                  preview.nodes.contains(where: { $0.tag == item.selected }) else {
                throw Problem("更新存在异常、证书验证关闭或所选节点消失。已保留原订阅，请重新导入并预览。")
            }
            item.nodes = preview.nodes
            item.updated = Date()
            _ = try item.runtimeConfig()
            _ = try item.smartSettings()
            try save(item)
        } catch {
            notice = (error as? Problem)?.message ?? "更新失败，原订阅已保留。"
        }
    }
}

