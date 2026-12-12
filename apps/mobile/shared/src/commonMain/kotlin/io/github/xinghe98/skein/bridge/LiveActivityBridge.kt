package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto

/**
 * Cross-platform Live Activity / Live Updates sink:
 * - iOS forwards serialized [io.github.xinghe98.skein.protocol.LiveActivityPayload] JSON
 *   to Swift ActivityKit Dynamic Island via `IosLiveActivityDriver`.
 * - Android tracks live status updates for ongoing notification / Live Updates integration.
 */
interface LiveActivityBridge {
    fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String)
    fun end()
    fun end(terminalSnapshot: LiveActivitySnapshotDto, themeId: String, locale: String) = end()
    fun setEnabled(enabled: Boolean) {
        if (!enabled) end()
    }
    fun setAppInForeground(inForeground: Boolean) = Unit
}

object NoOpLiveActivityBridge : LiveActivityBridge {
    override fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String) = Unit
    override fun end() = Unit
}
