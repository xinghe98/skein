import SwiftUI

public struct SecurityBlockingSheet: View {
    @Environment(\.skeinTheme) private var theme
    let alert: SecurityAlertState
    let preference: SkeinLanguagePreference
    let onRepin: () -> Void
    let onDisconnect: () -> Void

    public init(
        alert: SecurityAlertState,
        preference: SkeinLanguagePreference,
        onRepin: @escaping () -> Void,
        onDisconnect: @escaping () -> Void
    ) {
        self.alert = alert
        self.preference = preference
        self.onRepin = onRepin
        self.onDisconnect = onDisconnect
    }

    private var explanationText: String {
        if alert.errorCode == .relayE2EEAuthFailed {
            return L10n.string(
                .securityModalBodyRelay,
                preference: preference,
                args: ["host": alert.hostName]
            )
        }
        return L10n.string(
            .securityModalBodyCert,
            preference: preference,
            args: ["host": alert.hostName]
        )
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    HStack(spacing: 12) {
                        Image(systemName: "shield.slash.fill")
                            .font(.system(size: 28))
                            .foregroundStyle(theme.badgeDeletion)
                        VStack(alignment: .leading, spacing: 3) {
                            Text(L10n.string(.securityModalTitle, preference: preference))
                                .font(.headline)
                                .foregroundStyle(theme.text)
                            Text(alert.errorCode.rawValue)
                                .font(SkeinTypography.monoCaption2.weight(.semibold))
                                .foregroundStyle(theme.badgeDeletion)
                        }
                    }

                    Text(explanationText)
                        .font(.subheadline)
                        .foregroundStyle(theme.text)
                        .fixedSize(horizontal: false, vertical: true)

                    fingerprintBox(
                        label: L10n.string(.securityExpectedLabel, preference: preference),
                        value: alert.expectedFingerprint,
                        accent: theme.badgeSuccess
                    )

                    fingerprintBox(
                        label: L10n.string(.securityActualLabel, preference: preference),
                        value: alert.actualFingerprint,
                        accent: theme.badgeDeletion
                    )

                    VStack(spacing: 10) {
                        Button(action: onRepin) {
                            Text(L10n.string(.securityActionRepin, preference: preference))
                                .font(.subheadline.weight(.semibold))
                                .lineLimit(1)
                                .minimumScaleFactor(0.85)
                                .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(
                            SkeinPrimaryButtonStyle(
                                fill: theme.accent,
                                foreground: theme.accentText
                            )
                        )

                        Button(role: .destructive, action: onDisconnect) {
                            Text(L10n.string(.securityActionDisconnect, preference: preference))
                                .font(.subheadline.weight(.semibold))
                                .lineLimit(1)
                                .minimumScaleFactor(0.85)
                                .frame(maxWidth: .infinity)
                        }
                        .buttonStyle(
                            SkeinSecondaryButtonStyle(
                                foreground: theme.badgeDeletion,
                                borderColor: theme.badgeDeletion.opacity(0.7)
                            )
                        )
                    }
                    .padding(.top, 4)
                }
                .padding(20)
            }
            .background(theme.background.ignoresSafeArea())
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(theme.headerBg, for: .navigationBar)
        }
        .interactiveDismissDisabled(true)
    }

    private func fingerprintBox(label: String, value: String, accent: Color) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label)
                .font(.caption.weight(.semibold))
                .foregroundStyle(accent)
            Text(SkeinFormatting.formatFingerprintGrouped(value))
                .font(SkeinTypography.monoCaption)
                .foregroundStyle(theme.text)
                .fixedSize(horizontal: false, vertical: true)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(12)
        .skeinCard(
            background: theme.surfaceInset,
            border: accent.opacity(0.65),
            cornerRadius: theme.cornerRadius
        )
    }
}

#Preview("Security Alert: TLS Pin Mismatch") {
    let alert = SecurityAlertState(
        hostID: "host-lab-gpu-01",
        hostName: "lab-gpu-01",
        errorCode: .certFingerprintMismatch,
        expectedFingerprint: "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
        actualFingerprint: "sha256:0000000000000000000000000000000000000000000000000000000000000000"
    )
    return SecurityBlockingSheet(
        alert: alert,
        preference: .enUS,
        onRepin: {},
        onDisconnect: {}
    )
    .environment(\.skeinTheme, SkeinPalette.t3Dark)
    .preferredColorScheme(.dark)
}
