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
     * host scoping (local host first, then remote hosts alphabetically by name, tie-breaking
     * by host ID). Includes hosts with zero projects so newly paired remote servers are
     * immediately selectable. Mirrors Go `client.BuildSidebarHostScopeEntries`.
     */
    fun buildSidebarHostScopeEntries(snap: StateSnapshot): List<SidebarHostScopeEntry> =
        buildSidebarHostScopeEntries(
            hosts = snap.hosts,
            projects = snap.projects,
            sessions = snap.sessions.values.toList(),
        )

    /**
     * Direct UI overload of [buildSidebarHostScopeEntries] mirroring Go
     * `client.BuildSidebarHostScopeEntries`.
     */
    fun buildSidebarHostScopeEntries(
        hosts: List<HostState>,
        projects: List<Project>,
        sessions: List<Session>,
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

        return byId.values
            .map { e ->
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
            .sortedWith(
                compareByDescending<SidebarHostScopeEntry> { it.isLocal }
                    .thenBy { it.name.trim().lowercase() }
                    .thenBy { it.hostId },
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
        for (sess in snap.sessions.values) {
            val sid = sess.id.trim()
            if (sid.isEmpty() || !seenSessionIds.add(sid)) {
                continue
            }
            if (sess.ephemeral) {
                continue
            }
            val normalizedSess = if (sid == sess.id) sess else sess.copy(id = sid)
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
                prependPinnedGroup(pinned, groupSessionsByProject(snap, unpinned, projectById, hostById, q))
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
        projectById: Map<String, Project>,
        hostById: Map<String, HostState>,
        query: String,
    ): List<SidebarGroup> {
        val byProj = LinkedHashMap<String, MutableList<Session>>()
        for (sess in sessions) {
            val pid = sess.projectId.trim().ifEmpty { "unassigned" }
            byProj.getOrPut(pid) { mutableListOf() }.add(sess)
        }

        val out = ArrayList<SidebarGroup>(snap.projects.size)
        val seen = HashSet<String>(snap.projects.size)

        for (proj in snap.projects) {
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
            out.add(
                SidebarGroup(
                    key = "project:$projId",
                    kind = "project",
                    label = proj.name.trim().ifEmpty { projId },
                    subtitle = hostLabel,
                    projectId = projId,
                    hostId = proj.hostId,
                    sessionIds = ids,
                    totalCount = ids.size,
                ),
            )
        }

        val orphanIds = byProj.keys.filter { it !in seen }.sorted()
        for (pid in orphanIds) {
            val list = byProj[pid].orEmpty()
            val ids = orderSessionsWithChildren(list).map { it.id }.distinct()
            val label = projectById[pid]?.name?.trim()?.takeIf { it.isNotEmpty() } ?: pid
            out.add(
                SidebarGroup(
                    key = "project:$pid",
                    kind = "project",
                    label = label,
                    projectId = pid,
                    sessionIds = ids,
                    totalCount = ids.size,
                ),
            )
        }
        return out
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
        if (sess.sourceContext?.branch.orEmpty().contains(q, ignoreCase = true)) {
            return true
        }
        return false
    }
}
