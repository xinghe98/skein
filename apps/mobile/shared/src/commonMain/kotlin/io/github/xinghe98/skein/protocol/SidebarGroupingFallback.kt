package io.github.xinghe98.skein.protocol

import io.github.xinghe98.skein.platform.IsoTimeParser

private const val GO_ZERO_TIMESTAMP_PREFIX = "0001-01-01"
private const val CANONICAL_HARNESS_ANTIGRAVITY = "antigravity"

/**
 * Pure Kotlin Multiplatform fallback mirror of Go `internal/client/sidebar_group.go`
 * (`GroupSessions`). Zero `java.*` or Android platform imports so both Android JVM
 * and iOS Kotlin/Native compile cleanly.
 *
 * Production clients prefer Go's canonical `Bridge.GroupedSessionsJSON`; this fallback
 * computes identical 6-mode classification and 2-order sorting for Demo Mode, KMP stubs,
 * offline previews, and unit tests.
 */
object SidebarGroupingFallback {

    private val canonicalHarnessOrder = listOf(
        ProtocolConstants.HARNESS_CODEX,
        ProtocolConstants.HARNESS_OMP,
        ProtocolConstants.HARNESS_OPENCODE,
        CANONICAL_HARNESS_ANTIGRAVITY,
        ProtocolConstants.HARNESS_DROID,
    )

    fun normalizeGroupMode(raw: String?): SessionGroupMode =
        SessionGroupMode.fromWireValue(raw)

    fun nextGroupMode(current: SessionGroupMode): SessionGroupMode {
        val all = SessionGroupMode.entries
        val idx = all.indexOf(current)
        return all[(idx + 1) % all.size]
    }

    fun normalizeSortOrder(raw: String?): SessionSortOrder =
        SessionSortOrder.fromWireValue(raw)

    fun normalizeHarnessKey(raw: String): String {
        val trimmed = raw.trim().lowercase()
        return when (trimmed) {
            ProtocolConstants.HARNESS_AGY, CANONICAL_HARNESS_ANTIGRAVITY -> CANONICAL_HARNESS_ANTIGRAVITY
            ProtocolConstants.HARNESS_DROID, "factory" -> ProtocolConstants.HARNESS_DROID
            else -> trimmed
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
            snap.projects.forEach { put(it.id, it) }
        }
        val hostById = HashMap<String, HostState>(snap.hosts.size).apply {
            snap.hosts.forEach { put(it.host.id, it) }
        }

        val sessions = ArrayList<Session>(snap.sessions.size)
        for (sess in snap.sessions.values) {
            if (q.isNotEmpty() && !sessionMatchesSidebarQuery(sess, projectById[sess.projectId], hostById[sess.hostId], q)) {
                continue
            }
            sessions.add(sess)
        }
        sortSessionsForSidebar(sessions, sortOrder)

        return when (mode) {
            SessionGroupMode.PROJECTS -> groupSessionsByProject(snap, sessions, projectById, hostById, q)
            SessionGroupMode.ATTENTION -> groupSessionsForAttention(snap, sessions)
            SessionGroupMode.STATUS -> groupSessionsByStatus(snap, sessions)
            SessionGroupMode.HOST -> groupSessionsByHost(sessions, hostById)
            SessionGroupMode.HARNESS -> groupSessionsByHarness(sessions)
            SessionGroupMode.RECENT -> {
                val ids = sessions.map { it.id }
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
            seen.add(proj.id)
            val list = byProj[proj.id].orEmpty()
            if (query.isNotEmpty() && list.isEmpty()) {
                continue
            }
            val hostLabel = hostById[proj.hostId]?.host?.name?.trim()?.takeIf { it.isNotEmpty() } ?: proj.hostId
            val ids = list.map { it.id }
            out.add(
                SidebarGroup(
                    key = "project:${proj.id}",
                    kind = "project",
                    label = proj.name.trim().ifEmpty { proj.id },
                    subtitle = hostLabel,
                    projectId = proj.id,
                    hostId = proj.hostId,
                    sessionIds = ids,
                    totalCount = ids.size,
                ),
            )
        }

        val orphanIds = byProj.keys.filter { it !in seen }.sorted()
        for (pid in orphanIds) {
            val list = byProj[pid].orEmpty()
            val ids = list.map { it.id }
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
        val needsYou = ArrayList<String>()
        val working = ArrayList<String>()
        val settled = ArrayList<String>()
        for (sess in sessions) {
            val hasAppr = snap.approvals[sess.id].orEmpty().isNotEmpty() || sess.unreadApprovals > 0
            when (sessionStatusBucket(sess.status, hasAppr)) {
                ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU -> needsYou.add(sess.id)
                ProtocolConstants.SIDEBAR_STATUS_WORKING -> working.add(sess.id)
                else -> settled.add(sess.id)
            }
        }
        val ordered = ArrayList<String>(sessions.size).apply {
            addAll(needsYou)
            addAll(working)
            addAll(settled)
        }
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
        val buckets = LinkedHashMap<String, MutableList<String>>(3).apply {
            put(ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU, mutableListOf())
            put(ProtocolConstants.SIDEBAR_STATUS_WORKING, mutableListOf())
            put(ProtocolConstants.SIDEBAR_STATUS_SETTLED, mutableListOf())
        }
        for (sess in sessions) {
            val hasAppr = snap.approvals[sess.id].orEmpty().isNotEmpty() || sess.unreadApprovals > 0
            val bucket = sessionStatusBucket(sess.status, hasAppr)
            buckets.getValue(bucket).add(sess.id)
        }

        val out = ArrayList<SidebarGroup>(3)
        for (key in listOf(
            ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU,
            ProtocolConstants.SIDEBAR_STATUS_WORKING,
            ProtocolConstants.SIDEBAR_STATUS_SETTLED,
        )) {
            val ids = buckets[key].orEmpty()
            if (ids.isEmpty()) continue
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

    private fun groupSessionsByHost(
        sessions: List<Session>,
        hostById: Map<String, HostState>,
    ): List<SidebarGroup> {
        val byHost = LinkedHashMap<String, MutableList<Session>>()
        for (sess in sessions) {
            val hid = sess.hostId.trim().ifEmpty { "local" }
            byHost.getOrPut(hid) { mutableListOf() }.add(sess)
        }

        val keys = byHost.keys.sortedWith(
            Comparator { a, b ->
                val aLocal = isLocalHostKey(a, hostById[a])
                val bLocal = isLocalHostKey(b, hostById[b])
                when {
                    aLocal != bLocal -> if (aLocal) -1 else 1
                    else -> a.compareTo(b)
                }
            },
        )

        val out = ArrayList<SidebarGroup>(keys.size)
        for (hid in keys) {
            val list = byHost[hid].orEmpty()
            val hs = hostById[hid]
            val label = hs?.host?.name?.trim()?.takeIf { it.isNotEmpty() } ?: hid
            val subtitle = hs?.activeMode?.trim()?.ifEmpty { hs.host.mode.trim() }.orEmpty()
            val ids = list.map { it.id }
            out.add(
                SidebarGroup(
                    key = "host:$hid",
                    kind = "host",
                    label = label,
                    subtitle = subtitle,
                    hostId = hid,
                    sessionIds = ids,
                    totalCount = ids.size,
                ),
            )
        }
        return out
    }

    private fun isLocalHostKey(hostId: String, hostState: HostState?): Boolean =
        hostId == "host-local" ||
            hostId == "local" ||
            hostState?.host?.mode?.trim()?.lowercase() == ProtocolConstants.TRANSPORT_LOCAL

    private fun groupSessionsByHarness(sessions: List<Session>): List<SidebarGroup> {
        val byHarness = LinkedHashMap<String, MutableList<Session>>()
        for (sess in sessions) {
            val h = normalizeHarnessKey(sess.harness)
            byHarness.getOrPut(h) { mutableListOf() }.add(sess)
        }

        val seen = HashSet<String>(canonicalHarnessOrder.size)
        val orderedKinds = ArrayList<String>(byHarness.size)
        for (h in canonicalHarnessOrder) {
            if (!byHarness[h].isNullOrEmpty()) {
                seen.add(h)
                orderedKinds.add(h)
            }
        }
        val extras = byHarness.keys.filter { it !in seen }.sorted()
        orderedKinds.addAll(extras)

        val out = ArrayList<SidebarGroup>(orderedKinds.size)
        for (h in orderedKinds) {
            val ids = byHarness[h].orEmpty().map { it.id }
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
