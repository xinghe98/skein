package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.State
import androidx.compose.runtime.key
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.SessionCardMascotMotion
import io.github.xinghe98.skein.protocol.SessionCardStatusDot
import io.github.xinghe98.skein.resources.Res
import io.github.xinghe98.skein.resources.mascot_sidebar_needs_input
import io.github.xinghe98.skein.resources.mascot_sidebar_typing
import io.github.xinghe98.skein.resources.mascot_sidebar_working
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import org.jetbrains.compose.resources.imageResource
import kotlin.math.PI
import kotlin.math.roundToInt
import kotlin.math.sin

const val SIDEBAR_MASCOT_FRAME_COUNT = 4
const val SIDEBAR_WORKING_FRAME_MS = 140L
const val SIDEBAR_NEEDS_INPUT_FRAME_MS = 190L
const val MASCOT_WORKING_STAGE_BOB_PERIOD_MS = 1120L

val SidebarMascotSize: Dp = 24.dp
val SidebarMascotNestedSize: Dp = 20.dp
val SidebarUnreadBadgeSize: Dp = 9.dp
val SidebarUnreadBadgeCompactSize: Dp = 8.dp

val MascotStartingStageSize: Dp = 76.dp
val MascotStartingStageCompactSize: Dp = 48.dp
val MascotStartingInlineSize: Dp = 20.dp
val MascotStartingChipSize: Dp = 18.dp
val MascotStartingButtonSize: Dp = 22.dp

data class SidebarMascotOverlayMetrics(
    val mascotSize: Dp,
    val chipSize: Dp,
    val logoSize: Dp,
    val firstLeft: Dp,
    val topOffset: Dp,
    val stride: Dp,
)

fun sidebarMascotOverlayMetrics(compact: Boolean = false): SidebarMascotOverlayMetrics =
    if (compact) {
        // 20.dp mascot + 13.dp chip at (12.dp, 7.dp) -> 8.dp overlap, 25x20 total
        SidebarMascotOverlayMetrics(
            mascotSize = SidebarMascotNestedSize,
            chipSize = 13.dp,
            logoSize = 8.5.dp,
            firstLeft = 12.dp,
            topOffset = 7.dp,
            stride = 8.dp,
        )
    } else {
        // 24.dp mascot + 15.dp chip at (15.dp, 9.dp) -> 9.dp overlap, 30x24 total
        SidebarMascotOverlayMetrics(
            mascotSize = SidebarMascotSize,
            chipSize = 15.dp,
            logoSize = 10.dp,
            firstLeft = 15.dp,
            topOffset = 9.dp,
            stride = 9.dp,
        )
    }

fun sidebarMascotCompositeWidth(
    harnessCount: Int,
    compact: Boolean = false,
    maxVisibleHarnesses: Int = 3,
): Dp {
    val m = sidebarMascotOverlayMetrics(compact)
    if (harnessCount <= 0) return m.mascotSize
    val vis = harnessCount.coerceAtMost(maxVisibleHarnesses.coerceAtLeast(1))
    return m.firstLeft + m.chipSize + m.stride * (vis - 1)
}

private const val FNV1A_OFFSET_BASIS_32: UInt = 0x811c9dc5u
private const val FNV1A_PRIME_32: UInt = 0x01000193u

/**
 * Deterministic per-session sprite phase offset (`0 until SIDEBAR_MASCOT_FRAME_COUNT`) using
 * FNV-1a 32-bit over UTF-8 bytes of [sessionId], matching desktop `sidebarMascotPhaseOffset` so
 * simultaneous active sessions animate organically out of lockstep across all clients.
 */
fun sidebarMascotPhaseOffset(sessionId: String): Int {
    if (sessionId.isBlank()) return 0
    var hash = FNV1A_OFFSET_BASIS_32
    for (b in sessionId.encodeToByteArray()) {
        hash = hash xor b.toUByte().toUInt()
        hash *= FNV1A_PRIME_32
    }
    return (hash % SIDEBAR_MASCOT_FRAME_COUNT.toUInt()).toInt()
}

/**
 * Infinite sprite transitions stay off when motion is reduced or the subtree animations
 * local is false (occluded detail, PTY, or approval peek).
 */
internal fun sidebarMascotSpriteAnimationEnabled(
    reducedMotion: Boolean,
    animationsActive: Boolean,
): Boolean = !reducedMotion && animationsActive

/**
 * Computes the active 0-based sprite frame index for [statusDot] at [elapsedMillis].
 * Locks deterministically to frame `0` when [reducedMotion] is enabled or for non-animated states.
 */
fun sidebarMascotFrameIndex(
    statusDot: SessionCardStatusDot,
    sessionId: String,
    elapsedMillis: Long,
    reducedMotion: Boolean,
): Int {
    if (reducedMotion || (statusDot != SessionCardStatusDot.WORKING && statusDot != SessionCardStatusDot.NEEDS_INPUT)) {
        return 0
    }
    val frameMs = if (statusDot == SessionCardStatusDot.WORKING) {
        SIDEBAR_WORKING_FRAME_MS
    } else {
        SIDEBAR_NEEDS_INPUT_FRAME_MS
    }
    val phase = sidebarMascotPhaseOffset(sessionId)
    val step = ((elapsedMillis.coerceAtLeast(0L) / frameMs) % SIDEBAR_MASCOT_FRAME_COUNT).toInt()
    return (step + phase) % SIDEBAR_MASCOT_FRAME_COUNT
}

/**
 * Computes the subtle vertical bounce offset in dp for [statusDot] at [elapsedMillis].
 * Returns `0f` when [reducedMotion] is enabled, for non-animated states, and for the
 * [SessionCardMascotMotion.TYPING] motion (agent replying: body stays still, only hands type).
 */
fun sidebarMascotVerticalBobDp(
    statusDot: SessionCardStatusDot,
    sessionId: String,
    elapsedMillis: Long,
    reducedMotion: Boolean,
    motion: SessionCardMascotMotion = SessionCardMascotMotion.BOUNCE,
): Float {
    if (reducedMotion) return 0f
    val sec = elapsedMillis.coerceAtLeast(0L) / 1000.0
    val phase = sidebarMascotPhaseOffset(sessionId)
    return when (statusDot) {
        SessionCardStatusDot.WORKING -> if (motion == SessionCardMascotMotion.TYPING) {
            0f
        } else {
            (0.55 * sin((sec / 0.28) * 2.0 * PI + phase * PI / 2.0)).toFloat()
        }
        SessionCardStatusDot.NEEDS_INPUT -> (0.75 * sin((sec / 0.76) * 2.0 * PI + phase * PI / 2.0)).toFloat()
        else -> 0f
    }
}

/**
 * Computes the active 0-based sprite frame index for [MascotWorkingLoadingIndicator] at
 * [elapsedMillis], matching desktop `mascotWorkingLoaderFrameAndBob`. Locks deterministically
 * to frame `0` when [reducedMotion] is enabled.
 */
fun mascotWorkingLoaderFrameIndex(
    elapsedMillis: Long,
    reducedMotion: Boolean,
): Int {
    if (reducedMotion) return 0
    return ((elapsedMillis.coerceAtLeast(0L) / SIDEBAR_WORKING_FRAME_MS) % SIDEBAR_MASCOT_FRAME_COUNT).toInt()
}

/**
 * Computes the subtle vertical bob offset in dp for [MascotWorkingLoadingIndicator] at
 * [sizeDp] and [elapsedMillis], matching desktop `mascotWorkingLoaderFrameAndBob`.
 * Hero/stage sizes (`>= 40dp`) float gently over [MASCOT_WORKING_STAGE_BOB_PERIOD_MS];
 * compact/inline sizes (`< 40dp`) use the brisk 0.28s bounce cadence.
 */
fun mascotWorkingLoaderVerticalBobDp(
    sizeDp: Float,
    elapsedMillis: Long,
    reducedMotion: Boolean,
): Float {
    if (reducedMotion) return 0f
    val sec = elapsedMillis.coerceAtLeast(0L) / 1000.0
    return if (sizeDp >= 40f) {
        val amp = (sizeDp * 0.028).coerceIn(1.2, 2.2)
        (amp * sin((sec / 1.12) * 2.0 * PI)).toFloat()
    } else {
        (0.55 * sin((sec / 0.28) * 2.0 * PI)).toFloat()
    }
}

/**
 * Reusable animated 4-frame chibi logo mascot loading indicator used exclusively across the
 * session-startup chain (stage, inline status row, worktree chip/pill, and composer submit
 * button). Honors OS Reduced Motion and [LocalSkeinAnimationsActive] by allocating zero
 * infinite transitions and freezing deterministically on frame `0` with zero bob.
 */
@Composable
fun MascotWorkingLoadingIndicator(
    size: Dp,
    contentDescription: String? = null,
    modifier: Modifier = Modifier,
) {
    val bitmap = imageResource(Res.drawable.mascot_sidebar_working)
    val reducedMotion = rememberReducedMotion()
    val animationsActive = LocalSkeinAnimationsActive.current
    val animateSprite = sidebarMascotSpriteAnimationEnabled(reducedMotion, animationsActive)
    val isStageSize = size >= 40.dp
    val cycleMs = if (isStageSize) {
        MASCOT_WORKING_STAGE_BOB_PERIOD_MS
    } else {
        SIDEBAR_WORKING_FRAME_MS * SIDEBAR_MASCOT_FRAME_COUNT
    }

    val elapsedState: State<Float>? = if (animateSprite) {
        key(cycleMs) {
            val infiniteTransition = rememberInfiniteTransition(label = "mascot-working-loader-sprite")
            infiniteTransition.animateFloat(
                initialValue = 0f,
                targetValue = cycleMs.toFloat(),
                animationSpec = infiniteRepeatable(
                    animation = tween(durationMillis = cycleMs.toInt(), easing = LinearEasing),
                    repeatMode = RepeatMode.Restart,
                ),
                label = "mascot-working-loader-elapsed-ms",
            )
        }
    } else {
        null
    }

    val canvasModifier = if (contentDescription != null) {
        modifier
            .size(size)
            .semantics { this.contentDescription = contentDescription }
    } else {
        modifier.size(size)
    }

    Canvas(modifier = canvasModifier) {
        if (bitmap.width < SIDEBAR_MASCOT_FRAME_COUNT || bitmap.height <= 0) return@Canvas
        val elapsedMillis = elapsedState?.value?.toLong() ?: 0L
        val staticFrame = !animateSprite
        val frameIdx = mascotWorkingLoaderFrameIndex(
            elapsedMillis = elapsedMillis,
            reducedMotion = staticFrame,
        )
        val bobDp = mascotWorkingLoaderVerticalBobDp(
            sizeDp = size.value,
            elapsedMillis = elapsedMillis,
            reducedMotion = staticFrame,
        )
        val frameWidth = (bitmap.width / SIDEBAR_MASCOT_FRAME_COUNT).coerceAtLeast(1)
        val clampedFrame = frameIdx.coerceIn(0, SIDEBAR_MASCOT_FRAME_COUNT - 1)
        val srcOffset = IntOffset(clampedFrame * frameWidth, 0)
        val srcSize = IntSize(frameWidth, bitmap.height)
        val scale = minOf(
            this.size.width / frameWidth.toFloat(),
            this.size.height / bitmap.height.toFloat(),
        )
        val dstW = (frameWidth * scale).roundToInt().coerceAtLeast(1)
        val dstH = (bitmap.height * scale).roundToInt().coerceAtLeast(1)
        val dstX = ((this.size.width - dstW) * 0.5f).roundToInt()
        val dyPx = bobDp.dp.toPx().roundToInt()
        val dstY = ((this.size.height - dstH) * 0.5f).roundToInt() + dyPx
        drawImage(
            image = bitmap,
            srcOffset = srcOffset,
            srcSize = srcSize,
            dstOffset = IntOffset(dstX, dstY),
            dstSize = IntSize(dstW, dstH),
            filterQuality = if (isStageSize) FilterQuality.Medium else FilterQuality.Low,
        )
    }
}

/**
 * Animated 4-frame sidebar mascot sprite indicator rendered on the left of active `WORKING` and
 * `NEEDS_INPUT` session cards. `WORKING` cards play the full-body bouncing sheet while tools run
 * ([SessionCardMascotMotion.BOUNCE]) and the typing sheet (head/body locked, only the hands cycle,
 * no bob) while the agent is replying ([SessionCardMascotMotion.TYPING]). Honors OS Reduced Motion
 * by freezing on frame `0` with zero bob and zero running animation transitions.
 */
@Composable
fun SidebarMascotIndicator(
    statusDot: SessionCardStatusDot,
    sessionId: String,
    contentDescription: String,
    modifier: Modifier = Modifier,
    size: Dp = SidebarMascotSize,
    motion: SessionCardMascotMotion = SessionCardMascotMotion.BOUNCE,
) {
    val drawableRes = when (statusDot) {
        SessionCardStatusDot.WORKING -> if (motion == SessionCardMascotMotion.TYPING) {
            Res.drawable.mascot_sidebar_typing
        } else {
            Res.drawable.mascot_sidebar_working
        }
        SessionCardStatusDot.NEEDS_INPUT -> Res.drawable.mascot_sidebar_needs_input
        else -> return
    }
    val bitmap = imageResource(drawableRes)
    val reducedMotion = rememberReducedMotion()

    val animationsActive = LocalSkeinAnimationsActive.current
    val elapsedState: State<Float>? = if (sidebarMascotSpriteAnimationEnabled(reducedMotion, animationsActive)) {
        val frameMs = if (statusDot == SessionCardStatusDot.WORKING) {
            SIDEBAR_WORKING_FRAME_MS
        } else {
            SIDEBAR_NEEDS_INPUT_FRAME_MS
        }
        val cycleMs = frameMs * SIDEBAR_MASCOT_FRAME_COUNT
        key(statusDot) {
            val infiniteTransition = rememberInfiniteTransition(label = "sidebar-mascot-sprite")
            infiniteTransition.animateFloat(
                initialValue = 0f,
                targetValue = cycleMs.toFloat(),
                animationSpec = infiniteRepeatable(
                    animation = tween(durationMillis = cycleMs.toInt(), easing = LinearEasing),
                    repeatMode = RepeatMode.Restart,
                ),
                label = "sidebar-mascot-elapsed-ms",
            )
        }
    } else {
        null
    }

    Canvas(
        modifier = modifier
            .size(size)
            .semantics { this.contentDescription = contentDescription },
    ) {
        if (bitmap.width < SIDEBAR_MASCOT_FRAME_COUNT || bitmap.height <= 0) return@Canvas
        val elapsedMillis = elapsedState?.value?.toLong() ?: 0L
        val frameIdx = sidebarMascotFrameIndex(
            statusDot = statusDot,
            sessionId = sessionId,
            elapsedMillis = elapsedMillis,
            reducedMotion = reducedMotion,
        )
        val bobDp = sidebarMascotVerticalBobDp(
            statusDot = statusDot,
            sessionId = sessionId,
            elapsedMillis = elapsedMillis,
            reducedMotion = reducedMotion,
            motion = motion,
        )
        val frameWidth = (bitmap.width / SIDEBAR_MASCOT_FRAME_COUNT).coerceAtLeast(1)
        val clampedFrame = frameIdx.coerceIn(0, SIDEBAR_MASCOT_FRAME_COUNT - 1)
        val srcOffset = IntOffset(clampedFrame * frameWidth, 0)
        val srcSize = IntSize(frameWidth, bitmap.height)
        val dstSize = IntSize(
            this.size.width.roundToInt().coerceAtLeast(1),
            this.size.height.roundToInt().coerceAtLeast(1),
        )
        val dyPx = bobDp.dp.toPx().roundToInt()
        drawImage(
            image = bitmap,
            srcOffset = srcOffset,
            srcSize = srcSize,
            dstOffset = IntOffset(0, dyPx),
            dstSize = dstSize,
            filterQuality = FilterQuality.Low,
        )
    }
}

/**
 * WeChat-style corner unread badge (`9.dp` standard / `8.dp` compact outer diameter including a
 * `1.dp` surface-matched cutout ring around the `statusFailed` core dot).
 */
@Composable
fun SidebarUnreadCornerBadge(
    ringColor: Color,
    contentDescription: String,
    compact: Boolean = false,
    modifier: Modifier = Modifier,
) {
    val tokens = SkeinTheme.tokens
    val badgeSize = if (compact) SidebarUnreadBadgeCompactSize else SidebarUnreadBadgeSize
    val effectiveRingColor = if (ringColor.alpha > 0f) ringColor else tokens.cardBg
    Box(
        modifier = modifier
            .size(badgeSize)
            .clip(CircleShape)
            .background(tokens.statusFailed)
            .border(1.dp, effectiveRingColor, CircleShape)
            .semantics { this.contentDescription = contentDescription },
    )
}

/**
 * Renders the animated sidebar mascot on the left with the session's harness icon(s) overlapped
 * cleanly on its lower-right edge inside compact cutout-ring circular chips so both remain
 * crystal clear while saving horizontal space on narrow sidebars.
 */
@Composable
fun SidebarMascotWithHarnessOverlap(
    statusDot: SessionCardStatusDot,
    sessionId: String,
    statusContentDescription: String,
    harnesses: List<String>,
    selected: Boolean,
    cutoutRingColor: Color,
    compact: Boolean = false,
    modifier: Modifier = Modifier,
    motion: SessionCardMascotMotion = SessionCardMascotMotion.BOUNCE,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val m = sidebarMascotOverlayMetrics(compact)
    val visible = harnesses.take(3)
    val totalWidth = sidebarMascotCompositeWidth(visible.size, compact = compact)
    val effectiveRingColor = if (cutoutRingColor.alpha > 0f) cutoutRingColor else tokens.cardBg

    Box(
        modifier = modifier
            .width(totalWidth)
            .height(m.mascotSize),
        contentAlignment = Alignment.TopStart,
    ) {
        SidebarMascotIndicator(
            statusDot = statusDot,
            sessionId = sessionId,
            contentDescription = statusContentDescription,
            size = m.mascotSize,
            motion = motion,
        )

        // Draw back-to-front so index 0 (the main session's harness) sits on top
        // with a surface-matched 1.dp cutout ring.
        for (index in visible.lastIndex downTo 0) {
            val h = visible[index]
            Box(
                modifier = Modifier
                    .offset(x = m.firstLeft + m.stride * index, y = m.topOffset)
                    .size(m.chipSize)
                    .clip(CircleShape)
                    .background(if (index == 0) tokens.cardBg else tokens.trayBg)
                    .border(1.dp, effectiveRingColor, CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                CompositionLocalProvider(
                    LocalContentColor provides if (index == 0 || selected) colors.text else colors.textMuted,
                ) {
                    BrandLogo(
                        brand = resolveHarnessBrand(h),
                        size = m.logoSize,
                        contentDescription = null,
                    )
                }
            }
        }
    }
}
