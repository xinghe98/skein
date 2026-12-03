import SwiftUI

public struct SettingsView: View {
    @Environment(\.skeinTheme) private var theme
    let store: MobileClientStore

    public init(store: MobileClientStore) {
        self.store = store
    }

    private var lang: SkeinLanguagePreference {
        store.languagePreference
    }

    public var body: some View {
        @Bindable var bindableStore = store

        List {
            Section(L10n.string(.settingsLanguageSection, preference: lang)) {
                Picker(
                    L10n.string(.settingsLanguagePicker, preference: lang),
                    selection: $bindableStore.languagePreference
                ) {
                    Text(L10n.string(.settingsLanguageAuto, preference: lang))
                        .tag(SkeinLanguagePreference.auto)
                    Text(L10n.string(.settingsLanguageEnglish, preference: lang))
                        .tag(SkeinLanguagePreference.enUS)
                    Text(L10n.string(.settingsLanguageChinese, preference: lang))
                        .tag(SkeinLanguagePreference.zhCN)
                }
                .listRowBackground(theme.surface)
            }

            Section(L10n.string(.settingsThemeSection, preference: lang)) {
                Picker(
                    L10n.string(.settingsThemePicker, preference: lang),
                    selection: $bindableStore.selectedTheme
                ) {
                    ForEach(SkeinThemeID.allCases) { themeID in
                        HStack(spacing: 8) {
                            Circle()
                                .fill(themeID.palette.accent)
                                .frame(width: 10, height: 10)
                            Text(themeID.displayName)
                        }
                        .tag(themeID)
                    }
                }
                .listRowBackground(theme.surface)
            }

            Section {
                Toggle(
                    L10n.string(.settingsDemoToggle, preference: lang),
                    isOn: Binding(
                        get: { store.isDemoMode },
                        set: { newValue in
                            Task { await store.setDemoMode(newValue) }
                        }
                    )
                )
                .tint(theme.accent)
                .listRowBackground(theme.surface)

                if store.isDemoMode {
                    Button {
                        Task { await store.simulateSecurityMismatch(.certFingerprintMismatch) }
                    } label: {
                        Label(
                            L10n.string(.settingsSimCertMismatch, preference: lang),
                            systemImage: "shield.slash"
                        )
                        .foregroundStyle(theme.badgeDeletion)
                    }
                    .listRowBackground(theme.surface)

                    Button {
                        Task { await store.simulateSecurityMismatch(.relayE2EEAuthFailed) }
                    } label: {
                        Label(
                            L10n.string(.settingsSimRelayAuthFailed, preference: lang),
                            systemImage: "key.slash"
                        )
                        .foregroundStyle(theme.badgeDeletion)
                    }
                    .listRowBackground(theme.surface)

                    Button {
                        Task { await store.simulateSyncLockout(durationSeconds: 4.0) }
                    } label: {
                        Label(
                            L10n.string(.settingsSimSyncLockout, preference: lang),
                            systemImage: "arrow.triangle.2.circlepath"
                        )
                        .foregroundStyle(theme.badgeWarning)
                    }
                    .listRowBackground(theme.surface)

                    Button {
                        Task { await store.simulateOptimisticFailure() }
                    } label: {
                        Label(
                            L10n.string(.settingsSimOptimisticFail, preference: lang),
                            systemImage: "exclamationmark.bubble"
                        )
                        .foregroundStyle(theme.text)
                    }
                    .listRowBackground(theme.surface)

                    Button {
                        Task { await store.resetDemoState() }
                    } label: {
                        Label(
                            L10n.string(.settingsSimReset, preference: lang),
                            systemImage: "arrow.counterclockwise"
                        )
                        .foregroundStyle(theme.accent)
                    }
                    .listRowBackground(theme.surface)
                }
            } header: {
                Text(L10n.string(.settingsDemoSection, preference: lang))
            } footer: {
                Text(L10n.string(.settingsDemoHint, preference: lang))
                    .foregroundStyle(theme.textMuted)
            }

            Section(L10n.string(.settingsRuntimeSection, preference: lang)) {
                readoutRow(
                    label: L10n.string(.settingsProtocolVersion, preference: lang),
                    value: SkeinProtocolConstants.schemaVersion,
                    valueColor: theme.accent
                )
                readoutRow(
                    label: L10n.string(.settingsTelemetryStatus, preference: lang),
                    value: L10n.string(.settingsTelemetryNone, preference: lang),
                    valueColor: theme.badgeSuccess
                )
                readoutRow(
                    label: L10n.string(.settingsWebViewStatus, preference: lang),
                    value: L10n.string(.settingsWebViewNone, preference: lang),
                    valueColor: theme.text
                )
                readoutRow(
                    label: L10n.string(.settingsBridgeStatus, preference: lang),
                    value: SkeinBridgeRuntime.isXCFrameworkLinked
                        ? L10n.string(.settingsBridgeLinked, preference: lang)
                        : L10n.string(.settingsBridgePending, preference: lang),
                    valueColor: SkeinBridgeRuntime.isXCFrameworkLinked ? theme.badgeSuccess : theme.textMuted
                )
            }
        }
        .scrollContentBackground(.hidden)
        .background(theme.background.ignoresSafeArea())
        .navigationTitle(L10n.string(.settingsTitle, preference: lang))
    }

    private func readoutRow(label: String, value: String, valueColor: Color) -> some View {
        HStack {
            Text(label)
                .foregroundStyle(theme.text)
            Spacer()
            Text(value)
                .font(SkeinTypography.monoCaption)
                .foregroundStyle(valueColor)
                .multilineTextAlignment(.trailing)
        }
        .listRowBackground(theme.surface)
    }
}

#Preview("Settings") {
    let store = MobileClientStore.demoPreview()
    return NavigationStack {
        SettingsView(store: store)
    }
    .environment(\.skeinTheme, store.selectedTheme.palette)
    .preferredColorScheme(.dark)
}
