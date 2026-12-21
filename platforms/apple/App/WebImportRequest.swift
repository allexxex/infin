import Foundation

// Opening a link only creates a draft. Preview is the first network action.
struct WebImportRequest: Identifiable {
    let id = UUID()
    let name: String
    let source: String
    let host: String

    init?(_ link: URL) {
        let raw = link.absoluteString
        guard raw.utf8.count <= 8192,
              raw.hasPrefix("infin://import?") || raw.hasPrefix("infin://import/?"),
              var parts = URLComponents(url: link, resolvingAgainstBaseURL: false),
              parts.fragment == nil, let query = parts.percentEncodedQuery else { return nil }
        parts.percentEncodedQuery = query.replacingOccurrences(of: "+", with: "%20")
        guard let items = parts.queryItems, (1...2).contains(items.count),
              items.allSatisfy({ ($0.name == "url" || $0.name == "name") && $0.value != nil }),
              Set(items.map(\.name)).count == items.count,
              let value = items.first(where: { $0.name == "url" })?.value,
              value.lowercased().hasPrefix("https://"),
              !value.contains("\\"), value.rangeOfCharacter(from: .whitespacesAndNewlines) == nil,
              value.rangeOfCharacter(from: .controlCharacters) == nil,
              let url = URL(string: value, encodingInvalidCharacters: false),
              let domain = url.host, !domain.isEmpty,
              url.scheme?.lowercased() == "https", url.user == nil, url.password == nil,
              url.fragment == nil, (1...65535).contains(url.port ?? 443)
        else { return nil }
        let label = items.first(where: { $0.name == "name" })?.value ?? ""
        guard label.count <= 64, label.utf8.count <= 256,
              label.rangeOfCharacter(from: .controlCharacters) == nil,
              label.rangeOfCharacter(from: .newlines) == nil else { return nil }
        name = label.trimmingCharacters(in: .whitespacesAndNewlines)
        source = value
        host = domain
    }
}
