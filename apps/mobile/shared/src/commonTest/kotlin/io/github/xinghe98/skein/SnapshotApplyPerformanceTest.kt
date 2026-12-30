package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.state.SkeinAppViewModel
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class SnapshotApplyPerformanceTest {

    private val stat = listOf(DiffFileStat(path = "a.kt", status = "M", additions = 10, deletions = 2))

    private fun diff(patch: String) = DiffUpdatedPayload(
        worktreeId = "wt",
        patch = patch,
        files = stat,
        totalAdditions = 10,
        totalDeletions = 2,
    )

    @Test
    fun mergeBoundedDiffsStopsCountingPastRemainingBudgetAndUsesTrueUtf8Bytes() {
        val asciiPatch = "a".repeat(150) // 150 UTF-8 bytes
        val cjkPatch = "中".repeat(40)   // 40 UTF-16 chars, 120 UTF-8 bytes

        val previous = mapOf(
            "wt-cjk" to diff(cjkPatch),
            "wt-ascii" to diff(asciiPatch),
        )
        val incoming = mapOf(
            "wt-cjk" to diff(""),
            "wt-ascii" to diff(""),
        )

        val merged = SkeinAppViewModel.mergeBoundedDiffs(
            previousDiffs = previous,
            incomingDiffs = incoming,
            priorityKeys = linkedSetOf("wt-ascii", "wt-cjk"),
            maxCarriedPatchBytes = 200,
        )
        assertEquals(asciiPatch, merged["wt-ascii"]?.patch)
        assertEquals("", merged["wt-cjk"]?.patch)
        val totalRetainedBytes = merged.values.sumOf { SkeinAppViewModel.utf8ByteLength(it.patch) }
        assertTrue(totalRetainedBytes <= 200)
    }

    @Test
    fun mergeBoundedDiffsRetainsCjkCandidateWhenByteBudgetSuffices() {
        val cjkPatch = "中".repeat(40) // 120 UTF-8 bytes
        val merged = SkeinAppViewModel.mergeBoundedDiffs(
            previousDiffs = mapOf("wt-cjk" to diff(cjkPatch)),
            incomingDiffs = mapOf("wt-cjk" to diff("")),
            priorityKeys = setOf("wt-cjk"),
            maxCarriedPatchBytes = 120,
        )
        assertEquals(cjkPatch, merged["wt-cjk"]?.patch)
    }
}
