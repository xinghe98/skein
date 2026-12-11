package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.selection.toggleable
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
import androidx.compose.foundation.layout.navigationBarsPadding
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
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipRect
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
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlin.math.abs
import kotlin.math.roundToInt

/** Vertical gap between adjacent inset-grouped rows (0.dp for iOS Cupertino grouped tables). */
val SkeinSegmentedGap: Dp = 0.dp

/** Extra bottom content padding so lists scroll cleanly past the docked iOS bottom tab bar. */
val SkeinFloatingChromeBottomPadding: Dp = 74.dp

/**
 * iOS Cupertino inset-grouped corner geometry: outer group corners 12.dp, inner adjacent seams 0.dp.
 * Single-item groups get 12.dp on all corners.
 */
fun skeinSegmentShape(
    index: Int,
    count: Int,
    outer: Dp = 12.dp,
    inner: Dp = 0.dp,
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
 * Draws a continuous 0.5.dp hairline outer border around virtualized [LazyColumn] items
 * belonging to an iOS inset-grouped section without double-stroking internal item seams.
 */
fun Modifier.skeinInsetGroupBorder(
    index: Int,
    count: Int,
    outerRadius: Dp = 12.dp,
    borderColor: Color,
): Modifier = this.drawWithContent {
    drawContent()
    if (count <= 0 || borderColor.alpha <= 0f) return@drawWithContent
    val strokePx = 0.5.dp.toPx()
    val half = strokePx / 2f
    val r = outerRadius.toPx()
    when {
        count == 1 -> {
            drawRoundRect(
                color = borderColor,
                topLeft = Offset(half, half),
                size = Size((size.width - strokePx).coerceAtLeast(0f), (size.height - strokePx).coerceAtLeast(0f)),
                cornerRadius = CornerRadius(r, r),
                style = Stroke(width = strokePx),
            )
        }
        index == 0 -> {
            clipRect(0f, 0f, size.width, size.height) {
                drawRoundRect(
                    color = borderColor,
                    topLeft = Offset(half, half),
                    size = Size((size.width - strokePx).coerceAtLeast(0f), size.height + r),
                    cornerRadius = CornerRadius(r, r),
                    style = Stroke(width = strokePx),
                )
            }
        }
        index >= count - 1 -> {
            clipRect(0f, 0f, size.width, size.height) {
                drawRoundRect(
                    color = borderColor,
                    topLeft = Offset(half, -r - half),
                    size = Size((size.width - strokePx).coerceAtLeast(0f), size.height + r),
                    cornerRadius = CornerRadius(r, r),
                    style = Stroke(width = strokePx),
                )
            }
        }
        else -> {
            drawLine(
                color = borderColor,
                start = Offset(half, 0f),
                end = Offset(half, size.height),
                strokeWidth = strokePx,
            )
            drawLine(
                color = borderColor,
                start = Offset(size.width - half, 0f),
                end = Offset(size.width - half, size.height),
                strokeWidth = strokePx,
            )
        }
    }
}

/**
 * iOS Cupertino Large Title navigation header (`24.sp` bold tight-tracking title + optional subtitle + compact actions).
 */
@Composable
fun SkeinScreenHeader(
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
                start = if (navigationIcon != null) 8.dp else 16.dp,
                end = 16.dp,
                top = 8.dp,
                bottom = 6.dp,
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
                style = MaterialTheme.typography.headlineMedium.copy(
                    fontSize = 24.sp,
                    lineHeight = 30.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = (-0.4).sp,
                ),
                color = colors.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (!subtitle.isNullOrBlank()) {
                Spacer(Modifier.height(1.dp))
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.bodySmall,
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
 * Clean, backgroundless back icon button (compact 30.dp footprint, crisp 18.dp arrow, zero filled circle).
 * Avoids Material 3 clickable Surface's 48.dp background inflation while keeping tactile press micro-scale.
 */
@Composable
fun SkeinBackButton(
    onClick: () -> Unit,
    contentDescription: String,
    modifier: Modifier = Modifier,
    tint: Color = SkeinTheme.colors.text,
    size: Dp = 30.dp,
    iconSize: Dp = 18.dp,
) {
    val interactionSource = remember { MutableInteractionSource() }
    Box(
        modifier = modifier
            .size(size)
            .clip(CircleShape)
            .skeinPressScale(interactionSource, pressedScale = 0.88f)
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
fun SkeinCompactSurface(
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
                    Modifier.skeinPressScale(interactionSource, pressedScale = pressedScale)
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
 * Compact circular icon button (`30.dp` default), with tactile press scale and optional badge count.
 * Uses a direct clipped Box instead of Material 3 clickable Surface so small icon buttons never
 * inflate their painted background circle to 48.dp.
 */
@Composable
fun SkeinTonalCircleButton(
    icon: ImageVector,
    contentDescription: String?,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    size: Dp = 30.dp,
    iconSize: Dp = 15.dp,
    enabled: Boolean = true,
    containerColor: Color = SkeinTheme.tokens.secondaryBtnBg,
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
                        Modifier.skeinPressScale(interactionSource, pressedScale = 0.92f)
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
 * iOS Cupertino grouped table section header (`12.5.sp` SemiBold label, optional count, animated collapse chevron).
 */
@Composable
fun SkeinSectionHeader(
    title: String,
    modifier: Modifier = Modifier,
    count: Int? = null,
    accentColor: Color = SkeinTheme.colors.textMuted,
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
            .padding(start = 20.dp, end = 16.dp, top = 14.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = title,
                style = MaterialTheme.typography.labelMedium.copy(
                    fontSize = 12.5.sp,
                    fontWeight = FontWeight.SemiBold,
                ),
                color = accentColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            if (count != null) {
                Text(
                    text = "$count",
                    style = MaterialTheme.typography.labelMedium,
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
                    .size(18.dp)
                    .rotate(chevronRotation),
            )
        }
    }
}

/**
 * iOS Cupertino inset-grouped card container (`12.dp` outer radius, `0.5.dp` hairline border,
 * `0.5.dp` inset dividers between rows).
 */
@Composable
fun SkeinSegmentedGroup(
    count: Int,
    modifier: Modifier = Modifier,
    horizontalPadding: Dp = 16.dp,
    outerRadius: Dp = 12.dp,
    innerRadius: Dp = 0.dp,
    item: @Composable (index: Int, shape: Shape) -> Unit,
) {
    if (count <= 0) return
    val tokens = SkeinTheme.tokens
    val groupShape = RoundedCornerShape(outerRadius)
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = horizontalPadding)
            .clip(groupShape),
        shape = groupShape,
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            for (i in 0 until count) {
                item(i, skeinSegmentShape(i, count, outer = outerRadius, inner = innerRadius))
                if (i < count - 1) {
                    HorizontalDivider(
                        thickness = 0.5.dp,
                        color = tokens.hairlineBorder,
                        modifier = Modifier.padding(start = 16.dp),
                    )
                }
            }
        }
    }
}

/**
 * iOS Cupertino inset-grouped table cell surface with crisp highlight feedback and optional inset divider.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SkeinSegmentedRow(
    shape: Shape,
    modifier: Modifier = Modifier,
    selected: Boolean = false,
    containerColor: Color = SkeinTheme.cardBg,
    selectedContainerColor: Color = SkeinTheme.tokens.insetSidebarSelectedBg,
    contentPadding: PaddingValues = PaddingValues(horizontal = 16.dp, vertical = 13.dp),
    onClick: (() -> Unit)? = null,
    onLongClick: (() -> Unit)? = null,
    showBottomDivider: Boolean = false,
    dividerStartIndent: Dp = 16.dp,
    content: @Composable () -> Unit,
) {
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val targetBg = when {
        selected -> selectedContainerColor
        pressed && (onClick != null || onLongClick != null) -> tokens.insetSidebarHoverBg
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
                    Modifier.skeinPressScale(interactionSource, pressedScale = 0.996f)
                } else {
                    Modifier
                },
            )
            .clip(shape)
            .then(clickableMod),
        shape = shape,
        color = bg,
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(contentPadding),
            ) {
                content()
            }
            if (showBottomDivider) {
                HorizontalDivider(
                    thickness = 0.5.dp,
                    color = tokens.hairlineBorder,
                    modifier = Modifier.padding(start = dividerStartIndent),
                )
            }
        }
    }
}

/**
 * Clean iOS squircle icon tile (`34.dp` default, subtle tint wash).
 */
@Composable
fun SkeinIconTile(
    icon: ImageVector,
    tint: Color = SkeinTheme.colors.activeControlTint,
    modifier: Modifier = Modifier,
    size: Dp = 34.dp,
    iconSize: Dp = 18.dp,
    cornerRadius: Dp = 9.dp,
) {
    val alpha = if (SkeinTheme.colors.isDark) 0.16f else 0.09f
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
 * Compact rounded squircle harness tile tinted by stable project identity palette.
 */
@Composable
fun SkeinHarnessTile(
    harness: String,
    projectName: String,
    modifier: Modifier = Modifier,
    size: Dp = 36.dp,
    brand: SkeinBrandId? = null,
) {
    val colors = SkeinTheme.colors
    val palette = SkeinTheme.tokens.identityPalette
    val tone = if (palette.isNotEmpty()) {
        palette[stableIdentityHash(projectName.ifBlank { harness }, palette.size)]
    } else {
        colors.activeControlTint
    }
    val washAlpha = if (colors.isDark) 0.16f else 0.10f
    val logoSize = (size.value * 0.48f).coerceAtLeast(14f).dp
    val corner = (size.value * 0.26f).coerceAtLeast(8f).dp
    Box(
        modifier = modifier
            .size(size)
            .clip(RoundedCornerShape(corner))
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
 * Compact project identity squircle for session row sublines (18.dp default).
 */
@Composable
fun SkeinProjectTile(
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
 * Compact iOS filter pill (`26.dp` height, monochrome primary fill when selected,
 * `0.5.dp` hairline border on cardBg when unselected).
 */
@Composable
fun SkeinActionPill(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    count: Int? = null,
    icon: ImageVector? = null,
    leadingContent: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val container by animateColorAsState(
        targetValue = if (selected) tokens.primaryBtnBg else SkeinTheme.cardBg,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "skein-pill-bg",
    )
    val fg by animateColorAsState(
        targetValue = if (selected) tokens.primaryBtnText else colors.text,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "skein-pill-fg",
    )
    SkeinCompactSurface(
        onClick = onClick,
        shape = CircleShape,
        color = container,
        contentColor = fg,
        border = if (selected) null else BorderStroke(0.5.dp, tokens.hairlineBorder),
        modifier = modifier,
    ) {
        Row(
            modifier = Modifier
                .heightIn(min = 26.dp)
                .padding(horizontal = 9.dp, vertical = 3.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            if (leadingContent != null) {
                leadingContent()
            } else if (icon != null) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    modifier = Modifier.size(12.dp),
                )
            }
            Text(
                text = label,
                style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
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
                                colors.surfaceInset
                            },
                        )
                        .padding(horizontal = 4.dp, vertical = 0.5.dp),
                ) {
                    Text(
                        text = "$count",
                        style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp),
                        color = if (selected) fg else colors.textMuted,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }
    }
}

/**
 * iOS `UISegmentedControl` switcher (`28.dp` rounded-8 track + spring-animated rounded-6 thumb).
 */
@Composable
fun SkeinSlidingPillBar(
    labels: List<String>,
    selectedIndex: Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier,
    height: Dp = 28.dp,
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
    val tokens = SkeinTheme.tokens
    val bounds = remember(labels.size) { mutableStateMapOf<Int, Rect>() }
    val density = LocalDensity.current

    val animatedPosition by animateFloatAsState(
        targetValue = clampedIndex.toFloat(),
        animationSpec = SkeinMotion.spatialSpring(reducedMotion),
        label = "sliding-pill-pos",
    )

    val trackShape = RoundedCornerShape(8.dp)
    val thumbShape = RoundedCornerShape(6.dp)
    val thumbFill = if (colors.isDark) colors.surfaceHover else colors.surface

    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(height)
            .clip(trackShape)
            .background(tokens.sliderTrackBg)
            .padding(2.dp),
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
                    .width(with(density) { widthPx.toDp() })
                    .fillMaxHeight()
                    .clip(thumbShape)
                    .background(thumbFill)
                    .border(0.5.dp, tokens.hairlineBorder, thumbShape),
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
                        .padding(horizontal = 2.dp)
                        .onGloballyPositioned { coords -> bounds[idx] = coords.boundsInParent() }
                        .clip(thumbShape)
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
                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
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
                                .background(colors.activeControlTint),
                        )
                    }
                    if (badge > 0) {
                        Spacer(Modifier.width(4.dp))
                        Box(
                            modifier = Modifier
                                .clip(CircleShape)
                                .background(tokens.secondaryBtnBg)
                                .padding(horizontal = 4.dp, vertical = 0.5.dp),
                        ) {
                            Text(
                                text = "$badge",
                                style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.sp),
                                color = colors.activeControlTint,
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
 * Floating search pill bar (`56.dp`, `CircleShape`, `surfaceContainerHigh`).
 */
@Composable
fun SkeinSearchPillBar(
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
            .skeinPressScale(interactionSource, pressedScale = 0.99f),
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

enum class SkeinNavIconKind {
    SESSIONS,
    HOSTS,
    APPROVALS,
    SETTINGS,
}

/**
 * Crisp minimalist vector tab glyph that renders with a delicate thin stroke (`1.3.dp`)
 * when unfocused and smoothly thickens to a bold stroke (`2.35.dp`) when focused.
 */
@Composable
fun SkeinNavTabGlyph(
    kind: SkeinNavIconKind,
    selected: Boolean,
    tint: Color,
    modifier: Modifier = Modifier,
) {
    val reducedMotion = rememberReducedMotion()
    val strokeDp by animateFloatAsState(
        targetValue = if (selected) 2.35f else 1.25f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "nav-glyph-stroke",
    )
    Canvas(modifier = modifier.size(21.dp)) {
        val w = size.width
        val h = size.height
        val strokePx = strokeDp.dp.toPx()
        val stroke = Stroke(
            width = strokePx,
            cap = StrokeCap.Round,
            join = StrokeJoin.Round,
        )
        when (kind) {
            SkeinNavIconKind.SESSIONS -> {
                // Speech bubble with two clean message lines
                val path = Path().apply {
                    val left = w * 0.14f
                    val top = h * 0.16f
                    val right = w * 0.86f
                    val bottom = h * 0.72f
                    val r = w * 0.14f
                    moveTo(left + r, top)
                    lineTo(right - r, top)
                    quadraticTo(right, top, right, top + r)
                    lineTo(right, bottom - r)
                    quadraticTo(right, bottom, right - r, bottom)
                    lineTo(w * 0.44f, bottom)
                    lineTo(w * 0.24f, h * 0.86f)
                    lineTo(w * 0.26f, bottom)
                    lineTo(left + r, bottom)
                    quadraticTo(left, bottom, left, bottom - r)
                    lineTo(left, top + r)
                    quadraticTo(left, top, left + r, top)
                    close()
                }
                drawPath(path = path, color = tint, style = stroke)
                drawLine(
                    color = tint,
                    start = Offset(w * 0.32f, h * 0.38f),
                    end = Offset(w * 0.68f, h * 0.38f),
                    strokeWidth = strokePx * 0.92f,
                    cap = StrokeCap.Round,
                )
                drawLine(
                    color = tint,
                    start = Offset(w * 0.32f, h * 0.54f),
                    end = Offset(w * 0.56f, h * 0.54f),
                    strokeWidth = strokePx * 0.92f,
                    cap = StrokeCap.Round,
                )
            }

            SkeinNavIconKind.HOSTS -> {
                // Two stacked server racks with indicator dots
                val padX = w * 0.14f
                val boxW = w - padX * 2f
                val boxH = h * 0.29f
                val corner = CornerRadius(w * 0.11f, w * 0.11f)
                val topY = h * 0.16f
                val botY = h * 0.55f
                drawRoundRect(
                    color = tint,
                    topLeft = Offset(padX, topY),
                    size = Size(boxW, boxH),
                    cornerRadius = corner,
                    style = stroke,
                )
                drawRoundRect(
                    color = tint,
                    topLeft = Offset(padX, botY),
                    size = Size(boxW, boxH),
                    cornerRadius = corner,
                    style = stroke,
                )
                val dotR = if (selected) w * 0.055f else w * 0.042f
                drawCircle(color = tint, radius = dotR, center = Offset(w * 0.30f, topY + boxH * 0.5f))
                drawCircle(color = tint, radius = dotR, center = Offset(w * 0.30f, botY + boxH * 0.5f))
                drawLine(
                    color = tint,
                    start = Offset(w * 0.46f, topY + boxH * 0.5f),
                    end = Offset(w * 0.72f, topY + boxH * 0.5f),
                    strokeWidth = strokePx * 0.9f,
                    cap = StrokeCap.Round,
                )
                drawLine(
                    color = tint,
                    start = Offset(w * 0.46f, botY + boxH * 0.5f),
                    end = Offset(w * 0.72f, botY + boxH * 0.5f),
                    strokeWidth = strokePx * 0.9f,
                    cap = StrokeCap.Round,
                )
            }

            SkeinNavIconKind.APPROVALS -> {
                // Crisp circle with centered checkmark
                val radius = w * 0.36f
                drawCircle(
                    color = tint,
                    radius = radius,
                    center = Offset(w * 0.5f, h * 0.5f),
                    style = stroke,
                )
                val check = Path().apply {
                    moveTo(w * 0.34f, h * 0.51f)
                    lineTo(w * 0.46f, h * 0.63f)
                    lineTo(w * 0.67f, h * 0.39f)
                }
                drawPath(path = check, color = tint, style = stroke)
            }

            SkeinNavIconKind.SETTINGS -> {
                // Clean minimalist 3-slider control icon (crisp at thin & bold weights)
                val rows = listOf(
                    Triple(h * 0.25f, w * 0.36f, w * 0.085f),
                    Triple(h * 0.50f, w * 0.64f, w * 0.085f),
                    Triple(h * 0.75f, w * 0.42f, w * 0.085f),
                )
                val left = w * 0.14f
                val right = w * 0.86f
                rows.forEach { (y, knobX, knobR) ->
                    if (knobX - knobR > left) {
                        drawLine(
                            color = tint,
                            start = Offset(left, y),
                            end = Offset(knobX - knobR, y),
                            strokeWidth = strokePx,
                            cap = StrokeCap.Round,
                        )
                    }
                    if (knobX + knobR < right) {
                        drawLine(
                            color = tint,
                            start = Offset(knobX + knobR, y),
                            end = Offset(right, y),
                            strokeWidth = strokePx,
                            cap = StrokeCap.Round,
                        )
                    }
                    drawCircle(
                        color = tint,
                        radius = knobR,
                        center = Offset(knobX, y),
                        style = stroke,
                    )
                }
            }
        }
    }
}

/**
 * Slim, refined Cupertino-inspired toggle switch (`38.dp x 22.dp`, `18.dp` thumb),
 * replacing Material 3's bulky `52.dp x 32.dp` switch across settings and sheets.
 */
@Composable
fun SkeinSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val trackWidth = 38.dp
    val trackHeight = 22.dp
    val thumbSize = 18.dp
    val thumbInset = 2.dp
    val travelPx = with(LocalDensity.current) { (trackWidth - thumbSize - thumbInset * 2).toPx() }

    val progress by animateFloatAsState(
        targetValue = if (checked) 1f else 0f,
        animationSpec = SkeinMotion.fastSpatialSpring(reducedMotion),
        label = "skein-switch-pos",
    )
    val trackColor by animateColorAsState(
        targetValue = if (checked) tokens.primaryBtnBg else tokens.sliderTrackBg,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "skein-switch-track",
    )
    val thumbColor by animateColorAsState(
        targetValue = if (checked) {
            tokens.primaryBtnText
        } else if (colors.isDark) {
            colors.textMuted
        } else {
            colors.surface
        },
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "skein-switch-thumb",
    )
    val interactionSource = remember { MutableInteractionSource() }

    Box(
        modifier = modifier
            .alpha(if (enabled) 1f else 0.45f)
            .size(width = trackWidth, height = trackHeight)
            .clip(CircleShape)
            .background(trackColor)
            .then(
                if (!checked) {
                    Modifier.border(0.5.dp, tokens.hairlineBorder, CircleShape)
                } else {
                    Modifier
                },
            )
            .toggleable(
                value = checked,
                enabled = enabled,
                role = Role.Switch,
                interactionSource = interactionSource,
                indication = null,
                onValueChange = onCheckedChange,
            )
            .padding(thumbInset),
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(
            modifier = Modifier
                .offset { IntOffset((travelPx * progress).roundToInt(), 0) }
                .size(thumbSize)
                .shadow(elevation = 1.dp, shape = CircleShape, clip = false)
                .clip(CircleShape)
                .background(thumbColor),
        )
    }
}

data class SkeinFloatingNavItem(
    val label: String,
    val icon: ImageVector,
    val selected: Boolean,
    val badgeCount: Int = 0,
    val onClick: () -> Unit,
    val selectedIcon: ImageVector = icon,
    val iconKind: SkeinNavIconKind? = null,
)

/**
 * iOS Cupertino docked bottom tab bar (`UITabBar`) with `0.5.dp` top hairline border,
 * compact `48.dp` row height, pale thin-stroke icons when unfocused, and crisp bold-stroke
 * monochrome icons when focused.
 */
@Composable
fun SkeinFloatingNavBar(
    items: List<SkeinFloatingNavItem>,
    modifier: Modifier = Modifier,
    trailing: (@Composable () -> Unit)? = null,
) {
    if (items.isEmpty()) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val focusedInk = tokens.primaryBtnBg
    val unfocusedInk = colors.textMuted.copy(alpha = 0.48f)

    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(colors.headerBg.copy(alpha = 0.96f)),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(0.5.dp)
                .background(tokens.hairlineBorder),
        )
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .height(48.dp)
                .padding(horizontal = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            items.forEach { item ->
                val fg by animateColorAsState(
                    targetValue = if (item.selected) focusedInk else unfocusedInk,
                    animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                    label = "ios-tab-fg",
                )
                val interaction = remember { MutableInteractionSource() }
                Column(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .skeinPressScale(interaction, pressedScale = 0.96f)
                        .clickable(
                            interactionSource = interaction,
                            indication = null,
                            role = Role.Tab,
                            onClick = item.onClick,
                        ),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                ) {
                    val renderIcon: @Composable () -> Unit = {
                        if (item.iconKind != null) {
                            SkeinNavTabGlyph(
                                kind = item.iconKind,
                                selected = item.selected,
                                tint = fg,
                            )
                        } else {
                            Icon(
                                imageVector = if (item.selected) item.selectedIcon else item.icon,
                                contentDescription = null,
                                tint = fg,
                                modifier = Modifier.size(if (item.selected) 21.dp else 19.dp),
                            )
                        }
                    }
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
                            renderIcon()
                        }
                    } else {
                        renderIcon()
                    }
                    Text(
                        text = item.label,
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                            fontSize = 10.sp,
                            lineHeight = 12.sp,
                        ),
                        fontWeight = if (item.selected) FontWeight.Bold else FontWeight.Normal,
                        color = fg,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            if (trailing != null) {
                Spacer(Modifier.width(8.dp))
                trailing()
            }
        }
    }
}

/**
 * Smoothly fades background color behind the status bar as the list scrolls under it.
 */
@Composable
fun BoxScope.SkeinStatusBarScrim(
    scrolled: Boolean,
    color: Color = SkeinTheme.colors.background,
) {
    val reducedMotion = rememberReducedMotion()
    val scrimColor by animateColorAsState(
        targetValue = if (scrolled) color else color.copy(alpha = 0f),
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "skein-status-scrim",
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
fun BoxScope.SkeinBottomGradientScrim(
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
 * Pill-shaped status banner (e.g., offline / syncing / queued notice above composer).
 */
@Composable
fun SkeinStatusBannerPill(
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
 * Clean empty state (icon + expressive title + optional body + optional pill action).
 */
@Composable
fun SkeinEmptyState(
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
                .size(48.dp)
                .clip(RoundedCornerShape(12.dp))
                .background(colors.surfaceInset)
                .border(0.5.dp, SkeinTheme.tokens.hairlineBorder, RoundedCornerShape(12.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier.size(22.dp),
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
