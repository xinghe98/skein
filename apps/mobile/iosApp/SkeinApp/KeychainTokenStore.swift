import Foundation
#if canImport(Security)
import Security
#endif
#if canImport(OSLog)
import OSLog
#endif
#if canImport(SkeinShared)
import SkeinShared
#endif

/// Hardware-backed iOS Keychain Services credential store for KMP `IosTokenStoreDriver`.
/// Stores host bearer tokens strictly device-only (`kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly`)
/// with iCloud Keychain synchronization explicitly disabled.
public final class KeychainTokenStore: NSObject, IosTokenStoreDriver, @unchecked Sendable {
    public static let defaultService = "io.github.xinghe98.skein.tokens"

    private let service: String
    private let lock = NSLock()
    #if canImport(OSLog)
    private let logger = Logger(subsystem: "io.github.xinghe98.skein", category: "KeychainTokenStore")
    #endif

    public init(service: String = KeychainTokenStore.defaultService) {
        self.service = service
        super.init()
    }

    public func get(key: String) -> String? {
        let account = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !account.isEmpty else {
            return nil
        }

        #if canImport(Security)
        lock.lock()
        defer { lock.unlock() }

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]

        var result: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        if status == errSecItemNotFound {
            return nil
        }
        guard status == errSecSuccess else {
            logKeychainError(operation: "get", status: status)
            return nil
        }
        guard let data = result as? Data,
              let value = String(data: data, encoding: .utf8) else {
            return nil
        }
        return value
        #else
        return nil
        #endif
    }

    public func put(key: String, value: String) {
        let account = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !account.isEmpty,
              let valueData = value.data(using: .utf8) else {
            return
        }

        #if canImport(Security)
        lock.lock()
        defer { lock.unlock() }

        let baseQuery: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any
        ]

        let updateAttributes: [String: Any] = [
            kSecValueData as String: valueData,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        ]

        let updateStatus = SecItemUpdate(baseQuery as CFDictionary, updateAttributes as CFDictionary)
        if updateStatus == errSecSuccess {
            return
        }
        if updateStatus != errSecItemNotFound {
            logKeychainError(operation: "update", status: updateStatus)
            return
        }

        var addQuery = baseQuery
        addQuery[kSecValueData as String] = valueData
        addQuery[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly

        let addStatus = SecItemAdd(addQuery as CFDictionary, nil)
        if addStatus != errSecSuccess {
            logKeychainError(operation: "add", status: addStatus)
        }
        #endif
    }

    public func remove(key: String) {
        let account = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !account.isEmpty else {
            return
        }

        #if canImport(Security)
        lock.lock()
        defer { lock.unlock() }

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
            kSecAttrSynchronizable as String: kCFBooleanFalse as Any
        ]

        let status = SecItemDelete(query as CFDictionary)
        if status != errSecSuccess && status != errSecItemNotFound {
            logKeychainError(operation: "remove", status: status)
        }
        #endif
    }

    private func logKeychainError(operation: String, status: Int32) {
        #if canImport(OSLog)
        logger.error("Keychain \(operation, privacy: .public) failed with OSStatus \(status, privacy: .public)")
        #endif
    }
}
