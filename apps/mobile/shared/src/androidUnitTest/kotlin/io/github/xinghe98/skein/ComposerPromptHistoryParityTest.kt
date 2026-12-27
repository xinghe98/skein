package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PromptHistoryNavigator
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.QueuedTurn
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.collectSessionPromptHistory
import io.github.xinghe98.skein.protocol.normalizePromptHistory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ComposerPromptHistoryParityTest {

    @Test
    fun normalizeAndCollectSessionPromptHistoryMatchesGoRules() {
        val normalized = normalizePromptHistory(
            listOf("  ", "first prompt", "first prompt", "second\nprompt", "  first prompt  "),
            listOf("first prompt", "queued prompt"),
            listOf("queued prompt", "optimistic prompt"),
        )
        assertEquals(
            listOf("first prompt", "second\nprompt", "first prompt", "queued prompt", "optimistic prompt"),
            normalized,
        )
        assertTrue(normalizePromptHistory(listOf("", "   \n\t ")).isEmpty())

        val timeline = SessionTimeline(
            sessionId = "s-1",
            messages = listOf(
                TimelineMessage(id = "m1", role = ProtocolConstants.ROLE_USER, content = "hello"),
                TimelineMessage(id = "m2", role = ProtocolConstants.ROLE_ASSISTANT, content = "hi"),
                TimelineMessage(id = "m3", role = ProtocolConstants.ROLE_USER, content = "hello"),
                TimelineMessage(id = "m4", role = ProtocolConstants.ROLE_USER, content = "check tests"),
            ),
            optimistic = listOf(
                OptimisticMessage(clientMsgId = "c1", text = "check tests"),
                OptimisticMessage(clientMsgId = "c2", text = "ship it"),
            ),
            queuedTurns = listOf(
                QueuedTurn(queueId = "q1", prompt = "follow up"),
            ),
        )
        assertEquals(
            listOf("hello", "check tests", "ship it", "follow up", "fresh send"),
            collectSessionPromptHistory(timeline, recentSent = listOf("follow up", "fresh send")),
        )
    }

    @Test
    fun navigatorCyclesAndRestoresUnsentDraft() {
        val nav = PromptHistoryNavigator()
        val entries = listOf("first", "second", "third")

        val idleDown = nav.stepDown("draft", 5, 5)
        assertFalse(idleDown.handled)
        assertEquals("draft", idleDown.text)

        val up1 = nav.stepUp(entries, "wip draft", 9, 9)
        assertTrue(up1.handled)
        assertEquals("third", up1.text)
        assertTrue(nav.isBrowsing)

        val up2 = nav.stepUp(entries, up1.text, up1.text.length, up1.text.length)
        assertTrue(up2.handled)
        assertEquals("second", up2.text)

        val up3 = nav.stepUp(entries, up2.text, up2.text.length, up2.text.length)
        assertTrue(up3.handled)
        assertEquals("first", up3.text)

        val clamped = nav.stepUp(entries, up3.text, up3.text.length, up3.text.length)
        assertTrue(clamped.handled)
        assertEquals("first", clamped.text)

        val down1 = nav.stepDown(clamped.text, clamped.text.length, clamped.text.length)
        assertTrue(down1.handled)
        assertEquals("second", down1.text)

        val down2 = nav.stepDown(down1.text, down1.text.length, down1.text.length)
        assertTrue(down2.handled)
        assertEquals("third", down2.text)

        val restored = nav.stepDown(down2.text, down2.text.length, down2.text.length)
        assertTrue(restored.handled)
        assertEquals("wip draft", restored.text)
        assertFalse(nav.isBrowsing)

        val postDown = nav.stepDown(restored.text, restored.text.length, restored.text.length)
        assertFalse(postDown.handled)
        assertEquals("wip draft", postDown.text)
    }

    @Test
    fun navigatorMultilineAndExternalEditGuards() {
        val nav = PromptHistoryNavigator()
        val entries = listOf("older\nmultiline\nprompt", "latest\nmultiline")

        val draft = "line one\nline two"
        assertFalse(nav.stepUp(entries, draft, draft.length, draft.length).handled)

        val recalled = nav.stepUp(entries, draft, 4, 4)
        assertTrue(recalled.handled)
        assertEquals("latest\nmultiline", recalled.text)

        val older = nav.stepUp(entries, recalled.text, recalled.text.length, recalled.text.length)
        assertTrue(older.handled)
        assertEquals("older\nmultiline\nprompt", older.text)

        nav.markCursorMoved()
        val midOffset = "older\nmulti".length
        assertFalse(nav.stepUp(entries, older.text, midOffset, midOffset).handled)
        assertFalse(nav.stepDown(older.text, midOffset, midOffset).handled)

        val lastLineOffset = "older\nmultiline\npro".length
        val forward = nav.stepDown(older.text, lastLineOffset, lastLineOffset)
        assertTrue(forward.handled)
        assertEquals("latest\nmultiline", forward.text)

        // Selection guard.
        assertFalse(nav.stepUp(entries, forward.text, 0, 3).handled)

        // External edit exits browsing cleanly without clobbering edits on Down.
        val edited = "latest\nmultiline edited"
        val afterEditDown = nav.stepDown(edited, edited.length, edited.length)
        assertFalse(afterEditDown.handled)
        assertFalse(nav.isBrowsing)
        assertEquals(edited, afterEditDown.text)
    }
}
