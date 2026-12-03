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
                    .foregroundStyle(theme.statusTerm)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .skeinPill(fill: theme.sidebarBg, stroke: theme.statusTerm.opacity(0.6))

                if let reason = approval.reasonCode, !reason.isEmpty {
                    Text(reason)
                        .font(SkeinTypography.monoCaption2)
                        .foregroundStyle(theme.textMuted)
                        .lineLimit(1)
                }

                Spacer()

                if let hostState {
                    Text(hostState.host.name)
                        .font(SkeinTypography.monoCaption2)
                        .foregroundStyle(theme.textMuted)
                }
            }

            if let session {
                Text(session.title)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(theme.text)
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
                .skeinCard(background: theme.sidebarBg, border: theme.badgeWarning)
            }

            if let command = approval.command, !command.isEmpty {
                monospaceCodePreview(
                    label: approval.cwd ?? "shell",
                    content: command
                )
            }

            if let filePath = approval.filePath, !filePath.isEmpty {
                monospaceCodePreview(
                    label: filePath,
                    content: approval.patch ?? filePath
                )
            }

            HStack(spacing: 8) {
                if effectiveOptions.contains(.approveOnce) {
                    Button {
                        onDecide(.approveOnce)
                    } label: {
                        Text(L10n.string(.approvalApprove, preference: preference))
                            .font(.caption.weight(.semibold))
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(theme.badgeSuccess)
                    .foregroundStyle(theme.isDark ? Color(hex: "#0b0d11") : .white)
                    .disabled(isSyncingLocked)
                }

                if effectiveOptions.contains(.approveSession) {
                    Button {
                        onDecide(.approveSession)
                    } label: {
                        Text(L10n.string(.approvalAlways, preference: preference))
                            .font(.caption.weight(.semibold))
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .tint(theme.accent)
                    .disabled(isSyncingLocked)
                }

                if effectiveOptions.contains(.deny) {
                    Button(role: .destructive) {
                        onDecide(.deny)
                    } label: {
                        Text(L10n.string(.approvalDeny, preference: preference))
                            .font(.caption.weight(.semibold))
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.bordered)
                    .tint(theme.badgeDeletion)
                    .disabled(isSyncingLocked)
                }
            }
        }
        .padding(14)
        .skeinCard(border: isSyncingLocked ? theme.badgeWarning : theme.border)
    }

    private func monospaceCodePreview(label: String, content: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label)
                .font(SkeinTypography.monoCaption2)
                .foregroundStyle(theme.textMuted)
                .lineLimit(1)
                .truncationMode(.middle)

            ScrollView(.horizontal, showsIndicators: true) {
                Text(content)
                    .font(SkeinTypography.monoCaption)
                    .foregroundStyle(theme.text)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(10)
        .skeinCard(background: theme.sidebarBg)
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
