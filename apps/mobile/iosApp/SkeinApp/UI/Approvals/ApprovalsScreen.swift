import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

// MARK: - SkeinAppStore Helpers (Approvals Slice)

@MainActor
private final class InFlightQuestionGuard {
    static let shared = InFlightQuestionGuard()
    private var inFlightIds: Set<String> = []

    func begin(_ approvalId: String) -> Bool {
        inFlightIds.insert(approvalId).inserted
    }

    func end(_ approvalId: String) {
        inFlightIds.remove(approvalId)
    }
}

extension SkeinAppStore {
    func hostState(forSessionId sessionId: String) -> HostState? {
        guard let hostId = snapshot.sessions[sessionId]?.hostId, !hostId.isEmpty else {
            return nil
        }
        return snapshot.hosts.first(where: { $0.host.id == hostId })
    }

    func isHostSyncing(forSessionId sessionId: String) -> Bool {
        hostState(forSessionId: sessionId)?.phase == ProtocolConstants.phaseSyncingSeq
    }

    var syncingHostStates: [HostState] {
        snapshot.hosts.filter { $0.phase == ProtocolConstants.phaseSyncingSeq }
    }

    var isAnyHostSyncing: Bool {
        !syncingHostStates.isEmpty
    }

    func syncProgressLabelArg(for hostState: HostState?) -> String {
        guard let hs = hostState else { return "" }
        if let pct = hs.syncProgressPercent {
            return "\(pct)%"
        }
        if let live = syncProgressByHost[hs.host.id],
           let pct = calculateSyncProgressPercent(localSeq: live.replayed, targetSeq: live.target) {
            return "\(pct)%"
        }
        return ""
    }

    func syncProgressFraction(for hostState: HostState?) -> Double? {
        guard let hs = hostState else { return nil }
        if let f = hs.syncProgressFraction { return f }
        if let live = syncProgressByHost[hs.host.id], live.target > 0 {
            return min(max(Double(live.replayed) / Double(live.target), 0.0), 1.0)
        }
        return nil
    }

    func respondQuestion(approval: ApprovalRequest, answers: [QuestionAnswer], cancelled: Bool) {
        Task { @MainActor in
            await submitQuestionResponse(approval: approval, answers: answers, cancelled: cancelled)
        }
    }

    func submitQuestionResponse(approval: ApprovalRequest, answers: [QuestionAnswer], cancelled: Bool) async {
        guard let hostId = snapshot.sessions[approval.sessionId]?.hostId, !hostId.isEmpty else { return }
        guard InFlightQuestionGuard.shared.begin(approval.approvalId) else { return }
        defer { InFlightQuestionGuard.shared.end(approval.approvalId) }
        do {
            try await client.respondQuestion(
                hostId: hostId,
                sessionId: approval.sessionId,
                approvalId: approval.approvalId,
                answers: answers,
                cancelled: cancelled
            )
            advanceApprovalPeek(afterResolving: approval.approvalId)
        } catch {
            showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
        }
    }

    func submitApprovalDecision(approval: ApprovalRequest, decision: String, note: String = "") async {
        guard let hostId = snapshot.sessions[approval.sessionId]?.hostId, !hostId.isEmpty else { return }
        guard InFlightQuestionGuard.shared.begin(approval.approvalId) else { return }
        defer { InFlightQuestionGuard.shared.end(approval.approvalId) }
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

// MARK: - Approval Formatting & Classification Helpers

func resolveApprovalReasonStringKey(_ reasonCode: String) -> String? {
    switch reasonCode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "exec_outside_sandbox":
        return SkeinStr.approvals_reason_exec_outside_sandbox
    case "peer_wake", "peer_wake_approval":
        return SkeinStr.approval_reason_peer_wake
    case "peer_spawn", "peer_spawn_approval":
        return SkeinStr.approval_reason_peer_spawn
    default:
        return nil
    }
}

func resolveApprovalBoundary(_ approval: ApprovalRequest) -> String {
    let explicit = approval.boundary.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if !explicit.isEmpty {
        return explicit
    }
    if approval.isQuestion {
        return ProtocolConstants.boundaryQuestion
    }
    let reason = approval.reasonCode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if reason.contains("peer_wake") {
        return ProtocolConstants.boundaryPeerWake
    }
    if reason.contains("peer_spawn") {
        return ProtocolConstants.boundaryPeerSpawn
    }
    let cmd = approval.command.lowercased()
    if cmd.contains("git reset --hard") || cmd.contains("git push --force") || cmd.contains("git clean -fd") {
        return ProtocolConstants.boundaryDestructiveGit
    }
    switch approval.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case ProtocolConstants.approvalNetwork:
        return ProtocolConstants.boundaryNetwork
    case ProtocolConstants.approvalFileEdit:
        let path = approval.filePath.lowercased()
        if path.contains(".env") || path.contains("id_rsa") || path.contains("secret") || path.contains("keychain") {
            return ProtocolConstants.boundarySecrets
        }
        return ProtocolConstants.boundaryWorkspaceWrite
    case ProtocolConstants.approvalMcp:
        return ProtocolConstants.boundaryNetwork
    default:
        if reason == "exec_outside_sandbox" {
            return ProtocolConstants.boundaryOutsideWorkspace
        }
        return ProtocolConstants.boundaryCommand
    }
}

func formatElapsedCompactMs(_ elapsedMs: Int64, locale: String) -> String {
    let clamped = max(Int64(0), elapsedMs)
    let totalSeconds = clamped / 1000
    if totalSeconds < 60 {
        return skeinTr(locale, SkeinStr.elapsed_seconds, max(1, totalSeconds))
    }
    let totalMinutes = totalSeconds / 60
    if totalMinutes < 60 {
        return skeinTr(locale, SkeinStr.elapsed_minutes, totalMinutes)
    }
    let totalHours = totalMinutes / 60
    if totalHours < 24 {
        return skeinTr(locale, SkeinStr.elapsed_hours, totalHours)
    }
    let days = totalHours / 24
    return skeinTr(locale, SkeinStr.elapsed_days, days)
}

// MARK: - ApprovalsScreen (Global Pending Approvals)

@MainActor
public struct ApprovalsScreen: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init() {}

    public var body: some View {
        let approvals = store.pendingApprovals
        let syncingHost = store.syncingHostStates.first

        ScrollView {
            LazyVStack(spacing: SkeinWidgetTokens.space3) {
                if let syncingHost {
                    syncingBanner(for: syncingHost)
                }

                if approvals.isEmpty {
                    emptyState
                } else {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        Text(skeinTr(locale, SkeinStr.approvals_title))
                            .font(.skein(size: 13, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .textCase(.uppercase)
                        Spacer()
                        Text("\(approvals.count)")
                            .font(.skeinMono(size: 12, weight: .semibold))
                            .foregroundStyle(palette.badgeWarning)
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, 2)
                            .background(palette.badgeWarning.opacity(0.16), in: Capsule())
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space1)

                    ForEach(approvals) { approval in
                        ApprovalCardView(approval: approval, compact: false)
                    }
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
        }
        .background(palette.background.ignoresSafeArea())
        .navigationTitle(skeinTr(locale, SkeinStr.nav_approvals))
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Text("\(approvals.count)")
                    .font(.skeinMono(size: 12, weight: .semibold))
                    .foregroundStyle(approvals.isEmpty ? palette.badgeSuccess : palette.badgeWarning)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .padding(.vertical, 3)
                    .background(
                        (approvals.isEmpty ? palette.badgeSuccess : palette.badgeWarning).opacity(0.15),
                        in: Capsule()
                    )
            }
        }
    }

    @ViewBuilder
    private func syncingBanner(for hostState: HostState) -> some View {
        let labelArg = store.syncProgressLabelArg(for: hostState)
        let fraction = store.syncProgressFraction(for: hostState)

        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Image(systemName: "arrow.triangle.2.circlepath")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(palette.badgeWarning)
                Text(skeinTr(locale, SkeinStr.approvals_syncing_lockout, labelArg))
                    .font(.skein(size: 13, weight: .medium))
                    .foregroundStyle(palette.badgeWarning)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let fraction {
                ProgressView(value: fraction)
                    .tint(palette.badgeWarning)
            } else {
                ProgressView()
                    .tint(palette.badgeWarning)
            }
        }
        .padding(SkeinWidgetTokens.space3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(palette.badgeWarning.opacity(0.14), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(palette.badgeWarning.opacity(0.35), lineWidth: 0.75)
        )
    }

    private var emptyState: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            SkeinMascotView(pose: .empty, size: 72)
            Text(skeinTr(locale, SkeinStr.approvals_empty_title))
                .font(.skein(size: 17, weight: .semibold))
                .foregroundStyle(palette.text)
            Text(skeinTr(locale, SkeinStr.approvals_empty_body))
                .font(.skein(size: 14))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
        }
        .padding(.vertical, SkeinWidgetTokens.space6 * 1.5)
        .padding(.horizontal, SkeinWidgetTokens.space5)
        .frame(maxWidth: .infinity)
    }
}

// MARK: - ApprovalCardView (Reusable Standard Approval & Question Card)

@MainActor
public struct ApprovalCardView: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public let approval: ApprovalRequest
    public let compact: Bool

    @State private var detailsExpanded: Bool = true
    @State private var submittingApprovalId: String? = nil

    public init(approval: ApprovalRequest, compact: Bool = false) {
        self.approval = approval
        self.compact = compact
    }

    private var isSubmitting: Bool {
        submittingApprovalId == approval.approvalId
    }

    private var isActionDisabled: Bool {
        lockedForSync || isSubmitting
    }

    private var session: Session? {
        store.snapshot.sessions[approval.sessionId]
    }

    private var sessionTitle: String {
        let raw = session?.title.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return raw.isEmpty ? approval.sessionId : raw
    }

    private var owningHostState: HostState? {
        store.hostState(forSessionId: approval.sessionId)
    }

    private var lockedForSync: Bool {
        owningHostState?.phase == ProtocolConstants.phaseSyncingSeq
    }

    private var boundaryStyle: SkeinRiskBoundaryStyle {
        palette.riskBoundaryStyle(for: resolveApprovalBoundary(approval))
    }

    private var kindLabel: String {
        switch approval.kind {
        case ProtocolConstants.approvalFileEdit:
            return skeinTr(locale, SkeinStr.approvals_kind_file_edit)
        case ProtocolConstants.approvalNetwork:
            return skeinTr(locale, SkeinStr.approvals_kind_network)
        case ProtocolConstants.approvalMcp:
            return skeinTr(locale, SkeinStr.approvals_kind_mcp)
        default:
            return skeinTr(locale, SkeinStr.approvals_kind_command)
        }
    }

    private var reasonDisplay: String {
        if let key = resolveApprovalReasonStringKey(approval.reasonCode) {
            return skeinTr(locale, key)
        }
        return approval.reasonCode
    }

    private var hasMetadata: Bool {
        !approval.cwd.isEmpty || !approval.filePath.isEmpty || !approval.reasonCode.isEmpty
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: compact ? SkeinWidgetTokens.space2 : SkeinWidgetTokens.space3) {
            if !compact {
                headerBadgesAndSessionLink
            } else {
                compactBoundaryRow
            }

            if lockedForSync {
                inlineSyncLockout
            }

            if approval.isQuestion {
                QuestionElicitationCardView(
                    approval: approval,
                    lockedForSync: lockedForSync,
                    isSubmitting: isSubmitting,
                    onSubmit: { answers in
                        submitQuestion(answers: answers, cancelled: false)
                    },
                    onCancel: {
                        submitQuestion(answers: [], cancelled: true)
                    }
                )
            } else {
                standardApprovalBody
            }
        }
        .padding(compact ? SkeinWidgetTokens.space3 : SkeinWidgetTokens.space4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                .strokeBorder(boundaryStyle.color.opacity(compact ? 0.28 : 0.22), lineWidth: 0.75)
        )
        .onAppear {
            if compact {
                detailsExpanded = hasMetadata || !approval.patch.isEmpty
            }
        }
    }

    private var headerBadgesAndSessionLink: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                riskBadgePill
                Text(kindLabel)
                    .font(.skein(size: 11, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .padding(.vertical, 3)
                    .background(palette.surfaceInset, in: Capsule())

                if approval.autoApproved {
                    Text(skeinTr(locale, SkeinStr.approval_auto_approved_badge))
                        .font(.skein(size: 11, weight: .semibold))
                        .foregroundStyle(palette.badgeSuccess)
                        .padding(.horizontal, SkeinWidgetTokens.space2)
                        .padding(.vertical, 3)
                        .background(palette.badgeSuccess.opacity(0.14), in: Capsule())
                }

                Spacer(minLength: 4)

                waitingElapsedBadge
            }

            Button {
                store.openThread(approval.sessionId)
            } label: {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Text(sessionTitle)
                        .font(.skein(size: 15, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                    Spacer()
                    Image(systemName: "chevron.right")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("\(skeinTr(locale, SkeinStr.approval_peek_open_session)): \(sessionTitle)")
        }
    }

    private var compactBoundaryRow: some View {
        HStack(spacing: SkeinWidgetTokens.space2) {
            riskBadgePill
            Text(kindLabel)
                .font(.skein(size: 11, weight: .medium))
                .foregroundStyle(palette.textMuted)
                .padding(.horizontal, SkeinWidgetTokens.space2)
                .padding(.vertical, 3)
                .background(palette.surfaceInset, in: Capsule())
            Spacer()
            if hasMetadata {
                Button {
                    withAnimation(SkeinMotion.micro(reduceMotion: reduceMotion)) {
                        detailsExpanded.toggle()
                    }
                } label: {
                    Text(skeinTr(locale, detailsExpanded ? SkeinStr.approval_details_hide : SkeinStr.approval_details_show))
                        .font(.skein(size: 12, weight: .medium))
                        .foregroundStyle(palette.accent)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
    }

    private var riskBadgePill: some View {
        HStack(spacing: 4) {
            Image(systemName: boundaryStyle.symbolName)
                .font(.system(size: 11, weight: .semibold))
            Text(skeinTr(locale, boundaryStyle.titleKey))
                .font(.skein(size: 11, weight: .semibold))
                .lineLimit(1)
        }
        .foregroundStyle(boundaryStyle.color)
        .padding(.horizontal, SkeinWidgetTokens.space2)
        .padding(.vertical, 3)
        .background(boundaryStyle.color.opacity(0.14), in: Capsule())
    }

    @ViewBuilder
    private var waitingElapsedBadge: some View {
        if let createdMs = parseIsoTimestampMs(approval.createdAt) {
            TimelineView(.periodic(from: .now, by: 5)) { context in
                let nowMs = Int64(context.date.timeIntervalSince1970 * 1000)
                let compactAge = formatElapsedCompactMs(nowMs - createdMs, locale: locale)
                Text(skeinTr(locale, SkeinStr.approval_waiting_elapsed, compactAge))
                    .font(.skeinMono(size: 11, weight: .medium))
                    .foregroundStyle(palette.textMuted)
            }
        }
    }

    private var inlineSyncLockout: some View {
        let arg = store.syncProgressLabelArg(for: owningHostState)
        let fraction = store.syncProgressFraction(for: owningHostState)
        return VStack(alignment: .leading, spacing: 6) {
            Text(skeinTr(locale, SkeinStr.approvals_syncing_lockout, arg))
                .font(.skein(size: 12, weight: .medium))
                .foregroundStyle(palette.badgeWarning)
            if let fraction {
                ProgressView(value: fraction)
                    .tint(palette.badgeWarning)
            } else {
                ProgressView()
                    .tint(palette.badgeWarning)
            }
        }
        .padding(SkeinWidgetTokens.space2)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(palette.badgeWarning.opacity(0.12), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
    }

    private var standardApprovalBody: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceSnug) {
            if !approval.title.isEmpty {
                Text(approval.title)
                    .font(.skein(size: 14, weight: .semibold))
                    .foregroundStyle(palette.text)
            }
            if !approval.message.isEmpty {
                Text(approval.message)
                    .font(.skein(size: 13))
                    .foregroundStyle(palette.textMuted)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if !approval.command.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    Text(approval.command)
                        .font(.skeinMono(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.text)
                        .textSelection(.enabled)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                        .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
                )
            }

            if hasMetadata && detailsExpanded {
                VStack(alignment: .leading, spacing: 4) {
                    if !approval.cwd.isEmpty {
                        Text(skeinTr(locale, SkeinStr.approvals_cwd_label, approval.cwd))
                            .font(.skeinMono(size: 11.5))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(2)
                    }
                    if !approval.filePath.isEmpty {
                        Text(skeinTr(locale, SkeinStr.approvals_file_label, approval.filePath))
                            .font(.skeinMono(size: 11.5))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(2)
                    }
                    if !approval.reasonCode.isEmpty {
                        Text(skeinTr(locale, SkeinStr.approvals_reason_label, reasonDisplay))
                            .font(.skeinMono(size: 11.5))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(2)
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            }

            if !approval.patch.isEmpty && detailsExpanded {
                ScrollView(.horizontal, showsIndicators: false) {
                    VStack(alignment: .leading, spacing: 1) {
                        let lines = approval.patch.components(separatedBy: "\n")
                        ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                            Text(line.isEmpty ? " " : line)
                                .font(.skeinMono(size: 11.5))
                                .foregroundStyle(diffLineColor(line))
                        }
                    }
                    .textSelection(.enabled)
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.space2)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                        .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
                )
            }

            actionButtons
        }
    }

    private func diffLineColor(_ line: String) -> Color {
        if line.hasPrefix("+") && !line.hasPrefix("+++") { return palette.badgeAddition }
        if line.hasPrefix("-") && !line.hasPrefix("---") { return palette.badgeDeletion }
        if line.hasPrefix("@@") { return palette.statusInfo }
        return palette.text
    }

    private var actionButtons: some View {
        let primary = palette.primaryButtonColors
        let secondary = palette.secondaryButtonColors
        return VStack(spacing: SkeinWidgetTokens.space2) {
            Button {
                submitDecision(ProtocolConstants.decisionApproveOnce)
            } label: {
                Text(skeinTr(locale, SkeinStr.approvals_approve_once))
                    .font(.skein(size: 14, weight: .semibold))
                    .foregroundStyle(primary.foreground)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(isActionDisabled)
            .opacity(isActionDisabled ? 0.45 : 1.0)

            HStack(spacing: SkeinWidgetTokens.space2) {
                Button {
                    submitDecision(ProtocolConstants.decisionApproveSession)
                } label: {
                    Text(skeinTr(locale, SkeinStr.approvals_approve_session))
                        .font(.skein(size: 13.5, weight: .semibold))
                        .foregroundStyle(secondary.foreground)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(secondary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                .strokeBorder(palette.borderControl, lineWidth: 0.75)
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(isActionDisabled)
                .opacity(isActionDisabled ? 0.45 : 1.0)

                Button {
                    submitDecision(ProtocolConstants.decisionDeny)
                } label: {
                    Text(skeinTr(locale, SkeinStr.approvals_deny))
                        .font(.skein(size: 13.5, weight: .semibold))
                        .foregroundStyle(palette.badgeDeletion)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(palette.badgeDeletion.opacity(0.14), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(isActionDisabled)
                .opacity(isActionDisabled ? 0.45 : 1.0)
            }
        }
    }

    private func submitDecision(_ decision: String) {
        guard !isActionDisabled else { return }
        triggerDecisionHaptic()
        let targetId = approval.approvalId
        submittingApprovalId = targetId
        Task { @MainActor in
            await store.submitApprovalDecision(approval: approval, decision: decision)
            if submittingApprovalId == targetId {
                submittingApprovalId = nil
            }
        }
    }

    private func submitQuestion(answers: [QuestionAnswer], cancelled: Bool) {
        guard !isActionDisabled else { return }
        let targetId = approval.approvalId
        submittingApprovalId = targetId
        Task { @MainActor in
            await store.submitQuestionResponse(approval: approval, answers: answers, cancelled: cancelled)
            if submittingApprovalId == targetId {
                submittingApprovalId = nil
            }
        }
    }

    private func triggerDecisionHaptic() {
        #if canImport(UIKit)
        UIImpactFeedbackGenerator(style: .medium).impactOccurred()
        #endif
    }
}

// MARK: - Multi-Question Elicitation Card

@MainActor
struct QuestionElicitationCardView: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let approval: ApprovalRequest
    let lockedForSync: Bool
    var isSubmitting: Bool = false
    let onSubmit: ([QuestionAnswer]) -> Void
    let onCancel: () -> Void

    @State private var stepIndex: Int = 0
    @State private var selectedOptionIdsByQuestion: [String: Set<String>] = [:]
    @State private var otherTextByQuestion: [String: String] = [:]

    private var isDisabled: Bool {
        lockedForSync || isSubmitting
    }

    private var questions: [ApprovalQuestionItem] {
        approval.questions
    }

    private var safeIndex: Int {
        guard !questions.isEmpty else { return 0 }
        return min(max(stepIndex, 0), questions.count - 1)
    }

    private var currentQuestion: ApprovalQuestionItem? {
        guard !questions.isEmpty else { return nil }
        return questions[safeIndex]
    }

    private var isLastStep: Bool {
        safeIndex >= max(0, questions.count - 1)
    }

    private func isQuestionAnswered(_ q: ApprovalQuestionItem) -> Bool {
        let selected = selectedOptionIdsByQuestion[q.id] ?? []
        let other = (otherTextByQuestion[q.id] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return q.skippable || !selected.isEmpty || !other.isEmpty
    }

    private var canAdvanceCurrent: Bool {
        guard let q = currentQuestion else { return false }
        return isQuestionAnswered(q)
    }

    private var canSubmitAll: Bool {
        !questions.isEmpty && questions.allSatisfy(isQuestionAnswered(_:))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
            if let q = currentQuestion {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Text(skeinTr(locale, SkeinStr.question_tray_title))
                        .font(.skein(size: 13, weight: .semibold))
                        .foregroundStyle(palette.accent)
                    if questions.count > 1 {
                        Text(skeinTr(locale, SkeinStr.question_step_counter, safeIndex + 1, questions.count))
                            .font(.skeinMono(size: 11.5, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                    }
                    Spacer()
                    if q.skippable {
                        Text(skeinTr(locale, SkeinStr.question_optional_badge))
                            .font(.skein(size: 11, weight: .medium))
                            .foregroundStyle(palette.textMuted)
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, 2)
                            .background(palette.surfaceInset, in: Capsule())
                    }
                }

                if !q.header.isEmpty {
                    Text(q.header)
                        .font(.skein(size: 12, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                }

                Text(q.question)
                    .font(.skein(size: 14.5, weight: .medium))
                    .foregroundStyle(palette.text)
                    .fixedSize(horizontal: false, vertical: true)

                if q.multiSelect && !q.options.isEmpty {
                    Text(skeinTr(locale, SkeinStr.question_multi_hint))
                        .font(.skein(size: 12))
                        .foregroundStyle(palette.textMuted)
                }

                if !q.options.isEmpty {
                    VStack(spacing: SkeinWidgetTokens.space2) {
                        ForEach(q.options) { option in
                            let selected = (selectedOptionIdsByQuestion[q.id] ?? []).contains(option.id)
                            Button {
                                toggleOption(question: q, optionId: option.id)
                            } label: {
                                HStack(alignment: .top, spacing: SkeinWidgetTokens.spaceSnug) {
                                    Image(systemName: optionIconName(multi: q.multiSelect, selected: selected))
                                        .font(.system(size: 17, weight: .medium))
                                        .foregroundStyle(selected ? palette.accent : palette.textMuted)
                                        .padding(.top, 1)
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(option.label)
                                            .font(.skein(size: 14, weight: selected ? .semibold : .medium))
                                            .foregroundStyle(palette.text)
                                        if !option.description.isEmpty {
                                            Text(option.description)
                                                .font(.skein(size: 12))
                                                .foregroundStyle(palette.textMuted)
                                        }
                                    }
                                    Spacer()
                                }
                                .padding(.horizontal, SkeinWidgetTokens.space3)
                                .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                                .background(
                                    selected ? palette.accent.opacity(0.14) : palette.surfaceInset,
                                    in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                )
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                        .strokeBorder(selected ? palette.accent : palette.borderControl, lineWidth: selected ? 1.2 : 0.75)
                                )
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .disabled(isDisabled)
                        }
                    }
                }

                if q.allowOther || q.options.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        if !q.options.isEmpty {
                            Text(skeinTr(locale, SkeinStr.question_other_label))
                                .font(.skein(size: 12, weight: .medium))
                                .foregroundStyle(palette.textMuted)
                        }
                        let binding = Binding<String>(
                            get: { otherTextByQuestion[q.id] ?? q.initialValue },
                            set: { otherTextByQuestion[q.id] = $0 }
                        )
                        let placeholder = q.placeholder.isEmpty
                            ? skeinTr(locale, q.options.isEmpty ? SkeinStr.question_answer_placeholder : SkeinStr.question_other_placeholder)
                            : q.placeholder
                        Group {
                            if q.isSecret {
                                SecureField(placeholder, text: binding)
                            } else if q.multiline {
                                TextField(placeholder, text: binding, axis: .vertical)
                                    .lineLimit(3...6)
                            } else {
                                TextField(placeholder, text: binding)
                            }
                        }
                        .font(.skein(size: 14))
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                        .frame(minHeight: 44)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                .strokeBorder(palette.borderControl, lineWidth: 0.75)
                        )
                        .disabled(isDisabled)
                    }
                }

                HStack(spacing: SkeinWidgetTokens.space2) {
                    if safeIndex > 0 {
                        Button {
                            stepIndex = max(0, safeIndex - 1)
                        } label: {
                            Text(skeinTr(locale, SkeinStr.question_action_back))
                                .font(.skein(size: 13.5, weight: .medium))
                                .foregroundStyle(palette.text)
                                .padding(.horizontal, SkeinWidgetTokens.space3)
                                .frame(minWidth: 44, minHeight: 44)
                                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isDisabled)
                    } else {
                        Button(action: onCancel) {
                            Text(skeinTr(locale, SkeinStr.question_action_cancel))
                                .font(.skein(size: 13.5, weight: .medium))
                                .foregroundStyle(palette.textMuted)
                                .padding(.horizontal, SkeinWidgetTokens.space3)
                                .frame(minWidth: 44, minHeight: 44)
                                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isDisabled)
                        .opacity(isDisabled ? 0.45 : 1.0)
                    }

                    Spacer()

                    let primary = palette.primaryButtonColors
                    if isLastStep {
                        Button {
                            onSubmit(buildAnswers())
                        } label: {
                            Text(skeinTr(locale, SkeinStr.question_action_submit))
                                .font(.skein(size: 14, weight: .semibold))
                                .foregroundStyle(primary.foreground)
                                .padding(.horizontal, SkeinWidgetTokens.space4)
                                .frame(minWidth: 44, minHeight: 44)
                                .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isDisabled || !canSubmitAll)
                        .opacity((isDisabled || !canSubmitAll) ? 0.45 : 1.0)
                    } else {
                        Button {
                            stepIndex = min(questions.count - 1, safeIndex + 1)
                        } label: {
                            Text(skeinTr(locale, SkeinStr.question_action_next))
                                .font(.skein(size: 14, weight: .semibold))
                                .foregroundStyle(primary.foreground)
                                .padding(.horizontal, SkeinWidgetTokens.space4)
                                .frame(minWidth: 44, minHeight: 44)
                                .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isDisabled || !canAdvanceCurrent)
                        .opacity((isDisabled || !canAdvanceCurrent) ? 0.45 : 1.0)
                    }
                }
            }
        }
    }

    private func optionIconName(multi: Bool, selected: Bool) -> String {
        if multi {
            return selected ? "checkmark.square.fill" : "square"
        }
        return selected ? "largecircle.fill.circle" : "circle"
    }

    private func toggleOption(question: ApprovalQuestionItem, optionId: String) {
        var set = selectedOptionIdsByQuestion[question.id] ?? []
        if question.multiSelect {
            if set.contains(optionId) {
                set.remove(optionId)
            } else {
                set.insert(optionId)
            }
        } else {
            set = set.contains(optionId) ? [] : [optionId]
        }
        selectedOptionIdsByQuestion[question.id] = set
    }

    private func buildAnswers() -> [QuestionAnswer] {
        questions.map { q in
            let ids = Array(selectedOptionIdsByQuestion[q.id] ?? []).sorted()
            let other = (otherTextByQuestion[q.id] ?? q.initialValue).trimmingCharacters(in: .whitespacesAndNewlines)
            return QuestionAnswer(questionId: q.id, optionIds: ids, other: other)
        }
    }
}
