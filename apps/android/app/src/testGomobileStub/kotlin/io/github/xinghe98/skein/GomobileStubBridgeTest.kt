package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.GomobileBridgeClient
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class GomobileStubBridgeTest {

    @Test
    fun `gomobile stub bridge client pairs connects issues token and removes host`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val client = GomobileBridgeClient(ioDispatcher = dispatcher)
            val bundleJson = """
                {
                  "schema_version": "v1",
                  "host_name": "stub-box",
                  "wss_url": "wss://100.84.12.9:49280/ws",
                  "cert_fingerprint_sha256": "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                  "one_time_code": "SKN-1234-5678",
                  "expires_at": "2030-12-03T04:00:00Z"
                }
            """.trimIndent()

            assertTrue(client.parsePairingPreview(bundleJson).isSuccess)
            assertTrue(client.parsePairingPreview("SKN-1234-5678").isFailure)
            assertTrue(
                client.parsePairingPreview(
                    """{"schema_version":"v1","host_name":"partial-route","relay":{"route_id":"rt_only"}}""",
                ).isFailure,
            )
            assertTrue(
                client.parsePairingPreview(
                    """{"schema_version":"v1","host_name":"partial-url","relay":{"relay_url":"wss://relay.example.net/v1/route"}}""",
                ).isFailure,
            )

            val host = client.registerAndConnectPairing(bundleJson).getOrThrow()
            assertEquals("stub-box", host.name)
            assertTrue(host.connected)
            assertEquals(1, client.state.value.snapshot.hosts.size)

            client.removeHost(host.id).getOrThrow()
            assertTrue(client.state.value.snapshot.hosts.isEmpty())
            client.close()
        }
}
