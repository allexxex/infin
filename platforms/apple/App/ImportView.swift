import SwiftUI
#if os(iOS)
import UniformTypeIdentifiers
import PhotosUI
import CoreImage
#endif

struct ImportView: View {
    @EnvironmentObject private var store: Workspace
    @Environment(\.dismiss) private var dismiss
    private let request: WebImportRequest?
    @State private var name: String
    @State private var remote = true
    @State private var text: String
    @State private var full: Bool

    init(request: WebImportRequest? = nil) {
        self.request = request
        _name = State(initialValue: request?.name ?? "")
        _text = State(initialValue: request?.source ?? "")
        _full = State(initialValue: request != nil)
    }

    @State private var reuse = false
    @State private var scheduled = true
    @State private var useProbeSettings = false
    @State private var draft: DecoderService.Preview?
    @State private var wrappedSource: String?
    @State private var processing = false
    @State private var message = ""
    #if os(iOS)
    @State private var choosingFile = false
    @State private var picture: PhotosPickerItem?
    #endif

    private func preview() async {
        processing = true
        message = ""
        draft = nil
        useProbeSettings = false
        defer { processing = false }
        do {
            let original = text
            let isFile = full, useURL = remote, copyNodes = full && reuse
            let current = copyNodes ? store.profile : nil
            if copyNodes && current == nil { throw Problem("请先启用含有节点的配置。") }
            let input = original.trimmingCharacters(in: .whitespacesAndNewlines)
            // Show the decoded host before following a wrapper, including
            // one pasted or scanned in the local file / QR editor.
            if input.prefix(4).lowercased() == "sub:", wrappedSource == nil {
                wrappedSource = try DecoderService.subscriptionURL(input)
                return
            }
            let source = wrappedSource ?? (useURL ? input : nil)
            let body: String
            if let source { body = try await Subscription.fetch(source) }
            else { body = original }
            let parsed = try await Task.detached { try DecoderService.parseForDevice(body, full: isFile, current: current) }.value
            guard !Task.isCancelled, original == text, full == isFile, useURL == remote, copyNodes == (full && reuse) else { return }
            guard parsed.matches(store.profile) else { throw Problem("当前节点已变化，请重新预览。") }
            draft = parsed
        } catch { message = (error as? Problem)?.message ?? "获取或解析失败，请检查来源。" }
    }

    @ViewBuilder private var nodeSource: some View {
        if full, let current = store.profile {
            if (1...64).contains(current.nodes.count) {
                Toggle("使用当前配置的节点", isOn: $reuse)
                if reuse {
                    Text("从「\(current.label)」复制 \(current.nodes.count) 个节点。另存为本地配置，原订阅保持不变。副本不会自动刷新。").font(.footnote)
                    if !remote && text.isEmpty {
                        Button("填入 Smart 示例") {
                            text = "[Proxy Group]\nSmart = smart, include-all-proxies=true\n[Rule]\nFINAL,Smart"
                        }
                    }
                }
            } else {
                Text("复用节点需要当前配置包含 1 至 64 个节点。").font(.footnote)
            }
        }
    }

    private var help: String {
        guard full else { return "只导入节点，不替换全局 DNS、路由或策略组。WireGuard 的专用 DNS 仅在对应端点内使用。" }
        let syntax = reuse
            ? "填写 [Proxy Group] 或 [Rule]，用现有节点名引用成员。请移除 [Proxy] 段。"
            : "同一文件内需要 [Proxy] 以及 [Proxy Group] 或 [Rule]。"
        return syntax + "支持内联规则集，不下载外部列表，不导入全局 DNS、监听或脚本。保存后按配置分流，连接时生效。"
    }

    var body: some View {
        List {
            Section("来源") {
                if let request, remote, text == request.source {
                    Text("配置来源 · \(request.host)")
                    Text("点预览才会下载。保留本机的加密 DNS 设置。").font(.footnote)
                }
                TextField("配置名称", text: $name)
                Toggle("同时导入策略组与分流规则", isOn: $full)
                nodeSource
                Toggle(reuse ? "从 HTTPS 读取一次组和规则" : "使用 HTTPS 订阅", isOn: $remote)
                if remote {
                    SecureField(reuse ? "组和规则的 HTTPS 地址" : "HTTPS 或 sub:// 订阅地址", text: $text)
                } else {
                    #if os(tvOS)
                    SecureField(full ? "策略组或配置内容" : "分享链接或单行 JSON", text: $text)
                    Text("可以使用 iPhone 上的 Apple TV 键盘输入。")
                    #else
                    TextEditor(text: $text).frame(minHeight: 135)
                        .font(.system(.callout, design: .monospaced))
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                    Button("从文件导入") { choosingFile = true }
                    PhotosPicker(selection: $picture, matching: .images) {
                        Label("选择二维码图片", systemImage: "qrcode.viewfinder")
                    }
                    #endif
                }
                if let wrappedSource, let host = URL(string: wrappedSource)?.host {
                    Text("订阅来源 · \(host)")
                    Button("读取 HTTPS 订阅并预览") { Task { await preview() } }
                } else {
                    Button(full ? "预览配置" : "预览节点") { Task { await preview() } }.disabled(text.isEmpty)
                }
            }.disabled(processing)
            if processing { ProgressView() }
            if !message.isEmpty { Text(message).foregroundStyle(.red) }
            if let draft {
                Section("\(draft.format) · \(draft.nodes.count) 个节点") {
                    if let policy = draft.policy {
                        LabeledContent("策略组与规则", value: "\(policy.groups.count) 组 · \(policy.count) 条")
                        LabeledContent("最终出口", value: policy.displayName(policy.final, nodes: draft.nodes))
                        ForEach(policy.groups) { group in
                            LabeledContent(group.title, value: "\(group.description) · \(group.members.count) 个成员")
                            if group.kind == "subnet" {
                                NetworkTargets(layout: policy, group: group, nodes: draft.nodes)
                            }
                        }
                        if policy.groups.contains(where: { $0.kind == "smart" }) {
                            Toggle("Smart 定时测延迟", isOn: $scheduled)
                        }
                        if let summary = policy.probeSummary {
                            Toggle("使用文件中的 Smart 测速地址和超时", isOn: $useProbeSettings)
                            Text(summary).font(.footnote)
                        }
                        Text("测速默认通过节点访问 www.gstatic.com。关闭定时测速不会关闭按需检测。").font(.footnote)
                    }
                    if draft.skipped > 0 {
                        Text("已跳过 \(draft.skipped) 项。确认后只保存下方可用节点，原配置保留。")
                            .foregroundStyle(.orange)
                    }
                    ForEach(draft.notes.indices, id: \.self) { i in Text(draft.notes[i]).foregroundStyle(.orange) }
                    ForEach(draft.nodes.prefix(8)) { node in
                        LabeledContent(node.tag, value: node.protocolName)
                    }
                    Button(draft.skipped > 0 ? "仅保存 \(draft.nodes.count) 个可用节点" :
                           (draft.copiedID == nil ? "确认保存" : "确认另存为本地配置")) {
                        do {
                            let label = name.trimmingCharacters(in: .whitespacesAndNewlines)
                            let profile = try draft.makeProfile(
                                label: label.isEmpty ? "配置 \(store.library.profiles.count + 1)" : label,
                                source: wrappedSource ?? (remote ? text.trimmingCharacters(in: .whitespacesAndNewlines) : nil),
                                scheduled: scheduled, current: store.profile, useProbeSettings: useProbeSettings)
                            try store.save(profile)
                            text = ""
                            dismiss()
                        } catch { message = (error as? Problem)?.message ?? "无法保存加密配置。" }
                    }.disabled(!store.canEdit || processing)
                }
            }
            Section { Text(help).font(.footnote) }
        }
        .navigationTitle("添加配置")
        .onChange(of: text) { _, _ in wrappedSource = nil; draft = nil; message = "" }
        .onChange(of: full) { _, active in
            if !active { reuse = false }
            draft = nil; message = ""
        }
        .onChange(of: reuse) { _, _ in draft = nil; message = "" }
        .onChange(of: store.profile?.id) { _, _ in
            if reuse { draft = nil; reuse = false }
        }
        .onChange(of: store.profile?.updated) { _, _ in
            if reuse {
                draft = nil
                if (store.profile?.nodes.count ?? 0) > 64 { reuse = false }
                message = "当前配置已更新，请重新预览。"
            }
        }
        .onChange(of: remote) { _, _ in text = ""; draft = nil }
        #if os(iOS)
        .fileImporter(isPresented: $choosingFile, allowedContentTypes: [.data, .text, .json]) { result in
            do {
                let url = try result.get()
                let access = url.startAccessingSecurityScopedResource()
                defer { if access { url.stopAccessingSecurityScopedResource() } }
                let handle = try FileHandle(forReadingFrom: url)
                defer { try? handle.close() }
                guard let bytes = try handle.read(upToCount: 2 * 1024 * 1024 + 1),
                      bytes.count <= 2 * 1024 * 1024, let content = String(data: bytes, encoding: .utf8)
                else { throw Problem("文件过大或编码错误。") }
                text = content
            } catch { message = "请使用不超过 2 MiB 的 UTF-8 文本文件。" }
        }
        .onChange(of: picture) { _, selection in
            guard let selection else { return }
            processing = true
            draft = nil
            Task {
                defer { processing = false; picture = nil }
                guard let data = try? await selection.loadTransferable(type: Data.self),
                      data.count <= 15 * 1024 * 1024, let image = CIImage(data: data),
                      let scanner = CIDetector(ofType: CIDetectorTypeQRCode, context: nil, options: nil),
                      let result = scanner.features(in: image).first as? CIQRCodeFeature,
                      let code = result.messageString else { message = "图片中未识别到二维码。"; return }
                text = code
            }
        }
        #endif
    }
}

