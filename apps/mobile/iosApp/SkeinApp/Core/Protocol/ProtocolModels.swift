import Foundation

// MARK: - Tolerant JSON Decoding Helpers

public extension KeyedDecodingContainer {
    func decodeString(_ key: Key, default defaultValue: String = "") -> String {
        if let value = try? decodeIfPresent(String.self, forKey: key) {
            return value
        }
        return defaultValue
    }

    func decodeOptionalString(_ key: Key) -> String? {
        try? decodeIfPresent(String.self, forKey: key)
    }

    func decodeInt(_ key: Key, default defaultValue: Int = 0) -> Int {
        if let value = try? decodeIfPresent(Int.self, forKey: key) {
            return value
        }
        if let value = try? decodeIfPresent(Int64.self, forKey: key) {
            return Int(clamping: value)
        }
        if let value = try? decodeIfPresent(Double.self, forKey: key) {
            if value.isFinite, value < Double(Int.max), value >= Double(Int.min) {
                return Int(value)
            }
            return defaultValue
        }
        return defaultValue
    }

    func decodeInt64(_ key: Key, default defaultValue: Int64 = 0) -> Int64 {
        if let value = try? decodeIfPresent(Int64.self, forKey: key) {
            return value
        }
        if let value = try? decodeIfPresent(Int.self, forKey: key) {
            return Int64(value)
        }
        if let value = try? decodeIfPresent(Double.self, forKey: key) {
            if value.isFinite, value < Double(Int64.max), value >= Double(Int64.min) {
                return Int64(value)
            }
            return defaultValue
        }
        return defaultValue
    }

    func decodeDouble(_ key: Key, default defaultValue: Double = 0) -> Double {
        if let value = try? decodeIfPresent(Double.self, forKey: key) {
            return value
        }
        if let value = try? decodeIfPresent(Int64.self, forKey: key) {
            return Double(value)
        }
        return defaultValue
    }

    func decodeOptionalDouble(_ key: Key) -> Double? {
        try? decodeIfPresent(Double.self, forKey: key)
    }

    func decodeBool(_ key: Key, default defaultValue: Bool = false) -> Bool {
        if let value = try? decodeIfPresent(Bool.self, forKey: key) {
            return value
        }
        return defaultValue
    }

    func decodeOptionalBool(_ key: Key) -> Bool? {
        try? decodeIfPresent(Bool.self, forKey: key)
    }

    func decodeArray<T: Decodable>(_ key: Key, as type: [T].Type = [T].self) -> [T] {
        (try? decodeIfPresent([T].self, forKey: key)) ?? []
    }

    func decodeOptionalArray<T: Decodable>(_ key: Key, as type: [T].Type = [T].self) -> [T]? {
        try? decodeIfPresent([T].self, forKey: key)
    }

    func decodeDict<V: Decodable>(_ key: Key, as type: [String: V].Type = [String: V].self) -> [String: V] {
        if let raw = try? decodeIfPresent([String: V?].self, forKey: key) {
            var out: [String: V] = [:]
            out.reserveCapacity(raw.count)
            for (k, v) in raw {
                if let unwrapped = v {
                    out[k] = unwrapped
                }
            }
            return out
        }
        return [:]
    }

    func decodeListDict<T: Decodable>(_ key: Key, as type: [String: [T]].Type = [String: [T]].self) -> [String: [T]] {
        if let raw = try? decodeIfPresent([String: [T?]?].self, forKey: key) {
            var out: [String: [T]] = [:]
            out.reserveCapacity(raw.count)
            for (k, list) in raw {
                out[k] = list?.compactMap { $0 } ?? []
            }
            return out
        }
        return [:]
    }

    func decodeStringMatrix(_ key: Key) -> [[String]] {
        if let raw = try? decodeIfPresent([[String?]?].self, forKey: key) {
            return raw.map { row in row?.map { $0 ?? "" } ?? [] }
        }
        return []
    }
}

// MARK: - Lossless Dynamic JSON Value

public enum JSONValue: Codable, Sendable, Equatable {
    case string(String)
    case number(Double)
    case int64(Int64)
    case bool(Bool)
    case object([String: JSONValue])
    case array([JSONValue])
    case null

    public var stringValue: String? {
        switch self {
        case .string(let s): return s
        case .int64(let i): return String(i)
        case .number(let n):
            if n.isFinite, n.rounded() == n, n < Double(Int64.max), n >= Double(Int64.min) {
                return String(Int64(n))
            }
            return String(n)
        case .bool(let b): return b ? "true" : "false"
        default: return nil
        }
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let b = try? container.decode(Bool.self) {
            self = .bool(b)
        } else if let i = try? container.decode(Int64.self) {
            self = .int64(i)
        } else if let n = try? container.decode(Double.self) {
            self = .number(n)
        } else if let s = try? container.decode(String.self) {
            self = .string(s)
        } else if let arr = try? container.decode([JSONValue].self) {
            self = .array(arr)
        } else if let obj = try? container.decode([String: JSONValue].self) {
            self = .object(obj)
        } else {
            self = .null
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .string(let s): try container.encode(s)
        case .number(let n): try container.encode(n)
        case .int64(let i): try container.encode(i)
        case .bool(let b): try container.encode(b)
        case .object(let o): try container.encode(o)
        case .array(let a): try container.encode(a)
        case .null: try container.encodeNil()
        }
    }

    public func toJSONString() -> String {
        guard let data = try? JSONEncoder().encode(self),
              let str = String(data: data, encoding: .utf8) else {
            return "{}"
        }
        return str
    }
}

// MARK: - Protocol Constants

public enum ProtocolConstants: Sendable {
    public static let schemaVersion = "v1"
    public static let jsonRpcVersion = "2.0"

    // Transport modes
    public static let transportLocal = "local"
    public static let transportSsh = "ssh"
    public static let transportWss = "wss"
    public static let transportRelay = "relay"

    // Workspace kinds
    public static let workspaceKindGit = "git"
    public static let workspaceKindFolder = "folder"

    // Artifact categories
    public static let artifactCategorySpreadsheet = "spreadsheet"
    public static let artifactCategoryDocument = "document"
    public static let artifactCategoryPresentation = "presentation"
    public static let artifactCategoryPdf = "pdf"
    public static let artifactCategoryImage = "image"
    public static let artifactCategoryData = "data"
    public static let artifactCategoryCode = "code"
    public static let artifactCategoryOther = "other"

    // Connection phases
    public static let phaseDisconnected = "disconnected"
    public static let phaseConnectingLocal = "connecting_local"
    public static let phaseConnectingSsh = "connecting_ssh"
    public static let phaseConnectingWss = "connecting_wss"
    public static let phaseFallbackRelay = "fallback_relay"
    public static let phaseSyncingSeq = "syncing_seq"
    public static let phaseLive = "live"

    // Session statuses
    public static let sessionIdle = "idle"
    public static let sessionRunning = "running"
    public static let sessionWaitingApproval = "waiting_approval"
    public static let sessionError = "error"
    public static let sessionStopped = "stopped"

    // Delivery modes
    public static let deliveryAuto = "auto"
    public static let deliverySteer = "steer"
    public static let deliveryQueue = "queue"
    public static let deliveryInterrupt = "interrupt"

    // Access modes
    public static let accessAsk = "ask"
    public static let accessAutoEdit = "auto_edit"
    public static let accessFullAuto = "full_auto"
    public static let accessPlan = "plan"

    // Harnesses
    public static let harnessOpencode = "opencode"
    public static let harnessAgy = "agy"
    public static let harnessCodex = "codex"
    public static let harnessOmp = "omp"
    public static let harnessDroid = "droid"
    public static let harnessPty = "pty"

    // Approval decisions
    public static let decisionApproveOnce = "approve_once"
    public static let decisionApproveSession = "approve_session"
    public static let decisionDeny = "deny"
    public static let decisionAnswer = "answer"

    // Approval kinds
    public static let approvalCommand = "command"
    public static let approvalFileEdit = "file_edit"
    public static let approvalNetwork = "network"
    public static let approvalMcp = "mcp"
    public static let approvalQuestion = "question"

    // 9 Approval risk boundaries
    public static let boundaryWorkspaceWrite = "workspace_write"
    public static let boundaryOutsideWorkspace = "outside_workspace"
    public static let boundaryNetwork = "network"
    public static let boundarySecrets = "secrets"
    public static let boundaryDestructiveGit = "destructive_git"
    public static let boundaryCommand = "command"
    public static let boundaryPeerWake = "peer_wake"
    public static let boundaryPeerSpawn = "peer_spawn"
    public static let boundaryQuestion = "question"

    // Peer collaboration policies & ambient modes
    public static let peerPolicyOff = "off"
    public static let peerPolicyAmbientRead = "ambient_read"
    public static let peerPolicyAskOnWake = "ask_on_wake"
    public static let peerPolicyAutoCollaborate = "auto_collaborate"
    public static let peerAmbientOff = "off"
    public static let peerAmbientDelta = "delta"

    // Peer message kinds
    public static let peerMsgInfo = "info"
    public static let peerMsgQuestion = "question"
    public static let peerMsgAnswer = "answer"
    public static let peerMsgAlert = "alert"
    public static let peerMsgHandoff = "handoff"
    public static let peerMsgClaim = "claim"
    public static let peerMsgSpawn = "spawn"

    // Diff ordering, importance & line kinds
    public static let diffOrderSmart = "smart"
    public static let diffOrderAlpha = "alpha"
    public static let diffImportanceCore = "core"
    public static let diffImportanceSupporting = "supporting"
    public static let diffImportanceMuted = "muted"
    public static let diffLineContext = "context"
    public static let diffLineAdd = "add"
    public static let diffLineDel = "del"
    public static let diffLineNoNewline = "no_newline"

    // Plan step statuses
    public static let planPending = "pending"
    public static let planInProgress = "in_progress"
    public static let planDone = "done"
    public static let planSkipped = "skipped"
    public static let planFailed = "failed"

    // Roles
    public static let roleUser = "user"
    public static let roleAssistant = "assistant"
    public static let roleSystem = "system"

    // Optimistic kinds
    public static let optimisticTurnStart = "turn.start"
    public static let optimisticTurnSteer = "turn.steer"

    // ContextAttachment kinds
    public static let attachmentFile = "file"
    public static let attachmentSession = "session"
    public static let contextAttachmentRole = "role"

    // Activity categories & access
    public static let activityCategoryCommand = "command"
    public static let activityCategoryEdit = "edit"
    public static let activityCategoryTool = "tool"
    public static let activityCategorySubagent = "subagent"

    public static let activityAccessRead = "read"
    public static let activityAccessWrite = "write"
    public static let activityAccessExecute = "execute"
    public static let activityAccessSubagent = "subagent"

    // Approval decision markers
    public static let approvalDecisionAllowedOnce = "allowed_once"
    public static let approvalDecisionAllowedSession = "allowed_session"
    public static let approvalDecisionDenied = "denied"

    // Subagent collaboration kinds & phases
    public static let collabKindAssignment = "assignment"
    public static let collabKindFollowup = "followup"

    public static let collabPhasePending = "pending"
    public static let collabPhaseDispatched = "dispatched"
    public static let collabPhaseWorking = "working"
    public static let collabPhaseReported = "reported"
    public static let collabPhaseFailed = "failed"

    // Timeline render item kinds
    public static let timelineKindUser = "user"
    public static let timelineKindAssistantTurn = "assistant_turn"
    public static let timelineKindSystem = "system"
    public static let timelineKindPeer = "peer"
    public static let timelineKindOptimistic = "optimistic"
    public static let timelineKindSessionError = "session_error"

    public static let attentionReasonApproval = "approval"
    public static let attentionReasonError = "error"

    // Sidebar group modes & sort orders
    public static let sidebarGroupKindPinned = "pinned"
    public static let sidebarGroupProjects = "projects"
    public static let sidebarGroupAttention = "attention"
    public static let sidebarGroupStatus = "status"
    public static let sidebarGroupHost = "host"
    public static let sidebarGroupHarness = "harness"
    public static let sidebarGroupRecent = "recent"

    public static let sidebarSortUpdated = "updated"
    public static let sidebarSortCreated = "created"

    public static let sidebarStatusNeedsYou = "needs_you"
    public static let sidebarStatusWorking = "working"
    public static let sidebarStatusSettled = "settled"

    // Merge validation
    public static let mergeStrategySquash = "squash"
    public static let mergeStrategyRebaseFf = "rebase_ff"
    public static let mergeErrNone = ""
    public static let mergeErrEmpty = "empty"
    public static let mergeErrBareMergeTitle = "bare_merge_title"

    // Live activity phases & statuses
    public static let liveStatusWaitingApproval = "waiting_approval"
    public static let liveStatusRunning = "running"
    public static let liveStatusIdle = "idle"
    public static let liveStatusError = "error"

    public static let livePhaseRunning = "running"
    public static let livePhaseWaitingApproval = "waiting_for_approval"
    public static let livePhaseWaitingInput = "waiting_for_input"
    public static let livePhaseCompleted = "completed"
    public static let livePhaseFailed = "failed"

    // Remote push platforms, envs & events
    public static let pushPlatformApns = "apns"
    public static let pushPlatformFcm = "fcm"
    public static let pushEnvProduction = "production"
    public static let pushEnvSandbox = "sandbox"
    public static let pushEventApproval = "approval"
    public static let pushEventInput = "input"
    public static let pushEventDone = "done"
    public static let pushEventError = "error"
    public static let pushEventPeerAlert = "peer_alert"

    // Model roles
    public static let roleBuiltinDefault = "default"
    public static let roleBuiltinTask = "task"
    public static let roleBuiltinReview = "review"
    public static let roleBuiltinPlan = "plan"
    public static let roleLegacyFast = "fast"

    public static let roleUnavailableNotConfigured = "not_configured"
    public static let roleUnavailableHarnessUnavailable = "harness_unavailable"
    public static let roleUnavailableModelNotFound = "model_not_found"
    public static let roleUnavailableEffortUnsupported = "effort_unsupported"

    public static let maxRoleNameLen = 32
    public static let maxRoleWhenRunes = 160
    public static let maxRoleFallbacks = 4
    public static let maxCustomRoles = 32

    // Usage ranges & cost sources
    public static let usageRangeToday = "today"
    public static let usageRange7d = "7d"
    public static let usageRange30d = "30d"
    public static let usageRangeAll = "all"

    public static let usageCostSourceReported = "reported"
    public static let usageCostSourceEstimated = "estimated"
    public static let usageCostSourceMixed = "mixed"
    public static let usageCostSourceUnknown = "unknown"

    public static let usagePricingSourceOnline = "online"
    public static let usagePricingSourceCache = "cache"
    public static let usagePricingSourceBuiltin = "builtin"

    // Quota statuses & windows
    public static let quotaStatusReady = "ready"
    public static let quotaStatusLoading = "loading"
    public static let quotaStatusStale = "stale"
    public static let quotaStatusAuthRequired = "auth_required"
    public static let quotaStatusUnsupported = "unsupported"
    public static let quotaStatusUnavailable = "unavailable"
    public static let quotaStatusError = "error"

    public static let quotaWindowOk = "ok"
    public static let quotaWindowWarning = "warning"
    public static let quotaWindowExhausted = "exhausted"
    public static let quotaWindowResetPending = "reset_pending"
    public static let quotaWindowUnknown = "unknown"

    public static let quotaSourceCodexRpc = "codex_rpc"
    public static let quotaSourceCodexLive = "codex_live"
    public static let quotaSourceAgyCli = "agy_cli"
    public static let quotaSourceOmpCli = "omp_cli"
    public static let quotaSourceDroidLimits = "droid_limits"
    public static let quotaSourceNone = "none"

    public static let quotaWindowKind5h = "5h"
    public static let quotaWindowKindWeekly = "weekly"
    public static let quotaWindowKindMonthly = "monthly"
    public static let quotaWindowKindSpend = "spend"
    public static let quotaWindowKindCustom = "custom"

    // Harness upgrade phases
    public static let harnessUpgradePhaseIdle = "idle"
    public static let harnessUpgradePhaseChecking = "checking"
    public static let harnessUpgradePhaseUpgrading = "upgrading"
    public static let harnessUpgradePhaseSucceeded = "succeeded"
    public static let harnessUpgradePhaseUpToDate = "up_to_date"
    public static let harnessUpgradePhaseFailed = "failed"
    public static let harnessUpgradePhaseCancelled = "cancelled"
    public static let harnessUpgradePhaseUnsupported = "unsupported"

    public static let harnessCheckUnknown = "unknown"
    public static let harnessCheckUpdateAvailable = "update_available"
    public static let harnessCheckUpToDate = "up_to_date"
    public static let harnessCheckUnsupported = "unsupported"
    public static let harnessCheckError = "error"

    // App update phases & targets
    public static let updateTargetAndroid = "android"
    public static let updateTargetIos = "ios"
    public static let updateSourceDaemon = "daemon"
    public static let updateSourceExternalManifest = "external_manifest"
    public static let updatePhaseIdle = "idle"
    public static let updatePhaseDownloading = "downloading"
    public static let updatePhaseVerifying = "verifying"
    public static let updatePhaseReady = "ready"
    public static let updatePhaseCancelled = "cancelled"
    public static let updatePhaseFailed = "failed"

    // Error codes
    public static let errParseError = "ERR_PARSE_ERROR"
    public static let errInvalidRequest = "ERR_INVALID_REQUEST"
    public static let errMethodNotFound = "ERR_METHOD_NOT_FOUND"
    public static let errInvalidParams = "ERR_INVALID_PARAMS"
    public static let errInternal = "ERR_INTERNAL"
    public static let errUnauthorized = "ERR_UNAUTHORIZED"
    public static let errPairingExpired = "ERR_PAIRING_EXPIRED"
    public static let errPairingInvalidCode = "ERR_PAIRING_INVALID_CODE"
    public static let errCertFingerprintMismatch = "ERR_CERT_FINGERPRINT_MISMATCH"
    public static let errRelayUnreachable = "ERR_RELAY_UNREACHABLE"
    public static let errRelayRouteNotFound = "ERR_RELAY_ROUTE_NOT_FOUND"
    public static let errRelayE2eeAuthFailed = "ERR_RELAY_E2EE_AUTH_FAILED"
    public static let errProjectNotFound = "ERR_PROJECT_NOT_FOUND"
    public static let errWorktreeNotFound = "ERR_WORKTREE_NOT_FOUND"
    public static let errWorktreeConflict = "ERR_WORKTREE_CONFLICT"
    public static let errWorktreeDirty = "ERR_WORKTREE_DIRTY"
    public static let errSessionNotFound = "ERR_SESSION_NOT_FOUND"
    public static let errSessionBusy = "ERR_SESSION_BUSY"
    public static let errHarnessUnavailable = "ERR_HARNESS_UNAVAILABLE"
    public static let errCapabilityUnsupported = "ERR_CAPABILITY_UNSUPPORTED"
    public static let errApprovalNotFound = "ERR_APPROVAL_NOT_FOUND"
    public static let errApprovalExpired = "ERR_APPROVAL_EXPIRED"
    public static let errAntigravityPrintBlocked = "ERR_ANTIGRAVITY_PRINT_BLOCKED"
    public static let errPeerDisabled = "ERR_PEER_DISABLED"
    public static let errPeerHopLimitExceeded = "ERR_PEER_HOP_LIMIT_EXCEEDED"
    public static let errPeerRateLimited = "ERR_PEER_RATE_LIMITED"
    public static let errPeerScopeDenied = "ERR_PEER_SCOPE_DENIED"
    public static let errPeerTargetNotWorking = "ERR_PEER_TARGET_NOT_WORKING"
    public static let errQuotaExhausted = "ERR_QUOTA_EXHAUSTED"
    public static let errUpdateNotAvailable = "ERR_UPDATE_NOT_AVAILABLE"
    public static let errUpdateChecksumMismatch = "ERR_UPDATE_CHECKSUM_MISMATCH"
    public static let errUpdateInvalidManifest = "ERR_UPDATE_INVALID_MANIFEST"
    public static let errHarnessUpgradeInProgress = "ERR_HARNESS_UPGRADE_IN_PROGRESS"
    public static let errHarnessUpgradeBusySessions = "ERR_HARNESS_UPGRADE_BUSY_SESSIONS"
    public static let errHarnessUpgradeUnsupported = "ERR_HARNESS_UPGRADE_UNSUPPORTED"
    public static let errHarnessUpgradeFailed = "ERR_HARNESS_UPGRADE_FAILED"

    // Uppercase ERR_* aliases matching ProtocolModels.kt naming
    public static let ERR_UNAUTHORIZED = errUnauthorized
    public static let ERR_PAIRING_EXPIRED = errPairingExpired
    public static let ERR_PAIRING_INVALID_CODE = errPairingInvalidCode
    public static let ERR_CERT_FINGERPRINT_MISMATCH = errCertFingerprintMismatch
    public static let ERR_RELAY_UNREACHABLE = errRelayUnreachable
    public static let ERR_RELAY_ROUTE_NOT_FOUND = errRelayRouteNotFound
    public static let ERR_RELAY_E2EE_AUTH_FAILED = errRelayE2eeAuthFailed
    public static let ERR_PROJECT_NOT_FOUND = errProjectNotFound
    public static let ERR_WORKTREE_NOT_FOUND = errWorktreeNotFound
    public static let ERR_WORKTREE_CONFLICT = errWorktreeConflict
    public static let ERR_WORKTREE_DIRTY = errWorktreeDirty
    public static let ERR_SESSION_NOT_FOUND = errSessionNotFound
    public static let ERR_SESSION_BUSY = errSessionBusy
    public static let ERR_HARNESS_UNAVAILABLE = errHarnessUnavailable
    public static let ERR_CAPABILITY_UNSUPPORTED = errCapabilityUnsupported
    public static let ERR_APPROVAL_EXPIRED = errApprovalExpired
    public static let ERR_APPROVAL_NOT_FOUND = errApprovalNotFound
    public static let ERR_ANTIGRAVITY_PRINT_BLOCKED = errAntigravityPrintBlocked
    public static let ERR_PEER_DISABLED = errPeerDisabled
    public static let ERR_PEER_HOP_LIMIT_EXCEEDED = errPeerHopLimitExceeded
    public static let ERR_PEER_RATE_LIMITED = errPeerRateLimited
    public static let ERR_PEER_SCOPE_DENIED = errPeerScopeDenied
    public static let ERR_PEER_TARGET_NOT_WORKING = errPeerTargetNotWorking
    public static let ERR_QUOTA_EXHAUSTED = errQuotaExhausted
    public static let ERR_UPDATE_NOT_AVAILABLE = errUpdateNotAvailable
    public static let ERR_UPDATE_CHECKSUM_MISMATCH = errUpdateChecksumMismatch
    public static let ERR_UPDATE_INVALID_MANIFEST = errUpdateInvalidManifest
    public static let ERR_HARNESS_UPGRADE_IN_PROGRESS = errHarnessUpgradeInProgress
    public static let ERR_HARNESS_UPGRADE_BUSY_SESSIONS = errHarnessUpgradeBusySessions
    public static let ERR_HARNESS_UPGRADE_UNSUPPORTED = errHarnessUpgradeUnsupported
    public static let ERR_HARNESS_UPGRADE_FAILED = errHarnessUpgradeFailed
    public static let ERR_METHOD_NOT_FOUND = errMethodNotFound
}

// MARK: - Pairing & Host DTOs

public struct RelayEndpoint: Codable, Sendable, Equatable {
    public var relayUrl: String
    public var routeId: String
    public var hostPublicKeyX25519: String

    public init(relayUrl: String = "", routeId: String = "", hostPublicKeyX25519: String = "") {
        self.relayUrl = relayUrl
        self.routeId = routeId
        self.hostPublicKeyX25519 = hostPublicKeyX25519
    }

    private enum CodingKeys: String, CodingKey {
        case relayUrl = "relay_url"
        case routeId = "route_id"
        case hostPublicKeyX25519 = "host_public_key_x25519"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        relayUrl = c.decodeString(.relayUrl)
        routeId = c.decodeString(.routeId)
        hostPublicKeyX25519 = c.decodeString(.hostPublicKeyX25519)
    }
}

public struct PairingBundle: Codable, Sendable, Equatable {
    public var schemaVersion: String
    public var hostName: String
    public var wssUrl: String
    public var wssCandidates: [String]
    public var certFingerprintSha256: String
    public var relay: RelayEndpoint?
    public var oneTimeCode: String
    public var expiresAt: String

    public var hasDirectWss: Bool { !wssUrl.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    public var hasRelayFallback: Bool {
        guard let relay else { return false }
        return !relay.relayUrl.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
            !relay.routeId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    public init(
        schemaVersion: String = ProtocolConstants.schemaVersion,
        hostName: String = "",
        wssUrl: String = "",
        wssCandidates: [String] = [],
        certFingerprintSha256: String = "",
        relay: RelayEndpoint? = nil,
        oneTimeCode: String = "",
        expiresAt: String = ""
    ) {
        self.schemaVersion = schemaVersion
        self.hostName = hostName
        self.wssUrl = wssUrl
        self.wssCandidates = wssCandidates
        self.certFingerprintSha256 = certFingerprintSha256
        self.relay = relay
        self.oneTimeCode = oneTimeCode
        self.expiresAt = expiresAt
    }

    private enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case hostName = "host_name"
        case wssUrl = "wss_url"
        case wssCandidates = "wss_candidates"
        case certFingerprintSha256 = "cert_fingerprint_sha256"
        case relay
        case oneTimeCode = "one_time_code"
        case expiresAt = "expires_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        schemaVersion = c.decodeString(.schemaVersion, default: ProtocolConstants.schemaVersion)
        hostName = c.decodeString(.hostName)
        wssUrl = c.decodeString(.wssUrl)
        wssCandidates = c.decodeArray(.wssCandidates)
        certFingerprintSha256 = c.decodeString(.certFingerprintSha256)
        relay = try? c.decodeIfPresent(RelayEndpoint.self, forKey: .relay)
        oneTimeCode = c.decodeString(.oneTimeCode)
        expiresAt = c.decodeString(.expiresAt)
    }
}

public struct PairedClient: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var clientName: String
    public var clientPlatform: String
    public var issuedAt: String
    public var lastSeenAt: String
    public var revoked: Bool

    public init(
        id: String = "",
        clientName: String = "",
        clientPlatform: String = "",
        issuedAt: String = "",
        lastSeenAt: String = "",
        revoked: Bool = false
    ) {
        self.id = id
        self.clientName = clientName
        self.clientPlatform = clientPlatform
        self.issuedAt = issuedAt
        self.lastSeenAt = lastSeenAt
        self.revoked = revoked
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case clientName = "client_name"
        case clientPlatform = "client_platform"
        case issuedAt = "issued_at"
        case lastSeenAt = "last_seen_at"
        case revoked
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        clientName = c.decodeString(.clientName)
        clientPlatform = c.decodeString(.clientPlatform)
        issuedAt = c.decodeString(.issuedAt)
        lastSeenAt = c.decodeString(.lastSeenAt)
        revoked = c.decodeBool(.revoked)
    }
}

public struct PairingPreviewDto: Codable, Sendable, Equatable {
    public var hostName: String
    public var wssUrl: String
    public var certFingerprintSha256: String
    public var hasDirectWSS: Bool
    public var hasRelayFallback: Bool
    public var relayUrl: String
    public var relayRouteId: String
    public var oneTimeCode: String
    public var expiresAtUnixMs: Int64
    public var expired: Bool

    public init(
        hostName: String = "",
        wssUrl: String = "",
        certFingerprintSha256: String = "",
        hasDirectWSS: Bool = false,
        hasRelayFallback: Bool = false,
        relayUrl: String = "",
        relayRouteId: String = "",
        oneTimeCode: String = "",
        expiresAtUnixMs: Int64 = 0,
        expired: Bool = false
    ) {
        self.hostName = hostName
        self.wssUrl = wssUrl
        self.certFingerprintSha256 = certFingerprintSha256
        self.hasDirectWSS = hasDirectWSS
        self.hasRelayFallback = hasRelayFallback
        self.relayUrl = relayUrl
        self.relayRouteId = relayRouteId
        self.oneTimeCode = oneTimeCode
        self.expiresAtUnixMs = expiresAtUnixMs
        self.expired = expired
    }

    private enum CodingKeys: String, CodingKey {
        case hostName = "host_name"
        case wssUrl = "wss_url"
        case certFingerprintSha256 = "cert_fingerprint_sha256"
        case hasDirectWSS = "has_direct_wss"
        case hasRelayFallback = "has_relay_fallback"
        case relayUrl = "relay_url"
        case relayRouteId = "relay_route_id"
        case oneTimeCode = "one_time_code"
        case expiresAtUnixMs = "expires_at_unix_ms"
        case expired
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostName = c.decodeString(.hostName)
        wssUrl = c.decodeString(.wssUrl)
        certFingerprintSha256 = c.decodeString(.certFingerprintSha256)
        hasDirectWSS = (try? c.decodeIfPresent(Bool.self, forKey: .hasDirectWSS)) ?? false
        hasRelayFallback = (try? c.decodeIfPresent(Bool.self, forKey: .hasRelayFallback)) ?? false
        relayUrl = c.decodeString(.relayUrl)
        relayRouteId = c.decodeString(.relayRouteId)
        oneTimeCode = c.decodeString(.oneTimeCode)
        expiresAtUnixMs = c.decodeInt64(.expiresAtUnixMs)
        expired = (try? c.decodeIfPresent(Bool.self, forKey: .expired)) ?? false
    }
}

public struct HostInfo: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var name: String
    public var mode: String
    public var address: String
    public var addressCandidates: [String]
    public var relayUrl: String
    public var relayRouteId: String
    public var certFingerprintSha256: String
    public var hostPublicKeyX25519: String
    public var connected: Bool
    public var daemonVersion: String
    public var zeroTelemetry: Bool

    public init(
        id: String = "",
        name: String = "",
        mode: String = ProtocolConstants.transportWss,
        address: String = "",
        addressCandidates: [String] = [],
        relayUrl: String = "",
        relayRouteId: String = "",
        certFingerprintSha256: String = "",
        hostPublicKeyX25519: String = "",
        connected: Bool = false,
        daemonVersion: String = "",
        zeroTelemetry: Bool = true
    ) {
        self.id = id
        self.name = name
        self.mode = mode
        self.address = address
        self.addressCandidates = addressCandidates
        self.relayUrl = relayUrl
        self.relayRouteId = relayRouteId
        self.certFingerprintSha256 = certFingerprintSha256
        self.hostPublicKeyX25519 = hostPublicKeyX25519
        self.connected = connected
        self.daemonVersion = daemonVersion
        self.zeroTelemetry = zeroTelemetry
    }

    private enum CodingKeys: String, CodingKey {
        case id, name, mode, address
        case addressCandidates = "address_candidates"
        case relayUrl = "relay_url"
        case relayRouteId = "relay_route_id"
        case certFingerprintSha256 = "cert_fingerprint_sha256"
        case hostPublicKeyX25519 = "host_public_key_x25519"
        case connected
        case daemonVersion = "daemon_version"
        case zeroTelemetry = "zero_telemetry"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        name = c.decodeString(.name)
        mode = c.decodeString(.mode, default: ProtocolConstants.transportWss)
        address = c.decodeString(.address)
        addressCandidates = c.decodeArray(.addressCandidates)
        relayUrl = c.decodeString(.relayUrl)
        relayRouteId = c.decodeString(.relayRouteId)
        certFingerprintSha256 = c.decodeString(.certFingerprintSha256)
        hostPublicKeyX25519 = c.decodeString(.hostPublicKeyX25519)
        connected = c.decodeBool(.connected)
        daemonVersion = c.decodeString(.daemonVersion)
        zeroTelemetry = c.decodeBool(.zeroTelemetry, default: true)
    }
}

public struct Capabilities: Codable, Sendable, Equatable {
    public var canSteer: Bool
    public var canResume: Bool
    public var supportsThinking: Bool
    public var supportsApprovals: Bool
    public var supportsModelSwitch: Bool
    public var supportsCancel: Bool
    public var canFork: Bool

    public init(
        canSteer: Bool = false,
        canResume: Bool = false,
        supportsThinking: Bool = false,
        supportsApprovals: Bool = false,
        supportsModelSwitch: Bool = false,
        supportsCancel: Bool = false,
        canFork: Bool = false
    ) {
        self.canSteer = canSteer
        self.canResume = canResume
        self.supportsThinking = supportsThinking
        self.supportsApprovals = supportsApprovals
        self.supportsModelSwitch = supportsModelSwitch
        self.supportsCancel = supportsCancel
        self.canFork = canFork
    }

    private enum CodingKeys: String, CodingKey {
        case canSteer = "can_steer"
        case canResume = "can_resume"
        case supportsThinking = "supports_thinking"
        case supportsApprovals = "supports_approvals"
        case supportsModelSwitch = "supports_model_switch"
        case supportsCancel = "supports_cancel"
        case canFork = "can_fork"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        canSteer = c.decodeBool(.canSteer)
        canResume = c.decodeBool(.canResume)
        supportsThinking = c.decodeBool(.supportsThinking)
        supportsApprovals = c.decodeBool(.supportsApprovals)
        supportsModelSwitch = c.decodeBool(.supportsModelSwitch)
        supportsCancel = c.decodeBool(.supportsCancel)
        canFork = c.decodeBool(.canFork)
    }
}

public struct ModelInfo: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var displayName: String
    public var reasoningEffort: String
    public var isDefault: Bool
    public var provider: String
    public var efforts: [String]
    public var contextWindow: Int64

    public init(
        id: String = "",
        displayName: String = "",
        reasoningEffort: String = "",
        isDefault: Bool = false,
        provider: String = "",
        efforts: [String] = [],
        contextWindow: Int64 = 0
    ) {
        self.id = id
        self.displayName = displayName
        self.reasoningEffort = reasoningEffort
        self.isDefault = isDefault
        self.provider = provider
        self.efforts = efforts
        self.contextWindow = contextWindow
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case displayName = "display_name"
        case reasoningEffort = "reasoning_effort"
        case isDefault = "default"
        case provider, efforts
        case contextWindow = "context_window"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        displayName = c.decodeString(.displayName)
        reasoningEffort = c.decodeString(.reasoningEffort)
        isDefault = c.decodeBool(.isDefault)
        provider = c.decodeString(.provider)
        efforts = c.decodeArray(.efforts)
        contextWindow = c.decodeInt64(.contextWindow)
    }
}

public struct HarnessInfo: Codable, Sendable, Equatable, Identifiable {
    public var id: String { kind }
    public var kind: String
    public var displayName: String
    public var available: Bool
    public var version: String
    public var binaryPath: String
    public var capabilities: Capabilities
    public var models: [ModelInfo]
    public var catalogStatus: String
    public var catalogError: String
    public var modelsFetchedAt: String
    public var shortLabel: String
    public var brand: String
    public var order: Int
    public var supportsQuotas: Bool
    public var supportsUpgrade: Bool
    public var supportsUpgradeCheck: Bool

    public init(
        kind: String = "",
        displayName: String = "",
        available: Bool = false,
        version: String = "",
        binaryPath: String = "",
        capabilities: Capabilities = Capabilities(),
        models: [ModelInfo] = [],
        catalogStatus: String = "",
        catalogError: String = "",
        modelsFetchedAt: String = "",
        shortLabel: String = "",
        brand: String = "",
        order: Int = 0,
        supportsQuotas: Bool = false,
        supportsUpgrade: Bool = false,
        supportsUpgradeCheck: Bool = false
    ) {
        self.kind = kind
        self.displayName = displayName
        self.available = available
        self.version = version
        self.binaryPath = binaryPath
        self.capabilities = capabilities
        self.models = models
        self.catalogStatus = catalogStatus
        self.catalogError = catalogError
        self.modelsFetchedAt = modelsFetchedAt
        self.shortLabel = shortLabel
        self.brand = brand
        self.order = order
        self.supportsQuotas = supportsQuotas
        self.supportsUpgrade = supportsUpgrade
        self.supportsUpgradeCheck = supportsUpgradeCheck
    }

    private enum CodingKeys: String, CodingKey {
        case kind
        case displayName = "display_name"
        case available, version
        case binaryPath = "binary_path"
        case capabilities, models
        case catalogStatus = "catalog_status"
        case catalogError = "catalog_error"
        case modelsFetchedAt = "models_fetched_at"
        case shortLabel = "short_label"
        case brand, order
        case supportsQuotas = "supports_quotas"
        case supportsUpgrade = "supports_upgrade"
        case supportsUpgradeCheck = "supports_upgrade_check"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = c.decodeString(.kind)
        displayName = c.decodeString(.displayName)
        available = c.decodeBool(.available)
        version = c.decodeString(.version)
        binaryPath = c.decodeString(.binaryPath)
        capabilities = (try? c.decodeIfPresent(Capabilities.self, forKey: .capabilities)) ?? Capabilities()
        models = c.decodeArray(.models)
        catalogStatus = c.decodeString(.catalogStatus)
        catalogError = c.decodeString(.catalogError)
        modelsFetchedAt = c.decodeString(.modelsFetchedAt)
        shortLabel = c.decodeString(.shortLabel)
        brand = c.decodeString(.brand)
        order = c.decodeInt(.order)
        supportsQuotas = c.decodeBool(.supportsQuotas)
        supportsUpgrade = c.decodeBool(.supportsUpgrade)
        supportsUpgradeCheck = c.decodeBool(.supportsUpgradeCheck)
    }
}

public struct HarnessUpgradeState: Codable, Sendable, Equatable, Identifiable {
    public var id: String { kind }
    public var kind: String
    public var phase: String
    public var checkStatus: String
    public var supportsCheck: Bool
    public var supportsUpgrade: Bool
    public var method: String
    public var commandPreview: String
    public var currentVersion: String
    public var latestVersion: String
    public var previousVersion: String
    public var activeSessions: Int
    public var outputTail: String
    public var errorCode: String
    public var errorMessage: String
    public var checkedAt: String?
    public var startedAt: String?
    public var finishedAt: String?
    public var updatedAt: String

    public var isActive: Bool {
        phase == ProtocolConstants.harnessUpgradePhaseChecking ||
            phase == ProtocolConstants.harnessUpgradePhaseUpgrading
    }

    public var hasUpdateAvailable: Bool {
        checkStatus == ProtocolConstants.harnessCheckUpdateAvailable
    }

    public init(
        kind: String = "",
        phase: String = ProtocolConstants.harnessUpgradePhaseIdle,
        checkStatus: String = ProtocolConstants.harnessCheckUnknown,
        supportsCheck: Bool = false,
        supportsUpgrade: Bool = false,
        method: String = "",
        commandPreview: String = "",
        currentVersion: String = "",
        latestVersion: String = "",
        previousVersion: String = "",
        activeSessions: Int = 0,
        outputTail: String = "",
        errorCode: String = "",
        errorMessage: String = "",
        checkedAt: String? = nil,
        startedAt: String? = nil,
        finishedAt: String? = nil,
        updatedAt: String = ""
    ) {
        self.kind = kind
        self.phase = phase
        self.checkStatus = checkStatus
        self.supportsCheck = supportsCheck
        self.supportsUpgrade = supportsUpgrade
        self.method = method
        self.commandPreview = commandPreview
        self.currentVersion = currentVersion
        self.latestVersion = latestVersion
        self.previousVersion = previousVersion
        self.activeSessions = activeSessions
        self.outputTail = outputTail
        self.errorCode = errorCode
        self.errorMessage = errorMessage
        self.checkedAt = checkedAt
        self.startedAt = startedAt
        self.finishedAt = finishedAt
        self.updatedAt = updatedAt
    }

    private enum CodingKeys: String, CodingKey {
        case kind, phase
        case checkStatus = "check_status"
        case supportsCheck = "supports_check"
        case supportsUpgrade = "supports_upgrade"
        case method
        case commandPreview = "command_preview"
        case currentVersion = "current_version"
        case latestVersion = "latest_version"
        case previousVersion = "previous_version"
        case activeSessions = "active_sessions"
        case outputTail = "output_tail"
        case errorCode = "error_code"
        case errorMessage = "error_message"
        case checkedAt = "checked_at"
        case startedAt = "started_at"
        case finishedAt = "finished_at"
        case updatedAt = "updated_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = c.decodeString(.kind)
        phase = c.decodeString(.phase, default: ProtocolConstants.harnessUpgradePhaseIdle)
        checkStatus = c.decodeString(.checkStatus, default: ProtocolConstants.harnessCheckUnknown)
        supportsCheck = c.decodeBool(.supportsCheck)
        supportsUpgrade = c.decodeBool(.supportsUpgrade)
        method = c.decodeString(.method)
        commandPreview = c.decodeString(.commandPreview)
        currentVersion = c.decodeString(.currentVersion)
        latestVersion = c.decodeString(.latestVersion)
        previousVersion = c.decodeString(.previousVersion)
        activeSessions = c.decodeInt(.activeSessions)
        outputTail = c.decodeString(.outputTail)
        errorCode = c.decodeString(.errorCode)
        errorMessage = c.decodeString(.errorMessage)
        checkedAt = c.decodeOptionalString(.checkedAt)
        startedAt = c.decodeOptionalString(.startedAt)
        finishedAt = c.decodeOptionalString(.finishedAt)
        updatedAt = c.decodeString(.updatedAt)
    }
}

public struct HarnessUpgradeResult: Codable, Sendable, Equatable {
    public var hostId: String
    public var states: [HarnessUpgradeState]
    public var updatedAt: String

    public init(hostId: String = "", states: [HarnessUpgradeState] = [], updatedAt: String = "") {
        self.hostId = hostId
        self.states = states
        self.updatedAt = updatedAt
    }

    private enum CodingKeys: String, CodingKey {
        case hostId = "host_id"
        case states
        case updatedAt = "updated_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostId = c.decodeString(.hostId)
        states = c.decodeArray(.states)
        updatedAt = c.decodeString(.updatedAt)
    }
}

public struct RPCError: Codable, Sendable, Equatable, Error {
    public var code: Int
    public var errorCode: String
    public var message: String
    public var args: [String: JSONValue]

    public func argString(_ key: String) -> String {
        args[key]?.stringValue ?? ""
    }

    public init(code: Int = 0, errorCode: String = "", message: String = "", args: [String: JSONValue] = [:]) {
        self.code = code
        self.errorCode = errorCode
        self.message = message
        self.args = args
    }

    private enum CodingKeys: String, CodingKey {
        case code
        case errorCode = "error_code"
        case message, args
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        code = c.decodeInt(.code)
        errorCode = c.decodeString(.errorCode)
        message = c.decodeString(.message)
        args = c.decodeDict(.args)
    }
}

public struct HostState: Codable, Sendable, Equatable, Identifiable {
    public var id: String { host.id }
    public var host: HostInfo
    public var activeMode: String
    public var phase: String
    public var hydrating: Bool
    public var syncLocalSeq: Int64
    public var syncTargetSeq: Int64
    public var lastError: RPCError?
    public var harnesses: [HarnessInfo]
    public var harnessUpgrades: [HarnessUpgradeState]
    public var roles: [ResolvedModelRole]
    public var usageQuotas: UsageQuotasResult?
    public var hostedUpdates: [AppUpdateRelease]
    public var updatesDir: String
    public var updatesUrl: String

    public var effectiveMode: String { activeMode.isEmpty ? host.mode : activeMode }
    public var isLive: Bool { phase == ProtocolConstants.phaseLive }
    public var isSyncing: Bool { phase == ProtocolConstants.phaseSyncingSeq }
    public var syncProgressPercent: Int? {
        calculateSyncProgressPercent(localSeq: syncLocalSeq, targetSeq: syncTargetSeq)
    }
    public var syncProgressFraction: Double? {
        guard syncTargetSeq > 0 else { return nil }
        return min(max(Double(syncLocalSeq) / Double(syncTargetSeq), 0.0), 1.0)
    }
    public var isConnecting: Bool {
        phase == ProtocolConstants.phaseConnectingLocal ||
            phase == ProtocolConstants.phaseConnectingSsh ||
            phase == ProtocolConstants.phaseConnectingWss ||
            phase == ProtocolConstants.phaseFallbackRelay
    }
    public var isConnectingOrSyncing: Bool { isConnecting || isSyncing }

    public init(
        host: HostInfo = HostInfo(),
        activeMode: String = "",
        phase: String = ProtocolConstants.phaseDisconnected,
        hydrating: Bool = false,
        syncLocalSeq: Int64 = 0,
        syncTargetSeq: Int64 = 0,
        lastError: RPCError? = nil,
        harnesses: [HarnessInfo] = [],
        harnessUpgrades: [HarnessUpgradeState] = [],
        roles: [ResolvedModelRole] = [],
        usageQuotas: UsageQuotasResult? = nil,
        hostedUpdates: [AppUpdateRelease] = [],
        updatesDir: String = "",
        updatesUrl: String = ""
    ) {
        self.host = host
        self.activeMode = activeMode
        self.phase = phase
        self.hydrating = hydrating
        self.syncLocalSeq = syncLocalSeq
        self.syncTargetSeq = syncTargetSeq
        self.lastError = lastError
        self.harnesses = harnesses
        self.harnessUpgrades = harnessUpgrades
        self.roles = roles
        self.usageQuotas = usageQuotas
        self.hostedUpdates = hostedUpdates
        self.updatesDir = updatesDir
        self.updatesUrl = updatesUrl
    }

    private enum CodingKeys: String, CodingKey {
        case host
        case activeMode = "active_mode"
        case phase, hydrating
        case syncLocalSeq = "sync_local_seq"
        case syncTargetSeq = "sync_target_seq"
        case lastError = "last_error"
        case harnesses
        case harnessUpgrades = "harness_upgrades"
        case roles
        case usageQuotas = "usage_quotas"
        case hostedUpdates = "hosted_updates"
        case updatesDir = "updates_dir"
        case updatesUrl = "updates_url"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = (try? c.decodeIfPresent(HostInfo.self, forKey: .host)) ?? HostInfo()
        activeMode = c.decodeString(.activeMode)
        phase = c.decodeString(.phase, default: ProtocolConstants.phaseDisconnected)
        hydrating = c.decodeBool(.hydrating)
        syncLocalSeq = c.decodeInt64(.syncLocalSeq)
        syncTargetSeq = c.decodeInt64(.syncTargetSeq)
        lastError = try? c.decodeIfPresent(RPCError.self, forKey: .lastError)
        harnesses = c.decodeArray(.harnesses)
        harnessUpgrades = c.decodeArray(.harnessUpgrades)
        roles = c.decodeArray(.roles)
        usageQuotas = try? c.decodeIfPresent(UsageQuotasResult.self, forKey: .usageQuotas)
        hostedUpdates = c.decodeArray(.hostedUpdates)
        updatesDir = c.decodeString(.updatesDir)
        updatesUrl = c.decodeString(.updatesUrl)
    }
}

// MARK: - Model Roles

public struct ModelRoleTarget: Codable, Sendable, Equatable {
    public var harness: String
    public var model: String
    public var effort: String

    public init(harness: String = "", model: String = "", effort: String = "") {
        self.harness = harness
        self.model = model
        self.effort = effort
    }

    public func normalized() -> ModelRoleTarget {
        ModelRoleTarget(
            harness: harness.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
            model: model.trimmingCharacters(in: .whitespacesAndNewlines),
            effort: effort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        )
    }

    public var isEmpty: Bool {
        harness.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
            model.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private enum CodingKeys: String, CodingKey {
        case harness, model, effort
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        harness = c.decodeString(.harness)
        model = c.decodeString(.model)
        effort = c.decodeString(.effort)
    }
}

public struct ModelRoleConfig: Codable, Sendable, Equatable {
    public var harness: String
    public var model: String
    public var effort: String
    public var accessMode: String
    public var whenHint: String
    public var ephemeral: Bool?
    public var fallback: [ModelRoleTarget]

    public init(
        harness: String = "",
        model: String = "",
        effort: String = "",
        accessMode: String = "",
        whenHint: String = "",
        ephemeral: Bool? = nil,
        fallback: [ModelRoleTarget] = []
    ) {
        self.harness = harness
        self.model = model
        self.effort = effort
        self.accessMode = accessMode
        self.whenHint = whenHint
        self.ephemeral = ephemeral
        self.fallback = fallback
    }

    private enum CodingKeys: String, CodingKey {
        case harness, model, effort
        case accessMode = "access_mode"
        case whenHint = "when"
        case ephemeral, fallback
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        harness = c.decodeString(.harness)
        model = c.decodeString(.model)
        effort = c.decodeString(.effort)
        accessMode = c.decodeString(.accessMode)
        whenHint = c.decodeString(.whenHint)
        ephemeral = c.decodeOptionalBool(.ephemeral)
        fallback = c.decodeArray(.fallback)
    }
}

public struct ResolvedModelRole: Codable, Sendable, Equatable, Identifiable {
    public var id: String { name }
    public var name: String
    public var builtin: Bool
    public var configured: Bool
    public var target: ModelRoleTarget
    public var fallback: [ModelRoleTarget]
    public var effectiveTarget: ModelRoleTarget
    public var fallbackUsed: Bool
    public var available: Bool
    public var unavailableReason: String
    public var accessMode: String
    public var whenHint: String
    public var ephemeral: Bool

    public init(
        name: String = "",
        builtin: Bool = false,
        configured: Bool = false,
        target: ModelRoleTarget = ModelRoleTarget(),
        fallback: [ModelRoleTarget] = [],
        effectiveTarget: ModelRoleTarget = ModelRoleTarget(),
        fallbackUsed: Bool = false,
        available: Bool = false,
        unavailableReason: String = "",
        accessMode: String = "",
        whenHint: String = "",
        ephemeral: Bool = false
    ) {
        self.name = name
        self.builtin = builtin
        self.configured = configured
        self.target = target
        self.fallback = fallback
        self.effectiveTarget = effectiveTarget
        self.fallbackUsed = fallbackUsed
        self.available = available
        self.unavailableReason = unavailableReason
        self.accessMode = accessMode
        self.whenHint = whenHint
        self.ephemeral = ephemeral
    }

    private enum CodingKeys: String, CodingKey {
        case name, builtin, configured, target, fallback
        case effectiveTarget = "effective_target"
        case fallbackUsed = "fallback_used"
        case available
        case unavailableReason = "unavailable_reason"
        case accessMode = "access_mode"
        case whenHint = "when"
        case ephemeral
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = c.decodeString(.name)
        builtin = c.decodeBool(.builtin)
        configured = c.decodeBool(.configured)
        target = (try? c.decodeIfPresent(ModelRoleTarget.self, forKey: .target)) ?? ModelRoleTarget()
        fallback = c.decodeArray(.fallback)
        effectiveTarget = (try? c.decodeIfPresent(ModelRoleTarget.self, forKey: .effectiveTarget)) ?? ModelRoleTarget()
        fallbackUsed = c.decodeBool(.fallbackUsed)
        available = c.decodeBool(.available)
        unavailableReason = c.decodeString(.unavailableReason)
        accessMode = c.decodeString(.accessMode)
        whenHint = c.decodeString(.whenHint)
        ephemeral = c.decodeBool(.ephemeral)
    }
}

// MARK: - Project, Worktree, Branch & Files

public struct Project: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var hostId: String
    public var name: String
    public var rootPath: String
    public var defaultBranch: String
    public var createdAt: String
    public var updatedAt: String
    public var iconPngBase64: String
    public var iconHash: String
    public var iconSource: String
    public var workspaceKind: String
    public var sortOrder: Int

    public var isGit: Bool {
        workspaceKind.isEmpty || workspaceKind == ProtocolConstants.workspaceKindGit
    }

    public var effectiveWorkspaceKind: String {
        workspaceKind == ProtocolConstants.workspaceKindFolder
            ? ProtocolConstants.workspaceKindFolder
            : ProtocolConstants.workspaceKindGit
    }

    public init(
        id: String = "",
        hostId: String = "",
        name: String = "",
        rootPath: String = "",
        defaultBranch: String = "",
        createdAt: String = "",
        updatedAt: String = "",
        iconPngBase64: String = "",
        iconHash: String = "",
        iconSource: String = "",
        workspaceKind: String = ProtocolConstants.workspaceKindGit,
        sortOrder: Int = 0
    ) {
        self.id = id
        self.hostId = hostId
        self.name = name
        self.rootPath = rootPath
        self.defaultBranch = defaultBranch
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.iconPngBase64 = iconPngBase64
        self.iconHash = iconHash
        self.iconSource = iconSource
        self.workspaceKind = workspaceKind
        self.sortOrder = sortOrder
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case hostId = "host_id"
        case name
        case rootPath = "root_path"
        case defaultBranch = "default_branch"
        case createdAt = "created_at"
        case updatedAt = "updated_at"
        case iconPngBase64 = "icon_png_base64"
        case iconHash = "icon_hash"
        case iconSource = "icon_source"
        case workspaceKind = "workspace_kind"
        case sortOrder = "sort_order"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        hostId = c.decodeString(.hostId)
        name = c.decodeString(.name)
        rootPath = c.decodeString(.rootPath)
        defaultBranch = c.decodeString(.defaultBranch)
        createdAt = c.decodeString(.createdAt)
        updatedAt = c.decodeString(.updatedAt)
        iconPngBase64 = c.decodeString(.iconPngBase64)
        iconHash = c.decodeString(.iconHash)
        iconSource = c.decodeString(.iconSource)
        workspaceKind = c.decodeString(.workspaceKind, default: ProtocolConstants.workspaceKindGit)
        sortOrder = c.decodeInt(.sortOrder)
    }
}

public struct ProjectBrowseRoot: Codable, Sendable, Equatable, Identifiable {
    public var id: String { path.isEmpty ? label : path }
    public var label: String
    public var path: String
    public var kind: String

    public init(label: String = "", path: String = "", kind: String = "") {
        self.label = label
        self.path = path
        self.kind = kind
    }

    private enum CodingKeys: String, CodingKey { case label, path, kind }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        label = c.decodeString(.label)
        path = c.decodeString(.path)
        kind = c.decodeString(.kind)
    }
}

public struct ProjectDirEntry: Codable, Sendable, Equatable, Identifiable {
    public var id: String { path.isEmpty ? name : path }
    public var name: String
    public var path: String
    public var isGit: Bool
    public var isHidden: Bool

    public init(name: String = "", path: String = "", isGit: Bool = false, isHidden: Bool = false) {
        self.name = name
        self.path = path
        self.isGit = isGit
        self.isHidden = isHidden
    }

    private enum CodingKeys: String, CodingKey {
        case name, path
        case isGit = "is_git"
        case isHidden = "is_hidden"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = c.decodeString(.name)
        path = c.decodeString(.path)
        isGit = c.decodeBool(.isGit)
        isHidden = c.decodeBool(.isHidden)
    }
}

public struct BrowseProjectDirsResult: Codable, Sendable, Equatable {
    public var path: String
    public var parentPath: String
    public var pathSep: String
    public var homePath: String
    public var roots: [ProjectBrowseRoot]
    public var entries: [ProjectDirEntry]
    public var truncated: Bool

    public init(
        path: String = "",
        parentPath: String = "",
        pathSep: String = "/",
        homePath: String = "",
        roots: [ProjectBrowseRoot] = [],
        entries: [ProjectDirEntry] = [],
        truncated: Bool = false
    ) {
        self.path = path
        self.parentPath = parentPath
        self.pathSep = pathSep
        self.homePath = homePath
        self.roots = roots
        self.entries = entries
        self.truncated = truncated
    }

    private enum CodingKeys: String, CodingKey {
        case path
        case parentPath = "parent_path"
        case pathSep = "path_sep"
        case homePath = "home_path"
        case roots, entries, truncated
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = c.decodeString(.path)
        parentPath = c.decodeString(.parentPath)
        pathSep = c.decodeString(.pathSep, default: "/")
        homePath = c.decodeString(.homePath)
        roots = c.decodeArray(.roots)
        entries = c.decodeArray(.entries)
        truncated = c.decodeBool(.truncated)
    }
}

public struct WorktreeInfo: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var projectId: String
    public var name: String
    public var path: String
    public var branch: String
    public var baseBranch: String
    public var headCommit: String
    public var additions: Int
    public var deletions: Int
    public var changedFiles: Int
    public var isMain: Bool
    public var dirty: Bool
    public var updatedAt: String

    public init(
        id: String = "",
        projectId: String = "",
        name: String = "",
        path: String = "",
        branch: String = "",
        baseBranch: String = "",
        headCommit: String = "",
        additions: Int = 0,
        deletions: Int = 0,
        changedFiles: Int = 0,
        isMain: Bool = false,
        dirty: Bool = false,
        updatedAt: String = ""
    ) {
        self.id = id
        self.projectId = projectId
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

    private enum CodingKeys: String, CodingKey {
        case id
        case projectId = "project_id"
        case name, path, branch
        case baseBranch = "base_branch"
        case headCommit = "head_commit"
        case additions, deletions
        case changedFiles = "changed_files"
        case isMain = "is_main"
        case dirty
        case updatedAt = "updated_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        projectId = c.decodeString(.projectId)
        name = c.decodeString(.name)
        path = c.decodeString(.path)
        branch = c.decodeString(.branch)
        baseBranch = c.decodeString(.baseBranch)
        headCommit = c.decodeString(.headCommit)
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        changedFiles = c.decodeInt(.changedFiles)
        isMain = c.decodeBool(.isMain)
        dirty = c.decodeBool(.dirty)
        updatedAt = c.decodeString(.updatedAt)
    }
}

public struct BranchRef: Codable, Sendable, Equatable, Identifiable {
    public var id: String { name }
    public var name: String
    public var current: Bool
    public var isDefault: Bool
    public var worktreeId: String
    public var worktreePath: String

    public init(
        name: String = "",
        current: Bool = false,
        isDefault: Bool = false,
        worktreeId: String = "",
        worktreePath: String = ""
    ) {
        self.name = name
        self.current = current
        self.isDefault = isDefault
        self.worktreeId = worktreeId
        self.worktreePath = worktreePath
    }

    private enum CodingKeys: String, CodingKey {
        case name, current
        case isDefault = "is_default"
        case worktreeId = "worktree_id"
        case worktreePath = "worktree_path"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = c.decodeString(.name)
        current = c.decodeBool(.current)
        isDefault = c.decodeBool(.isDefault)
        worktreeId = c.decodeString(.worktreeId)
        worktreePath = c.decodeString(.worktreePath)
    }
}

public struct RankedFileCandidateDto: Codable, Sendable, Equatable, Identifiable {
    public var id: String { path }
    public var path: String
    public var modified: Bool
    public var score: Int

    public init(path: String = "", modified: Bool = false, score: Int = 0) {
        self.path = path
        self.modified = modified
        self.score = score
    }

    private enum CodingKeys: String, CodingKey { case path, modified, score }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = c.decodeString(.path)
        modified = c.decodeBool(.modified)
        score = c.decodeInt(.score)
    }
}

public struct ContextAttachment: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(kind):\(path):\(startLine):\(endLine)" }
    public var kind: String
    public var path: String
    public var startLine: Int
    public var endLine: Int
    public var content: String

    public init(kind: String = "", path: String = "", startLine: Int = 0, endLine: Int = 0, content: String = "") {
        self.kind = kind
        self.path = path
        self.startLine = startLine
        self.endLine = endLine
        self.content = content
    }

    private enum CodingKeys: String, CodingKey {
        case kind, path
        case startLine = "start_line"
        case endLine = "end_line"
        case content
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = c.decodeString(.kind)
        path = c.decodeString(.path)
        startLine = c.decodeInt(.startLine)
        endLine = c.decodeInt(.endLine)
        content = c.decodeString(.content)
    }
}

public struct ComposerDraft: Codable, Sendable, Equatable {
    public var text: String
    public var attachments: [ContextAttachment]
    public var updatedAtMs: Int64

    public init(text: String = "", attachments: [ContextAttachment] = [], updatedAtMs: Int64 = 0) {
        self.text = text
        self.attachments = attachments
        self.updatedAtMs = updatedAtMs
    }

    private enum CodingKeys: String, CodingKey {
        case text, attachments
        case updatedAtMs = "updated_at_ms"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        text = c.decodeString(.text)
        attachments = c.decodeArray(.attachments)
        updatedAtMs = c.decodeInt64(.updatedAtMs)
    }
}

public struct PersistedNewSessionDraft: Codable, Sendable, Equatable {
    public var hostId: String
    public var projectId: String
    public var worktreeId: String
    public var branch: String
    public var baseBranch: String
    public var createWorktree: Bool
    public var harness: String
    public var model: String
    public var reasoningEffort: String
    public var accessMode: String
    public var nonPlanAccessMode: String
    public var prompt: String
    public var attachments: [ContextAttachment]
    public var updatedAtMs: Int64

    public init(
        hostId: String = "",
        projectId: String = "",
        worktreeId: String = "",
        branch: String = "",
        baseBranch: String = "",
        createWorktree: Bool = false,
        harness: String = ProtocolConstants.harnessCodex,
        model: String = "",
        reasoningEffort: String = "",
        accessMode: String = ProtocolConstants.accessFullAuto,
        nonPlanAccessMode: String = ProtocolConstants.accessFullAuto,
        prompt: String = "",
        attachments: [ContextAttachment] = [],
        updatedAtMs: Int64 = 0
    ) {
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.branch = branch
        self.baseBranch = baseBranch
        self.createWorktree = createWorktree
        self.harness = harness
        self.model = model
        self.reasoningEffort = reasoningEffort
        self.accessMode = accessMode
        self.nonPlanAccessMode = nonPlanAccessMode
        self.prompt = prompt
        self.attachments = attachments
        self.updatedAtMs = updatedAtMs
    }

    private enum CodingKeys: String, CodingKey {
        case hostId = "host_id"
        case projectId = "project_id"
        case worktreeId = "worktree_id"
        case branch
        case baseBranch = "base_branch"
        case createWorktree = "create_worktree"
        case harness, model
        case reasoningEffort = "reasoning_effort"
        case accessMode = "access_mode"
        case nonPlanAccessMode = "non_plan_access_mode"
        case prompt, attachments
        case updatedAtMs = "updated_at_ms"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostId = c.decodeString(.hostId)
        projectId = c.decodeString(.projectId)
        worktreeId = c.decodeString(.worktreeId)
        branch = c.decodeString(.branch)
        baseBranch = c.decodeString(.baseBranch)
        createWorktree = c.decodeBool(.createWorktree)
        harness = c.decodeString(.harness, default: ProtocolConstants.harnessCodex)
        model = c.decodeString(.model)
        reasoningEffort = c.decodeString(.reasoningEffort)
        accessMode = c.decodeString(.accessMode, default: ProtocolConstants.accessFullAuto)
        nonPlanAccessMode = c.decodeString(.nonPlanAccessMode, default: ProtocolConstants.accessFullAuto)
        prompt = c.decodeString(.prompt)
        attachments = c.decodeArray(.attachments)
        updatedAtMs = c.decodeInt64(.updatedAtMs)
    }
}

public struct PersistedComposerDrafts: Codable, Sendable, Equatable {
    public var sessionDrafts: [String: ComposerDraft]
    public var newSessionDrafts: [String: PersistedNewSessionDraft]

    public init(
        sessionDrafts: [String: ComposerDraft] = [:],
        newSessionDrafts: [String: PersistedNewSessionDraft] = [:]
    ) {
        self.sessionDrafts = sessionDrafts
        self.newSessionDrafts = newSessionDrafts
    }

    private enum CodingKeys: String, CodingKey {
        case sessionDrafts = "session_drafts"
        case newSessionDrafts = "new_session_drafts"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionDrafts = c.decodeDict(.sessionDrafts)
        newSessionDrafts = c.decodeDict(.newSessionDrafts)
    }
}

// MARK: - Turns, Timeline, Tools, Approvals & Errors

public struct TokenUsage: Codable, Sendable, Equatable {
    public var inputTokens: Int64
    public var outputTokens: Int64
    public var reasoningTokens: Int64
    public var cachedTokens: Int64
    public var cacheWriteTokens: Int64
    public var costUsd: Double
    public var costSource: String
    public var contextTokens: Int64
    public var contextWindow: Int64

    /// Non-overlapping total token count honoring harness-specific accounting rules
    /// (`pkg/protocol/usage.go:EffectiveTokenComponents` — Codex `input_tokens` already
    /// includes `cached_tokens` and `output_tokens` already includes `reasoning_tokens`).
    public func effectiveTotalTokens(harness: String) -> Int64 {
        let inTok = max(0, inputTokens)
        let outTok = max(0, outputTokens)
        let reasonTok = max(0, reasoningTokens)
        let cacheRead = max(0, cachedTokens)
        let cacheWrite = max(0, cacheWriteTokens)
        if harness.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == ProtocolConstants.harnessCodex {
            return max(0, inTok - cacheRead) + cacheRead + cacheWrite + outTok
        }
        return inTok + cacheRead + cacheWrite + outTok + reasonTok
    }

    public var totalTokens: Int64 {
        effectiveTotalTokens(harness: "")
    }

    public init(
        inputTokens: Int64 = 0,
        outputTokens: Int64 = 0,
        reasoningTokens: Int64 = 0,
        cachedTokens: Int64 = 0,
        cacheWriteTokens: Int64 = 0,
        costUsd: Double = 0,
        costSource: String = "",
        contextTokens: Int64 = 0,
        contextWindow: Int64 = 0
    ) {
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.reasoningTokens = reasoningTokens
        self.cachedTokens = cachedTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.costUsd = costUsd
        self.costSource = costSource
        self.contextTokens = contextTokens
        self.contextWindow = contextWindow
    }

    private enum CodingKeys: String, CodingKey {
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case reasoningTokens = "reasoning_tokens"
        case cachedTokens = "cached_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case costUsd = "cost_usd"
        case costSource = "cost_source"
        case contextTokens = "context_tokens"
        case contextWindow = "context_window"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        inputTokens = c.decodeInt64(.inputTokens)
        outputTokens = c.decodeInt64(.outputTokens)
        reasoningTokens = c.decodeInt64(.reasoningTokens)
        cachedTokens = c.decodeInt64(.cachedTokens)
        cacheWriteTokens = c.decodeInt64(.cacheWriteTokens)
        costUsd = c.decodeDouble(.costUsd)
        costSource = c.decodeString(.costSource)
        contextTokens = c.decodeInt64(.contextTokens)
        contextWindow = c.decodeInt64(.contextWindow)
    }
}

public struct InlineAnnotation: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var filePath: String
    public var side: String
    public var line: Int
    public var hunkIndex: Int
    public var comment: String
    public var createdAt: String

    public init(
        id: String = "",
        filePath: String = "",
        side: String = "new",
        line: Int = 0,
        hunkIndex: Int = 0,
        comment: String = "",
        createdAt: String = ""
    ) {
        self.id = id
        self.filePath = filePath
        self.side = side
        self.line = line
        self.hunkIndex = hunkIndex
        self.comment = comment
        self.createdAt = createdAt
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case filePath = "file_path"
        case side, line
        case hunkIndex = "hunk_index"
        case comment
        case createdAt = "created_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        filePath = c.decodeString(.filePath)
        side = c.decodeString(.side, default: "new")
        line = c.decodeInt(.line)
        hunkIndex = c.decodeInt(.hunkIndex)
        comment = c.decodeString(.comment)
        createdAt = c.decodeString(.createdAt)
    }
}

public struct QueuedTurn: Codable, Sendable, Equatable, Identifiable {
    public var id: String { queueId }
    public var queueId: String
    public var sessionId: String
    public var prompt: String
    public var attachments: [ContextAttachment]
    public var interrupt: Bool
    public var createdAt: String

    public init(
        queueId: String = "",
        sessionId: String = "",
        prompt: String = "",
        attachments: [ContextAttachment] = [],
        interrupt: Bool = false,
        createdAt: String = ""
    ) {
        self.queueId = queueId
        self.sessionId = sessionId
        self.prompt = prompt
        self.attachments = attachments
        self.interrupt = interrupt
        self.createdAt = createdAt
    }

    private enum CodingKeys: String, CodingKey {
        case queueId = "queue_id"
        case sessionId = "session_id"
        case prompt, attachments, interrupt
        case createdAt = "created_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        queueId = c.decodeString(.queueId)
        sessionId = c.decodeString(.sessionId)
        prompt = c.decodeString(.prompt)
        attachments = c.decodeArray(.attachments)
        interrupt = c.decodeBool(.interrupt)
        createdAt = c.decodeString(.createdAt)
    }
}

public struct OptimisticMessage: Codable, Sendable, Equatable, Identifiable {
    public var id: String { clientMsgId }
    public var clientMsgId: String
    public var sessionId: String
    public var kind: String
    public var text: String
    public var attachments: [ContextAttachment]
    public var annotations: [InlineAnnotation]
    public var createdAt: String
    public var deliveryFailed: Bool

    public init(
        clientMsgId: String = "",
        sessionId: String = "",
        kind: String = ProtocolConstants.optimisticTurnStart,
        text: String = "",
        attachments: [ContextAttachment] = [],
        annotations: [InlineAnnotation] = [],
        createdAt: String = "",
        deliveryFailed: Bool = false
    ) {
        self.clientMsgId = clientMsgId
        self.sessionId = sessionId
        self.kind = kind
        self.text = text
        self.attachments = attachments
        self.annotations = annotations
        self.createdAt = createdAt
        self.deliveryFailed = deliveryFailed
    }

    private enum CodingKeys: String, CodingKey {
        case clientMsgId = "client_msg_id"
        case sessionId = "session_id"
        case kind, text, attachments, annotations
        case createdAt = "created_at"
        case deliveryFailed = "delivery_failed"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        clientMsgId = c.decodeString(.clientMsgId)
        sessionId = c.decodeString(.sessionId)
        kind = c.decodeString(.kind, default: ProtocolConstants.optimisticTurnStart)
        text = c.decodeString(.text)
        attachments = c.decodeArray(.attachments)
        annotations = c.decodeArray(.annotations)
        createdAt = c.decodeString(.createdAt)
        deliveryFailed = c.decodeBool(.deliveryFailed)
    }
}

public struct TimelineMessage: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var seq: Int64
    public var turnId: String
    public var role: String
    public var content: String
    public var attachments: [ContextAttachment]
    public var annotations: [InlineAnnotation]
    public var steered: Bool
    public var streaming: Bool
    public var clientMsgId: String
    public var timestamp: String
    public var harness: String
    public var lastSeq: Int64
    public var updatedAt: String
    public var stopReason: String

    public init(
        id: String = "",
        seq: Int64 = 0,
        turnId: String = "",
        role: String = ProtocolConstants.roleAssistant,
        content: String = "",
        attachments: [ContextAttachment] = [],
        annotations: [InlineAnnotation] = [],
        steered: Bool = false,
        streaming: Bool = false,
        clientMsgId: String = "",
        timestamp: String = "",
        harness: String = "",
        lastSeq: Int64 = 0,
        updatedAt: String = "",
        stopReason: String = ""
    ) {
        self.id = id
        self.seq = seq
        self.turnId = turnId
        self.role = role
        self.content = content
        self.attachments = attachments
        self.annotations = annotations
        self.steered = steered
        self.streaming = streaming
        self.clientMsgId = clientMsgId
        self.timestamp = timestamp
        self.harness = harness
        self.lastSeq = lastSeq
        self.updatedAt = updatedAt
        self.stopReason = stopReason
    }

    private enum CodingKeys: String, CodingKey {
        case id, seq
        case turnId = "turn_id"
        case role, content, attachments, annotations, steered, streaming
        case clientMsgId = "client_msg_id"
        case timestamp, harness
        case lastSeq = "last_seq"
        case updatedAt = "updated_at"
        case stopReason = "stop_reason"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        seq = c.decodeInt64(.seq)
        turnId = c.decodeString(.turnId)
        role = c.decodeString(.role, default: ProtocolConstants.roleAssistant)
        content = c.decodeString(.content)
        attachments = c.decodeArray(.attachments)
        annotations = c.decodeArray(.annotations)
        steered = c.decodeBool(.steered)
        streaming = c.decodeBool(.streaming)
        clientMsgId = c.decodeString(.clientMsgId)
        timestamp = c.decodeString(.timestamp)
        harness = c.decodeString(.harness)
        lastSeq = c.decodeInt64(.lastSeq)
        updatedAt = c.decodeString(.updatedAt)
        stopReason = c.decodeString(.stopReason)
    }
}

public struct ThoughtBlock: Codable, Sendable, Equatable, Identifiable {
    public var id: String { thoughtId }
    public var thoughtId: String
    public var seq: Int64
    public var lastSeq: Int64
    public var turnId: String
    public var content: String
    public var durationMs: Int64
    public var completed: Bool
    public var timestamp: String

    public init(
        thoughtId: String = "",
        seq: Int64 = 0,
        lastSeq: Int64 = 0,
        turnId: String = "",
        content: String = "",
        durationMs: Int64 = 0,
        completed: Bool = false,
        timestamp: String = ""
    ) {
        self.thoughtId = thoughtId
        self.seq = seq
        self.lastSeq = lastSeq
        self.turnId = turnId
        self.content = content
        self.durationMs = durationMs
        self.completed = completed
        self.timestamp = timestamp
    }

    private enum CodingKeys: String, CodingKey {
        case thoughtId = "thought_id"
        case seq
        case lastSeq = "last_seq"
        case turnId = "turn_id"
        case content
        case durationMs = "duration_ms"
        case completed, timestamp
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        thoughtId = c.decodeString(.thoughtId)
        seq = c.decodeInt64(.seq)
        lastSeq = c.decodeInt64(.lastSeq)
        turnId = c.decodeString(.turnId)
        content = c.decodeString(.content)
        durationMs = c.decodeInt64(.durationMs)
        completed = c.decodeBool(.completed)
        timestamp = c.decodeString(.timestamp)
    }
}

public struct SubagentRunMeta: Codable, Sendable, Equatable {
    public var childSessionId: String
    public var role: String
    public var harness: String
    public var model: String
    public var reasoningEffort: String
    public var ephemeral: Bool
    public var prompt: String
    public var finalReply: String
    public var durationMs: Int64
    public var activeStreamMs: Int64
    public var ttftMs: Int64
    public var tokensPerSec: Double
    public var usage: TokenUsage?

    public init(
        childSessionId: String = "",
        role: String = "",
        harness: String = "",
        model: String = "",
        reasoningEffort: String = "",
        ephemeral: Bool = false,
        prompt: String = "",
        finalReply: String = "",
        durationMs: Int64 = 0,
        activeStreamMs: Int64 = 0,
        ttftMs: Int64 = 0,
        tokensPerSec: Double = 0,
        usage: TokenUsage? = nil
    ) {
        self.childSessionId = childSessionId
        self.role = role
        self.harness = harness
        self.model = model
        self.reasoningEffort = reasoningEffort
        self.ephemeral = ephemeral
        self.prompt = prompt
        self.finalReply = finalReply
        self.durationMs = durationMs
        self.activeStreamMs = activeStreamMs
        self.ttftMs = ttftMs
        self.tokensPerSec = tokensPerSec
        self.usage = usage
    }

    private enum CodingKeys: String, CodingKey {
        case childSessionId = "child_session_id"
        case role, harness, model
        case reasoningEffort = "reasoning_effort"
        case ephemeral, prompt
        case finalReply = "final_reply"
        case durationMs = "duration_ms"
        case activeStreamMs = "active_stream_ms"
        case ttftMs = "ttft_ms"
        case tokensPerSec = "tokens_per_sec"
        case usage
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        childSessionId = c.decodeString(.childSessionId)
        role = c.decodeString(.role)
        harness = c.decodeString(.harness)
        model = c.decodeString(.model)
        reasoningEffort = c.decodeString(.reasoningEffort)
        ephemeral = c.decodeBool(.ephemeral)
        prompt = c.decodeString(.prompt)
        finalReply = c.decodeString(.finalReply)
        durationMs = c.decodeInt64(.durationMs)
        activeStreamMs = c.decodeInt64(.activeStreamMs)
        ttftMs = c.decodeInt64(.ttftMs)
        tokensPerSec = c.decodeDouble(.tokensPerSec)
        usage = try? c.decodeIfPresent(TokenUsage.self, forKey: .usage)
    }
}

public struct WorkLogPayload: Codable, Sendable, Equatable, Identifiable {
    public var id: String { entryId }
    public var entryId: String
    public var turnId: String
    public var kind: String
    public var title: String
    public var summary: String
    public var filePaths: [String]
    public var additions: Int
    public var deletions: Int
    public var status: String
    public var subagent: SubagentRunMeta?
    public var seq: Int64

    public init(
        entryId: String = "",
        turnId: String = "",
        kind: String = "",
        title: String = "",
        summary: String = "",
        filePaths: [String] = [],
        additions: Int = 0,
        deletions: Int = 0,
        status: String = "",
        subagent: SubagentRunMeta? = nil,
        seq: Int64 = 0
    ) {
        self.entryId = entryId
        self.turnId = turnId
        self.kind = kind
        self.title = title
        self.summary = summary
        self.filePaths = filePaths
        self.additions = additions
        self.deletions = deletions
        self.status = status
        self.subagent = subagent
        self.seq = seq
    }

    private enum CodingKeys: String, CodingKey {
        case entryId = "entry_id"
        case turnId = "turn_id"
        case kind, title, summary
        case filePaths = "file_paths"
        case additions, deletions, status, subagent, seq
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        entryId = c.decodeString(.entryId)
        turnId = c.decodeString(.turnId)
        kind = c.decodeString(.kind)
        title = c.decodeString(.title)
        summary = c.decodeString(.summary)
        filePaths = c.decodeArray(.filePaths)
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        status = c.decodeString(.status)
        subagent = try? c.decodeIfPresent(SubagentRunMeta.self, forKey: .subagent)
        seq = c.decodeInt64(.seq)
    }
}

public struct FileLocation: Codable, Sendable, Equatable {
    public var path: String
    public var startLine: Int
    public var endLine: Int

    public func formatCompact() -> String {
        startLine > 0 ? "\(path):L\(startLine)" : path
    }

    public init(path: String = "", startLine: Int = 0, endLine: Int = 0) {
        self.path = path
        self.startLine = startLine
        self.endLine = endLine
    }

    private enum CodingKeys: String, CodingKey {
        case path
        case startLine = "start_line"
        case endLine = "end_line"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = c.decodeString(.path)
        startLine = c.decodeInt(.startLine)
        endLine = c.decodeInt(.endLine)
    }
}

public struct ToolCallState: Codable, Sendable, Equatable, Identifiable {
    public var id: String { toolCallId }
    public var toolCallId: String
    public var seq: Int64
    public var lastSeq: Int64
    public var turnId: String
    public var name: String
    public var kind: String
    public var input: JSONValue?
    public var output: String
    public var locations: [FileLocation]
    public var additions: Int
    public var deletions: Int
    public var status: String
    public var approvalDecision: String
    public var timestamp: String
    public var updatedAt: String

    public init(
        toolCallId: String = "",
        seq: Int64 = 0,
        lastSeq: Int64 = 0,
        turnId: String = "",
        name: String = "",
        kind: String = "",
        input: JSONValue? = nil,
        output: String = "",
        locations: [FileLocation] = [],
        additions: Int = 0,
        deletions: Int = 0,
        status: String = "",
        approvalDecision: String = "",
        timestamp: String = "",
        updatedAt: String = ""
    ) {
        self.toolCallId = toolCallId
        self.seq = seq
        self.lastSeq = lastSeq
        self.turnId = turnId
        self.name = name
        self.kind = kind
        self.input = input
        self.output = output
        self.locations = locations
        self.additions = additions
        self.deletions = deletions
        self.status = status
        self.approvalDecision = approvalDecision
        self.timestamp = timestamp
        self.updatedAt = updatedAt
    }

    private enum CodingKeys: String, CodingKey {
        case toolCallId = "tool_call_id"
        case seq
        case lastSeq = "last_seq"
        case turnId = "turn_id"
        case name, kind, input, output, locations, additions, deletions, status
        case approvalDecision = "approval_decision"
        case timestamp
        case updatedAt = "updated_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        toolCallId = c.decodeString(.toolCallId)
        seq = c.decodeInt64(.seq)
        lastSeq = c.decodeInt64(.lastSeq)
        turnId = c.decodeString(.turnId)
        name = c.decodeString(.name)
        kind = c.decodeString(.kind)
        input = try? c.decodeIfPresent(JSONValue.self, forKey: .input)
        output = c.decodeString(.output)
        locations = c.decodeArray(.locations)
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        status = c.decodeString(.status)
        approvalDecision = c.decodeString(.approvalDecision)
        timestamp = c.decodeString(.timestamp)
        updatedAt = c.decodeString(.updatedAt)
    }
}

public struct ApprovalQuestionOption: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var label: String
    public var description: String

    public init(id: String = "", label: String = "", description: String = "") {
        self.id = id
        self.label = label
        self.description = description
    }

    private enum CodingKeys: String, CodingKey { case id, label, description }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        label = c.decodeString(.label)
        description = c.decodeString(.description)
    }
}

public typealias QuestionOption = ApprovalQuestionOption

public struct ApprovalQuestionItem: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var header: String
    public var question: String
    public var options: [ApprovalQuestionOption]
    public var multiSelect: Bool
    public var allowOther: Bool
    public var skippable: Bool
    public var multiline: Bool
    public var initialValue: String
    public var placeholder: String
    public var isSecret: Bool

    public init(
        id: String = "",
        header: String = "",
        question: String = "",
        options: [ApprovalQuestionOption] = [],
        multiSelect: Bool = false,
        allowOther: Bool = false,
        skippable: Bool = false,
        multiline: Bool = false,
        initialValue: String = "",
        placeholder: String = "",
        isSecret: Bool = false
    ) {
        self.id = id
        self.header = header
        self.question = question
        self.options = options
        self.multiSelect = multiSelect
        self.allowOther = allowOther
        self.skippable = skippable
        self.multiline = multiline
        self.initialValue = initialValue
        self.placeholder = placeholder
        self.isSecret = isSecret
    }

    private enum CodingKeys: String, CodingKey {
        case id, header, question, options
        case multiSelect = "multi_select"
        case allowOther = "allow_other"
        case skippable, multiline
        case initialValue = "initial_value"
        case placeholder
        case isSecret = "is_secret"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        header = c.decodeString(.header)
        question = c.decodeString(.question)
        options = c.decodeArray(.options)
        multiSelect = c.decodeBool(.multiSelect)
        allowOther = c.decodeBool(.allowOther)
        skippable = c.decodeBool(.skippable)
        multiline = c.decodeBool(.multiline)
        initialValue = c.decodeString(.initialValue)
        placeholder = c.decodeString(.placeholder)
        isSecret = c.decodeBool(.isSecret)
    }
}

public typealias QuestionPrompt = ApprovalQuestionItem

public struct QuestionAnswer: Codable, Sendable, Equatable {
    public var questionId: String
    public var optionIds: [String]
    public var other: String

    public init(questionId: String = "", optionIds: [String] = [], other: String = "") {
        self.questionId = questionId
        self.optionIds = optionIds
        self.other = other
    }

    private enum CodingKeys: String, CodingKey {
        case questionId = "question_id"
        case optionIds = "option_ids"
        case other
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        questionId = c.decodeString(.questionId)
        optionIds = c.decodeArray(.optionIds)
        other = c.decodeString(.other)
    }
}

public struct ApprovalRequest: Codable, Sendable, Equatable, Identifiable {
    public var id: String { approvalId }
    public var approvalId: String
    public var sessionId: String
    public var turnId: String
    public var toolCallId: String
    public var kind: String
    public var title: String
    public var message: String
    public var command: String
    public var cwd: String
    public var filePath: String
    public var patch: String
    public var reasonCode: String
    public var options: [String]
    public var questions: [ApprovalQuestionItem]
    public var createdAt: String
    public var boundary: String
    public var autoApproved: Bool
    public var filePaths: [String]

    public var isQuestion: Bool {
        kind == ProtocolConstants.approvalQuestion ||
            boundary == ProtocolConstants.boundaryQuestion ||
            !questions.isEmpty
    }

    public init(
        approvalId: String = "",
        sessionId: String = "",
        turnId: String = "",
        toolCallId: String = "",
        kind: String = ProtocolConstants.approvalCommand,
        title: String = "",
        message: String = "",
        command: String = "",
        cwd: String = "",
        filePath: String = "",
        patch: String = "",
        reasonCode: String = "",
        options: [String] = [],
        questions: [ApprovalQuestionItem] = [],
        createdAt: String = "",
        boundary: String = "",
        autoApproved: Bool = false,
        filePaths: [String] = []
    ) {
        self.approvalId = approvalId
        self.sessionId = sessionId
        self.turnId = turnId
        self.toolCallId = toolCallId
        self.kind = kind
        self.title = title
        self.message = message
        self.command = command
        self.cwd = cwd
        self.filePath = filePath
        self.patch = patch
        self.reasonCode = reasonCode
        self.options = options
        self.questions = questions
        self.createdAt = createdAt
        self.boundary = boundary
        self.autoApproved = autoApproved
        self.filePaths = filePaths
    }

    private enum CodingKeys: String, CodingKey {
        case approvalId = "approval_id"
        case sessionId = "session_id"
        case turnId = "turn_id"
        case toolCallId = "tool_call_id"
        case kind, title, message, command, cwd
        case filePath = "file_path"
        case patch
        case reasonCode = "reason_code"
        case options, questions
        case createdAt = "created_at"
        case boundary
        case autoApproved = "auto_approved"
        case filePaths = "file_paths"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        approvalId = c.decodeString(.approvalId)
        sessionId = c.decodeString(.sessionId)
        turnId = c.decodeString(.turnId)
        toolCallId = c.decodeString(.toolCallId)
        kind = c.decodeString(.kind, default: ProtocolConstants.approvalCommand)
        title = c.decodeString(.title)
        message = c.decodeString(.message)
        command = c.decodeString(.command)
        cwd = c.decodeString(.cwd)
        filePath = c.decodeString(.filePath)
        patch = c.decodeString(.patch)
        reasonCode = c.decodeString(.reasonCode)
        options = c.decodeArray(.options)
        questions = c.decodeArray(.questions)
        createdAt = c.decodeString(.createdAt)
        boundary = c.decodeString(.boundary)
        autoApproved = c.decodeBool(.autoApproved)
        filePaths = c.decodeArray(.filePaths)
    }
}

public struct DiffFileStat: Codable, Sendable, Equatable, Identifiable {
    public var id: String { path }
    public var path: String
    public var oldPath: String
    public var status: String
    public var additions: Int
    public var deletions: Int
    public var binary: Bool
    public var sizeBytes: Int64
    public var mimeType: String
    public var modifiedAt: String
    public var category: String
    public var backupId: String

    public init(
        path: String = "",
        oldPath: String = "",
        status: String = "M",
        additions: Int = 0,
        deletions: Int = 0,
        binary: Bool = false,
        sizeBytes: Int64 = 0,
        mimeType: String = "",
        modifiedAt: String = "",
        category: String = "",
        backupId: String = ""
    ) {
        self.path = path
        self.oldPath = oldPath
        self.status = status
        self.additions = additions
        self.deletions = deletions
        self.binary = binary
        self.sizeBytes = sizeBytes
        self.mimeType = mimeType
        self.modifiedAt = modifiedAt
        self.category = category
        self.backupId = backupId
    }

    private enum CodingKeys: String, CodingKey {
        case path
        case oldPath = "old_path"
        case status, additions, deletions, binary
        case sizeBytes = "size_bytes"
        case mimeType = "mime_type"
        case modifiedAt = "modified_at"
        case category
        case backupId = "backup_id"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = c.decodeString(.path)
        oldPath = c.decodeString(.oldPath)
        status = c.decodeString(.status, default: "M")
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        binary = c.decodeBool(.binary)
        sizeBytes = c.decodeInt64(.sizeBytes)
        mimeType = c.decodeString(.mimeType)
        modifiedAt = c.decodeString(.modifiedAt)
        category = c.decodeString(.category)
        backupId = c.decodeString(.backupId)
    }
}

public struct DiffUpdatedPayload: Codable, Sendable, Equatable {
    public var worktreeId: String
    public var patch: String
    public var files: [DiffFileStat]
    public var totalAdditions: Int
    public var totalDeletions: Int

    public init(
        worktreeId: String = "",
        patch: String = "",
        files: [DiffFileStat] = [],
        totalAdditions: Int = 0,
        totalDeletions: Int = 0
    ) {
        self.worktreeId = worktreeId
        self.patch = patch
        self.files = files
        self.totalAdditions = totalAdditions
        self.totalDeletions = totalDeletions
    }

    private enum CodingKeys: String, CodingKey {
        case worktreeId = "worktree_id"
        case patch, files
        case totalAdditions = "total_additions"
        case totalDeletions = "total_deletions"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        worktreeId = c.decodeString(.worktreeId)
        patch = c.decodeString(.patch)
        files = c.decodeArray(.files)
        totalAdditions = c.decodeInt(.totalAdditions)
        totalDeletions = c.decodeInt(.totalDeletions)
    }
}

public struct OrderedDiffFile: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(originalIdx):\(stat.path)" }
    public var originalIdx: Int
    public var stat: DiffFileStat
    public var importance: String
    public var reason: String

    public init(
        originalIdx: Int = 0,
        stat: DiffFileStat = DiffFileStat(),
        importance: String = ProtocolConstants.diffImportanceSupporting,
        reason: String = ""
    ) {
        self.originalIdx = originalIdx
        self.stat = stat
        self.importance = importance
        self.reason = reason
    }

    private enum CodingKeys: String, CodingKey {
        case originalIdx = "original_idx"
        case stat, importance, reason
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        originalIdx = c.decodeInt(.originalIdx)
        stat = (try? c.decodeIfPresent(DiffFileStat.self, forKey: .stat)) ?? DiffFileStat()
        importance = c.decodeString(.importance, default: ProtocolConstants.diffImportanceSupporting)
        reason = c.decodeString(.reason)
    }
}

public struct ParsedDiffLine: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(kind):\(oldLine):\(newLine):\(text.hashValue)" }
    public var kind: String
    public var oldLine: Int
    public var newLine: Int
    public var text: String

    public init(
        kind: String = ProtocolConstants.diffLineContext,
        oldLine: Int = 0,
        newLine: Int = 0,
        text: String = ""
    ) {
        self.kind = kind
        self.oldLine = oldLine
        self.newLine = newLine
        self.text = text
    }

    private enum CodingKeys: String, CodingKey {
        case kind
        case oldLine = "old_line"
        case newLine = "new_line"
        case text
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = c.decodeString(.kind, default: ProtocolConstants.diffLineContext)
        oldLine = c.decodeInt(.oldLine)
        newLine = c.decodeInt(.newLine)
        text = c.decodeString(.text)
    }
}

public struct ParsedDiffHunk: Codable, Sendable, Equatable, Identifiable {
    public var id: Int { index }
    public var index: Int
    public var header: String
    public var oldStart: Int
    public var oldLines: Int
    public var newStart: Int
    public var newLines: Int
    public var lines: [ParsedDiffLine]

    public init(
        index: Int = 0,
        header: String = "",
        oldStart: Int = 0,
        oldLines: Int = 0,
        newStart: Int = 0,
        newLines: Int = 0,
        lines: [ParsedDiffLine] = []
    ) {
        self.index = index
        self.header = header
        self.oldStart = oldStart
        self.oldLines = oldLines
        self.newStart = newStart
        self.newLines = newLines
        self.lines = lines
    }

    private enum CodingKeys: String, CodingKey {
        case index, header
        case oldStart = "old_start"
        case oldLines = "old_lines"
        case newStart = "new_start"
        case newLines = "new_lines"
        case lines
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        index = c.decodeInt(.index)
        header = c.decodeString(.header)
        oldStart = c.decodeInt(.oldStart)
        oldLines = c.decodeInt(.oldLines)
        newStart = c.decodeInt(.newStart)
        newLines = c.decodeInt(.newLines)
        lines = c.decodeArray(.lines)
    }
}

public struct ParsedDiffFile: Codable, Sendable, Equatable, Identifiable {
    public var id: String { path }
    public var oldPath: String
    public var newPath: String
    public var path: String
    public var status: String
    public var headers: [String]
    public var additions: Int
    public var deletions: Int
    public var hunks: [ParsedDiffHunk]

    public init(
        oldPath: String = "",
        newPath: String = "",
        path: String = "",
        status: String = "M",
        headers: [String] = [],
        additions: Int = 0,
        deletions: Int = 0,
        hunks: [ParsedDiffHunk] = []
    ) {
        self.oldPath = oldPath
        self.newPath = newPath
        self.path = path
        self.status = status
        self.headers = headers
        self.additions = additions
        self.deletions = deletions
        self.hunks = hunks
    }

    private enum CodingKeys: String, CodingKey {
        case oldPath = "old_path"
        case newPath = "new_path"
        case path, status, headers, additions, deletions, hunks
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        oldPath = c.decodeString(.oldPath)
        newPath = c.decodeString(.newPath)
        path = c.decodeString(.path)
        status = c.decodeString(.status, default: "M")
        headers = c.decodeArray(.headers)
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        hunks = c.decodeArray(.hunks)
    }
}

public struct PlanStep: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var title: String
    public var status: String

    public init(id: String = "", title: String = "", status: String = ProtocolConstants.planPending) {
        self.id = id
        self.title = title
        self.status = status
    }

    private enum CodingKeys: String, CodingKey { case id, title, status }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        title = c.decodeString(.title)
        status = c.decodeString(.status, default: ProtocolConstants.planPending)
    }
}

public struct SlashCommand: Codable, Sendable, Equatable, Identifiable {
    public var id: String { name }
    public var name: String
    public var description: String
    public var inputHint: String
    public var source: String

    public init(name: String = "", description: String = "", inputHint: String = "", source: String = "") {
        self.name = name
        self.description = description
        self.inputHint = inputHint
        self.source = source
    }

    private enum CodingKeys: String, CodingKey {
        case name, description
        case inputHint = "input_hint"
        case source
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = c.decodeString(.name)
        description = c.decodeString(.description)
        inputHint = c.decodeString(.inputHint)
        source = c.decodeString(.source)
    }
}

public struct SessionErrorPayload: Codable, Sendable, Equatable {
    public var error: RPCError
    public var recoverable: Bool

    public init(error: RPCError = RPCError(), recoverable: Bool = false) {
        self.error = error
        self.recoverable = recoverable
    }

    private enum CodingKeys: String, CodingKey { case error, recoverable }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        error = (try? c.decodeIfPresent(RPCError.self, forKey: .error)) ?? RPCError()
        recoverable = c.decodeBool(.recoverable)
    }
}

// MARK: - Peers & Collaboration

public struct PeerMessage: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var projectId: String
    public var fromSessionId: String
    public var fromTitle: String
    public var fromHarness: String
    public var fromBranch: String
    public var toSessionId: String
    public var toTitle: String
    public var toHarness: String
    public var toBranch: String
    public var kind: String
    public var replyToId: String
    public var body: String
    public var artifacts: [String]
    public var hopDepth: Int
    public var deliveredSeq: Int64
    public var readAt: String?
    public var createdAt: String

    public init(
        id: String = "",
        projectId: String = "",
        fromSessionId: String = "",
        fromTitle: String = "",
        fromHarness: String = "",
        fromBranch: String = "",
        toSessionId: String = "",
        toTitle: String = "",
        toHarness: String = "",
        toBranch: String = "",
        kind: String = ProtocolConstants.peerMsgInfo,
        replyToId: String = "",
        body: String = "",
        artifacts: [String] = [],
        hopDepth: Int = 0,
        deliveredSeq: Int64 = 0,
        readAt: String? = nil,
        createdAt: String = ""
    ) {
        self.id = id
        self.projectId = projectId
        self.fromSessionId = fromSessionId
        self.fromTitle = fromTitle
        self.fromHarness = fromHarness
        self.fromBranch = fromBranch
        self.toSessionId = toSessionId
        self.toTitle = toTitle
        self.toHarness = toHarness
        self.toBranch = toBranch
        self.kind = kind
        self.replyToId = replyToId
        self.body = body
        self.artifacts = artifacts
        self.hopDepth = hopDepth
        self.deliveredSeq = deliveredSeq
        self.readAt = readAt
        self.createdAt = createdAt
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case projectId = "project_id"
        case fromSessionId = "from_session_id"
        case fromTitle = "from_title"
        case fromHarness = "from_harness"
        case fromBranch = "from_branch"
        case toSessionId = "to_session_id"
        case toTitle = "to_title"
        case toHarness = "to_harness"
        case toBranch = "to_branch"
        case kind
        case replyToId = "reply_to_id"
        case body, artifacts
        case hopDepth = "hop_depth"
        case deliveredSeq = "delivered_seq"
        case readAt = "read_at"
        case createdAt = "created_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        projectId = c.decodeString(.projectId)
        fromSessionId = c.decodeString(.fromSessionId)
        fromTitle = c.decodeString(.fromTitle)
        fromHarness = c.decodeString(.fromHarness)
        fromBranch = c.decodeString(.fromBranch)
        toSessionId = c.decodeString(.toSessionId)
        toTitle = c.decodeString(.toTitle)
        toHarness = c.decodeString(.toHarness)
        toBranch = c.decodeString(.toBranch)
        kind = c.decodeString(.kind, default: ProtocolConstants.peerMsgInfo)
        replyToId = c.decodeString(.replyToId)
        body = c.decodeString(.body)
        artifacts = c.decodeArray(.artifacts)
        hopDepth = c.decodeInt(.hopDepth)
        deliveredSeq = c.decodeInt64(.deliveredSeq)
        readAt = c.decodeOptionalString(.readAt)
        createdAt = c.decodeString(.createdAt)
    }
}

public struct PeerPresence: Codable, Sendable, Equatable, Identifiable {
    public var id: String { sessionId }
    public var sessionId: String
    public var projectId: String
    public var title: String
    public var harness: String
    public var model: String
    public var worktreeId: String
    public var branch: String
    public var worktreePath: String
    public var status: String
    public var activeTool: String
    public var currentIntent: String
    public var touchedFiles: [String]
    public var claimedPaths: [String]
    public var lastSeq: Int64
    public var updatedAt: String
    public var role: String
    public var ephemeral: Bool

    public init(
        sessionId: String = "",
        projectId: String = "",
        title: String = "",
        harness: String = "",
        model: String = "",
        worktreeId: String = "",
        branch: String = "",
        worktreePath: String = "",
        status: String = ProtocolConstants.sessionIdle,
        activeTool: String = "",
        currentIntent: String = "",
        touchedFiles: [String] = [],
        claimedPaths: [String] = [],
        lastSeq: Int64 = 0,
        updatedAt: String = "",
        role: String = "",
        ephemeral: Bool = false
    ) {
        self.sessionId = sessionId
        self.projectId = projectId
        self.title = title
        self.harness = harness
        self.model = model
        self.worktreeId = worktreeId
        self.branch = branch
        self.worktreePath = worktreePath
        self.status = status
        self.activeTool = activeTool
        self.currentIntent = currentIntent
        self.touchedFiles = touchedFiles
        self.claimedPaths = claimedPaths
        self.lastSeq = lastSeq
        self.updatedAt = updatedAt
        self.role = role
        self.ephemeral = ephemeral
    }

    private enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case projectId = "project_id"
        case title, harness, model
        case worktreeId = "worktree_id"
        case branch
        case worktreePath = "worktree_path"
        case status
        case activeTool = "active_tool"
        case currentIntent = "current_intent"
        case touchedFiles = "touched_files"
        case claimedPaths = "claimed_paths"
        case lastSeq = "last_seq"
        case updatedAt = "updated_at"
        case role, ephemeral
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = c.decodeString(.sessionId)
        projectId = c.decodeString(.projectId)
        title = c.decodeString(.title)
        harness = c.decodeString(.harness)
        model = c.decodeString(.model)
        worktreeId = c.decodeString(.worktreeId)
        branch = c.decodeString(.branch)
        worktreePath = c.decodeString(.worktreePath)
        status = c.decodeString(.status, default: ProtocolConstants.sessionIdle)
        activeTool = c.decodeString(.activeTool)
        currentIntent = c.decodeString(.currentIntent)
        touchedFiles = c.decodeArray(.touchedFiles)
        claimedPaths = c.decodeArray(.claimedPaths)
        lastSeq = c.decodeInt64(.lastSeq)
        updatedAt = c.decodeString(.updatedAt)
        role = c.decodeString(.role)
        ephemeral = c.decodeBool(.ephemeral)
    }
}

public struct FileOverlap: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(projectId):\(filePath)" }
    public var projectId: String
    public var filePath: String
    public var sessionIds: [String]
    public var sessionTitles: [String]
    public var branches: [String]
    public var sameWorktree: Bool
    public var detectedAt: String

    public init(
        projectId: String = "",
        filePath: String = "",
        sessionIds: [String] = [],
        sessionTitles: [String] = [],
        branches: [String] = [],
        sameWorktree: Bool = false,
        detectedAt: String = ""
    ) {
        self.projectId = projectId
        self.filePath = filePath
        self.sessionIds = sessionIds
        self.sessionTitles = sessionTitles
        self.branches = branches
        self.sameWorktree = sameWorktree
        self.detectedAt = detectedAt
    }

    private enum CodingKeys: String, CodingKey {
        case projectId = "project_id"
        case filePath = "file_path"
        case sessionIds = "session_ids"
        case sessionTitles = "session_titles"
        case branches
        case sameWorktree = "same_worktree"
        case detectedAt = "detected_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        projectId = c.decodeString(.projectId)
        filePath = c.decodeString(.filePath)
        sessionIds = c.decodeArray(.sessionIds)
        sessionTitles = c.decodeArray(.sessionTitles)
        branches = c.decodeArray(.branches)
        sameWorktree = c.decodeBool(.sameWorktree)
        detectedAt = c.decodeString(.detectedAt)
    }
}

public struct PeerPolicy: Codable, Sendable, Equatable {
    public var policy: String
    public var ambient: String
    public var steerOnConflict: Bool
    public var maxHopDepth: Int
    public var tokenCap: Int
    public var wakeCooldownSec: Int

    public init(
        policy: String = ProtocolConstants.peerPolicyAutoCollaborate,
        ambient: String = ProtocolConstants.peerAmbientDelta,
        steerOnConflict: Bool = true,
        maxHopDepth: Int = 4,
        tokenCap: Int = 400,
        wakeCooldownSec: Int = 5
    ) {
        self.policy = policy
        self.ambient = ambient
        self.steerOnConflict = steerOnConflict
        self.maxHopDepth = maxHopDepth
        self.tokenCap = tokenCap
        self.wakeCooldownSec = wakeCooldownSec
    }

    private enum CodingKeys: String, CodingKey {
        case policy, ambient
        case steerOnConflict = "steer_on_conflict"
        case maxHopDepth = "max_hop_depth"
        case tokenCap = "token_cap"
        case wakeCooldownSec = "wake_cooldown_sec"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        policy = c.decodeString(.policy, default: ProtocolConstants.peerPolicyAutoCollaborate)
        ambient = c.decodeString(.ambient, default: ProtocolConstants.peerAmbientDelta)
        steerOnConflict = c.decodeBool(.steerOnConflict, default: true)
        maxHopDepth = c.decodeInt(.maxHopDepth, default: 4)
        tokenCap = c.decodeInt(.tokenCap, default: 400)
        wakeCooldownSec = c.decodeInt(.wakeCooldownSec, default: 5)
    }
}

// MARK: - Sessions, Timelines, Digests & Snapshots

public struct SessionSourceContext: Codable, Sendable, Equatable {
    public var repoRoot: String
    public var worktreePath: String
    public var branch: String
    public var headSha: String
    public var capturedAt: String

    public init(
        repoRoot: String = "",
        worktreePath: String = "",
        branch: String = "",
        headSha: String = "",
        capturedAt: String = ""
    ) {
        self.repoRoot = repoRoot
        self.worktreePath = worktreePath
        self.branch = branch
        self.headSha = headSha
        self.capturedAt = capturedAt
    }

    private enum CodingKeys: String, CodingKey {
        case repoRoot = "repo_root"
        case worktreePath = "worktree_path"
        case branch
        case headSha = "head_sha"
        case capturedAt = "captured_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        repoRoot = c.decodeString(.repoRoot)
        worktreePath = c.decodeString(.worktreePath)
        branch = c.decodeString(.branch)
        headSha = c.decodeString(.headSha)
        capturedAt = c.decodeString(.capturedAt)
    }
}

public struct Session: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var projectId: String
    public var worktreeId: String
    public var hostId: String
    public var title: String
    public var harness: String
    public var model: String
    public var accessMode: String
    public var status: String
    public var capabilities: Capabilities
    public var lastSeq: Int64
    public var unreadApprovals: Int
    public var unread: Bool
    public var muted: Bool
    public var additions: Int
    public var deletions: Int
    public var createdAt: String
    public var updatedAt: String
    public var reasoningEffort: String
    public var archived: Bool
    public var sourceContext: SessionSourceContext?
    public var parentSessionId: String
    public var pinned: Bool
    public var role: String
    public var ephemeral: Bool
    public var lastTurnHarness: String
    public var usedHarnesses: [String]
    public var lastCompletedAt: String?

    public init(
        id: String = "",
        projectId: String = "",
        worktreeId: String = "",
        hostId: String = "",
        title: String = "",
        harness: String = "",
        model: String = "",
        accessMode: String = ProtocolConstants.accessFullAuto,
        status: String = ProtocolConstants.sessionIdle,
        capabilities: Capabilities = Capabilities(),
        lastSeq: Int64 = 0,
        unreadApprovals: Int = 0,
        unread: Bool = false,
        muted: Bool = false,
        additions: Int = 0,
        deletions: Int = 0,
        createdAt: String = "",
        updatedAt: String = "",
        reasoningEffort: String = "",
        archived: Bool = false,
        sourceContext: SessionSourceContext? = nil,
        parentSessionId: String = "",
        pinned: Bool = false,
        role: String = "",
        ephemeral: Bool = false,
        lastTurnHarness: String = "",
        usedHarnesses: [String] = [],
        lastCompletedAt: String? = nil
    ) {
        self.id = id
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.hostId = hostId
        self.title = title
        self.harness = harness
        self.model = model
        self.accessMode = accessMode
        self.status = status
        self.capabilities = capabilities
        self.lastSeq = lastSeq
        self.unreadApprovals = unreadApprovals
        self.unread = unread
        self.muted = muted
        self.additions = additions
        self.deletions = deletions
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.reasoningEffort = reasoningEffort
        self.archived = archived
        self.sourceContext = sourceContext
        self.parentSessionId = parentSessionId
        self.pinned = pinned
        self.role = role
        self.ephemeral = ephemeral
        self.lastTurnHarness = lastTurnHarness
        self.usedHarnesses = usedHarnesses
        self.lastCompletedAt = lastCompletedAt
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case projectId = "project_id"
        case worktreeId = "worktree_id"
        case hostId = "host_id"
        case title, harness, model
        case accessMode = "access_mode"
        case status, capabilities
        case lastSeq = "last_seq"
        case unreadApprovals = "unread_approvals"
        case unread, muted, additions, deletions
        case createdAt = "created_at"
        case updatedAt = "updated_at"
        case reasoningEffort = "reasoning_effort"
        case archived
        case sourceContext = "source_context"
        case parentSessionId = "parent_session_id"
        case pinned, role, ephemeral
        case lastTurnHarness = "last_turn_harness"
        case usedHarnesses = "used_harnesses"
        case lastCompletedAt = "last_completed_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        projectId = c.decodeString(.projectId)
        worktreeId = c.decodeString(.worktreeId)
        hostId = c.decodeString(.hostId)
        title = c.decodeString(.title)
        harness = c.decodeString(.harness)
        model = c.decodeString(.model)
        accessMode = c.decodeString(.accessMode, default: ProtocolConstants.accessFullAuto)
        status = c.decodeString(.status, default: ProtocolConstants.sessionIdle)
        capabilities = (try? c.decodeIfPresent(Capabilities.self, forKey: .capabilities)) ?? Capabilities()
        lastSeq = c.decodeInt64(.lastSeq)
        unreadApprovals = c.decodeInt(.unreadApprovals)
        unread = c.decodeBool(.unread)
        muted = c.decodeBool(.muted)
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        createdAt = c.decodeString(.createdAt)
        updatedAt = c.decodeString(.updatedAt)
        reasoningEffort = c.decodeString(.reasoningEffort)
        archived = c.decodeBool(.archived)
        sourceContext = try? c.decodeIfPresent(SessionSourceContext.self, forKey: .sourceContext)
        parentSessionId = c.decodeString(.parentSessionId)
        pinned = c.decodeBool(.pinned)
        role = c.decodeString(.role)
        ephemeral = c.decodeBool(.ephemeral)
        lastTurnHarness = c.decodeString(.lastTurnHarness)
        usedHarnesses = c.decodeArray(.usedHarnesses)
        lastCompletedAt = c.decodeOptionalString(.lastCompletedAt)
    }
}

public struct TurnSummary: Codable, Sendable, Equatable {
    public var turnId: String
    public var stopReason: String
    public var durationMs: Int64
    public var usage: TokenUsage?
    public var completed: Bool
    public var startedAt: String
    public var firstTokenAt: String
    public var lastTokenAt: String
    public var activeStreamMs: Int64
    public var streamedTokenUnits: Int64
    public var estimatedOutputTokens: Int64
    public var liveTokensPerSec: Double
    public var model: String
    public var completedSeq: Int64
    public var completedAt: String
    public var lastActivityAt: String

    public init(
        turnId: String = "",
        stopReason: String = "",
        durationMs: Int64 = 0,
        usage: TokenUsage? = nil,
        completed: Bool = false,
        startedAt: String = "",
        firstTokenAt: String = "",
        lastTokenAt: String = "",
        activeStreamMs: Int64 = 0,
        streamedTokenUnits: Int64 = 0,
        estimatedOutputTokens: Int64 = 0,
        liveTokensPerSec: Double = 0,
        model: String = "",
        completedSeq: Int64 = 0,
        completedAt: String = "",
        lastActivityAt: String = ""
    ) {
        self.turnId = turnId
        self.stopReason = stopReason
        self.durationMs = durationMs
        self.usage = usage
        self.completed = completed
        self.startedAt = startedAt
        self.firstTokenAt = firstTokenAt
        self.lastTokenAt = lastTokenAt
        self.activeStreamMs = activeStreamMs
        self.streamedTokenUnits = streamedTokenUnits
        self.estimatedOutputTokens = estimatedOutputTokens
        self.liveTokensPerSec = liveTokensPerSec
        self.model = model
        self.completedSeq = completedSeq
        self.completedAt = completedAt
        self.lastActivityAt = lastActivityAt
    }

    private enum CodingKeys: String, CodingKey {
        case turnId = "turn_id"
        case stopReason = "stop_reason"
        case durationMs = "duration_ms"
        case usage, completed
        case startedAt = "started_at"
        case firstTokenAt = "first_token_at"
        case lastTokenAt = "last_token_at"
        case activeStreamMs = "active_stream_ms"
        case streamedTokenUnits = "streamed_token_units"
        case estimatedOutputTokens = "estimated_output_tokens"
        case liveTokensPerSec = "live_tokens_per_sec"
        case model
        case completedSeq = "completed_seq"
        case completedAt = "completed_at"
        case lastActivityAt = "last_activity_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        turnId = c.decodeString(.turnId)
        stopReason = c.decodeString(.stopReason)
        durationMs = c.decodeInt64(.durationMs)
        usage = try? c.decodeIfPresent(TokenUsage.self, forKey: .usage)
        completed = c.decodeBool(.completed)
        startedAt = c.decodeString(.startedAt)
        firstTokenAt = c.decodeString(.firstTokenAt)
        lastTokenAt = c.decodeString(.lastTokenAt)
        activeStreamMs = c.decodeInt64(.activeStreamMs)
        streamedTokenUnits = c.decodeInt64(.streamedTokenUnits)
        estimatedOutputTokens = c.decodeInt64(.estimatedOutputTokens)
        liveTokensPerSec = c.decodeDouble(.liveTokensPerSec)
        model = c.decodeString(.model)
        completedSeq = c.decodeInt64(.completedSeq)
        completedAt = c.decodeString(.completedAt)
        lastActivityAt = c.decodeString(.lastActivityAt)
    }
}

public struct TurnMetrics: Codable, Sendable, Equatable {
    public var tokensPerSec: Double
    public var totalTokens: Int64
    public var inputTokens: Int64
    public var outputTokens: Int64
    public var reasoningTokens: Int64
    public var cachedTokens: Int64
    public var cacheWriteTokens: Int64
    public var durationMs: Int64
    public var activeStreamMs: Int64
    public var ttftMs: Int64
    public var isLive: Bool
    public var isEstimated: Bool

    public var hasDisplayData: Bool {
        totalTokens > 0 || tokensPerSec > 0 || durationMs > 0
    }

    public init(
        tokensPerSec: Double = 0,
        totalTokens: Int64 = 0,
        inputTokens: Int64 = 0,
        outputTokens: Int64 = 0,
        reasoningTokens: Int64 = 0,
        cachedTokens: Int64 = 0,
        cacheWriteTokens: Int64 = 0,
        durationMs: Int64 = 0,
        activeStreamMs: Int64 = 0,
        ttftMs: Int64 = 0,
        isLive: Bool = false,
        isEstimated: Bool = false
    ) {
        self.tokensPerSec = tokensPerSec
        self.totalTokens = totalTokens
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.reasoningTokens = reasoningTokens
        self.cachedTokens = cachedTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.durationMs = durationMs
        self.activeStreamMs = activeStreamMs
        self.ttftMs = ttftMs
        self.isLive = isLive
        self.isEstimated = isEstimated
    }

    private enum CodingKeys: String, CodingKey {
        case tokensPerSec = "tokens_per_sec"
        case totalTokens = "total_tokens"
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case reasoningTokens = "reasoning_tokens"
        case cachedTokens = "cached_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case durationMs = "duration_ms"
        case activeStreamMs = "active_stream_ms"
        case ttftMs = "ttft_ms"
        case isLive = "is_live"
        case isEstimated = "is_estimated"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        tokensPerSec = c.decodeDouble(.tokensPerSec)
        totalTokens = c.decodeInt64(.totalTokens)
        inputTokens = c.decodeInt64(.inputTokens)
        outputTokens = c.decodeInt64(.outputTokens)
        reasoningTokens = c.decodeInt64(.reasoningTokens)
        cachedTokens = c.decodeInt64(.cachedTokens)
        cacheWriteTokens = c.decodeInt64(.cacheWriteTokens)
        durationMs = c.decodeInt64(.durationMs)
        activeStreamMs = c.decodeInt64(.activeStreamMs)
        ttftMs = c.decodeInt64(.ttftMs)
        isLive = c.decodeBool(.isLive)
        isEstimated = c.decodeBool(.isEstimated)
    }
}

public struct ContextWindowUsage: Codable, Sendable, Equatable {
    public var usedTokens: Int64
    public var maxTokens: Int64
    public var ratio: Double
    public var percent: Double
    public var level: String
    public var modelId: String
    public var isEstimated: Bool
    public var isLive: Bool

    public var isValid: Bool { maxTokens > 0 }
    public var remainingTokens: Int64 { isValid ? max(maxTokens - usedTokens, 0) : 0 }

    public init(
        usedTokens: Int64 = 0,
        maxTokens: Int64 = 0,
        ratio: Double = 0,
        percent: Double = 0,
        level: String = "normal",
        modelId: String = "",
        isEstimated: Bool = false,
        isLive: Bool = false
    ) {
        self.usedTokens = usedTokens
        self.maxTokens = maxTokens
        self.ratio = ratio
        self.percent = percent
        self.level = level
        self.modelId = modelId
        self.isEstimated = isEstimated
        self.isLive = isLive
    }

    private enum CodingKeys: String, CodingKey {
        case usedTokens = "used_tokens"
        case maxTokens = "max_tokens"
        case ratio, percent, level
        case modelId = "model_id"
        case isEstimated = "is_estimated"
        case isLive = "is_live"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        usedTokens = c.decodeInt64(.usedTokens)
        maxTokens = c.decodeInt64(.maxTokens)
        ratio = c.decodeDouble(.ratio)
        percent = c.decodeDouble(.percent)
        level = c.decodeString(.level, default: "normal")
        modelId = c.decodeString(.modelId)
        isEstimated = c.decodeBool(.isEstimated)
        isLive = c.decodeBool(.isLive)
    }
}

public struct CollabBriefSection: Codable, Sendable, Equatable {
    public var kind: String
    public var heading: String
    public var body: String

    public init(kind: String = "", heading: String = "", body: String = "") {
        self.kind = kind
        self.heading = heading
        self.body = body
    }

    private enum CodingKeys: String, CodingKey { case kind, heading, body }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = c.decodeString(.kind)
        heading = c.decodeString(.heading)
        body = c.decodeString(.body)
    }
}

public struct CollabSubTask: Codable, Sendable, Equatable {
    public var name: String
    public var agent: String
    public var task: String

    public init(name: String = "", agent: String = "", task: String = "") {
        self.name = name
        self.agent = agent
        self.task = task
    }

    private enum CodingKeys: String, CodingKey { case name, agent, task }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = c.decodeString(.name)
        agent = c.decodeString(.agent)
        task = c.decodeString(.task)
    }
}

public struct CollabUpdate: Codable, Sendable, Equatable {
    public var text: String
    public var at: String

    public init(text: String = "", at: String = "") {
        self.text = text
        self.at = at
    }

    private enum CodingKeys: String, CodingKey { case text, at }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        text = c.decodeString(.text)
        at = c.decodeString(.at)
    }
}

public struct CollabFollowUp: Codable, Sendable, Equatable {
    public var itemId: String
    public var text: String
    public var at: String

    public init(itemId: String = "", text: String = "", at: String = "") {
        self.itemId = itemId
        self.text = text
        self.at = at
    }

    private enum CodingKeys: String, CodingKey {
        case itemId = "item_id"
        case text, at
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        itemId = c.decodeString(.itemId)
        text = c.decodeString(.text)
        at = c.decodeString(.at)
    }
}

public struct SubagentTelemetry: Codable, Sendable, Equatable {
    public var costUsd: Double
    public var costSource: String
    public var tokensPerSec: Double
    public var throughputTier: String
    public var totalTokens: Int64
    public var inputTokens: Int64
    public var outputTokens: Int64
    public var reasoningTokens: Int64
    public var cachedTokens: Int64
    public var cacheWriteTokens: Int64
    public var durationMs: Int64
    public var activeStreamMs: Int64
    public var ttftMs: Int64

    public init(
        costUsd: Double = 0,
        costSource: String = "",
        tokensPerSec: Double = 0,
        throughputTier: String = "",
        totalTokens: Int64 = 0,
        inputTokens: Int64 = 0,
        outputTokens: Int64 = 0,
        reasoningTokens: Int64 = 0,
        cachedTokens: Int64 = 0,
        cacheWriteTokens: Int64 = 0,
        durationMs: Int64 = 0,
        activeStreamMs: Int64 = 0,
        ttftMs: Int64 = 0
    ) {
        self.costUsd = costUsd
        self.costSource = costSource
        self.tokensPerSec = tokensPerSec
        self.throughputTier = throughputTier
        self.totalTokens = totalTokens
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.reasoningTokens = reasoningTokens
        self.cachedTokens = cachedTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.durationMs = durationMs
        self.activeStreamMs = activeStreamMs
        self.ttftMs = ttftMs
    }

    private enum CodingKeys: String, CodingKey {
        case costUsd = "cost_usd"
        case costSource = "cost_source"
        case tokensPerSec = "tokens_per_sec"
        case throughputTier = "throughput_tier"
        case totalTokens = "total_tokens"
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case reasoningTokens = "reasoning_tokens"
        case cachedTokens = "cached_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case durationMs = "duration_ms"
        case activeStreamMs = "active_stream_ms"
        case ttftMs = "ttft_ms"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        costUsd = c.decodeDouble(.costUsd)
        costSource = c.decodeString(.costSource)
        tokensPerSec = c.decodeDouble(.tokensPerSec)
        throughputTier = c.decodeString(.throughputTier)
        totalTokens = c.decodeInt64(.totalTokens)
        inputTokens = c.decodeInt64(.inputTokens)
        outputTokens = c.decodeInt64(.outputTokens)
        reasoningTokens = c.decodeInt64(.reasoningTokens)
        cachedTokens = c.decodeInt64(.cachedTokens)
        cacheWriteTokens = c.decodeInt64(.cacheWriteTokens)
        durationMs = c.decodeInt64(.durationMs)
        activeStreamMs = c.decodeInt64(.activeStreamMs)
        ttftMs = c.decodeInt64(.ttftMs)
    }
}

public struct SubagentCollabItem: Codable, Sendable, Equatable {
    public var kind: String
    public var childSessionId: String
    public var role: String
    public var harness: String
    public var displayName: String
    public var nameSource: String
    public var monogram: String
    public var ordinal: Int
    public var toneIndex: Int
    public var summary: String
    public var brief: String
    public var briefSections: [CollabBriefSection]
    public var briefTruncated: Bool
    public var briefOriginalBytes: Int
    public var subTasks: [CollabSubTask]
    public var typeCode: String
    public var typeRaw: String
    public var modelCode: String
    public var modelRaw: String
    public var modelDisplay: String
    public var effort: String
    public var ephemeral: Bool
    public var workspaceCode: String
    public var phase: String
    public var conversationId: String
    public var updates: [CollabUpdate]
    public var handoff: String
    public var followUps: [CollabFollowUp]
    public var recipient: String
    public var linkedItemId: String
    public var metrics: SubagentTelemetry?

    public init(
        kind: String = "",
        childSessionId: String = "",
        role: String = "",
        harness: String = "",
        displayName: String = "",
        nameSource: String = "",
        monogram: String = "",
        ordinal: Int = 0,
        toneIndex: Int = 0,
        summary: String = "",
        brief: String = "",
        briefSections: [CollabBriefSection] = [],
        briefTruncated: Bool = false,
        briefOriginalBytes: Int = 0,
        subTasks: [CollabSubTask] = [],
        typeCode: String = "",
        typeRaw: String = "",
        modelCode: String = "",
        modelRaw: String = "",
        modelDisplay: String = "",
        effort: String = "",
        ephemeral: Bool = false,
        workspaceCode: String = "",
        phase: String = "",
        conversationId: String = "",
        updates: [CollabUpdate] = [],
        handoff: String = "",
        followUps: [CollabFollowUp] = [],
        recipient: String = "",
        linkedItemId: String = "",
        metrics: SubagentTelemetry? = nil
    ) {
        self.kind = kind
        self.childSessionId = childSessionId
        self.role = role
        self.harness = harness
        self.displayName = displayName
        self.nameSource = nameSource
        self.monogram = monogram
        self.ordinal = ordinal
        self.toneIndex = toneIndex
        self.summary = summary
        self.brief = brief
        self.briefSections = briefSections
        self.briefTruncated = briefTruncated
        self.briefOriginalBytes = briefOriginalBytes
        self.subTasks = subTasks
        self.typeCode = typeCode
        self.typeRaw = typeRaw
        self.modelCode = modelCode
        self.modelRaw = modelRaw
        self.modelDisplay = modelDisplay
        self.effort = effort
        self.ephemeral = ephemeral
        self.workspaceCode = workspaceCode
        self.phase = phase
        self.conversationId = conversationId
        self.updates = updates
        self.handoff = handoff
        self.followUps = followUps
        self.recipient = recipient
        self.linkedItemId = linkedItemId
        self.metrics = metrics
    }

    private enum CodingKeys: String, CodingKey {
        case kind
        case childSessionId = "child_session_id"
        case role, harness
        case displayName = "display_name"
        case nameSource = "name_source"
        case monogram, ordinal
        case toneIndex = "tone_index"
        case summary, brief
        case briefSections = "brief_sections"
        case briefTruncated = "brief_truncated"
        case briefOriginalBytes = "brief_original_bytes"
        case subTasks = "sub_tasks"
        case typeCode = "type_code"
        case typeRaw = "type_raw"
        case modelCode = "model_code"
        case modelRaw = "model_raw"
        case modelDisplay = "model_display"
        case effort, ephemeral
        case workspaceCode = "workspace_code"
        case phase
        case conversationId = "conversation_id"
        case updates, handoff
        case followUps = "follow_ups"
        case recipient
        case linkedItemId = "linked_item_id"
        case metrics
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = c.decodeString(.kind)
        childSessionId = c.decodeString(.childSessionId)
        role = c.decodeString(.role)
        harness = c.decodeString(.harness)
        displayName = c.decodeString(.displayName)
        nameSource = c.decodeString(.nameSource)
        monogram = c.decodeString(.monogram)
        ordinal = c.decodeInt(.ordinal)
        toneIndex = c.decodeInt(.toneIndex)
        summary = c.decodeString(.summary)
        brief = c.decodeString(.brief)
        briefSections = c.decodeArray(.briefSections)
        briefTruncated = c.decodeBool(.briefTruncated)
        briefOriginalBytes = c.decodeInt(.briefOriginalBytes)
        subTasks = c.decodeArray(.subTasks)
        typeCode = c.decodeString(.typeCode)
        typeRaw = c.decodeString(.typeRaw)
        modelCode = c.decodeString(.modelCode)
        modelRaw = c.decodeString(.modelRaw)
        modelDisplay = c.decodeString(.modelDisplay)
        effort = c.decodeString(.effort)
        ephemeral = c.decodeBool(.ephemeral)
        workspaceCode = c.decodeString(.workspaceCode)
        phase = c.decodeString(.phase)
        conversationId = c.decodeString(.conversationId)
        updates = c.decodeArray(.updates)
        handoff = c.decodeString(.handoff)
        followUps = c.decodeArray(.followUps)
        recipient = c.decodeString(.recipient)
        linkedItemId = c.decodeString(.linkedItemId)
        metrics = try? c.decodeIfPresent(SubagentTelemetry.self, forKey: .metrics)
    }
}

public struct ColleagueLedgerEntry: Codable, Sendable, Equatable, Identifiable {
    public var id: String { key }
    public var key: String
    public var displayName: String
    public var monogram: String
    public var toneIndex: Int
    public var harness: String
    public var role: String
    public var phase: String
    public var childSessionId: String
    public var summary: String
    public var updatedAt: String

    public init(
        key: String = "",
        displayName: String = "",
        monogram: String = "",
        toneIndex: Int = 0,
        harness: String = "",
        role: String = "",
        phase: String = "",
        childSessionId: String = "",
        summary: String = "",
        updatedAt: String = ""
    ) {
        self.key = key
        self.displayName = displayName
        self.monogram = monogram
        self.toneIndex = toneIndex
        self.harness = harness
        self.role = role
        self.phase = phase
        self.childSessionId = childSessionId
        self.summary = summary
        self.updatedAt = updatedAt
    }

    private enum CodingKeys: String, CodingKey {
        case key
        case displayName = "display_name"
        case monogram
        case toneIndex = "tone_index"
        case harness, role, phase
        case childSessionId = "child_session_id"
        case summary
        case updatedAt = "updated_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        key = c.decodeString(.key)
        displayName = c.decodeString(.displayName)
        monogram = c.decodeString(.monogram)
        toneIndex = c.decodeInt(.toneIndex)
        harness = c.decodeString(.harness)
        role = c.decodeString(.role)
        phase = c.decodeString(.phase)
        childSessionId = c.decodeString(.childSessionId)
        summary = c.decodeString(.summary)
        updatedAt = c.decodeString(.updatedAt)
    }
}

public struct ActivityItem: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var turnId: String
    public var seq: Int64
    public var category: String
    public var accessKind: String
    public var kind: String
    public var name: String
    public var title: String
    public var command: String
    public var summary: String
    public var inputText: String
    public var output: String
    public var locations: [FileLocation]
    public var filePaths: [String]
    public var additions: Int
    public var deletions: Int
    public var status: String
    public var approvalDecision: String
    public var active: Bool
    public var startedAt: String
    public var updatedAt: String
    public var durationMs: Int64
    public var collab: SubagentCollabItem?

    public init(
        id: String = "",
        turnId: String = "",
        seq: Int64 = 0,
        category: String = ProtocolConstants.activityCategoryTool,
        accessKind: String = "",
        kind: String = "",
        name: String = "",
        title: String = "",
        command: String = "",
        summary: String = "",
        inputText: String = "",
        output: String = "",
        locations: [FileLocation] = [],
        filePaths: [String] = [],
        additions: Int = 0,
        deletions: Int = 0,
        status: String = "",
        approvalDecision: String = "",
        active: Bool = false,
        startedAt: String = "",
        updatedAt: String = "",
        durationMs: Int64 = 0,
        collab: SubagentCollabItem? = nil
    ) {
        self.id = id
        self.turnId = turnId
        self.seq = seq
        self.category = category
        self.accessKind = accessKind
        self.kind = kind
        self.name = name
        self.title = title
        self.command = command
        self.summary = summary
        self.inputText = inputText
        self.output = output
        self.locations = locations
        self.filePaths = filePaths
        self.additions = additions
        self.deletions = deletions
        self.status = status
        self.approvalDecision = approvalDecision
        self.active = active
        self.startedAt = startedAt
        self.updatedAt = updatedAt
        self.durationMs = durationMs
        self.collab = collab
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case turnId = "turn_id"
        case seq, category
        case accessKind = "access_kind"
        case kind, name, title, command, summary
        case inputText = "input_text"
        case output, locations
        case filePaths = "file_paths"
        case additions, deletions, status
        case approvalDecision = "approval_decision"
        case active
        case startedAt = "started_at"
        case updatedAt = "updated_at"
        case durationMs = "duration_ms"
        case collab
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        turnId = c.decodeString(.turnId)
        seq = c.decodeInt64(.seq)
        category = c.decodeString(.category, default: ProtocolConstants.activityCategoryTool)
        accessKind = c.decodeString(.accessKind)
        kind = c.decodeString(.kind)
        name = c.decodeString(.name)
        title = c.decodeString(.title)
        command = c.decodeString(.command)
        summary = c.decodeString(.summary)
        inputText = c.decodeString(.inputText)
        output = c.decodeString(.output)
        locations = c.decodeArray(.locations)
        filePaths = c.decodeArray(.filePaths)
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        status = c.decodeString(.status)
        approvalDecision = c.decodeString(.approvalDecision)
        active = c.decodeBool(.active)
        startedAt = c.decodeString(.startedAt)
        updatedAt = c.decodeString(.updatedAt)
        durationMs = c.decodeInt64(.durationMs)
        collab = try? c.decodeIfPresent(SubagentCollabItem.self, forKey: .collab)
    }
}

public struct ActivitySummary: Codable, Sendable, Equatable {
    public var commandCount: Int
    public var toolCount: Int
    public var editedFileCount: Int
    public var subagentCount: Int
    public var totalCount: Int
    public var activeCount: Int
    public var activeCommandCount: Int
    public var failedCount: Int
    public var editedFiles: [String]
    public var items: [ActivityItem]

    public var hasActivity: Bool { totalCount > 0 || !items.isEmpty }

    public func activeItems() -> [ActivityItem] {
        activeCount == 0 || items.isEmpty ? [] : items.filter(\.active)
    }

    public func subagentItems() -> [ActivityItem] {
        if subagentCount == 0 || items.isEmpty { return [] }
        return items.filter {
            $0.category == ProtocolConstants.activityCategorySubagent &&
                $0.collab?.kind != ProtocolConstants.collabKindFollowup
        }
    }

    public init(
        commandCount: Int = 0,
        toolCount: Int = 0,
        editedFileCount: Int = 0,
        subagentCount: Int = 0,
        totalCount: Int = 0,
        activeCount: Int = 0,
        activeCommandCount: Int = 0,
        failedCount: Int = 0,
        editedFiles: [String] = [],
        items: [ActivityItem] = []
    ) {
        self.commandCount = commandCount
        self.toolCount = toolCount
        self.editedFileCount = editedFileCount
        self.subagentCount = subagentCount
        self.totalCount = totalCount
        self.activeCount = activeCount
        self.activeCommandCount = activeCommandCount
        self.failedCount = failedCount
        self.editedFiles = editedFiles
        self.items = items
    }

    private enum CodingKeys: String, CodingKey {
        case commandCount = "command_count"
        case toolCount = "tool_count"
        case editedFileCount = "edited_file_count"
        case subagentCount = "subagent_count"
        case totalCount = "total_count"
        case activeCount = "active_count"
        case activeCommandCount = "active_command_count"
        case failedCount = "failed_count"
        case editedFiles = "edited_files"
        case items
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        commandCount = c.decodeInt(.commandCount)
        toolCount = c.decodeInt(.toolCount)
        editedFileCount = c.decodeInt(.editedFileCount)
        subagentCount = c.decodeInt(.subagentCount)
        totalCount = c.decodeInt(.totalCount)
        activeCount = c.decodeInt(.activeCount)
        activeCommandCount = c.decodeInt(.activeCommandCount)
        failedCount = c.decodeInt(.failedCount)
        editedFiles = c.decodeArray(.editedFiles)
        items = c.decodeArray(.items)
    }
}

public struct SessionTimeline: Codable, Sendable, Equatable {
    public var sessionId: String
    public var messages: [TimelineMessage]
    public var thoughts: [ThoughtBlock]
    public var workLog: [WorkLogPayload]
    public var toolCalls: [ToolCallState]
    public var activitySummary: ActivitySummary?
    public var optimistic: [OptimisticMessage]
    public var turns: [String: TurnSummary]
    public var lastError: SessionErrorPayload?
    public var peerMessages: [PeerMessage]
    public var queuedTurns: [QueuedTurn]
    public var timelineIncomplete: Bool

    public init(
        sessionId: String = "",
        messages: [TimelineMessage] = [],
        thoughts: [ThoughtBlock] = [],
        workLog: [WorkLogPayload] = [],
        toolCalls: [ToolCallState] = [],
        activitySummary: ActivitySummary? = nil,
        optimistic: [OptimisticMessage] = [],
        turns: [String: TurnSummary] = [:],
        lastError: SessionErrorPayload? = nil,
        peerMessages: [PeerMessage] = [],
        queuedTurns: [QueuedTurn] = [],
        timelineIncomplete: Bool = false
    ) {
        self.sessionId = sessionId
        self.messages = messages
        self.thoughts = thoughts
        self.workLog = workLog
        self.toolCalls = toolCalls
        self.activitySummary = activitySummary
        self.optimistic = optimistic
        self.turns = turns
        self.lastError = lastError
        self.peerMessages = peerMessages
        self.queuedTurns = queuedTurns
        self.timelineIncomplete = timelineIncomplete
    }

    private enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case messages, thoughts
        case workLog = "work_log"
        case toolCalls = "tool_calls"
        case activitySummary = "activity_summary"
        case optimistic, turns
        case lastError = "last_error"
        case peerMessages = "peer_messages"
        case queuedTurns = "queued_turns"
        case timelineIncomplete = "timeline_incomplete"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = c.decodeString(.sessionId)
        messages = c.decodeArray(.messages)
        thoughts = c.decodeArray(.thoughts)
        workLog = c.decodeArray(.workLog)
        toolCalls = c.decodeArray(.toolCalls)
        activitySummary = try? c.decodeIfPresent(ActivitySummary.self, forKey: .activitySummary)
        optimistic = c.decodeArray(.optimistic)
        turns = c.decodeDict(.turns)
        lastError = try? c.decodeIfPresent(SessionErrorPayload.self, forKey: .lastError)
        peerMessages = c.decodeArray(.peerMessages)
        queuedTurns = c.decodeArray(.queuedTurns)
        timelineIncomplete = c.decodeBool(.timelineIncomplete)
    }
}

public struct SessionDigest: Codable, Sendable, Equatable, Identifiable {
    public var id: String { sessionId }
    public var sessionId: String
    public var lastSeq: Int64
    public var status: String
    public var title: String
    public var summary: String
    public var activeTool: String
    public var pendingApproval: ApprovalRequest?
    public var additions: Int
    public var deletions: Int
    public var updatedAt: String
    public var overlapCount: Int
    public var unreadPeerCount: Int
    public var role: String
    public var ephemeral: Bool
    public var lastTurnHarness: String
    public var usedHarnesses: [String]
    public var lastCompletedAt: String?

    public init(
        sessionId: String = "",
        lastSeq: Int64 = 0,
        status: String = ProtocolConstants.sessionIdle,
        title: String = "",
        summary: String = "",
        activeTool: String = "",
        pendingApproval: ApprovalRequest? = nil,
        additions: Int = 0,
        deletions: Int = 0,
        updatedAt: String = "",
        overlapCount: Int = 0,
        unreadPeerCount: Int = 0,
        role: String = "",
        ephemeral: Bool = false,
        lastTurnHarness: String = "",
        usedHarnesses: [String] = [],
        lastCompletedAt: String? = nil
    ) {
        self.sessionId = sessionId
        self.lastSeq = lastSeq
        self.status = status
        self.title = title
        self.summary = summary
        self.activeTool = activeTool
        self.pendingApproval = pendingApproval
        self.additions = additions
        self.deletions = deletions
        self.updatedAt = updatedAt
        self.overlapCount = overlapCount
        self.unreadPeerCount = unreadPeerCount
        self.role = role
        self.ephemeral = ephemeral
        self.lastTurnHarness = lastTurnHarness
        self.usedHarnesses = usedHarnesses
        self.lastCompletedAt = lastCompletedAt
    }

    private enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case lastSeq = "last_seq"
        case status, title, summary
        case activeTool = "active_tool"
        case pendingApproval = "pending_approval"
        case additions, deletions
        case updatedAt = "updated_at"
        case overlapCount = "overlap_count"
        case unreadPeerCount = "unread_peer_count"
        case role, ephemeral
        case lastTurnHarness = "last_turn_harness"
        case usedHarnesses = "used_harnesses"
        case lastCompletedAt = "last_completed_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = c.decodeString(.sessionId)
        lastSeq = c.decodeInt64(.lastSeq)
        status = c.decodeString(.status, default: ProtocolConstants.sessionIdle)
        title = c.decodeString(.title)
        summary = c.decodeString(.summary)
        activeTool = c.decodeString(.activeTool)
        pendingApproval = try? c.decodeIfPresent(ApprovalRequest.self, forKey: .pendingApproval)
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        updatedAt = c.decodeString(.updatedAt)
        overlapCount = c.decodeInt(.overlapCount)
        unreadPeerCount = c.decodeInt(.unreadPeerCount)
        role = c.decodeString(.role)
        ephemeral = c.decodeBool(.ephemeral)
        lastTurnHarness = c.decodeString(.lastTurnHarness)
        usedHarnesses = c.decodeArray(.usedHarnesses)
        lastCompletedAt = c.decodeOptionalString(.lastCompletedAt)
    }
}

public struct StateSnapshot: Codable, Sendable, Equatable {
    public var hosts: [HostState]
    public var projects: [Project]
    public var worktrees: [String: [WorktreeInfo]]
    public var sessions: [String: Session]
    public var timelines: [String: SessionTimeline]
    public var diffs: [String: DiffUpdatedPayload]
    public var plans: [String: [PlanStep]]
    public var approvals: [String: [ApprovalRequest]]
    public var branches: [String: [BranchRef]]
    public var worktreeFiles: [String: [String]]
    public var sessionCommands: [String: [SlashCommand]]
    public var peerOverlaps: [String: [FileOverlap]]
    public var peerPresences: [String: PeerPresence]
    public var peerPolicies: [String: PeerPolicy]

    public func allApprovals() -> [ApprovalRequest] {
        approvals.values
            .flatMap { $0 }
            .sorted { a, b in
                let ta = parseIsoTimestampMs(a.createdAt)
                let tb = parseIsoTimestampMs(b.createdAt)
                switch (ta, tb) {
                case let (ma?, mb?):
                    if ma != mb { return ma < mb }
                case (_?, nil):
                    return true
                case (nil, _?):
                    return false
                case (nil, nil):
                    break
                }
                if a.createdAt != b.createdAt { return a.createdAt < b.createdAt }
                return a.approvalId < b.approvalId
            }
    }

    public func diffForWorktree(_ worktreeId: String) -> DiffUpdatedPayload? {
        let trimmed = worktreeId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        return diffs[trimmed] ?? diffs.values.first(where: { $0.worktreeId == trimmed })
    }

    public func overlapsForSession(_ sessionId: String) -> [FileOverlap] {
        let sid = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !sid.isEmpty, !peerOverlaps.isEmpty else { return [] }
        let projectId = (sessions[sid]?.projectId.trimmingCharacters(in: .whitespacesAndNewlines))
            .flatMap { $0.isEmpty ? nil : $0 }
            ?? peerPresences[sid]?.projectId.trimmingCharacters(in: .whitespacesAndNewlines)
            ?? ""
        let candidates = projectId.isEmpty
            ? peerOverlaps.values.flatMap { $0 }
            : (peerOverlaps[projectId] ?? [])
        return candidates
            .filter { $0.sessionIds.contains(sid) }
            .sorted { a, b in
                if a.filePath != b.filePath { return a.filePath < b.filePath }
                return a.detectedAt < b.detectedAt
            }
    }

    public func peerPolicyForProject(hostId: String, projectId: String) -> PeerPolicy? {
        let pid = projectId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !pid.isEmpty, let policy = peerPolicies[pid] { return policy }
        let hid = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !hid.isEmpty, let policy = peerPolicies[hid] { return policy }
        return nil
    }

    public init(
        hosts: [HostState] = [],
        projects: [Project] = [],
        worktrees: [String: [WorktreeInfo]] = [:],
        sessions: [String: Session] = [:],
        timelines: [String: SessionTimeline] = [:],
        diffs: [String: DiffUpdatedPayload] = [:],
        plans: [String: [PlanStep]] = [:],
        approvals: [String: [ApprovalRequest]] = [:],
        branches: [String: [BranchRef]] = [:],
        worktreeFiles: [String: [String]] = [:],
        sessionCommands: [String: [SlashCommand]] = [:],
        peerOverlaps: [String: [FileOverlap]] = [:],
        peerPresences: [String: PeerPresence] = [:],
        peerPolicies: [String: PeerPolicy] = [:]
    ) {
        self.hosts = hosts
        self.projects = projects
        self.worktrees = worktrees
        self.sessions = sessions
        self.timelines = timelines
        self.diffs = diffs
        self.plans = plans
        self.approvals = approvals
        self.branches = branches
        self.worktreeFiles = worktreeFiles
        self.sessionCommands = sessionCommands
        self.peerOverlaps = peerOverlaps
        self.peerPresences = peerPresences
        self.peerPolicies = peerPolicies
    }

    private enum CodingKeys: String, CodingKey {
        case hosts, projects, worktrees, sessions, timelines, diffs, plans, approvals, branches
        case worktreeFiles = "worktree_files"
        case sessionCommands = "session_commands"
        case peerOverlaps = "peer_overlaps"
        case peerPresences = "peer_presences"
        case peerPolicies = "peer_policies"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hosts = c.decodeArray(.hosts)
        projects = c.decodeArray(.projects)
        worktrees = c.decodeListDict(.worktrees)
        sessions = c.decodeDict(.sessions)
        timelines = c.decodeDict(.timelines)
        diffs = c.decodeDict(.diffs)
        plans = c.decodeListDict(.plans)
        approvals = c.decodeListDict(.approvals)
        branches = c.decodeListDict(.branches)
        worktreeFiles = c.decodeListDict(.worktreeFiles)
        sessionCommands = c.decodeListDict(.sessionCommands)
        peerOverlaps = c.decodeListDict(.peerOverlaps)
        peerPresences = c.decodeDict(.peerPresences)
        peerPolicies = c.decodeDict(.peerPolicies)
    }
}

public struct SnapshotDeltaEnvelope: Codable, Sendable, Equatable {
    // Live Go SnapshotDeltaJSON envelope fields:
    public var partial: Bool
    public var revs: [String: Int64]
    public var changed: [String]
    // Extended incremental envelope fields:
    public var revision: Int64
    public var baseRevision: Int64
    public var full: Bool
    public var snapshot: StateSnapshot?
    public var hosts: [HostState]?
    public var projects: [Project]?
    public var worktrees: [String: [WorktreeInfo]]?
    public var branches: [String: [BranchRef]]?
    public var sessions: [String: Session]?
    public var timelines: [String: SessionTimeline]?
    public var removedSessionIds: [String]
    public var removedTimelineIds: [String]
    public var pendingApprovals: [String: [ApprovalRequest]]?
    public var optimistic: [String: [OptimisticMessage]]?
    public var peerPolicies: [String: PeerPolicy]?
    public var peerPresence: [String: PeerPresence]?
    public var peerOverlaps: [String: [FileOverlap]]?
    public var peerMessages: [String: [PeerMessage]]?

    public func revsJSONString() -> String {
        guard !revs.isEmpty,
              let data = try? JSONEncoder().encode(revs),
              let str = String(data: data, encoding: .utf8) else {
            return "{}"
        }
        return str
    }

    public init(
        partial: Bool = false,
        revs: [String: Int64] = [:],
        changed: [String] = [],
        revision: Int64 = 0,
        baseRevision: Int64 = 0,
        full: Bool = false,
        snapshot: StateSnapshot? = nil,
        hosts: [HostState]? = nil,
        projects: [Project]? = nil,
        worktrees: [String: [WorktreeInfo]]? = nil,
        branches: [String: [BranchRef]]? = nil,
        sessions: [String: Session]? = nil,
        timelines: [String: SessionTimeline]? = nil,
        removedSessionIds: [String] = [],
        removedTimelineIds: [String] = [],
        pendingApprovals: [String: [ApprovalRequest]]? = nil,
        optimistic: [String: [OptimisticMessage]]? = nil,
        peerPolicies: [String: PeerPolicy]? = nil,
        peerPresence: [String: PeerPresence]? = nil,
        peerOverlaps: [String: [FileOverlap]]? = nil,
        peerMessages: [String: [PeerMessage]]? = nil
    ) {
        self.partial = partial
        self.revs = revs
        self.changed = changed
        self.revision = revision
        self.baseRevision = baseRevision
        self.full = full
        self.snapshot = snapshot
        self.hosts = hosts
        self.projects = projects
        self.worktrees = worktrees
        self.branches = branches
        self.sessions = sessions
        self.timelines = timelines
        self.removedSessionIds = removedSessionIds
        self.removedTimelineIds = removedTimelineIds
        self.pendingApprovals = pendingApprovals
        self.optimistic = optimistic
        self.peerPolicies = peerPolicies
        self.peerPresence = peerPresence
        self.peerOverlaps = peerOverlaps
        self.peerMessages = peerMessages
    }

    private enum CodingKeys: String, CodingKey {
        case partial, revs, changed
        case revision
        case baseRevision = "base_revision"
        case full, snapshot, hosts, projects, worktrees, branches, sessions, timelines
        case removedSessionIds = "removed_session_ids"
        case removedTimelineIds = "removed_timeline_ids"
        case pendingApprovals = "pending_approvals"
        case optimistic
        case peerPolicies = "peer_policies"
        case peerPresence = "peer_presence"
        case peerOverlaps = "peer_overlaps"
        case peerMessages = "peer_messages"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        partial = c.decodeBool(.partial)
        revs = c.decodeDict(.revs)
        changed = c.decodeArray(.changed)
        revision = c.decodeInt64(.revision)
        baseRevision = c.decodeInt64(.baseRevision)
        full = c.decodeBool(.full)
        snapshot = try? c.decodeIfPresent(StateSnapshot.self, forKey: .snapshot)
        hosts = try? c.decodeIfPresent([HostState].self, forKey: .hosts)
        projects = try? c.decodeIfPresent([Project].self, forKey: .projects)
        worktrees = try? c.decodeIfPresent([String: [WorktreeInfo]].self, forKey: .worktrees)
        branches = try? c.decodeIfPresent([String: [BranchRef]].self, forKey: .branches)
        sessions = try? c.decodeIfPresent([String: Session].self, forKey: .sessions)
        timelines = try? c.decodeIfPresent([String: SessionTimeline].self, forKey: .timelines)
        removedSessionIds = c.decodeArray(.removedSessionIds)
        removedTimelineIds = c.decodeArray(.removedTimelineIds)
        pendingApprovals = try? c.decodeIfPresent([String: [ApprovalRequest]].self, forKey: .pendingApprovals)
        optimistic = try? c.decodeIfPresent([String: [OptimisticMessage]].self, forKey: .optimistic)
        peerPolicies = try? c.decodeIfPresent([String: PeerPolicy].self, forKey: .peerPolicies)
        peerPresence = try? c.decodeIfPresent([String: PeerPresence].self, forKey: .peerPresence)
        peerOverlaps = try? c.decodeIfPresent([String: [FileOverlap]].self, forKey: .peerOverlaps)
        peerMessages = try? c.decodeIfPresent([String: [PeerMessage]].self, forKey: .peerMessages)
    }
}

// MARK: - Layer 1 Presenter DTOs

public struct PeerTurnTriggerDto: Codable, Sendable, Equatable {
    public var messageId: String
    public var fromSessionId: String
    public var fromTitle: String
    public var fromHarness: String
    public var fromBranch: String
    public var kind: String
    public var replyToId: String
    public var body: String
    public var artifacts: [String]
    public var hopDepth: Int
    public var steered: Bool
    public var overlapNotice: Bool

    public init(
        messageId: String = "",
        fromSessionId: String = "",
        fromTitle: String = "",
        fromHarness: String = "",
        fromBranch: String = "",
        kind: String = "",
        replyToId: String = "",
        body: String = "",
        artifacts: [String] = [],
        hopDepth: Int = 0,
        steered: Bool = false,
        overlapNotice: Bool = false
    ) {
        self.messageId = messageId
        self.fromSessionId = fromSessionId
        self.fromTitle = fromTitle
        self.fromHarness = fromHarness
        self.fromBranch = fromBranch
        self.kind = kind
        self.replyToId = replyToId
        self.body = body
        self.artifacts = artifacts
        self.hopDepth = hopDepth
        self.steered = steered
        self.overlapNotice = overlapNotice
    }

    private enum CodingKeys: String, CodingKey {
        case messageId = "message_id"
        case fromSessionId = "from_session_id"
        case fromTitle = "from_title"
        case fromHarness = "from_harness"
        case fromBranch = "from_branch"
        case kind
        case replyToId = "reply_to_id"
        case body, artifacts
        case hopDepth = "hop_depth"
        case steered
        case overlapNotice = "overlap_notice"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        messageId = c.decodeString(.messageId)
        fromSessionId = c.decodeString(.fromSessionId)
        fromTitle = c.decodeString(.fromTitle)
        fromHarness = c.decodeString(.fromHarness)
        fromBranch = c.decodeString(.fromBranch)
        kind = c.decodeString(.kind)
        replyToId = c.decodeString(.replyToId)
        body = c.decodeString(.body)
        artifacts = c.decodeArray(.artifacts)
        hopDepth = c.decodeInt(.hopDepth)
        steered = c.decodeBool(.steered)
        overlapNotice = c.decodeBool(.overlapNotice)
    }
}

public struct TimelineRenderItemDto: Codable, Sendable, Equatable, Identifiable {
    public var id: String { key }
    public var key: String
    public var kind: String
    public var turnId: String
    public var harness: String
    public var message: TimelineMessage?
    public var thoughts: [ThoughtBlock]
    public var toolCalls: [ToolCallState]
    public var activeToolCalls: [ToolCallState]
    public var completedToolCalls: [ToolCallState]
    public var pinnedSubagents: [WorkLogPayload]
    public var regularWorkLogs: [WorkLogPayload]
    public var isStreaming: Bool
    public var isSyntheticPlaceholder: Bool
    public var showDiffSummary: Bool
    public var diffFilesCount: Int
    public var diffAdditions: Int
    public var diffDeletions: Int
    public var stopReason: String
    public var turnMetrics: TurnMetrics?
    public var peerMessage: PeerMessage?
    public var peerTrigger: PeerTurnTriggerDto?
    public var peerDirection: String
    public var peerWokeTurn: Bool
    public var peerSteeredTurn: Bool
    public var peerReplySender: String
    public var peerReplyPreview: String
    public var optimistic: OptimisticMessage?
    public var sessionError: SessionErrorPayload?

    public init(
        key: String = "",
        kind: String = "",
        turnId: String = "",
        harness: String = "",
        message: TimelineMessage? = nil,
        thoughts: [ThoughtBlock] = [],
        toolCalls: [ToolCallState] = [],
        activeToolCalls: [ToolCallState] = [],
        completedToolCalls: [ToolCallState] = [],
        pinnedSubagents: [WorkLogPayload] = [],
        regularWorkLogs: [WorkLogPayload] = [],
        isStreaming: Bool = false,
        isSyntheticPlaceholder: Bool = false,
        showDiffSummary: Bool = false,
        diffFilesCount: Int = 0,
        diffAdditions: Int = 0,
        diffDeletions: Int = 0,
        stopReason: String = "",
        turnMetrics: TurnMetrics? = nil,
        peerMessage: PeerMessage? = nil,
        peerTrigger: PeerTurnTriggerDto? = nil,
        peerDirection: String = "",
        peerWokeTurn: Bool = false,
        peerSteeredTurn: Bool = false,
        peerReplySender: String = "",
        peerReplyPreview: String = "",
        optimistic: OptimisticMessage? = nil,
        sessionError: SessionErrorPayload? = nil
    ) {
        self.key = key
        self.kind = kind
        self.turnId = turnId
        self.harness = harness
        self.message = message
        self.thoughts = thoughts
        self.toolCalls = toolCalls
        self.activeToolCalls = activeToolCalls
        self.completedToolCalls = completedToolCalls
        self.pinnedSubagents = pinnedSubagents
        self.regularWorkLogs = regularWorkLogs
        self.isStreaming = isStreaming
        self.isSyntheticPlaceholder = isSyntheticPlaceholder
        self.showDiffSummary = showDiffSummary
        self.diffFilesCount = diffFilesCount
        self.diffAdditions = diffAdditions
        self.diffDeletions = diffDeletions
        self.stopReason = stopReason
        self.turnMetrics = turnMetrics
        self.peerMessage = peerMessage
        self.peerTrigger = peerTrigger
        self.peerDirection = peerDirection
        self.peerWokeTurn = peerWokeTurn
        self.peerSteeredTurn = peerSteeredTurn
        self.peerReplySender = peerReplySender
        self.peerReplyPreview = peerReplyPreview
        self.optimistic = optimistic
        self.sessionError = sessionError
    }

    private enum CodingKeys: String, CodingKey {
        case key, kind
        case turnId = "turn_id"
        case harness, message, thoughts
        case toolCalls = "tool_calls"
        case activeToolCalls = "active_tool_calls"
        case completedToolCalls = "completed_tool_calls"
        case pinnedSubagents = "pinned_subagents"
        case regularWorkLogs = "regular_work_logs"
        case isStreaming = "is_streaming"
        case isSyntheticPlaceholder = "is_synthetic_placeholder"
        case showDiffSummary = "show_diff_summary"
        case diffFilesCount = "diff_files_count"
        case diffAdditions = "diff_additions"
        case diffDeletions = "diff_deletions"
        case stopReason = "stop_reason"
        case turnMetrics = "turn_metrics"
        case peerMessage = "peer_message"
        case peerTrigger = "peer_trigger"
        case peerDirection = "peer_direction"
        case peerWokeTurn = "peer_woke_turn"
        case peerSteeredTurn = "peer_steered_turn"
        case peerReplySender = "peer_reply_sender"
        case peerReplyPreview = "peer_reply_preview"
        case optimistic
        case sessionError = "session_error"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        key = c.decodeString(.key)
        kind = c.decodeString(.kind)
        turnId = c.decodeString(.turnId)
        harness = c.decodeString(.harness)
        message = try? c.decodeIfPresent(TimelineMessage.self, forKey: .message)
        thoughts = c.decodeArray(.thoughts)
        toolCalls = c.decodeArray(.toolCalls)
        activeToolCalls = c.decodeArray(.activeToolCalls)
        completedToolCalls = c.decodeArray(.completedToolCalls)
        pinnedSubagents = c.decodeArray(.pinnedSubagents)
        regularWorkLogs = c.decodeArray(.regularWorkLogs)
        isStreaming = c.decodeBool(.isStreaming)
        isSyntheticPlaceholder = c.decodeBool(.isSyntheticPlaceholder)
        showDiffSummary = c.decodeBool(.showDiffSummary)
        diffFilesCount = c.decodeInt(.diffFilesCount)
        diffAdditions = c.decodeInt(.diffAdditions)
        diffDeletions = c.decodeInt(.diffDeletions)
        stopReason = c.decodeString(.stopReason)
        turnMetrics = try? c.decodeIfPresent(TurnMetrics.self, forKey: .turnMetrics)
        peerMessage = try? c.decodeIfPresent(PeerMessage.self, forKey: .peerMessage)
        peerTrigger = try? c.decodeIfPresent(PeerTurnTriggerDto.self, forKey: .peerTrigger)
        peerDirection = c.decodeString(.peerDirection)
        peerWokeTurn = c.decodeBool(.peerWokeTurn)
        peerSteeredTurn = c.decodeBool(.peerSteeredTurn)
        peerReplySender = c.decodeString(.peerReplySender)
        peerReplyPreview = c.decodeString(.peerReplyPreview)
        optimistic = try? c.decodeIfPresent(OptimisticMessage.self, forKey: .optimistic)
        sessionError = try? c.decodeIfPresent(SessionErrorPayload.self, forKey: .sessionError)
    }
}

public struct AttentionEntryDto: Codable, Sendable, Equatable, Identifiable {
    public var id: String { sessionId }
    public var sessionId: String
    public var hostId: String
    public var projectId: String
    public var projectName: String
    public var title: String
    public var harness: String
    public var status: String
    public var sourceBranch: String
    public var reasonKind: String
    public var reasonSummary: String
    public var riskBoundary: String
    public var unreadApprovals: Int
    public var overlapCount: Int
    public var additions: Int
    public var deletions: Int
    public var updatedAt: String
    public var waitingSince: String?
    public var workingSince: String?
    public var lastCompletedAt: String?
    public var unread: Bool
    public var muted: Bool

    public init(
        sessionId: String = "",
        hostId: String = "",
        projectId: String = "",
        projectName: String = "",
        title: String = "",
        harness: String = "",
        status: String = "",
        sourceBranch: String = "",
        reasonKind: String = "",
        reasonSummary: String = "",
        riskBoundary: String = "",
        unreadApprovals: Int = 0,
        overlapCount: Int = 0,
        additions: Int = 0,
        deletions: Int = 0,
        updatedAt: String = "",
        waitingSince: String? = nil,
        workingSince: String? = nil,
        lastCompletedAt: String? = nil,
        unread: Bool = false,
        muted: Bool = false
    ) {
        self.sessionId = sessionId
        self.hostId = hostId
        self.projectId = projectId
        self.projectName = projectName
        self.title = title
        self.harness = harness
        self.status = status
        self.sourceBranch = sourceBranch
        self.reasonKind = reasonKind
        self.reasonSummary = reasonSummary
        self.riskBoundary = riskBoundary
        self.unreadApprovals = unreadApprovals
        self.overlapCount = overlapCount
        self.additions = additions
        self.deletions = deletions
        self.updatedAt = updatedAt
        self.waitingSince = waitingSince
        self.workingSince = workingSince
        self.lastCompletedAt = lastCompletedAt
        self.unread = unread
        self.muted = muted
    }

    private enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case hostId = "host_id"
        case projectId = "project_id"
        case projectName = "project_name"
        case title, harness, status
        case sourceBranch = "source_branch"
        case reasonKind = "reason_kind"
        case reasonSummary = "reason_summary"
        case riskBoundary = "risk_boundary"
        case unreadApprovals = "unread_approvals"
        case overlapCount = "overlap_count"
        case additions, deletions
        case updatedAt = "updated_at"
        case waitingSince = "waiting_since"
        case workingSince = "working_since"
        case lastCompletedAt = "last_completed_at"
        case unread, muted
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = c.decodeString(.sessionId)
        hostId = c.decodeString(.hostId)
        projectId = c.decodeString(.projectId)
        projectName = c.decodeString(.projectName)
        title = c.decodeString(.title)
        harness = c.decodeString(.harness)
        status = c.decodeString(.status)
        sourceBranch = c.decodeString(.sourceBranch)
        reasonKind = c.decodeString(.reasonKind)
        reasonSummary = c.decodeString(.reasonSummary)
        riskBoundary = c.decodeString(.riskBoundary)
        unreadApprovals = c.decodeInt(.unreadApprovals)
        overlapCount = c.decodeInt(.overlapCount)
        additions = c.decodeInt(.additions)
        deletions = c.decodeInt(.deletions)
        updatedAt = c.decodeString(.updatedAt)
        waitingSince = c.decodeOptionalString(.waitingSince)
        workingSince = c.decodeOptionalString(.workingSince)
        lastCompletedAt = c.decodeOptionalString(.lastCompletedAt)
        unread = c.decodeBool(.unread)
        muted = c.decodeBool(.muted)
    }
}

public struct AttentionBucketsDto: Codable, Sendable, Equatable {
    public var needsYou: [AttentionEntryDto]
    public var working: [AttentionEntryDto]
    public var ready: [AttentionEntryDto]
    public var settled: [AttentionEntryDto]

    public init(
        needsYou: [AttentionEntryDto] = [],
        working: [AttentionEntryDto] = [],
        ready: [AttentionEntryDto] = [],
        settled: [AttentionEntryDto] = []
    ) {
        self.needsYou = needsYou
        self.working = working
        self.ready = ready
        self.settled = settled
    }

    private enum CodingKeys: String, CodingKey {
        case needsYou = "needs_you"
        case working, ready, settled
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        needsYou = c.decodeArray(.needsYou)
        working = c.decodeArray(.working)
        ready = c.decodeArray(.ready)
        settled = c.decodeArray(.settled)
    }
}

public enum SessionGroupMode: String, Codable, Sendable, CaseIterable {
    case projects
    case attention
    case status
    case host
    case harness
    case recent

    public static let selectableModes: [SessionGroupMode] = [.projects, .attention, .status, .harness, .recent]
    public static var allCases: [SessionGroupMode] { selectableModes }

    public var wireValue: String { rawValue }

    public static func fromWireValue(_ raw: String?) -> SessionGroupMode {
        let norm = (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if norm == ProtocolConstants.sidebarGroupHost { return .projects }
        return SessionGroupMode(rawValue: norm) ?? .projects
    }
}

public enum SessionSortOrder: String, Codable, Sendable, CaseIterable {
    case updated
    case created

    public var wireValue: String { rawValue }

    public static func fromWireValue(_ raw: String?) -> SessionSortOrder {
        let norm = (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return SessionSortOrder(rawValue: norm) ?? .updated
    }
}

public struct SidebarGroup: Codable, Sendable, Equatable, Identifiable {
    public var id: String { key }
    public var key: String
    public var kind: String
    public var label: String
    public var subtitle: String
    public var projectId: String
    public var hostId: String
    public var harness: String
    public var sessionIds: [String]
    public var totalCount: Int

    public init(
        key: String = "",
        kind: String = "",
        label: String = "",
        subtitle: String = "",
        projectId: String = "",
        hostId: String = "",
        harness: String = "",
        sessionIds: [String] = [],
        totalCount: Int = 0
    ) {
        self.key = key
        self.kind = kind
        self.label = label
        self.subtitle = subtitle
        self.projectId = projectId
        self.hostId = hostId
        self.harness = harness
        self.sessionIds = sessionIds
        self.totalCount = totalCount
    }

    private enum CodingKeys: String, CodingKey {
        case key, kind, label, subtitle
        case projectId = "project_id"
        case hostId = "host_id"
        case harness
        case sessionIds = "session_ids"
        case totalCount = "total_count"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        key = c.decodeString(.key)
        kind = c.decodeString(.kind)
        label = c.decodeString(.label)
        subtitle = c.decodeString(.subtitle)
        projectId = c.decodeString(.projectId)
        hostId = c.decodeString(.hostId)
        harness = c.decodeString(.harness)
        sessionIds = c.decodeArray(.sessionIds)
        totalCount = c.decodeInt(.totalCount)
    }
}

// MARK: - Live Activity & Push

public struct LiveActivityRowDto: Codable, Sendable, Equatable {
    public var sessionId: String
    public var hostName: String
    public var projectName: String
    public var title: String
    public var harness: String
    public var phase: String
    public var updatedAtUnixMs: Int64

    public init(
        sessionId: String = "",
        hostName: String = "",
        projectName: String = "",
        title: String = "",
        harness: String = "",
        phase: String = ProtocolConstants.livePhaseRunning,
        updatedAtUnixMs: Int64 = 0
    ) {
        self.sessionId = sessionId
        self.hostName = hostName
        self.projectName = projectName
        self.title = title
        self.harness = harness
        self.phase = phase
        self.updatedAtUnixMs = updatedAtUnixMs
    }

    private enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case hostName = "host_name"
        case projectName = "project_name"
        case title, harness, phase
        case updatedAtUnixMs = "updated_at_unix_ms"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = c.decodeString(.sessionId)
        hostName = c.decodeString(.hostName)
        projectName = c.decodeString(.projectName)
        title = c.decodeString(.title)
        harness = c.decodeString(.harness)
        phase = c.decodeString(.phase, default: ProtocolConstants.livePhaseRunning)
        updatedAtUnixMs = c.decodeInt64(.updatedAtUnixMs)
    }
}

public struct LiveActivitySnapshotDto: Codable, Sendable, Equatable {
    public var active: Bool
    public var sessionId: String
    public var hostName: String
    public var projectName: String
    public var title: String
    public var harness: String
    public var status: String
    public var activeTool: String
    public var planDone: Int
    public var planTotal: Int
    public var planCurrentStep: String
    public var pendingApprovalCount: Int
    public var topApprovalBoundary: String
    public var topApprovalSummary: String
    public var runningSessionCount: Int
    public var updatedAtUnixMs: Int64
    public var rows: [LiveActivityRowDto]
    public var activeCount: Int
    public var attentionCount: Int
    public var failedCount: Int
    public var primaryPhase: String

    public init(
        active: Bool = false,
        sessionId: String = "",
        hostName: String = "",
        projectName: String = "",
        title: String = "",
        harness: String = "",
        status: String = ProtocolConstants.liveStatusIdle,
        activeTool: String = "",
        planDone: Int = 0,
        planTotal: Int = 0,
        planCurrentStep: String = "",
        pendingApprovalCount: Int = 0,
        topApprovalBoundary: String = "",
        topApprovalSummary: String = "",
        runningSessionCount: Int = 0,
        updatedAtUnixMs: Int64 = 0,
        rows: [LiveActivityRowDto] = [],
        activeCount: Int = 0,
        attentionCount: Int = 0,
        failedCount: Int = 0,
        primaryPhase: String = ""
    ) {
        self.active = active
        self.sessionId = sessionId
        self.hostName = hostName
        self.projectName = projectName
        self.title = title
        self.harness = harness
        self.status = status
        self.activeTool = activeTool
        self.planDone = planDone
        self.planTotal = planTotal
        self.planCurrentStep = planCurrentStep
        self.pendingApprovalCount = pendingApprovalCount
        self.topApprovalBoundary = topApprovalBoundary
        self.topApprovalSummary = topApprovalSummary
        self.runningSessionCount = runningSessionCount
        self.updatedAtUnixMs = updatedAtUnixMs
        self.rows = rows
        self.activeCount = activeCount
        self.attentionCount = attentionCount
        self.failedCount = failedCount
        self.primaryPhase = primaryPhase
    }

    private enum CodingKeys: String, CodingKey {
        case active
        case sessionId = "session_id"
        case hostName = "host_name"
        case projectName = "project_name"
        case title, harness, status
        case activeTool = "active_tool"
        case planDone = "plan_done"
        case planTotal = "plan_total"
        case planCurrentStep = "plan_current_step"
        case pendingApprovalCount = "pending_approval_count"
        case topApprovalBoundary = "top_approval_boundary"
        case topApprovalSummary = "top_approval_summary"
        case runningSessionCount = "running_session_count"
        case updatedAtUnixMs = "updated_at_unix_ms"
        case rows
        case activeCount = "active_count"
        case attentionCount = "attention_count"
        case failedCount = "failed_count"
        case primaryPhase = "primary_phase"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        active = c.decodeBool(.active)
        sessionId = c.decodeString(.sessionId)
        hostName = c.decodeString(.hostName)
        projectName = c.decodeString(.projectName)
        title = c.decodeString(.title)
        harness = c.decodeString(.harness)
        status = c.decodeString(.status, default: ProtocolConstants.liveStatusIdle)
        activeTool = c.decodeString(.activeTool)
        planDone = c.decodeInt(.planDone)
        planTotal = c.decodeInt(.planTotal)
        planCurrentStep = c.decodeString(.planCurrentStep)
        pendingApprovalCount = c.decodeInt(.pendingApprovalCount)
        topApprovalBoundary = c.decodeString(.topApprovalBoundary)
        topApprovalSummary = c.decodeString(.topApprovalSummary)
        runningSessionCount = c.decodeInt(.runningSessionCount)
        updatedAtUnixMs = c.decodeInt64(.updatedAtUnixMs)
        rows = c.decodeArray(.rows)
        activeCount = c.decodeInt(.activeCount)
        attentionCount = c.decodeInt(.attentionCount)
        failedCount = c.decodeInt(.failedCount)
        primaryPhase = c.decodeString(.primaryPhase)
    }
}

public struct LiveActivityPayload: Codable, Sendable, Equatable {
    public var snapshot: LiveActivitySnapshotDto
    public var themeId: String
    public var locale: String

    public init(snapshot: LiveActivitySnapshotDto = LiveActivitySnapshotDto(), themeId: String = "dusk_light", locale: String = "en-US") {
        self.snapshot = snapshot
        self.themeId = themeId
        self.locale = locale
    }

    private enum CodingKeys: String, CodingKey {
        case snapshot
        case themeId = "theme_id"
        case locale
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        snapshot = (try? c.decodeIfPresent(LiveActivitySnapshotDto.self, forKey: .snapshot)) ?? LiveActivitySnapshotDto()
        themeId = c.decodeString(.themeId, default: "dusk_light")
        locale = c.decodeString(.locale, default: "en-US")
    }
}

public struct PushPreferencesDto: Codable, Sendable, Equatable {
    public var enabled: Bool
    public var onApproval: Bool
    public var onInput: Bool
    public var onDone: Bool
    public var onError: Bool
    public var onPeerAlert: Bool
    public var liveActivityEnabled: Bool

    public init(
        enabled: Bool = true,
        onApproval: Bool = true,
        onInput: Bool = true,
        onDone: Bool = true,
        onError: Bool = true,
        onPeerAlert: Bool = true,
        liveActivityEnabled: Bool = true
    ) {
        self.enabled = enabled
        self.onApproval = onApproval
        self.onInput = onInput
        self.onDone = onDone
        self.onError = onError
        self.onPeerAlert = onPeerAlert
        self.liveActivityEnabled = liveActivityEnabled
    }

    private enum CodingKeys: String, CodingKey {
        case enabled
        case onApproval = "on_approval"
        case onInput = "on_input"
        case onDone = "on_done"
        case onError = "on_error"
        case onPeerAlert = "on_peer_alert"
        case liveActivityEnabled = "live_activity_enabled"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        enabled = c.decodeBool(.enabled, default: true)
        onApproval = c.decodeBool(.onApproval, default: true)
        onInput = c.decodeBool(.onInput, default: true)
        onDone = c.decodeBool(.onDone, default: true)
        onError = c.decodeBool(.onError, default: true)
        onPeerAlert = c.decodeBool(.onPeerAlert, default: true)
        liveActivityEnabled = c.decodeBool(.liveActivityEnabled, default: true)
    }
}

public struct RegisterPushDeviceParamsDto: Codable, Sendable, Equatable {
    public var deviceId: String
    public var platform: String
    public var token: String
    public var liveActivityToken: String
    public var liveActivityStartToken: String
    public var environment: String
    public var topic: String
    public var locale: String
    public var prefs: PushPreferencesDto?

    public init(
        deviceId: String = "",
        platform: String = ProtocolConstants.pushPlatformApns,
        token: String = "",
        liveActivityToken: String = "",
        liveActivityStartToken: String = "",
        environment: String = ProtocolConstants.pushEnvProduction,
        topic: String = "",
        locale: String = "",
        prefs: PushPreferencesDto? = nil
    ) {
        self.deviceId = deviceId
        self.platform = platform
        self.token = token
        self.liveActivityToken = liveActivityToken
        self.liveActivityStartToken = liveActivityStartToken
        self.environment = environment
        self.topic = topic
        self.locale = locale
        self.prefs = prefs
    }

    private enum CodingKeys: String, CodingKey {
        case deviceId = "device_id"
        case platform, token
        case liveActivityToken = "live_activity_token"
        case liveActivityStartToken = "live_activity_start_token"
        case environment, topic, locale, prefs
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deviceId = c.decodeString(.deviceId)
        platform = c.decodeString(.platform)
        token = c.decodeString(.token)
        liveActivityToken = c.decodeString(.liveActivityToken)
        liveActivityStartToken = c.decodeString(.liveActivityStartToken)
        environment = c.decodeString(.environment, default: ProtocolConstants.pushEnvProduction)
        topic = c.decodeString(.topic)
        locale = c.decodeString(.locale)
        prefs = try? c.decodeIfPresent(PushPreferencesDto.self, forKey: .prefs)
    }
}

public struct PushDeviceRecordDto: Codable, Sendable, Equatable, Identifiable {
    public var id: String { deviceId }
    public var deviceId: String
    public var pairedClientId: String
    public var platform: String
    public var environment: String
    public var topic: String
    public var locale: String
    public var prefs: PushPreferencesDto
    public var hasAlertToken: Bool
    public var hasLiveActivityToken: Bool
    public var hasLiveActivityStartToken: Bool
    public var updatedAt: String
    public var lastPushAt: String
    public var lastError: String

    public init(
        deviceId: String = "",
        pairedClientId: String = "",
        platform: String = "",
        environment: String = "",
        topic: String = "",
        locale: String = "",
        prefs: PushPreferencesDto = PushPreferencesDto(),
        hasAlertToken: Bool = false,
        hasLiveActivityToken: Bool = false,
        hasLiveActivityStartToken: Bool = false,
        updatedAt: String = "",
        lastPushAt: String = "",
        lastError: String = ""
    ) {
        self.deviceId = deviceId
        self.pairedClientId = pairedClientId
        self.platform = platform
        self.environment = environment
        self.topic = topic
        self.locale = locale
        self.prefs = prefs
        self.hasAlertToken = hasAlertToken
        self.hasLiveActivityToken = hasLiveActivityToken
        self.hasLiveActivityStartToken = hasLiveActivityStartToken
        self.updatedAt = updatedAt
        self.lastPushAt = lastPushAt
        self.lastError = lastError
    }

    private enum CodingKeys: String, CodingKey {
        case deviceId = "device_id"
        case pairedClientId = "paired_client_id"
        case platform, environment, topic, locale, prefs
        case hasAlertToken = "has_alert_token"
        case hasLiveActivityToken = "has_live_activity_token"
        case hasLiveActivityStartToken = "has_live_activity_start_token"
        case updatedAt = "updated_at"
        case lastPushAt = "last_push_at"
        case lastError = "last_error"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        deviceId = c.decodeString(.deviceId)
        pairedClientId = c.decodeString(.pairedClientId)
        platform = c.decodeString(.platform)
        environment = c.decodeString(.environment)
        topic = c.decodeString(.topic)
        locale = c.decodeString(.locale)
        prefs = (try? c.decodeIfPresent(PushPreferencesDto.self, forKey: .prefs)) ?? PushPreferencesDto()
        hasAlertToken = c.decodeBool(.hasAlertToken)
        hasLiveActivityToken = c.decodeBool(.hasLiveActivityToken)
        hasLiveActivityStartToken = c.decodeBool(.hasLiveActivityStartToken)
        updatedAt = c.decodeString(.updatedAt)
        lastPushAt = c.decodeString(.lastPushAt)
        lastError = c.decodeString(.lastError)
    }
}

public struct PushStatusResultDto: Codable, Sendable, Equatable {
    public var relayConnected: Bool
    public var pushSupported: Bool
    public var registeredDevices: Int
    public var unsupportedReason: String
    public var devices: [PushDeviceRecordDto]

    public init(
        relayConnected: Bool = false,
        pushSupported: Bool = false,
        registeredDevices: Int = 0,
        unsupportedReason: String = "",
        devices: [PushDeviceRecordDto] = []
    ) {
        self.relayConnected = relayConnected
        self.pushSupported = pushSupported
        self.registeredDevices = registeredDevices
        self.unsupportedReason = unsupportedReason
        self.devices = devices
    }

    private enum CodingKeys: String, CodingKey {
        case relayConnected = "relay_connected"
        case pushSupported = "push_supported"
        case registeredDevices = "registered_devices"
        case unsupportedReason = "unsupported_reason"
        case devices
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        relayConnected = c.decodeBool(.relayConnected)
        pushSupported = c.decodeBool(.pushSupported)
        registeredDevices = c.decodeInt(.registeredDevices)
        unsupportedReason = c.decodeString(.unsupportedReason)
        devices = c.decodeArray(.devices)
    }
}

// MARK: - Merge, Handoff, Memory & Office Workspace

public struct MergeValidationResultDto: Codable, Sendable, Equatable {
    public var valid: Bool
    public var errorCode: String
    public var defaultTitle: String

    public init(valid: Bool = true, errorCode: String = "", defaultTitle: String = "") {
        self.valid = valid
        self.errorCode = errorCode
        self.defaultTitle = defaultTitle
    }

    private enum CodingKeys: String, CodingKey {
        case valid
        case errorCode = "error_code"
        case defaultTitle = "default_title"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        valid = c.decodeBool(.valid, default: true)
        errorCode = c.decodeString(.errorCode)
        defaultTitle = c.decodeString(.defaultTitle)
    }
}

public struct ContextHandoffPacket: Codable, Sendable, Equatable {
    public var sourceSessionId: String
    public var sourceHarness: String
    public var targetHarness: String
    public var mode: String
    public var fromSeq: Int64
    public var toSeq: Int64
    public var tokenCap: Int
    public var estimatedTokens: Int
    public var includedItems: Int
    public var omittedItems: Int
    public var originalRequest: String
    public var changedFiles: [String]
    public var planSteps: [PlanStep]
    public var promptText: String
    public var generatedAt: String

    public init(
        sourceSessionId: String = "",
        sourceHarness: String = "",
        targetHarness: String = "",
        mode: String = "",
        fromSeq: Int64 = 0,
        toSeq: Int64 = 0,
        tokenCap: Int = 0,
        estimatedTokens: Int = 0,
        includedItems: Int = 0,
        omittedItems: Int = 0,
        originalRequest: String = "",
        changedFiles: [String] = [],
        planSteps: [PlanStep] = [],
        promptText: String = "",
        generatedAt: String = ""
    ) {
        self.sourceSessionId = sourceSessionId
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

    private enum CodingKeys: String, CodingKey {
        case sourceSessionId = "source_session_id"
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

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sourceSessionId = c.decodeString(.sourceSessionId)
        sourceHarness = c.decodeString(.sourceHarness)
        targetHarness = c.decodeString(.targetHarness)
        mode = c.decodeString(.mode)
        fromSeq = c.decodeInt64(.fromSeq)
        toSeq = c.decodeInt64(.toSeq)
        tokenCap = c.decodeInt(.tokenCap)
        estimatedTokens = c.decodeInt(.estimatedTokens)
        includedItems = c.decodeInt(.includedItems)
        omittedItems = c.decodeInt(.omittedItems)
        originalRequest = c.decodeString(.originalRequest)
        changedFiles = c.decodeArray(.changedFiles)
        planSteps = c.decodeArray(.planSteps)
        promptText = c.decodeString(.promptText)
        generatedAt = c.decodeString(.generatedAt)
    }
}

public struct MemoryRecord: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var projectId: String
    public var sessionId: String
    public var scope: String
    public var key: String
    public var content: String
    public var tags: [String]
    public var updatedAt: String

    public init(
        id: String = "",
        projectId: String = "",
        sessionId: String = "",
        scope: String = "",
        key: String = "",
        content: String = "",
        tags: [String] = [],
        updatedAt: String = ""
    ) {
        self.id = id
        self.projectId = projectId
        self.sessionId = sessionId
        self.scope = scope
        self.key = key
        self.content = content
        self.tags = tags
        self.updatedAt = updatedAt
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case projectId = "project_id"
        case sessionId = "session_id"
        case scope, key, content, tags
        case updatedAt = "updated_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        projectId = c.decodeString(.projectId)
        sessionId = c.decodeString(.sessionId)
        scope = c.decodeString(.scope)
        key = c.decodeString(.key)
        content = c.decodeString(.content)
        tags = c.decodeArray(.tags)
        updatedAt = c.decodeString(.updatedAt)
    }
}

public struct WorkspaceArtifactItem: Codable, Sendable, Equatable, Identifiable {
    public var id: String { path }
    public var path: String
    public var name: String
    public var category: String
    public var mimeType: String
    public var sizeBytes: Int64
    public var binary: Bool
    public var modifiedAt: String
    public var status: String
    public var hasBackup: Bool
    public var latestBackupId: String
    public var previewable: Bool

    public init(
        path: String = "",
        name: String = "",
        category: String = ProtocolConstants.artifactCategoryOther,
        mimeType: String = "",
        sizeBytes: Int64 = 0,
        binary: Bool = false,
        modifiedAt: String = "",
        status: String = "",
        hasBackup: Bool = false,
        latestBackupId: String = "",
        previewable: Bool = false
    ) {
        self.path = path
        self.name = name
        self.category = category
        self.mimeType = mimeType
        self.sizeBytes = sizeBytes
        self.binary = binary
        self.modifiedAt = modifiedAt
        self.status = status
        self.hasBackup = hasBackup
        self.latestBackupId = latestBackupId
        self.previewable = previewable
    }

    private enum CodingKeys: String, CodingKey {
        case path, name, category
        case mimeType = "mime_type"
        case sizeBytes = "size_bytes"
        case binary
        case modifiedAt = "modified_at"
        case status
        case hasBackup = "has_backup"
        case latestBackupId = "latest_backup_id"
        case previewable
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = c.decodeString(.path)
        name = c.decodeString(.name)
        category = c.decodeString(.category, default: ProtocolConstants.artifactCategoryOther)
        mimeType = c.decodeString(.mimeType)
        sizeBytes = c.decodeInt64(.sizeBytes)
        binary = c.decodeBool(.binary)
        modifiedAt = c.decodeString(.modifiedAt)
        status = c.decodeString(.status)
        hasBackup = c.decodeBool(.hasBackup)
        latestBackupId = c.decodeString(.latestBackupId)
        previewable = c.decodeBool(.previewable)
    }
}

public typealias ArtifactInfo = WorkspaceArtifactItem

public struct WorkspaceArtifactsResult: Codable, Sendable, Equatable {
    public var projectId: String
    public var worktreeId: String
    public var rootPath: String
    public var artifacts: [WorkspaceArtifactItem]
    public var truncated: Bool

    public init(
        projectId: String = "",
        worktreeId: String = "",
        rootPath: String = "",
        artifacts: [WorkspaceArtifactItem] = [],
        truncated: Bool = false
    ) {
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.rootPath = rootPath
        self.artifacts = artifacts
        self.truncated = truncated
    }

    private enum CodingKeys: String, CodingKey {
        case projectId = "project_id"
        case worktreeId = "worktree_id"
        case rootPath = "root_path"
        case artifacts, truncated
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        projectId = c.decodeString(.projectId)
        worktreeId = c.decodeString(.worktreeId)
        rootPath = c.decodeString(.rootPath)
        artifacts = c.decodeArray(.artifacts)
        truncated = c.decodeBool(.truncated)
    }
}

public struct WorkspaceTablePreview: Codable, Sendable, Equatable {
    public var path: String
    public var format: String
    public var sheets: [String]
    public var activeSheet: String
    public var totalRows: Int
    public var totalCols: Int
    public var offsetRow: Int
    public var headers: [String]
    public var rows: [[String]]
    public var textPreview: String
    public var truncated: Bool

    public init(
        path: String = "",
        format: String = "",
        sheets: [String] = [],
        activeSheet: String = "",
        totalRows: Int = 0,
        totalCols: Int = 0,
        offsetRow: Int = 0,
        headers: [String] = [],
        rows: [[String]] = [],
        textPreview: String = "",
        truncated: Bool = false
    ) {
        self.path = path
        self.format = format
        self.sheets = sheets
        self.activeSheet = activeSheet
        self.totalRows = totalRows
        self.totalCols = totalCols
        self.offsetRow = offsetRow
        self.headers = headers
        self.rows = rows
        self.textPreview = textPreview
        self.truncated = truncated
    }

    private enum CodingKeys: String, CodingKey {
        case path, format, sheets
        case activeSheet = "active_sheet"
        case totalRows = "total_rows"
        case totalCols = "total_cols"
        case offsetRow = "offset_row"
        case headers, rows
        case textPreview = "text_preview"
        case truncated
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = c.decodeString(.path)
        format = c.decodeString(.format)
        sheets = c.decodeArray(.sheets)
        activeSheet = c.decodeString(.activeSheet)
        totalRows = c.decodeInt(.totalRows)
        totalCols = c.decodeInt(.totalCols)
        offsetRow = c.decodeInt(.offsetRow)
        headers = c.decodeArray(.headers)
        rows = c.decodeStringMatrix(.rows)
        textPreview = c.decodeString(.textPreview)
        truncated = c.decodeBool(.truncated)
    }
}

public struct WorkspaceBackupEntry: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var originalPath: String
    public var backupPath: String
    public var sizeBytes: Int64
    public var createdAt: String
    public var reason: String

    public init(
        id: String = "",
        originalPath: String = "",
        backupPath: String = "",
        sizeBytes: Int64 = 0,
        createdAt: String = "",
        reason: String = ""
    ) {
        self.id = id
        self.originalPath = originalPath
        self.backupPath = backupPath
        self.sizeBytes = sizeBytes
        self.createdAt = createdAt
        self.reason = reason
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case originalPath = "original_path"
        case backupPath = "backup_path"
        case sizeBytes = "size_bytes"
        case createdAt = "created_at"
        case reason
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        originalPath = c.decodeString(.originalPath)
        backupPath = c.decodeString(.backupPath)
        sizeBytes = c.decodeInt64(.sizeBytes)
        createdAt = c.decodeString(.createdAt)
        reason = c.decodeString(.reason)
    }
}

public struct WorkspaceReadFileResult: Codable, Sendable, Equatable {
    public var path: String
    public var name: String
    public var mimeType: String
    public var sizeBytes: Int64
    public var offset: Int64
    public var bytesRead: Int
    public var dataBase64: String
    public var eof: Bool
    public var sha256: String

    public init(
        path: String = "",
        name: String = "",
        mimeType: String = "",
        sizeBytes: Int64 = 0,
        offset: Int64 = 0,
        bytesRead: Int = 0,
        dataBase64: String = "",
        eof: Bool = false,
        sha256: String = ""
    ) {
        self.path = path
        self.name = name
        self.mimeType = mimeType
        self.sizeBytes = sizeBytes
        self.offset = offset
        self.bytesRead = bytesRead
        self.dataBase64 = dataBase64
        self.eof = eof
        self.sha256 = sha256
    }

    private enum CodingKeys: String, CodingKey {
        case path, name
        case mimeType = "mime_type"
        case sizeBytes = "size_bytes"
        case offset
        case bytesRead = "bytes_read"
        case dataBase64 = "data_base64"
        case eof, sha256
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = c.decodeString(.path)
        name = c.decodeString(.name)
        mimeType = c.decodeString(.mimeType)
        sizeBytes = c.decodeInt64(.sizeBytes)
        offset = c.decodeInt64(.offset)
        bytesRead = c.decodeInt(.bytesRead)
        dataBase64 = c.decodeString(.dataBase64)
        eof = c.decodeBool(.eof)
        sha256 = c.decodeString(.sha256)
    }
}

public struct WorkspaceStageAttachmentResult: Codable, Sendable, Equatable {
    public var path: String
    public var relativePath: String
    public var sizeBytes: Int64
    public var mimeType: String
    public var category: String
    public var summary: String

    public init(
        path: String = "",
        relativePath: String = "",
        sizeBytes: Int64 = 0,
        mimeType: String = "",
        category: String = ProtocolConstants.artifactCategoryOther,
        summary: String = ""
    ) {
        self.path = path
        self.relativePath = relativePath
        self.sizeBytes = sizeBytes
        self.mimeType = mimeType
        self.category = category
        self.summary = summary
    }

    private enum CodingKeys: String, CodingKey {
        case path
        case relativePath = "relative_path"
        case sizeBytes = "size_bytes"
        case mimeType = "mime_type"
        case category, summary
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        path = c.decodeString(.path)
        relativePath = c.decodeString(.relativePath)
        sizeBytes = c.decodeInt64(.sizeBytes)
        mimeType = c.decodeString(.mimeType)
        category = c.decodeString(.category, default: ProtocolConstants.artifactCategoryOther)
        summary = c.decodeString(.summary)
    }
}

public struct OfficeToolStatus: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(kind):\(name)" }
    public var name: String
    public var kind: String
    public var available: Bool
    public var version: String
    public var binaryPath: String
    public var installHint: String

    public init(name: String = "", kind: String = "", available: Bool = false, version: String = "", binaryPath: String = "", installHint: String = "") {
        self.name = name
        self.kind = kind
        self.available = available
        self.version = version
        self.binaryPath = binaryPath
        self.installHint = installHint
    }

    private enum CodingKeys: String, CodingKey {
        case name, kind, available, version
        case binaryPath = "binary_path"
        case installHint = "install_hint"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = c.decodeString(.name)
        kind = c.decodeString(.kind)
        available = c.decodeBool(.available)
        version = c.decodeString(.version)
        binaryPath = c.decodeString(.binaryPath)
        installHint = c.decodeString(.installHint)
    }
}

public struct OfficeToolchainReport: Codable, Sendable, Equatable {
    public var checkedAt: String
    public var pythonAvailable: Bool
    public var pythonBinary: String
    public var pythonVersion: String
    public var tools: [OfficeToolStatus]

    public init(
        checkedAt: String = "",
        pythonAvailable: Bool = false,
        pythonBinary: String = "",
        pythonVersion: String = "",
        tools: [OfficeToolStatus] = []
    ) {
        self.checkedAt = checkedAt
        self.pythonAvailable = pythonAvailable
        self.pythonBinary = pythonBinary
        self.pythonVersion = pythonVersion
        self.tools = tools
    }

    private enum CodingKeys: String, CodingKey {
        case checkedAt = "checked_at"
        case pythonAvailable = "python_available"
        case pythonBinary = "python_binary"
        case pythonVersion = "python_version"
        case tools
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        checkedAt = c.decodeString(.checkedAt)
        pythonAvailable = c.decodeBool(.pythonAvailable)
        pythonBinary = c.decodeString(.pythonBinary)
        pythonVersion = c.decodeString(.pythonVersion)
        tools = c.decodeArray(.tools)
    }
}

public struct MarkdownTableDto: Codable, Sendable, Equatable, Identifiable {
    public var id: Int { index }
    public var index: Int
    public var headers: [String]
    public var alignments: [String]
    public var rows: [[String]]

    public init(index: Int = 0, headers: [String] = [], alignments: [String] = [], rows: [[String]] = []) {
        self.index = index
        self.headers = headers
        self.alignments = alignments
        self.rows = rows
    }

    private enum CodingKeys: String, CodingKey { case index, headers, alignments, rows }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        index = c.decodeInt(.index)
        headers = c.decodeArray(.headers)
        alignments = c.decodeArray(.alignments)
        rows = c.decodeStringMatrix(.rows)
    }
}

public struct OutlineHeadingDto: Codable, Sendable, Equatable, Identifiable {
    public var id: String { "\(line):\(slug)" }
    public var level: Int
    public var title: String
    public var slug: String
    public var line: Int

    public init(level: Int = 1, title: String = "", slug: String = "", line: Int = 0) {
        self.level = level
        self.title = title
        self.slug = slug
        self.line = line
    }

    private enum CodingKeys: String, CodingKey { case level, title, slug, line }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        level = c.decodeInt(.level, default: 1)
        title = c.decodeString(.title)
        slug = c.decodeString(.slug)
        line = c.decodeInt(.line)
    }
}

// MARK: - Usage, Quotas & App Updates

public struct UsageTotals: Codable, Sendable, Equatable {
    public var turns: Int64
    public var sessions: Int64
    public var inputTokens: Int64
    public var outputTokens: Int64
    public var reasoningTokens: Int64
    public var cachedTokens: Int64
    public var cacheWriteTokens: Int64
    public var totalTokens: Int64
    public var costUsd: Double
    public var reportedCostUsd: Double
    public var estimatedCostUsd: Double
    public var unpricedTurns: Int64
    public var cacheHitRate: Double

    public init(
        turns: Int64 = 0,
        sessions: Int64 = 0,
        inputTokens: Int64 = 0,
        outputTokens: Int64 = 0,
        reasoningTokens: Int64 = 0,
        cachedTokens: Int64 = 0,
        cacheWriteTokens: Int64 = 0,
        totalTokens: Int64 = 0,
        costUsd: Double = 0,
        reportedCostUsd: Double = 0,
        estimatedCostUsd: Double = 0,
        unpricedTurns: Int64 = 0,
        cacheHitRate: Double = 0
    ) {
        self.turns = turns
        self.sessions = sessions
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.reasoningTokens = reasoningTokens
        self.cachedTokens = cachedTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.totalTokens = totalTokens
        self.costUsd = costUsd
        self.reportedCostUsd = reportedCostUsd
        self.estimatedCostUsd = estimatedCostUsd
        self.unpricedTurns = unpricedTurns
        self.cacheHitRate = cacheHitRate
    }

    private enum CodingKeys: String, CodingKey {
        case turns, sessions
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case reasoningTokens = "reasoning_tokens"
        case cachedTokens = "cached_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case totalTokens = "total_tokens"
        case costUsd = "cost_usd"
        case reportedCostUsd = "reported_cost_usd"
        case estimatedCostUsd = "estimated_cost_usd"
        case unpricedTurns = "unpriced_turns"
        case cacheHitRate = "cache_hit_rate"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        turns = c.decodeInt64(.turns)
        sessions = c.decodeInt64(.sessions)
        inputTokens = c.decodeInt64(.inputTokens)
        outputTokens = c.decodeInt64(.outputTokens)
        reasoningTokens = c.decodeInt64(.reasoningTokens)
        cachedTokens = c.decodeInt64(.cachedTokens)
        cacheWriteTokens = c.decodeInt64(.cacheWriteTokens)
        totalTokens = c.decodeInt64(.totalTokens)
        costUsd = c.decodeDouble(.costUsd)
        reportedCostUsd = c.decodeDouble(.reportedCostUsd)
        estimatedCostUsd = c.decodeDouble(.estimatedCostUsd)
        unpricedTurns = c.decodeInt64(.unpricedTurns)
        cacheHitRate = c.decodeDouble(.cacheHitRate)
    }
}

public struct UsageDailyBucket: Codable, Sendable, Equatable, Identifiable {
    public var id: String { date }
    public var date: String
    public var turns: Int64
    public var inputTokens: Int64
    public var outputTokens: Int64
    public var cachedTokens: Int64
    public var totalTokens: Int64
    public var costUsd: Double

    public init(
        date: String = "",
        turns: Int64 = 0,
        inputTokens: Int64 = 0,
        outputTokens: Int64 = 0,
        cachedTokens: Int64 = 0,
        totalTokens: Int64 = 0,
        costUsd: Double = 0
    ) {
        self.date = date
        self.turns = turns
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.cachedTokens = cachedTokens
        self.totalTokens = totalTokens
        self.costUsd = costUsd
    }

    private enum CodingKeys: String, CodingKey {
        case date, turns
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case cachedTokens = "cached_tokens"
        case totalTokens = "total_tokens"
        case costUsd = "cost_usd"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        date = c.decodeString(.date)
        turns = c.decodeInt64(.turns)
        inputTokens = c.decodeInt64(.inputTokens)
        outputTokens = c.decodeInt64(.outputTokens)
        cachedTokens = c.decodeInt64(.cachedTokens)
        totalTokens = c.decodeInt64(.totalTokens)
        costUsd = c.decodeDouble(.costUsd)
    }
}

public struct UsageBreakdownRow: Codable, Sendable, Equatable, Identifiable {
    public var id: String {
        if !model.isEmpty { return "model:\(harness):\(model)" }
        if !projectId.isEmpty { return "project:\(projectId)" }
        if !harness.isEmpty { return "harness:\(harness)" }
        return displayName
    }
    public var model: String
    public var displayName: String
    public var provider: String
    public var brand: String
    public var harness: String
    public var projectId: String
    public var projectName: String
    public var turns: Int64
    public var sessions: Int64
    public var inputTokens: Int64
    public var outputTokens: Int64
    public var reasoningTokens: Int64
    public var cachedTokens: Int64
    public var cacheWriteTokens: Int64
    public var totalTokens: Int64
    public var costUsd: Double
    public var costSource: String
    public var tokenShare: Double
    public var costShare: Double
    public var lastUsedAt: String
    public var inputPricePerMtok: Double
    public var outputPricePerMtok: Double
    public var cacheReadPricePerMtok: Double
    public var cacheWritePricePerMtok: Double
    public var pricingSource: String

    public init(
        model: String = "",
        displayName: String = "",
        provider: String = "",
        brand: String = "",
        harness: String = "",
        projectId: String = "",
        projectName: String = "",
        turns: Int64 = 0,
        sessions: Int64 = 0,
        inputTokens: Int64 = 0,
        outputTokens: Int64 = 0,
        reasoningTokens: Int64 = 0,
        cachedTokens: Int64 = 0,
        cacheWriteTokens: Int64 = 0,
        totalTokens: Int64 = 0,
        costUsd: Double = 0,
        costSource: String = "",
        tokenShare: Double = 0,
        costShare: Double = 0,
        lastUsedAt: String = "",
        inputPricePerMtok: Double = 0,
        outputPricePerMtok: Double = 0,
        cacheReadPricePerMtok: Double = 0,
        cacheWritePricePerMtok: Double = 0,
        pricingSource: String = ""
    ) {
        self.model = model
        self.displayName = displayName
        self.provider = provider
        self.brand = brand
        self.harness = harness
        self.projectId = projectId
        self.projectName = projectName
        self.turns = turns
        self.sessions = sessions
        self.inputTokens = inputTokens
        self.outputTokens = outputTokens
        self.reasoningTokens = reasoningTokens
        self.cachedTokens = cachedTokens
        self.cacheWriteTokens = cacheWriteTokens
        self.totalTokens = totalTokens
        self.costUsd = costUsd
        self.costSource = costSource
        self.tokenShare = tokenShare
        self.costShare = costShare
        self.lastUsedAt = lastUsedAt
        self.inputPricePerMtok = inputPricePerMtok
        self.outputPricePerMtok = outputPricePerMtok
        self.cacheReadPricePerMtok = cacheReadPricePerMtok
        self.cacheWritePricePerMtok = cacheWritePricePerMtok
        self.pricingSource = pricingSource
    }

    private enum CodingKeys: String, CodingKey {
        case model
        case displayName = "display_name"
        case provider, brand, harness
        case projectId = "project_id"
        case projectName = "project_name"
        case turns, sessions
        case inputTokens = "input_tokens"
        case outputTokens = "output_tokens"
        case reasoningTokens = "reasoning_tokens"
        case cachedTokens = "cached_tokens"
        case cacheWriteTokens = "cache_write_tokens"
        case totalTokens = "total_tokens"
        case costUsd = "cost_usd"
        case costSource = "cost_source"
        case tokenShare = "token_share"
        case costShare = "cost_share"
        case lastUsedAt = "last_used_at"
        case inputPricePerMtok = "input_price_per_mtok"
        case outputPricePerMtok = "output_price_per_mtok"
        case cacheReadPricePerMtok = "cache_read_price_per_mtok"
        case cacheWritePricePerMtok = "cache_write_price_per_mtok"
        case pricingSource = "pricing_source"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        model = c.decodeString(.model)
        displayName = c.decodeString(.displayName)
        provider = c.decodeString(.provider)
        brand = c.decodeString(.brand)
        harness = c.decodeString(.harness)
        projectId = c.decodeString(.projectId)
        projectName = c.decodeString(.projectName)
        turns = c.decodeInt64(.turns)
        sessions = c.decodeInt64(.sessions)
        inputTokens = c.decodeInt64(.inputTokens)
        outputTokens = c.decodeInt64(.outputTokens)
        reasoningTokens = c.decodeInt64(.reasoningTokens)
        cachedTokens = c.decodeInt64(.cachedTokens)
        cacheWriteTokens = c.decodeInt64(.cacheWriteTokens)
        totalTokens = c.decodeInt64(.totalTokens)
        costUsd = c.decodeDouble(.costUsd)
        costSource = c.decodeString(.costSource)
        tokenShare = c.decodeDouble(.tokenShare)
        costShare = c.decodeDouble(.costShare)
        lastUsedAt = c.decodeString(.lastUsedAt)
        inputPricePerMtok = c.decodeDouble(.inputPricePerMtok)
        outputPricePerMtok = c.decodeDouble(.outputPricePerMtok)
        cacheReadPricePerMtok = c.decodeDouble(.cacheReadPricePerMtok)
        cacheWritePricePerMtok = c.decodeDouble(.cacheWritePricePerMtok)
        pricingSource = c.decodeString(.pricingSource)
    }
}

public struct UsageRecentSession: Codable, Sendable, Equatable {
    public var sessionId: String
    public var hostId: String
    public var title: String
    public var projectId: String
    public var projectName: String
    public var harness: String
    public var model: String
    public var brand: String
    public var turns: Int64
    public var totalTokens: Int64
    public var costUsd: Double
    public var costSource: String
    public var lastUsedAt: String

    public init(
        sessionId: String = "",
        hostId: String = "",
        title: String = "",
        projectId: String = "",
        projectName: String = "",
        harness: String = "",
        model: String = "",
        brand: String = "",
        turns: Int64 = 0,
        totalTokens: Int64 = 0,
        costUsd: Double = 0,
        costSource: String = "",
        lastUsedAt: String = ""
    ) {
        self.sessionId = sessionId
        self.hostId = hostId
        self.title = title
        self.projectId = projectId
        self.projectName = projectName
        self.harness = harness
        self.model = model
        self.brand = brand
        self.turns = turns
        self.totalTokens = totalTokens
        self.costUsd = costUsd
        self.costSource = costSource
        self.lastUsedAt = lastUsedAt
    }

    private enum CodingKeys: String, CodingKey {
        case sessionId = "session_id"
        case hostId = "host_id"
        case title
        case projectId = "project_id"
        case projectName = "project_name"
        case harness, model, brand, turns
        case totalTokens = "total_tokens"
        case costUsd = "cost_usd"
        case costSource = "cost_source"
        case lastUsedAt = "last_used_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        sessionId = c.decodeString(.sessionId)
        hostId = c.decodeString(.hostId)
        title = c.decodeString(.title)
        projectId = c.decodeString(.projectId)
        projectName = c.decodeString(.projectName)
        harness = c.decodeString(.harness)
        model = c.decodeString(.model)
        brand = c.decodeString(.brand)
        turns = c.decodeInt64(.turns)
        totalTokens = c.decodeInt64(.totalTokens)
        costUsd = c.decodeDouble(.costUsd)
        costSource = c.decodeString(.costSource)
        lastUsedAt = c.decodeString(.lastUsedAt)
    }
}

public struct UsageSummaryResult: Codable, Sendable, Equatable {
    public var hostId: String
    public var range: String
    public var from: String?
    public var to: String
    public var totals: UsageTotals
    public var byModel: [UsageBreakdownRow]
    public var byHarness: [UsageBreakdownRow]
    public var byProject: [UsageBreakdownRow]
    public var daily: [UsageDailyBucket]
    public var pricingSource: String
    public var pricingSyncedAt: String?
    public var generatedAt: String
    public var recentSessions: [UsageRecentSession]

    public init(
        hostId: String = "",
        range: String = ProtocolConstants.usageRange30d,
        from: String? = nil,
        to: String = "",
        totals: UsageTotals = UsageTotals(),
        byModel: [UsageBreakdownRow] = [],
        byHarness: [UsageBreakdownRow] = [],
        byProject: [UsageBreakdownRow] = [],
        daily: [UsageDailyBucket] = [],
        pricingSource: String = "",
        pricingSyncedAt: String? = nil,
        generatedAt: String = "",
        recentSessions: [UsageRecentSession] = []
    ) {
        self.hostId = hostId
        self.range = range
        self.from = from
        self.to = to
        self.totals = totals
        self.byModel = byModel
        self.byHarness = byHarness
        self.byProject = byProject
        self.daily = daily
        self.pricingSource = pricingSource
        self.pricingSyncedAt = pricingSyncedAt
        self.generatedAt = generatedAt
        self.recentSessions = recentSessions
    }

    private enum CodingKeys: String, CodingKey {
        case hostId = "host_id"
        case range, from, to, totals
        case byModel = "by_model"
        case byHarness = "by_harness"
        case byProject = "by_project"
        case daily
        case pricingSource = "pricing_source"
        case pricingSyncedAt = "pricing_synced_at"
        case generatedAt = "generated_at"
        case recentSessions = "recent_sessions"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostId = c.decodeString(.hostId)
        range = c.decodeString(.range, default: ProtocolConstants.usageRange30d)
        from = c.decodeOptionalString(.from)
        to = c.decodeString(.to)
        totals = (try? c.decodeIfPresent(UsageTotals.self, forKey: .totals)) ?? UsageTotals()
        byModel = c.decodeArray(.byModel)
        byHarness = c.decodeArray(.byHarness)
        byProject = c.decodeArray(.byProject)
        daily = c.decodeArray(.daily)
        pricingSource = c.decodeString(.pricingSource)
        pricingSyncedAt = c.decodeOptionalString(.pricingSyncedAt)
        generatedAt = c.decodeString(.generatedAt)
        recentSessions = c.decodeArray(.recentSessions)
    }
}

public struct QuotaWindowDto: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var group: String
    public var groupDescription: String
    public var label: String
    public var windowKind: String
    public var durationMinutes: Int64
    public var usedPercent: Double
    public var remainingPercent: Double
    public var hasPercent: Bool
    public var unlimited: Bool
    public var amountUsed: Double?
    public var amountLimit: Double?
    public var amountRemaining: Double?
    public var unit: String
    public var displayText: String
    public var resetsAt: String?
    public var notReadSince: String?
    public var status: String
    public var note: String

    public init(
        id: String = "",
        group: String = "",
        groupDescription: String = "",
        label: String = "",
        windowKind: String = "",
        durationMinutes: Int64 = 0,
        usedPercent: Double = 0,
        remainingPercent: Double = 0,
        hasPercent: Bool = false,
        unlimited: Bool = false,
        amountUsed: Double? = nil,
        amountLimit: Double? = nil,
        amountRemaining: Double? = nil,
        unit: String = "",
        displayText: String = "",
        resetsAt: String? = nil,
        notReadSince: String? = nil,
        status: String = "",
        note: String = ""
    ) {
        self.id = id
        self.group = group
        self.groupDescription = groupDescription
        self.label = label
        self.windowKind = windowKind
        self.durationMinutes = durationMinutes
        self.usedPercent = usedPercent
        self.remainingPercent = remainingPercent
        self.hasPercent = hasPercent
        self.unlimited = unlimited
        self.amountUsed = amountUsed
        self.amountLimit = amountLimit
        self.amountRemaining = amountRemaining
        self.unit = unit
        self.displayText = displayText
        self.resetsAt = resetsAt
        self.notReadSince = notReadSince
        self.status = status
        self.note = note
    }

    private enum CodingKeys: String, CodingKey {
        case id, group
        case groupDescription = "group_description"
        case label
        case windowKind = "window_kind"
        case durationMinutes = "duration_minutes"
        case usedPercent = "used_percent"
        case remainingPercent = "remaining_percent"
        case hasPercent = "has_percent"
        case unlimited
        case amountUsed = "amount_used"
        case amountLimit = "amount_limit"
        case amountRemaining = "amount_remaining"
        case unit
        case displayText = "display_text"
        case resetsAt = "resets_at"
        case notReadSince = "not_read_since"
        case status, note
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        group = c.decodeString(.group)
        groupDescription = c.decodeString(.groupDescription)
        label = c.decodeString(.label)
        windowKind = c.decodeString(.windowKind)
        durationMinutes = c.decodeInt64(.durationMinutes)
        usedPercent = c.decodeDouble(.usedPercent)
        remainingPercent = c.decodeDouble(.remainingPercent)
        hasPercent = c.decodeBool(.hasPercent)
        unlimited = c.decodeBool(.unlimited)
        amountUsed = c.decodeOptionalDouble(.amountUsed)
        amountLimit = c.decodeOptionalDouble(.amountLimit)
        amountRemaining = c.decodeOptionalDouble(.amountRemaining)
        unit = c.decodeString(.unit)
        displayText = c.decodeString(.displayText)
        resetsAt = c.decodeOptionalString(.resetsAt)
        notReadSince = c.decodeOptionalString(.notReadSince)
        status = c.decodeString(.status)
        note = c.decodeString(.note)
    }
}

public struct HarnessQuotaSnapshot: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var hostId: String
    public var hostName: String
    public var harness: String
    public var provider: String
    public var displayName: String
    public var brand: String
    public var accountLabel: String
    public var plan: String
    public var status: String
    public var refreshing: Bool
    public var source: String
    public var windows: [QuotaWindowDto]
    public var creditsBalance: String
    public var creditsUnlimited: Bool
    public var resetCreditsAvailable: Int64
    public var note: String
    public var error: String
    public var readError: String
    public var fetchedAt: String?
    public var stale: Bool

    public init(
        id: String = "",
        hostId: String = "",
        hostName: String = "",
        harness: String = "",
        provider: String = "",
        displayName: String = "",
        brand: String = "",
        accountLabel: String = "",
        plan: String = "",
        status: String = "",
        refreshing: Bool = false,
        source: String = "",
        windows: [QuotaWindowDto] = [],
        creditsBalance: String = "",
        creditsUnlimited: Bool = false,
        resetCreditsAvailable: Int64 = 0,
        note: String = "",
        error: String = "",
        readError: String = "",
        fetchedAt: String? = nil,
        stale: Bool = false
    ) {
        self.id = id
        self.hostId = hostId
        self.hostName = hostName
        self.harness = harness
        self.provider = provider
        self.displayName = displayName
        self.brand = brand
        self.accountLabel = accountLabel
        self.plan = plan
        self.status = status
        self.refreshing = refreshing
        self.source = source
        self.windows = windows
        self.creditsBalance = creditsBalance
        self.creditsUnlimited = creditsUnlimited
        self.resetCreditsAvailable = resetCreditsAvailable
        self.note = note
        self.error = error
        self.readError = readError
        self.fetchedAt = fetchedAt
        self.stale = stale
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case hostId = "host_id"
        case hostName = "host_name"
        case harness, provider
        case displayName = "display_name"
        case brand
        case accountLabel = "account_label"
        case plan, status, refreshing, source, windows
        case creditsBalance = "credits_balance"
        case creditsUnlimited = "credits_unlimited"
        case resetCreditsAvailable = "reset_credits_available"
        case note, error
        case readError = "read_error"
        case fetchedAt = "fetched_at"
        case stale
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = c.decodeString(.id)
        hostId = c.decodeString(.hostId)
        hostName = c.decodeString(.hostName)
        harness = c.decodeString(.harness)
        provider = c.decodeString(.provider)
        displayName = c.decodeString(.displayName)
        brand = c.decodeString(.brand)
        accountLabel = c.decodeString(.accountLabel)
        plan = c.decodeString(.plan)
        status = c.decodeString(.status)
        refreshing = c.decodeBool(.refreshing)
        source = c.decodeString(.source)
        windows = c.decodeArray(.windows)
        creditsBalance = c.decodeString(.creditsBalance)
        creditsUnlimited = c.decodeBool(.creditsUnlimited)
        resetCreditsAvailable = c.decodeInt64(.resetCreditsAvailable)
        note = c.decodeString(.note)
        error = c.decodeString(.error)
        readError = c.decodeString(.readError)
        fetchedAt = c.decodeOptionalString(.fetchedAt)
        stale = c.decodeBool(.stale)
    }
}

public struct UsageQuotasResult: Codable, Sendable, Equatable {
    public var hostId: String
    public var entries: [HarnessQuotaSnapshot]
    public var refreshing: Bool
    public var generatedAt: String

    public init(hostId: String = "", entries: [HarnessQuotaSnapshot] = [], refreshing: Bool = false, generatedAt: String = "") {
        self.hostId = hostId
        self.entries = entries
        self.refreshing = refreshing
        self.generatedAt = generatedAt
    }

    private enum CodingKeys: String, CodingKey {
        case hostId = "host_id"
        case entries, refreshing
        case generatedAt = "generated_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostId = c.decodeString(.hostId)
        entries = c.decodeArray(.entries)
        refreshing = c.decodeBool(.refreshing)
        generatedAt = c.decodeString(.generatedAt)
    }
}

public struct AppUpdateRelease: Codable, Sendable, Equatable, Identifiable {
    public var id: String { releaseId }
    public var target: String
    public var channel: String
    public var releaseId: String
    public var versionName: String
    public var versionCode: Int64
    public var minAndroidSdk: Int
    public var fileName: String
    public var sizeBytes: Int64
    public var sha256: String
    public var signingCertSha256: String
    public var gitCommit: String
    public var builtAt: String
    public var notes: String
    public var source: String
    public var externalUrl: String

    public init(
        target: String = "",
        channel: String = "",
        releaseId: String = "",
        versionName: String = "",
        versionCode: Int64 = 0,
        minAndroidSdk: Int = 0,
        fileName: String = "",
        sizeBytes: Int64 = 0,
        sha256: String = "",
        signingCertSha256: String = "",
        gitCommit: String = "",
        builtAt: String = "",
        notes: String = "",
        source: String = "",
        externalUrl: String = ""
    ) {
        self.target = target
        self.channel = channel
        self.releaseId = releaseId
        self.versionName = versionName
        self.versionCode = versionCode
        self.minAndroidSdk = minAndroidSdk
        self.fileName = fileName
        self.sizeBytes = sizeBytes
        self.sha256 = sha256
        self.signingCertSha256 = signingCertSha256
        self.gitCommit = gitCommit
        self.builtAt = builtAt
        self.notes = notes
        self.source = source
        self.externalUrl = externalUrl
    }

    private enum CodingKeys: String, CodingKey {
        case target, channel
        case releaseId = "release_id"
        case versionName = "version_name"
        case versionCode = "version_code"
        case minAndroidSdk = "min_android_sdk"
        case fileName = "file_name"
        case sizeBytes = "size_bytes"
        case sha256
        case signingCertSha256 = "signing_cert_sha256"
        case gitCommit = "git_commit"
        case builtAt = "built_at"
        case notes, source
        case externalUrl = "external_url"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        target = c.decodeString(.target)
        channel = c.decodeString(.channel)
        releaseId = c.decodeString(.releaseId)
        versionName = c.decodeString(.versionName)
        versionCode = c.decodeInt64(.versionCode)
        minAndroidSdk = c.decodeInt(.minAndroidSdk)
        fileName = c.decodeString(.fileName)
        sizeBytes = c.decodeInt64(.sizeBytes)
        sha256 = c.decodeString(.sha256)
        signingCertSha256 = c.decodeString(.signingCertSha256)
        gitCommit = c.decodeString(.gitCommit)
        builtAt = c.decodeString(.builtAt)
        notes = c.decodeString(.notes)
        source = c.decodeString(.source)
        externalUrl = c.decodeString(.externalUrl)
    }
}

public struct AppUpdateCheckResult: Codable, Sendable, Equatable {
    public var hostId: String
    public var hostName: String
    public var source: String
    public var available: Bool
    public var release: AppUpdateRelease?
    public var releases: [AppUpdateRelease]
    public var updatesDir: String
    public var updatesUrl: String
    public var checkedAt: String

    public init(
        hostId: String = "",
        hostName: String = "",
        source: String = "",
        available: Bool = false,
        release: AppUpdateRelease? = nil,
        releases: [AppUpdateRelease] = [],
        updatesDir: String = "",
        updatesUrl: String = "",
        checkedAt: String = ""
    ) {
        self.hostId = hostId
        self.hostName = hostName
        self.source = source
        self.available = available
        self.release = release
        self.releases = releases
        self.updatesDir = updatesDir
        self.updatesUrl = updatesUrl
        self.checkedAt = checkedAt
    }

    private enum CodingKeys: String, CodingKey {
        case hostId = "host_id"
        case hostName = "host_name"
        case source, available, release, releases
        case updatesDir = "updates_dir"
        case updatesUrl = "updates_url"
        case checkedAt = "checked_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostId = c.decodeString(.hostId)
        hostName = c.decodeString(.hostName)
        source = c.decodeString(.source)
        available = c.decodeBool(.available)
        release = try? c.decodeIfPresent(AppUpdateRelease.self, forKey: .release)
        releases = c.decodeArray(.releases)
        updatesDir = c.decodeString(.updatesDir)
        updatesUrl = c.decodeString(.updatesUrl)
        checkedAt = c.decodeString(.checkedAt)
    }
}

public struct AppUpdateDownloadState: Codable, Sendable, Equatable {
    public var hostId: String
    public var target: String
    public var releaseId: String
    public var versionName: String
    public var versionCode: Int64
    public var phase: String
    public var downloadedBytes: Int64
    public var totalBytes: Int64
    public var localPath: String
    public var sha256: String
    public var errorCode: String
    public var errorMessage: String
    public var updatedAt: String

    public init(
        hostId: String = "",
        target: String = "",
        releaseId: String = "",
        versionName: String = "",
        versionCode: Int64 = 0,
        phase: String = ProtocolConstants.updatePhaseIdle,
        downloadedBytes: Int64 = 0,
        totalBytes: Int64 = 0,
        localPath: String = "",
        sha256: String = "",
        errorCode: String = "",
        errorMessage: String = "",
        updatedAt: String = ""
    ) {
        self.hostId = hostId
        self.target = target
        self.releaseId = releaseId
        self.versionName = versionName
        self.versionCode = versionCode
        self.phase = phase
        self.downloadedBytes = downloadedBytes
        self.totalBytes = totalBytes
        self.localPath = localPath
        self.sha256 = sha256
        self.errorCode = errorCode
        self.errorMessage = errorMessage
        self.updatedAt = updatedAt
    }

    private enum CodingKeys: String, CodingKey {
        case hostId = "host_id"
        case target
        case releaseId = "release_id"
        case versionName = "version_name"
        case versionCode = "version_code"
        case phase
        case downloadedBytes = "downloaded_bytes"
        case totalBytes = "total_bytes"
        case localPath = "local_path"
        case sha256
        case errorCode = "error_code"
        case errorMessage = "error_message"
        case updatedAt = "updated_at"
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        hostId = c.decodeString(.hostId)
        target = c.decodeString(.target)
        releaseId = c.decodeString(.releaseId)
        versionName = c.decodeString(.versionName)
        versionCode = c.decodeInt64(.versionCode)
        phase = c.decodeString(.phase, default: ProtocolConstants.updatePhaseIdle)
        downloadedBytes = c.decodeInt64(.downloadedBytes)
        totalBytes = c.decodeInt64(.totalBytes)
        localPath = c.decodeString(.localPath)
        sha256 = c.decodeString(.sha256)
        errorCode = c.decodeString(.errorCode)
        errorMessage = c.decodeString(.errorMessage)
        updatedAt = c.decodeString(.updatedAt)
    }
}
