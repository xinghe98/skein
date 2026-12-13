package io.github.xinghe98.skein.protocol

import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.screens.formatFixedDecimal
import kotlin.math.floor

/**
 * Semantic context window occupancy pressure levels mirroring Go
 * `client.ContextUsageLevel` (`internal/client/context_usage.go`).
 */
enum class ContextUsageLevel(val wireValue: String) {
    NORMAL("normal"),       // < 70%
    WARNING("warning"),     // 70% .. < 90%
    CRITICAL("critical");   // >= 90%

    companion object {
        fun fromWireValue(raw: String?): ContextUsageLevel =
            when (raw?.trim()?.lowercase()) {
                WARNING.wireValue -> WARNING
                CRITICAL.wireValue -> CRITICAL
                else -> NORMAL
            }
    }
}

private const val CONTEXT_WARNING_RATIO = 0.70
private const val CONTEXT_CRITICAL_RATIO = 0.90
private const val GO_ZERO_TIMESTAMP_PREFIX = "0001-01-01"

private data class BuiltinContextWindowRule(
    val prefix: String,
    val contextWindow: Long,
)

/**
 * Built-in offline maximum context windows (in tokens), mirrored 1:1 from Go
 * `pkg/protocol/pricing.go` (`builtinModelPricing`).
 */
private val BuiltinModelContextWindows: List<BuiltinContextWindowRule> = listOf(
    // Anthropic Claude 5 / 4 / 3.x family
    BuiltinContextWindowRule("claude-fable-5-2", 1_000_000L),
    BuiltinContextWindowRule("claude-fable-5-1", 1_000_000L),
    BuiltinContextWindowRule("claude-mythos-5-2", 1_000_000L),
    BuiltinContextWindowRule("claude-mythos-5-1", 1_000_000L),
    BuiltinContextWindowRule("claude-mythos-5", 1_000_000L),
    BuiltinContextWindowRule("claude-opus-5-5", 1_000_000L),
    BuiltinContextWindowRule("claude-opus-5", 1_000_000L),
    BuiltinContextWindowRule("claude-sonnet-5-5", 1_000_000L),
    BuiltinContextWindowRule("claude-sonnet-5", 1_000_000L),
    BuiltinContextWindowRule("claude-opus-4-8", 1_000_000L),
    BuiltinContextWindowRule("claude-opus-4-7", 1_000_000L),
    BuiltinContextWindowRule("claude-opus-4-6", 200_000L),
    BuiltinContextWindowRule("claude-opus-4-5", 200_000L),
    BuiltinContextWindowRule("claude-opus-4-1", 200_000L),
    BuiltinContextWindowRule("claude-opus-4", 200_000L),
    BuiltinContextWindowRule("claude-sonnet-4-6", 200_000L),
    BuiltinContextWindowRule("claude-sonnet-4-5", 200_000L),
    BuiltinContextWindowRule("claude-sonnet-4", 200_000L),
    BuiltinContextWindowRule("claude-haiku-4-5", 200_000L),
    BuiltinContextWindowRule("claude-3-7-sonnet", 200_000L),
    BuiltinContextWindowRule("claude-3-5-sonnet", 200_000L),
    BuiltinContextWindowRule("claude-3-5-haiku", 200_000L),
    BuiltinContextWindowRule("claude-3-opus", 200_000L),

    // OpenAI GPT-6 / GPT-5 / Codex / GPT-4 / o-series
    BuiltinContextWindowRule("gpt-6.3-astra", 1_000_000L),
    BuiltinContextWindowRule("gpt-6.2-astra", 1_000_000L),
    BuiltinContextWindowRule("gpt-6.2-sol", 1_000_000L),
    BuiltinContextWindowRule("gpt-6.1-terra", 1_000_000L),
    BuiltinContextWindowRule("gpt-6-astra", 1_000_000L),
    BuiltinContextWindowRule("gpt-5.6-cyber", 1_000_000L),
    BuiltinContextWindowRule("gpt-5.6-terra", 1_000_000L),
    BuiltinContextWindowRule("gpt-5.6-luna", 1_000_000L),
    BuiltinContextWindowRule("gpt-5.5", 1_000_000L),
    BuiltinContextWindowRule("gpt-5.4-pro", 1_050_000L),
    BuiltinContextWindowRule("gpt-5.4-nano", 400_000L),
    BuiltinContextWindowRule("gpt-5.4-mini", 400_000L),
    BuiltinContextWindowRule("gpt-5.4", 1_050_000L),
    BuiltinContextWindowRule("gpt-5.3-codex", 400_000L),
    BuiltinContextWindowRule("gpt-5.2-codex", 400_000L),
    BuiltinContextWindowRule("gpt-5.2-pro", 400_000L),
    BuiltinContextWindowRule("gpt-5.2", 400_000L),
    BuiltinContextWindowRule("gpt-5.1-codex-mini", 400_000L),
    BuiltinContextWindowRule("gpt-5.1-codex", 400_000L),
    BuiltinContextWindowRule("gpt-5.1", 400_000L),
    BuiltinContextWindowRule("gpt-5-codex", 400_000L),
    BuiltinContextWindowRule("gpt-5-nano", 400_000L),
    BuiltinContextWindowRule("gpt-5-mini", 400_000L),
    BuiltinContextWindowRule("gpt-5", 400_000L),
    BuiltinContextWindowRule("gpt-4.1-nano", 1_047_576L),
    BuiltinContextWindowRule("gpt-4.1-mini", 1_047_576L),
    BuiltinContextWindowRule("gpt-4.1", 1_047_576L),
    BuiltinContextWindowRule("gpt-4o-mini", 128_000L),
    BuiltinContextWindowRule("gpt-4o", 128_000L),
    BuiltinContextWindowRule("codex-mini", 200_000L),
    BuiltinContextWindowRule("o4-mini", 200_000L),
    BuiltinContextWindowRule("o3-mini", 200_000L),
    BuiltinContextWindowRule("o3-pro", 200_000L),
    BuiltinContextWindowRule("o3", 200_000L),
    BuiltinContextWindowRule("o1-mini", 128_000L),
    BuiltinContextWindowRule("o1", 200_000L),

    // Google Gemini family
    BuiltinContextWindowRule("gemini-4-carbon", 1_000_000L),
    BuiltinContextWindowRule("gemini-4-neon", 1_000_000L),
    BuiltinContextWindowRule("gemini-4-hydrogen", 1_000_000L),
    BuiltinContextWindowRule("gemini-3.6-flash", 1_000_000L),
    BuiltinContextWindowRule("gemini-3.1-pro", 1_048_576L),
    BuiltinContextWindowRule("gemini-3-pro", 1_048_576L),
    BuiltinContextWindowRule("gemini-3-flash", 1_048_576L),
    BuiltinContextWindowRule("gemini-2.5-pro", 1_048_576L),
    BuiltinContextWindowRule("gemini-2.5-flash-lite", 1_048_576L),
    BuiltinContextWindowRule("gemini-2.5-flash", 1_048_576L),
    BuiltinContextWindowRule("gemini-2.0-flash", 1_048_576L),

    // DeepSeek
    BuiltinContextWindowRule("deepseek-v4-pro", 256_000L),
    BuiltinContextWindowRule("deepseek-v4-flash", 256_000L),
    BuiltinContextWindowRule("deepseek-flash", 128_000L),
    BuiltinContextWindowRule("deepseek-reasoner", 128_000L),
    BuiltinContextWindowRule("deepseek-r1", 128_000L),
    BuiltinContextWindowRule("deepseek-chat", 128_000L),
    BuiltinContextWindowRule("deepseek-v3", 128_000L),

    // xAI Grok
    BuiltinContextWindowRule("grok-4.20", 2_000_000L),
    BuiltinContextWindowRule("grok-code-fast", 256_000L),
    BuiltinContextWindowRule("grok-4-fast", 2_000_000L),
    BuiltinContextWindowRule("grok-4", 256_000L),
    BuiltinContextWindowRule("grok-3-mini", 131_072L),
    BuiltinContextWindowRule("grok-3", 131_072L),

    // Qwen / Moonshot / Zhipu / MiniMax / Mistral
    BuiltinContextWindowRule("qwen4-max", 262_144L),
    BuiltinContextWindowRule("qwen3.6-plus", 1_000_000L),
    BuiltinContextWindowRule("qwen3-coder", 262_144L),
    BuiltinContextWindowRule("qwen-max", 131_072L),
    BuiltinContextWindowRule("kimi-k3.1-pro", 262_144L),
    BuiltinContextWindowRule("kimi-k3", 262_144L),
    BuiltinContextWindowRule("kimi-k2.7-code", 262_144L),
    BuiltinContextWindowRule("kimi-k2", 262_144L),
    BuiltinContextWindowRule("glm-5.4", 200_000L),
    BuiltinContextWindowRule("glm-5.3", 200_000L),
    BuiltinContextWindowRule("glm-4.7", 200_000L),
    BuiltinContextWindowRule("glm-4.5", 131_072L),
    BuiltinContextWindowRule("minimax-m4", 204_800L),
    BuiltinContextWindowRule("minimax-m2.7", 204_800L),
    BuiltinContextWindowRule("minimax-m2.5", 204_800L),
    BuiltinContextWindowRule("minimax-m2", 204_800L),
    BuiltinContextWindowRule("devstral", 256_000L),
    BuiltinContextWindowRule("mistral-large", 128_000L),
)

/**
 * Pure Kotlin Multiplatform parity mirror of Layer 1 Go `internal/client/context_usage.go`
 * and `pkg/protocol/pricing.go` (`LookupModelContextWindow`).
 *
 * Zero `java.*` or Android platform imports so both Android JVM and iOS Kotlin/Native
 * compile identically.
 */
object ContextWindowFallback {

    /**
     * Maps a 0..1 context usage ratio into OMP-style semantic pressure levels
     * (`normal < 70%`, `warning 70%..<90%`, `critical >= 90%`).
     */
    fun contextUsageLevelForRatio(ratio: Double): ContextUsageLevel {
        if (ratio.isNaN() || ratio.isInfinite() || ratio < CONTEXT_WARNING_RATIO) {
            return ContextUsageLevel.NORMAL
        }
        if (ratio < CONTEXT_CRITICAL_RATIO) {
            return ContextUsageLevel.WARNING
        }
        return ContextUsageLevel.CRITICAL
    }

    /**
     * Constructs a normalized [ContextWindowUsage] from raw numerator/denominator counts.
     * Returns `null` when [maxTokens] <= 0. Mirrors Go `BuildContextWindowUsage`.
     */
    fun buildContextWindowUsage(
        usedTokens: Long,
        maxTokens: Long,
        modelId: String = "",
        isEstimated: Boolean = false,
        isLive: Boolean = false,
    ): ContextWindowUsage? {
        if (maxTokens <= 0L) return null
        val safeUsed = usedTokens.coerceAtLeast(0L)
        val rawRatio = safeUsed.toDouble() / maxTokens.toDouble()
        val clampedRatio = rawRatio.coerceIn(0.0, 1.0)
        val rawPct = floor(rawRatio * 1000.0 + 0.5) / 10.0
        val safePct = if (rawPct < 0.0 || rawPct.isNaN() || rawPct.isInfinite()) 0.0 else rawPct
        return ContextWindowUsage(
            usedTokens = safeUsed,
            maxTokens = maxTokens,
            ratio = clampedRatio,
            percent = safePct,
            level = contextUsageLevelForRatio(rawRatio).wireValue,
            modelId = modelId.trim(),
            isEstimated = isEstimated,
            isLive = isLive,
        )
    }

    /**
     * Resolves the built-in offline maximum context window (in tokens) for [modelId],
     * mirroring Go `protocol.LookupModelContextWindow` 1:1. Returns `0L` when unknown.
     */
    fun lookupModelContextWindow(modelId: String): Long {
        val slug = normalizeModelForPricing(modelId)
        if (slug.isEmpty()) return 0L

        var bestLen = -1
        var best = 0L
        for (candidate in pricingSlugVariants(slug)) {
            for (rule in BuiltinModelContextWindows) {
                if (rule.contextWindow > 0L &&
                    matchesModelPrefix(candidate, rule.prefix) &&
                    rule.prefix.length > bestLen
                ) {
                    bestLen = rule.prefix.length
                    best = rule.contextWindow
                }
            }
        }
        return best
    }

    /**
     * Resolves the denominator (maximum context window in tokens) for the currently
     * selected model. When the user switches models after a previous turn, the newly
     * selected model's catalog/built-in limit takes precedence over [usageWindow].
     * Mirrors Go `client.ResolveModelContextWindow` 1:1.
     */
    fun resolveModelContextWindow(
        harness: String,
        activeModelId: String,
        harnesses: List<HarnessInfo> = emptyList(),
        usageWindow: Long = 0L,
        usageModelId: String = "",
    ): Long {
        val active = activeModelId.trim()
        val prevModel = usageModelId.trim()
        val modelSwitched = active.isNotEmpty() && prevModel.isNotEmpty() && !sameModelIdentity(active, prevModel)

        if (!modelSwitched && usageWindow > 0L) {
            return usageWindow
        }

        val targetModel = active.ifEmpty { prevModel }
        if (targetModel.isNotEmpty()) {
            val catalogWindow = lookupHarnessCatalogContextWindow(harness, targetModel, harnesses)
            if (catalogWindow > 0L) return catalogWindow
            val builtinWindow = lookupModelContextWindow(targetModel)
            if (builtinWindow > 0L) return builtinWindow
        }
        if (active.isEmpty()) {
            val defaultWindow = lookupDefaultHarnessContextWindow(harness, harnesses)
            if (defaultWindow > 0L) return defaultWindow
        }
        if (usageWindow > 0L) {
            return usageWindow
        }
        return 0L
    }

    /**
     * Derives a session's current context window occupancy relative to the active
     * model's maximum context limit, mirroring Go `client.ComputeSessionContextUsage` 1:1.
     */
    fun computeSessionContextUsage(
        harness: String,
        modelId: String,
        harnesses: List<HarnessInfo>,
        timeline: SessionTimeline?,
        isRunning: Boolean,
    ): ContextWindowUsage? {
        val activeModel = modelId.trim()

        var latestCompleted: TurnSummary? = null
        var activeTurn: TurnSummary? = null
        var activeTurnId = ""
        if (timeline != null && timeline.turns.isNotEmpty()) {
            val selected = selectContextTurns(timeline)
            latestCompleted = selected.latestCompleted
            activeTurn = selected.activeTurn
            activeTurnId = selected.activeTurnId
        }

        var baseUsed = 0L
        var usageWindow = 0L
        var usageModel = ""
        var hasExact = false
        if (latestCompleted != null) {
            usageModel = latestCompleted.model.trim()
            val u = latestCompleted.usage
            if (u != null) {
                if (u.contextWindow > 0L) {
                    usageWindow = u.contextWindow
                }
                if (u.contextTokens > 0L) {
                    baseUsed = u.contextTokens
                    hasExact = true
                } else {
                    val eff = TurnMetricsFallback.effectiveTotalTokens(harness, u)
                    if (eff > 0L) {
                        baseUsed = eff
                        hasExact = true
                    }
                }
            }
        }

        val effectiveModel = activeModel
            .ifEmpty { usageModel }
            .ifEmpty { defaultModelIdForHarness(harness, harnesses) }

        val maxTokens = resolveModelContextWindow(
            harness = harness,
            activeModelId = activeModel,
            harnesses = harnesses,
            usageWindow = usageWindow,
            usageModelId = usageModel,
        )
        if (maxTokens <= 0L) return null

        var used = baseUsed
        var isEstimated = false
        var isLive = false

        if (isRunning && activeTurn != null) {
            var liveDelta = when {
                activeTurn.estimatedOutputTokens > 0L -> activeTurn.estimatedOutputTokens
                activeTurn.streamedTokenUnits > 0L -> TurnMetricsFallback.tokenUnitsToCount(activeTurn.streamedTokenUnits)
                else -> 0L
            }
            if (baseUsed == 0L) {
                liveDelta += estimateTurnPromptTokens(timeline, activeTurnId)
            }
            if (liveDelta > 0L) {
                used += liveDelta
                isLive = true
                if (!hasExact) {
                    isEstimated = true
                }
            }
        } else if (!hasExact && timeline != null && timeline.messages.isNotEmpty()) {
            val est = estimateTranscriptTokens(timeline)
            if (est > 0L) {
                used = est
                isEstimated = true
            }
        }

        return buildContextWindowUsage(
            usedTokens = used,
            maxTokens = maxTokens,
            modelId = effectiveModel,
            isEstimated = isEstimated,
            isLive = isLive,
        )
    }

    /**
     * Formats a context percentage concisely (e.g. `"0%"`, `"4.2%"`, `"24%"`, `"95%"`),
     * matching Go `FormatContextUsagePercent` 1:1.
     */
    fun formatContextUsagePercent(percent: Double): String {
        if (percent.isNaN() || percent.isInfinite() || percent <= 0.0) {
            return "0%"
        }
        if (percent < 9.95) {
            return "${trimCompactDecimal(formatFixedDecimal(percent, 1))}%"
        }
        return "${formatFixedDecimal(percent, 0)}%"
    }

    /**
     * Formats the concise percentage-only readout rendered beside the composer
     * top-edge context bar (e.g. `"0%"`, `"4.2%"`, `"24%"`, `"~62%"`, `"95%"`).
     * Full token counts remain available in the expandable detail strip.
     * Mirrors Go `FormatContextUsagePercentReadout` 1:1.
     */
    fun formatContextUsagePercentReadout(usage: ContextWindowUsage?): String {
        if (usage == null || !usage.isValid) return ""
        val prefix = if (usage.isEstimated && usage.usedTokens > 0L) "~" else ""
        return "$prefix${formatContextUsagePercent(usage.percent)}"
    }

    /**
     * Formats the OMP-style compact context usage readout using locale-appropriate
     * token units (`万`/`亿` for `zh*`, `K`/`M`/`B` for `en*`):
     * e.g. `"24% · 4.82万/20万"` (`zh-CN`), `"24% · 48.2K/200K"` (`en-US`).
     * Mirrors Go `FormatContextUsageCompact` 1:1.
     */
    fun formatContextUsageCompact(usage: ContextWindowUsage?, localeTag: String): String {
        if (usage == null || !usage.isValid) return ""
        val prefix = if (usage.isEstimated && usage.usedTokens > 0L) "~" else ""
        val pct = formatContextUsagePercent(usage.percent)
        val usedStr = formatCompactTokens(usage.usedTokens, localeTag)
        val maxStr = formatCompactTokens(usage.maxTokens, localeTag)
        return "$prefix$pct · $prefix$usedStr/$maxStr"
    }

    private data class SelectedContextTurns(
        val latestCompleted: TurnSummary?,
        val activeTurn: TurnSummary?,
        val activeTurnId: String,
    )

    private fun selectContextTurns(tl: SessionTimeline): SelectedContextTurns {
        val turnOrderSeq = HashMap<String, Long>(tl.turns.size)
        for (msg in tl.messages) {
            val tid = msg.turnId.trim()
            if (tid.isEmpty()) continue
            val prev = turnOrderSeq[tid] ?: 0L
            if (msg.seq > prev) {
                turnOrderSeq[tid] = msg.seq
            }
        }

        val keys = tl.turns.keys.sorted()

        var bestDoneScore = 0L
        var bestDoneIdx = -1
        var bestDoneLastTokenMs = 0L
        var bestActiveScore = 0L
        var bestActiveIdx = -1
        var bestActiveStartedMs = 0L

        keys.forEachIndexed { idx, tid ->
            val ts = tl.turns.getValue(tid)
            val score = if (ts.completedSeq > 0L) ts.completedSeq else (turnOrderSeq[tid] ?: 0L)
            if (ts.completed) {
                if (ts.usage != null) {
                    val lastMs = parseNonZeroEpochMillis(ts.lastTokenAt)
                    if (bestDoneIdx < 0 ||
                        score > bestDoneScore ||
                        (score == bestDoneScore && lastMs > bestDoneLastTokenMs)
                    ) {
                        bestDoneIdx = idx
                        bestDoneScore = score
                        bestDoneLastTokenMs = lastMs
                    }
                }
            } else {
                val startedMs = parseNonZeroEpochMillis(ts.startedAt)
                if (bestActiveIdx < 0 ||
                    score > bestActiveScore ||
                    (score == bestActiveScore && startedMs > bestActiveStartedMs)
                ) {
                    bestActiveIdx = idx
                    bestActiveScore = score
                    bestActiveStartedMs = startedMs
                }
            }
        }

        val latestCompleted = if (bestDoneIdx >= 0) tl.turns[keys[bestDoneIdx]] else null
        val activeTurn = if (bestActiveIdx >= 0) tl.turns[keys[bestActiveIdx]] else null
        val activeTurnId = if (bestActiveIdx >= 0) keys[bestActiveIdx] else ""
        return SelectedContextTurns(
            latestCompleted = latestCompleted,
            activeTurn = activeTurn,
            activeTurnId = activeTurnId,
        )
    }

    private fun lookupHarnessCatalogContextWindow(
        harness: String,
        modelId: String,
        harnesses: List<HarnessInfo>,
    ): Long {
        if (harnesses.isEmpty() || modelId.trim().isEmpty()) return 0L
        val trimmedHarness = harness.trim()
        // Prefer matching harness first.
        for (h in harnesses) {
            if (trimmedHarness.isNotEmpty() && !h.kind.trim().equals(trimmedHarness, ignoreCase = true)) {
                continue
            }
            for (m in h.models) {
                if (m.contextWindow > 0L && sameModelIdentity(m.id, modelId)) {
                    return m.contextWindow
                }
            }
        }
        // Fallback across other harnesses if a session switched harnesses or model IDs overlap.
        for (h in harnesses) {
            for (m in h.models) {
                if (m.contextWindow > 0L && sameModelIdentity(m.id, modelId)) {
                    return m.contextWindow
                }
            }
        }
        return 0L
    }

    private fun defaultModelIdForHarness(harness: String, harnesses: List<HarnessInfo>): String {
        val trimmedHarness = harness.trim()
        for (h in harnesses) {
            if (!h.kind.trim().equals(trimmedHarness, ignoreCase = true) || h.models.isEmpty()) {
                continue
            }
            for (m in h.models) {
                if (m.default && m.id.trim().isNotEmpty()) {
                    return m.id.trim()
                }
            }
            return h.models.first().id.trim()
        }
        return ""
    }

    private fun lookupDefaultHarnessContextWindow(harness: String, harnesses: List<HarnessInfo>): Long {
        val trimmedHarness = harness.trim()
        for (h in harnesses) {
            if (!h.kind.trim().equals(trimmedHarness, ignoreCase = true) || h.models.isEmpty()) {
                continue
            }
            for (m in h.models) {
                if (m.default) {
                    return if (m.contextWindow > 0L) m.contextWindow else lookupModelContextWindow(m.id)
                }
            }
            val first = h.models.first()
            return if (first.contextWindow > 0L) first.contextWindow else lookupModelContextWindow(first.id)
        }
        return 0L
    }

    private fun sameModelIdentity(a: String, b: String): Boolean {
        val na = normalizeContextModelKey(a)
        val nb = normalizeContextModelKey(b)
        if (na.isEmpty() || nb.isEmpty()) return false
        if (na == nb) return true
        return baseModelSlug(na) == baseModelSlug(nb)
    }

    private fun normalizeContextModelKey(raw: String): String {
        var s = raw.trim().lowercase()
        val tagIdx = s.indexOfAny(charArrayOf(':', '@'))
        if (tagIdx > 0) {
            s = s.substring(0, tagIdx)
        }
        return s.trim()
    }

    private fun baseModelSlug(norm: String): String {
        var s = norm
        val slashIdx = s.lastIndexOf('/')
        if (slashIdx >= 0 && slashIdx + 1 < s.length) {
            s = s.substring(slashIdx + 1)
        }
        if (s.startsWith("claude-")) {
            s = s.replace('.', '-')
        }
        return s
    }

    private fun normalizeModelForPricing(raw: String): String {
        var s = raw.trim().lowercase()
        if (s.isEmpty()) return ""
        if (s.endsWith(":free")) {
            s = s.removeSuffix(":free")
        }
        val tagIdx = s.indexOfAny(charArrayOf(':', '@'))
        if (tagIdx > 0) {
            s = s.substring(0, tagIdx)
        }
        val slashIdx = s.lastIndexOf('/')
        if (slashIdx >= 0 && slashIdx + 1 < s.length) {
            s = s.substring(slashIdx + 1)
        }
        s = s.trim()
        if (s.startsWith("claude-")) {
            s = s.replace('.', '-')
        }
        return s
    }

    private fun pricingSlugVariants(slug: String): List<String> {
        val out = ArrayList<String>(4)
        out.add(slug)
        fun add(candidate: String) {
            if (candidate.isEmpty() || candidate == slug) return
            if (candidate !in out) {
                out.add(candidate)
            }
        }
        add(dropDottedNumericMinors(slug))
        add(swapVersionDotAndDash(slug, '.', '-'))
        add(swapVersionDotAndDash(slug, '-', '.'))
        return out
    }

    private fun dropDottedNumericMinors(slug: String): String {
        val sb = StringBuilder(slug.length)
        var i = 0
        while (i < slug.length) {
            if (slug[i] == '.' && i + 1 < slug.length && isAsciiDigit(slug[i + 1])) {
                i++
                while (i < slug.length && isAsciiDigit(slug[i])) {
                    i++
                }
                continue
            }
            sb.append(slug[i])
            i++
        }
        return sb.toString()
    }

    private fun swapVersionDotAndDash(s: String, from: Char, to: Char): String {
        if (s.length < 3) return s
        val sb = StringBuilder(s.length)
        var changed = false
        for (i in s.indices) {
            if (s[i] == from && i > 0 && i + 1 < s.length && isAsciiDigit(s[i - 1]) && isAsciiDigit(s[i + 1])) {
                sb.append(to)
                changed = true
            } else {
                sb.append(s[i])
            }
        }
        return if (changed) sb.toString() else s
    }

    private fun isAsciiDigit(c: Char): Boolean = c in '0'..'9'

    private fun matchesModelPrefix(slug: String, prefix: String): Boolean {
        if (!slug.startsWith(prefix)) return false
        if (slug.length == prefix.length) return true
        val next = slug[prefix.length]
        return next == '-' || next == '_' || next == '.' || next == ' '
    }

    private fun estimateTurnPromptTokens(tl: SessionTimeline?, turnId: String): Long {
        if (tl == null || turnId.isEmpty()) return 0L
        var units = 0L
        for (m in tl.messages) {
            if (m.turnId == turnId && m.role == ProtocolConstants.ROLE_USER && m.content.isNotEmpty()) {
                units += TurnMetricsFallback.estimateTokenUnits(m.content)
            }
        }
        return TurnMetricsFallback.tokenUnitsToCount(units)
    }

    private fun estimateTranscriptTokens(tl: SessionTimeline): Long {
        var units = 0L
        for (m in tl.messages) {
            if (m.content.isNotEmpty()) {
                units += TurnMetricsFallback.estimateTokenUnits(m.content)
            }
        }
        for (tb in tl.thoughts) {
            if (tb.content.isNotEmpty()) {
                units += TurnMetricsFallback.estimateTokenUnits(tb.content)
            }
        }
        return TurnMetricsFallback.tokenUnitsToCount(units)
    }

    private fun parseNonZeroEpochMillis(raw: String): Long {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.startsWith(GO_ZERO_TIMESTAMP_PREFIX)) {
            return 0L
        }
        return IsoTimeParser.parseEpochMillis(trimmed) ?: 0L
    }

    private fun trimCompactDecimal(s: String): String {
        if (!s.contains('.')) return s
        return s.trimEnd('0').trimEnd('.')
    }
}
