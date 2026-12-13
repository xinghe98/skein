import SwiftUI
#if canImport(WidgetKit)
import WidgetKit
#endif
#if canImport(ActivityKit)
import ActivityKit
#endif

// MARK: - Localized Copy & Semantic Mapping

private struct LiveActivityCopy: Sendable {
    let isChinese: Bool

    init(locale: String) {
        self.isChinese = locale
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
            .hasPrefix("zh")
    }

    func statusLabel(for status: String) -> String {
        switch status {
        case "waiting_approval":
            return isChinese ? "待审批" : "Needs Approval"
        case "running":
            return isChinese ? "运行中" : "Running"
        case "error":
            return isChinese ? "异常" : "Error"
        default:
            return isChinese ? "空闲" : "Idle"
        }
    }

    func phaseLabel(for phase: String) -> String {
        switch LiveActivityStyle.canonicalPhase(rawPhase: phase) {
        case "waiting_input":
            return isChinese ? "待回复" : "Needs Input"
        case "waiting_approval":
            return isChinese ? "待审批" : "Needs Approval"
        case "running":
            return isChinese ? "运行中" : "Running"
        case "failed":
            return isChinese ? "失败" : "Failed"
        default:
            return isChinese ? "已完成" : "Done"
        }
    }

    func rowStatusTag(for phase: String) -> String {
        switch LiveActivityStyle.canonicalPhase(rawPhase: phase) {
        case "waiting_input":
            return isChinese ? "待回复" : "Input"
        case "waiting_approval":
            return isChinese ? "待审批" : "Approval"
        case "running":
            return isChinese ? "运行中" : "Working"
        case "failed":
            return isChinese ? "失败" : "Failed"
        default:
            return isChinese ? "已完成" : "Done"
        }
    }

    func boundaryLabel(for boundary: String) -> String {
        switch boundary {
        case "destructive_git":
            return isChinese ? "高危 Git/文件操作" : "Destructive Git/FS"
        case "secrets":
            return isChinese ? "敏感凭证" : "Sensitive Credentials"
        case "outside_workspace":
            return isChinese ? "越出工作区" : "Outside Workspace"
        case "network":
            return isChinese ? "外网访问" : "Network Access"
        case "peer_wake":
            return isChinese ? "同伴唤醒" : "Peer Wake"
        case "peer_spawn":
            return isChinese ? "拉起子会话" : "Peer Spawn"
        case "workspace_write":
            return isChinese ? "工作区写入" : "Workspace Write"
        case "command":
            return isChinese ? "命令执行" : "Command"
        case "question":
            return isChinese ? "需要回复" : "Input Required"
        default:
            return isChinese ? "审批" : "Approval"
        }
    }

    var approvalActionHint: String {
        isChinese ? "轻点查看并审批" : "Tap to review & approve"
    }

    var inputActionHint: String {
        isChinese ? "轻点回复智能体" : "Tap to answer agent"
    }

    var fallbackSessionTitle: String {
        isChinese ? "Skein 智能体动态" : "Skein Agent Activity"
    }

    var untitledSessionTitle: String {
        isChinese ? "未命名会话" : "Untitled thread"
    }

    var fallbackProjectName: String {
        isChinese ? "工作区" : "Workspace"
    }

    var workingHint: String {
        isChinese ? "运行中" : "Working"
    }

    func statusDetailHint(for status: String) -> String {
        switch status {
        case "error":
            return isChinese ? "需要关注" : "Attention needed"
        case "idle":
            return isChinese ? "本轮已完成" : "Turn completed"
        default:
            return workingHint
        }
    }

    func phaseDetailHint(for phase: String) -> String {
        switch LiveActivityStyle.canonicalPhase(rawPhase: phase) {
        case "waiting_input":
            return inputActionHint
        case "waiting_approval":
            return approvalActionHint
        case "failed":
            return isChinese ? "需要关注" : "Attention needed"
        case "completed":
            return isChinese ? "本轮已完成" : "Turn completed"
        default:
            return workingHint
        }
    }

    func runningBadgeText(count: Int) -> String {
        isChinese ? "\(count) 运行中" : "\(count) running"
    }

    func pendingBadgeText(count: Int) -> String {
        isChinese ? "\(count) 待审批" : "\(count) pending"
    }

    func attentionBadgeText(count: Int) -> String {
        isChinese ? "\(count) 待处理" : "\(count) need you"
    }
}

/// Styling helpers for Skein's Dynamic Island & Lock Screen Live Activity surfaces.
///
/// Note on typography: `SkeinWidgetTokens.uiFontFamily` tracks the shared design token
/// (`"Geist"`), while this WidgetKit extension intentionally keeps native Apple system
/// typography rather than embedding `GeistVF.ttf` under WidgetKit's
/// strict 30 MB Jetsam memory budget.
private enum LiveActivityStyle {
    /// Dynamic Island always renders on a hardware-black pill; keep dark themes
    /// verbatim and pair light themes with their matching dark palette so every
    /// foreground glyph maintains WCAG AA contrast.
    static func islandPalette(for themeId: String) -> SkeinWidgetPalette {
        let selected = SkeinWidgetPalette.forThemeId(themeId)
        if selected.isDark {
            return selected
        }
        switch selected.id {
        case "dusk_light":
            return .duskDark
        default:
            return .skeinDark
        }
    }

    static func lockScreenPalette(for themeId: String) -> SkeinWidgetPalette {
        SkeinWidgetPalette.forThemeId(themeId)
    }

    static func canonicalPhase(
        rawPhase: String,
        fallbackStatus: String = "",
        topApprovalBoundary: String = ""
    ) -> String {
        let normalizedPhase = rawPhase
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        switch normalizedPhase {
        case "waiting_input", "waiting_for_input", "input", "question":
            return "waiting_input"
        case "waiting_approval", "waiting_for_approval", "approval":
            return "waiting_approval"
        case "running", "working", "starting", "connecting":
            return "running"
        case "failed", "error":
            return "failed"
        case "completed", "done", "idle":
            return "completed"
        default:
            break
        }

        let normalizedStatus = fallbackStatus
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        let normalizedBoundary = topApprovalBoundary
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        switch normalizedStatus {
        case "waiting_approval":
            return normalizedBoundary == "question" ? "waiting_input" : "waiting_approval"
        case "running":
            return "running"
        case "error":
            return "failed"
        default:
            return "completed"
        }
    }

    #if canImport(ActivityKit)
    @available(iOS 16.2, *)
    static func effectivePhase(for state: SkeinAgentActivityAttributes.ContentState) -> String {
        let resolved = canonicalPhase(
            rawPhase: state.primaryPhase,
            fallbackStatus: state.status,
            topApprovalBoundary: state.topApprovalBoundary
        )
        if !state.active {
            if state.failedCount > 0 || resolved == "failed" || state.status == "error" {
                return "failed"
            }
            return "completed"
        }
        return resolved
    }
    #endif

    static func phaseColor(for phase: String, palette: SkeinWidgetPalette) -> Color {
        switch canonicalPhase(rawPhase: phase) {
        case "waiting_input":
            return palette.accent
        case "waiting_approval":
            return palette.badgeWarning
        case "running":
            return palette.accent
        case "failed":
            return palette.badgeDeletion
        default:
            return palette.badgeSuccess
        }
    }

    static func phaseSymbol(for phase: String) -> String {
        switch canonicalPhase(rawPhase: phase) {
        case "waiting_input":
            return "questionmark.bubble.fill"
        case "waiting_approval":
            return "exclamationmark.shield.fill"
        case "running":
            return "waveform"
        case "failed":
            return "exclamationmark.triangle.fill"
        default:
            return "checkmark.circle.fill"
        }
    }

    static func statusColor(for status: String, palette: SkeinWidgetPalette) -> Color {
        phaseColor(for: canonicalPhase(rawPhase: "", fallbackStatus: status), palette: palette)
    }

    static func statusSymbol(for status: String) -> String {
        phaseSymbol(for: canonicalPhase(rawPhase: "", fallbackStatus: status))
    }

    static func boundaryColor(for boundary: String, palette: SkeinWidgetPalette) -> Color {
        switch boundary {
        case "destructive_git", "secrets", "outside_workspace":
            return palette.badgeDeletion
        case "network", "command", "peer_wake", "peer_spawn":
            return palette.badgeWarning
        case "workspace_write":
            return palette.statusInfo
        case "question":
            return palette.accent
        default:
            return palette.badgeWarning
        }
    }

    static func harnessCode(for harness: String) -> String {
        switch harness.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "opencode":
            return "OC"
        case "agy":
            return "AG"
        case "codex":
            return "CX"
        case "omp":
            return "OM"
        case "droid", "factory":
            return "DR"
        case "pty":
            return "PT"
        default:
            return "SK"
        }
    }

    static func clampedProgress(done: Int, total: Int) -> Double {
        guard total > 0 else { return 0 }
        let ratio = Double(done) / Double(total)
        return min(max(ratio, 0), 1)
    }

    static func activeBorderStroke(for palette: SkeinWidgetPalette) -> CGFloat {
        palette.isDark ? SkeinWidgetTokens.borderActiveDark : SkeinWidgetTokens.borderActiveLight
    }
}

// MARK: - Reusable Token-Driven Subviews

private struct HarnessBadgeView: View {
    let harness: String
    let palette: SkeinWidgetPalette

    var body: some View {
        Text(LiveActivityStyle.harnessCode(for: harness))
            .font(.system(.caption2, design: .monospaced).weight(.semibold))
            .foregroundStyle(palette.text)
            .padding(.horizontal, SkeinWidgetTokens.spaceTight)
            .padding(.vertical, SkeinWidgetTokens.spaceHair)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM, style: .continuous)
                    .fill(palette.surfaceInset)
            )
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM, style: .continuous)
                    .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
            )
    }
}

private struct StatusPillView: View {
    let phase: String
    let copy: LiveActivityCopy
    let palette: SkeinWidgetPalette

    var body: some View {
        let tint = LiveActivityStyle.phaseColor(for: phase, palette: palette)
        HStack(spacing: SkeinWidgetTokens.space1) {
            Image(systemName: LiveActivityStyle.phaseSymbol(for: phase))
                .font(.caption2.weight(.semibold))
                .foregroundStyle(tint)
            Text(copy.phaseLabel(for: phase))
                .font(.caption2.weight(.semibold))
                .foregroundStyle(tint)
                .lineLimit(1)
        }
        .padding(.horizontal, SkeinWidgetTokens.space2)
        .padding(.vertical, SkeinWidgetTokens.space1)
        .background(
            Capsule(style: .continuous)
                .fill(palette.surfaceInset)
        )
        .overlay(
            Capsule(style: .continuous)
                .strokeBorder(tint.opacity(SkeinWidgetTokens.mutedAlphaDark), lineWidth: SkeinWidgetTokens.borderResting)
        )
    }
}

private struct RiskBoundaryPillView: View {
    let boundary: String
    let copy: LiveActivityCopy
    let palette: SkeinWidgetPalette

    var body: some View {
        let tint = LiveActivityStyle.boundaryColor(for: boundary, palette: palette)
        Text(copy.boundaryLabel(for: boundary))
            .font(.caption2.weight(.semibold))
            .foregroundStyle(tint)
            .lineLimit(1)
            .padding(.horizontal, SkeinWidgetTokens.spaceTight)
            .padding(.vertical, SkeinWidgetTokens.spaceHair)
            .background(
                Capsule(style: .continuous)
                    .fill(palette.surfaceInset)
            )
            .overlay(
                Capsule(style: .continuous)
                    .strokeBorder(tint, lineWidth: SkeinWidgetTokens.borderResting)
            )
    }
}

private struct SessionRowLineView: View {
    let row: SkeinLiveActivityRowPayload
    let copy: LiveActivityCopy
    let palette: SkeinWidgetPalette

    var body: some View {
        let phase = LiveActivityStyle.canonicalPhase(rawPhase: row.phase)
        let tint = LiveActivityStyle.phaseColor(for: phase, palette: palette)
        let trimmedTitle = row.title.trimmingCharacters(in: .whitespacesAndNewlines)
        let titleText = trimmedTitle.isEmpty ? copy.untitledSessionTitle : trimmedTitle
        let projectText = row.projectName.trimmingCharacters(in: .whitespacesAndNewlines)

        HStack(spacing: SkeinWidgetTokens.spaceTight) {
            Text(copy.rowStatusTag(for: phase))
                .font(.caption2.weight(.semibold))
                .foregroundStyle(tint)
                .lineLimit(1)
                .fixedSize(horizontal: true, vertical: false)

            Text(titleText)
                .font(.caption2.weight(.medium))
                .foregroundStyle(palette.text)
                .lineLimit(1)

            Spacer(minLength: SkeinWidgetTokens.space1)

            if !projectText.isEmpty {
                Text(projectText)
                    .font(.caption2)
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)
            }
        }
    }
}

private struct PlanProgressBarView: View {
    let done: Int
    let total: Int
    let currentStep: String
    let fillColor: Color
    let palette: SkeinWidgetPalette

    var body: some View {
        let ratio = LiveActivityStyle.clampedProgress(done: done, total: total)
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                if !currentStep.isEmpty {
                    Text(currentStep)
                        .font(.caption2)
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }
                Spacer(minLength: SkeinWidgetTokens.space1)
                Text("\(done)/\(total)")
                    .font(.system(.caption2, design: .monospaced).weight(.semibold))
                    .monospacedDigit()
                    .foregroundStyle(palette.text)
            }

            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Capsule(style: .continuous)
                        .fill(palette.borderSubtle)
                    Capsule(style: .continuous)
                        .fill(fillColor)
                        .frame(width: max(SkeinWidgetTokens.space1, geo.size.width * ratio))
                }
            }
            .frame(height: SkeinWidgetTokens.space1)
        }
    }
}

// MARK: - Widget Extension & Activity Configuration

#if canImport(WidgetKit) && canImport(ActivityKit)
@available(iOS 16.2, *)
private struct SkeinLockScreenBannerView: View {
    let state: SkeinAgentActivityAttributes.ContentState

    var body: some View {
        let palette = LiveActivityStyle.lockScreenPalette(for: state.themeId)
        let copy = LiveActivityCopy(locale: state.locale)
        let phase = LiveActivityStyle.effectivePhase(for: state)
        let phaseTint = LiveActivityStyle.phaseColor(for: phase, palette: palette)
        let displayTitle = state.title.isEmpty ? copy.fallbackSessionTitle : state.title
        let projectLabel = state.projectName.isEmpty ? copy.fallbackProjectName : state.projectName
        let breadcrumb = state.hostName.isEmpty ? projectLabel : "\(state.hostName) › \(projectLabel)"
        let totalActive = max(state.activeCount, state.runningSessionCount)

        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            HStack(alignment: .center, spacing: SkeinWidgetTokens.space2) {
                HarnessBadgeView(harness: state.harness, palette: palette)

                Text(breadcrumb)
                    .font(.caption2.weight(.medium))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)

                Spacer(minLength: SkeinWidgetTokens.space1)

                if state.attentionCount > 1 {
                    Text(copy.attentionBadgeText(count: state.attentionCount))
                        .font(.system(.caption2, design: .monospaced).weight(.semibold))
                        .monospacedDigit()
                        .foregroundStyle(phaseTint)
                        .lineLimit(1)
                } else if phase == "waiting_approval", state.pendingApprovalCount > 1 {
                    Text(copy.pendingBadgeText(count: state.pendingApprovalCount))
                        .font(.system(.caption2, design: .monospaced).weight(.semibold))
                        .monospacedDigit()
                        .foregroundStyle(palette.badgeWarning)
                        .lineLimit(1)
                } else if totalActive > 1 {
                    Text(copy.runningBadgeText(count: totalActive))
                        .font(.system(.caption2, design: .monospaced).weight(.medium))
                        .monospacedDigit()
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }

                StatusPillView(phase: phase, copy: copy, palette: palette)
            }

            if state.rows.count > 1 {
                let visibleRows = Array(state.rows.prefix(3))
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                    ForEach(Array(visibleRows.enumerated()), id: \.offset) { _, row in
                        SessionRowLineView(row: row, copy: copy, palette: palette)
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space2)
                .padding(.vertical, SkeinWidgetTokens.spaceTight)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                        .fill(palette.surfaceInset)
                )
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
            } else {
                Text(displayTitle)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)

                if phase == "waiting_input" {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        RiskBoundaryPillView(
                            boundary: "question",
                            copy: copy,
                            palette: palette
                        )
                        Text(state.topApprovalSummary.isEmpty ? copy.inputActionHint : state.topApprovalSummary)
                            .font(.caption)
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                        Spacer(minLength: 0)
                    }
                } else if phase == "waiting_approval" {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        RiskBoundaryPillView(
                            boundary: state.topApprovalBoundary,
                            copy: copy,
                            palette: palette
                        )
                        Text(state.topApprovalSummary.isEmpty ? copy.approvalActionHint : state.topApprovalSummary)
                            .font(.caption)
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                        Spacer(minLength: 0)
                    }
                } else if !state.activeTool.isEmpty {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        Image(systemName: "terminal")
                            .font(.caption2)
                            .foregroundStyle(palette.accent)
                        Text(state.activeTool)
                            .font(.system(.caption, design: .monospaced))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                        Spacer(minLength: 0)
                    }
                }

                if state.planTotal > 0 {
                    PlanProgressBarView(
                        done: state.planDone,
                        total: state.planTotal,
                        currentStep: state.planCurrentStep,
                        fillColor: phaseTint,
                        palette: palette
                    )
                } else if phase == "waiting_input" {
                    HStack(spacing: SkeinWidgetTokens.space1) {
                        Text(copy.inputActionHint)
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(palette.accent)
                            .lineLimit(1)
                        Spacer(minLength: 0)
                        Image(systemName: "chevron.right")
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(palette.accent)
                    }
                } else if phase == "waiting_approval" {
                    HStack(spacing: SkeinWidgetTokens.space1) {
                        Text(copy.approvalActionHint)
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(palette.badgeWarning)
                            .lineLimit(1)
                        Spacer(minLength: 0)
                        Image(systemName: "chevron.right")
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(palette.badgeWarning)
                    }
                }
            }
        }
        .padding(SkeinWidgetTokens.space3)
        .background(palette.surface)
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard, style: .continuous)
                .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
        )
        .activityBackgroundTint(palette.surface)
        .activitySystemActionForegroundColor(palette.text)
        .widgetURL(SkeinAgentActivityAttributes.deepLinkURL(for: state))
    }
}

@available(iOS 16.2, *)
public struct SkeinLiveActivityWidget: Widget {
    public init() {}

    public var body: some WidgetConfiguration {
        ActivityConfiguration(for: SkeinAgentActivityAttributes.self) { context in
            SkeinLockScreenBannerView(state: context.state)
        } dynamicIsland: { context in
            let state = context.state
            let palette = LiveActivityStyle.islandPalette(for: state.themeId)
            let copy = LiveActivityCopy(locale: state.locale)
            let phase = LiveActivityStyle.effectivePhase(for: state)
            let phaseTint = LiveActivityStyle.phaseColor(for: phase, palette: palette)
            let displayTitle = state.title.isEmpty ? copy.fallbackSessionTitle : state.title
            let projectLabel = state.projectName.isEmpty ? copy.fallbackProjectName : state.projectName
            let totalActive = max(state.activeCount, state.runningSessionCount)

            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        HarnessBadgeView(harness: state.harness, palette: palette)
                        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceHair) {
                            Text(projectLabel)
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(palette.text)
                                .lineLimit(1)
                            if !state.hostName.isEmpty {
                                Text(state.hostName)
                                    .font(.caption2)
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                        }
                    }
                    .padding(.leading, SkeinWidgetTokens.space1)
                }

                DynamicIslandExpandedRegion(.trailing) {
                    VStack(alignment: .trailing, spacing: SkeinWidgetTokens.spaceHair) {
                        StatusPillView(phase: phase, copy: copy, palette: palette)
                        if totalActive > 1 {
                            Text(copy.runningBadgeText(count: totalActive))
                                .font(.system(.caption2, design: .monospaced))
                                .monospacedDigit()
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                        }
                    }
                    .padding(.trailing, SkeinWidgetTokens.space1)
                }

                DynamicIslandExpandedRegion(.center) {
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                        Text(displayTitle)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(palette.text)
                            .lineLimit(1)

                        if phase == "waiting_input" {
                            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                RiskBoundaryPillView(
                                    boundary: "question",
                                    copy: copy,
                                    palette: palette
                                )
                                Text(state.topApprovalSummary.isEmpty ? copy.inputActionHint : state.topApprovalSummary)
                                    .font(.caption)
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                        } else if phase == "waiting_approval" {
                            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                RiskBoundaryPillView(
                                    boundary: state.topApprovalBoundary,
                                    copy: copy,
                                    palette: palette
                                )
                                Text(state.topApprovalSummary.isEmpty ? copy.approvalActionHint : state.topApprovalSummary)
                                    .font(.caption)
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                        } else if !state.activeTool.isEmpty {
                            HStack(spacing: SkeinWidgetTokens.space1) {
                                Image(systemName: "terminal")
                                    .font(.caption2)
                                    .foregroundStyle(palette.accent)
                                Text(state.activeTool)
                                    .font(.system(.caption, design: .monospaced))
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, SkeinWidgetTokens.space1)
                }

                DynamicIslandExpandedRegion(.bottom) {
                    Group {
                        if state.rows.count > 1 {
                            let visibleRows = Array(state.rows.prefix(2))
                            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                                ForEach(Array(visibleRows.enumerated()), id: \.offset) { _, row in
                                    SessionRowLineView(row: row, copy: copy, palette: palette)
                                }
                            }
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, SkeinWidgetTokens.space1)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .fill(palette.surfaceInset)
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                            )
                        } else if state.planTotal > 0 {
                            PlanProgressBarView(
                                done: state.planDone,
                                total: state.planTotal,
                                currentStep: state.planCurrentStep,
                                fillColor: phaseTint,
                                palette: palette
                            )
                        } else if phase == "waiting_input" {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                Image(systemName: "questionmark.bubble.fill")
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(palette.accent)
                                Text(copy.inputActionHint)
                                    .font(.caption.weight(.semibold))
                                    .foregroundStyle(palette.accent)
                                    .lineLimit(1)
                                Spacer(minLength: 0)
                                Image(systemName: "chevron.right")
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(palette.accent)
                            }
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, SkeinWidgetTokens.spaceTight)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .fill(palette.surfaceInset)
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .strokeBorder(palette.accent, lineWidth: LiveActivityStyle.activeBorderStroke(for: palette))
                            )
                        } else if phase == "waiting_approval" {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                Image(systemName: "exclamationmark.shield.fill")
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(palette.badgeWarning)
                                Text(copy.approvalActionHint)
                                    .font(.caption.weight(.semibold))
                                    .foregroundStyle(palette.badgeWarning)
                                    .lineLimit(1)
                                Spacer(minLength: 0)
                                if state.pendingApprovalCount > 0 {
                                    Text("\(state.pendingApprovalCount)")
                                        .font(.system(.caption2, design: .monospaced).weight(.bold))
                                        .monospacedDigit()
                                        .foregroundStyle(palette.accentText)
                                        .padding(.horizontal, SkeinWidgetTokens.spaceTight)
                                        .padding(.vertical, SkeinWidgetTokens.spaceHair)
                                        .background(
                                            Capsule(style: .continuous)
                                                .fill(palette.badgeWarning)
                                        )
                                }
                            }
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, SkeinWidgetTokens.spaceTight)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .fill(palette.surfaceInset)
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .strokeBorder(palette.badgeWarning, lineWidth: LiveActivityStyle.activeBorderStroke(for: palette))
                            )
                        } else {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                Circle()
                                    .fill(phaseTint)
                                    .frame(width: SkeinWidgetTokens.spaceTight, height: SkeinWidgetTokens.spaceTight)
                                Text(state.activeTool.isEmpty ? copy.phaseDetailHint(for: phase) : state.activeTool)
                                    .font(.caption2)
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                                Spacer(minLength: 0)
                            }
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space1)
                    .padding(.top, SkeinWidgetTokens.space1)
                }
            } compactLeading: {
                HStack(spacing: SkeinWidgetTokens.space1) {
                    Image(systemName: LiveActivityStyle.phaseSymbol(for: phase))
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(phaseTint)
                    Text(LiveActivityStyle.harnessCode(for: state.harness))
                        .font(.system(.caption2, design: .monospaced).weight(.semibold))
                        .foregroundStyle(palette.text)
                }
                .padding(.leading, SkeinWidgetTokens.spaceHair)
            } compactTrailing: {
                Group {
                    if phase == "waiting_input" {
                        HStack(spacing: SkeinWidgetTokens.spaceHair) {
                            Image(systemName: "questionmark.bubble.fill")
                                .font(.caption2.weight(.bold))
                            if state.pendingApprovalCount > 0 {
                                Text("\(state.pendingApprovalCount)")
                                    .font(.system(.caption2, design: .monospaced).weight(.bold))
                                    .monospacedDigit()
                            }
                        }
                        .foregroundStyle(palette.accent)
                    } else if state.pendingApprovalCount > 0 {
                        HStack(spacing: SkeinWidgetTokens.spaceHair) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .font(.caption2.weight(.bold))
                            Text("\(state.pendingApprovalCount)")
                                .font(.system(.caption2, design: .monospaced).weight(.bold))
                                .monospacedDigit()
                        }
                        .foregroundStyle(palette.badgeWarning)
                    } else if state.planTotal > 0 {
                        Text("\(state.planDone)/\(state.planTotal)")
                            .font(.system(.caption2, design: .monospaced).weight(.semibold))
                            .monospacedDigit()
                            .foregroundStyle(palette.text)
                    } else if totalActive > 1 {
                        Text("\(totalActive)")
                            .font(.system(.caption2, design: .monospaced).weight(.semibold))
                            .monospacedDigit()
                            .foregroundStyle(palette.accent)
                    } else if !state.activeTool.isEmpty {
                        Image(systemName: "terminal")
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(palette.accent)
                    } else {
                        Circle()
                            .fill(phaseTint)
                            .frame(width: SkeinWidgetTokens.spaceTight, height: SkeinWidgetTokens.spaceTight)
                    }
                }
                .padding(.trailing, SkeinWidgetTokens.spaceHair)
            } minimal: {
                ZStack(alignment: .topTrailing) {
                    Image(systemName: LiveActivityStyle.phaseSymbol(for: phase))
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(phaseTint)
                    if state.pendingApprovalCount > 0 && phase != "waiting_approval" && phase != "waiting_input" {
                        Circle()
                            .fill(palette.badgeWarning)
                            .frame(width: SkeinWidgetTokens.space1, height: SkeinWidgetTokens.space1)
                    }
                }
            }
            .widgetURL(SkeinAgentActivityAttributes.deepLinkURL(for: state))
            .keylineTint(phaseTint)
        }
    }
}

@main
@available(iOS 16.2, *)
public struct SkeinLiveActivityWidgetBundle: WidgetBundle {
    public init() {}

    public var body: some Widget {
        SkeinLiveActivityWidget()
    }
}
#endif
