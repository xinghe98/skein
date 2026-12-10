package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsTopHeight
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.boundsInParent
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.zeronPressScale
import kotlin.math.abs
import kotlin.math.roundToInt

/** Vertical gap between adjacent segmented rows in a Zeron mobile list group. */
val ZeronSegmentedGap: Dp = 2.dp

/** Extra bottom content padding so lists scroll cleanly past the floating bottom nav bar + FAB. */
val ZeronFloatingChromeBottomPadding: Dp = 120.dp

/**
 * Zeron mobile segmented corner geometry: outer group corners 24.dp, inner adjacent seams 6.dp.
 * Single-item groups get 24.dp on all corners.
 */
fun zeronSegmentShape(
    index: Int,
    count: Int,
    outer: Dp = 24.dp,
    inner: Dp = 6.dp,
): Shape {
    val top = if (index == 0) outer else inner
    val bottom = if (index >= count - 1) outer else inner
    return RoundedCornerShape(
        topStart = top,
        topEnd = top,
        bottomStart = bottom,
        bottomEnd = bottom,
    )
}

/**
 * Zeron expressive large screen header (`displaySmall` title + optional subtitle + circular tonal actions).
 */
@Composable
fun ZeronScreenHeader(
    title: String,
    subtitle: String? = null,
    modifier: Modifier = Modifier,
    navigationIcon: (@Composable () -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit = {},
) {
    val colors = SkeinTheme.colors
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(
                start = if (navigationIcon != null) 8.dp else 24.dp,
                end = 16.dp,
                top = 10.dp,
                bottom = 10.dp,
            ),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (navigationIcon != null) {
            navigationIcon()
            Spacer(Modifier.width(4.dp))
        }
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = title,
                style = MaterialTheme.typography.displaySmall,
                color = colors.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (!subtitle.isNullOrBlank()) {
                Spacer(Modifier.height(2.dp))
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.bodyMedium,
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Row(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
            content = actions,
        )
    }
}

/**
 * Clean, backgroundless back icon button (compact 36.dp footprint, crisp 20.dp arrow, zero filled circle).
 * Avoids Material 3 clickable Surface's 48.dp background inflation while keeping tactile press micro-scale.
 */
@Composable
fun ZeronBackButton(
    onClick: () -> Unit,
    contentDescription: String,
    modifier: Modifier = Modifier,
    tint: Color = SkeinTheme.colors.text,
    size: Dp = 36.dp,
    iconSize: Dp = 21.dp,
) {
    val interactionSource = remember { MutableInteractionSource() }
    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .zeronPressScale(interactionSource, pressedScale = 0.88f)
            .clickable(
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            ),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
            contentDescription = contentDescription,
            tint = tint,
            modifier = Modifier.size(iconSize),
        )
    }
}

/**
 * Compact clickable surface that NEVER inflates its painted background to Material 3's 48.dp
 * minimumInteractiveComponentSize. Use for pills, context chips, compact header actions, and keycaps.
 */
@Composable
fun ZeronCompactSurface(
    onClick: () -> Unit,
    shape: Shape,
    color: Color,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    contentColor: Color = SkeinTheme.colors.text,
    border: BorderStroke? = null,
    pressedScale: Float = 0.96f,
    content: @Composable () -> Unit,
) {
    val interactionSource = remember { MutableInteractionSource() }
    Surface(
        modifier = modifier
            .then(
                if (enabled) {
                    Modifier.zeronPressScale(interactionSource, pressedScale = pressedScale)
                } else {
                    Modifier
                },
            )
            .clip(shape)
            .clickable(
                enabled = enabled,
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            ),
        shape = shape,
        color = color,
        contentColor = contentColor,
        border = border,
        content = content,
    )
}

/**
 * Zeron compact circular icon button (`36.dp` default), with tactile press scale and optional badge count.
 * Uses a direct clipped Box instead of Material 3 clickable Surface so small icon buttons never
 * inflate their painted background circle to 48.dp.
 */
@Composable
fun ZeronTonalCircleButton(
    icon: ImageVector,
    contentDescription: String?,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    size: Dp = 36.dp,
    iconSize: Dp = 18.dp,
    enabled: Boolean = true,
    containerColor: Color = MaterialTheme.colorScheme.surfaceContainerHigh,
    contentColor: Color = SkeinTheme.colors.text,
    badgeCount: Int = 0,
    badgeColor: Color = SkeinTheme.tokens.statusApproval,
) {
    val interactionSource = remember { MutableInteractionSource() }
    val reducedMotion = rememberReducedMotion()
    val resolvedContainer by animateColorAsState(
        targetValue = if (enabled) containerColor else containerColor.copy(alpha = 0.5f),
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "tonal-circle-bg",
    )
    val resolvedContent by animateColorAsState(
        targetValue = if (enabled) contentColor else contentColor.copy(alpha = 0.45f),
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "tonal-circle-fg",
    )

    val button: @Composable () -> Unit = {
        Box(
            modifier = modifier
                .size(size)
                .then(
                    if (enabled) {
                        Modifier.zeronPressScale(interactionSource, pressedScale = 0.92f)
                    } else {
                        Modifier
                    },
                )
                .clip(CircleShape)
                .background(resolvedContainer)
                .clickable(
                    enabled = enabled,
                    interactionSource = interactionSource,
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                ),
            contentAlignment = Alignment.Center,
        ) {
            CompositionLocalProvider(LocalContentColor provides resolvedContent) {
                Icon(
                    imageVector = icon,
                    contentDescription = contentDescription,
                    tint = resolvedContent,
                    modifier = Modifier.size(iconSize),
                )
            }
        }
    }

    if (badgeCount > 0) {
        BadgedBox(
            badge = {
                Badge(
                    containerColor = badgeColor,
                    contentColor = SkeinTheme.colors.accentText,
                ) {
                    Text(if (badgeCount > 99) "99+" else "$badgeCount")
                }
            },
        ) {
            button()
        }
    } else {
        button()
    }
}

/**
 * Zeron section header (`titleSmall` accent color, optional count badge, animated collapse chevron).
 */
@Composable
fun ZeronSectionHeader(
    title: String,
    modifier: Modifier = Modifier,
    count: Int? = null,
    accentColor: Color = SkeinTheme.colors.accent,
    collapsed: Boolean? = null,
    onToggle: (() -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val reducedMotion = rememberReducedMotion()
    val chevronRotation by animateFloatAsState(
        targetValue = if (collapsed == true) -90f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "section-chevron",
    )
    Row(
        modifier = modifier
            .fillMaxWidth()
            .then(
                if (onToggle != null) {
                    Modifier.clickable(onClick = onToggle)
                } else {
                    Modifier
                },
            )
            .padding(start = 24.dp, end = 16.dp, top = 18.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = title,
                style = MaterialTheme.typography.titleSmall,
                color = accentColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            if (count != null) {
                Text(
                    text = "$count",
                    style = MaterialTheme.typography.labelLarge,
                    color = colors.textMuted,
                )
            }
        }
        if (trailing != null) {
            trailing()
        }
        if (collapsed != null) {
            Icon(
                imageVector = Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier
                    .size(20.dp)
                    .rotate(chevronRotation),
            )
        }
    }
}

/**
 * Zeron segmented group container with 2.dp vertical spacing and 16.dp outer horizontal margin.
 */
@Composable
fun ZeronSegmentedGroup(
    count: Int,
    modifier: Modifier = Modifier,
    horizontalPadding: Dp = 16.dp,
    outerRadius: Dp = 24.dp,
    innerRadius: Dp = 6.dp,
    item: @Composable (index: Int, shape: Shape) -> Unit,
) {
    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = horizontalPadding),
        verticalArrangement = Arrangement.spacedBy(ZeronSegmentedGap),
    ) {
        for (i in 0 until count) {
            item(i, zeronSegmentShape(i, count, outer = outerRadius, inner = innerRadius))
        }
    }
}

/**
 * Zeron tonal segmented row surface with animated selected/pressed plate and subtle micro-scale.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ZeronSegmentedRow(
    shape: Shape,
    modifier: Modifier = Modifier,
    selected: Boolean = false,
    containerColor: Color = SkeinTheme.zeronCardBg,
    selectedContainerColor: Color = MaterialTheme.colorScheme.secondaryContainer,
    contentPadding: PaddingValues = PaddingValues(horizontal = 16.dp, vertical = 14.dp),
    onClick: (() -> Unit)? = null,
    onLongClick: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val reducedMotion = rememberReducedMotion()
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val targetBg = when {
        selected -> selectedContainerColor
        pressed && (onClick != null || onLongClick != null) ->
            lerp(containerColor, SkeinTheme.colors.text, 0.06f)
        else -> containerColor
    }
    val bg by animateColorAsState(
        targetValue = targetBg,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "seg-row-bg",
    )

    val clickableMod = when {
        onClick != null && onLongClick != null -> Modifier.combinedClickable(
            interactionSource = interactionSource,
            indication = null,
            onClick = onClick,
            onLongClick = onLongClick,
        )
        onClick != null -> Modifier.clickable(
            interactionSource = interactionSource,
            indication = null,
            onClick = onClick,
        )
        else -> Modifier
    }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .then(
                if (onClick != null || onLongClick != null) {
                    Modifier.zeronPressScale(interactionSource, pressedScale = 0.985f)
                } else {
                    Modifier
                },
            )
            .clip(shape)
            .then(clickableMod),
        shape = shape,
        color = bg,
    ) {
        Box(modifier = Modifier.padding(contentPadding)) {
            content()
        }
    }
}

/**
 * Zeron soft tinted squircle icon tile (40.dp default, 14% accent/neutral wash).
 */
@Composable
fun ZeronIconTile(
    icon: ImageVector,
    tint: Color = SkeinTheme.colors.accent,
    modifier: Modifier = Modifier,
    size: Dp = 40.dp,
    iconSize: Dp = 20.dp,
    cornerRadius: Dp = 14.dp,
) {
    val alpha = if (SkeinTheme.colors.isDark) 0.16f else 0.12f
    Box(
        modifier = modifier
            .size(size)
            .clip(RoundedCornerShape(cornerRadius))
            .background(tint.copy(alpha = alpha)),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            tint = tint,
            modifier = Modifier.size(iconSize),
        )
    }
}

/**
 * Zeron 46.dp rounded squircle harness tile tinted by stable project identity palette.
 */
@Composable
fun ZeronHarnessTile(
    harness: String,
    projectName: String,
    modifier: Modifier = Modifier,
    size: Dp = 46.dp,
    brand: SkeinBrandId? = null,
) {
    val colors = SkeinTheme.colors
    val palette = SkeinTheme.tokens.identityPalette
    val tone = if (palette.isNotEmpty()) {
        palette[stableIdentityHash(projectName.ifBlank { harness }, palette.size)]
    } else {
        colors.accent
    }
    val washAlpha = if (colors.isDark) 0.18f else 0.12f
    val logoSize = (size.value * 0.48f).coerceAtLeast(14f).dp
    Box(
        modifier = modifier
            .size(size)
            .clip(RoundedCornerShape(16.dp))
            .background(tone.copy(alpha = washAlpha)),
        contentAlignment = Alignment.Center,
    ) {
        CompositionLocalProvider(LocalContentColor provides colors.text) {
            BrandLogo(
                brand = brand ?: resolveHarnessBrand(harness),
                size = logoSize,
                contentDescription = harnessShortName(harness),
            )
        }
    }
}

/**
 * Compact Zeron project identity squircle for session row sublines (18.dp default).
 */
@Composable
fun ZeronProjectTile(
    name: String,
    modifier: Modifier = Modifier,
    size: Dp = 18.dp,
) {
    val colors = SkeinTheme.colors
    val palette = SkeinTheme.tokens.identityPalette
    val tone = if (palette.isNotEmpty()) {
        palette[stableIdentityHash(name, palette.size)]
    } else {
        colors.accent
    }
    val corner = (size.value * 0.30f).dp
    Box(
        modifier = modifier
            .size(size)
            .clip(RoundedCornerShape(corner))
            .background(tone.copy(alpha = 0.16f)),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = name.trim().take(1).uppercase().ifEmpty { "S" },
            color = tone,
            fontSize = (size.value * 0.58f).sp,
            lineHeight = (size.value * 0.58f).sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            softWrap = false,
        )
    }
}

/**
 * Zeron interactive filter pill (`34.dp` compact height, `CircleShape`, animated color + embedded count pill).
 * Uses [ZeronCompactSurface] so Material 3 never inflates its painted background to 48.dp.
 */
@Composable
fun ZeronPill(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    count: Int? = null,
    icon: ImageVector? = null,
    leadingContent: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val reducedMotion = rememberReducedMotion()
    val container by animateColorAsState(
        targetValue = if (selected) colors.accent else MaterialTheme.colorScheme.surfaceContainerHigh,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "zeron-pill-bg",
    )
    val fg by animateColorAsState(
        targetValue = if (selected) colors.accentText else colors.text,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "zeron-pill-fg",
    )
    ZeronCompactSurface(
        onClick = onClick,
        shape = CircleShape,
        color = container,
        contentColor = fg,
        modifier = modifier,
    ) {
        Row(
            modifier = Modifier
                .heightIn(min = 34.dp)
                .padding(horizontal = 13.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (leadingContent != null) {
                leadingContent()
            } else if (icon != null) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    modifier = Modifier.size(15.dp),
                )
            }
            Text(
                text = label,
                style = MaterialTheme.typography.labelLarge,
                maxLines = 1,
                softWrap = false,
            )
            if (count != null && count > 0) {
                Box(
                    modifier = Modifier
                        .clip(CircleShape)
                        .background(
                            if (selected) {
                                fg.copy(alpha = 0.20f)
                            } else {
                                colors.accent.copy(alpha = 0.14f)
                            },
                        )
                        .padding(horizontal = 6.dp, vertical = 1.dp),
                ) {
                    Text(
                        text = "$count",
                        style = MaterialTheme.typography.labelMedium,
                        color = if (selected) fg else colors.accent,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }
    }
}

/**
 * Zeron physics-interpolated sliding pill switcher (`44.dp` CircleShape track + spring-animated thumb).
 * Inspired directly by Zeron's `ProviderSwitcher` for `[Chat|Diff|Files|Plan]`, `[Attention|Projects]`,
 * Harness tabs, and Settings segmented options.
 */
@Composable
fun ZeronSlidingPillBar(
    labels: List<String>,
    selectedIndex: Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier,
    height: Dp = 42.dp,
    badgeCounts: List<Int> = emptyList(),
    leadingGlyphs: List<String?> = emptyList(),
    leadingIcons: List<(@Composable () -> Unit)?> = emptyList(),
    iconOnly: Boolean = false,
    inUseIndex: Int = -1,
) {
    if (labels.isEmpty()) return
    val clampedIndex = selectedIndex.coerceIn(0, labels.lastIndex)
    val reducedMotion = rememberReducedMotion()
    val colors = SkeinTheme.colors
    val scheme = MaterialTheme.colorScheme
    val bounds = remember(labels.size) { mutableStateMapOf<Int, Rect>() }
    val density = LocalDensity.current

    val animatedPosition by animateFloatAsState(
        targetValue = clampedIndex.toFloat(),
        animationSpec = SkeinMotion.spatialSpring(reducedMotion),
        label = "sliding-pill-pos",
    )

    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(height)
            .clip(CircleShape)
            .background(scheme.surfaceContainerHighest),
    ) {
        val lower = animatedPosition.toInt().coerceIn(0, labels.lastIndex)
        val upper = (lower + 1).coerceAtMost(labels.lastIndex)
        val frac = (animatedPosition - lower).coerceIn(0f, 1f)
        val rectA = bounds[lower]
        val rectB = bounds[upper] ?: rectA
        if (rectA != null && rectB != null) {
            val leftPx = rectA.left + (rectB.left - rectA.left) * frac
            val widthPx = rectA.width + (rectB.width - rectA.width) * frac
            Box(
                modifier = Modifier
                    .offset { IntOffset(leftPx.roundToInt(), 0) }
                    .padding(vertical = 4.dp)
                    .width(with(density) { widthPx.toDp() })
                    .fillMaxHeight()
                    .clip(CircleShape)
                    .background(scheme.surfaceBright),
            )
        }

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .fillMaxHeight(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            labels.forEachIndexed { idx, label ->
                val emphasis = (1f - abs(animatedPosition - idx)).coerceIn(0f, 1f)
                val fg = lerp(colors.textMuted, colors.text, emphasis)
                val badge = badgeCounts.getOrNull(idx) ?: 0
                val glyph = leadingGlyphs.getOrNull(idx)
                val iconSlot = leadingIcons.getOrNull(idx)
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .padding(horizontal = 4.dp)
                        .onGloballyPositioned { coords -> bounds[idx] = coords.boundsInParent() }
                        .clip(CircleShape)
                        .semantics(mergeDescendants = true) {
                            role = Role.Tab
                            selected = idx == clampedIndex
                            if (iconOnly) {
                                this.contentDescription = label
                            }
                        }
                        .clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = null,
                        ) { onSelect(idx) }
                        .fillMaxHeight(),
                    horizontalArrangement = Arrangement.Center,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (iconSlot != null) {
                        CompositionLocalProvider(LocalContentColor provides fg) {
                            iconSlot()
                        }
                        if (!iconOnly) {
                            Spacer(Modifier.width(5.dp))
                        }
                    } else if (!glyph.isNullOrBlank()) {
                        Text(
                            text = glyph,
                            color = fg,
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 1,
                            softWrap = false,
                        )
                        if (!iconOnly) {
                            Spacer(Modifier.width(5.dp))
                        }
                    }
                    if (!iconOnly) {
                        Text(
                            text = label,
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = if (emphasis > 0.5f) FontWeight.SemiBold else FontWeight.Medium,
                            color = fg,
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    if (inUseIndex == idx) {
                        Spacer(Modifier.width(4.dp))
                        Box(
                            modifier = Modifier
                                .size(5.dp)
                                .clip(CircleShape)
                                .background(colors.accent),
                        )
                    }
                    if (badge > 0) {
                        Spacer(Modifier.width(5.dp))
                        Box(
                            modifier = Modifier
                                .clip(CircleShape)
                                .background(colors.accent.copy(alpha = 0.16f))
                                .padding(horizontal = 5.dp, vertical = 1.dp),
                        ) {
                            Text(
                                text = "$badge",
                                style = MaterialTheme.typography.labelSmall,
                                color = colors.accent,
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

/**
 * Zeron floating search pill bar (`56.dp`, `CircleShape`, `surfaceContainerHigh`).
 */
@Composable
fun ZeronSearchPillBar(
    placeholder: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    leading: (@Composable () -> Unit)? = null,
    trailing: (@Composable RowScope.() -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val interactionSource = remember { MutableInteractionSource() }
    Surface(
        onClick = onClick,
        interactionSource = interactionSource,
        shape = CircleShape,
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        modifier = modifier
            .statusBarsPadding()
            .padding(horizontal = 16.dp, vertical = 8.dp)
            .fillMaxWidth()
            .height(54.dp)
            .zeronPressScale(interactionSource, pressedScale = 0.99f),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (leading != null) {
                leading()
            } else {
                Spacer(Modifier.width(8.dp))
            }
            Text(
                text = placeholder,
                style = MaterialTheme.typography.bodyLarge,
                color = colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (trailing != null) {
                trailing()
            }
        }
    }
}

data class ZeronFloatingNavItem(
    val label: String,
    val icon: ImageVector,
    val selected: Boolean,
    val badgeCount: Int = 0,
    val onClick: () -> Unit,
)

/**
 * Zeron floating capsule bottom navigation bar (`RoundedCornerShape(36.dp)`) with physics-driven
 * sliding active pill indicator (`RoundedCornerShape(30.dp)`).
 */
@Composable
fun ZeronFloatingNavBar(
    items: List<ZeronFloatingNavItem>,
    modifier: Modifier = Modifier,
    trailing: (@Composable () -> Unit)? = null,
) {
    if (items.isEmpty()) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val scheme = MaterialTheme.colorScheme
    val reducedMotion = rememberReducedMotion()
    val selectedIdx = items.indexOfFirst { it.selected }.coerceAtLeast(0)
    val bounds = remember(items.size) { mutableStateMapOf<Int, Rect>() }
    val density = LocalDensity.current

    val animatedIdx by animateFloatAsState(
        targetValue = selectedIdx.toFloat(),
        animationSpec = SkeinMotion.spatialSpring(reducedMotion),
        label = "floating-nav-pill",
    )

    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Surface(
            shape = RoundedCornerShape(36.dp),
            color = scheme.surfaceContainerHigh,
            shadowElevation = 0.dp,
            modifier = Modifier.weight(1f),
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(6.dp),
            ) {
                val lower = animatedIdx.toInt().coerceIn(0, items.lastIndex)
                val upper = (lower + 1).coerceAtMost(items.lastIndex)
                val frac = (animatedIdx - lower).coerceIn(0f, 1f)
                val rectA = bounds[lower]
                val rectB = bounds[upper] ?: rectA
                if (rectA != null && rectB != null) {
                    val leftPx = rectA.left + (rectB.left - rectA.left) * frac
                    val widthPx = rectA.width + (rectB.width - rectA.width) * frac
                    val heightPx = rectA.height
                    Box(
                        modifier = Modifier
                            .offset { IntOffset(leftPx.roundToInt(), 0) }
                            .width(with(density) { widthPx.toDp() })
                            .height(with(density) { heightPx.toDp() })
                            .clip(RoundedCornerShape(30.dp))
                            .background(scheme.secondaryContainer),
                    )
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    items.forEachIndexed { idx, item ->
                        val emphasis = (1f - abs(animatedIdx - idx)).coerceIn(0f, 1f)
                        val fg = lerp(colors.textMuted, colors.accent, emphasis)
                        val interaction = remember { MutableInteractionSource() }
                        Column(
                            modifier = Modifier
                                .weight(1f)
                                .onGloballyPositioned { coords -> bounds[idx] = coords.boundsInParent() }
                                .clip(RoundedCornerShape(30.dp))
                                .zeronPressScale(interaction, pressedScale = 0.95f)
                                .clickable(
                                    interactionSource = interaction,
                                    indication = null,
                                    onClick = item.onClick,
                                )
                                .padding(vertical = 8.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            if (item.badgeCount > 0) {
                                BadgedBox(
                                    badge = {
                                        Badge(
                                            containerColor = tokens.statusApproval,
                                            contentColor = colors.accentText,
                                        ) {
                                            Text(if (item.badgeCount > 99) "99+" else "${item.badgeCount}")
                                        }
                                    },
                                ) {
                                    Icon(
                                        imageVector = item.icon,
                                        contentDescription = null,
                                        tint = fg,
                                        modifier = Modifier.size(21.dp),
                                    )
                                }
                            } else {
                                Icon(
                                    imageVector = item.icon,
                                    contentDescription = null,
                                    tint = fg,
                                    modifier = Modifier.size(21.dp),
                                )
                            }
                            Text(
                                text = item.label,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = if (item.selected) FontWeight.SemiBold else FontWeight.Medium,
                                color = fg,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }
        if (trailing != null) {
            Spacer(Modifier.width(10.dp))
            trailing()
        }
    }
}

/**
 * Smoothly fades background color behind the status bar as the list scrolls under it.
 */
@Composable
fun BoxScope.ZeronStatusBarScrim(
    scrolled: Boolean,
    color: Color = SkeinTheme.colors.background,
) {
    val reducedMotion = rememberReducedMotion()
    val scrimColor by animateColorAsState(
        targetValue = if (scrolled) color else color.copy(alpha = 0f),
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "zeron-status-scrim",
    )
    Box(
        modifier = Modifier
            .align(Alignment.TopCenter)
            .fillMaxWidth()
            .windowInsetsTopHeight(WindowInsets.statusBars)
            .background(scrimColor),
    )
}

/**
 * Soft vertical gradient scrim at bottom of scrolling surfaces so content melts cleanly
 * underneath floating composers and floating navigation bars.
 */
@Composable
fun BoxScope.ZeronBottomGradientScrim(
    height: Dp,
    fadeHeight: Dp = 44.dp,
    color: Color = SkeinTheme.colors.background,
) {
    val total = height + fadeHeight
    val stop = if (total.value > 0f) (fadeHeight.value / total.value).coerceIn(0.05f, 0.95f) else 0.5f
    Box(
        modifier = Modifier
            .align(Alignment.BottomCenter)
            .fillMaxWidth()
            .height(total)
            .background(
                Brush.verticalGradient(
                    0f to color.copy(alpha = 0f),
                    stop to color.copy(alpha = 0.94f),
                    1f to color,
                ),
            ),
    )
}

/**
 * Zeron pill-shaped status banner (e.g., offline / syncing / queued notice above composer).
 */
@Composable
fun ZeronStatusBannerPill(
    text: String,
    modifier: Modifier = Modifier,
    containerColor: Color = MaterialTheme.colorScheme.secondaryContainer,
    contentColor: Color = MaterialTheme.colorScheme.onSecondaryContainer,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
) {
    Surface(
        shape = CircleShape,
        color = containerColor,
        contentColor = contentColor,
        modifier = modifier,
    ) {
        Row(
            modifier = Modifier.padding(
                start = 16.dp,
                end = if (actionLabel != null && onAction != null) 6.dp else 16.dp,
            ),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = text,
                style = MaterialTheme.typography.labelLarge,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier
                    .padding(vertical = 9.dp)
                    .weight(1f, fill = false),
            )
            if (actionLabel != null && onAction != null) {
                TextButton(onClick = onAction) {
                    Text(actionLabel, style = MaterialTheme.typography.labelLarge)
                }
            }
        }
    }
}

/**
 * Clean Zeron empty state (icon + expressive title + optional body + optional pill action).
 */
@Composable
fun ZeronEmptyState(
    icon: ImageVector,
    title: String,
    modifier: Modifier = Modifier,
    body: String? = null,
    action: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 32.dp, vertical = 48.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(
            modifier = Modifier
                .size(56.dp)
                .clip(RoundedCornerShape(18.dp))
                .background(MaterialTheme.colorScheme.surfaceContainerHigh),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier.size(26.dp),
            )
        }
        Text(
            text = title,
            style = MaterialTheme.typography.titleLarge,
            color = colors.text,
            textAlign = TextAlign.Center,
        )
        if (!body.isNullOrBlank()) {
            Text(
                text = body,
                style = MaterialTheme.typography.bodyMedium,
                color = colors.textMuted,
                textAlign = TextAlign.Center,
            )
        }
        if (action != null) {
            Spacer(Modifier.height(6.dp))
            action()
        }
    }
}

private fun stableIdentityHash(name: String, paletteSize: Int): Int {
    if (paletteSize <= 0) return 0
    val normalized = name.trim().lowercase()
    var hash = 2166136261L
    for (ch in normalized) {
        hash = hash xor ch.code.toLong()
        hash = (hash * 16777619L) and 0xFFFFFFFFL
    }
    return (hash % paletteSize.toLong()).toInt()
}
