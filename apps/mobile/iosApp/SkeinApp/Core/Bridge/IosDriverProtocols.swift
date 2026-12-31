import Foundation

// MARK: - Native iOS Driver & Bridge Protocols

public protocol IosNativeEventSink: AnyObject, Sendable {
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

public protocol IosNativeBridgeDelegate: AnyObject, Sendable {
    var isLinked: Bool { get }
    func invoke(method: String, argsJson: String) -> String
    func registerListeners(sink: IosNativeEventSink?)
}

public protocol IosTokenStoreDriver: AnyObject, Sendable {
    func get(key: String) -> String?
    func put(key: String, value: String)
    func remove(key: String)
}

public protocol IosPushTokenSink: AnyObject, Sendable {
    func onAlertToken(tokenHex: String, environment: String, topic: String)
    func onLiveActivityToken(tokenHex: String, environment: String, topic: String)
    func onLiveActivityStartToken(tokenHex: String, environment: String, topic: String)
}

public protocol IosLiveActivityDriver: AnyObject, Sendable {
    func syncLiveActivity(payloadJson: String)
    func endLiveActivity()
    func endLiveActivityWithTerminalPayload(payloadJson: String)
    func setPushTokenSink(sink: IosPushTokenSink?)
}

public protocol IosNotificationAuthCallback: AnyObject, Sendable {
    func onResult(granted: Bool)
}

public protocol IosNotificationStatusCallback: AnyObject, Sendable {
    func onStatus(notificationsEnabled: Bool, liveActivityAuthorized: Bool)
}

public protocol IosNotificationDriver: AnyObject, Sendable {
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

public protocol IosAppearanceCallback: AnyObject, Sendable {
    func onThemeDarkChanged(isDark: Bool)
}

// MARK: - Closure Callback Adapters

public final class ClosureNotificationAuthCallback: IosNotificationAuthCallback, @unchecked Sendable {
    private let handler: @MainActor @Sendable (Bool) -> Void

    public init(_ handler: @escaping @MainActor @Sendable (Bool) -> Void) {
        self.handler = handler
    }

    public func onResult(granted: Bool) {
        let h = handler
        Task { @MainActor in
            h(granted)
        }
    }
}

public final class ClosureNotificationStatusCallback: IosNotificationStatusCallback, @unchecked Sendable {
    private let handler: @MainActor @Sendable (Bool, Bool) -> Void

    public init(_ handler: @escaping @MainActor @Sendable (Bool, Bool) -> Void) {
        self.handler = handler
    }

    public func onStatus(notificationsEnabled: Bool, liveActivityAuthorized: Bool) {
        let h = handler
        Task { @MainActor in
            h(notificationsEnabled, liveActivityAuthorized)
        }
    }
}

// MARK: - App Lifecycle & APNs Relay

/// Main-actor singleton forwarding UIApplicationDelegate APNs tokens, remote notification
/// wakeups, and deep links directly to the active `SkeinAppStore`.
/// Buffers any values arriving before the store attaches so cold-start launches never drop them.
@MainActor
public final class SkeinAppLifecycleRelay {
    public static let shared = SkeinAppLifecycleRelay()

    public struct ApnsAlertTokenPayload: Equatable, Sendable {
        public let tokenHex: String
        public let environment: String
        public let topic: String

        public init(tokenHex: String, environment: String, topic: String) {
            self.tokenHex = tokenHex
            self.environment = environment
            self.topic = topic
        }
    }

    private var alertTokenHandler: (@MainActor (ApnsAlertTokenPayload) -> Void)?
    private var liveActivityTokenHandler: (@MainActor (ApnsAlertTokenPayload) -> Void)?
    private var liveActivityStartTokenHandler: (@MainActor (ApnsAlertTokenPayload) -> Void)?
    private var networkAvailableHandler: (@MainActor () -> Void)?
    private var deepLinkHandler: (@MainActor (String) -> Void)?
    private var foregroundHandler: (@MainActor () -> Void)?
    private var backgroundHandler: (@MainActor () -> Void)?

    private var pendingAlertToken: ApnsAlertTokenPayload?
    private var pendingLiveActivityToken: ApnsAlertTokenPayload?
    private var pendingLiveActivityStartToken: ApnsAlertTokenPayload?
    private var pendingDeepLinks: [String] = []

    private init() {}

    public func attach(
        onAlertToken: @escaping @MainActor (ApnsAlertTokenPayload) -> Void,
        onLiveActivityToken: @escaping @MainActor (ApnsAlertTokenPayload) -> Void,
        onLiveActivityStartToken: @escaping @MainActor (ApnsAlertTokenPayload) -> Void,
        onNetworkAvailable: @escaping @MainActor () -> Void,
        onDeepLink: @escaping @MainActor (String) -> Void,
        onForeground: @escaping @MainActor () -> Void,
        onBackground: @escaping @MainActor () -> Void
    ) {
        self.alertTokenHandler = onAlertToken
        self.liveActivityTokenHandler = onLiveActivityToken
        self.liveActivityStartTokenHandler = onLiveActivityStartToken
        self.networkAvailableHandler = onNetworkAvailable
        self.deepLinkHandler = onDeepLink
        self.foregroundHandler = onForeground
        self.backgroundHandler = onBackground

        if let token = pendingAlertToken {
            pendingAlertToken = nil
            onAlertToken(token)
        }
        if let token = pendingLiveActivityToken {
            pendingLiveActivityToken = nil
            onLiveActivityToken(token)
        }
        if let token = pendingLiveActivityStartToken {
            pendingLiveActivityStartToken = nil
            onLiveActivityStartToken(token)
        }
        if !pendingDeepLinks.isEmpty {
            let links = pendingDeepLinks
            pendingDeepLinks.removeAll()
            for link in links {
                onDeepLink(link)
            }
        }
    }

    public func detach() {
        alertTokenHandler = nil
        liveActivityTokenHandler = nil
        liveActivityStartTokenHandler = nil
        networkAvailableHandler = nil
        deepLinkHandler = nil
        foregroundHandler = nil
        backgroundHandler = nil
    }

    public func didReceiveApnsAlertToken(tokenHex: String, environment: String, topic: String) {
        let trimmed = tokenHex.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        let payload = ApnsAlertTokenPayload(tokenHex: trimmed, environment: environment, topic: topic)
        if let handler = alertTokenHandler {
            handler(payload)
        } else {
            pendingAlertToken = payload
        }
    }

    public func didReceiveLiveActivityToken(tokenHex: String, environment: String, topic: String) {
        let payload = ApnsAlertTokenPayload(tokenHex: tokenHex, environment: environment, topic: topic)
        if let handler = liveActivityTokenHandler {
            handler(payload)
        } else {
            pendingLiveActivityToken = payload
        }
    }

    public func didReceiveLiveActivityStartToken(tokenHex: String, environment: String, topic: String) {
        let payload = ApnsAlertTokenPayload(tokenHex: tokenHex, environment: environment, topic: topic)
        if let handler = liveActivityStartTokenHandler {
            handler(payload)
        } else {
            pendingLiveActivityStartToken = payload
        }
    }

    public func didReceiveNetworkAvailable() {
        networkAvailableHandler?()
    }

    public func didReceiveDeepLink(_ rawURL: String) {
        let trimmed = rawURL.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.lowercased().hasPrefix("skein://") else { return }
        if let handler = deepLinkHandler {
            handler(trimmed)
        } else if pendingDeepLinks.last != trimmed {
            pendingDeepLinks.append(trimmed)
        }
    }

    public func didReceiveRemoteNotification(deepLink: String?, isInactiveLaunch: Bool) {
        networkAvailableHandler?()
        if isInactiveLaunch, let deepLink {
            didReceiveDeepLink(deepLink)
        }
    }

    public func didEnterForeground() {
        foregroundHandler?()
    }

    public func didEnterBackground() {
        backgroundHandler?()
    }
}
