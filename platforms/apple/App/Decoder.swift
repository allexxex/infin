import Foundation
import JavaScriptCore

enum DecoderService {
    struct Preview {
        let nodes: [Endpoint]
        let notes: [String]
        let skipped: Int
        let format: String
    }

    static func parse(_ text: String, resources: URL? = nil) throws -> Preview {
        guard text.utf8.count <= 2 * 1024 * 1024,
              let context = JSContext() else { throw Problem("导入上限为 2 MiB。") }
        let url: @convention(block) (String) -> String = { input in
            guard let c = URLComponents(string: input), let host = c.host, !host.isEmpty,
                  c.scheme == "http" || c.scheme == "proxy" else { return "null" }
            let fields: [String: Any] = [
                "hostname": host, "port": c.port.map(String.init) ?? "",
                "username": c.percentEncodedUser ?? "", "password": c.percentEncodedPassword ?? "",
                "pathname": c.percentEncodedPath, "search": c.percentEncodedQuery ?? "",
                "items": (c.queryItems ?? []).map { [$0.name, $0.value ?? ""] }
            ]
            guard let json = try? JSONSerialization.data(withJSONObject: fields) else { return "null" }
            return String(decoding: json, as: UTF8.self)
        }
        context.setObject(url, forKeyedSubscript: "nativeURL" as NSString)
        for name in ["environment", "js-yaml.min", "codec"] {
            guard let resource = resources?.appendingPathComponent(name + ".js") ??
                    Bundle.main.url(forResource: name, withExtension: "js") else {
                throw Problem("离线解析组件缺失。")
            }
            context.evaluateScript(try String(contentsOf: resource, encoding: .utf8))
            guard context.exception == nil else { throw Problem("离线解析组件未能加载。") }
        }
        guard let parse = context.evaluateScript("InfinCodec.parse"),
              let result = parse.call(withArguments: [text])?.toDictionary(),
              let raw = result["outbounds"] as? [[String: Any]], !raw.isEmpty else {
            throw Problem("未发现可用的节点。支持 sing-box JSON、Clash YAML、分享链接及 Base64。")
        }
        let nodes = try raw.map { try Endpoint($0) }
        return Preview(nodes: nodes, notes: result["warnings"] as? [String] ?? [],
                       skipped: result["skipped"] as? Int ?? 0, format: result["format"] as? String ?? "订阅")
    }
}

private final class NoRedirects: NSObject, URLSessionTaskDelegate {
    func urlSession(_ session: URLSession, task: URLSessionTask,
                    willPerformHTTPRedirection response: HTTPURLResponse, newRequest request: URLRequest,
                    completionHandler: @escaping (URLRequest?) -> Void) { completionHandler(nil) }
}

enum Subscription {
    static func fetch(_ text: String) async throws -> String {
        guard let url = URL(string: text), url.scheme?.lowercased() == "https",
              let host = url.host, !host.isEmpty, url.user == nil, url.password == nil,
              url.fragment == nil else { throw Problem("订阅地址必须使用 HTTPS，不允许内嵌账号密码。") }
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 20
        config.timeoutIntervalForResource = 45
        config.httpShouldSetCookies = false
        config.urlCache = nil
        let session = URLSession(configuration: config, delegate: NoRedirects(), delegateQueue: nil)
        defer { session.invalidateAndCancel() }
        let (bytes, response) = try await session.bytes(from: url)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else {
            throw Problem("获取失败。请使用没有跳转的最终订阅地址。")
        }
        var data = Data()
        for try await byte in bytes {
            guard data.count < 2 * 1024 * 1024 else { throw Problem("订阅超过 2 MiB。") }
            data.append(byte)
        }
        guard let text = String(data: data, encoding: .utf8) else { throw Problem("订阅不是 UTF-8 文本。") }
        return text
    }
}

