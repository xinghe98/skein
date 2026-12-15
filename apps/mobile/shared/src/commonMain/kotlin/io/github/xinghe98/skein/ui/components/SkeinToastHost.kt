package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.FastOutLinearInEasing
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleOut
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.state.SkeinToastItem
import io.github.xinghe98.skein.state.SkeinToastTone
import io.github.xinghe98.skein.ui.theme.EaseOutExpo
import io.github.xinghe98.skein.ui.theme.EaseOutQuart
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusXL
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.math.sign

private val ToastPhoneMaxWidth: Dp = 400.dp
private val ToastSwipeDismissThreshold: Dp = 96.dp
private val ToastSwipeFlingDistance: Dp = 260.dp
private val ToastDismissButtonSize: Dp = 32.dp

@Immutable
internal data class ToastCardVerticalMetrics(
    val anchorHeight: Dp,
    val textVerticalInset: Dp,
    val cardVerticalPadding: Dp,
)

/**
 * Computes symmetric vertical alignment metrics so the leading tone icon, the first line of the
 * toast title, and the trailing dismiss button share the exact same vertical center regardless of
 * single-line vs multi-line content or dynamic system font scaling.
 */
internal fun resolveToastCardVerticalMetrics(
    titleLineHeight: Dp,
    dismissButtonSize: Dp = ToastDismissButtonSize,
    targetTextEdgePadding: Dp = Space3,
    minCardVerticalPadding: Dp = SpaceTight,
): ToastCardVerticalMetrics {
    val safeLineHeight = titleLineHeight.coerceAtLeast(16.dp)
    val anchorHeight = maxOf(dismissButtonSize, safeLineHeight)
    val textVerticalInset = ((anchorHeight - safeLineHeight) / 2f).coerceAtLeast(0.dp)
    val cardVerticalPadding = (targetTextEdgePadding - textVerticalInset).coerceAtLeast(minCardVerticalPadding)
    return ToastCardVerticalMetrics(
        anchorHeight = anchorHeight,
        textVerticalInset = textVerticalInset,
        cardVerticalPadding = cardVerticalPadding,
    )
}

@Immutable
data class SkeinToastVisuals(
    val iconTint: Color,
    val containerColor: Color,
    val borderColor: Color,
)

/**
 * Pure Zeron `ds/toast.luau` color resolver for all 5 semantic tones across all 6 built-in themes.
 * Uses subtle semantic tinting (`0.06f` bg, `0.32f` border) over `popoverBg` / `hairlineBorder`
 * so title (`colors.text`) and body (`colors.textMuted`) maintain WCAG 2.1 AA (>= 4.5:1) contrast.
 */
fun resolveToastVisuals(
    tone: SkeinToastTone,
    colors: SkeinColors,
    tokens: SkeinSurfaceTokens,
): SkeinToastVisuals {
    val toneInk = when (tone) {
        SkeinToastTone.NEUTRAL -> colors.textMuted
        SkeinToastTone.INFO -> tokens.statusWorking
        SkeinToastTone.SUCCESS -> tokens.statusDone
        SkeinToastTone.WARNING -> tokens.statusApproval
        SkeinToastTone.DANGER -> tokens.statusFailed
    }
    val containerColor = if (tone == SkeinToastTone.NEUTRAL) {
        tokens.popoverBg
    } else {
        lerp(tokens.popoverBg, toneInk, 0.06f)
    }
    val borderColor = if (tone == SkeinToastTone.NEUTRAL) {
        tokens.hairlineBorder
    } else {
        lerp(tokens.hairlineBorder, toneInk, 0.32f)
    }
    return SkeinToastVisuals(
        iconTint = toneInk,
        containerColor = containerColor,
        borderColor = borderColor,
    )
}

internal fun resolveToastIcon(tone: SkeinToastTone): ImageVector = when (tone) {
    SkeinToastTone.NEUTRAL, SkeinToastTone.INFO -> Icons.Outlined.Info
    SkeinToastTone.SUCCESS -> Icons.Outlined.CheckCircle
    SkeinToastTone.WARNING, SkeinToastTone.DANGER -> Icons.Outlined.WarningAmber
}

private class AnimatedToastEntry(
    initialItem: SkeinToastItem,
    val visibleState: MutableTransitionState<Boolean>,
) {
    var item: SkeinToastItem by mutableStateOf(initialItem)
}

@Composable
fun SkeinToastHost(
    toasts: List<SkeinToastItem>,
    isExpandedLayout: Boolean,
    bottomInset: Dp,
    onDismiss: (Long) -> Unit,
    modifier: Modifier = Modifier,
) {
    val visibleSlice = remember(toasts) {
        toasts.takeLast(SkeinGeneratedTokens.ToastMaxVisible)
    }
    val entries = remember { mutableStateListOf<AnimatedToastEntry>() }

    // Synchronize active toast list into animated entry slots so exit transitions play cleanly.
    val activeById = remember(visibleSlice) { visibleSlice.associateBy { it.id } }
    for (entry in entries) {
        val updated = activeById[entry.item.id]
        if (updated != null) {
            if (entry.item != updated) {
                entry.item = updated
            }
            if (!entry.visibleState.targetState) {
                entry.visibleState.targetState = true
            }
        } else if (entry.visibleState.targetState) {
            entry.visibleState.targetState = false
        }
    }
    val existingIds = entries.mapTo(HashSet()) { it.item.id }
    for (toast in visibleSlice) {
        if (toast.id !in existingIds) {
            entries.add(
                AnimatedToastEntry(
                    initialItem = toast,
                    visibleState = MutableTransitionState(false).apply { targetState = true },
                ),
            )
        }
    }

    if (entries.isEmpty()) return

    val reducedMotion = rememberReducedMotion()
    val enterTransition = remember(reducedMotion) {
        if (reducedMotion) {
            fadeIn(snap())
        } else {
            slideInVertically(
                animationSpec = tween(durationMillis = 260, easing = EaseOutExpo),
                initialOffsetY = { it / 2 },
            ) + fadeIn(
                animationSpec = tween(durationMillis = 220, easing = EaseOutQuart),
            )
        }
    }
    val exitTransition = remember(reducedMotion) {
        if (reducedMotion) {
            fadeOut(snap())
        } else {
            scaleOut(
                animationSpec = tween(durationMillis = 160, easing = FastOutLinearInEasing),
                targetScale = 0.96f,
            ) + fadeOut(
                animationSpec = tween(durationMillis = 160, easing = FastOutLinearInEasing),
            )
        }
    }

    val containerModifier = if (isExpandedLayout) {
        modifier
            .imePadding()
            .navigationBarsPadding()
            .padding(end = Space4, bottom = bottomInset)
            .widthIn(max = SkeinGeneratedTokens.ToastWidth)
            .fillMaxWidth()
    } else {
        modifier
            .imePadding()
            .navigationBarsPadding()
            .padding(start = Space4, end = Space4, bottom = bottomInset)
            .widthIn(max = ToastPhoneMaxWidth)
            .fillMaxWidth()
    }

    Column(
        modifier = containerModifier,
        verticalArrangement = Arrangement.spacedBy(Space2),
    ) {
        for (entry in entries.toList()) {
            key(entry.item.id) {
                val isFinishedExiting = !entry.visibleState.targetState &&
                    !entry.visibleState.currentState &&
                    entry.visibleState.isIdle
                LaunchedEffect(isFinishedExiting) {
                    if (isFinishedExiting) {
                        entries.remove(entry)
                    }
                }
                AnimatedVisibility(
                    visibleState = entry.visibleState,
                    enter = enterTransition,
                    exit = exitTransition,
                ) {
                    SkeinToastCard(
                        item = entry.item,
                        reducedMotion = reducedMotion,
                        onDismiss = { onDismiss(entry.item.id) },
                    )
                }
            }
        }
    }
}

@Composable
private fun SkeinToastCard(
    item: SkeinToastItem,
    reducedMotion: Boolean,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val visuals = remember(item.tone, colors, tokens) {
        resolveToastVisuals(item.tone, colors, tokens)
    }
    val density = LocalDensity.current
    val dismissThresholdPx = with(density) { ToastSwipeDismissThreshold.toPx() }
    val flingDistancePx = with(density) { ToastSwipeFlingDistance.toPx() }
    val offsetX = remember(item.id) { Animatable(0f) }
    val scope = rememberCoroutineScope()
    var dismissedBySwipe by remember(item.id) { mutableStateOf(false) }

    val swipeAlpha = (1f - (abs(offsetX.value) / dismissThresholdPx) * 0.65f).coerceIn(0.2f, 1f)

    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .graphicsLayer {
                translationX = offsetX.value
                alpha = swipeAlpha
            }
            .pointerInput(item.id, dismissThresholdPx, flingDistancePx, reducedMotion) {
                detectHorizontalDragGestures(
                    onDragEnd = {
                        if (dismissedBySwipe) return@detectHorizontalDragGestures
                        if (abs(offsetX.value) >= dismissThresholdPx) {
                            dismissedBySwipe = true
                            val dir = if (offsetX.value == 0f) 1f else sign(offsetX.value)
                            scope.launch {
                                if (!reducedMotion) {
                                    offsetX.animateTo(
                                        targetValue = dir * flingDistancePx,
                                        animationSpec = tween(durationMillis = 120, easing = FastOutLinearInEasing),
                                    )
                                }
                                onDismiss()
                            }
                        } else {
                            scope.launch {
                                offsetX.animateTo(
                                    targetValue = 0f,
                                    animationSpec = SkeinMotion.fastSpatialSpring(reducedMotion),
                                )
                            }
                        }
                    },
                    onDragCancel = {
                        if (!dismissedBySwipe) {
                            scope.launch {
                                offsetX.animateTo(
                                    targetValue = 0f,
                                    animationSpec = SkeinMotion.fastSpatialSpring(reducedMotion),
                                )
                            }
                        }
                    },
                    onHorizontalDrag = { change, dragAmount ->
                        if (dismissedBySwipe) return@detectHorizontalDragGestures
                        change.consume()
                        scope.launch {
                            offsetX.snapTo(offsetX.value + dragAmount)
                        }
                    },
                )
            },
        shape = RoundedCornerShape(RadiusXL),
        color = visuals.containerColor,
        border = BorderStroke(1.dp, visuals.borderColor),
        shadowElevation = 6.dp,
    ) {
        val titleStyle = MaterialTheme.typography.bodyMedium.copy(fontWeight = FontWeight.Medium)
        val titleLineHeightDp = if (titleStyle.lineHeight.isSpecified) {
            with(density) { titleStyle.lineHeight.toDp() }
        } else {
            20.dp
        }
        val verticalMetrics = resolveToastCardVerticalMetrics(titleLineHeight = titleLineHeightDp)

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(
                    start = Space4,
                    end = Space2,
                    top = verticalMetrics.cardVerticalPadding,
                    bottom = verticalMetrics.cardVerticalPadding,
                ),
            horizontalArrangement = Arrangement.spacedBy(Space3),
            verticalAlignment = Alignment.Top,
        ) {
            Box(
                modifier = Modifier.height(verticalMetrics.anchorHeight),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = resolveToastIcon(item.tone),
                    contentDescription = null,
                    tint = visuals.iconTint,
                    modifier = Modifier.size(16.dp),
                )
            }

            Column(
                modifier = Modifier
                    .weight(1f)
                    .padding(vertical = verticalMetrics.textVerticalInset),
                verticalArrangement = Arrangement.spacedBy(SpaceHair),
            ) {
                Text(
                    text = item.title.resolve(),
                    style = titleStyle,
                    color = colors.text,
                )

                item.body?.let { bodySpec ->
                    Text(
                        text = bodySpec.resolve(),
                        style = MaterialTheme.typography.bodySmall,
                        color = colors.textMuted,
                    )
                }

                item.action?.let { toastAction ->
                    Spacer(modifier = Modifier.height(Space2))
                    Surface(
                        onClick = {
                            toastAction.onClick()
                            if (!toastAction.keep) {
                                onDismiss()
                            }
                        },
                        shape = RoundedCornerShape(RadiusMD),
                        color = tokens.secondaryBtnBg,
                        contentColor = colors.text,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    ) {
                        Text(
                            text = toastAction.label.resolve(),
                            style = MaterialTheme.typography.labelMedium.copy(fontWeight = FontWeight.Medium),
                            color = colors.text,
                            modifier = Modifier.padding(horizontal = Space3, vertical = SpaceTight),
                        )
                    }
                }
            }

            val dismissTint = if (item.tone == SkeinToastTone.DANGER) {
                colors.text
            } else {
                colors.textMuted.copy(alpha = 0.78f)
            }
            Box(
                modifier = Modifier.height(verticalMetrics.anchorHeight),
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    modifier = Modifier
                        .size(ToastDismissButtonSize)
                        .clip(CircleShape)
                        .clickable(
                            role = Role.Button,
                            onClickLabel = skeinString(SkeinStr.common_dismiss),
                            onClick = onDismiss,
                        ),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_dismiss),
                        tint = dismissTint,
                        modifier = Modifier.size(15.dp),
                    )
                }
            }
        }
    }
}
