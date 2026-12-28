package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.math.min

/**
 * Tuning constants for native-feeling iOS left-edge interactive swipe-back gestures.
 *
 * Calibrated to match UIKit's `UIScreenEdgePanGestureRecognizer` ergonomics on modern
 * bezel-less iPhones (with cases/screen protectors) while staying strictly clear of
 * in-content horizontal scrolls and row swipe actions.
 */
internal object IosSwipeBackDefaults {
    /** Leading-edge activation strip width (32pt on iOS). */
    val EdgeActivationWidth: Dp = 32.dp

    /** Upper cap on the edge strip relative to container width for narrow split panes. */
    const val MaxEdgeFraction: Float = 0.25f

    /** Horizontal dominance ratio over vertical travel before committing edge-back. */
    const val HorizontalDirectionBias: Float = 1.2f

    /** Release drag fraction (35% of pane width) that commits pop without a fast flick. */
    const val CommitProgressThreshold: Float = 0.35f

    /** Minimum drag progress required for a rightward flick to commit pop. */
    const val MinFlingCommitFraction: Float = 0.02f

    /** Rightward release velocity (dp/s) that commits pop even below [CommitProgressThreshold]. */
    val CommitVelocityThreshold: Dp = 420.dp

    /** Leftward release velocity (dp/s) that cancels pop even above [CommitProgressThreshold]. */
    val CancelVelocityThreshold: Dp = 300.dp

    /** Soft drop shadow strip painted just off the leading edge of the sliding sheet/page. */
    val EdgeShadowWidth: Dp = 20.dp

    /** Maximum alpha of the leading-edge drop shadow gradient (tinted by theme `backdropScrim`). */
    const val MaxEdgeShadowAlpha: Float = 0.22f

    /** Maximum alpha of the dimming backdrop scrim revealed behind an interactive overlay. */
    const val MaxBackdropScrimAlpha: Float = 0.14f

    /** Horizontal parallax factor for the underlying page while popping (`-22%`). */
    const val UnderlayParallaxFraction: Float = 0.22f

    /** Safety clamp for normalized progress/sec spring handoff velocity. */
    const val MaxNormalizedVelocityPerSec: Float = 12f
}

internal enum class SwipeBackSlopDecision {
    UNDECIDED,
    COMMIT,
    REJECT,
}

internal fun isWithinSwipeBackEdge(
    downX: Float,
    containerWidthPx: Float,
    edgeWidthPx: Float,
    isRtl: Boolean = false,
): Boolean {
    if (!downX.isFinite() || !containerWidthPx.isFinite() || !edgeWidthPx.isFinite()) return false
    if (containerWidthPx <= 0f || edgeWidthPx <= 0f) return false
    val effectiveEdge = min(edgeWidthPx, containerWidthPx * IosSwipeBackDefaults.MaxEdgeFraction)
    if (effectiveEdge <= 0f) return false
    return if (isRtl) {
        downX >= (containerWidthPx - effectiveEdge) && downX <= containerWidthPx
    } else {
        downX >= 0f && downX <= effectiveEdge
    }
}

internal fun evaluateSwipeBackSlop(
    directedDx: Float,
    dy: Float,
    touchSlopPx: Float,
): SwipeBackSlopDecision {
    if (!directedDx.isFinite() || !dy.isFinite() || !touchSlopPx.isFinite()) {
        return SwipeBackSlopDecision.REJECT
    }
    val slop = touchSlopPx.coerceAtLeast(1f)
    if (directedDx <= -slop * 0.5f) {
        return SwipeBackSlopDecision.REJECT
    }
    val absDy = abs(dy)
    if (absDy >= slop && absDy * IosSwipeBackDefaults.HorizontalDirectionBias >= directedDx.coerceAtLeast(0f)) {
        return SwipeBackSlopDecision.REJECT
    }
    if (directedDx >= slop && directedDx > absDy * IosSwipeBackDefaults.HorizontalDirectionBias) {
        return SwipeBackSlopDecision.COMMIT
    }
    return SwipeBackSlopDecision.UNDECIDED
}

internal fun computeSwipeBackDragFraction(
    directedOffsetPx: Float,
    containerWidthPx: Float,
): Float {
    if (!directedOffsetPx.isFinite() || !containerWidthPx.isFinite() || containerWidthPx <= 0f) {
        return 0f
    }
    return (directedOffsetPx / containerWidthPx).coerceIn(0f, 1f)
}

/**
 * Converts horizontal finger velocity (positive in pop direction, px/s) to normalized
 * `detailProgress` velocity (`progress = 1f - dragFraction`, so rightward drag yields negative
 * velocity driving `progress` toward `0f`).
 */
internal fun computeSwipeBackProgressVelocity(
    directedVelocityPxPerSec: Float,
    containerWidthPx: Float,
): Float {
    if (!directedVelocityPxPerSec.isFinite() || !containerWidthPx.isFinite() || containerWidthPx <= 0f) {
        return 0f
    }
    val raw = -directedVelocityPxPerSec / containerWidthPx
    return raw.coerceIn(
        -IosSwipeBackDefaults.MaxNormalizedVelocityPerSec,
        IosSwipeBackDefaults.MaxNormalizedVelocityPerSec,
    )
}

internal fun shouldCommitSwipeBack(
    dragFraction: Float,
    directedVelocityPxPerSec: Float,
    commitVelocityPxPerSec: Float,
    cancelVelocityPxPerSec: Float,
): Boolean {
    val fraction = if (dragFraction.isFinite()) dragFraction.coerceIn(0f, 1f) else 0f
    val velocity = if (directedVelocityPxPerSec.isFinite()) directedVelocityPxPerSec else 0f
    val commitVel = if (commitVelocityPxPerSec.isFinite()) commitVelocityPxPerSec.coerceAtLeast(0f) else Float.MAX_VALUE
    val cancelVel = if (cancelVelocityPxPerSec.isFinite()) cancelVelocityPxPerSec.coerceAtLeast(0f) else Float.MAX_VALUE

    if (velocity <= -cancelVel) {
        return false
    }
    if (velocity >= commitVel && fraction >= IosSwipeBackDefaults.MinFlingCommitFraction) {
        return true
    }
    return fraction >= IosSwipeBackDefaults.CommitProgressThreshold
}

internal fun computeSwipeBackEdgeShadowAlpha(
    progress: Float,
    maxAlpha: Float = IosSwipeBackDefaults.MaxEdgeShadowAlpha,
): Float {
    if (!progress.isFinite() || !maxAlpha.isFinite() || maxAlpha <= 0f) return 0f
    val p = progress.coerceIn(0f, 1f)
    if (p <= 0.001f || p >= 0.999f) return 0f
    return (p * maxAlpha).coerceIn(0f, maxAlpha)
}

/**
 * Leading-edge interactive swipe-back gesture detector operating on [PointerEventPass.Initial].
 *
 * Only pointers that begin within [edgeWidth] of the leading edge are tracked, and events are
 * NEVER consumed until horizontal rightward travel exceeds touch slop and dominates vertical
 * travel. As a result:
 * - Taps on top-left back buttons and edge controls work untouched.
 * - Vertical scrolling near the edge wins cleanly.
 * - In-content horizontal scrolls (code blocks, diffs, tables) and row swipe gestures starting
 *   past [edgeWidth] are completely unaffected.
 * - Once committed, pointer events are consumed on [PointerEventPass.Initial] so child
 *   scrollables/clickables cancel cleanly without firing accidental actions.
 */
@Composable
fun Modifier.iosEdgeSwipeBack(
    enabled: Boolean,
    gestureKey: Any? = Unit,
    edgeWidth: Dp = IosSwipeBackDefaults.EdgeActivationWidth,
    onDragStart: () -> Unit,
    onDragFraction: (Float) -> Unit,
    onDragEnd: (commit: Boolean, directedVelocityPxPerSec: Float, containerWidthPx: Float) -> Unit,
    onDragCancel: () -> Unit,
): Modifier {
    if (!enabled) return this

    val currentOnDragStart by rememberUpdatedState(onDragStart)
    val currentOnDragFraction by rememberUpdatedState(onDragFraction)
    val currentOnDragEnd by rememberUpdatedState(onDragEnd)
    val currentOnDragCancel by rememberUpdatedState(onDragCancel)
    val layoutDirection = LocalLayoutDirection.current

    return this.pointerInput(gestureKey, edgeWidth, layoutDirection) {
        val edgeWidthPx = edgeWidth.toPx()
        val touchSlopPx = viewConfiguration.touchSlop.coerceAtLeast(1f)
        val commitVelPx = IosSwipeBackDefaults.CommitVelocityThreshold.toPx()
        val cancelVelPx = IosSwipeBackDefaults.CancelVelocityThreshold.toPx()
        val isRtl = layoutDirection == LayoutDirection.Rtl
        val dirSign = if (isRtl) -1f else 1f

        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            val containerWidthPx = size.width.toFloat()
            if (!isWithinSwipeBackEdge(down.position.x, containerWidthPx, edgeWidthPx, isRtl)) {
                return@awaitEachGesture
            }

            val pointerId = down.id
            val downPos = down.position
            val velocityTracker = VelocityTracker().apply {
                addPosition(down.uptimeMillis, Offset.Zero)
            }

            var committed = false
            var endedNormally = false
            var lastFraction = 0f

            try {
                while (true) {
                    val event = awaitPointerEvent(PointerEventPass.Initial)
                    val change = event.changes.firstOrNull { it.id == pointerId } ?: break
                    val directedDx = (change.position.x - downPos.x) * dirSign

                    if (!committed) {
                        if (!change.pressed) {
                            break
                        }
                        // Yield to multi-touch gestures (e.g. pinch) before committing.
                        if (event.changes.count { it.pressed } > 1) {
                            break
                        }
                        velocityTracker.addPosition(change.uptimeMillis, Offset(directedDx, 0f))
                        val dy = change.position.y - downPos.y
                        when (evaluateSwipeBackSlop(directedDx, dy, touchSlopPx)) {
                            SwipeBackSlopDecision.REJECT -> break
                            SwipeBackSlopDecision.UNDECIDED -> continue
                            SwipeBackSlopDecision.COMMIT -> {
                                committed = true
                                change.consume()
                                currentOnDragStart()
                                val initialOffset = (directedDx - touchSlopPx).coerceAtLeast(0f)
                                val fraction = computeSwipeBackDragFraction(initialOffset, containerWidthPx)
                                lastFraction = fraction
                                currentOnDragFraction(fraction)
                            }
                        }
                    } else {
                        change.consume()
                        velocityTracker.addPosition(change.uptimeMillis, Offset(directedDx, 0f))
                        if (!change.pressed) {
                            val rawVel = velocityTracker.calculateVelocity().x
                            val directedVel = if (rawVel.isFinite()) rawVel else 0f
                            val commit = shouldCommitSwipeBack(
                                dragFraction = lastFraction,
                                directedVelocityPxPerSec = directedVel,
                                commitVelocityPxPerSec = commitVelPx,
                                cancelVelocityPxPerSec = cancelVelPx,
                            )
                            endedNormally = true
                            currentOnDragEnd(commit, directedVel, containerWidthPx)
                            break
                        }
                        val visualOffset = (directedDx - touchSlopPx).coerceAtLeast(0f)
                        val fraction = computeSwipeBackDragFraction(visualOffset, containerWidthPx)
                        lastFraction = fraction
                        currentOnDragFraction(fraction)
                    }
                }
            } finally {
                if (committed && !endedNormally) {
                    currentOnDragCancel()
                }
            }
        }
    }
}

/**
 * Self-contained interactive iOS edge swipe-back wrapper for standalone full-screen overlays
 * (e.g. Quick Picker), tablet pushed detail panes, and nested sheet sub-pages.
 *
 * When [enabled] is `false` (Android or non-dismissible routes), renders [content] with zero
 * pointer-input or graphics-layer overhead.
 */
@Composable
fun IosSwipeBackDismissBox(
    enabled: Boolean,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
    gestureKey: Any? = Unit,
    showBackdropScrim: Boolean = true,
    showEdgeShadow: Boolean = true,
    clearFocusOnDragStart: Boolean = true,
    onInteractiveDismissStart: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    if (!enabled) {
        Box(modifier = modifier) {
            content()
        }
        return
    }

    val reducedMotion = rememberReducedMotion()
    val scrimColor = SkeinTheme.tokens.dropScrim
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val layoutDirection = LocalLayoutDirection.current
    val dirSign = if (layoutDirection == LayoutDirection.Rtl) -1f else 1f
    val coroutineScope = rememberCoroutineScope()

    val currentOnBack by rememberUpdatedState(onBack)
    val currentOnInteractiveDismissStart by rememberUpdatedState(onInteractiveDismissStart)

    // 1f = fully presented at rest, 0f = completely swiped off the trailing edge.
    val progress = remember(gestureKey) { Animatable(1f) }
    var isDragging by remember(gestureKey) { mutableStateOf(false) }
    var isSettlingCommit by remember(gestureKey) { mutableStateOf(false) }
    var settleJob by remember(gestureKey) { mutableStateOf<Job?>(null) }
    var measuredWidthPx by remember { mutableFloatStateOf(0f) }

    DisposableEffect(gestureKey) {
        onDispose {
            settleJob?.cancel()
            settleJob = null
        }
    }

    val gestureModifier = Modifier.iosEdgeSwipeBack(
        enabled = !isSettlingCommit,
        gestureKey = gestureKey,
        onDragStart = {
            settleJob?.cancel()
            settleJob = null
            isDragging = true
            if (clearFocusOnDragStart) {
                focusManager.clearFocus(force = true)
                keyboardController?.hide()
            }
        },
        onDragFraction = { fraction ->
            val target = (1f - fraction).coerceIn(0f, 1f)
            coroutineScope.launch(start = CoroutineStart.UNDISPATCHED) {
                progress.snapTo(target)
            }
        },
        onDragEnd = { commit, directedVel, containerWidthPx ->
            val widthPx = if (containerWidthPx > 0f) containerWidthPx else measuredWidthPx
            val progressVel = computeSwipeBackProgressVelocity(directedVel, widthPx)
            settleJob?.cancel()
            settleJob = coroutineScope.launch {
                if (commit) {
                    isSettlingCommit = true
                    currentOnInteractiveDismissStart?.invoke()
                    progress.animateTo(
                        targetValue = 0f,
                        animationSpec = SkeinMotion.navStackPopFloatSpring(reducedMotion),
                        initialVelocity = progressVel,
                    )
                    isDragging = false
                    currentOnBack()
                } else {
                    progress.animateTo(
                        targetValue = 1f,
                        animationSpec = SkeinMotion.navStackPushFloatSpring(reducedMotion),
                        initialVelocity = progressVel,
                    )
                    isDragging = false
                }
            }
        },
        onDragCancel = {
            if (!isSettlingCommit) {
                settleJob?.cancel()
                settleJob = coroutineScope.launch {
                    progress.animateTo(
                        targetValue = 1f,
                        animationSpec = SkeinMotion.navStackPushFloatSpring(reducedMotion),
                    )
                    isDragging = false
                }
            }
        },
    )

    Box(
        modifier = modifier
            .onSizeChanged { measuredWidthPx = it.width.toFloat() }
            .then(gestureModifier),
    ) {
        // Optional subtle backdrop scrim behind the sliding surface (zero recomposition per frame).
        if (showBackdropScrim) {
            Box(
                modifier = Modifier
                    .matchParentSize()
                    .drawBehind {
                        val p = progress.value
                        if (isDragging || (p > 0.001f && p < 0.999f)) {
                            val alpha = (p * IosSwipeBackDefaults.MaxBackdropScrimAlpha).coerceIn(0f, 1f)
                            if (alpha > 0.001f) {
                                drawRect(color = scrimColor.copy(alpha = alpha))
                            }
                        }
                    },
            )
        }

        // Sliding content layer with GPU-only translationX + leading-edge shadow strip.
        Box(
            modifier = Modifier
                .graphicsLayer {
                    val p = progress.value
                    translationX = if (p >= 0.999f && !isDragging) {
                        0f
                    } else {
                        size.width * (1f - p) * dirSign
                    }
                }
                .drawWithContent {
                    drawContent()
                    if (showEdgeShadow) {
                        val shadowAlpha = computeSwipeBackEdgeShadowAlpha(progress.value)
                        if (shadowAlpha > 0.001f) {
                            val shadowW = IosSwipeBackDefaults.EdgeShadowWidth.toPx()
                            if (layoutDirection == LayoutDirection.Rtl) {
                                drawRect(
                                    brush = Brush.horizontalGradient(
                                        colors = listOf(
                                            scrimColor.copy(alpha = shadowAlpha),
                                            Color.Transparent,
                                        ),
                                        startX = size.width,
                                        endX = size.width + shadowW,
                                    ),
                                    topLeft = Offset(size.width, 0f),
                                    size = Size(shadowW, size.height),
                                )
                            } else {
                                drawRect(
                                    brush = Brush.horizontalGradient(
                                        colors = listOf(
                                            Color.Transparent,
                                            scrimColor.copy(alpha = shadowAlpha),
                                        ),
                                        startX = -shadowW,
                                        endX = 0f,
                                    ),
                                    topLeft = Offset(-shadowW, 0f),
                                    size = Size(shadowW, size.height),
                                )
                            }
                        }
                    }
                },
        ) {
            content()

            // Block stray taps on the departing view while it completes its commit glide off-screen.
            if (isSettlingCommit) {
                Box(
                    modifier = Modifier
                        .matchParentSize()
                        .pointerInput(Unit) {
                            awaitPointerEventScope {
                                while (true) {
                                    awaitPointerEvent(PointerEventPass.Initial)
                                        .changes
                                        .forEach { it.consume() }
                                }
                            }
                        },
                )
            }
        }
    }
}
