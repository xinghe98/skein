package io.github.xinghe98.skein.protocol

import io.github.xinghe98.skein.platform.IsoTimeParser
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

private const val DEFAULT_INPUT_PREVIEW_MAX_CHARS = 1600
private const val DEFAULT_OUTPUT_PREVIEW_MAX_CHARS = 2400
private const val DEFAULT_TITLE_MAX_CHARS = 160
private const val GO_ZERO_TIMESTAMP_PREFIX = "0001-01-01"

private val PrettyActivityJson = Json {
    prettyPrint = true
}

/**
 * Pure Kotlin Multiplatform fallback mirror of Go `internal/client/activity_summary.go`
 * (`SummarizeActivity`). Zero `java.*` or Android platform imports so both Android JVM
 * and iOS Kotlin/Native compile cleanly.
 *
 * Live sessions prefer Go's canonical `SessionTimeline.activitySummary` directly; this
 * fallback computes identical deduplicated counts and items for demo mode, stubs, legacy
 * fixtures, and per-turn projections.
 */
object ActivitySummaryFallback {

    fun resolve(timeline: SessionTimeline): ActivitySummary =
        timeline.activitySummary ?: summarize(timeline.toolCalls, timeline.workLog)

    /**
     * Pure KMP mirror of Go `client.InlineActiveActivityPreview`: returns a single-line
     * headline for the latest actively running non-subagent, non-linked-followup item
     * so the collapsed summary bar shows live tool/command progress inline with 0dp
     * vertical layout shift.
     */
    fun inlineActiveActivityPreview(summary: ActivitySummary): String {
        if (summary.activeCount <= 0 || summary.items.isEmpty()) return ""
        for (i in summary.items.lastIndex downTo 0) {
            val item = summary.items[i]
            if (!item.active || item.category == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) {
                continue
            }
            if (item.collab?.kind == ProtocolConstants.COLLAB_KIND_FOLLOWUP &&
                item.collab.linkedItemId.isNotEmpty()
            ) {
                continue
            }
            val candidates = listOf(item.command, item.title, item.name, item.kind)
            for (raw in candidates) {
                val clean = cleanSingleLine(raw, DEFAULT_TITLE_MAX_CHARS)
                if (clean.isNotEmpty()) return clean
            }
        }
        return ""
    }

    /**
     * Indexes [ActivitySummary.items] by trimmed non-blank `turnId` in a single O(N) pass so
     * multi-turn timeline builders can resolve per-turn summaries in O(1) lookup + O(turn_items)
     * instead of rescanning all items on every turn.
     */
    fun groupItemsByTurn(summary: ActivitySummary?): Map<String, List<ActivityItem>> {
        if (summary == null || summary.items.isEmpty()) return emptyMap()
        val grouped = LinkedHashMap<String, MutableList<ActivityItem>>()
        for (item in summary.items) {
            val tid = item.turnId.trim()
            if (tid.isNotEmpty()) {
                grouped.getOrPut(tid) { ArrayList() }.add(item)
            }
        }
        return grouped
    }

    /**
     * Resolves a turn-scoped [ActivitySummary] using pre-indexed [itemsByTurn] (from
     * [groupItemsByTurn]) in O(1) map lookup + O(turn_items), producing identical results to
     * [resolveForTurn] without an O(Turns × ActivityItems) scan.
     */
    fun resolveForTurnIndexed(
        turnId: String,
        itemsByTurn: Map<String, List<ActivityItem>>,
        turnToolCalls: List<ToolCallState>,
        turnWorkLogs: List<WorkLogPayload>,
        canonicalTimelineSummary: ActivitySummary? = null,
        isSoleActivityTurn: Boolean = false,
        allowTurnSummaryWithoutRaw: Boolean = true,
        restrictToRawIds: Boolean = false,
    ): ActivitySummary {
        val cleanTurnId = turnId.trim()
        val hasRaw = turnToolCalls.isNotEmpty() || turnWorkLogs.isNotEmpty()

        if (!hasRaw && !allowTurnSummaryWithoutRaw) {
            return ActivitySummary()
        }

        if (isSoleActivityTurn && !restrictToRawIds && canonicalTimelineSummary != null && canonicalTimelineSummary.hasActivity) {
            val otherTurnPresent = cleanTurnId.isNotEmpty() &&
                (itemsByTurn.size > 1 || (itemsByTurn.size == 1 && cleanTurnId !in itemsByTurn))
            if (!otherTurnPresent) {
                return canonicalTimelineSummary
            }
        }

        if (cleanTurnId.isNotEmpty()) {
            val turnScopedItems = itemsByTurn[cleanTurnId]
            if (!turnScopedItems.isNullOrEmpty()) {
                if (!hasRaw) {
                    return fromItems(turnScopedItems)
                }
                val resolved = resolveTurnScopedItemsForRaw(
                    turnScopedItems = turnScopedItems,
                    turnToolCalls = turnToolCalls,
                    turnWorkLogs = turnWorkLogs,
                    restrictToRawIds = restrictToRawIds,
                )
                if (resolved != null) {
                    return resolved
                }
            }
        }

        if (hasRaw && canonicalTimelineSummary != null && canonicalTimelineSummary.items.isNotEmpty()) {
            val byRawIds = resolveCanonicalItemsByRawIds(
                canonicalItems = canonicalTimelineSummary.items,
                cleanTurnId = cleanTurnId,
                turnToolCalls = turnToolCalls,
                turnWorkLogs = turnWorkLogs,
                restrictToRawIds = restrictToRawIds,
            )
            if (byRawIds != null) {
                return byRawIds
            }
        }

        return if (hasRaw) {
            summarize(turnToolCalls, turnWorkLogs)
        } else {
            ActivitySummary()
        }
    }

    /**
     * Resolves a turn-scoped [ActivitySummary] for an assistant turn block.
     *
     * Prefers Go's canonical [canonicalTimelineSummary] when it covers the turn (single
     * activity turn or matching `turn_id` items), and otherwise summarizes [turnToolCalls]
     * and [turnWorkLogs] directly.
     */
    fun resolveForTurn(
        canonicalTimelineSummary: ActivitySummary?,
        turnId: String,
        turnToolCalls: List<ToolCallState>,
        turnWorkLogs: List<WorkLogPayload>,
        isSoleActivityTurn: Boolean,
        allowTurnSummaryWithoutRaw: Boolean = true,
        restrictToRawIds: Boolean = false,
    ): ActivitySummary {
        val cleanTurnId = turnId.trim()
        val hasRaw = turnToolCalls.isNotEmpty() || turnWorkLogs.isNotEmpty()

        if (!hasRaw && !allowTurnSummaryWithoutRaw) {
            return ActivitySummary()
        }

        if (canonicalTimelineSummary != null && canonicalTimelineSummary.hasActivity) {
            if (isSoleActivityTurn && !restrictToRawIds) {
                val otherTurnPresent = cleanTurnId.isNotEmpty() &&
                    canonicalTimelineSummary.items.any { it.turnId.isNotBlank() && it.turnId.trim() != cleanTurnId }
                if (!otherTurnPresent) {
                    return canonicalTimelineSummary
                }
            }
            if (cleanTurnId.isNotEmpty() && canonicalTimelineSummary.items.isNotEmpty()) {
                val turnScopedItems = canonicalTimelineSummary.items.filter { it.turnId.trim() == cleanTurnId }
                if (turnScopedItems.isNotEmpty()) {
                    if (!hasRaw) {
                        return fromItems(turnScopedItems)
                    }
                    val resolved = resolveTurnScopedItemsForRaw(
                        turnScopedItems = turnScopedItems,
                        turnToolCalls = turnToolCalls,
                        turnWorkLogs = turnWorkLogs,
                        restrictToRawIds = restrictToRawIds,
                    )
                    if (resolved != null) {
                        return resolved
                    }
                }
            }
        }

        if (hasRaw && canonicalTimelineSummary != null && canonicalTimelineSummary.items.isNotEmpty()) {
            val byRawIds = resolveCanonicalItemsByRawIds(
                canonicalItems = canonicalTimelineSummary.items,
                cleanTurnId = cleanTurnId,
                turnToolCalls = turnToolCalls,
                turnWorkLogs = turnWorkLogs,
                restrictToRawIds = restrictToRawIds,
            )
            if (byRawIds != null) {
                return byRawIds
            }
        }

        return if (hasRaw) {
            summarize(turnToolCalls, turnWorkLogs)
        } else {
            ActivitySummary()
        }
    }

    private fun resolveCanonicalItemsByRawIds(
        canonicalItems: List<ActivityItem>,
        cleanTurnId: String,
        turnToolCalls: List<ToolCallState>,
        turnWorkLogs: List<WorkLogPayload>,
        restrictToRawIds: Boolean,
    ): ActivitySummary? {
        if (canonicalItems.isEmpty()) return null
        val includeExtraTurnItems = !restrictToRawIds && cleanTurnId.isNotEmpty()
        val rawIds = HashSet<String>(turnToolCalls.size + turnWorkLogs.size)
        val blankToolSignatures = ArrayList<Pair<Long, String>>()
        val blankWorkLogSignatures = ArrayList<Pair<Long, String>>()
        var hasBlankTurnMatchedRaw = false
        for (tc in turnToolCalls) {
            val id = tc.toolCallId.trim()
            if (id.isEmpty()) {
                if (restrictToRawIds) {
                    blankToolSignatures.add(tc.seq to tc.name.trim())
                } else {
                    if (!includeExtraTurnItems || tc.turnId.trim() != cleanTurnId) return null
                    hasBlankTurnMatchedRaw = true
                }
                continue
            }
            rawIds.add(id)
        }
        for (wl in turnWorkLogs) {
            val id = wl.entryId.trim()
            if (id.isEmpty()) {
                if (restrictToRawIds) {
                    blankWorkLogSignatures.add(wl.seq to wl.title.trim())
                } else {
                    if (!includeExtraTurnItems || wl.turnId.trim() != cleanTurnId) return null
                    hasBlankTurnMatchedRaw = true
                }
                continue
            }
            rawIds.add(id)
        }
        if (rawIds.isEmpty() && blankToolSignatures.isEmpty() && blankWorkLogSignatures.isEmpty()) return null

        val filtered = ArrayList<ActivityItem>(rawIds.size + blankToolSignatures.size + blankWorkLogSignatures.size)
        val coveredIds = HashSet<String>(rawIds.size)
        val remainingBlankTools = blankToolSignatures.toMutableList()
        val remainingBlankWLs = blankWorkLogSignatures.toMutableList()
        var matchedExtraTurnItem = false
        for (item in canonicalItems) {
            val itemId = item.id.trim()
            val itemTurnId = item.turnId.trim()
            if (cleanTurnId.isNotEmpty() && itemTurnId.isNotEmpty() && itemTurnId != cleanTurnId) {
                continue
            }
            val directMatch = itemId.isNotEmpty() && itemId in rawIds
            val linkedFollowUpMatch = !directMatch &&
                item.collab?.kind == ProtocolConstants.COLLAB_KIND_FOLLOWUP &&
                (cleanTurnId.isEmpty() || itemTurnId.isEmpty() || itemTurnId == cleanTurnId) &&
                item.collab.linkedItemId.trim().let { it.isNotEmpty() && it in rawIds }
            var blankSigMatch = false
            if (!directMatch && !linkedFollowUpMatch && restrictToRawIds) {
                val toolMatchIdx = remainingBlankTools.indexOfFirst { (seq, name) ->
                    (seq <= 0L || item.seq == seq) &&
                        (name.isEmpty() || item.name.equals(name, ignoreCase = true) || item.title.equals(name, ignoreCase = true))
                }
                if (toolMatchIdx >= 0) {
                    remainingBlankTools.removeAt(toolMatchIdx)
                    blankSigMatch = true
                } else {
                    val wlMatchIdx = remainingBlankWLs.indexOfFirst { (seq, title) ->
                        (seq <= 0L || item.seq == seq) &&
                            (title.isEmpty() || item.title.equals(title, ignoreCase = true))
                    }
                    if (wlMatchIdx >= 0) {
                        remainingBlankWLs.removeAt(wlMatchIdx)
                        blankSigMatch = true
                    }
                }
            }
            val turnMatch = !directMatch && !linkedFollowUpMatch && !blankSigMatch &&
                includeExtraTurnItems && itemTurnId == cleanTurnId
            if (directMatch || linkedFollowUpMatch || blankSigMatch || turnMatch) {
                filtered.add(item)
                if (directMatch) {
                    coveredIds.add(itemId)
                }
                if (turnMatch) {
                    matchedExtraTurnItem = true
                }
            }
        }
        if (filtered.isEmpty() ||
            !rawIds.all { it in coveredIds } ||
            remainingBlankTools.isNotEmpty() ||
            remainingBlankWLs.isNotEmpty() ||
            (hasBlankTurnMatchedRaw && !matchedExtraTurnItem)
        ) {
            return null
        }
        return fromItems(filtered)
    }

    private fun resolveTurnScopedItemsForRaw(
        turnScopedItems: List<ActivityItem>,
        turnToolCalls: List<ToolCallState>,
        turnWorkLogs: List<WorkLogPayload>,
        restrictToRawIds: Boolean,
    ): ActivitySummary? {
        val rawIds = HashSet<String>(turnToolCalls.size + turnWorkLogs.size)
        val blankToolSignatures = ArrayList<Pair<Long, String>>()
        val blankWorkLogSignatures = ArrayList<Pair<Long, String>>()
        for (tc in turnToolCalls) {
            val id = tc.toolCallId.trim()
            if (id.isNotEmpty()) rawIds.add(id) else blankToolSignatures.add(tc.seq to tc.name.trim())
        }
        for (wl in turnWorkLogs) {
            val id = wl.entryId.trim()
            if (id.isNotEmpty()) rawIds.add(id) else blankWorkLogSignatures.add(wl.seq to wl.title.trim())
        }
        if (restrictToRawIds) {
            if (rawIds.isEmpty() && blankToolSignatures.isEmpty() && blankWorkLogSignatures.isEmpty()) return null
            val remainingBlankTools = blankToolSignatures.toMutableList()
            val remainingBlankWLs = blankWorkLogSignatures.toMutableList()
            val filtered = turnScopedItems.filter { item ->
                val itemId = item.id.trim()
                if (itemId in rawIds ||
                    (item.collab?.kind == ProtocolConstants.COLLAB_KIND_FOLLOWUP &&
                        item.collab.linkedItemId.trim() in rawIds)
                ) {
                    true
                } else {
                    val tIdx = remainingBlankTools.indexOfFirst { (seq, name) ->
                        (seq <= 0L || item.seq == seq) &&
                            (name.isEmpty() || item.name.equals(name, ignoreCase = true) || item.title.equals(name, ignoreCase = true))
                    }
                    if (tIdx >= 0) {
                        remainingBlankTools.removeAt(tIdx)
                        true
                    } else {
                        val wIdx = remainingBlankWLs.indexOfFirst { (seq, title) ->
                            (seq <= 0L || item.seq == seq) &&
                                (title.isEmpty() || item.title.equals(title, ignoreCase = true))
                        }
                        if (wIdx >= 0) {
                            remainingBlankWLs.removeAt(wIdx)
                            true
                        } else {
                            false
                        }
                    }
                }
            }
            if (filtered.isEmpty() || remainingBlankTools.isNotEmpty() || remainingBlankWLs.isNotEmpty()) return null
            val coveredIds = filtered.mapTo(HashSet(filtered.size)) { it.id.trim() }
            return if (rawIds.all { it in coveredIds }) fromItems(filtered) else null
        }
        val coveredIds = turnScopedItems.mapTo(HashSet(turnScopedItems.size)) { it.id.trim() }
        return if (rawIds.all { it in coveredIds }) fromItems(turnScopedItems) else null
    }

    fun summarize(
        toolCalls: List<ToolCallState>,
        workLog: List<WorkLogPayload>,
    ): ActivitySummary {
        if (toolCalls.isEmpty() && workLog.isEmpty()) {
            return ActivitySummary()
        }

        val items = ArrayList<ActivityItem>(toolCalls.size + workLog.size)
        val indexByTurnAndId = HashMap<String, Int>(toolCalls.size + workLog.size)
        val unkeyedById = HashMap<String, Int>()
        val latestById = HashMap<String, Int>(toolCalls.size + workLog.size)
        val rawTCByIdx = HashMap<Int, ToolCallState>(toolCalls.size)
        val rawWLsByIdx = HashMap<Int, MutableList<WorkLogPayload>>(workLog.size)

        fun activityKey(turnId: String, id: String): String = "$turnId\u0000$id"

        fun lookupActivityIdx(turnId: String, id: String): Int {
            if (id.isEmpty()) return -1
            if (turnId.isNotEmpty()) {
                indexByTurnAndId[activityKey(turnId, id)]?.let { return it }
                unkeyedById[id]?.let { return it }
                return -1
            }
            unkeyedById[id]?.let { return it }
            latestById[id]?.let { return it }
            return -1
        }

        fun recordActivityIdx(turnId: String, id: String, idx: Int) {
            if (id.isEmpty()) return
            latestById[id] = idx
            if (turnId.isNotEmpty()) {
                indexByTurnAndId[activityKey(turnId, id)] = idx
                if (unkeyedById[id] == idx) {
                    unkeyedById.remove(id)
                }
            } else {
                unkeyedById[id] = idx
            }
        }

        toolCalls.forEachIndexed { idx, tc ->
            val id = tc.toolCallId.trim().ifEmpty { "tc-${tc.seq}-$idx" }
            val turnId = tc.turnId.trim()
            val category = classifyCategory(tc.kind, tc.name)
            val status = normalizeStatus(tc.status)
            val cmd = if (category == ProtocolConstants.ACTIVITY_CATEGORY_COMMAND) {
                extractCommandFromInput(tc.input)
            } else {
                ""
            }
            val (locs, paths) = mergeLocationsAndPaths(tc.locations, emptyList())
            val title = buildToolCallTitle(category, tc.name, cmd, tc.input, locs, paths)
            val inputPreview = formatInputPreview(tc.input, DEFAULT_INPUT_PREVIEW_MAX_CHARS)
            val durationMs = computeDurationMs(tc.timestamp, tc.updatedAt)

            val item = ActivityItem(
                id = id,
                turnId = turnId,
                seq = tc.seq,
                category = category,
                accessKind = classifyActivityAccessKind(tc.kind, tc.name, category),
                kind = normalizeActivityKind(tc.kind, category),
                name = tc.name.trim(),
                title = title,
                command = cmd,
                inputText = inputPreview,
                output = formatOutputPreview(tc.output, DEFAULT_OUTPUT_PREVIEW_MAX_CHARS),
                locations = locs,
                filePaths = paths,
                additions = tc.additions.coerceAtLeast(0),
                deletions = tc.deletions.coerceAtLeast(0),
                status = status,
                approvalDecision = tc.approvalDecision.trim(),
                active = isStatusActive(status),
                startedAt = tc.timestamp,
                updatedAt = tc.updatedAt,
                durationMs = durationMs,
            )

            val existingIdx = lookupActivityIdx(turnId, id)
            if (existingIdx >= 0) {
                items[existingIdx] = mergeActivityItems(items[existingIdx], item)
                recordActivityIdx(items[existingIdx].turnId, id, existingIdx)
                val prevTC = rawTCByIdx[existingIdx] ?: ToolCallState()
                val prevInputEmpty = prevTC.input == null || prevTC.input is JsonNull
                val newInputPresent = tc.input != null && tc.input !is JsonNull
                rawTCByIdx[existingIdx] = prevTC.copy(
                    input = if (prevInputEmpty && newInputPresent) tc.input else prevTC.input,
                    output = tc.output.ifEmpty { prevTC.output },
                    name = prevTC.name.ifEmpty { tc.name },
                    kind = prevTC.kind.ifEmpty { tc.kind },
                    updatedAt = pickLaterTimestamp(prevTC.updatedAt, tc.updatedAt),
                )
            } else {
                val itemIdx = items.size
                recordActivityIdx(turnId, id, itemIdx)
                items.add(item)
                rawTCByIdx[itemIdx] = tc
            }
        }

        workLog.forEachIndexed { idx, wl ->
            val rawId = wl.entryId.trim()
            val wlTurnId = wl.turnId.trim()
            val matchedIdx = if (rawId.isNotEmpty()) lookupActivityIdx(wlTurnId, rawId) else -1
            val id = rawId.ifEmpty { "wl-$idx" }

            val wlCat = if (wl.subagent != null) {
                ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT
            } else {
                classifyCategory(wl.kind, wl.title)
            }
            val wlStatus = normalizeStatus(wl.status)
            val wlTitle = cleanSingleLine(wl.title, DEFAULT_TITLE_MAX_CHARS)
            val wlSummary = cleanSingleLine(wl.summary, DEFAULT_TITLE_MAX_CHARS)

            if (matchedIdx >= 0) {
                var existing = items[matchedIdx]
                if (existing.turnId.isEmpty() && wlTurnId.isNotEmpty()) {
                    existing = existing.copy(turnId = wlTurnId)
                    recordActivityIdx(existing.turnId, id, matchedIdx)
                }
                if (existing.seq == 0L && wl.seq > 0L) {
                    existing = existing.copy(seq = wl.seq)
                }
                if (wlCat == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT ||
                    (existing.category == ProtocolConstants.ACTIVITY_CATEGORY_TOOL &&
                        wlCat != ProtocolConstants.ACTIVITY_CATEGORY_TOOL &&
                        !SubagentCollabFallback.isFollowUpToolName(existing.name))
                ) {
                    existing = existing.copy(
                        category = wlCat,
                        kind = normalizeActivityKind(wl.kind, wlCat),
                    )
                }
                val (locs, paths) = mergeLocationsAndPaths(existing.locations, wl.filePaths)
                val mergedCommand = if (existing.category == ProtocolConstants.ACTIVITY_CATEGORY_COMMAND &&
                    existing.command.isEmpty() &&
                    wlTitle.isNotEmpty() &&
                    !isGenericCommandTitle(wlTitle)
                ) {
                    wl.title.trim()
                } else {
                    existing.command
                }
                val mergedSummary = if (wlSummary.isNotEmpty() &&
                    (existing.summary.isEmpty() || (wl.subagent != null && !isStatusActive(wlStatus)))
                ) {
                    wlSummary
                } else {
                    existing.summary
                }
                val mergedDurationMs = if (wl.subagent != null && wl.subagent.durationMs > 0L) {
                    wl.subagent.durationMs
                } else {
                    existing.durationMs
                }
                val mergedStatus = mergeActivityStatus(existing.status, wlStatus)
                val withCommand = existing.copy(
                    locations = locs,
                    filePaths = paths,
                    additions = maxOf(existing.additions, wl.additions),
                    deletions = maxOf(existing.deletions, wl.deletions),
                    summary = mergedSummary,
                    command = mergedCommand,
                    durationMs = mergedDurationMs,
                )
                items[matchedIdx] = withCommand.copy(
                    title = choosePreferredTitle(withCommand, wlTitle),
                    status = mergedStatus,
                    active = isStatusActive(mergedStatus),
                    accessKind = classifyActivityAccessKind(withCommand.kind, withCommand.name, withCommand.category),
                )
                rawWLsByIdx.getOrPut(matchedIdx) { ArrayList() }.add(wl)
                return@forEachIndexed
            }

            val (locs, paths) = mergeLocationsAndPaths(emptyList(), wl.filePaths)
            val cmd = if (wlCat == ProtocolConstants.ACTIVITY_CATEGORY_COMMAND &&
                wlTitle.isNotEmpty() &&
                !isGenericCommandTitle(wlTitle)
            ) {
                wl.title.trim()
            } else {
                ""
            }
            val title = wlTitle
                .ifEmpty { formatFallbackFilesTitle(paths, wl.kind.trim()) }
                .ifEmpty { id }
            val wlDurMs = if (wl.subagent != null && wl.subagent.durationMs > 0L) wl.subagent.durationMs else 0L

            val item = ActivityItem(
                id = id,
                turnId = wlTurnId,
                seq = wl.seq,
                category = wlCat,
                accessKind = classifyActivityAccessKind(wl.kind, "", wlCat),
                kind = normalizeActivityKind(wl.kind, wlCat),
                title = title,
                command = cmd,
                summary = wlSummary,
                locations = locs,
                filePaths = paths,
                additions = wl.additions.coerceAtLeast(0),
                deletions = wl.deletions.coerceAtLeast(0),
                status = wlStatus,
                active = isStatusActive(wlStatus),
                durationMs = wlDurMs,
            )
            val itemIdx = items.size
            if (rawId.isNotEmpty()) {
                recordActivityIdx(wlTurnId, rawId, itemIdx)
            }
            items.add(item)
            rawWLsByIdx.getOrPut(itemIdx) { ArrayList() }.add(wl)
        }

        SubagentCollabFallback.finalizePostPass(items, rawTCByIdx, rawWLsByIdx)
        for (i in items.indices) {
            val it = items[i]
            val resolvedAccess = classifyActivityAccessKind(it.kind, it.name, it.category)
            if (it.accessKind != resolvedAccess) {
                items[i] = it.copy(accessKind = resolvedAccess)
            }
        }
        return summarizeFromItems(items, runCollabFallbackIfMissing = false)
    }

    fun fromItems(items: List<ActivityItem>): ActivitySummary =
        summarizeFromItems(items, runCollabFallbackIfMissing = true)

    private fun summarizeFromItems(
        items: List<ActivityItem>,
        runCollabFallbackIfMissing: Boolean,
    ): ActivitySummary {
        if (items.isEmpty()) return ActivitySummary()

        val resolvedItems = if (runCollabFallbackIfMissing &&
            items.any {
                it.collab == null &&
                    (it.category == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT ||
                        SubagentCollabFallback.isFollowUpToolName(it.name))
            }
        ) {
            items.toMutableList().also { mutable ->
                SubagentCollabFallback.finalizePostPass(mutable, preserveExisting = true)
            }
        } else {
            items
        }

        var commandCount = 0
        var toolCount = 0
        var subagentCount = 0
        var totalCount = 0
        var activeCount = 0
        var activeCommandCount = 0
        var failedCount = 0
        val editedFiles = ArrayList<String>()
        val seenEdited = HashSet<String>()
        var unkeyedEdits = 0

        for (it in resolvedItems) {
            val isLinkedFollowUp = it.collab != null &&
                it.collab.kind == ProtocolConstants.COLLAB_KIND_FOLLOWUP &&
                it.collab.linkedItemId.isNotEmpty()
            if (isLinkedFollowUp) {
                continue
            }
            totalCount++
            if (it.active) {
                activeCount++
                if (it.category == ProtocolConstants.ACTIVITY_CATEGORY_COMMAND) {
                    activeCommandCount++
                }
            }
            if (it.status == "failed") {
                failedCount++
            }
            when (it.category) {
                ProtocolConstants.ACTIVITY_CATEGORY_COMMAND -> commandCount++
                ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT -> {
                    if (it.collab == null || it.collab.kind != ProtocolConstants.COLLAB_KIND_FOLLOWUP) {
                        subagentCount++
                    }
                }
                ProtocolConstants.ACTIVITY_CATEGORY_EDIT -> {
                    var addedAnyPath = false
                    for (fp in it.filePaths) {
                        val norm = normalizeActivityPathKey(fp)
                        if (norm.isEmpty()) continue
                        addedAnyPath = true
                        if (seenEdited.add(norm)) {
                            editedFiles.add(fp)
                        }
                    }
                    if (!addedAnyPath) {
                        unkeyedEdits++
                    }
                }
                else -> toolCount++
            }
        }

        return ActivitySummary(
            commandCount = commandCount,
            toolCount = toolCount,
            editedFileCount = editedFiles.size + unkeyedEdits,
            subagentCount = subagentCount,
            totalCount = totalCount,
            activeCount = activeCount,
            activeCommandCount = activeCommandCount,
            failedCount = failedCount,
            editedFiles = editedFiles,
            items = resolvedItems,
        )
    }

    fun classifyCategory(kind: String, name: String): String {
        when (kind.trim().lowercase()) {
            "subagent", "agent", "collab_agent" -> return ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT
            "command", "execute", "shell", "bash", "terminal" -> return ProtocolConstants.ACTIVITY_CATEGORY_COMMAND
            "edit", "write", "patch", "delete", "create", "file_edit", "file_change" -> return ProtocolConstants.ACTIVITY_CATEGORY_EDIT
            "read", "search", "mcp", "web_search", "fetch", "think", "handoff" -> return ProtocolConstants.ACTIVITY_CATEGORY_TOOL
        }

        return when (normalizeToolBaseName(name)) {
            "bash", "shell", "sh", "zsh", "pwsh", "powershell", "cmd",
            "exec", "execute", "run_command", "run_shell_command", "terminal", "run_tests",
            -> ProtocolConstants.ACTIVITY_CATEGORY_COMMAND

            "edit", "edit_file", "write", "write_file", "write_to_file",
            "apply_patch", "patch", "str_replace", "replace_file_content",
            "multi_replace_file_content", "create_file", "delete_file", "remove_file",
            -> ProtocolConstants.ACTIVITY_CATEGORY_EDIT

            "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent",
            -> ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT

            else -> if (SubagentCollabFallback.isSubagentSpawnToolName(name)) {
                ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT
            } else {
                ProtocolConstants.ACTIVITY_CATEGORY_TOOL
            }
        }
    }

    /**
     * Pure KMP mirror of Go `client.ClassifyActivityAccessKind`: maps a tool call or worklog item
     * into one of the four canonical access classes (`"read"`, `"write"`, `"execute"`, `"subagent"`).
     */
    fun classifyActivityAccessKind(kind: String, name: String, category: String = ""): String {
        val cat = category.trim().lowercase()
        val k = kind.trim().lowercase()
        val baseName = normalizeToolBaseName(name)

        if (cat == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) {
            return ProtocolConstants.ACTIVITY_ACCESS_SUBAGENT
        }
        when (k) {
            "subagent", "agent", "collab_agent" -> return ProtocolConstants.ACTIVITY_ACCESS_SUBAGENT
            "command", "execute", "exec", "bash", "shell", "terminal",
            "run_command", "run_shell_command",
            -> return ProtocolConstants.ACTIVITY_ACCESS_EXECUTE
            "edit", "write", "patch", "apply_patch", "create", "delete", "file_edit", "file_change",
            "rm", "mv", "rename", "mkdir", "remove",
            -> return ProtocolConstants.ACTIVITY_ACCESS_WRITE
        }

        if (cat == ProtocolConstants.ACTIVITY_CATEGORY_COMMAND) {
            return ProtocolConstants.ACTIVITY_ACCESS_EXECUTE
        }
        if (cat == ProtocolConstants.ACTIVITY_CATEGORY_EDIT) {
            return ProtocolConstants.ACTIVITY_ACCESS_WRITE
        }

        when (baseName) {
            "subagent", "invoke_subagent", "spawn_agent", "task", "agent",
            "sub_agent", "delegate", "dispatch_agent",
            -> return ProtocolConstants.ACTIVITY_ACCESS_SUBAGENT
            "command", "execute", "exec", "bash", "shell", "sh", "zsh", "pwsh", "powershell", "cmd",
            "terminal", "run_command", "run_shell_command", "run_tests",
            -> return ProtocolConstants.ACTIVITY_ACCESS_EXECUTE
            "edit", "edit_file", "write", "write_file", "write_to_file",
            "patch", "apply_patch", "str_replace", "replace_file_content", "multi_replace_file_content",
            "create", "create_file", "delete", "delete_file", "remove", "remove_file",
            "rm", "mv", "move", "move_file", "rename", "rename_file", "mkdir", "make_directory",
            -> return ProtocolConstants.ACTIVITY_ACCESS_WRITE
            "read", "read_file", "search", "grep", "grep_search", "glob", "find", "find_by_name",
            "list", "list_dir", "ls", "view", "view_file", "fetch", "web", "web_search", "search_web",
            "inspect", "think", "mcp",
            -> return ProtocolConstants.ACTIVITY_ACCESS_READ
        }

        return when (classifyCategory(kind, name)) {
            ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT -> ProtocolConstants.ACTIVITY_ACCESS_SUBAGENT
            ProtocolConstants.ACTIVITY_CATEGORY_COMMAND -> ProtocolConstants.ACTIVITY_ACCESS_EXECUTE
            ProtocolConstants.ACTIVITY_CATEGORY_EDIT -> ProtocolConstants.ACTIVITY_ACCESS_WRITE
            else -> ProtocolConstants.ACTIVITY_ACCESS_READ
        }
    }

    /**
     * Pure KMP mirror of Go `client.IsFastActivityDuration`: reports whether [durationMs] represents
     * a fast sub-second tool execution (`1..999` ms) eligible for quiet/collapsed display.
     */
    fun isFastActivityDuration(durationMs: Long): Boolean =
        durationMs in 1L until ATTENTION_QUIET_WINDOW_MS

    fun isStatusActive(status: String): Boolean =
        when (status.trim().lowercase()) {
            "running", "in_progress", "pending" -> true
            else -> false
        }

    fun normalizeStatus(status: String): String =
        when (val lower = status.trim().lowercase()) {
            "", "running", "in_progress" -> "running"
            "pending", "queued" -> "pending"
            "done", "completed", "ok", "succeeded", "success" -> "done"
            "failed", "error", "cancelled", "canceled", "aborted", "denied" -> "failed"
            else -> lower
        }

    fun parseNonZeroEpochMillis(raw: String): Long? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.startsWith(GO_ZERO_TIMESTAMP_PREFIX)) return null
        return IsoTimeParser.parseEpochMillis(trimmed)
    }

    internal fun normalizeToolBaseName(name: String): String {
        val s = name.trim().lowercase()
        val idx = s.lastIndexOfAny(charArrayOf(':', '/', '\\'))
        return if (idx >= 0 && idx + 1 < s.length) s.substring(idx + 1) else s
    }

    private fun normalizeActivityKind(rawKind: String, category: String): String {
        val k = rawKind.trim().lowercase()
        if (k.isEmpty()) return category
        if (k == "execute") return "command"
        return k
    }

    private fun isGenericCommandTitle(title: String): Boolean =
        normalizeToolBaseName(title) in setOf(
            "", "bash", "shell", "sh", "zsh", "cmd", "pwsh", "powershell",
            "command", "execute", "run_command", "terminal",
        )

    private fun isGenericEditTitle(title: String): Boolean =
        normalizeToolBaseName(title) in setOf(
            "", "edit", "edit_file", "write", "write_file",
            "apply_patch", "patch", "file_edit", "file_change",
        )

    private fun extractCommandFromInput(input: JsonElement?): String {
        val obj = input as? JsonObject ?: return ""
        for (key in listOf("command", "cmd", "CommandLine", "command_line", "script")) {
            val prim = obj[key] as? JsonPrimitive
            if (prim != null && prim.isString) {
                val clean = prim.contentOrNull?.trim().orEmpty()
                if (clean.isNotEmpty()) return clean
            }
        }
        val argv = obj["argv"] as? JsonArray
        if (argv != null && argv.isNotEmpty()) {
            val parts = argv.mapNotNull { elem ->
                val prim = elem as? JsonPrimitive
                if (prim != null && prim.isString) prim.contentOrNull?.trim()?.takeIf { it.isNotEmpty() } else null
            }
            if (parts.isNotEmpty()) return parts.joinToString(" ")
        }
        return ""
    }

    private fun extractSearchQuery(input: JsonElement?): String {
        val obj = input as? JsonObject ?: return ""
        for (key in listOf("query", "Query", "pattern", "regex", "search")) {
            val prim = obj[key] as? JsonPrimitive
            if (prim != null && prim.isString) {
                val clean = prim.contentOrNull?.trim().orEmpty()
                if (clean.isNotEmpty()) return clean
            }
        }
        return ""
    }

    private fun formatInputPreview(input: JsonElement?, maxChars: Int): String {
        if (input == null || input is JsonNull) return ""
        if (input is JsonObject && input.isEmpty()) return ""
        val formatted = runCatching {
            PrettyActivityJson.encodeToString(JsonElement.serializer(), input)
        }.getOrElse { input.toString() }.trim()
        if (formatted.isEmpty() || formatted == "null" || formatted == "{}") return ""
        return truncateCodePoints(formatted, maxChars, reserveEllipsisSlot = false)
    }

    private fun formatOutputPreview(raw: String, maxChars: Int): String {
        val trimmed = raw.trimEnd('\r', '\n')
        if (trimmed.isEmpty() || maxChars <= 0) return trimmed
        return truncateCodePoints(trimmed, maxChars, reserveEllipsisSlot = false)
    }

    private fun buildToolCallTitle(
        category: String,
        name: String,
        cmd: String,
        rawInput: JsonElement?,
        locs: List<FileLocation>,
        paths: List<String>,
    ): String {
        val cleanName = name.trim()
        when (category) {
            ProtocolConstants.ACTIVITY_CATEGORY_COMMAND -> {
                if (cmd.isNotEmpty()) return cleanSingleLine(cmd, DEFAULT_TITLE_MAX_CHARS)
            }
            ProtocolConstants.ACTIVITY_CATEGORY_EDIT -> {
                if (paths.isNotEmpty() && isGenericEditTitle(cleanName)) {
                    return formatFallbackFilesTitle(paths, cleanName)
                }
            }
            else -> {
                val q = extractSearchQuery(rawInput)
                if (q.isNotEmpty() && cleanName.isNotEmpty()) {
                    return cleanSingleLine("$cleanName · $q", DEFAULT_TITLE_MAX_CHARS)
                }
            }
        }
        if (cleanName.isNotEmpty()) return cleanSingleLine(cleanName, DEFAULT_TITLE_MAX_CHARS)
        val firstLocPath = locs.firstOrNull()?.path?.trim().orEmpty()
        if (firstLocPath.isNotEmpty()) return pathBaseClean(firstLocPath)
        return category
    }

    private fun choosePreferredTitle(existing: ActivityItem, wlTitle: String): String {
        if (wlTitle.isEmpty() || wlTitle == existing.id) return existing.title
        return when (existing.category) {
            ProtocolConstants.ACTIVITY_CATEGORY_COMMAND -> {
                when {
                    existing.command.isNotEmpty() -> cleanSingleLine(existing.command, DEFAULT_TITLE_MAX_CHARS)
                    !isGenericCommandTitle(wlTitle) -> wlTitle
                    else -> existing.title
                }
            }
            ProtocolConstants.ACTIVITY_CATEGORY_EDIT -> {
                if (!isGenericEditTitle(wlTitle)) wlTitle else existing.title
            }
            else -> {
                if (wlTitle.equals(existing.name, ignoreCase = true)) existing.title else wlTitle
            }
        }
    }

    private fun formatFallbackFilesTitle(paths: List<String>, fallback: String): String {
        if (paths.isEmpty()) return fallback
        val bases = paths.mapNotNull { p -> pathBaseClean(p).takeIf { it.isNotEmpty() } }.take(3)
        if (bases.isEmpty()) return fallback
        return if (paths.size > bases.size) {
            "${bases.joinToString(", ")} +${paths.size - bases.size}"
        } else {
            bases.joinToString(", ")
        }
    }

    private fun pathBaseClean(rawPath: String): String {
        val clean = rawPath.replace('\\', '/').trim().trimEnd('/')
        if (clean.isEmpty()) return ""
        return clean.substringAfterLast('/')
    }

    private fun normalizeActivityPathKey(rawPath: String): String {
        val replaced = rawPath.replace('\\', '/').trim()
        if (replaced.isEmpty()) return ""
        val cleaned = cleanPosixPath(replaced)
        if (cleaned == "." || cleaned == "/") return ""
        return cleaned.removePrefix("./")
    }

    private fun cleanPosixPath(path: String): String {
        val isAbsolute = path.startsWith("/")
        val parts = ArrayDeque<String>()
        for (segment in path.split('/')) {
            when {
                segment.isEmpty() || segment == "." -> Unit
                segment == ".." -> {
                    if (parts.isNotEmpty() && parts.last() != "..") {
                        parts.removeLast()
                    } else if (!isAbsolute) {
                        parts.addLast("..")
                    }
                }
                else -> parts.addLast(segment)
            }
        }
        val joined = parts.joinToString("/")
        return when {
            isAbsolute && joined.isEmpty() -> "/"
            isAbsolute -> "/$joined"
            joined.isEmpty() -> "."
            else -> joined
        }
    }

    private fun mergeLocationsAndPaths(
        locs: List<FileLocation>,
        extraPaths: List<String>,
    ): Pair<List<FileLocation>, List<String>> {
        val outLocs = ArrayList<FileLocation>()
        val outPaths = ArrayList<String>()
        val seenLoc = HashSet<String>()
        val seenPath = HashSet<String>()

        for (loc in locs) {
            val p = loc.path.trim()
            if (p.isEmpty()) continue
            val norm = normalizeActivityPathKey(p)
            val locKey = "$norm:${loc.startLine}:${loc.endLine}"
            if (seenLoc.add(locKey)) {
                outLocs.add(FileLocation(path = p, startLine = loc.startLine, endLine = loc.endLine))
            }
            if (norm.isNotEmpty() && seenPath.add(norm)) {
                outPaths.add(p)
            }
        }

        for (rawP in extraPaths) {
            val p = rawP.trim()
            val norm = normalizeActivityPathKey(p)
            if (norm.isEmpty() || !seenPath.add(norm)) continue
            outPaths.add(p)
        }

        return outLocs to outPaths
    }

    internal fun mergeActivityStatus(a: String, b: String): String {
        val na = normalizeStatus(a)
        val nb = normalizeStatus(b)
        if (na == "failed" || nb == "failed") return "failed"
        if (na == "done" || nb == "done") return "done"
        if (na == "running" || nb == "running") return "running"
        return nb.ifEmpty { na }
    }

    private fun mergeActivityItems(base: ActivityItem, incoming: ActivityItem): ActivityItem {
        val (locs, paths) = mergeLocationsAndPaths(base.locations + incoming.locations, base.filePaths + incoming.filePaths)
        val mergedStatus = mergeActivityStatus(base.status, incoming.status)
        val startedAt = pickEarlierTimestamp(base.startedAt, incoming.startedAt)
        val updatedAt = pickLaterTimestamp(base.updatedAt, incoming.updatedAt)
        val computedDur = computeDurationMs(startedAt, updatedAt)
        return base.copy(
            turnId = base.turnId.ifEmpty { incoming.turnId },
            seq = if (base.seq == 0L) incoming.seq else base.seq,
            name = base.name.ifEmpty { incoming.name },
            command = base.command.ifEmpty { incoming.command },
            summary = base.summary.ifEmpty { incoming.summary },
            inputText = base.inputText.ifEmpty { incoming.inputText },
            output = incoming.output.ifEmpty { base.output },
            title = if (incoming.title.isNotEmpty() && (base.title.isEmpty() || base.title == base.id)) {
                incoming.title
            } else {
                base.title
            },
            locations = locs,
            filePaths = paths,
            additions = maxOf(base.additions, incoming.additions),
            deletions = maxOf(base.deletions, incoming.deletions),
            status = mergedStatus,
            approvalDecision = incoming.approvalDecision.ifEmpty { base.approvalDecision },
            accessKind = if (incoming.accessKind.isNotEmpty() &&
                (base.accessKind.isEmpty() || base.accessKind == ProtocolConstants.ACTIVITY_ACCESS_READ)
            ) {
                incoming.accessKind
            } else {
                base.accessKind
            },
            active = isStatusActive(mergedStatus),
            startedAt = startedAt,
            updatedAt = updatedAt,
            durationMs = if (computedDur > 0L) computedDur else maxOf(base.durationMs, incoming.durationMs),
            collab = SubagentCollabFallback.mergeCollab(base.collab, incoming.collab),
        )
    }

    private fun computeDurationMs(startedAt: String, updatedAt: String): Long {
        val start = parseNonZeroEpochMillis(startedAt) ?: return 0L
        val end = parseNonZeroEpochMillis(updatedAt) ?: return 0L
        return if (end > start) end - start else 0L
    }

    private fun pickEarlierTimestamp(a: String, b: String): String {
        val ma = parseNonZeroEpochMillis(a)
        val mb = parseNonZeroEpochMillis(b)
        return when {
            ma == null -> b
            mb == null -> a
            mb < ma -> b
            else -> a
        }
    }

    private fun pickLaterTimestamp(a: String, b: String): String {
        val ma = parseNonZeroEpochMillis(a)
        val mb = parseNonZeroEpochMillis(b)
        return when {
            ma == null -> b
            mb == null -> a
            mb > ma -> b
            else -> a
        }
    }

    private fun cleanSingleLine(raw: String, maxChars: Int): String {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return ""
        val sb = StringBuilder(trimmed.length)
        var inSpace = false
        for (ch in trimmed) {
            if (ch == '\r' || ch == '\n' || ch == '\t' || ch == ' ') {
                if (!inSpace) {
                    sb.append(' ')
                    inSpace = true
                }
            } else {
                inSpace = false
                sb.append(ch)
            }
        }
        val out = sb.toString().trim()
        return truncateCodePoints(out, maxChars, reserveEllipsisSlot = true)
    }

    /**
     * UTF-16 surrogate-pair-safe Unicode codepoint truncation matching Go rune slicing so
     * astral emoji / CJK extension characters are never split mid-surrogate.
     */
    internal fun truncateCodePoints(
        raw: String,
        maxRunes: Int,
        reserveEllipsisSlot: Boolean = true,
    ): String {
        if (raw.isEmpty() || maxRunes <= 0) return raw
        var runeCount = 0
        var cutLimit = if (reserveEllipsisSlot) (maxRunes - 1).coerceAtLeast(1) else maxRunes
        var cutOffset = raw.length
        var i = 0
        val len = raw.length
        while (i < len) {
            if (runeCount == cutLimit) {
                cutOffset = i
            }
            val step = if (raw[i].isHighSurrogate() && i + 1 < len && raw[i + 1].isLowSurrogate()) 2 else 1
            i += step
            runeCount++
        }
        if (runeCount <= maxRunes) return raw
        if (reserveEllipsisSlot && maxRunes == 1) return "…"
        return raw.substring(0, cutOffset).trimEnd() + "…"
    }
}

internal fun summarizeActivityFallback(
    toolCalls: List<ToolCallState>,
    workLog: List<WorkLogPayload>,
): ActivitySummary = ActivitySummaryFallback.summarize(toolCalls, workLog)

internal fun classifyActivityCategory(kind: String, name: String): String =
    ActivitySummaryFallback.classifyCategory(kind, name)

internal fun isActivityStatusActive(status: String): Boolean =
    ActivitySummaryFallback.isStatusActive(status)

internal fun normalizeActivityStatus(status: String): String =
    ActivitySummaryFallback.normalizeStatus(status)
