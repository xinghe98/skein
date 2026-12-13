package io.github.xinghe98.skein.platform

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import kotlin.math.max

internal const val MAX_DECODE_DIMENSION_PX: Int = 2048
internal const val MAX_DECODE_BYTES: Long = 32L * 1024L * 1024L
private const val ARGB_8888_BYTES_PER_PIXEL: Long = 4L

internal fun computeBitmapInSampleSize(
    outWidth: Int,
    outHeight: Int,
    maxDimensionPx: Int = MAX_DECODE_DIMENSION_PX,
    maxBytes: Long = MAX_DECODE_BYTES,
): Int {
    if (outWidth <= 0 || outHeight <= 0 || maxDimensionPx <= 0 || maxBytes <= 0L) {
        return 1
    }
    var sampleSize = 1
    while (sampleSize < (1 shl 20)) {
        val sampledWidth = ((outWidth + sampleSize - 1) / sampleSize).coerceAtLeast(1)
        val sampledHeight = ((outHeight + sampleSize - 1) / sampleSize).coerceAtLeast(1)
        val estimatedBytes =
            sampledWidth.toLong() * sampledHeight.toLong() * ARGB_8888_BYTES_PER_PIXEL
        if (sampledWidth <= maxDimensionPx &&
            sampledHeight <= maxDimensionPx &&
            estimatedBytes <= maxBytes
        ) {
            break
        }
        sampleSize = sampleSize shl 1
    }
    return sampleSize
}

actual fun decodePngToImageBitmap(bytes: ByteArray): ImageBitmap? {
    if (bytes.isEmpty()) return null
    return try {
        val bounds = BitmapFactory.Options().apply {
            inJustDecodeBounds = true
        }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) {
            return null
        }

        val sampleSize = computeBitmapInSampleSize(
            outWidth = bounds.outWidth,
            outHeight = bounds.outHeight,
        )
        val decodeOptions = BitmapFactory.Options().apply {
            inSampleSize = sampleSize
            inPreferredConfig = Bitmap.Config.ARGB_8888
        }
        val decoded = BitmapFactory.decodeByteArray(bytes, 0, bytes.size, decodeOptions)
            ?: return null

        val longest = max(decoded.width, decoded.height)
        if (longest > MAX_DECODE_DIMENSION_PX || decoded.byteCount.toLong() > MAX_DECODE_BYTES) {
            val scaleByDim = if (longest > MAX_DECODE_DIMENSION_PX) {
                MAX_DECODE_DIMENSION_PX.toDouble() / longest.toDouble()
            } else {
                1.0
            }
            val targetW = (decoded.width * scaleByDim).toInt().coerceAtLeast(1)
            val targetH = (decoded.height * scaleByDim).toInt().coerceAtLeast(1)
            val scaled = Bitmap.createScaledBitmap(decoded, targetW, targetH, true)
            if (scaled !== decoded) {
                decoded.recycle()
            }
            scaled.asImageBitmap()
        } else {
            decoded.asImageBitmap()
        }
    } catch (_: Throwable) {
        null
    }
}
