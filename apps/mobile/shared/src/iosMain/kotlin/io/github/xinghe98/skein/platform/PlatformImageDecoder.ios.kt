package io.github.xinghe98.skein.platform

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.toComposeImageBitmap
import org.jetbrains.skia.Image
import org.jetbrains.skia.Rect
import org.jetbrains.skia.Surface
import kotlin.math.sqrt

internal const val MAX_DECODE_DIMENSION_PX: Int = 2048
internal const val MAX_DECODE_BYTES: Long = 32L * 1024L * 1024L
private const val RGBA_BYTES_PER_PIXEL: Long = 4L

actual fun decodePngToImageBitmap(bytes: ByteArray): ImageBitmap? =
    decodeImageBitmapDownsampled(bytes, MAX_DECODE_DIMENSION_PX)

actual fun decodeImageBitmapDownsampled(bytes: ByteArray, maxDimensionPx: Int): ImageBitmap? {
    if (bytes.isEmpty()) return null
    val effectiveMaxDim = if (maxDimensionPx <= 0) {
        MAX_DECODE_DIMENSION_PX
    } else {
        maxDimensionPx.coerceIn(1, MAX_DECODE_DIMENSION_PX)
    }
    var img: Image? = null
    var surface: Surface? = null
    var snapshot: Image? = null
    return try {
        val decoded = Image.makeFromEncoded(bytes)
        img = decoded
        val w = decoded.width
        val h = decoded.height
        if (w <= 0 || h <= 0) {
            return null
        }
        val estimatedBytes = w.toLong() * h.toLong() * RGBA_BYTES_PER_PIXEL
        if (w > effectiveMaxDim || h > effectiveMaxDim || estimatedBytes > MAX_DECODE_BYTES) {
            val scaleDim = minOf(
                if (w > effectiveMaxDim) effectiveMaxDim.toDouble() / w.toDouble() else 1.0,
                if (h > effectiveMaxDim) effectiveMaxDim.toDouble() / h.toDouble() else 1.0,
            )
            val scaledBytes = (w * scaleDim) * (h * scaleDim) * RGBA_BYTES_PER_PIXEL.toDouble()
            val scaleBytes = if (scaledBytes > MAX_DECODE_BYTES.toDouble()) {
                sqrt(MAX_DECODE_BYTES.toDouble() / scaledBytes)
            } else {
                1.0
            }
            val scale = (scaleDim * scaleBytes).coerceAtMost(1.0)
            val targetW = (w * scale).toInt().coerceIn(1, effectiveMaxDim)
            val targetH = (h * scale).toInt().coerceIn(1, effectiveMaxDim)

            val raster = Surface.makeRasterN32Premul(targetW, targetH)
            surface = raster
            raster.canvas.drawImageRect(
                decoded,
                Rect.makeWH(targetW.toFloat(), targetH.toFloat()),
            )
            val snap = raster.makeImageSnapshot()
            snapshot = snap
            snap.toComposeImageBitmap()
        } else {
            decoded.toComposeImageBitmap()
        }
    } catch (_: Throwable) {
        null
    } finally {
        runCatching { snapshot?.close() }
        runCatching { surface?.close() }
        runCatching { img?.close() }
    }
}
