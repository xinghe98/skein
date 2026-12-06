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
data class SkeinSurfaceTokens(
    val insetFrameBg: Color,
    val cardBg: Color,
    val trayBg: Color,
    val popoverBg: Color,
    val menuSelectedBg: Color,
    val sliderTrackBg: Color,
    val hairlineBorder: Color,
    val activeBorder: Color,
    val dropScrim: Color,
    val backdropScrim: Color,
    val mutedFileText: Color,
    val statusWorking: Color,
    val statusNeedsInput: Color,
    val statusApproval: Color,
    val statusPlan: Color,
    val statusDone: Color,
    val statusFailed: Color,
    val statusMuted: Color,
    val effortLow: Color,
    val effortMedium: Color,
    val effortHigh: Color,
    val effortMax: Color,
    val glyphStroke: Float,
    val primaryBtnBg: Color,
    val primaryBtnHoverBg: Color,
    val primaryBtnActiveBg: Color,
    val primaryBtnText: Color,
    val secondaryBtnBg: Color,
    val secondaryBtnHover: Color,
    val secondaryBtnActive: Color,
    val sidebarHoverBg: Color,
    val sidebarSelectedBg: Color,
    val insetSidebarHoverBg: Color,
    val insetSidebarSelectedBg: Color,
    val identityPalette: List<Color>,
)

@Immutable
data class SkeinColors(
    val isDark: Boolean,
    val background: Color,
    val surface: Color,
    val surfaceHover: Color,
    val surfaceInset: Color,
    val headerBg: Color,
    val composerBg: Color,
    val borderSubtle: Color,
    val borderControl: Color,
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
    val tokens: SkeinSurfaceTokens = deriveSurfaceTokens(
        isDark = isDark,
        background = background,
        surface = surface,
        surfaceHover = surfaceHover,
        surfaceInset = surfaceInset,
        headerBg = headerBg,
        composerBg = composerBg,
        borderSubtle = borderSubtle,
        accent = accent,
        text = text,
        badgeSuccess = badgeSuccess,
        badgeWarning = badgeWarning,
        badgeDeletion = badgeDeletion,
        statusInfo = statusInfo,
    ),
) {
    /** Alias for subtle decorative borders on cards and dividers. */
    val border: Color get() = borderSubtle
}

private fun deriveSurfaceTokens(
    isDark: Boolean,
    background: Color,
    surface: Color,
    surfaceHover: Color,
    surfaceInset: Color,
    headerBg: Color,
    composerBg: Color,
    borderSubtle: Color,
    accent: Color,
    text: Color,
    badgeSuccess: Color,
    badgeWarning: Color,
    badgeDeletion: Color,
    statusInfo: Color,
    insetFrameBg: Color? = null,
    cardBg: Color? = null,
    trayBg: Color? = null,
    popoverBg: Color? = null,
    menuSelectedBg: Color? = null,
    sliderTrackBg: Color? = null,
    hairlineBorder: Color? = null,
    activeBorder: Color? = null,
    dropScrim: Color? = null,
    backdropScrim: Color? = null,
    mutedFileText: Color? = null,
    statusWorking: Color? = null,
    statusNeedsInput: Color? = null,
    statusApproval: Color? = null,
    statusPlan: Color? = null,
    statusDone: Color? = null,
    statusFailed: Color? = null,
    statusMuted: Color? = null,
    effortLow: Color? = null,
    effortMedium: Color? = null,
    effortHigh: Color? = null,
    effortMax: Color? = null,
): SkeinSurfaceTokens {
    val lightInk = SkeinGeneratedTokens.T3Light.text
    val darkInk = SkeinGeneratedTokens.T3Dark.accentText
    val resolvedInsetFrame = (insetFrameBg ?: surfaceInset).copy(alpha = 1f)
    val resolvedCard = (cardBg ?: surface).copy(alpha = 1f)
    val resolvedTray = (trayBg ?: surfaceHover).copy(alpha = 1f)
    val resolvedPopover = (
        popoverBg ?: if (isDark) {
            mixOklab(surface, surfaceHover, 0.45f)
        } else {
            surface
        }
        ).copy(alpha = 1f)
    val resolvedMenuSelected = menuSelectedBg ?: if (isDark) {
        text.copy(alpha = 0.09f)
    } else {
        lightInk.copy(alpha = 0.07f)
    }
    val resolvedSliderTrack = (
        sliderTrackBg ?: if (isDark) {
            mixOklab(background, darkInk, 0.25f)
        } else {
            mixOklab(surface, borderSubtle, 0.35f)
        }
        ).copy(alpha = 1f)
    val resolvedHairline = hairlineBorder ?: borderSubtle
    val resolvedActiveBorder = activeBorder ?: accent
    val resolvedDropScrim = dropScrim ?: if (isDark) {
        darkInk.copy(alpha = 0.42f)
    } else {
        lightInk.copy(alpha = 0.24f)
    }
    val resolvedBackdropScrim = backdropScrim ?: if (isDark) {
        darkInk.copy(alpha = 0.56f)
    } else {
        lightInk.copy(alpha = 0.44f)
    }

    val allSurfaces = listOf(
        background,
        surface,
        surfaceHover,
        surfaceInset,
        resolvedInsetFrame,
        resolvedCard,
        resolvedTray,
        resolvedPopover,
        headerBg,
        composerBg,
    )

    val resolvedMutedFileText = if (mutedFileText != null) {
        ensureContrastOnSurfaces(mutedFileText, allSurfaces, isDark, WcagAaMinContrast, checkPill = false)
    } else {
        deriveOpticalTextMutedForSurfaces(text, allSurfaces, isDark)
    }

    val resolvedStatusMuted = if (statusMuted != null) {
        ensureContrastOnSurfaces(statusMuted, allSurfaces, isDark, WcagAaMinContrast, checkPill = false)
    } else {
        deriveOpticalTextMutedForSurfaces(text, allSurfaces, isDark)
    }

    val resolvedStatusWorking = ensureContrastOnSurfaces(
        statusWorking ?: statusInfo,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )
    val resolvedStatusNeedsInput = ensureContrastOnSurfaces(
        statusNeedsInput ?: badgeWarning,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )
    val resolvedStatusApproval = ensureContrastOnSurfaces(
        statusApproval ?: badgeWarning,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )
    val resolvedStatusPlan = ensureContrastOnSurfaces(
        statusPlan ?: accent,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )
    val resolvedStatusDone = ensureContrastOnSurfaces(
        statusDone ?: badgeSuccess,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )
    val resolvedStatusFailed = ensureContrastOnSurfaces(
        statusFailed ?: badgeDeletion,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )

    val effortSurfaces = listOf(resolvedPopover, resolvedSliderTrack)
    val defaultEffortPalette = if (isDark) SkeinGeneratedTokens.T3Dark else SkeinGeneratedTokens.T3Light
    val resolvedEffortLow = ensureContrastOnSurfaces(
        effortLow ?: defaultEffortPalette.effortLow,
        effortSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = false,
    )
    val resolvedEffortMedium = ensureContrastOnSurfaces(
        effortMedium ?: defaultEffortPalette.effortMedium,
        effortSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = false,
    )
    val resolvedEffortHigh = ensureContrastOnSurfaces(
        effortHigh ?: defaultEffortPalette.effortHigh,
        effortSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = false,
    )
    val resolvedEffortMax = ensureContrastOnSurfaces(
        effortMax ?: defaultEffortPalette.effortMax,
        effortSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = false,
    )

    val (sidebarHoverBg, sidebarSelectedBg) = deriveSidebarRowState(surfaceInset, text)
    val (insetSidebarHoverBg, insetSidebarSelectedBg) = deriveSidebarRowState(resolvedCard, text)
    val identityPalette = deriveIdentityPalette(
        dark = isDark,
        surfaces = listOf(surfaceInset.copy(alpha = 1f), resolvedCard),
    )

    val primaryBtnBg = if (isDark) SkeinGeneratedTokens.PrimaryBtnDarkBg else SkeinGeneratedTokens.PrimaryBtnLightBg
    val primaryBtnHoverBg = if (isDark) SkeinGeneratedTokens.PrimaryBtnDarkHoverBg else SkeinGeneratedTokens.PrimaryBtnLightHoverBg
    val primaryBtnActiveBg = if (isDark) SkeinGeneratedTokens.PrimaryBtnDarkActiveBg else SkeinGeneratedTokens.PrimaryBtnLightActiveBg
    val primaryBtnText = if (isDark) SkeinGeneratedTokens.PrimaryBtnDarkText else SkeinGeneratedTokens.PrimaryBtnLightText
    val secondaryBtnTint = if (isDark) SkeinGeneratedTokens.SecondaryBtnDarkTint else SkeinGeneratedTokens.SecondaryBtnLightTint
    val secondaryBtnBg = secondaryBtnTint.copy(
        alpha = if (isDark) SkeinGeneratedTokens.SecondaryBtnDarkAlpha else SkeinGeneratedTokens.SecondaryBtnLightAlpha,
    )
    val secondaryBtnHover = secondaryBtnTint.copy(
        alpha = if (isDark) SkeinGeneratedTokens.SecondaryBtnDarkHoverAlpha else SkeinGeneratedTokens.SecondaryBtnLightHoverAlpha,
    )
    val secondaryBtnActive = secondaryBtnTint.copy(
        alpha = if (isDark) SkeinGeneratedTokens.SecondaryBtnDarkActiveAlpha else SkeinGeneratedTokens.SecondaryBtnLightActiveAlpha,
    )

    return SkeinSurfaceTokens(
        insetFrameBg = resolvedInsetFrame,
        cardBg = resolvedCard,
        trayBg = resolvedTray,
        popoverBg = resolvedPopover,
        menuSelectedBg = resolvedMenuSelected,
        sliderTrackBg = resolvedSliderTrack,
        hairlineBorder = resolvedHairline,
        activeBorder = resolvedActiveBorder,
        dropScrim = resolvedDropScrim,
        backdropScrim = resolvedBackdropScrim,
        mutedFileText = resolvedMutedFileText,
        statusWorking = resolvedStatusWorking,
        statusNeedsInput = resolvedStatusNeedsInput,
        statusApproval = resolvedStatusApproval,
        statusPlan = resolvedStatusPlan,
        statusDone = resolvedStatusDone,
        statusFailed = resolvedStatusFailed,
        statusMuted = resolvedStatusMuted,
        effortLow = resolvedEffortLow,
        effortMedium = resolvedEffortMedium,
        effortHigh = resolvedEffortHigh,
        effortMax = resolvedEffortMax,
        glyphStroke = glyphStrokeWeight(isDark),
        primaryBtnBg = primaryBtnBg,
        primaryBtnHoverBg = primaryBtnHoverBg,
        primaryBtnActiveBg = primaryBtnActiveBg,
        primaryBtnText = primaryBtnText,
        secondaryBtnBg = secondaryBtnBg,
        secondaryBtnHover = secondaryBtnHover,
        secondaryBtnActive = secondaryBtnActive,
        sidebarHoverBg = sidebarHoverBg,
        sidebarSelectedBg = sidebarSelectedBg,
        insetSidebarHoverBg = insetSidebarHoverBg,
        insetSidebarSelectedBg = insetSidebarSelectedBg,
        identityPalette = identityPalette,
    )
}

/**
 * Builds a complete [SkeinColors] instance directly from a single-source generated
 * [GeneratedThemePalette] in `SkeinTokensGen.kt` with zero duplicated hex literals.
 */
private fun buildSkeinColors(
    gen: GeneratedThemePalette,
    menuSelectedAlpha: Float,
    dropScrimAlpha: Float = if (gen.isDark) 0.42f else 0.24f,
    backdropScrimAlpha: Float = if (gen.isDark) 0.56f else 0.44f,
): SkeinColors {
    val scrimBase = if (gen.isDark) SkeinGeneratedTokens.T3Dark.accentText else SkeinGeneratedTokens.T3Light.text
    return SkeinColors(
        isDark = gen.isDark,
        background = gen.background,
        surface = gen.surface,
        surfaceHover = gen.surfaceHover,
        surfaceInset = gen.surfaceInset,
        headerBg = gen.headerBg,
        composerBg = gen.composerBg,
        borderSubtle = gen.borderSubtle,
        borderControl = gen.borderControl,
        accent = gen.accent,
        accentText = gen.accentText,
        text = gen.text,
        textMuted = gen.textMuted,
        badgeSuccess = gen.badgeSuccess,
        badgeWarning = gen.badgeWarning,
        badgeAddition = gen.badgeAddition,
        badgeDeletion = gen.badgeDeletion,
        statusInfo = gen.statusInfo,
        statusRelay = gen.statusRelay,
        statusSteer = gen.statusSteer,
        tokens = deriveSurfaceTokens(
            isDark = gen.isDark,
            background = gen.background,
            surface = gen.surface,
            surfaceHover = gen.surfaceHover,
            surfaceInset = gen.surfaceInset,
            headerBg = gen.headerBg,
            composerBg = gen.composerBg,
            borderSubtle = gen.borderSubtle,
            accent = gen.accent,
            text = gen.text,
            badgeSuccess = gen.badgeSuccess,
            badgeWarning = gen.badgeWarning,
            badgeDeletion = gen.badgeDeletion,
            statusInfo = gen.statusInfo,
            insetFrameBg = gen.insetFrameBg,
            cardBg = gen.surface,
            trayBg = gen.surfaceHover,
            popoverBg = gen.popoverBg,
            menuSelectedBg = gen.text.copy(alpha = menuSelectedAlpha),
            sliderTrackBg = gen.sliderTrackBg,
            hairlineBorder = gen.borderSubtle,
            activeBorder = gen.accent,
            dropScrim = scrimBase.copy(alpha = dropScrimAlpha),
            backdropScrim = scrimBase.copy(alpha = backdropScrimAlpha),
            statusWorking = gen.statusInfo,
            statusNeedsInput = gen.badgeWarning,
            statusApproval = gen.badgeWarning,
            statusPlan = gen.accent,
            statusDone = gen.badgeSuccess,
            statusFailed = gen.badgeDeletion,
            effortLow = gen.effortLow,
            effortMedium = gen.effortMedium,
            effortHigh = gen.effortHigh,
            effortMax = gen.effortMax,
        ),
    )
}

private val T3DarkColors = buildSkeinColors(SkeinGeneratedTokens.T3Dark, menuSelectedAlpha = 0.10f)
private val EverforestColors = buildSkeinColors(SkeinGeneratedTokens.Everforest, menuSelectedAlpha = 0.08f)
private val GruvboxColors = buildSkeinColors(SkeinGeneratedTokens.Gruvbox, menuSelectedAlpha = 0.10f)
private val T3LightColors = buildSkeinColors(SkeinGeneratedTokens.T3Light, menuSelectedAlpha = 0.07f)
private val ZeronDarkColors = buildSkeinColors(
    SkeinGeneratedTokens.ZeronDark,
    menuSelectedAlpha = 0.09f,
    dropScrimAlpha = 0.44f,
    backdropScrimAlpha = 0.58f,
)
private val ZeronLightColors = buildSkeinColors(
    SkeinGeneratedTokens.ZeronLight,
    menuSelectedAlpha = 0.06f,
)

object SkeinTypographyTokens {
    val monoSmall = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Medium,
        fontSize = 11.sp,
        lineHeight = 15.sp,
    )
    val monoMedium = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 17.sp,
    )
    val monoLarge = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.SemiBold,
        fontSize = 15.sp,
        lineHeight = 20.sp,
    )
}

val LocalSkeinColors = staticCompositionLocalOf { T3DarkColors }

object SkeinTheme {
    val colors: SkeinColors
        @Composable get() = LocalSkeinColors.current

    val tokens: SkeinSurfaceTokens
        @Composable get() = LocalSkeinColors.current.tokens
}

fun skeinColorsFor(themeId: SkeinThemeId): SkeinColors =
    when (themeId) {
        SkeinThemeId.T3_DARK -> T3DarkColors
        SkeinThemeId.EVERFOREST -> EverforestColors
        SkeinThemeId.GRUVBOX -> GruvboxColors
        SkeinThemeId.T3_LIGHT -> T3LightColors
        SkeinThemeId.ZERON_DARK -> ZeronDarkColors
        SkeinThemeId.ZERON_LIGHT -> ZeronLightColors
    }

private val SkeinTypography = Typography(
    headlineSmall = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 20.sp,
        lineHeight = 26.sp,
    ),
    titleLarge = TextStyle(
        fontFamily = FontFamily.SansSerif,
        fontWeight = FontWeight.SemiBold,
        fontSize = 18.sp,
        lineHeight = 24.sp,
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
            outline = palette.borderControl,
            outlineVariant = palette.borderSubtle,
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
            outline = palette.borderControl,
            outlineVariant = palette.borderSubtle,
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
