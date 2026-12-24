package io.github.xinghe98.skein.bridge

/**
 * Cross-platform background connection keepalive snapshot synced from [io.github.xinghe98.skein.state.SkeinAppViewModel].
 *
 * On Android, drives the silent `remoteMessaging` Foreground Service (`SkeinConnectionKeepAliveService`)
 * so Android 14-16 Cached App Freezer and OEM power managers do not freeze the process or tear down
 * the Go WSS/Relay socket during screen-off between active agent turns, keeping notifications deliverable.
 * On iOS, this is a no-op because APNs wakes the device directly.
 */
data class BackgroundKeepAliveState(
    val enabled: Boolean = false,
    val liveHostCount: Int = 0,
    val totalHostCount: Int = 0,
    val reconnecting: Boolean = false,
    val liveActivityActive: Boolean = false,
    val locale: String = "en-US",
)

interface BackgroundKeepAliveBridge {
    fun sync(state: BackgroundKeepAliveState) = Unit
    fun setAppInForeground(inForeground: Boolean) = Unit
    fun stop() = Unit
}

object NoOpBackgroundKeepAliveBridge : BackgroundKeepAliveBridge
