import Foundation

// MARK: - Preference Enums

public enum DiffOrderMode: String, Codable, Sendable, CaseIterable, Identifiable {
    case smart = "smart"
    case alpha = "alpha"

    public var id: String { rawValue }

    public static func fromId(_ raw: String?) -> DiffOrderMode {
        (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "alpha" ? .alpha : .smart
    }
}

public enum ApprovalPolicyMode: String, Codable, Sendable, CaseIterable, Identifiable {
    case boundary = "boundary"
    case askAll = "ask_all"

    public var id: String { rawValue }

    public static func fromId(_ raw: String?) -> ApprovalPolicyMode {
        switch (raw ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "ask_all", "ask":
            return .askAll
        case "boundary", "auto_edit":
            return .boundary
        default:
            return .boundary
        }
    }
}

public struct MobileNotificationPrefs: Codable, Sendable, Equatable {
    public var enabled: Bool
    public var onApproval: Bool
    public var onInput: Bool
    public var onDone: Bool
    public var onError: Bool
    public var onPeerAlert: Bool
    public var onlyWhenBackground: Bool
    public var vibrate: Bool
    public var remotePushEnabled: Bool

    public init(
        enabled: Bool = true,
        onApproval: Bool = true,
        onInput: Bool = true,
        onDone: Bool = true,
        onError: Bool = true,
        onPeerAlert: Bool = true,
        onlyWhenBackground: Bool = true,
        vibrate: Bool = true,
        remotePushEnabled: Bool = true
    ) {
        self.enabled = enabled
        self.onApproval = onApproval
        self.onInput = onInput
        self.onDone = onDone
        self.onError = onError
        self.onPeerAlert = onPeerAlert
        self.onlyWhenBackground = onlyWhenBackground
        self.vibrate = vibrate
        self.remotePushEnabled = remotePushEnabled
    }

    public func isEnabled(forKind kind: String) -> Bool {
        guard enabled else { return false }
        switch kind.trimmingCharacters(in: .whitespacesAndNewlines).uppercased() {
        case "APPROVAL": return onApproval
        case "INPUT": return onInput
        case "DONE": return onDone
        case "ERROR": return onError
        case "PEER_ALERT": return onPeerAlert
        case "SECURITY_ALERT": return true
        default: return true
        }
    }

    public func toPushPreferences(liveActivityEnabled: Bool) -> PushPreferencesDto {
        PushPreferencesDto(
            enabled: enabled && remotePushEnabled,
            onApproval: onApproval,
            onInput: onInput,
            onDone: onDone,
            onError: onError,
            onPeerAlert: onPeerAlert,
            liveActivityEnabled: liveActivityEnabled
        )
    }
}

// MARK: - UserDefaults-Backed Preferences (Exact 31 KMP Keys)

public final class IosAppPreferences: @unchecked Sendable {
    public static let keyTheme = "skein.ui.theme_id"
    public static let keyLanguage = "skein.ui.language_tag"
    public static let keyDemoMode = "skein.ui.demo_mode"
    public static let keySidebarView = "skein.ui.sidebar_view"
    public static let keySidebarSort = "skein.ui.sidebar_sort"
    public static let keyInsetCards = "skein.ui.inset_cards"
    public static let keyDiffOrder = "skein.ui.diff_order"
    public static let keyDefaultHarness = "skein.ui.default_harness"
    public static let keyDefaultAccessMode = "skein.ui.default_access_mode"
    public static let keyApprovalPolicy = "skein.ui.approval_policy"
    public static let keyStarredModels = "skein.ui.starred_models"
    public static let keySoundEnabled = "skein.ui.sound_enabled"
    public static let keySoundOnDone = "skein.ui.sound_on_done"
    public static let keySoundOnInput = "skein.ui.sound_on_input"
    public static let keySoundOnAttention = "skein.ui.sound_on_attention"
    public static let keyLiveUpdatesEnabled = "skein.ui.live_updates_enabled"
    public static let keyNotifEnabled = "skein.notif.enabled"
    public static let keyNotifOnApproval = "skein.notif.on_approval"
    public static let keyNotifOnInput = "skein.notif.on_input"
    public static let keyNotifOnDone = "skein.notif.on_done"
    public static let keyNotifOnError = "skein.notif.on_error"
    public static let keyNotifOnPeerAlert = "skein.notif.on_peer_alert"
    public static let keyNotifOnlyWhenBg = "skein.notif.only_when_background"
    public static let keyNotifVibrate = "skein.notif.vibrate"
    public static let keyNotifRemotePush = "skein.notif.remote_push_enabled"
    public static let keyAutoSummonPeek = "skein.notif.auto_summon_peek"
    public static let keyDoneInSightQuiet = "skein.notif.done_in_sight_quiet"
    public static let keyWaitingEscalationEnabled = "skein.notif.waiting_escalation_enabled"
    public static let keyChattyMuteSuggestionEnabled = "skein.notif.chatty_mute_suggestion_enabled"
    public static let keyPushDeviceId = "skein.push.device_id"
    public static let keyComposerDraftsJson = "skein.composer.drafts_json"

    private let defaults: UserDefaults
    private let lock = NSLock()

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    private func readBool(_ key: String, default defaultValue: Bool) -> Bool {
        defaults.object(forKey: key) == nil ? defaultValue : defaults.bool(forKey: key)
    }

    public var themeId: SkeinThemeId {
        get { SkeinThemeId.fromId(defaults.string(forKey: Self.keyTheme)) }
        set { defaults.set(newValue.rawValue, forKey: Self.keyTheme) }
    }

    public var language: AppLanguage {
        get { AppLanguage.fromTag(defaults.string(forKey: Self.keyLanguage)) }
        set { defaults.set(newValue.tag, forKey: Self.keyLanguage) }
    }

    public var demoMode: Bool {
        get { readBool(Self.keyDemoMode, default: false) }
        set { defaults.set(newValue, forKey: Self.keyDemoMode) }
    }

    public var sessionGroupMode: SessionGroupMode {
        get { SessionGroupMode.fromWireValue(defaults.string(forKey: Self.keySidebarView)) }
        set { defaults.set(newValue.wireValue, forKey: Self.keySidebarView) }
    }

    public var sessionSortOrder: SessionSortOrder {
        get { SessionSortOrder.fromWireValue(defaults.string(forKey: Self.keySidebarSort)) }
        set { defaults.set(newValue.wireValue, forKey: Self.keySidebarSort) }
    }

    public var insetCards: Bool {
        get { readBool(Self.keyInsetCards, default: true) }
        set { defaults.set(newValue, forKey: Self.keyInsetCards) }
    }

    public var diffOrder: DiffOrderMode {
        get { DiffOrderMode.fromId(defaults.string(forKey: Self.keyDiffOrder)) }
        set { defaults.set(newValue.rawValue, forKey: Self.keyDiffOrder) }
    }

    public var defaultHarness: String {
        get {
            let v = defaults.string(forKey: Self.keyDefaultHarness)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            return v.isEmpty ? ProtocolConstants.harnessCodex : v
        }
        set { defaults.set(newValue, forKey: Self.keyDefaultHarness) }
    }

    public var defaultAccessMode: String {
        get {
            let v = defaults.string(forKey: Self.keyDefaultAccessMode)?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            return v.isEmpty ? ProtocolConstants.accessFullAuto : v
        }
        set { defaults.set(newValue, forKey: Self.keyDefaultAccessMode) }
    }

    public var approvalPolicy: ApprovalPolicyMode {
        get { ApprovalPolicyMode.fromId(defaults.string(forKey: Self.keyApprovalPolicy)) }
        set { defaults.set(newValue.rawValue, forKey: Self.keyApprovalPolicy) }
    }

    public var starredModels: Set<String> {
        get {
            guard let raw = defaults.string(forKey: Self.keyStarredModels) else { return [] }
            return Set(raw.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty })
        }
        set {
            defaults.set(newValue.sorted().joined(separator: "\n"), forKey: Self.keyStarredModels)
        }
    }

    public var soundPrefs: NotificationSoundPrefs {
        get {
            NotificationSoundPrefs(
                enabled: readBool(Self.keySoundEnabled, default: true),
                onDone: readBool(Self.keySoundOnDone, default: true),
                onInput: readBool(Self.keySoundOnInput, default: true),
                onAttention: readBool(Self.keySoundOnAttention, default: true)
            )
        }
        set {
            defaults.set(newValue.enabled, forKey: Self.keySoundEnabled)
            defaults.set(newValue.onDone, forKey: Self.keySoundOnDone)
            defaults.set(newValue.onInput, forKey: Self.keySoundOnInput)
            defaults.set(newValue.onAttention, forKey: Self.keySoundOnAttention)
        }
    }

    public var liveUpdatesEnabled: Bool {
        get { readBool(Self.keyLiveUpdatesEnabled, default: true) }
        set { defaults.set(newValue, forKey: Self.keyLiveUpdatesEnabled) }
    }

    public var notificationPrefs: MobileNotificationPrefs {
        get {
            MobileNotificationPrefs(
                enabled: readBool(Self.keyNotifEnabled, default: true),
                onApproval: readBool(Self.keyNotifOnApproval, default: true),
                onInput: readBool(Self.keyNotifOnInput, default: true),
                onDone: readBool(Self.keyNotifOnDone, default: true),
                onError: readBool(Self.keyNotifOnError, default: true),
                onPeerAlert: readBool(Self.keyNotifOnPeerAlert, default: true),
                onlyWhenBackground: readBool(Self.keyNotifOnlyWhenBg, default: true),
                vibrate: readBool(Self.keyNotifVibrate, default: true),
                remotePushEnabled: readBool(Self.keyNotifRemotePush, default: true)
            )
        }
        set {
            defaults.set(newValue.enabled, forKey: Self.keyNotifEnabled)
            defaults.set(newValue.onApproval, forKey: Self.keyNotifOnApproval)
            defaults.set(newValue.onInput, forKey: Self.keyNotifOnInput)
            defaults.set(newValue.onDone, forKey: Self.keyNotifOnDone)
            defaults.set(newValue.onError, forKey: Self.keyNotifOnError)
            defaults.set(newValue.onPeerAlert, forKey: Self.keyNotifOnPeerAlert)
            defaults.set(newValue.onlyWhenBackground, forKey: Self.keyNotifOnlyWhenBg)
            defaults.set(newValue.vibrate, forKey: Self.keyNotifVibrate)
            defaults.set(newValue.remotePushEnabled, forKey: Self.keyNotifRemotePush)
        }
    }

    public var autoSummonPeek: Bool {
        get { readBool(Self.keyAutoSummonPeek, default: false) }
        set { defaults.set(newValue, forKey: Self.keyAutoSummonPeek) }
    }

    public var doneInSightQuiet: Bool {
        get { readBool(Self.keyDoneInSightQuiet, default: true) }
        set { defaults.set(newValue, forKey: Self.keyDoneInSightQuiet) }
    }

    public var waitingEscalationEnabled: Bool {
        get { readBool(Self.keyWaitingEscalationEnabled, default: true) }
        set { defaults.set(newValue, forKey: Self.keyWaitingEscalationEnabled) }
    }

    public var chattyMuteSuggestionEnabled: Bool {
        get { readBool(Self.keyChattyMuteSuggestionEnabled, default: true) }
        set { defaults.set(newValue, forKey: Self.keyChattyMuteSuggestionEnabled) }
    }

    public var composerDraftsJson: String {
        get { defaults.string(forKey: Self.keyComposerDraftsJson) ?? "" }
        set {
            if newValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                defaults.removeObject(forKey: Self.keyComposerDraftsJson)
            } else {
                defaults.set(newValue, forKey: Self.keyComposerDraftsJson)
            }
        }
    }

    public func getOrCreateDeviceId() -> String {
        lock.lock()
        defer { lock.unlock() }
        if let existing = defaults.string(forKey: Self.keyPushDeviceId)?.trimmingCharacters(in: .whitespacesAndNewlines),
           !existing.isEmpty {
            return existing
        }
        let generated = UUID().uuidString
        defaults.set(generated, forKey: Self.keyPushDeviceId)
        return generated
    }
}
