package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.mergePartialBridgeSnapshot
import io.github.xinghe98.skein.bridge.parsePairingPreviewBundleJson
import io.github.xinghe98.skein.platform.decodeInlineAttachmentImageBytes
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MobileDeltaMergeContractTest {

    @Test
    fun mergePartialAppliesContentAppendsThenIdOverlayAndKeepsStreamingBarrier() {
        val previous = snapshot(
            SessionTimeline(
                sessionId = SID,
                messages = listOf(
                    TimelineMessage(id = "m1", seq = 1, content = "hello"),
                    TimelineMessage(id = "m3", seq = 3, content = "partial", streaming = true),
                ),
                thoughts = listOf(
                    ThoughtBlock(thoughtId = "t1", seq = 1, content = "old", completed = true),
                ),
            ),
        )
        val incoming = snapshot(
            SessionTimeline(
                sessionId = SID,
                messages = listOf(
                    TimelineMessage(id = "m1", seq = 1, content = "hello!"),
                    TimelineMessage(id = "m2", seq = 2, content = "mid"),
                ),
                thoughts = listOf(
                    ThoughtBlock(thoughtId = "t2", seq = 2, content = "next", completed = true),
                ),
                messagesDeltaOnly = true,
                thoughtsDeltaOnly = true,
                contentAppends = mapOf("m3" to " more", "m1" to " IGNORED"),
            ),
        )

        val merged = mergePartialBridgeSnapshot(previous, incoming, changedSessionIds = setOf(SID))
        val timeline = merged.snapshot.timelines.getValue(SID)

        assertFalse(merged.needsFullTimelineBackfill)
        assertEquals(listOf("m1", "m2", "m3"), timeline.messages.map { it.id })
        assertEquals(listOf("hello!", "mid", "partial more"), timeline.messages.map { it.content })
        assertEquals(listOf(false, false, true), timeline.messages.map { it.streaming })
        assertEquals(listOf("t1", "t2"), timeline.thoughts.map { it.thoughtId })
        assertEquals("old", timeline.thoughts[0].content)
        assertEquals("next", timeline.thoughts[1].content)
        assertFalse(timeline.messagesDeltaOnly)
        assertFalse(timeline.thoughtsDeltaOnly)
        assertTrue(timeline.contentAppends.isEmpty())
    }

    @Test
    fun contentAppendsOnlySplicesExistingIdsAndMarksStreaming() {
        val previous = snapshot(
            SessionTimeline(
                sessionId = SID,
                messages = listOf(TimelineMessage(id = "m1", seq = 1, content = "abc", streaming = false)),
            ),
        )
        val incoming = snapshot(
            SessionTimeline(
                sessionId = SID,
                contentAppends = mapOf("m1" to "def", "missing" to "nope"),
            ),
        )

        val timeline = mergePartialBridgeSnapshot(previous, incoming, setOf(SID))
            .snapshot.timelines.getValue(SID)
        assertEquals(1, timeline.messages.size)
        assertEquals("abcdef", timeline.messages.single().content)
        assertTrue(timeline.messages.single().streaming)
        assertTrue(timeline.contentAppends.isEmpty())
    }

    @Test
    fun thoughtsDeltaOnlyMergesByThoughtIdAndPreservesOrder() {
        val previous = snapshot(
            SessionTimeline(
                sessionId = SID,
                thoughts = listOf(
                    ThoughtBlock(thoughtId = "t1", seq = 1, content = "a", completed = true),
                    ThoughtBlock(thoughtId = "t3", seq = 3, content = "open", completed = false),
                ),
            ),
        )
        val incoming = snapshot(
            SessionTimeline(
                sessionId = SID,
                thoughts = listOf(
                    ThoughtBlock(thoughtId = "t1", seq = 1, content = "a2", completed = true),
                    ThoughtBlock(thoughtId = "t2", seq = 2, content = "b", completed = true),
                ),
                thoughtsDeltaOnly = true,
            ),
        )

        val thoughts = mergePartialBridgeSnapshot(previous, incoming, setOf(SID))
            .snapshot.timelines.getValue(SID)
            .thoughts
        assertEquals(listOf("t1", "t2", "t3"), thoughts.map { it.thoughtId })
        assertEquals(listOf("a2", "b", "open"), thoughts.map { it.content })
    }

    @Test
    fun nonDeltaTimelineReplacesPreviousAndClearsFlags() {
        val previous = snapshot(
            SessionTimeline(
                sessionId = SID,
                messages = listOf(
                    TimelineMessage(id = "old", seq = 1, content = "keep-me"),
                    TimelineMessage(id = "stream", seq = 2, content = "tail", streaming = true),
                ),
            ),
        )
        val incoming = snapshot(
            SessionTimeline(
                sessionId = SID,
                messages = listOf(TimelineMessage(id = "fresh", seq = 9, content = "replaced")),
            ),
        )

        val timeline = mergePartialBridgeSnapshot(previous, incoming, setOf(SID))
            .snapshot.timelines.getValue(SID)
        assertEquals(listOf("fresh"), timeline.messages.map { it.id })
        assertEquals("replaced", timeline.messages.single().content)
        assertFalse(timeline.messagesDeltaOnly)
        assertFalse(timeline.thoughtsDeltaOnly)
        assertTrue(timeline.contentAppends.isEmpty())
    }

    @Test
    fun deltaWithoutPreviousBaseKeepsIncomingAndRequestsFullBackfill() {
        val incoming = snapshot(
            SessionTimeline(
                sessionId = SID,
                messages = listOf(TimelineMessage(id = "m1", seq = 1, content = "only")),
                messagesDeltaOnly = true,
                contentAppends = mapOf("m1" to " lost"),
            ),
        )

        val merged = mergePartialBridgeSnapshot(StateSnapshot(), incoming, setOf(SID))
        val timeline = merged.snapshot.timelines.getValue(SID)
        assertTrue(merged.needsFullTimelineBackfill)
        assertEquals("only", timeline.messages.single().content)
        assertFalse(timeline.messagesDeltaOnly)
        assertTrue(timeline.contentAppends.isEmpty())
    }

    @Test
    fun parsePairingPreviewBundleJsonAcceptsDirectWssAndRejectsBareCodeOrBadSchema() {
        val ok = parsePairingPreviewBundleJson(
            """
            {
              "schema_version": "v1",
              "host_name": "stub-box",
              "wss_url": "wss://100.84.12.9:49280/ws",
              "one_time_code": "SKN-1234-5678"
            }
            """.trimIndent(),
        )
        assertTrue(ok.isSuccess)
        assertEquals("stub-box", ok.getOrThrow().hostName)

        assertTrue(parsePairingPreviewBundleJson("SKN-1234-5678").isFailure)
        assertTrue(
            parsePairingPreviewBundleJson(
                """{"schema_version":"v0","host_name":"box","wss_url":"wss://example/ws"}""",
            ).isFailure,
        )
        assertTrue(
            parsePairingPreviewBundleJson(
                """{"schema_version":"${ProtocolConstants.SCHEMA_VERSION}","host_name":"","wss_url":"wss://example/ws"}""",
            ).isFailure,
        )
    }

    @Test
    fun decodeInlineAttachmentImageBytesRejectsOversizedPayloadWithoutDecoding() {
        assertNull(decodeInlineAttachmentImageBytes("A".repeat(14_000_001)))
        val png = decodeInlineAttachmentImageBytes("  iVBORw0KGgo=  ")
        assertTrue(png != null && png.size >= 4)
        assertEquals(0x89, png!![0].toInt() and 0xFF)
        assertNull(
            decodeInlineAttachmentImageBytes(
                "data:image/png;base64," + "A".repeat(14_000_001),
            ),
        )
    }

    private fun snapshot(timeline: SessionTimeline): StateSnapshot =
        StateSnapshot(
            sessions = mapOf(timeline.sessionId to Session(id = timeline.sessionId)),
            timelines = mapOf(timeline.sessionId to timeline),
        )

    private companion object {
        const val SID = "sess-1"
    }
}
