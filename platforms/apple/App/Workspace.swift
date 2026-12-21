import Foundation
import SwiftUI
import NetworkExtension
import Tunnel

extension DecoderService {
    static func parseForDevice(_ body: String, full: Bool, current: Profile? = nil) throws -> Preview {
        try parse(body, full: full, current: current, validateWire: { TunnelValidateWireGuard($0) })
    }
}

@MainActor
final class Workspace: ObservableObject {
    @Published private(set) var library = Library()
    @Published private(set) var status: NEVPNStatus = .invalid
    @Published private(set) var busy = false
    @Published private(set) var locked = false
    @Published private var measurement: Int64 = 0
    @Published var notice: String?
    private var manager: NETunnelProviderManager?
    @Published private var restored = false
    private(set) var revision = UUID()
    private var testSession: NETunnelProviderSession?
    private var testBinding: TunnelTestBinding?
    private var nextTest: Int64 = 0
    private var standalone: Int64 = 0
    private var pending: TestReply?
    private var lastAutomaticCheck = Date.distantPast
    private var providerID: String { (Bundle.main.bundleIdentifier ?? "") + ".Packet" }
    var profile: Profile? { library.current }
    var canEdit: Bool { canTest && measurement == 0 }
    var canConnect: Bool { canEdit && restored && profile != nil }
    var canTest: Bool { !locked && !busy && testBinding == nil && (status == .disconnected || status == .invalid) }
    var testTarget: TestTarget? {
        guard !locked, !busy, restored, profile != nil else { return nil }
        let actual = manager?.connection.status ?? .invalid
        if canTest, actual == .disconnected || actual == .invalid {
            return TestTarget(revision: revision, session: nil)
        }
        guard status == .connected, actual == .connected,
              let session = testSession, manager?.connection === session,
              let binding = testBinding, binding.target.revision == revision else { return nil }
        return binding.target
    }
    var canMeasure: Bool { testTarget != nil }
    var testLabels: [String] {
        if status == .connected { return testBinding?.labels ?? [] }
        return profile?.nodes.indices.map(TestPlan.key) ?? []
    }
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
        // Retain the actual connection we started across foreground changes.
        // Loading the preferences again creates a different connection object.
        if manager != nil { observeStatus() }
        guard !busy, measurement == 0, testSession == nil else { return }
        let previous = manager
        do {
            let managers = try await NETunnelProviderManager.loadAllFromPreferences()
            guard !busy, previous === manager, measurement == 0, testSession == nil else { return }
            manager = managers.first { m in
                (m.protocolConfiguration as? NETunnelProviderProtocol)?.providerBundleIdentifier == providerID
            }
            restored = true
            observeStatus()
        } catch {
            guard !busy, previous === manager, testSession == nil else { return }
            restored = false
            notice = "未能读取系统 VPN 设置。请检查签名和网络扩展授权。"
        }
    }

    func observeStatus() {
        let old = status
        status = manager?.connection.status ?? .invalid
        if old != status { endTest(measurement) }
        if status == .invalid || status == .disconnected || status == .disconnecting {
            testSession = nil
            testBinding = nil
        }
        if status == .disconnected && (old == .connecting || old == .reasserting) {
            notice = "系统未建立隧道。请检查节点配置、扩展签名和 VPN 授权。"
        }
    }

    func beginTest(on target: TestTarget) -> Int64 {
        guard measurement == 0, nextTest < Int64.max, testTarget == target else { return 0 }
        if target.session == nil {
            guard canEdit else { return 0 }
            standalone = TunnelBeginMeasure()
            guard standalone > 0 else { return 0 }
        }
        nextTest += 1
        measurement = nextTest
        return measurement
    }

    func measure(_ plan: TestPlan, position: Int, token: Int64, on target: TestTarget) async throws -> TestReading {
        let changed = Problem("配置或隧道状态已变更，请重新测试。")
        guard measurement == token, token > 0, testTarget == target, let profile,
              plan.labels.indices.contains(position) else { throw changed }
        let data: Data
        if target.session != nil {
            guard standalone == 0, let binding = testBinding, let session = testSession,
                  pending == nil else { throw changed }
            let message = try binding.request(plan, run: token, position: position)
            let response: Data? = await withCheckedContinuation { continuation in
                let gate = TestReply(continuation)
                pending = gate
                DispatchQueue.main.asyncAfter(deadline: .now() + 28) { [weak gate] in gate?.finish(nil) }
                do {
                    try session.sendProviderMessage(message) { [weak gate] reply in gate?.finish(reply) }
                } catch { gate.finish(nil) }
            }
            guard measurement == token else { throw changed }
            pending = nil
            guard let response, response.count <= 2048 else { throw Problem("测速扩展没有及时返回，请重试。") }
            data = response
        } else {
            let id = standalone
            guard canTest, id > 0 else { throw changed }
            let payload = try plan.request(plan.labels[position], nodes: profile.nodes)
            let answer: String? = await Task.detached(priority: .userInitiated) {
                TunnelMeasureNode(id, payload)
            }.value
            guard let answer else { throw Problem("内核没有返回测试结果。") }
            data = Data(answer.utf8)
        }
        guard measurement == token, testTarget == target else { throw changed }
        return try JSONDecoder().decode(TestReading.self, from: data)
    }

    func endTest(_ token: Int64) {
        guard token > 0, measurement == token else { return }
        measurement = 0
        pending?.finish(nil)
        pending = nil
        if standalone > 0 {
            TunnelEndMeasure(standalone)
            standalone = 0
        } else if let binding = testBinding, let session = testSession, manager?.connection === session,
                  session.status == .connected || session.status == .reasserting {
            try? session.sendProviderMessage(binding.cancel(token), responseHandler: nil)
        }
    }

    func connect() async {
        guard canConnect, let profile else { return }
        busy = true
        defer { busy = false }
        do {
            let data = try profile.runtimeConfig()
            let smart = try profile.smartSettings()
            try validatePriorities(smart)
            let binding = try TunnelTestBinding(profile: profile, revision: revision)
            let target = manager ?? NETunnelProviderManager()
            guard target.connection.status == .invalid || target.connection.status == .disconnected else {
                observeStatus()
                throw Problem("系统 VPN 状态已变化，请重试。")
            }
            let existing = target.protocolConfiguration as? NETunnelProviderProtocol
            var reusable = target.isEnabled && existing?.providerBundleIdentifier == providerID &&
                existing?.serverAddress == "infin" && existing?.enforceRoutes == true &&
                existing?.providerConfiguration == nil
            #if os(iOS)
            reusable = reusable && existing?.includeAllNetworks == false &&
                existing?.excludeLocalNetworks == profile.bypassLAN
            #endif
            if !reusable {
                let settings = NETunnelProviderProtocol()
                settings.providerBundleIdentifier = providerID
                settings.serverAddress = "infin"
                settings.enforceRoutes = true
                #if os(iOS)
                settings.excludeLocalNetworks = profile.bypassLAN
                #endif
                target.protocolConfiguration = settings
                target.localizedDescription = "infin"
                target.isEnabled = true
                try await target.saveToPreferences()
                try await target.loadFromPreferences()
            }
            guard binding.target.revision == revision else { throw Problem("启动期间配置已变更。") }
            manager = target
            restored = true
            guard let session = target.connection as? NETunnelProviderSession,
                  session.status == .disconnected else {
                throw Problem("系统未返回可用的 VPN 会话。")
            }
            // Do not persist the subscription address or node credentials in VPN preferences.
            try session.startTunnel(options: ["runtime": data as NSData, "mode": profile.mode.rawValue as NSString,
                                              "smart": smart as NSData, "measureSession": binding.key as NSString])
            observeStatus()
            testSession = session
            testBinding = binding
        } catch {
            // Discard any unsaved in-memory edits to preferences before retrying.
            restored = false
            manager = nil
            busy = false
            await restoreVPN()
            notice = (error as? Problem)?.message ?? "启动失败。请确认 VPN 授权、签名和网络扩展可用。"
        }
    }

    func trafficSnapshot() async -> TrafficSnapshot? {
        guard status == .connected, let session = manager?.connection as? NETunnelProviderSession,
              session.status == .connected, !Task.isCancelled else { return nil }
        let data: Data? = await withCheckedContinuation { continuation in
            let reply = TestReply(continuation)
            do {
                try session.sendProviderMessage(Data("traffic.v1".utf8)) { reply.finish($0) }
                DispatchQueue.global().asyncAfter(deadline: .now() + 1.6) { reply.finish(nil) }
            } catch { reply.finish(nil) }
        }
        guard !Task.isCancelled, session === manager?.connection, session.status == .connected,
              let data else { return nil }
        return TrafficSnapshot(data, time: ProcessInfo.processInfo.systemUptime)
    }

    func stop() {
        endTest(measurement)
        testSession = nil
        testBinding = nil
        manager?.connection.stopVPNTunnel()
        observeStatus()
    }

    func smartCommand(_ data: Data) async throws -> Data {
        guard status == .connected, profile?.mode == .smart || profile?.mode == .rules,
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
        revision = UUID()
        library = next
    }

    // Swift's regular-expression syntax can accept lookarounds and
    // backreferences which the Go policy engine would reject on connection.
    private func validatePriorities(_ data: Data) throws {
        guard data.isEmpty || TunnelValidatePriorities(String(decoding: data, as: UTF8.self)) else {
            throw Problem("Smart 权重需要使用 RE2 正则。请移除前瞻、后顾断言或反向引用。")
        }
    }

    func save(_ candidate: Profile) throws {
        guard measurement == 0 else { throw Problem("请先结束测速。") }
        guard !locked, status == .disconnected || status == .invalid else { throw Problem("请先断开 VPN。") }
        try validatePriorities(candidate.smartSettings())
        var next = library
        if let index = next.profiles.firstIndex(where: { $0.id == candidate.id }) {
            next.profiles[index] = candidate
        } else {
            next.profiles.append(candidate)
        }
        next.active = candidate.id
        try commit(next)
    }

    func saveModules(_ modules: [LocalRuleModule], revision expected: UUID) throws {
        guard canEdit, revision == expected, let profile else {
            throw Problem("配置或连接状态已变化，请重新预览。")
        }
        try save(profile.replacingModules(modules))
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
            let full = item.layout != nil
            let preview = try await Task.detached { try DecoderService.parseForDevice(text, full: full) }.value
            guard profile?.id == item.id, profile?.updated == item.updated, profile?.source == source,
                  full == (preview.policy != nil) else { throw Problem("当前配置已改变，已放弃本次刷新。") }
            guard !Task.isCancelled, preview.skipped == 0,
                  item.mode == .manual || preview.nodes.count <= 64,
                  !preview.notes.contains(where: { $0.contains("关闭 TLS") }),
                  preview.nodes.contains(where: { $0.tag == item.selected }) else {
                throw Problem("更新存在异常、证书验证关闭或所选节点消失。已保留原订阅，请重新导入并预览。")
            }
            if var layout = preview.policy {
                if item.fileProbeSettings == true && item.layout?.probeSummary != layout.probeSummary {
                    throw Problem("订阅中的 Smart 测速参数已改变。请重新导入并确认，原订阅已保留。")
                }
                try layout.keepSelections(from: item, nodes: preview.nodes)
                item.layout = layout
            }
            item.nodes = preview.nodes
            item.updated = Date()
            if !item.modules.isEmpty {
                // Also check the dormant file policy when another mode is
                // selected. A failed rebind leaves the old subscription intact.
                item = try item.replacingModules(item.modules)
            }
            _ = try item.runtimeConfig()
            _ = try item.smartSettings()
            try save(item)
        } catch {
            notice = (error as? Problem)?.message ?? "更新失败，原订阅已保留。"
        }
    }
}

