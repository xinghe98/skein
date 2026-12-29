package io.github.xinghe98.skein.ui.theme

import androidx.compose.animation.ContentTransform
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.FiniteAnimationSpec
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
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.interaction.InteractionSource
import androidx.compose.foundation.interaction.PressInteraction
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.layout.Measurable
import androidx.compose.ui.layout.MeasureResult
import androidx.compose.ui.layout.MeasureScope
import androidx.compose.ui.node.CompositionLocalConsumerModifierNode
import androidx.compose.ui.node.LayoutModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.currentValueOf
import androidx.compose.ui.node.invalidatePlacement
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.platform.rememberPlatformReduceMotion
import io.github.xinghe98.skein.protocol.ProtocolConstants
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sin
import kotlin.time.TimeSource

// Taut-loom tactile motion timing constants derived from single-source design/tokens.json (SkeinTokensGen.kt).
const val MicroMs: Int = SkeinGeneratedTokens.MotionMicroMs
const val FastMs: Int = SkeinGeneratedTokens.MotionFastMs
const val ContentMs: Int = SkeinGeneratedTokens.MotionContentMs
const val StandardMs: Int = SkeinGeneratedTokens.MotionFastMs
const val ModalMs: Int = SkeinGeneratedTokens.MotionModalMs
const val ExitFastMs: Int = SkeinGeneratedTokens.MotionExitFastMs
const val ExitModalMs: Int = SkeinGeneratedTokens.MotionExitModalMs

// Natural exponential deceleration curves from design/tokens.json (zero bounce / elastic overshoot).
val EaseOutQuart = CubicBezierEasing(
    SkeinGeneratedTokens.MotionEaseOutQuartX1,
    SkeinGeneratedTokens.MotionEaseOutQuartY1,
    SkeinGeneratedTokens.MotionEaseOutQuartX2,
    SkeinGeneratedTokens.MotionEaseOutQuartY2,
)
val EaseOutQuint = CubicBezierEasing(
    SkeinGeneratedTokens.MotionEaseOutQuintX1,
    SkeinGeneratedTokens.MotionEaseOutQuintY1,
    SkeinGeneratedTokens.MotionEaseOutQuintX2,
    SkeinGeneratedTokens.MotionEaseOutQuintY2,
)
val EaseOutExpo = CubicBezierEasing(
    SkeinGeneratedTokens.MotionEaseOutExpoX1,
    SkeinGeneratedTokens.MotionEaseOutExpoY1,
    SkeinGeneratedTokens.MotionEaseOutExpoX2,
    SkeinGeneratedTokens.MotionEaseOutExpoY2,
)
val EaseInOutStandard = CubicBezierEasing(0.2f, 0f, 0f, 1f)

object SkeinMotion {
    const val MicroMs: Int = io.github.xinghe98.skein.ui.theme.MicroMs
    const val FastMs: Int = io.github.xinghe98.skein.ui.theme.FastMs
    const val ContentMs: Int = io.github.xinghe98.skein.ui.theme.ContentMs
    const val StandardMs: Int = io.github.xinghe98.skein.ui.theme.StandardMs
    const val ModalMs: Int = io.github.xinghe98.skein.ui.theme.ModalMs
    const val ExitFastMs: Int = io.github.xinghe98.skein.ui.theme.ExitFastMs
    const val ExitModalMs: Int = io.github.xinghe98.skein.ui.theme.ExitModalMs

    // Single-source route, tab, toast, shuttle & stagger timings (exit <= enter).
    const val RouteEnterMs: Int = SkeinGeneratedTokens.MotionRouteEnterMs
    const val RouteExitMs: Int = SkeinGeneratedTokens.MotionRouteExitMs
    const val TabEnterMs: Int = SkeinGeneratedTokens.MotionTabEnterMs
    const val TabExitMs: Int = SkeinGeneratedTokens.MotionTabExitMs
    const val SheetEnterMs: Int = SkeinGeneratedTokens.MotionModalMs
    const val SheetExitMs: Int = SkeinGeneratedTokens.MotionExitModalMs
    const val ToastEnterMs: Int = SkeinGeneratedTokens.MotionToastEnterMs
    const val ToastExitMs: Int = SkeinGeneratedTokens.MotionToastExitMs
    const val ShuttleSweepMs: Int = SkeinGeneratedTokens.MotionShuttleSweepMs
    const val StaggerStepMs: Int = SkeinGeneratedTokens.MotionStaggerStepMs
    const val StaggerMaxItems: Int = SkeinGeneratedTokens.MotionStaggerMaxItems

    // Critical-damped taut spring constants (zero overshoot).
    const val SpringBounce: Float = SkeinGeneratedTokens.MotionSpringBounce
    const val SpringDampingTaut: Float = SkeinGeneratedTokens.MotionSpringDampingTaut
    const val SpringStiffnessCrisp: Float = SkeinGeneratedTokens.MotionSpringStiffnessCrisp
    const val SpringStiffnessLead: Float = SkeinGeneratedTokens.MotionSpringStiffnessLead
    const val SpringStiffnessTrail: Float = SkeinGeneratedTokens.MotionSpringStiffnessTrail

    const val ThinkingWeavePeriodSec: Float = 1.65f
    const val ThinkingStaticPhase: Float = (PI / 6.0).toFloat()
    const val ThinkingFpsCap: Int = 30
    const val ThinkingFrameIntervalMs: Long = 1000L / ThinkingFpsCap
    const val PeerRelayStitchPeriodSec: Float = 1.4f

    fun effectiveDuration(ms: Int, reducedMotion: Boolean): Int =
        io.github.xinghe98.skein.ui.theme.effectiveDuration(ms, reducedMotion)

    /**
     * Stagger delay for list/row choreography capped at `(StaggerMaxItems - 1) * StaggerStepMs`
     * so large collections stay crisp and immediate.
     */
    fun staggerDelayMs(index: Int, reducedMotion: Boolean = false): Int {
        if (reducedMotion || index <= 0) return 0
        return index.coerceAtMost((StaggerMaxItems - 1).coerceAtLeast(0)) * StaggerStepMs
    }

    fun <T> spatialSpring(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else spring(dampingRatio = SpringDampingTaut, stiffness = SpringStiffnessTrail)

    fun <T> fastSpatialSpring(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else spring(dampingRatio = SpringDampingTaut, stiffness = SpringStiffnessCrisp)

    fun spatialFloatSpring(
        reducedMotion: Boolean,
        visibilityThreshold: Float = 0.001f,
    ): FiniteAnimationSpec<Float> =
        if (reducedMotion) {
            snap()
        } else {
            spring(
                dampingRatio = SpringDampingTaut,
                stiffness = SpringStiffnessTrail,
                visibilityThreshold = visibilityThreshold,
            )
        }

    fun fastSpatialFloatSpring(
        reducedMotion: Boolean,
        visibilityThreshold: Float = 0.001f,
    ): FiniteAnimationSpec<Float> =
        if (reducedMotion) {
            snap()
        } else {
            spring(
                dampingRatio = SpringDampingTaut,
                stiffness = SpringStiffnessCrisp,
                visibilityThreshold = visibilityThreshold,
            )
        }

    fun <T> microEffectsSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = MicroMs, easing = EaseOutExpo)

    fun <T> exitFastEffectsSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = ExitFastMs, easing = EaseOutExpo)

    fun <T> fastEffectsSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = ContentMs, easing = EaseOutQuart)

    fun <T> defaultEffectsSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = ModalMs, easing = EaseOutQuint)

    fun <T> emphasisSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = RouteEnterMs, easing = EaseOutExpo)

    fun <T> toastEnterSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = ToastEnterMs, easing = EaseOutExpo)

    fun <T> toastExitSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = ToastExitMs, easing = EaseOutExpo)

    fun <T> shuttleSweepSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = ShuttleSweepMs, easing = EaseOutExpo)

    fun <T> disclosureChevronSpec(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else tween(durationMillis = MicroMs, easing = EaseOutExpo)

    @Composable
    fun rememberChevronRotation(
        expanded: Boolean,
        collapsedDeg: Float = 0f,
        expandedDeg: Float = 180f,
        label: String = "skein-chevron-rotation",
    ): Float {
        val reducedMotion = rememberReducedMotion()
        val rotation by animateFloatAsState(
            targetValue = if (expanded) expandedDeg else collapsedDeg,
            animationSpec = disclosureChevronSpec(reducedMotion),
            label = label,
        )
        return rotation
    }

    /** Restrained scale the newly focused bottom tab glyph settles up from (`0.92f -> 1.0f`). */
    const val NavIconPopFromScale: Float = 0.92f

    /** Leading edge of the bottom tab capsule: reaches the target tab first with zero overshoot. */
    fun <T> navCapsuleLeadSpring(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else spring(dampingRatio = SpringDampingTaut, stiffness = SpringStiffnessLead)

    /** Trailing edge of the bottom tab capsule: trails tautly for a loom-thread stretch with zero overshoot. */
    fun <T> navCapsuleTrailSpring(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else spring(dampingRatio = SpringDampingTaut, stiffness = SpringStiffnessTrail)

    fun navCapsuleLeadFloatSpring(
        reducedMotion: Boolean,
        visibilityThreshold: Float = 0.001f,
    ): FiniteAnimationSpec<Float> =
        if (reducedMotion) {
            snap()
        } else {
            spring(
                dampingRatio = SpringDampingTaut,
                stiffness = SpringStiffnessLead,
                visibilityThreshold = visibilityThreshold,
            )
        }

    fun navCapsuleTrailFloatSpring(
        reducedMotion: Boolean,
        visibilityThreshold: Float = 0.001f,
    ): FiniteAnimationSpec<Float> =
        if (reducedMotion) {
            snap()
        } else {
            spring(
                dampingRatio = SpringDampingTaut,
                stiffness = SpringStiffnessTrail,
                visibilityThreshold = visibilityThreshold,
            )
        }

    /** Taut zero-overshoot micro settle for the newly focused bottom tab glyph (`0.92f -> 1.0f`). */
    fun <T> navIconPopSpring(reducedMotion: Boolean): FiniteAnimationSpec<T> =
        if (reducedMotion) snap() else spring(dampingRatio = SpringDampingTaut, stiffness = SpringStiffnessCrisp)

    fun intOffsetSpatialSpec(reducedMotion: Boolean): FiniteAnimationSpec<IntOffset> =
        if (reducedMotion) snap() else tween(durationMillis = RouteEnterMs, easing = EaseOutExpo)

    fun intSizeSpatialSpec(reducedMotion: Boolean): FiniteAnimationSpec<IntSize> =
        if (reducedMotion) {
            snap()
        } else {
            spring(
                dampingRatio = SpringDampingTaut,
                stiffness = SpringStiffnessTrail,
                visibilityThreshold = IntSize(1, 1),
            )
        }

    /** Zero-overshoot spring stiffness for compact navigation stack push/pop glides (pop >= push). */
    const val NavStackPushStiffness: Float = 420f
    const val NavStackPopStiffness: Float = 480f

    fun navStackPushFloatSpring(
        reducedMotion: Boolean,
        visibilityThreshold: Float = 0.001f,
    ): FiniteAnimationSpec<Float> =
        if (reducedMotion) {
            snap()
        } else {
            spring(
                dampingRatio = SpringDampingTaut,
                stiffness = NavStackPushStiffness,
                visibilityThreshold = visibilityThreshold,
            )
        }

    fun navStackPopFloatSpring(
        reducedMotion: Boolean,
        visibilityThreshold: Float = 0.001f,
    ): FiniteAnimationSpec<Float> =
        if (reducedMotion) {
            snap()
        } else {
            spring(
                dampingRatio = SpringDampingTaut,
                stiffness = NavStackPopStiffness,
                visibilityThreshold = visibilityThreshold,
            )
        }

    /**
     * Smooth spatial push/pop transition for navigating between routes inside AnimatedContent.
     * Keeps the entering full-screen surface opaque (no full-screen alpha/scale offscreen saveLayer
     * on Skiko/Metal) while gliding horizontally over a subtle parallax exit.
     */
    fun screenPushTransition(forward: Boolean, reducedMotion: Boolean): ContentTransform {
        if (reducedMotion) {
            return fadeIn(snap()) togetherWith fadeOut(snap())
        }
        val enterOffset: (Int) -> Int = if (forward) { w -> w / 3 } else { w -> -w / 6 }
        val exitOffset: (Int) -> Int = if (forward) { w -> -w / 6 } else { w -> w / 3 }
        val enter = slideInHorizontally(
            animationSpec = tween(durationMillis = RouteEnterMs, easing = EaseOutQuint),
            initialOffsetX = enterOffset,
        )
        val exit = slideOutHorizontally(
            animationSpec = tween(durationMillis = RouteExitMs, easing = EaseOutQuart),
            targetOffsetX = exitOffset,
        ) + fadeOut(
            animationSpec = tween(durationMillis = ExitModalMs, easing = EaseOutQuart),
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
                animationSpec = tween(TabEnterMs, easing = EaseOutExpo),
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
            fadeOut(tween(ExitModalMs, easing = EaseOutQuart)) +
                scaleOut(tween(SheetExitMs, easing = EaseOutQuart), targetScale = 0.97f)
        }

    fun expandEnter(reducedMotion: Boolean): EnterTransition =
        if (reducedMotion) {
            fadeIn(snap())
        } else {
            expandVertically(tween(SheetEnterMs, easing = EaseOutQuint)) +
                fadeIn(tween(FastMs, easing = EaseOutQuart))
        }

    fun collapseExit(reducedMotion: Boolean): ExitTransition =
        if (reducedMotion) {
            fadeOut(snap())
        } else {
            shrinkVertically(tween(SheetExitMs, easing = EaseOutQuart)) +
                fadeOut(tween(ExitFastMs, easing = EaseOutQuart))
        }

    fun toastEnterTransition(reducedMotion: Boolean): EnterTransition =
        if (reducedMotion) {
            fadeIn(snap())
        } else {
            slideInVertically(
                animationSpec = toastEnterSpec(false),
                initialOffsetY = { it / 3 },
            ) + fadeIn(
                animationSpec = toastEnterSpec(false),
            )
        }

    fun toastExitTransition(reducedMotion: Boolean): ExitTransition =
        if (reducedMotion) {
            fadeOut(snap())
        } else {
            scaleOut(
                animationSpec = toastExitSpec(false),
                targetScale = 0.96f,
            ) + fadeOut(
                animationSpec = toastExitSpec(false),
            )
        }

    fun scaleFadeEnter(
        reducedMotion: Boolean,
        initialScale: Float = 0.86f,
    ): EnterTransition =
        if (reducedMotion) {
            fadeIn(snap())
        } else {
            fadeIn(microEffectsSpec(false)) +
                scaleIn(microEffectsSpec(false), initialScale = initialScale)
        }

    fun scaleFadeExit(
        reducedMotion: Boolean,
        targetScale: Float = 0.86f,
    ): ExitTransition =
        if (reducedMotion) {
            fadeOut(snap())
        } else {
            fadeOut(exitFastEffectsSpec(false)) +
                scaleOut(exitFastEffectsSpec(false), targetScale = targetScale)
        }

    fun composerMorphTransition(reducedMotion: Boolean): ContentTransform =
        if (reducedMotion) {
            fadeIn(snap()) togetherWith fadeOut(snap())
        } else {
            scaleFadeEnter(false, initialScale = 0.86f) togetherWith
                scaleFadeExit(false, targetScale = 0.86f)
        }
}

fun effectiveDuration(ms: Int, reducedMotion: Boolean): Int =
    if (reducedMotion || ms <= 0) 0 else ms

val LocalSkeinReducedMotion = compositionLocalOf<Boolean?> { null }

val LocalSkeinAnimationsActive = compositionLocalOf { true }

@Composable
fun rememberReducedMotion(): Boolean =
    LocalSkeinReducedMotion.current ?: rememberPlatformReduceMotion()

/**
 * Tactile press micro-scale (0.982f on press, zero-overshoot taut spring release).
 * Implemented as a zero-subcomposition [ModifierNodeElement] that allocates neither an
 * [Animatable] nor a graphics layer while idle, eliminating frame-1 navigation/scroll overhead.
 * Automatically no-ops when OS Reduced Motion is active.
 */
fun Modifier.skeinPressScale(
    interactionSource: InteractionSource,
    pressedScale: Float = 0.982f,
): Modifier = this then SkeinPressScaleElement(
    interactionSource = interactionSource,
    pressedScale = pressedScale,
)

private data class SkeinPressScaleElement(
    val interactionSource: InteractionSource,
    val pressedScale: Float,
) : ModifierNodeElement<SkeinPressScaleNode>() {
    override fun create(): SkeinPressScaleNode =
        SkeinPressScaleNode(interactionSource = interactionSource, pressedScale = pressedScale)

    override fun update(node: SkeinPressScaleNode) {
        node.updateParams(interactionSource = interactionSource, pressedScale = pressedScale)
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "skeinPressScale"
        properties["pressedScale"] = pressedScale
    }
}

private class SkeinPressScaleNode(
    private var interactionSource: InteractionSource,
    private var pressedScale: Float,
) : Modifier.Node(), LayoutModifierNode, CompositionLocalConsumerModifierNode {

    private var collectJob: Job? = null
    private var animateJob: Job? = null
    private var scaleAnimatable: Animatable<Float, *>? = null
    private var pressCount: Int = 0
    // Plain fields + invalidatePlacement() avoid allocating SnapshotState per node and
    // prevent illegal Compose snapshot writes during Modifier.Node.onDetach().
    private var hasActiveScale: Boolean = false
    private var currentScale: Float = 1f

    override fun onAttach() {
        pressCount = 0
        hasActiveScale = false
        currentScale = 1f
        scaleAnimatable = null
        startCollecting()
    }

    override fun onDetach() {
        collectJob?.cancel()
        collectJob = null
        animateJob?.cancel()
        animateJob = null
        scaleAnimatable = null
        pressCount = 0
        hasActiveScale = false
        currentScale = 1f
    }

    private fun updateScaleState(active: Boolean, scale: Float) {
        if (hasActiveScale == active && currentScale == scale) return
        hasActiveScale = active
        currentScale = scale
        if (isAttached) {
            invalidatePlacement()
        }
    }

    fun updateParams(interactionSource: InteractionSource, pressedScale: Float) {
        val sourceChanged = this.interactionSource !== interactionSource
        this.pressedScale = pressedScale
        if (sourceChanged) {
            this.interactionSource = interactionSource
            pressCount = 0
            if (isAttached) {
                startCollecting()
                animateToTarget(pressed = false)
            }
        }
    }

    private fun startCollecting() {
        collectJob?.cancel()
        val source = interactionSource
        collectJob = coroutineScope.launch {
            source.interactions.collect { interaction ->
                when (interaction) {
                    is PressInteraction.Press -> {
                        pressCount += 1
                        if (pressCount == 1) {
                            animateToTarget(pressed = true)
                        }
                    }
                    is PressInteraction.Release,
                    is PressInteraction.Cancel,
                    -> {
                        if (pressCount > 0) {
                            pressCount -= 1
                        }
                        if (pressCount == 0) {
                            animateToTarget(pressed = false)
                        }
                    }
                }
            }
        }
    }

    private fun animateToTarget(pressed: Boolean) {
        val reducedMotion = isAttached && (currentValueOf(LocalSkeinReducedMotion) == true)
        if (reducedMotion) {
            animateJob?.cancel()
            animateJob = null
            updateScaleState(active = false, scale = 1f)
            return
        }
        val target = if (pressed) pressedScale else 1f
        if (!pressed && !hasActiveScale && currentScale == 1f) {
            return
        }
        updateScaleState(active = true, scale = currentScale)
        val anim = scaleAnimatable ?: Animatable(currentScale).also { scaleAnimatable = it }
        animateJob?.cancel()
        val spec = if (pressed) {
            spring(
                dampingRatio = SkeinMotion.SpringDampingTaut,
                stiffness = SkeinMotion.SpringStiffnessLead,
                visibilityThreshold = 0.0005f,
            )
        } else {
            spring(
                dampingRatio = SkeinMotion.SpringDampingTaut,
                stiffness = SkeinMotion.SpringStiffnessCrisp,
                visibilityThreshold = 0.0005f,
            )
        }
        animateJob = coroutineScope.launch {
            try {
                anim.animateTo(targetValue = target, animationSpec = spec) {
                    updateScaleState(active = true, scale = value)
                }
                val stillActive = pressed || target != 1f
                updateScaleState(active = stillActive, scale = target)
            } catch (_: Throwable) {
                // Cancelled by subsequent press/release or detach
            }
        }
    }

    override fun MeasureScope.measure(
        measurable: Measurable,
        constraints: Constraints,
    ): MeasureResult {
        val placeable = measurable.measure(constraints)
        return layout(placeable.width, placeable.height) {
            if (!hasActiveScale) {
                placeable.place(0, 0)
            } else {
                placeable.placeWithLayer(0, 0) {
                    val s = currentScale
                    scaleX = s
                    scaleY = s
                }
            }
        }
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
    val animationsActive = LocalSkeinAnimationsActive.current
    val muted = mutedColor
    val glyphStroke = strokeWidthDp
    val strandPath = remember { Path() }

    var phase by remember { mutableFloatStateOf(SkeinMotion.ThinkingStaticPhase) }

    LaunchedEffect(reducedMotion, animationsActive) {
        if (reducedMotion) {
            phase = SkeinMotion.ThinkingStaticPhase
            return@LaunchedEffect
        }
        if (!animationsActive) {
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
        strandPath.reset()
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

/**
 * Gentle 3-dot breathing ellipsis indicator for optimistic message delivery,
 * honoring OS Reduced Motion with a calm static 3-dot fallback.
 */
@Composable
fun GentleEllipsisIndicator(
    color: Color,
    modifier: Modifier = Modifier,
    contentDescription: String? = null,
) {
    val reducedMotion = rememberReducedMotion()
    val animationsActive = LocalSkeinAnimationsActive.current
    var phase by remember { mutableFloatStateOf(0f) }

    LaunchedEffect(reducedMotion, animationsActive) {
        if (reducedMotion) {
            phase = 0f
            return@LaunchedEffect
        }
        if (!animationsActive) {
            return@LaunchedEffect
        }
        val startMark = TimeSource.Monotonic.markNow()
        val periodSec = 1.40
        while (isActive) {
            val elapsedNs = startMark.elapsedNow().inWholeNanoseconds % 3_600_000_000_000L
            val elapsedSec = elapsedNs / 1_000_000_000.0
            phase = ((elapsedSec / periodSec) * 2.0 * PI).toFloat()
            delay(SkeinMotion.ThinkingFrameIntervalMs)
        }
    }

    val semanticsModifier = if (contentDescription != null) {
        modifier.semantics { this.contentDescription = contentDescription }
    } else {
        modifier
    }

    Canvas(
        modifier = semanticsModifier.defaultMinSize(minWidth = 22.dp, minHeight = 14.dp),
    ) {
        if (size.width <= 2f || size.height <= 2f) return@Canvas

        val padX = 3.dp.toPx()
        val spanW = (size.width - 2f * padX).coerceAtLeast(1f)
        val cy = size.height * 0.5f
        val positions = floatArrayOf(0.15f, 0.50f, 0.85f)

        if (reducedMotion) {
            val dotRadius = 1.75.dp.toPx()
            for (k in 0 until 3) {
                drawCircle(
                    color = color.copy(alpha = 0.72f),
                    radius = dotRadius,
                    center = Offset(padX + spanW * positions[k], cy),
                )
            }
            return@Canvas
        }

        val liftMax = 0.9.dp.toPx()
        for (k in 0 until 3) {
            val wave = (0.5 + 0.5 * sin(phase.toDouble() - k * 1.15)).toFloat()
            val dotAlpha = 0.28f + 0.67f * wave
            val dotRadius = (1.50f + 0.60f * wave).dp.toPx()
            val bx = padX + spanW * positions[k]
            val by = cy - liftMax * wave
            drawCircle(
                color = color.copy(alpha = dotAlpha),
                radius = dotRadius,
                center = Offset(bx, by),
            )
        }
    }
}

enum class ActivityLoaderKind {
    COMMAND,
    SCAN,
    EDIT,
    SUBAGENT,
    TOOL,
}

fun classifyActivityLoaderKind(
    category: String,
    kind: String = "",
    name: String = "",
): ActivityLoaderKind {
    val cat = category.trim().lowercase()
    val k = kind.trim().lowercase()
    val n = name.trim().lowercase()

    when (cat) {
        ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT -> return ActivityLoaderKind.SUBAGENT
        ProtocolConstants.ACTIVITY_CATEGORY_COMMAND -> return ActivityLoaderKind.COMMAND
        ProtocolConstants.ACTIVITY_CATEGORY_EDIT -> return ActivityLoaderKind.EDIT
    }

    val combined = "$k $n"
    if (matchesAnyToken(combined, SCAN_LOADER_KEYWORDS)) {
        return ActivityLoaderKind.SCAN
    }
    if (matchesAnyToken(combined, COMMAND_LOADER_KEYWORDS)) {
        return ActivityLoaderKind.COMMAND
    }
    if (matchesAnyToken(combined, EDIT_LOADER_KEYWORDS)) {
        return ActivityLoaderKind.EDIT
    }
    if (matchesAnyToken(combined, SUBAGENT_LOADER_KEYWORDS)) {
        return ActivityLoaderKind.SUBAGENT
    }
    return ActivityLoaderKind.TOOL
}

private val SCAN_LOADER_KEYWORDS = listOf(
    "read", "search", "grep", "ripgrep", "glob", "find", "list", "ls",
    "fetch", "web", "browse", "inspect", "view", "scan", "query", "lookup",
)
private val COMMAND_LOADER_KEYWORDS = listOf(
    "command", "cmd", "exec", "shell", "bash", "terminal", "pwsh", "powershell", "run_command",
)
private val EDIT_LOADER_KEYWORDS = listOf(
    "edit", "write", "patch", "replace", "apply", "create_file", "delete_file", "refactor",
)
private val SUBAGENT_LOADER_KEYWORDS = listOf(
    "subagent", "agent", "delegate", "swarm", "spawn", "task",
)

private fun matchesAnyToken(haystack: String, keywords: List<String>): Boolean {
    if (haystack.isBlank()) return false
    val tokens = haystack.split(Regex("[^a-z0-9_]+")).filter { it.isNotEmpty() }
    for (kw in keywords) {
        if (kw.contains('_')) {
            if (haystack.contains(kw)) return true
        } else {
            for (tok in tokens) {
                if (tok == kw || tok.startsWith(kw)) return true
            }
        }
    }
    return false
}

/**
 * Distinct non-thinking Canvas activity loaders matching activity semantics:
 * - COMMAND: rhythmic 3-bar equalizer
 * - SCAN (read/search/grep/fetch): rotating sweep arc
 * - EDIT: shimmering code lines
 * - SUBAGENT: dual-node relay pulse
 * - TOOL / MCP: orbiting beads around an anchor
 *
 * All animations throttle to 30fps and degrade to clear static emblems under OS Reduced Motion.
 */
@Composable
fun ActivityCategoryLoader(
    category: String,
    kind: String = "",
    name: String = "",
    color: Color = SkeinTheme.tokens.statusWorking,
    modifier: Modifier = Modifier,
    mutedColor: Color = SkeinTheme.colors.textMuted,
    strokeWidthDp: Float = SkeinTheme.tokens.glyphStroke,
) {
    val loaderKind = remember(category, kind, name) {
        classifyActivityLoaderKind(category = category, kind = kind, name = name)
    }
    val reducedMotion = rememberReducedMotion()
    val animationsActive = LocalSkeinAnimationsActive.current
    var phase by remember { mutableFloatStateOf(0f) }

    LaunchedEffect(reducedMotion, loaderKind, animationsActive) {
        if (reducedMotion) {
            phase = 0f
            return@LaunchedEffect
        }
        if (!animationsActive) {
            return@LaunchedEffect
        }
        val startMark = TimeSource.Monotonic.markNow()
        val periodSec = when (loaderKind) {
            ActivityLoaderKind.COMMAND -> 1.15
            ActivityLoaderKind.SCAN -> 1.35
            ActivityLoaderKind.EDIT -> 1.50
            ActivityLoaderKind.SUBAGENT -> 1.45
            ActivityLoaderKind.TOOL -> 1.60
        }
        while (isActive) {
            val elapsedNs = startMark.elapsedNow().inWholeNanoseconds % 3_600_000_000_000L
            val elapsedSec = elapsedNs / 1_000_000_000.0
            phase = ((elapsedSec / periodSec) * 2.0 * PI).toFloat()
            delay(SkeinMotion.ThinkingFrameIntervalMs)
        }
    }

    Canvas(
        modifier = modifier.defaultMinSize(minWidth = 16.dp, minHeight = 16.dp),
    ) {
        if (size.width <= 2f || size.height <= 2f) return@Canvas

        val w = size.width
        val h = size.height
        val minDim = min(w, h)
        val strokePx = max(1.0f, strokeWidthDp * 0.95f).dp.toPx()

        when (loaderKind) {
            ActivityLoaderKind.COMMAND -> {
                val barW = max(1.6.dp.toPx(), minDim * 0.16f)
                val xs = floatArrayOf(w * 0.22f, w * 0.50f, w * 0.78f)
                val staticRatios = floatArrayOf(0.46f, 0.78f, 0.56f)
                val maxH = h * 0.80f
                val corner = CornerRadius(barW / 2f, barW / 2f)
                for (k in 0 until 3) {
                    val ratio = if (reducedMotion) {
                        staticRatios[k]
                    } else {
                        val s = (0.5 + 0.5 * sin(phase.toDouble() + k * 1.45)).toFloat()
                        0.28f + 0.54f * s
                    }
                    val barH = (maxH * ratio).coerceAtLeast(barW)
                    val topY = (h - barH) * 0.5f
                    val tint = mixOklab(color, mutedColor, k * 0.12f).copy(alpha = 0.72f + 0.28f * ratio)
                    drawRoundRect(
                        color = tint,
                        topLeft = Offset(xs[k] - barW / 2f, topY),
                        size = Size(barW, barH),
                        cornerRadius = corner,
                    )
                }
            }

            ActivityLoaderKind.SCAN -> {
                val radius = minDim * 0.36f
                val cx = w * 0.5f
                val cy = h * 0.5f
                val topLeft = Offset(cx - radius, cy - radius)
                val arcSize = Size(radius * 2f, radius * 2f)
                drawCircle(
                    color = mutedColor.copy(alpha = 0.28f),
                    radius = radius,
                    center = Offset(cx, cy),
                    style = Stroke(width = strokePx),
                )
                val startDeg = if (reducedMotion) -60f else ((phase / (2.0 * PI)) * 360.0).toFloat()
                val sweepDeg = 115f
                drawArc(
                    color = color,
                    startAngle = startDeg,
                    sweepAngle = sweepDeg,
                    useCenter = false,
                    topLeft = topLeft,
                    size = arcSize,
                    style = Stroke(width = strokePx * 1.15f, cap = StrokeCap.Round),
                )
                val tipRad = ((startDeg + sweepDeg) * PI / 180.0)
                val tipX = cx + radius * cos(tipRad).toFloat()
                val tipY = cy + radius * sin(tipRad).toFloat()
                drawCircle(
                    color = color,
                    radius = max(1.1.dp.toPx(), strokePx * 0.85f),
                    center = Offset(tipX, tipY),
                )
            }

            ActivityLoaderKind.EDIT -> {
                val padX = w * 0.12f
                val usableW = (w - 2f * padX).coerceAtLeast(2f)
                val lineH = max(1.5.dp.toPx(), h * 0.13f)
                val ys = floatArrayOf(h * 0.24f, h * 0.50f, h * 0.76f)
                val widths = floatArrayOf(0.84f, 0.58f, 0.72f)
                val corner = CornerRadius(lineH / 2f, lineH / 2f)
                for (k in 0 until 3) {
                    val weight = if (reducedMotion) {
                        if (k == 0) 0.90f else 0.42f
                    } else {
                        (0.5 + 0.5 * sin(phase.toDouble() - k * 1.25)).toFloat()
                    }
                    val barColor = mixOklab(mutedColor, color, 0.25f + 0.75f * weight)
                        .copy(alpha = 0.45f + 0.55f * weight)
                    drawRoundRect(
                        color = barColor,
                        topLeft = Offset(padX, ys[k] - lineH / 2f),
                        size = Size(usableW * widths[k], lineH),
                        cornerRadius = corner,
                    )
                }
            }

            ActivityLoaderKind.SUBAGENT -> {
                val leftX = w * 0.22f
                val rightX = w * 0.78f
                val cy = h * 0.5f
                val nodeR = max(1.7.dp.toPx(), minDim * 0.14f)
                drawLine(
                    color = mutedColor.copy(alpha = 0.38f),
                    start = Offset(leftX, cy),
                    end = Offset(rightX, cy),
                    strokeWidth = strokePx,
                    cap = StrokeCap.Round,
                )
                val t = if (reducedMotion) 0.5f else (0.5 - 0.5 * cos(phase.toDouble())).toFloat()
                val leftPulse = 1f - t
                val rightPulse = t
                drawCircle(
                    color = mixOklab(mutedColor, color, 0.35f + 0.65f * leftPulse),
                    radius = nodeR * (0.85f + 0.25f * leftPulse),
                    center = Offset(leftX, cy),
                )
                drawCircle(
                    color = mixOklab(mutedColor, color, 0.35f + 0.65f * rightPulse),
                    radius = nodeR * (0.85f + 0.25f * rightPulse),
                    center = Offset(rightX, cy),
                )
                val pulseX = leftX + (rightX - leftX) * t
                drawCircle(
                    color = color,
                    radius = nodeR * 0.72f,
                    center = Offset(pulseX, cy),
                )
            }

            ActivityLoaderKind.TOOL -> {
                val cx = w * 0.5f
                val cy = h * 0.5f
                val orbitR = minDim * 0.33f
                drawCircle(
                    color = mutedColor.copy(alpha = 0.22f),
                    radius = orbitR,
                    center = Offset(cx, cy),
                    style = Stroke(width = strokePx * 0.85f),
                )
                drawCircle(
                    color = mutedColor.copy(alpha = 0.55f),
                    radius = max(1.2.dp.toPx(), minDim * 0.10f),
                    center = Offset(cx, cy),
                )
                val baseAngle = if (reducedMotion) -PI / 4.0 else phase.toDouble()
                val beadR = max(1.5.dp.toPx(), minDim * 0.13f)
                for (k in 0 until 2) {
                    val ang = baseAngle + k * PI
                    val bx = cx + orbitR * cos(ang).toFloat()
                    val by = cy + orbitR * sin(ang).toFloat()
                    val beadColor = if (k == 0) color else mixOklab(color, mutedColor, 0.35f)
                    drawCircle(
                        color = beadColor,
                        radius = beadR,
                        center = Offset(bx, by),
                    )
                }
            }
        }
    }
}
