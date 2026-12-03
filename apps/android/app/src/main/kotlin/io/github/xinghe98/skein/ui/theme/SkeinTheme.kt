package io.github.xinghe98.skein.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.state.SkeinThemeId

@Immutable
data class SkeinColors(
    val isDark: Boolean,
    val background: Color,
    val surface: Color,
    val surfaceHover: Color,
    val headerBg: Color,
    val composerBg: Color,
    val border: Color,
    val accent: Color,
    val accentText: Color,
    val text: Color,
    val textMuted: Color,
    val badgeSuccess: Color,
    val badgeWarning: Color,
    val badgeAddition: Color,
    val badgeDeletion: Color,
    val statusInfo: Color,
    val statusRelay: Color,
    val statusSteer: Color,
)

private val T3DarkColors = SkeinColors(
    isDark = true,
    background = Color(0xFF0F1115),
    surface = Color(0xFF181B22),
    surfaceHover = Color(0xFF20242E),
    headerBg = Color(0xFF12151C),
    composerBg = Color(0xFF171A23),
    border = Color(0xFF272B36),
    accent = Color(0xFF939DFF),
    accentText = Color(0xFF0B0D11),
    text = Color(0xFFE6E9EF),
    textMuted = Color(0xFF949CB0),
    badgeSuccess = Color(0xFF4ADE80),
    badgeWarning = Color(0xFFFBBF24),
    badgeAddition = Color(0xFF34D399),
    badgeDeletion = Color(0xFFF87171),
    statusInfo = Color(0xFF60A5FA),
    statusRelay = Color(0xFF22D3EE),
    statusSteer = Color(0xFFC084FC),
)

private val T3LightColors = SkeinColors(
    isDark = false,
    background = Color(0xFFF8FAFC),
    surface = Color(0xFFFFFFFF),
    surfaceHover = Color(0xFFF1F5F9),
    headerBg = Color(0xFFFFFFFF),
    composerBg = Color(0xFFFFFFFF),
    border = Color(0xFFCBD5E1),
    accent = Color(0xFF4338CA),
    accentText = Color(0xFFFFFFFF),
    text = Color(0xFF0F172A),
    textMuted = Color(0xFF475569),
    badgeSuccess = Color(0xFF166534),
    badgeWarning = Color(0xFF92400E),
    badgeAddition = Color(0xFF166534),
    badgeDeletion = Color(0xFFB91C1C),
    statusInfo = Color(0xFF1D4ED8),
    statusRelay = Color(0xFF0369A1),
    statusSteer = Color(0xFF7E22CE),
)

private val EverforestColors = SkeinColors(
    isDark = true,
    background = Color(0xFF272E33),
    surface = Color(0xFF2E383C),
    surfaceHover = Color(0xFF374145),
    headerBg = Color(0xFF232A2E),
    composerBg = Color(0xFF2E383C),
    border = Color(0xFF414B50),
    accent = Color(0xFFB8D094),
    accentText = Color(0xFF0B0D11),
    text = Color(0xFFD8CCB2),
    textMuted = Color(0xFFA5B3A9),
    badgeSuccess = Color(0xFFA7C080),
    badgeWarning = Color(0xFFDBBC7F),
    badgeAddition = Color(0xFFA7C080),
    badgeDeletion = Color(0xFFF59698),
    statusInfo = Color(0xFF7FBBB3),
    statusRelay = Color(0xFF83C092),
    statusSteer = Color(0xFFD699B6),
)

private val GruvboxColors = SkeinColors(
    isDark = true,
    background = Color(0xFF1D2021),
    surface = Color(0xFF282828),
    surfaceHover = Color(0xFF32302F),
    headerBg = Color(0xFF202223),
    composerBg = Color(0xFF282828),
    border = Color(0xFF3C3836),
    accent = Color(0xFFFABD2F),
    accentText = Color(0xFF0B0D11),
    text = Color(0xFFEBDBB2),
    textMuted = Color(0xFFB5A692),
    badgeSuccess = Color(0xFFB8BB26),
    badgeWarning = Color(0xFFFABD2F),
    badgeAddition = Color(0xFFB8BB26),
    badgeDeletion = Color(0xFFFF7466),
    statusInfo = Color(0xFF83A598),
    statusRelay = Color(0xFF83A598),
    statusSteer = Color(0xFFD3869B),
)

val LocalSkeinColors = staticCompositionLocalOf { T3DarkColors }

object SkeinTheme {
    val colors: SkeinColors
        @Composable get() = LocalSkeinColors.current
}

fun skeinColorsFor(themeId: SkeinThemeId): SkeinColors =
    when (themeId) {
        SkeinThemeId.T3_DARK -> T3DarkColors
        SkeinThemeId.T3_LIGHT -> T3LightColors
        SkeinThemeId.EVERFOREST -> EverforestColors
        SkeinThemeId.GRUVBOX -> GruvboxColors
    }

private val SkeinTypography = Typography(
    headlineSmall = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 20.sp,
        lineHeight = 26.sp,
    ),
    titleMedium = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 15.sp,
        lineHeight = 21.sp,
    ),
    titleSmall = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Medium,
        fontSize = 13.sp,
        lineHeight = 18.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Normal,
        fontSize = 14.sp,
        lineHeight = 20.sp,
    ),
    bodySmall = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 17.sp,
    ),
    labelMedium = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.Medium,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    ),
    labelSmall = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Medium,
        fontSize = 11.sp,
        lineHeight = 15.sp,
    ),
)

@Composable
fun SkeinThemeProvider(
    themeId: SkeinThemeId = SkeinThemeId.T3_DARK,
    content: @Composable () -> Unit,
) {
    val palette = skeinColorsFor(themeId)
    val colorScheme = if (palette.isDark) {
        darkColorScheme(
            primary = palette.accent,
            onPrimary = palette.accentText,
            background = palette.background,
            onBackground = palette.text,
            surface = palette.surface,
            onSurface = palette.text,
            surfaceVariant = palette.surfaceHover,
            onSurfaceVariant = palette.textMuted,
            outline = palette.border,
            error = palette.badgeDeletion,
            onError = palette.accentText,
        )
    } else {
        lightColorScheme(
            primary = palette.accent,
            onPrimary = palette.accentText,
            background = palette.background,
            onBackground = palette.text,
            surface = palette.surface,
            onSurface = palette.text,
            surfaceVariant = palette.surfaceHover,
            onSurfaceVariant = palette.textMuted,
            outline = palette.border,
            error = palette.badgeDeletion,
            onError = palette.accentText,
        )
    }

    CompositionLocalProvider(LocalSkeinColors provides palette) {
        MaterialTheme(
            colorScheme = colorScheme,
            typography = SkeinTypography,
            content = content,
        )
    }
}
