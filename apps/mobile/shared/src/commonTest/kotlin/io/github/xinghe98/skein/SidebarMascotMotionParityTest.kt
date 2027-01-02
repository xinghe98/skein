package io.github.xinghe98.skein

import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.SessionCardMascotMotion
import io.github.xinghe98.skein.protocol.SessionCardStatusDot
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.resolveSessionCardMascotMotion
import io.github.xinghe98.skein.protocol.sessionCardToolActive
import io.github.xinghe98.skein.protocol.sessionTimelineHasOpenToolStep
import io.github.xinghe98.skein.ui.components.MASCOT_WORKING_STAGE_BOB_PERIOD_MS
import io.github.xinghe98.skein.ui.components.MascotStartingButtonSize
import io.github.xinghe98.skein.ui.components.MascotStartingChipSize
import io.github.xinghe98.skein.ui.components.MascotStartingInlineSize
import io.github.xinghe98.skein.ui.components.MascotStartingStageCompactSize
import io.github.xinghe98.skein.ui.components.MascotStartingStageSize
import io.github.xinghe98.skein.ui.components.SIDEBAR_MASCOT_FRAME_COUNT
import io.github.xinghe98.skein.ui.components.SIDEBAR_WORKING_FRAME_MS
import io.github.xinghe98.skein.ui.components.mascotWorkingLoaderFrameIndex
import io.github.xinghe98.skein.ui.components.mascotWorkingLoaderVerticalBobDp
import io.github.xinghe98.skein.ui.components.sidebarMascotSpriteAnimationEnabled
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.sin
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/**
 * Layer 1 parity for the sidebar mascot motion (typing while replying vs. full-body bounce while
 * running tools). Mirrors Go `internal/client/sidebar_group_test.go`
 * (`TestResolveSessionCardMascotMotion`, `TestSessionCardToolActive`,
 * `TestSessionTimelineHasOpenToolStep`) case-for-case.
 */
class SidebarMascotMotionParityTest {

    @Test
    fun `resolveSessionCardMascotMotion matches Go priority`() {
        val cases = listOf(
            Triple(SessionCardStatusDot.WORKING, false, SessionCardMascotMotion.TYPING),
            Triple(SessionCardStatusDot.WORKING, true, SessionCardMascotMotion.BOUNCE),
            Triple(SessionCardStatusDot.NEEDS_INPUT, false, SessionCardMascotMotion.BOUNCE),
            Triple(SessionCardStatusDot.NEEDS_INPUT, true, SessionCardMascotMotion.BOUNCE),
            Triple(SessionCardStatusDot.COMPLETED_UNREAD, true, SessionCardMascotMotion.NONE),
            Triple(SessionCardStatusDot.NONE, false, SessionCardMascotMotion.NONE),
        )
        for ((dot, toolActive, want) in cases) {
            assertEquals(want, resolveSessionCardMascotMotion(dot, toolActive), "motion($dot, toolActive=$toolActive)")
        }
    }

    @Test
    fun `sprite clock stays off when animations are gated or motion is reduced`() {
        assertFalse(sidebarMascotSpriteAnimationEnabled(reducedMotion = true, animationsActive = true))
        assertFalse(sidebarMascotSpriteAnimationEnabled(reducedMotion = false, animationsActive = false))
        assertEquals(true, sidebarMascotSpriteAnimationEnabled(reducedMotion = false, animationsActive = true))
    }

    @Test
    fun `sessionCardToolActive combines timeline presence and delegated subagents like Go`() {
        data class Case(
            val name: String,
            val timeline: Boolean,
            val presenceTool: String,
            val selfRunning: Boolean,
            val subagentCount: Int,
            val want: Boolean,
        )
        val cases = listOf(
            Case("replying", false, "", true, 0, false),
            Case("timeline tool", true, "", true, 0, true),
            Case("presence tool", false, " bash ", true, 0, true),
            Case("blank presence", false, "   ", true, 0, false),
            Case("delegated to subagents only", false, "", false, 2, true),
            Case("self running with subagents", false, "", true, 2, false),
            Case("idle", false, "", false, 0, false),
        )
        for (c in cases) {
            assertEquals(
                c.want,
                sessionCardToolActive(c.timeline, c.presenceTool, c.selfRunning, c.subagentCount),
                c.name,
            )
        }
    }

    @Test
    fun `sessionTimelineHasOpenToolStep only counts in-flight steps on open turns like Go`() {
        assertFalse(sessionTimelineHasOpenToolStep(null))
        val doneTurn = mapOf("t1" to TurnSummary(turnId = "t1", completed = true))
        val openTurns = mapOf(
            "t1" to TurnSummary(turnId = "t1", completed = true),
            "t2" to TurnSummary(turnId = "t2"),
        )
        val cases = listOf(
            Triple("no tools (plain reply)", SessionTimeline(turns = openTurns), false),
            Triple(
                "running tool on open turn",
                SessionTimeline(
                    turns = openTurns,
                    toolCalls = listOf(ToolCallState(turnId = "t1", status = "done"), ToolCallState(turnId = "t2", status = "running")),
                ),
                true,
            ),
            Triple(
                "finished tools on open turn (reply streaming after tools)",
                SessionTimeline(
                    turns = openTurns,
                    toolCalls = listOf(ToolCallState(turnId = "t2", status = "done"), ToolCallState(turnId = "t2", status = "failed")),
                ),
                false,
            ),
            Triple(
                "stale unterminated tool on completed turn",
                SessionTimeline(turns = doneTurn, toolCalls = listOf(ToolCallState(turnId = "t1", status = "running"))),
                false,
            ),
            Triple(
                "empty status on known open turn",
                SessionTimeline(turns = openTurns, toolCalls = listOf(ToolCallState(turnId = "t2"))),
                true,
            ),
            Triple(
                "empty status without turn metadata",
                SessionTimeline(toolCalls = listOf(ToolCallState(name = "legacy"))),
                false,
            ),
            Triple(
                "running work-log step",
                SessionTimeline(turns = openTurns, workLog = listOf(WorkLogPayload(turnId = "t2", kind = "command", status = "running"))),
                true,
            ),
            Triple(
                "older completed turn stops scan",
                SessionTimeline(
                    turns = openTurns,
                    toolCalls = listOf(
                        ToolCallState(turnId = "", status = "running"),
                        ToolCallState(turnId = "t1", status = "done"),
                        ToolCallState(turnId = "t2", status = "done"),
                    ),
                ),
                false,
            ),
        )
        for ((name, tl, want) in cases) {
            assertEquals(want, sessionTimelineHasOpenToolStep(tl), name)
        }
    }

    @Test
    fun `mascot working loader size constants and period match desktop 1 to 1`() {
        assertEquals(1120L, MASCOT_WORKING_STAGE_BOB_PERIOD_MS)
        assertEquals(SIDEBAR_WORKING_FRAME_MS * SIDEBAR_MASCOT_FRAME_COUNT * 2L, MASCOT_WORKING_STAGE_BOB_PERIOD_MS)
        assertEquals(76.dp, MascotStartingStageSize)
        assertEquals(48.dp, MascotStartingStageCompactSize)
        assertEquals(20.dp, MascotStartingInlineSize)
        assertEquals(18.dp, MascotStartingChipSize)
        assertEquals(22.dp, MascotStartingButtonSize)
    }

    @Test
    fun `mascotWorkingLoaderFrameIndex cycles at 140ms and freezes on frame 0 under reducedMotion`() {
        val steps = listOf(
            -50L to 0,
            0L to 0,
            139L to 0,
            140L to 1,
            279L to 1,
            280L to 2,
            419L to 2,
            420L to 3,
            559L to 3,
            560L to 0,
            700L to 1,
            1120L to 0,
        )
        for ((ms, expected) in steps) {
            assertEquals(
                expected,
                mascotWorkingLoaderFrameIndex(elapsedMillis = ms, reducedMotion = false),
                "frame @ ${ms}ms",
            )
            assertEquals(
                0,
                mascotWorkingLoaderFrameIndex(elapsedMillis = ms, reducedMotion = true),
                "reducedMotion frame @ ${ms}ms",
            )
        }
    }

    @Test
    fun `mascotWorkingLoaderVerticalBobDp matches stage float and compact bounce curves`() {
        fun assertNear(expected: Float, actual: Float, label: String, eps: Float = 1e-4f) {
            assertTrue(
                abs(expected - actual) <= eps,
                "$label: expected $expected ± $eps, got $actual",
            )
        }

        // Reduced motion always zeros vertical bob across stage and compact sizes
        for (size in listOf(16f, 18f, 20f, 22f, 40f, 48f, 76f, 100f)) {
            for (ms in listOf(-100L, 0L, 70L, 280L, 560L, 840L, 1120L)) {
                assertNear(
                    0f,
                    mascotWorkingLoaderVerticalBobDp(sizeDp = size, elapsedMillis = ms, reducedMotion = true),
                    "reducedMotion size=$size @ ${ms}ms",
                )
            }
        }

        // Stage sizes (>= 40dp): gentle 1.12s sine float with amplitude clamped in [1.2, 2.2]
        val stageExpectedAmps = listOf(
            40f to 1.2f, // 40 * 0.028 = 1.12 -> clamped to 1.2
            48f to (48.0 * 0.028).toFloat(), // 1.344
            76f to (76.0 * 0.028).toFloat(), // 2.128
            100f to 2.2f, // 100 * 0.028 = 2.8 -> clamped to 2.2
        )
        for ((size, amp) in stageExpectedAmps) {
            assertNear(0f, mascotWorkingLoaderVerticalBobDp(size, 0L, false), "stage $size @ 0ms")
            assertNear(amp, mascotWorkingLoaderVerticalBobDp(size, 280L, false), "stage $size @ 280ms peak")
            assertNear(0f, mascotWorkingLoaderVerticalBobDp(size, 560L, false), "stage $size @ 560ms mid")
            assertNear(-amp, mascotWorkingLoaderVerticalBobDp(size, 840L, false), "stage $size @ 840ms trough")
            assertNear(0f, mascotWorkingLoaderVerticalBobDp(size, 1120L, false), "stage $size @ 1120ms wrap")
            val midSample = (amp * sin((0.17 / 1.12) * 2.0 * PI)).toFloat()
            assertNear(midSample, mascotWorkingLoaderVerticalBobDp(size, 170L, false), "stage $size @ 170ms")
        }

        // Compact/inline sizes (< 40dp): brisk 0.28s bounce with 0.55dp amplitude
        for (size in listOf(16f, 18f, 20f, 22f, 39.9f)) {
            assertNear(0f, mascotWorkingLoaderVerticalBobDp(size, 0L, false), "compact $size @ 0ms")
            assertNear(0.55f, mascotWorkingLoaderVerticalBobDp(size, 70L, false), "compact $size @ 70ms peak")
            assertNear(0f, mascotWorkingLoaderVerticalBobDp(size, 140L, false), "compact $size @ 140ms mid")
            assertNear(-0.55f, mascotWorkingLoaderVerticalBobDp(size, 210L, false), "compact $size @ 210ms trough")
            assertNear(0f, mascotWorkingLoaderVerticalBobDp(size, 560L, false), "compact $size @ 560ms wrap")
        }
    }
}
