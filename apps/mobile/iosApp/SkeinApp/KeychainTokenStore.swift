import Foundation
#if canImport(Security)
import Security
#endif
#if canImport(OSLog)
import OSLog
#endif

/// Persisted paired host record stored in Keychain under `"skein.keychain.hosts.v1"`.
/// Wire-compatible with existing KMP `StoredHostRecord` installations.
public struct StoredHostRecord: Codable, Sendable, Equatable, Identifiable {
    public let host: HostInfo
    public var token: String
    public var lastSeq: Int64

    public var id: String { host.id }

    public init(host: HostInfo, token: String = "", lastSeq: Int64 = 0) {
        self.host = host
        self.token = token
        self.lastSeq = lastSeq
    }

    private enum CodingKeys: String, CodingKey {
        case host
        case token
        case lastSeq = "last_seq"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.host = (try? c.decodeIfPresent(HostInfo.self, forKey: .host)) ?? HostInfo()
        self.token = c.decodeString(.token)
        self.lastSeq = c.decodeInt64(.lastSeq)
    }
}

/// Hardware-backed iOS Keychain Services credential store conforming to `IosTokenStoreDriver`.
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

// MARK: - Upgrade-Compatible Keychain Host Token Repository

/// Thread-safe repository reading/writing paired hosts under `"skein.keychain.hosts.v1"`,
/// preserving 100% upgrade compatibility with prior KMP `IosTokenStore` installations.
public final class KeychainHostTokenRepository: @unchecked Sendable {
    public static let storedHostsKey = "skein.keychain.hosts.v1"

    private let driver: IosTokenStoreDriver
    private let lock = NSLock()
    private let encoder = JSONEncoder()
    private let decoder = JSONDecoder()

    public init(driver: IosTokenStoreDriver = KeychainTokenStore()) {
        self.driver = driver
    }

    public func saveHost(_ host: HostInfo, token: String = "") {
        let hostId = host.id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !hostId.isEmpty else { return }
        lock.lock()
        defer { lock.unlock() }

        var records = Dictionary(
            loadRecordsLocked().map { ($0.host.id, $0) },
            uniquingKeysWith: { _, latest in latest }
        )
        let existing = records[host.id]
        let resolvedToken = token.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? (existing?.token ?? "")
            : token
        let resolvedSeq = existing?.lastSeq ?? 0
        records[host.id] = StoredHostRecord(host: host, token: resolvedToken, lastSeq: resolvedSeq)
        persistRecordsLocked(records.values.sorted { $0.host.name.lowercased() < $1.host.name.lowercased() })
    }

    public func saveToken(hostId: String, token: String) {
        let trimmedHost = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        let trimmedToken = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedHost.isEmpty, !trimmedToken.isEmpty else { return }
        lock.lock()
        defer { lock.unlock() }

        var records = Dictionary(
            loadRecordsLocked().map { ($0.host.id, $0) },
            uniquingKeysWith: { _, latest in latest }
        )
        if var existing = records[trimmedHost] {
            existing.token = token
            records[trimmedHost] = existing
        } else {
            records[trimmedHost] = StoredHostRecord(
                host: HostInfo(id: trimmedHost, name: trimmedHost),
                token: token
            )
        }
        persistRecordsLocked(records.values.sorted { $0.host.name.lowercased() < $1.host.name.lowercased() })
    }

    public func updateHostSeq(hostId: String, lastSeq: Int64) {
        let trimmedHost = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedHost.isEmpty, lastSeq >= 0 else { return }
        lock.lock()
        defer { lock.unlock() }

        var records = Dictionary(
            loadRecordsLocked().map { ($0.host.id, $0) },
            uniquingKeysWith: { _, latest in latest }
        )
        guard var existing = records[trimmedHost], existing.lastSeq != lastSeq else {
            return
        }
        existing.lastSeq = lastSeq
        records[trimmedHost] = existing
        persistRecordsLocked(records.values.sorted { $0.host.name.lowercased() < $1.host.name.lowercased() })
    }

    public func getToken(hostId: String) -> String? {
        let trimmedHost = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedHost.isEmpty else { return nil }
        lock.lock()
        defer { lock.unlock() }
        guard let token = loadRecordsLocked().first(where: { $0.host.id == trimmedHost })?.token,
              !token.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            return nil
        }
        return token
    }

    public func getAllHosts() -> [StoredHostRecord] {
        lock.lock()
        defer { lock.unlock() }
        return loadRecordsLocked()
    }

    public func removeHost(hostId: String) {
        let trimmedHost = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedHost.isEmpty else { return }
        lock.lock()
        defer { lock.unlock() }
        let remaining = loadRecordsLocked().filter { $0.host.id != trimmedHost }
        if remaining.isEmpty {
            driver.remove(key: Self.storedHostsKey)
        } else {
            persistRecordsLocked(remaining)
        }
    }

    private func loadRecordsLocked() -> [StoredHostRecord] {
        guard let raw = driver.get(key: Self.storedHostsKey),
              let data = raw.data(using: .utf8),
              let decoded = try? decoder.decode([StoredHostRecord].self, from: data) else {
            return []
        }
        return decoded
    }

    private func persistRecordsLocked(_ records: [StoredHostRecord]) {
        guard let data = try? encoder.encode(records),
              let raw = String(data: data, encoding: .utf8) else {
            return
        }
        driver.put(key: Self.storedHostsKey, value: raw)
    }
}
