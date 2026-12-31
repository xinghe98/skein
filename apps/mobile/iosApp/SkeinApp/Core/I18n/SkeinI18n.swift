import SwiftUI

// MARK: - App Language

public enum AppLanguage: String, Codable, Sendable, CaseIterable, Identifiable {
    case system = ""
    case enUS = "en-US"
    case zhCN = "zh-CN"

    public var id: String { rawValue }
    public var tag: String { rawValue }

    public static func fromTag(_ raw: String?) -> AppLanguage {
        let norm = (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if norm.hasPrefix("zh") { return .zhCN }
        if norm.hasPrefix("en") { return .enUS }
        return .system
    }
}

public func resolveEffectiveLocaleTag(_ language: AppLanguage) -> String {
    switch language {
    case .enUS:
        return "en-US"
    case .zhCN:
        return "zh-CN"
    case .system:
        let preferred = Locale.preferredLanguages.first ?? "en-US"
        return SkeinStringCatalog.isChineseLocale(preferred) ? "zh-CN" : "en-US"
    }
}

// MARK: - Multiplatform Message Spec

public enum UiMessageSpec: Sendable, Equatable {
    case key(String, [String] = [])
    case plain(String)

    public func resolve(localeTag: String) -> String {
        switch self {
        case .key(let key, let args):
            return SkeinStringCatalog.resolveArray(localeTag, key, args)
        case .plain(let text):
            return text
        }
    }
}

// MARK: - Error Localizer

public enum SkeinErrorLocalizer: Sendable {
    private static let knownCodes: [String] = [
        ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
        ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED,
        ProtocolConstants.ERR_PAIRING_EXPIRED,
        ProtocolConstants.ERR_PAIRING_INVALID_CODE,
        ProtocolConstants.ERR_UNAUTHORIZED,
        ProtocolConstants.ERR_RELAY_UNREACHABLE,
        ProtocolConstants.ERR_RELAY_ROUTE_NOT_FOUND,
        ProtocolConstants.ERR_PROJECT_NOT_FOUND,
        ProtocolConstants.ERR_WORKTREE_NOT_FOUND,
        ProtocolConstants.ERR_WORKTREE_CONFLICT,
        ProtocolConstants.ERR_WORKTREE_DIRTY,
        ProtocolConstants.ERR_SESSION_NOT_FOUND,
        ProtocolConstants.ERR_SESSION_BUSY,
        ProtocolConstants.ERR_HARNESS_UNAVAILABLE,
        ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED,
        ProtocolConstants.ERR_APPROVAL_EXPIRED,
        ProtocolConstants.ERR_APPROVAL_NOT_FOUND,
        ProtocolConstants.ERR_ANTIGRAVITY_PRINT_BLOCKED,
        ProtocolConstants.ERR_PEER_DISABLED,
        ProtocolConstants.ERR_PEER_HOP_LIMIT_EXCEEDED,
        ProtocolConstants.ERR_PEER_RATE_LIMITED,
        ProtocolConstants.ERR_PEER_SCOPE_DENIED,
        ProtocolConstants.ERR_PEER_TARGET_NOT_WORKING,
        ProtocolConstants.ERR_QUOTA_EXHAUSTED,
        ProtocolConstants.ERR_UPDATE_NOT_AVAILABLE,
        ProtocolConstants.ERR_UPDATE_CHECKSUM_MISMATCH,
        ProtocolConstants.ERR_UPDATE_INVALID_MANIFEST,
        ProtocolConstants.ERR_HARNESS_UPGRADE_IN_PROGRESS,
        ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS,
        ProtocolConstants.ERR_HARNESS_UPGRADE_UNSUPPORTED,
        ProtocolConstants.ERR_HARNESS_UPGRADE_FAILED,
        ProtocolConstants.ERR_METHOD_NOT_FOUND
    ]

    public static func isPairingShortCode(_ input: String) -> Bool {
        let trimmed = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.uppercased().hasPrefix("SKN-"), !trimmed.hasPrefix("{") else { return false }
        return trimmed.count <= 24
    }

    private static let argKeyAliases: [(canonical: String, keys: [String])] = [
        ("host", ["host", "host_id"]),
        ("expected", ["expected"]),
        ("actual", ["actual"]),
        ("attemptsLeft", ["attemptsLeft", "attempts_left"]),
        ("relayUrl", ["relayUrl", "relay_url"]),
        ("routeId", ["routeId", "route_id"]),
        ("sessionId", ["sessionId", "session_id"]),
        ("projectId", ["projectId", "project_id"]),
        ("worktreeId", ["worktreeId", "worktree_id"]),
        ("branch", ["branch", "source_branch"]),
        ("path", ["path"]),
        ("harness", ["harness"]),
        ("hopDepth", ["hopDepth", "hop_depth"]),
        ("maxHopDepth", ["maxHopDepth", "max_hop_depth"]),
        ("retryAfterSec", ["retryAfterSec", "retry_after_sec"]),
        ("status", ["status"])
    ]

    static func normalizeArgs(_ raw: [String: String]) -> [String: String] {
        var out: [String: String] = [:]
        for entry in argKeyAliases {
            for k in entry.keys {
                if let v = raw[k], !v.isEmpty {
                    out[entry.canonical] = v
                    break
                }
            }
        }
        return out
    }

    static func normalizeArgs(_ raw: [String: Any]) -> [String: String] {
        var stringDict: [String: String] = [:]
        for (k, v) in raw where !(v is NSNull) {
            if let s = v as? String {
                stringDict[k] = s
            } else {
                stringDict[k] = String(describing: v)
            }
        }
        return normalizeArgs(stringDict)
    }

    public static func fromRpcError(_ error: RPCError) -> UiMessageSpec {
        if isQuotaExhaustedRpcError(error) {
            return .key(SkeinStr.err_quota_exhausted)
        }
        var rawArgs: [String: String] = [:]
        for key in error.args.keys {
            let v = error.argString(key)
            if !v.isEmpty { rawArgs[key] = v }
        }
        return fromErrorCode(
            error.errorCode,
            args: normalizeArgs(rawArgs),
            fallbackMessage: error.message
        )
    }

    public static func fromErrorCode(
        _ errorCode: String,
        args: [String: String] = [:],
        fallbackMessage: String = ""
    ) -> UiMessageSpec {
        func val(_ key: String, fallback: String = "") -> String {
            let v = args[key] ?? ""
            return v.isEmpty ? fallback : v
        }
        switch errorCode {
        case ProtocolConstants.ERR_UNAUTHORIZED:
            return .key(SkeinStr.err_unauthorized)
        case ProtocolConstants.ERR_PAIRING_EXPIRED:
            return .key(SkeinStr.err_pairing_expired)
        case ProtocolConstants.ERR_PAIRING_INVALID_CODE:
            return .key(SkeinStr.err_pairing_invalid_code, [val("attemptsLeft", fallback: "?")])
        case ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH:
            return .key(SkeinStr.err_cert_fingerprint_mismatch, [val("host"), val("expected"), val("actual")])
        case ProtocolConstants.ERR_RELAY_UNREACHABLE:
            return .key(SkeinStr.err_relay_unreachable, [val("relayUrl")])
        case ProtocolConstants.ERR_RELAY_ROUTE_NOT_FOUND:
            return .key(SkeinStr.err_relay_route_not_found, [val("routeId")])
        case ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED:
            return .key(SkeinStr.err_relay_e2ee_auth_failed, [val("host"), val("expected"), val("actual")])
        case ProtocolConstants.ERR_PROJECT_NOT_FOUND:
            return .key(SkeinStr.err_project_not_found, [val("projectId", fallback: "?")])
        case ProtocolConstants.ERR_WORKTREE_NOT_FOUND:
            return .key(SkeinStr.err_worktree_not_found, [val("worktreeId", fallback: "?")])
        case ProtocolConstants.ERR_WORKTREE_CONFLICT:
            return .key(SkeinStr.err_worktree_conflict, [val("branch", fallback: "?")])
        case ProtocolConstants.ERR_WORKTREE_DIRTY:
            return .key(SkeinStr.err_worktree_dirty, [val("path", fallback: "?")])
        case ProtocolConstants.ERR_SESSION_NOT_FOUND:
            return .key(SkeinStr.err_session_not_found, [val("sessionId")])
        case ProtocolConstants.ERR_SESSION_BUSY:
            return .key(SkeinStr.err_session_busy)
        case ProtocolConstants.ERR_HARNESS_UNAVAILABLE:
            return .key(SkeinStr.err_harness_unavailable, [val("harness", fallback: "?")])
        case ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED:
            return .key(SkeinStr.err_capability_unsupported)
        case ProtocolConstants.ERR_APPROVAL_EXPIRED:
            return .key(SkeinStr.err_approval_expired)
        case ProtocolConstants.ERR_APPROVAL_NOT_FOUND:
            return .key(SkeinStr.err_approval_not_found)
        case ProtocolConstants.ERR_ANTIGRAVITY_PRINT_BLOCKED:
            return .key(SkeinStr.err_antigravity_print_blocked)
        case ProtocolConstants.ERR_PEER_DISABLED:
            return .key(SkeinStr.err_peer_disabled)
        case ProtocolConstants.ERR_PEER_HOP_LIMIT_EXCEEDED:
            return .key(SkeinStr.err_peer_hop_limit_exceeded, [val("hopDepth", fallback: "?"), val("maxHopDepth", fallback: "?")])
        case ProtocolConstants.ERR_PEER_RATE_LIMITED:
            return .key(SkeinStr.err_peer_rate_limited, [val("retryAfterSec", fallback: "?")])
        case ProtocolConstants.ERR_PEER_SCOPE_DENIED:
            return .key(SkeinStr.err_peer_scope_denied)
        case ProtocolConstants.ERR_PEER_TARGET_NOT_WORKING:
            return .key(SkeinStr.err_peer_target_not_working, [val("status", fallback: "?")])
        case ProtocolConstants.ERR_QUOTA_EXHAUSTED:
            return .key(SkeinStr.err_quota_exhausted)
        case ProtocolConstants.ERR_UPDATE_NOT_AVAILABLE:
            return .key(SkeinStr.err_update_not_available)
        case ProtocolConstants.ERR_UPDATE_CHECKSUM_MISMATCH:
            return .key(SkeinStr.err_update_checksum_mismatch)
        case ProtocolConstants.ERR_UPDATE_INVALID_MANIFEST:
            return .key(SkeinStr.err_update_invalid_manifest)
        case ProtocolConstants.ERR_HARNESS_UPGRADE_IN_PROGRESS:
            return .key(SkeinStr.err_harness_upgrade_in_progress)
        case ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS:
            return .key(SkeinStr.err_harness_upgrade_busy_sessions)
        case ProtocolConstants.ERR_HARNESS_UPGRADE_UNSUPPORTED:
            return .key(SkeinStr.err_harness_upgrade_unsupported)
        case ProtocolConstants.ERR_HARNESS_UPGRADE_FAILED:
            return .key(SkeinStr.err_harness_upgrade_failed)
        case ProtocolConstants.ERR_METHOD_NOT_FOUND:
            return .key(SkeinStr.err_method_not_found)
        default:
            if isQuotaExhaustedMessage(fallbackMessage) {
                return .key(SkeinStr.err_quota_exhausted)
            }
            if !errorCode.isEmpty {
                return .key(SkeinStr.err_generic, [errorCode, fallbackMessage.isEmpty ? errorCode : fallbackMessage])
            }
            return .plain(fallbackMessage.isEmpty ? "Unexpected error" : fallbackMessage)
        }
    }

    private static let embeddedCodeRegex = try? NSRegularExpression(
        pattern: #"\[?(ERR_[A-Z0-9_]+):(-?\d+)?\]?\s*"#
    )

    public static func fromError(_ error: Error) -> UiMessageSpec {
        if let rpc = error as? RPCError {
            return fromRpcError(rpc)
        }
        let msg: String
        if let bridgeErr = error as? IosSkeinBridgeError {
            switch bridgeErr {
            case .rpc(let code, let message, let args):
                return fromErrorCode(code, args: normalizeArgs(args), fallbackMessage: message)
            case .remote(let message):
                msg = message
            default:
                msg = error.localizedDescription
            }
        } else {
            msg = error.localizedDescription
        }
        if let regex = embeddedCodeRegex,
           let match = regex.firstMatch(in: msg, range: NSRange(msg.startIndex..<msg.endIndex, in: msg)),
           let codeRange = Range(match.range(at: 1), in: msg) {
            let code = String(msg[codeRange])
            var cleanMsg = msg
            if let fullRange = Range(match.range, in: msg) {
                cleanMsg = String(msg[fullRange.upperBound...]).trimmingCharacters(in: .whitespacesAndNewlines)
            }
            return fromErrorCode(code, fallbackMessage: cleanMsg.isEmpty ? msg : cleanMsg)
        }
        if let code = knownCodes.first(where: { msg.contains($0) }) {
            return fromErrorCode(code, fallbackMessage: msg)
        }
        if msg.contains("-32601") || msg.lowercased().contains("unknown rpc method") {
            return .key(SkeinStr.err_method_not_found)
        }
        if isQuotaExhaustedMessage(msg) {
            return .key(SkeinStr.err_quota_exhausted)
        }
        return .plain(msg.isEmpty ? String(describing: error) : msg)
    }
}

// MARK: - SwiftUI Environment & Helper

private struct SkeinLocaleEnvironmentKey: EnvironmentKey {
    static let defaultValue: String = "en-US"
}

public extension EnvironmentValues {
    var skeinLocale: String {
        get { self[SkeinLocaleEnvironmentKey.self] }
        set { self[SkeinLocaleEnvironmentKey.self] = newValue }
    }
}

public func skeinTr(_ locale: String, _ key: String, _ args: CustomStringConvertible...) -> String {
    return SkeinStringCatalog.resolveArray(locale, key, args)
}
