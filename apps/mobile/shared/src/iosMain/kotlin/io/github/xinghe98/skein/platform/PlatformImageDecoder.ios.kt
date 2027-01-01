package io.github.xinghe98.skein.platform

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.toComposeImageBitmap
import kotlinx.cinterop.ExperimentalForeignApi
import kotlinx.cinterop.addressOf
import kotlinx.cinterop.ptr
import kotlinx.cinterop.reinterpret
import kotlinx.cinterop.usePinned
import org.jetbrains.skia.Image
import platform.CoreFoundation.CFDataRef
import platform.CoreFoundation.CFDictionaryCreateMutable
import platform.CoreFoundation.CFMutableDictionaryRef
import platform.CoreFoundation.CFDictionarySetValue
import platform.CoreFoundation.CFRelease
import platform.CoreFoundation.CFTypeRef
import platform.CoreFoundation.kCFAllocatorDefault
import platform.CoreFoundation.kCFBooleanTrue
import platform.CoreFoundation.kCFTypeDictionaryKeyCallBacks
import platform.CoreFoundation.kCFTypeDictionaryValueCallBacks
import platform.CoreGraphics.CGImageRef
import platform.CoreGraphics.CGImageRelease
import platform.Foundation.CFBridgingRetain
import platform.Foundation.NSData
import platform.Foundation.NSNumber
import platform.Foundation.dataWithBytes
import platform.ImageIO.CGImageSourceCreateThumbnailAtIndex
import platform.ImageIO.CGImageSourceCreateWithData
import platform.ImageIO.CGImageSourceRef
import platform.ImageIO.kCGImageSourceCreateThumbnailFromImageAlways
import platform.ImageIO.kCGImageSourceCreateThumbnailWithTransform
import platform.ImageIO.kCGImageSourceShouldCacheImmediately
import platform.ImageIO.kCGImageSourceThumbnailMaxPixelSize
import platform.UIKit.UIImage
import platform.UIKit.UIImagePNGRepresentation
import platform.posix.memcpy

internal const val MAX_DECODE_DIMENSION_PX: Int = 2048
internal const val MAX_DECODE_BYTES: Long = 32L * 1024L * 1024L

actual fun decodePngToImageBitmap(bytes: ByteArray): ImageBitmap? =
    decodeImageBitmapDownsampled(bytes, MAX_DECODE_DIMENSION_PX)

@OptIn(ExperimentalForeignApi::class)
actual fun decodeImageBitmapDownsampled(bytes: ByteArray, maxDimensionPx: Int): ImageBitmap? {
    if (bytes.isEmpty()) return null
    val effectiveMaxDim = if (maxDimensionPx <= 0) {
        MAX_DECODE_DIMENSION_PX
    } else {
        maxDimensionPx.coerceIn(1, MAX_DECODE_DIMENSION_PX)
    }
    return try {
        val nsData = bytes.usePinned { pinned ->
            NSData.dataWithBytes(bytes = pinned.addressOf(0), length = bytes.size.toULong())
        }
        decodeThumbnailPng(nsData, effectiveMaxDim)
    } catch (_: Throwable) {
        null
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun decodeThumbnailPng(nsData: NSData, maxDimensionPx: Int): ImageBitmap? {
    val cfDataRaw = CFBridgingRetain(nsData) ?: return null
    val cfData: CFDataRef = cfDataRaw.reinterpret()
    var imageSource: CGImageSourceRef? = null
    var options: CFMutableDictionaryRef? = null
    var cfMaxPixel: CFTypeRef? = null
    var thumbnail: CGImageRef? = null
    var encoded: Image? = null
    return try {
        imageSource = CGImageSourceCreateWithData(cfData, null) ?: return null
        options = CFDictionaryCreateMutable(
            kCFAllocatorDefault,
            4L,
            kCFTypeDictionaryKeyCallBacks.ptr,
            kCFTypeDictionaryValueCallBacks.ptr,
        ) ?: return null
        cfMaxPixel = CFBridgingRetain(NSNumber(int = maxDimensionPx))
        CFDictionarySetValue(options, kCGImageSourceCreateThumbnailFromImageAlways, kCFBooleanTrue)
        CFDictionarySetValue(options, kCGImageSourceCreateThumbnailWithTransform, kCFBooleanTrue)
        CFDictionarySetValue(options, kCGImageSourceShouldCacheImmediately, kCFBooleanTrue)
        if (cfMaxPixel != null) {
            CFDictionarySetValue(options, kCGImageSourceThumbnailMaxPixelSize, cfMaxPixel)
        }
        thumbnail = CGImageSourceCreateThumbnailAtIndex(imageSource, 0UL, options) ?: return null
        val uiImage = UIImage.imageWithCGImage(thumbnail)
        val pngData = UIImagePNGRepresentation(uiImage) ?: return null
        if (pngData.length == 0UL) return null
        val pngBytes = pngData.toPinnedByteArray()
        if (pngBytes.isEmpty()) return null
        val image = Image.makeFromEncoded(pngBytes)
        encoded = image
        val width = image.width
        val height = image.height
        if (width <= 0 || height <= 0 || width > maxDimensionPx || height > maxDimensionPx) {
            return null
        }
        image.toComposeImageBitmap()
    } catch (_: Throwable) {
        null
    } finally {
        runCatching { encoded?.close() }
        if (thumbnail != null) CGImageRelease(thumbnail)
        if (cfMaxPixel != null) CFRelease(cfMaxPixel)
        if (options != null) CFRelease(options)
        if (imageSource != null) CFRelease(imageSource)
        CFRelease(cfData)
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun NSData.toPinnedByteArray(): ByteArray {
    val size = length.toInt()
    if (size <= 0) return ByteArray(0)
    val out = ByteArray(size)
    val src = bytes ?: return ByteArray(0)
    out.usePinned { pinned ->
        memcpy(pinned.addressOf(0), src, length)
    }
    return out
}
