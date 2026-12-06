package io.github.xinghe98.skein.ui.theme

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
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

object SkeinMotion {
    const val FastMs: Int = io.github.xinghe98.skein.ui.theme.FastMs
    const val MicroMs: Int = io.github.xinghe98.skein.ui.theme.MicroMs
    const val ContentMs: Int = io.github.xinghe98.skein.ui.theme.ContentMs
    const val StandardMs: Int = io.github.xinghe98.skein.ui.theme.StandardMs
    const val ModalMs: Int = io.github.xinghe98.skein.ui.theme.ModalMs

    const val ThinkingWeavePeriodSec: Float = 1.65f
    const val ThinkingStaticPhase: Float = (PI / 6.0).toFloat()
    const val ThinkingFpsCap: Int = 30
    const val ThinkingFrameIntervalMs: Long = 1000L / ThinkingFpsCap

    fun effectiveDuration(ms: Int, reducedMotion: Boolean): Int =
        io.github.xinghe98.skein.ui.theme.effectiveDuration(ms, reducedMotion)
}

fun effectiveDuration(ms: Int, reducedMotion: Boolean): Int =
    if (reducedMotion || ms <= 0) 0 else ms

@Composable
fun rememberReducedMotion(): Boolean = rememberPlatformReduceMotion()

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
