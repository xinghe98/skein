package io.github.xinghe98.skein.ui.theme

import androidx.compose.animation.animateColorAsState
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.TextUnit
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
    val statusBackground: Color,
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
    val colleague1: Color,
    val colleague2: Color,
    val colleague3: Color,
    val colleague4: Color,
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
    /** Tonal pressed / checked state: surfaceHover stepped toward text (desktop UI.SurfacePressed parity). */
    val surfacePressed: Color,
    val identityPalette: List<Color>,
)

fun SkeinSurfaceTokens.colleagueTone(toneIndex: Int): Color {
    val color = when (((toneIndex % 4) + 4) % 4) {
        0 -> colleague1
        1 -> colleague2
        2 -> colleague3
        else -> colleague4
    }
    return if (color.alpha > 0f) color else statusPlan
}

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

    /** Monochrome primary action background (Zeron zinc ink in light themes, near-white in dark themes; see design/tokens.json). */
    val primaryActionBg: Color get() = tokens.primaryBtnBg

    /** Primary action foreground ink (pure white in light themes, near-black in dark themes; see design/tokens.json). */
    val primaryActionText: Color get() = tokens.primaryBtnText

    /** Active control tint: crisp near-black in light themes, theme accent in dark themes. */
    val activeControlTint: Color get() = if (isDark) accent else tokens.primaryBtnBg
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
    statusBackground: Color? = null,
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
    colleague1: Color? = null,
    colleague2: Color? = null,
    colleague3: Color? = null,
    colleague4: Color? = null,
): SkeinSurfaceTokens {
    // Neutral inks share the desktop sources (buttons.light_primary_bg / dark_primary_text).
    val lightInk = SkeinGeneratedTokens.PrimaryBtnLightBg
    val darkInk = SkeinGeneratedTokens.PrimaryBtnDarkText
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
    // Fallback mirrors desktop finalizeThemeSpec: a wash of the theme's own ink.
    val resolvedMenuSelected = menuSelectedBg ?: text.copy(alpha = if (isDark) 0.10f else 0.07f)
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
    val resolvedStatusBackground = ensureContrastOnSurfaces(
        statusBackground ?: mixOklab(resolvedStatusMuted, resolvedStatusWorking, 0.45f),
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
    val defaultEffortPalette = if (isDark) SkeinGeneratedTokens.SkeinDark else SkeinGeneratedTokens.SkeinLight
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

    val resolvedColleague1 = ensureContrastOnSurfaces(
        colleague1 ?: defaultEffortPalette.colleague1,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )
    val resolvedColleague2 = ensureContrastOnSurfaces(
        colleague2 ?: defaultEffortPalette.colleague2,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )
    val resolvedColleague3 = ensureContrastOnSurfaces(
        colleague3 ?: defaultEffortPalette.colleague3,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
    )
    val resolvedColleague4 = ensureContrastOnSurfaces(
        colleague4 ?: defaultEffortPalette.colleague4,
        allSurfaces,
        isDark,
        WcagAaMinContrast,
        checkPill = true,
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
        statusBackground = resolvedStatusBackground,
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
        colleague1 = resolvedColleague1,
        colleague2 = resolvedColleague2,
        colleague3 = resolvedColleague3,
        colleague4 = resolvedColleague4,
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
        surfacePressed = mixOklab(
            surfaceHover.copy(alpha = 1f),
            text.copy(alpha = 1f),
            SkeinGeneratedTokens.SurfacePressedInkMix,
        ),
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
    val scrimBase = if (gen.isDark) SkeinGeneratedTokens.PrimaryBtnDarkText else SkeinGeneratedTokens.PrimaryBtnLightBg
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
            statusBackground = gen.statusBackground,
            statusNeedsInput = gen.badgeWarning,
            statusApproval = gen.badgeWarning,
            statusPlan = gen.accent,
            statusDone = gen.badgeSuccess,
            statusFailed = gen.badgeDeletion,
            effortLow = gen.effortLow,
            effortMedium = gen.effortMedium,
            effortHigh = gen.effortHigh,
            effortMax = gen.effortMax,
            colleague1 = gen.colleague1,
            colleague2 = gen.colleague2,
            colleague3 = gen.colleague3,
            colleague4 = gen.colleague4,
        ),
    )
}

private val SkeinDarkColors = buildSkeinColors(SkeinGeneratedTokens.SkeinDark, menuSelectedAlpha = 0.10f)
private val EverforestColors = buildSkeinColors(SkeinGeneratedTokens.Everforest, menuSelectedAlpha = 0.08f)
private val GruvboxColors = buildSkeinColors(SkeinGeneratedTokens.Gruvbox, menuSelectedAlpha = 0.10f)
private val SkeinLightColors = buildSkeinColors(SkeinGeneratedTokens.SkeinLight, menuSelectedAlpha = 0.07f)
private val DuskDarkColors = buildSkeinColors(
    SkeinGeneratedTokens.DuskDark,
    menuSelectedAlpha = 0.09f,
    dropScrimAlpha = 0.44f,
    backdropScrimAlpha = 0.58f,
)
private val DuskLightColors = buildSkeinColors(
    SkeinGeneratedTokens.DuskLight,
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

/**
 * Atelier Editorial session typography ramp for chat transcripts, Markdown, composer,
 * activity drawers, and turn metadata. Keeps [FontFamily.Default] as the pure non-composable
 * baseline for headless tests/callers, while Markdown and chat prose bind [SkeinTheme.chatFontFamily]
 * (bundled Geist variable font with native OS CJK fallback) at composition time.
 */
object SkeinChatTypography {
    val fontFamily: FontFamily = FontFamily.Default

    val body = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 16.sp,
        lineHeight = 25.sp,
        letterSpacing = 0.sp,
    )
    val heading1 = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 22.sp,
        lineHeight = 28.sp,
        letterSpacing = (-0.3).sp,
    )
    val heading2 = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 19.sp,
        lineHeight = 25.sp,
        letterSpacing = (-0.2).sp,
    )
    val heading3 = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 17.sp,
        lineHeight = 23.sp,
        letterSpacing = (-0.1).sp,
    )
    val heading4 = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 16.sp,
        lineHeight = 22.sp,
        letterSpacing = 0.sp,
    )
    val heading5 = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 15.sp,
        lineHeight = 21.sp,
        letterSpacing = 0.sp,
    )
    val heading6 = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 14.sp,
        lineHeight = 20.sp,
        letterSpacing = 0.sp,
    )
    val calloutTitle = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 16.sp,
        lineHeight = 22.sp,
        letterSpacing = 0.sp,
    )
    val inlineCodeSize: TextUnit = 14.sp

    fun headingInlineCodeSize(level: Int): TextUnit = when (level) {
        1 -> 18.5.sp
        2 -> 16.sp
        3 -> 14.5.sp
        else -> 14.sp
    }

    val codeBlock = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Normal,
        fontSize = 13.5.sp,
        lineHeight = 20.sp,
    )
    val codeBlockHeader = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Medium,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    )
    val tableCell = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 14.5.sp,
        lineHeight = 21.sp,
        letterSpacing = 0.sp,
        fontFeatureSettings = "tnum",
    )
    val tableHeader = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 14.5.sp,
        lineHeight = 21.sp,
        letterSpacing = 0.sp,
        fontFeatureSettings = "tnum",
    )
    val tableInlineCodeSize: TextUnit = 13.5.sp

    val composerInput = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 16.sp,
        lineHeight = 22.sp,
        letterSpacing = 0.sp,
    )

    val thoughtBody = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 14.sp,
        lineHeight = 21.sp,
        letterSpacing = 0.sp,
    )
    val thoughtHeadingLarge = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 15.sp,
        lineHeight = 21.sp,
        letterSpacing = 0.sp,
    )
    val thoughtHeadingSmall = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 14.sp,
        lineHeight = 20.sp,
        letterSpacing = 0.sp,
    )
    val thoughtCalloutTitle = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 14.sp,
        lineHeight = 20.sp,
        letterSpacing = 0.sp,
    )
    val thoughtInlineCodeSize: TextUnit = 12.5.sp
    val thoughtCodeBlock = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 18.sp,
    )
    val thoughtTableCell = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 13.5.sp,
        lineHeight = 20.sp,
        letterSpacing = 0.sp,
    )
    val thoughtTableHeader = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 13.5.sp,
        lineHeight = 20.sp,
        letterSpacing = 0.sp,
    )
    val thoughtTableInlineCodeSize: TextUnit = 12.sp

    val author = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 13.5.sp,
        lineHeight = 18.sp,
        letterSpacing = 0.sp,
    )
    val activitySummaryTitle = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Medium,
        fontSize = 15.sp,
        lineHeight = 20.sp,
        letterSpacing = 0.sp,
    )
    val activityRowTitle = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Medium,
        fontSize = 14.sp,
        lineHeight = 20.sp,
        letterSpacing = 0.sp,
    )
    val activityCommandTitle = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Medium,
        fontSize = 13.5.sp,
        lineHeight = 19.sp,
    )
    val activitySubtitle = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 13.sp,
        lineHeight = 18.sp,
        letterSpacing = 0.sp,
    )
    val activityDetailMono = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Normal,
        fontSize = 12.5.sp,
        lineHeight = 18.sp,
    )
    val meta = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 16.sp,
        letterSpacing = 0.sp,
    )
    val metaMono = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Normal,
        fontSize = 12.sp,
        lineHeight = 16.sp,
    )

    // Compact editorial typography for PeerCard dispatch slips.
    val peerBody = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 12.5.sp,
        lineHeight = 17.5.sp,
        letterSpacing = 0.sp,
    )
    val peerHeadingLarge = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 13.5.sp,
        lineHeight = 19.sp,
        letterSpacing = 0.sp,
    )
    val peerHeadingSmall = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 12.5.sp,
        lineHeight = 18.sp,
        letterSpacing = 0.sp,
    )
    val peerQuote = TextStyle(
        fontFamily = fontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 11.sp,
        lineHeight = 15.sp,
        letterSpacing = 0.sp,
    )
    val peerMeta = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Medium,
        fontSize = 10.sp,
        lineHeight = 13.sp,
    )
    val peerTag = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.SemiBold,
        fontSize = 10.5.sp,
        lineHeight = 14.sp,
    )
    val peerInlineCodeSize: TextUnit = 11.5.sp
}

/**
 * Pure Atelier Editorial Markdown color tokens derived strictly from [SkeinColors]
 * without raw color literals, calibrated for WCAG 2.1 AA (>= 4.5:1) legibility across
 * all 6 built-in themes (1:1 parity with desktop `syncChatMarkdownTheme`).
 */
@Immutable
data class SkeinMarkdownPalette(
    val inlineCodeFg: Color,
    val inlineCodeBg: Color,
    val linkFg: Color,
    val linkPressedFg: Color,
    val codeBlockBg: Color,
    val codeBlockBorder: Color,
    val codeBlockHeaderDivider: Color,
    val quoteBg: Color,
    val quoteBar: Color,
    val quoteText: Color,
    val rule: Color,
    val syntaxText: Color,
    val syntaxKeyword: Color,
    val syntaxString: Color,
    val syntaxFunction: Color,
    val syntaxType: Color,
    val syntaxNumber: Color,
    val syntaxComment: Color,
    val syntaxDeleted: Color,
)

fun markdownPaletteFor(colors: SkeinColors): SkeinMarkdownPalette {
    val codeBlockBg = colors.surfaceInset
    val codeBlockBorder = colors.tokens.hairlineBorder.copy(alpha = if (colors.isDark) 0.55f else 0.75f)
    val codeBlockHeaderDivider = colors.tokens.hairlineBorder.copy(alpha = if (colors.isDark) 0.40f else 0.55f)

    val inlineCodeBg = colors.accent.copy(alpha = if (colors.isDark) 0.11f else 0.08f)
    val inlineCodeSurfaces = listOf(
        colors.background,
        blendOver(inlineCodeBg, colors.background),
    )
    val inlineCodeFg = ensureContrastOnSurfaces(
        fg = mixOklab(colors.text, colors.accent, if (colors.isDark) 0.38f else 0.42f),
        surfaces = inlineCodeSurfaces,
        dark = colors.isDark,
        minRatio = WcagAaMinContrast,
        checkPill = false,
    )

    val codeLinkRestBg = colors.accent.copy(alpha = if (colors.isDark) 0.14f else 0.08f)
    val linkFg = ensureContrastOnSurfaces(
        fg = colors.accent,
        surfaces = listOf(
            colors.background,
            colors.surface,
            blendOver(codeLinkRestBg, colors.background),
        ),
        dark = colors.isDark,
        minRatio = WcagAaMinContrast,
        checkPill = false,
    )
    val linkPressedBg = colors.accent.copy(alpha = if (colors.isDark) 0.22f else 0.14f)
    val codeLinkPressedBg = colors.accent.copy(alpha = if (colors.isDark) 0.24f else 0.16f)
    val linkPressedFg = ensureContrastOnSurfaces(
        fg = colors.accent,
        surfaces = listOf(
            colors.background,
            blendOver(linkPressedBg, colors.background),
            blendOver(codeLinkPressedBg, colors.background),
        ),
        dark = colors.isDark,
        minRatio = WcagAaMinContrast,
        checkPill = false,
    )

    val quoteBg = colors.text.copy(alpha = if (colors.isDark) 0.04f else 0.03f)
    val quoteBar = colors.accent.copy(alpha = if (colors.isDark) 0.50f else 0.45f)
    val quoteSurface = blendOver(quoteBg, colors.background)
    val softQuoteText = colors.text.copy(alpha = 0.88f)
    val quoteText = if (
        contrastRatio(softQuoteText, colors.background) >= WcagAaMinContrast &&
        contrastRatio(softQuoteText, quoteSurface) >= WcagAaMinContrast
    ) {
        softQuoteText
    } else {
        colors.text
    }

    val rule = if (colors.isDark) {
        colors.textMuted.copy(alpha = 0.24f)
    } else {
        colors.tokens.hairlineBorder.copy(alpha = 0.80f)
    }

    val codeSurfaces = listOf(codeBlockBg)
    fun ensureSyntax(fg: Color): Color = ensureContrastOnSurfaces(
        fg = fg,
        surfaces = codeSurfaces,
        dark = colors.isDark,
        minRatio = WcagAaMinContrast,
        checkPill = false,
    )

    return SkeinMarkdownPalette(
        inlineCodeFg = inlineCodeFg,
        inlineCodeBg = inlineCodeBg,
        linkFg = linkFg,
        linkPressedFg = linkPressedFg,
        codeBlockBg = codeBlockBg,
        codeBlockBorder = codeBlockBorder,
        codeBlockHeaderDivider = codeBlockHeaderDivider,
        quoteBg = quoteBg,
        quoteBar = quoteBar,
        quoteText = quoteText,
        rule = rule,
        syntaxText = ensureSyntax(colors.text),
        syntaxKeyword = ensureSyntax(colors.accent),
        syntaxString = ensureSyntax(colors.badgeSuccess),
        syntaxFunction = ensureSyntax(colors.tokens.colleague1),
        syntaxType = ensureSyntax(colors.tokens.colleague4),
        syntaxNumber = ensureSyntax(colors.tokens.colleague3),
        syntaxComment = ensureSyntax(colors.textMuted),
        syntaxDeleted = ensureSyntax(colors.badgeDeletion),
    )
}

val LocalSkeinColors = staticCompositionLocalOf { DuskDarkColors }

val LocalSkeinChatFontFamily = staticCompositionLocalOf<FontFamily> { FontFamily.Default }

/**
 * Canvas colour of the pane a page is hosted in. [SkeinPaneFrame] provides `cardBg` for
 * tablet inset cards; `null` (phones, flat panes) falls back to `colors.background`.
 * Full-page fills and status-bar scrims read it via [SkeinTheme.paneCanvas] so the page
 * never paints a different tone than the card shell around it (desktop CardBg parity).
 */
val LocalSkeinPaneCanvas = compositionLocalOf<Color?> { null }

object SkeinTheme {
    val colors: SkeinColors
        @Composable get() = LocalSkeinColors.current

    val tokens: SkeinSurfaceTokens
        @Composable get() = LocalSkeinColors.current.tokens

    val chatFontFamily: FontFamily
        @Composable get() = LocalSkeinChatFontFamily.current

    /**
     * Applies the bundled Geist sans typeface ([chatFontFamily]) to any non-monospace
     * [SkeinChatTypography] style while leaving monospace styles untouched.
     */
    @Composable
    fun chatStyle(base: TextStyle): TextStyle {
        val family = chatFontFamily
        return remember(base, family) {
            if (base.fontFamily == FontFamily.Monospace || base.fontFamily == family) {
                base
            } else {
                base.copy(fontFamily = family)
            }
        }
    }

    /** Elevated card surface inside segmented groups (borderless tonal depth). */
    val cardBg: Color
        @Composable get() {
            val scheme = MaterialTheme.colorScheme
            return if (colors.isDark) scheme.surfaceContainer else scheme.surfaceContainerLowest
        }

    /** Floating pill / search bar / floating nav bar container. */
    val elevatedBg: Color
        @Composable get() = MaterialTheme.colorScheme.surfaceContainerHigh

    /** Compact chip container inside composer and toolbars. */
    val chipBg: Color
        @Composable get() {
            val scheme = MaterialTheme.colorScheme
            return if (colors.isDark) scheme.surfaceContainerHighest else scheme.surfaceContainer
        }

    /** Floating rounded composer container (design token composer_bg; desktop ComposerBg parity). */
    val composerBg: Color
        @Composable get() = colors.composerBg

    /** Opaque bottom sheet / drawer container. */
    val sheetBg: Color
        @Composable get() = tokens.popoverBg

    /** Full-page fill for the hosting pane (see [LocalSkeinPaneCanvas]). */
    val paneCanvas: Color
        @Composable get() = LocalSkeinPaneCanvas.current ?: colors.background
}

fun skeinColorsFor(themeId: SkeinThemeId): SkeinColors =
    when (themeId) {
        SkeinThemeId.SKEIN_DARK -> SkeinDarkColors
        SkeinThemeId.EVERFOREST -> EverforestColors
        SkeinThemeId.GRUVBOX -> GruvboxColors
        SkeinThemeId.SKEIN_LIGHT -> SkeinLightColors
        SkeinThemeId.DUSK_DARK -> DuskDarkColors
        SkeinThemeId.DUSK_LIGHT -> DuskLightColors
    }

// Mobile expressive typography scale: crisp tight display/headline tracking + airy body rhythm.
// All 14 sans-serif Material 3 slots bind to the single-source Geist variable typeface (with native OS CJK fallback);
// labelSmall and SkeinTypographyTokens.mono* stay monospace for technical identifiers & metrics.
internal fun buildSkeinTypography(sansFontFamily: FontFamily): Typography = Typography(
    displayLarge = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 44.sp,
        lineHeight = 52.sp,
        letterSpacing = (-1.2).sp,
    ),
    displayMedium = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 36.sp,
        lineHeight = 44.sp,
        letterSpacing = (-1.0).sp,
    ),
    displaySmall = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 30.sp,
        lineHeight = 36.sp,
        letterSpacing = (-0.8).sp,
    ),
    headlineLarge = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 26.sp,
        lineHeight = 32.sp,
        letterSpacing = (-0.6).sp,
    ),
    headlineMedium = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 23.sp,
        lineHeight = 29.sp,
        letterSpacing = (-0.45).sp,
    ),
    headlineSmall = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 20.sp,
        lineHeight = 26.sp,
        letterSpacing = (-0.3).sp,
    ),
    titleLarge = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 18.sp,
        lineHeight = 24.sp,
        letterSpacing = (-0.2).sp,
    ),
    titleMedium = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 15.5.sp,
        lineHeight = 21.sp,
        letterSpacing = 0.sp,
    ),
    titleSmall = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.SemiBold,
        fontSize = 13.5.sp,
        lineHeight = 18.sp,
        letterSpacing = 0.sp,
    ),
    bodyLarge = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 16.sp,
        lineHeight = 23.sp,
        letterSpacing = 0.sp,
    ),
    bodyMedium = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 14.sp,
        lineHeight = 20.sp,
        letterSpacing = 0.sp,
    ),
    bodySmall = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.Normal,
        fontSize = 12.5.sp,
        lineHeight = 17.sp,
        letterSpacing = 0.sp,
    ),
    labelLarge = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.Medium,
        fontSize = 13.5.sp,
        lineHeight = 18.sp,
        letterSpacing = 0.sp,
    ),
    labelMedium = TextStyle(
        fontFamily = sansFontFamily,
        fontWeight = FontWeight.Medium,
        fontSize = 12.sp,
        lineHeight = 16.sp,
        letterSpacing = 0.sp,
    ),
    labelSmall = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Medium,
        fontSize = 11.sp,
        lineHeight = 15.sp,
        letterSpacing = 0.sp,
    ),
)

@Composable
fun rememberSkeinTypography(
    sansFontFamily: FontFamily = rememberSkeinSansFontFamily(),
): Typography = remember(sansFontFamily) {
    buildSkeinTypography(sansFontFamily)
}

@Composable
fun SkeinThemeProvider(
    themeId: SkeinThemeId = SkeinThemeId.DUSK_LIGHT,
    content: @Composable () -> Unit,
) {
    val palette = skeinColorsFor(themeId)
    val reducedMotion = rememberReducedMotion()
    val themeAnimSpec = SkeinMotion.defaultEffectsSpec<Color>(reducedMotion)

    val animBg by animateColorAsState(palette.background, themeAnimSpec, label = "theme-bg")
    val animSurface by animateColorAsState(palette.surface, themeAnimSpec, label = "theme-surface")
    val animSurfaceHover by animateColorAsState(palette.surfaceHover, themeAnimSpec, label = "theme-hover")
    val animSurfaceInset by animateColorAsState(palette.surfaceInset, themeAnimSpec, label = "theme-inset")
    val animAccent by animateColorAsState(palette.accent, themeAnimSpec, label = "theme-accent")
    val animText by animateColorAsState(palette.text, themeAnimSpec, label = "theme-text")
    val animTextMuted by animateColorAsState(palette.textMuted, themeAnimSpec, label = "theme-muted")

    val colorScheme = buildSkeinColorScheme(
        palette = palette,
        background = animBg,
        surface = animSurface,
        surfaceHover = animSurfaceHover,
        surfaceInset = animSurfaceInset,
        accent = animAccent,
        text = animText,
        textMuted = animTextMuted,
    )

    val sansFontFamily = rememberSkeinSansFontFamily()
    val typography = rememberSkeinTypography(sansFontFamily)

    CompositionLocalProvider(
        LocalSkeinColors provides palette,
        LocalSkeinChatFontFamily provides sansFontFamily,
    ) {
        MaterialTheme(
            colorScheme = colorScheme,
            typography = typography,
            content = content,
        )
    }
}

/**
 * Builds the Material 3 [ColorScheme] from a Skein palette with a complete neutral tonal
 * container ramp (no stock M3 purple fallbacks). Pure and non-composable so the Zeron canvas
 * rule (light background/surface = #FFFFFF, cool-neutral ramp) is unit-testable; the provider
 * passes animated base colours during theme cross-fades.
 */
internal fun buildSkeinColorScheme(
    palette: SkeinColors,
    background: Color = palette.background,
    surface: Color = palette.surface,
    surfaceHover: Color = palette.surfaceHover,
    surfaceInset: Color = palette.surfaceInset,
    accent: Color = palette.accent,
    text: Color = palette.text,
    textMuted: Color = palette.textMuted,
): ColorScheme {
    val primaryContainer = mixOklab(surface, palette.tokens.primaryBtnBg, if (palette.isDark) 0.10f else 0.06f)
    val onPrimaryContainer = text
    val secondaryContainer = mixOklab(surface, palette.tokens.primaryBtnBg, if (palette.isDark) 0.08f else 0.05f)
    val onSecondaryContainer = text
    val tertiaryContainer = surfaceHover
    val errorContainer = mixOklab(surface, palette.badgeDeletion, if (palette.isDark) 0.20f else 0.12f)

    // Complete tonal container ramp (eliminates stock Material 3 purple fallback containers).
    val containerLowest = if (palette.isDark) surfaceInset else surface
    val containerLow = if (palette.isDark) mixOklab(background, surface, 0.50f) else mixOklab(surface, background, 0.35f)
    val containerBase = if (palette.isDark) surface else mixOklab(background, surfaceHover, 0.35f)
    val containerHigh = if (palette.isDark) mixOklab(surface, surfaceHover, 0.65f) else surfaceHover
    val containerHighest = if (palette.isDark) surfaceHover else mixOklab(surfaceHover, palette.borderSubtle, 0.35f)
    val surfaceBright = if (palette.isDark) mixOklab(surfaceHover, text, 0.08f) else surface
    val surfaceDim = if (palette.isDark) background else mixOklab(background, palette.borderSubtle, 0.30f)

    return if (palette.isDark) {
        darkColorScheme(
            primary = accent,
            onPrimary = palette.accentText,
            primaryContainer = primaryContainer,
            onPrimaryContainer = onPrimaryContainer,
            secondary = textMuted,
            onSecondary = background,
            secondaryContainer = secondaryContainer,
            onSecondaryContainer = onSecondaryContainer,
            tertiary = palette.statusRelay,
            onTertiary = palette.accentText,
            tertiaryContainer = tertiaryContainer,
            onTertiaryContainer = text,
            background = background,
            onBackground = text,
            surface = surface,
            onSurface = text,
            surfaceVariant = containerHigh,
            onSurfaceVariant = textMuted,
            surfaceTint = palette.tokens.primaryBtnBg,
            surfaceBright = surfaceBright,
            surfaceDim = surfaceDim,
            surfaceContainerLowest = containerLowest,
            surfaceContainerLow = containerLow,
            surfaceContainer = containerBase,
            surfaceContainerHigh = containerHigh,
            surfaceContainerHighest = containerHighest,
            outline = palette.borderControl,
            outlineVariant = palette.borderSubtle,
            error = palette.badgeDeletion,
            onError = palette.accentText,
            errorContainer = errorContainer,
            onErrorContainer = text,
            inverseSurface = text,
            inverseOnSurface = background,
            scrim = palette.tokens.backdropScrim.copy(alpha = 1f),
        )
    } else {
        lightColorScheme(
            primary = palette.tokens.primaryBtnBg,
            onPrimary = palette.tokens.primaryBtnText,
            primaryContainer = primaryContainer,
            onPrimaryContainer = onPrimaryContainer,
            secondary = textMuted,
            onSecondary = surface,
            secondaryContainer = secondaryContainer,
            onSecondaryContainer = onSecondaryContainer,
            tertiary = palette.statusRelay,
            onTertiary = palette.accentText,
            tertiaryContainer = tertiaryContainer,
            onTertiaryContainer = text,
            background = background,
            onBackground = text,
            surface = surface,
            onSurface = text,
            surfaceVariant = containerHigh,
            onSurfaceVariant = textMuted,
            surfaceTint = palette.tokens.primaryBtnBg,
            surfaceBright = surfaceBright,
            surfaceDim = surfaceDim,
            surfaceContainerLowest = containerLowest,
            surfaceContainerLow = containerLow,
            surfaceContainer = containerBase,
            surfaceContainerHigh = containerHigh,
            surfaceContainerHighest = containerHighest,
            outline = palette.borderControl,
            outlineVariant = palette.borderSubtle,
            error = palette.badgeDeletion,
            onError = palette.accentText,
            errorContainer = errorContainer,
            onErrorContainer = text,
            inverseSurface = text,
            inverseOnSurface = surface,
            scrim = palette.tokens.backdropScrim.copy(alpha = 1f),
        )
    }
}
