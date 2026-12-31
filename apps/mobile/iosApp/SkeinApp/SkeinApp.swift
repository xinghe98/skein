import SwiftUI
#if canImport(UIKit)
import UIKit
#endif
#if canImport(UserNotifications)
import UserNotifications
#endif

// MARK: - iOS Pure SwiftUI App Entrypoint

@main
public struct SkeinApp: App {
    #if canImport(UIKit)
    @UIApplicationDelegateAdaptor(SkeinAppDelegate.self) private var appDelegate
    #endif

    @StateObject private var store = SkeinAppStore()
    @Environment(\.scenePhase) private var scenePhase
    @State private var wasBackgrounded: Bool = false
    private let networkMonitor: SkeinNetworkMonitor

    public init() {
        #if canImport(UserNotifications)
        UNUserNotificationCenter.current().delegate = SwiftNotificationDriver.shared
        #endif
        let monitor = SkeinNetworkMonitor {
            Task { @MainActor in
                SkeinAppLifecycleRelay.shared.didReceiveNetworkAvailable()
            }
        }
        monitor.start()
        self.networkMonitor = monitor
    }

    public var body: some Scene {
        WindowGroup {
            SkeinRootView()
                .environmentObject(store)
                .environment(\.skeinPalette, store.palette)
                .environment(\.skeinLocale, store.effectiveLocaleTag)
                .preferredColorScheme(store.palette.isDark ? .dark : .light)
                .onAppear {
                    store.bootstrap()
                }
                .onOpenURL { url in
                    guard url.scheme?.lowercased() == "skein" else { return }
                    store.handleDeepLink(url.absoluteString)
                }
                .onChange(of: scenePhase) { newPhase in
                    switch newPhase {
                    case .background:
                        wasBackgrounded = true
                        store.handleAppBackground()
                    case .active:
                        if wasBackgrounded {
                            wasBackgrounded = false
                            store.handleAppForeground()
                        }
                    default:
                        break
                    }
                }
                #if canImport(UIKit)
                .onReceive(NotificationCenter.default.publisher(for: UIApplication.protectedDataDidBecomeAvailableNotification)) { _ in
                    wasBackgrounded = false
                    store.handleAppForeground()
                }
                #endif
        }
    }
}
