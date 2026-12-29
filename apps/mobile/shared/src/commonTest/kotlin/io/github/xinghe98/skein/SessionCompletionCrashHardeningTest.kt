package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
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
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class SessionCompletionCrashHardeningTest {

    @Test
    fun interleavedTimelinePeerSortingMaintainsStrictWeakOrderForTimSort() {
        // Construct > 32 peer messages mixing valid timestamps, missing timestamps, and
        // conflicting deliveredSeq values that previously broke TimSort transitivity on JVM.
        val peers = (0 until 64).map { idx ->
            val ts = when (idx % 3) {
                0 -> "" // missing timestamp
                1 -> "2026-06-01T12:${(idx % 60).toString().padStart(2, '0')}:00Z"
                else -> "2026-06-01T11:${((63 - idx) % 60).toString().padStart(2, '0')}:00Z"
            }
            PeerMessage(
                id = "pm-$idx",
                projectId = "proj-1",
                fromSessionId = "sess-a",
                toSessionId = "sess-b",
                kind = ProtocolConstants.PEER_MSG_INFO,
                body = "peer message $idx",
                createdAt = ts,
                deliveredSeq = if (idx % 4 == 0) 0L else (64 - idx).toLong(),
            )
        }

        val items = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = "sess-b",
                peerMessages = peers,
            ),
            sessionHarness = "agy",
            isSessionRunning = false,
        )
        val peerItems = items.filterIsInstance<TimelineDisplayItem.PeerMessageItem>()
        assertEquals(64, peerItems.size)
        // All timestamped peer messages must appear before untimestamped ones.
        val firstEmptyIdx = peerItems.indexOfFirst { it.peerMessage.createdAt.isBlank() }
        val lastTimestampedIdx = peerItems.indexOfLast { it.peerMessage.createdAt.isNotBlank() }
        assertTrue(lastTimestampedIdx < firstEmptyIdx, "timestamped peers must strictly precede untimestamped peers")
    }

    @Test
    fun folderWorkspaceDiffOrderingMaintainsStrictWeakOrderForTimSort() {
        val dummyClient = object : SkeinMobileClient {
            override val state: StateFlow<ClientBridgeState> = MutableStateFlow(ClientBridgeState()).asStateFlow()
            override val issuedTokens: Flow<IssuedTokenEvent> = MutableSharedFlow<IssuedTokenEvent>().asSharedFlow()
            override val securityAlerts: Flow<SecurityAlertEvent> = MutableSharedFlow<SecurityAlertEvent>().asSharedFlow()
            override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
            override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> = Result.failure(UnsupportedOperationException())
            override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
            override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
            override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
            override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
            override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> = Result.failure(UnsupportedOperationException())
            override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> = Result.success("")
            override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> = Result.success("")
            override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
            override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
            override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
            override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> = Result.success(Unit)
            override fun setLocale(localeTag: String) = Unit
            override fun parsePairingPreview(rawJson: String): Result<PairingBundle> = Result.failure(UnsupportedOperationException())
            override fun close() = Unit
        }

        val files = (0 until 64).map { idx ->
            DiffFileStat(
                path = "docs/file_${idx.toString().padStart(2, '0')}.docx",
                status = "M",
                binary = true,
                sizeBytes = ((idx * 7919) % 10000).toLong(),
                modifiedAt = if (idx % 3 == 0) {
                    ""
                } else {
                    "2026-06-01T12:${((63 - idx) % 60).toString().padStart(2, '0')}:00Z"
                },
            )
        }

        val ordered = dummyClient.orderDiffFilesForWorkspace(
            files = files,
            mode = ProtocolConstants.DIFF_ORDER_SMART,
            workspaceKind = ProtocolConstants.WORKSPACE_KIND_FOLDER,
        )
        assertEquals(64, ordered.size)
        val firstEmpty = ordered.indexOfFirst { it.stat.modifiedAt.isBlank() }
        val lastTimestamped = ordered.indexOfLast { it.stat.modifiedAt.isNotBlank() }
        assertTrue(lastTimestamped < firstEmpty, "files with valid modifiedAt must strictly precede files without it")
    }

    @Test
    fun markdownParserCapsDeepBlockquoteAndDetailsNestingWithoutStackOverflow() {
        val deepQuotes = "> ".repeat(200) + "deep leaf text"
        val quoteBlocks = MarkdownParser.parse(deepQuotes)
        assertTrue(quoteBlocks.isNotEmpty(), "expected parsed blocks for deeply nested blockquotes")

        val openDetails = "<details><summary>L</summary>\n".repeat(60)
        val closeDetails = "\n</details>".repeat(60)
        val detailsBlocks = MarkdownParser.parse(openDetails + "inner leaf" + closeDetails)
        assertTrue(detailsBlocks.isNotEmpty(), "expected parsed blocks for deeply nested details")
    }

    @Test
    fun parsePeerTurnTriggerDtoHandlesMalformedTagWithoutStringIndexOutOfBounds() {
        assertNull(LocalPresenterRules.parsePeerTurnTriggerDto("<skein_peer_message</skein_peer_message>", steered = false))
        assertNull(LocalPresenterRules.parsePeerTurnTriggerDto("<skein_peer_message attr=\"x\"</skein_peer_message>", steered = false))
    }

    @Test
    fun viewModelPreservesLazyLoadedDiffPatchAcrossCompactedSnapshots() =
        runTest(UnconfinedTestDispatcher()) {
            val fileStat = DiffFileStat(path = "main.go", status = "M", additions = 2000, deletions = 10)
            val compactedDiff = DiffUpdatedPayload(
                worktreeId = "wt-1",
                patch = "",
                files = listOf(fileStat),
                totalAdditions = 2000,
                totalDeletions = 10,
            )
            val fullDiff = compactedDiff.copy(patch = "@@ -1,1 +1,2 @@\n+hello\n")

            val snapFlow = MutableStateFlow(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(
                            HostState(
                                host = HostInfo(id = "h1", name = "mac", connected = true),
                                phase = ProtocolConstants.PHASE_LIVE,
                            ),
                        ),
                        sessions = mapOf(
                            "s1" to Session(
                                id = "s1",
                                hostId = "h1",
                                projectId = "p1",
                                worktreeId = "wt-1",
                                title = "T1",
                                status = ProtocolConstants.SESSION_IDLE,
                            ),
                        ),
                        diffs = mapOf("wt-1" to compactedDiff),
                    ),
                ),
            )
            val client = object : SkeinMobileClient {
                override val state: StateFlow<ClientBridgeState> = snapFlow.asStateFlow()
                override val issuedTokens: Flow<IssuedTokenEvent> = MutableSharedFlow<IssuedTokenEvent>().asSharedFlow()
                override val securityAlerts: Flow<SecurityAlertEvent> = MutableSharedFlow<SecurityAlertEvent>().asSharedFlow()
                override suspend fun diffWorktree(hostId: String, worktreeId: String): Result<DiffUpdatedPayload> =
                    Result.success(fullDiff)
                override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
                override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> = Result.failure(UnsupportedOperationException())
                override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
                override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> = Result.failure(UnsupportedOperationException())
                override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> = Result.success("")
                override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> = Result.success("")
                override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
                override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
                override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
                override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> = Result.success(Unit)
                override fun setLocale(localeTag: String) = Unit
                override fun parsePairingPreview(rawJson: String): Result<PairingBundle> = Result.failure(UnsupportedOperationException())
                override fun close() = Unit
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. User opens Diff tab -> refreshDiff hydrates full patch into uiState.
            vm.refreshDiff("h1", "wt-1")
            assertEquals(fullDiff.patch, vm.uiState.value.diffs["wt-1"]?.patch)

            // 2. Subsequent compacted snapshot with identical diff stats must preserve the loaded patch.
            snapFlow.value = snapFlow.value.copy(
                snapshot = snapFlow.value.snapshot.copy(
                    diffs = mapOf("wt-1" to compactedDiff.copy()),
                ),
            )
            assertEquals(fullDiff.patch, vm.uiState.value.diffs["wt-1"]?.patch)

            // 3. Once diff stats actually change, stale patch must be invalidated.
            val changedDiff = compactedDiff.copy(
                totalAdditions = 2005,
                files = listOf(fileStat.copy(additions = 2005)),
            )
            snapFlow.value = snapFlow.value.copy(
                snapshot = snapFlow.value.snapshot.copy(
                    diffs = mapOf("wt-1" to changedDiff),
                ),
            )
            val afterChange = vm.uiState.value.diffs["wt-1"]
            assertNotNull(afterChange)
            assertEquals("", afterChange.patch)
            assertEquals(2005, afterChange.totalAdditions)

            vm.close()
        }
}
