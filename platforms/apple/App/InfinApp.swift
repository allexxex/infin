import SwiftUI
import NetworkExtension
import CoreImage
import UIKit
#if os(iOS)
import UniformTypeIdentifiers
#endif

@main
struct InfinApp: App {
    @StateObject private var workspace = Workspace()
    @StateObject private var releases = AppleReleases()
    @State private var pendingImport: WebImportRequest?
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(workspace)
                .environmentObject(releases)
                .task(id: phase) {
                    guard phase == .active else { return }
                    while !Task.isCancelled {
                        await releases.check(manual:false)
                        do { try await Task.sleep(for:.seconds(3600)) } catch { return }
                    }
                }
                .tint(Color(red: 0.08, green: 0.55, blue: 0.76))
                .onOpenURL { link in
                    guard pendingImport == nil else { return }
                    guard let request = WebImportRequest(link) else {
                        workspace.notice = "网页导入链接无效，请检查链接和 HTTPS 来源。"
                        return
                    }
                    pendingImport = request
                }
                .sheet(item: $pendingImport) { request in
                    NavigationStack {
                        ImportView(request: request)
                            .environmentObject(workspace)
                            .toolbar {
                                ToolbarItem(placement: .cancellationAction) {
                                    Button("取消") { pendingImport = nil }
                                }
                            }
                    }
                }
                .onReceive(NotificationCenter.default.publisher(for: .NEVPNStatusDidChange)) { _ in
                    workspace.observeStatus()
                }
                .task(id: phase) {
                    guard phase == .active else { return }
                    await workspace.restoreVPN()
                    while !Task.isCancelled {
                        await workspace.checkDue()
                        do { try await Task.sleep(for: .seconds(60)) } catch { break }
                    }
                }
                .alert("infin", isPresented: Binding(get: { workspace.notice != nil },
                                                     set: { if !$0 { workspace.notice = nil } })) {
                    Button("知道了") { workspace.notice = nil }
                } message: { Text(workspace.notice ?? "") }
        }
    }
}

struct RootView: View {
    @EnvironmentObject private var store: Workspace
    #if os(iOS)
    @Environment(\.horizontalSizeClass) private var width
    #endif

    var body: some View {
        #if os(iOS)
        if width == .regular {
            NavigationSplitView {
                Dashboard()
            } detail: {
                if let item = store.profile {
                    NodeList().id(item.id)
                } else {
                    ContentUnavailableView("添加第一份配置", systemImage: "arrow.down.doc",
                                           description: Text("从左侧选择添加配置，随后在这里查看和切换节点。"))
                }
            }
        } else {
            NavigationStack { Dashboard() }
        }
        #else
        NavigationStack { Dashboard() }
        #endif
    }
}

struct Dashboard: View {
    @EnvironmentObject private var store: Workspace
    @State private var confirmRemoval = false
    #if os(iOS)
    @State private var output = NodeDocument()
    @State private var exporting = false
    #endif

    var body: some View {
        List {
            #if os(iOS)
            Section {
                MobileOverview()
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
                    .listRowSeparator(.hidden)
            }
            Section {
                MobileTraffic()
            }
            #else
            Section {
                HStack(spacing: 18) {
                    Image("infin-1024").resizable().frame(width: 68, height: 68)
                        .clipShape(RoundedRectangle(cornerRadius: 16))
                    VStack(alignment: .leading, spacing: 6) {
                        Text(store.stateTitle).font(.title2.bold())
                        Text(store.profile?.label ?? "添加订阅或本地配置").foregroundStyle(.secondary)
                    }
                    Spacer()
                    if store.busy { ProgressView() }
                }.padding(.vertical, 8)
                if store.canStop {
                    Button(role: .destructive) { store.stop() } label: {
                        Label("断开 VPN", systemImage: "stop.circle.fill")
                    }
                } else if store.profile != nil {
                    Button { Task { await store.connect() } } label: {
                        Label("连接 VPN", systemImage: "power")
                    }.disabled(!store.canConnect)
                }
            } footer: {
                Text("状态来自系统 VPN。已连接表示隧道已启动，不代表远程节点已通过可用性测试。")
            }
            #endif
            if let profile = store.profile {
                Section("当前策略") {
                    NavigationLink { NodeList() } label: {
                        LabeledContent("出口", value: profile.mode == .manual ? profile.selected : profile.mode.title)
                    }
                    NavigationLink { NodeTests() } label: {
                        Label("节点测速", systemImage: "speedometer")
                    }.disabled(!store.canMeasure)
                    if store.status == .connected, !store.canMeasure {
                        Text("无法确认当前会话的节点顺序。请在 infin 内重新连接后测速。")
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                    NavigationLink { PolicyView(draft: profile) } label: {
                        Label("分流与更新", systemImage: "point.3.connected.trianglepath.dotted")
                    }.disabled(!store.canEdit)
                    if profile.layout != nil {
                        NavigationLink { LocalModulesView() } label: {
                            Label("本地规则模块", systemImage: "square.stack.3d.up")
                        }
                    }
                    if profile.mode == .smart && store.status == .connected {
                        NavigationLink { SmartView() } label: {
                            Label("Smart 选路与临时控制", systemImage: "arrow.triangle.branch")
                        }
                    }
                    if profile.mode == .rules, let layout = profile.layout {
                        LabeledContent("最终出口", value: layout.displayName(layout.final, nodes: profile.nodes))
                        if store.status == .connected {
                            NavigationLink { RuleNoticeList() } label: {
                                Label("命中提醒", systemImage: "bell")
                            }
                            ForEach(layout.groups.filter { $0.kind == "smart" }) { group in
                                NavigationLink { SmartView(group: group).id(group.tag) } label: {
                                    Label(group.title + " · Smart 选路", systemImage: "arrow.triangle.branch")
                                }
                            }
                        }
                    }
                    LabeledContent("上次导入", value: profile.updated.formatted(date: .abbreviated, time: .shortened))
                    if profile.source != nil {
                        Button { Task { await store.refresh() } } label: {
                            Label("刷新当前订阅", systemImage: "arrow.clockwise")
                        }.disabled(!store.canEdit)
                    }
                }
            }
            Section("配置") {
                ForEach(store.library.profiles) { item in
                    Button { store.activate(item) } label: {
                        HStack {
                            Image(systemName: item.id == store.library.active ? "checkmark.circle.fill" : "circle")
                            Text(item.label)
                            Spacer()
                            Text("\(item.nodes.count) 个节点").foregroundStyle(.secondary)
                        }
                    }.disabled(!store.canEdit)
                }
                NavigationLink { ImportView() } label: { Label("添加配置", systemImage: "plus") }
                    .disabled(!store.canEdit)
                if let item = store.profile {
                    #if os(iOS)
                    Button {
                        do { output.data = try item.exportNodes(); exporting = true }
                        catch { store.notice = "导出失败。" }
                    } label: { Label("导出节点 JSON（含凭据）", systemImage: "square.and.arrow.up") }
                    #endif
                    Button(role: .destructive) { confirmRemoval = true } label: {
                        Label("删除当前配置", systemImage: "trash")
                    }.disabled(!store.canEdit)
                }
            }
            ApplicationUpdates()
            Section("存储与隐私") {
                #if os(tvOS)
                Text("Apple TV 的本地配置经设备密钥加密。系统可能清理缓存，请在其他设备留存原订阅。")
                #else
                Text("配置使用设备钥匙串密钥加密。导出的明文节点含密码，请勿公开分享。")
                #endif
                Text("切换配置或策略前请断开连接。手动重连会使用最新保存的配置。")
            }
        }
        .navigationTitle("infin")
        .alert("删除当前配置？", isPresented: $confirmRemoval) {
            Button("取消", role: .cancel) {}
            Button("删除", role: .destructive) { if let item = store.profile { store.remove(item.id) } }
        }
        #if os(iOS)
        .fileExporter(isPresented: $exporting, document: output, contentType: .json,
                      defaultFilename: "infin-nodes") { result in
            if case .failure = result { store.notice = "导出未完成。" }
        }
        #endif
    }
}

struct NodeList: View {
    @EnvironmentObject private var store: Workspace
    @State private var search = ""
    @State private var displaying: Endpoint?

    var body: some View {
        List {
            if let profile = store.profile {
                Section {
                    NavigationLink { NodeTests() } label: {
                        Label("节点测速", systemImage: "speedometer")
                    }.disabled(!store.canMeasure)
                    TextField("按名称或协议筛选", text: $search)
                    ForEach(ExitMode.allCases.filter { $0 != .rules || profile.layout != nil }, id: \.rawValue) { mode in
                        Button {
                            var next = profile
                            next.chosenMode = mode
                            store.activate(next)
                        } label: {
                            Label(mode.title, systemImage: profile.mode == mode ? "checkmark.circle.fill" : "circle")
                        }.disabled(!store.canEdit || (mode != .manual && profile.nodes.count > 64))
                    }
                } footer: {
                    Text(profile.mode.explanation + " 多节点策略最多 64 个节点。")
                }
                if profile.mode == .rules, let layout = profile.layout {
                    FileGroups(profile: profile, layout: layout, search: search)
                }
                Section(profile.mode == .rules ? "切换到单节点模式" : "手动选择") {
                    ForEach(profile.nodes.filter {
                        search.isEmpty || $0.tag.localizedCaseInsensitiveContains(search) ||
                        $0.kind.localizedCaseInsensitiveContains(search)
                    }) { node in
                        Button {
                            var next = profile
                            next.selected = node.tag
                            next.chosenMode = .manual
                            store.activate(next)
                        } label: {
                            HStack {
                                Image(systemName: node.tag == profile.selected && profile.mode == .manual ?
                                      "checkmark.circle.fill" : "circle")
                                Text(node.tag)
                                Spacer()
                                Text(node.protocolName).font(.caption)
                            }
                        }.disabled(!store.canEdit)
                    }
                }
                if let selected = profile.nodes.first(where: { $0.tag == profile.selected }) {
                    Button { displaying = selected } label: {
                        Label("显示手选节点二维码（含凭据）", systemImage: "qrcode")
                    }
                }
            }
        }.navigationTitle("节点")
        .sheet(item: $displaying) { ShareCode(node: $0) }
    }
}

private extension FileLayout.NetworkCondition {
    var label: String {
        guard let split = test.firstIndex(of: ":") else { return test }
        let value = String(test[test.index(after: split)...])
        switch test[..<split] {
        case "type": return ["wifi": "无线局域网", "cellular": "蜂窝网络", "ethernet": "有线网络", "other": "其他网络"][value] ?? value
        case "ssid": return "无线网络 \(value)（未读取）"
        case "bssid": return "接入点 \(value)（未读取）"
        case "gateway": return "网关 \(value)"
        case "cidr": return "接口网段 \(value)"
        case "interface": return "接口 \(value)"
        default: return value
        }
    }
}

struct NetworkTargets: View {
    let layout: FileLayout
    let group: FileLayout.Group
    let nodes: [Endpoint]
    @State private var expanded = false

    var body: some View {
        if let entries = group.subnet {
            LabeledContent("默认出口", value: layout.displayName(group.selection, nodes: nodes))
            if entries.contains(where: { $0.test.hasPrefix("ssid:") || $0.test.hasPrefix("bssid:") || $0.test.hasPrefix("legacy:") }) {
                Text("本版不读取无线网络名称和接入点。依赖这些信息的条件不会命中，请核对后续条件和默认出口。")
                    .font(.footnote).foregroundStyle(.orange)
            }
            if entries.contains(where: { $0.test.hasPrefix("gateway:") || $0.test.hasPrefix("legacy:") }) {
                Text("仅在系统提供网关地址时匹配网关。").font(.footnote).foregroundStyle(.secondary)
            }
            ForEach(entries.prefix(expanded ? entries.count : 5), id: \.test) { entry in
                LabeledContent(entry.label, value: layout.displayName(entry.target, nodes: nodes))
            }
            if entries.count > 5 {
                Button(expanded ? "收起条件" : "查看全部 \(entries.count) 条条件") { expanded.toggle() }
            }
            Text("新连接按顺序匹配。条件未命中或系统无法提供网络信息时使用默认出口。").font(.footnote)
        }
    }
}

private struct FileGroups: View {
    @EnvironmentObject private var store: Workspace
    let profile: Profile
    let layout: FileLayout
    let search: String

    private func select(_ tag: String, in group: FileLayout.Group) {
        guard group.kind == "selector", let i = layout.groups.firstIndex(where: { $0.tag == group.tag }),
              group.members.contains(tag), store.profile?.id == profile.id else { return }
        var updated = layout
        updated.groups[i].selection = tag
        var next = profile
        next.layout = updated
        store.activate(next)
    }

    private func match(_ group: FileLayout.Group) -> [String] {
        group.members.filter { member in
            search.isEmpty || group.title.localizedCaseInsensitiveContains(search) ||
            layout.displayName(member, nodes: profile.nodes).localizedCaseInsensitiveContains(search) ||
            group.subnet?.contains(where: { $0.target == member && $0.label.localizedCaseInsensitiveContains(search) }) == true
        }
    }

    var body: some View {
        Section("配置分流") {
            LabeledContent("匹配规则", value: "\(profile.ruleCount) 条")
            LabeledContent("最终出口", value: layout.displayName(layout.final, nodes: profile.nodes))
            if !store.canEdit { Text("断开 VPN 后可更改手选组。").font(.footnote) }
        }
        ForEach(layout.groups) { group in
            let members = match(group)
            if !members.isEmpty {
                Section(group.title + " · " + group.description) {
                    if group.members.contains(where: { $0 != "direct" && $0 != "reject" }) {
                        NavigationLink { NodeTests(group: group.tag) } label: {
                            Label("测试组内节点", systemImage: "speedometer")
                        }.disabled(!store.canMeasure)
                    }
                    if group.kind == "subnet" {
                        NetworkTargets(layout: layout, group: group, nodes: profile.nodes)
                    } else {
                        ForEach(members, id: \.self) { tag in
                            let name = layout.displayName(tag, nodes: profile.nodes)
                            if group.kind == "selector" {
                                Button { select(tag, in: group) } label: {
                                    Label(name, systemImage: group.selection == tag ? "checkmark.circle.fill" : "circle")
                                }.disabled(!store.canEdit)
                            } else {
                                Text(name)
                            }
                        }
                    }
                    if ["smart", "chain"].contains(group.kind) && store.status == .connected {
                        NavigationLink { SmartView(group: group).id(group.tag) } label: {
                            Label(group.kind == "chain" ? "查看与复检出口" : "最近选路与临时固定", systemImage: "arrow.triangle.branch")
                        }
                    }
                }
            }
        }
    }
}

struct ShareCode: View {
    let node: Endpoint
    @Environment(\.dismiss) private var dismiss

    private var code: UIImage? {
        guard node.payload.count < 2200, let filter = CIFilter(name: "CIQRCodeGenerator") else { return nil }
        filter.setValue(node.payload, forKey: "inputMessage")
        filter.setValue("M", forKey: "inputCorrectionLevel")
        guard let image = filter.outputImage else { return nil }
        let scaled = image.transformed(by: CGAffineTransform(scaleX: 6, y: 6))
        guard let cg = CIContext().createCGImage(scaled, from: scaled.extent) else { return nil }
        return UIImage(cgImage: cg)
    }

    var body: some View {
        VStack(spacing: 22) {
            Text(node.tag).font(.headline)
            if let code {
                Image(uiImage: code).interpolation(.none).resizable().scaledToFit()
                    .frame(maxWidth: 480, maxHeight: 480).padding(24).background(Color.white)
                Text("单节点 sing-box JSON。只向可信设备展示。").font(.footnote)
            } else { Text("配置过长，无法生成二维码。") }
            Button("关闭") { dismiss() }
        }.padding()
    }
}

struct PolicyView: View {
    @EnvironmentObject private var store: Workspace
    @Environment(\.dismiss) private var dismiss
    @State var draft: Profile
    @State private var errorMessage = ""

    var body: some View {
        List {
            Section("配置名称") { TextField("名称", text: $draft.label) }
            if draft.mode == .smart {
                Section("Smart 出口地区") {
                    TextField("仅允许，例如 JP,SG", text: Binding(get: { draft.smartExitInclude ?? "" }, set: { draft.smartExitInclude = $0 }))
                    TextField("排除，例如 US", text: Binding(get: { draft.smartExitExclude ?? "" }, set: { draft.smartExitExclude = $0 }))
                    Text("留空关闭。通过各候选线路访问 ipify，分别核验 IPv4、IPv6。只放行验证通过的 TCP，排除优先。").font(.footnote)
                }
                Section("Smart 智能选择") {
                    TextField("Premium:0.9;Backup:1.3", text: Binding(
                        get: { draft.smartPriority ?? "" },
                        set: { draft.smartPriority = $0 }
                    ))
                    #if os(iOS)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    #endif
                    Text("按原节点名称匹配，首条生效。正则和系数用英文冒号分开，系数越小越优先。留空为 1。最多 32 条，使用 RE2 兼容表达式。").font(.footnote)
                    Toggle("首次连接前先测速", isOn: Binding(
                        get: { draft.smartEvaluateBeforeUse ?? false },
                        set: { draft.smartEvaluateBeforeUse = $0 }
                    ))
                    Toggle("每 5 分钟测延迟", isOn: Binding(
                        get: { draft.smartProbe ?? false },
                        set: { draft.smartProbe = $0 }
                    ))
                    Text("仅在 VPN 连接中通过节点访问 www.gstatic.com。超过 12 个节点时分批测试。测试会消耗少量流量。").font(.footnote)
                }
            }
            if draft.mode == .rules, let layout = draft.layout {
                Section("配置分流") {
                    LabeledContent("策略组与规则", value: "\(layout.groups.count) 组 · \(layout.count) 条")
                    LabeledContent("最终出口", value: layout.displayName(layout.final, nodes: draft.nodes))
                    if layout.groups.contains(where: { $0.kind == "smart" }) {
                        Toggle("Smart 定时测延迟", isOn: Binding(
                            get: { draft.fileSchedule ?? true }, set: { draft.fileSchedule = $0 }
                        ))
                        if let summary = layout.probeSummary {
                            Toggle("使用文件中的 Smart 测速地址和超时", isOn: Binding(
                                get: { draft.fileProbeSettings ?? false }, set: { draft.fileProbeSettings = $0 }
                            ))
                            Text(summary).font(.footnote)
                        }
                        Text("连接 VPN 后，测速默认通过节点访问 www.gstatic.com。按需和首次使用检测由配置决定。").font(.footnote)
                    }
                }
            }
            Section("分流") {
                Toggle("局域网地址直连", isOn: $draft.bypassLAN)
                TextField("直连域名，例如 example.org", text: $draft.directDomains)
                Text("域名后缀匹配。多个域名用逗号分隔，本机直连例外优先于配置规则。").font(.footnote)
            }
            Section("DNS") {
                if draft.mode == .rules, let layout = draft.layout {
                    Toggle("通过指定出口解析常规 DNS", isOn: $draft.proxyDNS)
                    if draft.proxyDNS {
                        Picker("DNS 出口", selection: Binding<String>(
                            get: { draft.fileDNSChoice ?? "" }, set: { draft.fileDNSChoice = $0.isEmpty ? nil : $0 }
                        )) {
                            Text("跟随最终出口 · " + layout.displayName(layout.final, nodes: draft.nodes)).tag("")
                            ForEach(layout.groups, id: \.tag) { group in
                                Text("策略组 · " + group.title).tag("group:" + group.title)
                            }
                            ForEach(draft.nodes, id: \.tag) { node in
                                Text("节点 · " + node.tag).tag("node:" + node.tag)
                            }
                        }
                        if layout.final == "reject" && (draft.fileDNSChoice ?? "").isEmpty {
                            Text("最终出口会拒绝常规 DNS，域名可能无法访问。可单独选择节点或策略组。")
                                .font(.footnote).foregroundStyle(.orange)
                        }
                    } else {
                        Text("常规查询也会直接连接 1.1.1.1。").font(.footnote)
                    }
                } else {
                    Toggle("常规 DNS 经过节点", isOn: $draft.proxyDNS)
                }
                Text("使用 Cloudflare DoH。解析节点自身地址时会直连 1.1.1.1。").font(.footnote)
            }
            if draft.source != nil {
                Section("订阅更新") {
                    Picker("间隔", selection: $draft.interval) {
                        Text("仅手动").tag(0)
                        Text("每小时").tag(60)
                        Text("每 6 小时").tag(360)
                        Text("每天").tag(1440)
                    }
                    Text("仅当前配置在前台且 VPN 断开时检查。返回前台后补查。").font(.footnote)
                }
            }
            if !errorMessage.isEmpty { Text(errorMessage).foregroundStyle(.red) }
            Button("保存") {
                do {
                    draft.label = draft.label.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !draft.label.isEmpty else { throw Problem("请填写配置名称。") }
                    _ = try draft.runtimeConfig()
                    _ = try draft.smartSettings()
                    try store.save(draft)
                    dismiss()
                } catch { errorMessage = (error as? Problem)?.message ?? "保存失败。" }
            }.disabled(!store.canEdit)
        }.navigationTitle("分流与更新")
    }
}

#if os(iOS)
struct NodeDocument: FileDocument {
    static var readableContentTypes: [UTType] { [.json] }
    var data = Data()
    init() {}
    init(configuration: ReadConfiguration) throws { data = configuration.file.regularFileContents ?? Data() }
    func fileWrapper(configuration: WriteConfiguration) throws -> FileWrapper {
        FileWrapper(regularFileWithContents: data)
    }
}
#endif


private struct RuleNoticeList: View {
    struct Entry: Identifiable, Decodable {
        let id: UInt64
        let at: Int64
        let rule: Int
        let dns: Bool?
        let text: String
    }
    struct Feed: Decodable { let rows: [Entry] }
    @EnvironmentObject private var store: Workspace
    @Environment(\.scenePhase) private var phase
    @State private var rows: [Entry] = []
    @State private var failed = false
    @State private var loading = false

    private var active: Bool {
        !store.locked && phase == .active && store.status == .connected && store.profile?.mode == .rules
    }

    var body: some View {
        List {
            Section {
                if !active { Text("请先连接文件策略。") }
                else if failed { Text("无法读取提醒，请重试。") }
                else if rows.isEmpty { Text("暂无命中提醒。") }
                else {
                    ForEach(rows) { item in
                        VStack(alignment: .leading, spacing: 4) {
                            Text(verbatim: item.text)
                            HStack {
                                Text((item.rule == 0 ? "默认出口" : "规则 \(item.rule)") + (item.dns == true ? " · DNS" : ""))
                                Spacer()
                                Text(Date(timeIntervalSince1970: Double(item.at) / 1000), style: .time)
                            }.font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
            } footer: {
                Text("文字取自配置，仅供参考。只保留本次连接的最近 32 条。清空不影响提醒间隔。")
            }
            Button("刷新") { Task { await fetch(clear: false) } }.disabled(!active || loading)
            Button("清空提醒", role: .destructive) { Task { await fetch(clear: true) } }
                .disabled(!active || loading || rows.isEmpty)
        }
        .navigationTitle("命中提醒")
        .task(id: active) {
            guard active else { rows = []; return }
            while !Task.isCancelled {
                await fetch(clear: false)
                do { try await Task.sleep(nanoseconds: 3_000_000_000) } catch { break }
            }
        }
    }

    @MainActor private func fetch(clear: Bool) async {
        guard active, !loading else { return }
        loading = true
        defer { loading = false }
        do {
            let response = try await store.smartCommand(Data((clear ? "notices.clear" : "notices.list").utf8))
            guard !Task.isCancelled, active else { return }
            let page = try JSONDecoder().decode(Feed.self, from: response)
            guard page.rows.count <= 32 else { throw Problem("提醒数量异常。") }
            failed = false
            rows = page.rows
        } catch {
            if !Task.isCancelled && active { failed = true }
        }
    }
}
