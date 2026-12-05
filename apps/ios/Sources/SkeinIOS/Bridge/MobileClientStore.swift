import Foundation
import Observation

public struct SecurityAlertState: Identifiable, Equatable, Sendable {
    public let id: String
    public let hostID: String
    public let hostName: String
    public let errorCode: SkeinErrorCode
    public let expectedFingerprint: String
    public let actualFingerprint: String

    public init(
        hostID: String,
        hostName: String,
        errorCode: SkeinErrorCode,
        expectedFingerprint: String,
        actualFingerprint: String
    ) {
        self.id = "\(hostID)-\(errorCode.rawValue)"
        self.hostID = hostID
        self.hostName = hostName
        self.errorCode = errorCode
        self.expectedFingerprint = expectedFingerprint
        self.actualFingerprint = actualFingerprint
    }
}

public enum ComposerActionMode: Equatable, Sendable {
    case send
    case steerEnabled
    case steerUnsupported
}

@Observable
@MainActor
public final class MobileClientStore {
    private static let defaultsThemeKey = "skein.ios.theme"
    private static let defaultsLangKey = "skein.ios.language"
    private static let defaultsDemoKey = "skein.ios.demoMode"
    private static let defaultsSavedHostsKey = "skein.ios.savedHosts"

    public private(set) var snapshot: StateSnapshot = .empty
    public private(set) var digestsBySessionID: [String: SessionDigest] = [:]
    public var activeSecurityAlert: SecurityAlertState?
    public var bannerErrorMessage: String?
    public private(set) var isWorking: Bool = false

    public var selectedHostID: String?
    public var selectedSessionID: String?

    public var selectedTheme: SkeinThemeID {
        didSet {
            defaults.set(selectedTheme.rawValue, forKey: Self.defaultsThemeKey)
        }
    }

    public var languagePreference: SkeinLanguagePreference {
        didSet {
            defaults.set(languagePreference.rawValue, forKey: Self.defaultsLangKey)
            let tag = languagePreference.resolvedBCP47Tag
            let activeBridge = bridge
            Task {
                await activeBridge.setLocale(tag)
            }
        }
    }

    public private(set) var isDemoMode: Bool {
        didSet {
            defaults.set(isDemoMode, forKey: Self.defaultsDemoKey)
        }
    }

    private var bridge: any SkeinBridgeClient
    private let tokenStore: any TokenStoring
    private let defaults: UserDefaults
    private var eventStreamTask: Task<Void, Never>?
    private var customBridgeInjected: Bool

    public init(
        bridge: (any SkeinBridgeClient)? = nil,
        tokenStore: any TokenStoring = KeychainTokenStore(),
        defaults: UserDefaults = .standard,
        startInDemoMode: Bool? = nil
    ) {
        self.tokenStore = tokenStore
        self.defaults = defaults
        self.customBridgeInjected = (bridge != nil)

        if let rawTheme = defaults.string(forKey: Self.defaultsThemeKey),
           let parsedTheme = SkeinThemeID(rawValue: rawTheme) {
            self.selectedTheme = parsedTheme
        } else {
            self.selectedTheme = .t3Dark
        }

        if let rawLang = defaults.string(forKey: Self.defaultsLangKey),
           let parsedLang = SkeinLanguagePreference(rawValue: rawLang) {
            self.languagePreference = parsedLang
        } else {
            self.languagePreference = .auto
        }

        let resolvedDemo: Bool
        if let startInDemoMode {
            resolvedDemo = startInDemoMode
        } else if let bridge {
            resolvedDemo = bridge is DemoPreviewBridgeAdapter
        } else if ProcessInfo.processInfo.environment["XCODE_RUNNING_FOR_PREVIEWS"] == "1" {
            resolvedDemo = true
        } else if defaults.object(forKey: Self.defaultsDemoKey) != nil {
            resolvedDemo = defaults.bool(forKey: Self.defaultsDemoKey)
        } else {
            resolvedDemo = !SkeinBridgeRuntime.isXCFrameworkLinked
        }
        self.isDemoMode = resolvedDemo

        if let bridge {
            self.bridge = bridge
        } else if resolvedDemo {
            self.bridge = DemoPreviewBridgeAdapter()
        } else {
            self.bridge = GomobileBridgeAdapter()
        }

        startEventStream()

        if let demoAdapter = self.bridge as? DemoPreviewBridgeAdapter {
            // Seed snapshot synchronously-compatible on first launch or refresh immediately.
            self.snapshot = DemoPreviewBridgeAdapter.buildRichDemoSnapshot()
            self.selectedHostID = self.snapshot.hosts.first?.host.id
            self.selectedSessionID = self.snapshot.derivedDigests().first?.sessionID
            rebuildDigestsCache()
            _ = demoAdapter
        }
    }

    public static func demoPreview(
        theme: SkeinThemeID = .t3Dark,
        language: SkeinLanguagePreference = .auto
    ) -> MobileClientStore {
        let suiteName = "skein.preview.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suiteName) ?? .standard
        let store = MobileClientStore(
            bridge: DemoPreviewBridgeAdapter(),
            tokenStore: InMemoryTokenStore(),
            defaults: defaults,
            startInDemoMode: true
        )
        store.selectedTheme = theme
        store.languagePreference = language
        return store
    }

    // MARK: - Lifecycle & Mode Switching

    public func bootstrap() async {
        await bridge.setLocale(languagePreference.resolvedBCP47Tag)
        if !isDemoMode && !customBridgeInjected {
            await restorePersistedHostsToLiveBridge()
        }
        await refreshSnapshot()
    }

    public func setDemoMode(_ enabled: Bool) async {
        guard isDemoMode != enabled || customBridgeInjected else { return }
        customBridgeInjected = false
        eventStreamTask?.cancel()
        await bridge.close()

        isDemoMode = enabled
        activeSecurityAlert = nil
        bannerErrorMessage = nil

        if enabled {
            bridge = DemoPreviewBridgeAdapter()
        } else {
            bridge = GomobileBridgeAdapter()
        }
        await bridge.setLocale(languagePreference.resolvedBCP47Tag)
        startEventStream()

        if !enabled {
            await restorePersistedHostsToLiveBridge()
        }
        await refreshSnapshot()
    }

    public func refreshSnapshot() async {
        do {
            let latest = try await bridge.snapshot()
            applySnapshot(latest)
        } catch SkeinBridgeError.xcframeworkNotLinked {
            if !isDemoMode {
                applySnapshot(.empty)
                bannerErrorMessage = L10n.string(.settingsBridgePending, preference: languagePreference)
            }
        } catch {
            bannerErrorMessage = formatError(error)
        }
    }

    // MARK: - Derived Readouts

    public var sessionDigests: [SessionDigest] {
        let derived = snapshot.derivedDigests()
        return derived.map { digest in
            if let cached = digestsBySessionID[digest.sessionID],
               cached.lastSeq > digest.lastSeq {
                return cached
            }
            return digest
        }
    }

    public var allApprovals: [ApprovalRequest] {
        snapshot.allApprovals
    }

    public var pendingApprovalCount: Int {
        allApprovals.count
    }

    public func hostState(for hostID: String) -> HostState? {
        snapshot.hostState(for: hostID)
    }

    public func hostForSession(_ sessionID: String) -> HostState? {
        if let session = snapshot.sessions[sessionID] {
            return snapshot.hostState(for: session.hostID)
        }
        return nil
    }

    public func isHostSyncing(_ hostID: String) -> Bool {
        guard !hostID.isEmpty else { return false }
        return snapshot.hostState(for: hostID)?.phase == .syncingSeq
    }

    public func isSessionSyncing(_ sessionID: String) -> Bool {
        guard let hostID = snapshot.sessions[sessionID]?.hostID else { return false }
        return isHostSyncing(hostID)
    }

    public func canDecideApproval(_ approval: ApprovalRequest) -> Bool {
        !isSessionSyncing(approval.sessionID)
    }

    public func composerActionMode(for session: Session) -> ComposerActionMode {
        guard session.status == .running else {
            return .send
        }
        return session.capabilities.canSteer ? .steerEnabled : .steerUnsupported
    }

    public func canCancelTurn(for session: Session) -> Bool {
        session.status == .running && session.capabilities.supportsCancel
    }

    // MARK: - Host Pairing & Connection

    public func pairAndConnect(bundleJSON: String) async -> Bool {
        isWorking = true
        bannerErrorMessage = nil
        defer { isWorking = false }

        do {
            let host = try await bridge.registerPairingJSON(bundleJSON)
            persistSavedHost(host)
            selectedHostID = host.id
            try await bridge.connectHost(host.id)
            await refreshSnapshot()
            return true
        } catch {
            handleBridgeFailure(error, hostID: selectedHostID)
            await refreshSnapshot()
            return false
        }
    }

    public func connectHost(_ hostID: String) async {
        isWorking = true
        bannerErrorMessage = nil
        defer { isWorking = false }

        do {
            try await bridge.connectHost(hostID)
            await refreshSnapshot()
        } catch {
            handleBridgeFailure(error, hostID: hostID)
            await refreshSnapshot()
        }
    }

    public func disconnectHost(_ hostID: String) async {
        bannerErrorMessage = nil
        do {
            try await bridge.disconnectHost(hostID)
            await refreshSnapshot()
        } catch {
            bannerErrorMessage = formatError(error)
        }
    }

    public func removeHost(_ hostID: String) async {
        do {
            try await bridge.removeHost(hostID)
        } catch {
            // Proceed with local cleanup even if disconnect failed.
        }
        try? tokenStore.deleteToken(forHostID: hostID)
        removeSavedHost(hostID)
        if selectedHostID == hostID {
            selectedHostID = nil
        }
        await refreshSnapshot()
    }

    // MARK: - Security Modal Actions

    public func disconnectAndDismissSecurityAlert() async {
        guard let alert = activeSecurityAlert else { return }
        activeSecurityAlert = nil
        await disconnectHost(alert.hostID)
    }

    public func dismissSecurityAlertForRepinning() -> SecurityAlertState? {
        let alert = activeSecurityAlert
        activeSecurityAlert = nil
        return alert
    }

    // MARK: - Timeline Actions & Capability Gating

    public func sendComposerText(_ rawText: String, in sessionID: String) async {
        let text = rawText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty, let session = snapshot.sessions[sessionID] else { return }

        if session.status == .running && !session.capabilities.canSteer {
            bannerErrorMessage = L10n.string(.capUnsupportedSteer, preference: languagePreference)
            return
        }

        let clientMsgID = "cmsg-\(UUID().uuidString.lowercased())"
        let kind = (session.status == .running)
            ? OptimisticMessage.kindTurnSteer
            : OptimisticMessage.kindTurnStart

        insertOptimisticBubble(
            OptimisticMessage(
                clientMsgID: clientMsgID,
                sessionID: sessionID,
                kind: kind,
                text: text,
                createdAt: Date(),
                deliveryFailed: false
            )
        )

        do {
            if session.status == .running {
                let activeTurnID = snapshot.timelines[sessionID]?.messages.last(where: { $0.turnID != nil })?.turnID ?? ""
                _ = try await bridge.steerTurn(
                    hostID: session.hostID,
                    sessionID: sessionID,
                    turnID: activeTurnID,
                    instruction: text,
                    clientMsgID: clientMsgID
                )
            } else {
                _ = try await bridge.startTurn(
                    hostID: session.hostID,
                    sessionID: sessionID,
                    prompt: text,
                    clientMsgID: clientMsgID
                )
            }
            await refreshSnapshot()
        } catch {
            markOptimisticFailed(clientMsgID: clientMsgID, sessionID: sessionID)
            bannerErrorMessage = formatError(error)
        }
    }

    public func retryOptimistic(clientMsgID: String, in sessionID: String) async {
        setOptimisticFailureFlag(clientMsgID: clientMsgID, sessionID: sessionID, failed: false)
        bannerErrorMessage = nil

        do {
            try await bridge.retryOptimistic(clientMsgID: clientMsgID)
            await refreshSnapshot()
        } catch {
            markOptimisticFailed(clientMsgID: clientMsgID, sessionID: sessionID)
            bannerErrorMessage = formatError(error)
        }
    }

    public func dismissOptimistic(clientMsgID: String, in sessionID: String) async {
        _ = await bridge.dismissOptimistic(clientMsgID: clientMsgID)
        var tl = snapshot.timelines[sessionID] ?? SessionTimeline(sessionID: sessionID)
        tl.optimistic.removeAll { $0.clientMsgID == clientMsgID }
        snapshot.timelines[sessionID] = tl
    }

    public func cancelActiveTurn(in sessionID: String) async {
        guard let session = snapshot.sessions[sessionID] else { return }
        guard canCancelTurn(for: session) else {
            bannerErrorMessage = L10n.string(.capUnsupportedCancel, preference: languagePreference)
            return
        }

        let activeTurnID = snapshot.timelines[sessionID]?.messages.last(where: { $0.turnID != nil })?.turnID ?? ""
        do {
            try await bridge.cancelTurn(hostID: session.hostID, sessionID: sessionID, turnID: activeTurnID)
            await refreshSnapshot()
        } catch {
            bannerErrorMessage = formatError(error)
        }
    }

    // MARK: - Approvals with syncing_seq Lockout Gate

    public func respondApproval(
        _ approval: ApprovalRequest,
        decision: ApprovalDecision,
        note: String = ""
    ) async {
        guard canDecideApproval(approval) else {
            bannerErrorMessage = L10n.string(.approvalSyncingLocked, preference: languagePreference)
            return
        }

        let hostID = snapshot.sessions[approval.sessionID]?.hostID ?? ""
        do {
            try await bridge.respondApproval(
                hostID: hostID,
                sessionID: approval.sessionID,
                approvalID: approval.approvalID,
                decision: decision,
                note: note
            )
            await refreshSnapshot()
        } catch {
            bannerErrorMessage = formatError(error)
        }
    }

    // MARK: - Project, Worktree, Session Lifecycle & Memory Actions

    @discardableResult
    public func openProject(hostID: String, rootPath: String) async -> Project? {
        bannerErrorMessage = nil
        do {
            let project = try await bridge.openProject(hostID: hostID, rootPath: rootPath)
            await refreshSnapshot()
            return project
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    public func listWorktrees(hostID: String, projectID: String) async -> [WorktreeInfo] {
        bannerErrorMessage = nil
        do {
            return try await bridge.listWorktrees(hostID: hostID, projectID: projectID)
        } catch {
            bannerErrorMessage = formatError(error)
            return []
        }
    }

    @discardableResult
    public func createWorktree(
        hostID: String,
        projectID: String,
        branch: String = "",
        baseBranch: String = ""
    ) async -> WorktreeInfo? {
        bannerErrorMessage = nil
        do {
            let worktree = try await bridge.createWorktree(
                hostID: hostID,
                projectID: projectID,
                branch: branch,
                baseBranch: baseBranch
            )
            await refreshSnapshot()
            return worktree
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    public func diffWorktree(hostID: String, worktreeID: String) async -> DiffUpdatedPayload? {
        bannerErrorMessage = nil
        do {
            return try await bridge.diffWorktree(hostID: hostID, worktreeID: worktreeID)
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    @discardableResult
    public func mergeWorktreeJSON(
        hostID: String,
        projectID: String,
        worktreeID: String,
        sourceBranch: String,
        targetBranch: String,
        strategy: String,
        commitMessage: String = ""
    ) async -> String? {
        bannerErrorMessage = nil
        do {
            let raw = try await bridge.mergeWorktreeJSON(
                hostID: hostID,
                projectID: projectID,
                worktreeID: worktreeID,
                sourceBranch: sourceBranch,
                targetBranch: targetBranch,
                strategy: strategy,
                commitMessage: commitMessage
            )
            await refreshSnapshot()
            return raw
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    @discardableResult
    public func removeWorktree(
        hostID: String,
        projectID: String,
        worktreeID: String,
        force: Bool = false
    ) async -> Bool {
        bannerErrorMessage = nil
        do {
            try await bridge.removeWorktree(
                hostID: hostID,
                projectID: projectID,
                worktreeID: worktreeID,
                force: force
            )
            await refreshSnapshot()
            return true
        } catch {
            bannerErrorMessage = formatError(error)
            return false
        }
    }

    @discardableResult
    public func createSession(
        hostID: String,
        projectID: String,
        worktreeID: String = "",
        title: String = "",
        harness: HarnessKind,
        model: String = "",
        accessMode: AccessMode? = nil,
        createWorktree: Bool = false
    ) async -> Session? {
        bannerErrorMessage = nil
        do {
            let session = try await bridge.createSession(
                hostID: hostID,
                projectID: projectID,
                worktreeID: worktreeID,
                title: title,
                harness: harness,
                model: model,
                accessMode: accessMode,
                createWorktree: createWorktree
            )
            await refreshSnapshot()
            return session
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    @discardableResult
    public func forkSession(
        hostID: String,
        sessionID: String,
        title: String = "",
        worktreeID: String = "",
        targetHarness: HarnessKind? = nil,
        targetModel: String = "",
        createWorktree: Bool = false
    ) async -> Session? {
        bannerErrorMessage = nil
        do {
            let child = try await bridge.forkSession(
                hostID: hostID,
                sessionID: sessionID,
                title: title,
                worktreeID: worktreeID,
                targetHarness: targetHarness,
                targetModel: targetModel,
                createWorktree: createWorktree
            )
            await refreshSnapshot()
            return child
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    @discardableResult
    public func setSessionHarness(
        hostID: String,
        sessionID: String,
        harness: HarnessKind,
        model: String = ""
    ) async -> Session? {
        bannerErrorMessage = nil
        do {
            let updated = try await bridge.setSessionHarness(
                hostID: hostID,
                sessionID: sessionID,
                harness: harness,
                model: model
            )
            await refreshSnapshot()
            return updated
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    @discardableResult
    public func moveSessionWorktree(
        hostID: String,
        sessionID: String,
        worktreeID: String = "",
        branch: String = "",
        baseBranch: String = "",
        createWorktree: Bool = false
    ) async -> Session? {
        bannerErrorMessage = nil
        do {
            let updated = try await bridge.moveSessionWorktree(
                hostID: hostID,
                sessionID: sessionID,
                worktreeID: worktreeID,
                branch: branch,
                baseBranch: baseBranch,
                createWorktree: createWorktree
            )
            await refreshSnapshot()
            return updated
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    @discardableResult
    public func mergeBackSession(
        hostID: String,
        childSessionID: String,
        note: String = "",
        startTurn: Bool = false
    ) async -> MergeBackSessionResult? {
        bannerErrorMessage = nil
        do {
            let result = try await bridge.mergeBackSession(
                hostID: hostID,
                childSessionID: childSessionID,
                note: note,
                startTurn: startTurn
            )
            await refreshSnapshot()
            return result
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    public func previewSessionHandoff(
        hostID: String,
        sessionID: String,
        targetHarness: HarnessKind? = nil
    ) async -> ContextHandoffPacket? {
        bannerErrorMessage = nil
        do {
            return try await bridge.previewSessionHandoff(
                hostID: hostID,
                sessionID: sessionID,
                targetHarness: targetHarness
            )
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    public func listChildSessions(
        hostID: String,
        parentSessionID: String,
        includeArchived: Bool = false
    ) async -> [Session] {
        bannerErrorMessage = nil
        do {
            return try await bridge.listChildSessions(
                hostID: hostID,
                parentSessionID: parentSessionID,
                includeArchived: includeArchived
            )
        } catch {
            bannerErrorMessage = formatError(error)
            return []
        }
    }

    @discardableResult
    public func renameSession(hostID: String, sessionID: String, title: String) async -> Session? {
        bannerErrorMessage = nil
        do {
            let updated = try await bridge.renameSession(hostID: hostID, sessionID: sessionID, title: title)
            await refreshSnapshot()
            return updated
        } catch {
            bannerErrorMessage = formatError(error)
            return nil
        }
    }

    @discardableResult
    public func archiveSession(hostID: String, sessionID: String, archived: Bool = true) async -> Bool {
        bannerErrorMessage = nil
        do {
            try await bridge.archiveSession(hostID: hostID, sessionID: sessionID, archived: archived)
            await refreshSnapshot()
            return true
        } catch {
            bannerErrorMessage = formatError(error)
            return false
        }
    }

    @discardableResult
    public func setSessionModel(hostID: String, sessionID: String, model: String) async -> Bool {
        bannerErrorMessage = nil
        do {
            try await bridge.setSessionModel(hostID: hostID, sessionID: sessionID, model: model)
            await refreshSnapshot()
            return true
        } catch {
            bannerErrorMessage = formatError(error)
            return false
        }
    }

    @discardableResult
    public func setSessionAccessMode(hostID: String, sessionID: String, mode: AccessMode) async -> Bool {
        bannerErrorMessage = nil
        do {
            try await bridge.setSessionAccessMode(hostID: hostID, sessionID: sessionID, mode: mode)
            await refreshSnapshot()
            return true
        } catch {
            bannerErrorMessage = formatError(error)
            return false
        }
    }

    @discardableResult
    public func submitAnnotationsJSON(hostID: String, paramsJSON: String) async -> Bool {
        bannerErrorMessage = nil
        do {
            try await bridge.submitAnnotationsJSON(hostID: hostID, paramsJSON: paramsJSON)
            await refreshSnapshot()
            return true
        } catch {
            bannerErrorMessage = formatError(error)
            return false
        }
    }

    public func listMemories(
        hostID: String,
        projectID: String,
        sessionID: String = "",
        scope: String = ""
    ) async -> [MemoryRecord] {
        bannerErrorMessage = nil
        do {
            return try await bridge.listMemories(
                hostID: hostID,
                projectID: projectID,
                sessionID: sessionID,
                scope: scope
            )
        } catch {
            bannerErrorMessage = formatError(error)
            return []
        }
    }

    @discardableResult
    public func upsertMemoryJSON(hostID: String, paramsJSON: String) async -> Bool {
        bannerErrorMessage = nil
        do {
            try await bridge.upsertMemoryJSON(hostID: hostID, paramsJSON: paramsJSON)
            return true
        } catch {
            bannerErrorMessage = formatError(error)
            return false
        }
    }

    // MARK: - Demo Simulation Helpers

    public func simulateSecurityMismatch(_ code: SkeinErrorCode) async {
        guard let sim = bridge as? any BridgeSimulationCapable else { return }
        await sim.simulateSecurityMismatch(errorCode: code)
        await refreshSnapshot()
    }

    public func simulateSyncLockout(durationSeconds: TimeInterval = 4.0) async {
        guard let sim = bridge as? any BridgeSimulationCapable else { return }
        await sim.simulateSyncLockout(durationSeconds: durationSeconds)
        await refreshSnapshot()
    }

    public func simulateOptimisticFailure() async {
        guard let sim = bridge as? any BridgeSimulationCapable else { return }
        let sid = selectedSessionID ?? snapshot.derivedDigests().first?.sessionID ?? "sess-ssh-pinning"
        await sim.simulateOptimisticFailure(
            sessionID: sid,
            text: "Retry checking pinned certificate expiry window."
        )
        await refreshSnapshot()
    }

    public func resetDemoState() async {
        guard let sim = bridge as? any BridgeSimulationCapable else { return }
        activeSecurityAlert = nil
        bannerErrorMessage = nil
        await sim.resetDemoState()
        await refreshSnapshot()
    }

    // MARK: - Event Stream & Projection

    private func startEventStream() {
        let stream = bridge.events
        eventStreamTask = Task { [weak self] in
            for await item in stream {
                guard let self, !Task.isCancelled else { break }
                await self.handleBridgeEvent(item)
            }
        }
    }

    private func handleBridgeEvent(_ item: SkeinBridgeEvent) async {
        switch item {
        case .event(let hostID, _, let envelope):
            snapshot.apply(envelope: envelope, hostID: hostID)
            rebuildDigestsCache()

        case .connectionState(let hostID, let mode, let connected, let errorCode):
            updateHostState(hostID: hostID) { hs in
                hs.activeMode = mode
                hs.host.connected = connected
                if connected {
                    hs.phase = .live
                    hs.lastError = nil
                } else if let errorCode {
                    hs.phase = .disconnected
                    hs.lastError = RPCError(code: -32000, errorCode: errorCode, message: errorCode.rawValue)
                }
            }

        case .connectionPhase(let hostID, let mode, let phase, let connected, let errorCode, let errorArgs):
            updateHostState(hostID: hostID) { hs in
                hs.activeMode = mode
                hs.phase = phase
                hs.host.connected = connected
                if let errorCode {
                    hs.lastError = RPCError(
                        code: -32003,
                        errorCode: errorCode,
                        message: errorCode.rawValue,
                        args: errorArgs.isEmpty ? nil : errorArgs
                    )
                } else if phase == .live {
                    hs.lastError = nil
                }
            }
            if let errorCode, errorCode.isSecurityVerificationFailure {
                triggerSecurityAlert(hostID: hostID, errorCode: errorCode, args: errorArgs)
            }
            if phase == .live && !isDemoMode {
                await refreshSnapshot()
            }

        case .tokenIssued(let hostID, let accessToken):
            do {
                try tokenStore.saveToken(accessToken, forHostID: hostID)
            } catch {
                bannerErrorMessage = formatError(error)
            }

        case .syncProgress(let hostID, let localSeq, let targetSeq):
            updateHostState(hostID: hostID) { hs in
                hs.syncLocalSeq = localSeq
                hs.syncTargetSeq = targetSeq
            }
        }
    }

    private func updateHostState(hostID: String, mutate: (inout HostState) -> Void) {
        if let idx = snapshot.hosts.firstIndex(where: { $0.host.id == hostID }) {
            mutate(&snapshot.hosts[idx])
        }
    }

    private func triggerSecurityAlert(hostID: String, errorCode: SkeinErrorCode, args: [String: JSONValue]) {
        let hostState = snapshot.hostState(for: hostID)
        let hostName = args["host"]?.displayString.nonEmpty
            ?? args["host_id"]?.displayString.nonEmpty
            ?? hostState?.host.name
            ?? hostID
        let expected = args["expected"]?.displayString.nonEmpty
            ?? (errorCode == .relayE2EEAuthFailed ? hostState?.host.hostPublicKeyX25519 : hostState?.host.certFingerprintSHA256)
            ?? "-"
        let actual = args["actual"]?.displayString.nonEmpty ?? "-"

        activeSecurityAlert = SecurityAlertState(
            hostID: hostID,
            hostName: hostName,
            errorCode: errorCode,
            expectedFingerprint: expected,
            actualFingerprint: actual
        )
    }

    private func handleBridgeFailure(_ error: Error, hostID: String?) {
        if case SkeinBridgeError.rpc(let rpcErr) = error {
            if rpcErr.errorCode.isSecurityVerificationFailure {
                let resolvedHostID = hostID ?? rpcErr.argString("host_id", "host") ?? "unknown"
                triggerSecurityAlert(
                    hostID: resolvedHostID,
                    errorCode: rpcErr.errorCode,
                    args: rpcErr.args ?? [:]
                )
                return
            }
            bannerErrorMessage = L10n.formatRPCError(rpcErr, preference: languagePreference)
            return
        }
        if let rpcErr = error as? RPCError {
            if rpcErr.errorCode.isSecurityVerificationFailure {
                let resolvedHostID = hostID ?? rpcErr.argString("host_id", "host") ?? "unknown"
                triggerSecurityAlert(
                    hostID: resolvedHostID,
                    errorCode: rpcErr.errorCode,
                    args: rpcErr.args ?? [:]
                )
                return
            }
            bannerErrorMessage = L10n.formatRPCError(rpcErr, preference: languagePreference)
            return
        }
        bannerErrorMessage = formatError(error)
    }

    private func formatError(_ error: Error) -> String {
        if case SkeinBridgeError.xcframeworkNotLinked = error {
            return L10n.string(.settingsBridgePending, preference: languagePreference)
        }
        if case SkeinBridgeError.rpc(let rpcErr) = error {
            return L10n.formatRPCError(rpcErr, preference: languagePreference)
        }
        if let rpcErr = error as? RPCError {
            return L10n.formatRPCError(rpcErr, preference: languagePreference)
        }
        return error.localizedDescription
    }

    private func applySnapshot(_ newSnapshot: StateSnapshot) {
        // Preserve any locally unconfirmed failed optimistic messages not yet reconciled.
        var merged = newSnapshot
        for (sid, oldTL) in snapshot.timelines {
            let localFailed = oldTL.optimistic.filter { $0.deliveryFailed }
            guard !localFailed.isEmpty else { continue }
            var nextTL = merged.timelines[sid] ?? SessionTimeline(sessionID: sid)
            for item in localFailed where !nextTL.optimistic.contains(where: { $0.clientMsgID == item.clientMsgID }) {
                let reconciled = nextTL.messages.contains(where: { $0.clientMsgID == item.clientMsgID })
                if !reconciled {
                    nextTL.optimistic.append(item)
                }
            }
            merged.timelines[sid] = nextTL
        }

        snapshot = merged
        if selectedHostID == nil {
            selectedHostID = merged.hosts.first?.host.id
        }
        if selectedSessionID == nil {
            selectedSessionID = merged.derivedDigests().first?.sessionID
        }
        rebuildDigestsCache()
    }

    private func rebuildDigestsCache() {
        var map: [String: SessionDigest] = [:]
        for digest in snapshot.derivedDigests() {
            map[digest.sessionID] = digest
        }
        digestsBySessionID = map
    }

    private func insertOptimisticBubble(_ message: OptimisticMessage) {
        var tl = snapshot.timelines[message.sessionID] ?? SessionTimeline(sessionID: message.sessionID)
        tl.optimistic.removeAll { $0.clientMsgID == message.clientMsgID }
        tl.optimistic.append(message)
        snapshot.timelines[message.sessionID] = tl
    }

    private func markOptimisticFailed(clientMsgID: String, sessionID: String) {
        setOptimisticFailureFlag(clientMsgID: clientMsgID, sessionID: sessionID, failed: true)
    }

    private func setOptimisticFailureFlag(clientMsgID: String, sessionID: String, failed: Bool) {
        var tl = snapshot.timelines[sessionID] ?? SessionTimeline(sessionID: sessionID)
        if let idx = tl.optimistic.firstIndex(where: { $0.clientMsgID == clientMsgID }) {
            tl.optimistic[idx].deliveryFailed = failed
            snapshot.timelines[sessionID] = tl
        }
    }

    // MARK: - Saved Host Persistence (Metadata in UserDefaults, Secrets in Keychain)

    private func loadSavedHosts() -> [HostInfo] {
        guard let data = defaults.data(forKey: Self.defaultsSavedHostsKey),
              let hosts = try? SkeinJSONDecoder.make().decode([HostInfo].self, from: data) else {
            return []
        }
        return hosts
    }

    private func persistSavedHost(_ host: HostInfo) {
        var hosts = loadSavedHosts()
        var sanitized = host
        sanitized.connected = false
        if let idx = hosts.firstIndex(where: { $0.id == host.id }) {
            hosts[idx] = sanitized
        } else {
            hosts.append(sanitized)
        }
        if let data = try? SkeinJSONEncoder.make().encode(hosts) {
            defaults.set(data, forKey: Self.defaultsSavedHostsKey)
        }
    }

    private func removeSavedHost(_ hostID: String) {
        var hosts = loadSavedHosts()
        hosts.removeAll { $0.id == hostID }
        if let data = try? SkeinJSONEncoder.make().encode(hosts) {
            defaults.set(data, forKey: Self.defaultsSavedHostsKey)
        }
    }

    private func restorePersistedHostsToLiveBridge() async {
        let saved = loadSavedHosts()
        for host in saved {
            let token = (try? tokenStore.loadToken(forHostID: host.id)) ?? ""
            try? await bridge.addHost(host, token: token)
        }
    }
}

private extension String {
    var nonEmpty: String? {
        let trimmed = trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }
}
