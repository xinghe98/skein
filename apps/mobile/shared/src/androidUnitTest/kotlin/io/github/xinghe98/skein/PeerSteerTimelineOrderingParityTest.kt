package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.ui.components.resolvePeerCoupling
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.computeTimelineContentFingerprint
import io.github.xinghe98.skein.platform.IsoTimeParser
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PeerSteerTimelineOrderingParityTest {

    @Test
    fun `mid-stream peer card anchors above completed assistant reply using lastSeq and updatedAt`() {
        val timeline = SessionTimeline(
            sessionId = "sess-midstream",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Implement parser",
                    timestamp = "2026-12-14T10:00:00Z",
                ),
                TimelineMessage(
                    id = "a1",
                    seq = 2L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_CODEX,
                    content = "Parser implemented and verified.",
                    timestamp = "2026-12-14T10:00:02Z",
                    lastSeq = 10L,
                    updatedAt = "2026-12-14T10:00:45Z",
                ),
            ),
            peerMessages = listOf(
                PeerMessage(
                    id = "pm-mid",
                    projectId = "proj-1",
                    fromSessionId = "sess-peer",
                    fromTitle = "Alpha",
                    fromHarness = ProtocolConstants.HARNESS_OMP,
                    toSessionId = "sess-midstream",
                    kind = ProtocolConstants.PEER_MSG_INFO,
                    body = "Schema frozen on branch feat/schema.",
                    deliveredSeq = 5L,
                    createdAt = "2026-12-14T10:00:15Z",
                ),
            ),
        )

        // 1. UI projection (`buildInterleavedTimelineItems`)
        val uiItems = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = false,
        )
        assertEquals(3, uiItems.size)
        assertTrue(uiItems[0] is TimelineDisplayItem.UserTurnItem)
        val peerItem = uiItems[1] as TimelineDisplayItem.PeerMessageItem
        assertEquals("peer-pm-mid", peerItem.key)
        assertFalse(peerItem.wokeTurn)
        assertFalse(peerItem.steeredTurn)

        val asstItem = uiItems[2] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("asst-turn-sess-midstream-turn-1", asstItem.key)
        assertEquals("a1", asstItem.message?.id)
        // thinkingStartedAtMs remains anchored to start timestamp (T+2s), not updatedAt (T+45s)
        assertEquals(
            IsoTimeParser.parseEpochMillis("2026-12-14T10:00:02Z"),
            asstItem.thinkingStartedAtMs,
        )

        // 2. Shared Layer-1 local presenter rules (`LocalPresenterRules.buildInterleavedTimeline`)
        val presenterItems = LocalPresenterRules.buildInterleavedTimeline(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = false,
        )
        assertEquals(3, presenterItems.size)
        assertEquals(ProtocolConstants.TIMELINE_KIND_USER, presenterItems[0].kind)
        assertEquals(ProtocolConstants.TIMELINE_KIND_PEER, presenterItems[1].kind)
        assertEquals("pm-mid", presenterItems[1].peerMessage?.id)
        assertEquals(ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN, presenterItems[2].kind)
        assertEquals("a1", presenterItems[2].message?.id)

        // 3. Seq-only fallback (empty timestamps) also places mid-stream peer above completed assistant
        val seqOnlyTimeline = timeline.copy(
            messages = timeline.messages.map { it.copy(timestamp = "", updatedAt = "") },
            peerMessages = timeline.peerMessages.map { it.copy(createdAt = "") },
        )
        val seqOnlyUi = buildInterleavedTimelineItems(seqOnlyTimeline, ProtocolConstants.HARNESS_CODEX)
        assertEquals(3, seqOnlyUi.size)
        assertTrue(seqOnlyUi[1] is TimelineDisplayItem.PeerMessageItem)
        assertTrue(seqOnlyUi[2] is TimelineDisplayItem.AssistantTurnBlock)

        val seqOnlyPresenter = LocalPresenterRules.buildInterleavedTimeline(seqOnlyTimeline, ProtocolConstants.HARNESS_CODEX)
        assertEquals(3, seqOnlyPresenter.size)
        assertEquals(ProtocolConstants.TIMELINE_KIND_PEER, seqOnlyPresenter[1].kind)
        assertEquals(ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN, seqOnlyPresenter[2].kind)

        // 4. Content fingerprint invalidates when lastSeq / updatedAt advance on a live assistant message
        val fpBefore = computeTimelineContentFingerprint(
            timeline.copy(
                messages = listOf(
                    timeline.messages[0],
                    timeline.messages[1].copy(lastSeq = 3L, updatedAt = "2026-12-14T10:00:05Z"),
                ),
            ),
        )
        val fpAfter = computeTimelineContentFingerprint(timeline)
        assertNotEquals(fpBefore, fpAfter)
    }

    @Test
    fun `queued-then-woken peer card anchors at wake trigger preserving coupling and turn order`() {
        val wakePrompt = """
            <skein_peer_message id="pm-wake" from="sess-alpha" from_title="Alpha" from_harness="codex" from_branch="feat/alpha" kind="question">
            Can you update the mobile decoder too?
            </skein_peer_message>
        """.trimIndent()

        val timeline = SessionTimeline(
            sessionId = "sess-beta",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Audit timeline ordering",
                    timestamp = "2026-12-14T10:00:00Z",
                ),
                TimelineMessage(
                    id = "a1",
                    seq = 2L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_OPENCODE,
                    content = "Audit finished.",
                    timestamp = "2026-12-14T10:00:02Z",
                    lastSeq = 8L,
                    updatedAt = "2026-12-14T10:00:20Z",
                ),
                TimelineMessage(
                    id = "u2",
                    seq = 9L,
                    turnId = "turn-2",
                    role = ProtocolConstants.ROLE_USER,
                    harness = ProtocolConstants.HARNESS_OPENCODE,
                    content = wakePrompt,
                    timestamp = "2026-12-14T10:00:21Z",
                ),
                TimelineMessage(
                    id = "a2",
                    seq = 10L,
                    turnId = "turn-2",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_OPENCODE,
                    content = "Updated mobile decoder and added parity tests.",
                    timestamp = "2026-12-14T10:00:25Z",
                    lastSeq = 12L,
                    updatedAt = "2026-12-14T10:00:28Z",
                ),
            ),
            peerMessages = listOf(
                // Arrived & queued mid-Turn 1 (createdAt=T+10s, deliveredSeq=5 < a1.lastSeq=8 / T+20s)
                PeerMessage(
                    id = "pm-wake",
                    projectId = "proj-1",
                    fromSessionId = "sess-alpha",
                    fromTitle = "Alpha",
                    fromHarness = ProtocolConstants.HARNESS_CODEX,
                    fromBranch = "feat/alpha",
                    toSessionId = "sess-beta",
                    kind = ProtocolConstants.PEER_MSG_QUESTION,
                    body = "Can you update the mobile decoder too?",
                    deliveredSeq = 5L,
                    createdAt = "2026-12-14T10:00:10Z",
                ),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_OPENCODE,
            isSessionRunning = false,
        )

        assertEquals(4, items.size)
        val user1 = items[0] as TimelineDisplayItem.UserTurnItem
        assertEquals("u1", user1.message.id)

        val asst1 = items[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("a1", asst1.message?.id)

        val peerCard = items[2] as TimelineDisplayItem.PeerMessageItem
        assertEquals("peer-pm-wake", peerCard.key)
        assertTrue(peerCard.wokeTurn)
        assertFalse(peerCard.steeredTurn)

        val asst2 = items[3] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("a2", asst2.message?.id)
        assertEquals("pm-wake", asst2.peerTrigger?.messageId)

        // Coupling between PeerCard(wokeTurn=true) and immediately following Asst2 is preserved!
        val coupling = resolvePeerCoupling(
            peerMsgId = peerCard.peerMessage.id,
            woke = peerCard.wokeTurn,
            nextIsAssistant = true,
            nextTrigger = asst2.peerTrigger,
            nextDone = !asst2.isStreaming,
        )
        assertTrue(coupling.coupled)
        assertFalse(coupling.live)

        // Exact (seq, tsMs) tie with unkeyed worklog synthetic AssistantTurnBlock anchored on
        // lastUserSeq/lastUserTsMs: waking peer card must still sort strictly before the synthetic assistant turn.
        val syntheticTieTimeline = timeline.copy(
            messages = timeline.messages.take(3),
            workLog = listOf(
                WorkLogPayload(
                    entryId = "wl-tie-1",
                    kind = "subagent",
                    title = "Mobile Parity Scout",
                    status = "running",
                ),
            ),
        )
        val tieItems = buildInterleavedTimelineItems(
            timeline = syntheticTieTimeline,
            sessionHarness = ProtocolConstants.HARNESS_OPENCODE,
            isSessionRunning = true,
        )
        assertEquals(4, tieItems.size)
        assertEquals("u1", (tieItems[0] as TimelineDisplayItem.UserTurnItem).message.id)
        assertEquals("a1", (tieItems[1] as TimelineDisplayItem.AssistantTurnBlock).message?.id)
        val tiePeer = tieItems[2] as TimelineDisplayItem.PeerMessageItem
        assertEquals("peer-pm-wake", tiePeer.key)
        assertTrue(tiePeer.wokeTurn)
        val tieSynthAsst = tieItems[3] as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(tieSynthAsst.isSyntheticPlaceholder)
        assertTrue(tieSynthAsst.isStreaming)
        assertEquals("pm-wake", tieSynthAsst.peerTrigger?.messageId)
        val liveCoupling = resolvePeerCoupling(
            peerMsgId = tiePeer.peerMessage.id,
            woke = tiePeer.wokeTurn,
            nextIsAssistant = true,
            nextTrigger = tieSynthAsst.peerTrigger,
            nextDone = !tieSynthAsst.isStreaming,
        )
        assertTrue(liveCoupling.coupled)
        assertTrue(liveCoupling.live)
    }

    @Test
    fun `mid-turn human steer and peer overlap steer stay above post-steer assistant segment`() {
        val overlapNotice = "[skein peer overlap] internal/client/projection.go is also touched by sess-gamma(Gamma); coordinate before overwriting."
        val timeline = SessionTimeline(
            sessionId = "sess-steer",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Refactor timeline projection",
                    timestamp = "2026-12-14T11:00:00Z",
                ),
                TimelineMessage(
                    id = "a1",
                    seq = 2L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_CODEX,
                    content = "Inspecting projection.go first.",
                    timestamp = "2026-12-14T11:00:01Z",
                    lastSeq = 3L,
                    updatedAt = "2026-12-14T11:00:03Z",
                ),
                TimelineMessage(
                    id = "st-human",
                    seq = 4L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    steered = true,
                    content = "Also preserve backward-compatible JSON defaults.",
                    timestamp = "2026-12-14T11:00:04Z",
                ),
                TimelineMessage(
                    id = "st-overlap",
                    seq = 5L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    steered = true,
                    content = overlapNotice,
                    timestamp = "2026-12-14T11:00:05Z",
                ),
                TimelineMessage(
                    id = "a2",
                    seq = 6L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_CODEX,
                    content = "Coordinated with Gamma and kept defaults backward-compatible.",
                    timestamp = "2026-12-14T11:00:06Z",
                    lastSeq = 8L,
                    updatedAt = "2026-12-14T11:00:12Z",
                ),
            ),
        )

        val uiItems = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = false,
        )
        assertEquals(5, uiItems.size)
        assertEquals("u1", (uiItems[0] as TimelineDisplayItem.UserTurnItem).message.id)
        assertEquals("a1", (uiItems[1] as TimelineDisplayItem.AssistantTurnBlock).message?.id)

        val humanSteer = uiItems[2] as TimelineDisplayItem.UserTurnItem
        assertEquals("st-human", humanSteer.message.id)
        assertTrue(humanSteer.message.steered)

        val overlapCard = uiItems[3] as TimelineDisplayItem.PeerMessageItem
        assertEquals("peer-overlap-st-overlap", overlapCard.key)
        assertTrue(overlapCard.steeredTurn)
        assertFalse(overlapCard.wokeTurn)
        assertEquals(ProtocolConstants.PEER_MSG_ALERT, overlapCard.peerMessage.kind)

        val postSteerAsst = uiItems[4] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("a2", postSteerAsst.message?.id)

        // Real peer steer arriving earlier (deliveredSeq=2, T+2s) but steering at seq=5 / T+5s
        // must anchor at the steer barrier after Asst1 (lastSeq=3, T+3s) and UserSteered (seq=4, T+4s),
        // directly above post-steer Asst2 (seq=6..8, T+6s..T+12s).
        val peerSteerXml = """
            <skein_peer_message id="pm-steer" from="sess-gamma" from_title="Gamma" from_harness="omp" kind="alert">
            Hold off on editing projection.go lines 10-40.
            </skein_peer_message>
        """.trimIndent()
        val realPeerSteerTimeline = timeline.copy(
            messages = listOf(
                timeline.messages[0],
                timeline.messages[1],
                timeline.messages[2],
                TimelineMessage(
                    id = "st-peer",
                    seq = 5L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    steered = true,
                    content = peerSteerXml,
                    timestamp = "2026-12-14T11:00:05Z",
                ),
                timeline.messages[4],
            ),
            peerMessages = listOf(
                PeerMessage(
                    id = "pm-steer",
                    projectId = "proj-1",
                    fromSessionId = "sess-gamma",
                    fromTitle = "Gamma",
                    fromHarness = ProtocolConstants.HARNESS_OMP,
                    toSessionId = "sess-steer",
                    kind = ProtocolConstants.PEER_MSG_ALERT,
                    body = "Hold off on editing projection.go lines 10-40.",
                    deliveredSeq = 2L,
                    createdAt = "2026-12-14T11:00:02Z",
                ),
            ),
        )
        val realSteerItems = buildInterleavedTimelineItems(
            timeline = realPeerSteerTimeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = false,
        )
        assertEquals(5, realSteerItems.size)
        assertEquals("u1", (realSteerItems[0] as TimelineDisplayItem.UserTurnItem).message.id)
        assertEquals("a1", (realSteerItems[1] as TimelineDisplayItem.AssistantTurnBlock).message?.id)
        assertEquals("st-human", (realSteerItems[2] as TimelineDisplayItem.UserTurnItem).message.id)
        val peerSteerCard = realSteerItems[3] as TimelineDisplayItem.PeerMessageItem
        assertEquals("peer-pm-steer", peerSteerCard.key)
        assertTrue(peerSteerCard.steeredTurn)
        assertFalse(peerSteerCard.wokeTurn)
        assertEquals("a2", (realSteerItems[4] as TimelineDisplayItem.AssistantTurnBlock).message?.id)

        // LocalPresenterRules keeps post-steer assistant segment at the bottom as well
        val presenterItems = LocalPresenterRules.buildInterleavedTimeline(
            timeline = timeline.copy(
                peerMessages = listOf(
                    PeerMessage(
                        id = "pm-mid-a2",
                        fromSessionId = "sess-gamma",
                        toSessionId = "sess-steer",
                        kind = ProtocolConstants.PEER_MSG_INFO,
                        body = "Tests green on my side.",
                        deliveredSeq = 7L,
                        createdAt = "2026-12-14T11:00:09Z",
                    ),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = false,
        )
        assertEquals(ProtocolConstants.TIMELINE_KIND_PEER, presenterItems[presenterItems.size - 2].kind)
        assertEquals("pm-mid-a2", presenterItems[presenterItems.size - 2].peerMessage?.id)
        assertEquals(ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN, presenterItems.last().kind)
        assertEquals("a2", presenterItems.last().message?.id)
    }

    @Test
    fun `TimelineMessage JSON round-trip preserves last_seq and updated_at with backward-compatible defaults`() {
        // 1. Explicit last_seq and updated_at present in JSON
        val rawWithFields = """
            {
              "id": "msg-42",
              "seq": 2,
              "turn_id": "turn-7",
              "role": "assistant",
              "content": "Completed reply",
              "steered": false,
              "streaming": false,
              "timestamp": "2026-12-14T12:00:01Z",
              "harness": "codex",
              "last_seq": 19,
              "updated_at": "2026-12-14T12:00:34Z"
            }
        """.trimIndent()
        val decoded = ProtocolJson.decodeFromString<TimelineMessage>(rawWithFields)
        assertEquals("msg-42", decoded.id)
        assertEquals(2L, decoded.seq)
        assertEquals(19L, decoded.lastSeq)
        assertEquals("2026-12-14T12:00:34Z", decoded.updatedAt)

        // Re-encode and verify canonical snake_case wire field names
        val encoded = ProtocolJson.encodeToString(decoded)
        val obj = ProtocolJson.parseToJsonElement(encoded).jsonObject
        assertEquals(19L, obj["last_seq"]?.jsonPrimitive?.long)
        assertEquals("2026-12-14T12:00:34Z", obj["updated_at"]?.jsonPrimitive?.content)

        val roundTripped = ProtocolJson.decodeFromString<TimelineMessage>(encoded)
        assertEquals(decoded, roundTripped)

        // 2. Omitted last_seq / updated_at (legacy Go daemon payload) decodes cleanly to defaults
        val rawLegacy = """
            {
              "id": "msg-legacy",
              "seq": 3,
              "turn_id": "turn-1",
              "role": "assistant",
              "content": "Legacy payload",
              "timestamp": "2026-12-14T12:00:01Z"
            }
        """.trimIndent()
        val decodedLegacy = ProtocolJson.decodeFromString<TimelineMessage>(rawLegacy)
        assertEquals("msg-legacy", decodedLegacy.id)
        assertEquals(3L, decodedLegacy.seq)
        assertEquals(0L, decodedLegacy.lastSeq)
        assertEquals("", decodedLegacy.updatedAt)
    }

    @Test
    fun `peer ordering prioritizes createdAt then falls back to deliveredSeq and original index`() {
        val timeline = SessionTimeline(
            sessionId = "sess-order",
            peerMessages = listOf(
                PeerMessage(
                    id = "late",
                    deliveredSeq = 1L,
                    body = "late",
                    createdAt = "2026-12-20T10:00:30Z",
                ),
                PeerMessage(
                    id = "early",
                    deliveredSeq = 9L,
                    body = "early",
                    createdAt = "2026-12-20T10:00:10Z",
                ),
                PeerMessage(
                    id = "tie-a",
                    deliveredSeq = 5L,
                    body = "tie-a",
                    createdAt = "2026-12-20T10:00:20Z",
                ),
                PeerMessage(
                    id = "tie-b",
                    deliveredSeq = 4L,
                    body = "tie-b",
                    createdAt = "2026-12-20T10:00:20Z",
                ),
            ),
        )
        val orderedIds = buildInterleavedTimelineItems(timeline, ProtocolConstants.HARNESS_CODEX)
            .filterIsInstance<TimelineDisplayItem.PeerMessageItem>()
            .map { it.peerMessage.id }
        assertEquals(listOf("early", "tie-b", "tie-a", "late"), orderedIds)

        // Missing createdAt falls back to deliveredSeq, then original input index.
        val seqOnly = SessionTimeline(
            sessionId = "sess-order-seq",
            peerMessages = listOf(
                PeerMessage(id = "seq5", deliveredSeq = 5L, body = "seq5"),
                PeerMessage(id = "seq3-first", deliveredSeq = 3L, body = "seq3-first"),
                PeerMessage(id = "seq3-second", deliveredSeq = 3L, body = "seq3-second"),
            ),
        )
        val seqIds = buildInterleavedTimelineItems(seqOnly, ProtocolConstants.HARNESS_CODEX)
            .filterIsInstance<TimelineDisplayItem.PeerMessageItem>()
            .map { it.peerMessage.id }
        assertEquals(listOf("seq3-first", "seq3-second", "seq5"), seqIds)
    }

    @Test
    fun `mergePeerMessages updates by id retains missing existing entries and sorts by createdAt`() {
        val existing = listOf(
            PeerMessage(
                id = "pm-retained",
                body = "keep me",
                createdAt = "2026-12-20T10:00:30Z",
            ),
            PeerMessage(
                id = "pm-updated",
                body = "stale body",
                createdAt = "2026-12-20T10:00:10Z",
            ),
        )
        val incoming = listOf(
            PeerMessage(
                id = "pm-updated",
                body = "fresh body",
                createdAt = "2026-12-20T10:00:10Z",
            ),
            PeerMessage(
                id = "pm-new",
                body = "new body",
                createdAt = "2026-12-20T10:00:20Z",
            ),
        )
        val merged = LocalPresenterRules.mergePeerMessages(existing, incoming)
        assertEquals(listOf("pm-updated", "pm-new", "pm-retained"), merged.map { it.id })
        assertEquals("fresh body", merged.first { it.id == "pm-updated" }.body)
        assertEquals("keep me", merged.first { it.id == "pm-retained" }.body)
    }
}
