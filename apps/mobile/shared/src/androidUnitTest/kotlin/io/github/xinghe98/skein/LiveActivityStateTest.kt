package io.github.xinghe98.skein

import io.github.xinghe98.skein.audio.SkeinSoundCue
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LiveActivityBridge
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.MobileNotificationEvent
import io.github.xinghe98.skein.bridge.MobileNotificationKind
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.bridge.MutablePushTokenSource
import io.github.xinghe98.skein.bridge.NotificationBridge
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.LiveActivityPayload
import io.github.xinghe98.skein.protocol.LiveActivityRowDto
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.PushDeviceRecordDto
import io.github.xinghe98.skein.protocol.PushPreferencesDto
import io.github.xinghe98.skein.protocol.PushStatusResultDto
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.RegisterPushDeviceParamsDto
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

    private class RecordingNotificationBridge : NotificationBridge {
        val events = mutableListOf<MobileNotificationEvent>()
        val cancelledSessions = mutableListOf<String>()
        var cancelApprovalsCount: Int = 0
        val badgeCounts = mutableListOf<Int>()
        val foregroundCalls = mutableListOf<Boolean>()

        override fun notify(event: MobileNotificationEvent) {
            events += event
        }

        override fun cancelForSession(sessionId: String) {
            cancelledSessions += sessionId
        }

        override fun cancelApprovals() {
            cancelApprovalsCount++
        }

        override fun updateBadgeCount(count: Int) {
            badgeCounts += count
        }

        override fun setAppInForeground(inForeground: Boolean) {
            foregroundCalls += inForeground
        }
    }

    private class StatefulStubClient(
        initialSnapshot: StateSnapshot,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
        override val issuedTokens: Flow<IssuedTokenEvent> = MutableSharedFlow<IssuedTokenEvent>().asSharedFlow()
        private val _securityAlerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _securityAlerts.asSharedFlow()

        val registeredPushCalls = mutableListOf<Pair<String, RegisterPushDeviceParamsDto>>()
        val unregisteredPushCalls = mutableListOf<Pair<String, String>>()
        private val devicesByHost = LinkedHashMap<String, MutableMap<String, PushDeviceRecordDto>>()

        fun setSnapshot(next: StateSnapshot) {
            _state.update { it.copy(snapshot = next) }
        }

        fun emitSecurityAlert(alert: SecurityAlertEvent) {
            _securityAlerts.tryEmit(alert)
        }

        override suspend fun registerPushDevice(
            hostId: String,
            params: RegisterPushDeviceParamsDto,
        ): Result<PushDeviceRecordDto> {
            registeredPushCalls += hostId to params
            val record = PushDeviceRecordDto(
                deviceId = params.deviceId,
                platform = params.platform,
                environment = params.environment,
                topic = params.topic,
                locale = params.locale,
                prefs = params.prefs ?: PushPreferencesDto(),
                hasAlertToken = params.token.isNotBlank(),
                hasLiveActivityToken = params.liveActivityToken.isNotBlank(),
                hasLiveActivityStartToken = params.liveActivityStartToken.isNotBlank(),
            )
            devicesByHost.getOrPut(hostId) { LinkedHashMap() }[params.deviceId] = record
            return Result.success(record)
        }

        override suspend fun unregisterPushDevice(hostId: String, deviceId: String): Result<Unit> {
            unregisteredPushCalls += hostId to deviceId
            devicesByHost[hostId]?.remove(deviceId)
            return Result.success(Unit)
        }

        override suspend fun getPushStatus(hostId: String): Result<PushStatusResultDto> {
            val devices = devicesByHost[hostId]?.values?.toList().orEmpty()
            return Result.success(
                PushStatusResultDto(
                    relayConnected = true,
                    pushSupported = true,
                    registeredDevices = devices.size,
                    devices = devices,
                ),
            )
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
                preferences = InMemoryAppPreferences().apply { setLanguage(AppLanguage.EN_US) },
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

            // Unchanged locale/theme/snapshot must be deduplicated and not resync.
            vm.setLanguage(AppLanguage.ZH_CN)
            assertEquals(3, bridge.syncCalls.size)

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

    @Test
    fun `LocalPresenterRules excludes muted sessions from Live Activity projection`() {
        val host = HostState(
            host = HostInfo(id = "h1", name = "studio", connected = true),
            phase = ProtocolConstants.PHASE_LIVE,
        )
        val proj = Project(id = "p1", hostId = "h1", name = "skein")

        val mutedApproval = Session(
            id = "sess-muted-appr",
            hostId = "h1",
            projectId = "p1",
            title = "Muted approval",
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            muted = true,
            updatedAt = "2026-12-13T10:05:00Z",
        )
        val mutedRunning = Session(
            id = "sess-muted-run",
            hostId = "h1",
            projectId = "p1",
            title = "Muted worker",
            status = ProtocolConstants.SESSION_RUNNING,
            muted = true,
            updatedAt = "2026-12-13T10:04:00Z",
        )
        val mutedError = Session(
            id = "sess-muted-err",
            hostId = "h1",
            projectId = "p1",
            title = "Muted error",
            status = ProtocolConstants.SESSION_ERROR,
            muted = true,
            updatedAt = "2026-12-13T10:03:00Z",
        )
        val activeRunning = Session(
            id = "sess-unmuted-run",
            hostId = "h1",
            projectId = "p1",
            title = "Active unmuted worker",
            status = ProtocolConstants.SESSION_RUNNING,
            muted = false,
            updatedAt = "2026-12-13T10:00:00Z",
        )

        val snapWithUnmuted = StateSnapshot(
            hosts = listOf(host),
            projects = listOf(proj),
            sessions = listOf(mutedApproval, mutedRunning, mutedError, activeRunning).associateBy { it.id },
            approvals = mapOf(
                mutedApproval.id to listOf(
                    ApprovalRequest(
                        approvalId = "a-muted",
                        sessionId = mutedApproval.id,
                        command = "rm -rf /tmp/x",
                    ),
                ),
            ),
        )
        val live1 = LocalPresenterRules.computeLiveActivityState(snapWithUnmuted)
        assertTrue(live1.active)
        assertEquals("sess-unmuted-run", live1.sessionId)
        assertEquals(ProtocolConstants.LIVE_STATUS_RUNNING, live1.status)
        assertEquals(1, live1.activeCount)
        assertEquals(0, live1.attentionCount)
        assertEquals(0, live1.pendingApprovalCount)
        assertEquals(0, live1.failedCount)
        assertEquals(listOf("sess-unmuted-run"), live1.rows.map { it.sessionId })

        // When ALL active/approval/error sessions are muted, Live Activity stays inactive
        val snapOnlyMuted = snapWithUnmuted.copy(
            sessions = listOf(mutedApproval, mutedRunning, mutedError).associateBy { it.id },
        )
        val live2 = LocalPresenterRules.computeLiveActivityState(snapOnlyMuted)
        assertFalse(live2.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_IDLE, live2.status)
        assertTrue(live2.rows.isEmpty())
    }

    @Test
    fun `SkeinAppViewModel per-host baseline prevents cold reconnect noise and fires real incremental alerts`() =
        runTest(UnconfinedTestDispatcher()) {
            val notifBridge = RecordingNotificationBridge()
            val soundPlayer = SkeinSoundPlayer(headlessMode = true)
            val prefs = InMemoryAppPreferences(
                notificationPrefs = MobileNotificationPrefs(onlyWhenBackground = false),
            )
            val proj = Project(id = "p1", hostId = "h1", name = "skein")

            // Step 1: Cold reconnect (host still syncing) with pre-existing approval & error
            val syncingHost = HostState(
                host = HostInfo(id = "h1", name = "mac-studio", connected = false),
                phase = ProtocolConstants.PHASE_SYNCING_SEQ,
            )
            val preExistingSess = Session(
                id = "sess-hist",
                hostId = "h1",
                projectId = "p1",
                title = "Historical thread",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            )
            val preExistingAppr = ApprovalRequest(
                approvalId = "apr-hist",
                sessionId = preExistingSess.id,
                kind = ProtocolConstants.APPROVAL_COMMAND,
                command = "ls -la",
            )
            val client = StatefulStubClient(
                StateSnapshot(
                    hosts = listOf(syncingHost),
                    projects = listOf(proj),
                    sessions = mapOf(preExistingSess.id to preExistingSess),
                    approvals = mapOf(preExistingSess.id to listOf(preExistingAppr)),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { client },
                soundPlayer = soundPlayer,
                notificationBridge = notifBridge,
                scope = this,
            )
            vm.setAppInForeground(false)

            // Cold start must NOT fire alerts or sounds
            assertTrue(notifBridge.events.isEmpty())
            assertTrue(soundPlayer.recentCues().isEmpty())

            // Step 2: Host transitions to PHASE_LIVE with baseline state (still establishing baseline!)
            val liveHost = syncingHost.copy(
                host = syncingHost.host.copy(connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val runningSess = Session(
                id = "sess-run",
                hostId = "h1",
                projectId = "p1",
                title = "Main build",
                status = ProtocolConstants.SESSION_RUNNING,
                lastSeq = 10L,
            )
            val liveBaselineSnap = StateSnapshot(
                hosts = listOf(liveHost),
                projects = listOf(proj),
                sessions = mapOf(
                    preExistingSess.id to preExistingSess,
                    runningSess.id to runningSess,
                ),
                approvals = mapOf(preExistingSess.id to listOf(preExistingAppr)),
            )
            client.setSnapshot(liveBaselineSnap)

            // First PHASE_LIVE snapshot establishes baseline without spurious alerts/sounds
            assertTrue(notifBridge.events.isEmpty())
            assertTrue(soundPlayer.recentCues().isEmpty())

            // Step 3: Real incremental events after baseline
            val newApproval = ApprovalRequest(
                approvalId = "apr-live-cmd",
                sessionId = runningSess.id,
                kind = ProtocolConstants.APPROVAL_COMMAND,
                command = "git push origin release",
            )
            val newQuestion = ApprovalRequest(
                approvalId = "apr-live-q",
                sessionId = "sess-q",
                kind = ProtocolConstants.APPROVAL_QUESTION,
                boundary = ProtocolConstants.BOUNDARY_QUESTION,
                title = "Choose target env",
            )
            val questionSess = Session(
                id = "sess-q",
                hostId = "h1",
                projectId = "p1",
                title = "Release wizard",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            )
            val errorSess = Session(
                id = "sess-err",
                hostId = "h1",
                projectId = "p1",
                title = "Broken lint",
                status = ProtocolConstants.SESSION_ERROR,
                lastSeq = 20L,
            )
            val peerAlertMsg = PeerMessage(
                id = "pm-alert-1",
                projectId = "p1",
                fromTitle = "Peer Worker",
                kind = ProtocolConstants.PEER_MSG_ALERT,
                body = "Detected merge conflict on API contract",
            )
            client.setSnapshot(
                liveBaselineSnap.copy(
                    sessions = mapOf(
                        preExistingSess.id to preExistingSess,
                        runningSess.id to runningSess.copy(status = ProtocolConstants.SESSION_IDLE, lastSeq = 11L),
                        questionSess.id to questionSess,
                        errorSess.id to errorSess,
                    ),
                    approvals = mapOf(
                        preExistingSess.id to listOf(preExistingAppr),
                        runningSess.id to listOf(newApproval),
                        questionSess.id to listOf(newQuestion),
                    ),
                    timelines = mapOf(
                        errorSess.id to SessionTimeline(
                            sessionId = errorSess.id,
                            lastError = SessionErrorPayload(error = RPCError(message = "build failed")),
                            peerMessages = listOf(peerAlertMsg),
                        ),
                    ),
                ),
            )

            // Step 4: Security alert event
            client.emitSecurityAlert(
                SecurityAlertEvent(
                    hostId = "h1",
                    hostName = "mac-studio",
                    errorCode = ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
                    expected = "aa:bb",
                    actual = "cc:dd",
                ),
            )

            val kinds = notifBridge.events.map { it.kind }.toSet()
            assertTrue("Expected APPROVAL event", MobileNotificationKind.APPROVAL in kinds)
            assertTrue("Expected INPUT event", MobileNotificationKind.INPUT in kinds)
            assertTrue("Expected DONE event", MobileNotificationKind.DONE in kinds)
            assertTrue("Expected ERROR event", MobileNotificationKind.ERROR in kinds)
            assertTrue("Expected PEER_ALERT event", MobileNotificationKind.PEER_ALERT in kinds)
            assertTrue("Expected SECURITY_ALERT event", MobileNotificationKind.SECURITY_ALERT in kinds)
            assertFalse("Historical approval must not re-fire", notifBridge.events.any { it.id == "approval:apr-hist" })
            assertTrue(SkeinSoundCue.NEEDS_INPUT in soundPlayer.recentCues())
            assertTrue(SkeinSoundCue.DONE in soundPlayer.recentCues())
            assertTrue(SkeinSoundCue.ATTENTION in soundPlayer.recentCues())
            vm.close()
        }

    @Test
    fun `SkeinAppViewModel suppresses foreground alerts per onlyWhenBackground and active session while always delivering security alerts`() =
        runTest(UnconfinedTestDispatcher()) {
            val notifBridge = RecordingNotificationBridge()
            val prefs = InMemoryAppPreferences(
                notificationPrefs = MobileNotificationPrefs(onlyWhenBackground = true),
            )
            val liveHost = HostState(
                host = HostInfo(id = "h1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val proj = Project(id = "p1", hostId = "h1", name = "skein")
            val s1 = Session(id = "s-1", hostId = "h1", projectId = "p1", title = "Viewed", status = ProtocolConstants.SESSION_RUNNING, lastSeq = 1L)
            val s2 = Session(id = "s-2", hostId = "h1", projectId = "p1", title = "Other", status = ProtocolConstants.SESSION_RUNNING, lastSeq = 1L)
            val baseSnap = StateSnapshot(
                hosts = listOf(liveHost),
                projects = listOf(proj),
                sessions = mapOf(s1.id to s1, s2.id to s2),
            )
            val client = StatefulStubClient(baseSnap)
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { client },
                notificationBridge = notifBridge,
                scope = this,
            )

            // Foreground + onlyWhenBackground=true: regular DONE is suppressed
            vm.setAppInForeground(true)
            client.setSnapshot(
                baseSnap.copy(
                    sessions = mapOf(
                        s1.id to s1.copy(status = ProtocolConstants.SESSION_IDLE, lastSeq = 2L),
                        s2.id to s2,
                    ),
                ),
            )
            assertTrue(notifBridge.events.isEmpty())

            // Security alerts MUST fire even in foreground when onlyWhenBackground=true
            client.emitSecurityAlert(
                SecurityAlertEvent(
                    hostId = "h1",
                    hostName = "devbox",
                    errorCode = ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED,
                    expected = "",
                    actual = "",
                ),
            )
            assertEquals(listOf(MobileNotificationKind.SECURITY_ALERT), notifBridge.events.map { it.kind })

            // Foreground + onlyWhenBackground=false + viewing s-1: s-1 alerts suppressed, s-2 alerts delivered!
            vm.setNotificationPrefs(MobileNotificationPrefs(onlyWhenBackground = false))
            vm.openThread("s-1")
            assertTrue("s-1" in notifBridge.cancelledSessions)

            client.setSnapshot(
                baseSnap.copy(
                    sessions = mapOf(
                        s1.id to s1.copy(status = ProtocolConstants.SESSION_RUNNING, lastSeq = 3L),
                        s2.id to s2.copy(status = ProtocolConstants.SESSION_RUNNING, lastSeq = 3L),
                    ),
                ),
            )
            client.setSnapshot(
                baseSnap.copy(
                    sessions = mapOf(
                        s1.id to s1.copy(status = ProtocolConstants.SESSION_IDLE, lastSeq = 4L),
                        s2.id to s2.copy(status = ProtocolConstants.SESSION_IDLE, lastSeq = 4L),
                    ),
                ),
            )
            val doneEvents = notifBridge.events.filter { it.kind == MobileNotificationKind.DONE }
            assertEquals(listOf("s-2"), doneEvents.map { it.sessionId })

            // Background + onlyWhenBackground=true: even previously viewed s-1 now delivers alerts!
            vm.setNotificationPrefs(MobileNotificationPrefs(onlyWhenBackground = true))
            vm.setAppInForeground(false)
            client.setSnapshot(
                baseSnap.copy(
                    sessions = mapOf(
                        s1.id to s1.copy(status = ProtocolConstants.SESSION_RUNNING, lastSeq = 5L),
                        s2.id to s2.copy(status = ProtocolConstants.SESSION_IDLE, lastSeq = 5L),
                    ),
                ),
            )
            client.setSnapshot(
                baseSnap.copy(
                    sessions = mapOf(
                        s1.id to s1.copy(status = ProtocolConstants.SESSION_IDLE, lastSeq = 6L),
                        s2.id to s2.copy(status = ProtocolConstants.SESSION_IDLE, lastSeq = 6L),
                    ),
                ),
            )
            assertEquals(listOf("s-2", "s-1"), notifBridge.events.filter { it.kind == MobileNotificationKind.DONE }.map { it.sessionId })
            vm.close()
        }

    @Test
    fun `SkeinAppViewModel automatically registers updates and unregisters push devices when tokens or prefs change`() =
        runTest(UnconfinedTestDispatcher()) {
            val tokenSource = MutablePushTokenSource()
            val prefs = InMemoryAppPreferences()
            val liveHost = HostState(
                host = HostInfo(id = "h1", name = "mac-studio", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val client = StatefulStubClient(StateSnapshot(hosts = listOf(liveHost)))
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { client },
                pushTokenSource = tokenSource,
                scope = this,
            )

            // No tokens yet -> no registerPushDevice calls
            assertTrue(client.registeredPushCalls.isEmpty())

            // Token arrives -> automatically registers device and refreshes pushStatusByHost
            tokenSource.updateAlertToken(
                platform = ProtocolConstants.PUSH_PLATFORM_FCM,
                token = "fcm-token-1",
                environment = ProtocolConstants.PUSH_ENV_PRODUCTION,
                topic = "io.github.xinghe98.skein",
            )
            assertEquals(1, client.registeredPushCalls.size)
            val (firstHostId, firstParams) = client.registeredPushCalls.last()
            assertEquals("h1", firstHostId)
            assertEquals(ProtocolConstants.PUSH_PLATFORM_FCM, firstParams.platform)
            assertEquals("fcm-token-1", firstParams.token)
            assertEquals(1, vm.uiState.value.pushStatusByHost["h1"]?.registeredDevices)

            // Updating notification preferences re-registers with updated PushPreferencesDto
            vm.setNotificationPrefs(MobileNotificationPrefs(onDone = false, remotePushEnabled = true))
            assertEquals(2, client.registeredPushCalls.size)
            assertEquals(false, client.registeredPushCalls.last().second.prefs?.onDone)

            // Disabling remotePushEnabled automatically unregisters the device!
            vm.setNotificationPrefs(MobileNotificationPrefs(onDone = false, remotePushEnabled = false))
            assertEquals(1, client.unregisteredPushCalls.size)
            assertEquals("h1", client.unregisteredPushCalls.last().first)
            assertEquals(firstParams.deviceId, client.unregisteredPushCalls.last().second)
            assertEquals(0, vm.uiState.value.pushStatusByHost["h1"]?.registeredDevices)

            // Re-enabling remotePushEnabled automatically re-registers the device!
            vm.setNotificationPrefs(MobileNotificationPrefs(onDone = false, remotePushEnabled = true))
            assertEquals(3, client.registeredPushCalls.size)
            assertEquals(1, vm.uiState.value.pushStatusByHost["h1"]?.registeredDevices)
            vm.close()
        }

    @Test
    fun `computeLiveActivityState truncates long fields on unicode code points and keeps short text`() {
        val host = HostState(
            host = HostInfo(id = "h1", name = "studio", connected = true),
            phase = ProtocolConstants.PHASE_LIVE,
        )
        val proj = Project(id = "p1", hostId = "h1", name = "skein")
        val short = Session(
            id = "sess-short",
            hostId = "h1",
            projectId = "p1",
            title = "git push --force",
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-13T10:00:00Z",
        )
        val shortLive = LocalPresenterRules.computeLiveActivityState(
            StateSnapshot(
                hosts = listOf(host),
                projects = listOf(proj),
                sessions = mapOf(short.id to short),
            ),
        )
        assertEquals("git push --force", shortLive.title)
        assertEquals("git push --force", shortLive.rows.single().title)

        val longAscii = "A".repeat(130)
        val longTool = "tool-" + "Z".repeat(200)
        val longPlan = "P".repeat(200)
        val longCommand = "  " + "C".repeat(180) + " \n"
        val emojiTitle = "A".repeat(119) + "😀😀"
        val running = Session(
            id = "sess-long",
            hostId = "h1",
            projectId = "p1",
            title = "  $emojiTitle  ",
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            updatedAt = "2026-12-13T10:01:00Z",
        )
        val live = LocalPresenterRules.computeLiveActivityState(
            StateSnapshot(
                hosts = listOf(host),
                projects = listOf(proj),
                sessions = mapOf(running.id to running),
                plans = mapOf(
                    running.id to listOf(
                        PlanStep(id = "p1", title = longPlan, status = ProtocolConstants.PLAN_IN_PROGRESS),
                    ),
                ),
                approvals = mapOf(
                    running.id to listOf(
                        ApprovalRequest(
                            approvalId = "a1",
                            sessionId = running.id,
                            command = longCommand,
                        ),
                    ),
                ),
                timelines = mapOf(
                    running.id to SessionTimeline(
                        sessionId = running.id,
                        toolCalls = listOf(
                            ToolCallState(name = longTool, status = "running"),
                        ),
                    ),
                ),
            ),
        )
        val ellipsis = "…"
        assertEquals("A".repeat(119) + ellipsis, live.title)
        assertEquals("A".repeat(119) + ellipsis, live.rows.single().title)
        assertEquals("P".repeat(119) + ellipsis, live.planCurrentStep)
        assertEquals("C".repeat(119) + ellipsis, live.topApprovalSummary)
        assertEquals(longTool.take(119) + ellipsis, live.activeTool)
        assertFalse(live.title.contains("😀"))
        assertEquals(120, codePointCount(live.title))
        assertEquals(120, codePointCount(live.activeTool))
        assertEquals(longAscii.take(119) + ellipsis, truncatedForTest(longAscii))
    }

    private fun truncatedForTest(raw: String): String {
        val trimmed = raw.trim()
        if (codePointCount(trimmed) <= 120) return trimmed
        return trimmed.substring(0, offsetByCodePoints(trimmed, 119)).trimEnd() + "…"
    }

    private fun codePointCount(value: String): Int {
        var count = 0
        var i = 0
        while (i < value.length) {
            val ch = value[i]
            if (ch.code in 0xD800..0xDBFF && i + 1 < value.length && value[i + 1].code in 0xDC00..0xDFFF) {
                i += 2
            } else {
                i += 1
            }
            count++
        }
        return count
    }

    private fun offsetByCodePoints(value: String, codePoints: Int): Int {
        var count = 0
        var i = 0
        while (i < value.length && count < codePoints) {
            val ch = value[i]
            if (ch.code in 0xD800..0xDBFF && i + 1 < value.length && value[i + 1].code in 0xDC00..0xDFFF) {
                i += 2
            } else {
                i += 1
            }
            count++
        }
        return i
    }

}
