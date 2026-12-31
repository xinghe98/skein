import SwiftUI
#if canImport(AVFoundation)
import AVFoundation
#endif
#if canImport(UIKit)
import UIKit
#endif

// MARK: - PairingScreen (Scan QR / Paste Code)

@MainActor
public struct PairingScreen: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    @State private var selectedTab: Int = 0
    @State private var rawInput: String = ""
    @State private var previewDto: PairingPreviewDto?
    @State private var parseError: UiMessageSpec?
    @State private var isShortCodeHint: Bool = false
    @State private var isPairingInFlight: Bool = false
    @State private var parseTask: Task<Void, Never>?

    public init() {}

    public var body: some View {
        ScrollView {
            VStack(spacing: SkeinWidgetTokens.space4) {
                Picker("", selection: $selectedTab) {
                    Text(skeinTr(locale, SkeinStr.pairing_tab_scan)).tag(0)
                    Text(skeinTr(locale, SkeinStr.pairing_tab_paste)).tag(1)
                }
                .pickerStyle(.segmented)

                if selectedTab == 0 {
                    QrScannerContainerView(
                        onCodeDetected: { payload in
                            rawInput = payload
                            selectedTab = 1
                            scheduleParse(payload)
                        },
                        onSwitchToPaste: {
                            selectedTab = 1
                        }
                    )
                    .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                            .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
                    )
                } else {
                    pasteInputCard
                }

                if let parseError {
                    let accent = isShortCodeHint ? palette.badgeWarning : palette.badgeDeletion
                    Text(parseError.resolve(localeTag: locale))
                        .font(.skein(size: 13.5))
                        .foregroundStyle(accent)
                        .padding(SkeinWidgetTokens.space4)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(accent.opacity(0.12), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                                .strokeBorder(accent.opacity(0.35), lineWidth: 0.75)
                        )
                }

                if let preview = previewDto {
                    PairingBundlePreviewCardView(
                        preview: preview,
                        isPairingInFlight: isPairingInFlight,
                        onConnect: { submitPair() }
                    )
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
        }
        .background(palette.background.ignoresSafeArea())
        .navigationTitle(skeinTr(locale, SkeinStr.pairing_title))
        .onDisappear {
            parseTask?.cancel()
        }
    }

    private var pasteInputCard: some View {
        let primary = palette.primaryButtonColors
        return VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
            HStack {
                Text(skeinTr(locale, SkeinStr.pairing_paste_label))
                    .font(.skein(size: 15, weight: .semibold))
                    .foregroundStyle(palette.text)
                Spacer()
                Button {
                    #if canImport(UIKit)
                    if let pasted = UIPasteboard.general.string, !pasted.isEmpty {
                        rawInput = pasted
                        scheduleParse(pasted)
                    }
                    #endif
                } label: {
                    Label(skeinTr(locale, SkeinStr.pairing_paste_clipboard), systemImage: "doc.on.clipboard")
                        .font(.skein(size: 12.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }

            TextEditor(text: Binding(
                get: { rawInput },
                set: { next in
                    rawInput = next
                    scheduleParse(next)
                }
            ))
            .font(.skeinMono(size: 12.5))
            .foregroundStyle(palette.text)
            .scrollContentBackground(.hidden)
            .frame(minHeight: 120, maxHeight: 180)
            .padding(SkeinWidgetTokens.space2)
            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                    .strokeBorder(palette.borderControl, lineWidth: 0.75)
            )
            .overlay(alignment: .topLeading) {
                if rawInput.isEmpty {
                    Text(skeinTr(locale, SkeinStr.pairing_paste_placeholder))
                        .font(.skeinMono(size: 12.5))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .padding(.vertical, SkeinWidgetTokens.space3)
                        .allowsHitTesting(false)
                }
            }

            if !rawInput.isEmpty {
                HStack {
                    Spacer()
                    Button {
                        rawInput = ""
                        previewDto = nil
                        parseError = nil
                        isShortCodeHint = false
                    } label: {
                        Text(skeinTr(locale, SkeinStr.pairing_clear_button))
                            .font(.skein(size: 12.5, weight: .medium))
                            .foregroundStyle(palette.text)
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .frame(minWidth: 44, minHeight: 44)
                            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }

            if previewDto == nil && parseError == nil {
                Text(skeinTr(locale, SkeinStr.pairing_paste_guide))
                    .font(.skein(size: 12.5))
                    .foregroundStyle(palette.textMuted)

                Button {} label: {
                    Text(skeinTr(locale, SkeinStr.pairing_connect_button))
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(primary.foreground)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(true)
                .opacity(0.45)
            }
        }
        .padding(SkeinWidgetTokens.space4)
        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
        )
    }

    private func scheduleParse(_ input: String) {
        parseTask?.cancel()
        let trimmed = input.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            previewDto = nil
            parseError = nil
            isShortCodeHint = false
            return
        }

        if SkeinErrorLocalizer.isPairingShortCode(trimmed) {
            previewDto = nil
            isShortCodeHint = true
            parseError = .key(SkeinStr.pairing_short_code_hint)
            return
        }

        isShortCodeHint = false
        parseTask = Task { @MainActor in
            try? await Task.sleep(nanoseconds: 180_000_000)
            guard !Task.isCancelled else { return }
            do {
                let parsed = try await store.client.parsePairingPreview(trimmed)
                previewDto = parsed
                parseError = nil
            } catch {
                // Fallback direct JSON decode ONLY if bridge is unlinked in preview/tests.
                if !store.client.isLinked,
                   let data = trimmed.data(using: .utf8),
                   let local = try? JSONDecoder().decode(PairingBundle.self, from: data),
                   local.schemaVersion.trimmingCharacters(in: .whitespacesAndNewlines) == ProtocolConstants.schemaVersion,
                   !local.hostName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                   (local.hasDirectWss || local.hasRelayFallback) {
                    let expiresMs = parseIsoTimestampMs(local.expiresAt) ?? 0
                    let nowMs = Int64(Date().timeIntervalSince1970 * 1000)
                    previewDto = PairingPreviewDto(
                        hostName: local.hostName.trimmingCharacters(in: .whitespacesAndNewlines),
                        wssUrl: local.wssUrl.trimmingCharacters(in: .whitespacesAndNewlines),
                        certFingerprintSha256: local.certFingerprintSha256.trimmingCharacters(in: .whitespacesAndNewlines),
                        hasDirectWSS: local.hasDirectWss,
                        hasRelayFallback: local.hasRelayFallback,
                        relayUrl: local.relay?.relayUrl.trimmingCharacters(in: .whitespacesAndNewlines) ?? "",
                        relayRouteId: local.relay?.routeId.trimmingCharacters(in: .whitespacesAndNewlines) ?? "",
                        oneTimeCode: local.oneTimeCode.trimmingCharacters(in: .whitespacesAndNewlines),
                        expiresAtUnixMs: expiresMs,
                        expired: expiresMs > 0 && expiresMs <= nowMs
                    )
                    parseError = nil
                } else {
                    let localizedDetail = SkeinErrorLocalizer.fromError(error)
                        .resolve(localeTag: locale)
                        .trimmingCharacters(in: .whitespacesAndNewlines)
                    let detail = localizedDetail.isEmpty ? error.localizedDescription : localizedDetail
                    previewDto = nil
                    parseError = .key(SkeinStr.pairing_parse_error, [detail])
                }
            }
        }
    }

    private func submitPair() {
        let payload = rawInput.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !payload.isEmpty, !isPairingInFlight else { return }
        isPairingInFlight = true
        parseError = nil
        Task { @MainActor in
            defer { isPairingInFlight = false }
            do {
                _ = try await store.pairWithBundleJSON(payload)
                store.navigationPath = []
                dismiss()
            } catch {
                parseError = SkeinErrorLocalizer.fromError(error)
            }
        }
    }
}

// MARK: - Pairing Bundle Preview Card

@MainActor
private struct PairingBundlePreviewCardView: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let preview: PairingPreviewDto
    let isPairingInFlight: Bool
    let onConnect: () -> Void

    var body: some View {
        let primary = palette.primaryButtonColors

        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            let nowMs = Int64(ctx.date.timeIntervalSince1970 * 1000)
            let hasExpiry = preview.expiresAtUnixMs > 0
            let isExpired = preview.expired || (hasExpiry && preview.expiresAtUnixMs <= nowMs)
            let remainingMs = hasExpiry ? max(Int64(0), preview.expiresAtUnixMs - nowMs) : Int64(0)
            let remainingSec: Int64 = isExpired ? 0 : max(Int64(1), (remainingMs + 999) / 1000)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                    Image(systemName: "network.badge.shield.half.filled")
                        .font(.system(size: 20, weight: .semibold))
                        .foregroundStyle(isExpired ? palette.badgeDeletion : palette.accent)
                    Text(preview.hostName.isEmpty ? preview.wssUrl : preview.hostName)
                        .font(.skein(size: 17, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                    Spacer()
                    if isExpired {
                        Text(skeinTr(locale, SkeinStr.pairing_expired_badge))
                            .font(.skeinMono(size: 11, weight: .semibold))
                            .foregroundStyle(palette.badgeDeletion)
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, 3)
                            .background(palette.badgeDeletion.opacity(0.14), in: Capsule())
                    }
                }

                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if preview.hasDirectWSS {
                        Text(skeinTr(locale, SkeinStr.pairing_channel_wss))
                            .font(.skein(size: 11.5, weight: .semibold))
                            .foregroundStyle(palette.statusInfo)
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, 3)
                            .background(palette.statusInfo.opacity(0.14), in: Capsule())
                    }
                    if preview.hasRelayFallback {
                        Text(skeinTr(locale, SkeinStr.pairing_channel_relay))
                            .font(.skein(size: 11.5, weight: .semibold))
                            .foregroundStyle(palette.statusRelay)
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, 3)
                            .background(palette.statusRelay.opacity(0.14), in: Capsule())
                    }
                }

                if !preview.wssUrl.isEmpty || !preview.certFingerprintSha256.isEmpty || !preview.relayUrl.isEmpty || !preview.relayRouteId.isEmpty {
                    VStack(alignment: .leading, spacing: 6) {
                        if !preview.wssUrl.isEmpty {
                            Text(preview.wssUrl)
                                .font(.skeinMono(size: 12))
                                .foregroundStyle(palette.textMuted)
                                .textSelection(.enabled)
                        }
                        if !preview.certFingerprintSha256.isEmpty {
                            Text(skeinTr(locale, SkeinStr.hosts_fingerprint_label, formatFingerprintGrouped(preview.certFingerprintSha256)))
                                .font(.skeinMono(size: 11))
                                .foregroundStyle(palette.textMuted)
                                .textSelection(.enabled)
                        }
                        if !preview.relayUrl.isEmpty {
                            Text(preview.relayUrl)
                                .font(.skeinMono(size: 11))
                                .foregroundStyle(palette.statusRelay)
                                .lineLimit(2)
                                .textSelection(.enabled)
                        }
                        if !preview.relayRouteId.isEmpty {
                            Text(preview.relayRouteId)
                                .font(.skeinMono(size: 11))
                                .foregroundStyle(palette.statusRelay)
                                .lineLimit(1)
                                .textSelection(.enabled)
                        }
                    }
                    .padding(SkeinWidgetTokens.space3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                }

                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(skeinTr(locale, SkeinStr.pairing_code_label))
                            .font(.skein(size: 11.5))
                            .foregroundStyle(palette.textMuted)
                        Text(preview.oneTimeCode)
                            .font(.skeinMono(size: 16, weight: .bold))
                            .foregroundStyle(palette.text)
                    }
                    Spacer()
                    if hasExpiry || preview.expired {
                        Text(
                            isExpired
                                ? skeinTr(locale, SkeinStr.pairing_countdown_expired)
                                : skeinTr(locale, SkeinStr.pairing_countdown_remaining, formatCountdownMmSs(remainingSec))
                        )
                        .font(.skeinMono(size: 12.5, weight: .semibold))
                        .foregroundStyle(isExpired ? palette.badgeDeletion : palette.badgeWarning)
                    }
                }
                .padding(SkeinWidgetTokens.space3)
                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))

                Button(action: onConnect) {
                    Text(skeinTr(locale, isPairingInFlight ? SkeinStr.pairing_connecting_button : SkeinStr.pairing_connect_button))
                        .font(.skein(size: 14.5, weight: .semibold))
                        .foregroundStyle(primary.foreground)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(isExpired || isPairingInFlight)
                .opacity((isExpired || isPairingInFlight) ? 0.45 : 1.0)
            }
            .padding(SkeinWidgetTokens.space4)
            .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                    .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
            )
        }
    }
}

// MARK: - Native Camera QR Scanner Container

@MainActor
private struct QrScannerContainerView: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let onCodeDetected: (String) -> Void
    let onSwitchToPaste: () -> Void

    @State private var torchEnabled = false
    @State private var cameraAvailable: Bool = Self.checkCameraHardwareAvailable()
    @State private var authStatus: CameraAuthState = Self.currentCameraAuthState()

    enum CameraAuthState {
        case authorized
        case notDetermined
        case denied
    }

    private static func checkCameraHardwareAvailable() -> Bool {
        #if targetEnvironment(simulator)
        return false
        #elseif canImport(AVFoundation)
        return AVCaptureDevice.default(for: .video) != nil
        #else
        return false
        #endif
    }

    private static func currentCameraAuthState() -> CameraAuthState {
        #if canImport(AVFoundation)
        switch AVCaptureDevice.authorizationStatus(for: .video) {
        case .authorized: return .authorized
        case .notDetermined: return .notDetermined
        default: return .denied
        }
        #else
        return .denied
        #endif
    }

    var body: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            if !cameraAvailable {
                unavailableView
            } else if authStatus == .authorized {
                liveScannerView
            } else {
                permissionPromptView
            }
        }
        .padding(SkeinWidgetTokens.space4)
        .onAppear {
            authStatus = Self.currentCameraAuthState()
        }
        .onDisappear {
            torchEnabled = false
        }
        #if canImport(UIKit)
        .onReceive(NotificationCenter.default.publisher(for: UIApplication.didBecomeActiveNotification)) { _ in
            authStatus = Self.currentCameraAuthState()
        }
        #endif
    }

    private var liveScannerView: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            ZStack(alignment: .bottomTrailing) {
                #if canImport(AVFoundation) && canImport(UIKit)
                CameraQrScannerRepresentable(
                    torchEnabled: torchEnabled,
                    onCodeDetected: onCodeDetected
                )
                .frame(height: 280)
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                #endif

                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                    .strokeBorder(palette.accent.opacity(0.7), lineWidth: 2)
                    .frame(height: 280)
                    .allowsHitTesting(false)

                Button {
                    torchEnabled.toggle()
                } label: {
                    Image(systemName: torchEnabled ? "flashlight.on.fill" : "flashlight.off.fill")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .background(palette.surface.opacity(0.88), in: Circle())
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .padding(SkeinWidgetTokens.space3)
                .accessibilityLabel(skeinTr(locale, torchEnabled ? SkeinStr.pairing_torch_off : SkeinStr.pairing_torch_on))
            }

            Text(skeinTr(locale, SkeinStr.pairing_scan_hint))
                .font(.skein(size: 13))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
        }
    }

    private var permissionPromptView: some View {
        let primary = palette.primaryButtonColors
        return VStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: "camera.viewfinder")
                .font(.system(size: 36))
                .foregroundStyle(palette.accent)
            Text(skeinTr(locale, SkeinStr.pairing_camera_title))
                .font(.skein(size: 16, weight: .semibold))
                .foregroundStyle(palette.text)
            Text(skeinTr(locale, authStatus == .denied ? SkeinStr.platform_camera_ios_denied : SkeinStr.pairing_camera_body))
                .font(.skein(size: 13.5))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)

            HStack(spacing: SkeinWidgetTokens.space2) {
                Button {
                    requestOrOpenSettings()
                } label: {
                    Text(skeinTr(locale, authStatus == .denied ? SkeinStr.settings_live_updates_open_ios_settings : SkeinStr.pairing_camera_grant))
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(primary.foreground)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Button(action: onSwitchToPaste) {
                    Text(skeinTr(locale, SkeinStr.pairing_switch_to_paste))
                        .font(.skein(size: 14, weight: .medium))
                        .foregroundStyle(palette.text)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.vertical, SkeinWidgetTokens.space4)
    }

    private var unavailableView: some View {
        let primary = palette.primaryButtonColors
        return VStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: "camera.slash")
                .font(.system(size: 34))
                .foregroundStyle(palette.textMuted)
            Text(skeinTr(locale, SkeinStr.pairing_camera_unavailable_title))
                .font(.skein(size: 16, weight: .semibold))
                .foregroundStyle(palette.text)
            Text(skeinTr(locale, SkeinStr.pairing_camera_unavailable_body))
                .font(.skein(size: 13.5))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
            Button(action: onSwitchToPaste) {
                Text(skeinTr(locale, SkeinStr.pairing_switch_to_paste))
                    .font(.skein(size: 14, weight: .semibold))
                    .foregroundStyle(primary.foreground)
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .frame(minWidth: 44, minHeight: 44)
                    .background(primary.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .padding(.vertical, SkeinWidgetTokens.space5)
        .frame(maxWidth: .infinity)
    }

    private func requestOrOpenSettings() {
        #if canImport(AVFoundation)
        if authStatus == .notDetermined {
            AVCaptureDevice.requestAccess(for: .video) { granted in
                Task { @MainActor in
                    authStatus = granted ? .authorized : .denied
                }
            }
        } else {
            #if canImport(UIKit)
            if let url = URL(string: UIApplication.openSettingsURLString) {
                UIApplication.shared.open(url)
            }
            #endif
        }
        #endif
    }
}

#if canImport(AVFoundation) && canImport(UIKit)
private struct CameraQrScannerRepresentable: UIViewRepresentable {
    let torchEnabled: Bool
    let onCodeDetected: (String) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(onCodeDetected: onCodeDetected)
    }

    func makeUIView(context: Context) -> QrPreviewUIView {
        let view = QrPreviewUIView()
        context.coordinator.configure(in: view)
        return view
    }

    func updateUIView(_ uiView: QrPreviewUIView, context: Context) {
        context.coordinator.onCodeDetected = onCodeDetected
        context.coordinator.setTorch(enabled: torchEnabled)
    }

    static func dismantleUIView(_ uiView: QrPreviewUIView, coordinator: Coordinator) {
        coordinator.stopSession()
    }

    final class QrPreviewUIView: UIView {
        var previewLayer: AVCaptureVideoPreviewLayer?

        override func layoutSubviews() {
            super.layoutSubviews()
            previewLayer?.frame = bounds
        }
    }

    final class Coordinator: NSObject, AVCaptureMetadataOutputObjectsDelegate, @unchecked Sendable {
        var onCodeDetected: (String) -> Void
        private let session = AVCaptureSession()
        private let sessionQueue = DispatchQueue(label: "io.github.xinghe98.skein.qr.capture")
        private var didEmitCode = false

        init(onCodeDetected: @escaping (String) -> Void) {
            self.onCodeDetected = onCodeDetected
        }

        @MainActor
        func configure(in view: QrPreviewUIView) {
            let previewLayer = AVCaptureVideoPreviewLayer(session: session)
            previewLayer.videoGravity = .resizeAspectFill
            previewLayer.frame = view.bounds
            view.layer.addSublayer(previewLayer)
            view.previewLayer = previewLayer

            sessionQueue.async { [weak self] in
                guard let self else { return }
                self.session.beginConfiguration()
                if let device = AVCaptureDevice.default(for: .video),
                   let input = try? AVCaptureDeviceInput(device: device),
                   self.session.canAddInput(input) {
                    self.session.addInput(input)
                }
                let output = AVCaptureMetadataOutput()
                if self.session.canAddOutput(output) {
                    self.session.addOutput(output)
                    output.setMetadataObjectsDelegate(self, queue: DispatchQueue.main)
                    output.metadataObjectTypes = [.qr]
                }
                self.session.commitConfiguration()
                self.session.startRunning()
            }
        }

        func setTorch(enabled: Bool) {
            sessionQueue.async {
                Self.applyTorch(enabled: enabled)
            }
        }

        private static func applyTorch(enabled: Bool) {
            guard let device = AVCaptureDevice.default(for: .video),
                  device.hasTorch else { return }
            guard (try? device.lockForConfiguration()) != nil else { return }
            defer { device.unlockForConfiguration() }
            if enabled {
                if device.isTorchModeSupported(.on) {
                    device.torchMode = .on
                }
            } else if device.isTorchModeSupported(.off) {
                device.torchMode = .off
            }
        }

        func stopSession() {
            sessionQueue.async { [weak self] in
                guard let self else { return }
                Self.applyTorch(enabled: false)
                if self.session.isRunning {
                    self.session.stopRunning()
                }
            }
        }

        func metadataOutput(
            _ output: AVCaptureMetadataOutput,
            didOutput metadataObjects: [AVMetadataObject],
            from connection: AVCaptureConnection
        ) {
            guard !didEmitCode,
                  let readable = metadataObjects.first as? AVMetadataMachineReadableCodeObject,
                  let payload = readable.stringValue,
                  !payload.isEmpty else {
                return
            }
            didEmitCode = true
            let callback = onCodeDetected
            Task { @MainActor in
                callback(payload)
            }
        }
    }
}
#endif
