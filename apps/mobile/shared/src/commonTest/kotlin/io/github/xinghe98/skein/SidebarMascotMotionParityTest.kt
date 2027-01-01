package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.SessionCardMascotMotion
import io.github.xinghe98.skein.protocol.SessionCardStatusDot
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.resolveSessionCardMascotMotion
import io.github.xinghe98.skein.protocol.sessionCardToolActive
import io.github.xinghe98.skein.ui.components.sidebarMascotSpriteAnimationEnabled
import io.github.xinghe98.skein.protocol.sessionTimelineHasOpenToolStep
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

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
}
