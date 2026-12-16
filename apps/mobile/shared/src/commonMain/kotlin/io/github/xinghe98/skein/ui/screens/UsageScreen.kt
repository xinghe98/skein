package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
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
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.UsageDailyPoint
import io.github.xinghe98.skein.protocol.UsageHarnessBreakdown
import io.github.xinghe98.skein.protocol.UsageModelBreakdown
import io.github.xinghe98.skein.protocol.UsageProjectBreakdown
import io.github.xinghe98.skein.protocol.UsageRecentSession
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.protocol.UsageTotals
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinBrandId
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinScreenHeader
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinStatusBarScrim
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.resolveModelBrand
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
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

private val UsageHarnessOptions = listOf(
    "" to SkeinStr.usage_filter_all_harnesses,
    ProtocolConstants.HARNESS_CODEX to SkeinStr.harness_codex,
    ProtocolConstants.HARNESS_OMP to SkeinStr.harness_omp,
    ProtocolConstants.HARNESS_OPENCODE to SkeinStr.harness_opencode,
    ProtocolConstants.HARNESS_AGY to SkeinStr.harness_agy,
    ProtocolConstants.HARNESS_DROID to SkeinStr.harness_droid,
)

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
    val selectedRangeIdx = UsageRangeOptions
        .indexOfFirst { it.first == uiState.usageRange }
        .let { if (it >= 0) it else 2 }

    val listState = rememberLazyListState()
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
                bottom = SkeinFloatingChromeBottomPadding + bottomInset,
            ),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            item(key = "usage-header") {
                SkeinScreenHeader(
                    title = skeinString(SkeinStr.usage_title),
                    subtitle = skeinString(SkeinStr.usage_subtitle),
                    actions = {
                        UsageRefreshHeaderButton(
                            loading = uiState.usageLoading,
                            enabled = !uiState.isUsageRefreshLocked,
                            onRefresh = actions.onRefreshUsage,
                        )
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
                LazyRow(
                    modifier = Modifier.fillMaxWidth(),
                    contentPadding = PaddingValues(horizontal = 16.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    items(UsageHarnessOptions, key = { (kind, _) -> "harness:$kind" }) { (kind, labelKey) ->
                        SkeinActionPill(
                            label = skeinString(labelKey),
                            selected = uiState.usageHarnessFilter == kind,
                            onClick = { actions.onSelectUsageHarness(kind) },
                            leadingContent = if (kind.isNotEmpty()) {
                                {
                                    BrandLogo(
                                        brand = resolveHarnessBrand(kind),
                                        size = 13.dp,
                                    )
                                }
                            } else {
                                null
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
    }
}

/**
 * Header refresh action with a fixed `32.dp` circular footprint in both states:
 * the icon button at rest and an in-place progress spinner while loading, so
 * the header never shifts when a refresh starts or finishes.
 */
@Composable
private fun UsageRefreshHeaderButton(
    loading: Boolean,
    enabled: Boolean,
    onRefresh: () -> Unit,
) {
    if (!loading) {
        SkeinTonalCircleButton(
            icon = Icons.Outlined.Refresh,
            contentDescription = skeinString(SkeinStr.usage_action_refresh),
            onClick = onRefresh,
            enabled = enabled,
            size = 32.dp,
            iconSize = 16.dp,
        )
        return
    }
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val loadingDescription = skeinString(SkeinStr.usage_loading)
    Box(
        modifier = Modifier
            .size(32.dp)
            .clip(CircleShape)
            .background(tokens.secondaryBtnBg)
            .border(0.75.dp, colors.activeControlTint.copy(alpha = 0.45f), CircleShape)
            .semantics { contentDescription = loadingDescription },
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
    val explicit = when (brand.trim().lowercase()) {
        "codex" -> SkeinBrandId.CODEX
        "omp" -> SkeinBrandId.OMP
        "opencode" -> SkeinBrandId.OPENCODE
        "antigravity", "agy" -> SkeinBrandId.ANTIGRAVITY
        "droid", "factory" -> SkeinBrandId.DROID
        "openai" -> SkeinBrandId.OPENAI
        "anthropic" -> SkeinBrandId.ANTHROPIC
        "google" -> SkeinBrandId.GOOGLE
        "xai" -> SkeinBrandId.XAI
        "deepseek" -> SkeinBrandId.DEEPSEEK
        "zhipu" -> SkeinBrandId.ZHIPU
        "qwen" -> SkeinBrandId.QWEN
        "moonshot" -> SkeinBrandId.MOONSHOT
        "meta" -> SkeinBrandId.META
        "mistral" -> SkeinBrandId.MISTRAL
        "minimax" -> SkeinBrandId.MINIMAX
        "openrouter" -> SkeinBrandId.OPENROUTER
        else -> null
    }
    return explicit ?: resolveModelBrand(
        modelId = model,
        displayName = displayName,
        provider = provider,
        harness = harness,
    )
}
