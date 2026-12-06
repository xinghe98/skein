package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.protocol.LiveActivityPayload
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * Android Live Updates / notification status observer stub.
 * Keeps live session state observable for Android host notification surfaces without
 * requiring notification runtime permissions during unit tests.
 */
class AndroidLiveActivityBridge : LiveActivityBridge {
    private val _currentPayload = MutableStateFlow<LiveActivityPayload?>(null)
    val currentPayload: StateFlow<LiveActivityPayload?> = _currentPayload.asStateFlow()

    override fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String) {
        if (!snapshot.active) {
            _currentPayload.value = null
            return
        }
        _currentPayload.value = LiveActivityPayload(
            snapshot = snapshot,
            themeId = themeId,
            locale = locale,
        )
    }

    override fun end() {
        _currentPayload.value = null
    }
}
