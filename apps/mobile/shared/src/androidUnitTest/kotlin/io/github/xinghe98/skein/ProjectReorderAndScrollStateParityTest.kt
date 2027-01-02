package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SessionsScrollPosition
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinToastTone
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.ProjectHeaderGeometry
import io.github.xinghe98.skein.ui.screens.applyVisibleProjectOrderToGroups
import io.github.xinghe98.skein.ui.screens.computeEdgeAutoScrollDeltaPx
import io.github.xinghe98.skein.ui.screens.parseProjectHeaderKey
import io.github.xinghe98.skein.ui.screens.resolveFinalHostProjectOrderAfterDrag
import io.github.xinghe98.skein.ui.screens.resolveProjectDragSwapTargetIndex
import io.github.xinghe98.skein.ui.screens.resolveProjectMenuMoveOrder
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ProjectReorderAndScrollStateParityTest {

    private class FakeReorderClient(
        initialSnapshot: StateSnapshot,
        private val reorderHandler: suspend (hostId: String, projectIds: List<String>) -> Result<List<Project>>,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 4)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 4)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val reorderCalls = mutableListOf<Pair<String, List<String>>>()

        override suspend fun reorderProjects(
            hostId: String,
            projectIds: List<String>,
        ): Result<List<Project>> {
            reorderCalls += hostId to projectIds
            return reorderHandler(hostId, projectIds)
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

    private fun multiHostSnapshot(): StateSnapshot = StateSnapshot(
        hosts = listOf(
            HostState(
                host = HostInfo(
                    id = "host-a",
                    name = "Workstation",
                    mode = ProtocolConstants.TRANSPORT_WSS,
                    connected = true,
                ),
                phase = ProtocolConstants.PHASE_LIVE,
            ),
            HostState(
                host = HostInfo(
                    id = "host-b",
                    name = "Lab GPU",
                    mode = ProtocolConstants.TRANSPORT_RELAY,
                    connected = true,
                ),
                phase = ProtocolConstants.PHASE_LIVE,
            ),
        ),
        projects = listOf(
            Project(id = "pa-1", hostId = "host-a", name = "Alpha", sortOrder = 1),
            Project(id = "pa-2", hostId = "host-a", name = "Beta", sortOrder = 2),
            Project(id = "pa-3", hostId = "host-a", name = "Gamma", sortOrder = 3),
            Project(id = "pb-1", hostId = "host-b", name = "Delta", sortOrder = 1),
            Project(id = "pb-2", hostId = "host-b", name = "Epsilon", sortOrder = 2),
        ),
        sessions = mapOf(
            "s-1" to Session(
                id = "s-1",
                projectId = "pa-1",
                hostId = "host-a",
                title = "Alpha thread",
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-19T07:00:00Z",
            ),
            "s-2" to Session(
                id = "s-2",
                projectId = "pa-2",
                hostId = "host-a",
                title = "Beta thread",
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-19T07:10:00Z",
            ),
            "s-3" to Session(
                id = "s-3",
                projectId = "pb-1",
                hostId = "host-b",
                title = "Delta thread",
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-19T07:05:00Z",
            ),
        ),
    )

    // -------------------------------------------------------------------------
    // 1. Project sort_order JSON, SidebarGroupingFallback sorting & reordering
    // -------------------------------------------------------------------------

    @Test
    fun `Project sort_order serializes and deserializes cleanly`() {
        val raw = """{"id":"p-1","host_id":"host-a","name":"Skein","sort_order":3}"""
        val decoded = ProtocolJson.decodeFromString<Project>(raw)
        assertEquals(3, decoded.sortOrder)
        val reencoded = ProtocolJson.encodeToString(decoded)
        assertTrue(reencoded.contains("\"sort_order\":3"))

        val legacyRaw = """{"id":"p-legacy","host_id":"host-a","name":"Legacy"}"""
        val legacyDecoded = ProtocolJson.decodeFromString<Project>(legacyRaw)
        assertEquals(0, legacyDecoded.sortOrder)
    }

    @Test
    fun `sortProjectsForDisplay orders by hostId then positive sortOrder then id`() {
        val input = listOf(
            Project(id = "p-un-b", hostId = "host-a", sortOrder = 0),
            Project(id = "p-b-2", hostId = "host-b", sortOrder = 2),
            Project(id = "p-a-2", hostId = "host-a", sortOrder = 2),
            Project(id = "p-un-a", hostId = "host-a", sortOrder = 0),
            Project(id = "p-a-1", hostId = "host-a", sortOrder = 1),
            Project(id = "p-b-1", hostId = "host-b", sortOrder = 1),
            Project(id = "p-a-dup", hostId = "host-a", sortOrder = 1),
        )

        val sorted = SidebarGroupingFallback.sortProjectsForDisplay(input)
        assertEquals(
            listOf("p-a-1", "p-a-dup", "p-a-2", "p-un-a", "p-un-b", "p-b-1", "p-b-2"),
            sorted.map { it.id },
        )
    }

    @Test
    fun `groupSessions in PROJECTS mode respects manual sortOrder while preserving pinned section`() {
        val snap = StateSnapshot(
            hosts = listOf(
                HostState(host = HostInfo(id = "host-a", name = "Local", mode = ProtocolConstants.TRANSPORT_LOCAL)),
            ),
            projects = listOf(
                Project(id = "p-un", hostId = "host-a", name = "Unordered", sortOrder = 0),
                Project(id = "p-second", hostId = "host-a", name = "Second", sortOrder = 2),
                Project(id = "p-first", hostId = "host-a", name = "First", sortOrder = 1),
            ),
            sessions = mapOf(
                "s-pin" to Session(
                    id = "s-pin",
                    projectId = "p-un",
                    hostId = "host-a",
                    title = "Pinned",
                    pinned = true,
                    updatedAt = "2026-12-19T07:00:00Z",
                ),
                "s-1" to Session(
                    id = "s-1",
                    projectId = "p-first",
                    hostId = "host-a",
                    title = "First work",
                    updatedAt = "2026-12-19T06:00:00Z",
                ),
            ),
        )

        val groups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.MANUAL,
        )
        assertEquals(
            listOf("pinned", "project:p-first", "project:p-second", "project:p-un"),
            groups.map { it.key },
        )
    }

    @Test
    fun `reorderProjectIds handles valid moves, clamping, deduplication, and no-op returns null`() {
        assertEquals(
            listOf("p2", "p1", "p3"),
            SidebarGroupingFallback.reorderProjectIds(listOf("p1", "p2", "p3"), fromIndex = 1, toIndex = 0),
        )
        assertEquals(
            listOf("p2", "p3", "p1"),
            SidebarGroupingFallback.reorderProjectIds(listOf("p1", "p2", "p3"), fromIndex = 0, toIndex = 99),
        )
        assertEquals(
            listOf("p3", "p1", "p2"),
            SidebarGroupingFallback.reorderProjectIds(listOf(" p1 ", "p1", "", "p2", "p3"), fromIndex = 2, toIndex = -5),
        )
        assertNull(SidebarGroupingFallback.reorderProjectIds(listOf("p1", "p2"), fromIndex = 0, toIndex = 0))
        assertNull(SidebarGroupingFallback.reorderProjectIds(listOf("p1"), fromIndex = 0, toIndex = 0))
        assertNull(SidebarGroupingFallback.reorderProjectIds(listOf("p1", "p2"), fromIndex = 5, toIndex = 0))
    }

    @Test
    fun `reorderVisibleProjectIds preserves filtered-out projects and detects no-ops`() {
        val all = listOf("p1", "p2", "p3", "p4", "p5")
        val visible = listOf("p1", "p3", "p5")

        // Drag p5 above p3 (insertAfter = false): p2 & p4 stay untouched
        assertEquals(
            listOf("p1", "p2", "p5", "p3", "p4"),
            SidebarGroupingFallback.reorderVisibleProjectIds(
                allHostIds = all,
                visibleIds = visible,
                draggedId = "p5",
                targetId = "p3",
                insertAfter = false,
            ),
        )

        // Drag p1 after p5 (insertAfter = true): p2 & p4 stay untouched
        assertEquals(
            listOf("p2", "p3", "p4", "p5", "p1"),
            SidebarGroupingFallback.reorderVisibleProjectIds(
                allHostIds = all,
                visibleIds = visible,
                draggedId = "p1",
                targetId = "p5",
                insertAfter = true,
            ),
        )

        // No-op: dragging p1 before p2 (already right before p2) returns null
        assertNull(
            SidebarGroupingFallback.reorderVisibleProjectIds(
                allHostIds = all,
                visibleIds = all,
                draggedId = "p1",
                targetId = "p2",
                insertAfter = false,
            ),
        )

        // Invalid / unknown ID returns null
        assertNull(
            SidebarGroupingFallback.reorderVisibleProjectIds(
                allHostIds = all,
                visibleIds = visible,
                draggedId = "missing",
                targetId = "p3",
                insertAfter = false,
            ),
        )
    }

    // -------------------------------------------------------------------------
    // 2. Drag geometry hysteresis, edge auto-scroll, key parsing & helpers
    // -------------------------------------------------------------------------

    @Test
    fun `resolveProjectDragSwapTargetIndex hysteresis prevents oscillation for collapsed projects`() {
        val orderBefore = listOf("p1", "p2", "p3")
        val collapsedHeaders = mapOf(
            "p1" to ProjectHeaderGeometry("p1", topPx = 0f, heightPx = 50f),
            "p2" to ProjectHeaderGeometry("p2", topPx = 50f, heightPx = 50f),
            "p3" to ProjectHeaderGeometry("p3", topPx = 100f, heightPx = 50f),
        )

        // Dragging p2 UP: threshold is p1.top + 0.65 * 50 = 32.5
        assertNull(resolveProjectDragSwapTargetIndex(orderBefore, "p2", 33f, collapsedHeaders))
        assertEquals(0, resolveProjectDragSwapTargetIndex(orderBefore, "p2", 32f, collapsedHeaders))

        // Immediately after swap (before relayout, layout still shows p1@0, p2@50): stale guard returns null!
        val orderAfterUp = listOf("p2", "p1", "p3")
        assertNull(resolveProjectDragSwapTargetIndex(orderAfterUp, "p2", 32f, collapsedHeaders))

        // After relayout completes (p2@0, p1@50): staying at y=32f must NOT bounce back DOWN (threshold is 50 + 17.5 = 67.5)
        val postUpHeaders = mapOf(
            "p2" to ProjectHeaderGeometry("p2", topPx = 0f, heightPx = 50f),
            "p1" to ProjectHeaderGeometry("p1", topPx = 50f, heightPx = 50f),
            "p3" to ProjectHeaderGeometry("p3", topPx = 100f, heightPx = 50f),
        )
        assertNull(resolveProjectDragSwapTargetIndex(orderAfterUp, "p2", 32f, postUpHeaders))
        assertNull(resolveProjectDragSwapTargetIndex(orderAfterUp, "p2", 67f, postUpHeaders))
        assertEquals(1, resolveProjectDragSwapTargetIndex(orderAfterUp, "p2", 68f, postUpHeaders))
    }

    @Test
    fun `resolveProjectDragSwapTargetIndex hysteresis prevents oscillation for expanded projects`() {
        // Expanded p1 occupies 0..300 (header 0..50, sessions 50..300), p2 header at 300..350
        val orderBefore = listOf("p1", "p2")
        val expandedHeadersBefore = mapOf(
            "p1" to ProjectHeaderGeometry("p1", topPx = 0f, heightPx = 50f),
            "p2" to ProjectHeaderGeometry("p2", topPx = 300f, heightPx = 50f),
        )

        // Moving p2 UP through p1's sessions does not swap until reaching upper 65% of p1's header (< 32.5)
        assertNull(resolveProjectDragSwapTargetIndex(orderBefore, "p2", 150f, expandedHeadersBefore))
        assertNull(resolveProjectDragSwapTargetIndex(orderBefore, "p2", 33f, expandedHeadersBefore))
        assertEquals(0, resolveProjectDragSwapTargetIndex(orderBefore, "p2", 30f, expandedHeadersBefore))

        // After relayout: p2 slot is 0..50, p1 header is 50..100 (sessions 100..350)
        val orderAfterUp = listOf("p2", "p1")
        val expandedHeadersAfterUp = mapOf(
            "p2" to ProjectHeaderGeometry("p2", topPx = 0f, heightPx = 50f),
            "p1" to ProjectHeaderGeometry("p1", topPx = 50f, heightPx = 50f),
        )
        // Finger still at 30f -> well below DOWN threshold 50 + 17.5 = 67.5 -> zero oscillation!
        assertNull(resolveProjectDragSwapTargetIndex(orderAfterUp, "p2", 30f, expandedHeadersAfterUp))

        // Dragging p2 back DOWN past p1 header lower 35% (> 67.5)
        assertEquals(1, resolveProjectDragSwapTargetIndex(orderAfterUp, "p2", 70f, expandedHeadersAfterUp))

        // After relayout back to [p1, p2]: p1 header 0..50, p2 slot 300..350; finger at 70f > 32.5 -> zero oscillation!
        assertNull(resolveProjectDragSwapTargetIndex(orderBefore, "p2", 70f, expandedHeadersBefore))
    }

    @Test
    fun `computeEdgeAutoScrollDeltaPx produces smooth proportional top and bottom deltas`() {
        val viewport = 800f
        val zone = 80f
        val maxStep = 20f

        assertEquals(0f, computeEdgeAutoScrollDeltaPx(400f, viewport, zone, maxStep), 0.001f)
        assertEquals(0f, computeEdgeAutoScrollDeltaPx(80f, viewport, zone, maxStep), 0.001f)
        assertEquals(0f, computeEdgeAutoScrollDeltaPx(720f, viewport, zone, maxStep), 0.001f)

        assertEquals(-10f, computeEdgeAutoScrollDeltaPx(40f, viewport, zone, maxStep), 0.001f)
        assertEquals(-20f, computeEdgeAutoScrollDeltaPx(0f, viewport, zone, maxStep), 0.001f)
        assertEquals(-20f, computeEdgeAutoScrollDeltaPx(-30f, viewport, zone, maxStep), 0.001f)

        assertEquals(10f, computeEdgeAutoScrollDeltaPx(760f, viewport, zone, maxStep), 0.001f)
        assertEquals(20f, computeEdgeAutoScrollDeltaPx(800f, viewport, zone, maxStep), 0.001f)
        assertEquals(20f, computeEdgeAutoScrollDeltaPx(860f, viewport, zone, maxStep), 0.001f)

        assertEquals(0f, computeEdgeAutoScrollDeltaPx(10f, 0f, zone, maxStep), 0.001f)
    }

    @Test
    fun `parseProjectHeaderKey extracts namespace and projectId for single and multi-host headers`() {
        assertEquals("pj" to "proj-a", parseProjectHeaderKey("proj-hdr:pj:project:proj-a"))
        assertEquals(
            "hp:host-devbox" to "proj-1",
            parseProjectHeaderKey("proj-hdr:hp:host-devbox:project:proj-1"),
        )
        assertNull(parseProjectHeaderKey("proj-pinned-hdr:pj:pinned"))
        assertNull(parseProjectHeaderKey("proj-orphan-hdr:pj:project:unassigned"))
        assertNull(parseProjectHeaderKey("host-part-hdr:host-devbox"))
        assertNull(parseProjectHeaderKey("proj-hdr:pj:project:"))
        assertNull(parseProjectHeaderKey(42))
    }

    @Test
    fun `drag and menu order helpers preserve filtered-out projects and pinned slot`() {
        val groups = listOf(
            SidebarGroup(key = "pinned", kind = ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED) to emptyList<Session>(),
            SidebarGroup(key = "project:p1", kind = "project", projectId = "p1") to emptyList<Session>(),
            SidebarGroup(key = "project:p2", kind = "project", projectId = "p2") to emptyList<Session>(),
            SidebarGroup(key = "project:p3", kind = "project", projectId = "p3") to emptyList<Session>(),
        )
        val reordered = applyVisibleProjectOrderToGroups(groups, listOf("p3", "p1", "p2"))
        assertEquals(
            listOf("pinned", "project:p3", "project:p1", "project:p2"),
            reordered.map { it.first.key },
        )

        val allHost = listOf("p1", "p2", "p3", "p4", "p5")
        val visible = listOf("p1", "p3", "p5")
        assertEquals(
            listOf("p5", "p1", "p2", "p3", "p4"),
            resolveFinalHostProjectOrderAfterDrag(allHost, visible, listOf("p5", "p1", "p3"), "p5"),
        )
        assertEquals(
            listOf("p2", "p3", "p4", "p5", "p1"),
            resolveFinalHostProjectOrderAfterDrag(allHost, visible, listOf("p3", "p5", "p1"), "p1"),
        )
        assertNull(resolveFinalHostProjectOrderAfterDrag(allHost, visible, visible, "p1"))

        assertEquals(
            listOf("p3", "p1", "p2", "p4", "p5"),
            resolveProjectMenuMoveOrder(allHost, visible, "p3", targetVisibleIndex = 0),
        )
        assertEquals(
            listOf("p1", "p2", "p4", "p5", "p3"),
            resolveProjectMenuMoveOrder(allHost, visible, "p3", targetVisibleIndex = 2),
        )
        assertNull(resolveProjectMenuMoveOrder(allHost, visible, "p1", targetVisibleIndex = 0))
    }

    // -------------------------------------------------------------------------
    // 3. SkeinAppViewModel.reorderProjects: optimistic, Demo Mode, multi-host, rollback
    // -------------------------------------------------------------------------

    @Test
    fun `reorderProjects updates optimistically, isolates other hosts, and merges authoritative result`() =
        runTest(UnconfinedTestDispatcher()) {
            val gate = CompletableDeferred<Result<List<Project>>>()
            val fakeClient = FakeReorderClient(multiHostSnapshot()) { _, _ -> gate.await() }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { fakeClient },
                scope = this,
            )
            val actions = vm.toUiActions()

            // Trigger reorder on host-a while RPC is still suspended
            actions.onReorderProjects("host-a", listOf("pa-3", "pa-1", "pa-2"))

            // Immediate optimistic state reflects new order on host-a and leaves host-b untouched
            val optimisticA = vm.uiState.value.projects.filter { it.hostId == "host-a" }
            val optimisticB = vm.uiState.value.projects.filter { it.hostId == "host-b" }
            assertEquals(listOf("pa-3", "pa-1", "pa-2"), optimisticA.map { it.id })
            assertEquals(listOf(1, 2, 3), optimisticA.map { it.sortOrder })
            assertEquals(listOf("pb-1", "pb-2"), optimisticB.map { it.id })
            assertEquals(listOf(1, 2), optimisticB.map { it.sortOrder })

            val groupedProjectIds = vm.uiState.value.groupedSessions
                .filter { it.kind == "project" && it.hostId == "host-a" }
                .map { it.projectId }
            assertEquals(listOf("pa-3", "pa-1", "pa-2"), groupedProjectIds)
            assertEquals(SessionSortOrder.MANUAL, vm.uiState.value.sortOrder)
            assertEquals(listOf("host-a" to listOf("pa-3", "pa-1", "pa-2")), fakeClient.reorderCalls)

            // Complete RPC with authoritative ordered projects
            val authoritative = listOf(
                Project(id = "pa-3", hostId = "host-a", name = "Gamma", sortOrder = 1),
                Project(id = "pa-1", hostId = "host-a", name = "Alpha", sortOrder = 2),
                Project(id = "pa-2", hostId = "host-a", name = "Beta", sortOrder = 3),
            )
            gate.complete(Result.success(authoritative))

            assertEquals(
                listOf("pa-3", "pa-1", "pa-2"),
                vm.uiState.value.projects.filter { it.hostId == "host-a" }.map { it.id },
            )
            assertEquals(
                listOf("pb-1", "pb-2"),
                vm.uiState.value.projects.filter { it.hostId == "host-b" }.map { it.id },
            )
            assertTrue(vm.uiState.value.toasts.isEmpty())
            vm.close()
        }

    @Test
    fun `reorderProjects rolls back projects and groupedSessions and shows danger toast on RPC failure`() =
        runTest(UnconfinedTestDispatcher()) {
            val fakeClient = FakeReorderClient(multiHostSnapshot()) { _, _ ->
                Result.failure(IllegalStateException("ERR_INTERNAL: failed to persist order"))
            }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { fakeClient },
                scope = this,
            )

            vm.reorderProjects("host-a", listOf("pa-3", "pa-2", "pa-1"))

            // Rolled back to original order
            assertEquals(
                listOf("pa-1", "pa-2", "pa-3"),
                vm.uiState.value.projects.filter { it.hostId == "host-a" }.map { it.id },
            )
            assertEquals(
                listOf("pa-1", "pa-2", "pa-3"),
                vm.uiState.value.groupedSessions
                    .filter { it.kind == "project" && it.hostId == "host-a" }
                    .map { it.projectId },
            )
            val toast = vm.uiState.value.toasts.lastOrNull()
            assertNotNull("Expected danger toast on reorder failure", toast)
            assertEquals(SkeinToastTone.DANGER, toast?.tone)
            vm.close()
        }

    @Test
    fun `DemoPreviewBridgeClient persists reordered projects in Demo Mode`() =
        runTest(UnconfinedTestDispatcher()) {
            val demoClient = DemoPreviewBridgeClient()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = true),
                demoClientFactory = { demoClient },
                scope = this,
            )

            // Ensure host-devbox has at least 2 projects in Demo Mode
            demoClient.openProjectWithName("host-devbox", "/srv/repos/skein-docs", "skein-docs").getOrThrow()
            val beforeHostProjects = vm.uiState.value.projects.filter { it.hostId == "host-devbox" }
            assertTrue("Expected at least 2 projects on host-devbox", beforeHostProjects.size >= 2)
            val reversedIds = beforeHostProjects.map { it.id }.reversed()

            vm.reorderProjects("host-devbox", reversedIds)

            val afterHostProjects = vm.uiState.value.projects.filter { it.hostId == "host-devbox" }
            assertEquals(reversedIds, afterHostProjects.map { it.id })
            assertEquals((1..reversedIds.size).toList(), afterHostProjects.map { it.sortOrder })

            val demoGrouped = demoClient.groupedSessions(SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
                .filter { it.kind == "project" && it.hostId == "host-devbox" }
                .map { it.projectId }
            assertEquals(reversedIds, demoGrouped)
            vm.close()
        }

    // -------------------------------------------------------------------------
    // 4. SkeinAppViewModel.saveSessionsScrollPosition preservation & reset rules
    // -------------------------------------------------------------------------

    @Test
    fun `saveSessionsScrollPosition preserves across navigation and resets on mode, filter, or host changes`() =
        runTest(UnconfinedTestDispatcher()) {
            val fakeClient = FakeReorderClient(multiHostSnapshot()) { _, _ -> Result.success(emptyList()) }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { fakeClient },
                scope = this,
            )
            val actions = vm.toUiActions()

            // Negative values normalize cleanly to 0
            actions.onSaveSessionsScrollPosition(SessionsScrollPosition(-4, -120))
            assertEquals(SessionsScrollPosition(0, 0), vm.uiState.value.sessionsScrollPosition)

            val saved = SessionsScrollPosition(firstVisibleItemIndex = 7, firstVisibleItemScrollOffset = 144)
            actions.onSaveSessionsScrollPosition(saved)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            // Preserved across openThread -> closeDetail
            actions.onOpenThread("s-1")
            assertEquals(DetailRoute.ThreadTimeline("s-1"), vm.uiState.value.detailRoute)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onCloseDetail()
            assertNull(vm.uiState.value.detailRoute)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            // Preserved across openApprovals -> closeDetail
            actions.onOpenApprovals()
            assertEquals(DetailRoute.Approvals, vm.uiState.value.detailRoute)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onCloseDetail()
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            // Preserved across openArchivedSessions -> closeDetail
            actions.onOpenArchivedSessions()
            assertEquals(DetailRoute.ArchivedSessions, vm.uiState.value.detailRoute)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onCloseDetail()
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            // Preserved across openPairing -> closeDetail
            actions.onOpenPairing()
            assertEquals(DetailRoute.QrPairing, vm.uiState.value.detailRoute)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onCloseDetail()
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            // Preserved across selectTab(USAGE) -> selectTab(SESSIONS)
            actions.onSelectTab(MainTab.USAGE)
            assertEquals(MainTab.USAGE, vm.uiState.value.currentTab)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onSelectTab(MainTab.SESSIONS)
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            // Preserved across QuickPicker & Draft session flows
            actions.onOpenQuickPicker()
            actions.onCloseQuickPicker()
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            actions.onStartDraftSession("host-a", "pa-1", "")
            actions.onCancelDraftSession()
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            // Setting same group mode / filter / host filter is a no-op -> preserves position
            actions.onSetGroupMode(SessionGroupMode.PROJECTS)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onSelectSessionFilter(SessionFilter.ALL)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onSelectHostFilter("")
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)

            // Changing groupMode resets scroll position to (0, 0)
            actions.onSetGroupMode(SessionGroupMode.ATTENTION)
            assertEquals(SessionsScrollPosition(0, 0), vm.uiState.value.sessionsScrollPosition)

            // Changing sessionFilter resets scroll position to (0, 0)
            actions.onSaveSessionsScrollPosition(saved)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onSelectSessionFilter(SessionFilter.RUNNING)
            assertEquals(SessionsScrollPosition(0, 0), vm.uiState.value.sessionsScrollPosition)

            // Changing selectedHostFilter resets scroll position to (0, 0)
            actions.onSaveSessionsScrollPosition(saved)
            assertEquals(saved, vm.uiState.value.sessionsScrollPosition)
            actions.onSelectHostFilter("host-a")
            assertEquals("host-a", vm.uiState.value.selectedHostFilterId)
            assertEquals(SessionsScrollPosition(0, 0), vm.uiState.value.sessionsScrollPosition)

            vm.close()
        }
}
