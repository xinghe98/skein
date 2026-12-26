package io.github.xinghe98.skein.protocol

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull
import kotlin.math.roundToLong

private const val MAX_COLLAB_DISPLAY_NAME_RUNES = 40
private const val MAX_COLLAB_SUMMARY_RUNES = 120
private const val MAX_COLLAB_BRIEF_RUNES = 6000
private const val MAX_COLLAB_HANDOFF_RUNES = 4000
private const val MAX_COLLAB_UPDATES = 3

/**
 * Pure Kotlin Multiplatform 1:1 mirror of Go `internal/client/subagent_collab.go`.
 * Zero `java.*` or Android platform imports so both Android JVM and iOS Kotlin/Native
 * compile cleanly.
 */
object SubagentCollabFallback {

    private val reMarkdownHeading = Regex("""^#{1,4}\s+(.+?)\s*#*$""")
    private val reAllCapsLabelOnly = Regex("""^([A-Z][A-Z0-9 _/-]{2,})[:：]\s*$""")
    private val reAllCapsLabelLine = Regex("""^([A-Z][A-Z0-9 _/-]{3,})[:：]\s+(.+)$""")
    private val reKnownLabelOnly = Regex(
        """^(deliverables?|background|context|ground truth|task|goal|objective|scope|constraints?|rules?|guidelines?|safety rules?|workspace rules?|workspace safety rules?|important|acceptance criteria|verification|return|output|重要约束|工作约定|注意事项|安全规则|红线|禁止|背景|现状|上下文|任务|目标|需求|交付|交付物|返回|验收)[:：]\s*$""",
        RegexOption.IGNORE_CASE,
    )
    private val reKnownLabelLine = Regex(
        """^(deliverables?|background|context|ground truth|task|goal|objective|scope|constraints?|rules?|guidelines?|safety rules?|workspace rules?|workspace safety rules?|important|acceptance criteria|verification|return|output|重要约束|工作约定|注意事项|安全规则|红线|禁止|背景|现状|上下文|任务|目标|需求|交付|交付物|返回|验收)[:：]\s+(.+)$""",
        RegexOption.IGNORE_CASE,
    )
    private val reTaskHeadingMatch = Regex(
        """^(task|goal|objective|任务|目标|需求)""",
        RegexOption.IGNORE_CASE,
    )
    private val reGreetingOnly = Regex(
        """^(hi|hello|hey|你好|您好)[\s,!！，。.]*$""",
        RegexOption.IGNORE_CASE,
    )
    private val reGreetingPrefix = Regex(
        """^(hi|hello|hey|你好|您好)[\s,!！，]+""",
        RegexOption.IGNORE_CASE,
    )
    private val reRoleBoilerplate = Regex("""^you are\s+""", RegexOption.IGNORE_CASE)
    private val reConversationIdKv = Regex(""""conversation_?id"\s*:\s*"([^"]+)"""", RegexOption.IGNORE_CASE)
    private val reProgressLine = Regex(
        """^(running\s+(agent|background\s+task)\b|spawned\b|\[progress\]\s*)""",
        RegexOption.IGNORE_CASE,
    )
    private val reAsyncNoticeLine = Regex(
        """^(the\s+subagent\s+(will\s+send\s+you\s+a\s+message|is\s+running\s+in\s+the\s+background|runs\s+asynchronously)\b|do\s+not\s+poll\b|you\s+will\s+be\s+notified\b)""",
        RegexOption.IGNORE_CASE,
    )

    private val collabMonogramStops = setOf(
        "the", "a", "an", "of", "for",
        "and", "to", "in", "on", "with",
        "agent", "subagent", "sa",
    )

    private val collabMetaOnlyKeys = setOf(
        "conversationid", "conversation_id",
        "role", "typename", "type_name",
        "status", "model", "workspace",
        "agent_id", "id",
    )

    fun isCollabTool(name: String, kind: String): Boolean {
        when (kind.trim().lowercase()) {
            "subagent", "agent", "collab_agent" -> return true
        }
        val base = ActivitySummaryFallback.normalizeToolBaseName(name)
        when (base) {
            "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
            "task", "agent", "sub_agent", "delegate", "dispatch_agent",
            -> return true
        }
        if (base.startsWith("run ")) {
            when (base.removePrefix("run ").trim()) {
                "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
                "sub_agent", "dispatch_agent",
                -> return true
            }
        }
        return false
    }

    fun isFollowUpToolName(name: String): Boolean {
        val base = ActivitySummaryFallback.normalizeToolBaseName(name)
        if (base == "send_message") return true
        return base.removePrefix("run ").trim() == "send_message"
    }

    fun isSubagentSpawnToolName(name: String): Boolean {
        val base = ActivitySummaryFallback.normalizeToolBaseName(name)
        when (base) {
            "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent" ->
                return true
        }
        if (base.startsWith("run ")) {
            when (base.removePrefix("run ").trim()) {
                "subagent", "invoke_subagent", "spawn_agent", "sub_agent", "dispatch_agent" ->
                    return true
            }
        }
        return false
    }

    fun isGenericCollabName(s: String): Boolean {
        val base = ActivitySummaryFallback.normalizeToolBaseName(s).removePrefix("run ").trim()
        return base in setOf(
            "", "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
            "task", "agent", "sub_agent", "delegate", "dispatch_agent", "collab_agent", "tool",
        )
    }

    fun buildSubagentCollab(
        tc: ToolCallState,
        wl: WorkLogPayload?,
        normalizedStatus: String,
        item: ActivityItem,
    ): SubagentCollab? {
        val isFollowUp = isFollowUpToolName(tc.name) || isFollowUpToolName(item.name)
        val isAssignment = !isFollowUp && (
            item.category == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT ||
                ActivitySummaryFallback.classifyCategory(tc.kind, tc.name) == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT ||
                (wl != null && (wl.subagent != null || ActivitySummaryFallback.classifyCategory(wl.kind, wl.title) == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT))
            )
        if (!isFollowUp && !isAssignment) {
            return null
        }

        val (rawMap, ciMap) = parseCollabInputMap(tc.input, item.inputText)
        val kind = if (isFollowUp) {
            ProtocolConstants.COLLAB_KIND_FOLLOWUP
        } else {
            ProtocolConstants.COLLAB_KIND_ASSIGNMENT
        }

        var briefTruncated = false
        val truncField = lookupCollabField(rawMap, ciMap, "_truncated")
        if (truncField is JsonPrimitive && !truncField.isString && truncField.booleanOrNull == true) {
            briefTruncated = true
        }
        var briefOriginalBytes = 0
        val origBytesField = lookupCollabField(rawMap, ciMap, "_original_bytes")
        val origBytesVal = jsonNumberToInt(origBytesField)
        if (origBytesVal > 0) {
            briefOriginalBytes = origBytesVal
        }

        val recipient = getCollabString(rawMap, ciMap, "Recipient", "recipient", "to", "agent_id", "target").trim()

        if (isFollowUp) {
            var brief = normalizeCollabBriefText(
                getCollabString(rawMap, ciMap, "Message", "message", "Prompt", "prompt", "text", "body", "content"),
            )
            if (brief.isEmpty() && wl != null && wl.summary.trim().isNotEmpty()) {
                brief = normalizeCollabBriefText(wl.summary)
            }
            if (codePointCount(brief) > MAX_COLLAB_BRIEF_RUNES) {
                if (briefOriginalBytes == 0) {
                    briefOriginalBytes = brief.encodeToByteArray().size
                }
                briefTruncated = true
                brief = truncateCollabRunes(brief, MAX_COLLAB_BRIEF_RUNES)
            }
            val summary = extractFollowUpSummary(brief)
            val rawOutput = tc.output.ifEmpty { item.output }
            val outState = extractCollabOutputState(rawOutput, wl, firstNonZeroTime(item.updatedAt, tc.updatedAt))
            val phase = resolveCollabPhase(
                kind = kind,
                normalizedStatus = normalizedStatus,
                tcName = tc.name,
                itemName = item.name,
                handoff = outState.handoff,
                conversationId = outState.conversationId,
                matchedCreated = false,
            )
            return SubagentCollab(
                kind = kind,
                summary = summary,
                brief = brief,
                briefTruncated = briefTruncated,
                briefOriginalBytes = briefOriginalBytes,
                phase = phase,
                conversationId = outState.conversationId,
                updates = outState.updates,
                handoff = outState.handoff,
                recipient = recipient,
            )
        }

        // Assignment path
        val subTasks = extractCollabSubTasks(rawMap, ciMap)

        val subMeta = wl?.subagent
        val metaChildSessionId = subMeta?.childSessionId?.trim().orEmpty()
        val metaRole = subMeta?.role?.trim().orEmpty()
        val metaHarness = subMeta?.harness?.trim().orEmpty()
        val metaEffort = subMeta?.reasoningEffort?.trim().orEmpty()
        val metaEphemeral = subMeta?.ephemeral == true

        var rawType = getCollabString(rawMap, ciMap, "TypeName", "type_name", "agent_type", "subagent_type", "agent")
        if (rawType.isEmpty() && subMeta != null && metaRole.isNotEmpty()) {
            rawType = metaRole
        }
        if (rawType.isEmpty() && subTasks.isNotEmpty()) {
            rawType = inferSubTasksRawType(subTasks)
        }
        var (typeCode, typeRaw) = mapCollabTypeCode(rawType)
        if (typeCode.isEmpty() && subMeta != null) {
            typeCode = "generalist"
        }

        var rawModel = getCollabString(rawMap, ciMap, "Model", "model")
        val subMetaModel = subMeta?.model?.trim().orEmpty()
        if (subMetaModel.isNotEmpty()) {
            rawModel = subMetaModel
        }
        var (modelCode, modelRaw) = mapCollabModelCode(rawModel)
        var modelDisplay = ""
        if (subMetaModel.isNotEmpty()) {
            if (modelRaw.isEmpty()) {
                modelRaw = subMetaModel
            }
            modelDisplay = subMetaModel
        }

        val rawWorkspace = getCollabString(rawMap, ciMap, "Workspace", "workspace", "isolation")
        val workspaceCode = mapCollabWorkspaceCode(rawWorkspace)

        val roleVal = getCollabString(rawMap, ciMap, "Role", "role")
        val agentTypeVal = getCollabString(rawMap, ciMap, "agent_type", "subagent_type")
        val nameVal = getCollabString(rawMap, ciMap, "name", "Name")
        val titleVal = getCollabString(rawMap, ciMap, "Title", "title")
        val descVal = getCollabString(rawMap, ciMap, "description", "Description")

        val (displayName, nameSource) = when {
            subMeta != null && wl.title.trim().isNotEmpty() && wl.title != item.id && !isGenericCollabName(wl.title) ->
                cleanCollabDisplayName(wl.title) to "role"
            subMeta != null && metaRole.isNotEmpty() && !isGenericCollabName(metaRole) ->
                formatRoleDisplayName(metaRole) to "role"
            roleVal.isNotEmpty() && !isGenericCollabName(roleVal) ->
                cleanCollabDisplayName(roleVal) to "role"
            agentTypeVal.isNotEmpty() && !isGenericCollabName(agentTypeVal) ->
                cleanCollabDisplayName(agentTypeVal) to "agent_type"
            nameVal.isNotEmpty() && !isGenericCollabName(nameVal) ->
                cleanCollabDisplayName(nameVal) to "role"
            subTasks.size == 1 && subTasks[0].name.isNotEmpty() && !isGenericCollabName(subTasks[0].name) ->
                cleanCollabDisplayName(subTasks[0].name) to "role"
            titleVal.isNotEmpty() && !isGenericCollabName(titleVal) ->
                cleanCollabDisplayName(titleVal) to "role"
            wl != null && wl.title.trim().isNotEmpty() && wl.title != item.id && !isGenericCollabName(wl.title) ->
                cleanCollabDisplayName(wl.title) to "role"
            rawMap.isNullOrEmpty() && wl == null && item.title.trim().isNotEmpty() &&
                item.title != item.id && !isGenericCollabName(item.title) ->
                cleanCollabDisplayName(item.title) to "role"
            descVal.isNotEmpty() && !isGenericCollabName(descVal) ->
                "" to "description"
            typeCode.isNotEmpty() ->
                "" to "type"
            else ->
                "" to "ordinal"
        }

        val monogram = deriveCollabMonogram(displayName, nameSource, typeCode)

        var brief = getCollabString(rawMap, ciMap, "Prompt", "prompt", "Message", "message", "instructions", "task")
        if (subMeta != null && subMeta.prompt.trim().isNotEmpty()) {
            brief = subMeta.prompt
        }
        val ctxText = getCollabString(rawMap, ciMap, "context", "Context")
        if (brief.isEmpty() && subTasks.isNotEmpty()) {
            brief = synthesizeSubTasksBrief(ctxText, subTasks)
        } else if (brief.isEmpty() && ctxText.isNotEmpty()) {
            brief = ctxText
        } else if (brief.isEmpty() && descVal.isNotEmpty()) {
            brief = descVal
        } else if (brief.isEmpty() && wl != null && wl.summary.trim().isNotEmpty()) {
            brief = wl.summary
        }

        brief = normalizeCollabBriefText(brief)
        var briefSections = if (brief.isNotEmpty()) parseBriefSections(brief) else emptyList()
        if (codePointCount(brief) > MAX_COLLAB_BRIEF_RUNES) {
            if (briefOriginalBytes == 0) {
                briefOriginalBytes = brief.encodeToByteArray().size
            }
            briefTruncated = true
            brief = truncateCollabRunes(brief, MAX_COLLAB_BRIEF_RUNES)
            briefSections = trimBriefSectionsToMaxRunes(briefSections, MAX_COLLAB_BRIEF_RUNES)
        }

        val summaryWL = if (subMeta != null &&
            !ActivitySummaryFallback.isStatusActive(normalizedStatus) &&
            reProgressLine.containsMatchIn(wl.summary.trim()) &&
            brief.isNotEmpty()
        ) {
            wl.copy(summary = "")
        } else {
            wl
        }
        val summary = extractAssignmentSummary(descVal, titleVal, displayName, subTasks, summaryWL, brief, briefSections)

        val rawOutput = tc.output.ifEmpty { item.output }
        val outState = extractCollabOutputState(rawOutput, wl, firstNonZeroTime(item.updatedAt, tc.updatedAt))
        val handoff = if (subMeta != null && subMeta.finalReply.trim().isNotEmpty()) {
            formatOutputPreviewRunes(normalizeCollabBriefText(subMeta.finalReply), MAX_COLLAB_HANDOFF_RUNES)
        } else {
            outState.handoff
        }
        val phase = resolveCollabPhase(
            kind = kind,
            normalizedStatus = normalizedStatus,
            tcName = tc.name,
            itemName = item.name,
            handoff = handoff,
            conversationId = outState.conversationId,
            matchedCreated = outState.matchedCreated,
        )
        val metrics = if (subMeta != null) buildSubagentTelemetry(subMeta) else null

        return SubagentCollab(
            kind = kind,
            childSessionId = metaChildSessionId,
            role = metaRole,
            harness = metaHarness,
            displayName = displayName,
            nameSource = nameSource,
            monogram = monogram,
            summary = summary,
            brief = brief,
            briefSections = briefSections,
            briefTruncated = briefTruncated,
            briefOriginalBytes = briefOriginalBytes,
            subTasks = subTasks,
            typeCode = typeCode,
            typeRaw = typeRaw,
            modelCode = modelCode,
            modelRaw = modelRaw,
            modelDisplay = modelDisplay,
            effort = metaEffort,
            ephemeral = metaEphemeral,
            workspaceCode = workspaceCode,
            phase = phase,
            conversationId = outState.conversationId,
            updates = outState.updates,
            handoff = handoff,
            recipient = recipient,
            metrics = metrics,
        )
    }

    /**
     * Backfills parent session harness, model, and effort metadata onto native harness subagent
     * cards that do not carry explicit Skein cross-harness [SubagentRunMeta].
     * Mirrors Go `client.EnrichSubagentCollabContext`.
     */
    fun enrichContext(
        items: List<ActivityItem>,
        sessionHarness: String,
        sessionModel: String = "",
        sessionEffort: String = "",
    ): List<ActivityItem> {
        if (items.isEmpty()) return items
        val sessHarness = sessionHarness.trim()
        val sessModel = sessionModel.trim()
        val sessEffort = sessionEffort.trim()
        if (sessHarness.isEmpty() && sessModel.isEmpty() && sessEffort.isEmpty()) return items
        var changed = false
        val out = ArrayList<ActivityItem>(items.size)
        for (item in items) {
            val c = item.collab
            if (c == null || c.kind != ProtocolConstants.COLLAB_KIND_ASSIGNMENT) {
                out.add(item)
                continue
            }
            var nextHarness = c.harness
            var nextModelDisplay = c.modelDisplay
            var nextEffort = c.effort
            if (nextHarness.isEmpty() && sessHarness.isNotEmpty()) {
                nextHarness = sessHarness
            }
            if (nextModelDisplay.isEmpty()) {
                val raw = c.modelRaw.trim()
                if (raw.isNotEmpty()) {
                    nextModelDisplay = raw
                } else if (c.modelCode == "same" && sessModel.isNotEmpty()) {
                    nextModelDisplay = sessModel
                    if (nextEffort.isEmpty() && sessEffort.isNotEmpty()) {
                        nextEffort = sessEffort
                    }
                }
            }
            if (nextHarness != c.harness || nextModelDisplay != c.modelDisplay || nextEffort != c.effort) {
                changed = true
                out.add(
                    item.copy(
                        collab = c.copy(
                            harness = nextHarness,
                            modelDisplay = nextModelDisplay,
                            effort = nextEffort,
                        ),
                    ),
                )
            } else {
                out.add(item)
            }
        }
        return if (changed) out else items
    }

    fun buildSubagentTelemetry(meta: SubagentRunMeta?): SubagentTelemetry? {
        if (meta == null) return null
        if (meta.durationMs <= 0L &&
            meta.activeStreamMs <= 0L &&
            meta.ttftMs <= 0L &&
            meta.tokensPerSec <= 0.0 &&
            meta.usage == null
        ) {
            return null
        }
        val durationMs = meta.durationMs.coerceAtLeast(0L)
        val activeStreamMs = meta.activeStreamMs.coerceAtLeast(0L)
        val ttftMs = meta.ttftMs.coerceAtLeast(0L)
        var totalTokens = 0L
        var inputTokens = 0L
        var outputTokens = 0L
        var reasoningTokens = 0L
        var cachedTokens = 0L
        var cacheWriteTokens = 0L
        var costUsd = 0.0
        var costSource = ""
        var genTok = 0L
        meta.usage?.let { usage ->
            val comp = TurnMetricsFallback.effectiveTokenComponents(meta.harness, usage)
            totalTokens = TurnMetricsFallback.effectiveTotalTokens(meta.harness, usage)
            inputTokens = comp.uncachedInput
            outputTokens = comp.output
            reasoningTokens = comp.reasoning
            cachedTokens = comp.cachedRead
            cacheWriteTokens = comp.cacheWrite
            if (usage.costUsd > 0.0 && !usage.costUsd.isNaN() && !usage.costUsd.isInfinite()) {
                costUsd = usage.costUsd
            }
            costSource = usage.costSource.trim()
            genTok = comp.output + comp.reasoning
        }
        var tps = roundTps(meta.tokensPerSec)
        if (tps <= 0.0 && genTok > 0L) {
            val denomMs = if (activeStreamMs > 0L) activeStreamMs else durationMs
            if (denomMs > 0L) {
                tps = roundTps(genTok.toDouble() / (denomMs.toDouble() / 1000.0))
            }
        }
        val tier = when (TurnMetricsFallback.throughputSpeedTier(tps)) {
            ThroughputTier.FAST -> "fast"
            ThroughputTier.STEADY -> "steady"
            ThroughputTier.SLOW -> "slow"
            ThroughputTier.NONE -> ""
        }
        return SubagentTelemetry(
            costUsd = costUsd,
            costSource = costSource,
            tokensPerSec = tps,
            throughputTier = tier,
            totalTokens = totalTokens,
            inputTokens = inputTokens,
            outputTokens = outputTokens,
            reasoningTokens = reasoningTokens,
            cachedTokens = cachedTokens,
            cacheWriteTokens = cacheWriteTokens,
            durationMs = durationMs,
            activeStreamMs = activeStreamMs,
            ttftMs = ttftMs,
        )
    }

    private fun roundTps(raw: Double): Double {
        if (raw <= 0.0 || raw.isNaN() || raw.isInfinite()) return 0.0
        return (raw * 10.0).roundToLong() / 10.0
    }

    private fun formatRoleDisplayName(role: String): String {
        val trimmed = role.trim()
        if (trimmed.isEmpty()) return ""
        val parts = trimmed.split('-', '_', ' ', '\t', '\n').filter { it.isNotEmpty() }
        if (parts.isEmpty()) return cleanCollabDisplayName(trimmed)
        val titled = parts.joinToString(" ") { p ->
            p.replaceFirstChar { ch -> if (ch.isLowerCase()) ch.titlecase() else ch.toString() }
        }
        return cleanCollabDisplayName(titled)
    }

    private fun mergeSubagentRunMeta(base: SubagentRunMeta?, incoming: SubagentRunMeta?): SubagentRunMeta? {
        if (base == null) return incoming
        if (incoming == null) return base
        return base.copy(
            childSessionId = incoming.childSessionId.trim().ifEmpty { base.childSessionId },
            role = incoming.role.trim().ifEmpty { base.role },
            harness = incoming.harness.trim().ifEmpty { base.harness },
            model = incoming.model.trim().ifEmpty { base.model },
            reasoningEffort = incoming.reasoningEffort.trim().ifEmpty { base.reasoningEffort },
            ephemeral = base.ephemeral || incoming.ephemeral,
            prompt = if (incoming.prompt.trim().isNotEmpty()) incoming.prompt else base.prompt,
            finalReply = if (incoming.finalReply.trim().isNotEmpty()) incoming.finalReply else base.finalReply,
            durationMs = if (incoming.durationMs > 0L) incoming.durationMs else base.durationMs,
            activeStreamMs = if (incoming.activeStreamMs > 0L) incoming.activeStreamMs else base.activeStreamMs,
            ttftMs = if (incoming.ttftMs > 0L) incoming.ttftMs else base.ttftMs,
            tokensPerSec = if (incoming.tokensPerSec > 0.0) incoming.tokensPerSec else base.tokensPerSec,
            usage = incoming.usage ?: base.usage,
        )
    }

    private fun mergeWorkLogPayload(existing: WorkLogPayload, incoming: WorkLogPayload): WorkLogPayload {
        val nextTitle = incoming.title.trim().let { t ->
            if (t.isNotEmpty() && (existing.title.trim().isEmpty() || isGenericCollabName(existing.title) || !isGenericCollabName(t))) {
                incoming.title
            } else {
                existing.title
            }
        }
        val nextSummary = when {
            incoming.summary.trim().isNotEmpty() -> incoming.summary
            ActivitySummaryFallback.isStatusActive(existing.status) &&
                incoming.status.isNotBlank() &&
                !ActivitySummaryFallback.isStatusActive(incoming.status) &&
                reProgressLine.containsMatchIn(existing.summary.trim()) -> ""
            else -> existing.summary
        }
        val nextPaths = if (incoming.filePaths.isNotEmpty()) {
            (existing.filePaths + incoming.filePaths).distinct()
        } else {
            existing.filePaths
        }
        val nextStatus = when {
            existing.status.trim().isEmpty() -> incoming.status
            incoming.status.trim().isEmpty() -> existing.status
            else -> ActivitySummaryFallback.mergeActivityStatus(existing.status, incoming.status)
        }
        val nextSeq = if (incoming.seq > 0L && (existing.seq == 0L || incoming.seq < existing.seq)) {
            incoming.seq
        } else {
            existing.seq
        }
        return existing.copy(
            entryId = incoming.entryId.trim().ifEmpty { existing.entryId },
            turnId = incoming.turnId.trim().ifEmpty { existing.turnId },
            kind = incoming.kind.trim().ifEmpty { existing.kind },
            title = nextTitle,
            summary = nextSummary,
            filePaths = nextPaths,
            additions = maxOf(existing.additions, incoming.additions),
            deletions = maxOf(existing.deletions, incoming.deletions),
            status = nextStatus,
            subagent = mergeSubagentRunMeta(existing.subagent, incoming.subagent),
            seq = nextSeq,
        )
    }

    private fun mergeSubagentTelemetry(base: SubagentTelemetry?, incoming: SubagentTelemetry?): SubagentTelemetry? {
        if (base == null) return incoming
        if (incoming == null) return base
        return base.copy(
            costUsd = if (incoming.costUsd > 0.0) incoming.costUsd else base.costUsd,
            costSource = incoming.costSource.ifEmpty { base.costSource },
            tokensPerSec = if (incoming.tokensPerSec > 0.0) incoming.tokensPerSec else base.tokensPerSec,
            throughputTier = incoming.throughputTier.ifEmpty { base.throughputTier },
            totalTokens = if (incoming.totalTokens > 0L) incoming.totalTokens else base.totalTokens,
            inputTokens = if (incoming.inputTokens > 0L) incoming.inputTokens else base.inputTokens,
            outputTokens = if (incoming.outputTokens > 0L) incoming.outputTokens else base.outputTokens,
            reasoningTokens = if (incoming.reasoningTokens > 0L) incoming.reasoningTokens else base.reasoningTokens,
            cachedTokens = if (incoming.cachedTokens > 0L) incoming.cachedTokens else base.cachedTokens,
            cacheWriteTokens = if (incoming.cacheWriteTokens > 0L) incoming.cacheWriteTokens else base.cacheWriteTokens,
            durationMs = if (incoming.durationMs > 0L) incoming.durationMs else base.durationMs,
            activeStreamMs = if (incoming.activeStreamMs > 0L) incoming.activeStreamMs else base.activeStreamMs,
            ttftMs = if (incoming.ttftMs > 0L) incoming.ttftMs else base.ttftMs,
        )
    }

    /**
     * Builds [SubagentCollab] records from raw (unpreviewed) tool inputs/outputs, assigns
     * deterministic per-turn ordinals and tones, cleans generic subagent titles, and links
     * `send_message` follow-ups onto their target colleague assignments.
     */
    fun finalizePostPass(
        items: MutableList<ActivityItem>,
        rawTCByIdx: Map<Int, ToolCallState> = emptyMap(),
        rawWLsByIdx: Map<Int, List<WorkLogPayload>> = emptyMap(),
        preserveExisting: Boolean = false,
    ) {
        if (items.isEmpty()) return

        // Pass 1: build SubagentCollab for every eligible assignment or follow-up item.
        for (i in items.indices) {
            if (preserveExisting && items[i].collab != null) continue
            val tc = rawTCByIdx[i] ?: ToolCallState()
            val wls = rawWLsByIdx[i].orEmpty()
            val effectiveWL = when {
                wls.isEmpty() -> null
                wls.size == 1 -> wls[0]
                else -> {
                    var merged = wls[0]
                    for (j in 1 until wls.size) {
                        merged = mergeWorkLogPayload(merged, wls[j])
                    }
                    merged
                }
            }

            if (items[i].category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT &&
                !isFollowUpToolName(items[i].name) &&
                !isFollowUpToolName(tc.name) &&
                effectiveWL?.subagent == null
            ) {
                continue
            }

            var collab = buildSubagentCollab(tc, effectiveWL, items[i].status, items[i]) ?: continue
            val subDurationMs = effectiveWL?.subagent?.durationMs ?: 0L

            // Fold distinct progress summaries from earlier WorkLog updates for this item.
            if (wls.size > 1) {
                val extra = ArrayList<CollabUpdate>(collab.updates.size + wls.size)
                val seen = HashSet<String>(collab.updates.size + wls.size)
                for (j in 0 until wls.size - 1) {
                    val wl = wls[j]
                    val note = wl.summary.trim()
                    if (note.isEmpty() || note == collab.summary || note == collab.brief || note in seen) {
                        continue
                    }
                    if (ActivitySummaryFallback.isStatusActive(wl.status) || reProgressLine.containsMatchIn(note)) {
                        seen.add(note)
                        extra.add(CollabUpdate(text = note))
                    }
                }
                for (u in collab.updates) {
                    if (seen.add(u.text)) {
                        extra.add(u)
                    }
                }
                val bounded = if (extra.size > MAX_COLLAB_UPDATES) extra.takeLast(MAX_COLLAB_UPDATES) else extra
                collab = collab.copy(updates = bounded)
            }

            val nextCategory = if (effectiveWL?.subagent != null &&
                collab.kind == ProtocolConstants.COLLAB_KIND_ASSIGNMENT
            ) {
                ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT
            } else {
                items[i].category
            }
            items[i] = items[i].copy(
                category = nextCategory,
                durationMs = if (subDurationMs > 0L) subDurationMs else items[i].durationMs,
                collab = collab,
            )
        }

        // Pass 2: assign deterministic per-turn ordinals, ToneIndex, Monogram fallback, and clean Title.
        val turnOrdinals = HashMap<String, Int>()
        for (i in items.indices) {
            val c = items[i].collab
            if (items[i].category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT ||
                c == null ||
                c.kind != ProtocolConstants.COLLAB_KIND_ASSIGNMENT
            ) {
                continue
            }
            val turnKey = items[i].turnId.trim()
            val ord = (turnOrdinals[turnKey] ?: 0) + 1
            turnOrdinals[turnKey] = ord
            val updatedCollab = c.copy(
                ordinal = ord,
                toneIndex = (ord - 1) % 4,
                monogram = c.monogram.ifEmpty { "#$ord" },
            )
            val updatedTitle = when {
                updatedCollab.displayName.isNotEmpty() && updatedCollab.nameSource != "description" ->
                    updatedCollab.displayName
                updatedCollab.summary.isNotEmpty() ->
                    updatedCollab.summary
                isGenericCollabName(items[i].title) ->
                    "#$ord"
                else ->
                    items[i].title
            }
            items[i] = items[i].copy(title = updatedTitle, collab = updatedCollab)
        }

        // Pass 3: link send_message follow-ups to target colleague assignments.
        for (i in items.indices) {
            val c = items[i].collab
            if (c == null || c.kind != ProtocolConstants.COLLAB_KIND_FOLLOWUP) continue
            if (preserveExisting && c.linkedItemId.isNotEmpty()) continue

            val recipient = c.recipient.trim()
            val targetIdx = findCollabFollowUpTarget(items, i, recipient)
            if (targetIdx >= 0) {
                val targetItem = items[targetIdx]
                val targetCollab = targetItem.collab
                val linkedCollab = c.copy(linkedItemId = targetItem.id)
                val text = c.brief.trim().ifEmpty { c.summary.trim() }
                if (text.isNotEmpty() && targetCollab != null) {
                    val alreadyLinked = targetCollab.followUps.any { it.itemId == items[i].id && items[i].id.isNotEmpty() }
                    if (!alreadyLinked) {
                        val followUpAt = if (ActivitySummaryFallback.parseNonZeroEpochMillis(items[i].startedAt) != null) {
                            items[i].startedAt.trim()
                        } else {
                            ""
                        }
                        val followUp = CollabFollowUp(
                            itemId = items[i].id,
                            text = text,
                            at = followUpAt,
                        )
                        items[targetIdx] = targetItem.copy(
                            collab = targetCollab.copy(followUps = targetCollab.followUps + followUp),
                        )
                    }
                }
                val newTitle = if (c.summary.isNotEmpty() && isGenericCollabName(items[i].title)) {
                    c.summary
                } else {
                    items[i].title
                }
                items[i] = items[i].copy(title = newTitle, collab = linkedCollab)
            } else {
                val unlinkedCollab = c.copy(linkedItemId = "")
                val newTitle = if (c.summary.isNotEmpty() && isGenericCollabName(items[i].title)) {
                    c.summary
                } else {
                    items[i].title
                }
                items[i] = items[i].copy(
                    category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                    title = newTitle,
                    collab = unlinkedCollab,
                )
            }
        }
    }

    fun mergeCollab(base: SubagentCollab?, incoming: SubagentCollab?): SubagentCollab? {
        if (base == null) return incoming
        if (incoming == null) return base
        return base.copy(
            childSessionId = incoming.childSessionId.ifEmpty { base.childSessionId },
            role = incoming.role.ifEmpty { base.role },
            harness = incoming.harness.ifEmpty { base.harness },
            displayName = if (base.displayName.isEmpty() && incoming.displayName.isNotEmpty()) incoming.displayName else base.displayName,
            nameSource = if (base.displayName.isEmpty() && incoming.displayName.isNotEmpty()) incoming.nameSource else base.nameSource,
            monogram = if (base.monogram.isEmpty() && incoming.monogram.isNotEmpty()) incoming.monogram else base.monogram,
            summary = if (base.summary.isEmpty() && incoming.summary.isNotEmpty()) incoming.summary else base.summary,
            brief = if (base.brief.isEmpty() && incoming.brief.isNotEmpty()) incoming.brief else base.brief,
            briefSections = if (base.brief.isEmpty() && incoming.brief.isNotEmpty()) incoming.briefSections else base.briefSections,
            briefTruncated = base.briefTruncated || incoming.briefTruncated,
            briefOriginalBytes = maxOf(base.briefOriginalBytes, incoming.briefOriginalBytes),
            subTasks = if (base.subTasks.isEmpty() && incoming.subTasks.isNotEmpty()) incoming.subTasks else base.subTasks,
            typeCode = if (base.typeCode.isEmpty() && incoming.typeCode.isNotEmpty()) incoming.typeCode else base.typeCode,
            typeRaw = if (base.typeCode.isEmpty() && incoming.typeCode.isNotEmpty()) incoming.typeRaw else base.typeRaw,
            modelCode = if (base.modelCode.isEmpty() && incoming.modelCode.isNotEmpty()) incoming.modelCode else base.modelCode,
            modelRaw = if (base.modelCode.isEmpty() && incoming.modelCode.isNotEmpty()) incoming.modelRaw else base.modelRaw,
            modelDisplay = incoming.modelDisplay.ifEmpty { base.modelDisplay },
            effort = incoming.effort.ifEmpty { base.effort },
            ephemeral = base.ephemeral || incoming.ephemeral,
            workspaceCode = if (base.workspaceCode.isEmpty() && incoming.workspaceCode.isNotEmpty()) incoming.workspaceCode else base.workspaceCode,
            conversationId = incoming.conversationId.ifEmpty { base.conversationId },
            handoff = incoming.handoff.ifEmpty { base.handoff },
            updates = incoming.updates.ifEmpty { base.updates },
            followUps = incoming.followUps.ifEmpty { base.followUps },
            phase = incoming.phase.ifEmpty { base.phase },
            recipient = if (base.recipient.isEmpty() && incoming.recipient.isNotEmpty()) incoming.recipient else base.recipient,
            linkedItemId = if (base.linkedItemId.isEmpty() && incoming.linkedItemId.isNotEmpty()) incoming.linkedItemId else base.linkedItemId,
            metrics = mergeSubagentTelemetry(base.metrics, incoming.metrics),
        )
    }

    internal fun parseBriefSections(brief: String): List<CollabBriefSection> {
        val trimmed = brief.trim()
        if (trimmed.isEmpty()) return emptyList()

        data class RawSec(val heading: String, val body: String)

        val lines = trimmed.split('\n')
        val rawSecs = ArrayList<RawSec>()
        var curHeading = ""
        val curLines = ArrayList<String>()
        var inFence = false

        fun flush() {
            val body = curLines.joinToString("\n").trim()
            if (body.isNotEmpty()) {
                rawSecs.add(RawSec(curHeading, body))
            }
            curHeading = ""
            curLines.clear()
        }

        for (line in lines) {
            val trimLine = line.trim()
            if (trimLine.startsWith("```") || trimLine.startsWith("~~~")) {
                inFence = !inFence
                curLines.add(line)
                continue
            }
            if (!inFence) {
                val header = matchBriefSectionHeader(trimLine)
                if (header != null) {
                    flush()
                    curHeading = header.first
                    if (header.second.isNotEmpty()) {
                        curLines.add(header.second)
                    }
                    continue
                }
            }
            curLines.add(line)
        }
        flush()

        if (rawSecs.isEmpty()) {
            return listOf(CollabBriefSection(kind = "task", body = trimmed))
        }

        return rawSecs.mapIndexed { idx, rs ->
            CollabBriefSection(
                kind = classifyBriefSectionKind(rs.heading, idx == 0),
                heading = rs.heading,
                body = rs.body,
            )
        }
    }

    internal fun trimBriefSectionsToMaxRunes(
        sections: List<CollabBriefSection>,
        maxTotalRunes: Int,
    ): List<CollabBriefSection> {
        if (sections.isEmpty() || maxTotalRunes <= 0) return sections

        val origLens = IntArray(sections.size)
        var totalRunes = 0
        for (i in sections.indices) {
            val n = codePointCount(sections[i].body)
            origLens[i] = n
            totalRunes += n
        }
        if (totalRunes <= maxTotalRunes) return sections

        val alloc = IntArray(sections.size)
        val fixed = BooleanArray(sections.size)
        var remBudget = maxTotalRunes
        var remCount = sections.size

        // Keep sections that already fit within an equal share untouched so huge
        // context blocks absorb truncation without mangling short task/rules sections.
        while (remCount > 0) {
            val fair = remBudget / remCount
            var progressed = false
            for (i in origLens.indices) {
                if (fixed[i]) continue
                if (origLens[i] <= fair) {
                    alloc[i] = origLens[i]
                    fixed[i] = true
                    remBudget -= origLens[i]
                    remCount--
                    progressed = true
                }
            }
            if (!progressed) break
        }

        if (remCount > 0) {
            var remOrig = 0
            for (i in origLens.indices) {
                if (!fixed[i]) remOrig += origLens[i]
            }
            var used = 0
            for (i in origLens.indices) {
                if (fixed[i]) continue
                val l = origLens[i]
                var share = ((l.toLong() * remBudget.toLong()) / maxOf(1, remOrig).toLong()).toInt()
                if (share == 0 && l > 0 && remBudget > 0) {
                    share = 1
                }
                if (share > l) {
                    share = l
                }
                alloc[i] = share
                used += share
            }
            while (used < remBudget) {
                var bestIdx = -1
                var bestGap = 0
                for (i in origLens.indices) {
                    if (fixed[i]) continue
                    val gap = origLens[i] - alloc[i]
                    if (gap > bestGap) {
                        bestGap = gap
                        bestIdx = i
                    }
                }
                if (bestIdx < 0) break
                alloc[bestIdx]++
                used++
            }
            while (used > remBudget) {
                var bestIdx = -1
                var bestAlloc = 0
                for (i in alloc.indices) {
                    if (fixed[i]) continue
                    if (alloc[i] > bestAlloc) {
                        bestAlloc = alloc[i]
                        bestIdx = i
                    }
                }
                if (bestIdx < 0 || bestAlloc == 0) break
                alloc[bestIdx]--
                used--
            }
        }

        return sections.mapIndexed { i, sec ->
            if (origLens[i] > alloc[i]) {
                sec.copy(body = truncateCollabRunes(sec.body, alloc[i]))
            } else {
                sec
            }
        }
    }

    private fun findCollabFollowUpTarget(
        items: List<ActivityItem>,
        followUpIdx: Int,
        recipient: String,
    ): Int {
        if (recipient.isEmpty()) return -1
        val turnId = items[followUpIdx].turnId.trim()
        val fuSeq = items[followUpIdx].seq

        fun matchById(idx: Int): Boolean {
            val cand = items[idx]
            val collab = cand.collab ?: return false
            if (cand.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT ||
                collab.kind != ProtocolConstants.COLLAB_KIND_ASSIGNMENT
            ) {
                return false
            }
            if (collab.conversationId.trim().equals(recipient, ignoreCase = true)) return true
            if (collab.childSessionId.trim().equals(recipient, ignoreCase = true)) return true
            return false
        }

        fun matchByNameOrRole(idx: Int): Boolean {
            val cand = items[idx]
            val collab = cand.collab ?: return false
            if (cand.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT ||
                collab.kind != ProtocolConstants.COLLAB_KIND_ASSIGNMENT
            ) {
                return false
            }
            if (collab.displayName.trim().equals(recipient, ignoreCase = true)) return true
            if (collab.role.trim().equals(recipient, ignoreCase = true)) return true
            return false
        }

        // 1. Prefer same TurnID (ConversationID/ChildSessionID first, then DisplayName/Role; nearest preceding first, then any in turn).
        for (j in followUpIdx - 1 downTo 0) {
            if (items[j].turnId.trim() == turnId && matchById(j)) return j
        }
        for (j in followUpIdx + 1 until items.size) {
            if (items[j].turnId.trim() == turnId && matchById(j)) return j
        }
        for (j in followUpIdx - 1 downTo 0) {
            if (items[j].turnId.trim() == turnId && matchByNameOrRole(j)) return j
        }
        for (j in followUpIdx + 1 until items.size) {
            if (items[j].turnId.trim() == turnId && matchByNameOrRole(j)) return j
        }

        // 2. Fallback: any earlier assignment across turns (most recent first), then later items
        //    whose sequence is unset or does not postdate the follow-up (e.g. WorkLog-only items).
        for (j in followUpIdx - 1 downTo 0) {
            if (matchById(j)) return j
        }
        for (j in followUpIdx + 1 until items.size) {
            if (matchById(j) && (fuSeq == 0L || items[j].seq == 0L || items[j].seq <= fuSeq)) return j
        }
        for (j in followUpIdx - 1 downTo 0) {
            if (matchByNameOrRole(j)) return j
        }
        for (j in followUpIdx + 1 until items.size) {
            if (matchByNameOrRole(j) && (fuSeq == 0L || items[j].seq == 0L || items[j].seq <= fuSeq)) return j
        }
        return -1
    }

    // --- Parsing helpers ---

    private fun parseCollabInputMap(
        raw: JsonElement?,
        fallbackInputText: String,
    ): Pair<Map<String, JsonElement>?, Map<String, JsonElement>?> {
        val obj: JsonObject? = when {
            raw is JsonObject -> raw.takeIf { it.isNotEmpty() }
            raw == null || raw is JsonNull -> {
                val fb = fallbackInputText.trim()
                if (fb.startsWith("{")) parseJsonObjectOrNull(fb) else null
            }
            else -> null
        }
        if (obj == null || obj.isEmpty()) return null to null
        val ci = buildCaseInsensitiveMap(obj)
        return obj to ci
    }

    private fun parseJsonObjectOrNull(raw: String): JsonObject? {
        val trimmed = raw.trim()
        if (!trimmed.startsWith("{")) return null
        return runCatching {
            ProtocolJson.parseToJsonElement(trimmed) as? JsonObject
        }.getOrNull()?.takeIf { it.isNotEmpty() }
    }

    private fun buildCaseInsensitiveMap(obj: JsonObject): Map<String, JsonElement> {
        val ci = LinkedHashMap<String, JsonElement>(obj.size)
        for ((k, v) in obj) {
            val lk = k.lowercase()
            if (lk !in ci) {
                ci[lk] = v
            }
        }
        return ci
    }

    private fun lookupCollabField(
        rawMap: Map<String, JsonElement>?,
        ciMap: Map<String, JsonElement>?,
        vararg keys: String,
    ): JsonElement? {
        if (rawMap.isNullOrEmpty()) return null
        for (k in keys) {
            val v = rawMap[k]
            if (v != null && v !is JsonNull) return v
        }
        if (ciMap != null) {
            for (k in keys) {
                val v = ciMap[k.lowercase()]
                if (v != null && v !is JsonNull) return v
            }
        }
        return null
    }

    private fun getCollabString(
        rawMap: Map<String, JsonElement>?,
        ciMap: Map<String, JsonElement>?,
        vararg keys: String,
    ): String {
        if (rawMap.isNullOrEmpty()) return ""
        for (k in keys) {
            val v = rawMap[k]
            if (v is JsonPrimitive && v.isString) {
                val trimmed = v.content.trim()
                if (trimmed.isNotEmpty()) return trimmed
            }
        }
        if (ciMap != null) {
            for (k in keys) {
                val v = ciMap[k.lowercase()]
                if (v is JsonPrimitive && v.isString) {
                    val trimmed = v.content.trim()
                    if (trimmed.isNotEmpty()) return trimmed
                }
            }
        }
        return ""
    }

    private fun jsonNumberToInt(v: JsonElement?): Int {
        if (v !is JsonPrimitive || v.isString) return 0
        return v.intOrNull ?: v.longOrNull?.toInt() ?: v.doubleOrNull?.toInt() ?: 0
    }

    private fun extractCollabSubTasks(
        rawMap: Map<String, JsonElement>?,
        ciMap: Map<String, JsonElement>?,
    ): List<CollabSubTask> {
        val rawTasks = lookupCollabField(rawMap, ciMap, "tasks", "Tasks") as? JsonArray ?: return emptyList()
        if (rawTasks.isEmpty()) return emptyList()
        val out = ArrayList<CollabSubTask>(rawTasks.size)
        for (elem in rawTasks) {
            val m = elem as? JsonObject ?: continue
            if (m.isEmpty()) continue
            val ci = buildCaseInsensitiveMap(m)
            val st = CollabSubTask(
                name = getCollabString(m, ci, "name", "id", "title").trim(),
                agent = getCollabString(m, ci, "agent", "type", "subagent_type", "agent_type", "role").trim(),
                task = getCollabString(m, ci, "task", "prompt", "description", "instructions").trim(),
            )
            if (st.name.isNotEmpty() || st.agent.isNotEmpty() || st.task.isNotEmpty()) {
                out.add(st)
            }
        }
        return out
    }

    private fun inferSubTasksRawType(subTasks: List<CollabSubTask>): String {
        if (subTasks.isEmpty()) return ""
        if (subTasks.size == 1) return subTasks[0].agent
        var commonCode = ""
        var commonRaw = ""
        for (st in subTasks) {
            if (st.agent.trim().isEmpty()) continue
            val (code, _) = mapCollabTypeCode(st.agent)
            if (commonCode.isEmpty()) {
                commonCode = code
                commonRaw = st.agent
                continue
            }
            if (code != commonCode) {
                return "generalist"
            }
        }
        return commonRaw.ifEmpty { "generalist" }
    }

    private fun mapCollabTypeCode(raw: String): Pair<String, String> {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return "" to ""
        return when (trimmed.lowercase()) {
            "self", "default", "general", "generalist", "general-purpose", "general_purpose", "worker", "coding" ->
                "generalist" to ""
            "research", "researcher", "explore", "explorer", "scout" ->
                "research" to ""
            "image", "image-generator", "image_generator", "imagegen" ->
                "image" to ""
            "review", "reviewer", "code-reviewer", "code_reviewer", "audit", "auditor" ->
                "reviewer" to ""
            else ->
                "custom" to trimmed
        }
    }

    private fun mapCollabModelCode(raw: String): Pair<String, String> {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return "" to ""
        return when (trimmed.lowercase()) {
            "inherit", "same", "default" -> "same" to ""
            "pro" -> "pro" to ""
            "flash" -> "flash" to ""
            "flash_lite", "flash-lite", "flashlite" -> "flash_lite" to ""
            else -> "custom" to trimmed
        }
    }

    private fun mapCollabWorkspaceCode(raw: String): String =
        when (raw.trim().lowercase()) {
            "inherit", "shared", "none" -> "shared"
            "branch" -> "branch"
            "share", "copy", "worktree" -> "copy"
            else -> ""
        }

    private fun cleanCollabDisplayName(s: String): String {
        val norm = s.replace("\r\n", "\n").replace("\r", "\n")
        val firstLine = norm.split('\n').firstOrNull { it.trim().isNotEmpty() }?.trim().orEmpty()
        val out = cleanSingleLineRunes(firstLine, 0).trimEnd('.', '。').trim()
        return truncateCollabRunes(out, MAX_COLLAB_DISPLAY_NAME_RUNES)
    }

    private fun deriveCollabMonogram(displayName: String, nameSource: String, typeCode: String): String {
        if (displayName.isNotEmpty() && nameSource != "description") {
            if (hasHanRune(displayName)) {
                var trimmed = displayName.trim()
                for (prefix in listOf("子代理", "负责", "子")) {
                    if (trimmed.startsWith(prefix)) {
                        val rest = trimmed.removePrefix(prefix).trim()
                        if (hasHanRune(rest)) {
                            trimmed = rest
                            break
                        }
                    }
                }
                for (cp in trimmed.toCodePoints()) {
                    if (isHanCodePoint(cp)) {
                        return codePointToString(cp)
                    }
                }
            }

            val tokens = splitAlphaNumTokens(displayName)
            val filtered = tokens.filter { it.lowercase() !in collabMonogramStops }.ifEmpty { tokens }
            if (filtered.size >= 2) {
                val r1 = firstCodePoint(filtered[0])
                val r2 = firstCodePoint(filtered[1])
                return buildString(4) {
                    appendCodePoint(r1)
                    appendCodePoint(r2)
                }.uppercase()
            }
            if (filtered.size == 1) {
                val w = filtered[0]
                if (codePointCount(w) == 2 && isAllUpperAscii(w)) {
                    return w
                }
                return codePointToString(firstCodePoint(w)).uppercase()
            }
        }

        return when (typeCode) {
            "research" -> "R"
            "image" -> "I"
            "reviewer" -> "C"
            "generalist" -> "G"
            else -> ""
        }
    }

    private fun synthesizeSubTasksBrief(ctxText: String, subTasks: List<CollabSubTask>): String {
        val sb = StringBuilder()
        val ctx = ctxText.trim()
        if (ctx.isNotEmpty()) {
            sb.append("## Context\n")
            sb.append(ctx)
            sb.append("\n\n")
        }
        if (subTasks.size == 1 && subTasks[0].task.isNotEmpty()) {
            if (sb.isNotEmpty()) {
                sb.append("## Task\n")
            }
            sb.append(subTasks[0].task)
            return sb.toString()
        }
        sb.append("## Task\n")
        subTasks.forEachIndexed { i, st ->
            if (i > 0) sb.append('\n')
            when {
                st.name.isNotEmpty() && st.task.isNotEmpty() -> {
                    sb.append("- **")
                    sb.append(st.name)
                    sb.append("**: ")
                    sb.append(st.task)
                }
                st.name.isNotEmpty() -> {
                    sb.append("- ")
                    sb.append(st.name)
                }
                else -> {
                    sb.append("- ")
                    sb.append(st.task)
                }
            }
        }
        return sb.toString()
    }

    private fun normalizeCollabBriefText(s: String): String {
        if (s.isEmpty()) return ""
        return s.replace("\r\n", "\n").replace("\r", "\n").trim()
    }

    private fun matchBriefSectionHeader(trimLine: String): Pair<String, String>? {
        if (trimLine.isEmpty()) return null
        reMarkdownHeading.find(trimLine)?.let { m ->
            val h = m.groupValues[1].trimEnd(':', '：').trim()
            if (h.isNotEmpty()) return h to ""
        }
        reKnownLabelOnly.find(trimLine)?.let { m ->
            return m.groupValues[1].trim() to ""
        }
        reAllCapsLabelOnly.find(trimLine)?.let { m ->
            if (countUpperAscii(m.groupValues[1]) >= 2) {
                return m.groupValues[1].trim() to ""
            }
        }
        reKnownLabelLine.find(trimLine)?.let { m ->
            return m.groupValues[1].trim() to m.groupValues[2].trim()
        }
        reAllCapsLabelLine.find(trimLine)?.let { m ->
            val label = m.groupValues[1]
            if (countUpperAscii(label) >= 4 && label.trim().contains(' ')) {
                return label.trim() to m.groupValues[2].trim()
            }
        }
        return null
    }

    private fun countUpperAscii(s: String): Int {
        var n = 0
        for (ch in s) {
            if (ch in 'A'..'Z') n++
        }
        return n
    }

    private fun classifyBriefSectionKind(heading: String, isFirst: Boolean): String {
        val h = heading.trim().lowercase()
        if (h.isEmpty()) {
            return if (isFirst) "task" else "other"
        }

        val rulesTokens = listOf(
            "safety", "rule", "constraint", "guideline", "warning", "important",
            "do not", "forbidden", "must not", "never ", "boundary", "red line",
            "约束", "规则", "约定", "注意事项", "红线", "禁止", "严禁",
        )
        for (tok in rulesTokens) {
            if (tok in h) return "rules"
        }

        val deliverableTokens = listOf(
            "return", "deliver", "output", "report", "acceptance", "verif",
            "返回", "交付", "验收", "产出", "汇报",
        )
        for (tok in deliverableTokens) {
            if (tok in h) return "deliverable"
        }

        val contextTokens = listOf(
            "background", "context", "ground truth", "current", "existing", "architecture",
            "现状", "背景", "上下文",
        )
        for (tok in contextTokens) {
            if (tok in h) return "context"
        }

        val taskTokens = listOf(
            "task", "goal", "objective", "scope", "mission", "assignment", "requirement",
            "任务", "目标", "范围", "需求", "分工",
        )
        for (tok in taskTokens) {
            if (tok in h) return "task"
        }

        return if (isFirst) "task" else "other"
    }

    private fun extractFollowUpSummary(brief: String): String {
        for (line in brief.split('\n')) {
            val clean = cleanSingleLineRunes(line, MAX_COLLAB_SUMMARY_RUNES)
            if (clean.isNotEmpty()) return clean
        }
        return ""
    }

    private fun extractAssignmentSummary(
        descVal: String,
        titleVal: String,
        displayName: String,
        subTasks: List<CollabSubTask>,
        wl: WorkLogPayload?,
        brief: String,
        sections: List<CollabBriefSection>,
    ): String {
        if (descVal.isNotEmpty() && !isGenericCollabName(descVal)) {
            return cleanSingleLineRunes(descVal, MAX_COLLAB_SUMMARY_RUNES)
        }
        if (subTasks.size > 1) {
            val labels = ArrayList<String>(subTasks.size)
            for (st in subTasks) {
                if (st.name.isNotEmpty()) {
                    labels.add(st.name)
                } else if (st.task.isNotEmpty()) {
                    labels.add(firstSubstantiveSentence(st.task))
                }
            }
            if (labels.size == 2) {
                return cleanSingleLineRunes("${labels[0]}, ${labels[1]}", MAX_COLLAB_SUMMARY_RUNES)
            }
            if (labels.size > 2) {
                return cleanSingleLineRunes(
                    "${labels[0]}, ${labels[1]} +${labels.size - 2}",
                    MAX_COLLAB_SUMMARY_RUNES,
                )
            }
        }
        if (wl != null && wl.summary.trim().isNotEmpty() && !isGenericCollabName(wl.summary)) {
            return cleanSingleLineRunes(wl.summary, MAX_COLLAB_SUMMARY_RUNES)
        }
        if (titleVal.isNotEmpty() &&
            !isGenericCollabName(titleVal) &&
            !cleanCollabDisplayName(titleVal).equals(displayName, ignoreCase = true)
        ) {
            return cleanSingleLineRunes(titleVal, MAX_COLLAB_SUMMARY_RUNES)
        }

        // Prefer first substantive line under an explicit Task/Goal/Objective heading.
        for (sec in sections) {
            if (sec.heading.isNotEmpty() && reTaskHeadingMatch.containsMatchIn(sec.heading.trim())) {
                val s = firstSubstantiveSentence(sec.body)
                if (s.isNotEmpty()) {
                    return cleanSingleLineRunes(s, MAX_COLLAB_SUMMARY_RUNES)
                }
            }
        }

        // Next prefer the first non-rules section.
        for (sec in sections) {
            if (sec.kind == "rules") continue
            val s = firstSubstantiveSentence(sec.body)
            if (s.isNotEmpty()) {
                return cleanSingleLineRunes(s, MAX_COLLAB_SUMMARY_RUNES)
            }
        }

        if (brief.isNotEmpty()) {
            val s = firstSubstantiveSentence(brief)
            if (s.isNotEmpty()) {
                return cleanSingleLineRunes(s, MAX_COLLAB_SUMMARY_RUNES)
            }
        }
        return ""
    }

    private fun firstSubstantiveSentence(text: String): String {
        val paras = extractSubstantiveParagraphs(text)
        if (paras.isEmpty()) return ""
        for (i in paras.indices) {
            val candidate = reGreetingPrefix.replace(paras[i], "").trim()
            if (candidate.isEmpty()) continue
            if (reRoleBoilerplate.containsMatchIn(candidate)) {
                val (_, restRaw) = splitFirstSentence(candidate)
                val rest = restRaw.trim()
                if (rest.isNotEmpty()) {
                    val (sent, _) = splitFirstSentence(rest)
                    return sent.trim()
                }
                // Drop leading role statement ONLY when another substantive paragraph follows.
                if (i + 1 < paras.size) {
                    continue
                }
            }
            val (sent, _) = splitFirstSentence(candidate)
            if (sent.isNotEmpty()) {
                return sent.trim()
            }
        }
        val (sent, _) = splitFirstSentence(paras[0])
        return sent.trim()
    }

    private fun extractSubstantiveParagraphs(text: String): List<String> {
        val lines = text.replace("\r\n", "\n").split('\n')
        val paras = ArrayList<String>()
        val cur = ArrayList<String>()
        var inFence = false

        fun flush() {
            if (cur.isEmpty()) return
            val joined = cleanSingleLineRunes(cur.joinToString(" "), 0)
            cur.clear()
            if (joined.isEmpty() || reGreetingOnly.containsMatchIn(joined)) return
            paras.add(joined)
        }

        for (rawLine in lines) {
            val line = rawLine.trim()
            if (line.startsWith("```") || line.startsWith("~~~")) {
                inFence = !inFence
                flush()
                continue
            }
            if (inFence) continue
            if (line.isEmpty() || line == "---" || line == "***" || line == "___") {
                flush()
                continue
            }
            if (line.startsWith("#")) {
                flush()
                continue
            }
            if (reGreetingOnly.containsMatchIn(line)) {
                flush()
                continue
            }
            val bulletPrefix = when {
                line.startsWith("- ") -> "- "
                line.startsWith("* ") -> "* "
                line.startsWith("• ") -> "• "
                else -> null
            }
            if (bulletPrefix != null) {
                flush()
                var stripped = line.removePrefix(bulletPrefix).trim()
                if (stripped.startsWith("**")) {
                    stripped = stripped.replace("**", "")
                }
                if (stripped.isNotEmpty()) {
                    paras.add(cleanSingleLineRunes(stripped, 0))
                }
                continue
            }
            cur.add(line)
        }
        flush()
        return paras
    }

    private fun splitFirstSentence(s: String): Pair<String, String> {
        val trimmed = s.trim()
        if (trimmed.isEmpty()) return "" to ""
        val cps = trimmed.toCodePoints()
        var inBacktick = false
        for (i in cps.indices) {
            val cp = cps[i]
            if (cp == '`'.code) {
                inBacktick = !inBacktick
                continue
            }
            if (inBacktick) continue
            when (cp) {
                '。'.code, '！'.code, '？'.code -> {
                    return codePointsSlice(cps, 0, i + 1).trim() to codePointsSlice(cps, i + 1, cps.size).trim()
                }
                '.'.code, '!'.code, '?'.code -> {
                    if (i == cps.lastIndex) {
                        return codePointsSlice(cps, 0, i + 1).trim() to ""
                    }
                    val next = cps[i + 1]
                    if (isUnicodeSpace(next)) {
                        // Avoid splitting on numbered list prefix like "1. "
                        if (cp == '.'.code && i in 1..2 && isUnicodeDigit(cps[i - 1])) {
                            continue
                        }
                        return codePointsSlice(cps, 0, i + 1).trim() to codePointsSlice(cps, i + 1, cps.size).trim()
                    }
                }
            }
        }
        return trimmed to ""
    }

    private data class CollabOutputState(
        val conversationId: String,
        val updates: List<CollabUpdate>,
        val handoff: String,
        val matchedCreated: Boolean,
    )

    private fun extractCollabOutputState(
        rawOut: String,
        wl: WorkLogPayload?,
        updatedAt: String,
    ): CollabOutputState {
        var work = rawOut.replace("\r\n", "\n").replace("\r", "\n")
        var conversationId = ""
        var matchedCreated = false

        // 1. Strip "Created the following subagent: { ... }" wrapper and capture conversationId.
        val marker = "created the following subagent:"
        val idx = work.indexOf(marker, ignoreCase = true)
        if (idx >= 0) {
            matchedCreated = true
            val afterMarker = idx + marker.length
            val objStart = work.indexOf('{', startIndex = afterMarker)
            if (objStart >= 0) {
                val objEnd = findBalancedJsonObjectEnd(work, objStart)
                if (objEnd > objStart) {
                    val jsonChunk = work.substring(objStart, objEnd)
                    val meta = parseJsonObjectOrNull(jsonChunk)
                    if (meta != null) {
                        val ci = buildCaseInsensitiveMap(meta)
                        val cid = getCollabString(meta, ci, "conversationId", "conversation_id", "agent_id", "id")
                        if (cid.isNotEmpty()) {
                            conversationId = cid
                        }
                    }
                    work = work.substring(0, idx) + work.substring(objEnd)
                } else {
                    val nl = work.indexOf('\n', startIndex = idx)
                    work = if (nl >= 0) work.substring(0, idx) + work.substring(nl + 1) else work.substring(0, idx)
                }
            } else {
                val nl = work.indexOf('\n', startIndex = idx)
                work = if (nl >= 0) work.substring(0, idx) + work.substring(nl + 1) else work.substring(0, idx)
            }
        }

        // 2. Fallback conversationId scan if not extracted from wrapper above.
        if (conversationId.isEmpty()) {
            reConversationIdKv.find(rawOut)?.let { m ->
                conversationId = m.groupValues[1].trim()
            }
        }

        // 3. Separate progress update lines and async dispatch boilerplate from handoff body.
        val handoffLines = ArrayList<String>()
        val updates = ArrayList<CollabUpdate>()
        val seenUpdates = HashSet<String>()
        for (rawLine in work.split('\n')) {
            val trimLine = rawLine.trim()
            if (trimLine.isEmpty()) {
                if (handoffLines.isNotEmpty()) {
                    handoffLines.add("")
                }
                continue
            }
            if (reAsyncNoticeLine.containsMatchIn(trimLine)) {
                continue
            }
            if (reProgressLine.containsMatchIn(trimLine)) {
                if (seenUpdates.add(trimLine)) {
                    updates.add(CollabUpdate(text = trimLine, at = updatedAt))
                }
                continue
            }
            handoffLines.add(rawLine)
        }

        if (wl != null && ActivitySummaryFallback.isStatusActive(wl.status)) {
            val note = wl.summary.trim()
            if (note.isNotEmpty() && reProgressLine.containsMatchIn(note) && seenUpdates.add(note)) {
                updates.add(CollabUpdate(text = note, at = updatedAt))
            }
        }
        val boundedUpdates = if (updates.size > MAX_COLLAB_UPDATES) updates.takeLast(MAX_COLLAB_UPDATES) else updates

        // 4. Unwrap single-level JSON result envelope in remaining handoff text.
        var handoff = handoffLines.joinToString("\n").trim()
        if (handoff.startsWith("{") && handoff.endsWith("}")) {
            val env = parseJsonObjectOrNull(handoff)
            if (env != null && env.isNotEmpty()) {
                val ci = buildCaseInsensitiveMap(env)
                if (conversationId.isEmpty()) {
                    conversationId = getCollabString(env, ci, "conversationId", "conversation_id")
                }
                val unwrapped = getCollabString(env, ci, "result", "output", "handoff", "response", "summary", "text")
                if (unwrapped.isNotEmpty()) {
                    handoff = unwrapped.trim()
                } else if (isCollabMetaOnlyMap(env)) {
                    handoff = ""
                }
            }
        }

        if (handoff.isNotEmpty()) {
            handoff = formatOutputPreviewRunes(handoff, MAX_COLLAB_HANDOFF_RUNES)
        }
        return CollabOutputState(
            conversationId = conversationId,
            updates = boundedUpdates,
            handoff = handoff,
            matchedCreated = matchedCreated,
        )
    }

    private fun findBalancedJsonObjectEnd(s: String, start: Int): Int {
        var depth = 0
        var inStr = false
        var escaped = false
        for (i in start until s.length) {
            val c = s[i]
            if (inStr) {
                if (escaped) {
                    escaped = false
                    continue
                }
                if (c == '\\') {
                    escaped = true
                    continue
                }
                if (c == '"') {
                    inStr = false
                }
                continue
            }
            when (c) {
                '"' -> inStr = true
                '{' -> depth++
                '}' -> {
                    depth--
                    if (depth == 0) return i + 1
                }
            }
        }
        return -1
    }

    private fun isCollabMetaOnlyMap(m: Map<String, JsonElement>): Boolean {
        if (m.isEmpty()) return false
        for (k in m.keys) {
            if (k.lowercase() !in collabMetaOnlyKeys) return false
        }
        return true
    }

    private fun resolveCollabPhase(
        kind: String,
        normalizedStatus: String,
        tcName: String,
        itemName: String,
        handoff: String,
        conversationId: String,
        matchedCreated: Boolean,
    ): String = when (normalizedStatus) {
        "pending" -> ProtocolConstants.COLLAB_PHASE_PENDING
        "failed" -> ProtocolConstants.COLLAB_PHASE_FAILED
        "running" -> ProtocolConstants.COLLAB_PHASE_WORKING
        "done" -> {
            var baseName = ActivitySummaryFallback.normalizeToolBaseName(tcName)
            if (baseName.isEmpty()) {
                baseName = ActivitySummaryFallback.normalizeToolBaseName(itemName)
            }
            baseName = baseName.removePrefix("run ").trim()
            if (kind == ProtocolConstants.COLLAB_KIND_ASSIGNMENT &&
                handoff.isEmpty() &&
                (baseName == "invoke_subagent" || matchedCreated || conversationId.isNotEmpty())
            ) {
                ProtocolConstants.COLLAB_PHASE_DISPATCHED
            } else {
                ProtocolConstants.COLLAB_PHASE_REPORTED
            }
        }
        else -> ProtocolConstants.COLLAB_PHASE_WORKING
    }

    private fun firstNonZeroTime(a: String, b: String): String =
        when {
            ActivitySummaryFallback.parseNonZeroEpochMillis(a) != null -> a.trim()
            ActivitySummaryFallback.parseNonZeroEpochMillis(b) != null -> b.trim()
            else -> ""
        }

    // --- Pure KMP Unicode rune / code-point helpers ---

    private fun String.toCodePoints(): IntArray {
        val out = IntArray(length)
        var count = 0
        var i = 0
        while (i < length) {
            val c = this[i]
            if (c.isHighSurrogate() && i + 1 < length && this[i + 1].isLowSurrogate()) {
                val hi = c.code - 0xD800
                val lo = this[i + 1].code - 0xDC00
                out[count++] = 0x10000 + (hi shl 10) + lo
                i += 2
            } else {
                out[count++] = c.code
                i++
            }
        }
        return if (count == out.size) out else out.copyOf(count)
    }

    private fun codePointCount(s: String): Int {
        var count = 0
        var i = 0
        while (i < s.length) {
            val c = s[i]
            i += if (c.isHighSurrogate() && i + 1 < s.length && s[i + 1].isLowSurrogate()) 2 else 1
            count++
        }
        return count
    }

    private fun firstCodePoint(s: String): Int {
        if (s.isEmpty()) return 0
        val c = s[0]
        return if (c.isHighSurrogate() && s.length > 1 && s[1].isLowSurrogate()) {
            0x10000 + ((c.code - 0xD800) shl 10) + (s[1].code - 0xDC00)
        } else {
            c.code
        }
    }

    private fun StringBuilder.appendCodePoint(cp: Int) {
        if (cp <= 0xFFFF) {
            append(cp.toChar())
        } else {
            val v = cp - 0x10000
            append((0xD800 + (v ushr 10)).toChar())
            append((0xDC00 + (v and 0x3FF)).toChar())
        }
    }

    private fun codePointToString(cp: Int): String = buildString(2) { appendCodePoint(cp) }

    private fun codePointsSlice(cps: IntArray, start: Int, endExclusive: Int): String {
        if (start >= endExclusive) return ""
        val sb = StringBuilder(endExclusive - start)
        for (i in start until endExclusive) {
            sb.appendCodePoint(cps[i])
        }
        return sb.toString()
    }

    private fun hasHanRune(s: String): Boolean {
        for (cp in s.toCodePoints()) {
            if (isHanCodePoint(cp)) return true
        }
        return false
    }

    private fun isHanCodePoint(cp: Int): Boolean =
        (cp in 0x4E00..0x9FFF) ||
            (cp in 0x3400..0x4DBF) ||
            (cp in 0xF900..0xFA6D) ||
            (cp in 0xFA70..0xFAD9) ||
            (cp in 0x2E80..0x2E99) ||
            (cp in 0x2E9B..0x2EF3) ||
            (cp in 0x2F00..0x2FD5) ||
            cp == 0x3005 ||
            cp == 0x3007 ||
            (cp in 0x3021..0x3029) ||
            (cp in 0x3038..0x303B) ||
            (cp in 0x20000..0x2A6DF) ||
            (cp in 0x2A700..0x2B739) ||
            (cp in 0x2B740..0x2B81D) ||
            (cp in 0x2B820..0x2CEA1) ||
            (cp in 0x2CEB0..0x2EBE0) ||
            (cp in 0x2EBF0..0x2EE5D) ||
            (cp in 0x2F800..0x2FA1D) ||
            (cp in 0x30000..0x3134A) ||
            (cp in 0x31350..0x323AF)

    private fun isUnicodeLetterOrDigit(cp: Int): Boolean =
        if (cp <= 0xFFFF) {
            val ch = cp.toChar()
            ch.isLetter() || ch.isDigit()
        } else {
            isHanCodePoint(cp)
        }

    private fun isUnicodeDigit(cp: Int): Boolean =
        cp <= 0xFFFF && cp.toChar().isDigit()

    private fun isUnicodeSpace(cp: Int): Boolean {
        if (cp > 0xFFFF) return false
        val ch = cp.toChar()
        return ch.isWhitespace() || ch == '\u00A0' || ch == '\u2007' || ch == '\u202F' || ch == '\u0085'
    }

    private fun splitAlphaNumTokens(s: String): List<String> {
        val out = ArrayList<String>()
        val cur = StringBuilder()
        fun flush() {
            if (cur.isNotEmpty()) {
                out.add(cur.toString())
                cur.setLength(0)
            }
        }
        for (cp in s.toCodePoints()) {
            if (isUnicodeLetterOrDigit(cp)) {
                cur.appendCodePoint(cp)
            } else {
                flush()
            }
        }
        flush()
        return out
    }

    private fun isAllUpperAscii(s: String): Boolean {
        if (s.isEmpty()) return false
        for (ch in s) {
            if (ch !in 'A'..'Z') return false
        }
        return true
    }

    private fun cleanSingleLineRunes(raw: String, maxRunes: Int): String {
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
        if (maxRunes > 0 && codePointCount(out) > maxRunes) {
            val cps = out.toCodePoints()
            return codePointsSlice(cps, 0, maxRunes - 1).trim() + "…"
        }
        return out
    }

    private fun truncateCollabRunes(s: String, maxRunes: Int): String {
        if (maxRunes <= 0 || s.isEmpty()) return ""
        if (codePointCount(s) <= maxRunes) return s
        val cps = s.toCodePoints()
        if (maxRunes == 1) {
            return codePointsSlice(cps, 0, 1)
        }
        return codePointsSlice(cps, 0, maxRunes - 1).trimEnd(' ', '\t', '\r', '\n') + "…"
    }

    private fun formatOutputPreviewRunes(raw: String, maxRunes: Int): String {
        val trimmed = raw.trimEnd('\r', '\n')
        if (trimmed.isEmpty() || maxRunes <= 0) return trimmed
        if (codePointCount(trimmed) <= maxRunes) return trimmed
        val cps = trimmed.toCodePoints()
        return codePointsSlice(cps, 0, maxRunes).trimEnd(' ', '\t', '\r', '\n') + "…"
    }
}
