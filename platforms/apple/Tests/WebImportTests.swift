import Foundation

@main
struct WebImportTests {
    static func main() {
        func parse(_ raw: String) -> WebImportRequest? {
            guard let url = URL(string: raw) else { return nil }
            return WebImportRequest(url)
        }
        let prefix = "infin://import?url="
        let target = "https%3A%2F%2Fexample.org%2Fconfig%3Fid%3Da%252Bb%26v%3D2"
        let draft = parse(prefix + target + "&name=Team+1%2B2")
        precondition(draft?.name == "Team 1+2" && draft?.host == "example.org")
        precondition(draft?.source == "https://example.org/config?id=a%2Bb&v=2")
        precondition(parse("infin://import/?url=" + target) != nil)
        for invalid in ["infin://other?url=" + target, "infin://import?name=Team",
                        prefix + "file:///example", prefix + "http://example.org",
                        prefix + "https://user@example.org", prefix + "https://example.org%23x",
                        prefix + target + "&extra=1", prefix + target + "&url=" + target,
                        prefix + target + "&name=a&name=b", prefix + target + "&name=a%0Ab",
                        prefix + target + "#fragment", prefix + target + "&name=" + String(repeating: "a", count: 65),
                        prefix + target + String(repeating: "a", count: 8192)] {
            precondition(parse(invalid) == nil)
        }
        print("Web import validation passed")
    }
}
