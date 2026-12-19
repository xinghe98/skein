package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.protocol.PushPreferencesDto

enum class MobileNotificationKind {
    APPROVAL,
    INPUT,
    DONE,
    ERROR,
    PEER_ALERT,
    SECURITY_ALERT,
}

data class MobileNotificationPrefs(
    val enabled: Boolean = true,
    val onApproval: Boolean = true,
    val onInput: Boolean = true,
    val onDone: Boolean = true,
    val onError: Boolean = true,
    val onPeerAlert: Boolean = true,
    val onlyWhenBackground: Boolean = true,
    val vibrate: Boolean = true,
    val remotePushEnabled: Boolean = true,
) {
    fun isEnabledFor(kind: MobileNotificationKind): Boolean {
        if (!enabled) return false
        return when (kind) {
            MobileNotificationKind.APPROVAL -> onApproval
            MobileNotificationKind.INPUT -> onInput
            MobileNotificationKind.DONE -> onDone
            MobileNotificationKind.ERROR -> onError
            MobileNotificationKind.PEER_ALERT -> onPeerAlert
            MobileNotificationKind.SECURITY_ALERT -> true
        }
    }

    fun toPushPreferences(liveUpdatesEnabled: Boolean): PushPreferencesDto =
        PushPreferencesDto(
            enabled = enabled && remotePushEnabled,
            onApproval = onApproval,
            onInput = onInput,
            onDone = onDone,
            onError = onError,
            onPeerAlert = onPeerAlert,
            liveActivityEnabled = liveUpdatesEnabled,
        )
}

data class MobileNotificationEvent(
    val id: String,
    val kind: MobileNotificationKind,
    val title: String,
    val body: String,
    val sessionId: String = "",
    val hostId: String = "",
    val hostName: String = "",
    val projectName: String = "",
    val boundary: String = "",
    val deepLinkUri: String = "skein://sessions",
    val vibrate: Boolean = true,
    val badgeCount: Int = 0,
    val locale: String = "en-US",
)

interface NotificationBridge {
    fun notify(event: MobileNotificationEvent)
    fun cancelForSession(sessionId: String) = Unit
    fun cancelApprovals() = Unit
    fun updateBadgeCount(count: Int) = Unit
    fun clearAll() = Unit
    fun setAppInForeground(inForeground: Boolean) = Unit
    fun updateForegroundPolicy(onlyWhenBackground: Boolean, activeSessionId: String) = Unit
}

object NoOpNotificationBridge : NotificationBridge {
    override fun notify(event: MobileNotificationEvent) = Unit
}
