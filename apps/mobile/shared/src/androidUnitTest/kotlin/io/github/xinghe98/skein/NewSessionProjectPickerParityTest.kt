package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.ProjectPickerHostStatus
import io.github.xinghe98.skein.ui.screens.buildNewSessionProjectGroups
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
class NewSessionProjectPickerParityTest {

    private class FakePickerClient(
        initialSnapshot: StateSnapshot,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 4)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 4)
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
        ): Result<String> = Result.success("cmsg-1")
        override suspend fun steerTurn(
            hostId: String,
            sessionId: String,
            turnId: String,
            instruction: String,
            clientMsgId: String,
        ): Result<String> = Result.success("cmsg-1")
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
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
    fun `buildNewSessionProjectGroups groups by host and sorts ONLINE then SYNCING then OFFLINE with local first`() {
        val hosts = listOf(
            HostState(
                host = HostInfo(
                    id = "host-offline",
                    name = "Alpha Offline",
                    mode = ProtocolConstants.TRANSPORT_WSS,
                    connected = false,
                ),
                phase = ProtocolConstants.PHASE_DISCONNECTED,
            ),
            HostState(
                host = HostInfo(
                    id = "host-remote-z",
                    name = "zeta-box",
                    mode = ProtocolConstants.TRANSPORT_WSS,
                    connected = true,
                ),
                phase = ProtocolConstants.PHASE_LIVE,
            ),
            HostState(
                host = HostInfo(
                    id = "host-sync",
                    name = "beta-sync",
                    mode = ProtocolConstants.TRANSPORT_WSS,
                    connected = true,
                ),
                phase = ProtocolConstants.PHASE_SYNCING_SEQ,
            ),
            HostState(
                host = HostInfo(
                    id = "host-remote-a",
                    name = "Atlas GPU",
                    mode = ProtocolConstants.TRANSPORT_SSH,
                    connected = true,
                ),
                phase = ProtocolConstants.PHASE_LIVE,
            ),
            HostState(
                host = HostInfo(
                    id = "host-local",
                    name = "MacBook Pro",
                    mode = ProtocolConstants.TRANSPORT_LOCAL,
                    connected = true,
                ),
                phase = ProtocolConstants.PHASE_LIVE,
            ),
            HostState(
                host = HostInfo(
                    id = "host-local-offline",
                    name = "Z Local Offline",
                    mode = ProtocolConstants.TRANSPORT_LOCAL,
                    connected = false,
                ),
                phase = ProtocolConstants.PHASE_DISCONNECTED,
            ),
        )

        val projects = listOf(
            Project(id = "p-off-1", hostId = "host-offline", name = "legacy", rootPath = "/srv/legacy"),
            Project(id = "p-z-1", hostId = "host-remote-z", name = "api-gateway", rootPath = "/opt/api"),
            Project(id = "p-loc-1", hostId = "host-local", name = "skein", rootPath = "/Users/me/skein"),
            Project(id = "p-loc-2", hostId = "host-local", name = "docs", rootPath = "/Users/me/docs"),
            Project(id = "p-sync-1", hostId = "host-sync", name = "worker", rootPath = "/srv/worker"),
            Project(id = "p-a-1", hostId = "host-remote-a", name = "trainer", rootPath = "/data/trainer"),
            Project(id = "p-loc-off", hostId = "host-local-offline", name = "archive", rootPath = "/tmp/archive"),
        )

        val groups = buildNewSessionProjectGroups(projects = projects, hosts = hosts, query = "")

        assertEquals(
            listOf(
                "host-local",
                "host-remote-a",
                "host-remote-z",
                "host-sync",
                "host-local-offline",
                "host-offline",
            ),
            groups.map { it.hostId },
        )
        assertEquals(
            listOf(
                ProjectPickerHostStatus.ONLINE,
                ProjectPickerHostStatus.ONLINE,
                ProjectPickerHostStatus.ONLINE,
                ProjectPickerHostStatus.SYNCING,
                ProjectPickerHostStatus.OFFLINE,
                ProjectPickerHostStatus.OFFLINE,
            ),
            groups.map { it.status },
        )
        assertTrue(groups[0].isLocal)
        assertFalse(groups[1].isLocal)
        assertTrue(groups[4].isLocal)
        // Original project ordering within each host is preserved
        assertEquals(listOf("p-loc-1", "p-loc-2"), groups[0].projects.map { it.id })
    }

    @Test
    fun `buildNewSessionProjectGroups filters case-insensitively across name rootPath hostId and hostName`() {
        val hosts = listOf(
            HostState(
                host = HostInfo(id = "host-local", name = "MacBook Pro", mode = ProtocolConstants.TRANSPORT_LOCAL, connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            ),
            HostState(
                host = HostInfo(id = "hetzner-01", name = "Berlin Prod", mode = ProtocolConstants.TRANSPORT_WSS, connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            ),
        )
        val projects = listOf(
            Project(id = "p1", hostId = "host-local", name = "Skein Core", rootPath = "/Users/dev/skein"),
            Project(id = "p2", hostId = "hetzner-01", name = "Billing API", rootPath = "/srv/finance/billing"),
        )

        // Match by project name (case-insensitive + trimmed)
        val byName = buildNewSessionProjectGroups(projects, hosts, "  SKEIN  ")
        assertEquals(1, byName.size)
        assertEquals(listOf("p1"), byName.first().projects.map { it.id })

        // Match by rootPath
        val byPath = buildNewSessionProjectGroups(projects, hosts, "FINANCE/BILL")
        assertEquals(1, byPath.size)
        assertEquals(listOf("p2"), byPath.first().projects.map { it.id })

        // Match by hostId
        val byHostId = buildNewSessionProjectGroups(projects, hosts, "HETZNER-01")
        assertEquals(1, byHostId.size)
        assertEquals(listOf("p2"), byHostId.first().projects.map { it.id })

        // Match by resolved host display name
        val byHostName = buildNewSessionProjectGroups(projects, hosts, "macbook")
        assertEquals(1, byHostName.size)
        assertEquals(listOf("p1"), byHostName.first().projects.map { it.id })

        // No match returns empty list
        val noMatch = buildNewSessionProjectGroups(projects, hosts, "nonexistent-xyz")
        assertTrue(noMatch.isEmpty())
    }

    @Test
    fun `buildNewSessionProjectGroups treats hosts as ONLINE when hosts list is empty`() {
        val projects = listOf(
            Project(id = "p-remote", hostId = "host-demo", name = "Demo Repo", rootPath = "/workspace/demo"),
            Project(id = "p-local", hostId = "host-local", name = "Local Repo", rootPath = "/home/user/local"),
        )

        val groups = buildNewSessionProjectGroups(projects = projects, hosts = emptyList(), query = "")

        assertEquals(2, groups.size)
        assertEquals(listOf("host-local", "host-demo"), groups.map { it.hostId })
        assertTrue(groups.all { it.status == ProjectPickerHostStatus.ONLINE })
        assertTrue(groups[0].isLocal)
        assertFalse(groups[1].isLocal)
    }

    @Test
    fun `openNewSessionProjectPicker opens picker when projects exist and falls back to openProjectModal when empty`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-1", name = "Workstation", mode = ProtocolConstants.TRANSPORT_WSS, connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val emptyVm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { FakePickerClient(StateSnapshot(hosts = listOf(host), projects = emptyList())) },
                scope = this,
            )
            val emptyActions = emptyVm.toUiActions()

            assertFalse(emptyVm.uiState.value.newSessionProjectPickerOpen)
            assertFalse(emptyVm.uiState.value.projectOpenModalVisible)

            // 0 projects -> 1-click fallback to ProjectOpenSheet
            emptyActions.onOpenNewSessionProjectPicker()
            assertFalse(emptyVm.uiState.value.newSessionProjectPickerOpen)
            assertTrue(emptyVm.uiState.value.projectOpenModalVisible)
            assertNull(emptyVm.uiState.value.draftSession)
            emptyVm.close()

            val projA = Project(id = "proj-a", hostId = "host-1", name = "Alpha", rootPath = "/repo/alpha")
            val projB = Project(id = "proj-b", hostId = "host-1", name = "Beta", rootPath = "/repo/beta")
            val populatedVm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = {
                    FakePickerClient(StateSnapshot(hosts = listOf(host), projects = listOf(projA, projB)))
                },
                scope = this,
            )
            val actions = populatedVm.toUiActions()

            // >=1 projects -> opens picker and does NOT start a draft session yet
            actions.onOpenNewSessionProjectPicker()
            assertTrue(populatedVm.uiState.value.newSessionProjectPickerOpen)
            assertFalse(populatedVm.uiState.value.projectOpenModalVisible)
            assertNull(populatedVm.uiState.value.draftSession)

            // Explicit close clears newSessionProjectPickerOpen
            actions.onCloseNewSessionProjectPicker()
            assertFalse(populatedVm.uiState.value.newSessionProjectPickerOpen)

            // Re-open picker and choose projB via startDraftSession -> closes picker and sets draft projectId
            actions.onOpenNewSessionProjectPicker()
            assertTrue(populatedVm.uiState.value.newSessionProjectPickerOpen)
            actions.onStartDraftSession(projB.hostId, projB.id, "")
            assertFalse(populatedVm.uiState.value.newSessionProjectPickerOpen)
            assertNotNull(populatedVm.uiState.value.draftSession)
            assertEquals("proj-b", populatedVm.uiState.value.draftSession?.projectId)
            assertEquals("host-1", populatedVm.uiState.value.draftSession?.hostId)

            // Re-open picker and jump to openProjectModal -> closes picker and opens projectOpenModalVisible
            actions.onOpenNewSessionProjectPicker()
            assertTrue(populatedVm.uiState.value.newSessionProjectPickerOpen)
            actions.onOpenProjectModal()
            assertFalse(populatedVm.uiState.value.newSessionProjectPickerOpen)
            assertTrue(populatedVm.uiState.value.projectOpenModalVisible)

            populatedVm.close()
        }

    @Test
    fun `all new_thread_picker i18n keys resolve in both en-US and zh-CN`() {
        val keys = listOf(
            SkeinStr.new_thread_picker_title,
            SkeinStr.new_thread_picker_subtitle,
            SkeinStr.new_thread_picker_search_placeholder,
            SkeinStr.new_thread_picker_no_matches,
            SkeinStr.new_thread_picker_open_project,
            SkeinStr.new_thread_picker_open_project_hint,
            SkeinStr.new_thread_picker_host_offline,
            SkeinStr.new_thread_picker_host_syncing,
            SkeinStr.new_thread_picker_current_badge,
            SkeinStr.new_thread_picker_action_desc,
        )
        keys.forEach { key ->
            val en = SkeinStringCatalog.raw("en-US", key)
            val zh = SkeinStringCatalog.raw("zh-CN", key)
            assertTrue("Expected non-blank en-US translation for $key, got '$en'", en.isNotBlank() && en != key)
            assertTrue("Expected non-blank zh-CN translation for $key, got '$zh'", zh.isNotBlank() && zh != key)
        }
    }
}
