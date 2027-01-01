package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.BackgroundActivity
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.TimelineLivePhase
import io.github.xinghe98.skein.protocol.TimelineLiveStatusFallback
import io.github.xinghe98.skein.protocol.resolveActiveBackgroundToolMap
import io.github.xinghe98.skein.protocol.resolveBackgroundWaitingDispatchedIds
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class BackgroundActivitiesStructuredParityTest {
    @Test
    fun exactMultiTurnSubagentMatchAndToolMap() {
        val startedMs = 1_700_000_000_000L
        val session = Session(
            id = "sess-bg",
            status = ProtocolConstants.SESSION_IDLE,
            backgroundSubagents = 1,
            backgroundTools = 1,
            backgroundActivities = listOf(
                BackgroundActivity(
                    id = "conv-old",
                    kind = ProtocolConstants.BG_ACTIVITY_SUBAGENT,
                    title = "Researcher",
                    sourceToolId = "disp-old",
                    startedAtMs = startedMs,
                ),
                BackgroundActivity(
                    id = "cmd-1",
                    kind = ProtocolConstants.BG_ACTIVITY_COMMAND,
                    title = "publish.sh",
                    sourceToolId = "cmd-1",
                    startedAtMs = startedMs + 5_000L,
                ),
            ),
        )
        val items = listOf(
            ActivityItem(
                id = "disp-old",
                turnId = "turn-1",
                seq = 2L,
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                collab = SubagentCollab(phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED),
            ),
            ActivityItem(
                id = "disp-new",
                turnId = "turn-2",
                seq = 10L,
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                collab = SubagentCollab(phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED),
            ),
        )
        val matchedIds = resolveBackgroundWaitingDispatchedIds(session, items)
        assertEquals(setOf("disp-old"), matchedIds)
        assertFalse("disp-new" in matchedIds)
        assertTrue("cmd-1" in resolveActiveBackgroundToolMap(session))
    }

    @Test
    fun waitingBackgroundTimelineLiveStatusAndLiveActivity() {
        val startedMs = 1_700_000_000_000L
        val session = Session(
            id = "sess-cmd",
            title = "commit并push",
            status = ProtocolConstants.SESSION_IDLE,
            backgroundTools = 1,
            backgroundActivities = listOf(
                BackgroundActivity(
                    id = "cmd-1",
                    kind = ProtocolConstants.BG_ACTIVITY_COMMAND,
                    title = "publish.sh",
                    sourceToolId = "cmd-1",
                    startedAtMs = startedMs,
                ),
            ),
        )
        val liveStatus = TimelineLiveStatusFallback.resolveFromSnapshot(session = session, timeline = null)
        assertTrue(liveStatus.active)
        assertEquals(TimelineLivePhase.WAITING_BACKGROUND, liveStatus.phase)
        assertEquals(ProtocolConstants.BG_ACTIVITY_COMMAND, liveStatus.backgroundKind)
        assertEquals(startedMs, liveStatus.startedAtMs)

        val liveActivity = LocalPresenterRules.computeLiveActivityState(
            StateSnapshot(sessions = mapOf(session.id to session)),
        )
        assertTrue(liveActivity.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_WAITING_BACKGROUND, liveActivity.status)
        assertEquals(ProtocolConstants.LIVE_PHASE_WAITING_BACKGROUND, liveActivity.primaryPhase)
        assertEquals(1, liveActivity.backgroundCount)
        assertEquals(startedMs, liveActivity.backgroundStartedAtMs)
    }
}
