import Foundation

public enum SkeinLanguagePreference: String, CaseIterable, Identifiable, Codable, Sendable {
    case auto = "auto"
    case enUS = "en-US"
    case zhCN = "zh-CN"

    public var id: String { rawValue }

    public var resolvedBCP47Tag: String {
        switch self {
        case .enUS:
            return "en-US"
        case .zhCN:
            return "zh-CN"
        case .auto:
            let preferred = Locale.preferredLanguages.first ?? Locale.current.identifier
            if preferred.lowercased().hasPrefix("zh") {
                return "zh-CN"
            }
            return "en-US"
        }
    }

    public var resolvedLprojIdentifier: String {
        resolvedBCP47Tag == "zh-CN" ? "zh-Hans" : "en"
    }
}

public enum L10nKey: String, CaseIterable, Sendable {
    case navHosts
    case navSessions
    case navApprovals
    case navSettings
    case appSubtitle
    case zeroTelemetryShort
    case zeroTelemetryFull
    case commonClose
    case commonCopy
    case commonCopied
    case commonDelete
    case commonCancel
    case commonDone
    case commonDismiss
    case hostsTitle
    case hostsPairAction
    case hostsEmptyTitle
    case hostsEmptyBody
    case hostsEmptyButton
    case hostsConnect
    case hostsDisconnect
    case hostsReconnect
    case hostsModeWSS
    case hostsModeRelay
    case hostsModeSSH
    case hostsModeLocal
    case hostPhaseLive
    case hostPhaseSyncing
    case hostPhaseConnectingWSS
    case hostPhaseFallbackRelay
    case hostPhaseConnectingSSH
    case hostPhaseConnectingLocal
    case hostPhaseDisconnected
    case syncingBadge
    case hostLastErrorPrefix
    case hostsRelayRouteLabel
    case pairModalTitle
    case pairModeScan
    case pairModePaste
    case pairScanHint
    case pairTorchOn
    case pairTorchOff
    case pairPasteClipboard
    case pairInputPlaceholder
    case pairShortCodeHint
    case pairPreviewBadge
    case pairChannelDirectWSS
    case pairChannelRelayFallback
    case pairOneTimeCode
    case pairFingerprintLabel
    case pairRelayKeyLabel
    case pairExpiryCountdown
    case pairExpiredBadge
    case pairAndConnectButton
    case pairCameraDeniedTitle
    case pairCameraDeniedBody
    case pairCameraOpenSettings
    case pairCameraUnavailable
    case pairLoadSampleBundle
    case pairInvalidJSON
    case sessionsTitle
    case sessionsSearchPrompt
    case sessionsEmptyTitle
    case sessionsEmptyBody
    case filterAll
    case filterNeedsApproval
    case filterRunning
    case filterIdle
    case statusIdle
    case statusRunning
    case statusWaitingApproval
    case statusError
    case statusStopped
    case unreadApprovalsCount
    case timelineSelectPrompt
    case timelineEmptyTitle
    case timelineEmptyBody
    case timelineThoughtLabel
    case timelineThoughtStreaming
    case timelineWorkLogSection
    case timelineToolCallsSection
    case timelineErrorTitle
    case timelineRecoverable
    case timelineFatal
    case timelineRoleUser
    case timelineRoleAssistant
    case timelineRoleSystem
    case timelineSteeredBadge
    case timelineStreamingBadge
    case optimisticPending
    case optimisticDeliveryFailed
    case composerPlaceholderAsk
    case composerPlaceholderSteer
    case composerSend
    case composerSteer
    case composerStop
    case capUnsupportedSteer
    case capUnsupportedCancel
    case capUnsupportedNote
    case toolStatusRunning
    case toolStatusDone
    case toolStatusFailed
    case toolStatusPending
    case approvalsTitle
    case approvalsEmptyTitle
    case approvalsEmptyBody
    case approvalSyncingLocked
    case approvalApprove
    case approvalAlways
    case approvalDeny
    case approvalKindCommand
    case approvalKindFileEdit
    case approvalKindNetwork
    case approvalKindMCP
    case approvalDefaultShellLabel
    case approvalPendingStripTitle
    case approvalReviewAll
    case securityModalTitle
    case securityModalBodyCert
    case securityModalBodyRelay
    case securityExpectedLabel
    case securityActualLabel
    case securityActionRepin
    case securityActionDisconnect
    case settingsTitle
    case settingsLanguageSection
    case settingsLanguagePicker
    case settingsLanguageAuto
    case settingsLanguageEnglish
    case settingsLanguageChinese
    case settingsThemeSection
    case settingsThemePicker
    case settingsDemoSection
    case settingsDemoToggle
    case settingsDemoHint
    case settingsSimCertMismatch
    case settingsSimRelayAuthFailed
    case settingsSimSyncLockout
    case settingsSimOptimisticFail
    case settingsSimReset
    case settingsRuntimeSection
    case settingsProtocolVersion
    case settingsTelemetryStatus
    case settingsTelemetryNone
    case settingsWebViewStatus
    case settingsWebViewNone
    case settingsBridgeStatus
    case settingsBridgeLinked
    case settingsBridgePending
    case errParseError = "ERR_PARSE_ERROR"
    case errInvalidRequest = "ERR_INVALID_REQUEST"
    case errMethodNotFound = "ERR_METHOD_NOT_FOUND"
    case errInvalidParams = "ERR_INVALID_PARAMS"
    case errInternal = "ERR_INTERNAL"
    case errUnauthorized = "ERR_UNAUTHORIZED"
    case errPairingExpired = "ERR_PAIRING_EXPIRED"
    case errPairingInvalidCode = "ERR_PAIRING_INVALID_CODE"
    case errCertFingerprintMismatch = "ERR_CERT_FINGERPRINT_MISMATCH"
    case errRelayUnreachable = "ERR_RELAY_UNREACHABLE"
    case errRelayRouteNotFound = "ERR_RELAY_ROUTE_NOT_FOUND"
    case errRelayE2EEAuthFailed = "ERR_RELAY_E2EE_AUTH_FAILED"
    case errProjectNotFound = "ERR_PROJECT_NOT_FOUND"
    case errWorktreeNotFound = "ERR_WORKTREE_NOT_FOUND"
    case errWorktreeConflict = "ERR_WORKTREE_CONFLICT"
    case errWorktreeDirty = "ERR_WORKTREE_DIRTY"
    case errSessionNotFound = "ERR_SESSION_NOT_FOUND"
    case errSessionBusy = "ERR_SESSION_BUSY"
    case errHarnessUnavailable = "ERR_HARNESS_UNAVAILABLE"
    case errCapabilityUnsupported = "ERR_CAPABILITY_UNSUPPORTED"
    case errApprovalNotFound = "ERR_APPROVAL_NOT_FOUND"
    case errApprovalExpired = "ERR_APPROVAL_EXPIRED"
    case errAntigravityPrintBlocked = "ERR_ANTIGRAVITY_PRINT_BLOCKED"
}

public enum L10n {
    public static func string(
        _ key: L10nKey,
        preference: SkeinLanguagePreference = .auto,
        args: [String: String] = [:]
    ) -> String {
        let lproj = preference.resolvedLprojIdentifier
        let template = rawTemplate(for: key.rawValue, lproj: lproj)
        return substitute(template, args: args)
    }

    public static func formatRPCError(
        _ error: RPCError,
        preference: SkeinLanguagePreference = .auto
    ) -> String {
        guard let key = L10nKey(rawValue: error.errorCode.rawValue) else {
            return error.message.isEmpty ? error.errorCode.rawValue : error.message
        }
        var args: [String: String] = [:]
        if let rawArgs = error.args {
            for (k, v) in rawArgs {
                args[k] = v.displayString
            }
        }
        // Normalize snake_case wire aliases to camelCase template placeholders.
        if args["host"] == nil, let hostID = args["host_id"] { args["host"] = hostID }
        if args["attemptsLeft"] == nil, let left = args["attempts_left"] { args["attemptsLeft"] = left }
        if args["sessionId"] == nil, let sid = args["session_id"] { args["sessionId"] = sid }
        if args["relayUrl"] == nil, let url = args["relay_url"] { args["relayUrl"] = url }
        if args["routeId"] == nil, let rid = args["route_id"] { args["routeId"] = rid }
        if args["projectId"] == nil, let pid = args["project_id"] { args["projectId"] = pid }
        if args["worktreeId"] == nil, let wid = args["worktree_id"] { args["worktreeId"] = wid }
        if args["approvalId"] == nil, let aid = args["approval_id"] { args["approvalId"] = aid }

        let defaults: [String: String] = [
            "host": "unknown",
            "expected": "-",
            "actual": "-",
            "attemptsLeft": "0",
            "branch": "-",
            "path": "-",
            "sessionId": "-",
            "relayUrl": "-",
            "routeId": "-",
            "projectId": "-",
            "worktreeId": "-",
            "approvalId": "-",
            "harness": "-",
            "capability": "-"
        ]
        for (k, fallback) in defaults where args[k] == nil || args[k]?.isEmpty == true {
            args[k] = fallback
        }
        return string(key, preference: preference, args: args)
    }

    public static func phaseLabel(_ phase: ConnectionPhase, preference: SkeinLanguagePreference) -> String {
        switch phase {
        case .live: return string(.hostPhaseLive, preference: preference)
        case .syncingSeq: return string(.hostPhaseSyncing, preference: preference)
        case .connectingWSS: return string(.hostPhaseConnectingWSS, preference: preference)
        case .fallbackRelay: return string(.hostPhaseFallbackRelay, preference: preference)
        case .connectingSSH: return string(.hostPhaseConnectingSSH, preference: preference)
        case .connectingLocal: return string(.hostPhaseConnectingLocal, preference: preference)
        case .disconnected: return string(.hostPhaseDisconnected, preference: preference)
        }
    }

    public static func transportLabel(_ mode: TransportMode, preference: SkeinLanguagePreference) -> String {
        switch mode {
        case .wss: return string(.hostsModeWSS, preference: preference)
        case .relay: return string(.hostsModeRelay, preference: preference)
        case .ssh: return string(.hostsModeSSH, preference: preference)
        case .local: return string(.hostsModeLocal, preference: preference)
        }
    }

    public static func sessionStatusLabel(_ status: SessionStatus, preference: SkeinLanguagePreference) -> String {
        switch status {
        case .idle: return string(.statusIdle, preference: preference)
        case .running: return string(.statusRunning, preference: preference)
        case .waitingApproval: return string(.statusWaitingApproval, preference: preference)
        case .error: return string(.statusError, preference: preference)
        case .stopped: return string(.statusStopped, preference: preference)
        }
    }

    public static func approvalKindLabel(_ kind: ApprovalKind, preference: SkeinLanguagePreference) -> String {
        switch kind {
        case .command: return string(.approvalKindCommand, preference: preference)
        case .fileEdit: return string(.approvalKindFileEdit, preference: preference)
        case .network: return string(.approvalKindNetwork, preference: preference)
        case .mcp: return string(.approvalKindMCP, preference: preference)
        }
    }

    public static func workStatusLabel(_ status: String, preference: SkeinLanguagePreference) -> String {
        switch status {
        case "running": return string(.toolStatusRunning, preference: preference)
        case "done": return string(.toolStatusDone, preference: preference)
        case "failed": return string(.toolStatusFailed, preference: preference)
        default: return string(.toolStatusPending, preference: preference)
        }
    }

    private static func rawTemplate(for key: String, lproj: String) -> String {
        if let path = Bundle.module.path(forResource: lproj, ofType: "lproj"),
           let lprojBundle = Bundle(path: path) {
            let sentinel = "__SKEIN_MISSING__"
            let value = lprojBundle.localizedString(forKey: key, value: sentinel, table: "Localizable")
            if value != sentinel {
                return value
            }
        }
        if let catalog = CatalogFallback.shared.table[key]?[lproj] {
            return catalog
        }
        if let enFallback = CatalogFallback.shared.table[key]?["en"] {
            return enFallback
        }
        return key
    }

    private static func substitute(_ template: String, args: [String: String]) -> String {
        var result = template
        for (name, value) in args {
            result = result.replacingOccurrences(of: "{\(name)}", with: value)
        }
        return result
    }
}

private final class CatalogFallback: @unchecked Sendable {
    static let shared = CatalogFallback()
    let table: [String: [String: String]]

    private struct XCStringsDoc: Decodable {
        struct Entry: Decodable {
            struct Loc: Decodable {
                struct Unit: Decodable {
                    let value: String
                }
                let stringUnit: Unit?
            }
            let localizations: [String: Loc]?
        }
        let strings: [String: Entry]
    }

    private init() {
        var loaded: [String: [String: String]] = [:]
        if let url = Bundle.module.url(forResource: "Localizable", withExtension: "xcstrings"),
           let data = try? Data(contentsOf: url),
           let doc = try? JSONDecoder().decode(XCStringsDoc.self, from: data) {
            for (key, entry) in doc.strings {
                var langs: [String: String] = [:]
                if let locs = entry.localizations {
                    for (lang, loc) in locs {
                        if let value = loc.stringUnit?.value {
                            langs[lang] = value
                        }
                    }
                }
                loaded[key] = langs
            }
        }
        if loaded.isEmpty {
            loaded = Self.inlineEmergencyDefaults
        }
        self.table = loaded
    }

    private static let inlineEmergencyDefaults: [String: [String: String]] = [
        "ERR_CERT_FINGERPRINT_MISMATCH": [
            "en": "Host {host} TLS fingerprint mismatch (expected {expected}, got {actual}).",
            "zh-Hans": "主机 {host} TLS 指纹不匹配 (期望 {expected}，实际 {actual})。"
        ],
        "ERR_RELAY_E2EE_AUTH_FAILED": [
            "en": "E2EE Relay host key verification failed for {host} (expected {expected}, got {actual}).",
            "zh-Hans": "端到端中继主机 {host} 密钥校验失败 (期望 {expected}，实际 {actual})。"
        ],
        "ERR_PAIRING_INVALID_CODE": [
            "en": "Invalid pairing code ({attemptsLeft} attempts remaining).",
            "zh-Hans": "配对码无效 (剩余尝试次数: {attemptsLeft})。"
        ],
        "ERR_UNAUTHORIZED": [
            "en": "Authentication failed or token expired.",
            "zh-Hans": "鉴权失败或令牌已失效。"
        ],
        "ERR_PAIRING_EXPIRED": [
            "en": "Pairing code has expired. Generate a new code and retry.",
            "zh-Hans": "配对码已过期，请重新生成配对码后再试。"
        ],
        "ERR_ANTIGRAVITY_PRINT_BLOCKED": [
            "en": "Policy guard: calling agy with -p/--print is strictly forbidden.",
            "zh-Hans": "合规守卫: 严禁使用 -p/--print 调用 agy。"
        ]
    ]
}
