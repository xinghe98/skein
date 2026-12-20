package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.bridge.applyPatchedSessionStateToSessions
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SendTurnResult
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.WcagAaMinContrast
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.coroutines.CompletableDeferred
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
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ArchivedSessionsTest {

    private class FakeArchivedClient(
        initialSnapshot: StateSnapshot,
        initialArchived: List<Session>,
        var autoReactivateInSnapshot: Boolean = true,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        private val archivedStore = LinkedHashMap<String, Session>().apply {
            initialArchived.forEach { put(it.id, it.copy(archived = true)) }
        }
        val listSessionsCalls = mutableListOf<Triple<String, String, Boolean>>()
        val archiveCalls = mutableListOf<Pair<String, Boolean>>()
        val renameCalls = mutableListOf<Pair<String, String>>()
        val deleteCalls = mutableListOf<String>()
        val sendMessageCalls = mutableListOf<Triple<String, String, String>>() // sessionId, prompt, delivery
        val submitAnnotationsCalls = mutableListOf<Pair<String, String>>() // hostId, paramsJson
        val updatePlanCalls = mutableListOf<Triple<String, Boolean, Int>>() // sessionId, sendToAgent, stepsSize
        val hydrateTimelineCalls = mutableListOf<Pair<String, String>>() // hostId, sessionId
        val setSessionStateCalls = mutableListOf<Pair<String, Boolean?>>() // sessionId, unread
        val serverHistoricalTimelines = LinkedHashMap<String, SessionTimeline>()
        var sendMessageGate: CompletableDeferred<Unit>? = null
        var sendMessageFailure: Throwable? = null
        var hydrateTimelineGate: CompletableDeferred<Unit>? = null
        var emitIncompleteTimelineOnSend: Boolean = false
        private var nextGeneratedSeq: Long = 100L

        private fun reactivateInStore(sessionId: String) {
            val restored = archivedStore.remove(sessionId)?.copy(archived = false, pinned = false) ?: return
            if (autoReactivateInSnapshot) {
                _state.update { cur ->
                    cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to restored)))
                }
            } else {
                // Keep a copy in archivedStore only until remote snapshot catches up if needed;
                // test will invoke simulateRemoteUnarchive or inspect local promotion.
                archivedStore[sessionId] = restored.copy(archived = true)
            }
        }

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
            Result.success("cmsg-1")
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
            Result.success("cmsg-1")
        override suspend fun hydrateSessionTimeline(hostId: String, sessionId: String): Result<Unit> {
            hydrateTimelineCalls += hostId to sessionId
            hydrateTimelineGate?.await()
            val historical = serverHistoricalTimelines[sessionId] ?: return Result.success(Unit)
            _state.update { cur ->
                val liveTl = cur.snapshot.timelines[sessionId]
                val existingIds = historical.messages.map { it.id }.toSet()
                val liveNewer = liveTl?.messages.orEmpty().filter { it.id !in existingIds }
                val backfilled = (liveTl ?: historical).copy(
                    sessionId = sessionId,
                    messages = historical.messages + liveNewer,
                    thoughts = (historical.thoughts + liveTl?.thoughts.orEmpty())
                        .distinctBy { it.thoughtId.ifBlank { "${it.seq}:${it.content}" } },
                    toolCalls = (historical.toolCalls + liveTl?.toolCalls.orEmpty())
                        .distinctBy { it.toolCallId.ifBlank { "${it.seq}:${it.name}" } },
                    workLog = (historical.workLog + liveTl?.workLog.orEmpty())
                        .distinctBy { it.entryId.ifBlank { "${it.turnId}:${it.title}" } },
                    timelineIncomplete = false,
                )
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        timelines = cur.snapshot.timelines + (sessionId to backfilled),
                    ),
                )
            }
            return Result.success(Unit)
        }
        override suspend fun setSessionState(
            hostId: String,
            sessionId: String,
            unread: Boolean?,
            muted: Boolean?,
            pinned: Boolean?,
        ): Result<Session> {
            setSessionStateCalls += sessionId to unread
            val existingActive = _state.value.snapshot.sessions[sessionId]
            val existingArchived = archivedStore[sessionId]
            val base = existingActive ?: existingArchived
                ?: return Result.failure(IllegalStateException("Not found: $sessionId"))
            val updated = base.copy(
                unread = unread ?: base.unread,
                muted = muted ?: base.muted,
                pinned = if (base.archived) false else (pinned ?: base.pinned),
            )
            if (updated.archived) {
                archivedStore[sessionId] = updated
            }
            _state.update { cur ->
                val nextSessions = applyPatchedSessionStateToSessions(
                    currentSessions = cur.snapshot.sessions,
                    resolvedId = sessionId,
                    decodedSession = updated,
                    unread = unread,
                    muted = muted,
                    pinned = pinned,
                )
                if (nextSessions === cur.snapshot.sessions) {
                    cur
                } else {
                    cur.copy(snapshot = cur.snapshot.copy(sessions = nextSessions))
                }
            }
            return Result.success(updated)
        }
        override suspend fun sendMessage(
            hostId: String,
            sessionId: String,
            prompt: String,
            attachments: List<ContextAttachment>,
            annotations: List<InlineAnnotation>,
            delivery: String,
            clientMsgId: String,
        ): Result<SendTurnResult> {
            sendMessageCalls += Triple(sessionId, prompt, delivery)
            sendMessageGate?.await()
            sendMessageFailure?.let { return Result.failure(it) }
            val seq = nextGeneratedSeq++
            val turnId = "turn-$seq"
            val resolvedClientMsgId = clientMsgId.ifBlank { "cmsg-$seq" }
            if (emitIncompleteTimelineOnSend) {
                val newMsg = TimelineMessage(
                    id = "msg-$seq",
                    seq = seq,
                    turnId = turnId,
                    role = ProtocolConstants.ROLE_USER,
                    content = prompt,
                    clientMsgId = resolvedClientMsgId,
                    timestamp = "2026-12-16T12:00:00Z",
                )
                _state.update { cur ->
                    val restored = archivedStore.remove(sessionId)?.copy(archived = false, pinned = false)
                    val nextSessions = if (autoReactivateInSnapshot && restored != null) {
                        cur.snapshot.sessions + (sessionId to restored)
                    } else {
                        if (restored != null) {
                            archivedStore[sessionId] = restored.copy(archived = true)
                        }
                        cur.snapshot.sessions
                    }
                    val incompleteTl = SessionTimeline(
                        sessionId = sessionId,
                        messages = listOf(newMsg),
                        timelineIncomplete = true,
                    )
                    cur.copy(
                        snapshot = cur.snapshot.copy(
                            sessions = nextSessions,
                            timelines = cur.snapshot.timelines + (sessionId to incompleteTl),
                        ),
                    )
                }
            } else {
                reactivateInStore(sessionId)
            }
            val action = if (delivery == ProtocolConstants.DELIVERY_QUEUE) "queued" else "started"
            return Result.success(
                SendTurnResult(
                    sessionId = sessionId,
                    action = action,
                    turnId = turnId,
                    clientMsgId = resolvedClientMsgId,
                ),
            )
        }
        override suspend fun submitAnnotationsJSON(hostId: String, paramsJson: String): Result<Unit> {
            submitAnnotationsCalls += hostId to paramsJson
            val sid = Regex("\"session_id\"\\s*:\\s*\"([^\"]+)\"").find(paramsJson)?.groupValues?.getOrNull(1).orEmpty()
            if (sid.isNotBlank()) {
                reactivateInStore(sid)
            }
            return Result.success(Unit)
        }
        override suspend fun updatePlan(
            hostId: String,
            sessionId: String,
            steps: List<PlanStep>,
            sendToAgent: Boolean,
            note: String,
        ): Result<Unit> {
            updatePlanCalls += Triple(sessionId, sendToAgent, steps.size)
            if (sendToAgent) {
                reactivateInStore(sessionId)
            }
            return Result.success(Unit)
        }
        override suspend fun setSessionHarnessWithEffort(
            hostId: String,
            sessionId: String,
            harness: String,
            model: String,
            reasoningEffort: String,
        ): Result<Session> {
            val existing = _state.value.snapshot.sessions[sessionId] ?: archivedStore[sessionId]
                ?: return Result.failure(IllegalStateException("Not found: $sessionId"))
            val updated = existing.copy(
                harness = harness.ifBlank { existing.harness },
                model = model.ifBlank { existing.model },
                reasoningEffort = reasoningEffort,
            )
            if (_state.value.snapshot.sessions.containsKey(sessionId)) {
                _state.update { cur ->
                    cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated)))
                }
            } else {
                archivedStore[sessionId] = updated
            }
            return Result.success(updated)
        }
        override suspend fun setSessionModelWithEffort(
            hostId: String,
            sessionId: String,
            model: String,
            reasoningEffort: String,
        ): Result<Unit> {
            val existing = _state.value.snapshot.sessions[sessionId] ?: archivedStore[sessionId]
                ?: return Result.failure(IllegalStateException("Not found: $sessionId"))
            val updated = existing.copy(
                model = model.ifBlank { existing.model },
                reasoningEffort = reasoningEffort,
            )
            if (_state.value.snapshot.sessions.containsKey(sessionId)) {
                _state.update { cur ->
                    cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated)))
                }
            } else {
                archivedStore[sessionId] = updated
            }
            return Result.success(Unit)
        }
        override suspend fun listSessionCommands(hostId: String, sessionId: String) = Result.success(emptyList<io.github.xinghe98.skein.protocol.SlashCommand>())
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
            Result.success(Unit)
        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit

        override suspend fun listSessions(
            hostId: String,
            projectId: String,
            includeArchived: Boolean,
        ): Result<List<Session>> {
            listSessionsCalls += Triple(hostId, projectId, includeArchived)
            val active = _state.value.snapshot.sessions.values.filter {
                (hostId.isBlank() || it.hostId == hostId) && (projectId.isBlank() || it.projectId == projectId)
            }
            if (!includeArchived) return Result.success(active)
            val archived = archivedStore.values.filter {
                (hostId.isBlank() || it.hostId == hostId) && (projectId.isBlank() || it.projectId == projectId)
            }
            return Result.success(active + archived)
        }

        override suspend fun archiveSession(hostId: String, sessionId: String, archived: Boolean): Result<Unit> {
            archiveCalls += sessionId to archived
            if (archived) {
                val active = _state.value.snapshot.sessions[sessionId]
                if (active != null) {
                    archivedStore[sessionId] = active.copy(archived = true)
                    _state.update { cur ->
                        cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions - sessionId))
                    }
                }
            } else {
                val restored = archivedStore.remove(sessionId)?.copy(archived = false)
                if (restored != null) {
                    _state.update { cur ->
                        cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to restored)))
                    }
                }
            }
            return Result.success(Unit)
        }

        override suspend fun renameSession(hostId: String, sessionId: String, title: String): Result<Session> {
            renameCalls += sessionId to title
            val active = _state.value.snapshot.sessions[sessionId]
            if (active != null) {
                val next = active.copy(title = title)
                _state.update { cur ->
                    cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to next)))
                }
                return Result.success(next)
            }
            val arch = archivedStore[sessionId] ?: error("Not found: $sessionId")
            val next = arch.copy(title = title)
            archivedStore[sessionId] = next
            return Result.success(next)
        }

        override suspend fun deleteSession(hostId: String, sessionId: String): Result<Unit> {
            deleteCalls += sessionId
            archivedStore.remove(sessionId)
            _state.update { cur ->
                cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions - sessionId))
            }
            return Result.success(Unit)
        }

        fun simulateRemoteArchive(sessionId: String) {
            val active = _state.value.snapshot.sessions[sessionId] ?: return
            archivedStore[sessionId] = active.copy(archived = true)
            _state.update { cur ->
                cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions - sessionId))
            }
        }

        fun simulateRemoteUnarchive(sessionId: String) {
            val restored = archivedStore.remove(sessionId)?.copy(archived = false) ?: return
            _state.update { cur ->
                cur.copy(snapshot = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to restored)))
            }
        }

        fun emitSnapshotUpdate(transform: (StateSnapshot) -> StateSnapshot) {
            _state.update { cur -> cur.copy(snapshot = transform(cur.snapshot)) }
        }
    }

    @Test
    fun `openArchivedSessions fetches archived list without polluting active sessions and supports reactivate rename delete`() =
        runTest(UnconfinedTestDispatcher()) {
            val activeSess = Session(
                id = "sess-active-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Active Thread",
                updatedAt = "2026-12-12T10:00:00Z",
                archived = false,
            )
            val archivedOld = Session(
                id = "sess-arch-old",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Old Archived Thread",
                updatedAt = "2026-12-10T08:00:00Z",
                archived = true,
            )
            val archivedNew = Session(
                id = "sess-arch-new",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Recent Archived Thread",
                updatedAt = "2026-12-11T12:00:00Z",
                archived = true,
            )
            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    sessions = mapOf(activeSess.id to activeSess),
                ),
                initialArchived = listOf(archivedOld, archivedNew),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            // Open Archived Sessions view -> fetches archived sessions sorted by updatedAt desc
            actions.onOpenArchivedSessions()
            assertEquals(DetailRoute.ArchivedSessions, vm.uiState.value.detailRoute)
            assertFalse(vm.uiState.value.archivedSessionsLoading)
            assertEquals(listOf("sess-arch-new", "sess-arch-old"), vm.uiState.value.archivedSessions.map { it.id })
            // Active sessions remain strictly active-only
            assertEquals(listOf("sess-active-1"), vm.uiState.value.sessions.map { it.id })
            assertTrue(client.listSessionsCalls.any { it.first == "host-1" && it.third })

            // findSession resolves both active and archived sessions
            assertEquals("Active Thread", vm.uiState.value.findSession("sess-active-1")?.title)
            assertEquals("Recent Archived Thread", vm.uiState.value.findSession("sess-arch-new")?.title)

            // Renaming an archived session updates archivedSessions in place
            actions.onRenameSession("sess-arch-old", "Renamed Archived Thread")
            assertEquals("Renamed Archived Thread", vm.uiState.value.findSession("sess-arch-old")?.title)

            // Archiving an active session moves it into archivedSessions and closes its thread if open
            actions.onOpenThread("sess-active-1")
            assertEquals(DetailRoute.ThreadTimeline("sess-active-1"), vm.uiState.value.detailRoute)
            actions.onArchiveSession("sess-active-1", true)
            assertNull(vm.uiState.value.detailRoute)
            assertTrue(vm.uiState.value.archivedSessions.any { it.id == "sess-active-1" && it.archived })
            assertFalse(vm.uiState.value.sessions.any { it.id == "sess-active-1" })

            // Reactivating ("激活") an archived session removes it from archivedSessions and restores it into active sessions
            actions.onArchiveSession("sess-arch-new", false)
            assertFalse(vm.uiState.value.archivedSessions.any { it.id == "sess-arch-new" })
            assertTrue(vm.uiState.value.sessions.any { it.id == "sess-arch-new" && !it.archived })

            // Deleting an archived session removes it from archivedSessions
            actions.onDeleteSession("sess-arch-old")
            assertFalse(vm.uiState.value.archivedSessions.any { it.id == "sess-arch-old" })
            assertTrue("sess-arch-old" in client.deleteCalls)

            vm.close()
        }

    @Test
    fun `demo preview client archives out of snapshot and restores on reactivate`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()
            val target = demo.state.value.snapshot.sessions.values.first()
            assertFalse(target.archived)

            demo.archiveSession(target.hostId, target.id, archived = true).getOrThrow()
            assertFalse(
                "Archived session must be removed from active snapshot.sessions",
                demo.state.value.snapshot.sessions.containsKey(target.id),
            )
            val activeOnly = demo.listSessions(target.hostId, "", includeArchived = false).getOrThrow()
            assertTrue(activeOnly.none { it.id == target.id })

            val withArchived = demo.listSessions(target.hostId, "", includeArchived = true).getOrThrow()
            val archivedEntry = withArchived.firstOrNull { it.id == target.id }
            assertNotNull(archivedEntry)
            assertTrue(archivedEntry!!.archived)

            demo.archiveSession(target.hostId, target.id, archived = false).getOrThrow()
            val restored = demo.state.value.snapshot.sessions[target.id]
            assertNotNull(restored)
            assertFalse(restored!!.archived)
            demo.close()
        }

    @Test
    fun `reactivate swipe button color pair meets WCAG AA across all 6 themes`() {
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tokens = colors.tokens
            val ink = SkeinTokens.contrastInk(tokens.statusDone)
            val ratio = SkeinTokens.contrastRatio(ink, tokens.statusDone)
            assertTrue(
                "Theme ${themeId.id} reactivate swipe contrast ($ratio) must be >= $WcagAaMinContrast",
                ratio >= WcagAaMinContrast,
            )
        }
    }

    @Test
    fun `archived sessions bilingual strings resolve cleanly in en-US and zh-CN`() {
        val keys = listOf(
            SkeinStr.archived_sessions_title,
            SkeinStr.archived_sessions_open_cd,
            SkeinStr.archived_sessions_search_placeholder,
            SkeinStr.archived_sessions_empty_title,
            SkeinStr.archived_sessions_empty_body,
            SkeinStr.archived_sessions_swipe_hint,
            SkeinStr.archived_sessions_banner_body,
            SkeinStr.archived_sessions_loading,
            SkeinStr.thread_action_reactivate,
            SkeinStr.thread_swipe_reactivate,
        )
        keys.forEach { key ->
            val en = SkeinStringCatalog.resolve("en-US", key)
            val zh = SkeinStringCatalog.resolve("zh-CN", key)
            assertTrue("Missing en-US value for $key", en.isNotBlank() && en != key)
            assertTrue("Missing zh-CN value for $key", zh.isNotBlank() && zh != key)
        }
        assertEquals("Reactivate", SkeinStringCatalog.resolve("en-US", SkeinStr.thread_swipe_reactivate))
        assertEquals("激活", SkeinStringCatalog.resolve("zh-CN", SkeinStr.thread_swipe_reactivate))
        assertEquals("重新激活", SkeinStringCatalog.resolve("zh-CN", SkeinStr.thread_action_reactivate))
        assertEquals(
            "This session is archived. Sending a message will reactivate it.",
            SkeinStringCatalog.resolve("en-US", SkeinStr.archived_sessions_banner_body),
        )
        assertEquals(
            "当前会话已归档，发送消息将自动重新激活。",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.archived_sessions_banner_body),
        )
    }

    @Test
    fun `remote archive exits open active ThreadTimeline while preserving open archived ThreadTimeline`() =
        runTest(UnconfinedTestDispatcher()) {
            val activeA = Session(
                id = "sess-active-a",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Active A",
                updatedAt = "2026-12-13T10:00:00Z",
                archived = false,
            )
            val activeB = Session(
                id = "sess-active-b",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Active B",
                updatedAt = "2026-12-13T09:00:00Z",
                archived = false,
            )
            val archived1 = Session(
                id = "sess-arch-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived One",
                updatedAt = "2026-12-12T08:00:00Z",
                archived = true,
            )
            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    sessions = mapOf(activeA.id to activeA, activeB.id to activeB),
                ),
                initialArchived = listOf(archived1),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            // Open active thread -> desktop archives it remotely -> mobile exits cleanly
            actions.onOpenThread(activeA.id)
            assertEquals(DetailRoute.ThreadTimeline(activeA.id), vm.uiState.value.detailRoute)

            client.simulateRemoteArchive(activeA.id)
            assertNull(
                "Remotely archived open active thread must exit DetailRoute.ThreadTimeline",
                vm.uiState.value.detailRoute,
            )
            assertFalse(vm.uiState.value.sessions.any { it.id == activeA.id })

            // Open an archived thread -> unrelated active snapshot update must NOT exit the archived thread
            actions.onOpenArchivedSessions()
            actions.onOpenThread(archived1.id)
            assertEquals(DetailRoute.ThreadTimeline(archived1.id), vm.uiState.value.detailRoute)

            client.emitSnapshotUpdate { snap ->
                snap.copy(
                    sessions = snap.sessions + (activeB.id to activeB.copy(title = "Active B Updated")),
                )
            }
            assertEquals(
                DetailRoute.ThreadTimeline(archived1.id),
                vm.uiState.value.detailRoute,
            )

            vm.close()
        }

    @Test
    fun `remote unarchive prunes archivedSessions and active set change refreshes ArchivedSessions screen`() =
        runTest(UnconfinedTestDispatcher()) {
            val active1 = Session(
                id = "sess-active-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Active Thread",
                updatedAt = "2026-12-13T10:00:00Z",
                archived = false,
            )
            val archived1 = Session(
                id = "sess-arch-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived One",
                updatedAt = "2026-12-12T10:00:00Z",
                archived = true,
            )
            val archived2 = Session(
                id = "sess-arch-2",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived Two",
                updatedAt = "2026-12-11T10:00:00Z",
                archived = true,
            )
            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    sessions = mapOf(active1.id to active1),
                ),
                initialArchived = listOf(archived1, archived2),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            // Navigate to ArchivedSessions so archivedSessions is populated
            actions.onOpenArchivedSessions()
            assertEquals(DetailRoute.ArchivedSessions, vm.uiState.value.detailRoute)
            assertEquals(listOf("sess-arch-1", "sess-arch-2"), vm.uiState.value.archivedSessions.map { it.id })
            client.listSessionsCalls.clear()

            // Desktop reactivates archived1 -> pruned from archivedSessions & active set change refreshes ArchivedSessions
            client.simulateRemoteUnarchive(archived1.id)
            assertFalse(
                "Reactivated session must be pruned from archivedSessions",
                vm.uiState.value.archivedSessions.any { it.id == archived1.id },
            )
            assertTrue(vm.uiState.value.sessions.any { it.id == archived1.id })
            assertTrue(
                "Active set change on DetailRoute.ArchivedSessions must trigger archived sessions refresh",
                client.listSessionsCalls.any { it.first == "host-1" && it.third },
            )

            // Desktop archives active1 while Mobile stays on DetailRoute.ArchivedSessions -> auto-refreshes & shows active1
            client.listSessionsCalls.clear()
            client.simulateRemoteArchive(active1.id)
            assertTrue(
                "Remote archive while on DetailRoute.ArchivedSessions must refresh archived list",
                client.listSessionsCalls.any { it.first == "host-1" && it.third },
            )
            assertTrue(vm.uiState.value.archivedSessions.any { it.id == active1.id && it.archived })

            // Even when NOT on ArchivedSessions screen, remote unarchive still prunes stale archivedSessions entry
            actions.onCloseDetail()
            assertNull(vm.uiState.value.detailRoute)
            client.listSessionsCalls.clear()
            client.simulateRemoteUnarchive(archived2.id)
            assertFalse(vm.uiState.value.archivedSessions.any { it.id == archived2.id })
            assertTrue(
                "Off-screen active set change should not trigger unnecessary archived sessions RPC",
                client.listSessionsCalls.isEmpty(),
            )

            vm.close()
        }

    @Test
    fun `sending composer message on opened archived session auto-reactivates it without exiting thread`() =
        runTest(UnconfinedTestDispatcher()) {
            val activeSess = Session(
                id = "sess-active-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Active Thread",
                updatedAt = "2026-12-13T10:00:00Z",
                archived = false,
            )
            val archivedSess = Session(
                id = "sess-arch-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived Thread",
                updatedAt = "2026-12-12T08:00:00Z",
                archived = true,
            )
            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein", rootPath = "/srv/skein")),
                    sessions = mapOf(activeSess.id to activeSess),
                ),
                initialArchived = listOf(archivedSess),
                autoReactivateInSnapshot = true,
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            // Enter ArchivedSessions -> click archived session -> stays archived until message is sent
            actions.onOpenArchivedSessions()
            assertEquals(DetailRoute.ArchivedSessions, vm.uiState.value.detailRoute)
            actions.onOpenThread(archivedSess.id)
            assertEquals(DetailRoute.ThreadTimeline(archivedSess.id), vm.uiState.value.detailRoute)
            assertTrue(vm.uiState.value.archivedSessions.any { it.id == archivedSess.id && it.archived })
            assertFalse(vm.uiState.value.sessions.any { it.id == archivedSess.id })

            // Send composer message -> auto-reactivates archived session and keeps ThreadTimeline open
            actions.onSubmitComposerMessage(archivedSess.id, "continue work", emptyList())

            assertEquals(
                listOf(Triple(archivedSess.id, "continue work", ProtocolConstants.DELIVERY_AUTO)),
                client.sendMessageCalls,
            )
            assertEquals(DetailRoute.ThreadTimeline(archivedSess.id), vm.uiState.value.detailRoute)
            assertFalse(
                "Reactivated session must be removed from archivedSessions",
                vm.uiState.value.archivedSessions.any { it.id == archivedSess.id },
            )
            assertTrue(
                "Reactivated session must appear in active sessions with archived=false",
                vm.uiState.value.sessions.any { it.id == archivedSess.id && !it.archived },
            )
            assertTrue(
                "Reactivated session must appear in groupedSessions",
                vm.uiState.value.groupedSessions.flatMap { it.sessionIds }.contains(archivedSess.id),
            )

            vm.close()
        }

    @Test
    fun `queueTurn sendAllAnnotations and updatePlan with sendToAgent auto-reactivate archived sessions`() =
        runTest(UnconfinedTestDispatcher()) {
            val archQueue = Session(
                id = "sess-arch-queue",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived Queue",
                updatedAt = "2026-12-12T10:00:00Z",
                archived = true,
            )
            val archAnnot = Session(
                id = "sess-arch-annot",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived Annotations",
                updatedAt = "2026-12-12T09:00:00Z",
                archived = true,
            )
            val archPlan = Session(
                id = "sess-arch-plan",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived Plan",
                updatedAt = "2026-12-12T08:00:00Z",
                archived = true,
            )
            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein", rootPath = "/srv/skein")),
                    sessions = emptyMap(),
                ),
                initialArchived = listOf(archQueue, archAnnot, archPlan),
                autoReactivateInSnapshot = true,
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()
            actions.onOpenArchivedSessions()

            // 1. queueTurn auto-reactivates
            actions.onOpenThread(archQueue.id)
            actions.onQueueTurn(archQueue.id, "queued follow-up", emptyList())
            assertTrue(client.sendMessageCalls.any { it.first == archQueue.id && it.third == ProtocolConstants.DELIVERY_QUEUE })
            assertEquals(DetailRoute.ThreadTimeline(archQueue.id), vm.uiState.value.detailRoute)
            assertTrue(vm.uiState.value.sessions.any { it.id == archQueue.id && !it.archived })
            assertFalse(vm.uiState.value.archivedSessions.any { it.id == archQueue.id })

            // 2. sendAllAnnotations auto-reactivates
            actions.onOpenThread(archAnnot.id)
            actions.onAddInlineAnnotation(archAnnot.id, "src/Main.kt", "new", 12, 0, "Fix nil check")
            actions.onSendAllAnnotations(archAnnot.id, "Please address review notes")
            assertEquals(1, client.submitAnnotationsCalls.size)
            assertEquals(DetailRoute.ThreadTimeline(archAnnot.id), vm.uiState.value.detailRoute)
            assertTrue(vm.uiState.value.sessions.any { it.id == archAnnot.id && !it.archived })
            assertFalse(vm.uiState.value.archivedSessions.any { it.id == archAnnot.id })

            // 3. updatePlan(sendToAgent = false) keeps archived; updatePlan(sendToAgent = true) auto-reactivates
            actions.onOpenThread(archPlan.id)
            val steps = listOf(PlanStep(id = "s1", title = "Verify migration", status = ProtocolConstants.PLAN_PENDING))
            actions.onUpdatePlan(archPlan.id, steps, false, "")
            assertTrue(vm.uiState.value.archivedSessions.any { it.id == archPlan.id })
            assertFalse(vm.uiState.value.sessions.any { it.id == archPlan.id })

            actions.onUpdatePlan(archPlan.id, steps, true, "Proceed with revised plan")
            assertEquals(DetailRoute.ThreadTimeline(archPlan.id), vm.uiState.value.detailRoute)
            assertTrue(vm.uiState.value.sessions.any { it.id == archPlan.id && !it.archived })
            assertFalse(vm.uiState.value.archivedSessions.any { it.id == archPlan.id })

            vm.close()
        }

    @Test
    fun `intermediate snapshot without reactivating session does not exit open archived thread`() =
        runTest(UnconfinedTestDispatcher()) {
            val activeOther = Session(
                id = "sess-active-other",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Other Active",
                updatedAt = "2026-12-13T10:00:00Z",
                archived = false,
            )
            val archivedSess = Session(
                id = "sess-arch-race",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived Race Thread",
                updatedAt = "2026-12-12T08:00:00Z",
                archived = true,
            )
            val gate = CompletableDeferred<Unit>()
            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein", rootPath = "/srv/skein")),
                    sessions = mapOf(activeOther.id to activeOther),
                ),
                initialArchived = listOf(archivedSess),
                autoReactivateInSnapshot = false,
            ).apply {
                sendMessageGate = gate
            }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            actions.onOpenArchivedSessions()
            actions.onOpenThread(archivedSess.id)
            assertEquals(DetailRoute.ThreadTimeline(archivedSess.id), vm.uiState.value.detailRoute)

            // Start send while RPC is suspended in flight
            actions.onSubmitComposerMessage(archivedSess.id, "wake up", emptyList())

            // Intermediate snapshot arrives while sendMessage is still in flight (archivedSess not in snap.sessions)
            client.emitSnapshotUpdate { snap ->
                snap.copy(
                    sessions = snap.sessions + (activeOther.id to activeOther.copy(title = "Other Active Tick 1")),
                )
            }
            assertEquals(
                "Intermediate snapshot during in-flight send must NOT exit ThreadTimeline",
                DetailRoute.ThreadTimeline(archivedSess.id),
                vm.uiState.value.detailRoute,
            )

            // Complete sendMessage (bridge snapshot STILL hasn't emitted archivedSess; local promotion runs)
            gate.complete(Unit)
            assertEquals(DetailRoute.ThreadTimeline(archivedSess.id), vm.uiState.value.detailRoute)
            assertTrue(
                "Local promotion must place session into active sessions immediately",
                vm.uiState.value.sessions.any { it.id == archivedSess.id && !it.archived },
            )
            assertFalse(vm.uiState.value.archivedSessions.any { it.id == archivedSess.id })

            // Another stale coalesced snapshot arrives BEFORE daemon's EventSessionUpdated(Archived=false)
            client.emitSnapshotUpdate { snap ->
                snap.copy(
                    sessions = snap.sessions + (activeOther.id to activeOther.copy(title = "Other Active Tick 2")),
                )
            }
            assertEquals(
                "Coalesced snapshot after local promotion must NOT clear detailRoute while awaiting bridge catch-up",
                DetailRoute.ThreadTimeline(archivedSess.id),
                vm.uiState.value.detailRoute,
            )
            assertTrue(
                "Locally promoted session must stay visible in active sessions until authoritative snapshot arrives",
                vm.uiState.value.sessions.any { it.id == archivedSess.id && !it.archived },
            )

            // Authoritative daemon snapshot finally arrives with archivedSess in snap.sessions
            client.simulateRemoteUnarchive(archivedSess.id)
            assertEquals(DetailRoute.ThreadTimeline(archivedSess.id), vm.uiState.value.detailRoute)
            assertTrue(vm.uiState.value.sessions.any { it.id == archivedSess.id && !it.archived })

            // Subsequent genuine remote archive after catch-up MUST exit cleanly (proving pending guard was cleared)
            client.simulateRemoteArchive(archivedSess.id)
            assertNull(
                "Subsequent genuine remote archive must exit ThreadTimeline after pending reactivation settled",
                vm.uiState.value.detailRoute,
            )

            vm.close()
        }

    @Test
    fun `demo preview client auto-reactivates archived session on sendMessage`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()
            val target = demo.state.value.snapshot.sessions.values.first {
                it.status == ProtocolConstants.SESSION_IDLE
            }
            val initialMsgCount = demo.state.value.snapshot.timelines[target.id]?.messages?.size ?: 0

            demo.archiveSession(target.hostId, target.id, archived = true).getOrThrow()
            assertFalse(demo.state.value.snapshot.sessions.containsKey(target.id))

            val sendRes = demo.sendMessage(
                hostId = target.hostId,
                sessionId = target.id,
                prompt = "resume archived demo thread",
            ).getOrThrow()
            assertEquals("started", sendRes.action)

            val restored = demo.state.value.snapshot.sessions[target.id]
            assertNotNull("sendMessage must restore archived demo session into snapshot.sessions", restored)
            assertFalse(restored!!.archived)

            val messages = demo.state.value.snapshot.timelines[target.id]?.messages.orEmpty()
            assertTrue(
                "Timeline must contain the new user and assistant messages after sendMessage",
                messages.size >= initialMsgCount + 2,
            )
            assertTrue(messages.any { it.role == ProtocolConstants.ROLE_USER && it.content == "resume archived demo thread" })
            assertTrue(messages.any { it.role == ProtocolConstants.ROLE_ASSISTANT && it.seq > (messages.lastOrNull { m -> m.role == ProtocolConstants.ROLE_USER }?.seq ?: 0L) })

            demo.close()
        }

    @Test
    fun `archived session picker updates reflect in place before sending and failed send keeps session archived`() =
        runTest(UnconfinedTestDispatcher()) {
            val archivedSess = Session(
                id = "sess-arch-picker",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Archived Picker Thread",
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5-codex",
                updatedAt = "2026-12-12T08:00:00Z",
                archived = true,
            )
            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    sessions = emptyMap(),
                ),
                initialArchived = listOf(archivedSess),
                autoReactivateInSnapshot = true,
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            actions.onOpenArchivedSessions()
            actions.onOpenThread(archivedSess.id)

            // Harness and model updates reflect in-place while remaining archived
            actions.onSetSessionHarness(archivedSess.id, ProtocolConstants.HARNESS_OMP, "claude-sonnet-4", "high")
            val afterHarness = vm.uiState.value.findSession(archivedSess.id)
            assertNotNull(afterHarness)
            assertTrue(afterHarness!!.archived)
            assertEquals(ProtocolConstants.HARNESS_OMP, afterHarness.harness)
            assertEquals("claude-sonnet-4", afterHarness.model)
            assertEquals("high", afterHarness.reasoningEffort)

            actions.onSetSessionModel(archivedSess.id, "claude-opus-4-6", "max")
            val afterModel = vm.uiState.value.findSession(archivedSess.id)
            assertEquals("claude-opus-4-6", afterModel?.model)
            assertEquals("max", afterModel?.reasoningEffort)
            assertTrue(afterModel?.archived == true)

            // Failed send leaves session archived and keeps ThreadTimeline open
            client.sendMessageFailure = IllegalStateException("network timeout")
            actions.onSubmitComposerMessage(archivedSess.id, "try sending", emptyList())
            assertEquals(DetailRoute.ThreadTimeline(archivedSess.id), vm.uiState.value.detailRoute)
            assertTrue(vm.uiState.value.archivedSessions.any { it.id == archivedSess.id && it.archived })
            assertFalse(vm.uiState.value.sessions.any { it.id == archivedSess.id })

            vm.close()
        }

    @Test
    fun `opening unread archived session clears unread without leaking into active snapshot and preserves hydrated history across incomplete reactivation snapshot`() =
        runTest(UnconfinedTestDispatcher()) {
            val activeSess = Session(
                id = "sess-active-keep",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Active Keep",
                updatedAt = "2026-12-13T10:00:00Z",
                archived = false,
            )
            val archivedUnread = Session(
                id = "sess-arch-unread",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Unread Archived Thread",
                updatedAt = "2026-12-12T08:00:00Z",
                archived = true,
                unread = true,
            )

            // Verify GomobileBridgeClient helper directly: archived session never leaks into active snapshot.sessions
            // and is evicted if it was transiently present.
            val activeMap = mapOf(activeSess.id to activeSess)
            val afterUnreadClear = applyPatchedSessionStateToSessions(
                currentSessions = activeMap,
                resolvedId = archivedUnread.id,
                decodedSession = archivedUnread.copy(unread = false),
                unread = false,
                muted = null,
                pinned = null,
            )
            assertFalse(afterUnreadClear.containsKey(archivedUnread.id))
            val leakedMap = activeMap + (archivedUnread.id to archivedUnread)
            val evictedMap = applyPatchedSessionStateToSessions(
                currentSessions = leakedMap,
                resolvedId = archivedUnread.id,
                decodedSession = archivedUnread.copy(unread = false),
                unread = false,
                muted = null,
                pinned = null,
            )
            assertFalse(evictedMap.containsKey(archivedUnread.id))

            val historicalTimeline = SessionTimeline(
                sessionId = archivedUnread.id,
                messages = listOf(
                    TimelineMessage(
                        id = "msg-hist-1",
                        seq = 1L,
                        turnId = "turn-hist-1",
                        role = ProtocolConstants.ROLE_USER,
                        content = "Historical question",
                    ),
                    TimelineMessage(
                        id = "msg-hist-2",
                        seq = 4L,
                        turnId = "turn-hist-1",
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = "Historical answer",
                    ),
                ),
                thoughts = listOf(
                    ThoughtBlock(
                        thoughtId = "thought-hist-1",
                        seq = 2L,
                        turnId = "turn-hist-1",
                        content = "Historical reasoning",
                        completed = true,
                    ),
                ),
                toolCalls = listOf(
                    ToolCallState(
                        toolCallId = "tool-hist-1",
                        seq = 3L,
                        turnId = "turn-hist-1",
                        name = "read_file",
                        status = "completed",
                    ),
                ),
                timelineIncomplete = false,
            )

            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein", rootPath = "/srv/skein")),
                    sessions = mapOf(activeSess.id to activeSess),
                ),
                initialArchived = listOf(archivedUnread),
                autoReactivateInSnapshot = true,
            ).apply {
                serverHistoricalTimelines[archivedUnread.id] = historicalTimeline
                emitIncompleteTimelineOnSend = true
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                unreadDwellMs = 0L,
            )
            val actions = vm.toUiActions()

            // 1. Open ArchivedSessions, then tap unread archived session
            actions.onOpenArchivedSessions()
            assertTrue(vm.uiState.value.archivedSessions.any { it.id == archivedUnread.id && it.unread })

            actions.onOpenThread(archivedUnread.id)
            assertEquals(DetailRoute.ThreadTimeline(archivedUnread.id), vm.uiState.value.detailRoute)
            assertEquals(listOf(archivedUnread.id to false), client.setSessionStateCalls)
            assertFalse(
                "setSessionState on archived session must NOT leak it into active snapshot.sessions",
                client.state.value.snapshot.sessions.containsKey(archivedUnread.id),
            )
            assertFalse(
                "Unread archived session must remain out of active uiState.sessions while merely viewing",
                vm.uiState.value.sessions.any { it.id == archivedUnread.id },
            )
            assertEquals(
                "archivedSessions entry must flip unread=false cleanly",
                false,
                vm.uiState.value.archivedSessions.firstOrNull { it.id == archivedUnread.id }?.unread,
            )
            assertEquals(
                listOf("Historical question", "Historical answer"),
                vm.uiState.value.timelines[archivedUnread.id]?.messages?.map { it.content },
            )
            assertFalse(vm.uiState.value.timelines[archivedUnread.id]?.timelineIncomplete ?: true)

            // 2. Send a message to auto-reactivate while holding hydrateSessionTimeline in flight so we can
            // inspect the interim incomplete snapshot (which only contains the new turn!).
            val rehydrateGate = CompletableDeferred<Unit>()
            client.hydrateTimelineGate = rehydrateGate
            client.hydrateTimelineCalls.clear()

            actions.onSubmitComposerMessage(archivedUnread.id, "Follow-up after archive", emptyList())

            // Interim snapshot arrived with timelineIncomplete = true and only 1 new message in client.state:
            assertEquals(1, client.state.value.snapshot.timelines[archivedUnread.id]?.messages?.size)
            assertTrue(client.state.value.snapshot.timelines[archivedUnread.id]?.timelineIncomplete == true)

            // ViewModel MUST preserve already-hydrated historical conversation + new message and trigger hydration!
            assertTrue(
                "Interim incomplete timeline after reactivation must trigger hydrateSessionTimeline",
                client.hydrateTimelineCalls.contains("host-1" to archivedUnread.id),
            )
            val interimUiTl = vm.uiState.value.timelines[archivedUnread.id]
            assertNotNull(interimUiTl)
            assertEquals(
                listOf("Historical question", "Historical answer", "Follow-up after archive"),
                interimUiTl!!.messages.map { it.content },
            )
            assertEquals(1, interimUiTl.thoughts.size)
            assertEquals(1, interimUiTl.toolCalls.size)

            // Even if an additional streaming delta snapshot arrives before hydration finishes, history stays intact:
            client.emitSnapshotUpdate { snap ->
                val curSnapTl = snap.timelines[archivedUnread.id]!!
                val streamingReply = TimelineMessage(
                    id = "msg-101",
                    seq = 101L,
                    turnId = curSnapTl.messages.last().turnId,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Streaming reply...",
                    streaming = true,
                )
                snap.copy(
                    timelines = snap.timelines + (
                        archivedUnread.id to curSnapTl.copy(
                            messages = curSnapTl.messages + streamingReply,
                            timelineIncomplete = true,
                        )
                    ),
                )
            }
            assertEquals(
                listOf("Historical question", "Historical answer", "Follow-up after archive", "Streaming reply..."),
                vm.uiState.value.timelines[archivedUnread.id]?.messages?.map { it.content },
            )

            // 3. Complete hydration -> authoritative complete timeline settles with zero duplicates
            rehydrateGate.complete(Unit)
            val finalUiTl = vm.uiState.value.timelines[archivedUnread.id]
            assertNotNull(finalUiTl)
            assertFalse(finalUiTl!!.timelineIncomplete)
            assertEquals(
                listOf("Historical question", "Historical answer", "Follow-up after archive", "Streaming reply..."),
                finalUiTl.messages.map { it.content },
            )

            vm.close()
        }

    @Test
    fun `auto-reactivating unhydrated archived session invokes hydrateSessionTimeline and backfills full conversation`() =
        runTest(UnconfinedTestDispatcher()) {
            val archivedUnhydrated = Session(
                id = "sess-arch-unhydrated",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Unhydrated Archived Thread",
                updatedAt = "2026-12-12T08:00:00Z",
                archived = true,
            )
            val historicalTimeline = SessionTimeline(
                sessionId = archivedUnhydrated.id,
                messages = listOf(
                    TimelineMessage(
                        id = "msg-old-1",
                        seq = 1L,
                        turnId = "turn-old-1",
                        role = ProtocolConstants.ROLE_USER,
                        content = "Earlier user prompt",
                    ),
                    TimelineMessage(
                        id = "msg-old-2",
                        seq = 2L,
                        turnId = "turn-old-1",
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = "Earlier assistant response",
                    ),
                ),
                timelineIncomplete = false,
            )
            // Start host in PHASE_SYNCING_SEQ so opening the archived thread cannot hydrate yet,
            // then flip host to PHASE_LIVE right as the user sends a message on the unhydrated timeline.
            val client = FakeArchivedClient(
                initialSnapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "host-1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                        ),
                    ),
                    projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein", rootPath = "/srv/skein")),
                    sessions = emptyMap(),
                ),
                initialArchived = listOf(archivedUnhydrated),
                autoReactivateInSnapshot = true,
            ).apply {
                serverHistoricalTimelines[archivedUnhydrated.id] = historicalTimeline
                emitIncompleteTimelineOnSend = true
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            actions.onOpenArchivedSessions()
            assertEquals(listOf(archivedUnhydrated.id), vm.uiState.value.archivedSessions.map { it.id })

            // Open thread while host is still syncing -> timeline is not hydrated yet
            actions.onOpenThread(archivedUnhydrated.id)
            assertNull(vm.uiState.value.timelines[archivedUnhydrated.id])
            assertTrue(client.hydrateTimelineCalls.isEmpty())

            // Host becomes PHASE_LIVE, and test exercises auto-reactivation when timeline was still unhydrated:
            // Temporarily hold hydration during PHASE_LIVE transition or test reactivation hydration directly:
            // First, suppress serverHistoricalTimelines during the PHASE_LIVE transition so timeline stays unhydrated,
            // then restore serverHistoricalTimelines and send a message to auto-reactivate!
            client.serverHistoricalTimelines.remove(archivedUnhydrated.id)
            client.emitSnapshotUpdate { snap ->
                snap.copy(
                    hosts = snap.hosts.map { it.copy(phase = ProtocolConstants.PHASE_LIVE) },
                )
            }
            // Verify PHASE_LIVE transition itself attempted hydration via enteredLiveHostIds:
            assertEquals(listOf("host-1" to archivedUnhydrated.id), client.hydrateTimelineCalls)
            assertNull(vm.uiState.value.timelines[archivedUnhydrated.id])

            // Now restore serverHistoricalTimelines and send a message on the unhydrated archived session:
            client.hydrateTimelineCalls.clear()
            client.serverHistoricalTimelines[archivedUnhydrated.id] = historicalTimeline
            actions.onSubmitComposerMessage(archivedUnhydrated.id, "Wake up and continue", emptyList())

            assertTrue(
                "Auto-reactivating an unhydrated archived session with timelineIncomplete=true must invoke hydrateSessionTimeline",
                client.hydrateTimelineCalls.contains("host-1" to archivedUnhydrated.id),
            )
            assertTrue(vm.uiState.value.sessions.any { it.id == archivedUnhydrated.id && !it.archived })
            assertFalse(vm.uiState.value.archivedSessions.any { it.id == archivedUnhydrated.id })

            val hydratedTl = vm.uiState.value.timelines[archivedUnhydrated.id]
            assertNotNull(hydratedTl)
            assertFalse(hydratedTl!!.timelineIncomplete)
            assertEquals(
                listOf("Earlier user prompt", "Earlier assistant response", "Wake up and continue"),
                hydratedTl.messages.map { it.content },
            )

            vm.close()
        }
}
