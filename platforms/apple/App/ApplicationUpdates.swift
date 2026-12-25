import SwiftUI
import Foundation

// Unsigned GitHub builds require signing the app and its tunnel together.
@MainActor
final class AppleReleases: ObservableObject {
    struct Entry: Decodable {
        let tag_name: String
        let draft: Bool
        let prerelease: Bool
        let assets: [Asset]
        struct Asset: Decodable { let name: String; let state: String }
    }
    @Published private(set) var checking = false
    @Published private(set) var message = ""
    @Published private(set) var available = ""
    let current = Bundle.main.object(forInfoDictionaryKey:"CFBundleShortVersionString") as? String ?? ""
    private let revision = Bundle.main.object(forInfoDictionaryKey:"InfinReleaseRevision") as? Int ?? 1
    private let prefs = UserDefaults.standard
    private var checkedKey: String { "app.checked." + current + ".r" + String(revision) }

    init() {
        if let last = prefs.string(forKey:checkedKey+".tag"), Self.parts(last) != nil {
            available = last
        }
    }

    static func parts(_ tag:String) -> [Int]? {
        guard tag.range(of:"^ios-v[0-9]{1,6}[.][0-9]{1,6}[.][0-9]{1,6}-r[0-9]{1,6}$",options:.regularExpression) != nil else {return nil}
        let numbers = tag.dropFirst(5).split(whereSeparator:{ !$0.isNumber }).compactMap { Int($0) }
        return numbers.count == 4 ? numbers : nil
    }

    func check(manual:Bool) async {
        guard !checking else { return }
        let elapsed = Date().timeIntervalSince1970 - prefs.double(forKey:checkedKey)
        guard manual || (!prefs.bool(forKey:"app.checksOff") && !(0..<86400).contains(elapsed)) else {return}
        checking = true
        defer {checking = false}
        do {
            guard let local = Self.parts("ios-v\(current)-r\(revision)"),
                  let url = URL(string:"https://api.github.com/repos/allexxex/infin/releases?per_page=30") else { throw URLError(.badURL) }
            var request = URLRequest(url:url, cachePolicy:.reloadIgnoringLocalCacheData, timeoutInterval:25)
            request.setValue("application/vnd.github+json", forHTTPHeaderField:"Accept")
            let session = URLSession(configuration:.ephemeral)
            defer {session.invalidateAndCancel()}
            let (stream,res) = try await session.bytes(for:request)
            guard let http = res as? HTTPURLResponse, http.statusCode == 200, http.url == url else {throw URLError(.badServerResponse)}
            var data = Data()
            for try await byte in stream {
                guard data.count < 4 * 1024 * 1024 else {throw URLError(.dataLengthExceedsMaximum)}
                data.append(byte)
            }
            var best = local, tag = ""
            let list = try JSONDecoder().decode([Entry].self,from:data)
            guard !list.isEmpty else {throw URLError(.badServerResponse)}
            for item in list where !item.draft {
                guard let v = Self.parts(item.tag_name), best.lexicographicallyPrecedes(v) else {continue}
                #if os(iOS)
                let name = "infin-ios-"+String(item.tag_name.dropFirst(5))+"-unsigned.ipa"
                #else
                let name = "infin-tvos-"+String(item.tag_name.dropFirst(5))+"-unsigned.ipa"
                #endif
                guard item.assets.contains(where:{$0.name == name && $0.state == "uploaded"}) else { continue }
                best = v
                tag = item.tag_name
            }
            available = tag
            message = tag.isEmpty ? "当前已是最新可用预览版。" : ""
            prefs.set(tag, forKey:checkedKey+".tag")
            prefs.set(Date().timeIntervalSince1970, forKey:checkedKey)
        } catch {
            if !Task.isCancelled {message = "无法检查 GitHub 更新，请稍后重试。"}
        }
    }
}

struct ApplicationUpdates: View {
    @EnvironmentObject private var updates: AppleReleases
    @AppStorage("app.checksOff") private var disabled = false
    var body: some View {
        Section("应用更新 · v" + updates.current) {
            Toggle("每日检查更新", isOn:Binding(get:{!disabled},set:{disabled = !$0}))
            Button(updates.checking ? "正在检查…" : "检查 GitHub 更新") {
                Task { await updates.check(manual:true) }
            }.disabled(updates.checking)
            if !updates.message.isEmpty { Text(updates.message).font(.footnote) }
            if !updates.available.isEmpty { Text("发现新预览版 " + updates.available) }
            #if os(iOS)
            if let url = URL(string:"https://github.com/allexxex/infin/releases/tag/" +
                (updates.available.isEmpty ? "ios-v"+updates.current+"-r"+String(Bundle.main.object(forInfoDictionaryKey:"InfinReleaseRevision") as? Int ?? 1) : updates.available)) {
                Link("查看发布页与安装说明",destination:url)
            }
            Text("公开 IPA 未签名。请先备份，使用原开发团队和应用标识为应用及 VPN 扩展重新签名安装。").font(.footnote)
            #else
            Text("Apple TV 预览包未签名。请在 Mac 打开 github.com/allexxex/infin/releases，使用原团队和应用标识编译签名。").font(.footnote)
            #endif
        }
    }
}
