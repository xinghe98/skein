package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.matchesSessionFilter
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
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

@OptIn(ExperimentalCoroutinesApi::class)
class HydrationSyncParityTest {

    private class RecordingHydrationClient(
        initialState: ClientBridgeState,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val hydratedHosts = mutableListOf<String>()
        val hydratedTimelines = mutableListOf<Pair<String, String>>()
        var resumeConnectionsCalls = 0
        var hydrateSessionTimelineHandler: (suspend (String, String) -> Result<Unit>)? = null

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

        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit
    }

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    @Test
    fun `SessionTimeline deserializes timeline_incomplete true and defaults to false when omitted`() {
        val incompleteJson = """{"session_id":"sess-inc","timeline_incomplete":true,"messages":[]}"""
        val decodedIncomplete = ProtocolJson.decodeFromString<SessionTimeline>(incompleteJson)
        assertEquals("sess-inc", decodedIncomplete.sessionId)
        assertTrue(decodedIncomplete.timelineIncomplete)

        val omittedJson = """{"session_id":"sess-complete","messages":[]}"""
        val decodedOmitted = ProtocolJson.decodeFromString<SessionTimeline>(omittedJson)
        assertEquals("sess-complete", decodedOmitted.sessionId)
        assertFalse(decodedOmitted.timelineIncomplete)

        val explicitFalseJson = """{"session_id":"sess-false","timeline_incomplete":false}"""
        val decodedFalse = ProtocolJson.decodeFromString<SessionTimeline>(explicitFalseJson)
        assertFalse(decodedFalse.timelineIncomplete)
    }

    @Test
    fun `isSessionEffectivelyRunning matches Go Layer 1 timelineIncomplete and lastSeq rules`() {
        val idleSession = Session(
            id = "sess-1",
            hostId = "host-1",
            projectId = "proj-1",
            status = ProtocolConstants.SESSION_IDLE,
            lastSeq = 60146L,
        )
        val runningSession = idleSession.copy(
            id = "sess-run",
            status = ProtocolConstants.SESSION_RUNNING,
        )

        // 1. timelineIncomplete = true on idle session with streaming message -> false
        val incompleteStreamingMsgTl = SessionTimeline(
            sessionId = idleSession.id,
            timelineIncomplete = true,
            messages = listOf(
                TimelineMessage(
                    id = "m-stream",
                    seq = 60146L,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Partial...",
                    streaming = true,
                ),
            ),
        )
        assertFalse(isSessionEffectivelyRunning(idleSession, incompleteStreamingMsgTl))

        // 2. timelineIncomplete = true on idle session with uncompleted thought -> false
        val incompleteThoughtTl = SessionTimeline(
            sessionId = idleSession.id,
            timelineIncomplete = true,
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-1",
                    seq = 60146L,
                    content = "Partial thought...",
                    completed = false,
                ),
            ),
        )
        assertFalse(isSessionEffectivelyRunning(idleSession, incompleteThoughtTl))

        // 3. incomplete idle session with older partial thought (Page 1 cut off at seq = 54658) -> false
        val partialPageThoughtTl = SessionTimeline(
            sessionId = idleSession.id,
            timelineIncomplete = true,
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-stale",
                    seq = 54658L,
                    content = "Partial thought from truncated page 1",
                    completed = false,
                ),
            ),
        )
        assertFalse(isSessionEffectivelyRunning(idleSession, partialPageThoughtTl))

        // 4. complete idle session with active streaming message whose first delta seq < session.lastSeq
        // (e.g. a later turn.queued or diff.updated bumped lastSeq mid-stream) -> MUST stay true!
        val midStreamQueuedMsgTl = SessionTimeline(
            sessionId = idleSession.id,
            timelineIncomplete = false,
            messages = listOf(
                TimelineMessage(
                    id = "m-active",
                    seq = 60140L,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Actively streaming while queued follow-up arrived",
                    streaming = true,
                ),
            ),
        )
        assertTrue(isSessionEffectivelyRunning(idleSession, midStreamQueuedMsgTl))

        // 5. idle session (lastSeq = 60146) with fresh streaming message (seq >= lastSeq) -> true
        val freshStreamingMsgTl = SessionTimeline(
            sessionId = idleSession.id,
            timelineIncomplete = false,
            messages = listOf(
                TimelineMessage(
                    id = "m-fresh",
                    seq = 60146L,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Active stream",
                    streaming = true,
                ),
            ),
        )
        assertTrue(isSessionEffectivelyRunning(idleSession, freshStreamingMsgTl))

        // 6. idle session (lastSeq = 60146) with fresh uncompleted thought (seq > lastSeq) -> true
        val freshThoughtTl = SessionTimeline(
            sessionId = idleSession.id,
            timelineIncomplete = false,
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-fresh",
                    seq = 60147L,
                    content = "Active reasoning",
                    completed = false,
                ),
            ),
        )
        assertTrue(isSessionEffectivelyRunning(idleSession, freshThoughtTl))

        // 7. idle session with unsequenced (seq = 0) streaming message -> true
        val unsequencedMsgTl = SessionTimeline(
            sessionId = idleSession.id,
            timelineIncomplete = false,
            messages = listOf(
                TimelineMessage(
                    id = "m-unseq",
                    seq = 0L,
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Local stream",
                    streaming = true,
                ),
            ),
        )
        assertTrue(isSessionEffectivelyRunning(idleSession, unsequencedMsgTl))

        // 8. running session with timelineIncomplete = true -> STILL true (authoritative status)
        val incompleteRunningTl = SessionTimeline(
            sessionId = runningSession.id,
            timelineIncomplete = true,
        )
        assertTrue(isSessionEffectivelyRunning(runningSession, incompleteRunningTl))

        // 9. Verify SidebarGroupingFallback, LocalPresenterRules, and matchesSessionFilter all agree
        val snap = StateSnapshot(
            projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein")),
            sessions = mapOf(
                idleSession.id to idleSession,
                runningSession.id to runningSession,
            ),
            timelines = mapOf(
                idleSession.id to partialPageThoughtTl,
                runningSession.id to incompleteRunningTl,
            ),
        )
        val statusGroups = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.STATUS, SessionSortOrder.UPDATED)
        assertEquals(listOf("status:working", "status:settled"), statusGroups.map { it.key })
        assertEquals(listOf(runningSession.id), statusGroups[0].sessionIds)
        assertEquals(listOf(idleSession.id), statusGroups[1].sessionIds)

        val buckets = LocalPresenterRules.buildAttentionBuckets(snap)
        assertEquals(listOf(runningSession.id), buckets.working.map { it.sessionId })
        assertFalse(buckets.working.any { it.sessionId == idleSession.id })

        val liveActivity = LocalPresenterRules.computeLiveActivityState(snap)
        assertEquals(1, liveActivity.runningSessionCount)

        assertFalse(matchesSessionFilter(idleSession, SessionFilter.RUNNING, partialPageThoughtTl))
        assertTrue(matchesSessionFilter(idleSession, SessionFilter.IDLE, partialPageThoughtTl))
        assertFalse(matchesSessionFilter(idleSession, SessionFilter.RUNNING, incompleteStreamingMsgTl))
        assertTrue(matchesSessionFilter(runningSession, SessionFilter.RUNNING, incompleteRunningTl))
    }

    @Test
    fun `openThread on live host hydrates incomplete timeline even when 500 messages already exist and skips complete timeline`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(id = "host-1", name = "dev", mode = ProtocolConstants.TRANSPORT_RELAY, connected = true)
            val liveHost = HostState(host = host, activeMode = host.mode, phase = ProtocolConstants.PHASE_LIVE)
            val incompleteSess = Session(
                id = "sess-500-incomplete",
                hostId = host.id,
                projectId = "proj-1",
                title = "Long incomplete session",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val completeSess = Session(
                id = "sess-500-complete",
                hostId = host.id,
                projectId = "proj-1",
                title = "Long complete session",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val fiveHundredMessages = (1..500).map { i ->
                TimelineMessage(
                    id = "m-$i",
                    seq = i.toLong(),
                    turnId = "turn-${(i + 1) / 2}",
                    role = if (i % 2 == 1) ProtocolConstants.ROLE_USER else ProtocolConstants.ROLE_ASSISTANT,
                    content = "Message #$i",
                )
            }
            val client = RecordingHydrationClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(liveHost),
                        sessions = mapOf(
                            incompleteSess.id to incompleteSess,
                            completeSess.id to completeSess,
                        ),
                        timelines = mapOf(
                            incompleteSess.id to SessionTimeline(
                                sessionId = incompleteSess.id,
                                messages = fiveHundredMessages,
                                timelineIncomplete = true,
                            ),
                            completeSess.id to SessionTimeline(
                                sessionId = completeSess.id,
                                messages = fiveHundredMessages,
                                timelineIncomplete = false,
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

            // 1. Complete 500-message timeline -> zero hydration calls
            vm.openThread(completeSess.id)
            assertEquals(DetailRoute.ThreadTimeline(completeSess.id), vm.uiState.value.detailRoute)
            assertTrue(client.hydratedTimelines.isEmpty())
            assertTrue(client.hydratedHosts.isEmpty())

            // 2. Incomplete 500-message timeline (hasConversationHistory == true AND timelineIncomplete == true)
            //    MUST call targeted hydrateSessionTimeline(hostId, sessionId), NOT hydrateHostWorkspace!
            val gate = CompletableDeferred<Unit>()
            client.hydrateSessionTimelineHandler = { _, _ ->
                gate.await()
                Result.success(Unit)
            }
            vm.openThread(incompleteSess.id)
            assertEquals(DetailRoute.ThreadTimeline(incompleteSess.id), vm.uiState.value.detailRoute)
            assertEquals(listOf(host.id to incompleteSess.id), client.hydratedTimelines)
            assertTrue("openThread must use targeted hydrateSessionTimeline instead of full workspace hydration", client.hydratedHosts.isEmpty())

            // 3. Re-entering while first hydrateSessionTimeline is still in flight is deduplicated per-session.
            vm.openThread(incompleteSess.id)
            assertEquals(1, client.hydratedTimelines.size)

            // 4. Once first completes, if still incomplete, another openThread retries cleanly.
            gate.complete(Unit)
            client.hydrateSessionTimelineHandler = null
            vm.openThread(incompleteSess.id)
            assertEquals(2, client.hydratedTimelines.size)

            vm.close()
        }

    @Test
    fun `onAppForeground resumes connections and backfills open incomplete or missing thread timeline`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(id = "host-fg", name = "dev", mode = ProtocolConstants.TRANSPORT_RELAY, connected = true)
            val liveHost = HostState(host = host, activeMode = host.mode, phase = ProtocolConstants.PHASE_LIVE)
            val incompleteSess = Session(
                id = "sess-fg-incomplete",
                hostId = host.id,
                projectId = "proj-1",
                title = "Foreground incomplete",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val completeSess = Session(
                id = "sess-fg-complete",
                hostId = host.id,
                projectId = "proj-1",
                title = "Foreground complete",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val missingTlSess = Session(
                id = "sess-fg-missing",
                hostId = host.id,
                projectId = "proj-1",
                title = "Foreground missing",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val client = RecordingHydrationClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(liveHost),
                        sessions = mapOf(
                            incompleteSess.id to incompleteSess,
                            completeSess.id to completeSess,
                            missingTlSess.id to missingTlSess,
                        ),
                        timelines = mapOf(
                            incompleteSess.id to SessionTimeline(
                                sessionId = incompleteSess.id,
                                messages = listOf(TimelineMessage(id = "m-1", seq = 1L, content = "Hi")),
                                timelineIncomplete = true,
                            ),
                            completeSess.id to SessionTimeline(
                                sessionId = completeSess.id,
                                messages = listOf(TimelineMessage(id = "m-2", seq = 2L, content = "Done")),
                                timelineIncomplete = false,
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

            // Open incomplete thread (triggers initial backfill #1), then clear list and test onAppForeground().
            vm.openThread(incompleteSess.id)
            assertEquals(listOf(host.id to incompleteSess.id), client.hydratedTimelines)
            client.hydratedTimelines.clear()

            vm.onAppForeground()
            assertEquals(1, client.resumeConnectionsCalls)
            assertEquals(listOf(host.id to incompleteSess.id), client.hydratedTimelines)

            // Switch to missing-timeline session and verify onAppForeground() also hydrates it.
            vm.openThread(missingTlSess.id)
            client.hydratedTimelines.clear()
            vm.onAppForeground()
            assertEquals(2, client.resumeConnectionsCalls)
            assertEquals(listOf(host.id to missingTlSess.id), client.hydratedTimelines)

            // Switch to complete session: onAppForeground() calls resumeConnections() without redundant backfill.
            vm.openThread(completeSess.id)
            client.hydratedTimelines.clear()
            vm.onAppForeground()
            assertEquals(3, client.resumeConnectionsCalls)
            assertTrue(client.hydratedTimelines.isEmpty())

            vm.close()
        }

    @Test
    fun `boot or reconnect transition to live clears isAppConnecting and resumes incomplete open thread timeline without route switch`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostInfo(id = "host-boot-m", name = "dev", mode = ProtocolConstants.TRANSPORT_WSS, connected = false)
            val connectingHost = HostState(
                host = host,
                activeMode = host.mode,
                phase = ProtocolConstants.PHASE_CONNECTING_WSS,
            )
            val liveHost = HostState(
                host = host.copy(connected = true),
                activeMode = host.mode,
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val partialSess = Session(
                id = "sess-boot-open",
                hostId = host.id,
                projectId = "proj-boot-m",
                title = "Open Session During Boot",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val partialTl = SessionTimeline(
                sessionId = partialSess.id,
                messages = listOf(TimelineMessage(id = "m-p1", seq = 1L, content = "Page 1 partial")),
                timelineIncomplete = true,
            )
            val client = RecordingHydrationClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(connectingHost),
                        projects = listOf(Project(id = "proj-boot-m", hostId = host.id, name = "skein")),
                        sessions = mapOf(partialSess.id to partialSess),
                        timelines = mapOf(partialSess.id to partialTl),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.openThread(partialSess.id)
            assertTrue("expected isAppConnecting=true while host is connecting", vm.uiState.value.isAppConnecting)
            assertEquals(DetailRoute.ThreadTimeline(partialSess.id), vm.uiState.value.detailRoute)
            assertTrue("connecting host must not trigger premature timeline hydration", client.hydratedTimelines.isEmpty())

            // Host transitions to LIVE without leaving the open session route:
            // isAppConnecting must clear immediately and incomplete open timeline must resume backfill.
            client.updateState { prev ->
                prev.copy(
                    snapshot = prev.snapshot.copy(
                        hosts = listOf(liveHost),
                    ),
                )
            }

            assertFalse("expected isAppConnecting=false immediately once host reaches PHASE_LIVE", vm.uiState.value.isAppConnecting)
            assertEquals(DetailRoute.ThreadTimeline(partialSess.id), vm.uiState.value.detailRoute)
            assertEquals(listOf(host.id to partialSess.id), client.hydratedTimelines)

            vm.close()
        }

    @Test
    fun `GomobileSwiftBridge matches protocol mobile_contract_gen json 1 to 1 including hydration methods`() {
        val contractFile = locateRepoFile("protocol/mobile_contract_gen.json")
        val swiftFile = locateRepoFile("apps/mobile/iosApp/SkeinApp/GomobileSwiftBridge.swift")

        val contractRoot = Json.parseToJsonElement(contractFile.readText(Charsets.UTF_8)).jsonObject
        val contractMethods = contractRoot.getValue("bridge_methods").jsonArray
            .map { it.jsonObject.getValue("go_name").jsonPrimitive.content }
            .toSet()

        val swiftSrc = swiftFile.readText(Charsets.UTF_8)

        val requiredHydrationMethods = setOf(
            "HydrateHostWorkspace",
            "HydrateHostWorkspaceJSON",
            "HydrateSessionTimeline",
            "HydrateSessionTimelineJSON",
        )
        requiredHydrationMethods.forEach { method ->
            assertTrue("Expected $method in protocol/mobile_contract_gen.json", method in contractMethods)
            assertTrue(
                "Expected \"$method\" in GomobileSwiftBridge.supportedBridgeMethods",
                swiftSrc.contains("\"$method\""),
            )
            assertTrue(
                "Expected case \"$method\": in GomobileSwiftBridge.invoke",
                Regex("""case\s+"${Regex.escape(method)}"\s*:""").containsMatchIn(swiftSrc),
            )
        }

        val swiftCases = Regex("""case\s+"([A-Z][A-Za-z0-9_]*)"\s*:""")
            .findAll(swiftSrc)
            .map { it.groupValues[1] }
            .toSet()
        assertEquals(
            "GomobileSwiftBridge.swift case branches must match protocol/mobile_contract_gen.json 1:1",
            contractMethods,
            swiftCases,
        )
    }
}
