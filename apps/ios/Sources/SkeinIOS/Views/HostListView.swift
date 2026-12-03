import SwiftUI

public struct HostListView: View {
    @Environment(\.skeinTheme) private var theme
    let store: MobileClientStore
    let onOpenPairModal: () -> Void

    public init(store: MobileClientStore, onOpenPairModal: @escaping () -> Void) {
        self.store = store
        self.onOpenPairModal = onOpenPairModal
    }

    private var lang: SkeinLanguagePreference {
        store.languagePreference
    }

    public var body: some View {
        ScrollView {
            LazyVStack(spacing: 12) {
                if let banner = store.bannerErrorMessage {
                    errorBanner(banner)
                }

                if store.snapshot.hosts.isEmpty {
                    emptyStateCard
                } else {
                    ForEach(store.snapshot.hosts) { hostState in
                        HostCardRow(
                            hostState: hostState,
                            preference: lang,
                            onConnect: {
                                Task { await store.connectHost(hostState.host.id) }
                            },
                            onDisconnect: {
                                Task { await store.disconnectHost(hostState.host.id) }
                            },
                            onRemove: {
                                Task { await store.removeHost(hostState.host.id) }
                            }
                        )
                    }
                }
            }
            .padding(16)
        }
        .background(theme.background.ignoresSafeArea())
        .navigationTitle(L10n.string(.hostsTitle, preference: lang))
        .toolbarBackground(theme.headerBg, for: .navigationBar)
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                zeroTelemetryBadge
            }
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    onOpenPairModal()
                } label: {
                    Label(L10n.string(.hostsPairAction, preference: lang), systemImage: "qrcode.viewfinder")
                        .font(.footnote.weight(.semibold))
                        .lineLimit(1)
                }
                .buttonStyle(
                    SkeinPrimaryButtonStyle(
                        fill: theme.accent,
                        foreground: theme.accentText,
                        minHeight: 36,
                        horizontalPadding: 10
                    )
                )
            }
        }
        .refreshable {
            await store.refreshSnapshot()
        }
    }

    private var zeroTelemetryBadge: some View {
        HStack(spacing: 5) {
            Image(systemName: "lock.shield")
                .font(.caption2.weight(.semibold))
            Text(L10n.string(.zeroTelemetryShort, preference: lang))
                .font(.caption2.weight(.semibold))
                .lineLimit(1)
        }
        .foregroundStyle(theme.badgeSuccess)
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .skeinPill(fill: theme.surfaceInset, stroke: theme.badgeSuccess.opacity(0.35))
    }

    private func errorBanner(_ message: String) -> some View {
        HStack(alignment: .center, spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(theme.badgeWarning)
            Text(message)
                .font(.footnote)
                .foregroundStyle(theme.text)
                .frame(maxWidth: .infinity, alignment: .leading)
            Button {
                store.bannerErrorMessage = nil
            } label: {
                Image(systemName: "xmark")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(theme.textMuted)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(L10n.string(.commonDismiss, preference: lang))
        }
        .padding(.leading, 12)
        .padding(.trailing, 2)
        .padding(.vertical, 4)
        .skeinCard(background: theme.surface, border: theme.badgeWarning)
    }

    private var emptyStateCard: some View {
        VStack(spacing: 12) {
            Image(systemName: "server.rack")
                .font(.system(size: 32))
                .foregroundStyle(theme.accent)
            Text(L10n.string(.hostsEmptyTitle, preference: lang))
                .font(.headline)
                .foregroundStyle(theme.text)
            Text(L10n.string(.hostsEmptyBody, preference: lang))
                .font(.subheadline)
                .foregroundStyle(theme.textMuted)
                .multilineTextAlignment(.center)
            Button {
                onOpenPairModal()
            } label: {
                Label(L10n.string(.hostsEmptyButton, preference: lang), systemImage: "qrcode.viewfinder")
                    .font(.subheadline.weight(.semibold))
                    .lineLimit(1)
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(
                SkeinPrimaryButtonStyle(
                    fill: theme.accent,
                    foreground: theme.accentText
                )
            )
            .padding(.top, 4)
        }
        .frame(maxWidth: .infinity)
        .padding(24)
        .skeinCard()
    }
}

private struct HostCardRow: View {
    @Environment(\.skeinTheme) private var theme
    let hostState: HostState
    let preference: SkeinLanguagePreference
    let onConnect: () -> Void
    let onDisconnect: () -> Void
    let onRemove: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .center, spacing: 8) {
                Circle()
                    .fill(phaseDotColor)
                    .frame(width: 8, height: 8)

                Text(hostState.host.name)
                    .font(.headline)
                    .foregroundStyle(theme.text)
                    .lineLimit(1)

                if let version = hostState.host.daemonVersion, !version.isEmpty {
                    Text("v\(version)")
                        .font(SkeinTypography.monoCaption2)
                        .foregroundStyle(theme.textMuted)
                        .lineLimit(1)
                }

                Spacer(minLength: 8)

                phaseChip(hostState.phase)
            }

            HStack(spacing: 8) {
                transportModeBadge(hostState.activeMode)
                Spacer()
            }

            VStack(alignment: .leading, spacing: 3) {
                Text(hostState.host.address)
                    .font(SkeinTypography.monoCaption)
                    .foregroundStyle(theme.textMuted)
                    .lineLimit(1)
                    .truncationMode(.middle)

                if let routeID = hostState.host.relayRouteID, !routeID.isEmpty {
                    HStack(spacing: 6) {
                        Text(L10n.string(.hostsRelayRouteLabel, preference: preference))
                            .font(SkeinTypography.monoCaption2)
                            .foregroundStyle(theme.textMuted)
                        Text(routeID)
                            .font(SkeinTypography.monoCaption2)
                            .foregroundStyle(theme.text)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }
            }

            if hostState.phase == .syncingSeq {
                syncProgressView
            }

            if let err = hostState.lastError {
                HStack(alignment: .top, spacing: 6) {
                    Image(systemName: "exclamationmark.octagon.fill")
                        .font(.caption)
                        .foregroundStyle(theme.badgeDeletion)
                    Text(L10n.formatRPCError(err, preference: preference))
                        .font(.caption)
                        .foregroundStyle(theme.badgeDeletion)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .skeinCard(
                    background: theme.surfaceInset,
                    border: theme.badgeDeletion.opacity(0.65),
                    cornerRadius: theme.cornerRadius
                )
            }

            HStack(spacing: 10) {
                if hostState.phase == .live || hostState.phase == .syncingSeq {
                    Button(role: .none, action: onDisconnect) {
                        Text(L10n.string(.hostsDisconnect, preference: preference))
                            .font(.subheadline.weight(.medium))
                            .lineLimit(1)
                    }
                    .buttonStyle(
                        SkeinSecondaryButtonStyle(
                            foreground: theme.text,
                            borderColor: theme.borderControl
                        )
                    )
                } else {
                    Button(action: onConnect) {
                        Text(hostState.lastError != nil
                            ? L10n.string(.hostsReconnect, preference: preference)
                            : L10n.string(.hostsConnect, preference: preference))
                            .font(.subheadline.weight(.semibold))
                            .lineLimit(1)
                    }
                    .buttonStyle(
                        SkeinPrimaryButtonStyle(
                            fill: theme.accent,
                            foreground: theme.accentText
                        )
                    )
                }

                Spacer()

                Button(role: .destructive, action: onRemove) {
                    Image(systemName: "trash")
                        .font(.subheadline)
                }
                .buttonStyle(
                    SkeinSecondaryButtonStyle(
                        foreground: theme.badgeDeletion,
                        borderColor: theme.badgeDeletion.opacity(0.7),
                        horizontalPadding: 14
                    )
                )
                .accessibilityLabel(L10n.string(.commonDelete, preference: preference))
            }
        }
        .padding(14)
        .skeinCard()
        .contextMenu {
            if hostState.phase == .live {
                Button(action: onDisconnect) {
                    Label(L10n.string(.hostsDisconnect, preference: preference), systemImage: "bolt.slash")
                }
            } else {
                Button(action: onConnect) {
                    Label(L10n.string(.hostsConnect, preference: preference), systemImage: "bolt.fill")
                }
            }
            Button(role: .destructive, action: onRemove) {
                Label(L10n.string(.commonDelete, preference: preference), systemImage: "trash")
            }
        }
    }

    private var syncProgressView: some View {
        let local = Double(hostState.syncLocalSeq)
        let total = Double(max(hostState.syncTargetSeq, max(hostState.syncLocalSeq, 1)))
        let text = L10n.string(
            .syncingBadge,
            preference: preference,
            args: [
                "local": String(hostState.syncLocalSeq),
                "target": String(hostState.syncTargetSeq)
            ]
        )

        return VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(text)
                    .font(SkeinTypography.monoCaption.weight(.medium))
                    .monospacedDigit()
                    .foregroundStyle(theme.badgeWarning)
                Spacer()
            }
            ProgressView(value: local, total: total)
                .tint(theme.badgeWarning)
        }
        .padding(10)
        .skeinCard(
            background: theme.surfaceInset,
            border: theme.badgeWarning.opacity(0.65),
            cornerRadius: theme.cornerRadius
        )
    }

    private func transportModeBadge(_ mode: TransportMode) -> some View {
        let color: Color = switch mode {
        case .wss: theme.statusInfo
        case .relay: theme.statusRelay
        case .ssh: theme.accent
        case .local: theme.textMuted
        }
        return Text(L10n.transportLabel(mode, preference: preference))
            .font(SkeinTypography.monoCaption2.weight(.semibold))
            .lineLimit(1)
            .foregroundStyle(color)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .skeinPill(fill: theme.surfaceInset, stroke: color.opacity(0.35))
    }

    private func phaseChip(_ phase: ConnectionPhase) -> some View {
        Text(L10n.phaseLabel(phase, preference: preference))
            .font(SkeinTypography.monoCaption2.weight(.medium))
            .lineLimit(1)
            .foregroundStyle(phaseDotColor)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .skeinPill(fill: theme.surfaceInset, stroke: theme.borderSubtle)
    }

    private var phaseDotColor: Color {
        switch hostState.phase {
        case .live:
            return theme.badgeSuccess
        case .connectingWSS:
            return theme.statusInfo
        case .fallbackRelay:
            return theme.statusRelay
        case .syncingSeq, .connectingSSH, .connectingLocal:
            return theme.badgeWarning
        case .disconnected:
            return hostState.lastError != nil ? theme.badgeDeletion : theme.textMuted
        }
    }
}

#Preview("Host List") {
    let store = MobileClientStore.demoPreview()
    return NavigationStack {
        HostListView(store: store, onOpenPairModal: {})
    }
    .environment(\.skeinTheme, store.selectedTheme.palette)
    .preferredColorScheme(.dark)
}
