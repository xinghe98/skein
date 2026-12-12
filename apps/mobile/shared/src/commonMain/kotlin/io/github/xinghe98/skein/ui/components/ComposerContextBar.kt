package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ContextUsageLevel
import io.github.xinghe98.skein.protocol.ContextWindowFallback
import io.github.xinghe98.skein.protocol.ContextWindowUsage
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import kotlin.math.max

/**
 * Resolves the semantic progress bar fill color strictly from theme tokens:
 * - `NORMAL` (`< 70%`) -> [SkeinSurfaceTokens.statusDone]
 * - `WARNING` (`70%..<90%`) -> [SkeinSurfaceTokens.statusApproval]
 * - `CRITICAL` (`>= 90%`) -> [SkeinSurfaceTokens.statusFailed]
 */
fun contextUsageFillColor(
    level: ContextUsageLevel,
    tokens: SkeinSurfaceTokens,
): Color = when (level) {
    ContextUsageLevel.NORMAL -> tokens.statusDone
    ContextUsageLevel.WARNING -> tokens.statusApproval
    ContextUsageLevel.CRITICAL -> tokens.statusFailed
}

/**
 * OMP-in-Term style top-edge context window progress bar drawn seamlessly along the flat
 * top border of the rounded Composer [Surface] (`╭━━━━━━─────╮`), inset horizontally by
 * [cornerRadius] so it sits cleanly between the top-left and top-right rounded corners.
 */
fun Modifier.drawComposerTopEdgeContextBar(
    usage: ContextWindowUsage?,
    cornerRadius: Dp = 18.dp,
    trackColor: Color,
    fillColor: Color,
    animatedRatio: Float,
): Modifier = drawWithContent {
    drawContent()
    if (usage == null || !usage.isValid) return@drawWithContent

    val insetX = cornerRadius.toPx().coerceAtMost(size.width * 0.25f)
    val trackW = (size.width - 2f * insetX).coerceAtLeast(0f)
    if (trackW <= 1f) return@drawWithContent

    val level = ContextUsageLevel.fromWireValue(usage.level)
    val trackH = if (level == ContextUsageLevel.NORMAL) 2.5.dp.toPx() else 3.dp.toPx()
    val cap = CornerRadius(trackH * 0.5f, trackH * 0.5f)

    drawRoundRect(
        color = trackColor,
        topLeft = Offset(insetX, 0f),
        size = Size(trackW, trackH),
        cornerRadius = cap,
    )

    if (usage.usedTokens > 0L) {
        val fillW = max(4.dp.toPx(), trackW * animatedRatio.coerceIn(0f, 1f))
            .coerceAtMost(trackW)
        drawRoundRect(
            color = fillColor,
            topLeft = Offset(insetX, 0f),
            size = Size(fillW, trackH),
            cornerRadius = cap,
        )
    }
}

/**
 * Compact single-line tabular-numeral (`tnum`) context window occupancy pill pinned at the
 * right edge of the composer top metadata strip (e.g. `24% · 4.82万/20万` in `zh-CN` or
 * `24% · 48.2K/200K` in `en-US`). Tapping toggles [ComposerContextDetailStrip].
 */
@Composable
fun ComposerContextEdgeReadout(
    usage: ContextWindowUsage,
    expanded: Boolean,
    onToggleExpanded: () -> Unit,
    modifier: Modifier = Modifier,
) {
    if (!usage.isValid) return

    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current

    val compactLabel = remember(usage, localeTag) {
        ContextWindowFallback.formatContextUsageCompact(usage, localeTag)
    }
    if (compactLabel.isEmpty()) return

    val level = remember(usage.level) {
        ContextUsageLevel.fromWireValue(usage.level)
    }
    val fillColor = contextUsageFillColor(level, tokens)
    val textColor = when (level) {
        ContextUsageLevel.NORMAL -> colors.textMuted
        ContextUsageLevel.WARNING -> tokens.statusApproval
        ContextUsageLevel.CRITICAL -> tokens.statusFailed
    }
    val containerColor = when {
        level != ContextUsageLevel.NORMAL -> fillColor.copy(alpha = 0.12f)
        expanded -> SkeinTheme.chipBg
        else -> Color.Transparent
    }
    val borderColor = when {
        level != ContextUsageLevel.NORMAL -> fillColor.copy(alpha = 0.32f)
        expanded -> tokens.hairlineBorder
        else -> null
    }
    val tabularMono = remember {
        SkeinTypographyTokens.monoSmall.copy(
            fontSize = 10.5.sp,
            fontFeatureSettings = "tnum",
        )
    }

    val prefix = if (usage.isEstimated && usage.usedTokens > 0L) "~" else ""
    val pctText = remember(usage.percent, prefix) {
        "$prefix${ContextWindowFallback.formatContextUsagePercent(usage.percent)}"
    }
    val usedText = remember(usage.usedTokens, localeTag, prefix) {
        "$prefix${formatCompactTokens(usage.usedTokens, localeTag)}"
    }
    val maxText = remember(usage.maxTokens, localeTag) {
        formatCompactTokens(usage.maxTokens, localeTag)
    }
    val a11yDescription = skeinString(
        SkeinStr.composer_context_window_a11y,
        pctText,
        usedText,
        maxText,
    )

    SkeinCompactSurface(
        onClick = onToggleExpanded,
        shape = RoundedCornerShape(7.dp),
        color = containerColor,
        contentColor = textColor,
        border = borderColor?.let { BorderStroke(0.5.dp, it) },
        pressedScale = 0.96f,
        modifier = modifier.semantics {
            contentDescription = a11yDescription
        },
    ) {
        Row(
            modifier = Modifier
                .defaultMinSize(minHeight = 24.dp)
                .padding(horizontal = 6.dp, vertical = 3.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(4.5.dp)
                    .clip(CircleShape)
                    .background(fillColor),
            )
            Text(
                text = compactLabel,
                color = textColor,
                style = tabularMono,
                fontWeight = if (level != ContextUsageLevel.NORMAL) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

private data class ContextDetailChip(
    val label: String,
    val tint: Color,
)

/**
 * Expandable compact breakdown strip rendered directly beneath the top-edge context bar
 * inside the composer card when the user taps [ComposerContextEdgeReadout].
 */
@Composable
fun ComposerContextDetailStrip(
    usage: ContextWindowUsage,
    visible: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    val reducedMotion = rememberReducedMotion()

    val level = remember(usage.level) {
        ContextUsageLevel.fromWireValue(usage.level)
    }
    val fillColor = contextUsageFillColor(level, tokens)
    val tabularMono = remember {
        SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum")
    }

    val prefix = if (usage.isEstimated && usage.usedTokens > 0L) "~" else ""
    val usedFormatted = remember(usage.usedTokens, localeTag, prefix) {
        "$prefix${formatCompactTokens(usage.usedTokens, localeTag)}"
    }
    val maxFormatted = remember(usage.maxTokens, localeTag) {
        formatCompactTokens(usage.maxTokens, localeTag)
    }
    val remainingFormatted = remember(usage.remainingTokens, localeTag) {
        formatCompactTokens(usage.remainingTokens, localeTag)
    }
    val shortModelName = remember(usage.modelId) {
        shortContextModelSlug(usage.modelId)
    }

    val chips = buildList {
        add(
            ContextDetailChip(
                label = skeinString(SkeinStr.composer_context_window_used, usedFormatted),
                tint = if (level == ContextUsageLevel.NORMAL) colors.text else fillColor,
            ),
        )
        add(
            ContextDetailChip(
                label = skeinString(SkeinStr.composer_context_window_limit, maxFormatted),
                tint = colors.textMuted,
            ),
        )
        add(
            ContextDetailChip(
                label = skeinString(SkeinStr.composer_context_window_remaining, remainingFormatted),
                tint = colors.textMuted,
            ),
        )
        if (shortModelName.isNotEmpty()) {
            add(
                ContextDetailChip(
                    label = shortModelName,
                    tint = colors.textMuted,
                ),
            )
        }
        if (usage.isLive) {
            add(
                ContextDetailChip(
                    label = skeinString(SkeinStr.timeline_turn_metrics_live),
                    tint = tokens.statusWorking,
                ),
            )
        }
        if (usage.isEstimated && usage.usedTokens > 0L) {
            add(
                ContextDetailChip(
                    label = skeinString(SkeinStr.timeline_turn_metrics_estimated),
                    tint = colors.textMuted,
                ),
            )
        }
    }

    AnimatedVisibility(
        visible = visible && usage.isValid,
        enter = SkeinMotion.expandEnter(reducedMotion),
        exit = SkeinMotion.collapseExit(reducedMotion),
        modifier = modifier,
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 12.dp, end = 12.dp, top = 8.dp),
            shape = RoundedCornerShape(10.dp),
            color = SkeinTheme.cardBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            FlowRow(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 10.dp, vertical = 7.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(5.dp),
                itemVerticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = skeinString(SkeinStr.composer_context_window_title),
                    color = colors.textMuted,
                    style = tabularMono,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
                chips.forEach { chip ->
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

private fun shortContextModelSlug(modelId: String): String {
    val trimmed = modelId.trim()
    if (trimmed.isEmpty()) return ""
    val slashIdx = trimmed.lastIndexOf('/')
    return if (slashIdx >= 0 && slashIdx + 1 < trimmed.length) {
        trimmed.substring(slashIdx + 1)
    } else {
        trimmed
    }
}
