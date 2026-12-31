import SwiftUI

// MARK: - Settings Grouping & Metadata

private let settingsCategoryGroups: [[SettingsCategory]] = [
    [.appearance, .notifications, .general, .modelRoles, .harnesses],
    [.collaboration, .projects, .hosts],
    [.troubleshooting, .about]
]

func settingsCategoryTitle(_ category: SettingsCategory, locale: String) -> String {
    switch category {
    case .appearance: return skeinTr(locale, SkeinStr.settings_section_appearance)
    case .notifications: return skeinTr(locale, SkeinStr.settings_category_notifications)
    case .general: return skeinTr(locale, SkeinStr.settings_section_general)
    case .modelRoles: return skeinTr(locale, SkeinStr.settings_category_model_roles)
    case .harnesses: return skeinTr(locale, SkeinStr.settings_category_harnesses)
    case .collaboration: return skeinTr(locale, SkeinStr.settings_section_collaboration)
    case .projects: return skeinTr(locale, SkeinStr.settings_section_projects)
    case .hosts: return skeinTr(locale, SkeinStr.settings_category_hosts)
    case .troubleshooting: return skeinTr(locale, SkeinStr.settings_category_troubleshooting)
    case .about: return skeinTr(locale, SkeinStr.settings_section_about)
    }
}

func settingsCategorySymbol(_ category: SettingsCategory) -> String {
    switch category {
    case .appearance: return "paintpalette"
    case .notifications: return "bell"
    case .general: return "slider.horizontal.3"
    case .modelRoles: return "cpu"
    case .harnesses: return "wrench.and.screwdriver"
    case .collaboration: return "person.2"
    case .projects: return "folder"
    case .hosts: return "server.rack"
    case .troubleshooting: return "stethoscope"
    case .about: return "info.circle"
    }
}

func themeDisplayName(_ themeId: SkeinThemeId, locale: String) -> String {
    switch themeId {
    case .skeinDark: return skeinTr(locale, SkeinStr.settings_theme_skein_dark)
    case .skeinLight: return skeinTr(locale, SkeinStr.settings_theme_skein_light)
    case .everforest: return skeinTr(locale, SkeinStr.settings_theme_everforest)
    case .gruvbox: return skeinTr(locale, SkeinStr.settings_theme_gruvbox)
    case .duskDark: return skeinTr(locale, SkeinStr.settings_theme_dusk_dark)
    case .duskLight: return skeinTr(locale, SkeinStr.settings_theme_dusk_light)
    }
}

// MARK: - SettingsScreen

@MainActor
public struct SettingsScreen: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    public init() {}

    private var activeDetailCategory: SettingsCategory? {
        if case .settingsCategory(let cat) = store.navigationPath.last {
            return cat
        }
        return nil
    }

    public var body: some View {
        categoryIndexList
            .background(palette.background.ignoresSafeArea())
            .navigationTitle(skeinTr(locale, SkeinStr.settings_title))
    }

    private var categoryIndexList: some View {
        ScrollView {
            LazyVStack(spacing: SkeinWidgetTokens.space4) {
                ForEach(Array(settingsCategoryGroups.enumerated()), id: \.offset) { _, group in
                    VStack(spacing: 0) {
                        ForEach(Array(group.enumerated()), id: \.element.id) { idx, category in
                            Button {
                                store.openSettingsCategory(category)
                            } label: {
                                categoryRowContent(
                                    category: category,
                                    selected: activeDetailCategory == category
                                )
                            }
                            .buttonStyle(.plain)

                            if idx < group.count - 1 {
                                Divider()
                                    .overlay(palette.borderSubtle)
                                    .padding(.leading, 52)
                            }
                        }
                    }
                    .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusComposer))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusComposer)
                            .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
                    )
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
        }
        .background(palette.background)
    }

    private func categoryRowContent(category: SettingsCategory, selected: Bool) -> some View {
        let liveHostCount = store.snapshot.hosts.filter { $0.isLive || ($0.host.connected && !$0.isConnectingOrSyncing) }.count
        let dotColor: Color? = {
            switch category {
            case .hosts:
                if liveHostCount > 0 { return palette.badgeSuccess }
                if store.snapshot.hosts.contains(where: \.isConnectingOrSyncing) { return palette.badgeWarning }
                return palette.textMuted.opacity(0.45)
            case .harnesses:
                return hasAnyHarnessUpdateAvailable(hosts: store.snapshot.hosts) ? palette.accent : nil
            case .about:
                return store.appUpdateCheck?.available == true ? palette.accent : nil
            default:
                return nil
            }
        }()

        return HStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: settingsCategorySymbol(category))
                .font(.system(size: 16, weight: .medium))
                .foregroundStyle(selected ? palette.accent : palette.textMuted)
                .frame(width: 28, height: 28)
                .background(selected ? palette.accent.opacity(0.14) : palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))

            Text(settingsCategoryTitle(category, locale: locale))
                .font(.skein(size: 15, weight: selected ? .semibold : .medium))
                .foregroundStyle(palette.text)
                .lineLimit(1)

            Spacer(minLength: 8)

            if let dotColor {
                Circle()
                    .fill(dotColor)
                    .frame(width: 7, height: 7)
            }

            Text(categorySummaryValue(category, liveHostCount: liveHostCount))
                .font(.skein(size: 13))
                .foregroundStyle(palette.textMuted)
                .lineLimit(1)

            Image(systemName: "chevron.right")
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(palette.textMuted)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .frame(minHeight: 50)
        .background(selected ? palette.surfaceHover : Color.clear)
        .contentShape(Rectangle())
    }

    private func categorySummaryValue(_ category: SettingsCategory, liveHostCount: Int) -> String {
        switch category {
        case .appearance:
            return themeDisplayName(store.themeId, locale: locale)
        case .notifications:
            if store.notificationPrefs.enabled { return skeinTr(locale, SkeinStr.settings_summary_on) }
            if store.liveUpdatesEnabled || store.soundPrefs.enabled { return skeinTr(locale, SkeinStr.settings_summary_partial) }
            return skeinTr(locale, SkeinStr.settings_summary_off)
        case .general:
            switch store.language {
            case .system: return skeinTr(locale, SkeinStr.settings_language_short_auto)
            case .enUS: return skeinTr(locale, SkeinStr.settings_language_short_en)
            case .zhCN: return skeinTr(locale, SkeinStr.settings_language_short_zh)
            }
        case .modelRoles:
            let host = store.snapshot.hosts.first(where: \.isLive) ?? store.snapshot.hosts.first
            let configured = host?.roles.filter(\.configured).count ?? 0
            return "\(configured)"
        case .harnesses:
            let host = store.snapshot.hosts.first(where: \.isLive) ?? store.snapshot.hosts.first
            let effective = HarnessRegistry.effectiveStructuredHarnesses(harnesses: host?.harnesses ?? [], upgradeStates: host?.harnessUpgrades ?? [])
            let installed = effective.filter(\.available).count
            return "\(installed)/\(effective.count)"
        case .collaboration:
            return store.approvalPolicy == .askAll
                ? skeinTr(locale, SkeinStr.settings_approval_policy_ask_all)
                : skeinTr(locale, SkeinStr.settings_approval_policy_boundary)
        case .projects:
            return "\(store.snapshot.projects.count)"
        case .hosts:
            return "\(liveHostCount)/\(store.snapshot.hosts.count)"
        case .troubleshooting:
            return ""
        case .about:
            return "v\(SkeinAppStore.appVersion)"
        }
    }
}

// MARK: - SettingsCategoryDetailScreen

@MainActor
public struct SettingsCategoryDetailScreen: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    public let category: SettingsCategory

    public init(category: SettingsCategory) {
        self.category = category
    }

    public var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: SkeinWidgetTokens.space4) {
                switch category {
                case .appearance:
                    AppearanceSettingsPage()
                case .notifications:
                    NotificationsSettingsPage()
                case .general:
                    GeneralSettingsPage()
                case .modelRoles:
                    SettingsModelRolesSectionView()
                case .harnesses:
                    SettingsHarnessesSectionView()
                case .collaboration:
                    CollaborationSettingsPage()
                case .projects:
                    ProjectsSettingsPage()
                case .hosts:
                    HostsQuickSettingsPage()
                case .troubleshooting:
                    TroubleshootingSettingsPage()
                case .about:
                    AboutSettingsPage()
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
            .frame(maxWidth: 680, alignment: .leading)
            .frame(maxWidth: .infinity)
        }
        .background(palette.background.ignoresSafeArea())
        .navigationTitle(settingsCategoryTitle(category, locale: locale))
        .navigationBarTitleDisplayMode(.inline)
    }
}
