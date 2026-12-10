import Foundation
import Security

/// A Keychain call that failed, by its status alone: never with a value.
public struct KeychainFailure: Error, Equatable { public let status: OSStatus }

/// Generic passwords of one access group.
public protocol KeychainStore: Sendable {
    func accounts(service: String) throws -> [String]
    func read(service: String, account: String) throws -> String?
    func write(service: String, account: String, value: String, label: String) throws
    func delete(service: String, account: String) throws
}

/// The data protection keychain, in the shared group.
public struct SharedGroupStore: KeychainStore {
    let group: String
    public init(group: String) { self.group = group }

    func base(_ service: String, _ account: String?) -> [String: Any] {
        var query: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service,
                                    kSecUseDataProtectionKeychain as String: true, kSecAttrAccessGroup as String: group]
        if let account { query[kSecAttrAccount as String] = account }
        return query
    }

    public func accounts(service: String) throws -> [String] {
        var query = base(service, nil)
        query[kSecReturnAttributes as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitAll
        var items: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &items)
        if status == errSecItemNotFound { return [] }
        guard status == errSecSuccess else { throw KeychainFailure(status: status) }
        return (items as? [[String: Any]] ?? []).compactMap { $0[kSecAttrAccount as String] as? String }.sorted()
    }

    public func read(service: String, account: String) throws -> String? {
        var query = base(service, account)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = item as? Data, let text = String(data: data, encoding: .utf8) else {
            throw KeychainFailure(status: status)
        }
        return text
    }

    public func write(service: String, account: String, value: String, label: String) throws {
        var query = base(service, account)
        query[kSecValueData as String] = Data(value.utf8)
        query[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        query[kSecAttrLabel as String] = label
        let status = SecItemAdd(query as CFDictionary, nil)
        if status == errSecDuplicateItem {
            let update = SecItemUpdate(base(service, account) as CFDictionary, [kSecValueData as String: Data(value.utf8)] as CFDictionary)
            guard update == errSecSuccess else { throw KeychainFailure(status: update) }
            return
        }
        guard status == errSecSuccess else { throw KeychainFailure(status: status) }
    }

    public func delete(service: String, account: String) throws {
        let status = SecItemDelete(base(service, account) as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw KeychainFailure(status: status) }
    }
}
