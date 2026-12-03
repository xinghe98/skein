import SwiftUI

public enum SessionDigestFilter: String, CaseIterable, Identifiable, Sendable {
    case all
    case needsApproval
    case running
    case idle

    public var id: String { rawValue }
}

public struct SessionDigestListView: View {
    @Environment(\.skeinTheme) private var theme
    let store: MobileClientStore
    @Binding var selectedSessionID: String?
    let onSelectSession: ((String) -> Void)?

    @State private var activeFilter: SessionDigestFilter = .all
    @State private var searchText: String = ""

    public init(
        store: MobileClientStore,
        selectedSessionID: Binding<String?> = .constant(nil),
        onSelectSession: ((String) -> Void)? = nil
    ) {
        self.store = store
        self._selectedSessionID = selectedSessionID
        self.onSelectSession = onSelectSession
    }

    private var lang: SkeinLanguagePreference {
        store.languagePreference
    }

    private var filteredDigests: [SessionDigest] {
        let query = searchText.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return store.sessionDigests.filter { digest in
            let matchesFilter: Bool = switch activeFilter {
            case .all:
                true
            case .needsApproval:
                digest.status == .waitingApproval || digest.pendingApproval != nil
            case .running:
                digest.status == .running
            case .idle:
                digest.status == .idle
            }
            guard matchesFilter else { return false }
            if query.isEmpty { return true }

            let hostName = store.hostForSession(digest.sessionID)?.host.name ?? ""
            return digest.title.lowercased().contains(query)
                || (digest.summary?.lowercased().contains(query) ?? false)
                || (digest.activeTool?.lowercased().contains(query) ?? false)
                || hostName.lowercased().contains(query)
        }
    }

    public var body: some View {
        ScrollView {
            LazyVStack(spacing: 12) {
                filterBar

                if filteredDigests.isEmpty {
                    emptyCard
                } else {
                    ForEach(filteredDigests) { digest in
                        let session = store.snapshot.sessions[digest.sessionID]
                        let hostState = store.hostForSession(digest.sessionID)
                        let unread = session?.unreadApprovals ?? (digest.pendingApproval != nil ? 1 : 0)

                        Group {
                            if let onSelectSession {
                                Button {
                                    selectedSessionID = digest.sessionID
                                    onSelectSession(digest.sessionID)
                                } label: {
                                    SessionDigestRowCard(
                                        digest: digest,
                                        session: session,
                                        hostState: hostState,
                                        unreadApprovals: unread,
                                        isSelected: selectedSessionID == digest.sessionID,
                                        preference: lang
                                    )
                                }
                                .buttonStyle(.plain)
                            } else {
                                NavigationLink(value: digest.sessionID) {
                                    SessionDigestRowCard(
                                        digest: digest,
                                        session: session,
                                        hostState: hostState,
                                        unreadApprovals: unread,
                                        isSelected: selectedSessionID == digest.sessionID,
                                        preference: lang
                                    )
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }
            }
            .padding(16)
        }
        .background(theme.background.ignoresSafeArea())
        .navigationTitle(L10n.string(.sessionsTitle, preference: lang))
        .toolbarBackground(theme.headerBg, for: .navigationBar)
        .searchable(
            text: $searchText,
            prompt: Text(L10n.string(.sessionsSearchPrompt, preference: lang))
        )
        .refreshable {
            await store.refreshSnapshot()
        }
    }

    private var filterBar: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(SessionDigestFilter.allCases) { filter in
                    let isSelected = activeFilter == filter
                    Button {
                        activeFilter = filter
                    } label: {
                        Text(filterLabel(filter))
                            .font(.caption.weight(.semibold))
                            .lineLimit(1)
                            .foregroundStyle(isSelected ? theme.accentText : theme.textMuted)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .frame(minWidth: 52)
                            .background(
                                RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous)
                                    .fill(isSelected ? theme.accent : theme.surface)
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous)
                                    .stroke(isSelected ? theme.accent : theme.borderControl, lineWidth: theme.borderWidth)
                            )
                            .frame(minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
    }

    private var emptyCard: some View {
        VStack(spacing: 10) {
            Image(systemName: "bubble.left.and.bubble.right")
                .font(.system(size: 30))
                .foregroundStyle(theme.accent)
            Text(L10n.string(.sessionsEmptyTitle, preference: lang))
                .font(.headline)
                .foregroundStyle(theme.text)
            Text(L10n.string(.sessionsEmptyBody, preference: lang))
                .font(.subheadline)
                .foregroundStyle(theme.textMuted)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(24)
        .skeinCard()
    }

    private func filterLabel(_ filter: SessionDigestFilter) -> String {
        switch filter {
        case .all: return L10n.string(.filterAll, preference: lang)
        case .needsApproval: return L10n.string(.filterNeedsApproval, preference: lang)
        case .running: return L10n.string(.filterRunning, preference: lang)
        case .idle: return L10n.string(.filterIdle, preference: lang)
        }
    }
}

private struct SessionDigestRowCard: View {
    @Environment(\.skeinTheme) private var theme
    let digest: SessionDigest
    let session: Session?
    let hostState: HostState?
    let unreadApprovals: Int
    let isSelected: Bool
    let preference: SkeinLanguagePreference

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 8) {
                VStack(alignment: .leading, spacing: 3) {
                    Text(digest.title)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(theme.text)
                        .multilineTextAlignment(.leading)
                        .lineLimit(2)

                    HStack(spacing: 6) {
                        if let hostState {
                            Text(hostState.host.name)
                                .font(SkeinTypography.monoCaption2)
                                .foregroundStyle(theme.textMuted)
                        }
                        if let session {
                            Text(session.harness.rawValue)
                                .font(SkeinTypography.monoCaption2)
                                .foregroundStyle(theme.accent)
                        }
                    }
                }

                Spacer()

                statusBadge
            }

            if let summary = digest.summary, !summary.isEmpty {
                let plainSummary = SkeinFormatting.stripMarkdownForPreview(summary)
                if !plainSummary.isEmpty {
                    Text(plainSummary)
                        .font(.caption)
                        .foregroundStyle(theme.textMuted)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                }
            }

            HStack(spacing: 8) {
                if let activeTool = digest.activeTool, !activeTool.isEmpty {
                    HStack(spacing: 4) {
                        Image(systemName: "wrench.and.screwdriver")
                            .font(.caption2)
                        Text(activeTool)
                            .font(SkeinTypography.monoCaption2.weight(.medium))
                            .lineLimit(1)
                    }
                    .foregroundStyle(theme.statusInfo)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .skeinPill(fill: theme.surfaceInset, stroke: theme.statusInfo.opacity(0.35))
                }

                diffBadge

                Spacer(minLength: 4)

                if unreadApprovals > 0 {
                    HStack(spacing: 4) {
                        Image(systemName: "hand.raised.fill")
                            .font(.caption2)
                        Text(
                            L10n.string(
                                .unreadApprovalsCount,
                                preference: preference,
                                args: ["count": String(unreadApprovals)]
                            )
                        )
                        .font(.caption2.weight(.semibold))
                        .lineLimit(1)
                        .monospacedDigit()
                    }
                    .foregroundStyle(theme.badgeWarning)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .skeinPill(fill: theme.surfaceInset, stroke: theme.badgeWarning.opacity(0.45))
                }
            }
        }
        .padding(14)
        .skeinCard(
            background: isSelected ? theme.surfaceHover : theme.surface,
            border: isSelected ? theme.accent : theme.borderSubtle
        )
    }

    private var statusBadge: some View {
        let color: Color = switch digest.status {
        case .idle: theme.textMuted
        case .running: theme.badgeSuccess
        case .waitingApproval: theme.badgeWarning
        case .error: theme.badgeDeletion
        case .stopped: theme.textMuted
        }
        return Text(L10n.sessionStatusLabel(digest.status, preference: preference))
            .font(.caption2.weight(.semibold))
            .lineLimit(1)
            .foregroundStyle(color)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .skeinPill(fill: theme.surfaceInset, stroke: color.opacity(0.35))
    }

    private var diffBadge: some View {
        HStack(spacing: 4) {
            Text("+\(digest.additions)")
                .foregroundStyle(theme.badgeAddition)
            Text("-\(digest.deletions)")
                .foregroundStyle(theme.badgeDeletion)
        }
        .font(SkeinTypography.monoCaption2.weight(.semibold))
        .lineLimit(1)
        .monospacedDigit()
        .padding(.horizontal, 7)
        .padding(.vertical, 3)
        .skeinPill(fill: theme.surfaceInset, stroke: theme.borderSubtle)
    }
}

#Preview("Session Digests") {
    let store = MobileClientStore.demoPreview()
    return NavigationStack {
        SessionDigestListView(store: store)
    }
    .environment(\.skeinTheme, store.selectedTheme.palette)
    .preferredColorScheme(.dark)
}
