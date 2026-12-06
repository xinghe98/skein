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

/// Native iOS ActivityKit driver implementing KMP `IosLiveActivityDriver`.
/// Synchronizes Dynamic Island and Lock Screen Live Activities from the canonical
/// `LiveActivitySnapshot` JSON emitted by Go's `ComputeLiveActivityStateJSON`.
public final class SwiftLiveActivityDriver: NSObject, IosLiveActivityDriver, @unchecked Sendable {
    private static let staleIntervalSeconds: TimeInterval = 600

    private let decoder = JSONDecoder()
    #if canImport(OSLog)
    private let logger = Logger(subsystem: "io.github.xinghe98.skein", category: "LiveActivity")
    #endif

    #if canImport(ActivityKit)
    private let coordinatorBox: Any?
    #endif

    public override init() {
        #if canImport(ActivityKit)
        if #available(iOS 16.2, *) {
            self.coordinatorBox = LiveActivityCoordinator(staleIntervalSeconds: Self.staleIntervalSeconds)
        } else {
            self.coordinatorBox = nil
        }
        #endif
        super.init()
    }

    public func syncLiveActivity(payloadJson: String) {
        guard let data = payloadJson.data(using: .utf8) else {
            logWarning("Ignored Live Activity sync: payload is not valid UTF-8")
            return
        }
        let payload: SkeinLiveActivityPayload
        do {
            payload = try decoder.decode(SkeinLiveActivityPayload.self, from: data)
        } catch {
            logWarning("Failed to decode LiveActivityPayload: \(error.localizedDescription)")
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

    private func logWarning(_ message: String) {
        #if canImport(OSLog)
        logger.warning("\(message, privacy: .public)")
        #endif
    }
}

#if canImport(ActivityKit)
@available(iOS 16.2, *)
private actor LiveActivityCoordinator {
    private let staleIntervalSeconds: TimeInterval
    private var lastSyncedState: SkeinAgentActivityAttributes.ContentState?
    #if canImport(OSLog)
    private let logger = Logger(subsystem: "io.github.xinghe98.skein", category: "LiveActivity")
    #endif

    init(staleIntervalSeconds: TimeInterval) {
        self.staleIntervalSeconds = staleIntervalSeconds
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

        let nextState = SkeinAgentActivityAttributes.ContentState(payload: payload)
        let activeList = Activity<SkeinAgentActivityAttributes>.activities.filter {
            $0.activityState == .active || $0.activityState == .stale
        }

        if let existing = activeList.first {
            if activeList.count > 1 {
                for extra in activeList.dropFirst() {
                    await extra.end(nil, dismissalPolicy: .immediate)
                }
            }
            if let lastSyncedState, lastSyncedState.isVisuallyEquivalent(to: nextState) {
                return
            }
            let content = ActivityContent(
                state: nextState,
                staleDate: Date().addingTimeInterval(staleIntervalSeconds)
            )
            await existing.update(content)
            lastSyncedState = nextState
            return
        }

        let attributes = SkeinAgentActivityAttributes()
        let content = ActivityContent(
            state: nextState,
            staleDate: Date().addingTimeInterval(staleIntervalSeconds)
        )
        do {
            _ = try Activity.request(
                attributes: attributes,
                content: content,
                pushType: nil
            )
            lastSyncedState = nextState
        } catch {
            #if canImport(OSLog)
            logger.error("Activity.request failed: \(error.localizedDescription, privacy: .public)")
            #endif
        }
    }

    func endAll() async {
        lastSyncedState = nil
        let activities = Activity<SkeinAgentActivityAttributes>.activities
        for activity in activities {
            await activity.end(nil, dismissalPolicy: .immediate)
        }
    }
}
#endif
