import SwiftUI
import CoreImage
#if canImport(UIKit)
import UIKit
#endif

// MARK: - SkeinAppStore Helpers (Hosts Slice)

extension SkeinAppStore {
    func connectHost(hostId: String) {
        Task {
            do {
                try await client.connectHost(hostId: hostId)
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    func disconnectHost(hostId: String) {
        Task {
            do {
                try await client.disconnectHost(hostId: hostId)
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    func hydrateHost(hostId: String) {
        Task {
            do {
                try await client.hydrateHostWorkspace(hostId: hostId)
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    @discardableResult
    func addHostManually(name: String, mode: String, address: String, token: String) async throws -> String {
        let trimmedAddress = address.trimmingCharacters(in: .whitespacesAndNewlines)
        let trimmedName = name.trimmingCharacters(in: .whitespacesAndNewlines)
        let trimmedToken = token.trimmingCharacters(in: .whitespacesAndNewlines)
        let hostId = "manual-\(UUID().uuidString.prefix(8).lowercased())"
        let host = HostInfo(
            id: hostId,
            name: trimmedName.isEmpty ? trimmedAddress : trimmedName,
            mode: mode,
            address: trimmedAddress
        )
        try await client.addHostManually(host: host, token: trimmedToken)
        hostTokenRepository.saveHost(host, token: trimmedToken)
        return host.id
    }
}

private enum ManualHostAddressValidation: Equatable {
    case empty
    case valid(String)
    case invalidWssScheme
    case invalidAddress
}

private func validateAndNormalizeManualHostAddress(_ raw: String, mode: String) -> ManualHostAddressValidation {
    let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmed.isEmpty else { return .empty }
    if trimmed.rangeOfCharacter(from: .whitespacesAndNewlines) != nil {
        return .invalidAddress
    }

    if mode == ProtocolConstants.transportWss {
        if let schemeRange = trimmed.range(of: "://") {
            let scheme = String(trimmed[..<schemeRange.lowerBound]).lowercased()
            guard scheme == "wss" else {
                return .invalidWssScheme
            }
            let remainder = String(trimmed[schemeRange.upperBound...])
            let normalized = "wss://\(remainder)"
            guard let comps = URLComponents(string: normalized),
                  let host = comps.host,
                  !host.isEmpty else {
                return .invalidAddress
            }
            return .valid(normalized)
        }
        if trimmed.hasPrefix("/") || trimmed.hasPrefix(":") {
            return .invalidAddress
        }
        let lower = trimmed.lowercased()
        for badSchemePrefix in ["http:", "https:", "ws:", "ssh:", "ftp:"] {
            if lower.hasPrefix(badSchemePrefix) {
                return .invalidWssScheme
            }
        }
        let normalized = "wss://\(trimmed)"
        guard let comps = URLComponents(string: normalized),
              let host = comps.host,
              !host.isEmpty else {
            return .invalidAddress
        }
        return .valid(normalized)
    }

    return .valid(trimmed)
}

// MARK: - Hosts Helpers

func compactHostEndpoint(_ rawUrl: String) -> String {
    var s = rawUrl.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !s.isEmpty else { return "" }
    for prefix in ["wss://", "ws://", "https://", "http://"] {
        if s.lowercased().hasPrefix(prefix) {
            s = String(s.dropFirst(prefix.count))
            break
        }
    }
    if let slash = s.firstIndex(of: "/") {
        s = String(s[..<slash])
    }
    return s
}

func formatCountdownMmSs(_ seconds: Int64) -> String {
    let clamped = max(Int64(0), seconds)
    let m = clamped / 60
    let s = clamped % 60
    return String(format: "%02d:%02d", m, s)
}

func formatFingerprintGrouped(_ raw: String) -> String {
    var cleaned = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if cleaned.lowercased().hasPrefix("sha256:") {
        cleaned = String(cleaned.dropFirst("sha256:".count))
    }
    cleaned = cleaned.replacingOccurrences(of: ":", with: "").uppercased()
    guard !cleaned.isEmpty else { return "" }
    var groups: [String] = []
    var idx = cleaned.startIndex
    while idx < cleaned.endIndex {
        let end = cleaned.index(idx, offsetBy: 4, limitedBy: cleaned.endIndex) ?? cleaned.endIndex
        groups.append(String(cleaned[idx..<end]))
        idx = end
    }
    return groups.joined(separator: " ")
}

func localizedPhaseLabel(_ phase: String, locale: String) -> String {
    switch phase {
    case ProtocolConstants.phaseLive:
        return skeinTr(locale, SkeinStr.phase_live)
    case ProtocolConstants.phaseSyncingSeq:
        return skeinTr(locale, SkeinStr.phase_syncing_seq)
    case ProtocolConstants.phaseConnectingWss:
        return skeinTr(locale, SkeinStr.phase_connecting_wss)
    case ProtocolConstants.phaseFallbackRelay:
        return skeinTr(locale, SkeinStr.phase_fallback_relay)
    case ProtocolConstants.phaseConnectingSsh:
        return skeinTr(locale, SkeinStr.phase_connecting_ssh)
    case ProtocolConstants.phaseConnectingLocal:
        return skeinTr(locale, SkeinStr.phase_connecting_local)
    default:
        return skeinTr(locale, SkeinStr.phase_disconnected)
    }
}

func localizedTransportLabel(_ mode: String, locale: String) -> String {
    switch mode {
    case ProtocolConstants.transportWss:
        return skeinTr(locale, SkeinStr.transport_wss)
    case ProtocolConstants.transportRelay:
        return skeinTr(locale, SkeinStr.transport_relay)
    case ProtocolConstants.transportSsh:
        return skeinTr(locale, SkeinStr.transport_ssh)
    default:
        return skeinTr(locale, SkeinStr.transport_local)
    }
}

// MARK: - CoreImage QR Code Mask View

private struct SkeinQrCodeImageView: View {
    let payload: String
    let size: CGFloat

    private var qrMaskImage: UIImage? {
        #if canImport(UIKit)
        guard !payload.isEmpty,
              let data = payload.data(using: .utf8),
              let qrFilter = CIFilter(name: "CIQRCodeGenerator") else {
            return nil
        }
        qrFilter.setValue(data, forKey: "inputMessage")
        qrFilter.setValue("M", forKey: "inputCorrectionLevel")
        guard let outputImage = qrFilter.outputImage else { return nil }

        // Invert so dark QR modules become white (alpha 1) for CIMaskToAlpha template rendering.
        guard let invert = CIFilter(name: "CIColorInvert"),
              let maskToAlpha = CIFilter(name: "CIMaskToAlpha") else {
            return nil
        }
        invert.setValue(outputImage, forKey: kCIInputImageKey)
        guard let inverted = invert.outputImage else { return nil }
        maskToAlpha.setValue(inverted, forKey: kCIInputImageKey)
        guard let alphaMask = maskToAlpha.outputImage else { return nil }

        let context = CIContext()
        let scale = max(8.0, Double(size) * 2.0 / max(1.0, Double(alphaMask.extent.width)))
        let scaled = alphaMask.transformed(by: CGAffineTransform(scaleX: scale, y: scale))
        guard let cgImage = context.createCGImage(scaled, from: scaled.extent) else {
            return nil
        }
        return UIImage(cgImage: cgImage)
        #else
        return nil
        #endif
    }

    var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .fill(SkeinWidgetTokens.qrBackground)
            #if canImport(UIKit)
            if let img = qrMaskImage {
                Image(uiImage: img)
                    .interpolation(.none)
                    .resizable()
                    .renderingMode(.template)
                    .foregroundStyle(SkeinWidgetTokens.qrForeground)
                    .scaledToFit()
                    .padding(SkeinWidgetTokens.space4)
            }
            #endif
        }
        .frame(width: size, height: size)
    }
}

// MARK: - HostsScreen

@MainActor
public struct HostsScreen: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var showManualAddSheet = false
    @State private var inviteHostTarget: HostState?
    @State private var pairedDevicesHostTarget: HostState?
    @State private var pendingRemoveHost: HostState?

    public init() {}

    private var liveCount: Int {
        store.snapshot.hosts.filter { $0.isLive || $0.host.connected }.count
    }

    public var body: some View {
        let hosts = store.snapshot.hosts

        ScrollView {
            LazyVStack(spacing: SkeinWidgetTokens.space3) {
                if hosts.isEmpty {
                    emptyState
                } else {
                    HStack {
                        Text(skeinTr(locale, SkeinStr.hosts_title))
                            .font(.skein(size: 13, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .textCase(.uppercase)
                        Spacer()
                        Text("\(liveCount) / \(hosts.count)")
                            .font(.skeinMono(size: 12, weight: .semibold))
                            .foregroundStyle(liveCount > 0 ? palette.badgeSuccess : palette.textMuted)
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space1)

                    ForEach(hosts) { hs in
                        HostStatusCardView(
                            hostState: hs,
                            onConnect: { store.connectHost(hostId: hs.host.id) },
                            onDisconnect: { store.disconnectHost(hostId: hs.host.id) },
                            onHydrate: { store.hydrateHost(hostId: hs.host.id) },
                            onGenerateInvite: { inviteHostTarget = hs },
                            onOpenPairedDevices: { pairedDevicesHostTarget = hs },
                            onRemove: { pendingRemoveHost = hs }
                        )
                    }
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
        }
        .background(palette.background.ignoresSafeArea())
        .navigationTitle(skeinTr(locale, SkeinStr.hosts_title))
        .toolbar {
            ToolbarItemGroup(placement: .topBarTrailing) {
                Button {
                    showManualAddSheet = true
                } label: {
                    Image(systemName: "plus")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(skeinTr(locale, SkeinStr.hosts_add_manual))

                Button {
                    store.openQrPairing()
                } label: {
                    Image(systemName: "qrcode.viewfinder")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(palette.accent)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(skeinTr(locale, SkeinStr.hosts_pair_action))
            }
        }
        .sheet(isPresented: $showManualAddSheet) {
            ManualHostSheet()
                .presentationDetents([.large])
        }
        .sheet(item: $inviteHostTarget) { hs in
            PairInviteQrSheet(hostState: hs)
                .presentationDetents([.medium, .large])
        }
        .sheet(item: $pairedDevicesHostTarget) { hs in
            PairedClientsSheet(hostState: hs)
                .presentationDetents([.medium, .large])
        }
        .confirmationDialog(
            pendingRemoveHost?.host.name ?? "",
            isPresented: Binding(
                get: { pendingRemoveHost != nil },
                set: { if !$0 { pendingRemoveHost = nil } }
            ),
            titleVisibility: .visible
        ) {
            Button(skeinTr(locale, SkeinStr.hosts_delete), role: .destructive) {
                if let target = pendingRemoveHost {
                    store.removeHost(hostId: target.host.id)
                }
                pendingRemoveHost = nil
            }
            Button(skeinTr(locale, SkeinStr.common_cancel), role: .cancel) {
                pendingRemoveHost = nil
            }
        }
    }

    private var emptyState: some View {
        let primary = palette.primaryButtonColors
        return VStack(spacing: SkeinWidgetTokens.space4) {
            SkeinMascotView(pose: .empty, size: 72)
            VStack(spacing: SkeinWidgetTokens.spaceTight) {
                Text(skeinTr(locale, SkeinStr.hosts_empty_title))
                    .font(.skein(size: 18, weight: .semibold))
                    .foregroundStyle(palette.text)
                Text(skeinTr(locale, SkeinStr.hosts_empty_body))
                    .font(.skein(size: 14))
                    .foregroundStyle(palette.textMuted)
                    .multilineTextAlignment(.center)
            }

            HStack(spacing: SkeinWidgetTokens.space2) {
                Button {
                    store.openQrPairing()
                } label: {
                    Label(skeinTr(locale, SkeinStr.hosts_pair_action), systemImage: "qrcode.viewfinder")
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(primary.foreground)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Button {
                    showManualAddSheet = true
                } label: {
                    Label(skeinTr(locale, SkeinStr.hosts_add_manual), systemImage: "terminal")
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                .strokeBorder(palette.borderControl, lineWidth: 0.75)
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.vertical, SkeinWidgetTokens.space6 * 1.2)
        .padding(.horizontal, SkeinWidgetTokens.space4)
    }
}

// MARK: - HostStatusCardView

@MainActor
private struct HostStatusCardView: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let hostState: HostState
    let onConnect: () -> Void
    let onDisconnect: () -> Void
    let onHydrate: () -> Void
    let onGenerateInvite: () -> Void
    let onOpenPairedDevices: () -> Void
    let onRemove: () -> Void

    private var host: HostInfo { hostState.host }
    private var isConnectingOrSyncing: Bool { hostState.isConnectingOrSyncing }
    private var isConnected: Bool { hostState.isLive || (host.connected && !isConnectingOrSyncing) }

    private var statusColor: Color {
        if isConnectingOrSyncing { return palette.badgeWarning }
        if isConnected { return palette.badgeSuccess }
        return palette.textMuted.opacity(0.45)
    }

    private var transportColor: Color {
        switch hostState.effectiveMode {
        case ProtocolConstants.transportRelay:
            return palette.statusRelay
        case ProtocolConstants.transportWss:
            return palette.statusInfo
        case ProtocolConstants.transportSsh:
            return palette.statusSteer
        default:
            return palette.textMuted
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceSnug) {
            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                if isConnectingOrSyncing {
                    ProgressView()
                        .controlSize(.small)
                        .tint(palette.badgeWarning)
                        .frame(width: 14, height: 14)
                } else {
                    Circle()
                        .fill(statusColor)
                        .frame(width: 9, height: 9)
                }

                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        Text(host.name.isEmpty ? host.id : host.name)
                            .font(.skein(size: 16, weight: .semibold))
                            .foregroundStyle(palette.text)
                            .lineLimit(1)

                        Text(localizedTransportLabel(hostState.effectiveMode, locale: locale))
                            .font(.skeinMono(size: 10.5, weight: .semibold))
                            .foregroundStyle(transportColor)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(transportColor.opacity(0.14), in: Capsule())
                    }

                    let endpoint = compactHostEndpoint(host.address)
                    let phaseText = localizedPhaseLabel(hostState.phase, locale: locale)
                    Text(endpoint.isEmpty ? phaseText : "\(phaseText) · \(endpoint)")
                        .font(.skein(size: 12.5))
                        .foregroundStyle(isConnectingOrSyncing ? palette.badgeWarning : palette.textMuted)
                        .lineLimit(1)
                }

                Spacer()

                if !host.daemonVersion.isEmpty {
                    Text("v\(host.daemonVersion)")
                        .font(.skeinMono(size: 11))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM))
                }
            }

            if hostState.isSyncing {
                let pct: Int = {
                    if let p = hostState.syncProgressPercent { return p }
                    if let live = store.syncProgressByHost[hostState.host.id],
                       let p = calculateSyncProgressPercent(localSeq: live.replayed, targetSeq: live.target) {
                        return p
                    }
                    return 0
                }()
                let fraction = store.syncProgressFraction(for: hostState)
                VStack(alignment: .leading, spacing: 4) {
                    Text(skeinTr(locale, SkeinStr.sync_progress_label, pct))
                        .font(.skeinMono(size: 11.5))
                        .foregroundStyle(palette.badgeWarning)
                    if let fraction {
                        ProgressView(value: fraction)
                            .tint(palette.badgeWarning)
                    } else {
                        ProgressView()
                            .tint(palette.badgeWarning)
                    }
                }
            }

            if !host.relayUrl.isEmpty {
                HStack(spacing: 4) {
                    Image(systemName: "lock.shield")
                        .font(.system(size: 11))
                        .foregroundStyle(palette.statusRelay)
                    Text(skeinTr(locale, SkeinStr.hosts_relay_ready))
                        .font(.skein(size: 11.5, weight: .medium))
                        .foregroundStyle(palette.statusRelay)
                }
            }

            if !host.certFingerprintSha256.isEmpty {
                let formattedFingerprint = formatFingerprintGrouped(host.certFingerprintSha256)
                Text(skeinTr(locale, SkeinStr.hosts_fingerprint_label, formattedFingerprint))
                    .font(.skeinMono(size: 10.5))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }

            if let rpcError = hostState.lastError {
                Text(SkeinErrorLocalizer.fromRpcError(rpcError).resolve(localeTag: locale))
                    .font(.skein(size: 12))
                    .foregroundStyle(palette.badgeDeletion)
                    .fixedSize(horizontal: false, vertical: true)
            }

            // Actions bar
            HStack(spacing: SkeinWidgetTokens.space2) {
                if isConnected || isConnectingOrSyncing {
                    Button(action: onDisconnect) {
                        Text(skeinTr(locale, SkeinStr.hosts_disconnect))
                            .font(.skein(size: 13, weight: .semibold))
                            .foregroundStyle(palette.text)
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .frame(minWidth: 44, minHeight: 44)
                            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                } else {
                    let primary = palette.primaryButtonColors
                    Button(action: onConnect) {
                        Text(skeinTr(locale, SkeinStr.hosts_connect))
                            .font(.skein(size: 13, weight: .semibold))
                            .foregroundStyle(primary.foreground)
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .frame(minWidth: 44, minHeight: 44)
                            .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }

                if isConnected {
                    Button(action: onGenerateInvite) {
                        Image(systemName: "qrcode")
                            .font(.system(size: 15, weight: .medium))
                            .foregroundStyle(palette.accent)
                            .frame(width: 44, height: 44)
                            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.hosts_invite_action))
                }

                Spacer()

                Menu {
                    if isConnected {
                        Button(action: onGenerateInvite) {
                            Label(skeinTr(locale, SkeinStr.hosts_invite_action), systemImage: "qrcode")
                        }
                        Button(action: onHydrate) {
                            Label(skeinTr(locale, SkeinStr.common_refresh), systemImage: "arrow.clockwise")
                        }
                        Button(action: onOpenPairedDevices) {
                            Label(skeinTr(locale, SkeinStr.hosts_paired_devices_title), systemImage: "iphone")
                        }
                        Button(action: onConnect) {
                            Label(skeinTr(locale, SkeinStr.hosts_reconnect), systemImage: "arrow.triangle.2.circlepath")
                        }
                    }
                    Button(role: .destructive, action: onRemove) {
                        Label(skeinTr(locale, SkeinStr.hosts_delete), systemImage: "trash")
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(skeinTr(locale, SkeinStr.thread_action_more))
            }
        }
        .padding(SkeinWidgetTokens.space4)
        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
        )
    }
}

// MARK: - Manual Host Addition Sheet

@MainActor
private struct ManualHostSheet: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    @State private var name = ""
    @State private var mode = ProtocolConstants.transportWss
    @State private var address = ""
    @State private var token = ""
    @State private var isSubmitting = false
    @State private var errorText: String?
    @State private var lastFailedHostId: String?

    private let modes: [String] = [
        ProtocolConstants.transportLocal,
        ProtocolConstants.transportSsh,
        ProtocolConstants.transportWss
    ]

    private var addressValidation: ManualHostAddressValidation {
        validateAndNormalizeManualHostAddress(address, mode: mode)
    }

    private var normalizedAddress: String? {
        if case .valid(let value) = addressValidation {
            return value
        }
        return nil
    }

    private var validationErrorText: String? {
        switch addressValidation {
        case .empty, .valid:
            return nil
        case .invalidWssScheme:
            return skeinTr(
                locale,
                SkeinStr.err_generic,
                ProtocolConstants.errInvalidParams,
                "\(skeinTr(locale, SkeinStr.transport_wss)) (wss://)"
            )
        case .invalidAddress:
            return skeinTr(
                locale,
                SkeinStr.err_generic,
                ProtocolConstants.errInvalidParams,
                skeinTr(locale, SkeinStr.hosts_manual_address_label)
            )
        }
    }

    private var visibleErrorText: String? {
        validationErrorText ?? errorText
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField(skeinTr(locale, SkeinStr.hosts_manual_name_label), text: $name)
                        .font(.skein(size: 15))
                        .foregroundStyle(palette.text)

                    Picker(skeinTr(locale, SkeinStr.hosts_manual_mode_label), selection: $mode) {
                        ForEach(modes, id: \.self) { m in
                            Text(localizedTransportLabel(m, locale: locale)).tag(m)
                        }
                    }
                    .pickerStyle(.segmented)

                    TextField(skeinTr(locale, SkeinStr.hosts_manual_address_label), text: $address)
                        .font(.skeinMono(size: 14))
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .foregroundStyle(palette.text)

                    SecureField(skeinTr(locale, SkeinStr.hosts_manual_token_label), text: $token)
                        .font(.skeinMono(size: 14))
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .foregroundStyle(palette.text)
                }
                .listRowBackground(palette.surface)

                if let visibleErrorText {
                    Section {
                        Text(visibleErrorText)
                            .font(.skein(size: 13))
                            .foregroundStyle(palette.badgeDeletion)
                    }
                    .listRowBackground(palette.badgeDeletion.opacity(0.1))
                }
            }
            .scrollContentBackground(.hidden)
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.hosts_manual_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(skeinTr(locale, SkeinStr.common_cancel)) {
                        dismiss()
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(skeinTr(locale, SkeinStr.hosts_manual_submit)) {
                        submit()
                    }
                    .disabled(isSubmitting || normalizedAddress == nil)
                }
            }
            .onChange(of: mode) { _ in
                errorText = nil
            }
            .onChange(of: address) { _ in
                errorText = nil
            }
        }
        .presentationDetents([.large])
    }

    private func submit() {
        guard let targetAddress = normalizedAddress, !isSubmitting else { return }
        errorText = nil
        isSubmitting = true
        Task { @MainActor in
            defer { isSubmitting = false }
            if let prevId = lastFailedHostId {
                try? await store.client.removeHost(hostId: prevId)
                store.hostTokenRepository.removeHost(hostId: prevId)
                lastFailedHostId = nil
            }
            do {
                let addedHostId = try await store.addHostManually(
                    name: name,
                    mode: mode,
                    address: targetAddress,
                    token: token
                )
                do {
                    try await store.client.connectHost(hostId: addedHostId)
                    dismiss()
                } catch {
                    lastFailedHostId = addedHostId
                    let spec = SkeinErrorLocalizer.fromError(error)
                    errorText = spec.resolve(localeTag: locale)
                    store.showToast(title: spec, tone: .danger)
                }
            } catch {
                let spec = SkeinErrorLocalizer.fromError(error)
                errorText = spec.resolve(localeTag: locale)
                store.showToast(title: spec, tone: .danger)
            }
        }
    }
}

// MARK: - 5-Min Pair Invite QR Sheet

@MainActor
private struct PairInviteQrSheet: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    let hostState: HostState

    @State private var invite: PairingBundle?
    @State private var isLoading = false
    @State private var errorText: String?
    @State private var copied = false

    private var invitePayloadJSON: String {
        guard let inv = invite else { return "" }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys, .withoutEscapingSlashes]
        guard let data = try? encoder.encode(inv),
              let json = String(data: data, encoding: .utf8) else {
            return ""
        }
        return json
    }

    var body: some View {
        let payload = invitePayloadJSON
        NavigationStack {
            ScrollView {
                VStack(spacing: SkeinWidgetTokens.space4) {
                    Text(hostState.host.name.isEmpty ? hostState.host.id : hostState.host.name)
                        .font(.skein(size: 16, weight: .semibold))
                        .foregroundStyle(palette.text)

                    if isLoading {
                        ProgressView()
                            .tint(palette.accent)
                            .frame(width: 240, height: 240)
                    } else if let errorText {
                        Text(errorText)
                            .font(.skein(size: 13.5))
                            .foregroundStyle(palette.badgeDeletion)
                            .multilineTextAlignment(.center)
                            .padding(SkeinWidgetTokens.space4)
                    } else if let inv = invite {
                        if !payload.isEmpty {
                            SkeinQrCodeImageView(payload: payload, size: 248)
                        }

                        if !inv.oneTimeCode.isEmpty {
                            VStack(spacing: 4) {
                                Text(skeinTr(locale, SkeinStr.pairing_code_label))
                                    .font(.skein(size: 12))
                                    .foregroundStyle(palette.textMuted)
                                Text(inv.oneTimeCode)
                                    .font(.skeinMono(size: 20, weight: .bold))
                                    .foregroundStyle(palette.text)
                                    .textSelection(.enabled)
                            }
                        }

                        if let expiresMs = parseIsoTimestampMs(inv.expiresAt) {
                            TimelineView(.periodic(from: .now, by: 1)) { ctx in
                                let nowMs = Int64(ctx.date.timeIntervalSince1970 * 1000)
                                let remSec = max(Int64(0), (expiresMs - nowMs) / 1000)
                                Text(
                                    remSec == 0
                                        ? skeinTr(locale, SkeinStr.pairing_countdown_expired)
                                        : skeinTr(locale, SkeinStr.pairing_countdown_remaining, formatCountdownMmSs(remSec))
                                )
                                .font(.skeinMono(size: 13, weight: .semibold))
                                .foregroundStyle(remSec == 0 ? palette.badgeDeletion : palette.badgeWarning)
                            }
                        }

                        HStack(spacing: SkeinWidgetTokens.space2) {
                            Button {
                                guard !payload.isEmpty else { return }
                                #if canImport(UIKit)
                                UIPasteboard.general.string = payload
                                #endif
                                copied = true
                                store.showToast(title: .key(SkeinStr.common_copied), tone: .success)
                            } label: {
                                Label(
                                    skeinTr(locale, copied ? SkeinStr.common_copied : SkeinStr.hosts_invite_copy_json),
                                    systemImage: copied ? "checkmark" : "doc.on.doc"
                                )
                                .font(.skein(size: 13.5, weight: .semibold))
                                .foregroundStyle(palette.text)
                                .frame(maxWidth: .infinity, minHeight: 44)
                                .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                        .strokeBorder(palette.borderControl, lineWidth: 0.75)
                                )
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .disabled(payload.isEmpty)

                            Button {
                                loadInvite()
                            } label: {
                                Label(skeinTr(locale, SkeinStr.hosts_invite_regenerate), systemImage: "arrow.clockwise")
                                    .font(.skein(size: 13.5, weight: .semibold))
                                    .foregroundStyle(palette.primaryButtonColors.foreground)
                                    .frame(maxWidth: .infinity, minHeight: 44)
                                    .background(palette.primaryButtonColors.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                .padding(SkeinWidgetTokens.space4)
            }
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.hosts_invite_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(skeinTr(locale, SkeinStr.common_close)) { dismiss() }
                }
            }
            .task {
                if invite == nil { loadInvite() }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func loadInvite() {
        copied = false
        errorText = nil
        isLoading = true
        Task { @MainActor in
            defer { isLoading = false }
            do {
                invite = try await store.client.createPairInvite(hostId: hostState.host.id)
            } catch {
                errorText = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
            }
        }
    }
}

// MARK: - Paired Clients & Revoke Sheet

@MainActor
private struct PairedClientsSheet: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    let hostState: HostState

    @State private var clients: [PairedClient] = []
    @State private var isLoading = false
    @State private var errorText: String?

    var body: some View {
        NavigationStack {
            List {
                if isLoading && clients.isEmpty {
                    ProgressView()
                        .tint(palette.accent)
                        .listRowBackground(palette.surface)
                } else if let errorText {
                    Text(errorText)
                        .font(.skein(size: 13))
                        .foregroundStyle(palette.badgeDeletion)
                        .listRowBackground(palette.surface)
                } else if clients.isEmpty {
                    Text(skeinTr(locale, SkeinStr.hosts_paired_devices_empty))
                        .font(.skein(size: 14))
                        .foregroundStyle(palette.textMuted)
                        .listRowBackground(palette.surface)
                } else {
                    ForEach(clients) { client in
                        HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 6) {
                                    Text(client.clientName.isEmpty ? client.id : client.clientName)
                                        .font(.skein(size: 15, weight: .semibold))
                                        .foregroundStyle(palette.text)
                                    if client.revoked {
                                        Text(skeinTr(locale, SkeinStr.hosts_revoked_badge))
                                            .font(.skein(size: 10.5, weight: .semibold))
                                            .foregroundStyle(palette.badgeDeletion)
                                            .padding(.horizontal, 6)
                                            .padding(.vertical, 2)
                                            .background(palette.badgeDeletion.opacity(0.14), in: Capsule())
                                    }
                                }
                                Text("\(client.clientPlatform) · \(formatRelativeAge(from: client.lastSeenAt.isEmpty ? client.issuedAt : client.lastSeenAt, localeTag: locale))")
                                    .font(.skeinMono(size: 11.5))
                                    .foregroundStyle(palette.textMuted)
                            }
                            Spacer()
                            if !client.revoked {
                                Button(role: .destructive) {
                                    revoke(clientId: client.id)
                                } label: {
                                    Text(skeinTr(locale, SkeinStr.hosts_revoke_device))
                                        .font(.skein(size: 13, weight: .semibold))
                                        .foregroundStyle(palette.badgeDeletion)
                                        .padding(.horizontal, SkeinWidgetTokens.space3)
                                        .frame(minWidth: 44, minHeight: 44)
                                        .background(palette.badgeDeletion.opacity(0.12), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                        .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                            }
                        }
                        .padding(.vertical, 4)
                        .listRowBackground(palette.surface)
                    }
                }
            }
            .scrollContentBackground(.hidden)
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.hosts_paired_devices_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button(skeinTr(locale, SkeinStr.common_refresh)) {
                        loadClients()
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(skeinTr(locale, SkeinStr.common_close)) { dismiss() }
                }
            }
            .task { loadClients() }
        }
        .presentationDetents([.medium, .large])
    }

    private func loadClients() {
        errorText = nil
        isLoading = true
        Task {
            defer { isLoading = false }
            do {
                clients = try await store.client.listPairedClients(hostId: hostState.host.id)
            } catch {
                errorText = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
            }
        }
    }

    private func revoke(clientId: String) {
        Task {
            do {
                try await store.client.revokePairedClient(hostId: hostState.host.id, clientId: clientId)
                loadClients()
            } catch {
                errorText = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
            }
        }
    }
}
