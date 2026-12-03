import SwiftUI
#if canImport(AVFoundation) && canImport(UIKit)
import AVFoundation
import UIKit
#endif

public struct QRScannerView: View {
    @Environment(\.skeinTheme) private var theme
    @Environment(\.dismiss) private var dismiss

    let store: MobileClientStore
    @State private var inputMode: InputMode = .scan
    @State private var rawJSONInput: String = ""
    @State private var pairErrorMessage: String?

    private enum InputMode: String, CaseIterable {
        case scan
        case paste
    }

    public init(store: MobileClientStore, initialInput: String = "") {
        self.store = store
        self._rawJSONInput = State(initialValue: initialInput)
        if !initialInput.isEmpty {
            self._inputMode = State(initialValue: .paste)
        }
    }

    private var lang: SkeinLanguagePreference {
        store.languagePreference
    }

    private var parseResult: PairingPreview.ParseResult {
        PairingPreview.parse(rawJSONInput)
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    Picker("", selection: $inputMode) {
                        Text(L10n.string(.pairModeScan, preference: lang)).tag(InputMode.scan)
                        Text(L10n.string(.pairModePaste, preference: lang)).tag(InputMode.paste)
                    }
                    .pickerStyle(.segmented)

                    if inputMode == .scan {
                        scannerPanel
                    } else {
                        pastePanel
                    }

                    validationOrPreviewSection

                    if let pairErrorMessage {
                        Text(pairErrorMessage)
                            .font(.caption)
                            .foregroundStyle(theme.badgeDeletion)
                            .padding(10)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .skeinCard(background: theme.sidebarBg, border: theme.badgeDeletion)
                    }
                }
                .padding(16)
            }
            .background(theme.background.ignoresSafeArea())
            .navigationTitle(L10n.string(.pairModalTitle, preference: lang))
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(theme.headerBg, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button(L10n.string(.commonClose, preference: lang)) {
                        dismiss()
                    }
                }
            }
        }
    }

    @ViewBuilder
    private var scannerPanel: some View {
        #if canImport(AVFoundation) && canImport(UIKit)
        VStack(spacing: 10) {
            QRScannerCameraContainer(
                preference: lang,
                isDemoMode: store.isDemoMode,
                onQRCodeScanned: { payload in
                    if rawJSONInput != payload {
                        rawJSONInput = payload
                        pairErrorMessage = nil
                    }
                },
                onSwitchToPaste: {
                    inputMode = .paste
                },
                onLoadSample: {
                    rawJSONInput = Self.sampleBundleJSON
                    inputMode = .paste
                }
            )
            .clipShape(RoundedRectangle(cornerRadius: theme.cardCornerRadius, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: theme.cardCornerRadius, style: .continuous)
                    .stroke(theme.borderSubtle, lineWidth: theme.borderWidth)
            )
        }
        #else
        VStack(alignment: .leading, spacing: 10) {
            Text(L10n.string(.pairCameraUnavailable, preference: lang))
                .font(.footnote)
                .foregroundStyle(theme.textMuted)
            Button(L10n.string(.pairLoadSampleBundle, preference: lang)) {
                rawJSONInput = Self.sampleBundleJSON
                inputMode = .paste
            }
            .buttonStyle(SkeinSecondaryButtonStyle())
        }
        .padding(14)
        .skeinCard()
        #endif
    }

    private var pastePanel: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 10) {
                Button {
                    #if canImport(UIKit)
                    if let clip = UIPasteboard.general.string {
                        rawJSONInput = clip
                        pairErrorMessage = nil
                    }
                    #endif
                } label: {
                    Label(L10n.string(.pairPasteClipboard, preference: lang), systemImage: "doc.on.clipboard")
                        .font(.caption.weight(.medium))
                        .lineLimit(1)
                }
                .buttonStyle(
                    SkeinSecondaryButtonStyle(
                        foreground: theme.accent,
                        borderColor: theme.borderControl
                    )
                )

                if store.isDemoMode {
                    Button {
                        rawJSONInput = Self.sampleBundleJSON
                        pairErrorMessage = nil
                    } label: {
                        Label(L10n.string(.pairLoadSampleBundle, preference: lang), systemImage: "sparkles")
                            .font(.caption.weight(.medium))
                            .lineLimit(1)
                    }
                    .buttonStyle(
                        SkeinSecondaryButtonStyle(
                            foreground: theme.text,
                            borderColor: theme.borderControl
                        )
                    )
                }

                Spacer()
            }

            ZStack(alignment: .topLeading) {
                if rawJSONInput.isEmpty {
                    Text(L10n.string(.pairInputPlaceholder, preference: lang))
                        .font(SkeinTypography.monoCaption)
                        .foregroundStyle(theme.textMuted)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 12)
                }

                TextEditor(text: $rawJSONInput)
                    .font(SkeinTypography.monoCaption)
                    .foregroundStyle(theme.text)
                    .scrollContentBackground(.hidden)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled(true)
                    .frame(minHeight: 140)
                    .padding(4)
            }
            .skeinCard(
                background: theme.surfaceInset,
                border: theme.borderControl,
                cornerRadius: theme.cornerRadius
            )
        }
    }

    @ViewBuilder
    private var validationOrPreviewSection: some View {
        switch parseResult {
        case .empty:
            EmptyView()

        case .shortCodeHint:
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: "info.circle.fill")
                    .foregroundStyle(theme.badgeWarning)
                Text(L10n.string(.pairShortCodeHint, preference: lang))
                    .font(.footnote)
                    .foregroundStyle(theme.text)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .skeinCard(background: theme.surface, border: theme.badgeWarning)

        case .invalidJSON(let detail), .invalidBundle(let detail):
            Text(L10n.string(.pairInvalidJSON, preference: lang, args: ["detail": detail]))
                .font(.caption)
                .foregroundStyle(theme.badgeDeletion)
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .skeinCard(background: theme.sidebarBg, border: theme.badgeDeletion)

        case .valid(let preview):
            pairingPreviewCard(preview)
        }
    }

    private func pairingPreviewCard(_ preview: PairingPreview) -> some View {
        TimelineView(.periodic(from: .now, by: 1)) { context in
            let now = context.date
            let expired = preview.isExpired(at: now)
            let remaining = preview.formattedRemaining(at: now)

            VStack(alignment: .leading, spacing: 12) {
                HStack(alignment: .center) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(preview.bundle.hostName)
                            .font(.headline)
                            .foregroundStyle(theme.text)
                        Text(L10n.string(.pairPreviewBadge, preference: lang))
                            .font(.caption2.weight(.semibold))
                            .foregroundStyle(theme.textMuted)
                    }
                    Spacer()
                    if expired {
                        Text(L10n.string(.pairExpiredBadge, preference: lang))
                            .font(SkeinTypography.monoCaption2.weight(.bold))
                            .foregroundStyle(theme.badgeDeletion)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .skeinPill(fill: theme.sidebarBg, stroke: theme.badgeDeletion)
                    } else {
                        Text(L10n.string(.pairExpiryCountdown, preference: lang, args: ["remaining": remaining]))
                            .font(SkeinTypography.monoCaption.weight(.semibold))
                            .monospacedDigit()
                            .foregroundStyle(theme.badgeSuccess)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .skeinPill(fill: theme.sidebarBg, stroke: theme.badgeSuccess.opacity(0.6))
                    }
                }

                HStack(spacing: 8) {
                    if preview.supportsDirectWSS {
                        channelChip(
                            title: L10n.string(.pairChannelDirectWSS, preference: lang),
                            color: theme.statusInfo
                        )
                    }
                    if preview.supportsRelayFallback {
                        channelChip(
                            title: L10n.string(.pairChannelRelayFallback, preference: lang),
                            color: theme.statusRelay
                        )
                    }
                }

                VStack(alignment: .leading, spacing: 4) {
                    Text(L10n.string(.pairOneTimeCode, preference: lang))
                        .font(.caption2)
                        .foregroundStyle(theme.textMuted)
                    Text(preview.bundle.oneTimeCode)
                        .font(SkeinTypography.monoTitle)
                        .monospacedDigit()
                        .foregroundStyle(theme.accent)
                        .textSelection(.enabled)
                }

                if let fp = preview.bundle.certFingerprintSHA256, !fp.isEmpty {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(L10n.string(.pairFingerprintLabel, preference: lang))
                            .font(.caption2)
                            .foregroundStyle(theme.textMuted)
                        Text(SkeinFormatting.formatFingerprintGrouped(fp))
                            .font(SkeinTypography.monoCaption2)
                            .foregroundStyle(theme.text)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                    }
                }

                if let relayKey = preview.bundle.relay?.hostPublicKeyX25519, !relayKey.isEmpty {
                    VStack(alignment: .leading, spacing: 3) {
                        Text(L10n.string(.pairRelayKeyLabel, preference: lang))
                            .font(.caption2)
                            .foregroundStyle(theme.textMuted)
                        Text(relayKey)
                            .font(SkeinTypography.monoCaption2)
                            .foregroundStyle(theme.text)
                            .lineLimit(1)
                            .truncationMode(.middle)
                            .textSelection(.enabled)
                    }
                }

                Button {
                    Task {
                        let ok = await store.pairAndConnect(bundleJSON: preview.rawJSON)
                        if ok {
                            dismiss()
                        } else if store.activeSecurityAlert != nil {
                            dismiss()
                        } else {
                            pairErrorMessage = store.bannerErrorMessage
                        }
                    }
                } label: {
                    HStack(spacing: 8) {
                        if store.isWorking {
                            ProgressView()
                                .controlSize(.small)
                                .tint(theme.accentText)
                        }
                        Text(L10n.string(.pairAndConnectButton, preference: lang))
                            .font(.subheadline.weight(.semibold))
                            .lineLimit(1)
                    }
                    .frame(maxWidth: .infinity)
                }
                .buttonStyle(
                    SkeinPrimaryButtonStyle(
                        fill: theme.accent,
                        foreground: theme.accentText
                    )
                )
                .disabled(expired || store.isWorking)
            }
            .padding(14)
            .skeinCard()
        }
    }

    private func channelChip(title: String, color: Color) -> some View {
        HStack(spacing: 4) {
            Image(systemName: "checkmark.circle.fill")
                .font(.caption2)
            Text(title)
                .font(.caption2.weight(.semibold))
                .lineLimit(1)
        }
        .foregroundStyle(color)
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .skeinPill(fill: theme.surfaceInset, stroke: color.opacity(0.35))
    }

    public static var sampleBundleJSON: String {
        let expires = SkeinDateParser.format(Date().addingTimeInterval(300))
        return """
        {
          "schema_version": "v1",
          "host_name": "lab-gpu-02",
          "wss_url": "wss://100.84.12.14:49280/ws",
          "cert_fingerprint_sha256": "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
          "relay": {
            "relay_url": "wss://relay.skein.example.net/v1/route",
            "route_id": "rt_9f82b1c4d5e6a708192a3b4c",
            "host_public_key_x25519": "MC4CAQAwBQYDK2VuBCIEIJ8v4s1n7qZ0x2k9m3p5r7t9v1x3z5a7"
          },
          "one_time_code": "SKN-9482-7310",
          "expires_at": "\(expires)"
        }
        """
    }
}

#if canImport(AVFoundation) && canImport(UIKit)
private struct QRScannerCameraContainer: View {
    @Environment(\.skeinTheme) private var theme
    let preference: SkeinLanguagePreference
    let isDemoMode: Bool
    let onQRCodeScanned: (String) -> Void
    let onSwitchToPaste: () -> Void
    let onLoadSample: () -> Void

    @State private var authStatus: AVAuthorizationStatus = AVCaptureDevice.authorizationStatus(for: .video)
    @State private var hasCameraDevice: Bool = AVCaptureDevice.default(for: .video) != nil
    @State private var torchEnabled: Bool = false

    var body: some View {
        Group {
            if !hasCameraDevice {
                fallbackView(
                    title: L10n.string(.pairModeScan, preference: preference),
                    bodyText: L10n.string(.pairCameraUnavailable, preference: preference),
                    showSettings: false
                )
            } else {
                switch authStatus {
                case .authorized:
                    liveScannerView

                case .notDetermined:
                    ZStack {
                        theme.surfaceInset
                        ProgressView()
                            .task {
                                let granted = await AVCaptureDevice.requestAccess(for: .video)
                                authStatus = granted ? .authorized : .denied
                            }
                    }
                    .frame(minHeight: 220)

                case .denied, .restricted:
                    fallbackView(
                        title: L10n.string(.pairCameraDeniedTitle, preference: preference),
                        bodyText: L10n.string(.pairCameraDeniedBody, preference: preference),
                        showSettings: true
                    )

                @unknown default:
                    fallbackView(
                        title: L10n.string(.pairCameraDeniedTitle, preference: preference),
                        bodyText: L10n.string(.pairCameraUnavailable, preference: preference),
                        showSettings: false
                    )
                }
            }
        }
    }

    private var liveScannerView: some View {
        VStack(spacing: 0) {
            ZStack {
                QRCodeCameraViewRepresentable(onScanned: onQRCodeScanned)

                GeometryReader { geo in
                    let side = min(geo.size.width, geo.size.height) * 0.64
                    let cutout = CGRect(
                        x: (geo.size.width - side) / 2,
                        y: (geo.size.height - side) / 2,
                        width: side,
                        height: side
                    )
                    ZStack {
                        Path { path in
                            path.addRect(CGRect(origin: .zero, size: geo.size))
                            path.addRoundedRect(in: cutout, cornerSize: CGSize(width: 12, height: 12))
                        }
                        .fill(Color.black.opacity(0.55), style: FillStyle(eoFill: true))

                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(Color.black.opacity(0.65), lineWidth: 5)
                            .frame(width: side, height: side)

                        RoundedRectangle(cornerRadius: 12, style: .continuous)
                            .stroke(Color.white, lineWidth: 2.5)
                            .frame(width: side, height: side)
                    }
                }
                .allowsHitTesting(false)
            }
            .frame(height: 260)

            Rectangle()
                .fill(theme.borderSubtle)
                .frame(height: theme.borderWidth)

            HStack(spacing: 10) {
                Image(systemName: "qrcode.viewfinder")
                    .font(.caption)
                    .foregroundStyle(theme.accent)
                Text(L10n.string(.pairScanHint, preference: preference))
                    .font(.caption)
                    .foregroundStyle(theme.text)
                    .lineLimit(2)
                    .frame(maxWidth: .infinity, alignment: .leading)

                Button {
                    let next = !torchEnabled
                    torchEnabled = next
                    setTorchEnabled(next)
                } label: {
                    Label(
                        L10n.string(torchEnabled ? .pairTorchOn : .pairTorchOff, preference: preference),
                        systemImage: torchEnabled ? "flashlight.on.fill" : "flashlight.off.fill"
                    )
                    .font(.caption.weight(.medium))
                    .lineLimit(1)
                }
                .buttonStyle(
                    SkeinSecondaryButtonStyle(
                        foreground: torchEnabled ? theme.badgeWarning : theme.text,
                        borderColor: theme.borderControl,
                        minHeight: 44,
                        horizontalPadding: 10
                    )
                )
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(theme.headerBg)
        }
        .onDisappear {
            if torchEnabled {
                setTorchEnabled(false)
                torchEnabled = false
            }
        }
    }

    private func setTorchEnabled(_ enabled: Bool) {
        guard let device = AVCaptureDevice.default(for: .video), device.hasTorch else { return }
        do {
            try device.lockForConfiguration()
            device.torchMode = enabled ? .on : .off
            device.unlockForConfiguration()
        } catch {
            // Gracefully ignore hardware torch configuration failures
        }
    }

    private func fallbackView(title: String, bodyText: String, showSettings: Bool) -> some View {
        VStack(spacing: 12) {
            Image(systemName: "camera.viewfinder")
                .font(.title2)
                .foregroundStyle(theme.accent)
            Text(title)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(theme.text)
            Text(bodyText)
                .font(.caption)
                .foregroundStyle(theme.textMuted)
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 8)

            VStack(spacing: 8) {
                if showSettings {
                    Button {
                        if let url = URL(string: UIApplication.openSettingsURLString) {
                            UIApplication.shared.open(url)
                        }
                    } label: {
                        Text(L10n.string(.pairCameraOpenSettings, preference: preference))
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
                }

                if isDemoMode {
                    HStack(spacing: 8) {
                        Button(action: onLoadSample) {
                            Text(L10n.string(.pairLoadSampleBundle, preference: preference))
                                .font(.caption.weight(.medium))
                                .lineLimit(1)
                                .minimumScaleFactor(0.85)
                                .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(
                            SkeinSecondaryButtonStyle(
                                foreground: theme.text,
                                borderColor: theme.borderControl,
                                horizontalPadding: 8
                            )
                        )

                        Button(action: onSwitchToPaste) {
                            Text(L10n.string(.pairModePaste, preference: preference))
                                .font(.caption.weight(.medium))
                                .lineLimit(1)
                                .minimumScaleFactor(0.85)
                                .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(
                            SkeinSecondaryButtonStyle(
                                foreground: theme.accent,
                                borderColor: theme.borderControl,
                                horizontalPadding: 8
                            )
                        )
                    }
                } else {
                    Button(action: onSwitchToPaste) {
                        Text(L10n.string(.pairModePaste, preference: preference))
                            .font(.subheadline.weight(.medium))
                            .lineLimit(1)
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(
                        SkeinSecondaryButtonStyle(
                            foreground: theme.accent,
                            borderColor: theme.borderControl
                        )
                    )
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, minHeight: 220)
        .background(theme.surfaceInset)
    }
}

private struct QRCodeCameraViewRepresentable: UIViewControllerRepresentable {
    let onScanned: (String) -> Void

    func makeUIViewController(context: Context) -> QRScannerViewController {
        let controller = QRScannerViewController()
        controller.onScanned = onScanned
        return controller
    }

    func updateUIViewController(_ uiViewController: QRScannerViewController, context: Context) {
        uiViewController.onScanned = onScanned
    }
}

private final class CaptureCoordinator: NSObject, AVCaptureMetadataOutputObjectsDelegate, @unchecked Sendable {
    let session = AVCaptureSession()
    private let sessionQueue = DispatchQueue(label: "io.github.xinghe98.skein.qr-session")
    private var isConfigured = false
    private let onDetected: @Sendable (String) -> Void

    init(onDetected: @escaping @Sendable (String) -> Void) {
        self.onDetected = onDetected
        super.init()
    }

    func configureIfNeeded(onLayerReady: @escaping @MainActor (AVCaptureVideoPreviewLayer) -> Void) {
        sessionQueue.async { [self] in
            if !isConfigured {
                isConfigured = true
                if let videoDevice = AVCaptureDevice.default(for: .video),
                   let videoInput = try? AVCaptureDeviceInput(device: videoDevice),
                   session.canAddInput(videoInput) {
                    session.beginConfiguration()
                    session.addInput(videoInput)

                    let metadataOutput = AVCaptureMetadataOutput()
                    if session.canAddOutput(metadataOutput) {
                        session.addOutput(metadataOutput)
                        metadataOutput.setMetadataObjectsDelegate(self, queue: DispatchQueue.main)
                        if metadataOutput.availableMetadataObjectTypes.contains(.qr) {
                            metadataOutput.metadataObjectTypes = [.qr]
                        }
                    }
                    session.commitConfiguration()

                    Task { @MainActor in
                        let layer = AVCaptureVideoPreviewLayer(session: self.session)
                        layer.videoGravity = .resizeAspectFill
                        onLayerReady(layer)
                    }
                }
            }
            if !session.isRunning {
                session.startRunning()
            }
        }
    }

    func start() {
        sessionQueue.async { [self] in
            if isConfigured && !session.isRunning {
                session.startRunning()
            }
        }
    }

    func stop() {
        sessionQueue.async { [self] in
            if session.isRunning {
                session.stopRunning()
            }
        }
    }

    func metadataOutput(
        _ output: AVCaptureMetadataOutput,
        didOutput metadataObjects: [AVMetadataObject],
        from connection: AVCaptureConnection
    ) {
        guard let readable = metadataObjects.first as? AVMetadataMachineReadableCodeObject,
              readable.type == .qr,
              let value = readable.stringValue,
              !value.isEmpty else {
            return
        }
        onDetected(value)
    }
}

private final class QRScannerViewController: UIViewController {
    var onScanned: ((String) -> Void)?

    private var previewLayer: AVCaptureVideoPreviewLayer?
    private var lastDeliveredPayload: String?
    private lazy var coordinator = CaptureCoordinator { [weak self] value in
        Task { @MainActor [weak self] in
            guard let self else { return }
            if self.lastDeliveredPayload != value {
                self.lastDeliveredPayload = value
                self.onScanned?(value)
            }
        }
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .black
        coordinator.configureIfNeeded { [weak self] layer in
            guard let self else { return }
            layer.frame = self.view.bounds
            self.view.layer.insertSublayer(layer, at: 0)
            self.previewLayer = layer
        }
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        previewLayer?.frame = view.bounds
    }

    override func viewWillAppear(_ animated: Bool) {
        super.viewWillAppear(animated)
        coordinator.start()
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        coordinator.stop()
    }
}
#endif

#Preview("QR Scanner & Pairing Preview") {
    let store = MobileClientStore.demoPreview()
    return QRScannerView(store: store, initialInput: QRScannerView.sampleBundleJSON)
        .environment(\.skeinTheme, store.selectedTheme.palette)
        .preferredColorScheme(.dark)
}
