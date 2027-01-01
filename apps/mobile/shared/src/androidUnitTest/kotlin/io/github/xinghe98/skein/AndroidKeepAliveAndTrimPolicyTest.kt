package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.TRIM_MEMORY_RUNNING_MODERATE_LEVEL
import io.github.xinghe98.skein.bridge.TRIM_MEMORY_UI_HIDDEN_LEVEL
import io.github.xinghe98.skein.bridge.shouldApplyModerateMemoryTrim
import io.github.xinghe98.skein.bridge.shouldRefreshWakeLock
import io.github.xinghe98.skein.bridge.shouldSeverelyTrimOnLevel
import io.github.xinghe98.skein.bridge.shouldWakeNetworkForPush
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AndroidKeepAliveAndTrimPolicyTest {

    @Test
    fun `shouldSeverelyTrimOnLevel stays false for foreground pressure and true from UI hidden up`() {
        assertFalse(shouldSeverelyTrimOnLevel(TRIM_MEMORY_RUNNING_MODERATE_LEVEL))
        assertFalse(shouldSeverelyTrimOnLevel(10))
        assertFalse(shouldSeverelyTrimOnLevel(15))
        assertTrue(shouldSeverelyTrimOnLevel(TRIM_MEMORY_UI_HIDDEN_LEVEL))
        assertTrue(shouldSeverelyTrimOnLevel(40))
        assertTrue(shouldSeverelyTrimOnLevel(60))
        assertTrue(shouldSeverelyTrimOnLevel(80))
        assertTrue(shouldApplyModerateMemoryTrim(5))
        assertTrue(shouldApplyModerateMemoryTrim(10))
        assertTrue(shouldApplyModerateMemoryTrim(15))
        assertFalse(shouldApplyModerateMemoryTrim(4))
        assertFalse(shouldApplyModerateMemoryTrim(20))
        assertFalse(shouldApplyModerateMemoryTrim(80))
    }

    @Test
    fun `shouldRefreshWakeLock requires a held lock and the minimum interval`() {
        val interval = 10L * 60L * 1000L
        assertFalse(
            shouldRefreshWakeLock(
                lastAcquireElapsedMs = 0L,
                nowElapsedMs = interval,
                minIntervalMs = interval,
                isHeld = false,
            ),
        )
        assertTrue(
            shouldRefreshWakeLock(
                lastAcquireElapsedMs = 0L,
                nowElapsedMs = interval,
                minIntervalMs = interval,
                isHeld = true,
            ),
        )
        assertFalse(
            shouldRefreshWakeLock(
                lastAcquireElapsedMs = 1_000L,
                nowElapsedMs = 1_000L + interval - 1L,
                minIntervalMs = interval,
                isHeld = true,
            ),
        )
        assertTrue(
            shouldRefreshWakeLock(
                lastAcquireElapsedMs = 1_000L,
                nowElapsedMs = 1_000L + interval,
                minIntervalMs = interval,
                isHeld = true,
            ),
        )
        assertTrue(
            shouldRefreshWakeLock(
                lastAcquireElapsedMs = 1_000L,
                nowElapsedMs = 1_000L + interval + 5L,
                minIntervalMs = interval,
                isHeld = true,
            ),
        )
        assertFalse(
            shouldRefreshWakeLock(
                lastAcquireElapsedMs = 5_000L,
                nowElapsedMs = 4_000L,
                minIntervalMs = interval,
                isHeld = true,
            ),
        )
    }

    @Test
    fun `shouldWakeNetworkForPush skips when every host is live and resumes when any host is down`() {
        assertFalse(
            shouldWakeNetworkForPush(
                hasHosts = true,
                allHostsLive = true,
                anyReconnecting = false,
            ),
        )
        assertTrue(
            shouldWakeNetworkForPush(
                hasHosts = true,
                allHostsLive = false,
                anyReconnecting = false,
            ),
        )
        assertTrue(
            shouldWakeNetworkForPush(
                hasHosts = true,
                allHostsLive = true,
                anyReconnecting = true,
            ),
        )
        assertTrue(
            shouldWakeNetworkForPush(
                hasHosts = true,
                allHostsLive = false,
                anyReconnecting = true,
            ),
        )
        assertFalse(
            shouldWakeNetworkForPush(
                hasHosts = false,
                allHostsLive = false,
                anyReconnecting = false,
            ),
        )
    }
}
