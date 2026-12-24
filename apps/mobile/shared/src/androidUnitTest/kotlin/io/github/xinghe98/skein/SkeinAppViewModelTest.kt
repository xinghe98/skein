package io.github.xinghe98.skein

import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.audio.SkeinSoundCue
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.MobileNotificationEvent
import io.github.xinghe98.skein.bridge.NotificationBridge
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.Capabilities
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPolicy
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.QueueTurnResult
import io.github.xinghe98.skein.protocol.QueuedTurn
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.UsageSummaryParams
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.protocol.UsageTotals
import io.github.xinghe98.skein.protocol.calculateSyncProgressPercent
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.ApprovalPolicyMode
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinToastTone
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.state.matchesSessionFilter
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.DeleteSessionConfirmState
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
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SkeinAppViewModelTest {

    private class FakeMobileClient(
        initialState: ClientBridgeState = ClientBridgeState(),
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 16)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 16)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val restoredRecords = mutableListOf<StoredHostRecord>()
        val connectedHosts = mutableListOf<String>()
        val disconnectedHosts = mutableListOf<String>()
        val hydratedHosts = mutableListOf<String>()
        val hydratedTimelines = mutableListOf<Pair<String, String>>()
        var resumeConnectionsCalls = 0
        val startedTurns = mutableListOf<Pair<String, String>>()
        val steeredTurns = mutableListOf<Pair<String, String>>()
        val queuedTurns = mutableListOf<Pair<String, String>>()
        val queuedAttachments = mutableListOf<List<ContextAttachment>>()
        val dequeuedTurns = mutableListOf<Pair<String, String>>()
        val cancelledTurns = mutableListOf<String>()
        var dequeueFailure: Throwable? = null
        val retriedOptimistic = mutableListOf<String>()
        val dismissedOptimistic = mutableListOf<String>()
        val respondedApprovals = mutableListOf<Pair<String, String>>()
        val accessModeChanges = mutableListOf<Pair<String, String>>()
        val archivedSessions = mutableListOf<Pair<String, Boolean>>()
        val sessionStateUpdates = mutableListOf<Triple<String, Boolean?, Boolean?>>()
        val deletedSessions = mutableListOf<String>()
        val mergeCalls = mutableListOf<String>()
        val refreshModelsCalls = mutableListOf<Triple<String, String, Boolean>>()
        val usageSummaryCalls = mutableListOf<Pair<String, UsageSummaryParams>>()
        val setSessionModelCalls = mutableListOf<Triple<String, String, String>>()
        val setSessionHarnessCalls = mutableListOf<List<String>>()

        var failCreateSession: Throwable? = null
        var failStartTurn: Throwable? = null
        var mergeResultOverride: Result<String>? = null
        var setPeerPolicyHandler: (suspend (String, String, PeerPolicy) -> Result<Unit>)? = null
        var refreshHarnessModelsHandler: (suspend (String, String, Boolean) -> Result<List<HarnessInfo>>)? = null
        var getUsageSummaryHandler: (suspend (String, UsageSummaryParams) -> Result<UsageSummaryResult>)? = null
        var setSessionModelHandler: (suspend (String, String, String, String) -> Result<Unit>)? = null
        var setSessionHarnessHandler: (suspend (String, String, String, String, String) -> Result<Session>)? = null
        var restoreHostsHandler: (suspend (List<StoredHostRecord>) -> Unit)? = null
        var connectHostHandler: (suspend (String) -> Result<Unit>)? = null
        var createSessionHandler: (suspend (String, String, String) -> Result<Session>)? = null
        var startTurnWithAttachmentsHandler: (suspend (String, String, String, List<ContextAttachment>) -> Result<String>)? = null
        var hydrateSessionTimelineHandler: (suspend (String, String) -> Result<Unit>)? = null

        fun updateState(block: (ClientBridgeState) -> ClientBridgeState) {
            _state.update(block)
        }

        fun emitSecurityAlert(alert: SecurityAlertEvent) {
            _alerts.tryEmit(alert)
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) {
            restoredRecords += records
            restoreHostsHandler?.invoke(records)
        }

        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> = runCatching {
            val bundle = parsePairingPreview(bundleJson).getOrThrow()
            val host = HostInfo(
                id = "host-${bundle.hostName}",
                name = bundle.hostName,
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = bundle.wssUrl,
                certFingerprintSha256 = bundle.certFingerprintSha256,
                connected = true,
            )
            _tokens.tryEmit(IssuedTokenEvent(host.id, "tok_256bit_secret"))
            _state.update { cur ->
                val hs = HostState(host = host, activeMode = host.mode, phase = ProtocolConstants.PHASE_LIVE)
                cur.copy(snapshot = cur.snapshot.copy(hosts = cur.snapshot.hosts + hs))
            }
            host
        }

        override suspend fun connectHost(hostId: String): Result<Unit> {
            connectedHosts += hostId
            connectHostHandler?.let { return it(hostId) }
            return Result.success(Unit)
        }

        override suspend fun hydrateHostWorkspace(hostId: String): Result<Unit> {
            hydratedHosts += hostId
            return Result.success(Unit)
        }

        override suspend fun hydrateSessionTimeline(hostId: String, sessionId: String): Result<Unit> {
            hydratedTimelines += hostId to sessionId
            hydrateSessionTimelineHandler?.let { return it(hostId, sessionId) }
            return Result.success(Unit)
        }

        override suspend fun resumeConnections(): Result<Unit> {
            resumeConnectionsCalls += 1
            return Result.success(Unit)
        }

        override suspend fun disconnectHost(hostId: String): Result<Unit> {
            disconnectedHosts += hostId
            return Result.success(Unit)
        }

        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)

        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)

        override suspend fun refreshHarnessModels(
            hostId: String,
            harness: String,
            force: Boolean,
        ): Result<List<HarnessInfo>> {
            refreshModelsCalls += Triple(hostId, harness, force)
            refreshHarnessModelsHandler?.let { return it(hostId, harness, force) }
            return Result.success(emptyList())
        }

        override suspend fun getUsageSummary(
            hostId: String,
            params: UsageSummaryParams,
        ): Result<UsageSummaryResult> {
            usageSummaryCalls += hostId to params
            getUsageSummaryHandler?.let { return it(hostId, params) }
            return Result.success(UsageSummaryResult(hostId = hostId, range = params.range))
        }

        override suspend fun setSessionModelWithEffort(
            hostId: String,
            sessionId: String,
            model: String,
            reasoningEffort: String,
        ): Result<Unit> {
            setSessionModelCalls += Triple(sessionId, model, reasoningEffort)
            setSessionModelHandler?.let { return it(hostId, sessionId, model, reasoningEffort) }
            return Result.success(Unit)
        }

        override suspend fun setSessionHarnessWithEffort(
            hostId: String,
            sessionId: String,
            harness: String,
            model: String,
            reasoningEffort: String,
        ): Result<Session> {
            setSessionHarnessCalls += listOf(sessionId, harness, model, reasoningEffort)
            setSessionHarnessHandler?.let { return it(hostId, sessionId, harness, model, reasoningEffort) }
            val existing = _state.value.snapshot.sessions[sessionId]
            return Result.success(
                (existing ?: Session(id = sessionId, hostId = hostId)).copy(
                    harness = harness,
                    model = model,
                    reasoningEffort = reasoningEffort,
                ),
            )
        }

        override suspend fun fetchSessionDigest(hostId: String, sessionId: String) =
            Result.failure<io.github.xinghe98.skein.protocol.SessionDigest>(UnsupportedOperationException())

        override suspend fun startTurn(
            hostId: String,
            sessionId: String,
            prompt: String,
            clientMsgId: String,
        ): Result<String> {
            failStartTurn?.let { return Result.failure(it) }
            startedTurns += sessionId to prompt
            return Result.success("cmsg-start-1")
        }

        override suspend fun startTurnWithAttachments(
            hostId: String,
            sessionId: String,
            prompt: String,
            attachments: List<ContextAttachment>,
            clientMsgId: String,
        ): Result<String> {
            startTurnWithAttachmentsHandler?.let { return it(hostId, sessionId, prompt, attachments) }
            failStartTurn?.let { return Result.failure(it) }
            startedTurns += sessionId to prompt
            return Result.success("cmsg-start-att-1")
        }

        override suspend fun steerTurn(
            hostId: String,
            sessionId: String,
            turnId: String,
            instruction: String,
            clientMsgId: String,
        ): Result<String> {
            steeredTurns += sessionId to instruction
            return Result.success("cmsg-steer-1")
        }

        override suspend fun steerTurnWithAnnotations(
            hostId: String,
            sessionId: String,
            turnId: String,
            instruction: String,
            annotations: List<InlineAnnotation>,
            clientMsgId: String,
        ): Result<String> {
            steeredTurns += sessionId to instruction
            return Result.success("cmsg-steer-ann-1")
        }

        override suspend fun queueTurn(
            hostId: String,
            sessionId: String,
            prompt: String,
            attachments: List<ContextAttachment>,
        ): Result<QueueTurnResult> {
            queuedTurns += sessionId to prompt
            queuedAttachments += attachments
            val qid = "q-${queuedTurns.size}"
            _state.update { cur ->
                val tl = cur.snapshot.timelines[sessionId] ?: SessionTimeline(sessionId = sessionId)
                val nextTl = tl.copy(
                    queuedTurns = tl.queuedTurns + QueuedTurn(
                        queueId = qid,
                        sessionId = sessionId,
                        prompt = prompt,
                        attachments = attachments,
                    ),
                )
                cur.copy(snapshot = cur.snapshot.copy(timelines = cur.snapshot.timelines + (sessionId to nextTl)))
            }
            return Result.success(QueueTurnResult(queueId = qid, sessionId = sessionId, position = queuedTurns.size))
        }

        override suspend fun dequeueTurn(hostId: String, sessionId: String, queueId: String): Result<Unit> {
            dequeueFailure?.let { return Result.failure(it) }
            dequeuedTurns += sessionId to queueId
            _state.update { cur ->
                val tl = cur.snapshot.timelines[sessionId] ?: return@update cur
                val nextTl = tl.copy(queuedTurns = tl.queuedTurns.filterNot { it.queueId == queueId })
                cur.copy(snapshot = cur.snapshot.copy(timelines = cur.snapshot.timelines + (sessionId to nextTl)))
            }
            return Result.success(Unit)
        }

        override suspend fun createSessionAdvanced(
            hostId: String,
            projectId: String,
            worktreeId: String,
            worktreeBranch: String,
            baseBranch: String,
            title: String,
            harness: String,
            model: String,
            reasoningEffort: String,
            accessMode: String,
            createWorktree: Boolean,
            locale: String,
        ): Result<Session> {
            createSessionHandler?.let { return it(hostId, projectId, title) }
            failCreateSession?.let { return Result.failure(it) }
            val created = Session(
                id = "sess-created-1",
                projectId = projectId,
                worktreeId = worktreeId.ifBlank { "wt-auto" },
                hostId = hostId,
                title = title.ifBlank { "New" },
                harness = harness,
                model = model,
                accessMode = accessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO },
                reasoningEffort = reasoningEffort,
            )
            _state.update { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (created.id to created),
                    ),
                )
            }
            return Result.success(created)
        }

        override suspend fun archiveSession(hostId: String, sessionId: String, archived: Boolean): Result<Unit> {
            archivedSessions += sessionId to archived
            return Result.success(Unit)
        }

        override suspend fun setSessionState(
            hostId: String,
            sessionId: String,
            unread: Boolean?,
            muted: Boolean?,
            pinned: Boolean?,
        ): Result<Session> {
            sessionStateUpdates += Triple(sessionId, unread, muted)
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

        override suspend fun deleteSession(hostId: String, sessionId: String): Result<Unit> {
            deletedSessions += sessionId
            _state.update { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions - sessionId,
                    ),
                )
            }
            return Result.success(Unit)
        }

        override suspend fun setSessionAccessMode(hostId: String, sessionId: String, mode: String): Result<Unit> {
            accessModeChanges += sessionId to mode
            _state.update { cur ->
                val existing = cur.snapshot.sessions[sessionId] ?: return@update cur
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (sessionId to existing.copy(accessMode = mode)),
                    ),
                )
            }
            return Result.success(Unit)
        }

        override suspend fun setPeerPolicy(hostId: String, projectId: String, policy: PeerPolicy): Result<Unit> {
            setPeerPolicyHandler?.let { return it(hostId, projectId, policy) }
            val key = projectId.ifBlank { hostId }
            _state.update { cur ->
                cur.copy(snapshot = cur.snapshot.copy(peerPolicies = cur.snapshot.peerPolicies + (key to policy)))
            }
            return Result.success(Unit)
        }

        override suspend fun mergeWorktreeJSON(
            hostId: String,
            projectId: String,
            worktreeId: String,
            sourceBranch: String,
            targetBranch: String,
            strategy: String,
            commitMessage: String,
        ): Result<String> {
            mergeCalls += "$strategy:$commitMessage"
            return mergeResultOverride ?: Result.success("""{"merged":true}""")
        }

        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> {
            retriedOptimistic += clientMsgId
            return Result.success(Unit)
        }

        override suspend fun dismissOptimistic(clientMsgId: String): Boolean {
            dismissedOptimistic += clientMsgId
            return true
        }

        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> {
            cancelledTurns += sessionId
            return Result.success(Unit)
        }

        override suspend fun respondApproval(
            hostId: String,
            sessionId: String,
            approvalId: String,
            decision: String,
            note: String,
        ): Result<Unit> {
            respondedApprovals += approvalId to decision
            return Result.success(Unit)
        }

        override fun setLocale(localeTag: String) = Unit

        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> = runCatching {
            val bundle = ProtocolJson.decodeFromString<PairingBundle>(rawJson)
            require(bundle.hostName.isNotBlank() && (bundle.hasDirectWss || bundle.hasRelayFallback))
            bundle
        }

        override fun close() = Unit
    }

    @Test
    fun `pairing persists host and issued token and restores on relaunch`() = runTest(UnconfinedTestDispatcher()) {
        val tokenStore = InMemoryTokenStore()
        val client = FakeMobileClient()
        val vm = SkeinAppViewModel(
            tokenStore = tokenStore,
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            nowMsProvider = { 1_796_270_000_000L },
            scope = this,
        )

        val bundleJson = """
            {
              "schema_version": "v1",
              "host_name": "lab-gpu-01",
              "wss_url": "wss://100.84.12.9:49280/ws",
              "cert_fingerprint_sha256": "sha256:abc",
              "one_time_code": "SKN-9482-7310",
              "expires_at": "2026-12-03T04:00:00Z"
            }
        """.trimIndent()

        vm.onPairingInputChanged(bundleJson)
        val draft = vm.uiState.value.pairingDraft
        assertNotNull(draft.previewBundle)
        assertFalse(draft.isShortCodeHint)

        vm.submitPairingAndConnect()

        assertEquals("tok_256bit_secret", tokenStore.getToken("host-lab-gpu-01"))
        val savedHosts = tokenStore.getAllHosts()
        assertEquals(1, savedHosts.size)
        assertEquals("lab-gpu-01", savedHosts.first().host.name)
        assertEquals(MainTab.HOSTS, vm.uiState.value.currentTab)
        assertNull(vm.uiState.value.detailRoute)
        vm.close()

        val client2 = FakeMobileClient()
        val vm2 = SkeinAppViewModel(
            tokenStore = tokenStore,
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client2 },
            scope = this,
        )
        assertEquals(1, client2.restoredRecords.size)
        assertEquals("tok_256bit_secret", client2.restoredRecords.first().token)
        vm2.close()
    }

    @Test
    fun `short SKN code shows helpful hint instead of parse crash`() = runTest(UnconfinedTestDispatcher()) {
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { FakeMobileClient() },
            scope = this,
        )

        vm.onPairingInputChanged("SKN-9482-7310")
        val draft = vm.uiState.value.pairingDraft
        assertTrue(draft.isShortCodeHint)
        assertNull(draft.previewBundle)
        val err = draft.parseError as? UiMessageSpec.StringKeySpec
        assertEquals(SkeinStr.pairing_short_code_hint, err?.key)
        assertTrue(SkeinStringCatalog.resolve("en-US", SkeinStr.pairing_short_code_hint).isNotBlank())
        assertTrue(SkeinStringCatalog.resolve("zh-CN", SkeinStr.pairing_short_code_hint).isNotBlank())
        vm.close()
    }

    @Test
    fun `syncing_seq locks approvals until host finishes catchup`() = runTest(UnconfinedTestDispatcher()) {
        val appr = ApprovalRequest(
            approvalId = "appr-01",
            sessionId = "sess-1",
            command = "go test ./...",
        )
        val sess = Session(
            id = "sess-1",
            hostId = "host-1",
            title = "Test",
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
        )
        val syncingHost = HostState(
            host = HostInfo(id = "host-1", name = "lab"),
            phase = ProtocolConstants.PHASE_SYNCING_SEQ,
            syncLocalSeq = 10,
            syncTargetSeq = 50,
        )
        val client = FakeMobileClient(
            ClientBridgeState(
                snapshot = StateSnapshot(
                    hosts = listOf(syncingHost),
                    sessions = mapOf(sess.id to sess),
                    approvals = mapOf(sess.id to listOf(appr)),
                ),
            ),
        )
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            scope = this,
        )

        assertTrue(vm.uiState.value.isAnyHostSyncing)
        vm.respondToApproval(appr, ProtocolConstants.DECISION_APPROVE_ONCE)
        assertTrue(client.respondedApprovals.isEmpty())

        client.updateState { cur ->
            cur.copy(
                snapshot = cur.snapshot.copy(
                    hosts = listOf(syncingHost.copy(phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 50)),
                ),
            )
        }
        assertFalse(vm.uiState.value.isAnyHostSyncing)

        vm.respondToApproval(appr, ProtocolConstants.DECISION_APPROVE_ONCE)
        assertEquals(listOf("appr-01" to ProtocolConstants.DECISION_APPROVE_ONCE), client.respondedApprovals)
        vm.close()
    }

    @Test
    fun `cert mismatch and relay auth failure trigger non-dismissible security blocking alert`() =
        runTest(UnconfinedTestDispatcher()) {
            val client = FakeMobileClient()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            client.emitSecurityAlert(
                SecurityAlertEvent(
                    hostId = "host-mitm",
                    hostName = "mitm-box",
                    errorCode = ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
                    expected = "sha256:expected",
                    actual = "sha256:actual",
                ),
            )

            val alert1 = vm.uiState.value.securityAlert
            assertNotNull(alert1)
            assertFalse(alert1!!.isRelayAuthFailure)
            assertEquals("sha256:expected", alert1.expectedFingerprint)
            assertEquals("sha256:actual", alert1.actualFingerprint)

            vm.securityAlertRepinAndOpenPairing()
            assertNull(vm.uiState.value.securityAlert)
            assertEquals(DetailRoute.QrPairing, vm.uiState.value.detailRoute)
            assertTrue(client.disconnectedHosts.contains("host-mitm"))

            client.emitSecurityAlert(
                SecurityAlertEvent(
                    hostId = "host-relay",
                    hostName = "relay-box",
                    errorCode = ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED,
                    expected = "x25519:exp",
                    actual = "x25519:act",
                ),
            )
            val alert2 = vm.uiState.value.securityAlert
            assertNotNull(alert2)
            assertTrue(alert2!!.isRelayAuthFailure)

            vm.securityAlertDisconnectAndClose()
            assertNull(vm.uiState.value.securityAlert)
            assertTrue(client.disconnectedHosts.contains("host-relay"))
            vm.close()
        }

    @Test
    fun `capability gating queues running no-steer turns steers capable turns blocks unsupported cancel and dequeues`() =
        runTest(UnconfinedTestDispatcher()) {
            val noSteerRunning = Session(
                id = "sess-nosteer",
                hostId = "host-1",
                status = ProtocolConstants.SESSION_RUNNING,
                capabilities = Capabilities(canSteer = false, supportsCancel = false),
            )
            val steerCapableRunning = Session(
                id = "sess-steer",
                hostId = "host-1",
                status = ProtocolConstants.SESSION_RUNNING,
                capabilities = Capabilities(canSteer = true, supportsCancel = true),
            )
            val idleSession = Session(
                id = "sess-idle",
                hostId = "host-1",
                status = ProtocolConstants.SESSION_IDLE,
                capabilities = Capabilities(canSteer = false, supportsCancel = false),
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        sessions = mapOf(
                            noSteerRunning.id to noSteerRunning,
                            steerCapableRunning.id to steerCapableRunning,
                            idleSession.id to idleSession,
                        ),
                        timelines = mapOf(
                            steerCapableRunning.id to SessionTimeline(
                                sessionId = steerCapableRunning.id,
                                messages = listOf(TimelineMessage(id = "m1", turnId = "turn-7", content = "go")),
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

            // Running no-steer session sends directly via queueTurn with zero error banner
            vm.sendOrSteerMessage("sess-nosteer", "Keep it short")
            assertTrue(client.steeredTurns.isEmpty())
            assertTrue(client.startedTurns.isEmpty())
            assertEquals(listOf("sess-nosteer" to "Keep it short"), client.queuedTurns)
            assertNull(vm.uiState.value.bannerMessage)
            assertEquals(1, vm.uiState.value.timelines["sess-nosteer"]?.queuedTurns?.size)

            // Dequeue removes queued turn cleanly via bridge with zero error banner
            vm.dequeueTurn("sess-nosteer", "q-1")
            assertEquals(listOf("sess-nosteer" to "q-1"), client.dequeuedTurns)
            assertNull(vm.uiState.value.bannerMessage)
            assertTrue(vm.uiState.value.timelines["sess-nosteer"]?.queuedTurns.orEmpty().isEmpty())

            // Idle session still starts turn directly
            vm.sendOrSteerMessage("sess-idle", "Start fresh")
            assertEquals(listOf("sess-idle" to "Start fresh"), client.startedTurns)

            // No-cancel session still refuses cancel with ERR_CAPABILITY_UNSUPPORTED
            vm.cancelActiveTurn("sess-nosteer")
            assertTrue(client.cancelledTurns.isEmpty())
            val capErr = vm.uiState.value.bannerMessage as? UiMessageSpec.StringKeySpec
            assertEquals(SkeinStr.err_capability_unsupported, capErr?.key)

            // Steer-capable + cancel-capable session still steers & cancels directly
            vm.sendOrSteerMessage("sess-steer", "Focus on tests")
            assertEquals(listOf("sess-steer" to "Focus on tests"), client.steeredTurns)
            assertEquals(1, client.queuedTurns.size)

            vm.cancelActiveTurn("sess-steer")
            assertEquals(listOf("sess-steer"), client.cancelledTurns)

            // Dequeue failure surfaces localized error banner
            vm.dismissBanner()
            client.dequeueFailure = IllegalStateException(ProtocolConstants.ERR_SESSION_NOT_FOUND)
            vm.dequeueTurn("sess-nosteer", "q-missing")
            val deqErr = vm.uiState.value.bannerMessage as? UiMessageSpec.StringKeySpec
            assertEquals(SkeinStr.err_session_not_found, deqErr?.key)

            vm.retryOptimisticMessage("cmsg-fail-1")
            vm.dismissOptimisticMessage("cmsg-fail-1")
            assertEquals(listOf("cmsg-fail-1"), client.retriedOptimistic)
            assertEquals(listOf("cmsg-fail-1"), client.dismissedOptimistic)
            vm.close()
        }

    @Test
    fun `demo preview bridge client pairs connects issues token and removes host`() =
        runTest(UnconfinedTestDispatcher()) {
            val client = DemoPreviewBridgeClient()
            val bundleJson = """
                {
                  "schema_version": "v1",
                  "host_name": "stub-box",
                  "wss_url": "wss://100.84.12.9:49280/ws",
                  "cert_fingerprint_sha256": "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                  "one_time_code": "SKN-1234-5678",
                  "expires_at": "2030-12-03T04:00:00Z"
                }
            """.trimIndent()

            assertTrue(client.parsePairingPreview(bundleJson).isSuccess)
            assertTrue(client.parsePairingPreview("SKN-1234-5678").isFailure)

            val host = client.registerAndConnectPairing(bundleJson).getOrThrow()
            assertEquals("stub-box", host.name)
            assertTrue(host.connected)
            assertTrue(client.state.value.snapshot.hosts.any { it.host.id == host.id })

            client.removeHost(host.id).getOrThrow()
            assertFalse(client.state.value.snapshot.hosts.any { it.host.id == host.id })
            client.close()
        }

    @Test
    fun `draft session atomic creation and rollback preserves prompt and attachments on failure`() =
        runTest(UnconfinedTestDispatcher()) {
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = HostInfo(id = "host-1", name = "dev", connected = true),
                                phase = ProtocolConstants.PHASE_LIVE,
                            ),
                        ),
                        projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein", defaultBranch = "main")),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.startDraftSession(hostId = "host-1", projectId = "proj-1")
            val att = ContextAttachment(kind = "file", path = "pkg/mobile/bridge.go")
            vm.updateDraftSession {
                it.copy(
                    harness = ProtocolConstants.HARNESS_OMP,
                    prompt = "Ship KMP parity",
                    attachments = listOf(att),
                )
            }

            client.failCreateSession = IllegalStateException(ProtocolConstants.ERR_HARNESS_UNAVAILABLE)
            vm.submitDraftSession()
            val afterCreateFail = vm.uiState.value.draftSession
            assertNotNull(afterCreateFail)
            assertFalse(afterCreateFail!!.isSubmitting)
            assertEquals("Ship KMP parity", afterCreateFail.prompt)
            assertEquals(listOf(att), afterCreateFail.attachments)
            assertEquals(
                SkeinStr.err_harness_unavailable,
                (vm.uiState.value.bannerMessage as? UiMessageSpec.StringKeySpec)?.key,
            )

            client.failCreateSession = null
            client.failStartTurn = IllegalStateException(ProtocolConstants.ERR_SESSION_BUSY)
            vm.submitDraftSession()
            val afterTurnFail = vm.uiState.value.draftSession
            assertNotNull(afterTurnFail)
            assertFalse(afterTurnFail!!.isSubmitting)
            assertEquals("Ship KMP parity", afterTurnFail.prompt)
            assertTrue(client.archivedSessions.any { it.first == "sess-created-1" && it.second })

            client.failStartTurn = null
            vm.submitDraftSession()
            assertNull(vm.uiState.value.draftSession)
            assertEquals(DetailRoute.ThreadTimeline("sess-created-1"), vm.uiState.value.detailRoute)
            assertEquals(listOf("sess-created-1" to "Ship KMP parity"), client.startedTurns)
            vm.close()
        }

    @Test
    fun `plan mode toggle memorizes and restores base access mode orthogonally`() =
        runTest(UnconfinedTestDispatcher()) {
            val sess = Session(
                id = "sess-plan",
                hostId = "host-1",
                accessMode = ProtocolConstants.ACCESS_AUTO_EDIT,
            )
            val client = FakeMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(sessions = mapOf(sess.id to sess))),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.togglePlanMode(sess.id)
            assertEquals(ProtocolConstants.ACCESS_PLAN, vm.uiState.value.sessions.first().accessMode)
            assertEquals(ProtocolConstants.ACCESS_AUTO_EDIT, vm.uiState.value.nonPlanAccessModeBySession[sess.id])

            vm.togglePlanMode(sess.id)
            assertEquals(ProtocolConstants.ACCESS_AUTO_EDIT, vm.uiState.value.sessions.first().accessMode)
            assertEquals(
                listOf(sess.id to ProtocolConstants.ACCESS_PLAN, sess.id to ProtocolConstants.ACCESS_AUTO_EDIT),
                client.accessModeChanges,
            )
            vm.close()
        }

    @Test
    fun `peer policy optimistic update rolls back on failure and ignores stale out-of-order failures`() =
        runTest(UnconfinedTestDispatcher()) {
            val initialPolicy = PeerPolicy(policy = ProtocolConstants.PEER_POLICY_AMBIENT_READ)
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(peerPolicies = mapOf("proj-1" to initialPolicy)),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            client.setPeerPolicyHandler = { _, _, _ ->
                Result.failure(IllegalStateException(ProtocolConstants.ERR_PEER_DISABLED))
            }
            vm.updatePeerPolicy("host-1", "proj-1", PeerPolicy(policy = ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE))
            assertEquals(ProtocolConstants.PEER_POLICY_AMBIENT_READ, vm.uiState.value.peerPolicies["proj-1"]?.policy)
            assertEquals(
                SkeinStr.err_peer_disabled,
                (vm.uiState.value.bannerMessage as? UiMessageSpec.StringKeySpec)?.key,
            )

            val req1Gate = CompletableDeferred<Result<Unit>>()
            var callCount = 0
            client.setPeerPolicyHandler = { _, _, policy ->
                callCount++
                if (callCount == 1) {
                    req1Gate.await()
                } else {
                    client.updateState { cur ->
                        cur.copy(snapshot = cur.snapshot.copy(peerPolicies = cur.snapshot.peerPolicies + ("proj-1" to policy)))
                    }
                    Result.success(Unit)
                }
            }
            vm.updatePeerPolicy("host-1", "proj-1", PeerPolicy(policy = ProtocolConstants.PEER_POLICY_OFF))
            assertEquals(ProtocolConstants.PEER_POLICY_OFF, vm.uiState.value.peerPolicies["proj-1"]?.policy)

            vm.updatePeerPolicy("host-1", "proj-1", PeerPolicy(policy = ProtocolConstants.PEER_POLICY_ASK_ON_WAKE))
            assertEquals(ProtocolConstants.PEER_POLICY_ASK_ON_WAKE, vm.uiState.value.peerPolicies["proj-1"]?.policy)

            req1Gate.complete(Result.failure(IllegalStateException("stale failure")))
            assertEquals(ProtocolConstants.PEER_POLICY_ASK_ON_WAKE, vm.uiState.value.peerPolicies["proj-1"]?.policy)
            vm.close()
        }

    @Test
    fun `submitComposerMessage auto-queues when running with canSteer=false and promotes cleanly`() =
        runTest(UnconfinedTestDispatcher()) {
            val noSteer = Session(
                id = "sess-nosteer",
                hostId = "host-1",
                status = ProtocolConstants.SESSION_RUNNING,
                capabilities = Capabilities(canSteer = false, supportsCancel = true),
            )
            val canSteer = Session(
                id = "sess-cansteer",
                hostId = "host-1",
                status = ProtocolConstants.SESSION_RUNNING,
                capabilities = Capabilities(canSteer = true, supportsCancel = true),
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        sessions = mapOf(noSteer.id to noSteer, canSteer.id to canSteer),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            val att = ContextAttachment(kind = "file", path = "pkg/mobile/bridge.go")
            vm.submitComposerMessage(noSteer.id, "Run lint after build", listOf(att))
            assertEquals(listOf(noSteer.id to "Run lint after build"), client.queuedTurns)
            assertEquals(listOf(listOf(att)), client.queuedAttachments)
            assertTrue(client.steeredTurns.isEmpty())
            assertNull(vm.uiState.value.bannerMessage)

            val noSteerQueued = vm.uiState.value.timelines[noSteer.id]?.queuedTurns?.firstOrNull()
            assertNotNull(noSteerQueued)
            assertEquals(listOf(att), noSteerQueued!!.attachments)
            vm.dequeueTurn(noSteer.id, noSteerQueued.queueId)
            assertTrue(vm.uiState.value.timelines[noSteer.id]?.queuedTurns.orEmpty().isEmpty())
            assertNull(vm.uiState.value.bannerMessage)

            vm.submitComposerMessage(canSteer.id, "Check edge case")
            assertEquals(listOf(canSteer.id to "Check edge case"), client.steeredTurns)

            vm.queueTurn(canSteer.id, "Second check")
            val qid = vm.uiState.value.timelines[canSteer.id]?.queuedTurns?.first()?.queueId
            assertNotNull(qid)
            vm.promoteQueuedTurn(canSteer.id, qid!!)
            assertTrue(client.steeredTurns.any { it == (canSteer.id to "Second check") })
            assertTrue(client.dequeuedTurns.any { it == (canSteer.id to qid) })
            vm.close()
        }

    @Test
    fun `demo preview viewModel auto-queues and dequeues on running non-steering session without error`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = true),
                demoClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )

            val openCodeSession = vm.uiState.value.sessions.firstOrNull { it.id == "sess-eval-export" }
            assertNotNull(openCodeSession)
            assertEquals(ProtocolConstants.SESSION_RUNNING, openCodeSession!!.status)
            assertFalse(openCodeSession.capabilities.canSteer)

            vm.submitComposerMessage("sess-eval-export", "Continue after capability scan")
            assertNull(vm.uiState.value.bannerMessage)
            val queued = vm.uiState.value.timelines["sess-eval-export"]?.queuedTurns.orEmpty()
            assertEquals(1, queued.size)
            assertEquals("Continue after capability scan", queued.first().prompt)

            vm.dequeueTurn("sess-eval-export", queued.first().queueId)
            assertNull(vm.uiState.value.bannerMessage)
            assertTrue(vm.uiState.value.timelines["sess-eval-export"]?.queuedTurns.orEmpty().isEmpty())

            // Interrupt & send on non-steerable running session queues at head with interrupt=true
            vm.interruptAndSendMessage("sess-eval-export", "Stop and check logs instead")
            assertNull(vm.uiState.value.bannerMessage)
            val interrupted = vm.uiState.value.timelines["sess-eval-export"]?.queuedTurns.orEmpty()
            assertEquals(1, interrupted.size)
            assertEquals("Stop and check logs instead", interrupted.first().prompt)
            assertTrue(interrupted.first().interrupt)

            // Promoting a normal queued item on a non-steerable running session marks it interrupt=true at head
            vm.queueTurn("sess-eval-export", "Second queued note")
            val secondId = vm.uiState.value.timelines["sess-eval-export"]?.queuedTurns?.last()?.queueId
            assertNotNull(secondId)
            vm.promoteQueuedTurn("sess-eval-export", secondId!!)
            assertNull(vm.uiState.value.bannerMessage)
            val promotedHead = vm.uiState.value.timelines["sess-eval-export"]?.queuedTurns?.firstOrNull()
            assertNotNull(promotedHead)
            assertEquals(secondId, promotedHead!!.queueId)
            assertTrue(promotedHead.interrupt)
            vm.close()
        }

    @Test
    fun `mergeWorktree blocks empty or bare Merge branch messages and resolves conflicts via agent`() =
        runTest(UnconfinedTestDispatcher()) {
            val sess = Session(id = "sess-merge", hostId = "host-1", status = ProtocolConstants.SESSION_IDLE)
            val client = FakeMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(sessions = mapOf(sess.id to sess))),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.mergeWorktree("host-1", "proj-1", "wt-1", "feat/a", "main", "squash", "   ")
            assertTrue(client.mergeCalls.isEmpty())
            assertEquals(
                SkeinStr.commit_validation_empty,
                (vm.uiState.value.bannerMessage as? UiMessageSpec.StringKeySpec)?.key,
            )

            vm.mergeWorktree("host-1", "proj-1", "wt-1", "feat/a", "main", "squash", "Merge Branch 'feat/a' into main")
            assertTrue(client.mergeCalls.isEmpty())
            assertEquals(
                SkeinStr.commit_validation_bare_merge,
                (vm.uiState.value.bannerMessage as? UiMessageSpec.StringKeySpec)?.key,
            )

            client.mergeResultOverride = Result.failure(
                IllegalStateException("""ERR_WORKTREE_CONFLICT {"conflicts":["internal/a.go","pkg/b.go"]}"""),
            )
            vm.mergeWorktree("host-1", "proj-1", "wt-1", "feat/a", "main", "squash", "feat(core): clean summary")
            assertEquals(listOf("internal/a.go", "pkg/b.go"), vm.uiState.value.commitConflictFiles)

            vm.askAgentToResolveConflicts(sess.id, vm.uiState.value.commitConflictFiles)
            assertTrue(vm.uiState.value.commitConflictFiles.isEmpty())
            assertTrue(client.startedTurns.any { it.first == sess.id && it.second.contains("internal/a.go") && it.second.contains("pkg/b.go") })
            vm.close()
        }

    @Test
    fun `notification sound cues fire on approval, turn completion, and errors without startup noise`() =
        runTest(UnconfinedTestDispatcher()) {
            val soundPlayer = SkeinSoundPlayer(
                initialPrefs = NotificationSoundPrefs(enabled = true, onDone = true, onInput = true, onAttention = true),
                headlessMode = true,
            )
            val sess = Session(id = "sess-sound", hostId = "host-1", status = ProtocolConstants.SESSION_RUNNING)
            val host = HostState(host = HostInfo(id = "host-1", name = "dev"), phase = ProtocolConstants.PHASE_LIVE)
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(host),
                        sessions = mapOf(sess.id to sess),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                soundPlayer = soundPlayer,
                scope = this,
            )

            assertTrue(soundPlayer.recentCues().isEmpty())

            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        approvals = mapOf(sess.id to listOf(ApprovalRequest(approvalId = "a-1", sessionId = sess.id))),
                    ),
                )
            }
            assertEquals(listOf(SkeinSoundCue.NEEDS_INPUT), soundPlayer.recentCues())

            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(sess.id to sess.copy(status = ProtocolConstants.SESSION_IDLE)),
                    ),
                )
            }
            assertEquals(listOf(SkeinSoundCue.NEEDS_INPUT, SkeinSoundCue.DONE), soundPlayer.recentCues())

            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        timelines = mapOf(
                            sess.id to SessionTimeline(
                                sessionId = sess.id,
                                lastError = SessionErrorPayload(
                                    error = RPCError(errorCode = ProtocolConstants.ERR_PEER_RATE_LIMITED, message = "slow down"),
                                ),
                            ),
                        ),
                    ),
                )
            }
            assertEquals(
                listOf(SkeinSoundCue.NEEDS_INPUT, SkeinSoundCue.DONE, SkeinSoundCue.ATTENTION),
                soundPlayer.recentCues(),
            )
            vm.close()
        }

    @Test
    fun `cold start restores lastSeq and auto-reconnects saved hosts and persists advancing seq`() =
        runTest(UnconfinedTestDispatcher()) {
            var nowMs = 1_000_000L
            val host = HostInfo(id = "host-persist", name = "gpu-node", mode = ProtocolConstants.TRANSPORT_WSS, address = "wss://10.0.0.2/ws")
            val tokenStore = InMemoryTokenStore(
                listOf(StoredHostRecord(host = host, token = "tok-xyz", lastSeq = 42L)),
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(HostState(host = host, phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 42L)),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = tokenStore,
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                nowMsProvider = { nowMs },
                scope = this,
            )

            assertEquals(1, client.restoredRecords.size)
            assertEquals(42L, client.restoredRecords.first().lastSeq)
            assertEquals(listOf("host-persist"), client.connectedHosts)

            nowMs += 6_000L
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(HostState(host = host, phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 99L)),
                    ),
                )
            }
            assertEquals(99L, tokenStore.getAllHosts().first().lastSeq)

            nowMs += 1_000L
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(HostState(host = host, phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 120L)),
                    ),
                )
            }
            vm.close()
            assertEquals(120L, tokenStore.getAllHosts().first().lastSeq)
        }

    @Test
    fun `error localizer maps all newly added domain and peer codes and toUiActions binds cleanly`() =
        runTest(UnconfinedTestDispatcher()) {
            val expectedMap = mapOf(
                ProtocolConstants.ERR_PROJECT_NOT_FOUND to SkeinStr.err_project_not_found,
                ProtocolConstants.ERR_WORKTREE_NOT_FOUND to SkeinStr.err_worktree_not_found,
                ProtocolConstants.ERR_WORKTREE_CONFLICT to SkeinStr.err_worktree_conflict,
                ProtocolConstants.ERR_WORKTREE_DIRTY to SkeinStr.err_worktree_dirty,
                ProtocolConstants.ERR_HARNESS_UNAVAILABLE to SkeinStr.err_harness_unavailable,
                ProtocolConstants.ERR_PEER_DISABLED to SkeinStr.err_peer_disabled,
                ProtocolConstants.ERR_PEER_HOP_LIMIT_EXCEEDED to SkeinStr.err_peer_hop_limit_exceeded,
                ProtocolConstants.ERR_PEER_RATE_LIMITED to SkeinStr.err_peer_rate_limited,
                ProtocolConstants.ERR_PEER_SCOPE_DENIED to SkeinStr.err_peer_scope_denied,
                ProtocolConstants.ERR_PEER_TARGET_NOT_WORKING to SkeinStr.err_peer_target_not_working,
            )
            expectedMap.forEach { (code, key) ->
                val spec = SkeinErrorLocalizer.fromThrowable(IllegalStateException("failed with $code")) as? UiMessageSpec.StringKeySpec
                assertEquals("Mismatch for $code", key, spec?.key)
                assertTrue("Missing en-US translation for $key", SkeinStringCatalog.resolve("en-US", key).isNotBlank())
                assertTrue("Missing zh-CN translation for $key", SkeinStringCatalog.resolve("zh-CN", key).isNotBlank())
            }

            val notWorkingSpec = SkeinErrorLocalizer.fromRpcError(
                RPCError(
                    code = -32005,
                    errorCode = ProtocolConstants.ERR_PEER_TARGET_NOT_WORKING,
                    args = mapOf(
                        "to_session_id" to JsonPrimitive("sess-idle"),
                        "status" to JsonPrimitive(ProtocolConstants.SESSION_IDLE),
                    ),
                ),
            )
            assertEquals(
                "Target session is not working (idle); non-working sessions are read-only.",
                notWorkingSpec.resolve("en-US"),
            )
            assertEquals(
                "目标会话当前未在运行中（idle）；非运行中会话仅支持只读查阅。",
                notWorkingSpec.resolve("zh-CN"),
            )
            val notWorkingFallback = SkeinErrorLocalizer.fromRpcError(
                RPCError(
                    code = -32005,
                    errorCode = ProtocolConstants.ERR_PEER_TARGET_NOT_WORKING,
                ),
            )
            assertEquals(
                "Target session is not working (?); non-working sessions are read-only.",
                notWorkingFallback.resolve("en-US"),
            )
            assertEquals(
                "目标会话当前未在运行中（?）；非运行中会话仅支持只读查阅。",
                notWorkingFallback.resolve("zh-CN"),
            )

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { FakeMobileClient() },
                scope = this,
            )
            val actions = vm.toUiActions()
            actions.onOpenQuickPicker()
            assertTrue(vm.uiState.value.quickPickerOpen)
            actions.onCloseQuickPicker()
            assertFalse(vm.uiState.value.quickPickerOpen)
            vm.close()
        }

    @Test
    fun `sidebar group mode, sort order, and collapse state default to PROJECTS + UPDATED and persist cleanly`() =
        runTest(UnconfinedTestDispatcher()) {
            val prefs = InMemoryAppPreferences()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )

            assertEquals(SessionGroupMode.PROJECTS, vm.uiState.value.groupMode)
            assertEquals(SessionSortOrder.UPDATED, vm.uiState.value.sortOrder)
            assertTrue(vm.uiState.value.collapsedGroupKeys.isEmpty())
            assertTrue(vm.uiState.value.groupedSessions.isNotEmpty())
            assertEquals("project:proj-skein", vm.uiState.value.groupedSessions.first().key)

            val actions = vm.toUiActions()
            actions.onSetGroupMode(SessionGroupMode.HARNESS)
            assertEquals(SessionGroupMode.HARNESS, vm.uiState.value.groupMode)
            assertEquals(SessionGroupMode.HARNESS, prefs.getSessionGroupMode())
            assertEquals(
                listOf("omp", "opencode", "antigravity"),
                vm.uiState.value.groupedSessions.map { it.harness },
            )

            actions.onSetGroupMode(SessionGroupMode.RECENT)
            actions.onSetSortOrder(SessionSortOrder.CREATED)
            assertEquals(SessionSortOrder.CREATED, vm.uiState.value.sortOrder)
            assertEquals(SessionSortOrder.CREATED, prefs.getSessionSortOrder())
            assertEquals(
                "sess-relay-bench",
                vm.uiState.value.groupedSessions.first().sessionIds.first(),
            )

            actions.onToggleGroupCollapsed("project:proj-skein")
            assertTrue("project:proj-skein" in vm.uiState.value.collapsedGroupKeys)
            actions.onToggleGroupCollapsed("project:proj-skein")
            assertFalse("project:proj-skein" in vm.uiState.value.collapsedGroupKeys)

            val filtered = actions.groupedSessions?.invoke(
                SessionGroupMode.PROJECTS,
                SessionSortOrder.UPDATED,
                "pinning",
            ).orEmpty()
            assertEquals(1, filtered.size)
            assertEquals(listOf("sess-ssh-pinning"), filtered.first().sessionIds)

            vm.close()
        }

    @Test
    fun `back navigation closes draft thread, real thread, and pairing atomically without resurrecting draft`() =
        runTest(UnconfinedTestDispatcher()) {
            val client = DemoPreviewBridgeClient()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()
            val proj = vm.uiState.value.projects.first()
            val firstSession = vm.uiState.value.sessions.first()

            // 1. Draft thread -> closeDetail returns cleanly to MainTabs (draftSession + detailRoute both null)
            actions.onStartDraftSession(proj.hostId, proj.id, "")
            assertNotNull(vm.uiState.value.draftSession)
            assertNull(vm.uiState.value.detailRoute)
            actions.onCloseDetail()
            assertNull(vm.uiState.value.draftSession)
            assertNull(vm.uiState.value.detailRoute)

            // 2. Real thread -> startDraftSession clears detailRoute -> closeDetail returns cleanly
            actions.onOpenThread(firstSession.id)
            assertEquals(DetailRoute.ThreadTimeline(firstSession.id), vm.uiState.value.detailRoute)
            actions.onStartDraftSession(proj.hostId, proj.id, "")
            assertNull(vm.uiState.value.detailRoute)
            assertNotNull(vm.uiState.value.draftSession)
            actions.onCloseDetail()
            assertNull(vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.draftSession)

            // 3. Draft -> openPairing clears draft -> closeDetail returns cleanly
            actions.onStartDraftSession(proj.hostId, proj.id, "")
            actions.onOpenPairing()
            assertEquals(DetailRoute.QrPairing, vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.draftSession)
            actions.onCloseDetail()
            assertNull(vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.draftSession)

            // 4. Draft -> selectTab clears both detailRoute and draftSession
            actions.onStartDraftSession(proj.hostId, proj.id, "")
            actions.onSelectTab(MainTab.SETTINGS)
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.draftSession)

            vm.close()
        }

    @Test
    fun `refreshHarnessModels resolves host fallback, deduplicates in-flight refresh, updates models, and surfaces inline errors`() =
        runTest(UnconfinedTestDispatcher()) {
            val pairedHost = HostState(
                host = HostInfo(id = "host-MY-PC", name = "MY-PC", mode = ProtocolConstants.TRANSPORT_WSS, connected = true),
                activeMode = ProtocolConstants.TRANSPORT_WSS,
                phase = ProtocolConstants.PHASE_LIVE,
                harnesses = listOf(
                    HarnessInfo(kind = ProtocolConstants.HARNESS_CODEX, displayName = "Codex", available = true),
                ),
            )
            val legacySession = Session(
                id = "sess-legacy",
                hostId = "local",
                projectId = "proj-1",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_IDLE,
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(pairedHost),
                        sessions = mapOf(legacySession.id to legacySession),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. Legacy "local" hostId defensively resolves to the single live paired host
            assertEquals("host-MY-PC", vm.uiState.value.resolveHostId("local"))
            assertEquals("host-MY-PC", vm.uiState.value.resolveHostState("local")?.host?.id)

            // 2. In-flight refresh tracks busy state, deduplicates duplicate clicks, and merges refreshed models
            val gate = CompletableDeferred<Result<List<HarnessInfo>>>()
            client.refreshHarnessModelsHandler = { _, _, _ -> gate.await() }

            vm.refreshHarnessModels("local", ProtocolConstants.HARNESS_CODEX, force = true)
            assertTrue(vm.uiState.value.isRefreshingModels("local", ProtocolConstants.HARNESS_CODEX))
            assertEquals(listOf(Triple("host-MY-PC", "codex", true)), client.refreshModelsCalls)

            // Duplicate request for same host+harness while in-flight is ignored
            vm.refreshHarnessModels("host-MY-PC", ProtocolConstants.HARNESS_CODEX, force = true)
            assertEquals(1, client.refreshModelsCalls.size)

            gate.complete(
                Result.success(
                    listOf(
                        HarnessInfo(
                            kind = ProtocolConstants.HARNESS_CODEX,
                            displayName = "Codex",
                            available = true,
                            catalogStatus = "ready",
                            models = listOf(
                                ModelInfo(id = "gpt-5.4-codex", displayName = "GPT-5.4 Codex", default = true, efforts = listOf("low", "medium", "high")),
                            ),
                        ),
                    ),
                ),
            )
            assertFalse(vm.uiState.value.isRefreshingModels("host-MY-PC", ProtocolConstants.HARNESS_CODEX))
            assertNull(vm.uiState.value.modelRefreshError)
            val updatedCodex = vm.uiState.value.hosts.first().harnesses.first { it.kind == ProtocolConstants.HARNESS_CODEX }
            assertEquals(listOf("gpt-5.4-codex"), updatedCodex.models.map { it.id })

            // 3. Non-forced auto-refresh error stays silent; forced refresh failure surfaces inline error
            client.refreshHarnessModelsHandler = { _, _, _ -> Result.failure(IllegalStateException("ERR_RELAY_UNREACHABLE")) }
            vm.refreshHarnessModels("host-MY-PC", ProtocolConstants.HARNESS_CODEX, force = false)
            assertNull(vm.uiState.value.modelRefreshError)

            vm.refreshHarnessModels("host-MY-PC", ProtocolConstants.HARNESS_CODEX, force = true)
            assertNotNull(vm.uiState.value.modelRefreshError)
            assertEquals(
                SkeinStr.err_relay_unreachable,
                (vm.uiState.value.modelRefreshError as? UiMessageSpec.StringKeySpec)?.key,
            )
            vm.clearModelRefreshError()
            assertNull(vm.uiState.value.modelRefreshError)

            // 4. Disconnected host surfaces inline error immediately without invoking RPC
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            pairedHost.copy(
                                host = pairedHost.host.copy(connected = false),
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                            ),
                        ),
                    ),
                )
            }
            val callsBeforeDisconnect = client.refreshModelsCalls.size
            vm.refreshHarnessModels("host-MY-PC", ProtocolConstants.HARNESS_CODEX, force = true)
            assertEquals(callsBeforeDisconnect, client.refreshModelsCalls.size)
            assertEquals(
                SkeinStr.err_relay_unreachable,
                (vm.uiState.value.modelRefreshError as? UiMessageSpec.StringKeySpec)?.key,
            )

            vm.close()
        }

    @Test
    fun `disconnect closeDetail and openThread preserves conversation history and triggers auto-reconnect and backfill`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(id = "host-1", name = "workstation", mode = ProtocolConstants.TRANSPORT_WSS, connected = true)
            val liveHostState = HostState(host = host, activeMode = host.mode, phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 12L)
            val sess1 = Session(id = "sess-history", hostId = host.id, projectId = "proj-1", title = "Existing thread")
            val sess2 = Session(id = "sess-unhydrated", hostId = host.id, projectId = "proj-1", title = "Unhydrated thread")
            val initialMessages = listOf(
                TimelineMessage(id = "m-1", seq = 10L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "First question"),
                TimelineMessage(id = "m-2", seq = 11L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "First answer"),
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(liveHostState),
                        sessions = mapOf(sess1.id to sess1, sess2.id to sess2),
                        timelines = mapOf(
                            sess1.id to SessionTimeline(sessionId = sess1.id, messages = initialMessages),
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

            // 1. Open existing hydrated thread -> no redundant hydrateHost or hydrateSessionTimeline call
            vm.openThread(sess1.id)
            assertEquals(DetailRoute.ThreadTimeline(sess1.id), vm.uiState.value.detailRoute)
            assertEquals(2, vm.uiState.value.timelines[sess1.id]?.messages?.size)
            assertTrue(client.hydratedHosts.isEmpty())
            assertTrue(client.hydratedTimelines.isEmpty())

            // 2. Host disconnects (with empty timelines in snapshot) and user exits detail screen
            val disconnectedHostState = liveHostState.copy(
                host = host.copy(connected = false),
                phase = ProtocolConstants.PHASE_DISCONNECTED,
            )
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(disconnectedHostState),
                        timelines = emptyMap(),
                    ),
                )
            }
            vm.closeDetail()
            assertNull(vm.uiState.value.detailRoute)
            assertEquals(
                listOf("First question", "First answer"),
                vm.uiState.value.timelines[sess1.id]?.messages?.map { it.content },
            )

            // 3. Re-entering thread while disconnected preserves history AND triggers connectHost
            vm.openThread(sess1.id)
            assertEquals(DetailRoute.ThreadTimeline(sess1.id), vm.uiState.value.detailRoute)
            assertEquals(
                listOf("First question", "First answer"),
                vm.uiState.value.timelines[sess1.id]?.messages?.map { it.content },
            )
            assertEquals(listOf("host-1"), client.connectedHosts)

            // 4. Opening an unhydrated thread while disconnected reconnects, and transitioning to LIVE triggers targeted hydrateSessionTimeline
            vm.openThread(sess2.id)
            assertEquals(listOf("host-1", "host-1"), client.connectedHosts)
            assertTrue(client.hydratedHosts.isEmpty())
            assertTrue(client.hydratedTimelines.isEmpty())

            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(liveHostState),
                    ),
                )
            }
            assertTrue(client.hydratedHosts.isEmpty())
            assertEquals(listOf("host-1" to sess2.id), client.hydratedTimelines)

            // 5. Opening an unhydrated thread while already LIVE immediately triggers targeted hydrateSessionTimeline
            vm.closeDetail()
            vm.openThread(sess2.id)
            assertTrue(client.hydratedHosts.isEmpty())
            assertEquals(listOf("host-1" to sess2.id, "host-1" to sess2.id), client.hydratedTimelines)

            vm.close()
        }

    @Test
    fun `transient empty timeline snapshot during reconnect preserves cached messages while merging non-transcript fields`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(id = "host-1", name = "workstation", mode = ProtocolConstants.TRANSPORT_WSS, connected = true)
            val sess = Session(id = "sess-1", hostId = host.id, projectId = "proj-1", title = "Active thread")
            val cachedMessages = listOf(
                TimelineMessage(id = "m-1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "Hello"),
                TimelineMessage(id = "m-2", seq = 2L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Hi there"),
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(HostState(host = host, phase = ProtocolConstants.PHASE_LIVE)),
                        sessions = mapOf(sess.id to sess),
                        timelines = mapOf(
                            sess.id to SessionTimeline(sessionId = sess.id, messages = cachedMessages),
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

            vm.openThread(sess.id)

            // Transient syncing snapshot with blank transcript but non-empty queuedTurns and lastError
            val transientErr = SessionErrorPayload(
                error = RPCError(errorCode = ProtocolConstants.ERR_RELAY_UNREACHABLE, message = "reconnecting"),
                recoverable = true,
            )
            val queued = QueuedTurn(queueId = "q-reconnect", sessionId = sess.id, prompt = "Queued during reconnect")
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(HostState(host = host, phase = ProtocolConstants.PHASE_SYNCING_SEQ, syncLocalSeq = 0L, syncTargetSeq = 2L)),
                        timelines = mapOf(
                            sess.id to SessionTimeline(
                                sessionId = sess.id,
                                messages = emptyList(),
                                queuedTurns = listOf(queued),
                                lastError = transientErr,
                            ),
                        ),
                    ),
                )
            }

            val preserved = vm.uiState.value.timelines[sess.id]
            assertNotNull(preserved)
            assertEquals(listOf("Hello", "Hi there"), preserved!!.messages.map { it.content })
            assertEquals(listOf("q-reconnect"), preserved.queuedTurns.map { it.queueId })
            assertEquals(ProtocolConstants.ERR_RELAY_UNREACHABLE, preserved.lastError?.error?.errorCode)

            // Subsequent catch-up snapshot with updated messages replaces cleanly without duplicating
            val caughtUpMessages = cachedMessages + TimelineMessage(
                id = "m-3",
                seq = 3L,
                turnId = "turn-2",
                role = ProtocolConstants.ROLE_USER,
                content = "Back online",
            )
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(HostState(host = host, phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 3L, syncTargetSeq = 3L)),
                        timelines = mapOf(
                            sess.id to SessionTimeline(sessionId = sess.id, messages = caughtUpMessages),
                        ),
                    ),
                )
            }

            assertEquals(
                listOf("Hello", "Hi there", "Back online"),
                vm.uiState.value.timelines[sess.id]?.messages?.map { it.content },
            )
            assertTrue(vm.uiState.value.timelines[sess.id]?.queuedTurns.orEmpty().isEmpty())

            vm.close()
        }

    @Test
    fun `first launch defaults to SESSIONS tab and displays connecting phase for persisted hosts without flashing disconnected`() =
        runTest(UnconfinedTestDispatcher()) {
            assertEquals(
                listOf(MainTab.SESSIONS, MainTab.HOSTS, MainTab.USAGE, MainTab.SETTINGS),
                MainTab.entries,
            )

            val wssHost = HostInfo(
                id = "host-wss",
                name = "lab-gpu",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.5:49280/ws",
            )
            val sshHost = HostInfo(
                id = "host-ssh",
                name = "build-box",
                mode = ProtocolConstants.TRANSPORT_SSH,
                address = "ssh://dev@10.0.0.6:22",
            )
            val tokenStore = InMemoryTokenStore(
                listOf(
                    StoredHostRecord(host = wssHost, token = "tok-wss", lastSeq = 15L),
                    StoredHostRecord(host = sshHost, token = "tok-ssh", lastSeq = 7L),
                ),
            )
            val restoreGate = CompletableDeferred<Unit>()
            val wssConnectGate = CompletableDeferred<Result<Unit>>()
            val sshConnectGate = CompletableDeferred<Result<Unit>>()
            val client = FakeMobileClient().apply {
                restoreHostsHandler = { restoreGate.await() }
                connectHostHandler = { hostId ->
                    if (hostId == wssHost.id) wssConnectGate.await() else sshConnectGate.await()
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = tokenStore,
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. Default tab is SESSIONS and seeded hosts immediately show connecting phases before restore completes
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertEquals(2, vm.uiState.value.hosts.size)
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_WSS,
                vm.uiState.value.hosts.first { it.host.id == wssHost.id }.phase,
            )
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_SSH,
                vm.uiState.value.hosts.first { it.host.id == sshHost.id }.phase,
            )

            // 2. Empty snapshot during initial startup preserves seeded hosts
            client.updateState { ClientBridgeState() }
            assertEquals(2, vm.uiState.value.hosts.size)
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_WSS,
                vm.uiState.value.hosts.first { it.host.id == wssHost.id }.phase,
            )

            // 3. Intermediate restoreHosts snapshot reporting PHASE_DISCONNECTED never flashes disconnected while connecting
            restoreGate.complete(Unit)
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(host = wssHost, activeMode = wssHost.mode, phase = ProtocolConstants.PHASE_DISCONNECTED),
                            HostState(host = sshHost, activeMode = sshHost.mode, phase = ProtocolConstants.PHASE_DISCONNECTED),
                        ),
                    ),
                )
            }
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_WSS,
                vm.uiState.value.hosts.first { it.host.id == wssHost.id }.phase,
            )
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_SSH,
                vm.uiState.value.hosts.first { it.host.id == sshHost.id }.phase,
            )

            // 4. WSS host transitions to PHASE_LIVE when connect succeeds; SSH host reconciles to DISCONNECTED on failure
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(host = wssHost.copy(connected = true), activeMode = wssHost.mode, phase = ProtocolConstants.PHASE_LIVE),
                            HostState(host = sshHost, activeMode = sshHost.mode, phase = ProtocolConstants.PHASE_DISCONNECTED),
                        ),
                    ),
                )
            }
            wssConnectGate.complete(Result.success(Unit))
            assertEquals(
                ProtocolConstants.PHASE_LIVE,
                vm.uiState.value.hosts.first { it.host.id == wssHost.id }.phase,
            )
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_SSH,
                vm.uiState.value.hosts.first { it.host.id == sshHost.id }.phase,
            )

            // Initial SSH failure triggers retry 1/5 (toast only, phase stays connecting, no red error yet)
            sshConnectGate.complete(Result.failure(IllegalStateException("ERR_RELAY_UNREACHABLE")))
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_SSH,
                vm.uiState.value.hosts.first { it.host.id == sshHost.id }.phase,
            )
            assertEquals(1, vm.uiState.value.retryingHostAttempts[sshHost.id])
            assertTrue(vm.uiState.value.toasts.any { it.tone == SkeinToastTone.INFO && it.key == SkeinAppViewModel.hostRetryToastKey(sshHost.id) })
            assertTrue(vm.uiState.value.toasts.none { it.tone == SkeinToastTone.DANGER })
            assertFalse(vm.uiState.value.isHostConnectionLocked(sshHost.id))

            // Advancing through all 5 retries reconciles SSH host to DISCONNECTED and locks only the failed host
            advanceUntilIdle()
            assertEquals(
                ProtocolConstants.PHASE_DISCONNECTED,
                vm.uiState.value.hosts.first { it.host.id == sshHost.id }.phase,
            )
            assertTrue(vm.uiState.value.isHostConnectionLocked(sshHost.id))
            assertFalse(vm.uiState.value.isAppConnectionLocked) // wssHost is live
            assertTrue(vm.uiState.value.toasts.any { it.tone == SkeinToastTone.DANGER && it.key == SkeinAppViewModel.hostFailedToastKey(sshHost.id) })

            // 5. Manual reconnect clears failed lockout, shows connecting phase while dialing, and retries 5 times on failure
            val retryGate = CompletableDeferred<Result<Unit>>()
            client.connectHostHandler = { retryGate.await() }
            vm.connectHost(sshHost.id)
            assertFalse(vm.uiState.value.isHostConnectionLocked(sshHost.id))
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_SSH,
                vm.uiState.value.hosts.first { it.host.id == sshHost.id }.phase,
            )
            retryGate.complete(Result.failure(IllegalStateException("dial timeout")))
            assertEquals(
                ProtocolConstants.PHASE_CONNECTING_SSH,
                vm.uiState.value.hosts.first { it.host.id == sshHost.id }.phase,
            )
            advanceUntilIdle()
            assertEquals(
                ProtocolConstants.PHASE_DISCONNECTED,
                vm.uiState.value.hosts.first { it.host.id == sshHost.id }.phase,
            )
            assertTrue(vm.uiState.value.isHostConnectionLocked(sshHost.id))

            vm.close()
        }

    @Test
    fun `connecting and retrying keep app unlocked while exhausted 5-retry failure activates disabled lockout`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-main",
                name = "dev-box",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.8:49280/ws",
            )
            val tokenStore = InMemoryTokenStore(
                listOf(StoredHostRecord(host = host, token = "tok-main", lastSeq = 12L)),
            )
            val connectGate = CompletableDeferred<Result<Unit>>()
            val client = FakeMobileClient().apply {
                connectHostHandler = { connectGate.await() }
            }

            val vm = SkeinAppViewModel(
                tokenStore = tokenStore,
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. Cold start dialing sets isAppConnecting = true, but UI lockout remains false (app style unchanged)
            assertTrue(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertEquals(1, vm.uiState.value.connectingHosts.size)
            assertFalse(vm.uiState.value.isAnyHostLive)

            // 2. Switching top-level tabs remains fully functional while connecting
            vm.selectTab(MainTab.HOSTS)
            assertEquals(MainTab.HOSTS, vm.uiState.value.currentTab)
            assertTrue(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            vm.selectTab(MainTab.USAGE)
            assertEquals(MainTab.USAGE, vm.uiState.value.currentTab)
            assertTrue(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            vm.selectTab(MainTab.SETTINGS)
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertTrue(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            vm.selectTab(MainTab.SESSIONS)
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)

            // 3. PHASE_SYNCING_SEQ remains isAppConnecting = true without graying out app UI
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = true),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                                syncLocalSeq = 12L,
                                syncTargetSeq = 20L,
                            ),
                        ),
                    ),
                )
            }
            assertTrue(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)

            // 4. Transition to PHASE_LIVE clears isAppConnecting
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = true),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_LIVE,
                            ),
                        ),
                    ),
                )
            }
            connectGate.complete(Result.success(Unit))
            assertFalse(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.isAnyHostLive)

            // 5. Clean disconnect is not locked; manual reconnect enters connecting without locking UI
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = false),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                            ),
                        ),
                    ),
                )
            }
            assertFalse(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)

            val retryGate = CompletableDeferred<Result<Unit>>()
            client.connectHostHandler = { retryGate.await() }
            vm.connectHost(host.id)
            assertTrue(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)

            // 6. Tapping Disconnect on the connecting host card cancels connecting and keeps UI unlocked
            vm.disconnectHost(host.id)
            assertFalse(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertEquals(ProtocolConstants.PHASE_DISCONNECTED, vm.uiState.value.hosts.first().phase)

            retryGate.complete(Result.failure(IllegalStateException("cancelled")))
            advanceUntilIdle()
            assertFalse(vm.uiState.value.isAppConnecting)
            assertFalse(vm.uiState.value.isAppConnectionLocked)

            vm.close()
        }

    @Test
    fun `settings stays interactive while reconnecting and only locks host items after 5 retries fail`() =
        runTest(UnconfinedTestDispatcher()) {
            val hostA = HostInfo(
                id = "host-a",
                name = "dev-box-a",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.8:49280/ws",
            )
            val hostB = HostInfo(
                id = "host-b",
                name = "dev-box-b",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.9:49280/ws",
            )
            val projA = Project(id = "proj-a", hostId = hostA.id, name = "alpha", rootPath = "/repo/alpha")
            val projB = Project(id = "proj-b", hostId = hostB.id, name = "beta", rootPath = "/repo/beta")

            val tokenStore = InMemoryTokenStore(
                listOf(StoredHostRecord(host = hostA, token = "tok-a", lastSeq = 5L)),
            )
            val connectGate = CompletableDeferred<Result<Unit>>()
            val client = FakeMobileClient().apply {
                connectHostHandler = { connectGate.await() }
            }
            val vm = SkeinAppViewModel(
                tokenStore = tokenStore,
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. Single host dialing: Settings stays completely unlocked while connecting/retrying.
            assertTrue(vm.uiState.value.isAppConnecting)
            assertTrue(vm.uiState.value.isHostConnecting(hostA.id))
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertFalse(vm.uiState.value.isHostConnectionLocked(hostA.id))
            assertEquals(hostA.id, vm.uiState.value.settingsPeerTargetHost?.host?.id)
            assertFalse(vm.uiState.value.isSettingsPeerPolicyLocked)
            assertFalse(vm.uiState.value.isSettingsAddProjectLocked)

            vm.selectTab(MainTab.SETTINGS)
            vm.setLanguage(AppLanguage.ZH_CN)
            vm.setTheme(SkeinThemeId.EVERFOREST)
            vm.setDefaultHarness(ProtocolConstants.HARNESS_OMP)
            vm.setDefaultAccessMode(ProtocolConstants.ACCESS_ASK)
            vm.setApprovalPolicy(ApprovalPolicyMode.ASK_ALL)
            vm.setInsetCards(false)
            assertEquals(AppLanguage.ZH_CN, vm.uiState.value.language)
            assertEquals(SkeinThemeId.EVERFOREST, vm.uiState.value.theme)
            assertEquals(ProtocolConstants.HARNESS_OMP, vm.uiState.value.defaultHarness)
            assertEquals(ProtocolConstants.ACCESS_ASK, vm.uiState.value.defaultAccessMode)
            assertEquals(ApprovalPolicyMode.ASK_ALL, vm.uiState.value.approvalPolicy)
            assertFalse(vm.uiState.value.insetCards)

            // 2. Exhausting all 5 retries on host-a activates Settings host-bound lockouts while local prefs stay mutable.
            connectGate.complete(Result.failure(IllegalStateException("ERR_RELAY_UNREACHABLE")))
            advanceUntilIdle()
            assertTrue(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.isHostConnectionLocked(hostA.id))
            assertTrue(vm.uiState.value.isSettingsPeerPolicyLocked)
            assertTrue(vm.uiState.value.isSettingsAddProjectLocked)

            // 3. Multi-host (host-a failed + host-b live): only host-a projects lock; host-b stays live.
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(
                                host = hostA.copy(connected = false),
                                activeMode = hostA.mode,
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                            ),
                            HostState(
                                host = hostB.copy(connected = true),
                                activeMode = hostB.mode,
                                phase = ProtocolConstants.PHASE_LIVE,
                            ),
                        ),
                        projects = listOf(projA, projB),
                    ),
                )
            }
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.isHostConnectionLocked(projA.hostId))
            assertFalse(vm.uiState.value.isHostConnectionLocked(projB.hostId))
            assertEquals(hostB.id, vm.uiState.value.settingsPeerTargetHost?.host?.id)
            assertFalse(vm.uiState.value.isSettingsPeerPolicyLocked)
            assertFalse(vm.uiState.value.isSettingsAddProjectLocked)

            // 4. Multi-host (host-a failed + host-b disconnected): host-a projects + peer + add-project lock.
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(
                                host = hostA.copy(connected = false),
                                activeMode = hostA.mode,
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                            ),
                            HostState(
                                host = hostB.copy(connected = false),
                                activeMode = hostB.mode,
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                            ),
                        ),
                        projects = listOf(projA, projB),
                    ),
                )
            }
            assertTrue(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.isHostConnectionLocked(projA.hostId))
            assertFalse(vm.uiState.value.isHostConnectionLocked(projB.hostId))
            assertTrue(vm.uiState.value.isSettingsPeerPolicyLocked)
            assertTrue(vm.uiState.value.isSettingsAddProjectLocked)

            // 5. Disconnecting host-a clears all Settings host lockouts immediately.
            vm.disconnectHost(hostA.id)
            assertFalse(vm.uiState.value.isHostConnectionLocked(projA.hostId))
            assertFalse(vm.uiState.value.isSettingsPeerPolicyLocked)
            assertFalse(vm.uiState.value.isSettingsAddProjectLocked)

            vm.close()
        }

    @Test
    fun `connectHost retries up to 5 times with toast only and recovers cleanly without locking UI`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-flaky",
                name = "flaky-box",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.10:49280/ws",
            )
            var attempts = 0
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = false),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                            ),
                        ),
                    ),
                ),
            ).apply {
                connectHostHandler = {
                    attempts += 1
                    // Fail initial attempt + retries 1 & 2, succeed on retry 3 (4th call total)
                    if (attempts < 4) {
                        Result.failure(IllegalStateException("ERR_RELAY_UNREACHABLE"))
                    } else {
                        updateState { cur ->
                            cur.copy(
                                snapshot = cur.snapshot.copy(
                                    hosts = listOf(
                                        HostState(
                                            host = host.copy(connected = true),
                                            activeMode = host.mode,
                                            phase = ProtocolConstants.PHASE_LIVE,
                                        ),
                                    ),
                                ),
                            )
                        }
                        Result.success(Unit)
                    }
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                connectRetryDelaysMs = longArrayOf(100L, 100L, 100L, 100L, 100L),
            )

            vm.connectHost(host.id)
            // Initial attempt failed -> now waiting for retry 1/5
            assertEquals(1, attempts)
            assertEquals(1, vm.uiState.value.retryingHostAttempts[host.id])
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertNull(vm.uiState.value.hosts.first().lastError)
            assertTrue(vm.uiState.value.toasts.none { it.tone == SkeinToastTone.DANGER })
            val retryToast1 = vm.uiState.value.toasts.firstOrNull { it.key == SkeinAppViewModel.hostRetryToastKey(host.id) }
            assertNotNull(retryToast1)
            assertEquals(SkeinToastTone.INFO, retryToast1!!.tone)
            assertEquals(SkeinStr.host_connect_retrying_named, (retryToast1.title as? UiMessageSpec.StringKeySpec)?.key)
            assertEquals(listOf("flaky-box", 1, 5), (retryToast1.title as? UiMessageSpec.StringKeySpec)?.formatArgs)

            // Retry 1 fails -> updates same toast in-place to 2/5
            advanceTimeBy(100L)
            runCurrent()
            assertEquals(2, attempts)
            assertEquals(2, vm.uiState.value.retryingHostAttempts[host.id])
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            val retryToast2 = vm.uiState.value.toasts.firstOrNull { it.key == SkeinAppViewModel.hostRetryToastKey(host.id) }
            assertNotNull(retryToast2)
            assertEquals(retryToast1.id, retryToast2!!.id)
            assertEquals(listOf("flaky-box", 2, 5), (retryToast2.title as? UiMessageSpec.StringKeySpec)?.formatArgs)

            // Retry 2 fails -> updates same toast in-place to 3/5
            advanceTimeBy(100L)
            runCurrent()
            assertEquals(3, attempts)
            assertEquals(3, vm.uiState.value.retryingHostAttempts[host.id])
            assertFalse(vm.uiState.value.isAppConnectionLocked)

            // Retry 3 succeeds -> dismisses retry toast, never locks UI, never emits DANGER toast
            advanceTimeBy(100L)
            runCurrent()
            assertEquals(4, attempts)
            assertTrue(vm.uiState.value.hosts.first().isLive)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.retryingHostAttempts.isEmpty())
            assertTrue(vm.uiState.value.connectionFailedHostIds.isEmpty())
            assertTrue(vm.uiState.value.toasts.none { it.key == SkeinAppViewModel.hostRetryToastKey(host.id) })
            assertTrue(vm.uiState.value.toasts.none { it.tone == SkeinToastTone.DANGER })

            vm.close()
        }

    @Test
    fun `connectHost reports error and enables disabled lockout only after all 5 retries fail`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-down",
                name = "offline-box",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.11:49280/ws",
            )
            var attempts = 0
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = false),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                            ),
                        ),
                    ),
                ),
            ).apply {
                connectHostHandler = {
                    attempts += 1
                    Result.failure(IllegalStateException("ERR_RELAY_UNREACHABLE"))
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                connectRetryDelaysMs = longArrayOf(100L, 100L, 100L, 100L, 100L),
            )

            vm.connectHost(host.id)
            // Verify retries 1..5 keep UI unlocked and show only INFO retry toast
            for (expectedRetry in 1..5) {
                assertEquals(expectedRetry, attempts)
                assertEquals(expectedRetry, vm.uiState.value.retryingHostAttempts[host.id])
                assertFalse("UI must remain unlocked during retry $expectedRetry/5", vm.uiState.value.isAppConnectionLocked)
                assertFalse(vm.uiState.value.isHostConnectionLocked(host.id))
                assertTrue("No DANGER error toast before 5 retries fail", vm.uiState.value.toasts.none { it.tone == SkeinToastTone.DANGER })
                val retryToast = vm.uiState.value.toasts.firstOrNull { it.key == SkeinAppViewModel.hostRetryToastKey(host.id) }
                assertNotNull(retryToast)
                assertEquals(listOf("offline-box", expectedRetry, 5), (retryToast!!.title as? UiMessageSpec.StringKeySpec)?.formatArgs)
                advanceTimeBy(100L)
                runCurrent()
            }

            // All 5 retries failed (1 initial + 5 retries = 6 calls)
            assertEquals(6, attempts)
            assertTrue(vm.uiState.value.retryingHostAttempts.isEmpty())
            assertTrue(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.isHostConnectionLocked(host.id))
            assertTrue(vm.uiState.value.isSettingsPeerPolicyLocked)
            assertTrue(vm.uiState.value.isSettingsAddProjectLocked)
            assertTrue(vm.uiState.value.isUsageRefreshLocked)
            assertEquals(ProtocolConstants.PHASE_DISCONNECTED, vm.uiState.value.hosts.first().phase)
            assertNotNull(vm.uiState.value.hosts.first().lastError)

            assertTrue(vm.uiState.value.toasts.none { it.key == SkeinAppViewModel.hostRetryToastKey(host.id) })
            val failToast = vm.uiState.value.toasts.firstOrNull { it.key == SkeinAppViewModel.hostFailedToastKey(host.id) }
            assertNotNull(failToast)
            assertEquals(SkeinToastTone.DANGER, failToast!!.tone)
            assertEquals(SkeinStr.host_connect_failed_retries_named, (failToast.title as? UiMessageSpec.StringKeySpec)?.key)
            assertEquals(listOf("offline-box", 5), (failToast.title as? UiMessageSpec.StringKeySpec)?.formatArgs)
            assertNotNull(failToast.action)

            // Triggering Retry clears disabled lockout immediately while starting a new attempt
            val nextGate = CompletableDeferred<Result<Unit>>()
            client.connectHostHandler = { nextGate.await() }
            failToast.action!!.onClick()
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.isAppConnecting)
            nextGate.complete(Result.success(Unit))

            vm.close()
        }

    @Test
    fun `unexpected disconnect while live auto-retries 5 times with reconnect toast before locking or notifying`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-live-drop",
                name = "work-mac",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.12:49280/ws",
            )
            val sentNotifs = mutableListOf<MobileNotificationEvent>()
            val notifBridge = object : NotificationBridge {
                override fun setAppInForeground(inForeground: Boolean) = Unit
                override fun notify(event: MobileNotificationEvent) {
                    sentNotifs += event
                }
                override fun cancelForSession(sessionId: String) = Unit
                override fun cancelApprovals() = Unit
                override fun updateBadgeCount(count: Int) = Unit
            }
            val reconnectGates = List(5) { CompletableDeferred<Result<Unit>>() }
            var reconnectCalls = 0
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = true),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_LIVE,
                            ),
                        ),
                    ),
                ),
            ).apply {
                connectHostHandler = {
                    val idx = reconnectCalls
                    reconnectCalls += 1
                    reconnectGates[idx].await()
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                notificationBridge = notifBridge,
                connectRetryDelaysMs = longArrayOf(100L, 100L, 100L, 100L, 100L),
            )
            vm.setAppInForeground(false)

            // Simulate unexpected network drop while live
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = false),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                                lastError = RPCError(errorCode = ProtocolConstants.ERR_RELAY_UNREACHABLE, message = "dropped"),
                            ),
                        ),
                    ),
                )
            }

            // Immediately enters retry 1/5 with reconnect toast; UI NOT locked, no DANGER toast, no notification yet
            assertEquals(1, reconnectCalls)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertTrue(sentNotifs.isEmpty())
            assertTrue(vm.uiState.value.toasts.none { it.tone == SkeinToastTone.DANGER })
            val reconnToast = vm.uiState.value.toasts.firstOrNull { it.key == SkeinAppViewModel.hostRetryToastKey(host.id) }
            assertNotNull(reconnToast)
            assertEquals(SkeinStr.host_reconnect_retrying_named, (reconnToast!!.title as? UiMessageSpec.StringKeySpec)?.key)
            assertEquals(listOf("work-mac", 1, 5), (reconnToast.title as? UiMessageSpec.StringKeySpec)?.formatArgs)

            // Fail retries 1..4 -> UI remains unlocked, no DANGER toast, no host-disconnected notification yet
            for (i in 0 until 4) {
                reconnectGates[i].complete(Result.failure(IllegalStateException("ERR_RELAY_UNREACHABLE")))
                assertFalse(vm.uiState.value.isAppConnectionLocked)
                assertTrue(sentNotifs.isEmpty())
                assertTrue(vm.uiState.value.toasts.none { it.tone == SkeinToastTone.DANGER })
                advanceTimeBy(100L)
                runCurrent()
                assertEquals(i + 2, reconnectCalls)
                assertEquals(i + 2, vm.uiState.value.retryingHostAttempts[host.id])
            }

            // Fail retry 5 -> now reports DANGER toast, locks app UI, and dispatches host-disconnected notification
            reconnectGates[4].complete(Result.failure(IllegalStateException("ERR_RELAY_UNREACHABLE")))
            assertEquals(5, reconnectCalls)
            assertTrue(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.isHostConnectionLocked(host.id))
            assertTrue(vm.uiState.value.toasts.none { it.key == SkeinAppViewModel.hostRetryToastKey(host.id) })
            assertTrue(vm.uiState.value.toasts.any { it.tone == SkeinToastTone.DANGER && it.key == SkeinAppViewModel.hostFailedToastKey(host.id) })
            assertEquals(1, sentNotifs.size)
            assertEquals(host.id, sentNotifs.first().hostId)

            vm.close()
        }

    @Test
    fun `security blocking error aborts connect immediately without retrying 5 times`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-mitm",
                name = "pinned-box",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.13:49280/ws",
            )
            var attempts = 0
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = false),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_DISCONNECTED,
                            ),
                        ),
                    ),
                ),
            ).apply {
                connectHostHandler = {
                    attempts += 1
                    Result.failure(IllegalStateException(ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH))
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                connectRetryDelaysMs = longArrayOf(100L, 100L, 100L, 100L, 100L),
            )

            vm.connectHost(host.id)
            advanceUntilIdle()
            assertEquals(1, attempts)
            assertTrue(vm.uiState.value.retryingHostAttempts.isEmpty())
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.toasts.none { it.key == SkeinAppViewModel.hostRetryToastKey(host.id) })

            vm.close()
        }

    @Test
    fun `session context menu actions sleep, mark unread, mute sounds, and delete`() =
        runTest(UnconfinedTestDispatcher()) {
            val soundPlayer = SkeinSoundPlayer(
                initialPrefs = NotificationSoundPrefs(enabled = true, onDone = true, onInput = true, onAttention = true),
                headlessMode = true,
            )
            val demoClient = DemoPreviewBridgeClient()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(true) },
                liveClientFactory = { demoClient },
                demoClientFactory = { demoClient },
                soundPlayer = soundPlayer,
                scope = this,
                unreadDwellMs = 0L,
            )

            val target = vm.uiState.value.sessions.first()

            // 1. Mark unread -> reflected in state; opening thread auto-clears unread.
            vm.setSessionUnread(target.id, true)
            assertTrue(vm.uiState.value.sessions.first { it.id == target.id }.unread)
            vm.openThread(target.id)
            assertFalse(vm.uiState.value.sessions.first { it.id == target.id }.unread)

            // 2. Mute notifications -> reflected in state.
            vm.setSessionMuted(target.id, true)
            assertTrue(vm.uiState.value.sessions.first { it.id == target.id }.muted)

            // 3. Sleep transitions status to SESSION_STOPPED.
            vm.sleepSession(target.id)
            assertEquals(
                ProtocolConstants.SESSION_STOPPED,
                vm.uiState.value.sessions.first { it.id == target.id }.status,
            )

            // 4. Delete removes session and closes detail route if it was open.
            vm.deleteSession(target.id)
            assertTrue(vm.uiState.value.sessions.none { it.id == target.id })
            assertNull(vm.uiState.value.detailRoute)

            vm.close()
        }

    @Test
    fun `delete session confirmation dialog cancels safely and deletes only on confirm`() =
        runTest(UnconfinedTestDispatcher()) {
            val sessKeep = Session(
                id = "sess-confirm-keep",
                hostId = "host-1",
                title = "Keep Until Confirmed",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val client = FakeMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(sessions = mapOf(sessKeep.id to sessKeep))),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val confirmState = DeleteSessionConfirmState()

            // 1. Requesting deletion opens confirmation without invoking deleteSession.
            confirmState.request(sessKeep)
            assertEquals(sessKeep, confirmState.pendingSession)
            assertTrue(client.deletedSessions.isEmpty())
            assertTrue(vm.uiState.value.sessions.any { it.id == sessKeep.id })

            // 2. Canceling closes confirmation without deleting.
            confirmState.cancel()
            assertNull(confirmState.pendingSession)
            assertTrue(client.deletedSessions.isEmpty())
            assertTrue(vm.uiState.value.sessions.any { it.id == sessKeep.id })

            // 3. Confirming after empty state is a safe no-op.
            assertFalse(confirmState.confirm(vm::deleteSession))
            assertTrue(client.deletedSessions.isEmpty())

            // 4. Requesting again and confirming invokes deleteSession once and clears pending state.
            confirmState.request(sessKeep)
            assertTrue(confirmState.confirm(vm::deleteSession))
            assertNull(confirmState.pendingSession)
            assertEquals(listOf(sessKeep.id), client.deletedSessions)
            assertTrue(vm.uiState.value.sessions.none { it.id == sessKeep.id })

            // 5. Verify bilingual confirmation strings include the target session title.
            val enTitle = SkeinStringCatalog.resolve("en-US", SkeinStr.session_delete_confirm_title)
            val enBody = SkeinStringCatalog.resolve("en-US", SkeinStr.session_delete_confirm_body, listOf(sessKeep.title))
            val zhTitle = SkeinStringCatalog.resolve("zh-CN", SkeinStr.session_delete_confirm_title)
            val zhBody = SkeinStringCatalog.resolve("zh-CN", SkeinStr.session_delete_confirm_body, listOf(sessKeep.title))
            assertTrue(enTitle.isNotBlank() && enBody.contains(sessKeep.title))
            assertTrue(zhTitle.isNotBlank() && zhBody.contains(sessKeep.title))

            vm.close()
        }

    @Test
    fun `idle session filter includes stopped sleeping sessions and handleDeepLink auto-clears unread`() =
        runTest(UnconfinedTestDispatcher()) {
            val idleSess = Session(
                id = "sess-idle-1",
                hostId = "host-1",
                title = "Idle Session",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val stoppedSess = Session(
                id = "sess-stopped-1",
                hostId = "host-1",
                title = "Sleeping Session",
                status = ProtocolConstants.SESSION_STOPPED,
                unread = true,
            )
            val runningSess = Session(
                id = "sess-running-1",
                hostId = "host-1",
                title = "Running Session",
                status = ProtocolConstants.SESSION_RUNNING,
            )
            val approvalSess = Session(
                id = "sess-approval-1",
                hostId = "host-1",
                title = "Approval Session",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                unreadApprovals = 1,
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = HostInfo(id = "host-1", name = "dev", connected = true),
                                phase = ProtocolConstants.PHASE_LIVE,
                            ),
                        ),
                        sessions = linkedMapOf(
                            idleSess.id to idleSess,
                            stoppedSess.id to stoppedSess,
                            runningSess.id to runningSess,
                            approvalSess.id to approvalSess,
                        ),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                unreadDwellMs = 0L,
            )

            // 1. IDLE filter matches BOTH SESSION_IDLE and SESSION_STOPPED (and excludes RUNNING / WAITING_APPROVAL).
            assertTrue(matchesSessionFilter(idleSess, SessionFilter.IDLE))
            assertTrue(matchesSessionFilter(stoppedSess, SessionFilter.IDLE))
            assertFalse(matchesSessionFilter(runningSess, SessionFilter.IDLE))
            assertFalse(matchesSessionFilter(approvalSess, SessionFilter.IDLE))

            vm.setSessionFilter(SessionFilter.IDLE)
            val filteredIds = vm.uiState.value.filteredSessions.map { it.id }.toSet()
            assertEquals(setOf(idleSess.id, stoppedSess.id), filteredIds)

            // 2. Deep link into an unread session navigates to its timeline and automatically clears unread.
            assertTrue(vm.uiState.value.sessions.first { it.id == stoppedSess.id }.unread)
            vm.handleDeepLink("skein://session/${stoppedSess.id}?host=host-1")
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertEquals(DetailRoute.ThreadTimeline(stoppedSess.id), vm.uiState.value.detailRoute)
            assertEquals(listOf(Triple(stoppedSess.id, false, null)), client.sessionStateUpdates)
            assertFalse(vm.uiState.value.sessions.first { it.id == stoppedSess.id }.unread)

            vm.close()
        }

    @Test
    fun `submitDraftSession does not hijack navigation when user backs out or switches screens before completion`() =
        runTest(UnconfinedTestDispatcher()) {
            val existingSess = Session(
                id = "sess-existing",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Existing Thread",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = HostInfo(id = "host-1", name = "dev", connected = true),
                                phase = ProtocolConstants.PHASE_LIVE,
                            ),
                        ),
                        projects = listOf(
                            Project(id = "proj-1", hostId = "host-1", name = "skein", defaultBranch = "main"),
                        ),
                        sessions = linkedMapOf(existingSess.id to existingSess),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. User submits a new draft session, then immediately navigates back to the Sessions list
            //    while startTurnWithAttachments is still in flight -> must NOT jump back into the session
            //    when creation/turn finishes or when the agent streams a reply.
            val turnGate1 = CompletableDeferred<Result<String>>()
            var createdSeq = 0
            client.createSessionHandler = { hostId, projectId, title ->
                createdSeq += 1
                val created = Session(
                    id = "sess-async-$createdSeq",
                    projectId = projectId,
                    worktreeId = "wt-main",
                    hostId = hostId,
                    title = title.ifBlank { "New" },
                    harness = ProtocolConstants.HARNESS_CODEX,
                    accessMode = ProtocolConstants.ACCESS_FULL_AUTO,
                    status = ProtocolConstants.SESSION_RUNNING,
                )
                client.updateState { cur ->
                    cur.copy(
                        snapshot = cur.snapshot.copy(
                            sessions = cur.snapshot.sessions + (created.id to created),
                        ),
                    )
                }
                Result.success(created)
            }
            client.startTurnWithAttachmentsHandler = { _, sessionId, prompt, _ ->
                client.startedTurns += sessionId to prompt
                turnGate1.await()
            }

            vm.startDraftSession(hostId = "host-1", projectId = "proj-1")
            vm.submitDraftSession(promptOverride = "Hello from draft 1")
            assertTrue(vm.uiState.value.draftSession?.isSubmitting == true)

            // Immediately go back to parent Sessions list.
            vm.closeDetail()
            assertNull(vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.draftSession)

            // Complete in-flight turn AND simulate an incoming agent reply on that session.
            turnGate1.complete(Result.success("cmsg-async-1"))
            client.updateState { cur ->
                val target = cur.snapshot.sessions["sess-async-1"]!!
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (target.id to target.copy(status = ProtocolConstants.SESSION_IDLE)),
                        timelines = cur.snapshot.timelines + (
                            target.id to SessionTimeline(
                                sessionId = target.id,
                                messages = listOf(
                                    TimelineMessage(id = "m-1", role = "assistant", content = "Agent reply"),
                                ),
                            )
                            ),
                    ),
                )
            }

            assertNull(vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.draftSession)
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertEquals(ProtocolConstants.ACCESS_FULL_AUTO, vm.uiState.value.nonPlanAccessModeBySession["sess-async-1"])

            // 2. User submits draft 2, immediately switches to another existing thread -> must stay on existing thread.
            val turnGate2 = CompletableDeferred<Result<String>>()
            client.startTurnWithAttachmentsHandler = { _, sessionId, prompt, _ ->
                client.startedTurns += sessionId to prompt
                turnGate2.await()
            }
            vm.startDraftSession(hostId = "host-1", projectId = "proj-1")
            vm.submitDraftSession(promptOverride = "Hello from draft 2")
            vm.openThread(existingSess.id)
            assertEquals(DetailRoute.ThreadTimeline(existingSess.id), vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.draftSession)

            turnGate2.complete(Result.success("cmsg-async-2"))
            assertEquals(DetailRoute.ThreadTimeline(existingSess.id), vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.draftSession)

            // 3. User submits draft 3, backs out, opens a fresh draft 4 -> draft 3 finishing must NOT hijack draft 4.
            val turnGate3 = CompletableDeferred<Result<String>>()
            client.startTurnWithAttachmentsHandler = { _, sessionId, prompt, _ ->
                client.startedTurns += sessionId to prompt
                turnGate3.await()
            }
            vm.startDraftSession(hostId = "host-1", projectId = "proj-1")
            vm.submitDraftSession(promptOverride = "Hello from draft 3")
            vm.closeDetail()
            vm.startDraftSession(hostId = "host-1", projectId = "proj-1")
            vm.updateDraftSession { it.copy(prompt = "Unsent draft 4") }

            turnGate3.complete(Result.success("cmsg-async-3"))
            assertNull(vm.uiState.value.detailRoute)
            assertEquals("Unsent draft 4", vm.uiState.value.draftSession?.prompt)
            assertFalse(vm.uiState.value.draftSession?.isSubmitting == true)

            // 4. User submits draft 5, immediately backs out, and createSession fails -> must show error banner
            //    WITHOUT pulling the user back into the closed draft screen.
            val failGate = CompletableDeferred<Result<Session>>()
            client.createSessionHandler = { _, _, _ -> failGate.await() }
            vm.startDraftSession(hostId = "host-1", projectId = "proj-1")
            vm.submitDraftSession(promptOverride = "Will fail after back")
            vm.closeDetail()
            assertNull(vm.uiState.value.draftSession)
            assertNull(vm.uiState.value.detailRoute)

            failGate.complete(Result.failure(IllegalStateException(ProtocolConstants.ERR_HARNESS_UNAVAILABLE)))
            assertNull(vm.uiState.value.draftSession)
            assertNull(vm.uiState.value.detailRoute)
            assertEquals(
                SkeinStr.err_harness_unavailable,
                (vm.uiState.value.bannerMessage as? UiMessageSpec.StringKeySpec)?.key,
            )

            vm.close()
        }

    @Test
    fun `selectTab USAGE triggers refresh and openUsage openApprovals closeDetail route cleanly`() =
        runTest(UnconfinedTestDispatcher()) {
            val client = FakeMobileClient().apply {
                getUsageSummaryHandler = { hostId, params ->
                    Result.success(
                        UsageSummaryResult(
                            hostId = hostId,
                            range = params.range,
                            totals = UsageTotals(turns = 7L, totalTokens = 14_000L),
                        ),
                    )
                }
            }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            // 1. selectTab(MainTab.USAGE) triggers usage refresh and clears detailRoute
            assertTrue(client.usageSummaryCalls.isEmpty())
            vm.selectTab(MainTab.USAGE)
            assertEquals(MainTab.USAGE, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)
            assertEquals(1, client.usageSummaryCalls.size)
            assertEquals(7L, vm.uiState.value.usageSummary?.totals?.turns)

            // 2. openApprovals sets DetailRoute.Approvals and closeDetail clears it
            actions.onOpenApprovals()
            assertEquals(DetailRoute.Approvals, vm.uiState.value.detailRoute)
            actions.onCloseDetail()
            assertNull(vm.uiState.value.detailRoute)

            // 3. openUsage switches to MainTab.USAGE with detailRoute == null and refreshes usage
            actions.onSelectTab(MainTab.SESSIONS)
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            actions.onOpenUsage()
            assertEquals(MainTab.USAGE, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)
            assertEquals(2, client.usageSummaryCalls.size)

            vm.close()
        }

    @Test
    fun `default PeerPolicy and SkeinUiState effectivePeerPolicy default to auto_collaborate`() {
        assertEquals(ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE, PeerPolicy().policy)
        assertTrue(PeerPolicy().steerOnConflict)
        assertEquals(
            ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE,
            SkeinUiState().effectivePeerPolicy("host-1").policy,
        )
        assertTrue(SkeinUiState().effectivePeerPolicy("host-1").steerOnConflict)
        assertEquals(
            ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE,
            SkeinUiState().effectivePeerPolicy("host-1", "proj-1").policy,
        )
        assertTrue(SkeinUiState().effectivePeerPolicy("host-1", "proj-1").steerOnConflict)
    }

    @Test
    fun `setSessionModel and setSessionHarness optimistically update session track efforts count guard concurrency and report inline errors`() =
        runTest(UnconfinedTestDispatcher()) {
            val codexHarness = HarnessInfo(
                kind = ProtocolConstants.HARNESS_CODEX,
                displayName = "Codex",
                available = true,
                models = listOf(
                    ModelInfo(
                        id = "gpt-5.4",
                        displayName = "GPT-5.4",
                        default = true,
                        efforts = listOf("low", "medium", "high", "max"),
                    ),
                    ModelInfo(
                        id = "gpt-4o-mini",
                        displayName = "GPT-4o Mini",
                        efforts = emptyList(),
                    ),
                ),
            )
            val ompHarness = HarnessInfo(
                kind = ProtocolConstants.HARNESS_OMP,
                displayName = "Oh-My-Pi",
                available = true,
                models = listOf(
                    ModelInfo(
                        id = "claude-opus-4-6",
                        displayName = "Claude Opus 4.6",
                        default = true,
                        efforts = listOf("low", "medium", "high", "max"),
                    ),
                    ModelInfo(
                        id = "claude-fast",
                        displayName = "Claude Fast",
                        efforts = emptyList(),
                    ),
                ),
            )
            val host = HostState(
                host = HostInfo(id = "host-1", name = "dev-box", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
                harnesses = listOf(codexHarness, ompHarness),
            )
            val session = Session(
                id = "sess-model-1",
                hostId = "host-1",
                projectId = "proj-1",
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-4o-mini",
                reasoningEffort = "",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(host),
                        sessions = mapOf(session.id to session),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. In-flight setSessionModel blocks concurrent switches, then optimistically updates session + increments seq + reports >1 efforts count
            val modelGate = CompletableDeferred<Result<Unit>>()
            client.setSessionModelHandler = { _, _, _, _ -> modelGate.await() }

            vm.setSessionModel(session.id, "gpt-5.4", "high")
            assertTrue(vm.uiState.value.modelSwitchInFlight)
            assertNull(vm.uiState.value.modelSwitchError)
            assertEquals(0L, vm.uiState.value.modelSwitchCompletedSeq)

            // Concurrent switch attempts are ignored while in-flight
            vm.setSessionModel(session.id, "gpt-4o-mini", "")
            vm.setSessionHarness(session.id, ProtocolConstants.HARNESS_OMP, "claude-opus-4-6", "max")
            assertEquals(1, client.setSessionModelCalls.size)
            assertTrue(client.setSessionHarnessCalls.isEmpty())

            modelGate.complete(Result.success(Unit))
            assertFalse(vm.uiState.value.modelSwitchInFlight)
            assertNull(vm.uiState.value.modelSwitchError)
            assertEquals(1L, vm.uiState.value.modelSwitchCompletedSeq)
            assertEquals(4, vm.uiState.value.modelSwitchLastEffortsCount)
            val afterModel1 = vm.uiState.value.sessions.first { it.id == session.id }
            assertEquals(ProtocolConstants.HARNESS_CODEX, afterModel1.harness)
            assertEquals("gpt-5.4", afterModel1.model)
            assertEquals("high", afterModel1.reasoningEffort)

            // 2. Switching from multi-effort model to zero-effort model accurately reports efforts count = 0
            client.setSessionModelHandler = { _, _, _, _ -> Result.success(Unit) }
            vm.setSessionModel(session.id, "gpt-4o-mini", "")
            assertFalse(vm.uiState.value.modelSwitchInFlight)
            assertEquals(2L, vm.uiState.value.modelSwitchCompletedSeq)
            assertEquals(0, vm.uiState.value.modelSwitchLastEffortsCount)
            val afterModel2 = vm.uiState.value.sessions.first { it.id == session.id }
            assertEquals("gpt-4o-mini", afterModel2.model)
            assertEquals("", afterModel2.reasoningEffort)

            // 3. setSessionHarness optimistically updates harness, model, and effort, increments seq, and tracks multi-effort count
            val harnessGate = CompletableDeferred<Result<Session>>()
            client.setSessionHarnessHandler = { _, _, _, _, _ -> harnessGate.await() }
            vm.setSessionHarness(session.id, ProtocolConstants.HARNESS_OMP, "claude-opus-4-6", "max")
            assertTrue(vm.uiState.value.modelSwitchInFlight)

            harnessGate.complete(
                Result.success(
                    afterModel2.copy(
                        harness = ProtocolConstants.HARNESS_OMP,
                        model = "claude-opus-4-6",
                        reasoningEffort = "max",
                    ),
                ),
            )
            assertFalse(vm.uiState.value.modelSwitchInFlight)
            assertNull(vm.uiState.value.modelSwitchError)
            assertEquals(3L, vm.uiState.value.modelSwitchCompletedSeq)
            assertEquals(4, vm.uiState.value.modelSwitchLastEffortsCount)
            val afterHarness = vm.uiState.value.sessions.first { it.id == session.id }
            assertEquals(ProtocolConstants.HARNESS_OMP, afterHarness.harness)
            assertEquals("claude-opus-4-6", afterHarness.model)
            assertEquals("max", afterHarness.reasoningEffort)

            // 4. Failure reports inline modelSwitchError (not bannerMessage) without incrementing completedSeq
            client.setSessionModelHandler = { _, _, _, _ ->
                Result.failure(IllegalStateException(ProtocolConstants.ERR_HARNESS_UNAVAILABLE))
            }
            vm.setSessionModel(session.id, "claude-fast", "")
            assertFalse(vm.uiState.value.modelSwitchInFlight)
            assertEquals(3L, vm.uiState.value.modelSwitchCompletedSeq)
            assertNull(vm.uiState.value.bannerMessage)
            assertEquals(
                SkeinStr.err_harness_unavailable,
                (vm.uiState.value.modelSwitchError as? UiMessageSpec.StringKeySpec)?.key,
            )

            vm.dismissModelSwitchError()
            assertNull(vm.uiState.value.modelSwitchError)

            // 5. Harness switch failure also reports modelSwitchError without incrementing completedSeq
            client.setSessionHarnessHandler = { _, _, _, _, _ ->
                Result.failure(IllegalStateException(ProtocolConstants.ERR_SESSION_BUSY))
            }
            vm.setSessionHarness(session.id, ProtocolConstants.HARNESS_CODEX, "gpt-5.4", "medium")
            assertFalse(vm.uiState.value.modelSwitchInFlight)
            assertEquals(3L, vm.uiState.value.modelSwitchCompletedSeq)
            assertNull(vm.uiState.value.bannerMessage)
            assertEquals(
                SkeinStr.err_session_busy,
                (vm.uiState.value.modelSwitchError as? UiMessageSpec.StringKeySpec)?.key,
            )

            vm.close()
        }

    @Test
    fun `state snapshot preserves child parentSessionId and peer spawn audit messages across parent and child timelines`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-1", name = "dev-box", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val parentSession = Session(
                id = "sess-parent-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Coordinator",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-12T12:00:00Z",
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(host),
                        sessions = linkedMapOf(parentSession.id to parentSession),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // Simulate EventSessionCreated for spawned child + peer.message (kind = spawn) on both timelines
            val childSession = Session(
                id = "sess-child-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Worker Child",
                harness = ProtocolConstants.HARNESS_OMP,
                status = ProtocolConstants.SESSION_RUNNING,
                parentSessionId = parentSession.id,
                updatedAt = "2026-12-12T12:01:00Z",
            )
            val spawnMsgParent = PeerMessage(
                id = "pm-spawn-parent",
                projectId = "proj-1",
                fromSessionId = parentSession.id,
                fromTitle = parentSession.title,
                toSessionId = childSession.id,
                toTitle = childSession.title,
                kind = ProtocolConstants.PEER_MSG_SPAWN,
                body = "Spawned child session for mobile unit tests",
                deliveredSeq = 10L,
                createdAt = "2026-12-12T12:01:00Z",
            )
            val spawnMsgChild = spawnMsgParent.copy(id = "pm-spawn-child", deliveredSeq = 1L)

            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (childSession.id to childSession),
                        timelines = mapOf(
                            parentSession.id to SessionTimeline(
                                sessionId = parentSession.id,
                                peerMessages = listOf(spawnMsgParent),
                            ),
                            childSession.id to SessionTimeline(
                                sessionId = childSession.id,
                                peerMessages = listOf(spawnMsgChild),
                            ),
                        ),
                    ),
                )
            }

            val childInState = vm.uiState.value.sessions.firstOrNull { it.id == childSession.id }
            assertNotNull(childInState)
            assertEquals(parentSession.id, childInState!!.parentSessionId)

            val parentPeerMsgs = vm.uiState.value.timelines[parentSession.id]?.peerMessages.orEmpty()
            val childPeerMsgs = vm.uiState.value.timelines[childSession.id]?.peerMessages.orEmpty()
            assertEquals(1, parentPeerMsgs.size)
            assertEquals(ProtocolConstants.PEER_MSG_SPAWN, parentPeerMsgs.single().kind)
            assertEquals(1, childPeerMsgs.size)
            assertEquals(ProtocolConstants.PEER_MSG_SPAWN, childPeerMsgs.single().kind)

            // Navigating from child thread to parent thread routes cleanly to parent DetailRoute
            vm.openThread(childSession.id)
            assertEquals(DetailRoute.ThreadTimeline(childSession.id), vm.uiState.value.detailRoute)
            vm.openThread(childInState.parentSessionId)
            assertEquals(DetailRoute.ThreadTimeline(parentSession.id), vm.uiState.value.detailRoute)

            vm.close()
        }

    @Test
    fun `turn completion auto-clears unread only when actively viewing thread and preserves background and manual unread`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-1", name = "dev-box", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val sessBgList = Session(
                id = "sess-bg-list",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Background while on list",
                status = ProtocolConstants.SESSION_RUNNING,
                unread = false,
            )
            val sessBgOther = Session(
                id = "sess-bg-other",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Background while on another thread",
                status = ProtocolConstants.SESSION_RUNNING,
                unread = false,
            )
            val sessViewed = Session(
                id = "sess-viewed",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Currently viewed thread",
                status = ProtocolConstants.SESSION_RUNNING,
                unread = false,
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(host),
                        sessions = linkedMapOf(
                            sessBgList.id to sessBgList,
                            sessBgOther.id to sessBgOther,
                            sessViewed.id to sessViewed,
                        ),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                unreadDwellMs = 0L,
            )

            // 1a. User is on Sessions list (detailRoute == null); background session finishes with unread = true.
            //     It MUST stay unread = true until user opens it.
            assertNull(vm.uiState.value.detailRoute)
            client.updateState { cur ->
                val target = cur.snapshot.sessions.getValue(sessBgList.id)
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (
                            target.id to target.copy(
                                status = ProtocolConstants.SESSION_IDLE,
                                unread = true,
                            )
                            ),
                    ),
                )
            }
            assertTrue(client.sessionStateUpdates.isEmpty())
            assertTrue(vm.uiState.value.sessions.first { it.id == sessBgList.id }.unread)

            // Tapping the unread session opens it and clears unread -> false.
            vm.openThread(sessBgList.id)
            assertEquals(DetailRoute.ThreadTimeline(sessBgList.id), vm.uiState.value.detailRoute)
            assertEquals(listOf(Triple(sessBgList.id, false, null)), client.sessionStateUpdates)
            assertFalse(vm.uiState.value.sessions.first { it.id == sessBgList.id }.unread)

            // 1b. User is viewing sessBgList; a different session (sessBgOther) finishes with unread = true.
            //     sessBgOther MUST stay unread = true until user opens it.
            client.sessionStateUpdates.clear()
            client.updateState { cur ->
                val target = cur.snapshot.sessions.getValue(sessBgOther.id)
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (
                            target.id to target.copy(
                                status = ProtocolConstants.SESSION_IDLE,
                                unread = true,
                            )
                            ),
                    ),
                )
            }
            assertTrue(client.sessionStateUpdates.isEmpty())
            assertTrue(vm.uiState.value.sessions.first { it.id == sessBgOther.id }.unread)

            vm.openThread(sessBgOther.id)
            assertEquals(listOf(Triple(sessBgOther.id, false, null)), client.sessionStateUpdates)
            assertFalse(vm.uiState.value.sessions.first { it.id == sessBgOther.id }.unread)

            // 2. User is actively viewing sessViewed while it runs; when it transitions RUNNING -> IDLE with unread = true,
            //    ViewModel automatically clears unread -> false via setSessionState.
            vm.openThread(sessViewed.id)
            assertEquals(DetailRoute.ThreadTimeline(sessViewed.id), vm.uiState.value.detailRoute)
            client.sessionStateUpdates.clear()

            client.updateState { cur ->
                val target = cur.snapshot.sessions.getValue(sessViewed.id)
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (
                            target.id to target.copy(
                                status = ProtocolConstants.SESSION_IDLE,
                                unread = true,
                            )
                            ),
                    ),
                )
            }
            assertEquals(listOf(Triple(sessViewed.id, false, null)), client.sessionStateUpdates)
            assertFalse(vm.uiState.value.sessions.first { it.id == sessViewed.id }.unread)

            // 3. Manual mark-as-unread on an already-idle currently viewed thread MUST NOT be auto-cleared
            //    by subsequent snapshot updates.
            client.sessionStateUpdates.clear()
            vm.setSessionUnread(sessViewed.id, true)
            assertEquals(listOf(Triple(sessViewed.id, true, null)), client.sessionStateUpdates)
            assertTrue(vm.uiState.value.sessions.first { it.id == sessViewed.id }.unread)

            // Emit another snapshot while still viewing sessViewed (remains SESSION_IDLE, unread = true).
            client.updateState { cur ->
                val target = cur.snapshot.sessions.getValue(sessViewed.id)
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (
                            target.id to target.copy(updatedAt = "2026-12-13T02:00:00Z")
                            ),
                    ),
                )
            }
            assertEquals(listOf(Triple(sessViewed.id, true, null)), client.sessionStateUpdates)
            assertTrue(vm.uiState.value.sessions.first { it.id == sessViewed.id }.unread)

            vm.close()
        }

    @Test
    fun `calculateSyncProgressPercent mirrors Go Layer 1 across edge cases and large values`() {
        assertNull(calculateSyncProgressPercent(0L, 0L))
        assertNull(calculateSyncProgressPercent(42L, 0L))
        assertNull(calculateSyncProgressPercent(10L, -5L))
        assertEquals(0, calculateSyncProgressPercent(-1L, 100L))
        assertEquals(0, calculateSyncProgressPercent(0L, 200L))
        assertEquals(0, calculateSyncProgressPercent(1L, 1000L))
        assertEquals(20, calculateSyncProgressPercent(10L, 50L))
        assertEquals(75, calculateSyncProgressPercent(84L, 112L))
        assertEquals(71, calculateSyncProgressPercent(5L, 7L))
        assertEquals(99, calculateSyncProgressPercent(9999L, 10000L))
        assertEquals(100, calculateSyncProgressPercent(10000L, 10000L))
        assertEquals(100, calculateSyncProgressPercent(12000L, 10000L))
        assertEquals(99, calculateSyncProgressPercent(Long.MAX_VALUE - 1L, Long.MAX_VALUE))
        assertEquals(50, calculateSyncProgressPercent(Long.MAX_VALUE / 2L, Long.MAX_VALUE))

        val hostUnknown = HostState(
            phase = ProtocolConstants.PHASE_SYNCING_SEQ,
            syncLocalSeq = 10L,
            syncTargetSeq = 0L,
        )
        assertNull(hostUnknown.syncProgressPercent)
        assertNull(hostUnknown.syncProgressFraction)

        val hostMid = HostState(
            phase = ProtocolConstants.PHASE_SYNCING_SEQ,
            syncLocalSeq = 10L,
            syncTargetSeq = 50L,
        )
        assertEquals(20, hostMid.syncProgressPercent)
        assertEquals(0.2f, hostMid.syncProgressFraction!!, 0.0001f)

        val hostOvershoot = HostState(
            phase = ProtocolConstants.PHASE_SYNCING_SEQ,
            syncLocalSeq = 12000L,
            syncTargetSeq = 10000L,
        )
        assertEquals(100, hostOvershoot.syncProgressPercent)
        assertEquals(1f, hostOvershoot.syncProgressFraction!!, 0.0001f)
    }

    @Test
    fun `syncProgressLabelArg formats percentage instead of raw seq counts and sync_progress_label resolves both locales`() =
        runTest(UnconfinedTestDispatcher()) {
            val syncingHost = HostState(
                host = HostInfo(
                    id = "host-1",
                    name = "lab",
                    mode = ProtocolConstants.TRANSPORT_WSS,
                ),
                activeMode = ProtocolConstants.TRANSPORT_WSS,
                phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                syncLocalSeq = 10L,
                syncTargetSeq = 50L,
            )
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(syncingHost),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            assertEquals("lab 20%", vm.uiState.value.syncProgressLabelArg)
            assertFalse(vm.uiState.value.syncProgressLabelArg.contains("10/50"))

            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(syncingHost.copy(syncLocalSeq = 0L, syncTargetSeq = 0L)),
                    ),
                )
            }
            assertEquals("lab", vm.uiState.value.syncProgressLabelArg)

            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(syncingHost.copy(phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 50L, syncTargetSeq = 50L)),
                    ),
                )
            }
            assertEquals("", vm.uiState.value.syncProgressLabelArg)

            assertEquals("正在同步 75%", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sync_progress_label, 75))
            assertEquals("Syncing 75%", SkeinStringCatalog.resolve("en-US", SkeinStr.sync_progress_label, 75))

            vm.close()
        }
}
