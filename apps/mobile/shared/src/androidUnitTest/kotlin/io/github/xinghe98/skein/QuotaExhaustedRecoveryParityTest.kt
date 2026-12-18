package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.Capabilities
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineLivePhase
import io.github.xinghe98.skein.protocol.TimelineLiveStatusFallback
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.isQuotaExhaustedMessage
import io.github.xinghe98.skein.protocol.isQuotaExhaustedRpcError
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.theme.contrastRatio
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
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
class QuotaExhaustedRecoveryParityTest {

    private class RecoveryFakeClient(
        initialState: ClientBridgeState = ClientBridgeState(),
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        var setSessionHarnessHandler: (suspend (String, String, String, String, String) -> Result<Session>)? = null
        var setSessionModelHandler: (suspend (String, String, String, String) -> Result<Unit>)? = null

        fun updateState(block: (ClientBridgeState) -> ClientBridgeState) {
            _state.update(block)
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
            Result.success("cmsg-1")
        override suspend fun steerTurn(
            hostId: String,
            sessionId: String,
            turnId: String,
            instruction: String,
            clientMsgId: String,
        ): Result<String> = Result.success("cmsg-steer-1")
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

        override suspend fun setSessionHarnessWithEffort(
            hostId: String,
            sessionId: String,
            harness: String,
            model: String,
            reasoningEffort: String,
        ): Result<Session> {
            setSessionHarnessHandler?.let { return it(hostId, sessionId, harness, model, reasoningEffort) }
            val existing = _state.value.snapshot.sessions[sessionId]
            return Result.success(
                (existing ?: Session(id = sessionId, hostId = hostId)).copy(
                    harness = harness,
                    model = model,
                    reasoningEffort = reasoningEffort,
                    status = ProtocolConstants.SESSION_IDLE,
                ),
            )
        }

        override suspend fun setSessionModelWithEffort(
            hostId: String,
            sessionId: String,
            model: String,
            reasoningEffort: String,
        ): Result<Unit> {
            setSessionModelHandler?.let { return it(hostId, sessionId, model, reasoningEffort) }
            return Result.success(Unit)
        }

        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit
    }

    @Test
    fun `error localizer maps canonical ERR_QUOTA_EXHAUSTED and legacy ERR_INTERNAL model_usage_exhausted`() {
        val canonicalErr = RPCError(
            code = -32011,
            errorCode = ProtocolConstants.ERR_QUOTA_EXHAUSTED,
            message = "model_usage_exhausted",
        )
        assertTrue(isQuotaExhaustedRpcError(canonicalErr))
        assertEquals(
            UiMessageSpec.StringKeySpec(SkeinStr.err_quota_exhausted),
            SkeinErrorLocalizer.fromRpcError(canonicalErr),
        )

        val legacyErr = RPCError(
            code = -32603,
            errorCode = ProtocolConstants.ERR_INTERNAL,
            message = "ACP prompt failed: Internal error: Agent turn ended: model_usage_exhausted",
        )
        assertTrue(isQuotaExhaustedRpcError(legacyErr))
        assertEquals(
            UiMessageSpec.StringKeySpec(SkeinStr.err_quota_exhausted),
            SkeinErrorLocalizer.fromRpcError(legacyErr),
        )

        // All quota exhaustion needles mirror Go pkg/protocol/errors.go
        val needles = listOf(
            "model_usage_exhausted",
            "usage_exhausted",
            "quota_exhausted",
            "Quota Exceeded for project",
            "You exceeded your current quota",
            "insufficient_quota",
            "insufficient quota remaining",
            "Usage limit reached",
            "usage limit exceeded",
            "out of quota",
            "RESOURCE_EXHAUSTED",
            "Your credit balance is too low",
            "rate_limit_exceeded",
            "HTTP 429 Too Many Requests",
        )
        needles.forEach { sample ->
            assertTrue("Expected quota needle match for: $sample", isQuotaExhaustedMessage(sample))
            assertEquals(
                UiMessageSpec.StringKeySpec(SkeinStr.err_quota_exhausted),
                SkeinErrorLocalizer.fromThrowable(IllegalStateException(sample)),
            )
        }

        val unrelatedErr = RPCError(
            code = -32603,
            errorCode = ProtocolConstants.ERR_INTERNAL,
            message = "connection reset by peer",
        )
        assertFalse(isQuotaExhaustedRpcError(unrelatedErr))
        assertFalse(isQuotaExhaustedMessage("connection reset by peer"))
        assertEquals(
            UiMessageSpec.StringKeySpec(
                SkeinStr.err_generic,
                listOf(ProtocolConstants.ERR_INTERNAL, "connection reset by peer"),
            ),
            SkeinErrorLocalizer.fromRpcError(unrelatedErr),
        )

        // Bilingual quota recovery strings resolve cleanly in en-US and zh-CN
        listOf(
            SkeinStr.err_quota_exhausted,
            SkeinStr.session_error_quota_title,
            SkeinStr.session_error_switch_model_btn,
            SkeinStr.session_error_dismiss_btn,
        ).forEach { key ->
            val en = SkeinStringCatalog.resolve("en-US", key)
            val zh = SkeinStringCatalog.resolve("zh-CN", key)
            assertTrue("Missing en-US copy for $key", en.isNotBlank() && en != key)
            assertTrue("Missing zh-CN copy for $key", zh.isNotBlank() && zh != key)
        }

        // Action pill text contrast on colors.surface satisfies WCAG AA across all 6 built-in themes
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val ratio = contrastRatio(colors.text, colors.surface)
            assertTrue(
                "${themeId.name} switch-model pill contrast failed WCAG AA: $ratio < 4.5",
                ratio >= 4.5,
            )
        }
    }

    @Test
    fun `setSessionHarness after SESSION_ERROR clears lastError settles tools transitions to idle and does not resurrect on subsequent snapshots`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-1", name = "workstation", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
                harnesses = listOf(
                    HarnessInfo(
                        kind = ProtocolConstants.HARNESS_AGY,
                        displayName = "Antigravity",
                        available = true,
                        models = listOf(ModelInfo(id = "gemini-3-pro", displayName = "Gemini 3 Pro", default = true)),
                    ),
                    HarnessInfo(
                        kind = ProtocolConstants.HARNESS_CODEX,
                        displayName = "Codex",
                        available = true,
                        models = listOf(ModelInfo(id = "gpt-5.4", displayName = "GPT-5.4", default = true)),
                    ),
                ),
            )
            val quotaErr = SessionErrorPayload(
                error = RPCError(
                    code = -32011,
                    errorCode = ProtocolConstants.ERR_QUOTA_EXHAUSTED,
                    message = "model_usage_exhausted",
                ),
                recoverable = false,
            )
            val erroredSession = Session(
                id = "sess-quota-1",
                hostId = host.host.id,
                projectId = "proj-1",
                harness = ProtocolConstants.HARNESS_AGY,
                model = "gemini-3-pro",
                status = ProtocolConstants.SESSION_ERROR,
                unreadApprovals = 1,
                capabilities = Capabilities(supportsCancel = true, supportsModelSwitch = true),
            )
            val erroredTimeline = SessionTimeline(
                sessionId = erroredSession.id,
                messages = listOf(
                    TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Fix bug"),
                    TimelineMessage(id = "a1", seq = 2L, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Checking...", streaming = true),
                ),
                thoughts = listOf(
                    ThoughtBlock(thoughtId = "th1", seq = 2L, turnId = "t1", content = "Thinking", completed = false),
                ),
                toolCalls = listOf(
                    ToolCallState(toolCallId = "tc-ask", seq = 3L, turnId = "t1", kind = "tool", name = "ask_question", status = "running"),
                    ToolCallState(toolCallId = "tc-sub", seq = 4L, turnId = "t1", kind = "subagent", name = "invoke_subagent", status = "running"),
                ),
                activitySummary = ActivitySummary(
                    toolCount = 1,
                    subagentCount = 1,
                    totalCount = 2,
                    activeCount = 2,
                    items = listOf(
                        ActivityItem(
                            id = "tc-ask",
                            turnId = "t1",
                            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                            kind = "tool",
                            name = "ask_question",
                            title = "Run ask_question",
                            status = "running",
                            active = true,
                        ),
                        ActivityItem(
                            id = "tc-sub",
                            turnId = "t1",
                            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                            kind = "subagent",
                            name = "invoke_subagent",
                            title = "Background reviewer",
                            status = "running",
                            active = true,
                        ),
                    ),
                ),
                lastError = quotaErr,
            )

            val client = RecoveryFakeClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(host),
                        sessions = mapOf(erroredSession.id to erroredSession),
                        timelines = mapOf(erroredSession.id to erroredTimeline),
                    ),
                ),
            )
            // Even if a legacy daemon returns the old SESSION_ERROR status on setSessionHarness,
            // mobile must still reset local status to SESSION_IDLE.
            client.setSessionHarnessHandler = { _, sid, targetHarness, targetModel, effort ->
                Result.success(
                    erroredSession.copy(
                        id = sid,
                        harness = targetHarness,
                        model = targetModel,
                        reasoningEffort = effort,
                        status = ProtocolConstants.SESSION_ERROR,
                    ),
                )
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            assertEquals(ProtocolConstants.SESSION_ERROR, vm.uiState.value.findSession(erroredSession.id)?.status)
            assertNotNull(vm.uiState.value.timelines[erroredSession.id]?.lastError)

            vm.setSessionHarness(erroredSession.id, ProtocolConstants.HARNESS_CODEX, "gpt-5.4", "")

            val afterSwitchSession = vm.uiState.value.findSession(erroredSession.id)
            val afterSwitchTl = vm.uiState.value.timelines[erroredSession.id]
            assertNotNull(afterSwitchSession)
            assertNotNull(afterSwitchTl)
            assertEquals(ProtocolConstants.HARNESS_CODEX, afterSwitchSession!!.harness)
            assertEquals("gpt-5.4", afterSwitchSession.model)
            assertEquals(ProtocolConstants.SESSION_IDLE, afterSwitchSession.status)
            assertEquals(0, afterSwitchSession.unreadApprovals)
            assertNull(afterSwitchTl!!.lastError)
            assertFalse(isSessionEffectivelyRunning(afterSwitchSession, afterSwitchTl))
            // Non-subagent orphaned tool settled; subagent tool left untouched
            assertEquals("done", afterSwitchTl.toolCalls.first { it.toolCallId == "tc-ask" }.status)
            assertEquals("running", afterSwitchTl.toolCalls.first { it.toolCallId == "tc-sub" }.status)
            assertEquals(1, afterSwitchTl.activitySummary?.activeCount)
            assertFalse(afterSwitchTl.activitySummary!!.items.first { it.id == "tc-ask" }.active)
            assertTrue(afterSwitchTl.activitySummary!!.items.first { it.id == "tc-sub" }.active)

            // Snapshot 1: empty placeholder timeline with status=idle and lastError=null must NOT resurrect lastError
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(
                            erroredSession.id to afterSwitchSession.copy(status = ProtocolConstants.SESSION_IDLE),
                        ),
                        timelines = mapOf(
                            erroredSession.id to SessionTimeline(sessionId = erroredSession.id, lastError = null),
                        ),
                    ),
                )
            }
            assertNull(vm.uiState.value.timelines[erroredSession.id]?.lastError)

            // Snapshot 2: non-empty timeline with lastError=null must stay null
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(
                            erroredSession.id to afterSwitchSession.copy(status = ProtocolConstants.SESSION_IDLE),
                        ),
                        timelines = mapOf(
                            erroredSession.id to erroredTimeline.copy(lastError = null),
                        ),
                    ),
                )
            }
            assertNull(vm.uiState.value.timelines[erroredSession.id]?.lastError)

            // Also verify remote-side recovery: if cur had lastError while in SESSION_ERROR,
            // receiving an empty placeholder snapshot after daemon transitions session to IDLE
            // does NOT resurrect prevTl.lastError!
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(erroredSession.id to erroredSession),
                        timelines = mapOf(erroredSession.id to erroredTimeline),
                    ),
                )
            }
            assertNotNull(vm.uiState.value.timelines[erroredSession.id]?.lastError)

            // Transient empty placeholder while STILL in SESSION_ERROR preserves lastError
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(erroredSession.id to erroredSession),
                        timelines = mapOf(erroredSession.id to SessionTimeline(sessionId = erroredSession.id, lastError = null)),
                    ),
                )
            }
            assertNotNull(vm.uiState.value.timelines[erroredSession.id]?.lastError)

            // Empty placeholder once session transitions to IDLE clears lastError (no resurrection!)
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(erroredSession.id to erroredSession.copy(status = ProtocolConstants.SESSION_IDLE)),
                        timelines = mapOf(erroredSession.id to SessionTimeline(sessionId = erroredSession.id, lastError = null)),
                    ),
                )
            }
            assertNull(vm.uiState.value.timelines[erroredSession.id]?.lastError)
            vm.close()
        }

    @Test
    fun `setSessionModel submitComposerMessage and cancelActiveTurn clear session error cleanly`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-1", name = "dev", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val quotaErr = SessionErrorPayload(
                error = RPCError(
                    code = -32011,
                    errorCode = ProtocolConstants.ERR_QUOTA_EXHAUSTED,
                    message = "model_usage_exhausted",
                ),
            )
            val session = Session(
                id = "sess-model-rec",
                hostId = host.host.id,
                projectId = "proj-1",
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.4",
                status = ProtocolConstants.SESSION_ERROR,
                capabilities = Capabilities(supportsCancel = true, supportsModelSwitch = true),
            )
            val timeline = SessionTimeline(
                sessionId = session.id,
                messages = listOf(
                    TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Hello"),
                ),
                toolCalls = listOf(
                    ToolCallState(toolCallId = "tc-1", seq = 2L, turnId = "t1", kind = "tool", name = "ask_question", status = "running"),
                ),
                lastError = quotaErr,
            )
            val client = RecoveryFakeClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(host),
                        sessions = mapOf(session.id to session),
                        timelines = mapOf(session.id to timeline),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. setSessionModel recovers SESSION_ERROR -> SESSION_IDLE and settles tool + clears lastError
            vm.setSessionModel(session.id, "gpt-5.4-mini", "")
            assertEquals(ProtocolConstants.SESSION_IDLE, vm.uiState.value.findSession(session.id)?.status)
            assertNull(vm.uiState.value.timelines[session.id]?.lastError)
            assertEquals("done", vm.uiState.value.timelines[session.id]?.toolCalls?.single()?.status)

            // 2. submitComposerMessage clears pinned lastError
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(session.id to session.copy(lastSeq = 20L)),
                        timelines = mapOf(session.id to timeline),
                    ),
                )
            }
            assertNotNull(vm.uiState.value.timelines[session.id]?.lastError)
            vm.submitComposerMessage(session.id, "Retry on new prompt")
            assertNull(vm.uiState.value.timelines[session.id]?.lastError)

            // 3. cancelActiveTurn clears pinned lastError
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(session.id to session.copy(lastSeq = 21L)),
                        timelines = mapOf(session.id to timeline),
                    ),
                )
            }
            assertNotNull(vm.uiState.value.timelines[session.id]?.lastError)
            vm.cancelActiveTurn(session.id)
            assertNull(vm.uiState.value.timelines[session.id]?.lastError)
            vm.close()
        }

    @Test
    fun `dismissSessionError hides dismissed error across polling and still displays a distinct future error`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-1", name = "dev", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val quotaErr = SessionErrorPayload(
                error = RPCError(
                    code = -32011,
                    errorCode = ProtocolConstants.ERR_QUOTA_EXHAUSTED,
                    message = "model_usage_exhausted",
                ),
            )
            val distinctErr = SessionErrorPayload(
                error = RPCError(
                    code = -32603,
                    errorCode = ProtocolConstants.ERR_INTERNAL,
                    message = "upstream connection reset",
                ),
            )
            val session = Session(
                id = "sess-dismiss-1",
                hostId = host.host.id,
                projectId = "proj-1",
                harness = ProtocolConstants.HARNESS_AGY,
                status = ProtocolConstants.SESSION_ERROR,
            )
            val baseTimeline = SessionTimeline(
                sessionId = session.id,
                messages = listOf(
                    TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Do work"),
                ),
                lastError = quotaErr,
            )
            val client = RecoveryFakeClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(host),
                        sessions = mapOf(session.id to session),
                        timelines = mapOf(session.id to baseTimeline),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            assertEquals(quotaErr, vm.uiState.value.timelines[session.id]?.lastError)

            // User taps Dismiss on the error tray card
            actions.onDismissSessionError(session.id)
            assertNull(vm.uiState.value.timelines[session.id]?.lastError)

            // Subsequent polling snapshot with the EXACT same error must stay suppressed
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(session.id to session.copy(lastSeq = 10L)),
                        timelines = mapOf(session.id to baseTimeline.copy(lastError = quotaErr)),
                    ),
                )
            }
            assertNull(vm.uiState.value.timelines[session.id]?.lastError)

            // A distinct new error MUST appear
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(session.id to session.copy(lastSeq = 11L)),
                        timelines = mapOf(session.id to baseTimeline.copy(lastError = distinctErr)),
                    ),
                )
            }
            assertEquals(distinctErr, vm.uiState.value.timelines[session.id]?.lastError)

            // Dismissing the distinct error and then receiving a clean idle snapshot resets the dismissed key
            // so a future recurrence of the same error still surfaces.
            actions.onDismissSessionError(session.id)
            assertNull(vm.uiState.value.timelines[session.id]?.lastError)
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(session.id to session.copy(status = ProtocolConstants.SESSION_IDLE, lastSeq = 12L)),
                        timelines = mapOf(session.id to baseTimeline.copy(lastError = null)),
                    ),
                )
            }
            assertNull(vm.uiState.value.timelines[session.id]?.lastError)
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = mapOf(session.id to session.copy(status = ProtocolConstants.SESSION_ERROR, lastSeq = 13L)),
                        timelines = mapOf(session.id to baseTimeline.copy(lastError = distinctErr)),
                    ),
                )
            }
            assertEquals(distinctErr, vm.uiState.value.timelines[session.id]?.lastError)
            vm.close()
        }

    @Test
    fun `resolveFromTimeline never leaks orphaned ask_question tool call from Turn 1 onto Turn 2 or error and idle sessions`() {
        val runningSession = Session(
            id = "sess-turn-leak",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_RUNNING,
        )

        // Turn 1 had an orphaned running `ask_question` tool call; Turn 2 has started after harness switch.
        val tlTwoTurns = SessionTimeline(
            sessionId = runningSession.id,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "First question"),
                TimelineMessage(id = "a1", seq = 2L, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Asking...", streaming = false),
                TimelineMessage(id = "u2", seq = 5L, turnId = "t2", role = ProtocolConstants.ROLE_USER, content = "Continue with Codex"),
            ),
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-ask-1",
                    seq = 3L,
                    turnId = "t1",
                    kind = "tool",
                    name = "ask_question",
                    status = "running",
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th2", seq = 6L, turnId = "t2", content = "Analyzing on Codex...", completed = false),
            ),
        )

        val itemsWithTurn2Thinking = buildInterleavedTimelineItems(
            timeline = tlTwoTurns,
            sessionHarness = runningSession.harness,
            isSessionRunning = true,
        )
        val liveDuringTurn2Thinking = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession,
            timeline = tlTwoTurns,
            items = itemsWithTurn2Thinking,
        )
        assertTrue(liveDuringTurn2Thinking.active)
        assertEquals(TimelineLivePhase.THINKING, liveDuringTurn2Thinking.phase)
        assertEquals("", liveDuringTurn2Thinking.activityName)

        // Even before Turn 2 emits any thought or text (only UserTurnItem + synthetic placeholder),
        // live status must report WORKING and NEVER leak Turn 1's orphaned `ask_question`.
        val tlTurn2JustStarted = tlTwoTurns.copy(thoughts = emptyList())
        val itemsTurn2JustStarted = buildInterleavedTimelineItems(
            timeline = tlTurn2JustStarted,
            sessionHarness = runningSession.harness,
            isSessionRunning = true,
        )
        val liveTurn2Placeholder = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession,
            timeline = tlTurn2JustStarted,
            items = itemsTurn2JustStarted,
        )
        assertTrue(liveTurn2Placeholder.active)
        assertEquals(TimelineLivePhase.WORKING, liveTurn2Placeholder.phase)
        assertEquals("", liveTurn2Placeholder.activityName)

        // Direct block list where Turn 1 has orphaned ask_question and Turn 2 is a settled block:
        val directBlocks = listOf(
            TimelineDisplayItem.AssistantTurnBlock(
                key = "asst-t1",
                turnId = "t1",
                harness = ProtocolConstants.HARNESS_AGY,
                message = TimelineMessage(id = "a1", seq = 2L, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Old turn"),
                thoughts = emptyList(),
                toolCalls = listOf(
                    ToolCallState(toolCallId = "tc-ask-1", seq = 3L, turnId = "t1", kind = "tool", name = "ask_question", status = "running"),
                ),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                activitySummary = ActivitySummary(
                    toolCount = 1,
                    totalCount = 1,
                    activeCount = 1,
                    items = listOf(
                        ActivityItem(
                            id = "tc-ask-1",
                            turnId = "t1",
                            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                            kind = "tool",
                            name = "ask_question",
                            title = "Run ask_question",
                            status = "running",
                            active = true,
                        ),
                    ),
                ),
                isStreaming = false,
                isSyntheticPlaceholder = false,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
            ),
            TimelineDisplayItem.AssistantTurnBlock(
                key = "asst-t2",
                turnId = "t2",
                harness = ProtocolConstants.HARNESS_CODEX,
                message = TimelineMessage(id = "a2", seq = 6L, turnId = "t2", role = ProtocolConstants.ROLE_ASSISTANT, content = "New turn settled", streaming = false),
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                activitySummary = ActivitySummary(),
                isStreaming = false,
                isSyntheticPlaceholder = false,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
            ),
        )
        val settledLatestStatus = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession,
            timeline = null,
            items = directBlocks,
        )
        assertTrue(settledLatestStatus.active)
        assertEquals(TimelineLivePhase.WORKING, settledLatestStatus.phase)
        assertEquals("", settledLatestStatus.activityName)

        // While session is in SESSION_ERROR or SESSION_IDLE, orphaned ask_question must stay hidden
        val errorStatus = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession.copy(status = ProtocolConstants.SESSION_ERROR),
            timeline = tlTwoTurns,
            items = itemsWithTurn2Thinking,
        )
        assertFalse(errorStatus.active)

        val idleStatus = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession.copy(status = ProtocolConstants.SESSION_IDLE),
            timeline = tlTurn2JustStarted,
            items = itemsTurn2JustStarted,
        )
        assertFalse(idleStatus.active)
    }
}
