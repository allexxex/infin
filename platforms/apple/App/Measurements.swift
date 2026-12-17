import Foundation

enum TestKind: String, CaseIterable, Identifiable {
    case delay, udp, download, upload
    var id: String { rawValue }
    var name: String {
        switch self {
        case .delay: return "延迟"
        case .udp: return "UDP"
        case .download: return "下载"
        case .upload: return "上传"
        }
    }
    var isTransfer: Bool { self == .download || self == .upload }
    var destination: String {
        switch self {
        case .delay: return "www.gstatic.com · HTTPS 首响与复用"
        case .udp: return "1.1.1.1 · 仅请求 example.com 的 DNS 应答"
        case .download, .upload: return "speed.cloudflare.com · 合成测试数据"
        }
    }
}

// Construct a single standalone outbound only while disconnected. The
// connected path below sends a numbered reference instead.
struct TestPlan {
    let kind: TestKind
    let mib: Int
    let streams: Int
    let compare: Bool
    let labels: [String]

    var payload: Int { kind.isTransfer ? labels.count * mib : 0 }
    var warning: String? {
        if labels.isEmpty { return "请先选择节点。" }
        if labels.count > (compare ? 1025 : 1024) { return "一次最多测试 1024 个节点，请缩小筛选范围。" }
        if compare != labels.contains(Self.baseline) || (compare && kind == .udp)
            || Set(labels).count != labels.count { return "测试范围无效。" }
        if kind.isTransfer && (!(1...64).contains(mib) || !(1...8).contains(streams)) { return "流量或并发数超出范围。" }
        if payload > 256 { return "本次超过 256 MiB，请减少节点或调整流量。" }
        return nil
    }
    static let baseline = "direct"
    static func key(_ index: Int) -> String { "edge-\(index)" }

    func request(_ key: String, nodes: [Endpoint]) throws -> String {
        guard labels.contains(key), warning == nil else { throw Problem("测试范围无效。") }
        var fields: [String: Any] = ["action": kind.rawValue]
        if key == Self.baseline {
            guard compare, kind != .udp else { throw Problem("没有选择直连对照。") }
            fields["compareDirect"] = true
        } else {
            guard key.hasPrefix("edge-"), let index = Int(key.dropFirst(5)), nodes.indices.contains(index) else {
                throw Problem("节点已变更。")
            }
            let node = try nodes[index].unpack()
            guard node["detour"] == nil else {
                throw Problem("前置代理需要完整链路，请连接当前隧道后再测试。")
            }
            fields["node"] = node
        }
        if kind.isTransfer {
            fields["mib"] = mib
            fields["streams"] = streams
        }
        let data = try JSONSerialization.data(withJSONObject: fields)
        guard data.count <= 96 * 1024 else { throw Problem("此节点配置过大。") }
        return String(decoding: data, as: UTF8.self)
    }
}

// A confirmation is valid only for this exact profile revision and path.
struct TestTarget: Equatable {
    let revision: UUID
    let session: UUID?
}

struct TunnelTestBinding {
    let target: TestTarget
    let labels: [String]
    let key: String

    init(profile: Profile, revision: UUID) throws {
        let id = UUID()
        target = TestTarget(revision: revision, session: id)
        key = id.uuidString.replacingOccurrences(of: "-", with: "").lowercased()
        // runtimeConfig numbers the selected manual outbound edge-0 even
        // when its index in the local subscription is much larger.
        if profile.mode == .manual {
            guard let selected = profile.nodes.firstIndex(where: { $0.tag == profile.selected }) else {
                throw Problem("请先选择节点。")
            }
            labels = [TestPlan.key(selected)]
        } else {
            guard (1...64).contains(profile.nodes.count) else { throw Problem("运行节点数量超出范围。") }
            labels = profile.nodes.indices.map(TestPlan.key)
        }
    }

    func request(_ plan: TestPlan, run: Int64, position: Int) throws -> Data {
        guard run > 0, plan.warning == nil, !plan.compare, plan.labels.indices.contains(position),
              plan.labels.allSatisfy(labels.contains),
              let edge = labels.firstIndex(of: plan.labels[position]) else {
            throw Problem("仅可测试当前隧道已载入的节点。")
        }
        let budget = plan.kind.isTransfer ? "\(plan.mib):\(plan.streams)" : "0:0"
        return Data("m1:\(key):\(run):\(position):\(edge):\(plan.kind.rawValue):\(budget)".utf8)
    }

    func cancel(_ run: Int64) -> Data {
        Data("m1:\(key):\(run):cancel".utf8)
    }
}

// Timeout, explicit cancellation and system replies may race. Resume the
// single waiting task at most once, even when the extension has gone away.
final class TestReply: @unchecked Sendable {
    private let lock = NSLock()
    private var waiting: CheckedContinuation<Data?, Never>?
    init(_ continuation: CheckedContinuation<Data?, Never>) { waiting = continuation }
    func finish(_ data: Data?) {
        lock.lock()
        let pending = waiting
        waiting = nil
        lock.unlock()
        pending?.resume(returning: data)
    }
}

struct TestReading: Decodable {
    struct Stages: Decodable {
        let dnsMs: Int?
        let connectMs: Int
        let tlsMs: Int
        let waitMs: Int
        let reuse: String
        var detail: String {
            var text = "建连 \(connectMs) · TLS \(tlsMs) · 等待 \(waitMs) ms"
            if let dnsMs { text = "DNS \(dnsMs) · " + text }
            switch reuse {
            case "ok": break
            case "closed": text += " · 对端关闭连接"
            case "lost": text += " · 未能复用"
            case "timeout": text += " · 复用超时"
            default: text += " · 复用响应异常"
            }
            return text
        }
    }
    let status: String
    let delay: Int?
    let warmDelay: Int?
    let stages: Stages?
    let bytes: Int64?
    let bps: Int64?
    let time: Int64?
    let network: String?
    var value: String {
        switch status {
        case "ok":
            if let bps, let bytes {
                return String(format: "%.2f MiB/s · %.0f MiB", Double(bps) / 1048576, Double(bytes) / 1048576)
            }
            if let delay {
                if let warmDelay { return "首响 \(delay) ms · 复用 \(warmDelay) ms" }
                return "\(delay) ms"
            }
            return "无样本"
        case "setup": return "节点连接失败"
        case "unsupported": return "不支持 UDP"
        case "networkChanged": return "切换网络，已丢弃"
        case "timeout": return "超时或无回包"
        case "throttled": return "测试站限流"
        case "incomplete": return "传输未完成"
        case "invalid": return "节点或测试参数无效"
        case "stale": return "隧道会话已变更，请在 infin 内重新连接后测试"
        case "canceled": return "已停止"
        case "busy": return "正在测试"
        case "limit": return "超过流量预算"
        default: return "未收到有效应答"
        }
    }
}
