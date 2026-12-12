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
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ExpandMore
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
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ThroughputTier
import io.github.xinghe98.skein.protocol.TurnMetrics
import io.github.xinghe98.skein.protocol.TurnMetricsFallback
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.theme.EaseInOutStandard
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

private const val THROUGHPUT_BAR_COUNT = 5
private val THROUGHPUT_BAR_RATIOS = floatArrayOf(0.40f, 0.55f, 0.70f, 0.85f, 1.00f)

private data class TurnMetricsChipEntry(
    val label: String,
    val tint: Color,
)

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
        SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum")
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

    val detailChips = buildList {
        if (speedText.isNotEmpty()) {
            add(
                TurnMetricsChipEntry(
                    label = skeinString(SkeinStr.timeline_turn_metrics_detail_speed, speedText),
                    tint = tierColor,
                ),
            )
        }
        if (totalText.isNotEmpty()) {
            add(
                TurnMetricsChipEntry(
                    label = skeinString(SkeinStr.timeline_turn_metrics_detail_total, totalText),
                    tint = colors.text,
                ),
            )
        }
        if (metrics.inputTokens > 0L) {
            add(
                TurnMetricsChipEntry(
                    label = skeinString(
                        SkeinStr.timeline_turn_metrics_detail_input,
                        formatCompactTokens(metrics.inputTokens, localeTag),
                    ),
                    tint = colors.textMuted,
                ),
            )
        }
        if (metrics.outputTokens > 0L) {
            add(
                TurnMetricsChipEntry(
                    label = skeinString(
                        SkeinStr.timeline_turn_metrics_detail_output,
                        formatCompactTokens(metrics.outputTokens, localeTag),
                    ),
                    tint = colors.textMuted,
                ),
            )
        }
        if (metrics.reasoningTokens > 0L) {
            add(
                TurnMetricsChipEntry(
                    label = skeinString(
                        SkeinStr.timeline_turn_metrics_detail_reasoning,
                        formatCompactTokens(metrics.reasoningTokens, localeTag),
                    ),
                    tint = colors.textMuted,
                ),
            )
        }
        if (metrics.cachedTokens > 0L) {
            add(
                TurnMetricsChipEntry(
                    label = skeinString(
                        SkeinStr.timeline_turn_metrics_detail_cached,
                        formatCompactTokens(metrics.cachedTokens, localeTag),
                    ),
                    tint = colors.textMuted,
                ),
            )
        }
        if (metrics.durationMs > 0L) {
            val durText = TurnMetricsFallback.formatTurnDurationMs(metrics.durationMs)
            if (durText.isNotEmpty()) {
                add(
                    TurnMetricsChipEntry(
                        label = skeinString(SkeinStr.timeline_turn_metrics_detail_duration, durText),
                        tint = colors.textMuted,
                    ),
                )
            }
        }
        if (metrics.ttftMs > 0L) {
            val ttftText = TurnMetricsFallback.formatTurnDurationMs(metrics.ttftMs)
            if (ttftText.isNotEmpty()) {
                add(
                    TurnMetricsChipEntry(
                        label = skeinString(SkeinStr.timeline_turn_metrics_detail_ttft, ttftText),
                        tint = colors.textMuted,
                    ),
                )
            }
        }
        if (metrics.isEstimated) {
            add(
                TurnMetricsChipEntry(
                    label = skeinString(SkeinStr.timeline_turn_metrics_estimated),
                    tint = colors.textMuted,
                ),
            )
        }
    }

    val hasDetails = detailChips.isNotEmpty()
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
                    Text(
                        text = "·",
                        color = colors.textMuted.copy(alpha = 0.72f),
                        style = tabularMono,
                        maxLines = 1,
                        softWrap = false,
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
                FlowRow(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    detailChips.forEach { chip ->
                        Surface(
                            shape = RoundedCornerShape(6.dp),
                            color = SkeinTheme.chipBg.copy(alpha = 0.65f),
                        ) {
                            Text(
                                text = chip.label,
                                color = chip.tint,
                                style = tabularMono,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.padding(horizontal = 7.dp, vertical = 3.dp),
                            )
                        }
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
