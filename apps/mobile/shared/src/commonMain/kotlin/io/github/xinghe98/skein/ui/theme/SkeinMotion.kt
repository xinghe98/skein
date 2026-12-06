package io.github.xinghe98.skein.ui.theme

import androidx.compose.animation.ContentTransform
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.interaction.InteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.platform.rememberPlatformReduceMotion
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlin.math.PI
import kotlin.math.max
import kotlin.math.sin
import kotlin.time.TimeSource

// Restrained tactile motion timing constants aligned with desktop apps/desktop/internal/gui/motion.go.
const val FastMs: Int = 100
const val MicroMs: Int = 120
const val ContentMs: Int = 140
const val StandardMs: Int = 150
const val ModalMs: Int = 180

// Natural exponential deceleration curves (zero tacky bounce / elastic overshoot).
val EaseOutQuart = CubicBezierEasing(0.25f, 1f, 0.5f, 1f)
val EaseOutQuint = CubicBezierEasing(0.22f, 1f, 0.36f, 1f)
val EaseOutExpo = CubicBezierEasing(0.16f, 1f, 0.3f, 1f)
val EaseInOutStandard = CubicBezierEasing(0.2f, 0f, 0f, 1f)

object SkeinMotion {
    const val FastMs: Int = io.github.xinghe98.skein.ui.theme.FastMs
    const val MicroMs: Int = io.github.xinghe98.skein.ui.theme.MicroMs
    const val ContentMs: Int = io.github.xinghe98.skein.ui.theme.ContentMs
    const val StandardMs: Int = io.github.xinghe98.skein.ui.theme.StandardMs
    const val ModalMs: Int = io.github.xinghe98.skein.ui.theme.ModalMs

    // Refined route & expressive spatial timings (exit ~75% of enter).
    const val RouteEnterMs: Int = 260
    const val RouteExitMs: Int = 200
    const val TabEnterMs: Int = 190
    const val TabExitMs: Int = 140
    const val SheetEnterMs: Int = 220
    const val SheetExitMs: Int = 160

    const val ThinkingWeavePeriodSec: Float = 1.65f
    const val ThinkingStaticPhase: Float = (PI / 6.0).toFloat()
    const val ThinkingFpsCap: Int = 30
    const val ThinkingFrameIntervalMs: Long = 1000L / ThinkingFpsCap

    fun effectiveDuration(ms: Int, reducedMotion: Boolean): Int =
        io.github.xinghe98.skein.ui.theme.effectiveDuration(ms, reducedMotion)

    fun <T> spatialSpring(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else spring(dampingRatio = 0.88f, stiffness = 420f)

    fun <T> fastSpatialSpring(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else spring(dampingRatio = 0.90f, stiffness = 620f)

    fun <T> fastEffectsSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = ContentMs, easing = EaseOutQuart)

    fun <T> defaultEffectsSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = 200, easing = EaseOutQuint)

    fun <T> emphasisSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = RouteEnterMs, easing = EaseOutExpo)

    fun intOffsetSpatialSpec(reducedMotion: Boolean): FiniteAnimationSpec<IntOffset> =
        if (reducedMotion) snap() else tween(durationMillis = RouteEnterMs, easing = EaseOutExpo)

    fun intSizeSpatialSpec(reducedMotion: Boolean): FiniteAnimationSpec<IntSize> =
        if (reducedMotion) snap() else spring(dampingRatio = 0.90f, stiffness = Spring.StiffnessMediumLow)

    /**
     * Smooth spatial push/pop transition for navigating between Home <-> Thread / Pairing.
     * Uses horizontal depth parallax + subtle scale + fast exponential fade.
     */
    fun screenPushTransition(forward: Boolean, reducedMotion: Boolean): ContentTransform {
        if (reducedMotion) {
            return fadeIn(snap()) togetherWith fadeOut(snap())
        }
        val enterOffset: (Int) -> Int = if (forward) { w -> w / 4 } else { w -> -w / 8 }
        val exitOffset: (Int) -> Int = if (forward) { w -> -w / 8 } else { w -> w / 3 }
        val enter = slideInHorizontally(
            animationSpec = tween(durationMillis = RouteEnterMs, easing = EaseOutExpo),
            initialOffsetX = enterOffset,
        ) + fadeIn(
            animationSpec = tween(durationMillis = ModalMs, easing = EaseOutQuart),
        ) + scaleIn(
            animationSpec = tween(durationMillis = RouteEnterMs, easing = EaseOutExpo),
            initialScale = 0.985f,
        )
        val exit = slideOutHorizontally(
            animationSpec = tween(durationMillis = RouteExitMs, easing = EaseOutQuart),
            targetOffsetX = exitOffset,
        ) + fadeOut(
            animationSpec = tween(durationMillis = ContentMs, easing = EaseOutQuart),
        )
        return enter togetherWith exit
    }

    /**
     * Directional subtle horizontal glide + crossfade for top-level bottom tab switching
     * and `[Chat | Diff | Files | Plan]` workspace view transitions.
     */
    fun tabSwitchTransition(direction: Int, reducedMotion: Boolean): ContentTransform {
        if (reducedMotion) {
            return fadeIn(snap()) togetherWith fadeOut(snap())
        }
        val sign = when {
            direction > 0 -> 1
            direction < 0 -> -1
            else -> 0
        }
        val enter = if (sign == 0) {
            fadeIn(tween(TabEnterMs, easing = EaseOutQuart))
        } else {
            slideInHorizontally(
                animationSpec = tween(TabEnterMs, easing = EaseOutQuint),
                initialOffsetX = { (it / 16) * sign },
            ) + fadeIn(tween(TabEnterMs, easing = EaseOutQuart))
        }
        val exit = if (sign == 0) {
            fadeOut(tween(TabExitMs, easing = EaseOutQuart))
        } else {
            slideOutHorizontally(
                animationSpec = tween(TabExitMs, easing = EaseOutQuart),
                targetOffsetX = { -(it / 20) * sign },
            ) + fadeOut(tween(TabExitMs, easing = EaseOutQuart))
        }
        return enter togetherWith exit
    }

    fun modalOverlayEnter(reducedMotion: Boolean): EnterTransition =
        if (reducedMotion) {
            fadeIn(snap())
        } else {
            fadeIn(tween(ModalMs, easing = EaseOutQuart)) +
                scaleIn(tween(SheetEnterMs, easing = EaseOutExpo), initialScale = 0.96f)
        }

    fun modalOverlayExit(reducedMotion: Boolean): ExitTransition =
        if (reducedMotion) {
            fadeOut(snap())
        } else {
            fadeOut(tween(ContentMs, easing = EaseOutQuart)) +
                scaleOut(tween(SheetExitMs, easing = EaseOutQuart), targetScale = 0.97f)
        }

    fun expandEnter(reducedMotion: Boolean): EnterTransition =
        if (reducedMotion) {
            fadeIn(snap())
        } else {
            expandVertically(tween(SheetEnterMs, easing = EaseOutQuint)) +
                fadeIn(tween(StandardMs, easing = EaseOutQuart))
        }

    fun collapseExit(reducedMotion: Boolean): ExitTransition =
        if (reducedMotion) {
            fadeOut(snap())
        } else {
            shrinkVertically(tween(SheetExitMs, easing = EaseOutQuart)) +
                fadeOut(tween(MicroMs, easing = EaseOutQuart))
        }
}

fun effectiveDuration(ms: Int, reducedMotion: Boolean): Int =
    if (reducedMotion || ms <= 0) 0 else ms

@Composable
fun rememberReducedMotion(): Boolean = rememberPlatformReduceMotion()

/**
 * Tactile Zeron press micro-scale (0.982f on press, spring release).
 * Automatically no-ops when OS Reduced Motion is active.
 */
fun Modifier.zeronPressScale(
    interactionSource: InteractionSource,
    pressedScale: Float = 0.982f,
): Modifier = composed {
    val reducedMotion = rememberReducedMotion()
    val pressed by interactionSource.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed && !reducedMotion) pressedScale else 1f,
        animationSpec = SkeinMotion.fastSpatialSpring(reducedMotion),
        label = "zeron-press-scale",
    )
    this.graphicsLayer {
        scaleX = scale
        scaleY = scale
    }
}

/**
 * Skein's 3-bead braided sine-wave thinking indicator, matching desktop `drawThinkingWeaveLoader`.
 * Throttled to 30fps while active; under OS Reduced Motion, gracefully degrades to 3 static dots.
 */
@Composable
fun BraidedThinkingIndicator(
    color: Color,
    modifier: Modifier = Modifier,
    mutedColor: Color = SkeinTheme.colors.textMuted,
    strokeWidthDp: Float = SkeinTheme.tokens.glyphStroke,
) {
    val reducedMotion = rememberReducedMotion()
    val muted = mutedColor
    val glyphStroke = strokeWidthDp

    var phase by remember { mutableFloatStateOf(SkeinMotion.ThinkingStaticPhase) }

    LaunchedEffect(reducedMotion) {
        if (reducedMotion) {
            phase = SkeinMotion.ThinkingStaticPhase
            return@LaunchedEffect
        }
        val startMark = TimeSource.Monotonic.markNow()
        while (isActive) {
            val elapsedNs = startMark.elapsedNow().inWholeNanoseconds % 3_600_000_000_000L
            val elapsedSec = elapsedNs / 1_000_000_000.0
            phase = ((elapsedSec / SkeinMotion.ThinkingWeavePeriodSec) * 2.0 * PI).toFloat()
            delay(SkeinMotion.ThinkingFrameIntervalMs)
        }
    }

    Canvas(
        modifier = modifier.defaultMinSize(minWidth = 18.dp, minHeight = 14.dp),
    ) {
        if (size.width <= 2f || size.height <= 2f) return@Canvas

        val padX = 1.5.dp.toPx()
        val spanW = (size.width - 2f * padX).coerceAtLeast(1f)
        val cy = size.height * 0.5f

        if (reducedMotion) {
            val dotRadius = 1.4.dp.toPx()
            val positions = floatArrayOf(0.20f, 0.50f, 0.80f)
            for (k in 0 until 3) {
                val bx = padX + spanW * positions[k]
                val dotColor = mixOklab(color, muted, k * 0.22f).copy(alpha = 0.85f)
                drawCircle(
                    color = dotColor,
                    radius = dotRadius,
                    center = Offset(bx, cy),
                )
            }
            return@Canvas
        }

        val amp = size.height * 0.26f
        val samples = 13
        val strandPath = Path()
        for (i in 0 until samples) {
            val u = i.toDouble() / (samples - 1)
            val env = sin(u * PI)
            val x = padX + spanW * u.toFloat()
            val y = cy + amp * (env * sin(u * 2.0 * PI - phase)).toFloat()
            if (i == 0) {
                strandPath.moveTo(x, y)
            } else {
                strandPath.lineTo(x, y)
            }
        }

        val lineWidthPx = max(0.9f, glyphStroke * 0.8f).dp.toPx()
        val strandColor = mixOklab(color, muted, 0.45f).copy(alpha = 0.55f)
        drawPath(
            path = strandPath,
            color = strandColor,
            style = Stroke(width = lineWidthPx, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )

        for (k in 0 until 3) {
            var u = (phase / (2.0 * PI) + k / 3.0) % 1.0
            if (u < 0.0) u += 1.0
            val env = sin(u * PI)
            val bx = padX + spanW * u.toFloat()
            val by = cy + amp * (env * sin(u * 2.0 * PI - phase)).toFloat()
            val diameterPx = (2.0f + 1.2f * env.toFloat()).dp.toPx()
            val beadColor = mixOklab(color, muted, k * 0.22f).copy(alpha = 0.55f + 0.45f * env.toFloat())
            drawCircle(
                color = beadColor,
                radius = diameterPx / 2f,
                center = Offset(bx, by),
            )
        }
    }
}
