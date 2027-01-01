package io.github.xinghe98.skein.protocol

import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem

/**
 * Canonical in-flight phase rendered at the bottom of an active thread timeline
 * across Desktop and Mobile frontends. Mirrors Go `client.TimelineLivePhase`
 * (`internal/client/live_status.go`).
 */
enum class TimelineLivePhase(val wireValue: String) {
    NONE(""),
    WAITING_APPROVAL("waiting_approval"),
    WAITING_QUESTION("waiting_question"),
    WAITING_BACKGROUND("waiting_background"),
    STARTING("starting"),
    RUNNING_COMMAND("running_command"),
    EDITING_FILES("editing_files"),
    SEARCHING("searching"),
    RUNNING_SUBAGENT("running_subagent"),
    RUNNING_TOOL("running_tool"),
    THINKING("thinking"),
    STREAMING("streaming"),
    WORKING("working");

    companion object {
        fun fromWireValue(raw: String?): TimelineLivePhase {
            val norm = raw?.trim()?.lowercase().orEmpty()
            return entries.firstOrNull { it.wireValue == norm } ?: NONE
        }
    }
}

/**
 * Minimal cross-platform state needed to determine the bottom live status indicator
 * before a turn completes. Mirrors Go `client.TimelineLiveStatusInput`.
 */
data class TimelineLiveStatusInput(
    val sessionStatus: String = ProtocolConstants.SESSION_IDLE,
    val archived: Boolean = false,
    val isRunning: Boolean = false,
    val hasPendingApproval: Boolean = false,
    val isQuestionApproval: Boolean = false,
    val isStartingSession: Boolean = false,
    val hasActiveThought: Boolean = false,
    val hasActiveActivity: Boolean = false,
    val activeActivityCategory: String = "",
    val activeActivityKind: String = "",
    val activeActivityName: String = "",
    val activeActivityTitle: String = "",
    val activeActivityCount: Int = 0,
    val hasStreamingContent: Boolean = false,
    val latestThoughtSeq: Long = 0L,
    val latestMessageSeq: Long = 0L,
    val activeToolFallback: String = "",
    val backgroundSubagents: Int = 0,
    val backgroundTools: Int = 0,
    val backgroundKind: String = "",
    val backgroundTitle: String = "",
    val backgroundStartedAtMs: Long = 0L,
    val backgroundCount: Int = 0,
)

/**
 * Deterministic Layer 1 projection consumed by Desktop and Mobile bottom timeline
 * live-status bars. Mirrors Go `client.TimelineLiveStatus`.
 */
data class TimelineLiveStatus(
    val active: Boolean = false,
    val phase: TimelineLivePhase = TimelineLivePhase.NONE,
    val activityCategory: String = "",
    val activityKind: String = "",
    val activityName: String = "",
    val detail: String = "",
    val activeCount: Int = 0,
    val backgroundKind: String = "",
    val backgroundSubagents: Int = 0,
    val backgroundTools: Int = 0,
    val startedAtMs: Long = 0L,
)

/**
 * Pure Kotlin Multiplatform mirror of Layer 1 Go `internal/client/live_status.go`.
 * Zero `java.*` or Android platform imports so both Android JVM and iOS Kotlin/Native
 * compile identically.
 */
object TimelineLiveStatusFallback {
    const val DEFAULT_DETAIL_MAX_RUNES: Int = 64

    private val exactScanTokens: Set<String> = setOf(
        "read",
        "search",
        "web_search",
        "fetch",
        "grep",
        "ripgrep",
        "glob",
        "find",
        "list",
        "ls",
        "view_file",
        "web",
        "browse",
        "inspect",
        "view",
        "scan",
        "query",
        "lookup",
    )

    private val splitScanTokens: Set<String> = setOf(
        "read",
        "search",
        "fetch",
        "grep",
        "ripgrep",
        "glob",
        "find",
        "list",
        "ls",
        "web",
        "browse",
        "inspect",
        "view",
        "scan",
        "query",
        "lookup",
    )

    /**
     * Reports whether a tool/activity kind or name represents a read/search/browse/inspection
     * operation suitable for the scan radar phase. Mirrors Go `client.IsScanActivityToken`.
     */
    fun isScanActivityToken(raw: String): Boolean {
        val s = raw.trim().lowercase()
        if (s.isEmpty()) return false
        if (s in exactScanTokens) return true
        if (s.startsWith("view_file") || s.contains("web_search")) return true
        var i = 0
        val len = s.length
        while (i < len) {
            while (i < len && !isAsciiLowerAlnum(s[i])) i++
            val start = i
            while (i < len && isAsciiLowerAlnum(s[i])) i++
            if (i > start) {
                val tok = s.substring(start, i)
                if (tok in splitScanTokens) return true
            }
        }
        return false
    }

    /**
     * Collapses whitespace into a single line and caps the Unicode codepoint length with an
     * ellipsis for compact bottom-row display. Surrogate-pair safe and 1:1 with Go
     * `client.NormalizeLiveStatusDetail`.
     */
    fun normalizeLiveStatusDetail(
        raw: String,
        maxRunes: Int = DEFAULT_DETAIL_MAX_RUNES,
    ): String {
        val collapsed = collapseWhitespace(raw)
        if (collapsed.isEmpty()) return ""
        val limit = if (maxRunes <= 0) DEFAULT_DETAIL_MAX_RUNES else maxRunes

        var runeCount = 0
        var cutOffset = collapsed.length
        var i = 0
        val len = collapsed.length
        while (i < len) {
            if (runeCount == limit - 1) {
                cutOffset = i
            }
            val step = if (collapsed[i].isHighSurrogate() && i + 1 < len && collapsed[i + 1].isLowSurrogate()) {
                2
            } else {
                1
            }
            i += step
            runeCount++
        }
        if (runeCount <= limit) {
            return collapsed
        }
        if (limit <= 1) {
            return "…"
        }
        return collapsed.substring(0, cutOffset) + "…"
    }

    /**
     * Computes the canonical bottom live status for an unfinished session turn with strict
     * deterministic priority mirroring Go `client.ResolveTimelineLiveStatus`:
     *  1. Starting a new session.
     *  2. Terminal / archived sessions stay inactive.
     *  3. Waiting for user answer / approval (turn paused on human input, not finished).
     *  4. Non-running sessions stay inactive (zero residual animation once complete).
     *  5. Active command / edit / subagent / scan / tool activity (or activeTool fallback).
     *  6. Active thinking vs live streaming reply text (disambiguated by seq when both exist).
     *  7. Generic active working fallback so an unfinished turn is never silent at the bottom.
     */
    fun resolve(input: TimelineLiveStatusInput): TimelineLiveStatus {
        if (input.isStartingSession) {
            return TimelineLiveStatus(
                active = true,
                phase = TimelineLivePhase.STARTING,
            )
        }
        if (input.archived) {
            return TimelineLiveStatus()
        }
        val normStatus = input.sessionStatus.trim().lowercase()
        if (normStatus == ProtocolConstants.SESSION_ERROR || normStatus == ProtocolConstants.SESSION_STOPPED) {
            return TimelineLiveStatus()
        }

        if (input.hasPendingApproval || normStatus == ProtocolConstants.SESSION_WAITING_APPROVAL) {
            val phase = if (input.isQuestionApproval) {
                TimelineLivePhase.WAITING_QUESTION
            } else {
                TimelineLivePhase.WAITING_APPROVAL
            }
            return TimelineLiveStatus(
                active = true,
                phase = phase,
            )
        }

        if (!input.isRunning) {
            val bgTotal = if (input.backgroundCount > 0) {
                input.backgroundCount
            } else {
                input.backgroundSubagents.coerceAtLeast(0) + input.backgroundTools.coerceAtLeast(0)
            }
            if (bgTotal > 0) {
                val bgKind = input.backgroundKind.trim().ifEmpty {
                    if (input.backgroundSubagents > 0) {
                        ProtocolConstants.BG_ACTIVITY_SUBAGENT
                    } else {
                        ProtocolConstants.BG_ACTIVITY_COMMAND
                    }
                }
                return TimelineLiveStatus(
                    active = true,
                    phase = TimelineLivePhase.WAITING_BACKGROUND,
                    detail = normalizeLiveStatusDetail(input.backgroundTitle, DEFAULT_DETAIL_MAX_RUNES),
                    activeCount = bgTotal,
                    backgroundKind = bgKind,
                    backgroundSubagents = input.backgroundSubagents.coerceAtLeast(0),
                    backgroundTools = input.backgroundTools.coerceAtLeast(0),
                    startedAtMs = input.backgroundStartedAtMs.coerceAtLeast(0L),
                )
            }
            return TimelineLiveStatus()
        }

        val fallbackTool = input.activeToolFallback.trim()
        if (input.hasActiveActivity || fallbackTool.isNotEmpty()) {
            var cat = input.activeActivityCategory.trim().lowercase()
            val kind = input.activeActivityKind.trim()
            var name = input.activeActivityName.trim()
            val title = input.activeActivityTitle.trim()
            var count = input.activeActivityCount

            if (!input.hasActiveActivity) {
                name = fallbackTool
                cat = ActivitySummaryFallback.classifyCategory("", fallbackTool)
                count = 1
            } else if (cat.isEmpty()) {
                cat = ActivitySummaryFallback.classifyCategory(kind, name)
            }
            if (count < 1) {
                count = 1
            }

            val detail = normalizeLiveStatusDetail(title, DEFAULT_DETAIL_MAX_RUNES)
                .ifEmpty { normalizeLiveStatusDetail(name, DEFAULT_DETAIL_MAX_RUNES) }
                .ifEmpty { normalizeLiveStatusDetail(fallbackTool, DEFAULT_DETAIL_MAX_RUNES) }

            val phase = classifyLiveActivityPhase(cat, kind, name)
            return TimelineLiveStatus(
                active = true,
                phase = phase,
                activityCategory = cat,
                activityKind = kind,
                activityName = name,
                detail = detail,
                activeCount = count,
            )
        }

        if (input.hasActiveThought &&
            (!input.hasStreamingContent ||
                (input.latestThoughtSeq > 0L &&
                    input.latestMessageSeq > 0L &&
                    input.latestThoughtSeq > input.latestMessageSeq))
        ) {
            return TimelineLiveStatus(
                active = true,
                phase = TimelineLivePhase.THINKING,
            )
        }
        if (input.hasStreamingContent) {
            return TimelineLiveStatus(
                active = true,
                phase = TimelineLivePhase.STREAMING,
            )
        }
        if (input.hasActiveThought) {
            return TimelineLiveStatus(
                active = true,
                phase = TimelineLivePhase.THINKING,
            )
        }

        return TimelineLiveStatus(
            active = true,
            phase = TimelineLivePhase.WORKING,
        )
    }

    /**
     * Derives the bottom live status directly from a [Session] and its [SessionTimeline]
     * snapshot, matching Go `client.ResolveTimelineLiveStatusFromSnapshot` 1:1.
     */
    fun resolveFromSnapshot(
        session: Session?,
        timeline: SessionTimeline?,
        activeToolFallback: String = "",
        hasPendingApproval: Boolean = false,
        isQuestionApproval: Boolean = false,
        isStartingSession: Boolean = false,
    ): TimelineLiveStatus {
        val isRunning = isSessionEffectivelyRunning(session, timeline)
        val bgSum = resolveBackgroundActivitySummary(session)
        val bgCount = if (bgSum.items.isNotEmpty()) bgSum.items.size else if (bgSum.active) bgSum.subagentCount + bgSum.toolCount else 0
        val baseInput = TimelineLiveStatusInput(
            sessionStatus = session?.status ?: ProtocolConstants.SESSION_IDLE,
            archived = session?.archived == true,
            isRunning = isRunning,
            hasPendingApproval = hasPendingApproval,
            isQuestionApproval = isQuestionApproval,
            isStartingSession = isStartingSession,
            activeToolFallback = activeToolFallback,
            backgroundSubagents = bgSum.subagentCount,
            backgroundTools = bgSum.toolCount,
            backgroundKind = bgSum.primaryKind,
            backgroundTitle = bgSum.primaryTitle,
            backgroundStartedAtMs = bgSum.earliestStartedAtMs,
            backgroundCount = bgCount,
        )
        if (!needsRunningTimelineScan(baseInput) || timeline == null || timeline.timelineIncomplete) {
            return resolve(baseInput)
        }

        var input = baseInput
        val latestTurn = resolveLatestTimelineTurn(timeline)
        fun isInCurrentTurn(turnId: String, seq: Long): Boolean {
            val tid = turnId.trim()
            if (tid.isNotEmpty()) {
                if (timeline.turns[tid]?.completed == true) return false
                if (latestTurn.turnId.isNotEmpty() && tid != latestTurn.turnId) return false
                return true
            }
            if (seq > 0L) {
                if (latestTurn.minSeq > 0L && seq < latestTurn.minSeq) return false
                if (latestTurn.turnId.isNotEmpty() &&
                    timeline.turns[latestTurn.turnId]?.completed == true &&
                    latestTurn.maxSeq > 0L &&
                    seq <= latestTurn.maxSeq
                ) {
                    return false
                }
            }
            return true
        }

        val sum = when {
            timeline.activitySummary != null &&
                (timeline.activitySummary.items.isNotEmpty() || (timeline.toolCalls.isEmpty() && timeline.workLog.isEmpty())) ->
                timeline.activitySummary
            timeline.toolCalls.isNotEmpty() || timeline.workLog.isNotEmpty() ->
                ActivitySummaryFallback.summarize(timeline.toolCalls, timeline.workLog)
            else -> ActivitySummary()
        }
        if (sum.activeCount > 0 || sum.items.isNotEmpty()) {
            var dominant: ActivityItem? = null
            var latestSubagent: ActivityItem? = null
            var activeCount = 0
            for (i in sum.items.lastIndex downTo 0) {
                val it = sum.items[i]
                if (!it.active) continue
                if (it.collab?.kind == ProtocolConstants.COLLAB_KIND_FOLLOWUP &&
                    it.collab.linkedItemId.isNotEmpty()
                ) {
                    continue
                }
                if (!isInCurrentTurn(it.turnId, it.seq)) continue
                activeCount++
                if (it.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) {
                    if (dominant == null) dominant = it
                } else if (latestSubagent == null) {
                    latestSubagent = it
                }
            }
            val chosen = dominant ?: latestSubagent
            if (chosen != null) {
                input = input.copy(
                    hasActiveActivity = true,
                    activeActivityCategory = chosen.category,
                    activeActivityKind = chosen.kind,
                    activeActivityName = chosen.name,
                    activeActivityTitle = chosen.title,
                    activeActivityCount = activeCount,
                )
            }
        }

        var hasActiveThought = false
        var latestThoughtSeq = 0L
        for (i in timeline.thoughts.lastIndex downTo 0) {
            val tb = timeline.thoughts[i]
            if (tb.completed) continue
            val tbSeq = maxOf(tb.seq, tb.lastSeq)
            if (!isInCurrentTurn(tb.turnId, tbSeq)) continue
            hasActiveThought = true
            if (tbSeq > latestThoughtSeq) {
                latestThoughtSeq = tbSeq
            }
        }

        var hasStreamingContent = false
        var latestMessageSeq = 0L
        for (i in timeline.messages.lastIndex downTo 0) {
            val msg = timeline.messages[i]
            if (msg.role == ProtocolConstants.ROLE_ASSISTANT && msg.streaming && msg.content.trim().isNotEmpty()) {
                val msgSeq = maxOf(msg.seq, msg.lastSeq)
                if (!isInCurrentTurn(msg.turnId, msgSeq)) continue
                hasStreamingContent = true
                if (msgSeq > latestMessageSeq) {
                    latestMessageSeq = msgSeq
                }
                break
            }
        }

        return resolve(
            input.copy(
                hasActiveThought = hasActiveThought,
                latestThoughtSeq = latestThoughtSeq,
                hasStreamingContent = hasStreamingContent,
                latestMessageSeq = latestMessageSeq,
            ),
        )
    }

    /**
     * Convenience resolver for mobile timeline screens consuming already-projected
     * [TimelineDisplayItem] blocks alongside [session], [timeline], and [pendingApproval].
     * Reuses cached per-turn [ActivitySummary] data to avoid redundant activity scans.
     */
    internal fun resolveFromTimeline(
        session: Session?,
        timeline: SessionTimeline?,
        items: List<TimelineDisplayItem> = emptyList(),
        pendingApproval: ApprovalRequest? = null,
        activeToolFallback: String = "",
        isStartingSession: Boolean = false,
    ): TimelineLiveStatus {
        val hasPendingApproval = pendingApproval != null
        val isQuestionApproval = pendingApproval?.isQuestion == true
        if (items.isEmpty()) {
            return resolveFromSnapshot(
                session = session,
                timeline = timeline,
                activeToolFallback = activeToolFallback,
                hasPendingApproval = hasPendingApproval,
                isQuestionApproval = isQuestionApproval,
                isStartingSession = isStartingSession,
            )
        }

        val isRunning = isSessionEffectivelyRunning(session, timeline)
        val bgSum = resolveBackgroundActivitySummary(session)
        val bgCount = if (bgSum.items.isNotEmpty()) bgSum.items.size else if (bgSum.active) bgSum.subagentCount + bgSum.toolCount else 0
        val baseInput = TimelineLiveStatusInput(
            sessionStatus = session?.status ?: ProtocolConstants.SESSION_IDLE,
            archived = session?.archived == true,
            isRunning = isRunning,
            hasPendingApproval = hasPendingApproval,
            isQuestionApproval = isQuestionApproval,
            isStartingSession = isStartingSession,
            activeToolFallback = activeToolFallback,
            backgroundSubagents = bgSum.subagentCount,
            backgroundTools = bgSum.toolCount,
            backgroundKind = bgSum.primaryKind,
            backgroundTitle = bgSum.primaryTitle,
            backgroundStartedAtMs = bgSum.earliestStartedAtMs,
            backgroundCount = bgCount,
        )
        if (!needsRunningTimelineScan(baseInput) || (timeline != null && timeline.timelineIncomplete)) {
            return resolve(baseInput)
        }

        var totalActiveCount = 0
        var dominantNonSubagent: ActivityItem? = null
        var latestSubagent: ActivityItem? = null
        var fallbackToolCount = 0
        var fallbackNonSubagentTool: ToolCallState? = null
        var fallbackSubagentTool: ToolCallState? = null

        var hasActiveThought = false
        var latestThoughtSeq = 0L
        var hasStreamingContent = false
        var latestMessageSeq = 0L

        var seenAssistantBlock = false
        var latestTurnId: String? = null
        for (idx in items.lastIndex downTo 0) {
            val item = items[idx]
            // Never cross a newer turn boundary into an earlier completed/failed turn:
            // an orphaned running tool call (e.g. `ask_question`) from Turn 1 must never
            // leak onto Turn 2 after switching harnesses or restarting.
            if (item is TimelineDisplayItem.UserTurnItem && !item.message.steered) {
                break
            }
            if (item is TimelineDisplayItem.PeerMessageItem && item.wokeTurn) {
                break
            }
            if (item is TimelineDisplayItem.OptimisticTurnItem &&
                item.optimistic.kind != ProtocolConstants.OPTIMISTIC_TURN_STEER
            ) {
                break
            }
            if (item is TimelineDisplayItem.SessionErrorItem) {
                break
            }

            val block = item as? TimelineDisplayItem.AssistantTurnBlock ?: continue
            val blockTurnId = block.turnId.trim()
            if (seenAssistantBlock) {
                val latestTid = latestTurnId
                if (latestTid != null && latestTid.isNotEmpty() && blockTurnId.isNotEmpty() && blockTurnId != latestTid) {
                    break
                }
            } else {
                seenAssistantBlock = true
                latestTurnId = blockTurnId
            }

            val blockHasActiveSummary = block.activitySummary.activeCount > 0
            val blockActiveTools = if (blockHasActiveSummary) emptyList() else block.activeToolCalls
            val blockHasActiveThought = block.thoughts.any { !it.completed }
            if (!block.isStreaming && !blockHasActiveSummary && blockActiveTools.isEmpty() && !blockHasActiveThought) {
                // Latest assistant block is already settled; do not resurrect orphaned tools from earlier turns.
                break
            }

            if (blockHasActiveSummary) {
                totalActiveCount += block.activitySummary.activeCount
                val actItems = block.activitySummary.items
                for (j in actItems.lastIndex downTo 0) {
                    val act = actItems[j]
                    if (!act.active) continue
                    if (act.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) {
                        if (dominantNonSubagent == null) dominantNonSubagent = act
                    } else if (latestSubagent == null) {
                        latestSubagent = act
                    }
                }
            } else if (blockActiveTools.isNotEmpty()) {
                fallbackToolCount += blockActiveTools.size
                for (j in blockActiveTools.lastIndex downTo 0) {
                    val tc = blockActiveTools[j]
                    val cat = ActivitySummaryFallback.classifyCategory(tc.kind, tc.name)
                    if (cat != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) {
                        if (fallbackNonSubagentTool == null) fallbackNonSubagentTool = tc
                    } else if (fallbackSubagentTool == null) {
                        fallbackSubagentTool = tc
                    }
                }
            }

            if (blockHasActiveThought) {
                for (tb in block.thoughts) {
                    if (!tb.completed) {
                        hasActiveThought = true
                        val tbSeq = maxOf(tb.seq, tb.lastSeq)
                        if (tbSeq > latestThoughtSeq) {
                            latestThoughtSeq = tbSeq
                        }
                    }
                }
            }

            if (!hasStreamingContent) {
                val msg = block.message
                if (msg != null &&
                    msg.role == ProtocolConstants.ROLE_ASSISTANT &&
                    msg.content.trim().isNotEmpty() &&
                    (msg.streaming || (block.isStreaming && !blockHasActiveThought && !blockHasActiveSummary && blockActiveTools.isEmpty()))
                ) {
                    hasStreamingContent = true
                    val msgSeq = maxOf(msg.seq, msg.lastSeq)
                    if (msgSeq > latestMessageSeq) {
                        latestMessageSeq = msgSeq
                    }
                }
            }
        }

        val dominantActivity = dominantNonSubagent ?: latestSubagent
        val fallbackTool = fallbackNonSubagentTool ?: fallbackSubagentTool

        val resolvedInput = when {
            dominantActivity != null -> baseInput.copy(
                hasActiveActivity = true,
                activeActivityCategory = dominantActivity.category,
                activeActivityKind = dominantActivity.kind,
                activeActivityName = dominantActivity.name,
                activeActivityTitle = dominantActivity.title,
                activeActivityCount = totalActiveCount.coerceAtLeast(1),
                hasActiveThought = hasActiveThought,
                latestThoughtSeq = latestThoughtSeq,
                hasStreamingContent = hasStreamingContent,
                latestMessageSeq = latestMessageSeq,
            )

            fallbackTool != null -> baseInput.copy(
                hasActiveActivity = true,
                activeActivityCategory = ActivitySummaryFallback.classifyCategory(fallbackTool.kind, fallbackTool.name),
                activeActivityKind = fallbackTool.kind,
                activeActivityName = fallbackTool.name,
                activeActivityTitle = fallbackTool.name,
                activeActivityCount = fallbackToolCount.coerceAtLeast(1),
                hasActiveThought = hasActiveThought,
                latestThoughtSeq = latestThoughtSeq,
                hasStreamingContent = hasStreamingContent,
                latestMessageSeq = latestMessageSeq,
            )

            else -> baseInput.copy(
                hasActiveThought = hasActiveThought,
                latestThoughtSeq = latestThoughtSeq,
                hasStreamingContent = hasStreamingContent,
                latestMessageSeq = latestMessageSeq,
            )
        }
        return resolve(resolvedInput)
    }

    internal fun dominantActiveActivityItem(items: List<ActivityItem>): ActivityItem? {
        var latestSubagent: ActivityItem? = null
        for (i in items.lastIndex downTo 0) {
            val it = items[i]
            if (!it.active) continue
            if (it.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) {
                return it
            }
            if (latestSubagent == null) {
                latestSubagent = it
            }
        }
        return latestSubagent
    }

    private fun needsRunningTimelineScan(input: TimelineLiveStatusInput): Boolean {
        if (input.isStartingSession || input.archived) return false
        val normStatus = input.sessionStatus.trim().lowercase()
        if (normStatus == ProtocolConstants.SESSION_ERROR ||
            normStatus == ProtocolConstants.SESSION_STOPPED ||
            normStatus == ProtocolConstants.SESSION_WAITING_APPROVAL
        ) {
            return false
        }
        if (input.hasPendingApproval) return false
        return input.isRunning
    }

    private fun classifyLiveActivityPhase(
        category: String,
        kind: String,
        name: String,
    ): TimelineLivePhase = when (category.trim().lowercase()) {
        ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT -> TimelineLivePhase.RUNNING_SUBAGENT
        ProtocolConstants.ACTIVITY_CATEGORY_COMMAND -> TimelineLivePhase.RUNNING_COMMAND
        ProtocolConstants.ACTIVITY_CATEGORY_EDIT -> TimelineLivePhase.EDITING_FILES
        else -> if (isScanActivityToken(kind) || isScanActivityToken(name)) {
            TimelineLivePhase.SEARCHING
        } else {
            TimelineLivePhase.RUNNING_TOOL
        }
    }

    private fun isAsciiLowerAlnum(ch: Char): Boolean =
        (ch in 'a'..'z') || (ch in '0'..'9')

    private fun collapseWhitespace(raw: String): String {
        val len = raw.length
        if (len == 0) return ""
        val out = StringBuilder(len)
        var inSpace = true
        for (i in 0 until len) {
            val ch = raw[i]
            if (ch.isWhitespace()) {
                if (!inSpace) {
                    out.append(' ')
                    inSpace = true
                }
            } else {
                out.append(ch)
                inSpace = false
            }
        }
        val n = out.length
        if (n > 0 && out[n - 1] == ' ') {
            out.setLength(n - 1)
        }
        return out.toString()
    }
}
