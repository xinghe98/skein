package io.github.xinghe98.skein

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.TextFieldValue
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.MobileNotificationEvent
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.bridge.MutablePushTokenSource
import io.github.xinghe98.skein.bridge.NotificationBridge
import io.github.xinghe98.skein.bridge.PlatformPushTokens
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.bridge.applyPatchedSessionStateToSessions
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.PushDeviceRecordDto
import io.github.xinghe98.skein.protocol.PushPreferencesDto
import io.github.xinghe98.skein.protocol.PushStatusResultDto
import io.github.xinghe98.skein.protocol.RegisterPushDeviceParamsDto
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SettingsCategory
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.detectAutocompleteTrigger
import io.github.xinghe98.skein.ui.components.formatQueuedTurnPreview
import io.github.xinghe98.skein.ui.components.isLikelyPeerTurnPrompt
import io.github.xinghe98.skein.ui.components.parsePeerTurnPrompt
import io.github.xinghe98.skein.ui.components.rankRoleAutocompleteCandidates
import io.github.xinghe98.skein.ui.screens.applyAutocompleteSelectionToTextFieldState
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class IosParityContractTest {

    private data class ForegroundPolicyCall(
        val onlyWhenBackground: Boolean,
        val activeSessionId: String,
    )

    private class RecordingPolicyNotificationBridge : NotificationBridge {
        val foregroundPolicyCalls = mutableListOf<ForegroundPolicyCall>()

        override fun notify(event: MobileNotificationEvent) = Unit

        override fun updateForegroundPolicy(onlyWhenBackground: Boolean, activeSessionId: String) {
            foregroundPolicyCalls += ForegroundPolicyCall(
                onlyWhenBackground = onlyWhenBackground,
                activeSessionId = activeSessionId,
            )
        }
    }

    private class PushRecordingClient(
        initialSnapshot: StateSnapshot,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
        override val issuedTokens: Flow<IssuedTokenEvent> = MutableSharedFlow<IssuedTokenEvent>().asSharedFlow()
        override val securityAlerts: Flow<SecurityAlertEvent> = MutableSharedFlow<SecurityAlertEvent>().asSharedFlow()

        val registeredPushCalls = mutableListOf<Pair<String, RegisterPushDeviceParamsDto>>()

        override suspend fun registerPushDevice(
            hostId: String,
            params: RegisterPushDeviceParamsDto,
        ): Result<PushDeviceRecordDto> {
            registeredPushCalls += hostId to params
            return Result.success(
                PushDeviceRecordDto(
                    deviceId = params.deviceId,
                    platform = params.platform,
                    environment = params.environment,
                    topic = params.topic,
                    locale = params.locale,
                    prefs = params.prefs ?: PushPreferencesDto(),
                    hasAlertToken = params.token.isNotBlank(),
                    hasLiveActivityToken = params.liveActivityToken.isNotBlank() && params.liveActivityToken != "-",
                    hasLiveActivityStartToken = params.liveActivityStartToken.isNotBlank(),
                ),
            )
        }

        override suspend fun unregisterPushDevice(hostId: String, deviceId: String): Result<Unit> = Result.success(Unit)

        override suspend fun getPushStatus(hostId: String): Result<PushStatusResultDto> =
            Result.success(PushStatusResultDto(relayConnected = true, pushSupported = true))

        override suspend fun deleteSession(hostId: String, sessionId: String): Result<Unit> = Result.success(Unit)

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
    fun mutablePushTokenSourceClearLiveActivityTokenSetsFlagAndNonEmptyResetsIt() {
        val source = MutablePushTokenSource(
            initial = PlatformPushTokens(platform = ProtocolConstants.PUSH_PLATFORM_APNS),
        )
        assertEquals("", source.tokens.value.liveActivityToken)
        assertFalse(source.tokens.value.liveActivityTokenCleared)

        source.updateAlertToken(
            platform = ProtocolConstants.PUSH_PLATFORM_APNS,
            token = "apns-alert-hex",
            environment = ProtocolConstants.PUSH_ENV_SANDBOX,
            topic = "io.github.xinghe98.skein",
        )
        source.updateLiveActivityStartToken(
            token = "apns-start-hex",
            environment = ProtocolConstants.PUSH_ENV_SANDBOX,
            topic = "io.github.xinghe98.skein",
        )
        source.updateLiveActivityToken(
            token = "apns-la-hex-1",
            environment = ProtocolConstants.PUSH_ENV_SANDBOX,
            topic = "io.github.xinghe98.skein",
        )
        assertEquals("apns-la-hex-1", source.tokens.value.liveActivityToken)
        assertFalse(source.tokens.value.liveActivityTokenCleared)

        source.clearLiveActivityToken(
            environment = ProtocolConstants.PUSH_ENV_SANDBOX,
            topic = "io.github.xinghe98.skein",
        )
        assertEquals("", source.tokens.value.liveActivityToken)
        assertTrue(source.tokens.value.liveActivityTokenCleared)
        assertEquals("apns-alert-hex", source.tokens.value.alertToken)
        assertEquals("apns-start-hex", source.tokens.value.liveActivityStartToken)

        source.updateLiveActivityToken(
            token = "apns-la-hex-2",
            environment = ProtocolConstants.PUSH_ENV_SANDBOX,
            topic = "io.github.xinghe98.skein",
        )
        assertEquals("apns-la-hex-2", source.tokens.value.liveActivityToken)
        assertFalse(source.tokens.value.liveActivityTokenCleared)

        source.updateLiveActivityToken(
            token = "   ",
            environment = ProtocolConstants.PUSH_ENV_SANDBOX,
            topic = "io.github.xinghe98.skein",
        )
        assertEquals("", source.tokens.value.liveActivityToken)
        assertTrue(source.tokens.value.liveActivityTokenCleared)
    }

    @Test
    fun viewModelSendsDashSentinelOnlyWhenApnsLiveActivityTokenExplicitlyCleared() =
        runTest(UnconfinedTestDispatcher()) {
            val tokenSource = MutablePushTokenSource(
                initial = PlatformPushTokens(platform = ProtocolConstants.PUSH_PLATFORM_APNS),
            )
            val liveHost = HostState(
                host = HostInfo(id = "h1", name = "mac-studio", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val client = PushRecordingClient(StateSnapshot(hosts = listOf(liveHost)))
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                pushTokenSource = tokenSource,
                scope = this,
            )

            // Cold start with alert + push-to-start token (never cleared) -> liveActivityToken must be ""
            tokenSource.updateAlertToken(
                platform = ProtocolConstants.PUSH_PLATFORM_APNS,
                token = "apns-alert-1",
                environment = ProtocolConstants.PUSH_ENV_PRODUCTION,
                topic = "io.github.xinghe98.skein",
            )
            assertEquals(1, client.registeredPushCalls.size)
            assertEquals("", client.registeredPushCalls.last().second.liveActivityToken)

            // Live Activity starts -> concrete hex token registered
            tokenSource.updateLiveActivityToken(
                token = "la-hex-1",
                environment = ProtocolConstants.PUSH_ENV_PRODUCTION,
                topic = "io.github.xinghe98.skein",
            )
            assertEquals(2, client.registeredPushCalls.size)
            assertEquals("la-hex-1", client.registeredPushCalls.last().second.liveActivityToken)

            // Live Activity ends -> explicit "-" clear sentinel sent while preserving alert token
            tokenSource.clearLiveActivityToken(
                environment = ProtocolConstants.PUSH_ENV_PRODUCTION,
                topic = "io.github.xinghe98.skein",
            )
            assertEquals(3, client.registeredPushCalls.size)
            val clearedParams = client.registeredPushCalls.last().second
            assertEquals("-", clearedParams.liveActivityToken)
            assertEquals("apns-alert-1", clearedParams.token)

            // Next Live Activity starts -> replaces "-" sentinel with fresh token
            tokenSource.updateLiveActivityToken(
                token = "la-hex-2",
                environment = ProtocolConstants.PUSH_ENV_PRODUCTION,
                topic = "io.github.xinghe98.skein",
            )
            assertEquals(4, client.registeredPushCalls.size)
            assertEquals("la-hex-2", client.registeredPushCalls.last().second.liveActivityToken)

            vm.close()
        }

    @Test
    fun viewModelDoesNotSendDashSentinelForFcmPlatform() =
        runTest(UnconfinedTestDispatcher()) {
            val tokenSource = MutablePushTokenSource(
                initial = PlatformPushTokens(
                    platform = ProtocolConstants.PUSH_PLATFORM_FCM,
                    alertToken = "fcm-tok-1",
                    liveActivityTokenCleared = true,
                ),
            )
            val liveHost = HostState(
                host = HostInfo(id = "h1", name = "linux-dev", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val client = PushRecordingClient(StateSnapshot(hosts = listOf(liveHost)))
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                pushTokenSource = tokenSource,
                scope = this,
            )

            assertTrue(client.registeredPushCalls.isNotEmpty())
            assertEquals("", client.registeredPushCalls.last().second.liveActivityToken)

            vm.close()
        }

    @Test
    fun viewModelForwardsForegroundNotificationPolicyAcrossLifecycleAndNavigation() =
        runTest(UnconfinedTestDispatcher()) {
            val notifBridge = RecordingPolicyNotificationBridge()
            val liveHost = HostState(
                host = HostInfo(id = "h1", name = "mac-studio", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val sess1 = Session(id = "s-1", hostId = "h1", projectId = "p-1", title = "First")
            val sess2 = Session(id = "s-2", hostId = "h1", projectId = "p-1", title = "Second")
            val client = PushRecordingClient(
                StateSnapshot(
                    hosts = listOf(liveHost),
                    sessions = mapOf(sess1.id to sess1, sess2.id to sess2),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                notificationBridge = notifBridge,
                scope = this,
            )

            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = true, activeSessionId = ""),
                notifBridge.foregroundPolicyCalls.first(),
            )

            vm.openThread("s-1")
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = true, activeSessionId = "s-1"),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.setNotificationPrefs(MobileNotificationPrefs(onlyWhenBackground = false))
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = "s-1"),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.closeDetail()
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = ""),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.handleDeepLink("skein://session/s-2")
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = "s-2"),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.openApprovals()
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = ""),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.openThread("s-2")
            vm.openSettingsCategory(SettingsCategory.NOTIFICATIONS)
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = ""),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.openThread("s-2")
            vm.openArchivedSessions()
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = ""),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.openThread("s-2")
            vm.openPairing()
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = ""),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.openThread("s-2")
            vm.openUsage()
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = ""),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.openThread("s-2")
            vm.deleteSession("s-2")
            assertEquals(
                ForegroundPolicyCall(onlyWhenBackground = false, activeSessionId = ""),
                notifBridge.foregroundPolicyCalls.last(),
            )

            vm.close()
        }

    @Test
    fun applyPatchedSessionStateToSessionsWorksAcrossCommonTargets() {
        val existing = Session(
            id = "s-1",
            hostId = "host-1",
            projectId = "proj-1",
            title = "Refactor bridge",
            unread = true,
            muted = false,
            pinned = false,
        )
        val initialMap = mapOf(existing.id to existing)

        // Blank resolvedId returns the exact same map reference.
        assertSame(
            initialMap,
            applyPatchedSessionStateToSessions(
                currentSessions = initialMap,
                resolvedId = "  ",
                decodedSession = existing,
                unread = false,
                muted = null,
                pinned = null,
            ),
        )

        // Decoded session with blank hostId inherits hostId from existing session.
        val patchedFromDecoded = applyPatchedSessionStateToSessions(
            currentSessions = initialMap,
            resolvedId = "s-1",
            decodedSession = existing.copy(hostId = "", unread = false, pinned = true),
            unread = false,
            muted = null,
            pinned = true,
        )
        assertEquals("host-1", patchedFromDecoded["s-1"]?.hostId)
        assertEquals(false, patchedFromDecoded["s-1"]?.unread)
        assertEquals(true, patchedFromDecoded["s-1"]?.pinned)

        // Fallback patch when decoded session has blank id updates requested flags.
        val patchedFallback = applyPatchedSessionStateToSessions(
            currentSessions = initialMap,
            resolvedId = "s-1",
            decodedSession = Session(),
            unread = false,
            muted = true,
            pinned = true,
        )
        assertEquals(false, patchedFallback["s-1"]?.unread)
        assertEquals(true, patchedFallback["s-1"]?.muted)
        assertEquals(true, patchedFallback["s-1"]?.pinned)

        // Archived decoded session evicts the entry from active sessions.
        val afterArchive = applyPatchedSessionStateToSessions(
            currentSessions = initialMap,
            resolvedId = "s-1",
            decodedSession = existing.copy(archived = true),
            unread = null,
            muted = null,
            pinned = null,
        )
        assertNull(afterArchive["s-1"])
    }

    @Test
    fun liveActivityAuthorizationStringsExistInBothLocales() {
        assertEquals("Live Activities off", skeinString("en-US", SkeinStr.settings_live_updates_status_la_off))
        assertEquals("灵动岛 / 实时活动未开启", skeinString("zh-CN", SkeinStr.settings_live_updates_status_la_off))
        assertTrue(skeinString("en-US", SkeinStr.settings_live_updates_la_off_desc).contains("Dynamic Island"))
        assertTrue(skeinString("zh-CN", SkeinStr.settings_live_updates_la_off_desc).contains("灵动岛"))
        assertEquals("Open System Settings", skeinString("en-US", SkeinStr.settings_live_updates_open_ios_settings))
        assertEquals("前往系统设置", skeinString("zh-CN", SkeinStr.settings_live_updates_open_ios_settings))
    }

    @Test
    fun viewModelConsumesPrecomputedBridgeProjectionsWithoutMainThreadBridgeRoundTrips() =
        runTest(UnconfinedTestDispatcher()) {
            val liveHost = HostState(
                host = HostInfo(id = "h1", name = "mac-studio", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val sess = Session(id = "s-1", hostId = "h1", projectId = "p-1", title = "Smooth push")
            val precomputedLive = LiveActivitySnapshotDto(active = true, title = "Precomputed Island")
            val precomputedGroups = listOf(
                SidebarGroup(
                    key = "project:p-1",
                    label = "skein",
                    sessionIds = listOf("s-1"),
                ),
            )
            var syncLiveCalls = 0
            var syncGroupCalls = 0
            val preferredGroupings = mutableListOf<Pair<SessionGroupMode, SessionSortOrder>>()

            val bridgeStateFlow = MutableStateFlow(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(liveHost),
                        sessions = mapOf(sess.id to sess),
                    ),
                    liveActivitySnapshot = precomputedLive,
                    precomputedGroupedSessions = mapOf(
                        (SessionGroupMode.PROJECTS to SessionSortOrder.UPDATED) to precomputedGroups,
                    ),
                ),
            )

            val client = object : SkeinMobileClient {
                override val state: StateFlow<ClientBridgeState> = bridgeStateFlow.asStateFlow()
                override val issuedTokens: Flow<IssuedTokenEvent> = MutableSharedFlow<IssuedTokenEvent>().asSharedFlow()
                override val securityAlerts: Flow<SecurityAlertEvent> = MutableSharedFlow<SecurityAlertEvent>().asSharedFlow()

                override fun setPreferredSessionGrouping(
                    groupMode: SessionGroupMode,
                    sortOrder: SessionSortOrder,
                ) {
                    preferredGroupings += groupMode to sortOrder
                }

                override fun computeLiveActivityState(): LiveActivitySnapshotDto {
                    syncLiveCalls += 1
                    return super.computeLiveActivityState()
                }

                override fun groupedSessions(
                    groupMode: SessionGroupMode,
                    sortOrder: SessionSortOrder,
                    query: String,
                ): List<SidebarGroup> {
                    syncGroupCalls += 1
                    return super.groupedSessions(groupMode, sortOrder, query)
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

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            assertEquals(0, syncLiveCalls, "Expected zero main-thread computeLiveActivityState() calls when precomputed")
            assertEquals(0, syncGroupCalls, "Expected zero main-thread groupedSessions() calls when precomputed")
            assertEquals(precomputedLive, vm.uiState.value.liveActivitySnapshot)
            assertEquals(precomputedGroups, vm.uiState.value.groupedSessions)
            assertTrue(
                preferredGroupings.contains(SessionGroupMode.PROJECTS to SessionSortOrder.UPDATED),
                "Expected ViewModel to propagate initial grouping preference to client",
            )

            vm.setSortOrder(SessionSortOrder.CREATED)
            assertEquals(
                SessionGroupMode.PROJECTS to SessionSortOrder.CREATED,
                preferredGroupings.last(),
            )

            vm.close()
        }

    @Test
    fun subagentAndPeerWatchXmlParseAndQueuePreviewParity() {
        val subagentXml = """
            <skein_subagent_completed child_session_id="sess_9d16d" harness="agy" model="gemini-helium" status="end_turn">
            <note>Review child diff</note>
            <title>Mobile Streaming Jank Fix</title>
            <final_reply>Eliminated 50ms main-thread structural equality overhead.</final_reply>
            <changed_files>apps/mobile/shared/SkeinAppViewModel.kt (+2 more)</changed_files>
            </skein_subagent_completed>
        """.trimIndent()
        assertTrue(isLikelyPeerTurnPrompt(subagentXml))
        val parsedSub = parsePeerTurnPrompt(subagentXml, steered = true)
        assertTrue(parsedSub != null)
        assertEquals("sess_9d16d", parsedSub.fromSessionId)
        assertEquals("Mobile Streaming Jank Fix", parsedSub.fromTitle)
        assertEquals(ProtocolConstants.HARNESS_AGY, parsedSub.fromHarness)
        assertEquals(ProtocolConstants.PEER_MSG_HANDOFF, parsedSub.kind)
        assertTrue(parsedSub.steered)
        assertEquals(listOf("apps/mobile/shared/SkeinAppViewModel.kt"), parsedSub.artifacts)
        assertEquals(
            "[Antigravity] Mobile Streaming Jank Fix · Review child diff",
            formatQueuedTurnPreview(subagentXml),
        )

        val watchXml = """
            <skein_peer_watch_triggered watch_id="pwatch_aad75ba9" target="sess_9d16d" reason="idle">
            <final_reply>Streaming fix complete.</final_reply>
            </skein_peer_watch_triggered>
        """.trimIndent()
        assertTrue(isLikelyPeerTurnPrompt(watchXml))
        val parsedWatch = parsePeerTurnPrompt(watchXml)
        assertTrue(parsedWatch != null)
        assertEquals("pwatch_aad75ba9", parsedWatch.messageId)
        assertEquals("sess_9d16d", parsedWatch.fromSessionId)
        assertEquals(ProtocolConstants.PEER_MSG_HANDOFF, parsedWatch.kind)
        assertEquals("[sess_9d16d] Streaming fix complete.", formatQueuedTurnPreview(watchXml))

        assertEquals(
            "[overlap] File touched by sibling.",
            formatQueuedTurnPreview("[skein peer overlap] File touched by sibling."),
        )
        assertNull(parsePeerTurnPrompt("Why did <skein_subagent_completed> queue?"))
    }

    @Test
    fun iosRoleAutocompleteHandlesPinyinSixPerEmSpaceFullwidthAtAndSynchronousTextFieldStateReplacement() {
        val roles = listOf(
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_DEFAULT,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_OMP, model = "grok-4.7"),
            ),
            ResolvedModelRole(
                name = "design",
                builtin = false,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_OMP, model = "kimi-k3"),
                whenHint = "UI/UX design",
                ephemeral = true,
            ),
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_REVIEW,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_CODEX, model = "gpt-5.3-codex"),
                ephemeral = true,
            ),
        )

        val rawInput = "请联合 @de\u2006si\u2006gn角色"
        val caret = "请联合 @de\u2006si\u2006gn".length
        val trigger = detectAutocompleteTrigger(rawInput, caret, TextRange(5, caret))
        assertEquals(AutocompleteKind.FILES, trigger.kind)
        assertEquals("design", trigger.query)
        assertEquals(listOf("design"), rankRoleAutocompleteCandidates(roles, trigger.query).map { it.name })

        val state = TextFieldState(initialText = rawInput, initialSelection = TextRange(caret))
        val updated = applyAutocompleteSelectionToTextFieldState(
            textFieldState = state,
            fallbackValue = TextFieldValue(rawInput, TextRange(caret), TextRange(5, caret)),
            fallbackTrigger = trigger,
            replacement = "@design ",
        )
        assertTrue(updated != null)
        assertEquals("请联合 @design 角色", updated.text)
        assertEquals("请联合 @design 角色", state.text.toString())
        assertEquals(TextRange("请联合 @design ".length), state.selection)
        assertNull(state.composition)

        val fwRaw = "请联合＠re\u2006v"
        val fwTrigger = detectAutocompleteTrigger(fwRaw, fwRaw.length, TextRange(4, fwRaw.length))
        assertEquals(AutocompleteKind.FILES, fwTrigger.kind)
        assertEquals("rev", fwTrigger.query)
        assertEquals(listOf("review"), rankRoleAutocompleteCandidates(roles, fwTrigger.query).map { it.name })
    }
}
