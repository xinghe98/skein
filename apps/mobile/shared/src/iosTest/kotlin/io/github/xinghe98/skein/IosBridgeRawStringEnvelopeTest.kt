package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.IosBridgeClient
import io.github.xinghe98.skein.platform.resolvePhotoPickerCandidateTypeIds
import io.github.xinghe98.skein.platform.resolvePhotoPickerFileName
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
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

    @Test
    fun photoPickerCandidateTypeIdsPreferConcreteImageFormatsBeforeGenericFallback() {
        val ordered = resolvePhotoPickerCandidateTypeIds(
            hasGenericImage = true,
            registeredTypeIds = listOf("com.apple.live-photo-bundle", "public.heic", "public.jpeg"),
            genericImageTypeId = "public.image",
        )
        assertEquals(
            listOf("public.jpeg", "public.heic", "public.image", "com.apple.live-photo-bundle"),
            ordered,
        )

        val fallbackOnly = resolvePhotoPickerCandidateTypeIds(
            hasGenericImage = false,
            registeredTypeIds = emptyList(),
            genericImageTypeId = "public.image",
        )
        assertEquals(listOf("public.image"), fallbackOnly)
    }

    @Test
    fun photoPickerFileNameResolutionPreservesExtensionsFromLeafOrTypeId() {
        assertEquals(
            "IMG_0042.heic",
            resolvePhotoPickerFileName("IMG_0042", "temp.heic", "public.heic"),
        )
        assertEquals(
            "IMG_0042.jpg",
            resolvePhotoPickerFileName("IMG_0042", null, "public.jpeg"),
        )
        assertEquals(
            "screenshot.png",
            resolvePhotoPickerFileName("screenshot.png", "ignored.jpg", "public.jpeg"),
        )
        assertEquals(
            "image.png",
            resolvePhotoPickerFileName(null, null, "public.png"),
        )
    }

    @Test
    fun iosBridgeClientDecodesHostRolesFromSnapshotAndListRoles() = runTest {
        val rolesJson = """{"roles":[{"name":"default","builtin":true,"configured":true,"available":true,"effective_target":{"harness":"omp","model":"grok-4.7"}},{"name":"design","builtin":false,"configured":true,"available":true,"effective_target":{"harness":"omp","model":"kimi-k3"},"when":"UI/UX design","ephemeral":true}]}"""
        val snapshotWithRoles = """{"hosts":[{"host":{"id":"h1","name":"Mac","connected":true},"phase":"live","roles":[{"name":"design","builtin":false,"configured":true,"available":true,"effective_target":{"harness":"omp","model":"kimi-k3"},"ephemeral":true}]}],"projects":[],"sessions":{},"timelines":{},"diffs":{},"plans":{},"approvals":{}}"""
        val fakeDelegate = object : IosNativeBridgeDelegate {
            override val isLinked: Boolean = true
            override fun registerListeners(sink: IosNativeEventSink?) = Unit
            override fun invoke(method: String, argsJson: String): String = when (method) {
                "SetEventStreamEnabled" -> """{"ok":true,"result":null}"""
                "SchemaVersion" -> """{"ok":true,"result":"${ProtocolConstants.SCHEMA_VERSION}"}"""
                "SnapshotJSON" -> "\u0001$snapshotWithRoles"
                "SnapshotDeltaJSON" -> "\u0001" + """{"partial":false,"revs":{},"changed":[],"snapshot":$snapshotWithRoles}"""
                "ComputeLiveActivityStateJSON" -> "\u0001" + """{"active":false,"running_count":0,"waiting_approval_count":0}"""
                "GroupedSessionsJSON" -> "\u0001[]"
                "ListRoles" -> """{"ok":true,"result":"${rolesJson.replace("\"", "\\\"")}"}"""
                else -> """{"ok":true,"result":null}"""
            }
        }

        val client = IosBridgeClient(delegate = fakeDelegate)
        try {
            assertTrue(client.refreshSnapshot().isSuccess)
            val snapRoles = client.state.value.snapshot.hosts.firstOrNull { it.host.id == "h1" }?.roles.orEmpty()
            assertEquals(listOf("design"), snapRoles.map { it.name })

            val listed = client.listRoles("h1", refresh = false).getOrThrow()
            assertEquals(listOf("default", "design"), listed.map { it.name })
            assertEquals("kimi-k3", listed[1].effectiveTarget.model)
        } finally {
            client.close()
        }
    }

    @Test
    fun closeAndParsePairingPreviewDoNotInvokeTheNativeBridge() = runTest {
        val calls = mutableListOf<String>()
        val fakeDelegate = object : IosNativeBridgeDelegate {
            override val isLinked: Boolean = true
            override fun registerListeners(sink: IosNativeEventSink?) {
                calls += "register:${sink != null}"
            }
            override fun invoke(method: String, argsJson: String): String {
                calls += method
                return """{"ok":true,"result":null}"""
            }
        }
        val client = IosBridgeClient(delegate = fakeDelegate)
        val preview = client.parsePairingPreview(
            """{"schema_version":"v1","host_name":"ios-box","wss_url":"wss://example/ws"}""",
        )
        assertTrue(preview.isSuccess)
        assertTrue(calls.none { it == "ParsePairingPreviewJSON" })
        client.close()
        client.close()
        assertTrue(calls.none { it == "Close" })
        assertEquals(listOf("register:true", "register:false"), calls.filter { it.startsWith("register:") })
    }

    @Test
    fun blockingNetworkRpcNeverStarvesSnapshotRefreshOrPresenterCalls() = runBlocking {
        val connectEntered = CompletableDeferred<Unit>()
        val releaseConnect = CompletableDeferred<Unit>()
        val snapshotJson = """{"hosts":[],"projects":[],"sessions":{"s1":{"id":"s1","host_id":"h1","project_id":"p1","title":"Live Thread","status":"idle"}},"timelines":{},"diffs":{},"plans":{},"approvals":{}}"""

        val fakeDelegate = object : IosNativeBridgeDelegate {
            override val isLinked: Boolean = true
            override fun registerListeners(sink: IosNativeEventSink?) = Unit
            override fun invoke(method: String, argsJson: String): String = when (method) {
                "SetEventStreamEnabled" -> """{"ok":true,"result":null}"""
                "SchemaVersion" -> """{"ok":true,"result":"${ProtocolConstants.SCHEMA_VERSION}"}"""
                "ConnectHost" -> {
                    connectEntered.complete(Unit)
                    runBlocking { releaseConnect.await() }
                    """{"ok":true,"result":null}"""
                }
                "SnapshotDeltaJSON" -> "\u0001" + """{"partial":false,"revs":{"s1":1},"changed":["s1"],"snapshot":$snapshotJson}"""
                "SnapshotJSON" -> "\u0001$snapshotJson"
                "ComputeLiveActivityStateJSON" -> "\u0001" + """{"active":false,"running_count":0,"waiting_approval_count":0}"""
                "GroupedSessionsJSON" -> "\u0001" + """[{"key":"project:p1","kind":"project","label":"skein","project_id":"p1","session_ids":["s1"],"total_count":1}]"""
                "ClassifyApprovalBoundaryJSON" -> """{"ok":true,"result":"{\"boundary\":\"command\"}"}"""
                else -> """{"ok":true,"result":null}"""
            }
        }

        val client = IosBridgeClient(delegate = fakeDelegate, ioDispatcher = Dispatchers.Default)
        try {
            val connectJob = async(Dispatchers.Default) { client.connectHost("h1") }
            withTimeout(3_000) { connectEntered.await() }

            // While ConnectHost is actively blocked on the network, synchronous UI presenter
            // queries and SnapshotDeltaJSON pulls must all complete immediately without deadlock.
            withTimeout(3_000) {
                val groups = client.groupedSessions(SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED, "")
                assertEquals(1, groups.size)
                assertEquals("project:p1", groups.first().key)

                val boundary = client.classifyApprovalBoundary(
                    ApprovalRequest(approvalId = "a1", sessionId = "s1", command = "go test"),
                    "/workspace/skein",
                )
                assertEquals(ProtocolConstants.BOUNDARY_COMMAND, boundary)

                val refreshRes = client.refreshSnapshot()
                assertTrue(refreshRes.isSuccess, "refreshSnapshot must not starve behind ConnectHost: $refreshRes")
                assertEquals("Live Thread", client.state.value.snapshot.sessions["s1"]?.title)
            }

            releaseConnect.complete(Unit)
            val connectRes = withTimeout(3_000) { connectJob.await() }
            assertTrue(connectRes.isSuccess, "ConnectHost should finish cleanly once released: $connectRes")
        } finally {
            releaseConnect.complete(Unit)
            client.close()
        }
    }

}
