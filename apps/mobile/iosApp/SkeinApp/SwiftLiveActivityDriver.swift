import Foundation
#if canImport(ActivityKit)
import ActivityKit
#endif
#if canImport(OSLog)
import OSLog
#endif

/// Sendable wrapper for forwarding `IosPushTokenSink` across Swift concurrency boundaries.
private final class UncheckedPushTokenSinkBox: @unchecked Sendable {
    let sink: IosPushTokenSink
    init(_ sink: IosPushTokenSink) {
        self.sink = sink
    }
}

/// Native iOS ActivityKit driver implementing `IosLiveActivityDriver`.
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

    nonisolated func update(_ content: ActivityContent<SkeinAgentActivityAttributes.ContentState>) async {
        await activity.update(content)
    }

    nonisolated func end(
        _ content: ActivityContent<SkeinAgentActivityAttributes.ContentState>?,
        dismissalPolicy: ActivityUIDismissalPolicy
    ) async {
        await activity.end(content, dismissalPolicy: dismissalPolicy)
    }
}

@available(iOS 16.2, *)
private actor LiveActivityCoordinator {
    private let staleIntervalSeconds: TimeInterval
    private let terminalRetentionSeconds: TimeInterval
    private let onLiveActivityToken: (@Sendable (String, String, String) -> Void)?
    private let onLiveActivityStartToken: (@Sendable (String, String, String) -> Void)?

    private var tokenSinkBox: UncheckedPushTokenSinkBox?
    private var lastSyncedState: SkeinAgentActivityAttributes.ContentState?
    private var generation: Int = 0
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
            observePushTokenUpdates(for: UncheckedActivityBox(activity: existing))
        }
    }

    func sync(payload: SkeinLiveActivityPayload) async {
        guard payload.snapshot.active else {
            await endAll()
            return
        }

        guard ActivityAuthorizationInfo().areActivitiesEnabled else {
            #if canImport(OSLog)
            logger.debug("Live Activities disabled by user or system; skipping sync")
            #endif
            return
        }

        let gen = generation
        let nextState = SkeinAgentActivityAttributes.ContentState(payload: payload)
        let activeBoxes = Activity<SkeinAgentActivityAttributes>.activities
            .filter { $0.activityState == .active || $0.activityState == .stale }
            .map { UncheckedActivityBox(activity: $0) }

        if let existingBox = activeBoxes.first {
            if activeBoxes.count > 1 {
                for extraBox in activeBoxes.dropFirst() {
                    await extraBox.end(nil, dismissalPolicy: .immediate)
                    guard generation == gen else { return }
                }
            }
            observePushTokenUpdates(for: existingBox)
            if let lastSyncedState, lastSyncedState.isVisuallyEquivalent(to: nextState) {
                return
            }
            let content = ActivityContent(
                state: nextState,
                staleDate: Date().addingTimeInterval(staleIntervalSeconds)
            )
            await existingBox.update(content)
            guard generation == gen else { return }
            lastSyncedState = nextState
            return
        }

        let attributes = SkeinAgentActivityAttributes()
        let content = ActivityContent(
            state: nextState,
            staleDate: Date().addingTimeInterval(staleIntervalSeconds)
        )
        let createdBox: UncheckedActivityBox
        do {
            let created = try Activity.request(
                attributes: attributes,
                content: content,
                pushType: .token
            )
            createdBox = UncheckedActivityBox(activity: created)
        } catch {
            #if canImport(OSLog)
            logger.debug("Activity.request(pushType: .token) unavailable (\(error.localizedDescription, privacy: .public)); falling back to local Live Activity")
            #endif
            do {
                let created = try Activity.request(
                    attributes: attributes,
                    content: content,
                    pushType: nil
                )
                createdBox = UncheckedActivityBox(activity: created)
            } catch {
                #if canImport(OSLog)
                logger.error("Activity.request failed: \(error.localizedDescription, privacy: .public)")
                #endif
                return
            }
        }
        guard generation == gen else { return }
        lastSyncedState = nextState
        observePushTokenUpdates(for: createdBox)
    }

    func endAll() async {
        generation &+= 1
        stopActivityPushTokenObserver()
        lastSyncedState = nil
        clearActivityTokenIfNeeded()
        let boxes = Activity<SkeinAgentActivityAttributes>.activities.map { UncheckedActivityBox(activity: $0) }
        for box in boxes {
            await box.end(nil, dismissalPolicy: .immediate)
        }
    }

    func endWithTerminal(payload: SkeinLiveActivityPayload) async {
        generation &+= 1
        let gen = generation
        stopActivityPushTokenObserver()
        lastSyncedState = nil
        clearActivityTokenIfNeeded()

        let boxes = Activity<SkeinAgentActivityAttributes>.activities.map { UncheckedActivityBox(activity: $0) }
        guard let primaryBox = boxes.first else {
            return
        }
        for extraBox in boxes.dropFirst() {
            await extraBox.end(nil, dismissalPolicy: .immediate)
            guard generation == gen else { return }
        }

        let terminalState = SkeinAgentActivityAttributes.ContentState(payload: payload)
        let content = ActivityContent(state: terminalState, staleDate: nil)
        let dismissalDate = Date().addingTimeInterval(terminalRetentionSeconds)
        await primaryBox.end(content, dismissalPolicy: .after(dismissalDate))
        guard generation == gen else { return }
    }

    private func observePushTokenUpdates(for box: UncheckedActivityBox) {
        let activityId = box.activity.id
        if observedActivityId == activityId,
           activityPushTokenTask != nil,
           activityStateTask != nil {
            return
        }
        stopActivityPushTokenObserver()
        observedActivityId = activityId

        if let existingToken = box.activity.pushToken {
            let hex = hexEncodeDeviceToken(existingToken)
            if !hex.isEmpty {
                emitActivityToken(hex)
            }
        }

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
        guard observedActivityId == activityId else {
            return
        }
        generation &+= 1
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
