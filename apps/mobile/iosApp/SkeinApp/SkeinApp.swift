import Combine
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif
#if canImport(SkeinShared)
import SkeinShared
#endif

// MARK: - Standalone Fallback KMP Interop Protocols (when SkeinShared.xcframework is absent)

#if !canImport(SkeinShared)
public protocol IosNativeEventSink: AnyObject {
    func onConnectionState(hostId: String, mode: String, connected: Bool, errCode: String)
    func onEventJSON(hostId: String, seq: Int64, eventJson: String)
    func onPhaseEventJSON(hostId: String, phase: String, payloadJson: String)
    func onTokenExpired(hostId: String, reason: String)
    func onTokenRotated(hostId: String, newToken: String)
    func onSyncProgress(hostId: String, replayed: Int64, target: Int64, done: Bool)
    func onSnapshotJSON(snapshotJson: String)
    func onPTYOutput(ptyId: String, dataBase64: String)
    func onPTYClosed(ptyId: String, errMsg: String)
}

public protocol IosNativeBridgeDelegate: AnyObject {
    var isLinked: Bool { get }
    func invoke(method: String, argsJson: String) -> String
    func registerListeners(sink: IosNativeEventSink?)
}

public protocol IosTokenStoreDriver: AnyObject {
    func get(key: String) -> String?
    func put(key: String, value: String)
    func remove(key: String)
}

public protocol IosPushTokenSink: AnyObject {
    func onAlertToken(tokenHex: String, environment: String, topic: String)
    func onLiveActivityToken(tokenHex: String, environment: String, topic: String)
    func onLiveActivityStartToken(tokenHex: String, environment: String, topic: String)
}

public protocol IosLiveActivityDriver: AnyObject {
    func syncLiveActivity(payloadJson: String)
    func endLiveActivity()
    func endLiveActivityWithTerminalPayload(payloadJson: String)
    func setPushTokenSink(sink: IosPushTokenSink?)
}

public protocol IosNotificationAuthCallback: AnyObject {
    func onResult(granted: Bool)
}

public protocol IosNotificationStatusCallback: AnyObject {
    func onStatus(notificationsEnabled: Bool, liveActivityAuthorized: Bool)
}

public protocol IosNotificationDriver: AnyObject {
    func postNotification(eventJson: String)
    func cancelForSession(sessionId: String)
    func cancelApprovals()
    func updateBadgeCount(count: Int32)
    func clearAll()
    func requestAuthorization(callback: IosNotificationAuthCallback)
    func requestAuthorizationIfNotDetermined(callback: IosNotificationAuthCallback)
    func queryAuthorizationStatus(callback: IosNotificationStatusCallback)
    func openSystemSettings()
    func updateForegroundPolicy(onlyWhenBackground: Bool, activeSessionId: String)
}

public protocol IosAppearanceCallback: AnyObject {
    func onThemeDarkChanged(isDark: Bool)
}

public protocol IosNativeTabBarActionSink: AnyObject {
    func onSelectTab(index: Int32)
    func onFootprintChanged(footprintAboveSafeAreaDp: Float)
}

public protocol IosNativeTabBarDriver: AnyObject {
    var isSupported: Bool { get }
    func setActionSink(sink: IosNativeTabBarActionSink?)
    func syncState(
        visible: Bool,
        selectedIndex: Int32,
        sessionsTitle: String,
        hostsTitle: String,
        usageTitle: String,
        settingsTitle: String,
        sessionsBadgeCount: Int32,
        isDark: Bool,
        focusedInkArgb: Int64,
        badgeColorArgb: Int64,
        reducedMotion: Bool
    )
}
#endif

// MARK: - Theme Appearance Bridge (Status Bar Synchronization)

private final class SwiftAppearanceBridge: NSObject, IosAppearanceCallback, @unchecked Sendable {
    private let lock = NSLock()
    private var latestIsDark: Bool?
    let darkThemeSubject = CurrentValueSubject<Bool?, Never>(nil)

    func onThemeDarkChanged(isDark: Bool) {
        lock.lock()
        latestIsDark = isDark
        lock.unlock()

        Task { @MainActor [weak self] in
            guard let self, let current = self.currentLatestIsDark() else { return }
            if self.darkThemeSubject.value != current {
                self.darkThemeSubject.send(current)
            }
        }
    }

    private func currentLatestIsDark() -> Bool? {
        lock.lock()
        let current = latestIsDark
        lock.unlock()
        return current
    }
}

// MARK: - iOS App Entrypoint

@main
public struct SkeinApp: App {
    #if canImport(UIKit)
    @UIApplicationDelegateAdaptor(SkeinAppDelegate.self) private var appDelegate
    #endif

    private let bridge: GomobileSwiftBridge
    private let tokenStore: KeychainTokenStore
    private let notificationDriver: SwiftNotificationDriver
    private let liveActivityDriver: SwiftLiveActivityDriver
    private let networkMonitor: SkeinNetworkMonitor
    private let appearanceBridge: SwiftAppearanceBridge
    private let nativeTabBarDriver: SwiftNativeTabBarDriver

    @Environment(\.scenePhase) private var scenePhase
    @State private var preferredColorScheme: ColorScheme?
    #if !(canImport(SkeinShared) && canImport(UIKit))
    @State private var latestDeepLink: String?
    #endif
    @State private var wasBackgrounded: Bool = false
    @State private var lastForegroundNotifyAt: Date = .distantPast

    public init() {
        self.bridge = GomobileSwiftBridge()
        self.tokenStore = KeychainTokenStore()
        self.appearanceBridge = SwiftAppearanceBridge()
        self.nativeTabBarDriver = SwiftNativeTabBarDriver()
        self.notificationDriver = SwiftNotificationDriver { rawURL in
            #if canImport(SkeinShared)
            MainViewControllerKt.handleSkeinDeepLink(url: rawURL)
            #endif
        }
        self.liveActivityDriver = SwiftLiveActivityDriver(
            onLiveActivityToken: { tokenHex, environment, topic in
                #if canImport(SkeinShared)
                MainViewControllerKt.updateSkeinLiveActivityToken(
                    tokenHex: tokenHex,
                    environment: environment,
                    topic: topic
                )
                #endif
            },
            onLiveActivityStartToken: { tokenHex, environment, topic in
                #if canImport(SkeinShared)
                MainViewControllerKt.updateSkeinLiveActivityStartToken(
                    tokenHex: tokenHex,
                    environment: environment,
                    topic: topic
                )
                #endif
            }
        )
        let monitor = SkeinNetworkMonitor {
            #if canImport(SkeinShared)
            MainViewControllerKt.notifySkeinNetworkAvailable()
            #endif
        }
        monitor.start()
        self.networkMonitor = monitor
    }

    @MainActor
    @ViewBuilder
    private var rootContentView: some View {
        #if canImport(SkeinShared) && canImport(UIKit)
        ComposeRootView(
            bridge: bridge,
            tokenStore: tokenStore,
            liveActivityDriver: liveActivityDriver,
            notificationDriver: notificationDriver,
            appearanceCallback: appearanceBridge,
            nativeTabBarDriver: nativeTabBarDriver
        )
        #else
        ComposeRootView(
            bridge: bridge,
            tokenStore: tokenStore,
            liveActivityDriver: liveActivityDriver,
            notificationDriver: notificationDriver,
            deepLink: latestDeepLink
        )
        #endif
    }

    public var body: some Scene {
        WindowGroup {
            rootContentView
                .ignoresSafeArea()
                .preferredColorScheme(preferredColorScheme)
                .onReceive(appearanceBridge.darkThemeSubject) { isDark in
                    guard let isDark else { return }
                    let target: ColorScheme = isDark ? .dark : .light
                    if preferredColorScheme != target {
                        preferredColorScheme = target
                    }
                }
                .onOpenURL { url in
                    handleIncomingURL(url)
                }
                .onChange(of: scenePhase) { newPhase in
                    switch newPhase {
                    case .background:
                        wasBackgrounded = true
                        #if canImport(SkeinShared)
                        MainViewControllerKt.notifySkeinAppBackground()
                        #endif
                    case .active:
                        if wasBackgrounded {
                            wasBackgrounded = false
                            notifyForegroundIfNeeded()
                        }
                    default:
                        break
                    }
                }
                #if canImport(UIKit)
                .onReceive(NotificationCenter.default.publisher(for: UIApplication.protectedDataDidBecomeAvailableNotification)) { _ in
                    // Screen unlocked after lock/screen-off: wake sockets even if scenePhase
                    // transitioned through .inactive without hitting .background.
                    // Coalesce with the .active transition so one unlock emits one foreground.
                    wasBackgrounded = false
                    notifyForegroundIfNeeded()
                }
                #endif
        }
    }

    /// `scenePhase == .active` and protected-data unlock often fire together. One unlock
    /// must produce a single `notifySkeinAppForeground` within this window.
    private func notifyForegroundIfNeeded() {
        let now = Date()
        if now.timeIntervalSince(lastForegroundNotifyAt) < 0.5 {
            return
        }
        lastForegroundNotifyAt = now
        #if canImport(SkeinShared)
        MainViewControllerKt.notifySkeinAppForeground()
        #endif
    }

    private func handleIncomingURL(_ url: URL) {
        guard url.scheme?.lowercased() == "skein" else {
            return
        }
        let rawURL = url.absoluteString
        #if canImport(SkeinShared)
        MainViewControllerKt.handleSkeinDeepLink(url: rawURL)
        #endif
        #if !(canImport(SkeinShared) && canImport(UIKit))
        latestDeepLink = rawURL
        #endif
    }
}

// MARK: - Compose Multiplatform Root Host

#if canImport(SkeinShared) && canImport(UIKit)
private struct ComposeRootView: UIViewControllerRepresentable {
    let bridge: GomobileSwiftBridge
    let tokenStore: KeychainTokenStore
    let liveActivityDriver: SwiftLiveActivityDriver
    let notificationDriver: SwiftNotificationDriver
    let appearanceCallback: IosAppearanceCallback
    let nativeTabBarDriver: SwiftNativeTabBarDriver

    func makeUIViewController(context: Context) -> UIViewController {
        let composeVC = MainViewControllerKt.SkeinRootViewController(
            bridgeDelegate: bridge,
            tokenStoreDriver: tokenStore,
            liveActivityDriver: liveActivityDriver,
            notificationDriver: notificationDriver,
            initialDeepLink: nil,
            appearanceCallback: appearanceCallback,
            nativeTabBarDriver: nativeTabBarDriver
        )
        if #available(iOS 26.0, *) {
            return SkeinLiquidTabRootViewController(
                composeViewController: composeVC,
                tabBarDriver: nativeTabBarDriver
            )
        }
        return composeVC
    }

    func updateUIViewController(_ uiViewController: UIViewController, context: Context) {}
}
#else
private struct ComposeRootView: View {
    let bridge: GomobileSwiftBridge
    let tokenStore: KeychainTokenStore
    let liveActivityDriver: SwiftLiveActivityDriver
    let notificationDriver: SwiftNotificationDriver
    let deepLink: String?

    private let palette = SkeinWidgetPalette.skeinDark

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Image(systemName: "hammer.fill")
                    .foregroundStyle(palette.accent)
                Text("skein iOS Host")
                    .font(.headline.weight(.semibold))
                    .foregroundStyle(palette.text)
            }

            Text("SkeinShared.xcframework is not linked yet. Build the KMP shared framework and Go core framework, then regenerate the Xcode project.")
                .font(.subheadline)
                .foregroundStyle(palette.textMuted)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                statusRow(
                    label: "Go Bridge (SkeinCore)",
                    value: bridge.isLinked ? "Linked" : "Not Linked",
                    accent: bridge.isLinked ? palette.badgeSuccess : palette.badgeWarning
                )
                statusRow(
                    label: "Bridge Contract Methods",
                    value: "\(GomobileSwiftBridge.supportedBridgeMethods.count)",
                    accent: palette.statusInfo
                )
                statusRow(
                    label: "Keychain Token Store",
                    value: "Ready",
                    accent: palette.badgeSuccess
                )
                statusRow(
                    label: "Notifications & APNs",
                    value: "Ready",
                    accent: palette.badgeSuccess
                )
                statusRow(
                    label: "ActivityKit Driver",
                    value: "Ready",
                    accent: palette.badgeSuccess
                )
                if let deepLink, !deepLink.isEmpty {
                    statusRow(
                        label: "Last Deep Link",
                        value: deepLink,
                        accent: palette.accent
                    )
                }
            }
            .padding(SkeinWidgetTokens.space3)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard, style: .continuous)
                    .fill(palette.surface)
            )
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard, style: .continuous)
                    .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
            )

            Text("Run in apps/mobile: ./gradlew :shared:assembleSkeinSharedReleaseXCFramework")
                .font(.system(.caption, design: .monospaced))
                .foregroundStyle(palette.textMuted)
        }
        .padding(SkeinWidgetTokens.space5)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .center)
        .background(palette.background)
    }

    private func statusRow(label: String, value: String, accent: Color) -> some View {
        HStack {
            Text(label)
                .font(.caption.weight(.medium))
                .foregroundStyle(palette.textMuted)
            Spacer()
            Text(value)
                .font(.system(.caption, design: .monospaced).weight(.semibold))
                .foregroundStyle(accent)
                .lineLimit(1)
        }
    }
}
#endif
