package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.Capabilities
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinAppViewModel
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
        val disconnectedHosts = mutableListOf<String>()
        val startedTurns = mutableListOf<Pair<String, String>>()
        val steeredTurns = mutableListOf<Pair<String, String>>()
        val cancelledTurns = mutableListOf<String>()
        val retriedOptimistic = mutableListOf<String>()
        val dismissedOptimistic = mutableListOf<String>()
        val respondedApprovals = mutableListOf<Pair<String, String>>()

        fun updateState(block: (ClientBridgeState) -> ClientBridgeState) {
            _state.update(block)
        }

        fun emitSecurityAlert(alert: SecurityAlertEvent) {
            _alerts.tryEmit(alert)
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) {
            restoredRecords += records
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

        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)

        override suspend fun disconnectHost(hostId: String): Result<Unit> {
            disconnectedHosts += hostId
            return Result.success(Unit)
        }

        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)

        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)

        override suspend fun fetchSessionDigest(hostId: String, sessionId: String) =
            Result.failure<io.github.xinghe98.skein.protocol.SessionDigest>(UnsupportedOperationException())

        override suspend fun startTurn(
            hostId: String,
            sessionId: String,
            prompt: String,
            clientMsgId: String,
        ): Result<String> {
            startedTurns += sessionId to prompt
            return Result.success("cmsg-start-1")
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

        // Simulate fresh relaunch restoring persisted hosts & tokens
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
        val err = draft.parseError as? UiMessageSpec.StringResSpec
        assertEquals(R.string.pairing_short_code_hint, err?.resId)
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

        // Transition host to live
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
    fun `capability gating controls steer and cancel and optimistic retry dismiss`() =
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
            val client = FakeMobileClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        sessions = mapOf(
                            noSteerRunning.id to noSteerRunning,
                            steerCapableRunning.id to steerCapableRunning,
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

            // No-steer session refuses mid-turn steer
            vm.sendOrSteerMessage("sess-nosteer", "Keep it short")
            assertTrue(client.steeredTurns.isEmpty())
            val capErr = vm.uiState.value.bannerMessage as? UiMessageSpec.StringResSpec
            assertEquals(R.string.err_capability_unsupported, capErr?.resId)

            // No-cancel session refuses cancel
            vm.cancelActiveTurn("sess-nosteer")
            assertTrue(client.cancelledTurns.isEmpty())

            // Steer-capable + cancel-capable session succeeds
            vm.sendOrSteerMessage("sess-steer", "Focus on tests")
            assertEquals(listOf("sess-steer" to "Focus on tests"), client.steeredTurns)

            vm.cancelActiveTurn("sess-steer")
            assertEquals(listOf("sess-steer"), client.cancelledTurns)

            // Optimistic retry & dismiss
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
}
