import SwiftUI

// MARK: - Shell Action Environment Key (Clean Cross-View Triggering)

private struct SkeinOpenQuickPickerKey: EnvironmentKey {
    nonisolated(unsafe) static let defaultValue: @MainActor () -> Void = {}
}

extension EnvironmentValues {
    var skeinOpenQuickPicker: @MainActor () -> Void {
        get { self[SkeinOpenQuickPickerKey.self] }
        set { self[SkeinOpenQuickPickerKey.self] = newValue }
    }
}

// MARK: - Adaptive Root Shell (iPhone Compact / iPad Regular)

public struct SkeinRootView: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @State private var showQuickPicker: Bool = false
    @State private var dismissedUpdateReleaseId: String = ""

    public init() {}

    private var palette: SkeinWidgetPalette { store.palette }
    private var locale: String { store.effectiveLocaleTag }
    private var isRegularLayout: Bool { horizontalSizeClass == .regular }
    private var showFloatingTabBar: Bool { !isRegularLayout && store.navigationPath.isEmpty }

    private var activeSyncBannerInfo: (hostName: String, percent: Int)? {
        for hs in store.snapshot.hosts where hs.phase == ProtocolConstants.phaseSyncingSeq {
            let liveProgress = store.syncProgressByHost[hs.host.id]
            let localSeq = liveProgress?.replayed ?? hs.syncLocalSeq
            let targetSeq = liveProgress?.target ?? hs.syncTargetSeq
            let pct = calculateSyncProgressPercent(localSeq: localSeq, targetSeq: targetSeq) ?? 0
            let name = hs.host.name.isEmpty ? hs.host.id : hs.host.name
            return (name, pct)
        }
        return nil
    }

    private var visibleUpdateRelease: AppUpdateRelease? {
        guard store.securityAlert == nil,
              let check = store.appUpdateCheck,
              check.available,
              let release = check.release,
              release.id != dismissedUpdateReleaseId else {
            return nil
        }
        return release
    }

    public var body: some View {
        ZStack(alignment: .bottom) {
            Group {
                if isRegularLayout {
                    regularSplitShell
                } else {
                    compactPhoneShell
                }
            }
            .background(palette.background)

            // Global Floating Banners (Sync catch-up + App update)
            VStack(spacing: SkeinWidgetTokens.space2) {
                if let sync = activeSyncBannerInfo, store.securityAlert == nil {
                    syncProgressBanner(hostName: sync.hostName, percent: sync.percent)
                        .transition(.move(edge: .top).combined(with: .opacity))
                }
                if let release = visibleUpdateRelease {
                    appUpdateBanner(release: release)
                        .transition(.move(edge: .top).combined(with: .opacity))
                }
                Spacer()
            }
            .padding(.top, isRegularLayout ? SkeinWidgetTokens.space3 : SkeinWidgetTokens.space2)
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .allowsHitTesting(true)

            // Floating 4-Tab Bar (Compact only, hidden when pushed into a detail route)
            if showFloatingTabBar {
                floatingTabBar
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .padding(.bottom, SkeinWidgetTokens.space2)
                    .transition(
                        reduceMotion
                            ? .opacity
                            : .move(edge: .bottom).combined(with: .opacity)
                    )
            }

            // Global Toast Host (max 4 stacked, 5 semantic tones, swipe-to-dismiss)
            if store.securityAlert == nil {
                VStack {
                    Spacer()
                    HStack {
                        if isRegularLayout { Spacer() }
                        SkeinToastHost()
                        if !isRegularLayout { Spacer() }
                    }
                    .padding(.bottom, toastBottomInset)
                }
                .allowsHitTesting(!store.toasts.isEmpty)
            }

            // Highest-Z Non-Dismissible Security Blocking Gate (No Bypass)
            if let alert = store.securityAlert {
                SecurityBlockingDialog(
                    alert: alert,
                    onRepin: {
                        let hostId = alert.hostId
                        store.dismissSecurityAlert()
                        Task { @MainActor in
                            try? await store.client.disconnectHost(hostId: hostId)
                            store.openQrPairing()
                        }
                    },
                    onDisconnect: {
                        let hostId = alert.hostId
                        store.dismissSecurityAlert()
                        Task {
                            try? await store.client.disconnectHost(hostId: hostId)
                        }
                    }
                )
                .zIndex(999)
                .transition(.opacity)
            }
        }
        .animation(SkeinMotion.fast(reduceMotion: reduceMotion), value: store.navigationPath.isEmpty)
        .animation(SkeinMotion.fast(reduceMotion: reduceMotion), value: store.securityAlert != nil)
        .environment(\.skeinPalette, palette)
        .environment(\.skeinLocale, locale)
        .environment(\.skeinOpenQuickPicker, { showQuickPicker = true })
        .preferredColorScheme(palette.isDark ? .dark : .light)
        .sheet(isPresented: $showQuickPicker) {
            QuickPickerSheet {
                showQuickPicker = false
            }
            .environmentObject(store)
            .environment(\.skeinPalette, palette)
            .environment(\.skeinLocale, locale)
            .preferredColorScheme(palette.isDark ? .dark : .light)
            .presentationDetents([.medium, .large])
        }
        .sheet(
            isPresented: Binding(
                get: { store.approvalPeek != nil },
                set: { presented in
                    if !presented {
                        store.dismissApprovalPeek()
                    }
                }
            )
        ) {
            if let approval = store.approvalPeek {
                ApprovalPeekSheet(approval: approval)
                    .environmentObject(store)
                    .environment(\.skeinPalette, palette)
                    .environment(\.skeinLocale, locale)
                    .preferredColorScheme(palette.isDark ? .dark : .light)
                    .presentationDetents([.large])
            }
        }
        .onAppear {
            store.bootstrap()
        }
        .onChange(of: store.activeThreadSessionId) { next in
            store.client.setActiveThreadSessionId(next)
        }
    }

    private var toastBottomInset: CGFloat {
        if isRegularLayout { return SkeinWidgetTokens.space4 }
        if showFloatingTabBar { return 78 }
        return 84
    }

    // MARK: - Compact Phone Shell (NavigationStack + Edge Swipe-Back)

    private var compactPhoneShell: some View {
        NavigationStack(path: $store.navigationPath) {
            activeTabRootView
                .navigationDestination(for: DetailRoute.self) { route in
                    destinationView(for: route)
                        .toolbar(.hidden, for: .tabBar)
                }
        }
        .tint(palette.activeControlTint)
    }

    // MARK: - Regular iPad 2-Column Split Shell

    private var masterColumnWidth: CGFloat {
        switch store.activeTab {
        case .sessions, .settings: return 340
        case .hosts, .usage: return 380
        }
    }

    private var regularSplitShell: some View {
        HStack(spacing: 0) {
            // Left Sidebar Rail
            VStack(spacing: SkeinWidgetTokens.space3) {
                BrandLogoView(brandId: "skein", size: 24)
                    .padding(.top, SkeinWidgetTokens.space4)
                    .padding(.bottom, SkeinWidgetTokens.space2)

                ForEach(MainTab.allCases) { tab in
                    let isSelected = store.activeTab == tab
                    let badge = (tab == .sessions) ? store.totalPendingApprovalCount : 0
                    Button {
                        if tab != store.activeTab {
                            store.navigationPath = []
                            store.activeTab = tab
                        }
                    } label: {
                        ZStack(alignment: .topTrailing) {
                            VStack(spacing: 4) {
                                Image(systemName: tabSymbol(for: tab, active: isSelected))
                                    .font(.system(size: 19, weight: isSelected ? .semibold : .regular))
                                Text(tabTitle(for: tab))
                                    .font(.skein(size: 10.5, weight: isSelected ? .semibold : .medium))
                                    .lineLimit(1)
                            }
                            .foregroundStyle(isSelected ? palette.activeControlTint : palette.textMuted)
                            .frame(width: 64, height: 54)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                    .fill(isSelected ? palette.surfaceHover : Color.clear)
                            )

                            if badge > 0 {
                                badgeCountPill(badge)
                                    .offset(x: -4, y: 2)
                            }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(tabTitle(for: tab))
                }

                Spacer()

                Button {
                    showQuickPicker = true
                } label: {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 17, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .frame(width: 48, height: 48)
                        .background(Circle().fill(palette.surface))
                        .overlay(Circle().strokeBorder(palette.borderControl, lineWidth: 0.75))
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.picker_title))
                .padding(.bottom, SkeinWidgetTokens.space4)
            }
            .frame(width: 78)
            .background(palette.surfaceInset)

            Rectangle()
                .fill(palette.borderSubtle)
                .frame(width: 0.75)

            // Master Column (fixed width across all tabs)
            NavigationStack {
                activeTabRootView
            }
            .frame(width: masterColumnWidth)

            Rectangle()
                .fill(palette.borderSubtle)
                .frame(width: 0.75)

            // Detail Column (always visible across all tabs)
            Group {
                if let route = store.navigationPath.last {
                    NavigationStack {
                        destinationView(for: route)
                            .id(route.id)
                    }
                    .id(route.id)
                } else {
                    regularEmptyDetailPane
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(palette.background)
        }
        .tint(palette.activeControlTint)
        .background(palette.background)
    }

    @ViewBuilder
    private var regularEmptyDetailPane: some View {
        VStack(spacing: SkeinWidgetTokens.space4) {
            switch store.activeTab {
            case .sessions:
                SkeinMascotView(pose: .empty, size: 120)
                Text(skeinTr(locale, SkeinStr.sessions_empty))
                    .font(.skein(size: 15, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                if !store.snapshot.projects.isEmpty {
                    Button {
                        store.openNewDraftThread()
                    } label: {
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            Image(systemName: "plus")
                                .font(.system(size: 14, weight: .semibold))
                            Text(skeinTr(locale, SkeinStr.sidebar_new_thread))
                                .font(.skein(size: 14, weight: .semibold))
                        }
                        .foregroundStyle(palette.primaryButtonColors.foreground)
                        .padding(.horizontal, SkeinWidgetTokens.space4)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(Capsule().fill(palette.primaryButtonColors.background))
                        .contentShape(Capsule())
                    }
                    .buttonStyle(.plain)
                }

            case .settings:
                Image(systemName: "gearshape")
                    .font(.system(size: 36, weight: .light))
                    .foregroundStyle(palette.textMuted)
                Text(skeinTr(locale, SkeinStr.settings_title))
                    .font(.skein(size: 16, weight: .semibold))
                    .foregroundStyle(palette.textMuted)

            case .hosts:
                Image(systemName: "server.rack")
                    .font(.system(size: 36, weight: .light))
                    .foregroundStyle(palette.textMuted)
                Text(skeinTr(locale, SkeinStr.hosts_title))
                    .font(.skein(size: 16, weight: .semibold))
                    .foregroundStyle(palette.text)
                Text(skeinTr(locale, store.snapshot.hosts.isEmpty ? SkeinStr.hosts_empty_title : SkeinStr.hosts_trust_boundary_title))
                    .font(.skein(size: 14, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                    .multilineTextAlignment(.center)
                Button {
                    store.openQrPairing()
                } label: {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        Image(systemName: "qrcode.viewfinder")
                            .font(.system(size: 14, weight: .semibold))
                        Text(skeinTr(locale, SkeinStr.hosts_pair_action))
                            .font(.skein(size: 14, weight: .semibold))
                    }
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .frame(minWidth: 44, minHeight: 44)
                    .background(Capsule().fill(palette.primaryButtonColors.background))
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)

            case .usage:
                Image(systemName: "chart.bar")
                    .font(.system(size: 36, weight: .light))
                    .foregroundStyle(palette.textMuted)
                Text(skeinTr(locale, SkeinStr.usage_title))
                    .font(.skein(size: 16, weight: .semibold))
                    .foregroundStyle(palette.text)
                Text(skeinTr(locale, store.usageSummary == nil ? SkeinStr.usage_empty_title : SkeinStr.usage_subtitle))
                    .font(.skein(size: 14, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                    .multilineTextAlignment(.center)
            }
        }
        .padding(.horizontal, SkeinWidgetTokens.space5)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(palette.background)
    }

    // MARK: - Root Tabs & Detail Routing

    @ViewBuilder
    private var activeTabRootView: some View {
        switch store.activeTab {
        case .sessions:
            SessionsScreen()
        case .hosts:
            HostsScreen()
        case .usage:
            UsageScreen()
        case .settings:
            SettingsScreen()
        }
    }

    @ViewBuilder
    private func destinationView(for route: DetailRoute) -> some View {
        switch route {
        case .thread(let sid):
            ThreadTimelineScreen(sessionId: sid)
        case .newDraftThread:
            ThreadTimelineScreen(sessionId: nil)
        case .qrPairing:
            PairingScreen()
        case .approvals:
            ApprovalsScreen()
        case .archivedSessions:
            ArchivedSessionsScreen()
        case .settingsCategory(let cat):
            SettingsCategoryDetailScreen(category: cat)
        }
    }

    // MARK: - Floating 4-Tab Bar

    private var floatingTabBar: some View {
        HStack(spacing: SkeinWidgetTokens.space1) {
            ForEach(MainTab.allCases) { tab in
                let isSelected = store.activeTab == tab
                let badge = (tab == .sessions) ? store.totalPendingApprovalCount : 0
                Button {
                    store.activeTab = tab
                } label: {
                    ZStack(alignment: .topTrailing) {
                        VStack(spacing: 3) {
                            Image(systemName: tabSymbol(for: tab, active: isSelected))
                                .font(.system(size: 18, weight: isSelected ? .semibold : .regular))
                            Text(tabTitle(for: tab))
                                .font(.skein(size: 10.5, weight: isSelected ? .semibold : .medium))
                                .lineLimit(1)
                        }
                        .foregroundStyle(isSelected ? palette.activeControlTint : palette.textMuted)
                        .frame(maxWidth: .infinity, minHeight: 50)
                        .background(
                            Capsule()
                                .fill(isSelected ? palette.surfaceHover.opacity(palette.isDark ? 0.92 : 0.85) : Color.clear)
                        )

                        if badge > 0 {
                            badgeCountPill(badge)
                                .offset(x: -10, y: 4)
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(tabTitle(for: tab))
                .accessibilityAddTraits(isSelected ? [.isSelected] : [])
            }
        }
        .padding(.horizontal, SkeinWidgetTokens.spaceTight)
        .padding(.vertical, 5)
        .background(
            Capsule()
                .fill(palette.popoverBg.opacity(palette.isDark ? 0.94 : 0.96))
                .overlay(
                    Capsule()
                        .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
                )
        )
        .shadow(color: palette.insetFrameBg.opacity(palette.isDark ? 0.50 : 0.14), radius: 16, x: 0, y: 6)
    }

    private func badgeCountPill(_ count: Int) -> some View {
        Text(count > 99 ? "99+" : "\(count)")
            .font(.skeinMono(size: 10, weight: .bold))
            .foregroundStyle(palette.accentText)
            .padding(.horizontal, 5)
            .frame(minWidth: 18, minHeight: 18)
            .background(Capsule().fill(palette.badgeWarning))
    }

    private func tabTitle(for tab: MainTab) -> String {
        switch tab {
        case .sessions: return skeinTr(locale, SkeinStr.nav_sessions)
        case .hosts: return skeinTr(locale, SkeinStr.nav_hosts)
        case .usage: return skeinTr(locale, SkeinStr.nav_usage)
        case .settings: return skeinTr(locale, SkeinStr.nav_settings)
        }
    }

    private func tabSymbol(for tab: MainTab, active: Bool) -> String {
        switch tab {
        case .sessions: return active ? "bubble.left.and.bubble.right.fill" : "bubble.left.and.bubble.right"
        case .hosts: return "server.rack"
        case .usage: return active ? "chart.bar.fill" : "chart.bar"
        case .settings: return active ? "gearshape.fill" : "gearshape"
        }
    }

    // MARK: - Sync & App Update Banners

    private func syncProgressBanner(hostName: String, percent: Int) -> some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                ProgressView()
                    .progressViewStyle(.circular)
                    .scaleEffect(0.75)
                    .tint(palette.statusInfo)
                Text("\(hostName) · \(skeinTr(locale, SkeinStr.sync_progress_label, percent))")
                    .font(.skein(size: 12.5, weight: .medium))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)
                Spacer(minLength: 4)
                Text("\(percent)%")
                    .font(.skeinMono(size: 11.5, weight: .semibold))
                    .foregroundStyle(palette.statusInfo)
            }
            ProgressView(value: Double(percent), total: 100.0)
                .tint(palette.statusInfo)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
        .frame(maxWidth: 460)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.popoverBg)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(palette.statusInfo.opacity(0.4), lineWidth: 0.75)
                )
        )
        .shadow(color: palette.insetFrameBg.opacity(palette.isDark ? 0.35 : 0.12), radius: 8, x: 0, y: 3)
    }

    private func appUpdateBanner(release: AppUpdateRelease) -> some View {
        HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            Image(systemName: "arrow.down.circle.fill")
                .font(.system(size: 18, weight: .medium))
                .foregroundStyle(palette.accent)
            VStack(alignment: .leading, spacing: 1) {
                Text(skeinTr(locale, SkeinStr.update_banner_title))
                    .font(.skein(size: 12.5, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)
                Text(skeinTr(locale, SkeinStr.update_available_summary, release.versionName, "\(release.versionCode)", store.appUpdateCheck?.hostName ?? ""))
                    .font(.skein(size: 11.5, weight: .regular))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)
            }
            Spacer(minLength: 4)
            Button {
                store.openSettingsCategory(.about)
            } label: {
                Text(skeinTr(locale, SkeinStr.common_open))
                    .font(.skein(size: 12, weight: .semibold))
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                    .frame(minHeight: 30)
                    .background(Capsule().fill(palette.primaryButtonColors.background))
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Button {
                dismissedUpdateReleaseId = release.id
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(palette.textMuted)
                    .frame(width: 28, height: 28)
                    .background(Circle().fill(palette.surfaceHover))
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(skeinTr(locale, SkeinStr.common_dismiss))
        }
        .padding(.leading, SkeinWidgetTokens.space3)
        .padding(.trailing, SkeinWidgetTokens.space1)
        .padding(.vertical, SkeinWidgetTokens.space1)
        .frame(maxWidth: 460)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.popoverBg)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(palette.accent.opacity(0.4), lineWidth: 0.75)
                )
        )
        .shadow(color: palette.insetFrameBg.opacity(palette.isDark ? 0.35 : 0.12), radius: 8, x: 0, y: 3)
    }
}
