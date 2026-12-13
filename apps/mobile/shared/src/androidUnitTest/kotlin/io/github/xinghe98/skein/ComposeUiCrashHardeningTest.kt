package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.AutocompleteTrigger
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.screens.TIMELINE_BOTTOM_ANCHOR_KEY
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.computeCacheHitPercent
import io.github.xinghe98.skein.ui.screens.ensureUniqueTimelineDisplayKeys
import io.github.xinghe98.skein.ui.screens.pty.AnsiScreenBuffer
import io.github.xinghe98.skein.ui.screens.replaceAutocompleteToken
import io.github.xinghe98.skein.ui.screens.review.EditablePlanRowsState
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ComposeUiCrashHardeningTest {

    @Test
    fun ansiScreenBufferClampsMaxIntCursorMovementWithoutOverflow() {
        val bufRight = AnsiScreenBuffer(initialCols = 80, initialRows = 24)
        bufRight.feed("\u001b[1;2H\u001b[2147483647CX")
        assertEquals(0, bufRight.cursorRow)
        assertEquals(79, bufRight.cursorCol)
        val rightLines = bufRight.snapshotLines()
        assertEquals(1, rightLines.size)
        assertTrue(rightLines[0].plainText.endsWith("X"))

        val bufDown = AnsiScreenBuffer(initialCols = 80, initialRows = 24)
        bufDown.feed("\u001b[2;1H\u001b[2147483647BY")
        assertEquals(23, bufDown.cursorRow)
        val downLines = bufDown.snapshotLines()
        assertEquals(24, downLines.size)
        assertEquals("Y", downLines[23].plainText)

        val bufHugeDigits = AnsiScreenBuffer(initialCols = 40, initialRows = 12)
        bufHugeDigits.feed("\u001b[6;6H\u001b[999999999999999999A\u001b[999999999999999999DZ")
        assertEquals(0, bufHugeDigits.cursorRow)
        assertEquals(1, bufHugeDigits.cursorCol)
        assertEquals("Z", bufHugeDigits.snapshotLines().first().plainText)
    }

    @Test
    fun buildInterleavedTimelineItemsProducesUniqueKeysForDuplicateTurnIdsAndPeerMessages() {
        val timeline = SessionTimeline(
            sessionId = "sess-1",
            messages = listOf(
                TimelineMessage(
                    id = "msg-u1",
                    seq = 1L,
                    turnId = "turn-running",
                    role = ProtocolConstants.ROLE_USER,
                    content = "First prompt",
                ),
                TimelineMessage(
                    id = "msg-u1",
                    seq = 1L,
                    turnId = "turn-running",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Duplicate ID & running turn prompt",
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-1",
                    seq = 2L,
                    turnId = "turn-running",
                    content = "Thinking...",
                    completed = false,
                ),
            ),
            peerMessages = listOf(
                PeerMessage(
                    id = "peer-dup",
                    fromSessionId = "sess-2",
                    toSessionId = "sess-1",
                    body = "First peer ping",
                    deliveredSeq = 3L,
                ),
                PeerMessage(
                    id = "peer-dup",
                    fromSessionId = "sess-3",
                    toSessionId = "sess-1",
                    body = "Colliding peer ping ID",
                    deliveredSeq = 4L,
                ),
            ),
            optimistic = listOf(
                OptimisticMessage(clientMsgId = "opt-same", text = "A"),
                OptimisticMessage(clientMsgId = "opt-same", text = "B"),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )

        val keys = items.map { it.key }
        assertTrue(keys.isNotEmpty())
        assertTrue(keys.all { it.isNotBlank() })
        assertEquals(keys.size, keys.toSet().size, "Expected all timeline LazyColumn keys to be unique: $keys")
        assertFalse(TIMELINE_BOTTOM_ANCHOR_KEY in keys)
    }

    @Test
    fun ensureUniqueTimelineDisplayKeysRewritesBlankReservedAndDuplicateKeys() {
        val msg = TimelineMessage(id = "m1", role = ProtocolConstants.ROLE_USER, content = "hi")
        val raw = listOf(
            TimelineDisplayItem.UserTurnItem(key = "", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "u-m1-1", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "u-m1-1", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "u-m1-1#dup1", message = msg),
            TimelineDisplayItem.UserTurnItem(key = TIMELINE_BOTTOM_ANCHOR_KEY, message = msg),
        )

        val sanitized = ensureUniqueTimelineDisplayKeys(raw)
        val keys = sanitized.map { it.key }
        assertEquals(5, keys.size)
        assertTrue(keys.all { it.isNotBlank() })
        assertEquals(5, keys.toSet().size, "Expected unique sanitized keys: $keys")
        assertFalse(TIMELINE_BOTTOM_ANCHOR_KEY in keys)
    }

    @Test
    fun replaceAutocompleteTokenGuardsStaleExitTapAndConcurrentImeEdits() {
        val staleNoneTrigger = AutocompleteTrigger(
            kind = AutocompleteKind.NONE,
            query = "",
            tokenStart = 0,
            tokenEnd = 0,
        )
        assertNull(
            replaceAutocompleteToken(
                composerText = "Keep my whole prompt intact ",
                activeTrigger = staleNoneTrigger,
                replacement = "",
            ),
        )

        val staleLongBounds = AutocompleteTrigger(
            kind = AutocompleteKind.FILES,
            query = "readme",
            tokenStart = 25,
            tokenEnd = 32,
        )
        assertEquals(
            "Hi",
            replaceAutocompleteToken(
                composerText = "Hi",
                activeTrigger = staleLongBounds,
                replacement = "",
            ),
        )

        val midTextTrigger = AutocompleteTrigger(
            kind = AutocompleteKind.FILES,
            query = "q3",
            tokenStart = 6,
            tokenEnd = 9,
        )
        assertEquals(
            "Check @\"docs/Q3 Report.xlsx\"  please",
            replaceAutocompleteToken(
                composerText = "Check @q3 please",
                activeTrigger = midTextTrigger,
                replacement = "@\"docs/Q3 Report.xlsx\" ",
            ),
        )
    }

    @Test
    fun editablePlanRowsStateAssignsUniqueKeysAndIgnoresLateImeFlushAfterDelete() {
        val duplicateIdSteps = listOf(
            PlanStep(id = "dup-id", title = "First", status = ProtocolConstants.PLAN_PENDING),
            PlanStep(id = "dup-id", title = "Second", status = ProtocolConstants.PLAN_PENDING),
            PlanStep(id = "", title = "Third (blank id)", status = ProtocolConstants.PLAN_PENDING),
        )

        var state = EditablePlanRowsState().resetFrom(duplicateIdSteps)
        val uids = state.rows.map { it.uid }
        assertEquals(3, uids.toSet().size, "Expected distinct row UIDs despite duplicate/blank PlanStep.id")

        val deletedLastUid = state.rows.last().uid
        state = state.delete(deletedLastUid)
        assertEquals(2, state.rows.size)

        // Late Android IME finishComposingText / rapid double-tap callbacks on the deleted row must be safe no-ops
        state = state.updateTitle(deletedLastUid, "Late IME composing flush")
        state = state.cycleStatus(deletedLastUid)
        state = state.moveUp(deletedLastUid)
        state = state.moveDown(deletedLastUid)
        state = state.delete(deletedLastUid)

        assertEquals(listOf("First", "Second"), state.steps.map { it.title })
    }

    @Test
    fun buildUniqueLazyKeysAndUsageCachePercentHandleCollisionsAndNaN() {
        val diffPaths = listOf("src/Link.kt", "src/Link.kt", "", "all-files")
        val keys = buildUniqueLazyKeys(diffPaths, reservedKeys = setOf("all-files")) { idx, path ->
            path.ifBlank { "diff-file-$idx" }
        }
        assertEquals("src/Link.kt", keys[0])
        assertEquals(4, keys.toSet().size)
        assertFalse("all-files" in keys)

        assertEquals(0, computeCacheHitPercent(Double.NaN))
        assertEquals(0, computeCacheHitPercent(Double.NEGATIVE_INFINITY))
        assertEquals(0, computeCacheHitPercent(Double.POSITIVE_INFINITY))
        assertEquals(42, computeCacheHitPercent(0.424))
    }
}
