package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.Image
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
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsTopHeight
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.State
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.ClipOp
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Fill
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.boundsInParent
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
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
import dev.chrisbanes.haze.HazeState
import dev.chrisbanes.haze.HazeStyle
import dev.chrisbanes.haze.HazeTint
import dev.chrisbanes.haze.hazeEffect
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.platformBackdropBlurSupported
import io.github.xinghe98.skein.ui.theme.EaseOutExpo
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.Space5
import io.github.xinghe98.skein.ui.theme.Space6
import io.github.xinghe98.skein.ui.theme.SpaceSnug
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.WcagAaMinContrast
import io.github.xinghe98.skein.ui.theme.ensureContrastOnSurfaces
import io.github.xinghe98.skein.ui.theme.mixOklab
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlin.math.abs
import kotlin.math.roundToInt

/** Vertical gap between adjacent inset-grouped rows (0.dp for iOS Cupertino grouped tables). */
val SkeinSegmentedGap: Dp = 0.dp

/** Height of the floating translucent bottom tab pill. 58.dp leaves a 48.dp hit target inside the 5.dp inset. */
val SkeinBottomNavBarHeight: Dp = 58.dp

/** Gap between the floating bottom tab pill and the system navigation bar inset. */
val SkeinFloatingNavBarBottomGap: Dp = 8.dp

/** Vertical space the floating bottom tab pill reserves above system navigation bar insets. */
val SkeinBottomNavBarFootprint: Dp = SkeinBottomNavBarHeight + SkeinFloatingNavBarBottomGap

/** Extra bottom content padding so lists scroll cleanly past the docked bottom tab bar. */
val SkeinFloatingChromeBottomPadding: Dp = 80.dp

/**
 * Renders a UI subtree in a desaturated grayscale + muted opacity disabled visual state
 * while exposing disabled accessibility semantics.
 *
 * When [consumePointerEvents] is true (default), all touch/pointer events are also intercepted
 * at [PointerEventPass.Initial] to lock an entire pane. Set [consumePointerEvents] to false
 * when applying this modifier to individual disabled rows inside a scrollable container (such
 * as a `LazyColumn`) where interactive descendants already pass `enabled = false` / `onClick = null`,
 * so vertical scroll drags starting on the disabled row still scroll the list smoothly.
 *
 * When [disabled] is false and settled, draws content directly with zero offscreen layer cost.
 */
fun Modifier.skeinDisabledGrayscale(
    disabled: Boolean,
    disabledAlpha: Float = 0.46f,
    consumePointerEvents: Boolean = true,
): Modifier = composed {
    val reducedMotion = rememberReducedMotion()
    val progress by animateFloatAsState(
        targetValue = if (disabled) 1f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "skein-disabled-grayscale",
    )
    val layerPaint = remember { Paint() }
    val colorMatrix = remember { ColorMatrix() }

    this
        .drawWithContent {
            if (progress <= 0.001f) {
                drawContent()
            } else {
                colorMatrix.setToSaturation((1f - progress).coerceIn(0f, 1f))
                layerPaint.colorFilter = ColorFilter.colorMatrix(colorMatrix)
                layerPaint.alpha = 1f - (1f - disabledAlpha) * progress
                drawIntoCanvas { canvas ->
                    canvas.saveLayer(
                        bounds = Rect(Offset.Zero, size),
                        paint = layerPaint,
                    )
                    try {
                        drawContent()
                    } finally {
                        canvas.restore()
                    }
                }
            }
        }
        .pointerInput(disabled, consumePointerEvents) {
            if (!disabled || !consumePointerEvents) return@pointerInput
            awaitPointerEventScope {
                while (true) {
                    val event = awaitPointerEvent(PointerEventPass.Initial)
                    event.changes.forEach { it.consume() }
                }
            }
        }
        .then(
            if (disabled) {
                Modifier.semantics { this.disabled() }
            } else {
                Modifier
            },
        )
}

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
    minTouchTarget: Dp = 44.dp,
) {
    val interactionSource = remember { MutableInteractionSource() }
    val touchSize = if (minTouchTarget > size) minTouchTarget else size
    Box(
        modifier = modifier
            .defaultMinSize(minWidth = touchSize, minHeight = touchSize)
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
    minTouchTarget: Dp = 44.dp,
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
    val touchSize = if (minTouchTarget > size) minTouchTarget else size

    val button: @Composable () -> Unit = {
        Box(
            modifier = modifier
                .defaultMinSize(minWidth = touchSize, minHeight = touchSize)
                .clip(CircleShape)
                .clickable(
                    enabled = enabled,
                    interactionSource = interactionSource,
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                ),
            contentAlignment = Alignment.Center,
        ) {
            Box(
                modifier = Modifier
                    .size(size)
                    .then(
                        if (enabled) {
                            Modifier.skeinPressScale(interactionSource, pressedScale = 0.92f)
                        } else {
                            Modifier
                        },
                    )
                    .clip(CircleShape)
                    .background(resolvedContainer),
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
    leadingIcon: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val chevronRotation = SkeinMotion.rememberChevronRotation(
        expanded = collapsed != true,
        collapsedDeg = -90f,
        expandedDeg = 0f,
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
            if (leadingIcon != null) {
                leadingIcon()
            }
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
    dividerStartIndent: Dp = 16.dp,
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
                        modifier = Modifier.padding(start = dividerStartIndent),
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
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val interactionSource = remember { MutableInteractionSource() }
    val pressed by interactionSource.collectIsPressedAsState()
    val targetBg = when {
        selected -> selectedContainerColor
        pressed && (onClick != null || onLongClick != null) -> tokens.surfacePressed
        else -> containerColor
    }
    val bg by animateColorAsState(
        targetValue = targetBg,
        animationSpec = when {
            reducedMotion -> snap()
            pressed -> tween(durationMillis = SkeinMotion.ExitFastMs / 2, easing = EaseOutExpo)
            else -> SkeinMotion.fastEffectsSpec(false)
        },
        label = "seg-row-bg",
    )
    val pressIndication = ripple(color = colors.text.copy(alpha = 0.12f))

    val clickableMod = when {
        onClick != null && onLongClick != null -> Modifier.combinedClickable(
            interactionSource = interactionSource,
            indication = pressIndication,
            onClick = onClick,
            onLongClick = onLongClick,
        )
        onClick != null -> Modifier.clickable(
            interactionSource = interactionSource,
            indication = pressIndication,
            onClick = onClick,
        )
        else -> Modifier
    }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .then(
                if (onClick != null || onLongClick != null) {
                    Modifier.skeinPressScale(interactionSource, pressedScale = 0.98f)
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
 * Renders the decoded repository logo PNG when available, falling back to a tinted monogram squircle.
 */
@Composable
fun SkeinProjectTile(
    name: String,
    modifier: Modifier = Modifier,
    size: Dp = 18.dp,
    iconPngBase64: String = "",
    iconHash: String = "",
) {
    val corner = (size.value * 0.30f).dp
    val iconBitmap = remember(iconHash, iconPngBase64) {
        if (iconPngBase64.isNotBlank()) {
            ProjectIconBitmapCache.getOrDecode(iconHash, iconPngBase64)
        } else {
            null
        }
    }
    if (iconBitmap != null) {
        Image(
            bitmap = iconBitmap,
            contentDescription = null,
            contentScale = ContentScale.Fit,
            modifier = modifier
                .size(size)
                .clip(RoundedCornerShape(corner)),
        )
        return
    }
    val colors = SkeinTheme.colors
    val palette = SkeinTheme.tokens.identityPalette
    val tone = if (palette.isNotEmpty()) {
        palette[stableIdentityHash(name, palette.size)]
    } else {
        colors.accent
    }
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
    enabled: Boolean = true,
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
        enabled = enabled,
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
 * Quiet borderless inline "⌃ Collapse / 收起" text button for placement on the right edge
 * of an existing footer row (e.g. alongside the raw-payload disclosure toggle on colleague drawers).
 */
@Composable
fun SkeinInlineCollapseButton(
    onCollapse: () -> Unit,
    modifier: Modifier = Modifier,
    label: String = skeinString(SkeinStr.common_collapse),
) {
    val colors = SkeinTheme.colors
    val interactionSource = remember { MutableInteractionSource() }
    Row(
        modifier = modifier
            .heightIn(min = 30.dp)
            .clip(RoundedCornerShape(6.dp))
            .skeinPressScale(interactionSource, pressedScale = 0.96f)
            .clickable(
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClick = onCollapse,
            )
            .padding(horizontal = 8.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        Icon(
            imageVector = Icons.Outlined.KeyboardArrowUp,
            contentDescription = null,
            tint = colors.textMuted,
            modifier = Modifier.size(15.dp),
        )
        Text(
            text = label,
            color = colors.textMuted,
            style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            softWrap = false,
        )
    }
}

/**
 * Quiet borderless bottom-of-card collapse strip (`⌃ 收起` / `⌃ Collapse`) so users can fold
 * tall expanded timeline/review cards directly from the bottom without scrolling back up.
 */
@Composable
fun SkeinExpandedCollapseFooter(
    onCollapse: () -> Unit,
    modifier: Modifier = Modifier,
    showTopDivider: Boolean = true,
    label: String = skeinString(SkeinStr.common_collapse),
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val interactionSource = remember { MutableInteractionSource() }
    Column(modifier = modifier.fillMaxWidth()) {
        if (showTopDivider) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(0.5.dp)
                    .background(tokens.hairlineBorder),
            )
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 32.dp)
                .clip(RoundedCornerShape(6.dp))
                .skeinPressScale(interactionSource, pressedScale = 0.98f)
                .clickable(
                    interactionSource = interactionSource,
                    indication = null,
                    role = Role.Button,
                    onClick = onCollapse,
                )
                .padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp, Alignment.CenterHorizontally),
        ) {
            Icon(
                imageVector = Icons.Outlined.KeyboardArrowUp,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier.size(15.dp),
            )
            Text(
                text = label,
                color = colors.textMuted,
                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
            )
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
        animationSpec = SkeinMotion.fastSpatialFloatSpring(reducedMotion),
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
                        .onGloballyPositioned { coords ->
                            val rect = coords.boundsInParent()
                            if (bounds[idx] != rect) bounds[idx] = rect
                        }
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
    USAGE,
    SETTINGS,
}

/**
 * Calibrated frosted-glass chrome & focused/unfocused ink tokens shared between the floating
 * phone bottom tab pill (`SkeinFloatingNavBar`) and expanded tablet `NavigationRail`.
 *
 * [barSurface] is the translucent frost wash layered over the real-time Gaussian backdrop blur
 * ([barBlurRadius] + [barNoiseFactor]); [barFallbackSurface] is used automatically when real
 * backdrop blur is unavailable (e.g., pre-API-31 Android or standalone previews).
 * [barWorstCaseSurfaces] are [barSurface]'s composites over the large screen/card fills that
 * scroll underneath, used to keep unfocused ink WCAG AA-legible.
 */
@Immutable
data class SkeinNavTabStyle(
    val barSurface: Color,
    val barFallbackSurface: Color,
    val barOpaqueSurface: Color,
    val barWorstCaseSurfaces: List<Color>,
    val barBlurRadius: Dp,
    val barNoiseFactor: Float,
    val barBorder: Color,
    val barBorderTop: Color,
    val barBorderBottom: Color,
    val barInnerHighlightTop: Color,
    val barSheen: Color,
    val barSheenBottom: Color,
    val barHalo: Color,
    val activeCapsuleBg: Color,
    val activeCapsuleGlassBg: Color,
    val activeCapsuleBorder: Color,
    val activeCapsuleBorderTop: Color,
    val activeCapsuleSheen: Color,
    val pressedUnfocusedBg: Color,
    val focusedInk: Color,
    val unfocusedInk: Color,
)

internal fun shouldEnableNavBackdropBlur(
    platformBlurSupported: Boolean,
    inDetail: Boolean,
    detailTransitionActive: Boolean,
    interactivePopDragging: Boolean,
    mainTabScrollInProgress: Boolean = false,
    nativeBottomTabBarActive: Boolean = false,
): Boolean = platformBlurSupported &&
    !nativeBottomTabBarActive &&
    !inDetail &&
    !detailTransitionActive &&
    !interactivePopDragging &&
    !mainTabScrollInProgress

/**
 * Observes [LazyListState.isScrollInProgress] via [snapshotFlow] + [distinctUntilChanged] so
 * callers react strictly on scroll start/stop transitions rather than every frame or pixel offset.
 */
@Composable
internal fun ReportListScrollInProgress(
    listState: LazyListState,
    onScrollInProgressChanged: ((Boolean) -> Unit)?,
) {
    if (onScrollInProgressChanged == null) return
    val latestCallback by rememberUpdatedState(onScrollInProgressChanged)
    LaunchedEffect(listState) {
        snapshotFlow { listState.isScrollInProgress }
            .distinctUntilChanged()
            .collect { scrolling ->
                latestCallback(scrolling)
            }
    }
    DisposableEffect(listState) {
        onDispose {
            latestCallback(false)
        }
    }
}

/**
 * Derives WCAG-compliant frosted-glass chrome and focused/unfocused navigation tab tokens
 * from [SkeinColors].
 *
 * - Glass body uses real backdrop blur (`24.dp`) + micro-etched grain (`noiseFactor`) +
 *   calibrated frost tint, framed by a directional specular rim and top inner bevel highlight.
 * - Focused tabs use high-contrast primary monochrome ink on a sculpted frosted tonal capsule.
 * - Unfocused tabs use a calm, WCAG AA-legible muted neutral (never ghosted/disabled) so
 *   labels remain crisp over blurred scrolling content while leaving strong visual headroom
 *   for the active state.
 */
fun skeinNavTabStyle(colors: SkeinColors): SkeinNavTabStyle {
    val barOpaque = (if (colors.isDark) colors.surface else colors.headerBg).copy(alpha = 1f)
    val barSurface = barOpaque.copy(alpha = if (colors.isDark) 0.62f else 0.68f)
    val barFallbackSurface = barOpaque.copy(alpha = if (colors.isDark) 0.90f else 0.92f)
    val barWorstCaseSurfaces = listOf(
        colors.background,
        colors.surface,
        colors.surfaceInset,
    ).map { underlay -> barSurface.compositeOver(underlay.copy(alpha = 1f)) }
    val activeCapsuleBg = mixOklab(
        barOpaque,
        colors.text,
        if (colors.isDark) 0.12f else 0.068f,
    ).copy(alpha = 1f)
    val activeCapsuleGlassBg = activeCapsuleBg.copy(alpha = if (colors.isDark) 0.76f else 0.84f)
    val activeCapsuleBorderTop = colors.text.copy(alpha = if (colors.isDark) 0.18f else 0.075f)
    val activeCapsuleBorder = colors.text.copy(alpha = if (colors.isDark) 0.075f else 0.045f)
    val activeCapsuleSheen = if (colors.isDark) {
        colors.text.copy(alpha = 0.055f)
    } else {
        colors.surface.copy(alpha = 0.45f)
    }
    val pressedUnfocusedBg = colors.text.copy(alpha = if (colors.isDark) 0.055f else 0.035f)
    val rawUnfocused = mixOklab(
        barOpaque,
        colors.textMuted,
        if (colors.isDark) 0.80f else 0.84f,
    ).copy(alpha = 1f)
    val unfocusedInk = ensureContrastOnSurfaces(
        fg = rawUnfocused,
        surfaces = listOf(barOpaque) + barWorstCaseSurfaces,
        dark = colors.isDark,
        minRatio = WcagAaMinContrast,
        checkPill = false,
    )
    val dropScrim = colors.tokens.dropScrim
    return SkeinNavTabStyle(
        barSurface = barSurface,
        barFallbackSurface = barFallbackSurface,
        barOpaqueSurface = barOpaque,
        barWorstCaseSurfaces = barWorstCaseSurfaces,
        barBlurRadius = 24.dp,
        barNoiseFactor = if (colors.isDark) 0.055f else 0.032f,
        barBorder = colors.text.copy(alpha = if (colors.isDark) 0.08f else 0.10f),
        barBorderTop = colors.text.copy(alpha = if (colors.isDark) 0.24f else 0.09f),
        barBorderBottom = colors.text.copy(alpha = if (colors.isDark) 0.13f else 0.16f),
        barInnerHighlightTop = if (colors.isDark) {
            colors.text.copy(alpha = 0.11f)
        } else {
            colors.surface.copy(alpha = 0.88f)
        },
        barSheen = if (colors.isDark) {
            colors.text.copy(alpha = 0.075f)
        } else {
            colors.surface.copy(alpha = 0.52f)
        },
        barSheenBottom = if (colors.isDark) {
            colors.text.copy(alpha = 0.025f)
        } else {
            colors.surface.copy(alpha = 0.18f)
        },
        barHalo = dropScrim.copy(alpha = dropScrim.alpha * if (colors.isDark) 0.78f else 0.62f),
        activeCapsuleBg = activeCapsuleBg,
        activeCapsuleGlassBg = activeCapsuleGlassBg,
        activeCapsuleBorder = activeCapsuleBorder,
        activeCapsuleBorderTop = activeCapsuleBorderTop,
        activeCapsuleSheen = activeCapsuleSheen,
        pressedUnfocusedBg = pressedUnfocusedBg,
        focusedInk = colors.tokens.primaryBtnBg,
        unfocusedInk = unfocusedInk,
    )
}

/**
 * Dual-state vector navigation glyph: crisp hollow outline (`1.55.dp`) when unfocused,
 * morphing smoothly into a solid filled silhouette with true transparent (`BlendMode.DstOut`)
 * negative-space interior cutouts when focused.
 */
@Composable
fun SkeinNavTabGlyph(
    kind: SkeinNavIconKind,
    selected: Boolean,
    tint: Color,
    modifier: Modifier = Modifier,
) {
    val reducedMotion = rememberReducedMotion()
    val fillProgress by animateFloatAsState(
        targetValue = if (selected) 1f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "nav-glyph-fill",
    )
    Canvas(
        modifier = modifier
            .size(21.dp)
            .graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen },
    ) {
        val w = size.width
        val h = size.height
        val outlineStrokePx = 1.55.dp.toPx()
        val detailStrokePx = 1.4.dp.toPx()
        val cutoutStrokePx = 1.65.dp.toPx()
        val outlineStroke = Stroke(
            width = outlineStrokePx,
            cap = StrokeCap.Round,
            join = StrokeJoin.Round,
        )
        val fillAlpha = fillProgress.coerceIn(0f, 1f)
        val outlineAlpha = (1f - fillAlpha).coerceIn(0f, 1f)

        when (kind) {
            SkeinNavIconKind.SESSIONS -> {
                val bubblePath = Path().apply {
                    val left = w * 0.13f
                    val top = h * 0.14f
                    val right = w * 0.87f
                    val bottom = h * 0.72f
                    val r = w * 0.16f
                    moveTo(left + r, top)
                    lineTo(right - r, top)
                    quadraticTo(right, top, right, top + r)
                    lineTo(right, bottom - r)
                    quadraticTo(right, bottom, right - r, bottom)
                    lineTo(w * 0.44f, bottom)
                    lineTo(w * 0.22f, h * 0.87f)
                    lineTo(w * 0.25f, bottom)
                    lineTo(left + r, bottom)
                    quadraticTo(left, bottom, left, bottom - r)
                    lineTo(left, top + r)
                    quadraticTo(left, top, left + r, top)
                    close()
                }
                if (fillAlpha > 0.01f) {
                    val fillTint = tint.copy(alpha = tint.alpha * fillAlpha)
                    drawPath(path = bubblePath, color = fillTint, style = Fill)
                    drawPath(
                        path = bubblePath,
                        color = fillTint,
                        style = Stroke(width = 0.6.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
                    )
                    drawLine(
                        color = fillTint,
                        start = Offset(w * 0.31f, h * 0.36f),
                        end = Offset(w * 0.69f, h * 0.36f),
                        strokeWidth = cutoutStrokePx,
                        cap = StrokeCap.Round,
                        blendMode = BlendMode.DstOut,
                    )
                    drawLine(
                        color = fillTint,
                        start = Offset(w * 0.31f, h * 0.52f),
                        end = Offset(w * 0.55f, h * 0.52f),
                        strokeWidth = cutoutStrokePx,
                        cap = StrokeCap.Round,
                        blendMode = BlendMode.DstOut,
                    )
                }
                if (outlineAlpha > 0.01f) {
                    val lineTint = tint.copy(alpha = tint.alpha * outlineAlpha)
                    drawPath(path = bubblePath, color = lineTint, style = outlineStroke)
                    drawLine(
                        color = lineTint,
                        start = Offset(w * 0.32f, h * 0.37f),
                        end = Offset(w * 0.68f, h * 0.37f),
                        strokeWidth = detailStrokePx,
                        cap = StrokeCap.Round,
                    )
                    drawLine(
                        color = lineTint,
                        start = Offset(w * 0.32f, h * 0.52f),
                        end = Offset(w * 0.54f, h * 0.52f),
                        strokeWidth = detailStrokePx,
                        cap = StrokeCap.Round,
                    )
                }
            }

            SkeinNavIconKind.HOSTS -> {
                val padX = w * 0.13f
                val boxW = w - padX * 2f
                val boxH = h * 0.30f
                val corner = CornerRadius(w * 0.12f, w * 0.12f)
                val topY = h * 0.14f
                val botY = h * 0.56f
                val topMidY = topY + boxH * 0.5f
                val botMidY = botY + boxH * 0.5f

                if (fillAlpha > 0.01f) {
                    val fillTint = tint.copy(alpha = tint.alpha * fillAlpha)
                    val expand = 0.35.dp.toPx()
                    val fillCorner = CornerRadius(w * 0.13f, w * 0.13f)
                    drawRoundRect(
                        color = fillTint,
                        topLeft = Offset(padX - expand, topY - expand),
                        size = Size(boxW + expand * 2f, boxH + expand * 2f),
                        cornerRadius = fillCorner,
                        style = Fill,
                    )
                    drawRoundRect(
                        color = fillTint,
                        topLeft = Offset(padX - expand, botY - expand),
                        size = Size(boxW + expand * 2f, boxH + expand * 2f),
                        cornerRadius = fillCorner,
                        style = Fill,
                    )
                    val cutDotR = w * 0.062f
                    drawCircle(
                        color = fillTint,
                        radius = cutDotR,
                        center = Offset(w * 0.28f, topMidY),
                        blendMode = BlendMode.DstOut,
                    )
                    drawCircle(
                        color = fillTint,
                        radius = cutDotR,
                        center = Offset(w * 0.28f, botMidY),
                        blendMode = BlendMode.DstOut,
                    )
                    drawLine(
                        color = fillTint,
                        start = Offset(w * 0.45f, topMidY),
                        end = Offset(w * 0.73f, topMidY),
                        strokeWidth = cutoutStrokePx,
                        cap = StrokeCap.Round,
                        blendMode = BlendMode.DstOut,
                    )
                    drawLine(
                        color = fillTint,
                        start = Offset(w * 0.45f, botMidY),
                        end = Offset(w * 0.73f, botMidY),
                        strokeWidth = cutoutStrokePx,
                        cap = StrokeCap.Round,
                        blendMode = BlendMode.DstOut,
                    )
                }
                if (outlineAlpha > 0.01f) {
                    val lineTint = tint.copy(alpha = tint.alpha * outlineAlpha)
                    drawRoundRect(
                        color = lineTint,
                        topLeft = Offset(padX, topY),
                        size = Size(boxW, boxH),
                        cornerRadius = corner,
                        style = outlineStroke,
                    )
                    drawRoundRect(
                        color = lineTint,
                        topLeft = Offset(padX, botY),
                        size = Size(boxW, boxH),
                        cornerRadius = corner,
                        style = outlineStroke,
                    )
                    val dotR = w * 0.052f
                    drawCircle(color = lineTint, radius = dotR, center = Offset(w * 0.28f, topMidY))
                    drawCircle(color = lineTint, radius = dotR, center = Offset(w * 0.28f, botMidY))
                    drawLine(
                        color = lineTint,
                        start = Offset(w * 0.46f, topMidY),
                        end = Offset(w * 0.72f, topMidY),
                        strokeWidth = detailStrokePx,
                        cap = StrokeCap.Round,
                    )
                    drawLine(
                        color = lineTint,
                        start = Offset(w * 0.46f, botMidY),
                        end = Offset(w * 0.72f, botMidY),
                        strokeWidth = detailStrokePx,
                        cap = StrokeCap.Round,
                    )
                }
            }

            SkeinNavIconKind.USAGE -> {
                val barW = w * 0.19f
                val baseY = h * 0.85f
                val corner = CornerRadius(w * 0.065f, w * 0.065f)
                val bars = listOf(
                    w * 0.14f to h * 0.48f,
                    w * 0.405f to h * 0.16f,
                    w * 0.67f to h * 0.34f,
                )
                if (fillAlpha > 0.01f) {
                    val fillTint = tint.copy(alpha = tint.alpha * fillAlpha)
                    val expand = 0.35.dp.toPx()
                    val fillCorner = CornerRadius(w * 0.075f, w * 0.075f)
                    bars.forEach { (x, topY) ->
                        drawRoundRect(
                            color = fillTint,
                            topLeft = Offset(x - expand, topY - expand),
                            size = Size(barW + expand * 2f, (baseY - topY) + expand * 2f),
                            cornerRadius = fillCorner,
                            style = Fill,
                        )
                    }
                }
                if (outlineAlpha > 0.01f) {
                    val lineTint = tint.copy(alpha = tint.alpha * outlineAlpha)
                    bars.forEach { (x, topY) ->
                        drawRoundRect(
                            color = lineTint,
                            topLeft = Offset(x, topY),
                            size = Size(barW, baseY - topY),
                            cornerRadius = corner,
                            style = outlineStroke,
                        )
                    }
                }
            }

            SkeinNavIconKind.SETTINGS -> {
                val rows = listOf(
                    h * 0.23f to w * 0.36f,
                    h * 0.50f to w * 0.66f,
                    h * 0.77f to w * 0.42f,
                )
                val left = w * 0.13f
                val right = w * 0.87f
                val knobR = w * (0.095f + 0.023f * fillAlpha)
                val leftTrackPx = (1.5f + 0.35f * fillAlpha).dp.toPx()
                val rightTrackPx = (1.5f - 0.1f * fillAlpha).dp.toPx()
                val rightTrackAlpha = 1f - 0.58f * fillAlpha

                rows.forEach { (y, knobX) ->
                    if (knobX - knobR > left) {
                        drawLine(
                            color = tint,
                            start = Offset(left, y),
                            end = Offset(knobX - knobR, y),
                            strokeWidth = leftTrackPx,
                            cap = StrokeCap.Round,
                        )
                    }
                    if (knobX + knobR < right) {
                        drawLine(
                            color = tint.copy(alpha = tint.alpha * rightTrackAlpha),
                            start = Offset(knobX + knobR, y),
                            end = Offset(right, y),
                            strokeWidth = rightTrackPx,
                            cap = StrokeCap.Round,
                        )
                    }
                    if (fillAlpha > 0.01f) {
                        drawCircle(
                            color = tint.copy(alpha = tint.alpha * fillAlpha),
                            radius = knobR,
                            center = Offset(knobX, y),
                            style = Fill,
                        )
                    }
                    if (outlineAlpha > 0.01f) {
                        drawCircle(
                            color = tint.copy(alpha = tint.alpha * outlineAlpha),
                            radius = knobR,
                            center = Offset(knobX, y),
                            style = Stroke(width = 1.5.dp.toPx()),
                        )
                    }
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
        animationSpec = SkeinMotion.fastSpatialFloatSpring(reducedMotion),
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
                .offset { IntOffset((travelPx * progress.coerceIn(0f, 1f)).roundToInt(), 0) }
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
 * Floating frosted-glass bottom tab pill (inset from screen edges and the system navigation bar)
 * with real-time GPU backdrop blur + etched micro-grain (via [hazeState]), directional specular
 * rim lighting, an inset top glass bevel, an elastic two-edge spring capsule that stretches toward
 * the target tab, a spring "pop" on the newly focused glyph, dual-state Outlined -> Filled knockout
 * glyphs, and WCAG-calibrated focused/unfocused contrast that holds over blurred scrolling content.
 */
@Composable
fun SkeinFloatingNavBar(
    items: List<SkeinFloatingNavItem>,
    modifier: Modifier = Modifier,
    hazeState: HazeState? = null,
    blurEnabled: Boolean = true,
    blurEnabledState: State<Boolean>? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    if (items.isEmpty()) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val navStyle = remember(colors) { skeinNavTabStyle(colors) }
    val glassHazeStyle = remember(navStyle) {
        HazeStyle(
            backgroundColor = navStyle.barOpaqueSurface,
            tint = HazeTint(color = navStyle.barSurface),
            blurRadius = navStyle.barBlurRadius,
            noiseFactor = navStyle.barNoiseFactor,
            fallbackTint = HazeTint(color = navStyle.barFallbackSurface),
        )
    }
    val reducedMotion = rememberReducedMotion()
    val density = LocalDensity.current

    val selectedIndex = items.indexOfFirst { it.selected }.coerceIn(0, items.lastIndex)
    val slotBounds = remember(items.size) { mutableStateMapOf<Int, Rect>() }
    val barShape = RoundedCornerShape(percent = 50)
    val capsuleShape = RoundedCornerShape(percent = 50)

    Box(
        modifier = modifier
            .fillMaxWidth()
            .navigationBarsPadding()
            .padding(start = 16.dp, end = 16.dp, bottom = SkeinFloatingNavBarBottomGap),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Row(
            modifier = Modifier
                .widthIn(max = 560.dp)
                .fillMaxWidth()
                .height(SkeinBottomNavBarHeight)
                .skeinFloatingHalo(navStyle.barHalo)
                .clip(barShape)
                .then(
                    if (hazeState != null && platformBackdropBlurSupported) {
                        val enabled = blurEnabledState?.value ?: blurEnabled
                        Modifier.hazeEffect(state = hazeState, style = glassHazeStyle) {
                            this.blurEnabled = enabled
                        }
                    } else {
                        Modifier.background(navStyle.barFallbackSurface)
                    },
                )
                .background(
                    Brush.verticalGradient(
                        0f to navStyle.barSheen,
                        0.45f to Color.Transparent,
                        1f to navStyle.barSheenBottom,
                    ),
                )
                .skeinGlassInnerHighlight(navStyle.barInnerHighlightTop)
                .border(
                    width = 0.75.dp,
                    brush = Brush.verticalGradient(
                        0f to navStyle.barBorderTop,
                        0.5f to navStyle.barBorder,
                        1f to navStyle.barBorderBottom,
                    ),
                    shape = barShape,
                )
                .padding(horizontal = 5.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            BoxWithConstraints(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight(),
            ) {
                val fallbackSlotPx = with(density) { (maxWidth / items.size).toPx() }
                SkeinFloatingNavCapsule(
                    selectedIndex = selectedIndex,
                    itemCount = items.size,
                    reducedMotion = reducedMotion,
                    fallbackSlotPx = fallbackSlotPx,
                    slotBounds = slotBounds,
                    navStyle = navStyle,
                    capsuleShape = capsuleShape,
                )

                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .fillMaxHeight(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    items.forEachIndexed { idx, item ->
                        val interaction = remember { MutableInteractionSource() }
                        val pressed by interaction.collectIsPressedAsState()
                        val fg by animateColorAsState(
                            targetValue = if (item.selected) navStyle.focusedInk else navStyle.unfocusedInk,
                            animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                            label = "nav-tab-fg",
                        )
                        val pressWash by animateColorAsState(
                            targetValue = if (pressed && !item.selected) {
                                navStyle.pressedUnfocusedBg
                            } else {
                                Color.Transparent
                            },
                            animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                            label = "nav-tab-press-wash",
                        )
                        val badgeRingColor by animateColorAsState(
                            targetValue = if (item.selected) {
                                navStyle.activeCapsuleBg
                            } else {
                                navStyle.barOpaqueSurface
                            },
                            animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                            label = "nav-tab-badge-ring",
                        )
                        val iconScale = remember { Animatable(1f) }
                        val popArmed = remember { booleanArrayOf(false) }
                        LaunchedEffect(item.selected, reducedMotion) {
                            val armed = popArmed[0]
                            popArmed[0] = true
                            if (item.selected && armed && !reducedMotion) {
                                iconScale.snapTo(SkeinMotion.NavIconPopFromScale)
                                iconScale.animateTo(1f, SkeinMotion.navIconPopSpring(reducedMotion))
                            } else {
                                iconScale.snapTo(1f)
                            }
                        }

                        Column(
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight()
                                .onGloballyPositioned { coords ->
                                    val rect = coords.boundsInParent()
                                    if (slotBounds[idx] != rect) slotBounds[idx] = rect
                                }
                                .padding(horizontal = 2.dp)
                                .skeinPressScale(
                                    interactionSource = interaction,
                                    pressedScale = if (item.selected) 0.97f else 0.95f,
                                )
                                .clip(capsuleShape)
                                .background(pressWash)
                                .semantics(mergeDescendants = true) {
                                    role = Role.Tab
                                    selected = item.selected
                                }
                                .clickable(
                                    interactionSource = interaction,
                                    indication = null,
                                    role = Role.Tab,
                                    onClick = item.onClick,
                                ),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                        ) {
                            Box(contentAlignment = Alignment.Center) {
                                val popModifier = Modifier.graphicsLayer {
                                    scaleX = iconScale.value
                                    scaleY = iconScale.value
                                }
                                if (item.iconKind != null) {
                                    SkeinNavTabGlyph(
                                        kind = item.iconKind,
                                        selected = item.selected,
                                        tint = fg,
                                        modifier = popModifier,
                                    )
                                } else {
                                    Icon(
                                        imageVector = if (item.selected) item.selectedIcon else item.icon,
                                        contentDescription = null,
                                        tint = fg,
                                        modifier = popModifier.size(21.dp),
                                    )
                                }
                                if (item.badgeCount > 0) {
                                    Box(
                                        modifier = Modifier
                                            .align(Alignment.TopEnd)
                                            .offset(x = 8.dp, y = (-3).dp)
                                            .defaultMinSize(minWidth = 15.dp, minHeight = 15.dp)
                                            .widthIn(min = 15.dp)
                                            .clip(CircleShape)
                                            .background(tokens.statusApproval)
                                            .border(1.2.dp, badgeRingColor, CircleShape)
                                            .padding(horizontal = 3.5.dp),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Text(
                                            text = if (item.badgeCount > 99) "99+" else "${item.badgeCount}",
                                            color = colors.accentText,
                                            fontSize = 9.sp,
                                            lineHeight = 10.sp,
                                            fontWeight = FontWeight.Bold,
                                            maxLines = 1,
                                            softWrap = false,
                                        )
                                    }
                                }
                            }
                            Text(
                                text = item.label,
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                                    fontSize = 10.5.sp,
                                    lineHeight = 12.sp,
                                ),
                                fontWeight = if (item.selected) FontWeight.SemiBold else FontWeight.Normal,
                                color = fg,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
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
 * Isolated elastic sliding capsule for [SkeinFloatingNavBar] so animating its two spring edges
 * never triggers recomposition of the sibling tab buttons or vector glyphs.
 */
@Composable
private fun SkeinFloatingNavCapsule(
    selectedIndex: Int,
    itemCount: Int,
    reducedMotion: Boolean,
    fallbackSlotPx: Float,
    slotBounds: Map<Int, Rect>,
    navStyle: SkeinNavTabStyle,
    capsuleShape: Shape,
) {
    val density = LocalDensity.current
    val lastIdx = (itemCount - 1).coerceAtLeast(0)
    val lastSelectedIndex = remember { intArrayOf(selectedIndex) }
    val movingForward = remember(selectedIndex) {
        val forward = selectedIndex >= lastSelectedIndex[0]
        lastSelectedIndex[0] = selectedIndex
        forward
    }
    val leadSpec = SkeinMotion.navCapsuleLeadFloatSpring(reducedMotion)
    val trailSpec = SkeinMotion.navCapsuleTrailFloatSpring(reducedMotion)
    val startEdgeIndex by animateFloatAsState(
        targetValue = selectedIndex.toFloat(),
        animationSpec = if (movingForward) trailSpec else leadSpec,
        label = "nav-tab-capsule-start",
    )
    val endEdgeIndex by animateFloatAsState(
        targetValue = selectedIndex.toFloat(),
        animationSpec = if (movingForward) leadSpec else trailSpec,
        label = "nav-tab-capsule-end",
    )
    val capsuleInsetPx = with(density) { 1.dp.toPx() }
    fun slotEdgePx(index: Float, leftEdge: Boolean): Float {
        val clamped = index.coerceIn(0f, lastIdx.toFloat())
        val lower = clamped.toInt()
        val upper = (lower + 1).coerceAtMost(lastIdx)
        val frac = clamped - lower
        val rectA = slotBounds[lower]
        val rectB = slotBounds[upper] ?: rectA
        if (rectA == null || rectB == null) {
            return fallbackSlotPx * (clamped + if (leftEdge) 0f else 1f)
        }
        val a = if (leftEdge) rectA.left else rectA.right
        val b = if (leftEdge) rectB.left else rectB.right
        return a + (b - a) * frac
    }
    val capsuleLeftPx = slotEdgePx(startEdgeIndex, leftEdge = true) + capsuleInsetPx
    val capsuleWidthPx = (slotEdgePx(endEdgeIndex, leftEdge = false) - capsuleInsetPx - capsuleLeftPx)
        .coerceAtLeast(0f)

    Box(
        modifier = Modifier
            .offset { IntOffset(capsuleLeftPx.roundToInt(), 0) }
            .width(with(density) { capsuleWidthPx.toDp() })
            .fillMaxHeight()
            .clip(capsuleShape)
            .background(navStyle.activeCapsuleGlassBg)
            .background(Brush.verticalGradient(listOf(navStyle.activeCapsuleSheen, Color.Transparent)))
            .border(
                width = 0.5.dp,
                brush = Brush.verticalGradient(
                    listOf(navStyle.activeCapsuleBorderTop, navStyle.activeCapsuleBorder),
                ),
                shape = capsuleShape,
            ),
    )
}

/**
 * Subtle inner top bevel highlight drawn just inside a frosted-glass pill so overhead light
 * catches the curved upper glass lip without washing out the lower half.
 */
private fun Modifier.skeinGlassInnerHighlight(topColor: Color): Modifier = drawBehind {
    if (topColor.alpha <= 0f || size.minDimension <= 0f) return@drawBehind
    val strokePx = 1.dp.toPx()
    val inset = strokePx * 1.15f
    val innerW = (size.width - inset * 2f).coerceAtLeast(0f)
    val innerH = (size.height - inset * 2f).coerceAtLeast(0f)
    if (innerW <= 0f || innerH <= 0f) return@drawBehind
    val corner = CornerRadius(innerH / 2f, innerH / 2f)
    drawRoundRect(
        brush = Brush.verticalGradient(
            0f to topColor,
            0.48f to Color.Transparent,
            startY = inset,
            endY = size.height,
        ),
        topLeft = Offset(inset, inset),
        size = Size(innerW, innerH),
        cornerRadius = corner,
        style = Stroke(width = strokePx),
    )
}

/**
 * Dual-tier ambient + contact drop halo drawn strictly outside a fully rounded pill.
 * Platform elevation shadows render beneath the whole outline and would muddy a frosted-glass
 * surface; clipping the interior out with [ClipOp.Difference] keeps the blurred glass pure.
 */
private fun Modifier.skeinFloatingHalo(color: Color): Modifier = drawWithCache {
    if (color.alpha <= 0f || size.minDimension <= 0f) {
        return@drawWithCache onDrawBehind {}
    }
    val radius = size.height / 2f
    val outline = Path().apply {
        addRoundRect(RoundRect(0f, 0f, size.width, size.height, CornerRadius(radius)))
    }
    val ambientLayers = 7
    val maxSpreadPx = 14.dp.toPx()
    val maxDropPx = 5.dp.toPx()
    val ambientColor = color.copy(alpha = (color.alpha * 0.72f) / ambientLayers)
    val contactLayers = 3
    val contactSpreadPx = 3.5.dp.toPx()
    val contactDropPx = 1.75.dp.toPx()
    val contactColor = color.copy(alpha = (color.alpha * 0.34f) / contactLayers)
    onDrawBehind {
        clipPath(outline, clipOp = ClipOp.Difference) {
            for (i in 1..ambientLayers) {
                val f = i / ambientLayers.toFloat()
                val spread = maxSpreadPx * f
                drawRoundRect(
                    color = ambientColor,
                    topLeft = Offset(-spread, -spread + maxDropPx * f),
                    size = Size(size.width + spread * 2f, size.height + spread * 2f),
                    cornerRadius = CornerRadius(radius + spread),
                )
            }
            for (i in 1..contactLayers) {
                val f = i / contactLayers.toFloat()
                val spread = contactSpreadPx * f
                drawRoundRect(
                    color = contactColor,
                    topLeft = Offset(-spread, -spread + contactDropPx * f),
                    size = Size(size.width + spread * 2f, size.height + spread * 2f),
                    cornerRadius = CornerRadius(radius + spread),
                )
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
 * Clean empty state (mascot or icon + expressive title + optional body + optional pill action).
 */
@Composable
fun SkeinEmptyState(
    icon: ImageVector,
    title: String,
    modifier: Modifier = Modifier,
    body: String? = null,
    mascot: SkeinMascot? = SkeinMascot.Empty,
    mascotHeight: Dp? = null,
    action: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val windowHeightDp = LocalSkeinWindowHeightDp.current
    BoxWithConstraints(
        modifier = modifier.fillMaxWidth(),
        contentAlignment = Alignment.Center,
    ) {
        val localMaxHeight = if (constraints.hasBoundedHeight) maxHeight.value else null
        val showMascot = shouldShowMascot(
            mascot = mascot,
            availableHeightDp = localMaxHeight,
            windowHeightDp = windowHeightDp,
        )
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(
                    horizontal = Space6,
                    vertical = if (showMascot) Space5 else 48.dp,
                ),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(SpaceSnug),
        ) {
            if (showMascot && mascot != null) {
                SkeinMascotImage(
                    mascot = mascot,
                    height = mascotHeight ?: mascot.defaultHeightDp.dp,
                )
            } else {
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
                Spacer(Modifier.height(SpaceTight))
                action()
            }
        }
    }
}

/**
 * Tree-branch connector rendered to the left of grouped child session rows.
 * Draws a 1.dp hairline vertical stem aligned beneath the 20.dp project badge above,
 * turning with a smooth quadratic-Bézier rounded elbow into the session row.
 */
@Composable
fun SkeinTreeConnector(
    isLast: Boolean,
    elbowOffsetY: Dp = 18.dp,
    modifier: Modifier = Modifier,
) {
    val strokeColor = SkeinTheme.tokens.hairlineBorder
    Canvas(modifier = modifier) {
        if (size.width <= 0f || size.height <= 0f) return@Canvas
        val strokePx = 1.dp.toPx()
        val stemX = size.width * 0.48f
        val elbowY = elbowOffsetY.toPx().coerceIn(strokePx, (size.height - strokePx).coerceAtLeast(strokePx))
        val endX = (size.width - 2.dp.toPx()).coerceAtLeast(stemX)
        val curveR = minOf(5.dp.toPx(), elbowY, (endX - stemX).coerceAtLeast(0f)).coerceAtLeast(0f)

        val strokeStyle = Stroke(
            width = strokePx,
            cap = StrokeCap.Round,
            join = StrokeJoin.Round,
        )

        if (!isLast) {
            drawLine(
                color = strokeColor,
                start = Offset(stemX, 0f),
                end = Offset(stemX, size.height),
                strokeWidth = strokePx,
                cap = StrokeCap.Butt,
            )
            val elbowPath = Path().apply {
                moveTo(stemX, (elbowY - curveR).coerceAtLeast(0f))
                quadraticTo(stemX, elbowY, (stemX + curveR).coerceAtMost(endX), elbowY)
                lineTo(endX, elbowY)
            }
            drawPath(
                path = elbowPath,
                color = strokeColor,
                style = strokeStyle,
            )
        } else {
            val lPath = Path().apply {
                moveTo(stemX, 0f)
                lineTo(stemX, (elbowY - curveR).coerceAtLeast(0f))
                quadraticTo(stemX, elbowY, (stemX + curveR).coerceAtMost(endX), elbowY)
                lineTo(endX, elbowY)
            }
            drawPath(
                path = lPath,
                color = strokeColor,
                style = strokeStyle,
            )
        }
    }
}

/**
 * Two-level nested sub-agent tree connector rendered to the left of child session rows.
 *
 * When [showOuterRail] is true (grouped views such as Projects / Pinned / Status / Host / Harness),
 * reserves a `24.dp` outer slot for the group/project rail (drawing a `1.dp` hairline vertical stem
 * top-to-bottom iff [outerStemContinues]) plus an `18.dp` inner sub-agent slot (`42.dp` total width)
 * drawing a `1.dp` semantic `statusPlan` rounded `├─` / `└─` branch.
 *
 * When [showOuterRail] is false (flat Attention / Recent inset card lists), draws only the compact
 * inner `statusPlan` rounded `├─` / `└─` branch cleanly inside the row's left margin.
 */
@Composable
fun SkeinNestedTreeConnector(
    showOuterRail: Boolean,
    outerStemContinues: Boolean,
    isLastSubChild: Boolean,
    elbowOffsetY: Dp = 16.dp,
    modifier: Modifier = Modifier,
) {
    val outerColor = SkeinTheme.tokens.hairlineBorder
    val innerColor = SkeinTheme.tokens.statusPlan.copy(alpha = 0.55f)
    Canvas(modifier = modifier) {
        if (size.width <= 0f || size.height <= 0f) return@Canvas
        val strokePx = 1.dp.toPx()
        val elbowY = elbowOffsetY.toPx().coerceIn(strokePx, (size.height - strokePx).coerceAtLeast(strokePx))
        val endX = (size.width - 2.dp.toPx()).coerceAtLeast(0f)

        val innerStemX = if (showOuterRail) {
            val outerSlotPx = 24.dp.toPx()
            if (outerStemContinues) {
                val outerStemX = outerSlotPx * 0.48f
                drawLine(
                    color = outerColor,
                    start = Offset(outerStemX, 0f),
                    end = Offset(outerStemX, size.height),
                    strokeWidth = strokePx,
                    cap = StrokeCap.Butt,
                )
            }
            outerSlotPx + 9.dp.toPx()
        } else {
            size.width * 0.42f
        }

        val clampedEndX = endX.coerceAtLeast(innerStemX)
        val curveR = minOf(5.dp.toPx(), elbowY, (clampedEndX - innerStemX).coerceAtLeast(0f)).coerceAtLeast(0f)
        val strokeStyle = Stroke(
            width = strokePx,
            cap = StrokeCap.Round,
            join = StrokeJoin.Round,
        )

        if (!isLastSubChild) {
            drawLine(
                color = innerColor,
                start = Offset(innerStemX, 0f),
                end = Offset(innerStemX, size.height),
                strokeWidth = strokePx,
                cap = StrokeCap.Butt,
            )
            val elbowPath = Path().apply {
                moveTo(innerStemX, (elbowY - curveR).coerceAtLeast(0f))
                quadraticTo(innerStemX, elbowY, (innerStemX + curveR).coerceAtMost(clampedEndX), elbowY)
                lineTo(clampedEndX, elbowY)
            }
            drawPath(
                path = elbowPath,
                color = innerColor,
                style = strokeStyle,
            )
        } else {
            val lPath = Path().apply {
                moveTo(innerStemX, 0f)
                lineTo(innerStemX, (elbowY - curveR).coerceAtLeast(0f))
                quadraticTo(innerStemX, elbowY, (innerStemX + curveR).coerceAtMost(clampedEndX), elbowY)
                lineTo(clampedEndX, elbowY)
            }
            drawPath(
                path = lPath,
                color = innerColor,
                style = strokeStyle,
            )
        }
    }
}

/**
 * Compact circular outline with an inner checkmark (`○✓`) indicating a settled/done unread session.
 */
@Composable
fun SkeinDoneCheckCircle(
    size: Dp = 16.dp,
    color: Color = SkeinTheme.tokens.statusDone,
    contentDescription: String? = null,
    modifier: Modifier = Modifier,
) {
    val semanticsMod = if (!contentDescription.isNullOrBlank()) {
        Modifier.semantics { this.contentDescription = contentDescription }
    } else {
        Modifier
    }
    Canvas(
        modifier = modifier
            .size(size)
            .then(semanticsMod),
    ) {
        val strokePx = 1.3.dp.toPx()
        val radius = (this.size.minDimension - strokePx) / 2f
        if (radius <= 0f) return@Canvas
        val center = Offset(this.size.width / 2f, this.size.height / 2f)
        drawCircle(
            color = color,
            radius = radius,
            center = center,
            style = Stroke(width = strokePx),
        )
        val checkPath = Path().apply {
            moveTo(this@Canvas.size.width * 0.28f, this@Canvas.size.height * 0.52f)
            lineTo(this@Canvas.size.width * 0.44f, this@Canvas.size.height * 0.67f)
            lineTo(this@Canvas.size.width * 0.72f, this@Canvas.size.height * 0.36f)
        }
        drawPath(
            path = checkPath,
            color = color,
            style = Stroke(
                width = strokePx,
                cap = StrokeCap.Round,
                join = StrokeJoin.Round,
            ),
        )
    }
}

/**
 * Compact circular outline with an inner question mark (`○?`) matching [SkeinDoneCheckCircle]'s
 * geometry and stroke weight for sessions awaiting approval or user input.
 */
@Composable
fun SkeinApprovalQuestionCircle(
    size: Dp = 16.dp,
    color: Color = SkeinTheme.tokens.statusApproval,
    contentDescription: String? = null,
    modifier: Modifier = Modifier,
) {
    val semanticsMod = if (!contentDescription.isNullOrBlank()) {
        Modifier.semantics { this.contentDescription = contentDescription }
    } else {
        Modifier
    }
    Canvas(
        modifier = modifier
            .size(size)
            .then(semanticsMod),
    ) {
        val strokePx = 1.3.dp.toPx()
        val radius = (this.size.minDimension - strokePx) / 2f
        if (radius <= 0f) return@Canvas
        val cx = this.size.width / 2f
        val cy = this.size.height / 2f
        drawCircle(
            color = color,
            radius = radius,
            center = Offset(cx, cy),
            style = Stroke(width = strokePx),
        )
        val hookPath = Path().apply {
            moveTo(cx - radius * 0.26f, cy - radius * 0.24f)
            cubicTo(
                cx - radius * 0.22f,
                cy - radius * 0.54f,
                cx + radius * 0.28f,
                cy - radius * 0.52f,
                cx + radius * 0.26f,
                cy - radius * 0.20f,
            )
            cubicTo(
                cx + radius * 0.25f,
                cy - radius * 0.02f,
                cx,
                cy - radius * 0.02f,
                cx,
                cy + radius * 0.10f,
            )
            lineTo(cx, cy + radius * 0.18f)
        }
        drawPath(
            path = hookPath,
            color = color,
            style = Stroke(
                width = strokePx,
                cap = StrokeCap.Round,
                join = StrokeJoin.Round,
            ),
        )
        val dotRadius = maxOf(0.85.dp.toPx(), radius * 0.135f)
        drawCircle(
            color = color,
            radius = dotRadius,
            center = Offset(cx, cy + radius * 0.44f),
        )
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
