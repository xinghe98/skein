package io.github.xinghe98.skein.ui.theme

import androidx.compose.runtime.Composable
import androidx.compose.ui.text.font.FontFamily

/**
 * Leaf filename of the canonical single-source UI variable font asset declared in
 * [SkeinGeneratedTokens.UiFontAsset] (e.g. `"GeistVF.ttf"`).
 */
internal val SkeinUiFontAssetFileName: String =
    SkeinGeneratedTokens.UiFontAsset.substringAfterLast('/')

/**
 * Returns the bundled Geist variable [FontFamily] calibrated to the 4 design-token
 * standard CSS `wght` coordinates (`Regular=400`, `Medium=500`, `SemiBold=600`, `Bold=700`),
 * with CJK falling back cleanly to the platform native CJK font and full fallback to
 * [FontFamily.SansSerif] in headless previews/tests or when the bundled asset is unavailable.
 */
@Composable
expect fun rememberSkeinSansFontFamily(): FontFamily
