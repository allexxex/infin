import Foundation
import CryptoKit
import Security

enum Vault {
    static func location() throws -> URL {
        #if os(tvOS)
        let kind: FileManager.SearchPathDirectory = .cachesDirectory
        #else
        let kind: FileManager.SearchPathDirectory = .applicationSupportDirectory
        #endif
        let folder = try FileManager.default.url(for: kind, in: .userDomainMask,
                                                appropriateFor: nil, create: true)
        return folder.appendingPathComponent("infin-profiles-v1.sealed")
    }

    private static func key(create: Bool) throws -> SymmetricKey {
        var query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: Bundle.main.bundleIdentifier ?? "infin",
            kSecAttrAccount as String: "infin-local-v1"
        ]
        var read = query
        read[kSecReturnData as String] = true
        var item: CFTypeRef?
        let status = SecItemCopyMatching(read as CFDictionary, &item)
        if status == errSecSuccess, let data = item as? Data, data.count == 32 {
            return SymmetricKey(data: data)
        }
        guard status == errSecItemNotFound, create else { throw Problem("无法读取设备密钥。") }
        let created = SymmetricKey(size: .bits256)
        query[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        query[kSecValueData as String] = created.withUnsafeBytes { Data($0) }
        guard SecItemAdd(query as CFDictionary, nil) == errSecSuccess else { throw Problem("未能保存设备密钥。") }
        return created
    }

    static func load() throws -> Library {
        let url = try location()
        guard FileManager.default.fileExists(atPath: url.path) else { return Library() }
        let blob = try AES.GCM.SealedBox(combined: Data(contentsOf: url))
        let data = try AES.GCM.open(blob, using: key(create: false))
        return try JSONDecoder().decode(Library.self, from: data)
    }

    static func save(_ library: Library) throws {
        var file = try location()
        let data = try JSONEncoder().encode(library)
        guard data.count <= 24 * 1024 * 1024 else { throw Problem("本地配置已达 24 MiB，请清理不再使用的配置。") }
        guard let blob = try AES.GCM.seal(data, using: key(create: true)).combined else {
            throw Problem("无法加密配置。")
        }
        try blob.write(to: file, options: .atomic)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        try? file.setResourceValues(values)
    }
}

