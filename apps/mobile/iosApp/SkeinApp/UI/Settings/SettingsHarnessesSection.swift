import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

// MARK: - Helpers

func hasAnyHarnessUpdateAvailable(hosts: [HostState]) -> Bool {
    hosts.contains { hs in
        hs.harnessUpgrades.contains { $0.checkStatus == ProtocolConstants.harnessCheckUpdateAvailable }
    }
}

private func stripAnsiSequences(_ raw: String) -> String {
    let pattern = #"\u001B\[[0-?]*[ -/]*[@-~]|\u001B\][^\u0007\u001B]*(?:\u0007|\u001B\\)"#
    guard let regex = try? NSRegularExpression(pattern: pattern) else { return raw }
    let range = NSRange(raw.startIndex..., in: raw)
    return regex.stringByReplacingMatches(in: raw, range: range, withTemplate: "")
}

private func formatHarnessVersionLine(current: String, latest: String, hasUpdate: Bool) -> String {
    let c = current.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "v", with: "")
    let l = latest.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "v", with: "")
    if !c.isEmpty && hasUpdate && !l.isEmpty && l != c { return "v\(c) → v\(l)" }
    if !c.isEmpty { return "v\(c)" }
    if !l.isEmpty { return "v\(l)" }
    return ""
}

private struct BusyUpgradePrompt: Identifiable {
    let id = UUID()
    let hostId: String
    let harness: String
    let activeSessions: Int
}

// MARK: - SettingsHarnessesSectionView

@MainActor
struct SettingsHarnessesSectionView: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var selectedHostId: String = ""
    @State private var isChecking = false
    @State private var errorText: String?
    @State private var busyPrompt: BusyUpgradePrompt?

    private var targetHost: HostState? {
        if !selectedHostId.isEmpty, let hs = store.snapshot.hosts.first(where: { $0.host.id == selectedHostId }) {
            return hs
        }
        return store.snapshot.hosts.first(where: \.isLive) ?? store.snapshot.hosts.first
    }

    private var effectiveHostId: String { targetHost?.host.id ?? "" }

    private var isHostInteractive: Bool {
        guard let hs = targetHost else { return false }
        return hs.isLive || hs.host.connected
    }

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space4) {
            if let errorText {
                Text(errorText)
                    .font(.skein(size: 13))
                    .foregroundStyle(palette.badgeDeletion)
                    .padding(SkeinWidgetTokens.space3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(palette.badgeDeletion.opacity(0.12), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            }

            if store.snapshot.hosts.count > 1 {
                SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_harnesses_host_section)) {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            ForEach(store.snapshot.hosts) { hs in
                                let selected = hs.host.id == effectiveHostId
                                Button {
                                    selectedHostId = hs.host.id
                                } label: {
                                    Text(hs.host.name.isEmpty ? hs.host.id : hs.host.name)
                                        .font(.skein(size: 12.5, weight: selected ? .semibold : .medium))
                                        .foregroundStyle(selected ? palette.primaryButtonColors.foreground : palette.text)
                                        .padding(.horizontal, SkeinWidgetTokens.space3)
                                        .frame(minHeight: 36)
                                        .background(selected ? palette.primaryButtonColors.background : palette.surfaceInset, in: Capsule())
                                        .frame(minWidth: 44, minHeight: 44)
                                        .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                            }
                        }
                        .padding(SkeinWidgetTokens.space3)
                    }
                }
            }

            if let hs = targetHost, isHostInteractive {
                let effective = HarnessRegistry.effectiveStructuredHarnesses(harnesses: hs.harnesses, upgradeStates: hs.harnessUpgrades)
                let upgradeByKind = Dictionary(
                    hs.harnessUpgrades.map { (HarnessRegistry.normalizeKind($0.kind), $0) },
                    uniquingKeysWith: { first, _ in first }
                )
                let anyUpgrading = hs.harnessUpgrades.contains { $0.phase == ProtocolConstants.harnessUpgradePhaseUpgrading }
                let anyUpdates = hs.harnessUpgrades.contains(where: \.hasUpdateAvailable)

                SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_harnesses_actions_section)) {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        Button {
                            Task { await checkUpdates(harness: "") }
                        } label: {
                            HStack(spacing: 6) {
                                if isChecking {
                                    ProgressView().controlSize(.mini).tint(palette.text)
                                } else {
                                    Image(systemName: "arrow.clockwise")
                                }
                                Text(skeinTr(locale, isChecking ? SkeinStr.settings_harnesses_checking : SkeinStr.settings_harnesses_check_updates))
                                    .font(.skein(size: 13.5, weight: .semibold))
                            }
                            .foregroundStyle(palette.text)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isChecking)

                        Button {
                            requestUpgrade(hostState: hs, harness: "", force: false)
                        } label: {
                            HStack(spacing: 6) {
                                if anyUpgrading {
                                    ProgressView().controlSize(.mini).tint(anyUpdates ? palette.primaryButtonColors.foreground : palette.text)
                                } else {
                                    Image(systemName: "arrow.up.circle")
                                }
                                Text(skeinTr(locale, anyUpgrading ? SkeinStr.settings_harnesses_upgrading : SkeinStr.settings_harnesses_upgrade_all))
                                    .font(.skein(size: 13.5, weight: .semibold))
                            }
                            .foregroundStyle(anyUpdates ? palette.primaryButtonColors.foreground : palette.text)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .background(anyUpdates ? palette.primaryButtonColors.background : palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(anyUpgrading)
                    }
                    .padding(SkeinWidgetTokens.space3)
                }

                SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_harnesses_list_section)) {
                    ForEach(Array(effective.enumerated()), id: \.element.kind) { idx, info in
                        HarnessUpgradeCardRow(
                            info: info,
                            upgrade: upgradeByKind[info.kind],
                            checkBusy: isChecking,
                            onCheck: { Task { await checkUpdates(harness: info.kind) } },
                            onUpgrade: { requestUpgrade(hostState: hs, harness: info.kind, force: false) },
                            onCancel: { Task { await cancelUpgrade(harness: info.kind) } }
                        )
                        if idx < effective.count - 1 {
                            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                        }
                    }
                }
            } else {
                SettingsSectionCard {
                    Text(skeinTr(locale, SkeinStr.settings_harnesses_no_live_host))
                        .font(.skein(size: 14))
                        .foregroundStyle(palette.textMuted)
                        .padding(SkeinWidgetTokens.space3)
                }
            }
        }
        .alert(
            skeinTr(locale, SkeinStr.settings_harnesses_busy_title),
            isPresented: Binding(
                get: { busyPrompt != nil },
                set: { if !$0 { busyPrompt = nil } }
            ),
            presenting: busyPrompt
        ) { prompt in
            Button(skeinTr(locale, SkeinStr.settings_harnesses_upgrade_anyway)) {
                performUpgrade(hostId: prompt.hostId, harness: prompt.harness, force: true)
            }
            Button(skeinTr(locale, SkeinStr.settings_harnesses_dismiss), role: .cancel) {}
        } message: { prompt in
            if prompt.harness.isEmpty {
                Text(skeinTr(locale, SkeinStr.settings_harnesses_busy_body_all, prompt.activeSessions))
            } else {
                Text(skeinTr(locale, SkeinStr.settings_harnesses_busy_body_single, HarnessRegistry.displayName(prompt.harness), prompt.activeSessions))
            }
        }
    }

    private func checkUpdates(harness: String) async {
        guard !effectiveHostId.isEmpty else { return }
        isChecking = true
        errorText = nil
        defer { isChecking = false }
        do {
            _ = try await store.client.checkHarnessUpdates(hostId: effectiveHostId, harness: harness, force: true)
            await store.client.refreshSnapshot(forceFull: false)
        } catch {
            errorText = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
        }
    }

    private func requestUpgrade(hostState: HostState, harness: String, force: Bool) {
        if !force {
            let activeCount: Int
            if harness.isEmpty {
                activeCount = hostState.harnessUpgrades.reduce(0) { $0 + $1.activeSessions }
            } else {
                activeCount = hostState.harnessUpgrades.first(where: { HarnessRegistry.normalizeKind($0.kind) == harness })?.activeSessions ?? 0
            }
            if activeCount > 0 {
                busyPrompt = BusyUpgradePrompt(hostId: hostState.host.id, harness: harness, activeSessions: activeCount)
                return
            }
        }
        performUpgrade(hostId: hostState.host.id, harness: harness, force: force)
    }

    private func performUpgrade(hostId: String, harness: String, force: Bool) {
        errorText = nil
        Task {
            do {
                _ = try await store.client.upgradeHarness(hostId: hostId, harness: harness, force: force)
                await store.client.refreshSnapshot(forceFull: false)
            } catch {
                if !force && isBusySessionsError(error) {
                    let activeCount = resolveBusyActiveSessions(error: error, hostId: hostId, harness: harness)
                    busyPrompt = BusyUpgradePrompt(hostId: hostId, harness: harness, activeSessions: activeCount)
                } else {
                    errorText = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
                }
            }
        }
    }

    private func isBusySessionsError(_ error: Error) -> Bool {
        if let bridgeErr = error as? IosSkeinBridgeError {
            if case .rpc(let code, let message, _) = bridgeErr {
                return code == ProtocolConstants.errHarnessUpgradeBusySessions ||
                    message.contains(ProtocolConstants.errHarnessUpgradeBusySessions)
            }
        }
        if let rpcErr = error as? RPCError {
            return rpcErr.errorCode == ProtocolConstants.errHarnessUpgradeBusySessions ||
                rpcErr.message.contains(ProtocolConstants.errHarnessUpgradeBusySessions)
        }
        return error.localizedDescription.contains(ProtocolConstants.errHarnessUpgradeBusySessions)
    }

    private func resolveBusyActiveSessions(error: Error, hostId: String, harness: String) -> Int {
        var rawMessage = error.localizedDescription
        if let bridgeErr = error as? IosSkeinBridgeError,
           case .rpc(_, let message, let args) = bridgeErr {
            if let raw = args["active_sessions"],
               let count = Int(raw.trimmingCharacters(in: .whitespacesAndNewlines)),
               count > 0 {
                return count
            }
            if !message.isEmpty { rawMessage = message }
        } else if let rpcErr = error as? RPCError {
            if let count = Int(rpcErr.argString("active_sessions").trimmingCharacters(in: .whitespacesAndNewlines)),
               count > 0 {
                return count
            }
            if !rpcErr.message.isEmpty { rawMessage = rpcErr.message }
        }

        if let regex = try? NSRegularExpression(pattern: #"(\d+)\s+active\s+session"#, options: [.caseInsensitive]),
           let match = regex.firstMatch(in: rawMessage, range: NSRange(rawMessage.startIndex..<rawMessage.endIndex, in: rawMessage)),
           let numRange = Range(match.range(at: 1), in: rawMessage),
           let parsed = Int(rawMessage[numRange]),
           parsed > 0 {
            return parsed
        }

        let normHarness = HarnessRegistry.normalizeKind(harness)
        if let hs = store.snapshot.hosts.first(where: { $0.host.id == hostId }) {
            let fromUpgradeState: Int
            if normHarness.isEmpty {
                fromUpgradeState = hs.harnessUpgrades.reduce(0) { $0 + max($1.activeSessions, 0) }
            } else {
                fromUpgradeState = hs.harnessUpgrades.first(where: { HarnessRegistry.normalizeKind($0.kind) == normHarness })?.activeSessions ?? 0
            }
            if fromUpgradeState > 0 { return fromUpgradeState }
        }

        let liveRunningCount = store.snapshot.sessions.values.filter { s in
            s.hostId == hostId &&
                !s.archived &&
                (s.status == ProtocolConstants.sessionRunning || s.status == ProtocolConstants.sessionWaitingApproval) &&
                (normHarness.isEmpty || HarnessRegistry.normalizeKind(s.harness) == normHarness)
        }.count
        return max(liveRunningCount, 1)
    }

    private func cancelUpgrade(harness: String) async {
        guard !effectiveHostId.isEmpty else { return }
        do {
            _ = try await store.client.cancelHarnessUpgrade(hostId: effectiveHostId, harness: harness)
            await store.client.refreshSnapshot(forceFull: false)
        } catch {
            errorText = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
        }
    }
}

// MARK: - Individual Harness Card Row

@MainActor
private struct HarnessUpgradeCardRow: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let info: HarnessInfo
    let upgrade: HarnessUpgradeState?
    let checkBusy: Bool
    let onCheck: () -> Void
    let onUpgrade: () -> Void
    let onCancel: () -> Void

    @State private var showLog = false
    @State private var copiedLog = false

    private var cleanLog: String {
        var parts: [String] = []
        let tail = stripAnsiSequences(upgrade?.outputTail ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let err = stripAnsiSequences(upgrade?.errorMessage ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if !tail.isEmpty { parts.append(tail) }
        if !err.isEmpty && !tail.contains(err) { parts.append(err) }
        return parts.joined(separator: "\n\n")
    }

    private var statusBadge: (label: String, color: Color) {
        let phase = (upgrade?.phase ?? "").lowercased()
        let check = (upgrade?.checkStatus ?? "").lowercased()
        if phase == ProtocolConstants.harnessUpgradePhaseChecking {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_checking), palette.statusInfo)
        }
        if phase == ProtocolConstants.harnessUpgradePhaseUpgrading {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_upgrading), palette.accent)
        }
        if phase == ProtocolConstants.harnessUpgradePhaseFailed {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_failed), palette.badgeDeletion)
        }
        if phase == ProtocolConstants.harnessUpgradePhaseCancelled {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_cancelled), palette.badgeWarning)
        }
        if phase == ProtocolConstants.harnessUpgradePhaseSucceeded {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_succeeded), palette.badgeSuccess)
        }
        if check == ProtocolConstants.harnessCheckUpdateAvailable {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_update_available), palette.accent)
        }
        if phase == ProtocolConstants.harnessUpgradePhaseUpToDate || check == ProtocolConstants.harnessCheckUpToDate {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_up_to_date), palette.badgeSuccess)
        }
        if !info.available {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_unavailable), palette.textMuted)
        }
        if let u = upgrade, !u.supportsUpgrade {
            return (skeinTr(locale, SkeinStr.settings_harnesses_status_external), palette.textMuted)
        }
        return (skeinTr(locale, SkeinStr.settings_harnesses_status_installed), palette.textMuted)
    }

    var body: some View {
        let isActive = upgrade?.isActive == true
        let hasUpdate = upgrade?.hasUpdateAvailable == true
        let supportsCheck = upgrade?.supportsCheck ?? info.supportsUpgradeCheck
        let supportsUpgrade = upgrade?.supportsUpgrade ?? info.supportsUpgrade
        let versionLine = formatHarnessVersionLine(
            current: (upgrade?.currentVersion.isEmpty == false ? upgrade?.currentVersion : nil) ?? info.version,
            latest: upgrade?.latestVersion ?? "",
            hasUpdate: hasUpdate
        )

        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                BrandLogoView(brandId: resolveHarnessBrandId(info.kind), size: 20)
                    .frame(width: 34, height: 34)
                    .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                    .opacity(info.available ? 1.0 : 0.5)

                VStack(alignment: .leading, spacing: 2) {
                    Text(HarnessRegistry.displayName(info.kind, info: info))
                        .font(.skein(size: 14.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                    HStack(spacing: 6) {
                        Text(versionLine.isEmpty ? skeinTr(locale, SkeinStr.settings_harnesses_version_unknown) : versionLine)
                            .font(.skeinMono(size: 11.5))
                            .foregroundStyle(hasUpdate ? palette.accent : palette.textMuted)
                        if !info.models.isEmpty {
                            Text("· \(skeinTr(locale, SkeinStr.settings_harnesses_models_count, info.models.count))")
                                .font(.skein(size: 11.5))
                                .foregroundStyle(palette.textMuted)
                        }
                        if let active = upgrade?.activeSessions, active > 0 {
                            Text("· \(skeinTr(locale, SkeinStr.settings_harnesses_active_sessions, active))")
                                .font(.skein(size: 11, weight: .medium))
                                .foregroundStyle(palette.badgeWarning)
                        }
                    }
                }
                Spacer()
                Text(statusBadge.label)
                    .font(.skein(size: 10.5, weight: .semibold))
                    .foregroundStyle(statusBadge.color)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 3)
                    .background(statusBadge.color.opacity(0.14), in: Capsule())
            }

            if isActive || supportsUpgrade || supportsCheck || !cleanLog.isEmpty {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    if isActive {
                        Button(action: onCancel) {
                            Text(skeinTr(locale, SkeinStr.settings_harnesses_cancel_btn))
                                .font(.skein(size: 12.5, weight: .semibold))
                                .foregroundStyle(palette.badgeDeletion)
                                .padding(.horizontal, SkeinWidgetTokens.space3)
                                .frame(minHeight: 38)
                                .background(palette.badgeDeletion.opacity(0.14), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    } else {
                        if supportsUpgrade {
                            Button(action: onUpgrade) {
                                Text(skeinTr(locale, SkeinStr.settings_harnesses_upgrade_btn))
                                    .font(.skein(size: 12.5, weight: .semibold))
                                    .foregroundStyle(hasUpdate ? palette.primaryButtonColors.foreground : palette.text)
                                    .padding(.horizontal, SkeinWidgetTokens.space3)
                                    .frame(minHeight: 38)
                                    .background(hasUpdate ? palette.primaryButtonColors.background : palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                    .frame(minWidth: 44, minHeight: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                        if supportsCheck {
                            Button(action: onCheck) {
                                Text(skeinTr(locale, SkeinStr.settings_harnesses_check_btn))
                                    .font(.skein(size: 12.5, weight: .medium))
                                    .foregroundStyle(palette.text)
                                    .padding(.horizontal, SkeinWidgetTokens.space3)
                                    .frame(minHeight: 38)
                                    .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                    .frame(minWidth: 44, minHeight: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .disabled(checkBusy)
                        }
                    }

                    if !cleanLog.isEmpty {
                        Button {
                            showLog.toggle()
                        } label: {
                            Text(skeinTr(locale, showLog ? SkeinStr.settings_harnesses_log_hide : SkeinStr.settings_harnesses_log_show))
                                .font(.skein(size: 12.5, weight: .medium))
                                .foregroundStyle(palette.accent)
                                .padding(.horizontal, SkeinWidgetTokens.space2)
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                    Spacer()
                }
            }

            if showLog && !cleanLog.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    HStack {
                        Spacer()
                        Button {
                            #if canImport(UIKit)
                            UIPasteboard.general.string = cleanLog
                            #endif
                            copiedLog = true
                        } label: {
                            Label(
                                skeinTr(locale, copiedLog ? SkeinStr.settings_harnesses_log_copied : SkeinStr.settings_harnesses_copy_log),
                                systemImage: copiedLog ? "checkmark" : "doc.on.doc"
                            )
                            .font(.skein(size: 11.5, weight: .semibold))
                            .foregroundStyle(copiedLog ? palette.badgeSuccess : palette.text)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                    ScrollView(.horizontal, showsIndicators: false) {
                        Text(cleanLog)
                            .font(.skeinMono(size: 11))
                            .foregroundStyle(upgrade?.phase == ProtocolConstants.harnessUpgradePhaseFailed ? palette.badgeDeletion : palette.text)
                            .textSelection(.enabled)
                    }
                }
                .padding(SkeinWidgetTokens.space2)
                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                        .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
                )
            }
        }
        .padding(SkeinWidgetTokens.space3)
        .onChange(of: upgrade?.phase) { next in
            if next == ProtocolConstants.harnessUpgradePhaseUpgrading || next == ProtocolConstants.harnessUpgradePhaseFailed {
                showLog = true
            }
        }
    }
}
