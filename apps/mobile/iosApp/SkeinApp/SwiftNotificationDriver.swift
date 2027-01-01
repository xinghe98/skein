import Foundation
#if canImport(UIKit)
import UIKit
#endif
#if canImport(UserNotifications)
import UserNotifications
#endif
#if canImport(ActivityKit)
import ActivityKit
#endif
#if canImport(Network)
import Network
#endif
#if canImport(OSLog)
import OSLog
#endif
#if canImport(SkeinShared)
import SkeinShared
#endif

// MARK: - Shared APNs Metadata Helpers

private enum ApnsEnvironmentResolver {
    static let resolvedEnvironment: String = detectFromProvisioningProfile() ?? compileTimeFallback()

    private static func compileTimeFallback() -> String {
        #if DEBUG
        return "sandbox"
        #else
        return "production"
        #endif
    }

    /// Reads `Entitlements.aps-environment` from `embedded.mobileprovision` when present
    /// (Xcode direct device installs, Ad-Hoc, Enterprise) so Release builds signed with a
    /// Development profile still report `"sandbox"` instead of mismatching APNs gateways.
    /// App Store / TestFlight builds strip `embedded.mobileprovision` and cleanly fall back
    /// to `"production"`.
    private static func detectFromProvisioningProfile() -> String? {
        guard let url = Bundle.main.url(forResource: "embedded", withExtension: "mobileprovision"),
              let rawData = try? Data(contentsOf: url),
              let startRange = rawData.range(of: Data("<plist".utf8)),
              let endRange = rawData.range(of: Data("</plist>".utf8), in: startRange.lowerBound..<rawData.endIndex) else {
            return nil
        }
        let plistData = rawData.subdata(in: startRange.lowerBound..<endRange.upperBound)
        guard let plist = try? PropertyListSerialization.propertyList(from: plistData, options: [], format: nil) as? [String: Any],
              let entitlements = plist["Entitlements"] as? [String: Any],
              let rawEnv = entitlements["aps-environment"] as? String else {
            return nil
        }
        switch rawEnv.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "development":
            return "sandbox"
        case "production":
            return "production"
        default:
            return nil
        }
    }
}

internal func currentApnsEnvironment() -> String {
    ApnsEnvironmentResolver.resolvedEnvironment
}

internal func currentBundleTopic() -> String {
    Bundle.main.bundleIdentifier ?? "io.github.xinghe98.skein"
}

internal func hexEncodeDeviceToken(_ data: Data) -> String {
    data.map { String(format: "%02x", $0) }.joined()
}

/// Sendable box for forwarding non-Sendable ObjC/KMP callback protocol instances across
/// `@Sendable` system completion handlers under Swift 5.10 strict concurrency.
private final class UncheckedSendableBox<Value>: @unchecked Sendable {
    let value: Value
    init(_ value: Value) {
        self.value = value
    }
}

private struct MobileNotificationEventPayload: Decodable, Sendable {
    let id: String
    let kind: String
    let title: String
    let body: String
    let sessionId: String
    let hostId: String
    let deepLink: String
    let badgeCount: Int
    let vibrate: Bool

    private enum CodingKeys: String, CodingKey {
        case id
        case kind
        case title
        case body
        case sessionId = "session_id"
        case hostId = "host_id"
        case deepLink = "deep_link"
        case badgeCount = "badge_count"
        case vibrate
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.id = try c.decodeIfPresent(String.self, forKey: .id) ?? UUID().uuidString
        self.kind = try c.decodeIfPresent(String.self, forKey: .kind) ?? "DONE"
        self.title = try c.decodeIfPresent(String.self, forKey: .title) ?? "Skein"
        self.body = try c.decodeIfPresent(String.self, forKey: .body) ?? ""
        self.sessionId = try c.decodeIfPresent(String.self, forKey: .sessionId) ?? ""
        self.hostId = try c.decodeIfPresent(String.self, forKey: .hostId) ?? ""
        self.deepLink = try c.decodeIfPresent(String.self, forKey: .deepLink) ?? "skein://sessions"
        self.badgeCount = try c.decodeIfPresent(Int.self, forKey: .badgeCount) ?? 0
        self.vibrate = try c.decodeIfPresent(Bool.self, forKey: .vibrate) ?? true
    }
}

// MARK: - SwiftNotificationDriver (UNUserNotificationCenter + APNs Registration)

/// Native iOS `UNUserNotificationCenter` driver implementing KMP `IosNotificationDriver`.
/// Handles local notifications, delivered notification cancellation, app icon badges,
/// authorization checks/requests, and notification tap deep-link routing.
public final class SwiftNotificationDriver: NSObject, IosNotificationDriver, @unchecked Sendable {
    private let lock = NSLock()
    private var deepLinkHandler: (@MainActor @Sendable (String) -> Void)?
    private var onlyWhenBackground: Bool = true
    private var activeSessionId: String = ""

    #if canImport(OSLog)
    private let logger = Logger(subsystem: "io.github.xinghe98.skein", category: "Notifications")
    #endif

    public convenience override init() {
        self.init(onDeepLink: nil)
    }

    public init(onDeepLink: (@MainActor @Sendable (String) -> Void)?) {
        self.deepLinkHandler = onDeepLink
        super.init()
        #if canImport(UserNotifications)
        UNUserNotificationCenter.current().delegate = self
        #endif
    }

    public func setDeepLinkHandler(_ handler: (@MainActor @Sendable (String) -> Void)?) {
        lock.lock()
        deepLinkHandler = handler
        lock.unlock()
    }

    public func postNotification(eventJson: String) {
        guard let data = eventJson.data(using: .utf8) else {
            logWarning("Ignored local notification: event JSON is not valid UTF-8")
            return
        }
        let event: MobileNotificationEventPayload
        do {
            event = try JSONDecoder().decode(MobileNotificationEventPayload.self, from: data)
        } catch {
            logWarning("Failed to decode MobileNotificationEvent: \(error.localizedDescription)")
            return
        }

        #if canImport(UserNotifications)
        let content = UNMutableNotificationContent()
        content.title = event.title
        content.body = event.body
        content.sound = .default
        let trimmedSession = event.sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        let normalizedKind = event.kind.trimmingCharacters(in: .whitespacesAndNewlines).uppercased()
        let resolvedDeepLink = event.deepLink.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? "skein://sessions"
            : event.deepLink
        content.threadIdentifier = trimmedSession.isEmpty
            ? "skein-\(normalizedKind.lowercased())"
            : trimmedSession
        content.userInfo = [
            "deep_link": resolvedDeepLink,
            "session_id": trimmedSession,
            "host_id": event.hostId,
            "kind": normalizedKind
        ]
        if event.badgeCount > 0 {
            content.badge = NSNumber(value: event.badgeCount)
        }
        switch normalizedKind {
        case "APPROVAL", "INPUT", "ERROR", "PEER_ALERT", "SECURITY_ALERT":
            content.interruptionLevel = .timeSensitive
        default:
            content.interruptionLevel = .active
        }

        let identifier = event.id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? UUID().uuidString
            : event.id
        let request = UNNotificationRequest(
            identifier: identifier,
            content: content,
            trigger: nil
        )
        UNUserNotificationCenter.current().add(request) { [weak self] error in
            if let error {
                self?.logWarning("Failed to schedule local notification: \(error.localizedDescription)")
            }
        }
        #endif
    }

    public func cancelForSession(sessionId: String) {
        let trimmed = sessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }

        #if canImport(UserNotifications)
        UNUserNotificationCenter.current().getDeliveredNotifications { notifications in
            let ids = notifications.compactMap { notification -> String? in
                let userInfo = notification.request.content.userInfo
                let sid = (userInfo["session_id"] as? String)?
                    .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                return sid == trimmed ? notification.request.identifier : nil
            }
            if !ids.isEmpty {
                UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: ids)
            }
        }
        UNUserNotificationCenter.current().getPendingNotificationRequests { requests in
            let ids = requests.compactMap { request -> String? in
                let sid = (request.content.userInfo["session_id"] as? String)?
                    .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                return sid == trimmed ? request.identifier : nil
            }
            if !ids.isEmpty {
                UNUserNotificationCenter.current().removePendingNotificationRequests(withIdentifiers: ids)
            }
        }
        #endif
    }

    public func cancelApprovals() {
        #if canImport(UserNotifications)
        UNUserNotificationCenter.current().getDeliveredNotifications { notifications in
            let ids = notifications.compactMap { notification -> String? in
                Self.isApprovalUserInfo(notification.request.content.userInfo)
                    ? notification.request.identifier
                    : nil
            }
            if !ids.isEmpty {
                UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: ids)
            }
        }
        UNUserNotificationCenter.current().getPendingNotificationRequests { requests in
            let ids = requests.compactMap { request -> String? in
                Self.isApprovalUserInfo(request.content.userInfo)
                    ? request.identifier
                    : nil
            }
            if !ids.isEmpty {
                UNUserNotificationCenter.current().removePendingNotificationRequests(withIdentifiers: ids)
            }
        }
        #endif
    }

    public func updateBadgeCount(count: Int32) {
        let clamped = max(0, Int(count))
        #if canImport(UserNotifications)
        if #available(iOS 16.0, *) {
            UNUserNotificationCenter.current().setBadgeCount(clamped) { [weak self] error in
                if let error {
                    self?.logWarning("Failed to update badge count: \(error.localizedDescription)")
                }
            }
            return
        }
        #endif
        #if canImport(UIKit)
        Task { @MainActor in
            UIApplication.shared.applicationIconBadgeNumber = clamped
        }
        #endif
    }

    public func clearAll() {
        #if canImport(UserNotifications)
        UNUserNotificationCenter.current().removeAllDeliveredNotifications()
        UNUserNotificationCenter.current().removeAllPendingNotificationRequests()
        #endif
        updateBadgeCount(count: 0)
    }

    public func requestAuthorization(callback: IosNotificationAuthCallback) {
        let callbackBox = UncheckedSendableBox(callback)
        #if canImport(UserNotifications)
        UNUserNotificationCenter.current().getNotificationSettings { [weak self] settings in
            if settings.authorizationStatus == .denied {
                Task { @MainActor in
                    Self.openAppSettingsOnMain()
                    callbackBox.value.onResult(granted: false)
                }
                return
            }
            UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { granted, error in
                if let error {
                    self?.logWarning("Notification authorization request failed: \(error.localizedDescription)")
                }
                Task { @MainActor in
                    if granted {
                        #if canImport(UIKit)
                        UIApplication.shared.registerForRemoteNotifications()
                        #endif
                    }
                    callbackBox.value.onResult(granted: granted)
                }
            }
        }
        #else
        Task { @MainActor in
            callbackBox.value.onResult(granted: false)
        }
        #endif
    }

    public func requestAuthorizationIfNotDetermined(callback: IosNotificationAuthCallback) {
        let callbackBox = UncheckedSendableBox(callback)
        #if canImport(UserNotifications)
        UNUserNotificationCenter.current().getNotificationSettings { [weak self] settings in
            switch settings.authorizationStatus {
            case .authorized, .provisional, .ephemeral:
                Task { @MainActor in
                    #if canImport(UIKit)
                    UIApplication.shared.registerForRemoteNotifications()
                    #endif
                    callbackBox.value.onResult(granted: true)
                }
            case .notDetermined:
                UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { granted, error in
                    if let error {
                        self?.logWarning("Notification authorization request failed: \(error.localizedDescription)")
                    }
                    Task { @MainActor in
                        if granted {
                            #if canImport(UIKit)
                            UIApplication.shared.registerForRemoteNotifications()
                            #endif
                        }
                        callbackBox.value.onResult(granted: granted)
                    }
                }
            default:
                Task { @MainActor in
                    callbackBox.value.onResult(granted: false)
                }
            }
        }
        #else
        Task { @MainActor in
            callbackBox.value.onResult(granted: false)
        }
        #endif
    }

    public func updateForegroundPolicy(onlyWhenBackground: Bool, activeSessionId: String) {
        let trimmedSessionId = activeSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        lock.lock()
        self.onlyWhenBackground = onlyWhenBackground
        self.activeSessionId = trimmedSessionId
        lock.unlock()
    }

    public func queryAuthorizationStatus(callback: IosNotificationStatusCallback) {
        let callbackBox = UncheckedSendableBox(callback)
        let liveActivityAuthorized = Self.isLiveActivityAuthorized()
        #if canImport(UserNotifications)
        UNUserNotificationCenter.current().getNotificationSettings { settings in
            let notificationsEnabled: Bool
            switch settings.authorizationStatus {
            case .authorized, .provisional, .ephemeral:
                notificationsEnabled = true
            default:
                notificationsEnabled = false
            }
            Task { @MainActor in
                callbackBox.value.onStatus(
                    notificationsEnabled: notificationsEnabled,
                    liveActivityAuthorized: liveActivityAuthorized
                )
            }
        }
        #else
        Task { @MainActor in
            callbackBox.value.onStatus(
                notificationsEnabled: false,
                liveActivityAuthorized: liveActivityAuthorized
            )
        }
        #endif
    }

    public func openSystemSettings() {
        Task { @MainActor in
            Self.openAppSettingsOnMain()
        }
    }

    // MARK: - Internal Helpers

    private func currentDeepLinkHandler() -> (@MainActor @Sendable (String) -> Void)? {
        lock.lock()
        let handler = deepLinkHandler
        lock.unlock()
        return handler
    }

    private func currentForegroundPolicy() -> (onlyWhenBackground: Bool, activeSessionId: String) {
        lock.lock()
        let policy = (onlyWhenBackground, activeSessionId)
        lock.unlock()
        return policy
    }

    private func logWarning(_ message: String) {
        #if canImport(OSLog)
        logger.warning("\(message, privacy: .public)")
        #endif
    }

    private static func isApprovalUserInfo(_ userInfo: [AnyHashable: Any]) -> Bool {
        if let kind = userInfo["kind"] as? String,
           kind.trimmingCharacters(in: .whitespacesAndNewlines).uppercased() == "APPROVAL" {
            return true
        }
        if let skeinEvent = userInfo["skein_event"] as? String,
           skeinEvent.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "approval" {
            return true
        }
        return false
    }

    internal static func resolveDeepLink(from userInfo: [AnyHashable: Any]) -> String {
        if let rawLink = userInfo["deep_link"] as? String {
            let trimmed = rawLink.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.lowercased().hasPrefix("skein://") {
                return trimmed
            }
        }
        let kind = (userInfo["skein_event"] as? String ?? userInfo["kind"] as? String ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        if kind == "approval" {
            return "skein://approvals"
        }
        if let sid = userInfo["session_id"] as? String {
            let trimmed = sid.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty {
                let encoded = trimmed.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed) ?? trimmed
                return "skein://session/\(encoded)"
            }
        }
        return "skein://sessions"
    }

    private static func isLiveActivityAuthorized() -> Bool {
        #if canImport(ActivityKit)
        if #available(iOS 16.2, *) {
            return ActivityAuthorizationInfo().areActivitiesEnabled
        }
        #endif
        return false
    }

    @MainActor
    private static func openAppSettingsOnMain() {
        #if canImport(UIKit)
        guard let url = URL(string: UIApplication.openSettingsURLString) else { return }
        UIApplication.shared.open(url, options: [:], completionHandler: nil)
        #endif
    }
}

#if canImport(UserNotifications)
extension SwiftNotificationDriver: UNUserNotificationCenterDelegate {
    public func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification,
        withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
    ) {
        if notification.request.trigger is UNPushNotificationTrigger {
            let policy = currentForegroundPolicy()
            let incomingSessionId = (notification.request.content.userInfo["session_id"] as? String)?
                .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            if policy.onlyWhenBackground || (!policy.activeSessionId.isEmpty && incomingSessionId == policy.activeSessionId) {
                completionHandler([])
                return
            }
        }
        completionHandler([.banner, .list, .sound, .badge])
    }

    public func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        didReceive response: UNNotificationResponse,
        withCompletionHandler completionHandler: @escaping () -> Void
    ) {
        let deepLink = Self.resolveDeepLink(from: response.notification.request.content.userInfo)
        let handler = currentDeepLinkHandler()
        if let handler {
            Task { @MainActor in
                handler(deepLink)
            }
        } else {
            #if canImport(SkeinShared)
            MainViewControllerKt.handleSkeinDeepLink(url: deepLink)
            #endif
        }
        completionHandler()
    }
}
#endif

// MARK: - SkeinNetworkMonitor (NWPathMonitor)

/// Monitors iOS network interface transitions and connectivity recovery via `NWPathMonitor`,
/// debouncing rapid path flips and skipping the initial cold-start `.satisfied` callback.
public final class SkeinNetworkMonitor: @unchecked Sendable {
    private static let debounceIntervalSeconds: TimeInterval = 0.35

    private let queue = DispatchQueue(
        label: "io.github.xinghe98.skein.network.monitor",
        qos: .utility
    )
    private let onNetworkAvailable: @Sendable () -> Void

    #if canImport(Network)
    private var monitor: NWPathMonitor?
    private var hasObservedInitialPath = false
    private var lastStatus: NWPath.Status = .unsatisfied
    private var lastInterfaceSignature: String = ""
    private var pendingDispatchItem: DispatchWorkItem?
    #endif

    public init(onNetworkAvailable: @escaping @Sendable () -> Void) {
        self.onNetworkAvailable = onNetworkAvailable
    }

    public func start() {
        #if canImport(Network)
        queue.async { [weak self] in
            guard let self, self.monitor == nil else { return }
            let pathMonitor = NWPathMonitor()
            pathMonitor.pathUpdateHandler = { [weak self] path in
                self?.handlePathUpdate(path)
            }
            self.monitor = pathMonitor
            pathMonitor.start(queue: self.queue)
        }
        #endif
    }

    public func stop() {
        #if canImport(Network)
        queue.async { [weak self] in
            guard let self else { return }
            self.pendingDispatchItem?.cancel()
            self.pendingDispatchItem = nil
            self.monitor?.cancel()
            self.monitor = nil
            self.hasObservedInitialPath = false
            self.lastStatus = .unsatisfied
            self.lastInterfaceSignature = ""
        }
        #endif
    }

    deinit {
        #if canImport(Network)
        pendingDispatchItem?.cancel()
        monitor?.cancel()
        #endif
    }

    #if canImport(Network)
    private func handlePathUpdate(_ path: NWPath) {
        let status = path.status
        let interfaceSignature = Self.interfaceSignature(for: path)

        if !hasObservedInitialPath {
            hasObservedInitialPath = true
            lastStatus = status
            lastInterfaceSignature = interfaceSignature
            return
        }

        let recoveredFromOffline = lastStatus != .satisfied && status == .satisfied
        let interfaceChangedWhileOnline = status == .satisfied && interfaceSignature != lastInterfaceSignature
        lastStatus = status
        lastInterfaceSignature = interfaceSignature

        guard recoveredFromOffline || interfaceChangedWhileOnline else {
            return
        }

        pendingDispatchItem?.cancel()
        let callback = onNetworkAvailable
        let workItem = DispatchWorkItem {
            callback()
        }
        pendingDispatchItem = workItem
        queue.asyncAfter(deadline: .now() + Self.debounceIntervalSeconds, execute: workItem)
    }

    private static func interfaceTypeTag(_ type: NWInterface.InterfaceType) -> String {
        switch type {
        case .wifi: return "wifi"
        case .cellular: return "cellular"
        case .wiredEthernet: return "ethernet"
        case .loopback: return "loopback"
        case .other: return "other"
        @unknown default: return "unknown"
        }
    }

    private static func interfaceSignature(for path: NWPath) -> String {
        var tags: [String] = []
        if path.usesInterfaceType(.wifi) { tags.append("wifi") }
        if path.usesInterfaceType(.cellular) { tags.append("cellular") }
        if path.usesInterfaceType(.wiredEthernet) { tags.append("ethernet") }
        if path.usesInterfaceType(.loopback) { tags.append("loopback") }
        if path.usesInterfaceType(.other) { tags.append("other") }
        // Keep `availableInterfaces` so split-tunnel `utun*` stays visible. Drop only
        // AirDrop / wireless-direct names (`awdl*`, `llw*`), which flap without a path change.
        let activeInterfaces = path.availableInterfaces
            .filter { !$0.name.hasPrefix("awdl") && !$0.name.hasPrefix("llw") }
            .map { iface in "iface:\(interfaceTypeTag(iface.type)):\(iface.name)" }
            .sorted()
        tags.append(contentsOf: activeInterfaces)
        return tags.joined(separator: ",")
    }
    #endif
}

// MARK: - SkeinAppDelegate (APNs Registration & Remote Notification Wakeup)

#if canImport(UIKit)
@MainActor
public final class SkeinAppDelegate: NSObject, UIApplicationDelegate {
    #if canImport(OSLog)
    private let logger = Logger(subsystem: "io.github.xinghe98.skein", category: "APNs")
    #endif

    public func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        // Register unconditionally for APNs device token at launch (this never prompts the
        // user; notification alert permission is requested separately via UNUserNotificationCenter).
        application.registerForRemoteNotifications()
        return true
    }

    public func application(
        _ application: UIApplication,
        didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data
    ) {
        let tokenHex = hexEncodeDeviceToken(deviceToken)
        guard !tokenHex.isEmpty else { return }
        let environment = currentApnsEnvironment()
        let topic = currentBundleTopic()
        #if canImport(SkeinShared)
        MainViewControllerKt.updateSkeinApnsAlertToken(
            tokenHex: tokenHex,
            environment: environment,
            topic: topic
        )
        #endif
    }

    public func application(
        _ application: UIApplication,
        didFailToRegisterForRemoteNotificationsWithError error: Error
    ) {
        #if canImport(OSLog)
        logger.warning("APNs remote notification registration failed: \(error.localizedDescription, privacy: .public)")
        #endif
    }

    public func application(
        _ application: UIApplication,
        didReceiveRemoteNotification userInfo: [AnyHashable: Any],
        fetchCompletionHandler completionHandler: @escaping (UIBackgroundFetchResult) -> Void
    ) {
        let deepLink = SwiftNotificationDriver.resolveDeepLink(from: userInfo)
        #if canImport(SkeinShared)
        var producedNewData = false
        if Self.shouldWakeForRemoteNotification(userInfo) {
            MainViewControllerKt.notifySkeinNetworkAvailable()
            producedNewData = true
        }
        if application.applicationState == .inactive,
           deepLink.lowercased().hasPrefix("skein://") {
            MainViewControllerKt.handleSkeinDeepLink(url: deepLink)
            producedNewData = true
        }
        completionHandler(producedNewData ? .newData : .noData)
        #else
        completionHandler(.noData)
        #endif
    }

    /// Silent pushes and connectivity/control payloads may resume sockets. Alert-only
    /// deliveries must not, or iOS will rate-limit background wakes.
    private static func shouldWakeForRemoteNotification(_ userInfo: [AnyHashable: Any]) -> Bool {
        if let aps = userInfo["aps"] as? [AnyHashable: Any],
           isTruthyFlag(aps["content-available"]) {
            return true
        }
        let kind = ((userInfo["kind"] as? String) ?? (userInfo["type"] as? String) ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
        return kind == "connectivity" || kind == "control"
    }

    private static func isTruthyFlag(_ value: Any?) -> Bool {
        switch value {
        case let number as NSNumber:
            return number.intValue != 0
        case let number as Int:
            return number != 0
        case let text as String:
            let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
            return !trimmed.isEmpty && trimmed != "0"
        default:
            return false
        }
    }
}
#endif
