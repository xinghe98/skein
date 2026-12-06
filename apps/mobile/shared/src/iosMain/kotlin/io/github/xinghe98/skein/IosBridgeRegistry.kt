package io.github.xinghe98.skein

/**
 * Exact KMP <-> Swift interop contract consumed by the thin iOS SwiftUI host & ActivityKit extension.
 */
interface IosNativeBridgeDelegate {
    val isLinked: Boolean
    fun invoke(method: String, argsJson: String): String
    fun registerListeners(sink: IosNativeEventSink)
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

interface IosLiveActivityDriver {
    fun syncLiveActivity(payloadJson: String)
    fun endLiveActivity()
}
