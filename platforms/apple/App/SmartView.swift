import Foundation
import SwiftUI
import NetworkExtension

// Node identifiers on the extension boundary are always opaque edge-N tags.
// Keep names and the transient decision history out of VPN preferences.
private struct SmartCommand: Encodable {
    var action: String
    var node: String
    var seconds: Int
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
    @State private var focus = 0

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

    @MainActor
    private func send(_ action: String) async {
        guard !pending, store.status == .connected else { return }
        pending = true
        message = ""
        defer { pending = false }
        do {
            let command = SmartCommand(action: action,
                node: action == "status" || action == "reset" ? "" : edge,
                seconds: action == "pin" || action == "avoid" ? duration : 0)
            let answer = try await store.smartCommand(JSONEncoder().encode(command))
            guard store.status == .connected else { return }
            let value = try JSONDecoder().decode(SmartReport.self, from: answer)
            report = value
            message = value.error ?? (action == "test" ? "测试完成，已更新评分。" : "")
        } catch {
            message = (error as? Problem)?.message ?? "无法读取 Smart 状态，请刷新或重新连接。"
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
                    ForEach(nodes.indices, id: \.self) { index in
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
            Button("测试该节点并更新评分") { Task { await send("test") } }
            Text("测试通过该节点访问 www.gstatic.com，消耗少量流量。").font(.footnote)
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
        .navigationTitle("Smart 选路")
        .task { await send("status") }
        .onChange(of: store.status) { _, status in
            if status != .connected { report = nil }
        }
    }
}
