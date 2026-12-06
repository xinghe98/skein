package io.github.xinghe98.skein.i18n

import androidx.compose.runtime.Composable
import androidx.compose.runtime.staticCompositionLocalOf
import io.github.xinghe98.skein.platform.platformDefaultLocale

/**
 * Active BCP-47 locale tag provided at the root of the Compose Multiplatform tree.
 * Driven reactively by user language preference (`en-US`, `zh-CN`, or `system` -> platform locale).
 */
val LocalSkeinLocale = staticCompositionLocalOf { "en-US" }

fun resolveEffectiveLocaleTag(preferenceTag: String): String {
    val normalized = preferenceTag.trim()
    val effective = if (
        normalized.isEmpty() ||
        normalized.equals("system", ignoreCase = true) ||
        normalized.equals("auto", ignoreCase = true)
    ) {
        platformDefaultLocale()
    } else {
        normalized
    }
    return if (SkeinStringCatalog.isChineseLocale(effective)) "zh-CN" else "en-US"
}

@Composable
fun skeinString(key: String, vararg args: Any): String =
    SkeinStringCatalog.resolve(LocalSkeinLocale.current, key, *args)

@Composable
fun skeinString(key: SkeinStringKey, vararg args: Any): String =
    SkeinStringCatalog.resolve(LocalSkeinLocale.current, key, *args)

fun skeinString(localeTag: String, key: String, vararg args: Any): String =
    SkeinStringCatalog.resolve(localeTag, key, *args)
