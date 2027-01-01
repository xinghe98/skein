package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LiveActivityBridge
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.PtyOutputEvent
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.cancel
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.CopyOnWriteArrayList

@OptIn(ExperimentalCoroutinesApi::class)
class ViewModelRaceAndPtyHardeningTest {

    private class RaceClient(
        initial: ClientBridgeState = ClientBridgeState(),
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initial)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _pty = MutableSharedFlow<PtyOutputEvent>(extraBufferCapacity = 16)
        override val ptyOutput: Flow<PtyOutputEvent> = _pty.asSharedFlow()

        val opened = CopyOnWriteArrayList<String>()
        val closed = CopyOnWriteArrayList<String>()
        val writes = CopyOnWriteArrayList<ByteArray>()
        val flagGates = mutableListOf<CompletableDeferred<Result<Session>>>()
        var openGate: CompletableDeferred<String>? = null
        var secondOpenGate: CompletableDeferred<String>? = null
        private var openOrdinal: Int = 0
        var createGate: CompletableDeferred<Result<Session>>? = null
        var nextDiff: DiffUpdatedPayload = DiffUpdatedPayload()
        var writeDelayForFirstByteMs: Long = 0L

        fun emit(next: ClientBridgeState) {
            _state.value = next
        }

        fun emitPty(event: PtyOutputEvent) {
            check(_pty.tryEmit(event))
        }

        override suspend fun openPty(
            hostId: String,
            worktreeId: String,
            cwd: String,
            cols: Int,
            rows: Int,
        ): Result<String> {
            val ordinal = ++openOrdinal
            val gate = when (ordinal) {
                1 -> openGate
                2 -> secondOpenGate
                else -> openGate
            }
            val ptyId = gate?.await() ?: "pty-direct"
            opened += ptyId
            return Result.success(ptyId)
        }

        override suspend fun closePty(ptyId: String): Result<Unit> {
            closed += ptyId
            return Result.success(Unit)
        }

        override suspend fun writePty(ptyId: String, data: ByteArray): Result<Unit> {
            if (data.firstOrNull()?.toInt() == 1 && writeDelayForFirstByteMs > 0L) {
                delay(writeDelayForFirstByteMs)
            }
            writes += data.copyOf()
            return Result.success(Unit)
        }

        override suspend fun setSessionState(
            hostId: String,
            sessionId: String,
            unread: Boolean?,
            muted: Boolean?,
            pinned: Boolean?,
        ): Result<Session> {
            val gate = CompletableDeferred<Result<Session>>()
            flagGates += gate
            return gate.await()
        }

        override suspend fun createSessionAdvanced(
            hostId: String,
            projectId: String,
            worktreeId: String,
            worktreeBranch: String,
            baseBranch: String,
            title: String,
            harness: String,
            model: String,
            reasoningEffort: String,
            accessMode: String,
            createWorktree: Boolean,
            locale: String,
        ): Result<Session> = createGate?.await() ?: Result.failure(IllegalStateException("no create gate"))

        override suspend fun diffWorktree(hostId: String, worktreeId: String): Result<DiffUpdatedPayload> =
            Result.success(nextDiff)

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()
        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())
        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun resumeConnections(): Result<Unit> = Result.success(Unit)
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

    private class CountingLiveActivityBridge : LiveActivityBridge {
        var syncCalls: Int = 0
        override fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String) {
            syncCalls += 1
        }

        override fun end() = Unit
    }

    @Test
    fun ptyWritesStayInCallOrderEvenWhenTheFirstWriteIsSlower() = runBlocking {
        val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher())
        val client = RaceClient()
        client.writeDelayForFirstByteMs = 40L
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            scope = scope,
        )
        vm.openPty(hostId = "h1")
        vm.writePtyBytes(byteArrayOf(1))
        vm.writePtyBytes(byteArrayOf(2))
        vm.writePtyBytes(byteArrayOf(3))
        withTimeout(3_000) {
            while (client.writes.size < 3) delay(10)
        }
        assertEquals(listOf(1, 2, 3), client.writes.map { it.single().toInt() })
        vm.close()
        scope.cancel()
    }

    @Test
    fun supersededOpenPtyClosesTheSlowResultAndManualCloseDropsALateOpen() = runTest(UnconfinedTestDispatcher()) {
        val first = CompletableDeferred<String>()
        val second = CompletableDeferred<String>()
        val client = RaceClient().also {
            it.openGate = first
            it.secondOpenGate = second
        }
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            scope = this,
        )
        vm.openPty(hostId = "h1")
        vm.openPty(hostId = "h1")
        second.complete("pty-new")
        runCurrent()
        assertEquals("pty-new", vm.uiState.value.activePty?.ptyId)
        first.complete("pty-old")
        runCurrent()
        assertEquals("pty-new", vm.uiState.value.activePty?.ptyId)
        assertTrue(client.closed.contains("pty-old"))

        val late = CompletableDeferred<String>()
        client.openGate = late
        client.secondOpenGate = null
        client.opened.clear()
        vm.openPty(hostId = "h1")
        vm.closePty()
        late.complete("pty-late")
        runCurrent()
        assertNull(vm.uiState.value.activePty)
        assertTrue(client.closed.contains("pty-late"))
        vm.close()
    }

    @Test
    fun ptyOutputIsForwardedWithoutReplacingUiState() = runBlocking {
        val scope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher())
        val client = RaceClient()
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            scope = scope,
        )
        val before = vm.uiState.value
        val payload = byteArrayOf(9, 8, 7)
        client.emitPty(PtyOutputEvent(ptyId = "pty-1", data = payload))
        withTimeout(3_000) {
            while (vm.ptyOutputEvents.replayCache.isEmpty()) delay(10)
        }
        val forwarded = vm.ptyOutputEvents.replayCache.last()
        assertTrue(payload.contentEquals(forwarded.data))
        assertSame(before, vm.uiState.value)
        vm.close()
        scope.cancel()
    }

    @Test
    fun staleUnreadSuccessDoesNotOverwriteTheLatestToggle() = runTest(UnconfinedTestDispatcher()) {
        val session = Session(id = "s1", hostId = "h1", title = "thread", unread = false)
        val client = RaceClient(
            ClientBridgeState(
                snapshot = StateSnapshot(sessions = mapOf(session.id to session)),
            ),
        )
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            scope = this,
        )
        vm.setSessionUnread(session.id, true)
        vm.setSessionUnread(session.id, false)
        assertEquals(2, client.flagGates.size)
        client.flagGates[0].complete(Result.success(session.copy(unread = true)))
        runCurrent()
        assertFalse(vm.uiState.value.findSession(session.id)?.unread == true)
        client.flagGates[1].complete(Result.success(session.copy(unread = false)))
        runCurrent()
        assertEquals(false, vm.uiState.value.findSession(session.id)?.unread)
        vm.close()
    }

    @Test
    fun failedDraftSubmitKeepsANewerComposerDraft() = runTest(UnconfinedTestDispatcher()) {
        val client = RaceClient(
            ClientBridgeState(
                snapshot = StateSnapshot(
                    hosts = listOf(
                        HostState(
                            host = HostInfo(id = "h1", name = "devbox", connected = true),
                            phase = ProtocolConstants.PHASE_LIVE,
                        ),
                    ),
                    projects = listOf(Project(id = "p1", hostId = "h1", name = "skein")),
                ),
            ),
        )
        client.createGate = CompletableDeferred()
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            scope = this,
        )
        vm.startDraftSession(hostId = "h1", projectId = "p1")
        vm.updateDraftSession { it.copy(prompt = "old prompt") }
        vm.submitDraftSession()
        vm.updateDraftSession { it.copy(prompt = "brand new prompt") }
        client.createGate?.complete(Result.failure(IllegalStateException("create failed")))
        runCurrent()
        assertEquals("brand new prompt", vm.uiState.value.draftSession?.prompt)
        assertTrue(vm.uiState.value.newSessionDrafts.values.any { it.prompt == "brand new prompt" })
        assertFalse(vm.uiState.value.newSessionDrafts.values.any { it.prompt == "old prompt" })
        vm.close()
    }

    @Test
    fun refreshDiffDropsOversizedPatchesAndKeepsSmallOnes() = runTest(UnconfinedTestDispatcher()) {
        val client = RaceClient()
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            scope = this,
        )
        val huge = "H".repeat(SkeinAppViewModel.MAX_RETAINED_DIFF_PATCH_BYTES + 128)
        client.nextDiff = DiffUpdatedPayload(
            worktreeId = "wt-1",
            patch = huge,
            files = listOf(DiffFileStat(path = "main.go", additions = 4)),
            totalAdditions = 4,
        )
        vm.refreshDiff("h1", "wt-1")
        val storedHuge = vm.uiState.value.diffs["wt-1"]
        assertEquals("", storedHuge?.patch)
        assertEquals(4, storedHuge?.totalAdditions)
        assertTrue(
            SkeinAppViewModel.utf8ByteLength(storedHuge?.patch.orEmpty()) <=
                SkeinAppViewModel.MAX_RETAINED_DIFF_PATCH_BYTES,
        )

        val small = "@@ -1 +1 @@\n+hello\n"
        client.nextDiff = DiffUpdatedPayload(
            worktreeId = "wt-1",
            patch = small,
            files = listOf(DiffFileStat(path = "main.go", additions = 1)),
            totalAdditions = 1,
        )
        vm.refreshDiff("h1", "wt-1")
        assertEquals(small, vm.uiState.value.diffs["wt-1"]?.patch)
        vm.close()
    }

    @Test
    fun identicalLiveActivitySnapshotsSyncOnlyOnce() = runTest(UnconfinedTestDispatcher()) {
        val bridge = CountingLiveActivityBridge()
        val session = Session(id = "s1", hostId = "h1", title = "thread")
        val base = StateSnapshot(sessions = mapOf(session.id to session))
        val client = RaceClient(ClientBridgeState(snapshot = base))
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(),
            liveClientFactory = { client },
            liveActivityBridge = bridge,
            scope = this,
        )
        val live = LiveActivitySnapshotDto(
            active = true,
            sessionId = session.id,
            title = "thread",
            status = ProtocolConstants.LIVE_STATUS_RUNNING,
        )
        val bridged = ClientBridgeState(snapshot = base, liveActivitySnapshot = live)
        client.emit(bridged)
        client.emit(bridged.copy())
        runCurrent()
        assertEquals(1, bridge.syncCalls)
        vm.close()
    }
}
