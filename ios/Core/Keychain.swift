import Foundation
import Security

enum Keychain {
    private static var item: [CFString: Any] {
        [kSecClass: kSecClassGenericPassword, kSecAttrService: Bundle.main.bundleIdentifier!,
         kSecAttrAccount: "library", kSecAttrSynchronizable: false]
    }

    // A locked or damaged keychain must never open the library with empty keys.
    static func load() async throws -> [String: String] {
        var query = item
        query[kSecReturnData] = true
        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound { return [:] }
        guard status == errSecSuccess, let data = result as? Data,
              let keys = try? JSONDecoder().decode([String: String].self, from: data) else {
            throw Library.Failure(message: tr("无法读取密钥"))
        }
        return keys
    }

    static func save(_ secrets: [String: String]) throws {
        let values: [CFString: Any] = [kSecValueData: try JSONEncoder().encode(secrets),
                                      kSecAttrAccessible: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]
        var status = SecItemUpdate(item as CFDictionary, values as CFDictionary)
        if status == errSecItemNotFound {
            status = SecItemAdd(item.merging(values) { _, v in v } as CFDictionary, nil)
        }
        guard status == errSecSuccess else { throw Library.Failure(message: "write") }
    }
}
