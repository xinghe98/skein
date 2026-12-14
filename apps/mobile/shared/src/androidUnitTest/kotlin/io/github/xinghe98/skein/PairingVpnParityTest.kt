package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.security.TokenStore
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
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

@OptIn(ExperimentalCoroutinesApi::class)
class PairingVpnParityTest {

    /**
     * Mirrors KeystoreTokenStore & IosTokenStore semantics (including stub host creation if
     * saveToken is called before saveHost) while counting write operations for regression assertions.
     */
    private class KeystoreSemanticsTokenStore(
        initialRecords: List<StoredHostRecord> = emptyList(),
    ) : TokenStore {
        private val records = LinkedHashMap<String, StoredHostRecord>()
        var saveHostCalls: Int = 0
        var saveTokenCalls: Int = 0

        init {
            initialRecords.forEach { rec ->
                records[rec.host.id] = rec
            }
        }

        override fun saveHost(host: HostInfo, token: String) {
            if (host.id.isBlank()) return
            saveHostCalls += 1
            val existing = records[host.id]
            val resolvedToken = token.ifBlank { existing?.token.orEmpty() }
            val resolvedSeq = existing?.lastSeq ?: 0L
            records[host.id] = StoredHostRecord(
                host = host,
                token = resolvedToken,
                lastSeq = resolvedSeq,
            )
        }

        override fun saveToken(hostId: String, token: String) {
            if (hostId.isBlank() || token.isBlank()) return
            saveTokenCalls += 1
            val existing = records[hostId]
            records[hostId] = if (existing != null) {
                existing.copy(token = token)
            } else {
                StoredHostRecord(
                    host = HostInfo(id = hostId, name = hostId),
                    token = token,
                )
            }
        }

        override fun updateHostSeq(hostId: String, lastSeq: Long) {
            val existing = records[hostId] ?: return
            if (existing.lastSeq == lastSeq) return
            records[hostId] = existing.copy(lastSeq = lastSeq)
        }

        override fun getToken(hostId: String): String? =
            records[hostId]?.token?.ifBlank { null }

        override fun getAllHosts(): List<StoredHostRecord> =
            records.values.sortedBy { it.host.name.lowercase() }

        override fun removeHost(hostId: String) {
            records.remove(hostId)
        }
    }

    private class RecordingPairingClient : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState())
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        var registerAndConnectCalls: Int = 0
        val connectHostCalls = mutableListOf<String>()
        var registerHandler: (suspend (String) -> Result<HostInfo>)? = null
        var connectHandler: (suspend (String) -> Result<Unit>)? = null

        fun emitToken(hostId: String, token: String) {
            _tokens.tryEmit(IssuedTokenEvent(hostId, token))
        }

        fun emitSnapshot(snapshot: StateSnapshot) {
            _state.update { it.copy(snapshot = snapshot) }
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit

        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> {
            registerAndConnectCalls += 1
            registerHandler?.let { return it(bundleJson) }
            val bundle = ProtocolJson.decodeFromString<PairingBundle>(bundleJson)
            val host = HostInfo(
                id = "host-${bundle.hostName.trim()}",
                name = bundle.hostName.trim(),
                mode = if (bundle.hasDirectWss) ProtocolConstants.TRANSPORT_WSS else ProtocolConstants.TRANSPORT_RELAY,
                address = bundle.wssUrl.ifBlank { bundle.relay?.relayUrl.orEmpty() },
                addressCandidates = bundle.wssCandidates,
                relayUrl = bundle.relay?.relayUrl.orEmpty(),
                relayRouteId = bundle.relay?.routeId.orEmpty(),
                certFingerprintSha256 = bundle.certFingerprintSha256,
                hostPublicKeyX25519 = bundle.relay?.hostPublicKeyX25519.orEmpty(),
                connected = true,
            )
            emitToken(host.id, "tok_default_${registerAndConnectCalls}")
            emitSnapshot(
                StateSnapshot(
                    hosts = listOf(HostState(host = host, activeMode = host.mode, phase = ProtocolConstants.PHASE_LIVE)),
                ),
            )
            return Result.success(host)
        }

        override suspend fun connectHost(hostId: String): Result<Unit> {
            connectHostCalls += hostId
            connectHandler?.let { return it(hostId) }
            return Result.success(Unit)
        }

        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
        override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
            Result.success(SessionDigest(sessionId = sessionId))
        override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> =
            Result.success(clientMsgId.ifBlank { "cmsg-1" })
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
            Result.success(clientMsgId.ifBlank { "cmsg-2" })
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = true
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
            Result.success(Unit)
        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> = runCatching {
            ProtocolJson.decodeFromString<PairingBundle>(rawJson)
        }
        override fun close() = Unit
    }

    private fun locateRepoFile(relativePath: String): File =
        generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")

    @Test
    fun `HostInfo JSON round-trip preserves address_candidates and omits empty list on compact encode`() {
        val withCandidatesJson = """
            {
              "id": "host-office-pc",
              "name": "office-pc",
              "mode": "wss",
              "address": "wss://192.168.1.20:49280/ws",
              "address_candidates": [
                "wss://192.168.1.20:49280/ws",
                "wss://10.8.0.5:49280/ws"
              ],
              "cert_fingerprint_sha256": "sha256:abc123",
              "connected": true,
              "zero_telemetry": true
            }
        """.trimIndent()

        val decoded = ProtocolJson.decodeFromString<HostInfo>(withCandidatesJson)
        assertEquals("host-office-pc", decoded.id)
        assertEquals(
            listOf("wss://192.168.1.20:49280/ws", "wss://10.8.0.5:49280/ws"),
            decoded.addressCandidates,
        )

        val reEncoded = ProtocolJson.encodeToString(decoded)
        assertTrue("Expected address_candidates in serialized JSON", reEncoded.contains("\"address_candidates\""))
        assertEquals(decoded, ProtocolJson.decodeFromString<HostInfo>(reEncoded))

        val withoutCandidatesJson = """
            {
              "id": "host-legacy",
              "name": "legacy",
              "mode": "wss",
              "address": "wss://192.168.1.21:49280/ws"
            }
        """.trimIndent()
        val decodedWithout = ProtocolJson.decodeFromString<HostInfo>(withoutCandidatesJson)
        assertTrue(decodedWithout.addressCandidates.isEmpty())

        val compactEncoded = ProtocolJson.encodeToString(decodedWithout)
        assertFalse(
            "Empty addressCandidates must be omitted from encoded HostInfo JSON",
            compactEncoded.contains("address_candidates"),
        )
    }

    @Test
    fun `first pairing mid-sync failure after token issue persists full HostInfo and retries via connectHost`() =
        runTest(UnconfinedTestDispatcher()) {
            val tokenStore = KeystoreSemanticsTokenStore()
            val client = RecordingPairingClient()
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
                  "host_name": "office-pc",
                  "wss_url": "wss://192.168.1.20:49280/ws",
                  "wss_candidates": [
                    "wss://192.168.1.20:49280/ws",
                    "wss://10.8.0.5:49280/ws"
                  ],
                  "cert_fingerprint_sha256": "sha256:fp-office",
                  "relay": {
                    "relay_url": "https://relay.example.com",
                    "route_id": "route-office",
                    "host_public_key_x25519": "pubkey-office"
                  },
                  "one_time_code": "SKN-4412-9901",
                  "expires_at": "2026-12-03T04:00:00Z"
                }
            """.trimIndent()

            // Simulate auth.pair succeeding and issuing a bearer token BEFORE events.replay times out.
            client.registerHandler = {
                client.emitToken("host-office-pc", "tok_issued_before_replay_timeout")
                Result.failure(IllegalStateException("replay timeout during VPN hiccup"))
            }

            vm.onPairingInputChanged(bundleJson)
            vm.submitPairingAndConnect()

            // Full HostInfo + token must be saved atomically via saveHost — never an empty-address ghost!
            assertEquals(0, tokenStore.saveTokenCalls)
            assertEquals(1, client.registerAndConnectCalls)
            assertTrue(client.connectHostCalls.isEmpty())
            assertNotNull(vm.uiState.value.bannerMessage)
            assertFalse(vm.uiState.value.pairingDraft.isPairingInFlight)

            val storedAfterFailure = tokenStore.getAllHosts()
            assertEquals(1, storedAfterFailure.size)
            val rec = storedAfterFailure.first()
            assertEquals("host-office-pc", rec.host.id)
            assertEquals("office-pc", rec.host.name)
            assertEquals(ProtocolConstants.TRANSPORT_WSS, rec.host.mode)
            assertEquals("wss://192.168.1.20:49280/ws", rec.host.address)
            assertEquals(
                listOf("wss://192.168.1.20:49280/ws", "wss://10.8.0.5:49280/ws"),
                rec.host.addressCandidates,
            )
            assertEquals("sha256:fp-office", rec.host.certFingerprintSha256)
            assertEquals("https://relay.example.com", rec.host.relayUrl)
            assertEquals("route-office", rec.host.relayRouteId)
            assertEquals("pubkey-office", rec.host.hostPublicKeyX25519)
            assertEquals("tok_issued_before_replay_timeout", rec.token)

            // Retry with the same draft must call connectHost(hostId) directly instead of re-sending
            // the already-consumed one-time code to registerAndConnectPairing!
            client.connectHandler = { hid ->
                client.emitSnapshot(
                    StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = rec.host.copy(connected = true),
                                activeMode = ProtocolConstants.TRANSPORT_WSS,
                                phase = ProtocolConstants.PHASE_LIVE,
                            ),
                        ),
                    ),
                )
                assertEquals("host-office-pc", hid)
                Result.success(Unit)
            }

            vm.submitPairingAndConnect()

            assertEquals(1, client.registerAndConnectCalls)
            assertEquals(listOf("host-office-pc"), client.connectHostCalls)
            assertEquals(MainTab.HOSTS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)
            assertEquals("", vm.uiState.value.pairingDraft.rawInput)

            vm.close()
        }

    @Test
    fun `first pairing failure before token issue still retries registerAndConnectPairing`() =
        runTest(UnconfinedTestDispatcher()) {
            val tokenStore = KeystoreSemanticsTokenStore()
            val client = RecordingPairingClient()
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
                  "host_name": "lab-box",
                  "wss_url": "wss://10.8.0.9:49280/ws",
                  "cert_fingerprint_sha256": "sha256:fp-lab",
                  "one_time_code": "SKN-1000-2000",
                  "expires_at": "2026-12-03T04:00:00Z"
                }
            """.trimIndent()

            // First attempt fails before reaching daemon (no token issued).
            client.registerHandler = { Result.failure(IllegalStateException("dial unreachable")) }
            vm.onPairingInputChanged(bundleJson)
            vm.submitPairingAndConnect()

            assertTrue(tokenStore.getAllHosts().isEmpty())
            assertEquals(1, client.registerAndConnectCalls)
            assertTrue(client.connectHostCalls.isEmpty())

            // Second attempt (after user turns on VPN) must re-invoke registerAndConnectPairing with the code.
            client.registerHandler = null
            vm.submitPairingAndConnect()

            assertEquals(2, client.registerAndConnectCalls)
            assertTrue(client.connectHostCalls.isEmpty())
            assertEquals(1, tokenStore.getAllHosts().size)
            assertEquals(MainTab.HOSTS, vm.uiState.value.currentTab)

            vm.close()
        }

    @Test
    fun `switching pairing draft to new one_time_code clears consumed-code retry tracking`() =
        runTest(UnconfinedTestDispatcher()) {
            val tokenStore = KeystoreSemanticsTokenStore()
            val client = RecordingPairingClient()
            val vm = SkeinAppViewModel(
                tokenStore = tokenStore,
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                nowMsProvider = { 1_796_270_000_000L },
                scope = this,
            )

            val firstBundle = """
                {
                  "schema_version": "v1",
                  "host_name": "office-pc",
                  "wss_url": "wss://192.168.1.20:49280/ws",
                  "cert_fingerprint_sha256": "sha256:fp-1",
                  "one_time_code": "SKN-1111-2222",
                  "expires_at": "2026-12-03T04:00:00Z"
                }
            """.trimIndent()
            val secondBundle = """
                {
                  "schema_version": "v1",
                  "host_name": "office-pc",
                  "wss_url": "wss://10.8.0.5:49280/ws",
                  "cert_fingerprint_sha256": "sha256:fp-1",
                  "one_time_code": "SKN-3333-4444",
                  "expires_at": "2026-12-03T04:00:00Z"
                }
            """.trimIndent()

            client.registerHandler = {
                client.emitToken("host-office-pc", "tok_first")
                Result.failure(IllegalStateException("sync interrupted"))
            }
            vm.onPairingInputChanged(firstBundle)
            vm.submitPairingAndConnect()
            assertEquals(1, client.registerAndConnectCalls)

            // User scans a fresh QR with a new one_time_code -> must use registerAndConnectPairing again.
            client.registerHandler = null
            vm.onPairingInputChanged(secondBundle)
            vm.submitPairingAndConnect()

            assertEquals(2, client.registerAndConnectCalls)
            assertTrue(client.connectHostCalls.isEmpty())
            assertEquals(MainTab.HOSTS, vm.uiState.value.currentTab)

            vm.close()
        }

    @Test
    fun `live snapshot persists updated addressCandidates without redundant tokenStore writes`() =
        runTest(UnconfinedTestDispatcher()) {
            val initialHost = HostInfo(
                id = "host-intranet",
                name = "intranet-dev",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://192.168.1.50:49280/ws",
                relayUrl = "https://relay.example.com",
                relayRouteId = "route-intranet",
                certFingerprintSha256 = "sha256:pin-intranet",
                hostPublicKeyX25519 = "pubkey-intranet",
            )
            val tokenStore = KeystoreSemanticsTokenStore(
                initialRecords = listOf(
                    StoredHostRecord(
                        host = initialHost,
                        token = "tok_persisted",
                        lastSeq = 42L,
                    ),
                ),
            )
            val client = RecordingPairingClient()
            val vm = SkeinAppViewModel(
                tokenStore = tokenStore,
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            assertEquals(0, tokenStore.saveHostCalls)

            val learnedCandidates = listOf(
                "wss://10.8.0.50:49280/ws",
                "wss://192.168.1.50:49280/ws",
            )
            val liveHost = HostInfo(
                id = initialHost.id,
                name = initialHost.name,
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://10.8.0.50:49280/ws",
                addressCandidates = learnedCandidates,
                connected = true,
            )
            val liveSnap = StateSnapshot(
                hosts = listOf(
                    HostState(
                        host = liveHost,
                        activeMode = ProtocolConstants.TRANSPORT_WSS,
                        phase = ProtocolConstants.PHASE_LIVE,
                        syncLocalSeq = 42L,
                    ),
                ),
            )

            // First snapshot carrying learned LAN+VPN candidates persists cleanly once.
            client.emitSnapshot(liveSnap)
            assertEquals(1, tokenStore.saveHostCalls)

            val savedOnce = tokenStore.getAllHosts().single()
            assertEquals("wss://10.8.0.50:49280/ws", savedOnce.host.address)
            assertEquals(learnedCandidates, savedOnce.host.addressCandidates)
            // Must preserve pinned cert, relay config, token, and lastSeq even if snapshot omitted them.
            assertEquals("sha256:pin-intranet", savedOnce.host.certFingerprintSha256)
            assertEquals("https://relay.example.com", savedOnce.host.relayUrl)
            assertEquals("route-intranet", savedOnce.host.relayRouteId)
            assertEquals("pubkey-intranet", savedOnce.host.hostPublicKeyX25519)
            assertEquals("tok_persisted", savedOnce.token)
            assertEquals(42L, savedOnce.lastSeq)

            // Subsequent snapshots with unchanged addressCandidates must NOT spam tokenStore writes.
            client.emitSnapshot(liveSnap.copy(hosts = listOf(liveSnap.hosts.first().copy(syncLocalSeq = 43L))))
            client.emitSnapshot(liveSnap.copy(hosts = listOf(liveSnap.hosts.first().copy(syncLocalSeq = 44L))))
            assertEquals(1, tokenStore.saveHostCalls)

            // A partial/transient snapshot with empty addressCandidates must NOT wipe learned candidates.
            client.emitSnapshot(
                StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = liveHost.copy(addressCandidates = emptyList()),
                            activeMode = ProtocolConstants.TRANSPORT_WSS,
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                ),
            )
            assertEquals(1, tokenStore.saveHostCalls)
            assertEquals(learnedCandidates, tokenStore.getAllHosts().single().host.addressCandidates)

            // When a new VPN candidate is learned later, tokenStore persists the updated set once.
            val expandedCandidates = learnedCandidates + "wss://100.64.0.50:49280/ws"
            client.emitSnapshot(
                StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = liveHost.copy(addressCandidates = expandedCandidates),
                            activeMode = ProtocolConstants.TRANSPORT_WSS,
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                ),
            )
            assertEquals(2, tokenStore.saveHostCalls)
            assertEquals(expandedCandidates, tokenStore.getAllHosts().single().host.addressCandidates)

            vm.close()
        }

    @Test
    fun `Android and iOS network monitors both detect split-tunnel VPN transitions`() {
        val androidAppSrc = locateRepoFile(
            "apps/mobile/androidApp/src/main/kotlin/io/github/xinghe98/skein/SkeinApplication.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "SkeinApplication must monitor TRANSPORT_VPN changes",
            androidAppSrc.contains("NetworkCapabilities.TRANSPORT_VPN"),
        )
        assertTrue(
            "SkeinApplication VPN NetworkRequest must remove NET_CAPABILITY_NOT_VPN",
            androidAppSrc.contains("removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)"),
        )
        assertTrue(
            "SkeinApplication must register dedicated vpnNetworkCallback",
            androidAppSrc.contains("registerNetworkCallback(vpnRequest, vpnCb)"),
        )

        val iosMonitorSrc = locateRepoFile(
            "apps/mobile/iosApp/SkeinApp/SwiftNotificationDriver.swift",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "iOS SkeinNetworkMonitor must include path.availableInterfaces in interfaceSignature for split-tunnel utun detection",
            iosMonitorSrc.contains("path.availableInterfaces"),
        )
    }
}
