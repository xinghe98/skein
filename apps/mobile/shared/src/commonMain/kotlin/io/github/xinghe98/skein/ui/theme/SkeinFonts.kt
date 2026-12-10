package io.github.xinghe98.skein.ui.theme

import androidx.compose.runtime.Composable
import androidx.compose.ui.text.font.FontFamily

/**
 * Leaf filename of the canonical single-source UI variable font asset declared in
 * [SkeinGeneratedTokens.UiFontAsset] (e.g. `"MiSansVF.ttf"`).
 */
internal val SkeinUiFontAssetFileName: String =
    SkeinGeneratedTokens.UiFontAsset.substringAfterLast('/')

/**
 * Returns the bundled MiSans variable [FontFamily] calibrated to the 4 design-token
 * `wght` coordinates (`Regular=330`, `Medium=380`, `SemiBold=520`, `Bold=630`),
 * falling back cleanly to [FontFamily.SansSerif] in headless previews/tests or when
 * the bundled font asset is unavailable.
 */
@Composable
expect fun rememberSkeinSansFontFamily(): FontFamily
