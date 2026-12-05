package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.GomobileBridgeClient
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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

    @Test
    fun `gomobile bridge client forwards all 20 project worktree session handoff and memory methods`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val client = GomobileBridgeClient(ioDispatcher = dispatcher)
            val bundleJson = """
                {
                  "schema_version": "v1",
                  "host_name": "orchestrator-box",
                  "wss_url": "wss://100.84.12.9:49280/ws",
                  "cert_fingerprint_sha256": "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                  "one_time_code": "SKN-1234-5678",
                  "expires_at": "2030-12-03T04:00:00Z"
                }
            """.trimIndent()

            val host = client.registerAndConnectPairing(bundleJson).getOrThrow()

            val proj = client.openProject(host.id, "/srv/repos/skein").getOrThrow()
            assertEquals("skein", proj.name)
            assertEquals("/srv/repos/skein", proj.rootPath)

            val wt = client.createWorktree(host.id, proj.id, "", "main").getOrThrow()
            assertTrue(wt.branch.startsWith("skein/"))
            val worktrees = client.listWorktrees(host.id, proj.id).getOrThrow()
            assertTrue(worktrees.any { it.id == wt.id })

            val diff = client.diffWorktree(host.id, wt.id).getOrThrow()
            assertEquals(wt.id, diff.worktreeId)

            val mergeRaw = client.mergeWorktreeJSON(
                hostId = host.id,
                projectId = proj.id,
                worktreeId = wt.id,
                sourceBranch = wt.branch,
                targetBranch = "main",
                strategy = "squash",
                commitMessage = "feat: bridge merge",
            ).getOrThrow()
            assertTrue(mergeRaw.contains("\"merged\":true"))

            val parent = client.createSession(
                hostId = host.id,
                projectId = proj.id,
                title = "Root Session",
                harness = "agy",
                model = "gemini-2.5-pro",
                accessMode = "auto_edit",
                createWorktree = true,
            ).getOrThrow()
            assertEquals("agy", parent.harness)
            assertTrue(parent.worktreeId.isNotBlank())

            val child = client.forkSession(
                hostId = host.id,
                sessionId = parent.id,
                title = "Codex Fork",
                targetHarness = "codex",
                targetModel = "gpt-5-codex",
                createWorktree = true,
            ).getOrThrow()
            assertEquals(parent.id, child.parentSessionId)
            assertEquals("codex", child.harness)
            assertEquals("gpt-5-codex", child.model)
            assertTrue(child.worktreeId.isNotBlank() && child.worktreeId != parent.worktreeId)

            val switched = client.setSessionHarness(host.id, parent.id, "opencode", "claude-sonnet-4").getOrThrow()
            assertEquals("opencode", switched.harness)
            assertEquals("claude-sonnet-4", switched.model)

            val moved = client.moveSessionWorktree(
                hostId = host.id,
                sessionId = parent.id,
                branch = "feat/moved",
                baseBranch = "main",
                createWorktree = true,
            ).getOrThrow()
            assertTrue(moved.worktreeId.isNotBlank() && moved.worktreeId != parent.worktreeId)

            val preview = client.previewSessionHandoff(host.id, parent.id, "codex").getOrThrow()
            assertEquals(parent.id, preview.sourceSessionId)
            assertEquals("codex", preview.targetHarness)

            val mergeBack = client.mergeBackSession(host.id, child.id, "Findings verified", startTurn = true).getOrThrow()
            assertEquals(parent.id, mergeBack.parentSessionId)
            assertEquals(child.id, mergeBack.childSessionId)
            assertTrue(mergeBack.turnId.isNotBlank())
            assertFalse(mergeBack.queuedForNextTurn)

            val childrenBeforeArchive = client.listChildSessions(host.id, parent.id, includeArchived = false).getOrThrow()
            assertEquals(listOf(child.id), childrenBeforeArchive.map { it.id })

            val renamed = client.renameSession(host.id, parent.id, "Renamed Root").getOrThrow()
            assertEquals("Renamed Root", renamed.title)

            client.setSessionModel(host.id, parent.id, "o4-mini").getOrThrow()
            client.setSessionAccessMode(host.id, parent.id, "full_auto").getOrThrow()
            assertEquals("o4-mini", client.state.value.snapshot.sessions[parent.id]?.model)
            assertEquals("full_auto", client.state.value.snapshot.sessions[parent.id]?.accessMode)

            client.archiveSession(host.id, child.id, archived = true).getOrThrow()
            assertTrue(client.listChildSessions(host.id, parent.id, includeArchived = false).getOrThrow().isEmpty())
            assertEquals(1, client.listChildSessions(host.id, parent.id, includeArchived = true).getOrThrow().size)

            client.submitAnnotationsJSON(
                host.id,
                """{"session_id":"${parent.id}","prompt":"Fix lint","annotations":[]}""",
            ).getOrThrow()
            assertTrue(client.submitAnnotationsJSON(host.id, "{bad-json").isFailure)

            client.upsertMemoryJSON(
                host.id,
                """{"project_id":"${proj.id}","session_id":"${parent.id}","scope":"project","key":"k1","content":"v1","tags":["mobile"]}""",
            ).getOrThrow()
            assertTrue(client.upsertMemoryJSON(host.id, "{bad-json").isFailure)
            val memories = client.listMemories(host.id, proj.id, scope = "project").getOrThrow()
            assertEquals(1, memories.size)
            assertEquals("k1", memories.first().key)

            client.removeWorktree(host.id, proj.id, wt.id, force = true).getOrThrow()
            assertFalse(client.listWorktrees(host.id, proj.id).getOrThrow().any { it.id == wt.id })

            client.close()
        }

    @Test
    fun `demo preview bridge client supports session lineage handoff and memory operations`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()
            val child = demo.forkSession(
                hostId = "host-devbox",
                sessionId = "sess-ssh-pinning",
                title = "Forked Pinning",
                targetHarness = "codex",
                targetModel = "gpt-5-codex",
                createWorktree = true,
            ).getOrThrow()
            assertEquals("sess-ssh-pinning", child.parentSessionId)
            assertEquals("codex", child.harness)

            val preview = demo.previewSessionHandoff("host-devbox", child.id, "agy").getOrThrow()
            assertEquals("agy", preview.targetHarness)

            val mb = demo.mergeBackSession("host-devbox", child.id, "Looks good", startTurn = false).getOrThrow()
            assertEquals("sess-ssh-pinning", mb.parentSessionId)
            assertTrue(mb.queuedForNextTurn)

            demo.upsertMemoryJSON(
                "host-devbox",
                """{"project_id":"proj-skein","scope":"project","key":"rule","content":"keep thin"}""",
            ).getOrThrow()
            assertEquals(1, demo.listMemories("host-devbox", "proj-skein").getOrThrow().size)
            demo.close()
        }
}
