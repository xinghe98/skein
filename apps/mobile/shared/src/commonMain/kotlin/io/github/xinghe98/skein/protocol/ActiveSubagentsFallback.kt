package io.github.xinghe98.skein.protocol

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/**
 * Deduplicated, actively running or approval-waiting child subagent / colleague
 * spawned from a parent session. Unifies live daemon child sessions (including
 * ephemeral cross-harness spawns via `peer.spawn`) with in-harness subagent
 * WorkLog / ToolCall entries so mobile UIs can keep a calm, pinned visibility
 * tray above the composer and roll up parent working status in the Sessions list
 * without conflating parent turn execution with child work.
 *
 * Pure KMP 1:1 mirror of Go Layer 1 `internal/client/active_subagents.go`.
 */
@Serializable
data class ActiveSubagentItem(
    val id: String = "",
    @SerialName("child_session_id") val childSessionId: String = "",
    @SerialName("host_id") val hostId: String = "",
    val title: String = "",
    val harness: String = "",
    val model: String = "",
    @SerialName("reasoning_effort") val reasoningEffort: String = "",
    val role: String = "",
    val ephemeral: Boolean = false,
    @SerialName("waiting_approval") val waitingApproval: Boolean = false,
    @SerialName("pending_approval_count") val pendingApprovalCount: Int = 0,
    @SerialName("background_waiting") val backgroundWaiting: Boolean = false,
    @SerialName("activity_detail") val activityDetail: String = "",
    @SerialName("started_at_ms") val startedAtMs: Long = 0L,
    @SerialName("updated_at_ms") val updatedAtMs: Long = 0L,
    @SerialName("source_item_id") val sourceItemId: String = "",
)

/**
 * Compact status rollup summarizing active subagent state for one parent session.
 * Mirrors Go Layer 1 `client.ParentActiveSubagentRollup`.
 */
data class ParentActiveSubagentRollup(
    val count: Int = 0,
    val backgroundCount: Int = 0,
    val waitingApproval: Boolean = false,
    val approvalCount: Int = 0,
)

/**
 * Scans [sessions], [timelines], [approvals], and [peerPresences] once and returns
 * every parent session's deduplicated active subagent list (cross-harness child
 * sessions + active in-harness subagent timeline entries), deterministically ordered
 * with approval-waiting items first.
 */
fun buildActiveSubagentsByParent(
    sessions: List<Session>,
    timelines: Map<String, SessionTimeline>,
    approvals: List<ApprovalRequest>,
    peerPresences: Map<String, PeerPresence>,
): Map<String, List<ActiveSubagentItem>> {
    val allSessions = LinkedHashMap<String, Session>(sessions.size)
    val childrenByParent = HashMap<String, MutableList<Session>>()
    val parentIds = LinkedHashSet<String>(sessions.size)

    for (raw in sessions) {
        val sid = raw.id.trim()
        if (sid.isEmpty()) continue
        val sess = if (sid == raw.id) raw else raw.copy(id = sid)
        allSessions[sid] = sess
    }

    for (sess in allSessions.values) {
        if (!sess.archived) {
            parentIds.add(sess.id)
        }
        val pid = sess.parentSessionId.trim()
        if (pid.isNotEmpty() && pid != sess.id) {
            childrenByParent.getOrPut(pid) { mutableListOf() }.add(sess)
            parentIds.add(pid)
        }
    }

    val approvalsBySession = groupApprovalsBySessionId(approvals)
    val out = LinkedHashMap<String, List<ActiveSubagentItem>>()
    for (pid in parentIds) {
        val parentSess = allSessions[pid]
        if (parentSess != null && parentSess.archived) {
            continue
        }
        val items = resolveActiveSubagentsWithIndex(
            allSessions = allSessions,
            timelines = timelines,
            approvalsBySession = approvalsBySession,
            peerPresences = peerPresences,
            children = childrenByParent[pid].orEmpty(),
            parentId = pid,
        )
        if (items.isNotEmpty()) {
            out[pid] = items
        }
    }
    return out
}

/**
 * Convenience [StateSnapshot] overload mirroring Go `client.BuildActiveSubagentsByParent`.
 */
fun buildActiveSubagentsByParent(snap: StateSnapshot): Map<String, List<ActiveSubagentItem>> {
    val allSessions = LinkedHashMap<String, Session>(snap.sessions.size)
    val childrenByParent = HashMap<String, MutableList<Session>>()
    val parentIds = LinkedHashSet<String>(snap.sessions.size)

    for ((mapKey, raw) in snap.sessions) {
        val sid = raw.id.trim().ifEmpty { mapKey.trim() }
        if (sid.isEmpty()) continue
        val sess = if (sid == raw.id) raw else raw.copy(id = sid)
        allSessions[sid] = sess
    }

    for (sess in allSessions.values) {
        if (!sess.archived) {
            parentIds.add(sess.id)
        }
        val pid = sess.parentSessionId.trim()
        if (pid.isNotEmpty() && pid != sess.id) {
            childrenByParent.getOrPut(pid) { mutableListOf() }.add(sess)
            parentIds.add(pid)
        }
    }

    val approvalsBySession = normalizeApprovalMap(snap.approvals)
    val out = LinkedHashMap<String, List<ActiveSubagentItem>>()
    for (pid in parentIds) {
        val parentSess = allSessions[pid]
        if (parentSess != null && parentSess.archived) {
            continue
        }
        val items = resolveActiveSubagentsWithIndex(
            allSessions = allSessions,
            timelines = snap.timelines,
            approvalsBySession = approvalsBySession,
            peerPresences = snap.peerPresences,
            children = childrenByParent[pid].orEmpty(),
            parentId = pid,
        )
        if (items.isNotEmpty()) {
            out[pid] = items
        }
    }
    return out
}

/**
 * Returns the deduplicated list of currently active (running or approval-waiting)
 * subagents belonging to [parentId].
 */
fun resolveActiveSubagentsForParent(
    parentId: String,
    sessions: List<Session>,
    timelines: Map<String, SessionTimeline>,
    approvals: List<ApprovalRequest>,
    peerPresences: Map<String, PeerPresence>,
): List<ActiveSubagentItem> {
    val pid = parentId.trim()
    if (pid.isEmpty()) return emptyList()

    val allSessions = LinkedHashMap<String, Session>(sessions.size)
    for (raw in sessions) {
        val sid = raw.id.trim()
        if (sid.isEmpty()) continue
        allSessions[sid] = if (sid == raw.id) raw else raw.copy(id = sid)
    }
    val parentSess = allSessions[pid]
    if (parentSess != null && parentSess.archived) {
        return emptyList()
    }
    val children = allSessions.values.filter { sess ->
        sess.parentSessionId.trim() == pid && sess.id != pid
    }
    return resolveActiveSubagentsWithIndex(
        allSessions = allSessions,
        timelines = timelines,
        approvalsBySession = groupApprovalsBySessionId(approvals),
        peerPresences = peerPresences,
        children = children,
        parentId = pid,
    )
}

/**
 * Convenience [StateSnapshot] overload mirroring Go `client.ResolveActiveSubagentsForParent`.
 */
fun resolveActiveSubagentsForParent(
    snap: StateSnapshot,
    parentId: String,
): List<ActiveSubagentItem> {
    val pid = parentId.trim()
    if (pid.isEmpty()) return emptyList()

    val allSessions = LinkedHashMap<String, Session>(snap.sessions.size)
    for ((mapKey, raw) in snap.sessions) {
        val sid = raw.id.trim().ifEmpty { mapKey.trim() }
        if (sid.isEmpty()) continue
        allSessions[sid] = if (sid == raw.id) raw else raw.copy(id = sid)
    }
    val parentSess = allSessions[pid]
    if (parentSess != null && parentSess.archived) {
        return emptyList()
    }
    val children = allSessions.values.filter { sess ->
        sess.parentSessionId.trim() == pid && sess.id != pid
    }
    return resolveActiveSubagentsWithIndex(
        allSessions = allSessions,
        timelines = snap.timelines,
        approvalsBySession = normalizeApprovalMap(snap.approvals),
        peerPresences = snap.peerPresences,
        children = children,
        parentId = pid,
    )
}

/**
 * Computes a compact status rollup for [parentId] from a precomputed
 * [buildActiveSubagentsByParent] map.
 */
fun rollupParentActiveSubagents(
    activeByParent: Map<String, List<ActiveSubagentItem>>,
    parentId: String,
): ParentActiveSubagentRollup {
    val items = activeByParent[parentId.trim()].orEmpty()
    if (items.isEmpty()) return ParentActiveSubagentRollup()
    var backgroundCount = 0
    var waitingApproval = false
    var approvalCount = 0
    for (it in items) {
        if (it.backgroundWaiting) {
            backgroundCount++
        }
        if (it.waitingApproval) {
            waitingApproval = true
            approvalCount += if (it.pendingApprovalCount > 0) it.pendingApprovalCount else 1
        }
    }
    return ParentActiveSubagentRollup(
        count = items.size,
        backgroundCount = backgroundCount,
        waitingApproval = waitingApproval,
        approvalCount = approvalCount,
    )
}

private fun resolveActiveSubagentsWithIndex(
    allSessions: Map<String, Session>,
    timelines: Map<String, SessionTimeline>,
    approvalsBySession: Map<String, List<ApprovalRequest>>,
    peerPresences: Map<String, PeerPresence>,
    children: List<Session>,
    parentId: String,
): List<ActiveSubagentItem> {
    val parentTL = timelines[parentId]
    val parentSess = allSessions[parentId]
    val parentRunning = parentSess != null && isSessionEffectivelyRunning(parentSess, parentTL)
    val latestTurn = resolveLatestTimelineTurn(parentTL)
    // Pre-index parent subagent ActivityItems by childSessionId so live child sessions
    // can inherit rich title/model/role/source-item metadata without duplicating rows.
    // Prefer canonical parentTL.activitySummary over recomputing from toolCalls/workLog
    // so mobile-compacted snapshots (whose toolCalls have stripped input/output) preserve
    // full colleague metadata and phase.
    val parentSubagentItems = ArrayList<ActivityItem>()
    val parentByChildId = HashMap<String, ActivityItem>()
    if (parentTL != null) {
        val summary = when {
            parentTL.activitySummary != null && parentTL.activitySummary.items.isNotEmpty() ->
                parentTL.activitySummary
            parentTL.toolCalls.isNotEmpty() || parentTL.workLog.isNotEmpty() ->
                ActivitySummaryFallback.summarize(parentTL.toolCalls, parentTL.workLog)
            else -> ActivitySummary()
        }
        for (item in summary.items) {
            if (item.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) continue
            parentSubagentItems.add(item)
            val cid = item.collab?.childSessionId?.trim().orEmpty()
            if (cid.isNotEmpty()) {
                val prev = parentByChildId[cid]
                if (prev == null || (item.active && !prev.active) || item.seq > prev.seq) {
                    parentByChildId[cid] = item
                }
            }
        }
    }

    val byKey = LinkedHashMap<String, ActiveSubagentItem>()
    val settledChildIds = HashSet<String>()

    // 1. Authoritative live child sessions.
    for (child in children) {
        if (child.archived) {
            settledChildIds.add(child.id)
            continue
        }
        val childApprovals = approvalsBySession[child.id].orEmpty()
        var apprCount = maxOf(child.unreadApprovals, childApprovals.size)
        val waitingApproval = child.status.trim().equals(ProtocolConstants.SESSION_WAITING_APPROVAL, ignoreCase = true) ||
            apprCount > 0
        if (waitingApproval && apprCount == 0) {
            apprCount = 1
        }
        val running = !waitingApproval && isSessionEffectivelyRunning(child, timelines[child.id])
        if (!waitingApproval && !running) {
            settledChildIds.add(child.id)
            continue
        }

        val linked = parentByChildId[child.id]
        val title = resolveActiveChildTitle(child, linked)
        val harness = effectiveLastTurnHarness(child).ifBlank {
            linked?.collab?.harness?.trim().orEmpty()
        }
        val model = child.model.trim().ifBlank {
            firstNonEmptyStr(linked?.collab?.modelDisplay, linked?.collab?.modelRaw)
        }
        val effort = child.reasoningEffort.trim().ifBlank {
            linked?.collab?.effort?.trim().orEmpty()
        }
        val role = child.role.trim().ifBlank {
            linked?.collab?.role?.trim().orEmpty()
        }
        val detail = resolveActiveChildDetail(
            timelines = timelines,
            approvalsBySession = approvalsBySession,
            peerPresences = peerPresences,
            child = child,
            linked = linked,
        )
        val startedAtMs = ActivitySummaryFallback.parseNonZeroEpochMillis(child.createdAt) ?: 0L
        val updatedAtMs = ActivitySummaryFallback.parseNonZeroEpochMillis(child.updatedAt) ?: startedAtMs
        val sourceItemId = linked?.id.orEmpty()

        val key = "sess:${child.id}"
        byKey[key] = ActiveSubagentItem(
            id = key,
            childSessionId = child.id,
            hostId = child.hostId.trim(),
            title = title,
            harness = harness,
            model = model,
            reasoningEffort = effort,
            role = role,
            ephemeral = child.ephemeral,
            waitingApproval = waitingApproval,
            pendingApprovalCount = apprCount,
            activityDetail = detail,
            startedAtMs = startedAtMs,
            updatedAtMs = updatedAtMs,
            sourceItemId = sourceItemId,
        )
    }

    // 2. Active parent timeline subagent entries (handles pure in-harness subagents with no
    // daemon child session, plus bootstrapping cross-harness spawns before session.created arrives).
    val bgWaitingIds = resolveBackgroundWaitingDispatchedIds(
        session = parentSess ?: Session(),
        eligible = parentSess != null && !parentRunning,
        items = parentSubagentItems,
    )
    for (item in parentSubagentItems) {
        val itemTurnActive = isParentTurnActiveForSubagentItem(parentTL, parentRunning, latestTurn, item)
        val isBgWaiting = !itemTurnActive && item.id.trim() in bgWaitingIds
        if (!isTimelineSubagentItemActive(item, itemTurnActive) && !isBgWaiting) continue
        val cid = item.collab?.childSessionId?.trim().orEmpty()
        if (cid.isNotEmpty()) {
            if ("sess:$cid" in byKey) continue
            // If we have an authoritative session record for cid and it has settled, trust
            // the session state so stale/lagging WorkLog entries never produce ghost badges.
            if (cid in settledChildIds) continue
            val sess = allSessions[cid]
            if (sess != null) {
                if (sess.archived) continue
                val childApprovals = approvalsBySession[cid].orEmpty()
                var apprCount = maxOf(sess.unreadApprovals, childApprovals.size)
                val waitingApproval = sess.status.trim().equals(ProtocolConstants.SESSION_WAITING_APPROVAL, ignoreCase = true) ||
                    apprCount > 0
                val running = !waitingApproval && isSessionEffectivelyRunning(sess, timelines[cid])
                if (!waitingApproval && !running) continue
                if (waitingApproval && apprCount == 0) {
                    apprCount = 1
                }
                val startedAtMs = ActivitySummaryFallback.parseNonZeroEpochMillis(sess.createdAt) ?: 0L
                val updatedAtMs = ActivitySummaryFallback.parseNonZeroEpochMillis(sess.updatedAt) ?: startedAtMs
                val key = "sess:$cid"
                byKey[key] = ActiveSubagentItem(
                    id = key,
                    childSessionId = cid,
                    hostId = sess.hostId.trim(),
                    title = resolveActiveChildTitle(sess, item),
                    harness = effectiveLastTurnHarness(sess).ifBlank {
                        item.collab?.harness?.trim().orEmpty()
                    },
                    model = firstNonEmptyStr(sess.model, item.collab?.modelDisplay, item.collab?.modelRaw),
                    reasoningEffort = firstNonEmptyStr(sess.reasoningEffort, item.collab?.effort),
                    role = firstNonEmptyStr(sess.role, item.collab?.role),
                    ephemeral = sess.ephemeral,
                    waitingApproval = waitingApproval,
                    pendingApprovalCount = apprCount,
                    activityDetail = resolveActiveChildDetail(
                        timelines = timelines,
                        approvalsBySession = approvalsBySession,
                        peerPresences = peerPresences,
                        child = sess,
                        linked = item,
                    ),
                    startedAtMs = startedAtMs,
                    updatedAtMs = updatedAtMs,
                    sourceItemId = item.id,
                )
                continue
            }
            // Child session not yet projected (bootstrapping): include by sess key.
            val key = "sess:$cid"
            byKey[key] = buildActiveSubagentFromActivityItem(key, cid, item).copy(
                backgroundWaiting = isBgWaiting,
            )
            continue
        }

        // Pure in-harness subagent without a separate daemon child session.
        val cleanItemId = item.id.trim()
        if (cleanItemId.isEmpty()) continue
        val key = "item:$cleanItemId"
        if (key !in byKey) {
            byKey[key] = buildActiveSubagentFromActivityItem(key, "", item).copy(
                backgroundWaiting = isBgWaiting,
            )
        }
    }

    if (byKey.isEmpty()) return emptyList()
    return byKey.values.sortedWith(
        compareByDescending<ActiveSubagentItem> { it.waitingApproval }
            .thenBy { it.backgroundWaiting }
            .thenByDescending { it.updatedAtMs }
            .thenByDescending { it.startedAtMs }
            .thenBy { it.id },
    )
}

internal data class LatestTimelineTurn(
    val turnId: String = "",
    val minSeq: Long = 0L,
    val maxSeq: Long = 0L,
)

private fun isParentTurnActiveForSubagentItem(
    parentTL: SessionTimeline?,
    parentRunning: Boolean,
    latestTurn: LatestTimelineTurn,
    item: ActivityItem,
): Boolean {
    if (!parentRunning) return false
    val tid = item.turnId.trim()
    if (tid.isNotEmpty()) {
        if (parentTL?.turns?.get(tid)?.completed == true) {
            return false
        }
        if (latestTurn.turnId.isNotEmpty() && tid != latestTurn.turnId) {
            return false
        }
        return true
    }
    // Unkeyed (blank turnId) item: settle it when its positive sequence strictly
    // predates the start of the active latest turn, or falls within an already-completed
    // latest turn.
    if (item.seq > 0L) {
        if (latestTurn.minSeq > 0L && item.seq < latestTurn.minSeq) {
            return false
        }
        if (latestTurn.turnId.isNotEmpty() &&
            parentTL?.turns?.get(latestTurn.turnId)?.completed == true &&
            latestTurn.maxSeq > 0L &&
            item.seq <= latestTurn.maxSeq
        ) {
            return false
        }
    }
    return true
}

internal fun resolveLatestTimelineTurn(tl: SessionTimeline?): LatestTimelineTurn {
    if (tl == null) return LatestTimelineTurn()
    var bestSeq = 0L
    var bestTurnId = ""
    val sequencedTurns = HashSet<String>()
    val minSeqByTurn = HashMap<String, Long>()
    val maxSeqByTurn = HashMap<String, Long>()
    val superseded = HashSet<String>()
    val sliceTails = ArrayList<String>(5)

    fun recordTurnSeq(tid: String, seq: Long) {
        if (tid.isEmpty() || seq <= 0L) return
        sequencedTurns.add(tid)
        val prevMin = minSeqByTurn[tid]
        if (prevMin == null || seq < prevMin) {
            minSeqByTurn[tid] = seq
        }
        val prevMax = maxSeqByTurn[tid]
        if (prevMax == null || seq > prevMax) {
            maxSeqByTurn[tid] = seq
        }
    }

    fun isCompleted(tid: String): Boolean =
        tid.isNotEmpty() && tl.turns[tid]?.completed == true

    fun mergeSlice(
        sliceBestSeq: Long,
        sliceBestTurn: String,
        sliceTail: String,
        sliceTurns: List<String>,
    ) {
        if (sliceBestSeq > 0L && sliceBestTurn.isNotEmpty()) {
            if (sliceBestSeq > bestSeq) {
                bestSeq = sliceBestSeq
                bestTurnId = sliceBestTurn
            } else if (sliceBestSeq == bestSeq && sliceBestTurn != bestTurnId) {
                if (isCompleted(bestTurnId) && !isCompleted(sliceBestTurn)) {
                    bestTurnId = sliceBestTurn
                }
            }
        }
        if (sliceTail.isNotEmpty()) {
            for (tid in sliceTurns) {
                if (tid.isNotEmpty() && tid != sliceTail) {
                    superseded.add(tid)
                }
            }
            sliceTails.add(sliceTail)
        }
    }

    if (tl.messages.isNotEmpty()) {
        var sBestSeq = 0L
        var sBestTurn = ""
        var sTail = ""
        val sTurns = ArrayList<String>(tl.messages.size)
        for (m in tl.messages) {
            val tid = m.turnId.trim()
            if (tid.isEmpty()) continue
            sTail = tid
            sTurns.add(tid)
            recordTurnSeq(tid, m.seq)
            recordTurnSeq(tid, m.lastSeq)
            val seq = maxOf(m.seq, m.lastSeq)
            if (seq > 0L && seq >= sBestSeq) {
                sBestSeq = seq
                sBestTurn = tid
            }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }

    if (tl.thoughts.isNotEmpty()) {
        var sBestSeq = 0L
        var sBestTurn = ""
        var sTail = ""
        val sTurns = ArrayList<String>(tl.thoughts.size)
        for (th in tl.thoughts) {
            val tid = th.turnId.trim()
            if (tid.isEmpty()) continue
            sTail = tid
            sTurns.add(tid)
            recordTurnSeq(tid, th.seq)
            recordTurnSeq(tid, th.lastSeq)
            val seq = maxOf(th.seq, th.lastSeq)
            if (seq > 0L && seq >= sBestSeq) {
                sBestSeq = seq
                sBestTurn = tid
            }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }

    if (tl.toolCalls.isNotEmpty()) {
        var sBestSeq = 0L
        var sBestTurn = ""
        var sTail = ""
        val sTurns = ArrayList<String>(tl.toolCalls.size)
        for (tc in tl.toolCalls) {
            val tid = tc.turnId.trim()
            if (tid.isEmpty()) continue
            sTail = tid
            sTurns.add(tid)
            recordTurnSeq(tid, tc.seq)
            recordTurnSeq(tid, tc.lastSeq)
            val seq = maxOf(tc.seq, tc.lastSeq)
            if (seq > 0L && seq >= sBestSeq) {
                sBestSeq = seq
                sBestTurn = tid
            }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }

    if (tl.workLog.isNotEmpty()) {
        var sBestSeq = 0L
        var sBestTurn = ""
        var sTail = ""
        val sTurns = ArrayList<String>(tl.workLog.size)
        for (wl in tl.workLog) {
            val tid = wl.turnId.trim()
            if (tid.isEmpty()) continue
            sTail = tid
            sTurns.add(tid)
            if (wl.seq > 0L) {
                recordTurnSeq(tid, wl.seq)
                if (wl.seq >= sBestSeq) {
                    sBestSeq = wl.seq
                    sBestTurn = tid
                }
            }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }

    val summaryItems = tl.activitySummary?.items
    if (!summaryItems.isNullOrEmpty()) {
        var sBestSeq = 0L
        var sBestTurn = ""
        var sTail = ""
        val sTurns = ArrayList<String>(summaryItems.size)
        for (it in summaryItems) {
            val tid = it.turnId.trim()
            if (tid.isEmpty()) continue
            sTail = tid
            sTurns.add(tid)
            if (it.seq > 0L) {
                recordTurnSeq(tid, it.seq)
                if (it.seq >= sBestSeq) {
                    sBestSeq = it.seq
                    sBestTurn = tid
                }
            }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }

    var tailTurnId = ""
    for (tail in sliceTails) {
        if (tail in superseded) continue
        if (tailTurnId.isNotEmpty() && !isCompleted(tailTurnId) && isCompleted(tail)) continue
        tailTurnId = tail
    }
    if (tailTurnId.isEmpty() && sliceTails.isNotEmpty()) {
        tailTurnId = sliceTails.last()
    }

    val resolved = when {
        bestSeq == 0L -> tailTurnId
        tailTurnId.isNotEmpty() &&
            tailTurnId != bestTurnId &&
            tailTurnId !in sequencedTurns &&
            !isCompleted(tailTurnId) &&
            (bestTurnId in superseded || isCompleted(bestTurnId)) -> tailTurnId
        else -> bestTurnId
    }
    return LatestTimelineTurn(
        turnId = resolved,
        minSeq = minSeqByTurn[resolved] ?: 0L,
        maxSeq = maxSeqByTurn[resolved] ?: 0L,
    )
}

private fun isTimelineSubagentItemActive(item: ActivityItem, turnActive: Boolean): Boolean {
    if (item.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) return false
    val collab = item.collab
    if (collab != null) {
        when (collab.phase.trim().lowercase()) {
            ProtocolConstants.COLLAB_PHASE_REPORTED,
            ProtocolConstants.COLLAB_PHASE_FAILED,
            -> return false
            ProtocolConstants.COLLAB_PHASE_PENDING,
            ProtocolConstants.COLLAB_PHASE_WORKING,
            ProtocolConstants.COLLAB_PHASE_DISPATCHED,
            -> return turnActive
        }
    }
    return turnActive && item.active && ActivitySummaryFallback.isStatusActive(item.status)
}

data class BackgroundActivitySummary(
    val active: Boolean = false,
    val items: List<BackgroundActivity> = emptyList(),
    val subagentCount: Int = 0,
    val toolCount: Int = 0,
    val primaryKind: String = "",
    val primaryTitle: String = "",
    val earliestStartedAtMs: Long = 0L,
    val byToolId: Map<String, BackgroundActivity> = emptyMap(),
    val subagentByToolId: Map<String, BackgroundActivity> = emptyMap(),
    val subagentByChildId: Map<String, BackgroundActivity> = emptyMap(),
)

private const val MAX_BACKGROUND_ACTIVITIES = 64

fun normalizeBackgroundActivities(raw: List<BackgroundActivity>): List<BackgroundActivity> {
    if (raw.isEmpty()) return emptyList()
    val seen = LinkedHashMap<String, BackgroundActivity>(raw.size)
    for (it in raw) {
        val id = it.id.trim()
        if (id.isEmpty()) continue
        val kind = when (it.kind.trim().lowercase()) {
            ProtocolConstants.BG_ACTIVITY_COMMAND,
            ProtocolConstants.BG_ACTIVITY_SUBAGENT,
            ProtocolConstants.BG_ACTIVITY_TIMER,
            ProtocolConstants.BG_ACTIVITY_PEER_WATCH,
            ProtocolConstants.BG_ACTIVITY_SWARM,
            -> it.kind.trim().lowercase()
            else -> ProtocolConstants.BG_ACTIVITY_COMMAND
        }
        val norm = BackgroundActivity(
            id = id,
            kind = kind,
            title = it.title.trim(),
            sourceToolId = it.sourceToolId.trim(),
            childSessionId = it.childSessionId.trim(),
            startedAtMs = it.startedAtMs.coerceAtLeast(0L),
            timeoutAtMs = it.timeoutAtMs.coerceAtLeast(0L),
        )
        val prev = seen[id]
        if (prev != null) {
            seen[id] = norm.copy(
                title = norm.title.ifEmpty { prev.title },
                sourceToolId = norm.sourceToolId.ifEmpty { prev.sourceToolId },
                childSessionId = norm.childSessionId.ifEmpty { prev.childSessionId },
                startedAtMs = when {
                    norm.startedAtMs == 0L -> prev.startedAtMs
                    prev.startedAtMs > 0L && prev.startedAtMs < norm.startedAtMs -> prev.startedAtMs
                    else -> norm.startedAtMs
                },
                timeoutAtMs = if (norm.timeoutAtMs == 0L) prev.timeoutAtMs else norm.timeoutAtMs,
            )
        } else {
            seen[id] = norm
        }
    }
    if (seen.isEmpty()) return emptyList()
    return seen.values.sortedWith { a, b ->
        when {
            a.startedAtMs == b.startedAtMs -> a.id.compareTo(b.id)
            a.startedAtMs == 0L -> 1
            b.startedAtMs == 0L -> -1
            else -> a.startedAtMs.compareTo(b.startedAtMs)
        }
    }.take(MAX_BACKGROUND_ACTIVITIES)
}

fun resolveBackgroundActivitySummary(session: Session?): BackgroundActivitySummary {
    if (session == null || session.archived) return BackgroundActivitySummary()
    val normStatus = session.status.trim().lowercase()
    if (normStatus == ProtocolConstants.SESSION_STOPPED || normStatus == ProtocolConstants.SESSION_ERROR) {
        return BackgroundActivitySummary()
    }
    val items = normalizeBackgroundActivities(session.backgroundActivities)
    var subCount = session.backgroundSubagents.coerceAtLeast(0)
    var toolCount = session.backgroundTools.coerceAtLeast(0)
    if (items.isNotEmpty()) {
        val iSub = items.count { it.isSubagentKind }
        val iTool = items.size - iSub
        subCount = maxOf(subCount, iSub)
        toolCount = maxOf(toolCount, iTool)
    }
    if (items.isEmpty() && subCount == 0 && toolCount == 0) {
        return BackgroundActivitySummary()
    }
    var earliest = 0L
    val byTool = HashMap<String, BackgroundActivity>()
    val subByTool = HashMap<String, BackgroundActivity>()
    val subByChild = HashMap<String, BackgroundActivity>()
    for (it in items) {
        if (it.startedAtMs > 0L && (earliest == 0L || it.startedAtMs < earliest)) {
            earliest = it.startedAtMs
        }
        if (it.sourceToolId.isNotEmpty()) {
            if (it.isSubagentKind) {
                if (it.sourceToolId !in subByTool) subByTool[it.sourceToolId] = it
            } else {
                if (it.sourceToolId !in byTool) byTool[it.sourceToolId] = it
            }
        }
        if (it.isSubagentKind && it.childSessionId.isNotEmpty()) {
            if (it.childSessionId !in subByChild) subByChild[it.childSessionId] = it
        }
    }
    val primaryKind = items.firstOrNull()?.kind ?: if (subCount > 0) {
        ProtocolConstants.BG_ACTIVITY_SUBAGENT
    } else {
        ProtocolConstants.BG_ACTIVITY_COMMAND
    }
    val primaryTitle = items.firstOrNull()?.title.orEmpty()
    return BackgroundActivitySummary(
        active = true,
        items = items,
        subagentCount = subCount,
        toolCount = toolCount,
        primaryKind = primaryKind,
        primaryTitle = primaryTitle,
        earliestStartedAtMs = earliest,
        byToolId = byTool,
        subagentByToolId = subByTool,
        subagentByChildId = subByChild,
    )
}

fun resolveActiveBackgroundToolMap(session: Session?): Map<String, BackgroundActivity> =
    resolveBackgroundActivitySummary(session).byToolId

fun formatLiveWaitElapsedCompact(elapsedMs: Long): String {
    val totalSec = (elapsedMs.coerceAtLeast(0L) / 1000L)
    val d = totalSec / 86400L
    val h = (totalSec % 86400L) / 3600L
    val m = (totalSec % 3600L) / 60L
    return when {
        d > 0L -> "${d}d"
        h > 0L -> "${h}h"
        m > 0L -> "${m}m"
        totalSec > 0L -> "${totalSec}s"
        else -> ""
    }
}

private fun matchSubagentBackgroundActivity(
    sum: BackgroundActivitySummary,
    it: ActivityItem,
): BackgroundActivity? {
    val id = it.id.trim()
    if (id.isNotEmpty()) {
        sum.subagentByToolId[id]?.let { return it }
    }
    val cid = it.collab?.childSessionId?.trim().orEmpty()
    if (cid.isNotEmpty()) {
        sum.subagentByChildId[cid]?.let { return it }
    }
    if (id.isNotEmpty()) {
        sum.items.firstOrNull { it.isSubagentKind && it.id == id }?.let { return it }
    }
    return null
}

fun resolveBackgroundWaitingActivities(
    session: Session?,
    items: List<ActivityItem>,
): Map<String, BackgroundActivity> {
    if (session == null || items.isEmpty()) return emptyMap()
    val sum = resolveBackgroundActivitySummary(session)
    if (!sum.active || sum.items.isEmpty()) return emptyMap()
    val out = HashMap<String, BackgroundActivity>()
    for (it in items) {
        if (it.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) continue
        val id = it.id.trim()
        if (id.isEmpty()) continue
        matchSubagentBackgroundActivity(sum, it)?.let { matched ->
            out[id] = matched
        }
    }
    return out
}

/**
 * Returns the set of [ActivityItem.id]s for in-harness dispatched subagents that should
 * display as calmly running in the background while the parent turn is idle and the adapter
 * is watching for wakeups. Mirrors Go `client.ResolveBackgroundWaitingDispatchedIDs`:
 * when structured [Session.backgroundActivities] are present, matches strictly by
 * `sourceToolId` / `childSessionId` / `id` across all turns; otherwise falls back to
 * the latest turn containing dispatched subagents capped at `session.backgroundSubagents`.
 */
fun resolveBackgroundWaitingDispatchedIds(
    session: Session,
    items: List<ActivityItem>,
): Set<String> = resolveBackgroundWaitingDispatchedIds(
    session = session,
    eligible = true,
    items = items,
)

private data class DispatchedCandidate(
    val id: String,
    val turnId: String,
    val seq: Long,
    val idx: Int,
)

private fun resolveBackgroundWaitingDispatchedIds(
    session: Session,
    eligible: Boolean,
    items: List<ActivityItem>,
): Set<String> {
    val normStatus = session.status.trim().lowercase()
    if (!eligible ||
        session.archived ||
        normStatus == ProtocolConstants.SESSION_STOPPED ||
        normStatus == ProtocolConstants.SESSION_ERROR
    ) {
        return emptySet()
    }
    if (items.isEmpty()) return emptySet()
    val sum = resolveBackgroundActivitySummary(session)
    if (sum.items.isNotEmpty()) {
        val hasSubagentItems = sum.items.any { it.isSubagentKind }
        if (hasSubagentItems) {
            val matched = HashSet<String>()
            for (it in items) {
                if (it.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT || it.collab == null) continue
                val phase = it.collab.phase.trim().lowercase()
                if (phase == ProtocolConstants.COLLAB_PHASE_REPORTED || phase == ProtocolConstants.COLLAB_PHASE_FAILED) continue
                val id = it.id.trim()
                if (id.isEmpty()) continue
                if (matchSubagentBackgroundActivity(sum, it) != null) {
                    matched.add(id)
                }
            }
            if (matched.isNotEmpty()) return matched
            if (session.backgroundSubagents <= 0) return emptySet()
        } else if (session.backgroundSubagents <= 0) {
            return emptySet()
        }
    }
    val limit = session.backgroundSubagents
    if (limit <= 0) return emptySet()

    val cands = ArrayList<DispatchedCandidate>()
    val turnMaxSeq = HashMap<String, Long>()
    val turnMaxIdx = HashMap<String, Int>()
    for ((idx, it) in items.withIndex()) {
        if (it.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT || it.collab == null) {
            continue
        }
        if (it.collab.phase.trim().lowercase() != ProtocolConstants.COLLAB_PHASE_DISPATCHED) {
            continue
        }
        val id = it.id.trim()
        if (id.isEmpty()) continue
        val tid = it.turnId.trim()
        cands.add(DispatchedCandidate(id = id, turnId = tid, seq = it.seq, idx = idx))
        if (it.seq > (turnMaxSeq[tid] ?: 0L)) {
            turnMaxSeq[tid] = it.seq
        }
        if (idx > (turnMaxIdx[tid] ?: 0)) {
            turnMaxIdx[tid] = idx
        }
    }
    if (cands.isEmpty()) return emptySet()

    var bestTurn = cands[0].turnId
    for (i in 1 until cands.size) {
        val c = cands[i]
        if (c.turnId == bestTurn) continue
        val cs = turnMaxSeq[c.turnId] ?: 0L
        val bs = turnMaxSeq[bestTurn] ?: 0L
        if (cs > bs || (cs == bs && (turnMaxIdx[c.turnId] ?: 0) > (turnMaxIdx[bestTurn] ?: 0))) {
            bestTurn = c.turnId
        }
    }

    return cands
        .asSequence()
        .filter { it.turnId == bestTurn }
        .sortedWith(compareByDescending<DispatchedCandidate> { it.seq }.thenByDescending { it.idx })
        .take(limit)
        .map { it.id }
        .toSet()
}

private fun buildActiveSubagentFromActivityItem(
    key: String,
    childSessionId: String,
    item: ActivityItem,
): ActiveSubagentItem {
    val collab = item.collab
    val title = if (collab != null) {
        firstNonEmptyStr(collab.displayName, item.title, collab.role)
    } else {
        item.title.trim()
    }.ifEmpty { childSessionId }
    val detailRaw = if (collab != null) {
        firstNonEmptyStr(collab.summary, item.summary)
    } else {
        item.summary.trim()
    }
    return ActiveSubagentItem(
        id = key,
        childSessionId = childSessionId,
        sourceItemId = item.id,
        title = title,
        harness = collab?.harness?.trim().orEmpty(),
        model = if (collab != null) firstNonEmptyStr(collab.modelDisplay, collab.modelRaw) else "",
        reasoningEffort = collab?.effort?.trim().orEmpty(),
        role = collab?.role?.trim().orEmpty(),
        ephemeral = collab?.ephemeral == true,
        activityDetail = normalizeComposerDraftText(detailRaw, 72),
    )
}

private fun resolveActiveChildTitle(
    child: Session,
    linked: ActivityItem?,
): String {
    val childTitle = child.title.trim()
    if (childTitle.isNotEmpty()) return childTitle
    if (linked != null) {
        val dn = linked.collab?.displayName?.trim().orEmpty()
        if (dn.isNotEmpty()) return dn
        val lt = linked.title.trim()
        if (lt.isNotEmpty()) return lt
    }
    val role = child.role.trim()
    if (role.isNotEmpty()) return role
    return child.id
}

private fun resolveActiveChildDetail(
    timelines: Map<String, SessionTimeline>,
    approvalsBySession: Map<String, List<ApprovalRequest>>,
    peerPresences: Map<String, PeerPresence>,
    child: Session,
    linked: ActivityItem?,
): String {
    val childTL = timelines[child.id]
    if (childTL != null) {
        val live = TimelineLiveStatusFallback.resolveFromSnapshot(
            session = child,
            timeline = childTL,
            activeToolFallback = "",
            hasPendingApproval = approvalsBySession[child.id].orEmpty().isNotEmpty(),
            isQuestionApproval = false,
            isStartingSession = false,
        )
        val liveDetail = live.detail.trim()
        if (liveDetail.isNotEmpty()) {
            return normalizeComposerDraftText(liveDetail, 72)
        }
    }
    val presence = peerPresences[child.id]
    if (presence != null) {
        val intent = presence.currentIntent.trim()
        if (intent.isNotEmpty()) return normalizeComposerDraftText(intent, 72)
        val tool = presence.activeTool.trim()
        if (tool.isNotEmpty()) return normalizeComposerDraftText(tool, 72)
    }
    val collab = linked?.collab
    if (collab != null) {
        val lastUpdate = collab.updates.lastOrNull()?.text?.trim().orEmpty()
        if (lastUpdate.isNotEmpty()) return normalizeComposerDraftText(lastUpdate, 72)
        val sum = collab.summary.trim()
        if (sum.isNotEmpty() && !sum.equals(child.title.trim(), ignoreCase = true)) {
            return normalizeComposerDraftText(sum, 72)
        }
    }
    return ""
}

private fun groupApprovalsBySessionId(approvals: List<ApprovalRequest>): Map<String, List<ApprovalRequest>> {
    if (approvals.isEmpty()) return emptyMap()
    val out = HashMap<String, MutableList<ApprovalRequest>>(approvals.size)
    for (req in approvals) {
        val sid = req.sessionId.trim()
        if (sid.isEmpty()) continue
        out.getOrPut(sid) { mutableListOf() }.add(req)
    }
    return out
}

private fun normalizeApprovalMap(
    approvals: Map<String, List<ApprovalRequest>>,
): Map<String, List<ApprovalRequest>> {
    if (approvals.isEmpty()) return emptyMap()
    val out = HashMap<String, MutableList<ApprovalRequest>>(approvals.size)
    for ((k, list) in approvals) {
        val key = k.trim()
        if (key.isEmpty() || list.isEmpty()) continue
        out.getOrPut(key) { mutableListOf() }.addAll(list)
    }
    return out
}

private fun firstNonEmptyStr(vararg vals: String?): String {
    for (v in vals) {
        val t = v?.trim().orEmpty()
        if (t.isNotEmpty()) return t
    }
    return ""
}
