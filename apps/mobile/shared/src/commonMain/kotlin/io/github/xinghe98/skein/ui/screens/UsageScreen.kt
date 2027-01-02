package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.BarChart
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.DataUsage
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.UsageDailyPoint
import io.github.xinghe98.skein.protocol.UsageHarnessBreakdown
import io.github.xinghe98.skein.protocol.UsageModelBreakdown
import io.github.xinghe98.skein.protocol.UsageProjectBreakdown
import io.github.xinghe98.skein.protocol.UsageQuotaEntry
import io.github.xinghe98.skein.protocol.UsageQuotaWindow
import io.github.xinghe98.skein.protocol.UsageQuotasResult
import io.github.xinghe98.skein.protocol.UsageRecentSession
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.protocol.UsageTotals
import io.github.xinghe98.skein.state.SkeinToastTone
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.ReportListScrollInProgress
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinBrandId
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.LocalSkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinScreenHeader
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinStatusBarScrim
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.localizedHarnessShortLabel
import io.github.xinghe98.skein.ui.components.resolveBrandById
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.resolveModelBrand
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import kotlinx.coroutines.delay
import kotlin.math.round
import kotlin.math.roundToInt

private fun Double.finiteOrZero(): Double = if (isFinite()) this else 0.0

internal fun computeCacheHitPercent(cacheHitRate: Double): Int =
    (cacheHitRate.finiteOrZero().coerceIn(0.0, 1.0) * 100.0).roundToInt()

/**
 * Formats a token count into a compact human-readable label matching Go
 * `internal/client/usage.go` (`FormatCompactTokens`):
 * e.g. `"0"`, `"842"`, `"1.2K"`, `"48.5K"`, `"999K"`, `"1.25M"`, `"14.2M"`, `"1.12B"`.
 */
fun formatCompactTokens(n: Long): String {
    if (n <= 0L) return "0"
    if (n < 1_000L) return n.toString()
    if (n < 1_000_000L) {
        val v = n.toDouble() / 1_000.0
        if (v >= 999.5) return formatCompactMillions(n.toDouble() / 1_000_000.0)
        if (v >= 99.95) return "${formatFixedDecimal(v, 0)}K"
        return "${trimCompactDecimal(formatFixedDecimal(v, 1))}K"
    }
    if (n < 1_000_000_000L) {
        return formatCompactMillions(n.toDouble() / 1_000_000.0)
    }
    return formatCompactBillions(n.toDouble() / 1_000_000_000.0)
}

/**
 * Formats a token count using locale-appropriate compact units matching Go
 * `internal/client/usage.go` (`FormatCompactTokensForLocale`):
 * Chinese locales (`zh*`) use 万 (10^4) and 亿 (10^8); other locales use K/M/B.
 */
fun formatCompactTokens(n: Long, localeTag: String): String {
    if (!SkeinStringCatalog.isChineseLocale(localeTag)) {
        return formatCompactTokens(n)
    }
    if (n <= 0L) return "0"
    if (n < 10_000L) return n.toString()
    if (n < 100_000_000L) {
        val v = n.toDouble() / 10_000.0
        if (v >= 9999.5) return formatCompactYi(n.toDouble() / 100_000_000.0)
        if (v >= 99.95) return "${formatFixedDecimal(v, 0)}万"
        if (v >= 9.995) return "${trimCompactDecimal(formatFixedDecimal(v, 1))}万"
        return "${trimCompactDecimal(formatFixedDecimal(v, 2))}万"
    }
    return formatCompactYi(n.toDouble() / 100_000_000.0)
}

private fun formatCompactYi(v: Double): String {
    if (v >= 99.95) return "${formatFixedDecimal(v, 0)}亿"
    if (v >= 9.995) return "${trimCompactDecimal(formatFixedDecimal(v, 1))}亿"
    return "${trimCompactDecimal(formatFixedDecimal(v, 2))}亿"
}

private fun formatCompactMillions(v: Double): String {
    if (v >= 999.5) return formatCompactBillions(v / 1_000.0)
    if (v >= 99.95) return "${formatFixedDecimal(v, 0)}M"
    if (v >= 9.995) return "${trimCompactDecimal(formatFixedDecimal(v, 1))}M"
    return "${trimCompactDecimal(formatFixedDecimal(v, 2))}M"
}

private fun formatCompactBillions(v: Double): String {
    if (v >= 99.95) return "${formatFixedDecimal(v, 0)}B"
    if (v >= 9.995) return "${trimCompactDecimal(formatFixedDecimal(v, 1))}B"
    return "${trimCompactDecimal(formatFixedDecimal(v, 2))}B"
}

private fun trimCompactDecimal(s: String): String {
    if (!s.contains('.')) return s
    return s.trimEnd('0').trimEnd('.')
}

/**
 * Formats a USD spend figure with provenance-aware zero handling matching Go
 * `internal/client/usage.go` (`FormatCostUSD`):
 * - `<= 0` (or NaN/Inf): `"—"` when [costSource] is `"unknown"`, otherwise `"$0.00"`
 * - `< 0.01`: 4 decimal places (e.g. `"$0.0042"`)
 * - `< 1000`: 2 decimal places (e.g. `"$12.48"`)
 * - `>= 1000`: comma-grouped with 2 decimal places (e.g. `"$1,234.56"`)
 */
fun formatCostUsd(usd: Double, costSource: String = ""): String {
    if (usd.isNaN() || usd.isInfinite() || usd <= 0.0) {
        if (costSource.trim().lowercase() == ProtocolConstants.USAGE_COST_SOURCE_UNKNOWN) {
            return "—"
        }
        return "$0.00"
    }
    if (usd < 0.01) {
        return "\$${formatFixedDecimal(usd, 4)}"
    }
    val formatted = formatFixedDecimal(usd, 2)
    val dotIdx = formatted.indexOf('.')
    return if (dotIdx >= 0) {
        val intPart = groupThousands(formatted.substring(0, dotIdx))
        val fracPart = formatted.substring(dotIdx + 1)
        "\$$intPart.$fracPart"
    } else {
        "\$${groupThousands(formatted)}"
    }
}

/**
 * Formats input/output USD-per-1M-token rates into a compact human-readable label
 * matching Go `internal/client/usage.go` (`FormatModelRatePerMTok` /
 * `FormatModelRatePerMTokForLocale`):
 * e.g. `"$3/$15 /1M"` (en-US) or `"$3/$15 /百万"` (zh-CN).
 * Returns `""` when both rates are non-positive or non-finite.
 */
fun formatModelRatePerMtok(
    inPerMtok: Double,
    outPerMtok: Double,
    localeTag: String = "en-US",
): String {
    val safeIn = if (inPerMtok.isNaN() || inPerMtok.isInfinite() || inPerMtok < 0.0) 0.0 else inPerMtok
    val safeOut = if (outPerMtok.isNaN() || outPerMtok.isInfinite() || outPerMtok < 0.0) 0.0 else outPerMtok
    if (safeIn <= 0.0 && safeOut <= 0.0) return ""
    val unit = if (SkeinStringCatalog.isChineseLocale(localeTag)) " /百万" else " /1M"
    return "${formatCompactUsdPrice(safeIn)}/${formatCompactUsdPrice(safeOut)}$unit"
}

private fun formatCompactUsdPrice(v: Double): String {
    if (v <= 0.0 || v.isNaN() || v.isInfinite()) return "$0"
    if (v < 0.01) {
        return "\$${trimCompactDecimal(formatFixedDecimal(v, 4))}"
    }
    return "\$${trimCompactDecimal(formatFixedDecimal(v, 2))}"
}

internal fun formatFixedDecimal(value: Double, decimals: Int): String {
    if (value.isNaN() || value.isInfinite()) return "0"
    val negative = value < 0.0
    val absVal = if (negative) -value else value
    if (decimals <= 0) {
        val rounded = round(absVal).toLong()
        return if (negative && rounded > 0L) "-$rounded" else rounded.toString()
    }
    var scale = 1L
    repeat(decimals) { scale *= 10L }
    val scaled = round(absVal * scale.toDouble()).toLong()
    val intPart = scaled / scale
    val fracPart = (scaled % scale).toString().padStart(decimals, '0')
    val prefix = if (negative && scaled > 0L) "-" else ""
    return "$prefix$intPart.$fracPart"
}

private fun groupThousands(digits: String): String {
    val n = digits.length
    if (n <= 3) return digits
    val out = StringBuilder(n + (n - 1) / 3)
    val rem = n % 3
    if (rem > 0) {
        out.append(digits, 0, rem)
        if (rem < n) out.append(',')
    }
    var i = rem
    while (i < n) {
        if (i > rem) out.append(',')
        out.append(digits, i, i + 3)
        i += 3
    }
    return out.toString()
}

private val UsageRangeOptions = listOf(
    ProtocolConstants.USAGE_RANGE_TODAY to SkeinStr.usage_range_today,
    ProtocolConstants.USAGE_RANGE_7D to SkeinStr.usage_range_7d,
    ProtocolConstants.USAGE_RANGE_30D to SkeinStr.usage_range_30d,
    ProtocolConstants.USAGE_RANGE_ALL to SkeinStr.usage_range_all,
)

/**
 * Computes the dynamic harness filter pill list for UsageScreen by unioning:
 * 1. All effective structured harnesses across connected hosts ([HarnessRegistry.effectiveStructuredHarnessesAcrossHosts]),
 * 2. Any additional structured harnesses appearing in [summary] or [quotas],
 * sorted deterministically by `(HarnessRegistry.order, kind)`.
 */
internal fun buildUsageHarnessFilterOptions(
    hosts: List<HostState>,
    summary: UsageSummaryResult?,
    quotas: UsageQuotasResult?,
): List<HarnessInfo> {
    val byKind = LinkedHashMap<String, HarnessInfo>()
    HarnessRegistry.effectiveStructuredHarnessesAcrossHosts(hosts).forEach { hi ->
        byKind[hi.kind] = hi
    }

    fun ensureHarness(rawKind: String, displayName: String = "", brand: String = "") {
        val norm = HarnessRegistry.normalizeKind(rawKind)
        if (!HarnessRegistry.isStructuredKind(norm)) return
        val existing = byKind[norm]
        if (existing == null) {
            byKind[norm] = HarnessInfo(
                kind = norm,
                displayName = displayName.trim().ifEmpty { HarnessRegistry.displayName(norm) },
                shortLabel = HarnessRegistry.shortLabel(norm),
                brand = brand.trim().lowercase().ifEmpty { HarnessRegistry.brandId(norm) },
                order = HarnessRegistry.order(norm),
                available = true,
            )
        } else if ((existing.displayName.isBlank() && displayName.isNotBlank()) ||
            (existing.brand.isBlank() && brand.isNotBlank())
        ) {
            byKind[norm] = existing.copy(
                displayName = existing.displayName.ifBlank { displayName.trim() },
                brand = existing.brand.ifBlank { brand.trim().lowercase() },
            )
        }
    }

    summary?.byHarness?.forEach { ensureHarness(it.harness, brand = it.brand) }
    summary?.byModel?.forEach { ensureHarness(it.harness) }
    summary?.recentSessions?.forEach { ensureHarness(it.harness) }
    quotas?.entries?.forEach { ensureHarness(it.harness, displayName = it.displayName, brand = it.brand) }

    return byKind.values.sortedWith(
        compareBy<HarnessInfo> { HarnessRegistry.order(it.kind, it) }.thenBy { it.kind },
    )
}

/**
 * Applies the Layer 1 cross-platform subscription quota visibility rule shared by
 * Desktop and Mobile (mirrors Go `internal/client/quota.go` `FilterUsageQuotaEntries`):
 * - When [harnessFilter] is non-blank: returns all entries matching [harnessFilter]
 *   (including explicit `unsupported` cards for droid/opencode and `unavailable` cards).
 * - When [harnessFilter] is blank: omits `unavailable` entries and moves pure
 *   `unsupported` cards with 0 windows for droid/opencode into the footnote harness list.
 */
fun filterUsageQuotaEntries(
    entries: List<UsageQuotaEntry>,
    harnessFilter: String,
): Pair<List<UsageQuotaEntry>, List<String>> {
    if (entries.isEmpty()) return emptyList<UsageQuotaEntry>() to emptyList()
    val filter = HarnessRegistry.normalizeKind(harnessFilter)
    if (filter.isNotEmpty()) {
        return entries.filter { HarnessRegistry.normalizeKind(it.harness) == filter } to emptyList()
    }
    val visible = ArrayList<UsageQuotaEntry>(entries.size)
    val seenUnsupported = LinkedHashSet<String>(2)
    for (entry in entries) {
        val status = entry.status.trim().lowercase()
        val harness = HarnessRegistry.normalizeKind(entry.harness)
        if (status == ProtocolConstants.QUOTA_STATUS_UNAVAILABLE) {
            continue
        }
        if (HarnessRegistry.foldsUnsupportedQuotas(harness) &&
            status == ProtocolConstants.QUOTA_STATUS_UNSUPPORTED &&
            entry.windows.isEmpty()
        ) {
            seenUnsupported.add(harness)
            continue
        }
        visible += entry
    }
    val unsupported = seenUnsupported.sortedWith(
        compareBy<String> { HarnessRegistry.quotaOrder(it) }.thenBy { it },
    )
    return visible to unsupported
}

/**
 * Formats the remaining duration until [resetsAtIso] into a concise bilingual countdown
 * matching Go `internal/client/quota.go` (`FormatQuotaResetCountdown`):
 * - zh*: `"3天 17小时"` / `"3小时 51分"` / `"42分钟"` / `"<1分钟"`
 * - en*: `"3d 17h"` / `"3h 51m"` / `"42m"` / `"<1m"`
 *
 * Returns `""` when [resetsAtIso] is null/blank/invalid or has already elapsed relative to [nowEpochMs].
 */
fun formatQuotaResetCountdown(
    resetsAtIso: String?,
    nowEpochMs: Long = currentEpochMillis(),
    localeTag: String = "en-US",
): String {
    if (resetsAtIso.isNullOrBlank()) return ""
    val targetMs = IsoTimeParser.parseEpochMillis(resetsAtIso) ?: return ""
    val diffMs = targetMs - nowEpochMs
    if (diffMs <= 0L) return ""

    val zh = SkeinStringCatalog.isChineseLocale(localeTag)
    if (diffMs < 60_000L) {
        return if (zh) "<1分钟" else "<1m"
    }

    val totalMinutes = diffMs / 60_000L
    if (totalMinutes >= 24L * 60L) {
        val days = totalMinutes / (24L * 60L)
        val hours = (totalMinutes % (24L * 60L)) / 60L
        return if (hours == 0L) {
            if (zh) "${days}天" else "${days}d"
        } else {
            if (zh) "${days}天 ${hours}小时" else "${days}d ${hours}h"
        }
    }
    if (totalMinutes >= 60L) {
        val hours = totalMinutes / 60L
        val mins = totalMinutes % 60L
        return if (mins == 0L) {
            if (zh) "${hours}小时" else "${hours}h"
        } else {
            if (zh) "${hours}小时 ${mins}分" else "${hours}h ${mins}m"
        }
    }
    return if (zh) "${totalMinutes}分钟" else "${totalMinutes}m"
}

internal fun formatQuotaPercentNumber(percent: Double): String {
    val clamped = percent.finiteOrZero().coerceIn(0.0, 100.0)
    return trimCompactDecimal(formatFixedDecimal(clamped, 1))
}

internal fun resolveQuotaRemainingPercent(
    window: UsageQuotaWindow,
    isResetPending: Boolean,
): Double = when {
    isResetPending || !window.hasPercent -> 0.0
    window.remainingPercent > 0.0 -> window.remainingPercent.finiteOrZero().coerceIn(0.0, 100.0)
    window.usedPercent > 0.0 -> (100.0 - window.usedPercent.finiteOrZero()).coerceIn(0.0, 100.0)
    else -> 0.0
}

private fun computeQuotaWindowStatus(window: UsageQuotaWindow): String {
    if (!window.notReadSince.isNullOrBlank()) {
        return ProtocolConstants.QUOTA_WINDOW_RESET_PENDING
    }
    if (window.unlimited) {
        return ProtocolConstants.QUOTA_WINDOW_OK
    }
    if (!window.hasPercent || !window.usedPercent.isFinite() || !window.remainingPercent.isFinite()) {
        return ProtocolConstants.QUOTA_WINDOW_UNKNOWN
    }
    val effectiveUsed = when {
        window.usedPercent > 0.0 -> window.usedPercent.coerceIn(0.0, 100.0)
        window.remainingPercent > 0.0 -> (100.0 - window.remainingPercent.coerceIn(0.0, 100.0)).coerceIn(0.0, 100.0)
        else -> 100.0
    }
    return when {
        effectiveUsed >= 100.0 -> ProtocolConstants.QUOTA_WINDOW_EXHAUSTED
        effectiveUsed >= 80.0 -> ProtocolConstants.QUOTA_WINDOW_WARNING
        else -> ProtocolConstants.QUOTA_WINDOW_OK
    }
}

/**
 * Mirrors Go `pkg/protocol/quota.go` (`ApplyElapsedQuotaResets`): adjusts cached windows for
 * wall-clock time [nowEpochMs] so any window whose reset boundary has elapsed without a fresh
 * probe since then flips to `reset_pending` with `notReadSince = resetsAt` instead of
 * fabricating 100% remaining quota while the Usage screen stays open.
 */
fun applyElapsedQuotaResets(
    windows: List<UsageQuotaWindow>,
    fetchedAtIso: String?,
    nowEpochMs: Long = currentEpochMillis(),
): List<UsageQuotaWindow> {
    if (windows.isEmpty()) return emptyList()
    val fetchedAtMs = fetchedAtIso?.let { IsoTimeParser.parseEpochMillis(it) }
    return windows.map { w ->
        when {
            w.unlimited -> w
            !w.notReadSince.isNullOrBlank() -> if (w.status.isBlank()) {
                w.copy(status = ProtocolConstants.QUOTA_WINDOW_RESET_PENDING)
            } else {
                w
            }
            else -> {
                val resetsAtMs = w.resetsAt?.let { IsoTimeParser.parseEpochMillis(it) }
                if (resetsAtMs != null && nowEpochMs >= resetsAtMs) {
                    if (fetchedAtMs == null || resetsAtMs > fetchedAtMs) {
                        w.copy(
                            notReadSince = w.resetsAt,
                            resetsAt = null,
                            hasPercent = false,
                            usedPercent = 0.0,
                            remainingPercent = 0.0,
                            status = ProtocolConstants.QUOTA_WINDOW_RESET_PENDING,
                        )
                    } else {
                        w.copy(resetsAt = null)
                    }
                } else if (w.status.isBlank()) {
                    w.copy(status = computeQuotaWindowStatus(w))
                } else {
                    w
                }
            }
        }
    }
}

/**
 * Formats how long ago [fetchedAtIso] occurred relative to [nowEpochMs], matching Desktop
 * `formatQuotaRelativeAge` across both `en-US` and `zh-CN`.
 */
fun formatQuotaRelativeAge(
    fetchedAtIso: String?,
    nowEpochMs: Long = currentEpochMillis(),
    localeTag: String = "en-US",
): String {
    if (fetchedAtIso.isNullOrBlank()) return ""
    val fetchedMs = IsoTimeParser.parseEpochMillis(fetchedAtIso) ?: return ""
    val diffMs = nowEpochMs - fetchedMs
    if (diffMs < 60_000L) {
        return SkeinStringCatalog.resolve(localeTag, SkeinStr.usage_quota_age_just_now)
    }
    if (diffMs < 3_600_000L) {
        val mins = (diffMs / 60_000L).toInt()
        return SkeinStringCatalog.resolve(localeTag, SkeinStr.usage_quota_age_minutes, mins)
    }
    if (diffMs < 86_400_000L) {
        val hours = (diffMs / 3_600_000L).toInt()
        return SkeinStringCatalog.resolve(localeTag, SkeinStr.usage_quota_age_hours, hours)
    }
    val days = (diffMs / 86_400_000L).toInt()
    return SkeinStringCatalog.resolve(localeTag, SkeinStr.usage_quota_age_days, days)
}

/**
 * Three-way partition of visible subscription quota entries for the quiet unified ledger:
 * - [active]: harnesses with windows or actively loading / ready / stale state
 * - [rail]: harnesses with no windows in `auth_required` or `error` state
 * - [notices]: explicit `unsupported` or `unavailable` notices (e.g. when filtered directly)
 */
data class UsageQuotaPartition(
    val active: List<UsageQuotaEntry>,
    val rail: List<UsageQuotaEntry>,
    val notices: List<UsageQuotaEntry>,
)

fun partitionUsageQuotaEntries(visible: List<UsageQuotaEntry>): UsageQuotaPartition {
    if (visible.isEmpty()) {
        return UsageQuotaPartition(
            active = emptyList(),
            rail = emptyList(),
            notices = emptyList(),
        )
    }
    val active = ArrayList<UsageQuotaEntry>(visible.size)
    val rail = ArrayList<UsageQuotaEntry>()
    val notices = ArrayList<UsageQuotaEntry>()
    for (entry in visible) {
        val status = entry.status.trim().lowercase()
        when {
            entry.windows.isNotEmpty() ||
                status == ProtocolConstants.QUOTA_STATUS_READY ||
                status == ProtocolConstants.QUOTA_STATUS_STALE ||
                status == ProtocolConstants.QUOTA_STATUS_LOADING -> active += entry
            status == ProtocolConstants.QUOTA_STATUS_AUTH_REQUIRED ||
                status == ProtocolConstants.QUOTA_STATUS_ERROR -> rail += entry
            status == ProtocolConstants.QUOTA_STATUS_UNSUPPORTED ||
                status == ProtocolConstants.QUOTA_STATUS_UNAVAILABLE -> notices += entry
            else -> active += entry
        }
    }
    return UsageQuotaPartition(
        active = active,
        rail = rail,
        notices = notices,
    )
}

/**
 * Evaluates already-cached/live visible quota windows (applying [filterUsageQuotaEntries] and
 * [applyElapsedQuotaResets] for wall-clock honesty) and returns:
 * - `"exhausted"` when any visible non-elapsed window is [ProtocolConstants.QUOTA_WINDOW_EXHAUSTED]
 * - `"warning"` when no window is exhausted and at least one visible window is [ProtocolConstants.QUOTA_WINDOW_WARNING]
 * - `null` otherwise (healthy, unlimited, reset_pending, unknown, or no windows).
 */
fun computeUsageQuotasAlertTone(
    entries: List<UsageQuotaEntry>,
    harnessFilter: String = "",
    nowEpochMs: Long = currentEpochMillis(),
): String? {
    if (entries.isEmpty()) return null
    val (visibleEntries, _) = filterUsageQuotaEntries(entries, harnessFilter)
    if (visibleEntries.isEmpty()) return null
    var hasWarning = false
    for (entry in visibleEntries) {
        if (entry.windows.isEmpty()) continue
        val effectiveWindows = applyElapsedQuotaResets(
            windows = entry.windows,
            fetchedAtIso = entry.fetchedAt,
            nowEpochMs = nowEpochMs,
        )
        for (window in effectiveWindows) {
            val rawStatus = window.status.trim().lowercase()
            val isResetPending = rawStatus == ProtocolConstants.QUOTA_WINDOW_RESET_PENDING ||
                !window.notReadSince.isNullOrBlank()
            if (isResetPending || window.unlimited) continue
            val remainingPct = resolveQuotaRemainingPercent(window, isResetPending = false)
            val effectiveStatus = when {
                rawStatus.isNotEmpty() -> rawStatus
                !window.hasPercent -> ProtocolConstants.QUOTA_WINDOW_UNKNOWN
                remainingPct <= 0.0 -> ProtocolConstants.QUOTA_WINDOW_EXHAUSTED
                remainingPct <= 20.0 -> ProtocolConstants.QUOTA_WINDOW_WARNING
                else -> ProtocolConstants.QUOTA_WINDOW_OK
            }
            when (effectiveStatus) {
                ProtocolConstants.QUOTA_WINDOW_EXHAUSTED -> return ProtocolConstants.QUOTA_WINDOW_EXHAUSTED
                ProtocolConstants.QUOTA_WINDOW_WARNING -> hasWarning = true
            }
        }
    }
    return if (hasWarning) ProtocolConstants.QUOTA_WINDOW_WARNING else null
}

internal fun quotaAuthLoginCommand(harness: String): String = when (harness.trim().lowercase()) {
    ProtocolConstants.HARNESS_CODEX -> "codex login"
    ProtocolConstants.HARNESS_AGY, "antigravity" -> "agy login"
    ProtocolConstants.HARNESS_OMP -> "omp login"
    ProtocolConstants.HARNESS_DROID -> "droid"
    else -> ""
}

internal fun resolveQuotaGroupLabel(rawGroup: String, localeTag: String): String {
    val trimmed = rawGroup.trim()
    return when (trimmed.lowercase()) {
        "gemini models" -> SkeinStringCatalog.resolve(localeTag, SkeinStr.usage_quota_group_gemini)
        "claude and gpt models", "claude & gpt models" ->
            SkeinStringCatalog.resolve(localeTag, SkeinStr.usage_quota_group_claude_gpt)
        "standard" -> SkeinStringCatalog.resolve(localeTag, SkeinStr.usage_quota_group_standard)
        "droid core" -> SkeinStringCatalog.resolve(localeTag, SkeinStr.usage_quota_group_droid_core)
        else -> trimmed
    }
}

/**
 * Stale-while-revalidate content opacity: dim only when refreshing with prior data shown.
 * Cold initial loads and idle states keep full opacity, matching desktop.
 */
internal fun usageContentTargetAlpha(loading: Boolean, hasSummary: Boolean): Float =
    if (loading && hasSummary) 0.58f else 1f

@Composable
fun UsageScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
    onScrollInProgressChanged: ((Boolean) -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val summary = uiState.usageSummary
    val reducedMotion = rememberReducedMotion()
    val contentAlpha by animateFloatAsState(
        targetValue = usageContentTargetAlpha(uiState.usageLoading, summary != null),
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "usage-content-alpha",
    )
    val existingSessionIds = remember(uiState.sessions) {
        uiState.sessions.mapTo(HashSet()) { it.id }
    }
    val projectsById = remember(uiState.projects) {
        uiState.projects.associateBy { it.id }
    }
    val (visibleQuotaEntries, unsupportedQuotaHarnesses) = remember(
        uiState.usageQuotas,
        uiState.usageHarnessFilter,
    ) {
        filterUsageQuotaEntries(
            entries = uiState.usageQuotas?.entries.orEmpty(),
            harnessFilter = uiState.usageHarnessFilter,
        )
    }
    val quotaPartition = remember(visibleQuotaEntries) {
        partitionUsageQuotaEntries(visibleQuotaEntries)
    }
    val animationsActive = LocalSkeinAnimationsActive.current
    val quotasRefreshing = uiState.usageQuotasLoading || uiState.usageQuotas?.refreshing == true
    var quotaNowEpochMs by remember { mutableStateOf(currentEpochMillis()) }
    LaunchedEffect(uiState.usageQuotas) {
        quotaNowEpochMs = currentEpochMillis()
    }
    LaunchedEffect(uiState.usageQuotasDrawerOpen, animationsActive) {
        if (!uiState.usageQuotasDrawerOpen || !animationsActive) return@LaunchedEffect
        quotaNowEpochMs = currentEpochMillis()
        while (true) {
            delay(30_000L)
            quotaNowEpochMs = currentEpochMillis()
        }
    }
    val quotaAlertTone = remember(
        uiState.usageQuotas,
        uiState.usageHarnessFilter,
        quotaNowEpochMs,
    ) {
        computeUsageQuotasAlertTone(
            entries = uiState.usageQuotas?.entries.orEmpty(),
            harnessFilter = uiState.usageHarnessFilter,
            nowEpochMs = quotaNowEpochMs,
        )
    }
    var quotaRailExpanded by rememberSaveable { mutableStateOf(false) }
    val clipboard = rememberPlatformClipboard()
    val selectedRangeIdx = UsageRangeOptions
        .indexOfFirst { it.first == uiState.usageRange }
        .let { if (it >= 0) it else 2 }

    val listState = rememberLazyListState()
    ReportListScrollInProgress(listState, onScrollInProgressChanged)
    val scrolled by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 0 }
    }
    val topInset = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val bottomInset = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(SkeinTheme.paneCanvas),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(
                top = topInset + 8.dp,
                bottom = LocalSkeinFloatingChromeBottomPadding.current + bottomInset,
            ),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            item(key = "usage-header") {
                SkeinScreenHeader(
                    title = skeinString(SkeinStr.usage_title),
                    subtitle = skeinString(SkeinStr.usage_subtitle),
                    actions = {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            UsageQuotasDrawerButton(
                                refreshing = quotasRefreshing,
                                alertTone = quotaAlertTone,
                                reducedMotion = reducedMotion,
                                onClick = actions.onOpenUsageQuotasDrawer,
                            )
                            UsageRefreshHeaderButton(
                                loading = uiState.usageLoading,
                                enabled = !uiState.isUsageRefreshLocked,
                                onRefresh = actions.onRefreshUsage,
                            )
                        }
                    },
                )
            }

            // Time range selector
            item(key = "usage-range-bar") {
                val rangeLabels = UsageRangeOptions.map { (_, key) -> skeinString(key) }
                SkeinSlidingPillBar(
                    labels = rangeLabels,
                    selectedIndex = selectedRangeIdx,
                    onSelect = { idx ->
                        actions.onSelectUsageRange(UsageRangeOptions[idx].first)
                    },
                    height = 32.dp,
                    modifier = Modifier.padding(horizontal = 16.dp),
                )
            }

            // Harness filter row
            item(key = "usage-harness-filter") {
                val harnessFilterOptions = remember(uiState.hosts, summary, uiState.usageQuotas) {
                    buildUsageHarnessFilterOptions(
                        hosts = uiState.hosts,
                        summary = summary,
                        quotas = uiState.usageQuotas,
                    )
                }
                val normalizedFilter = HarnessRegistry.normalizeKind(uiState.usageHarnessFilter)
                LazyRow(
                    modifier = Modifier.fillMaxWidth(),
                    contentPadding = PaddingValues(horizontal = 16.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    item(key = "harness:") {
                        SkeinActionPill(
                            label = skeinString(SkeinStr.usage_filter_all_harnesses),
                            selected = normalizedFilter.isEmpty(),
                            onClick = { actions.onSelectUsageHarness("") },
                        )
                    }
                    items(harnessFilterOptions, key = { hi -> "harness:${hi.kind}" }) { hi ->
                        SkeinActionPill(
                            label = localizedHarnessShortLabel(hi.kind, hi),
                            selected = normalizedFilter == hi.kind,
                            onClick = { actions.onSelectUsageHarness(hi.kind) },
                            leadingContent = {
                                BrandLogo(
                                    harnessKind = hi.kind,
                                    harnessInfo = hi,
                                    size = 13.dp,
                                )
                            },
                        )
                    }
                }
            }

            // Host filter row (when more than one host is registered)
            if (uiState.hosts.size > 1) {
                item(key = "usage-host-filter") {
                    val hostFilterKeys = remember(uiState.hosts) {
                        buildUniqueLazyKeys(
                            items = uiState.hosts,
                            reservedKeys = setOf("host:all"),
                        ) { idx, hs ->
                            "host:${hs.host.id.ifBlank { "idx-$idx" }}"
                        }
                    }
                    LazyRow(
                        modifier = Modifier.fillMaxWidth(),
                        contentPadding = PaddingValues(horizontal = 16.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        item(key = "host:all") {
                            SkeinActionPill(
                                label = skeinString(SkeinStr.usage_filter_all_hosts),
                                selected = uiState.usageHostFilter.isEmpty(),
                                onClick = { actions.onSelectUsageHost("") },
                            )
                        }
                        itemsIndexed(uiState.hosts, key = { idx, _ -> hostFilterKeys[idx] }) { _, hs ->
                            val label = hs.host.name.ifBlank { hs.host.id }
                            val hostLocked = uiState.isHostConnectionLocked(hs.host.id)
                            SkeinActionPill(
                                label = label,
                                selected = uiState.usageHostFilter == hs.host.id,
                                enabled = !hostLocked,
                                onClick = { actions.onSelectUsageHost(hs.host.id) },
                                modifier = Modifier.skeinDisabledGrayscale(
                                    disabled = hostLocked,
                                    consumePointerEvents = false,
                                ),
                            )
                        }
                    }
                }
            }

            // Error banner
            val usageError = uiState.usageError
            if (!usageError.isNullOrBlank()) {
                item(key = "usage-error") {
                    SkeinOutlinedCard(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp),
                        containerColor = lerp(SkeinTheme.cardBg, tokens.statusFailed, 0.12f),
                        borderColor = tokens.statusFailed.copy(alpha = 0.45f),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.usage_error_prefix, usageError),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.text,
                                modifier = Modifier.weight(1f),
                            )
                            SkeinActionPill(
                                label = skeinString(SkeinStr.common_retry),
                                selected = false,
                                onClick = actions.onRefreshUsage,
                            )
                        }
                    }
                }
            }

            // Initial loading state
            if (uiState.usageLoading && summary == null) {
                item(key = "usage-loading") {
                    SkeinOutlinedCard(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp),
                        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 20.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(Space3),
                        ) {
                            BraidedThinkingIndicator(
                                color = colors.activeControlTint,
                                modifier = Modifier.size(width = 18.dp, height = 12.dp),
                            )
                            Text(
                                text = skeinString(SkeinStr.usage_loading),
                                style = MaterialTheme.typography.bodyMedium,
                                color = colors.textMuted,
                            )
                        }
                    }
                }
            } else if (summary == null || summary.totals.turns <= 0L) {
                // Keep the empty state mounted while a refresh is in flight so
                // zeroed KPI cards never flash in behind it.
                if (summary != null || usageError.isNullOrBlank()) {
                    item(key = "usage-empty") {
                        SkeinEmptyState(
                            icon = Icons.Outlined.BarChart,
                            title = skeinString(SkeinStr.usage_empty_title),
                            body = skeinString(SkeinStr.usage_empty_body),
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        )
                    }
                }
            } else {
                // 3 Hero KPI cards
                item(key = "usage-kpis") {
                    UsageHeroKpiGrid(
                        summary = summary,
                        modifier = Modifier
                            .padding(horizontal = 16.dp)
                            .graphicsLayer { alpha = contentAlpha },
                    )
                }

                // Daily Activity Bar Chart
                if (summary.daily.isNotEmpty()) {
                    item(key = "usage-daily-chart") {
                        UsageDailyChartCard(
                            daily = summary.daily,
                            metric = uiState.usageChartMetric,
                            onSelectMetric = actions.onSelectUsageChartMetric,
                            modifier = Modifier
                                .padding(horizontal = 16.dp)
                                .graphicsLayer { alpha = contentAlpha },
                        )
                    }
                }

                // By Model
                if (summary.byModel.isNotEmpty()) {
                    item(key = "usage-models-hdr") {
                        SkeinSectionHeader(
                            title = skeinString(SkeinStr.usage_section_models),
                            count = summary.byModel.size,
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        )
                    }
                    item(key = "usage-models-group") {
                        val palette = tokens.identityPalette
                        SkeinSegmentedGroup(
                            count = summary.byModel.size,
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        ) { idx, shape ->
                            val item = summary.byModel[idx]
                            val barColor = if (palette.isNotEmpty()) {
                                palette[idx % palette.size]
                            } else {
                                colors.accent
                            }
                            UsageModelRow(
                                item = item,
                                barColor = barColor,
                                shape = shape,
                            )
                        }
                    }
                }

                // By Harness
                if (summary.byHarness.isNotEmpty()) {
                    item(key = "usage-harnesses-hdr") {
                        SkeinSectionHeader(
                            title = skeinString(SkeinStr.usage_section_harnesses),
                            count = summary.byHarness.size,
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        )
                    }
                    item(key = "usage-harnesses-group") {
                        val palette = tokens.identityPalette
                        SkeinSegmentedGroup(
                            count = summary.byHarness.size,
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        ) { idx, shape ->
                            val item = summary.byHarness[idx]
                            val barColor = if (palette.isNotEmpty()) {
                                palette[idx % palette.size]
                            } else {
                                colors.accent
                            }
                            UsageHarnessRow(
                                item = item,
                                barColor = barColor,
                                shape = shape,
                            )
                        }
                    }
                }

                // By Project
                if (summary.byProject.isNotEmpty()) {
                    item(key = "usage-projects-hdr") {
                        SkeinSectionHeader(
                            title = skeinString(SkeinStr.usage_section_projects),
                            count = summary.byProject.size,
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        )
                    }
                    item(key = "usage-projects-group") {
                        val palette = tokens.identityPalette
                        SkeinSegmentedGroup(
                            count = summary.byProject.size,
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        ) { idx, shape ->
                            val item = summary.byProject[idx]
                            val project = projectsById[item.projectId]
                            val barColor = if (palette.isNotEmpty()) {
                                palette[idx % palette.size]
                            } else {
                                colors.accent
                            }
                            UsageProjectRow(
                                item = item,
                                barColor = barColor,
                                shape = shape,
                                iconPngBase64 = project?.iconPngBase64.orEmpty(),
                                iconHash = project?.iconHash.orEmpty(),
                            )
                        }
                    }
                }

                // Recent Sessions
                if (summary.recentSessions.isNotEmpty()) {
                    item(key = "usage-sessions-hdr") {
                        SkeinSectionHeader(
                            title = skeinString(SkeinStr.usage_section_sessions),
                            count = summary.recentSessions.size,
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        )
                    }
                    item(key = "usage-sessions-group") {
                        SkeinSegmentedGroup(
                            count = summary.recentSessions.size,
                            modifier = Modifier.graphicsLayer { alpha = contentAlpha },
                        ) { idx, shape ->
                            val sess = summary.recentSessions[idx]
                            val canOpen = sess.sessionId.isNotBlank() && sess.sessionId in existingSessionIds
                            UsageRecentSessionRow(
                                item = sess,
                                canOpen = canOpen,
                                onOpen = { actions.onOpenThread(sess.sessionId) },
                                shape = shape,
                            )
                        }
                    }
                }
            }

            // Offline-only transparency footnote
            item(key = "usage-footnote") {
                Text(
                    text = skeinString(SkeinStr.usage_footnote),
                    style = MaterialTheme.typography.bodySmall,
                    color = colors.textMuted,
                    modifier = Modifier.padding(horizontal = 20.dp, vertical = 6.dp),
                )
            }
        }

        SkeinStatusBarScrim(scrolled = scrolled, color = SkeinTheme.paneCanvas)

        if (uiState.usageQuotasDrawerOpen) {
            UsageQuotasDrawerSheet(
                uiState = uiState,
                actions = actions,
                visibleQuotaEntries = visibleQuotaEntries,
                unsupportedQuotaHarnesses = unsupportedQuotaHarnesses,
                quotaPartition = quotaPartition,
                quotasRefreshing = quotasRefreshing,
                quotaNowEpochMs = quotaNowEpochMs,
                quotaRailExpanded = quotaRailExpanded,
                onToggleQuotaRailExpanded = { quotaRailExpanded = !quotaRailExpanded },
                onCopyLoginCommand = { cmd ->
                    clipboard.copyText("quota_login_cmd", cmd)
                    actions.onShowToast(
                        UiMessageSpec.StringKeySpec(SkeinStr.usage_quota_copied_cmd, listOf(cmd)),
                        SkeinToastTone.SUCCESS,
                    )
                },
                reducedMotion = reducedMotion,
            )
        }
    }
}

/**
 * Compact header trigger for the on-demand Subscription Quotas bottom sheet.
 * Wraps a `32.dp`-tall pill inside a `>=48.dp` accessible touch target and displays a subtle
 * `6.dp` status dot only when already-cached/live quota windows report warning or exhaustion.
 */
@Composable
private fun UsageQuotasDrawerButton(
    refreshing: Boolean,
    alertTone: String?,
    reducedMotion: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val interactionSource = remember { MutableInteractionSource() }
    val openCd = skeinString(SkeinStr.usage_quota_drawer_cd)

    Box(
        modifier = modifier
            .heightIn(min = 48.dp)
            .widthIn(min = 48.dp)
            .clip(CircleShape)
            .semantics { contentDescription = openCd }
            .clickable(
                interactionSource = interactionSource,
                indication = ripple(bounded = true),
                role = Role.Button,
                onClickLabel = openCd,
                onClick = onClick,
            ),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            modifier = Modifier.height(32.dp),
            shape = CircleShape,
            color = SkeinTheme.cardBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Row(
                modifier = Modifier.padding(horizontal = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                if (refreshing) {
                    if (reducedMotion) {
                        CircularProgressIndicator(
                            progress = { 1f / 3f },
                            modifier = Modifier.size(14.dp),
                            strokeWidth = 1.6.dp,
                            color = colors.activeControlTint,
                            trackColor = tokens.sliderTrackBg,
                        )
                    } else {
                        CircularProgressIndicator(
                            modifier = Modifier.size(14.dp),
                            strokeWidth = 1.6.dp,
                            color = colors.activeControlTint,
                            trackColor = tokens.sliderTrackBg,
                        )
                    }
                } else {
                    Icon(
                        imageVector = Icons.Outlined.DataUsage,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                }
                Text(
                    text = skeinString(SkeinStr.usage_quota_drawer_btn),
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Medium,
                    color = colors.text,
                    maxLines = 1,
                    softWrap = false,
                )
                val dotColor = when (alertTone) {
                    ProtocolConstants.QUOTA_WINDOW_EXHAUSTED -> tokens.statusFailed
                    ProtocolConstants.QUOTA_WINDOW_WARNING -> tokens.statusApproval
                    else -> null
                }
                if (dotColor != null) {
                    Box(
                        modifier = Modifier
                            .size(6.dp)
                            .clip(CircleShape)
                            .background(dotColor),
                    )
                }
            }
        }
    }
}

/**
 * On-demand Material 3 bottom sheet drawer presenting Subscription Quotas across connected hosts.
 * Uses deterministic bounded scrolling height so short and long quota lists both frame cleanly
 * without collapsing or overflowing off-screen.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun UsageQuotasDrawerSheet(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    visibleQuotaEntries: List<UsageQuotaEntry>,
    unsupportedQuotaHarnesses: List<String>,
    quotaPartition: UsageQuotaPartition,
    quotasRefreshing: Boolean,
    quotaNowEpochMs: Long,
    quotaRailExpanded: Boolean,
    onToggleQuotaRailExpanded: () -> Unit,
    onCopyLoginCommand: (String) -> Unit,
    reducedMotion: Boolean,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val refreshDesc = skeinString(SkeinStr.usage_quota_refresh_btn)
    val activeFilterSummary = remember(
        uiState.usageHarnessFilter,
        uiState.usageHostFilter,
        uiState.hosts,
    ) {
        buildList {
            if (uiState.usageHarnessFilter.isNotBlank()) {
                add(harnessShortName(uiState.usageHarnessFilter))
            }
            if (uiState.usageHostFilter.isNotBlank()) {
                val hostLabel = uiState.hosts
                    .firstOrNull { it.host.id == uiState.usageHostFilter }
                    ?.let { it.host.name.ifBlank { it.host.id } }
                    ?: uiState.usageHostFilter
                add(hostLabel)
            }
        }.joinToString(" · ")
    }

    ModalBottomSheet(
        onDismissRequest = actions.onCloseUsageQuotasDrawer,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding(),
        ) {
            // Sticky Sheet Header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 16.dp, end = 8.dp, bottom = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = skeinString(SkeinStr.usage_quota_section_title),
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = skeinString(SkeinStr.usage_quota_provenance),
                        style = MaterialTheme.typography.bodySmall,
                        color = colors.textMuted,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                IconButton(
                    onClick = actions.onRefreshUsageQuotas,
                    enabled = !uiState.isUsageRefreshLocked && !quotasRefreshing,
                    modifier = Modifier.size(48.dp),
                ) {
                    if (quotasRefreshing) {
                        if (reducedMotion) {
                            CircularProgressIndicator(
                                progress = { 1f / 3f },
                                modifier = Modifier
                                    .size(14.dp)
                                    .semantics { contentDescription = refreshDesc },
                                strokeWidth = 1.6.dp,
                                color = colors.activeControlTint,
                                trackColor = tokens.sliderTrackBg,
                            )
                        } else {
                            CircularProgressIndicator(
                                modifier = Modifier
                                    .size(14.dp)
                                    .semantics { contentDescription = refreshDesc },
                                strokeWidth = 1.6.dp,
                                color = colors.activeControlTint,
                                trackColor = tokens.sliderTrackBg,
                            )
                        }
                    } else {
                        Icon(
                            imageVector = Icons.Outlined.Refresh,
                            contentDescription = refreshDesc,
                            tint = if (!uiState.isUsageRefreshLocked) {
                                colors.textMuted
                            } else {
                                colors.textMuted.copy(alpha = 0.45f)
                            },
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }
                IconButton(
                    onClick = actions.onCloseUsageQuotasDrawer,
                    modifier = Modifier.size(48.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        tint = colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }
            HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

            // Active Filter Context Strip
            if (activeFilterSummary.isNotEmpty()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(colors.surfaceInset)
                        .heightIn(min = 48.dp)
                        .padding(start = 16.dp, end = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = skeinString(SkeinStr.usage_quota_filter_active, activeFilterSummary),
                        style = MaterialTheme.typography.bodySmall,
                        color = colors.textMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    TextButton(
                        onClick = {
                            if (uiState.usageHarnessFilter.isNotBlank()) {
                                actions.onSelectUsageHarness("")
                            }
                            if (uiState.usageHostFilter.isNotBlank()) {
                                actions.onSelectUsageHost("")
                            }
                        },
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                        modifier = Modifier.heightIn(min = 48.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.usage_quota_show_all),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            color = colors.activeControlTint,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
            }

            // Scrollable Sheet Body
            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .heightIn(max = 560.dp),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                val quotaError = uiState.usageQuotasError
                if (!quotaError.isNullOrBlank() && visibleQuotaEntries.isEmpty()) {
                    item(key = "usage-quotas-error") {
                        SkeinOutlinedCard(
                            modifier = Modifier.fillMaxWidth(),
                            containerColor = lerp(SkeinTheme.cardBg, tokens.statusFailed, 0.12f),
                            borderColor = tokens.statusFailed.copy(alpha = 0.45f),
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space2),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.usage_quota_error_prefix, quotaError),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.text,
                                    modifier = Modifier.weight(1f),
                                )
                                TextButton(
                                    onClick = actions.onRefreshUsageQuotas,
                                    enabled = !uiState.isUsageRefreshLocked && !quotasRefreshing,
                                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                    modifier = Modifier.heightIn(min = 48.dp),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.usage_quota_retry),
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        color = if (!uiState.isUsageRefreshLocked && !quotasRefreshing) {
                                            colors.activeControlTint
                                        } else {
                                            colors.textMuted
                                        },
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }
                    }
                } else if (uiState.usageQuotasLoading && visibleQuotaEntries.isEmpty() && unsupportedQuotaHarnesses.isEmpty()) {
                    item(key = "usage-quotas-loading") {
                        SkeinOutlinedCard(
                            modifier = Modifier.fillMaxWidth(),
                            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 16.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space3),
                            ) {
                                BraidedThinkingIndicator(
                                    color = colors.activeControlTint,
                                    modifier = Modifier.size(width = 18.dp, height = 12.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.usage_quota_loading),
                                    style = MaterialTheme.typography.bodyMedium,
                                    color = colors.textMuted,
                                )
                            }
                        }
                    }
                } else if (visibleQuotaEntries.isEmpty() && unsupportedQuotaHarnesses.isEmpty()) {
                    item(key = "usage-quotas-empty") {
                        SkeinOutlinedCard(
                            modifier = Modifier.fillMaxWidth(),
                            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 16.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.usage_quota_empty),
                                style = MaterialTheme.typography.bodyMedium,
                                color = colors.textMuted,
                            )
                        }
                    }
                }

                // Unified Quiet Ledger for all active quota entries
                if (quotaPartition.active.isNotEmpty()) {
                    item(key = "usage-quotas-ledger") {
                        SkeinOutlinedCard(
                            modifier = Modifier.fillMaxWidth(),
                            contentSpacing = 12.dp,
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                        ) {
                            quotaPartition.active.forEachIndexed { idx, entry ->
                                if (idx > 0) {
                                    HorizontalDivider(
                                        thickness = 0.5.dp,
                                        color = tokens.hairlineBorder,
                                    )
                                }
                                UsageQuotaLedgerEntry(
                                    entry = entry,
                                    showHostBadge = uiState.hosts.size > 1 && entry.hostName.isNotBlank(),
                                    nowEpochMs = quotaNowEpochMs,
                                    reducedMotion = reducedMotion,
                                )
                            }
                        }
                    }
                }

                // Compact Status Rail with Progressive Disclosure (auth_required / error with 0 windows)
                if (quotaPartition.rail.isNotEmpty()) {
                    item(key = "usage-quotas-rail") {
                        UsageQuotaStatusRailCard(
                            railEntries = quotaPartition.rail,
                            hasActiveEntries = quotaPartition.active.isNotEmpty(),
                            expanded = quotaRailExpanded,
                            onToggleExpanded = onToggleQuotaRailExpanded,
                            showHostBadge = uiState.hosts.size > 1,
                            retryEnabled = !uiState.isUsageRefreshLocked && !quotasRefreshing,
                            onRetry = actions.onRefreshUsageQuotas,
                            onCopyLoginCommand = onCopyLoginCommand,
                            reducedMotion = reducedMotion,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }

                // Explicit Notice Card when filtered directly to unsupported / unavailable harnesses
                if (quotaPartition.notices.isNotEmpty()) {
                    item(key = "usage-quotas-notices") {
                        UsageQuotaNoticesCard(
                            noticeEntries = quotaPartition.notices,
                            showHostBadge = uiState.hosts.size > 1,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }

                if (unsupportedQuotaHarnesses.isNotEmpty()) {
                    item(key = "usage-quotas-unsupported-footnote") {
                        val localeTag = LocalSkeinLocale.current
                        val separator = if (SkeinStringCatalog.isChineseLocale(localeTag)) "、" else ", "
                        val names = unsupportedQuotaHarnesses.joinToString(separator) { harnessShortName(it) }
                        Text(
                            text = skeinString(SkeinStr.usage_quota_unsupported_footnote, names),
                            style = MaterialTheme.typography.bodySmall,
                            color = colors.textMuted,
                            modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp),
                        )
                    }
                }
            }
        }
    }
}

/**
 * Header refresh action with a `48.dp` accessible touch target wrapping a fixed `32.dp` circular
 * visual footprint in both states, so the header never shifts when a refresh starts or finishes.
 */
@Composable
private fun UsageRefreshHeaderButton(
    loading: Boolean,
    enabled: Boolean,
    onRefresh: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val interactionSource = remember { MutableInteractionSource() }
    val refreshLabel = skeinString(SkeinStr.usage_action_refresh)
    val loadingDescription = skeinString(SkeinStr.usage_loading)

    Box(
        modifier = Modifier
            .size(48.dp)
            .then(
                if (!loading) {
                    Modifier
                        .clip(CircleShape)
                        .clickable(
                            enabled = enabled,
                            interactionSource = interactionSource,
                            indication = ripple(bounded = false, radius = 24.dp),
                            role = Role.Button,
                            onClickLabel = refreshLabel,
                            onClick = onRefresh,
                        )
                } else {
                    Modifier.semantics { contentDescription = loadingDescription }
                },
            ),
        contentAlignment = Alignment.Center,
    ) {
        if (!loading) {
            Box(
                modifier = Modifier
                    .size(32.dp)
                    .clip(CircleShape)
                    .background(if (enabled) tokens.secondaryBtnBg else tokens.secondaryBtnBg.copy(alpha = 0.5f)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Outlined.Refresh,
                    contentDescription = refreshLabel,
                    tint = if (enabled) colors.text else colors.text.copy(alpha = 0.45f),
                    modifier = Modifier.size(16.dp),
                )
            }
        } else {
            Box(
                modifier = Modifier
                    .size(32.dp)
                    .clip(CircleShape)
                    .background(tokens.secondaryBtnBg)
                    .border(0.75.dp, colors.activeControlTint.copy(alpha = 0.45f), CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                if (reducedMotion) {
                    CircularProgressIndicator(
                        progress = { 1f / 3f },
                        modifier = Modifier.size(16.dp),
                        strokeWidth = 1.8.dp,
                        color = colors.activeControlTint,
                        trackColor = tokens.sliderTrackBg,
                    )
                } else {
                    CircularProgressIndicator(
                        modifier = Modifier.size(16.dp),
                        strokeWidth = 1.8.dp,
                        color = colors.activeControlTint,
                        trackColor = tokens.sliderTrackBg,
                    )
                }
            }
        }
    }
}

@Composable
private fun UsageHeroKpiGrid(
    summary: UsageSummaryResult,
    modifier: Modifier = Modifier,
) {
    val totals = summary.totals
    val modelCount = summary.byModel.size
    BoxWithConstraints(modifier = modifier.fillMaxWidth()) {
        if (maxWidth >= 600.dp) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                SpendKpiCard(totals = totals, modifier = Modifier.weight(1f))
                TokensKpiCard(totals = totals, modifier = Modifier.weight(1f))
                ActivityKpiCard(totals = totals, modelCount = modelCount, modifier = Modifier.weight(1f))
            }
        } else {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    SpendKpiCard(totals = totals, modifier = Modifier.weight(1f))
                    ActivityKpiCard(totals = totals, modelCount = modelCount, modifier = Modifier.weight(1f))
                }
                TokensKpiCard(totals = totals, modifier = Modifier.fillMaxWidth())
            }
        }
    }
}

@Composable
private fun SpendKpiCard(
    totals: UsageTotals,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val safeCostUsd = totals.costUsd.finiteOrZero()
    val safeReportedUsd = totals.reportedCostUsd.finiteOrZero()
    val safeEstimatedUsd = totals.estimatedCostUsd.finiteOrZero()
    val overallCostSource = if (
        safeCostUsd <= 0.0 &&
        totals.unpricedTurns > 0L &&
        safeReportedUsd <= 0.0 &&
        safeEstimatedUsd <= 0.0
    ) {
        ProtocolConstants.USAGE_COST_SOURCE_UNKNOWN
    } else {
        ""
    }
    val costText = formatCostUsd(safeCostUsd, overallCostSource)
    val provenanceText = when {
        safeReportedUsd > 0.0 && safeEstimatedUsd > 0.0 -> skeinString(
            SkeinStr.usage_kpi_cost_reported_est,
            formatCostUsd(safeReportedUsd, ProtocolConstants.USAGE_COST_SOURCE_REPORTED),
            formatCostUsd(safeEstimatedUsd, ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED),
        )
        safeReportedUsd > 0.0 -> skeinString(SkeinStr.usage_kpi_cost_reported_only)
        safeEstimatedUsd > 0.0 -> skeinString(SkeinStr.usage_kpi_cost_estimated_only)
        else -> ""
    }

    SkeinOutlinedCard(
        modifier = modifier,
        contentSpacing = 6.dp,
        contentPadding = PaddingValues(14.dp),
    ) {
        Text(
            text = skeinString(SkeinStr.usage_kpi_cost_label),
            style = MaterialTheme.typography.labelMedium,
            color = colors.textMuted,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            text = costText,
            style = SkeinTypographyTokens.monoLarge.copy(
                fontSize = 21.sp,
                lineHeight = 26.sp,
                fontWeight = FontWeight.Bold,
                fontFeatureSettings = "tnum",
            ),
            color = colors.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        if (provenanceText.isNotEmpty()) {
            Text(
                text = provenanceText,
                style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
                color = colors.textMuted,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (totals.unpricedTurns > 0L) {
            SkeinPill(
                label = skeinString(SkeinStr.usage_kpi_cost_unpriced, totals.unpricedTurns),
                accentColor = tokens.statusApproval,
                monospace = true,
            )
        }
    }
}

@Composable
private fun TokensKpiCard(
    totals: UsageTotals,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val cachePct = computeCacheHitPercent(totals.cacheHitRate)

    SkeinOutlinedCard(
        modifier = modifier,
        contentSpacing = 6.dp,
        contentPadding = PaddingValues(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = skeinString(SkeinStr.usage_kpi_tokens_label),
                style = MaterialTheme.typography.labelMedium,
                color = colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (cachePct > 0) {
                SkeinPill(
                    label = skeinString(SkeinStr.usage_kpi_cache_rate, cachePct),
                    accentColor = tokens.statusDone,
                    monospace = true,
                )
            }
        }
        val localeTag = LocalSkeinLocale.current
        Text(
            text = formatCompactTokens(totals.totalTokens, localeTag),
            style = SkeinTypographyTokens.monoLarge.copy(
                fontSize = 21.sp,
                lineHeight = 26.sp,
                fontWeight = FontWeight.Bold,
                fontFeatureSettings = "tnum",
            ),
            color = colors.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            text = skeinString(
                SkeinStr.usage_kpi_tokens_breakdown,
                formatCompactTokens(totals.inputTokens, localeTag),
                formatCompactTokens(totals.outputTokens, localeTag),
                formatCompactTokens(totals.cachedTokens, localeTag),
            ),
            style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
            color = colors.textMuted,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun ActivityKpiCard(
    totals: UsageTotals,
    modelCount: Int,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors

    SkeinOutlinedCard(
        modifier = modifier,
        contentSpacing = 6.dp,
        contentPadding = PaddingValues(14.dp),
    ) {
        Text(
            text = skeinString(SkeinStr.usage_kpi_turns_label),
            style = MaterialTheme.typography.labelMedium,
            color = colors.textMuted,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            text = skeinString(SkeinStr.usage_kpi_turns_value, totals.turns),
            style = SkeinTypographyTokens.monoLarge.copy(
                fontSize = 21.sp,
                lineHeight = 26.sp,
                fontWeight = FontWeight.Bold,
                fontFeatureSettings = "tnum",
            ),
            color = colors.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            text = skeinString(SkeinStr.usage_kpi_sessions_models, totals.sessions, modelCount),
            style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
            color = colors.textMuted,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun UsageDailyChartCard(
    daily: List<UsageDailyPoint>,
    metric: String,
    onSelectMetric: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val isCost = metric == "cost"
    val values = remember(daily, isCost) {
        daily.map { pt ->
            if (isCost) {
                pt.costUsd.finiteOrZero().coerceAtLeast(0.0)
            } else {
                pt.totalTokens.coerceAtLeast(0L).toDouble()
            }
        }
    }
    val peakValue = (values.maxOrNull() ?: 0.0).finiteOrZero().coerceAtLeast(0.0)
    val localeTag = LocalSkeinLocale.current
    val peakFormatted = if (isCost) {
        formatCostUsd(peakValue)
    } else {
        formatCompactTokens(peakValue.toLong(), localeTag)
    }
    val barFillColor = if (isCost) tokens.statusDone else colors.accent
    val trackColor = tokens.sliderTrackBg
    val gridColor = tokens.hairlineBorder

    SkeinOutlinedCard(
        modifier = modifier.fillMaxWidth(),
        contentSpacing = 12.dp,
        contentPadding = PaddingValues(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = skeinString(SkeinStr.usage_chart_title),
                    style = MaterialTheme.typography.titleSmall,
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = skeinString(SkeinStr.usage_chart_peak_label, peakFormatted),
                    style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            SkeinSlidingPillBar(
                labels = listOf(
                    skeinString(SkeinStr.usage_chart_metric_tokens),
                    skeinString(SkeinStr.usage_chart_metric_cost),
                ),
                selectedIndex = if (isCost) 1 else 0,
                onSelect = { idx ->
                    onSelectMetric(if (idx == 1) "cost" else "tokens")
                },
                height = 28.dp,
                modifier = Modifier.width(136.dp),
            )
        }

        Canvas(
            modifier = Modifier
                .fillMaxWidth()
                .height(116.dp),
        ) {
            val w = size.width
            val h = size.height
            if (w <= 0f || h <= 0f || values.isEmpty()) return@Canvas

            val topPad = 4.dp.toPx()
            val chartH = (h - topPad).coerceAtLeast(1f)
            val strokePx = 0.75.dp.toPx()

            // Horizontal mid & base hairlines
            drawLine(
                color = gridColor.copy(alpha = 0.65f),
                start = Offset(0f, topPad + chartH * 0.5f),
                end = Offset(w, topPad + chartH * 0.5f),
                strokeWidth = strokePx,
            )
            drawLine(
                color = gridColor,
                start = Offset(0f, h - strokePx * 0.5f),
                end = Offset(w, h - strokePx * 0.5f),
                strokeWidth = strokePx,
            )

            val count = values.size
            val gapPx = if (count > 20) 2.dp.toPx() else 4.dp.toPx()
            val totalGaps = gapPx * (count - 1).coerceAtLeast(0)
            val rawBarW = ((w - totalGaps) / count.toFloat()).coerceAtLeast(2.dp.toPx())
            val barW = rawBarW.coerceAtMost(28.dp.toPx())
            val contentW = barW * count + totalGaps
            val startX = ((w - contentW) * 0.5f).coerceAtLeast(0f)
            val corner = CornerRadius(3.dp.toPx(), 3.dp.toPx())
            val minNonZeroH = 3.dp.toPx()

            values.forEachIndexed { idx, v ->
                val x = startX + idx * (barW + gapPx)
                // Subtle empty slot background
                drawRoundRect(
                    color = trackColor.copy(alpha = 0.45f),
                    topLeft = Offset(x, topPad),
                    size = Size(barW, chartH),
                    cornerRadius = corner,
                )
                if (v > 0.0 && peakValue > 0.0) {
                    val frac = (v / peakValue).finiteOrZero().coerceIn(0.0, 1.0).toFloat()
                    val barH = (chartH * frac).coerceIn(minNonZeroH.coerceAtMost(chartH), chartH)
                    val isPeak = v >= peakValue * 0.999
                    drawRoundRect(
                        color = if (isPeak) barFillColor else barFillColor.copy(alpha = 0.74f),
                        topLeft = Offset(x, topPad + (chartH - barH)),
                        size = Size(barW, barH),
                        cornerRadius = corner,
                    )
                }
            }
        }

        // Start / Mid / End date labels
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = formatShortDate(daily.first().date),
                style = SkeinTypographyTokens.monoSmall,
                color = colors.textMuted,
                maxLines = 1,
            )
            if (daily.size >= 3) {
                Text(
                    text = formatShortDate(daily[daily.size / 2].date),
                    style = SkeinTypographyTokens.monoSmall,
                    color = colors.textMuted,
                    maxLines = 1,
                )
            }
            if (daily.size >= 2) {
                Text(
                    text = formatShortDate(daily.last().date),
                    style = SkeinTypographyTokens.monoSmall,
                    color = colors.textMuted,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
private fun UsageModelRow(
    item: UsageModelBreakdown,
    barColor: Color,
    shape: androidx.compose.ui.graphics.Shape,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val title = item.displayName.ifBlank { item.model }.ifBlank { skeinString(SkeinStr.usage_model_unknown) }
    val brand = resolveUsageBrand(
        brand = item.brand,
        model = item.model,
        displayName = item.displayName,
        provider = item.provider,
        harness = item.harness,
    )

    SkeinSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(
                modifier = Modifier
                    .padding(top = 2.dp)
                    .size(28.dp)
                    .clip(RoundedCornerShape(7.dp))
                    .background(colors.surfaceInset),
                contentAlignment = Alignment.Center,
            ) {
                BrandLogo(
                    brand = brand,
                    size = 16.dp,
                )
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = title,
                        style = MaterialTheme.typography.titleSmall,
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (item.harness.isNotBlank()) {
                        Surface(
                            shape = RoundedCornerShape(6.dp),
                            color = colors.surfaceInset,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            Text(
                                text = harnessShortName(item.harness),
                                style = SkeinTypographyTokens.monoSmall.copy(fontSize = 10.sp),
                                color = colors.textMuted,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                            )
                        }
                    }
                }

                UsageShareBar(
                    share = item.tokenShare,
                    fillColor = barColor,
                )

                val localeTag = LocalSkeinLocale.current
                val baseModelMeta = skeinString(
                    SkeinStr.usage_model_meta,
                    item.turns,
                    formatCompactTokens(item.inputTokens, localeTag),
                    formatCompactTokens(item.outputTokens, localeTag),
                )
                val rateLabel = formatModelRatePerMtok(item.inputPricePerMtok, item.outputPricePerMtok, localeTag)
                val modelMetaText = if (rateLabel.isNotBlank()) {
                    "$baseModelMeta · $rateLabel"
                } else {
                    baseModelMeta
                }
                Text(
                    text = modelMetaText,
                    style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
                    color = colors.textMuted,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )

                if (item.cachedTokens > 0L || item.reasoningTokens > 0L) {
                    Text(
                        text = skeinString(
                            SkeinStr.usage_model_cache_meta,
                            formatCompactTokens(item.cachedTokens, localeTag),
                            formatCompactTokens(item.reasoningTokens, localeTag),
                        ),
                        style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
                        color = tokens.mutedFileText,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            UsageRightMetricsColumn(
                totalTokens = item.totalTokens,
                costUsd = item.costUsd,
                costSource = item.costSource,
            )
        }
    }
}

@Composable
private fun UsageHarnessRow(
    item: UsageHarnessBreakdown,
    barColor: Color,
    shape: androidx.compose.ui.graphics.Shape,
) {
    val colors = SkeinTheme.colors
    SkeinSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(28.dp)
                    .clip(RoundedCornerShape(7.dp))
                    .background(colors.surfaceInset),
                contentAlignment = Alignment.Center,
            ) {
                BrandLogo(
                    brand = resolveHarnessBrand(item.harness),
                    size = 16.dp,
                )
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = harnessShortName(item.harness),
                    style = MaterialTheme.typography.titleSmall,
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                UsageShareBar(
                    share = item.tokenShare,
                    fillColor = barColor,
                )
                Text(
                    text = skeinString(SkeinStr.usage_harness_meta, item.turns, item.sessions),
                    style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            UsageRightMetricsColumn(
                totalTokens = item.totalTokens,
                costUsd = item.costUsd,
                costSource = "",
            )
        }
    }
}

@Composable
private fun UsageProjectRow(
    item: UsageProjectBreakdown,
    barColor: Color,
    shape: androidx.compose.ui.graphics.Shape,
    iconPngBase64: String = "",
    iconHash: String = "",
) {
    val colors = SkeinTheme.colors
    val label = item.projectName.ifBlank { item.projectId }.ifBlank { skeinString(SkeinStr.usage_project_unknown) }

    SkeinSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            SkeinProjectTile(
                name = label,
                size = 28.dp,
                iconPngBase64 = iconPngBase64,
                iconHash = iconHash,
            )

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = label,
                    style = MaterialTheme.typography.titleSmall,
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                UsageShareBar(
                    share = item.tokenShare,
                    fillColor = barColor,
                )
                Text(
                    text = skeinString(SkeinStr.usage_harness_meta, item.turns, item.sessions),
                    style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            UsageRightMetricsColumn(
                totalTokens = item.totalTokens,
                costUsd = item.costUsd,
                costSource = "",
            )
        }
    }
}

@Composable
private fun UsageRecentSessionRow(
    item: UsageRecentSession,
    canOpen: Boolean,
    onOpen: () -> Unit,
    shape: androidx.compose.ui.graphics.Shape,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val title = item.title.ifBlank { item.sessionId }
    val modelOrHarness = item.model.ifBlank { harnessShortName(item.harness) }
    val brand = resolveUsageBrand(
        brand = item.brand,
        model = item.model,
        harness = item.harness,
    )

    SkeinSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
        onClick = if (canOpen) onOpen else null,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(28.dp)
                    .clip(RoundedCornerShape(7.dp))
                    .background(colors.surfaceInset),
                contentAlignment = Alignment.Center,
            ) {
                BrandLogo(
                    brand = brand,
                    size = 16.dp,
                )
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = title,
                    style = MaterialTheme.typography.titleSmall,
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val baseMeta = skeinString(SkeinStr.usage_session_meta, modelOrHarness, item.turns)
                val fullMeta = if (item.projectName.isNotBlank()) {
                    "${item.projectName} · $baseMeta"
                } else {
                    baseMeta
                }
                Text(
                    text = fullMeta,
                    style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
                    color = tokens.mutedFileText,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            UsageRightMetricsColumn(
                totalTokens = item.totalTokens,
                costUsd = item.costUsd,
                costSource = item.costSource,
            )

            if (canOpen) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(18.dp),
                )
            }
        }
    }
}

@Composable
private fun UsageRightMetricsColumn(
    totalTokens: Long,
    costUsd: Double,
    costSource: String,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val normalizedSource = costSource.trim().lowercase()
    val costText = if (
        costUsd <= 0.0 && normalizedSource == ProtocolConstants.USAGE_COST_SOURCE_UNKNOWN
    ) {
        skeinString(SkeinStr.usage_cost_badge_unpriced)
    } else {
        formatCostUsd(costUsd, normalizedSource)
    }
    val badgeLabel = when (normalizedSource) {
        ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED -> skeinString(SkeinStr.usage_cost_badge_est)
        ProtocolConstants.USAGE_COST_SOURCE_MIXED -> skeinString(SkeinStr.usage_cost_badge_mixed)
        else -> null
    }

    Column(
        horizontalAlignment = Alignment.End,
        verticalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        val localeTag = LocalSkeinLocale.current
        Text(
            text = formatCompactTokens(totalTokens, localeTag),
            style = SkeinTypographyTokens.monoSmall.copy(
                fontWeight = FontWeight.SemiBold,
                fontFeatureSettings = "tnum",
            ),
            color = colors.text,
            maxLines = 1,
            softWrap = false,
        )
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space1),
        ) {
            if (badgeLabel != null) {
                Surface(
                    shape = CircleShape,
                    color = lerp(colors.surfaceInset, tokens.statusApproval, 0.14f),
                ) {
                    Text(
                        text = badgeLabel,
                        style = SkeinTypographyTokens.monoSmall.copy(fontSize = 9.5.sp),
                        color = tokens.statusApproval,
                        maxLines = 1,
                        softWrap = false,
                        modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                    )
                }
            }
            Text(
                text = costText,
                style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
                color = colors.textMuted,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun NeutralQuotaChip(
    label: String,
    monospace: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        shape = CircleShape,
        color = colors.surfaceInset,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Text(
            text = label,
            style = if (monospace) {
                SkeinTypographyTokens.monoSmall.copy(
                    fontSize = 10.5.sp,
                    fontFeatureSettings = "tnum",
                )
            } else {
                MaterialTheme.typography.labelSmall.copy(fontWeight = FontWeight.Medium)
            },
            color = tokens.statusMuted,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp),
        )
    }
}

@Composable
private fun UsageQuotaLedgerEntry(
    entry: UsageQuotaEntry,
    showHostBadge: Boolean,
    nowEpochMs: Long,
    reducedMotion: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    val normalizedStatus = entry.status.trim().lowercase()
    val resolvedName = entry.displayName.ifBlank { HarnessRegistry.quotaDisplayName(entry.harness) }
    val brandId = resolveUsageBrand(
        brand = entry.brand,
        provider = entry.provider,
        harness = entry.harness,
    )
    val effectiveWindows = remember(entry.windows, entry.fetchedAt, nowEpochMs) {
        applyElapsedQuotaResets(
            windows = entry.windows,
            fetchedAtIso = entry.fetchedAt,
            nowEpochMs = nowEpochMs,
        )
    }
    val fetchedMs = remember(entry.fetchedAt) {
        entry.fetchedAt?.let { IsoTimeParser.parseEpochMillis(it) }
    }
    val relativeAge = formatQuotaRelativeAge(
        fetchedAtIso = entry.fetchedAt,
        nowEpochMs = nowEpochMs,
        localeTag = localeTag,
    )
    val isLiveFresh = entry.source.trim().lowercase() == ProtocolConstants.QUOTA_SOURCE_CODEX_LIVE &&
        normalizedStatus == ProtocolConstants.QUOTA_STATUS_READY &&
        fetchedMs != null &&
        (nowEpochMs - fetchedMs) < 60_000L

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // Engine Header Row: BrandLogo, display name, neutral Plan chip, masked account/host subline, single freshness indicator
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            BrandLogo(brand = brandId, size = 18.dp)
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = resolvedName,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (entry.plan.isNotBlank()) {
                        NeutralQuotaChip(label = entry.plan)
                    }
                }
                val metaParts = buildList {
                    if (entry.accountLabel.isNotBlank()) add(entry.accountLabel)
                    if (showHostBadge) add(entry.hostName)
                }
                if (metaParts.isNotEmpty()) {
                    Text(
                        text = metaParts.joinToString(" · "),
                        style = SkeinTypographyTokens.monoSmall,
                        color = colors.textMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            when {
                entry.refreshing -> {
                    if (reducedMotion) {
                        CircularProgressIndicator(
                            progress = { 1f / 3f },
                            modifier = Modifier.size(14.dp),
                            strokeWidth = 1.6.dp,
                            color = colors.activeControlTint,
                            trackColor = tokens.sliderTrackBg,
                        )
                    } else {
                        CircularProgressIndicator(
                            modifier = Modifier.size(14.dp),
                            strokeWidth = 1.6.dp,
                            color = colors.activeControlTint,
                            trackColor = tokens.sliderTrackBg,
                        )
                    }
                }
                entry.stale || normalizedStatus == ProtocolConstants.QUOTA_STATUS_STALE -> {
                    val staleLabel = if (relativeAge.isNotEmpty()) {
                        skeinString(SkeinStr.usage_quota_stale_with_age, relativeAge)
                    } else {
                        skeinString(SkeinStr.usage_quota_stale_badge)
                    }
                    Text(
                        text = staleLabel,
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontWeight = FontWeight.Medium,
                            fontFeatureSettings = "tnum",
                        ),
                        color = tokens.statusApproval,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                isLiveFresh -> {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        Box(
                            modifier = Modifier
                                .size(6.dp)
                                .clip(CircleShape)
                                .background(tokens.statusDone),
                        )
                        Text(
                            text = skeinString(SkeinStr.usage_quota_live_badge),
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontWeight = FontWeight.SemiBold,
                            ),
                            color = tokens.statusDone,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
                relativeAge.isNotEmpty() -> {
                    Text(
                        text = relativeAge,
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontFeatureSettings = "tnum",
                        ),
                        color = colors.textMuted,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }

        // Body
        if (normalizedStatus == ProtocolConstants.QUOTA_STATUS_LOADING && effectiveWindows.isEmpty()) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                BraidedThinkingIndicator(
                    color = colors.activeControlTint,
                    modifier = Modifier.size(width = 16.dp, height = 10.dp),
                )
                Text(
                    text = skeinString(SkeinStr.usage_quota_loading),
                    style = MaterialTheme.typography.bodySmall,
                    color = colors.textMuted,
                )
            }
        } else {
            if (entry.readError.isNotBlank()) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(8.dp),
                    color = lerp(colors.surfaceInset, tokens.statusApproval, 0.14f),
                    border = BorderStroke(0.5.dp, tokens.statusApproval.copy(alpha = 0.35f)),
                ) {
                    Text(
                        text = skeinString(SkeinStr.usage_quota_stale_read_error, entry.readError),
                        style = MaterialTheme.typography.bodySmall,
                        color = colors.text,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                    )
                }
            }

            if (effectiveWindows.isEmpty()) {
                Text(
                    text = skeinString(SkeinStr.usage_quota_empty_windows),
                    style = MaterialTheme.typography.bodySmall,
                    color = colors.textMuted,
                )
            } else {
                val groupedWindows = remember(effectiveWindows) {
                    effectiveWindows.groupBy { it.group.trim() }.entries.toList()
                }
                val hasNamedGroups = groupedWindows.any { it.key.isNotEmpty() }

                BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                    val isWide = maxWidth >= 600.dp
                    if (!isWide) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            groupedWindows.forEach { (groupName, groupWindows) ->
                                UsageQuotaWindowGroupColumn(
                                    groupName = groupName,
                                    windows = groupWindows,
                                    nowEpochMs = nowEpochMs,
                                    localeTag = localeTag,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                        }
                    } else if (hasNamedGroups) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(14.dp),
                        ) {
                            groupedWindows.chunked(2).forEach { pair ->
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(20.dp),
                                    verticalAlignment = Alignment.Top,
                                ) {
                                    pair.forEach { (groupName, groupWindows) ->
                                        UsageQuotaWindowGroupColumn(
                                            groupName = groupName,
                                            windows = groupWindows,
                                            nowEpochMs = nowEpochMs,
                                            localeTag = localeTag,
                                            modifier = Modifier.weight(1f),
                                        )
                                    }
                                    if (pair.size == 1) {
                                        Spacer(Modifier.weight(1f))
                                    }
                                }
                            }
                        }
                    } else {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            effectiveWindows.chunked(2).forEach { pair ->
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(20.dp),
                                    verticalAlignment = Alignment.Top,
                                ) {
                                    pair.forEach { window ->
                                        UsageQuotaWindowRow(
                                            window = window,
                                            nowEpochMs = nowEpochMs,
                                            localeTag = localeTag,
                                            modifier = Modifier.weight(1f),
                                        )
                                    }
                                    if (pair.size == 1) {
                                        Spacer(Modifier.weight(1f))
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Calm neutral footer chips (credits / reset credits)
            val hasCredits = entry.creditsUnlimited ||
                entry.creditsBalance.isNotBlank() ||
                entry.resetCreditsAvailable > 0L
            if (hasCredits) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (entry.creditsUnlimited) {
                        NeutralQuotaChip(
                            label = skeinString(SkeinStr.usage_quota_credits_unlimited),
                        )
                    } else if (entry.creditsBalance.isNotBlank()) {
                        NeutralQuotaChip(
                            label = skeinString(SkeinStr.usage_quota_credits_balance, entry.creditsBalance),
                            monospace = true,
                        )
                    }
                    if (entry.resetCreditsAvailable > 0L) {
                        NeutralQuotaChip(
                            label = skeinString(SkeinStr.usage_quota_reset_credits, entry.resetCreditsAvailable),
                            monospace = true,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun UsageQuotaWindowGroupColumn(
    groupName: String,
    windows: List<UsageQuotaWindow>,
    nowEpochMs: Long,
    localeTag: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    Column(
        modifier = modifier,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (groupName.isNotEmpty()) {
            Text(
                text = resolveQuotaGroupLabel(groupName, localeTag),
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.SemiBold,
                color = colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        windows.forEach { window ->
            UsageQuotaWindowRow(
                window = window,
                nowEpochMs = nowEpochMs,
                localeTag = localeTag,
            )
        }
    }
}

@Composable
private fun UsageQuotaStatusRailCard(
    railEntries: List<UsageQuotaEntry>,
    hasActiveEntries: Boolean,
    expanded: Boolean,
    onToggleExpanded: () -> Unit,
    showHostBadge: Boolean,
    retryEnabled: Boolean,
    onRetry: () -> Unit,
    onCopyLoginCommand: (String) -> Unit,
    reducedMotion: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val showRows = !hasActiveEntries || expanded
    val chevronRotation by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "quota-rail-chevron",
    )

    SkeinOutlinedCard(
        modifier = modifier,
        contentSpacing = 0.dp,
        contentPadding = PaddingValues(0.dp),
    ) {
        if (hasActiveEntries) {
            val summaryText = if (railEntries.size == 1) {
                skeinString(SkeinStr.usage_quota_rail_collapsed_one)
            } else {
                skeinString(SkeinStr.usage_quota_rail_collapsed, railEntries.size)
            }
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 48.dp)
                    .clickable(
                        role = Role.Button,
                        onClick = onToggleExpanded,
                    )
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = summaryText,
                    style = MaterialTheme.typography.bodySmall,
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = Icons.Outlined.KeyboardArrowDown,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier
                        .size(18.dp)
                        .rotate(chevronRotation),
                )
            }
        }

        if (showRows) {
            railEntries.forEachIndexed { idx, entry ->
                if (hasActiveEntries || idx > 0) {
                    HorizontalDivider(
                        thickness = 0.5.dp,
                        color = tokens.hairlineBorder,
                    )
                }
                val normalizedStatus = entry.status.trim().lowercase()
                val resolvedName = entry.displayName.ifBlank { HarnessRegistry.quotaDisplayName(entry.harness) }
                val brandId = resolveUsageBrand(
                    brand = entry.brand,
                    provider = entry.provider,
                    harness = entry.harness,
                )
                if (normalizedStatus == ProtocolConstants.QUOTA_STATUS_AUTH_REQUIRED) {
                    val loginCmd = quotaAuthLoginCommand(entry.harness)
                    val copyDesc = if (loginCmd.isNotEmpty()) {
                        skeinString(SkeinStr.usage_quota_copy_cmd, loginCmd)
                    } else {
                        null
                    }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 52.dp)
                            .then(
                                if (loginCmd.isNotEmpty()) {
                                    Modifier.clickable(
                                        role = Role.Button,
                                        onClickLabel = copyDesc,
                                        onClick = { onCopyLoginCommand(loginCmd) },
                                    )
                                } else {
                                    Modifier
                                },
                            )
                            .padding(horizontal = 14.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        BrandLogo(
                            brand = brandId,
                            size = 16.dp,
                            modifier = Modifier.alpha(0.75f),
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(1.dp),
                        ) {
                            Text(
                                text = resolvedName,
                                style = MaterialTheme.typography.bodyMedium,
                                fontWeight = FontWeight.Medium,
                                color = colors.text,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            val statusSubline = buildList {
                                add(skeinString(SkeinStr.usage_quota_status_not_signed_in))
                                if (showHostBadge && entry.hostName.isNotBlank()) add(entry.hostName)
                            }.joinToString(" · ")
                            Text(
                                text = statusSubline,
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (loginCmd.isNotEmpty()) {
                            Surface(
                                shape = RoundedCornerShape(6.dp),
                                color = colors.surfaceInset,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 5.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                                ) {
                                    Text(
                                        text = loginCmd,
                                        style = SkeinTypographyTokens.monoSmall,
                                        color = colors.text,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                    Icon(
                                        imageVector = Icons.Outlined.ContentCopy,
                                        contentDescription = copyDesc,
                                        tint = colors.textMuted,
                                        modifier = Modifier.size(13.dp),
                                    )
                                }
                            }
                        }
                    }
                } else {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 48.dp)
                            .padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        BrandLogo(
                            brand = brandId,
                            size = 16.dp,
                            modifier = Modifier.alpha(0.75f),
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(1.dp),
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Text(
                                    text = resolvedName,
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = FontWeight.Medium,
                                    color = colors.text,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f, fill = false),
                                )
                                if (showHostBadge && entry.hostName.isNotBlank()) {
                                    Text(
                                        text = entry.hostName,
                                        style = SkeinTypographyTokens.monoSmall,
                                        color = colors.textMuted,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                            Text(
                                text = skeinString(SkeinStr.usage_quota_status_error),
                                style = MaterialTheme.typography.bodySmall,
                                color = tokens.statusFailed,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        TextButton(
                            onClick = onRetry,
                            enabled = retryEnabled,
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                            modifier = Modifier.heightIn(min = 48.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.usage_quota_retry),
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = FontWeight.SemiBold,
                                color = if (retryEnabled) colors.activeControlTint else colors.textMuted,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun UsageQuotaNoticesCard(
    noticeEntries: List<UsageQuotaEntry>,
    showHostBadge: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    SkeinOutlinedCard(
        modifier = modifier,
        contentSpacing = 12.dp,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
    ) {
        noticeEntries.forEachIndexed { idx, entry ->
            if (idx > 0) {
                HorizontalDivider(
                    thickness = 0.5.dp,
                    color = tokens.hairlineBorder,
                )
            }
            val normalizedStatus = entry.status.trim().lowercase()
            val resolvedName = entry.displayName.ifBlank { HarnessRegistry.quotaDisplayName(entry.harness) }
            val brandId = resolveUsageBrand(
                brand = entry.brand,
                provider = entry.provider,
                harness = entry.harness,
            )
            val isUnavailable = normalizedStatus == ProtocolConstants.QUOTA_STATUS_UNAVAILABLE
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    BrandLogo(
                        brand = brandId,
                        size = 16.dp,
                        modifier = Modifier.alpha(0.75f),
                    )
                    Text(
                        text = resolvedName,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    if (showHostBadge && entry.hostName.isNotBlank()) {
                        Text(
                            text = entry.hostName,
                            style = SkeinTypographyTokens.monoSmall,
                            color = colors.textMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    NeutralQuotaChip(
                        label = skeinString(
                            if (isUnavailable) {
                                SkeinStr.usage_quota_status_unavailable
                            } else {
                                SkeinStr.usage_quota_status_unsupported
                            },
                        ),
                    )
                }
                Text(
                    text = skeinString(
                        if (isUnavailable) {
                            SkeinStr.usage_quota_unavailable_body
                        } else {
                            SkeinStr.usage_quota_unsupported_body
                        },
                        resolvedName,
                    ),
                    style = MaterialTheme.typography.bodySmall,
                    color = colors.textMuted,
                )
            }
        }
    }
}

@Composable
private fun UsageQuotaWindowRow(
    window: UsageQuotaWindow,
    nowEpochMs: Long,
    localeTag: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val rawStatus = window.status.trim().lowercase()
    val isResetPending = rawStatus == ProtocolConstants.QUOTA_WINDOW_RESET_PENDING ||
        !window.notReadSince.isNullOrBlank()
    val remainingPct = resolveQuotaRemainingPercent(window, isResetPending)
    val effectiveStatus = when {
        isResetPending -> ProtocolConstants.QUOTA_WINDOW_RESET_PENDING
        rawStatus.isNotEmpty() -> rawStatus
        !window.hasPercent -> ProtocolConstants.QUOTA_WINDOW_UNKNOWN
        remainingPct <= 0.0 -> ProtocolConstants.QUOTA_WINDOW_EXHAUSTED
        remainingPct <= 20.0 -> ProtocolConstants.QUOTA_WINDOW_WARNING
        else -> ProtocolConstants.QUOTA_WINDOW_OK
    }
    val fillColor = when (effectiveStatus) {
        ProtocolConstants.QUOTA_WINDOW_EXHAUSTED -> tokens.statusFailed
        ProtocolConstants.QUOTA_WINDOW_WARNING -> tokens.statusApproval
        ProtocolConstants.QUOTA_WINDOW_OK -> tokens.statusDone
        else -> tokens.statusMuted
    }
    val windowLabel = resolveQuotaWindowLabel(window)

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        // Top line: window label on left, two-tone numeric hierarchy on right
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .semantics(mergeDescendants = true) {},
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = windowLabel,
                style = MaterialTheme.typography.bodySmall,
                fontWeight = FontWeight.Medium,
                color = colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            when {
                isResetPending -> {
                    Text(
                        text = skeinString(SkeinStr.usage_quota_reset_pending),
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontWeight = FontWeight.SemiBold,
                        ),
                        color = tokens.statusApproval,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                window.unlimited -> {
                    Text(
                        text = skeinString(SkeinStr.usage_quota_unlimited),
                        style = MaterialTheme.typography.bodySmall.copy(
                            fontWeight = FontWeight.SemiBold,
                        ),
                        color = tokens.statusDone,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                window.hasPercent && effectiveStatus == ProtocolConstants.QUOTA_WINDOW_EXHAUSTED -> {
                    Text(
                        text = skeinString(SkeinStr.usage_quota_exhausted),
                        style = MaterialTheme.typography.bodySmall.copy(
                            fontWeight = FontWeight.SemiBold,
                        ),
                        color = tokens.statusFailed,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                window.hasPercent -> {
                    val numCol = if (effectiveStatus == ProtocolConstants.QUOTA_WINDOW_WARNING) {
                        tokens.statusApproval
                    } else {
                        colors.text
                    }
                    val pctText = "${formatQuotaPercentNumber(remainingPct)}%"
                    val unitText = skeinString(SkeinStr.usage_quota_unit_left)
                    val isZh = SkeinStringCatalog.isChineseLocale(localeTag)
                    val pctStyle = SkeinTypographyTokens.monoSmall.copy(
                        fontSize = 15.sp,
                        lineHeight = 18.sp,
                        fontWeight = FontWeight.SemiBold,
                        fontFeatureSettings = "tnum",
                    )
                    val unitStyle = MaterialTheme.typography.labelSmall.copy(
                        fontSize = 11.sp,
                        lineHeight = 14.sp,
                        fontWeight = FontWeight.Normal,
                    )
                    if (isZh) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Text(
                                text = unitText,
                                style = unitStyle,
                                color = colors.textMuted,
                                maxLines = 1,
                                softWrap = false,
                            )
                            Text(
                                text = pctText,
                                style = pctStyle,
                                color = numCol,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    } else {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Text(
                                text = pctText,
                                style = pctStyle,
                                color = numCol,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier.alignByBaseline(),
                            )
                            Text(
                                text = unitText,
                                style = unitStyle,
                                color = colors.textMuted,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier.alignByBaseline(),
                            )
                        }
                    }
                }
                window.displayText.isNotBlank() -> {
                    Text(
                        text = window.displayText,
                        style = MaterialTheme.typography.bodySmall.copy(
                            fontWeight = FontWeight.SemiBold,
                            fontFeatureSettings = "tnum",
                        ),
                        color = colors.text,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                else -> {
                    Text(
                        text = "—",
                        style = MaterialTheme.typography.bodySmall,
                        color = colors.textMuted,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }

        // Honest 4.dp progress bar: ONLY when window has a percentage and is neither reset_pending nor unlimited
        if (window.hasPercent && !isResetPending && !window.unlimited) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(4.dp)
                    .clip(CircleShape)
                    .background(tokens.sliderTrackBg),
            ) {
                if (remainingPct > 0.0) {
                    val fraction = (remainingPct / 100.0).toFloat().coerceIn(0.02f, 1f)
                    Box(
                        modifier = Modifier
                            .fillMaxWidth(fraction)
                            .fillMaxHeight()
                            .clip(CircleShape)
                            .background(fillColor),
                    )
                }
            }
        }

        // Line 3: Reset countdown ONLY (never leaks raw window.note)
        if (!isResetPending) {
            val countdown = formatQuotaResetCountdown(
                resetsAtIso = window.resetsAt,
                nowEpochMs = nowEpochMs,
                localeTag = localeTag,
            )
            if (countdown.isNotEmpty()) {
                Text(
                    text = skeinString(SkeinStr.usage_quota_reset_in, countdown),
                    style = SkeinTypographyTokens.monoSmall.copy(
                        fontSize = 11.sp,
                        lineHeight = 14.sp,
                        fontFeatureSettings = "tnum",
                    ),
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun resolveQuotaWindowLabel(window: UsageQuotaWindow): String {
    val label = window.label.trim()
    val lower = label.lowercase()
    val kind = window.windowKind.trim().lowercase()
    return when {
        kind == ProtocolConstants.QUOTA_WINDOW_KIND_5H &&
            (label.isEmpty() || lower == "5h" || lower == "5-hour" || lower == "5 hour") ->
            skeinString(SkeinStr.usage_quota_window_5h)
        kind == ProtocolConstants.QUOTA_WINDOW_KIND_WEEKLY &&
            (label.isEmpty() || lower == "weekly" || lower == "week" || lower == "7d" || lower == "7-day" || lower == "7 day") ->
            skeinString(SkeinStr.usage_quota_window_weekly)
        kind == ProtocolConstants.QUOTA_WINDOW_KIND_MONTHLY &&
            (label.isEmpty() || lower == "monthly" || lower == "month" || lower == "30d") ->
            skeinString(SkeinStr.usage_quota_window_monthly)
        kind == ProtocolConstants.QUOTA_WINDOW_KIND_SPEND &&
            (label.isEmpty() || lower == "spend" || lower == "spending" || lower == "spending limit" || lower == "monthly spend") ->
            skeinString(SkeinStr.usage_quota_window_spend)
        label.isNotEmpty() -> label
        else -> kind.ifEmpty { "—" }
    }
}

@Composable
private fun UsageShareBar(
    share: Double,
    fillColor: Color,
    modifier: Modifier = Modifier,
) {
    val fraction = share.finiteOrZero().coerceIn(0.0, 1.0).toFloat()
    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(4.dp)
            .clip(CircleShape)
            .background(SkeinTheme.tokens.sliderTrackBg),
    ) {
        if (fraction > 0f) {
            Box(
                modifier = Modifier
                    .fillMaxWidth(fraction.coerceAtLeast(0.02f))
                    .fillMaxHeight()
                    .clip(CircleShape)
                    .background(fillColor),
            )
        }
    }
}

private fun formatShortDate(date: String): String {
    val trimmed = date.trim()
    return if (trimmed.length >= 10 && trimmed[4] == '-' && trimmed[7] == '-') {
        trimmed.substring(5, 10)
    } else {
        trimmed
    }
}

internal fun resolveUsageBrand(
    brand: String,
    model: String = "",
    displayName: String = "",
    provider: String = "",
    harness: String = "",
): SkeinBrandId {
    val explicit = resolveBrandById(brand)
    return explicit ?: resolveModelBrand(
        modelId = model,
        displayName = displayName,
        provider = provider,
        harness = harness,
    )
}
