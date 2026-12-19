package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.AttentionBucketsDto
import io.github.xinghe98.skein.protocol.AttentionEntryDto
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.LiveActivityRowDto
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.MergeValidationResultDto
import io.github.xinghe98.skein.protocol.PeerMessage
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
import io.github.xinghe98.skein.protocol.effectiveLastTurnHarness
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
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

    fun buildInterleavedTimeline(
        snap: StateSnapshot,
        sessionId: String,
    ): List<TimelineRenderItemDto> {
        val sess = snap.sessions[sessionId]
        val timeline = snap.timelines[sessionId] ?: return emptyList()
        val diff = sess?.worktreeId?.let { snap.diffForWorktree(it) } ?: snap.diffs[sessionId]
        val isRunning = sess?.status == ProtocolConstants.SESSION_RUNNING
        return buildInterleavedTimeline(
            timeline = timeline,
            sessionHarness = sess?.harness.orEmpty(),
            diff = diff,
            isSessionRunning = isRunning,
        )
    }

    fun buildInterleavedTimeline(
        timeline: SessionTimeline,
        sessionHarness: String,
        diff: DiffUpdatedPayload? = null,
        isSessionRunning: Boolean = false,
    ): List<TimelineRenderItemDto> {
        val orderedMessages = if (timeline.messages.size > 1 && timeline.messages.all { it.seq > 0L }) {
            timeline.messages.sortedBy { it.seq }
        } else {
            timeline.messages
        }
        val orderedThoughts = if (timeline.thoughts.size > 1 && timeline.thoughts.all { it.seq > 0L }) {
            timeline.thoughts.sortedBy { it.seq }
        } else {
            timeline.thoughts
        }
        val orderedTools = if (timeline.toolCalls.size > 1 && timeline.toolCalls.all { it.seq > 0L }) {
            timeline.toolCalls.sortedBy { it.seq }
        } else {
            timeline.toolCalls
        }

        val thoughtsByTurn = LinkedHashMap<String, MutableList<ThoughtBlock>>()
        val unkeyedThoughts = mutableListOf<ThoughtBlock>()
        for (tb in orderedThoughts) {
            if (tb.turnId.isNotBlank()) {
                thoughtsByTurn.getOrPut(tb.turnId) { mutableListOf() }.add(tb)
            } else {
                unkeyedThoughts.add(tb)
            }
        }

        val toolsByTurn = LinkedHashMap<String, MutableList<ToolCallState>>()
        val unkeyedTools = mutableListOf<ToolCallState>()
        for (tc in orderedTools) {
            if (tc.turnId.isNotBlank()) {
                toolsByTurn.getOrPut(tc.turnId) { mutableListOf() }.add(tc)
            } else {
                unkeyedTools.add(tc)
            }
        }

        val (pinnedSubagents, regularWorkLogs, hasActiveWorkLog) = splitWorkLogs(timeline.workLog)
        val hasAssistantTurnForId = orderedMessages
            .filter { it.role == ProtocolConstants.ROLE_ASSISTANT && it.turnId.isNotBlank() }
            .map { it.turnId }
            .toSet()

        val lastAssistantIndex = orderedMessages.indexOfLast { it.role == ProtocolConstants.ROLE_ASSISTANT }
        val lastUserIndex = orderedMessages.indexOfLast { it.role == ProtocolConstants.ROLE_USER }
        val hasTrailingUserWithoutAssistant = lastUserIndex > lastAssistantIndex

        data class IndexedEntry(val item: TimelineRenderItemDto, val seq: Long, val epochMs: Long)

        val entries = mutableListOf<IndexedEntry>()
        val consumedThoughtTurns = mutableSetOf<String>()
        val consumedToolTurns = mutableSetOf<String>()
        var workLogAttached = false

        orderedMessages.forEachIndexed { idx, msg ->
            val ts = IsoTimeParser.parseEpochMillis(msg.timestamp) ?: 0L
            when (msg.role) {
                ProtocolConstants.ROLE_USER -> {
                    val key = if (msg.id.isNotBlank()) "user-${msg.id}" else "user-$idx-${msg.seq}"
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
                    // If this user turn has thoughts/tools with matching turnId and no assistant msg yet,
                    // emit a synthetic streaming placeholder right after the user turn!
                    if (msg.turnId.isNotBlank() && msg.turnId !in hasAssistantTurnForId) {
                        val turnThoughts = thoughtsByTurn[msg.turnId].orEmpty()
                        val turnTools = toolsByTurn[msg.turnId].orEmpty()
                        val attachWorkLogsHere = idx == lastUserIndex && hasTrailingUserWithoutAssistant && !workLogAttached &&
                            (pinnedSubagents.isNotEmpty() || regularWorkLogs.isNotEmpty())
                        if (turnThoughts.isNotEmpty() || turnTools.isNotEmpty() || attachWorkLogsHere) {
                            consumedThoughtTurns += msg.turnId
                            consumedToolTurns += msg.turnId
                            val (activeTools, completedTools) = splitToolCalls(turnTools)
                            val wlPinned = if (attachWorkLogsHere) pinnedSubagents else emptyList()
                            val wlReg = if (attachWorkLogsHere) regularWorkLogs else emptyList()
                            if (attachWorkLogsHere) workLogAttached = true
                            val streaming = (isSessionRunning && timeline.turns[msg.turnId.trim()]?.completed != true) ||
                                turnThoughts.any { !it.completed } ||
                                activeTools.isNotEmpty() ||
                                (attachWorkLogsHere && hasActiveWorkLog)
                            val anchorSeq = minPositiveSeq(
                                turnThoughts.firstOrNull { it.seq > 0L }?.seq ?: 0L,
                                turnTools.firstOrNull { it.seq > 0L }?.seq ?: 0L,
                            ).let { if (it > 0L) it else msg.seq }
                            entries += IndexedEntry(
                                item = TimelineRenderItemDto(
                                    key = "assistant-placeholder-${msg.turnId}",
                                    kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                                    turnId = msg.turnId,
                                    harness = sessionHarness,
                                    thoughts = turnThoughts,
                                    toolCalls = turnTools,
                                    activeToolCalls = activeTools,
                                    completedToolCalls = completedTools,
                                    pinnedSubagents = wlPinned,
                                    regularWorkLogs = wlReg,
                                    isStreaming = streaming,
                                    isSyntheticPlaceholder = true,
                                ),
                                seq = anchorSeq,
                                epochMs = ts,
                            )
                        }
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
                    val isLatestAssistant = idx == lastAssistantIndex
                    val turnThoughts = buildList {
                        if (msg.turnId.isNotBlank()) {
                            thoughtsByTurn[msg.turnId]?.let {
                                addAll(it)
                                consumedThoughtTurns += msg.turnId
                            }
                        }
                        if (isLatestAssistant && !hasTrailingUserWithoutAssistant) {
                            addAll(unkeyedThoughts)
                        }
                    }
                    val turnTools = buildList {
                        if (msg.turnId.isNotBlank()) {
                            toolsByTurn[msg.turnId]?.let {
                                addAll(it)
                                consumedToolTurns += msg.turnId
                            }
                        }
                        if (isLatestAssistant && !hasTrailingUserWithoutAssistant) {
                            addAll(unkeyedTools)
                        }
                    }
                    val attachWorkLogs = isLatestAssistant && !hasTrailingUserWithoutAssistant && !workLogAttached
                    val wlPinned = if (attachWorkLogs) pinnedSubagents else emptyList()
                    val wlReg = if (attachWorkLogs) regularWorkLogs else emptyList()
                    if (attachWorkLogs) workLogAttached = true

                    val (activeTools, completedTools) = splitToolCalls(turnTools)
                    val streaming = msg.streaming ||
                        turnThoughts.any { !it.completed } ||
                        activeTools.isNotEmpty() ||
                        (attachWorkLogs && hasActiveWorkLog)

                    val key = if (msg.id.isNotBlank()) "asst-${msg.id}" else "asst-$idx-${msg.seq}"
                    val effectiveSeq = if (msg.lastSeq > msg.seq) msg.lastSeq else msg.seq
                    val updatedTsMs = IsoTimeParser.parseEpochMillis(msg.updatedAt) ?: 0L
                    val effectiveTsMs = if (updatedTsMs > ts) updatedTsMs else ts
                    entries += IndexedEntry(
                        item = TimelineRenderItemDto(
                            key = key,
                            kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                            turnId = msg.turnId,
                            harness = msg.harness.ifBlank { sessionHarness },
                            message = msg,
                            thoughts = turnThoughts,
                            toolCalls = turnTools,
                            activeToolCalls = activeTools,
                            completedToolCalls = completedTools,
                            pinnedSubagents = wlPinned,
                            regularWorkLogs = wlReg,
                            isStreaming = streaming,
                        ),
                        seq = effectiveSeq,
                        epochMs = effectiveTsMs,
                    )
                }
            }
        }

        // Remaining unconsumed thoughts/tools/worklogs become trailing synthetic placeholder
        val orphanThoughts = buildList {
            thoughtsByTurn.forEach { (tid, list) ->
                if (tid !in consumedThoughtTurns) addAll(list)
            }
            if (hasTrailingUserWithoutAssistant || lastAssistantIndex < 0) {
                addAll(unkeyedThoughts)
            }
        }
        val orphanTools = buildList {
            toolsByTurn.forEach { (tid, list) ->
                if (tid !in consumedToolTurns) addAll(list)
            }
            if (hasTrailingUserWithoutAssistant || lastAssistantIndex < 0) {
                addAll(unkeyedTools)
            }
        }
        val orphanPinned = if (!workLogAttached) pinnedSubagents else emptyList()
        val orphanRegular = if (!workLogAttached) regularWorkLogs else emptyList()
        if (orphanThoughts.isNotEmpty() || orphanTools.isNotEmpty() || orphanPinned.isNotEmpty() || orphanRegular.isNotEmpty()) {
            val (activeTools, completedTools) = splitToolCalls(orphanTools)
            val turnId = orphanThoughts.firstOrNull { it.turnId.isNotBlank() }?.turnId
                ?: orphanTools.firstOrNull { it.turnId.isNotBlank() }?.turnId
                ?: "turn-live"
            val seq = minPositiveSeq(
                orphanThoughts.firstOrNull { it.seq > 0L }?.seq ?: 0L,
                orphanTools.firstOrNull { it.seq > 0L }?.seq ?: 0L,
            )
            val ts = earliestPositive(
                orphanThoughts.firstOrNull()?.timestamp?.let(IsoTimeParser::parseEpochMillis) ?: 0L,
                orphanTools.firstOrNull()?.timestamp?.let(IsoTimeParser::parseEpochMillis) ?: 0L,
            )
            val sessionLiveFallback = isSessionRunning &&
                (turnId == "turn-live" || timeline.turns[turnId.trim()]?.completed != true)
            entries += IndexedEntry(
                item = TimelineRenderItemDto(
                    key = "assistant-placeholder-$turnId",
                    kind = ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN,
                    turnId = turnId,
                    harness = sessionHarness,
                    thoughts = orphanThoughts,
                    toolCalls = orphanTools,
                    activeToolCalls = activeTools,
                    completedToolCalls = completedTools,
                    pinnedSubagents = orphanPinned,
                    regularWorkLogs = orphanRegular,
                    isStreaming = sessionLiveFallback || orphanThoughts.any { !it.completed } || activeTools.isNotEmpty() || hasActiveWorkLog,
                    isSyntheticPlaceholder = true,
                ),
                seq = seq,
                epochMs = ts,
            )
        }

        // Attach diff summary counters to the latest assistant turn block
        if (diff != null && (diff.files.isNotEmpty() || diff.totalAdditions > 0 || diff.totalDeletions > 0)) {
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

        // Attach per-turn token throughput and total token metrics to the final
        // assistant render item of each turn so multi-segment turns do not duplicate badges.
        val lastAssistantByTurn = HashMap<String, Int>()
        entries.forEachIndexed { idx, entry ->
            if (entry.item.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN) {
                val tid = entry.item.turnId.trim()
                if (tid.isNotEmpty()) {
                    lastAssistantByTurn[tid] = idx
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
            val metrics = TurnMetricsFallback.computeTurnMetrics(
                harness = item.harness,
                summary = summary,
                message = item.message,
                thoughts = item.thoughts,
                isStreaming = item.isStreaming,
            )
            if (metrics != null) {
                entries[idx] = entry.copy(item = item.copy(turnMetrics = metrics))
            }
        }

        // Two-pointer merge peer messages chronologically / by delivered_seq
        val ephemeralSubagentChildIds = ephemeralSubagentCardChildIds(timeline.workLog)
        val orderedPeers = orderPeers(timeline.peerMessages).filterNot { pm ->
            isSubsumedEphemeralSpawnPeerMessage(timeline.sessionId, pm, ephemeralSubagentChildIds)
        }
        val merged = mutableListOf<TimelineRenderItemDto>()
        var ei = 0
        var pi = 0
        while (ei < entries.size && pi < orderedPeers.size) {
            val peer = orderedPeers[pi]
            val pTs = IsoTimeParser.parseEpochMillis(peer.createdAt) ?: 0L
            val entry = entries[ei]
            if (peerBeforeNormal(peer.deliveredSeq, pTs, entry.seq, entry.epochMs)) {
                merged += TimelineRenderItemDto(
                    key = "peer-${peer.id.ifBlank { pi.toString() }}",
                    kind = ProtocolConstants.TIMELINE_KIND_PEER,
                    peerMessage = peer,
                )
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
        while (pi < orderedPeers.size) {
            val peer = orderedPeers[pi]
            merged += TimelineRenderItemDto(
                key = "peer-${peer.id.ifBlank { pi.toString() }}",
                kind = ProtocolConstants.TIMELINE_KIND_PEER,
                peerMessage = peer,
            )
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
        // When a confirmed non-steered user turn is at tail and the session is running with no
        // assistant/thought/tool chunk yet, project an immediate streaming thinking placeholder.
        if (isSessionRunning && timeline.lastError == null && timeline.optimistic.isEmpty() && merged.isNotEmpty()) {
            val last = merged.last()
            val lastMsg = last.message
            if (last.kind == ProtocolConstants.TIMELINE_KIND_USER && lastMsg != null && !lastMsg.steered) {
                val turnId = lastMsg.turnId.trim()
                val turnDone = turnId.isNotEmpty() && timeline.turns[turnId]?.completed == true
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
            }
        }
        timeline.lastError?.let { err ->
            merged += TimelineRenderItemDto(
                key = "session-error-${err.error.errorCode.ifBlank { "err" }}",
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
        val needsYou = mutableListOf<AttentionEntryDto>()
        val working = mutableListOf<AttentionEntryDto>()
        val ready = mutableListOf<AttentionEntryDto>()
        val settled = mutableListOf<AttentionEntryDto>()

        for (sess in sessions) {
            val approvals = snap.approvals[sess.id].orEmpty()
                .sortedWith(compareBy<ApprovalRequest> { it.createdAt }.thenBy { it.approvalId })
            val unreadApprovals = max(sess.unreadApprovals, approvals.size)
            val tl = snap.timelines[sess.id]
            val hasError = sess.status == ProtocolConstants.SESSION_ERROR || tl?.lastError != null
            val needsApproval = sess.status == ProtocolConstants.SESSION_WAITING_APPROVAL || unreadApprovals > 0
            if (sess.ephemeral && !needsApproval) continue
            val subRollup = rollupParentActiveSubagents(activeSubsByParent, sess.id)

            val wsRoot = resolveWorkspaceRoot(sess, projectMap, worktreeMap)
            val topApproval = approvals.firstOrNull()
            val boundary = topApproval?.let { LocalProtocolRules.classifyApprovalBoundary(it, wsRoot) }.orEmpty()
            val (additions, deletions) = resolveSessionDiffCounts(snap, sess)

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
            )

            when {
                needsApproval -> {
                    needsYou += baseEntry.copy(
                        reasonKind = ProtocolConstants.ATTENTION_REASON_APPROVAL,
                        reasonSummary = topApproval?.let(::summarizeApprovalRequest).orEmpty(),
                        riskBoundary = boundary,
                    )
                }
                hasError -> {
                    needsYou += baseEntry.copy(
                        reasonKind = ProtocolConstants.ATTENTION_REASON_ERROR,
                        reasonSummary = tl?.lastError?.let {
                            it.error.message.ifBlank { it.error.errorCode }
                        }.orEmpty(),
                    )
                }
                isSessionEffectivelyRunning(sess, tl) || subRollup.count > 0 -> {
                    working += baseEntry
                }
                else -> {
                    if (ready.size < max(1, readyLimit)) {
                        ready += baseEntry
                    } else {
                        settled += baseEntry
                    }
                }
            }
        }
        return AttentionBucketsDto(
            needsYou = needsYou,
            working = working,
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
        val modifiedSet = modified.map { it.replace('\\', '/') }.toSet()
        val queryLower = query.trim().lowercase()
        val candidates = mutableListOf<RankedFileCandidateDto>()
        val seen = HashSet<String>()
        for (raw in files) {
            val norm = raw.trim().replace('\\', '/')
            if (norm.isEmpty() || !seen.add(norm)) continue
            val score = scoreFileMatch(norm, queryLower) ?: continue
            val isMod = norm in modifiedSet
            candidates += RankedFileCandidateDto(
                path = norm,
                modified = isMod,
                score = if (isMod) score + 50 else score,
            )
        }
        candidates.sortWith(
            compareByDescending<RankedFileCandidateDto> { it.modified }
                .thenByDescending { it.score }
                .thenBy { it.path },
        )
        val effLimit = if (limit > 0) limit else DEFAULT_RANKED_FILES_LIMIT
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

    fun computeLiveActivityState(snap: StateSnapshot): LiveActivitySnapshotDto {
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
                isSessionEffectivelyRunning(sess, snap.timelines[sess.id]) ||
                    rollupParentActiveSubagents(activeSubsByParent, sess.id).count > 0 -> runningSessions += sess
                else -> idleSessions += sess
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
        val activeCount = attentionCount + runningSessions.size
        val active = waitingSessions.isNotEmpty() || orphanApprovals.isNotEmpty() || runningSessions.isNotEmpty()
        val liveStatus = when {
            waitingSessions.isNotEmpty() || orphanApprovals.isNotEmpty() -> ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL
            runningSessions.isNotEmpty() -> ProtocolConstants.LIVE_STATUS_RUNNING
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
                primaryPhase = primaryPhase,
            )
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
            if (wl.kind.trim().equals("subagent", ignoreCase = true)) pinned += wl else regular += wl
        }
        return Triple(pinned, regular, hasActive)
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

    private fun orderPeers(peers: List<PeerMessage>): List<PeerMessage> {
        if (peers.size <= 1) return peers
        return peers.sortedWith(
            compareBy<PeerMessage> { IsoTimeParser.parseEpochMillis(it.createdAt) ?: Long.MAX_VALUE }
                .thenBy { it.deliveredSeq }
                .thenBy { it.id },
        )
    }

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

    private fun resolveSessionDiffCounts(snap: StateSnapshot, sess: Session): Pair<Int, Int> {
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
        val base = lower.substringAfterLast('/')
        if (base == queryLower) return 100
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
