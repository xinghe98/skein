package io.github.xinghe98.skein

import androidx.compose.ui.graphics.lerp
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ActiveSubagentItem
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.HostSwitcherMode
import io.github.xinghe98.skein.protocol.HostSwitcherTone
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionCardStatusDot
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionSourceContext
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.SidebarHostScopeEntry
import io.github.xinghe98.skein.protocol.SidebarTreeNode
import io.github.xinghe98.skein.protocol.SidebarTreeRowMeta
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.buildSidebarTreeRows
import io.github.xinghe98.skein.protocol.effectiveSessionWaitingSinceEpochMillis
import io.github.xinghe98.skein.protocol.effectiveSessionWorkingSinceEpochMillis
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.protocol.orderSessionsWithChildren
import io.github.xinghe98.skein.protocol.orderSidebarTreeIndices
import io.github.xinghe98.skein.protocol.resolveSessionCardStatusDot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.state.matchesSessionFilter
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.hasPrecomputedSidebarGroupsForMode
import io.github.xinghe98.skein.ui.screens.resolvePreferredProjectHostId
import io.github.xinghe98.skein.ui.screens.sessionHarnessStackWidth
import io.github.xinghe98.skein.ui.theme.WcagAaMinContrast
import io.github.xinghe98.skein.ui.theme.WcagNonTextMinContrast
import io.github.xinghe98.skein.ui.theme.blendOver
import io.github.xinghe98.skein.ui.theme.contrastRatio
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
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
    fun `defaults normalize to PROJECTS and UPDATED, legacy host upgrades to PROJECTS, and cycle visits all 5 selectable modes`() {
        assertEquals(SessionGroupMode.PROJECTS, SessionGroupMode.fromWireValue(""))
        assertEquals(SessionGroupMode.PROJECTS, SessionGroupMode.fromWireValue(null))
        assertEquals(SessionGroupMode.PROJECTS, SessionGroupMode.fromWireValue("unknown"))
        assertEquals(SessionGroupMode.PROJECTS, SessionGroupMode.fromWireValue("host"))
        assertEquals(SessionGroupMode.PROJECTS, SessionGroupMode.fromWireValue("  HOST "))
        assertEquals(SessionGroupMode.STATUS, SessionGroupMode.fromWireValue("  STATUS "))
        assertFalse(SessionGroupMode.isValid("invalid"))
        assertTrue(SessionGroupMode.isValid("host"))
        assertTrue(SessionGroupMode.isValid("harness"))

        assertEquals(
            listOf(
                SessionGroupMode.PROJECTS,
                SessionGroupMode.ATTENTION,
                SessionGroupMode.STATUS,
                SessionGroupMode.HARNESS,
                SessionGroupMode.RECENT,
            ),
            SessionGroupMode.selectableModes,
        )
        assertFalse(SessionGroupMode.HOST in SessionGroupMode.selectableModes)

        assertEquals(SessionSortOrder.UPDATED, SessionSortOrder.fromWireValue(""))
        assertEquals(SessionSortOrder.UPDATED, SessionSortOrder.fromWireValue(null))
        assertEquals(SessionSortOrder.UPDATED, SessionSortOrder.fromWireValue("invalid"))
        assertEquals(SessionSortOrder.CREATED, SessionSortOrder.fromWireValue("CREATED"))
        assertEquals(SessionSortOrder.MANUAL, SessionSortOrder.fromWireValue("MANUAL"))
        assertFalse(SessionSortOrder.isValid("invalid"))
        assertTrue(SessionSortOrder.isValid("created"))
        assertTrue(SessionSortOrder.isValid("manual"))

        var cur = SessionGroupMode.PROJECTS
        val visited = mutableListOf<SessionGroupMode>()
        repeat(SessionGroupMode.selectableModes.size) {
            visited += cur
            cur = SidebarGroupingFallback.nextGroupMode(cur)
        }
        assertEquals(SessionGroupMode.PROJECTS, cur)
        assertEquals(SessionGroupMode.selectableModes, visited)
        assertEquals(SessionGroupMode.ATTENTION, SidebarGroupingFallback.nextGroupMode(SessionGroupMode.HOST))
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
        // proj-b has s-appr (09:59Z) > proj-a s-work (09:55Z) > proj-empty (none).
        assertEquals("project:proj-b", groupsUpdated[0].key)
        assertEquals(listOf("s-appr", "s-opencode"), groupsUpdated[0].sessionIds)

        assertEquals("project:proj-a", groupsUpdated[1].key)
        assertEquals("skein", groupsUpdated[1].label)
        assertEquals("local", groupsUpdated[1].subtitle)
        assertEquals(listOf("s-work", "s-idle"), groupsUpdated[1].sessionIds)

        // Empty project retained last when query is blank.
        assertEquals("project:proj-empty", groupsUpdated[2].key)
        assertEquals("empty-repo", groupsUpdated[2].label)
        assertTrue(groupsUpdated[2].sessionIds.isEmpty())
        assertEquals(0, groupsUpdated[2].totalCount)

        // Sort by Created flips BOTH project order (proj-a s-idle 09:50Z > proj-b s-opencode 09:00Z)
        // AND thread order inside each project!
        val groupsCreated = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.CREATED,
            query = "",
        )
        assertEquals("project:proj-a", groupsCreated[0].key)
        assertEquals(listOf("s-idle", "s-work"), groupsCreated[0].sessionIds)
        assertEquals("project:proj-b", groupsCreated[1].key)
        assertEquals(listOf("s-opencode", "s-appr"), groupsCreated[1].sessionIds)
        assertEquals("project:proj-empty", groupsCreated[2].key)

        // Sort by Manual preserves snapshot/manual project order.
        val groupsManual = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.MANUAL,
            query = "",
        )
        assertEquals(
            listOf("project:proj-a", "project:proj-b", "project:proj-empty"),
            groupsManual.map { it.key },
        )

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

        // 3. Legacy Host mode upgrades seamlessly to Projects (host scoping now sits above grouping)
        val legacyHostUpgraded = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.HOST, SessionSortOrder.UPDATED)
        val projectsRef = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
        assertEquals(projectsRef, legacyHostUpgraded)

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
            "sidebar_section_pinned",
            "sidebar_badge_pinned",
            "sidebar_child_badge",
            "thread_action_pin",
            "thread_action_unpin",
            "sidebar_host_local",
            "sidebar_host_scope_all",
            "sidebar_host_scope_label",
            "sidebar_host_open_project",
            "sidebar_host_empty_projects",
            "sidebar_host_details_manage",
            "sidebar_host_counts_summary",
            "sidebar_host_toggle_details_cd",
            "sidebar_harness_unknown",
            "sidebar_status_dot_completed_unread",
            "sidebar_status_dot_working",
            "sidebar_status_dot_needs_input",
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

        assertEquals(
            "Manage hosts & pairing",
            SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_host_details_manage),
        )
        assertEquals(
            "管理主机与配对",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_host_details_manage),
        )
        assertEquals(
            "2 projects · 5 threads",
            SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_host_counts_summary, 2, 5),
        )
        assertEquals(
            "2 个项目 · 5 个会话",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_host_counts_summary, 2, 5),
        )
        assertEquals(
            "Connected hosts details and filter",
            SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_host_toggle_details_cd),
        )
        assertEquals(
            "已连接主机详情与筛选",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_host_toggle_details_cd),
        )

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
        assertTrue(
            "SessionsScreen.kt must wire SessionsHostSwitcherTrigger, HostSwitcherSheet, buildHostSwitcherSummary, HostPartitionSectionHeader, and selectableModes without inline SessionsHostDetailsPanel or standalone host scope pill bar",
            sessionsSrc.contains("SessionsHostSwitcherTrigger(") &&
                sessionsSrc.contains("HostSwitcherSheet(") &&
                sessionsSrc.contains("buildHostSwitcherSummary(") &&
                sessionsSrc.contains("HostPartitionSectionHeader(") &&
                !sessionsSrc.contains("SessionsHostDetailsPanel(") &&
                sessionsSrc.contains("SessionGroupMode.selectableModes.forEach") &&
                !sessionsSrc.contains("SessionGroupMode.entries.forEach") &&
                !sessionsSrc.contains("toolbar-host-scope") &&
                !sessionsSrc.contains("SkeinHostScopePill("),
        )
        val hostSwitcherSheetSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/HostSwitcherSheet.kt",
        ).readText(Charsets.UTF_8)
        assertFalse(
            "HostSwitcherSheet.kt must use SkeinTheme tokens instead of raw Color literals",
            rawColorRegex.containsMatchIn(hostSwitcherSheetSrc),
        )
        assertFalse(
            "HostSwitcherSheet.kt must never reference WebView",
            hostSwitcherSheetSrc.contains("WebView"),
        )
        val settingsPagesSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/SettingsCategoryPages.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "SettingsCategoryPages.kt must iterate SessionGroupMode.selectableModes instead of entries",
            settingsPagesSrc.contains("SessionGroupMode.selectableModes.forEach") &&
                !settingsPagesSrc.contains("SessionGroupMode.entries.forEach"),
        )
        assertTrue(
            "SessionsScreen.kt must wire SkeinNestedTreeConnector",
            sessionsSrc.contains("SkeinNestedTreeConnector("),
        )
        assertTrue(
            "SessionsScreen.kt must wire buildSidebarTreeRows",
            sessionsSrc.contains("buildSidebarTreeRows("),
        )
        assertTrue(
            "SessionsScreen.kt must route WORKING/NEEDS_INPUT to SidebarMascotWithHarnessOverlap",
            sessionsSrc.contains("SidebarMascotWithHarnessOverlap(") &&
                sessionsSrc.contains("statusDot == SessionCardStatusDot.WORKING || statusDot == SessionCardStatusDot.NEEDS_INPUT"),
        )
        assertFalse(
            "SessionsScreen.kt must not render a separate standalone SidebarMascotIndicator outside SidebarMascotWithHarnessOverlap",
            sessionsSrc.contains("SidebarMascotIndicator("),
        )
        assertTrue(
            "SessionsScreen.kt must route COMPLETED_UNREAD to showUnreadBadge on SessionHarnessIconStack",
            sessionsSrc.contains("val showUnreadBadge = statusDot == SessionCardStatusDot.COMPLETED_UNREAD") &&
                sessionsSrc.contains("showUnreadBadge = showUnreadBadge") &&
                sessionsSrc.contains("SidebarUnreadCornerBadge("),
        )

        val mascotIndicatorSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SidebarMascotIndicator.kt",
        ).readText(Charsets.UTF_8)
        assertFalse(
            "SidebarMascotIndicator.kt must use SkeinTheme tokens instead of raw Color literals",
            rawColorRegex.containsMatchIn(mascotIndicatorSrc),
        )
        assertFalse(
            "SidebarMascotIndicator.kt must have zero java.* imports",
            Regex("""^\s*import\s+java\.""", RegexOption.MULTILINE).containsMatchIn(mascotIndicatorSrc),
        )
        assertFalse(
            "SidebarMascotIndicator.kt must have zero android.* imports",
            Regex("""^\s*import\s+android\.""", RegexOption.MULTILINE).containsMatchIn(mascotIndicatorSrc),
        )
        assertFalse(
            "SidebarMascotIndicator.kt must never reference WebView",
            mascotIndicatorSrc.contains("WebView"),
        )

        val expressiveSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SkeinExpressive.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "SkeinExpressive.kt must define SkeinNestedTreeConnector",
            expressiveSrc.contains("fun SkeinNestedTreeConnector("),
        )

        val archivedSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ArchivedSessionsScreen.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "ArchivedSessionsScreen.kt must forward parentDisplayTitle to SkeinSessionRow",
            archivedSrc.contains("parentDisplayTitle ="),
        )
        assertFalse(
            "ArchivedSessionsScreen.kt must use SkeinTheme tokens instead of raw Color literals",
            rawColorRegex.containsMatchIn(archivedSrc),
        )
    }

    @Test
    fun `resolveSessionCardStatusDot matches Go Layer 1 priority and all 6 themes provide distinct WCAG status dot tokens`() {
        data class DotCase(
            val name: String,
            val status: String,
            val isRunning: Boolean = false,
            val hasPendingApproval: Boolean = false,
            val unread: Boolean = false,
            val archived: Boolean = false,
            val want: SessionCardStatusDot,
        )

        val cases = listOf(
            DotCase(
                name = "completed and read stays without dot",
                status = ProtocolConstants.SESSION_IDLE,
                want = SessionCardStatusDot.NONE,
            ),
            DotCase(
                name = "stopped and read stays without dot",
                status = ProtocolConstants.SESSION_STOPPED,
                want = SessionCardStatusDot.NONE,
            ),
            DotCase(
                name = "completed unread shows completed_unread dot",
                status = ProtocolConstants.SESSION_IDLE,
                unread = true,
                want = SessionCardStatusDot.COMPLETED_UNREAD,
            ),
            DotCase(
                name = "sleeping but still unread shows completed_unread dot",
                status = ProtocolConstants.SESSION_STOPPED,
                unread = true,
                want = SessionCardStatusDot.COMPLETED_UNREAD,
            ),
            DotCase(
                name = "running shows working dot",
                status = ProtocolConstants.SESSION_RUNNING,
                isRunning = true,
                want = SessionCardStatusDot.WORKING,
            ),
            DotCase(
                name = "streaming idle fallback shows working dot over unread",
                status = ProtocolConstants.SESSION_IDLE,
                isRunning = true,
                unread = true,
                want = SessionCardStatusDot.WORKING,
            ),
            DotCase(
                name = "waiting approval shows needs_input dot",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                hasPendingApproval = true,
                want = SessionCardStatusDot.NEEDS_INPUT,
            ),
            DotCase(
                name = "waiting approval status alone normalized case-insensitively shows needs_input dot",
                status = "  WAITING_APPROVAL ",
                want = SessionCardStatusDot.NEEDS_INPUT,
            ),
            DotCase(
                name = "pending approval overrides working and unread",
                status = ProtocolConstants.SESSION_RUNNING,
                isRunning = true,
                hasPendingApproval = true,
                unread = true,
                want = SessionCardStatusDot.NEEDS_INPUT,
            ),
            DotCase(
                name = "error session does not show completed_unread dot",
                status = ProtocolConstants.SESSION_ERROR,
                unread = true,
                want = SessionCardStatusDot.NONE,
            ),
            DotCase(
                name = "archived session never shows status dot",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                isRunning = true,
                hasPendingApproval = true,
                unread = true,
                archived = true,
                want = SessionCardStatusDot.NONE,
            ),
        )

        cases.forEach { tc ->
            val got = resolveSessionCardStatusDot(
                status = tc.status,
                isRunning = tc.isRunning,
                hasPendingApproval = tc.hasPendingApproval,
                unread = tc.unread,
                archived = tc.archived,
            )
            assertEquals("Case '${tc.name}' failed", tc.want, got)
        }

        assertEquals("Expected all 6 themes", 6, SkeinThemeId.entries.size)
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tok = colors.tokens
            assertNotEquals(
                "${themeId.name} statusNeedsInput must differ from statusWorking",
                tok.statusNeedsInput,
                tok.statusWorking,
            )
            assertNotEquals(
                "${themeId.name} statusNeedsInput must differ from statusDone",
                tok.statusNeedsInput,
                tok.statusDone,
            )
            assertNotEquals(
                "${themeId.name} statusWorking must differ from statusDone",
                tok.statusWorking,
                tok.statusDone,
            )

            val selectedCardBg = blendOver(tok.insetSidebarSelectedBg, tok.cardBg)
            val sidebarSelectedBg = blendOver(tok.sidebarSelectedBg, colors.surfaceInset)
            listOf(
                "statusNeedsInput" to tok.statusNeedsInput,
                "statusWorking" to tok.statusWorking,
                "statusDone" to tok.statusDone,
                "statusFailed" to tok.statusFailed,
            ).forEach { (tokenName, dotColor) ->
                val cardRatio = contrastRatio(dotColor, tok.cardBg)
                assertTrue(
                    "${themeId.name} $tokenName on cardBg ratio $cardRatio < $WcagAaMinContrast",
                    cardRatio >= WcagAaMinContrast,
                )
                listOf(
                    "background" to colors.background,
                    "surfaceInset" to colors.surfaceInset,
                    "selectedCardBg" to selectedCardBg,
                    "sidebarSelectedBg" to sidebarSelectedBg,
                ).forEach { (surfaceName, bg) ->
                    val ratio = contrastRatio(dotColor, bg)
                    assertTrue(
                        "${themeId.name} $tokenName on $surfaceName ratio $ratio < $WcagNonTextMinContrast",
                        ratio >= WcagNonTextMinContrast,
                    )
                }
            }
        }
    }

    @Test
    fun `isSessionEffectivelyRunning matches Go Layer 1 across all 8 status and timeline combinations`() {
        val streamingMsgTimeline = SessionTimeline(
            sessionId = "s-test",
            messages = listOf(
                TimelineMessage(
                    id = "m-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Working...",
                    streaming = true,
                ),
            ),
        )
        val uncompletedThoughtTimeline = SessionTimeline(
            sessionId = "s-test",
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-1",
                    content = "Analyzing...",
                    completed = false,
                ),
            ),
        )
        val completedTimeline = SessionTimeline(
            sessionId = "s-test",
            messages = listOf(
                TimelineMessage(
                    id = "m-2",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Done.",
                    streaming = false,
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-2",
                    content = "Analyzed.",
                    completed = true,
                ),
            ),
        )

        data class RunningCase(
            val name: String,
            val session: Session?,
            val timeline: SessionTimeline?,
            val want: Boolean,
        )

        val cases = listOf(
            RunningCase(
                name = "1. running status with null timeline",
                session = Session(id = "s-1", status = ProtocolConstants.SESSION_RUNNING),
                timeline = null,
                want = true,
            ),
            RunningCase(
                name = "2. idle status with streaming message",
                session = Session(id = "s-2", status = ProtocolConstants.SESSION_IDLE),
                timeline = streamingMsgTimeline,
                want = true,
            ),
            RunningCase(
                name = "3. idle status with uncompleted thought",
                session = Session(id = "s-3", status = ProtocolConstants.SESSION_IDLE),
                timeline = uncompletedThoughtTimeline,
                want = true,
            ),
            RunningCase(
                name = "4. idle status with completed message and thought",
                session = Session(id = "s-4", status = ProtocolConstants.SESSION_IDLE),
                timeline = completedTimeline,
                want = false,
            ),
            RunningCase(
                name = "5. waiting_approval status with streaming message stays non-running",
                session = Session(id = "s-5", status = ProtocolConstants.SESSION_WAITING_APPROVAL),
                timeline = streamingMsgTimeline,
                want = false,
            ),
            RunningCase(
                name = "6. error status with streaming message stays non-running",
                session = Session(id = "s-6", status = ProtocolConstants.SESSION_ERROR),
                timeline = streamingMsgTimeline,
                want = false,
            ),
            RunningCase(
                name = "7. stopped status with streaming message stays non-running",
                session = Session(id = "s-7", status = ProtocolConstants.SESSION_STOPPED),
                timeline = streamingMsgTimeline,
                want = false,
            ),
            RunningCase(
                name = "8. archived running session stays non-running",
                session = Session(id = "s-8", status = ProtocolConstants.SESSION_RUNNING, archived = true),
                timeline = streamingMsgTimeline,
                want = false,
            ),
            RunningCase(
                name = "null session stays non-running",
                session = null,
                timeline = streamingMsgTimeline,
                want = false,
            ),
            RunningCase(
                name = "case-insensitive trimmed running status reports running",
                session = Session(id = "s-9", status = "  RUNNING "),
                timeline = null,
                want = true,
            ),
        )

        cases.forEach { tc ->
            assertEquals(
                "Case '${tc.name}' failed",
                tc.want,
                isSessionEffectivelyRunning(tc.session, tc.timeline),
            )
        }
    }

    @Test
    fun `effective running state propagates through SidebarGroupingFallback, LocalPresenterRules, and matchesSessionFilter`() {
        val sAppr = Session(
            id = "s-appr-stream",
            projectId = "proj-a",
            hostId = "host-local",
            title = "Waiting approval while streaming",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            unreadApprovals = 1,
            updatedAt = "2026-12-13T10:06:00Z",
        )
        val sErr = Session(
            id = "s-err-stream",
            projectId = "proj-a",
            hostId = "host-local",
            title = "Errored while streaming",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_ERROR,
            updatedAt = "2026-12-13T10:05:00Z",
        )
        val sStreamMsg = Session(
            id = "s-stream-msg",
            projectId = "proj-a",
            hostId = "host-local",
            title = "Idle status with streaming message",
            harness = ProtocolConstants.HARNESS_OMP,
            status = ProtocolConstants.SESSION_IDLE,
            updatedAt = "2026-12-13T10:04:00Z",
        )
        val sStreamThought = Session(
            id = "s-stream-thought",
            projectId = "proj-a",
            hostId = "host-local",
            title = "Idle status with active thought",
            harness = ProtocolConstants.HARNESS_OPENCODE,
            status = ProtocolConstants.SESSION_IDLE,
            updatedAt = "2026-12-13T10:03:00Z",
        )
        val sSettled = Session(
            id = "s-settled",
            projectId = "proj-a",
            hostId = "host-local",
            title = "Completed idle session",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_IDLE,
            updatedAt = "2026-12-13T10:02:00Z",
        )
        val sStopped = Session(
            id = "s-stopped-stream",
            projectId = "proj-a",
            hostId = "host-local",
            title = "Stopped session with stale streaming chunk",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_STOPPED,
            updatedAt = "2026-12-13T10:01:00Z",
        )

        val timelines = mapOf(
            sAppr.id to SessionTimeline(
                sessionId = sAppr.id,
                messages = listOf(TimelineMessage(id = "m-appr", streaming = true)),
            ),
            sErr.id to SessionTimeline(
                sessionId = sErr.id,
                messages = listOf(TimelineMessage(id = "m-err", streaming = true)),
            ),
            sStreamMsg.id to SessionTimeline(
                sessionId = sStreamMsg.id,
                messages = listOf(TimelineMessage(id = "m-stream", streaming = true)),
            ),
            sStreamThought.id to SessionTimeline(
                sessionId = sStreamThought.id,
                thoughts = listOf(ThoughtBlock(thoughtId = "th-active", completed = false)),
            ),
            sSettled.id to SessionTimeline(
                sessionId = sSettled.id,
                messages = listOf(TimelineMessage(id = "m-done", streaming = false)),
                thoughts = listOf(ThoughtBlock(thoughtId = "th-done", completed = true)),
            ),
            sStopped.id to SessionTimeline(
                sessionId = sStopped.id,
                messages = listOf(TimelineMessage(id = "m-stop", streaming = true)),
            ),
        )

        val snap = StateSnapshot(
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "host-local", name = "local", mode = ProtocolConstants.TRANSPORT_LOCAL),
                    activeMode = ProtocolConstants.TRANSPORT_LOCAL,
                ),
            ),
            projects = listOf(Project(id = "proj-a", hostId = "host-local", name = "skein")),
            sessions = listOf(sAppr, sErr, sStreamMsg, sStreamThought, sSettled, sStopped).associateBy { it.id },
            timelines = timelines,
            approvals = mapOf(sAppr.id to listOf(ApprovalRequest(approvalId = "ap-1", sessionId = sAppr.id))),
        )

        // 1. SidebarGroupingFallback: ATTENTION & STATUS modes promote streaming-idle to working,
        //    sorting needs_you & working ascending (longest waiting/running first) and settled descending.
        val attentionGroups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.ATTENTION,
            sortOrder = SessionSortOrder.UPDATED,
        )
        assertEquals(1, attentionGroups.size)
        assertEquals(
            listOf(sErr.id, sAppr.id, sStreamThought.id, sStreamMsg.id, sSettled.id, sStopped.id),
            attentionGroups[0].sessionIds,
        )

        val statusGroups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.STATUS,
            sortOrder = SessionSortOrder.UPDATED,
        )
        assertEquals(
            listOf("status:needs_you", "status:working", "status:settled"),
            statusGroups.map { it.key },
        )
        assertEquals(listOf(sErr.id, sAppr.id), statusGroups[0].sessionIds)
        assertEquals(listOf(sStreamThought.id, sStreamMsg.id), statusGroups[1].sessionIds)
        assertEquals(listOf(sSettled.id, sStopped.id), statusGroups[2].sessionIds)

        // 2. LocalPresenterRules.buildAttentionBuckets
        val buckets = LocalPresenterRules.buildAttentionBuckets(snap)
        assertEquals(listOf(sAppr.id, sErr.id), buckets.needsYou.map { it.sessionId })
        assertEquals(listOf(sStreamThought.id, sStreamMsg.id), buckets.working.map { it.sessionId })
        assertEquals(listOf(sSettled.id, sStopped.id), buckets.ready.map { it.sessionId })

        // 3. LocalPresenterRules.computeLiveActivityState (full + streaming-only)
        val liveFull = LocalPresenterRules.computeLiveActivityState(snap)
        assertEquals(ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL, liveFull.status)
        assertEquals(2, liveFull.runningSessionCount)
        assertTrue(liveFull.active)

        val streamingOnlySnap = snap.copy(
            sessions = listOf(sStreamMsg, sStreamThought, sSettled, sStopped).associateBy { it.id },
            approvals = emptyMap(),
        )
        val liveRunning = LocalPresenterRules.computeLiveActivityState(streamingOnlySnap)
        assertTrue(liveRunning.active)
        assertEquals(ProtocolConstants.LIVE_STATUS_RUNNING, liveRunning.status)
        assertEquals(2, liveRunning.runningSessionCount)
        assertEquals(
            listOf(sStreamMsg.id, sStreamThought.id),
            liveRunning.rows.map { it.sessionId },
        )

        // 4. matchesSessionFilter(..., timeline) & default timeline = null compatibility
        assertTrue(matchesSessionFilter(sStreamMsg, SessionFilter.RUNNING, timelines[sStreamMsg.id]))
        assertFalse(matchesSessionFilter(sStreamMsg, SessionFilter.IDLE, timelines[sStreamMsg.id]))
        assertFalse(matchesSessionFilter(sStreamMsg, SessionFilter.RUNNING))
        assertTrue(matchesSessionFilter(sStreamMsg, SessionFilter.IDLE))

        assertTrue(matchesSessionFilter(sStreamThought, SessionFilter.RUNNING, timelines[sStreamThought.id]))
        assertFalse(matchesSessionFilter(sStreamThought, SessionFilter.IDLE, timelines[sStreamThought.id]))

        assertFalse(matchesSessionFilter(sSettled, SessionFilter.RUNNING, timelines[sSettled.id]))
        assertTrue(matchesSessionFilter(sSettled, SessionFilter.IDLE, timelines[sSettled.id]))

        assertFalse(matchesSessionFilter(sStopped, SessionFilter.RUNNING, timelines[sStopped.id]))
        assertTrue(matchesSessionFilter(sStopped, SessionFilter.IDLE, timelines[sStopped.id]))

        assertFalse(matchesSessionFilter(sAppr, SessionFilter.RUNNING, timelines[sAppr.id]))
        assertTrue(matchesSessionFilter(sAppr, SessionFilter.NEEDS_APPROVAL, timelines[sAppr.id]))

        assertFalse(matchesSessionFilter(sErr, SessionFilter.RUNNING, timelines[sErr.id]))
        assertTrue(matchesSessionFilter(sErr, SessionFilter.NEEDS_APPROVAL, timelines[sErr.id]))

        // 5. SkeinUiState.toGroupingSnapshot() preserves timelines for SidebarGroupingFallback
        val uiState = SkeinUiState(
            hosts = snap.hosts,
            projects = snap.projects,
            sessions = snap.sessions.values.toList(),
            timelines = timelines,
            approvals = snap.allApprovals(),
            sessionFilter = SessionFilter.RUNNING,
        )
        assertEquals(setOf(sStreamMsg.id, sStreamThought.id), uiState.filteredSessions.map { it.id }.toSet())
        assertEquals(setOf(sStreamMsg.id, sStreamThought.id), uiState.workingSessions.map { it.id }.toSet())
        assertEquals(setOf(sSettled.id, sStopped.id), uiState.settledSessions.map { it.id }.toSet())
        val uiStatusGroups = SidebarGroupingFallback.groupSessions(
            snap = uiState.toGroupingSnapshot(),
            mode = SessionGroupMode.STATUS,
            sortOrder = SessionSortOrder.UPDATED,
        )
        assertEquals(listOf(sStreamThought.id, sStreamMsg.id), uiStatusGroups[1].sessionIds)
    }

    @Test
    fun `pinned sessions float to top across all 6 modes and both sort orders with zero duplicates`() {
        val base = sampleSnapshot()
        // s-idle (updated earliest 09:30, created latest 09:50) + s-opencode (updated 09:40, created 09:00)
        // Plus an archived session with pinned=true (must NEVER be promoted as pinned!).
        val snap = base.copy(
            sessions = base.sessions + mapOf(
                "s-idle" to base.sessions.getValue("s-idle").copy(pinned = true),
                "s-opencode" to base.sessions.getValue("s-opencode").copy(pinned = true),
                "s-arch-pin" to Session(
                    id = "s-arch-pin",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Archived pinned ghost",
                    harness = ProtocolConstants.HARNESS_CODEX,
                    status = ProtocolConstants.SESSION_IDLE,
                    archived = true,
                    pinned = true,
                    createdAt = "2026-12-06T10:00:00Z",
                    updatedAt = "2026-12-06T10:00:00Z",
                ),
            ),
        )

        fun assertNoDuplicates(groups: List<SidebarGroup>, label: String) {
            val flat = groups.flatMap { it.sessionIds }
            assertEquals("Duplicate session IDs in $label: $flat", flat.size, flat.toSet().size)
        }

        // 1. PROJECTS: leading pinned group (updated desc: s-opencode then s-idle), removed from lower project groups
        val projUpd = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
        assertNoDuplicates(projUpd, "PROJECTS/UPDATED")
        assertEquals(ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED, projUpd[0].kind)
        assertEquals(ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED, projUpd[0].key)
        assertEquals(listOf("s-opencode", "s-idle"), projUpd[0].sessionIds)
        assertEquals(2, projUpd[0].totalCount)
        assertFalse(projUpd[0].sessionIds.contains("s-arch-pin"))
        assertEquals(listOf("s-arch-pin", "s-work"), projUpd.first { it.key == "project:proj-a" }.sessionIds)
        assertEquals(listOf("s-appr"), projUpd.first { it.key == "project:proj-b" }.sessionIds)

        // PROJECTS with CREATED sort flips pinned order (s-idle created 09:50 > s-opencode created 09:00)
        val projCrt = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.CREATED)
        assertNoDuplicates(projCrt, "PROJECTS/CREATED")
        assertEquals(ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED, projCrt[0].kind)
        assertEquals(listOf("s-idle", "s-opencode"), projCrt[0].sessionIds)

        // 2. ATTENTION: single group, pinned idle beats unpinned NeedsYou (s-appr) & Working (s-work)
        val attnUpd = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.ATTENTION, SessionSortOrder.UPDATED)
        assertEquals(1, attnUpd.size)
        assertEquals("attention", attnUpd[0].kind)
        assertEquals(listOf("s-opencode", "s-idle", "s-appr", "s-work", "s-arch-pin"), attnUpd[0].sessionIds)

        val attnCrt = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.ATTENTION, SessionSortOrder.CREATED)
        assertEquals(listOf("s-idle", "s-opencode", "s-appr", "s-work", "s-arch-pin"), attnCrt[0].sessionIds)

        // 3. STATUS: pinned section prepended ahead of needs_you / working / settled
        val statusUpd = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.STATUS, SessionSortOrder.UPDATED)
        assertNoDuplicates(statusUpd, "STATUS/UPDATED")
        assertEquals(
            listOf("pinned", "status:needs_you", "status:working", "status:settled"),
            statusUpd.map { it.key },
        )
        assertEquals(listOf("s-opencode", "s-idle"), statusUpd[0].sessionIds)
        assertEquals(listOf("s-appr"), statusUpd[1].sessionIds)
        assertEquals(listOf("s-work"), statusUpd[2].sessionIds)
        assertEquals(listOf("s-arch-pin"), statusUpd[3].sessionIds)

        // 4. Legacy HOST upgrades to PROJECTS: pinned section prepended, unpinned remain under projects
        val hostUpd = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.HOST, SessionSortOrder.UPDATED)
        assertNoDuplicates(hostUpd, "HOST/UPDATED")
        assertEquals(projUpd, hostUpd)

        // 5. HARNESS: pinned section prepended, unpinned remain under harnesses
        val harnessUpd = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.HARNESS, SessionSortOrder.UPDATED)
        assertNoDuplicates(harnessUpd, "HARNESS/UPDATED")
        assertEquals("pinned", harnessUpd[0].key)
        assertEquals(listOf("s-opencode", "s-idle"), harnessUpd[0].sessionIds)
        assertEquals(listOf("pinned", "harness:codex", "harness:omp"), harnessUpd.map { it.key })

        // 6. RECENT: flat list with pinned sessions first in sortOrder, followed by unpinned in sortOrder
        val recentUpd = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.RECENT, SessionSortOrder.UPDATED)
        assertEquals(1, recentUpd.size)
        assertEquals("recent", recentUpd[0].kind)
        assertEquals(listOf("s-opencode", "s-idle", "s-arch-pin", "s-appr", "s-work"), recentUpd[0].sessionIds)

        val recentCrt = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.RECENT, SessionSortOrder.CREATED)
        assertEquals(listOf("s-idle", "s-opencode", "s-arch-pin", "s-work", "s-appr"), recentCrt[0].sessionIds)

        // Single pinned session + query filtering
        val singlePinnedMatch = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "ACP",
        )
        assertEquals(1, singlePinnedMatch.size)
        assertEquals("pinned", singlePinnedMatch[0].key)
        assertEquals(listOf("s-idle"), singlePinnedMatch[0].sessionIds)

        val unpinnedOnlyMatch = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "keepalive",
        )
        assertEquals(1, unpinnedOnlyMatch.size)
        assertEquals("project:proj-b", unpinnedOnlyMatch[0].key)
        assertEquals(listOf("s-appr"), unpinnedOnlyMatch[0].sessionIds)
    }

    @Test
    fun `hasPrecomputedSidebarGroupsForMode handles leading pinned group across mixed and all-pinned states`() {
        val pinnedOnly = listOf(
            SidebarGroup(
                key = ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED,
                kind = ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED,
                label = ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED,
                sessionIds = listOf("s-1"),
                totalCount = 1,
            ),
        )
        val pinnedAndProjects = pinnedOnly + SidebarGroup(
            key = "project:p1",
            kind = "project",
            label = "skein",
            projectId = "p1",
            sessionIds = listOf("s-2"),
            totalCount = 1,
        )

        // Mixed [pinned, project] -> valid ONLY for PROJECTS
        assertTrue(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.PROJECTS, groupedSessions = pinnedAndProjects),
            ),
        )
        assertFalse(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.STATUS, groupedSessions = pinnedAndProjects),
            ),
        )
        // Legacy HOST upgrades to PROJECTS -> valid for [pinned, project]
        assertTrue(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.HOST, groupedSessions = pinnedAndProjects),
            ),
        )
        assertFalse(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.ATTENTION, groupedSessions = pinnedAndProjects),
            ),
        )

        // All-pinned [pinned] -> valid for grouped modes (PROJECTS/STATUS/HOST/HARNESS), invalid for ATTENTION/RECENT
        assertTrue(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.PROJECTS, groupedSessions = pinnedOnly),
            ),
        )
        assertTrue(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.STATUS, groupedSessions = pinnedOnly),
            ),
        )
        assertTrue(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.HOST, groupedSessions = pinnedOnly),
            ),
        )
        assertTrue(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.HARNESS, groupedSessions = pinnedOnly),
            ),
        )
        assertFalse(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.ATTENTION, groupedSessions = pinnedOnly),
            ),
        )
        assertFalse(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.RECENT, groupedSessions = pinnedOnly),
            ),
        )
        assertFalse(
            hasPrecomputedSidebarGroupsForMode(
                SkeinUiState(groupMode = SessionGroupMode.PROJECTS, groupedSessions = emptyList()),
            ),
        )
    }

    @Test
    fun `pin localization keys resolve cleanly in both en-US and zh-CN`() {
        assertEquals("Pin", SkeinStringCatalog.resolve("en-US", SkeinStr.thread_action_pin))
        assertEquals("Unpin", SkeinStringCatalog.resolve("en-US", SkeinStr.thread_action_unpin))
        assertEquals("Pinned", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_badge_pinned))
        assertEquals("Pinned", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_section_pinned))

        assertEquals("置顶", SkeinStringCatalog.resolve("zh-CN", SkeinStr.thread_action_pin))
        assertEquals("取消置顶", SkeinStringCatalog.resolve("zh-CN", SkeinStr.thread_action_unpin))
        assertEquals("已置顶", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_badge_pinned))
        assertEquals("置顶", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_section_pinned))
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `DemoPreviewBridgeClient and ViewModel onSetSessionPinned preserve updatedAt, update groups, clear on archive, and rollback on error`() =
        runTest(UnconfinedTestDispatcher()) {
            // 1. DemoPreviewBridgeClient direct check
            val demo = DemoPreviewBridgeClient()
            val target = demo.state.value.snapshot.sessions.values.first { !it.archived }
            val originalUpdatedAt = target.updatedAt

            val pinnedRes = demo.setSessionState(target.hostId, target.id, pinned = true).getOrThrow()
            assertTrue(pinnedRes.pinned)
            assertEquals("Pinning must preserve updatedAt", originalUpdatedAt, pinnedRes.updatedAt)
            val groupsAfterPin = demo.groupedSessions(SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
            assertEquals(ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED, groupsAfterPin.first().kind)
            assertTrue(target.id in groupsAfterPin.first().sessionIds)

            // Archiving a pinned session clears pinned = false on the archived record
            demo.archiveSession(target.hostId, target.id, archived = true).getOrThrow()
            val archivedList = demo.listSessions(target.hostId, includeArchived = true).getOrThrow()
            val archivedCopy = archivedList.first { it.id == target.id }
            assertTrue(archivedCopy.archived)
            assertFalse("Archiving must clear pinned flag", archivedCopy.pinned)

            // 2. SkeinAppViewModel + SkeinUiActions.onSetSessionPinned
            val prefs = InMemoryAppPreferences()
            prefs.setDemoMode(true)
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )
            val actions = vm.toUiActions()
            val vmTarget = vm.uiState.value.sessions.first { !it.archived }
            val vmOrigUpdatedAt = vmTarget.updatedAt

            actions.onSetSessionPinned(vmTarget.id, true)
            val pinnedInVm = vm.uiState.value.sessions.first { it.id == vmTarget.id }
            assertTrue(pinnedInVm.pinned)
            assertEquals(vmOrigUpdatedAt, pinnedInVm.updatedAt)
            assertEquals(
                ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED,
                vm.uiState.value.groupedSessions.first().kind,
            )
            assertEquals(listOf(vmTarget.id), vm.uiState.value.groupedSessions.first().sessionIds)

            actions.onSetSessionPinned(vmTarget.id, false)
            assertFalse(vm.uiState.value.sessions.first { it.id == vmTarget.id }.pinned)
            assertTrue(
                vm.uiState.value.groupedSessions.none { it.kind == ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED },
            )
            vm.close()

            // 3. Rollback on RPC failure in SkeinAppViewModel
            val baseSnap = sampleSnapshot()
            val failingClient = object : SkeinMobileClient {
                private val _state = MutableStateFlow(ClientBridgeState(snapshot = baseSnap))
                override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
                private val _issued = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 4)
                override val issuedTokens: Flow<IssuedTokenEvent> = _issued.asSharedFlow()
                private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 4)
                override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()
                override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
                override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
                    Result.failure(UnsupportedOperationException())
                override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
                override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
                    Result.success(SessionDigest(sessionId = sessionId))
                override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> =
                    Result.success("cmsg")
                override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
                    Result.success("cmsg")
                override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
                override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
                override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
                override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
                    Result.success(Unit)
                override suspend fun setSessionState(
                    hostId: String,
                    sessionId: String,
                    unread: Boolean?,
                    muted: Boolean?,
                    pinned: Boolean?,
                ): Result<Session> = Result.failure(IllegalStateException("ERR_INTERNAL: pin failed"))
                override fun setLocale(localeTag: String) = Unit
                override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
                    Result.failure(UnsupportedOperationException())
                override fun close() = Unit
            }
            val failVm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { failingClient },
                scope = this,
            )
            failVm.setSessionPinned("s-idle", true)
            assertFalse(
                "Pinned state must roll back on RPC failure",
                failVm.uiState.value.sessions.first { it.id == "s-idle" }.pinned,
            )
            assertTrue(
                "Pinned section must be removed after rollback",
                failVm.uiState.value.groupedSessions.none { it.kind == ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED },
            )
            assertNotNull("Banner error should surface on pin failure", failVm.uiState.value.bannerMessage)
            failVm.close()
        }

    @Test
    fun `parent-child ordering nests in-group children beneath parent across all modes while preserving sort order, detached roots, and cycle safety`() {
        val snap = StateSnapshot(
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "host-local", name = "local", mode = ProtocolConstants.TRANSPORT_LOCAL),
                    activeMode = ProtocolConstants.TRANSPORT_LOCAL,
                ),
            ),
            projects = listOf(
                Project(id = "proj-a", hostId = "host-local", name = "skein"),
            ),
            sessions = mapOf(
                // Parent P1 updated earlier than its children C1/C2.
                "s-p1" to Session(
                    id = "s-p1",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Logo Redesign",
                    harness = ProtocolConstants.HARNESS_AGY,
                    status = ProtocolConstants.SESSION_IDLE,
                    createdAt = "2026-12-16T01:01:00Z",
                    updatedAt = "2026-12-16T01:01:00Z",
                ),
                // Child C1: updated latest (01:05), created earlier (01:03), same harness (agy), idle.
                "s-c1" to Session(
                    id = "s-c1",
                    projectId = "proj-a",
                    hostId = "host-local",
                    parentSessionId = "s-p1",
                    title = "Add Mascot Child A",
                    harness = ProtocolConstants.HARNESS_AGY,
                    status = ProtocolConstants.SESSION_IDLE,
                    createdAt = "2026-12-16T01:03:00Z",
                    updatedAt = "2026-12-16T01:05:00Z",
                ),
                // Child C2: updated 01:04, created 01:04 (newer creation than C1), codex harness, running!
                "s-c2" to Session(
                    id = "s-c2",
                    projectId = "proj-a",
                    hostId = "host-local",
                    parentSessionId = "s-p1",
                    title = "Add Mascot Child B",
                    harness = ProtocolConstants.HARNESS_CODEX,
                    status = ProtocolConstants.SESSION_RUNNING,
                    createdAt = "2026-12-16T01:04:00Z",
                    updatedAt = "2026-12-16T01:04:00Z",
                ),
                // Root P2 updated between P1 and C1.
                "s-p2" to Session(
                    id = "s-p2",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Archive Auto Reactivate",
                    harness = ProtocolConstants.HARNESS_AGY,
                    status = ProtocolConstants.SESSION_IDLE,
                    createdAt = "2026-12-16T01:02:00Z",
                    updatedAt = "2026-12-16T01:02:00Z",
                ),
                // Detached child whose parent is pinned (in separate Pinned group) -> stays root in project group.
                "s-pinned-parent" to Session(
                    id = "s-pinned-parent",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Pinned Parent",
                    harness = ProtocolConstants.HARNESS_AGY,
                    pinned = true,
                    status = ProtocolConstants.SESSION_IDLE,
                    createdAt = "2026-12-16T01:00:00Z",
                    updatedAt = "2026-12-16T01:06:00Z",
                ),
                "s-detached-child" to Session(
                    id = "s-detached-child",
                    projectId = "proj-a",
                    hostId = "host-local",
                    parentSessionId = "s-pinned-parent",
                    title = "Detached Child",
                    harness = ProtocolConstants.HARNESS_AGY,
                    status = ProtocolConstants.SESSION_IDLE,
                    createdAt = "2026-12-16T01:05:00Z",
                    updatedAt = "2026-12-16T01:03:00Z",
                ),
                // Detached child whose parent was deleted -> stays root.
                "s-orphan-child" to Session(
                    id = "s-orphan-child",
                    projectId = "proj-a",
                    hostId = "host-local",
                    parentSessionId = "s-deleted-parent",
                    title = "Orphan Child",
                    harness = ProtocolConstants.HARNESS_AGY,
                    status = ProtocolConstants.SESSION_IDLE,
                    createdAt = "2026-12-16T01:00:30Z",
                    updatedAt = "2026-12-16T01:00:30Z",
                ),
            ),
        )

        // 1. PROJECTS (UPDATED): pinned separated; in proj-a, roots ordered by updated desc with s-c1, s-c2 directly under s-p1.
        val projUpdated = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
        assertEquals(2, projUpdated.size)
        assertEquals(listOf("s-pinned-parent"), projUpdated[0].sessionIds)
        assertEquals(
            listOf("s-detached-child", "s-p2", "s-p1", "s-c1", "s-c2", "s-orphan-child"),
            projUpdated[1].sessionIds,
        )

        // 2. PROJECTS (CREATED): s-c2 (01:04) sorts ahead of s-c1 (01:03) directly beneath s-p1.
        val projCreated = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.CREATED)
        assertEquals(
            listOf("s-detached-child", "s-p2", "s-p1", "s-c2", "s-c1", "s-orphan-child"),
            projCreated[1].sessionIds,
        )

        // 3. HARNESS: s-c2 (codex) stays in harness:codex; s-c1 nests under s-p1 in harness:antigravity.
        val harnessGroups = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.HARNESS, SessionSortOrder.UPDATED)
        val codexGroup = harnessGroups.first { it.key == "harness:codex" }
        val agyGroup = harnessGroups.first { it.key == "harness:antigravity" }
        assertEquals(listOf("s-c2"), codexGroup.sessionIds)
        assertEquals(listOf("s-detached-child", "s-p2", "s-p1", "s-c1", "s-orphan-child"), agyGroup.sessionIds)

        // 4. STATUS: s-c2 (running) rolls parent s-p1 up into status:working (nesting s-c2 beneath s-p1),
        //    while idle s-c1 remains in status:settled alongside the other idle sessions.
        val statusGroups = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.STATUS, SessionSortOrder.UPDATED)
        assertEquals(listOf("pinned", "status:working", "status:settled"), statusGroups.map { it.key })
        assertEquals(listOf("s-p1", "s-c2"), statusGroups[1].sessionIds)
        assertEquals(listOf("s-c1", "s-detached-child", "s-p2", "s-orphan-child"), statusGroups[2].sessionIds)

        // 5. ATTENTION: per sub-bucket (pinned -> working -> settled) keeps buckets intact, rolls up s-p1 with s-c2,
        //    and preserves sort order among detached settled rows.
        val attentionGroups = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.ATTENTION, SessionSortOrder.UPDATED)
        assertEquals(1, attentionGroups.size)
        assertEquals(
            listOf("s-pinned-parent", "s-p1", "s-c2", "s-c1", "s-detached-child", "s-p2", "s-orphan-child"),
            attentionGroups[0].sessionIds,
        )

        // 6. RECENT: flat single list where even s-detached-child nests beneath s-pinned-parent, and s-c1/s-c2 under s-p1.
        val recentGroups = SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.RECENT, SessionSortOrder.UPDATED)
        assertEquals(1, recentGroups.size)
        assertEquals(
            listOf("s-pinned-parent", "s-detached-child", "s-p2", "s-p1", "s-c1", "s-c2", "s-orphan-child"),
            recentGroups[0].sessionIds,
        )

        // 7. Cycle safety: pure cycle A <-> B and self-parent A -> A never drop items or loop infinitely.
        val cycled = orderSidebarTreeIndices(
            listOf(
                SidebarTreeNode(id = "a", parentSessionId = "b"),
                SidebarTreeNode(id = "b", parentSessionId = "a"),
            ),
        )
        assertEquals(listOf(0, 1), cycled)

        val selfParent = orderSidebarTreeIndices(
            listOf(
                SidebarTreeNode(id = "self", parentSessionId = "self"),
                SidebarTreeNode(id = "other", parentSessionId = ""),
            ),
        )
        assertEquals(listOf(0, 1), selfParent)
        assertEquals(emptyList<Session>(), orderSessionsWithChildren(emptyList()))
    }

    @Test
    fun `buildSidebarTreeRows produces exact connector topology matching Go BuildSidebarTreeRows`() {
        assertEquals(emptyList<SidebarTreeRowMeta>(), buildSidebarTreeRows(emptyList()))

        // Scenario A: Parent P1 with 2 children (C1, C2) followed by Root P2 (last root) with 1 child (C3).
        val nodes = listOf(
            SidebarTreeNode(id = "p1"),
            SidebarTreeNode(id = "c1", parentSessionId = "p1"),
            SidebarTreeNode(id = "c2", parentSessionId = "p1"),
            SidebarTreeNode(id = "p2"),
            SidebarTreeNode(id = "c3", parentSessionId = "p2"),
        )
        val want = listOf(
            // p1: root, has nested children, another root p2 follows -> outer ├─ + downward stub
            SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = true, outerStemContinues = true, isLastBranch = false),
            // c1: child 1 of p1 -> outer │ continues, inner ├─
            SidebarTreeRowMeta(depth = 1, nestedUnderParent = true, hasNestedChildren = false, outerStemContinues = true, isLastBranch = false),
            // c2: last child of p1 -> outer │ continues, inner └─
            SidebarTreeRowMeta(depth = 1, nestedUnderParent = true, hasNestedChildren = false, outerStemContinues = true, isLastBranch = true),
            // p2: last root, has nested child c3 -> outer └─ (stops!) + downward stub
            SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = true, outerStemContinues = false, isLastBranch = true),
            // c3: last child of last root p2 -> NO outer stem, inner └─
            SidebarTreeRowMeta(depth = 1, nestedUnderParent = true, hasNestedChildren = false, outerStemContinues = false, isLastBranch = true),
        )
        assertEquals(want, buildSidebarTreeRows(nodes))

        // Scenario B: Detached child (parent absent from group) stays depth 0 root.
        val detached = buildSidebarTreeRows(
            listOf(
                SidebarTreeNode(id = "orphan", parentSessionId = "missing-parent"),
                SidebarTreeNode(id = "root-2"),
            ),
        )
        assertEquals(
            listOf(
                SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = false, outerStemContinues = true, isLastBranch = false),
                SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = false, outerStemContinues = false, isLastBranch = true),
            ),
            detached,
        )

        // Scenario C: Grandchild (depth = 2) keeps parent c1 non-last within root p1's subtree and terminates at g1.
        val grand = buildSidebarTreeRows(
            listOf(
                SidebarTreeNode(id = "p1"),
                SidebarTreeNode(id = "c1", parentSessionId = "p1"),
                SidebarTreeNode(id = "g1", parentSessionId = "c1"),
                SidebarTreeNode(id = "p2"),
            ),
        )
        assertEquals(
            listOf(
                SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = true, outerStemContinues = true, isLastBranch = false),
                SidebarTreeRowMeta(depth = 1, nestedUnderParent = true, hasNestedChildren = false, outerStemContinues = true, isLastBranch = false),
                SidebarTreeRowMeta(depth = 2, nestedUnderParent = true, hasNestedChildren = false, outerStemContinues = true, isLastBranch = true),
                SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = false, outerStemContinues = false, isLastBranch = true),
            ),
            grand,
        )

        // Scenario D: Multi-bucket flat list (e.g. Attention pinned + needsYou + settled) where
        // an unrelated root sits between parent P and child C must keep C detached at depth 0.
        val separated = buildSidebarTreeRows(
            listOf(
                SidebarTreeNode(id = "p-pinned"),
                SidebarTreeNode(id = "x-unrelated"),
                SidebarTreeNode(id = "c-settled", parentSessionId = "p-pinned"),
            ),
        )
        assertEquals(
            listOf(
                SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = false, outerStemContinues = true, isLastBranch = false),
                SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = false, outerStemContinues = true, isLastBranch = false),
                SidebarTreeRowMeta(depth = 0, nestedUnderParent = false, hasNestedChildren = false, outerStemContinues = false, isLastBranch = true),
            ),
            separated,
        )
    }

    @Test
    fun `sub-agent child badge resolves bilingually, compact harness stack scales cleanly, and statusPlan tinted pill meets WCAG AA across all 6 themes`() {
        assertEquals("Child", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_child_badge))
        assertEquals("子会话", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_child_badge))
        assertEquals("From Logo Redesign", SkeinStringCatalog.resolve("en-US", SkeinStr.thread_parent_badge, "Logo Redesign"))
        assertEquals("派生自 Logo Redesign", SkeinStringCatalog.resolve("zh-CN", SkeinStr.thread_parent_badge, "Logo Redesign"))

        // Compact subordinate harness widths match nested child scaling while default stays intact
        assertEquals(15f, sessionHarnessStackWidth(1).value)
        assertEquals(26f, sessionHarnessStackWidth(2).value)
        assertEquals(36f, sessionHarnessStackWidth(3).value)
        assertEquals(13f, sessionHarnessStackWidth(1, compact = true).value)
        assertEquals(23f, sessionHarnessStackWidth(2, compact = true).value)
        assertEquals(32f, sessionHarnessStackWidth(3, compact = true).value)
        assertEquals(32f, sessionHarnessStackWidth(5, compact = true).value)

        // WCAG AA contrast for statusPlan foreground on 12%-tinted pill over cardBg, canvas, and surfaceInset across all 6 themes
        assertEquals("Expected all 6 themes", 6, SkeinThemeId.entries.size)
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tok = colors.tokens
            val pillLerpCard = lerp(tok.cardBg, tok.statusPlan, 0.12f)
            val pillBlendCard = blendOver(tok.statusPlan.copy(alpha = 0.12f), tok.cardBg)
            val pillBlendCanvas = blendOver(tok.statusPlan.copy(alpha = 0.12f), colors.background)
            val pillBlendInset = blendOver(tok.statusPlan.copy(alpha = 0.12f), colors.surfaceInset)

            listOf(
                "lerp(cardBg, statusPlan, 0.12f)" to pillLerpCard,
                "blend(statusPlan@12%, cardBg)" to pillBlendCard,
                "blend(statusPlan@12%, background)" to pillBlendCanvas,
                "blend(statusPlan@12%, surfaceInset)" to pillBlendInset,
            ).forEach { (surfaceLabel, bg) ->
                val ratio = contrastRatio(tok.statusPlan, bg)
                assertTrue(
                    "${themeId.name} statusPlan on $surfaceLabel ratio $ratio < $WcagAaMinContrast",
                    ratio >= WcagAaMinContrast,
                )
            }
        }
    }

    @Test
    fun `buildSidebarHostScopeEntries, normalizeSidebarHostFilter, and filterSnapshotByHost mirror Go Layer 1 rules`() {
        // 1. Local identity detection
        assertTrue(SidebarGroupingFallback.isLocalHostIdentity("host-custom", "workstation", ProtocolConstants.TRANSPORT_LOCAL))
        assertFalse(SidebarGroupingFallback.isLocalHostIdentity("host-local", "local", ProtocolConstants.TRANSPORT_SSH))
        assertTrue(SidebarGroupingFallback.isLocalHostIdentity("host-local", "Mac", ""))
        assertTrue(SidebarGroupingFallback.isLocalHostIdentity("local", "Mac", ""))
        assertTrue(SidebarGroupingFallback.isLocalHostIdentity("h-1", "Local", ""))
        assertFalse(SidebarGroupingFallback.isLocalHostIdentity("host-dev", "devbox", ""))

        // 2. Host scope entries: local first, then remotes alphabetically by lowercase name, including 0-project hosts
        val base = sampleSnapshot()
        val snap = base.copy(
            hosts = base.hosts + listOf(
                HostState(
                    host = HostInfo(
                        id = "host-alpha",
                        name = "Alpha-Srv",
                        mode = ProtocolConstants.TRANSPORT_WSS,
                        connected = true,
                    ),
                    activeMode = ProtocolConstants.TRANSPORT_WSS,
                    phase = ProtocolConstants.PHASE_LIVE,
                ),
            ),
            projects = base.projects + listOf(
                // Duplicate ID should not double-count
                Project(id = "proj-a", hostId = "host-local", name = "skein-dup"),
            ),
            sessions = base.sessions + mapOf(
                // Archived and ephemeral sessions must be excluded from sessionCount
                "s-arch" to Session(
                    id = "s-arch",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Archived thread",
                    archived = true,
                ),
                "s-eph" to Session(
                    id = "s-eph",
                    projectId = "proj-a",
                    hostId = "host-local",
                    title = "Ephemeral helper",
                    ephemeral = true,
                ),
            ),
        )

        val entriesFromSnap = SidebarGroupingFallback.buildSidebarHostScopeEntries(snap)
        val entriesDirect = SidebarGroupingFallback.buildSidebarHostScopeEntries(
            hosts = snap.hosts,
            projects = snap.projects,
            sessions = snap.sessions.values.toList(),
        )
        assertEquals(entriesFromSnap, entriesDirect)
        assertEquals(
            listOf("host-local", "host-alpha", "host-dev", "host-gpu"),
            entriesFromSnap.map { it.hostId },
        )

        val localEntry = entriesFromSnap[0]
        assertTrue(localEntry.isLocal)
        assertEquals(2, localEntry.projectCount)
        assertEquals(2, localEntry.sessionCount)

        val alphaEntry = entriesFromSnap[1]
        assertFalse(alphaEntry.isLocal)
        assertTrue(alphaEntry.connected)
        assertEquals(ProtocolConstants.TRANSPORT_WSS, alphaEntry.transport)
        assertEquals(0, alphaEntry.projectCount)
        assertEquals(0, alphaEntry.sessionCount)

        val devEntry = entriesFromSnap[2]
        assertEquals(1, devEntry.projectCount)
        assertEquals(1, devEntry.sessionCount)

        val gpuEntry = entriesFromSnap[3]
        assertEquals(0, gpuEntry.projectCount)
        assertEquals(1, gpuEntry.sessionCount)

        // 3. Normalize filter: empty/single-host/missing resets to "", valid multi-host preserves trimmed ID
        assertEquals("", SidebarGroupingFallback.normalizeSidebarHostFilter("", entriesFromSnap))
        assertEquals("", SidebarGroupingFallback.normalizeSidebarHostFilter("   ", entriesFromSnap))
        assertEquals("host-dev", SidebarGroupingFallback.normalizeSidebarHostFilter("  host-dev ", entriesFromSnap))
        assertEquals("", SidebarGroupingFallback.normalizeSidebarHostFilter("host-missing", entriesFromSnap))
        assertEquals("", SidebarGroupingFallback.normalizeSidebarHostFilter("host-local", listOf(localEntry)))

        // 4. Filter snapshot by host scopes hosts, projects, sessions, and approvals cleanly
        assertEquals(snap, SidebarGroupingFallback.filterSnapshotByHost(snap, ""))
        val devSnap = SidebarGroupingFallback.filterSnapshotByHost(snap, "host-dev")
        assertEquals(listOf("host-dev"), devSnap.hosts.map { it.host.id })
        assertEquals(listOf("proj-b"), devSnap.projects.map { it.id })
        assertEquals(setOf("s-appr"), devSnap.sessions.keys)
        assertEquals(setOf("s-appr"), devSnap.approvals.keys)

        val localSnap = SidebarGroupingFallback.filterSnapshotByHost(snap, "host-local")
        assertEquals(listOf("host-local"), localSnap.hosts.map { it.host.id })
        assertTrue(localSnap.approvals.isEmpty())
        assertTrue("s-work" in localSnap.sessions)
        assertFalse("s-appr" in localSnap.sessions)

        // 5. New host-scope localization keys resolve cleanly in en-US and zh-CN
        assertEquals("All Hosts", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_host_scope_all))
        assertEquals("全部主机", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_host_scope_all))
        assertEquals("Filter by host", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_host_scope_label))
        assertEquals("按主机筛选", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_host_scope_label))
        assertEquals("Open project on devbox", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_host_open_project, "devbox"))
        assertEquals("在 devbox 打开项目", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_host_open_project, "devbox"))
        assertEquals("No projects on this host yet", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_host_empty_projects))
        assertEquals("该主机暂无项目", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_host_empty_projects))

        // 6. Selected host scope pill foreground meets WCAG AA over menuSelectedBg across all 6 themes
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tok = colors.tokens
            listOf(
                "background" to colors.background,
                "cardBg" to tok.cardBg,
                "surfaceInset" to colors.surfaceInset,
            ).forEach { (surfaceName, baseBg) ->
                val pillBg = blendOver(tok.menuSelectedBg, baseBg)
                val ratio = contrastRatio(colors.activeControlTint, pillBg)
                assertTrue(
                    "${themeId.name} activeControlTint on selected host pill ($surfaceName) ratio $ratio < $WcagAaMinContrast",
                    ratio >= WcagAaMinContrast,
                )
            }
        }
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `SkeinAppViewModel upgrades legacy host mode, filters by host, preselects project host, and auto-resets when hosts shrink`() =
        runTest(UnconfinedTestDispatcher()) {
            val mutableBridgeState = MutableStateFlow(ClientBridgeState(snapshot = sampleSnapshot()))
            val fakeClient = object : SkeinMobileClient {
                override val state: StateFlow<ClientBridgeState> = mutableBridgeState.asStateFlow()
                private val _issued = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 4)
                override val issuedTokens: Flow<IssuedTokenEvent> = _issued.asSharedFlow()
                private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 4)
                override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()
                override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
                override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
                    Result.failure(UnsupportedOperationException())
                override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
                override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
                override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
                    Result.success(SessionDigest(sessionId = sessionId))
                override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> =
                    Result.success("cmsg")
                override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
                    Result.success("cmsg")
                override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
                override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
                override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
                override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
                    Result.success(Unit)
                override fun setLocale(localeTag: String) = Unit
                override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
                    Result.failure(UnsupportedOperationException())
                override fun close() = Unit
            }

            // Legacy saved HOST groupMode preference auto-upgrades to PROJECTS at startup
            val prefs = InMemoryAppPreferences(groupMode = SessionGroupMode.HOST)
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { fakeClient },
                scope = this,
            )
            val actions = vm.toUiActions()
            assertEquals(SessionGroupMode.PROJECTS, vm.uiState.value.groupMode)

            // Calling onSetGroupMode(HOST) normalizes to PROJECTS and persists PROJECTS
            actions.onSetGroupMode(SessionGroupMode.HOST)
            assertEquals(SessionGroupMode.PROJECTS, vm.uiState.value.groupMode)
            assertEquals(SessionGroupMode.PROJECTS, prefs.getSessionGroupMode())

            // Selecting a valid host in multi-host setup sticks
            actions.onSelectHostFilter("host-dev")
            assertEquals("host-dev", vm.uiState.value.selectedHostFilterId)

            // Unknown host resets smoothly to "" (All Hosts)
            actions.onSelectHostFilter("host-nonexistent")
            assertEquals("", vm.uiState.value.selectedHostFilterId)

            // Re-select host-dev and verify ProjectOpenSheet preselection precedence
            actions.onSelectHostFilter("host-dev")
            assertEquals("host-dev", vm.uiState.value.selectedHostFilterId)
            assertEquals(
                "host-dev",
                resolvePreferredProjectHostId(
                    sortedHosts = vm.uiState.value.hosts,
                    preselectedProjectHostId = vm.uiState.value.preselectedProjectHostId,
                    selectedHostFilterId = vm.uiState.value.selectedHostFilterId,
                    isHostLocked = { false },
                ),
            )

            // Opening project modal for a specific host overrides selectedHostFilterId
            actions.onOpenProjectModalForHost("host-gpu")
            assertTrue(vm.uiState.value.projectOpenModalVisible)
            assertEquals("host-gpu", vm.uiState.value.preselectedProjectHostId)
            assertEquals(
                "host-gpu",
                resolvePreferredProjectHostId(
                    sortedHosts = vm.uiState.value.hosts,
                    preselectedProjectHostId = vm.uiState.value.preselectedProjectHostId,
                    selectedHostFilterId = vm.uiState.value.selectedHostFilterId,
                    isHostLocked = { false },
                ),
            )
            // If preselected host is connection-locked, falls back to selectedHostFilterId
            assertEquals(
                "host-dev",
                resolvePreferredProjectHostId(
                    sortedHosts = vm.uiState.value.hosts,
                    preselectedProjectHostId = "host-gpu",
                    selectedHostFilterId = "host-dev",
                    isHostLocked = { it == "host-gpu" },
                ),
            )

            // Closing modal clears preselectedProjectHostId while preserving selectedHostFilterId
            actions.onCloseProjectModal(false)
            assertFalse(vm.uiState.value.projectOpenModalVisible)
            assertEquals("", vm.uiState.value.preselectedProjectHostId)
            assertEquals("host-dev", vm.uiState.value.selectedHostFilterId)

            // Generic openProjectModal clears any prior preselectedProjectHostId
            actions.onOpenProjectModalForHost("host-gpu")
            actions.onOpenProjectModal()
            assertTrue(vm.uiState.value.projectOpenModalVisible)
            assertEquals("", vm.uiState.value.preselectedProjectHostId)

            // When host list shrinks to a single host, selectedHostFilterId resets automatically to ""
            val singleHostSnap = StateSnapshot(
                hosts = listOf(
                    HostState(
                        host = HostInfo(id = "host-local", name = "local", mode = ProtocolConstants.TRANSPORT_LOCAL, connected = true),
                        activeMode = ProtocolConstants.TRANSPORT_LOCAL,
                        phase = ProtocolConstants.PHASE_LIVE,
                    ),
                ),
                projects = listOf(Project(id = "proj-a", hostId = "host-local", name = "skein")),
                sessions = mapOf(
                    "s-work" to Session(id = "s-work", projectId = "proj-a", hostId = "host-local", title = "Local"),
                ),
            )
            mutableBridgeState.value = ClientBridgeState(snapshot = singleHostSnap)
            assertEquals("", vm.uiState.value.selectedHostFilterId)

            // Selecting a host when only 1 host exists remains "" (single-host hides host scope bar)
            actions.onSelectHostFilter("host-local")
            assertEquals("", vm.uiState.value.selectedHostFilterId)
            vm.close()
        }

    @Test
    fun `wave 2 attention and status modes sort needs_you and working ascending while settled and projects stay descending`() {
        val snap = StateSnapshot(
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "host-1", name = "dev", connected = true),
                    phase = ProtocolConstants.PHASE_LIVE,
                ),
            ),
            projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein")),
            sessions = linkedMapOf(
                // Waiting longest (09:00) vs waiting shorter (09:05) vs pinned waiting (09:08)
                "w-old" to Session(
                    id = "w-old",
                    projectId = "proj-1",
                    hostId = "host-1",
                    title = "Oldest wait",
                    status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                    unreadApprovals = 1,
                    updatedAt = "2026-12-20T09:09:00Z",
                ),
                "w-new" to Session(
                    id = "w-new",
                    projectId = "proj-1",
                    hostId = "host-1",
                    title = "Newer wait",
                    status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                    unreadApprovals = 1,
                    updatedAt = "2026-12-20T09:08:00Z",
                ),
                "w-pinned" to Session(
                    id = "w-pinned",
                    projectId = "proj-1",
                    hostId = "host-1",
                    title = "Pinned wait",
                    status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                    unreadApprovals = 1,
                    pinned = true,
                    updatedAt = "2026-12-20T09:09:30Z",
                ),
                // Working longest (08:30) vs working newer (08:50)
                "r-old" to Session(
                    id = "r-old",
                    projectId = "proj-1",
                    hostId = "host-1",
                    title = "Longest run",
                    status = ProtocolConstants.SESSION_RUNNING,
                    updatedAt = "2026-12-20T08:55:00Z",
                ),
                "r-new" to Session(
                    id = "r-new",
                    projectId = "proj-1",
                    hostId = "host-1",
                    title = "Shorter run",
                    status = ProtocolConstants.SESSION_RUNNING,
                    updatedAt = "2026-12-20T08:50:00Z",
                ),
                // Settled: newest first (descending)
                "i-old" to Session(
                    id = "i-old",
                    projectId = "proj-1",
                    hostId = "host-1",
                    title = "Older idle",
                    status = ProtocolConstants.SESSION_IDLE,
                    updatedAt = "2026-12-20T07:00:00Z",
                ),
                "i-new" to Session(
                    id = "i-new",
                    projectId = "proj-1",
                    hostId = "host-1",
                    title = "Newer idle",
                    status = ProtocolConstants.SESSION_IDLE,
                    updatedAt = "2026-12-20T09:30:00Z",
                ),
            ),
            approvals = mapOf(
                "w-old" to listOf(
                    ApprovalRequest(approvalId = "ap-old", sessionId = "w-old", createdAt = "2026-12-20T09:00:00Z"),
                ),
                "w-new" to listOf(
                    ApprovalRequest(approvalId = "ap-new", sessionId = "w-new", createdAt = "2026-12-20T09:05:00Z"),
                ),
                "w-pinned" to listOf(
                    ApprovalRequest(approvalId = "ap-pin", sessionId = "w-pinned", createdAt = "2026-12-20T09:08:00Z"),
                ),
            ),
            timelines = mapOf(
                "r-old" to SessionTimeline(
                    sessionId = "r-old",
                    turns = mapOf(
                        "t1" to TurnSummary(turnId = "t1", startedAt = "2026-12-20T08:30:00Z", completed = false),
                    ),
                ),
                "r-new" to SessionTimeline(
                    sessionId = "r-new",
                    turns = mapOf(
                        "t1" to TurnSummary(turnId = "t1", startedAt = "2026-12-20T08:50:00Z", completed = false),
                    ),
                ),
            ),
        )

        // 1. STATUS mode: pinned group hoisted first, needs_you & working ascending, settled descending
        val statusGroups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.STATUS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "",
        ).associateBy { it.key }
        assertEquals(
            listOf("w-pinned"),
            statusGroups["pinned"]?.sessionIds,
        )
        assertEquals(
            listOf("w-old", "w-new"),
            statusGroups["status:needs_you"]?.sessionIds,
        )
        assertEquals(
            listOf("r-old", "r-new"),
            statusGroups["status:working"]?.sessionIds,
        )
        assertEquals(
            listOf("i-new", "i-old"),
            statusGroups["status:settled"]?.sessionIds,
        )

        // 2. ATTENTION mode: single attention group ordering pinned -> needs_you (asc) -> working (asc) -> settled (desc)
        val attentionGroups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.ATTENTION,
            sortOrder = SessionSortOrder.UPDATED,
            query = "",
        )
        assertEquals(1, attentionGroups.size)
        assertEquals("attention", attentionGroups.single().key)
        assertEquals(
            listOf("w-pinned", "w-old", "w-new", "r-old", "r-new", "i-new", "i-old"),
            attentionGroups.single().sessionIds,
        )

        // 3. PROJECTS mode remains descending (pinned first, then updated descending)
        val projectGroups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.PROJECTS,
            sortOrder = SessionSortOrder.UPDATED,
            query = "",
        )
        val projSessions = projectGroups.first { it.key == "project:proj-1" }.sessionIds
        assertEquals("i-new", projSessions.first())

        // 4. LocalPresenterRules.buildAttentionBuckets mirrors ascending order and rolls child subagent approval into needsYou
        val parentWithWaitingChild = Session(
            id = "p-sub",
            projectId = "proj-1",
            hostId = "host-1",
            title = "Parent with waiting child",
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-20T09:07:00Z",
        )
        val waitingChild = Session(
            id = "c-sub",
            parentSessionId = "p-sub",
            projectId = "proj-1",
            hostId = "host-1",
            title = "Child awaiting approval",
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            unreadApprovals = 1,
            updatedAt = "2026-12-20T09:03:00Z",
        )
        val snapWithSub = snap.copy(
            sessions = snap.sessions + (parentWithWaitingChild.id to parentWithWaitingChild) + (waitingChild.id to waitingChild),
            approvals = snap.approvals + (
                waitingChild.id to listOf(
                    ApprovalRequest(approvalId = "ap-child", sessionId = waitingChild.id, createdAt = "2026-12-20T09:03:00Z"),
                )
                ),
        )
        val buckets = LocalPresenterRules.buildAttentionBuckets(snapWithSub)
        assertEquals(
            listOf("w-pinned", "w-old", "c-sub", "p-sub", "w-new"),
            buckets.needsYou.map { it.sessionId },
        )
        assertEquals(
            listOf("r-old", "r-new"),
            buckets.working.map { it.sessionId },
        )
        assertTrue(buckets.needsYou.first { it.sessionId == "w-old" }.waitingSince.orEmpty().isNotBlank())
        assertTrue(buckets.working.first { it.sessionId == "r-old" }.workingSince.orEmpty().isNotBlank())

        // 5. Effective waiting/working helpers prefer approval/turn timestamps & child subagent timestamps
        val waitOldMs = effectiveSessionWaitingSinceEpochMillis(
            session = snap.sessions.getValue("w-old"),
            approvals = snap.approvals.getValue("w-old"),
        )
        val waitNewMs = effectiveSessionWaitingSinceEpochMillis(
            session = snap.sessions.getValue("w-new"),
            approvals = snap.approvals.getValue("w-new"),
        )
        assertNotNull(waitOldMs)
        assertNotNull(waitNewMs)
        assertTrue(waitOldMs!! < waitNewMs!!)

        val subWaitMs = effectiveSessionWaitingSinceEpochMillis(
            session = parentWithWaitingChild,
            childSubagents = listOf(
                ActiveSubagentItem(
                    id = waitingChild.id,
                    childSessionId = waitingChild.id,
                    title = waitingChild.title,
                    waitingApproval = true,
                    updatedAtMs = 1_700_000_000_000L,
                ),
            ),
        )
        assertEquals(1_700_000_000_000L, subWaitMs)

        val workOldMs = effectiveSessionWorkingSinceEpochMillis(
            session = snap.sessions.getValue("r-old"),
            timeline = snap.timelines.getValue("r-old"),
        )
        val workNewMs = effectiveSessionWorkingSinceEpochMillis(
            session = snap.sessions.getValue("r-new"),
            timeline = snap.timelines.getValue("r-new"),
        )
        assertNotNull(workOldMs)
        assertNotNull(workNewMs)
        assertTrue(workOldMs!! < workNewMs!!)
    }

    @Test
    fun `opening a new project prepends it before all existing projects on its host and preserves reopen order`() = runTest {
        val existing = listOf(
            Project(id = "proj-a", hostId = "host-local", name = "Alpha", rootPath = "/repo/a", sortOrder = 2),
            Project(id = "proj-b", hostId = "host-local", name = "Beta", rootPath = "/repo/b", sortOrder = 1),
            Project(id = "proj-r1", hostId = "host-remote", name = "Remote1", rootPath = "/remote/1", sortOrder = 1),
        )

        // 1. Opening a brand-new project on host-local places it first (sortOrder=1) and shifts existing projects behind it.
        val brandNew = Project(id = "proj-z-new", hostId = "host-local", name = "Zeta", rootPath = "/repo/z", sortOrder = 1)
        val merged = SidebarGroupingFallback.mergeOpenedProjectForDisplay(existing, brandNew)
        val localAfterNew = merged.filter { it.hostId == "host-local" }
        assertEquals(listOf("proj-z-new", "proj-b", "proj-a"), localAfterNew.map { it.id })
        assertEquals(listOf(1, 2, 3), localAfterNew.map { it.sortOrder })
        val remoteAfterNew = merged.filter { it.hostId == "host-remote" }
        assertEquals(listOf("proj-r1" to 1), remoteAfterNew.map { it.id to it.sortOrder })

        // 2. Reopening an existing project preserves its sortOrder without jumping to front.
        val reopenedA = Project(id = "proj-a", hostId = "host-local", name = "Alpha Renamed", rootPath = "/repo/a", sortOrder = 0)
        val mergedReopen = SidebarGroupingFallback.mergeOpenedProjectForDisplay(merged, reopenedA)
        val localAfterReopen = mergedReopen.filter { it.hostId == "host-local" }
        assertEquals(listOf("proj-z-new", "proj-b", "proj-a"), localAfterReopen.map { it.id })
        assertEquals(listOf(1, 2, 3), localAfterReopen.map { it.sortOrder })
        assertEquals("Alpha Renamed", localAfterReopen.last().name)

        // 3. DemoPreviewBridgeClient.openProjectWithName mirrors the exact prepend semantics.
        val demo = DemoPreviewBridgeClient()
        val hostId = demo.state.value.snapshot.hosts.first().host.id
        val priorHostProjects = demo.state.value.snapshot.projects
            .filter { it.hostId == hostId }
            .map { it.id }
        assertTrue(priorHostProjects.isNotEmpty())
        val opened = demo.openProjectWithName(hostId, "/workspace/fresh-top-project", "Fresh Top").getOrThrow()
        assertEquals(1, opened.sortOrder)
        val afterOpenHostProjects = demo.state.value.snapshot.projects
            .filter { it.hostId == hostId }
        assertEquals(opened.id, afterOpenHostProjects.first().id)
        assertEquals(1, afterOpenHostProjects.first().sortOrder)
        assertEquals(
            (1..afterOpenHostProjects.size).toList(),
            afterOpenHostProjects.map { it.sortOrder },
        )
    }

    @Test
    fun `buildHostSwitcherSummary matches Go Layer 1 across empty, single, multi all, and scoped host states`() {
        // 1. Empty hosts & entries (offline + connecting fallback)
        val empty = SidebarGroupingFallback.buildHostSwitcherSummary(emptyList(), emptyList(), "")
        assertEquals(HostSwitcherMode.EMPTY, empty.mode)
        assertEquals(HostSwitcherTone.OFFLINE, empty.tone)
        assertEquals(0, empty.totalCount)
        assertEquals(0, empty.liveCount)
        assertFalse(empty.activeConnecting)
        assertNull(empty.syncPercent)

        val emptyConnecting = SidebarGroupingFallback.buildHostSwitcherSummary(
            entries = emptyList(),
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "host-dev", name = "devbox", mode = ProtocolConstants.TRANSPORT_WSS),
                    phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                    syncLocalSeq = 42,
                    syncTargetSeq = 100,
                ),
            ),
            selectedHostFilter = "",
        )
        assertEquals(HostSwitcherMode.EMPTY, emptyConnecting.mode)
        assertEquals(HostSwitcherTone.CONNECTING, emptyConnecting.tone)
        assertTrue(emptyConnecting.activeConnecting)
        assertEquals("host-dev", emptyConnecting.connectingHostId)
        assertEquals("devbox", emptyConnecting.connectingName)
        assertFalse(emptyConnecting.connectingIsLocal)
        assertEquals(42, emptyConnecting.syncPercent)

        // 2. Single host: live / syncing (75%, 99% cap, unknown) / offline
        val singleLocalEntries = listOf(
            SidebarHostScopeEntry(
                hostId = "host-local",
                name = "uxbox",
                transport = ProtocolConstants.TRANSPORT_LOCAL,
                isLocal = true,
                connected = true,
            ),
        )
        val singleLive = SidebarGroupingFallback.buildHostSwitcherSummary(
            entries = singleLocalEntries,
            hosts = listOf(
                HostState(
                    host = HostInfo(
                        id = "host-local",
                        name = "uxbox",
                        mode = ProtocolConstants.TRANSPORT_LOCAL,
                        connected = true,
                    ),
                    phase = ProtocolConstants.PHASE_LIVE,
                ),
            ),
            selectedHostFilter = "",
        )
        assertEquals(HostSwitcherMode.SINGLE_HOST, singleLive.mode)
        assertEquals(HostSwitcherTone.LIVE, singleLive.tone)
        assertEquals("host-local", singleLive.selectedHostId)
        assertEquals("uxbox", singleLive.selectedHostName)
        assertTrue(singleLive.selectedIsLocal)
        assertEquals(1, singleLive.liveCount)
        assertEquals(1, singleLive.totalCount)
        assertEquals("", singleLive.reconnectHostId)

        val singleDevEntries = listOf(
            SidebarHostScopeEntry(
                hostId = "host-dev",
                name = "devbox",
                transport = ProtocolConstants.TRANSPORT_WSS,
            ),
        )
        val singleSync75 = SidebarGroupingFallback.buildHostSwitcherSummary(
            entries = singleDevEntries,
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "host-dev", name = "devbox", mode = ProtocolConstants.TRANSPORT_WSS),
                    phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                    syncLocalSeq = 84,
                    syncTargetSeq = 112,
                ),
            ),
            selectedHostFilter = "",
        )
        assertEquals(HostSwitcherMode.SINGLE_HOST, singleSync75.mode)
        assertEquals(HostSwitcherTone.CONNECTING, singleSync75.tone)
        assertTrue(singleSync75.activeConnecting)
        assertEquals("host-dev", singleSync75.connectingHostId)
        assertEquals(75, singleSync75.syncPercent)

        val singleSync99Cap = SidebarGroupingFallback.buildHostSwitcherSummary(
            entries = singleDevEntries,
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "host-dev", name = "devbox", mode = ProtocolConstants.TRANSPORT_WSS),
                    phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                    syncLocalSeq = 999,
                    syncTargetSeq = 1000,
                ),
            ),
            selectedHostFilter = "",
        )
        assertEquals(HostSwitcherTone.CONNECTING, singleSync99Cap.tone)
        assertEquals(99, singleSync99Cap.syncPercent)

        val singleSyncUnknown = SidebarGroupingFallback.buildHostSwitcherSummary(
            entries = singleDevEntries,
            hosts = listOf(
                HostState(
                    host = HostInfo(id = "host-dev", name = "devbox", mode = ProtocolConstants.TRANSPORT_WSS),
                    phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                ),
            ),
            selectedHostFilter = "",
        )
        assertEquals(HostSwitcherTone.CONNECTING, singleSyncUnknown.tone)
        assertTrue(singleSyncUnknown.activeConnecting)
        assertNull(singleSyncUnknown.syncPercent)

        val singleOffline = SidebarGroupingFallback.buildHostSwitcherSummary(
            entries = listOf(
                SidebarHostScopeEntry(
                    hostId = "host-dev",
                    name = "devbox",
                    transport = ProtocolConstants.TRANSPORT_SSH,
                ),
            ),
            hosts = listOf(
                HostState(
                    host = HostInfo(
                        id = "host-dev",
                        name = "devbox",
                        mode = ProtocolConstants.TRANSPORT_SSH,
                        connected = false,
                    ),
                    phase = ProtocolConstants.PHASE_DISCONNECTED,
                ),
            ),
            selectedHostFilter = "",
        )
        assertEquals(HostSwitcherMode.SINGLE_HOST, singleOffline.mode)
        assertEquals(HostSwitcherTone.OFFLINE, singleOffline.tone)
        assertEquals("host-dev", singleOffline.reconnectHostId)

        // 3. Multi-host: AllHosts vs ScopedHost (live, offline, unrelated syncing)
        val multiEntries = listOf(
            SidebarHostScopeEntry(
                hostId = "host-local",
                name = "local",
                transport = ProtocolConstants.TRANSPORT_LOCAL,
                isLocal = true,
                connected = true,
            ),
            SidebarHostScopeEntry(
                hostId = "host-dev",
                name = "devbox",
                transport = ProtocolConstants.TRANSPORT_SSH,
                connected = false,
            ),
            SidebarHostScopeEntry(
                hostId = "host-lab",
                name = "lab",
                transport = ProtocolConstants.TRANSPORT_RELAY,
                connected = false,
            ),
        )
        val multiHosts = listOf(
            HostState(
                host = HostInfo(
                    id = "host-local",
                    name = "local",
                    mode = ProtocolConstants.TRANSPORT_LOCAL,
                    connected = true,
                ),
                phase = ProtocolConstants.PHASE_LIVE,
            ),
            HostState(
                host = HostInfo(
                    id = "host-dev",
                    name = "devbox",
                    mode = ProtocolConstants.TRANSPORT_SSH,
                    connected = false,
                ),
                phase = ProtocolConstants.PHASE_DISCONNECTED,
            ),
            HostState(
                host = HostInfo(
                    id = "host-lab",
                    name = "lab",
                    mode = ProtocolConstants.TRANSPORT_RELAY,
                    connected = false,
                ),
                phase = ProtocolConstants.PHASE_DISCONNECTED,
            ),
        )

        val allSummary = SidebarGroupingFallback.buildHostSwitcherSummary(multiEntries, multiHosts, "")
        assertEquals(HostSwitcherMode.ALL_HOSTS, allSummary.mode)
        assertEquals(HostSwitcherTone.LIVE, allSummary.tone)
        assertEquals(1, allSummary.liveCount)
        assertEquals(3, allSummary.totalCount)
        assertEquals("", allSummary.selectedHostId)
        assertEquals("", allSummary.reconnectHostId)

        val scopedOffline = SidebarGroupingFallback.buildHostSwitcherSummary(multiEntries, multiHosts, "host-dev")
        assertEquals(HostSwitcherMode.SCOPED_HOST, scopedOffline.mode)
        assertEquals(HostSwitcherTone.OFFLINE, scopedOffline.tone)
        assertEquals("host-dev", scopedOffline.selectedHostId)
        assertEquals("devbox", scopedOffline.selectedHostName)
        assertEquals("host-dev", scopedOffline.reconnectHostId)
        assertEquals(1, scopedOffline.liveCount)
        assertEquals(3, scopedOffline.totalCount)

        val scopedLive = SidebarGroupingFallback.buildHostSwitcherSummary(multiEntries, multiHosts, "host-local")
        assertEquals(HostSwitcherMode.SCOPED_HOST, scopedLive.mode)
        assertEquals(HostSwitcherTone.LIVE, scopedLive.tone)
        assertEquals("host-local", scopedLive.selectedHostId)
        assertTrue(scopedLive.selectedIsLocal)
        assertEquals("", scopedLive.reconnectHostId)

        // When an unrelated remote host is syncing, AllHosts shows connecting progress while scoping to local stays live.
        val multiHostsSync = listOf(
            multiHosts[0],
            HostState(
                host = HostInfo(id = "host-dev", name = "devbox", mode = ProtocolConstants.TRANSPORT_SSH),
                phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                syncLocalSeq = 999,
                syncTargetSeq = 1000,
            ),
            multiHosts[2],
        )
        val allSync = SidebarGroupingFallback.buildHostSwitcherSummary(multiEntries, multiHostsSync, "")
        assertEquals(HostSwitcherMode.ALL_HOSTS, allSync.mode)
        assertEquals(HostSwitcherTone.CONNECTING, allSync.tone)
        assertTrue(allSync.activeConnecting)
        assertEquals("host-dev", allSync.connectingHostId)
        assertEquals("devbox", allSync.connectingName)
        assertEquals(99, allSync.syncPercent)

        val scopedLocalWhileRemoteSyncs = SidebarGroupingFallback.buildHostSwitcherSummary(
            multiEntries,
            multiHostsSync,
            "host-local",
        )
        assertEquals(HostSwitcherMode.SCOPED_HOST, scopedLocalWhileRemoteSyncs.mode)
        assertEquals(HostSwitcherTone.LIVE, scopedLocalWhileRemoteSyncs.tone)
        assertFalse(scopedLocalWhileRemoteSyncs.activeConnecting)
        assertNull(scopedLocalWhileRemoteSyncs.syncPercent)

        // All offline in AllHosts exposes first offline host for quick inline reconnect.
        val allOfflineHosts = listOf(
            HostState(
                host = HostInfo(id = "host-local", name = "local", mode = ProtocolConstants.TRANSPORT_LOCAL),
                phase = ProtocolConstants.PHASE_DISCONNECTED,
            ),
            HostState(
                host = HostInfo(id = "host-dev", name = "devbox", mode = ProtocolConstants.TRANSPORT_SSH),
                phase = ProtocolConstants.PHASE_DISCONNECTED,
            ),
        )
        val allOffline = SidebarGroupingFallback.buildHostSwitcherSummary(multiEntries.take(2), allOfflineHosts, "")
        assertEquals(HostSwitcherMode.ALL_HOSTS, allOffline.mode)
        assertEquals(HostSwitcherTone.OFFLINE, allOffline.tone)
        assertEquals("host-local", allOffline.reconnectHostId)
        assertEquals(0, allOffline.liveCount)
        assertEquals(2, allOffline.totalCount)
    }

    @Test
    fun `global sort applies to hosts and workspaces while excluding archived and ephemeral sessions`() {
        val snap = StateSnapshot(
            hosts = listOf(
                HostState(host = HostInfo(id = "host-local", name = "local", mode = ProtocolConstants.TRANSPORT_LOCAL)),
                HostState(host = HostInfo(id = "host-remote-a", name = "alpha", mode = ProtocolConstants.TRANSPORT_SSH)),
                HostState(host = HostInfo(id = "host-remote-b", name = "beta", mode = ProtocolConstants.TRANSPORT_WSS)),
                HostState(host = HostInfo(id = "host-empty", name = "zeta", mode = ProtocolConstants.TRANSPORT_SSH)),
            ),
            projects = listOf(
                Project(
                    id = "proj-local-old",
                    hostId = "host-local",
                    name = "local-old",
                    sortOrder = 1,
                    createdAt = "2026-12-06T07:00:00Z",
                    updatedAt = "2026-12-06T08:00:00Z",
                ),
                Project(
                    id = "proj-local-empty",
                    hostId = "host-local",
                    name = "local-empty",
                    sortOrder = 2,
                    createdAt = "2026-12-06T11:40:00Z",
                    updatedAt = "2026-12-06T11:35:00Z",
                ),
                Project(
                    id = "proj-remote-a",
                    hostId = "host-remote-a",
                    name = "remote-a",
                    sortOrder = 1,
                    createdAt = "2026-12-06T06:00:00Z",
                    updatedAt = "2026-12-06T06:00:00Z",
                ),
                Project(
                    id = "proj-remote-b",
                    hostId = "host-remote-b",
                    name = "remote-b",
                    sortOrder = 1,
                    createdAt = "2026-12-06T10:00:00Z",
                    updatedAt = "2026-12-06T10:00:00Z",
                ),
            ),
            sessions = mapOf(
                "s-local" to Session(
                    id = "s-local",
                    projectId = "proj-local-old",
                    hostId = "host-local",
                    createdAt = "2026-12-06T10:00:00Z",
                    updatedAt = "2026-12-06T11:30:00Z",
                ),
                "s-local-arch" to Session(
                    id = "s-local-arch",
                    projectId = "proj-local-old",
                    hostId = "host-local",
                    archived = true,
                    createdAt = "2026-12-06T11:59:59Z",
                    updatedAt = "2026-12-06T11:59:59Z",
                ),
                "s-remote-b-eph" to Session(
                    id = "s-remote-b-eph",
                    projectId = "proj-remote-b",
                    hostId = "host-remote-b",
                    ephemeral = true,
                    createdAt = "2026-12-06T11:59:59Z",
                    updatedAt = "2026-12-06T11:59:59Z",
                ),
                "s-remote-a" to Session(
                    id = "s-remote-a",
                    projectId = "proj-remote-a",
                    hostId = "host-remote-a",
                    pinned = true,
                    createdAt = "2026-12-06T02:00:00Z",
                    updatedAt = "2026-12-06T11:58:00Z",
                ),
                "s-remote-b" to Session(
                    id = "s-remote-b",
                    projectId = "proj-remote-b",
                    hostId = "host-remote-b",
                    createdAt = "2026-12-06T11:55:00Z",
                    updatedAt = "2026-12-06T11:10:00Z",
                ),
            ),
        )

        assertEquals(
            listOf("host-remote-a", "host-local", "host-remote-b", "host-empty"),
            SidebarGroupingFallback.buildSidebarHostScopeEntries(snap, SessionSortOrder.UPDATED).map { it.hostId },
        )
        assertEquals(
            listOf("host-remote-b", "host-local", "host-remote-a", "host-empty"),
            SidebarGroupingFallback.buildSidebarHostScopeEntries(snap, SessionSortOrder.CREATED).map { it.hostId },
        )
        assertEquals(
            listOf("host-local", "host-remote-a", "host-remote-b", "host-empty"),
            SidebarGroupingFallback.buildSidebarHostScopeEntries(snap, SessionSortOrder.MANUAL).map { it.hostId },
        )

        assertEquals(
            listOf("proj-remote-a", "proj-local-empty", "proj-local-old", "proj-remote-b"),
            SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.UPDATED)
                .filter { it.kind == "project" }.map { it.projectId },
        )
        assertEquals(
            listOf("proj-remote-b", "proj-local-empty", "proj-local-old", "proj-remote-a"),
            SidebarGroupingFallback.groupSessions(snap, SessionGroupMode.PROJECTS, SessionSortOrder.CREATED)
                .filter { it.kind == "project" }.map { it.projectId },
        )
        assertEquals(
            listOf("proj-remote-a", "proj-local-empty", "proj-local-old", "proj-remote-b"),
            SidebarGroupingFallback.sortProjectsForSidebar(
                snap.projects,
                snap.sessions.values.toList(),
                SessionSortOrder.UPDATED,
            ).map { it.id },
        )
    }
}
