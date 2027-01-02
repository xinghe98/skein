package io.github.xinghe98.skein.protocol

import io.github.xinghe98.skein.platform.IsoTimeParser

private const val GO_ZERO_TIMESTAMP_PREFIX = "0001-01-01"
private const val CANONICAL_HARNESS_ANTIGRAVITY = "antigravity"

/**
 * Semantic left-edge status dot rendered on a session card across desktop and mobile clients.
 * Mirrors Go `internal/client/sidebar_group.go` (`SessionCardStatusDot`).
 */
enum class SessionCardStatusDot {
    NONE,
    NEEDS_INPUT,
    WORKING,
    COMPLETED_UNREAD,
}

/**
 * Resolves the left status dot for a session card using deterministic cross-platform priority
 * matching Go `client.ResolveSessionCardStatusDot`:
 *  1. Needs input (pending approval / question / `waiting_approval`)
 *  2. Working (actively running / streaming)
 *  3. Completed unread (unread settled session; never mislabels errored sessions)
 *  4. None (completed & read or archived cards stay unchanged with no left dot)
 */
fun resolveSessionCardStatusDot(
    status: String,
    isRunning: Boolean,
    hasPendingApproval: Boolean,
    unread: Boolean,
    archived: Boolean,
): SessionCardStatusDot {
    if (archived) return SessionCardStatusDot.NONE
    val normalized = status.trim().lowercase()
    if (hasPendingApproval || normalized == ProtocolConstants.SESSION_WAITING_APPROVAL) {
        return SessionCardStatusDot.NEEDS_INPUT
    }
    if (isRunning || normalized == ProtocolConstants.SESSION_RUNNING) {
        return SessionCardStatusDot.WORKING
    }
    if (unread && normalized != ProtocolConstants.SESSION_ERROR) {
        return SessionCardStatusDot.COMPLETED_UNREAD
    }
    return SessionCardStatusDot.NONE
}

/**
 * How the animated sidebar mascot moves on an active session card. Mirrors Go
 * `internal/client/sidebar_group.go` (`SessionCardMascotMotion`):
 *  - [TYPING]: agent is replying / reasoning — head and body stay still, only the hands type;
 *  - [BOUNCE]: agent is executing commands / tools (or the card needs input) — full-body bounce.
 */
enum class SessionCardMascotMotion {
    NONE,
    TYPING,
    BOUNCE,
}

/** Mirrors Go `client.ResolveSessionCardMascotMotion`. */
fun resolveSessionCardMascotMotion(
    statusDot: SessionCardStatusDot,
    toolActive: Boolean,
): SessionCardMascotMotion = when (statusDot) {
    SessionCardStatusDot.NEEDS_INPUT -> SessionCardMascotMotion.BOUNCE
    SessionCardStatusDot.WORKING -> if (toolActive) SessionCardMascotMotion.BOUNCE else SessionCardMascotMotion.TYPING
    else -> SessionCardMascotMotion.NONE
}

/**
 * Mirrors Go `client.SessionCardToolActive`: a card reads as running tools when the local timeline
 * has an in-flight tool / work-log step, the daemon's live peer presence reports an active tool, or
 * the card is only working because of delegated child subagents.
 */
fun sessionCardToolActive(
    timelineToolActive: Boolean,
    presenceActiveTool: String,
    selfRunning: Boolean,
    activeSubagentCount: Int,
): Boolean {
    if (timelineToolActive || presenceActiveTool.isNotBlank()) return true
    return !selfRunning && activeSubagentCount > 0
}

/**
 * Mirrors Go `client.SessionTimelineHasOpenToolStep`: scans tool calls and work-log entries
 * newest-first, stopping at the first entry of a completed turn, and reports whether any step is
 * still in flight. An empty status only counts when anchored to a known open turn.
 */
fun sessionTimelineHasOpenToolStep(timeline: SessionTimeline?): Boolean {
    if (timeline == null) return false
    fun turnOpenCompleted(turnId: String): Pair<Boolean, Boolean> {
        val tid = turnId.trim()
        if (tid.isEmpty()) return false to false
        val summary = timeline.turns[tid] ?: return false to false
        return !summary.completed to summary.completed
    }
    for (i in timeline.toolCalls.indices.reversed()) {
        val tc = timeline.toolCalls[i]
        val (open, completed) = turnOpenCompleted(tc.turnId)
        if (completed) break
        if (toolStepInFlight(tc.status, open)) return true
    }
    for (i in timeline.workLog.indices.reversed()) {
        val wl = timeline.workLog[i]
        val (open, completed) = turnOpenCompleted(wl.turnId)
        if (completed) break
        if (toolStepInFlight(wl.status, open)) return true
    }
    return false
}

private fun toolStepInFlight(status: String, openTurn: Boolean): Boolean =
    when (status.trim().lowercase()) {
        "running", "pending", "in_progress" -> true
        "" -> openTurn
        else -> false
    }

/**
 * Semantic right-edge status indicator rendered on a session row across desktop and mobile
 * clients. Mirrors Go `internal/client/sidebar_group.go` (`SidebarTrailingKind`).
 */
enum class SidebarTrailingKind {
    NONE,
    APPROVAL,
    APPROVAL_QUESTION,
    ERROR,
    WORKING,
    SUBAGENT_WORKING,
    SLEEPING,
    UNREAD_DONE,
    COMPLETED_AGE,
}

/**
 * Resolves the right-edge indicator for a session card using deterministic cross-platform
 * priority matching Go `client.ResolveSessionTrailingKind`:
 *  1. Archived -> NONE
 *  2. Pending approval on self -> APPROVAL_QUESTION (StatusPlan) or APPROVAL (StatusApproval)
 *  3. Active child subagent awaiting approval -> APPROVAL (StatusApproval)
 *  4. Errored -> ERROR
 *  5. Actively running -> WORKING
 *  6. Active child subagent running -> SUBAGENT_WORKING
 *  7. Stopped/sleeping -> SLEEPING
 *  8. Completed & unread -> UNREAD_DONE (circular checkmark)
 *  9. Completed & read (no pending action) -> COMPLETED_AGE (elapsed time since completion, no icon)
 */
fun resolveSessionTrailingKind(
    status: String,
    isRunning: Boolean,
    hasPendingApproval: Boolean,
    isQuestionApproval: Boolean,
    subagentNeedsApproval: Boolean,
    activeSubagentCount: Int,
    unread: Boolean,
    archived: Boolean,
): SidebarTrailingKind {
    if (archived) return SidebarTrailingKind.NONE
    val normalized = status.trim().lowercase()
    if (hasPendingApproval || normalized == ProtocolConstants.SESSION_WAITING_APPROVAL) {
        return if (isQuestionApproval) {
            SidebarTrailingKind.APPROVAL_QUESTION
        } else {
            SidebarTrailingKind.APPROVAL
        }
    }
    if (subagentNeedsApproval) {
        return SidebarTrailingKind.APPROVAL
    }
    if (normalized == ProtocolConstants.SESSION_ERROR) {
        return SidebarTrailingKind.ERROR
    }
    if (isRunning || normalized == ProtocolConstants.SESSION_RUNNING) {
        return SidebarTrailingKind.WORKING
    }
    if (activeSubagentCount > 0) {
        return SidebarTrailingKind.SUBAGENT_WORKING
    }
    if (normalized == ProtocolConstants.SESSION_STOPPED) {
        return SidebarTrailingKind.SLEEPING
    }
    if (unread) {
        return SidebarTrailingKind.UNREAD_DONE
    }
    return SidebarTrailingKind.COMPLETED_AGE
}

private fun isUsableIsoTimestamp(raw: String?): Boolean {
    val trimmed = raw?.trim().orEmpty()
    return trimmed.isNotEmpty() && !trimmed.startsWith(GO_ZERO_TIMESTAMP_PREFIX)
}

/**
 * Returns the authoritative ISO-8601 timestamp of [session]'s last completed turn
 * (`session.lastCompletedAt` / `digest?.lastCompletedAt`), falling back cleanly to
 * `updatedAt` then `createdAt` for legacy daemons or brand-new sessions.
 * Mirrors Go `client.EffectiveSessionCompletedAt`.
 */
fun effectiveSessionCompletedAtIso(
    session: Session,
    digest: SessionDigest? = null,
): String {
    val candidates = listOf(
        session.lastCompletedAt,
        digest?.lastCompletedAt,
        session.updatedAt,
        digest?.updatedAt,
        session.createdAt,
    )
    for (raw in candidates) {
        if (isUsableIsoTimestamp(raw)) {
            return raw!!.trim()
        }
    }
    return ""
}

fun effectiveSessionCompletedAtEpochMillis(
    session: Session,
    digest: SessionDigest? = null,
): Long? {
    val iso = effectiveSessionCompletedAtIso(session, digest)
    if (iso.isEmpty()) return null
    return IsoTimeParser.parseEpochMillis(iso)
}

private fun parseUsableIsoEpochMillis(raw: String?): Long? {
    if (!isUsableIsoTimestamp(raw)) return null
    return IsoTimeParser.parseEpochMillis(raw!!.trim())
}

private fun isActiveToolCallStatus(status: String): Boolean =
    when (status.trim().lowercase()) {
        "", "running", "pending", "in_progress" -> true
        else -> false
    }

/**
 * Returns the authoritative start epoch millis of [session]'s current unresolved attention wait:
 *  1. Earliest non-zero `ApprovalRequest.createdAt` among [approvals];
 *  2. Else earliest non-zero `updatedAtMs` (falling back to `startedAtMs`) among [childSubagents]
 *     with `waitingApproval == true`;
 *  3. Else `session.updatedAt`;
 *  4. Else `session.createdAt`.
 *
 * Mirrors Go `client.EffectiveSessionWaitingSince`.
 */
fun effectiveSessionWaitingSinceEpochMillis(
    session: Session,
    approvals: List<ApprovalRequest> = emptyList(),
    childSubagents: List<ActiveSubagentItem> = emptyList(),
): Long? {
    var earliestApproval: Long? = null
    for (req in approvals) {
        val ts = parseUsableIsoEpochMillis(req.createdAt) ?: continue
        if (earliestApproval == null || ts < earliestApproval) {
            earliestApproval = ts
        }
    }
    if (earliestApproval != null) return earliestApproval

    var earliestSubMs = 0L
    for (sub in childSubagents) {
        if (!sub.waitingApproval) continue
        val ms = if (sub.updatedAtMs > 0L) sub.updatedAtMs else sub.startedAtMs
        if (ms <= 0L) continue
        if (earliestSubMs == 0L || ms < earliestSubMs) {
            earliestSubMs = ms
        }
    }
    if (earliestSubMs > 0L) return earliestSubMs

    return parseUsableIsoEpochMillis(session.updatedAt)
        ?: parseUsableIsoEpochMillis(session.createdAt)
}

/**
 * ISO-8601 string form of [effectiveSessionWaitingSinceEpochMillis], returning `""` when unavailable.
 */
fun effectiveSessionWaitingSinceIso(
    session: Session,
    approvals: List<ApprovalRequest> = emptyList(),
    childSubagents: List<ActiveSubagentItem> = emptyList(),
): String = effectiveSessionWaitingSinceEpochMillis(session, approvals, childSubagents)
    ?.let(IsoTimeParser::formatEpochMillis)
    .orEmpty()

/**
 * Returns the authoritative start epoch millis of [session]'s current active work:
 *  1. Latest uncompleted `TurnSummary.startedAt` in `timeline.turns`, or else earliest active
 *     `ToolCallState.timestamp` in `timeline.toolCalls`;
 *  2. Else earliest non-zero `startedAtMs` among running (non-approval-waiting) [childSubagents];
 *  3. Else `session.updatedAt`;
 *  4. Else `session.createdAt`.
 *
 * Mirrors Go `client.EffectiveSessionWorkingSince`.
 */
fun effectiveSessionWorkingSinceEpochMillis(
    session: Session,
    timeline: SessionTimeline? = null,
    childSubagents: List<ActiveSubagentItem> = emptyList(),
): Long? {
    if (timeline != null && (!timeline.timelineIncomplete || session.status == ProtocolConstants.SESSION_RUNNING)) {
        var activeTurnStart: Long? = null
        for (turn in timeline.turns.values) {
            if (turn.completed) continue
            val ts = parseUsableIsoEpochMillis(turn.startedAt) ?: continue
            if (activeTurnStart == null || ts > activeTurnStart) {
                activeTurnStart = ts
            }
        }
        if (activeTurnStart != null) return activeTurnStart

        var earliestTool: Long? = null
        for (tc in timeline.toolCalls) {
            if (!isActiveToolCallStatus(tc.status)) continue
            val ts = parseUsableIsoEpochMillis(tc.timestamp) ?: continue
            if (earliestTool == null || ts < earliestTool) {
                earliestTool = ts
            }
        }
        if (earliestTool != null) return earliestTool
    }

    var earliestSubStartMs = 0L
    for (sub in childSubagents) {
        if (sub.waitingApproval || sub.startedAtMs <= 0L) continue
        if (earliestSubStartMs == 0L || sub.startedAtMs < earliestSubStartMs) {
            earliestSubStartMs = sub.startedAtMs
        }
    }
    if (earliestSubStartMs > 0L) return earliestSubStartMs

    return parseUsableIsoEpochMillis(session.updatedAt)
        ?: parseUsableIsoEpochMillis(session.createdAt)
}

/**
 * ISO-8601 string form of [effectiveSessionWorkingSinceEpochMillis], returning `""` when unavailable.
 */
fun effectiveSessionWorkingSinceIso(
    session: Session,
    timeline: SessionTimeline? = null,
    childSubagents: List<ActiveSubagentItem> = emptyList(),
): String = effectiveSessionWorkingSinceEpochMillis(session, timeline, childSubagents)
    ?.let(IsoTimeParser::formatEpochMillis)
    .orEmpty()

/**
 * Decomposes `(nowEpochMs - tsIso)` into a deterministic elapsed-duration bucket for active
 * waiting/running display (intended to be formatted without `"ago"`).
 * Mirrors Go `client.ComputeElapsedDurationBucket`.
 */
fun computeElapsedDurationBucket(
    tsIso: String?,
    nowEpochMs: Long,
): RelativeAgeBucket = computeRelativeAgeBucket(tsIso, nowEpochMs)

/**
 * Ascending epoch comparator with `null` (missing/zero timestamps) placed last.
 * Mirrors Go `compareTimeAscZeroLast`.
 */
fun compareEpochAscNullLast(a: Long?, b: Long?): Int = when {
    a == null && b == null -> 0
    a == null -> 1
    b == null -> -1
    a < b -> -1
    a > b -> 1
    else -> 0
}

/**
 * Canonical display bucket for elapsed time since a session's last completion.
 * Mirrors Go `client.RelativeAgeUnit`.
 */
enum class RelativeAgeUnit {
    NONE,
    JUST_NOW,
    SECONDS,
    MINUTES,
    HOURS,
    DAYS,
}

data class RelativeAgeBucket(
    val unit: RelativeAgeUnit,
    val count: Int,
)

/**
 * Decomposes `(nowEpochMs - completedAtIso)` into a deterministic bucket matching Go
 * `client.ComputeRelativeAgeBucket`:
 *  - blank/invalid timestamp -> (NONE, 0)
 *  - elapsed < 1s (including clock skew) -> (JUST_NOW, 0)
 *  - 1s <= elapsed < 60s -> (SECONDS, seconds)
 *  - 1m <= elapsed < 60m -> (MINUTES, minutes)
 *  - 1h <= elapsed < 24h -> (HOURS, hours)
 *  - elapsed >= 24h -> (DAYS, days)
 */
fun computeRelativeAgeBucket(
    completedAtIso: String?,
    nowEpochMs: Long,
): RelativeAgeBucket {
    val completedAtMs = parseCompletedAtEpochMillis(completedAtIso) ?: return RelativeAgeBucket(RelativeAgeUnit.NONE, 0)
    return computeRelativeAgeBucketFromEpoch(completedAtMs, nowEpochMs)
}

/** ISO parse of a completion timestamp, or null when blank, zero, or unparseable. */
fun parseCompletedAtEpochMillis(completedAtIso: String?): Long? {
    val trimmed = completedAtIso?.trim().orEmpty()
    if (trimmed.isEmpty() || trimmed.startsWith(GO_ZERO_TIMESTAMP_PREFIX)) return null
    return IsoTimeParser.parseEpochMillis(trimmed)
}

fun computeRelativeAgeBucketFromEpoch(
    completedAtMs: Long,
    nowEpochMs: Long,
): RelativeAgeBucket {
    val diffMs = nowEpochMs - completedAtMs
    if (diffMs < 1_000L) {
        return RelativeAgeBucket(RelativeAgeUnit.JUST_NOW, 0)
    }
    val secs = (diffMs / 1_000L).toInt()
    if (secs < 60) {
        return RelativeAgeBucket(RelativeAgeUnit.SECONDS, secs)
    }
    val mins = secs / 60
    if (mins < 60) {
        return RelativeAgeBucket(RelativeAgeUnit.MINUTES, mins)
    }
    val hours = mins / 60
    if (hours < 24) {
        return RelativeAgeBucket(RelativeAgeUnit.HOURS, hours)
    }
    val days = hours / 24
    return RelativeAgeBucket(RelativeAgeUnit.DAYS, days)
}

/**
 * Reports whether [session] should be presented as actively working across desktop and mobile
 * session cards, status dots, filters, and composers. Mirrors Go `client.IsSessionEffectivelyRunning`:
 * archived, waiting-approval, errored, and stopped sessions never report as running; otherwise
 * either authoritative `running` status or a complete [timeline] containing an in-flight streaming
 * message / uncompleted thought block qualifies as running.
 */
fun isSessionEffectivelyRunning(
    session: Session?,
    timeline: SessionTimeline?,
): Boolean {
    if (session == null || session.archived) return false
    val normalized = session.status.trim().lowercase()
    when (normalized) {
        ProtocolConstants.SESSION_WAITING_APPROVAL,
        ProtocolConstants.SESSION_ERROR,
        ProtocolConstants.SESSION_STOPPED,
        -> return false
        ProtocolConstants.SESSION_RUNNING -> return true
    }
    if (timeline == null || timeline.timelineIncomplete) return false
    if (timeline.messages.any { it.streaming }) return true
    if (timeline.thoughts.any { !it.completed }) return true
    return false
}

/**
 * Returns the harness that executed [session]'s last turn (`session.lastTurnHarness`) when
 * recorded, falling back to `session.harness`. Mirrors Go `client.EffectiveLastTurnHarness`.
 */
fun effectiveLastTurnHarness(session: Session): String {
    val last = session.lastTurnHarness.trim()
    return if (last.isNotEmpty()) last else session.harness.trim()
}

/**
 * Normalizes harness aliases (`"antigravity"` -> `"agy"`, `"factory"` -> `"droid"`) for
 * consistent cross-platform deduplication. Mirrors Go `client.CanonicalHarnessKind`.
 */
fun canonicalHarnessKind(raw: String): String =
    HarnessRegistry.normalizeKind(raw)

/**
 * Returns the ordered, deduplicated list of harnesses to render as left-stacked icons on
 * a session row. Index 0 is ALWAYS the main session's harness ([effectiveLastTurnHarness]),
 * followed by any other distinct harnesses used in prior turns or spawned subagents.
 * Mirrors Go `client.SessionDisplayHarnesses`.
 */
fun sessionDisplayHarnesses(
    session: Session,
    extraHarnesses: List<String> = emptyList(),
): List<String> {
    val seen = LinkedHashSet<String>()
    fun addOne(raw: String) {
        val norm = canonicalHarnessKind(raw)
        if (norm.isNotEmpty()) {
            seen.add(norm)
        }
    }
    addOne(effectiveLastTurnHarness(session))
    session.usedHarnesses.forEach(::addOne)
    extraHarnesses.forEach(::addOne)
    return seen.toList()
}

/**
 * Minimal identity + lineage descriptor used by [orderSidebarTreeIndices] and
 * [buildSidebarTreeRows] so Desktop and Mobile share identical parent-child nesting
 * and connector topology rules. Mirrors Go `client.SidebarTreeNode`.
 */
data class SidebarTreeNode(
    val id: String,
    val parentSessionId: String = "",
)

/**
 * Visual tree topology metadata for one ordered row inside a sidebar group or bucket.
 * Mirrors Go `client.SidebarTreeRowMeta`:
 * - [depth]: `0` = root or detached child, `1` = direct child of an in-group parent, `2+` = deeper descendant.
 * - [nestedUnderParent]: `true` when [depth] > 0 (parent is rendered above in the same group).
 * - [hasNestedChildren]: `true` on a `depth == 0` row immediately followed by nested descendant rows.
 * - [outerStemContinues]: `true` when another root subtree follows this row's root ancestor in the same group.
 * - [isLastBranch]: for `depth == 0`, `!outerStemContinues`; for `depth > 0`, this row is the last nested descendant under its root parent.
 */
data class SidebarTreeRowMeta(
    val depth: Int,
    val nestedUnderParent: Boolean,
    val hasNestedChildren: Boolean,
    val outerStemContinues: Boolean,
    val isLastBranch: Boolean,
)

/**
 * Reorders an already-sorted list of [SidebarTreeNode] into deterministic cycle-safe DFS pre-order
 * where any node whose parent is present in the same list is placed immediately beneath its parent
 * while preserving the relative sort order among sibling roots and sibling children.
 * Mirrors Go `client.OrderSidebarTreeIndices`.
 */
fun orderSidebarTreeIndices(nodes: List<SidebarTreeNode>): List<Int> {
    val n = nodes.size
    if (n == 0) return emptyList()
    if (n == 1) return listOf(0)

    val inGroup = HashSet<String>(n)
    for (node in nodes) {
        val id = node.id.trim()
        if (id.isNotEmpty()) {
            inGroup.add(id)
        }
    }

    val childrenByParent = HashMap<String, MutableList<Int>>()
    val roots = ArrayList<Int>(n)
    for (i in 0 until n) {
        val node = nodes[i]
        val id = node.id.trim()
        val pid = node.parentSessionId.trim()
        if (id.isNotEmpty() && pid.isNotEmpty() && pid != id && pid in inGroup) {
            childrenByParent.getOrPut(pid) { mutableListOf() }.add(i)
        } else {
            roots.add(i)
        }
    }
    if (childrenByParent.isEmpty()) {
        return List(n) { it }
    }

    val visited = BooleanArray(n)
    val out = ArrayList<Int>(n)
    fun visit(idx: Int) {
        if (visited[idx]) return
        visited[idx] = true
        out.add(idx)
        val id = nodes[idx].id.trim()
        if (id.isEmpty()) return
        childrenByParent[id]?.forEach { childIdx ->
            visit(childIdx)
        }
    }

    for (r in roots) {
        visit(r)
    }
    // Cycle fallback: ensure any disconnected pure-cycle nodes are still emitted deterministically.
    for (i in 0 until n) {
        if (!visited[i]) {
            visit(i)
        }
    }
    return out
}

/**
 * Arranges an already-sorted list of [Session] so any child whose parent is present in the same
 * list appears directly beneath its parent, preserving sibling sort order.
 * Mirrors Go `client.OrderSessionsWithChildren`.
 */
fun orderSessionsWithChildren(list: List<Session>): List<Session> {
    if (list.size <= 1) return list
    val nodes = list.map { SidebarTreeNode(id = it.id, parentSessionId = it.parentSessionId) }
    val order = orderSidebarTreeIndices(nodes)
    return order.map { list[it] }
}

/**
 * Computes deterministic per-row nesting depth and tree connector metadata for an already-ordered
 * group/bucket of [SidebarTreeNode]. Only rows whose parent sits on the active contiguous ancestor
 * stack above them are nested; children separated from their parent across independent sub-buckets
 * (e.g., pinned vs settled in Attention view) stay detached at depth 0 instead of falsely branching
 * off an intervening root. Mirrors Go `client.BuildSidebarTreeRows`.
 */
fun buildSidebarTreeRows(nodes: List<SidebarTreeNode>): List<SidebarTreeRowMeta> {
    val n = nodes.size
    if (n == 0) return emptyList()

    val depth = IntArray(n)
    val rootIdx = IntArray(n)
    val stack = ArrayList<Int>(4)
    var lastRootIdx = 0

    for (i in 0 until n) {
        val node = nodes[i]
        val id = node.id.trim()
        val pid = node.parentSessionId.trim()
        var matchedPos = -1
        if (pid.isNotEmpty() && pid != id) {
            for (j in stack.lastIndex downTo 0) {
                if (nodes[stack[j]].id.trim() == pid) {
                    matchedPos = j
                    break
                }
            }
        }
        if (matchedPos >= 0) {
            while (stack.size > matchedPos + 1) {
                stack.removeAt(stack.lastIndex)
            }
            depth[i] = stack.size
            rootIdx[i] = stack[0]
            if (id.isNotEmpty()) {
                stack.add(i)
            }
        } else {
            depth[i] = 0
            rootIdx[i] = i
            lastRootIdx = i
            stack.clear()
            if (id.isNotEmpty()) {
                stack.add(i)
            }
        }
    }

    return List(n) { i ->
        val d = depth[i]
        val r = rootIdx[i]
        val outerContinues = r < lastRootIdx
        val isLast: Boolean
        val hasNested: Boolean
        if (d == 0) {
            isLast = !outerContinues
            hasNested = i + 1 < n && depth[i + 1] > 0 && rootIdx[i + 1] == r
        } else {
            isLast = i + 1 >= n || rootIdx[i + 1] != r
            hasNested = false
        }
        SidebarTreeRowMeta(
            depth = d,
            nestedUnderParent = d > 0,
            hasNestedChildren = hasNested,
            outerStemContinues = outerContinues,
            isLastBranch = isLast,
        )
    }
}

/**
 * Semantic connection tone rendered by the top-level host switcher across desktop and mobile
 * clients. Mirrors Go `internal/client/sidebar_group.go` (`HostSwitcherTone`).
 */
enum class HostSwitcherTone {
    LIVE,
    CONNECTING,
    OFFLINE,
}

/**
 * Scope mode presented by the top-level host switcher trigger across desktop and mobile
 * clients. Mirrors Go `internal/client/sidebar_group.go` (`HostSwitcherMode`).
 */
enum class HostSwitcherMode {
    EMPTY,
    SINGLE_HOST,
    ALL_HOSTS,
    SCOPED_HOST,
}

/**
 * Canonical Layer 1 projection backing the top-level host switcher trigger on both desktop
 * and mobile clients. Mirrors Go `client.HostSwitcherSummary`.
 */
data class HostSwitcherSummary(
    val mode: HostSwitcherMode,
    val tone: HostSwitcherTone,
    val selectedHostId: String = "",
    val selectedHostName: String = "",
    val selectedIsLocal: Boolean = false,
    val activeConnecting: Boolean = false,
    val connectingHostId: String = "",
    val connectingName: String = "",
    val connectingIsLocal: Boolean = false,
    val syncPercent: Int? = null,
    val liveCount: Int = 0,
    val totalCount: Int = 0,
    val reconnectHostId: String = "",
)

/**
 * Reports whether a host connection phase represents an active dial, relay fallback,
 * or initial sequence catch-up sync transition. Mirrors Go `client.IsHostPhaseConnectingOrSyncing`.
 */
fun isHostPhaseConnectingOrSyncing(phase: String): Boolean =
    when (phase.trim()) {
        ProtocolConstants.PHASE_CONNECTING_LOCAL,
        ProtocolConstants.PHASE_CONNECTING_SSH,
        ProtocolConstants.PHASE_CONNECTING_WSS,
        ProtocolConstants.PHASE_FALLBACK_RELAY,
        ProtocolConstants.PHASE_SYNCING_SEQ,
        -> true
        else -> false
    }

/**
 * Pure Kotlin Multiplatform fallback mirror of Go `internal/client/sidebar_group.go`
 * (`GroupSessions`). Zero `java.*` or Android platform imports so both Android JVM
 * and iOS Kotlin/Native compile cleanly.
 *
 * Production clients prefer Go's canonical `Bridge.GroupedSessionsJSON`; this fallback
 * computes identical 5-mode classification, top-level host scoping, and 2-order sorting
 * for Demo Mode, KMP stubs, offline previews, and unit tests.
 */
object SidebarGroupingFallback {

    private val canonicalHarnessOrder: List<String>
        get() = HarnessRegistry.builtinStructuredKinds.map(::normalizeHarnessKey)

    fun effectiveLastTurnHarness(session: Session): String =
        io.github.xinghe98.skein.protocol.effectiveLastTurnHarness(session)

    fun normalizeGroupMode(raw: String?): SessionGroupMode =
        SessionGroupMode.fromWireValue(raw)

    fun normalizeGroupMode(mode: SessionGroupMode): SessionGroupMode =
        if (mode == SessionGroupMode.HOST) SessionGroupMode.PROJECTS else mode

    fun nextGroupMode(current: SessionGroupMode): SessionGroupMode {
        val normalized = normalizeGroupMode(current)
        val all = SessionGroupMode.selectableModes
        val idx = all.indexOf(normalized)
        return if (idx >= 0) all[(idx + 1) % all.size] else SessionGroupMode.PROJECTS
    }

    /**
     * Reports whether the given host metadata refers to the local workstation host.
     * Mirrors Go `client.IsLocalHostIdentity`.
     */
    fun isLocalHostIdentity(
        hostId: String,
        hostName: String,
        transport: String,
    ): Boolean {
        val t = transport.trim().lowercase()
        if (t == ProtocolConstants.TRANSPORT_LOCAL) {
            return true
        }
        if (t.isNotEmpty()) {
            return false
        }
        val id = hostId.trim()
        val name = hostName.trim()
        return id == "host-local" || id == "local" || name.equals("local", ignoreCase = true)
    }

    /**
     * Builds the canonical, deterministically ordered list of hosts for top-level sidebar
     * host scoping. Defaults to [SessionSortOrder.MANUAL] (local host first, then remote
     * hosts alphabetically by name, tie-breaking by host ID); when given [SessionSortOrder.UPDATED]
     * or [SessionSortOrder.CREATED], sorts hosts globally descending by the latest timestamp
     * across each host's unarchived, non-ephemeral sessions (falling back to project timestamps).
     * Mirrors Go `client.BuildSidebarHostScopeEntries` / `BuildSidebarHostScopeEntriesSorted`.
     */
    fun buildSidebarHostScopeEntries(
        snap: StateSnapshot,
        sortOrder: SessionSortOrder = SessionSortOrder.MANUAL,
    ): List<SidebarHostScopeEntry> =
        buildSidebarHostScopeEntries(
            hosts = snap.hosts,
            projects = snap.projects,
            sessions = snap.sessions.values.toList(),
            sortOrder = sortOrder,
        )

    /**
     * Direct UI overload of [buildSidebarHostScopeEntries] mirroring Go
     * `client.BuildSidebarHostScopeEntriesSorted`.
     */
    fun buildSidebarHostScopeEntries(
        hosts: List<HostState>,
        projects: List<Project>,
        sessions: List<Session>,
        sortOrder: SessionSortOrder = SessionSortOrder.MANUAL,
    ): List<SidebarHostScopeEntry> {
        class MutableHostScopeEntry(
            val hostId: String,
            var name: String,
            var transport: String = "",
            var isLocal: Boolean = false,
            var connected: Boolean = false,
            var projectCount: Int = 0,
            var sessionCount: Int = 0,
        )

        val byId = LinkedHashMap<String, MutableHostScopeEntry>(hosts.size)
        fun ensure(rawId: String): MutableHostScopeEntry {
            val hid = rawId.trim().ifEmpty { "host-local" }
            return byId.getOrPut(hid) {
                MutableHostScopeEntry(
                    hostId = hid,
                    name = hid,
                    isLocal = isLocalHostIdentity(hid, hid, ""),
                )
            }
        }

        for (hs in hosts) {
            val hid = hs.host.id.trim()
            if (hid.isEmpty()) continue
            val e = ensure(hid)
            val name = hs.host.name.trim()
            if (name.isNotEmpty()) {
                e.name = name
            }
            val tr = hs.activeMode.trim().ifEmpty { hs.host.mode.trim() }
            if (tr.isNotEmpty()) {
                e.transport = tr
            }
            e.isLocal = isLocalHostIdentity(hid, e.name, e.transport)
            e.connected = hs.phase == ProtocolConstants.PHASE_LIVE || hs.host.connected
        }

        val seenProj = HashSet<String>(projects.size)
        for (p in projects) {
            val pid = p.id.trim()
            if (pid.isNotEmpty() && !seenProj.add(pid)) {
                continue
            }
            ensure(p.hostId).projectCount += 1
        }

        val seenSessions = HashSet<String>(sessions.size)
        for (sess in sessions) {
            if (sess.ephemeral || sess.archived) {
                continue
            }
            val sid = sess.id.trim()
            if (sid.isNotEmpty() && !seenSessions.add(sid)) {
                continue
            }
            ensure(sess.hostId).sessionCount += 1
        }

        val entries = byId.values.map { e ->
            SidebarHostScopeEntry(
                hostId = e.hostId,
                name = e.name,
                transport = e.transport,
                isLocal = e.isLocal,
                connected = e.connected,
                projectCount = e.projectCount,
                sessionCount = e.sessionCount,
            )
        }
        return sortSidebarHostScopeEntries(
            entries = entries,
            projects = projects,
            sessions = sessions,
            sortOrder = sortOrder,
        )
    }

    /**
     * Orders host scope entries according to [sortOrder], mirroring Go
     * `client.SortSidebarHostScopeEntries`.
     */
    fun sortSidebarHostScopeEntries(
        entries: List<SidebarHostScopeEntry>,
        projects: List<Project>,
        sessions: List<Session>,
        sortOrder: SessionSortOrder,
    ): List<SidebarHostScopeEntry> {
        if (entries.size <= 1) return entries.toList()
        val maxSessionTS = HashMap<String, Long>()
        val maxProjectTS = HashMap<String, Long>()
        if (sortOrder != SessionSortOrder.MANUAL) {
            for (sess in sessions) {
                if (sess.ephemeral || sess.archived) continue
                val ts = resolveSortEpochMillis(sess, sortOrder) ?: continue
                val hid = sess.hostId.trim().ifEmpty { "host-local" }
                val prev = maxSessionTS[hid]
                if (prev == null || ts > prev) {
                    maxSessionTS[hid] = ts
                }
            }
            for (proj in projects) {
                val ts = resolveProjectSortEpochMillis(proj, sortOrder) ?: continue
                val hid = proj.hostId.trim().ifEmpty { "host-local" }
                val prev = maxProjectTS[hid]
                if (prev == null || ts > prev) {
                    maxProjectTS[hid] = ts
                }
            }
        }
        fun effectiveHostTS(hostId: String): Long? {
            val hid = hostId.trim().ifEmpty { "host-local" }
            return maxSessionTS[hid] ?: maxProjectTS[hid]
        }
        return entries.sortedWith(
            Comparator { a, b ->
                if (sortOrder != SessionSortOrder.MANUAL) {
                    val timeCmp = compareEpochDesc(effectiveHostTS(a.hostId), effectiveHostTS(b.hostId))
                    if (timeCmp != 0) return@Comparator timeCmp
                }
                if (a.isLocal != b.isLocal) return@Comparator if (a.isLocal) -1 else 1
                val nameCmp = a.name.trim().lowercase().compareTo(b.name.trim().lowercase())
                if (nameCmp != 0) return@Comparator nameCmp
                a.hostId.compareTo(b.hostId)
            },
        )
    }

    /**
     * Orders projects according to [sortOrder], mirroring Go `client.SortProjectsBySidebarOrder`.
     */
    fun sortProjectsForSidebar(
        projects: List<Project>,
        sessions: List<Session>,
        sortOrder: SessionSortOrder,
    ): List<Project> {
        if (projects.size <= 1) return projects.toList()
        if (sortOrder == SessionSortOrder.MANUAL) {
            return sortProjectsByManualOrderStable(projects)
        }
        val maxSessionTS = HashMap<String, Long>()
        for (sess in sessions) {
            if (sess.ephemeral || sess.archived) continue
            val pid = sess.projectId.trim()
            if (pid.isEmpty()) continue
            val ts = resolveSortEpochMillis(sess, sortOrder) ?: continue
            val prev = maxSessionTS[pid]
            if (prev == null || ts > prev) {
                maxSessionTS[pid] = ts
            }
        }
        fun effectiveProjTS(proj: Project): Long? =
            maxSessionTS[proj.id.trim()] ?: resolveProjectSortEpochMillis(proj, sortOrder)
        return projects.sortedWith(
            Comparator { a, b ->
                val timeCmp = compareEpochDesc(effectiveProjTS(a), effectiveProjTS(b))
                if (timeCmp != 0) return@Comparator timeCmp
                val aManual = a.sortOrder > 0
                val bManual = b.sortOrder > 0
                if (aManual != bManual) return@Comparator if (aManual) -1 else 1
                if (aManual && a.sortOrder != b.sortOrder) return@Comparator a.sortOrder.compareTo(b.sortOrder)
                val nameCmp = a.name.trim().lowercase().compareTo(b.name.trim().lowercase())
                if (nameCmp != 0) return@Comparator nameCmp
                a.id.compareTo(b.id)
            },
        )
    }

    /**
     * Validates the active host filter against available host entries. Returns `""` (All Hosts)
     * when fewer than 2 hosts exist or the previously selected host is no longer present.
     * Mirrors Go `client.NormalizeSidebarHostFilter`.
     */
    fun normalizeSidebarHostFilter(
        hostId: String,
        entries: List<SidebarHostScopeEntry>,
    ): String {
        val trimmed = hostId.trim()
        if (trimmed.isEmpty() || entries.size < 2) {
            return ""
        }
        return if (entries.any { it.hostId.trim() == trimmed }) trimmed else ""
    }

    /**
     * Derives the canonical top-level host switcher state from the ordered host scope entries,
     * live [HostState] list, and active scope filter. When scoped to a specific host in
     * multi-host mode, connection tone and inline reconnect target strictly reflect that
     * selected host rather than global connectivity across unrelated hosts.
     * Mirrors Go `client.BuildHostSwitcherSummary`.
     */
    fun buildHostSwitcherSummary(
        entries: List<SidebarHostScopeEntry>,
        hosts: List<HostState>,
        selectedHostFilter: String,
    ): HostSwitcherSummary {
        val hostsById = HashMap<String, HostState>(hosts.size)
        for (hs in hosts) {
            val hid = hs.host.id.trim()
            if (hid.isEmpty()) continue
            if (hid !in hostsById) {
                hostsById[hid] = hs
            }
        }

        fun isEntryLive(e: SidebarHostScopeEntry, hs: HostState?): Boolean {
            if (hs != null) {
                return hs.phase == ProtocolConstants.PHASE_LIVE ||
                    (hs.host.connected && !isHostPhaseConnectingOrSyncing(hs.phase))
            }
            if (hosts.isEmpty()) {
                return e.connected || e.isLocal
            }
            return e.connected
        }

        fun resolveHostState(hostId: String): HostState? {
            val hid = hostId.trim().ifEmpty { "host-local" }
            return hostsById[hid]
        }

        fun resolveSyncPercent(hs: HostState?): Int? {
            if (hs == null || hs.phase != ProtocolConstants.PHASE_SYNCING_SEQ) {
                return null
            }
            return calculateSyncProgressPercent(hs.syncLocalSeq, hs.syncTargetSeq)
        }

        val total = entries.size
        if (total == 0) {
            for (hs in hosts) {
                if (isHostPhaseConnectingOrSyncing(hs.phase)) {
                    val hid = hs.host.id.trim()
                    val name = hs.host.name.trim().ifEmpty { hid }
                    val tr = hs.activeMode.trim().ifEmpty { hs.host.mode.trim() }
                    return HostSwitcherSummary(
                        mode = HostSwitcherMode.EMPTY,
                        tone = HostSwitcherTone.CONNECTING,
                        activeConnecting = true,
                        connectingHostId = hid,
                        connectingName = name,
                        connectingIsLocal = isLocalHostIdentity(hid, name, tr),
                        syncPercent = resolveSyncPercent(hs),
                    )
                }
            }
            return HostSwitcherSummary(
                mode = HostSwitcherMode.EMPTY,
                tone = HostSwitcherTone.OFFLINE,
            )
        }

        var liveCount = 0
        var firstConnectingEntry: SidebarHostScopeEntry? = null
        var firstConnectingHs: HostState? = null
        var firstOfflineReconnectId = ""

        for (e in entries) {
            val hs = resolveHostState(e.hostId)
            if (hs != null && isHostPhaseConnectingOrSyncing(hs.phase) && firstConnectingHs == null) {
                firstConnectingEntry = e
                firstConnectingHs = hs
            }
            if (isEntryLive(e, hs)) {
                liveCount += 1
            } else if (firstOfflineReconnectId.isEmpty() && hs != null && !isHostPhaseConnectingOrSyncing(hs.phase)) {
                val hid = hs.host.id.trim()
                if (hid.isNotEmpty()) {
                    firstOfflineReconnectId = hid
                }
            }
        }

        val effFilter = normalizeSidebarHostFilter(selectedHostFilter, entries)
        fun applyFocusedEntry(mode: HostSwitcherMode, e: SidebarHostScopeEntry): HostSwitcherSummary {
            val hs = resolveHostState(e.hostId)
            if (hs != null && isHostPhaseConnectingOrSyncing(hs.phase)) {
                return HostSwitcherSummary(
                    mode = mode,
                    tone = HostSwitcherTone.CONNECTING,
                    selectedHostId = e.hostId,
                    selectedHostName = e.name,
                    selectedIsLocal = e.isLocal,
                    activeConnecting = true,
                    connectingHostId = e.hostId,
                    connectingName = e.name,
                    connectingIsLocal = e.isLocal,
                    syncPercent = resolveSyncPercent(hs),
                    liveCount = liveCount,
                    totalCount = total,
                )
            }
            if (isEntryLive(e, hs)) {
                return HostSwitcherSummary(
                    mode = mode,
                    tone = HostSwitcherTone.LIVE,
                    selectedHostId = e.hostId,
                    selectedHostName = e.name,
                    selectedIsLocal = e.isLocal,
                    liveCount = liveCount,
                    totalCount = total,
                )
            }
            return HostSwitcherSummary(
                mode = mode,
                tone = HostSwitcherTone.OFFLINE,
                selectedHostId = e.hostId,
                selectedHostName = e.name,
                selectedIsLocal = e.isLocal,
                liveCount = liveCount,
                totalCount = total,
                reconnectHostId = hs?.host?.id?.trim().orEmpty(),
            )
        }

        if (total == 1) {
            return applyFocusedEntry(HostSwitcherMode.SINGLE_HOST, entries[0])
        }

        if (effFilter.isNotEmpty()) {
            val scoped = entries.firstOrNull { it.hostId.trim() == effFilter }
            if (scoped != null) {
                return applyFocusedEntry(HostSwitcherMode.SCOPED_HOST, scoped)
            }
        }

        if (firstConnectingHs != null && firstConnectingEntry != null) {
            return HostSwitcherSummary(
                mode = HostSwitcherMode.ALL_HOSTS,
                tone = HostSwitcherTone.CONNECTING,
                activeConnecting = true,
                connectingHostId = firstConnectingEntry.hostId,
                connectingName = firstConnectingEntry.name,
                connectingIsLocal = firstConnectingEntry.isLocal,
                syncPercent = resolveSyncPercent(firstConnectingHs),
                liveCount = liveCount,
                totalCount = total,
            )
        }
        if (liveCount > 0) {
            return HostSwitcherSummary(
                mode = HostSwitcherMode.ALL_HOSTS,
                tone = HostSwitcherTone.LIVE,
                liveCount = liveCount,
                totalCount = total,
            )
        }
        return HostSwitcherSummary(
            mode = HostSwitcherMode.ALL_HOSTS,
            tone = HostSwitcherTone.OFFLINE,
            liveCount = liveCount,
            totalCount = total,
            reconnectHostId = firstOfflineReconnectId,
        )
    }

    /**
     * Returns a [StateSnapshot] scoped to [hostId], or [snap] untouched when [hostId] is blank
     * (All Hosts). Mirrors Go `client.FilterSnapshotByHost`.
     */
    fun filterSnapshotByHost(snap: StateSnapshot, hostId: String): StateSnapshot {
        val target = hostId.trim()
        if (target.isEmpty()) return snap
        fun matchesHost(raw: String): Boolean {
            val hid = raw.trim().ifEmpty { "host-local" }
            return hid == target
        }

        val hosts = snap.hosts.filter { matchesHost(it.host.id) }
        val projects = snap.projects.filter { matchesHost(it.hostId) }
        val sessions = LinkedHashMap<String, Session>()
        val keptSessionIds = HashSet<String>()
        snap.sessions.forEach { (k, s) ->
            if (matchesHost(s.hostId)) {
                sessions[k] = s
                val sid = s.id.trim()
                if (sid.isNotEmpty()) keptSessionIds.add(sid)
            }
        }
        val approvals = LinkedHashMap<String, List<ApprovalRequest>>()
        snap.approvals.forEach { (sid, list) ->
            if (sid in sessions || sid.trim() in keptSessionIds) {
                approvals[sid] = list
            }
        }
        return snap.copy(
            hosts = hosts,
            projects = projects,
            sessions = sessions,
            approvals = approvals,
        )
    }

    fun normalizeSortOrder(raw: String?): SessionSortOrder =
        SessionSortOrder.fromWireValue(raw)

    /**
     * Canonical cross-platform project display comparator mirroring Go
     * `client.CompareProjectsForDisplay`:
     *  1. `hostId` ascending (host partitioning)
     *  2. Manually ordered projects (`sortOrder > 0`) before unordered (`sortOrder <= 0`)
     *  3. Ascending positive `sortOrder`
     *  4. Deterministic tie-break by project `id` ascending
     */
    fun compareProjectsForDisplay(a: Project, b: Project): Int {
        val hostCmp = a.hostId.compareTo(b.hostId)
        if (hostCmp != 0) return hostCmp
        val aManual = a.sortOrder > 0
        val bManual = b.sortOrder > 0
        if (aManual != bManual) return if (aManual) -1 else 1
        if (aManual && a.sortOrder != b.sortOrder) return a.sortOrder.compareTo(b.sortOrder)
        return a.id.compareTo(b.id)
    }

    /**
     * Returns a new list of [projects] sorted using [compareProjectsForDisplay].
     * Mirrors Go `client.SortProjectsForDisplay`.
     */
    fun sortProjectsForDisplay(projects: List<Project>): List<Project> {
        if (projects.size <= 1) return projects.toList()
        return projects.sortedWith(Comparator(::compareProjectsForDisplay))
    }

    /**
     * Stably orders projects with a positive manual `sortOrder` ahead of unordered
     * (`sortOrder <= 0`) projects while preserving input order among equal or unordered entries.
     * Mirrors Go `client.SortProjectsByManualOrderStable`.
     */
    fun sortProjectsByManualOrderStable(projects: List<Project>): List<Project> {
        if (projects.size <= 1 || projects.none { it.sortOrder > 0 }) {
            return projects
        }
        return projects.sortedWith(
            Comparator { a, b ->
                val aManual = a.sortOrder > 0
                val bManual = b.sortOrder > 0
                when {
                    aManual != bManual -> if (aManual) -1 else 1
                    aManual && a.sortOrder != b.sortOrder -> a.sortOrder.compareTo(b.sortOrder)
                    else -> 0
                }
            },
        )
    }

    /**
     * Merges a newly opened or reopened [opened] project into [existing] while mirroring
     * daemon `handleProjectOpen` ordering semantics:
     * - Reopening an existing project updates it in place and preserves its positive `sortOrder`
     *   if [opened] omits one.
     * - Opening a brand-new project places it at the front of its host (`sortOrder = 1`) and
     *   shifts all previously tracked projects on that host behind it (`2..N`) in their prior
     *   display order.
     */
    fun mergeOpenedProjectForDisplay(
        existing: List<Project>,
        opened: Project,
    ): List<Project> {
        val openedId = opened.id.trim()
        if (openedId.isEmpty()) return sortProjectsForDisplay(existing)
        val prev = existing.firstOrNull { it.id == openedId }
        if (prev != null) {
            val resolved = if (opened.sortOrder <= 0 && prev.sortOrder > 0) {
                opened.copy(sortOrder = prev.sortOrder)
            } else {
                opened
            }
            return sortProjectsForDisplay(
                existing.map { if (it.id == openedId) resolved else it },
            )
        }
        val targetHost = opened.hostId.trim()
        val sameHost = ArrayList<Project>()
        val otherHosts = ArrayList<Project>()
        for (p in existing) {
            if (p.hostId.trim() == targetHost) {
                sameHost.add(p)
            } else {
                otherHosts.add(p)
            }
        }
        val orderedSameHost = sortProjectsForDisplay(sameHost)
        val placedOpened = opened.copy(sortOrder = 1)
        val shiftedSameHost = orderedSameHost.mapIndexed { idx, p ->
            p.copy(sortOrder = idx + 2)
        }
        return sortProjectsForDisplay(otherHosts + placedOpened + shiftedSameHost)
    }

    /**
     * Returns a new deduplicated list with the element at [fromIndex] moved to [toIndex]
     * (clamped to valid bounds), or `null` when [currentIds] has fewer than 2 entries or
     * the move is a no-op. Mirrors Go `client.ReorderProjectIDs`.
     */
    fun reorderProjectIds(
        currentIds: List<String>,
        fromIndex: Int,
        toIndex: Int,
    ): List<String>? {
        val clean = ArrayList<String>(currentIds.size)
        val seen = HashSet<String>(currentIds.size)
        for (raw in currentIds) {
            val id = raw.trim()
            if (id.isEmpty() || !seen.add(id)) continue
            clean.add(id)
        }
        if (clean.size < 2 || fromIndex !in clean.indices) return null
        val clampedTo = toIndex.coerceIn(0, clean.lastIndex)
        if (fromIndex == clampedTo) return null
        val moved = clean.removeAt(fromIndex)
        clean.add(clampedTo, moved)
        return clean
    }

    /**
     * Maps a reorder gesture performed over a filtered subset of visible project IDs back onto
     * [allHostIds] so filtered-out projects retain their relative positions and are never lost.
     * Returns `null` when the move is invalid or a no-op.
     * Mirrors Go `client.ReorderVisibleProjectIDs`.
     */
    fun reorderVisibleProjectIds(
        allHostIds: List<String>,
        visibleIds: List<String>,
        draggedId: String,
        targetId: String,
        insertAfter: Boolean,
    ): List<String>? {
        val dragged = draggedId.trim()
        val target = targetId.trim()
        if (dragged.isEmpty() || target.isEmpty() || dragged == target) return null
        val full = ArrayList<String>(allHostIds.size)
        val seen = HashSet<String>(allHostIds.size)
        for (raw in allHostIds) {
            val id = raw.trim()
            if (id.isEmpty() || !seen.add(id)) continue
            full.add(id)
        }
        if (full.size < 2) return null
        val dragIdx = full.indexOf(dragged)
        val targetIdx = full.indexOf(target)
        if (dragIdx < 0 || targetIdx < 0) return null

        val without = ArrayList<String>(full.size - 1).apply {
            for (i in full.indices) {
                if (i != dragIdx) add(full[i])
            }
        }
        val targetPosInWithout = without.indexOf(target)
        if (targetPosInWithout < 0) return null
        val insertPos = if (insertAfter) targetPosInWithout + 1 else targetPosInWithout

        val out = ArrayList<String>(full.size).apply {
            addAll(without.subList(0, insertPos))
            add(dragged)
            addAll(without.subList(insertPos, without.size))
        }
        if (out == full) return null
        @Suppress("UNUSED_EXPRESSION")
        visibleIds
        return out
    }

    fun normalizeHarnessKey(raw: String): String {
        val norm = HarnessRegistry.normalizeKind(raw)
        return if (norm == ProtocolConstants.HARNESS_AGY) CANONICAL_HARNESS_ANTIGRAVITY else norm
    }

    /**
     * Resolves the effective status for [sessionStatusBucket], promoting sessions with in-flight
     * streaming messages, uncompleted thought blocks, or active child subagents to `running`
     * unless they are already waiting for approval or errored (mirrors Go `internal/client/sidebar_group.go`).
     */
    internal fun effectiveStatusForBucket(
        sess: Session,
        timeline: SessionTimeline?,
        hasActiveSubagents: Boolean = false,
    ): String {
        val norm = sess.status.trim().lowercase()
        return if (norm != ProtocolConstants.SESSION_WAITING_APPROVAL &&
            norm != ProtocolConstants.SESSION_ERROR &&
            (isSessionEffectivelyRunning(sess, timeline) || (hasActiveSubagents && !sess.archived))
        ) {
            ProtocolConstants.SESSION_RUNNING
        } else {
            sess.status
        }
    }

    /**
     * Classifies a session into the three canonical attention/status tiers:
     * `"needs_you"`, `"working"`, or `"settled"`.
     */
    fun sessionStatusBucket(status: String, hasPendingApproval: Boolean): String {
        val norm = status.trim().lowercase()
        if (hasPendingApproval ||
            norm == ProtocolConstants.SESSION_WAITING_APPROVAL ||
            norm == ProtocolConstants.SESSION_ERROR
        ) {
            return ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU
        }
        if (norm == ProtocolConstants.SESSION_RUNNING) {
            return ProtocolConstants.SIDEBAR_STATUS_WORKING
        }
        return ProtocolConstants.SIDEBAR_STATUS_SETTLED
    }

    /**
     * Classifies and sorts projected sessions from [snap] according to [mode], [sortOrder],
     * and optional case-insensitive substring [query].
     */
    fun groupSessions(
        snap: StateSnapshot,
        mode: SessionGroupMode = SessionGroupMode.PROJECTS,
        sortOrder: SessionSortOrder = SessionSortOrder.UPDATED,
        query: String = "",
    ): List<SidebarGroup> {
        val q = query.trim().lowercase()
        val projectById = HashMap<String, Project>(snap.projects.size).apply {
            snap.projects.forEach { proj ->
                val pid = proj.id.trim()
                if (pid.isNotEmpty() && !containsKey(pid)) {
                    put(pid, proj)
                }
            }
        }
        val hostById = HashMap<String, HostState>(snap.hosts.size).apply {
            snap.hosts.forEach { hs ->
                val hid = hs.host.id.trim()
                if (hid.isNotEmpty() && !containsKey(hid)) {
                    put(hid, hs)
                }
            }
        }

        val seenSessionIds = HashSet<String>(snap.sessions.size)
        val sessions = ArrayList<Session>(snap.sessions.size)
        val allVisibleSessions = ArrayList<Session>(snap.sessions.size)
        for (sess in snap.sessions.values) {
            val sid = sess.id.trim()
            if (sid.isEmpty() || !seenSessionIds.add(sid)) {
                continue
            }
            if (sess.ephemeral) {
                continue
            }
            val normalizedSess = if (sid == sess.id) sess else sess.copy(id = sid)
            if (!normalizedSess.archived) {
                allVisibleSessions.add(normalizedSess)
            }
            if (q.isNotEmpty() &&
                !sessionMatchesSidebarQuery(
                    normalizedSess,
                    projectById[normalizedSess.projectId.trim()],
                    hostById[normalizedSess.hostId.trim()],
                    q,
                )
            ) {
                continue
            }
            sessions.add(normalizedSess)
        }
        sortSessionsForSidebar(sessions, sortOrder)

        val effectiveMode = normalizeGroupMode(mode)
        val rawGroups = when (effectiveMode) {
            SessionGroupMode.PROJECTS,
            SessionGroupMode.HOST,
            -> {
                val (pinned, unpinned) = splitPinnedSessions(sessions)
                prependPinnedGroup(
                    pinned,
                    groupSessionsByProject(snap, unpinned, allVisibleSessions, projectById, hostById, q, sortOrder),
                )
            }
            SessionGroupMode.ATTENTION -> groupSessionsForAttention(snap, sessions)
            SessionGroupMode.STATUS -> {
                val (pinned, unpinned) = splitPinnedSessions(sessions)
                prependPinnedGroup(pinned, groupSessionsByStatus(snap, unpinned))
            }
            SessionGroupMode.HARNESS -> {
                val (pinned, unpinned) = splitPinnedSessions(sessions)
                prependPinnedGroup(pinned, groupSessionsByHarness(snap, unpinned))
            }
            SessionGroupMode.RECENT -> {
                val ids = orderSessionsWithChildren(sessions).map { it.id }.distinct()
                if (ids.isEmpty()) {
                    emptyList()
                } else {
                    listOf(
                        SidebarGroup(
                            key = "recent",
                            kind = "recent",
                            label = "recent",
                            sessionIds = ids,
                            totalCount = ids.size,
                        ),
                    )
                }
            }
        }
        return sanitizeGroups(rawGroups)
    }

    fun sanitizeGroups(groups: List<SidebarGroup>): List<SidebarGroup> {
        if (groups.isEmpty()) return emptyList()
        val byKey = LinkedHashMap<String, SidebarGroup>(groups.size)
        for (group in groups) {
            val cleanKey = group.key.trim()
            if (cleanKey.isEmpty()) continue
            val cleanIds = group.sessionIds.map { it.trim() }.filter { it.isNotEmpty() }.distinct()
            val existing = byKey[cleanKey]
            if (existing == null) {
                byKey[cleanKey] = if (
                    cleanKey == group.key &&
                    cleanIds == group.sessionIds &&
                    group.totalCount == cleanIds.size
                ) {
                    group
                } else {
                    group.copy(
                        key = cleanKey,
                        sessionIds = cleanIds,
                        totalCount = cleanIds.size,
                    )
                }
            } else {
                val mergedIds = (existing.sessionIds + cleanIds).distinct()
                byKey[cleanKey] = existing.copy(
                    sessionIds = mergedIds,
                    totalCount = mergedIds.size,
                )
            }
        }
        return ArrayList(byKey.values)
    }

    fun groupSessions(
        snap: StateSnapshot,
        mode: String,
        sortOrder: String,
        query: String = "",
    ): List<SidebarGroup> = groupSessions(
        snap = snap,
        mode = normalizeGroupMode(mode),
        sortOrder = normalizeSortOrder(sortOrder),
        query = query,
    )

    private fun splitPinnedSessions(sessions: List<Session>): Pair<List<Session>, List<Session>> {
        val pinned = ArrayList<Session>()
        val unpinned = ArrayList<Session>(sessions.size)
        for (sess in sessions) {
            if (sess.pinned && !sess.archived) {
                pinned.add(sess)
            } else {
                unpinned.add(sess)
            }
        }
        return pinned to unpinned
    }

    private fun prependPinnedGroup(pinned: List<Session>, groups: List<SidebarGroup>): List<SidebarGroup> {
        if (pinned.isEmpty()) return groups
        val ids = orderSessionsWithChildren(pinned).map { it.id }.distinct()
        if (ids.isEmpty()) return groups
        val out = ArrayList<SidebarGroup>(groups.size + 1)
        out.add(
            SidebarGroup(
                key = ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED,
                kind = ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED,
                label = ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED,
                sessionIds = ids,
                totalCount = ids.size,
            ),
        )
        out.addAll(groups)
        return out
    }

    private fun groupSessionsByProject(
        snap: StateSnapshot,
        sessions: List<Session>,
        allVisibleSessions: List<Session>,
        projectById: Map<String, Project>,
        hostById: Map<String, HostState>,
        query: String,
        sortOrder: SessionSortOrder,
    ): List<SidebarGroup> {
        val byProj = LinkedHashMap<String, MutableList<Session>>()
        for (sess in sessions) {
            val pid = sess.projectId.trim().ifEmpty { "unassigned" }
            byProj.getOrPut(pid) { mutableListOf() }.add(sess)
        }

        val maxSessionTS = HashMap<String, Long>()
        if (sortOrder != SessionSortOrder.MANUAL) {
            for (sess in allVisibleSessions) {
                if (sess.ephemeral || sess.archived) continue
                val pid = sess.projectId.trim().ifEmpty { "unassigned" }
                val ts = resolveSortEpochMillis(sess, sortOrder) ?: continue
                val prev = maxSessionTS[pid]
                if (prev == null || ts > prev) {
                    maxSessionTS[pid] = ts
                }
            }
        }

        data class ProjectGroupCandidate(
            val group: SidebarGroup,
            val sortOrder: Int,
            val effTS: Long?,
        )

        val orderedProjects = if (sortOrder == SessionSortOrder.MANUAL) {
            sortProjectsByManualOrderStable(snap.projects)
        } else {
            snap.projects
        }
        val candidates = ArrayList<ProjectGroupCandidate>(orderedProjects.size)
        val seen = HashSet<String>(orderedProjects.size)

        for (proj in orderedProjects) {
            val projId = proj.id.trim()
            if (projId.isEmpty() || !seen.add(projId)) {
                continue
            }
            val list = byProj[projId].orEmpty()
            if (query.isNotEmpty() && list.isEmpty()) {
                continue
            }
            val hostLabel = hostById[proj.hostId.trim()]?.host?.name?.trim()?.takeIf { it.isNotEmpty() } ?: proj.hostId
            val ids = orderSessionsWithChildren(list).map { it.id }.distinct()
            val effTS = maxSessionTS[projId] ?: resolveProjectSortEpochMillis(proj, sortOrder)
            candidates.add(
                ProjectGroupCandidate(
                    group = SidebarGroup(
                        key = "project:$projId",
                        kind = "project",
                        label = proj.name.trim().ifEmpty { projId },
                        subtitle = hostLabel,
                        projectId = projId,
                        hostId = proj.hostId,
                        sessionIds = ids,
                        totalCount = ids.size,
                    ),
                    sortOrder = proj.sortOrder,
                    effTS = effTS,
                ),
            )
        }

        val orphanIds = byProj.keys.filter { it !in seen }.sorted()
        for (pid in orphanIds) {
            val list = byProj[pid].orEmpty()
            val ids = orderSessionsWithChildren(list).map { it.id }.distinct()
            val proj = projectById[pid]
            val label = proj?.name?.trim()?.takeIf { it.isNotEmpty() } ?: pid
            val effTS = maxSessionTS[pid] ?: proj?.let { resolveProjectSortEpochMillis(it, sortOrder) }
            candidates.add(
                ProjectGroupCandidate(
                    group = SidebarGroup(
                        key = "project:$pid",
                        kind = "project",
                        label = label,
                        projectId = pid,
                        sessionIds = ids,
                        totalCount = ids.size,
                    ),
                    sortOrder = proj?.sortOrder ?: 0,
                    effTS = effTS,
                ),
            )
        }

        val finalCandidates = if (sortOrder != SessionSortOrder.MANUAL && candidates.size > 1) {
            candidates.sortedWith(
                Comparator { a, b ->
                    val timeCmp = compareEpochDesc(a.effTS, b.effTS)
                    if (timeCmp != 0) return@Comparator timeCmp
                    val aManual = a.sortOrder > 0
                    val bManual = b.sortOrder > 0
                    if (aManual != bManual) return@Comparator if (aManual) -1 else 1
                    if (aManual && a.sortOrder != b.sortOrder) return@Comparator a.sortOrder.compareTo(b.sortOrder)
                    val labelCmp = a.group.label.trim().lowercase().compareTo(b.group.label.trim().lowercase())
                    if (labelCmp != 0) return@Comparator labelCmp
                    a.group.projectId.compareTo(b.group.projectId)
                },
            )
        } else {
            candidates
        }
        return finalCandidates.map { it.group }
    }

    private fun groupSessionsForAttention(
        snap: StateSnapshot,
        sessions: List<Session>,
    ): List<SidebarGroup> {
        val activeSubsByParent = buildActiveSubagentsByParent(snap)
        val pinned = ArrayList<Session>()
        val needsYou = ArrayList<Session>()
        val working = ArrayList<Session>()
        val settled = ArrayList<Session>()
        for (sess in sessions) {
            if (sess.pinned && !sess.archived) {
                pinned.add(sess)
                continue
            }
            val subRollup = rollupParentActiveSubagents(activeSubsByParent, sess.id)
            val hasAppr = snap.approvals[sess.id].orEmpty().isNotEmpty() ||
                sess.unreadApprovals > 0 ||
                subRollup.waitingApproval
            val effStatus = effectiveStatusForBucket(sess, snap.timelines[sess.id], subRollup.count > 0)
            when (sessionStatusBucket(effStatus, hasAppr)) {
                ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU -> needsYou.add(sess)
                ProtocolConstants.SIDEBAR_STATUS_WORKING -> working.add(sess)
                else -> settled.add(sess)
            }
        }
        sortSessionsByWaitingSinceAsc(needsYou, snap, activeSubsByParent)
        sortSessionsByWorkingSinceAsc(working, snap, activeSubsByParent)
        val ordered = ArrayList<String>(sessions.size).apply {
            orderSessionsWithChildren(pinned).forEach { add(it.id) }
            orderSessionsWithChildren(needsYou).forEach { add(it.id) }
            orderSessionsWithChildren(working).forEach { add(it.id) }
            orderSessionsWithChildren(settled).forEach { add(it.id) }
        }.distinct()
        if (ordered.isEmpty()) return emptyList()
        return listOf(
            SidebarGroup(
                key = "attention",
                kind = "attention",
                label = "attention",
                sessionIds = ordered,
                totalCount = ordered.size,
            ),
        )
    }

    private fun groupSessionsByStatus(
        snap: StateSnapshot,
        sessions: List<Session>,
    ): List<SidebarGroup> {
        val activeSubsByParent = buildActiveSubagentsByParent(snap)
        val buckets = LinkedHashMap<String, MutableList<Session>>(3).apply {
            put(ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU, mutableListOf())
            put(ProtocolConstants.SIDEBAR_STATUS_WORKING, mutableListOf())
            put(ProtocolConstants.SIDEBAR_STATUS_SETTLED, mutableListOf())
        }
        for (sess in sessions) {
            val subRollup = rollupParentActiveSubagents(activeSubsByParent, sess.id)
            val hasAppr = snap.approvals[sess.id].orEmpty().isNotEmpty() ||
                sess.unreadApprovals > 0 ||
                subRollup.waitingApproval
            val effStatus = effectiveStatusForBucket(sess, snap.timelines[sess.id], subRollup.count > 0)
            val bucket = sessionStatusBucket(effStatus, hasAppr)
            buckets.getValue(bucket).add(sess)
        }

        sortSessionsByWaitingSinceAsc(
            buckets.getValue(ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU),
            snap,
            activeSubsByParent,
        )
        sortSessionsByWorkingSinceAsc(
            buckets.getValue(ProtocolConstants.SIDEBAR_STATUS_WORKING),
            snap,
            activeSubsByParent,
        )

        val out = ArrayList<SidebarGroup>(3)
        for (key in listOf(
            ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU,
            ProtocolConstants.SIDEBAR_STATUS_WORKING,
            ProtocolConstants.SIDEBAR_STATUS_SETTLED,
        )) {
            val list = buckets[key].orEmpty()
            if (list.isEmpty()) continue
            val ids = orderSessionsWithChildren(list).map { it.id }.distinct()
            out.add(
                SidebarGroup(
                    key = "status:$key",
                    kind = "status",
                    label = key,
                    sessionIds = ids,
                    totalCount = ids.size,
                ),
            )
        }
        return out
    }

    private fun groupSessionsByHarness(
        snap: StateSnapshot,
        sessions: List<Session>,
    ): List<SidebarGroup> {
        val byHarness = LinkedHashMap<String, MutableList<Session>>()
        for (sess in sessions) {
            val h = normalizeHarnessKey(sess.harness)
            byHarness.getOrPut(h) { mutableListOf() }.add(sess)
        }

        val infoBySidebarKey = HashMap<String, HarnessInfo>()
        for (hs in snap.hosts) {
            for (hi in hs.harnesses) {
                val key = normalizeHarnessKey(hi.kind)
                if (key.isNotEmpty() && key !in infoBySidebarKey) {
                    infoBySidebarKey[key] = hi
                }
            }
        }

        val canonical = canonicalHarnessOrder
        val seen = HashSet<String>(canonical.size)
        val orderedKinds = ArrayList<String>(byHarness.size)
        for (h in canonical) {
            if (!byHarness[h].isNullOrEmpty()) {
                seen.add(h)
                orderedKinds.add(h)
            }
        }
        val extras = byHarness.keys
            .filter { it !in seen }
            .sortedWith(
                compareBy<String> { k -> HarnessRegistry.order(k, infoBySidebarKey[k]) }
                    .thenBy { it },
            )
        orderedKinds.addAll(extras)

        val out = ArrayList<SidebarGroup>(orderedKinds.size)
        for (h in orderedKinds) {
            val ids = orderSessionsWithChildren(byHarness[h].orEmpty()).map { it.id }.distinct()
            val key = h.ifEmpty { "unknown" }
            out.add(
                SidebarGroup(
                    key = "harness:$key",
                    kind = "harness",
                    label = key,
                    harness = h,
                    sessionIds = ids,
                    totalCount = ids.size,
                ),
            )
        }
        return out
    }

    private fun sortSessionsByWaitingSinceAsc(
        list: MutableList<Session>,
        snap: StateSnapshot,
        activeSubsByParent: Map<String, List<ActiveSubagentItem>>,
    ) {
        if (list.size <= 1) return
        val tsById = HashMap<String, Long?>(list.size)
        for (sess in list) {
            tsById[sess.id] = effectiveSessionWaitingSinceEpochMillis(
                session = sess,
                approvals = snap.approvals[sess.id].orEmpty(),
                childSubagents = activeSubsByParent[sess.id].orEmpty(),
            )
        }
        list.sortWith(
            Comparator { a, b ->
                val aPinned = a.pinned && !a.archived
                val bPinned = b.pinned && !b.archived
                if (aPinned != bPinned) return@Comparator if (aPinned) -1 else 1
                val cmp = compareEpochAscNullLast(tsById[a.id], tsById[b.id])
                if (cmp != 0) cmp else a.id.compareTo(b.id)
            },
        )
    }

    private fun sortSessionsByWorkingSinceAsc(
        list: MutableList<Session>,
        snap: StateSnapshot,
        activeSubsByParent: Map<String, List<ActiveSubagentItem>>,
    ) {
        if (list.size <= 1) return
        val tsById = HashMap<String, Long?>(list.size)
        for (sess in list) {
            tsById[sess.id] = effectiveSessionWorkingSinceEpochMillis(
                session = sess,
                timeline = snap.timelines[sess.id],
                childSubagents = activeSubsByParent[sess.id].orEmpty(),
            )
        }
        list.sortWith(
            Comparator { a, b ->
                val aPinned = a.pinned && !a.archived
                val bPinned = b.pinned && !b.archived
                if (aPinned != bPinned) return@Comparator if (aPinned) -1 else 1
                val cmp = compareEpochAscNullLast(tsById[a.id], tsById[b.id])
                if (cmp != 0) cmp else a.id.compareTo(b.id)
            },
        )
    }

    internal fun sortSessionsForSidebar(list: MutableList<Session>, order: SessionSortOrder) {
        list.sortWith(
            Comparator { a, b ->
                val aPinned = a.pinned && !a.archived
                val bPinned = b.pinned && !b.archived
                if (aPinned != bPinned) {
                    return@Comparator if (aPinned) -1 else 1
                }
                val ta = resolveSortEpochMillis(a, order)
                val tb = resolveSortEpochMillis(b, order)
                val timeCmp = compareEpochDesc(ta, tb)
                if (timeCmp != 0) timeCmp else a.id.compareTo(b.id)
            },
        )
    }

    private fun resolveSortEpochMillis(sess: Session, order: SessionSortOrder): Long? =
        if (order == SessionSortOrder.CREATED) {
            parseNonZeroEpochMillis(sess.createdAt) ?: parseNonZeroEpochMillis(sess.updatedAt)
        } else {
            parseNonZeroEpochMillis(sess.updatedAt) ?: parseNonZeroEpochMillis(sess.createdAt)
        }

    private fun resolveProjectSortEpochMillis(proj: Project, order: SessionSortOrder): Long? =
        if (order == SessionSortOrder.CREATED) {
            parseNonZeroEpochMillis(proj.createdAt) ?: parseNonZeroEpochMillis(proj.updatedAt)
        } else {
            parseNonZeroEpochMillis(proj.updatedAt) ?: parseNonZeroEpochMillis(proj.createdAt)
        }

    private fun compareEpochDesc(a: Long?, b: Long?): Int = when {
        a == null && b == null -> 0
        a == null -> 1
        b == null -> -1
        a > b -> -1
        a < b -> 1
        else -> 0
    }

    private fun parseNonZeroEpochMillis(raw: String): Long? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.startsWith(GO_ZERO_TIMESTAMP_PREFIX)) return null
        return IsoTimeParser.parseEpochMillis(trimmed)
    }

    private fun sessionMatchesSidebarQuery(
        sess: Session,
        proj: Project?,
        hostState: HostState?,
        q: String,
    ): Boolean {
        if (sess.title.contains(q, ignoreCase = true) ||
            proj?.name.orEmpty().contains(q, ignoreCase = true) ||
            sess.harness.contains(q, ignoreCase = true) ||
            normalizeHarnessKey(sess.harness).contains(q, ignoreCase = true) ||
            hostState?.host?.name.orEmpty().contains(q, ignoreCase = true)
        ) {
            return true
        }
        if (proj?.isGit != false && sess.sourceContext?.branch.orEmpty().contains(q, ignoreCase = true)) {
            return true
        }
        return false
    }
}
