import SwiftUI
#if os(iOS)
import UniformTypeIdentifiers
import PhotosUI
import CoreImage
#endif

struct ImportView: View {
    @EnvironmentObject private var store: Workspace
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var remote = true
    @State private var text = ""
    @State private var draft: DecoderService.Preview?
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
        defer { processing = false }
        do {
            let input = text.trimmingCharacters(in: .whitespacesAndNewlines)
            let body = remote ? try await Subscription.fetch(input) : input
            draft = try await Task.detached { try DecoderService.parse(body) }.value
        } catch { message = (error as? Problem)?.message ?? "获取或解析失败，请检查来源。" }
    }

    var body: some View {
        List {
            Section("来源") {
                TextField("配置名称", text: $name)
                Toggle("使用 HTTPS 订阅", isOn: $remote)
                if remote {
                    SecureField("订阅地址", text: $text)
                } else {
                    #if os(tvOS)
                    SecureField("分享链接或单行 JSON", text: $text)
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
                Button("预览节点") { Task { await preview() } }.disabled(text.isEmpty)
            }.disabled(processing)
            if processing { ProgressView() }
            if !message.isEmpty { Text(message).foregroundStyle(.red) }
            if let draft {
                Section("\(draft.format) · \(draft.nodes.count) 个节点") {
                    ForEach(draft.notes, id: \.self) { Text($0).foregroundStyle(.orange) }
                    ForEach(draft.nodes.prefix(8)) { node in
                        LabeledContent(node.tag, value: node.kind.uppercased())
                    }
                    Button("确认保存") {
                        do {
                            let label = name.trimmingCharacters(in: .whitespacesAndNewlines)
                            guard let first = draft.nodes.first else { throw Problem("未找到节点。") }
                            let profile = Profile(label: label.isEmpty ? "配置 \(store.library.profiles.count + 1)" : label,
                                                  nodes: draft.nodes,
                                                  source: remote ? text.trimmingCharacters(in: .whitespacesAndNewlines) : nil,
                                                  selected: first.tag)
                            try store.save(profile)
                            text = ""
                            dismiss()
                        } catch { message = (error as? Problem)?.message ?? "无法保存加密配置。" }
                    }.disabled(!store.canEdit || processing)
                }
            }
            Section { Text("只导入节点。原订阅的入站、DNS、路由和策略组不会加载。").font(.footnote) }
        }
        .navigationTitle("添加配置")
        .onChange(of: text) { _, _ in draft = nil }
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

