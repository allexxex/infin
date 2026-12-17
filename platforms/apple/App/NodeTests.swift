import Foundation
import Network
import NetworkExtension
import SwiftUI

// A single serial queue per user action limits memory on mobile. App
// backgrounding, a changed network or a VPN transition ends the session.
@MainActor
struct NodeTests: View {
    @EnvironmentObject private var store: Workspace
    @Environment(\.scenePhase) private var phase
    @State private var search = ""
    @State private var scope: String
    @State private var kind = TestKind.delay
    @State private var mib = 4
    @State private var streams = 1
    @State private var compare = false
    @State private var run: Int64 = 0
    @State private var current = ""
    @State private var message = ""
    @State private var completed = 0
    @State private var total = 0
    @State private var ask: TestPlan?
    @State private var confirmTarget: TestTarget?
    @State private var readings: [String: TestReading] = [:]
    @State private var monitor: NWPathMonitor?
    @State private var pathKey: String?
    @State private var ordered = false

    init(group: String = "") { _scope = State(initialValue: group) }

    private var active: Bool { run != 0 }
    private var nodes: [Endpoint] { store.profile?.nodes ?? [] }
    private var groups: [FileLayout.Group] { store.profile?.layout?.groups ?? [] }
    private var members: [String] {
        let labels = store.testLabels
        guard !scope.isEmpty else { return labels }
        let valid = Set(labels)
        var seen = Set<String>(), found: [String] = []
        func visit(_ key: String) {
            guard seen.insert(key).inserted else { return }
            if valid.contains(key) { found.append(key); return }
            if let group = groups.first(where: { $0.tag == key }) {
                for member in group.members { visit(member) }
            }
        }
        visit(scope)
        return found
    }
    private func label(_ key: String) -> String {
        if key == TestPlan.baseline { return "直连对照" }
        guard let i = Int(key.dropFirst(5)), nodes.indices.contains(i) else { return "节点已移除" }
        return nodes[i].tag
    }
    private var visible: [String] {
        let list = members.filter { key in
            search.isEmpty || label(key).localizedCaseInsensitiveContains(search)
        }
        if !ordered { return list }
        return list.sorted { a, b in
            if kind.isTransfer { return (readings[a]?.bps ?? -1) > (readings[b]?.bps ?? -1) }
            return (readings[a]?.delay ?? Int.max) < (readings[b]?.delay ?? Int.max)
        }
    }

    @MainActor
    private func stop(_ reason: String) {
        guard active else { return }
        let prior = run
        run = 0
        monitor?.cancel()
        monitor = nil
        pathKey = nil
        current = ""
        store.endTest(prior)
        message = reason
    }

    @MainActor
    private func request(_ selected: [String]) {
        guard let target = store.testTarget, !active, !selected.isEmpty else { return }
        let direct = target.session == nil && compare && kind != .udp
        let planned = TestPlan(kind: kind, mib: mib, streams: streams, compare: direct,
                               labels: selected + (direct ? [TestPlan.baseline] : []))
        if let warning = planned.warning { message = warning; return }
        if kind.isTransfer || direct {
            confirmTarget = target
            ask = planned
        }
        else { start(planned, on: target) }
    }

    @MainActor
    private func start(_ plan: TestPlan, on target: TestTarget) {
        guard !active, phase == .active else { return }
        let token = store.beginTest(on: target)
        guard token > 0 else { message = "请检查隧道状态或停止当前测试。"; return }
        run = token
        message = ""
        total = plan.labels.count
        completed = 0
        for key in plan.labels { readings[key] = nil }
        let observer = NWPathMonitor()
        monitor = observer
        observer.pathUpdateHandler = { path in
            let signature = path.availableInterfaces.filter { path.usesInterfaceType($0.type) }
                .map { String($0.index) }.sorted().joined(separator: ",") +
                (path.isExpensive ? "-e" : "") + (path.isConstrained ? "-c" : "")
            Task { @MainActor in
                guard token == run else { return }
                if path.status != .satisfied || (pathKey != nil && pathKey != signature) {
                    stop("网络已变化，停止本轮测试。")
                } else { pathKey = signature }
            }
        }
        observer.start(queue: .main)
        Task { @MainActor in
            for (position, key) in plan.labels.enumerated() {
                guard run == token else { return }
                current = label(key)
                do {
                    let sample = try await store.measure(plan, position: position, token: token, on: target)
                    guard token == run else { return }
                    if ["networkChanged", "limit", "canceled", "busy", "stale"].contains(sample.status) {
                        stop(sample.value)
                        return
                    }
                    readings[key] = sample
                    completed += 1
                } catch {
                    guard token == run else { return }
                    stop((error as? Problem)?.message ?? "测速结果无法读取。")
                    return
                }
            }
            guard token == run else { return }
            let passed = plan.labels.filter { readings[$0]?.status == "ok" }.count
            stop("本轮通过 \(passed) / \(total) 项。")
        }
    }

    @ViewBuilder private var options: some View {
        Section("测试范围") {
            Picker("项目", selection: $kind) {
                ForEach(TestKind.allCases) { choice in Text(choice.name).tag(choice) }
            }
            if !groups.isEmpty {
                Picker("策略组", selection: $scope) {
                    Text("全部节点").tag("")
                    ForEach(groups) { group in Text(group.title).tag(group.tag) }
                }
            }
            TextField("筛选节点名称", text: $search)
            if kind.isTransfer {
                Picker("每个节点流量", selection: $mib) {
                    ForEach([1, 4, 8, 16, 32, 64], id: \.self) { n in Text("\(n) MiB").tag(n) }
                }
                Picker("并发数", selection: $streams) {
                    ForEach([1, 2, 4, 8], id: \.self) { n in Text("\(n)").tag(n) }
                }
            }
            if kind != .udp, store.canTest { Toggle("加测直连对照", isOn: $compare) }
            Toggle(kind.isTransfer ? "按速度排序" : "按延迟排序", isOn: $ordered)
            Text(kind.destination).font(.footnote)
        }.disabled(active)
    }

    private func reading(_ sample: TestReading) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(sample.value).foregroundStyle(sample.status == "ok" ? Color.green : Color.orange)
            if let timing = sample.stages { Text(timing.detail).font(.caption) }
            if let time = sample.time {
                let when = Date(timeIntervalSince1970: Double(time) / 1000)
                Text(when.formatted(date: .omitted, time: .standard) +
                    (sample.network.map { " · 网络 " + $0 } ?? "")).font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    var body: some View {
        List {
            options
            Section {
                if active {
                    ProgressView(value: Double(completed), total: Double(max(1, total)))
                    Text("\(completed) / \(total) · \(current)")
                    Button("停止测试", role: .destructive) { stop("已停止。已完成的结果保留。") }
                } else {
                    Button("测试筛选结果（\(visible.count)）") { request(visible) }
                        .disabled(!store.canMeasure || visible.isEmpty)
                    if !message.isEmpty { Text(message).font(.footnote) }
                }
                if let baseline = readings[TestPlan.baseline], store.canTest, compare, kind != .udp {
                    Text("直连对照")
                    reading(baseline)
                }
            } footer: {
                if store.status == .connected {
                    Text(store.profile?.mode == .manual
                         ? "手动模式仅在隧道内载入所选节点。若要测其他节点，可断开 VPN 或切换到多节点策略。"
                         : "通过当前隧道逐个测试已载入的节点，不切换出口。点节点可单测。")
                } else {
                    Text("单独测试，不启动系统 VPN，不改默认节点或 Smart 评分。解析节点地址可直连 Cloudflare。点节点可单测。")
                }
            }
            Section("节点") {
                ForEach(visible, id: \.self) { key in
                    Button { request([key]) } label: {
                        VStack(alignment: .leading, spacing: 5) {
                            Text(label(key))
                            if let sample = readings[key] { reading(sample) }
                        }
                    }.disabled(active || !store.canMeasure)
                }
            }
        }
        .navigationTitle("节点测速")
        .alert("确认测试", isPresented: Binding(get: { ask != nil }, set: { if !$0 { ask = nil } }),
               presenting: ask) { plan in
            Button("开始") {
                if let target = confirmTarget, target == store.testTarget {
                    start(plan, on: target)
                } else { message = "配置或隧道已变更，请重新选择并测试。" }
            }
            Button("取消", role: .cancel) {}
        } message: { plan in
            Text(plan.kind.destination + (plan.kind.isTransfer ? "\n共 \(plan.payload) MiB，协议开销另计。" : "") +
                 (plan.compare ? "\n包含一次直接连接测试站的对照。" : ""))
        }
        .onChange(of: kind) { _, _ in readings = [:]; message = ""; compare = false }
        .onChange(of: mib) { _, _ in readings = [:]; message = "" }
        .onChange(of: streams) { _, _ in readings = [:]; message = "" }
        .onChange(of: compare) { _, _ in readings[TestPlan.baseline] = nil }
        .onChange(of: store.testTarget) { _, _ in
            ask = nil
            confirmTarget = nil
            compare = false
            readings = [:]
            message = ""
            stop("配置或 VPN 状态已变，已停止测试。")
        }
        .onChange(of: store.profile?.id) { _, _ in
            ask = nil
            stop("配置已切换，已停止测试。")
            scope = ""
            readings = [:]
        }
        .onChange(of: store.profile?.updated) { _, _ in
            ask = nil
            stop("配置已更新，已停止测试。")
            scope = ""
            readings = [:]
        }
        .onChange(of: phase) { _, state in
            if state != .active { ask = nil; confirmTarget = nil; stop("已暂停，回到前台可重新测试。") }
        }
        .onDisappear { ask = nil; confirmTarget = nil; stop("已停止。") }
    }
}
