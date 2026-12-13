package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LiveActivityBridge
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.BranchRef
import io.github.xinghe98.skein.protocol.FileOverlap
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.SlashCommand
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.WorkspaceReadFileResult
import io.github.xinghe98.skein.protocol.WorkspaceTablePreview
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.security.TokenStore
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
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
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SharedStateCrashHardeningTest {

    @Test
    fun `RPCError argString and SkeinErrorLocalizer tolerate JsonObject JsonArray and JsonNull args`() {
        val rpcError = RPCError(
            code = -32001,
            errorCode = ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
            message = "fingerprint mismatch",
            args = mapOf(
                "host" to buildJsonObject { put("id", JsonPrimitive("host-1")) },
                "expected" to buildJsonArray { add(JsonPrimitive("sha256:aaa")) },
                "actual" to JsonNull,
                "status" to JsonPrimitive("idle"),
            ),
        )

        assertEquals("", rpcError.argString("host"))
        assertEquals("", rpcError.argString("expected"))
        assertEquals("", rpcError.argString("actual"))
        assertEquals("", rpcError.argString("missing"))
        assertEquals("idle", rpcError.argString("status"))

        val spec = SkeinErrorLocalizer.fromRpcError(rpcError)
        assertTrue(spec.resolve("en-US").isNotBlank())
        assertTrue(spec.resolve("zh-CN").isNotBlank())

        val decoded = ProtocolJson.decodeFromString<RPCError>(
            """
            {
              "code": -32005,
              "error_code": "ERR_PEER_TARGET_NOT_WORKING",
              "message": "target idle",
              "args": {
                "status": {"nested": "idle"},
                "extra_list": [1, 2, 3],
                "nullable": null
              }
            }
            """.trimIndent(),
        )
        assertEquals("", decoded.argString("status"))
        assertEquals("", decoded.argString("extra_list"))
        assertEquals("", decoded.argString("nullable"))
        assertTrue(SkeinErrorLocalizer.fromRpcError(decoded).resolve("en-US").contains("?"))
    }

    @Test
    fun `StateSnapshot and table DTOs deserialize Go null slices and null map entries cleanly`() {
        val rawJson = """
            {
              "hosts": [],
              "projects": [{"id": "p1", "name": "skein"}],
              "worktrees": {"p1": null},
              "sessions": {
                "s-null": null,
                "s1": {"id": "s1", "project_id": "p1", "title": "Active"}
              },
              "timelines": {
                "s-null": null,
                "s1": {
                  "session_id": "s1",
                  "turns": {"t-null": null}
                }
              },
              "diffs": {"wt-null": null},
              "plans": {
                "s1": null,
                "s2": [{"id": "step-1", "title": "Verify", "status": "done"}, null]
              },
              "approvals": {"s1": null},
              "branches": {"p1": null},
              "worktree_files": {
                "wt1": null,
                "wt2": ["README.md", null]
              },
              "session_commands": {"s1": null},
              "peer_overlaps": {"p1": null},
              "peer_presences": {"s1": null},
              "peer_policies": {"p1": null}
            }
        """.trimIndent()

        val snap = ProtocolJson.decodeFromString<StateSnapshot>(rawJson)
        assertEquals(emptyList<WorktreeInfo>(), snap.worktrees["p1"])
        assertEquals(emptyList<PlanStep>(), snap.plans["s1"])
        assertEquals(listOf(PlanStep(id = "step-1", title = "Verify", status = "done")), snap.plans["s2"])
        assertEquals(emptyList<ApprovalRequest>(), snap.approvals["s1"])
        assertEquals(emptyList<BranchRef>(), snap.branches["p1"])
        assertEquals(emptyList<String>(), snap.worktreeFiles["wt1"])
        assertEquals(listOf("README.md"), snap.worktreeFiles["wt2"])
        assertEquals(emptyList<SlashCommand>(), snap.sessionCommands["s1"])
        assertEquals(emptyList<FileOverlap>(), snap.peerOverlaps["p1"])
        assertFalse("s-null" in snap.sessions)
        assertEquals("Active", snap.sessions["s1"]?.title)
        assertFalse("s-null" in snap.timelines)
        assertFalse("t-null" in snap.timelines.getValue("s1").turns)
        assertFalse("wt-null" in snap.diffs)
        assertFalse("s1" in snap.peerPresences)
        assertFalse("p1" in snap.peerPolicies)

        val encoded = ProtocolJson.encodeToString(snap)
        val roundTrip = ProtocolJson.decodeFromString<StateSnapshot>(encoded)
        assertEquals(snap.plans, roundTrip.plans)
        assertEquals(snap.branches, roundTrip.branches)
        assertEquals(snap.worktrees, roundTrip.worktrees)

        val tablePreview = ProtocolJson.decodeFromString<WorkspaceTablePreview>(
            """{"path":"sheet.xlsx","headers":["A","B"],"rows":[["v1",null],null]}""",
        )
        assertEquals(listOf(listOf("v1", ""), emptyList()), tablePreview.rows)

        val mdTable = ProtocolJson.decodeFromString<MarkdownTableDto>(
            """{"index":0,"headers":["C1"],"rows":[null,["ok"]]}""",
        )
        assertEquals(listOf(emptyList(), listOf("ok")), mdTable.rows)
    }

    @Test
    fun `LocalProtocolRules replaceHtmlBreaks and stripMarkdownToPlainText preserve UTF-16 expansion strings`() {
        val tricky = "İstanbul 10 kΩ <BR/> 300 K GROẞ"
        assertEquals(
            "İstanbul 10 kΩ \n 300 K GROẞ",
            LocalProtocolRules.replaceHtmlBreaks(tricky, "\n"),
        )
        assertEquals(
            "İstanbul \n",
            LocalProtocolRules.replaceHtmlBreaks("İstanbul <BR/>", "\n"),
        )
        assertEquals(
            "İstanbul <brand> 300 K\nGROẞ",
            LocalProtocolRules.replaceHtmlBreaks("İstanbul <brand> 300 K<br / >GROẞ", "\n"),
        )

        val markdownTable = """
            | Location | Measurement |
            | --- | --- |
            | İstanbul | İstanbul 10 kΩ <BR/> 300 K GROẞ |
        """.trimIndent()
        val plain = LocalProtocolRules.stripMarkdownToPlainText(markdownTable)
        assertTrue(plain.contains("İstanbul 10 kΩ"))
        assertTrue(plain.contains("300 K GROẞ"))
    }

    @Test
    fun `LocalProtocolRules parseUnifiedPatch and IsoTimeParser formatOneDecimal survive numeric extremes`() {
        val hugeHunkPatch = """
            diff --git a/main.kt b/main.kt
            --- a/main.kt
            +++ b/main.kt
            @@ -99999999999,1 +1,1 @@
            -old
            +new
        """.trimIndent()

        val parsed = LocalProtocolRules.parseUnifiedPatch(hugeHunkPatch)
        assertEquals(1, parsed.size)
        val hunk = parsed.single().hunks.single()
        assertEquals(0, hunk.oldStart)
        assertEquals(1, hunk.oldLines)
        assertEquals(1, hunk.newStart)
        assertEquals(1, hunk.newLines)
        assertEquals(1, parsed.single().additions)
        assertEquals(1, parsed.single().deletions)

        assertEquals("0.0", IsoTimeParser.formatOneDecimal(Double.NaN))
        assertEquals("0.0", IsoTimeParser.formatOneDecimal(Double.POSITIVE_INFINITY))
        assertEquals("0.0", IsoTimeParser.formatOneDecimal(Double.NEGATIVE_INFINITY))
        assertEquals("0.0", IsoTimeParser.formatOneDecimal(-0.0))
        assertEquals("12.3", IsoTimeParser.formatOneDecimal(12.34))
        assertEquals("-3.8", IsoTimeParser.formatOneDecimal(-3.76))

        val extremeNeg = IsoTimeParser.formatOneDecimal(-1e18)
        assertTrue(extremeNeg.startsWith("-"))
        assertFalse(extremeNeg.startsWith("--"))
        assertFalse(extremeNeg.contains(".-"))

        val extremePos = IsoTimeParser.formatOneDecimal(1e18)
        assertFalse(extremePos.startsWith("-"))
        assertTrue(extremePos.endsWith(".0"))
    }

    @Test
    fun `SidebarGroupingFallback and LocalPresenterRules guarantee unique LazyColumn keys`() {
        val snap = StateSnapshot(
            projects = listOf(
                Project(id = "proj-dup", hostId = "h1", name = "Primary"),
                Project(id = "proj-dup", hostId = "h1", name = "Duplicate"),
                Project(id = "   ", hostId = "h1", name = "BlankId"),
            ),
            sessions = linkedMapOf(
                "k1" to Session(id = "s1", projectId = "proj-dup", hostId = "h1", harness = "", title = "A"),
                "k2" to Session(id = "s1", projectId = "proj-dup", hostId = "h1", harness = "", title = "A dup"),
                "k3" to Session(id = "s2", projectId = "proj-dup", hostId = "h1", harness = "unknown", title = "B"),
                "k4" to Session(id = "   ", projectId = "proj-dup", hostId = "h1", title = "Blank"),
                "k5" to Session(id = "s3", projectId = "", hostId = "", harness = "codex", title = "Orphan"),
            ),
        )

        for (mode in SessionGroupMode.entries) {
            val groups = SidebarGroupingFallback.groupSessions(
                snap = snap,
                mode = mode,
                sortOrder = SessionSortOrder.UPDATED,
            )
            val groupKeys = groups.map { it.key }
            assertEquals("Duplicate group keys in mode $mode: $groupKeys", groupKeys.toSet().size, groupKeys.size)
            for (g in groups) {
                assertEquals("Duplicate sessionIds in ${g.key}", g.sessionIds.toSet().size, g.sessionIds.size)
                assertEquals(g.sessionIds.size, g.totalCount)
                assertTrue(g.sessionIds.none { it.isBlank() })
            }
        }

        val projectGroups = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
        assertEquals(1, projectGroups.count { it.key == "project:proj-dup" })
        assertEquals(setOf("s1", "s2"), projectGroups.first { it.key == "project:proj-dup" }.sessionIds.toSet())

        val timeline = SessionTimeline(
            sessionId = "sess-1",
            messages = listOf(
                TimelineMessage(id = "m-dup", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "hi"),
                TimelineMessage(id = "m-dup", seq = 2L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "hi again"),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th-1", seq = 3L, turnId = "t1", content = "thinking", completed = false),
            ),
            peerMessages = listOf(
                PeerMessage(id = "pm-dup", body = "p1"),
                PeerMessage(id = "pm-dup", body = "p2"),
            ),
            optimistic = listOf(
                OptimisticMessage(clientMsgId = "opt-dup", text = "o1"),
                OptimisticMessage(clientMsgId = "opt-dup", text = "o2"),
            ),
        )
        val rendered = LocalPresenterRules.buildInterleavedTimeline(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        val renderKeys = rendered.map { it.key }
        assertTrue(renderKeys.all { it.isNotBlank() })
        assertEquals("Duplicate timeline render keys: $renderKeys", renderKeys.toSet().size, renderKeys.size)
    }

    @Test
    fun `SkeinAppViewModel and DemoPreviewBridgeClient survive throwing TokenStore LiveActivityBridge and callbacks`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()
            val upsertRes = demo.upsertMemoryJSON(
                hostId = "host-devbox",
                paramsJson = """{"project_id":"proj-skein","key":"k1","content":"v1","tags":["ok",{"bad":1},[2]]}""",
            )
            assertTrue(upsertRes.isSuccess)

            val throwingTokenStore = object : TokenStore {
                override fun saveHost(host: HostInfo, token: String): Unit =
                    throw IllegalStateException("Keystore saveHost failure")

                override fun saveToken(hostId: String, token: String): Unit =
                    throw IllegalStateException("Keystore saveToken failure")

                override fun updateHostSeq(hostId: String, lastSeq: Long): Unit =
                    throw IllegalStateException("Keystore updateHostSeq failure")

                override fun getToken(hostId: String): String? =
                    throw IllegalStateException("Keystore getToken failure")

                override fun getAllHosts(): List<StoredHostRecord> =
                    throw IllegalStateException("Keystore getAllHosts failure")

                override fun removeHost(hostId: String): Unit =
                    throw IllegalStateException("Keystore removeHost failure")
            }

            val throwingLiveActivity = object : LiveActivityBridge {
                override fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String): Unit =
                    throw IllegalStateException("LiveActivity sync failure")

                override fun end(): Unit =
                    throw IllegalStateException("LiveActivity end failure")

                override fun end(terminalSnapshot: LiveActivitySnapshotDto, themeId: String, locale: String): Unit =
                    throw IllegalStateException("LiveActivity terminal end failure")

                override fun setEnabled(enabled: Boolean): Unit =
                    throw IllegalStateException("LiveActivity setEnabled failure")

                override fun setAppInForeground(inForeground: Boolean): Unit =
                    throw IllegalStateException("LiveActivity setAppInForeground failure")
            }

            var nowMs = 1_796_270_000_000L
            val client = HardeningFakeClient()
            val rawScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
            try {
                val vm = SkeinAppViewModel(
                    tokenStore = throwingTokenStore,
                    preferences = InMemoryAppPreferences(),
                    liveClientFactory = { client },
                    nowMsProvider = { nowMs },
                    scope = rawScope,
                    liveActivityBridge = throwingLiveActivity,
                )

                val bundleJson = """
                    {
                      "schema_version": "v1",
                      "host_name": "resilient-box",
                      "wss_url": "wss://100.84.12.9:49280/ws",
                      "cert_fingerprint_sha256": "sha256:abc",
                      "one_time_code": "SKN-9482-7310",
                      "expires_at": "2026-12-03T04:00:00Z"
                    }
                """.trimIndent()

                vm.onQrPayloadScanned(bundleJson)
                assertNotNull(vm.uiState.value.pairingDraft.previewBundle)

                // Triggers registerAndConnectPairing -> saveHost (throws) + issuedTokens -> saveToken (throws)
                vm.submitPairingAndConnect()
                assertEquals(MainTab.HOSTS, vm.uiState.value.currentTab)

                // Advance seq & emit active running session -> triggers updateHostSeq (throws) + liveActivityBridge.sync (throws)
                nowMs += 6_000L
                val host = HostInfo(id = "host-resilient-box", name = "resilient-box", connected = true)
                val runningSess = Session(
                    id = "sess-run",
                    hostId = host.id,
                    title = "Running",
                    status = ProtocolConstants.SESSION_RUNNING,
                )
                client.emitSnapshot(
                    StateSnapshot(
                        hosts = listOf(HostState(host = host, phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 55L)),
                        sessions = mapOf(runningSess.id to runningSess),
                    ),
                )
                assertEquals(1, vm.uiState.value.sessions.size)

                // Theme, language, live-updates toggle, foreground/network signals, manual host add/remove, throwing callback
                vm.setTheme(SkeinThemeId.SKEIN_DARK)
                vm.setLanguage(AppLanguage.ZH_CN)
                vm.setLiveUpdatesEnabled(false)
                vm.setLiveUpdatesEnabled(true)
                vm.onNetworkAvailable()
                vm.onAppForeground()
                assertEquals(2, client.resumeCount)

                var downloadCallbackInvoked = false
                vm.downloadWorkspaceFile(
                    hostId = host.id,
                    projectId = "proj-1",
                    path = "notes.txt",
                ) { res ->
                    downloadCallbackInvoked = res.isSuccess
                    throw RuntimeException("UI callback failure must not crash vmScope")
                }
                assertTrue(downloadCallbackInvoked)

                vm.addHostManually(name = "manual", mode = "local", address = "http://127.0.0.1:49280", token = "tok")
                vm.disconnectHost(host.id)
                vm.removeHost(host.id)
                vm.close()
            } finally {
                rawScope.cancel()
            }
        }

    private class HardeningFakeClient : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState())
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        var resumeCount: Int = 0

        fun emitSnapshot(snapshot: StateSnapshot) {
            _state.update { it.copy(snapshot = snapshot) }
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit

        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> = runCatching {
            val bundle = ProtocolJson.decodeFromString<PairingBundle>(bundleJson)
            val host = HostInfo(
                id = "host-${bundle.hostName}",
                name = bundle.hostName,
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = bundle.wssUrl,
                connected = true,
            )
            _tokens.tryEmit(IssuedTokenEvent(host.id, "tok_secret"))
            _state.update { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(HostState(host = host, phase = ProtocolConstants.PHASE_LIVE, syncLocalSeq = 10L)),
                    ),
                )
            }
            host
        }

        override suspend fun addHostManually(host: HostInfo, token: String, initialSeq: Long): Result<HostInfo> =
            Result.success(host)

        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)

        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)

        override suspend fun resumeConnections(): Result<Unit> {
            resumeCount += 1
            return Result.success(Unit)
        }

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

        override suspend fun readWorkspaceFileChunk(
            hostId: String,
            projectId: String,
            worktreeId: String,
            filePath: String,
            offset: Long,
            maxBytes: Int,
        ): Result<WorkspaceReadFileResult> = Result.success(
            WorkspaceReadFileResult(
                path = filePath,
                name = "notes.txt",
                mimeType = "text/plain",
                sizeBytes = 2L,
                offset = 0L,
                bytesRead = 2,
                dataBase64 = "T0s=",
                eof = true,
            ),
        )

        override fun setLocale(localeTag: String) = Unit

        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> = runCatching {
            ProtocolJson.decodeFromString<PairingBundle>(rawJson)
        }

        override fun close() = Unit
    }
}
