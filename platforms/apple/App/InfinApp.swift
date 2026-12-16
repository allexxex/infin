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
    @Environment(\.scenePhase) private var phase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(workspace)
                .tint(Color(red: 0.08, green: 0.55, blue: 0.76))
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
                    }.disabled(!store.canEdit)
                }
            } footer: {
                Text("状态来自系统 VPN。已连接表示隧道已启动，不代表远程节点已通过可用性测试。")
            }
            if let profile = store.profile {
                Section("当前策略") {
                    NavigationLink { NodeList() } label: {
                        LabeledContent("出口", value: profile.mode == .manual ? profile.selected : profile.mode.title)
                    }
                    NavigationLink { PolicyView(draft: profile) } label: {
                        Label("分流与更新", systemImage: "point.3.connected.trianglepath.dotted")
                    }.disabled(!store.canEdit)
                    if profile.mode == .smart && store.status == .connected {
                        NavigationLink { SmartView() } label: {
                            Label("Smart 选路与临时控制", systemImage: "arrow.triangle.branch")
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
                    TextField("按名称或协议筛选", text: $search)
                    ForEach(ExitMode.allCases, id: \.rawValue) { mode in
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
                Section("手动选择") {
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
                                Text(node.kind.uppercased()).font(.caption)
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
            Section("分流") {
                Toggle("局域网地址直连", isOn: $draft.bypassLAN)
                TextField("直连域名，例如 example.org", text: $draft.directDomains)
                Text("域名后缀匹配。多个域名用逗号分隔，其他流量通过当前节点。").font(.footnote)
            }
            Section("DNS") {
                Toggle("常规 DNS 经过节点", isOn: $draft.proxyDNS)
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

