import Foundation

public enum SkeinProtocolConstants {
    public static let schemaVersion = "v1"
    public static let jsonRPCVersion = "2.0"
    public static let relayCipherSuite = "X25519-ChaCha20Poly1305"
}

// MARK: - ISO-8601 Date & JSON Helpers

public enum SkeinDateParser {
    private static let lock = NSLock()

    public static func parse(_ value: String) -> Date? {
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }

        let fractionalStyle = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        if let parsed = try? fractionalStyle.parse(trimmed) {
            return parsed
        }
        let standardStyle = Date.ISO8601FormatStyle(includingFractionalSeconds: false)
        if let parsed = try? standardStyle.parse(trimmed) {
            return parsed
        }

        lock.lock()
        defer { lock.unlock() }

        let fracFormatter = ISO8601DateFormatter()
        fracFormatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let parsed = fracFormatter.date(from: trimmed) {
            return parsed
        }

        let plainFormatter = ISO8601DateFormatter()
        plainFormatter.formatOptions = [.withInternetDateTime]
        return plainFormatter.date(from: trimmed)
    }

    public static func format(_ date: Date) -> String {
        date.ISO8601Format(Date.ISO8601FormatStyle(includingFractionalSeconds: false))
    }
}

public enum SkeinJSONDecoder {
    public static func make() -> JSONDecoder {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .custom { decoder in
            let container = try decoder.singleValueContainer()
            let raw = try container.decode(String.self)
            if let date = SkeinDateParser.parse(raw) {
                return date
            }
            throw DecodingError.dataCorruptedError(
                in: container,
                debugDescription: "Invalid ISO-8601 timestamp: \(raw)"
            )
        }
        return decoder
    }
}

public enum SkeinJSONEncoder {
    public static func make() -> JSONEncoder {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        return encoder
    }
}

// MARK: - Sendable Dynamic JSON Value

public enum JSONValue: Codable, Sendable, Equatable, Hashable {
    case string(String)
    case int(Int64)
    case double(Double)
    case bool(Bool)
    case array([JSONValue])
    case object([String: JSONValue])
    case null

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let boolValue = try? container.decode(Bool.self) {
            self = .bool(boolValue)
        } else if let intValue = try? container.decode(Int64.self) {
            self = .int(intValue)
        } else if let doubleValue = try? container.decode(Double.self) {
            self = .double(doubleValue)
        } else if let stringValue = try? container.decode(String.self) {
            self = .string(stringValue)
        } else if let arrayValue = try? container.decode([JSONValue].self) {
            self = .array(arrayValue)
        } else if let objectValue = try? container.decode([String: JSONValue].self) {
            self = .object(objectValue)
        } else {
            throw DecodingError.dataCorruptedError(
                in: container,
                debugDescription: "Unsupported JSON value"
            )
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .string(let value):
            try container.encode(value)
        case .int(let value):
            try container.encode(value)
        case .double(let value):
            try container.encode(value)
        case .bool(let value):
            try container.encode(value)
        case .array(let value):
            try container.encode(value)
        case .object(let value):
            try container.encode(value)
        case .null:
            try container.encodeNil()
        }
    }

    public var displayString: String {
        switch self {
        case .string(let s):
            return s
        case .int(let i):
            return String(i)
        case .double(let d):
            return String(d)
        case .bool(let b):
            return b ? "true" : "false"
        case .null:
            return ""
        case .array, .object:
            guard let data = try? SkeinJSONEncoder.make().encode(self),
                  let text = String(data: data, encoding: .utf8) else {
                return ""
            }
            return text
        }
    }

    public var intValue: Int? {
        switch self {
        case .int(let i):
            return Int(exactly: i)
        case .double(let d):
            return Int(d)
        case .string(let s):
            return Int(s)
        default:
            return nil
        }
    }

    public var prettyPrintedJSON: String? {
        guard case .null = self else {
            let encoder = SkeinJSONEncoder.make()
            encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
            guard let data = try? encoder.encode(self) else { return nil }
            return String(data: data, encoding: .utf8)
        }
        return nil
    }
}

// MARK: - Transport & Pairing

public enum TransportMode: String, Codable, Sendable, CaseIterable, Equatable, Hashable {
    case local
    case ssh
    case wss
    case relay
}

public enum ConnectionPhase: String, Codable, Sendable, CaseIterable, Equatable, Hashable {
    case disconnected
    case connectingLocal = "connecting_local"
    case connectingSSH = "connecting_ssh"
    case connectingWSS = "connecting_wss"
    case fallbackRelay = "fallback_relay"
    case syncingSeq = "syncing_seq"
    case live
}

public struct RelayEndpoint: Codable, Sendable, Equatable, Hashable {
    public let relayURL: String
    public let routeID: String
    public let hostPublicKeyX25519: String

    enum CodingKeys: String, CodingKey {
        case relayURL = "relay_url"
        case routeID = "route_id"
        case hostPublicKeyX25519 = "host_public_key_x25519"
    }

    public init(relayURL: String, routeID: String, hostPublicKeyX25519: String) {
        self.relayURL = relayURL
        self.routeID = routeID
        self.hostPublicKeyX25519 = hostPublicKeyX25519
    }
}

public struct PairingBundle: Codable, Sendable, Equatable {
    public let schemaVersion: String
    public let hostName: String
    public let wssURL: String?
    public let certFingerprintSHA256: String?
    public let relay: RelayEndpoint?
    public let oneTimeCode: String
    public let expiresAt: Date

    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case hostName = "host_name"
        case wssURL = "wss_url"
        case certFingerprintSHA256 = "cert_fingerprint_sha256"
        case relay
        case oneTimeCode = "one_time_code"
        case expiresAt = "expires_at"
    }

    public init(
        schemaVersion: String = SkeinProtocolConstants.schemaVersion,
        hostName: String,
        wssURL: String? = nil,
        certFingerprintSHA256: String? = nil,
        relay: RelayEndpoint? = nil,
        oneTimeCode: String,
        expiresAt: Date
    ) {
        self.schemaVersion = schemaVersion
        self.hostName = hostName
        self.wssURL = wssURL
        self.certFingerprintSHA256 = certFingerprintSHA256
        self.relay = relay
        self.oneTimeCode = oneTimeCode
        self.expiresAt = expiresAt
    }
}

public struct PairingPreview: Sendable, Equatable {
    public let bundle: PairingBundle
    public let rawJSON: String

    public init(bundle: PairingBundle, rawJSON: String) {
        self.bundle = bundle
        self.rawJSON = rawJSON
    }

    public var supportsDirectWSS: Bool {
        !(bundle.wssURL?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
    }

    public var supportsRelayFallback: Bool {
        guard let relay = bundle.relay else { return false }
        return !relay.relayURL.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
            !relay.routeID.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    public func isExpired(at now: Date = Date()) -> Bool {
        bundle.expiresAt <= now
    }

    public func formattedRemaining(at now: Date = Date()) -> String {
        let remaining = max(0, Int(bundle.expiresAt.timeIntervalSince(now)))
        let minutes = remaining / 60
        let seconds = remaining % 60
        return String(format: "%02d:%02d", minutes, seconds)
    }

    public enum ParseResult: Sendable, Equatable {
        case empty
        case shortCodeHint(String)
        case invalidJSON(String)
        case invalidBundle(String)
        case valid(PairingPreview)
    }

    public static func parse(_ input: String) -> ParseResult {
        let trimmed = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            return .empty
        }
        if trimmed.uppercased().hasPrefix("SKN-") {
            return .shortCodeHint(trimmed)
        }
        guard let data = trimmed.data(using: .utf8) else {
            return .invalidJSON("UTF-8 encoding error")
        }
        let bundle: PairingBundle
        do {
            bundle = try SkeinJSONDecoder.make().decode(PairingBundle.self, from: data)
        } catch {
            return .invalidJSON(error.localizedDescription)
        }
        guard bundle.schemaVersion == SkeinProtocolConstants.schemaVersion else {
            return .invalidBundle("Unsupported schema_version: \(bundle.schemaVersion)")
        }
        let hasWSS = !(bundle.wssURL?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        let hasRelay = bundle.relay.map {
            !$0.relayURL.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
                !$0.routeID.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        } ?? false
        guard !bundle.hostName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
              hasWSS || hasRelay else {
            return .invalidBundle("PairingBundle requires host_name and wss_url or relay")
        }
        return .valid(PairingPreview(bundle: bundle, rawJSON: trimmed))
    }
}

public struct HostInfo: Codable, Sendable, Equatable, Identifiable, Hashable {
    public let id: String
    public var name: String
    public var mode: TransportMode
    public var address: String
    public var relayURL: String?
    public var relayRouteID: String?
    public var certFingerprintSHA256: String?
    public var hostPublicKeyX25519: String?
    public var connected: Bool
    public var daemonVersion: String?
    public var zeroTelemetry: Bool

    enum CodingKeys: String, CodingKey {
        case id
        case name
        case mode
        case address
        case relayURL = "relay_url"
        case relayRouteID = "relay_route_id"
        case certFingerprintSHA256 = "cert_fingerprint_sha256"
        case hostPublicKeyX25519 = "host_public_key_x25519"
        case connected
        case daemonVersion = "daemon_version"
        case zeroTelemetry = "zero_telemetry"
    }

    public init(
        id: String,
        name: String,
        mode: TransportMode,
        address: String,
        relayURL: String? = nil,
        relayRouteID: String? = nil,
        certFingerprintSHA256: String? = nil,
        hostPublicKeyX25519: String? = nil,
        connected: Bool = false,
        daemonVersion: String? = nil,
        zeroTelemetry: Bool = true
    ) {
        self.id = id
        self.name = name
        self.mode = mode
        self.address = address
        self.relayURL = relayURL
        self.relayRouteID = relayRouteID
        self.certFingerprintSHA256 = certFingerprintSHA256
        self.hostPublicKeyX25519 = hostPublicKeyX25519
        self.connected = connected
        self.daemonVersion = daemonVersion
        self.zeroTelemetry = zeroTelemetry
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? id
        mode = try c.decodeIfPresent(TransportMode.self, forKey: .mode) ?? .wss
        address = try c.decodeIfPresent(String.self, forKey: .address) ?? ""
        relayURL = try c.decodeIfPresent(String.self, forKey: .relayURL)
        relayRouteID = try c.decodeIfPresent(String.self, forKey: .relayRouteID)
        certFingerprintSHA256 = try c.decodeIfPresent(String.self, forKey: .certFingerprintSHA256)
        hostPublicKeyX25519 = try c.decodeIfPresent(String.self, forKey: .hostPublicKeyX25519)
        connected = try c.decodeIfPresent(Bool.self, forKey: .connected) ?? false
        daemonVersion = try c.decodeIfPresent(String.self, forKey: .daemonVersion)
        zeroTelemetry = try c.decodeIfPresent(Bool.self, forKey: .zeroTelemetry) ?? true
    }
}

public struct HarnessKind: RawRepresentable, Codable, Sendable, Equatable, Hashable {
    public let rawValue: String

    public init(rawValue: String) {
        self.rawValue = rawValue
    }

    public static let opencode = HarnessKind(rawValue: "opencode")
    public static let agy = HarnessKind(rawValue: "agy")
    public static let codex = HarnessKind(rawValue: "codex")
    public static let omp = HarnessKind(rawValue: "omp")
    public static let pty = HarnessKind(rawValue: "pty")
}

public struct Capabilities: Codable, Sendable, Equatable, Hashable {
    public var canSteer: Bool
    public var canFork: Bool
    public var canResume: Bool
    public var supportsThinking: Bool
    public var supportsApprovals: Bool
    public var supportsModelSwitch: Bool
    public var supportsCancel: Bool

    enum CodingKeys: String, CodingKey {
        case canSteer = "can_steer"
        case canFork = "can_fork"
        case canResume = "can_resume"
        case supportsThinking = "supports_thinking"
        case supportsApprovals = "supports_approvals"
        case supportsModelSwitch = "supports_model_switch"
        case supportsCancel = "supports_cancel"
    }

    public init(
        canSteer: Bool = false,
        canFork: Bool = false,
        canResume: Bool = false,
        supportsThinking: Bool = false,
        supportsApprovals: Bool = false,
        supportsModelSwitch: Bool = false,
        supportsCancel: Bool = false
    ) {
        self.canSteer = canSteer
        self.canFork = canFork
        self.canResume = canResume
        self.supportsThinking = supportsThinking
        self.supportsApprovals = supportsApprovals
        self.supportsModelSwitch = supportsModelSwitch
        self.supportsCancel = supportsCancel
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        canSteer = try c.decodeIfPresent(Bool.self, forKey: .canSteer) ?? false
        canFork = try c.decodeIfPresent(Bool.self, forKey: .canFork) ?? false
        canResume = try c.decodeIfPresent(Bool.self, forKey: .canResume) ?? false
        supportsThinking = try c.decodeIfPresent(Bool.self, forKey: .supportsThinking) ?? false
        supportsApprovals = try c.decodeIfPresent(Bool.self, forKey: .supportsApprovals) ?? false
        supportsModelSwitch = try c.decodeIfPresent(Bool.self, forKey: .supportsModelSwitch) ?? false
        supportsCancel = try c.decodeIfPresent(Bool.self, forKey: .supportsCancel) ?? false
    }

    public static let none = Capabilities()

    public static let allEnabled = Capabilities(
        canSteer: true,
        canFork: true,
        canResume: true,
        supportsThinking: true,
        supportsApprovals: true,
        supportsModelSwitch: true,
        supportsCancel: true
    )
}

public struct ModelInfo: Codable, Sendable, Equatable, Identifiable, Hashable {
    public let id: String
    public let displayName: String
    public let reasoningEffort: String?
    public let isDefault: Bool?

    enum CodingKeys: String, CodingKey {
        case id
        case displayName = "display_name"
        case reasoningEffort = "reasoning_effort"
        case isDefault = "default"
    }

    public init(id: String, displayName: String, reasoningEffort: String? = nil, isDefault: Bool? = nil) {
        self.id = id
        self.displayName = displayName
        self.reasoningEffort = reasoningEffort
        self.isDefault = isDefault
    }
}

public struct HarnessInfo: Codable, Sendable, Equatable, Hashable {
    public let kind: HarnessKind
    public let displayName: String
    public let available: Bool
    public let version: String?
    public let binaryPath: String?
    public let capabilities: Capabilities
    public let models: [ModelInfo]?

    enum CodingKeys: String, CodingKey {
        case kind
        case displayName = "display_name"
        case available
        case version
        case binaryPath = "binary_path"
        case capabilities
        case models
    }

    public init(
        kind: HarnessKind,
        displayName: String,
        available: Bool,
        version: String? = nil,
        binaryPath: String? = nil,
        capabilities: Capabilities,
        models: [ModelInfo]? = nil
    ) {
        self.kind = kind
        self.displayName = displayName
        self.available = available
        self.version = version
        self.binaryPath = binaryPath
        self.capabilities = capabilities
        self.models = models
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = try c.decode(HarnessKind.self, forKey: .kind)
        displayName = try c.decodeIfPresent(String.self, forKey: .displayName) ?? kind.rawValue
        available = try c.decodeIfPresent(Bool.self, forKey: .available) ?? false
        version = try c.decodeIfPresent(String.self, forKey: .version)
        binaryPath = try c.decodeIfPresent(String.self, forKey: .binaryPath)
        capabilities = try c.decodeIfPresent(Capabilities.self, forKey: .capabilities) ?? .none
        models = try c.decodeIfPresent([ModelInfo].self, forKey: .models)
    }
}

public struct HostState: Codable, Sendable, Equatable, Identifiable {
    public var id: String { host.id }
    public var host: HostInfo
    public var activeMode: TransportMode
    public var phase: ConnectionPhase
    public var syncLocalSeq: UInt64
    public var syncTargetSeq: UInt64
    public var lastError: RPCError?
    public var harnesses: [HarnessInfo]?

    enum CodingKeys: String, CodingKey {
        case host
        case activeMode = "active_mode"
        case phase
        case syncLocalSeq = "sync_local_seq"
        case syncTargetSeq = "sync_target_seq"
        case lastError = "last_error"
        case harnesses
    }

    public init(
        host: HostInfo,
        activeMode: TransportMode? = nil,
        phase: ConnectionPhase = .disconnected,
        syncLocalSeq: UInt64 = 0,
        syncTargetSeq: UInt64 = 0,
        lastError: RPCError? = nil,
        harnesses: [HarnessInfo]? = nil
    ) {
        self.host = host
        self.activeMode = activeMode ?? host.mode
        self.phase = phase
        self.syncLocalSeq = syncLocalSeq
        self.syncTargetSeq = syncTargetSeq
        self.lastError = lastError
        self.harnesses = harnesses
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decode(HostInfo.self, forKey: .host)
        activeMode = try c.decodeIfPresent(TransportMode.self, forKey: .activeMode) ?? host.mode
        phase = try c.decodeIfPresent(ConnectionPhase.self, forKey: .phase) ?? .disconnected
        syncLocalSeq = try c.decodeIfPresent(UInt64.self, forKey: .syncLocalSeq) ?? 0
        syncTargetSeq = try c.decodeIfPresent(UInt64.self, forKey: .syncTargetSeq) ?? 0
        lastError = try c.decodeIfPresent(RPCError.self, forKey: .lastError)
        harnesses = try c.decodeIfPresent([HarnessInfo].self, forKey: .harnesses)
    }
}

// MARK: - Entities

public struct Project: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let hostID: String
    public let name: String
    public let rootPath: String
    public let defaultBranch: String
    public let createdAt: Date
    public let updatedAt: Date

    enum CodingKeys: String, CodingKey {
        case id
        case hostID = "host_id"
        case name
        case rootPath = "root_path"
        case defaultBranch = "default_branch"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
    }

    public init(
        id: String,
        hostID: String,
        name: String,
        rootPath: String,
        defaultBranch: String = "main",
        createdAt: Date = Date(),
        updatedAt: Date = Date()
    ) {
        self.id = id
        self.hostID = hostID
        self.name = name
        self.rootPath = rootPath
        self.defaultBranch = defaultBranch
        self.createdAt = createdAt
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        hostID = try c.decodeIfPresent(String.self, forKey: .hostID) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? id
        rootPath = try c.decodeIfPresent(String.self, forKey: .rootPath) ?? ""
        defaultBranch = try c.decodeIfPresent(String.self, forKey: .defaultBranch) ?? "main"
        createdAt = try c.decodeIfPresent(Date.self, forKey: .createdAt) ?? .distantPast
        updatedAt = try c.decodeIfPresent(Date.self, forKey: .updatedAt) ?? .distantPast
    }
}

public struct WorktreeInfo: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let projectID: String
    public let name: String
    public let path: String
    public let branch: String
    public let baseBranch: String?
    public let headCommit: String?
    public let additions: Int
    public let deletions: Int
    public let changedFiles: Int
    public let isMain: Bool
    public let dirty: Bool
    public let updatedAt: Date

    enum CodingKeys: String, CodingKey {
        case id
        case projectID = "project_id"
        case name
        case path
        case branch
        case baseBranch = "base_branch"
        case headCommit = "head_commit"
        case additions
        case deletions
        case changedFiles = "changed_files"
        case isMain = "is_main"
        case dirty
        case updatedAt = "updated_at"
    }

    public init(
        id: String,
        projectID: String,
        name: String,
        path: String,
        branch: String,
        baseBranch: String? = nil,
        headCommit: String? = nil,
        additions: Int = 0,
        deletions: Int = 0,
        changedFiles: Int = 0,
        isMain: Bool = false,
        dirty: Bool = false,
        updatedAt: Date = Date()
    ) {
        self.id = id
        self.projectID = projectID
        self.name = name
        self.path = path
        self.branch = branch
        self.baseBranch = baseBranch
        self.headCommit = headCommit
        self.additions = additions
        self.deletions = deletions
        self.changedFiles = changedFiles
        self.isMain = isMain
        self.dirty = dirty
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        projectID = try c.decodeIfPresent(String.self, forKey: .projectID) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? id
        path = try c.decodeIfPresent(String.self, forKey: .path) ?? ""
        branch = try c.decodeIfPresent(String.self, forKey: .branch) ?? ""
        baseBranch = try c.decodeIfPresent(String.self, forKey: .baseBranch)
        headCommit = try c.decodeIfPresent(String.self, forKey: .headCommit)
        additions = try c.decodeIfPresent(Int.self, forKey: .additions) ?? 0
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions) ?? 0
        changedFiles = try c.decodeIfPresent(Int.self, forKey: .changedFiles) ?? 0
        isMain = try c.decodeIfPresent(Bool.self, forKey: .isMain) ?? false
        dirty = try c.decodeIfPresent(Bool.self, forKey: .dirty) ?? false
        updatedAt = try c.decodeIfPresent(Date.self, forKey: .updatedAt) ?? .distantPast
    }
}

public enum SessionStatus: String, Codable, Sendable, CaseIterable, Equatable, Hashable {
    case idle
    case running
    case waitingApproval = "waiting_approval"
    case error
    case stopped
}

public enum AccessMode: String, Codable, Sendable, CaseIterable, Equatable, Hashable {
    case ask
    case autoEdit = "auto_edit"
    case fullAuto = "full_auto"
    case plan
}

public struct Session: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public var projectID: String
    public var worktreeID: String
    public var hostID: String
    public var parentSessionID: String?
    public var title: String
    public var harness: HarnessKind
    public var model: String?
    public var accessMode: AccessMode
    public var status: SessionStatus
    public var capabilities: Capabilities
    public var lastSeq: UInt64
    public var unreadApprovals: Int
    public var additions: Int
    public var deletions: Int
    public var createdAt: Date
    public var updatedAt: Date

    enum CodingKeys: String, CodingKey {
        case id
        case projectID = "project_id"
        case worktreeID = "worktree_id"
        case hostID = "host_id"
        case parentSessionID = "parent_session_id"
        case title
        case harness
        case model
        case accessMode = "access_mode"
        case status
        case capabilities
        case lastSeq = "last_seq"
        case unreadApprovals = "unread_approvals"
        case additions
        case deletions
        case createdAt = "created_at"
        case updatedAt = "updated_at"
    }

    public init(
        id: String,
        projectID: String = "",
        worktreeID: String = "",
        hostID: String = "",
        parentSessionID: String? = nil,
        title: String,
        harness: HarnessKind = .codex,
        model: String? = nil,
        accessMode: AccessMode = .ask,
        status: SessionStatus = .idle,
        capabilities: Capabilities = .none,
        lastSeq: UInt64 = 0,
        unreadApprovals: Int = 0,
        additions: Int = 0,
        deletions: Int = 0,
        createdAt: Date = Date(),
        updatedAt: Date = Date()
    ) {
        self.id = id
        self.projectID = projectID
        self.worktreeID = worktreeID
        self.hostID = hostID
        self.parentSessionID = parentSessionID
        self.title = title
        self.harness = harness
        self.model = model
        self.accessMode = accessMode
        self.status = status
        self.capabilities = capabilities
        self.lastSeq = lastSeq
        self.unreadApprovals = unreadApprovals
        self.additions = additions
        self.deletions = deletions
        self.createdAt = createdAt
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        projectID = try c.decodeIfPresent(String.self, forKey: .projectID) ?? ""
        worktreeID = try c.decodeIfPresent(String.self, forKey: .worktreeID) ?? ""
        hostID = try c.decodeIfPresent(String.self, forKey: .hostID) ?? ""
        parentSessionID = try c.decodeIfPresent(String.self, forKey: .parentSessionID)
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? id
        harness = try c.decodeIfPresent(HarnessKind.self, forKey: .harness) ?? .codex
        model = try c.decodeIfPresent(String.self, forKey: .model)
        accessMode = try c.decodeIfPresent(AccessMode.self, forKey: .accessMode) ?? .ask
        status = try c.decodeIfPresent(SessionStatus.self, forKey: .status) ?? .idle
        capabilities = try c.decodeIfPresent(Capabilities.self, forKey: .capabilities) ?? .none
        lastSeq = try c.decodeIfPresent(UInt64.self, forKey: .lastSeq) ?? 0
        unreadApprovals = try c.decodeIfPresent(Int.self, forKey: .unreadApprovals) ?? 0
        additions = try c.decodeIfPresent(Int.self, forKey: .additions) ?? 0
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions) ?? 0
        createdAt = try c.decodeIfPresent(Date.self, forKey: .createdAt) ?? .distantPast
        updatedAt = try c.decodeIfPresent(Date.self, forKey: .updatedAt) ?? .distantPast
    }
}

public struct SessionDigest: Codable, Sendable, Equatable, Identifiable {
    public var id: String { sessionID }
    public let sessionID: String
    public var lastSeq: UInt64
    public var status: SessionStatus
    public var title: String
    public var summary: String?
    public var activeTool: String?
    public var pendingApproval: ApprovalRequest?
    public var additions: Int
    public var deletions: Int
    public var updatedAt: Date

    enum CodingKeys: String, CodingKey {
        case sessionID = "session_id"
        case lastSeq = "last_seq"
        case status
        case title
        case summary
        case activeTool = "active_tool"
        case pendingApproval = "pending_approval"
        case additions
        case deletions
        case updatedAt = "updated_at"
    }

    public init(
        sessionID: String,
        lastSeq: UInt64 = 0,
        status: SessionStatus,
        title: String,
        summary: String? = nil,
        activeTool: String? = nil,
        pendingApproval: ApprovalRequest? = nil,
        additions: Int = 0,
        deletions: Int = 0,
        updatedAt: Date = Date()
    ) {
        self.sessionID = sessionID
        self.lastSeq = lastSeq
        self.status = status
        self.title = title
        self.summary = summary
        self.activeTool = activeTool
        self.pendingApproval = pendingApproval
        self.additions = additions
        self.deletions = deletions
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionID = try c.decode(String.self, forKey: .sessionID)
        lastSeq = try c.decodeIfPresent(UInt64.self, forKey: .lastSeq) ?? 0
        status = try c.decodeIfPresent(SessionStatus.self, forKey: .status) ?? .idle
        title = try c.decodeIfPresent(String.self, forKey: .title) ?? sessionID
        summary = try c.decodeIfPresent(String.self, forKey: .summary)
        activeTool = try c.decodeIfPresent(String.self, forKey: .activeTool)
        pendingApproval = try c.decodeIfPresent(ApprovalRequest.self, forKey: .pendingApproval)
        additions = try c.decodeIfPresent(Int.self, forKey: .additions) ?? 0
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions) ?? 0
        updatedAt = try c.decodeIfPresent(Date.self, forKey: .updatedAt) ?? .distantPast
    }
}

public struct ContextAttachment: Codable, Sendable, Equatable, Hashable {
    public let kind: String
    public let path: String?
    public let startLine: Int?
    public let endLine: Int?
    public let content: String?

    enum CodingKeys: String, CodingKey {
        case kind
        case path
        case startLine = "start_line"
        case endLine = "end_line"
        case content
    }

    public init(kind: String, path: String? = nil, startLine: Int? = nil, endLine: Int? = nil, content: String? = nil) {
        self.kind = kind
        self.path = path
        self.startLine = startLine
        self.endLine = endLine
        self.content = content
    }
}

public struct ContextHandoffPacket: Codable, Sendable, Equatable {
    public let sourceSessionID: String
    public let sourceHarness: HarnessKind?
    public let targetHarness: HarnessKind?
    public let mode: String
    public let fromSeq: UInt64
    public let toSeq: UInt64
    public let tokenCap: Int
    public let estimatedTokens: Int
    public let includedItems: Int
    public let omittedItems: Int
    public let originalRequest: String?
    public let changedFiles: [String]
    public let planSteps: [PlanStep]
    public let promptText: String
    public let generatedAt: Date

    enum CodingKeys: String, CodingKey {
        case sourceSessionID = "source_session_id"
        case sourceHarness = "source_harness"
        case targetHarness = "target_harness"
        case mode
        case fromSeq = "from_seq"
        case toSeq = "to_seq"
        case tokenCap = "token_cap"
        case estimatedTokens = "estimated_tokens"
        case includedItems = "included_items"
        case omittedItems = "omitted_items"
        case originalRequest = "original_request"
        case changedFiles = "changed_files"
        case planSteps = "plan_steps"
        case promptText = "prompt_text"
        case generatedAt = "generated_at"
    }

    public init(
        sourceSessionID: String,
        sourceHarness: HarnessKind? = nil,
        targetHarness: HarnessKind? = nil,
        mode: String = "full",
        fromSeq: UInt64 = 0,
        toSeq: UInt64 = 0,
        tokenCap: Int = 0,
        estimatedTokens: Int = 0,
        includedItems: Int = 0,
        omittedItems: Int = 0,
        originalRequest: String? = nil,
        changedFiles: [String] = [],
        planSteps: [PlanStep] = [],
        promptText: String = "",
        generatedAt: Date = Date()
    ) {
        self.sourceSessionID = sourceSessionID
        self.sourceHarness = sourceHarness
        self.targetHarness = targetHarness
        self.mode = mode
        self.fromSeq = fromSeq
        self.toSeq = toSeq
        self.tokenCap = tokenCap
        self.estimatedTokens = estimatedTokens
        self.includedItems = includedItems
        self.omittedItems = omittedItems
        self.originalRequest = originalRequest
        self.changedFiles = changedFiles
        self.planSteps = planSteps
        self.promptText = promptText
        self.generatedAt = generatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sourceSessionID = try c.decodeIfPresent(String.self, forKey: .sourceSessionID) ?? ""
        sourceHarness = try c.decodeIfPresent(HarnessKind.self, forKey: .sourceHarness)
        targetHarness = try c.decodeIfPresent(HarnessKind.self, forKey: .targetHarness)
        mode = try c.decodeIfPresent(String.self, forKey: .mode) ?? ""
        fromSeq = try c.decodeIfPresent(UInt64.self, forKey: .fromSeq) ?? 0
        toSeq = try c.decodeIfPresent(UInt64.self, forKey: .toSeq) ?? 0
        tokenCap = try c.decodeIfPresent(Int.self, forKey: .tokenCap) ?? 0
        estimatedTokens = try c.decodeIfPresent(Int.self, forKey: .estimatedTokens) ?? 0
        includedItems = try c.decodeIfPresent(Int.self, forKey: .includedItems) ?? 0
        omittedItems = try c.decodeIfPresent(Int.self, forKey: .omittedItems) ?? 0
        originalRequest = try c.decodeIfPresent(String.self, forKey: .originalRequest)
        changedFiles = try c.decodeIfPresent([String].self, forKey: .changedFiles) ?? []
        planSteps = try c.decodeIfPresent([PlanStep].self, forKey: .planSteps) ?? []
        promptText = try c.decodeIfPresent(String.self, forKey: .promptText) ?? ""
        generatedAt = try c.decodeIfPresent(Date.self, forKey: .generatedAt) ?? .distantPast
    }
}

public struct MergeBackSessionResult: Codable, Sendable, Equatable {
    public let parentSessionID: String
    public let childSessionID: String
    public let handoff: ContextHandoffPacket
    public let turnID: String?
    public let queuedForNextTurn: Bool

    enum CodingKeys: String, CodingKey {
        case parentSessionID = "parent_session_id"
        case childSessionID = "child_session_id"
        case handoff
        case turnID = "turn_id"
        case queuedForNextTurn = "queued_for_next_turn"
    }

    public init(
        parentSessionID: String,
        childSessionID: String,
        handoff: ContextHandoffPacket,
        turnID: String? = nil,
        queuedForNextTurn: Bool = false
    ) {
        self.parentSessionID = parentSessionID
        self.childSessionID = childSessionID
        self.handoff = handoff
        self.turnID = turnID
        self.queuedForNextTurn = queuedForNextTurn
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        parentSessionID = try c.decodeIfPresent(String.self, forKey: .parentSessionID) ?? ""
        childSessionID = try c.decodeIfPresent(String.self, forKey: .childSessionID) ?? ""
        handoff = try c.decodeIfPresent(ContextHandoffPacket.self, forKey: .handoff)
            ?? ContextHandoffPacket(sourceSessionID: childSessionID)
        turnID = try c.decodeIfPresent(String.self, forKey: .turnID)
        queuedForNextTurn = try c.decodeIfPresent(Bool.self, forKey: .queuedForNextTurn) ?? false
    }
}

public struct MemoryRecord: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let projectID: String
    public let sessionID: String?
    public let scope: String
    public let key: String
    public let content: String
    public let tags: [String]
    public let updatedAt: Date

    enum CodingKeys: String, CodingKey {
        case id
        case projectID = "project_id"
        case sessionID = "session_id"
        case scope
        case key
        case content
        case tags
        case updatedAt = "updated_at"
    }

    public init(
        id: String,
        projectID: String,
        sessionID: String? = nil,
        scope: String,
        key: String,
        content: String,
        tags: [String] = [],
        updatedAt: Date = Date()
    ) {
        self.id = id
        self.projectID = projectID
        self.sessionID = sessionID
        self.scope = scope
        self.key = key
        self.content = content
        self.tags = tags
        self.updatedAt = updatedAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        projectID = try c.decodeIfPresent(String.self, forKey: .projectID) ?? ""
        sessionID = try c.decodeIfPresent(String.self, forKey: .sessionID)
        scope = try c.decodeIfPresent(String.self, forKey: .scope) ?? ""
        key = try c.decodeIfPresent(String.self, forKey: .key) ?? ""
        content = try c.decodeIfPresent(String.self, forKey: .content) ?? ""
        tags = try c.decodeIfPresent([String].self, forKey: .tags) ?? []
        updatedAt = try c.decodeIfPresent(Date.self, forKey: .updatedAt) ?? .distantPast
    }
}

public struct InlineAnnotation: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public let filePath: String
    public let side: String
    public let line: Int
    public let hunkIndex: Int?
    public let comment: String
    public let createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id
        case filePath = "file_path"
        case side
        case line
        case hunkIndex = "hunk_index"
        case comment
        case createdAt = "created_at"
    }
}

// MARK: - Timeline & Events

public enum MessageRole: String, Codable, Sendable, Equatable {
    case user
    case assistant
    case system
}

public struct TimelineMessage: Codable, Sendable, Equatable, Identifiable {
    public let id: String
    public var seq: UInt64
    public var turnID: String?
    public var role: MessageRole
    public var content: String
    public var attachments: [ContextAttachment]?
    public var annotations: [InlineAnnotation]?
    public var steered: Bool?
    public var streaming: Bool?
    public var clientMsgID: String?
    public var timestamp: Date

    enum CodingKeys: String, CodingKey {
        case id
        case seq
        case turnID = "turn_id"
        case role
        case content
        case attachments
        case annotations
        case steered
        case streaming
        case clientMsgID = "client_msg_id"
        case timestamp
    }

    public init(
        id: String,
        seq: UInt64,
        turnID: String? = nil,
        role: MessageRole,
        content: String,
        attachments: [ContextAttachment]? = nil,
        annotations: [InlineAnnotation]? = nil,
        steered: Bool? = nil,
        streaming: Bool? = nil,
        clientMsgID: String? = nil,
        timestamp: Date = Date()
    ) {
        self.id = id
        self.seq = seq
        self.turnID = turnID
        self.role = role
        self.content = content
        self.attachments = attachments
        self.annotations = annotations
        self.steered = steered
        self.streaming = streaming
        self.clientMsgID = clientMsgID
        self.timestamp = timestamp
    }
}

public struct ThoughtBlock: Codable, Sendable, Equatable, Identifiable {
    public var id: String { thoughtID }
    public let thoughtID: String
    public var seq: UInt64
    public var turnID: String?
    public var content: String
    public var durationMs: Int64?
    public var completed: Bool
    public var timestamp: Date

    enum CodingKeys: String, CodingKey {
        case thoughtID = "thought_id"
        case seq
        case turnID = "turn_id"
        case content
        case durationMs = "duration_ms"
        case completed
        case timestamp
    }

    public init(
        thoughtID: String,
        seq: UInt64,
        turnID: String? = nil,
        content: String,
        durationMs: Int64? = nil,
        completed: Bool = false,
        timestamp: Date = Date()
    ) {
        self.thoughtID = thoughtID
        self.seq = seq
        self.turnID = turnID
        self.content = content
        self.durationMs = durationMs
        self.completed = completed
        self.timestamp = timestamp
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        thoughtID = try c.decode(String.self, forKey: .thoughtID)
        seq = try c.decodeIfPresent(UInt64.self, forKey: .seq) ?? 0
        turnID = try c.decodeIfPresent(String.self, forKey: .turnID)
        content = try c.decodeIfPresent(String.self, forKey: .content) ?? ""
        durationMs = try c.decodeIfPresent(Int64.self, forKey: .durationMs)
        completed = try c.decodeIfPresent(Bool.self, forKey: .completed) ?? false
        timestamp = try c.decodeIfPresent(Date.self, forKey: .timestamp) ?? .distantPast
    }
}

public struct WorkLogEntry: Codable, Sendable, Equatable, Identifiable {
    public var id: String { entryID }
    public let entryID: String
    public let kind: String
    public let title: String
    public let summary: String?
    public let filePaths: [String]?
    public let additions: Int?
    public let deletions: Int?
    public let status: String

    enum CodingKeys: String, CodingKey {
        case entryID = "entry_id"
        case kind
        case title
        case summary
        case filePaths = "file_paths"
        case additions
        case deletions
        case status
    }

    public init(
        entryID: String,
        kind: String,
        title: String,
        summary: String? = nil,
        filePaths: [String]? = nil,
        additions: Int? = nil,
        deletions: Int? = nil,
        status: String
    ) {
        self.entryID = entryID
        self.kind = kind
        self.title = title
        self.summary = summary
        self.filePaths = filePaths
        self.additions = additions
        self.deletions = deletions
        self.status = status
    }
}

public struct FileLocation: Codable, Sendable, Equatable, Hashable {
    public let path: String
    public let startLine: Int?
    public let endLine: Int?

    enum CodingKeys: String, CodingKey {
        case path
        case startLine = "start_line"
        case endLine = "end_line"
    }

    public init(path: String, startLine: Int? = nil, endLine: Int? = nil) {
        self.path = path
        self.startLine = startLine
        self.endLine = endLine
    }

    public var formattedReference: String {
        guard let startLine, startLine > 0 else {
            return path
        }
        if let endLine, endLine > startLine {
            return "\(path):L\(startLine)-\(endLine)"
        }
        return "\(path):L\(startLine)"
    }
}

public struct ToolCallState: Codable, Sendable, Equatable, Identifiable {
    public var id: String { toolCallID }
    public let toolCallID: String
    public var seq: UInt64
    public var turnID: String?
    public var name: String
    public var kind: String
    public var input: JSONValue?
    public var output: String?
    public var locations: [FileLocation]?
    public var additions: Int?
    public var deletions: Int?
    public var status: String
    public var timestamp: Date

    enum CodingKeys: String, CodingKey {
        case toolCallID = "tool_call_id"
        case seq
        case turnID = "turn_id"
        case name
        case kind
        case input
        case output
        case locations
        case additions
        case deletions
        case status
        case timestamp
    }

    public init(
        toolCallID: String,
        seq: UInt64,
        turnID: String? = nil,
        name: String,
        kind: String,
        input: JSONValue? = nil,
        output: String? = nil,
        locations: [FileLocation]? = nil,
        additions: Int? = nil,
        deletions: Int? = nil,
        status: String,
        timestamp: Date = Date()
    ) {
        self.toolCallID = toolCallID
        self.seq = seq
        self.turnID = turnID
        self.name = name
        self.kind = kind
        self.input = input
        self.output = output
        self.locations = locations
        self.additions = additions
        self.deletions = deletions
        self.status = status
        self.timestamp = timestamp
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        toolCallID = try c.decode(String.self, forKey: .toolCallID)
        seq = try c.decodeIfPresent(UInt64.self, forKey: .seq) ?? 0
        turnID = try c.decodeIfPresent(String.self, forKey: .turnID)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? "other"
        input = try c.decodeIfPresent(JSONValue.self, forKey: .input)
        output = try c.decodeIfPresent(String.self, forKey: .output)
        locations = try c.decodeIfPresent([FileLocation].self, forKey: .locations)
        additions = try c.decodeIfPresent(Int.self, forKey: .additions)
        deletions = try c.decodeIfPresent(Int.self, forKey: .deletions)
        status = try c.decodeIfPresent(String.self, forKey: .status) ?? "running"
        timestamp = try c.decodeIfPresent(Date.self, forKey: .timestamp) ?? .distantPast
    }
}

public struct OptimisticMessage: Codable, Sendable, Equatable, Identifiable {
    public static let kindTurnStart = "turn.start"
    public static let kindTurnSteer = "turn.steer"

    public var id: String { clientMsgID }
    public let clientMsgID: String
    public let sessionID: String
    public let kind: String
    public let text: String
    public let createdAt: Date
    public var deliveryFailed: Bool

    enum CodingKeys: String, CodingKey {
        case clientMsgID = "client_msg_id"
        case sessionID = "session_id"
        case kind
        case text
        case createdAt = "created_at"
        case deliveryFailed = "delivery_failed"
    }

    public init(
        clientMsgID: String,
        sessionID: String,
        kind: String = OptimisticMessage.kindTurnStart,
        text: String,
        createdAt: Date = Date(),
        deliveryFailed: Bool = false
    ) {
        self.clientMsgID = clientMsgID
        self.sessionID = sessionID
        self.kind = kind
        self.text = text
        self.createdAt = createdAt
        self.deliveryFailed = deliveryFailed
    }
}

public struct TokenUsage: Codable, Sendable, Equatable {
    public let inputTokens: Int64
    public let outputTokens: Int64
    public let reasoningTokens: Int64?
    public let cachedTokens: Int64?

    enum CodingKeys: String, CodingKey {
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case reasoningTokens = "reasoning_tokens"
        case cachedTokens = "cached_tokens"
    }
}

public struct TurnSummary: Codable, Sendable, Equatable {
    public let turnID: String
    public let stopReason: String
    public let durationMs: Int64?
    public let usage: TokenUsage?
    public let completed: Bool

    enum CodingKeys: String, CodingKey {
        case turnID = "turn_id"
        case stopReason = "stop_reason"
        case durationMs = "duration_ms"
        case usage
        case completed
    }
}

public struct DiffFileStat: Codable, Sendable, Equatable, Identifiable {
    public var id: String { path }
    public let path: String
    public let oldPath: String?
    public let status: String
    public let additions: Int
    public let deletions: Int

    enum CodingKeys: String, CodingKey {
        case path
        case oldPath = "old_path"
        case status
        case additions
        case deletions
    }

    public init(
        path: String,
        oldPath: String? = nil,
        status: String = "M",
        additions: Int = 0,
        deletions: Int = 0
    ) {
        self.path = path
        self.oldPath = oldPath
        self.status = status
        self.additions = additions
        self.deletions = deletions
    }
}

public struct DiffUpdatedPayload: Codable, Sendable, Equatable {
    public let worktreeID: String
    public let patch: String
    public let files: [DiffFileStat]?
    public let totalAdditions: Int
    public let totalDeletions: Int

    enum CodingKeys: String, CodingKey {
        case worktreeID = "worktree_id"
        case patch
        case files
        case totalAdditions = "total_additions"
        case totalDeletions = "total_deletions"
    }

    public init(
        worktreeID: String,
        patch: String = "",
        files: [DiffFileStat]? = nil,
        totalAdditions: Int = 0,
        totalDeletions: Int = 0
    ) {
        self.worktreeID = worktreeID
        self.patch = patch
        self.files = files
        self.totalAdditions = totalAdditions
        self.totalDeletions = totalDeletions
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        worktreeID = try c.decodeIfPresent(String.self, forKey: .worktreeID) ?? ""
        patch = try c.decodeIfPresent(String.self, forKey: .patch) ?? ""
        files = try c.decodeIfPresent([DiffFileStat].self, forKey: .files)
        totalAdditions = try c.decodeIfPresent(Int.self, forKey: .totalAdditions) ?? 0
        totalDeletions = try c.decodeIfPresent(Int.self, forKey: .totalDeletions) ?? 0
    }
}

public struct PlanStep: Codable, Sendable, Equatable, Identifiable {
    public var id: String { stepID ?? title }
    public let stepID: String?
    public let title: String
    public let status: String

    enum CodingKeys: String, CodingKey {
        case stepID = "id"
        case title
        case status
    }

    public init(stepID: String? = nil, title: String, status: String = "pending") {
        self.stepID = stepID
        self.title = title
        self.status = status
    }
}

public struct SessionErrorPayload: Codable, Sendable, Equatable {
    public let error: RPCError
    public let recoverable: Bool

    public init(error: RPCError, recoverable: Bool) {
        self.error = error
        self.recoverable = recoverable
    }
}

public struct SessionTimeline: Codable, Sendable, Equatable {
    public let sessionID: String
    public var messages: [TimelineMessage]
    public var thoughts: [ThoughtBlock]
    public var workLog: [WorkLogEntry]
    public var toolCalls: [ToolCallState]
    public var optimistic: [OptimisticMessage]
    public var turns: [String: TurnSummary]?
    public var lastError: SessionErrorPayload?

    enum CodingKeys: String, CodingKey {
        case sessionID = "session_id"
        case messages
        case thoughts
        case workLog = "work_log"
        case toolCalls = "tool_calls"
        case optimistic
        case turns
        case lastError = "last_error"
    }

    public init(
        sessionID: String,
        messages: [TimelineMessage] = [],
        thoughts: [ThoughtBlock] = [],
        workLog: [WorkLogEntry] = [],
        toolCalls: [ToolCallState] = [],
        optimistic: [OptimisticMessage] = [],
        turns: [String: TurnSummary]? = nil,
        lastError: SessionErrorPayload? = nil
    ) {
        self.sessionID = sessionID
        self.messages = messages
        self.thoughts = thoughts
        self.workLog = workLog
        self.toolCalls = toolCalls
        self.optimistic = optimistic
        self.turns = turns
        self.lastError = lastError
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionID = try c.decode(String.self, forKey: .sessionID)
        messages = try c.decodeIfPresent([TimelineMessage].self, forKey: .messages) ?? []
        thoughts = try c.decodeIfPresent([ThoughtBlock].self, forKey: .thoughts) ?? []
        workLog = try c.decodeIfPresent([WorkLogEntry].self, forKey: .workLog) ?? []
        toolCalls = try c.decodeIfPresent([ToolCallState].self, forKey: .toolCalls) ?? []
        optimistic = try c.decodeIfPresent([OptimisticMessage].self, forKey: .optimistic) ?? []
        turns = try c.decodeIfPresent([String: TurnSummary].self, forKey: .turns)
        lastError = try c.decodeIfPresent(SessionErrorPayload.self, forKey: .lastError)
    }
}

// MARK: - Approvals

public enum ApprovalKind: String, Codable, Sendable, Equatable, Hashable {
    case command
    case fileEdit = "file_edit"
    case network
    case mcp
}

public enum ApprovalDecision: String, Codable, Sendable, CaseIterable, Equatable, Hashable {
    case approveOnce = "approve_once"
    case approveSession = "approve_session"
    case deny = "deny"
}

public struct ApprovalRequest: Codable, Sendable, Equatable, Identifiable {
    public var id: String { approvalID }
    public let approvalID: String
    public let sessionID: String
    public let turnID: String?
    public let toolCallID: String?
    public let kind: ApprovalKind
    public let command: String?
    public let cwd: String?
    public let filePath: String?
    public let patch: String?
    public let reasonCode: String?
    public let options: [ApprovalDecision]
    public let createdAt: Date

    enum CodingKeys: String, CodingKey {
        case approvalID = "approval_id"
        case sessionID = "session_id"
        case turnID = "turn_id"
        case toolCallID = "tool_call_id"
        case kind
        case command
        case cwd
        case filePath = "file_path"
        case patch
        case reasonCode = "reason_code"
        case options
        case createdAt = "created_at"
    }

    public init(
        approvalID: String,
        sessionID: String,
        turnID: String? = nil,
        toolCallID: String? = nil,
        kind: ApprovalKind,
        command: String? = nil,
        cwd: String? = nil,
        filePath: String? = nil,
        patch: String? = nil,
        reasonCode: String? = nil,
        options: [ApprovalDecision] = [.approveOnce, .approveSession, .deny],
        createdAt: Date = Date()
    ) {
        self.approvalID = approvalID
        self.sessionID = sessionID
        self.turnID = turnID
        self.toolCallID = toolCallID
        self.kind = kind
        self.command = command
        self.cwd = cwd
        self.filePath = filePath
        self.patch = patch
        self.reasonCode = reasonCode
        self.options = options
        self.createdAt = createdAt
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        approvalID = try c.decode(String.self, forKey: .approvalID)
        sessionID = try c.decodeIfPresent(String.self, forKey: .sessionID) ?? ""
        turnID = try c.decodeIfPresent(String.self, forKey: .turnID)
        toolCallID = try c.decodeIfPresent(String.self, forKey: .toolCallID)
        kind = try c.decodeIfPresent(ApprovalKind.self, forKey: .kind) ?? .command
        command = try c.decodeIfPresent(String.self, forKey: .command)
        cwd = try c.decodeIfPresent(String.self, forKey: .cwd)
        filePath = try c.decodeIfPresent(String.self, forKey: .filePath)
        patch = try c.decodeIfPresent(String.self, forKey: .patch)
        reasonCode = try c.decodeIfPresent(String.self, forKey: .reasonCode)
        options = try c.decodeIfPresent([ApprovalDecision].self, forKey: .options) ?? [.approveOnce, .approveSession, .deny]
        createdAt = try c.decodeIfPresent(Date.self, forKey: .createdAt) ?? .distantPast
    }
}

public struct ApprovalResolution: Codable, Sendable, Equatable {
    public let approvalID: String
    public let sessionID: String
    public let decision: ApprovalDecision
    public let note: String?
    public let resolvedAt: Date

    enum CodingKeys: String, CodingKey {
        case approvalID = "approval_id"
        case sessionID = "session_id"
        case decision
        case note
        case resolvedAt = "resolved_at"
    }
}

// MARK: - Errors & JSON-RPC Envelopes

public struct SkeinErrorCode: RawRepresentable, Codable, Sendable, Equatable, Hashable {
    public let rawValue: String

    public init(rawValue: String) {
        self.rawValue = rawValue
    }

    public static let parseError = SkeinErrorCode(rawValue: "ERR_PARSE_ERROR")
    public static let invalidRequest = SkeinErrorCode(rawValue: "ERR_INVALID_REQUEST")
    public static let methodNotFound = SkeinErrorCode(rawValue: "ERR_METHOD_NOT_FOUND")
    public static let invalidParams = SkeinErrorCode(rawValue: "ERR_INVALID_PARAMS")
    public static let internalError = SkeinErrorCode(rawValue: "ERR_INTERNAL")
    public static let unauthorized = SkeinErrorCode(rawValue: "ERR_UNAUTHORIZED")
    public static let pairingExpired = SkeinErrorCode(rawValue: "ERR_PAIRING_EXPIRED")
    public static let pairingInvalidCode = SkeinErrorCode(rawValue: "ERR_PAIRING_INVALID_CODE")
    public static let certFingerprintMismatch = SkeinErrorCode(rawValue: "ERR_CERT_FINGERPRINT_MISMATCH")
    public static let relayUnreachable = SkeinErrorCode(rawValue: "ERR_RELAY_UNREACHABLE")
    public static let relayRouteNotFound = SkeinErrorCode(rawValue: "ERR_RELAY_ROUTE_NOT_FOUND")
    public static let relayE2EEAuthFailed = SkeinErrorCode(rawValue: "ERR_RELAY_E2EE_AUTH_FAILED")
    public static let projectNotFound = SkeinErrorCode(rawValue: "ERR_PROJECT_NOT_FOUND")
    public static let worktreeNotFound = SkeinErrorCode(rawValue: "ERR_WORKTREE_NOT_FOUND")
    public static let worktreeConflict = SkeinErrorCode(rawValue: "ERR_WORKTREE_CONFLICT")
    public static let worktreeDirty = SkeinErrorCode(rawValue: "ERR_WORKTREE_DIRTY")
    public static let sessionNotFound = SkeinErrorCode(rawValue: "ERR_SESSION_NOT_FOUND")
    public static let sessionBusy = SkeinErrorCode(rawValue: "ERR_SESSION_BUSY")
    public static let harnessUnavailable = SkeinErrorCode(rawValue: "ERR_HARNESS_UNAVAILABLE")
    public static let capabilityUnsupported = SkeinErrorCode(rawValue: "ERR_CAPABILITY_UNSUPPORTED")
    public static let approvalNotFound = SkeinErrorCode(rawValue: "ERR_APPROVAL_NOT_FOUND")
    public static let approvalExpired = SkeinErrorCode(rawValue: "ERR_APPROVAL_EXPIRED")
    public static let antigravityPrintBlocked = SkeinErrorCode(rawValue: "ERR_ANTIGRAVITY_PRINT_BLOCKED")

    public var isSecurityVerificationFailure: Bool {
        self == .certFingerprintMismatch || self == .relayE2EEAuthFailed
    }
}

public struct RPCError: Error, Codable, Sendable, Equatable {
    public let code: Int
    public let errorCode: SkeinErrorCode
    public let message: String
    public let args: [String: JSONValue]?

    enum CodingKeys: String, CodingKey {
        case code
        case errorCode = "error_code"
        case message
        case args
    }

    public init(
        code: Int,
        errorCode: SkeinErrorCode,
        message: String,
        args: [String: JSONValue]? = nil
    ) {
        self.code = code
        self.errorCode = errorCode
        self.message = message
        self.args = args
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        code = try c.decodeIfPresent(Int.self, forKey: .code) ?? -32603
        errorCode = try c.decodeIfPresent(SkeinErrorCode.self, forKey: .errorCode) ?? .internalError
        message = try c.decodeIfPresent(String.self, forKey: .message) ?? ""
        args = try c.decodeIfPresent([String: JSONValue].self, forKey: .args)
    }

    public func argString(_ keys: String...) -> String? {
        guard let args else { return nil }
        for key in keys {
            if let value = args[key] {
                let str = value.displayString
                if !str.isEmpty {
                    return str
                }
            }
        }
        return nil
    }
}

public enum JSONRPCID: Codable, Sendable, Equatable, Hashable {
    case string(String)
    case int(Int64)
    case null

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let intVal = try? container.decode(Int64.self) {
            self = .int(intVal)
        } else if let strVal = try? container.decode(String.self) {
            self = .string(strVal)
        } else {
            throw DecodingError.dataCorruptedError(
                in: container,
                debugDescription: "Invalid JSON-RPC id"
            )
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .string(let s):
            try container.encode(s)
        case .int(let i):
            try container.encode(i)
        case .null:
            try container.encodeNil()
        }
    }
}

public struct JSONRPCErrorEnvelope: Codable, Sendable, Equatable {
    public let jsonrpc: String
    public let id: JSONRPCID
    public let error: RPCError
}

public struct JSONRPCResultEnvelope<Result: Codable & Sendable & Equatable>: Codable, Sendable, Equatable {
    public let jsonrpc: String
    public let id: JSONRPCID
    public let result: Result
}

public struct AuthHandshakeRequest: Codable, Sendable, Equatable {
    public let token: String
    public let clientName: String
    public let clientVersion: String
    public let schemaVersion: String
    public let afterSeq: UInt64?

    enum CodingKeys: String, CodingKey {
        case token
        case clientName = "client_name"
        case clientVersion = "client_version"
        case schemaVersion = "schema_version"
        case afterSeq = "after_seq"
    }
}

public struct AuthHandshakeResponse: Codable, Sendable, Equatable {
    public let hostID: String
    public let hostName: String
    public let daemonVersion: String
    public let schemaVersion: String
    public let currentSeq: UInt64
    public let harnesses: [HarnessInfo]?
    public let zeroTelemetry: Bool

    enum CodingKeys: String, CodingKey {
        case hostID = "host_id"
        case hostName = "host_name"
        case daemonVersion = "daemon_version"
        case schemaVersion = "schema_version"
        case currentSeq = "current_seq"
        case harnesses
        case zeroTelemetry = "zero_telemetry"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostID = try c.decode(String.self, forKey: .hostID)
        hostName = try c.decodeIfPresent(String.self, forKey: .hostName) ?? hostID
        daemonVersion = try c.decodeIfPresent(String.self, forKey: .daemonVersion) ?? ""
        schemaVersion = try c.decodeIfPresent(String.self, forKey: .schemaVersion) ?? SkeinProtocolConstants.schemaVersion
        currentSeq = try c.decodeIfPresent(UInt64.self, forKey: .currentSeq) ?? 0
        harnesses = try c.decodeIfPresent([HarnessInfo].self, forKey: .harnesses)
        zeroTelemetry = try c.decodeIfPresent(Bool.self, forKey: .zeroTelemetry) ?? true
    }
}

// MARK: - Canonical EventEnvelope & Payloads

public struct EventType: RawRepresentable, Codable, Sendable, Equatable, Hashable {
    public let rawValue: String

    public init(rawValue: String) {
        self.rawValue = rawValue
    }

    public static let sessionCreated = EventType(rawValue: "session.created")
    public static let sessionUpdated = EventType(rawValue: "session.updated")
    public static let turnStarted = EventType(rawValue: "turn.started")
    public static let turnSteered = EventType(rawValue: "turn.steered")
    public static let turnCompleted = EventType(rawValue: "turn.completed")
    public static let messageDelta = EventType(rawValue: "message.delta")
    public static let messageCompleted = EventType(rawValue: "message.completed")
    public static let thoughtDelta = EventType(rawValue: "thought.delta")
    public static let workLogEntry = EventType(rawValue: "worklog.entry")
    public static let toolCallStarted = EventType(rawValue: "tool.started")
    public static let toolCallUpdated = EventType(rawValue: "tool.updated")
    public static let diffUpdated = EventType(rawValue: "diff.updated")
    public static let planUpdated = EventType(rawValue: "plan.updated")
    public static let approvalRequested = EventType(rawValue: "approval.requested")
    public static let approvalResolved = EventType(rawValue: "approval.resolved")
    public static let sessionError = EventType(rawValue: "session.error")
}

public struct EventEnvelope: Codable, Sendable, Equatable {
    public let seq: UInt64
    public let sessionSeq: UInt64
    public let sessionID: String
    public let turnID: String?
    public let timestamp: Date
    public let type: EventType
    public let payload: JSONValue

    enum CodingKeys: String, CodingKey {
        case seq
        case sessionSeq = "session_seq"
        case sessionID = "session_id"
        case turnID = "turn_id"
        case timestamp
        case type
        case payload
    }

    public init(
        seq: UInt64,
        sessionSeq: UInt64,
        sessionID: String,
        turnID: String? = nil,
        timestamp: Date = Date(),
        type: EventType,
        payload: JSONValue = .object([:])
    ) {
        self.seq = seq
        self.sessionSeq = sessionSeq
        self.sessionID = sessionID
        self.turnID = turnID
        self.timestamp = timestamp
        self.type = type
        self.payload = payload
    }

    public func decodePayload<T: Decodable>(_ targetType: T.Type, using decoder: JSONDecoder = SkeinJSONDecoder.make()) throws -> T {
        let data = try SkeinJSONEncoder.make().encode(payload)
        return try decoder.decode(targetType, from: data)
    }
}

public struct TurnStartedPayload: Codable, Sendable, Equatable {
    public let turnID: String
    public let prompt: String
    public let attachments: [ContextAttachment]?
    public let clientMsgID: String?

    enum CodingKeys: String, CodingKey {
        case turnID = "turn_id"
        case prompt
        case attachments
        case clientMsgID = "client_msg_id"
    }
}

public struct TurnSteeredPayload: Codable, Sendable, Equatable {
    public let turnID: String
    public let instruction: String
    public let annotations: [InlineAnnotation]?
    public let clientMsgID: String?

    enum CodingKeys: String, CodingKey {
        case turnID = "turn_id"
        case instruction
        case annotations
        case clientMsgID = "client_msg_id"
    }
}

public struct TurnCompletedPayload: Codable, Sendable, Equatable {
    public let turnID: String
    public let stopReason: String
    public let durationMs: Int64?
    public let usage: TokenUsage?

    enum CodingKeys: String, CodingKey {
        case turnID = "turn_id"
        case stopReason = "stop_reason"
        case durationMs = "duration_ms"
        case usage
    }
}

public struct MessageDeltaPayload: Codable, Sendable, Equatable {
    public let messageID: String
    public let role: MessageRole?
    public let delta: String

    enum CodingKeys: String, CodingKey {
        case messageID = "message_id"
        case role
        case delta
    }
}

public struct MessageCompletedPayload: Codable, Sendable, Equatable {
    public let messageID: String
    public let role: MessageRole?
    public let content: String

    enum CodingKeys: String, CodingKey {
        case messageID = "message_id"
        case role
        case content
    }
}

public struct ThoughtDeltaPayload: Codable, Sendable, Equatable {
    public let thoughtID: String
    public let delta: String?
    public let durationMs: Int64?
    public let completed: Bool?

    enum CodingKeys: String, CodingKey {
        case thoughtID = "thought_id"
        case delta
        case durationMs = "duration_ms"
        case completed
    }
}

public struct ToolCallPayload: Codable, Sendable, Equatable {
    public let toolCallID: String
    public let name: String
    public let kind: String
    public let input: JSONValue?
    public let locations: [FileLocation]?
    public let status: String

    enum CodingKeys: String, CodingKey {
        case toolCallID = "tool_call_id"
        case name
        case kind
        case input
        case locations
        case status
    }
}

public struct ToolCallUpdatePayload: Codable, Sendable, Equatable {
    public let toolCallID: String
    public let status: String?
    public let outputDelta: String?
    public let locations: [FileLocation]?
    public let additions: Int?
    public let deletions: Int?

    enum CodingKeys: String, CodingKey {
        case toolCallID = "tool_call_id"
        case status
        case outputDelta = "output_delta"
        case locations
        case additions
        case deletions
    }
}

public struct PlanUpdatedPayload: Codable, Sendable, Equatable {
    public let steps: [PlanStep]
}

// MARK: - Projected StateSnapshot

public struct StateSnapshot: Codable, Sendable, Equatable {
    public var hosts: [HostState]
    public var projects: [Project]
    public var worktrees: [String: [WorktreeInfo]]
    public var sessions: [String: Session]
    public var timelines: [String: SessionTimeline]
    public var diffs: [String: DiffUpdatedPayload]
    public var plans: [String: [PlanStep]]
    public var approvals: [String: [ApprovalRequest]]

    enum CodingKeys: String, CodingKey {
        case hosts
        case projects
        case worktrees
        case sessions
        case timelines
        case diffs
        case plans
        case approvals
    }

    public static let empty = StateSnapshot()

    public init(
        hosts: [HostState] = [],
        projects: [Project] = [],
        worktrees: [String: [WorktreeInfo]] = [:],
        sessions: [String: Session] = [:],
        timelines: [String: SessionTimeline] = [:],
        diffs: [String: DiffUpdatedPayload] = [:],
        plans: [String: [PlanStep]] = [:],
        approvals: [String: [ApprovalRequest]] = [:]
    ) {
        self.hosts = hosts
        self.projects = projects
        self.worktrees = worktrees
        self.sessions = sessions
        self.timelines = timelines
        self.diffs = diffs
        self.plans = plans
        self.approvals = approvals
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hosts = try c.decodeIfPresent([HostState].self, forKey: .hosts) ?? []
        projects = try c.decodeIfPresent([Project].self, forKey: .projects) ?? []
        worktrees = try c.decodeIfPresent([String: [WorktreeInfo]].self, forKey: .worktrees) ?? [:]
        sessions = try c.decodeIfPresent([String: Session].self, forKey: .sessions) ?? [:]
        timelines = try c.decodeIfPresent([String: SessionTimeline].self, forKey: .timelines) ?? [:]
        diffs = try c.decodeIfPresent([String: DiffUpdatedPayload].self, forKey: .diffs) ?? [:]
        plans = try c.decodeIfPresent([String: [PlanStep]].self, forKey: .plans) ?? [:]
        approvals = try c.decodeIfPresent([String: [ApprovalRequest]].self, forKey: .approvals) ?? [:]
    }

    public var allApprovals: [ApprovalRequest] {
        approvals.values
            .flatMap { $0 }
            .sorted { lhs, rhs in
                if lhs.createdAt == rhs.createdAt {
                    return lhs.approvalID < rhs.approvalID
                }
                return lhs.createdAt < rhs.createdAt
            }
    }

    public func hostState(for hostID: String) -> HostState? {
        hosts.first { $0.host.id == hostID }
    }

    public func derivedDigests() -> [SessionDigest] {
        sessions.values.map { session in
            let timeline = timelines[session.id]
            let activeTool = timeline?.toolCalls.last(where: { $0.status == "running" || $0.status == "pending" })?.name
            let summary = timeline?.messages.last(where: { $0.role == .assistant && !$0.content.isEmpty })?.content
            let pending = approvals[session.id]?.sorted { $0.createdAt < $1.createdAt }.first
            return SessionDigest(
                sessionID: session.id,
                lastSeq: session.lastSeq,
                status: session.status,
                title: session.title,
                summary: summary,
                activeTool: activeTool,
                pendingApproval: pending,
                additions: session.additions,
                deletions: session.deletions,
                updatedAt: session.updatedAt
            )
        }
        .sorted { lhs, rhs in
            if lhs.updatedAt == rhs.updatedAt {
                return lhs.sessionID < rhs.sessionID
            }
            return lhs.updatedAt > rhs.updatedAt
        }
    }

    public mutating func apply(envelope: EventEnvelope, hostID: String) {
        let sid = envelope.sessionID.trimmingCharacters(in: .whitespacesAndNewlines)

        switch envelope.type {
        case .sessionCreated, .sessionUpdated:
            if var sess = try? envelope.decodePayload(Session.self) {
                if sess.hostID.isEmpty { sess.hostID = hostID }
                if envelope.seq > sess.lastSeq { sess.lastSeq = envelope.seq }
                sessions[sess.id] = sess
                if timelines[sess.id] == nil {
                    timelines[sess.id] = SessionTimeline(sessionID: sess.id)
                }
            }

        case .turnStarted:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(TurnStartedPayload.self) else { return }
            let turnID = payload.turnID.isEmpty ? (envelope.turnID ?? "") : payload.turnID
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            if let cmsg = payload.clientMsgID, !cmsg.isEmpty {
                tl.optimistic.removeAll { $0.clientMsgID == cmsg }
            }
            tl.messages.append(
                TimelineMessage(
                    id: "turn-\(turnID)-\(envelope.seq)",
                    seq: envelope.seq,
                    turnID: turnID,
                    role: .user,
                    content: payload.prompt,
                    attachments: payload.attachments,
                    clientMsgID: payload.clientMsgID,
                    timestamp: envelope.timestamp
                )
            )
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp) { $0.status = .running }

        case .turnSteered:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(TurnSteeredPayload.self) else { return }
            let turnID = payload.turnID.isEmpty ? (envelope.turnID ?? "") : payload.turnID
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            if let cmsg = payload.clientMsgID, !cmsg.isEmpty {
                tl.optimistic.removeAll { $0.clientMsgID == cmsg }
            }
            tl.messages.append(
                TimelineMessage(
                    id: "steer-\(turnID)-\(envelope.seq)",
                    seq: envelope.seq,
                    turnID: turnID,
                    role: .user,
                    content: payload.instruction,
                    annotations: payload.annotations,
                    steered: true,
                    clientMsgID: payload.clientMsgID,
                    timestamp: envelope.timestamp
                )
            )
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp)

        case .turnCompleted:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(TurnCompletedPayload.self) else { return }
            let turnID = payload.turnID.isEmpty ? (envelope.turnID ?? "") : payload.turnID
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            for idx in tl.messages.indices where (turnID.isEmpty || tl.messages[idx].turnID == turnID) && tl.messages[idx].streaming == true {
                tl.messages[idx].streaming = false
            }
            for idx in tl.thoughts.indices where (turnID.isEmpty || tl.thoughts[idx].turnID == turnID) && !tl.thoughts[idx].completed {
                tl.thoughts[idx].completed = true
            }
            if !turnID.isEmpty {
                var turns = tl.turns ?? [:]
                turns[turnID] = TurnSummary(
                    turnID: turnID,
                    stopReason: payload.stopReason,
                    durationMs: payload.durationMs,
                    usage: payload.usage,
                    completed: true
                )
                tl.turns = turns
            }
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp) { session in
                session.status = (payload.stopReason == "error") ? .error : .idle
            }

        case .messageDelta:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(MessageDeltaPayload.self) else { return }
            let msgID = payload.messageID.isEmpty ? "msg-\(envelope.turnID ?? String(envelope.seq))" : payload.messageID
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            if let idx = tl.messages.firstIndex(where: { $0.id == msgID }) {
                tl.messages[idx].content += payload.delta
                tl.messages[idx].streaming = true
            } else {
                tl.messages.append(
                    TimelineMessage(
                        id: msgID,
                        seq: envelope.seq,
                        turnID: envelope.turnID,
                        role: payload.role ?? .assistant,
                        content: payload.delta,
                        streaming: true,
                        timestamp: envelope.timestamp
                    )
                )
            }
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp)

        case .messageCompleted:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(MessageCompletedPayload.self) else { return }
            let msgID = payload.messageID.isEmpty ? "msg-\(envelope.seq)" : payload.messageID
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            if let idx = tl.messages.firstIndex(where: { $0.id == msgID }) {
                if !payload.content.isEmpty {
                    tl.messages[idx].content = payload.content
                }
                tl.messages[idx].streaming = false
            } else {
                tl.messages.append(
                    TimelineMessage(
                        id: msgID,
                        seq: envelope.seq,
                        turnID: envelope.turnID,
                        role: payload.role ?? .assistant,
                        content: payload.content,
                        streaming: false,
                        timestamp: envelope.timestamp
                    )
                )
            }
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp)

        case .thoughtDelta:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(ThoughtDeltaPayload.self) else { return }
            let thoughtID = payload.thoughtID.isEmpty ? "th-\(envelope.turnID ?? String(envelope.seq))" : payload.thoughtID
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            if let idx = tl.thoughts.firstIndex(where: { $0.thoughtID == thoughtID }) {
                tl.thoughts[idx].content += payload.delta ?? ""
                if let duration = payload.durationMs, duration > 0 {
                    tl.thoughts[idx].durationMs = duration
                }
                if payload.completed == true {
                    tl.thoughts[idx].completed = true
                }
            } else {
                tl.thoughts.append(
                    ThoughtBlock(
                        thoughtID: thoughtID,
                        seq: envelope.seq,
                        turnID: envelope.turnID,
                        content: payload.delta ?? "",
                        durationMs: payload.durationMs,
                        completed: payload.completed ?? false,
                        timestamp: envelope.timestamp
                    )
                )
            }
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp)

        case .workLogEntry:
            guard !sid.isEmpty, let entry = try? envelope.decodePayload(WorkLogEntry.self) else { return }
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            if !entry.entryID.isEmpty, let idx = tl.workLog.firstIndex(where: { $0.entryID == entry.entryID }) {
                tl.workLog[idx] = entry
            } else {
                tl.workLog.append(entry)
            }
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp)

        case .toolCallStarted:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(ToolCallPayload.self) else { return }
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            let state = ToolCallState(
                toolCallID: payload.toolCallID,
                seq: envelope.seq,
                turnID: envelope.turnID,
                name: payload.name,
                kind: payload.kind,
                input: payload.input,
                locations: payload.locations,
                status: payload.status,
                timestamp: envelope.timestamp
            )
            if let idx = tl.toolCalls.firstIndex(where: { !$0.toolCallID.isEmpty && $0.toolCallID == payload.toolCallID }) {
                tl.toolCalls[idx] = state
            } else {
                tl.toolCalls.append(state)
            }
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp)

        case .toolCallUpdated:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(ToolCallUpdatePayload.self) else { return }
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            if let idx = tl.toolCalls.firstIndex(where: { !$0.toolCallID.isEmpty && $0.toolCallID == payload.toolCallID }) {
                tl.toolCalls[idx].output = (tl.toolCalls[idx].output ?? "") + (payload.outputDelta ?? "")
                if let status = payload.status, !status.isEmpty {
                    tl.toolCalls[idx].status = status
                }
                if let locations = payload.locations, !locations.isEmpty {
                    tl.toolCalls[idx].locations = locations
                }
                if let additions = payload.additions, additions != 0 {
                    tl.toolCalls[idx].additions = additions
                }
                if let deletions = payload.deletions, deletions != 0 {
                    tl.toolCalls[idx].deletions = deletions
                }
            } else {
                tl.toolCalls.append(
                    ToolCallState(
                        toolCallID: payload.toolCallID,
                        seq: envelope.seq,
                        turnID: envelope.turnID,
                        name: payload.toolCallID,
                        kind: "other",
                        output: payload.outputDelta,
                        locations: payload.locations,
                        additions: payload.additions,
                        deletions: payload.deletions,
                        status: payload.status ?? "running",
                        timestamp: envelope.timestamp
                    )
                )
            }
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp)

        case .diffUpdated:
            guard let payload = try? envelope.decodePayload(DiffUpdatedPayload.self) else { return }
            let key = sid.isEmpty ? payload.worktreeID : sid
            if !key.isEmpty {
                diffs[key] = payload
            }
            if !sid.isEmpty {
                touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp) { session in
                    session.additions = payload.totalAdditions
                    session.deletions = payload.totalDeletions
                }
            }

        case .planUpdated:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(PlanUpdatedPayload.self) else { return }
            plans[sid] = payload.steps
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp)

        case .approvalRequested:
            guard var req = try? envelope.decodePayload(ApprovalRequest.self) else { return }
            let targetSID = req.sessionID.isEmpty ? sid : req.sessionID
            guard !targetSID.isEmpty else { return }
            if req.sessionID.isEmpty {
                req = ApprovalRequest(
                    approvalID: req.approvalID,
                    sessionID: targetSID,
                    turnID: req.turnID,
                    toolCallID: req.toolCallID,
                    kind: req.kind,
                    command: req.command,
                    cwd: req.cwd,
                    filePath: req.filePath,
                    patch: req.patch,
                    reasonCode: req.reasonCode,
                    options: req.options,
                    createdAt: req.createdAt
                )
            }
            var list = approvals[targetSID] ?? []
            if let idx = list.firstIndex(where: { $0.approvalID == req.approvalID }) {
                list[idx] = req
            } else {
                list.append(req)
            }
            approvals[targetSID] = list
            touchSession(targetSID, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp) { session in
                session.status = .waitingApproval
                session.unreadApprovals = list.count
            }

        case .approvalResolved:
            guard let res = try? envelope.decodePayload(ApprovalResolution.self) else { return }
            let targetSID = res.sessionID.isEmpty ? sid : res.sessionID
            if !targetSID.isEmpty, var list = approvals[targetSID] {
                list.removeAll { $0.approvalID == res.approvalID }
                if list.isEmpty {
                    approvals.removeValue(forKey: targetSID)
                } else {
                    approvals[targetSID] = list
                }
                let remaining = list.count
                touchSession(targetSID, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp) { session in
                    session.unreadApprovals = remaining
                    if remaining == 0 && session.status == .waitingApproval {
                        session.status = .running
                    }
                }
            }

        case .sessionError:
            guard !sid.isEmpty, let payload = try? envelope.decodePayload(SessionErrorPayload.self) else { return }
            var tl = timelines[sid] ?? SessionTimeline(sessionID: sid)
            tl.lastError = payload
            timelines[sid] = tl
            touchSession(sid, hostID: hostID, seq: envelope.seq, timestamp: envelope.timestamp) { session in
                if !payload.recoverable {
                    session.status = .error
                }
            }

        default:
            break
        }
    }

    private mutating func touchSession(
        _ sessionID: String,
        hostID: String,
        seq: UInt64,
        timestamp: Date,
        mutate: ((inout Session) -> Void)? = nil
    ) {
        var session = sessions[sessionID] ?? Session(
            id: sessionID,
            hostID: hostID,
            title: sessionID,
            status: .idle,
            createdAt: timestamp,
            updatedAt: timestamp
        )
        if session.hostID.isEmpty {
            session.hostID = hostID
        }
        if seq > session.lastSeq {
            session.lastSeq = seq
        }
        if timestamp > session.updatedAt {
            session.updatedAt = timestamp
        }
        mutate?(&session)
        sessions[sessionID] = session
    }
}
