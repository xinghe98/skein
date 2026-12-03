import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

public struct ApprovalSheet: View {
    @Environment(\.skeinTheme) private var theme
    let store: MobileClientStore
    let focusApprovalID: String?

    public init(store: MobileClientStore, focusApprovalID: String? = nil) {
        self.store = store
        self.focusApprovalID = focusApprovalID
    }

    private var lang: SkeinLanguagePreference {
        store.languagePreference
    }

    private var approvals: [ApprovalRequest] {
        let all = store.allApprovals
        guard let focusApprovalID else { return all }
        let focused = all.filter { $0.approvalID == focusApprovalID }
        let rest = all.filter { $0.approvalID != focusApprovalID }
        return focused + rest
    }

    public var body: some View {
        ScrollView {
            LazyVStack(spacing: 12) {
                if let banner = store.bannerErrorMessage {
                    Text(banner)
                        .font(.footnote)
                        .foregroundStyle(theme.badgeWarning)
                        .padding(12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .skeinCard(background: theme.surface, border: theme.badgeWarning)
                }

                if approvals.isEmpty {
                    emptyCard
                } else {
                    ForEach(approvals) { approval in
                        ApprovalRequestCard(
                            approval: approval,
                            session: store.snapshot.sessions[approval.sessionID],
                            hostState: store.hostForSession(approval.sessionID),
                            isSyncingLocked: store.isSessionSyncing(approval.sessionID),
                            preference: lang,
                            onDecide: { decision in
                                triggerHaptic(for: decision)
                                Task {
                                    await store.respondApproval(approval, decision: decision)
                                }
                            }
                        )
                    }
                }
            }
            .padding(16)
        }
        .background(theme.background.ignoresSafeArea())
        .navigationTitle(L10n.string(.approvalsTitle, preference: lang))
        .toolbarBackground(theme.headerBg, for: .navigationBar)
        .refreshable {
            await store.refreshSnapshot()
        }
    }

    private var emptyCard: some View {
        VStack(spacing: 10) {
            Image(systemName: "checkmark.shield")
                .font(.system(size: 32))
                .foregroundStyle(theme.badgeSuccess)
            Text(L10n.string(.approvalsEmptyTitle, preference: lang))
                .font(.headline)
                .foregroundStyle(theme.text)
            Text(L10n.string(.approvalsEmptyBody, preference: lang))
                .font(.subheadline)
                .foregroundStyle(theme.textMuted)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(24)
        .skeinCard()
    }

    private func triggerHaptic(for decision: ApprovalDecision) {
        #if canImport(UIKit)
        let style: UIImpactFeedbackGenerator.FeedbackStyle = (decision == .deny) ? .heavy : .medium
        let generator = UIImpactFeedbackGenerator(style: style)
        generator.prepare()
        generator.impactOccurred()
        #endif
    }
}

private struct ApprovalRequestCard: View {
    @Environment(\.skeinTheme) private var theme
    let approval: ApprovalRequest
    let session: Session?
    let hostState: HostState?
    let isSyncingLocked: Bool
    let preference: SkeinLanguagePreference
    let onDecide: (ApprovalDecision) -> Void

    private var effectiveOptions: [ApprovalDecision] {
        approval.options.isEmpty ? [.approveOnce, .approveSession, .deny] : approval.options
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Text(L10n.approvalKindLabel(approval.kind, preference: preference))
                    .font(.caption2.weight(.semibold))
                    .lineLimit(1)
                    .foregroundStyle(theme.badgeWarning)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .skeinPill(fill: theme.surfaceInset, stroke: theme.badgeWarning.opacity(0.35))

                if let reason = approval.reasonCode, !reason.isEmpty {
                    Text(reason)
                        .font(SkeinTypography.monoCaption2)
                        .foregroundStyle(theme.textMuted)
                        .lineLimit(1)
                }

                Spacer(minLength: 4)

                if let hostState {
                    Text(hostState.host.name)
                        .font(SkeinTypography.monoCaption2)
                        .foregroundStyle(theme.textMuted)
                        .lineLimit(1)
                }
            }

            if let session {
                Text(session.title)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(theme.text)
                    .lineLimit(2)
            }

            if isSyncingLocked {
                HStack(spacing: 8) {
                    ProgressView()
                        .controlSize(.small)
                        .tint(theme.badgeWarning)
                    Text(L10n.string(.approvalSyncingLocked, preference: preference))
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(theme.badgeWarning)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .skeinCard(
                    background: theme.surfaceInset,
                    border: theme.badgeWarning,
                    cornerRadius: theme.cornerRadius
                )
            }

            if let command = approval.command, !command.isEmpty {
                monospaceCodePreview(
                    label: approval.cwd ?? L10n.string(.approvalDefaultShellLabel, preference: preference),
                    content: command,
                    isDiff: false
                )
            }

            if let filePath = approval.filePath, !filePath.isEmpty {
                let hasPatch = !(approval.patch?.isEmpty ?? true)
                monospaceCodePreview(
                    label: filePath,
                    content: approval.patch ?? filePath,
                    isDiff: hasPatch
                )
            }

            HStack(spacing: 8) {
                if effectiveOptions.contains(.approveOnce) {
                    Button {
                        onDecide(.approveOnce)
                    } label: {
                        Text(L10n.string(.approvalApprove, preference: preference))
                            .font(.caption.weight(.semibold))
                            .lineLimit(1)
                            .minimumScaleFactor(0.85)
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(
                        SkeinPrimaryButtonStyle(
                            fill: theme.badgeSuccess,
                            foreground: theme.accentText,
                            minHeight: 44,
                            horizontalPadding: 8
                        )
                    )
                    .disabled(isSyncingLocked)
                }

                if effectiveOptions.contains(.approveSession) {
                    Button {
                        onDecide(.approveSession)
                    } label: {
                        Text(L10n.string(.approvalAlways, preference: preference))
                            .font(.caption.weight(.semibold))
                            .lineLimit(1)
                            .minimumScaleFactor(0.85)
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(
                        SkeinSecondaryButtonStyle(
                            foreground: theme.text,
                            borderColor: theme.borderControl,
                            minHeight: 44,
                            horizontalPadding: 8
                        )
                    )
                    .disabled(isSyncingLocked)
                }

                if effectiveOptions.contains(.deny) {
                    Button(role: .destructive) {
                        onDecide(.deny)
                    } label: {
                        Text(L10n.string(.approvalDeny, preference: preference))
                            .font(.caption.weight(.semibold))
                            .lineLimit(1)
                            .minimumScaleFactor(0.85)
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(
                        SkeinSecondaryButtonStyle(
                            foreground: theme.badgeDeletion,
                            borderColor: theme.badgeDeletion.opacity(0.7),
                            minHeight: 44,
                            horizontalPadding: 8
                        )
                    )
                    .disabled(isSyncingLocked)
                }
            }
        }
        .padding(14)
        .skeinCard(border: isSyncingLocked ? theme.borderSubtle : theme.badgeWarning.opacity(0.65))
    }

    private func monospaceCodePreview(label: String, content: String, isDiff: Bool) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label)
                .font(SkeinTypography.monoCaption2)
                .foregroundStyle(theme.textMuted)
                .lineLimit(1)
                .truncationMode(.middle)

            ScrollView(.horizontal, showsIndicators: true) {
                if isDiff {
                    VStack(alignment: .leading, spacing: 2) {
                        let lines = content.components(separatedBy: .newlines)
                        ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                            Text(line.isEmpty ? " " : line)
                                .font(SkeinTypography.monoCaption)
                                .foregroundStyle(SkeinFormatting.diffLineColor(for: line, theme: theme))
                        }
                    }
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                } else {
                    Text(content)
                        .font(SkeinTypography.monoCaption)
                        .foregroundStyle(theme.text)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
        .padding(10)
        .skeinCard(background: theme.surfaceInset, cornerRadius: theme.cornerRadius)
    }
}

#Preview("Global Approvals (With Sync Lockout)") {
    let store = MobileClientStore.demoPreview()
    return NavigationStack {
        ApprovalSheet(store: store)
    }
    .environment(\.skeinTheme, store.selectedTheme.palette)
    .preferredColorScheme(.dark)
}
