package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.SubagentRunMeta
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.computeTimelineContentFingerprint
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SteerTimelineParityTest {

    @Test
    fun `post-question and post-steer activity renders below barriers across all 4 phases in both UI and LocalPresenterRules`() {
        val sid = "sess-post-steer-activity"
        val turnId = "turn-1"

        val u1 = TimelineMessage(
            id = "u-1",
            seq = 2L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_USER,
            harness = ProtocolConstants.HARNESS_AGY,
            content = "未见修复范围",
            timestamp = "2026-12-20T09:00:01Z",
        )
        val th1 = ThoughtBlock(
            thoughtId = "th-1",
            seq = 3L,
            turnId = turnId,
            content = "Previous message omitted ask_question.",
            durationMs = 1200L,
            completed = true,
            timestamp = "2026-12-20T09:00:02Z",
        )
        val msg1 = TimelineMessage(
            id = "msg-1",
            seq = 4L,
            lastSeq = 5L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_AGY,
            content = "抱歉，上一轮漏发了选项卡片，现补上请直接点选：",
            streaming = false,
            timestamp = "2026-12-20T09:00:03Z",
            updatedAt = "2026-12-20T09:00:04Z",
        )
        val tcAsk = ToolCallState(
            toolCallId = "tc-ask",
            seq = 6L,
            turnId = turnId,
            name = "ask_question",
            kind = "other",
            status = "done",
            timestamp = "2026-12-20T09:00:05Z",
        )
        val wlAsk = WorkLogPayload(
            entryId = "tc-ask",
            turnId = turnId,
            seq = 7L,
            kind = "tool",
            title = "Run ask_question",
            status = "done",
        )
        val th2 = ThoughtBlock(
            thoughtId = "th-2",
            seq = 8L,
            turnId = turnId,
            content = "Checking tests after option 1 selected.",
            durationMs = 2500L,
            completed = true,
            timestamp = "2026-12-20T09:00:20Z",
        )
        val tcReadPre = ToolCallState(
            toolCallId = "tc-read-pre",
            seq = 9L,
            turnId = turnId,
            name = "read_file",
            kind = "read",
            status = "done",
            timestamp = "2026-12-20T09:00:22Z",
        )

        // -----------------------------------------------------------------
        // Phase 1: post-ask_question live tools must render BELOW msg-1,
        // and msg-1.activitySummary.hasActivity must be false even when
        // timeline.activitySummary is pre-populated with all turn items.
        // -----------------------------------------------------------------
        val phase1Tools = listOf(tcAsk, tcReadPre)
        val phase1WorkLogs = listOf(wlAsk)
        val phase1Summary = ActivitySummaryFallback.summarize(phase1Tools, phase1WorkLogs)
        val tlPhase1 = SessionTimeline(
            sessionId = sid,
            messages = listOf(u1, msg1),
            thoughts = listOf(th1, th2),
            toolCalls = phase1Tools,
            workLog = phase1WorkLogs,
            activitySummary = phase1Summary,
            turns = mapOf(
                turnId to TurnSummary(
                    turnId = turnId,
                    completed = false,
                    startedAt = "2026-12-20T09:00:01Z",
                    activeStreamMs = 2000L,
                    streamedTokenUnits = 6000L,
                    estimatedOutputTokens = 60L,
                    liveTokensPerSec = 30.0,
                ),
            ),
        )

        val ui1 = buildInterleavedTimelineItems(tlPhase1, ProtocolConstants.HARNESS_AGY, isSessionRunning = true)
        assertEquals(3, ui1.size)
        assertTrue(ui1[0] is TimelineDisplayItem.UserTurnItem)
        val ui1Msg1 = ui1[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("msg-1", ui1Msg1.message?.id)
        assertEquals(listOf("th-1"), ui1Msg1.thoughts.map { it.thoughtId })
        assertTrue(ui1Msg1.toolCalls.isEmpty())
        assertFalse("msg-1 must not inherit post-msg-1 canonical activitySummary", ui1Msg1.activitySummary.hasActivity)
        assertNull("msg-1 must not receive live turnMetrics", ui1Msg1.turnMetrics)

        val ui1Live = ui1[2] as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(ui1Live.isSyntheticPlaceholder)
        assertTrue(ui1Live.isStreaming)
        assertEquals(listOf("th-2"), ui1Live.thoughts.map { it.thoughtId })
        assertEquals(listOf("tc-ask", "tc-read-pre"), ui1Live.toolCalls.map { it.toolCallId })
        assertEquals(2, ui1Live.activitySummary.totalCount)
        assertTrue(ui1Live.turnMetrics?.isLive == true)

        val pres1 = LocalPresenterRules.buildInterleavedTimeline(tlPhase1, ProtocolConstants.HARNESS_AGY, isSessionRunning = true)
        assertEquals(3, pres1.size)
        assertEquals(ProtocolConstants.TIMELINE_KIND_USER, pres1[0].kind)
        assertEquals("msg-1", pres1[1].message?.id)
        assertEquals(listOf("th-1"), pres1[1].thoughts.map { it.thoughtId })
        assertTrue(pres1[1].toolCalls.isEmpty())
        assertNull(pres1[1].turnMetrics)
        assertTrue(pres1[2].isSyntheticPlaceholder)
        assertTrue(pres1[2].isStreaming)
        assertEquals(listOf("tc-ask", "tc-read-pre"), pres1[2].toolCalls.map { it.toolCallId })
        assertTrue(pres1[2].turnMetrics?.isLive == true)

        // -----------------------------------------------------------------
        // Phase 2: Steer1 arrives, followed by post-steer thinking & running command.
        // Expected: [User(0), msg-1(1), pre-steer settled(2), Steer1(3), live post-steer(4)]
        // -----------------------------------------------------------------
        val steer1 = TimelineMessage(
            id = "u-steer-1",
            seq = 10L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_USER,
            harness = ProtocolConstants.HARNESS_AGY,
            steered = true,
            content = "具体代码交给 @task，你只负责审核是否完成",
            timestamp = "2026-12-20T09:00:25Z",
        )
        val th3Live = ThoughtBlock(
            thoughtId = "th-3",
            seq = 11L,
            turnId = turnId,
            content = "Checking skeind peer roles for @task...",
            completed = false,
            timestamp = "2026-12-20T09:00:30Z",
        )
        val tcRolesLive = ToolCallState(
            toolCallId = "tc-roles",
            seq = 12L,
            turnId = turnId,
            name = "run_command",
            kind = "execute",
            status = "running",
            timestamp = "2026-12-20T09:00:32Z",
        )
        val wlRolesLive = WorkLogPayload(
            entryId = "tc-roles",
            turnId = turnId,
            seq = 13L,
            kind = "command",
            title = "skeind peer roles --json",
            status = "running",
        )
        val phase2Tools = phase1Tools + tcRolesLive
        val phase2WorkLogs = phase1WorkLogs + wlRolesLive
        val tlPhase2 = tlPhase1.copy(
            messages = listOf(u1, msg1, steer1),
            thoughts = listOf(th1, th2, th3Live),
            toolCalls = phase2Tools,
            workLog = phase2WorkLogs,
            activitySummary = ActivitySummaryFallback.summarize(phase2Tools, phase2WorkLogs),
        )

        val ui2 = buildInterleavedTimelineItems(tlPhase2, ProtocolConstants.HARNESS_AGY, isSessionRunning = true)
        assertEquals(5, ui2.size)
        val ui2Msg1 = ui2[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("msg-1", ui2Msg1.message?.id)
        assertTrue(ui2Msg1.toolCalls.isEmpty())
        assertFalse(ui2Msg1.activitySummary.hasActivity)
        assertNull(ui2Msg1.turnMetrics)

        val ui2PreSteer = ui2[2] as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(ui2PreSteer.isSyntheticPlaceholder)
        assertFalse("Pre-steer activity card must settle above Steer1", ui2PreSteer.isStreaming)
        assertEquals(listOf("tc-ask", "tc-read-pre"), ui2PreSteer.toolCalls.map { it.toolCallId })
        assertEquals(listOf("tc-ask", "tc-read-pre"), ui2PreSteer.activitySummary.items.map { it.id })
        assertEquals(0, ui2PreSteer.activitySummary.activeCount)
        assertNull(ui2PreSteer.turnMetrics)

        val ui2Steer1 = ui2[3] as TimelineDisplayItem.UserTurnItem
        assertTrue(ui2Steer1.message.steered)
        assertEquals("u-steer-1", ui2Steer1.message.id)

        val ui2PostSteer = ui2[4] as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(ui2PostSteer.isSyntheticPlaceholder)
        assertTrue(ui2PostSteer.isStreaming)
        assertEquals(listOf("th-3"), ui2PostSteer.thoughts.map { it.thoughtId })
        assertEquals(listOf("tc-roles"), ui2PostSteer.activeToolCalls.map { it.toolCallId })
        assertEquals(listOf("tc-roles"), ui2PostSteer.activitySummary.items.map { it.id })
        assertEquals(1, ui2PostSteer.activitySummary.activeCount)
        assertTrue(ui2PostSteer.turnMetrics?.isLive == true)

        val pres2 = LocalPresenterRules.buildInterleavedTimeline(tlPhase2, ProtocolConstants.HARNESS_AGY, isSessionRunning = true)
        assertEquals(5, pres2.size)
        assertEquals("msg-1", pres2[1].message?.id)
        assertTrue(pres2[1].toolCalls.isEmpty())
        assertNull(pres2[1].turnMetrics)
        assertTrue(pres2[2].isSyntheticPlaceholder)
        assertFalse(pres2[2].isStreaming)
        assertEquals(listOf("tc-ask", "tc-read-pre"), pres2[2].toolCalls.map { it.toolCallId })
        assertEquals(ProtocolConstants.TIMELINE_KIND_USER, pres2[3].kind)
        assertTrue(pres2[3].message?.steered == true)
        assertTrue(pres2[4].isSyntheticPlaceholder)
        assertTrue(pres2[4].isStreaming)
        assertEquals(listOf("th-3"), pres2[4].thoughts.map { it.thoughtId })
        assertEquals(listOf("tc-roles"), pres2[4].activeToolCalls.map { it.toolCallId })
        assertTrue(pres2[4].turnMetrics?.isLive == true)

        // -----------------------------------------------------------------
        // Phase 3: Post-steer tools settle, then Steer2 arrives while model is silent.
        // Expected: [User(0), msg-1(1), pre-steer1(2), Steer1(3), pre-steer2(4), Steer2(5), live placeholder(6)]
        // -----------------------------------------------------------------
        val th3Done = th3Live.copy(durationMs = 90_000L, completed = true)
        val tcRolesDone = tcRolesLive.copy(status = "done")
        val wlRolesDone = wlRolesLive.copy(status = "done")
        val steer2 = TimelineMessage(
            id = "u-steer-2",
            seq = 17L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_USER,
            harness = ProtocolConstants.HARNESS_AGY,
            steered = true,
            content = "怎么还没反应",
            timestamp = "2026-12-20T09:02:30Z",
        )
        val phase3Tools = phase1Tools + tcRolesDone
        val phase3WorkLogs = phase1WorkLogs + wlRolesDone
        val tlPhase3 = tlPhase2.copy(
            messages = listOf(u1, msg1, steer1, steer2),
            thoughts = listOf(th1, th2, th3Done),
            toolCalls = phase3Tools,
            workLog = phase3WorkLogs,
            activitySummary = ActivitySummaryFallback.summarize(phase3Tools, phase3WorkLogs),
        )

        val ui3 = buildInterleavedTimelineItems(tlPhase3, ProtocolConstants.HARNESS_AGY, isSessionRunning = true)
        assertEquals(7, ui3.size)
        val ui3PreSteer2 = ui3[4] as TimelineDisplayItem.AssistantTurnBlock
        assertFalse(ui3PreSteer2.isStreaming)
        assertEquals(listOf("tc-roles"), ui3PreSteer2.toolCalls.map { it.toolCallId })
        assertEquals(listOf("tc-roles"), ui3PreSteer2.activitySummary.items.map { it.id })
        assertFalse(ui3PreSteer2.turnMetrics?.isLive == true)

        val ui3Steer2 = ui3[5] as TimelineDisplayItem.UserTurnItem
        assertTrue(ui3Steer2.message.steered)
        assertEquals("怎么还没反应", ui3Steer2.message.content)

        val ui3Placeholder = ui3[6] as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(ui3Placeholder.isSyntheticPlaceholder)
        assertTrue(ui3Placeholder.isStreaming)
        assertEquals(turnId, ui3Placeholder.turnId)
        assertTrue(ui3Placeholder.turnMetrics?.isLive == true)

        val pres3 = LocalPresenterRules.buildInterleavedTimeline(tlPhase3, ProtocolConstants.HARNESS_AGY, isSessionRunning = true)
        assertEquals(7, pres3.size)
        assertFalse(pres3[4].isStreaming)
        assertEquals(listOf("tc-roles"), pres3[4].toolCalls.map { it.toolCallId })
        assertEquals("怎么还没反应", pres3[5].message?.content)
        assertTrue(pres3[6].isSyntheticPlaceholder)
        assertTrue(pres3[6].isStreaming)
        assertTrue(pres3[6].turnMetrics?.isLive == true)

        // -----------------------------------------------------------------
        // Phase 4: Agent writes prompt file, sends msg-2, spawns subagent (WorkLog.seq=20),
        // sends msg-3, completes turn.
        // Expected: [User(0), msg-1(1), pre-steer1(2), Steer1(3), pre-steer2(4), Steer2(5), msg-2(6), msg-3(7)]
        // -----------------------------------------------------------------
        val tcWritePrompt = ToolCallState(
            toolCallId = "tc-write-prompt",
            seq = 18L,
            turnId = turnId,
            name = "write_file",
            kind = "edit",
            status = "done",
            timestamp = "2026-12-20T09:02:45Z",
        )
        val msg2 = TimelineMessage(
            id = "msg-2",
            seq = 19L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_AGY,
            content = "现已并行派发 @task 子任务：",
            streaming = false,
            timestamp = "2026-12-20T09:02:50Z",
        )
        val wlSubagent = WorkLogPayload(
            entryId = "peer_spawn_sess_child_1",
            turnId = turnId,
            seq = 20L,
            kind = "subagent",
            title = "task-dewarp",
            status = "running",
            subagent = SubagentRunMeta(
                childSessionId = "sess_child_1",
                role = "task",
                harness = ProtocolConstants.HARNESS_DROID,
            ),
        )
        val msg3 = TimelineMessage(
            id = "msg-3",
            seq = 21L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_AGY,
            content = "子任务已在后台运行中。",
            streaming = false,
            timestamp = "2026-12-20T09:02:55Z",
        )
        val phase4Tools = phase3Tools + tcWritePrompt
        val phase4WorkLogs = phase3WorkLogs + wlSubagent
        val phase4Summary = ActivitySummaryFallback.summarize(phase4Tools, phase4WorkLogs)
        assertEquals(
            20L,
            phase4Summary.items.first { it.id == "peer_spawn_sess_child_1" }.seq,
        )

        val tlPhase4 = tlPhase3.copy(
            messages = listOf(u1, msg1, steer1, steer2, msg2, msg3),
            toolCalls = phase4Tools,
            workLog = phase4WorkLogs,
            activitySummary = phase4Summary,
            turns = mapOf(
                turnId to TurnSummary(
                    turnId = turnId,
                    stopReason = "end_turn",
                    durationMs = 179_000L,
                    completed = true,
                    completedSeq = 22L,
                ),
            ),
        )

        val ui4 = buildInterleavedTimelineItems(tlPhase4, ProtocolConstants.HARNESS_AGY, isSessionRunning = false)
        assertEquals(8, ui4.size)

        val ui4Msg1 = ui4[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("msg-1", ui4Msg1.message?.id)
        assertTrue(ui4Msg1.toolCalls.isEmpty())
        assertTrue(ui4Msg1.pinnedSubagents.isEmpty())
        assertFalse(ui4Msg1.activitySummary.hasActivity)

        val ui4Pre1 = ui4[2] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals(listOf("tc-ask", "tc-read-pre"), ui4Pre1.activitySummary.items.map { it.id })

        val ui4Pre2 = ui4[4] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals(listOf("tc-roles"), ui4Pre2.activitySummary.items.map { it.id })

        val ui4Msg2 = ui4[6] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("msg-2", ui4Msg2.message?.id)
        assertEquals(listOf("tc-write-prompt"), ui4Msg2.toolCalls.map { it.toolCallId })
        assertTrue(ui4Msg2.pinnedSubagents.isEmpty())
        assertEquals(listOf("tc-write-prompt"), ui4Msg2.activitySummary.items.map { it.id })

        val ui4Msg3 = ui4[7] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("msg-3", ui4Msg3.message?.id)
        assertTrue(ui4Msg3.toolCalls.isEmpty())
        assertEquals(listOf("peer_spawn_sess_child_1"), ui4Msg3.pinnedSubagents.map { it.entryId })
        assertEquals(listOf("peer_spawn_sess_child_1"), ui4Msg3.activitySummary.items.map { it.id })
        assertEquals(1, ui4Msg3.activitySummary.subagentCount)

        // Verify zero cross-segment activity duplication across the entire completed turn
        val allSummaryIds = ui4.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
            .flatMap { it.activitySummary.items.map { item -> item.id } }
        assertEquals(allSummaryIds.distinct(), allSummaryIds)
        assertEquals(
            setOf("tc-ask", "tc-read-pre", "tc-roles", "tc-write-prompt", "peer_spawn_sess_child_1"),
            allSummaryIds.toSet(),
        )

        val pres4 = LocalPresenterRules.buildInterleavedTimeline(tlPhase4, ProtocolConstants.HARNESS_AGY, isSessionRunning = false)
        assertEquals(8, pres4.size)
        assertEquals("msg-1", pres4[1].message?.id)
        assertTrue(pres4[1].toolCalls.isEmpty())
        assertTrue(pres4[1].pinnedSubagents.isEmpty())
        assertEquals("msg-2", pres4[6].message?.id)
        assertEquals(listOf("tc-write-prompt"), pres4[6].toolCalls.map { it.toolCallId })
        assertTrue(pres4[6].pinnedSubagents.isEmpty())
        assertEquals("msg-3", pres4[7].message?.id)
        assertTrue(pres4[7].toolCalls.isEmpty())
        assertEquals(listOf("peer_spawn_sess_child_1"), pres4[7].pinnedSubagents.map { it.entryId })
    }

    @Test
    fun `peer overlap steer barrier at tail renders trailing streaming placeholder below peer steer card`() {
        val turnId = "turn-1"
        val timeline = SessionTimeline(
            sessionId = "sess-peer-steer-tail",
            messages = listOf(
                TimelineMessage(
                    id = "u-1",
                    seq = 1L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_USER,
                    content = "Start refactor",
                    timestamp = "2026-12-20T10:00:00Z",
                ),
                TimelineMessage(
                    id = "msg-1",
                    seq = 2L,
                    lastSeq = 3L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Checking files first.",
                    streaming = false,
                    timestamp = "2026-12-20T10:00:01Z",
                ),
                TimelineMessage(
                    id = "st-overlap",
                    seq = 4L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_USER,
                    steered = true,
                    content = "[skein peer overlap] presenter.go is touched by sess-b(Peer); coordinate before editing.",
                    timestamp = "2026-12-20T10:00:05Z",
                ),
            ),
            turns = mapOf(
                turnId to TurnSummary(
                    turnId = turnId,
                    completed = false,
                    liveTokensPerSec = 44.0,
                    estimatedOutputTokens = 88L,
                ),
            ),
        )

        val items = buildInterleavedTimelineItems(timeline, ProtocolConstants.HARNESS_CODEX, isSessionRunning = true)
        assertEquals(4, items.size)
        assertTrue(items[0] is TimelineDisplayItem.UserTurnItem)
        assertEquals("msg-1", (items[1] as TimelineDisplayItem.AssistantTurnBlock).message?.id)
        val peerCard = items[2] as TimelineDisplayItem.PeerMessageItem
        assertTrue(peerCard.steeredTurn)
        val placeholder = items[3] as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(placeholder.isSyntheticPlaceholder)
        assertTrue(placeholder.isStreaming)
        assertEquals(turnId, placeholder.turnId)
        assertTrue(placeholder.turnMetrics?.isLive == true)
    }

    @Test
    fun `streaming assistant followed by steered followup does not duplicate trailing placeholder`() {
        val turnId = "turn-199"
        val timeline = SessionTimeline(
            sessionId = "sess-streaming-steer",
            messages = listOf(
                TimelineMessage(id = "u-199", seq = 1L, turnId = turnId, role = ProtocolConstants.ROLE_USER, content = "Explain"),
                TimelineMessage(
                    id = "a-199",
                    seq = 2L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Answer 199! Plus streaming delta.",
                    streaming = true,
                ),
                TimelineMessage(
                    id = "u-steer-199",
                    seq = 9000L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_USER,
                    steered = true,
                    content = "Keep it concise",
                ),
            ),
        )

        val uiItems = buildInterleavedTimelineItems(timeline, ProtocolConstants.HARNESS_CODEX, isSessionRunning = true)
        val uiAssistants = uiItems.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        assertEquals(1, uiAssistants.size)
        assertEquals("a-199", uiAssistants.single().message?.id)
        assertTrue(uiAssistants.single().isStreaming)

        val presItems = LocalPresenterRules.buildInterleavedTimeline(timeline, ProtocolConstants.HARNESS_CODEX, isSessionRunning = true)
        val presAssistants = presItems.filter { it.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN }
        assertEquals(1, presAssistants.size)
        assertEquals("a-199", presAssistants.single().message?.id)
        assertTrue(presAssistants.single().isStreaming)
    }

    @Test
    fun `WorkLogPayload seq round-trips JSON defaults to 0 and invalidates timeline fingerprint`() {
        val rawWithSeq = """
            {
              "entry_id": "sub-1",
              "turn_id": "turn-1",
              "seq": 20,
              "kind": "subagent",
              "title": "task-dewarp",
              "status": "running"
            }
        """.trimIndent()
        val decoded = ProtocolJson.decodeFromString<WorkLogPayload>(rawWithSeq)
        assertEquals(20L, decoded.seq)
        val encoded = ProtocolJson.encodeToString(decoded)
        assertEquals(20L, ProtocolJson.parseToJsonElement(encoded).jsonObject["seq"]?.jsonPrimitive?.long)

        val rawLegacy = """
            {
              "entry_id": "sub-legacy",
              "turn_id": "turn-1",
              "kind": "subagent",
              "title": "legacy",
              "status": "done"
            }
        """.trimIndent()
        val decodedLegacy = ProtocolJson.decodeFromString<WorkLogPayload>(rawLegacy)
        assertEquals(0L, decodedLegacy.seq)

        val tlA = SessionTimeline(sessionId = "s-fp", workLog = listOf(decoded.copy(seq = 10L)))
        val tlB = SessionTimeline(sessionId = "s-fp", workLog = listOf(decoded.copy(seq = 20L)))
        assertNotEquals(
            computeTimelineContentFingerprint(tlA),
            computeTimelineContentFingerprint(tlB),
        )
    }

    @Test
    fun `ActivitySummaryFallback resolveForTurn and resolveForTurnIndexed isolate split segments and preserve linked collab followups`() {
        val canonical = ActivitySummary(
            totalCount = 2,
            toolCount = 1,
            subagentCount = 1,
            items = listOf(
                ActivityItem(
                    id = "tc-sub",
                    turnId = "turn-1",
                    seq = 5L,
                    category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                    name = "invoke_subagent",
                    title = "Worker",
                    status = "done",
                    collab = SubagentCollab(kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT, displayName = "Worker"),
                ),
                ActivityItem(
                    id = "tc-followup",
                    turnId = "turn-1",
                    seq = 6L,
                    category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    name = "send_message",
                    title = "Follow-up",
                    status = "done",
                    collab = SubagentCollab(
                        kind = ProtocolConstants.COLLAB_KIND_FOLLOWUP,
                        linkedItemId = "tc-sub",
                    ),
                ),
                ActivityItem(
                    id = "tc-after",
                    turnId = "turn-1",
                    seq = 12L,
                    category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    name = "read_file",
                    title = "read_file",
                    status = "done",
                ),
            ),
        )
        val byTurn = ActivitySummaryFallback.groupItemsByTurn(canonical)

        // Raw-less segment in a turn that owns raw activity elsewhere gets empty summary
        val rawlessIndexed = ActivitySummaryFallback.resolveForTurnIndexed(
            turnId = "turn-1",
            itemsByTurn = byTurn,
            turnToolCalls = emptyList(),
            turnWorkLogs = emptyList(),
            canonicalTimelineSummary = canonical,
            isSoleActivityTurn = false,
            allowTurnSummaryWithoutRaw = false,
        )
        assertFalse(rawlessIndexed.hasActivity)
        val rawlessDirect = ActivitySummaryFallback.resolveForTurn(
            canonicalTimelineSummary = canonical,
            turnId = "turn-1",
            turnToolCalls = emptyList(),
            turnWorkLogs = emptyList(),
            isSoleActivityTurn = false,
            allowTurnSummaryWithoutRaw = false,
        )
        assertEquals(rawlessIndexed, rawlessDirect)

        // Split segment owning tc-sub gets tc-sub + its linked followup tc-followup, excluding tc-after
        val seg1Tools = listOf(ToolCallState(toolCallId = "tc-sub", turnId = "turn-1", seq = 5L, name = "invoke_subagent", status = "done"))
        val seg1Indexed = ActivitySummaryFallback.resolveForTurnIndexed(
            turnId = "turn-1",
            itemsByTurn = byTurn,
            turnToolCalls = seg1Tools,
            turnWorkLogs = emptyList(),
            canonicalTimelineSummary = canonical,
            restrictToRawIds = true,
        )
        val seg1Direct = ActivitySummaryFallback.resolveForTurn(
            canonicalTimelineSummary = canonical,
            turnId = "turn-1",
            turnToolCalls = seg1Tools,
            turnWorkLogs = emptyList(),
            isSoleActivityTurn = false,
            restrictToRawIds = true,
        )
        assertEquals(seg1Indexed, seg1Direct)
        assertEquals(listOf("tc-sub", "tc-followup"), seg1Indexed.items.map { it.id })
        assertNotNull(seg1Indexed.items.first { it.id == "tc-sub" }.collab)

        // Split segment owning tc-after gets only tc-after
        val seg2Tools = listOf(ToolCallState(toolCallId = "tc-after", turnId = "turn-1", seq = 12L, name = "read_file", status = "done"))
        val seg2Indexed = ActivitySummaryFallback.resolveForTurnIndexed(
            turnId = "turn-1",
            itemsByTurn = byTurn,
            turnToolCalls = seg2Tools,
            turnWorkLogs = emptyList(),
            canonicalTimelineSummary = canonical,
            restrictToRawIds = true,
        )
        assertEquals(listOf("tc-after"), seg2Indexed.items.map { it.id })
    }

    @Test
    fun `isDegenerateToolFillerText matches Go Layer 1 rules`() {
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText(""))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText(" \n\t\r "))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText("."))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText(" . \n"))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText(".."))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText("..."))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText("…"))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText("。"))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText("·"))
        assertTrue(LocalPresenterRules.isDegenerateToolFillerText("•"))

        assertFalse(LocalPresenterRules.isDegenerateToolFillerText("...."))
        assertFalse(LocalPresenterRules.isDegenerateToolFillerText(".gitignore 已更新"))
        assertFalse(LocalPresenterRules.isDegenerateToolFillerText("重构已完成"))
        assertFalse(LocalPresenterRules.isDegenerateToolFillerText("ok."))
    }

    @Test
    fun `running turn collapses 3 rounds of filler assistant messages into one unified streaming activity block preserving turn harness`() {
        val sid = "sess-filler-running"
        val turnId = "turn-filler-1"
        val u1 = TimelineMessage(
            id = "u-1",
            seq = 1L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_USER,
            harness = "",
            content = "请检查并重构模块",
            timestamp = "2026-12-23T10:00:00Z",
        )
        val th1 = ThoughtBlock(
            thoughtId = "th-1",
            seq = 2L,
            turnId = turnId,
            content = "Step 1: inspect files",
            durationMs = 800L,
            completed = true,
            timestamp = "2026-12-23T10:00:01Z",
        )
        val f1 = TimelineMessage(
            id = "a-filler-1",
            seq = 3L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_DROID,
            content = ".",
            streaming = false,
            timestamp = "2026-12-23T10:00:02Z",
        )
        val tc1 = ToolCallState(
            toolCallId = "tc-1",
            seq = 4L,
            turnId = turnId,
            name = "read_file",
            kind = "read",
            status = "done",
            timestamp = "2026-12-23T10:00:03Z",
        )
        val wl1 = WorkLogPayload(
            entryId = "wl-1",
            turnId = turnId,
            seq = 5L,
            kind = "tool",
            title = "Read file A",
            status = "done",
        )
        val th2 = ThoughtBlock(
            thoughtId = "th-2",
            seq = 6L,
            turnId = turnId,
            content = "Step 2: edit module",
            durationMs = 1100L,
            completed = true,
            timestamp = "2026-12-23T10:00:04Z",
        )
        val f2 = TimelineMessage(
            id = "a-filler-2",
            seq = 7L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_DROID,
            content = "\n",
            streaming = false,
            timestamp = "2026-12-23T10:00:05Z",
        )
        val tc2 = ToolCallState(
            toolCallId = "tc-2",
            seq = 8L,
            turnId = turnId,
            name = "edit_file",
            kind = "edit",
            status = "done",
            timestamp = "2026-12-23T10:00:06Z",
        )
        val wl2 = WorkLogPayload(
            entryId = "wl-2",
            turnId = turnId,
            seq = 9L,
            kind = "tool",
            title = "Edit file A",
            status = "done",
        )
        val th3 = ThoughtBlock(
            thoughtId = "th-3",
            seq = 10L,
            turnId = turnId,
            content = "Step 3: run tests",
            completed = false,
            timestamp = "2026-12-23T10:00:07Z",
        )
        val f3 = TimelineMessage(
            id = "a-filler-3",
            seq = 11L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_DROID,
            content = ".",
            streaming = false,
            timestamp = "2026-12-23T10:00:08Z",
        )
        val tc3 = ToolCallState(
            toolCallId = "tc-3",
            seq = 12L,
            turnId = turnId,
            name = "run_command",
            kind = "execute",
            status = "running",
            timestamp = "2026-12-23T10:00:09Z",
        )
        val wl3 = WorkLogPayload(
            entryId = "wl-3",
            turnId = turnId,
            seq = 13L,
            kind = "command",
            title = "go test ./...",
            status = "running",
        )

        val tools = listOf(tc1, tc2, tc3)
        val workLogs = listOf(wl1, wl2, wl3)
        val timeline = SessionTimeline(
            sessionId = sid,
            messages = listOf(u1, f1, f2, f3),
            thoughts = listOf(th1, th2, th3),
            toolCalls = tools,
            workLog = workLogs,
            activitySummary = ActivitySummaryFallback.summarize(tools, workLogs),
            turns = mapOf(turnId to TurnSummary(turnId = turnId, completed = false)),
        )

        val uiItems = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        assertEquals(2, uiItems.size)
        assertTrue(uiItems[0] is TimelineDisplayItem.UserTurnItem)
        val uiBlock = uiItems[1] as TimelineDisplayItem.AssistantTurnBlock
        assertNull("All filler messages must collapse to message == null", uiBlock.message)
        assertTrue(uiBlock.isSyntheticPlaceholder)
        assertTrue(uiBlock.isStreaming)
        assertEquals(ProtocolConstants.HARNESS_DROID, uiBlock.harness)
        assertEquals(listOf("th-1", "th-2", "th-3"), uiBlock.thoughts.map { it.thoughtId })
        assertEquals(listOf("tc-1", "tc-2", "tc-3"), uiBlock.toolCalls.map { it.toolCallId })
        assertEquals(listOf("wl-1", "wl-2", "wl-3"), uiBlock.regularWorkLogs.map { it.entryId })
        assertTrue(uiItems.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().none { it.message?.content?.trim() == "." })

        val presItems = LocalPresenterRules.buildInterleavedTimeline(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        assertEquals(2, presItems.size)
        assertEquals(ProtocolConstants.TIMELINE_KIND_USER, presItems[0].kind)
        val presBlock = presItems[1]
        assertEquals(ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN, presBlock.kind)
        assertNull("LocalPresenterRules must collapse filler messages to message == null", presBlock.message)
        assertTrue(presBlock.isSyntheticPlaceholder)
        assertTrue(presBlock.isStreaming)
        assertEquals(ProtocolConstants.HARNESS_DROID, presBlock.harness)
        assertEquals(listOf("th-1", "th-2", "th-3"), presBlock.thoughts.map { it.thoughtId })
        assertEquals(listOf("tc-1", "tc-2", "tc-3"), presBlock.toolCalls.map { it.toolCallId })
        assertEquals(listOf("wl-1", "wl-2", "wl-3"), presBlock.regularWorkLogs.map { it.entryId })
    }

    @Test
    fun `completed turn collapses filler messages before real final prose into one completed assistant block`() {
        val sid = "sess-filler-completed"
        val turnId = "turn-filler-2"
        val u1 = TimelineMessage(
            id = "u-1",
            seq = 1L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_USER,
            harness = ProtocolConstants.HARNESS_AGY,
            content = "开始重构",
            timestamp = "2026-12-23T10:10:00Z",
        )
        val th1 = ThoughtBlock(
            thoughtId = "th-1",
            seq = 2L,
            turnId = turnId,
            content = "Inspecting call sites",
            durationMs = 900L,
            completed = true,
            timestamp = "2026-12-23T10:10:01Z",
        )
        val f1 = TimelineMessage(
            id = "a-f1",
            seq = 3L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_AGY,
            content = ".",
            streaming = false,
            timestamp = "2026-12-23T10:10:02Z",
        )
        val tc1 = ToolCallState(
            toolCallId = "tc-1",
            seq = 4L,
            turnId = turnId,
            name = "read_file",
            kind = "read",
            status = "done",
            timestamp = "2026-12-23T10:10:03Z",
        )
        val wl1 = WorkLogPayload(
            entryId = "wl-1",
            turnId = turnId,
            seq = 5L,
            kind = "tool",
            title = "Read file",
            status = "done",
        )
        val th2 = ThoughtBlock(
            thoughtId = "th-2",
            seq = 6L,
            turnId = turnId,
            content = "Applying changes",
            durationMs = 1200L,
            completed = true,
            timestamp = "2026-12-23T10:10:04Z",
        )
        val f2 = TimelineMessage(
            id = "a-f2",
            seq = 7L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_AGY,
            content = "\n",
            streaming = false,
            timestamp = "2026-12-23T10:10:05Z",
        )
        val tc2 = ToolCallState(
            toolCallId = "tc-2",
            seq = 8L,
            turnId = turnId,
            name = "edit_file",
            kind = "edit",
            status = "done",
            timestamp = "2026-12-23T10:10:06Z",
        )
        val wl2 = WorkLogPayload(
            entryId = "wl-2",
            turnId = turnId,
            seq = 9L,
            kind = "tool",
            title = "Edit file",
            status = "done",
        )
        val finalMsg = TimelineMessage(
            id = "a-final",
            seq = 10L,
            turnId = turnId,
            role = ProtocolConstants.ROLE_ASSISTANT,
            harness = ProtocolConstants.HARNESS_AGY,
            content = "重构已完成",
            streaming = false,
            timestamp = "2026-12-23T10:10:08Z",
        )

        val tools = listOf(tc1, tc2)
        val workLogs = listOf(wl1, wl2)
        val timeline = SessionTimeline(
            sessionId = sid,
            messages = listOf(u1, f1, f2, finalMsg),
            thoughts = listOf(th1, th2),
            toolCalls = tools,
            workLog = workLogs,
            activitySummary = ActivitySummaryFallback.summarize(tools, workLogs),
            turns = mapOf(turnId to TurnSummary(turnId = turnId, completed = true, stopReason = "end_turn")),
        )

        val uiItems = buildInterleavedTimelineItems(timeline, ProtocolConstants.HARNESS_AGY, isSessionRunning = false)
        assertEquals(2, uiItems.size)
        val uiBlock = uiItems[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("a-final", uiBlock.message?.id)
        assertEquals("重构已完成", uiBlock.message?.content)
        assertFalse(uiBlock.isStreaming)
        assertFalse(uiBlock.isSyntheticPlaceholder)
        assertEquals(listOf("th-1", "th-2"), uiBlock.thoughts.map { it.thoughtId })
        assertEquals(listOf("tc-1", "tc-2"), uiBlock.toolCalls.map { it.toolCallId })
        assertEquals(listOf("wl-1", "wl-2"), uiBlock.regularWorkLogs.map { it.entryId })

        val presItems = LocalPresenterRules.buildInterleavedTimeline(timeline, ProtocolConstants.HARNESS_AGY, isSessionRunning = false)
        assertEquals(2, presItems.size)
        val presBlock = presItems[1]
        assertEquals("a-final", presBlock.message?.id)
        assertEquals("重构已完成", presBlock.message?.content)
        assertFalse(presBlock.isStreaming)
        assertFalse(presBlock.isSyntheticPlaceholder)
        assertEquals(listOf("th-1", "th-2"), presBlock.thoughts.map { it.thoughtId })
        assertEquals(listOf("tc-1", "tc-2"), presBlock.toolCalls.map { it.toolCallId })
        assertEquals(listOf("wl-1", "wl-2"), presBlock.regularWorkLogs.map { it.entryId })
    }

    @Test
    fun `real assistant reply starting with dot after tools is preserved`() {
        val turnId = "turn-dot-prefix"
        val timeline = SessionTimeline(
            sessionId = "sess-dot-prefix",
            messages = listOf(
                TimelineMessage(
                    id = "u-1",
                    seq = 1L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_USER,
                    content = "忽略 build 目录",
                ),
                TimelineMessage(
                    id = "a-1",
                    seq = 3L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = ".gitignore 已更新",
                    streaming = false,
                ),
            ),
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-edit",
                    seq = 2L,
                    turnId = turnId,
                    name = "edit_file",
                    kind = "edit",
                    status = "done",
                ),
            ),
            turns = mapOf(turnId to TurnSummary(turnId = turnId, completed = true)),
        )

        val uiItems = buildInterleavedTimelineItems(timeline, ProtocolConstants.HARNESS_CODEX, isSessionRunning = false)
        assertEquals(2, uiItems.size)
        val uiBlock = uiItems[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals(".gitignore 已更新", uiBlock.message?.content)
        assertEquals(listOf("tc-edit"), uiBlock.toolCalls.map { it.toolCallId })

        val presItems = LocalPresenterRules.buildInterleavedTimeline(timeline, ProtocolConstants.HARNESS_CODEX, isSessionRunning = false)
        assertEquals(2, presItems.size)
        assertEquals(".gitignore 已更新", presItems[1].message?.content)
        assertEquals(listOf("tc-edit"), presItems[1].toolCalls.map { it.toolCallId })
    }

    @Test
    fun `completed turn with standalone dot reply and zero tools worklogs or steers is preserved even with thought`() {
        val turnId = "turn-standalone-dot"
        val timeline = SessionTimeline(
            sessionId = "sess-standalone-dot",
            messages = listOf(
                TimelineMessage(
                    id = "u-1",
                    seq = 1L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_USER,
                    content = "Reply with a single period",
                ),
                TimelineMessage(
                    id = "a-dot",
                    seq = 3L,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = ".",
                    streaming = false,
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-1",
                    seq = 2L,
                    turnId = turnId,
                    content = "User explicitly asked for a single period.",
                    durationMs = 400L,
                    completed = true,
                ),
            ),
            turns = mapOf(turnId to TurnSummary(turnId = turnId, completed = true)),
        )

        val uiItems = buildInterleavedTimelineItems(timeline, ProtocolConstants.HARNESS_CODEX, isSessionRunning = false)
        assertEquals(2, uiItems.size)
        val uiBlock = uiItems[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("a-dot", uiBlock.message?.id)
        assertEquals(".", uiBlock.message?.content)
        assertEquals(listOf("th-1"), uiBlock.thoughts.map { it.thoughtId })

        val presItems = LocalPresenterRules.buildInterleavedTimeline(timeline, ProtocolConstants.HARNESS_CODEX, isSessionRunning = false)
        assertEquals(2, presItems.size)
        assertEquals("a-dot", presItems[1].message?.id)
        assertEquals(".", presItems[1].message?.content)
        assertEquals(listOf("th-1"), presItems[1].thoughts.map { it.thoughtId })
    }
}
