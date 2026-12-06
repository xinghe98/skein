package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.platform.QrMatrix
import io.github.xinghe98.skein.platform.encodeQrMatrix as platformEncodeQrMatrix
import io.github.xinghe98.skein.ui.theme.QrBackground
import io.github.xinghe98.skein.ui.theme.QrForeground
import io.github.xinghe98.skein.ui.theme.QrQuietZoneModules
import io.github.xinghe98.skein.ui.theme.RadiusXL
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import kotlin.math.ceil
import kotlin.math.floor

internal fun encodeQrMatrix(payload: String): QrMatrix? {
    val trimmed = payload.trim()
    if (trimmed.isEmpty()) return null
    return platformEncodeQrMatrix(trimmed, quietZone = 0)
}

/**
 * Offline ISO/IEC 18004 QR code renderer powered by ZXing.
 *
 * Uses [QrForeground] (#111318) on [QrBackground] (#FFFFFF) for >= 15:1 optical contrast
 * across dark and light themes, with an explicit [QrQuietZoneModules] (4-module) quiet zone.
 */
@Composable
fun SkeinQrCodeBox(
    payload: String,
    modifier: Modifier = Modifier,
) {
    val tokens = SkeinTheme.tokens
    val matrix = remember(payload) { encodeQrMatrix(payload) }

    Surface(
        modifier = modifier.aspectRatio(1f),
        shape = RoundedCornerShape(RadiusXL),
        color = QrBackground,
        border = BorderStroke(1.dp, tokens.hairlineBorder),
    ) {
        Canvas(modifier = Modifier.fillMaxSize()) {
            drawRect(color = QrBackground, topLeft = Offset.Zero, size = size)
            if (matrix == null || matrix.width <= 0 || matrix.height <= 0) return@Canvas

            val totalCols = matrix.width + QrQuietZoneModules * 2
            val totalRows = matrix.height + QrQuietZoneModules * 2
            val maxModules = maxOf(totalCols, totalRows).toFloat()
            if (maxModules <= 0f) return@Canvas

            val sidePx = minOf(size.width, size.height)
            val modulePx = sidePx / maxModules
            val offsetX = (size.width - totalCols * modulePx) / 2f
            val offsetY = (size.height - totalRows * modulePx) / 2f

            for (y in 0 until matrix.height) {
                val top = floor(offsetY + (y + QrQuietZoneModules) * modulePx)
                val bottom = ceil(offsetY + (y + QrQuietZoneModules + 1) * modulePx)
                val rectH = (bottom - top).coerceAtLeast(1f)
                for (x in 0 until matrix.width) {
                    if (matrix.get(x, y)) {
                        val left = floor(offsetX + (x + QrQuietZoneModules) * modulePx)
                        val right = ceil(offsetX + (x + QrQuietZoneModules + 1) * modulePx)
                        val rectW = (right - left).coerceAtLeast(1f)
                        drawRect(
                            color = QrForeground,
                            topLeft = Offset(left, top),
                            size = Size(rectW, rectH),
                        )
                    }
                }
            }
        }
    }
}
