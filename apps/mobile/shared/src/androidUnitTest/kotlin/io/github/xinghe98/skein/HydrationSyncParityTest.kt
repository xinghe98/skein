package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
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
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.protocol.resolveActiveSubagentsForParent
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

    @Test
    fun `mergeOlderHydratedHistory preserves older turns activitySummary collab items and avoids resurrecting replaced current-turn items`() =
        runTest(UnconfinedTestDispatcher()) {
            val sid = "sess-merge-activity"
            val host = HostInfo(id = "host-1", name = "dev", mode = ProtocolConstants.TRANSPORT_RELAY, connected = true)
            val liveHost = HostState(host = host, activeMode = host.mode, phase = ProtocolConstants.PHASE_LIVE)
            val sess = Session(
                id = sid,
                hostId = host.id,
                projectId = "proj-1",
                title = "Subagent Merge Test",
                status = ProtocolConstants.SESSION_RUNNING,
            )

            val olderSubagentItem = ActivityItem(
                id = "sa-old-1",
                turnId = "turn-1",
                seq = 2L,
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                name = "invoke_subagent",
                title = "Architecture Auditor",
                status = "done",
                active = false,
                collab = SubagentCollab(
                    kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                    role = "Architecture Auditor",
                    displayName = "Architecture Auditor",
                    phase = ProtocolConstants.COLLAB_PHASE_REPORTED,
                    brief = "Audit layer 1 boundaries",
                    handoff = "All boundaries clean.",
                ),
            )
            val replacedCurrentTurnItem = ActivityItem(
                id = "tc-replaced-in-t2",
                turnId = "turn-2",
                seq = 12L,
                category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                name = "read_file",
                title = "Stale item removed in newer snapshot",
                status = "done",
            )
            val newerSubagentItem = ActivityItem(
                id = "sa-new-2",
                turnId = "turn-2",
                seq = 11L,
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                name = "invoke_subagent",
                title = "Live Mobile Worker",
                status = "done",
                active = false,
                collab = SubagentCollab(
                    kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                    role = "Live Mobile Worker",
                    displayName = "Live Mobile Worker",
                    phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                    summary = "Checking subagent cards",
                ),
            )

            // Previously hydrated full compacted timeline (turns 1 & 2, toolCalls stripped).
            val prevTl = SessionTimeline(
                sessionId = sid,
                timelineIncomplete = false,
                messages = listOf(
                    TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "Audit"),
                    TimelineMessage(id = "a1", seq = 3L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Audited"),
                    TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Fix mobile"),
                ),
                toolCalls = listOf(
                    ToolCallState(toolCallId = "sa-old-1", seq = 2L, turnId = "turn-1", name = "invoke_subagent", kind = "subagent", input = null, output = "", status = "done"),
                    ToolCallState(toolCallId = "sa-new-2", seq = 11L, turnId = "turn-2", name = "invoke_subagent", kind = "subagent", input = null, output = "", status = "done"),
                ),
                activitySummary = ActivitySummaryFallback.fromItems(
                    listOf(olderSubagentItem, newerSubagentItem, replacedCurrentTurnItem),
                ),
            )

            // Newer incomplete compacted snapshot containing only turn-2 (without turn-1 and without tc-replaced-in-t2).
            val snapTl = SessionTimeline(
                sessionId = sid,
                timelineIncomplete = true,
                messages = listOf(
                    TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Fix mobile"),
                ),
                toolCalls = listOf(
                    ToolCallState(toolCallId = "sa-new-2", seq = 11L, turnId = "turn-2", name = "invoke_subagent", kind = "subagent", input = null, output = "", status = "done"),
                ),
                activitySummary = ActivitySummaryFallback.fromItems(listOf(newerSubagentItem)),
            )

            // Direct unit check on mergeOlderHydratedHistory:
            val directMerged = SkeinAppViewModel.mergeOlderHydratedHistory(prevTl, snapTl)
            assertTrue("Expected non-null merged timeline", directMerged != null)
            val mergedSummary = directMerged!!.activitySummary!!
            assertEquals(listOf("sa-old-1", "sa-new-2"), mergedSummary.items.map { it.id })
            assertEquals(2, mergedSummary.subagentCount)
            assertEquals(2, mergedSummary.totalCount)
            assertEquals("Architecture Auditor", mergedSummary.items[0].collab?.displayName)
            assertEquals("All boundaries clean.", mergedSummary.items[0].collab?.handoff)
            assertEquals("Live Mobile Worker", mergedSummary.items[1].collab?.displayName)
            assertFalse(
                "Deleted/replaced item from current snapshot turn must not be resurrected",
                mergedSummary.items.any { it.id == "tc-replaced-in-t2" },
            )

            // End-to-end ViewModel check across exit (closeDetail) + snapshot update + re-entry (openThread):
            val client = RecordingHydrationClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(liveHost),
                        sessions = mapOf(sid to sess),
                        timelines = mapOf(sid to prevTl),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.openThread(sid)
            vm.closeDetail()
            client.updateState { cur ->
                cur.copy(snapshot = cur.snapshot.copy(timelines = mapOf(sid to snapTl)))
            }
            vm.openThread(sid)

            val reenteredTl = vm.uiState.value.timelines[sid]!!
            assertEquals(
                listOf("sa-old-1", "sa-new-2"),
                reenteredTl.activitySummary?.items?.map { it.id },
            )
            val activeSubs = resolveActiveSubagentsForParent(
                parentId = sid,
                sessions = vm.uiState.value.sessions,
                timelines = vm.uiState.value.timelines,
                approvals = vm.uiState.value.approvals,
                peerPresences = vm.uiState.value.peerPresences,
            )
            assertEquals(listOf("sa-new-2"), activeSubs.map { it.sourceItemId })
            assertEquals("Live Mobile Worker", activeSubs.single().title)

            vm.close()
        }

    @Test
    fun mergeOlderHydratedHistory_guardsFutureTurnsBoundaryTurnsNullPrevSummaryAndMultiHop() {
        val sid = "sess_merge_edges"
        val t1Item = ActivityItem(
            id = "sa-t1",
            seq = 2L,
            turnId = "turn-1",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            title = "Turn 1 Auditor",
            status = "done",
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                role = "Auditor",
                displayName = "Turn 1 Auditor",
                phase = ProtocolConstants.COLLAB_PHASE_REPORTED,
            ),
        )
        val t2Item = ActivityItem(
            id = "sa-t2",
            seq = 11L,
            turnId = "turn-2",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            title = "Turn 2 Builder",
            status = "done",
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                role = "Builder",
                displayName = "Turn 2 Builder",
                phase = ProtocolConstants.COLLAB_PHASE_REPORTED,
            ),
        )
        val t2ReplacedUnseq = ActivityItem(
            id = "tc-t2-replaced-unseq",
            seq = 0L,
            turnId = "turn-2",
            category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
            title = "Deleted stale item",
            status = "done",
        )
        val t3FutureItem = ActivityItem(
            id = "sa-t3-future",
            seq = 21L,
            turnId = "turn-3",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            title = "Orphaned Future Worker",
            status = "done",
        )

        // 1. Discarded future turn (seq >= minSnapSeq) must NOT be prepended before snapItems,
        //    and a deleted seq=0 item on a boundary-spanning turn must NOT be resurrected.
        val prevWithFutureAndBoundary = SessionTimeline(
            sessionId = sid,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "T1"),
                TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "T2"),
                TimelineMessage(id = "a2", seq = 15L, turnId = "turn-2", role = ProtocolConstants.ROLE_ASSISTANT, content = "T2 done"),
                TimelineMessage(id = "u3", seq = 20L, turnId = "turn-3", role = ProtocolConstants.ROLE_USER, content = "T3"),
            ),
            activitySummary = ActivitySummaryFallback.fromItems(listOf(t1Item, t2ReplacedUnseq, t2Item, t3FutureItem)),
        )
        val snapBoundaryOnlyT2 = SessionTimeline(
            sessionId = sid,
            timelineIncomplete = true,
            messages = listOf(
                TimelineMessage(id = "a2", seq = 15L, turnId = "turn-2", role = ProtocolConstants.ROLE_ASSISTANT, content = "T2 done"),
            ),
            activitySummary = ActivitySummaryFallback.fromItems(listOf(t2Item)),
        )
        val mergedBoundary = SkeinAppViewModel.mergeOlderHydratedHistory(prevWithFutureAndBoundary, snapBoundaryOnlyT2)
        assertTrue(mergedBoundary != null)
        assertEquals(
            listOf("sa-t1", "sa-t2"),
            mergedBoundary!!.activitySummary!!.items.map { it.id },
        )

        // 2. prevTl with null activitySummary + raw olderToolCalls merged with snapTl having
        //    non-empty activitySummary must synthesize and keep older tool activity.
        val prevWithoutSummary = SessionTimeline(
            sessionId = sid,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "T1"),
                TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "T2"),
            ),
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-legacy-t1",
                    seq = 2L,
                    turnId = "turn-1",
                    name = "bash",
                    kind = "execute",
                    input = ProtocolJson.parseToJsonElement("""{"command":"go test ./..."}"""),
                    status = "done",
                ),
            ),
            activitySummary = null,
        )
        val snapT2Summary = SessionTimeline(
            sessionId = sid,
            timelineIncomplete = true,
            messages = listOf(
                TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "T2"),
            ),
            activitySummary = ActivitySummaryFallback.fromItems(listOf(t2Item)),
        )
        val mergedFromNullPrev = SkeinAppViewModel.mergeOlderHydratedHistory(prevWithoutSummary, snapT2Summary)
        assertTrue(mergedFromNullPrev != null)
        assertEquals(
            listOf("tc-legacy-t1", "sa-t2"),
            mergedFromNullPrev!!.activitySummary!!.items.map { it.id },
        )

        // 3. Multi-hop consecutive incomplete snapshots preserve T1 -> T2 -> T3 without duplicates.
        val t3Item = ActivityItem(
            id = "sa-t3",
            seq = 21L,
            turnId = "turn-3",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            title = "Turn 3 Verifier",
            status = "done",
        )
        val hydratedT1T2 = SessionTimeline(
            sessionId = sid,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "T1"),
                TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "T2"),
            ),
            activitySummary = ActivitySummaryFallback.fromItems(listOf(t1Item, t2Item)),
        )
        val hop1 = SkeinAppViewModel.mergeOlderHydratedHistory(
            hydratedT1T2,
            SessionTimeline(
                sessionId = sid,
                timelineIncomplete = true,
                messages = listOf(
                    TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "T2"),
                ),
                activitySummary = ActivitySummaryFallback.fromItems(listOf(t2Item)),
            ),
        )!!
        val hop2 = SkeinAppViewModel.mergeOlderHydratedHistory(
            hop1,
            SessionTimeline(
                sessionId = sid,
                timelineIncomplete = true,
                messages = listOf(
                    TimelineMessage(id = "u2", seq = 10L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "T2"),
                    TimelineMessage(id = "u3", seq = 20L, turnId = "turn-3", role = ProtocolConstants.ROLE_USER, content = "T3"),
                ),
                activitySummary = ActivitySummaryFallback.fromItems(listOf(t2Item, t3Item)),
            ),
        )!!
        val hop3 = SkeinAppViewModel.mergeOlderHydratedHistory(
            hop2,
            SessionTimeline(
                sessionId = sid,
                timelineIncomplete = true,
                messages = listOf(
                    TimelineMessage(id = "u3", seq = 20L, turnId = "turn-3", role = ProtocolConstants.ROLE_USER, content = "T3"),
                ),
                activitySummary = ActivitySummaryFallback.fromItems(listOf(t3Item)),
            ),
        )!!
        assertEquals(
            listOf("sa-t1", "sa-t2", "sa-t3"),
            hop3.activitySummary!!.items.map { it.id },
        )
        assertEquals(3, hop3.activitySummary!!.totalCount)
    }
}
