import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

// MARK: - Shared Card Building Blocks

struct SettingsSectionCard<Content: View>: View {
    @Environment(\.skeinPalette) private var palette
    let title: String?
    @ViewBuilder let content: () -> Content

    init(title: String? = nil, @ViewBuilder content: @escaping () -> Content) {
        self.title = title
        self.content = content
    }

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            if let title, !title.isEmpty {
                Text(title)
                    .font(.skein(size: 12.5, weight: .semibold))
                    .foregroundStyle(palette.textMuted)
                    .textCase(.uppercase)
                    .padding(.horizontal, SkeinWidgetTokens.space1)
            }
            VStack(alignment: .leading, spacing: 0) {
                content()
            }
            .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusComposer))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusComposer)
                    .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
            )
        }
    }
}

private struct SettingsToggleRow: View {
    @Environment(\.skeinPalette) private var palette
    let title: String
    let subtitle: String?
    @Binding var isOn: Bool
    var disabled: Bool = false

    var body: some View {
        Toggle(isOn: $isOn) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.skein(size: 14.5, weight: .medium))
                    .foregroundStyle(palette.text)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle)
                        .font(.skein(size: 12))
                        .foregroundStyle(palette.textMuted)
                }
            }
        }
        .tint(palette.accent)
        .disabled(disabled)
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.spaceSnug)
        .frame(minHeight: 48)
    }
}

private func groupModeLabel(_ mode: SessionGroupMode, locale: String) -> String {
    switch mode {
    case .projects: return skeinTr(locale, SkeinStr.sidebar_view_projects)
    case .attention: return skeinTr(locale, SkeinStr.sidebar_view_attention)
    case .status: return skeinTr(locale, SkeinStr.sidebar_view_status)
    case .host: return skeinTr(locale, SkeinStr.sidebar_view_host)
    case .harness: return skeinTr(locale, SkeinStr.sidebar_view_harness)
    case .recent: return skeinTr(locale, SkeinStr.sidebar_view_recent)
    }
}

private func accessModeLabel(_ mode: String, locale: String) -> String {
    switch mode {
    case ProtocolConstants.accessPlan: return skeinTr(locale, SkeinStr.access_plan_mode)
    case ProtocolConstants.accessAsk: return skeinTr(locale, SkeinStr.access_mode_ask)
    case ProtocolConstants.accessAutoEdit: return skeinTr(locale, SkeinStr.access_mode_auto_edit)
    default: return skeinTr(locale, SkeinStr.access_mode_full_auto)
    }
}

// MARK: - 1. Appearance

@MainActor
struct AppearanceSettingsPage: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    var body: some View {
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_theme_section)) {
            LazyVGrid(
                columns: [GridItem(.flexible(), spacing: SkeinWidgetTokens.spaceSnug), GridItem(.flexible(), spacing: SkeinWidgetTokens.spaceSnug)],
                spacing: SkeinWidgetTokens.spaceSnug
            ) {
                ForEach(SkeinThemeId.allCases) { theme in
                    themeSwatchCard(theme)
                }
            }
            .padding(SkeinWidgetTokens.space3)
        }

        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_appearance_layout_section)) {
            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_inset_cards_label),
                subtitle: skeinTr(locale, SkeinStr.settings_inset_cards_desc),
                isOn: Binding(
                    get: { store.insetCards },
                    set: { store.setInsetCards($0) }
                )
            )

            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                Text(skeinTr(locale, SkeinStr.settings_sidebar_view_label))
                    .font(.skein(size: 14.5, weight: .medium))
                    .foregroundStyle(palette.text)
                Text(skeinTr(locale, SkeinStr.settings_sidebar_view_desc))
                    .font(.skein(size: 12))
                    .foregroundStyle(palette.textMuted)
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        ForEach(SessionGroupMode.selectableModes, id: \.rawValue) { mode in
                            let selected = store.groupMode == mode
                            Button {
                                store.setGroupMode(mode)
                            } label: {
                                Text(groupModeLabel(mode, locale: locale))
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
                }
            }
            .padding(SkeinWidgetTokens.space3)

            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                Text(skeinTr(locale, SkeinStr.settings_sidebar_sort_label))
                    .font(.skein(size: 14.5, weight: .medium))
                    .foregroundStyle(palette.text)
                Picker("", selection: Binding(
                    get: { store.sortOrder },
                    set: { store.setSortOrder($0) }
                )) {
                    Text(skeinTr(locale, SkeinStr.sidebar_sort_updated)).tag(SessionSortOrder.updated)
                    Text(skeinTr(locale, SkeinStr.sidebar_sort_created)).tag(SessionSortOrder.created)
                }
                .pickerStyle(.segmented)
            }
            .padding(SkeinWidgetTokens.space3)

            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                Text(skeinTr(locale, SkeinStr.settings_diff_order_label))
                    .font(.skein(size: 14.5, weight: .medium))
                    .foregroundStyle(palette.text)
                Text(skeinTr(locale, SkeinStr.settings_diff_order_desc))
                    .font(.skein(size: 12))
                    .foregroundStyle(palette.textMuted)
                Picker("", selection: Binding(
                    get: { store.diffOrder },
                    set: { store.setDiffOrder($0) }
                )) {
                    Text(skeinTr(locale, SkeinStr.diff_order_smart)).tag(DiffOrderMode.smart)
                    Text(skeinTr(locale, SkeinStr.diff_order_alpha)).tag(DiffOrderMode.alpha)
                }
                .pickerStyle(.segmented)
            }
            .padding(SkeinWidgetTokens.space3)
        }
    }

    private func themeSwatchCard(_ theme: SkeinThemeId) -> some View {
        let preview = theme.palette
        let selected = store.themeId == theme
        return Button {
            store.setTheme(theme)
        } label: {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                HStack(spacing: 4) {
                    RoundedRectangle(cornerRadius: 4)
                        .fill(preview.surface)
                        .frame(height: 26)
                        .overlay(
                            HStack(spacing: 4) {
                                Circle().fill(preview.accent).frame(width: 8, height: 8)
                                RoundedRectangle(cornerRadius: 2).fill(preview.text.opacity(0.65)).frame(height: 4)
                                Spacer()
                            }
                            .padding(.horizontal, 6)
                        )
                }
                .padding(5)
                .background(preview.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                        .strokeBorder(preview.borderSubtle, lineWidth: 0.75)
                )

                HStack {
                    Text(themeDisplayName(theme, locale: locale))
                        .font(.skein(size: 12.5, weight: selected ? .semibold : .medium))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                    Spacer()
                    if selected {
                        Image(systemName: "checkmark.circle.fill")
                            .font(.system(size: 14))
                            .foregroundStyle(palette.accent)
                    }
                }
            }
            .padding(SkeinWidgetTokens.space2)
            .background(selected ? palette.accent.opacity(0.10) : palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                    .strokeBorder(selected ? palette.accent : palette.borderSubtle, lineWidth: selected ? 1.5 : 0.75)
            )
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// MARK: - 2. Notifications & Live Activities

@MainActor
struct NotificationsSettingsPage: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var pushStatus: PushStatusResultDto?
    @State private var isLoadingPush = false
    @State private var autoSummonPeek = false
    @State private var doneInSightQuiet = true
    @State private var waitingEscalation = true
    @State private var chattyMuteSuggestion = true

    private var liveHost: HostState? {
        store.snapshot.hosts.first(where: \.isLive)
    }

    var body: some View {
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_notif_master)) {
            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_notif_master),
                subtitle: skeinTr(locale, SkeinStr.settings_notif_master_desc),
                isOn: Binding(
                    get: { store.notificationPrefs.enabled },
                    set: { enabled in
                        var next = store.notificationPrefs
                        next.enabled = enabled
                        store.setNotificationPrefs(next)
                        if enabled && !store.notificationsAuthorized {
                            store.requestNotificationAuthorization()
                        }
                    }
                )
            )

            if store.notificationPrefs.enabled && !store.notificationsAuthorized {
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Image(systemName: "bell.slash")
                        .foregroundStyle(palette.badgeDeletion)
                    Text(skeinTr(locale, SkeinStr.settings_live_updates_status_notif_off))
                        .font(.skein(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.badgeDeletion)
                    Spacer()
                    Button {
                        store.requestNotificationAuthorization()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.settings_live_updates_allow_notifications))
                            .font(.skein(size: 12.5, weight: .semibold))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
            }

            if store.notificationPrefs.enabled {
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                SettingsToggleRow(title: skeinTr(locale, SkeinStr.settings_notif_on_approval), subtitle: nil, isOn: notifBinding(\.onApproval))
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                SettingsToggleRow(title: skeinTr(locale, SkeinStr.settings_notif_on_input), subtitle: nil, isOn: notifBinding(\.onInput))
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                SettingsToggleRow(title: skeinTr(locale, SkeinStr.settings_notif_on_done), subtitle: nil, isOn: notifBinding(\.onDone))
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                SettingsToggleRow(title: skeinTr(locale, SkeinStr.settings_notif_on_error), subtitle: nil, isOn: notifBinding(\.onError))
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                SettingsToggleRow(title: skeinTr(locale, SkeinStr.settings_notif_on_peer_alert), subtitle: nil, isOn: notifBinding(\.onPeerAlert))
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                SettingsToggleRow(title: skeinTr(locale, SkeinStr.settings_notif_only_background), subtitle: nil, isOn: notifBinding(\.onlyWhenBackground))
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                SettingsToggleRow(title: skeinTr(locale, SkeinStr.settings_notif_vibrate), subtitle: nil, isOn: notifBinding(\.vibrate))
            }
        }

        // Live Activities & Remote APNs Push
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_live_updates_label)) {
            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_live_updates_label),
                subtitle: skeinTr(locale, SkeinStr.settings_live_updates_desc),
                isOn: Binding(
                    get: { store.liveUpdatesEnabled },
                    set: { store.setLiveUpdatesEnabled($0) }
                )
            )

            if !store.liveActivityAuthorized {
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Text(skeinTr(locale, SkeinStr.settings_live_updates_status_la_off))
                        .font(.skein(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.badgeWarning)
                    Spacer()
                    Button {
                        store.notificationDriver.openSystemSettings()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.settings_live_updates_open_ios_settings))
                            .font(.skein(size: 12.5, weight: .semibold))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
            }

            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)

            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_notif_remote_push),
                subtitle: skeinTr(locale, SkeinStr.settings_notif_remote_push_desc),
                isOn: notifBinding(\.remotePushEnabled)
            )

            if store.notificationPrefs.remotePushEnabled {
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                HStack {
                    let statusText: String = {
                        guard liveHost != nil else { return skeinTr(locale, SkeinStr.settings_notif_push_status_offline) }
                        if let ps = pushStatus, !ps.pushSupported { return skeinTr(locale, SkeinStr.settings_notif_push_status_unsupported) }
                        if store.apnsAlertToken != nil || (pushStatus?.registeredDevices ?? 0) > 0 {
                            return skeinTr(locale, SkeinStr.settings_notif_push_status_ready)
                        }
                        return skeinTr(locale, SkeinStr.settings_notif_push_status_waiting_token)
                    }()
                    Circle()
                        .fill(liveHost == nil ? palette.textMuted : ((pushStatus?.pushSupported == true) ? palette.badgeSuccess : palette.badgeWarning))
                        .frame(width: 7, height: 7)
                    Text(statusText)
                        .font(.skein(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.text)
                    Spacer()
                    if liveHost != nil {
                        Button {
                            Task { await refreshPushStatus() }
                        } label: {
                            Group {
                                if isLoadingPush {
                                    ProgressView().controlSize(.mini).tint(palette.accent)
                                } else {
                                    Text(skeinTr(locale, SkeinStr.settings_notif_push_refresh))
                                        .font(.skein(size: 12.5, weight: .semibold))
                                        .foregroundStyle(palette.accent)
                                }
                            }
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
            }
        }

        // Attention & Focus Toggles
        SettingsSectionCard {
            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_notif_auto_summon_peek),
                subtitle: skeinTr(locale, SkeinStr.settings_notif_auto_summon_peek_desc),
                isOn: $autoSummonPeek
            )
            .onChange(of: autoSummonPeek) { val in store.preferences.autoSummonPeek = val }

            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)

            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_notif_quiet_when_viewing),
                subtitle: skeinTr(locale, SkeinStr.settings_notif_quiet_when_viewing_desc),
                isOn: $doneInSightQuiet
            )
            .onChange(of: doneInSightQuiet) { val in store.preferences.doneInSightQuiet = val }

            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)

            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_notif_waiting_escalation),
                subtitle: skeinTr(locale, SkeinStr.settings_notif_waiting_escalation_desc),
                isOn: $waitingEscalation
            )
            .onChange(of: waitingEscalation) { val in store.preferences.waitingEscalationEnabled = val }

            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)

            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_notif_chatty_mute_suggestion),
                subtitle: skeinTr(locale, SkeinStr.settings_notif_chatty_mute_suggestion_desc),
                isOn: $chattyMuteSuggestion
            )
            .onChange(of: chattyMuteSuggestion) { val in store.preferences.chattyMuteSuggestionEnabled = val }
        }
        .onAppear {
            autoSummonPeek = store.preferences.autoSummonPeek
            doneInSightQuiet = store.preferences.doneInSightQuiet
            waitingEscalation = store.preferences.waitingEscalationEnabled
            chattyMuteSuggestion = store.preferences.chattyMuteSuggestionEnabled
        }
        .task {
            await refreshPushStatus()
        }
    }

    private func notifBinding(_ keyPath: WritableKeyPath<MobileNotificationPrefs, Bool>) -> Binding<Bool> {
        Binding(
            get: { store.notificationPrefs[keyPath: keyPath] },
            set: { val in
                var next = store.notificationPrefs
                next[keyPath: keyPath] = val
                store.setNotificationPrefs(next)
            }
        )
    }

    private func refreshPushStatus() async {
        guard let hostId = liveHost?.host.id else { return }
        isLoadingPush = true
        defer { isLoadingPush = false }
        pushStatus = try? await store.client.fetchPushStatus(hostId: hostId)
    }
}

// MARK: - 3. General (Language, Sound Cues, Defaults)

@MainActor
struct GeneralSettingsPage: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private let harnessOptions = HarnessRegistry.builtinStructuredKinds
    private let accessOptions = [
        ProtocolConstants.accessFullAuto,
        ProtocolConstants.accessAutoEdit,
        ProtocolConstants.accessAsk,
        ProtocolConstants.accessPlan
    ]

    var body: some View {
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_language_section)) {
            VStack(spacing: SkeinWidgetTokens.space2) {
                Picker("", selection: Binding(
                    get: { store.language },
                    set: { store.setLanguage($0) }
                )) {
                    Text(skeinTr(locale, SkeinStr.settings_language_auto)).tag(AppLanguage.system)
                    Text(skeinTr(locale, SkeinStr.settings_language_en)).tag(AppLanguage.enUS)
                    Text(skeinTr(locale, SkeinStr.settings_language_zh)).tag(AppLanguage.zhCN)
                }
                .pickerStyle(.segmented)
            }
            .padding(SkeinWidgetTokens.space3)
        }

        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_sound_section)) {
            SettingsToggleRow(
                title: skeinTr(locale, SkeinStr.settings_sound_master),
                subtitle: skeinTr(locale, SkeinStr.settings_sound_master_desc),
                isOn: soundBinding(\.enabled)
            )
            if store.soundPrefs.enabled {
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                soundCueRow(title: skeinTr(locale, SkeinStr.settings_sound_on_done), keyPath: \.onDone, cue: .done)
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                soundCueRow(title: skeinTr(locale, SkeinStr.settings_sound_on_input), keyPath: \.onInput, cue: .input)
                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                soundCueRow(title: skeinTr(locale, SkeinStr.settings_sound_on_attention), keyPath: \.onAttention, cue: .attention)
            }
        }

        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_general_defaults_section)) {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                Text(skeinTr(locale, SkeinStr.settings_default_harness_label))
                    .font(.skein(size: 14.5, weight: .medium))
                    .foregroundStyle(palette.text)
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        ForEach(harnessOptions, id: \.self) { kind in
                            let selected = store.defaultHarness == kind
                            Button {
                                store.setDefaultHarness(kind)
                            } label: {
                                HStack(spacing: 6) {
                                    BrandLogoView(brandId: resolveHarnessBrandId(kind), size: 14)
                                    Text(HarnessRegistry.shortLabel(kind))
                                        .font(.skein(size: 12.5, weight: selected ? .semibold : .medium))
                                }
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
                }
            }
            .padding(SkeinWidgetTokens.space3)

            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                Text(skeinTr(locale, SkeinStr.settings_default_access_label))
                    .font(.skein(size: 14.5, weight: .medium))
                    .foregroundStyle(palette.text)
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        ForEach(accessOptions, id: \.self) { mode in
                            let selected = store.defaultAccessMode == mode
                            Button {
                                store.setDefaultAccessMode(mode)
                            } label: {
                                Text(accessModeLabel(mode, locale: locale))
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
                }
            }
            .padding(SkeinWidgetTokens.space3)
        }
    }

    private func soundCueRow(title: String, keyPath: WritableKeyPath<NotificationSoundPrefs, Bool>, cue: SkeinSoundCue) -> some View {
        HStack(spacing: SkeinWidgetTokens.space2) {
            Button {
                store.soundPlayer.play(cue)
            } label: {
                Text(skeinTr(locale, SkeinStr.settings_sound_test))
                    .font(.skein(size: 12, weight: .semibold))
                    .foregroundStyle(palette.accent)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .frame(minHeight: 36)
                    .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Toggle(title, isOn: soundBinding(keyPath))
                .font(.skein(size: 14.5))
                .foregroundStyle(palette.text)
                .tint(palette.accent)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
        .frame(minHeight: 48)
    }

    private func soundBinding(_ keyPath: WritableKeyPath<NotificationSoundPrefs, Bool>) -> Binding<Bool> {
        Binding(
            get: { store.soundPrefs[keyPath: keyPath] },
            set: { val in
                var next = store.soundPrefs
                next[keyPath: keyPath] = val
                store.setSoundPrefs(next)
            }
        )
    }
}

// MARK: - 6. Collaboration (Approval Policy + Per-Project Peer Policy)

@MainActor
struct CollaborationSettingsPage: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private let peerModes = [
        (ProtocolConstants.peerPolicyOff, SkeinStr.settings_peer_policy_off, SkeinStr.settings_peer_policy_off_desc),
        (ProtocolConstants.peerPolicyAmbientRead, SkeinStr.settings_peer_policy_ambient_read, SkeinStr.settings_peer_policy_ambient_read_desc),
        (ProtocolConstants.peerPolicyAskOnWake, SkeinStr.settings_peer_policy_ask_on_wake, SkeinStr.settings_peer_policy_ask_on_wake_desc),
        (ProtocolConstants.peerPolicyAutoCollaborate, SkeinStr.settings_peer_policy_auto_collaborate, SkeinStr.settings_peer_policy_auto_collaborate_desc)
    ]

    var body: some View {
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_approval_policy_label)) {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                Text(skeinTr(locale, SkeinStr.settings_approval_policy_desc))
                    .font(.skein(size: 12.5))
                    .foregroundStyle(palette.textMuted)
                Picker("", selection: Binding(
                    get: { store.approvalPolicy },
                    set: { store.setApprovalPolicy($0) }
                )) {
                    Text(skeinTr(locale, SkeinStr.settings_approval_policy_boundary)).tag(ApprovalPolicyMode.boundary)
                    Text(skeinTr(locale, SkeinStr.settings_approval_policy_ask_all)).tag(ApprovalPolicyMode.askAll)
                }
                .pickerStyle(.segmented)
            }
            .padding(SkeinWidgetTokens.space3)
        }

        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_peer_section)) {
            if store.snapshot.projects.isEmpty {
                Text(skeinTr(locale, SkeinStr.settings_peer_section_hint))
                    .font(.skein(size: 13))
                    .foregroundStyle(palette.textMuted)
                    .padding(SkeinWidgetTokens.space3)
            } else {
                ForEach(Array(store.snapshot.projects.enumerated()), id: \.element.id) { idx, project in
                    ProjectPeerPolicyEditorRow(project: project, peerModes: peerModes)
                    if idx < store.snapshot.projects.count - 1 {
                        Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                    }
                }
            }
        }
    }
}

@MainActor
private struct ProjectPeerPolicyEditorRow: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let project: Project
    let peerModes: [(String, String, String)]

    @State private var draft = PeerPolicy()
    @State private var lastSavedPolicy = PeerPolicy()
    @State private var expanded = false
    @State private var isSaving = false
    @State private var saveTask: Task<Void, Never>?

    private var localizedPolicyLabel: String {
        if let match = peerModes.first(where: { $0.0 == draft.policy }) {
            return skeinTr(locale, match.1)
        }
        return draft.policy
    }

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            Button {
                expanded.toggle()
            } label: {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    ProjectAvatarView(project: project, size: 24)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(project.name.isEmpty ? project.id : project.name)
                            .font(.skein(size: 14.5, weight: .semibold))
                            .foregroundStyle(palette.text)
                        Text(localizedPolicyLabel)
                            .font(.skein(size: 12))
                            .foregroundStyle(palette.textMuted)
                    }
                    Spacer()
                    Image(systemName: expanded ? "chevron.up" : "chevron.down")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if expanded {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                    Text(skeinTr(locale, SkeinStr.settings_peer_policy_label))
                        .font(.skein(size: 12, weight: .medium))
                        .foregroundStyle(palette.textMuted)

                    ForEach(peerModes, id: \.0) { value, titleKey, descKey in
                        let selected = draft.policy == value
                        Button {
                            draft.policy = value
                            saveImmediately()
                        } label: {
                            HStack {
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(skeinTr(locale, titleKey))
                                        .font(.skein(size: 13.5, weight: selected ? .semibold : .medium))
                                        .foregroundStyle(palette.text)
                                    Text(skeinTr(locale, descKey))
                                        .font(.skein(size: 11.5))
                                        .foregroundStyle(palette.textMuted)
                                }
                                Spacer()
                                if selected {
                                    Image(systemName: "checkmark").foregroundStyle(palette.accent)
                                }
                            }
                            .padding(SkeinWidgetTokens.space2)
                            .frame(minHeight: 44)
                            .background(selected ? palette.accent.opacity(0.10) : palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }

                    Toggle(skeinTr(locale, SkeinStr.settings_peer_steer_conflict_label), isOn: $draft.steerOnConflict)
                        .font(.skein(size: 13.5))
                        .foregroundStyle(palette.text)
                        .tint(palette.accent)
                        .onChange(of: draft.steerOnConflict) { _ in saveImmediately() }

                    Stepper(skeinTr(locale, SkeinStr.peer_card_hop_depth, "\(draft.maxHopDepth)"), value: $draft.maxHopDepth, in: 1...12)
                        .font(.skeinMono(size: 12.5))
                        .foregroundStyle(palette.text)
                        .onChange(of: draft.maxHopDepth) { _ in scheduleDebouncedSave() }

                    Stepper(skeinTr(locale, SkeinStr.elapsed_seconds, draft.wakeCooldownSec), value: $draft.wakeCooldownSec, in: 0...120, step: 5)
                        .font(.skeinMono(size: 12.5))
                        .foregroundStyle(palette.text)
                        .onChange(of: draft.wakeCooldownSec) { _ in scheduleDebouncedSave() }

                    if isSaving {
                        ProgressView().controlSize(.mini).tint(palette.accent)
                    }
                }
                .padding(.top, 4)
            }
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
        .onAppear {
            let loaded = store.snapshot.peerPolicyForProject(hostId: project.hostId, projectId: project.id) ?? PeerPolicy()
            lastSavedPolicy = loaded
            draft = loaded
        }
        .onDisappear {
            saveTask?.cancel()
            saveTask = nil
        }
    }

    private func scheduleDebouncedSave() {
        guard draft != lastSavedPolicy else { return }
        saveTask?.cancel()
        saveTask = Task {
            try? await Task.sleep(nanoseconds: 400_000_000)
            guard !Task.isCancelled else { return }
            await persist()
        }
    }

    private func saveImmediately() {
        guard draft != lastSavedPolicy else { return }
        saveTask?.cancel()
        saveTask = Task {
            guard !Task.isCancelled else { return }
            await persist()
        }
    }

    private func persist() async {
        let copy = draft
        guard copy != lastSavedPolicy else { return }
        isSaving = true
        defer { isSaving = false }
        do {
            try await store.client.setPeerPolicy(hostId: project.hostId, projectId: project.id, policy: copy)
            guard !Task.isCancelled else { return }
            lastSavedPolicy = copy
        } catch {
            guard !Task.isCancelled else { return }
            draft = lastSavedPolicy
            store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
        }
    }
}

// MARK: - 7. Projects & Memories CRUD

@MainActor
struct ProjectsSettingsPage: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var memoriesProject: Project?

    var body: some View {
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_section_projects)) {
            if store.snapshot.projects.isEmpty {
                Text(skeinTr(locale, SkeinStr.settings_projects_empty))
                    .font(.skein(size: 14))
                    .foregroundStyle(palette.textMuted)
                    .padding(SkeinWidgetTokens.space3)
            } else {
                ForEach(Array(store.snapshot.projects.enumerated()), id: \.element.id) { idx, project in
                    HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                        ProjectAvatarView(project: project, size: 30)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(project.name.isEmpty ? project.id : project.name)
                                .font(.skein(size: 14.5, weight: .semibold))
                                .foregroundStyle(palette.text)
                                .lineLimit(1)
                            Text(project.rootPath)
                                .font(.skeinMono(size: 11))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                                .truncationMode(.middle)
                        }
                        Spacer()
                        Button {
                            memoriesProject = project
                        } label: {
                            Text(skeinTr(locale, SkeinStr.settings_memories_btn))
                                .font(.skein(size: 12, weight: .semibold))
                                .foregroundStyle(palette.accent)
                                .padding(.horizontal, SkeinWidgetTokens.space2)
                                .frame(minHeight: 36)
                                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)

                        Button(role: .destructive) {
                            Task {
                                do {
                                    try await store.client.removeProject(hostId: project.hostId, projectId: project.id)
                                } catch {
                                    store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                                }
                            }
                        } label: {
                            Image(systemName: "trash")
                                .font(.system(size: 14))
                                .foregroundStyle(palette.badgeDeletion)
                                .frame(width: 44, height: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.project_remove_action))
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.space2)

                    if idx < store.snapshot.projects.count - 1 {
                        Divider().overlay(palette.borderSubtle).padding(.leading, 54)
                    }
                }
            }
        }
        .sheet(item: $memoriesProject) { project in
            ProjectMemoriesSheet(project: project)
                .presentationDetents([.large])
        }
    }
}

@MainActor
private struct ProjectMemoriesSheet: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    let project: Project

    @State private var memories: [MemoryRecord] = []
    @State private var isLoading = false
    @State private var loadError: UiMessageSpec?
    @State private var pendingDeleteMemory: MemoryRecord?
    @State private var newScope = "project"
    @State private var newKey = ""
    @State private var newContent = ""
    @State private var newTags = ""

    var body: some View {
        NavigationStack {
            List {
                Section(skeinTr(locale, SkeinStr.memories_add_title)) {
                    Picker("", selection: $newScope) {
                        Text(skeinTr(locale, SkeinStr.memories_scope_project)).tag("project")
                        Text(skeinTr(locale, SkeinStr.memories_scope_office)).tag("office")
                        Text(skeinTr(locale, SkeinStr.memories_scope_template)).tag("template")
                    }
                    .pickerStyle(.segmented)

                    TextField(skeinTr(locale, SkeinStr.memories_key_placeholder), text: $newKey)
                        .font(.skeinMono(size: 13.5))
                        .foregroundStyle(palette.text)
                        .padding(SkeinWidgetTokens.space2)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                        )
                    TextField(skeinTr(locale, SkeinStr.memories_content_placeholder), text: $newContent, axis: .vertical)
                        .lineLimit(2...5)
                        .font(.skein(size: 14))
                        .foregroundStyle(palette.text)
                        .padding(SkeinWidgetTokens.space2)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                        )
                    TextField(skeinTr(locale, SkeinStr.memories_tags_placeholder), text: $newTags)
                        .font(.skein(size: 13))
                        .foregroundStyle(palette.text)
                        .padding(SkeinWidgetTokens.space2)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                        )

                    Button {
                        saveMemory()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.memories_save_btn))
                            .font(.skein(size: 14, weight: .semibold))
                            .foregroundStyle(palette.accent)
                            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(newKey.trimmingCharacters(in: .whitespaces).isEmpty || newContent.trimmingCharacters(in: .whitespaces).isEmpty)
                }
                .listRowBackground(palette.surface)

                Section(skeinTr(locale, SkeinStr.memories_title)) {
                    if let loadError {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            Text(loadError.resolve(localeTag: locale))
                                .font(.skein(size: 13))
                                .foregroundStyle(palette.badgeDeletion)
                            Spacer(minLength: 8)
                            Button {
                                Task { await loadMemories() }
                            } label: {
                                Text(skeinTr(locale, SkeinStr.common_retry))
                                    .font(.skein(size: 12.5, weight: .semibold))
                                    .foregroundStyle(palette.accent)
                                    .frame(minWidth: 44, minHeight: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .disabled(isLoading)
                        }
                    }

                    if isLoading && memories.isEmpty {
                        ProgressView().tint(palette.accent)
                    } else if memories.isEmpty && loadError == nil {
                        Text(skeinTr(locale, SkeinStr.memories_empty))
                            .font(.skein(size: 13.5))
                            .foregroundStyle(palette.textMuted)
                    } else if !memories.isEmpty {
                        ForEach(memories) { mem in
                            HStack(alignment: .top, spacing: SkeinWidgetTokens.space2) {
                                VStack(alignment: .leading, spacing: 3) {
                                    Text(mem.key)
                                        .font(.skeinMono(size: 13, weight: .semibold))
                                        .foregroundStyle(palette.text)
                                    Text(mem.content)
                                        .font(.skein(size: 13))
                                        .foregroundStyle(palette.textMuted)
                                    if !mem.tags.isEmpty {
                                        Text(mem.tags.joined(separator: ", "))
                                            .font(.skeinMono(size: 11))
                                            .foregroundStyle(palette.accent)
                                    }
                                }
                                Spacer()
                                Button(role: .destructive) {
                                    pendingDeleteMemory = mem
                                } label: {
                                    Image(systemName: "trash")
                                        .foregroundStyle(palette.badgeDeletion)
                                        .frame(width: 44, height: 44)
                                        .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                .accessibilityLabel(skeinTr(locale, SkeinStr.memories_delete_cd))
                            }
                        }
                    }
                }
                .listRowBackground(palette.surface)
            }
            .scrollContentBackground(.hidden)
            .background(palette.background)
            .navigationTitle(project.name.isEmpty ? skeinTr(locale, SkeinStr.memories_title) : project.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button(skeinTr(locale, SkeinStr.common_close)) { dismiss() }
                }
            }
            .confirmationDialog(
                skeinTr(locale, SkeinStr.memories_delete_cd),
                isPresented: Binding(
                    get: { pendingDeleteMemory != nil },
                    set: { if !$0 { pendingDeleteMemory = nil } }
                ),
                titleVisibility: .visible,
                presenting: pendingDeleteMemory
            ) { mem in
                Button(skeinTr(locale, SkeinStr.common_delete), role: .destructive) {
                    pendingDeleteMemory = nil
                    deleteMemory(mem)
                }
                Button(skeinTr(locale, SkeinStr.common_cancel), role: .cancel) {
                    pendingDeleteMemory = nil
                }
            } message: { mem in
                Text(mem.key)
            }
            .task { await loadMemories() }
        }
        .presentationDetents([.large])
    }

    private func loadMemories() async {
        isLoading = true
        defer { isLoading = false }
        do {
            let loaded = try await store.client.listMemories(hostId: project.hostId, projectId: project.id)
            memories = loaded
            loadError = nil
        } catch {
            loadError = SkeinErrorLocalizer.fromError(error)
        }
    }

    private func saveMemory() {
        let tags = newTags.split(separator: ",").map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        let payload: [String: Any] = [
            "project_id": project.id,
            "scope": newScope,
            "key": newKey.trimmingCharacters(in: .whitespacesAndNewlines),
            "content": newContent.trimmingCharacters(in: .whitespacesAndNewlines),
            "tags": tags
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: payload),
              let json = String(data: data, encoding: .utf8) else { return }
        Task {
            do {
                try await store.client.upsertMemory(hostId: project.hostId, paramsJSON: json)
                newKey = ""
                newContent = ""
                newTags = ""
                await loadMemories()
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func deleteMemory(_ mem: MemoryRecord) {
        let deletedKey = mem.key
        Task {
            do {
                try await store.client.deleteMemory(hostId: project.hostId, projectId: project.id, scope: mem.scope, key: deletedKey)
                store.showToast(title: .key(SkeinStr.memories_deleted_toast, [deletedKey]), tone: .info)
                await loadMemories()
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }
}

// MARK: - 8. Hosts Quick Page

@MainActor
struct HostsQuickSettingsPage: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    var body: some View {
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_category_hosts)) {
            if store.snapshot.hosts.isEmpty {
                Text(skeinTr(locale, SkeinStr.hosts_empty_body))
                    .font(.skein(size: 13.5))
                    .foregroundStyle(palette.textMuted)
                    .padding(SkeinWidgetTokens.space3)
            } else {
                ForEach(Array(store.snapshot.hosts.enumerated()), id: \.element.id) { idx, hs in
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        Circle()
                            .fill(hs.isLive ? palette.badgeSuccess : (hs.isConnectingOrSyncing ? palette.badgeWarning : palette.textMuted.opacity(0.45)))
                            .frame(width: 8, height: 8)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(hs.host.name.isEmpty ? hs.host.id : hs.host.name)
                                .font(.skein(size: 14.5, weight: .semibold))
                                .foregroundStyle(palette.text)
                            Text("\(localizedPhaseLabel(hs.phase, locale: locale)) · \(localizedTransportLabel(hs.effectiveMode, locale: locale))")
                                .font(.skeinMono(size: 11.5))
                                .foregroundStyle(palette.textMuted)
                        }
                        Spacer()
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceSnug)

                    if idx < store.snapshot.hosts.count - 1 {
                        Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                    }
                }
            }

            Divider().overlay(palette.borderSubtle)

            Button {
                store.openQrPairing()
            } label: {
                Label(skeinTr(locale, SkeinStr.hosts_pair_action), systemImage: "qrcode.viewfinder")
                    .font(.skein(size: 14.5, weight: .semibold))
                    .foregroundStyle(palette.accent)
                    .frame(maxWidth: .infinity, minHeight: 48)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
    }
}

// MARK: - 9. Troubleshooting

@MainActor
struct TroubleshootingSettingsPage: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var officeReportByHost: [String: OfficeToolchainReport] = [:]
    @State private var isProbing = false
    @State private var diagnosticsCopied = false

    private var detectedHarnesses: [String] {
        Array(Set(store.snapshot.hosts.flatMap(\.harnesses).filter(\.available).map(\.kind))).sorted()
    }

    var body: some View {
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_about_harnesses_label)) {
            if detectedHarnesses.isEmpty {
                Text(skeinTr(locale, SkeinStr.settings_about_harnesses_none))
                    .font(.skein(size: 13.5))
                    .foregroundStyle(palette.textMuted)
                    .padding(SkeinWidgetTokens.space3)
            } else {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        ForEach(detectedHarnesses, id: \.self) { kind in
                            HStack(spacing: 6) {
                                BrandLogoView(brandId: resolveHarnessBrandId(kind), size: 14)
                                Text(HarnessRegistry.shortLabel(kind))
                                    .font(.skeinMono(size: 12, weight: .medium))
                                    .foregroundStyle(palette.text)
                            }
                            .padding(.horizontal, SkeinWidgetTokens.space2)
                            .padding(.vertical, 6)
                            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                        }
                    }
                    .padding(SkeinWidgetTokens.space3)
                }
            }
        }

        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_office_toolchain_section)) {
            let liveHosts = store.snapshot.hosts.filter(\.isLive)
            if liveHosts.isEmpty {
                Text(skeinTr(locale, SkeinStr.settings_office_toolchain_empty))
                    .font(.skein(size: 13))
                    .foregroundStyle(palette.textMuted)
                    .padding(SkeinWidgetTokens.space3)
            } else {
                ForEach(Array(liveHosts.enumerated()), id: \.element.id) { idx, hs in
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                        HStack {
                            Text(hs.host.name.isEmpty ? hs.host.id : hs.host.name)
                                .font(.skein(size: 14.5, weight: .semibold))
                                .foregroundStyle(palette.text)
                            Spacer()
                            Button {
                                Task {
                                    isProbing = true
                                    defer { isProbing = false }
                                    if let r = try? await store.client.probeOfficeToolchain(hostId: hs.host.id, force: true) {
                                        officeReportByHost[hs.host.id] = r
                                    }
                                }
                            } label: {
                                Text(skeinTr(locale, SkeinStr.settings_office_toolchain_probe_btn))
                                    .font(.skein(size: 12.5, weight: .semibold))
                                    .foregroundStyle(palette.accent)
                                    .frame(minWidth: 44, minHeight: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .disabled(isProbing)
                        }
                        if let rep = officeReportByHost[hs.host.id] {
                            let ready = rep.tools.filter(\.available).count
                            Text(skeinTr(locale, SkeinStr.settings_office_toolchain_ready_count, ready, rep.tools.count))
                                .font(.skeinMono(size: 12))
                                .foregroundStyle(palette.badgeSuccess)
                        }
                    }
                    .padding(SkeinWidgetTokens.space3)
                    if idx < liveHosts.count - 1 {
                        Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                    }
                }
            }
        }

        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_troubleshooting_tools_section)) {
            actionRow(title: skeinTr(locale, SkeinStr.hosts_reconnect), symbol: "arrow.triangle.2.circlepath") {
                Task {
                    try? await store.client.resumeConnections()
                    await store.client.refreshSnapshot(forceFull: true)
                }
            }
            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
            actionRow(title: skeinTr(locale, SkeinStr.common_refresh), symbol: "arrow.clockwise") {
                Task { await store.client.refreshSnapshot(forceFull: true) }
            }
            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
            actionRow(title: skeinTr(locale, SkeinStr.common_clear), symbol: "memorychip") {
                store.handleTrimMemory()
            }
            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
            actionRow(
                title: skeinTr(locale, diagnosticsCopied ? SkeinStr.settings_about_diagnostics_copied : SkeinStr.settings_about_copy_diagnostics),
                symbol: diagnosticsCopied ? "checkmark" : "doc.on.doc"
            ) {
                #if canImport(UIKit)
                UIPasteboard.general.string = buildSanitizedDiagnosticsJSON(store: store)
                #endif
                diagnosticsCopied = true
            }
        }
    }

    private func actionRow(title: String, symbol: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: SkeinWidgetTokens.space3) {
                Image(systemName: symbol)
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(palette.accent)
                    .frame(width: 24)
                Text(title)
                    .font(.skein(size: 14.5, weight: .medium))
                    .foregroundStyle(palette.text)
                Spacer()
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// MARK: - 10. About & Updates (Strictly Sanitized — No Internal Framework Names)

@MainActor
func buildSanitizedDiagnosticsJSON(store: SkeinAppStore) -> String {
    let liveCount = store.snapshot.hosts.filter { $0.isLive || $0.host.connected }.count
    let detected = Array(Set(store.snapshot.hosts.flatMap(\.harnesses).filter(\.available).map(\.kind))).sorted()
    let obj: [String: Any] = [
        "app_version": SkeinAppStore.appVersion,
        "protocol_schema": ProtocolConstants.schemaVersion,
        "platform": ProtocolConstants.updateTargetIos,
        "hosts_total": store.snapshot.hosts.count,
        "hosts_live": liveCount,
        "projects_count": store.snapshot.projects.count,
        "sessions_count": store.snapshot.sessions.count,
        "detected_harnesses": detected
    ]
    guard let data = try? JSONSerialization.data(withJSONObject: obj, options: [.prettyPrinted, .sortedKeys]),
          let raw = String(data: data, encoding: .utf8) else {
        return "{}"
    }
    return raw
}

@MainActor
struct AboutSettingsPage: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var copied = false

    private var liveHostCount: Int {
        store.snapshot.hosts.filter { $0.isLive || ($0.host.connected && !$0.isConnectingOrSyncing) }.count
    }

    private var detectedHarnesses: [String] {
        Array(Set(store.snapshot.hosts.flatMap(\.harnesses).filter(\.available).map(\.kind))).sorted()
    }

    var body: some View {
        SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_diagnostics_section)) {
            VStack(spacing: SkeinWidgetTokens.space2) {
                kvRow(label: skeinTr(locale, SkeinStr.settings_about_app_version), value: "v\(SkeinAppStore.appVersion)")
                kvRow(label: skeinTr(locale, SkeinStr.settings_protocol_label), value: ProtocolConstants.schemaVersion)
                kvRow(label: skeinTr(locale, SkeinStr.settings_category_hosts), value: "\(liveHostCount)/\(store.snapshot.hosts.count)")
                kvRow(
                    label: skeinTr(locale, SkeinStr.settings_about_harnesses_label),
                    value: detectedHarnesses.isEmpty ? skeinTr(locale, SkeinStr.settings_about_harnesses_none) : detectedHarnesses.map { HarnessRegistry.shortLabel($0) }.joined(separator: ", ")
                )

                Button {
                    #if canImport(UIKit)
                    UIPasteboard.general.string = buildSanitizedDiagnosticsJSON(store: store)
                    #endif
                    copied = true
                } label: {
                    Label(
                        skeinTr(locale, copied ? SkeinStr.settings_about_diagnostics_copied : SkeinStr.settings_about_copy_diagnostics),
                        systemImage: copied ? "checkmark" : "doc.on.doc"
                    )
                    .font(.skein(size: 13.5, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.top, 4)
            }
            .padding(SkeinWidgetTokens.space3)
        }

        SettingsSectionCard(title: skeinTr(locale, SkeinStr.update_section_title)) {
            let check = store.appUpdateCheck
            let release = check?.release
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceSnug) {
                kvRow(label: skeinTr(locale, SkeinStr.update_current_build_label), value: "v\(SkeinAppStore.appVersion)")

                if let updatesUrl = check?.updatesUrl, !updatesUrl.isEmpty {
                    kvRow(label: skeinTr(locale, SkeinStr.update_ota_source_label), value: updatesUrl)
                }

                if let release {
                    Text(skeinTr(locale, SkeinStr.update_available_summary, release.versionName, "\(release.versionCode)", check?.hostName ?? ""))
                        .font(.skein(size: 13.5, weight: .medium))
                        .foregroundStyle(palette.accent)
                    if let url = URL(string: release.externalUrl), !release.externalUrl.isEmpty {
                        Link(destination: url) {
                            Text(skeinTr(locale, SkeinStr.update_action_open_link))
                                .font(.skein(size: 14, weight: .semibold))
                                .foregroundStyle(palette.primaryButtonColors.foreground)
                                .frame(maxWidth: .infinity, minHeight: 44)
                                .background(palette.primaryButtonColors.background, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        }
                    } else {
                        Text(skeinTr(locale, SkeinStr.update_ios_external_hint))
                            .font(.skein(size: 12.5))
                            .foregroundStyle(palette.textMuted)
                    }
                } else if let check, !check.available {
                    Text(skeinTr(locale, SkeinStr.update_up_to_date))
                        .font(.skein(size: 13))
                        .foregroundStyle(palette.badgeSuccess)
                } else {
                    Text(skeinTr(locale, SkeinStr.update_no_package_hosted))
                        .font(.skein(size: 13))
                        .foregroundStyle(palette.textMuted)
                }

                Button {
                    store.checkAppUpdate()
                } label: {
                    Text(skeinTr(locale, SkeinStr.update_action_check))
                        .font(.skein(size: 13.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .padding(SkeinWidgetTokens.space3)
        }
    }

    private func kvRow(label: String, value: String) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(label)
                .font(.skein(size: 13))
                .foregroundStyle(palette.textMuted)
            Spacer()
            Text(value)
                .font(.skeinMono(size: 12.5, weight: .medium))
                .foregroundStyle(palette.text)
                .multilineTextAlignment(.trailing)
                .lineLimit(2)
        }
    }
}
