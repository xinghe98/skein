package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.GomobileBridgeClient
import io.github.xinghe98.skein.core.mobile.Bridge
import io.github.xinghe98.skein.core.mobile.Mobile
import io.github.xinghe98.skein.core.mobile.SnapshotListener
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.ModelRoleConfig
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.PeerPolicy
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.PtyClosedEvent
import io.github.xinghe98.skein.protocol.PtyOutputEvent
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.UsageSummaryParams
import io.github.xinghe98.skein.security.StoredHostRecord
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import java.util.concurrent.atomic.AtomicInteger

@OptIn(ExperimentalCoroutinesApi::class)
class GomobileStubBridgeTest {

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    private fun expectedJavaTypeName(kotlinType: String): String {
        val nonNull = kotlinType.trim().removeSuffix("?")
        return when (nonNull) {
            "String" -> "java.lang.String"
            "Long" -> "long"
            "Int" -> "int"
            "Boolean" -> "boolean"
            "ByteArray" -> "[B"
            "EventListener" -> "io.github.xinghe98.skein.core.mobile.EventListener"
            "PhaseEventListener" -> "io.github.xinghe98.skein.core.mobile.PhaseEventListener"
            "TokenListener" -> "io.github.xinghe98.skein.core.mobile.TokenListener"
            "SyncProgressListener" -> "io.github.xinghe98.skein.core.mobile.SyncProgressListener"
            "SnapshotListener" -> "io.github.xinghe98.skein.core.mobile.SnapshotListener"
            "PTYListener" -> "io.github.xinghe98.skein.core.mobile.PTYListener"
            else -> nonNull
        }
    }

    @Test
    fun `kotlin gomobile stub matches 100 percent of mobile_contract_gen json interfaces constructor and all 96 bridge methods`() {
        val contractFile = locateRepoFile("protocol/mobile_contract_gen.json")
        val root = Json.parseToJsonElement(contractFile.readText(Charsets.UTF_8)).jsonObject

        // 1. Verify all 6 callback interfaces and every callback method signature
        val interfaces = root.getValue("interfaces").jsonArray
        assertEquals("Expected 6 gomobile callback interfaces", 6, interfaces.size)
        interfaces.forEach { ifaceElem ->
            val ifaceObj = ifaceElem.jsonObject
            val ifaceName = ifaceObj.getValue("name").jsonPrimitive.content
            val clazz = Class.forName("io.github.xinghe98.skein.core.mobile.$ifaceName")
            assertTrue("$ifaceName must be an interface", clazz.isInterface)

            ifaceObj.getValue("methods").jsonArray.forEach { methodElem ->
                val mObj = methodElem.jsonObject
                val kName = mObj.getValue("kotlin_name").jsonPrimitive.content
                val paramTypes = mObj.getValue("params").jsonArray.map { p ->
                    expectedJavaTypeName(p.jsonObject.getValue("kotlin_type").jsonPrimitive.content)
                }
                val match = clazz.methods.firstOrNull { m ->
                    m.name == kName && m.parameterTypes.map { it.name } == paramTypes
                }
                assertNotNull(
                    "Missing callback method $ifaceName.$kName(${paramTypes.joinToString(", ")})",
                    match,
                )
            }
        }

        // 2. Verify constructor Mobile.newBridge(EventListener?)
        val constructors = root.getValue("constructors").jsonArray
        assertEquals(1, constructors.size)
        val newBridgeMethod = Mobile::class.java.methods.firstOrNull { m ->
            m.name == "newBridge" &&
                m.parameterTypes.map { it.name } == listOf("io.github.xinghe98.skein.core.mobile.EventListener")
        }
        assertNotNull("Missing Mobile.newBridge(EventListener?)", newBridgeMethod)

        // 3. Verify ALL Bridge methods in mobile_contract_gen.json (96 total, including groupedSessionsJSON)
        val bridgeMethods = root.getValue("bridge_methods").jsonArray
        assertTrue("Expected at least 96 bridge methods in contract, got ${bridgeMethods.size}", bridgeMethods.size >= 96)

        val missing = mutableListOf<String>()
        bridgeMethods.forEach { methodElem ->
            val mObj = methodElem.jsonObject
            val kName = mObj.getValue("kotlin_name").jsonPrimitive.content
            val paramTypes = mObj.getValue("params").jsonArray.map { p ->
                expectedJavaTypeName(p.jsonObject.getValue("kotlin_type").jsonPrimitive.content)
            }
            val found = Bridge::class.java.methods.any { m ->
                m.name == kName && m.parameterTypes.map { it.name } == paramTypes
            }
            if (!found) {
                missing += "Bridge.$kName(${paramTypes.joinToString(", ")})"
            }
        }
        assertTrue(
            "Bridge stub is missing ${missing.size} contract methods:\n${missing.joinToString("\n")}",
            missing.isEmpty(),
        )

        val activitySummaryMethod = Bridge::class.java.methods.firstOrNull { m ->
            m.name == "sessionActivitySummaryJSON" &&
                m.parameterTypes.map { it.name } == listOf("java.lang.String")
        }
        assertNotNull("Missing Bridge.sessionActivitySummaryJSON(String)", activitySummaryMethod)

        val groupedSessionsMethod = Bridge::class.java.methods.firstOrNull { m ->
            m.name == "groupedSessionsJSON" &&
                m.parameterTypes.map { it.name } == listOf("java.lang.String", "java.lang.String", "java.lang.String")
        }
        assertNotNull("Missing Bridge.groupedSessionsJSON(String, String, String)", groupedSessionsMethod)

        val hydrateHostMethod = Bridge::class.java.methods.firstOrNull { m ->
            m.name == "hydrateHostWorkspace" &&
                m.parameterTypes.map { it.name } == listOf("java.lang.String")
        }
        assertNotNull("Missing Bridge.hydrateHostWorkspace(String)", hydrateHostMethod)

        val hydrateTimelineMethod = Bridge::class.java.methods.firstOrNull { m ->
            m.name == "hydrateSessionTimeline" &&
                m.parameterTypes.map { it.name } == listOf("java.lang.String", "java.lang.String")
        }
        assertNotNull("Missing Bridge.hydrateSessionTimeline(String, String)", hydrateTimelineMethod)

        val hydrateTimelineJsonMethod = Bridge::class.java.methods.firstOrNull { m ->
            m.name == "hydrateSessionTimelineJSON" &&
                m.parameterTypes.map { it.name } == listOf("java.lang.String", "java.lang.String")
        }
        assertNotNull("Missing Bridge.hydrateSessionTimelineJSON(String, String)", hydrateTimelineJsonMethod)
    }

    @Test
    fun `gomobile stub bridge executes all 6 Layer 1 Presenter methods accurately`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val client = GomobileBridgeClient(ioDispatcher = dispatcher, snapshotDispatcher = dispatcher)

            val host = HostInfo(
                id = "host-pres",
                name = "presenter-box",
                mode = ProtocolConstants.TRANSPORT_LOCAL,
                address = "ws://127.0.0.1:49280/ws",
            )
            client.restoreHosts(listOf(StoredHostRecord(host, "tok-pres")))
            client.connectHost(host.id).getOrThrow()

            val proj = client.openProjectWithName(host.id, "/srv/repos/skein", "skein").getOrThrow()
            val wt = client.createWorktree(host.id, proj.id, "feat/kmp", "main").getOrThrow()
            val sess = client.createSessionAdvanced(
                hostId = host.id,
                projectId = proj.id,
                worktreeId = wt.id,
                title = "Presenter Parity",
                harness = ProtocolConstants.HARNESS_CODEX,
            ).getOrThrow()

            client.startTurn(host.id, sess.id, "Verify presenter bridge").getOrThrow()

            // 1. buildInterleavedTimeline
            val timelineItems = client.buildInterleavedTimeline(sess.id)
            assertTrue("Expected non-empty interleaved timeline items", timelineItems.isNotEmpty())

            // 2. buildAttentionBuckets
            val buckets = client.buildAttentionBuckets()
            val allBucketEntries = buckets.needsYou + buckets.working + buckets.ready + buckets.settled
            assertTrue(allBucketEntries.any { it.sessionId == sess.id })

            // 3. validateLinearMerge
            val emptyRes = client.validateLinearMerge("squash", "  ", "skein", "Fix build")
            assertFalse(emptyRes.valid)
            assertEquals("empty", emptyRes.errorCode)
            assertTrue(emptyRes.defaultTitle.startsWith("feat(skein):"))

            val bareRes = client.validateLinearMerge("squash", "Merge branch 'feat/kmp'", "skein", "Fix build")
            assertFalse(bareRes.valid)
            assertEquals("bare_merge_title", bareRes.errorCode)

            val okRes = client.validateLinearMerge("squash", "feat(mobile): kmp presenter", "skein", "Fix build")
            assertTrue(okRes.valid)

            // 4. rankWorktreeFiles
            val ranked = client.rankWorktreeFiles(
                files = listOf("pkg/mobile/presenter.go", "docs/notes.md", "apps/mobile/Presenter.kt"),
                modified = listOf("pkg/mobile/presenter.go"),
                query = "presenter",
                limit = 10,
            )
            assertEquals(2, ranked.size)
            assertEquals("pkg/mobile/presenter.go", ranked.first().path)
            assertTrue(ranked.first().modified)

            // 5. windowPlanSteps
            val nineSteps = (1..9).map { idx ->
                val status = when {
                    idx < 5 -> ProtocolConstants.PLAN_DONE
                    idx == 5 -> ProtocolConstants.PLAN_IN_PROGRESS
                    else -> ProtocolConstants.PLAN_PENDING
                }
                PlanStep(id = "p$idx", title = "Step $idx", status = status)
            }
            val windowed = client.windowPlanSteps(nineSteps, maxUnwindowed = 6, windowSize = 3)
            assertEquals(listOf("p4", "p5", "p6"), windowed.map { it.id })

            // 6. computeLiveActivityState
            val live = client.computeLiveActivityState()
            assertNotNull(live)
            assertTrue(live.status.isNotBlank())

            // 7. groupedSessions & groupedSessionsJSON
            val projectGroups = client.groupedSessions(SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED, "")
            assertEquals(1, projectGroups.size)
            assertEquals("project:${proj.id}", projectGroups.first().key)
            assertEquals(listOf(sess.id), projectGroups.first().sessionIds)

            val groupedRaw = client.groupedSessionsJSON("harness", "created", "")
            val decodedGroups = ProtocolJson.decodeFromString<List<SidebarGroup>>(groupedRaw)
            assertEquals(1, decodedGroups.size)
            assertEquals("harness:codex", decodedGroups.first().key)

            client.close()
        }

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
                    """{"schema_version":"v1","host_name":"partial-url","relay":{"relay_url":"https://relay.example.net"}}""",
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
    fun `gomobile bridge client forwards project worktree session handoff and memory methods`() =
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

            val renamed = client.renameSession(host.id, parent.id, "Renamed Root").getOrThrow()
            assertEquals("Renamed Root", renamed.title)

            client.setSessionModel(host.id, parent.id, "o4-mini").getOrThrow()
            client.setSessionAccessMode(host.id, parent.id, "full_auto").getOrThrow()
            assertEquals("o4-mini", client.state.value.snapshot.sessions[parent.id]?.model)
            assertEquals("full_auto", client.state.value.snapshot.sessions[parent.id]?.accessMode)

            val queuedAtt = ContextAttachment(kind = "file", path = "pkg/mobile/bridge.go", startLine = 10, endLine = 20)
            val queued = client.queueTurn(
                host.id,
                parent.id,
                "Auto-steer follow-up",
                listOf(queuedAtt),
            ).getOrThrow()
            assertTrue(queued.queueId.isNotBlank())
            assertEquals(parent.id, queued.sessionId)
            assertEquals(1, queued.position)
            val projectedQueued = client.state.value.snapshot.timelines[parent.id]?.queuedTurns.orEmpty()
            assertEquals(listOf("Auto-steer follow-up"), projectedQueued.map { it.prompt })
            assertEquals(listOf(queuedAtt), projectedQueued.first().attachments)

            client.dequeueTurn(host.id, parent.id, queued.queueId).getOrThrow()
            assertTrue(client.state.value.snapshot.timelines[parent.id]?.queuedTurns.orEmpty().isEmpty())

            client.archiveSession(host.id, parent.id, archived = true).getOrThrow()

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

            val stubActivity = client.sessionActivitySummary(parent.id).getOrThrow()
            assertEquals(0, stubActivity.totalCount)
            assertFalse(stubActivity.hasActivity)

            client.close()
        }

    @Test
    fun `demo preview bridge client supports session handoff memory and activity summary operations`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()
            val switched = demo.setSessionHarness("host-devbox", "sess-ssh-pinning", "codex", "gpt-5-codex").getOrThrow()
            assertEquals("codex", switched.harness)

            val preview = demo.previewSessionHandoff("host-devbox", "sess-ssh-pinning", "agy").getOrThrow()
            assertEquals("agy", preview.targetHarness)

            demo.upsertMemoryJSON(
                "host-devbox",
                """{"project_id":"proj-skein","scope":"project","key":"rule","content":"keep thin"}""",
            ).getOrThrow()
            assertEquals(1, demo.listMemories("host-devbox", "proj-skein").getOrThrow().size)

            // Running non-steerable demo session queues follow-up prompt (preserving attachments) and supports dequeue
            val demoAtt = ContextAttachment(kind = "file", path = "eval/export.py")
            val qRes = demo.queueTurn(
                "host-lab-gpu-01",
                "sess-eval-export",
                "Run full FP8 sanity check",
                listOf(demoAtt),
            ).getOrThrow()
            assertTrue(qRes.queueId.isNotBlank())
            assertEquals("sess-eval-export", qRes.sessionId)
            assertEquals(1, qRes.position)
            val demoQueued = demo.state.value.snapshot.timelines["sess-eval-export"]?.queuedTurns.orEmpty()
            assertEquals(listOf("Run full FP8 sanity check"), demoQueued.map { it.prompt })
            assertEquals(listOf(demoAtt), demoQueued.first().attachments)

            demo.dequeueTurn("host-lab-gpu-01", "sess-eval-export", qRes.queueId).getOrThrow()
            assertTrue(demo.state.value.snapshot.timelines["sess-eval-export"]?.queuedTurns.orEmpty().isEmpty())

            // Idle demo session starts turn immediately (position == 0)
            val beforeIdleCount = demo.state.value.snapshot.timelines["sess-relay-bench"]?.messages?.size ?: 0
            val idleRes = demo.queueTurn("host-lab-gpu-01", "sess-relay-bench", "Run bench again").getOrThrow()
            assertEquals(0, idleRes.position)
            assertTrue(
                (demo.state.value.snapshot.timelines["sess-relay-bench"]?.messages?.size ?: 0) > beforeIdleCount,
            )

            // Activity summary roundtrip on DemoPreviewBridgeClient (deduplicated counts + active item + subagent chip)
            val summary = demo.sessionActivitySummary("sess-ssh-pinning").getOrThrow()
            assertTrue(summary.hasActivity)
            assertEquals(2, summary.commandCount)
            assertEquals(1, summary.toolCount)
            assertEquals(2, summary.editedFileCount)
            assertEquals(1, summary.subagentCount)
            assertEquals(1, summary.activeCount)
            assertEquals(1, summary.activeCommandCount)
            assertEquals(0, summary.failedCount)
            assertEquals(5, summary.totalCount)
            assertEquals(listOf("tc-test-01"), summary.activeItems().map { it.id })
            assertEquals(listOf("wl-02"), summary.subagentItems().map { it.id })

            val unknownSummary = demo.sessionActivitySummary("nonexistent-session").getOrThrow()
            assertFalse(unknownSummary.hasActivity)
            assertEquals(0, unknownSummary.totalCount)

            // Demo sessions have distinct createdAt vs updatedAt so sort order flips cleanly.
            val demoUpdatedRecent = demo.groupedSessions(SessionGroupMode.RECENT, SessionSortOrder.UPDATED, "")
            val demoCreatedRecent = demo.groupedSessions(SessionGroupMode.RECENT, SessionSortOrder.CREATED, "")
            assertEquals(1, demoUpdatedRecent.size)
            assertEquals(1, demoCreatedRecent.size)
            assertEquals("sess-ssh-pinning", demoUpdatedRecent.first().sessionIds.first())
            assertEquals("sess-relay-bench", demoCreatedRecent.first().sessionIds.first())

            demo.close()
        }

    @Test
    fun `gomobile stub bridge covers snapshot listener, 14-key snapshot, pty, peer, queue, plan, pair and rules`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val snapshotTicks = AtomicInteger(0)
            val directBridge = Mobile.newBridge(null)
            directBridge.setSnapshotListener(object : SnapshotListener {
                override fun onSnapshotUpdated(revision: Long, immediate: Boolean) {
                    snapshotTicks.incrementAndGet()
                }
            })

            val rawSnap = directBridge.snapshotJSON()
            val snapObj = ProtocolJson.parseToJsonElement(rawSnap).jsonObject
            val expectedTopKeys = setOf(
                "hosts", "projects", "worktrees", "branches", "worktree_files",
                "sessions", "session_commands", "timelines", "diffs", "plans",
                "approvals", "peer_overlaps", "peer_presences", "peer_policies",
            )
            assertEquals(expectedTopKeys, snapObj.keys)
            directBridge.close()

            val client = GomobileBridgeClient(
                ioDispatcher = dispatcher,
                snapshotDispatcher = dispatcher,
            )

            val manualHost = HostInfo(
                id = "host-local-1",
                name = "local-dev",
                mode = ProtocolConstants.TRANSPORT_LOCAL,
                address = "ws://127.0.0.1:49280/ws",
            )
            client.restoreHosts(listOf(StoredHostRecord(manualHost, "tok-abc", lastSeq = 77L)))
            client.connectHost(manualHost.id).getOrThrow()
            client.hydrateHostWorkspace(manualHost.id).getOrThrow()
            assertEquals(77L, client.state.value.snapshot.hosts.first { it.host.id == manualHost.id }.syncLocalSeq)

            val proj = client.openProjectWithName(manualHost.id, "/srv/repos/core", "Core Repo").getOrThrow()
            assertEquals("Core Repo", proj.name)
            val wt = client.createWorktree(manualHost.id, proj.id, "feat/kmp-parity", "main").getOrThrow()
            val branches = client.listBranches(manualHost.id, proj.id).getOrThrow()
            assertTrue(branches.any { it.name == "main" && it.isDefault })
            assertTrue(branches.any { it.name == "feat/kmp-parity" && it.worktreeId == wt.id })

            val filesRes = client.listWorktreeFiles(manualHost.id, wt.id, query = "bridge", limit = 10).getOrThrow()
            assertTrue(filesRes.files.any { it.contains("bridge.go") })

            val samplePatch = """
                diff --git a/pkg/mobile/bridge.go b/pkg/mobile/bridge.go
                --- a/pkg/mobile/bridge.go
                +++ b/pkg/mobile/bridge.go
                @@ -10,3 +10,4 @@ package mobile
                 import (
                 	"context"
                +	"strings"
                 )
            """.trimIndent() + "\n"
            val parsedFiles = client.parseUnifiedPatch(samplePatch)
            assertEquals(1, parsedFiles.size)
            assertEquals("pkg/mobile/bridge.go", parsedFiles[0].path)
            assertEquals(1, parsedFiles[0].hunks.size)
            val singleHunk = client.formatSingleHunkPatch(parsedFiles[0], 0).getOrThrow()
            assertTrue(singleHunk.contains("+\t\"strings\""))
            assertTrue(client.formatSingleHunkPatch(parsedFiles[0], 99).isFailure)
            client.applyHunk(manualHost.id, wt.id, singleHunk).getOrThrow()
            client.revertHunk(manualHost.id, wt.id, singleHunk).getOrThrow()

            val sess = client.createSessionAdvanced(
                hostId = manualHost.id,
                projectId = proj.id,
                worktreeBranch = "feat/sess-branch",
                baseBranch = "main",
                title = "Parity Thread",
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5-codex",
                reasoningEffort = "high",
                accessMode = ProtocolConstants.ACCESS_AUTO_EDIT,
                createWorktree = true,
            ).getOrThrow()
            assertEquals("high", sess.reasoningEffort)
            assertEquals(sess.id, client.getSession(manualHost.id, sess.id).getOrThrow().id)
            client.hydrateSessionTimeline(manualHost.id, sess.id).getOrThrow()
            assertTrue(client.listSessions(manualHost.id, proj.id, includeArchived = true).getOrThrow().any { it.id == sess.id })

            val switched = client.setSessionHarnessWithEffort(
                manualHost.id,
                sess.id,
                ProtocolConstants.HARNESS_OMP,
                "claude-sonnet-4",
                "max",
            ).getOrThrow()
            assertEquals("omp", switched.harness)
            assertEquals("max", switched.reasoningEffort)

            client.setSessionModelWithEffort(manualHost.id, sess.id, "claude-opus-4", "high").getOrThrow()
            assertEquals("claude-opus-4", client.state.value.snapshot.sessions[sess.id]?.model)
            assertEquals("high", client.state.value.snapshot.sessions[sess.id]?.reasoningEffort)

            val cmds = client.listSessionCommands(manualHost.id, sess.id).getOrThrow()
            assertTrue(cmds.any { it.name == "plan" })
            val harnesses = client.refreshHarnessModels(manualHost.id, harness = "codex", force = true).getOrThrow()
            assertEquals(1, harnesses.size)
            assertEquals("codex", harnesses.first().kind)

            val msgId = client.startTurnWithAttachments(
                manualHost.id,
                sess.id,
                "Inspect bridge",
                listOf(ContextAttachment(kind = "file", path = "pkg/mobile/bridge.go")),
            ).getOrThrow()
            assertTrue(msgId.isNotBlank())
            val steerId = client.steerTurnWithAnnotations(manualHost.id, sess.id, "turn-1", "Keep it concise").getOrThrow()
            assertTrue(steerId.isNotBlank())

            val queued = client.queueTurn(manualHost.id, sess.id, "Follow-up task").getOrThrow()
            assertEquals(1, queued.position)
            assertEquals(1, client.state.value.snapshot.timelines[sess.id]?.queuedTurns?.size)
            client.dequeueTurn(manualHost.id, sess.id, queued.queueId).getOrThrow()
            assertTrue(client.state.value.snapshot.timelines[sess.id]?.queuedTurns.orEmpty().isEmpty())

            client.updatePlan(
                manualHost.id,
                sess.id,
                listOf(PlanStep("s1", "Verify stub parity", ProtocolConstants.PLAN_DONE)),
                sendToAgent = true,
            ).getOrThrow()
            assertEquals(1, client.state.value.snapshot.plans[sess.id]?.size)

            val defaultPolicy = client.getPeerPolicy(manualHost.id, proj.id).getOrThrow()
            assertEquals(ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE, defaultPolicy.policy)
            assertTrue(defaultPolicy.steerOnConflict)

            val newPolicy = PeerPolicy(
                policy = ProtocolConstants.PEER_POLICY_ASK_ON_WAKE,
                ambient = ProtocolConstants.PEER_AMBIENT_DELTA,
                steerOnConflict = false,
            )
            client.setPeerPolicy(manualHost.id, proj.id, newPolicy).getOrThrow()
            val fetchedPolicy = client.getPeerPolicy(manualHost.id, proj.id).getOrThrow()
            assertEquals(ProtocolConstants.PEER_POLICY_ASK_ON_WAKE, fetchedPolicy.policy)
            assertFalse(fetchedPolicy.steerOnConflict)
            val peerList = client.listPeers(manualHost.id, proj.id).getOrThrow()
            assertEquals(ProtocolConstants.PEER_POLICY_ASK_ON_WAKE, peerList.policy.policy)
            val peerMsgs = client.listPeerMessages(manualHost.id, sessionId = sess.id, limit = 20).getOrThrow()
            assertNotNull(peerMsgs.messages)
            client.refreshHostPeers(manualHost.id).getOrThrow()

            val invite = client.createPairInvite(manualHost.id).getOrThrow()
            assertTrue(invite.oneTimeCode.startsWith("SKN-"))
            val paired = client.listPairedClients(manualHost.id).getOrThrow()
            assertTrue(paired.isNotEmpty())
            client.revokePairedClient(manualHost.id, paired.first().id).getOrThrow()
            assertTrue(client.listPairedClients(manualHost.id).getOrThrow().first().revoked)

            assertEquals(
                ProtocolConstants.BOUNDARY_DESTRUCTIVE_GIT,
                client.classifyApprovalBoundary(ApprovalRequest(command = "git push --force origin main"), "/srv/repo"),
            )
            assertEquals(
                ProtocolConstants.BOUNDARY_SECRETS,
                client.classifyApprovalBoundary(ApprovalRequest(kind = ProtocolConstants.APPROVAL_FILE_EDIT, filePath = "/srv/repo/.env"), "/srv/repo"),
            )
            assertEquals(
                ProtocolConstants.BOUNDARY_NETWORK,
                client.classifyApprovalBoundary(ApprovalRequest(command = "curl https://example.com"), "/srv/repo"),
            )
            assertEquals(
                ProtocolConstants.BOUNDARY_OUTSIDE_WORKSPACE,
                client.classifyApprovalBoundary(ApprovalRequest(kind = ProtocolConstants.APPROVAL_FILE_EDIT, filePath = "/etc/hosts"), "/srv/repo"),
            )
            assertEquals(
                ProtocolConstants.BOUNDARY_WORKSPACE_WRITE,
                client.classifyApprovalBoundary(ApprovalRequest(kind = ProtocolConstants.APPROVAL_FILE_EDIT, filePath = "/srv/repo/main.go"), "/srv/repo"),
            )
            assertEquals(
                ProtocolConstants.BOUNDARY_COMMAND,
                client.classifyApprovalBoundary(ApprovalRequest(command = "go test ./..."), "/srv/repo"),
            )
            assertEquals(
                ProtocolConstants.BOUNDARY_PEER_WAKE,
                client.classifyApprovalBoundary(ApprovalRequest(boundary = ProtocolConstants.BOUNDARY_PEER_WAKE), "/srv/repo"),
            )

            val stats = listOf(
                DiffFileStat("go.sum", additions = 200),
                DiffFileStat("docs/README.md", additions = 20),
                DiffFileStat("internal/core.go", additions = 15),
                DiffFileStat("internal/core_test.go", additions = 80),
            )
            val smart = client.orderDiffFiles(stats, ProtocolConstants.DIFF_ORDER_SMART)
            assertEquals("internal/core.go", smart[0].stat.path)
            assertEquals(ProtocolConstants.DIFF_IMPORTANCE_CORE, smart[0].importance)
            assertEquals(ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING, smart[1].importance)
            assertEquals(ProtocolConstants.DIFF_IMPORTANCE_MUTED, smart[2].importance)
            val alpha = client.orderDiffFiles(stats, ProtocolConstants.DIFF_ORDER_ALPHA)
            assertEquals("docs/README.md", alpha[0].stat.path)

            val outputs = mutableListOf<PtyOutputEvent>()
            val closures = mutableListOf<PtyClosedEvent>()
            val outJob = launch(dispatcher) { client.ptyOutput.collect { outputs += it } }
            val closeJob = launch(dispatcher) { client.ptyClosed.collect { closures += it } }

            val ptyId = client.openPty(manualHost.id, wt.id, "/srv/repos/core", 100, 32).getOrThrow()
            client.resizePty(ptyId, 120, 40).getOrThrow()
            client.writePty(ptyId, "echo hello\n".toByteArray()).getOrThrow()
            client.closePty(ptyId).getOrThrow()

            assertTrue(outputs.any { it.ptyId == ptyId && it.text.contains("echo hello") })
            assertTrue(closures.any { it.ptyId == ptyId })

            outJob.cancel()
            closeJob.cancel()

            client.removeProject(manualHost.id, proj.id).getOrThrow()
            assertFalse(client.state.value.snapshot.projects.any { it.id == proj.id })
            client.close()
        }

    @Test
    fun `demo preview bridge exposes rich parity state and simulated remote pty`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val demo = DemoPreviewBridgeClient()
            val snap = demo.state.value.snapshot

            assertTrue(snap.worktrees.isNotEmpty())
            assertTrue(snap.branches["proj-skein"].orEmpty().any { it.worktreeId.isBlank() })
            assertTrue(snap.diffs["wt-auth"]?.patch.orEmpty().isNotBlank())
            assertTrue(snap.plans["sess-ssh-pinning"].orEmpty().size >= 3)
            assertTrue(snap.peerOverlaps["proj-skein"].orEmpty().isNotEmpty())
            assertTrue(snap.timelines["sess-ssh-pinning"]?.peerMessages.orEmpty().isNotEmpty())
            assertTrue(snap.timelines["sess-ssh-pinning"]?.queuedTurns.orEmpty().isNotEmpty())

            val outputs = mutableListOf<PtyOutputEvent>()
            val closures = mutableListOf<PtyClosedEvent>()
            val outJob = launch(dispatcher) { demo.ptyOutput.collect { outputs += it } }
            val closeJob = launch(dispatcher) { demo.ptyClosed.collect { closures += it } }

            val ptyId = demo.openPty("host-devbox", "wt-auth").getOrThrow()
            demo.writePty(ptyId, "pwd\n".toByteArray()).getOrThrow()
            demo.writePty(ptyId, "exit\n".toByteArray()).getOrThrow()

            assertTrue(outputs.any { it.text.contains("/srv/worktrees/wt-auth") })
            assertTrue(closures.any { it.ptyId == ptyId })

            outJob.cancel()
            closeJob.cancel()
            demo.close()
        }

    @Test
    fun `gomobile bridge client forwards getUsageSummary through Android stub`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val client = GomobileBridgeClient(ioDispatcher = dispatcher, snapshotDispatcher = dispatcher)

            val host = HostInfo(
                id = "host-usage-stub",
                name = "usage-box",
                mode = ProtocolConstants.TRANSPORT_LOCAL,
                address = "ws://127.0.0.1:49280/ws",
            )
            client.restoreHosts(listOf(StoredHostRecord(host, "tok-usage")))
            client.connectHost(host.id).getOrThrow()

            val allRes = client.getUsageSummary("", UsageSummaryParams(range = "7d")).getOrThrow()
            assertEquals("7d", allRes.range)
            assertEquals(0L, allRes.totals.turns)

            val hostRes = client.getUsageSummary(host.id, UsageSummaryParams(range = "today")).getOrThrow()
            assertEquals(host.id, hostRes.hostId)
            assertEquals("today", hostRes.range)

            client.close()
        }

    @Test
    fun `gomobile bridge client pins sessions via setSessionStateParamsJSON, updates groupedSessions, and clears pin on archive`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val client = GomobileBridgeClient(ioDispatcher = dispatcher, snapshotDispatcher = dispatcher)

            val host = HostInfo(
                id = "host-pin-stub",
                name = "pin-box",
                mode = ProtocolConstants.TRANSPORT_LOCAL,
                address = "ws://127.0.0.1:49280/ws",
            )
            client.restoreHosts(listOf(StoredHostRecord(host, "tok-pin")))
            client.connectHost(host.id).getOrThrow()

            val proj = client.openProjectWithName(host.id, "/srv/repos/pin", "pin-repo").getOrThrow()
            val s1 = client.createSessionAdvanced(host.id, proj.id, title = "First").getOrThrow()
            val s2 = client.createSessionAdvanced(host.id, proj.id, title = "Second").getOrThrow()
            val origUpdatedAt = s1.updatedAt

            val pinned = client.setSessionState(host.id, s1.id, pinned = true).getOrThrow()
            assertTrue(pinned.pinned)
            assertEquals(origUpdatedAt, pinned.updatedAt)
            assertTrue(client.state.value.snapshot.sessions[s1.id]?.pinned == true)

            val groups = client.groupedSessions(SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
            assertEquals(ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED, groups.first().kind)
            assertEquals(listOf(s1.id), groups.first().sessionIds)
            assertEquals(listOf(s2.id), groups.first { it.key == "project:${proj.id}" }.sessionIds)

            // Archiving clears pinned flag on stub session
            client.archiveSession(host.id, s1.id, archived = true).getOrThrow()
            val allSessions = client.listSessions(host.id, includeArchived = true).getOrThrow()
            val archivedS1 = allSessions.first { it.id == s1.id }
            assertTrue(archivedS1.archived)
            assertFalse("Archiving must clear pinned flag in Android stub", archivedS1.pinned)

            client.close()
        }

    @Test
    fun `gomobile bridge client roundtrips listRoles and setRoles with snapshot persistence`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val client = GomobileBridgeClient(ioDispatcher = dispatcher, snapshotDispatcher = dispatcher)

            val host = HostInfo(
                id = "host-roles-stub",
                name = "roles-box",
                mode = ProtocolConstants.TRANSPORT_LOCAL,
                address = "ws://127.0.0.1:49280/ws",
            )
            client.restoreHosts(listOf(StoredHostRecord(host, "tok-roles")))
            client.connectHost(host.id).getOrThrow()

            val initial = client.listRoles(host.id, refresh = false).getOrThrow()
            assertEquals(listOf("default", "fast", "review", "plan"), initial.map { it.name })
            assertTrue(initial.all { it.builtin && !it.configured })

            val saved = client.setRoles(
                host.id,
                mapOf(
                    "default" to ModelRoleConfig(
                        harness = ProtocolConstants.HARNESS_OMP,
                        model = "claude-sonnet-4",
                        effort = "high",
                        ephemeral = false,
                        fallback = listOf(ModelRoleTarget(harness = ProtocolConstants.HARNESS_CODEX, model = "gpt-5.3-codex")),
                    ),
                    "security_audit" to ModelRoleConfig(
                        harness = ProtocolConstants.HARNESS_CODEX,
                        model = "gpt-5.3-codex",
                        effort = "xhigh",
                        accessMode = ProtocolConstants.ACCESS_PLAN,
                        whenHint = "Audit cryptographic boundaries",
                        ephemeral = true,
                    ),
                ),
            ).getOrThrow()

            val defaultRole = saved.first { it.name == "default" }
            assertTrue(defaultRole.configured)
            assertTrue(defaultRole.available)
            assertEquals(ProtocolConstants.HARNESS_OMP, defaultRole.target.harness)
            assertEquals(1, defaultRole.fallback.size)
            assertFalse(defaultRole.ephemeral)

            val customRole = saved.first { it.name == "security_audit" }
            assertFalse(customRole.builtin)
            assertTrue(customRole.configured)
            assertTrue(customRole.ephemeral)
            assertEquals(ProtocolConstants.ACCESS_PLAN, customRole.accessMode)

            val snapHost = client.state.value.snapshot.hosts.first { it.host.id == host.id }
            assertEquals(5, snapHost.roles.size)

            // Custom role literally named "roles" must NOT be misinterpreted as a {"roles": {...}} wrapper
            val roleNamedRoles = client.setRoles(
                host.id,
                mapOf(
                    "roles" to ModelRoleConfig(
                        harness = ProtocolConstants.HARNESS_CODEX,
                        model = "gpt-5.3-codex",
                        effort = "high",
                    ),
                ),
            ).getOrThrow()
            val literalRolesEntry = roleNamedRoles.firstOrNull { it.name == "roles" }
            assertNotNull("Custom role named 'roles' must roundtrip cleanly", literalRolesEntry)
            assertFalse(literalRolesEntry!!.builtin)
            assertTrue(literalRolesEntry.configured)
            assertEquals(ProtocolConstants.HARNESS_CODEX, literalRolesEntry.target.harness)

            client.close()
        }
}
