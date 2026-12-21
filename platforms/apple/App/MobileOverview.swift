#if os(iOS)
import SwiftUI
import NetworkExtension

struct MobileOverview: View {
    @EnvironmentObject private var store: Workspace
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    private var connected: Bool { store.status == .connected }

    private var headline: String {
        guard let profile = store.profile else { return "添加配置" }
        switch profile.mode {
        case .manual: return profile.selected
        case .smart: return "Smart"
        case .rules: return profile.label
        default: return profile.mode.title
        }
    }
    private var subtitle: String {
        guard let profile = store.profile else { return "导入订阅、节点或策略文件" }
        switch profile.mode {
        case .manual: return "手动选择 · " + profile.label
        case .rules: return "配置分流 · \(profile.ruleCount) 条规则"
        case .smart: return "按站点与协议选择"
        default: return "\(profile.nodes.count) 个节点 · " + profile.label
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 9) {
                Circle()
                    .fill(connected ? Color.mint : Color.white.opacity(0.76))
                    .frame(width: 8, height: 8)
                    .padding(4).background(.white.opacity(0.15), in: Circle())
                Text(store.stateTitle).font(.subheadline.weight(.medium))
                Spacer()
                if store.busy || store.status == .connecting || store.status == .disconnecting {
                    ProgressView().tint(.white)
                }
            }
            VStack(alignment: .leading, spacing: 5) {
                Text(headline).font(.system(.title, design: .rounded, weight: .bold))
                    .lineLimit(1).minimumScaleFactor(0.78).truncationMode(.middle)
                Text(subtitle).font(.subheadline).foregroundStyle(.white.opacity(0.91)).lineLimit(2)
            }
            Spacer(minLength: 2)
            Group {
                if store.canStop {
                    Button { store.stop() } label: { Label("断开 VPN", systemImage: "power") }
                } else if store.profile != nil {
                    Button { Task { await store.connect() } } label: { Label("连接 VPN", systemImage: "power") }
                        .disabled(!store.canConnect)
                } else {
                    NavigationLink { ImportView() } label: { Label("导入配置", systemImage: "plus") }
                        .disabled(!store.canEdit)
                }
            }
            .font(.subheadline.weight(.semibold))
            .buttonStyle(MountainButton())
        }
        .padding(20)
        .frame(maxWidth: .infinity, minHeight: 200, alignment: .leading)
        .foregroundStyle(.white)
        .background {
            GeometryReader { proxy in
                ZStack {
                    Image("fuji-off").resizable().scaledToFill()
                    Image("fuji-on").resizable().scaledToFill().opacity(connected ? 1 : 0)
                        .animation(reduceMotion ? nil : .easeInOut(duration: 0.38), value: connected)
                    LinearGradient(colors: [Color(red: 0.055, green: 0.09, blue: 0.20).opacity(0.91),
                                            .black.opacity(0.39), .black.opacity(0.04)],
                                   startPoint: .leading, endPoint: .trailing)
                }
                .frame(width: proxy.size.width, height: proxy.size.height)
                .clipped()
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
    }
}

private struct MountainButton: ButtonStyle {
    @Environment(\.isEnabled) private var enabled
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .padding(.horizontal, 19).frame(minHeight: 44)
            .foregroundStyle(Color(red: 0.07, green: 0.11, blue: 0.23))
            .background(.white, in: Capsule())
            .opacity(!enabled ? 0.55 : configuration.isPressed ? 0.78 : 1)
    }
}

struct MobileTraffic: View {
    @EnvironmentObject private var store: Workspace
    @Environment(\.scenePhase) private var phase
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var current: TrafficSnapshot?
    @State private var rates: (download: Double, upload: Double)?
    private var live: Bool { store.status == .connected && phase == .active }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading)) : AnyLayout(HStackLayout())
            layout {
                metric("下载", "arrow.down", speed(rates?.download))
                metric("上传", "arrow.up", speed(rates?.upload))
                metric("活跃连接", "point.3.connected.trianglepath.dotted", live ? current.map { String($0.connections) } ?? "—" : "—")
            }
            if live, let current {
                Text("本次 VPN   ↓ \(TrafficSnapshot.bytes(Double(current.download)))    ↑ \(TrafficSnapshot.bytes(Double(current.upload)))")
                    .font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 5)
        .task(id: live) {
            current = nil
            rates = nil
            guard live else { return }
            while !Task.isCancelled {
                let sample = await store.trafficSnapshot()
                guard !Task.isCancelled, live else { break }
                rates = sample?.rates(since: current)
                current = sample
                do { try await Task.sleep(for: .seconds(1)) } catch { break }
            }
        }
    }

    private func speed(_ value: Double?) -> String {
        guard live, let value else { return "—" }
        return TrafficSnapshot.bytes(value) + "/s"
    }

    private func metric(_ name: String, _ symbol: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            HStack(spacing: 4) { Image(systemName: symbol); Text(name) }
                .font(.caption).foregroundStyle(.secondary)
            Text(value).font(.headline.monospacedDigit())
                .lineLimit(1).minimumScaleFactor(0.68)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}
#endif
