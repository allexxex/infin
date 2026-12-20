// swiftc -parse-as-library DesktopSupport.swift DesktopSupportTests.swift -o support-tests
@main
struct DesktopSupportTests {
    static func main() {
        typealias UI = DesktopSupport
        typealias Core = UI.Core
        let valid = UI.prefix + String(repeating: "a4", count: 32)
        var count = 0
        func check(_ ok: Bool) {
            precondition(ok, "desktop check \(count + 1)")
            count += 1
        }
        check(UI.accepts(valid))
        for address in [UI.page, String(valid.dropLast()), valid + "4", UI.prefix + String(repeating: "G", count: 64),
                        valid + "&extra=1", "http://localhost:18652/?desktop=1", "https://example.invalid"] {
            check(!UI.accepts(address))
        }
        let blob = "blob:" + UI.origin + "/12345678-1234-abcd-ABCD-1234567890ab"
        check(UI.allowsBlob(blob))
        for address in [String(blob.dropLast()), blob + "/x", "blob:" + UI.origin + "/../file",
                        "blob:https://example.invalid/12345678-1234-abcd-abcd-1234567890ab"] {
            check(!UI.allowsBlob(address))
        }
        check(UI.exportName("infin-wg.conf") == "infin-wg.conf")
        check(UI.exportName("../infin-wg.conf") == "infin.json")
        check(Core.preferred(autoUpdate: true, managed: true, bundled: true) == .update)
        check(Core.preferred(autoUpdate: false, managed: true, bundled: true) == .managed)
        check(Core.preferred(autoUpdate: false, managed: false, bundled: true) == .bundled)
        check(Core.preferred(autoUpdate: false, managed: false, bundled: false) == .system)
        check(Core.update.canRecoverWithBundle && Core.managed.canRecoverWithBundle && Core.rollback.canRecoverWithBundle)
        check(!Core.bundled.canRecoverWithBundle && !Core.system.canRecoverWithBundle)
        let base = ["--desktop", "--port", "18652"]
        for (mode, flags) in [(Core.managed, ["--managed-core"]), (.update, ["--auto-update"]),
                              (.rollback, ["--rollback-core"]), (.bundled, ["--core", "/space here/engine"]),
                              (.system, ["--core", "/usr/local/bin/engine"])] {
            for doh in [false, true] {
                let args = mode.arguments(bundled: "/space here/engine", system: "/usr/local/bin/engine", doh: doh)
                check(args == base + (doh ? ["--subscription-doh"] : []) + flags)
            }
        }
        check(Core.system.arguments(bundled: "/unused", system: nil, doh: false) == base)
        func allowed(_ document: String? = UI.page, frame: String? = UI.page, main: Bool = true,
                     scheme: String = "http", host: String = "127.0.0.1", port: Int = 18652) -> Bool {
            UI.canUseEditor(document: document, frame: frame, mainFrame: main,
                            scheme: scheme, host: host, port: port)
        }
        check(allowed())
        check(allowed(frame: valid))
        check(!allowed(valid))
        check(!allowed(nil))
        check(!allowed(frame: nil))
        check(!allowed(frame: UI.page + "&other=1"))
        check(!allowed(frame: "https://invalid.test/"))
        check(!allowed(main: false))
        check(!allowed(scheme: "https"))
        check(!allowed(host: "localhost"))
        check(!allowed(port: 0))
        check(!allowed(port: 18653))
        for (code, mode) in [("core-install", Core.update), ("core-bundled", .bundled), ("core-rollback", .rollback)] {
            func request(_ channel: String = UI.channel, isolated: Bool = true, active: Bool = true,
                         trusted: Bool = true) -> Core? {
                UI.requestedCore(command: code, channel: channel, privateWorld: isolated, active: active, trustedEditor: trusted)
            }
            check(request() == mode)
            check(request("other") == nil)
            check(request(isolated: false) == nil)
            check(request(active: false) == nil)
            check(request(trusted: false) == nil)
        }
        for code in ["core-install ", "core-rollback\n", "stop", "exit", "core-install --core /tmp/other"] {
            check(UI.requestedCore(command: code, channel: UI.channel,
                                   privateWorld: true, active: true, trustedEditor: true) == nil)
        }
        check(UI.acceptsImport("infin://import?url=https%3A%2F%2Fexample.org"))
        check(UI.acceptsImport("infin://import/?url=test"))
        for bad in ["file:///tmp/file", "infin://start?url=test", "infin://import?x=#",
                    "infin://import?x=\"", "infin://import?x=\\", "infin://import?x= ",
                    "infin://import?" + String(repeating: "a", count: 8192)] {
            check(!UI.acceptsImport(bad))
        }
        check(UI.navigation.count == 11)
        for (index, page) in [0, 3, 2, 4, 5, 7, 6, 8, 10, 11, 9].enumerated() {
            check(UI.pageIndex(index) == page)
        }
        check(UI.pageIndex(-1) == nil)
        check(UI.pageIndex(11) == nil)
        check(UI.shouldFocusExisting(candidate: 20, current: 25, launched: false, terminated: false))
        check(UI.shouldFocusExisting(candidate: 29, current: 25, launched: true, terminated: false))
        check(!UI.shouldFocusExisting(candidate: 25, current: 25, launched: true, terminated: false))
        check(!UI.shouldFocusExisting(candidate: 27, current: 25, launched: false, terminated: false))
        check(!UI.shouldFocusExisting(candidate: -1, current: 25, launched: true, terminated: false))
        check(!UI.shouldFocusExisting(candidate: 20, current: 25, launched: true, terminated: true))
        func restart(_ yes: Bool = true, same: Bool = true, revision: Int = 3,
                     closing: Bool = false, quitting: Bool = false) -> Bool {
            UI.confirmRestart(approved: yes, sameView: same, prior: 3, current: revision, closing: closing, quitting: quitting)
        }
        check(restart())
        check(!restart(false))
        check(!restart(same: false))
        check(!restart(revision: 4))
        check(!restart(closing: true))
        check(!restart(quitting: true))
        print("DesktopSupport checks passed: \(count)")
    }
}
