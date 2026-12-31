import SwiftUI

// MARK: - Host Switcher & Connection Status Sheet

struct HostSwitcherSheet: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let onDismiss: () -> Void
    let onManageHosts: () -> Void
    let onOpenPairing: () -> Void

    @State private var reconnectingHostIds: Set<String> = []

    private var hosts: [HostState] {
        var seen: Set<String> = []
        return store.snapshot.hosts.filter { seen.insert($0.host.id).inserted }
    }

    private var isMultiHost: Bool {
        hosts.count >= 2
    }

    private var liveCount: Int {
        hosts.filter(\.isLive).count
    }

    private var anyConnecting: Bool {
        hosts.contains(where: \.isConnectingOrSyncing)
    }

    private func projectCount(for hostId: String) -> Int {
        store.snapshot.projects.filter { $0.hostId == hostId }.count
    }

    private func sessionCount(for hostId: String) -> Int {
        store.snapshot.sessions.values.filter { !$0.archived && !$0.ephemeral && $0.hostId == hostId }.count
    }

    var body: some View {
        let hostList = hosts
        let totalProjects = store.snapshot.projects.count
        let totalSessions = store.snapshot.sessions.values.filter { !$0.archived && !$0.ephemeral }.count
        let countAccent: Color = anyConnecting ? palette.badgeWarning : (liveCount > 0 ? palette.badgeSuccess : palette.textMuted)

        NavigationStack {
            List {
                if isMultiHost {
                    Section {
                        Button {
                            store.selectedHostFilter = ""
                            onDismiss()
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                                Image(systemName: "server.rack")
                                    .font(.system(size: 16, weight: .medium))
                                    .foregroundStyle(store.selectedHostFilter.isEmpty ? palette.activeControlTint : palette.textMuted)
                                    .frame(width: 24)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(skeinTr(locale, SkeinStr.sidebar_host_scope_all))
                                        .font(.skein(size: 14.5, weight: store.selectedHostFilter.isEmpty ? .semibold : .medium))
                                        .foregroundStyle(store.selectedHostFilter.isEmpty ? palette.activeControlTint : palette.text)
                                    Text(skeinTr(locale, SkeinStr.sidebar_host_counts_summary, totalProjects, totalSessions))
                                        .font(.skein(size: 12, weight: .regular))
                                        .foregroundStyle(palette.textMuted)
                                }
                                Spacer(minLength: 4)
                                if store.selectedHostFilter.isEmpty {
                                    Image(systemName: "checkmark")
                                        .font(.system(size: 14, weight: .semibold))
                                        .foregroundStyle(palette.activeControlTint)
                                }
                            }
                            .frame(minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .listRowBackground(palette.surface)
                        .listRowSeparatorTint(palette.borderSubtle)
                    } header: {
                        Text(skeinTr(locale, SkeinStr.sidebar_host_scope_label))
                            .font(.skein(size: 12, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .textCase(nil)
                    }
                }

                Section {
                    ForEach(hostList) { hs in
                        hostRow(hs)
                            .listRowBackground(palette.surface)
                            .listRowSeparatorTint(palette.borderSubtle)
                    }
                }
            }
            .listStyle(.insetGrouped)
            .scrollContentBackground(.hidden)
            .background(palette.background)
            .safeAreaInset(edge: .bottom) {
                HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                    Button {
                        onDismiss()
                        onManageHosts()
                    } label: {
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            Image(systemName: "server.rack")
                                .font(.system(size: 14, weight: .medium))
                            Text(skeinTr(locale, SkeinStr.sidebar_host_details_manage))
                                .font(.skein(size: 13.5, weight: .semibold))
                                .lineLimit(1)
                        }
                        .foregroundStyle(palette.secondaryButtonColors.foreground)
                        .frame(maxWidth: .infinity, minHeight: 46)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                .fill(palette.secondaryButtonColors.background)
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                                )
                        )
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)

                    Button {
                        onDismiss()
                        onOpenPairing()
                    } label: {
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            Image(systemName: "qrcode.viewfinder")
                                .font(.system(size: 14, weight: .semibold))
                            Text(skeinTr(locale, SkeinStr.hosts_pair_action))
                                .font(.skein(size: 13.5, weight: .semibold))
                                .lineLimit(1)
                        }
                        .foregroundStyle(palette.primaryButtonColors.foreground)
                        .frame(maxWidth: .infinity, minHeight: 46)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                .fill(palette.primaryButtonColors.background)
                        )
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                .padding(.horizontal, SkeinWidgetTokens.space4)
                .padding(.vertical, SkeinWidgetTokens.space3)
                .background(palette.background)
            }
            .navigationTitle(skeinTr(locale, SkeinStr.hosts_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    if !hostList.isEmpty {
                        Text("\(liveCount)/\(hostList.count)")
                            .font(.skeinMono(size: 11.5, weight: .semibold))
                            .foregroundStyle(countAccent)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 3)
                            .background(Capsule().fill(countAccent.opacity(0.14)))
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button(action: onDismiss) {
                        Image(systemName: "xmark")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .frame(width: 30, height: 30)
                            .background(Circle().fill(palette.surfaceHover))
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.common_close))
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func hostRow(_ hs: HostState) -> some View {
        let isSelected = isMultiHost && store.selectedHostFilter == hs.host.id
        let isLocal = hs.host.id == "host-local" || hs.effectiveMode == ProtocolConstants.transportLocal
        let title = localizedHostDisplayName(locale: locale, isLocal: isLocal, name: hs.host.name, hostId: hs.host.id)
        let pCount = projectCount(for: hs.host.id)
        let sCount = sessionCount(for: hs.host.id)
        let isLive = hs.isLive || (hs.host.connected && !hs.isConnectingOrSyncing)
        let dotColor: Color = hs.isConnectingOrSyncing ? palette.badgeWarning : (isLive ? palette.badgeSuccess : palette.textMuted)

        let phaseText: String = {
            if hs.isSyncing, let pct = hs.syncProgressPercent {
                return skeinTr(locale, SkeinStr.sync_progress_label, pct)
            }
            return localizedConnectionPhase(locale: locale, phase: hs.phase)
        }()

        let countsText = (pCount == 0 && sCount == 0)
            ? skeinTr(locale, SkeinStr.sidebar_host_empty_projects)
            : skeinTr(locale, SkeinStr.sidebar_host_counts_summary, pCount, sCount)

        let detailLine: String = {
            if let err = hs.lastError {
                return SkeinErrorLocalizer.fromRpcError(err).resolve(localeTag: locale)
            }
            var parts: [String] = [phaseText]
            if !isLocal && !hs.host.address.isEmpty {
                parts.append(hs.host.address)
            } else if !hs.host.daemonVersion.isEmpty {
                let v = hs.host.daemonVersion.hasPrefix("v") ? hs.host.daemonVersion : "v\(hs.host.daemonVersion)"
                parts.append(v)
            }
            parts.append(countsText)
            return parts.joined(separator: " · ")
        }()

        let isReconnecting = reconnectingHostIds.contains(hs.host.id)
        let rowContent = HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            Group {
                if hs.isConnectingOrSyncing || isReconnecting {
                    ProgressView()
                        .progressViewStyle(.circular)
                        .scaleEffect(0.7)
                        .tint(palette.badgeWarning)
                } else {
                    Circle()
                        .fill(dotColor)
                        .frame(width: 8, height: 8)
                }
            }
            .frame(width: 20)

            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(title)
                        .font(.skein(size: 14.5, weight: isSelected || !isMultiHost ? .semibold : .medium))
                        .foregroundStyle(isSelected ? palette.activeControlTint : palette.text)
                        .lineLimit(1)
                    Text(localizedTransportMode(locale: locale, mode: hs.effectiveMode))
                        .font(.skeinMono(size: 10.5, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Capsule().fill(palette.surfaceInset))
                }
                Text(detailLine)
                    .font(.skein(size: 12, weight: .regular))
                    .foregroundStyle(hs.lastError != nil ? palette.badgeDeletion : (hs.isConnectingOrSyncing ? palette.badgeWarning : palette.textMuted))
                    .lineLimit(1)
            }
            Spacer(minLength: 4)
        }
        .frame(minHeight: 48)
        .contentShape(Rectangle())

        return HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            if isMultiHost {
                Button {
                    store.selectedHostFilter = hs.host.id
                    onDismiss()
                } label: {
                    rowContent
                }
                .buttonStyle(.plain)
            } else {
                rowContent
            }

            if !isLive && !hs.isConnectingOrSyncing {
                Button {
                    let hid = hs.host.id
                    guard !hid.isEmpty, !reconnectingHostIds.contains(hid) else { return }
                    reconnectingHostIds.insert(hid)
                    Task { @MainActor in
                        defer { reconnectingHostIds.remove(hid) }
                        do {
                            try await store.client.connectHost(hostId: hid)
                        } catch {
                            store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                        }
                    }
                } label: {
                    Text(skeinTr(locale, SkeinStr.hosts_reconnect))
                        .font(.skein(size: 12, weight: .semibold))
                        .foregroundStyle(palette.activeControlTint)
                        .padding(.horizontal, 10)
                        .frame(minHeight: 32)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                .fill(palette.surfaceHover)
                        )
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(isReconnecting)
            }

            if isSelected {
                Image(systemName: "checkmark")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle(palette.activeControlTint)
            }
        }
    }
}

func localizedHostDisplayName(locale: String, isLocal: Bool, name: String, hostId: String) -> String {
    let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
    let lower = trimmed.lowercased()
    let isGeneric = trimmed.isEmpty || lower == "local" || lower == "localhost" || trimmed == "host-local" || trimmed == hostId
    if isLocal && isGeneric {
        return skeinTr(locale, SkeinStr.sidebar_host_local)
    }
    return trimmed.isEmpty ? hostId : trimmed
}
