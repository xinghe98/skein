package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.CollabBriefSection
import io.github.xinghe98.skein.protocol.CollabFollowUp
import io.github.xinghe98.skein.protocol.CollabSubTask
import io.github.xinghe98.skein.protocol.CollabUpdate
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.WorkLogPayload
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class SubagentCollabParityTest {

    @Serializable
    private data class CollabFixtureSuite(
        @SerialName("schema_version") val schemaVersion: Int = 0,
        val cases: List<CollabFixtureCase> = emptyList(),
    )

    @Serializable
    private data class CollabFixtureCase(
        val id: String = "",
        val description: String = "",
        @SerialName("tool_calls") val toolCalls: List<ToolCallState> = emptyList(),
        @SerialName("work_log") val workLog: List<WorkLogPayload> = emptyList(),
        val expected: CollabFixtureExpectedBlock = CollabFixtureExpectedBlock(),
    )

    @Serializable
    private data class CollabFixtureExpectedBlock(
        @SerialName("subagent_count") val subagentCount: Int = 0,
        @SerialName("tool_count") val toolCount: Int = 0,
        @SerialName("total_count") val totalCount: Int = 0,
        val items: List<CollabFixtureExpectedItem> = emptyList(),
    )

    @Serializable
    private data class CollabFixtureExpectedItem(
        val id: String = "",
        val category: String = "",
        val title: String = "",
        val collab: SubagentCollab? = null,
    )

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    @Test
    fun `kmp ActivitySummaryFallback matches Go canonical SubagentCollab on all golden fixtures`() {
        val fixtureFile = locateRepoFile("spec/fixtures/subagent_collab_cases.json")
        val suite = ProtocolJson.decodeFromString<CollabFixtureSuite>(fixtureFile.readText(Charsets.UTF_8))

        assertEquals("Unexpected fixture schema_version", 1, suite.schemaVersion)
        assertTrue("Expected at least 10 golden fixture cases, got ${suite.cases.size}", suite.cases.size >= 10)

        for (tc in suite.cases) {
            val got = ActivitySummaryFallback.summarize(tc.toolCalls, tc.workLog)
            assertEquals("[${tc.id}] subagentCount", tc.expected.subagentCount, got.subagentCount)
            assertEquals("[${tc.id}] toolCount", tc.expected.toolCount, got.toolCount)
            assertEquals("[${tc.id}] totalCount", tc.expected.totalCount, got.totalCount)
            assertEquals("[${tc.id}] items.size", tc.expected.items.size, got.items.size)

            tc.expected.items.forEachIndexed { idx, wantItem ->
                val gotItem = got.items[idx]
                assertEquals("[${tc.id}] items[$idx].id", wantItem.id, gotItem.id)
                assertEquals("[${tc.id}] items[$idx].category", wantItem.category, gotItem.category)
                assertEquals("[${tc.id}] items[$idx].title", wantItem.title, gotItem.title)

                val wantCollab = wantItem.collab
                val gotCollab = gotItem.collab
                if (wantCollab == null) {
                    assertEquals("[${tc.id}] items[$idx].collab should be null", null, gotCollab)
                } else {
                    assertNotNull("[${tc.id}] items[$idx].collab should not be null", gotCollab)
                    assertCollabEquals("[${tc.id}] items[$idx].collab", wantCollab, gotCollab!!)
                }
            }

            // Verify subagentItems() returns only assignment subagents, never follow-ups.
            val subs = got.subagentItems()
            assertEquals("[${tc.id}] subagentItems().size", tc.expected.subagentCount, subs.size)
            for (s in subs) {
                assertFalse(
                    "[${tc.id}] subagentItems() leaked follow-up item ${s.id}",
                    s.collab?.kind == ProtocolConstants.COLLAB_KIND_FOLLOWUP,
                )
            }
        }
    }

    @Test
    fun `go-emitted ActivityItem with SubagentCollab deserializes accurately across bridge JSON`() {
        val rawTimelineJson = """
            {
              "session_id": "sess-bridge-collab",
              "activity_summary": {
                "command_count": 0,
                "tool_count": 0,
                "edited_file_count": 0,
                "subagent_count": 1,
                "total_count": 1,
                "active_count": 0,
                "items": [
                  {
                    "id": "tc-assign-1",
                    "turn_id": "turn-1",
                    "seq": 40,
                    "category": "subagent",
                    "kind": "subagent",
                    "name": "invoke_subagent",
                    "title": "Theme Engineer",
                    "status": "done",
                    "active": false,
                    "started_at": "2026-12-13T10:03:00Z",
                    "updated_at": "2026-12-13T10:03:01Z",
                    "collab": {
                      "kind": "assignment",
                      "display_name": "Theme Engineer",
                      "name_source": "role",
                      "monogram": "TE",
                      "ordinal": 1,
                      "tone_index": 0,
                      "summary": "Add colleague_1..4 tokens across all 6 themes.",
                      "brief": "## Task\nAdd colleague_1..4 tokens across all 6 themes.",
                      "brief_sections": [
                        {
                          "kind": "task",
                          "heading": "Task",
                          "body": "Add colleague_1..4 tokens across all 6 themes."
                        }
                      ],
                      "brief_truncated": true,
                      "brief_original_bytes": 12345,
                      "sub_tasks": [
                        {
                          "name": "TokenSync",
                          "agent": "reviewer",
                          "task": "Verify WCAG contrast"
                        }
                      ],
                      "type_code": "generalist",
                      "type_raw": "",
                      "model_code": "custom",
                      "model_raw": "gpt-5.3-codex",
                      "workspace_code": "branch",
                      "phase": "reported",
                      "conversation_id": "conv-123",
                      "updates": [
                        {
                          "text": "Running agent Theme Engineer...",
                          "at": "2026-12-13T10:03:01Z"
                        }
                      ],
                      "handoff": "All 6 themes updated and verified.",
                      "follow_ups": [
                        {
                          "item_id": "tc-follow-1",
                          "text": "Remember to sync iOS Widget palette tokens as well.",
                          "at": "2026-12-13T10:04:00Z"
                        }
                      ]
                    }
                  },
                  {
                    "id": "tc-follow-1",
                    "turn_id": "turn-1",
                    "seq": 41,
                    "category": "tool",
                    "kind": "tool",
                    "name": "send_message",
                    "title": "Remember to sync iOS Widget palette tokens as well.",
                    "status": "done",
                    "active": false,
                    "started_at": "2026-12-13T10:04:00Z",
                    "collab": {
                      "kind": "followup",
                      "tone_index": 0,
                      "summary": "Remember to sync iOS Widget palette tokens as well.",
                      "brief": "Remember to sync iOS Widget palette tokens as well.",
                      "phase": "reported",
                      "handoff": "Message delivered.",
                      "recipient": "conv-123",
                      "linked_item_id": "tc-assign-1"
                    }
                  }
                ]
              }
            }
        """.trimIndent()

        val timeline = ProtocolJson.decodeFromString<SessionTimeline>(rawTimelineJson)
        val summary = timeline.resolvedActivitySummary()
        assertEquals(1, summary.subagentCount)
        assertEquals(0, summary.toolCount)
        assertEquals(1, summary.totalCount)
        assertEquals(1, summary.subagentItems().size)
        assertEquals("tc-assign-1", summary.subagentItems().single().id)

        val assignCollab = summary.items[0].collab
        assertNotNull(assignCollab)
        assertCollabEquals(
            "deserialized assignment",
            SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                displayName = "Theme Engineer",
                nameSource = "role",
                monogram = "TE",
                ordinal = 1,
                toneIndex = 0,
                summary = "Add colleague_1..4 tokens across all 6 themes.",
                brief = "## Task\nAdd colleague_1..4 tokens across all 6 themes.",
                briefSections = listOf(
                    CollabBriefSection(
                        kind = "task",
                        heading = "Task",
                        body = "Add colleague_1..4 tokens across all 6 themes.",
                    ),
                ),
                briefTruncated = true,
                briefOriginalBytes = 12345,
                subTasks = listOf(CollabSubTask(name = "TokenSync", agent = "reviewer", task = "Verify WCAG contrast")),
                typeCode = "generalist",
                modelCode = "custom",
                modelRaw = "gpt-5.3-codex",
                workspaceCode = "branch",
                phase = ProtocolConstants.COLLAB_PHASE_REPORTED,
                conversationId = "conv-123",
                updates = listOf(CollabUpdate(text = "Running agent Theme Engineer...", at = "2026-12-13T10:03:01Z")),
                handoff = "All 6 themes updated and verified.",
                followUps = listOf(
                    CollabFollowUp(
                        itemId = "tc-follow-1",
                        text = "Remember to sync iOS Widget palette tokens as well.",
                        at = "2026-12-13T10:04:00Z",
                    ),
                ),
            ),
            assignCollab!!,
        )

        val followCollab = summary.items[1].collab
        assertNotNull(followCollab)
        assertEquals(ProtocolConstants.COLLAB_KIND_FOLLOWUP, followCollab!!.kind)
        assertEquals("conv-123", followCollab.recipient)
        assertEquals("tc-assign-1", followCollab.linkedItemId)

        // Slicing a single linked follow-up into fromItems preserves its cross-turn link and excludes it from tool/total counts.
        val slicedFollowOnly = ActivitySummaryFallback.fromItems(listOf(summary.items[1]))
        assertEquals(0, slicedFollowOnly.toolCount)
        assertEquals(0, slicedFollowOnly.totalCount)
        assertEquals("tc-assign-1", slicedFollowOnly.items.single().collab?.linkedItemId)
    }

    @Test
    fun `long brief proportionally trims oversized sections while preserving short task and rules sections`() {
        val longContext = "Context sentence explaining existing timeline layout. ".repeat(180)
        val brief = buildString {
            append("## Task\nImplement cross-platform colleague cards.\n\n")
            append("## Background\n")
            append(longContext)
            append("\n\n## IMPORTANT WORKSPACE SAFETY RULES\n- Never edit unrelated files.\n\n")
            append("## Deliverables\n- Diff and tests.")
        }

        val summary = ActivitySummaryFallback.summarize(
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-ui",
                    seq = 1L,
                    turnId = "turn-1",
                    name = "invoke_subagent",
                    kind = "other",
                    input = buildJsonObject {
                        put("TypeName", JsonPrimitive("self"))
                        put("Role", JsonPrimitive("UI Engineer"))
                        put("Model", JsonPrimitive("inherit"))
                        put("Workspace", JsonPrimitive("branch"))
                        put("Prompt", JsonPrimitive(brief))
                    },
                    output = """Created the following subagent: {"conversationId":"conv-ui-1"}""",
                    status = "done",
                    timestamp = "2026-12-13T13:00:00Z",
                    updatedAt = "2026-12-13T13:00:01Z",
                ),
                ToolCallState(
                    toolCallId = "tc-fu",
                    seq = 2L,
                    turnId = "turn-2",
                    name = "send_message",
                    kind = "other",
                    input = buildJsonObject {
                        put("Recipient", JsonPrimitive("conv-ui-1"))
                        put("Message", JsonPrimitive("Also verify mobile tablet layout."))
                    },
                    status = "done",
                    timestamp = "2026-12-13T13:01:00Z",
                ),
            ),
            workLog = emptyList(),
        )

        assertEquals(1, summary.subagentCount)
        assertEquals(0, summary.toolCount)
        assertEquals(1, summary.totalCount)

        val collab = summary.items[0].collab
        assertNotNull(collab)
        assertEquals("UI Engineer", collab!!.displayName)
        assertEquals("UE", collab.monogram)
        assertEquals(ProtocolConstants.COLLAB_PHASE_DISPATCHED, collab.phase)
        assertEquals(4, collab.briefSections.size)
        assertEquals(listOf("task", "context", "rules", "deliverable"), collab.briefSections.map { it.kind })
        assertEquals("Implement cross-platform colleague cards.", collab.briefSections[0].body)
        assertEquals("- Never edit unrelated files.", collab.briefSections[2].body)
        assertEquals("- Diff and tests.", collab.briefSections[3].body)
        assertTrue(collab.briefTruncated)
        assertTrue("Expected briefOriginalBytes > 9000, got ${collab.briefOriginalBytes}", collab.briefOriginalBytes > 9000)
        val totalSectionRunes = collab.briefSections.sumOf { it.body.length }
        assertTrue("totalSectionRunes=$totalSectionRunes must be <= 6000", totalSectionRunes <= 6000)
        assertEquals(1, collab.followUps.size)
        assertEquals("Also verify mobile tablet layout.", collab.followUps[0].text)
    }

    @Test
    fun `five parallel siblings wrap tone index cyclically and legacy fromItems builds missing collab`() {
        val fiveCalls = (1..5).map { i ->
            ToolCallState(
                toolCallId = "sib-$i",
                seq = i.toLong(),
                turnId = "turn-5",
                name = "invoke_subagent",
                kind = "other",
                input = buildJsonObject {
                    put("Role", JsonPrimitive("Worker $i"))
                    put("Prompt", JsonPrimitive("Do slice $i."))
                },
                status = "running",
            )
        }
        val summary = ActivitySummaryFallback.summarize(fiveCalls, emptyList())
        assertEquals(listOf(1, 2, 3, 4, 5), summary.items.map { it.collab?.ordinal })
        assertEquals(listOf(0, 1, 2, 3, 0), summary.items.map { it.collab?.toneIndex })

        // Legacy items lacking collab (e.g. from older daemon snapshots) still hydrate via fromItems.
        val legacyItems = listOf(
            ActivityItem(
                id = "legacy-sub-1",
                turnId = "turn-legacy",
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                name = "invoke_subagent",
                title = "Run invoke_subagent",
                inputText = """{"Role":"Protocol Auditor","TypeName":"reviewer","Prompt":"Check JSON field names."}""",
                status = "running",
                active = true,
            ),
        )
        val hydrated = ActivitySummaryFallback.fromItems(legacyItems)
        assertEquals(1, hydrated.subagentCount)
        assertEquals("Protocol Auditor", hydrated.items.single().title)
        assertEquals("PA", hydrated.items.single().collab?.monogram)
        assertEquals(1, hydrated.items.single().collab?.ordinal)
        assertEquals(0, hydrated.items.single().collab?.toneIndex)
    }

    @Test
    fun `commonMain collab fallback files contain zero java or android platform imports`() {
        val files = listOf(
            locateRepoFile("apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/protocol/SubagentCollabFallback.kt"),
            locateRepoFile("apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/protocol/ActivitySummaryFallback.kt"),
            locateRepoFile("apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/protocol/ProtocolModels.kt"),
        )
        val forbiddenImport = Regex("""^\s*import\s+(java\.|javax\.|android\.)""", RegexOption.MULTILINE)
        for (f in files) {
            val src = f.readText(Charsets.UTF_8)
            assertFalse("${f.name} must not import java.* or android.*", forbiddenImport.containsMatchIn(src))
        }
    }

    private fun assertCollabEquals(prefix: String, want: SubagentCollab, got: SubagentCollab) {
        assertEquals("$prefix.kind", want.kind, got.kind)
        assertEquals("$prefix.displayName", want.displayName, got.displayName)
        assertEquals("$prefix.nameSource", want.nameSource, got.nameSource)
        assertEquals("$prefix.monogram", want.monogram, got.monogram)
        assertEquals("$prefix.ordinal", want.ordinal, got.ordinal)
        assertEquals("$prefix.toneIndex", want.toneIndex, got.toneIndex)
        assertEquals("$prefix.summary", want.summary, got.summary)
        assertEquals("$prefix.brief", want.brief, got.brief)
        assertEquals("$prefix.briefSections", want.briefSections, got.briefSections)
        assertEquals("$prefix.briefTruncated", want.briefTruncated, got.briefTruncated)
        assertEquals("$prefix.briefOriginalBytes", want.briefOriginalBytes, got.briefOriginalBytes)
        assertEquals("$prefix.subTasks", want.subTasks, got.subTasks)
        assertEquals("$prefix.typeCode", want.typeCode, got.typeCode)
        assertEquals("$prefix.typeRaw", want.typeRaw, got.typeRaw)
        assertEquals("$prefix.modelCode", want.modelCode, got.modelCode)
        assertEquals("$prefix.modelRaw", want.modelRaw, got.modelRaw)
        assertEquals("$prefix.workspaceCode", want.workspaceCode, got.workspaceCode)
        assertEquals("$prefix.phase", want.phase, got.phase)
        assertEquals("$prefix.conversationId", want.conversationId, got.conversationId)
        assertEquals("$prefix.updates", want.updates, got.updates)
        assertEquals("$prefix.handoff", want.handoff, got.handoff)
        assertEquals("$prefix.followUps", want.followUps, got.followUps)
        assertEquals("$prefix.recipient", want.recipient, got.recipient)
        assertEquals("$prefix.linkedItemId", want.linkedItemId, got.linkedItemId)
        assertEquals(prefix, want, got)
    }
}
