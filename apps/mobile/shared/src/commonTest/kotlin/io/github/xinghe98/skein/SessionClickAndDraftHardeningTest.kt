package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class SessionClickAndDraftHardeningTest {

    private class RecordingTrimClient(
        initialSnapshot: StateSnapshot,
        private val archivedList: List<Session> = emptyList(),
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
        override val issuedTokens: Flow<IssuedTokenEvent> = MutableSharedFlow<IssuedTokenEvent>().asSharedFlow()
        override val securityAlerts: Flow<SecurityAlertEvent> = MutableSharedFlow<SecurityAlertEvent>().asSharedFlow()

        val trimKeepSessionIds = mutableListOf<String?>()

        fun emitSnapshot(snapshot: StateSnapshot, isPartial: Boolean = false) {
            _state.value = ClientBridgeState(snapshot = snapshot, partial = isPartial)
        }

        override fun trimMemory() {
            trimKeepSessionIds += null
        }

        override fun trimMemory(keepSessionId: String?) {
            trimKeepSessionIds += keepSessionId
        }

        override suspend fun listSessions(
            hostId: String,
            projectId: String,
            includeArchived: Boolean,
        ): Result<List<Session>> = Result.success(
            if (includeArchived) _state.value.snapshot.sessions.values.toList() + archivedList else _state.value.snapshot.sessions.values.toList(),
        )

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())
        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
        override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
            Result.failure(UnsupportedOperationException())
        override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> =
            Result.success("m1")
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
            Result.success("m2")
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = true
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
            Result.success(Unit)
        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit
    }

    @Test
    fun discardSessionDraftAlwaysIncrementsDraftDiscardSeqEvenWithoutExistingDraft() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "h1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val project = Project(id = "p1", hostId = "h1", name = "skein")
            val sess = Session(id = "s-1", hostId = "h1", projectId = "p1", title = "Main")
            val client = RecordingTrimClient(
                StateSnapshot(
                    hosts = listOf(host),
                    projects = listOf(project),
                    sessions = mapOf(sess.id to sess),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            assertEquals(null, vm.uiState.value.draftDiscardSeqBySession["s-1"])
            vm.discardSessionDraft("s-1")
            assertEquals(1L, vm.uiState.value.draftDiscardSeqBySession["s-1"])

            vm.updateSessionDraft("s-1", "hello")
            assertNotNull(vm.uiState.value.sessionDrafts["s-1"])
            vm.discardSessionDraft("s-1")
            assertNull(vm.uiState.value.sessionDrafts["s-1"])
            assertEquals(2L, vm.uiState.value.draftDiscardSeqBySession["s-1"])

            // Discarding whitespace-only or already-cleared session still increments sequence.
            vm.discardSessionDraft("s-1")
            assertEquals(3L, vm.uiState.value.draftDiscardSeqBySession["s-1"])

            vm.close()
        }

    @Test
    fun onMemoryPressurePreservesOpenArchivedSessionForwardsKeepSidAndProtectsActiveDraft() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "h1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val project = Project(id = "p1", hostId = "h1", name = "skein")
            val activeLive = Session(id = "s-live", hostId = "h1", projectId = "p1", title = "Live")
            val archivedOpen = Session(id = "s-arch-open", hostId = "h1", projectId = "p1", title = "Archived Open", archived = true)
            val archivedOther = Session(id = "s-arch-other", hostId = "h1", projectId = "p1", title = "Archived Other", archived = true)
            val snap = StateSnapshot(
                hosts = listOf(host),
                projects = listOf(project),
                sessions = mapOf(activeLive.id to activeLive),
                timelines = mapOf(
                    activeLive.id to SessionTimeline(
                        sessionId = activeLive.id,
                        messages = listOf(TimelineMessage(id = "m-live", content = "live-msg")),
                    ),
                    archivedOpen.id to SessionTimeline(
                        sessionId = archivedOpen.id,
                        messages = listOf(TimelineMessage(id = "m-arch", content = "arch-msg")),
                    ),
                ),
            )
            val client = RecordingTrimClient(
                initialSnapshot = snap,
                archivedList = listOf(archivedOpen, archivedOther),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.refreshArchivedSessions()
            advanceUntilIdle()
            assertEquals(2, vm.uiState.value.archivedSessions.size)

            vm.openThread(archivedOpen.id)
            vm.updateSessionDraft(archivedOpen.id, "reply in archived session")
            vm.updateSessionDraft(archivedOther.id, "draft in closed archived session")

            vm.onMemoryPressure(severe = true)
            assertEquals(listOf(archivedOpen.id), vm.uiState.value.archivedSessions.map { it.id })
            assertEquals(listOf<String?>(archivedOpen.id), client.trimKeepSessionIds)
            assertEquals(
                "arch-msg",
                vm.uiState.value.timelines[archivedOpen.id]?.messages?.singleOrNull()?.content,
            )
            assertTrue(vm.uiState.value.timelines[activeLive.id]?.messages.isNullOrEmpty())

            // Subsequent full snapshot without archivedOpen in active sessions or archivedSessions
            // must NEVER prune the draft for the currently open detail session.
            client.emitSnapshot(snap.copy(sessions = mapOf(activeLive.id to activeLive.copy(updatedAt = "2027-01-02T00:00:00Z"))))
            assertEquals(
                "reply in archived session",
                vm.uiState.value.sessionDrafts[archivedOpen.id]?.text,
            )
            assertFalse(archivedOpen.id !in vm.uiState.value.sessionDrafts)

            // Also verify draft survives even when open archived session is absent from archivedSessions.
            vm.onMemoryPressure(severe = false)
            assertEquals(listOf<String?>(archivedOpen.id, archivedOpen.id), client.trimKeepSessionIds)

            vm.close()
        }

    @Test
    fun mergeOlderHydratedHistoryHandlesLargeBlankIdTimelinesWithoutDuplicates() {
        val count = 1_500
        val olderMsgs = (0 until count).map { idx ->
            TimelineMessage(id = "", clientMsgId = "", seq = (idx + 1).toLong(), turnId = "t-old", content = "old-$idx")
        }
        val overlapMsgs = listOf(
            TimelineMessage(id = "", clientMsgId = "", seq = 0L, turnId = "t-shared", content = "dup-content"),
            TimelineMessage(id = "", clientMsgId = "", seq = 0L, turnId = "t-shared", content = "dup-content"),
        )
        val snapMsgs = (count until count + 200).map { idx ->
            TimelineMessage(id = "", clientMsgId = "", seq = (idx + 1).toLong(), turnId = "t-new", content = "new-$idx")
        } + TimelineMessage(id = "", clientMsgId = "", seq = 0L, turnId = "t-shared", content = "dup-content")

        val olderThoughts = (0 until 500).map { idx ->
            ThoughtBlock(thoughtId = "", seq = (idx + 1).toLong(), turnId = "t-old", content = "th-$idx")
        } + ThoughtBlock(thoughtId = "", seq = 0L, turnId = "t-shared", content = "th-dup")
        val snapThoughts = listOf(
            ThoughtBlock(thoughtId = "", seq = 0L, turnId = "t-shared", content = "th-dup"),
        )

        val olderTools = (0 until 500).map { idx ->
            ToolCallState(toolCallId = "", seq = (idx + 1).toLong(), turnId = "t-old", name = "tool-$idx")
        } + ToolCallState(toolCallId = "", seq = 0L, turnId = "t-shared", name = "tool-dup")
        val snapTools = listOf(
            ToolCallState(toolCallId = "", seq = 0L, turnId = "t-shared", name = "tool-dup"),
        )

        val olderWorkLogs = (0 until 500).map { idx ->
            WorkLogPayload(entryId = "", seq = (idx + 1).toLong(), turnId = "t-old", title = "wl-$idx")
        } + WorkLogPayload(entryId = "", seq = 0L, turnId = "t-shared", title = "wl-dup")
        val snapWorkLogs = listOf(
            WorkLogPayload(entryId = "", seq = 0L, turnId = "t-shared", title = "wl-dup"),
        )

        val olderItems = (0 until 500).map { idx ->
            ActivityItem(id = "", seq = (idx + 1).toLong(), turnId = "t-old", title = "item-$idx")
        } + ActivityItem(id = "", seq = 0L, turnId = "t-shared", title = "item-dup")
        val snapItems = listOf(
            ActivityItem(id = "", seq = 0L, turnId = "t-shared", title = "item-dup"),
        )

        val prevTl = SessionTimeline(
            sessionId = "s-large",
            messages = olderMsgs + overlapMsgs,
            thoughts = olderThoughts + ThoughtBlock(thoughtId = "", seq = 1L, turnId = "t-old", content = "th-0"),
            toolCalls = olderTools + ToolCallState(toolCallId = "", seq = 1L, turnId = "t-old", name = "tool-0"),
            workLog = olderWorkLogs + WorkLogPayload(entryId = "", seq = 1L, turnId = "t-old", title = "wl-0"),
            activitySummary = ActivitySummary(items = olderItems + ActivityItem(id = "", seq = 1L, turnId = "t-old", title = "item-0")),
        )
        val snapTl = SessionTimeline(
            sessionId = "s-large",
            messages = snapMsgs,
            thoughts = snapThoughts,
            toolCalls = snapTools,
            workLog = snapWorkLogs,
            activitySummary = ActivitySummary(items = snapItems),
            timelineIncomplete = true,
        )

        val merged = SkeinAppViewModel.mergeOlderHydratedHistory(prevTl, snapTl)
        assertNotNull(merged)
        assertEquals(count + snapMsgs.size, merged.messages.size)
        assertEquals(1, merged.messages.count { it.content == "dup-content" })
        assertEquals(500 + snapThoughts.size, merged.thoughts.size)
        assertEquals(1, merged.thoughts.count { it.content == "th-dup" })
        assertEquals(500 + snapTools.size, merged.toolCalls.size)
        assertEquals(1, merged.toolCalls.count { it.name == "tool-dup" })
        assertEquals(500 + snapWorkLogs.size, merged.workLog.size)
        assertEquals(1, merged.workLog.count { it.title == "wl-dup" })
        val mergedItems = merged.activitySummary?.items.orEmpty()
        assertEquals(500 + snapItems.size, mergedItems.size)
        assertEquals(1, mergedItems.count { it.title == "item-dup" })
    }
}
