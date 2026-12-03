import Foundation
#if canImport(Security)
import Security
#endif

public protocol TokenStoring: Sendable {
    func saveToken(_ token: String, forHostID hostID: String) throws
    func loadToken(forHostID hostID: String) throws -> String?
    func deleteToken(forHostID hostID: String) throws
}

public enum TokenStoreError: Error, Equatable, Sendable {
    case emptyHostID
    case invalidTokenEncoding
    case keychainStatus(Int32)
    case unsupportedPlatform
}

public final class KeychainTokenStore: TokenStoring, @unchecked Sendable {
    private let service: String
    private let lock = NSLock()

    public init(service: String = "io.github.xinghe98.skein.host-tokens") {
        self.service = service
    }

    public func saveToken(_ token: String, forHostID hostID: String) throws {
        let trimmedHostID = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedHostID.isEmpty else {
            throw TokenStoreError.emptyHostID
        }
        guard let tokenData = token.data(using: .utf8) else {
            throw TokenStoreError.invalidTokenEncoding
        }

        #if canImport(Security)
        lock.lock()
        defer { lock.unlock() }

        let baseQuery: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: trimmedHostID
        ]

        let attributesToUpdate: [String: Any] = [
            kSecValueData as String: tokenData,
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        ]

        let updateStatus = SecItemUpdate(baseQuery as CFDictionary, attributesToUpdate as CFDictionary)
        if updateStatus == errSecSuccess {
            return
        }
        if updateStatus != errSecItemNotFound {
            throw TokenStoreError.keychainStatus(updateStatus)
        }

        var addQuery = baseQuery
        addQuery[kSecValueData as String] = tokenData
        addQuery[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly

        let addStatus = SecItemAdd(addQuery as CFDictionary, nil)
        guard addStatus == errSecSuccess else {
            throw TokenStoreError.keychainStatus(addStatus)
        }
        #else
        throw TokenStoreError.unsupportedPlatform
        #endif
    }

    public func loadToken(forHostID hostID: String) throws -> String? {
        let trimmedHostID = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedHostID.isEmpty else {
            return nil
        }

        #if canImport(Security)
        lock.lock()
        defer { lock.unlock() }

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: trimmedHostID,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]

        var item: CFTypeRef?
        let status = SecItemCopyMatching(query as CFDictionary, &item)
        if status == errSecItemNotFound {
            return nil
        }
        guard status == errSecSuccess else {
            throw TokenStoreError.keychainStatus(status)
        }
        guard let data = item as? Data,
              let token = String(data: data, encoding: .utf8) else {
            throw TokenStoreError.invalidTokenEncoding
        }
        return token
        #else
        throw TokenStoreError.unsupportedPlatform
        #endif
    }

    public func deleteToken(forHostID hostID: String) throws {
        let trimmedHostID = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedHostID.isEmpty else {
            return
        }

        #if canImport(Security)
        lock.lock()
        defer { lock.unlock() }

        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: trimmedHostID
        ]

        let status = SecItemDelete(query as CFDictionary)
        if status != errSecSuccess && status != errSecItemNotFound {
            throw TokenStoreError.keychainStatus(status)
        }
        #else
        throw TokenStoreError.unsupportedPlatform
        #endif
    }
}

public final class InMemoryTokenStore: TokenStoring, @unchecked Sendable {
    private let lock = NSLock()
    private var storage: [String: String]

    public init(initialTokens: [String: String] = [:]) {
        self.storage = initialTokens
    }

    public func saveToken(_ token: String, forHostID hostID: String) throws {
        let trimmedHostID = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedHostID.isEmpty else {
            throw TokenStoreError.emptyHostID
        }
        lock.lock()
        storage[trimmedHostID] = token
        lock.unlock()
    }

    public func loadToken(forHostID hostID: String) throws -> String? {
        let trimmedHostID = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        lock.lock()
        let token = storage[trimmedHostID]
        lock.unlock()
        return token
    }

    public func deleteToken(forHostID hostID: String) throws {
        let trimmedHostID = hostID.trimmingCharacters(in: .whitespacesAndNewlines)
        lock.lock()
        storage.removeValue(forKey: trimmedHostID)
        lock.unlock()
    }

    public func snapshotTokens() -> [String: String] {
        lock.lock()
        let copy = storage
        lock.unlock()
        return copy
    }
}
