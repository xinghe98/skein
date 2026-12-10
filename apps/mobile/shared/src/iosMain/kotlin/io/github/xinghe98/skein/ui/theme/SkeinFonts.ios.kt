package io.github.xinghe98.skein.ui.theme

import androidx.compose.runtime.Composable
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.platform.Font
import kotlinx.cinterop.ExperimentalForeignApi
import kotlinx.cinterop.addressOf
import kotlinx.cinterop.usePinned
import platform.Foundation.NSBundle
import platform.Foundation.NSData
import platform.Foundation.dataWithContentsOfFile
import platform.posix.memcpy

@OptIn(ExperimentalForeignApi::class)
private fun loadBundledMiSansBytes(): ByteArray? = runCatching {
    val resourceName = SkeinUiFontAssetFileName.substringBeforeLast('.')
    val resourceType = SkeinUiFontAssetFileName.substringAfterLast('.', missingDelimiterValue = "ttf")
    val path = NSBundle.mainBundle.pathForResource(resourceName, ofType = resourceType)
        ?: return@runCatching null
    val data = NSData.dataWithContentsOfFile(path) ?: return@runCatching null
    val byteCount = data.length
    if (byteCount == 0UL || byteCount > Int.MAX_VALUE.toULong()) {
        return@runCatching null
    }
    val sourcePtr = data.bytes ?: return@runCatching null
    ByteArray(byteCount.toInt()).apply {
        usePinned { pinned ->
            memcpy(pinned.addressOf(0), sourcePtr, byteCount)
        }
    }
}.getOrNull()

private val iosSkeinSansFontFamily: FontFamily by lazy {
    val bytes = loadBundledMiSansBytes() ?: return@lazy FontFamily.SansSerif
    runCatching {
        // Distinct identity per weight prevents Skia/Skiko typeface cache collisions
        // when instantiating multiple wght coordinates from the same VF byte buffer.
        FontFamily(
            Font(
                identity = "MiSans-Regular",
                data = bytes,
                weight = FontWeight.Normal,
                style = FontStyle.Normal,
                variationSettings = FontVariation.Settings(
                    FontVariation.weight(SkeinGeneratedTokens.UiFontVfWeightRegular),
                ),
            ),
            Font(
                identity = "MiSans-Medium",
                data = bytes,
                weight = FontWeight.Medium,
                style = FontStyle.Normal,
                variationSettings = FontVariation.Settings(
                    FontVariation.weight(SkeinGeneratedTokens.UiFontVfWeightMedium),
                ),
            ),
            Font(
                identity = "MiSans-SemiBold",
                data = bytes,
                weight = FontWeight.SemiBold,
                style = FontStyle.Normal,
                variationSettings = FontVariation.Settings(
                    FontVariation.weight(SkeinGeneratedTokens.UiFontVfWeightSemibold),
                ),
            ),
            Font(
                identity = "MiSans-Bold",
                data = bytes,
                weight = FontWeight.Bold,
                style = FontStyle.Normal,
                variationSettings = FontVariation.Settings(
                    FontVariation.weight(SkeinGeneratedTokens.UiFontVfWeightBold),
                ),
            ),
        )
    }.getOrElse { FontFamily.SansSerif }
}

@Composable
actual fun rememberSkeinSansFontFamily(): FontFamily = iosSkeinSansFontFamily
