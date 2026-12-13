package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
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
}
