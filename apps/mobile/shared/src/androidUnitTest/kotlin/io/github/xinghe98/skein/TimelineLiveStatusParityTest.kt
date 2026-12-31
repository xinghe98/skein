package io.github.xinghe98.skein

import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.QuestionPrompt
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineLivePhase
import io.github.xinghe98.skein.protocol.TimelineLiveStatus
import io.github.xinghe98.skein.protocol.TimelineLiveStatusFallback
import io.github.xinghe98.skein.protocol.TimelineLiveStatusInput
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnMetrics
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.formatTimelineLiveStatusDetail
import io.github.xinghe98.skein.ui.components.timelineLiveStatusLabelKey
import io.github.xinghe98.skein.ui.components.timelineLiveStatusTint
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.computeTimelineAutoScrollSignature
import io.github.xinghe98.skein.ui.screens.timelineDisplayItemContentType
import io.github.xinghe98.skein.ui.theme.contrastRatio
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TimelineLiveStatusParityTest {

    private fun countCodePoints(text: String): Int {
        var count = 0
        var i = 0
        while (i < text.length) {
            val step = if (text[i].isHighSurrogate() && i + 1 < text.length && text[i + 1].isLowSurrogate()) 2 else 1
            i += step
            count++
        }
        return count
    }

    @Test
    fun `resolve matches Go Layer 1 priority and all 11 phases 1 to 1`() {
        data class Case(
            val name: String,
            val input: TimelineLiveStatusInput,
            val wantActive: Boolean,
            val wantPhase: TimelineLivePhase = TimelineLivePhase.NONE,
            val wantDetail: String = "",
            val wantCount: Int = 0,
        )

        val cases = listOf(
            Case(
                name = "idle completed session hides bottom status",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_IDLE,
                    isRunning = false,
                ),
                wantActive = false,
            ),
            Case(
                name = "archived session stays hidden even if running flag set",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    archived = true,
                    isRunning = true,
                ),
                wantActive = false,
            ),
            Case(
                name = "error session hides live status",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_ERROR,
                    isRunning = true,
                ),
                wantActive = false,
            ),
            Case(
                name = "stopped session hides live status",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_STOPPED,
                    isRunning = true,
                ),
                wantActive = false,
            ),
            Case(
                name = "starting draft session takes precedence",
                input = TimelineLiveStatusInput(isStartingSession = true),
                wantActive = true,
                wantPhase = TimelineLivePhase.STARTING,
            ),
            Case(
                name = "waiting approval beats running activity and streaming",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_WAITING_APPROVAL,
                    isRunning = false,
                    hasPendingApproval = true,
                    hasActiveActivity = true,
                    hasStreamingContent = true,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.WAITING_APPROVAL,
            ),
            Case(
                name = "waiting question uses dedicated question phase",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_WAITING_APPROVAL,
                    hasPendingApproval = true,
                    isQuestionApproval = true,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.WAITING_QUESTION,
            ),
            Case(
                name = "active command takes precedence over thinking and streaming",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasActiveThought = true,
                    hasStreamingContent = true,
                    hasActiveActivity = true,
                    activeActivityCategory = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                    activeActivityName = "run_command",
                    activeActivityTitle = "go test ./internal/client/...",
                    activeActivityCount = 2,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.RUNNING_COMMAND,
                wantDetail = "go test ./internal/client/...",
                wantCount = 2,
            ),
            Case(
                name = "active file edit maps to editing_files",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasActiveActivity = true,
                    activeActivityCategory = ProtocolConstants.ACTIVITY_CATEGORY_EDIT,
                    activeActivityName = "edit_file",
                    activeActivityTitle = "TurnMetricsBadge.kt",
                    activeActivityCount = 1,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.EDITING_FILES,
                wantDetail = "TurnMetricsBadge.kt",
                wantCount = 1,
            ),
            Case(
                name = "active scan tool maps to searching",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasActiveActivity = true,
                    activeActivityCategory = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    activeActivityKind = "grep",
                    activeActivityName = "grep_search",
                    activeActivityTitle = "Search TurnMetricsFooter",
                    activeActivityCount = 1,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.SEARCHING,
                wantDetail = "Search TurnMetricsFooter",
                wantCount = 1,
            ),
            Case(
                name = "active subagent maps to running_subagent",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasActiveActivity = true,
                    activeActivityCategory = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                    activeActivityName = "invoke_subagent",
                    activeActivityTitle = "Desktop UI implementer",
                    activeActivityCount = 1,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.RUNNING_SUBAGENT,
                wantDetail = "Desktop UI implementer",
                wantCount = 1,
            ),
            Case(
                name = "active generic tool maps to running_tool",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasActiveActivity = true,
                    activeActivityCategory = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    activeActivityName = "mcp_build_artifact",
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.RUNNING_TOOL,
                wantDetail = "mcp_build_artifact",
                wantCount = 1,
            ),
            Case(
                name = "active tool fallback classifies when activity list has not synced yet",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    activeToolFallback = "bash",
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.RUNNING_COMMAND,
                wantDetail = "bash",
                wantCount = 1,
            ),
            Case(
                name = "thinking without streaming content reports thinking",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasActiveThought = true,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.THINKING,
            ),
            Case(
                name = "streaming reply content without active thought reports streaming",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasStreamingContent = true,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.STREAMING,
            ),
            Case(
                name = "streaming reply with stale uncompleted thought favors streaming when message seq is newer",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasActiveThought = true,
                    hasStreamingContent = true,
                    latestThoughtSeq = 12L,
                    latestMessageSeq = 18L,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.STREAMING,
            ),
            Case(
                name = "new thought started after partial message favors thinking when thought seq is newer",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                    hasActiveThought = true,
                    hasStreamingContent = true,
                    latestThoughtSeq = 22L,
                    latestMessageSeq = 18L,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.THINKING,
            ),
            Case(
                name = "running session with empty gap between steps reports working fallback",
                input = TimelineLiveStatusInput(
                    sessionStatus = ProtocolConstants.SESSION_RUNNING,
                    isRunning = true,
                ),
                wantActive = true,
                wantPhase = TimelineLivePhase.WORKING,
            ),
        )

        for (tc in cases) {
            val got = TimelineLiveStatusFallback.resolve(tc.input)
            assertEquals("${tc.name}: active", tc.wantActive, got.active)
            assertEquals("${tc.name}: phase", tc.wantPhase, got.phase)
            if (tc.wantDetail.isNotEmpty()) {
                assertEquals("${tc.name}: detail", tc.wantDetail, got.detail)
            }
            if (tc.wantCount > 0) {
                assertEquals("${tc.name}: activeCount", tc.wantCount, got.activeCount)
            }
        }
    }

    @Test
    fun `resolveFromTimeline covers empty running, approvals, activities, thinking, streaming, and terminal sessions`() {
        val runningSession = Session(
            id = "sess-live-1",
            harness = ProtocolConstants.HARNESS_OMP,
            status = ProtocolConstants.SESSION_RUNNING,
        )

        // 1. Empty running session -> WORKING
        val emptyRunning = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession,
            timeline = SessionTimeline(sessionId = runningSession.id),
            items = emptyList(),
        )
        assertTrue(emptyRunning.active)
        assertEquals(TimelineLivePhase.WORKING, emptyRunning.phase)

        // 2. Starting session -> STARTING even without session object
        val starting = TimelineLiveStatusFallback.resolveFromTimeline(
            session = null,
            timeline = null,
            isStartingSession = true,
        )
        assertTrue(starting.active)
        assertEquals(TimelineLivePhase.STARTING, starting.phase)

        // 3. Pending command approval -> WAITING_APPROVAL
        val cmdApproval = ApprovalRequest(
            approvalId = "appr-1",
            sessionId = runningSession.id,
            kind = ProtocolConstants.APPROVAL_COMMAND,
            command = "rm -rf build/",
        )
        val waitingAppr = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession.copy(status = ProtocolConstants.SESSION_WAITING_APPROVAL),
            timeline = SessionTimeline(sessionId = runningSession.id),
            pendingApproval = cmdApproval,
        )
        assertTrue(waitingAppr.active)
        assertEquals(TimelineLivePhase.WAITING_APPROVAL, waitingAppr.phase)

        // 4. Structured question approval (via kind or questions list) -> WAITING_QUESTION
        val questionApproval = ApprovalRequest(
            approvalId = "appr-q",
            sessionId = runningSession.id,
            kind = ProtocolConstants.APPROVAL_COMMAND,
            questions = listOf(QuestionPrompt(id = "q1", question = "Which target?")),
        )
        val waitingQuestion = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession.copy(status = ProtocolConstants.SESSION_WAITING_APPROVAL),
            timeline = SessionTimeline(sessionId = runningSession.id),
            pendingApproval = questionApproval,
        )
        assertTrue(waitingQuestion.active)
        assertEquals(TimelineLivePhase.WAITING_QUESTION, waitingQuestion.phase)

        // 5. Active command + active subagent: non-subagent command dominates with activeCount=2
        val tlMultiAct = SessionTimeline(
            sessionId = runningSession.id,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Run checks"),
                TimelineMessage(id = "a1", seq = 5L, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Streaming long reply...", streaming = true),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th1", seq = 2L, turnId = "t1", content = "Planning", completed = true),
            ),
            toolCalls = listOf(
                ToolCallState(toolCallId = "tc-cmd", seq = 3L, turnId = "t1", kind = "command", name = "bash", status = "running"),
                ToolCallState(toolCallId = "tc-sub", seq = 4L, turnId = "t1", kind = "subagent", name = "invoke_subagent", status = "running"),
            ),
            workLog = listOf(
                WorkLogPayload(entryId = "tc-cmd", turnId = "t1", kind = "command", title = "go test\n  ./...", status = "running"),
                WorkLogPayload(entryId = "tc-sub", turnId = "t1", kind = "subagent", title = "Audit worker", status = "running"),
            ),
        )
        val itemsMultiAct = buildInterleavedTimelineItems(
            timeline = tlMultiAct,
            sessionHarness = runningSession.harness,
            isSessionRunning = true,
        )
        val cmdStatus = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession,
            timeline = tlMultiAct,
            items = itemsMultiAct,
        )
        assertTrue(cmdStatus.active)
        assertEquals(TimelineLivePhase.RUNNING_COMMAND, cmdStatus.phase)
        assertEquals("go test ./...", cmdStatus.detail)
        assertEquals(2, cmdStatus.activeCount)
        assertEquals("· go test ./... (+1)", formatTimelineLiveStatusDetail(cmdStatus))
        assertEquals(
            cmdStatus,
            TimelineLiveStatusFallback.resolveFromSnapshot(runningSession, tlMultiAct),
        )

        // 6. Active edit / scan / subagent / generic tool via TimelineDisplayItem blocks
        fun blockStatusFor(item: ActivityItem): TimelineLiveStatus {
            val block = TimelineDisplayItem.AssistantTurnBlock(
                key = "asst-live",
                turnId = "t-act",
                harness = ProtocolConstants.HARNESS_OMP,
                message = null,
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                activitySummary = ActivitySummary(totalCount = 1, activeCount = 1, items = listOf(item)),
                isStreaming = true,
                isSyntheticPlaceholder = false,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
            )
            return TimelineLiveStatusFallback.resolveFromTimeline(
                session = runningSession,
                timeline = null,
                items = listOf(block),
            )
        }

        val editStatus = blockStatusFor(
            ActivityItem(
                id = "a-edit",
                category = ProtocolConstants.ACTIVITY_CATEGORY_EDIT,
                kind = "edit",
                name = "edit_file",
                title = "TurnMetricsBadge.kt",
                status = "running",
                active = true,
            ),
        )
        assertEquals(TimelineLivePhase.EDITING_FILES, editStatus.phase)
        assertEquals("TurnMetricsBadge.kt", editStatus.detail)

        val scanStatus = blockStatusFor(
            ActivityItem(
                id = "a-scan",
                category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                kind = "grep",
                name = "grep_search",
                title = "TimelineLiveStatusBar",
                status = "running",
                active = true,
            ),
        )
        assertEquals(TimelineLivePhase.SEARCHING, scanStatus.phase)
        assertEquals("TimelineLiveStatusBar", scanStatus.detail)

        val subagentStatus = blockStatusFor(
            ActivityItem(
                id = "a-sub",
                category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                kind = "subagent",
                name = "invoke_subagent",
                title = "Mobile KMP implementer",
                status = "running",
                active = true,
            ),
        )
        assertEquals(TimelineLivePhase.RUNNING_SUBAGENT, subagentStatus.phase)
        assertEquals("Mobile KMP implementer", subagentStatus.detail)

        val genericToolStatus = blockStatusFor(
            ActivityItem(
                id = "a-tool",
                category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                kind = "mcp",
                name = "mcp_build_artifact",
                title = "mcp_build_artifact",
                status = "running",
                active = true,
            ),
        )
        assertEquals(TimelineLivePhase.RUNNING_TOOL, genericToolStatus.phase)
        assertEquals("mcp_build_artifact", genericToolStatus.detail)

        // 7. Thinking only -> THINKING
        val tlThinking = SessionTimeline(
            sessionId = runningSession.id,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Analyze"),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th1", seq = 2L, turnId = "t1", content = "Reasoning...", completed = false),
            ),
        )
        val thinkingStatus = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession,
            timeline = tlThinking,
            items = buildInterleavedTimelineItems(tlThinking, runningSession.harness, isSessionRunning = true),
        )
        assertEquals(TimelineLivePhase.THINKING, thinkingStatus.phase)

        // 8. Long streaming reply with stale uncompleted thought -> STREAMING
        val tlStaleThoughtStreaming = SessionTimeline(
            sessionId = runningSession.id,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Explain"),
                TimelineMessage(
                    id = "a1",
                    seq = 18L,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Long streaming markdown reply paragraph...".repeat(40),
                    streaming = true,
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th1", seq = 12L, turnId = "t1", content = "Initial thought", completed = false),
            ),
        )
        val streamingStatus = TimelineLiveStatusFallback.resolveFromTimeline(
            session = runningSession,
            timeline = tlStaleThoughtStreaming,
            items = buildInterleavedTimelineItems(tlStaleThoughtStreaming, runningSession.harness, isSessionRunning = true),
        )
        assertTrue(streamingStatus.active)
        assertEquals(TimelineLivePhase.STREAMING, streamingStatus.phase)

        // 9. Completed idle session -> hidden
        val tlDone = SessionTimeline(
            sessionId = runningSession.id,
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Explain"),
                TimelineMessage(id = "a1", seq = 2L, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Done!", streaming = false),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th1", seq = 2L, turnId = "t1", content = "Thought", completed = true),
            ),
        )
        val doneItems = buildInterleavedTimelineItems(tlDone, runningSession.harness, isSessionRunning = false)
        val idleSession = runningSession.copy(status = ProtocolConstants.SESSION_IDLE)
        assertFalse(TimelineLiveStatusFallback.resolveFromTimeline(idleSession, tlDone, doneItems).active)

        // 10. Error / stopped / archived sessions -> hidden
        assertFalse(
            TimelineLiveStatusFallback.resolveFromTimeline(
                runningSession.copy(status = ProtocolConstants.SESSION_ERROR),
                tlStaleThoughtStreaming,
                itemsMultiAct,
            ).active,
        )
        assertFalse(
            TimelineLiveStatusFallback.resolveFromTimeline(
                runningSession.copy(status = ProtocolConstants.SESSION_STOPPED),
                tlStaleThoughtStreaming,
                itemsMultiAct,
            ).active,
        )
        assertFalse(
            TimelineLiveStatusFallback.resolveFromTimeline(
                runningSession.copy(archived = true),
                tlStaleThoughtStreaming,
                itemsMultiAct,
            ).active,
        )
    }

    @Test
    fun `all 11 live status bilingual strings resolve cleanly in en-US and zh-CN matching Go canonical copy`() {
        val expected = linkedMapOf(
            TimelineLivePhase.WAITING_APPROVAL to Triple(SkeinStr.timeline_live_status_waiting_approval, "Waiting for approval", "等待审批"),
            TimelineLivePhase.WAITING_QUESTION to Triple(SkeinStr.timeline_live_status_waiting_question, "Waiting for answer", "等待回答"),
            TimelineLivePhase.STARTING to Triple(SkeinStr.timeline_live_status_starting, "Starting session", "正在启动会话"),
            TimelineLivePhase.RUNNING_COMMAND to Triple(SkeinStr.timeline_live_status_running_command, "Running command", "正在运行命令"),
            TimelineLivePhase.EDITING_FILES to Triple(SkeinStr.timeline_live_status_editing_files, "Editing files", "正在编辑文件"),
            TimelineLivePhase.SEARCHING to Triple(SkeinStr.timeline_live_status_searching, "Reading & searching", "正在读取与检索"),
            TimelineLivePhase.RUNNING_SUBAGENT to Triple(SkeinStr.timeline_live_status_running_subagent, "Running subagent", "子任务协作中"),
            TimelineLivePhase.RUNNING_TOOL to Triple(SkeinStr.timeline_live_status_running_tool, "Running tool", "正在调用工具"),
            TimelineLivePhase.THINKING to Triple(SkeinStr.timeline_live_status_thinking, "Thinking", "正在思考"),
            TimelineLivePhase.STREAMING to Triple(SkeinStr.timeline_live_status_streaming, "Generating reply", "正在输出"),
            TimelineLivePhase.WORKING to Triple(SkeinStr.timeline_live_status_working, "Working", "处理中"),
        )

        assertEquals(11, expected.size)
        assertEquals("", timelineLiveStatusLabelKey(TimelineLivePhase.NONE))

        expected.forEach { (phase, triple) ->
            val (wantKey, wantEn, wantZh) = triple
            val actualKey = timelineLiveStatusLabelKey(phase)
            assertEquals("Label key mismatch for $phase", wantKey, actualKey)

            val en = SkeinStringCatalog.resolve("en-US", actualKey)
            val zh = SkeinStringCatalog.resolve("zh-CN", actualKey)
            assertTrue("Blank en-US string for $phase", en.isNotBlank() && en != actualKey)
            assertTrue("Blank zh-CN string for $phase", zh.isNotBlank() && zh != actualKey)
            assertEquals("en-US canonical mismatch for $phase", wantEn, en)
            assertEquals("zh-CN canonical mismatch for $phase", wantZh, zh)
            assertEquals("wireValue round-trip for $phase", phase, TimelineLivePhase.fromWireValue(phase.wireValue))
        }
    }

    @Test
    fun `timelineLiveStatusTint meets WCAG 2_1 AA across all 6 built-in themes over dark and light chat canvas`() {
        val activePhases = TimelineLivePhase.entries.filter { it != TimelineLivePhase.NONE }
        assertEquals(11, activePhases.size)

        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tokens = colors.tokens
            val chatCanvas = if (colors.isDark) colors.background else colors.surface

            activePhases.forEach { phase ->
                val tint = timelineLiveStatusTint(phase, tokens, colors)
                val ratioBg = contrastRatio(tint, colors.background)
                assertTrue(
                    "${themeId.name} $phase tint over background failed WCAG AA: $ratioBg < 4.5",
                    ratioBg >= 4.5,
                )
                val ratioCanvas = contrastRatio(tint, chatCanvas)
                assertTrue(
                    "${themeId.name} $phase tint over chatCanvas failed WCAG AA: $ratioCanvas < 4.5",
                    ratioCanvas >= 4.5,
                )
            }
        }
    }

    @Test
    fun `detail normalization, surrogate-safe truncation, scan token matching, and auto-scroll signature stay deterministic`() {
        // Collapses newlines/tabs/extra spaces
        assertEquals(
            "go test ./internal/client/...",
            TimelineLiveStatusFallback.normalizeLiveStatusDetail("  go\ttest\n\r  ./internal/client/...  "),
        )
        assertEquals("", TimelineLiveStatusFallback.normalizeLiveStatusDetail("  \n\t  "))

        // Matches Go TestResolveTimelineLiveStatusFromSnapshotAndDetailNormalization 24-rune CJK truncation
        val longZh = "正在分析超长会话日志与全链路状态同步门禁并且校验桌面端和移动端的渲染性能指标以确保不会出现卡死或者渲染异常情况"
        val normZh = TimelineLiveStatusFallback.normalizeLiveStatusDetail("  $longZh\n\t第二行  ", 24)
        assertEquals(24, countCodePoints(normZh))
        assertTrue("Expected trailing ellipsis, got $normZh", normZh.endsWith("…"))

        // Astral UTF-16 surrogate pair is never split in half
        val withEmoji = "ab\uD83D\uDE80cd"
        val trunc4 = TimelineLiveStatusFallback.normalizeLiveStatusDetail(withEmoji, 4)
        assertEquals("ab\uD83D\uDE80…", trunc4)
        assertEquals(4, countCodePoints(trunc4))
        val trunc3 = TimelineLiveStatusFallback.normalizeLiveStatusDetail(withEmoji, 3)
        assertEquals("ab…", trunc3)
        assertEquals(3, countCodePoints(trunc3))
        assertEquals("…", TimelineLiveStatusFallback.normalizeLiveStatusDetail("abcdef", 1))

        // Scan activity token classification parity
        assertTrue(TimelineLiveStatusFallback.isScanActivityToken("grep_search"))
        assertTrue(TimelineLiveStatusFallback.isScanActivityToken("view_file_outline"))
        assertTrue(TimelineLiveStatusFallback.isScanActivityToken("google_web_search_v2"))
        assertTrue(TimelineLiveStatusFallback.isScanActivityToken("  READ_FILE  "))
        assertFalse(TimelineLiveStatusFallback.isScanActivityToken("bash"))
        assertFalse(TimelineLiveStatusFallback.isScanActivityToken("edit_file"))
        assertFalse(TimelineLiveStatusFallback.isScanActivityToken("mcp_build_artifact"))
        assertFalse(TimelineLiveStatusFallback.isScanActivityToken("reader"))

        // Auto-scroll signature reflects liveStatusPhase transitions
        val msgItems = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = "sess-sig",
                messages = listOf(
                    TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Hello"),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        )
        val hiddenSig = computeTimelineAutoScrollSignature("sess-sig", msgItems, queuedCount = 0, isRunning = false)
        val workingSig = computeTimelineAutoScrollSignature(
            "sess-sig",
            msgItems,
            queuedCount = 0,
            isRunning = true,
            liveStatusPhase = TimelineLivePhase.WORKING.wireValue,
        )
        val streamingSig = computeTimelineAutoScrollSignature(
            "sess-sig",
            msgItems,
            queuedCount = 0,
            isRunning = true,
            liveStatusPhase = TimelineLivePhase.STREAMING.wireValue,
        )
        assertEquals("", hiddenSig.liveStatusPhase)
        assertEquals("working", workingSig.liveStatusPhase)
        assertEquals("streaming", streamingSig.liveStatusPhase)
        assertNotEquals(hiddenSig, workingSig)
        assertNotEquals(workingSig, streamingSig)
        assertNotEquals(hiddenSig.toStructuralSignature(), workingSig.toStructuralSignature())
        assertNotEquals(workingSig.toStructuralSignature(), streamingSig.toStructuralSignature())
    }

    @Test
    fun `computeTimelineAutoScrollSignature detects tok per sec activation liveStatusDetailKey updates and LazyColumn content types`() {
        fun assistantBlockWithMetrics(metrics: TurnMetrics?): List<TimelineDisplayItem> = listOf(
            TimelineDisplayItem.AssistantTurnBlock(
                key = "asst-turn-sess-sig-t1",
                turnId = "t1",
                harness = ProtocolConstants.HARNESS_OMP,
                message = TimelineMessage(
                    id = "a1",
                    seq = 2L,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Streaming reply",
                    streaming = metrics?.isLive != false,
                ),
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                isStreaming = metrics?.isLive != false,
                isSyntheticPlaceholder = false,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
                turnMetrics = metrics,
            ),
        )

        val sigNoMetrics = computeTimelineAutoScrollSignature(
            sessionId = "sess-sig",
            items = assistantBlockWithMetrics(null),
            queuedCount = 0,
            isRunning = true,
            liveStatusPhase = TimelineLivePhase.STREAMING.wireValue,
        )
        val sigZeroTps = computeTimelineAutoScrollSignature(
            sessionId = "sess-sig",
            items = assistantBlockWithMetrics(
                TurnMetrics(tokensPerSec = 0.0, totalTokens = 32L, isLive = true, isEstimated = true),
            ),
            queuedCount = 0,
            isRunning = true,
            liveStatusPhase = TimelineLivePhase.STREAMING.wireValue,
        )
        val sigActiveTps = computeTimelineAutoScrollSignature(
            sessionId = "sess-sig",
            items = assistantBlockWithMetrics(
                TurnMetrics(tokensPerSec = 68.5, totalTokens = 32L, isLive = true, isEstimated = true),
            ),
            queuedCount = 0,
            isRunning = true,
            liveStatusPhase = TimelineLivePhase.STREAMING.wireValue,
        )
        val sigSettledMetrics = computeTimelineAutoScrollSignature(
            sessionId = "sess-sig",
            items = assistantBlockWithMetrics(
                TurnMetrics(tokensPerSec = 68.5, totalTokens = 32L, isLive = false, isEstimated = false),
            ),
            queuedCount = 0,
            isRunning = false,
        )

        assertTrue(sigZeroTps.tailContentWeight > sigNoMetrics.tailContentWeight)
        assertTrue(
            "Expected tok/s activation (0.0 -> > 0.0) to advance tailContentWeight",
            sigActiveTps.tailContentWeight > sigZeroTps.tailContentWeight,
        )
        assertTrue(sigSettledMetrics.tailContentWeight > sigActiveTps.tailContentWeight)
        assertNotEquals(sigZeroTps, sigActiveTps)

        // Same phase ("running_command") with updated command detail or activeCount must trigger autoScrollSig
        val sigCmd1 = computeTimelineAutoScrollSignature(
            sessionId = "sess-sig",
            items = assistantBlockWithMetrics(null),
            queuedCount = 0,
            isRunning = true,
            liveStatusPhase = TimelineLivePhase.RUNNING_COMMAND.wireValue,
            liveStatusDetailKey = "go vet ./...#1",
        )
        val sigCmd2 = computeTimelineAutoScrollSignature(
            sessionId = "sess-sig",
            items = assistantBlockWithMetrics(null),
            queuedCount = 0,
            isRunning = true,
            liveStatusPhase = TimelineLivePhase.RUNNING_COMMAND.wireValue,
            liveStatusDetailKey = "gradlew testDebugUnitTest#2",
        )
        assertNotEquals(sigCmd1, sigCmd2)
        assertNotEquals(sigCmd1.toStructuralSignature(), sigCmd2.toStructuralSignature())
        assertEquals("gradlew testDebugUnitTest#2", sigCmd2.liveStatusDetailKey)

        // LazyColumn contentType mapping is distinct across item kinds
        val userType = timelineDisplayItemContentType(
            TimelineDisplayItem.UserTurnItem(
                key = "u-1",
                message = TimelineMessage(id = "u1", role = ProtocolConstants.ROLE_USER, content = "hi"),
            ),
        )
        val asstType = timelineDisplayItemContentType(assistantBlockWithMetrics(null).single())
        assertEquals("user_turn", userType)
        assertEquals("assistant_turn", asstType)
        assertNotEquals(userType, asstType)
    }
}
