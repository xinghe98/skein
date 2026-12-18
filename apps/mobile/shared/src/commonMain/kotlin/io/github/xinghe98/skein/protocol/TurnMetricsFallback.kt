package io.github.xinghe98.skein.protocol

import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.screens.formatFixedDecimal
import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.ln1p
import kotlin.math.max

/**
 * Semantic throughput tier mirroring Go `client.ThroughputTier`
 * (`internal/client/turn_metrics.go`).
 */
enum class ThroughputTier {
    NONE,
    SLOW,
    STEADY,
    FAST,
}

/**
 * Non-overlapping token buckets derived from a [TokenUsage] using harness-specific
 * accounting rules (`pkg/protocol/usage.go:EffectiveTokenComponents`).
 */
data class EffectiveTokenBreakdown(
    val uncachedInput: Long,
    val cachedRead: Long,
    val cacheWrite: Long,
    val output: Long,
    val reasoning: Long,
) {
    val total: Long
        get() = uncachedInput + cachedRead + cacheWrite + output + reasoning
}

private const val TURN_ACTIVE_STREAM_MIN_MS = 200L
private const val TURN_MAX_PLAUSIBLE_BATCH_TPS = 1500.0
private const val GO_ZERO_TIMESTAMP_PREFIX = "0001-01-01"

/**
 * Pure Kotlin Multiplatform parity mirror of Layer 1 Go `internal/client/turn_metrics.go`
 * and `pkg/protocol/usage.go` (`EffectiveTokenComponents` / `EffectiveTotalTokens`).
 *
 * Zero `java.*` or Android platform imports so both Android JVM and iOS Kotlin/Native
 * compile identically.
 */
object TurnMetricsFallback {

    /**
     * Computes additive weighted token units (100 units = 1 token) using the exact
     * CJK-aware lightweight heuristic from Go `EstimateTokenUnits`.
     * Handles UTF-16 surrogate pairs so astral code points (`0x20000..0x2FA1F`, emoji)
     * match Go's `range` over UTF-8 runes 1:1.
     */
    fun estimateTokenUnits(text: String): Long {
        if (text.isEmpty()) return 0L
        var units = 0L
        var i = 0
        val len = text.length
        while (i < len) {
            val c1 = text[i]
            val cp: Int
            if (c1.isHighSurrogate() && i + 1 < len && text[i + 1].isLowSurrogate()) {
                val c2 = text[i + 1]
                cp = 0x10000 + (((c1.code - 0xD800) shl 10) or (c2.code - 0xDC00))
                i += 2
            } else {
                cp = c1.code
                i += 1
            }
            units += when {
                isCjkOrFullwidthCodePoint(cp) -> 67L
                cp <= 0x7F && !((cp in 'a'.code..'z'.code) || (cp in 'A'.code..'Z'.code)) -> 30L
                else -> 25L
            }
        }
        return units
    }

    private fun isCjkOrFullwidthCodePoint(cp: Int): Boolean =
        cp in 0x2E80..0x9FFF ||
            cp in 0xAC00..0xD7AF ||
            cp in 0xF900..0xFAFF ||
            cp in 0xFF00..0xFFEF ||
            cp in 0x20000..0x2FA1F

    /**
     * Converts weighted token units (100 units = 1 token) into a rounded non-negative
     * token count (minimum 1 whenever [units] > 0), matching Go `TokenUnitsToCount`.
     */
    fun tokenUnitsToCount(units: Long): Long {
        if (units <= 0L) return 0L
        val n = (units + 50L) / 100L
        return if (n < 1L) 1L else n
    }

    /**
     * Returns a CJK-aware approximate token count for [text], matching Go `EstimateTextTokens`.
     */
    fun estimateTextTokens(text: String): Long =
        tokenUnitsToCount(estimateTokenUnits(text))

    /**
     * Splits [usage] into non-overlapping buckets honoring harness accounting rules
     * (`pkg/protocol/usage.go:EffectiveTokenComponents`):
     * - Codex (OpenAI Responses API): `inputTokens` already includes `cachedTokens`;
     *   `outputTokens` already includes `reasoningTokens` (so `reasoning` bucket is `0`).
     * - OMP / OpenCode / Antigravity / Droid: all 5 buckets are distinct.
     */
    fun effectiveTokenComponents(harness: String, usage: TokenUsage): EffectiveTokenBreakdown {
        val inTok = max(0L, usage.inputTokens)
        val outTok = max(0L, usage.outputTokens)
        val reasonTok = max(0L, usage.reasoningTokens)
        val cacheRead = max(0L, usage.cachedTokens)
        val cWrite = max(0L, usage.cacheWriteTokens)

        if (harness.trim().equals(ProtocolConstants.HARNESS_CODEX, ignoreCase = true)) {
            val uncached = max(0L, inTok - cacheRead)
            return EffectiveTokenBreakdown(
                uncachedInput = uncached,
                cachedRead = cacheRead,
                cacheWrite = cWrite,
                output = outTok,
                reasoning = 0L,
            )
        }
        return EffectiveTokenBreakdown(
            uncachedInput = inTok,
            cachedRead = cacheRead,
            cacheWrite = cWrite,
            output = outTok,
            reasoning = reasonTok,
        )
    }

    /**
     * Computes total non-overlapping tokens for a turn across harnesses,
     * matching Go `protocol.EffectiveTotalTokens`.
     */
    fun effectiveTotalTokens(harness: String, usage: TokenUsage): Long =
        effectiveTokenComponents(harness, usage).total

    /**
     * Derives canonical per-reply throughput and token totals from a projected [TurnSummary]
     * (plus optional assistant [message] / [thoughts] fallback text), matching Go
     * `client.ComputeTurnMetrics` 1:1.
     */
    fun computeTurnMetrics(
        harness: String,
        summary: TurnSummary?,
        message: TimelineMessage?,
        thoughts: List<ThoughtBlock>,
        isStreaming: Boolean,
    ): TurnMetrics? {
        if (summary != null && summary.completed && summary.usage != null) {
            val comps = effectiveTokenComponents(harness, summary.usage)
            val totalTok = comps.total
            if (totalTok > 0L) {
                val genTok = comps.output + comps.reasoning
                val genMs = resolveCompletedGenerationMs(summary, genTok)
                val tps = if (genTok > 0L && genMs > 0L) {
                    roundTps(genTok.toDouble() / (genMs.toDouble() / 1000.0))
                } else {
                    0.0
                }
                val durMs = resolveCompletedWallDurationMs(summary, genMs)
                return TurnMetrics(
                    tokensPerSec = tps,
                    totalTokens = totalTok,
                    inputTokens = comps.uncachedInput,
                    outputTokens = comps.output,
                    reasoningTokens = comps.reasoning,
                    cachedTokens = comps.cachedRead,
                    cacheWriteTokens = comps.cacheWrite,
                    durationMs = durMs,
                    activeStreamMs = summary.activeStreamMs,
                    ttftMs = computeTurnTtftMs(summary),
                    isLive = false,
                    isEstimated = false,
                )
            }
        }

        // Live streaming or completed turn without harness Usage: estimate generated
        // tokens from tracked streamed units or fallback assistant/thought text.
        var estOut = 0L
        if (summary != null) {
            estOut = when {
                summary.estimatedOutputTokens > 0L -> summary.estimatedOutputTokens
                summary.streamedTokenUnits > 0L -> tokenUnitsToCount(summary.streamedTokenUnits)
                else -> 0L
            }
        }
        if (estOut <= 0L) {
            estOut = estimateTurnFallbackTokens(message, thoughts)
        }
        if (estOut <= 0L) {
            if (summary != null && summary.completed) {
                val durMs = resolveCompletedWallDurationMs(summary, 0L)
                if (durMs > 0L) {
                    return TurnMetrics(
                        durationMs = durMs,
                        activeStreamMs = summary.activeStreamMs,
                        ttftMs = computeTurnTtftMs(summary),
                        isLive = false,
                        isEstimated = false,
                    )
                }
            }
            return null
        }

        val effectiveLive = isStreaming && (summary == null || !summary.completed)
        var tps = 0.0
        var durMs = 0L
        var activeMs = 0L
        var ttftMs = 0L
        if (summary != null) {
            activeMs = summary.activeStreamMs
            ttftMs = computeTurnTtftMs(summary)
            if (effectiveLive) {
                val spanMs = tokenSpanMs(summary)
                tps = when {
                    summary.liveTokensPerSec > 0.0 -> roundTps(summary.liveTokensPerSec)
                    summary.activeStreamMs >= TURN_ACTIVE_STREAM_MIN_MS -> {
                        roundTps(estOut.toDouble() / (summary.activeStreamMs.toDouble() / 1000.0))
                    }
                    spanMs >= TURN_ACTIVE_STREAM_MIN_MS -> {
                        roundTps(estOut.toDouble() / (spanMs.toDouble() / 1000.0))
                    }
                    else -> 0.0
                }
                durMs = resolveLiveWallDurationMs(summary)
            } else {
                val genMs = resolveCompletedGenerationMs(summary, estOut)
                if (genMs > 0L) {
                    tps = roundTps(estOut.toDouble() / (genMs.toDouble() / 1000.0))
                }
                durMs = resolveCompletedWallDurationMs(summary, genMs)
            }
        }

        val metrics = TurnMetrics(
            tokensPerSec = tps,
            totalTokens = estOut,
            outputTokens = estOut,
            durationMs = durMs,
            activeStreamMs = activeMs,
            ttftMs = ttftMs,
            isLive = effectiveLive,
            isEstimated = true,
        )
        return if (metrics.hasDisplayData) metrics else null
    }

    private fun resolveCompletedGenerationMs(summary: TurnSummary?, generatedTokens: Long): Long {
        if (summary == null) return 0L
        if (summary.activeStreamMs >= TURN_ACTIVE_STREAM_MIN_MS) {
            if (generatedTokens > 0L && summary.durationMs > summary.activeStreamMs) {
                val candidateTps = generatedTokens.toDouble() / (summary.activeStreamMs.toDouble() / 1000.0)
                if (candidateTps > TURN_MAX_PLAUSIBLE_BATCH_TPS) {
                    return summary.durationMs
                }
            }
            return summary.activeStreamMs
        }
        if (summary.durationMs > 0L) return summary.durationMs
        val spanMs = tokenSpanMs(summary)
        if (spanMs >= 100L) return spanMs
        if (summary.activeStreamMs > 0L) return summary.activeStreamMs
        return 0L
    }

    private fun parseNonZeroEpochMillis(raw: String): Long? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.startsWith(GO_ZERO_TIMESTAMP_PREFIX)) {
            return null
        }
        return IsoTimeParser.parseEpochMillis(trimmed)
    }

    private fun latestTurnEpochMillis(summary: TurnSummary?): Long? {
        if (summary == null) return null
        var latest = parseNonZeroEpochMillis(summary.completedAt)
        val candidates = arrayOf(summary.lastActivityAt, summary.lastTokenAt, summary.firstTokenAt)
        for (raw in candidates) {
            val ts = parseNonZeroEpochMillis(raw) ?: continue
            if (latest == null || ts > latest) {
                latest = ts
            }
        }
        return latest
    }

    private fun resolveCompletedWallDurationMs(summary: TurnSummary?, fallbackGenMs: Long): Long {
        if (summary == null) return fallbackGenMs
        var durMs = summary.durationMs
        val started = parseNonZeroEpochMillis(summary.startedAt)
        val completed = parseNonZeroEpochMillis(summary.completedAt)
        if (started != null && completed != null && completed > started) {
            val wall = completed - started
            if (wall > durMs) {
                durMs = wall
            }
        }
        if (durMs <= 0L && started != null) {
            val latest = latestTurnEpochMillis(summary)
            if (latest != null && latest > started) {
                durMs = latest - started
            }
        }
        return if (durMs > 0L) durMs else fallbackGenMs
    }

    private fun resolveLiveWallDurationMs(summary: TurnSummary?): Long {
        if (summary == null) return 0L
        val started = parseNonZeroEpochMillis(summary.startedAt)
        if (started != null) {
            val latest = latestTurnEpochMillis(summary)
            if (latest != null && latest > started) {
                return latest - started
            }
        }
        if (summary.activeStreamMs > 0L) {
            return summary.activeStreamMs
        }
        return tokenSpanMs(summary)
    }

    private fun tokenSpanMs(summary: TurnSummary): Long {
        val first = parseNonZeroEpochMillis(summary.firstTokenAt) ?: return 0L
        val last = parseNonZeroEpochMillis(summary.lastTokenAt) ?: return 0L
        return if (last > first) last - first else 0L
    }

    private fun computeTurnTtftMs(summary: TurnSummary): Long {
        val started = parseNonZeroEpochMillis(summary.startedAt) ?: return 0L
        val first = parseNonZeroEpochMillis(summary.firstTokenAt) ?: return 0L
        return if (first > started) first - started else 0L
    }

    private fun estimateTurnFallbackTokens(
        message: TimelineMessage?,
        thoughts: List<ThoughtBlock>,
    ): Long {
        var units = 0L
        if (message != null && message.content.isNotEmpty()) {
            units += estimateTokenUnits(message.content)
        }
        for (tb in thoughts) {
            if (tb.content.isNotEmpty()) {
                units += estimateTokenUnits(tb.content)
            }
        }
        return tokenUnitsToCount(units)
    }

    private fun roundTps(v: Double): Double {
        if (v.isNaN() || v.isInfinite() || v <= 0.0) return 0.0
        return floor(v * 10.0 + 0.5) / 10.0
    }

    /**
     * Formats a token throughput rate as an OMP-style readout
     * (e.g. `"74.2 tok/s"`, `"142 tok/s"`, or `"~58.4 tok/s"` when estimated).
     */
    fun formatThroughputTps(tps: Double, estimated: Boolean): String {
        if (tps.isNaN() || tps.isInfinite() || tps <= 0.0) return ""
        val prefix = if (estimated) "~" else ""
        if (tps >= 99.95) {
            return "$prefix${formatFixedDecimal(tps, 0)} tok/s"
        }
        val clamped = if (tps < 0.1) 0.1 else tps
        return "$prefix${formatFixedDecimal(clamped, 1)} tok/s"
    }

    /**
     * Formats a turn's total token count using locale-appropriate compact units
     * (`万`/`亿` for `zh*`, `K`/`M`/`B` for `en*`), with an optional `"~"` prefix when estimated.
     */
    fun formatTurnTokenTotal(
        totalTokens: Long,
        localeTag: String,
        estimated: Boolean,
    ): String {
        if (totalTokens <= 0L) return ""
        val prefix = if (estimated) "~" else ""
        return "$prefix${formatCompactTokens(totalTokens, localeTag)} tok"
    }

    /**
     * Formats a millisecond turn or TTFT duration concisely
     * (e.g. `"420ms"`, `"3.4s"`, `"18s"`, `"1m 12s"`, `"1h 2m 5s"`), matching Go `FormatTurnDurationMs`.
     */
    fun formatTurnDurationMs(ms: Long): String {
        if (ms <= 0L) return ""
        if (ms < 1000L) return "${ms}ms"
        if (ms < 10_000L) {
            return "${formatFixedDecimal(ms.toDouble() / 1000.0, 1)}s"
        }
        val totalSec = floor(ms.toDouble() / 1000.0 + 0.5).toLong()
        if (totalSec < 60L) {
            return "${totalSec}s"
        }
        if (totalSec < 3600L) {
            return "${totalSec / 60L}m ${totalSec % 60L}s"
        }
        val hours = totalSec / 3600L
        val mins = (totalSec % 3600L) / 60L
        val secs = totalSec % 60L
        return when {
            secs > 0L -> "${hours}h ${mins}m ${secs}s"
            mins > 0L -> "${hours}h ${mins}m"
            else -> "${hours}h"
        }
    }

    /**
     * Maps a tok/s rate onto a smooth `0f..1f` logarithmic fill ratio for the OMP-style
     * micro throughput meter (`0 -> 0.0`, `20 -> ~0.36`, `70 -> ~0.74`, `140+ -> 1.0`).
     */
    fun throughputGaugeRatio(tps: Double): Float {
        if (tps.isNaN() || tps.isInfinite() || tps <= 0.0) return 0f
        val r = ln1p(tps / 15.0) / ln1p(140.0 / 15.0)
        return r.coerceIn(0.0, 1.0).toFloat()
    }

    /**
     * Returns the number of lit bars in `[0, totalBars]` for a given throughput rate,
     * always lighting at least 1 bar whenever `tps > 0`.
     */
    fun throughputBarCount(tps: Double, totalBars: Int = 5): Int {
        if (totalBars <= 0 || tps.isNaN() || tps.isInfinite() || tps <= 0.0) return 0
        val filled = ceil(throughputGaugeRatio(tps).toDouble() * totalBars.toDouble()).toInt()
        return filled.coerceIn(1, totalBars)
    }

    /**
     * Classifies throughput into semantic speed tiers matching Go `ThroughputSpeedTier`.
     */
    fun throughputSpeedTier(tps: Double): ThroughputTier {
        if (tps.isNaN() || tps.isInfinite() || tps <= 0.0) return ThroughputTier.NONE
        return when {
            tps >= 70.0 -> ThroughputTier.FAST
            tps >= 25.0 -> ThroughputTier.STEADY
            else -> ThroughputTier.SLOW
        }
    }

    /**
     * Returns the single-line OMP-style summary combining throughput and end-to-end total
     * duration (e.g. `"74.2 tok/s · 1m 12s"`), falling back to compact token total only
     * when neither throughput nor duration is present.
     */
    fun formatTurnMetricsCompactLine(metrics: TurnMetrics?, localeTag: String): String {
        if (metrics == null || !metrics.hasDisplayData) return ""
        val parts = ArrayList<String>(2)
        formatThroughputTps(metrics.tokensPerSec, metrics.isEstimated)
            .takeIf { it.isNotEmpty() }
            ?.let(parts::add)
        formatTurnDurationMs(metrics.durationMs)
            .takeIf { it.isNotEmpty() }
            ?.let(parts::add)
        if (parts.isEmpty()) {
            formatTurnTokenTotal(metrics.totalTokens, localeTag, metrics.isEstimated)
                .takeIf { it.isNotEmpty() }
                ?.let(parts::add)
        }
        return parts.joinToString(" · ")
    }
}
