package io.github.xinghe98.skein

/**
 * Exact KMP <-> Swift interop contract consumed by the thin iOS SwiftUI host & ActivityKit extension.
 */
interface IosNativeBridgeDelegate {
    val isLinked: Boolean
    fun invoke(method: String, argsJson: String): String
    fun registerListeners(sink: IosNativeEventSink?)
}

interface IosNativeEventSink {
    fun onConnectionState(hostId: String, mode: String, connected: Boolean, errCode: String)
    fun onEventJSON(hostId: String, seq: Long, eventJson: String)
    fun onPhaseEventJSON(hostId: String, phase: String, payloadJson: String)
    fun onTokenExpired(hostId: String, reason: String)
    fun onTokenRotated(hostId: String, newToken: String)
    fun onSyncProgress(hostId: String, replayed: Long, target: Long, done: Boolean)
    fun onSnapshotJSON(snapshotJson: String)
    fun onPTYOutput(ptyId: String, dataBase64: String)
    fun onPTYClosed(ptyId: String, errMsg: String)
}

interface IosTokenStoreDriver {
    fun get(key: String): String?
    fun put(key: String, value: String)
    fun remove(key: String)
}

interface IosPushTokenSink {
    fun onAlertToken(tokenHex: String, environment: String, topic: String)
    fun onLiveActivityToken(tokenHex: String, environment: String, topic: String)
    fun onLiveActivityStartToken(tokenHex: String, environment: String, topic: String)
}

interface IosLiveActivityDriver {
    fun syncLiveActivity(payloadJson: String)
    fun endLiveActivity()
    fun endLiveActivityWithTerminalPayload(payloadJson: String)
    fun setPushTokenSink(sink: IosPushTokenSink?)
}

interface IosNotificationAuthCallback {
    fun onResult(granted: Boolean)
}

interface IosNotificationStatusCallback {
    fun onStatus(notificationsEnabled: Boolean, liveActivityAuthorized: Boolean)
}

interface IosNotificationDriver {
    fun postNotification(eventJson: String)
    fun cancelForSession(sessionId: String)
    fun cancelApprovals()
    fun updateBadgeCount(count: Int)
    fun clearAll()
    fun requestAuthorization(callback: IosNotificationAuthCallback)
    fun queryAuthorizationStatus(callback: IosNotificationStatusCallback)
    fun openSystemSettings()
    fun requestAuthorizationIfNotDetermined(callback: IosNotificationAuthCallback)
    fun updateForegroundPolicy(onlyWhenBackground: Boolean, activeSessionId: String)
}

interface IosAppearanceCallback {
    fun onThemeDarkChanged(isDark: Boolean)
}

interface IosNativeTabBarActionSink {
    fun onSelectTab(index: Int)
    fun onFootprintChanged(footprintAboveSafeAreaDp: Float)
}

interface IosNativeTabBarDriver {
    val isSupported: Boolean
    fun setActionSink(sink: IosNativeTabBarActionSink?)
    fun syncState(
        visible: Boolean,
        selectedIndex: Int,
        sessionsTitle: String,
        hostsTitle: String,
        usageTitle: String,
        settingsTitle: String,
        sessionsBadgeCount: Int,
        isDark: Boolean,
        focusedInkArgb: Long,
        badgeColorArgb: Long,
        reducedMotion: Boolean,
    )
}
