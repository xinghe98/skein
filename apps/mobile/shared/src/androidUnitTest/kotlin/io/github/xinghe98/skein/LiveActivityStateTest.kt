package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LiveActivityBridge
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.LiveActivityPayload
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId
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
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class LiveActivityStateTest {

    private class RecordingLiveActivityBridge : LiveActivityBridge {
        data class SyncCall(
            val snapshot: LiveActivitySnapshotDto,
            val themeId: String,
            val locale: String,
        )

        val syncCalls = mutableListOf<SyncCall>()
        var endCount: Int = 0

        override fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String) {
            syncCalls += SyncCall(snapshot, themeId, locale)
        }

        override fun end() {
            endCount++
        }
    }

    private class StatefulStubClient(
        initialSnapshot: StateSnapshot,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
        override val issuedTokens: Flow<IssuedTokenEvent> = MutableSharedFlow<IssuedTokenEvent>().asSharedFlow()
        override val securityAlerts: Flow<SecurityAlertEvent> = MutableSharedFlow<SecurityAlertEvent>().asSharedFlow()

        fun setSnapshot(next: StateSnapshot) {
            _state.update { it.copy(snapshot = next) }
        }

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
    fun `LiveActivitySnapshotDto and LiveActivityPayload round-trip canonical snake_case JSON`() {
        val dto = LiveActivitySnapshotDto(
            active = true,
            sessionId = "sess-kmp-1",
            hostName = "devbox-lab",
            projectName = "skein",
            title = "Migrate KMP shared core",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL,
            activeTool = "gradle",
            planDone = 3,
            planTotal = 5,
            planCurrentStep = "Run unit tests",
            pendingApprovalCount = 2,
            topApprovalBoundary = ProtocolConstants.BOUNDARY_DESTRUCTIVE_GIT,
            topApprovalSummary = "git push --force",
            runningSessionCount = 1,
            updatedAtUnixMs = 1_796_270_000_000L,
        )
        val payload = LiveActivityPayload(
            snapshot = dto,
            themeId = SkeinThemeId.ZERON_DARK.id,
            locale = "zh-CN",
        )

        val encoded = ProtocolJson.encodeToString(LiveActivityPayload.serializer(), payload)
        val jsonObj = ProtocolJson.parseToJsonElement(encoded).jsonObject
        assertEquals("zeron_dark", jsonObj["theme_id"]?.jsonPrimitive?.content)
        assertEquals("zh-CN", jsonObj["locale"]?.jsonPrimitive?.content)

        val snapObj = jsonObj.getValue("snapshot").jsonObject
        assertEquals("sess-kmp-1", snapObj["session_id"]?.jsonPrimitive?.content)
        assertEquals("devbox-lab", snapObj["host_name"]?.jsonPrimitive?.content)
        assertEquals("waiting_approval", snapObj["status"]?.jsonPrimitive?.content)
        assertEquals("Run unit tests", snapObj["plan_current_step"]?.jsonPrimitive?.content)
        assertEquals("destructive_git", snapObj["top_approval_boundary"]?.jsonPrimitive?.content)

        val decoded = ProtocolJson.decodeFromString(LiveActivityPayload.serializer(), encoded)
        assertEquals(payload, decoded)
    }

    @Test
    fun `priority projection picks waiting_approval over running over error over idle with plan and tool metadata`() {
        val host = HostState(host = HostInfo(id = "h1", name = "mac-studio", connected = true))
        val proj = Project(id = "p1", hostId = "h1", name = "skein")
        val runningSess = Session(
            id = "sess-run",
            hostId = "h1",
            projectId = "p1",
            title = "Refactor bridge",
            harness = ProtocolConstants.HARNESS_OMP,
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-06T02:00:00Z",
        )
        val errSess = Session(
            id = "sess-err",
            hostId = "h1",
            projectId = "p1",
            title = "Broken build",
            harness = ProtocolConstants.HARNESS_AGY,
            status = ProtocolConstants.SESSION_ERROR,
            updatedAt = "2026-12-06T01:00:00Z",
        )
        val approvalSess = Session(
            id = "sess-appr",
            hostId = "h1",
            projectId = "p1",
            title = "Release tag",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            updatedAt = "2026-12-06T01:30:00Z",
        )
        val appr = ApprovalRequest(
            approvalId = "a-1",
            sessionId = "sess-appr",
            command = "git push --force origin main",
            createdAt = "2026-12-06T01:31:00Z",
        )

        // 1) waiting_approval beats running & error
        val snapApproval = StateSnapshot(
            hosts = listOf(host),
            projects = listOf(proj),
            sessions = mapOf(
                runningSess.id to runningSess,
                errSess.id to errSess,
                approvalSess.id to approvalSess,
            ),
            approvals = mapOf(approvalSess.id to listOf(appr)),
            timelines = mapOf(
                errSess.id to SessionTimeline(
                    sessionId = errSess.id,
                    lastError = SessionErrorPayload(error = RPCError(message = "compile failed")),
                ),
            ),
            plans = mapOf(
                approvalSess.id to listOf(
                    PlanStep("s1", "Prepare notes", ProtocolConstants.PLAN_DONE),
                    PlanStep("s2", "Push release", ProtocolConstants.PLAN_IN_PROGRESS),
                ),
            ),
        )
        val live1 = LocalPresenterRules.computeLiveActivityState(snapApproval)
        assertTrue(live1.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL, live1.status)
        assertEquals("sess-appr", live1.sessionId)
        assertEquals("mac-studio", live1.hostName)
        assertEquals("skein", live1.projectName)
        assertEquals(1, live1.pendingApprovalCount)
        assertEquals(1, live1.runningSessionCount)
        assertEquals(ProtocolConstants.BOUNDARY_DESTRUCTIVE_GIT, live1.topApprovalBoundary)
        assertEquals(1, live1.planDone)
        assertEquals(2, live1.planTotal)
        assertEquals("Push release", live1.planCurrentStep)

        // 2) running beats error and extracts active tool
        val snapRunning = snapApproval.copy(
            approvals = emptyMap(),
            sessions = mapOf(runningSess.id to runningSess, errSess.id to errSess),
            timelines = mapOf(
                runningSess.id to SessionTimeline(
                    sessionId = runningSess.id,
                    toolCalls = listOf(
                        ToolCallState(toolCallId = "tc-1", name = "go_test", status = "running"),
                    ),
                ),
                errSess.id to SessionTimeline(
                    sessionId = errSess.id,
                    lastError = SessionErrorPayload(error = RPCError(message = "compile failed")),
                ),
            ),
        )
        val live2 = LocalPresenterRules.computeLiveActivityState(snapRunning)
        assertTrue(live2.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_RUNNING, live2.status)
        assertEquals("sess-run", live2.sessionId)
        assertEquals("go_test", live2.activeTool)

        // 3) error surfaced when nothing running or waiting approval (active = false, terminal state)
        val snapError = snapRunning.copy(
            sessions = mapOf(errSess.id to errSess),
        )
        val live3 = LocalPresenterRules.computeLiveActivityState(snapError)
        assertFalse(live3.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_ERROR, live3.status)
        assertEquals("sess-err", live3.sessionId)

        // 4) all idle -> inactive
        val idleSess = errSess.copy(status = ProtocolConstants.SESSION_IDLE)
        val snapIdle = StateSnapshot(
            hosts = listOf(host),
            projects = listOf(proj),
            sessions = mapOf(idleSess.id to idleSess),
        )
        val live4 = LocalPresenterRules.computeLiveActivityState(snapIdle)
        assertFalse(live4.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_IDLE, live4.status)
    }

    @Test
    fun `SkeinAppViewModel syncs LiveActivityBridge on state theme language updates and ends on idle`() =
        runTest(UnconfinedTestDispatcher()) {
            val bridge = RecordingLiveActivityBridge()
            val runningSess = Session(
                id = "sess-live-1",
                hostId = "h1",
                projectId = "p1",
                title = "Build Android APK",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_RUNNING,
            )
            val client = StatefulStubClient(
                StateSnapshot(
                    hosts = listOf(HostState(host = HostInfo(id = "h1", name = "workstation", connected = true))),
                    projects = listOf(Project(id = "p1", hostId = "h1", name = "skein")),
                    sessions = mapOf(runningSess.id to runningSess),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                liveActivityBridge = bridge,
                scope = this,
            )

            assertTrue(vm.uiState.value.liveActivitySnapshot.active)
            assertEquals(1, bridge.syncCalls.size)
            assertEquals("sess-live-1", bridge.syncCalls.last().snapshot.sessionId)
            assertEquals(SkeinThemeId.ZERON_DARK.id, bridge.syncCalls.last().themeId)
            assertEquals(0, bridge.endCount)

            // Theme change resyncs active Live Activity with new palette
            vm.setTheme(SkeinThemeId.ZERON_LIGHT)
            assertEquals(2, bridge.syncCalls.size)
            assertEquals(SkeinThemeId.ZERON_LIGHT.id, bridge.syncCalls.last().themeId)

            // Language change resyncs active Live Activity with new locale
            vm.setLanguage(AppLanguage.ZH_CN)
            assertEquals(3, bridge.syncCalls.size)
            assertEquals("zh-CN", bridge.syncCalls.last().locale)

            // Transition to idle invokes end()
            client.setSnapshot(
                StateSnapshot(
                    hosts = listOf(HostState(host = HostInfo(id = "h1", name = "workstation", connected = true))),
                    projects = listOf(Project(id = "p1", hostId = "h1", name = "skein")),
                    sessions = mapOf(runningSess.id to runningSess.copy(status = ProtocolConstants.SESSION_IDLE)),
                ),
            )
            assertFalse(vm.uiState.value.liveActivitySnapshot.active)
            assertEquals(1, bridge.endCount)
            vm.close()
        }

    @Test
    fun `handleDeepLink routes skein session and approvals links cleanly`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = true),
                demoClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )

            vm.handleDeepLink("skein://session/sess-ssh-pinning?host=host-devbox")
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertEquals(DetailRoute.ThreadTimeline("sess-ssh-pinning"), vm.uiState.value.detailRoute)

            vm.handleDeepLink("skein://approvals")
            assertEquals(MainTab.APPROVALS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)

            // Unrelated or blank URLs leave current navigation state untouched
            vm.handleDeepLink("https://example.com/unrelated")
            vm.handleDeepLink("   ")
            assertEquals(MainTab.APPROVALS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)
            vm.close()
        }
}
