import SwiftUI

// MARK: - Strict Non-Dismissible TLS / E2EE Mismatch Gate (No Bypass)

public struct SecurityBlockingDialog: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    public let alert: SecurityAlertEvent
    public let onRepin: () -> Void
    public let onDisconnect: () -> Void

    public init(
        alert: SecurityAlertEvent,
        onRepin: @escaping () -> Void,
        onDisconnect: @escaping () -> Void
    ) {
        self.alert = alert
        self.onRepin = onRepin
        self.onDisconnect = onDisconnect
    }

    private var isRelayAuthFailure: Bool {
        alert.errorCode == ProtocolConstants.errRelayE2eeAuthFailed
    }

    private var displayHostName: String {
        let trimmed = alert.hostName.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? alert.hostId : trimmed
    }

    private var bodyCopy: String {
        if isRelayAuthFailure {
            return skeinTr(locale, SkeinStr.security_modal_body_relay, displayHostName)
        }
        return skeinTr(locale, SkeinStr.security_modal_body_cert, displayHostName)
    }

    public var body: some View {
        ZStack {
            palette.insetFrameBg.opacity(0.78)
                .ignoresSafeArea()

            ScrollView {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space4) {
                    HStack(alignment: .top, spacing: SkeinWidgetTokens.space3) {
                        ZStack {
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                .fill(palette.badgeDeletion.opacity(0.16))
                            Image(systemName: "shield.slash.fill")
                                .font(.system(size: 24, weight: .semibold))
                                .foregroundStyle(palette.badgeDeletion)
                        }
                        .frame(width: 48, height: 48)

                        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                            Text(skeinTr(locale, SkeinStr.security_modal_title))
                                .font(.skein(size: 20, weight: .semibold))
                                .foregroundStyle(palette.badgeDeletion)
                                .fixedSize(horizontal: false, vertical: true)

                            if !alert.errorCode.isEmpty {
                                Text(alert.errorCode)
                                    .font(.skeinMono(size: 11, weight: .medium))
                                    .foregroundStyle(palette.badgeDeletion)
                                    .padding(.horizontal, SkeinWidgetTokens.space2)
                                    .padding(.vertical, 3)
                                    .background(
                                        Capsule()
                                            .fill(palette.badgeDeletion.opacity(0.14))
                                    )
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }

                    Text(bodyCopy)
                        .font(.skein(size: 14.5, weight: .regular))
                        .foregroundStyle(palette.text)
                        .fixedSize(horizontal: false, vertical: true)

                    fingerprintBox(
                        label: skeinTr(locale, SkeinStr.security_expected_label),
                        value: alert.expected,
                        accent: palette.badgeSuccess
                    )

                    fingerprintBox(
                        label: skeinTr(locale, SkeinStr.security_actual_label),
                        value: alert.actual,
                        accent: palette.badgeDeletion
                    )

                    VStack(spacing: SkeinWidgetTokens.spaceSnug) {
                        Button(action: onRepin) {
                            Text(skeinTr(locale, SkeinStr.security_action_repin))
                                .font(.skein(size: 15, weight: .semibold))
                                .foregroundStyle(palette.primaryButtonColors.foreground)
                                .frame(maxWidth: .infinity, minHeight: 48)
                                .background(
                                    Capsule()
                                        .fill(palette.primaryButtonColors.background)
                                )
                                .contentShape(Capsule())
                        }
                        .buttonStyle(.plain)

                        Button(action: onDisconnect) {
                            Text(skeinTr(locale, SkeinStr.security_action_disconnect))
                                .font(.skein(size: 15, weight: .medium))
                                .foregroundStyle(palette.secondaryButtonColors.foreground)
                                .frame(maxWidth: .infinity, minHeight: 48)
                                .background(
                                    Capsule()
                                        .fill(palette.secondaryButtonColors.background)
                                        .overlay(
                                            Capsule()
                                                .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                                        )
                                )
                                .contentShape(Capsule())
                        }
                        .buttonStyle(.plain)
                    }
                    .padding(.top, SkeinWidgetTokens.space1)
                }
                .padding(SkeinWidgetTokens.space5)
                .background(
                    RoundedRectangle(cornerRadius: 24, style: .continuous)
                        .fill(palette.surface)
                        .overlay(
                            RoundedRectangle(cornerRadius: 24, style: .continuous)
                                .strokeBorder(palette.badgeDeletion.opacity(0.55), lineWidth: 1)
                        )
                )
                .shadow(color: palette.insetFrameBg.opacity(0.45), radius: 24, x: 0, y: 12)
                .frame(maxWidth: 480)
                .padding(.horizontal, SkeinWidgetTokens.space4)
                .padding(.vertical, SkeinWidgetTokens.space6)
            }
            .skeinScrollBounceBasedOnSize()
        }
        .interactiveDismissDisabled(true)
        .accessibilityAddTraits(.isModal)
    }

    private func fingerprintBox(label: String, value: String, accent: Color) -> some View {
        let grouped = formatFingerprintGrouped(value)
        return VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            Text(label)
                .font(.skein(size: 12, weight: .semibold))
                .foregroundStyle(accent)
            Text(grouped.isEmpty ? "—" : grouped)
                .font(.skeinMono(size: 12, weight: .regular))
                .foregroundStyle(palette.text)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.spaceSnug)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.surfaceInset)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(accent.opacity(0.28), lineWidth: 0.75)
                )
        )
    }
}

private extension View {
    @ViewBuilder
    func skeinScrollBounceBasedOnSize() -> some View {
        if #available(iOS 16.4, *) {
            self.scrollBounceBehavior(.basedOnSize)
        } else {
            self
        }
    }
}
