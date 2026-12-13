package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ThroughputTier
import io.github.xinghe98.skein.protocol.TurnMetrics
import io.github.xinghe98.skein.protocol.TurnMetricsFallback
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.EaseInOutStandard
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

private const val THROUGHPUT_BAR_COUNT = 5
private val THROUGHPUT_BAR_RATIOS = floatArrayOf(0.40f, 0.55f, 0.70f, 0.85f, 1.00f)

internal data class TurnMetricsDetailRow(
    val key: String,
    val label: String,
    val hint: String,
    val value: String,
    val isSpeed: Boolean = false,
)

internal fun buildTurnMetricsDetailRows(
    metrics: TurnMetrics,
    localeTag: String,
): List<TurnMetricsDetailRow> {
    val speedText = TurnMetricsFallback.formatThroughputTps(metrics.tokensPerSec, metrics.isEstimated)
    val totalText = TurnMetricsFallback.formatTurnTokenTotal(metrics.totalTokens, localeTag, metrics.isEstimated)
    return buildList {
        if (metrics.tokensPerSec > 0.0 && speedText.isNotEmpty()) {
            add(
                TurnMetricsDetailRow(
                    key = "speed",
                    label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_speed),
                    hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_speed),
                    value = speedText,
                    isSpeed = true,
                ),
            )
        }
        if (metrics.totalTokens > 0L && totalText.isNotEmpty()) {
            add(
                TurnMetricsDetailRow(
                    key = "total",
                    label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_total),
                    hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_total),
                    value = totalText,
                ),
            )
        }
        if (metrics.inputTokens > 0L) {
            add(
                TurnMetricsDetailRow(
                    key = "input",
                    label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_input),
                    hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_input),
                    value = "${formatCompactTokens(metrics.inputTokens, localeTag)} tok",
                ),
            )
        }
        if (metrics.outputTokens > 0L) {
            add(
                TurnMetricsDetailRow(
                    key = "output",
                    label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_output),
                    hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_output),
                    value = "${formatCompactTokens(metrics.outputTokens, localeTag)} tok",
                ),
            )
        }
        if (metrics.reasoningTokens > 0L) {
            add(
                TurnMetricsDetailRow(
                    key = "reasoning",
                    label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_reasoning),
                    hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_reasoning),
                    value = "${formatCompactTokens(metrics.reasoningTokens, localeTag)} tok",
                ),
            )
        }
        if (metrics.cachedTokens > 0L) {
            add(
                TurnMetricsDetailRow(
                    key = "cached",
                    label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_cached),
                    hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_cached),
                    value = "${formatCompactTokens(metrics.cachedTokens, localeTag)} tok",
                ),
            )
        }
        if (metrics.cacheWriteTokens > 0L) {
            add(
                TurnMetricsDetailRow(
                    key = "cache_write",
                    label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_cache_write),
                    hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_cache_write),
                    value = "${formatCompactTokens(metrics.cacheWriteTokens, localeTag)} tok",
                ),
            )
        }
        if (metrics.durationMs > 0L) {
            val durText = TurnMetricsFallback.formatTurnDurationMs(metrics.durationMs)
            if (durText.isNotEmpty()) {
                add(
                    TurnMetricsDetailRow(
                        key = "duration",
                        label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_duration),
                        hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_duration),
                        value = durText,
                    ),
                )
            }
        }
        if (metrics.ttftMs > 0L) {
            val ttftText = TurnMetricsFallback.formatTurnDurationMs(metrics.ttftMs)
            if (ttftText.isNotEmpty()) {
                add(
                    TurnMetricsDetailRow(
                        key = "ttft",
                        label = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_label_ttft),
                        hint = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_turn_metrics_hint_ttft),
                        value = ttftText,
                    ),
                )
            }
        }
    }
}

/**
 * OMP-style per-turn token throughput (`tok/s`) & total token footer rendered beneath
 * assistant replies with 100% parity against Layer 1 Go (`internal/client/turn_metrics.go`).
 *
 * Shows a 5-bar logarithmic micro throughput meter, tabular speed readout, locale-aware
 * compact total tokens (`万`/`亿` in `zh-CN`, `K`/`M`/`B` in `en-US`), optional live
 * generation label, and a tap-to-expand breakdown card with non-zero token/latency chips.
 */
@Composable
fun TurnMetricsFooter(
    metrics: TurnMetrics,
    modifier: Modifier = Modifier,
) {
    if (!metrics.hasDisplayData) return

    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    val reducedMotion = rememberReducedMotion()

    val speedText = remember(metrics.tokensPerSec, metrics.isEstimated) {
        TurnMetricsFallback.formatThroughputTps(metrics.tokensPerSec, metrics.isEstimated)
    }
    val totalText = remember(metrics.totalTokens, localeTag, metrics.isEstimated) {
        TurnMetricsFallback.formatTurnTokenTotal(metrics.totalTokens, localeTag, metrics.isEstimated)
    }
    val tier = remember(metrics.tokensPerSec) {
        TurnMetricsFallback.throughputSpeedTier(metrics.tokensPerSec)
    }
    val litBars = remember(metrics.tokensPerSec) {
        TurnMetricsFallback.throughputBarCount(metrics.tokensPerSec, THROUGHPUT_BAR_COUNT)
    }
    val tierColor = when (tier) {
        ThroughputTier.FAST -> tokens.statusDone
        ThroughputTier.STEADY -> tokens.statusWorking
        ThroughputTier.SLOW, ThroughputTier.NONE -> colors.textMuted
    }
    val tabularMono = remember {
        SkeinChatTypography.metaMono.copy(fontFeatureSettings = "tnum")
    }

    val activeBarAlpha = if (metrics.isLive && !reducedMotion) {
        val infiniteTransition = rememberInfiniteTransition(label = "turn-metrics-live-pulse")
        val pulse by infiniteTransition.animateFloat(
            initialValue = 0.42f,
            targetValue = 1.0f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 850, easing = EaseInOutStandard),
                repeatMode = RepeatMode.Reverse,
            ),
            label = "turn-metrics-active-bar-alpha",
        )
        pulse
    } else {
        1f
    }

    val detailRows = remember(metrics, localeTag) {
        buildTurnMetricsDetailRows(metrics, localeTag)
    }

    val hasDetails = detailRows.isNotEmpty() || metrics.isEstimated
    var expanded by remember { mutableStateOf(false) }
    val chevronDeg by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "turn-metrics-chevron",
    )
    val summaryDescription = remember(metrics, localeTag) {
        TurnMetricsFallback.formatTurnMetricsCompactLine(metrics, localeTag)
    }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        SkeinCompactSurface(
            onClick = { if (hasDetails) expanded = !expanded },
            enabled = hasDetails,
            shape = RoundedCornerShape(10.dp),
            color = SkeinTheme.chipBg.copy(alpha = 0.65f),
            contentColor = colors.textMuted,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            pressedScale = 0.985f,
            modifier = Modifier.semantics {
                if (summaryDescription.isNotEmpty()) {
                    contentDescription = summaryDescription
                }
            },
        ) {
            FlowRow(
                modifier = Modifier
                    .defaultMinSize(minHeight = 28.dp)
                    .padding(horizontal = 9.dp, vertical = 5.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
                itemVerticalAlignment = Alignment.CenterVertically,
            ) {
                if (litBars > 0) {
                    ThroughputMicroMeter(
                        litBars = litBars,
                        activeColor = tierColor,
                        unlitColor = colors.textMuted.copy(alpha = 0.22f),
                        isLive = metrics.isLive,
                        activeBarAlpha = activeBarAlpha,
                    )
                }

                if (speedText.isNotEmpty()) {
                    Text(
                        text = speedText,
                        color = tierColor,
                        style = tabularMono,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                if (speedText.isNotEmpty() && totalText.isNotEmpty()) {
                    Text(
                        text = "·",
                        color = colors.textMuted.copy(alpha = 0.72f),
                        style = tabularMono,
                        maxLines = 1,
                        softWrap = false,
                    )
                }

                if (totalText.isNotEmpty()) {
                    Text(
                        text = totalText,
                        color = colors.textMuted,
                        style = tabularMono,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                if (metrics.isLive) {
                    if (speedText.isNotEmpty() || totalText.isNotEmpty()) {
                        Text(
                            text = "·",
                            color = colors.textMuted.copy(alpha = 0.72f),
                            style = tabularMono,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                    Surface(
                        shape = CircleShape,
                        color = tokens.statusWorking.copy(alpha = 0.14f),
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            BraidedThinkingIndicator(
                                color = tokens.statusWorking,
                                mutedColor = tokens.statusWorking.copy(alpha = 0.45f),
                                modifier = Modifier.size(width = 14.dp, height = 10.dp),
                            )
                            Text(
                                text = skeinString(SkeinStr.timeline_turn_metrics_live),
                                color = tokens.statusWorking,
                                style = tabularMono,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }

                if (hasDetails) {
                    Icon(
                        imageVector = Icons.Outlined.ExpandMore,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier
                            .size(14.dp)
                            .rotate(chevronDeg),
                    )
                }
            }
        }

        AnimatedVisibility(
            visible = expanded && hasDetails,
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(10.dp),
                color = SkeinTheme.cardBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                ) {
                    detailRows.forEachIndexed { index, row ->
                        if (index > 0) {
                            HorizontalDivider(
                                thickness = 0.5.dp,
                                color = tokens.hairlineBorder,
                                modifier = Modifier.padding(vertical = 7.dp),
                            )
                        }
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = row.label,
                                    color = colors.text,
                                    style = SkeinChatTypography.meta,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier
                                        .weight(1f)
                                        .padding(end = 8.dp),
                                )
                                Text(
                                    text = row.value,
                                    color = if (row.isSpeed) tierColor else colors.text,
                                    style = tabularMono,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                            Text(
                                text = row.hint,
                                color = colors.textMuted,
                                style = SkeinChatTypography.meta,
                            )
                        }
                    }

                    if (metrics.isEstimated) {
                        if (detailRows.isNotEmpty()) {
                            HorizontalDivider(
                                thickness = 0.5.dp,
                                color = tokens.hairlineBorder,
                                modifier = Modifier.padding(top = 8.dp, bottom = 7.dp),
                            )
                        }
                        Text(
                            text = skeinString(SkeinStr.timeline_turn_metrics_hint_estimated),
                            color = colors.textMuted,
                            style = SkeinChatTypography.meta,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ThroughputMicroMeter(
    litBars: Int,
    activeColor: Color,
    unlitColor: Color,
    isLive: Boolean,
    activeBarAlpha: Float,
    modifier: Modifier = Modifier,
) {
    Canvas(
        modifier = modifier.size(width = 22.dp, height = 10.dp),
    ) {
        val barCount = THROUGHPUT_BAR_RATIOS.size
        val gapPx = 2.dp.toPx()
        val totalGap = gapPx * (barCount - 1)
        val barWidth = ((size.width - totalGap) / barCount.toFloat()).coerceAtLeast(1.5f)
        val radius = CornerRadius(barWidth * 0.45f, barWidth * 0.45f)
        val clampedLit = litBars.coerceIn(0, barCount)

        for (i in 0 until barCount) {
            val barHeight = (size.height * THROUGHPUT_BAR_RATIOS[i]).coerceAtLeast(barWidth)
            val left = i * (barWidth + gapPx)
            val top = size.height - barHeight
            val isLit = i < clampedLit
            val barColor = when {
                !isLit -> unlitColor
                isLive && i == clampedLit - 1 -> activeColor.copy(alpha = activeColor.alpha * activeBarAlpha)
                else -> activeColor
            }
            drawRoundRect(
                color = barColor,
                topLeft = Offset(left, top),
                size = Size(barWidth, barHeight),
                cornerRadius = radius,
            )
        }
    }
}
