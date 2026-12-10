package io.github.xinghe98.skein.ui.theme

import android.content.res.AssetManager
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import java.util.WeakHashMap

private val androidFontCacheLock = Any()
private val androidFontFamilyCache = WeakHashMap<AssetManager, FontFamily>()

private fun loadSkeinSansFontFamily(assets: AssetManager): FontFamily {
    synchronized(androidFontCacheLock) {
        androidFontFamilyCache[assets]?.let { return it }
    }
    val loaded = runCatching {
        // Verify the bundled asset is readable before registering blocking Font entries so
        // @Preview and headless unit test environments gracefully fall back to SansSerif.
        assets.open(SkeinUiFontAssetFileName).use { stream ->
            val header = ByteArray(4)
            if (stream.read(header) != header.size) {
                return@runCatching FontFamily.SansSerif
            }
        }
        FontFamily(
            Font(
                path = SkeinUiFontAssetFileName,
                assetManager = assets,
                weight = FontWeight.Normal,
                style = FontStyle.Normal,
                variationSettings = FontVariation.Settings(
                    FontVariation.weight(SkeinGeneratedTokens.UiFontVfWeightRegular),
                ),
            ),
            Font(
                path = SkeinUiFontAssetFileName,
                assetManager = assets,
                weight = FontWeight.Medium,
                style = FontStyle.Normal,
                variationSettings = FontVariation.Settings(
                    FontVariation.weight(SkeinGeneratedTokens.UiFontVfWeightMedium),
                ),
            ),
            Font(
                path = SkeinUiFontAssetFileName,
                assetManager = assets,
                weight = FontWeight.SemiBold,
                style = FontStyle.Normal,
                variationSettings = FontVariation.Settings(
                    FontVariation.weight(SkeinGeneratedTokens.UiFontVfWeightSemibold),
                ),
            ),
            Font(
                path = SkeinUiFontAssetFileName,
                assetManager = assets,
                weight = FontWeight.Bold,
                style = FontStyle.Normal,
                variationSettings = FontVariation.Settings(
                    FontVariation.weight(SkeinGeneratedTokens.UiFontVfWeightBold),
                ),
            ),
        )
    }.getOrElse { FontFamily.SansSerif }

    synchronized(androidFontCacheLock) {
        androidFontFamilyCache[assets] = loaded
    }
    return loaded
}

@Composable
actual fun rememberSkeinSansFontFamily(): FontFamily {
    val context = LocalContext.current
    val assets = (context.applicationContext ?: context).assets
    return remember(assets) {
        if (assets == null) {
            FontFamily.SansSerif
        } else {
            loadSkeinSansFontFamily(assets)
        }
    }
}
