package io.github.xinghe98.skein

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageBitmapConfig
import androidx.compose.ui.graphics.colorspace.ColorSpace
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.GomobileBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SingleFlightSnapshotExecutor
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.bridge.removeSessionIdsFromRevsJson
import io.github.xinghe98.skein.bridge.trimBridgeSnapshotMemory
import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.AppUpdateDownloadState
import io.github.xinghe98.skein.protocol.AppUpdateRelease
import io.github.xinghe98.skein.protocol.ArtifactInfo
import io.github.xinghe98.skein.protocol.ComposerDraft
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ListWorktreeFilesResult
import io.github.xinghe98.skein.protocol.MAX_PERSISTED_DRAFT_ATTACHMENT_CONTENT_CHARS
import io.github.xinghe98.skein.protocol.MAX_PERSISTED_NEW_SESSION_DRAFTS
import io.github.xinghe98.skein.protocol.MAX_PERSISTED_SESSION_DRAFTS
import io.github.xinghe98.skein.protocol.MemoryRecord
import io.github.xinghe98.skein.protocol.OfficeToolchainReport
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PairedClient
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PersistedComposerDrafts
import io.github.xinghe98.skein.protocol.PersistedNewSessionDraft
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.QueuedTurn
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.WorkspaceArtifactsResult
import io.github.xinghe98.skein.protocol.WorkspaceBackupEntry
import io.github.xinghe98.skein.protocol.WorkspaceBackupsResult
import io.github.xinghe98.skein.protocol.WorkspaceTablePreview
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.protocol.decodeComposerDrafts
import io.github.xinghe98.skein.protocol.encodeComposerDrafts
import io.github.xinghe98.skein.protocol.sanitizeAttachmentsForDraftPersistence
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.util.concurrent.atomic.AtomicInteger

@OptIn(ExperimentalCoroutinesApi::class)
class AndroidOomHardeningTest {

    private class OomTestClient(
        initialSnapshot: StateSnapshot = StateSnapshot(),
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val trimMemoryCalls = AtomicInteger(0)
        val appUpdatePollCalls = AtomicInteger(0)

        var startDownloadResponse: AppUpdateDownloadState =
            AppUpdateDownloadState(phase = ProtocolConstants.UPDATE_PHASE_IDLE)
        var pollDownloadResponses: ArrayDeque<AppUpdateDownloadState> = ArrayDeque()
        var worktreeFilesProvider: (String) -> List<String> = { wtId -> listOf("$wtId/README.md") }
        var tablePreviewProvider: (Int) -> WorkspaceTablePreview = { offset ->
            WorkspaceTablePreview(
                path = "reports/huge.xlsx",
                activeSheet = "Sheet1",
                offsetRow = offset,
                headers = listOf("Col1"),
                rows = List(600) { idx -> listOf("row-${offset + idx}") },
                truncated = false,
            )
        }

        fun emitSnapshot(transform: (StateSnapshot) -> StateSnapshot) {
            _state.update { cur -> cur.copy(snapshot = transform(cur.snapshot)) }
        }

        override fun trimMemory() {
            trimMemoryCalls.incrementAndGet()
        }

        override suspend fun startAppUpdateDownload(
            hostId: String,
            target: String,
            releaseId: String,
            destDirOrPath: String,
        ): Result<AppUpdateDownloadState> = Result.success(startDownloadResponse)

        override suspend fun appUpdateDownloadState(): Result<AppUpdateDownloadState> {
            appUpdatePollCalls.incrementAndGet()
            val next = if (pollDownloadResponses.isNotEmpty()) {
                pollDownloadResponses.removeFirst()
            } else {
                AppUpdateDownloadState(phase = ProtocolConstants.UPDATE_PHASE_IDLE)
            }
            return Result.success(next)
        }

        override suspend fun listPairedClients(hostId: String): Result<List<PairedClient>> =
            Result.success(listOf(PairedClient(id = "c-1", clientName = "pixel", clientPlatform = "android")))

        override suspend fun probeOfficeToolchain(hostId: String, force: Boolean): Result<OfficeToolchainReport> =
            Result.success(OfficeToolchainReport(pythonAvailable = true, pythonBinary = "python3"))

        override suspend fun listWorkspaceArtifacts(
            hostId: String,
            projectId: String,
            worktreeId: String,
            query: String,
            category: String,
            limit: Int,
        ): Result<WorkspaceArtifactsResult> =
            Result.success(
                WorkspaceArtifactsResult(
                    projectId = projectId,
                    worktreeId = worktreeId,
                    artifacts = listOf(ArtifactInfo(path = "docs/report.pdf", name = "report.pdf")),
                ),
            )

        override suspend fun listWorkspaceBackups(
            hostId: String,
            projectId: String,
            worktreeId: String,
            filePath: String,
        ): Result<WorkspaceBackupsResult> =
            Result.success(WorkspaceBackupsResult(backups = listOf(WorkspaceBackupEntry(id = "bak-1"))))

        override suspend fun listMemories(
            hostId: String,
            projectId: String,
            sessionId: String,
            scope: String,
        ): Result<List<MemoryRecord>> =
            Result.success(listOf(MemoryRecord(id = "m-1", projectId = projectId, key = "k1", content = "v1")))

        override suspend fun listWorktreeFiles(
            hostId: String,
            worktreeId: String,
            query: String,
            limit: Int,
        ): Result<ListWorktreeFilesResult> =
            Result.success(ListWorktreeFilesResult(worktreeId = worktreeId, files = worktreeFilesProvider(worktreeId)))

        override suspend fun previewWorkspaceTable(
            hostId: String,
            projectId: String,
            worktreeId: String,
            filePath: String,
            sheet: String,
            offsetRow: Int,
            maxRows: Int,
            maxCols: Int,
        ): Result<WorkspaceTablePreview> = Result.success(tablePreviewProvider(offsetRow))

        override suspend fun setSessionAccessMode(hostId: String, sessionId: String, mode: String): Result<Unit> =
            Result.success(Unit)

        override suspend fun archiveSession(hostId: String, sessionId: String, archived: Boolean): Result<Unit> =
            Result.success(Unit)

        override suspend fun deleteSession(hostId: String, sessionId: String): Result<Unit> =
            Result.success(Unit)

        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())
        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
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
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
            Result.success(Unit)
        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit
    }

    private fun fakeBitmap(w: Int, h: Int): ImageBitmap = object : ImageBitmap {
        override val width: Int = w
        override val height: Int = h
        override val config: ImageBitmapConfig = ImageBitmapConfig.Argb8888
        override val colorSpace: ColorSpace = ColorSpaces.Srgb
        override val hasAlpha: Boolean = true
        override fun readPixels(
            buffer: IntArray,
            startX: Int,
            startY: Int,
            width: Int,
            height: Int,
            bufferOffset: Int,
            stride: Int,
        ) = Unit
        override fun prepareToDraw() = Unit
    }

    @Before
    fun setUp() {
        WorkspaceImageBitmapCache.clear()
        ProjectIconBitmapCache.clear()
    }

    @After
    fun tearDown() {
        WorkspaceImageBitmapCache.clear()
        ProjectIconBitmapCache.clear()
    }

    @Test
    fun `SingleFlightSnapshotExecutor serializes concurrent snapshot decodes and clears caches on OOM`() = runBlocking {
        val activeDecodes = AtomicInteger(0)
        val maxConcurrentDecodes = AtomicInteger(0)
        val pressureCallbacks = AtomicInteger(0)
        val executor = SingleFlightSnapshotExecutor(
            onMemoryPressure = {
                pressureCallbacks.incrementAndGet()
                WorkspaceImageBitmapCache.clear()
                ProjectIconBitmapCache.clear()
            },
        )

        // Simulate concurrent refreshSnapshotInternal + hydrateHostWorkspace bursts across IO threads.
        val jobs = (1..8).map {
            async(Dispatchers.IO) {
                executor.runExclusive {
                    val nowActive = activeDecodes.incrementAndGet()
                    maxConcurrentDecodes.accumulateAndGet(nowActive, ::maxOf)
                    delay(15L)
                    activeDecodes.decrementAndGet()
                }
            }
        }
        jobs.awaitAll()
        assertEquals(
            "Single-flight snapshot executor must never allow >1 concurrent snapshot decode",
            1,
            maxConcurrentDecodes.get(),
        )
        assertEquals(0, activeDecodes.get())

        // Simulate OutOfMemoryError during decode -> caches must be cleared before rethrowing.
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-oom-1", width = 1024, height = 1024)
        assertEquals(1, WorkspaceImageBitmapCache.sizeForTest())

        var caughtOom = false
        try {
            executor.runExclusive {
                throw OutOfMemoryError("Simulated ART 256 MiB heap exhaustion")
            }
        } catch (_: OutOfMemoryError) {
            caughtOom = true
        }
        assertTrue("Expected OutOfMemoryError propagated after cache eviction", caughtOom)
        assertEquals(1, pressureCallbacks.get())
        assertEquals(0, WorkspaceImageBitmapCache.sizeForTest())
        assertEquals(0L, WorkspaceImageBitmapCache.totalBytesForTest())
    }

    @Test
    fun `WorkspaceImageBitmapCache trimToMaxBytes evicts oldest bitmaps cleanly under trim memory`() {
        // Insert three 16 MiB bitmaps (48 MiB total).
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-a", width = 2048, height = 2048)
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-b", width = 2048, height = 2048)
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-c", width = 2048, height = 2048)
        assertEquals(48L * 1024L * 1024L, WorkspaceImageBitmapCache.totalBytesForTest())

        // Trim to 16 MiB (TRIM_MEMORY_RUNNING_MODERATE): oldest 2 evicted, newest retained.
        WorkspaceImageBitmapCache.trimToMaxBytes(16L * 1024L * 1024L)
        assertFalse(WorkspaceImageBitmapCache.contains("img-a"))
        assertFalse(WorkspaceImageBitmapCache.contains("img-b"))
        assertTrue(WorkspaceImageBitmapCache.contains("img-c"))
        assertEquals(16L * 1024L * 1024L, WorkspaceImageBitmapCache.totalBytesForTest())

        // Full clear (TRIM_MEMORY_RUNNING_LOW / onLowMemory) releases remaining entries.
        WorkspaceImageBitmapCache.clear()
        assertEquals(0, WorkspaceImageBitmapCache.sizeForTest())
        assertEquals(0L, WorkspaceImageBitmapCache.totalBytesForTest())
    }

    @Test
    fun `SkeinAppViewModel putBoundedMapEntry enforces LRU capacity cap`() {
        var cache = emptyMap<String, Int>()
        for (i in 1..24) {
            cache = SkeinAppViewModel.putBoundedMapEntry(cache, "ws-$i", i)
        }
        assertEquals(SkeinAppViewModel.MAX_CACHED_WORKSPACE_MAPS, cache.size)
        assertFalse("Oldest workspace entry ws-1 must be evicted", cache.containsKey("ws-1"))
        assertFalse("Oldest workspace entry ws-8 must be evicted", cache.containsKey("ws-8"))
        assertTrue("Recent workspace entry ws-9 must be retained", cache.containsKey("ws-9"))
        assertEquals(24, cache["ws-24"])
    }

    @Test
    fun `ActivitySummaryFallback caps oversized tool output at 2400 chars matching Go Layer 1`() {
        val hugeOutput = "A".repeat(48_000)
        val summary = ActivitySummaryFallback.summarize(
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-read-huge",
                    seq = 1,
                    turnId = "turn-1",
                    name = "read_file",
                    kind = "read",
                    output = hugeOutput,
                    status = "done",
                ),
            ),
            workLog = emptyList(),
        )
        assertEquals(1, summary.items.size)
        val preview = summary.items.single().output
        assertTrue("Expected bounded output <= 2401 chars, got ${preview.length}", preview.length <= 2401)
        assertTrue("Expected ellipsis marker on truncated output", preview.endsWith("…"))
    }

    @Test
    fun `SkeinUiState diffForSession resolves deduplicated worktree-keyed diff without session key duplication`() {
        val sessA = Session(id = "sess-a", worktreeId = "wt-shared")
        val sessB = Session(id = "sess-b", worktreeId = "wt-shared")
        val sharedDiff = DiffUpdatedPayload(
            worktreeId = "wt-shared",
            patch = "diff --git a/main.go b/main.go\n+hello\n",
            totalAdditions = 1,
        )
        // CompactSnapshotForMobile omits redundant diffs["sess-a"] and diffs["sess-b"] keys,
        // keeping only the single canonical diffs["wt-shared"] entry.
        val uiState = SkeinUiState(
            sessions = listOf(sessA, sessB),
            diffs = mapOf("wt-shared" to sharedDiff),
        )
        assertNotNull(uiState.diffForSession("sess-a"))
        assertNotNull(uiState.diffForSession("sess-b"))
        assertEquals(sharedDiff.patch, uiState.diffForSession("sess-a")?.patch)
        assertEquals(sharedDiff.patch, uiState.diffForSession("sess-b")?.patch)

        val snap = StateSnapshot(
            sessions = mapOf("sess-a" to sessA, "sess-b" to sessB),
            diffs = mapOf("wt-shared" to sharedDiff),
        )
        assertEquals(sharedDiff.patch, snap.diffForWorktree("wt-shared")?.patch)
    }

    @Test
    fun `sanitizeAttachmentsForDraftPersistence strips raw base64 images and oversized blobs while capping persisted drafts`() {
        val rawBase64ImageByKind = ContextAttachment(
            kind = "image",
            path = ".skein/inbox/upload-1",
            content = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
        )
        val rawBase64ImageByExt = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "screenshots/capture.jpg",
            content = "/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgcGBQgHBwcJCQgKDBQNDAsLDBkSEw8UHRofHh0a",
        )
        val oversizedTextBlob = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "logs/huge.log",
            content = "X".repeat(MAX_PERSISTED_DRAFT_ATTACHMENT_CONTENT_CHARS + 1),
        )
        val lightweightFileMention = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "src/Main.kt",
            content = "fun main() = println(\"hi\")",
        )
        val sessionMentionWithImageLikePath = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_SESSION,
            path = "sess-1.png",
            content = "Review screenshot.png",
        )

        val sanitized = sanitizeAttachmentsForDraftPersistence(
            listOf(
                rawBase64ImageByKind,
                rawBase64ImageByExt,
                oversizedTextBlob,
                lightweightFileMention,
                sessionMentionWithImageLikePath,
            ),
        )
        assertEquals("", sanitized[0].content)
        assertEquals(".skein/inbox/upload-1", sanitized[0].path)
        assertEquals("", sanitized[1].content)
        assertEquals("screenshots/capture.jpg", sanitized[1].path)
        assertEquals("", sanitized[2].content)
        assertEquals("logs/huge.log", sanitized[2].path)
        assertEquals("fun main() = println(\"hi\")", sanitized[3].content)
        assertEquals("Review screenshot.png", sanitized[4].content)

        // encodeComposerDrafts caps sessionDrafts at 24 and newSessionDrafts at 16 most-recently updated.
        val manySessionDrafts = (1..30).associate { idx ->
            "sess-$idx" to ComposerDraft(text = "draft $idx", updatedAtMs = idx.toLong() * 1000L)
        }
        val manyNewDrafts = (1..22).associate { idx ->
            "proj-$idx" to PersistedNewSessionDraft(
                projectId = "proj-$idx",
                prompt = "new draft $idx",
                updatedAtMs = idx.toLong() * 1000L,
            )
        }
        val roundTrip = decodeComposerDrafts(
            encodeComposerDrafts(
                PersistedComposerDrafts(
                    sessionDrafts = manySessionDrafts,
                    newSessionDrafts = manyNewDrafts,
                ),
            ),
        )
        assertEquals(MAX_PERSISTED_SESSION_DRAFTS, roundTrip.sessionDrafts.size)
        assertFalse("Oldest session draft sess-1 must be evicted", roundTrip.sessionDrafts.containsKey("sess-1"))
        assertTrue("Newest session draft sess-30 must be kept", roundTrip.sessionDrafts.containsKey("sess-30"))
        assertEquals(MAX_PERSISTED_NEW_SESSION_DRAFTS, roundTrip.newSessionDrafts.size)
        assertFalse("Oldest new-session draft proj-1 must be evicted", roundTrip.newSessionDrafts.containsKey("proj-1"))
        assertTrue("Newest new-session draft proj-22 must be kept", roundTrip.newSessionDrafts.containsKey("proj-22"))
    }

    @Test
    fun `ProjectIconBitmapCache enforces true LRU eviction and 8 MiB byte budget with trimToMaxBytes`() {
        assertEquals(8L * 1024L * 1024L, ProjectIconBitmapCache.MAX_TOTAL_BYTES)

        // Each 1024x1024 ARGB_8888 entry = 4 MiB. Two fit exactly in 8 MiB.
        ProjectIconBitmapCache.putSizedEntryForTest("icon-a", width = 1024, height = 1024)
        ProjectIconBitmapCache.putSizedEntryForTest("icon-b", width = 1024, height = 1024)
        assertEquals(8L * 1024L * 1024L, ProjectIconBitmapCache.totalBytesForTest())

        // Touch icon-a so icon-b becomes least-recently-used.
        assertTrue(ProjectIconBitmapCache.touchForTest("icon-a"))

        // Inserting a 3rd 4 MiB entry evicts icon-b (LRU), NOT icon-a.
        ProjectIconBitmapCache.putSizedEntryForTest("icon-c", width = 1024, height = 1024)
        assertTrue("Recently touched icon-a must stay cached", ProjectIconBitmapCache.containsKeyForTest("icon-a"))
        assertFalse("LRU icon-b must be evicted by 8 MiB budget", ProjectIconBitmapCache.containsKeyForTest("icon-b"))
        assertTrue(ProjectIconBitmapCache.containsKeyForTest("icon-c"))
        assertEquals(8L * 1024L * 1024L, ProjectIconBitmapCache.totalBytesForTest())

        // trimToMaxBytes(4 MiB) evicts oldest remaining (icon-a) and keeps newest (icon-c).
        ProjectIconBitmapCache.trimToMaxBytes(4L * 1024L * 1024L)
        assertFalse(ProjectIconBitmapCache.containsKeyForTest("icon-a"))
        assertTrue(ProjectIconBitmapCache.containsKeyForTest("icon-c"))
        assertEquals(4L * 1024L * 1024L, ProjectIconBitmapCache.totalBytesForTest())
    }

    @Test
    fun `WorkspaceImageBitmapCache replaces existing key with new bitmap and releases old byte budget`() {
        val thumb = fakeBitmap(128, 128) // 64 KiB
        val fullRes = fakeBitmap(512, 512) // 1 MiB
        val key = WorkspaceImageBitmapCache.cacheKey("h1", "p1", "wt1", "docs/chart.png")

        val first = WorkspaceImageBitmapCache.putDecoded(key, thumb)
        assertSame(thumb, first)
        assertEquals(128L * 128L * 4L, WorkspaceImageBitmapCache.totalBytesForTest())

        val replaced = WorkspaceImageBitmapCache.putDecoded(key, fullRes)
        assertSame("Replacing key with a different bitmap must not return stale bitmap", fullRes, replaced)
        assertSame(fullRes, WorkspaceImageBitmapCache.get(key))
        assertEquals(
            "Old bitmap bytes must be released when key is overwritten",
            512L * 512L * 4L,
            WorkspaceImageBitmapCache.totalBytesForTest(),
        )
    }

    @Test
    fun `SkeinAppViewModel onMemoryPressure clears caches trims Go heap and bounds carried diff patches to 512 KiB`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "h1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val project = Project(id = "p1", hostId = "h1", name = "skein")
            val wtActive = WorktreeInfo(id = "wt-active", projectId = "p1", branch = "feat/active")
            val wtOther1 = WorktreeInfo(id = "wt-other-1", projectId = "p1", branch = "feat/other-1")
            val wtOther2 = WorktreeInfo(id = "wt-other-2", projectId = "p1", branch = "feat/other-2")
            val sessActive = Session(id = "s-active", hostId = "h1", projectId = "p1", worktreeId = "wt-active")
            val sessOther = Session(id = "s-other", hostId = "h1", projectId = "p1", worktreeId = "wt-other-1")
            val heavyMessage = TimelineMessage(id = "m-heavy", content = "timeline-body")

            val patch300k = "A".repeat(300 * 1024)
            val fileStat = listOf(DiffFileStat(path = "main.go", additions = 10))
            val initialDiffs = linkedMapOf(
                "wt-other-1" to DiffUpdatedPayload(worktreeId = "wt-other-1", patch = patch300k, files = fileStat, totalAdditions = 10),
                "wt-other-2" to DiffUpdatedPayload(worktreeId = "wt-other-2", patch = patch300k, files = fileStat, totalAdditions = 10),
                "wt-active" to DiffUpdatedPayload(worktreeId = "wt-active", patch = patch300k, files = fileStat, totalAdditions = 10),
            )
            val client = OomTestClient(
                StateSnapshot(
                    hosts = listOf(host),
                    projects = listOf(project),
                    worktrees = mapOf("p1" to listOf(wtActive, wtOther1, wtOther2)),
                    sessions = mapOf(sessActive.id to sessActive, sessOther.id to sessOther),
                    timelines = mapOf(
                        sessActive.id to SessionTimeline(sessionId = sessActive.id, messages = listOf(heavyMessage)),
                        sessOther.id to SessionTimeline(sessionId = sessOther.id, messages = listOf(heavyMessage)),
                    ),
                    diffs = initialDiffs,
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.openThread(sessActive.id)
            vm.loadWorkspaceArtifacts("h1", "p1", "wt-active")
            vm.loadWorkspaceBackups("h1", "p1", "wt-active")
            vm.loadProjectMemories("h1", "p1")
            vm.refreshWorktreeFiles("h1", "wt-active")
            vm.refreshWorktreeFiles("h1", "wt-other-1")

            // Incoming snapshot omits patches on all 3 worktrees (3 x 300 KiB = 900 KiB > 512 KiB budget).
            // Active thread's worktree MUST be prioritized; excess carried-forward patches MUST be dropped.
            client.emitSnapshot { snap ->
                snap.copy(
                    diffs = linkedMapOf(
                        "wt-other-1" to DiffUpdatedPayload(worktreeId = "wt-other-1", patch = "", files = fileStat, totalAdditions = 10),
                        "wt-other-2" to DiffUpdatedPayload(worktreeId = "wt-other-2", patch = "", files = fileStat, totalAdditions = 10),
                        "wt-active" to DiffUpdatedPayload(worktreeId = "wt-active", patch = "", files = fileStat, totalAdditions = 10),
                    ),
                )
            }
            val retainedDiffs = vm.uiState.value.diffs
            assertEquals("Active worktree diff patch must be retained within 512 KiB cap", patch300k, retainedDiffs["wt-active"]?.patch)
            val totalCarriedBytes = retainedDiffs.values.sumOf { SkeinAppViewModel.utf8ByteLength(it.patch) }
            assertTrue(
                "Total carried-forward diff patch bytes ($totalCarriedBytes) must not exceed 512 KiB",
                totalCarriedBytes <= SkeinAppViewModel.MAX_RETAINED_DIFF_PATCH_BYTES,
            )
            assertEquals("", retainedDiffs["wt-other-1"]?.patch)
            assertEquals("", retainedDiffs["wt-other-2"]?.patch)

            // Populate bitmap caches, then exercise moderate & severe memory pressure.
            WorkspaceImageBitmapCache.putSizedEntryForTest("img-big-1", width = 2048, height = 2048)
            WorkspaceImageBitmapCache.putSizedEntryForTest("img-big-2", width = 2048, height = 2048)
            ProjectIconBitmapCache.putSizedEntryForTest("icon-big-1", width = 1024, height = 1024)
            ProjectIconBitmapCache.putSizedEntryForTest("icon-big-2", width = 1024, height = 1024)

            vm.onMemoryPressure(severe = false)
            assertTrue(vm.uiState.value.artifactsByWorkspace.isEmpty())
            assertTrue(vm.uiState.value.backupsByWorkspace.isEmpty())
            assertTrue(vm.uiState.value.memoriesByProject.isEmpty())
            assertEquals("Moderate pressure keeps active worktree diff patch", patch300k, vm.uiState.value.diffs["wt-active"]?.patch)
            assertTrue(vm.uiState.value.worktreeFiles.containsKey("wt-active"))
            assertFalse(vm.uiState.value.worktreeFiles.containsKey("wt-other-1"))
            assertTrue(WorkspaceImageBitmapCache.totalBytesForTest() <= 16L * 1024L * 1024L)
            assertTrue(ProjectIconBitmapCache.totalBytesForTest() <= 4L * 1024L * 1024L)
            assertEquals(1, client.trimMemoryCalls.get())

            vm.onMemoryPressure(severe = true)
            assertEquals("Severe pressure strips all diff patches", "", vm.uiState.value.diffs["wt-active"]?.patch)
            assertTrue(vm.uiState.value.worktreeFiles.isEmpty())
            assertEquals(0, WorkspaceImageBitmapCache.sizeForTest())
            assertEquals(0, ProjectIconBitmapCache.sizeForTest())
            assertEquals(2, client.trimMemoryCalls.get())
            assertEquals(
                "Severe pressure keeps the open thread transcript",
                "timeline-body",
                vm.uiState.value.timelines[sessActive.id]?.messages?.singleOrNull()?.content,
            )
            assertTrue(
                "Severe pressure releases non-visible heavy transcripts",
                vm.uiState.value.timelines[sessOther.id]?.messages.isNullOrEmpty(),
            )

            client.emitSnapshot { snap -> snap.copy() }
            assertEquals(
                "timeline-body",
                vm.uiState.value.timelines[sessActive.id]?.messages?.singleOrNull()?.content,
            )
            assertTrue(
                "A later snapshot must not restore a memory-trimmed non-visible transcript",
                vm.uiState.value.timelines[sessOther.id]?.messages.isNullOrEmpty(),
            )

            // Entering background also requests gentle Go heap trim.
            vm.setAppInForeground(false)
            assertEquals(3, client.trimMemoryCalls.get())

            vm.close()
        }

    @Test
    fun `SkeinAppViewModel startAppUpdateDownload terminates cleanly on UPDATE_PHASE_IDLE without infinite polling`() =
        runTest(StandardTestDispatcher()) {
            val rel = AppUpdateRelease(
                target = ProtocolConstants.UPDATE_TARGET_ANDROID,
                releaseId = "rel-idle-test",
                versionName = "0.2.0",
                versionCode = 200L,
                sizeBytes = 10_000_000L,
            )
            val host = HostState(
                host = HostInfo(id = "h1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
                hostedUpdates = listOf(rel),
            )
            val client = OomTestClient(StateSnapshot(hosts = listOf(host)))
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
                updateDownloadPollIntervalMs = 150L,
            )
            runCurrent()

            // Case 1: startAppUpdateDownload itself returns IDLE -> terminates immediately with zero polls.
            client.startDownloadResponse = AppUpdateDownloadState(phase = ProtocolConstants.UPDATE_PHASE_IDLE)
            vm.startAppUpdateDownload("/cache/updates") {}
            runCurrent()
            advanceTimeBy(1_500L)
            runCurrent()
            assertEquals(ProtocolConstants.UPDATE_PHASE_IDLE, vm.uiState.value.appUpdate.download.phase)
            assertEquals("Must not poll when start returns IDLE", 0, client.appUpdatePollCalls.get())

            // Case 2: start returns DOWNLOADING, then first poll returns IDLE -> stops after exactly 1 poll.
            client.startDownloadResponse = AppUpdateDownloadState(
                hostId = "h1",
                releaseId = "rel-idle-test",
                phase = ProtocolConstants.UPDATE_PHASE_DOWNLOADING,
                downloadedBytes = 1024L,
                totalBytes = 10_000_000L,
            )
            client.pollDownloadResponses.addLast(
                AppUpdateDownloadState(phase = ProtocolConstants.UPDATE_PHASE_IDLE),
            )
            vm.startAppUpdateDownload("/cache/updates") {}
            runCurrent()
            advanceTimeBy(3_000L)
            runCurrent()
            assertEquals(ProtocolConstants.UPDATE_PHASE_IDLE, vm.uiState.value.appUpdate.download.phase)
            assertEquals("Polling must terminate on first IDLE response", 1, client.appUpdatePollCalls.get())

            vm.close()
        }

    @Test
    fun `SkeinAppViewModel prunes session and host maps on deleteSession archiveSession removeHost and setDemoMode`() =
        runTest(UnconfinedTestDispatcher()) {
            val host1 = HostState(
                host = HostInfo(id = "h1", name = "box-1", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val host2 = HostState(
                host = HostInfo(id = "h2", name = "box-2", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val proj1 = Project(id = "p1", hostId = "h1", name = "repo-1")
            val proj2 = Project(id = "p2", hostId = "h2", name = "repo-2")
            val s1 = Session(id = "s1", hostId = "h1", projectId = "p1", accessMode = ProtocolConstants.ACCESS_FULL_AUTO)
            val s2 = Session(id = "s2", hostId = "h1", projectId = "p1", accessMode = ProtocolConstants.ACCESS_FULL_AUTO)
            val s3 = Session(id = "s3", hostId = "h2", projectId = "p2", accessMode = ProtocolConstants.ACCESS_FULL_AUTO)

            val client = OomTestClient(
                StateSnapshot(
                    hosts = listOf(host1, host2),
                    projects = listOf(proj1, proj2),
                    sessions = mapOf(s1.id to s1, s2.id to s2, s3.id to s3),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // Seed per-session and per-host maps.
            vm.setSessionAccessMode("s1", ProtocolConstants.ACCESS_AUTO_EDIT)
            vm.addInlineAnnotation("s1", "a.kt", "new", 10, 0, "check")
            vm.updateSessionDraft("s1", "draft s1")

            vm.setSessionAccessMode("s2", ProtocolConstants.ACCESS_AUTO_EDIT)
            vm.addInlineAnnotation("s2", "b.kt", "new", 20, 0, "note")
            vm.updateSessionDraft("s2", "draft s2")

            vm.setSessionAccessMode("s3", ProtocolConstants.ACCESS_AUTO_EDIT)
            vm.addInlineAnnotation("s3", "c.kt", "new", 30, 0, "todo")
            vm.updateSessionDraft("s3", "draft s3")

            vm.refreshPairedClients("h1")
            vm.refreshPairedClients("h2")
            vm.probeOfficeToolchain("h1")
            vm.probeOfficeToolchain("h2")

            assertTrue(vm.uiState.value.nonPlanAccessModeBySession.containsKey("s1"))
            assertTrue(vm.uiState.value.pendingAnnotationsBySession.containsKey("s1"))
            assertTrue(vm.uiState.value.pairedClientsByHost.containsKey("h2"))
            assertTrue(vm.uiState.value.officeToolchainByHost.containsKey("h2"))

            // 1. deleteSession prunes s1 entries.
            vm.deleteSession("s1")
            assertFalse(vm.uiState.value.nonPlanAccessModeBySession.containsKey("s1"))
            assertFalse(vm.uiState.value.pendingAnnotationsBySession.containsKey("s1"))
            assertFalse(vm.uiState.value.sessionDrafts.containsKey("s1"))

            // 2. archiveSession(true) prunes s2 entries.
            vm.archiveSession("s2", archived = true)
            assertFalse(vm.uiState.value.nonPlanAccessModeBySession.containsKey("s2"))
            assertFalse(vm.uiState.value.pendingAnnotationsBySession.containsKey("s2"))
            assertFalse(vm.uiState.value.sessionDrafts.containsKey("s2"))

            // 3. removeHost prunes h2 host maps and h2 session entries.
            vm.removeHost("h2")
            assertFalse(vm.uiState.value.pairedClientsByHost.containsKey("h2"))
            assertFalse(vm.uiState.value.officeToolchainByHost.containsKey("h2"))
            assertFalse(vm.uiState.value.nonPlanAccessModeBySession.containsKey("s3"))
            assertFalse(vm.uiState.value.pendingAnnotationsBySession.containsKey("s3"))
            assertFalse(vm.uiState.value.sessionDrafts.containsKey("s3"))

            // 4. setDemoMode(true) clears stale live host/session UI caches in attachClient.
            assertTrue(vm.uiState.value.pairedClientsByHost.containsKey("h1"))
            assertTrue(vm.uiState.value.officeToolchainByHost.containsKey("h1"))
            vm.setDemoMode(true)
            assertTrue(vm.uiState.value.pairedClientsByHost.isEmpty())
            assertTrue(vm.uiState.value.officeToolchainByHost.isEmpty())
            assertTrue(vm.uiState.value.nonPlanAccessModeBySession.isEmpty())
            assertTrue(vm.uiState.value.pendingAnnotationsBySession.isEmpty())

            vm.close()
        }

    @Test
    fun `SkeinAppViewModel applyBridgeState preserves on-demand worktreeFiles pruned to active worktrees and capped at 8`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "h1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val project = Project(id = "p1", hostId = "h1", name = "skein")
            val worktrees = (1..10).map { idx ->
                WorktreeInfo(id = "wt-$idx", projectId = "p1", branch = "branch-$idx")
            }
            val client = OomTestClient(
                StateSnapshot(
                    hosts = listOf(host),
                    projects = listOf(project),
                    worktrees = mapOf("p1" to worktrees),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // Fetch 10 worktrees on demand -> LRU cap must retain only the 8 most recent (wt-3..wt-10).
            for (idx in 1..10) {
                vm.refreshWorktreeFiles("h1", "wt-$idx")
            }
            assertEquals(SkeinAppViewModel.MAX_CACHED_WORKTREE_FILES_MAPS, vm.uiState.value.worktreeFiles.size)
            assertFalse(vm.uiState.value.worktreeFiles.containsKey("wt-1"))
            assertFalse(vm.uiState.value.worktreeFiles.containsKey("wt-2"))
            assertTrue(vm.uiState.value.worktreeFiles.containsKey("wt-3"))
            assertTrue(vm.uiState.value.worktreeFiles.containsKey("wt-10"))

            // Incoming snapshot omits worktreeFiles (emptyMap) and removes wt-3 -> wt-3 pruned, wt-4..wt-10 preserved!
            client.emitSnapshot { snap ->
                snap.copy(
                    worktrees = mapOf("p1" to worktrees.filterNot { it.id == "wt-3" }),
                    worktreeFiles = emptyMap(),
                )
            }
            assertFalse("Deleted worktree wt-3 must be pruned from worktreeFiles", vm.uiState.value.worktreeFiles.containsKey("wt-3"))
            assertEquals(listOf("wt-10/README.md"), vm.uiState.value.worktreeFiles["wt-10"])
            assertEquals(7, vm.uiState.value.worktreeFiles.size)

            // Also verify table preview row accumulation is capped at MAX_TABLE_PREVIEW_ROWS (2000).
            vm.previewWorkspaceTable("h1", "p1", "wt-10", "reports/huge.xlsx", "Sheet1", offsetRow = 0)
            vm.previewWorkspaceTable("h1", "p1", "wt-10", "reports/huge.xlsx", "Sheet1", offsetRow = 600)
            vm.previewWorkspaceTable("h1", "p1", "wt-10", "reports/huge.xlsx", "Sheet1", offsetRow = 1200)
            vm.previewWorkspaceTable("h1", "p1", "wt-10", "reports/huge.xlsx", "Sheet1", offsetRow = 1800)
            val preview = vm.uiState.value.activeTablePreview
            assertNotNull(preview)
            assertEquals(SkeinAppViewModel.MAX_TABLE_PREVIEW_ROWS, preview!!.rows.size)
            assertTrue("Truncated flag must be true when row cap is hit", preview.truncated)

            vm.close()
        }

    @Test
    fun `trimBridgeSnapshotMemory evicts idle non-kept timelines diffs and files while protecting active sessions`() {
        val sKept = Session(id = "s-kept", worktreeId = "wt-kept", status = ProtocolConstants.SESSION_IDLE)
        val sRunning = Session(id = "s-run", worktreeId = "wt-run", status = ProtocolConstants.SESSION_RUNNING)
        val sWaiting = Session(id = "s-wait", worktreeId = "wt-wait", status = ProtocolConstants.SESSION_WAITING_APPROVAL)
        val sIdle = Session(id = "s-idle", worktreeId = "wt-idle", status = ProtocolConstants.SESSION_IDLE)

        fun heavyTimeline(sid: String) = SessionTimeline(
            sessionId = sid,
            messages = listOf(TimelineMessage(id = "m-$sid", content = "hello $sid")),
            thoughts = listOf(ThoughtBlock(thoughtId = "th-$sid", content = "thinking")),
            toolCalls = listOf(ToolCallState(toolCallId = "tc-$sid", name = "bash")),
            workLog = listOf(WorkLogPayload(entryId = "wl-$sid", title = "edited")),
            activitySummary = ActivitySummary(totalCount = 1),
            turns = mapOf("t-$sid" to TurnSummary(turnId = "t-$sid", completed = true)),
            optimistic = listOf(OptimisticMessage(clientMsgId = "opt-$sid", sessionId = sid, text = "pending")),
            queuedTurns = listOf(QueuedTurn(queueId = "q-$sid", sessionId = sid, prompt = "queued")),
        )

        val snap = StateSnapshot(
            sessions = mapOf(
                sKept.id to sKept,
                sRunning.id to sRunning,
                sWaiting.id to sWaiting,
                sIdle.id to sIdle,
            ),
            timelines = mapOf(
                sKept.id to heavyTimeline(sKept.id),
                sRunning.id to heavyTimeline(sRunning.id),
                sWaiting.id to heavyTimeline(sWaiting.id),
                sIdle.id to heavyTimeline(sIdle.id),
            ),
            diffs = mapOf(
                "wt-kept" to DiffUpdatedPayload(worktreeId = "wt-kept", patch = "diff-kept"),
                "wt-run" to DiffUpdatedPayload(worktreeId = "wt-run", patch = "diff-run"),
                "wt-idle" to DiffUpdatedPayload(worktreeId = "wt-idle", patch = "diff-idle"),
            ),
            worktreeFiles = mapOf(
                "wt-kept" to listOf("Kept.kt"),
                "wt-run" to listOf("Run.kt"),
                "wt-idle" to listOf("Idle.kt"),
            ),
        )

        val result = trimBridgeSnapshotMemory(snap, keepSessionId = sKept.id)
        assertEquals(setOf("s-idle"), result.trimmedSessionIds)

        val keptTl = result.snapshot.timelines["s-kept"]!!
        assertEquals(1, keptTl.messages.size)
        assertFalse(keptTl.timelineIncomplete)

        assertEquals(1, result.snapshot.timelines["s-run"]!!.messages.size)
        assertEquals(1, result.snapshot.timelines["s-wait"]!!.messages.size)

        val idleTl = result.snapshot.timelines["s-idle"]!!
        assertTrue(idleTl.messages.isEmpty())
        assertTrue(idleTl.thoughts.isEmpty())
        assertTrue(idleTl.toolCalls.isEmpty())
        assertTrue(idleTl.workLog.isEmpty())
        assertNull(idleTl.activitySummary)
        assertTrue(idleTl.turns.isEmpty())
        assertTrue(idleTl.timelineIncomplete)
        assertEquals("opt-s-idle", idleTl.optimistic.single().clientMsgId)
        assertEquals("q-s-idle", idleTl.queuedTurns.single().queueId)

        assertEquals("diff-kept", result.snapshot.diffs["wt-kept"]?.patch)
        assertEquals("diff-run", result.snapshot.diffs["wt-run"]?.patch)
        assertEquals("", result.snapshot.diffs["wt-idle"]?.patch)

        assertEquals(listOf("Kept.kt"), result.snapshot.worktreeFiles["wt-kept"])
        assertEquals(listOf("Run.kt"), result.snapshot.worktreeFiles["wt-run"])
        assertFalse(result.snapshot.worktreeFiles.containsKey("wt-idle"))

        val prunedRevs = removeSessionIdsFromRevsJson(
            """{"s-kept":10,"s-run":12,"s-idle":7}""",
            result.trimmedSessionIds,
        )
        assertTrue(prunedRevs.contains("\"s-kept\":10"))
        assertTrue(prunedRevs.contains("\"s-run\":12"))
        assertFalse(prunedRevs.contains("s-idle"))
        assertEquals("", removeSessionIdsFromRevsJson("""{"s-idle":7}""", setOf("s-idle")))
    }

    @Test
    fun `GomobileBridgeClient trimMemory frees non-kept timelines immediately and resets revision tracking`() =
        runTest(UnconfinedTestDispatcher()) {
            val testDispatcher = UnconfinedTestDispatcher(testScheduler)
            val client = GomobileBridgeClient(
                ioDispatcher = testDispatcher,
                snapshotDispatcher = testDispatcher,
            )
            try {
                val host = client.addHostManually(
                    HostInfo(id = "h-trim", name = "trimbox", mode = "local"),
                    token = "tok-trim",
                ).getOrThrow()
                client.connectHost(host.id).getOrThrow()
                val project = client.openProject(host.id, "/tmp/trim-repo").getOrThrow()
                val kept = client.createSession(host.id, project.id, title = "kept").getOrThrow()
                val idle = client.createSession(host.id, project.id, title = "idle").getOrThrow()

                client.startTurn(host.id, kept.id, "kept prompt").getOrThrow()
                client.startTurn(host.id, idle.id, "idle prompt").getOrThrow()
                client.refreshSnapshot().getOrThrow()

                assertEquals(1, client.state.value.snapshot.timelines[kept.id]?.messages?.size)
                assertEquals(1, client.state.value.snapshot.timelines[idle.id]?.messages?.size)

                client.seedStoredRevsForTest("""{"${kept.id}":5,"${idle.id}":8}""")
                client.trimMemory(keepSessionId = kept.id)

                val keptAfter = client.state.value.snapshot.timelines[kept.id]
                val idleAfter = client.state.value.snapshot.timelines[idle.id]
                assertNotNull(keptAfter)
                assertNotNull(idleAfter)
                assertEquals(1, keptAfter!!.messages.size)
                assertFalse(keptAfter.timelineIncomplete)
                assertTrue(idleAfter!!.messages.isEmpty())
                assertTrue(idleAfter.timelineIncomplete)

                val revsAfter = client.storedRevsJsonForTest()
                assertTrue("Expected kept session revision preserved", revsAfter.contains("\"${kept.id}\":5"))
                assertFalse("Expected trimmed session revision removed", revsAfter.contains(idle.id))
            } finally {
                client.close()
            }
        }
}
