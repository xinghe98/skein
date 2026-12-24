package io.github.xinghe98.skein

import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.audio.SkeinSoundCue
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.AndroidConnectionKeepAliveBridge
import io.github.xinghe98.skein.bridge.AndroidFluidCloudNotifier
import io.github.xinghe98.skein.bridge.AndroidKeepAliveHost
import io.github.xinghe98.skein.bridge.BackgroundKeepAliveBridge
import io.github.xinghe98.skein.bridge.BackgroundKeepAliveState
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.MobileNotificationEvent
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.bridge.NotificationBridge
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinConnectionKeepAliveService
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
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
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ScreenOffReconnectAndKeepAliveTest {

    private class ReconnectTestClient(
        initialState: ClientBridgeState = ClientBridgeState(),
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val connectHostCalls = mutableListOf<String>()
        var resumeConnectionsCalls = 0
        var connectHostHandler: (suspend (String) -> Result<Unit>)? = null
        var resumeConnectionsHandler: (suspend () -> Result<Unit>)? = null

        fun updateState(block: (ClientBridgeState) -> ClientBridgeState) {
            _state.update(block)
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit

        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())

        override suspend fun connectHost(hostId: String): Result<Unit> {
            connectHostCalls += hostId
            connectHostHandler?.let { return it(hostId) }
            return Result.success(Unit)
        }

        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)

        override suspend fun resumeConnections(): Result<Unit> {
            resumeConnectionsCalls += 1
            resumeConnectionsHandler?.let { return it() }
            return Result.success(Unit)
        }

        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)

        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)

        override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
            Result.failure(UnsupportedOperationException())

        override suspend fun startTurn(
            hostId: String,
            sessionId: String,
            prompt: String,
            clientMsgId: String,
        ): Result<String> = Result.failure(UnsupportedOperationException())

        override suspend fun steerTurn(
            hostId: String,
            sessionId: String,
            turnId: String,
            instruction: String,
            clientMsgId: String,
        ): Result<String> = Result.failure(UnsupportedOperationException())

        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> =
            Result.failure(UnsupportedOperationException())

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
    fun `onAppForeground lets Go bridge-managed reconnect proceed without cancelling it and lifts lockout`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-sleep",
                name = "work-pc",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://192.168.1.20:49280/ws",
            )
            val client = ReconnectTestClient(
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
            )
            // Exhaust all 5 retries while screen is off so the app enters connection lockout.
            client.connectHostHandler = {
                Result.failure(IllegalStateException("ERR_RELAY_UNREACHABLE"))
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                connectRetryDelaysMs = longArrayOf(50L, 50L, 50L, 50L, 50L),
            )
            vm.setAppInForeground(false)
            vm.connectHost(host.id)
            advanceUntilIdle()
            assertTrue("Expected lockout after 5 screen-off failures", vm.uiState.value.isAppConnectionLocked)
            val callsBeforeWake = client.connectHostCalls.size

            // Screen turns on: Go Pool.ResumeConnections() immediately moves host to PHASE_CONNECTING_WSS.
            client.resumeConnectionsHandler = {
                client.updateState { cur ->
                    cur.copy(
                        snapshot = cur.snapshot.copy(
                            hosts = listOf(
                                HostState(
                                    host = host.copy(connected = false),
                                    activeMode = host.mode,
                                    phase = ProtocolConstants.PHASE_CONNECTING_WSS,
                                    lastError = null,
                                ),
                            ),
                        ),
                    )
                }
                Result.success(Unit)
            }

            vm.onAppForeground()
            runCurrent()

            assertEquals(1, client.resumeConnectionsCalls)
            assertEquals(
                "ViewModel MUST NOT call connectHost() and kill Go's active ResumeConnections dial",
                callsBeforeWake,
                client.connectHostCalls.size,
            )
            assertFalse(
                "Lockout should clear immediately once Go ResumeConnections begins reconnecting",
                vm.uiState.value.isAppConnectionLocked,
            )

            // Go reconnect completes and reaches PHASE_LIVE.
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
            runCurrent()
            assertTrue(vm.uiState.value.hosts.first().isLive)
            assertFalse(vm.uiState.value.isAppConnectionLocked)

            vm.close()
        }

    @Test
    fun `superseded dial context canceled awaits Go replacement dial without burning retries`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-vpn-race",
                name = "office-box",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.44:49280/ws",
            )
            val dialStarted = CompletableDeferred<Unit>()
            val dialResult = CompletableDeferred<Result<Unit>>()
            val client = ReconnectTestClient(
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
                    dialStarted.complete(Unit)
                    dialResult.await()
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                connectRetryDelaysMs = longArrayOf(50L, 50L, 50L, 50L, 50L),
            )

            // User taps Retry -> starts manual connectHost().
            vm.connectHost(host.id)
            dialStarted.await()
            assertEquals(1, client.connectHostCalls.size)

            // Mid-dial, network/VPN arrives and Go ResumeConnections supersedes our dial:
            // host stays PHASE_CONNECTING_WSS in Go while our connectHost returns context canceled.
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = false),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_CONNECTING_WSS,
                            ),
                        ),
                    ),
                )
            }
            dialResult.complete(Result.failure(RuntimeException("context canceled")))
            runCurrent()

            // ViewModel must NOT burn a retry or cancel Go's replacement dial.
            assertEquals(1, client.connectHostCalls.size)
            assertFalse(vm.uiState.value.isAppConnectionLocked)
            assertTrue(vm.uiState.value.retryingHostAttempts.isEmpty())

            // Go's replacement dial reaches PHASE_LIVE.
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
            advanceUntilIdle()

            assertEquals(1, client.connectHostCalls.size)
            assertTrue(vm.uiState.value.hosts.first().isLive)
            assertFalse(vm.uiState.value.isAppConnectionLocked)

            vm.close()
        }

    @Test
    fun `duplicate foreground wake protects freshly started manual retry dial from premature abort`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-fresh-dial",
                name = "dev-box",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.0.0.55:49280/ws",
            )
            var nowMs = 10_000L
            val dialGate = CompletableDeferred<Result<Unit>>()
            val client = ReconnectTestClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = false),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_CONNECTING_WSS,
                            ),
                        ),
                    ),
                ),
            ).apply {
                connectHostHandler = { dialGate.await() }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                nowMsProvider = { nowMs },
                scope = this,
            )

            vm.connectHost(host.id)
            runCurrent()

            // Duplicate onAppForeground() fires 500ms later (e.g. onStart followed by ACTION_USER_PRESENT).
            nowMs += 500L
            vm.onAppForeground()
            runCurrent()
            assertEquals(
                "Freshly started dial (<2.5s) must not be aborted by duplicate foreground resume",
                0,
                client.resumeConnectionsCalls,
            )

            // Real network transition (onNetworkAvailable) still always resumes/races on the new interface.
            vm.onNetworkAvailable()
            runCurrent()
            assertEquals(1, client.resumeConnectionsCalls)

            dialGate.complete(Result.success(Unit))
            advanceUntilIdle()
            vm.close()
        }

    @Test
    fun `background keepalive stays active while idle during screen-off and stops when disabled or disconnected`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-notify",
                name = "home-linux",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://192.168.1.9:49280/ws",
            )
            val syncedStates = mutableListOf<BackgroundKeepAliveState>()
            val foregroundEvents = mutableListOf<Boolean>()
            var stopCalls = 0
            val keepAliveBridge = object : BackgroundKeepAliveBridge {
                override fun sync(state: BackgroundKeepAliveState) {
                    syncedStates += state
                }

                override fun setAppInForeground(inForeground: Boolean) {
                    foregroundEvents += inForeground
                }

                override fun stop() {
                    stopCalls += 1
                }
            }
            val client = ReconnectTestClient(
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
            )

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(
                    language = AppLanguage.ZH_CN,
                    liveUpdatesEnabled = false,
                    notificationPrefs = MobileNotificationPrefs(enabled = true),
                ),
                liveClientFactory = { client },
                demoClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
                backgroundKeepAliveBridge = keepAliveBridge,
            )
            runCurrent()

            // Even with liveUpdatesEnabled = false and zero running turns, keepalive MUST be enabled
            // because notifications are enabled and a non-manual-disconnect host exists.
            assertTrue(syncedStates.last().enabled)
            assertEquals(1, syncedStates.last().liveHostCount)
            assertFalse(syncedStates.last().liveActivityActive)

            // Turning screen off keeps keepalive enabled!
            vm.setAppInForeground(false)
            runCurrent()
            assertEquals(false, foregroundEvents.last())
            assertTrue(syncedStates.last().enabled)

            // Disabling notifications (with liveUpdates already false) stops keepalive.
            vm.setNotificationPrefs(MobileNotificationPrefs(enabled = false))
            runCurrent()
            assertFalse(syncedStates.last().enabled)

            // Re-enabling notifications re-enables keepalive; manually disconnecting host stops it.
            vm.setNotificationPrefs(MobileNotificationPrefs(enabled = true))
            runCurrent()
            assertTrue(syncedStates.last().enabled)

            vm.disconnectHost(host.id)
            runCurrent()
            assertFalse(syncedStates.last().enabled)

            // Reconnecting host re-enables keepalive; entering demo mode disables it.
            vm.connectHost(host.id)
            runCurrent()
            assertTrue(syncedStates.last().enabled)

            vm.setDemoMode(true)
            runCurrent()
            assertFalse(syncedStates.last().enabled)

            vm.close()
            assertEquals(1, stopCalls)
        }

    @Test
    fun `AndroidConnectionKeepAliveBridge retries deferred promotion on foreground and keeps notification ID separate`() {
        assertNotEquals(
            "Keepalive service notification ID must not collide with Live Updates Fluid Cloud ID",
            AndroidFluidCloudNotifier.NOTIFICATION_ID,
            SkeinConnectionKeepAliveService.NOTIFICATION_ID,
        )

        var allowForegroundStart = false
        var ensureCalls = 0
        var stopCalls = 0
        val fgTransitions = mutableListOf<Boolean>()

        val fakeHost = object : AndroidKeepAliveHost {
            override fun ensureForeground(state: BackgroundKeepAliveState): Boolean {
                ensureCalls += 1
                return allowForegroundStart
            }

            override fun setAppInForeground(inForeground: Boolean) {
                fgTransitions += inForeground
            }

            override fun stopAndRemove() {
                stopCalls += 1
            }
        }

        val bridge = AndroidConnectionKeepAliveBridge(fakeHost)
        val liveState = BackgroundKeepAliveState(
            enabled = true,
            liveHostCount = 1,
            totalHostCount = 1,
            reconnecting = false,
            liveActivityActive = false,
            locale = "zh-CN",
        )

        // 1. Android 12+ blocks start while in background -> bridge marks deferred retry.
        bridge.setAppInForeground(false)
        bridge.sync(liveState)
        assertEquals(1, ensureCalls)
        assertEquals(0, stopCalls)

        // 2. App returns to foreground -> bridge automatically promotes FGS.
        allowForegroundStart = true
        bridge.setAppInForeground(true)
        assertEquals(2, ensureCalls)
        assertEquals(listOf(false, true), fgTransitions)

        // 3. Duplicate identical state is deduplicated.
        bridge.sync(liveState)
        assertEquals(2, ensureCalls)

        // 4. Timeout clears active flag and re-promotes on next foreground return.
        bridge.onForegroundServiceTimeout()
        bridge.setAppInForeground(true)
        assertEquals(3, ensureCalls)

        // 5. Disabling stops service cleanly.
        bridge.sync(liveState.copy(enabled = false))
        assertEquals(1, stopCalls)

        // 6. Bilingual silent notification copy is non-empty and free of forbidden stack copy.
        val (zhTitle, zhBody) = SkeinConnectionKeepAliveService.formatKeepAliveCopy(liveState)
        assertTrue(zhTitle.contains("Skein"))
        assertTrue(zhBody.contains("1/1"))
        val (enTitle, enBody) = SkeinConnectionKeepAliveService.formatKeepAliveCopy(
            liveState.copy(liveHostCount = 0, reconnecting = true, locale = "en-US"),
        )
        assertTrue(enTitle.contains("reconnecting", ignoreCase = true))
        assertTrue(enBody.contains("Restoring", ignoreCase = true))
    }

    @Test
    fun `startup workspace hydration suppresses sounds and escalation alerts until hydrating completes`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(
                id = "host-hydrate",
                name = "work-box",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://192.168.1.30:49280/ws",
            )
            val nowMs = 1_766_577_600_000L // 2025-12-24T12:00:00Z
            val soundPlayer = SkeinSoundPlayer(
                initialPrefs = NotificationSoundPrefs(enabled = true, onDone = true, onInput = true, onAttention = true),
                headlessMode = true,
            )
            val sentNotifications = mutableListOf<MobileNotificationEvent>()
            val notifBridge = object : NotificationBridge {
                override fun notify(event: MobileNotificationEvent) {
                    sentNotifications += event
                }
            }
            val client = ReconnectTestClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = true),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_LIVE,
                                hydrating = true,
                            ),
                        ),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                nowMsProvider = { nowMs },
                scope = this,
                soundPlayer = soundPlayer,
                notificationBridge = notifBridge,
            )
            vm.setAppInForeground(false)
            runCurrent()

            // Hydration Phase 1-3 delivers pre-existing errored session, >5min old approval,
            // and historical peer alert while host.hydrating == true.
            val oldApproval = ApprovalRequest(
                approvalId = "appr-old-startup",
                sessionId = "sess-old-wait",
                kind = "command",
                command = "terraform apply",
                createdAt = "2025-12-24T11:50:00Z",
            )
            val hydratedSnap = StateSnapshot(
                hosts = listOf(
                    HostState(
                        host = host.copy(connected = true),
                        activeMode = host.mode,
                        phase = ProtocolConstants.PHASE_LIVE,
                        hydrating = true,
                    ),
                ),
                sessions = mapOf(
                    "sess-old-err" to Session(
                        id = "sess-old-err",
                        hostId = host.id,
                        projectId = "proj-1",
                        title = "Old Error",
                        status = ProtocolConstants.SESSION_ERROR,
                    ),
                    "sess-old-wait" to Session(
                        id = "sess-old-wait",
                        hostId = host.id,
                        projectId = "proj-1",
                        title = "Old Waiting",
                        status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                    ),
                ),
                approvals = mapOf("sess-old-wait" to listOf(oldApproval)),
                timelines = mapOf(
                    "sess-old-wait" to SessionTimeline(
                        sessionId = "sess-old-wait",
                        peerMessages = listOf(
                            PeerMessage(
                                id = "pmsg-old-startup",
                                projectId = "proj-1",
                                fromSessionId = "sess-peer",
                                toSessionId = "sess-old-wait",
                                kind = ProtocolConstants.PEER_MSG_ALERT,
                                body = "Old peer alert",
                                createdAt = "2025-12-24T11:45:00Z",
                            ),
                        ),
                    ),
                ),
            )
            client.updateState { it.copy(snapshot = hydratedSnap) }
            runCurrent()

            // Hydration finishes (hydrating = false): baseline settles silently!
            client.updateState {
                it.copy(
                    snapshot = hydratedSnap.copy(
                        hosts = listOf(
                            HostState(
                                host = host.copy(connected = true),
                                activeMode = host.mode,
                                phase = ProtocolConstants.PHASE_LIVE,
                                hydrating = false,
                            ),
                        ),
                    ),
                )
            }
            runCurrent()

            assertTrue(
                "Startup workspace hydration must play 0 sounds, got ${soundPlayer.recentCues()}",
                soundPlayer.recentCues().isEmpty(),
            )
            assertTrue(
                "Startup workspace hydration must dispatch 0 notifications, got $sentNotifications",
                sentNotifications.isEmpty(),
            )

            // Subsequent genuine live approval DOES play NEEDS_INPUT and notify.
            val liveApproval = ApprovalRequest(
                approvalId = "appr-new-live",
                sessionId = "sess-old-wait",
                kind = "command",
                command = "git push",
                createdAt = "2025-12-24T12:00:00Z",
            )
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        approvals = mapOf("sess-old-wait" to listOf(oldApproval, liveApproval)),
                    ),
                )
            }
            runCurrent()

            assertEquals(listOf(SkeinSoundCue.NEEDS_INPUT), soundPlayer.recentCues())
            assertEquals(1, sentNotifications.size)

            vm.close()
        }
}
