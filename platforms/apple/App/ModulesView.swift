import Foundation
import SwiftUI
#if os(iOS)
import UniformTypeIdentifiers
#endif

@MainActor
struct LocalModulesView: View {
    @EnvironmentObject private var store: Workspace
    private struct Change {
        let title: String
        let modules: [LocalRuleModule]
        let revision: UUID
        let count: Int
    }
    @State private var change: Change?
    @State private var error = ""

    private func propose(_ title: String, _ profile: Profile, index: Int,
                         transform: (inout [LocalRuleModule]) -> Void) {
        guard store.canEdit, profile.modules.indices.contains(index) else { return }
        var next = profile.modules
        transform(&next)
        do {
            let checked = try profile.replacingModules(next)
            change = Change(title: title, modules: next, revision: store.revision, count: checked.ruleCount)
            error = ""
        } catch { self.error = (error as? Problem)?.message ?? "请检查规则和出口。" }
    }

    @ViewBuilder private func controls(_ item: LocalRuleModule, _ index: Int, _ profile: Profile) -> some View {
        let name = item.compiled.name
        Button(item.enabled ? "停用" : "启用") {
            propose((item.enabled ? "停用" : "启用") + "「\(name)」？", profile, index: index) {
                $0[index].enabled.toggle()
            }
        }
        NavigationLink("查看与编辑") { ModuleEditor(existing: item) }
        if index > 0 {
            Button("上移一位") {
                propose("提高「\(name)」的优先级？", profile, index: index) { $0.swapAt(index, index - 1) }
            }
        }
        if index + 1 < profile.modules.count {
            Button("下移一位") {
                propose("降低「\(name)」的优先级？", profile, index: index) { $0.swapAt(index, index + 1) }
            }
        }
        Button("删除", role: .destructive) {
            propose("删除「\(name)」及其原文？", profile, index: index) { $0.remove(at: index) }
        }
    }

    var body: some View {
        List {
            if let profile = store.profile, let layout = profile.layout {
                Section(profile.label) {
                    LabeledContent("原配置", value: "\(layout.count) 条")
                    LabeledContent("合并后", value: "\(profile.ruleCount) 条")
                    if profile.mode != .rules { Text("切换到文件策略后，启用的模块才参与分流。") }
                    if !store.canEdit { Text("断开 VPN 并结束测速后可修改。").font(.footnote) }
                    NavigationLink("添加本地模块") { ModuleEditor(existing: nil) }
                        .disabled(!store.canEdit || profile.modules.count >= 12)
                    if !error.isEmpty { Text(error).foregroundStyle(.red) }
                }
                Section {
                    Text("多个模块按列表顺序匹配，再应用原文件规则。提前拒绝优先，局域网与手动直连例外仍在普通规则之前。")
                    Text("停用全部模块可恢复原路由。订阅更新保留模块，如果启用的出口消失，会保留上次成功的配置。")
                }.font(.footnote)
                ForEach(Array(profile.modules.enumerated()), id: \.element.id) { index, item in
                    Section("\(index + 1) · \(item.compiled.name)") {
                        LabeledContent(item.enabled ? "已启用" : "已停用", value: "\(item.compiled.count) 条")
                        controls(item, index, profile).disabled(!store.canEdit)
                    }
                }
            } else {
                Text("请先导入含策略组或分流规则的配置。")
            }
        }
        .navigationTitle("本地规则模块")
        .alert(change?.title ?? "确认修改", isPresented: Binding(get: { change != nil },
                set: { if !$0 { change = nil } }), presenting: change) { plan in
            Button("确认") {
                do { try store.saveModules(plan.modules, revision: plan.revision) }
                catch { self.error = (error as? Problem)?.message ?? "配置未修改。" }
            }
            Button("取消", role: .cancel) {}
        } message: { plan in Text("文件策略将使用 \(plan.count) 条规则，最终出口保持不变。") }
        .onChange(of: store.revision) { _, _ in change = nil; error = "" }
    }
}

@MainActor
private struct ModuleEditor: View {
    @EnvironmentObject private var store: Workspace
    @Environment(\.dismiss) private var dismiss
    private struct Preview {
        let next: [LocalRuleModule]
        let revision: UUID
        let module: LocalRuleModule
        let destinations: String
        let total: Int
        let early: Bool
    }
    let existing: LocalRuleModule?
    @State private var original: UUID?
    @State private var source: String
    @State private var preview: Preview?
    @State private var processing = false
    @State private var message = ""
    #if os(tvOS)
    @State private var line = ""
    #else
    @State private var picking = false
    #endif

    init(existing: LocalRuleModule?) {
        self.existing = existing
        _source = State(initialValue: existing?.source ?? "")
    }

    private func inspect() async {
        guard let profile = store.profile, let layout = profile.layout, let revision = original,
              revision == store.revision, store.canEdit, !processing else { return }
        processing = true
        preview = nil
        message = ""
        defer { processing = false }
        do {
            let text = source, old = existing
            let module = try await Task.detached(priority: .userInitiated) {
                try DecoderService.localModule(text, profile: profile, replacing: old)
            }.value
            guard !Task.isCancelled, revision == store.revision, text == source else { return }
            var next = profile.modules
            if let old {
                guard let index = next.firstIndex(where: { $0.id == old.id }) else { throw Problem("模块已变化，请重新打开。") }
                next[index] = module
            } else { next.append(module) }
            let checked = try profile.replacingModules(next)
            let rows = try module.clauses(nodes: profile.nodes, layout: layout)
            var labels = Set(module.compiled.bindings.values)
            if rows.contains(where: { $0["outbound"] as? String == "direct" }) { labels.insert("DIRECT") }
            if rows.contains(where: { $0["action"] as? String == "reject" }) { labels.insert("REJECT") }
            preview = Preview(next: next, revision: revision, module: module, destinations: labels.sorted().joined(separator: "、"),
                              total: checked.ruleCount, early: rows.contains { $0["infin_pre"] as? Bool == true })
        } catch { message = (error as? Problem)?.message ?? "无法预览该模块。" }
    }

    @ViewBuilder private var input: some View {
        #if os(tvOS)
        TextField("用 Apple TV 键盘输入规则", text: $line)
        Button("追加一行") { source += (source.isEmpty ? "" : "\n") + line; line = "" }.disabled(line.isEmpty)
        if !source.isEmpty {
            Text(source).font(.caption)
            Button("撤回最后一行") { source = source.components(separatedBy: "\n").dropLast().joined(separator: "\n") }
        }
        #else
        TextEditor(text: $source).frame(minHeight: 180).font(.system(.callout, design: .monospaced))
            .textInputAutocapitalization(.never).autocorrectionDisabled()
        Button("从本地文件读取") { picking = true }
        #endif
        if source.isEmpty {
            Button("填入示例") { source = "#!name=示例\n[Rule]\nDOMAIN-SUFFIX,example.test,DIRECT" }
        }
    }

    var body: some View {
        List {
            Section("模块原文") {
                input
                Button("预览合并结果") { Task { await inspect() } }.disabled(source.isEmpty)
                if processing { ProgressView() }
            }.disabled(!store.canEdit || processing || original != store.revision)
            if !message.isEmpty { Text(message).foregroundStyle(.red) }
            if let draft = preview {
                Section(draft.module.compiled.name) {
                    LabeledContent("本模块", value: "\(draft.module.compiled.count) 条")
                    LabeledContent("合并后", value: "\(draft.total) 条")
                    Text("使用出口　" + draft.destinations)
                    if draft.early { Text("含提前拒绝，纯域名拒绝也可影响隧道 DNS。").foregroundStyle(.orange) }
                    Button(draft.module.enabled ? "保存并启用" : "保存并保持停用") {
                        do {
                            try store.saveModules(draft.next, revision: draft.revision)
                            dismiss()
                        } catch { message = (error as? Problem)?.message ?? "保存失败，已保留原配置。" }
                    }.disabled(!store.canEdit || draft.revision != store.revision)
                }
            }
            Section {
                Text("使用 [Rule] 或逐行粘贴规则。可引用本模块内的 [Ruleset 名称]、现有节点和策略组原名。PROXY 需要同名组。")
                Text("仅保存在本机，不读取外链。不能修改 FINAL、节点、DNS 或脚本。每个模块最多 64 KiB、256 条规则。")
            }.font(.footnote)
        }
        .navigationTitle(existing == nil ? "添加模块" : "编辑模块")
        .onAppear { if original == nil { original = store.revision } }
        .onChange(of: source) { _, _ in preview = nil; message = "" }
        .onChange(of: store.revision) { _, revision in
            if original != revision { preview = nil; message = "配置已变化，请返回重新打开。" }
        }
        #if os(iOS)
        .fileImporter(isPresented: $picking, allowedContentTypes: [.text, .data]) { result in
            do {
                let url = try result.get()
                let access = url.startAccessingSecurityScopedResource()
                defer { if access { url.stopAccessingSecurityScopedResource() } }
                let info = try url.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
                guard url.isFileURL, info.isRegularFile == true, let size = info.fileSize, (1...65536).contains(size) else {
                    throw Problem("请选择 64 KiB 以内的本地文本文件。")
                }
                let file = try FileHandle(forReadingFrom: url)
                defer { try? file.close() }
                guard let bytes = try file.read(upToCount: 65537), bytes.count == size,
                      let text = String(data: bytes, encoding: .utf8) else { throw Problem("请使用 UTF-8 文本。") }
                source = text
            } catch { message = (error as? Problem)?.message ?? "未读取文件。" }
        }
        #endif
    }
}
