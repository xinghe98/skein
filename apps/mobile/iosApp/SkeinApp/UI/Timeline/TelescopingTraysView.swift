import Foundation
import SwiftUI

// MARK: - Helpers

public func windowedPlanSteps(_ steps: [PlanStep], maxUnwindowed: Int = 6, windowSize: Int = 3) -> [PlanStep] {
    guard steps.count > maxUnwindowed else { return steps }
    let activeIdx = steps.firstIndex(where: { $0.status == ProtocolConstants.planInProgress })
        ?? steps.firstIndex(where: { $0.status == ProtocolConstants.planPending })
        ?? (steps.count - 1)
    let clamped = min(max(windowSize, 1), steps.count)
    let start = min(max(activeIdx - clamped / 2, 0), steps.count - clamped)
    return Array(steps[start..<(start + clamped)])
}

// MARK: - TelescopingTraysView

@MainActor
public struct TelescopingTraysView: View {
    public let session: Session
    public let timeline: SessionTimeline?
    public let planSteps: [PlanStep]
    public let pendingApprovals: [ApprovalRequest]
    public let activeSubagents: [ActiveSubagentItem]
    public let isRunning: Bool
    public let onOpenPlanTab: () -> Void
    public let onOpenModelHarnessPicker: () -> Void
    public let onInspectSubagent: (String) -> Void
    public let onDismissSessionError: () -> Void

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init(
        session: Session,
        timeline: SessionTimeline?,
        planSteps: [PlanStep],
        pendingApprovals: [ApprovalRequest],
        activeSubagents: [ActiveSubagentItem],
        isRunning: Bool,
        onOpenPlanTab: @escaping () -> Void,
        onOpenModelHarnessPicker: @escaping () -> Void,
        onInspectSubagent: @escaping (String) -> Void,
        onDismissSessionError: @escaping () -> Void
    ) {
        self.session = session
        self.timeline = timeline
        self.planSteps = planSteps
        self.pendingApprovals = pendingApprovals
        self.activeSubagents = activeSubagents
        self.isRunning = isRunning
        self.onOpenPlanTab = onOpenPlanTab
        self.onOpenModelHarnessPicker = onOpenModelHarnessPicker
        self.onInspectSubagent = onInspectSubagent
        self.onDismissSessionError = onDismissSessionError
    }

    private var queuedTurns: [QueuedTurn] {
        timeline?.queuedTurns ?? []
    }

    private var isHostSyncing: Bool {
        store.snapshot.hosts.first(where: { $0.host.id == session.hostId })?.isSyncing ?? false
    }

    private var visibleErrorPayload: SessionErrorPayload? {
        guard let errorPayload = timeline?.lastError else { return nil }
        let errKey = "\(errorPayload.error.errorCode):\(errorPayload.error.message)"
        return store.isSessionErrorDismissed(sessionId: session.id, key: errKey) ? nil : errorPayload
    }

    public var body: some View {
        let errorPayload = visibleErrorPayload
        let hasAnything = !planSteps.isEmpty ||
            !activeSubagents.isEmpty ||
            !queuedTurns.isEmpty ||
            errorPayload != nil ||
            !pendingApprovals.isEmpty

        if hasAnything {
            VStack(spacing: SkeinWidgetTokens.spaceTight) {
                if !planSteps.isEmpty {
                    PlanTelescopingTray(steps: planSteps, onEditPlan: onOpenPlanTab)
                        .padding(.horizontal, 12)
                }

                if !activeSubagents.isEmpty {
                    ActiveSubagentsTelescopingTray(
                        items: activeSubagents,
                        onInspect: onInspectSubagent
                    )
                    .padding(.horizontal, 6)
                }

                if !queuedTurns.isEmpty {
                    QueuedTurnsTelescopingTray(
                        session: session,
                        queuedTurns: queuedTurns,
                        isRunning: isRunning,
                        isHostSyncing: isHostSyncing
                    )
                    .padding(.horizontal, 6)
                }

                if let errorPayload {
                    let errKey = "\(errorPayload.error.errorCode):\(errorPayload.error.message)"
                    SessionErrorTrayCard(
                        payload: errorPayload,
                        onSwitchModel: onOpenModelHarnessPicker,
                        onDismiss: {
                            store.dismissSessionError(sessionId: session.id, key: errKey)
                            onDismissSessionError()
                        }
                    )
                    .padding(.horizontal, 6)
                }

                if let firstApproval = pendingApprovals.first {
                    if firstApproval.isQuestion {
                        InlineQuestionTrayCard(
                            session: session,
                            approval: firstApproval,
                            isHostSyncing: isHostSyncing
                        )
                        .id(firstApproval.approvalId)
                    } else {
                        VStack(alignment: .leading, spacing: 4) {
                            if pendingApprovals.count > 1 {
                                Text(skeinTr(locale, SkeinStr.live_activity_waiting_approval, pendingApprovals.count))
                                    .font(.skein(size: 11, weight: .semibold))
                                    .foregroundStyle(palette.badgeWarning)
                                    .padding(.horizontal, SkeinWidgetTokens.space2)
                            }
                            ApprovalCardView(approval: firstApproval, compact: true)
                        }
                    }
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space2)
            .padding(.bottom, SkeinWidgetTokens.spaceTight)
            .animation(SkeinMotion.content(reduceMotion: reduceMotion), value: pendingApprovals.count)
            .animation(SkeinMotion.content(reduceMotion: reduceMotion), value: queuedTurns.count)
            .animation(SkeinMotion.content(reduceMotion: reduceMotion), value: activeSubagents.count)
        }
    }
}

// MARK: - Plan Tray

@MainActor
private struct PlanTelescopingTray: View {
    let steps: [PlanStep]
    let onEditPlan: () -> Void

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var expanded = false

    var body: some View {
        let doneCount = steps.filter { $0.status == ProtocolConstants.planDone }.count
        let allDone = doneCount == steps.count && !steps.isEmpty
        let progress = steps.isEmpty ? 0.0 : Double(doneCount) / Double(steps.count)
        let current = steps.first(where: { $0.status == ProtocolConstants.planInProgress })
            ?? steps.first(where: { $0.status == ProtocolConstants.planPending })
            ?? steps.last
        let visibleSteps = windowedPlanSteps(steps)

        VStack(alignment: .leading, spacing: 0) {
            Button {
                expanded.toggle()
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Text(allDone ? "✓" : "◐")
                        .font(.skeinMono(size: 12, weight: .bold))
                        .foregroundStyle(allDone ? palette.badgeSuccess : palette.accent)
                    Text(
                        allDone
                            ? skeinTr(locale, SkeinStr.plan_tray_all_done, steps.count)
                            : "\(skeinTr(locale, SkeinStr.plan_tray_summary, doneCount, steps.count))\(current.map { " · \($0.title)" } ?? "")"
                    )
                    .font(.skein(size: 12.5, weight: .medium))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)
                    Spacer(minLength: 4)
                    Image(systemName: "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .rotationEffect(.degrees(expanded ? 180 : 0))
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Rectangle().fill(palette.borderSubtle.opacity(0.6))
                    Rectangle()
                        .fill(allDone ? palette.badgeSuccess : palette.accent)
                        .frame(width: geo.size.width * min(max(progress, 0), 1))
                }
            }
            .frame(height: 2)
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.bottom, expanded ? 6 : 4)

            if expanded {
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(visibleSteps) { step in
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            Image(systemName: planIcon(step.status))
                                .font(.system(size: 11.5))
                                .foregroundStyle(planColor(step.status))
                            Text(step.title)
                                .font(.skein(size: 12))
                                .foregroundStyle(step.status == ProtocolConstants.planDone ? palette.textMuted : palette.text)
                                .strikethrough(step.status == ProtocolConstants.planDone)
                                .lineLimit(1)
                            Spacer()
                        }
                    }
                    HStack {
                        Spacer()
                        Button(action: onEditPlan) {
                            Text(skeinTr(locale, SkeinStr.plan_tray_edit))
                                .font(.skein(size: 11.5, weight: .semibold))
                                .foregroundStyle(palette.accent)
                                .padding(.horizontal, 6)
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.bottom, SkeinWidgetTokens.space2)
            }
        }
        .background(palette.composerBg)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }

    private func planIcon(_ status: String) -> String {
        switch status {
        case ProtocolConstants.planDone: return "checkmark.circle.fill"
        case ProtocolConstants.planInProgress: return "circle.lefthalf.filled"
        case ProtocolConstants.planFailed: return "xmark.circle.fill"
        case ProtocolConstants.planSkipped: return "minus.circle"
        default: return "circle"
        }
    }

    private func planColor(_ status: String) -> Color {
        switch status {
        case ProtocolConstants.planDone: return palette.badgeSuccess
        case ProtocolConstants.planInProgress: return palette.accent
        case ProtocolConstants.planFailed: return palette.badgeDeletion
        default: return palette.textMuted
        }
    }
}

// MARK: - Active Subagents Tray

@MainActor
private struct ActiveSubagentsTelescopingTray: View {
    let items: [ActiveSubagentItem]
    let onInspect: (String) -> Void

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var expanded = false

    private var waitingCount: Int {
        items.filter(\.waitingApproval).count
    }

    private var firstTitle: String {
        guard let first = items.first(where: \.waitingApproval) ?? items.first else { return "" }
        let trimmed = first.title.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty { return trimmed }
        let childId = first.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        return childId.isEmpty ? first.id : childId
    }

    private var headerLabel: String {
        if waitingCount > 0 {
            if items.count == 1 {
                return skeinTr(locale, SkeinStr.subagent_tray_approval_single, firstTitle)
            }
            return skeinTr(locale, SkeinStr.subagent_tray_approval_many, items.count, waitingCount)
        }
        if items.count == 1 {
            return skeinTr(locale, SkeinStr.subagent_tray_running_single, firstTitle)
        }
        return skeinTr(locale, SkeinStr.subagent_tray_running_many, items.count, firstTitle)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                expanded.toggle()
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if waitingCount > 0 {
                        Image(systemName: "exclamationmark.circle.fill")
                            .font(.system(size: 13))
                            .foregroundStyle(palette.badgeWarning)
                    } else {
                        ProgressView()
                            .scaleEffect(0.65)
                            .tint(palette.colleague2)
                            .frame(width: 14, height: 14)
                    }
                    Text(headerLabel)
                        .font(.skein(size: 12.5, weight: .semibold))
                        .foregroundStyle(waitingCount > 0 ? palette.badgeWarning : palette.text)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    Image(systemName: "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .rotationEffect(.degrees(expanded ? 180 : 0))
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if expanded {
                VStack(spacing: SkeinWidgetTokens.space1) {
                    ForEach(items) { item in
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            if !item.harness.isEmpty {
                                BrandLogoView(brandId: resolveHarnessBrandId(item.harness), size: 15)
                            }
                            VStack(alignment: .leading, spacing: 1) {
                                Text(item.title)
                                    .font(.skein(size: 12.5, weight: .medium))
                                    .foregroundStyle(palette.text)
                                    .lineLimit(1)
                                if !item.activityDetail.isEmpty {
                                    Text(item.activityDetail)
                                        .font(.skein(size: 11))
                                        .foregroundStyle(palette.textMuted)
                                        .lineLimit(1)
                                }
                            }
                            Spacer(minLength: 4)
                            Button {
                                onInspect(item.childSessionId)
                            } label: {
                                Text(skeinTr(locale, item.waitingApproval ? SkeinStr.subagent_tray_action_review : SkeinStr.subagent_tray_action_inspect))
                                    .font(.skein(size: 11.5, weight: .semibold))
                                    .foregroundStyle(item.waitingApproval ? palette.badgeWarning : palette.accent)
                                    .padding(.horizontal, SkeinWidgetTokens.space2)
                                    .padding(.vertical, 7)
                                    .background((item.waitingApproval ? palette.badgeWarning : palette.accent).opacity(0.12))
                                    .clipShape(Capsule())
                                    .frame(minWidth: 44, minHeight: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .padding(.vertical, 4)
                    }
                }
                .padding(.bottom, SkeinWidgetTokens.space2)
            }
        }
        .background(palette.composerBg)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(waitingCount > 0 ? palette.badgeWarning.opacity(0.45) : palette.borderSubtle, lineWidth: 1)
        )
    }
}

// MARK: - Queued Turns Tray

@MainActor
private struct QueuedTurnsTelescopingTray: View {
    let session: Session
    let queuedTurns: [QueuedTurn]
    let isRunning: Bool
    let isHostSyncing: Bool

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var expanded = true

    var body: some View {
        let canSteer = session.capabilities.canSteer
        let supportsCancel = session.capabilities.supportsCancel

        VStack(alignment: .leading, spacing: 0) {
            Button {
                expanded.toggle()
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Image(systemName: "text.badge.plus")
                        .font(.system(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.statusInfo)
                    Text(skeinTr(locale, SkeinStr.queue_tray_title, queuedTurns.count))
                        .font(.skein(size: 12.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                    Spacer()
                    Image(systemName: "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .rotationEffect(.degrees(expanded ? 180 : 0))
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if expanded {
                VStack(spacing: SkeinWidgetTokens.space1) {
                    ForEach(queuedTurns) { item in
                        VStack(alignment: .leading, spacing: 6) {
                            HStack(alignment: .top, spacing: SkeinWidgetTokens.space2) {
                                Text(formatQueuedTurnPreview(item.prompt))
                                    .font(.skein(size: 12.5))
                                    .foregroundStyle(palette.text)
                                    .lineLimit(2)
                                Spacer(minLength: 4)
                                if item.interrupt {
                                    Text(skeinTr(locale, SkeinStr.queue_tray_interrupting_badge))
                                        .font(.skein(size: 10, weight: .semibold))
                                        .foregroundStyle(palette.badgeWarning)
                                        .padding(.horizontal, 6)
                                        .padding(.vertical, 2)
                                        .background(palette.badgeWarning.opacity(0.14))
                                        .clipShape(Capsule())
                                }
                            }

                            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                if !isRunning || canSteer {
                                    Button {
                                        promote(item, interrupt: false)
                                    } label: {
                                        Text(skeinTr(locale, SkeinStr.queue_tray_steer_now))
                                            .font(.skein(size: 11.5, weight: .semibold))
                                            .foregroundStyle(palette.accent)
                                            .padding(.horizontal, 10)
                                            .padding(.vertical, 7)
                                            .background(palette.accent.opacity(0.12))
                                            .clipShape(Capsule())
                                            .frame(minWidth: 44, minHeight: 44)
                                            .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                    .disabled(isHostSyncing)
                                }

                                if isRunning && supportsCancel {
                                    Button {
                                        promote(item, interrupt: true)
                                    } label: {
                                        Text(skeinTr(locale, SkeinStr.queue_tray_interrupt_now))
                                            .font(.skein(size: 11.5, weight: .medium))
                                            .foregroundStyle(palette.badgeWarning)
                                            .padding(.horizontal, 10)
                                            .padding(.vertical, 7)
                                            .background(palette.badgeWarning.opacity(0.12))
                                            .clipShape(Capsule())
                                            .frame(minWidth: 44, minHeight: 44)
                                            .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                    .disabled(isHostSyncing)
                                }

                                Spacer()

                                Button {
                                    remove(item)
                                } label: {
                                    Text(skeinTr(locale, SkeinStr.queue_tray_remove))
                                        .font(.skein(size: 11.5, weight: .medium))
                                        .foregroundStyle(palette.textMuted)
                                        .padding(.horizontal, 8)
                                        .frame(minWidth: 44, minHeight: 44)
                                        .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                .disabled(isHostSyncing)
                            }
                        }
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .padding(.vertical, 6)
                        .background(palette.surfaceInset.opacity(0.65))
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                        .padding(.horizontal, SkeinWidgetTokens.space2)
                    }
                }
                .padding(.bottom, SkeinWidgetTokens.space2)
            }
        }
        .background(palette.composerBg)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }

    private func promote(_ item: QueuedTurn, interrupt: Bool) {
        Task {
            do {
                _ = try await store.client.promoteQueuedTurn(
                    hostId: session.hostId,
                    sessionId: session.id,
                    queueId: item.queueId,
                    interrupt: interrupt
                )
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func remove(_ item: QueuedTurn) {
        Task {
            do {
                try await store.client.dequeueTurn(
                    hostId: session.hostId,
                    sessionId: session.id,
                    queueId: item.queueId
                )
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }
}

// MARK: - SessionErrorTrayCard / QuotaExhaustedCard

@MainActor
public struct SessionErrorTrayCard: View {
    public let payload: SessionErrorPayload
    public let onSwitchModel: () -> Void
    public let onDismiss: () -> Void

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    public init(
        payload: SessionErrorPayload,
        onSwitchModel: @escaping () -> Void,
        onDismiss: @escaping () -> Void
    ) {
        self.payload = payload
        self.onSwitchModel = onSwitchModel
        self.onDismiss = onDismiss
    }

    private var isQuota: Bool {
        isQuotaExhaustedRpcError(payload.error) || isQuotaExhaustedMessage(payload.error.message)
    }

    public var body: some View {
        let accentColor = isQuota ? palette.badgeWarning : palette.badgeDeletion
        let titleKey = isQuota ? SkeinStr.session_error_quota_title : SkeinStr.timeline_session_error_title
        let detail = SkeinErrorLocalizer.fromRpcError(payload.error).resolve(localeTag: locale)

        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            HStack(alignment: .top, spacing: SkeinWidgetTokens.space2) {
                Image(systemName: isQuota ? "gauge.with.dots.needle.100percent" : "exclamationmark.triangle.fill")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(accentColor)
                VStack(alignment: .leading, spacing: 2) {
                    Text(skeinTr(locale, titleKey))
                        .font(.skein(size: 13.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                    Text(detail)
                        .font(.skein(size: 12.5))
                        .foregroundStyle(palette.textMuted)
                        .textSelection(.enabled)
                        .lineLimit(4)
                }
                Spacer(minLength: 4)
            }

            HStack(spacing: SkeinWidgetTokens.space2) {
                Button(action: onSwitchModel) {
                    Text(skeinTr(locale, SkeinStr.session_error_switch_model_btn))
                        .font(.skein(size: 12.5, weight: .semibold))
                        .foregroundStyle(palette.primaryButtonColors.foreground)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(palette.primaryButtonColors.background)
                        .clipShape(Capsule())
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Button(action: onDismiss) {
                    Text(skeinTr(locale, SkeinStr.session_error_dismiss_btn))
                        .font(.skein(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(palette.surfaceInset)
                        .clipShape(Capsule())
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Spacer()
            }
        }
        .padding(SkeinWidgetTokens.space3)
        .background(palette.surface)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(accentColor.opacity(0.45), lineWidth: 1)
        )
    }
}

// MARK: - Inline Multi-Step Elicitation Question Card

@MainActor
public struct InlineQuestionTrayCard: View {
    public let session: Session
    public let approval: ApprovalRequest
    public let isHostSyncing: Bool

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var stepIndex = 0
    @State private var selectedByQuestion: [String: Set<String>] = [:]
    @State private var otherByQuestion: [String: String] = [:]
    @State private var submitting = false

    public init(session: Session, approval: ApprovalRequest, isHostSyncing: Bool) {
        self.session = session
        self.approval = approval
        self.isHostSyncing = isHostSyncing
    }

    private var questions: [ApprovalQuestionItem] {
        if !approval.questions.isEmpty { return approval.questions }
        return [
            ApprovalQuestionItem(
                id: "q_0",
                header: approval.title,
                question: approval.message.isEmpty ? approval.title : approval.message,
                allowOther: true
            )
        ]
    }

    private var currentQuestion: ApprovalQuestionItem {
        let clamped = min(max(stepIndex, 0), max(0, questions.count - 1))
        return questions[clamped]
    }

    private var currentQid: String {
        currentQuestion.id.isEmpty ? "q_\(stepIndex)" : currentQuestion.id
    }

    private func effectiveOtherText(for q: ApprovalQuestionItem, qid: String) -> String {
        if let typed = otherByQuestion[qid] {
            return typed
        }
        return q.options.isEmpty ? q.initialValue : ""
    }

    private var canAdvance: Bool {
        if currentQuestion.skippable { return true }
        let selected = selectedByQuestion[currentQid] ?? []
        let other = effectiveOtherText(for: currentQuestion, qid: currentQid)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return !selected.isEmpty || !other.isEmpty
    }

    public var body: some View {
        let q = currentQuestion
        let qid = currentQid
        let selectedIds = selectedByQuestion[qid] ?? []
        let isLast = stepIndex >= questions.count - 1

        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                Image(systemName: "questionmark.bubble.fill")
                    .font(.system(size: 14))
                    .foregroundStyle(palette.accent)
                Text(q.header.isEmpty ? skeinTr(locale, SkeinStr.question_tray_title) : q.header)
                    .font(.skein(size: 13, weight: .semibold))
                    .foregroundStyle(palette.text)
                if q.skippable {
                    Text(skeinTr(locale, SkeinStr.question_optional_badge))
                        .font(.skein(size: 10, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(palette.surfaceInset)
                        .clipShape(Capsule())
                }
                Spacer()
                if questions.count > 1 {
                    Text(skeinTr(locale, SkeinStr.question_step_counter, stepIndex + 1, questions.count))
                        .font(.skeinMono(size: 11))
                        .monospacedDigit()
                        .foregroundStyle(palette.textMuted)
                }
            }

            if !q.question.isEmpty {
                MarkdownRendererView(
                    markdown: q.question,
                    hostId: session.hostId,
                    projectId: session.projectId,
                    worktreeId: session.worktreeId,
                    fontSize: 13.5,
                    compact: true
                )
            }

            if q.multiSelect && !q.options.isEmpty {
                Text(skeinTr(locale, SkeinStr.question_multi_hint))
                    .font(.skein(size: 11))
                    .foregroundStyle(palette.textMuted)
            }

            if !q.options.isEmpty {
                VStack(spacing: 6) {
                    ForEach(q.options) { opt in
                        let isSelected = selectedIds.contains(opt.id)
                        Button {
                            var next = selectedIds
                            if q.multiSelect {
                                if isSelected { next.remove(opt.id) } else { next.insert(opt.id) }
                            } else {
                                next = [opt.id]
                            }
                            selectedByQuestion[qid] = next
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                Image(systemName: q.multiSelect
                                      ? (isSelected ? "checkmark.square.fill" : "square")
                                      : (isSelected ? "largecircle.fill.circle" : "circle"))
                                    .font(.system(size: 15))
                                    .foregroundStyle(isSelected ? palette.accent : palette.textMuted)
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(opt.label)
                                        .font(.skein(size: 13, weight: isSelected ? .semibold : .regular))
                                        .foregroundStyle(palette.text)
                                    if !opt.description.isEmpty {
                                        Text(opt.description)
                                            .font(.skein(size: 11.5))
                                            .foregroundStyle(palette.textMuted)
                                    }
                                }
                                Spacer(minLength: 0)
                            }
                            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                            .padding(.vertical, 8)
                            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                            .background(isSelected ? palette.accent.opacity(0.12) : palette.surfaceInset)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                    .strokeBorder(isSelected ? palette.accent : palette.borderSubtle, lineWidth: 1)
                            )
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
            }

            if q.allowOther || q.options.isEmpty {
                let binding = Binding<String>(
                    get: { effectiveOtherText(for: q, qid: qid) },
                    set: { otherByQuestion[qid] = $0 }
                )
                let placeholder = q.placeholder.isEmpty
                    ? skeinTr(locale, q.options.isEmpty ? SkeinStr.question_answer_placeholder : SkeinStr.question_other_placeholder)
                    : q.placeholder
                Group {
                    if q.isSecret {
                        SecureField(placeholder, text: binding)
                    } else if q.multiline {
                        TextField(placeholder, text: binding, axis: .vertical)
                            .lineLimit(2...5)
                    } else {
                        TextField(placeholder, text: binding)
                    }
                }
                .font(.skein(size: 13.5))
                .foregroundStyle(palette.text)
                .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                .padding(.vertical, 9)
                .frame(minHeight: 44)
                .background(palette.surfaceInset)
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                        .strokeBorder(palette.borderControl, lineWidth: 1)
                )
            }

            HStack(spacing: SkeinWidgetTokens.space2) {
                Button {
                    submit(cancelled: true)
                } label: {
                    Text(skeinTr(locale, SkeinStr.question_action_cancel))
                        .font(.skein(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(palette.surfaceInset)
                        .clipShape(Capsule())
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(submitting || isHostSyncing)

                Spacer()

                if stepIndex > 0 {
                    Button {
                        stepIndex -= 1
                    } label: {
                        Text(skeinTr(locale, SkeinStr.question_action_back))
                            .font(.skein(size: 12.5, weight: .medium))
                            .foregroundStyle(palette.text)
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .frame(minWidth: 44, minHeight: 44)
                            .background(palette.surfaceInset)
                            .clipShape(Capsule())
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }

                Button {
                    if isLast {
                        submit(cancelled: false)
                    } else {
                        stepIndex += 1
                    }
                } label: {
                    HStack(spacing: 4) {
                        if submitting { ProgressView().scaleEffect(0.7).tint(palette.primaryButtonColors.foreground) }
                        Text(skeinTr(locale, isLast ? SkeinStr.question_action_submit : SkeinStr.question_action_next))
                            .font(.skein(size: 12.5, weight: .semibold))
                    }
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .frame(minWidth: 44, minHeight: 44)
                    .background(canAdvance ? palette.primaryButtonColors.background : palette.borderControl.opacity(0.4))
                    .clipShape(Capsule())
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!canAdvance || submitting || isHostSyncing)
            }
        }
        .padding(SkeinWidgetTokens.space3)
        .background(palette.surface)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(palette.accent.opacity(0.4), lineWidth: 1)
        )
        .onChange(of: approval.approvalId) { _ in
            stepIndex = 0
            selectedByQuestion = [:]
            otherByQuestion = [:]
            submitting = false
        }
    }

    private func submit(cancelled: Bool) {
        guard !submitting else { return }
        submitting = true
        let answers: [QuestionAnswer] = cancelled ? [] : questions.enumerated().map { idx, q in
            let qid = q.id.isEmpty ? "q_\(idx)" : q.id
            let selected = selectedByQuestion[qid] ?? []
            let ordered = q.options.map(\.id).filter { selected.contains($0) }
            let other = (otherByQuestion[qid] ?? (q.options.isEmpty ? q.initialValue : ""))
                .trimmingCharacters(in: .whitespacesAndNewlines)
            return QuestionAnswer(questionId: qid, optionIds: ordered, other: other)
        }
        Task {
            do {
                try await store.client.respondQuestion(
                    hostId: session.hostId,
                    sessionId: session.id,
                    approvalId: approval.approvalId,
                    answers: answers,
                    cancelled: cancelled
                )
                store.advanceApprovalPeek(afterResolving: approval.approvalId)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
            submitting = false
        }
    }
}
