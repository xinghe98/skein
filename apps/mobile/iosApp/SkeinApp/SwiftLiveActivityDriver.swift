import Foundation
#if canImport(ActivityKit)
import ActivityKit
#endif
#if canImport(OSLog)
import OSLog
#endif
#if canImport(SkeinShared)
import SkeinShared
#endif

/// Sendable wrapper for forwarding KMP `IosPushTokenSink` across Swift concurrency boundaries.
private final class UncheckedPushTokenSinkBox: @unchecked Sendable {
    let sink: IosPushTokenSink
    init(_ sink: IosPushTokenSink) {
        self.sink = sink
    }
}

/// Native iOS ActivityKit driver implementing KMP `IosLiveActivityDriver`.
/// Synchronizes Dynamic Island and Lock Screen Live Activities from the canonical
/// `LiveActivitySnapshot` JSON emitted by Go's `ComputeLiveActivityStateJSON`,
/// observes APNs Live Activity push / push-to-start tokens, and retains terminal
/// completed/failed summaries for 15 minutes when backgrounded.
public final class SwiftLiveActivityDriver: NSObject, IosLiveActivityDriver, @unchecked Sendable {
    private static let staleIntervalSeconds: TimeInterval = 600
    private static let terminalRetentionSeconds: TimeInterval = 900

    #if canImport(OSLog)
    private let logger = Logger(subsystem: "io.github.xinghe98.skein", category: "LiveActivity")
    #endif

    #if canImport(ActivityKit)
    private let coordinatorBox: Any?
    #endif

    public convenience override init() {
        self.init(onLiveActivityToken: nil, onLiveActivityStartToken: nil)
    }

    public init(
        onLiveActivityToken: (@Sendable (String, String, String) -> Void)?,
        onLiveActivityStartToken: (@Sendable (String, String, String) -> Void)?
    ) {
        #if canImport(ActivityKit)
        if #available(iOS 16.2, *) {
            let coordinator = LiveActivityCoordinator(
                staleIntervalSeconds: Self.staleIntervalSeconds,
                terminalRetentionSeconds: Self.terminalRetentionSeconds,
                onLiveActivityToken: onLiveActivityToken,
                onLiveActivityStartToken: onLiveActivityStartToken
            )
            self.coordinatorBox = coordinator
            super.init()
            Task {
                await coordinator.startObservingPushTokens()
            }
            return
        } else {
            self.coordinatorBox = nil
        }
        #endif
        super.init()
    }

    public func syncLiveActivity(payloadJson: String) {
        guard let payload = decodePayload(payloadJson) else {
            return
        }

        #if canImport(ActivityKit)
        guard #available(iOS 16.2, *),
              let coordinator = coordinatorBox as? LiveActivityCoordinator else {
            return
        }
        Task {
            await coordinator.sync(payload: payload)
        }
        #endif
    }

    public func endLiveActivity() {
        #if canImport(ActivityKit)
        guard #available(iOS 16.2, *),
              let coordinator = coordinatorBox as? LiveActivityCoordinator else {
            return
        }
        Task {
            await coordinator.endAll()
        }
        #endif
    }

    public func endLiveActivityWithTerminalPayload(payloadJson: String) {
        guard let payload = decodePayload(payloadJson) else {
            endLiveActivity()
            return
        }

        #if canImport(ActivityKit)
        guard #available(iOS 16.2, *),
              let coordinator = coordinatorBox as? LiveActivityCoordinator else {
            return
        }
        Task {
            await coordinator.endWithTerminal(payload: payload)
        }
        #endif
    }

    public func setPushTokenSink(sink: IosPushTokenSink?) {
        #if canImport(ActivityKit)
        guard #available(iOS 16.2, *),
              let coordinator = coordinatorBox as? LiveActivityCoordinator else {
            return
        }
        let sinkBox = sink.map(UncheckedPushTokenSinkBox.init)
        Task {
            await coordinator.setPushTokenSink(sinkBox)
        }
        #endif
    }

    private func decodePayload(_ payloadJson: String) -> SkeinLiveActivityPayload? {
        guard let data = payloadJson.data(using: .utf8) else {
            logWarning("Ignored Live Activity payload: not valid UTF-8")
            return nil
        }
        do {
            return try JSONDecoder().decode(SkeinLiveActivityPayload.self, from: data)
        } catch {
            logWarning("Failed to decode LiveActivityPayload: \(error.localizedDescription)")
            return nil
        }
    }

    private func logWarning(_ message: String) {
        #if canImport(OSLog)
        logger.warning("\(message, privacy: .public)")
        #endif
    }
}

#if canImport(ActivityKit)
@available(iOS 16.2, *)
private struct UncheckedActivityBox: @unchecked Sendable {
    let activity: Activity<SkeinAgentActivityAttributes>
}

@available(iOS 16.2, *)
private actor LiveActivityCoordinator {
    private let staleIntervalSeconds: TimeInterval
    private let terminalRetentionSeconds: TimeInterval
    private let onLiveActivityToken: (@Sendable (String, String, String) -> Void)?
    private let onLiveActivityStartToken: (@Sendable (String, String, String) -> Void)?

    private var tokenSinkBox: UncheckedPushTokenSinkBox?
    private var lastSyncedState: SkeinAgentActivityAttributes.ContentState?
    private var pendingPayload: SkeinLiveActivityPayload?
    private var isDrainingSync = false
    private var cachedActivity: Activity<SkeinAgentActivityAttributes>?
    private var lastUpdateWallTime: Date = .distantPast
    private let minNonCriticalUpdateInterval: TimeInterval = 0.5
    private var syncEpoch: UInt64 = 0
    private var lastFailedState: SkeinAgentActivityAttributes.ContentState?
    private var lastFailureDate: Date = .distantPast
    private let liveActivityByteBudget = 3500
    private var pushToStartTask: Task<Void, Never>?
    private var activityPushTokenTask: Task<Void, Never>?
    private var activityStateTask: Task<Void, Never>?
    private var observedActivityId: String?
    private var latestActivityTokenHex: String?
    private var latestStartTokenHex: String?

    #if canImport(OSLog)
    private let logger = Logger(subsystem: "io.github.xinghe98.skein", category: "LiveActivity")
    #endif

    init(
        staleIntervalSeconds: TimeInterval,
        terminalRetentionSeconds: TimeInterval,
        onLiveActivityToken: (@Sendable (String, String, String) -> Void)?,
        onLiveActivityStartToken: (@Sendable (String, String, String) -> Void)?
    ) {
        self.staleIntervalSeconds = staleIntervalSeconds
        self.terminalRetentionSeconds = terminalRetentionSeconds
        self.onLiveActivityToken = onLiveActivityToken
        self.onLiveActivityStartToken = onLiveActivityStartToken
    }

    deinit {
        pushToStartTask?.cancel()
        activityPushTokenTask?.cancel()
        activityStateTask?.cancel()
    }

    func setPushTokenSink(_ sinkBox: UncheckedPushTokenSinkBox?) {
        self.tokenSinkBox = sinkBox
        guard let sink = sinkBox?.sink else { return }
        let env = currentApnsEnvironment()
        let topic = currentBundleTopic()
        if let tokenHex = latestStartTokenHex, !tokenHex.isEmpty {
            sink.onLiveActivityStartToken(tokenHex: tokenHex, environment: env, topic: topic)
        }
        if let tokenHex = latestActivityTokenHex, !tokenHex.isEmpty {
            sink.onLiveActivityToken(tokenHex: tokenHex, environment: env, topic: topic)
        }
    }

    func startObservingPushTokens() {
        if #available(iOS 17.2, *), pushToStartTask == nil {
            pushToStartTask = Task { [weak self] in
                for await tokenData in Activity<SkeinAgentActivityAttributes>.pushToStartTokenUpdates {
                    if Task.isCancelled { return }
                    guard let self else { return }
                    let hex = hexEncodeDeviceToken(tokenData)
                    if !hex.isEmpty {
                        await self.emitStartToken(hex)
                    }
                }
            }
        }

        if let existing = Activity<SkeinAgentActivityAttributes>.activities.first(where: {
            $0.activityState == .active || $0.activityState == .stale
        }) {
            cachedActivity = existing
            observePushTokenUpdates(for: existing)
        }
    }

    func sync(payload: SkeinLiveActivityPayload) {
        pendingPayload = payload
        guard !isDrainingSync else { return }
        isDrainingSync = true
        Task { [weak self] in
            await self?.drainSyncLoop()
        }
    }

    private func drainSyncLoop() async {
        while true {
            guard let next = pendingPayload else {
                isDrainingSync = false
                if pendingPayload == nil {
                    return
                }
                isDrainingSync = true
                continue
            }
            pendingPayload = nil
            await applySyncPayload(next)
        }
    }

    private func applySyncPayload(_ payload: SkeinLiveActivityPayload) async {
        guard payload.snapshot.active else {
            await endAll()
            return
        }

        let epoch = syncEpoch
        let nextState = fitToByteBudget(SkeinAgentActivityAttributes.ContentState(payload: payload))
        if let lastSyncedState, lastSyncedState.isVisuallyEquivalent(to: nextState) {
            return
        }
        if lastSyncedState == nil,
           let lastFailedState,
           lastFailedState.isVisuallyEquivalent(to: nextState),
           Date().timeIntervalSince(lastFailureDate) < 10 {
            return
        }

        guard ActivityAuthorizationInfo().areActivitiesEnabled else {
            #if canImport(OSLog)
            logger.debug("Live Activities disabled by user or system; skipping sync")
            #endif
            return
        }
        guard epoch == syncEpoch else { return }

        if let existing = await resolveActiveActivity() {
            guard epoch == syncEpoch else { return }
            observePushTokenUpdates(for: existing)
            if !requiresImmediateUpdate(from: lastSyncedState, to: nextState),
               Date().timeIntervalSince(lastUpdateWallTime) < minNonCriticalUpdateInterval {
                return
            }
            let content = ActivityContent(
                state: nextState,
                staleDate: Date().addingTimeInterval(staleIntervalSeconds)
            )
            await existing.update(content)
            guard epoch == syncEpoch else { return }
            lastUpdateWallTime = Date()
            lastSyncedState = nextState
            lastFailedState = nil
            cachedActivity = existing
            return
        }

        guard epoch == syncEpoch else { return }
        let attributes = SkeinAgentActivityAttributes()
        let content = ActivityContent(
            state: nextState,
            staleDate: Date().addingTimeInterval(staleIntervalSeconds)
        )
        let created: Activity<SkeinAgentActivityAttributes>
        do {
            created = try Activity.request(
                attributes: attributes,
                content: content,
                pushType: .token
            )
        } catch {
            #if canImport(OSLog)
            logger.debug("Activity.request(pushType: .token) unavailable (\(error.localizedDescription, privacy: .public)); falling back to local Live Activity")
            #endif
            do {
                created = try Activity.request(
                    attributes: attributes,
                    content: content,
                    pushType: nil
                )
            } catch {
                #if canImport(OSLog)
                logger.error("Activity.request failed: \(error.localizedDescription, privacy: .public)")
                #endif
                guard epoch == syncEpoch else { return }
                lastFailedState = nextState
                lastFailureDate = Date()
                return
            }
        }
        guard epoch == syncEpoch else {
            await created.end(nil, dismissalPolicy: .immediate)
            return
        }
        lastUpdateWallTime = Date()
        lastSyncedState = nextState
        lastFailedState = nil
        cachedActivity = created
        observePushTokenUpdates(for: created)
    }

    /// Uses the cached Activity when it is still active/stale. `Activity.activities` (XPC)
    /// runs only after the cache is empty or the cached activity has ended.
    private func resolveActiveActivity() async -> Activity<SkeinAgentActivityAttributes>? {
        if let cachedActivity {
            let state = cachedActivity.activityState
            if state == .active || state == .stale {
                return cachedActivity
            }
            self.cachedActivity = nil
        }
        let activeList = Activity<SkeinAgentActivityAttributes>.activities.filter {
            $0.activityState == .active || $0.activityState == .stale
        }
        guard let existing = activeList.first else {
            return nil
        }
        if activeList.count > 1 {
            for extra in activeList.dropFirst() {
                await extra.end(nil, dismissalPolicy: .immediate)
            }
        }
        cachedActivity = existing
        return existing
    }

    private func requiresImmediateUpdate(
        from previous: SkeinAgentActivityAttributes.ContentState?,
        to next: SkeinAgentActivityAttributes.ContentState
    ) -> Bool {
        guard let previous else { return true }
        return previous.pendingApprovalCount != next.pendingApprovalCount
            || previous.status != next.status
            || previous.primaryPhase != next.primaryPhase
    }

    private func fitToByteBudget(
        _ state: SkeinAgentActivityAttributes.ContentState
    ) -> SkeinAgentActivityAttributes.ContentState {
        if encodedByteCount(state) <= liveActivityByteBudget {
            return state
        }
        let trimmed = copyState(
            state,
            rows: Array(state.rows.prefix(2)),
            title: clip(state.title, 80),
            activeTool: clip(state.activeTool, 80),
            planCurrentStep: clip(state.planCurrentStep, 80),
            topApprovalSummary: clip(state.topApprovalSummary, 80)
        )
        if encodedByteCount(trimmed) <= liveActivityByteBudget {
            return trimmed
        }
        let noRows = copyState(
            state,
            rows: [],
            title: clip(state.title, 80),
            activeTool: clip(state.activeTool, 80),
            planCurrentStep: clip(state.planCurrentStep, 80),
            topApprovalSummary: clip(state.topApprovalSummary, 80)
        )
        if encodedByteCount(noRows) <= liveActivityByteBudget {
            return noRows
        }
        return copyState(
            state,
            rows: [],
            title: clip(state.title, 40),
            activeTool: clip(state.activeTool, 40),
            planCurrentStep: clip(state.planCurrentStep, 40),
            topApprovalSummary: clip(state.topApprovalSummary, 40)
        )
    }

    private func copyState(
        _ state: SkeinAgentActivityAttributes.ContentState,
        rows: [SkeinLiveActivityRowPayload],
        title: String,
        activeTool: String,
        planCurrentStep: String,
        topApprovalSummary: String
    ) -> SkeinAgentActivityAttributes.ContentState {
        SkeinAgentActivityAttributes.ContentState(
            active: state.active,
            sessionId: state.sessionId,
            hostName: state.hostName,
            projectName: state.projectName,
            title: title,
            harness: state.harness,
            status: state.status,
            activeTool: activeTool,
            planDone: state.planDone,
            planTotal: state.planTotal,
            planCurrentStep: planCurrentStep,
            pendingApprovalCount: state.pendingApprovalCount,
            topApprovalBoundary: state.topApprovalBoundary,
            topApprovalSummary: topApprovalSummary,
            runningSessionCount: state.runningSessionCount,
            updatedAtUnixMs: state.updatedAtUnixMs,
            themeId: state.themeId,
            locale: state.locale,
            rows: rows,
            activeCount: state.activeCount,
            attentionCount: state.attentionCount,
            failedCount: state.failedCount,
            backgroundCount: state.backgroundCount,
            backgroundKind: state.backgroundKind,
            backgroundStartedAtMs: state.backgroundStartedAtMs,
            primaryPhase: state.primaryPhase
        )
    }

    private func clip(_ value: String, _ maxChars: Int) -> String {
        if value.count <= maxChars { return value }
        return String(value.prefix(maxChars))
    }

    private func encodedByteCount(_ state: SkeinAgentActivityAttributes.ContentState) -> Int {
        (try? JSONEncoder().encode(state).count) ?? Int.max
    }

    func endAll() async {
        syncEpoch &+= 1
        pendingPayload = nil
        cachedActivity = nil
        lastFailedState = nil
        lastFailureDate = .distantPast
        stopActivityPushTokenObserver()
        lastSyncedState = nil
        clearActivityTokenIfNeeded()
        let activities = Activity<SkeinAgentActivityAttributes>.activities
        for activity in activities {
            await activity.end(nil, dismissalPolicy: .immediate)
        }
    }

    func endWithTerminal(payload: SkeinLiveActivityPayload) async {
        syncEpoch &+= 1
        pendingPayload = nil
        cachedActivity = nil
        lastFailedState = nil
        lastFailureDate = .distantPast
        stopActivityPushTokenObserver()
        lastSyncedState = nil
        clearActivityTokenIfNeeded()

        let activities = Activity<SkeinAgentActivityAttributes>.activities
        guard let primary = activities.first else {
            return
        }
        for extra in activities.dropFirst() {
            await extra.end(nil, dismissalPolicy: .immediate)
        }

        let terminalState = fitToByteBudget(SkeinAgentActivityAttributes.ContentState(payload: payload))
        let content = ActivityContent(state: terminalState, staleDate: nil)
        let dismissalDate = Date().addingTimeInterval(terminalRetentionSeconds)
        await primary.end(content, dismissalPolicy: .after(dismissalDate))
    }

    private func observePushTokenUpdates(for activity: Activity<SkeinAgentActivityAttributes>) {
        if observedActivityId == activity.id,
           activityPushTokenTask != nil,
           activityStateTask != nil {
            return
        }
        stopActivityPushTokenObserver()
        let activityId = activity.id
        observedActivityId = activityId

        if let existingToken = activity.pushToken {
            let hex = hexEncodeDeviceToken(existingToken)
            if !hex.isEmpty {
                emitActivityToken(hex)
            }
        }

        let box = UncheckedActivityBox(activity: activity)
        activityPushTokenTask = Task { [weak self] in
            for await tokenData in box.activity.pushTokenUpdates {
                if Task.isCancelled { return }
                guard let self else { return }
                let hex = hexEncodeDeviceToken(tokenData)
                if !hex.isEmpty {
                    await self.emitActivityToken(hex)
                }
            }
        }
        activityStateTask = Task { [weak self] in
            for await state in box.activity.activityStateUpdates {
                if Task.isCancelled { return }
                guard let self else { return }
                if state == .ended || state == .dismissed {
                    await self.handleActivityTerminated(activityId: activityId)
                    return
                }
            }
        }
    }

    private func handleActivityTerminated(activityId: String) {
        guard observedActivityId == activityId || cachedActivity?.id == activityId else {
            return
        }
        syncEpoch &+= 1
        if cachedActivity?.id == activityId {
            cachedActivity = nil
        }
        guard observedActivityId == activityId else {
            return
        }
        stopActivityPushTokenObserver()
        lastSyncedState = nil
        clearActivityTokenIfNeeded()
    }

    private func stopActivityPushTokenObserver() {
        activityPushTokenTask?.cancel()
        activityPushTokenTask = nil
        activityStateTask?.cancel()
        activityStateTask = nil
        observedActivityId = nil
    }

    private func clearActivityTokenIfNeeded() {
        guard let previous = latestActivityTokenHex, !previous.isEmpty else {
            latestActivityTokenHex = nil
            return
        }
        emitActivityToken("")
    }

    private func emitActivityToken(_ tokenHex: String) {
        latestActivityTokenHex = tokenHex.isEmpty ? nil : tokenHex
        let env = currentApnsEnvironment()
        let topic = currentBundleTopic()
        if let sink = tokenSinkBox?.sink {
            sink.onLiveActivityToken(tokenHex: tokenHex, environment: env, topic: topic)
        } else {
            onLiveActivityToken?(tokenHex, env, topic)
        }
    }

    private func emitStartToken(_ tokenHex: String) {
        latestStartTokenHex = tokenHex
        let env = currentApnsEnvironment()
        let topic = currentBundleTopic()
        if let sink = tokenSinkBox?.sink {
            sink.onLiveActivityStartToken(tokenHex: tokenHex, environment: env, topic: topic)
        } else {
            onLiveActivityStartToken?(tokenHex, env, topic)
        }
    }
}
#endif
