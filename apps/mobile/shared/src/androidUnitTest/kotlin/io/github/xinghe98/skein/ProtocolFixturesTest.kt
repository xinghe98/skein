package io.github.xinghe98.skein

import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.AuthHandshakeRequest
import io.github.xinghe98.skein.protocol.AuthHandshakeResponse
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.EventEnvelope
import io.github.xinghe98.skein.protocol.HandshakeFixtureEnvelope
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.QueueTurnResult
import io.github.xinghe98.skein.protocol.RPCResponseFrame
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ThoughtDeltaPayload
import io.github.xinghe98.skein.protocol.TurnQueuedPayload
import io.github.xinghe98.skein.protocol.TurnStartedPayload
import io.github.xinghe98.skein.protocol.WorkLogPayload
import kotlinx.serialization.json.decodeFromJsonElement
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class ProtocolFixturesTest {

    private fun readFixture(name: String): String {
        val file = generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, "protocol/fixtures/$name") }
            .firstOrNull { it.exists() }
            ?: error("Could not locate protocol/fixtures/$name from ${File(".").absolutePath}")
        return file.readText(Charsets.UTF_8)
    }

    @Test
    fun `pairing_bundle fixture deserializes direct WSS and E2EE Relay fallback`() {
        val bundle = ProtocolJson.decodeFromString<PairingBundle>(readFixture("pairing_bundle.json"))
        assertEquals(ProtocolConstants.SCHEMA_VERSION, bundle.schemaVersion)
        assertEquals("lab-gpu-01", bundle.hostName)
        assertEquals("wss://100.84.12.9:49280/ws", bundle.wssUrl)
        assertTrue(bundle.hasDirectWss)
        assertTrue(bundle.hasRelayFallback)
        assertEquals("https://relay.example.net", bundle.relay?.relayUrl)
        assertEquals("rt_9f82b1c4d5e6a708192a3b4c", bundle.relay?.routeId)
        assertEquals("SKN-9482-7310", bundle.oneTimeCode)
        assertTrue(bundle.wssCandidates.isEmpty())
    }

    @Test
    fun `pairing bundle deserializes optional wss_candidates and omits empty list on compact encode`() {
        val withCandidatesRaw = """
            {
              "schema_version": "v1",
              "host_name": "studio-pc",
              "wss_url": "wss://192.168.1.50:49280/ws",
              "wss_candidates": [
                "wss://192.168.1.50:49280/ws",
                "wss://10.66.66.2:49280/ws"
              ],
              "cert_fingerprint_sha256": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
              "one_time_code": "SKN-1234-5678",
              "expires_at": "2026-12-07T14:00:00Z"
            }
        """.trimIndent()
        val withCandidates = ProtocolJson.decodeFromString<PairingBundle>(withCandidatesRaw)
        assertEquals("wss://192.168.1.50:49280/ws", withCandidates.wssUrl)
        assertEquals(
            listOf("wss://192.168.1.50:49280/ws", "wss://10.66.66.2:49280/ws"),
            withCandidates.wssCandidates,
        )

        val compactBundle = withCandidates.copy(
            wssUrl = "wss://10.66.66.2:49280/ws",
            wssCandidates = emptyList(),
        )
        val compactJson = ProtocolJson.encodeToString(PairingBundle.serializer(), compactBundle)
        assertFalse("compact pairing JSON should omit wss_candidates", compactJson.contains("wss_candidates"))
        assertTrue(compactJson.contains("wss://10.66.66.2:49280/ws"))

        val withoutCandidatesRaw = """
            {
              "schema_version": "v1",
              "host_name": "legacy-host",
              "wss_url": "wss://192.168.1.10:49280/ws",
              "one_time_code": "SKN-5555-6666",
              "expires_at": "2026-12-07T14:00:00Z"
            }
        """.trimIndent()
        val withoutCandidates = ProtocolJson.decodeFromString<PairingBundle>(withoutCandidatesRaw)
        assertTrue(withoutCandidates.wssCandidates.isEmpty())
    }

    @Test
    fun `events_stream fixture deserializes canonical envelopes and payloads`() {
        val events = ProtocolJson.decodeFromString<List<EventEnvelope>>(readFixture("events_stream.json"))
        assertEquals(4, events.size)

        val turnStarted = ProtocolJson.decodeFromJsonElement<TurnStartedPayload>(events[0].payload)
        assertEquals("turn-01", turnStarted.turnId)
        assertEquals(2, turnStarted.attachments.size)
        assertEquals("internal/transport/tls.go", turnStarted.attachments[0].path)

        val thought = ProtocolJson.decodeFromJsonElement<ThoughtDeltaPayload>(events[1].payload)
        assertEquals("th-01", thought.thoughtId)
        assertEquals(1400L, thought.durationMs)
        assertTrue(thought.completed)

        val workLog = ProtocolJson.decodeFromJsonElement<WorkLogPayload>(events[2].payload)
        assertEquals("wl-01", workLog.entryId)
        assertEquals(138, workLog.additions)
        assertEquals(7, workLog.deletions)

        val approval = ProtocolJson.decodeFromJsonElement<ApprovalRequest>(events[3].payload)
        assertEquals("appr-01", approval.approvalId)
        assertEquals("go test -race ./internal/transport/...", approval.command)
        assertEquals(listOf("approve_once", "approve_session", "deny"), approval.options)
    }

    @Test
    fun `handshake fixture validates capabilities and zero telemetry flag`() {
        val fixture = ProtocolJson.decodeFromString<HandshakeFixtureEnvelope>(readFixture("handshake.json"))
        val req = ProtocolJson.decodeFromJsonElement<AuthHandshakeRequest>(fixture.request.params!!)
        assertEquals(42L, req.afterSeq)

        val resp = ProtocolJson.decodeFromJsonElement<AuthHandshakeResponse>(fixture.response.result!!)
        assertTrue(resp.zeroTelemetry)
        assertEquals(5, resp.harnesses.size)
        val openCode = resp.harnesses.first { it.kind == "opencode" }
        val agy = resp.harnesses.first { it.kind == "agy" }
        val droid = resp.harnesses.first { it.kind == ProtocolConstants.HARNESS_DROID }
        assertFalse(openCode.capabilities.canSteer)
        assertTrue(agy.capabilities.canSteer)
        assertEquals("Droid", droid.displayName)
        assertTrue(droid.capabilities.canSteer)
    }

    @Test
    fun `error_i18n fixture deserializes structured error code and args`() {
        val frame = ProtocolJson.decodeFromString<RPCResponseFrame>(readFixture("error_i18n.json"))
        val err = frame.error
        assertNotNull(err)
        assertEquals(-32003, err!!.code)
        assertEquals(ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH, err.errorCode)
        assertEquals("devbox-lab", err.argString("host_id"))
        assertTrue(err.argString("expected").startsWith("sha256:"))
    }

    @Test
    fun `unknown JSON keys are safely ignored across protocol models`() {
        val raw = """
            {
              "schema_version": "v1",
              "host_name": "future-host",
              "wss_url": "wss://100.64.0.1:49280/ws",
              "one_time_code": "SKN-1111-2222",
              "expires_at": "2026-12-03T04:00:00Z",
              "future_unrecognized_field": { "nested": true }
            }
        """.trimIndent()
        val parsed = ProtocolJson.decodeFromString<PairingBundle>(raw)
        assertEquals("future-host", parsed.hostName)
        assertEquals("SKN-1111-2222", parsed.oneTimeCode)
    }

    @Test
    fun `session timeline queued_turns, queue turn result, turn queued events, and bilingual strings deserialize cleanly`() {
        val timelineRaw = """
            {
              "session_id": "sess-q",
              "queued_turns": [
                {
                  "queue_id": "q-1",
                  "session_id": "sess-q",
                  "prompt": "Continue with unit tests",
                  "attachments": [
                    {"kind": "file", "path": "pkg/mobile/bridge.go", "start_line": 10, "end_line": 25}
                  ],
                  "created_at": "2026-12-06T04:57:01Z"
                }
              ]
            }
        """.trimIndent()
        val timeline = ProtocolJson.decodeFromString<SessionTimeline>(timelineRaw)
        assertEquals("sess-q", timeline.sessionId)
        assertEquals(1, timeline.queuedTurns.size)
        val first = timeline.queuedTurns.first()
        assertEquals("q-1", first.queueId)
        assertEquals("sess-q", first.sessionId)
        assertEquals("Continue with unit tests", first.prompt)
        assertEquals(1, first.attachments.size)
        assertEquals("pkg/mobile/bridge.go", first.attachments.first().path)
        assertEquals(10, first.attachments.first().startLine)
        assertEquals(25, first.attachments.first().endLine)
        assertEquals("2026-12-06T04:57:01Z", first.createdAt)

        val nullQueuedTimelineRaw = """
            {
              "session_id": "sess-null",
              "messages": null,
              "queued_turns": null
            }
        """.trimIndent()
        val nullQueuedTimeline = ProtocolJson.decodeFromString<SessionTimeline>(nullQueuedTimelineRaw)
        assertTrue(nullQueuedTimeline.messages.isEmpty())
        assertTrue(nullQueuedTimeline.queuedTurns.isEmpty())

        val resultRaw = """{"queue_id":"q-1","session_id":"sess-q","position":1}"""
        val result = ProtocolJson.decodeFromString<QueueTurnResult>(resultRaw)
        assertEquals("q-1", result.queueId)
        assertEquals("sess-q", result.sessionId)
        assertEquals(1, result.position)

        val queuedEnvelopeRaw = """
            {
              "seq": 201,
              "session_seq": 201,
              "session_id": "sess-q",
              "timestamp": "2026-12-06T04:57:02Z",
              "type": "turn.queued",
              "payload": {
                "queue_id": "q-2",
                "session_id": "sess-q",
                "prompt": "Auto-steer next",
                "action": "queued",
                "position": 1
              }
            }
        """.trimIndent()
        val queuedEnv = ProtocolJson.decodeFromString<EventEnvelope>(queuedEnvelopeRaw)
        assertEquals(ProtocolConstants.EVENT_TURN_QUEUED, queuedEnv.type)
        val queuedPayload = ProtocolJson.decodeFromJsonElement<TurnQueuedPayload>(queuedEnv.payload)
        assertEquals("q-2", queuedPayload.queueId)
        assertEquals("sess-q", queuedPayload.sessionId)
        assertEquals("Auto-steer next", queuedPayload.prompt)
        assertEquals("queued", queuedPayload.action)
        assertEquals(1, queuedPayload.position)

        val dispatchedPayload = ProtocolJson.decodeFromString<TurnQueuedPayload>(
            """{"queue_id":"q-2","session_id":"sess-q","action":"dispatched"}""",
        )
        assertEquals("q-2", dispatchedPayload.queueId)
        assertEquals("dispatched", dispatchedPayload.action)

        assertEquals("Queued (2)", SkeinStringCatalog.resolve("en-US", SkeinStr.queue_tray_title, 2))
        assertEquals("排队消息 (2)", SkeinStringCatalog.resolve("zh-CN", SkeinStr.queue_tray_title, 2))
        assertEquals("Remove", SkeinStringCatalog.resolve("en-US", SkeinStr.queue_tray_remove))
        assertEquals("移除", SkeinStringCatalog.resolve("zh-CN", SkeinStr.queue_tray_remove))
        assertEquals(
            "Auto-steers after this turn",
            SkeinStringCatalog.resolve("en-US", SkeinStr.queue_tray_auto_steer_hint),
        )
        assertEquals(
            "本轮结束后自动引导",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.queue_tray_auto_steer_hint),
        )
        assertEquals(
            "Send message (auto-steers after this turn)…",
            SkeinStringCatalog.resolve("en-US", SkeinStr.composer_placeholder_auto_steer),
        )
        assertEquals(
            "直接发送，本轮结束后自动引导…",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_placeholder_auto_steer),
        )
    }

    @Test
    fun `optimistic message round-trips attachments and annotations JSON and tolerates omitted fields`() {
        val original = OptimisticMessage(
            clientMsgId = "cmsg-opt-42",
            sessionId = "sess-opt-1",
            kind = ProtocolConstants.OPTIMISTIC_TURN_STEER,
            text = "Focus on the bubble layout parity",
            attachments = listOf(
                ContextAttachment(
                    kind = "file",
                    path = "apps/mobile/shared/src/commonMain/kotlin/ThreadTimelineScreen.kt",
                    startLine = 2270,
                    endLine = 2336,
                ),
            ),
            annotations = listOf(
                InlineAnnotation(
                    id = "ann-1",
                    filePath = "internal/client/projection.go",
                    side = "new",
                    line = 56,
                    hunkIndex = 1,
                    comment = "Matches Go OptimisticMessage JSON tags",
                    createdAt = "2026-12-10T12:42:05Z",
                ),
            ),
            createdAt = "2026-12-10T12:42:06Z",
            deliveryFailed = true,
        )

        val encoded = ProtocolJson.encodeToString(OptimisticMessage.serializer(), original)
        assertTrue(encoded.contains("\"attachments\""))
        assertTrue(encoded.contains("\"annotations\""))
        assertTrue(encoded.contains("\"delivery_failed\":true"))

        val decoded = ProtocolJson.decodeFromString<OptimisticMessage>(encoded)
        assertEquals(original, decoded)

        val goWireWithoutSlices = """
            {
              "client_msg_id": "cmsg-opt-empty",
              "session_id": "sess-opt-1",
              "kind": "turn.start",
              "text": "Hello from Go omitempty",
              "created_at": "2026-12-10T12:42:10Z",
              "delivery_failed": false
            }
        """.trimIndent()
        val parsedEmpty = ProtocolJson.decodeFromString<OptimisticMessage>(goWireWithoutSlices)
        assertEquals("cmsg-opt-empty", parsedEmpty.clientMsgId)
        assertEquals("Hello from Go omitempty", parsedEmpty.text)
        assertTrue(parsedEmpty.attachments.isEmpty())
        assertTrue(parsedEmpty.annotations.isEmpty())
        assertFalse(parsedEmpty.deliveryFailed)

        val timelineWithNullSlices = """
            {
              "session_id": "sess-opt-1",
              "optimistic": [
                {
                  "client_msg_id": "cmsg-opt-null",
                  "session_id": "sess-opt-1",
                  "kind": "turn.steer",
                  "text": "Check null slices",
                  "attachments": null,
                  "annotations": null,
                  "delivery_failed": false
                }
              ]
            }
        """.trimIndent()
        val parsedTimeline = ProtocolJson.decodeFromString<SessionTimeline>(timelineWithNullSlices)
        assertEquals(1, parsedTimeline.optimistic.size)
        assertTrue(parsedTimeline.optimistic.first().attachments.isEmpty())
        assertTrue(parsedTimeline.optimistic.first().annotations.isEmpty())
    }
}
