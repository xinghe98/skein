package io.github.xinghe98.skein

import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.AppUpdateCheckResult
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SettingsCategory
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.SettingsNotificationSummaryState
import io.github.xinghe98.skein.ui.screens.buildRedactedDiagnosticsJson
import io.github.xinghe98.skein.ui.screens.computeSettingsNotificationSummary
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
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
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SettingsNavigationParityTest {

    private class FakeSettingsUpdateClient(
        initialState: ClientBridgeState,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 4)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 4)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val updateCheckHosts = mutableListOf<String>()

        override suspend fun checkAppUpdate(
            hostId: String,
            target: String,
            currentVersionCode: Long,
            currentVersionName: String,
        ): Result<AppUpdateCheckResult> {
            updateCheckHosts += hostId
            return Result.success(
                AppUpdateCheckResult(
                    hostId = hostId,
                    source = ProtocolConstants.UPDATE_SOURCE_DAEMON,
                    available = false,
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
            Result.success("msg-1")
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
            Result.success("msg-2")
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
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
    fun `SettingsCategory slugs are unique and round-trip case-insensitively`() {
        val slugs = SettingsCategory.entries.map { it.slug }
        assertEquals(10, slugs.size)
        assertEquals(slugs.size, slugs.toSet().size)
        assertEquals(SettingsCategory.MODEL_ROLES, SettingsCategory.fromSlug("roles"))
        assertEquals(SettingsCategory.HARNESSES, SettingsCategory.fromSlug("harnesses"))

        SettingsCategory.entries.forEach { category ->
            assertEquals(category, SettingsCategory.fromSlug(category.slug))
            assertEquals(category, SettingsCategory.fromSlug("  ${category.slug.uppercase()}  "))
        }
        assertNull(SettingsCategory.fromSlug(""))
        assertNull(SettingsCategory.fromSlug("unknown-category"))
    }

    @Test
    fun `two-level settings drill-down, back pop, and tab re-select work via ViewModel and UiActions`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(true) },
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )
            val actions = vm.toUiActions()

            // Start on Sessions tab and enter a draft session, then drill into Appearance
            actions.onStartDraftSession("host-demo", "proj-demo", "")
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)

            actions.onOpenSettingsCategory(SettingsCategory.APPEARANCE)
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.draftSession)
            assertEquals(
                DetailRoute.SettingsCategoryDetail(SettingsCategory.APPEARANCE),
                vm.uiState.value.detailRoute,
            )

            // Back pops Level-2 category detail back to Level-1 Settings root
            actions.onCloseDetail()
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)

            // Switching between categories (e.g. tablet split pane) updates detailRoute cleanly
            actions.onOpenSettingsCategory(SettingsCategory.NOTIFICATIONS)
            assertEquals(
                DetailRoute.SettingsCategoryDetail(SettingsCategory.NOTIFICATIONS),
                vm.uiState.value.detailRoute,
            )
            actions.onOpenSettingsCategory(SettingsCategory.PROJECTS)
            assertEquals(
                DetailRoute.SettingsCategoryDetail(SettingsCategory.PROJECTS),
                vm.uiState.value.detailRoute,
            )

            // Re-selecting Settings tab resets back to Level-1 Settings root
            actions.onSelectTab(MainTab.SETTINGS)
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)

            vm.close()
        }

    @Test
    fun `settings deep links route to root or specific Level-2 category with graceful fallback`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(true) },
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )

            SettingsCategory.entries.forEach { category ->
                vm.handleDeepLink("skein://settings/${category.slug}")
                assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
                assertEquals(
                    DetailRoute.SettingsCategoryDetail(category),
                    vm.uiState.value.detailRoute,
                )
            }

            // Root deep link clears Level-2 category back to Level-1 Settings index
            vm.handleDeepLink("skein://settings")
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)

            // Unknown category slug falls back cleanly to Level-1 Settings index
            vm.openSettingsCategory(SettingsCategory.HOSTS)
            vm.handleDeepLink("skein://settings/does-not-exist")
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)

            vm.close()
        }

    @Test
    fun `opening About category triggers quiet update check without manual up-to-date banner`() =
        runTest(UnconfinedTestDispatcher()) {
            val liveHost = HostState(
                host = HostInfo(id = "host-live-1", name = "workstation", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val client = FakeSettingsUpdateClient(
                ClientBridgeState(snapshot = StateSnapshot(hosts = listOf(liveHost))),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(false) },
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
            )
            runCurrent()
            client.updateCheckHosts.clear()

            vm.openSettingsCategory(SettingsCategory.ABOUT)
            runCurrent()

            assertEquals(DetailRoute.SettingsCategoryDetail(SettingsCategory.ABOUT), vm.uiState.value.detailRoute)
            assertTrue("Expected quiet update check on live host", client.updateCheckHosts.contains("host-live-1"))
            assertFalse("Quiet check should not flash manual upToDateFeedback", vm.uiState.value.appUpdate.upToDateFeedback)

            vm.close()
        }

    @Test
    fun `notification summary helper distinguishes ON, PARTIAL, and OFF states`() {
        val allOff = SkeinUiState(
            notificationPrefs = MobileNotificationPrefs(enabled = false),
            liveUpdatesEnabled = false,
            soundPrefs = NotificationSoundPrefs(enabled = false),
        )
        assertEquals(SettingsNotificationSummaryState.OFF, computeSettingsNotificationSummary(allOff))

        val soundOnly = allOff.copy(soundPrefs = NotificationSoundPrefs(enabled = true))
        assertEquals(SettingsNotificationSummaryState.PARTIAL, computeSettingsNotificationSummary(soundOnly))

        val liveOnly = allOff.copy(liveUpdatesEnabled = true)
        assertEquals(SettingsNotificationSummaryState.PARTIAL, computeSettingsNotificationSummary(liveOnly))

        val notifOn = allOff.copy(notificationPrefs = MobileNotificationPrefs(enabled = true))
        assertEquals(SettingsNotificationSummaryState.ON, computeSettingsNotificationSummary(notifOn))
    }

    @Test
    fun `all two-level settings category i18n keys resolve non-empty in en-US and zh-CN`() {
        val keys = listOf(
            SkeinStr.settings_category_notifications,
            SkeinStr.settings_category_hosts,
            SkeinStr.settings_category_troubleshooting,
            SkeinStr.settings_summary_on,
            SkeinStr.settings_summary_partial,
            SkeinStr.settings_summary_off,
            SkeinStr.settings_summary_demo_active,
            SkeinStr.settings_language_short_auto,
            SkeinStr.settings_language_short_en,
            SkeinStr.settings_language_short_zh,
            SkeinStr.settings_appearance_layout_section,
            SkeinStr.settings_general_defaults_section,
            SkeinStr.settings_troubleshooting_tools_section,
        )
        for (locale in listOf("en-US", "zh-CN")) {
            for (key in keys) {
                val value = SkeinStringCatalog.resolve(locale, key)
                assertTrue("Expected non-blank value for $key in $locale", value.isNotBlank())
                assertFalse("Expected resolved value (not raw key) for $key in $locale", value == key)
            }
        }
    }

    @Test
    fun `toggling demo mode inside Troubleshooting keeps user in Troubleshooting category`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(false) },
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )

            vm.openSettingsCategory(SettingsCategory.TROUBLESHOOTING)
            assertEquals(
                DetailRoute.SettingsCategoryDetail(SettingsCategory.TROUBLESHOOTING),
                vm.uiState.value.detailRoute,
            )

            vm.setDemoMode(true)
            assertTrue(vm.uiState.value.demoMode)
            assertEquals(
                DetailRoute.SettingsCategoryDetail(SettingsCategory.TROUBLESHOOTING),
                vm.uiState.value.detailRoute,
            )

            vm.setDemoMode(false)
            assertFalse(vm.uiState.value.demoMode)
            assertEquals(
                DetailRoute.SettingsCategoryDetail(SettingsCategory.TROUBLESHOOTING),
                vm.uiState.value.detailRoute,
            )

            vm.close()
        }

    @Test
    fun `starting draft session from Settings Projects switches to Sessions tab and preserves draft`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(true) },
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )
            runCurrent()
            val proj = vm.uiState.value.projects.first()

            vm.openSettingsCategory(SettingsCategory.PROJECTS)
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertEquals(DetailRoute.SettingsCategoryDetail(SettingsCategory.PROJECTS), vm.uiState.value.detailRoute)

            vm.startDraftSession(proj.hostId, proj.id, "")
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)
            assertEquals(proj.id, vm.uiState.value.draftSession?.projectId)
            assertEquals(proj.hostId, vm.uiState.value.draftSession?.hostId)

            vm.close()
        }

    @Test
    fun `opening Pairing from Settings Hosts restores Hosts category on back and preserves lastSettingsCategory`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(true) },
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )

            vm.openSettingsCategory(SettingsCategory.HOSTS)
            assertEquals(SettingsCategory.HOSTS, vm.uiState.value.lastSettingsCategory)

            vm.openPairing()
            assertEquals(DetailRoute.QrPairing, vm.uiState.value.detailRoute)
            assertEquals(SettingsCategory.HOSTS, vm.uiState.value.lastSettingsCategory)

            // First Back pops Pairing back into Hosts & Pairing Level-2 detail
            vm.closeDetail()
            assertEquals(
                DetailRoute.SettingsCategoryDetail(SettingsCategory.HOSTS),
                vm.uiState.value.detailRoute,
            )

            // Second Back pops Hosts & Pairing back to Level-1 Settings root
            vm.closeDetail()
            assertNull(vm.uiState.value.detailRoute)
            assertEquals(MainTab.SETTINGS, vm.uiState.value.currentTab)
            assertEquals(SettingsCategory.HOSTS, vm.uiState.value.lastSettingsCategory)

            vm.close()
        }

    @Test
    fun `redacted diagnostics json keeps expected keys and omits sensitive host secrets`() {
        val secretHost = HostState(
            host = HostInfo(
                id = "host-secret",
                name = "private-prod",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://secret-internal.corp:49280/ws",
                connected = true,
            ),
            activeMode = ProtocolConstants.TRANSPORT_WSS,
            phase = ProtocolConstants.PHASE_LIVE,
        )
        val raw = buildRedactedDiagnosticsJson(
            SkeinUiState(
                hosts = listOf(secretHost),
                schemaVersion = "v1",
            ),
        )
        val obj = Json.parseToJsonElement(raw).jsonObject
        assertTrue(obj.containsKey("app_version"))
        assertTrue(obj.containsKey("schema_version"))
        assertTrue(obj.containsKey("theme"))
        assertTrue(obj.containsKey("notifications_enabled"))
        assertTrue(obj.containsKey("hosts"))
        assertEquals(22, obj.size)
        assertFalse("Must redact host address", raw.contains("secret-internal.corp"))
        assertFalse("Must redact host name", raw.contains("private-prod"))
    }
}
