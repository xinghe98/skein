import Foundation
#if canImport(ActivityKit)
import ActivityKit
#endif

/// Canonical per-session row schema matching Go's `internal/client.LiveActivityRow`.
public struct SkeinLiveActivityRowPayload: Codable, Hashable, Sendable {
    public let sessionId: String
    public let hostName: String
    public let projectName: String
    public let title: String
    public let harness: String
    public let phase: String
    public let updatedAtUnixMs: Int64

    public init(
        sessionId: String = "",
        hostName: String = "",
        projectName: String = "",
        title: String = "",
        harness: String = "",
        phase: String = "completed",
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
        case title
        case harness
        case phase
        case updatedAtUnixMs = "updated_at_unix_ms"
    }

    private enum CamelFallbackKeys: String, CodingKey {
        case sessionId
        case hostName
        case projectName
        case updatedAtUnixMs
    }

    public init(from decoder: Decoder) throws {
        let snake = try decoder.container(keyedBy: CodingKeys.self)
        let camel = try decoder.container(keyedBy: CamelFallbackKeys.self)

        self.sessionId = try snake.decodeIfPresent(String.self, forKey: .sessionId)
            ?? (try camel.decodeIfPresent(String.self, forKey: .sessionId))
            ?? ""
        self.hostName = try snake.decodeIfPresent(String.self, forKey: .hostName)
            ?? (try camel.decodeIfPresent(String.self, forKey: .hostName))
            ?? ""
        self.projectName = try snake.decodeIfPresent(String.self, forKey: .projectName)
            ?? (try camel.decodeIfPresent(String.self, forKey: .projectName))
            ?? ""
        self.title = try snake.decodeIfPresent(String.self, forKey: .title) ?? ""
        self.harness = try snake.decodeIfPresent(String.self, forKey: .harness) ?? ""
        self.phase = try snake.decodeIfPresent(String.self, forKey: .phase) ?? "completed"
        self.updatedAtUnixMs = try snake.decodeIfPresent(Int64.self, forKey: .updatedAtUnixMs)
            ?? (try camel.decodeIfPresent(Int64.self, forKey: .updatedAtUnixMs))
            ?? 0
    }

    /// Compares all rendered row fields while ignoring pure timestamp ticks.
    public func isVisuallyEquivalent(to other: SkeinLiveActivityRowPayload) -> Bool {
        sessionId == other.sessionId &&
        hostName == other.hostName &&
        projectName == other.projectName &&
        title == other.title &&
        harness == other.harness &&
        phase == other.phase
    }
}

/// Canonical JSON snapshot schema matching Go's `internal/client.LiveActivitySnapshot`.
public struct SkeinLiveActivitySnapshotPayload: Codable, Hashable, Sendable {
    public let active: Bool
    public let sessionId: String
    public let hostName: String
    public let projectName: String
    public let title: String
    public let harness: String
    public let status: String
    public let activeTool: String
    public let planDone: Int
    public let planTotal: Int
    public let planCurrentStep: String
    public let pendingApprovalCount: Int
    public let topApprovalBoundary: String
    public let topApprovalSummary: String
    public let runningSessionCount: Int
    public let updatedAtUnixMs: Int64
    public let rows: [SkeinLiveActivityRowPayload]
    public let activeCount: Int
    public let attentionCount: Int
    public let failedCount: Int
    public let backgroundCount: Int
    public let backgroundKind: String
    public let backgroundStartedAtMs: Int64
    public let primaryPhase: String

    public init(
        active: Bool = false,
        sessionId: String = "",
        hostName: String = "",
        projectName: String = "",
        title: String = "",
        harness: String = "",
        status: String = "idle",
        activeTool: String = "",
        planDone: Int = 0,
        planTotal: Int = 0,
        planCurrentStep: String = "",
        pendingApprovalCount: Int = 0,
        topApprovalBoundary: String = "",
        topApprovalSummary: String = "",
        runningSessionCount: Int = 0,
        updatedAtUnixMs: Int64 = 0,
        rows: [SkeinLiveActivityRowPayload] = [],
        activeCount: Int = 0,
        attentionCount: Int = 0,
        failedCount: Int = 0,
        backgroundCount: Int = 0,
        backgroundKind: String = "",
        backgroundStartedAtMs: Int64 = 0,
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
        self.backgroundCount = backgroundCount
        self.backgroundKind = backgroundKind
        self.backgroundStartedAtMs = backgroundStartedAtMs
        self.primaryPhase = primaryPhase
    }

    private enum CodingKeys: String, CodingKey {
        case active
        case sessionId = "session_id"
        case hostName = "host_name"
        case projectName = "project_name"
        case title
        case harness
        case status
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
        case backgroundCount = "background_count"
        case backgroundKind = "background_kind"
        case backgroundStartedAtMs = "background_started_at_ms"
        case primaryPhase = "primary_phase"
    }

    private enum CamelFallbackKeys: String, CodingKey {
        case sessionId
        case hostName
        case projectName
        case activeTool
        case planDone
        case planTotal
        case planCurrentStep
        case pendingApprovalCount
        case topApprovalBoundary
        case topApprovalSummary
        case runningSessionCount
        case updatedAtUnixMs
        case activeCount
        case attentionCount
        case failedCount
        case backgroundCount
        case backgroundKind
        case backgroundStartedAtMs
        case primaryPhase
    }

    public init(from decoder: Decoder) throws {
        let snake = try decoder.container(keyedBy: CodingKeys.self)
        let camel = try decoder.container(keyedBy: CamelFallbackKeys.self)

        self.active = try snake.decodeIfPresent(Bool.self, forKey: .active) ?? false
        self.sessionId = try snake.decodeIfPresent(String.self, forKey: .sessionId)
            ?? (try camel.decodeIfPresent(String.self, forKey: .sessionId))
            ?? ""
        self.hostName = try snake.decodeIfPresent(String.self, forKey: .hostName)
            ?? (try camel.decodeIfPresent(String.self, forKey: .hostName))
            ?? ""
        self.projectName = try snake.decodeIfPresent(String.self, forKey: .projectName)
            ?? (try camel.decodeIfPresent(String.self, forKey: .projectName))
            ?? ""
        self.title = try snake.decodeIfPresent(String.self, forKey: .title) ?? ""
        self.harness = try snake.decodeIfPresent(String.self, forKey: .harness) ?? ""
        self.status = try snake.decodeIfPresent(String.self, forKey: .status) ?? "idle"
        self.activeTool = try snake.decodeIfPresent(String.self, forKey: .activeTool)
            ?? (try camel.decodeIfPresent(String.self, forKey: .activeTool))
            ?? ""
        self.planDone = try snake.decodeIfPresent(Int.self, forKey: .planDone)
            ?? (try camel.decodeIfPresent(Int.self, forKey: .planDone))
            ?? 0
        self.planTotal = try snake.decodeIfPresent(Int.self, forKey: .planTotal)
            ?? (try camel.decodeIfPresent(Int.self, forKey: .planTotal))
            ?? 0
        self.planCurrentStep = try snake.decodeIfPresent(String.self, forKey: .planCurrentStep)
            ?? (try camel.decodeIfPresent(String.self, forKey: .planCurrentStep))
            ?? ""
        self.pendingApprovalCount = try snake.decodeIfPresent(Int.self, forKey: .pendingApprovalCount)
            ?? (try camel.decodeIfPresent(Int.self, forKey: .pendingApprovalCount))
            ?? 0
        self.topApprovalBoundary = try snake.decodeIfPresent(String.self, forKey: .topApprovalBoundary)
            ?? (try camel.decodeIfPresent(String.self, forKey: .topApprovalBoundary))
            ?? ""
        self.topApprovalSummary = try snake.decodeIfPresent(String.self, forKey: .topApprovalSummary)
            ?? (try camel.decodeIfPresent(String.self, forKey: .topApprovalSummary))
            ?? ""
        self.runningSessionCount = try snake.decodeIfPresent(Int.self, forKey: .runningSessionCount)
            ?? (try camel.decodeIfPresent(Int.self, forKey: .runningSessionCount))
            ?? 0
        self.updatedAtUnixMs = try snake.decodeIfPresent(Int64.self, forKey: .updatedAtUnixMs)
            ?? (try camel.decodeIfPresent(Int64.self, forKey: .updatedAtUnixMs))
            ?? 0
        self.rows = try snake.decodeIfPresent([SkeinLiveActivityRowPayload].self, forKey: .rows) ?? []
        self.activeCount = try snake.decodeIfPresent(Int.self, forKey: .activeCount)
            ?? (try camel.decodeIfPresent(Int.self, forKey: .activeCount))
            ?? 0
        self.attentionCount = try snake.decodeIfPresent(Int.self, forKey: .attentionCount)
            ?? (try camel.decodeIfPresent(Int.self, forKey: .attentionCount))
            ?? 0
        self.failedCount = try snake.decodeIfPresent(Int.self, forKey: .failedCount)
            ?? (try camel.decodeIfPresent(Int.self, forKey: .failedCount))
            ?? 0
        self.backgroundCount = try snake.decodeIfPresent(Int.self, forKey: .backgroundCount)
            ?? (try camel.decodeIfPresent(Int.self, forKey: .backgroundCount))
            ?? 0
        self.backgroundKind = try snake.decodeIfPresent(String.self, forKey: .backgroundKind)
            ?? (try camel.decodeIfPresent(String.self, forKey: .backgroundKind))
            ?? ""
        self.backgroundStartedAtMs = try snake.decodeIfPresent(Int64.self, forKey: .backgroundStartedAtMs)
            ?? (try camel.decodeIfPresent(Int64.self, forKey: .backgroundStartedAtMs))
            ?? 0
        self.primaryPhase = try snake.decodeIfPresent(String.self, forKey: .primaryPhase)
            ?? (try camel.decodeIfPresent(String.self, forKey: .primaryPhase))
            ?? ""
    }
}

/// Envelope dispatched from KMP `commonMain` to `SwiftLiveActivityDriver`.
public struct SkeinLiveActivityPayload: Codable, Hashable, Sendable {
    public let snapshot: SkeinLiveActivitySnapshotPayload
    public let themeId: String
    public let locale: String

    public init(
        snapshot: SkeinLiveActivitySnapshotPayload,
        themeId: String = "dusk_light",
        locale: String = "en-US"
    ) {
        self.snapshot = snapshot
        self.themeId = themeId
        self.locale = locale
    }

    private enum CodingKeys: String, CodingKey {
        case snapshot
        case themeId = "theme_id"
        case locale
    }

    private enum FallbackKeys: String, CodingKey {
        case themeId
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let fallback = try decoder.container(keyedBy: FallbackKeys.self)

        if let nested = try container.decodeIfPresent(SkeinLiveActivitySnapshotPayload.self, forKey: .snapshot) {
            self.snapshot = nested
        } else {
            self.snapshot = try SkeinLiveActivitySnapshotPayload(from: decoder)
        }
        self.themeId = try container.decodeIfPresent(String.self, forKey: .themeId)
            ?? (try fallback.decodeIfPresent(String.self, forKey: .themeId))
            ?? "dusk_light"
        self.locale = try container.decodeIfPresent(String.self, forKey: .locale) ?? "en-US"
    }
}

/// Shared deep-link builder used by both the Live Activity Widget Extension and host app.
public enum SkeinLiveActivityDeepLink: Sendable {
    public static let approvalsURL = URL(string: "skein://approvals")!
    public static let sessionsURL = URL(string: "skein://sessions")!

    public static func url(status: String, primaryPhase: String = "", sessionId: String) -> URL {
        let normalizedPhase = primaryPhase
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        let normalizedStatus = status
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        let isWaitingInput = normalizedPhase == "waiting_input"
            || normalizedPhase == "waiting_for_input"
            || normalizedPhase == "input"
            || normalizedPhase == "question"
        if !isWaitingInput && (
            normalizedStatus == "waiting_approval"
            || normalizedPhase == "waiting_approval"
            || normalizedPhase == "waiting_for_approval"
            || normalizedPhase == "approval"
        ) {
            return approvalsURL
        }
        let trimmed = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            return sessionsURL
        }
        let encoded = trimmed.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? trimmed
        return URL(string: "skein://session/\(encoded)") ?? sessionsURL
    }
}

#if canImport(ActivityKit)
@available(iOS 16.2, *)
public struct SkeinAgentActivityAttributes: ActivityAttributes, Sendable {
    public struct ContentState: Codable, Hashable, Sendable {
        public let active: Bool
        public let sessionId: String
        public let hostName: String
        public let projectName: String
        public let title: String
        public let harness: String
        public let status: String
        public let activeTool: String
        public let planDone: Int
        public let planTotal: Int
        public let planCurrentStep: String
        public let pendingApprovalCount: Int
        public let topApprovalBoundary: String
        public let topApprovalSummary: String
        public let runningSessionCount: Int
        public let updatedAtUnixMs: Int64
        public let themeId: String
        public let locale: String
        public let rows: [SkeinLiveActivityRowPayload]
        public let activeCount: Int
        public let attentionCount: Int
        public let failedCount: Int
        public let backgroundCount: Int
        public let backgroundKind: String
        public let backgroundStartedAtMs: Int64
        public let primaryPhase: String

        public init(
            active: Bool,
            sessionId: String,
            hostName: String,
            projectName: String,
            title: String,
            harness: String,
            status: String,
            activeTool: String,
            planDone: Int,
            planTotal: Int,
            planCurrentStep: String,
            pendingApprovalCount: Int,
            topApprovalBoundary: String,
            topApprovalSummary: String,
            runningSessionCount: Int,
            updatedAtUnixMs: Int64,
            themeId: String,
            locale: String,
            rows: [SkeinLiveActivityRowPayload] = [],
            activeCount: Int = 0,
            attentionCount: Int = 0,
            failedCount: Int = 0,
            backgroundCount: Int = 0,
            backgroundKind: String = "",
            backgroundStartedAtMs: Int64 = 0,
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
            self.themeId = themeId
            self.locale = locale
            self.rows = rows
            self.activeCount = activeCount
            self.attentionCount = attentionCount
            self.failedCount = failedCount
            self.backgroundCount = backgroundCount
            self.backgroundKind = backgroundKind
            self.backgroundStartedAtMs = backgroundStartedAtMs
            self.primaryPhase = primaryPhase
        }

        private enum CodingKeys: String, CodingKey {
            case active
            case sessionId
            case hostName
            case projectName
            case title
            case harness
            case status
            case activeTool
            case planDone
            case planTotal
            case planCurrentStep
            case pendingApprovalCount
            case topApprovalBoundary
            case topApprovalSummary
            case runningSessionCount
            case updatedAtUnixMs
            case themeId
            case locale
            case rows
            case activeCount
            case attentionCount
            case failedCount
            case backgroundCount
            case backgroundKind
            case backgroundStartedAtMs
            case primaryPhase
        }

        public init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            self.active = try c.decodeIfPresent(Bool.self, forKey: .active) ?? false
            self.sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
            self.hostName = try c.decodeIfPresent(String.self, forKey: .hostName) ?? ""
            self.projectName = try c.decodeIfPresent(String.self, forKey: .projectName) ?? ""
            self.title = try c.decodeIfPresent(String.self, forKey: .title) ?? ""
            self.harness = try c.decodeIfPresent(String.self, forKey: .harness) ?? ""
            self.status = try c.decodeIfPresent(String.self, forKey: .status) ?? "idle"
            self.activeTool = try c.decodeIfPresent(String.self, forKey: .activeTool) ?? ""
            self.planDone = try c.decodeIfPresent(Int.self, forKey: .planDone) ?? 0
            self.planTotal = try c.decodeIfPresent(Int.self, forKey: .planTotal) ?? 0
            self.planCurrentStep = try c.decodeIfPresent(String.self, forKey: .planCurrentStep) ?? ""
            self.pendingApprovalCount = try c.decodeIfPresent(Int.self, forKey: .pendingApprovalCount) ?? 0
            self.topApprovalBoundary = try c.decodeIfPresent(String.self, forKey: .topApprovalBoundary) ?? ""
            self.topApprovalSummary = try c.decodeIfPresent(String.self, forKey: .topApprovalSummary) ?? ""
            self.runningSessionCount = try c.decodeIfPresent(Int.self, forKey: .runningSessionCount) ?? 0
            self.updatedAtUnixMs = try c.decodeIfPresent(Int64.self, forKey: .updatedAtUnixMs) ?? 0
            self.themeId = try c.decodeIfPresent(String.self, forKey: .themeId) ?? "dusk_light"
            self.locale = try c.decodeIfPresent(String.self, forKey: .locale) ?? "en-US"
            self.rows = try c.decodeIfPresent([SkeinLiveActivityRowPayload].self, forKey: .rows) ?? []
            self.activeCount = try c.decodeIfPresent(Int.self, forKey: .activeCount) ?? 0
            self.attentionCount = try c.decodeIfPresent(Int.self, forKey: .attentionCount) ?? 0
            self.failedCount = try c.decodeIfPresent(Int.self, forKey: .failedCount) ?? 0
            self.backgroundCount = try c.decodeIfPresent(Int.self, forKey: .backgroundCount) ?? 0
            self.backgroundKind = try c.decodeIfPresent(String.self, forKey: .backgroundKind) ?? ""
            self.backgroundStartedAtMs = try c.decodeIfPresent(Int64.self, forKey: .backgroundStartedAtMs) ?? 0
            self.primaryPhase = try c.decodeIfPresent(String.self, forKey: .primaryPhase) ?? ""
        }

        public init(payload: SkeinLiveActivityPayload) {
            let s = payload.snapshot
            self.init(
                active: s.active,
                sessionId: s.sessionId,
                hostName: s.hostName,
                projectName: s.projectName,
                title: s.title,
                harness: s.harness,
                status: s.status,
                activeTool: s.activeTool,
                planDone: s.planDone,
                planTotal: s.planTotal,
                planCurrentStep: s.planCurrentStep,
                pendingApprovalCount: s.pendingApprovalCount,
                topApprovalBoundary: s.topApprovalBoundary,
                topApprovalSummary: s.topApprovalSummary,
                runningSessionCount: s.runningSessionCount,
                updatedAtUnixMs: s.updatedAtUnixMs,
                themeId: payload.themeId,
                locale: payload.locale,
                rows: s.rows,
                activeCount: s.activeCount,
                attentionCount: s.attentionCount,
                failedCount: s.failedCount,
                backgroundCount: s.backgroundCount,
                backgroundKind: s.backgroundKind,
                backgroundStartedAtMs: s.backgroundStartedAtMs,
                primaryPhase: s.primaryPhase
            )
        }

        /// Compares all rendered fields (ignoring pure timestamp ticks) to avoid
        /// wasting iOS Live Activity update budget on visually identical refreshes.
        public func isVisuallyEquivalent(to other: ContentState) -> Bool {
            active == other.active &&
            sessionId == other.sessionId &&
            hostName == other.hostName &&
            projectName == other.projectName &&
            title == other.title &&
            harness == other.harness &&
            status == other.status &&
            activeTool == other.activeTool &&
            planDone == other.planDone &&
            planTotal == other.planTotal &&
            planCurrentStep == other.planCurrentStep &&
            pendingApprovalCount == other.pendingApprovalCount &&
            topApprovalBoundary == other.topApprovalBoundary &&
            topApprovalSummary == other.topApprovalSummary &&
            runningSessionCount == other.runningSessionCount &&
            themeId == other.themeId &&
            locale == other.locale &&
            rows.count == other.rows.count &&
            zip(rows, other.rows).allSatisfy { $0.isVisuallyEquivalent(to: $1) } &&
            activeCount == other.activeCount &&
            attentionCount == other.attentionCount &&
            failedCount == other.failedCount &&
            backgroundCount == other.backgroundCount &&
            backgroundKind == other.backgroundKind &&
            backgroundStartedAtMs == other.backgroundStartedAtMs &&
            primaryPhase == other.primaryPhase
        }
    }

    public let activityGroupId: String

    public init(activityGroupId: String = "skein-live-agent") {
        self.activityGroupId = activityGroupId
    }

    public static func deepLinkURL(for state: ContentState) -> URL {
        let trimmedPhase = state.primaryPhase.trimmingCharacters(in: .whitespacesAndNewlines)
        let effectivePhase: String
        if !trimmedPhase.isEmpty {
            effectivePhase = trimmedPhase
        } else if state.topApprovalBoundary.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "question" {
            effectivePhase = "waiting_for_input"
        } else {
            effectivePhase = ""
        }
        return SkeinLiveActivityDeepLink.url(
            status: state.status,
            primaryPhase: effectivePhase,
            sessionId: state.sessionId
        )
    }
}
#endif
