package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.AttentionBucketsDto
import io.github.xinghe98.skein.protocol.AttentionEntryDto
import io.github.xinghe98.skein.protocol.BackgroundActivitySummary
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.LiveActivityRowDto
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.MergeValidationResultDto
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerTurnTriggerDto
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RankedFileCandidateDto
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TimelineRenderItemDto
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnMetricsFallback
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.protocol.buildActiveSubagentsByParent
import io.github.xinghe98.skein.protocol.compareEpochAscNullLast
import io.github.xinghe98.skein.protocol.effectiveLastTurnHarness
import io.github.xinghe98.skein.protocol.effectiveSessionWaitingSinceEpochMillis
import io.github.xinghe98.skein.protocol.effectiveSessionWorkingSinceEpochMillis
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.protocol.resolveBackgroundActivitySummary
import io.github.xinghe98.skein.protocol.rollupParentActiveSubagents
import kotlin.math.max
import kotlin.math.min

/**
 * Pure Kotlin parity mirror of Layer 1 Go shared presenter rules (`internal/client/presenter.go`).
 * Used as fallback in Demo Mode / offline tests and inside the Kotlin gomobile stub.
 * Production Android (AAR) and iOS (XCFramework) clients delegate directly to the Go Bridge.
 */
object LocalPresenterRules {
    const val DEFAULT_ATTENTION_READY_LIMIT = 12
    const val DEFAULT_RANKED_FILES_LIMIT = 30
    const val DEFAULT_PLAN_MAX_UNWINDOWED = 6
    const val DEFAULT_PLAN_WINDOW_SIZE = 3
    private const val MAX_LIVE_ACTIVITY_ROWS = 5
    private const val LIVE_ACTIVITY_TEXT_MAX_CODE_POINTS = 120
    private const val MAX_MERGED_PEER_MESSAGES = 200

    private val bareMergeRegex = Regex("""(?i)^\s*merge\s+branch\b""")

    fun isToolCallActive(status: String): Boolean = when (status.trim().lowercase()) {
        "", "running", "pending", "in_progress" -> true
        else -> false
    }

    /**
     * Returns the set of child session IDs that already have a parent-embedded ephemeral subagent
     * WorkLog entry (`kind == "subagent"` with `subagent.ephemeral == true`). Outgoing
     * `PeerMsgSpawn` cards targeting these hidden ephemeral workers are redundant with the richer
     * Colleague Card UI. Exact parity with Go `internal/client.EphemeralSubagentCardChildIDs`.
     */
    fun ephemeralSubagentCardChildIds(workLog: List<WorkLogPayload>): Set<String> {
        var out: MutableSet<String>? = null
        for (wl in workLog) {
            val sub = wl.subagent ?: continue
            if (!wl.kind.trim().equals("subagent", ignoreCase = true) || !sub.ephemeral) continue
            val cid = sub.childSessionId.trim()
            if (cid.isEmpty()) continue
            if (out == null) out = HashSet()
            out.add(cid)
        }
        return out ?: emptySet()
    }

    /**
     * Reports whether [pm] is an outgoing `PeerMsgSpawn` from [selfSessionId] targeting an
     * ephemeral child session already rendered as a dedicated parent-embedded Colleague Card.
     * Exact parity with Go `internal/client.IsSubsumedEphemeralSpawnPeerMessage`.
     */
    fun isSubsumedEphemeralSpawnPeerMessage(
        selfSessionId: String,
        pm: PeerMessage,
        ephemeralChildIds: Set<String>,
    ): Boolean {
        if (ephemeralChildIds.isEmpty()) return false
        if (!pm.kind.trim().equals(ProtocolConstants.PEER_MSG_SPAWN, ignoreCase = true)) return false
        val selfId = selfSessionId.trim()
        val fromId = pm.fromSessionId.trim()
        val toId = pm.toSessionId.trim()
        if (selfId.isEmpty() || fromId != selfId || toId.isEmpty()) return false
        return toId in ephemeralChildIds
    }

    /**
     * Reports whether [text] is empty/whitespace-only or a standalone placeholder dot/ellipsis
     * token (`.`, `..`, `...`, `…`, `。`, `·`, `•`) commonly emitted by reasoning models /
     * compatibility gateways before tool calls.
     * Exact parity with Go `internal/client.IsDegenerateToolFillerText`.
     */
    fun isDegenerateToolFillerText(text: String): Boolean {
        val trimmed = text.trim()
        if (trimmed.isEmpty()) return true
        var count = 0
        for (ch in trimmed) {
            when (ch) {
                '.', '。', '…', '·', '•' -> {
                    count++
                    if (count > 3) return false
                }
                else -> return false
            }
        }
        return count > 0
    }

    /**
     * Reports whether an assistant message is a degenerate tool-step placeholder (pure whitespace
     * or standalone dot/ellipsis) that should be collapsed out of timeline rendering so its
     * thoughts and tool calls fold cleanly into unified activity cards rather than spawning
     * repeated "." cards with export buttons.
     * Exact parity with Go `internal/client.IsTransparentFillerAssistantMessage`.
     */
    fun isTransparentFillerAssistantMessage(
        msg: TimelineMessage,
        turnHasToolOrWorkLog: Boolean,
        turnHasThought: Boolean,
        turnHasNonFillerAssistant: Boolean,
        turnHasSteer: Boolean,
        isTurnRunning: Boolean,
    ): Boolean {
        if (msg.role != ProtocolConstants.ROLE_ASSISTANT) return false
        if (msg.attachments.isNotEmpty() || msg.annotations.isNotEmpty()) return false
        val trimmed = msg.content.trim()
        if (trimmed.isEmpty()) {
            return turnHasToolOrWorkLog ||
                turnHasThought ||
                turnHasNonFillerAssistant ||
                turnHasSteer ||
                isTurnRunning
        }
        if (!isDegenerateToolFillerText(trimmed)) {
            return false
        }
        return turnHasToolOrWorkLog || turnHasNonFillerAssistant || isTurnRunning
    }

    fun buildInterleavedTimeline(
        snap: StateSnapshot,
        sessionId: String,
    ): List<TimelineRenderItemDto> {
        val sess = snap.sessions[sessionId]
        val timeline = snap.timelines[sessionId] ?: return emptyList()
        val isGitProject = sess?.projectId?.takeIf { it.isNotBlank() }?.let { pid ->
            snap.projects.firstOrNull { it.id == pid }?.isGit != false
        } ?: true
        val diff = if (isGitProject) {
            sess?.worktreeId?.let { snap.diffForWorktree(it) } ?: snap.diffs[sessionId]
        } else {
            null
        }
        val isRunning = sess?.status == ProtocolConstants.SESSION_RUNNING
        return buildInterleavedTimeline(
            timeline = timeline,
            sessionHarness = sess?.harness.orEmpty(),
            diff = diff,
            isSessionRunning = isRunning,
            isGitProject = isGitProject,
        )
    }

    private class LocalTurnSeqBucket<T>(
        private val seqOf: (T) -> Long,
    ) {
        private val items = ArrayList<T>()
        private var consumed: BooleanArray = BooleanArray(0)
        private var start: Int = 0

        fun add(item: T) {
            items.add(item)
        }

        fun hasRemaining(): Boolean = start < items.size

        fun drain(maxSeq: Long, takeAll: Boolean): List<T> {
            if (start >= items.size) return emptyList()
            if (consumed.size < items.size) {
                consumed = consumed.copyOf(items.size)
            }
            val out = ArrayList<T>()
            if (takeAll || maxSeq <= 0L) {
                for (i in start until items.size) {
                    if (consumed[i]) continue
                    consumed[i] = true
                    out.add(items[i])
                }
                start = items.size
                return out
            }
            for (i in start until items.size) {
                if (consumed[i]) continue
                val seq = seqOf(items[i])
                if (seq <= 0L || seq <= maxSeq) {
                    consumed[i] = true
                    out.add(items[i])
                }
            }
            while (start < items.size && consumed[start]) {
                start++
            }
            return out
        }

        fun hasRemainingAfter(cutoffSeq: Long, pred: (T) -> Boolean): Boolean {
            if (start >= items.size) return false
            for (i in start until items.size) {
                if (i < consumed.size && consumed[i]) continue
                if (seqOf(items[i]) > cutoffSeq && pred(items[i])) {
                    return true
                }
            }
            return false
        }
    }

    private fun hasStreamingAssistantDtoForTurn(items: List<TimelineRenderItemDto>, rawTurnId: String): Boolean {
        val tid = rawTurnId.trim()
        for (item in items) {
            if (item.kind != ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN || !item.isStreaming) continue
            if (tid.isEmpty() || item.turnId.trim() == tid) return true
        }
        return false
    }

    private fun clearLiveTurnMetricsDtoForTurn(items: MutableList<TimelineRenderItemDto>, rawTurnId: String) {
        val tid = rawTurnId.trim()
        if (tid.isEmpty()) return
        for (i in items.indices) {
            val item = items[i]
            if (item.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN &&
                item.turnId.trim() == tid &&
                item.turnMetrics?.isLive == true
            ) {
                items[i] = item.copy(turnMetrics = null)
            }
        }
    }

    fun buildInterleavedTimeline(
        timeline: SessionTimeline,
        sessionHarness: String,
        diff: DiffUpdatedPayload? = null,
        isSessionRunning: Boolean = false,
        isGitProject: Boolean = true,
    ): List<TimelineRenderItemDto> {
        val rawOrderedMessages = sortPositiveSeqSlots(timeline.messages) { it.seq }
        val orderedThoughts = sortPositiveSeqSlots(timeline.thoughts) { it.seq }
        val orderedTools = sortPositiveSeqSlots(timeline.toolCalls) { it.seq }

        val thoughtsByTurn = LinkedHashMap<String, LocalTurnSeqBucket<ThoughtBlock>>()
        val unkeyedThoughts = mutableListOf<ThoughtBlock>()
        for (tb in orderedThoughts) {
            val tid = tb.turnId.trim()
            if (tid.isNotEmpty()) {
                thoughtsByTurn.getOrPut(tid) { LocalTurnSeqBucket { it.seq } }.add(tb)
            } else {
                unkeyedThoughts.add(tb)
            }
        }

        val toolsByTurn = LinkedHashMap<String, LocalTurnSeqBucket<ToolCallState>>()
        val toolTurnById = HashMap<String, String>(orderedTools.size)
        val toolSeqById = HashMap<String, Long>(orderedTools.size)
        val unkeyedTools = mutableListOf<ToolCallState>()
        for (tc in orderedTools) {
            val tcId = tc.toolCallId.trim()
            val tid = tc.turnId.trim()
            if (tcId.isNotEmpty()) {
                if (tc.seq > 0L) toolSeqById[tcId] = tc.seq
                if (tid.isNotEmpty()) toolTurnById[tcId] = tid
            }
            if (tid.isNotEmpty()) {
                toolsByTurn.getOrPut(tid) { LocalTurnSeqBucket { it.seq } }.add(tc)
            } else {
                unkeyedTools.add(tc)
            }
        }

        fun workLogEffectiveSeq(wl: WorkLogPayload): Long {
            if (wl.seq > 0L) return wl.seq
            val id = wl.entryId.trim()
            return if (id.isNotEmpty()) toolSeqById[id] ?: 0L else 0L
        }

        val workLogsByTurn = LinkedHashMap<String, LocalTurnSeqBucket<WorkLogPayload>>()
        val unkeyedWorkLogs = mutableListOf<WorkLogPayload>()
        for (wl in timeline.workLog) {
            val tid = wl.turnId.trim().ifEmpty {
                wl.entryId.trim().takeIf { it.isNotEmpty() }?.let { toolTurnById[it] }.orEmpty()
            }
            if (tid.isNotEmpty()) {
                workLogsByTurn.getOrPut(tid) { LocalTurnSeqBucket(::workLogEffectiveSeq) }.add(wl)
            } else {
                unkeyedWorkLogs.add(wl)
            }
        }

        val harnessByTurn = HashMap<String, String>()
        val turnHasNonFillerAssistant = HashSet<String>()
        val turnHasSteer = HashSet<String>()
        for (msg in rawOrderedMessages) {
            val tid = msg.turnId.trim()
            if (tid.isEmpty()) continue
            if (msg.harness.isNotBlank()) {
                harnessByTurn[tid] = msg.harness
            }
            when (msg.role) {
                ProtocolConstants.ROLE_USER -> {
                    if (msg.steered) {
                        turnHasSteer.add(tid)
                    }
                }
                ProtocolConstants.ROLE_ASSISTANT -> {
                    if (msg.attachments.isNotEmpty() ||
                        msg.annotations.isNotEmpty() ||
                        !isDegenerateToolFillerText(msg.content)
                    ) {
                        turnHasNonFillerAssistant.add(tid)
                    }
                }
            }
        }

        fun isTurnCompleted(rawTurnId: String): Boolean {
            val tid = rawTurnId.trim()
            return tid.isNotEmpty() && timeline.turns[tid]?.completed == true
        }

        // Pre-index real peer messages by ID so peer-triggered user prompts can match/dedup.
        val knownPeerIds = HashSet<String>(timeline.peerMessages.size)
        for (pm in timeline.peerMessages) {
            val pid = pm.id.trim()
            if (pid.isNotEmpty()) knownPeerIds.add(pid)
        }

        val orderedMessages = if (rawOrderedMessages.isEmpty()) {
            rawOrderedMessages
        } else {
            rawOrderedMessages.filterNot { msg ->
                val tid = msg.turnId.trim()
                val turnHasToolsOrWL = (tid.isNotEmpty() && (toolsByTurn.containsKey(tid) || workLogsByTurn.containsKey(tid))) ||
                    (tid.isEmpty() && (unkeyedTools.isNotEmpty() || unkeyedWorkLogs.isNotEmpty()))
                val turnHasThoughts = (tid.isNotEmpty() && thoughtsByTurn.containsKey(tid)) ||
                    (tid.isEmpty() && unkeyedThoughts.isNotEmpty())
                val isTurnRunning = tid.isNotEmpty() && isSessionRunning && !isTurnCompleted(tid)
                isTransparentFillerAssistantMessage(
                    msg = msg,
                    turnHasToolOrWorkLog = turnHasToolsOrWL,
                    turnHasThought = turnHasThoughts,
                    turnHasNonFillerAssistant = tid.isNotEmpty() && tid in turnHasNonFillerAssistant,
                    turnHasSteer = tid.isNotEmpty() && tid in turnHasSteer,
                    isTurnRunning = isTurnRunning,
                )
            }
        }

        val nextSteerSeqAfter = LongArray(orderedMessages.size)
        val hasLaterAssistantInTurn = BooleanArray(orderedMessages.size)
        val seenSteerSeqByTurn = HashMap<String, Long>()
        val seenAsstByTurn = HashSet<String>()
        for (i in orderedMessages.lastIndex downTo 0) {
            val m = orderedMessages[i]
            val tid = m.turnId.trim()
            if (tid.isEmpty()) continue
            nextSteerSeqAfter[i] = seenSteerSeqByTurn[tid] ?: 0L
            hasLaterAssistantInTurn[i] = tid in seenAsstByTurn
            when (m.role) {
                ProtocolConstants.ROLE_USER -> {
                    if (m.steered && m.seq > 0L) {
                        seenSteerSeqByTurn[tid] = m.seq
                    }
                }
                ProtocolConstants.ROLE_ASSISTANT -> {
                    seenAsstByTurn.add(tid)
                }
            }
        }

        data class IndexedEntry(val item: TimelineRenderItemDto, val seq: Long, val epochMs: Long)
        data class PendingPeerWake(val turnId: String, val keySeed: String, val harness: String, val trigger: PeerTurnTriggerDto)

        val entries = mutableListOf<IndexedEntry>()
        val syntheticPeerEntries = mutableListOf<IndexedEntry>()
        val wokePeerIds = HashSet<String>()
        val steeredPeerIds = HashSet<String>()
        val triggerSeqByPeerId = HashMap<String, Long>()
        val triggerTsByPeerId = HashMap<String, Long>()
        val peerTriggerByTurn = HashMap<String, PeerTurnTriggerDto>()
        var pendingPeerWake: PendingPeerWake? = null

        val synthCountByTurn = HashMap<String, Int>()
        val assistantTurnSeen = HashSet<String>()
        var lastAssistantIdx = -1
        var lastUserIdx = -1
        var lastUserTurnId = ""
        var lastActiveTurnId = ""
        var lastUserHarness = ""
        var lastUserSeq = 0L
        var lastUserTsMs = 0L
        var pendingUserTurnId = ""

        fun emitSyntheticAssistantForTurn(
            rawTurnId: String,
            maxSeq: Long,
            takeAll: Boolean,
            settledByBarrier: Boolean,
        ) {
            val tid = rawTurnId.trim()
            if (tid.isEmpty()) return
            val turnThoughts = thoughtsByTurn[tid]?.drain(maxSeq, takeAll).orEmpty()
            val turnTools = toolsByTurn[tid]?.drain(maxSeq, takeAll).orEmpty()
            val turnWorkLogs = workLogsByTurn[tid]?.drain(maxSeq, takeAll).orEmpty()
            if (turnThoughts.isEmpty() && turnTools.isEmpty() && turnWorkLogs.isEmpty()) return

            val (activeTools, completedTools) = splitToolCalls(turnTools)
            val (pinnedSubagents, regularWorkLogs, hasActiveWorkLog) = splitWorkLogs(turnWorkLogs)
            val resolvedHarness = harnessByTurn[tid].orEmpty().ifBlank { sessionHarness }
            val streaming = turnThoughts.any { !it.completed } ||
                activeTools.isNotEmpty() ||
                hasActiveWorkLog ||
                (!settledByBarrier && isSessionRunning && !isTurnCompleted(tid))

            var wlSeq = 0L
            for (wl in turnWorkLogs) {
                val s = workLogEffectiveSeq(wl)
                if (s > 0L && (wlSeq == 0L || s < wlSeq)) {
                    wlSeq = s
                }
            }
            val seq = minPositiveSeq(
                minPositiveSeq(
                    turnThoughts.firstOrNull { it.seq > 0L }?.seq ?: 0L,
                    turnTools.firstOrNull { it.seq > 0L }?.seq ?: 0L,
                ),
                wlSeq,
            )
            val ts = earliestPositive(
                turnThoughts.firstOrNull { (IsoTimeParser.parseEpochMillis(it.timestamp) ?: 0L) > 0L }
                    ?.let { IsoTimeParser.parseEpochMillis(it.timestamp) } ?: 0L,
                turnTools.firstOrNull { (IsoTimeParser.parseEpochMillis(it.timestamp) ?: 0L) > 0L }
                    ?.let { IsoTimeParser.parseEpochMillis(it.timestamp) } ?: 0L,
            )

            assistantTurnSeen.add(tid)
            val segIdx = synthCountByTurn[tid] ?: 0
            synthCountByTurn[tid] = segIdx + 1
            val key = if (segIdx == 0) {
                "asst-pending-${timeline.sessionId}-$tid"
            } else {
                "asst-pending-${timeline.sessionId}-$tid-seg-$segIdx"
            }
            if (pendingPeerWake?.turnId?.trim() == tid) {
                pendingPeerWake = null
            }

            lastAssistantIdx = entries.size
            entries += IndexedEntry(
                item = TimelineRenderItemDto(
                    key = key,
                    kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                    turnId = rawTurnId,
                    harness = resolvedHarness,
                    thoughts = turnThoughts,
                    toolCalls = turnTools,
                    activeToolCalls = activeTools,
                    completedToolCalls = completedTools,
                    pinnedSubagents = pinnedSubagents,
                    regularWorkLogs = regularWorkLogs,
                    isStreaming = streaming,
                    isSyntheticPlaceholder = true,
                    peerTrigger = peerTriggerByTurn[tid],
                ),
                seq = seq,
                epochMs = ts,
            )
        }

        orderedMessages.forEachIndexed { idx, msg ->
            val ts = IsoTimeParser.parseEpochMillis(msg.timestamp) ?: 0L
            when (msg.role) {
                ProtocolConstants.ROLE_USER -> {
                    val tid = msg.turnId.trim()
                    val peerTrigger = parsePeerTurnTriggerDto(msg.content, msg.steered)
                    if (msg.steered) {
                        if (tid.isNotEmpty() && msg.seq > 0L) {
                            emitSyntheticAssistantForTurn(tid, maxSeq = msg.seq, takeAll = false, settledByBarrier = true)
                        }
                        if (tid.isNotEmpty()) {
                            lastActiveTurnId = tid
                        }
                    } else {
                        val pendingTid = pendingUserTurnId.trim()
                        if (pendingTid.isNotEmpty() && pendingTid != tid) {
                            emitSyntheticAssistantForTurn(pendingUserTurnId, maxSeq = 0L, takeAll = true, settledByBarrier = true)
                        }
                        if (lastActiveTurnId.isNotEmpty() && lastActiveTurnId != tid && lastActiveTurnId != pendingTid) {
                            emitSyntheticAssistantForTurn(lastActiveTurnId, maxSeq = 0L, takeAll = true, settledByBarrier = true)
                        }
                        if (tid.isNotEmpty()) {
                            lastActiveTurnId = tid
                        }
                        pendingUserTurnId = msg.turnId
                        lastUserTurnId = msg.turnId
                        lastUserHarness = msg.harness
                        lastUserSeq = msg.seq
                        lastUserTsMs = ts
                    }

                    if (peerTrigger != null) {
                        val pmId = peerTrigger.messageId.trim()
                        if (!msg.steered && tid.isNotEmpty() && tid !in peerTriggerByTurn) {
                            peerTriggerByTurn[tid] = peerTrigger
                        }
                        if (pmId.isNotEmpty()) {
                            if (msg.steered) steeredPeerIds.add(pmId) else wokePeerIds.add(pmId)
                            if (msg.seq > 0L) triggerSeqByPeerId[pmId] = msg.seq
                            if (ts > 0L) triggerTsByPeerId[pmId] = ts
                        }
                        if (!msg.steered) {
                            val keySeed = tid.ifBlank { msg.id.ifBlank { "peer-wake-$idx" } }
                            pendingPeerWake = PendingPeerWake(
                                turnId = tid,
                                keySeed = keySeed,
                                harness = msg.harness.ifBlank { sessionHarness },
                                trigger = peerTrigger,
                            )
                        }
                        if (pmId.isEmpty() || pmId !in knownPeerIds) {
                            val synthPm = synthesizePeerMessageFromTriggerDto(timeline.sessionId, msg, peerTrigger)
                            val synthKey = "peer-${synthPm.id.ifBlank { "trig-$idx-${msg.seq}" }}"
                            syntheticPeerEntries += IndexedEntry(
                                item = TimelineRenderItemDto(
                                    key = synthKey,
                                    kind = ProtocolConstants.TIMELINE_KIND_PEER,
                                    peerMessage = synthPm,
                                    peerTrigger = peerTrigger,
                                    peerDirection = resolvePeerDirectionWire(timeline.sessionId, synthPm),
                                    peerWokeTurn = !msg.steered,
                                    peerSteeredTurn = msg.steered,
                                ),
                                seq = msg.seq,
                                epochMs = ts,
                            )
                        }
                    } else {
                        pendingPeerWake = null
                        val key = if (msg.id.isNotBlank()) "user-${msg.id}" else "user-$idx-${msg.seq}"
                        lastUserIdx = entries.size
                        entries += IndexedEntry(
                            item = TimelineRenderItemDto(
                                key = key,
                                kind = ProtocolConstants.TIMELINE_KIND_USER,
                                turnId = msg.turnId,
                                harness = msg.harness.ifBlank { sessionHarness },
                                message = msg,
                            ),
                            seq = msg.seq,
                            epochMs = ts,
                        )
                    }
                }

                ProtocolConstants.ROLE_SYSTEM -> {
                    val key = if (msg.id.isNotBlank()) "sys-${msg.id}" else "sys-$idx-${msg.seq}"
                    entries += IndexedEntry(
                        item = TimelineRenderItemDto(
                            key = key,
                            kind = ProtocolConstants.TIMELINE_KIND_SYSTEM,
                            turnId = msg.turnId,
                            message = msg,
                        ),
                        seq = msg.seq,
                        epochMs = ts,
                    )
                }

                else -> {
                    val tid = msg.turnId.trim()
                    if (tid.isNotEmpty()) {
                        assistantTurnSeen.add(tid)
                        lastActiveTurnId = tid
                    }
                    val effEndSeq = maxOf(msg.seq, msg.lastSeq)
                    val cutoffSeq: Long
                    val takeAll: Boolean
                    if (msg.streaming) {
                        when {
                            nextSteerSeqAfter[idx] > 0L -> {
                                cutoffSeq = nextSteerSeqAfter[idx]
                                takeAll = false
                            }
                            hasLaterAssistantInTurn[idx] && effEndSeq > 0L -> {
                                cutoffSeq = effEndSeq
                                takeAll = false
                            }
                            else -> {
                                cutoffSeq = 0L
                                takeAll = true
                            }
                        }
                    } else {
                        val hasProse = msg.content.isNotBlank()
                        val shouldSplit = effEndSeq > 0L && (
                            nextSteerSeqAfter[idx] > 0L ||
                                hasLaterAssistantInTurn[idx] ||
                                hasProse
                            )
                        if (shouldSplit) {
                            cutoffSeq = effEndSeq
                            takeAll = false
                        } else {
                            cutoffSeq = 0L
                            takeAll = true
                        }
                    }

                    val turnThoughts = if (tid.isNotEmpty()) {
                        thoughtsByTurn[tid]?.drain(cutoffSeq, takeAll).orEmpty()
                    } else {
                        emptyList()
                    }
                    val turnTools = if (tid.isNotEmpty()) {
                        toolsByTurn[tid]?.drain(cutoffSeq, takeAll).orEmpty()
                    } else {
                        emptyList()
                    }
                    val turnWorkLogs = if (tid.isNotEmpty()) {
                        workLogsByTurn[tid]?.drain(cutoffSeq, takeAll).orEmpty()
                    } else {
                        emptyList()
                    }
                    if (tid.isNotEmpty() && pendingUserTurnId.trim() == tid) {
                        pendingUserTurnId = ""
                    }
                    if (pendingPeerWake?.turnId?.trim() == tid) {
                        pendingPeerWake = null
                    }

                    val (activeTools, completedTools) = splitToolCalls(turnTools)
                    val (wlPinned, wlReg, hasActiveWorkLog) = splitWorkLogs(turnWorkLogs)
                    val streaming = msg.streaming ||
                        turnThoughts.any { !it.completed } ||
                        activeTools.isNotEmpty() ||
                        hasActiveWorkLog

                    val resolvedHarness = msg.harness
                        .ifBlank { harnessByTurn[tid].orEmpty() }
                        .ifBlank { sessionHarness }
                    val key = if (msg.id.isNotBlank()) "asst-${msg.id}" else "asst-$idx-${msg.seq}"
                    val effectiveSeq = if (msg.lastSeq > msg.seq) msg.lastSeq else msg.seq
                    val updatedTsMs = IsoTimeParser.parseEpochMillis(msg.updatedAt) ?: 0L
                    val effectiveTsMs = if (updatedTsMs > ts) updatedTsMs else ts
                    lastAssistantIdx = entries.size
                    entries += IndexedEntry(
                        item = TimelineRenderItemDto(
                            key = key,
                            kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                            turnId = msg.turnId,
                            harness = resolvedHarness,
                            message = msg,
                            thoughts = turnThoughts,
                            toolCalls = turnTools,
                            activeToolCalls = activeTools,
                            completedToolCalls = completedTools,
                            pinnedSubagents = wlPinned,
                            regularWorkLogs = wlReg,
                            isStreaming = streaming,
                            peerTrigger = peerTriggerByTurn[tid],
                        ),
                        seq = effectiveSeq,
                        epochMs = effectiveTsMs,
                    )
                }
            }
        }

        // Flush remaining unattached keyed thoughts/tools/worklogs into synthetic placeholder turns
        val seenUnattached = HashSet<String>()
        fun flushRemainingTurn(tid: String) {
            if (!seenUnattached.add(tid)) return
            val settled = lastActiveTurnId.isNotEmpty() && tid != lastActiveTurnId
            emitSyntheticAssistantForTurn(tid, maxSeq = 0L, takeAll = true, settledByBarrier = settled)
        }
        thoughtsByTurn.forEach { (tid, bucket) ->
            if (bucket.hasRemaining()) flushRemainingTurn(tid)
        }
        toolsByTurn.forEach { (tid, bucket) ->
            if (bucket.hasRemaining()) flushRemainingTurn(tid)
        }
        workLogsByTurn.forEach { (tid, bucket) ->
            if (bucket.hasRemaining()) flushRemainingTurn(tid)
        }

        // Unkeyed thoughts / tool calls project into their own synthetic placeholder turn.
        if (unkeyedThoughts.isNotEmpty() || unkeyedTools.isNotEmpty()) {
            val keySeed = unkeyedThoughts.firstOrNull()?.thoughtId?.trim()?.takeIf { it.isNotEmpty() }?.let { "thought-$it" }
                ?: unkeyedTools.firstOrNull()?.toolCallId?.trim()?.takeIf { it.isNotEmpty() }?.let { "tool-$it" }
                ?: "unkeyed-${entries.size}"
            val (activeTools, completedTools) = splitToolCalls(unkeyedTools)
            val trimmedLastUserTurnId = lastUserTurnId.trim()
            val bindToLastUserTurn = trimmedLastUserTurnId.isNotEmpty() && trimmedLastUserTurnId !in assistantTurnSeen
            val boundTurnId = if (bindToLastUserTurn) lastUserTurnId else ""
            val boundHarness = if (bindToLastUserTurn) lastUserHarness.ifBlank { sessionHarness } else sessionHarness
            val boundTrigger = if (bindToLastUserTurn) peerTriggerByTurn[trimmedLastUserTurnId] else null
            val liveSessionFallback = isSessionRunning &&
                ((bindToLastUserTurn && !isTurnCompleted(trimmedLastUserTurnId)) || trimmedLastUserTurnId.isEmpty())
            val streaming = unkeyedThoughts.any { !it.completed } || activeTools.isNotEmpty() || liveSessionFallback
            val seq = minPositiveSeq(
                unkeyedThoughts.firstOrNull { it.seq > 0L }?.seq ?: 0L,
                unkeyedTools.firstOrNull { it.seq > 0L }?.seq ?: 0L,
            )
            val ts = earliestPositive(
                unkeyedThoughts.firstOrNull()?.timestamp?.let(IsoTimeParser::parseEpochMillis) ?: 0L,
                unkeyedTools.firstOrNull()?.timestamp?.let(IsoTimeParser::parseEpochMillis) ?: 0L,
            )
            if (bindToLastUserTurn || trimmedLastUserTurnId.isEmpty()) {
                pendingPeerWake = null
            }
            lastAssistantIdx = entries.size
            entries += IndexedEntry(
                item = TimelineRenderItemDto(
                    key = "asst-pending-${timeline.sessionId}-$keySeed",
                    kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                    turnId = boundTurnId,
                    harness = boundHarness,
                    thoughts = unkeyedThoughts,
                    toolCalls = unkeyedTools,
                    activeToolCalls = activeTools,
                    completedToolCalls = completedTools,
                    isStreaming = streaming,
                    isSyntheticPlaceholder = true,
                    peerTrigger = boundTrigger,
                ),
                seq = seq,
                epochMs = ts,
            )
        }

        // Attach unkeyed WorkLog entries (splitting subagent entries into pinnedSubagents).
        if (unkeyedWorkLogs.isNotEmpty()) {
            val (wlPinned, wlReg, hasActiveWorkLog) = splitWorkLogs(unkeyedWorkLogs)
            if (lastAssistantIdx < 0 || lastUserIdx > lastAssistantIdx) {
                val turnKey = lastUserTurnId.trim().ifEmpty { "wl-${unkeyedWorkLogs.size}" }
                pendingPeerWake = null
                lastAssistantIdx = entries.size
                entries += IndexedEntry(
                    item = TimelineRenderItemDto(
                        key = "asst-worklog-${timeline.sessionId}-$turnKey",
                        kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                        turnId = lastUserTurnId,
                        harness = lastUserHarness.ifBlank { sessionHarness },
                        pinnedSubagents = wlPinned,
                        regularWorkLogs = wlReg,
                        isStreaming = (isSessionRunning && !isTurnCompleted(lastUserTurnId)) || hasActiveWorkLog,
                        isSyntheticPlaceholder = true,
                        peerTrigger = peerTriggerByTurn[lastUserTurnId.trim()],
                    ),
                    seq = lastUserSeq,
                    epochMs = lastUserTsMs,
                )
            } else {
                val existingEntry = entries[lastAssistantIdx]
                val existing = existingEntry.item
                entries[lastAssistantIdx] = existingEntry.copy(
                    item = existing.copy(
                        pinnedSubagents = existing.pinnedSubagents + wlPinned,
                        regularWorkLogs = existing.regularWorkLogs + wlReg,
                        isStreaming = existing.isStreaming || hasActiveWorkLog,
                    ),
                )
            }
        }

        // Attach diff summary counters to the latest assistant turn block (only for Git workspaces with non-empty diff.files).
        if (isGitProject && diff != null && diff.files.isNotEmpty()) {
            val latestAssistantIdx = entries.indexOfLast { it.item.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN }
            if (latestAssistantIdx >= 0) {
                val (addSum, delSum) = summarizeDiffTotals(diff)
                val target = entries[latestAssistantIdx]
                entries[latestAssistantIdx] = target.copy(
                    item = target.item.copy(
                        showDiffSummary = true,
                        diffFilesCount = diff.files.size,
                        diffAdditions = addSum,
                        diffDeletions = delSum,
                    ),
                )
            }
        }

        // Attach per-turn token throughput, total token metrics, and non-normal StopReason
        // to the final assistant render item of each turn (aggregating fallback text & thoughts across segments).
        val lastAssistantByTurn = HashMap<String, Int>()
        val turnAssistantTexts = HashMap<String, MutableList<String>>()
        val turnAssistantThoughts = HashMap<String, MutableList<ThoughtBlock>>()
        entries.forEachIndexed { idx, entry ->
            val item = entry.item
            if (item.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN) {
                val tid = item.turnId.trim()
                if (tid.isNotEmpty()) {
                    lastAssistantByTurn[tid] = idx
                    val msgContent = item.message?.content.orEmpty()
                    if (msgContent.isNotEmpty()) {
                        turnAssistantTexts.getOrPut(tid) { ArrayList() }.add(msgContent)
                    }
                    if (item.thoughts.isNotEmpty()) {
                        turnAssistantThoughts.getOrPut(tid) { ArrayList() }.addAll(item.thoughts)
                    }
                }
            }
        }
        entries.indices.forEach { idx ->
            val entry = entries[idx]
            val item = entry.item
            if (item.kind != ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN) return@forEach
            val tid = item.turnId.trim()
            if (tid.isNotEmpty() && lastAssistantByTurn[tid] != idx) return@forEach
            val summary = if (tid.isNotEmpty()) timeline.turns[tid] else null
            var fallbackMsg = item.message
            var fallbackThoughts = item.thoughts
            if (tid.isNotEmpty()) {
                val texts = turnAssistantTexts[tid]
                if (!texts.isNullOrEmpty() && (texts.size > 1 || fallbackMsg == null)) {
                    fallbackMsg = TimelineMessage(content = texts.joinToString("\n"))
                }
                val allTh = turnAssistantThoughts[tid]
                if (allTh != null && allTh.size > fallbackThoughts.size) {
                    fallbackThoughts = allTh
                }
            }
            val metrics = TurnMetricsFallback.computeTurnMetrics(
                harness = item.harness,
                summary = summary,
                message = fallbackMsg,
                thoughts = fallbackThoughts,
                isStreaming = item.isStreaming,
            )
            val rawStopReason = summary?.stopReason?.trim()?.takeIf { it.isNotEmpty() }
                ?: item.message?.stopReason?.trim().orEmpty()
            val normalizedStopReason = normalizeNonNormalStopReason(rawStopReason)
            if (metrics != null || normalizedStopReason.isNotEmpty()) {
                val updatedMsg = if (normalizedStopReason.isNotEmpty() && item.message != null && item.message.stopReason.isEmpty()) {
                    item.message.copy(stopReason = normalizedStopReason)
                } else {
                    item.message
                }
                entries[idx] = entry.copy(
                    item = item.copy(
                        turnMetrics = metrics ?: item.turnMetrics,
                        stopReason = normalizedStopReason.ifEmpty { item.stopReason },
                        message = updatedMsg,
                    ),
                )
            }
        }

        // Two-pointer merge peer messages chronologically / by delivered_seq
        val ephemeralSubagentChildIds = ephemeralSubagentCardChildIds(timeline.workLog)
        val orderedPeers = orderPeers(timeline.peerMessages).filterNot { pm ->
            isSubsumedEphemeralSpawnPeerMessage(timeline.sessionId, pm, ephemeralSubagentChildIds)
        }
        val peersById = HashMap<String, PeerMessage>(orderedPeers.size + syntheticPeerEntries.size)
        for (pm in orderedPeers) {
            val id = pm.id.trim()
            if (id.isNotEmpty() && id !in peersById) peersById[id] = pm
        }
        for (se in syntheticPeerEntries) {
            val pm = se.item.peerMessage ?: continue
            val id = pm.id.trim()
            if (id.isNotEmpty() && id !in peersById) peersById[id] = pm
        }

        val realPeerEntries = orderedPeers.mapIndexed { idx, pm ->
            val rawPeerId = pm.id.trim()
            val peerKeyId = rawPeerId.ifEmpty { "${timeline.sessionId}-${pm.deliveredSeq}-$idx" }
            val isWoke = rawPeerId.isNotEmpty() && rawPeerId in wokePeerIds
            val isSteered = rawPeerId.isNotEmpty() && rawPeerId in steeredPeerIds
            val (replySender, replyPreview) = resolvePeerReplySummary(pm, peersById)
            val trigSeq = if (rawPeerId.isNotEmpty()) triggerSeqByPeerId[rawPeerId] ?: 0L else 0L
            val trigTs = if (rawPeerId.isNotEmpty()) triggerTsByPeerId[rawPeerId] ?: 0L else 0L
            val entrySeq = when {
                (isWoke || isSteered) && trigSeq > 0L -> trigSeq
                pm.deliveredSeq > 0L -> pm.deliveredSeq
                else -> trigSeq
            }
            val pmTs = IsoTimeParser.parseEpochMillis(pm.createdAt) ?: 0L
            val entryTs = when {
                (isWoke || isSteered) && trigTs > 0L -> trigTs
                pmTs > 0L -> pmTs
                else -> trigTs
            }
            IndexedEntry(
                item = TimelineRenderItemDto(
                    key = "peer-$peerKeyId",
                    kind = ProtocolConstants.TIMELINE_KIND_PEER,
                    peerMessage = pm,
                    peerDirection = resolvePeerDirectionWire(timeline.sessionId, pm),
                    peerWokeTurn = isWoke,
                    peerSteeredTurn = isSteered,
                    peerReplySender = replySender,
                    peerReplyPreview = replyPreview,
                ),
                seq = entrySeq,
                epochMs = entryTs,
            )
        }
        val resolvedSyntheticPeers = syntheticPeerEntries.map { entry ->
            val pm = entry.item.peerMessage ?: return@map entry
            val (replySender, replyPreview) = resolvePeerReplySummary(pm, peersById)
            if (replySender.isEmpty() && replyPreview.isEmpty()) {
                entry
            } else {
                entry.copy(item = entry.item.copy(peerReplySender = replySender, peerReplyPreview = replyPreview))
            }
        }
        val sortedRealPeers = sortTimestampAndSeqSlots(realPeerEntries, { it.epochMs }, { it.seq })
        val sortedSynthPeers = sortTimestampAndSeqSlots(resolvedSyntheticPeers, { it.epochMs }, { it.seq })
        val allPeerEntries = ArrayList<IndexedEntry>(sortedRealPeers.size + sortedSynthPeers.size)
        var rpi = 0
        var spi = 0
        while (rpi < sortedRealPeers.size && spi < sortedSynthPeers.size) {
            if (peerBeforeNormal(sortedSynthPeers[spi].seq, sortedSynthPeers[spi].epochMs, sortedRealPeers[rpi].seq, sortedRealPeers[rpi].epochMs)) {
                allPeerEntries.add(sortedSynthPeers[spi++])
            } else {
                allPeerEntries.add(sortedRealPeers[rpi++])
            }
        }
        while (rpi < sortedRealPeers.size) allPeerEntries.add(sortedRealPeers[rpi++])
        while (spi < sortedSynthPeers.size) allPeerEntries.add(sortedSynthPeers[spi++])

        val merged = mutableListOf<TimelineRenderItemDto>()
        var ei = 0
        var pi = 0
        while (ei < entries.size && pi < allPeerEntries.size) {
            val peerEntry = allPeerEntries[pi]
            val entry = entries[ei]
            val peerFirst = peerBeforeNormal(peerEntry.seq, peerEntry.epochMs, entry.seq, entry.epochMs) ||
                ((peerEntry.item.peerWokeTurn || peerEntry.item.peerSteeredTurn) &&
                    entry.item.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN &&
                    (peerEntry.epochMs == 0L || entry.epochMs == 0L || peerEntry.epochMs == entry.epochMs) &&
                    (peerEntry.seq == 0L || entry.seq == 0L || peerEntry.seq == entry.seq))
            if (peerFirst) {
                merged += peerEntry.item
                pi++
            } else {
                merged += entry.item
                ei++
            }
        }
        while (ei < entries.size) {
            merged += entries[ei].item
            ei++
        }
        while (pi < allPeerEntries.size) {
            merged += allPeerEntries[pi].item
            pi++
        }

        // Append optimistic messages & session error
        timeline.optimistic.forEachIndexed { idx, opt ->
            merged += TimelineRenderItemDto(
                key = "opt-${opt.clientMsgId.ifBlank { idx.toString() }}",
                kind = ProtocolConstants.TIMELINE_KIND_OPTIMISTIC,
                optimistic = opt,
            )
        }
        // When a confirmed user, steered, or peer-woken turn is at tail (walking past ambient/broadcast
        // peer messages) and the session is running with no streaming assistant chunk yet, project an
        // immediate streaming thinking placeholder matching Layer 1 Go presenter.go.
        if (isSessionRunning && timeline.lastError == null && timeline.optimistic.isEmpty() && merged.isNotEmpty()) {
            var last = merged.last()
            if (last.kind == ProtocolConstants.TIMELINE_KIND_PEER && !last.peerWokeTurn && !last.peerSteeredTurn) {
                for (i in merged.lastIndex - 1 downTo 0) {
                    val cand = merged[i]
                    if (cand.kind == ProtocolConstants.TIMELINE_KIND_PEER && !cand.peerWokeTurn && !cand.peerSteeredTurn) {
                        continue
                    }
                    last = cand
                    break
                }
            }
            val lastMsg = last.message
            if (last.kind == ProtocolConstants.TIMELINE_KIND_USER && lastMsg != null && !lastMsg.steered) {
                val turnId = lastMsg.turnId.trim()
                val turnDone = isTurnCompleted(turnId)
                val keySeed = turnId.ifBlank { last.key }
                val pendingKey = "asst-pending-${timeline.sessionId}-$keySeed"
                val alreadyHasAssistantForTurn = merged.any { existing ->
                    existing.key == pendingKey ||
                        (turnId.isNotEmpty() &&
                            existing.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN &&
                            existing.turnId.trim() == turnId)
                }
                if (!turnDone && !alreadyHasAssistantForTurn) {
                    merged += TimelineRenderItemDto(
                        key = pendingKey,
                        kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                        turnId = turnId,
                        harness = lastMsg.harness.ifBlank { sessionHarness },
                        isStreaming = true,
                        isSyntheticPlaceholder = true,
                    )
                }
            } else if (last.kind == ProtocolConstants.TIMELINE_KIND_USER && lastMsg != null && lastMsg.steered) {
                val turnId = lastMsg.turnId.trim()
                if ((turnId.isEmpty() || !isTurnCompleted(turnId)) && !hasStreamingAssistantDtoForTurn(merged, turnId)) {
                    val keySeed = turnId.ifBlank { last.key }
                    val pendingKey = "asst-pending-${timeline.sessionId}-$keySeed-steer-${lastMsg.seq}"
                    if (merged.none { it.key == pendingKey }) {
                        val resolvedHarness = lastMsg.harness
                            .ifBlank { harnessByTurn[turnId].orEmpty() }
                            .ifBlank { sessionHarness }
                        val turnMetrics = if (turnId.isNotEmpty()) {
                            timeline.turns[turnId]?.let { summary ->
                                TurnMetricsFallback.computeTurnMetrics(
                                    harness = resolvedHarness,
                                    summary = summary,
                                    message = null,
                                    thoughts = emptyList(),
                                    isStreaming = true,
                                )
                            }
                        } else {
                            null
                        }
                        clearLiveTurnMetricsDtoForTurn(merged, turnId)
                        merged += TimelineRenderItemDto(
                            key = pendingKey,
                            kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                            turnId = turnId,
                            harness = resolvedHarness,
                            isStreaming = true,
                            isSyntheticPlaceholder = true,
                            turnMetrics = turnMetrics,
                        )
                    }
                }
            } else if (last.kind == ProtocolConstants.TIMELINE_KIND_PEER &&
                last.peerSteeredTurn &&
                lastActiveTurnId.isNotEmpty() &&
                !isTurnCompleted(lastActiveTurnId) &&
                !hasStreamingAssistantDtoForTurn(merged, lastActiveTurnId)
            ) {
                val pendingKey = "asst-pending-${timeline.sessionId}-$lastActiveTurnId-peersteer-${last.key}"
                if (merged.none { it.key == pendingKey }) {
                    val resolvedHarness = harnessByTurn[lastActiveTurnId].orEmpty().ifBlank { sessionHarness }
                    val turnMetrics = timeline.turns[lastActiveTurnId]?.let { summary ->
                        TurnMetricsFallback.computeTurnMetrics(
                            harness = resolvedHarness,
                            summary = summary,
                            message = null,
                            thoughts = emptyList(),
                            isStreaming = true,
                        )
                    }
                    clearLiveTurnMetricsDtoForTurn(merged, lastActiveTurnId)
                    merged += TimelineRenderItemDto(
                        key = pendingKey,
                        kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                        turnId = lastActiveTurnId,
                        harness = resolvedHarness,
                        isStreaming = true,
                        isSyntheticPlaceholder = true,
                        turnMetrics = turnMetrics,
                    )
                }
            } else {
                val wake = pendingPeerWake
                if (wake != null && (wake.turnId.isEmpty() || !isTurnCompleted(wake.turnId))) {
                    val pendingKey = "asst-pending-${timeline.sessionId}-${wake.keySeed}"
                    if (merged.none { it.key == pendingKey }) {
                        merged += TimelineRenderItemDto(
                            key = pendingKey,
                            kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                            turnId = wake.turnId,
                            harness = wake.harness,
                            isStreaming = true,
                            isSyntheticPlaceholder = true,
                            peerTrigger = wake.trigger,
                        )
                    }
                }
            }
        }
        timeline.lastError?.let { err ->
            merged += TimelineRenderItemDto(
                key = "session-error-${timeline.sessionId.ifBlank { err.error.errorCode.ifBlank { "err" } }}",
                kind = ProtocolConstants.TIMELINE_KIND_SESSION_ERROR,
                sessionError = err,
            )
        }
        return ensureUniqueTimelineRenderKeys(merged)
    }

    internal fun ensureUniqueTimelineRenderKeys(items: List<TimelineRenderItemDto>): List<TimelineRenderItemDto> {
        if (items.isEmpty()) return items
        val seen = HashSet<String>(items.size)
        var hasBlankOrDuplicate = false
        for (item in items) {
            val k = item.key.trim()
            if (k.isEmpty() || !seen.add(k)) {
                hasBlankOrDuplicate = true
                break
            }
        }
        if (!hasBlankOrDuplicate) return items

        val used = HashSet<String>(items.size)
        val nextIndexByBase = HashMap<String, Int>()
        return items.mapIndexed { idx, item ->
            val base = item.key.trim().ifEmpty { "${item.kind.ifBlank { "item" }}-$idx" }
            if (used.add(base)) {
                if (base == item.key) item else item.copy(key = base)
            } else {
                var suffix = nextIndexByBase[base] ?: 2
                var candidate = "$base#$suffix"
                while (!used.add(candidate)) {
                    suffix++
                    candidate = "$base#$suffix"
                }
                nextIndexByBase[base] = suffix + 1
                item.copy(key = candidate)
            }
        }
    }

    fun buildAttentionBuckets(
        snap: StateSnapshot,
        readyLimit: Int = DEFAULT_ATTENTION_READY_LIMIT,
    ): AttentionBucketsDto {
        val projectMap = snap.projects.associateBy { it.id }
        val worktreeMap = snap.worktrees.values.flatten().associateBy { it.id }
        val hostNames = snap.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }

        val sessions = snap.sessions.values
            .filter { it.id.isNotBlank() && !it.archived }
            .sortedWith(
                compareByDescending<Session> { IsoTimeParser.parseEpochMillis(it.updatedAt) ?: 0L }
                    .thenBy { it.id },
            )

        val activeSubsByParent = buildActiveSubagentsByParent(snap)
        data class SortableAttentionRow(
            val entry: AttentionEntryDto,
            val pinned: Boolean,
            val isApproval: Boolean,
            val sortEpochMs: Long?,
        )

        val needsYouRows = mutableListOf<SortableAttentionRow>()
        val workingRows = mutableListOf<SortableAttentionRow>()
        val otherEntries = mutableListOf<AttentionEntryDto>()

        for (sess in sessions) {
            val approvals = snap.approvals[sess.id].orEmpty()
                .sortedWith(compareBy<ApprovalRequest> { it.createdAt }.thenBy { it.approvalId })
            val childSubagents = activeSubsByParent[sess.id].orEmpty()
            val subRollup = rollupParentActiveSubagents(activeSubsByParent, sess.id)
            var unreadApprovals = max(sess.unreadApprovals, approvals.size)
            if (subRollup.waitingApproval) {
                unreadApprovals += subRollup.approvalCount
            }
            val tl = snap.timelines[sess.id]
            val hasError = sess.status == ProtocolConstants.SESSION_ERROR
            val needsApproval = sess.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
                unreadApprovals > 0 ||
                subRollup.waitingApproval
            if (sess.ephemeral && !needsApproval) continue
            val pinned = sess.pinned && !sess.archived

            val lastCompletedIso = sess.lastCompletedAt?.trim()?.takeIf {
                it.isNotEmpty() && !it.startsWith("0001-01-01")
            }

            val wsRoot = resolveWorkspaceRoot(sess, projectMap, worktreeMap)
            val (additions, deletions) = resolveSessionDiffCounts(snap, sess, projectMap)

            val baseEntry = AttentionEntryDto(
                sessionId = sess.id,
                hostId = sess.hostId,
                projectId = sess.projectId,
                projectName = projectMap[sess.projectId]?.name?.ifBlank { hostNames[sess.hostId].orEmpty() }
                    ?: hostNames[sess.hostId].orEmpty(),
                title = sess.title.ifBlank { sess.id },
                harness = effectiveLastTurnHarness(sess),
                status = sess.status,
                sourceBranch = resolveSourceBranch(snap, sess, projectMap, worktreeMap),
                unreadApprovals = unreadApprovals,
                overlapCount = snap.overlapsForSession(sess.id).size,
                additions = additions,
                deletions = deletions,
                updatedAt = sess.updatedAt,
                lastCompletedAt = lastCompletedIso,
                unread = sess.unread,
                muted = sess.muted,
            )

            when {
                needsApproval -> {
                    var riskBoundary = ""
                    var reasonSummary = ""
                    val topApproval = approvals.firstOrNull()
                    if (topApproval != null) {
                        riskBoundary = LocalProtocolRules.classifyApprovalBoundary(topApproval, wsRoot)
                        reasonSummary = summarizeApprovalRequest(topApproval)
                    } else if (subRollup.waitingApproval) {
                        val waitingChild = childSubagents.firstOrNull { it.waitingApproval }
                        if (waitingChild != null) {
                            val childTop = snap.approvals[waitingChild.childSessionId].orEmpty()
                                .sortedWith(compareBy<ApprovalRequest> { it.createdAt }.thenBy { it.approvalId })
                                .firstOrNull()
                            if (childTop != null) {
                                val childWsRoot = snap.sessions[waitingChild.childSessionId]
                                    ?.let { resolveWorkspaceRoot(it, projectMap, worktreeMap) }
                                    ?: wsRoot
                                riskBoundary = LocalProtocolRules.classifyApprovalBoundary(childTop, childWsRoot)
                                reasonSummary = summarizeApprovalRequest(childTop)
                            } else if (waitingChild.title.isNotBlank()) {
                                reasonSummary = waitingChild.title.trim()
                            }
                        }
                    }
                    val waitMs = effectiveSessionWaitingSinceEpochMillis(sess, approvals, childSubagents)
                    needsYouRows += SortableAttentionRow(
                        entry = baseEntry.copy(
                            reasonKind = ProtocolConstants.ATTENTION_REASON_APPROVAL,
                            reasonSummary = reasonSummary,
                            riskBoundary = riskBoundary,
                            waitingSince = waitMs?.let(IsoTimeParser::formatEpochMillis),
                        ),
                        pinned = pinned,
                        isApproval = true,
                        sortEpochMs = waitMs,
                    )
                }
                hasError -> {
                    val waitMs = effectiveSessionWaitingSinceEpochMillis(sess, approvals, childSubagents)
                    needsYouRows += SortableAttentionRow(
                        entry = baseEntry.copy(
                            reasonKind = ProtocolConstants.ATTENTION_REASON_ERROR,
                            reasonSummary = tl?.lastError?.let {
                                it.error.message.ifBlank { it.error.errorCode }
                            }.orEmpty(),
                            waitingSince = waitMs?.let(IsoTimeParser::formatEpochMillis),
                        ),
                        pinned = pinned,
                        isApproval = false,
                        sortEpochMs = waitMs,
                    )
                }
                isSessionEffectivelyRunning(sess, tl) || subRollup.count > 0 -> {
                    val workMs = effectiveSessionWorkingSinceEpochMillis(sess, tl, childSubagents)
                    workingRows += SortableAttentionRow(
                        entry = baseEntry.copy(
                            workingSince = workMs?.let(IsoTimeParser::formatEpochMillis),
                        ),
                        pinned = pinned,
                        isApproval = false,
                        sortEpochMs = workMs,
                    )
                }
                else -> {
                    otherEntries += baseEntry
                }
            }
        }

        needsYouRows.sortWith(
            Comparator { a, b ->
                if (a.pinned != b.pinned) return@Comparator if (a.pinned) -1 else 1
                if (a.isApproval != b.isApproval) return@Comparator if (a.isApproval) -1 else 1
                val cmp = compareEpochAscNullLast(a.sortEpochMs, b.sortEpochMs)
                if (cmp != 0) cmp else a.entry.sessionId.compareTo(b.entry.sessionId)
            },
        )
        workingRows.sortWith(
            Comparator { a, b ->
                if (a.pinned != b.pinned) return@Comparator if (a.pinned) -1 else 1
                val cmp = compareEpochAscNullLast(a.sortEpochMs, b.sortEpochMs)
                if (cmp != 0) cmp else a.entry.sessionId.compareTo(b.entry.sessionId)
            },
        )

        val effReadyLimit = max(1, readyLimit)
        val ready = if (otherEntries.size <= effReadyLimit) {
            otherEntries
        } else {
            otherEntries.subList(0, effReadyLimit).toList()
        }
        val settled = if (otherEntries.size <= effReadyLimit) {
            emptyList()
        } else {
            otherEntries.subList(effReadyLimit, otherEntries.size).toList()
        }
        return AttentionBucketsDto(
            needsYou = needsYouRows.map { it.entry },
            working = workingRows.map { it.entry },
            ready = ready,
            settled = settled,
        )
    }

    fun validateLinearMerge(
        strategy: String,
        commitMessage: String,
        projectName: String = "",
        sessionTitle: String = "",
    ): MergeValidationResultDto {
        val defaultTitle = buildDefaultSquashCommitTitle(projectName, sessionTitle)
        val normalizedStrategy = strategy.trim().lowercase()
        if (normalizedStrategy == ProtocolConstants.MERGE_STRATEGY_REBASE_FF) {
            return MergeValidationResultDto(valid = true, errorCode = ProtocolConstants.MERGE_ERR_NONE, defaultTitle = defaultTitle)
        }
        val trimmed = commitMessage.trim()
        if (trimmed.isEmpty()) {
            return MergeValidationResultDto(valid = false, errorCode = ProtocolConstants.MERGE_ERR_EMPTY, defaultTitle = defaultTitle)
        }
        val firstLine = trimmed.lineSequence().firstOrNull().orEmpty()
        if (bareMergeRegex.containsMatchIn(firstLine)) {
            return MergeValidationResultDto(
                valid = false,
                errorCode = ProtocolConstants.MERGE_ERR_BARE_MERGE_TITLE,
                defaultTitle = defaultTitle,
            )
        }
        return MergeValidationResultDto(valid = true, errorCode = ProtocolConstants.MERGE_ERR_NONE, defaultTitle = defaultTitle)
    }

    fun rankWorktreeFiles(
        files: List<String>,
        modified: List<String>,
        query: String,
        limit: Int = DEFAULT_RANKED_FILES_LIMIT,
    ): List<RankedFileCandidateDto> {
        val effLimit = if (limit > 0) limit else DEFAULT_RANKED_FILES_LIMIT
        val modExact = HashSet<String>(modified.size * 2)
        val seenNorm = HashSet<String>(files.size + modified.size)
        val allPaths = ArrayList<String>(files.size + modified.size)

        fun addPath(raw: String, isMod: Boolean) {
            val p = raw.trim()
            if (p.isEmpty()) return
            val norm = p.replace('\\', '/').removePrefix("./")
            if (isMod) {
                modExact.add(p)
                modExact.add(norm)
            }
            if (seenNorm.add(norm)) {
                allPaths.add(norm)
            }
        }
        for (p in modified) addPath(p, true)
        for (p in files) addPath(p, false)

        val queryLower = query.trim().replace('\\', '/').removePrefix("./").lowercase()
        val candidates = ArrayList<RankedFileCandidateDto>(allPaths.size)
        for (norm in allPaths) {
            val score = scoreFileMatch(norm, queryLower) ?: continue
            val isMod = norm in modExact
            candidates += RankedFileCandidateDto(
                path = norm,
                modified = isMod,
                score = score,
            )
        }
        candidates.sortWith(
            compareByDescending<RankedFileCandidateDto> { it.modified }
                .thenByDescending { it.score }
                .thenBy { it.path },
        )
        return candidates.take(effLimit)
    }

    fun windowPlanSteps(
        steps: List<PlanStep>,
        maxUnwindowed: Int = DEFAULT_PLAN_MAX_UNWINDOWED,
        windowSize: Int = DEFAULT_PLAN_WINDOW_SIZE,
    ): List<PlanStep> {
        val maxU = if (maxUnwindowed > 0) maxUnwindowed else DEFAULT_PLAN_MAX_UNWINDOWED
        val winSize = if (windowSize > 0) windowSize else DEFAULT_PLAN_WINDOW_SIZE
        if (steps.size <= maxU) return steps

        var activeIdx = steps.indexOfFirst { it.status.trim().equals("in_progress", ignoreCase = true) }
        if (activeIdx < 0) {
            activeIdx = steps.indexOfFirst { it.status.trim().equals("pending", ignoreCase = true) }
        }
        if (activeIdx < 0) {
            activeIdx = steps.lastIndex
        }
        val clampedWindow = min(max(winSize, 1), steps.size)
        var start = activeIdx - clampedWindow / 2
        if (start < 0) start = 0
        val maxStart = steps.size - clampedWindow
        if (start > maxStart) start = maxStart
        return steps.subList(start, start + clampedWindow).toList()
    }

    fun computeLiveActivityState(snap: StateSnapshot): LiveActivitySnapshotDto =
        truncateLiveActivitySnapshot(projectLiveActivityState(snap))

    private fun projectLiveActivityState(snap: StateSnapshot): LiveActivitySnapshotDto {
        val projectMap = snap.projects.associateBy { it.id }
        val worktreeMap = snap.worktrees.values.flatten().associateBy { it.id }
        val hostNames = snap.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }

        val sessionPresent = snap.sessions.values
            .filter { it.id.isNotBlank() }
            .map { it.id }
            .toSet()

        val sessions = snap.sessions.values
            .filter { it.id.isNotBlank() && !it.archived && !it.muted }
            .sortedWith(
                compareByDescending<Session> { IsoTimeParser.parseEpochMillis(it.updatedAt) ?: 0L }
                    .thenBy { it.id },
            )

        val activeSubsByParent = buildActiveSubagentsByParent(snap)
        val waitingApprovalSessions = mutableListOf<Session>()
        val waitingInputSessions = mutableListOf<Session>()
        val waitingPhaseBySessionId = HashMap<String, String>()
        val runningSessions = mutableListOf<Session>()
        val bgWaitingSessions = mutableListOf<Session>()
        val errorSessions = mutableListOf<Session>()
        val idleSessions = mutableListOf<Session>()
        var totalApprovals = 0

        for (sess in sessions) {
            val sessApprovals = snap.approvals[sess.id].orEmpty()
                .sortedWith(compareBy<ApprovalRequest> { it.createdAt }.thenBy { it.approvalId })
            if (sess.ephemeral &&
                sess.status != ProtocolConstants.SESSION_WAITING_APPROVAL &&
                sessApprovals.isEmpty()
            ) {
                continue
            }
            var effectiveApprovals = max(sess.unreadApprovals, sessApprovals.size)
            val needsApproval = sess.status == ProtocolConstants.SESSION_WAITING_APPROVAL || effectiveApprovals > 0
            if (needsApproval) {
                if (effectiveApprovals == 0) effectiveApprovals = 1
                totalApprovals += effectiveApprovals
                val phase = if (sessApprovals.firstOrNull()?.isQuestion == true) {
                    ProtocolConstants.LIVE_PHASE_WAITING_INPUT
                } else {
                    ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL
                }
                waitingPhaseBySessionId[sess.id] = phase
                if (phase == ProtocolConstants.LIVE_PHASE_WAITING_INPUT) {
                    waitingInputSessions += sess
                } else {
                    waitingApprovalSessions += sess
                }
                continue
            }
            when {
                sess.status == ProtocolConstants.SESSION_ERROR -> errorSessions += sess
                isSessionEffectivelyRunning(sess, snap.timelines[sess.id]) -> runningSessions += sess
                else -> {
                    val rollup = rollupParentActiveSubagents(activeSubsByParent, sess.id)
                    when {
                        rollup.count > 0 && rollup.backgroundCount < rollup.count -> runningSessions += sess
                        rollup.count > 0 || resolveBackgroundActivitySummary(sess).active -> bgWaitingSessions += sess
                        else -> idleSessions += sess
                    }
                }
            }
        }
        val waitingSessions = waitingApprovalSessions + waitingInputSessions

        val orphanApprovals = mutableListOf<ApprovalRequest>()
        snap.approvals.forEach { (sid, list) ->
            if (sid !in sessionPresent && list.isNotEmpty()) {
                totalApprovals += list.size
                orphanApprovals += list
            }
        }
        orphanApprovals.sortWith(compareBy<ApprovalRequest> { it.createdAt }.thenBy { it.approvalId })

        val orphanSessionRows = mutableListOf<LiveActivityRowDto>()
        val seenOrphanSessions = HashSet<String>()
        for (req in orphanApprovals) {
            val sidKey = req.sessionId.trim()
            if (!seenOrphanSessions.add(sidKey)) continue
            val phase = if (req.isQuestion) {
                ProtocolConstants.LIVE_PHASE_WAITING_INPUT
            } else {
                ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL
            }
            orphanSessionRows += LiveActivityRowDto(
                sessionId = req.sessionId,
                title = summarizeApprovalRequest(req),
                phase = phase,
                updatedAtUnixMs = IsoTimeParser.parseEpochMillis(req.createdAt) ?: 0L,
            )
        }

        val attentionCount = waitingSessions.size + orphanSessionRows.size
        val activeCount = attentionCount + runningSessions.size + bgWaitingSessions.size
        val active = waitingSessions.isNotEmpty() || orphanApprovals.isNotEmpty() || runningSessions.isNotEmpty() || bgWaitingSessions.isNotEmpty()
        val liveStatus = when {
            waitingSessions.isNotEmpty() || orphanApprovals.isNotEmpty() -> ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL
            runningSessions.isNotEmpty() -> ProtocolConstants.LIVE_STATUS_RUNNING
            bgWaitingSessions.isNotEmpty() -> ProtocolConstants.LIVE_STATUS_WAITING_BACKGROUND
            errorSessions.isNotEmpty() -> ProtocolConstants.LIVE_STATUS_ERROR
            else -> ProtocolConstants.LIVE_STATUS_IDLE
        }

        fun sessionToRow(sess: Session, phase: String): LiveActivityRowDto {
            var rowMs = IsoTimeParser.parseEpochMillis(sess.updatedAt) ?: 0L
            if (phase == ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL || phase == ProtocolConstants.LIVE_PHASE_WAITING_INPUT) {
                val topAppr = snap.approvals[sess.id].orEmpty()
                    .sortedWith(compareBy<ApprovalRequest> { it.createdAt }.thenBy { it.approvalId })
                    .firstOrNull()
                if (topAppr != null) {
                    val apprMs = IsoTimeParser.parseEpochMillis(topAppr.createdAt) ?: 0L
                    if (apprMs > rowMs) rowMs = apprMs
                }
            }
            return LiveActivityRowDto(
                sessionId = sess.id,
                hostName = hostNames[sess.hostId] ?: sess.hostId,
                projectName = projectMap[sess.projectId]?.name?.trim().orEmpty(),
                title = sess.title,
                harness = sess.harness,
                phase = phase,
                updatedAtUnixMs = rowMs,
            )
        }

        val rows = buildList {
            if (active) {
                for (sess in waitingSessions) {
                    if (size >= MAX_LIVE_ACTIVITY_ROWS) break
                    val phase = waitingPhaseBySessionId[sess.id] ?: ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL
                    add(sessionToRow(sess, phase))
                }
                for (orphan in orphanSessionRows) {
                    if (size >= MAX_LIVE_ACTIVITY_ROWS) break
                    add(orphan)
                }
                for (sess in runningSessions) {
                    if (size >= MAX_LIVE_ACTIVITY_ROWS) break
                    add(sessionToRow(sess, ProtocolConstants.LIVE_PHASE_RUNNING))
                }
                for (sess in bgWaitingSessions) {
                    if (size >= MAX_LIVE_ACTIVITY_ROWS) break
                    add(sessionToRow(sess, ProtocolConstants.LIVE_PHASE_WAITING_BACKGROUND))
                }
            } else if (errorSessions.isNotEmpty()) {
                for (sess in errorSessions) {
                    if (size >= MAX_LIVE_ACTIVITY_ROWS) break
                    add(sessionToRow(sess, ProtocolConstants.LIVE_PHASE_FAILED))
                }
            } else if (idleSessions.isNotEmpty()) {
                add(sessionToRow(idleSessions.first(), ProtocolConstants.LIVE_PHASE_COMPLETED))
            }
        }
        val failedCount = rows.count { it.phase == ProtocolConstants.LIVE_PHASE_FAILED }
        val primaryPhase = rows.firstOrNull()?.phase ?: if (liveStatus == ProtocolConstants.LIVE_STATUS_ERROR) {
            ProtocolConstants.LIVE_PHASE_FAILED
        } else {
            ProtocolConstants.LIVE_PHASE_COMPLETED
        }

        if (waitingSessions.isEmpty() && orphanApprovals.isNotEmpty()) {
            val top = orphanApprovals.first()
            return LiveActivitySnapshotDto(
                active = true,
                sessionId = top.sessionId,
                status = ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL,
                pendingApprovalCount = totalApprovals,
                runningSessionCount = runningSessions.size,
                topApprovalBoundary = LocalProtocolRules.classifyApprovalBoundary(top, ""),
                topApprovalSummary = summarizeApprovalRequest(top),
                updatedAtUnixMs = IsoTimeParser.parseEpochMillis(top.createdAt) ?: 0L,
                rows = rows,
                activeCount = activeCount,
                attentionCount = attentionCount,
                failedCount = failedCount,
                primaryPhase = primaryPhase,
            )
        }

        val primary: Session = when {
            waitingSessions.isNotEmpty() -> waitingSessions.first()
            runningSessions.isNotEmpty() -> runningSessions.first()
            bgWaitingSessions.isNotEmpty() -> bgWaitingSessions.first()
            errorSessions.isNotEmpty() -> errorSessions.first()
            idleSessions.isNotEmpty() -> idleSessions.first()
            else -> return LiveActivitySnapshotDto(
                active = false,
                status = ProtocolConstants.LIVE_STATUS_IDLE,
                pendingApprovalCount = totalApprovals,
                runningSessionCount = 0,
                rows = rows,
                activeCount = activeCount,
                attentionCount = attentionCount,
                failedCount = failedCount,
                backgroundCount = bgWaitingSessions.size,
                primaryPhase = primaryPhase,
            )
        }
        val bgPrimarySum = if (liveStatus == ProtocolConstants.LIVE_STATUS_WAITING_BACKGROUND) {
            resolveBackgroundActivitySummary(primary)
        } else {
            BackgroundActivitySummary()
        }

        val planSteps = snap.plans[primary.id].orEmpty()
        val planDone = planSteps.count { it.status.trim().equals("done", ignoreCase = true) }
        val planCurrent = resolveCurrentPlanStepTitle(planSteps)

        var latestMs = IsoTimeParser.parseEpochMillis(primary.updatedAt) ?: 0L
        val primaryApprovals = snap.approvals[primary.id].orEmpty()
            .sortedWith(compareBy<ApprovalRequest> { it.createdAt }.thenBy { it.approvalId })
        var topBoundary = ""
        var topSummary = ""
        if (primaryApprovals.isNotEmpty()) {
            val top = primaryApprovals.first()
            val wsRoot = resolveWorkspaceRoot(primary, projectMap, worktreeMap)
            topBoundary = LocalProtocolRules.classifyApprovalBoundary(top, wsRoot)
            topSummary = summarizeApprovalRequest(top)
            val apprMs = IsoTimeParser.parseEpochMillis(top.createdAt) ?: 0L
            if (apprMs > latestMs) latestMs = apprMs
        }

        return LiveActivitySnapshotDto(
            active = active,
            sessionId = primary.id,
            hostName = hostNames[primary.hostId] ?: primary.hostId,
            projectName = projectMap[primary.projectId]?.name?.trim().orEmpty(),
            title = primary.title,
            harness = primary.harness,
            status = liveStatus,
            activeTool = resolveActiveToolForSession(snap, primary.id),
            planDone = planDone,
            planTotal = planSteps.size,
            planCurrentStep = planCurrent,
            pendingApprovalCount = totalApprovals,
            topApprovalBoundary = topBoundary,
            topApprovalSummary = topSummary,
            runningSessionCount = runningSessions.size,
            updatedAtUnixMs = latestMs,
            rows = rows,
            activeCount = activeCount,
            attentionCount = attentionCount,
            failedCount = failedCount,
            backgroundCount = bgWaitingSessions.size,
            backgroundKind = bgPrimarySum.primaryKind,
            backgroundStartedAtMs = bgPrimarySum.earliestStartedAtMs,
            primaryPhase = primaryPhase,
        )
    }

    private fun splitToolCalls(all: List<ToolCallState>): Pair<List<ToolCallState>, List<ToolCallState>> {
        val active = mutableListOf<ToolCallState>()
        val completed = mutableListOf<ToolCallState>()
        for (tc in all) {
            if (isToolCallActive(tc.status)) active += tc else completed += tc
        }
        return active to completed
    }

    private fun splitWorkLogs(entries: List<WorkLogPayload>): Triple<List<WorkLogPayload>, List<WorkLogPayload>, Boolean> {
        val pinned = mutableListOf<WorkLogPayload>()
        val regular = mutableListOf<WorkLogPayload>()
        var hasActive = false
        for (wl in entries) {
            if (isToolCallActive(wl.status)) hasActive = true
            if (wl.kind.trim().equals("subagent", ignoreCase = true) || wl.subagent != null) pinned += wl else regular += wl
        }
        return Triple(pinned, regular, hasActive)
    }

    internal fun normalizeNonNormalStopReason(raw: String): String =
        when (raw.trim().lowercase()) {
            "", "end_turn", "stop", "completed", "done", "normal", "ok", "success" -> ""
            "cancelled", "canceled", "aborted", "interrupted", "user_cancelled" -> "cancelled"
            "max_tokens", "length", "max_output_tokens", "token_limit" -> "max_tokens"
            "error", "failed", "failure", "refusal", "content_filter" -> "error"
            else -> ""
        }

    private fun <T> sortPositiveSeqSlots(items: List<T>, seqOf: (T) -> Long): List<T> {
        if (items.size <= 1) return items
        val out = items.toMutableList()
        val pos = ArrayList<Int>(items.size)
        val sequenced = ArrayList<T>(items.size)
        var allSeq = true
        for (i in out.indices) {
            if (seqOf(out[i]) > 0L) {
                pos.add(i)
                sequenced.add(out[i])
            } else {
                allSeq = false
            }
        }
        if (sequenced.size <= 1) return out
        if (allSeq) {
            return out.withIndex()
                .sortedWith(compareBy<IndexedValue<T>> { seqOf(it.value) }.thenBy { it.index })
                .map { it.value }
        }
        val sortedSeq = sequenced.withIndex()
            .sortedWith(compareBy<IndexedValue<T>> { seqOf(it.value) }.thenBy { it.index })
            .map { it.value }
        for (k in pos.indices) {
            out[pos[k]] = sortedSeq[k]
        }
        return out
    }

    private fun <T> sortTimestampAndSeqSlots(
        items: List<T>,
        tsOf: (T) -> Long,
        seqOf: (T) -> Long,
    ): List<T> {
        if (items.size <= 1) return items
        val out = items.toMutableList()
        var allTs = true
        var allSeq = true
        for (it in out) {
            if (tsOf(it) <= 0L) allTs = false
            if (seqOf(it) <= 0L) allSeq = false
        }
        val tsComparator = Comparator<IndexedValue<T>> { a, b ->
            val ta = tsOf(a.value)
            val tb = tsOf(b.value)
            if (ta != tb) return@Comparator ta.compareTo(tb)
            val sa = seqOf(a.value).let { if (it > 0L) it else Long.MAX_VALUE }
            val sb = seqOf(b.value).let { if (it > 0L) it else Long.MAX_VALUE }
            if (sa != sb) return@Comparator sa.compareTo(sb)
            a.index.compareTo(b.index)
        }
        if (allTs) {
            return out.withIndex().sortedWith(tsComparator).map { it.value }
        }
        if (allSeq) {
            return out.withIndex()
                .sortedWith(compareBy<IndexedValue<T>> { seqOf(it.value) }.thenBy { it.index })
                .map { it.value }
        }
        val tsPos = ArrayList<Int>()
        val withTs = ArrayList<T>()
        val seqPos = ArrayList<Int>()
        val withSeqOnly = ArrayList<T>()
        for (i in out.indices) {
            if (tsOf(out[i]) > 0L) {
                tsPos.add(i)
                withTs.add(out[i])
            } else if (seqOf(out[i]) > 0L) {
                seqPos.add(i)
                withSeqOnly.add(out[i])
            }
        }
        if (withTs.size > 1) {
            val sortedTs = withTs.withIndex().sortedWith(tsComparator).map { it.value }
            for (k in tsPos.indices) out[tsPos[k]] = sortedTs[k]
        }
        if (withSeqOnly.size > 1) {
            val sortedSeq = withSeqOnly.withIndex()
                .sortedWith(compareBy<IndexedValue<T>> { seqOf(it.value) }.thenBy { it.index })
                .map { it.value }
            for (k in seqPos.indices) out[seqPos[k]] = sortedSeq[k]
        }
        return out
    }

    internal fun parsePeerTurnTriggerDto(content: String, steered: Boolean = false): PeerTurnTriggerDto? {
        val trimmed = content.trim()
        if (trimmed.isEmpty()) return null
        if (trimmed.startsWith("[skein peer overlap]")) {
            val rest = trimmed.removePrefix("[skein peer overlap]")
            if (rest.isEmpty() || rest[0].isWhitespace()) {
                return PeerTurnTriggerDto(
                    kind = ProtocolConstants.PEER_MSG_ALERT,
                    body = rest.trim(),
                    steered = steered,
                    overlapNotice = true,
                )
            }
        }
        if (!trimmed.startsWith("<skein_peer_message")) return null
        val closeTagIdx = trimmed.indexOf('>')
        if (closeTagIdx < 0) return null
        val selfClosing = closeTagIdx > 0 && trimmed[closeTagIdx - 1] == '/'
        val attrStr = trimmed.substring("<skein_peer_message".length, if (selfClosing) closeTagIdx - 1 else closeTagIdx)
        val attrs = HashMap<String, String>()
        var p = 0
        while (p < attrStr.length) {
            while (p < attrStr.length && attrStr[p].isWhitespace()) p++
            val kStart = p
            while (p < attrStr.length && attrStr[p] != '=' && !attrStr[p].isWhitespace()) p++
            val key = attrStr.substring(kStart, p).trim().lowercase()
            while (p < attrStr.length && attrStr[p].isWhitespace()) p++
            if (p >= attrStr.length || attrStr[p] != '=') break
            p++
            while (p < attrStr.length && attrStr[p].isWhitespace()) p++
            if (p >= attrStr.length || (attrStr[p] != '"' && attrStr[p] != '\'')) break
            val q = attrStr[p++]
            val vStart = p
            while (p < attrStr.length && attrStr[p] != q) p++
            if (p >= attrStr.length) break
            val rawVal = attrStr.substring(vStart, p)
            p++
            if (key.isNotEmpty()) {
                attrs[key] = rawVal
                    .replace("&quot;", "\"")
                    .replace("&apos;", "'")
                    .replace("&lt;", "<")
                    .replace("&gt;", ">")
                    .replace("&amp;", "&")
            }
        }
        var inner = if (selfClosing) {
            if (closeTagIdx + 1 != trimmed.length) return null
            ""
        } else {
            val closeTag = "</skein_peer_message>"
            if (!trimmed.endsWith(closeTag)) return null
            val bodyStart = closeTagIdx + 1
            val bodyEnd = trimmed.length - closeTag.length
            if (bodyStart > bodyEnd) return null
            trimmed.substring(bodyStart, bodyEnd)
        }
        val artifacts = ArrayList<String>()
        var strippedReply = false
        var strippedArtifacts = false
        while (!strippedReply || !strippedArtifacts) {
            var changed = false
            if (!strippedReply) {
                val cut = cutTrailingXmlTag(inner, "reply_hint")
                if (cut != null) {
                    inner = cut.second
                    strippedReply = true
                    changed = true
                }
            }
            if (!strippedArtifacts) {
                val cut = cutTrailingXmlTag(inner, "artifacts")
                if (cut != null) {
                    inner = cut.second
                    cut.first.lineSequence().map { it.trim() }.filter { it.isNotEmpty() }.forEach { artifacts.add(it) }
                    strippedArtifacts = true
                    changed = true
                }
            }
            if (!changed) break
        }
        val kind = attrs["kind"].orEmpty().trim().ifEmpty { ProtocolConstants.PEER_MSG_INFO }
        return PeerTurnTriggerDto(
            messageId = attrs["id"].orEmpty().trim(),
            fromSessionId = attrs["from_session_id"].orEmpty().ifBlank { attrs["from"].orEmpty() }.trim(),
            fromTitle = attrs["from_title"].orEmpty().trim(),
            fromHarness = attrs["from_harness"].orEmpty().trim(),
            fromBranch = attrs["from_branch"].orEmpty().trim(),
            kind = kind,
            replyToId = attrs["reply_to"].orEmpty().ifBlank { attrs["reply_to_id"].orEmpty() }.trim(),
            body = inner.trim(),
            artifacts = artifacts,
            hopDepth = attrs["hop"].orEmpty().ifBlank { attrs["hop_depth"].orEmpty() }.toIntOrNull() ?: 0,
            steered = steered,
        )
    }

    private fun cutTrailingXmlTag(raw: String, tagName: String): Pair<String, String>? {
        val trimmedEnd = raw.trimEnd()
        val closeTag = "</$tagName>"
        if (!trimmedEnd.endsWith(closeTag)) return null
        val openTag = "<$tagName>"
        val openIdx = trimmedEnd.lastIndexOf(openTag)
        if (openIdx < 0) return null
        val inner = trimmedEnd.substring(openIdx + openTag.length, trimmedEnd.length - closeTag.length)
        val rest = trimmedEnd.substring(0, openIdx).trimEnd()
        return inner to rest
    }

    private fun synthesizePeerMessageFromTriggerDto(
        sessionId: String,
        msg: TimelineMessage,
        trigger: PeerTurnTriggerDto,
    ): PeerMessage = PeerMessage(
        id = trigger.messageId.ifBlank { msg.id.ifBlank { "trig-${msg.seq}" } },
        fromSessionId = trigger.fromSessionId,
        fromTitle = trigger.fromTitle,
        fromHarness = trigger.fromHarness,
        fromBranch = trigger.fromBranch,
        toSessionId = sessionId,
        kind = trigger.kind.ifBlank { ProtocolConstants.PEER_MSG_INFO },
        replyToId = trigger.replyToId,
        body = trigger.body,
        artifacts = trigger.artifacts,
        hopDepth = trigger.hopDepth,
        deliveredSeq = msg.seq,
        createdAt = msg.timestamp,
    )

    private fun resolvePeerDirectionWire(currentSessionId: String, pm: PeerMessage): String {
        val cur = currentSessionId.trim()
        val from = pm.fromSessionId.trim()
        val to = pm.toSessionId.trim()
        return when {
            cur.isNotEmpty() && from == cur -> if (to.isEmpty()) "broadcast_out" else "outgoing"
            to.isEmpty() -> "broadcast_in"
            else -> "incoming"
        }
    }

    private fun resolvePeerReplySummary(
        pm: PeerMessage,
        peersById: Map<String, PeerMessage>,
    ): Pair<String, String> {
        val replyId = pm.replyToId.trim()
        if (replyId.isEmpty()) return "" to ""
        val parent = peersById[replyId] ?: return "" to ""
        val sender = parent.fromTitle.trim().ifEmpty { parent.fromSessionId.trim() }
        val preview = parent.body.trim().replace(Regex("\\s+"), " ").take(72)
        return sender to preview
    }

    private fun summarizeDiffTotals(diff: DiffUpdatedPayload): Pair<Int, Int> {
        var add = 0
        var del = 0
        diff.files.forEach { f ->
            if (f.additions > 0) add += f.additions
            if (f.deletions > 0) del += f.deletions
        }
        if (add == 0 && diff.totalAdditions > 0) add = diff.totalAdditions
        if (del == 0 && diff.totalDeletions > 0) del = diff.totalDeletions
        return add to del
    }

    /**
     * Merges refreshed peer mailbox messages into the existing timeline cache by ID:
     * existing entries not returned by the host stay retained, matching IDs update in place,
     * new IDs are added, and the result is ordered by createdAt.
     */
    fun mergePeerMessages(
        existing: List<PeerMessage>,
        incoming: List<PeerMessage>,
    ): List<PeerMessage> {
        if (existing.isEmpty() && incoming.isEmpty()) return emptyList()
        val mergedById = LinkedHashMap<String, PeerMessage>(existing.size + incoming.size)
        existing.forEach { pm ->
            mergedById[peerMessageMergeKey(pm)] = pm
        }
        incoming.forEach { pm ->
            mergedById[peerMessageMergeKey(pm)] = pm
        }
        val sorted = mergedById.values.sortedWith(
            compareBy<PeerMessage> { IsoTimeParser.parseEpochMillis(it.createdAt) ?: Long.MAX_VALUE }
                .thenBy { it.deliveredSeq }
                .thenBy { it.id },
        )
        return if (sorted.size > MAX_MERGED_PEER_MESSAGES) sorted.takeLast(MAX_MERGED_PEER_MESSAGES) else sorted
    }

    private fun peerMessageMergeKey(pm: PeerMessage): String {
        val id = pm.id.trim()
        if (id.isNotEmpty()) return id
        return "seq:${pm.deliveredSeq}:${pm.createdAt}"
    }

    private fun truncateLiveActivitySnapshot(dto: LiveActivitySnapshotDto): LiveActivitySnapshotDto {
        val title = truncateLiveActivityField(dto.title)
        val activeTool = truncateLiveActivityField(dto.activeTool)
        val planCurrentStep = truncateLiveActivityField(dto.planCurrentStep)
        val topApprovalSummary = truncateLiveActivityField(dto.topApprovalSummary)
        var rowsChanged = false
        val rows = ArrayList<LiveActivityRowDto>(dto.rows.size)
        for (row in dto.rows) {
            val rowTitle = truncateLiveActivityField(row.title)
            if (rowTitle != row.title) {
                rowsChanged = true
                rows.add(row.copy(title = rowTitle))
            } else {
                rows.add(row)
            }
        }
        if (
            !rowsChanged &&
            title == dto.title &&
            activeTool == dto.activeTool &&
            planCurrentStep == dto.planCurrentStep &&
            topApprovalSummary == dto.topApprovalSummary
        ) {
            return dto
        }
        return dto.copy(
            title = title,
            activeTool = activeTool,
            planCurrentStep = planCurrentStep,
            topApprovalSummary = topApprovalSummary,
            rows = if (rowsChanged) rows else dto.rows,
        )
    }

    private fun truncateLiveActivityField(raw: String): String {
        val trimmed = raw.trim()
        if (utf16CodePointCount(trimmed) <= LIVE_ACTIVITY_TEXT_MAX_CODE_POINTS) return trimmed
        val end = offsetByCodePoints(trimmed, LIVE_ACTIVITY_TEXT_MAX_CODE_POINTS - 1)
        return trimmed.substring(0, end).trimEnd() + "…"
    }

    private fun utf16CodePointCount(value: String): Int {
        var count = 0
        var i = 0
        while (i < value.length) {
            val ch = value[i]
            if (ch.code in 0xD800..0xDBFF && i + 1 < value.length && value[i + 1].code in 0xDC00..0xDFFF) {
                i += 2
            } else {
                i += 1
            }
            count++
        }
        return count
    }

    private fun offsetByCodePoints(value: String, codePoints: Int): Int {
        var count = 0
        var i = 0
        while (i < value.length && count < codePoints) {
            val ch = value[i]
            if (ch.code in 0xD800..0xDBFF && i + 1 < value.length && value[i + 1].code in 0xDC00..0xDFFF) {
                i += 2
            } else {
                i += 1
            }
            count++
        }
        return i
    }

    private fun orderPeers(peers: List<PeerMessage>): List<PeerMessage> =
        sortTimestampAndSeqSlots(
            peers,
            tsOf = { IsoTimeParser.parseEpochMillis(it.createdAt) ?: 0L },
            seqOf = { it.deliveredSeq },
        )

    private fun peerBeforeNormal(pSeq: Long, pMs: Long, nSeq: Long, nMs: Long): Boolean {
        if (pMs > 0L && nMs > 0L && pMs != nMs) return pMs < nMs
        if (pSeq > 0L && nSeq > 0L && pSeq != nSeq) return pSeq < nSeq
        return false
    }

    private fun minPositiveSeq(a: Long, b: Long): Long = when {
        a > 0L && b > 0L -> min(a, b)
        a > 0L -> a
        else -> b
    }

    private fun earliestPositive(a: Long, b: Long): Long = when {
        a > 0L && b > 0L -> min(a, b)
        a > 0L -> a
        else -> b
    }

    private fun resolveSourceBranch(
        snap: StateSnapshot,
        sess: Session,
        projectMap: Map<String, Project>,
        worktreeMap: Map<String, WorktreeInfo>,
    ): String {
        if (projectMap[sess.projectId]?.isGit == false) return ""
        sess.sourceContext?.branch?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        worktreeMap[sess.worktreeId]?.branch?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        snap.peerPresences[sess.id]?.branch?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        projectMap[sess.projectId]?.defaultBranch?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        return ""
    }

    private fun resolveWorkspaceRoot(
        sess: Session,
        projectMap: Map<String, Project>,
        worktreeMap: Map<String, WorktreeInfo>,
    ): String {
        sess.sourceContext?.worktreePath?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        worktreeMap[sess.worktreeId]?.path?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        projectMap[sess.projectId]?.rootPath?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        sess.sourceContext?.repoRoot?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        return ""
    }

    private fun resolveSessionDiffCounts(
        snap: StateSnapshot,
        sess: Session,
        projectMap: Map<String, Project> = emptyMap(),
    ): Pair<Int, Int> {
        val project = projectMap[sess.projectId] ?: snap.projects.firstOrNull { it.id == sess.projectId }
        if (project?.isGit == false) return 0 to 0
        val diff = snap.diffs[sess.id] ?: snap.diffForWorktree(sess.worktreeId)
        if (diff != null) return summarizeDiffTotals(diff)
        return sess.additions to sess.deletions
    }

    private fun summarizeApprovalRequest(req: ApprovalRequest): String {
        if (req.isQuestion) {
            req.questions.firstOrNull { it.question.isNotBlank() }?.question?.trim()?.let { return it }
            req.questions.firstOrNull { it.header.isNotBlank() }?.header?.trim()?.let { return it }
            req.title.trim().takeIf { it.isNotEmpty() }?.let { return it }
            req.message.trim().takeIf { it.isNotEmpty() }?.let { return it }
        }
        req.command.trim().takeIf { it.isNotEmpty() }?.let { return it }
        req.filePath.trim().takeIf { it.isNotEmpty() }?.let { return it }
        req.filePaths.firstOrNull { it.isNotBlank() }?.trim()?.let { return it }
        req.reasonCode.trim().takeIf { it.isNotEmpty() }?.let { return it }
        return req.kind.trim()
    }

    private fun resolveActiveToolForSession(snap: StateSnapshot, sessionId: String): String {
        val tl = snap.timelines[sessionId]
        if (tl != null) {
            tl.toolCalls.lastOrNull { isToolCallActive(it.status) }?.let { tc ->
                if (tc.name.isNotBlank()) return tc.name.trim()
                if (tc.kind.isNotBlank()) return tc.kind.trim()
            }
            tl.workLog.lastOrNull { isToolCallActive(it.status) }?.let { wl ->
                if (wl.title.isNotBlank()) return wl.title.trim()
                if (wl.kind.isNotBlank()) return wl.kind.trim()
            }
        }
        return snap.peerPresences[sessionId]?.activeTool?.trim().orEmpty()
    }

    private fun resolveCurrentPlanStepTitle(steps: List<PlanStep>): String {
        steps.firstOrNull { it.status.trim().equals("in_progress", ignoreCase = true) }?.let { return it.title.trim() }
        steps.firstOrNull { it.status.trim().equals("pending", ignoreCase = true) }?.let { return it.title.trim() }
        steps.firstOrNull { it.status.trim().equals("failed", ignoreCase = true) }?.let { return it.title.trim() }
        return ""
    }

    private fun buildDefaultSquashCommitTitle(projectName: String, sessionTitle: String): String {
        val raw = projectName.trim().lowercase()
        val sb = StringBuilder(raw.length)
        var lastDash = false
        for (ch in raw) {
            val valid = (ch in 'a'..'z') || (ch in '0'..'9') || ch == '.' || ch == '_' || ch == '-'
            if (valid) {
                sb.append(ch)
                lastDash = false
            } else if (!lastDash) {
                sb.append('-')
                lastDash = true
            }
        }
        val scope = sb.toString().trim('-').ifEmpty { "workspace" }
        val summary = sessionTitle
            .replace("\r\n", "\n")
            .lineSequence()
            .map { it.trim() }
            .firstOrNull { it.isNotEmpty() }
            ?.take(72)
            .orEmpty()
            .ifEmpty { "update changes" }
        return "feat($scope): $summary"
    }

    private fun scoreFileMatch(normPath: String, queryLower: String): Int? {
        if (queryLower.isEmpty()) return 10
        val lower = normPath.lowercase()
        val isDir = lower.endsWith("/")
        val trimmed = lower.trimEnd('/')
        val base = trimmed.substringAfterLast('/')
        if (queryLower.endsWith("/")) {
            if (lower == queryLower) return 100
            if (isDir && "$base/" == queryLower) return 95
            if (lower.startsWith(queryLower)) {
                val rest = lower.removePrefix(queryLower).trimEnd('/')
                return if (rest.isNotEmpty() && !rest.contains('/')) 85 else 65
            }
            if (lower.contains(queryLower)) return 40
            var qi = 0
            for (ch in lower) {
                if (ch == queryLower[qi]) {
                    qi++
                    if (qi == queryLower.length) return 20
                }
            }
            return null
        }
        if (base == queryLower) return 100
        if (trimmed == queryLower) return 95
        if (base.startsWith(queryLower)) return 80
        if (base.contains(queryLower)) return 60
        if (lower.contains(queryLower)) return 40
        var qi = 0
        for (ch in lower) {
            if (ch == queryLower[qi]) {
                qi++
                if (qi == queryLower.length) return 20
            }
        }
        return null
    }
}
