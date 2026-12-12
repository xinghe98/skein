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
import io.github.xinghe98.skein.protocol.LiveActivityRowDto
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
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

@OptIn(ExperimentalCoroutinesApi::class)
class LiveActivityStateTest {

    private class RecordingLiveActivityBridge : LiveActivityBridge {
        data class SyncCall(
            val snapshot: LiveActivitySnapshotDto,
            val themeId: String,
            val locale: String,
        )

        val syncCalls = mutableListOf<SyncCall>()
        val enabledCalls = mutableListOf<Boolean>()
        var endCount: Int = 0

        override fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String) {
            syncCalls += SyncCall(snapshot, themeId, locale)
        }

        override fun end() {
            endCount++
        }

        override fun setEnabled(enabled: Boolean) {
            enabledCalls += enabled
            super.setEnabled(enabled)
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
            themeId = SkeinThemeId.DUSK_DARK.id,
            locale = "zh-CN",
        )

        val encoded = ProtocolJson.encodeToString(LiveActivityPayload.serializer(), payload)
        val jsonObj = ProtocolJson.parseToJsonElement(encoded).jsonObject
        assertEquals("dusk_dark", jsonObj["theme_id"]?.jsonPrimitive?.content)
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
            assertEquals(SkeinThemeId.DUSK_LIGHT.id, bridge.syncCalls.last().themeId)
            assertEquals(0, bridge.endCount)

            // Theme change resyncs active Live Activity with new palette
            vm.setTheme(SkeinThemeId.DUSK_DARK)
            assertEquals(2, bridge.syncCalls.size)
            assertEquals(SkeinThemeId.DUSK_DARK.id, bridge.syncCalls.last().themeId)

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
            assertEquals(DetailRoute.Approvals, vm.uiState.value.detailRoute)

            // Unrelated or blank URLs leave current navigation state untouched
            vm.handleDeepLink("https://example.com/unrelated")
            vm.handleDeepLink("   ")
            assertEquals(DetailRoute.Approvals, vm.uiState.value.detailRoute)
            vm.close()
        }

    @Test
    fun `peer_spawn boundary projects through LiveActivityState round-trips payload and is handled in Swift widget`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(host = HostInfo(id = "h1", name = "studio-mac", connected = true))
            val proj = Project(id = "p1", hostId = "h1", name = "skein")
            val parentSess = Session(
                id = "sess-parent-spawn",
                hostId = "h1",
                projectId = "p1",
                title = "Orchestrator",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                updatedAt = "2026-12-12T12:00:00Z",
            )
            val spawnAppr = ApprovalRequest(
                approvalId = "apr-peer-spawn-1",
                sessionId = parentSess.id,
                boundary = ProtocolConstants.BOUNDARY_PEER_SPAWN,
                reasonCode = "peer_spawn",
                command = "Spawn child worker: Audit mobile tests",
                createdAt = "2026-12-12T12:00:05Z",
            )
            val snapshot = StateSnapshot(
                hosts = listOf(host),
                projects = listOf(proj),
                sessions = mapOf(parentSess.id to parentSess),
                approvals = mapOf(parentSess.id to listOf(spawnAppr)),
            )

            // 1) LocalPresenterRules preserves BOUNDARY_PEER_SPAWN on LiveActivitySnapshotDto
            val live = LocalPresenterRules.computeLiveActivityState(snapshot)
            assertTrue(live.active)
            assertEquals(ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL, live.status)
            assertEquals(parentSess.id, live.sessionId)
            assertEquals(1, live.pendingApprovalCount)
            assertEquals(ProtocolConstants.BOUNDARY_PEER_SPAWN, live.topApprovalBoundary)
            assertEquals("Spawn child worker: Audit mobile tests", live.topApprovalSummary)

            // 2) LiveActivityPayload JSON round-trip preserves "peer_spawn" wire value
            val payload = LiveActivityPayload(
                snapshot = live,
                themeId = SkeinThemeId.SKEIN_DARK.id,
                locale = "en-US",
            )
            val encoded = ProtocolJson.encodeToString(LiveActivityPayload.serializer(), payload)
            val snapObj = ProtocolJson.parseToJsonElement(encoded).jsonObject.getValue("snapshot").jsonObject
            assertEquals("peer_spawn", snapObj["top_approval_boundary"]?.jsonPrimitive?.content)
            assertEquals(payload, ProtocolJson.decodeFromString(LiveActivityPayload.serializer(), encoded))

            // 3) SkeinAppViewModel forwards peer_spawn boundary to LiveActivityBridge
            val bridge = RecordingLiveActivityBridge()
            val client = StatefulStubClient(snapshot)
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                liveActivityBridge = bridge,
                scope = this,
            )
            assertEquals(1, bridge.syncCalls.size)
            assertEquals(ProtocolConstants.BOUNDARY_PEER_SPAWN, bridge.syncCalls.last().snapshot.topApprovalBoundary)
            vm.close()

            // 4) iOS SwiftUI ActivityKit widget explicitly maps "peer_spawn" in boundaryLabel and boundaryColor
            val swiftWidgetFile = generateSequence(File(".").absoluteFile) { it.parentFile }
                .map { File(it, "apps/mobile/iosApp/SkeinLiveActivityWidget/SkeinLiveActivityWidget.swift") }
                .firstOrNull { it.exists() }
                ?: error("Could not locate SkeinLiveActivityWidget.swift from ${File(".").absolutePath}")
            val swiftSource = swiftWidgetFile.readText(Charsets.UTF_8)

            val labelStart = swiftSource.indexOf("func boundaryLabel(for boundary: String)")
            assertTrue("Missing boundaryLabel in SkeinLiveActivityWidget.swift", labelStart >= 0)
            val labelEnd = swiftSource.indexOf("default:", startIndex = labelStart)
            assertTrue("Unterminated boundaryLabel switch", labelEnd > labelStart)
            val labelBlock = swiftSource.substring(labelStart, labelEnd)
            assertTrue(
                "boundaryLabel must handle \"peer_spawn\"",
                labelBlock.contains("case \"peer_spawn\":"),
            )
            assertTrue(
                "boundaryLabel must localize \"peer_spawn\" for EN and ZH",
                labelBlock.contains("\"Peer Spawn\"") && labelBlock.contains("\"拉起子会话\""),
            )

            val colorStart = swiftSource.indexOf("static func boundaryColor(for boundary: String")
            assertTrue("Missing boundaryColor in SkeinLiveActivityWidget.swift", colorStart >= 0)
            val colorEnd = swiftSource.indexOf("default:", startIndex = colorStart)
            assertTrue("Unterminated boundaryColor switch", colorEnd > colorStart)
            val colorBlock = swiftSource.substring(colorStart, colorEnd)
            assertTrue(
                "boundaryColor must handle \"peer_spawn\"",
                colorBlock.contains("\"peer_spawn\""),
            )
        }

    @Test
    fun `LiveActivitySnapshotDto with multi-row counters and primary_phase round-trips canonical snake_case JSON`() {
        val dto = LiveActivitySnapshotDto(
            active = true,
            sessionId = "sess-appr-1",
            hostName = "devbox-lab",
            projectName = "skein",
            title = "Approve force push",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL,
            pendingApprovalCount = 2,
            runningSessionCount = 3,
            updatedAtUnixMs = 1_796_270_123_000L,
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "sess-appr-1",
                    hostName = "devbox-lab",
                    projectName = "skein",
                    title = "Approve force push",
                    harness = ProtocolConstants.HARNESS_CODEX,
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
                    updatedAtUnixMs = 1_796_270_123_000L,
                ),
                LiveActivityRowDto(
                    sessionId = "sess-input-2",
                    hostName = "devbox-lab",
                    projectName = "skein",
                    title = "Pick migration strategy",
                    harness = ProtocolConstants.HARNESS_OMP,
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_INPUT,
                    updatedAtUnixMs = 1_796_270_120_000L,
                ),
            ),
            activeCount = 5,
            attentionCount = 2,
            failedCount = 1,
            primaryPhase = ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
        )

        val encoded = ProtocolJson.encodeToString(LiveActivitySnapshotDto.serializer(), dto)
        val obj = ProtocolJson.parseToJsonElement(encoded).jsonObject
        assertEquals(5, obj["active_count"]?.jsonPrimitive?.content?.toInt())
        assertEquals(2, obj["attention_count"]?.jsonPrimitive?.content?.toInt())
        assertEquals(1, obj["failed_count"]?.jsonPrimitive?.content?.toInt())
        assertEquals("waiting_for_approval", obj["primary_phase"]?.jsonPrimitive?.content)

        val rowsJson = obj.getValue("rows").jsonArray
        assertEquals(2, rowsJson.size)
        val row0 = rowsJson[0].jsonObject
        assertEquals("sess-appr-1", row0["session_id"]?.jsonPrimitive?.content)
        assertEquals("devbox-lab", row0["host_name"]?.jsonPrimitive?.content)
        assertEquals("skein", row0["project_name"]?.jsonPrimitive?.content)
        assertEquals("waiting_for_approval", row0["phase"]?.jsonPrimitive?.content)
        assertEquals(1_796_270_123_000L, row0["updated_at_unix_ms"]?.jsonPrimitive?.content?.toLong())
        assertEquals("waiting_for_input", rowsJson[1].jsonObject["phase"]?.jsonPrimitive?.content)

        val decoded = ProtocolJson.decodeFromString(LiveActivitySnapshotDto.serializer(), encoded)
        assertEquals(dto, decoded)
    }

    @Test
    fun `LocalPresenterRules projects waiting_for_approval before waiting_for_input excludes archived sessions and caps rows at 5`() {
        val host = HostState(host = HostInfo(id = "h1", name = "mac-studio", connected = true))
        val proj = Project(id = "p1", hostId = "h1", name = "skein")

        // Question session has a NEWER updatedAt than command approval, yet approval must rank first
        val apprSess = Session(
            id = "sess-appr",
            hostId = "h1",
            projectId = "p1",
            title = "Approve git push",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            updatedAt = "2026-12-12T10:00:00Z",
        )
        val inputSess = Session(
            id = "sess-input",
            hostId = "h1",
            projectId = "p1",
            title = "Answer architecture question",
            harness = ProtocolConstants.HARNESS_OMP,
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            updatedAt = "2026-12-12T11:00:00Z",
        )
        val archivedRunning = Session(
            id = "sess-archived-run",
            hostId = "h1",
            projectId = "p1",
            title = "Archived background job",
            harness = ProtocolConstants.HARNESS_AGY,
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-12T12:00:00Z",
            archived = true,
        )
        val archivedApproval = Session(
            id = "sess-archived-appr",
            hostId = "h1",
            projectId = "p1",
            title = "Archived approval job",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            updatedAt = "2026-12-12T12:05:00Z",
            archived = true,
        )
        val runningSessions = (1..5).map { idx ->
            Session(
                id = "sess-run-$idx",
                hostId = "h1",
                projectId = "p1",
                title = "Worker $idx",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-12T09:0$idx:00Z",
            )
        }

        val snapshot = StateSnapshot(
            hosts = listOf(host),
            projects = listOf(proj),
            sessions = (listOf(apprSess, inputSess, archivedRunning, archivedApproval) + runningSessions)
                .associateBy { it.id },
            approvals = mapOf(
                apprSess.id to listOf(
                    ApprovalRequest(
                        approvalId = "a-cmd",
                        sessionId = apprSess.id,
                        kind = ProtocolConstants.APPROVAL_COMMAND,
                        command = "git push --force",
                        createdAt = "2026-12-12T10:01:00Z",
                    ),
                ),
                inputSess.id to listOf(
                    ApprovalRequest(
                        approvalId = "a-q",
                        sessionId = inputSess.id,
                        kind = ProtocolConstants.APPROVAL_QUESTION,
                        title = "Choose target branch",
                        createdAt = "2026-12-12T11:01:00Z",
                    ),
                ),
                archivedApproval.id to listOf(
                    ApprovalRequest(
                        approvalId = "a-arch",
                        sessionId = archivedApproval.id,
                        kind = ProtocolConstants.APPROVAL_COMMAND,
                        command = "rm -rf /tmp/old",
                        createdAt = "2026-12-12T12:06:00Z",
                    ),
                ),
            ),
        )

        val live = LocalPresenterRules.computeLiveActivityState(snapshot)
        assertTrue(live.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL, live.status)
        assertEquals(ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL, live.primaryPhase)
        assertEquals("sess-appr", live.sessionId)
        assertEquals(7, live.activeCount)
        assertEquals(2, live.attentionCount)
        assertEquals(5, live.runningSessionCount)
        assertEquals(2, live.pendingApprovalCount)
        assertEquals(0, live.failedCount)

        // Capped at 5 rows, ordered: approval -> input -> top 3 most-recent running, zero archived
        assertEquals(5, live.rows.size)
        assertEquals("sess-appr", live.rows[0].sessionId)
        assertEquals(ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL, live.rows[0].phase)
        assertEquals("sess-input", live.rows[1].sessionId)
        assertEquals(ProtocolConstants.LIVE_PHASE_WAITING_INPUT, live.rows[1].phase)
        assertEquals(
            listOf("sess-run-5", "sess-run-4", "sess-run-3"),
            live.rows.drop(2).map { it.sessionId },
        )
        assertTrue(live.rows.drop(2).all { it.phase == ProtocolConstants.LIVE_PHASE_RUNNING })
        assertTrue(live.rows.none { it.sessionId.startsWith("sess-archived") })
    }

    @Test
    fun `SkeinAppViewModel setLiveUpdatesEnabled ends active Live Activity stops forwarding and re-forwards when re-enabled`() =
        runTest(UnconfinedTestDispatcher()) {
            val bridge = RecordingLiveActivityBridge()
            val prefs = InMemoryAppPreferences(liveUpdatesEnabled = true)
            val host = HostState(host = HostInfo(id = "h1", name = "workstation", connected = true))
            val proj = Project(id = "p1", hostId = "h1", name = "skein")
            val running1 = Session(
                id = "sess-live-a",
                hostId = "h1",
                projectId = "p1",
                title = "Build Android APK",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_RUNNING,
            )
            val client = StatefulStubClient(
                StateSnapshot(
                    hosts = listOf(host),
                    projects = listOf(proj),
                    sessions = mapOf(running1.id to running1),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { client },
                liveActivityBridge = bridge,
                scope = this,
            )

            assertTrue(vm.uiState.value.liveUpdatesEnabled)
            assertEquals(1, bridge.syncCalls.size)
            assertEquals("sess-live-a", bridge.syncCalls.last().snapshot.sessionId)
            assertEquals(0, bridge.endCount)

            // Disabling ends the active Live Activity and persists preference
            vm.setLiveUpdatesEnabled(false)
            assertFalse(vm.uiState.value.liveUpdatesEnabled)
            assertFalse(prefs.isLiveUpdatesEnabled())
            assertEquals(1, bridge.endCount)
            assertEquals(listOf(true, false), bridge.enabledCalls)

            // Subsequent active snapshot and theme updates are NOT forwarded while disabled
            val running2 = running1.copy(id = "sess-live-b", title = "Verify Live Updates")
            client.setSnapshot(
                StateSnapshot(
                    hosts = listOf(host),
                    projects = listOf(proj),
                    sessions = mapOf(running2.id to running2),
                ),
            )
            vm.setTheme(SkeinThemeId.DUSK_DARK)
            assertEquals(1, bridge.syncCalls.size)

            // Re-enabling immediately re-forwards the latest active snapshot and theme
            vm.setLiveUpdatesEnabled(true)
            assertTrue(vm.uiState.value.liveUpdatesEnabled)
            assertTrue(prefs.isLiveUpdatesEnabled())
            assertEquals(listOf(true, false, true), bridge.enabledCalls)
            assertEquals(2, bridge.syncCalls.size)
            assertEquals("sess-live-b", bridge.syncCalls.last().snapshot.sessionId)
            assertEquals(SkeinThemeId.DUSK_DARK.id, bridge.syncCalls.last().themeId)
            vm.close()
        }
}
