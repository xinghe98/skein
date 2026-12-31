import Foundation
import SwiftUI

// MARK: - Formatting Helpers

public func formatCompactTokens(_ count: Int64, localeTag: String) -> String {
    _ = localeTag
    guard count > 0 else { return "0" }
    if count >= 1_000_000 {
        return String(format: "%.1fM", Double(count) / 1_000_000.0)
    }
    if count >= 1_000 {
        let k = Double(count) / 1_000.0
        return k >= 100 ? String(format: "%.0fk", k) : String(format: "%.1fk", k)
    }
    return "\(count)"
}

public func formatActivityDuration(_ durationMs: Int64) -> String {
    guard durationMs > 0 else { return "" }
    if durationMs < 1_000 { return "\(durationMs)ms" }
    if durationMs < 10_000 { return String(format: "%.1fs", Double(durationMs) / 1_000.0) }
    let totalSec = Int64(floor(Double(durationMs) / 1_000.0 + 0.5))
    if totalSec < 60 { return "\(totalSec)s" }
    if totalSec < 3_600 { return "\(totalSec / 60)m \(totalSec % 60)s" }
    let hours = totalSec / 3_600
    let mins = (totalSec % 3_600) / 60
    let secs = totalSec % 60
    if secs > 0 { return "\(hours)h \(mins)m \(secs)s" }
    if mins > 0 { return "\(hours)h \(mins)m" }
    return "\(hours)h"
}

public func formatThroughputTps(_ tps: Double, isEstimated: Bool) -> String {
    guard tps > 0 else { return "" }
    let prefix = isEstimated ? "~" : ""
    if tps >= 100 {
        return String(format: "%@%.0f tok/s", prefix, tps)
    }
    return String(format: "%@%.1f tok/s", prefix, tps)
}

public func throughputBarCount(_ tps: Double, maxBars: Int = 5) -> Int {
    guard tps > 0 else { return 0 }
    if tps < 12 { return 1 }
    if tps < 28 { return 2 }
    if tps < 55 { return 3 }
    if tps < 95 { return 4 }
    return maxBars
}

public func formatCompactCostUsd(_ costUsd: Double) -> String {
    guard costUsd > 0 else { return "" }
    if costUsd < 0.01 { return String(format: "$%.4f", costUsd) }
    return String(format: "$%.2f", costUsd)
}

// MARK: - TurnMetricsBadge

@MainActor
public struct TurnMetricsBadge: View {
    public let metrics: TurnMetrics

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var expanded = false

    private static let barRatios: [CGFloat] = [0.40, 0.55, 0.70, 0.85, 1.0]

    public init(metrics: TurnMetrics) {
        self.metrics = metrics
    }

    private var litBars: Int {
        throughputBarCount(metrics.tokensPerSec)
    }

    private var tierColor: Color {
        if metrics.tokensPerSec >= 55 { return palette.badgeSuccess }
        if metrics.tokensPerSec >= 20 { return palette.statusInfo }
        return palette.textMuted
    }

    private var speedText: String {
        formatThroughputTps(metrics.tokensPerSec, isEstimated: metrics.isEstimated)
    }

    private var durationText: String {
        formatActivityDuration(metrics.durationMs)
    }

    private var detailRows: [(key: String, label: String, value: String)] {
        var rows: [(String, String, String)] = []
        if metrics.tokensPerSec > 0 && !speedText.isEmpty {
            rows.append(("speed", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_speed), speedText))
        }
        if metrics.totalTokens > 0 {
            let prefix = metrics.isEstimated ? "~" : ""
            rows.append(("total", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_total), "\(prefix)\(formatCompactTokens(metrics.totalTokens, localeTag: locale)) tok"))
        }
        if metrics.inputTokens > 0 {
            rows.append(("input", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_input), "\(formatCompactTokens(metrics.inputTokens, localeTag: locale)) tok"))
        }
        if metrics.outputTokens > 0 {
            rows.append(("output", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_output), "\(formatCompactTokens(metrics.outputTokens, localeTag: locale)) tok"))
        }
        if metrics.reasoningTokens > 0 {
            rows.append(("reasoning", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_reasoning), "\(formatCompactTokens(metrics.reasoningTokens, localeTag: locale)) tok"))
        }
        if metrics.cachedTokens > 0 {
            rows.append(("cached", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_cached), "\(formatCompactTokens(metrics.cachedTokens, localeTag: locale)) tok"))
        }
        if metrics.cacheWriteTokens > 0 {
            rows.append(("cache_write", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_cache_write), "\(formatCompactTokens(metrics.cacheWriteTokens, localeTag: locale)) tok"))
        }
        if metrics.durationMs > 0 && !durationText.isEmpty {
            rows.append(("duration", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_duration), durationText))
        }
        if metrics.ttftMs > 0 {
            let ttft = formatActivityDuration(metrics.ttftMs)
            if !ttft.isEmpty {
                rows.append(("ttft", skeinTr(locale, SkeinStr.timeline_turn_metrics_label_ttft), ttft))
            }
        }
        return rows
    }

    public var body: some View {
        if metrics.hasDisplayData {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                Button {
                    withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                        expanded.toggle()
                    }
                } label: {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        HStack(alignment: .bottom, spacing: 2) {
                            ForEach(0..<5, id: \.self) { idx in
                                RoundedRectangle(cornerRadius: 1)
                                    .fill(idx < litBars ? tierColor : palette.borderControl.opacity(0.35))
                                    .frame(width: 2.5, height: 10 * Self.barRatios[idx])
                            }
                        }
                        if !speedText.isEmpty {
                            Text(speedText)
                                .font(.skeinMono(size: 11, weight: .medium))
                                .monospacedDigit()
                                .foregroundStyle(palette.textMuted)
                        }
                        if !durationText.isEmpty {
                            Text("· \(durationText)")
                                .font(.skeinMono(size: 11))
                                .monospacedDigit()
                                .foregroundStyle(palette.textMuted)
                        } else if metrics.totalTokens > 0 && speedText.isEmpty {
                            Text("\(formatCompactTokens(metrics.totalTokens, localeTag: locale)) tok")
                                .font(.skeinMono(size: 11))
                                .monospacedDigit()
                                .foregroundStyle(palette.textMuted)
                        }
                        if metrics.isLive {
                            Text(skeinTr(locale, SkeinStr.timeline_turn_metrics_live))
                                .font(.skein(size: 10, weight: .semibold))
                                .foregroundStyle(tierColor)
                        }
                        Image(systemName: "chevron.down")
                            .font(.system(size: 9, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .rotationEffect(.degrees(expanded ? 180 : 0))
                    }
                    .padding(.horizontal, SkeinWidgetTokens.spaceTight)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                if expanded {
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                        ForEach(detailRows, id: \.key) { row in
                            HStack {
                                Text(row.label)
                                    .font(.skein(size: 11.5))
                                    .foregroundStyle(palette.textMuted)
                                Spacer()
                                Text(row.value)
                                    .font(.skeinMono(size: 11.5, weight: .medium))
                                    .monospacedDigit()
                                    .foregroundStyle(row.key == "speed" ? tierColor : palette.text)
                            }
                        }
                        if metrics.isEstimated {
                            Text(skeinTr(locale, SkeinStr.timeline_turn_metrics_estimated))
                                .font(.skein(size: 10.5))
                                .foregroundStyle(palette.textMuted)
                                .padding(.top, 2)
                        }
                    }
                    .padding(SkeinWidgetTokens.spaceSnug)
                    .background(palette.surfaceInset)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                            .strokeBorder(palette.borderSubtle, lineWidth: 1)
                    )
                }
            }
        }
    }
}

// MARK: - TimelineLiveStatusBar

public enum TimelineLivePhase: Sendable, Equatable {
    case none
    case waitingApproval
    case waitingQuestion
    case starting
    case runningCommand
    case editingFiles
    case searching
    case runningSubagent
    case runningTool
    case thinking
    case streaming
    case working

    public var labelKey: String {
        switch self {
        case .none: return ""
        case .waitingApproval: return SkeinStr.timeline_live_status_waiting_approval
        case .waitingQuestion: return SkeinStr.timeline_live_status_waiting_question
        case .starting: return SkeinStr.timeline_live_status_starting
        case .runningCommand: return SkeinStr.timeline_live_status_running_command
        case .editingFiles: return SkeinStr.timeline_live_status_editing_files
        case .searching: return SkeinStr.timeline_live_status_searching
        case .runningSubagent: return SkeinStr.timeline_live_status_running_subagent
        case .runningTool: return SkeinStr.timeline_live_status_running_tool
        case .thinking: return SkeinStr.timeline_live_status_thinking
        case .streaming: return SkeinStr.timeline_live_status_streaming
        case .working: return SkeinStr.timeline_live_status_working
        }
    }
}

public struct TimelineLiveStatus: Sendable, Equatable {
    public let active: Bool
    public let phase: TimelineLivePhase
    public let detail: String
    public let activeCount: Int

    public init(active: Bool = false, phase: TimelineLivePhase = .none, detail: String = "", activeCount: Int = 0) {
        self.active = active
        self.phase = phase
        self.detail = detail
        self.activeCount = activeCount
    }

    public static func resolve(
        session: Session?,
        timeline: SessionTimeline?,
        activitySummary: ActivitySummary,
        pendingApproval: ApprovalRequest?
    ) -> TimelineLiveStatus {
        guard let session, !session.archived else { return TimelineLiveStatus() }
        let normStatus = session.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if normStatus == ProtocolConstants.sessionError || normStatus == ProtocolConstants.sessionStopped {
            return TimelineLiveStatus()
        }
        if let approval = pendingApproval {
            return TimelineLiveStatus(
                active: true,
                phase: approval.isQuestion ? .waitingQuestion : .waitingApproval,
                detail: approval.title,
                activeCount: 1
            )
        }
        if normStatus == ProtocolConstants.sessionWaitingApproval {
            return TimelineLiveStatus(active: true, phase: .waitingApproval)
        }
        let running = isSessionEffectivelyRunning(session: session, timeline: timeline)
        guard running else { return TimelineLiveStatus() }

        if timeline?.timelineIncomplete == true {
            return TimelineLiveStatus(active: true, phase: .working)
        }

        let latestTurn = resolveLiveLatestTurn(timeline: timeline, activityItems: activitySummary.items)
        let lastUserBoundarySeq: Int64 = timeline?.messages
            .filter { $0.role == ProtocolConstants.roleUser && !$0.steered && $0.seq > 0 }
            .map(\.seq)
            .max() ?? 0

        func isInCurrentTurn(turnId: String, seq: Int64) -> Bool {
            guard let tl = timeline else { return true }
            if seq > 0 && lastUserBoundarySeq > 0 && seq < lastUserBoundarySeq {
                return false
            }
            let tid = turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if !tid.isEmpty {
                if tl.turns[tid]?.completed == true { return false }
                if !latestTurn.turnId.isEmpty && tid != latestTurn.turnId { return false }
                return true
            }
            if seq > 0 {
                if latestTurn.minSeq > 0 && seq < latestTurn.minSeq { return false }
                if !latestTurn.turnId.isEmpty &&
                    tl.turns[latestTurn.turnId]?.completed == true &&
                    latestTurn.maxSeq > 0 &&
                    seq <= latestTurn.maxSeq {
                    return false
                }
            }
            return true
        }

        var dominantNonSubagent: ActivityItem?
        var latestSubagent: ActivityItem?
        var currentActiveCount = 0
        for it in activitySummary.items.reversed() where it.active {
            if let c = it.collab, c.kind == ProtocolConstants.collabKindFollowup && !c.linkedItemId.isEmpty {
                continue
            }
            guard isInCurrentTurn(turnId: it.turnId, seq: it.seq) else { continue }
            currentActiveCount += 1
            if it.category != ProtocolConstants.activityCategorySubagent {
                if dominantNonSubagent == nil { dominantNonSubagent = it }
            } else if latestSubagent == nil {
                latestSubagent = it
            }
        }

        if let chosen = dominantNonSubagent ?? latestSubagent {
            let phase = classifyLiveActivityPhase(category: chosen.category, kind: chosen.kind, name: chosen.name)
            let detail = chosen.command.isEmpty ? (chosen.title.isEmpty ? chosen.name : chosen.title) : chosen.command
            return TimelineLiveStatus(
                active: true,
                phase: phase,
                detail: summarizePeerBody(detail, maxChars: 64),
                activeCount: max(1, currentActiveCount)
            )
        }

        if let timeline {
            var hasActiveThought = false
            var latestThoughtSeq: Int64 = 0
            for tb in timeline.thoughts.reversed() where !tb.completed {
                let tbSeq = max(tb.seq, tb.lastSeq)
                guard isInCurrentTurn(turnId: tb.turnId, seq: tbSeq) else { continue }
                hasActiveThought = true
                if tbSeq > latestThoughtSeq { latestThoughtSeq = tbSeq }
            }

            var hasStreamingContent = false
            var latestMessageSeq: Int64 = 0
            for msg in timeline.messages.reversed() {
                if msg.role == ProtocolConstants.roleAssistant &&
                    msg.streaming &&
                    !msg.content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    let msgSeq = max(msg.seq, msg.lastSeq)
                    guard isInCurrentTurn(turnId: msg.turnId, seq: msgSeq) else { continue }
                    hasStreamingContent = true
                    if msgSeq > latestMessageSeq { latestMessageSeq = msgSeq }
                    break
                }
            }

            if hasActiveThought && (!hasStreamingContent || (latestThoughtSeq > 0 && latestMessageSeq > 0 && latestThoughtSeq > latestMessageSeq)) {
                return TimelineLiveStatus(active: true, phase: .thinking)
            }
            if hasStreamingContent {
                return TimelineLiveStatus(active: true, phase: .streaming)
            }
            if hasActiveThought {
                return TimelineLiveStatus(active: true, phase: .thinking)
            }
        }
        return TimelineLiveStatus(active: true, phase: .working)
    }

    private struct LiveTurnBounds {
        var turnId: String = ""
        var minSeq: Int64 = 0
        var maxSeq: Int64 = 0
    }

    private static let exactScanTokens: Set<String> = [
        "read", "search", "web_search", "fetch", "grep", "ripgrep", "glob", "find",
        "list", "ls", "view_file", "web", "browse", "inspect", "view", "scan", "query", "lookup"
    ]

    private static let splitScanTokens: Set<String> = [
        "read", "search", "fetch", "grep", "ripgrep", "glob", "find",
        "list", "ls", "web", "browse", "inspect", "view", "scan", "query", "lookup"
    ]

    private static func isScanActivityToken(_ raw: String) -> Bool {
        let s = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !s.isEmpty else { return false }
        if exactScanTokens.contains(s) { return true }
        if s.hasPrefix("view_file") || s.contains("web_search") { return true }
        var cur = ""
        for ch in s {
            if (ch >= "a" && ch <= "z") || (ch >= "0" && ch <= "9") {
                cur.append(ch)
            } else if !cur.isEmpty {
                if splitScanTokens.contains(cur) { return true }
                cur = ""
            }
        }
        return !cur.isEmpty && splitScanTokens.contains(cur)
    }

    private static func classifyLiveActivityPhase(category: String, kind: String, name: String) -> TimelineLivePhase {
        switch category.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case ProtocolConstants.activityCategorySubagent: return .runningSubagent
        case ProtocolConstants.activityCategoryCommand: return .runningCommand
        case ProtocolConstants.activityCategoryEdit: return .editingFiles
        default:
            return (isScanActivityToken(kind) || isScanActivityToken(name)) ? .searching : .runningTool
        }
    }

    private static func resolveLiveLatestTurn(timeline: SessionTimeline?, activityItems: [ActivityItem]) -> LiveTurnBounds {
        guard let tl = timeline else { return LiveTurnBounds() }
        var bestSeq: Int64 = 0
        var bestTurnId = ""
        var sequencedTurns = Set<String>()
        var minSeqByTurn: [String: Int64] = [:]
        var maxSeqByTurn: [String: Int64] = [:]
        var superseded = Set<String>()
        var sliceTails: [String] = []

        func recordTurnSeq(_ tid: String, _ seq: Int64) {
            guard !tid.isEmpty && seq > 0 else { return }
            sequencedTurns.insert(tid)
            if let prev = minSeqByTurn[tid] { minSeqByTurn[tid] = min(prev, seq) } else { minSeqByTurn[tid] = seq }
            if let prev = maxSeqByTurn[tid] { maxSeqByTurn[tid] = max(prev, seq) } else { maxSeqByTurn[tid] = seq }
        }

        func isCompleted(_ tid: String) -> Bool {
            !tid.isEmpty && tl.turns[tid]?.completed == true
        }

        func mergeSlice(_ sliceBestSeq: Int64, _ sliceBestTurn: String, _ sliceTail: String, _ sliceTurns: [String]) {
            if sliceBestSeq > 0 && !sliceBestTurn.isEmpty {
                if sliceBestSeq > bestSeq {
                    bestSeq = sliceBestSeq
                    bestTurnId = sliceBestTurn
                } else if sliceBestSeq == bestSeq && sliceBestTurn != bestTurnId {
                    if isCompleted(bestTurnId) && !isCompleted(sliceBestTurn) {
                        bestTurnId = sliceBestTurn
                    }
                }
            }
            if !sliceTail.isEmpty {
                for tid in sliceTurns where !tid.isEmpty && tid != sliceTail {
                    superseded.insert(tid)
                }
                sliceTails.append(sliceTail)
            }
        }

        func scanSlice<T>(_ elements: [T], turnId: (T) -> String, seqA: (T) -> Int64, seqB: (T) -> Int64) {
            guard !elements.isEmpty else { return }
            var sBestSeq: Int64 = 0
            var sBestTurn = ""
            var sTail = ""
            var sTurns: [String] = []
            for el in elements {
                let tid = turnId(el).trimmingCharacters(in: .whitespacesAndNewlines)
                guard !tid.isEmpty else { continue }
                sTail = tid
                sTurns.append(tid)
                let a = seqA(el)
                let b = seqB(el)
                recordTurnSeq(tid, a)
                recordTurnSeq(tid, b)
                let seq = max(a, b)
                if seq > 0 && seq >= sBestSeq {
                    sBestSeq = seq
                    sBestTurn = tid
                }
            }
            mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
        }

        scanSlice(tl.messages, turnId: \.turnId, seqA: \.seq, seqB: \.lastSeq)
        scanSlice(tl.thoughts, turnId: \.turnId, seqA: \.seq, seqB: \.lastSeq)
        scanSlice(tl.toolCalls, turnId: \.turnId, seqA: \.seq, seqB: \.lastSeq)
        scanSlice(tl.workLog, turnId: \.turnId, seqA: \.seq, seqB: \.seq)
        scanSlice(tl.activitySummary?.items ?? [], turnId: \.turnId, seqA: \.seq, seqB: \.seq)
        scanSlice(activityItems, turnId: \.turnId, seqA: \.seq, seqB: \.seq)

        var tailTurnId = ""
        for tail in sliceTails {
            if superseded.contains(tail) { continue }
            if !tailTurnId.isEmpty && !isCompleted(tailTurnId) && isCompleted(tail) { continue }
            tailTurnId = tail
        }
        if tailTurnId.isEmpty, let lastTail = sliceTails.last {
            tailTurnId = lastTail
        }

        var resolved = bestTurnId
        if bestSeq == 0 {
            resolved = tailTurnId
        } else if !tailTurnId.isEmpty && tailTurnId != bestTurnId && !sequencedTurns.contains(tailTurnId) && !isCompleted(tailTurnId) {
            if superseded.contains(bestTurnId) || isCompleted(bestTurnId) {
                resolved = tailTurnId
            }
        }
        return LiveTurnBounds(
            turnId: resolved,
            minSeq: minSeqByTurn[resolved] ?? 0,
            maxSeq: maxSeqByTurn[resolved] ?? 0
        )
    }
}

@MainActor
public struct TimelineLiveStatusBar: View {
    public let status: TimelineLiveStatus

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var pulse = false

    public init(status: TimelineLiveStatus) {
        self.status = status
    }

    private var tint: Color {
        switch status.phase {
        case .waitingApproval, .waitingQuestion:
            return palette.badgeWarning
        case .none:
            return palette.textMuted
        default:
            return palette.accent
        }
    }

    public var body: some View {
        if status.active && status.phase != .none {
            HStack(spacing: SkeinWidgetTokens.space2) {
                if reduceMotion {
                    Circle()
                        .fill(tint)
                        .frame(width: 7, height: 7)
                } else {
                    ProgressView()
                        .scaleEffect(0.7)
                        .tint(tint)
                        .frame(width: 14, height: 14)
                }
                Text(skeinTr(locale, status.phase.labelKey))
                    .font(.skein(size: 12.5, weight: .medium))
                    .foregroundStyle(tint)
                    .lineLimit(1)
                if !status.detail.isEmpty {
                    let extra = status.activeCount > 1 ? " (+\(status.activeCount - 1))" : ""
                    Text("· \(status.detail)\(extra)")
                        .font(.skein(size: 12))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }
                Spacer(minLength: 0)
            }
            .padding(.vertical, SkeinWidgetTokens.space1)
            .accessibilityElement(children: .combine)
        }
    }
}
