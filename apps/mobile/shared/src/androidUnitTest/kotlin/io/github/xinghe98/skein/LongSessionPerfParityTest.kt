package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.CollabBriefSection
import io.github.xinghe98.skein.protocol.CollabFollowUp
import io.github.xinghe98.skein.protocol.CollabSubTask
import io.github.xinghe98.skein.protocol.CollabUpdate
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.FileLocation
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionSourceContext
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.SubagentRunMeta
import io.github.xinghe98.skein.protocol.SubagentTelemetry
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TokenUsage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.computeTimelineContentFingerprint
import io.github.xinghe98.skein.ui.screens.resolveCachedInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.resolvePrecomputedOrFallbackGroups
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class LongSessionPerfParityTest {

    private class DeepLinkRecordingClient(
        initialState: ClientBridgeState,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val hydratedHosts = mutableListOf<String>()
        val hydratedTimelines = mutableListOf<Pair<String, String>>()
        val unreadUpdates = mutableListOf<Pair<String, Boolean?>>()

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())
        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
        override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
            Result.success(SessionDigest(sessionId = sessionId))
        override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> =
            Result.success(clientMsgId.ifBlank { "cmsg-1" })
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
            Result.success(clientMsgId.ifBlank { "cmsg-2" })
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = true
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
            Result.success(Unit)

        override suspend fun hydrateHostWorkspace(hostId: String): Result<Unit> {
            hydratedHosts += hostId
            return Result.success(Unit)
        }

        override suspend fun hydrateSessionTimeline(hostId: String, sessionId: String): Result<Unit> {
            hydratedTimelines += hostId to sessionId
            return Result.success(Unit)
        }

        override suspend fun setSessionState(
            hostId: String,
            sessionId: String,
            unread: Boolean?,
            muted: Boolean?,
            pinned: Boolean?,
        ): Result<Session> {
            unreadUpdates += sessionId to unread
            var updated: Session? = null
            _state.update { cur ->
                val existing = cur.snapshot.sessions[sessionId] ?: return@update cur
                val next = existing.copy(
                    unread = unread ?: existing.unread,
                    muted = muted ?: existing.muted,
                    pinned = if (existing.archived) false else (pinned ?: existing.pinned),
                )
                updated = next
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (sessionId to next),
                    ),
                )
            }
            return Result.success(updated ?: Session(id = sessionId, hostId = hostId))
        }

        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit
    }

    private fun buildLongMultiTurnTimeline(
        sessionId: String,
        turnCount: Int = 200,
        itemsPerTurn: Int = 5,
    ): SessionTimeline {
        val messages = ArrayList<TimelineMessage>(turnCount * 2)
        val thoughts = ArrayList<ThoughtBlock>(turnCount)
        val toolCalls = ArrayList<ToolCallState>(turnCount * 3)
        val workLogs = ArrayList<WorkLogPayload>(turnCount * 2)
        val activityItems = ArrayList<ActivityItem>(turnCount * itemsPerTurn)
        val turns = LinkedHashMap<String, TurnSummary>(turnCount)

        var seq = 1L
        for (t in 0 until turnCount) {
            val turnId = "turn-$t"
            val isLastTurn = t == turnCount - 1
            messages += TimelineMessage(
                id = "u-$t",
                seq = seq++,
                turnId = turnId,
                role = ProtocolConstants.ROLE_USER,
                content = "Prompt for turn $t",
                timestamp = "2026-12-13T08:00:00Z",
            )
            thoughts += ThoughtBlock(
                thoughtId = "th-$t",
                seq = seq++,
                turnId = turnId,
                content = "Reasoning step for turn $t",
                durationMs = 420L + t,
                completed = !isLastTurn,
                timestamp = "2026-12-13T08:00:01Z",
            )

            val cmdId = "tc-cmd-$t"
            val readId = "tc-read-$t"
            val editId = "tc-edit-$t"
            val subId = "wl-sub-$t"
            val extraId = "act-extra-$t"

            val cmdStatus = if (isLastTurn) "running" else "done"
            val readStatus = if (t % 17 == 0) "failed" else "done"

            toolCalls += ToolCallState(
                toolCallId = cmdId,
                seq = seq++,
                turnId = turnId,
                name = "bash",
                kind = "execute",
                input = buildJsonObject { put("command", JsonPrimitive("go test ./pkg/$t")) },
                output = "PASS $t",
                status = cmdStatus,
                timestamp = "2026-12-13T08:00:02Z",
                updatedAt = "2026-12-13T08:00:03Z",
            )
            toolCalls += ToolCallState(
                toolCallId = readId,
                seq = seq++,
                turnId = turnId,
                name = "read_file",
                kind = "read",
                locations = listOf(FileLocation("src/mod_$t.kt", startLine = 10, endLine = 40)),
                status = readStatus,
            )
            toolCalls += ToolCallState(
                toolCallId = editId,
                seq = seq++,
                turnId = turnId,
                name = "edit_file",
                kind = "edit",
                locations = listOf(FileLocation("src/mod_$t.kt", startLine = 15, endLine = 25)),
                additions = 8,
                deletions = 2,
                status = "done",
            )

            workLogs += WorkLogPayload(
                entryId = editId,
                turnId = turnId,
                kind = "edit",
                title = "Updated mod_$t.kt",
                filePaths = listOf("src\\mod_$t.kt", "src/helper_$t.kt"),
                additions = 8,
                deletions = 2,
                status = "done",
            )
            workLogs += WorkLogPayload(
                entryId = subId,
                turnId = turnId,
                kind = "subagent",
                title = "Verifier $t",
                status = "done",
            )

            activityItems += ActivityItem(
                id = cmdId,
                turnId = turnId,
                seq = seq - 3,
                category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                kind = "command",
                name = "bash",
                title = "go test ./pkg/$t",
                command = "go test ./pkg/$t",
                output = "PASS $t",
                status = cmdStatus,
                active = cmdStatus == "running",
                durationMs = 1000L,
            )
            activityItems += ActivityItem(
                id = readId,
                turnId = turnId,
                seq = seq - 2,
                category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                kind = "read",
                name = "read_file",
                title = "read_file",
                filePaths = listOf("src/mod_$t.kt"),
                status = readStatus,
                active = false,
            )
            activityItems += ActivityItem(
                id = editId,
                turnId = turnId,
                seq = seq - 1,
                category = ProtocolConstants.ACTIVITY_CATEGORY_EDIT,
                kind = "edit",
                name = "edit_file",
                title = "Updated mod_$t.kt",
                filePaths = listOf("src/mod_$t.kt", "src/helper_$t.kt"),
                additions = 8,
                deletions = 2,
                status = "done",
                active = false,
            )
            activityItems += ActivityItem(
                id = subId,
                turnId = turnId,
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                kind = "subagent",
                title = "Verifier $t",
                status = "done",
                active = false,
            )
            if (itemsPerTurn >= 5) {
                activityItems += ActivityItem(
                    id = extraId,
                    turnId = turnId,
                    category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    kind = "search",
                    name = "grep",
                    title = "grep turn-$t",
                    status = "done",
                    active = false,
                )
            }

            messages += TimelineMessage(
                id = "a-$t",
                seq = seq++,
                turnId = turnId,
                role = ProtocolConstants.ROLE_ASSISTANT,
                harness = ProtocolConstants.HARNESS_CODEX,
                content = "Answer $t!",
                streaming = isLastTurn,
                timestamp = "2026-12-13T08:00:04Z",
            )

            turns[turnId] = TurnSummary(
                turnId = turnId,
                durationMs = 2000L,
                completed = !isLastTurn,
                activeStreamMs = 1200L,
                streamedTokenUnits = 6400L + t * 10L,
                estimatedOutputTokens = 64L + t,
                liveTokensPerSec = if (isLastTurn) 55.0 else 0.0,
                usage = if (!isLastTurn) {
                    TokenUsage(
                        inputTokens = 1000L + t,
                        outputTokens = 120L,
                        cachedTokens = 200L,
                        contextTokens = 1120L + t,
                        contextWindow = 200_000L,
                    )
                } else {
                    null
                },
                model = "gpt-5.4",
                completedSeq = if (!isLastTurn) seq - 1 else 0L,
            )
        }

        val canonicalSummary = ActivitySummaryFallback.fromItems(activityItems)
        return SessionTimeline(
            sessionId = sessionId,
            messages = messages,
            thoughts = thoughts,
            workLog = workLogs,
            toolCalls = toolCalls,
            activitySummary = canonicalSummary,
            turns = turns,
        )
    }

    private fun deepCloneTimeline(tl: SessionTimeline): SessionTimeline =
        SessionTimeline(
            sessionId = String(tl.sessionId.toCharArray()),
            messages = tl.messages.map { m ->
                m.copy(
                    id = String(m.id.toCharArray()),
                    content = String(m.content.toCharArray()),
                    attachments = m.attachments.map { it.copy() },
                    annotations = m.annotations.map { it.copy() },
                )
            },
            thoughts = tl.thoughts.map { tb ->
                tb.copy(
                    thoughtId = String(tb.thoughtId.toCharArray()),
                    content = String(tb.content.toCharArray()),
                )
            },
            workLog = tl.workLog.map { wl ->
                wl.copy(
                    entryId = String(wl.entryId.toCharArray()),
                    filePaths = wl.filePaths.toList(),
                )
            },
            toolCalls = tl.toolCalls.map { tc ->
                tc.copy(
                    toolCallId = String(tc.toolCallId.toCharArray()),
                    output = String(tc.output.toCharArray()),
                    locations = tc.locations.map { it.copy() },
                )
            },
            activitySummary = tl.activitySummary?.let { s ->
                s.copy(
                    editedFiles = s.editedFiles.toList(),
                    items = s.items.map { item ->
                        item.copy(
                            locations = item.locations.map { it.copy() },
                            filePaths = item.filePaths.toList(),
                        )
                    },
                )
            },
            optimistic = tl.optimistic.map { it.copy() },
            turns = tl.turns.entries.associate { (k, v) ->
                String(k.toCharArray()) to v.copy(usage = v.usage?.copy())
            },
            lastError = tl.lastError?.let { e -> e.copy(error = e.error.copy()) },
            peerMessages = tl.peerMessages.map { pm -> pm.copy(artifacts = pm.artifacts.toList()) },
            queuedTurns = tl.queuedTurns.map { q -> q.copy(attachments = q.attachments.toList()) },
        )

    @Test
    fun `groupItemsByTurn and resolveForTurnIndexed match resolveForTurn identically across 200 turns and 1000 items`() {
        val timeline = buildLongMultiTurnTimeline(
            sessionId = "sess-200-turns-activity",
            turnCount = 200,
            itemsPerTurn = 5,
        )
        val canonicalSummary = requireNotNull(timeline.activitySummary)
        assertEquals(1000, canonicalSummary.items.size)

        val itemsByTurn = ActivitySummaryFallback.groupItemsByTurn(canonicalSummary)
        assertEquals(200, itemsByTurn.size)

        val toolsByTurn = timeline.toolCalls.groupBy { it.turnId }
        val workLogsByTurn = timeline.workLog.groupBy { it.turnId }

        for (t in 0 until 200) {
            val turnId = "turn-$t"
            val turnTools = toolsByTurn[turnId].orEmpty()
            val turnLogs = workLogsByTurn[turnId].orEmpty()

            val expected = ActivitySummaryFallback.resolveForTurn(
                canonicalTimelineSummary = canonicalSummary,
                turnId = turnId,
                turnToolCalls = turnTools,
                turnWorkLogs = turnLogs,
                isSoleActivityTurn = false,
            )
            val actual = ActivitySummaryFallback.resolveForTurnIndexed(
                turnId = turnId,
                itemsByTurn = itemsByTurn,
                turnToolCalls = turnTools,
                turnWorkLogs = turnLogs,
            )
            assertEquals("Mismatch on $turnId", expected, actual)
            assertEquals(5, actual.totalCount)
            assertEquals(1, actual.commandCount)
            assertEquals(2, actual.toolCount)
            assertEquals(2, actual.editedFileCount)
            assertEquals(1, actual.subagentCount)
        }

        // Verify sole-activity-turn short-circuit matches resolveForTurn when only one turn + blank turnId items exist.
        val soleSummary = ActivitySummary(
            commandCount = 3,
            totalCount = 3,
            items = listOf(
                ActivityItem(id = "c-1", turnId = "turn-only", category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND, status = "done"),
                ActivityItem(id = "c-2", turnId = "", category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND, status = "done"),
            ),
        )
        val soleIndex = ActivitySummaryFallback.groupItemsByTurn(soleSummary)
        assertEquals(1, soleIndex.size)
        assertEquals(
            ActivitySummaryFallback.resolveForTurn(
                canonicalTimelineSummary = soleSummary,
                turnId = "turn-only",
                turnToolCalls = listOf(ToolCallState(toolCallId = "c-1", turnId = "turn-only", name = "bash", status = "done")),
                turnWorkLogs = emptyList(),
                isSoleActivityTurn = true,
            ),
            ActivitySummaryFallback.resolveForTurnIndexed(
                turnId = "turn-only",
                itemsByTurn = soleIndex,
                turnToolCalls = listOf(ToolCallState(toolCallId = "c-1", turnId = "turn-only", name = "bash", status = "done")),
                turnWorkLogs = emptyList(),
                canonicalTimelineSummary = soleSummary,
                isSoleActivityTurn = true,
            ),
        )

        // Verify uncovered raw tool falls back to summarize(turnToolCalls, turnWorkLogs) identically.
        val uncoveredTools = toolsByTurn["turn-0"].orEmpty() + ToolCallState(
            toolCallId = "tc-uncovered-new",
            seq = 99999L,
            turnId = "turn-0",
            name = "bash",
            kind = "execute",
            status = "running",
        )
        assertEquals(
            ActivitySummaryFallback.resolveForTurn(
                canonicalTimelineSummary = canonicalSummary,
                turnId = "turn-0",
                turnToolCalls = uncoveredTools,
                turnWorkLogs = workLogsByTurn["turn-0"].orEmpty(),
                isSoleActivityTurn = false,
            ),
            ActivitySummaryFallback.resolveForTurnIndexed(
                turnId = "turn-0",
                itemsByTurn = itemsByTurn,
                turnToolCalls = uncoveredTools,
                turnWorkLogs = workLogsByTurn["turn-0"].orEmpty(),
            ),
        )

        // End-to-end buildInterleavedTimelineItems across all 200 turns preserves exact per-turn summaries.
        val blocks = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        assertEquals(200, blocks.size)
        assertEquals(1, blocks[0].activitySummary.failedCount)
        assertEquals(0, blocks[1].activitySummary.failedCount)
        assertEquals(1, blocks[199].activitySummary.activeCount)
        assertEquals(listOf("src/mod_199.kt", "src/helper_199.kt"), blocks[199].activitySummary.editedFiles)
    }

    @Test
    fun `resolveCachedInterleavedTimelineItems hits cache across cloned instances and invalidates on tail, streaming, thought, tool, and turn metric changes`() {
        val sid = "sess-perf-cache-200"
        val timelineA = buildLongMultiTurnTimeline(sessionId = sid, turnCount = 200, itemsPerTurn = 5)
        val timelineB = deepCloneTimeline(timelineA)
        assertTrue("Cloned timeline must be a distinct instance", timelineA !== timelineB)

        val diff = DiffUpdatedPayload(
            worktreeId = "wt-1",
            files = listOf(DiffFileStat(path = "src/mod_199.kt", additions = 8, deletions = 2)),
        )

        val first = resolveCachedInterleavedTimelineItems(
            timeline = timelineA,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = true,
        )
        assertEquals(400, first.size)

        // 1. Distinct cloned instance with identical content MUST hit cache (same list reference).
        val second = resolveCachedInterleavedTimelineItems(
            timeline = timelineB,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = true,
        )
        assertSame("Expected cache hit across cloned SessionTimeline instances", first, second)

        // 2. Same-length tail message content mutation invalidates cache immediately.
        val mutatedTailMsg = timelineB.copy(
            messages = timelineB.messages.dropLast(1) + timelineB.messages.last().copy(content = "Answer 199?"),
        )
        val afterTailMsg = resolveCachedInterleavedTimelineItems(
            timeline = mutatedTailMsg,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = true,
        )
        assertNotSame(first, afterTailMsg)
        assertEquals(
            "Answer 199?",
            (afterTailMsg.last() as TimelineDisplayItem.AssistantTurnBlock).message?.content,
        )

        // 3. Streaming assistant message followed by a steered user message invalidates when assistant streams more tokens.
        val steeredFollowUp = TimelineMessage(
            id = "u-steer-199",
            seq = 9000L,
            turnId = "turn-199",
            role = ProtocolConstants.ROLE_USER,
            steered = true,
            content = "Keep it concise",
        )
        val withSteer1 = mutatedTailMsg.copy(messages = mutatedTailMsg.messages + steeredFollowUp)
        val steeredItems1 = resolveCachedInterleavedTimelineItems(
            timeline = withSteer1,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = true,
        )
        val withSteer2 = withSteer1.copy(
            messages = withSteer1.messages.map { m ->
                if (m.id == "a-199") m.copy(content = "Answer 199! Plus streaming delta.") else m
            },
        )
        val steeredItems2 = resolveCachedInterleavedTimelineItems(
            timeline = withSteer2,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = true,
        )
        assertNotSame(steeredItems1, steeredItems2)
        val streamingBlock = steeredItems2.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().last()
        assertEquals("Answer 199! Plus streaming delta.", streamingBlock.message?.content)

        // 4. Tail thought content + completion mutation invalidates cache.
        val mutatedThought = mutatedTailMsg.copy(
            thoughts = mutatedTailMsg.thoughts.dropLast(1) + mutatedTailMsg.thoughts.last().copy(
                content = "Reasoning step for turn 199 — finalized",
                completed = true,
            ),
        )
        val afterThought = resolveCachedInterleavedTimelineItems(
            timeline = mutatedThought,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = true,
        )
        assertNotSame(afterTailMsg, afterThought)
        assertTrue((afterThought.last() as TimelineDisplayItem.AssistantTurnBlock).thoughts.single().completed)

        // 5. Tool call status mutation (running -> done) invalidates cache.
        val mutatedTool = mutatedThought.copy(
            toolCalls = mutatedThought.toolCalls.map { tc ->
                if (tc.toolCallId == "tc-cmd-199") tc.copy(status = "done", output = "PASS 199 ok") else tc
            },
        )
        val afterTool = resolveCachedInterleavedTimelineItems(
            timeline = mutatedTool,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = true,
        )
        assertNotSame(afterThought, afterTool)
        assertTrue((afterTool.last() as TimelineDisplayItem.AssistantTurnBlock).activeToolCalls.isEmpty())

        // 6. Turn metrics mutation (liveTokensPerSec / streamedTokenUnits / usage) invalidates cache.
        val updatedTurn199 = mutatedTool.turns.getValue("turn-199").copy(
            liveTokensPerSec = 98.4,
            streamedTokenUnits = 15_000L,
            estimatedOutputTokens = 150L,
        )
        val mutatedTurnMetrics = mutatedTool.copy(
            turns = mutatedTool.turns + ("turn-199" to updatedTurn199),
        )
        val afterTurnMetrics = resolveCachedInterleavedTimelineItems(
            timeline = mutatedTurnMetrics,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = true,
        )
        assertNotSame(afterTool, afterTurnMetrics)
        val updatedMetrics = (afterTurnMetrics.last() as TimelineDisplayItem.AssistantTurnBlock).turnMetrics
        assertNotNull(updatedMetrics)
        assertEquals(98.4, updatedMetrics!!.tokensPerSec, 0.05)

        // 7. Outer flag change (isSessionRunning true -> false) with identical timeline ref MUST invalidate cache.
        val afterStopped = resolveCachedInterleavedTimelineItems(
            timeline = mutatedTurnMetrics,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = false,
        )
        assertNotSame(afterTurnMetrics, afterStopped)

        // 8. Error payload addition invalidates cache immediately.
        val withErr = mutatedTurnMetrics.copy(
            lastError = SessionErrorPayload(
                error = RPCError(errorCode = ProtocolConstants.ERR_RELAY_UNREACHABLE, message = "offline"),
                recoverable = true,
            ),
        )
        val afterErr = resolveCachedInterleavedTimelineItems(
            timeline = withErr,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = diff,
            isSessionRunning = false,
        )
        assertNotSame(afterStopped, afterErr)
        assertTrue(afterErr.last() is TimelineDisplayItem.SessionErrorItem)
    }

    @Test
    fun `buildInterleavedTimelineItems resolves 100 chained peer reply messages accurately in O(P)`() {
        val peerCount = 100
        val sessions = listOf(
            Session(
                id = "sess-alpha",
                title = "Alpha",
                harness = ProtocolConstants.HARNESS_CODEX,
                sourceContext = SessionSourceContext(branch = "feat/alpha"),
            ),
            Session(
                id = "sess-beta",
                title = "Beta",
                harness = ProtocolConstants.HARNESS_OMP,
                sourceContext = SessionSourceContext(branch = "feat/beta"),
            ),
        )
        val presences = mapOf(
            "sess-alpha" to PeerPresence(
                sessionId = "sess-alpha",
                title = "Alpha",
                harness = ProtocolConstants.HARNESS_CODEX,
                branch = "feat/alpha",
            ),
            "sess-beta" to PeerPresence(
                sessionId = "sess-beta",
                title = "Beta",
                harness = ProtocolConstants.HARNESS_OMP,
                branch = "feat/beta",
            ),
        )

        val peerMessages = ArrayList<PeerMessage>(peerCount)
        for (i in 0 until peerCount) {
            val fromAlpha = i % 2 == 0
            peerMessages += PeerMessage(
                id = "pm-$i",
                projectId = "proj-1",
                fromSessionId = if (fromAlpha) "sess-alpha" else "sess-beta",
                toSessionId = if (fromAlpha) "sess-beta" else "sess-alpha",
                kind = if (i == 0) ProtocolConstants.PEER_MSG_QUESTION else ProtocolConstants.PEER_MSG_ANSWER,
                replyToId = if (i == 0) "" else "pm-${i - 1}",
                body = "Peer message body #$i",
                deliveredSeq = (i + 1).toLong(),
                createdAt = "2026-12-13T08:00:00Z",
            )
        }

        // Also include a synthetic peer trigger message replying to pm-99.
        val synthTriggerPrompt = """
            <skein_peer_message id="pm-synth-100" from="sess-alpha" kind="answer" reply_to="pm-99">
            Synthetic reply to final peer message
            </skein_peer_message>
        """.trimIndent()

        val timeline = SessionTimeline(
            sessionId = "sess-beta",
            messages = listOf(
                TimelineMessage(
                    id = "u-synth-100",
                    seq = 101L,
                    turnId = "turn-synth",
                    role = ProtocolConstants.ROLE_USER,
                    content = synthTriggerPrompt,
                    timestamp = "2026-12-13T08:05:00Z",
                ),
            ),
            peerMessages = peerMessages,
        )

        val peerItems = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            peerPresences = presences,
            sessions = sessions,
            peerFallbackLabel = "Peer",
        ).filterIsInstance<TimelineDisplayItem.PeerMessageItem>()

        assertEquals(peerCount + 1, peerItems.size)
        assertEquals("", peerItems[0].replyToSender)
        assertEquals("", peerItems[0].replyToPreview)

        for (i in 1 until peerCount) {
            val item = peerItems[i]
            assertEquals("pm-$i", item.peerMessage.id)
            val parentFromAlpha = (i - 1) % 2 == 0
            val expectedTag = if (parentFromAlpha) "[Codex · feat/alpha]" else "[OMP · feat/beta]"
            assertEquals("Wrong replyToSender at index $i", expectedTag, item.replyToSender)
            assertEquals("Peer message body #${i - 1}", item.replyToPreview)
        }

        val synthItem = peerItems.last()
        assertEquals("pm-synth-100", synthItem.peerMessage.id)
        assertEquals("[OMP · feat/beta]", synthItem.replyToSender)
        assertEquals("Peer message body #99", synthItem.replyToPreview)
    }

    @Test
    fun `handleDeepLink skips redundant hydrateHost when session already has history and hydrates unhydrated sessions`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(id = "host-1", name = "dev", mode = ProtocolConstants.TRANSPORT_WSS, connected = true)
            val liveHost = HostState(host = host, activeMode = host.mode, phase = ProtocolConstants.PHASE_LIVE)
            val hydratedSession = Session(
                id = "sess-hydrated",
                hostId = host.id,
                projectId = "proj-1",
                title = "Hydrated thread",
                unread = true,
            )
            val unhydratedSession = Session(
                id = "sess-unhydrated",
                hostId = host.id,
                projectId = "proj-1",
                title = "Unhydrated thread",
            )
            val client = DeepLinkRecordingClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(liveHost),
                        sessions = linkedMapOf(
                            hydratedSession.id to hydratedSession,
                            unhydratedSession.id to unhydratedSession,
                        ),
                        timelines = mapOf(
                            hydratedSession.id to SessionTimeline(
                                sessionId = hydratedSession.id,
                                messages = listOf(
                                    TimelineMessage(id = "u-1", seq = 1L, turnId = "t-1", role = ProtocolConstants.ROLE_USER, content = "Hi"),
                                    TimelineMessage(id = "a-1", seq = 2L, turnId = "t-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Hello"),
                                ),
                            ),
                        ),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. Deep-link into already-hydrated session: navigates, clears unread, skips hydration.
            vm.handleDeepLink("skein://session/${hydratedSession.id}?host=${host.id}")
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertEquals(DetailRoute.ThreadTimeline(hydratedSession.id), vm.uiState.value.detailRoute)
            assertFalse(vm.uiState.value.sessions.first { it.id == hydratedSession.id }.unread)
            assertTrue("Expected zero hydrateHost calls for hydrated session", client.hydratedHosts.isEmpty())
            assertTrue("Expected zero hydrateSessionTimeline calls for hydrated session", client.hydratedTimelines.isEmpty())

            // 2. Deep-link into unhydrated session: triggers targeted hydrateSessionTimeline once.
            vm.handleDeepLink("skein://session/${unhydratedSession.id}?host=${host.id}")
            assertEquals(DetailRoute.ThreadTimeline(unhydratedSession.id), vm.uiState.value.detailRoute)
            assertTrue("Expected zero full-workspace hydrateHost calls for known unhydrated session", client.hydratedHosts.isEmpty())
            assertEquals(listOf(host.id to unhydratedSession.id), client.hydratedTimelines)

            vm.close()
        }

    @Test
    fun `resolvePrecomputedOrFallbackGroups uses precomputed groupedSessions without invoking provider and falls back when empty or mismatched`() {
        val sess = Session(
            id = "s-1",
            projectId = "proj-a",
            hostId = "host-1",
            title = "Perf test",
            harness = ProtocolConstants.HARNESS_CODEX,
        )
        val proj = Project(id = "proj-a", hostId = "host-1", name = "skein")
        val precomputedProjectGroups = listOf(
            SidebarGroup(
                key = "project:proj-a",
                kind = "project",
                label = "skein",
                projectId = "proj-a",
                sessionIds = listOf("s-1"),
                totalCount = 1,
            ),
        )

        var providerCalls = 0
        val provider: (SessionGroupMode, SessionSortOrder, String) -> List<SidebarGroup> = { mode, _, _ ->
            providerCalls++
            listOf(
                SidebarGroup(
                    key = "${mode.wireValue}:custom",
                    kind = if (mode == SessionGroupMode.PROJECTS) "project" else mode.wireValue,
                    label = "custom",
                    sessionIds = listOf("s-1"),
                    totalCount = 1,
                ),
            )
        }

        // 1. Precomputed groups matching groupMode return immediately with 0 provider calls.
        val freshState = SkeinUiState(
            projects = listOf(proj),
            sessions = listOf(sess),
            groupMode = SessionGroupMode.PROJECTS,
            groupedSessions = precomputedProjectGroups,
        )
        val resolvedFresh = resolvePrecomputedOrFallbackGroups(freshState, provider)
        assertSame(precomputedProjectGroups, resolvedFresh)
        assertEquals(0, providerCalls)

        // 2. Empty groupedSessions falls back to provider (e.g. unit test / custom provider).
        val emptyState = freshState.copy(groupedSessions = emptyList())
        val resolvedEmpty = resolvePrecomputedOrFallbackGroups(emptyState, provider)
        assertEquals(1, providerCalls)
        assertEquals("projects:custom", resolvedEmpty.single().key)

        // 3. Mismatched groupMode (stale project groups while mode is HARNESS) falls back cleanly.
        val staleModeState = freshState.copy(groupMode = SessionGroupMode.HARNESS)
        val resolvedStale = resolvePrecomputedOrFallbackGroups(staleModeState, provider)
        assertEquals(2, providerCalls)
        assertEquals("harness:custom", resolvedStale.single().key)

        // 4. Null provider + empty groupedSessions uses SidebarGroupingFallback cleanly.
        val resolvedFallback = resolvePrecomputedOrFallbackGroups(staleModeState.copy(groupedSessions = emptyList()), null)
        assertEquals(listOf("harness:codex"), resolvedFallback.map { it.key })
    }

    @Test
    fun `computeTimelineContentFingerprint and timelineProjectionCache invalidate on item collab and workLog subagent mutations with unchanged status`() {
        val sid = "sess-collab-fp-invalidation"
        val baseCollab = SubagentCollab(
            kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
            childSessionId = "child-1",
            role = "Researcher",
            harness = ProtocolConstants.HARNESS_AGY,
            displayName = "Researcher",
            phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
            conversationId = "conv-1",
            summary = "Investigating",
            brief = "Audit timeline cache behavior",
            briefSections = listOf(CollabBriefSection(kind = "task", heading = "Task", body = "Check cache")),
            subTasks = listOf(CollabSubTask(name = "s1", agent = "self", task = "Inspect A")),
            updates = listOf(CollabUpdate(text = "Step 1", at = "2026-12-26T04:00:00Z")),
            handoff = "",
            followUps = emptyList(),
            metrics = SubagentTelemetry(costUsd = 0.01, totalTokens = 100L, durationMs = 500L),
        )
        val baseSubMeta = SubagentRunMeta(
            childSessionId = "child-1",
            role = "Researcher",
            harness = ProtocolConstants.HARNESS_AGY,
            model = "gemini-4-neon",
            prompt = "Audit cache",
            finalReply = "",
            durationMs = 500L,
            usage = TokenUsage(inputTokens = 80L, outputTokens = 20L),
        )
        val baseItem = ActivityItem(
            id = "sa-1",
            turnId = "turn-1",
            seq = 2L,
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            name = "invoke_subagent",
            title = "Researcher",
            status = "done",
            active = false,
            updatedAt = "2026-12-26T04:00:00Z",
            collab = baseCollab,
        )
        val fillerTailItem = ActivityItem(
            id = "tc-tail-1",
            turnId = "turn-2",
            seq = 5L,
            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
            name = "read_file",
            title = "tail-1",
            status = "done",
        )
        val fillerTailItem2 = ActivityItem(
            id = "tc-tail-2",
            turnId = "turn-2",
            seq = 6L,
            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
            name = "read_file",
            title = "tail-2",
            status = "done",
        )
        val baseTl = SessionTimeline(
            sessionId = sid,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "Go"),
                TimelineMessage(id = "a1", seq = 3L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Running"),
                TimelineMessage(id = "u2", seq = 4L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Next"),
            ),
            workLog = listOf(
                WorkLogPayload(
                    entryId = "sa-1",
                    turnId = "turn-1",
                    seq = 2L,
                    kind = "subagent",
                    title = "Researcher",
                    summary = "Investigating",
                    status = "done",
                    subagent = baseSubMeta,
                ),
            ),
            activitySummary = ActivitySummaryFallback.fromItems(listOf(baseItem, fillerTailItem, fillerTailItem2)),
        )

        val baseFp = computeTimelineContentFingerprint(baseTl)
        val cachedBase = resolveCachedInterleavedTimelineItems(
            timeline = baseTl,
            sessionId = sid,
            sessionHarness = ProtocolConstants.HARNESS_AGY,
            isSessionRunning = true,
        )
        // Identical structural copy hits cache cleanly.
        val clonedBase = baseTl.copy(
            activitySummary = baseTl.activitySummary!!.copy(
                items = baseTl.activitySummary!!.items.map { it.copy(collab = it.collab?.copy()) },
            ),
        )
        assertEquals(baseFp, computeTimelineContentFingerprint(clonedBase))
        assertSame(
            cachedBase,
            resolveCachedInterleavedTimelineItems(
                timeline = clonedBase,
                sessionId = sid,
                sessionHarness = ProtocolConstants.HARNESS_AGY,
                isSessionRunning = true,
            ),
        )

        fun withCollab(mutated: SubagentCollab): SessionTimeline = baseTl.copy(
            activitySummary = ActivitySummaryFallback.fromItems(
                listOf(baseItem.copy(collab = mutated), fillerTailItem, fillerTailItem2),
            ),
        )

        val collabMutations = listOf(
            "phase" to baseCollab.copy(phase = ProtocolConstants.COLLAB_PHASE_REPORTED),
            "handoff" to baseCollab.copy(handoff = "Completed audit with 0 regressions."),
            "updates" to baseCollab.copy(updates = baseCollab.updates + CollabUpdate(text = "Step 2", at = "2026-12-26T04:01:00Z")),
            "followUps" to baseCollab.copy(followUps = listOf(CollabFollowUp(itemId = "fu-1", text = "Follow up"))),
            "displayName" to baseCollab.copy(displayName = "FixerAgent"),
            "brief" to baseCollab.copy(brief = "Audit timeline cache behavior!"),
            "briefSections" to baseCollab.copy(briefSections = listOf(CollabBriefSection(kind = "task", heading = "Task", body = "Check other"))),
            "subTasks" to baseCollab.copy(subTasks = listOf(CollabSubTask(name = "s1", agent = "self", task = "Inspect B"))),
            "metrics" to baseCollab.copy(metrics = baseCollab.metrics!!.copy(totalTokens = 250L, costUsd = 0.03)),
        )
        for ((label, mutatedCollab) in collabMutations) {
            val mutatedTl = withCollab(mutatedCollab)
            val mutatedFp = computeTimelineContentFingerprint(mutatedTl)
            assertFalse(
                "Expected TimelineContentFingerprint to change on collab.$label mutation (item.status stayed identical)",
                baseFp == mutatedFp,
            )
            val reprojected = resolveCachedInterleavedTimelineItems(
                timeline = mutatedTl,
                sessionId = sid,
                sessionHarness = ProtocolConstants.HARNESS_AGY,
                isSessionRunning = true,
            )
            assertNotSame("Expected cache invalidation on collab.$label mutation", cachedBase, reprojected)
        }

        // WorkLogPayload.subagent mutations with identical status/title/summary must also change fingerprint.
        val wlMutations = listOf(
            "finalReply" to baseSubMeta.copy(finalReply = "Final subagent reply"),
            "model" to baseSubMeta.copy(model = "gemini-4-pro"),
            "usage" to baseSubMeta.copy(usage = TokenUsage(inputTokens = 80L, outputTokens = 120L)),
        )
        for ((label, mutatedMeta) in wlMutations) {
            val mutatedTl = baseTl.copy(
                workLog = listOf(baseTl.workLog.single().copy(subagent = mutatedMeta)),
            )
            val mutatedFp = computeTimelineContentFingerprint(mutatedTl)
            assertFalse(
                "Expected TimelineContentFingerprint to change on workLog.subagent.$label mutation",
                baseFp == mutatedFp,
            )
        }
    }
}
