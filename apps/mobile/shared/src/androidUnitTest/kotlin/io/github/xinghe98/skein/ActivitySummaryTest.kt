package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.FileLocation
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.ui.components.ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS
import io.github.xinghe98.skein.ui.components.LIVE_ACTIVITY_CLOCK_SKEW_TOLERANCE_MS
import io.github.xinghe98.skein.ui.components.LIVE_ACTIVITY_DWELL_MS
import io.github.xinghe98.skein.ui.components.buildActivityDetailFileLines
import io.github.xinghe98.skein.ui.components.buildActivityDetailPreview
import io.github.xinghe98.skein.ui.components.buildActivityItemCopyText
import io.github.xinghe98.skein.ui.components.extractSubagentSubtitle
import io.github.xinghe98.skein.ui.components.filterVisibleLiveActivityItems
import io.github.xinghe98.skein.ui.components.formatActivityDuration
import io.github.xinghe98.skein.ui.components.formatActivitySummaryText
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
    fun `subagent subtitle extraction and inline toggle contract keep tool drawer folded`() {
        val withRoleJson = ActivityItem(
            id = "sa-1",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            title = "Run invoke_subagent",
            inputText = """{"Role":"Mobile UI Auditor","Prompt":"Check touch targets"}""",
        )
        assertEquals("Mobile UI Auditor", extractSubagentSubtitle(withRoleJson))

        val withSummary = ActivityItem(
            id = "sa-2",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            title = "Run invoke_subagent",
            summary = "Verifying parity gates\nsecond line",
            inputText = """{"Role":"Ignored when summary exists"}""",
        )
        assertEquals("Verifying parity gates", extractSubagentSubtitle(withSummary))

        val duplicateTitle = ActivityItem(
            id = "sa-3",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            title = "Mobile UI Auditor",
            summary = "Mobile UI Auditor",
            inputText = """{"Role":"Mobile UI Auditor","Prompt":"Inspect diff view"}""",
        )
        assertEquals("Inspect diff view", extractSubagentSubtitle(duplicateTitle))

        val cardSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/ActivitySummaryCard.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "SubagentActivityCard must toggle its own item via onToggleItem",
            cardSrc.contains("onToggle = { onToggleItem(sa.id) }"),
        )
        assertFalse(
            "SubagentActivityCard must not call onInspectActiveItem (which expands the tool-use drawer)",
            cardSrc.contains("onInspectActiveItem(sa.id)"),
        )
    }
}
