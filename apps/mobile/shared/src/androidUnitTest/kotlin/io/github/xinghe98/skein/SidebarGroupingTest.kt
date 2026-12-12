package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionSourceContext
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.StateSnapshot
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class SidebarGroupingTest {

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    private fun sampleSnapshot(): StateSnapshot = StateSnapshot(
        hosts = listOf(
            HostState(
                host = HostInfo(
                    id = "host-dev",
                    name = "devbox",
                    mode = ProtocolConstants.TRANSPORT_SSH,
                ),
                activeMode = ProtocolConstants.TRANSPORT_SSH,
            ),
            HostState(
                host = HostInfo(
                    id = "host-local",
                    name = "local",
                    mode = ProtocolConstants.TRANSPORT_LOCAL,
                ),
                activeMode = ProtocolConstants.TRANSPORT_LOCAL,
            ),
            HostState(
                host = HostInfo(
                    id = "host-gpu",
                    name = "gpu-01",
                    mode = ProtocolConstants.TRANSPORT_RELAY,
                ),
                activeMode = ProtocolConstants.TRANSPORT_RELAY,
            ),
        ),
        projects = listOf(
            Project(id = "proj-a", hostId = "host-local", name = "skein"),
            Project(id = "proj-b", hostId = "host-dev", name = "api-srv"),
            Project(id = "proj-empty", hostId = "host-local", name = "empty-repo"),
        ),
        sessions = mapOf(
            // Created earliest, updated latest!
            "s-appr" to Session(
                id = "s-appr",
                projectId = "proj-b",
                hostId = "host-dev",
                title = "SSH keepalive",
                harness = ProtocolConstants.HARNESS_OMP,
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                unreadApprovals = 1,
                createdAt = "2026-12-06T07:00:00Z",
                updatedAt = "2026-12-06T09:59:00Z",
                sourceContext = SessionSourceContext(branch = "feat/keepalive"),
            ),
            "s-work" to Session(
                id = "s-work",
                projectId = "proj-a",
                hostId = "host-local",
                title = "Sidebar polish",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_RUNNING,
                createdAt = "2026-12-06T08:00:00Z",
                updatedAt = "2026-12-06T09:55:00Z",
                sourceContext = SessionSourceContext(branch = "feat/sidebar-groups"),
            ),
            "s-opencode" to Session(
                id = "s-opencode",
                projectId = "proj-b",
                hostId = "host-gpu",
                title = "GPU eval export",
                harness = ProtocolConstants.HARNESS_OPENCODE,
                status = ProtocolConstants.SESSION_IDLE,
                createdAt = "2026-12-06T09:00:00Z",
                updatedAt = "2026-12-06T09:40:00Z",
            ),
            // Created latest, updated earliest! Uses wire "agy" -> normalizes to "antigravity".
            "s-idle" to Session(
                id = "s-idle",
                projectId = "proj-a",
                hostId = "host-local",
                title = "ACP docs",
                harness = ProtocolConstants.HARNESS_AGY,
                status = ProtocolConstants.SESSION_IDLE,
                createdAt = "2026-12-06T09:50:00Z",
                updatedAt = "2026-12-06T09:30:00Z",
            ),
        ),
        approvals = mapOf(
            "s-appr" to listOf(ApprovalRequest(approvalId = "ap-1", sessionId = "s-appr")),
        ),
    )

    @Test
    fun `defaults normalize to PROJECTS and UPDATED and cycle visits all 6 modes`() {
        assertEquals(SessionGroupMode.PROJECTS, SessionGroupMode.fromWireValue(""))
        assertEquals(SessionGroupMode.PROJECTS, SessionGroupMode.fromWireValue(null))
        assertEquals(SessionGroupMode.PROJECTS, SessionGroupMode.fromWireValue("unknown"))
        assertEquals(SessionGroupMode.STATUS, SessionGroupMode.fromWireValue("  STATUS "))
        assertFalse(SessionGroupMode.isValid("invalid"))
        assertTrue(SessionGroupMode.isValid("harness"))

        assertEquals(SessionSortOrder.UPDATED, SessionSortOrder.fromWireValue(""))
        assertEquals(SessionSortOrder.UPDATED, SessionSortOrder.fromWireValue(null))
        assertEquals(SessionSortOrder.UPDATED, SessionSortOrder.fromWireValue("invalid"))
        assertEquals(SessionSortOrder.CREATED, SessionSortOrder.fromWireValue("CREATED"))
        assertFalse(SessionSortOrder.isValid("invalid"))
        assertTrue(SessionSortOrder.isValid("created"))

        var cur = SessionGroupMode.PROJECTS
        val visited = mutableListOf<SessionGroupMode>()
        repeat(6) {
            visited += cur
            cur = SidebarGroupingFallback.nextGroupMode(cur)
        }
        assertEquals(SessionGroupMode.PROJECTS, cur)
        assertEquals(SessionGroupMode.entries, visited)
    }

    @Test
    fun `go canonical SidebarGroup JSON array deserializes cleanly with optional fields`() {
        val rawJson = """
            [
              {
                "key": "project:proj-a",
                "kind": "project",
                "label": "skein",
                "subtitle": "local",
                "project_id": "proj-a",
                "host_id": "host-local",
                "session_ids": ["s-work", "s-idle"],
                "total_count": 2
              },
              {
                "key": "harness:agy",
                "kind": "harness",
                "label": "agy",
                "harness": "agy",
                "session_ids": ["s-idle"],
                "total_count": 1
              }
            ]
        """.trimIndent()

        val decoded = ProtocolJson.decodeFromString<List<SidebarGroup>>(rawJson)
        assertEquals(2, decoded.size)

        val first = decoded[0]
        assertEquals("project:proj-a", first.key)
        assertEquals("project", first.kind)
        assertEquals("skein", first.label)
        assertEquals("local", first.subtitle)
        assertEquals("proj-a", first.projectId)
        assertEquals("host-local", first.hostId)
        assertEquals("", first.harness)
        assertEquals(listOf("s-work", "s-idle"), first.sessionIds)
        assertEquals(2, first.totalCount)

        val second = decoded[1]
        assertEquals("harness:agy", second.key)
        assertEquals("agy", second.harness)
        assertEquals("", second.projectId)
        assertEquals("", second.subtitle)
        assertEquals(listOf("s-idle"), second.sessionIds)
        assertEquals(1, second.totalCount)
    }

    @Test
    fun `projects mode retains empty projects when query is blank and removes them on search`() {
        val snap = sampleSnapshot()

        val groupsUpdated = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "",
        )
        assertEquals(3, groupsUpdated.size)
        assertEquals("project:proj-a", groupsUpdated[0].key)
        assertEquals("skein", groupsUpdated[0].label)
        assertEquals("local", groupsUpdated[0].subtitle)
        assertEquals(listOf("s-work", "s-idle"), groupsUpdated[0].sessionIds)

        assertEquals("project:proj-b", groupsUpdated[1].key)
        assertEquals(listOf("s-appr", "s-opencode"), groupsUpdated[1].sessionIds)

        // Empty project retained when query is blank.
        assertEquals("project:proj-empty", groupsUpdated[2].key)
        assertEquals("empty-repo", groupsUpdated[2].label)
        assertTrue(groupsUpdated[2].sessionIds.isEmpty())
        assertEquals(0, groupsUpdated[2].totalCount)

        // Sort by Created flips proj-a order (s-idle created newer than s-work).
        val groupsCreated = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.CREATED,
            query = "",
        )
        assertEquals(listOf("s-idle", "s-work"), groupsCreated[0].sessionIds)
        assertEquals(listOf("s-opencode", "s-appr"), groupsCreated[1].sessionIds)

        // Non-blank query filters out empty projects cleanly (including branch match).
        val filtered = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "keepalive",
        )
        assertEquals(1, filtered.size)
        assertEquals("proj-b", filtered[0].projectId)
        assertEquals(listOf("s-appr"), filtered[0].sessionIds)
    }

    @Test
    fun `status, attention, host, harness, and recent modes match Go rules and sort orders`() {
        val snap = sampleSnapshot()

        // 1. Attention: single ordered group [needs_you..., working..., settled...]
        val attn = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.ATTENTION, SessionSortOrder.UPDATED)
        assertEquals(1, attn.size)
        assertEquals("attention", attn[0].key)
        assertEquals(listOf("s-appr", "s-work", "s-opencode", "s-idle"), attn[0].sessionIds)

        // 2. Status: needs_you -> working -> settled
        val status = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.STATUS, SessionSortOrder.UPDATED)
        assertEquals(listOf("status:needs_you", "status:working", "status:settled"), status.map { it.key })
        assertEquals(listOf("s-appr"), status[0].sessionIds)
        assertEquals(listOf("s-work"), status[1].sessionIds)
        assertEquals(listOf("s-opencode", "s-idle"), status[2].sessionIds)

        val statusCreated = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.STATUS, SessionSortOrder.CREATED)
        assertEquals(listOf("s-idle", "s-opencode"), statusCreated[2].sessionIds)

        // 3. Host: local host first, then remote hosts alphabetically by host_id
        val hosts = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.HOST, SessionSortOrder.UPDATED)
        assertEquals(listOf("host-local", "host-dev", "host-gpu"), hosts.map { it.hostId })
        assertEquals(2, hosts[0].totalCount)
        assertEquals(ProtocolConstants.TRANSPORT_LOCAL, hosts[0].subtitle)
        assertEquals(ProtocolConstants.TRANSPORT_SSH, hosts[1].subtitle)
        assertEquals(ProtocolConstants.TRANSPORT_RELAY, hosts[2].subtitle)

        // 4. Harness: canonical codex -> omp -> opencode -> antigravity (agy normalized!)
        val harnesses = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.HARNESS, SessionSortOrder.UPDATED)
        assertEquals(
            listOf("codex", "omp", "opencode", "antigravity"),
            harnesses.map { it.harness },
        )
        assertEquals("harness:antigravity", harnesses[3].key)
        assertEquals(listOf("s-idle"), harnesses[3].sessionIds)

        // 5. Recent: flat chronological list (Updated desc vs Created desc)
        val recentUpd = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.RECENT, SessionSortOrder.UPDATED)
        assertEquals(1, recentUpd.size)
        assertEquals(listOf("s-appr", "s-work", "s-opencode", "s-idle"), recentUpd[0].sessionIds)

        val recentCrt = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.RECENT, SessionSortOrder.CREATED)
        assertEquals(1, recentCrt.size)
        assertEquals(listOf("s-idle", "s-opencode", "s-work", "s-appr"), recentCrt[0].sessionIds)
    }

    @Test
    fun `sidebar grouping handles orphan sessions, custom harnesses, and zero timestamps`() {
        val snap = StateSnapshot(
            sessions = mapOf(
                "s-z" to Session(
                    id = "s-z",
                    projectId = "",
                    hostId = "",
                    title = "Zero ts Z",
                    harness = "custom-agent",
                    createdAt = "0001-01-01T00:00:00Z",
                    updatedAt = "",
                ),
                "s-a" to Session(
                    id = "s-a",
                    projectId = "",
                    hostId = "",
                    title = "Zero ts A",
                    harness = "",
                    createdAt = "",
                    updatedAt = "",
                ),
            ),
        )

        val projects = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
        assertEquals(1, projects.size)
        assertEquals("project:unassigned", projects[0].key)
        // Equal missing timestamps tie-break deterministically by ID asc.
        assertEquals(listOf("s-a", "s-z"), projects[0].sessionIds)

        val harnesses = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.HARNESS, SessionSortOrder.UPDATED)
        assertEquals(listOf("harness:unknown", "harness:custom-agent"), harnesses.map { it.key })
    }

    @Test
    fun `droid harness groups after antigravity in canonical order and factory alias normalizes to droid`() {
        assertEquals(ProtocolConstants.HARNESS_DROID, SidebarGroupingFallback.normalizeHarnessKey(ProtocolConstants.HARNESS_DROID))
        assertEquals(ProtocolConstants.HARNESS_DROID, SidebarGroupingFallback.normalizeHarnessKey("factory"))
        assertEquals(ProtocolConstants.HARNESS_DROID, SidebarGroupingFallback.normalizeHarnessKey("  FACTORY "))

        val base = sampleSnapshot()
        val snap = base.copy(
            sessions = base.sessions + mapOf(
                "s-droid" to Session(
                    id = "s-droid",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Droid patch pass",
                    harness = ProtocolConstants.HARNESS_DROID,
                    status = ProtocolConstants.SESSION_RUNNING,
                    createdAt = "2026-12-06T09:51:00Z",
                    updatedAt = "2026-12-06T09:58:00Z",
                ),
                "s-factory" to Session(
                    id = "s-factory",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Factory legacy alias",
                    harness = "factory",
                    status = ProtocolConstants.SESSION_IDLE,
                    createdAt = "2026-12-06T09:52:00Z",
                    updatedAt = "2026-12-06T09:57:00Z",
                ),
                "s-custom" to Session(
                    id = "s-custom",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Custom harness thread",
                    harness = "custom-agent",
                    status = ProtocolConstants.SESSION_IDLE,
                    createdAt = "2026-12-06T09:53:00Z",
                    updatedAt = "2026-12-06T09:20:00Z",
                ),
            ),
        )

        val harnesses = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.HARNESS, SessionSortOrder.UPDATED)
        assertEquals(
            listOf("codex", "omp", "opencode", "antigravity", "droid", "custom-agent"),
            harnesses.map { it.harness },
        )
        val droidGroup = harnesses[4]
        assertEquals("harness:droid", droidGroup.key)
        assertEquals(ProtocolConstants.HARNESS_DROID, droidGroup.harness)
        assertEquals(listOf("s-droid", "s-factory"), droidGroup.sessionIds)
        assertEquals(2, droidGroup.totalCount)

        val filteredByDroid = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.HARNESS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "droid",
        )
        assertEquals(1, filteredByDroid.size)
        assertEquals(listOf("s-droid", "s-factory"), filteredByDroid.first().sessionIds)
    }

    @Test
    fun `sidebar classification catalogs are symmetrical and mobile sources pass raw-color and WebView lint`() {
        val enJson = Json.parseToJsonElement(
            locateRepoFile("locales/mobile/en-US.json").readText(Charsets.UTF_8),
        ).jsonObject
        val zhJson = Json.parseToJsonElement(
            locateRepoFile("locales/mobile/zh-CN.json").readText(Charsets.UTF_8),
        ).jsonObject

        val requiredKeys = listOf(
            "sidebar_view_projects",
            "sidebar_view_attention",
            "sidebar_view_status",
            "sidebar_view_host",
            "sidebar_view_harness",
            "sidebar_view_recent",
            "sidebar_sort_updated",
            "sidebar_sort_created",
            "sidebar_group_menu_label",
            "sidebar_group_by_label",
            "sidebar_sort_by_label",
            "sidebar_section_needs_you",
            "sidebar_section_working",
            "sidebar_section_settled",
            "sidebar_host_local",
            "sidebar_harness_unknown",
            "harness_droid",
            "settings_sidebar_sort_label",
            "settings_sidebar_sort_desc",
        )
        requiredKeys.forEach { key ->
            val enVal = enJson[key]?.jsonPrimitive?.content
            val zhVal = zhJson[key]?.jsonPrimitive?.content
            assertNotNull("Missing en-US key '$key'", enVal)
            assertNotNull("Missing zh-CN key '$key'", zhVal)
            assertTrue("Blank en-US key '$key'", enVal!!.isNotBlank())
            assertTrue("Blank zh-CN key '$key'", zhVal!!.isNotBlank())
        }

        val fallbackFile = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/protocol/SidebarGroupingFallback.kt",
        )
        val fallbackSrc = fallbackFile.readText(Charsets.UTF_8)
        assertFalse(
            "SidebarGroupingFallback.kt must have zero java.* imports",
            Regex("""^\s*import\s+java\.""", RegexOption.MULTILINE).containsMatchIn(fallbackSrc),
        )

        val sessionsFile = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/SessionsScreen.kt",
        )
        val sessionsSrc = sessionsFile.readText(Charsets.UTF_8)
        val rawColorRegex = Regex("""\bColor\(\s*0x[0-9A-Fa-f]+|\bColor\.(White|Black|Red|Green|Blue)\b""")
        assertFalse(
            "SessionsScreen.kt must use SkeinTheme tokens instead of raw Color literals",
            rawColorRegex.containsMatchIn(sessionsSrc),
        )
        assertFalse(
            "SessionsScreen.kt must never import WebView",
            sessionsSrc.contains("WebView"),
        )
    }
}
