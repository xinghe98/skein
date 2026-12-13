package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.GppGood
import androidx.compose.material.icons.outlined.GppMaybe
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ContextUsageLevel
import io.github.xinghe98.skein.protocol.ContextWindowFallback
import io.github.xinghe98.skein.protocol.ContextWindowUsage
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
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
 * Compact percentage-only tabular-numeral (`tnum`) context window occupancy pill pinned at
 * the right edge of [ComposerTopMetaRow] (e.g. `● 24%`, `● ~62%`, `● 0%`, `● 95%`).
 * Full token counts remain available via accessibility description and by tapping to toggle
 * [ComposerContextDetailStrip].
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

    val percentLabel = remember(usage) {
        ContextWindowFallback.formatContextUsagePercentReadout(usage)
    }
    if (percentLabel.isEmpty()) return

    val level = remember(usage.level) {
        ContextUsageLevel.fromWireValue(usage.level)
    }
    val fillColor = contextUsageFillColor(level, tokens)
    val textColor = when {
        level != ContextUsageLevel.NORMAL -> fillColor
        expanded -> colors.text
        else -> colors.textMuted
    }
    val containerColor = when {
        level != ContextUsageLevel.NORMAL -> fillColor.copy(alpha = 0.13f)
        expanded -> SkeinTheme.chipBg
        else -> SkeinTheme.chipBg.copy(alpha = 0.62f)
    }
    val borderColor = when {
        level != ContextUsageLevel.NORMAL -> fillColor.copy(alpha = 0.36f)
        expanded -> colors.borderControl
        else -> tokens.hairlineBorder
    }
    val tabularMono = remember {
        SkeinTypographyTokens.monoSmall.copy(
            fontSize = 11.sp,
            fontFeatureSettings = "tnum",
        )
    }

    val prefix = if (usage.isEstimated && usage.usedTokens > 0L) "~" else ""
    val usedText = remember(usage.usedTokens, localeTag, prefix) {
        "$prefix${formatCompactTokens(usage.usedTokens, localeTag)}"
    }
    val maxText = remember(usage.maxTokens, localeTag) {
        formatCompactTokens(usage.maxTokens, localeTag)
    }
    val a11yDescription = skeinString(
        SkeinStr.composer_context_window_a11y,
        percentLabel,
        usedText,
        maxText,
    )

    val interaction = remember { MutableInteractionSource() }
    Box(
        modifier = modifier
            .defaultMinSize(minHeight = 36.dp)
            .clickable(
                interactionSource = interaction,
                indication = null,
                role = Role.Button,
                onClick = onToggleExpanded,
            )
            .semantics {
                contentDescription = a11yDescription
            },
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            modifier = Modifier.skeinPressScale(interaction, pressedScale = 0.96f),
            shape = RoundedCornerShape(8.dp),
            color = containerColor,
            contentColor = textColor,
            border = BorderStroke(0.5.dp, borderColor),
        ) {
            Row(
                modifier = Modifier
                    .defaultMinSize(minHeight = 28.dp)
                    .padding(horizontal = 7.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(5.dp)
                        .clip(CircleShape)
                        .background(fillColor),
                )
                Text(
                    text = percentLabel,
                    color = textColor,
                    style = tabularMono,
                    fontWeight = if (level != ContextUsageLevel.NORMAL) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}

internal data class ComposerMetaRowAllocation(
    val accessMaxWidthPx: Int,
    val branchMaxWidthPx: Int,
    val contextMaxWidthPx: Int,
)

/**
 * Deterministic single-row width allocator for [ComposerTopMetaRow].
 *
 * Reserves the exact width for the percentage-only context readout on the right, then
 * guarantees that both the Access Mode pill and the Branch / Worktree switcher remain
 * simultaneously visible without horizontal scrolling (Branch is guaranteed at least 52%
 * of available chip width when overflowing, and unused surplus flows to whichever sibling
 * still needs more room).
 */
internal fun allocateComposerMetaRowWidths(
    totalWidthPx: Int,
    accessNaturalPx: Int,
    branchNaturalPx: Int,
    contextNaturalPx: Int,
    chipGapPx: Int,
    contextGapPx: Int,
): ComposerMetaRowAllocation {
    val safeTotal = totalWidthPx.coerceAtLeast(0).toLong()
    val safeChipGap = chipGapPx.coerceAtLeast(0).toLong()
    val safeCtxGap = contextGapPx.coerceAtLeast(0).toLong()

    val hasContext = contextNaturalPx > 0
    val ctxWidth = if (hasContext) contextNaturalPx.toLong().coerceIn(0L, safeTotal) else 0L
    val reservedRight = if (hasContext) ctxWidth + safeCtxGap else 0L
    val availForChips = (safeTotal - reservedRight - safeChipGap).coerceAtLeast(0L)

    val wantAccess = accessNaturalPx.toLong().coerceIn(0L, safeTotal)
    val wantBranch = branchNaturalPx.toLong().coerceIn(0L, safeTotal)

    if (wantAccess + wantBranch <= availForChips) {
        return ComposerMetaRowAllocation(
            accessMaxWidthPx = wantAccess.toInt(),
            branchMaxWidthPx = wantBranch.toInt(),
            contextMaxWidthPx = ctxWidth.toInt(),
        )
    }

    val branchFloorCap = if (availForChips > 0L) {
        ((availForChips * 52L) / 100L).coerceAtLeast(1L).coerceAtMost(availForChips)
    } else {
        0L
    }
    val accessFloorCap = (availForChips - branchFloorCap).coerceAtLeast(0L)

    var branchAlloc = minOf(wantBranch, branchFloorCap)
    var accessAlloc = minOf(wantAccess, accessFloorCap)

    val surplus = (availForChips - branchAlloc - accessAlloc).coerceAtLeast(0L)
    if (surplus > 0L) {
        val branchNeed = (wantBranch - branchAlloc).coerceAtLeast(0L)
        val accessNeed = (wantAccess - accessAlloc).coerceAtLeast(0L)
        when {
            branchNeed > 0L && accessNeed == 0L -> {
                branchAlloc += minOf(surplus, branchNeed)
            }
            accessNeed > 0L && branchNeed == 0L -> {
                accessAlloc += minOf(surplus, accessNeed)
            }
            branchNeed > 0L && accessNeed > 0L -> {
                val half = surplus / 2L
                val addBranch = minOf(half, branchNeed)
                val addAccess = minOf(surplus - addBranch, accessNeed)
                branchAlloc += addBranch
                accessAlloc += addAccess
            }
        }
    }

    return ComposerMetaRowAllocation(
        accessMaxWidthPx = accessAlloc.toInt(),
        branchMaxWidthPx = branchAlloc.toInt(),
        contextMaxWidthPx = ctxWidth.toInt(),
    )
}

/**
 * Redesigned single-row non-scrolling composer top metadata bar.
 *
 * Renders the Access Mode (+ Plan) pill, the Branch / Worktree switcher pill (or quiet
 * Folder badge for non-Git workspaces), and the right-aligned percentage-only context
 * readout pill in one deterministic layout so the branch switcher is never hidden behind
 * horizontal scroll or clipped off narrow phone screens.
 */
@Composable
fun ComposerTopMetaRow(
    baseAccessMode: String,
    isPlanMode: Boolean,
    isGitProject: Boolean,
    branchLabel: String,
    isNewWorktreeDraft: Boolean,
    contextUsage: ContextWindowUsage?,
    contextDetailExpanded: Boolean,
    onOpenAccessSheet: () -> Unit,
    onOpenWhereSheet: () -> Unit,
    onToggleContextDetail: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val hasValidContext = contextUsage != null && contextUsage.isValid

    val accessTitle = when (baseAccessMode) {
        ProtocolConstants.ACCESS_ASK -> skeinString(SkeinStr.access_mode_ask)
        ProtocolConstants.ACCESS_AUTO_EDIT -> skeinString(SkeinStr.access_mode_auto_edit)
        else -> skeinString(SkeinStr.access_mode_full_auto)
    }
    val accessIcon = when (baseAccessMode) {
        ProtocolConstants.ACCESS_ASK -> Icons.Outlined.GppGood
        ProtocolConstants.ACCESS_AUTO_EDIT -> Icons.Outlined.Edit
        else -> Icons.Outlined.GppMaybe
    }
    val planShort = skeinString(SkeinStr.access_plan_short)
    val accessA11y = if (isPlanMode) "$accessTitle · $planShort" else accessTitle
    val accessBg = if (isPlanMode) {
        tokens.statusPlan.copy(alpha = 0.12f)
    } else {
        SkeinTheme.chipBg.copy(alpha = 0.62f)
    }
    val accessBorder = if (isPlanMode) {
        tokens.statusPlan.copy(alpha = 0.34f)
    } else {
        tokens.hairlineBorder
    }
    val accessInk = if (isPlanMode) tokens.statusPlan else colors.textMuted

    val branchDisplay = branchLabel.ifBlank { "main" }
    val newTag = skeinString(SkeinStr.where_branch_new_tag)
    val branchA11y = buildString {
        append(skeinString(SkeinStr.where_branch_label))
        append(": ")
        append(branchDisplay)
        if (isNewWorktreeDraft) {
            append(" · ")
            append(newTag)
        }
    }
    val branchBg = if (isNewWorktreeDraft) {
        colors.activeControlTint.copy(alpha = 0.12f)
    } else {
        SkeinTheme.chipBg.copy(alpha = 0.62f)
    }
    val branchBorder = if (isNewWorktreeDraft) {
        colors.activeControlTint.copy(alpha = 0.34f)
    } else {
        tokens.hairlineBorder
    }
    val branchTextInk = if (isNewWorktreeDraft) colors.activeControlTint else colors.text
    val branchChromeInk = if (isNewWorktreeDraft) colors.activeControlTint else colors.textMuted

    val pillLabelStyle = MaterialTheme.typography.labelSmall.copy(
        fontSize = 11.5.sp,
        fontWeight = FontWeight.Medium,
    )
    val microBadgeStyle = MaterialTheme.typography.labelSmall.copy(
        fontSize = 10.sp,
        fontWeight = FontWeight.SemiBold,
    )

    Layout(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 14.dp)
            .padding(bottom = 2.dp),
        content = {
            // Slot 0: Access Mode (+ Plan) interactive pill
            val accessInteraction = remember { MutableInteractionSource() }
            Box(
                modifier = Modifier
                    .defaultMinSize(minHeight = 36.dp)
                    .clickable(
                        interactionSource = accessInteraction,
                        indication = null,
                        role = Role.Button,
                        onClick = onOpenAccessSheet,
                    )
                    .semantics {
                        contentDescription = accessA11y
                    },
                contentAlignment = Alignment.Center,
            ) {
                Surface(
                    modifier = Modifier.skeinPressScale(accessInteraction, pressedScale = 0.96f),
                    shape = RoundedCornerShape(8.dp),
                    color = accessBg,
                    contentColor = accessInk,
                    border = BorderStroke(0.5.dp, accessBorder),
                ) {
                    Row(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 28.dp)
                            .padding(horizontal = 7.dp, vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Icon(
                            imageVector = accessIcon,
                            contentDescription = null,
                            tint = accessInk,
                            modifier = Modifier.size(12.dp),
                        )
                        Text(
                            text = accessTitle,
                            color = accessInk,
                            style = pillLabelStyle,
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        if (isPlanMode) {
                            Surface(
                                shape = RoundedCornerShape(5.dp),
                                color = tokens.statusPlan.copy(alpha = 0.16f),
                            ) {
                                Text(
                                    text = planShort,
                                    color = tokens.statusPlan,
                                    style = microBadgeStyle,
                                    maxLines = 1,
                                    softWrap = false,
                                    modifier = Modifier.padding(horizontal = 4.dp, vertical = 1.dp),
                                )
                            }
                        }
                        Icon(
                            imageVector = Icons.Outlined.KeyboardArrowDown,
                            contentDescription = null,
                            tint = accessInk,
                            modifier = Modifier.size(13.dp),
                        )
                    }
                }
            }

            // Slot 1: Branch / Worktree switcher pill (Git) or quiet Folder badge (non-Git)
            if (isGitProject) {
                val branchInteraction = remember { MutableInteractionSource() }
                Box(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 36.dp)
                        .clickable(
                            interactionSource = branchInteraction,
                            indication = null,
                            role = Role.Button,
                            onClick = onOpenWhereSheet,
                        )
                        .semantics {
                            contentDescription = branchA11y
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Surface(
                        modifier = Modifier.skeinPressScale(branchInteraction, pressedScale = 0.96f),
                        shape = RoundedCornerShape(8.dp),
                        color = branchBg,
                        contentColor = branchTextInk,
                        border = BorderStroke(0.5.dp, branchBorder),
                    ) {
                        Row(
                            modifier = Modifier
                                .defaultMinSize(minHeight = 28.dp)
                                .padding(horizontal = 7.dp, vertical = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Text(
                                text = "⎇",
                                color = branchChromeInk,
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontSize = 11.5.sp,
                                    fontWeight = FontWeight.SemiBold,
                                ),
                                maxLines = 1,
                                softWrap = false,
                            )
                            Text(
                                text = branchDisplay,
                                color = branchTextInk,
                                style = pillLabelStyle,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            if (isNewWorktreeDraft) {
                                Surface(
                                    shape = RoundedCornerShape(5.dp),
                                    color = colors.activeControlTint.copy(alpha = 0.16f),
                                ) {
                                    Text(
                                        text = newTag,
                                        color = colors.activeControlTint,
                                        style = microBadgeStyle,
                                        maxLines = 1,
                                        softWrap = false,
                                        modifier = Modifier.padding(horizontal = 4.dp, vertical = 1.dp),
                                    )
                                }
                            }
                            Icon(
                                imageVector = Icons.Outlined.KeyboardArrowDown,
                                contentDescription = null,
                                tint = branchChromeInk,
                                modifier = Modifier.size(13.dp),
                            )
                        }
                    }
                }
            } else {
                Box(
                    modifier = Modifier.defaultMinSize(minHeight = 36.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Surface(
                        shape = RoundedCornerShape(8.dp),
                        color = SkeinTheme.chipBg.copy(alpha = 0.42f),
                        contentColor = colors.textMuted,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    ) {
                        Row(
                            modifier = Modifier
                                .defaultMinSize(minHeight = 28.dp)
                                .padding(horizontal = 7.dp, vertical = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.FolderOpen,
                                contentDescription = null,
                                tint = colors.textMuted,
                                modifier = Modifier.size(12.dp),
                            )
                            Text(
                                text = skeinString(SkeinStr.workspace_kind_folder_badge),
                                color = colors.textMuted,
                                style = pillLabelStyle,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                        }
                    }
                }
            }

            // Slot 2 (optional): Right-aligned percentage-only context readout
            if (hasValidContext) {
                ComposerContextEdgeReadout(
                    usage = contextUsage!!,
                    expanded = contextDetailExpanded,
                    onToggleExpanded = onToggleContextDetail,
                )
            }
        },
    ) { measurables, constraints ->
        val maxWidth = if (constraints.hasBoundedWidth) constraints.maxWidth else Int.MAX_VALUE
        val chipGapPx = 6.dp.roundToPx()
        val contextGapPx = 6.dp.roundToPx()
        val intrinsicHeight = if (constraints.hasBoundedHeight) constraints.maxHeight else Constraints.Infinity

        val ctxPlaceable = if (measurables.size >= 3) {
            measurables[2].measure(constraints.copy(minWidth = 0, minHeight = 0))
        } else {
            null
        }
        val ctxW = ctxPlaceable?.width ?: 0

        val accessNat = measurables[0].maxIntrinsicWidth(intrinsicHeight).coerceIn(0, maxWidth)
        val branchNat = measurables[1].maxIntrinsicWidth(intrinsicHeight).coerceIn(0, maxWidth)

        val alloc = allocateComposerMetaRowWidths(
            totalWidthPx = maxWidth,
            accessNaturalPx = accessNat,
            branchNaturalPx = branchNat,
            contextNaturalPx = ctxW,
            chipGapPx = chipGapPx,
            contextGapPx = contextGapPx,
        )

        val reservedRight = if (ctxPlaceable != null) ctxW + contextGapPx else 0
        val availForChips = if (constraints.hasBoundedWidth) {
            (maxWidth - reservedRight - chipGapPx).coerceAtLeast(0)
        } else {
            Constraints.Infinity
        }
        val slack = if (constraints.hasBoundedWidth) {
            (availForChips - alloc.accessMaxWidthPx - alloc.branchMaxWidthPx).coerceAtLeast(0)
        } else {
            0
        }
        val accessMeasureMaxW = if (constraints.hasBoundedWidth) {
            alloc.accessMaxWidthPx + slack / 2
        } else {
            Constraints.Infinity
        }

        val accessPlaceable = measurables[0].measure(
            Constraints(
                minWidth = 0,
                maxWidth = accessMeasureMaxW,
                minHeight = 0,
                maxHeight = constraints.maxHeight,
            ),
        )
        val branchMeasureMaxW = if (constraints.hasBoundedWidth) {
            (availForChips - accessPlaceable.width).coerceAtLeast(0)
        } else {
            Constraints.Infinity
        }
        val branchPlaceable = measurables[1].measure(
            Constraints(
                minWidth = 0,
                maxWidth = branchMeasureMaxW,
                minHeight = 0,
                maxHeight = constraints.maxHeight,
            ),
        )

        val rowHeight = maxOf(
            accessPlaceable.height,
            branchPlaceable.height,
            ctxPlaceable?.height ?: 0,
        ).coerceIn(constraints.minHeight, constraints.maxHeight)

        val layoutWidth = if (constraints.hasBoundedWidth) {
            constraints.maxWidth
        } else {
            val chipsWidth = accessPlaceable.width + chipGapPx + branchPlaceable.width
            val total = if (ctxPlaceable != null) {
                chipsWidth + contextGapPx + ctxPlaceable.width
            } else {
                chipsWidth
            }
            total.coerceIn(constraints.minWidth, constraints.maxWidth)
        }

        layout(layoutWidth, rowHeight) {
            accessPlaceable.placeRelative(
                x = 0,
                y = (rowHeight - accessPlaceable.height) / 2,
            )
            val branchX = accessPlaceable.width + chipGapPx
            branchPlaceable.placeRelative(
                x = branchX,
                y = (rowHeight - branchPlaceable.height) / 2,
            )
            if (ctxPlaceable != null) {
                val ctxX = (layoutWidth - ctxPlaceable.width)
                    .coerceAtLeast(branchX + branchPlaceable.width + contextGapPx)
                ctxPlaceable.placeRelative(
                    x = ctxX,
                    y = (rowHeight - ctxPlaceable.height) / 2,
                )
            }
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
