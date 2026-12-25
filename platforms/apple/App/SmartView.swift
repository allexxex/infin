import Foundation
import SwiftUI
import NetworkExtension

// Node identifiers on the extension boundary are always opaque edge-N tags.
// Keep names and the transient decision history out of VPN preferences.
private struct SmartCommand: Encodable {
    var action: String
    var node: String
    var seconds: Int
    var group: String?
}

private struct SmartComparison: Decodable {
    struct Route: Decodable {
        struct Rescue: Decodable {
            let mode: String
            let next: String?
            let delayMs: Double?
            let alternatives: Int?
        }
        struct Candidate: Decodable {
            let name: String
            let score: Double
            let known: Bool
            let protocolKnown: Bool?
            let tcpHint: Bool?
            let reason: String
            let siteMs: Double
            let lossMs: Double
            let quicMs: Double?
            let priority: Double
            let eligible: Bool

            // The ranking can count a TCP success even without any UDP success.
            var udpNote: String? {
                if protocolKnown == true { return nil }
                if tcpHint == true { return "暂无 UDP 成功样本，暂参考 TCP 延迟" }
                if protocolKnown == false || !known { return "暂无 UDP 成功样本" }
                return "无法确认是否有 UDP 成功样本"
            }

            func details(for network: String) -> String {
                var parts = ["评分 " + score.formatted(.number.precision(.fractionLength(0...1)))]
                if !eligible { parts.append("已固定其他节点") }
                if !reason.isEmpty { parts.append(reason) }
                if network == "udp" {
                    if let udpNote { parts.append(udpNote) }
                } else if !known { parts.append("暂无成功样本") }
                if siteMs > 0 { parts.append("本站首响 \(siteMs.rounded().formatted()) ms") }
                if lossMs > 0 { parts.append("重传惩罚 +\(lossMs.rounded().formatted()) ms") }
                if let quicMs, quicMs > 0 { parts.append("QUIC 判丢 +\(quicMs.rounded().formatted()) ms") }
                if priority != 1 { parts.append("系数 ×\(priority.formatted())") }
                return parts.joined(separator: " · ")
            }
        }
        let network: String
        let site: String
        let chosen: String
        let reason: String
        let uncertain: Bool
        let initialCheck: String
        let candidates: [Candidate]
        let rescue: Rescue?

        var choiceLabel: String {
            uncertain || rescue?.mode == "explore" ? "排序基准" : "预计首选"
        }
    }
    let tcp: Route?
    let udp: Route?
    let error: String?
}

private struct SmartReport: Decodable {
    struct Member: Decodable {
        struct Metric: Decodable {
            var ms: Double?
            var failed: Int?
            var paused: Bool?
            var score: Double?
        }
        var name: String
        var tcp: Metric?
        struct Transport: Decodable {
            let sent: UInt64
            let lost: UInt64
            let active: Bool
            let lossRatio: Double?
            let rttMs: Double?
            let deviationMs: Double?
            var details: String {
                var bits: [String] = []
                if !active { bits.append("上次会话") }
                if let rttMs { bits.append("往返 \(rttMs.formatted(.number.precision(.fractionLength(1)))) ms") }
                if let deviationMs { bits.append("波动 \(deviationMs.formatted(.number.precision(.fractionLength(1)))) ms") }
                if let lossRatio {
                    bits.append("判丢 \(lost)/\(sent) 包（\(lossRatio.formatted(.percent.precision(.fractionLength(2))))）")
                } else { bits.append("已发 \(sent) 包，未达 64 包") }
                return bits.joined(separator: " · ")
            }
        }
        var quic: Transport?
        struct Exit: Decodable {
            struct Sample: Decodable {
                let country: String
                let checking: Bool
                let reason: String
                var label: String {
                    [country, checking ? "检测中" : reason].filter { !$0.isEmpty }.joined(separator: " · ")
                }
            }
            let family: String
            let v4: Sample
            let v6: Sample
        }
        var exit: Exit?
    }
    struct Decision: Decodable {
        var at: Int64
        var site: String
        var network: String
        var from: String?
        var to: String
        var reason: String
        var ms: Double?
    }
    var initialCheck: String?
    var pinned: String?
    var avoided: [String]?
    var decisions: [Decision]?
    var members: [Member]?
    var error: String?
}

struct SmartView: View {
    @EnvironmentObject private var store: Workspace
    @State private var report: SmartReport?
    @State private var pending = false
    @State private var message = ""
    @State private var duration = 900
    let group: FileLayout.Group?
    @State private var focus: Int
    @State private var host = ""
    @State private var comparison: SmartComparison?
    @State private var previewError = ""
    @State private var expanded = ""

    init(group: FileLayout.Group? = nil) {
        self.group = group
        let first = group?.members.first(where: { $0.hasPrefix("edge-") })
        _focus = State(initialValue: first.flatMap { Int($0.dropFirst(5)) } ?? 0)
    }

    private func visibleIndices(_ nodes: [Endpoint]) -> [Int] {
        guard let group else { return Array(nodes.indices) }
        return group.members.compactMap { tag -> Int? in
            guard tag.hasPrefix("edge-"), let index = Int(tag.dropFirst(5)), nodes.indices.contains(index) else { return nil }
            return index
        }
    }

    private func name(_ tag: String?) -> String {
        guard let tag, !tag.isEmpty else { return "自动" }
        if tag.hasPrefix("edge-"), let index = Int(tag.dropFirst(5)), let nodes = store.profile?.nodes,
           nodes.indices.contains(index) { return nodes[index].tag }
        return tag
    }
    private var firstCheck: String {
        switch report?.initialCheck {
        case "waiting": return "待使用"
        case "ready": return "已通过"
        case "checking": return "测试中"
        case "retry": return "未通过，稍后重试"
        case "disabled": return "关闭"
        default: return "等待读取"
        }
    }
    private var edge: String { "edge-\(focus)" }
    private var avoided: Bool { report?.avoided?.contains(edge) == true }
    private var metric: SmartReport.Member.Metric? {
        report?.members?.first(where: { $0.name == edge })?.tcp
    }

    private func clearPreview() {
        comparison = nil
        previewError = ""
        expanded = ""
    }

    @MainActor
    private func compareRoutes() async {
        guard !pending, store.status == .connected else { return }
        clearPreview()
        message = ""
        let input = host
        let target = input.trimmingCharacters(in: .whitespacesAndNewlines)
        let allowed = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789.-:")
        guard !target.isEmpty, target.utf8.count <= 254, target.rangeOfCharacter(from: allowed.inverted) == nil else {
            previewError = "只填域名或 IP，去掉协议、端口和路径。国际化域名请用 Punycode。"
            return
        }
        pending = true
        defer { pending = false }
        do {
            var command = ["action": "explain", "host": target]
            command["group"] = group?.tag
            let data = try JSONEncoder().encode(command)
            let answer = try await store.smartCommand(data)
            guard store.status == .connected, input == host else { return }
            let pair = try JSONDecoder().decode(SmartComparison.self, from: answer)
            if let error = pair.error { throw Problem(error) }
            guard pair.tcp?.network == "tcp", pair.udp?.network == "udp" else {
                throw Problem("未收到完整的推演结果，请重试。")
            }
            comparison = pair
        } catch {
            guard store.status == .connected, input == host else { return }
            previewError = (error as? Problem)?.message ?? "选路推演未完成，请重试。"
        }
    }

    @MainActor
    private func send(_ action: String) async {
        guard !pending, store.status == .connected else { return }
        clearPreview()
        pending = true
        message = ""
        defer { pending = false }
        do {
            let command = SmartCommand(action: action,
                node: action == "status" || action == "reset" ? "" : edge,
                seconds: action == "pin" || action == "avoid" ? duration : 0, group: group?.tag)
            let answer = try await store.smartCommand(JSONEncoder().encode(command))
            guard store.status == .connected else { return }
            let value = try JSONDecoder().decode(SmartReport.self, from: answer)
            report = value
            message = value.error ?? (action == "test" ? "测试完成，已更新评分。" : "")
        } catch {
            message = (error as? Problem)?.message ?? "无法读取 Smart 状态，请刷新或重新连接。"
        }
    }

    private func explanation(_ route: SmartComparison.Route) -> String {
        guard let plan = route.rescue else { return route.reason }
        let next = plan.next.flatMap { $0.isEmpty ? nil : name($0) }
        switch plan.mode {
        case "pinned":
            return "仅用固定节点，失败后不切换。"
        case "single":
            return "只有一条线路，没有备用节点。"
        case "explore":
            guard let count = plan.alternatives, count > 0 else { return route.reason }
            return "将从 \(count) 条评分接近的备选线路中尝试一条，接替顺序未定。"
        case "parallel":
            guard let next, let delay = plan.delayMs, delay > 0 else { return route.reason }
            return "\(route.reason) · 若 \(delay.formatted()) ms 后仍未连通，同时尝试 \(next)。"
        case "serial":
            guard let next else { return route.reason }
            return "\(route.reason) · 连接失败后才尝试 \(next)。"
        case "udp":
            guard let next else { return route.reason }
            return "\(route.reason) · 建流失败后才尝试 \(next)，已发报文不重放。"
        default:
            return route.reason
        }
    }

    private func prediction(_ route: SmartComparison.Route) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            let title = route.network.uppercased() + " " + route.choiceLabel
            LabeledContent(title, value: name(route.chosen))
            if route.network == "udp", let note = route.candidates.first(where: { $0.name == route.chosen })?.udpNote {
                Text(note).font(.footnote)
            }
            Text(explanation(route)).font(.footnote).foregroundStyle(.secondary)
        }
    }

    @ViewBuilder
    private func scores(_ route: SmartComparison.Route) -> some View {
        let open = expanded == route.network
        let label = route.network.uppercased()
        Button(open ? "收起 \(label) 候选评分" : "查看 \(label) 候选评分（\(route.candidates.count)）") {
            expanded = open ? "" : route.network
        }
        if open {
            Text("同等条件下，评分越低越优先。评分不等于实测延迟。").font(.footnote)
            ForEach(route.candidates, id: \.name) { item in
                VStack(alignment: .leading, spacing: 4) {
                    Text(name(item.name) + (route.chosen == item.name ? " · " + route.choiceLabel : ""))
                    Text(item.details(for: route.network)).font(.footnote).foregroundStyle(.secondary)
                }
            }
        }
    }

    private var preview: some View {
        Section("选路推演") {
            TextField("域名或 IP 地址", text: $host)
                #if os(iOS)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                #endif
                .privacySensitive()
                .onChange(of: host) { _, _ in clearPreview() }
            Button("推演 TCP 和 UDP") { Task { await compareRoutes() } }
                .disabled(host.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            Text("只在本机推演，不访问目标。仅适用于进入 Smart 的连接，实际出口可能不同。").font(.footnote)
            if !previewError.isEmpty { Text(previewError).foregroundStyle(.red) }
            if let tcp = comparison?.tcp, let udp = comparison?.udp {
                LabeledContent("站点分组", value: tcp.site).privacySensitive()
                prediction(tcp)
                prediction(udp)
                if tcp.initialCheck != "disabled" && tcp.initialCheck != "ready" {
                    Text("首次测速尚未通过，测速结果可能改变选路。").font(.footnote)
                }
                scores(tcp)
                scores(udp)
            }
        }
    }

    private var controls: some View {
        Section("本次连接") {
            LabeledContent("首次测速", value: firstCheck)
            LabeledContent("固定出口", value: name(report?.pinned))
            if let avoided = report?.avoided, !avoided.isEmpty {
                LabeledContent("避开", value: avoided.map { name($0) }.joined(separator: "、"))
            }
            if let nodes = store.profile?.nodes {
                Picker("选择节点", selection: $focus) {
                    ForEach(visibleIndices(nodes), id: \.self) { index in
                        Text(nodes[index].tag).tag(index)
                    }
                }
            }
            if let metric {
                if let value = metric.ms, value > 0 {
                    LabeledContent("TCP 平均首响", value: "\(Int(value.rounded())) ms")
                }
                LabeledContent("TCP 失败", value: "\(metric.failed ?? 0) 次")
            }
            if let transport = report?.members?.first(where: { $0.name == edge })?.quic {
                LabeledContent("QUIC 会话", value: transport.details)
                Text("近两分钟的会话统计，多个应用和网站可能共用同一会话。").font(.footnote)
            }
            if let result = report?.members?.first(where: { $0.name == edge })?.exit {
                LabeledContent("实测出口", value: result.family)
                LabeledContent("IPv4", value: result.v4.label)
                LabeledContent("IPv6", value: result.v6.label)
                Button("复检出口") { Task { await send("exit-recheck") } }
            }
            if group?.kind != "chain" {
            Button("测试该节点并更新评分") { Task { await send("test") } }
            if let profile = store.profile, profile.mode == .rules,
               profile.fileProbeSettings == true, let summary = profile.layout?.probeSummary {
                Text("通过该节点访问已确认的测速地址，消耗少量流量。").font(.footnote)
                Text(summary).font(.footnote)
            } else {
                Text("测试通过该节点访问 www.gstatic.com，消耗少量流量。").font(.footnote)
            }
            Picker("临时控制时长", selection: $duration) {
                Text("15 分钟").tag(900)
                Text("1 小时").tag(3600)
                Text("直到 VPN 断开").tag(0)
            }
            Button("临时固定此节点") { Task { await send("pin") } }
            Button(avoided ? "取消避开" : "临时避开此节点") {
                Task { await send(avoided ? "unavoid" : "avoid") }
            }
            Button("恢复自动并清除临时设置") { Task { await send("reset") } }
            Text("固定后只用所选节点。避开的节点仅在其他出口都失败时尝试。仅影响新连接。").font(.footnote)
            }
        }
    }

    private func row(_ item: SmartReport.Decision) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(item.site + " · " + item.network.uppercased()).font(.headline)
            Text(name(item.from) + " → " + name(item.to))
            Text(item.reason).foregroundStyle(.secondary)
            let time = Date(timeIntervalSince1970: Double(item.at) / 1000)
            let latency = (item.ms ?? 0) > 0 ? " · \(Int((item.ms ?? 0).rounded())) ms" : ""
            Text(time.formatted(date: .omitted, time: .standard) + latency).font(.footnote)
        }
    }

    var body: some View {
        List {
            if store.status != .connected {
                Text("VPN 已断开，连接后可查看选路。")
            } else {
                Section {
                    Button("刷新状态") { Task { await send("status") } }.disabled(pending)
                    if pending { ProgressView() }
                    if !message.isEmpty { Text(message) }
                }
                preview.disabled(pending)
                controls.disabled(pending)
                Section("最近选路 · 仅当前会话") {
                    if let items = report?.decisions, !items.isEmpty {
                        ForEach(items.indices, id: \.self) { i in row(items[i]) }
                    } else {
                        Text("还没有记录。访问网站后请刷新。")
                    }
                }
            }
        }
        .navigationTitle(group?.title ?? "Smart 选路")
        .task { await send("status") }
        .onChange(of: store.status) { _, status in
            if status != .connected {
                report = nil
                host = ""
                clearPreview()
            }
        }
        .onDisappear {
            host = ""
            clearPreview()
        }
    }
}
