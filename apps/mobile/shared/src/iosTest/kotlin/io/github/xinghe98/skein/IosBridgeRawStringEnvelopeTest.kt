package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.IosBridgeClient
import io.github.xinghe98.skein.protocol.ProtocolConstants
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class IosBridgeRawStringEnvelopeTest {

    @Test
    fun iosBridgeClientDecodesRawPrefixedAndStandardJsonEnvelopes() = runTest {
        val fakeDelegate = object : IosNativeBridgeDelegate {
            override val isLinked: Boolean = true

            override fun registerListeners(sink: IosNativeEventSink?) = Unit

            override fun invoke(method: String, argsJson: String): String = when (method) {
                "SetEventStreamEnabled" -> """{"ok":true,"result":null}"""
                "SchemaVersion" -> """{"ok":true,"result":"${ProtocolConstants.SCHEMA_VERSION}"}"""
                // Raw zero-escape fast path (matches GomobileSwiftBridge.encodeRawStringResult)
                "SnapshotJSON" -> "\u0001" + """{"hosts":[],"projects":[],"sessions":{"s1":{"id":"s1","host_id":"h1","project_id":"p1","title":"Fast Snapshot","status":"idle"}},"timelines":{},"diffs":{},"plans":{},"approvals":{}}"""
                "ComputeLiveActivityStateJSON" -> "\u0001" + """{"active":false,"running_count":0,"waiting_approval_count":0}"""
                "GroupedSessionsJSON" -> "\u0001[]"
                "DiffWorktreeJSON" -> """{"ok":false,"error":"ERR_INTERNAL: simulated bridge error"}"""
                else -> """{"ok":true,"result":null}"""
            }
        }

        val client = IosBridgeClient(delegate = fakeDelegate)
        try {
            val refreshRes = client.refreshSnapshot()
            assertTrue(refreshRes.isSuccess, "expected raw-prefixed SnapshotJSON to succeed: $refreshRes")
            assertEquals("Fast Snapshot", client.state.value.snapshot.sessions["s1"]?.title)

            val errRes = client.diffWorktree("h1", "wt-1")
            assertTrue(errRes.isFailure, "expected standard error envelope to propagate as failure")
        } finally {
            client.close()
        }
    }
}
