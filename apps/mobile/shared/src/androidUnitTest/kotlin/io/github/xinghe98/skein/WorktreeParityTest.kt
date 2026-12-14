package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.protocol.BranchRef
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.components.DRAFT_SYNTHETIC_WORKTREE_ID
import io.github.xinghe98.skein.ui.components.orderWhereWorktrees
import io.github.xinghe98.skein.ui.components.validateWorktreeBranchName
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class WorktreeParityTest {

    private class FakeWorktreeClient(
        initialSnapshot: StateSnapshot,
        initialWorktrees: List<WorktreeInfo>,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val worktreeStore = initialWorktrees.toMutableList()
        var moveGate: CompletableDeferred<Result<Session>>? = null
        var moveCallCount: Int = 0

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
            Result.success("cmsg-1")
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
            Result.success("cmsg-1")
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
            Result.success(Unit)
        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit

        override suspend fun listWorktrees(hostId: String, projectId: String): Result<List<WorktreeInfo>> =
            Result.success(worktreeStore.toList())

        override suspend fun listBranches(hostId: String, projectId: String): Result<List<BranchRef>> =
            Result.success(emptyList())

        override suspend fun moveSessionWorktree(
            hostId: String,
            sessionId: String,
            worktreeId: String,
            branch: String,
            baseBranch: String,
            createWorktree: Boolean,
        ): Result<Session> {
            moveCallCount += 1
            val gate = moveGate
            if (gate != null) {
                return gate.await()
            }
            val existing = _state.value.snapshot.sessions[sessionId]
                ?: return Result.failure(IllegalArgumentException("Unknown session"))
            return Result.success(existing.copy(worktreeId = worktreeId))
        }
    }

    @Test
    fun `validateWorktreeBranchName accepts valid names and rejects blank or invalid Git refs`() {
        // Valid names
        assertEquals("feat/login" to null, validateWorktreeBranchName("feat/login"))
        assertEquals("fix-123" to null, validateWorktreeBranchName("  fix-123  "))
        assertEquals("release/v1.2.3" to null, validateWorktreeBranchName("release/v1.2.3"))

        // Blank -> required error
        assertEquals("" to SkeinStr.where_create_required_err, validateWorktreeBranchName(""))
        assertEquals("" to SkeinStr.where_create_required_err, validateWorktreeBranchName("   "))

        // Invalid Git ref names -> invalid name error
        val invalidNames = listOf(
            "bad name",
            "a..b",
            "-flag",
            "/lead",
            "trail/",
            ".leading-dot",
            "trailing-dot.",
            "foo.lock",
            "foo.lock/bar",
            "a@{b}",
            "a//b",
            "a/.b",
            "a:b",
            "a?b",
            "a*b",
            "a[b",
            "a\\b",
            "a~1",
            "a^2",
            "@",
            "tab\tname",
        )
        invalidNames.forEach { bad ->
            assertEquals(
                "Expected '$bad' to be rejected as invalid",
                "" to SkeinStr.where_create_invalid_name_err,
                validateWorktreeBranchName(bad),
            )
        }
    }

    @Test
    fun `orderWhereWorktrees prepends synthetic current draft entry when creating custom draft worktree`() {
        val mainWt = WorktreeInfo(id = "wt-main", projectId = "proj-1", name = "main", branch = "main", isMain = true)
        val featWt = WorktreeInfo(id = "wt-feat", projectId = "proj-1", name = "feat", branch = "feat/other", isMain = false)

        val rows = orderWhereWorktrees(
            worktrees = listOf(featWt, mainWt),
            currentWorktreeId = "",
            isDraftCreateWorktree = true,
            sessionsInProject = emptyList(),
            draftWorktreeBranch = "feat/my-draft",
        )

        assertEquals(3, rows.size)
        val first = rows.first()
        assertEquals(DRAFT_SYNTHETIC_WORKTREE_ID, first.worktree.id)
        assertEquals("feat/my-draft", first.displayBranch)
        assertEquals("feat/my-draft", first.worktree.branch)
        assertTrue(first.isCurrent)
        assertFalse(first.worktree.isMain)
        assertTrue(rows.drop(1).none { it.isCurrent })
        assertEquals("wt-main", rows[1].worktree.id)
        assertEquals("wt-feat", rows[2].worktree.id)
    }

    @Test
    fun `moveSessionWorktree tracks in-flight progress, completion sequence, toasts, and inline errors`() =
        runTest(UnconfinedTestDispatcher()) {
            val mainWt = WorktreeInfo(id = "wt-main", projectId = "proj-1", name = "main", branch = "main", isMain = true)
            val existingWt = WorktreeInfo(id = "wt-existing", projectId = "proj-1", name = "fix-existing", branch = "fix/existing", isMain = false)
            val sess = Session(
                id = "sess-1",
                hostId = "host-1",
                projectId = "proj-1",
                worktreeId = "wt-main",
                title = "Thread 1",
            )
            val snapshot = StateSnapshot(
                hosts = listOf(
                    HostState(
                        host = HostInfo(id = "host-1", name = "devbox", connected = true),
                        phase = ProtocolConstants.PHASE_LIVE,
                    ),
                ),
                projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein", defaultBranch = "main")),
                worktrees = mapOf("proj-1" to listOf(mainWt, existingWt)),
                sessions = mapOf(sess.id to sess),
            )
            val client = FakeWorktreeClient(
                initialSnapshot = snapshot,
                initialWorktrees = listOf(mainWt, existingWt),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )
            val actions = vm.toUiActions()

            // 1. Create custom named worktree: observe suspended in-flight state
            val createGate = CompletableDeferred<Result<Session>>()
            client.moveGate = createGate
            actions.onMoveSessionWorktree("sess-1", "", "feat/new-wt", "main", true)

            val inFlightState = vm.uiState.value
            assertTrue(inFlightState.worktreeMoveInFlight)
            assertTrue(inFlightState.worktreeMoveCreating)
            assertEquals("feat/new-wt", inFlightState.worktreeMoveTargetBranch)
            assertNull(inFlightState.worktreeMoveError)
            assertEquals(0L, inFlightState.worktreeMoveCompletedSeq)

            // Guard prevents duplicate concurrent moves
            actions.onMoveSessionWorktree("sess-1", "wt-existing", "", "", false)
            assertEquals(1, client.moveCallCount)

            // Complete creation
            val createdWt = WorktreeInfo(id = "wt-new", projectId = "proj-1", name = "feat-new-wt", branch = "feat/new-wt", isMain = false)
            client.worktreeStore += createdWt
            createGate.complete(Result.success(sess.copy(worktreeId = "wt-new")))

            val afterCreate = vm.uiState.value
            assertFalse(afterCreate.worktreeMoveInFlight)
            assertFalse(afterCreate.worktreeMoveCreating)
            assertEquals("", afterCreate.worktreeMoveTargetBranch)
            assertNull(afterCreate.worktreeMoveError)
            assertEquals(1L, afterCreate.worktreeMoveCompletedSeq)
            assertEquals("wt-new", afterCreate.sessions.first { it.id == "sess-1" }.worktreeId)
            assertTrue(afterCreate.worktrees["proj-1"].orEmpty().any { it.id == "wt-new" })
            assertEquals(
                UiMessageSpec.StringKeySpec(SkeinStr.toast_worktree_created, listOf("feat/new-wt")),
                afterCreate.bannerMessage,
            )

            // 2. Switch to existing worktree: observe moving state and toast_worktree_moved
            val moveGate = CompletableDeferred<Result<Session>>()
            client.moveGate = moveGate
            actions.onMoveSessionWorktree("sess-1", "wt-existing", "", "", false)

            val movingState = vm.uiState.value
            assertTrue(movingState.worktreeMoveInFlight)
            assertFalse(movingState.worktreeMoveCreating)
            assertEquals("fix/existing", movingState.worktreeMoveTargetBranch)

            moveGate.complete(Result.success(sess.copy(worktreeId = "wt-existing")))

            val afterMove = vm.uiState.value
            assertFalse(afterMove.worktreeMoveInFlight)
            assertEquals(2L, afterMove.worktreeMoveCompletedSeq)
            assertEquals(
                UiMessageSpec.StringKeySpec(SkeinStr.toast_worktree_moved, listOf("fix/existing")),
                afterMove.bannerMessage,
            )

            // 3. Failure keeps sheet open (completedSeq unchanged) and exposes inline error
            val failGate = CompletableDeferred<Result<Session>>()
            client.moveGate = failGate
            actions.onMoveSessionWorktree("sess-1", "", "feat/conflict", "main", true)
            failGate.complete(Result.failure(RuntimeException("branch already exists")))

            val afterFail = vm.uiState.value
            assertFalse(afterFail.worktreeMoveInFlight)
            assertFalse(afterFail.worktreeMoveCreating)
            assertEquals("", afterFail.worktreeMoveTargetBranch)
            assertEquals(2L, afterFail.worktreeMoveCompletedSeq)
            assertNotNull(afterFail.worktreeMoveError)

            actions.onDismissWorktreeMoveError()
            assertNull(vm.uiState.value.worktreeMoveError)

            vm.close()
        }

    @Test
    fun `all 19 worktree custom naming and progress keys resolve in en-US and zh-CN`() {
        val keys = listOf(
            SkeinStr.where_create_title,
            SkeinStr.where_create_base_hint,
            SkeinStr.where_create_required_err,
            SkeinStr.where_create_invalid_name_err,
            SkeinStr.where_back,
            SkeinStr.worktree_new_branch_placeholder,
            SkeinStr.worktree_new_create_btn,
            SkeinStr.worktree_creating_btn,
            SkeinStr.worktree_moving_status,
            SkeinStr.worktree_moving_named_status,
            SkeinStr.worktree_creating_status,
            SkeinStr.worktree_creating_named_status,
            SkeinStr.worktree_chip_creating,
            SkeinStr.worktree_chip_creating_auto,
            SkeinStr.worktree_chip_moving,
            SkeinStr.toast_worktree_moved,
            SkeinStr.toast_worktree_created,
            SkeinStr.draft_creating_worktree_status,
            SkeinStr.draft_creating_named_worktree_status,
        )
        keys.forEach { key ->
            val en = SkeinStringCatalog.raw("en-US", key)
            val zh = SkeinStringCatalog.raw("zh-CN", key)
            assertTrue("Expected non-blank en-US for $key, got '$en'", en.isNotBlank() && en != key)
            assertTrue("Expected non-blank zh-CN for $key, got '$zh'", zh.isNotBlank() && zh != key)
        }
    }
}
