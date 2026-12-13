package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.SingleFlightSnapshotExecutor
import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.util.concurrent.atomic.AtomicInteger

class AndroidOomHardeningTest {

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
}
