package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.AuthHandshakeRequest
import io.github.xinghe98.skein.protocol.AuthHandshakeResponse
import io.github.xinghe98.skein.protocol.EventEnvelope
import io.github.xinghe98.skein.protocol.HandshakeFixtureEnvelope
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.RPCResponseFrame
import io.github.xinghe98.skein.protocol.RelayEnvelope
import io.github.xinghe98.skein.protocol.ThoughtDeltaPayload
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
        val candidates = listOf(
            File("../../protocol/fixtures/$name"),
            File("../../../protocol/fixtures/$name"),
            File("../../../../protocol/fixtures/$name"),
            File("../../../../../../protocol/fixtures/$name"),
            File("protocol/fixtures/$name"),
        )
        val file = candidates.firstOrNull { it.exists() }
            ?: generateSequence(File(".").absoluteFile) { it.parentFile }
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
        assertEquals("rt_9f82b1c4d5e6a708192a3b4c", bundle.relay?.routeId)
        assertEquals("SKN-9482-7310", bundle.oneTimeCode)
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
        assertEquals(4, resp.harnesses.size)
        val openCode = resp.harnesses.first { it.kind == "opencode" }
        val agy = resp.harnesses.first { it.kind == "agy" }
        assertFalse(openCode.capabilities.canSteer)
        assertTrue(agy.capabilities.canSteer)
    }

    @Test
    fun `relay_envelope fixture deserializes bind and ciphertext frames`() {
        val frames = ProtocolJson.decodeFromString<List<RelayEnvelope>>(readFixture("relay_envelope.json"))
        assertEquals(2, frames.size)
        assertEquals("relay.bind", frames[0].type)
        assertEquals("X25519-ChaCha20Poly1305", frames[0].cipherSuite)
        assertEquals("relay.ciphertext", frames[1].type)
        assertEquals(1L, frames[1].seq)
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
}
