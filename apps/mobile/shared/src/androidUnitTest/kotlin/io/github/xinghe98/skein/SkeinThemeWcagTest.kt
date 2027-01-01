package io.github.xinghe98.skein

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.MarkdownAlertKind
import io.github.xinghe98.skein.ui.components.SKEIN_PILL_TINT_ALPHA
import io.github.xinghe98.skein.ui.components.markdownAlertBgAlpha
import io.github.xinghe98.skein.ui.components.markdownAlertTint
import io.github.xinghe98.skein.ui.components.skeinNavTabStyle
import io.github.xinghe98.skein.ui.theme.ContentMs
import io.github.xinghe98.skein.ui.theme.FastMs
import io.github.xinghe98.skein.ui.theme.GlyphStrokeDark
import io.github.xinghe98.skein.ui.theme.GlyphStrokeLight
import io.github.xinghe98.skein.ui.theme.IdentityPaletteSize
import io.github.xinghe98.skein.ui.theme.MicroMs
import io.github.xinghe98.skein.ui.theme.ModalMs
import io.github.xinghe98.skein.ui.theme.QrBackground
import io.github.xinghe98.skein.ui.theme.QrForeground
import io.github.xinghe98.skein.ui.theme.QrQuietZoneModules
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusComposer
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusPill
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.RadiusXL
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.Space5
import io.github.xinghe98.skein.ui.theme.Space6
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceSnug
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.StandardMs
import io.github.xinghe98.skein.ui.theme.blendOver
import io.github.xinghe98.skein.ui.theme.buildSkeinColorScheme
import io.github.xinghe98.skein.ui.theme.borderEmphasisWidth
import io.github.xinghe98.skein.ui.theme.colleagueTone
import io.github.xinghe98.skein.ui.theme.contrastInk
import io.github.xinghe98.skein.ui.theme.contrastRatio
import io.github.xinghe98.skein.ui.theme.controlTrayWidth
import io.github.xinghe98.skein.ui.theme.deriveOpticalTextMuted
import io.github.xinghe98.skein.ui.theme.effectiveDuration
import io.github.xinghe98.skein.ui.theme.ensureContrast
import io.github.xinghe98.skein.ui.theme.evenInset
import io.github.xinghe98.skein.ui.theme.glyphStrokeWeight
import io.github.xinghe98.skein.ui.theme.markdownPaletteFor
import io.github.xinghe98.skein.ui.theme.mixOklab
import io.github.xinghe98.skein.ui.theme.nestedRadius
import io.github.xinghe98.skein.ui.theme.peerRelayStitchColor
import io.github.xinghe98.skein.ui.theme.relativeLuminance
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import kotlin.math.abs

class SkeinThemeWcagTest {

    private fun parseHex(hex: String): Color {
        val clean = hex.trim().removePrefix("#").removePrefix("0x").removePrefix("0X")
        require(clean.length == 6) { "Expected 6-digit hex color, got '$hex'" }
        val r = clean.substring(0, 2).toInt(16)
        val g = clean.substring(2, 4).toInt(16)
        val b = clean.substring(4, 6).toInt(16)
        return Color(r / 255f, g / 255f, b / 255f, 1f)
    }

    private fun toRgb8(color: Color): Triple<Int, Int, Int> {
        val r = (color.red * 255f + 0.5f).toInt().coerceIn(0, 255)
        val g = (color.green * 255f + 0.5f).toInt().coerceIn(0, 255)
        val b = (color.blue * 255f + 0.5f).toInt().coerceIn(0, 255)
        return Triple(r, g, b)
    }

    private fun toHex(color: Color): String {
        val (r, g, b) = toRgb8(color)
        return String.format("#%02X%02X%02X", r, g, b)
    }

    /** OKLCh chroma + hue (degrees) of an sRGB colour, alpha ignored. */
    private fun oklch(color: Color): Pair<Double, Double> {
        val (r8, g8, b8) = toRgb8(color)
        fun lin(v: Int): Double {
            val f = v / 255.0
            return if (f <= 0.04045) f / 12.92 else Math.pow((f + 0.055) / 1.055, 2.4)
        }
        val r = lin(r8)
        val g = lin(g8)
        val b = lin(b8)
        val l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
        val m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
        val s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
        val a = 1.9779984951 * l - 2.4285922050 * m + 0.4505937099 * s
        val bb = 0.0259040371 * l + 0.7827717662 * m - 0.8086757660 * s
        var hue = Math.toDegrees(Math.atan2(bb, a))
        if (hue < 0) hue += 360.0
        return Math.hypot(a, bb) to hue
    }

    /**
     * Zeron greyscale contract: a base neutral is either pure achromatic or a faint cool
     * (zinc-like, blue-violet hue band 250..300 deg) grey with OKLCh chroma <= 0.02.
     */
    private fun assertZeronNeutral(label: String, color: Color) {
        val (chroma, hue) = oklch(color)
        assertTrue(
            "$label must be a neutral grey (OKLCh C=${"%.4f".format(chroma)} <= 0.02), got ${toHex(color)}",
            chroma <= 0.02,
        )
        assertTrue(
            "$label tint must sit in the Zeron cool band [250, 300] deg, got hue ${"%.1f".format(hue)} " +
                "(C=${"%.4f".format(chroma)}) ${toHex(color)}",
            chroma <= 0.003 || hue in 250.0..300.0,
        )
    }

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    private fun assertContrastAtLeast(
        label: String,
        fg: Color,
        bg: Color,
        minRatio: Double,
    ) {
        val ratio = contrastRatio(fg, bg)
        assertTrue(
            "$label failed WCAG check: ${String.format("%.2f", ratio)}:1 < ${String.format("%.2f", minRatio)}:1 " +
                "(fg=${toHex(fg)} a=${fg.alpha}, bg=${toHex(bg)} a=${bg.alpha})",
            ratio >= minRatio,
        )
    }

    private fun verifyPaletteWcag(name: String, colors: SkeinColors, isDuskTheme: Boolean) {
        val tok = colors.tokens

        val requiredNonZeroTokens = listOf(
            "insetFrameBg" to tok.insetFrameBg,
            "cardBg" to tok.cardBg,
            "trayBg" to tok.trayBg,
            "popoverBg" to tok.popoverBg,
            "menuSelectedBg" to tok.menuSelectedBg,
            "sliderTrackBg" to tok.sliderTrackBg,
            "hairlineBorder" to tok.hairlineBorder,
            "activeBorder" to tok.activeBorder,
            "dropScrim" to tok.dropScrim,
            "backdropScrim" to tok.backdropScrim,
            "mutedFileText" to tok.mutedFileText,
            "statusWorking" to tok.statusWorking,
            "statusNeedsInput" to tok.statusNeedsInput,
            "statusApproval" to tok.statusApproval,
            "statusPlan" to tok.statusPlan,
            "statusDone" to tok.statusDone,
            "statusFailed" to tok.statusFailed,
            "statusMuted" to tok.statusMuted,
            "effortLow" to tok.effortLow,
            "effortMedium" to tok.effortMedium,
            "effortHigh" to tok.effortHigh,
            "effortMax" to tok.effortMax,
            "colleague1" to tok.colleague1,
            "colleague2" to tok.colleague2,
            "colleague3" to tok.colleague3,
            "colleague4" to tok.colleague4,
            "primaryBtnBg" to tok.primaryBtnBg,
            "primaryBtnHoverBg" to tok.primaryBtnHoverBg,
            "primaryBtnActiveBg" to tok.primaryBtnActiveBg,
            "primaryBtnText" to tok.primaryBtnText,
            "secondaryBtnBg" to tok.secondaryBtnBg,
            "secondaryBtnHover" to tok.secondaryBtnHover,
            "secondaryBtnActive" to tok.secondaryBtnActive,
            "sidebarHoverBg" to tok.sidebarHoverBg,
            "sidebarSelectedBg" to tok.sidebarSelectedBg,
            "insetSidebarHoverBg" to tok.insetSidebarHoverBg,
            "insetSidebarSelectedBg" to tok.insetSidebarSelectedBg,
        )
        requiredNonZeroTokens.forEach { (field, color) ->
            assertTrue("$name tokens.$field must have alpha > 0", color.alpha > 0f)
        }
        assertEquals("$name tokens.popoverBg must be opaque", 1f, tok.popoverBg.alpha, 1e-4f)
        assertEquals("$name tokens.sliderTrackBg must be opaque", 1f, tok.sliderTrackBg.alpha, 1e-4f)
        assertEquals(
            "$name tokens.glyphStroke mismatch",
            glyphStrokeWeight(colors.isDark),
            tok.glyphStroke,
            1e-4f,
        )

        val menuSelSurface = blendOver(tok.menuSelectedBg, tok.popoverBg)
        assertContrastAtLeast("$name text/surface", colors.text, colors.surface, 4.5)
        assertContrastAtLeast("$name text/background", colors.text, colors.background, 4.5)
        assertContrastAtLeast("$name text/surfaceInset", colors.text, colors.surfaceInset, 4.5)
        assertContrastAtLeast("$name text/headerBg", colors.text, colors.headerBg, 4.5)
        assertContrastAtLeast("$name text/composerBg", colors.text, colors.composerBg, 4.5)
        assertContrastAtLeast("$name text/insetFrameBg", colors.text, tok.insetFrameBg, 4.5)
        assertContrastAtLeast("$name text/cardBg", colors.text, tok.cardBg, 4.5)
        assertContrastAtLeast("$name text/trayBg", colors.text, tok.trayBg, 4.5)
        assertContrastAtLeast("$name text/popoverBg", colors.text, tok.popoverBg, 4.5)
        assertContrastAtLeast("$name text/menuSelectedBg", colors.text, menuSelSurface, 4.5)

        assertContrastAtLeast("$name textMuted/surface", colors.textMuted, colors.surface, 4.5)
        assertContrastAtLeast("$name textMuted/background", colors.textMuted, colors.background, 4.5)
        assertContrastAtLeast("$name textMuted/surfaceInset", colors.textMuted, colors.surfaceInset, 4.5)
        assertContrastAtLeast("$name textMuted/composerBg", colors.textMuted, colors.composerBg, 4.5)
        assertContrastAtLeast("$name textMuted/insetFrameBg", colors.textMuted, tok.insetFrameBg, 4.5)
        assertContrastAtLeast("$name textMuted/cardBg", colors.textMuted, tok.cardBg, 4.5)
        assertContrastAtLeast("$name textMuted/trayBg", colors.textMuted, tok.trayBg, 4.5)
        assertContrastAtLeast("$name textMuted/popoverBg", colors.textMuted, tok.popoverBg, 4.5)
        assertContrastAtLeast("$name textMuted/menuSelectedBg", colors.textMuted, menuSelSurface, 4.5)
        assertContrastAtLeast("$name textMuted/sliderTrackBg", colors.textMuted, tok.sliderTrackBg, 4.5)
        assertContrastAtLeast("$name disabled textMuted/surfaceHover", colors.textMuted, colors.surfaceHover, 4.5)
        assertContrastAtLeast("$name mutedFileText/cardBg", tok.mutedFileText, tok.cardBg, 4.5)
        assertContrastAtLeast("$name mutedFileText/trayBg", tok.mutedFileText, tok.trayBg, 4.5)
        assertContrastAtLeast("$name statusMuted/cardBg", tok.statusMuted, tok.cardBg, 4.5)
        assertContrastAtLeast("$name statusMuted/trayBg", tok.statusMuted, tok.trayBg, 4.5)

        assertContrastAtLeast("$name primary accentText/accent", colors.accentText, colors.accent, 4.5)
        assertContrastAtLeast("$name primary contrastInk/accent", contrastInk(colors.accent), colors.accent, 4.5)
        assertContrastAtLeast("$name primary accentText/badgeSuccess", colors.accentText, colors.badgeSuccess, 4.5)
        assertContrastAtLeast("$name primary accentText/statusSteer", colors.accentText, colors.statusSteer, 4.5)
        // Monochrome circular/pill composer primary button (rest / hover / pressed)
        assertContrastAtLeast("$name PrimaryBtn/Rest", tok.primaryBtnText, tok.primaryBtnBg, 4.5)
        assertContrastAtLeast("$name PrimaryBtn/Hover", tok.primaryBtnText, tok.primaryBtnHoverBg, 4.5)
        assertContrastAtLeast("$name PrimaryBtn/Active", tok.primaryBtnText, tok.primaryBtnActiveBg, 4.5)
        assertContrastAtLeast("$name primaryBtnBg/composerBg", tok.primaryBtnBg, colors.composerBg, 3.0)
        // Secondary Stop circle (rest / danger hover) and Secondary Pill (rest / hover / active) over composerBg
        val secondaryRestBg = blendOver(tok.secondaryBtnBg, colors.composerBg)
        val secondaryHoverBg = blendOver(tok.secondaryBtnHover, colors.composerBg)
        val secondaryActiveBg = blendOver(tok.secondaryBtnActive, colors.composerBg)
        val secondaryDangerHoverBg = blendOver(tok.statusFailed.copy(alpha = 0.14f), colors.composerBg)
        assertContrastAtLeast("$name secondaryStop/Rest", colors.text, secondaryRestBg, 4.5)
        assertContrastAtLeast("$name secondaryStop/DangerHover", tok.statusFailed, secondaryDangerHoverBg, 4.5)
        assertContrastAtLeast("$name secondaryPill/Rest", colors.text, secondaryRestBg, 4.5)
        assertContrastAtLeast("$name secondaryPill/Hover", colors.text, secondaryHoverBg, 4.5)
        assertContrastAtLeast("$name secondaryPill/Active", colors.text, secondaryActiveBg, 4.5)

        assertContrastAtLeast("$name borderControl/surface", colors.borderControl, colors.surface, 3.0)
        assertContrastAtLeast("$name borderControl/background", colors.borderControl, colors.background, 3.0)
        assertContrastAtLeast("$name borderControl/composerBg", colors.borderControl, colors.composerBg, 3.0)
        assertContrastAtLeast("$name activeBorder/composerBg", tok.activeBorder, colors.composerBg, 3.0)
        assertContrastAtLeast("$name activeBorder/background", tok.activeBorder, colors.background, 3.0)
        assertContrastAtLeast("$name accent75Border/background", colors.accent.copy(alpha = 0.75f), colors.background, 3.0)
        assertContrastAtLeast("$name warn75Border/background", colors.badgeWarning.copy(alpha = 0.75f), colors.background, 3.0)
        assertContrastAtLeast("$name err75Border/composerBg", colors.badgeDeletion.copy(alpha = 0.75f), colors.composerBg, 3.0)

        val semanticAccents = mapOf(
            "accent" to colors.accent,
            "textMuted" to colors.textMuted,
            "badgeSuccess" to colors.badgeSuccess,
            "badgeWarning" to colors.badgeWarning,
            "badgeAddition" to colors.badgeAddition,
            "badgeDeletion" to colors.badgeDeletion,
            "statusInfo" to colors.statusInfo,
            "statusBackground" to colors.tokens.statusBackground,
            "statusRelay" to colors.statusRelay,
            "statusSteer" to colors.statusSteer,
        )
        semanticAccents.forEach { (tokenName, fg) ->
            val pill10Bg = lerp(colors.surfaceInset, fg, SKEIN_PILL_TINT_ALPHA)
            assertContrastAtLeast("$name SkeinPill10($tokenName)", fg, pill10Bg, 4.5)
            val pill14Bg = blendOver(fg.copy(alpha = 0.14f), colors.surface)
            assertContrastAtLeast("$name SkeinPill14($tokenName)", fg, pill14Bg, 4.5)
            assertContrastAtLeast("$name solidInset($tokenName)", fg, colors.surfaceInset, 4.5)
            val bordered15Bg = lerp(colors.surface, fg, 0.15f)
            assertContrastAtLeast("$name bordered15($tokenName)", fg, bordered15Bg, 4.5)
        }

        val statusTokens = listOf(
            "statusWorking" to tok.statusWorking,
            "statusNeedsInput" to tok.statusNeedsInput,
            "statusApproval" to tok.statusApproval,
            "statusPlan" to tok.statusPlan,
            "statusDone" to tok.statusDone,
            "statusFailed" to tok.statusFailed,
        )
        statusTokens.forEach { (label, fg) ->
            assertContrastAtLeast("$name $label/cardBg", fg, tok.cardBg, 4.5)
            assertContrastAtLeast("$name $label/trayBg", fg, tok.trayBg, 4.5)
            assertContrastAtLeast("$name $label/cardPill10", fg, blendOver(fg.copy(alpha = 0.10f), tok.cardBg), 4.5)
            assertContrastAtLeast("$name $label/cardPill14", fg, blendOver(fg.copy(alpha = 0.14f), tok.cardBg), 4.5)
            assertContrastAtLeast("$name $label/trayPill14", fg, blendOver(fg.copy(alpha = 0.14f), tok.trayBg), 4.5)
        }
        assertContrastAtLeast(
            "$name approvalBanner/working",
            colors.text,
            blendOver(tok.statusWorking.copy(alpha = 0.12f), colors.background),
            4.5,
        )
        assertContrastAtLeast(
            "$name approvalBanner/approval",
            colors.text,
            blendOver(tok.statusApproval.copy(alpha = 0.12f), colors.background),
            4.5,
        )
        assertContrastAtLeast(
            "$name approvalBanner/failed",
            colors.text,
            blendOver(tok.statusFailed.copy(alpha = 0.12f), colors.background),
            4.5,
        )

        // Selvedge & Shuttle peer slip & dispatch docket WCAG 2.1 AA (>= 4.5:1) text gates
        assertContrastAtLeast(
            "$name PeerSlipKindQuestion/BackgroundPill",
            tok.statusWorking,
            blendOver(tok.statusWorking.copy(alpha = 0.14f), colors.background),
            4.5,
        )
        assertContrastAtLeast(
            "$name PeerSlipKindQuestion/SurfacePill",
            tok.statusWorking,
            blendOver(tok.statusWorking.copy(alpha = 0.14f), colors.surface),
            4.5,
        )
        assertContrastAtLeast(
            "$name PeerSlipKindAnswer/BackgroundPill",
            tok.statusDone,
            blendOver(tok.statusDone.copy(alpha = 0.14f), colors.background),
            4.5,
        )
        assertContrastAtLeast(
            "$name PeerSlipKindAnswer/SurfacePill",
            tok.statusDone,
            blendOver(tok.statusDone.copy(alpha = 0.14f), colors.surface),
            4.5,
        )
        assertContrastAtLeast(
            "$name PeerSlipKindAlert/BackgroundPill",
            tok.statusApproval,
            blendOver(tok.statusApproval.copy(alpha = 0.14f), colors.background),
            4.5,
        )
        assertContrastAtLeast(
            "$name PeerSlipKindAlert/SurfacePill",
            tok.statusApproval,
            blendOver(tok.statusApproval.copy(alpha = 0.14f), colors.surface),
            4.5,
        )
        assertContrastAtLeast(
            "$name PeerSlipKindInfo/BackgroundPill",
            tok.statusPlan,
            blendOver(tok.statusPlan.copy(alpha = 0.14f), colors.background),
            4.5,
        )
        assertContrastAtLeast(
            "$name PeerSlipKindInfo/SurfacePill",
            tok.statusPlan,
            blendOver(tok.statusPlan.copy(alpha = 0.14f), colors.surface),
            4.5,
        )
        assertContrastAtLeast("$name PeerDocketBranchPill/TrayBg", colors.textMuted, tok.trayBg, 4.5)
        assertContrastAtLeast("$name PeerDocketFooterMeta/CardBg", colors.textMuted, tok.cardBg, 4.5)
        assertContrastAtLeast(
            "$name PeerDocketJumpCta/CardBgPill",
            tok.statusPlan,
            blendOver(tok.statusPlan.copy(alpha = 0.14f), tok.cardBg),
            4.5,
        )

        // Selvedge & Shuttle non-text WCAG 2.1 SC 1.4.11 (>= 3.0:1) glyph gates
        val peerKindHues = listOf(
            "Question" to tok.statusWorking,
            "Answer" to tok.statusDone,
            "Alert" to tok.statusApproval,
            "Info" to tok.statusPlan,
            "Claim" to colors.textMuted,
        )
        peerKindHues.forEach { (kindName, kindFg) ->
            assertContrastAtLeast("$name PeerKnot/$kindName/Background", kindFg, colors.background, 3.0)
            assertContrastAtLeast("$name PeerKnot/$kindName/Surface", kindFg, colors.surface, 3.0)
            assertContrastAtLeast("$name PeerRing/$kindName/Background", kindFg.copy(alpha = 0.85f), colors.background, 3.0)
            assertContrastAtLeast(
                "$name PeerRelayStitch/$kindName/Background",
                peerRelayStitchColor(kindFg, colors),
                colors.background,
                3.0,
            )
            assertContrastAtLeast(
                "$name PeerRelayStitch/$kindName/Surface",
                peerRelayStitchColor(kindFg, colors),
                colors.surface,
                3.0,
            )
            assertContrastAtLeast("$name PeerBridgeShuttle/$kindName/CardBg", kindFg, tok.cardBg, 3.0)
            assertContrastAtLeast(
                "$name PeerRouteBridgeLine/$kindName/CardBg",
                ensureContrast(kindFg, tok.cardBg, 3.0),
                tok.cardBg,
                3.0,
            )
            assertContrastAtLeast(
                "$name PeerKnotOverHalo/$kindName/Background",
                kindFg,
                blendOver(kindFg.copy(alpha = 0.26f), colors.background),
                3.0,
            )
        }
        assertContrastAtLeast("$name PeerSnag/Background", tok.statusApproval.copy(alpha = 0.90f), colors.background, 3.0)
        assertContrastAtLeast("$name PeerSnag/Surface", tok.statusApproval.copy(alpha = 0.90f), colors.surface, 3.0)
        assertContrastAtLeast("$name PeerFileGlyph/TrayBg", colors.textMuted, tok.trayBg, 3.0)

        // PeerCard unified direction chrome, reply quote stitch, and receipt strip (WCAG 2.1 AA + SC 1.4.11)
        assertContrastAtLeast("$name PeerCardReceivedBadge", contrastInk(tok.statusWorking), tok.statusWorking, 4.5)
        assertContrastAtLeast("$name PeerCardSentBadge", contrastInk(colors.text), colors.text, 4.5)
        assertContrastAtLeast("$name PeerCardBroadcastChip/CardBg", colors.textMuted, tok.cardBg, 4.5)
        assertContrastAtLeast("$name PeerCardThisThreadChip", contrastInk(colors.accent), colors.accent, 4.5)
        assertContrastAtLeast("$name PeerCardReceiptCount/TrayBg", colors.text, tok.trayBg, 4.5)
        assertContrastAtLeast("$name PeerCardReceiptIcon/TrayBg", tok.statusDone, tok.trayBg, 4.5)
        assertContrastAtLeast(
            "$name PeerCardIncomingBorder/Background",
            ensureContrast(tok.statusWorking, colors.background, 3.0),
            colors.background,
            3.0,
        )
        assertContrastAtLeast(
            "$name PeerCardOutgoingBorder/CardBg",
            ensureContrast(colors.textMuted, tok.cardBg, 3.0),
            tok.cardBg,
            3.0,
        )
        assertContrastAtLeast(
            "$name PeerGutterIncoming/Background",
            ensureContrast(tok.statusWorking, colors.background, 3.0),
            colors.background,
            3.0,
        )
        assertContrastAtLeast(
            "$name PeerGutterOutgoing/Background",
            ensureContrast(colors.textMuted, colors.background, 3.0),
            colors.background,
            3.0,
        )
        assertContrastAtLeast(
            "$name PeerQuoteStitch/TrayBg",
            ensureContrast(colors.textMuted, tok.trayBg, 3.0),
            tok.trayBg,
            3.0,
        )

        val effortTokens = listOf(
            "effortLow" to tok.effortLow,
            "effortMedium" to tok.effortMedium,
            "effortHigh" to tok.effortHigh,
            "effortMax" to tok.effortMax,
        )
        effortTokens.forEach { (label, fg) ->
            assertContrastAtLeast("$name $label/popoverBg", fg, tok.popoverBg, 4.5)
            assertContrastAtLeast("$name $label/sliderTrackBg", fg, tok.sliderTrackBg, 4.5)
        }

        val colleagueTokens = listOf(
            "colleague1" to tok.colleague1,
            "colleague2" to tok.colleague2,
            "colleague3" to tok.colleague3,
            "colleague4" to tok.colleague4,
        )
        val seenColleagueHex = mutableSetOf<String>()
        colleagueTokens.forEachIndexed { idx, (label, fg) ->
            assertEquals("$name $label must be opaque", 1f, fg.alpha, 1e-4f)
            val hex = toHex(fg)
            assertTrue("$name $label duplicates another colleague swatch $hex", seenColleagueHex.add(hex))
            assertNotEquals("$name $label must not collide with badgeDeletion", toHex(colors.badgeDeletion), hex)
            assertNotEquals("$name $label must not collide with statusFailed", toHex(tok.statusFailed), hex)
            assertEquals("$name colleagueTone($idx)", fg, tok.colleagueTone(idx))
            assertEquals("$name colleagueTone(${idx + 4})", fg, tok.colleagueTone(idx + 4))
            assertContrastAtLeast("$name $label/background", fg, colors.background, 4.5)
            assertContrastAtLeast("$name $label/surface", fg, colors.surface, 4.5)
            assertContrastAtLeast("$name $label/cardBg", fg, tok.cardBg, 4.5)
            assertContrastAtLeast("$name $label/trayBg", fg, tok.trayBg, 4.5)
            assertContrastAtLeast("$name $label/cardPill14Lerp", fg, lerp(tok.cardBg, fg, 0.14f), 4.5)
            assertContrastAtLeast("$name $label/surfacePill14Blend", fg, blendOver(fg.copy(alpha = 0.14f), colors.surface), 4.5)
        }
        assertEquals("$name colleagueTone(-1)", tok.colleague4, tok.colleagueTone(-1))

        val selectedChipBg = lerp(colors.surface, colors.accent, 0.14f)
        assertContrastAtLeast("$name selectedChip accent", colors.accent, selectedChipBg, 4.5)
        val lockoutBannerBg = lerp(colors.surfaceInset, colors.badgeWarning, 0.12f)
        assertContrastAtLeast("$name lockoutBanner badgeWarning", colors.badgeWarning, lockoutBannerBg, 4.5)

        assertContrastAtLeast("$name securityBox text/surfaceInset", colors.text, colors.surfaceInset, 7.0)
        assertContrastAtLeast("$name securityBox expectedLabel", colors.badgeSuccess, colors.surfaceInset, 4.5)
        assertContrastAtLeast("$name securityBox actualLabel", colors.badgeDeletion, colors.surfaceInset, 4.5)
        val expectedBorder = lerp(colors.surface, colors.badgeSuccess, 0.65f)
        val actualBorder = lerp(colors.surface, colors.badgeDeletion, 0.65f)
        assertContrastAtLeast("$name securityBox expectedBorder/surface", expectedBorder, colors.surface, 3.0)
        assertContrastAtLeast("$name securityBox actualBorder/surface", actualBorder, colors.surface, 3.0)

        if (isDuskTheme) {
            assertNotEquals("$name zero-contrast regression: insetFrameBg == background", tok.insetFrameBg, colors.background)
            assertNotEquals("$name zero-contrast regression: insetFrameBg == cardBg", tok.insetFrameBg, tok.cardBg)
            // Zeron canvas rule: in light themes the canvas and cards are both pure #FFFFFF and are
            // separated by 0.5dp hairline borders, so the tonal background/card step is dark-only.
            if (colors.isDark) {
                assertNotEquals("$name zero-contrast regression: background == cardBg", colors.background, tok.cardBg)
            }
            assertNotEquals("$name zero-contrast regression: surfaceInset == background", colors.surfaceInset, colors.background)
        }

        val rampChecks = listOf(
            Triple("flat", colors.surfaceInset, tok.sidebarHoverBg to tok.sidebarSelectedBg),
            Triple("inset", tok.cardBg, tok.insetSidebarHoverBg to tok.insetSidebarSelectedBg),
        )
        rampChecks.forEach { (layoutMode, surface, pair) ->
            val (hover, selected) = pair
            val hoverRatio = contrastRatio(hover, surface)
            val selectedRatio = contrastRatio(selected, surface)
            assertTrue(
                "$name/$layoutMode hover contrast ${String.format("%.3f", hoverRatio)} outside [1.08, 1.15]",
                hoverRatio in 1.08..1.15,
            )
            assertTrue(
                "$name/$layoutMode selected contrast ${String.format("%.3f", selectedRatio)} outside [1.17, 1.35]",
                selectedRatio in 1.17..1.35,
            )
            assertTrue(
                "$name/$layoutMode selected-hover delta ${String.format("%.3f", selectedRatio - hoverRatio)} < 0.07",
                selectedRatio - hoverRatio >= 0.07,
            )
            val lSurface = relativeLuminance(surface)
            val lHover = relativeLuminance(hover)
            val lSelected = relativeLuminance(selected)
            if (colors.isDark) {
                assertTrue(
                    "$name/$layoutMode dark ramp must lighten monotonically ($lSurface < $lHover < $lSelected)",
                    lSurface < lHover && lHover < lSelected,
                )
            } else {
                assertTrue(
                    "$name/$layoutMode light ramp must darken monotonically ($lSurface > $lHover > $lSelected)",
                    lSurface > lHover && lHover > lSelected,
                )
            }
        }

        assertEquals("$name identityPalette size", IdentityPaletteSize, tok.identityPalette.size)
        val statusColorSet = setOf(
            tok.statusWorking,
            tok.statusNeedsInput,
            tok.statusApproval,
            tok.statusPlan,
            tok.statusDone,
            tok.statusFailed,
        )
        val seenIdentityHex = mutableSetOf<String>()
        tok.identityPalette.forEachIndexed { idx, swatch ->
            assertEquals("$name identity[$idx] must be opaque", 1f, swatch.alpha, 1e-4f)
            val hex = toHex(swatch)
            assertTrue("$name identityPalette has duplicate swatch $hex", seenIdentityHex.add(hex))
            assertTrue(
                "$name identity[$idx] ($hex) collides with a Status* token",
                statusColorSet.none { toHex(it) == hex },
            )
            assertContrastAtLeast("$name identity[$idx]/surfaceInset", swatch, colors.surfaceInset, 4.5)
            assertContrastAtLeast("$name identity[$idx]/cardBg", swatch, tok.cardBg, 4.5)
        }
    }

    @Test
    fun `all 6 KMP themes stay in canonical BuiltinThemes order and pass WCAG 2_1 AA plus optical gates`() {
        val wantOrder = listOf(
            SkeinThemeId.SKEIN_DARK,
            SkeinThemeId.EVERFOREST,
            SkeinThemeId.GRUVBOX,
            SkeinThemeId.SKEIN_LIGHT,
            SkeinThemeId.DUSK_DARK,
            SkeinThemeId.DUSK_LIGHT,
        )
        assertEquals("SkeinThemeId canonical order must match desktop BuiltinThemes()", wantOrder, SkeinThemeId.entries)

        SkeinThemeId.entries.forEach { themeId ->
            val isDusk = themeId == SkeinThemeId.DUSK_DARK || themeId == SkeinThemeId.DUSK_LIGHT
            verifyPaletteWcag(themeId.name, skeinColorsFor(themeId), isDuskTheme = isDusk)
        }

        val qrRatio = contrastRatio(QrForeground, QrBackground)
        assertTrue("QR contrast ${String.format("%.2f", qrRatio)}:1 < 15.0:1", qrRatio >= 15.0)
        assertEquals("QR quiet zone must be 4 modules", 4, QrQuietZoneModules)
    }

    @Test
    fun `design system spacing radius geometry Oklab and motion invariants hold`() {
        val spacings = listOf(SpaceHair, Space1, SpaceTight, Space2, SpaceSnug, Space3, Space4, Space5, Space6)
        for (i in 1 until spacings.size) {
            assertTrue("spacing not strictly increasing at $i", spacings[i] > spacings[i - 1])
        }
        val radii = listOf(RadiusSM, RadiusMD, RadiusLG, RadiusXL, RadiusCard, RadiusComposer, RadiusPill)
        for (i in 1 until radii.size) {
            assertTrue("radius not strictly increasing at $i", radii[i] > radii[i - 1])
        }

        assertEquals(12.dp, nestedRadius(RadiusComposer, Space1))
        assertEquals(8.dp, nestedRadius(RadiusCard, SpaceTight))
        assertEquals(0.dp, nestedRadius(RadiusSM, Space4))
        assertEquals(RadiusPill, nestedRadius(RadiusPill, Space4))
        assertEquals(0.dp, nestedRadius((-4).dp, 2.dp))
        assertEquals(RadiusLG, nestedRadius(RadiusLG, (-2).dp))

        assertEquals(PaddingValues(Space3), evenInset(Space3))
        assertEquals(PaddingValues(0.dp), evenInset((-5).dp))
        assertEquals(780.dp, controlTrayWidth(780.dp, 0))
        assertEquals(756.dp, controlTrayWidth(780.dp, 1))
        assertEquals(732.dp, controlTrayWidth(780.dp, 2))
        assertEquals(240.dp, controlTrayWidth(780.dp, 100))
        assertEquals(180.dp, controlTrayWidth(360.dp, 100))
        assertEquals(0.dp, controlTrayWidth(0.dp, 1))

        assertEquals(GlyphStrokeDark, glyphStrokeWeight(true), 1e-5f)
        assertEquals(GlyphStrokeLight, glyphStrokeWeight(false), 1e-5f)
        assertTrue(GlyphStrokeLight > GlyphStrokeDark)
        assertEquals(1.dp, borderEmphasisWidth(dark = true, active = false))
        assertEquals(1.dp, borderEmphasisWidth(dark = false, active = false))
        assertEquals(1.5.dp, borderEmphasisWidth(dark = true, active = true))
        assertEquals(2.dp, borderEmphasisWidth(dark = false, active = true))

        val red = Color(0xFFE05555)
        val blue = Color(0xFF4477EE)
        assertEquals(toHex(red), toHex(mixOklab(red, blue, 0f)))
        assertEquals(toHex(blue), toHex(mixOklab(red, blue, 1f)))
        val mid = mixOklab(red, blue, 0.5f)
        assertNotEquals(toHex(red), toHex(mid))
        assertNotEquals(toHex(blue), toHex(mid))

        val stressPairs = listOf(
            Triple(Color(0xFFEDEDEF), Color(0xFF121215), true),
            Triple(Color(0xFF1B1B1D), Color(0xFFFFFFFF), false),
            Triple(Color(0xFFB8B8C0), Color(0xFF363A42), true),
            Triple(Color(0xFF3A3F4A), Color(0xFFDFE3EA), false),
        )
        stressPairs.forEach { (primary, surface, dark) ->
            val muted = deriveOpticalTextMuted(primary, surface, dark)
            assertEquals("deriveOpticalTextMuted must be opaque", 1f, muted.alpha, 1e-4f)
            assertContrastAtLeast("deriveOpticalTextMuted stress", muted, surface, 4.5)
            assertEquals("deriveOpticalTextMuted must be deterministic", muted, deriveOpticalTextMuted(primary, surface, dark))
        }

        assertEquals(io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens.MotionFastMs, FastMs)
        assertEquals(io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens.MotionMicroMs, MicroMs)
        assertEquals(io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens.MotionContentMs, ContentMs)
        assertEquals(io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens.MotionFastMs, StandardMs)
        assertEquals(io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens.MotionModalMs, ModalMs)
        assertEquals(
            io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens.MotionExitFastMs,
            io.github.xinghe98.skein.ui.theme.ExitFastMs,
        )
        assertEquals(
            io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens.MotionExitModalMs,
            io.github.xinghe98.skein.ui.theme.ExitModalMs,
        )
        assertEquals(0, effectiveDuration(ModalMs, reducedMotion = true))
        assertEquals(ModalMs, effectiveDuration(ModalMs, reducedMotion = false))
        assertEquals(0, effectiveDuration(-10, reducedMotion = false))
        assertTrue(abs(GlyphStrokeLight - GlyphStrokeDark) > 0.2f)
    }

    @Test
    fun `generated SkeinWidgetColorsGen swift palettes match all 6 KMP themes across all 30 tokens`() {
        val swiftWidgetFile = locateRepoFile("apps/mobile/iosApp/SkeinLiveActivityWidget/SkeinWidgetColorsGen.swift")
        val swiftSource = swiftWidgetFile.readText(Charsets.UTF_8)

        val swiftPalettes = linkedMapOf(
            SkeinThemeId.SKEIN_DARK to "skeinDark",
            SkeinThemeId.EVERFOREST to "everforest",
            SkeinThemeId.GRUVBOX to "gruvbox",
            SkeinThemeId.SKEIN_LIGHT to "skeinLight",
            SkeinThemeId.DUSK_DARK to "duskDark",
            SkeinThemeId.DUSK_LIGHT to "duskLight",
        )

        val tokenRegex = Regex("""(\w+)\s*:\s*srgb\(0x([0-9a-fA-F]{6})\)""")

        swiftPalettes.forEach { (themeId, swiftProp) ->
            val startMarker = "public static let $swiftProp = SkeinWidgetPalette("
            val startIdx = swiftSource.indexOf(startMarker)
            assertTrue("Missing SkeinWidgetColorsGen palette $swiftProp", startIdx >= 0)
            val endIdx = swiftSource.indexOf("\n    )", startIndex = startIdx)
            assertTrue("Unterminated SkeinWidgetColorsGen palette $swiftProp", endIdx > startIdx)
            val block = swiftSource.substring(startIdx, endIdx)

            val parsed = tokenRegex.findAll(block).associate { match ->
                match.groupValues[1] to parseHex(match.groupValues[2])
            }

            val gen = SkeinGeneratedTokens.paletteForId(themeId.id)
            val expectedPairs = linkedMapOf(
                "background" to gen.background,
                "surface" to gen.surface,
                "surfaceHover" to gen.surfaceHover,
                "surfaceInset" to gen.surfaceInset,
                "headerBg" to gen.headerBg,
                "composerBg" to gen.composerBg,
                "borderSubtle" to gen.borderSubtle,
                "borderControl" to gen.borderControl,
                "accent" to gen.accent,
                "accentText" to gen.accentText,
                "text" to gen.text,
                "textMuted" to gen.textMuted,
                "badgeSuccess" to gen.badgeSuccess,
                "badgeWarning" to gen.badgeWarning,
                "badgeAddition" to gen.badgeAddition,
                "badgeDeletion" to gen.badgeDeletion,
                "statusInfo" to gen.statusInfo,
                "statusBackground" to gen.statusBackground,
                "statusRelay" to gen.statusRelay,
                "statusSteer" to gen.statusSteer,
                "insetFrameBg" to gen.insetFrameBg,
                "popoverBg" to gen.popoverBg,
                "sliderTrackBg" to gen.sliderTrackBg,
                "effortLow" to gen.effortLow,
                "effortMedium" to gen.effortMedium,
                "effortHigh" to gen.effortHigh,
                "effortMax" to gen.effortMax,
                "colleague1" to gen.colleague1,
                "colleague2" to gen.colleague2,
                "colleague3" to gen.colleague3,
                "colleague4" to gen.colleague4,
            )

            assertEquals("Expected 30 color tokens in $swiftProp", 30, expectedPairs.size)
            expectedPairs.forEach { (key, kmpColor) ->
                val swiftColor = parsed[key]
                assertNotNull("Missing token '$key' in SkeinWidgetColorsGen.$swiftProp", swiftColor)
                assertEquals(
                    "KMP/SwiftWidget generated token drift for $swiftProp.$key",
                    toHex(kmpColor),
                    toHex(swiftColor!!),
                )
            }
        }
    }

    @Test
    fun `design tokens JSON single source stays in 1 to 1 parity with all 6 KMP themes across all 30 tokens`() {
        val tokensFile = locateRepoFile("design/tokens.json")
        val root = Json.parseToJsonElement(tokensFile.readText(Charsets.UTF_8)).jsonObject
        val themesArray = root.getValue("themes").jsonArray
        assertEquals("design/tokens.json must define all 6 themes", 6, themesArray.size)

        val expectedOrder = listOf("skein_dark", "everforest", "gruvbox", "skein_light", "dusk_dark", "dusk_light")
        val actualOrder = themesArray.map { it.jsonObject.getValue("id").jsonPrimitive.content }
        assertEquals("design/tokens.json theme order must match BuiltinThemes()", expectedOrder, actualOrder)

        themesArray.forEach { elem ->
            val obj = elem.jsonObject
            val id = obj.getValue("id").jsonPrimitive.content
            val colorsObj = obj.getValue("colors").jsonObject
            val gen = SkeinGeneratedTokens.paletteForId(id)

            val kmpByJsonKey = linkedMapOf(
                "background" to gen.background,
                "surface" to gen.surface,
                "surface_hover" to gen.surfaceHover,
                "surface_inset" to gen.surfaceInset,
                "header_bg" to gen.headerBg,
                "composer_bg" to gen.composerBg,
                "border_subtle" to gen.borderSubtle,
                "border_control" to gen.borderControl,
                "accent" to gen.accent,
                "accent_text" to gen.accentText,
                "text" to gen.text,
                "text_muted" to gen.textMuted,
                "badge_success" to gen.badgeSuccess,
                "badge_warning" to gen.badgeWarning,
                "badge_addition" to gen.badgeAddition,
                "badge_deletion" to gen.badgeDeletion,
                "status_info" to gen.statusInfo,
                "status_background" to gen.statusBackground,
                "status_relay" to gen.statusRelay,
                "status_steer" to gen.statusSteer,
                "inset_frame_bg" to gen.insetFrameBg,
                "popover_bg" to gen.popoverBg,
                "slider_track_bg" to gen.sliderTrackBg,
                "effort_low" to gen.effortLow,
                "effort_medium" to gen.effortMedium,
                "effort_high" to gen.effortHigh,
                "effort_max" to gen.effortMax,
                "colleague_1" to gen.colleague1,
                "colleague_2" to gen.colleague2,
                "colleague_3" to gen.colleague3,
                "colleague_4" to gen.colleague4,
            )
            assertEquals("Expected 30 tokens for $id", 30, kmpByJsonKey.size)
            kmpByJsonKey.forEach { (jsonKey, kmpColor) ->
                val jsonHex = colorsObj.getValue(jsonKey).jsonPrimitive.content.uppercase()
                assertEquals(
                    "design/tokens.json <-> SkeinTokensGen drift for $id.$jsonKey",
                    jsonHex,
                    toHex(kmpColor),
                )
            }
        }
    }

    @Test
    fun `desktop generated tokens_gen go stays in 1 to 1 hex parity with KMP themes`() {
        val desktopTokensFile = locateRepoFile("apps/desktop/internal/gui/tokens_gen.go")
        val desktopSource = desktopTokensFile.readText(Charsets.UTF_8)
        val fieldRegex = Regex("""(\w+):\s*"(#[0-9a-fA-F]{6})"""")

        SkeinThemeId.entries.forEach { themeId ->
            val idPattern = Regex("""ID:\s*"${Regex.escape(themeId.id)}"""")
            val match = idPattern.find(desktopSource)
            assertNotNull("apps/desktop/internal/gui/tokens_gen.go missing theme id ${themeId.id}", match)
            val startIdx = match!!.range.first
            val endIdx = desktopSource.indexOf("\n\t},", startIndex = startIdx)
            assertTrue("Unterminated Go theme block for ${themeId.id}", endIdx > startIdx)
            val block = desktopSource.substring(startIdx, endIdx)
            val parsed = fieldRegex.findAll(block).associate { it.groupValues[1] to it.groupValues[2].uppercase() }

            val gen = SkeinGeneratedTokens.paletteForId(themeId.id)
            val expectedPairs = linkedMapOf(
                "Background" to gen.background,
                "Surface" to gen.surface,
                "SurfaceHover" to gen.surfaceHover,
                "SurfaceInset" to gen.surfaceInset,
                "HeaderBg" to gen.headerBg,
                "ComposerBg" to gen.composerBg,
                "BorderSubtle" to gen.borderSubtle,
                "BorderControl" to gen.borderControl,
                "Accent" to gen.accent,
                "AccentText" to gen.accentText,
                "Text" to gen.text,
                "TextMuted" to gen.textMuted,
                "BadgeSuccess" to gen.badgeSuccess,
                "BadgeWarning" to gen.badgeWarning,
                "BadgeAddition" to gen.badgeAddition,
                "BadgeDeletion" to gen.badgeDeletion,
                "StatusInfo" to gen.statusInfo,
                "StatusBackground" to gen.statusBackground,
                "StatusRelay" to gen.statusRelay,
                "StatusSteer" to gen.statusSteer,
                "InsetFrameBg" to gen.insetFrameBg,
                "PopoverBg" to gen.popoverBg,
                "SliderTrackBg" to gen.sliderTrackBg,
                "EffortLow" to gen.effortLow,
                "EffortMedium" to gen.effortMedium,
                "EffortHigh" to gen.effortHigh,
                "EffortMax" to gen.effortMax,
                "Colleague1" to gen.colleague1,
                "Colleague2" to gen.colleague2,
                "Colleague3" to gen.colleague3,
                "Colleague4" to gen.colleague4,
            )
            assertEquals("Expected 30 Go tokens for ${themeId.id}", 30, expectedPairs.size)
            expectedPairs.forEach { (goField, kmpColor) ->
                assertEquals(
                    "Desktop Go tokens_gen.go <-> KMP drift for ${themeId.id}.$goField",
                    toHex(kmpColor),
                    parsed[goField],
                )
            }
        }
    }

    @Test
    fun lightThemesUsePureWhiteCanvas() {
        SkeinThemeId.entries.map(::skeinColorsFor).filter { !it.isDark }.forEach { colors ->
            listOf(
                "background" to colors.background,
                "surface" to colors.surface,
                "headerBg" to colors.headerBg,
                "composerBg" to colors.composerBg,
                "cardBg" to colors.tokens.cardBg,
                "popoverBg" to colors.tokens.popoverBg,
            ).forEach { (label, color) ->
                assertEquals("light theme $label must be pure white", "#FFFFFF", toHex(color))
            }
        }
    }

    @Test
    fun allBuiltinThemesUseZeronNeutralBaseSurfaces() {
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tok = colors.tokens
            val directNeutralTokens = listOf(
                "background" to colors.background,
                "surface" to colors.surface,
                "surfaceHover" to colors.surfaceHover,
                "surfaceInset" to colors.surfaceInset,
                "headerBg" to colors.headerBg,
                "composerBg" to colors.composerBg,
                "borderSubtle" to colors.borderSubtle,
                "borderControl" to colors.borderControl,
                "text" to colors.text,
                "textMuted" to colors.textMuted,
                "insetFrameBg" to tok.insetFrameBg,
                "cardBg" to tok.cardBg,
                "trayBg" to tok.trayBg,
                "popoverBg" to tok.popoverBg,
                "sliderTrackBg" to tok.sliderTrackBg,
                "menuSelectedBg" to tok.menuSelectedBg,
                "dropScrim" to tok.dropScrim,
                "backdropScrim" to tok.backdropScrim,
                "primaryBtnBg" to tok.primaryBtnBg,
                "primaryBtnHoverBg" to tok.primaryBtnHoverBg,
                "primaryBtnActiveBg" to tok.primaryBtnActiveBg,
                "primaryBtnText" to tok.primaryBtnText,
            )
            directNeutralTokens.forEach { (label, color) ->
                assertZeronNeutral("${themeId.name}.$label", color)
            }

            val oklabDerivedRamps = listOf(
                "sidebarHoverBg" to tok.sidebarHoverBg,
                "sidebarSelectedBg" to tok.sidebarSelectedBg,
                "insetSidebarHoverBg" to tok.insetSidebarHoverBg,
                "insetSidebarSelectedBg" to tok.insetSidebarSelectedBg,
                "surfacePressed" to tok.surfacePressed,
                "mutedFileText" to tok.mutedFileText,
                "statusMuted" to tok.statusMuted,
            )
            oklabDerivedRamps.forEach { (label, color) ->
                assertZeronNeutral("${themeId.name}.$label", color)
            }

            // Desktop parity (wcag_test.go composited checks): translucent overlays
            // blended over the surface they are painted on must stay Zeron-neutral.
            val composited = listOf(
                "menuSelectedBg/popoverBg" to blendOver(tok.menuSelectedBg, tok.popoverBg),
                "dropScrim/background" to blendOver(tok.dropScrim, colors.background),
                "backdropScrim/background" to blendOver(tok.backdropScrim, colors.background),
                "secondaryBtnBg/composerBg" to blendOver(tok.secondaryBtnBg, colors.composerBg),
                "secondaryBtnHover/composerBg" to blendOver(tok.secondaryBtnHover, colors.composerBg),
                "secondaryBtnActive/composerBg" to blendOver(tok.secondaryBtnActive, colors.composerBg),
            )
            composited.forEach { (label, color) ->
                assertZeronNeutral("${themeId.name}.$label", color)
            }

            // SurfacePressed sits one ramp step beyond SurfaceHover (desktop
            // TestMenuSelectionAndPressedStatesFollowThemeInk parity).
            assertTrue(
                "${themeId.name} surfacePressed must sit beyond surfaceHover against surface",
                contrastRatio(tok.surfacePressed, colors.surface) > contrastRatio(colors.surfaceHover, colors.surface),
            )
        }
    }

    @Test
    fun materialColorSchemeKeepsZeronNeutralRampAndPureWhiteLightCanvas() {
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val scheme = buildSkeinColorScheme(colors)
            assertEquals("${themeId.name} M3 background", toHex(colors.background), toHex(scheme.background))
            assertEquals("${themeId.name} M3 surface", toHex(colors.surface), toHex(scheme.surface))
            if (!colors.isDark) {
                listOf(
                    "background" to scheme.background,
                    "surface" to scheme.surface,
                    "surfaceBright" to scheme.surfaceBright,
                    "surfaceContainerLowest" to scheme.surfaceContainerLowest,
                    "surfaceContainerLow" to scheme.surfaceContainerLow,
                ).forEach { (label, color) ->
                    assertEquals("${themeId.name} light M3 $label must be pure white", "#FFFFFF", toHex(color))
                }
            }
            listOf(
                "primaryContainer" to scheme.primaryContainer,
                "secondaryContainer" to scheme.secondaryContainer,
                "tertiaryContainer" to scheme.tertiaryContainer,
                "surfaceVariant" to scheme.surfaceVariant,
                "surfaceBright" to scheme.surfaceBright,
                "surfaceDim" to scheme.surfaceDim,
                "surfaceContainerLowest" to scheme.surfaceContainerLowest,
                "surfaceContainerLow" to scheme.surfaceContainerLow,
                "surfaceContainer" to scheme.surfaceContainer,
                "surfaceContainerHigh" to scheme.surfaceContainerHigh,
                "surfaceContainerHighest" to scheme.surfaceContainerHighest,
                "outline" to scheme.outline,
                "outlineVariant" to scheme.outlineVariant,
                "inverseSurface" to scheme.inverseSurface,
                "inverseOnSurface" to scheme.inverseOnSurface,
            ).forEach { (label, color) ->
                assertZeronNeutral("${themeId.name}.m3.$label", color)
            }
            assertContrastAtLeast("${themeId.name} M3 onSurface/surfaceContainerHighest", scheme.onSurface, scheme.surfaceContainerHighest, 4.5)
            assertContrastAtLeast("${themeId.name} M3 onSurfaceVariant/surfaceContainer", scheme.onSurfaceVariant, scheme.surfaceContainer, 4.5)
        }
    }

    @Test
    fun bottomNavTabFocusAndUnfocusStylePassesWcagAndHierarchyAcrossAllThemes() {
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val nav = skeinNavTabStyle(colors)

            val focusedOnCapsule = contrastRatio(nav.focusedInk, nav.activeCapsuleBg)
            val unfocusedOnBar = contrastRatio(nav.unfocusedInk, nav.barOpaqueSurface)
            val capsuleVsBar = contrastRatio(nav.activeCapsuleBg, nav.barOpaqueSurface)

            assertContrastAtLeast(
                label = "${themeId.name} focused nav tab ink on active capsule",
                fg = nav.focusedInk,
                bg = nav.activeCapsuleBg,
                minRatio = 7.0,
            )
            assertContrastAtLeast(
                label = "${themeId.name} unfocused nav tab ink on bar surface",
                fg = nav.unfocusedInk,
                bg = nav.barOpaqueSurface,
                minRatio = 4.5,
            )
            assertTrue(
                "${themeId.name} floating nav bar frosted blur radius must be >= 16.dp, got ${nav.barBlurRadius}",
                nav.barBlurRadius >= 16.dp,
            )
            assertTrue(
                "${themeId.name} floating nav bar frosted grain noiseFactor must stay subtle in [0.01, 0.12], got ${nav.barNoiseFactor}",
                nav.barNoiseFactor in 0.01f..0.12f,
            )
            assertTrue(
                "${themeId.name} floating nav bar frosted glass tint must stay translucent in [0.55, 0.78], got alpha ${nav.barSurface.alpha}",
                nav.barSurface.alpha in 0.55f..0.78f,
            )
            assertTrue(
                "${themeId.name} floating nav bar fallback surface must stay high-opacity in [0.88, 0.96], got alpha ${nav.barFallbackSurface.alpha}",
                nav.barFallbackSurface.alpha in 0.88f..0.96f,
            )
            assertTrue("${themeId.name} frosted glass top specular rim must be visible", nav.barBorderTop.alpha > 0f)
            assertTrue("${themeId.name} frosted glass bottom rim must be visible", nav.barBorderBottom.alpha > 0f)
            assertTrue("${themeId.name} frosted glass inner top bevel highlight must be visible", nav.barInnerHighlightTop.alpha > 0f)
            assertEquals(3, nav.barWorstCaseSurfaces.size)
            nav.barWorstCaseSurfaces.forEachIndexed { idx, composite ->
                assertContrastAtLeast(
                    label = "${themeId.name} unfocused nav tab ink on frosted glass composite #$idx",
                    fg = nav.unfocusedInk,
                    bg = composite,
                    minRatio = 4.5,
                )
                assertContrastAtLeast(
                    label = "${themeId.name} focused nav tab ink on frosted active capsule composite #$idx",
                    fg = nav.focusedInk,
                    bg = blendOver(nav.activeCapsuleGlassBg, composite),
                    minRatio = 7.0,
                )
            }
            assertContrastAtLeast(
                label = "${themeId.name} unfocused nav tab ink on non-blur fallback composite",
                fg = nav.unfocusedInk,
                bg = blendOver(nav.barFallbackSurface, colors.background),
                minRatio = 4.5,
            )
            assertTrue(
                "${themeId.name} focused contrast (${String.format("%.2f", focusedOnCapsule)}:1) must clearly exceed " +
                    "unfocused contrast (${String.format("%.2f", unfocusedOnBar)}:1) by >= 4.0",
                focusedOnCapsule - unfocusedOnBar >= 4.0,
            )
            assertNotEquals(
                "${themeId.name} active capsule background must be distinct from bar surface",
                toHex(nav.activeCapsuleBg),
                toHex(nav.barOpaqueSurface),
            )
            assertTrue(
                "${themeId.name} active capsule surface lift (${String.format("%.2f", capsuleVsBar)}:1) " +
                    "must stay subtle yet distinct within [1.08, 1.65]",
                capsuleVsBar in 1.08..1.65,
            )

            listOf(
                "barOpaqueSurface" to nav.barOpaqueSurface,
                "activeCapsuleBg" to nav.activeCapsuleBg,
                "focusedInk" to nav.focusedInk,
                "unfocusedInk" to nav.unfocusedInk,
            ).forEach { (label, color) ->
                assertZeronNeutral("${themeId.name}.nav.$label", color)
            }
        }
    }

    @Test
    fun `peer spawn pill peer_spawn boundary badge and parent lineage pill pass WCAG AA across all 6 themes`() {
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tok = colors.tokens
            val name = themeId.name

            // 1) PeerMsgSpawn (SkeinPill with tokens.statusPlan over surfaceInset tint + card surface)
            val spawnPillBg = lerp(colors.surfaceInset, tok.statusPlan, SKEIN_PILL_TINT_ALPHA)
            assertContrastAtLeast("$name PeerMsgSpawn(statusPlan/SkeinPill)", tok.statusPlan, spawnPillBg, 4.5)
            assertContrastAtLeast("$name PeerMsgSpawn(statusPlan/surfaceInset)", tok.statusPlan, colors.surfaceInset, 4.5)
            assertContrastAtLeast("$name PeerMsgSpawn(statusPlan/cardBg)", tok.statusPlan, tok.cardBg, 4.5)

            // 2) BoundaryPeerSpawn (RiskBoundaryBadge -> SkeinPill with tokens.statusApproval over surfaceInset tint + card surface)
            val boundaryPillBg = lerp(colors.surfaceInset, tok.statusApproval, SKEIN_PILL_TINT_ALPHA)
            assertContrastAtLeast("$name BoundaryPeerSpawn(statusApproval/SkeinPill)", tok.statusApproval, boundaryPillBg, 4.5)
            assertContrastAtLeast("$name BoundaryPeerSpawn(statusApproval/surfaceInset)", tok.statusApproval, colors.surfaceInset, 4.5)
            assertContrastAtLeast("$name BoundaryPeerSpawn(statusApproval/cardBg)", tok.statusApproval, tok.cardBg, 4.5)

            // 3) Parent lineage pill (jumpable: statusPlan on tinted surfaceInset; deleted parent: textMuted on surfaceInset)
            val lineageJumpableBg = lerp(colors.surfaceInset, tok.statusPlan, SKEIN_PILL_TINT_ALPHA)
            assertContrastAtLeast("$name ParentLineageJumpable(statusPlan/pill)", tok.statusPlan, lineageJumpableBg, 4.5)
            assertContrastAtLeast("$name ParentLineageDeleted(textMuted/surfaceInset)", colors.textMuted, colors.surfaceInset, 4.5)
        }
    }

    @Test
    fun `atelier editorial markdown palette syntax tokens and all five alerts pass WCAG AA across all 6 themes`() {
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val md = markdownPaletteFor(colors)
            val name = themeId.name

            // Recessed code block well must anchor on surfaceInset (desktop SidebarBg parity)
            assertEquals("$name md.codeBlockBg must equal surfaceInset", colors.surfaceInset, md.codeBlockBg)

            // 1) Inline code editorial pill over both canvas and composited pill background
            val inlinePillSurface = blendOver(md.inlineCodeBg, colors.background)
            assertContrastAtLeast("$name md.inlineCodeFg/background", md.inlineCodeFg, colors.background, 4.5)
            assertContrastAtLeast("$name md.inlineCodeFg/inlineCodeBg", md.inlineCodeFg, inlinePillSurface, 4.5)

            // 2) Editorial blockquote text over both canvas and composited quote background
            val quoteSurface = blendOver(md.quoteBg, colors.background)
            assertContrastAtLeast("$name md.quoteText/background", md.quoteText, colors.background, 4.5)
            assertContrastAtLeast("$name md.quoteText/quoteBg", md.quoteText, quoteSurface, 4.5)

            // 3) Code block base ink, muted header/comment ink, and all syntax token colors over codeBlockBg
            assertContrastAtLeast("$name codeBlock text/codeBlockBg", colors.text, md.codeBlockBg, 4.5)
            assertContrastAtLeast("$name codeBlock textMuted/codeBlockBg", colors.textMuted, md.codeBlockBg, 4.5)
            val syntaxTokens = listOf(
                "syntaxText" to md.syntaxText,
                "syntaxKeyword" to md.syntaxKeyword,
                "syntaxString" to md.syntaxString,
                "syntaxFunction" to md.syntaxFunction,
                "syntaxType" to md.syntaxType,
                "syntaxNumber" to md.syntaxNumber,
                "syntaxComment" to md.syntaxComment,
                "syntaxDeleted" to md.syntaxDeleted,
            )
            syntaxTokens.forEach { (tokenName, fg) ->
                assertContrastAtLeast("$name md.$tokenName/codeBlockBg", fg, md.codeBlockBg, 4.5)
            }

            // 4) All 5 GitHub Alerts: title tint and primary body ink over tinted alert background
            val alertAlpha = markdownAlertBgAlpha(colors.isDark)
            MarkdownAlertKind.entries.forEach { kind ->
                val tint = markdownAlertTint(kind, colors)
                val alertBg = blendOver(tint.copy(alpha = alertAlpha), colors.background)
                assertContrastAtLeast("$name alert($kind) title/alertBg", tint, alertBg, 4.5)
                assertContrastAtLeast("$name alert($kind) body/alertBg", colors.text, alertBg, 4.5)
            }
        }
    }

    @Test
    fun `image mention pills and composer image attachment chips using colleague4 pass WCAG AA across all 6 themes`() {
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tok = colors.tokens
            val name = themeId.name
            val imageFg = tok.colleague4

            // 1) Live composer inline [Image #N] pill over composerBg (14% lerp fill)
            val composerImagePillBg = lerp(colors.composerBg, imageFg, 0.14f)
            assertContrastAtLeast("$name imageMention/composerBg", imageFg, colors.composerBg, 4.5)
            assertContrastAtLeast("$name imageMention/composerPill14", imageFg, composerImagePillBg, 4.5)

            // 2) Composer top image attachment chip (12% lerp fill) with #N badge, muted ext tag, and filename
            val composerImageChipBg = lerp(colors.composerBg, imageFg, 0.12f)
            assertContrastAtLeast("$name imageChipBadge/composerChip12", imageFg, composerImageChipBg, 4.5)
            assertContrastAtLeast("$name imageChipExt/composerChip12", colors.textMuted, composerImageChipBg, 4.5)
            assertContrastAtLeast("$name imageChipFilename/composerChip12", colors.text, composerImageChipBg, 4.5)

            // 3) User chat bubble inline [Image #N] pill (surfaceHover in dark, surfaceInset in light)
            val userBubbleBg = if (colors.isDark) colors.surfaceHover else colors.surfaceInset
            val userBubbleImagePillBg = lerp(userBubbleBg, imageFg, 0.14f)
            assertContrastAtLeast("$name imageMention/userBubbleBg", imageFg, userBubbleBg, 4.5)
            assertContrastAtLeast("$name imageMention/userBubblePill14", imageFg, userBubbleImagePillBg, 4.5)
        }
    }
}
