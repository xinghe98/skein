import Combine
import Foundation
import SwiftUI

// MARK: - PTY Stream Notifications

public extension Notification.Name {
    static let skeinPTYOutputChunk = Notification.Name("io.github.xinghe98.skein.ptyOutputChunk")
    static let skeinPTYSessionClosed = Notification.Name("io.github.xinghe98.skein.ptySessionClosed")
}

// MARK: - Navigation & UI Enums

public enum MainTab: String, CaseIterable, Identifiable, Sendable {
    case sessions
    case hosts
    case usage
    case settings

    public var id: String { rawValue }
}

public enum SettingsCategory: String, CaseIterable, Identifiable, Sendable {
    case appearance = "appearance"
    case notifications = "notifications"
    case general = "general"
    case modelRoles = "roles"
    case harnesses = "harnesses"
    case collaboration = "collaboration"
    case projects = "projects"
    case hosts = "hosts"
    case troubleshooting = "troubleshooting"
    case about = "about"

    public var id: String { rawValue }
    public var slug: String { rawValue }

    public static func fromSlug(_ raw: String) -> SettingsCategory? {
        let norm = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return allCases.first(where: { $0.slug == norm })
    }
}

public enum DetailRoute: Hashable, Identifiable, Sendable {
    case thread(String)
    case newDraftThread
    case qrPairing
    case approvals
    case archivedSessions
    case settingsCategory(SettingsCategory)

    public var id: String {
        switch self {
        case .thread(let sid): return "thread:\(sid)"
        case .newDraftThread: return "newDraftThread"
        case .qrPairing: return "qrPairing"
        case .approvals: return "approvals"
        case .archivedSessions: return "archivedSessions"
        case .settingsCategory(let cat): return "settings:\(cat.slug)"
        }
    }
}

public enum ReviewTab: String, CaseIterable, Identifiable, Sendable {
    case chat
    case diff
    case files
    case artifacts
    case plan

    public var id: String { rawValue }
}

public enum SessionFilter: String, CaseIterable, Identifiable, Sendable {
    case all
    case needsApproval
    case running
    case idle

    public var id: String { rawValue }
}

// MARK: - Toast Model (5 Semantic Tones)

public enum SkeinToastTone: String, Sendable, Equatable {
    case neutral
    case info
    case success
    case warning
    case danger

    public var defaultDurationSeconds: TimeInterval? {
        switch self {
        case .neutral, .info, .success: return 4.0
        case .warning: return 7.0
        case .danger: return nil // Sticky until manually dismissed
        }
    }
}

public struct SkeinToastItem: Identifiable, Sendable, Equatable {
    public let id: UInt64
    public var title: UiMessageSpec
    public var body: UiMessageSpec?
    public var tone: SkeinToastTone
    public var durationSeconds: TimeInterval?
    public var key: String?
    public var seq: UInt64

    public init(
        id: UInt64,
        title: UiMessageSpec,
        body: UiMessageSpec? = nil,
        tone: SkeinToastTone = .neutral,
        durationSeconds: TimeInterval? = nil,
        key: String? = nil,
        seq: UInt64 = 0
    ) {
        self.id = id
        self.title = title
        self.body = body
        self.tone = tone
        self.durationSeconds = durationSeconds ?? tone.defaultDurationSeconds
        self.key = key
        self.seq = seq
    }
}

// MARK: - Main App Store

@MainActor
public final class SkeinAppStore: ObservableObject {
    public static let appVersion = "0.1.45"
    public static let maxVisibleToasts = 4
    private static let seqPersistThrottleSeconds: TimeInterval = 2.0
    private static let draftPersistDebounceNanos: UInt64 = 300_000_000
    private static let maxConcurrentHostAutoConnects = 4

    // Core dependencies
    public let bridge: GomobileSwiftBridge
    public let client: IosSkeinClient
    public let preferences: IosAppPreferences
    public let tokenStore: KeychainTokenStore
    public let hostTokenRepository: KeychainHostTokenRepository
    public let liveActivityDriver: SwiftLiveActivityDriver
    public let notificationDriver: SwiftNotificationDriver
    public let soundPlayer: SkeinSoundPlayer

    // Snapshot & precomputed state
    @Published public var snapshot: StateSnapshot = StateSnapshot()
    @Published public var digests: [String: SessionDigest] = [:]
    @Published public var groupedSessions: [SidebarGroup] = []
    @Published public var attentionBuckets: AttentionBucketsDto = AttentionBucketsDto()
    @Published public var liveActivitySnapshot: LiveActivitySnapshotDto?
    @Published public var activeTimelineItems: [TimelineRenderItemDto] = []
    @Published public var activeActivitySummary: ActivitySummary = ActivitySummary()
    @Published public var activeSubagentsByParent: [String: [ActiveSubagentItem]] = [:]
    @Published public var isBridgeLinked: Bool = false
    @Published public var isAppActive: Bool = true
    @Published public var lastSnapshotRevision: Int64 = 0

    // Navigation
    @Published public var activeTab: MainTab = .sessions
    @Published public var navigationPath: [DetailRoute] = [] {
        didSet {
            handleNavigationPathDidChange(from: oldValue, to: navigationPath)
        }
    }
    @Published public var activeReviewTab: ReviewTab = .chat
    @Published public var sessionFilter: SessionFilter = .all

    // Sidebar / Grouping / Filtering
    @Published public var groupMode: SessionGroupMode
    @Published public var sortOrder: SessionSortOrder
    @Published public var collapsedGroups: Set<String> = []
    @Published public var searchQuery: String = ""
    @Published public var selectedHostFilter: String = ""

    // Preferences mirrored for SwiftUI reactivity
    @Published public var themeId: SkeinThemeId
    @Published public var language: AppLanguage
    @Published public var demoMode: Bool
    @Published public var insetCards: Bool
    @Published public var diffOrder: DiffOrderMode
    @Published public var defaultHarness: String
    @Published public var defaultAccessMode: String
    @Published public var approvalPolicy: ApprovalPolicyMode
    @Published public var starredModels: Set<String>
    @Published public var soundPrefs: NotificationSoundPrefs
    @Published public var liveUpdatesEnabled: Bool
    @Published public var notificationPrefs: MobileNotificationPrefs
    @Published public var notificationsAuthorized: Bool = false
    @Published public var liveActivityAuthorized: Bool = false

    // Composer drafts
    @Published public var composerDrafts: PersistedComposerDrafts
    @Published public var activeNewDraftKey: String? = nil

    // Toasts, blocking security alert, approval peek & dismissed session errors
    @Published public var toasts: [SkeinToastItem] = []
    @Published public var securityAlert: SecurityAlertEvent?
    @Published public var approvalPeek: ApprovalRequest?
    @Published public var deferredApprovalIds: Set<String> = []
    @Published public var dismissedSessionErrorKeys: [String: Set<String>] = [:]

    // PTY terminal state
    @Published public var activePtyId: String?

    // Push device token state
    @Published public var apnsAlertToken: SkeinAppLifecycleRelay.ApnsAlertTokenPayload?
    @Published public var liveActivityPushToken: SkeinAppLifecycleRelay.ApnsAlertTokenPayload?
    @Published public var liveActivityStartToken: SkeinAppLifecycleRelay.ApnsAlertTokenPayload?

    // On-demand feature caches
    @Published public var usageSummary: UsageSummaryResult?
    @Published public var usageQuotas: UsageQuotasResult?
    @Published public var appUpdateCheck: AppUpdateCheckResult?
    @Published public var syncProgressByHost: [String: (replayed: Int64, target: Int64, done: Bool)] = [:]

    // Derived convenience
    public var palette: SkeinWidgetPalette { themeId.palette }
    public var effectiveLocaleTag: String { resolveEffectiveLocaleTag(language) }
    public var activeThreadSessionId: String? {
        guard case .thread(let sid) = navigationPath.last else { return nil }
        return sid
    }
    public var pendingApprovals: [ApprovalRequest] { snapshot.allApprovals() }
    public var totalPendingApprovalCount: Int { pendingApprovals.count }

    /// Pending approvals excluding deferred items; falls back to all `pendingApprovals`
    /// when every pending approval has been deferred so the user is never deadlocked
    /// unable to inspect or act on deferred approvals.
    public var approvalPeekQueue: [ApprovalRequest] {
        let pending = pendingApprovals
        let active = pending.filter { !deferredApprovalIds.contains($0.approvalId) }
        return active.isEmpty ? pending : active
    }

    // Internal bookkeeping
    private var nextToastId: UInt64 = 1
    private var toastDismissTasks: [UInt64: Task<Void, Never>] = [:]
    private var pendingHostSeqs: [String: Int64] = [:]
    private var lastPersistedHostSeqs: [String: Int64] = [:]
    private var seqPersistTask: Task<Void, Never>?
    private var draftPersistTask: Task<Void, Never>?
    private var autoConnectTask: Task<Void, Never>?
    private var resumeConnectionsTask: Task<Void, Never>?
    private var threadHydrationTask: Task<Void, Never>?
    private var isAutoConnectingHosts = false
    private var isUpdatingNavigationInStore = false
    private var coldStartHydratedSessions: Set<String> = []
    private var suppressedAutoPeekIds: Set<String> = []
    private var inFlightApprovalIds: Set<String> = []
    private var pushTokenSinkAdapter: StorePushTokenSinkAdapter?
    private var liveActivityTokenCleared = false
    private var lastRegisteredPushSignatureByHost: [String: String] = [:]
    private var inFlightPushSignatureByHost: [String: String] = [:]
    private var wasLiveActivityActive = false
    private var didEmitTerminalForInactive = false
    private var hasBaselineSnapshot = false
    private var hydratedBaselineHosts: Set<String> = []
    private var prevApprovalIds: Set<String> = []
    private var prevSessionStatusById: [String: String] = [:]
    private var prevSessionErrorKeyById: [String: String] = [:]
    private var prevHostPhaseById: [String: String] = [:]
    private var prevPeerAlertIds: Set<String> = []
    private var lastBadgeCount: Int = -1
    private var didBootstrap = false
    private let encoder = JSONEncoder()
    private let sortedEncoder: JSONEncoder = {
        let enc = JSONEncoder()
        enc.outputFormatting = [.sortedKeys]
        return enc
    }()
    private let decoder = JSONDecoder()

    public init(
        bridge: GomobileSwiftBridge = GomobileSwiftBridge(),
        preferences: IosAppPreferences = IosAppPreferences(),
        tokenStore: KeychainTokenStore = KeychainTokenStore(),
        liveActivityDriver: SwiftLiveActivityDriver = SwiftLiveActivityDriver(),
        notificationDriver: SwiftNotificationDriver = .shared
    ) {
        self.bridge = bridge
        self.client = IosSkeinClient(bridge: bridge)
        self.preferences = preferences
        self.tokenStore = tokenStore
        self.hostTokenRepository = KeychainHostTokenRepository(driver: tokenStore)
        self.liveActivityDriver = liveActivityDriver
        self.notificationDriver = notificationDriver
        self.soundPlayer = SkeinSoundPlayer(initialPrefs: preferences.soundPrefs)

        self.themeId = preferences.themeId
        self.language = preferences.language
        self.demoMode = preferences.demoMode
        self.groupMode = preferences.sessionGroupMode
        self.sortOrder = preferences.sessionSortOrder
        self.insetCards = preferences.insetCards
        self.diffOrder = preferences.diffOrder
        self.defaultHarness = preferences.defaultHarness
        self.defaultAccessMode = preferences.defaultAccessMode
        self.approvalPolicy = preferences.approvalPolicy
        self.starredModels = preferences.starredModels
        self.soundPrefs = preferences.soundPrefs
        self.liveUpdatesEnabled = preferences.liveUpdatesEnabled
        self.notificationPrefs = preferences.notificationPrefs
        self.composerDrafts = Self.decodeDrafts(preferences.composerDraftsJson)
        self.isBridgeLinked = bridge.isLinked

        SkeinFonts.registerBundledFontIfNeeded()
        configureDriversAndLifecycle()
    }

    deinit {
        seqPersistTask?.cancel()
        draftPersistTask?.cancel()
        autoConnectTask?.cancel()
        resumeConnectionsTask?.cancel()
        threadHydrationTask?.cancel()
        for task in toastDismissTasks.values { task.cancel() }
    }

    // MARK: - Bootstrap & Lifecycle

    public func bootstrap() {
        guard !didBootstrap else { return }
        didBootstrap = true

        client.setPreferredGrouping(mode: groupMode, sortOrder: sortOrder, query: searchQuery)
        client.start { [weak self] event in
            Task { @MainActor [weak self] in
                self?.handleClientEvent(event)
            }
        }

        notificationDriver.updateForegroundPolicy(
            onlyWhenBackground: notificationPrefs.onlyWhenBackground,
            activeSessionId: activeThreadSessionId ?? ""
        )
        refreshNotificationAuthorizationStatus()
        if notificationPrefs.enabled {
            notificationDriver.requestAuthorizationIfNotDetermined(
                callback: ClosureNotificationAuthCallback { [weak self] granted in
                    guard let self else { return }
                    self.notificationsAuthorized = granted
                    self.refreshNotificationAuthorizationStatus()
                    if granted {
                        self.registerPushTokensIfPossible()
                    }
                }
            )
        }

        Task { @MainActor [weak self] in
            guard let self else { return }
            await self.client.setLocale(self.effectiveLocaleTag)
            let savedHosts = self.hostTokenRepository.getAllHosts()
            for rec in savedHosts where !rec.host.id.isEmpty && rec.lastSeq > 0 {
                self.lastPersistedHostSeqs[rec.host.id] = max(self.lastPersistedHostSeqs[rec.host.id] ?? 0, rec.lastSeq)
            }
            if !savedHosts.isEmpty {
                await self.client.restoreHosts(savedHosts)
                self.startAutoConnectRestoredHosts(savedHosts)
            } else {
                await self.client.refreshSnapshot(forceFull: true)
            }
        }
    }

    private func startAutoConnectRestoredHosts(_ records: [StoredHostRecord]) {
        let hostIds = records
            .map { $0.host.id.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        guard !hostIds.isEmpty else { return }

        autoConnectTask?.cancel()
        isAutoConnectingHosts = true
        let clientRef = client
        let maxConcurrent = Self.maxConcurrentHostAutoConnects

        autoConnectTask = Task { @MainActor [weak self] in
            defer {
                if let self {
                    self.isAutoConnectingHosts = false
                    self.autoConnectTask = nil
                }
            }
            await withTaskGroup(of: Void.self) { group in
                var inFlight = 0
                for hostId in hostIds {
                    guard !Task.isCancelled else { break }
                    if let hs = self?.snapshot.hosts.first(where: { $0.host.id == hostId }),
                       hs.isLive || hs.isConnectingOrSyncing {
                        continue
                    }
                    if inFlight >= maxConcurrent {
                        await group.next()
                        inFlight -= 1
                    }
                    inFlight += 1
                    group.addTask {
                        try? await clientRef.connectHost(hostId: hostId)
                    }
                }
                await group.waitForAll()
            }
        }
    }

    private func configureDriversAndLifecycle() {
        notificationDriver.setDeepLinkHandler { [weak self] rawURL in
            self?.handleDeepLink(rawURL)
        }
        let sinkAdapter = StorePushTokenSinkAdapter(store: self)
        pushTokenSinkAdapter = sinkAdapter
        liveActivityDriver.setPushTokenSink(sink: sinkAdapter)

        SkeinAppLifecycleRelay.shared.attach(
            onAlertToken: { [weak self] payload in
                self?.handlePushAlertTokenUpdate(
                    tokenHex: payload.tokenHex,
                    environment: payload.environment,
                    topic: payload.topic
                )
            },
            onLiveActivityToken: { [weak self] payload in
                self?.handleLiveActivityTokenUpdate(
                    tokenHex: payload.tokenHex,
                    environment: payload.environment,
                    topic: payload.topic
                )
            },
            onLiveActivityStartToken: { [weak self] payload in
                self?.handleLiveActivityStartTokenUpdate(
                    tokenHex: payload.tokenHex,
                    environment: payload.environment,
                    topic: payload.topic
                )
            },
            onNetworkAvailable: { [weak self] in
                self?.handleNetworkAvailable()
            },
            onDeepLink: { [weak self] rawURL in
                self?.handleDeepLink(rawURL)
            },
            onForeground: { [weak self] in
                self?.handleAppForeground()
            },
            onBackground: { [weak self] in
                self?.handleAppBackground()
            }
        )
    }

    private func refreshNotificationAuthorizationStatus() {
        notificationDriver.queryAuthorizationStatus(
            callback: ClosureNotificationStatusCallback { [weak self] notifEnabled, liveEnabled in
                guard let self else { return }
                self.notificationsAuthorized = notifEnabled
                self.liveActivityAuthorized = liveEnabled
                if notifEnabled || (self.liveUpdatesEnabled && liveEnabled) {
                    self.registerPushTokensIfPossible()
                }
            }
        )
    }

    private func resumeConnectionsCoordinated() {
        guard !isAutoConnectingHosts, resumeConnectionsTask == nil else { return }
        let clientRef = client
        resumeConnectionsTask = Task { @MainActor [weak self] in
            defer { self?.resumeConnectionsTask = nil }
            try? await clientRef.resumeConnections()
            guard !Task.isCancelled else { return }
            await clientRef.refreshSnapshot(forceFull: false)
        }
    }

    public func handleAppForeground() {
        isAppActive = true
        notificationDriver.updateForegroundPolicy(
            onlyWhenBackground: notificationPrefs.onlyWhenBackground,
            activeSessionId: activeThreadSessionId ?? ""
        )
        refreshNotificationAuthorizationStatus()
        if liveActivitySnapshot?.active != true {
            wasLiveActivityActive = false
            didEmitTerminalForInactive = false
            liveActivityDriver.endLiveActivity()
        }
        resumeConnectionsCoordinated()
    }

    public func handleAppBackground() {
        isAppActive = false
        flushComposerDrafts()
        flushPendingHostSeqs()
        syncLiveActivity()
    }

    public func handleNetworkAvailable() {
        resumeConnectionsCoordinated()
    }

    // MARK: - Client Event Handling

    private func handleClientEvent(_ event: IosSkeinClientEvent) {
        switch event {
        case .snapshotUpdated(let update):
            guard update.revision >= lastSnapshotRevision else { return }
            lastSnapshotRevision = update.revision

            let prevHostPhases = prevHostPhaseById
            let snap = update.snapshot
            snapshot = snap
            digests = update.digests
            groupedSessions = update.groupedSessions
            attentionBuckets = update.attentionBuckets
            liveActivitySnapshot = update.liveActivitySnapshot
            if update.activeSessionId == activeThreadSessionId {
                if let items = update.activeTimelineItems {
                    activeTimelineItems = items
                }
                if let summary = update.activeActivitySummary {
                    activeActivitySummary = summary
                }
            }
            activeSubagentsByParent = buildActiveSubagentsByParent(snapshot: snap)

            processSnapshotTransitions(update: update)

            if !demoMode {
                var shouldFlushSeqImmediately = false
                for hs in snap.hosts {
                    let hid = hs.host.id.trimmingCharacters(in: .whitespacesAndNewlines)
                    guard !hid.isEmpty else { continue }
                    if hs.syncLocalSeq > 0 {
                        scheduleHostSeqPersist(hostId: hid, seq: hs.syncLocalSeq)
                    }
                    if prevHostPhases[hid] != ProtocolConstants.phaseDisconnected &&
                        hs.phase == ProtocolConstants.phaseDisconnected {
                        shouldFlushSeqImmediately = true
                    }
                }
                if shouldFlushSeqImmediately {
                    flushPendingHostSeqs()
                }
            }

            syncLiveActivity()
            updateApprovalPeekIfNeeded()

            var hasLiveHost = false
            for hs in snap.hosts where hs.isLive {
                let hid = hs.host.id.trimmingCharacters(in: .whitespacesAndNewlines)
                guard !hid.isEmpty else { continue }
                hasLiveHost = true
                if prevHostPhases[hid] != ProtocolConstants.phaseLive {
                    lastRegisteredPushSignatureByHost.removeValue(forKey: hid)
                }
            }
            if hasLiveHost {
                registerPushTokensIfPossible()
            }

            hydrateActiveThreadOnColdStartIfNeeded(snapshot: snap)

        case .tokenRotated(let hostId, let newToken):
            hostTokenRepository.saveToken(hostId: hostId, token: newToken)

        case .tokenExpired(let hostId, let reason):
            showToast(
                title: SkeinErrorLocalizer.fromErrorCode(reason, args: ["host": hostId]),
                tone: .warning,
                key: "token_expired:\(hostId)"
            )

        case .securityAlert(let alert):
            securityAlert = alert
            soundPlayer.play(.attention)
            let locale = effectiveLocaleTag
            let hostLabel = alert.hostName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                ? alert.hostId
                : alert.hostName
            let errBody = SkeinErrorLocalizer.fromErrorCode(
                alert.errorCode,
                args: [
                    "host": hostLabel,
                    "expected": alert.expected,
                    "actual": alert.actual
                ]
            ).resolve(localeTag: locale)
            dispatchLocalNotification(
                id: "security:\(alert.id)",
                kind: "SECURITY_ALERT",
                title: skeinTr(locale, SkeinStr.notif_title_security_alert, hostLabel),
                body: errBody.isEmpty ? skeinTr(locale, SkeinStr.notif_body_error_fallback) : errBody,
                sessionId: "",
                hostId: alert.hostId,
                deepLink: "skein://hosts",
                badgeCount: max(lastBadgeCount, 1)
            )

        case .syncProgress(let hostId, let replayed, let target, let done):
            syncProgressByHost[hostId] = (replayed: replayed, target: target, done: done)

        case .ptyOutput(let ptyId, let data):
            NotificationCenter.default.post(
                name: .skeinPTYOutputChunk,
                object: nil,
                userInfo: ["ptyId": ptyId, "data": data]
            )

        case .ptyClosed(let ptyId, let errorMessage):
            if activePtyId == ptyId { activePtyId = nil }
            NotificationCenter.default.post(
                name: .skeinPTYSessionClosed,
                object: nil,
                userInfo: ["ptyId": ptyId, "error": errorMessage]
            )
            if !errorMessage.isEmpty {
                showToast(title: .plain(errorMessage), tone: .warning, key: "pty_closed:\(ptyId)")
            }

        case .connectionEvent(let hostId, _, let connected, _):
            if !connected && !hostId.isEmpty {
                flushPendingHostSeqs()
            }

        case .hostSeqAdvanced(let hostId, let seq):
            scheduleHostSeqPersist(hostId: hostId, seq: seq)
        }
    }

    private func hydrateActiveThreadOnColdStartIfNeeded(snapshot snap: StateSnapshot) {
        guard let sid = activeThreadSessionId,
              !sid.isEmpty,
              activeTimelineItems.isEmpty,
              !coldStartHydratedSessions.contains(sid),
              let hostId = snap.sessions[sid]?.hostId,
              !hostId.isEmpty,
              snap.hosts.first(where: { $0.host.id == hostId })?.isLive == true else {
            return
        }
        coldStartHydratedSessions.insert(sid)
        launchThreadHydration(sessionId: sid, hostId: hostId)
    }

    // MARK: - Navigation & Deep Links

    private func handleNavigationPathDidChange(from oldPath: [DetailRoute], to newPath: [DetailRoute]) {
        guard !isUpdatingNavigationInStore else { return }
        let prevSid: String? = {
            guard case .thread(let s) = oldPath.last else { return nil }
            return s
        }()
        let nextSid: String? = {
            guard case .thread(let s) = newPath.last else { return nil }
            return s
        }()

        if prevSid != nextSid {
            client.setActiveThreadSessionId(nextSid)
            notificationDriver.updateForegroundPolicy(
                onlyWhenBackground: notificationPrefs.onlyWhenBackground,
                activeSessionId: nextSid ?? ""
            )
            if let nextSid {
                notificationDriver.cancelForSession(sessionId: nextSid)
            }
            Task { @MainActor [weak self] in
                guard let self, self.activeThreadSessionId == nextSid else { return }
                self.activeTimelineItems = []
                self.activeActivitySummary = ActivitySummary()
                if let nextSid {
                    self.activeNewDraftKey = nil
                    self.launchThreadHydration(sessionId: nextSid, hostId: nil)
                } else {
                    self.threadHydrationTask?.cancel()
                    self.threadHydrationTask = nil
                    if self.navigationPath.last != .newDraftThread {
                        self.activeNewDraftKey = nil
                    }
                }
            }
        } else if oldPath.last == .newDraftThread && newPath.last != .newDraftThread {
            Task { @MainActor [weak self] in
                guard let self, self.navigationPath.last != .newDraftThread else { return }
                self.activeNewDraftKey = nil
            }
        }
    }

    private func launchThreadHydration(sessionId trimmed: String, hostId: String?) {
        threadHydrationTask?.cancel()
        threadHydrationTask = Task { @MainActor [weak self] in
            guard let self else { return }
            if let resolvedHost = hostId ?? self.snapshot.sessions[trimmed]?.hostId, !resolvedHost.isEmpty {
                try? await self.client.hydrateSessionTimeline(hostId: resolvedHost, sessionId: trimmed)
                guard !Task.isCancelled, self.activeThreadSessionId == trimmed else { return }
            }
            if let items = try? await self.client.fetchInterleavedTimeline(sessionId: trimmed) {
                guard !Task.isCancelled, self.activeThreadSessionId == trimmed else { return }
                self.activeTimelineItems = items
            }
            if let summary = try? await self.client.fetchSessionActivitySummary(sessionId: trimmed) {
                guard !Task.isCancelled, self.activeThreadSessionId == trimmed else { return }
                self.activeActivitySummary = summary
            }
        }
    }

    public func openThread(_ sessionId: String, hostId: String? = nil) {
        let trimmed = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }

        activeTimelineItems = []
        activeActivitySummary = ActivitySummary()
        activeNewDraftKey = nil

        if activeTab != .sessions {
            activeTab = .sessions
        }

        isUpdatingNavigationInStore = true
        if let last = navigationPath.last {
            switch last {
            case .thread(let cur):
                if cur == trimmed {
                    break
                } else if let existingIdx = navigationPath.firstIndex(of: .thread(trimmed)) {
                    navigationPath = Array(navigationPath.prefix(existingIdx + 1))
                } else {
                    navigationPath.append(.thread(trimmed))
                }
            case .newDraftThread:
                navigationPath[navigationPath.count - 1] = .thread(trimmed)
            default:
                navigationPath = [.thread(trimmed)]
            }
        } else {
            navigationPath = [.thread(trimmed)]
        }
        isUpdatingNavigationInStore = false

        activeReviewTab = .chat
        client.setActiveThreadSessionId(trimmed)
        notificationDriver.cancelForSession(sessionId: trimmed)
        notificationDriver.updateForegroundPolicy(
            onlyWhenBackground: notificationPrefs.onlyWhenBackground,
            activeSessionId: trimmed
        )
        launchThreadHydration(sessionId: trimmed, hostId: hostId)
    }

    public func openNewDraftThread(projectId: String? = nil, worktreeId: String? = nil, draftKey: String? = nil) {
        let trimmedProjectId = projectId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let trimmedWorktreeId = worktreeId?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let key: String = {
            if let draftKey, !draftKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                return draftKey.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            return "project:\(trimmedProjectId)"
        }()

        if !trimmedProjectId.isEmpty && composerDrafts.newSessionDrafts[key] == nil {
            let matchedHostId = snapshot.projects.first(where: { $0.id == trimmedProjectId })?.hostId ?? ""
            let resolvedAccessMode = defaultAccessMode.isEmpty ? ProtocolConstants.accessFullAuto : defaultAccessMode
            let nonPlanMode = resolvedAccessMode == ProtocolConstants.accessPlan
                ? ProtocolConstants.accessFullAuto
                : resolvedAccessMode
            composerDrafts.newSessionDrafts[key] = PersistedNewSessionDraft(
                hostId: matchedHostId,
                projectId: trimmedProjectId,
                worktreeId: trimmedWorktreeId,
                harness: defaultHarness.isEmpty ? ProtocolConstants.harnessCodex : defaultHarness,
                accessMode: resolvedAccessMode,
                nonPlanAccessMode: nonPlanMode,
                updatedAtMs: Int64(Date().timeIntervalSince1970 * 1000)
            )
            persistComposerDrafts()
        }

        threadHydrationTask?.cancel()
        threadHydrationTask = nil
        activeNewDraftKey = key
        activeTab = .sessions

        isUpdatingNavigationInStore = true
        if let last = navigationPath.last {
            switch last {
            case .newDraftThread, .thread:
                navigationPath[navigationPath.count - 1] = .newDraftThread
            default:
                navigationPath.append(.newDraftThread)
            }
        } else {
            navigationPath = [.newDraftThread]
        }
        isUpdatingNavigationInStore = false

        client.setActiveThreadSessionId(nil)
        activeTimelineItems = []
        activeActivitySummary = ActivitySummary()
        notificationDriver.updateForegroundPolicy(
            onlyWhenBackground: notificationPrefs.onlyWhenBackground,
            activeSessionId: ""
        )
    }

    public func openApprovals() {
        activeTab = .sessions
        navigationPath = [.approvals]
        notificationDriver.cancelApprovals()
    }

    public func openQrPairing() {
        activeTab = .hosts
        navigationPath = [.qrPairing]
    }

    public func openArchivedSessions() {
        activeTab = .sessions
        navigationPath = [.archivedSessions]
    }

    public func openSettingsCategory(_ category: SettingsCategory) {
        activeTab = .settings
        navigationPath = [.settingsCategory(category)]
    }

    public func handleDeepLink(_ rawURL: String) {
        let trimmed = rawURL.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.lowercased().hasPrefix("skein://"),
              let url = URL(string: trimmed) else { return }
        let host = (url.host ?? "").lowercased()
        let pathSegments = url.pathComponents.filter { $0 != "/" }
        let queryItems = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
        let queryHost = queryItems.first(where: { $0.name == "host" })?.value

        switch host {
        case "sessions":
            activeTab = .sessions
            navigationPath = []
            client.setActiveThreadSessionId(nil)
        case "session":
            if let sid = pathSegments.first, !sid.isEmpty {
                openThread(sid, hostId: queryHost)
            }
        case "approvals":
            openApprovals()
        case "pair", "pairing":
            openQrPairing()
        case "hosts":
            activeTab = .hosts
            navigationPath = []
        case "usage":
            activeTab = .usage
            navigationPath = []
        case "settings":
            if let slug = pathSegments.first, let cat = SettingsCategory.fromSlug(slug) {
                openSettingsCategory(cat)
            } else {
                activeTab = .settings
                navigationPath = []
            }
        default:
            break
        }
    }

    // MARK: - Grouping, Search & Preferences Actions

    public func setGroupMode(_ mode: SessionGroupMode) {
        groupMode = mode
        preferences.sessionGroupMode = mode
        syncGroupingToClient()
    }

    public func setSortOrder(_ order: SessionSortOrder) {
        sortOrder = order
        preferences.sessionSortOrder = order
        syncGroupingToClient()
    }

    public func setSearchQuery(_ query: String) {
        searchQuery = query
        syncGroupingToClient()
    }

    public func toggleGroupCollapsed(_ groupKey: String) {
        if collapsedGroups.contains(groupKey) {
            collapsedGroups.remove(groupKey)
        } else {
            collapsedGroups.insert(groupKey)
        }
    }

    private func syncGroupingToClient() {
        client.setPreferredGrouping(mode: groupMode, sortOrder: sortOrder, query: searchQuery)
        Task {
            if let groups = try? await client.fetchGroupedSessions(mode: groupMode, sortOrder: sortOrder, query: searchQuery) {
                groupedSessions = groups
            }
        }
    }

    public func setTheme(_ next: SkeinThemeId) {
        themeId = next
        preferences.themeId = next
        syncLiveActivity()
    }

    public func setLanguage(_ next: AppLanguage) {
        language = next
        preferences.language = next
        Task { await client.setLocale(effectiveLocaleTag) }
        syncLiveActivity()
        registerPushTokensIfPossible()
    }

    public func setSoundPrefs(_ next: NotificationSoundPrefs) {
        soundPrefs = next
        preferences.soundPrefs = next
        soundPlayer.updatePrefs(next)
    }

    public func setNotificationPrefs(_ next: MobileNotificationPrefs) {
        notificationPrefs = next
        preferences.notificationPrefs = next
        notificationDriver.updateForegroundPolicy(
            onlyWhenBackground: next.onlyWhenBackground,
            activeSessionId: activeThreadSessionId ?? ""
        )
        if !next.enabled {
            lastBadgeCount = 0
            notificationDriver.clearAll()
            unregisterPushDevicesForKnownHosts()
        } else if !next.remotePushEnabled {
            unregisterPushDevicesForKnownHosts()
        } else {
            registerPushTokensIfPossible()
        }
    }

    public func setLiveUpdatesEnabled(_ enabled: Bool) {
        liveUpdatesEnabled = enabled
        preferences.liveUpdatesEnabled = enabled
        if enabled {
            syncLiveActivity()
            registerPushTokensIfPossible()
        } else {
            wasLiveActivityActive = false
            didEmitTerminalForInactive = false
            liveActivityDriver.endLiveActivity()
            if notificationPrefs.enabled && notificationPrefs.remotePushEnabled {
                if let alertHex = apnsAlertToken?.tokenHex, !alertHex.isEmpty {
                    registerPushTokensIfPossible()
                } else {
                    unregisterPushDevicesForKnownHosts()
                }
            }
        }
    }

    public func setInsetCards(_ enabled: Bool) {
        insetCards = enabled
        preferences.insetCards = enabled
    }

    public func setDiffOrder(_ mode: DiffOrderMode) {
        diffOrder = mode
        preferences.diffOrder = mode
    }

    public func setDefaultHarness(_ harness: String) {
        defaultHarness = harness
        preferences.defaultHarness = harness
    }

    public func setDefaultAccessMode(_ mode: String) {
        defaultAccessMode = mode
        preferences.defaultAccessMode = mode
    }

    public func setApprovalPolicy(_ mode: ApprovalPolicyMode) {
        approvalPolicy = mode
        preferences.approvalPolicy = mode
    }

    public func toggleStarredModel(_ modelKey: String) {
        if starredModels.contains(modelKey) {
            starredModels.remove(modelKey)
        } else {
            starredModels.insert(modelKey)
        }
        preferences.starredModels = starredModels
    }

    // MARK: - Composer Drafts

    public func draftText(for sessionId: String) -> String {
        composerDrafts.sessionDrafts[sessionId]?.text ?? ""
    }

    public func saveComposerDraft(sessionId: String, text: String, attachments: [ContextAttachment] = []) {
        let trimmedKey = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedKey.isEmpty else { return }
        if text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && attachments.isEmpty {
            composerDrafts.sessionDrafts.removeValue(forKey: trimmedKey)
        } else {
            composerDrafts.sessionDrafts[trimmedKey] = ComposerDraft(
                text: text,
                attachments: attachments,
                updatedAtMs: Int64(Date().timeIntervalSince1970 * 1000)
            )
        }
        persistComposerDrafts()
    }

    public func saveNewSessionDraft(key: String, draft: PersistedNewSessionDraft) {
        let trimmedKey = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedKey.isEmpty else { return }
        if draft.prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty &&
            draft.attachments.isEmpty &&
            draft.projectId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            composerDrafts.newSessionDrafts.removeValue(forKey: trimmedKey)
        } else {
            var updated = draft
            if updated.updatedAtMs <= 0 {
                updated.updatedAtMs = Int64(Date().timeIntervalSince1970 * 1000)
            }
            composerDrafts.newSessionDrafts[trimmedKey] = updated
        }
        persistComposerDrafts()
    }

    public func deleteNewSessionDraft(key: String) {
        let trimmedKey = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedKey.isEmpty else { return }
        composerDrafts.newSessionDrafts.removeValue(forKey: trimmedKey)
        flushComposerDrafts()
    }

    private func persistComposerDrafts() {
        draftPersistTask?.cancel()
        draftPersistTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: Self.draftPersistDebounceNanos)
            guard !Task.isCancelled, let self else { return }
            self.draftPersistTask = nil
            self.writeComposerDraftsToPreferences()
        }
    }

    public func flushComposerDrafts() {
        draftPersistTask?.cancel()
        draftPersistTask = nil
        writeComposerDraftsToPreferences()
    }

    private func writeComposerDraftsToPreferences() {
        if composerDrafts.sessionDrafts.isEmpty && composerDrafts.newSessionDrafts.isEmpty {
            preferences.composerDraftsJson = ""
            return
        }
        if let data = try? encoder.encode(composerDrafts),
           let raw = String(data: data, encoding: .utf8) {
            preferences.composerDraftsJson = raw
        }
    }

    private static func decodeDrafts(_ raw: String) -> PersistedComposerDrafts {
        guard !raw.isEmpty,
              let data = raw.data(using: .utf8),
              let decoded = try? JSONDecoder().decode(PersistedComposerDrafts.self, from: data) else {
            return PersistedComposerDrafts()
        }
        return decoded
    }

    // MARK: - Toasts, Security Alert, Approval Peek & Session Error Dismiss

    public func showToast(
        title: UiMessageSpec,
        body: UiMessageSpec? = nil,
        tone: SkeinToastTone = .neutral,
        durationSeconds: TimeInterval? = nil,
        key: String? = nil
    ) {
        let resolvedDuration = durationSeconds ?? tone.defaultDurationSeconds
        if let idx = toasts.firstIndex(where: { existing in
            if let key { return existing.key == key }
            return existing.key == nil && existing.title == title && existing.body == body && existing.tone == tone
        }) {
            var refreshed = toasts[idx]
            refreshed.title = title
            refreshed.body = body
            refreshed.tone = tone
            refreshed.durationSeconds = resolvedDuration
            refreshed.seq += 1
            toasts[idx] = refreshed
            scheduleToastDismiss(item: refreshed)
            return
        }

        let item = SkeinToastItem(
            id: nextToastId,
            title: title,
            body: body,
            tone: tone,
            durationSeconds: resolvedDuration,
            key: key
        )
        nextToastId += 1
        toasts.append(item)
        if toasts.count > Self.maxVisibleToasts {
            let excess = toasts.count - Self.maxVisibleToasts
            let overflow = Array(toasts.prefix(excess))
            toasts.removeFirst(excess)
            for dropped in overflow {
                toastDismissTasks.removeValue(forKey: dropped.id)?.cancel()
            }
        }
        scheduleToastDismiss(item: item)
    }

    public func dismissToast(id: UInt64) {
        toastDismissTasks.removeValue(forKey: id)?.cancel()
        toasts.removeAll { $0.id == id }
    }

    public func dismissSecurityAlert() {
        securityAlert = nil
    }

    public func dismissApprovalPeek() {
        if let cur = approvalPeek {
            suppressedAutoPeekIds.insert(cur.approvalId)
        }
        approvalPeek = nil
    }

    public func deferCurrentApprovalPeek() {
        guard let cur = approvalPeek else { return }
        deferredApprovalIds.insert(cur.approvalId)
        approvalPeek = approvalPeekQueue.first(where: { $0.approvalId != cur.approvalId })
    }

    public func advanceApprovalPeek(afterResolving approvalId: String) {
        deferredApprovalIds.remove(approvalId)
        suppressedAutoPeekIds.remove(approvalId)
        guard approvalPeek?.approvalId == approvalId else { return }
        let remaining = pendingApprovals.filter { $0.approvalId != approvalId }
        if let nextNonDeferred = remaining.first(where: { !deferredApprovalIds.contains($0.approvalId) }) {
            approvalPeek = nextNonDeferred
        } else {
            approvalPeek = remaining.first
        }
    }

    public func dismissSessionError(sessionId: String, key: String) {
        let sid = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        let errKey = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !sid.isEmpty, !errKey.isEmpty else { return }
        var keys = dismissedSessionErrorKeys[sid] ?? []
        keys.insert(errKey)
        dismissedSessionErrorKeys[sid] = keys
    }

    public func isSessionErrorDismissed(sessionId: String, key: String) -> Bool {
        let sid = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        let errKey = key.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !sid.isEmpty, !errKey.isEmpty else { return false }
        return dismissedSessionErrorKeys[sid]?.contains(errKey) == true
    }

    public func clearDismissedSessionError(sessionId: String) {
        let sid = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !sid.isEmpty else { return }
        dismissedSessionErrorKeys.removeValue(forKey: sid)
    }

    private func scheduleToastDismiss(item: SkeinToastItem) {
        toastDismissTasks.removeValue(forKey: item.id)?.cancel()
        guard let seconds = item.durationSeconds, seconds > 0 else { return }
        let id = item.id
        let expectedSeq = item.seq
        toastDismissTasks[id] = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
            guard !Task.isCancelled, let self else { return }
            if self.toasts.first(where: { $0.id == id })?.seq == expectedSeq {
                self.dismissToast(id: id)
            }
        }
    }

    // MARK: - Snapshot Transitions, Local Notifications & Sounds

    private struct PendingLocalNotification {
        let id: String
        let kind: String
        let title: String
        let body: String
        let sessionId: String
        let hostId: String
        let deepLink: String
        let badgeCount: Int
    }

    private func isHostBaselined(_ hostId: String, snapshot snap: StateSnapshot) -> Bool {
        guard hasBaselineSnapshot else { return false }
        let hid = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !hid.isEmpty {
            return hydratedBaselineHosts.contains(hid)
        }
        if snap.hosts.count == 1 {
            let singleHostId = snap.hosts[0].host.id.trimmingCharacters(in: .whitespacesAndNewlines)
            return hydratedBaselineHosts.contains(singleHostId)
        }
        return hydratedBaselineHosts.contains("") || (demoMode && !hydratedBaselineHosts.isEmpty)
    }

    private func sessionDeepLink(sessionId: String, hostId: String) -> String {
        let trimmedSid = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedSid.isEmpty else { return "skein://sessions" }
        let encodedSid = trimmedSid.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? trimmedSid
        let trimmedHost = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedHost.isEmpty {
            let encodedHost = trimmedHost.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? trimmedHost
            return "skein://session/\(encodedSid)?host=\(encodedHost)"
        }
        return "skein://session/\(encodedSid)"
    }

    private func summarizeApprovalForNotification(_ req: ApprovalRequest) -> String {
        let candidates = [
            req.questions.first?.question ?? "",
            req.title,
            req.command,
            req.filePath,
            req.message
        ]
        for raw in candidates {
            let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty {
                return summarizeTextSnippet(trimmed, maxChars: 120)
            }
        }
        return ""
    }

    private func summarizeTextSnippet(_ raw: String, maxChars: Int = 140) -> String {
        let normalized = raw.replacingOccurrences(of: "\r\n", with: "\n")
        guard let firstLine = normalized
            .split(separator: "\n", omittingEmptySubsequences: true)
            .map({ $0.trimmingCharacters(in: .whitespacesAndNewlines) })
            .first(where: { !$0.isEmpty }) else {
            return ""
        }
        let collapsed = firstLine
            .split(whereSeparator: { $0.isWhitespace })
            .joined(separator: " ")
        guard collapsed.count > maxChars else { return collapsed }
        let cutLen = max(1, maxChars - 1)
        return String(collapsed.prefix(cutLen)).trimmingCharacters(in: .whitespaces) + "…"
    }

    private func isSecurityErrorCode(_ errorCode: String) -> Bool {
        errorCode == ProtocolConstants.errCertFingerprintMismatch ||
            errorCode == ProtocolConstants.errRelayE2eeAuthFailed
    }

    private func processSnapshotTransitions(update: ClientSnapshotUpdate) {
        let snap = update.snapshot
        let isPartial = update.partial
        let allApprovals = snap.allApprovals()
        let currentApprovalIds = Set(allApprovals.map(\.approvalId))
        let currentSessionStatuses = snap.sessions.mapValues(\.status)

        var currentSessionErrors: [String: String] = [:]
        if isPartial {
            for (sid, errKey) in prevSessionErrorKeyById where snap.sessions[sid] != nil && snap.timelines[sid] == nil {
                currentSessionErrors[sid] = errKey
            }
        }
        for (sid, tl) in snap.timelines {
            if let err = tl.lastError?.error {
                currentSessionErrors[sid] = "\(err.errorCode):\(err.message)"
            } else {
                currentSessionErrors[sid] = ""
            }
        }

        var currentHostPhases: [String: String] = [:]
        var hostNameById: [String: String] = [:]
        for hs in snap.hosts {
            let hid = hs.host.id.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !hid.isEmpty else { continue }
            currentHostPhases[hid] = hs.phase
            let hname = hs.host.name.trimmingCharacters(in: .whitespacesAndNewlines)
            hostNameById[hid] = hname.isEmpty ? hid : hname
        }

        var projectNameById: [String: String] = [:]
        for proj in snap.projects {
            projectNameById[proj.id] = proj.name
        }

        var currentPeerAlerts: [String: (sessionId: String, message: PeerMessage)] = [:]
        for (sid, tl) in snap.timelines {
            for pm in tl.peerMessages where pm.kind == ProtocolConstants.peerMsgAlert {
                let key = pm.id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                    ? "\(sid):\(pm.deliveredSeq):\(pm.createdAt)"
                    : pm.id
                currentPeerAlerts[key] = (sessionId: sid, message: pm)
            }
        }
        let currentPeerAlertIds = Set(currentPeerAlerts.keys)

        // Compute badge count (unmuted approvals + unmuted error/unread sessions)
        var unmutedApprovalSessionIds: Set<String> = []
        var unmutedApprovalCount = 0
        for req in allApprovals {
            let sess = snap.sessions[req.sessionId]
            if sess?.muted == true || sess?.archived == true { continue }
            unmutedApprovalCount += 1
            if !req.sessionId.isEmpty {
                unmutedApprovalSessionIds.insert(req.sessionId)
            }
        }
        var unmutedExtraBadgeCount = 0
        for sess in snap.sessions.values {
            if sess.archived || sess.muted || sess.ephemeral { continue }
            if unmutedApprovalSessionIds.contains(sess.id) { continue }
            if sess.status == ProtocolConstants.sessionError || sess.unread {
                unmutedExtraBadgeCount += 1
            }
        }
        let badgeCount = unmutedApprovalCount + unmutedExtraBadgeCount
        syncNotificationBadge(count: badgeCount)

        let locale = effectiveLocaleTag
        let viewedSessionId = activeThreadSessionId
        let doneInSightQuiet = preferences.doneInSightQuiet

        var pendingNotifications: [PendingLocalNotification] = []
        var notifiedApprovalSessionIds: Set<String> = []
        var sawNeedsInput = false
        var sawDone = false
        var sawAttention = false

        // 1. New pending approvals / questions
        for req in allApprovals {
            if prevApprovalIds.contains(req.approvalId) { continue }
            let sess = snap.sessions[req.sessionId]
            if sess?.muted == true || sess?.archived == true { continue }
            let hostId = sess?.hostId ?? ""
            guard isHostBaselined(hostId, snapshot: snap) else { continue }

            sawNeedsInput = true
            if !req.sessionId.isEmpty {
                notifiedApprovalSessionIds.insert(req.sessionId)
            }

            let isInput = req.isQuestion || req.boundary == ProtocolConstants.boundaryQuestion
            let kind = isInput ? "INPUT" : "APPROVAL"
            let hostName = hostNameById[hostId] ?? ""
            let projectName = (sess?.projectId).flatMap { projectNameById[$0] } ?? ""
            let sessionLabel = [sess?.title ?? "", projectName, hostName]
                .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
                .first(where: { !$0.isEmpty }) ?? "Skein"

            let summary = summarizeApprovalForNotification(req)
            let titleKey = isInput ? SkeinStr.notif_title_input : SkeinStr.notif_title_approval
            let fallbackBodyKey = isInput ? SkeinStr.notif_body_input_fallback : SkeinStr.notif_body_approval_fallback
            let deepLink = (isInput && !req.sessionId.isEmpty)
                ? sessionDeepLink(sessionId: req.sessionId, hostId: hostId)
                : "skein://approvals"

            pendingNotifications.append(PendingLocalNotification(
                id: "approval:\(req.approvalId)",
                kind: kind,
                title: skeinTr(locale, titleKey, sessionLabel),
                body: summary.isEmpty ? skeinTr(locale, fallbackBodyKey) : summary,
                sessionId: req.sessionId,
                hostId: hostId,
                deepLink: deepLink,
                badgeCount: badgeCount
            ))
        }

        // 2. Session transitions (needs-input, done, error)
        for (sid, sess) in snap.sessions {
            guard isHostBaselined(sess.hostId, snapshot: snap) else { continue }
            let prevStatus = prevSessionStatusById[sid]
            let hostName = hostNameById[sess.hostId] ?? ""
            let projectName = projectNameById[sess.projectId] ?? ""
            let sessionLabel = [sess.title, projectName, hostName, sid]
                .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
                .first(where: { !$0.isEmpty }) ?? "Skein"

            // Session entering waiting_approval without a separate new approval record
            if prevStatus != ProtocolConstants.sessionWaitingApproval &&
                sess.status == ProtocolConstants.sessionWaitingApproval &&
                !notifiedApprovalSessionIds.contains(sid) &&
                !sess.muted && !sess.archived && !sess.ephemeral {
                sawNeedsInput = true
                pendingNotifications.append(PendingLocalNotification(
                    id: "input:\(sid):\(sess.lastSeq)",
                    kind: "INPUT",
                    title: skeinTr(locale, SkeinStr.notif_title_input, sessionLabel),
                    body: skeinTr(locale, SkeinStr.notif_body_input_fallback),
                    sessionId: sid,
                    hostId: sess.hostId,
                    deepLink: sessionDeepLink(sessionId: sid, hostId: sess.hostId),
                    badgeCount: badgeCount
                ))
            }

            // Running turn transitioning to idle (DONE)
            if prevStatus == ProtocolConstants.sessionRunning &&
                sess.status == ProtocolConstants.sessionIdle {
                let suppressDone = isAppActive && viewedSessionId == sid && doneInSightQuiet
                if !sess.muted && !sess.archived && !sess.ephemeral && !suppressDone {
                    sawDone = true
                    let lastAssistantRaw = snap.timelines[sid]?.messages
                        .last(where: {
                            $0.role == ProtocolConstants.roleAssistant &&
                                !$0.content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                        })?.content ?? ""
                    let snippet = summarizeTextSnippet(lastAssistantRaw)
                    pendingNotifications.append(PendingLocalNotification(
                        id: "done:\(sid):\(sess.lastSeq)",
                        kind: "DONE",
                        title: skeinTr(locale, SkeinStr.notif_title_done, sessionLabel),
                        body: snippet.isEmpty ? skeinTr(locale, SkeinStr.notif_body_done_fallback) : snippet,
                        sessionId: sid,
                        hostId: sess.hostId,
                        deepLink: sessionDeepLink(sessionId: sid, hostId: sess.hostId),
                        badgeCount: badgeCount
                    ))
                }
            }

            // Session error or new lastError
            let transitionedToError = prevStatus != ProtocolConstants.sessionError &&
                sess.status == ProtocolConstants.sessionError
            let newErr = currentSessionErrors[sid] ?? ""
            let oldErr = prevSessionErrorKeyById[sid] ?? ""
            let newErrorAdded = !newErr.isEmpty && newErr != oldErr
            if (transitionedToError || newErrorAdded) && !sess.muted && !sess.archived && !sess.ephemeral {
                sawAttention = true
                let errBody: String = {
                    if let rpcErr = snap.timelines[sid]?.lastError?.error {
                        return summarizeTextSnippet(SkeinErrorLocalizer.fromRpcError(rpcErr).resolve(localeTag: locale))
                    }
                    return ""
                }()
                pendingNotifications.append(PendingLocalNotification(
                    id: "error:\(sid):\(newErr.isEmpty ? String(sess.lastSeq) : newErr)",
                    kind: "ERROR",
                    title: skeinTr(locale, SkeinStr.notif_title_error, sessionLabel),
                    body: errBody.isEmpty ? skeinTr(locale, SkeinStr.notif_body_error_fallback) : errBody,
                    sessionId: sid,
                    hostId: sess.hostId,
                    deepLink: sessionDeepLink(sessionId: sid, hostId: sess.hostId),
                    badgeCount: badgeCount
                ))
            }
        }

        // 3. Host security disconnect
        for hs in snap.hosts {
            let hid = hs.host.id.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !hid.isEmpty,
                  hydratedBaselineHosts.contains(hid),
                  prevHostPhaseById[hid] == ProtocolConstants.phaseLive,
                  hs.phase == ProtocolConstants.phaseDisconnected,
                  let lastErr = hs.lastError,
                  isSecurityErrorCode(lastErr.errorCode) else {
                continue
            }
            sawAttention = true
            let hostLabel = hostNameById[hid] ?? hid
            let errBody = summarizeTextSnippet(SkeinErrorLocalizer.fromRpcError(lastErr).resolve(localeTag: locale))
            pendingNotifications.append(PendingLocalNotification(
                id: "host-err:\(hid):\(lastErr.errorCode.isEmpty ? "disconnected" : lastErr.errorCode)",
                kind: "ERROR",
                title: skeinTr(locale, SkeinStr.notif_title_host_disconnected, hostLabel),
                body: errBody.isEmpty ? skeinTr(locale, SkeinStr.notif_body_error_fallback) : errBody,
                sessionId: "",
                hostId: hid,
                deepLink: "skein://hosts",
                badgeCount: badgeCount
            ))
        }

        // 4. New peer alerts
        for (key, pair) in currentPeerAlerts {
            if prevPeerAlertIds.contains(key) { continue }
            let sid = pair.sessionId
            let pm = pair.message
            let sess = snap.sessions[sid]
            if sess?.muted == true || sess?.archived == true { continue }
            let hostId = sess?.hostId ?? ""
            guard isHostBaselined(hostId, snapshot: snap) else { continue }

            sawAttention = true
            let hostName = hostNameById[hostId] ?? ""
            let projectName = (sess?.projectId).flatMap { projectNameById[$0] } ?? ""
            let label = [sess?.title ?? "", pm.fromTitle, projectName, hostName]
                .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
                .first(where: { !$0.isEmpty }) ?? "Skein"
            let snippet = summarizeTextSnippet(pm.body)
            pendingNotifications.append(PendingLocalNotification(
                id: "peer-alert:\(key)",
                kind: "PEER_ALERT",
                title: skeinTr(locale, SkeinStr.notif_title_peer_alert, label),
                body: snippet.isEmpty ? skeinTr(locale, SkeinStr.notif_body_peer_alert_fallback) : snippet,
                sessionId: sid,
                hostId: hostId,
                deepLink: sid.isEmpty ? "skein://sessions" : sessionDeepLink(sessionId: sid, hostId: hostId),
                badgeCount: badgeCount
            ))
        }

        // Play synthesized cues (SkeinSoundPlayer enforces soundPrefs)
        if sawNeedsInput {
            soundPlayer.play(.input)
        }
        if sawDone {
            soundPlayer.play(.done)
        }
        if sawAttention {
            soundPlayer.play(.attention)
        }

        // Dispatch local system notifications
        for item in pendingNotifications {
            dispatchLocalNotification(
                id: item.id,
                kind: item.kind,
                title: item.title,
                body: item.body,
                sessionId: item.sessionId,
                hostId: item.hostId,
                deepLink: item.deepLink,
                badgeCount: item.badgeCount
            )
        }

        // Advance baseline & previous snapshot tracking
        hasBaselineSnapshot = true
        for hs in snap.hosts {
            let hid = hs.host.id.trimmingCharacters(in: .whitespacesAndNewlines)
            if !hid.isEmpty && ((hs.phase == ProtocolConstants.phaseLive && !hs.hydrating) || demoMode) {
                hydratedBaselineHosts.insert(hid)
            }
        }
        if snap.hosts.isEmpty && !snap.sessions.isEmpty {
            hydratedBaselineHosts.insert("")
        }
        prevApprovalIds = currentApprovalIds
        prevSessionStatusById = currentSessionStatuses
        prevSessionErrorKeyById = currentSessionErrors
        prevHostPhaseById = currentHostPhases
        prevPeerAlertIds = isPartial ? prevPeerAlertIds.union(currentPeerAlertIds) : currentPeerAlertIds
    }

    private func dispatchLocalNotification(
        id: String,
        kind: String,
        title: String,
        body: String,
        sessionId: String,
        hostId: String,
        deepLink: String,
        badgeCount: Int
    ) {
        guard notificationPrefs.isEnabled(forKind: kind) else { return }
        let normalizedKind = kind.trimmingCharacters(in: .whitespacesAndNewlines).uppercased()
        let viewedSessionId = activeThreadSessionId

        if normalizedKind == "DONE" &&
            isAppActive &&
            !sessionId.isEmpty &&
            viewedSessionId == sessionId &&
            preferences.doneInSightQuiet {
            return
        }
        if normalizedKind != "SECURITY_ALERT" {
            if isAppActive && notificationPrefs.onlyWhenBackground {
                return
            }
            if isAppActive && !sessionId.isEmpty && viewedSessionId == sessionId {
                return
            }
        }

        let payload: [String: Any] = [
            "id": id,
            "kind": normalizedKind,
            "title": title,
            "body": body,
            "session_id": sessionId,
            "host_id": hostId,
            "deep_link": deepLink,
            "badge_count": badgeCount,
            "vibrate": notificationPrefs.vibrate
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: payload, options: []),
              let json = String(data: data, encoding: .utf8) else {
            return
        }
        notificationDriver.postNotification(eventJson: json)
    }

    // MARK: - Live Activity, Badge & Push Registration

    public func syncLiveActivity() {
        guard liveUpdatesEnabled else {
            wasLiveActivityActive = false
            didEmitTerminalForInactive = false
            liveActivityDriver.endLiveActivity()
            return
        }
        guard let snap = liveActivitySnapshot else { return }
        let payload = LiveActivityPayload(
            snapshot: snap,
            themeId: themeId.rawValue,
            locale: effectiveLocaleTag
        )
        guard let data = try? encoder.encode(payload),
              let json = String(data: data, encoding: .utf8) else {
            return
        }
        if snap.active {
            liveActivityDriver.syncLiveActivity(payloadJson: json)
            wasLiveActivityActive = true
            didEmitTerminalForInactive = false
        } else {
            if !isAppActive && wasLiveActivityActive && !didEmitTerminalForInactive {
                liveActivityDriver.endLiveActivityWithTerminalPayload(payloadJson: json)
                didEmitTerminalForInactive = true
            } else if isAppActive || !didEmitTerminalForInactive {
                if isAppActive {
                    didEmitTerminalForInactive = false
                }
                liveActivityDriver.endLiveActivity()
            }
            wasLiveActivityActive = false
        }
    }

    private func syncNotificationBadge(count: Int) {
        guard count != lastBadgeCount else { return }
        lastBadgeCount = count
        notificationDriver.updateBadgeCount(count: Int32(max(0, count)))
    }

    private func updateApprovalPeekIfNeeded() {
        let pending = pendingApprovals
        let currentIds = Set(pending.map(\.approvalId))
        suppressedAutoPeekIds = suppressedAutoPeekIds.intersection(currentIds)
        deferredApprovalIds = deferredApprovalIds.intersection(currentIds)

        if let currentPeek = approvalPeek {
            if !currentIds.contains(currentPeek.approvalId) {
                advanceApprovalPeek(afterResolving: currentPeek.approvalId)
            }
            return
        }

        guard preferences.autoSummonPeek else { return }
        let candidate = pending.first { req in
            guard !suppressedAutoPeekIds.contains(req.approvalId),
                  !deferredApprovalIds.contains(req.approvalId) else {
                return false
            }
            let sess = snapshot.sessions[req.sessionId]
            return sess?.muted != true && sess?.archived != true
        }
        if let candidate {
            approvalPeek = candidate
        }
    }

    fileprivate func handlePushAlertTokenUpdate(tokenHex: String, environment: String, topic: String) {
        let trimmed = tokenHex.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            apnsAlertToken = nil
        } else {
            apnsAlertToken = SkeinAppLifecycleRelay.ApnsAlertTokenPayload(
                tokenHex: trimmed,
                environment: environment,
                topic: topic
            )
        }
        registerPushTokensIfPossible()
    }

    fileprivate func handleLiveActivityTokenUpdate(tokenHex: String, environment: String, topic: String) {
        let trimmed = tokenHex.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            if liveActivityPushToken != nil {
                liveActivityTokenCleared = true
            }
            liveActivityPushToken = nil
        } else {
            liveActivityTokenCleared = false
            liveActivityPushToken = SkeinAppLifecycleRelay.ApnsAlertTokenPayload(
                tokenHex: trimmed,
                environment: environment,
                topic: topic
            )
        }
        registerPushTokensIfPossible()
    }

    fileprivate func handleLiveActivityStartTokenUpdate(tokenHex: String, environment: String, topic: String) {
        let trimmed = tokenHex.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            liveActivityStartToken = nil
        } else {
            liveActivityStartToken = SkeinAppLifecycleRelay.ApnsAlertTokenPayload(
                tokenHex: trimmed,
                environment: environment,
                topic: topic
            )
        }
        registerPushTokensIfPossible()
    }

    private func registerPushTokensIfPossible() {
        guard notificationPrefs.enabled && notificationPrefs.remotePushEnabled else { return }
        let alertAuthorized = notificationsAuthorized
        let laAuthorized = liveUpdatesEnabled && liveActivityAuthorized
        guard alertAuthorized || laAuthorized else { return }

        let deviceId = preferences.getOrCreateDeviceId()
        let alertHex = alertAuthorized ? (apnsAlertToken?.tokenHex ?? "") : ""
        let rawLaHex = liveActivityPushToken?.tokenHex ?? ""
        let rawStartHex = liveActivityStartToken?.tokenHex ?? ""

        let laHex: String
        let startHex: String
        if liveUpdatesEnabled {
            if !rawLaHex.isEmpty {
                laHex = rawLaHex
            } else if liveActivityTokenCleared && (!alertHex.isEmpty || !rawStartHex.isEmpty) {
                laHex = "-"
            } else {
                laHex = ""
            }
            startHex = rawStartHex
        } else {
            laHex = "-"
            startHex = "-"
        }

        let hasUsableToken = !alertHex.isEmpty ||
            (!laHex.isEmpty && laHex != "-") ||
            (!startHex.isEmpty && startHex != "-")
        guard hasUsableToken else {
            if liveActivityTokenCleared && !lastRegisteredPushSignatureByHost.isEmpty {
                unregisterPushDevicesForKnownHosts()
            }
            return
        }

        let env = apnsAlertToken?.environment
            ?? liveActivityPushToken?.environment
            ?? liveActivityStartToken?.environment
            ?? currentApnsEnvironment()
        let topic = apnsAlertToken?.topic
            ?? liveActivityPushToken?.topic
            ?? liveActivityStartToken?.topic
            ?? currentBundleTopic()

        let params = RegisterPushDeviceParamsDto(
            deviceId: deviceId,
            platform: ProtocolConstants.pushPlatformApns,
            token: alertHex,
            liveActivityToken: laHex,
            liveActivityStartToken: startHex,
            environment: env,
            topic: topic,
            locale: effectiveLocaleTag,
            prefs: notificationPrefs.toPushPreferences(liveActivityEnabled: liveUpdatesEnabled)
        )
        guard let sigData = try? sortedEncoder.encode(params),
              let signature = String(data: sigData, encoding: .utf8),
              !signature.isEmpty else {
            return
        }

        let liveHosts = snapshot.hosts
            .filter(\.isLive)
            .map { $0.host.id.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        guard !liveHosts.isEmpty else { return }

        let clientRef = client
        for hostId in liveHosts {
            if lastRegisteredPushSignatureByHost[hostId] == signature ||
                inFlightPushSignatureByHost[hostId] == signature {
                continue
            }
            inFlightPushSignatureByHost[hostId] = signature
            Task { @MainActor [weak self] in
                do {
                    _ = try await clientRef.registerPushDevice(hostId: hostId, params: params)
                    guard let self else { return }
                    if self.inFlightPushSignatureByHost[hostId] == signature {
                        self.inFlightPushSignatureByHost.removeValue(forKey: hostId)
                        self.lastRegisteredPushSignatureByHost[hostId] = signature
                    }
                } catch {
                    guard let self else { return }
                    if self.inFlightPushSignatureByHost[hostId] == signature {
                        self.inFlightPushSignatureByHost.removeValue(forKey: hostId)
                    }
                }
            }
        }
    }

    private func unregisterPushDevicesForKnownHosts() {
        let deviceId = preferences.getOrCreateDeviceId()
        var targetHosts = Set(
            snapshot.hosts
                .filter(\.isLive)
                .map { $0.host.id.trimmingCharacters(in: .whitespacesAndNewlines) }
                .filter { !$0.isEmpty }
        )
        targetHosts.formUnion(lastRegisteredPushSignatureByHost.keys)
        targetHosts.formUnion(inFlightPushSignatureByHost.keys)
        lastRegisteredPushSignatureByHost.removeAll()
        inFlightPushSignatureByHost.removeAll()
        guard !targetHosts.isEmpty else { return }

        let hostIds = Array(targetHosts)
        let clientRef = client
        Task {
            for hostId in hostIds {
                try? await clientRef.unregisterPushDevice(hostId: hostId, deviceId: deviceId)
            }
        }
    }

    // MARK: - Throttled Keychain Seq Persistence

    private func scheduleHostSeqPersist(hostId: String, seq: Int64) {
        let trimmed = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, seq > 0 else { return }
        let knownMax = max(pendingHostSeqs[trimmed] ?? 0, lastPersistedHostSeqs[trimmed] ?? 0)
        guard seq > knownMax else { return }
        pendingHostSeqs[trimmed] = seq
        guard seqPersistTask == nil else { return }
        seqPersistTask = Task { @MainActor [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(Self.seqPersistThrottleSeconds * 1_000_000_000))
            guard !Task.isCancelled else { return }
            self?.flushPendingHostSeqs()
        }
    }

    private func flushPendingHostSeqs() {
        seqPersistTask?.cancel()
        seqPersistTask = nil
        guard !pendingHostSeqs.isEmpty else { return }
        let batch = pendingHostSeqs
        pendingHostSeqs.removeAll()
        for (hostId, seq) in batch {
            hostTokenRepository.updateHostSeq(hostId: hostId, lastSeq: seq)
            lastPersistedHostSeqs[hostId] = max(lastPersistedHostSeqs[hostId] ?? 0, seq)
        }
    }

    // MARK: - Common Bridge Actions (Thin Async Wrappers)

    public func respondApproval(approval: ApprovalRequest, decision: String, note: String = "") {
        guard let hostId = snapshot.sessions[approval.sessionId]?.hostId, !hostId.isEmpty else { return }
        guard !inFlightApprovalIds.contains(approval.approvalId) else { return }
        inFlightApprovalIds.insert(approval.approvalId)
        Task {
            defer { inFlightApprovalIds.remove(approval.approvalId) }
            do {
                try await client.respondApproval(
                    hostId: hostId,
                    sessionId: approval.sessionId,
                    approvalId: approval.approvalId,
                    decision: decision,
                    note: note
                )
                advanceApprovalPeek(afterResolving: approval.approvalId)
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    public func sendPrompt(sessionId: String, text: String) {
        guard let hostId = snapshot.sessions[sessionId]?.hostId, !hostId.isEmpty else { return }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        Task {
            do {
                _ = try await client.startTurn(hostId: hostId, sessionId: sessionId, prompt: trimmed)
                saveComposerDraft(sessionId: sessionId, text: "")
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    public func cancelActiveTurn(sessionId: String, turnId: String) {
        guard let hostId = snapshot.sessions[sessionId]?.hostId, !hostId.isEmpty else { return }
        Task {
            do {
                try await client.cancelTurn(hostId: hostId, sessionId: sessionId, turnId: turnId)
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    public func pairWithBundleJSON(_ bundleJson: String) async throws -> HostInfo {
        let host = try await client.registerPairing(bundleJson: bundleJson)
        try await client.connectHost(hostId: host.id)
        let resolvedHost = snapshot.hosts.first(where: { $0.host.id == host.id })?.host ?? host
        hostTokenRepository.saveHost(resolvedHost)
        let displayName = resolvedHost.name.trimmingCharacters(in: .whitespacesAndNewlines)
        showToast(
            title: .plain(displayName.isEmpty ? resolvedHost.id : displayName),
            tone: .success,
            key: "pair_success:\(resolvedHost.id)"
        )
        return resolvedHost
    }

    public func removeHost(hostId: String) {
        Task {
            do {
                try await client.removeHost(hostId: hostId)
                hostTokenRepository.removeHost(hostId: hostId)
                pendingHostSeqs.removeValue(forKey: hostId)
                lastPersistedHostSeqs.removeValue(forKey: hostId)
                hydratedBaselineHosts.remove(hostId)
                lastRegisteredPushSignatureByHost.removeValue(forKey: hostId)
                inFlightPushSignatureByHost.removeValue(forKey: hostId)
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    public func refreshUsage(range: String = ProtocolConstants.usageRange30d, hostId: String? = nil) {
        let targetHost = hostId ?? snapshot.hosts.first(where: \.isLive)?.host.id ?? ""
        guard !targetHost.isEmpty else { return }
        Task {
            if let summary = try? await client.getUsageSummary(hostId: targetHost, range: range) {
                usageSummary = summary
            }
            if let quotas = try? await client.getUsageQuotas(hostId: targetHost) {
                usageQuotas = quotas
            }
        }
    }

    public func checkAppUpdate() {
        guard let hostId = snapshot.hosts.first(where: \.isLive)?.host.id else { return }
        Task {
            if let result = try? await client.checkAppUpdate(hostId: hostId, currentVersionName: Self.appVersion) {
                appUpdateCheck = result
            }
        }
    }

    public func requestNotificationAuthorization() {
        notificationDriver.requestAuthorization(
            callback: ClosureNotificationAuthCallback { [weak self] granted in
                guard let self else { return }
                self.notificationsAuthorized = granted
                self.refreshNotificationAuthorizationStatus()
                if granted {
                    self.registerPushTokensIfPossible()
                }
            }
        )
    }

    public func handleTrimMemory() {
        client.trimMemory()
    }
}

// MARK: - Live Activity Push Token Sink Adapter

private final class StorePushTokenSinkAdapter: NSObject, IosPushTokenSink, @unchecked Sendable {
    private weak var store: SkeinAppStore?

    init(store: SkeinAppStore) {
        self.store = store
        super.init()
    }

    func onAlertToken(tokenHex: String, environment: String, topic: String) {
        Task { @MainActor [weak self] in
            self?.store?.handlePushAlertTokenUpdate(
                tokenHex: tokenHex,
                environment: environment,
                topic: topic
            )
        }
    }

    func onLiveActivityToken(tokenHex: String, environment: String, topic: String) {
        Task { @MainActor [weak self] in
            self?.store?.handleLiveActivityTokenUpdate(
                tokenHex: tokenHex,
                environment: environment,
                topic: topic
            )
        }
    }

    func onLiveActivityStartToken(tokenHex: String, environment: String, topic: String) {
        Task { @MainActor [weak self] in
            self?.store?.handleLiveActivityStartTokenUpdate(
                tokenHex: tokenHex,
                environment: environment,
                topic: topic
            )
        }
    }
}
