package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.CollabBriefSection
import io.github.xinghe98.skein.protocol.CollabFollowUp
import io.github.xinghe98.skein.protocol.CollabSubTask
import io.github.xinghe98.skein.protocol.CollabUpdate
import io.github.xinghe98.skein.protocol.FileLocation
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.ui.components.ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS
import io.github.xinghe98.skein.ui.components.CollabCardLayoutMode
import io.github.xinghe98.skein.ui.components.LIVE_ACTIVITY_CLOCK_SKEW_TOLERANCE_MS
import io.github.xinghe98.skein.ui.components.LIVE_ACTIVITY_DWELL_MS
import io.github.xinghe98.skein.ui.components.buildActivityDetailFileLines
import io.github.xinghe98.skein.ui.components.buildActivityDetailPreview
import io.github.xinghe98.skein.ui.components.buildActivityItemCopyText
import io.github.xinghe98.skein.ui.components.computeCollabRows
import io.github.xinghe98.skein.ui.components.filterVisibleLiveActivityItems
import io.github.xinghe98.skein.ui.components.formatActivityDuration
import io.github.xinghe98.skein.ui.components.formatActivitySummaryText
import io.github.xinghe98.skein.ui.components.formatCollabByteSize
import io.github.xinghe98.skein.ui.components.formatCollabHumanTranscript
import io.github.xinghe98.skein.ui.components.isCollabLive
import io.github.xinghe98.skein.ui.components.resolveCollabDisplayName
import io.github.xinghe98.skein.ui.components.resolveCollabMetaTags
import io.github.xinghe98.skein.ui.components.resolveCollabSummary
import io.github.xinghe98.skein.ui.components.shouldShowCollapsedActivityDuration
import io.github.xinghe98.skein.ui.components.toggleCollabRowSelection
import io.github.xinghe98.skein.ui.components.truncateActivityOutput
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class ActivitySummaryTest {

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    @Test
    fun `go canonical ActivitySummary and SessionTimeline JSON deserialize accurately`() {
        val rawTimelineJson = """
            {
              "session_id": "sess-go-canonical",
              "work_log": [
                {
                  "entry_id": "call-1",
                  "turn_id": "turn-1",
                  "kind": "command",
                  "title": "go test ./...",
                  "summary": "/workspace/skein",
                  "status": "done"
                }
              ],
              "tool_calls": [
                {
                  "tool_call_id": "call-1",
                  "seq": 10,
                  "turn_id": "turn-1",
                  "name": "bash",
                  "kind": "execute",
                  "input": {"command": "go test ./..."},
                  "output": "PASS",
                  "status": "done",
                  "timestamp": "2026-12-06T12:00:00Z",
                  "updated_at": "2026-12-06T12:00:01.200Z"
                }
              ],
              "activity_summary": {
                "command_count": 15,
                "tool_count": 42,
                "edited_file_count": 14,
                "subagent_count": 1,
                "total_count": 72,
                "active_count": 1,
                "active_command_count": 1,
                "failed_count": 0,
                "edited_files": ["path/a.go"],
                "items": [
                  {
                    "id": "call-1",
                    "turn_id": "turn-1",
                    "seq": 10,
                    "category": "command",
                    "kind": "command",
                    "name": "bash",
                    "title": "go test ./...",
                    "command": "go test ./...",
                    "summary": "/workspace/skein",
                    "input_text": "{\n  \"command\": \"go test ./...\"\n}",
                    "output": "PASS",
                    "locations": [{"path": "a.go", "start_line": 10, "end_line": 20}],
                    "file_paths": ["a.go"],
                    "additions": 12,
                    "deletions": 3,
                    "status": "done",
                    "active": false,
                    "started_at": "2026-12-06T12:00:00Z",
                    "updated_at": "2026-12-06T12:00:01Z",
                    "duration_ms": 1200
                  },
                  {
                    "id": "call-2",
                    "turn_id": "turn-1",
                    "seq": 11,
                    "category": "command",
                    "kind": "command",
                    "name": "bash",
                    "title": "go vet ./...",
                    "command": "go vet ./...",
                    "status": "running",
                    "active": true
                  }
                ]
              }
            }
        """.trimIndent()

        val timeline = ProtocolJson.decodeFromString<SessionTimeline>(rawTimelineJson)
        assertEquals("turn-1", timeline.workLog.single().turnId)
        assertEquals("2026-12-06T12:00:01.200Z", timeline.toolCalls.single().updatedAt)

        val summary = timeline.activitySummary
        assertNotNull(summary)
        // resolvedActivitySummary() prefers Go's canonical summary over local recomputation.
        val resolved = timeline.resolvedActivitySummary()
        assertEquals(summary, resolved)
        assertEquals(15, resolved.commandCount)
        assertEquals(42, resolved.toolCount)
        assertEquals(14, resolved.editedFileCount)
        assertEquals(1, resolved.subagentCount)
        assertEquals(72, resolved.totalCount)
        assertEquals(1, resolved.activeCount)
        assertEquals(1, resolved.activeCommandCount)
        assertEquals(0, resolved.failedCount)
        assertEquals(listOf("path/a.go"), resolved.editedFiles)
        assertTrue(resolved.hasActivity)

        val firstItem = resolved.items.first()
        assertEquals("call-1", firstItem.id)
        assertEquals("turn-1", firstItem.turnId)
        assertEquals(10L, firstItem.seq)
        assertEquals(ProtocolConstants.ACTIVITY_CATEGORY_COMMAND, firstItem.category)
        assertEquals("go test ./...", firstItem.command)
        assertEquals("/workspace/skein", firstItem.summary)
        assertEquals("PASS", firstItem.output)
        assertEquals(12, firstItem.additions)
        assertEquals(3, firstItem.deletions)
        assertEquals(1200L, firstItem.durationMs)
        assertEquals(listOf(FileLocation("a.go", 10, 20)), firstItem.locations)
        assertEquals(listOf("a.go"), firstItem.filePaths)

        assertEquals(listOf("call-2"), resolved.activeItems().map { it.id })
    }

    @Test
    fun `resolvedActivitySummary fallback deduplicates merges and categorizes matching Go rules`() {
        val timeline = SessionTimeline(
            sessionId = "sess-legacy",
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "call-cmd-1",
                    seq = 10L,
                    turnId = "turn-1",
                    name = "bash",
                    kind = "execute",
                    input = buildJsonObject {
                        put("command", JsonPrimitive("go test -count=1 ./apps/desktop/..."))
                    },
                    output = "ok github.com/xinghe98/skein 1.2s",
                    status = "done",
                    timestamp = "2026-12-06T12:00:00Z",
                    updatedAt = "2026-12-06T12:00:01.200Z",
                ),
                ToolCallState(
                    toolCallId = "call-read-1",
                    seq = 11L,
                    turnId = "turn-1",
                    name = "read_file",
                    kind = "read",
                    input = buildJsonObject {
                        put("path", JsonPrimitive("apps/desktop/internal/gui/timeline.go"))
                    },
                    locations = listOf(FileLocation("apps/desktop/internal/gui/timeline.go", startLine = 100)),
                    status = "done",
                    timestamp = "2026-12-06T12:00:02Z",
                    updatedAt = "2026-12-06T12:00:02.050Z",
                ),
                ToolCallState(
                    toolCallId = "call-edit-1",
                    seq = 12L,
                    turnId = "turn-1",
                    name = "apply_patch",
                    kind = "edit",
                    locations = listOf(FileLocation("apps/desktop/internal/gui/timeline.go", startLine = 1060)),
                    additions = 24,
                    deletions = 8,
                    status = "done",
                    timestamp = "2026-12-06T12:00:03Z",
                    updatedAt = "2026-12-06T12:00:03.100Z",
                ),
                ToolCallState(
                    toolCallId = "call-edit-2",
                    seq = 13L,
                    turnId = "turn-1",
                    name = "edit_file",
                    kind = "edit",
                    // Same file with Windows separators must deduplicate in editedFileCount.
                    locations = listOf(FileLocation("""apps\desktop\internal\gui\timeline.go""", startLine = 1120)),
                    additions = 5,
                    deletions = 2,
                    status = "done",
                    timestamp = "2026-12-06T12:00:04Z",
                ),
                ToolCallState(
                    toolCallId = "call-cmd-running",
                    seq = 14L,
                    turnId = "turn-1",
                    name = "bash",
                    kind = "execute",
                    input = buildJsonObject {
                        put("command", JsonPrimitive("go vet ./..."))
                    },
                    status = "running",
                    timestamp = "2026-12-06T12:00:05Z",
                ),
                ToolCallState(
                    toolCallId = "call-failed-1",
                    seq = 15L,
                    turnId = "turn-1",
                    name = "search",
                    kind = "search",
                    status = "error",
                ),
            ),
            workLog = listOf(
                // Merges into call-cmd-1 without double-counting.
                WorkLogPayload(
                    entryId = "call-cmd-1",
                    turnId = "turn-1",
                    kind = "command",
                    title = "go test -count=1 ./apps/desktop/...",
                    summary = "/workspace/skein",
                    status = "done",
                ),
                // Merges into call-edit-1 and adds app.go as a second unique edited file.
                WorkLogPayload(
                    entryId = "call-edit-1",
                    turnId = "turn-1",
                    kind = "edit",
                    title = "Updated timeline activity summary",
                    filePaths = listOf(
                        "apps/desktop/internal/gui/timeline.go",
                        "apps/desktop/internal/gui/app.go",
                    ),
                    additions = 24,
                    deletions = 8,
                    status = "done",
                ),
                // Standalone subagent worklog entry.
                WorkLogPayload(
                    entryId = "sub-reviewer",
                    turnId = "turn-1",
                    kind = "subagent",
                    title = "Code Reviewer",
                    status = "done",
                ),
            ),
            activitySummary = null,
        )

        val got = timeline.resolvedActivitySummary()
        assertEquals(7, got.totalCount)
        assertEquals(2, got.commandCount)
        assertEquals(2, got.toolCount)
        assertEquals(2, got.editedFileCount)
        assertEquals(1, got.subagentCount)
        assertEquals(1, got.activeCount)
        assertEquals(1, got.activeCommandCount)
        assertEquals(1, got.failedCount)
        assertEquals(
            listOf("apps/desktop/internal/gui/timeline.go", "apps/desktop/internal/gui/app.go"),
            got.editedFiles,
        )

        val mergedCmd = got.items.first { it.id == "call-cmd-1" }
        assertEquals("go test -count=1 ./apps/desktop/...", mergedCmd.command)
        assertEquals("/workspace/skein", mergedCmd.summary)
        assertEquals(1200L, mergedCmd.durationMs)
        assertEquals("ok github.com/xinghe98/skein 1.2s", mergedCmd.output)

        val mergedEdit = got.items.first { it.id == "call-edit-1" }
        assertEquals("Updated timeline activity summary", mergedEdit.title)
        assertEquals(2, mergedEdit.filePaths.size)

        assertEquals(listOf("call-cmd-running"), got.activeItems().map { it.id })
        assertEquals(listOf("Code Reviewer"), got.subagentItems().map { it.title })
    }

    @Test
    fun `empty timeline produces empty ActivitySummary`() {
        val empty = SessionTimeline(sessionId = "sess-empty").resolvedActivitySummary()
        assertEquals(ActivitySummary(), empty)
        assertFalse(empty.hasActivity)
        assertTrue(empty.activeItems().isEmpty())
        assertTrue(empty.subagentItems().isEmpty())
    }

    @Test
    fun `buildInterleavedTimelineItems scopes workLog and toolCalls per turn without cross-turn leakage`() {
        val timeline = SessionTimeline(
            sessionId = "sess-multi-turn-activity",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "Run checks"),
                TimelineMessage(id = "a1", seq = 2, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Checks done"),
                TimelineMessage(id = "u2", seq = 5, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Patch file"),
                TimelineMessage(id = "a2", seq = 6, turnId = "turn-2", role = ProtocolConstants.ROLE_ASSISTANT, content = "Patched"),
            ),
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-1",
                    seq = 2,
                    turnId = "turn-1",
                    name = "bash",
                    kind = "execute",
                    input = buildJsonObject { put("command", JsonPrimitive("go test ./...")) },
                    status = "done",
                ),
                ToolCallState(
                    toolCallId = "tc-2",
                    seq = 6,
                    turnId = "turn-2",
                    name = "apply_patch",
                    kind = "edit",
                    locations = listOf(FileLocation("pkg/mobile/bridge.go", startLine = 42)),
                    status = "done",
                ),
            ),
            workLog = listOf(
                WorkLogPayload(
                    entryId = "sub-1",
                    turnId = "turn-1",
                    kind = "subagent",
                    title = "Audit Scout",
                    status = "done",
                ),
                WorkLogPayload(
                    entryId = "tc-2",
                    turnId = "turn-2",
                    kind = "edit",
                    title = "Patched bridge.go",
                    filePaths = listOf("pkg/mobile/bridge.go"),
                    status = "done",
                ),
            ),
        )

        val blocks = buildInterleavedTimelineItems(timeline, sessionHarness = ProtocolConstants.HARNESS_CODEX)
            .filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        assertEquals(2, blocks.size)

        val turn1 = blocks[0]
        assertEquals("turn-1", turn1.turnId)
        assertEquals(1, turn1.activitySummary.commandCount)
        assertEquals(1, turn1.activitySummary.subagentCount)
        assertEquals(0, turn1.activitySummary.editedFileCount)
        assertEquals(listOf("Audit Scout"), turn1.activitySummary.subagentItems().map { it.title })

        val turn2 = blocks[1]
        assertEquals("turn-2", turn2.turnId)
        assertEquals(0, turn2.activitySummary.commandCount)
        assertEquals(0, turn2.activitySummary.subagentCount)
        assertEquals(1, turn2.activitySummary.editedFileCount)
        assertEquals(listOf("pkg/mobile/bridge.go"), turn2.activitySummary.editedFiles)
    }

    @Test
    fun `filterVisibleLiveActivityItems enforces 250ms dwell threshold and excludes subagents`() {
        assertEquals(250L, LIVE_ACTIVITY_DWELL_MS)
        val startedAt = "2026-12-06T12:00:00.000Z"
        // 2026-12-06T12:00:00.000Z epoch millis via IsoTimeParser
        val t0 = io.github.xinghe98.skein.platform.IsoTimeParser.parseEpochMillis(startedAt)!!

        val items = listOf(
            ActivityItem(
                id = "cmd-fast",
                category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                command = "git status",
                status = "running",
                active = true,
                startedAt = startedAt,
            ),
            ActivityItem(
                id = "sub-live",
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                title = "Background reviewer",
                status = "running",
                active = true,
                startedAt = startedAt,
            ),
            ActivityItem(
                id = "cmd-done",
                category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                command = "go vet ./...",
                status = "done",
                active = false,
                startedAt = startedAt,
            ),
        )

        // At +100ms, cmd-fast has not dwelled for 250ms yet; wakeup should schedule in 150ms.
        val beforeDwell = filterVisibleLiveActivityItems(items, nowEpochMs = t0 + 100L)
        assertTrue(beforeDwell.visibleItems.isEmpty())
        assertEquals(150L, beforeDwell.nextWakeupDelayMs)

        // At +250ms, cmd-fast surfaces and subagent remains excluded (rendered as pinned chip).
        val atDwell = filterVisibleLiveActivityItems(items, nowEpochMs = t0 + 250L)
        assertEquals(listOf("cmd-fast"), atDwell.visibleItems.map { it.id })
        assertEquals(0L, atDwell.nextWakeupDelayMs)

        // instant=true bypasses dwell immediately.
        val immediate = filterVisibleLiveActivityItems(items, nowEpochMs = t0 + 10L, instant = true)
        assertEquals(listOf("cmd-fast"), immediate.visibleItems.map { it.id })
        assertEquals(0L, immediate.nextWakeupDelayMs)

        // Missing timestamp also surfaces immediately without stalling.
        val missingTs = filterVisibleLiveActivityItems(
            listOf(items.first().copy(startedAt = "")),
            nowEpochMs = t0 + 10L,
        )
        assertEquals(listOf("cmd-fast"), missingTs.visibleItems.map { it.id })
        assertEquals(0L, missingTs.nextWakeupDelayMs)
    }

    @Test
    fun `filterVisibleLiveActivityItems surfaces remote future clock skew immediately while minor drift still dwells`() {
        assertEquals(50L, LIVE_ACTIVITY_CLOCK_SKEW_TOLERANCE_MS)
        val startedAt = "2026-12-06T12:00:00.000Z"
        val t0 = io.github.xinghe98.skein.platform.IsoTimeParser.parseEpochMillis(startedAt)!!
        val runningItem = listOf(
            ActivityItem(
                id = "cmd-remote",
                category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                command = "go test ./...",
                status = "running",
                active = true,
                startedAt = startedAt,
            ),
        )

        // Remote host clock ahead by 500ms or 5000ms (> 50ms tolerance): surface immediately instead of stalling.
        val skew500 = filterVisibleLiveActivityItems(runningItem, nowEpochMs = t0 - 500L)
        assertEquals(listOf("cmd-remote"), skew500.visibleItems.map { it.id })
        assertEquals(0L, skew500.nextWakeupDelayMs)

        val skew5000 = filterVisibleLiveActivityItems(runningItem, nowEpochMs = t0 - 5000L)
        assertEquals(listOf("cmd-remote"), skew5000.visibleItems.map { it.id })
        assertEquals(0L, skew5000.nextWakeupDelayMs)

        val skewJustOver = filterVisibleLiveActivityItems(runningItem, nowEpochMs = t0 - 51L)
        assertEquals(listOf("cmd-remote"), skewJustOver.visibleItems.map { it.id })
        assertEquals(0L, skewJustOver.nextWakeupDelayMs)

        // Within 50ms negative tolerance (-50ms, -10ms) or +100ms elapsed: still waits for 250ms dwell.
        val atTolerance = filterVisibleLiveActivityItems(runningItem, nowEpochMs = t0 - 50L)
        assertTrue(atTolerance.visibleItems.isEmpty())
        assertEquals(250L, atTolerance.nextWakeupDelayMs)

        val tinyNegative = filterVisibleLiveActivityItems(runningItem, nowEpochMs = t0 - 10L)
        assertTrue(tinyNegative.visibleItems.isEmpty())
        assertEquals(250L, tinyNegative.nextWakeupDelayMs)

        val midDwell = filterVisibleLiveActivityItems(runningItem, nowEpochMs = t0 + 100L)
        assertTrue(midDwell.visibleItems.isEmpty())
        assertEquals(150L, midDwell.nextWakeupDelayMs)
    }

    @Test
    fun `buildActivityDetailPreview truncates oversized inputText and output while preserving short payloads`() {
        val longInput = "a".repeat(ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS + 120)
        val longOutput = "b".repeat(ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS + 80)
        val oversized = ActivityItem(
            id = "call-huge",
            inputText = longInput,
            output = longOutput,
        )
        val preview = buildActivityDetailPreview(oversized)
        assertTrue(preview.inputTruncated)
        assertEquals(ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS, preview.inputShownChars)
        assertEquals("a".repeat(ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS) + "…", preview.inputPreview)
        assertTrue(preview.outputTruncated)
        assertEquals(ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS, preview.outputShownChars)
        assertEquals("b".repeat(ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS) + "…", preview.outputPreview)

        val compact = ActivityItem(
            id = "call-small",
            inputText = "{\"path\":\"a.go\"}\n",
            output = "OK\r\n",
        )
        val compactPreview = buildActivityDetailPreview(compact, maxChars = 64)
        assertFalse(compactPreview.inputTruncated)
        assertEquals("{\"path\":\"a.go\"}", compactPreview.inputPreview)
        assertEquals(15, compactPreview.inputShownChars)
        assertFalse(compactPreview.outputTruncated)
        assertEquals("OK", compactPreview.outputPreview)
        assertEquals(2, compactPreview.outputShownChars)
    }

    @Test
    fun `buildActivityItemCopyText formats command summary files full input and output cleanly`() {
        val longInput = "x".repeat(ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS + 32)
        val longOutput = "y".repeat(ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS + 48)
        val rich = ActivityItem(
            id = "call-rich",
            command = "go test ./...",
            summary = "Run repository unit tests",
            locations = listOf(FileLocation("pkg/mobile/bridge.go", startLine = 10, endLine = 25)),
            filePaths = listOf("""pkg\mobile\bridge.go""", "apps/mobile/README.md"),
            inputText = "$longInput\n",
            output = "$longOutput\r\n",
        )
        val copied = buildActivityItemCopyText(rich)
        assertEquals(
            listOf(
                "Command:\ngo test ./...",
                "Summary:\nRun repository unit tests",
                "Files:\npkg/mobile/bridge.go:L10-L25\napps/mobile/README.md",
                "Input:\n$longInput",
                "Output:\n$longOutput",
            ).joinToString("\n\n"),
            copied,
        )

        // Duplicate summary equal to command is omitted.
        val dupSummary = ActivityItem(
            id = "call-dup",
            command = "git status",
            summary = "git status",
        )
        assertEquals("Command:\ngit status", buildActivityItemCopyText(dupSummary))

        // Fallback when all detail fields are blank.
        val fallbackItem = ActivityItem(id = "call-min", name = "bash", title = "Shell")
        assertEquals("bash", buildActivityItemCopyText(fallbackItem))
        assertEquals("", buildActivityItemCopyText(ActivityItem(id = "call-empty")))
    }

    @Test
    fun `activity detail helpers format duration deduplicate file lines and truncate long output`() {
        assertEquals("", formatActivityDuration(0L))
        assertEquals("420ms", formatActivityDuration(420L))
        assertEquals("1.2s", formatActivityDuration(1200L))
        assertEquals("14s", formatActivityDuration(14_000L))
        assertEquals("2m 5s", formatActivityDuration(125_000L))

        val item = ActivityItem(
            id = "edit-1",
            locations = listOf(
                FileLocation("pkg/mobile/bridge.go", startLine = 10, endLine = 25),
                FileLocation("internal/client/projection.go", startLine = 40),
            ),
            filePaths = listOf(
                """pkg\mobile\bridge.go""",
                "apps/mobile/README.md",
            ),
        )
        assertEquals(
            listOf(
                "pkg/mobile/bridge.go:L10-L25",
                "internal/client/projection.go:L40",
                "apps/mobile/README.md",
            ),
            buildActivityDetailFileLines(item),
        )

        val (shortText, shortTrunc, shortLen) = truncateActivityOutput("PASS\n", maxChars = 20)
        assertEquals("PASS", shortText)
        assertFalse(shortTrunc)
        assertEquals(4, shortLen)

        val (longText, longTrunc, longLen) = truncateActivityOutput("abcdefghij1234567890", maxChars = 10)
        assertEquals("abcdefghij…", longText)
        assertTrue(longTrunc)
        assertEquals(10, longLen)
    }

    @Test
    fun `formatActivitySummaryText renders all 7 category combinations and fallbacks in en-US and zh-CN`() {
        // 1. All 3 categories (plural & singular)
        assertEquals(
            "Ran 15 commands, used 42 tools, and edited 14 files",
            formatActivitySummaryText(
                ActivitySummary(commandCount = 15, toolCount = 42, editedFileCount = 14, totalCount = 71),
                "en-US",
            ),
        )
        assertEquals(
            "已运行 15 条命令、已使用 42 个工具并已编辑 14 个文件",
            formatActivitySummaryText(
                ActivitySummary(commandCount = 15, toolCount = 42, editedFileCount = 14, totalCount = 71),
                "zh-CN",
            ),
        )
        assertEquals(
            "Ran 1 command, used 1 tool, and edited 1 file",
            formatActivitySummaryText(
                ActivitySummary(commandCount = 1, toolCount = 1, editedFileCount = 1, totalCount = 3),
                "en-US",
            ),
        )

        // 2. Command + tool
        assertEquals(
            "Ran 2 commands and used 3 tools",
            formatActivitySummaryText(ActivitySummary(commandCount = 2, toolCount = 3, totalCount = 5), "en-US"),
        )
        assertEquals(
            "已运行 2 条命令并已使用 3 个工具",
            formatActivitySummaryText(ActivitySummary(commandCount = 2, toolCount = 3, totalCount = 5), "zh-CN"),
        )

        // 3. Command + edit
        assertEquals(
            "Ran 1 command and edited 2 files",
            formatActivitySummaryText(ActivitySummary(commandCount = 1, editedFileCount = 2, totalCount = 3), "en-US"),
        )
        assertEquals(
            "已运行 1 条命令并已编辑 2 个文件",
            formatActivitySummaryText(ActivitySummary(commandCount = 1, editedFileCount = 2, totalCount = 3), "zh-CN"),
        )

        // 4. Tool + edit
        assertEquals(
            "Used 4 tools and edited 1 file",
            formatActivitySummaryText(ActivitySummary(toolCount = 4, editedFileCount = 1, totalCount = 5), "en-US"),
        )
        assertEquals(
            "已使用 4 个工具并已编辑 1 个文件",
            formatActivitySummaryText(ActivitySummary(toolCount = 4, editedFileCount = 1, totalCount = 5), "zh-CN"),
        )

        // 5-7. Single categories
        assertEquals(
            "Ran 3 commands",
            formatActivitySummaryText(ActivitySummary(commandCount = 3, totalCount = 3), "en-US"),
        )
        assertEquals(
            "已运行 3 条命令",
            formatActivitySummaryText(ActivitySummary(commandCount = 3, totalCount = 3), "zh-CN"),
        )
        assertEquals(
            "Used 1 tool",
            formatActivitySummaryText(ActivitySummary(toolCount = 1, totalCount = 1), "en-US"),
        )
        assertEquals(
            "Edited 2 files",
            formatActivitySummaryText(ActivitySummary(editedFileCount = 2, totalCount = 2), "en-US"),
        )

        // Subagent-only
        assertEquals(
            "Ran 1 subagent",
            formatActivitySummaryText(ActivitySummary(subagentCount = 1, totalCount = 1), "en-US"),
        )
        assertEquals(
            "已调用 2 个子代理",
            formatActivitySummaryText(ActivitySummary(subagentCount = 2, totalCount = 2), "zh-CN"),
        )

        // Generic fallback & empty
        assertEquals(
            "1 tool call",
            formatActivitySummaryText(ActivitySummary(totalCount = 1), "en-US"),
        )
        assertEquals(
            "已执行 4 次工具调用",
            formatActivitySummaryText(ActivitySummary(totalCount = 4), "zh-CN"),
        )
        assertEquals("", formatActivitySummaryText(ActivitySummary(), "en-US"))
    }

    @Test
    fun `activity strings are mirrored between en-US and zh-CN catalogs and UI files contain zero raw colors`() {
        val enJson = Json.parseToJsonElement(
            locateRepoFile("locales/mobile/en-US.json").readText(Charsets.UTF_8),
        ).jsonObject
        val zhJson = Json.parseToJsonElement(
            locateRepoFile("locales/mobile/zh-CN.json").readText(Charsets.UTF_8),
        ).jsonObject

        val requiredKeys = listOf(
            "timeline_tool_pending",
            "timeline_activity_commands_noun_one",
            "timeline_activity_commands_noun_other",
            "timeline_activity_tools_noun_one",
            "timeline_activity_tools_noun_other",
            "timeline_activity_files_noun_one",
            "timeline_activity_files_noun_other",
            "timeline_activity_subagents_noun_one",
            "timeline_activity_subagents_noun_other",
            "timeline_activity_ran_commands",
            "timeline_activity_used_tools",
            "timeline_activity_edited_files",
            "timeline_activity_ran_subagents",
            "timeline_activity_cmd_tool",
            "timeline_activity_cmd_edit",
            "timeline_activity_tool_edit",
            "timeline_activity_cmd_tool_edit",
            "timeline_activity_running_status",
            "timeline_activity_active_badge",
            "timeline_activity_failed_badge",
            "timeline_activity_detail_command",
            "timeline_activity_detail_input",
            "timeline_activity_detail_files",
            "timeline_activity_detail_output",
            "timeline_activity_detail_summary",
            "timeline_activity_output_truncated",
            "timeline_activity_fallback_calls",
            "timeline_activity_fallback_call_single",
            "timeline_activity_expand_cd",
            "timeline_activity_collapse_cd",
            "timeline_activity_copy_detail",
            "timeline_activity_copied_detail",
        )
        val placeholderRegex = Regex("""%\d+\$[ds]""")
        requiredKeys.forEach { key ->
            val enVal = enJson[key]?.jsonPrimitive?.content
            val zhVal = zhJson[key]?.jsonPrimitive?.content
            assertNotNull("Missing en-US locale key '$key'", enVal)
            assertNotNull("Missing zh-CN locale key '$key'", zhVal)
            assertEquals(
                "Placeholder mismatch for locale key '$key'",
                placeholderRegex.findAll(enVal!!).map { it.value }.sorted().toList(),
                placeholderRegex.findAll(zhVal!!).map { it.value }.sorted().toList(),
            )
        }
        assertEquals("Copy", enJson["timeline_activity_copy_detail"]?.jsonPrimitive?.content)
        assertEquals("复制", zhJson["timeline_activity_copy_detail"]?.jsonPrimitive?.content)
        assertEquals("Copied", enJson["timeline_activity_copied_detail"]?.jsonPrimitive?.content)
        assertEquals("已复制", zhJson["timeline_activity_copied_detail"]?.jsonPrimitive?.content)

        val uiFiles = listOf(
            locateRepoFile("apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/ActivitySummaryCard.kt"),
            locateRepoFile("apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SubagentCollabCards.kt"),
            locateRepoFile("apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt"),
        )
        val rawColorRegex = Regex("""\bColor\(\s*0x[0-9A-Fa-f]+|\bColor\.(White|Black|Red|Green|Blue)\b""")
        uiFiles.forEach { file ->
            val src = file.readText(Charsets.UTF_8)
            assertFalse(
                "${file.name} must use SkeinTheme.colors / SkeinTheme.tokens instead of raw Color literals",
                rawColorRegex.containsMatchIn(src),
            )
        }
    }

    @Test
    fun `colleague card responsive row chunking supports phone side-by-side tablet 3-col and accessibility fallback`() {
        fun sampleSubagents(n: Int): List<ActivityItem> =
            (1..n).map { idx ->
                ActivityItem(
                    id = "sa-$idx",
                    turnId = "turn-1",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                    name = "invoke_subagent",
                    title = "Colleague $idx",
                    status = "running",
                    active = true,
                    collab = SubagentCollab(
                        kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                        displayName = "Engineer $idx",
                        nameSource = "role",
                        monogram = "E$idx",
                        ordinal = idx,
                        toneIndex = (idx - 1) % 4,
                        phase = ProtocolConstants.COLLAB_PHASE_WORKING,
                    ),
                )
            }

        // Phone (360dp): 1 -> 1 WIDE
        val (phone1, hidden1) = computeCollabRows(sampleSubagents(1), maxWidthDp = 360f, fontScale = 1.0f, showAll = false)
        assertEquals(0, hidden1)
        assertEquals(1, phone1.size)
        assertEquals(CollabCardLayoutMode.WIDE, phone1[0].mode)
        assertEquals(1, phone1[0].items.size)

        // Phone (360dp): 2 -> 1 side-by-side COMPACT pair
        val (phone2, hidden2) = computeCollabRows(sampleSubagents(2), maxWidthDp = 360f, fontScale = 1.0f, showAll = false)
        assertEquals(0, hidden2)
        assertEquals(1, phone2.size)
        assertEquals(CollabCardLayoutMode.COMPACT, phone2[0].mode)
        assertEquals(listOf("sa-1", "sa-2"), phone2[0].items.map { it.id })

        // Phone (360dp): 3 -> 1 COMPACT pair + 1 trailing WIDE
        val (phone3, hidden3) = computeCollabRows(sampleSubagents(3), maxWidthDp = 360f, fontScale = 1.0f, showAll = false)
        assertEquals(0, hidden3)
        assertEquals(2, phone3.size)
        assertEquals(CollabCardLayoutMode.COMPACT, phone3[0].mode)
        assertEquals(2, phone3[0].items.size)
        assertEquals(CollabCardLayoutMode.WIDE, phone3[1].mode)
        assertEquals(listOf("sa-3"), phone3[1].items.map { it.id })

        // Phone (360dp): 5 -> first 4 as 2 COMPACT pairs + 1 hidden; showAll reveals trailing WIDE
        val (phone5Folded, hidden5) = computeCollabRows(sampleSubagents(5), maxWidthDp = 360f, fontScale = 1.0f, showAll = false)
        assertEquals(1, hidden5)
        assertEquals(2, phone5Folded.size)
        assertTrue(phone5Folded.all { it.mode == CollabCardLayoutMode.COMPACT && it.items.size == 2 })

        val (phone5All, hidden5All) = computeCollabRows(sampleSubagents(5), maxWidthDp = 360f, fontScale = 1.0f, showAll = true)
        assertEquals(0, hidden5All)
        assertEquals(3, phone5All.size)
        assertEquals(CollabCardLayoutMode.WIDE, phone5All[2].mode)

        // Accessibility fallback: fontScale >= 1.3f stacks as single-item WIDE rows
        val (a11yRows, a11yHidden) = computeCollabRows(sampleSubagents(3), maxWidthDp = 412f, fontScale = 1.3f, showAll = false)
        assertEquals(0, a11yHidden)
        assertEquals(3, a11yRows.size)
        assertTrue(a11yRows.all { it.mode == CollabCardLayoutMode.WIDE && it.items.size == 1 })

        // Narrow fallback: width < 300dp stacks as single-item WIDE rows
        val (narrowRows, _) = computeCollabRows(sampleSubagents(2), maxWidthDp = 280f, fontScale = 1.0f, showAll = false)
        assertEquals(2, narrowRows.size)
        assertTrue(narrowRows.all { it.mode == CollabCardLayoutMode.WIDE && it.items.size == 1 })

        // Tablet (>= 600dp): 3-column COMPACT chunks, trailing single WIDE, initial cap 6
        val (tab3, tabHidden3) = computeCollabRows(sampleSubagents(3), maxWidthDp = 720f, fontScale = 1.0f, showAll = false)
        assertEquals(0, tabHidden3)
        assertEquals(1, tab3.size)
        assertEquals(CollabCardLayoutMode.COMPACT, tab3[0].mode)
        assertEquals(3, tab3[0].items.size)

        val (tab7, tabHidden7) = computeCollabRows(sampleSubagents(7), maxWidthDp = 720f, fontScale = 1.0f, showAll = false)
        assertEquals(1, tabHidden7)
        assertEquals(2, tab7.size)
        assertTrue(tab7.all { it.mode == CollabCardLayoutMode.COMPACT && it.items.size == 3 })

        val (tab7All, tabHidden7All) = computeCollabRows(sampleSubagents(7), maxWidthDp = 720f, fontScale = 1.0f, showAll = true)
        assertEquals(0, tabHidden7All)
        assertEquals(3, tab7All.size)
        assertEquals(CollabCardLayoutMode.WIDE, tab7All[2].mode)
    }

    @Test
    fun `colleague live presence naming meta priority transcript and inline toggle contract`() {
        val dispatchedItem = ActivityItem(
            id = "sa-async",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            name = "invoke_subagent",
            title = "Run invoke_subagent",
            status = "done",
            active = false,
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                displayName = "",
                nameSource = "description",
                monogram = "R",
                ordinal = 2,
                toneIndex = 1,
                typeCode = "research",
                modelCode = "same",
                workspaceCode = "branch",
                phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                summary = "Trace ACP event pipeline",
            ),
        )
        assertTrue("Dispatched colleague must animate live while parent turn is active", isCollabLive(dispatchedItem, turnActive = true))
        assertFalse("Dispatched colleague must settle calmly once parent turn completes", isCollabLive(dispatchedItem, turnActive = false))

        val reportedItem = dispatchedItem.copy(
            collab = dispatchedItem.collab!!.copy(phase = ProtocolConstants.COLLAB_PHASE_REPORTED),
        )
        assertFalse("Reported colleague is never live", isCollabLive(reportedItem, turnActive = true))

        val failedItem = dispatchedItem.copy(
            collab = dispatchedItem.collab!!.copy(phase = ProtocolConstants.COLLAB_PHASE_FAILED),
        )
        assertFalse("Failed colleague is never live", isCollabLive(failedItem, turnActive = true))

        // DisplayName never leaks raw tool names ("Run invoke_subagent" / "invoke_subagent")
        val researchNameZh = resolveCollabDisplayName(dispatchedItem, "zh-CN", fallbackOrdinal = 2)
        assertEquals("只读调研", researchNameZh)
        assertFalse(researchNameZh.contains("invoke_subagent", ignoreCase = true))

        val unnamedGeneralist = ActivityItem(
            id = "sa-unnamed",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            name = "invoke_subagent",
            title = "Run invoke_subagent",
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                displayName = "",
                nameSource = "ordinal",
                ordinal = 3,
                typeCode = "generalist",
            ),
        )
        assertEquals("协作者 3", resolveCollabDisplayName(unnamedGeneralist, "zh-CN", fallbackOrdinal = 3))
        assertEquals("Colleague 3", resolveCollabDisplayName(unnamedGeneralist, "en-US", fallbackOrdinal = 3))

        // Meta tag priority: isolated workspace -> specialized type -> model -> baseline defaults
        val metaZh = resolveCollabMetaTags(dispatchedItem.collab, "zh-CN")
        assertEquals(listOf("独立分支", "只读调研", "同款模型"), metaZh)
        assertEquals("Trace ACP event pipeline", resolveCollabSummary(dispatchedItem, researchNameZh))
        assertEquals("15.2 KB", formatCollabByteSize(15_565))

        // Human transcript contains Lead assignment, follow-up, and handoff prose (zero raw JSON)
        val fullCollabItem = ActivityItem(
            id = "sa-ledger",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            name = "invoke_subagent",
            title = "Mobile UI Engineer",
            inputText = """{"Role":"Mobile UI Engineer","TypeName":"self","Prompt":"Implement side-by-side cards"}""",
            status = "done",
            active = false,
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                displayName = "Mobile UI Engineer",
                nameSource = "role",
                monogram = "MU",
                ordinal = 1,
                toneIndex = 0,
                summary = "Implement side-by-side cards",
                brief = "Implement side-by-side cards.",
                briefSections = listOf(
                    CollabBriefSection(kind = "task", heading = "Task", body = "Implement side-by-side cards."),
                    CollabBriefSection(kind = "deliverable", heading = "Deliverable", body = "Unit tests passing."),
                ),
                subTasks = listOf(CollabSubTask(name = "Layout", agent = "self", task = "Build 2-column row")),
                typeCode = "generalist",
                modelCode = "pro",
                workspaceCode = "branch",
                phase = ProtocolConstants.COLLAB_PHASE_REPORTED,
                updates = listOf(CollabUpdate(text = "Running Gradle tests...")),
                handoff = "Implemented pair-row cards and Collaboration Ledger.",
                followUps = listOf(CollabFollowUp(itemId = "fu-1", text = "Verify fontScale 1.3 fallback.")),
            ),
        )
        val transcriptEn = formatCollabHumanTranscript(fullCollabItem, "en-US", turnActive = false, fallbackOrdinal = 1)
        assertTrue(transcriptEn.contains("Lead assigned to Mobile UI Engineer"))
        assertTrue(transcriptEn.contains("Implement side-by-side cards."))
        assertTrue(transcriptEn.contains("Lead follow-up"))
        assertTrue(transcriptEn.contains("Verify fontScale 1.3 fallback."))
        assertTrue(transcriptEn.contains("Mobile UI Engineer handoff"))
        assertTrue(transcriptEn.contains("Implemented pair-row cards and Collaboration Ledger."))
        assertFalse("Transcript must not leak raw JSON keys", transcriptEn.contains("\"TypeName\""))

        // Row-level mutual exclusion via onToggleItem
        val rowItems = listOf(dispatchedItem, fullCollabItem)
        val expanded = mutableMapOf<String, Boolean>()
        val toggle: (String) -> Unit = { id -> expanded[id] = !(expanded[id] ?: false) }

        toggleCollabRowSelection(rowItems, expanded, "sa-async", toggle)
        assertEquals(true, expanded["sa-async"])
        assertFalse(expanded["sa-ledger"] == true)

        toggleCollabRowSelection(rowItems, expanded, "sa-ledger", toggle)
        assertFalse("Opening sibling card must close previously open card in the same row", expanded["sa-async"] == true)
        assertEquals(true, expanded["sa-ledger"])

        toggleCollabRowSelection(rowItems, expanded, "sa-ledger", toggle)
        assertFalse("Tapping the open card again must close it", expanded["sa-ledger"] == true)

        // Source contracts: SubagentCollabCards + ActivitySummaryCard toggle via onToggleItem,
        // NEVER invoke onInspectActiveItem, NEVER use robot emoji or legacy extractSubagentSubtitle.
        val collabSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SubagentCollabCards.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "SubagentCollabCards.kt must toggle via onToggleItem",
            collabSrc.contains("onToggleItem(tappedId)") && collabSrc.contains("onToggleItem = onToggleItem"),
        )
        assertFalse(
            "SubagentCollabCards.kt must never call onInspectActiveItem",
            collabSrc.contains("onInspectActiveItem"),
        )
        assertFalse(
            "SubagentCollabCards.kt must never render robot emoji",
            collabSrc.contains("🤖"),
        )

        val cardSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/ActivitySummaryCard.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "ActivitySummaryCard.kt must delegate folded subagents to SubagentCollabSection",
            cardSrc.contains("SubagentCollabSection("),
        )
        assertFalse(
            "ActivitySummaryCard.kt must remove legacy extractSubagentSubtitle JSON parser",
            cardSrc.contains("fun extractSubagentSubtitle"),
        )
        assertFalse(
            "ActivitySummaryCard.kt must never call onInspectActiveItem for subagents",
            cardSrc.contains("onInspectActiveItem("),
        )
    }

    @Test
    fun `inline active preview and compact zero-jitter folded summary card parity`() {
        // 1. Empty / idle summaries yield no inline preview.
        assertEquals("", ActivitySummaryFallback.inlineActiveActivityPreview(ActivitySummary()))
        assertEquals(
            "",
            ActivitySummaryFallback.inlineActiveActivityPreview(
                ActivitySummary(
                    totalCount = 1,
                    items = listOf(
                        ActivityItem(
                            id = "done-1",
                            category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                            command = "go test ./...",
                            status = "done",
                            active = false,
                        ),
                    ),
                ),
            ),
        )

        // 2. Picks latest active non-subagent, non-linked-followup item, collapses multiline whitespace,
        //    and follows Command -> Title -> Name -> Kind priority.
        val mixed = ActivitySummary(
            totalCount = 4,
            activeCount = 3,
            items = listOf(
                ActivityItem(
                    id = "tc-old",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    title = "read_file timeline.go",
                    status = "running",
                    active = true,
                ),
                ActivityItem(
                    id = "tc-cmd",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                    command = "go test\n\t./apps/desktop/...",
                    title = "Run command",
                    status = "running",
                    active = true,
                ),
                ActivityItem(
                    id = "tc-fu",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    name = "send_message",
                    title = "Follow up",
                    status = "running",
                    active = true,
                    collab = SubagentCollab(
                        kind = ProtocolConstants.COLLAB_KIND_FOLLOWUP,
                        linkedItemId = "tc-sub",
                    ),
                ),
                ActivityItem(
                    id = "tc-sub",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                    title = "Code Auditor",
                    status = "running",
                    active = true,
                ),
            ),
        )
        assertEquals(
            "go test ./apps/desktop/...",
            ActivitySummaryFallback.inlineActiveActivityPreview(mixed),
        )

        // 3. Fallback chain: title -> name -> kind, and subagent-only -> empty.
        assertEquals(
            "read_file main.go",
            ActivitySummaryFallback.inlineActiveActivityPreview(
                ActivitySummary(
                    activeCount = 1,
                    items = listOf(
                        ActivityItem(
                            id = "tc-title",
                            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                            title = "read_file  main.go",
                            name = "read_file",
                            kind = "read",
                            active = true,
                        ),
                    ),
                ),
            ),
        )
        assertEquals(
            "grep_search",
            ActivitySummaryFallback.inlineActiveActivityPreview(
                ActivitySummary(
                    activeCount = 1,
                    items = listOf(
                        ActivityItem(
                            id = "tc-name",
                            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                            name = "grep_search",
                            kind = "search",
                            active = true,
                        ),
                    ),
                ),
            ),
        )
        assertEquals(
            "search",
            ActivitySummaryFallback.inlineActiveActivityPreview(
                ActivitySummary(
                    activeCount = 1,
                    items = listOf(
                        ActivityItem(
                            id = "tc-kind",
                            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                            kind = "search",
                            active = true,
                        ),
                    ),
                ),
            ),
        )
        assertEquals(
            "",
            ActivitySummaryFallback.inlineActiveActivityPreview(
                ActivitySummary(
                    activeCount = 1,
                    items = listOf(
                        ActivityItem(
                            id = "tc-sub-only",
                            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                            title = "Researcher",
                            active = true,
                        ),
                    ),
                ),
            ),
        )

        // 4. Source contract: folded summary trigger renders live progress inline as a
        //    borderless inline TextButton (no outer bordered card box) and exposes bottom
        //    quick-collapse footers across all expandable cards.
        val cardSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/ActivitySummaryCard.kt",
        ).readText(Charsets.UTF_8)
        assertFalse(
            "ActivitySummaryCard.kt must not mount standalone folded ActiveActivityCompactRow rows",
            cardSrc.contains("ActiveActivityCompactRow"),
        )
        assertTrue(
            "ActivitySummaryCard.kt must wire shared inlineActiveActivityPreview into folded header",
            cardSrc.contains("ActivitySummaryFallback.inlineActiveActivityPreview(summary)"),
        )
        assertFalse(
            "ActivitySummaryCard.kt summary toggle must be borderless (no BorderStroke card frame)",
            cardSrc.contains("BorderStroke("),
        )
        assertTrue(
            "ActivitySummaryCard.kt must preserve inline active/failed badge and bottom collapse footer",
            cardSrc.contains("ActivitySummaryCompactBadge") &&
                cardSrc.contains("SkeinExpandedCollapseFooter(onCollapse = onToggleExpanded)") &&
                cardSrc.contains("SkeinExpandedCollapseFooter(onCollapse = onCollapse)"),
        )

        val expandedCardSources = listOf(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SubagentCollabCards.kt",
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt",
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/PeerCard.kt",
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/review/DiffReviewPane.kt",
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/TelescopingTrays.kt",
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/SettingsHarnessesSection.kt",
        )
        expandedCardSources.forEach { relPath ->
            val src = locateRepoFile(relPath).readText(Charsets.UTF_8)
            assertTrue(
                "$relPath must expose SkeinExpandedCollapseFooter at the bottom of expanded cards",
                src.contains("SkeinExpandedCollapseFooter("),
            )
        }
    }

    @Test
    fun `wave 2 access kind classification, fast duration suppression, and approval decision propagation`() {
        // 1. Access kind classification matches Go Layer 1 rules
        assertEquals(
            ProtocolConstants.ACTIVITY_ACCESS_SUBAGENT,
            ActivitySummaryFallback.classifyActivityAccessKind("", "agent", ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT),
        )
        assertEquals(
            ProtocolConstants.ACTIVITY_ACCESS_EXECUTE,
            ActivitySummaryFallback.classifyActivityAccessKind("execute", "bash", ProtocolConstants.ACTIVITY_CATEGORY_COMMAND),
        )
        assertEquals(
            ProtocolConstants.ACTIVITY_ACCESS_WRITE,
            ActivitySummaryFallback.classifyActivityAccessKind("edit", "apply_patch", ProtocolConstants.ACTIVITY_CATEGORY_EDIT),
        )
        assertEquals(
            ProtocolConstants.ACTIVITY_ACCESS_WRITE,
            ActivitySummaryFallback.classifyActivityAccessKind("", "write_file", ProtocolConstants.ACTIVITY_CATEGORY_TOOL),
        )
        assertEquals(
            ProtocolConstants.ACTIVITY_ACCESS_READ,
            ActivitySummaryFallback.classifyActivityAccessKind("read", "read_file", ProtocolConstants.ACTIVITY_CATEGORY_TOOL),
        )
        assertEquals(
            ProtocolConstants.ACTIVITY_ACCESS_READ,
            ActivitySummaryFallback.classifyActivityAccessKind("", "grep_search", ProtocolConstants.ACTIVITY_CATEGORY_TOOL),
        )

        // 2. Fast duration (<1s) suppression on collapsed settled rows; revealed for >=1s
        assertFalse(ActivitySummaryFallback.isFastActivityDuration(0L))
        assertTrue(ActivitySummaryFallback.isFastActivityDuration(1L))
        assertTrue(ActivitySummaryFallback.isFastActivityDuration(999L))
        assertFalse(ActivitySummaryFallback.isFastActivityDuration(1_000L))

        assertFalse(shouldShowCollapsedActivityDuration(0L))
        assertFalse(shouldShowCollapsedActivityDuration(240L))
        assertFalse(shouldShowCollapsedActivityDuration(999L))
        assertTrue(shouldShowCollapsedActivityDuration(1_000L))
        assertTrue(shouldShowCollapsedActivityDuration(1_450L))

        // 3. ToolCallState approvalDecision & accessKind propagate through fallback summarization and JSON
        val raw = """
            {
              "session_id": "sess-wave2-act",
              "tool_calls": [
                {
                  "tool_call_id": "tc-exec",
                  "seq": 1,
                  "turn_id": "t1",
                  "name": "bash",
                  "kind": "execute",
                  "input": {"command": "go test ./..."},
                  "status": "done",
                  "approval_decision": "allowed_once",
                  "timestamp": "2026-12-20T10:00:00Z",
                  "updated_at": "2026-12-20T10:00:02Z"
                },
                {
                  "tool_call_id": "tc-edit",
                  "seq": 2,
                  "turn_id": "t1",
                  "name": "edit_file",
                  "kind": "edit",
                  "status": "done",
                  "approval_decision": "allowed_session"
                },
                {
                  "tool_call_id": "tc-denied",
                  "seq": 3,
                  "turn_id": "t1",
                  "name": "bash",
                  "kind": "execute",
                  "status": "error",
                  "approval_decision": "denied"
                }
              ],
              "work_log": [
                {
                  "entry_id": "tc-exec",
                  "turn_id": "t1",
                  "kind": "command",
                  "title": "go test ./...",
                  "status": "done"
                }
              ]
            }
        """.trimIndent()
        val decoded = ProtocolJson.decodeFromString<SessionTimeline>(raw)
        val summary = decoded.resolvedActivitySummary()
        val execItem = summary.items.first { it.id == "tc-exec" }
        val editItem = summary.items.first { it.id == "tc-edit" }
        val deniedItem = summary.items.first { it.id == "tc-denied" }

        assertEquals(ProtocolConstants.ACTIVITY_ACCESS_EXECUTE, execItem.accessKind)
        assertEquals(ProtocolConstants.APPROVAL_DECISION_ALLOWED_ONCE, execItem.approvalDecision)
        assertEquals(ProtocolConstants.ACTIVITY_ACCESS_WRITE, editItem.accessKind)
        assertEquals(ProtocolConstants.APPROVAL_DECISION_ALLOWED_SESSION, editItem.approvalDecision)
        assertEquals(ProtocolConstants.ACTIVITY_ACCESS_EXECUTE, deniedItem.accessKind)
        assertEquals(ProtocolConstants.APPROVAL_DECISION_DENIED, deniedItem.approvalDecision)
    }

    @Test
    fun `resolveForTurn and resolveForTurnIndexed recover unkeyed stripped toolCalls and linked follow-ups from canonical summary identically`() {
        val turn1Cmd = ActivityItem(
            id = "tc-t1-cmd",
            turnId = "turn-1",
            seq = 2L,
            category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
            kind = "command",
            name = "bash",
            title = "go test ./...",
            command = "go test ./...",
            output = "ok",
            status = "done",
        )
        val unkeyedSubagent = ActivityItem(
            id = "tc-unkeyed-sa",
            turnId = "",
            seq = 6L,
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            kind = "subagent",
            name = "invoke_subagent",
            title = "Unkeyed Specialist",
            status = "done",
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                role = "Unkeyed Specialist",
                displayName = "Unkeyed Specialist",
                phase = ProtocolConstants.COLLAB_PHASE_DISPATCHED,
                brief = "Inspect unkeyed tool call path",
                followUps = listOf(CollabFollowUp(itemId = "tc-unkeyed-fu", text = "Also check mobile")),
            ),
        )
        val linkedFollowUp = ActivityItem(
            id = "tc-unkeyed-fu",
            turnId = "",
            seq = 7L,
            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
            kind = "tool",
            name = "send_message",
            title = "Also check mobile",
            status = "done",
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_FOLLOWUP,
                linkedItemId = "tc-unkeyed-sa",
                brief = "Also check mobile",
            ),
        )
        val turn2Extra = ActivityItem(
            id = "tc-t2-extra",
            turnId = "turn-2",
            seq = 8L,
            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
            kind = "read",
            name = "read_file",
            title = "read_file",
            status = "done",
        )

        val canonicalSummary = ActivitySummaryFallback.fromItems(
            listOf(turn1Cmd, unkeyedSubagent, linkedFollowUp, turn2Extra),
        )
        val itemsByTurn = ActivitySummaryFallback.groupItemsByTurn(canonicalSummary)

        // Stripped unkeyed ToolCallState (CompactSnapshotForMobile cleared input=null, output="").
        val strippedUnkeyedTool = ToolCallState(
            toolCallId = "tc-unkeyed-sa",
            seq = 6L,
            turnId = "",
            name = "invoke_subagent",
            kind = "subagent",
            input = null,
            output = "",
            status = "done",
        )

        // 1. Blank turnId (unkeyedTools synthetic block) in a multi-turn session (isSoleActivityTurn = false).
        val expectedUnkeyed = ActivitySummaryFallback.resolveForTurn(
            canonicalTimelineSummary = canonicalSummary,
            turnId = "",
            turnToolCalls = listOf(strippedUnkeyedTool),
            turnWorkLogs = emptyList(),
            isSoleActivityTurn = false,
        )
        val actualUnkeyed = ActivitySummaryFallback.resolveForTurnIndexed(
            turnId = "",
            itemsByTurn = itemsByTurn,
            turnToolCalls = listOf(strippedUnkeyedTool),
            turnWorkLogs = emptyList(),
            canonicalTimelineSummary = canonicalSummary,
            isSoleActivityTurn = false,
        )
        assertEquals(expectedUnkeyed, actualUnkeyed)
        assertEquals(listOf("tc-unkeyed-sa", "tc-unkeyed-fu"), actualUnkeyed.items.map { it.id })
        assertEquals(1, actualUnkeyed.subagentCount)
        assertEquals(1, actualUnkeyed.totalCount)
        assertEquals("Unkeyed Specialist", actualUnkeyed.items.first().collab?.displayName)
        assertEquals(ProtocolConstants.COLLAB_PHASE_DISPATCHED, actualUnkeyed.items.first().collab?.phase)

        // 2. Keyed turn ("turn-2") whose raw tool matches a canonical item whose item.turnId was blank:
        //    both resolveForTurn and resolveForTurnIndexed recover the blank-turnId item AND keep turn-2 items.
        val strippedKeyedTool = strippedUnkeyedTool.copy(turnId = "turn-2")
        val expectedKeyed = ActivitySummaryFallback.resolveForTurn(
            canonicalTimelineSummary = canonicalSummary,
            turnId = "turn-2",
            turnToolCalls = listOf(strippedKeyedTool),
            turnWorkLogs = emptyList(),
            isSoleActivityTurn = false,
        )
        val actualKeyed = ActivitySummaryFallback.resolveForTurnIndexed(
            turnId = "turn-2",
            itemsByTurn = itemsByTurn,
            turnToolCalls = listOf(strippedKeyedTool),
            turnWorkLogs = emptyList(),
            canonicalTimelineSummary = canonicalSummary,
            isSoleActivityTurn = false,
        )
        assertEquals(expectedKeyed, actualKeyed)
        assertEquals(listOf("tc-unkeyed-sa", "tc-unkeyed-fu", "tc-t2-extra"), actualKeyed.items.map { it.id })
        assertEquals("Unkeyed Specialist", actualKeyed.items.first().collab?.displayName)

        // 3. End-to-end buildInterleavedTimelineItems preserves unkeyed stripped subagent metadata.
        val timeline = SessionTimeline(
            sessionId = "sess-unkeyed-compact",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "Run tests"),
                TimelineMessage(id = "a1", seq = 3L, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Passed"),
                TimelineMessage(id = "u2", seq = 5L, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Delegate"),
            ),
            toolCalls = listOf(
                ToolCallState(toolCallId = "tc-t1-cmd", seq = 2L, turnId = "turn-1", name = "bash", kind = "execute", input = null, output = "", status = "done"),
                strippedUnkeyedTool,
            ),
            activitySummary = canonicalSummary,
        )
        val blocks = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_AGY,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        val subagentBlock = blocks.firstOrNull { blk -> blk.activitySummary.subagentCount > 0 }
        assertNotNull("Expected subagent block in timeline", subagentBlock)
        val renderedSubagent = subagentBlock!!.activitySummary.subagentItems().single()
        assertEquals("Unkeyed Specialist", renderedSubagent.collab?.displayName)
        assertEquals(ProtocolConstants.COLLAB_PHASE_DISPATCHED, renderedSubagent.collab?.phase)
    }

    @Test
    fun resolveCanonicalItemsByRawIds_blocksCrossTurnFollowUpLeakAndAllowsTurnMatchedBlankWorkLog() {
        val canonicalSummary = ActivitySummaryFallback.fromItems(
            listOf(
                ActivityItem(
                    id = "sa-unkeyed-t1",
                    seq = 2L,
                    turnId = "",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                    title = "Turn 1 Specialist",
                    status = "done",
                    collab = SubagentCollab(
                        kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                        role = "Specialist",
                        displayName = "Turn 1 Specialist",
                        phase = ProtocolConstants.COLLAB_PHASE_REPORTED,
                    ),
                ),
                ActivityItem(
                    id = "wl-t1-0",
                    seq = 3L,
                    turnId = "turn-1",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    title = "Legacy worklog note",
                    status = "done",
                ),
                ActivityItem(
                    id = "fu-t2",
                    seq = 12L,
                    turnId = "turn-2",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                    title = "Follow-up from Turn 2",
                    status = "done",
                    collab = SubagentCollab(
                        kind = ProtocolConstants.COLLAB_KIND_FOLLOWUP,
                        displayName = "Turn 1 Specialist",
                        linkedItemId = "sa-unkeyed-t1",
                        phase = ProtocolConstants.COLLAB_PHASE_REPORTED,
                    ),
                ),
            ),
        )
        val itemsByTurn = ActivitySummaryFallback.groupItemsByTurn(canonicalSummary)
        val strippedTool = ToolCallState(
            toolCallId = "sa-unkeyed-t1",
            seq = 2L,
            turnId = "turn-1",
            name = "invoke_subagent",
            kind = "subagent",
            input = null,
            output = "",
            status = "done",
        )
        val blankIdTurn1WorkLog = WorkLogPayload(
            entryId = "",
            seq = 3L,
            turnId = "turn-1",
            kind = "tool",
            title = "Legacy worklog note",
            status = "done",
        )

        val expected = ActivitySummaryFallback.resolveForTurn(
            canonicalTimelineSummary = canonicalSummary,
            turnId = "turn-1",
            turnToolCalls = listOf(strippedTool),
            turnWorkLogs = listOf(blankIdTurn1WorkLog),
            isSoleActivityTurn = false,
            restrictToRawIds = false,
        )
        val actual = ActivitySummaryFallback.resolveForTurnIndexed(
            turnId = "turn-1",
            itemsByTurn = itemsByTurn,
            turnToolCalls = listOf(strippedTool),
            turnWorkLogs = listOf(blankIdTurn1WorkLog),
            canonicalTimelineSummary = canonicalSummary,
            isSoleActivityTurn = false,
            restrictToRawIds = false,
        )
        assertEquals(expected, actual)
        assertEquals(listOf("sa-unkeyed-t1", "wl-t1-0"), actual.items.map { it.id })
        assertEquals("Turn 1 Specialist", actual.items.first().collab?.displayName)
        assertTrue("Cross-turn follow-up from turn-2 must not leak into turn-1", actual.items.none { it.id == "fu-t2" })
    }
}
