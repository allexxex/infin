import Foundation

// Keep provider messages small and independent of node identities or host names.
struct TrafficSnapshot {
    let session: Int64
    let upload: Int64
    let download: Int64
    let connections: Int
    let time: TimeInterval

    init?(_ data: Data, time: TimeInterval) {
        guard !data.isEmpty, data.count <= 96, time.isFinite,
              data.allSatisfy({ $0 == 44 || (48...57).contains($0) }) else { return nil }
        let fields = String(decoding: data, as: UTF8.self).split(separator: ",", omittingEmptySubsequences: false)
        guard fields.count == 4, let id = Int64(fields[0]), id > 0,
              let up = Int64(fields[1]), let down = Int64(fields[2]),
              let active = Int(fields[3]) else { return nil }
        session = id
        upload = up
        download = down
        connections = active
        self.time = time
    }

    func rates(since previous: TrafficSnapshot?) -> (download: Double, upload: Double)? {
        guard let previous, previous.session == session, upload >= previous.upload,
              download >= previous.download else { return nil }
        let interval = time - previous.time
        guard (0.25...6).contains(interval) else { return nil }
        return (Double(download - previous.download) / interval, Double(upload - previous.upload) / interval)
    }

    static func bytes(_ count: Double) -> String {
        let units = ["B", "KB", "MB", "GB", "TB"]
        var number = count
        var scale = 0
        while number >= 1024 && scale < units.count - 1 {
            scale += 1
            number /= 1024
        }
        return String(format: scale > 0 && number < 10 ? "%.1f" : "%.0f", number) + " " + units[scale]
    }
}
