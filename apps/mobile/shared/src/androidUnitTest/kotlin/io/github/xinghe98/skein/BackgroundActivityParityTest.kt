package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.ActiveSubagentItem
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.buildActiveSubagentsByParent
import io.github.xinghe98.skein.protocol.hasBackgroundActivity
import io.github.xinghe98.skein.protocol.resolveActiveSubagentsForParent
import io.github.xinghe98.skein.protocol.resolveBackgroundWaitingDispatchedIds
import io.github.xinghe98.skein.protocol.rollupParentActiveSubagents
import io.github.xinghe98.skein.ui.components.formatCollabHumanTranscript
import io.github.xinghe98.skein.ui.components.isCollabBackgroundWaiting
import io.github.xinghe98.skein.ui.components.isCollabLive
import io.github.xinghe98.skein.ui.components.resolveCollabPhaseLabel
import io.github.xinghe98.skein.ui.components.shouldShowSubagentsOrBackgroundTray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class BackgroundActivityParityTest {

    @Test
    fun `decodes background activity fields on Session SessionDigest and ActiveSubagentItem`() {
        assertEquals("session.background_updated", ProtocolConstants.EVENT_SESSION_BACKGROUND_UPDATED)

        val session = ProtocolJson.decodeFromString(
            Session.serializer(),
            """{"id":"s1","status":"idle","background_subagents":2,"background_tools":1}""",
        )
        assertEquals(2, session.backgroundSubagents)
        assertEquals(1, session.backgroundTools)
        assertTrue(session.hasBackgroundActivity())

        val defaultSession = ProtocolJson.decodeFromString(
            Session.serializer(),
            """{"id":"s2","status":"idle"}""",
        )
        assertEquals(0, defaultSession.backgroundSubagents)
        assertEquals(0, defaultSession.backgroundTools)
        assertFalse(defaultSession.hasBackgroundActivity())

        assertTrue(Session(id = "s3", backgroundTools = 1).hasBackgroundActivity())
        assertTrue(Session(id = "s4", backgroundSubagents = 1).hasBackgroundActivity())

        val digest = ProtocolJson.decodeFromString(
            SessionDigest.serializer(),
            """{"session_id":"s1","background_subagents":3,"background_tools":2}""",
        )
        assertEquals(3, digest.backgroundSubagents)
        assertEquals(2, digest.backgroundTools)

        val activeItem = ProtocolJson.decodeFromString(
            ActiveSubagentItem.serializer(),
            """{"id":"item:a","title":"Worker","background_waiting":true}""",
        )
        assertTrue(activeItem.backgroundWaiting)
    }

    @Test
    fun `resolveBackgroundWaitingDispatchedIds scopes to latest turn and caps count`() {
        fun dispatchedItem(id: String, turnId: String, seq: Long, phase: String = ProtocolConstants.COLLAB_PHASE_DISPATCHED) =
            ActivityItem(
                id = id,
                turnId = turnId,
                seq = seq,
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                collab = SubagentCollab(phase = phase, displayName = id),
            )

        val items = listOf(
            dispatchedItem("old-1", "turn-1", 10L),
            dispatchedItem("new-low", "turn-2", 20L),
            dispatchedItem("new-tied-a", "turn-2", 30L),
            dispatchedItem("new-tied-b", "turn-2", 30L),
            dispatchedItem("new-reported", "turn-2", 40L, phase = ProtocolConstants.COLLAB_PHASE_REPORTED),
            ActivityItem(
                id = "tool-1",
                turnId = "turn-2",
                seq = 50L,
                category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
            ),
        )

        val session = Session(id = "p1", status = ProtocolConstants.SESSION_IDLE, backgroundSubagents = 2)
        val ids = resolveBackgroundWaitingDispatchedIds(session, items)
        assertEquals(setOf("new-tied-b", "new-tied-a"), ids)

        val capOne = resolveBackgroundWaitingDispatchedIds(session.copy(backgroundSubagents = 1), items)
        assertEquals(setOf("new-tied-b"), capOne)

        assertTrue(resolveBackgroundWaitingDispatchedIds(session.copy(backgroundSubagents = 0), items).isEmpty())
        assertTrue(resolveBackgroundWaitingDispatchedIds(session.copy(status = ProtocolConstants.SESSION_STOPPED), items).isEmpty())
        assertTrue(resolveBackgroundWaitingDispatchedIds(session.copy(status = ProtocolConstants.SESSION_ERROR), items).isEmpty())
        assertTrue(resolveBackgroundWaitingDispatchedIds(session.copy(archived = true), items).isEmpty())
    }

    @Test
    fun `resolveActiveSubagentsForParent marks background waiting sorts active first and counts rollup`() {
        val parent = Session(
            id = "parent",
            status = ProtocolConstants.SESSION_IDLE,
            backgroundSubagents = 1,
        )
        val runningChild = Session(
            id = "child-run",
            parentSessionId = "parent",
            title = "Running child",
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-18T00:59:00Z",
        )
        val approvalChild = Session(
            id = "child-appr",
            parentSessionId = "parent",
            title = "Approval child",
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            unreadApprovals = 1,
            updatedAt = "2026-12-18T00:58:00Z",
        )
        val settledChild = Session(
            id = "child-settled",
            parentSessionId = "parent",
            title = "Settled child",
            status = ProtocolConstants.SESSION_IDLE,
        )
        val parentTimeline = SessionTimeline(
            sessionId = "parent",
            activitySummary = ActivitySummary(
                subagentCount = 3,
                totalCount = 3,
                items = listOf(
                    ActivityItem(
                        id = "old-bg",
                        turnId = "t1",
                        seq = 1L,
                        category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                        title = "Old background",
                        collab = SubagentCollab(
                            phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                            displayName = "Old background",
                        ),
                    ),
                    ActivityItem(
                        id = "live-bg",
                        turnId = "t2",
                        seq = 20L,
                        category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                        title = "In-harness background",
                        collab = SubagentCollab(
                            phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                            displayName = "In-harness background",
                        ),
                    ),
                    ActivityItem(
                        id = "settled-card",
                        turnId = "t2",
                        seq = 10L,
                        category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                        title = "Settled child card",
                        collab = SubagentCollab(
                            childSessionId = "child-settled",
                            phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                            displayName = "Settled child card",
                        ),
                    ),
                ),
            ),
        )

        val resolved = resolveActiveSubagentsForParent(
            parentId = "parent",
            sessions = listOf(parent, runningChild, approvalChild, settledChild),
            timelines = mapOf("parent" to parentTimeline),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )

        assertEquals(
            listOf("sess:child-appr", "sess:child-run", "item:live-bg"),
            resolved.map { it.id },
        )
        assertFalse(resolved[0].backgroundWaiting)
        assertTrue(resolved[0].waitingApproval)
        assertFalse(resolved[1].backgroundWaiting)
        assertTrue(resolved[2].backgroundWaiting)

        val byParent = buildActiveSubagentsByParent(
            sessions = listOf(parent, runningChild, approvalChild, settledChild),
            timelines = mapOf("parent" to parentTimeline),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        val rollup = rollupParentActiveSubagents(byParent, "parent")
        assertEquals(3, rollup.count)
        assertEquals(1, rollup.backgroundCount)
        assertTrue(rollup.waitingApproval)
        assertEquals(1, rollup.approvalCount)

        // When parent itself is running, idle background-waiting fallback is disabled.
        val runningParent = parent.copy(status = ProtocolConstants.SESSION_RUNNING)
        val whileRunning = resolveActiveSubagentsForParent(
            parentId = "parent",
            sessions = listOf(runningParent, settledChild),
            timelines = mapOf("parent" to parentTimeline),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertTrue(whileRunning.none { it.backgroundWaiting })
    }

    @Test
    fun `collab phase labels transcript and tray visibility distinguish background waiting`() {
        val dispatched = ActivityItem(
            id = "bg-1",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            collab = SubagentCollab(
                phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                displayName = "Scout",
            ),
        )

        assertFalse(isCollabLive(dispatched, turnActive = false))
        assertTrue(isCollabBackgroundWaiting(dispatched, live = false, bgWaitingIds = setOf("bg-1")))
        assertFalse(isCollabBackgroundWaiting(dispatched, live = false, bgWaitingIds = emptySet()))

        assertEquals(
            "后台运行中",
            resolveCollabPhaseLabel(ProtocolConstants.COLLAB_PHASE_DISPATCHED, live = false, localeTag = "zh-CN", bgWaiting = true),
        )
        assertEquals(
            "In background",
            resolveCollabPhaseLabel(ProtocolConstants.COLLAB_PHASE_DISPATCHED, live = false, localeTag = "en-US", bgWaiting = true),
        )
        assertEquals(
            "已交接",
            resolveCollabPhaseLabel(ProtocolConstants.COLLAB_PHASE_DISPATCHED, live = false, localeTag = "zh-CN", bgWaiting = false),
        )
        assertEquals(
            "Handed off",
            resolveCollabPhaseLabel(ProtocolConstants.COLLAB_PHASE_DISPATCHED, live = false, localeTag = "en-US", bgWaiting = false),
        )

        val bgTranscript = formatCollabHumanTranscript(dispatched, "en-US", turnActive = false, fallbackOrdinal = 1, bgWaiting = true)
        assertTrue(bgTranscript.contains("Running in the background and will report back when finished"))
        val staticTranscript = formatCollabHumanTranscript(dispatched, "en-US", turnActive = false, fallbackOrdinal = 1, bgWaiting = false)
        assertFalse(staticTranscript.contains("Running in the background and will report back when finished"))

        assertTrue(
            shouldShowSubagentsOrBackgroundTray(
                activeSubagents = emptyList(),
                isRunning = false,
                isArchived = false,
                sessionStatus = ProtocolConstants.SESSION_IDLE,
                backgroundSubagents = 0,
                backgroundTools = 1,
            ),
        )
        assertFalse(
            shouldShowSubagentsOrBackgroundTray(
                activeSubagents = emptyList(),
                isRunning = true,
                isArchived = false,
                sessionStatus = ProtocolConstants.SESSION_RUNNING,
                backgroundSubagents = 1,
                backgroundTools = 1,
            ),
        )
        assertFalse(
            shouldShowSubagentsOrBackgroundTray(
                activeSubagents = emptyList(),
                isRunning = false,
                isArchived = false,
                sessionStatus = ProtocolConstants.SESSION_STOPPED,
                backgroundSubagents = 1,
                backgroundTools = 0,
            ),
        )
        assertFalse(
            shouldShowSubagentsOrBackgroundTray(
                activeSubagents = emptyList(),
                isRunning = false,
                isArchived = true,
                sessionStatus = ProtocolConstants.SESSION_IDLE,
                backgroundSubagents = 1,
                backgroundTools = 0,
            ),
        )
    }
}
