package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessUpgradeResult
import io.github.xinghe98.skein.protocol.HarnessUpgradeState
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SettingsCategory
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.CANONICAL_HARNESS_KINDS
import io.github.xinghe98.skein.ui.screens.countInstalledCanonicalHarnesses
import io.github.xinghe98.skein.ui.screens.formatHarnessVersionLine
import io.github.xinghe98.skein.ui.screens.harnessDisplayName
import io.github.xinghe98.skein.ui.screens.hasAnyHarnessUpdateAvailable
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SettingsHarnessesTest {

    private class FakeHarnessesBridgeClient(
        initialHosts: List<HostState>,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(
            ClientBridgeState(snapshot = StateSnapshot(hosts = initialHosts)),
        )
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _issuedTokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 4)
        override val issuedTokens: Flow<IssuedTokenEvent> = _issuedTokens.asSharedFlow()

        private val _securityAlerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 4)
        override val securityAlerts: Flow<SecurityAlertEvent> = _securityAlerts.asSharedFlow()

        val statusCalls = mutableListOf<Pair<String, String>>()
        val checkCalls = mutableListOf<Triple<String, String, Boolean>>()
        val upgradeCalls = mutableListOf<Triple<String, String, Boolean>>()
        val cancelCalls = mutableListOf<Pair<String, String>>()

        var statusHandler: (String, String) -> Result<HarnessUpgradeResult> = { hostId, _ ->
            Result.success(
                HarnessUpgradeResult(
                    hostId = hostId,
                    states = listOf(
                        HarnessUpgradeState(
                            kind = ProtocolConstants.HARNESS_CODEX,
                            phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE,
                            checkStatus = ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE,
                            supportsCheck = true,
                            supportsUpgrade = true,
                            method = "npm",
                            commandPreview = "npm install -g @openai/codex@latest",
                            currentVersion = "0.24.0",
                            latestVersion = "0.25.0",
                            activeSessions = 2,
                            updatedAt = "2026-12-18T06:00:00Z",
                        ),
                    ),
                    updatedAt = "2026-12-18T06:00:00Z",
                ),
            )
        }

        var checkHandler: (String, String, Boolean) -> Result<HarnessUpgradeResult> = { hostId, harness, _ ->
            val target = harness.ifBlank { ProtocolConstants.HARNESS_CODEX }
            Result.success(
                HarnessUpgradeResult(
                    hostId = hostId,
                    states = listOf(
                        HarnessUpgradeState(
                            kind = target,
                            phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE,
                            checkStatus = ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE,
                            supportsCheck = true,
                            supportsUpgrade = true,
                            method = "npm",
                            commandPreview = "npm install -g @openai/codex@latest",
                            currentVersion = "0.24.0",
                            latestVersion = "0.26.0",
                            activeSessions = 2,
                            checkedAt = "2026-12-18T06:01:00Z",
                            updatedAt = "2026-12-18T06:01:00Z",
                        ),
                    ),
                    updatedAt = "2026-12-18T06:01:00Z",
                ),
            )
        }

        var upgradeHandler: (String, String, Boolean) -> Result<HarnessUpgradeResult> = { hostId, harness, force ->
            val target = harness.ifBlank { ProtocolConstants.HARNESS_CODEX }
            if (!force) {
                Result.failure(
                    IllegalStateException(
                        "${ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS}: harness \"$target\" has 2 active session(s); confirm force upgrade to continue",
                    ),
                )
            } else {
                Result.success(
                    HarnessUpgradeResult(
                        hostId = hostId,
                        states = listOf(
                            HarnessUpgradeState(
                                kind = target,
                                phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_UPGRADING,
                                checkStatus = ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE,
                                supportsCheck = true,
                                supportsUpgrade = true,
                                method = "npm",
                                commandPreview = "npm install -g @openai/codex@latest",
                                currentVersion = "0.24.0",
                                latestVersion = "0.26.0",
                                outputTail = "Downloading @openai/codex@0.26.0...",
                                startedAt = "2026-12-18T06:02:00Z",
                                updatedAt = "2026-12-18T06:02:00Z",
                            ),
                        ),
                        updatedAt = "2026-12-18T06:02:00Z",
                    ),
                )
            }
        }

        var cancelHandler: (String, String) -> Result<HarnessUpgradeResult> = { hostId, harness ->
            val target = harness.ifBlank { ProtocolConstants.HARNESS_CODEX }
            Result.success(
                HarnessUpgradeResult(
                    hostId = hostId,
                    states = listOf(
                        HarnessUpgradeState(
                            kind = target,
                            phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_CANCELLED,
                            checkStatus = ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE,
                            supportsCheck = true,
                            supportsUpgrade = true,
                            currentVersion = "0.24.0",
                            latestVersion = "0.26.0",
                            finishedAt = "2026-12-18T06:02:30Z",
                            updatedAt = "2026-12-18T06:02:30Z",
                        ),
                    ),
                    updatedAt = "2026-12-18T06:02:30Z",
                ),
            )
        }

        override suspend fun getHarnessUpgradeStatus(hostId: String, harness: String): Result<HarnessUpgradeResult> {
            statusCalls += hostId to harness
            return statusHandler(hostId, harness)
        }

        override suspend fun checkHarnessUpdates(
            hostId: String,
            harness: String,
            force: Boolean,
        ): Result<HarnessUpgradeResult> {
            checkCalls += Triple(hostId, harness, force)
            return checkHandler(hostId, harness, force)
        }

        override suspend fun upgradeHarness(
            hostId: String,
            harness: String,
            force: Boolean,
        ): Result<HarnessUpgradeResult> {
            upgradeCalls += Triple(hostId, harness, force)
            return upgradeHandler(hostId, harness, force)
        }

        override suspend fun cancelHarnessUpgrade(hostId: String, harness: String): Result<HarnessUpgradeResult> {
            cancelCalls += hostId to harness
            return cancelHandler(hostId, harness)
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
        ): Result<String> = Result.success("cmsg-2")
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = true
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
    fun `HarnessUpgradeState and HostState harness_upgrades JSON deserialize accurately`() {
        val hostJson = """
            {
              "host": { "id": "host-1", "name": "devbox", "mode": "wss", "connected": true },
              "active_mode": "wss",
              "phase": "live",
              "harnesses": [
                { "kind": "codex", "display_name": "Codex", "available": true, "version": "0.24.0", "binary_path": "/usr/local/bin/codex" }
              ],
              "harness_upgrades": [
                {
                  "kind": "codex",
                  "phase": "idle",
                  "check_status": "update_available",
                  "supports_check": true,
                  "supports_upgrade": true,
                  "method": "npm",
                  "command_preview": "npm install -g @openai/codex@latest",
                  "current_version": "0.24.0",
                  "latest_version": "0.25.0",
                  "previous_version": "0.23.1",
                  "active_sessions": 3,
                  "output_tail": "checked registry",
                  "error_code": "",
                  "error_message": "",
                  "checked_at": "2026-12-18T06:00:00Z",
                  "updated_at": "2026-12-18T06:00:00Z"
                }
              ]
            }
        """.trimIndent()

        val decodedHost = ProtocolJson.decodeFromString<HostState>(hostJson)
        assertEquals(1, decodedHost.harnessUpgrades.size)
        val st = decodedHost.harnessUpgrades.first()
        assertEquals(ProtocolConstants.HARNESS_CODEX, st.kind)
        assertEquals(ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE, st.phase)
        assertEquals(ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE, st.checkStatus)
        assertTrue(st.supportsCheck)
        assertTrue(st.supportsUpgrade)
        assertTrue(st.hasUpdateAvailable)
        assertFalse(st.isActive)
        assertEquals("npm", st.method)
        assertEquals("npm install -g @openai/codex@latest", st.commandPreview)
        assertEquals("0.24.0", st.currentVersion)
        assertEquals("0.25.0", st.latestVersion)
        assertEquals("0.23.1", st.previousVersion)
        assertEquals(3, st.activeSessions)
        assertEquals("checked registry", st.outputTail)
        assertEquals("2026-12-18T06:00:00Z", st.checkedAt)
        assertNull(st.startedAt)

        // Default empty list when field is omitted
        val minimalHost = ProtocolJson.decodeFromString<HostState>(
            """{"host":{"id":"host-2"},"phase":"live"}""",
        )
        assertTrue(minimalHost.harnessUpgrades.isEmpty())
    }

    @Test
    fun `ViewModel Harnesses actions cover auto-refresh, check, busy prompt, force upgrade, and cancel`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-alpha", name = "alpha", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
                harnesses = listOf(
                    HarnessInfo(kind = ProtocolConstants.HARNESS_CODEX, displayName = "Codex", available = true, version = "0.24.0"),
                    HarnessInfo(kind = ProtocolConstants.HARNESS_OMP, displayName = "Oh-My-Pi", available = true, version = "19.2.0"),
                ),
            )
            val fakeClient = FakeHarnessesBridgeClient(listOf(host))
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(false) },
                liveClientFactory = { fakeClient },
                scope = this,
            )
            val actions = vm.toUiActions()
            runCurrent()

            // Opening HARNESSES automatically refreshes upgrade status for the host
            actions.onOpenSettingsCategory(SettingsCategory.HARNESSES)
            runCurrent()
            assertEquals(DetailRoute.SettingsCategoryDetail(SettingsCategory.HARNESSES), vm.uiState.value.detailRoute)
            assertEquals(listOf("host-alpha" to ""), fakeClient.statusCalls)
            assertEquals(1, vm.uiState.value.hosts.first().harnessUpgrades.size)

            // Check updates updates latest_version and clears busy flag
            actions.onCheckHarnessUpdates("host-alpha", ProtocolConstants.HARNESS_CODEX, true)
            runCurrent()
            assertFalse(vm.uiState.value.harnessesCheckBusy)
            assertEquals(listOf(Triple("host-alpha", "codex", true)), fakeClient.checkCalls)
            assertEquals("0.26.0", vm.uiState.value.hosts.first().harnessUpgrades.first().latestVersion)

            // Upgrade without force triggers busy-sessions prompt with parsed active session count
            actions.onUpgradeHarness("host-alpha", ProtocolConstants.HARNESS_CODEX, false)
            runCurrent()
            val prompt = vm.uiState.value.harnessUpgradeBusyPrompt
            assertNotNull(prompt)
            assertEquals("host-alpha", prompt?.hostId)
            assertEquals(ProtocolConstants.HARNESS_CODEX, prompt?.harness)
            assertEquals(2, prompt?.activeSessions)
            assertNull(vm.uiState.value.harnessUpgradeError)

            // Confirming force upgrade clears prompt and transitions harness to upgrading
            actions.onUpgradeHarness("host-alpha", ProtocolConstants.HARNESS_CODEX, true)
            runCurrent()
            assertNull(vm.uiState.value.harnessUpgradeBusyPrompt)
            val upgradingState = vm.uiState.value.hosts.first().harnessUpgrades.first()
            assertEquals(ProtocolConstants.HARNESS_UPGRADE_PHASE_UPGRADING, upgradingState.phase)
            assertTrue(upgradingState.isActive)

            // Cancelling transitions harness to cancelled
            actions.onCancelHarnessUpgrade("host-alpha", ProtocolConstants.HARNESS_CODEX)
            runCurrent()
            assertEquals(listOf("host-alpha" to "codex"), fakeClient.cancelCalls)
            assertEquals(
                ProtocolConstants.HARNESS_UPGRADE_PHASE_CANCELLED,
                vm.uiState.value.hosts.first().harnessUpgrades.first().phase,
            )

            // Dismissing busy prompt helper works
            actions.onUpgradeHarness("host-alpha", ProtocolConstants.HARNESS_CODEX, false)
            runCurrent()
            assertNotNull(vm.uiState.value.harnessUpgradeBusyPrompt)
            actions.onDismissHarnessUpgradeBusyPrompt()
            assertNull(vm.uiState.value.harnessUpgradeBusyPrompt)

            vm.close()
        }

    @Test
    fun `SkeinErrorLocalizer localizes all four ERR_HARNESS_UPGRADE error codes in en-US and zh-CN`() {
        val codes = listOf(
            ProtocolConstants.ERR_HARNESS_UPGRADE_IN_PROGRESS,
            ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS,
            ProtocolConstants.ERR_HARNESS_UPGRADE_UNSUPPORTED,
            ProtocolConstants.ERR_HARNESS_UPGRADE_FAILED,
            ProtocolConstants.ERR_METHOD_NOT_FOUND,
        )
        codes.forEach { code ->
            val en = SkeinErrorLocalizer.fromRpcError(RPCError(errorCode = code)).resolve("en-US")
            val zh = SkeinErrorLocalizer.fromRpcError(RPCError(errorCode = code)).resolve("zh-CN")
            assertTrue("Expected localized en-US copy for $code, got '$en'", en.isNotBlank() && !en.contains(code))
            assertTrue("Expected localized zh-CN copy for $code, got '$zh'", zh.isNotBlank() && !zh.contains(code))

            val fromEx = SkeinErrorLocalizer.fromThrowable(IllegalStateException("$code: detail")).resolve("en-US")
            assertEquals(en, fromEx)
        }
    }

    @Test
    fun `summary count, update indicator, display name, and version formatting helpers work accurately`() {
        assertEquals(5, CANONICAL_HARNESS_KINDS.size)
        val host = HostState(
            host = HostInfo(id = "h1", name = "box", connected = true),
            harnesses = listOf(
                HarnessInfo(kind = ProtocolConstants.HARNESS_OPENCODE, available = true, version = "0.3.12"),
                HarnessInfo(kind = ProtocolConstants.HARNESS_AGY, available = false),
                HarnessInfo(kind = ProtocolConstants.HARNESS_CODEX, available = true, version = "0.24.0"),
                HarnessInfo(kind = ProtocolConstants.HARNESS_OMP, available = true, version = "19.2.0"),
                HarnessInfo(kind = ProtocolConstants.HARNESS_PTY, available = true), // non-canonical ignored
            ),
            harnessUpgrades = listOf(
                HarnessUpgradeState(
                    kind = ProtocolConstants.HARNESS_CODEX,
                    checkStatus = ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE,
                ),
            ),
        )
        assertEquals(3, countInstalledCanonicalHarnesses(host))
        assertEquals(0, countInstalledCanonicalHarnesses(null))
        assertTrue(hasAnyHarnessUpdateAvailable(listOf(host)))
        assertFalse(hasAnyHarnessUpdateAvailable(listOf(host.copy(harnessUpgrades = emptyList()))))

        assertEquals("v0.24.0 → v0.25.0", formatHarnessVersionLine("0.24.0", "0.25.0", hasUpdate = true))
        assertEquals("v0.24.0", formatHarnessVersionLine("v0.24.0", "0.24.0", hasUpdate = true))
        assertEquals("v0.24.0", formatHarnessVersionLine("0.24.0", "0.25.0", hasUpdate = false))
        assertEquals("v19.1.1", formatHarnessVersionLine("omp/19.1.1", "", hasUpdate = false))
        assertEquals("v0.172.0", formatHarnessVersionLine("codex-cli 0.172.0", "", hasUpdate = false))
        assertEquals("", formatHarnessVersionLine("", "", hasUpdate = false))

        assertEquals("OpenCode", harnessDisplayName(ProtocolConstants.HARNESS_OPENCODE, null))
        assertEquals("Antigravity", harnessDisplayName(ProtocolConstants.HARNESS_AGY, null))
        assertEquals("Droid", harnessDisplayName(ProtocolConstants.HARNESS_DROID, null))
        assertEquals("Codex", harnessDisplayName(ProtocolConstants.HARNESS_CODEX, null))
        assertEquals("Oh-My-Pi", harnessDisplayName(ProtocolConstants.HARNESS_OMP, null))
    }
}
