package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.SubagentRunMeta
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.buildActiveSubagentsByParent
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.protocol.resolveActiveSubagentsForParent
import io.github.xinghe98.skein.protocol.rollupParentActiveSubagents
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.state.matchesSessionFilter
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.locateSubagentBlockInTimeline
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ActiveSubagentsParityTest {

    private class FakeSubagentMobileClient(
        initialSnapshot: StateSnapshot,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())

        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
        override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
            Result.success(SessionDigest(sessionId = sessionId))

        override suspend fun startTurn(
            hostId: String,
            sessionId: String,
            prompt: String,
            clientMsgId: String,
        ): Result<String> = Result.success("turn-1")

        override suspend fun steerTurn(
            hostId: String,
            sessionId: String,
            turnId: String,
            instruction: String,
            clientMsgId: String,
        ): Result<String> = Result.success(turnId)

        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = true
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> =
            Result.success(Unit)

        override suspend fun respondApproval(
            hostId: String,
            sessionId: String,
            approvalId: String,
            decision: String,
            note: String,
        ): Result<Unit> = Result.success(Unit)

        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())

        override fun close() = Unit
    }

    @Test
    fun `deduplicates colleague cards and rolls up idle parent with running ephemeral child`() {
        val parentId = "sess_parent"
        val childId = "sess_child_agy"

        val parent = Session(
            id = parentId,
            hostId = "local",
            projectId = "proj1",
            title = "Review project",
            harness = ProtocolConstants.HARNESS_DROID,
            status = ProtocolConstants.SESSION_IDLE,
            updatedAt = "2026-12-18T01:00:00Z",
        )
        val child = Session(
            id = childId,
            parentSessionId = parentId,
            hostId = "local",
            projectId = "proj1",
            title = "自动寻边裁剪修复",
            harness = ProtocolConstants.HARNESS_AGY,
            model = "gemini-4-neon",
            reasoningEffort = "high",
            ephemeral = true,
            status = ProtocolConstants.SESSION_RUNNING,
            createdAt = "2026-12-18T00:59:40Z",
            updatedAt = "2026-12-18T01:00:00Z",
        )
        val parentTimeline = SessionTimeline(
            sessionId = parentId,
            workLog = listOf(
                WorkLogPayload(
                    entryId = "peer_spawn_$childId",
                    kind = "subagent",
                    title = "自动寻边裁剪修复",
                    status = "running",
                    subagent = SubagentRunMeta(
                        childSessionId = childId,
                        harness = ProtocolConstants.HARNESS_AGY,
                        model = "gemini-4-neon",
                        reasoningEffort = "high",
                        ephemeral = true,
                    ),
                ),
                WorkLogPayload(
                    entryId = "peer_wait_$childId",
                    kind = "subagent",
                    title = "自动寻边裁剪修复",
                    status = "running",
                    subagent = SubagentRunMeta(
                        childSessionId = childId,
                        harness = ProtocolConstants.HARNESS_AGY,
                        model = "gemini-4-neon",
                        ephemeral = true,
                    ),
                ),
            ),
        )
        val presences = mapOf(
            childId to PeerPresence(
                sessionId = childId,
                status = ProtocolConstants.SESSION_RUNNING,
                currentIntent = "Fixing autocrop edge detection",
            ),
        )
        val snap = StateSnapshot(
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "local", name = "local", mode = ProtocolConstants.TRANSPORT_LOCAL),
                    activeMode = ProtocolConstants.TRANSPORT_LOCAL,
                    phase = ProtocolConstants.PHASE_LIVE,
                ),
            ),
            projects = listOf(Project(id = "proj1", hostId = "local", name = "skein")),
            sessions = mapOf(parentId to parent, childId to child),
            timelines = mapOf(parentId to parentTimeline),
            peerPresences = presences,
        )

        // Parent's OWN turn must remain idle (keeps Composer Send/Steer/Stop accurate).
        assertFalse(
            "Parent own turn should remain idle while only child subagent runs",
            isSessionEffectivelyRunning(parent, parentTimeline),
        )

        // Two colleague entries referencing childId collapse to exactly 1 ActiveSubagentItem.
        val items = resolveActiveSubagentsForParent(
            parentId = parentId,
            sessions = listOf(parent, child),
            timelines = mapOf(parentId to parentTimeline),
            approvals = emptyList(),
            peerPresences = presences,
        )
        assertEquals(1, items.size)
        assertEquals(childId, items[0].childSessionId)
        assertEquals(ProtocolConstants.HARNESS_AGY, items[0].harness)
        assertEquals("gemini-4-neon", items[0].model)
        assertEquals("high", items[0].reasoningEffort)
        assertEquals("Fixing autocrop edge detection", items[0].activityDetail)
        assertTrue(items[0].ephemeral)
        assertFalse(items[0].waitingApproval)

        // SidebarGroupingFallback (STATUS + ATTENTION), LocalPresenterRules, and SkeinUiState roll parent up to working.
        val statusGroups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.STATUS,
            sortOrder = SessionSortOrder.UPDATED,
        )
        assertEquals(1, statusGroups.size)
        assertEquals(ProtocolConstants.SIDEBAR_STATUS_WORKING, statusGroups[0].label)
        assertEquals(listOf(parentId), statusGroups[0].sessionIds)

        val attentionBuckets = LocalPresenterRules.buildAttentionBuckets(snap)
        assertEquals(listOf(parentId), attentionBuckets.working.map { it.sessionId })

        val liveActivity = LocalPresenterRules.computeLiveActivityState(snap)
        assertTrue(liveActivity.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_RUNNING, liveActivity.status)
        assertEquals(1, liveActivity.runningSessionCount)

        val uiState = SkeinUiState(
            hosts = snap.hosts,
            projects = snap.projects,
            sessions = listOf(parent, child),
            timelines = snap.timelines,
            peerPresences = presences,
            sessionFilter = SessionFilter.RUNNING,
        )
        assertEquals(listOf(parentId), uiState.workingSessions.map { it.id })
        assertEquals(listOf(parentId), uiState.filteredSessions.map { it.id })
        assertTrue(uiState.settledSessions.isEmpty())

        val activeByParent = buildActiveSubagentsByParent(
            sessions = listOf(parent, child),
            timelines = snap.timelines,
            approvals = emptyList(),
            peerPresences = presences,
        )
        val rollup = rollupParentActiveSubagents(activeByParent, parentId)
        assertTrue(matchesSessionFilter(parent, SessionFilter.RUNNING, parentTimeline, rollup))
        assertFalse(matchesSessionFilter(parent, SessionFilter.IDLE, parentTimeline, rollup))
    }

    @Test
    fun `settled child overrides stale running parent WorkLog with zero ghost items`() {
        val parentId = "sess_parent"
        val childId = "sess_child_done"

        val parent = Session(
            id = parentId,
            status = ProtocolConstants.SESSION_IDLE,
            updatedAt = "2026-12-18T01:00:00Z",
        )
        val child = Session(
            id = childId,
            parentSessionId = parentId,
            title = "Finished child",
            ephemeral = true,
            status = ProtocolConstants.SESSION_IDLE,
            updatedAt = "2026-12-18T01:00:00Z",
        )
        val parentTimeline = SessionTimeline(
            sessionId = parentId,
            workLog = listOf(
                WorkLogPayload(
                    entryId = "peer_spawn_$childId",
                    kind = "subagent",
                    title = "Finished child",
                    status = "running", // stale/lagging worklog entry
                    subagent = SubagentRunMeta(
                        childSessionId = childId,
                        ephemeral = true,
                    ),
                ),
            ),
        )

        val items = resolveActiveSubagentsForParent(
            parentId = parentId,
            sessions = listOf(parent, child),
            timelines = mapOf(parentId to parentTimeline),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertTrue("Settled child must never appear as ghost active subagent: $items", items.isEmpty())
    }

    @Test
    fun `waiting approval child is prioritized first and rolls up parent into needs_you`() {
        val parentId = "sess_parent"
        val runningId = "sess_child_run"
        val waitingId = "sess_child_wait"

        val parent = Session(
            id = parentId,
            status = ProtocolConstants.SESSION_IDLE,
            updatedAt = "2026-12-18T01:00:00Z",
        )
        val runningChild = Session(
            id = runningId,
            parentSessionId = parentId,
            title = "Running child",
            harness = ProtocolConstants.HARNESS_CODEX,
            ephemeral = true,
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-18T01:00:00Z",
        )
        val waitingChild = Session(
            id = waitingId,
            parentSessionId = parentId,
            title = "Approval child",
            harness = ProtocolConstants.HARNESS_AGY,
            ephemeral = true,
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            unreadApprovals = 1,
            updatedAt = "2026-12-18T00:59:55Z",
        )
        val childApproval = ApprovalRequest(approvalId = "appr_1", sessionId = waitingId)

        val items = resolveActiveSubagentsForParent(
            parentId = parentId,
            sessions = listOf(parent, runningChild, waitingChild),
            timelines = emptyMap(),
            approvals = listOf(childApproval),
            peerPresences = emptyMap(),
        )
        assertEquals(2, items.size)
        assertEquals(waitingId, items[0].childSessionId)
        assertTrue(items[0].waitingApproval)
        assertEquals(1, items[0].pendingApprovalCount)
        assertEquals(runningId, items[1].childSessionId)
        assertFalse(items[1].waitingApproval)

        val snap = StateSnapshot(
            sessions = mapOf(
                parentId to parent,
                runningId to runningChild,
                waitingId to waitingChild,
            ),
            approvals = mapOf(waitingId to listOf(childApproval)),
        )
        val statusGroups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.STATUS,
            sortOrder = SessionSortOrder.UPDATED,
        )
        assertEquals(1, statusGroups.size)
        assertEquals(ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU, statusGroups[0].label)
        assertEquals(listOf(parentId), statusGroups[0].sessionIds)

        val uiState = SkeinUiState(
            sessions = listOf(parent, runningChild, waitingChild),
            approvals = listOf(childApproval),
            sessionFilter = SessionFilter.NEEDS_APPROVAL,
        )
        assertEquals(listOf(parentId), uiState.needsYouSessions.map { it.id })
        assertEquals(listOf(parentId), uiState.filteredSessions.map { it.id })
        assertTrue(uiState.workingSessions.isEmpty())
    }

    @Test
    fun `in-harness subagent resolves without childSessionId and locates its AssistantTurnBlock`() {
        val parentId = "sess_parent"
        val parent = Session(id = parentId, status = ProtocolConstants.SESSION_RUNNING)
        val itemId = "subagent_research_1"
        val parentTimeline = SessionTimeline(
            sessionId = parentId,
            activitySummary = ActivitySummary(
                subagentCount = 1,
                totalCount = 1,
                activeCount = 1,
                items = listOf(
                    ActivityItem(
                        id = itemId,
                        turnId = "turn-2",
                        category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                        title = "Codebase Researcher",
                        status = "running",
                        active = true,
                        collab = SubagentCollab(
                            kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                            displayName = "Codebase Researcher",
                            phase = ProtocolConstants.COLLAB_PHASE_WORKING,
                            summary = "Auditing mobile parity hooks",
                        ),
                    ),
                ),
            ),
        )

        val active = resolveActiveSubagentsForParent(
            parentId = parentId,
            sessions = listOf(parent),
            timelines = mapOf(parentId to parentTimeline),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertEquals(1, active.size)
        assertEquals("", active[0].childSessionId)
        assertEquals(itemId, active[0].sourceItemId)
        assertEquals("Codebase Researcher", active[0].title)
        assertEquals("Auditing mobile parity hooks", active[0].activityDetail)

        val timelineBlocks = listOf(
            TimelineDisplayItem.AssistantTurnBlock(
                key = "asst-turn-1",
                turnId = "turn-1",
                harness = ProtocolConstants.HARNESS_CODEX,
                message = null,
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                isStreaming = false,
                isSyntheticPlaceholder = false,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
            ),
            TimelineDisplayItem.AssistantTurnBlock(
                key = "asst-turn-2",
                turnId = "turn-2",
                harness = ProtocolConstants.HARNESS_CODEX,
                message = null,
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                isStreaming = true,
                isSyntheticPlaceholder = false,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
                activitySummary = parentTimeline.activitySummary!!,
            ),
        )
        val located = locateSubagentBlockInTimeline(timelineBlocks, active[0])
        assertNotNull(located)
        assertEquals(1 to itemId, located)
    }

    @Test
    fun `closeDetail from ephemeral child returns smoothly to parent thread while regular thread returns to list`() =
        runTest(UnconfinedTestDispatcher()) {
            val parentId = "sess_parent"
            val childId = "sess_ephemeral_child"

            val parent = Session(
                id = parentId,
                hostId = "host-1",
                projectId = "proj-1",
                title = "Parent Thread",
                harness = ProtocolConstants.HARNESS_DROID,
                status = ProtocolConstants.SESSION_IDLE,
                ephemeral = false,
            )
            val ephemeralChild = Session(
                id = childId,
                parentSessionId = parentId,
                hostId = "host-1",
                projectId = "proj-1",
                title = "Spawned Antigravity Worker",
                harness = ProtocolConstants.HARNESS_AGY,
                status = ProtocolConstants.SESSION_RUNNING,
                ephemeral = true,
            )
            val snap = StateSnapshot(
                hosts = listOf(
                    HostState(
                        host = HostInfo(id = "host-1", name = "Workstation", connected = true),
                        phase = ProtocolConstants.PHASE_LIVE,
                    ),
                ),
                projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein")),
                sessions = mapOf(parentId to parent, childId to ephemeralChild),
            )
            val client = FakeSubagentMobileClient(snap)
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. Open ephemeral child thread and press Back -> lands directly on parent thread.
            vm.openThread(childId)
            assertEquals(DetailRoute.ThreadTimeline(childId), vm.uiState.value.detailRoute)

            vm.closeDetail()
            assertEquals(DetailRoute.ThreadTimeline(parentId), vm.uiState.value.detailRoute)

            // 2. Press Back again from non-ephemeral parent thread -> returns to Sessions list (null).
            vm.closeDetail()
            assertNull(vm.uiState.value.detailRoute)

            vm.close()
        }

    @Test
    fun `compacted mobile snapshot prefers canonical activitySummary over stripped toolCalls and handles dispatched phase 1 to 1 with Go`() {
        val parentId = "sess_parent_compact"
        val runningParent = Session(
            id = parentId,
            hostId = "local",
            projectId = "proj1",
            title = "Parent",
            harness = ProtocolConstants.HARNESS_AGY,
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-26T04:00:00Z",
        )
        val idleParent = runningParent.copy(status = ProtocolConstants.SESSION_IDLE)

        // Simulate CompactSnapshotForMobile output: toolCalls has stripped input=null and output="",
        // while canonical activitySummary preserves full SubagentCollab metadata and dispatched/working phases.
        val compactedTimeline = SessionTimeline(
            sessionId = parentId,
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Run subagents",
                ),
            ),
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "call_working",
                    seq = 2L,
                    turnId = "turn-1",
                    name = "invoke_subagent",
                    kind = "subagent",
                    input = null,
                    output = "",
                    status = "running",
                ),
                ToolCallState(
                    toolCallId = "call_dispatched",
                    seq = 3L,
                    turnId = "turn-1",
                    name = "invoke_subagent",
                    kind = "subagent",
                    input = null,
                    output = "",
                    status = "done",
                ),
            ),
            activitySummary = ActivitySummary(
                subagentCount = 2,
                totalCount = 2,
                activeCount = 1,
                items = listOf(
                    ActivityItem(
                        id = "call_working",
                        turnId = "turn-1",
                        seq = 2L,
                        category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                        name = "invoke_subagent",
                        title = "Codebase Researcher",
                        status = "running",
                        active = true,
                        collab = SubagentCollab(
                            kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                            role = "Codebase Researcher",
                            displayName = "Codebase Researcher",
                            modelDisplay = "Gemini Pro",
                            phase = ProtocolConstants.COLLAB_PHASE_WORKING,
                            summary = "Auditing snapshot compaction",
                            brief = "Inspect active subagent projection",
                        ),
                    ),
                    ActivityItem(
                        id = "call_dispatched",
                        turnId = "turn-1",
                        seq = 3L,
                        category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                        name = "invoke_subagent",
                        title = "Mobile Fixer",
                        status = "done",
                        active = false,
                        collab = SubagentCollab(
                            kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                            role = "Mobile Fixer",
                            displayName = "Mobile Fixer",
                            modelDisplay = "Gemini Pro",
                            phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                            conversationId = "conv_disp_1",
                            summary = "Fixing timeline cache",
                            brief = "Update fingerprint hashing",
                        ),
                    ),
                ),
            ),
        )

        // 1. Running parent on Turn 1 -> both working and dispatched survive with full metadata.
        val activeRunning = resolveActiveSubagentsForParent(
            parentId = parentId,
            sessions = listOf(runningParent),
            timelines = mapOf(parentId to compactedTimeline),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertEquals(2, activeRunning.size)
        val bySource = activeRunning.associateBy { it.sourceItemId }
        assertEquals("Codebase Researcher", bySource.getValue("call_working").title)
        assertEquals("Codebase Researcher", bySource.getValue("call_working").role)
        assertEquals("Gemini Pro", bySource.getValue("call_working").model)
        assertEquals("Mobile Fixer", bySource.getValue("call_dispatched").title)
        assertEquals("Mobile Fixer", bySource.getValue("call_dispatched").role)
        assertEquals("Fixing timeline cache", bySource.getValue("call_dispatched").activityDetail)

        // 2. Idle parent -> dispatched item settles (never produces ghost badge); working-only item checked separately.
        val dispatchedOnlyTimeline = compactedTimeline.copy(
            toolCalls = listOf(compactedTimeline.toolCalls[1]),
            activitySummary = ActivitySummary(
                subagentCount = 1,
                totalCount = 1,
                items = listOf(compactedTimeline.activitySummary!!.items[1]),
            ),
        )
        val activeIdle = resolveActiveSubagentsForParent(
            parentId = parentId,
            sessions = listOf(idleParent),
            timelines = mapOf(parentId to dispatchedOnlyTimeline),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertTrue("Idle parent must never emit ghost dispatched badge: $activeIdle", activeIdle.isEmpty())

        // 3. Turn 1 marked Completed while parent is running -> dispatched settles.
        val completedTurn1Tl = dispatchedOnlyTimeline.copy(
            turns = mapOf("turn-1" to TurnSummary(turnId = "turn-1", completed = true)),
        )
        assertTrue(
            resolveActiveSubagentsForParent(
                parentId = parentId,
                sessions = listOf(runningParent),
                timelines = mapOf(parentId to completedTurn1Tl),
                approvals = emptyList(),
                peerPresences = emptyMap(),
            ).isEmpty(),
        )

        // 4. Turn 2 starts while Turn 1 Completed flag wasn't set yet (sequenced + unsequenced legacy worklog):
        //    Turn 1 dispatched must NOT resurrect, Turn 2 dispatched IS active.
        val turn2DispatchedItem = ActivityItem(
            id = "call_dispatched_t2",
            turnId = "turn-2",
            seq = 11L,
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            name = "invoke_subagent",
            title = "Turn 2 Verifier",
            status = "done",
            active = false,
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                role = "Turn 2 Verifier",
                displayName = "Turn 2 Verifier",
                phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                summary = "Running tests",
            ),
        )
        val turn2SeqTl = dispatchedOnlyTimeline.copy(
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "First"),
                TimelineMessage(id = "a1", seq = 4L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Done"),
                TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Second"),
            ),
            workLog = listOf(
                WorkLogPayload(entryId = "wl-legacy", turnId = "turn-1", seq = 0L, kind = "tool", title = "Legacy", status = "done"),
            ),
            activitySummary = ActivitySummary(
                subagentCount = 2,
                totalCount = 2,
                items = listOf(dispatchedOnlyTimeline.activitySummary!!.items.single(), turn2DispatchedItem),
            ),
        )
        val activeTurn2 = resolveActiveSubagentsForParent(
            parentId = parentId,
            sessions = listOf(runningParent),
            timelines = mapOf(parentId to turn2SeqTl),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertEquals(listOf("call_dispatched_t2"), activeTurn2.map { it.sourceItemId })

        // 5. Turn 2 starts with Seq == 0 everywhere (tail-order fallback) and no Turn 2 tool calls yet:
        //    Turn 1 dispatched must NOT resurrect.
        val turn2UnseqTl = SessionTimeline(
            sessionId = parentId,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 0L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "First"),
                TimelineMessage(id = "a1", seq = 0L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Done"),
                TimelineMessage(id = "u2", seq = 0L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Second"),
            ),
            activitySummary = ActivitySummary(
                subagentCount = 1,
                totalCount = 1,
                items = listOf(dispatchedOnlyTimeline.activitySummary!!.items.single().copy(seq = 0L)),
            ),
        )
        assertTrue(
            resolveActiveSubagentsForParent(
                parentId = parentId,
                sessions = listOf(runningParent),
                timelines = mapOf(parentId to turn2UnseqTl),
                approvals = emptyList(),
                peerPresences = emptyMap(),
            ).isEmpty(),
        )

        // 6. Settled child session still overrides dispatched timeline entry even while parent runs.
        val settledChild = Session(
            id = "sess_child_settled",
            parentSessionId = parentId,
            ephemeral = true,
            status = ProtocolConstants.SESSION_IDLE,
        )
        val withChildTl = dispatchedOnlyTimeline.copy(
            activitySummary = ActivitySummary(
                subagentCount = 1,
                totalCount = 1,
                items = listOf(
                    dispatchedOnlyTimeline.activitySummary!!.items.single().let { it ->
                        it.copy(collab = it.collab!!.copy(childSessionId = settledChild.id))
                    },
                ),
            ),
        )
        assertTrue(
            resolveActiveSubagentsForParent(
                parentId = parentId,
                sessions = listOf(runningParent, settledChild),
                timelines = mapOf(parentId to withChildTl),
                approvals = emptyList(),
                peerPresences = emptyMap(),
            ).isEmpty(),
        )

        // 7. Unkeyed (blank turnId) dispatched subagent from Turn 1 (seq=2) must NOT resurrect
        //    on Turn 2 (minSeq=10) or after Turn 1 completes (maxSeq=3), while an unkeyed
        //    dispatched subagent emitted in Turn 2 (seq=11 >= 10) remains active.
        val unkeyedT1Item = dispatchedOnlyTimeline.activitySummary!!.items.single().copy(
            id = "call_unkeyed_t1",
            turnId = "",
            seq = 2L,
        )
        val unkeyedT2Item = turn2DispatchedItem.copy(
            id = "call_unkeyed_t2",
            turnId = "",
            seq = 11L,
        )
        val unkeyedTurn2Tl = SessionTimeline(
            sessionId = parentId,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "First"),
                TimelineMessage(id = "a1", seq = 3L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Done"),
                TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Second"),
            ),
            turns = mapOf("turn-1" to TurnSummary(turnId = "turn-1", completed = true)),
            activitySummary = ActivitySummary(
                subagentCount = 2,
                totalCount = 2,
                items = listOf(unkeyedT1Item, unkeyedT2Item),
            ),
        )
        val activeUnkeyedTurn2 = resolveActiveSubagentsForParent(
            parentId = parentId,
            sessions = listOf(runningParent),
            timelines = mapOf(parentId to unkeyedTurn2Tl),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertEquals(listOf("call_unkeyed_t2"), activeUnkeyedTurn2.map { it.sourceItemId })

        val unkeyedCompletedTurn1Tl = SessionTimeline(
            sessionId = parentId,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "First"),
                TimelineMessage(id = "a1", seq = 3L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Done"),
            ),
            turns = mapOf("turn-1" to TurnSummary(turnId = "turn-1", completed = true)),
            activitySummary = ActivitySummary(
                subagentCount = 1,
                totalCount = 1,
                items = listOf(unkeyedT1Item),
            ),
        )
        assertTrue(
            resolveActiveSubagentsForParent(
                parentId = parentId,
                sessions = listOf(runningParent),
                timelines = mapOf(parentId to unkeyedCompletedTurn1Tl),
                approvals = emptyList(),
                peerPresences = emptyMap(),
            ).isEmpty(),
        )
    }
}
