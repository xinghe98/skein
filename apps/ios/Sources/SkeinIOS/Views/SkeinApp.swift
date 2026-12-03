import SwiftUI

#if !SWIFT_PACKAGE
@main
#endif
public struct SkeinApp: App {
    @State private var store = MobileClientStore()

    public init() {}

    public var body: some Scene {
        WindowGroup {
            SkeinRootView(store: store)
                .task {
                    await store.bootstrap()
                }
        }
    }
}

public enum SkeinRootTab: String, CaseIterable, Identifiable, Hashable {
    case hosts
    case sessions
    case approvals
    case settings

    public var id: String { rawValue }
}

public struct SkeinRootView: View {
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @State private var selectedTab: SkeinRootTab = .hosts
    @State private var showingQRScanner = false
    @State private var focusedApprovalID: String?
    @State private var sessionNavPath: [String] = []

    let store: MobileClientStore

    public init(store: MobileClientStore) {
        self.store = store
    }

    private var theme: SkeinPalette {
        store.selectedTheme.palette
    }

    private var lang: SkeinLanguagePreference {
        store.languagePreference
    }

    public var body: some View {
        Group {
            if horizontalSizeClass == .regular {
                iPadSplitLayout
            } else {
                iPhoneTabLayout
            }
        }
        .environment(\.skeinTheme, theme)
        .preferredColorScheme(theme.isDark ? .dark : .light)
        .tint(theme.accent)
        .sheet(isPresented: $showingQRScanner) {
            QRScannerView(store: store)
                .environment(\.skeinTheme, theme)
                .preferredColorScheme(theme.isDark ? .dark : .light)
                .tint(theme.accent)
        }
        .sheet(item: Bindable(store).activeSecurityAlert) { alert in
            SecurityBlockingSheet(
                alert: alert,
                preference: lang,
                onRepin: {
                    _ = store.dismissSecurityAlertForRepinning()
                    showingQRScanner = true
                },
                onDisconnect: {
                    Task { await store.disconnectAndDismissSecurityAlert() }
                }
            )
            .environment(\.skeinTheme, theme)
            .preferredColorScheme(theme.isDark ? .dark : .light)
            .tint(theme.accent)
            .interactiveDismissDisabled(true)
        }
    }

    private var iPhoneTabLayout: some View {
        TabView(selection: $selectedTab) {
            NavigationStack {
                HostListView(store: store) {
                    showingQRScanner = true
                }
            }
            .toolbarBackground(theme.headerBg, for: .tabBar)
            .toolbarBackground(.visible, for: .tabBar)
            .tabItem {
                Label(L10n.string(.navHosts, preference: lang), systemImage: "server.rack")
            }
            .tag(SkeinRootTab.hosts)

            NavigationStack(path: $sessionNavPath) {
                SessionDigestListView(
                    store: store,
                    selectedSessionID: Bindable(store).selectedSessionID
                )
                .navigationDestination(for: String.self) { sessionID in
                    ThreadTimelineView(
                        store: store,
                        sessionID: sessionID,
                        onOpenApprovals: { approvalID in
                            focusedApprovalID = approvalID
                            selectedTab = .approvals
                        }
                    )
                }
            }
            .toolbarBackground(theme.headerBg, for: .tabBar)
            .toolbarBackground(.visible, for: .tabBar)
            .tabItem {
                Label(L10n.string(.navSessions, preference: lang), systemImage: "bubble.left.and.bubble.right")
            }
            .tag(SkeinRootTab.sessions)

            NavigationStack {
                ApprovalSheet(store: store, focusApprovalID: focusedApprovalID)
            }
            .toolbarBackground(theme.headerBg, for: .tabBar)
            .toolbarBackground(.visible, for: .tabBar)
            .tabItem {
                Label(L10n.string(.navApprovals, preference: lang), systemImage: "checkmark.shield")
            }
            .badge(store.pendingApprovalCount)
            .tag(SkeinRootTab.approvals)

            NavigationStack {
                SettingsView(store: store)
            }
            .toolbarBackground(theme.headerBg, for: .tabBar)
            .toolbarBackground(.visible, for: .tabBar)
            .tabItem {
                Label(L10n.string(.navSettings, preference: lang), systemImage: "gearshape")
            }
            .tag(SkeinRootTab.settings)
        }
        .toolbarBackground(theme.headerBg, for: .tabBar)
        .toolbarBackground(.visible, for: .tabBar)
    }

    private var iPadSplitLayout: some View {
        NavigationSplitView {
            List(selection: Binding<SkeinRootTab?>(
                get: { selectedTab },
                set: { if let next = $0 { selectedTab = next } }
            )) {
                Section("skein") {
                    NavigationLink(value: SkeinRootTab.hosts) {
                        Label(L10n.string(.navHosts, preference: lang), systemImage: "server.rack")
                    }
                    NavigationLink(value: SkeinRootTab.sessions) {
                        Label(L10n.string(.navSessions, preference: lang), systemImage: "bubble.left.and.bubble.right")
                    }
                    NavigationLink(value: SkeinRootTab.approvals) {
                        HStack {
                            Label(L10n.string(.navApprovals, preference: lang), systemImage: "checkmark.shield")
                            Spacer()
                            if store.pendingApprovalCount > 0 {
                                Text("\(store.pendingApprovalCount)")
                                    .font(SkeinTypography.monoCaption2.weight(.bold))
                                    .monospacedDigit()
                                    .foregroundStyle(theme.accentText)
                                    .padding(.horizontal, 7)
                                    .padding(.vertical, 2)
                                    .skeinPill(fill: theme.badgeWarning, stroke: theme.badgeWarning)
                            }
                        }
                    }
                    NavigationLink(value: SkeinRootTab.settings) {
                        Label(L10n.string(.navSettings, preference: lang), systemImage: "gearshape")
                    }
                }
            }
            .scrollContentBackground(.hidden)
            .background(theme.sidebarBg)
            .navigationTitle("skein")
            .toolbarBackground(theme.headerBg, for: .navigationBar)
        } detail: {
            switch selectedTab {
            case .hosts:
                NavigationStack {
                    HostListView(store: store) {
                        showingQRScanner = true
                    }
                }

            case .sessions:
                HStack(spacing: 0) {
                    NavigationStack {
                        SessionDigestListView(
                            store: store,
                            selectedSessionID: Bindable(store).selectedSessionID,
                            onSelectSession: { sid in
                                store.selectedSessionID = sid
                            }
                        )
                    }
                    .frame(minWidth: 300, maxWidth: 360)

                    Rectangle()
                        .fill(theme.border)
                        .frame(width: theme.borderWidth)

                    NavigationStack {
                        if let sid = store.selectedSessionID ?? store.sessionDigests.first?.sessionID {
                            ThreadTimelineView(
                                store: store,
                                sessionID: sid,
                                onOpenApprovals: { approvalID in
                                    focusedApprovalID = approvalID
                                    selectedTab = .approvals
                                }
                            )
                        } else {
                            Text(L10n.string(.timelineSelectPrompt, preference: lang))
                                .font(.subheadline)
                                .foregroundStyle(theme.textMuted)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                                .background(theme.background)
                        }
                    }
                }

            case .approvals:
                NavigationStack {
                    ApprovalSheet(store: store, focusApprovalID: focusedApprovalID)
                }

            case .settings:
                NavigationStack {
                    SettingsView(store: store)
                }
            }
        }
    }
}

#Preview("skein Companion App") {
    SkeinRootView(store: MobileClientStore.demoPreview())
}
