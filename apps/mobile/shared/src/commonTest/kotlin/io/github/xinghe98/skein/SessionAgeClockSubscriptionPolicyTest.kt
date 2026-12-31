package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.SidebarTrailingKind
import io.github.xinghe98.skein.ui.screens.shouldSessionRowSubscribeToAgeClock
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class SessionAgeClockSubscriptionPolicyTest {

    @Test
    fun waitingAndWorkingRowsSubscribeOnlyWhenTimestampPresent() {
        assertTrue(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.APPROVAL,
                waitingSinceEpochMs = 1_000L,
                workingSinceEpochMs = null,
                completedAtIso = "",
            ),
        )
        assertTrue(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.APPROVAL_QUESTION,
                waitingSinceEpochMs = 1_000L,
                workingSinceEpochMs = null,
                completedAtIso = "",
            ),
        )
        assertFalse(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.APPROVAL,
                waitingSinceEpochMs = null,
                workingSinceEpochMs = 1_000L,
                completedAtIso = "2026-01-01T00:00:00Z",
            ),
        )
        assertTrue(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.WORKING,
                waitingSinceEpochMs = null,
                workingSinceEpochMs = 2_000L,
                completedAtIso = "",
            ),
        )
        assertTrue(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.SUBAGENT_WORKING,
                waitingSinceEpochMs = null,
                workingSinceEpochMs = 2_000L,
                completedAtIso = "",
            ),
        )
        assertFalse(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.WORKING,
                waitingSinceEpochMs = 1_000L,
                workingSinceEpochMs = null,
                completedAtIso = "2026-01-01T00:00:00Z",
            ),
        )
    }

    @Test
    fun completedAgeRowsSubscribeOnlyForValidTimestamp() {
        assertTrue(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.COMPLETED_AGE,
                waitingSinceEpochMs = null,
                workingSinceEpochMs = null,
                completedAtIso = "2026-01-01T12:34:56Z",
            ),
        )
        assertFalse(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.COMPLETED_AGE,
                waitingSinceEpochMs = null,
                workingSinceEpochMs = null,
                completedAtIso = "",
            ),
        )
        assertFalse(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.COMPLETED_AGE,
                waitingSinceEpochMs = null,
                workingSinceEpochMs = null,
                completedAtIso = "0001-01-01T00:00:00Z",
            ),
        )
        assertFalse(
            shouldSessionRowSubscribeToAgeClock(
                trailingKind = SidebarTrailingKind.COMPLETED_AGE,
                waitingSinceEpochMs = null,
                workingSinceEpochMs = null,
                completedAtIso = "not-a-timestamp",
            ),
        )
    }

    @Test
    fun staticIdleTrailingKindsNeverSubscribe() {
        val staticKinds = listOf(
            SidebarTrailingKind.ERROR,
            SidebarTrailingKind.UNREAD_DONE,
            SidebarTrailingKind.SLEEPING,
            SidebarTrailingKind.NONE,
        )
        for (kind in staticKinds) {
            assertFalse(
                shouldSessionRowSubscribeToAgeClock(
                    trailingKind = kind,
                    waitingSinceEpochMs = 1_000L,
                    workingSinceEpochMs = 2_000L,
                    completedAtIso = "2026-01-01T12:34:56Z",
                ),
                message = "Expected $kind not to subscribe to LocalSessionAgeClock",
            )
        }
    }
}
