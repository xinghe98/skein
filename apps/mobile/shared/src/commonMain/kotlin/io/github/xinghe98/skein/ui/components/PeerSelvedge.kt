package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens

/**
 * Selvedge & Shuttle (布边与梭) — Layer 1 peer glyph/coupling mirrors and
 * Compose Multiplatform vector painters for the Shuttle Column gutter,
 * basting capsule border, stitched quote ribbon, route bridge, file glyph,
 * and assistant landing bead.
 */

enum class PeerSelvedgeMark {
    ARRIVE,
    DEPART,
    SPAN_IN,
    SPAN_OUT,
    SNAG,
}

data class PeerCoupling(
    val coupled: Boolean = false,
    val live: Boolean = false,
)

/**
 * Maps direction, peer message kind, and steered state to the canonical
 * Shuttle Column gutter glyph, mirroring Go `client.ResolvePeerSelvedgeMark`.
 */
internal fun resolvePeerSelvedgeMark(
    dir: PeerDirection,
    kind: String,
    steered: Boolean,
): PeerSelvedgeMark {
    if (kind.trim().lowercase() == ProtocolConstants.PEER_MSG_ALERT && steered) {
        return PeerSelvedgeMark.SNAG
    }
    return when (dir) {
        PeerDirection.OUTGOING -> PeerSelvedgeMark.DEPART
        PeerDirection.BROADCAST_IN -> PeerSelvedgeMark.SPAN_IN
        PeerDirection.BROADCAST_OUT -> PeerSelvedgeMark.SPAN_OUT
        PeerDirection.INCOMING -> PeerSelvedgeMark.ARRIVE
    }
}

/**
 * Couples only woke peer cards whose immediate successor is an assistant turn
 * triggered by the same non-overlap peer message; `live` mirrors `!nextDone`.
 * Mirrors Go `client.ResolvePeerCoupling`.
 */
internal fun resolvePeerCoupling(
    peerMsgId: String,
    woke: Boolean,
    nextIsAssistant: Boolean,
    nextTrigger: PeerTurnTrigger?,
    nextDone: Boolean,
): PeerCoupling {
    if (!woke || !nextIsAssistant || nextTrigger == null || nextTrigger.overlapNotice) {
        return PeerCoupling()
    }
    val cardId = peerMsgId.trim()
    val trigId = nextTrigger.messageId.trim()
    if (cardId.isNotEmpty() && trigId.isNotEmpty() && cardId != trigId) {
        return PeerCoupling()
    }
    return PeerCoupling(
        coupled = true,
        live = !nextDone,
    )
}

/**
 * Returns the number of extra relay hop beads drawn along an arriving curve
 * (0 when `hopDepth < 2`, capped at 2 for `hopDepth >= 3`).
 * Mirrors Go `client.PeerHopKnots`.
 */
internal fun peerHopKnots(hopDepth: Int): Int {
    if (hopDepth < 2) return 0
    return (hopDepth - 1).coerceAtMost(2)
}

/**
 * Resolves the semantic kind tint token shared across peer knots, pills,
 * shuttles, and coupled relay stitches.
 */
internal fun peerKindTint(
    kind: String,
    colors: SkeinColors,
    tokens: SkeinSurfaceTokens,
): Color = when (kind.trim().lowercase()) {
    ProtocolConstants.PEER_MSG_QUESTION -> tokens.statusWorking
    ProtocolConstants.PEER_MSG_ANSWER -> tokens.statusDone
    ProtocolConstants.PEER_MSG_ALERT -> tokens.statusApproval
    ProtocolConstants.PEER_MSG_HANDOFF, ProtocolConstants.PEER_MSG_SPAWN -> tokens.statusPlan
    ProtocolConstants.PEER_MSG_CLAIM -> colors.textMuted
    else -> tokens.statusPlan
}

/**
 * Extracts a validated `HH:MM` clock string from an RFC3339 / ISO timestamp,
 * returning an empty string when absent or malformed.
 */
internal fun formatPeerClockTime(createdAt: String): String {
    val trimmed = createdAt.trim()
    if (trimmed.isEmpty()) return ""
    val sepIdx = trimmed.indexOf('T').takeIf { it >= 0 } ?: trimmed.indexOf(' ')
    val candidate = when {
        sepIdx >= 0 && trimmed.length >= sepIdx + 6 -> trimmed.substring(sepIdx + 1, sepIdx + 6)
        sepIdx < 0 && trimmed.length >= 5 -> trimmed.substring(0, 5)
        else -> ""
    }
    if (candidate.length == 5 &&
        candidate[0].isDigit() &&
        candidate[1].isDigit() &&
        candidate[2] == ':' &&
        candidate[3].isDigit() &&
        candidate[4].isDigit()
    ) {
        val hh = candidate.substring(0, 2).toIntOrNull() ?: return ""
        val mm = candidate.substring(3, 5).toIntOrNull() ?: return ""
        if (hh in 0..23 && mm in 0..59) {
            return candidate
        }
    }
    return ""
}

data class PeerSelvedgeSpec(
    val mark: PeerSelvedgeMark,
    val knot: Color,
    val ring: Color,
    val thread: Color,
    val live: Color,
    val snag: Color,
    val expanded: Boolean,
    val coupled: Boolean,
    val relayLive: Boolean,
    val hopKnots: Int,
    val strokeDp: Float,
    val direction: PeerDirection = PeerDirection.INCOMING,
    val isOutgoing: Boolean = false,
    val isBroadcast: Boolean = false,
    val headerCenterY: Dp = 16.dp,
    val headerBottomY: Dp = 32.dp,
)

private const val SELVEDGE_DASH_BUCKETS: Int = 32

private class SelvedgeDashCache {
    private var dashOn = Float.NaN
    private var dashOff = Float.NaN
    private val effects = arrayOfNulls<PathEffect>(SELVEDGE_DASH_BUCKETS)

    fun effect(on: Float, off: Float, phaseFraction: Float): PathEffect {
        if (dashOn != on || dashOff != off) {
            dashOn = on
            dashOff = off
            effects.fill(null)
        }
        val wrapped = ((phaseFraction % 1f) + 1f) % 1f
        val bucket = (wrapped * SELVEDGE_DASH_BUCKETS).toInt().coerceIn(0, SELVEDGE_DASH_BUCKETS - 1)
        effects[bucket]?.let { return it }
        val cycle = on + off
        val created = PathEffect.dashPathEffect(
            intervals = floatArrayOf(on, off),
            phase = -(bucket.toFloat() / SELVEDGE_DASH_BUCKETS) * cycle,
        )
        effects[bucket] = created
        return created
    }
}

private val relayDashCache = SelvedgeDashCache()
private val warpDashCache = SelvedgeDashCache()

private class SelvedgeBrushSlot(
    var key: Int = 0,
    var brush: Brush? = null,
)

private val selvedgeBrushSlots = Array(8) { SelvedgeBrushSlot() }
private var selvedgeBrushCursor: Int = 0
private var cachedSelvedgeStrokeWidth = Float.NaN
private var cachedSelvedgeStroke: Stroke? = null

private fun cachedSelvedgeBrush(startColor: Color, endColor: Color, startY: Float, endY: Float): Brush {
    val key = startColor.hashCode() * 31 + endColor.hashCode() * 17 + startY.toBits() + endY.toBits() * 3
    for (slot in selvedgeBrushSlots) {
        val brush = slot.brush
        if (slot.key == key && brush != null) return brush
    }
    val created = Brush.verticalGradient(
        colors = listOf(startColor, endColor),
        startY = startY,
        endY = endY,
    )
    val slot = selvedgeBrushSlots[selvedgeBrushCursor]
    selvedgeBrushCursor = (selvedgeBrushCursor + 1) % selvedgeBrushSlots.size
    slot.key = key
    slot.brush = created
    return created
}

private fun cachedSelvedgeStroke(width: Float): Stroke {
    val existing = cachedSelvedgeStroke
    if (existing != null && cachedSelvedgeStrokeWidth == width) return existing
    cachedSelvedgeStrokeWidth = width
    return Stroke(width = width, cap = StrokeCap.Round).also { cachedSelvedgeStroke = it }
}

/**
 * Paints the 28.dp Shuttle Column gutter behind a [PeerCard] outer column.
 * Reads [relayPhase], [haloAlpha], and [settleSweep] strictly during draw so live relay
 * or single-shot settle motion never triggers recomposition.
 */
internal fun DrawScope.drawPeerSelvedge(
    spec: PeerSelvedgeSpec,
    relayPhase: Float,
    haloAlpha: Float,
    settleSweep: Float = 0f,
    scratchPath: Path? = null,
) {
    val edge = 28.dp.toPx()
    if (size.width < edge - 1.dp.toPx() || size.height < 8.dp.toPx()) return

    val cx = 11.dp.toPx()
    val bottom = size.height
    val headerBottom = spec.headerBottomY.toPx().coerceIn(0f, bottom)
    val cy = spec.headerCenterY.toPx().coerceIn(0f, headerBottom)
    val kr = 3.dp.toPx()
    val rr = 3.5.dp.toPx()
    val ringStroke = 1.4.dp.toPx()
    val lo = 5.dp.toPx()
    val sw = spec.strokeDp.dp.toPx()
    val outgoing = spec.isOutgoing || isPeerDirectionOutgoing(spec.direction)
    val broadcast = spec.isBroadcast || isPeerDirectionBroadcast(spec.direction)

    // 0. Breathing halo behind the knot only while the coupled assistant turn is live.
    if (spec.relayLive && haloAlpha > 0f) {
        drawCircle(
            color = spec.knot.copy(alpha = haloAlpha.coerceIn(0f, 1f)),
            radius = kr + 2.dp.toPx(),
            center = Offset(cx, cy),
        )
    }

    // 1. Lane below the knot: running stitch when coupled, or solid thread + 6dp tie-off when expanded.
    val markHalf = when {
        spec.mark == PeerSelvedgeMark.DEPART ||
            spec.mark == PeerSelvedgeMark.SPAN_OUT ||
            (spec.mark == PeerSelvedgeMark.SNAG && outgoing) -> rr
        else -> kr
    }
    val belowTop = cy + markHalf + 1.dp.toPx()
    when {
        spec.coupled -> {
            if (bottom > belowTop) {
                val dashOn = 3.dp.toPx()
                val dashOff = 3.5.dp.toPx()
                drawLine(
                    color = spec.live,
                    start = Offset(cx, belowTop),
                    end = Offset(cx, bottom),
                    strokeWidth = sw,
                    cap = StrokeCap.Round,
                    pathEffect = relayDashCache.effect(dashOn, dashOff, relayPhase),
                )
            }
        }
        spec.expanded -> {
            val tieY = (bottom - 5.dp.toPx()).coerceAtLeast(belowTop)
            if (tieY > belowTop) {
                drawLine(
                    color = spec.thread,
                    start = Offset(cx, belowTop),
                    end = Offset(cx, tieY),
                    strokeWidth = sw,
                    cap = StrokeCap.Round,
                )
            }
            val tickHalf = 3.dp.toPx()
            drawLine(
                color = spec.thread,
                start = Offset(cx - tickHalf, tieY),
                end = Offset(cx + tickHalf, tieY),
                strokeWidth = sw,
                cap = StrokeCap.Round,
            )
        }
    }

    // 2. Horizontal weft tying the mark to the card's left edge.
    val weftStart = cx + markHalf + 0.5.dp.toPx()
    drawLine(
        color = spec.thread,
        start = Offset(weftStart, cy),
        end = Offset(edge, cy),
        strokeWidth = 1.dp.toPx(),
        cap = StrokeCap.Round,
    )
    drawPeerWeftArrows(
        cy = cy,
        edge = edge,
        color = spec.thread,
        outgoing = outgoing,
        broadcast = broadcast,
        scratchPath = scratchPath,
    )
    if (settleSweep in 0.001f..0.999f) {
        val fade = (1f - settleSweep).coerceIn(0f, 1f)
        val glideEnd = weftStart + (edge - weftStart) * settleSweep
        drawLine(
            color = spec.live.copy(alpha = (spec.live.alpha * fade * 0.72f).coerceIn(0f, 1f)),
            start = Offset(weftStart, cy),
            end = Offset(glideEnd.coerceAtLeast(weftStart), cy),
            strokeWidth = 1.25.dp.toPx(),
            cap = StrokeCap.Round,
        )
        drawCircle(
            color = spec.knot.copy(alpha = (fade * 0.45f).coerceIn(0f, 1f)),
            radius = kr + fade * 2.dp.toPx(),
            center = Offset(cx, cy),
            style = Stroke(width = 1.dp.toPx()),
        )
    }

    // 2b. Broadcast warp dashed stitch inside the header band only, split around
    // the centre knot/ring so hollow rings remain crisp.
    if ((broadcast || spec.mark == PeerSelvedgeMark.SPAN_IN || spec.mark == PeerSelvedgeMark.SPAN_OUT) &&
        headerBottom > 0.5.dp.toPx()
    ) {
        val gap = markHalf + 1.5.dp.toPx()
        val warpOn = 2.5.dp.toPx()
        val warpOff = 3.dp.toPx()
        val warpEffect = warpDashCache.effect(warpOn, warpOff, 0f)
        val topEnd = cy - gap
        if (topEnd > 0.5.dp.toPx()) {
            drawLine(
                color = spec.thread,
                start = Offset(cx, 0.5.dp.toPx()),
                end = Offset(cx, topEnd),
                strokeWidth = sw,
                cap = StrokeCap.Round,
                pathEffect = warpEffect,
            )
        }
        val botStart = cy + gap
        val botEnd = headerBottom - 0.5.dp.toPx()
        if (botEnd > botStart) {
            drawLine(
                color = spec.thread,
                start = Offset(cx, botStart),
                end = Offset(cx, botEnd),
                strokeWidth = sw,
                cap = StrokeCap.Round,
                pathEffect = warpEffect,
            )
        }
    }

    // 3. Directional selvedge mark (painted last so knots and rings sit cleanly on top).
    when (spec.mark) {
        PeerSelvedgeMark.ARRIVE -> {
            val startY = 0.5.dp.toPx()
            val arrivePath = (scratchPath ?: Path()).apply {
                reset()
                moveTo(cx - lo, startY)
                quadraticTo(cx - lo, cy, cx - kr, cy)
            }
            drawPath(
                path = arrivePath,
                brush = cachedSelvedgeBrush(
                    startColor = spec.thread.copy(alpha = 0f),
                    endColor = spec.thread,
                    startY = 0f,
                    endY = cy.coerceAtLeast(1f),
                ),
                style = cachedSelvedgeStroke(sw),
            )
            // Relay hop beads along the arriving curve (u = 0.38f, 0.66f; d = 2.6.dp; knot @0.75).
            val hopCount = spec.hopKnots.coerceIn(0, 2)
            if (hopCount > 0) {
                val us = floatArrayOf(0.38f, 0.66f)
                val beadRadius = 1.3.dp.toPx()
                val beadColor = spec.knot.copy(alpha = 0.75f)
                for (i in 0 until hopCount) {
                    val u = us[i]
                    val omt = 1f - u
                    val bx = omt * omt * (cx - lo) + 2f * omt * u * (cx - lo) + u * u * (cx - kr)
                    val by = omt * omt * startY + 2f * omt * u * cy + u * u * cy
                    drawCircle(
                        color = beadColor,
                        radius = beadRadius,
                        center = Offset(bx, by),
                    )
                }
            }
            drawCircle(
                color = spec.knot,
                radius = kr,
                center = Offset(cx, cy),
            )
        }

        PeerSelvedgeMark.DEPART -> {
            val departEndY = (headerBottom - 0.5.dp.toPx()).coerceAtMost(bottom).coerceAtLeast(cy + 1f)
            val departPath = (scratchPath ?: Path()).apply {
                reset()
                moveTo(cx - rr, cy)
                quadraticTo(cx - lo, cy, cx - lo, departEndY)
            }
            drawPath(
                path = departPath,
                brush = cachedSelvedgeBrush(
                    startColor = spec.thread,
                    endColor = spec.thread.copy(alpha = 0f),
                    startY = cy,
                    endY = departEndY,
                ),
                style = cachedSelvedgeStroke(sw),
            )
            drawCircle(
                color = spec.ring,
                radius = rr - ringStroke * 0.5f,
                center = Offset(cx, cy),
                style = Stroke(width = ringStroke),
            )
        }

        PeerSelvedgeMark.SPAN_IN, PeerSelvedgeMark.SPAN_OUT -> {
            if (spec.mark == PeerSelvedgeMark.SPAN_IN) {
                drawCircle(
                    color = spec.knot,
                    radius = kr,
                    center = Offset(cx, cy),
                )
            } else {
                drawCircle(
                    color = spec.ring,
                    radius = rr - ringStroke * 0.5f,
                    center = Offset(cx, cy),
                    style = Stroke(width = ringStroke),
                )
            }
        }

        PeerSelvedgeMark.SNAG -> {
            val armX = 5.dp.toPx()
            val armY = 6.dp.toPx()
            val snagStroke = sw * 1.15f
            drawLine(
                color = spec.snag,
                start = Offset(cx - armX, cy - armY),
                end = Offset(cx + armX, cy + armY),
                strokeWidth = snagStroke,
                cap = StrokeCap.Round,
            )
            drawLine(
                color = spec.snag,
                start = Offset(cx + armX, cy - armY),
                end = Offset(cx - armX, cy + armY),
                strokeWidth = snagStroke,
                cap = StrokeCap.Round,
            )
            drawCircle(
                color = spec.snag,
                radius = 2.2.dp.toPx(),
                center = Offset(cx, cy),
            )
        }
    }
}

/**
 * Draws the dashed basting-stitch rounded-rectangle outline (`RadiusLG=8`,
 * inset `0.5dp`, `[3.5, 3]dp` dash, `1.dp` width) around a compact outgoing peer card.
 */
internal fun Modifier.peerCardBastingBorder(color: Color): Modifier = this.drawWithContent {
    drawContent()
    val inset = 0.5.dp.toPx()
    val w = (size.width - 2f * inset).coerceAtLeast(0f)
    val h = (size.height - 2f * inset).coerceAtLeast(0f)
    if (w <= 0f || h <= 0f) return@drawWithContent
    val corner = RadiusLG.toPx().coerceAtMost(minOf(w, h) * 0.5f)
    drawRoundRect(
        color = color,
        topLeft = Offset(inset, inset),
        size = Size(w, h),
        cornerRadius = CornerRadius(corner, corner),
        style = Stroke(
            width = 1.dp.toPx(),
            cap = StrokeCap.Round,
            pathEffect = PathEffect.dashPathEffect(
                intervals = floatArrayOf(3.5.dp.toPx(), 3.dp.toPx()),
                phase = 0f,
            ),
        ),
    )
}

private fun DrawScope.drawPeerWeftArrows(
    cy: Float,
    edge: Float,
    color: Color,
    outgoing: Boolean,
    broadcast: Boolean,
    scratchPath: Path? = null,
) {
    if (edge < 8.dp.toPx()) return
    val arrowLen = 2.5.dp.toPx()
    val arrowHalf = 2.5.dp.toPx()
    val stroke = 1.dp.toPx()
    val tips = when {
        !outgoing && broadcast -> floatArrayOf(edge - 0.5.dp.toPx(), edge - 3.7.dp.toPx())
        !outgoing -> floatArrayOf(edge - 0.5.dp.toPx())
        broadcast -> floatArrayOf(edge - 6.4.dp.toPx(), edge - 3.2.dp.toPx())
        else -> floatArrayOf(edge - 3.2.dp.toPx())
    }
    val arrowPath = scratchPath ?: Path()
    tips.forEach { tip ->
        arrowPath.reset()
        if (!outgoing) {
            arrowPath.moveTo(tip - arrowLen, cy - arrowHalf)
            arrowPath.lineTo(tip, cy)
            arrowPath.lineTo(tip - arrowLen, cy + arrowHalf)
        } else {
            arrowPath.moveTo(tip + arrowLen, cy - arrowHalf)
            arrowPath.lineTo(tip, cy)
            arrowPath.lineTo(tip + arrowLen, cy + arrowHalf)
        }
        drawPath(
            path = arrowPath,
            color = color,
            style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }
}

/**
 * Draws the left inner dashed running stitch (`[2.5, 2.5]dp`, `1.4.dp` width)
 * on the compact peer reply quote ribbon.
 */
internal fun Modifier.peerQuoteStitchBorder(color: Color): Modifier = this.drawBehind {
    val padY = 3.dp.toPx()
    if (size.height <= padY * 2f) return@drawBehind
    val x = 4.5.dp.toPx()
    drawLine(
        color = color,
        start = Offset(x, padY),
        end = Offset(x, size.height - padY),
        strokeWidth = 1.4.dp.toPx(),
        cap = StrokeCap.Round,
        pathEffect = PathEffect.dashPathEffect(
            intervals = floatArrayOf(2.5.dp.toPx(), 2.5.dp.toPx()),
            phase = 0f,
        ),
    )
}

/**
 * 40×14.dp decorative route bridge painted between sender and recipient in the
 * expanded dispatch docket: muted line, lens-shaped kind shuttle, and either a
 * directional chevron or a 3-ray broadcast fan. Hidden from accessibility tree.
 * [shuttleProgress] drives a single-shot 340ms taut weft throw (`0f -> 1f`) when opened.
 */
@Composable
internal fun PeerRouteBridge(
    lineColor: Color,
    shuttleColor: Color,
    broadcast: Boolean,
    modifier: Modifier = Modifier,
    shuttleProgress: Float = 1f,
) {
    val lensPath = remember { Path() }
    val chevPath = remember { Path() }
    Canvas(
        modifier = modifier
            .size(width = 40.dp, height = 14.dp)
            .clearAndSetSemantics {},
    ) {
        if (size.width <= 4f || size.height <= 4f) return@Canvas
        val p = shuttleProgress.coerceIn(0f, 1f)
        val strokePx = 1.dp.toPx()
        val y = size.height * 0.5f
        val startX = 1.dp.toPx()
        val endX = size.width - 1.dp.toPx()
        val fanOriginX = endX - 8.dp.toPx()
        val lineEndX = if (broadcast) fanOriginX else endX - 3.5.dp.toPx()
        val currentLineEndX = startX + (lineEndX.coerceAtLeast(startX) - startX) * p

        if (currentLineEndX > startX) {
            drawLine(
                color = lineColor,
                start = Offset(startX, y),
                end = Offset(currentLineEndX, y),
                strokeWidth = strokePx,
                cap = StrokeCap.Round,
            )
        }

        val restCx = size.width * 0.45f
        val halfW = 6.dp.toPx()
        val halfH = 3.5.dp.toPx()
        val startCx = (startX + halfW).coerceAtMost(restCx)
        val cx = startCx + (restCx - startCx) * p
        lensPath.reset()
        lensPath.moveTo(cx - halfW, y)
        lensPath.quadraticTo(cx, y - halfH, cx + halfW, y)
        lensPath.quadraticTo(cx, y + halfH, cx - halfW, y)
        lensPath.close()
        drawPath(
            path = lensPath,
            color = shuttleColor.copy(alpha = shuttleColor.alpha * (0.35f + 0.65f * p)),
        )

        val endAlpha = ((p - 0.50f) / 0.50f).coerceIn(0f, 1f)
        if (endAlpha > 0.01f) {
            val endTint = lineColor.copy(alpha = lineColor.alpha * endAlpha)
            if (broadcast) {
                val fanSpread = 4.5.dp.toPx()
                drawLine(endTint, Offset(fanOriginX, y), Offset(endX, y - fanSpread), strokePx, StrokeCap.Round)
                drawLine(endTint, Offset(fanOriginX, y), Offset(endX, y), strokePx, StrokeCap.Round)
                drawLine(endTint, Offset(fanOriginX, y), Offset(endX, y + fanSpread), strokePx, StrokeCap.Round)
            } else {
                chevPath.reset()
                chevPath.moveTo(endX - 4.5.dp.toPx(), y - 3.dp.toPx())
                chevPath.lineTo(endX - 0.5.dp.toPx(), y)
                chevPath.lineTo(endX - 4.5.dp.toPx(), y + 3.dp.toPx())
                drawPath(
                    path = chevPath,
                    color = endTint,
                    style = Stroke(width = strokePx, cap = StrokeCap.Round, join = StrokeJoin.Round),
                )
            }
        }
    }
}

/**
 * 9×11.dp folded-corner file glyph painted inside expanded peer artifact chips.
 * Hidden from accessibility tree.
 */
@Composable
internal fun PeerFileGlyph(
    color: Color,
    modifier: Modifier = Modifier,
) {
    val outlinePath = remember { Path() }
    val creasePath = remember { Path() }
    Canvas(
        modifier = modifier
            .size(width = 9.dp, height = 11.dp)
            .clearAndSetSemantics {},
    ) {
        if (size.width <= 2f || size.height <= 2f) return@Canvas
        val strokePx = 1.dp.toPx()
        val pad = strokePx * 0.5f
        val left = pad
        val top = pad
        val right = size.width - pad
        val bottom = size.height - pad
        val fold = 3.dp.toPx().coerceAtMost((right - left) * 0.45f)

        outlinePath.reset()
        outlinePath.moveTo(left, top)
        outlinePath.lineTo(right - fold, top)
        outlinePath.lineTo(right, top + fold)
        outlinePath.lineTo(right, bottom)
        outlinePath.lineTo(left, bottom)
        outlinePath.close()
        drawPath(
            path = outlinePath,
            color = color,
            style = Stroke(width = strokePx, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
        creasePath.reset()
        creasePath.moveTo(right - fold, top)
        creasePath.lineTo(right - fold, top + fold)
        creasePath.lineTo(right, top + fold)
        drawPath(
            path = creasePath,
            color = color,
            style = Stroke(width = strokePx, cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }
}

/**
 * Paints the 2.6.dp landing bead centered at `(11.dp, 1.3.dp)` on the assistant
 * turn eyebrow row when coupled to a peer wake card directly above.
 */
internal fun DrawScope.drawPeerLandingBead(color: Color) {
    if (size.width < 14.dp.toPx() || size.height < 4.dp.toPx()) return
    drawCircle(
        color = color,
        radius = 1.3.dp.toPx(),
        center = Offset(11.dp.toPx(), 1.3.dp.toPx()),
    )
}
