package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.bridge.buildDigestForSession
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.BranchRef
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ParsedDiffFile
import io.github.xinghe98.skein.protocol.ParsedDiffHunk
import io.github.xinghe98.skein.protocol.ParsedDiffLine
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionSourceContext
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.PeerTurnTrigger
import io.github.xinghe98.skein.ui.components.buildMentionAutocompletePlan
import io.github.xinghe98.skein.ui.components.formatPeerSenderTag
import io.github.xinghe98.skein.ui.components.formatPeerTriggerTag
import io.github.xinghe98.skein.ui.components.formatQueuedTurnPreview
import io.github.xinghe98.skein.ui.components.indexPeerRepliesByParentId
import io.github.xinghe98.skein.ui.components.rankSessionAutocompleteCandidates
import io.github.xinghe98.skein.ui.components.resolveCollabMetaTags
import io.github.xinghe98.skein.ui.components.resolvePeerCounterpart
import io.github.xinghe98.skein.ui.components.resolvePeerReplyContext
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.resolveSourceBranch
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class NonGitWorkspaceParityTest {

    private data class RecordedCreateSessionCall(
        val projectId: String,
        val worktreeId: String,
        val worktreeBranch: String,
        val baseBranch: String,
        val createWorktree: Boolean,
    )

    private class RecordingNonGitClient(
        initialState: ClientBridgeState,
        private val delegate: DemoPreviewBridgeClient = DemoPreviewBridgeClient(),
    ) : SkeinMobileClient by delegate {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        val diffWorktreeCalls = mutableListOf<Pair<String, String>>()
        val listBranchesCalls = mutableListOf<Pair<String, String>>()
        val createWorktreeCalls = mutableListOf<Pair<String, String>>()
        val removeWorktreeCalls = mutableListOf<Pair<String, String>>()
        val mergeWorktreeCalls = mutableListOf<Pair<String, String>>()
        val moveSessionWorktreeCalls = mutableListOf<Pair<String, String>>()
        val applyHunkCalls = mutableListOf<Pair<String, String>>()
        val revertHunkCalls = mutableListOf<Pair<String, String>>()
        val submitAnnotationsCalls = mutableListOf<Pair<String, String>>()
        val createSessionCalls = mutableListOf<RecordedCreateSessionCall>()

        override suspend fun diffWorktree(hostId: String, worktreeId: String): Result<DiffUpdatedPayload> {
            diffWorktreeCalls += hostId to worktreeId
            return Result.success(DiffUpdatedPayload(worktreeId = worktreeId))
        }

        override suspend fun listBranches(hostId: String, projectId: String): Result<List<BranchRef>> {
            listBranchesCalls += hostId to projectId
            return Result.success(emptyList())
        }

        override suspend fun createWorktree(
            hostId: String,
            projectId: String,
            branch: String,
            baseBranch: String,
        ): Result<WorktreeInfo> {
            createWorktreeCalls += hostId to projectId
            return Result.success(WorktreeInfo(id = "wt-new", projectId = projectId, branch = branch))
        }

        override suspend fun removeWorktree(
            hostId: String,
            projectId: String,
            worktreeId: String,
            force: Boolean,
        ): Result<Unit> {
            removeWorktreeCalls += hostId to worktreeId
            return Result.success(Unit)
        }

        override suspend fun mergeWorktreeJSON(
            hostId: String,
            projectId: String,
            worktreeId: String,
            sourceBranch: String,
            targetBranch: String,
            strategy: String,
            commitMessage: String,
        ): Result<String> {
            mergeWorktreeCalls += projectId to worktreeId
            return Result.success("""{"merged":true}""")
        }

        override suspend fun moveSessionWorktree(
            hostId: String,
            sessionId: String,
            worktreeId: String,
            branch: String,
            baseBranch: String,
            createWorktree: Boolean,
        ): Result<Session> {
            moveSessionWorktreeCalls += hostId to sessionId
            return Result.success(Session(id = sessionId, hostId = hostId, worktreeId = worktreeId))
        }

        override suspend fun applyHunk(hostId: String, worktreeId: String, patch: String): Result<Unit> {
            applyHunkCalls += hostId to worktreeId
            return Result.success(Unit)
        }

        override suspend fun revertHunk(hostId: String, worktreeId: String, patch: String): Result<Unit> {
            revertHunkCalls += hostId to worktreeId
            return Result.success(Unit)
        }

        override suspend fun submitAnnotationsJSON(hostId: String, paramsJson: String): Result<Unit> {
            submitAnnotationsCalls += hostId to paramsJson
            return Result.success(Unit)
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
        ): Result<Session> {
            createSessionCalls += RecordedCreateSessionCall(
                projectId = projectId,
                worktreeId = worktreeId,
                worktreeBranch = worktreeBranch,
                baseBranch = baseBranch,
                createWorktree = createWorktree,
            )
            return Result.success(
                Session(
                    id = "sess-created-${createSessionCalls.size}",
                    hostId = hostId,
                    projectId = projectId,
                    worktreeId = worktreeId,
                    title = title,
                    harness = harness.ifBlank { ProtocolConstants.HARNESS_OMP },
                    status = ProtocolConstants.SESSION_IDLE,
                ),
            )
        }
    }

    private fun buildFixtureSnapshot(): StateSnapshot {
        val folderProject = Project(
            id = "proj-folder",
            hostId = "host-1",
            name = "Finance Q1",
            rootPath = "/Users/demo/FinanceQ1",
            defaultBranch = "main",
            workspaceKind = ProtocolConstants.WORKSPACE_KIND_FOLDER,
        )
        val gitProject = Project(
            id = "proj-git",
            hostId = "host-1",
            name = "Core Repo",
            rootPath = "/Users/demo/core-repo",
            defaultBranch = "main",
            workspaceKind = ProtocolConstants.WORKSPACE_KIND_GIT,
        )
        val folderWt = WorktreeInfo(
            id = "wt-folder",
            projectId = folderProject.id,
            name = "main",
            path = folderProject.rootPath,
            branch = "main",
            isMain = true,
        )
        val gitWt = WorktreeInfo(
            id = "wt-git-feat",
            projectId = gitProject.id,
            name = "wt-sync",
            path = gitProject.rootPath,
            branch = "feat/sync-engine",
            baseBranch = "main",
            isMain = false,
        )
        val folderSession = Session(
            id = "sess-folder-1",
            hostId = "host-1",
            projectId = folderProject.id,
            worktreeId = folderWt.id,
            title = "Q1 Budget Review",
            harness = ProtocolConstants.HARNESS_OMP,
            status = ProtocolConstants.SESSION_IDLE,
            additions = 42,
            deletions = 7,
            sourceContext = SessionSourceContext(
                repoRoot = folderProject.rootPath,
                worktreePath = folderProject.rootPath,
                branch = "feat/leaked-folder-branch",
            ),
            updatedAt = "2027-01-02T10:00:00Z",
        )
        val gitSession = Session(
            id = "sess-git-1",
            hostId = "host-1",
            projectId = gitProject.id,
            worktreeId = gitWt.id,
            title = "Fix Sync Engine",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_IDLE,
            additions = 19,
            deletions = 5,
            sourceContext = SessionSourceContext(
                repoRoot = gitProject.rootPath,
                worktreePath = gitProject.rootPath,
                branch = "feat/sync-engine",
            ),
            updatedAt = "2027-01-02T10:05:00Z",
        )
        val folderDiff = DiffUpdatedPayload(
            worktreeId = folderWt.id,
            totalAdditions = 42,
            totalDeletions = 7,
            files = listOf(DiffFileStat(path = "budget.csv", status = "M", additions = 42, deletions = 7)),
            patch = "diff --git a/budget.csv b/budget.csv\n--- a/budget.csv\n+++ b/budget.csv\n@@ -1 +1 @@\n-old\n+new\n",
        )
        val gitDiff = DiffUpdatedPayload(
            worktreeId = gitWt.id,
            totalAdditions = 19,
            totalDeletions = 5,
            files = listOf(DiffFileStat(path = "sync.go", status = "M", additions = 19, deletions = 5)),
            patch = "diff --git a/sync.go b/sync.go\n--- a/sync.go\n+++ b/sync.go\n@@ -1 +1 @@\n-old\n+new\n",
        )
        val folderTimeline = SessionTimeline(
            sessionId = folderSession.id,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, role = ProtocolConstants.ROLE_USER, content = "Review Q1", streaming = false),
                TimelineMessage(id = "a1", seq = 2, role = ProtocolConstants.ROLE_ASSISTANT, content = "Done.", streaming = false),
            ),
        )
        val gitTimeline = SessionTimeline(
            sessionId = gitSession.id,
            messages = listOf(
                TimelineMessage(id = "gu1", seq = 1, role = ProtocolConstants.ROLE_USER, content = "Fix sync", streaming = false),
                TimelineMessage(id = "ga1", seq = 2, role = ProtocolConstants.ROLE_ASSISTANT, content = "Patched.", streaming = false),
            ),
        )
        return StateSnapshot(
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "host-1", name = "devbox", connected = true),
                    phase = ProtocolConstants.PHASE_LIVE,
                ),
            ),
            projects = listOf(folderProject, gitProject),
            worktrees = mapOf(
                folderProject.id to listOf(folderWt),
                gitProject.id to listOf(gitWt),
            ),
            sessions = mapOf(
                folderSession.id to folderSession,
                gitSession.id to gitSession,
            ),
            timelines = mapOf(
                folderSession.id to folderTimeline,
                gitSession.id to gitTimeline,
            ),
            diffs = mapOf(
                folderWt.id to folderDiff,
                folderSession.id to folderDiff,
                gitWt.id to gitDiff,
            ),
            peerPresences = mapOf(
                folderSession.id to PeerPresence(
                    sessionId = folderSession.id,
                    projectId = folderProject.id,
                    title = folderSession.title,
                    harness = ProtocolConstants.HARNESS_OMP,
                    branch = "feat/presence-leak",
                    status = ProtocolConstants.SESSION_IDLE,
                ),
            ),
        )
    }

    @Test
    fun uiStatePresenterRulesDigestsAndSidebarGroupingStripGitMetadataOnFolderWorkspaces() {
        val snap = buildFixtureSnapshot()
        val folderSession = snap.sessions.getValue("sess-folder-1")
        val gitSession = snap.sessions.getValue("sess-git-1")

        val uiState = SkeinUiState(
            hosts = snap.hosts,
            projects = snap.projects,
            worktrees = snap.worktrees,
            sessions = snap.sessions.values.toList(),
            timelines = snap.timelines,
            diffs = snap.diffs,
        )

        // 1. SkeinUiState workspace-kind predicates & diffForSession guard
        assertFalse(uiState.isGitProject("proj-folder"))
        assertFalse(uiState.isGitSession("sess-folder-1"))
        assertFalse(uiState.isGitWorktree("wt-folder"))
        assertNull(uiState.diffForSession("sess-folder-1"))
        assertEquals("", resolveSourceBranch(folderSession, uiState))

        assertTrue(uiState.isGitProject("proj-git"))
        assertTrue(uiState.isGitSession("sess-git-1"))
        assertTrue(uiState.isGitWorktree("wt-git-feat"))
        assertNotNull(uiState.diffForSession("sess-git-1"))
        assertEquals("feat/sync-engine", resolveSourceBranch(gitSession, uiState))

        // 2. LocalPresenterRules timeline & attention buckets suppress folder diffs/branches
        val folderTimelineDtos = LocalPresenterRules.buildInterleavedTimeline(snap, "sess-folder-1")
        val folderAsstDto = folderTimelineDtos.last { it.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN }
        assertFalse(folderAsstDto.showDiffSummary)
        assertEquals(0, folderAsstDto.diffFilesCount)
        assertEquals(0, folderAsstDto.diffAdditions)
        assertEquals(0, folderAsstDto.diffDeletions)

        val gitTimelineDtos = LocalPresenterRules.buildInterleavedTimeline(snap, "sess-git-1")
        val gitAsstDto = gitTimelineDtos.last { it.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN }
        assertTrue(gitAsstDto.showDiffSummary)
        assertEquals(1, gitAsstDto.diffFilesCount)
        assertEquals(19, gitAsstDto.diffAdditions)
        assertEquals(5, gitAsstDto.diffDeletions)

        val attention = LocalPresenterRules.buildAttentionBuckets(snap)
        val allAttention = attention.needsYou + attention.working + attention.ready + attention.settled
        val folderAtt = allAttention.first { it.sessionId == "sess-folder-1" }
        assertEquals("", folderAtt.sourceBranch)
        assertEquals(0, folderAtt.additions)
        assertEquals(0, folderAtt.deletions)
        val gitAtt = allAttention.first { it.sessionId == "sess-git-1" }
        assertEquals("feat/sync-engine", gitAtt.sourceBranch)
        assertEquals(19, gitAtt.additions)
        assertEquals(5, gitAtt.deletions)

        // 3. Session digest zeroes diff counts for non-Git sessions
        val folderDigest = buildDigestForSession("sess-folder-1", folderSession, snap)
        assertEquals(0, folderDigest.additions)
        assertEquals(0, folderDigest.deletions)
        val gitDigest = buildDigestForSession("sess-git-1", gitSession, snap)
        assertEquals(19, gitDigest.additions)
        assertEquals(5, gitDigest.deletions)

        // 4. Sidebar query search must not match polluted branch on folder project, but still matches Git branch
        val folderBranchHits = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "leaked-folder-branch",
        ).flatMap { it.sessionIds }
        assertTrue(folderBranchHits.isEmpty(), "Non-Git folder session must not match polluted branch query")

        val gitBranchHits = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "feat/sync-engine",
        ).flatMap { it.sessionIds }
        assertEquals(listOf("sess-git-1"), gitBranchHits)
    }

    @Test
    fun viewModelBlocksGitOnlyRpcsAndSanitizesDraftsOnNonGitFolderWorkspaces() = runTest {
        val snap = buildFixtureSnapshot()
        val spy = RecordingNonGitClient(ClientBridgeState(snapshot = snap))
        val dispatcher = UnconfinedTestDispatcher(testScheduler)
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(demoMode = false),
            liveClientFactory = { spy },
            demoClientFactory = { spy },
            scope = CoroutineScope(SupervisorJob() + dispatcher),
        )
        try {
            advanceUntilIdle()
            val sampleParsedFile = ParsedDiffFile(
                path = "budget.csv",
                status = "M",
                hunks = listOf(
                    ParsedDiffHunk(
                        header = "@@ -1 +1 @@",
                        lines = listOf(ParsedDiffLine(kind = "add", text = "+new")),
                    ),
                ),
            )

            // Every Git-only RPC must be a strict no-op for proj-folder / wt-folder / sess-folder-1
            vm.refreshDiff("host-1", "wt-folder")
            vm.refreshBranches("host-1", "proj-folder")
            vm.createWorktree("host-1", "proj-folder", "feat/blocked", "main")
            vm.removeWorktree("host-1", "proj-folder", "wt-folder", force = true)
            vm.mergeWorktree("host-1", "proj-folder", "wt-folder", "main", "main", ProtocolConstants.MERGE_STRATEGY_SQUASH, "feat(x): y")
            vm.moveSessionWorktree("sess-folder-1", worktreeId = "", branch = "feat/blocked", baseBranch = "main", createWorktree = true)
            vm.applyDiffHunk("host-1", "wt-folder", sampleParsedFile, 0)
            vm.revertDiffHunk("host-1", "wt-folder", sampleParsedFile, 0)
            vm.addInlineAnnotation("sess-folder-1", "budget.csv", "new", 1, 0, "Should not record")
            vm.sendAllAnnotations("sess-folder-1")
            advanceUntilIdle()

            assertTrue(spy.diffWorktreeCalls.isEmpty())
            assertTrue(spy.listBranchesCalls.isEmpty())
            assertTrue(spy.createWorktreeCalls.isEmpty())
            assertTrue(spy.removeWorktreeCalls.isEmpty())
            assertTrue(spy.mergeWorktreeCalls.isEmpty())
            assertTrue(spy.moveSessionWorktreeCalls.isEmpty())
            assertTrue(spy.applyHunkCalls.isEmpty())
            assertTrue(spy.revertHunkCalls.isEmpty())
            assertTrue(spy.submitAnnotationsCalls.isEmpty())
            assertTrue(vm.uiState.value.pendingAnnotationsBySession["sess-folder-1"].orEmpty().isEmpty())

            // Starting, mutating, and submitting a draft on proj-folder strips all Git branch/createWorktree fields
            vm.startDraftSession("host-1", "proj-folder", "wt-folder")
            vm.updateDraftSession {
                it.copy(
                    prompt = "Summarize Q1 costs",
                    branch = "feat/should-be-stripped",
                    baseBranch = "main",
                    createWorktree = true,
                )
            }
            val draft = vm.uiState.value.draftSession
            assertNotNull(draft)
            assertEquals("", draft.branch)
            assertEquals("", draft.baseBranch)
            assertFalse(draft.createWorktree)

            vm.submitDraftSession()
            advanceUntilIdle()
            assertEquals(1, spy.createSessionCalls.size)
            val created = spy.createSessionCalls.single()
            assertEquals("proj-folder", created.projectId)
            assertEquals("wt-folder", created.worktreeId)
            assertEquals("", created.worktreeBranch)
            assertEquals("", created.baseBranch)
            assertFalse(created.createWorktree)

            // Meanwhile Git sibling project still allows Git RPCs
            vm.refreshDiff("host-1", "wt-git-feat")
            vm.refreshBranches("host-1", "proj-git")
            advanceUntilIdle()
            assertEquals(listOf("host-1" to "wt-git-feat"), spy.diffWorktreeCalls)
            assertEquals(listOf("host-1" to "proj-git"), spy.listBranchesCalls)
        } finally {
            vm.close()
        }
    }

    @Test
    fun timelinePeerCardsQueuedPreviewAutocompleteAndSubagentTagsOmitGitMetadataOnNonGitWorkspaces() {
        val snap = buildFixtureSnapshot()
        val folderSession = snap.sessions.getValue("sess-folder-1")
        val folderSibling = Session(
            id = "sess-folder-2",
            hostId = "host-1",
            projectId = "proj-folder",
            worktreeId = "wt-folder",
            title = "Q1 Forecast Notes",
            harness = ProtocolConstants.HARNESS_OMP,
            status = ProtocolConstants.SESSION_IDLE,
            sourceContext = SessionSourceContext(branch = "feat/sibling-secret"),
            updatedAt = "2027-01-02T10:02:00Z",
        )
        val peerParent = PeerMessage(
            id = "pm-parent",
            deliveredSeq = 10,
            kind = ProtocolConstants.PEER_MSG_QUESTION,
            fromSessionId = folderSibling.id,
            fromTitle = folderSibling.title,
            fromHarness = ProtocolConstants.HARNESS_OMP,
            fromBranch = "feat/peer-secret-branch",
            toSessionId = folderSession.id,
            toTitle = folderSession.title,
            toHarness = ProtocolConstants.HARNESS_OMP,
            toBranch = "feat/target-secret-branch",
            body = "Check forecast totals",
        )
        val peerReply = PeerMessage(
            id = "pm-reply",
            deliveredSeq = 12,
            kind = ProtocolConstants.PEER_MSG_ANSWER,
            replyToId = peerParent.id,
            fromSessionId = folderSession.id,
            fromTitle = folderSession.title,
            fromHarness = ProtocolConstants.HARNESS_OMP,
            fromBranch = "feat/target-secret-branch",
            toSessionId = folderSibling.id,
            toTitle = folderSibling.title,
            toHarness = ProtocolConstants.HARNESS_OMP,
            toBranch = "feat/peer-secret-branch",
            body = "Looks accurate.",
        )
        val presences = mapOf(
            folderSibling.id to PeerPresence(
                sessionId = folderSibling.id,
                projectId = "proj-folder",
                title = folderSibling.title,
                harness = ProtocolConstants.HARNESS_OMP,
                branch = "feat/presence-secret",
                status = ProtocolConstants.SESSION_IDLE,
            ),
        )
        val allSessions = listOf(folderSession, folderSibling)
        val worktrees = snap.worktrees["proj-folder"].orEmpty()

        // 1. Timeline display builder hides inline diff summary and peer reply branch when isGitProject = false
        val timelineWithPeer = snap.timelines.getValue("sess-folder-1").copy(
            peerMessages = listOf(peerParent, peerReply),
        )
        val nonGitItems = buildInterleavedTimelineItems(
            timeline = timelineWithPeer,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            diff = snap.diffs.getValue("wt-folder"),
            peerPresences = presences,
            sessions = allSessions,
            peerFallbackLabel = "Peer",
            isGitProject = false,
        )
        val nonGitAsst = nonGitItems.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().last()
        assertFalse(nonGitAsst.showDiffSummary)
        assertEquals(0, nonGitAsst.diffFilesCount)
        assertEquals(0, nonGitAsst.diffAdditions)
        assertEquals(0, nonGitAsst.diffDeletions)

        val nonGitReplyItem = nonGitItems.filterIsInstance<TimelineDisplayItem.PeerMessageItem>()
            .first { it.peerMessage.id == peerReply.id }
        assertFalse(nonGitReplyItem.replyToSender.contains("feat/peer-secret-branch"))

        val gitItems = buildInterleavedTimelineItems(
            timeline = timelineWithPeer,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            diff = snap.diffs.getValue("wt-folder"),
            peerPresences = presences,
            sessions = allSessions,
            peerFallbackLabel = "Peer",
            isGitProject = true,
        )
        val gitAsst = gitItems.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().last()
        assertTrue(gitAsst.showDiffSummary)
        assertEquals(42, gitAsst.diffAdditions)

        // 2. PeerCard formatting helpers strip branches when isGitProject = false
        val nonGitCounterpart = resolvePeerCounterpart(folderSession.id, peerParent, presences, allSessions, isGitProject = false)
        assertEquals("", nonGitCounterpart.branch)
        val gitCounterpart = resolvePeerCounterpart(folderSession.id, peerParent, presences, allSessions, isGitProject = true)
        assertEquals("feat/peer-secret-branch", gitCounterpart.branch)

        val nonGitReplyCtx = resolvePeerReplyContext(peerReply, listOf(peerParent, peerReply), "Peer", presences, allSessions, isGitProject = false)
        assertNotNull(nonGitReplyCtx)
        assertFalse(nonGitReplyCtx.senderTag.contains("feat/peer-secret-branch"))

        val nonGitSenderTag = formatPeerSenderTag(peerParent, "Peer", presences, allSessions, isGitProject = false)
        assertFalse(nonGitSenderTag.contains("feat/peer-secret-branch"))
        val gitSenderTag = formatPeerSenderTag(peerParent, "Peer", presences, allSessions, isGitProject = true)
        assertTrue(gitSenderTag.contains("feat/peer-secret-branch"))

        val trigger = PeerTurnTrigger(
            messageId = peerParent.id,
            kind = ProtocolConstants.PEER_MSG_QUESTION,
            fromSessionId = folderSibling.id,
            fromTitle = folderSibling.title,
            fromHarness = ProtocolConstants.HARNESS_OMP,
            fromBranch = "feat/peer-secret-branch",
        )
        assertFalse(formatPeerTriggerTag(trigger, "Peer", presences, allSessions, isGitProject = false).contains("feat/peer-secret-branch"))
        assertTrue(formatPeerTriggerTag(trigger, "Peer", presences, allSessions, isGitProject = true).contains("feat/peer-secret-branch"))

        val nonGitRepliesMap = indexPeerRepliesByParentId(folderSession.id, listOf(peerParent, peerReply), presences, allSessions, isGitProject = false)
        assertFalse(nonGitRepliesMap.getValue(peerParent.id).latestSenderTag.contains("feat/target-secret-branch"))

        val wrappedPeerPrompt = """<skein_peer_message kind="question" from_harness="omp" from_branch="feat/queued-secret" from_title="Forecast">Please reconcile Q1.</skein_peer_message>"""
        val nonGitPreview = formatQueuedTurnPreview(wrappedPeerPrompt, isGitProject = false)
        assertFalse(nonGitPreview.contains("feat/queued-secret"))
        assertTrue(nonGitPreview.contains("Please reconcile Q1."))
        val gitPreview = formatQueuedTurnPreview(wrappedPeerPrompt, isGitProject = true)
        assertTrue(gitPreview.contains("feat/queued-secret"))

        // 3. @session and @file autocomplete strip branch and modified badge when isGitProject = false
        val nonGitSessions = rankSessionAutocompleteCandidates(
            sessions = allSessions,
            peerPresences = presences,
            worktrees = worktrees,
            currentSessionId = folderSession.id,
            projectId = "proj-folder",
            query = "",
            isGitProject = false,
        )
        assertEquals(1, nonGitSessions.size)
        assertEquals("", nonGitSessions.single().branch)
        val nonGitBranchQuery = rankSessionAutocompleteCandidates(
            sessions = allSessions,
            peerPresences = presences,
            worktrees = worktrees,
            currentSessionId = folderSession.id,
            projectId = "proj-folder",
            query = "presence-secret",
            isGitProject = false,
        )
        assertTrue(nonGitBranchQuery.isEmpty())

        val nonGitPlan = buildMentionAutocompletePlan(
            sessions = allSessions,
            peerPresences = presences,
            worktrees = worktrees,
            currentSessionId = folderSession.id,
            projectId = "proj-folder",
            worktreeFiles = listOf("budget.csv"),
            modifiedFiles = setOf("budget.csv"),
            query = "",
            isGitProject = false,
        )
        assertEquals(1, nonGitPlan.files.size)
        assertFalse(nonGitPlan.files.single().modified)
        assertEquals("", nonGitPlan.sessions.single().branch)

        val gitPlan = buildMentionAutocompletePlan(
            sessions = allSessions,
            peerPresences = presences,
            worktrees = worktrees,
            currentSessionId = folderSession.id,
            projectId = "proj-folder",
            worktreeFiles = listOf("budget.csv"),
            modifiedFiles = setOf("budget.csv"),
            query = "",
            isGitProject = true,
        )
        assertTrue(gitPlan.files.single().modified)
        assertEquals("feat/presence-secret", gitPlan.sessions.single().branch)

        // 4. Subagent collab meta tags suppress "Own branch" / "独立分支" on non-Git, keep copy/shared/role
        val branchCollab = SubagentCollab(workspaceCode = "branch", typeCode = "research", modelCode = "pro")
        val enNonGitTags = resolveCollabMetaTags(branchCollab, "en-US", isGitProject = false)
        assertFalse(SkeinStringCatalog.resolve("en-US", SkeinStr.collab_ws_branch) in enNonGitTags)
        assertTrue(SkeinStringCatalog.resolve("en-US", SkeinStr.collab_type_research) in enNonGitTags)
        assertTrue("Pro" in enNonGitTags)

        val zhNonGitTags = resolveCollabMetaTags(branchCollab, "zh-CN", isGitProject = false)
        assertFalse(SkeinStringCatalog.resolve("zh-CN", SkeinStr.collab_ws_branch) in zhNonGitTags)

        val enGitTags = resolveCollabMetaTags(branchCollab, "en-US", isGitProject = true)
        assertTrue(SkeinStringCatalog.resolve("en-US", SkeinStr.collab_ws_branch) in enGitTags)

        val copyCollab = SubagentCollab(workspaceCode = "copy", typeCode = "research")
        assertTrue(
            SkeinStringCatalog.resolve("en-US", SkeinStr.collab_ws_copy) in
                resolveCollabMetaTags(copyCollab, "en-US", isGitProject = false),
        )

        // 5. Bilingual non-Git draft ready hint resolves cleanly without branch text
        val enDraftHint = SkeinStringCatalog.resolve("en-US", SkeinStr.draft_ready_hint_folder, "Finance Q1", "OMP")
        assertTrue(enDraftHint.contains("Finance Q1"))
        assertTrue(enDraftHint.contains("OMP"))
        assertFalse(enDraftHint.contains("main"))

        val zhDraftHint = SkeinStringCatalog.resolve("zh-CN", SkeinStr.draft_ready_hint_folder, "Finance Q1", "OMP")
        assertTrue(zhDraftHint.contains("Finance Q1"))
        assertTrue(zhDraftHint.contains("OMP"))
        assertFalse(zhDraftHint.contains("main"))
    }
}
